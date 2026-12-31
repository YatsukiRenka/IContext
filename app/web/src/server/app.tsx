import { useCallback, useState } from "react";
import { Button, MessageBar, MessageBarBody } from "@fluentui/react-components";
import { DataHistogramRegular, DatabaseRegular, PeopleRegular, SettingsRegular, TextBulletListRegular } from "@fluentui/react-icons";
import { createServerBridge } from "../shared/bridge";
import { usePolling, useVisibilityTimeout } from "../shared/hooks";
import { AppShell } from "../shared/shell";
import { AppThemeProvider, useAppTheme } from "../shared/theme";
import { Notification } from "../shared/notification";
import { useI18n } from "../shared/i18n";
import type { DashboardRange, ServerBridge } from "../shared/types";
import { ClientsPage } from "./clients";
import { CodebasesPage } from "../shared/codebases-page";
import { LogsPage } from "../shared/logs-page";
import { OverviewPage } from "./overview";
import { SettingsPage } from "./settings";
import type { Notify, ServerPage } from "./types";

let defaultBridge: ServerBridge | null = null;
export function getDefaultBridge(): ServerBridge {
  return defaultBridge ??= createServerBridge();
}

const pageIDs: ServerPage[] = ["overview", "clients", "codebases", "logs", "settings"];
const initialPage = () => {
  const page = new URLSearchParams(window.location.search).get("page") as ServerPage;
  return pageIDs.includes(page) ? page : "overview";
};

export function ServerApp({ bridge: customBridge }: { bridge?: ServerBridge }) {
  const bridge = customBridge ?? getDefaultBridge();
  const { t } = useI18n();
  const [page, setPage] = useState<ServerPage>(initialPage);
  const [range, setRange] = useState<DashboardRange>("1h");
  const [notice, setNotice] = useState<{ message: string; intent: "success" | "error" | "info"; id: number } | null>(null);
  const theme = useAppTheme();
  const loadStatus = useCallback(() => bridge.Status(), [bridge]);
  const loadDashboard = useCallback(() => bridge.Dashboard(range), [bridge, range]);
  const dashboardActive = page === "overview" || page === "codebases";
  const status = usePolling(loadStatus, 2000);
  const dashboard = usePolling(loadDashboard, 10000, true, { active: dashboardActive });
  const notify: Notify = useCallback((message, intent = "info") => setNotice({ message, intent, id: Date.now() }), []);
  useVisibilityTimeout(Boolean(notice && notice.intent !== "error"), notice?.id, 7000, () => setNotice(null));

  function navigate(next: string) {
    if (!pageIDs.includes(next as ServerPage)) return;
    setPage(next as ServerPage);
    const parameters = new URLSearchParams(window.location.search);
    parameters.set("page", next);
    window.history.replaceState(null, "", window.location.pathname + "?" + parameters);
    requestAnimationFrame(() => document.getElementById("page-content")?.focus({ preventScroll: true }));
  }
  const refreshAll = useCallback(async () => { await Promise.all([status.refresh(), dashboard.refresh()]); }, [status.refresh, dashboard.refresh]);
  const error = t(status.error || status.data?.error || theme.error);

  return <AppShell page={page} onNavigate={navigate} state={status.error ? "offline" : status.data?.state ?? "offline"}
    product={t("服务端")} version={status.data?.version ?? "0.2.0-dev"} serverID={status.data?.server_id} mock={bridge.mock}
    items={[
      { id: "overview", label: t("概览"), icon: <DataHistogramRegular /> },
      { id: "clients", label: t("Clients"), icon: <PeopleRegular />, count: status.data?.clients.filter(row => row.connected).length },
      { id: "codebases", label: t("代码库"), icon: <DatabaseRegular /> },
      { id: "logs", label: t("日志"), icon: <TextBulletListRegular /> },
      { id: "settings", label: t("设置"), icon: <SettingsRegular /> },
    ]}>
    <div className={"server-page " + page + "-page"}>
      {error && <MessageBar intent="error"><MessageBarBody>{error}<Button appearance="transparent" size="small" onClick={() => void refreshAll()}>{t("重试")}</Button></MessageBarBody></MessageBar>}
      {page === "overview" && <OverviewPage status={status.data} dashboard={dashboard.data} range={range} setRange={setRange} preview={bridge.dashboardPreview} error={dashboard.error} refreshing={status.refreshing || dashboard.refreshing} refresh={() => void refreshAll()} />}
      {page === "clients" && <ClientsPage status={status.data} bridge={bridge} refresh={status.refresh} notify={notify} />}
      {page === "codebases" && <CodebasesPage dashboard={dashboard.data} preview={bridge.dashboardPreview} error={dashboard.error} refresh={() => void dashboard.refresh()} refreshing={dashboard.refreshing} />}
      {page === "logs" && <LogsPage bridge={bridge} notify={notify} />}
      {page === "settings" && <SettingsPage bridge={bridge} status={status.data} refresh={status.refresh} notify={notify} />}
    </div>
    <Notification notice={notice} dismiss={() => setNotice(null)} />
  </AppShell>;
}

export default function App({ bridge: customBridge }: { bridge?: ServerBridge }) {
  const activeBridge = customBridge ?? getDefaultBridge();
  return <AppThemeProvider bridge={activeBridge}><ServerApp bridge={activeBridge} /></AppThemeProvider>;
}

