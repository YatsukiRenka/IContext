import { useEffect, useId, useRef, useState } from "react";
import { EmptyState } from "./components";
import { formatDecimal } from "./format";
import { useI18n } from "./i18n";
import type { DashboardRange, SeriesPoint } from "./types";

export interface ChartSeries {
  name: string;
  data: SeriesPoint[];
  color?: "brand" | "secondary";
  area?: boolean;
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

export function TimeChart({ series, range, label, unit = "" }: { series: ChartSeries[]; range: DashboardRange; label: string; unit?: string }) {
  const { t, locale } = useI18n();
  const host = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(300);
  const [active, setActive] = useState<number | null>(null);
  const id = useId().replaceAll(":", "");
  useEffect(() => {
    if (!host.current) return;
    const observer = new ResizeObserver(([entry]) => setWidth(Math.max(160, entry.contentRect.width)));
    observer.observe(host.current);
    return () => observer.disconnect();
  }, []);

  const clean = series.map(item => ({ ...item, data: finitePoints(item.data) }));
  const points = clean.flatMap(item => item.data);
  if (!points.length) return <EmptyState text="所选时段暂无数据" />;
  const from = Math.min(...points.map(point => point[0]));
  const to = Math.max(...points.map(point => point[0]));
  const maximum = niceMaximum(Math.max(...points.map(point => point[1]), 0));
  const height = 132, left = 34, right = width - 8, top = 10, bottom = 108;
  const x = (time: number) => left + (time - from) / Math.max(to - from, 1) * (right - left);
  const y = (value: number) => bottom - Math.max(0, value) / maximum * (bottom - top);
  const reference = clean.find(item => item.data.length)?.data ?? [];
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
      <desc>{t("{series}，{start} 至 {end}", { series: series.map(item => t(item.name)).join("、"), start: axisTime(from, range, locale), end: axisTime(to, range, locale) })}</desc>
      <defs>{clean.map((item, index) => <linearGradient id={id + "-fill-" + index} key={item.name} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0%" stopColor={colorFor(item)} stopOpacity="0.2" /><stop offset="100%" stopColor={colorFor(item)} stopOpacity="0.015" />
      </linearGradient>)}</defs>
      {[0, 0.5, 1].map(fraction => <g key={fraction}>
        <line x1={left} x2={right} y1={y(maximum * fraction)} y2={y(maximum * fraction)} className="chart-grid-line" />
        <text x={left - 8} y={y(maximum * fraction) + 3} textAnchor="end" className="chart-axis">{maximum >= 1000 ? formatDecimal(maximum * fraction / 1000, 1, locale) + "k" : formatDecimal(maximum * fraction, 1, locale)}</text>
      </g>)}
      {clean.map((item, index) => {
        if (!item.data.length) return null;
        const path = item.data.map(([time, value], point) => (point ? "L" : "M") + x(time).toFixed(2) + "," + y(value).toFixed(2)).join(" ");
        const last = item.data.at(-1)!;
        return <g key={item.name}>
          {item.area !== false && <path d={path + " L" + x(last[0]) + "," + bottom + " L" + x(item.data[0][0]) + "," + bottom + " Z"} fill={"url(#" + id + "-fill-" + index + ")"} />}
          <path d={path} fill="none" stroke={colorFor(item)} strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
          <circle cx={x(last[0])} cy={y(last[1])} r="3" fill={colorFor(item)} stroke="var(--colorNeutralBackground1)" strokeWidth="1.5" />
        </g>;
      })}
      {[from, (from + to) / 2, to].map((time, index) => <text key={index} x={x(time)} y={height - 4} textAnchor={index === 0 ? "start" : index === 2 ? "end" : "middle"} className="chart-axis">{axisTime(time, range, locale)}</text>)}
      {activePoint && <line x1={x(activePoint[0])} x2={x(activePoint[0])} y1={top} y2={bottom} className="chart-crosshair" />}
    </svg>
    {activePoint && <div className="chart-tooltip" role="status"><strong>{axisTime(activePoint[0], range, locale)}</strong>
      {clean.map(item => {
        const point = item.data.reduce<SeriesPoint | null>((best, current) => !best || Math.abs(current[0] - activePoint[0]) < Math.abs(best[0] - activePoint[0]) ? current : best, null);
        return point && <span key={item.name}><i style={{ background: colorFor(item) }} />{t(item.name)}<b>{formatDecimal(point[1], 1, locale)}{unit ? " " + t(unit) : ""}</b></span>;
      })}
    </div>}
  </div>;
}

export function ChartLegend({ series }: { series: ChartSeries[] }) {
  const { t } = useI18n();
  return <div className="chart-legend">{series.map(item => <span key={item.name}><i style={{ background: colorFor(item) }} />{t(item.name)}</span>)}</div>;
}

export function Sparkline({ values, label, secondary = false }: { values: number[]; label: string; secondary?: boolean }) {
  const { t } = useI18n();
  const id = useId().replaceAll(":", "");
  const data = values.filter(Number.isFinite);
  if (!data.length) return <span className="muted">—</span>;
  const maximum = Math.max(...data, 1), minimum = Math.min(...data, 0);
  const points = data.map((value, index) => (index / Math.max(data.length - 1, 1) * 96).toFixed(2) + "," + (27 - (value - minimum) / (maximum - minimum) * 23).toFixed(2)).join(" ");
  const color = secondary ? "var(--chart-secondary)" : "var(--colorBrandForeground1)";
  return <svg className="sparkline" width="96" height="32" viewBox="0 0 96 32" role="img" aria-label={t(label)}>
    <defs><linearGradient id={id} x1="0" y1="0" x2="0" y2="1"><stop stopColor={color} stopOpacity="0.18" /><stop offset="100%" stopColor={color} stopOpacity="0" /></linearGradient></defs>
    <polygon points={"0,32 " + points + " 96,32"} fill={"url(#" + id + ")"} />
    <polyline points={points} fill="none" stroke={color} strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
  </svg>;
}
