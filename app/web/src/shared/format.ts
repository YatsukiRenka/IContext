import { translate } from "./i18n";
import type { Locale } from "./i18n";

export const formatNumber = (value: number, locale: Locale = "zh-CN") => Number.isFinite(value) && value >= 0
  ? new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }).format(value) : "—";
export const formatDecimal = (value: number, digits = 1, locale: Locale = "zh-CN") => Number.isFinite(value)
  ? value.toLocaleString(locale, { maximumFractionDigits: digits }) : "—";

export function formatCompact(value: number, locale: Locale = "zh-CN"): string {
  if (!Number.isFinite(value) || value < 0) return "—";
  if (locale === "en") return new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: value >= 1000000 ? 1 : 2 }).format(value);
  if (value >= 100000000 || Math.round(value / 10000 * 100) >= 1000000) return formatDecimal(value / 100000000, value >= 10000000000 ? 1 : 2, locale) + "亿";
  if (value >= 10000) return formatDecimal(value / 10000, value >= 10000000 ? 0 : value >= 1000000 ? 1 : 2, locale) + "万";
  return formatNumber(value, locale);
}

export function formatBytes(value: number, locale: Locale = "zh-CN"): string {
  if (value < 1024) return formatNumber(value, locale) + " B";
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), 3);
  return formatDecimal(value / Math.pow(1024, index), 1, locale) + " " + ["B", "KB", "MB", "GB"][index];
}

export function relativeTime(value: string | null, locale: Locale = "zh-CN"): string {
  if (!value) return translate(locale, "尚未连接");
  const minutes = Math.floor((Date.now() - new Date(value).getTime()) / 60000);
  if (!Number.isFinite(minutes)) return "—";
  if (minutes < 1) return translate(locale, "刚刚");
  if (minutes < 60) return translate(locale, "{count} 分钟前", { count: minutes });
  if (minutes < 1440) return translate(locale, "{count} 小时前", { count: Math.floor(minutes / 60) });
  return translate(locale, "{count} 天前", { count: Math.floor(minutes / 1440) });
}

export function timeLabel(value: string, locale: Locale = "zh-CN"): string {
  const time = new Date(value);
  return Number.isNaN(time.getTime()) ? "—" : time.toLocaleTimeString(locale, { hour12: false });
}

export const baseName = (path: string) => path.replace(/[\\/]+$/, "").split(/[\\/]/).at(-1) ?? path;

// Build ids are UTC (yyyymmdd.hhmmss); show them in local time like every other timestamp.
export function formatBuild(build: string): string {
  const match = /^(\d{4})(\d{2})(\d{2})\.(\d{2})(\d{2})(\d{2})$/.exec(build);
  if (!match) return build;
  const [year, month, day, hour, minute, second] = match.slice(1).map(Number);
  const time = new Date(Date.UTC(year, month - 1, day, hour, minute, second));
  const pad = (value: number) => String(value).padStart(2, "0");
  return time.getFullYear() + "-" + pad(time.getMonth() + 1) + "-" + pad(time.getDate()) + " " + pad(time.getHours()) + ":" + pad(time.getMinutes());
}

export function formatVersionLabel(version: string, t: (key: string) => string): string {
  return version.replace(/ · (?:构建|Build) /, ` · ${t("构建")} `);
}
