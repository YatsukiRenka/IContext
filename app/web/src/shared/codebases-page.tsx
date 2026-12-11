import type { ReactNode } from "react";
import { Badge, Button, Card, MessageBar, MessageBarBody, Tooltip } from "@fluentui/react-components";
import { ArrowSyncRegular, BoxRegular, FolderRegular, PulseRegular } from "@fluentui/react-icons";
import { LiveBadge, PageHeader, PageSkeleton } from "./components";
import { DashboardEmpty, PreviewBadge } from "./dashboard";
import { dashboardErrorMessage } from "./dashboard-error";
import { baseName, formatDecimal, formatNumber, timeLabel } from "./format";
import { DataTable } from "./table";
import { mergeCodebases } from "./indexing";
import { MiddlePath } from "./middle-path";
import { incompleteIndexTooltip, recoveredIndexTooltip } from "./folders";
import { useI18n } from "./i18n";
import type { DataColumn } from "./table";
import type { CodebaseRow, Dashboard, LocalCodebase } from "./types";

const searchText = (row: CodebaseRow) => row.path + " " + row.collection;
const rowKey = (row: CodebaseRow) => row.collection + row.path;

function CodebaseSyncState({ row }: { row: CodebaseRow }) {
  const { t, locale } = useI18n();
  if (row.local?.incomplete || row.local?.status === "incomplete") return <IncompleteIndex entry={row.local} />;
  if (row.local?.status === "indexfailed") return <LiveBadge state="offline" pulse={false}>{t("索引失败")}</LiveBadge>;
  if (row.local?.status === "indexing") return <LiveBadge state="degraded">{t("索引中")}</LiveBadge>;
  if (row.local?.completed_here) return <LiveBadge state="ok" pulse={false}>{t("本机构建完成")}</LiveBadge>;
  if (row.write_rate > 0) return <div className="writing-cell"><LiveBadge>{t("写入中")}</LiveBadge><span>{formatDecimal(row.write_rate, 1, locale)} {t("块/秒")}</span></div>;
  return <LiveBadge state={row.collection ? "disabled" : "ok"} pulse={false}>{t(row.collection ? "已同步" : "索引已就绪")}</LiveBadge>;
}

function IncompleteIndex({ entry }: { entry: LocalCodebase }) {
  const { t, locale } = useI18n();
  const retry = entry.repair_after ? t("自动重试时间：") + new Date(entry.repair_after).toLocaleString(locale) : "";
  const description = [t(incompleteIndexTooltip), entry.last_error ? t(entry.last_error) : "", retry].filter(Boolean).join("\n");
  return <Tooltip relationship="description" content={description}><span className="incomplete-codebase-state codebase-repair-state" tabIndex={0}>
    <LiveBadge state="degraded" pulse={false}>{t("未完成")}</LiveBadge>
    {entry.last_error && <span className="index-repair-error" title={t(entry.last_error)}>{t(entry.last_error)}</span>}
  </span></Tooltip>;
}

interface CodebasesPageProps {
  dashboard: Dashboard | null;
  preview: boolean;
  refresh(): void;
  refreshing: boolean;
  error?: string;
  actions?: ReactNode;
  beforeTable?: ReactNode;
  localCodebases?: LocalCodebase[];
  onReindex?(path: string): void;
  reindexDisabled?: string;
  reindexPathDisabled?(path: string): string;
}

export function CodebasesPage({ dashboard, preview, refresh, refreshing, error = "", actions, beforeTable, localCodebases, onReindex, reindexDisabled = "", reindexPathDisabled }: CodebasesPageProps) {
  const { t, locale } = useI18n();
  const localMode = localCodebases !== undefined;
  const codebases = localMode ? mergeCodebases(dashboard?.codebases ?? [], localCodebases, locale) : dashboard?.codebases ?? [];
  const columns: DataColumn<CodebaseRow>[] = [
    { id: "path", label: "代码库", className: "codebase-path-column", sortValue: row => row.path,
      render: row => <div className="codebase-identity"><span className="folder-icon"><FolderRegular /></span><div><div className="codebase-title"><strong>{baseName(row.path)}</strong>{row.local?.exists && <Tooltip relationship="description" content={row.local.completed_here ? t("本机构建完成 · {files} 个文件 · {chunks} 个代码块 · {date}", { files: formatNumber(row.local.files, locale), chunks: formatNumber(row.local.chunks, locale), date: row.local.completed_at ? new Date(row.local.completed_at).toLocaleString(locale) : "" }) : t("文件位于本机")}><Badge className="local-codebase-badge" size="small" appearance="tint" color="informative" tabIndex={0}>{t("本机")}</Badge></Tooltip>}{row.local?.recovered && !row.local.incomplete && <Tooltip relationship="description" content={t(recoveredIndexTooltip)}><Badge className="recovered-codebase-badge" size="small" appearance="tint" color="subtle" tabIndex={0}>{t("来源未知")}</Badge></Tooltip>}</div><MiddlePath className="path-text" path={row.path} /></div></div> },
    { id: "chunks", label: "代码块", align: "right", className: "chunks-column", sortValue: row => row.chunks,
      render: row => <div className="chunk-cell"><strong>{formatNumber(row.chunks, locale)}</strong><span className="chunk-bar"><i style={{ width: Math.min(row.chunks / 7000 * 100, 100) + "%" }} /></span></div> },
    { id: "write_rate", label: "索引状态", className: "write-rate-column", sortValue: row => row.write_rate,
      render: row => <CodebaseSyncState row={row} /> },
    { id: "collection", label: "集合", className: "collection-column", sortValue: row => row.collection,
      render: row => <span className="collection-name mono" title={row.collection}>{row.collection || t("等待服务端同步")}</span> },
  ];
  const tableColumns = onReindex ? [...columns, {
    id: "actions", label: "操作", className: "codebase-actions-column",
    render: (row: CodebaseRow) => row.local ? <Tooltip relationship="description" content={!row.local.exists ? t("本地文件夹已不存在") : reindexDisabled || reindexPathDisabled?.(row.path) || t("重新构建此代码库的语义索引")}>
      <span className="reindex-target"><Button size="small" appearance="subtle" icon={<ArrowSyncRegular />} disabled={Boolean(reindexDisabled || reindexPathDisabled?.(row.path)) || !row.local.exists} onClick={() => onReindex(row.local!.path)} aria-label={t("重新索引 {name}", { name: baseName(row.path) })}>{t("重新索引")}</Button></span>
    </Tooltip> : null,
  }] : columns;
  return <>
    <PageHeader title="代码库" badge={<PreviewBadge preview={preview} />}
      actions={<><Button icon={<ArrowSyncRegular />} onClick={refresh} disabled={refreshing}>{t("刷新索引")}</Button>{actions}</>} />
    {error && localMode && <MessageBar intent="warning"><MessageBarBody>{dashboardErrorMessage(error, t)} {t("本机记录仍可查看。")}</MessageBarBody></MessageBar>}
    {!localMode && error ? <DashboardEmpty error={error} retry={refresh} charts={false} /> : !dashboard && !localMode ? <PageSkeleton /> : <>
      {dashboard && !error &&
      <div className="summary-grid three-columns">
        <Card className="surface summary-card"><span className="summary-icon"><FolderRegular /></span><div><span>{t("已索引代码库")}</span><strong>{formatNumber(dashboard.kpi.codebases, locale)}<small>{t("个项目")}</small></strong></div></Card>
        <Card className="surface summary-card"><span className="summary-icon"><BoxRegular /></span><div><span>{t("代码块总数")}</span><strong>{formatNumber(dashboard.kpi.chunks, locale)}<small>{t("个代码块")}</small></strong></div></Card>
        <Card className="surface summary-card"><span className="summary-icon"><PulseRegular /></span><div><span>{t("正在写入")}</span><strong>{formatNumber(dashboard.kpi.writing_codebases, locale)}<small>{t("个项目")}</small></strong></div></Card>
      </div>}
      {beforeTable}
      <DataTable rows={codebases} columns={tableColumns} rowKey={rowKey} searchText={searchText} initialSort={localMode ? false : "path"}
        searchPlaceholder={t("搜索项目路径或集合名称…")} emptyText={localMode ? "还没有代码库，点击“添加代码库”开始。" : "还没有已索引的代码库。"} toolbar={<span className="table-update">{dashboard && !error ? t("更新于 ") + timeLabel(dashboard.updated_at, locale) : t("本机快照")}</span>}
        footer={<><span /><span>{codebases.length}{t("个代码库")}</span></>} />
    </>}
  </>;
}
