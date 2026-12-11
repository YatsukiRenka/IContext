import { useCallback, useEffect, useState } from "react";
import { Button, MessageBar, MessageBarBody } from "@fluentui/react-components";
import { DataHistogramRegular, DatabaseRegular, PeopleRegular, SettingsRegular, TextBulletListRegular } from "@fluentui/react-icons";
import { createServerBridge } from "../shared/bridge";
import { usePolling } from "../shared/hooks";
import { AppShell } from "../shared/shell";
import { useAppTheme } from "../shared/theme";
import { Notification } from "../shared/notification";
import { useI18n } from "../shared/i18n";
import type { DashboardRange } from "../shared/types";
import { ClientsPage } from "./clients";
import { CodebasesPage } from "../shared/codebases-page";
import { LogsPage } from "../shared/logs-page";
import { OverviewPage } from "./overview";
import { SettingsPage } from "./settings";
import type { Notify, ServerPage } from "./types";

export const bridge = createServerBridge();
const pageIDs: ServerPage[] = ["overview", "clients", "codebases", "logs", "settings"];
const initialPage = () => {
  const page = new URLSearchParams(window.location.search).get("page") as ServerPage;
  return pageIDs.includes(page) ? page : "overview";
};

export function ServerApp() {
  const { t } = useI18n();
  const [page, setPage] = useState<ServerPage>(initialPage);
  const [range, setRange] = useState<DashboardRange>("1h");
  const [notice, setNotice] = useState<{ message: string; intent: "success" | "error" | "info"; id: number } | null>(null);
  const theme = useAppTheme();
  const loadStatus = useCallback(() => bridge.Status(), []);
  const loadDashboard = useCallback(() => bridge.Dashboard(range), [range]);
  const status = usePolling(loadStatus, 2000);
  const dashboard = usePolling(loadDashboard, 10000);
  const notify: Notify = useCallback((message, intent = "info") => setNotice({ message, intent, id: Date.now() }), []);
  useEffect(() => {
    if (!notice || notice.intent === "error") return;
    const timer = window.setTimeout(() => setNotice(null), 7000);
    return () => clearTimeout(timer);
  }, [notice]);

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
    product={t("服务端")} version={status.data?.version ?? "0.1.0-dev"} serverID={status.data?.server_id} mock={bridge.mock}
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

