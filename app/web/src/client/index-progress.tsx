import { useEffect, useState } from "react";
import { Badge, Button, Card, ProgressBar } from "@fluentui/react-components";
import { ArrowSyncCheckmarkRegular, BoxRegular, CheckmarkCircleRegular, ClockRegular, DismissCircleRegular, DismissRegular, DocumentRegular, FolderRegular, WarningRegular } from "@fluentui/react-icons";
import { LiveBadge } from "../shared/components";
import { useDocumentVisible } from "../shared/hooks";
import { useI18n } from "../shared/i18n";
import { formatNumber } from "../shared/format";
import { formatIndexElapsed, formatIndexProgress, indexPercent, isIndexRunning } from "../shared/indexing";
import { MiddlePath } from "../shared/middle-path";
import type { HealthState, IndexResult, IndexState, IndexStatus } from "../shared/types";
import { IndexDetails } from "./index-details";

const labels: Record<IndexState, string> = { idle: "等待索引", starting: "正在准备索引", indexing: "正在构建语义索引", done: "索引完成", failed: "索引失败", canceled: "索引已取消", already_indexed: "此代码库已有索引" };

function AutoRepairTag() {
  const { t, locale } = useI18n();
  void locale;
  return <Badge className="auto-repair-tag" size="small" appearance="tint" color="informative">{t("自动修复")}</Badge>;
}

function FinishedResult({ result }: { result: IndexResult }) {
  const { t, locale } = useI18n();
  void locale;
  const Icon = result.state === "done" ? CheckmarkCircleRegular : result.state === "already_indexed" ? ArrowSyncCheckmarkRegular : result.state === "failed" ? WarningRegular : DismissCircleRegular;
  return <li className="index-result" data-result={result.state}><div className="index-queue-item" data-result={result.state}><Icon /><MiddlePath path={result.path} />{result.auto_repair && <AutoRepairTag />}<span title={t(result.message)}>{result.state === "done" ? t("完成") : result.state === "already_indexed" ? t("已有索引 · 跳过") : result.state === "failed" ? t("失败") : t("已取消")}</span></div>{result.state === "failed" && <IndexDetails message={result.message} lines={result.details} />}</li>;
}

export function IndexProgress({ status, cancel, removeQueued, busy }: { status: IndexStatus | null; cancel(mode: "current" | "all"): void; removeQueued(path: string): void; busy: boolean }) {
  const { t, locale } = useI18n();
  const [now, setNow] = useState(Date.now);
  const visible = useDocumentVisible();
  const running = isIndexRunning(status?.state);
  useEffect(() => {
    if (!running || !visible) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [running, visible, status?.started_at]);
  if (!status || status.state === "idle") return null;
  const color = status.state === "failed" ? "error" : status.state === "done" || status.state === "already_indexed" ? "success" : "brand";
  const badgeState: HealthState = status.state === "failed" ? "offline" : running ? "degraded" : status.state === "canceled" ? "disabled" : "ok";
  return <Card className="surface index-progress-card" data-state={status.state} aria-label={t("索引任务")}>
    <div className="index-progress-heading"><span className="index-progress-icon"><FolderRegular /></span>
      <div className="index-progress-title"><div><h2>{t(labels[status.state])}</h2><LiveBadge state={badgeState} pulse={running}>{t(running ? t("后台任务") : status.state === "failed" ? t("需要重试") : status.state === "canceled" ? t("已停止") : t("可供检索"))}</LiveBadge>{status.auto_repair && <AutoRepairTag />}</div><MiddlePath className="index-current-path" path={status.path} /></div>
      {running && <div className="index-cancel-actions"><Button size="small" icon={<DismissRegular />} onClick={() => cancel("current")} disabled={busy}>{t("取消当前")}</Button><Button size="small" appearance="subtle" onClick={() => cancel("all")} disabled={busy}>{t("全部取消")}</Button></div>}
    </div>
    <div className="index-progress-track"><ProgressBar thickness="large" color={color} value={status.state === "starting" ? undefined : indexPercent(status.percent) / 100} aria-label={t("索引进度")} aria-valuetext={formatIndexProgress(status.percent, locale)} /><strong>{formatIndexProgress(status.percent, locale)}</strong></div>
    <div className="index-progress-meta"><span><DocumentRegular />{t("已处理") + " "}<b>{formatNumber(status.files, locale)}</b> {t("个文件")}</span><span><BoxRegular />{t("已生成") + " "}<b>{formatNumber(status.chunks, locale)}</b> {t("个代码块")}</span><span className="index-elapsed"><ClockRegular />{t("已用") + " "}{formatIndexElapsed(status.started_at, status.finished_at, now, locale)}</span></div>
    {!running && status.message && <p className="index-progress-message" role={status.state === "failed" ? "alert" : "status"}>{t(status.message)}</p>}
    {(status.queue.length > 0 || status.recent.length > 0) && <div className="index-queue-grid">
      <section aria-label={t("等待队列")}><h3>{t("等待中") + " "}<span>{status.queue.length}</span></h3><ul className="index-queue-list">{status.queue.map((path, order) => <li key={path} className="index-queue-item"><span className="index-queue-order">{order + 1}</span><MiddlePath path={path} />{status.auto_repair_queue?.includes(path) && <AutoRepairTag />}<Button size="small" appearance="subtle" icon={<DismissRegular />} aria-label={t("移除等待项 ") + path} disabled={busy} onClick={() => removeQueued(path)} /></li>)}</ul>{!status.queue.length && <p className="index-queue-empty">{t("队列已处理完毕")}</p>}</section>
      <section aria-label={t("最近完成")}><h3>{t("最近完成") + " "}<span>{status.recent.length}</span></h3><ul className="index-queue-list">{[...status.recent].reverse().map(result => <FinishedResult key={result.path + result.started_at + result.finished_at} result={result} />)}</ul>{!status.recent.length && <p className="index-queue-empty">{t("完成结果将显示在这里")}</p>}</section>
    </div>}
  </Card>;
}
