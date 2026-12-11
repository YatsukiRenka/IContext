import { useCallback } from "react";
import { Button, Card } from "@fluentui/react-components";
import { ArrowSyncRegular, CloudRegular, DatabaseRegular, EditRegular, PlugConnectedRegular, ShieldCheckmarkRegular, Wifi1Regular } from "@fluentui/react-icons";
import { EmptyState, LiveBadge, PageHeader } from "../shared/components";
import { useI18n } from "../shared/i18n";
import { formatDecimal } from "../shared/format";
import { usePolling } from "../shared/hooks";
import { SettingsCard } from "../shared/settings-pieces";
import type { ClientBridge, ClientStatus } from "../shared/types";
import { connectionLabel } from "./connection-hero";

export const targetLabel = (target: string) => ({ milvus: "Milvus", embed: "Embedding", grafana: "Grafana", relay: "中转" }[target] ?? target);

export function ConnectionPage({ bridge, status, navigate, refresh, refreshing }: {
  bridge: ClientBridge; status: ClientStatus; navigate(page: string): void; refresh(): void; refreshing: boolean;
}) {
  const { t, locale } = useI18n();
  void locale;
  const loadSettings = useCallback(() => bridge.Settings(), [bridge]);
  const settings = usePolling(loadSettings, 30000);
  const connected = status.path !== "offline";
  const lanActive = status.path === "lan";
  const relayActive = status.path === "relay";
  return <>
    <PageHeader title={t("连接")} actions={<Button icon={<ArrowSyncRegular />} disabled={refreshing} onClick={refresh}>{t("刷新连接")}</Button>} />
    <Card className="surface connection-strip"><ShieldCheckmarkRegular /><strong>{t(connectionLabel(status))}</strong><span>{t("服务器") + " "}<code>{status.server_id}</code></span><span className="connection-strip-rtt">RTT <b>{connected && status.rtt_ms > 0 ? formatDecimal(status.rtt_ms) + " ms" : "—"}</b></span></Card>
    <div className="connection-grid">
      <Card className={"surface path-detail-card" + (lanActive ? " selected-path" : "")}>
        <div className="path-detail-heading"><span className="path-detail-icon"><Wifi1Regular /></span><div><h2>{t("局域网直连")}</h2></div><LiveBadge state={lanActive ? "ok" : status.lan.state === "found" ? "degraded" : "disabled"} pulse={lanActive}>{lanActive ? t("当前路径") : status.lan.state === "found" ? t("已发现") : t("未发现")}</LiveBadge></div>
        <div className="detail-row"><span>{t("服务端地址")}</span><code>{status.lan.address || t("等待自动发现")}</code></div>
        {status.lan.last_error && <p className="detail-error">{t(status.lan.last_error)}</p>}
      </Card>
      <Card className={"surface path-detail-card" + (relayActive ? " selected-path" : "")}>
        <div className="path-detail-heading"><span className="path-detail-icon"><CloudRegular /></span><div><h2>{t("安全中转")}</h2></div><LiveBadge state={relayActive ? "ok" : status.relay.state === "ready" ? "ok" : status.relay.state === "disabled" ? "disabled" : "degraded"} pulse={relayActive}>{relayActive ? t("当前路径") : status.relay.state === "ready" ? t("备用就绪") : status.relay.state === "disabled" ? t("已停用") : t("未连接")}</LiveBadge></div>
        <div className="detail-row"><span>{t("本机中转入口")}</span><code>{status.relay.address || "—"}</code></div>
        {status.relay.last_error && <p className="detail-error">{t(status.relay.last_error)}</p>}
      </Card>
      <SettingsCard title={t("手动局域网地址")} icon={<Wifi1Regular />} className="manual-address-card">
        <p className="card-description">{t("与自动发现的地址一起尝试，连接前验证服务端身份。")}</p>
        {settings.data?.settings.manual_lan_addresses.length ? <ul className="address-list">{settings.data.settings.manual_lan_addresses.map(address => <li key={address}><span className="address-dot" /><code>{address}</code></li>)}</ul> : <EmptyState text={settings.error ? t("无法读取手动地址") : t("尚未添加手动地址")} />}
        {(settings.error || settings.data?.error) && <p className="detail-error">{settings.error || settings.data?.error}</p>}
        <div className="card-bottom"><span>{t("格式：host:port")}</span><Button size="small" icon={<EditRegular />} onClick={() => navigate("settings")}>{t("编辑地址")}</Button></div>
      </SettingsCard>
      <SettingsCard title={t("本地端口")} icon={<PlugConnectedRegular />} description={t("仅本机可访问")}>
        <div className="listener-rows">{status.listeners.map(listener => <div className="listener-row" key={listener.target}>
          <span className="listener-icon"><DatabaseRegular /></span><div><strong>{t(targetLabel(listener.target))}</strong><code>{listener.address}</code>{listener.last_error && <p className="detail-error">{t(listener.last_error)}</p>}</div>
          <LiveBadge state={!listener.enabled ? "disabled" : listener.listening ? "ok" : "offline"} pulse={false}>{!listener.enabled ? t("已停用") : listener.listening ? t("监听中") : t("未监听")}</LiveBadge>
        </div>)}</div>
        <p className="settings-hint">{t("Claude Code 通过这些端口访问台式机上的服务。")}</p>
      </SettingsCard>
    </div>
    {status.last_error && <Card className="surface connection-error"><strong>{t("连接诊断")}</strong><p>{t(status.last_error)}</p><Button size="small" onClick={() => navigate("logs")}>{t("查看日志")}</Button></Card>}
  </>;
}
