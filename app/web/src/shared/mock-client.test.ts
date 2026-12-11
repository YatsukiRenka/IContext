import { describe, expect, it, vi } from "vitest";
import { createMockClientBridge } from "./mock-client";

describe("mock MCP registration", () => {
  it("keeps health unknown until explicit test and invalidates it after port changes", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("index=idle"));
    expect((await bridge.Status()).mcp).toMatchObject({ state: "registered", connected: false, last_checked_at: null });
    await bridge.RegisterMCP();
    expect((await bridge.Status()).mcp).toMatchObject({ state: "registered", connected: false, last_checked_at: null });
    await bridge.CheckMCPConnection();
    const tested = (await bridge.Status()).mcp;
    expect(tested.connected).toBe(true);
    expect(tested.last_checked_at).not.toBeNull();
    const { settings } = await bridge.Settings();
    await bridge.SaveSettings({ ...settings, autostart: !settings.autostart });
    expect((await bridge.Status()).mcp.state).toBe("registered");
    await bridge.SaveSettings({ ...settings, milvus_port: 19531 });
    expect((await bridge.Status()).mcp).toMatchObject({ state: "stale", connected: false, last_checked_at: tested.last_checked_at });
  });

  it("refuses connection tests and registration changes while jobs exist", async () => {
    const bridge = createMockClientBridge(new URLSearchParams());
    for (const action of [bridge.CheckMCPConnection, bridge.RegisterMCP, bridge.RemoveMCP]) {
      expect((await action()).ok).toBe(false);
    }
    expect((await bridge.Status()).mcp.last_checked_at).toBeNull();
    await bridge.CancelAllIndex();
    expect((await bridge.CheckMCPConnection()).ok).toBe(true);
  });
});

describe("mock client queue", () => {
  it.each(["legacy-tools", "recovered-project"])("forces suspicious picker addition: %s", async name => {
    vi.useFakeTimers();
    try {
      const bridge = createMockClientBridge(new URLSearchParams("index=idle&reliability=1"));
      const path = "D:\\Work\\" + name;
      expect((await bridge.StartIndex([path], false)).ok).toBe(true);
      expect((await bridge.IndexStatus()).state).toBe("indexing");
      vi.advanceTimersByTime(11000);
      expect((await bridge.IndexStatus()).state).toBe("done");
      expect((await bridge.LocalCodebases()).find(row => row.path === path)).toMatchObject({ completed_here: true });
    } finally { vi.useRealTimers(); }
  });
  it("prioritizes user jobs and cancels only repair jobs", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
    await bridge.StartIndex(["D:\\Work\\playground"], false);
    expect((await bridge.IndexStatus()).queue).toEqual(["D:\\Work\\playground", "D:\\Work\\recovered-project"]);
    await bridge.SetAutoRepairPaused(true);
    expect((await bridge.IndexStatus()).state).toBe("indexing");
    await bridge.CancelAutoRepair();
    const current = await bridge.IndexStatus();
    expect(current.path).toBe("D:\\Work\\playground");
    expect(current.auto_repair).toBe(false);
    expect(current.auto_repair_paused).toBe(true);
    expect(current.auto_repair_remaining).toBe(0);
    expect(current.queue).toEqual([]);
    await bridge.CancelAutoRepair();
    expect((await bridge.IndexStatus()).state).toBe("indexing");
  });
  it("allows additional batches, rejects duplicates, and continues after current cancellation", async () => {
    const bridge = createMockClientBridge(new URLSearchParams());
    const initial = await bridge.IndexStatus();
    expect(initial.state).toBe("indexing");
    expect(initial.queue).toHaveLength(2);
    expect(initial.recent).toHaveLength(3);
    expect((await bridge.StartIndex(["D:\\Work\\playground"], false)).ok).toBe(true);
    expect((await bridge.StartIndex(["d:/work/PLAYGROUND/"], true)).ok).toBe(false);
    await bridge.CancelIndex();
    const next = await bridge.IndexStatus();
    expect(next.path).toContain("search-project");
    expect(next.recent.some(item => item.path === initial.path && item.state === "canceled")).toBe(true);
    expect(next.queue).toEqual(["D:\\Work\\playground"]);
  });
  it("supports already-indexed results and force jobs through completion", async () => {
    vi.useFakeTimers();
    try {
      const bridge = createMockClientBridge(new URLSearchParams("index=idle"));
      const path = "D:\\Work\\api-service";
      expect((await bridge.StartIndex([path], false)).ok).toBe(true);
      expect((await bridge.IndexStatus()).state).toBe("already_indexed");
      await bridge.StartIndex([path], true);
      vi.advanceTimersByTime(5000);
      expect((await bridge.IndexStatus()).percent).toBe(50);
      vi.advanceTimersByTime(6000);
      expect((await bridge.IndexStatus()).state).toBe("done");
      expect((await bridge.LocalCodebases()).find(row => row.path === path)?.chunks).toBeGreaterThan(0);
    } finally { vi.useRealTimers(); }
  });
  it("removes pending paths and cancels all without starting another job", async () => {
    const bridge = createMockClientBridge(new URLSearchParams());
    const initial = await bridge.IndexStatus();
    await bridge.RemoveQueued(initial.queue[0].toUpperCase());
    expect((await bridge.IndexStatus()).queue).toHaveLength(1);
    expect((await bridge.RemoveQueued(initial.path)).ok).toBe(false);
    await bridge.CancelAllIndex();
    expect(await bridge.IndexStatus()).toMatchObject({ state: "canceled", queue: [] });
  });
  it("models offline refusal and rejects invalid batches atomically with reasons", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("path=offline&index=idle"));
    expect((await bridge.StartIndex(["D:\\Work\\playground"], false)).error).toContain("未连接");
    const online = createMockClientBridge(new URLSearchParams("index=idle"));
    const result = await online.StartIndex(["D:\\Work\\playground", "relative", "D:\\missing", "C:\\Users\\Demo"], false);
    expect(result.ok).toBe(false);
    expect(result.path_errors).toHaveLength(3);
    expect((await online.IndexStatus()).queue).toEqual([]);
    expect((await online.IndexStatus()).state).toBe("idle");
  });
});

describe("mock folder tree", () => {
  it("provides drives, quick places, all index states, remote origin, and hidden folders", async () => {
    const bridge = createMockClientBridge(new URLSearchParams());
    const locations = await bridge.Locations();
    expect(locations.drives.map(drive => drive.kind)).toContain("removable");
    expect(locations.shortcuts).toHaveLength(4);
    const listing = await bridge.ListFolder("d:/work/", false);
    expect(new Set(listing.entries.map(entry => entry.state))).toEqual(new Set(["none", "indexed", "indexing", "queued", "failed", "contains_indexed"]));
    expect(listing.entries.some(entry => entry.server_only)).toBe(true);
    expect(listing.entries.some(entry => entry.hidden)).toBe(false);
    expect((await bridge.ListFolder("D:\\Work", true)).entries.some(entry => entry.hidden)).toBe(true);
    expect(listing.entries.find(entry => entry.state === "queued")?.selectable).toBe(false);
  });
  it("remembers the last folder, bounds large folders, and reports navigation errors", async () => {
    const bridge = createMockClientBridge(new URLSearchParams());
    const listing = await bridge.ListFolder("D:\\Archive", false);
    expect(listing.entries).toHaveLength(2000);
    expect(listing.truncated).toBe(true);
    expect((await bridge.Locations()).last_path).toBe("D:\\Archive");
    await expect(bridge.ListFolder("C:\\Users\\Demo\\Restricted", false)).rejects.toThrow("权限");
    await expect(bridge.ListFolder("D:\\missing", false)).rejects.toThrow("不存在");
    const users = await bridge.ListFolder("C:\\Users", false);
    expect(users.entries.find(entry => entry.name === "Demo")).toMatchObject({ selectable: false, disabled_reason: expect.stringContaining("用户主目录") });
  });
});
