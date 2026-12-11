import { useCallback, useEffect, useRef, useState } from "react";
import { useI18n } from "./i18n";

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

export function usePolling<T>(load: () => Promise<T>, interval: number, enabled = true) {
  const { t } = useI18n();
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const current = useRef(0);
  const pending = useRef(false);

  const refresh = useCallback(async () => {
    if (!enabled || pending.current) return;
    const generation = current.current;
    pending.current = true;
    setRefreshing(true);
    try {
      const next = await load();
      if (generation !== current.current) return;
      setData(next);
      setError("");
    } catch (error) {
      if (generation !== current.current) return;
      setError(t(error instanceof Error ? error.message : "无法读取应用数据"));
    } finally {
      if (generation === current.current) {
        pending.current = false;
        setRefreshing(false);
      }
    }
  }, [load, enabled, t]);

  useEffect(() => {
    current.current++;
    pending.current = false;
    setData(null);
    setError("");
    if (!enabled) { setRefreshing(false); return; }
    void refresh();
    const timer = window.setInterval(() => void refresh(), interval);
    return () => { current.current++; clearInterval(timer); };
  }, [refresh, interval, enabled]);

  return { data, error, refreshing, refresh };
}

export function useCountUp(value: number, duration = 480): number {
  const reduced = useMediaQuery("(prefers-reduced-motion: reduce)");
  const [displayed, setDisplayed] = useState(value);
  const previous = useRef(value);
  useEffect(() => {
    const from = previous.current;
    previous.current = value;
    if (reduced || !Number.isFinite(value)) {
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
  }, [value, duration, reduced]);
  return displayed;
}
