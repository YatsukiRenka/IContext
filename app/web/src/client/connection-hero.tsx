import { Card } from "@fluentui/react-components";
import { CloudRegular, DesktopRegular, LaptopRegular, ShieldCheckmarkRegular, Wifi1Regular } from "@fluentui/react-icons";
import { Sparkline } from "../shared/charts";
import { LiveBadge } from "../shared/components";
import { formatDecimal } from "../shared/format";
import { useCountUp } from "../shared/hooks";
import { useI18n } from "../shared/i18n";
import type { ClientStatus } from "../shared/types";

export function connectionLabel(status: ClientStatus): string {
  if (status.path === "lan") return "已连接·局域网";
  if (status.path === "relay") return "已连接·中转";
  return status.connecting ? "正在连接" : "未连接";
}

export function ConnectionHero({ status }: { status: ClientStatus }) {
  const { t, locale } = useI18n();
  void locale;
  const connected = status.path !== "offline";
  const state = connected ? "ok" : status.connecting ? "degraded" : "offline";
  const rtt = useCountUp(status.rtt_ms, 320);
  const samples = status.rtt_samples_ms ?? [];
  return <Card className="surface connection-hero" data-state={state}>
    <div className="hero-summary"><LiveBadge state={state} pulse={connected}>{t(connected ? t("安全连接已建立") : status.connecting ? t("正在寻找最佳路径") : t("等待连接服务端"))}</LiveBadge>
      <h2>{t(connectionLabel(status))}</h2><div className="hero-server"><ShieldCheckmarkRegular aria-hidden="true" /><span>{t("服务器")}</span><code>{status.server_id}</code></div>
    </div>
    <div className="hero-rtt"><span className="hero-caption">{t("往返延迟 · RTT")}</span><strong>{connected && status.rtt_ms > 0 ? formatDecimal(rtt, 1) : "—"}<small> ms</small></strong>
      {connected && samples.length ? <Sparkline values={samples} label={t("最近 {count} 次 RTT 采样，单位毫秒", { count: samples.length })} /> : <span className="muted">{t("等待采样")}</span>}
    </div>
    <div className="hero-route"><div className="connection-route" role="img" aria-label={connected ? t("本机经过") + t(status.path === "lan" ? t("局域网") : t("中转")) + t("连接台式机，当前路径正常") : t("本机与台式机尚未连接")}>
      <div className="route-node"><span><LaptopRegular /></span><strong>{t("本机")}</strong></div>
      <span className={"route-link" + (connected ? " active" : "")} aria-hidden="true" />
      <div className={"route-node route-via" + (connected ? " active" : "")}><span>{status.path === "relay" ? <CloudRegular /> : <Wifi1Regular />}</span><strong>{t(status.path === "relay" ? t("中转") : t("局域网"))}</strong></div>
      <span className={"route-link" + (connected ? " active" : "")} aria-hidden="true" />
      <div className="route-node"><span><DesktopRegular /></span><strong>{t("台式机")}</strong></div>
    </div></div>
  </Card>;
}
