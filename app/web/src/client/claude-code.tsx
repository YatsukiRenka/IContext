import { Badge, Button, Card, MessageBar, MessageBarBody, Tooltip } from "@fluentui/react-components";
import { ArrowSyncRegular, CodeRegular, DeleteRegular, InfoRegular, PlugConnectedRegular, WarningRegular } from "@fluentui/react-icons";
import { LiveBadge, PageHeader } from "../shared/components";
import { isIndexRunning } from "../shared/indexing";
import { SettingsCard } from "../shared/settings-pieces";
import type { ClientBridge, ClientStatus, IndexStatus } from "../shared/types";
import { targetLabel } from "./connection";
import type { ClientActions } from "./types";
import { useI18n } from "../shared/i18n";

const labels = { checking: "正在读取配置", registered: "已注册", stale: "配置已过期", missing: "未注册", unknown: "状态未知" };
const connectionLabels = { connected: "连接正常", failed: "连接失败", missing: "未找到注册", not_found: "未找到 Claude Code", unknown: "结果未知" };

export function ClaudeCodePage({ bridge, status, index, indexError, actions }: { bridge: ClientBridge; status: ClientStatus; index: IndexStatus | null; indexError: string; actions: ClientActions }) {
  const { t, locale } = useI18n();
  const mcp = status.mcp;
  const migration = status.migration;
  const hasPortConflicts = migration.conflicts.length > 0;
  const mcpState = mcp.state === "registered" ? "ok" : "degraded";
  const indexBusy = isIndexRunning(index?.state) || Boolean(index?.queue.length);
  const disabledReason = indexBusy ? t("索引任务正在运行或排队，请完成或取消后再检测连接或更改注册。")
    : indexError ? t("无法读取索引任务状态，请刷新后重试。") : !index ? t("正在读取索引任务状态…") : "";
  const disabled = Boolean(actions.busy || disabledReason);
  return <>
    <PageHeader title={t("Claude Code")} badge={<Badge appearance="tint" color="informative" size="small">MCP</Badge>} />
    {hasPortConflicts && <Card className="surface migration-banner"><span className="migration-icon"><WarningRegular /></span><div><h2>{t("检测到本地端口占用")}</h2>
      <p>{t("请关闭占用端口的程序，或在设置中调整本地端口。")}</p>
      {migration.conflicts.map(conflict => <p key={conflict.target + conflict.port}>{t(targetLabel(conflict.target))} · {conflict.address || "127.0.0.1:" + conflict.port} · {t("进程 {pid}", { pid: conflict.pid })}</p>)}
    </div></Card>}
    {migration.last_error && <MessageBar intent="warning"><MessageBarBody>{t("无法检查本地端口占用：")}{t(migration.last_error)}</MessageBarBody></MessageBar>}
    <Card className="surface mcp-hero"><span className="mcp-symbol"><CodeRegular /></span><div className="mcp-identity"><span className="hero-caption">{t("Claude Code 扩展")}</span><div className="mcp-title"><h2>claude-context</h2><LiveBadge state={mcpState} pulse={false}>{t(labels[mcp.state] ?? t("状态未知"))}</LiveBadge></div>{(mcp.state === "stale" || mcp.state === "unknown") && <p className="mcp-config-note">{t(mcp.state === "stale" ? t("注册配置与当前端口或软件包不一致，请重新注册。") : t("无法读取用户配置，暂不能确认注册状态。"))}</p>}</div>
      <div className="mcp-actions">
        <Tooltip relationship="description" content={t(disabledReason || t("使用当前端口更新 Claude Code 用户配置"))}><span tabIndex={disabledReason ? 0 : undefined}><Button appearance="primary" icon={<ArrowSyncRegular />} disabled={disabled} onClick={() => void actions.run("register", () => bridge.RegisterMCP(), t("Claude Code MCP 注册已更新，请按需检测连接。"))}>{t(actions.busy === "register" ? t("正在注册…") : mcp.registered ? t("重新注册") : t("注册 MCP"))}</Button></span></Tooltip>
        <Tooltip relationship="description" content={t(disabledReason || t("启动 MCP 服务并检测连接，仅在点击时运行"))}><span tabIndex={disabledReason ? 0 : undefined}><Button icon={<PlugConnectedRegular />} disabled={disabled} onClick={() => void actions.run("check-mcp", () => bridge.CheckMCPConnection(), t("Claude Code MCP 连接检测通过。"))}>{t(actions.busy === "check-mcp" ? t("正在检测…") : t("检测连接"))}</Button></span></Tooltip>
        <Tooltip relationship="description" content={t(disabledReason || t("从 Claude Code 用户配置移除 claude-context"))}><span tabIndex={disabledReason ? 0 : undefined}><Button icon={<DeleteRegular />} disabled={disabled || !mcp.registered} onClick={() => void actions.run("remove", () => bridge.RemoveMCP(), t("Claude Code MCP 注册已移除。"))}>{t(actions.busy === "remove" ? t("正在移除…") : t("移除注册"))}</Button></span></Tooltip>
      </div>
    </Card>
    <div className="mcp-last-check">{mcp.last_checked_at ? <><span>{t("上次检测连接")}</span><time dateTime={mcp.last_checked_at}>{new Date(mcp.last_checked_at).toLocaleString(locale, { hour12: false })}</time><span>{t(mcp.connection_state ? connectionLabels[mcp.connection_state] : t("配置已更改，请重新检测"))}</span></> : <span>{t("尚未检测连接 · 连接状态仅在点击「检测连接」后更新")}</span>}</div>
    {indexBusy && <MessageBar intent="info"><MessageBarBody>{t("索引任务正在运行或排队，检测连接与注册操作已暂停。新开 Claude Code 会话也可能干扰共享索引状态，建议索引完成后再打开。")}</MessageBarBody></MessageBar>}
    {mcp.last_error && <MessageBar className="mcp-connection-error" intent="error"><MessageBarBody>{mcp.connection_state === "not_found" ? t("请先安装 Claude Code，并重新启动 IContext 客户端。") : t("上次连接检测未通过，请检查本地端口或重新注册。")}<span className="diagnostic-detail">{t(mcp.last_error)}</span></MessageBarBody></MessageBar>}
    <div className="connection-grid">
      <SettingsCard title={t("服务入口")} icon={<PlugConnectedRegular />} className="mcp-endpoints-card">
        <div className="mcp-endpoints">{status.listeners.filter(listener => listener.target === "milvus" || listener.target === "embed").map(listener => <div className="detail-row" key={listener.target}><span>{t(targetLabel(listener.target))}</span><code>{listener.address}</code></div>)}</div>
      </SettingsCard>
    </div>
    <div className="mcp-package-note"><InfoRegular /><span>{t("claude-context-mcp · 用户级注册 · 首次注册可能需要下载依赖")}</span></div>
  </>;
}
