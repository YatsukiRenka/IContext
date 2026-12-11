import { Button, Tooltip } from "@fluentui/react-components";
import { ArrowSyncRegular, DatabaseRegular, PlugConnectedRegular, ServerRegular, Wifi1Regular } from "@fluentui/react-icons";
import { LiveBadge, PageHeader, PageSkeleton, StatusTile } from "../shared/components";
import { DashboardContent, DashboardEmpty } from "../shared/dashboard";
import type { Dashboard, DashboardRange, ServerStatus } from "../shared/types";
import { useI18n } from "../shared/i18n";

const serviceLabels = {
  milvus: { title: "Milvus", subtitle: "向量数据库", icon: <DatabaseRegular /> },
  embedding: { title: "Embedding", subtitle: "向量服务", icon: <ServerRegular /> },
  relay: { title: "中转", subtitle: "远程访问", icon: <PlugConnectedRegular /> },
  lan: { title: "局域网", subtitle: "本地直连", icon: <Wifi1Regular /> },
};

export function OverviewPage({ status, dashboard, range, setRange, refresh, refreshing, preview, error }: {
  status: ServerStatus | null; dashboard: Dashboard | null; range: DashboardRange;
  setRange(range: DashboardRange): void; refresh(): void; refreshing: boolean; preview: boolean; error: string;
}) {
  const { t } = useI18n();
  return <>
    <PageHeader title={t("概览")} actions={<>
      <LiveBadge>{t("实时更新")}</LiveBadge><Tooltip content={t("刷新服务状态与指标")} relationship="description"><Button icon={<ArrowSyncRegular className={refreshing ? "refreshing" : ""} />} aria-label={t("刷新概览")} onClick={refresh} disabled={refreshing}>{t("刷新")}</Button></Tooltip>
    </>} />
    {status && <div className="service-grid">{status.services.map(service => <StatusTile key={service.id} {...serviceLabels[service.id]}
        state={service.state} address={service.address} detail={service.last_error} />)}</div>
    }
    {error ? <DashboardEmpty error={error} retry={refresh} /> : !status || !dashboard ? <PageSkeleton /> : <DashboardContent data={dashboard} range={range} setRange={setRange} preview={preview} />}
  </>;
}
