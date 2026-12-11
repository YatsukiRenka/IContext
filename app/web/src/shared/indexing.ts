import type { ClientStatus, Codebase, CodebaseRow, IndexState, LocalCodebase } from "./types";
import { folderPathKey } from "./folders";
import { translate } from "./i18n";
import type { Locale } from "./i18n";

export const codebasePathKey = folderPathKey;
export const isIndexRunning = (state: IndexState | undefined) => state === "starting" || state === "indexing";
export const indexPercent = (value: number) => Number.isFinite(value) ? Math.min(Math.max(value, 0), 100) : 0;
export const formatIndexProgress = (value: number, locale: Locale = "zh-CN") => indexPercent(value).toLocaleString(locale, { maximumFractionDigits: 1 }) + "%";

export function formatIndexElapsed(start: string | null, finish: string | null, now = Date.now(), locale: Locale = "zh-CN"): string {
  const t = (key: string, vars: Record<string, string | number>) => translate(locale, key, vars);
  const from = start ? Date.parse(start) : NaN;
  const until = finish ? Date.parse(finish) : now;
  const seconds = Number.isFinite(from) && Number.isFinite(until) ? Math.max(Math.floor((until - from) / 1000), 0) : 0;
  if (seconds < 60) return t("{count} 秒", { count: seconds });
  if (seconds < 3600) return t("{minutes} 分 {seconds} 秒", { minutes: Math.floor(seconds / 60), seconds: seconds % 60 });
  return t("{hours} 小时 {minutes} 分 {seconds} 秒", { hours: Math.floor(seconds / 3600), minutes: Math.floor(seconds / 60) % 60, seconds: seconds % 60 });
}

export function mergeCodebases(server: Codebase[], local: LocalCodebase[], locale: Locale = "zh-CN"): CodebaseRow[] {
  const rows = new Map<string, CodebaseRow>();
  for (const row of server) rows.set(codebasePathKey(row.path), { ...row });
  for (const entry of local) {
    if (!entry.exists) continue;
    const key = codebasePathKey(entry.path);
    const existing = rows.get(key);
    rows.set(key, { ...(existing ?? { path: entry.path, collection: "", chunks: entry.chunks, write_rate: 0 }), local: { ...entry } });
  }
  return [...rows.values()].sort((left, right) => Number(Boolean(right.local)) - Number(Boolean(left.local)) || left.path.localeCompare(right.path, locale, { numeric: true }));
}

export function indexUnavailableReason(status: ClientStatus, locale: Locale = "zh-CN"): string {
  if (!status.paired || !status.running || status.path === "offline") return translate(locale, "客户端未连接服务端，连接后才能添加或重建索引。");
  const ready = ["milvus", "embed"].every(target => status.listeners.some(listener => listener.target === target && listener.enabled && listener.listening));
  return ready ? "" : translate(locale, "Milvus 或 Embedding 本地端口未就绪，请在“连接”页检查。");
}
