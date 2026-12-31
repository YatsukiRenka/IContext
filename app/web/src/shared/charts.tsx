import { memo, useEffect, useId, useMemo, useRef, useState } from "react";
import { EmptyState } from "./components";
import { formatDecimal } from "./format";
import { translate, useI18n } from "./i18n";
import type { Locale, Translate } from "./i18n";
import type { DashboardRange, SeriesPoint } from "./types";

export interface ChartSeries {
  name: string;
  data: SeriesPoint[];
  color?: "brand" | "secondary";
  area?: boolean;
}

export interface TimeChartSeriesGeometry {
  name: string;
  color: string;
  area: boolean;
  data: SeriesPoint[];
  linePath: string;
  areaPath: string;
  lastX: number;
  lastY: number;
}

export interface TimeChartGeometry {
  height: number;
  left: number;
  right: number;
  top: number;
  bottom: number;
  from: number;
  to: number;
  maximum: number;
  description: string;
  yTicks: { fraction: number; y: number; label: string }[];
  xTicks: { x: number; anchor: "start" | "middle" | "end"; label: string }[];
  series: TimeChartSeriesGeometry[];
  reference: SeriesPoint[];
  x(time: number): number;
  y(value: number): number;
}

export interface SparklineGeometry {
  points: string;
  areaPoints: string;
}

const colorFor = (series: ChartSeries) => series.color === "secondary" ? "var(--chart-secondary)" : "var(--colorBrandForeground1)";
const finitePoints = (data: SeriesPoint[]) => data.filter(point => point.length === 2 && Number.isFinite(point[0]) && Number.isFinite(point[1]));

function axisTime(time: number, range: DashboardRange, locale: string): string {
  const date = new Date(time * 1000);
  return range === "7d" ? date.toLocaleDateString(locale, { month: "numeric", day: "numeric" }) : date.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", hour12: false });
}

function niceMaximum(value: number): number {
  if (value <= 0) return 1;
  const magnitude = Math.pow(10, Math.floor(Math.log10(value)));
  return Math.ceil(value / magnitude * 2) * magnitude / 2;
}

function buildTimeChartGeometry(
  series: ChartSeries[],
  width: number,
  range: DashboardRange,
  locale: Locale = "zh-CN",
  t: Translate = (key, vars) => translate("zh-CN", key, vars),
): TimeChartGeometry | null {
  const clean = series.map(item => ({ ...item, data: finitePoints(item.data) }));
  let from = Infinity;
  let to = -Infinity;
  let maxVal = 0;
  let hasPoints = false;
  for (const item of clean) {
    for (const [time, value] of item.data) {
      hasPoints = true;
      if (time < from) from = time;
      if (time > to) to = time;
      if (value > maxVal) maxVal = value;
    }
  }
  if (!hasPoints) return null;
  const maximum = niceMaximum(maxVal);
  const height = 132, left = 34, right = width - 8, top = 10, bottom = 108;
  const span = Math.max(to - from, 1);
  const x = (time: number) => left + (time - from) / span * (right - left);
  const y = (value: number) => bottom - Math.max(0, value) / maximum * (bottom - top);
  const yTicks = [0, 0.5, 1].map(fraction => ({
    fraction,
    y: y(maximum * fraction),
    label: maximum >= 1000 ? formatDecimal(maximum * fraction / 1000, 1, locale) + "k" : formatDecimal(maximum * fraction, 1, locale),
  }));
  const xTicks = [from, (from + to) / 2, to].map((time, index) => ({
    x: x(time),
    anchor: (index === 0 ? "start" : index === 2 ? "end" : "middle") as "start" | "middle" | "end",
    label: axisTime(time, range, locale),
  }));
  const builtSeries: TimeChartSeriesGeometry[] = clean.map(item => {
    if (!item.data.length) {
      return { name: item.name, color: colorFor(item), area: item.area !== false, data: item.data, linePath: "", areaPath: "", lastX: 0, lastY: 0 };
    }
    const linePath = item.data.map(([time, value], point) => (point ? "L" : "M") + x(time).toFixed(2) + "," + y(value).toFixed(2)).join(" ");
    const last = item.data[item.data.length - 1];
    const lastX = x(last[0]);
    const lastY = y(last[1]);
    const areaPath = linePath + " L" + lastX + "," + bottom + " L" + x(item.data[0][0]) + "," + bottom + " Z";
    return { name: item.name, color: colorFor(item), area: item.area !== false, data: item.data, linePath, areaPath, lastX, lastY };
  });
  const reference = clean.find(item => item.data.length)?.data ?? [];
  const description = t("{series}，{start} 至 {end}", {
    series: series.map(item => t(item.name)).join("、"),
    start: axisTime(from, range, locale),
    end: axisTime(to, range, locale),
  });
  return { height, left, right, top, bottom, from, to, maximum, description, yTicks, xTicks, series: builtSeries, reference, x, y };
}

function buildSparklineGeometry(values: number[]): SparklineGeometry | null {
  const data = values.filter(Number.isFinite);
  if (!data.length) return null;
  const maximum = Math.max(...data, 1);
  const minimum = Math.min(...data, 0);
  const denom = Math.max(data.length - 1, 1);
  const points = data.map((value, index) => (index / denom * 96).toFixed(2) + "," + (27 - (value - minimum) / (maximum - minimum) * 23).toFixed(2)).join(" ");
  return { points, areaPoints: "0,32 " + points + " 96,32" };
}

export const chartGeometry = {
  timeChart: buildTimeChartGeometry,
  sparkline: buildSparklineGeometry,
};

export const TimeChart = memo(function TimeChart({ series, range, label, unit = "" }: { series: ChartSeries[]; range: DashboardRange; label: string; unit?: string }) {
  const { t, locale } = useI18n();
  const host = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(300);
  const [active, setActive] = useState<number | null>(null);
  const id = useId().replaceAll(":", "");
  const geometry = useMemo(() => chartGeometry.timeChart(series, width, range, locale, t), [series, width, range, locale, t]);
  const hasData = geometry !== null;

  useEffect(() => {
    if (!hasData || !host.current) return;
    const observer = new ResizeObserver(([entry]) => {
      if (!entry) return;
      const next = Math.max(160, entry.contentRect.width);
      setWidth(previous => previous === next ? previous : next);
    });
    observer.observe(host.current);
    return () => observer.disconnect();
  }, [hasData]);

  if (!geometry) return <EmptyState text="所选时段暂无数据" />;
  const { height, left, right, top, bottom, description, yTicks, xTicks, reference, x } = geometry;
  const activePoint = active === null ? null : reference[Math.min(active, reference.length - 1)];

  return <div className="time-chart" ref={host}>
      <svg width="100%" height={height} viewBox={"0 0 " + width + " " + height} role="img" aria-label={t(label) + " · " + t("按左右方向键查看数据")} tabIndex={0}
      onPointerMove={event => {
        const rectangle = event.currentTarget.getBoundingClientRect();
        const position = Math.max(0, Math.min(1, (event.clientX - rectangle.left - left) / Math.max(right - left, 1)));
        setActive(Math.round(position * (reference.length - 1)));
      }}
      onPointerLeave={() => setActive(null)} onBlur={() => setActive(null)} onFocus={() => setActive(reference.length - 1)}
      onKeyDown={event => {
        if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
        event.preventDefault();
        setActive(previous => {
          if (event.key === "Home") return 0;
          if (event.key === "End") return reference.length - 1;
          return Math.max(0, Math.min(reference.length - 1, (previous ?? reference.length - 1) + (event.key === "ArrowLeft" ? -1 : 1)));
        });
      }}>
      <title>{t(label)}</title>
      <desc>{description}</desc>
      <defs>{geometry.series.map((item, index) => <linearGradient id={id + "-fill-" + index} key={item.name} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stopColor={item.color} stopOpacity="0.2" /><stop offset="100%" stopColor={item.color} stopOpacity="0.015" />
      </linearGradient>)}</defs>
      {yTicks.map(tick => <g key={tick.fraction}>
        <line x1={left} x2={right} y1={tick.y} y2={tick.y} className="chart-grid-line" />
        <text x={left - 8} y={tick.y + 3} textAnchor="end" className="chart-axis">{tick.label}</text>
      </g>)}
      {geometry.series.map((item, index) => {
        if (!item.data.length) return null;
        return <g key={item.name}>
          {item.area && <path d={item.areaPath} fill={"url(#" + id + "-fill-" + index + ")"} />}
          <path d={item.linePath} fill="none" stroke={item.color} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          <circle cx={item.lastX} cy={item.lastY} r="3" fill={item.color} stroke="var(--colorNeutralBackground1)" strokeWidth="1.5" />
        </g>;
      })}
      {xTicks.map((tick, index) => <text key={index} x={tick.x} y={height - 4} textAnchor={tick.anchor} className="chart-axis">{tick.label}</text>)}
      {activePoint && <line x1={x(activePoint[0])} x2={x(activePoint[0])} y1={top} y2={bottom} className="chart-crosshair" />}
    </svg>
    {activePoint && <div className="chart-tooltip" role="status"><strong>{axisTime(activePoint[0], range, locale)}</strong>
      {geometry.series.map(item => {
        const point = item.data.reduce<SeriesPoint | null>((best, current) => !best || Math.abs(current[0] - activePoint[0]) < Math.abs(best[0] - activePoint[0]) ? current : best, null);
        return point && <span key={item.name}><i style={{ background: item.color }} />{t(item.name)}<b>{formatDecimal(point[1], 1, locale)}{unit ? " " + t(unit) : ""}</b></span>;
      })}
    </div>}
  </div>;
});

export const ChartLegend = memo(function ChartLegend({ series }: { series: ChartSeries[] }) {
  const { t } = useI18n();
  return <div className="chart-legend">{series.map(item => <span key={item.name}><i style={{ background: colorFor(item) }} />{t(item.name)}</span>)}</div>;
});

export const Sparkline = memo(function Sparkline({ values, label, secondary = false }: { values: number[]; label: string; secondary?: boolean }) {
  const { t } = useI18n();
  const id = useId().replaceAll(":", "");
  const geometry = useMemo(() => chartGeometry.sparkline(values), [values]);
  if (!geometry) return <span className="muted">—</span>;
  const color = secondary ? "var(--chart-secondary)" : "var(--colorBrandForeground1)";
  return <svg className="sparkline" width="96" height="32" viewBox="0 0 96 32" role="img" aria-label={t(label)}>
    <defs><linearGradient id={id} x1="0" y1="0" x2="0" y2="1"><stop stopColor={color} stopOpacity="0.18" /><stop offset="100%" stopColor={color} stopOpacity="0" /></linearGradient></defs>
    <polygon points={geometry.areaPoints} fill={"url(#" + id + ")"} />
    <polyline points={geometry.points} fill="none" stroke={color} strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
  </svg>;
});
