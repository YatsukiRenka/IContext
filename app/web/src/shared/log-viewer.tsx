import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Card, Input, Select, Switch, Tooltip } from "@fluentui/react-components";
import { CopyRegular, SearchRegular } from "@fluentui/react-icons";
import { EmptyState } from "./components";
import { useI18n } from "./i18n";

type LogLevel = "INFO" | "WARN" | "ERROR" | "DEBUG";
const levels: Record<LogLevel, string> = { INFO: "信息", WARN: "警告", ERROR: "错误", DEBUG: "调试" };

function parseLog(raw: string) {
  const level: LogLevel = /\b(ERROR|error|failed)\b/.test(raw) ? "ERROR" : /\b(WARN|WARNING|warning)\b/.test(raw) ? "WARN" : /\bDEBUG\b/.test(raw) ? "DEBUG" : "INFO";
  const parsed = /^(\S+)\s+\[(?:INFO|WARN|WARNING|ERROR|DEBUG)\]\s+\[([^\]]+)\]\s+(.*)$/.exec(raw);
  if (parsed) return { raw, level, time: parsed[1].slice(11, 19), source: parsed[2], message: parsed[3] };
  const time = /(?:T|\s)(\d{2}:\d{2}:\d{2})/.exec(raw)?.[1] ?? "";
  const local = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d+ \[([^\]]+)\] (.*)$/.exec(raw);
  return { raw, level, time, source: local?.[1] ?? "server", message: local?.[2] ?? raw.replace(/^\S+\s+/, "") };
}

async function copyText(text: string): Promise<void> {
  if (navigator.clipboard?.writeText) return navigator.clipboard.writeText(text);
  const element = document.createElement("textarea");
  element.value = text;
  element.style.position = "fixed";
  element.style.opacity = "0";
  document.body.append(element);
  element.select();
  const copied = document.execCommand("copy");
  element.remove();
  if (!copied) throw new Error("copy failed");
}

export function LogViewer({ lines, onCopied }: { lines: string[]; onCopied(success: boolean): void }) {
  const { t, locale } = useI18n();
  const [query, setQuery] = useState("");
  const [level, setLevel] = useState("all");
  const [autoScroll, setAutoScroll] = useState(true);
  const viewport = useRef<HTMLDivElement>(null);
  const filtered = useMemo(() => lines.map(parseLog).filter(row => (level === "all" || row.level === level) && row.raw.toLocaleLowerCase(locale).includes(query.toLocaleLowerCase(locale))), [lines, level, query, locale]);
  useEffect(() => {
    if (autoScroll && viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight;
  }, [filtered, autoScroll]);
  return <Card className="surface log-card">
    <div className="log-toolbar"><div className="log-filters">
      <Input value={query} type="search" contentBefore={<SearchRegular />} aria-label={t("搜索日志")} placeholder={t("搜索日志内容、来源…")} onChange={(_, data) => setQuery(data.value)} />
      <Select aria-label={t("日志级别")} value={level} onChange={(_, data) => setLevel(data.value)}>
        <option value="all">{t("全部级别")}</option>{Object.entries(levels).map(([value, label]) => <option key={value} value={value}>{t(label)}</option>)}
      </Select>
    </div><div className="log-actions"><Switch checked={autoScroll} label={t("自动滚动")} onChange={(_, data) => setAutoScroll(data.checked)} />
      <Tooltip content={t("复制筛选后的日志")} relationship="description"><Button icon={<CopyRegular />} aria-label={t("复制日志")} onClick={() => void copyText(filtered.map(row => row.raw).join("\n")).then(() => onCopied(true)).catch(() => onCopied(false))}>{t("复制")}</Button></Tooltip>
    </div></div>
    <div className="log-column-labels"><span>{t("时间")}</span><span>{t("级别")}</span><span>{t("来源")}</span><span>{t("消息")}</span></div>
    <div className="log-viewport" ref={viewport} role="region" aria-label={t("应用日志")} tabIndex={0}>
      {filtered.length ? filtered.map((row, index) => <div className="log-row" key={row.raw + index} data-level={row.level}>
        <time>{row.time || "—"}</time><span className="log-level">{t(levels[row.level])}</span><span className="log-source">{t(row.source)}</span><span className="log-message">{t(row.message)}</span>
      </div>) : <EmptyState text={query || level !== "all" ? "没有匹配的日志" : "服务启动后，运行日志会显示在这里。"} />}
    </div>
    <div className="log-footer"><span><span className="status-dot" /> {t("日志持续更新")}</span><span>{t("{count} / {total} 条 · 最近 200 条 · 密钥已脱敏", { count: filtered.length, total: lines.length })}</span></div>
  </Card>;
}
