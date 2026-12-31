// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { chartGeometry, Sparkline, TimeChart } from "./charts";
import type { ChartSeries } from "./charts";
import { DashboardCharts } from "./dashboard";
import { mockDashboard } from "./mock";
import type { Dashboard, DashboardRange } from "./types";

let host: HTMLDivElement;
let root: Root;
let observerCallbacks: ResizeObserverCallback[] = [];
const observeSpy = vi.fn();
const disconnectSpy = vi.fn();

class FakeResizeObserver {
  constructor(callback: ResizeObserverCallback) {
    observerCallbacks.push(callback);
  }
  observe(target: Element) { observeSpy(target); }
  unobserve() {}
  disconnect() { disconnectSpy(); }
}

function triggerResize(width: number) {
  for (const callback of observerCallbacks) {
    callback([{ contentRect: { width } } as ResizeObserverEntry], {} as ResizeObserver);
  }
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  observerCallbacks = [];
  observeSpy.mockClear();
  disconnectSpy.mockClear();
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(() => root.unmount());
  host.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function render(node: React.ReactNode) {
  await act(() => root.render(createElement(FluentProvider, { theme: webLightTheme }, node)));
}

describe("chart geometry memoization", () => {
  it("reuses DashboardCharts and TimeChart geometry across unrelated renders and interactions", async () => {
    const spy = vi.spyOn(chartGeometry, "timeChart");
    const data: Dashboard = mockDashboard("1h");
    const view = (range: DashboardRange, tick: number, nextData: Dashboard) =>
      createElement("div", { "data-tick": tick }, createElement(DashboardCharts, { data: nextData, range }));

    await render(view("1h", 0, data));
    expect(spy).toHaveBeenCalledTimes(3);

    await render(view("1h", 1, data));
    await render(view("1h", 2, { ...data, kpi: { ...data.kpi, token_rate: 999 } }));
    expect(spy).toHaveBeenCalledTimes(3);

    const svg = host.querySelector(".time-chart svg")!;
    vi.spyOn(svg, "getBoundingClientRect").mockReturnValue({ left: 0, width: 300, top: 0, height: 132, right: 300, bottom: 132, x: 0, y: 0, toJSON: () => ({}) });
    await act(() => { svg.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, cancelable: true, clientX: 120, pointerType: "mouse" })); });
    expect(host.querySelector(".chart-tooltip")).not.toBeNull();
    await act(() => { svg.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true })); });
    await act(() => { svg.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true })); });
    await act(() => { svg.dispatchEvent(new KeyboardEvent("keydown", { key: "Home", bubbles: true })); });
    await act(() => { svg.dispatchEvent(new KeyboardEvent("keydown", { key: "End", bubbles: true })); });
    expect(spy).toHaveBeenCalledTimes(3);

    await act(() => triggerResize(520));
    expect(spy).toHaveBeenCalledTimes(6);

    await render(view("6h", 3, data));
    expect(spy).toHaveBeenCalledTimes(9);

    const updated: Dashboard = {
      ...data,
      series: {
        ...data.series,
        token_rate: [...data.series.token_rate, [data.series.token_rate.at(-1)![0] + 30, 500]],
      },
    };
    await render(view("6h", 4, updated));
    expect(spy).toHaveBeenCalledTimes(10);
  });

  it("attaches ResizeObserver when a TimeChart transitions from empty to populated", async () => {
    const empty: ChartSeries[] = [{ name: "Token", data: [] }];
    await render(createElement(TimeChart, { series: empty, range: "1h", label: "Token 吞吐", unit: "tok/s" }));
    expect(host.textContent).toContain("所选时段暂无数据");
    expect(observeSpy).not.toHaveBeenCalled();

    const populated: ChartSeries[] = [{ name: "Token", data: [[1700000000, 10], [1700000030, 20]] }];
    await render(createElement(TimeChart, { series: populated, range: "1h", label: "Token 吞吐", unit: "tok/s" }));
    expect(observeSpy).toHaveBeenCalledTimes(1);
    await act(() => triggerResize(480));
    expect(host.querySelector("svg")?.getAttribute("viewBox")).toBe("0 0 480 132");
  });

  it("memoizes Sparkline geometry by values reference", async () => {
    const spy = vi.spyOn(chartGeometry, "sparkline");
    const values = [2.1, 2.5, 3.0];
    await render(createElement(Sparkline, { values, label: "RTT" }));
    expect(spy).toHaveBeenCalledTimes(1);

    await render(createElement(Sparkline, { values, label: "RTT" }));
    expect(spy).toHaveBeenCalledTimes(1);

    await render(createElement(Sparkline, { values: [2.1, 2.5, 3.8], label: "RTT" }));
    expect(spy).toHaveBeenCalledTimes(2);
  });
});
