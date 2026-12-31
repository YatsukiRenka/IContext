import { memo, useMemo } from "react";
import { Badge, Button, Card, MessageBar, MessageBarBody, Tab, TabList, Tooltip } from "@fluentui/react-components";
import { BoxRegular, CodeRegular, DatabaseRegular, DataUsageRegular, FolderRegular, GaugeRegular, InfoRegular, PeopleRegular, PlugDisconnectedRegular, SearchRegular, TimerRegular } from "@fluentui/react-icons";
import { EmptyState, KpiCard, LiveBadge, SectionHeading } from "./components";
import { ChartLegend, TimeChart } from "./charts";
import type { ChartSeries } from "./charts";
import { formatCompact, formatDecimal, formatNumber, timeLabel } from "./format";
import { dashboardErrorMessage } from "./dashboard-error";
import { useI18n } from "./i18n";
import type { Dashboard, DashboardKPI, DashboardRange, SeriesPoint } from "./types";

const emptySeries: SeriesPoint[] = [];

export function RangeSelector({ value, onChange }: { value: DashboardRange; onChange(range: DashboardRange): void }) {
  const { t } = useI18n();
  return <TabList selectedValue={value} onTabSelect={(_, data) => onChange(data.value as DashboardRange)} size="small" className="range-selector" aria-label={t("指标时间范围")}>
    <Tab value="1h">{t("近 1 小时")}</Tab><Tab value="6h">{t("6 小时")}</Tab><Tab value="24h">{t("24 小时")}</Tab><Tab value="7d">{t("7 天")}</Tab>
  </TabList>;
}

export function DashboardKpis({ kpi, showClients = true }: { kpi: DashboardKPI; showClients?: boolean }) {
  const { t, locale } = useI18n();
  const number = (value: number) => formatNumber(value, locale);
  const compact = (value: number) => formatCompact(value, locale);
  return <div className={"kpi-grid" + (!showClients ? " without-clients" : "")}>
    <KpiCard label="已索引代码库" value={kpi.codebases} icon={<FolderRegular />} secondary={<><strong>{number(kpi.writing_codebases)}</strong>{t("个正在写入")}</>} />
    <KpiCard label="代码块总数" value={kpi.chunks} format={compact} icon={<BoxRegular />} secondary={<>{t("本时段写入")} <strong>+{compact(kpi.chunks_range ?? 0)}</strong></>} />
    {showClients && <KpiCard label="在线客户端" value={kpi.clients_online} icon={<PeopleRegular />} secondary={kpi.clients_paired ? <>{t("已配对")} <strong>{number(kpi.clients_paired)}</strong>{t("台")}</> : null} />}
    <KpiCard label="累计 Token" value={kpi.tokens_total} format={compact} icon={<CodeRegular />} secondary={<>{t("本时段")} <strong>+{compact(kpi.tokens_range)}</strong></>} />
    <KpiCard label="累计请求" value={kpi.requests_total} format={compact} icon={<DataUsageRegular />} secondary={<>{t("本时段")} <strong>+{compact(kpi.requests_range)}</strong></>} />
    <KpiCard label="代码搜索" value={kpi.searches_total} format={compact} icon={<SearchRegular />} secondary={<>{t("本时段")} <strong>+{compact(kpi.searches_range)}</strong></>} />
  </div>;
}

export const DashboardCharts = memo(function DashboardCharts({ data, range }: { data: Dashboard; range: DashboardRange }) {
  const { t, locale } = useI18n();
  const tokenData = data.series.token_rate ?? emptySeries;
  const embedData = data.series.embed_per_min ?? emptySeries;
  const searchData = data.series.search_per_min ?? emptySeries;
  const insertData = data.series.insert_rate ?? emptySeries;
  const token = useMemo<ChartSeries[]>(() => [{ name: "Token", data: tokenData }], [tokenData]);
  const calls = useMemo<ChartSeries[]>(() => [
    { name: "Embedding 请求", data: embedData },
    { name: "代码搜索", data: searchData, color: "secondary", area: false },
  ], [embedData, searchData]);
  const inserts = useMemo<ChartSeries[]>(() => [{ name: "代码块写入", data: insertData }], [insertData]);
  const last = (series: ChartSeries) => series.data.at(-1)?.[1] ?? 0;
  const cards = [
    { title: "Token 吞吐", value: data.kpi.token_rate, unit: "tok/s", series: token, hint: "每秒处理的 Token 数" },
    { title: "调用次数 / 分钟", value: last(calls[0]) + last(calls[1]), unit: "次/分钟", series: calls, hint: "Embedding 请求与代码搜索" },
    { title: "写入速度", value: last(inserts[0]), unit: "块/秒", series: inserts, hint: "所有代码库的索引写入速度" },
  ];
  return <div className="chart-grid">{cards.map(card => <Card key={card.title} className="surface chart-card">
    <div className="chart-card-top"><h3>{t(card.title)}</h3><Tooltip content={t(card.hint)} relationship="label"><InfoRegular className="chart-info" aria-label={t(card.hint)} tabIndex={0} /></Tooltip></div>
    <div className="chart-value">{formatDecimal(card.value, card.unit === "tok/s" ? 0 : 1, locale)}<span>{t(card.unit)}</span></div>
    <ChartLegend series={card.series} /><TimeChart series={card.series} range={range} label={card.title} unit={card.unit} />
  </Card>)}</div>;
});

export function PreviewBadge({ preview }: { preview: boolean }) {
  const { t } = useI18n();
  return preview ? <Badge appearance="tint" color="informative" size="small">{t("演示数据")}</Badge> : null;
}

export function DashboardStats({ data }: { data: Dashboard }) {
  const { t, locale } = useI18n();
  const available = Object.values(data.sources).filter(Boolean).length;
  return <Card className="surface stats-strip">
    <div><span className="stat-icon"><TimerRegular /></span><div><span className="stat-label">{t("P95 响应延迟")}</span><strong>{formatDecimal(data.kpi.latency_p95_seconds * 1000, 1, locale)}<small> ms</small></strong></div></div>
    <div><span className="stat-icon"><GaugeRegular /></span><div><span className="stat-label">{t("等待队列")}</span><strong>{formatNumber(data.kpi.queue, locale)}<small>{t("个请求")}</small></strong></div></div>
    <div><span className="stat-icon"><DatabaseRegular /></span><div><span className="stat-label">{t("正在写入")}</span><strong>{formatNumber(data.kpi.writing_codebases, locale)}<small>{t("个代码库")}</small></strong></div></div>
    <div className="stats-update"><LiveBadge state={available === 3 ? "ok" : "degraded"}>{t(available === 3 ? "指标已同步" : "部分数据源离线")}</LiveBadge><span>{t("更新于 ")}{timeLabel(data.updated_at, locale)}</span></div>
  </Card>;
}

export function DashboardContent({ data, range, setRange, preview, showClients = true }: {
  data: Dashboard; range: DashboardRange; setRange(range: DashboardRange): void; preview: boolean; showClients?: boolean;
}) {
  const { t } = useI18n();
  return <>
    {!!Object.keys(data.errors ?? {}).length && <MessageBar intent="warning"><MessageBarBody>{t("部分指标暂不可用，其他数据仍在更新。")}</MessageBarBody></MessageBar>}
    <DashboardKpis kpi={data.kpi} showClients={showClients} />
    <div className="workload-section"><SectionHeading title="工作负载" actions={<div className="range-actions"><PreviewBadge preview={preview} /><RangeSelector value={range} onChange={setRange} /></div>} />
      <DashboardCharts data={data} range={range} />
    </div>
    <DashboardStats data={data} />
  </>;
}

export function DashboardEmpty({ error, retry, charts = true }: { error: string; retry(): void; charts?: boolean }) {
  const { t } = useI18n();
  const message = dashboardErrorMessage(error, t);
  return <div className="dashboard-empty" role="status">
    <Card className="surface unavailable-card" title={t(error)}><EmptyState text={message} icon={<PlugDisconnectedRegular />} action={<Button size="small" onClick={retry}>{t("重新获取指标")}</Button>} /></Card>
    {charts && <div className="chart-grid">{["Token 吞吐", "调用次数 / 分钟", "写入速度"].map(title => <Card className="surface chart-card unavailable-chart" key={title}><h3>{t(title)}</h3><EmptyState text={message} icon={<PlugDisconnectedRegular />} /></Card>)}</div>}
  </div>;
}
