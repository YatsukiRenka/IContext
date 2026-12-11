import { describe, expect, it } from "vitest";
import { createMockClientBridge } from "./mock-client";
import { codebasePathKey, formatIndexElapsed, formatIndexProgress, indexPercent, indexUnavailableReason, isIndexRunning, mergeCodebases } from "./indexing";
import type { Codebase, LocalCodebase } from "./types";

describe("indexing progress", () => {
  it.each([[0, "0%"], [63.42, "63.4%"], [100, "100%"], [-3, "0%"], [105, "100%"], [NaN, "0%"], [Infinity, "0%"]])("formats %s safely", (value, expected) => {
    expect(formatIndexProgress(value as number)).toBe(expected);
    expect(indexPercent(value as number)).toBeGreaterThanOrEqual(0);
    expect(indexPercent(value as number)).toBeLessThanOrEqual(100);
  });
  it("only marks starting and indexing as running", () => {
    expect(isIndexRunning("starting")).toBe(true);
    expect(isIndexRunning("indexing")).toBe(true);
    expect(isIndexRunning("done")).toBe(false);
    expect(isIndexRunning(undefined)).toBe(false);
  });
});

describe("elapsed indexing time", () => {
  const start = "2026-12-08T00:00:00Z";
  it.each([[0, "0 秒"], [59000, "59 秒"], [138000, "2 分 18 秒"], [3661000, "1 小时 1 分 1 秒"]])("formats %s milliseconds", (elapsed, expected) => {
    expect(formatIndexElapsed(start, null, Date.parse(start) + elapsed)).toBe(expected);
  });
  it("freezes at finish and handles missing, invalid, and future dates", () => {
    expect(formatIndexElapsed(start, "2026-12-08T00:02:18Z", Date.parse(start) + 999999)).toBe("2 分 18 秒");
    expect(formatIndexElapsed(null, null)).toBe("0 秒");
    expect(formatIndexElapsed("bad", null)).toBe("0 秒");
    expect(formatIndexElapsed(start, null, Date.parse(start) - 1000)).toBe("0 秒");
  });
  it("formats elapsed time in English", () => {
    expect(formatIndexElapsed(start, null, Date.parse(start) + 65000, "en")).toBe("1 min 5 sec");
  });
});

describe("server and local codebase merge", () => {
  const server: Codebase[] = [{ path: "D:\\Work\\API", collection: "hybrid_code_chunks_api", chunks: 25, write_rate: 2 }];
  const local: LocalCodebase[] = [
    { path: "d:/work/api/", status: "indexed", chunks: 30, files: 8, exists: true, last_updated: "now" },
    { path: "D:\\Work\\new-project", status: "indexing", chunks: 3, files: 1, exists: true, last_updated: "now" },
  ];
  it("merges Windows path variants and keeps server collection and rates", () => {
    const rows = mergeCodebases(server, local);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toMatchObject({ ...server[0], local: local[0] });
    expect(rows[1]).toMatchObject({ path: local[1].path, collection: "", chunks: 3, write_rate: 0, local: local[1] });
    expect(codebasePathKey("D:/Work/API\\")).toBe(codebasePathKey(server[0].path));
  });
  it("ignores missing directories and preserves server-known rows", () => {
    const missing = { ...local[1], exists: false };
    const rows = mergeCodebases([], [missing]);
    expect(rows).toEqual([]);
    expect(mergeCodebases(server, [{ ...missing, path: server[0].path }])).toEqual(server);
    expect(missing.path).toBe(local[1].path);
    expect(mergeCodebases([], [])).toEqual([]);
  });
  it("shows local projects first until the user chooses a table sort", () => {
    const remote = { path: "C:\\Remote\\earlier", collection: "remote", chunks: 2, write_rate: 0 };
    expect(mergeCodebases([remote, ...server], local).map(row => row.local !== undefined)).toEqual([true, true, false]);
  });
});

describe("indexing availability", () => {
  it("requires both connection and local listeners", async () => {
    const status = await createMockClientBridge(new URLSearchParams()).Status();
    expect(indexUnavailableReason(status)).toBe("");
    expect(indexUnavailableReason({ ...status, path: "offline" })).toContain("未连接");
    expect(indexUnavailableReason({ ...status, listeners: status.listeners.filter(listener => listener.target !== "embed") })).toContain("端口未就绪");
    expect(indexUnavailableReason({ ...status, path: "offline" }, "en")).toContain("not connected");
  });
});
