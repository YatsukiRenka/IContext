// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import ServerApp from "../server/app";
import { LiveBadge } from "./components";
import { LogsPage } from "./logs-page";
import { createMockBridge, mockDashboard } from "./mock";
import type { Dashboard, ServerBridge } from "./types";

let host: HTMLDivElement;
let root: Root;

function sendNativeVisibility(visible: boolean) {
  document.documentElement.dataset.icontextHidden = visible ? "false" : "true";
  window.dispatchEvent(new CustomEvent("icontext:visibility", { detail: visible }));
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(res => { resolve = res; });
  return { promise, resolve };
}

async function flushMicrotasks(count = 6) {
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

describe("visibility UI contracts", () => {
  it("sets data-paused on LiveBadge and root element", async () => {
    await act(() => root.render(createElement(FluentProvider, { theme: webLightTheme }, createElement(LiveBadge, { children: "实时更新" }))));
    expect(host.querySelector(".live-badge")?.getAttribute("data-paused")).toBe("false");
    expect(document.documentElement.dataset.icontextPaused).toBe("false");

    await act(() => sendNativeVisibility(false));
    expect(host.querySelector(".live-badge")?.getAttribute("data-paused")).toBe("true");
    expect(document.documentElement.dataset.icontextPaused).toBe("true");
  });

  it("pauses LogsPage polling while hidden and preserves selected source and lines", async () => {
    const bridge = createMockBridge();
    const indexLogs = vi.fn(async () => ({ lines: ["2026-12-08 01:00:00 [mcp-index] cached line"], error: "" }));
    const logBridge = { ...bridge, IndexLogs: indexLogs };
    await act(async () => {
      root.render(createElement(FluentProvider, { theme: webLightTheme }, createElement(LogsPage, { bridge: logBridge, notify: vi.fn() })));
      await flushMicrotasks();
    });

    const select = host.querySelector<HTMLSelectElement>('select[aria-label="日志来源"]')!;
    await act(async () => {
      select.value = "index";
      select.dispatchEvent(new Event("change", { bubbles: true }));
      await flushMicrotasks();
    });
    expect(indexLogs).toHaveBeenCalledTimes(1);
    expect(host.querySelector(".log-viewport")?.textContent).toContain("cached line");

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(indexLogs).toHaveBeenCalledTimes(1);
    expect(select.value).toBe("index");
    expect(host.querySelector(".log-viewport")?.textContent).toContain("cached line");

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(indexLogs).toHaveBeenCalledTimes(2);
  });
});

describe("ServerApp page-aware polling and lifecycle", () => {
  it("polls Dashboard only on overview/codebases, reuses data across them, and guards refresh", async () => {
    const bridge: ServerBridge = createMockBridge();
    const statusSpy = vi.spyOn(bridge, "Status");
    const dashboardSpy = vi.spyOn(bridge, "Dashboard");

    await act(async () => { root.render(createElement(ServerApp, { bridge })); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(1);
    expect(dashboardSpy).toHaveBeenCalledTimes(1);

    await act(async () => { clickNav("代码库"); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(1);

    await act(async () => { clickNav("设置"); });
    await act(async () => { vi.advanceTimersByTime(30000); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(1);
    const statusBeforeHide = statusSpy.mock.calls.length;
    expect(statusBeforeHide).toBeGreaterThan(1);

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(20000); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(statusBeforeHide);
    expect(dashboardSpy).toHaveBeenCalledTimes(1);

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(statusSpy).toHaveBeenCalledTimes(statusBeforeHide + 1);
    expect(dashboardSpy).toHaveBeenCalledTimes(1);

    await act(async () => { clickNav("概览"); await flushMicrotasks(); });
    expect(dashboardSpy).toHaveBeenCalledTimes(2);
  });

  it("ignores stale dashboard response after range change and pauses 7s notice when hidden", async () => {
    const bridge: ServerBridge = createMockBridge();
    const slow = deferred<Dashboard>();
    let first = true;
    vi.spyOn(bridge, "Dashboard").mockImplementation(async range => {
      if (range === "1h" && first) {
        first = false;
        return mockDashboard("1h");
      }
      if (range === "6h") return slow.promise;
      return mockDashboard(range);
    });

    await act(async () => { root.render(createElement(ServerApp, { bridge })); await flushMicrotasks(); });
    const tabs = [...host.querySelectorAll<HTMLButtonElement>(".range-selector [role='tab']")];
    await act(async () => { tabs.find(t => t.textContent?.includes("6 小时"))!.click(); await flushMicrotasks(); });
    await act(async () => { tabs.find(t => t.textContent?.includes("24 小时"))!.click(); await flushMicrotasks(); });
    await act(async () => { slow.resolve({ ...mockDashboard("6h"), kpi: { ...mockDashboard("6h").kpi, chunks: 999999 } }); await flushMicrotasks(); });
    expect(host.textContent).not.toContain("999.9k");
    expect(host.textContent).not.toContain("1000k");

    await act(async () => { clickNav("设置"); await flushMicrotasks(); });
    await act(async () => {
      const btn = [...host.querySelectorAll<HTMLButtonElement>("button")].find(b => b.textContent?.includes("打开数据目录"))!;
      btn.click();
      await flushMicrotasks();
    });
    expect(host.querySelector(".notification")).not.toBeNull();
    await act(async () => { vi.advanceTimersByTime(3000); });
    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(20000); });
    expect(host.querySelector(".notification")).not.toBeNull();
    await act(async () => { sendNativeVisibility(true); });
    await act(async () => { vi.advanceTimersByTime(4000); });
    expect(host.querySelector(".notification")).toBeNull();
  });
});
