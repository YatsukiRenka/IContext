// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ClientApp from "./app";
import { FolderPicker } from "./folder-picker";
import { IndexProgress } from "./index-progress";
import { createMockClientBridge } from "../shared/mock-client";
import type { ClientBridge, ClientStatus, IndexStatus } from "../shared/types";

let host: HTMLDivElement;
let root: Root;

function sendNativeVisibility(visible: boolean) {
  document.documentElement.dataset.icontextHidden = visible ? "false" : "true";
  window.dispatchEvent(new CustomEvent("icontext:visibility", { detail: visible }));
}

async function flushMicrotasks(count = 8) {
  for (let i = 0; i < count; i++) await Promise.resolve();
}

function clickNav(label: string) {
  const item = [...host.querySelectorAll<HTMLElement>(".app-nav-item")].find(el => el.getAttribute("aria-label") === label);
  expect(item, "Missing nav item " + label).toBeDefined();
  item!.click();
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  vi.spyOn(Element.prototype, "animate").mockImplementation(() => { throw new Error("Web Animations unavailable"); });
  delete document.documentElement.dataset.icontextHidden;
  delete document.documentElement.dataset.icontextPaused;
  Object.defineProperty(document, "hidden", { configurable: true, value: false });
  window.history.replaceState(null, "", "/?page=overview");
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(() => root.unmount());
  host.remove();
  delete document.documentElement.dataset.icontextHidden;
  delete document.documentElement.dataset.icontextPaused;
  Object.defineProperty(document, "hidden", { configurable: true, value: false });
  window.history.replaceState(null, "", "/");
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("hidden update probe bootstrap", () => {
  it("runs only Status and ReadyForUpdate when hidden on /?probe=1, including unpaired or offline", async () => {
    window.history.replaceState(null, "", "/?probe=1&page=overview");
    const bridge = createMockClientBridge(new URLSearchParams("paired=0&path=offline"));
    const statusSpy = vi.spyOn(bridge, "Status");
    const readySpy = vi.spyOn(bridge, "ReadyForUpdate");
    const dashboardSpy = vi.spyOn(bridge, "Dashboard");
    const indexSpy = vi.spyOn(bridge, "IndexStatus");
    const localSpy = vi.spyOn(bridge, "LocalCodebases");
    const logsSpy = vi.spyOn(bridge, "Logs");

    await act(async () => { root.render(createElement(ClientApp, { bridge })); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(1);
    expect(readySpy).toHaveBeenCalledTimes(1);
    expect(dashboardSpy).not.toHaveBeenCalled();
    expect(indexSpy).not.toHaveBeenCalled();
    expect(localSpy).not.toHaveBeenCalled();
    expect(logsSpy).not.toHaveBeenCalled();

    await act(async () => { vi.advanceTimersByTime(15000); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(1);
    expect(readySpy).toHaveBeenCalledTimes(1);
  });

  it("retries failed Status and ReadyForUpdate every 2s and stops after success or 60s window", async () => {
    window.history.replaceState(null, "", "/?probe=1");
    const bridge = createMockClientBridge(new URLSearchParams("path=offline"));
    const baseStatus = await bridge.Status();
    let statusAttempts = 0;
    const statusSpy = vi.spyOn(bridge, "Status").mockImplementation(async () => {
      statusAttempts++;
      if (statusAttempts === 1) throw new Error("not listening");
      return baseStatus;
    });
    let readyAttempts = 0;
    const readySpy = vi.spyOn(bridge, "ReadyForUpdate").mockImplementation(async () => {
      readyAttempts++;
      if (readyAttempts === 1) return { ok: false, error: "listeners starting" };
      return { ok: true };
    });
    const dashboardSpy = vi.spyOn(bridge, "Dashboard");
    const indexSpy = vi.spyOn(bridge, "IndexStatus");

    await act(async () => { root.render(createElement(ClientApp, { bridge })); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(1);
    expect(readySpy).not.toHaveBeenCalled();

    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(2);
    expect(readySpy).toHaveBeenCalledTimes(1);

    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(readySpy).toHaveBeenCalledTimes(2);

    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(readySpy).toHaveBeenCalledTimes(2);
    expect(dashboardSpy).not.toHaveBeenCalled();
    expect(indexSpy).not.toHaveBeenCalled();
  });

  it("bounds hidden probe retries to 60s and resumes polling immediately when opened", async () => {
    window.history.replaceState(null, "", "/?probe=1");
    const bridge = createMockClientBridge(new URLSearchParams("path=offline"));
    const readySpy = vi.spyOn(bridge, "ReadyForUpdate").mockResolvedValue({ ok: false, error: "blocked" });
    const indexSpy = vi.spyOn(bridge, "IndexStatus");

    await act(async () => { root.render(createElement(ClientApp, { bridge })); await flushMicrotasks(); });
    const initialReady = readySpy.mock.calls.length;
    expect(initialReady).toBe(1);
    expect(indexSpy).not.toHaveBeenCalled();

    for (let step = 0; step < 34; step++) {
      await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    }
    const afterWindow = readySpy.mock.calls.length;
    expect(afterWindow).toBe(31);
    for (let step = 0; step < 5; step++) {
      await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    }
    expect(readySpy).toHaveBeenCalledTimes(afterWindow);

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(indexSpy).toHaveBeenCalledTimes(1);
  });
});

describe("ClientApp polling matrix and completion handling", () => {
  it("enforces page eligibility, server_id resets, disconnection resets, and off-page index completion", async () => {
    const bridge: ClientBridge = createMockClientBridge(new URLSearchParams("index=idle"));
    let liveStatus: ClientStatus = await bridge.Status();
    let liveIndex: IndexStatus = await bridge.IndexStatus();
    vi.spyOn(bridge, "Status").mockImplementation(async () => ({ ...liveStatus }));
    vi.spyOn(bridge, "IndexStatus").mockImplementation(async () => ({ ...liveIndex }));
    const dashboardSpy = vi.spyOn(bridge, "Dashboard");
    const localSpy = vi.spyOn(bridge, "LocalCodebases");
    const settingsSpy = vi.spyOn(bridge, "Settings");

    await act(async () => { root.render(createElement(ClientApp, { bridge })); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(1);
    expect(localSpy).not.toHaveBeenCalled();

    await act(async () => { clickNav("设置"); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(1);
    expect(localSpy).not.toHaveBeenCalled();
    await act(async () => {
      const btn = [...host.querySelectorAll<HTMLButtonElement>("button")].find(b => b.textContent?.includes("打开数据目录"))!;
      btn.click();
      await flushMicrotasks();
    });
    expect(dashboardSpy).toHaveBeenCalledTimes(1);
    expect(localSpy).not.toHaveBeenCalled();

    liveIndex = {
      ...liveIndex,
      recent: [{ path: "D:\\Work\\new-repo", state: "done", files: 2, chunks: 10, message: "", started_at: "2026-12-08T01:00:00Z", finished_at: "2026-12-08T01:00:10Z" }],
    };
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(localSpy).toHaveBeenCalledTimes(1);
    expect(dashboardSpy).toHaveBeenCalledTimes(1);
    expect(host.querySelector(".notification")?.textContent).toContain("代码库索引已更新");

    await act(async () => { clickNav("连接"); await flushMicrotasks(); });
    const settingsCalls = settingsSpy.mock.calls.length;
    await act(async () => { vi.advanceTimersByTime(30000); await flushMicrotasks(); });
    expect(settingsSpy.mock.calls.length).toBe(settingsCalls + 1);

    await act(async () => { clickNav("代码库"); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(2);
    expect(localSpy).toHaveBeenCalledTimes(2);

    liveStatus = { ...liveStatus, server_id: "bbbbbbbbcccccccc" };
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(3);
    expect(localSpy).toHaveBeenCalledTimes(3);

    liveStatus = { ...liveStatus, path: "offline", tray: "offline" };
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(host.textContent).toContain("未连接");
  });

  it("does not emit false completion notice when switching server_id with distinct histories", async () => {
    const bridge: ClientBridge = createMockClientBridge(new URLSearchParams("index=idle"));
    let liveStatus: ClientStatus = { ...(await bridge.Status()), server_id: "server-a" };
    let liveIndex: IndexStatus = {
      ...(await bridge.IndexStatus()),
      recent: [{ path: "D:\\Work\\repo-a", state: "done", files: 2, chunks: 10, message: "", started_at: "2026-12-08T01:00:00Z", finished_at: "2026-12-08T01:00:10Z" }],
    };
    vi.spyOn(bridge, "Status").mockImplementation(async () => ({ ...liveStatus }));
    vi.spyOn(bridge, "IndexStatus").mockImplementation(async () => ({ ...liveIndex }));

    await act(async () => { root.render(createElement(ClientApp, { bridge })); await flushMicrotasks(); });
    expect(host.querySelector(".notification")).toBeNull();

    // Switch pairing to server-b which already has historical completed repo-b.
    liveStatus = { ...liveStatus, server_id: "server-b" };
    liveIndex = {
      ...liveIndex,
      recent: [{ path: "D:\\Work\\repo-b", state: "done", files: 3, chunks: 15, message: "", started_at: "2026-12-08T02:00:00Z", finished_at: "2026-12-08T02:00:10Z" }],
    };
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(host.querySelector(".notification")).toBeNull();

    // A subsequent new completion on server-b does notify.
    liveIndex = {
      ...liveIndex,
      recent: [
        ...liveIndex.recent,
        { path: "D:\\Work\\repo-b2", state: "done", files: 4, chunks: 20, message: "", started_at: "2026-12-08T03:00:00Z", finished_at: "2026-12-08T03:00:10Z" },
      ],
    };
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(host.querySelector(".notification")?.textContent).toContain("代码库索引已更新");
  });
});

describe("standalone visibility-aware timers", () => {
  it("pauses FolderPicker listing and 6s notice timers while preserving state and refreshing once on resume", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("index=idle&reliability=1"));
    const locationsSpy = vi.spyOn(bridge, "Locations");
    const listSpy = vi.spyOn(bridge, "ListFolder");

    await act(async () => {
      root.render(createElement(FluentProvider, { theme: webLightTheme },
        createElement(FolderPicker, { bridge, close: vi.fn(), start: vi.fn(), busy: false, error: "", disabledReason: "" })));
      await flushMicrotasks();
    });
    expect(locationsSpy).toHaveBeenCalledTimes(1);
    const listAfterMount = listSpy.mock.calls.length;
    expect(listAfterMount).toBeGreaterThanOrEqual(1);

    const filterInput = document.querySelector<HTMLInputElement>('input[aria-label="筛选当前文件夹"]')!;
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
      setter.call(filterInput, "legacy");
      filterInput.dispatchEvent(new Event("input", { bubbles: true }));
      await flushMicrotasks();
    });

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(locationsSpy).toHaveBeenCalledTimes(1);
    expect(listSpy).toHaveBeenCalledTimes(listAfterMount);
    expect(filterInput.value).toBe("legacy");

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(locationsSpy).toHaveBeenCalledTimes(1);
    expect(listSpy).toHaveBeenCalledTimes(listAfterMount + 1);
  });

  it("pauses IndexProgress elapsed timer while hidden and recalculates from started_at on resume", async () => {
    vi.setSystemTime(new Date("2026-12-08T01:00:05Z"));
    const status: IndexStatus = {
      state: "indexing",
      path: "D:\\Work\\repo",
      percent: 40,
      files: 5,
      chunks: 20,
      message: "",
      started_at: "2026-12-08T01:00:00Z",
      finished_at: null,
      queue: [],
      recent: [],
    };
    await act(() => root.render(createElement(FluentProvider, { theme: webLightTheme },
      createElement(IndexProgress, { status, cancel: vi.fn(), removeQueued: vi.fn(), busy: false }))));
    expect(host.querySelector(".index-elapsed")?.textContent).toContain("5 秒");

    await act(() => sendNativeVisibility(false));
    await act(() => vi.advanceTimersByTime(10000));
    expect(host.querySelector(".index-elapsed")?.textContent).toContain("5 秒");

    await act(() => sendNativeVisibility(true));
    expect(host.querySelector(".index-elapsed")?.textContent).toContain("15 秒");
  });
});
