import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Card, MessageBar, MessageBarBody } from "@fluentui/react-components";
import { CodeRegular, DataHistogramRegular, DatabaseRegular, SettingsRegular, TextBulletListRegular, Wifi1Regular } from "@fluentui/react-icons";
import { actionError, createClientBridge } from "../shared/bridge";
import { useI18n } from "../shared/i18n";
import { EmptyState, PageSkeleton } from "../shared/components";
import { usePolling } from "../shared/hooks";
import { LogsPage } from "../shared/logs-page";
import { Notification } from "../shared/notification";
import type { Notice } from "../shared/notification";
import { AppShell } from "../shared/shell";
import { AppThemeProvider, useAppTheme } from "../shared/theme";
import type { ActionResult, DashboardRange, Notify } from "../shared/types";
import { ClaudeCodePage } from "./claude-code";
import { ClientCodebasesPage } from "./codebases";
import { connectionLabel } from "./connection-hero";
import { ConnectionPage } from "./connection";
import { OverviewPage } from "./overview";
import { SettingsPage } from "./settings";
import type { ClientPage } from "./types";
import { WelcomePage } from "./welcome";
import { UpdatedBuildMessage, UpdateFooterHint } from "./update";

export const bridge = createClientBridge();
const pages: ClientPage[] = ["overview", "connection", "claude-code", "codebases", "logs", "settings"];
function initialPage(): ClientPage {
  const page = new URLSearchParams(window.location.search).get("page") as ClientPage;
  return pages.includes(page) ? page : "overview";
}

export function ClientApp() {
  const { t, locale } = useI18n();
  void locale;
  const [page, setPage] = useState<ClientPage>(initialPage);
  const [range, setRange] = useState<DashboardRange>("1h");
  const [notice, setNotice] = useState<Notice | null>(null);
  const [busy, setBusy] = useState("");
  const uiReady = useRef(false);
  const theme = useAppTheme();
  const loadStatus = useCallback(() => bridge.Status(), []);
  const status = usePolling(loadStatus, 2000);
  const connected = Boolean(status.data?.paired && status.data.path !== "offline" && !status.error);
  const loadDashboard = useCallback(() => bridge.Dashboard(range), [range]);
  const dashboard = usePolling(loadDashboard, 10000, connected);
  const loadIndex = useCallback(() => bridge.IndexStatus(), []);
  const loadLocal = useCallback(() => bridge.LocalCodebases(), []);
  const index = usePolling(loadIndex, 2000, Boolean(status.data?.paired));
  const local = usePolling(loadLocal, 10000, Boolean(status.data?.paired));
  const notify: Notify = useCallback((message, intent = "info") => setNotice({ message, intent, id: Date.now() }), []);
  const refreshIndex = useCallback(async () => { await Promise.all([index.refresh(), local.refresh()]); }, [index.refresh, local.refresh]);
  const refresh = useCallback(async () => { await Promise.all([status.refresh(), dashboard.refresh(), refreshIndex()]); }, [status.refresh, dashboard.refresh, refreshIndex]);
  const seenFinished = useRef<Set<string> | null>(null);

  useEffect(() => {
    if (!status.data || uiReady.current) return;
    uiReady.current = true;
    void bridge.ReadyForUpdate().then(result => {
      if (!result.ok) uiReady.current = false;
    }).catch(() => { uiReady.current = false; });
  }, [status.data]);

  useEffect(() => {
    const recent = index.data?.recent;
    if (!recent) return;
    const identity = (item: typeof recent[number]) => item.path + item.finished_at;
    const fresh = seenFinished.current ? recent.filter(item => !seenFinished.current!.has(identity(item))) : [];
    seenFinished.current = new Set(recent.map(identity));
    if (!fresh.length) return;
    void local.refresh();
    if (fresh.some(item => item.state === "done" || item.state === "already_indexed")) {
      notify(t("代码库索引已更新，可用于语义搜索。"), "success");
      void dashboard.refresh();
    }
  }, [index.data, local.refresh, dashboard.refresh, notify]);

  useEffect(() => {
    if (!notice || notice.intent === "error") return;
    const timer = window.setTimeout(() => setNotice(null), 7000);
    return () => clearTimeout(timer);
  }, [notice]);

  async function run(name: string, action: () => Promise<ActionResult>, message: string): Promise<boolean> {
    if (busy) return false;
    setBusy(name);
    try {
      const result = await action();
      if (result.cancelled) return false;
      if (!result.ok) { notify(t(actionError(result)), "error"); return false; }
      notify(t(message), "success");
      await refresh();
      return true;
    } catch { notify(t("操作未完成，请确认应用仍在运行后重试。"), "error"); return false; }
    finally { setBusy(""); }
  }

  function navigate(next: string) {
    if (!pages.includes(next as ClientPage)) return;
    setPage(next as ClientPage);
    const parameters = new URLSearchParams(window.location.search);
    parameters.set("page", next);
    window.history.replaceState(null, "", window.location.pathname + "?" + parameters);
    document.getElementById("page-content")?.scrollTo(0, 0);
    requestAnimationFrame(() => document.getElementById("page-content")?.focus({ preventScroll: true }));
  }

  const notification = <Notification notice={notice} dismiss={() => setNotice(null)} />;
  if (!status.data) return <main className="bootstrap-page">
    {status.error ? <Card className="surface"><EmptyState text={t("无法读取客户端状态，请确认应用仍在运行。")} action={<Button onClick={() => void status.refresh()}>{t("重试")}</Button>} /></Card> : <PageSkeleton />}
    {notification}
  </main>;
  const actions = { busy, run };
  if (!status.data.paired) return <><WelcomePage bridge={bridge} actions={actions} error={t(status.error || theme.error)} />{notification}</>;
  const current = status.error ? { ...status.data, path: "offline" as const, connecting: false, last_error: status.error } : status.data;
  const dashboardError = current.path === "offline" ? "pathsel: offline" : t(dashboard.error);

  async function dismissUpdatedBuild() {
    try {
      const result = await bridge.DismissUpdatedBuild();
      if (!result.ok) { notify(t(actionError(result)), "error"); return; }
      await status.refresh();
    } catch { notify(t("无法关闭更新提示，请重试。"), "error"); }
  }

  return <AppShell page={page} onNavigate={navigate} state={current.tray === "ok" && connected ? "ok" : current.connecting ? "degraded" : "offline"}
    stateLabel={t(connectionLabel(current))} product="客户端" version={current.version} serverID={current.server_id} mock={bridge.mock}
    footer={<UpdateFooterHint update={current.update} openSettings={() => navigate("settings")} />}
    items={[
      { id: "overview", label: t("概览"), icon: <DataHistogramRegular /> },
      { id: "connection", label: t("连接"), icon: <Wifi1Regular /> },
      { id: "claude-code", label: t("Claude Code"), icon: <CodeRegular /> },
      { id: "codebases", label: t("代码库"), icon: <DatabaseRegular /> },
      { id: "logs", label: t("日志"), icon: <TextBulletListRegular /> },
      { id: "settings", label: t("设置"), icon: <SettingsRegular /> },
    ]}>
    <div className={"client-page " + page + "-page"}>
      {(status.error || theme.error) && <MessageBar intent="error"><MessageBarBody>{status.error ? t("无法刷新连接状态，请重试。") : t(theme.error)}<Button size="small" appearance="transparent" onClick={() => void refresh()}>{t("重试")}</Button></MessageBarBody></MessageBar>}
      {page === "overview" && <UpdatedBuildMessage build={current.update.updated_build} dismiss={() => void dismissUpdatedBuild()} />}
      {page === "overview" && <OverviewPage status={current} dashboard={dashboard.data} range={range} setRange={setRange} preview={bridge.dashboardPreview} error={dashboardError} refreshing={status.refreshing || dashboard.refreshing} refresh={() => void refresh()} />}
      {page === "connection" && <ConnectionPage bridge={bridge} status={current} navigate={navigate} refresh={() => void status.refresh()} refreshing={status.refreshing} />}
      {page === "claude-code" && <ClaudeCodePage bridge={bridge} status={current} index={index.data} indexError={index.error} actions={actions} />}
      {page === "codebases" && <ClientCodebasesPage bridge={bridge} status={current} index={index.data} localCodebases={local.data ?? []} dashboard={dashboard.data}
        error={dashboardError} indexError={index.error} localError={local.error} refresh={refresh} refreshIndex={refreshIndex} refreshing={dashboard.refreshing || local.refreshing} notify={notify} />}
      {page === "logs" && <LogsPage bridge={bridge} notify={notify} />}
      {page === "settings" && <SettingsPage bridge={bridge} status={current} actions={actions} notify={notify} refresh={refresh} />}
    </div>
    {notification}
  </AppShell>;
}

export default function App() {
  return <AppThemeProvider bridge={bridge}><ClientApp /></AppThemeProvider>;
}
