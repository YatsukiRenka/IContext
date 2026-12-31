import { useCallback, useEffect, useRef, useState } from "react";
import { useI18n } from "./i18n";

function readNativeHidden(): boolean {
  const hidden = document.documentElement.dataset.icontextHidden;
  if (hidden === "true") return true;
  if (hidden === "false") return false;
  return new URLSearchParams(window.location.search).get("probe") === "1";
}

export function useDocumentVisible(): boolean {
  const [docHidden, setDocHidden] = useState(() => Boolean(document.hidden));
  const [nativeHidden, setNativeHidden] = useState(readNativeHidden);

  useEffect(() => {
    setDocHidden(Boolean(document.hidden));
    setNativeHidden(readNativeHidden());
    const onVisibilityChange = () => setDocHidden(Boolean(document.hidden));
    const onNativeVisibility = (event: Event) => {
      setNativeHidden(!Boolean((event as CustomEvent).detail));
    };
    document.addEventListener("visibilitychange", onVisibilityChange);
    window.addEventListener("icontext:visibility", onNativeVisibility);
    return () => {
      document.removeEventListener("visibilitychange", onVisibilityChange);
      window.removeEventListener("icontext:visibility", onNativeVisibility);
    };
  }, []);

  const visible = !docHidden && !nativeHidden;
  useEffect(() => {
    document.documentElement.dataset.icontextPaused = visible ? "false" : "true";
  }, [visible]);

  return visible;
}

export function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const media = window.matchMedia(query);
    const change = () => setMatches(media.matches);
    change();
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, [query]);
  return matches;
}

export interface PollingOptions {
  active?: boolean;
  bootstrapWhenHidden?: boolean;
}

export function usePolling<T>(load: () => Promise<T>, interval: number, enabled = true, options?: PollingOptions) {
  const { t } = useI18n();
  const tRef = useRef(t);
  tRef.current = t;
  const visible = useDocumentVisible();
  const active = options?.active ?? true;
  const bootstrapWhenHidden = options?.bootstrapWhenHidden ?? false;
  const [result, setResult] = useState<{ load: () => Promise<T>; data: T | null; error: string }>({
    load,
    data: null,
    error: "",
  });
  const [refreshing, setRefreshing] = useState(false);
  const current = useRef(0);
  const pending = useRef(false);
  const queuedMode = useRef<"none" | "active" | "visible">("none");
  const bootstrapped = useRef(false);
  const loadRef = useRef(load);
  loadRef.current = load;
  const eligibilityRef = useRef({ enabled, active, visible, bootstrapWhenHidden });
  eligibilityRef.current = { enabled, active, visible, bootstrapWhenHidden };

  const executeLoad = useCallback(async (): Promise<boolean> => {
    if (pending.current) return false;
    const generation = current.current;
    const runLoad = loadRef.current;
    pending.current = true;
    bootstrapped.current = true;
    setRefreshing(true);
    let ok = false;
    try {
      const next = await runLoad();
      if (generation !== current.current) return false;
      setResult({ load: runLoad, data: next, error: "" });
      ok = true;
    } catch (error) {
      if (generation !== current.current) return false;
      const message = tRef.current(error instanceof Error ? error.message : "无法读取应用数据");
      setResult(prev => ({ load: runLoad, data: prev.load === runLoad ? prev.data : null, error: message }));
    } finally {
      if (generation === current.current) {
        pending.current = false;
        const followUp = queuedMode.current;
        queuedMode.current = "none";
        const e = eligibilityRef.current;
        const canFollowUp = followUp === "active"
          ? e.enabled && e.active && e.visible
          : followUp === "visible"
            ? e.enabled && e.visible
            : false;
        if (canFollowUp) {
          void executeLoad();
        } else {
          setRefreshing(false);
        }
      }
    }
    return ok;
  }, []);

  const refresh = useCallback(async () => {
    const e = eligibilityRef.current;
    if (!e.enabled || !e.active || !e.visible || pending.current) return;
    await executeLoad();
  }, [executeLoad]);

  const refreshOnce = useCallback(async () => {
    const e = eligibilityRef.current;
    if (!e.enabled || !e.visible) return;
    if (pending.current) {
      if (queuedMode.current === "none") queuedMode.current = "visible";
      return;
    }
    await executeLoad();
  }, [executeLoad]);

  const refreshBootstrap = useCallback(async (): Promise<boolean> => {
    const e = eligibilityRef.current;
    if (!e.enabled || !e.active || !e.bootstrapWhenHidden || pending.current) return false;
    return executeLoad();
  }, [executeLoad]);

  useEffect(() => {
    current.current++;
    pending.current = false;
    queuedMode.current = "none";
    bootstrapped.current = false;
    setResult({ load, data: null, error: "" });
    setRefreshing(false);
    return () => {
      current.current++;
      pending.current = false;
      queuedMode.current = "none";
    };
  }, [load, enabled]);

  useEffect(() => {
    if (!enabled || !active) return;
    if (!visible) {
      if (bootstrapWhenHidden && !bootstrapped.current) {
        void executeLoad();
      }
      return;
    }
    if (pending.current) {
      queuedMode.current = "active";
    } else {
      void executeLoad();
    }
    const timer = window.setInterval(() => {
      if (!pending.current) void executeLoad();
    }, interval);
    return () => clearInterval(timer);
  }, [load, enabled, active, visible, interval, bootstrapWhenHidden, executeLoad]);

  const stale = !enabled || result.load !== load;
  const data = stale ? null : result.data;
  const error = stale ? "" : result.error;
  return { data, error, refreshing: stale ? false : refreshing, refresh, refreshOnce, refreshBootstrap };
}

export function useVisibilityTimeout(active: boolean, key: unknown, delayMs: number, onExpire: () => void): void {
  const visible = useDocumentVisible();
  const onExpireRef = useRef(onExpire);
  onExpireRef.current = onExpire;
  const stateRef = useRef<{ key: unknown; remaining: number }>({ key: undefined, remaining: delayMs });

  useEffect(() => {
    if (!active) {
      stateRef.current = { key: undefined, remaining: delayMs };
      return;
    }
    if (stateRef.current.key !== key) {
      stateRef.current = { key, remaining: delayMs };
    }
    if (!visible) return;
    const started = Date.now();
    const timer = window.setTimeout(() => {
      if (stateRef.current.key === key) {
        stateRef.current.remaining = 0;
        onExpireRef.current();
      }
    }, Math.max(0, stateRef.current.remaining));
    return () => {
      clearTimeout(timer);
      if (stateRef.current.key === key) {
        const elapsed = Math.max(0, Date.now() - started);
        stateRef.current.remaining = Math.max(0, stateRef.current.remaining - elapsed);
      }
    };
  }, [active, key, delayMs, visible]);
}

export function useCountUp(value: number, duration = 480): number {
  const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");
  const visible = useDocumentVisible();
  const [displayed, setDisplayed] = useState(value);
  const previous = useRef(value);
  useEffect(() => {
    const from = previous.current;
    previous.current = value;
    if (reduced || !visible || !Number.isFinite(value) || !Number.isFinite(from) || from === value) {
      setDisplayed(value);
      return;
    }
    const start = performance.now();
    let frame = 0;
    const animate = (time: number) => {
      const progress = Math.min((time - start) / duration, 1);
      setDisplayed(from + (value - from) * (1 - Math.pow(1 - progress, 3)));
      if (progress < 1) frame = requestAnimationFrame(animate);
    };
    frame = requestAnimationFrame(animate);
    return () => cancelAnimationFrame(frame);
  }, [value, duration, reduced, visible]);
  return displayed;
}
