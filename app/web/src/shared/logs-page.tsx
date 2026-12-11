import { useCallback, useState } from "react";
import { Button, MessageBar, MessageBarBody, Select } from "@fluentui/react-components";
import { FolderOpenRegular } from "@fluentui/react-icons";
import { actionError } from "./bridge";
import { EmptyState, LiveBadge, PageHeader, PageSkeleton } from "./components";
import { usePolling } from "./hooks";
import { LogViewer } from "./log-viewer";
import { useI18n } from "./i18n";
import type { Notify, ServerBridge } from "./types";

export function LogsPage({ bridge, notify }: { bridge: Pick<ServerBridge, "Logs" | "OpenDataFolder"> & Partial<Pick<ServerBridge, "OpenLogs">> & { IndexLogs?: ServerBridge["Logs"] }; notify: Notify }) {
  const { t } = useI18n();
  const [source, setSource] = useState("app");
  const load = useCallback(() => source === "index" && bridge.IndexLogs ? bridge.IndexLogs() : bridge.Logs(), [bridge, source]);
  const logs = usePolling(load, 2000);
  const [opening, setOpening] = useState(false);
  async function openLogs() {
    setOpening(true);
    try { const result = await (bridge.OpenLogs ? bridge.OpenLogs() : bridge.OpenDataFolder()); notify(result.ok ? t("已打开应用目录。") : actionError(result, t), result.ok ? "success" : "error"); }
    catch { notify(t("无法打开日志目录，请重试。"), "error"); }
    finally { setOpening(false); }
  }
  return <>
    <PageHeader title={t("日志")} actions={<><LiveBadge>{t("实时日志")}</LiveBadge><Button icon={<FolderOpenRegular />} disabled={opening} onClick={() => void openLogs()}>{t(bridge.OpenLogs ? "打开日志目录" : "打开数据目录")}</Button></>} />
    {(logs.error || logs.data?.error) && <MessageBar intent="error"><MessageBarBody>{t(logs.error || logs.data?.error || "")}</MessageBarBody></MessageBar>}
    {bridge.IndexLogs && <label className="log-source-select">{t("日志来源")} <Select aria-label={t("日志来源")} value={source} onChange={(_, data) => setSource(data.value)}><option value="app">{t("应用与连接")}</option><option value="index">{t("索引 MCP · mcp-index.log")}</option></Select></label>}
    {logs.data ? <LogViewer lines={logs.data.lines ?? []} onCopied={success => notify(t(success ? "筛选后的日志已复制。" : "日志复制失败，请重试。"), success ? "success" : "error")} /> : logs.error ? <EmptyState text={t("日志暂不可用")} action={<Button onClick={() => void logs.refresh()}>{t("重试")}</Button>} /> : <PageSkeleton />}
  </>;
}
