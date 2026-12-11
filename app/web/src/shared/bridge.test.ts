import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mockDashboard } from "./mock";

const calls = vi.hoisted(() => ({ invoke: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({ Call: { ByName: calls.invoke } }));

beforeEach(() => {
  vi.resetModules();
  calls.invoke.mockReset();
  vi.stubGlobal("window", { location: { search: "" } });
});
afterEach(() => vi.unstubAllGlobals());

describe("production dashboard bridge", () => {
  it.each(["server", "client"] as const)("calls the real %s binding with the selected range", async product => {
    const { createServerBridge, createClientBridge } = await import("./bridge");
    const bridge = product === "server" ? createServerBridge() : createClientBridge();
    const payload = mockDashboard("6h");
    calls.invoke.mockResolvedValue(payload);
    expect(await bridge.Dashboard("6h")).toEqual(payload);
    expect(calls.invoke).toHaveBeenCalledWith(product === "server" ? "icontext/cmd/icontext-server/serverui.Service.Dashboard" : "main.ClientService.Dashboard", "6h");
    expect(bridge.mock).toBe(false);
    expect(bridge.dashboardPreview).toBe(false);
  });

  it("never substitutes mock data when a bound method is missing", async () => {
    const { createClientBridge } = await import("./bridge");
    const bridge = createClientBridge();
    calls.invoke.mockRejectedValue(new ReferenceError("unknown method Dashboard"));
    await expect(bridge.Dashboard("1h")).rejects.toThrow("unknown method Dashboard");
    await expect(bridge.Dashboard("1h")).rejects.toThrow("unknown method Dashboard");
    expect(calls.invoke).toHaveBeenCalledTimes(2);
  });

  it.each(["pathsel: offline", "server is too old or the prometheus target is missing"])("surfaces core failure: %s", async error => {
    const { createClientBridge } = await import("./bridge");
    calls.invoke.mockResolvedValue({ errors: { dashboard: error } });
    await expect(createClientBridge().Dashboard("1h")).rejects.toThrow(error);
  });

  it("keeps demonstration data behind explicit mock mode", async () => {
    vi.stubGlobal("window", { location: { search: "?mock=1" } });
    const { createClientBridge } = await import("./bridge");
    const bridge = createClientBridge();
    expect(bridge.mock).toBe(true);
    expect((await bridge.Dashboard("1h")).kpi.clients_online).toBe(-1);
    expect(calls.invoke).not.toHaveBeenCalled();
  });
});

describe("production indexing bridge", () => {
  it("uses the client bindings without exposing the MCP environment", async () => {
    const { createClientBridge } = await import("./bridge");
    const bridge = createClientBridge();
    calls.invoke.mockResolvedValue({ ok: true });
    await bridge.StartIndex(["D:\\Work\\project", "D:\\Work\\next"], true);
    expect(calls.invoke).toHaveBeenLastCalledWith("main.ClientService.StartIndex", ["D:\\Work\\project", "D:\\Work\\next"], true);
    await bridge.ListFolder("D:\\Work", true);
    expect(calls.invoke).toHaveBeenLastCalledWith("main.ClientService.ListFolder", "D:\\Work", true);
    await bridge.RemoveQueued("D:\\Work\\next");
    expect(calls.invoke).toHaveBeenLastCalledWith("main.ClientService.RemoveQueued", "D:\\Work\\next");
    await bridge.SetAutoRepairPaused(true);
    expect(calls.invoke).toHaveBeenLastCalledWith("main.ClientService.SetAutoRepairPaused", true);
    for (const method of ["Locations", "CancelIndex", "CancelAllIndex", "CancelAutoRepair", "IndexStatus", "LocalCodebases", "IndexLogs", "CheckMCPConnection"] as const) {
      await bridge[method]();
      expect(calls.invoke).toHaveBeenLastCalledWith("main.ClientService." + method);
    }
  });
});
