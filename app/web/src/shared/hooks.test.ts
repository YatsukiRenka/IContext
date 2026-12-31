// @vitest-environment happy-dom
import { act, createElement, useEffect } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useCountUp, useDocumentVisible, usePolling, useVisibilityTimeout } from "./hooks";
import type { PollingOptions } from "./hooks";

let host: HTMLDivElement;
let root: Root;

function setDocumentHidden(hidden: boolean) {
  Object.defineProperty(document, "hidden", { configurable: true, value: hidden });
  document.dispatchEvent(new Event("visibilitychange"));
}

function sendNativeVisibility(visible: boolean) {
  document.documentElement.dataset.icontextHidden = visible ? "false" : "true";
  window.dispatchEvent(new CustomEvent("icontext:visibility", { detail: visible }));
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

async function flushMicrotasks(count = 4) {
  for (let i = 0; i < count; i++) await Promise.resolve();
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  delete document.documentElement.dataset.icontextHidden;
  delete document.documentElement.dataset.icontextPaused;
  Object.defineProperty(document, "hidden", { configurable: true, value: false });
  window.history.replaceState(null, "", "/");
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

describe("useDocumentVisible", () => {
  it("tracks document.hidden, native dataset/event, and probe default", async () => {
    const seen: boolean[] = [];
    function Probe() {
      const visible = useDocumentVisible();
      seen.push(visible);
      return createElement("span", {}, String(visible));
    }
    window.history.replaceState(null, "", "/?probe=1");
    await act(() => root.render(createElement(Probe)));
    expect(host.textContent).toBe("false");
    expect(document.documentElement.dataset.icontextPaused).toBe("true");

    await act(() => sendNativeVisibility(true));
    expect(host.textContent).toBe("true");
    expect(document.documentElement.dataset.icontextPaused).toBe("false");

    await act(() => setDocumentHidden(true));
    expect(host.textContent).toBe("false");
    expect(document.documentElement.dataset.icontextPaused).toBe("true");

    await act(() => sendNativeVisibility(false));
    await act(() => setDocumentHidden(false));
    expect(host.textContent).toBe("false");

    await act(() => sendNativeVisibility(true));
    expect(host.textContent).toBe("true");
    expect(document.documentElement.dataset.icontextPaused).toBe("false");
    expect(seen.length).toBeGreaterThan(0);
  });

  it("prefers explicit dataset.icontextHidden over ?probe=1 and removes listeners on unmount", async () => {
    window.history.replaceState(null, "", "/?probe=1");
    document.documentElement.dataset.icontextHidden = "false";
    const docRemove = vi.spyOn(document, "removeEventListener");
    const winRemove = vi.spyOn(window, "removeEventListener");
    function Probe() {
      return createElement("span", {}, String(useDocumentVisible()));
    }
    await act(() => root.render(createElement(Probe)));
    expect(host.textContent).toBe("true");
    expect(document.documentElement.dataset.icontextPaused).toBe("false");

    await act(() => root.unmount());
    root = createRoot(host);
    expect(docRemove).toHaveBeenCalledWith("visibilitychange", expect.any(Function));
    expect(winRemove).toHaveBeenCalledWith("icontext:visibility", expect.any(Function));
  });
});

describe("usePolling", () => {
  it("skips initial fetch when hidden unless bootstrapWhenHidden is set and creates no interval", async () => {
    sendNativeVisibility(false);
    const hiddenLoad = vi.fn(async () => "value");
    const bootLoad = vi.fn(async () => "boot");
    let bootResult: ReturnType<typeof usePolling<string>> | undefined;
    function Probe({ options }: { options?: PollingOptions }) {
      usePolling(hiddenLoad, 2000, true, options);
      bootResult = usePolling(bootLoad, 2000, true, { bootstrapWhenHidden: true });
      return null;
    }
    await act(async () => { root.render(createElement(Probe)); await flushMicrotasks(); });
    expect(hiddenLoad).toHaveBeenCalledTimes(0);
    expect(bootLoad).toHaveBeenCalledTimes(1);
    expect(bootResult?.data).toBe("boot");

    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(hiddenLoad).toHaveBeenCalledTimes(0);
    expect(bootLoad).toHaveBeenCalledTimes(1);

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(hiddenLoad).toHaveBeenCalledTimes(1);
    expect(bootLoad).toHaveBeenCalledTimes(2);

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(hiddenLoad).toHaveBeenCalledTimes(1);
    expect(bootLoad).toHaveBeenCalledTimes(2);
  });

  it("preserves cached data and error across hide/inactive transitions and avoids duplicate intervals", async () => {
    let calls = 0;
    const load = vi.fn(async () => {
      calls++;
      if (calls === 2) throw new Error("temporary failure");
      return "payload-" + calls;
    });
    let snapshot: ReturnType<typeof usePolling<string>> | undefined;
    function Probe({ active }: { active: boolean }) {
      snapshot = usePolling(load, 2000, true, { active });
      return createElement("div", {}, (snapshot.data ?? "none") + "|" + snapshot.error);
    }
    await act(async () => { root.render(createElement(Probe, { active: true })); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);
    expect(snapshot?.data).toBe("payload-1");

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);
    expect(snapshot?.data).toBe("payload-1");

    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(2);
    expect(snapshot?.data).toBe("payload-1");
    expect(snapshot?.error).toBe("temporary failure");

    await act(async () => { root.render(createElement(Probe, { active: false })); });
    await act(async () => { vi.advanceTimersByTime(10000); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(2);
    expect(snapshot?.data).toBe("payload-1");
    expect(snapshot?.error).toBe("temporary failure");

    await act(async () => { root.render(createElement(Probe, { active: true })); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(3);
    expect(snapshot?.data).toBe("payload-3");
    expect(snapshot?.error).toBe("");

    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(4);
    await act(async () => { vi.advanceTimersByTime(2000); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(5);
  });

  it("coalesces visibility resume during an in-flight request into at most one follow-up", async () => {
    const first = deferred<string>();
    const second = deferred<string>();
    const queue = [first, second];
    const load = vi.fn(() => {
      const next = queue.shift();
      return next ? next.promise : Promise.resolve("extra");
    });
    let snapshot: ReturnType<typeof usePolling<string>> | undefined;
    function Probe() {
      snapshot = usePolling(load, 10000, true);
      return null;
    }
    await act(async () => { root.render(createElement(Probe)); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);
    expect(snapshot?.refreshing).toBe(true);

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { sendNativeVisibility(true); });
    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { sendNativeVisibility(true); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);

    await act(async () => { first.resolve("one"); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(2);
    expect(snapshot?.refreshing).toBe(true);

    await act(async () => { second.resolve("two"); await flushMicrotasks(); });
    expect(snapshot?.data).toBe("two");
    expect(snapshot?.refreshing).toBe(false);
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("cancels queued follow-up if hidden again before in-flight completion", async () => {
    const first = deferred<string>();
    const load = vi.fn(() => first.promise);
    let snapshot: ReturnType<typeof usePolling<string>> | undefined;
    function Probe() {
      snapshot = usePolling(load, 10000, true);
      return null;
    }
    await act(async () => { root.render(createElement(Probe)); await flushMicrotasks(); });
    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { sendNativeVisibility(true); });
    await act(async () => { sendNativeVisibility(false); await flushMicrotasks(); });
    await act(async () => { first.resolve("one"); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);
    expect(snapshot?.refreshing).toBe(false);
  });

  it("resets on load/enabled change, rejects stale promises, and enforces manual refresh eligibility", async () => {
    const stale = deferred<string>();
    const fresh = deferred<string>();
    const loadA = vi.fn(() => stale.promise);
    const loadB = vi.fn(() => fresh.promise);
    let snapshot: ReturnType<typeof usePolling<string>> | undefined;
    function Probe({ load, enabled, active }: { load: () => Promise<string>; enabled: boolean; active: boolean }) {
      snapshot = usePolling(load, 5000, enabled, { active });
      return null;
    }

    await act(async () => { root.render(createElement(Probe, { load: loadA, enabled: true, active: true })); await flushMicrotasks(); });
    expect(snapshot?.refreshing).toBe(true);

    await act(async () => { root.render(createElement(Probe, { load: loadB, enabled: true, active: false })); await flushMicrotasks(); });
    expect(snapshot?.data).toBeNull();
    expect(snapshot?.refreshing).toBe(false);
    expect(loadB).toHaveBeenCalledTimes(0);

    await act(async () => { stale.resolve("stale"); await flushMicrotasks(); });
    expect(snapshot?.data).toBeNull();

    await act(async () => { await snapshot?.refresh(); await flushMicrotasks(); });
    expect(loadB).toHaveBeenCalledTimes(0);

    await act(async () => { void snapshot?.refreshOnce(); await flushMicrotasks(); });
    expect(loadB).toHaveBeenCalledTimes(1);
    await act(async () => { fresh.resolve("fresh"); await flushMicrotasks(); });
    expect(snapshot?.data).toBe("fresh");

    const disabledLoad = vi.fn(async () => "nope");
    await act(async () => { root.render(createElement(Probe, { load: disabledLoad, enabled: false, active: true })); await flushMicrotasks(); });
    expect(snapshot?.data).toBeNull();
    await act(async () => { await snapshot?.refreshOnce(); await flushMicrotasks(); });
    expect(disabledLoad).toHaveBeenCalledTimes(0);
  });

  it("ignores late completion after unmount and suppresses overlapping interval ticks", async () => {
    const req = deferred<string>();
    const load = vi.fn(() => req.promise);
    function Probe() {
      usePolling(load, 1000, true);
      return null;
    }
    await act(async () => { root.render(createElement(Probe)); await flushMicrotasks(); });
    await act(async () => { vi.advanceTimersByTime(5000); await flushMicrotasks(); });
    expect(load).toHaveBeenCalledTimes(1);
    await act(async () => { root.unmount(); req.resolve("late"); await flushMicrotasks(); });
    root = createRoot(host);
  });

  it("synchronously hides stale data and error on the very first render after load or enabled changes", async () => {
    const loadA = vi.fn(async () => "server-a");
    const loadB = vi.fn(async () => "server-b");
    const loadErr = vi.fn(async () => { throw new Error("boom-a"); });
    const duringRender: Array<{ id: string; data: string | null; error: string; refreshing: boolean }> = [];
    const duringEffect: Array<{ id: string; data: string | null; error: string }> = [];
    let snap: ReturnType<typeof usePolling<string>> | undefined;

    function Consumer({ id, load, enabled }: { id: string; load: () => Promise<string>; enabled: boolean }) {
      const state = usePolling(load, 10000, enabled);
      snap = state;
      duringRender.push({ id, data: state.data, error: state.error, refreshing: state.refreshing });
      useEffect(() => {
        duringEffect.push({ id, data: state.data, error: state.error });
      }, [id, state.data, state.error]);
      return null;
    }

    await act(async () => { root.render(createElement(Consumer, { id: "A", load: loadA, enabled: true })); await flushMicrotasks(); });
    expect(snap?.data).toBe("server-a");

    duringRender.length = 0;
    duringEffect.length = 0;
    await act(async () => { root.render(createElement(Consumer, { id: "B", load: loadB, enabled: true })); await flushMicrotasks(); });
    expect(duringRender[0]).toEqual({ id: "B", data: null, error: "", refreshing: false });
    expect(duringEffect[0]).toEqual({ id: "B", data: null, error: "" });
    expect(snap?.data).toBe("server-b");

    await act(async () => { root.render(createElement(Consumer, { id: "E", load: loadErr, enabled: true })); await flushMicrotasks(); });
    expect(snap?.error).toBe("boom-a");

    duringRender.length = 0;
    duringEffect.length = 0;
    await act(async () => { root.render(createElement(Consumer, { id: "off", load: loadErr, enabled: false })); await flushMicrotasks(); });
    expect(duringRender[0]).toEqual({ id: "off", data: null, error: "", refreshing: false });
    expect(duringEffect[0]).toEqual({ id: "off", data: null, error: "" });
  });
});

describe("useCountUp and useVisibilityTimeout", () => {
  it("cancels rAF and snaps directly when hidden without replaying on resume", async () => {
    const frames = new Map<number, FrameRequestCallback>();
    let nextId = 0;
    const cancelSpy = vi.spyOn(window, "cancelAnimationFrame").mockImplementation(id => { frames.delete(id); });
    vi.spyOn(window, "requestAnimationFrame").mockImplementation(cb => {
      const id = ++nextId;
      frames.set(id, cb);
      return id;
    });
    const listeners = new Set<() => void>();
    const mq = {
      matches: false,
      addEventListener: vi.fn((_event: string, cb: () => void) => { listeners.add(cb); }),
      removeEventListener: vi.fn((_event: string, cb: () => void) => { listeners.delete(cb); }),
    };
    vi.stubGlobal("matchMedia", vi.fn(() => mq));

    function Probe({ value }: { value: number }) {
      return createElement("span", {}, String(useCountUp(value, 480)));
    }
    await act(() => root.render(createElement(Probe, { value: 0 })));
    await act(() => root.render(createElement(Probe, { value: 100 })));
    expect(frames.size).toBe(1);

    await act(() => sendNativeVisibility(false));
    expect(cancelSpy).toHaveBeenCalled();
    expect(frames.size).toBe(0);
    expect(host.textContent).toBe("100");

    await act(() => root.render(createElement(Probe, { value: 250 })));
    expect(frames.size).toBe(0);
    expect(host.textContent).toBe("250");

    await act(() => sendNativeVisibility(true));
    expect(frames.size).toBe(0);
    expect(host.textContent).toBe("250");

    mq.matches = true;
    await act(() => { listeners.forEach(cb => cb()); });
    await act(() => root.render(createElement(Probe, { value: 300 })));
    expect(frames.size).toBe(0);
    expect(host.textContent).toBe("300");
  });

  it("pauses dismissal timer while hidden and resumes remaining time on show", async () => {
    const expire = vi.fn();
    function Probe({ active, id }: { active: boolean; id: number }) {
      useVisibilityTimeout(active, id, 7000, expire);
      return null;
    }
    await act(() => root.render(createElement(Probe, { active: true, id: 1 })));
    await act(() => vi.advanceTimersByTime(3000));
    expect(expire).not.toHaveBeenCalled();

    await act(async () => { sendNativeVisibility(false); });
    await act(async () => { vi.advanceTimersByTime(15000); });
    expect(expire).not.toHaveBeenCalled();

    await act(async () => { sendNativeVisibility(true); });
    await act(async () => { vi.advanceTimersByTime(3999); });
    expect(expire).not.toHaveBeenCalled();
    await act(async () => { vi.advanceTimersByTime(1); });
    expect(expire).toHaveBeenCalledTimes(1);

    expire.mockClear();
    await act(() => root.render(createElement(Probe, { active: true, id: 2 })));
    await act(() => vi.advanceTimersByTime(6999));
    expect(expire).not.toHaveBeenCalled();
    await act(() => vi.advanceTimersByTime(1));
    expect(expire).toHaveBeenCalledTimes(1);
  });
});
