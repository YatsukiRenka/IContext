import { useCallback, useEffect, useRef, useState } from "react";
import { Button, Card, MessageBar, MessageBarBody } from "@fluentui/react-components";
import { CodeRegular, DataHistogramRegular, DatabaseRegular, SettingsRegular, TextBulletListRegular, Wifi1Regular } from "@fluentui/react-icons";
import { actionError, createClientBridge } from "../shared/bridge";
import { useI18n } from "../shared/i18n";
import { EmptyState, PageSkeleton } from "../shared/components";
import { useDocumentVisible, usePolling, useVisibilityTimeout } from "../shared/hooks";
import { LogsPage } from "../shared/logs-page";
import { Notification } from "../shared/notification";
import type { Notice } from "../shared/notification";
import { AppShell } from "../shared/shell";
import { AppThemeProvider, useAppTheme } from "../shared/theme";
import type { ActionResult, ClientBridge, DashboardRange, Notify } from "../shared/types";
import { ClaudeCodePage } from "./claude-code";
import { ClientCodebasesPage } from "./codebases";
import { connectionLabel } from "./connection-hero";
import { ConnectionPage } from "./connection";
import { OverviewPage } from "./overview";
import { SettingsPage } from "./settings";
import type { ClientPage } from "./types";
import { WelcomePage } from "./welcome";
import { UpdatedBuildMessage, UpdateFooterHint } from "./update";

const PROBE_RETRY_INTERVAL_MS = 2000;
const PROBE_RETRY_WINDOW_MS = 60_000;

let defaultBridge: ClientBridge | null = null;
export function getDefaultBridge(): ClientBridge {
  return defaultBridge ??= createClientBridge();
}

const pages: ClientPage[] = ["overview", "connection", "claude-code", "codebases", "logs", "settings"];
function initialPage(): ClientPage {
  const page = new URLSearchParams(window.location.search).get("page") as ClientPage;
  return pages.includes(page) ? page : "overview";
}

function useUpdateReadiness(
  bridge: ClientBridge,
  hasStatus: boolean,
  statusError: string,
  visible: boolean,
  refreshBootstrap: () => Promise<boolean>,
) {
  const doneRef = useRef(false);
  const inFlightRef = useRef(false);
  const timerRef = useRef<number | null>(null);
  const aliveRef = useRef(true);
  const startedAtRef = useRef(Date.now());
  const visibleRef = useRef(visible);
  visibleRef.current = visible;
  const hasStatusRef = useRef(hasStatus);
  hasStatusRef.current = hasStatus;
  const bridgeRef = useRef(bridge);
  bridgeRef.current = bridge;
  const refreshBootstrapRef = useRef(refreshBootstrap);
  refreshBootstrapRef.current = refreshBootstrap;

  const clearTimer = useCallback(() => {
    if (timerRef.current !== null) {
      clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const canRetryHidden = useCallback(() => {
    return Date.now() - startedAtRef.current + PROBE_RETRY_INTERVAL_MS <= PROBE_RETRY_WINDOW_MS;
  }, []);

  const attemptReady = useCallback(async () => {
    if (!aliveRef.current || doneRef.current || inFlightRef.current) return;
    clearTimer();
    inFlightRef.current = true;
    let ok = false;
    try {
      const result = await bridgeRef.current.ReadyForUpdate();
      ok = Boolean(result.ok);
    } catch {
      ok = false;
    } finally {
      inFlightRef.current = false;
    }
    if (!aliveRef.current) return;
    if (ok) {
      doneRef.current = true;
      clearTimer();
      return;
    }
    if (visibleRef.current || canRetryHidden()) {
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        void attemptReady();
      }, PROBE_RETRY_INTERVAL_MS);
    }
  }, [clearTimer, canRetryHidden]);

  const attemptHiddenStatus = useCallback(async () => {
    if (!aliveRef.current || doneRef.current || hasStatusRef.current || visibleRef.current || inFlightRef.current) return;
    clearTimer();
    inFlightRef.current = true;
    let ok = false;
    try {
      ok = await refreshBootstrapRef.current();
    } finally {
      inFlightRef.current = false;
    }
    if (!aliveRef.current || doneRef.current) return;
    if (ok) {
      hasStatusRef.current = true;
      void attemptReady();
      return;
    }
    if (!visibleRef.current && canRetryHidden()) {
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        void attemptHiddenStatus();
      }, PROBE_RETRY_INTERVAL_MS);
    }
  }, [clearTimer, canRetryHidden, attemptReady]);

  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
      clearTimer();
    };
  }, [clearTimer]);

  useEffect(() => {
    if (doneRef.current || inFlightRef.current) return;
    if (hasStatus) {
      if (timerRef.current === null) void attemptReady();
      return;
    }
    if (visible) {
      clearTimer();
      return;
    }
    if (statusError && timerRef.current === null && canRetryHidden()) {
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null;
        void attemptHiddenStatus();
      }, PROBE_RETRY_INTERVAL_MS);
    }
  }, [hasStatus, statusError, visible, clearTimer, canRetryHidden, attemptReady, attemptHiddenStatus]);
}

export function ClientApp({ bridge: customBridge }: { bridge?: ClientBridge }) {
  const bridge = customBridge ?? getDefaultBridge();
  const { t, locale } = useI18n();
  void locale;
  const [page, setPage] = useState<ClientPage>(initialPage);
  const [range, setRange] = useState<DashboardRange>("1h");
  const [notice, setNotice] = useState<Notice | null>(null);
  const [busy, setBusy] = useState("");
  const visible = useDocumentVisible();
  const theme = useAppTheme();
  const loadStatus = useCallback(() => bridge.Status(), [bridge]);
  const status = usePolling(loadStatus, 2000, true, { bootstrapWhenHidden: true });
  const paired = Boolean(status.data?.paired);
  const serverID = status.data?.server_id ?? "";
  const connected = Boolean(paired && status.data?.path !== "offline" && !status.error);
  const dashboardActive = page === "overview" || page === "codebases";
  const localActive = page === "codebases";
  const loadDashboard = useCallback(() => { void serverID; return bridge.Dashboard(range); }, [bridge, range, serverID]);
  const dashboard = usePolling(loadDashboard, 10000, connected, { active: dashboardActive });
  const loadIndex = useCallback(() => { void serverID; return bridge.IndexStatus(); }, [bridge, serverID]);
  const loadLocal = useCallback(() => { void serverID; return bridge.LocalCodebases(); }, [bridge, serverID]);
  const index = usePolling(loadIndex, 2000, paired);
  const local = usePolling(loadLocal, 10000, paired, { active: localActive });
  const notify: Notify = useCallback((message, intent = "info") => setNotice({ message, intent, id: Date.now() }), []);
  const refreshIndex = useCallback(async () => { await Promise.all([index.refresh(), local.refresh()]); }, [index.refresh, local.refresh]);
  const refresh = useCallback(async () => { await Promise.all([status.refresh(), dashboard.refresh(), refreshIndex()]); }, [status.refresh, dashboard.refresh, refreshIndex]);
  const seenFinished = useRef<Set<string> | null>(null);
  const seenPairing = useRef("");

  useUpdateReadiness(bridge, Boolean(status.data), status.error, visible, status.refreshBootstrap);

  useEffect(() => {
    const pairingKey = paired ? serverID : "";
    if (seenPairing.current !== pairingKey) {
      seenPairing.current = pairingKey;
      seenFinished.current = null;
    }
    const recent = index.data?.recent;
    if (!paired || !serverID || !recent) return;
    const identity = (item: typeof recent[number]) => item.path + item.finished_at;
    const fresh = seenFinished.current ? recent.filter(item => !seenFinished.current!.has(identity(item))) : [];
    seenFinished.current = new Set(recent.map(identity));
    if (!fresh.length) return;
    void local.refreshOnce();
    if (fresh.some(item => item.state === "done" || item.state === "already_indexed")) {
      notify(t("代码库索引已更新，可用于语义搜索。"), "success");
      void dashboard.refresh();
    }
  }, [paired, serverID, index.data, local.refreshOnce, dashboard.refresh, notify, t]);

  useVisibilityTimeout(Boolean(notice && notice.intent !== "error"), notice?.id, 7000, () => setNotice(null));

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

export default function App({ bridge: customBridge }: { bridge?: ClientBridge }) {
  const activeBridge = customBridge ?? getDefaultBridge();
  return <AppThemeProvider bridge={activeBridge}><ClientApp bridge={activeBridge} /></AppThemeProvider>;
}
