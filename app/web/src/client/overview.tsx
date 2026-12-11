import { Button, Tooltip } from "@fluentui/react-components";
import { ArrowSyncRegular } from "@fluentui/react-icons";
import { useI18n } from "../shared/i18n";
import { LiveBadge, PageHeader, PageSkeleton } from "../shared/components";
import { DashboardContent, DashboardEmpty } from "../shared/dashboard";
import type { ClientStatus, Dashboard, DashboardRange } from "../shared/types";
import { ConnectionHero } from "./connection-hero";

export function OverviewPage({ status, dashboard, range, setRange, preview, error, refreshing, refresh }: {
  status: ClientStatus; dashboard: Dashboard | null; range: DashboardRange; setRange(range: DashboardRange): void;
  preview: boolean; error: string; refreshing: boolean; refresh(): void;
}) {
  const { t, locale } = useI18n();
  void locale;
  return <>
    <PageHeader title={t("概览")} actions={<>
      <LiveBadge state={status.path === "offline" ? "offline" : "ok"} pulse={status.path !== "offline"}>{t(status.path === "offline" ? t("等待连接") : t("实时更新"))}</LiveBadge>
      <Tooltip content={t("刷新连接状态与指标")} relationship="description"><Button icon={<ArrowSyncRegular className={refreshing ? "refreshing" : ""} />} aria-label={t("刷新概览")} disabled={refreshing} onClick={refresh}>{t("刷新")}</Button></Tooltip>
    </>} />
    <ConnectionHero status={status} />
    {error ? <DashboardEmpty error={error} retry={refresh} /> : dashboard ? <DashboardContent data={dashboard} range={range} setRange={setRange} preview={preview} showClients={false} /> : <PageSkeleton />}
  </>;
}
