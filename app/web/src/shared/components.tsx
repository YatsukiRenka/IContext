import type { ReactNode } from "react";
import { Card, Skeleton, SkeletonItem } from "@fluentui/react-components";
import { FolderOpenRegular } from "@fluentui/react-icons";
import { useCountUp, useDocumentVisible } from "./hooks";
import { formatNumber } from "./format";
import { useI18n } from "./i18n";
import type { HealthState } from "./types";

export function PageHeader({ title, subtitle, actions, badge }: {
  title: string; subtitle?: string; actions?: ReactNode; badge?: ReactNode;
}) {
  const { t } = useI18n();
  return <header className="page-header">
    <div className="page-heading"><div className="title-line"><h1>{t(title)}</h1>{badge}</div>{subtitle && <p>{t(subtitle)}</p>}</div>
    {actions && <div className="page-actions">{actions}</div>}
  </header>;
}

export function LiveBadge({ children, state = "ok", pulse = true }: {
  children: ReactNode; state?: HealthState; pulse?: boolean;
}) {
  const visible = useDocumentVisible();
  return <span className={"live-badge" + (pulse ? " pulse" : "")} data-state={state} data-paused={visible ? "false" : "true"}>
    <span className="status-dot" aria-hidden="true" />{children}
  </span>;
}

export function KpiCard({ label, value, secondary, icon, format = formatNumber }: {
  label: string; value: number; secondary?: ReactNode; icon: ReactNode; format?: (value: number) => string;
}) {
  const { t, locale } = useI18n();
  const formatValue = format === formatNumber ? (amount: number) => formatNumber(amount, locale) : format;
  const displayed = useCountUp(value);
  return <Card className="surface kpi-card" aria-label={t(label) + " " + formatValue(value)}>
    <div className="kpi-heading"><span>{t(label)}</span><span className="kpi-icon" aria-hidden="true">{icon}</span></div>
    <div className="kpi-value" aria-hidden="true">{formatValue(displayed)}</div>
    <div className="kpi-secondary">{secondary}</div>
  </Card>;
}

export function StatusTile({ title, subtitle, address, state, icon, detail }: {
  title: string; subtitle: string; address: string; state: HealthState; icon: ReactNode; detail?: string;
}) {
  const { t } = useI18n();
  const stateLabels: Record<HealthState, string> = { ok: "运行正常", degraded: "需要关注", offline: "未连接", disabled: "已停用" };
  return <Card className="surface status-tile" title={detail ? t(detail) : address}>
    <div className="service-top"><span className="service-icon" aria-hidden="true">{icon}</span><LiveBadge state={state} pulse={state === "ok"}>{t(stateLabels[state])}</LiveBadge></div>
    <div className="service-name">{t(title)}<span>{t(subtitle)}</span></div>
    <div className="service-address">{address || t(state === "disabled" ? "当前未启用" : "等待服务就绪")}</div>
  </Card>;
}

export function EmptyState({ text, icon = <FolderOpenRegular />, action }: { text: string; icon?: ReactNode; action?: ReactNode }) {
  const { t } = useI18n();
  return <div className="empty-state"><span className="empty-icon" aria-hidden="true">{icon}</span><p>{t(text)}</p>{action}</div>;
}

export function LoadingCards({ count = 4 }: { count?: number }) {
  const { t } = useI18n();
  return <Skeleton aria-label={t("正在读取数据")} className="loading-cards">
    {Array.from({ length: count }, (_, index) => <Card className="surface skeleton-card" key={index}>
      <SkeletonItem style={{ width: "44%", height: 12 }} />
      <SkeletonItem style={{ width: "66%", height: 28 }} />
      <SkeletonItem style={{ width: "84%", height: 12 }} />
    </Card>)}
  </Skeleton>;
}

export function PageSkeleton() {
  const { t } = useI18n();
  return <div className="page-skeleton"><LoadingCards /><LoadingCards count={6} />
    <Skeleton aria-label={t("正在读取图表")}><SkeletonItem style={{ height: 280, borderRadius: 12 }} /></Skeleton>
  </div>;
}

export function SectionHeading({ title, description, actions }: { title: string; description?: string; actions?: ReactNode }) {
  const { t } = useI18n();
  return <div className="section-heading"><div><h2>{t(title)}</h2>{description && <p>{t(description)}</p>}</div>{actions}</div>;
}
