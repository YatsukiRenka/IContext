import { useMemo, useState } from "react";
import {
  Avatar, Badge, Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody, Tooltip,
} from "@fluentui/react-components";
import { AddRegular, ArrowDownloadRegular, ArrowUploadRegular, DeleteRegular, DismissRegular, PeopleRegular, PlugConnectedRegular, PlugDisconnectedRegular, ShieldCheckmarkRegular, Wifi1Regular } from "@fluentui/react-icons";
import { actionError } from "../shared/bridge";
import { KpiCard, LiveBadge, PageHeader, PageSkeleton } from "../shared/components";
import { formatBuild, formatBytes, formatDecimal, formatNumber, relativeTime } from "../shared/format";
import { DataTable } from "../shared/table";
import type { DataColumn } from "../shared/table";
import type { PairedClient, ServerBridge, ServerStatus } from "../shared/types";
import type { Notify } from "./types";
import { useI18n } from "../shared/i18n";

const searchText = (row: PairedClient) => row.name + " " + row.path + " " + row.remote_addr;
const rowKey = (row: PairedClient) => row.fingerprint;

export function ClientsPage({ status, bridge, refresh, notify }: { status: ServerStatus | null; bridge: ServerBridge; refresh(): Promise<void>; notify: Notify }) {
  const { t, locale } = useI18n();
  const [adding, setAdding] = useState(false);
  const [name, setName] = useState("");
  const [addError, setAddError] = useState("");
  const [removing, setRemoving] = useState<PairedClient | null>(null);
  const [removeError, setRemoveError] = useState("");
  const [busy, setBusy] = useState("");
  const clients = status?.clients ?? [];
  const online = clients.filter(row => row.connected);
  const disabled = clients.filter(row => !row.enabled).length;
  const averageRtt = (path: string) => {
    const samples = online.filter(row => row.path === path && row.rtt_ms !== null).map(row => row.rtt_ms as number);
    if (!samples.length) return null;
    return <>{t("平均延迟 ")}<strong>{formatDecimal(samples.reduce((sum, value) => sum + value, 0) / samples.length, 1, locale)}</strong> ms</>;
  };

  async function toggle(row: PairedClient) {
    setBusy(row.fingerprint);
    try {
      const result = await bridge.SetClientEnabled(row.fingerprint, !row.enabled);
      if (!result.ok) { notify(actionError(result, t), "error"); return; }
      notify(t(row.enabled ? "已停用并断开连接：{name}" : "已启用：{name}", { name: row.name }), "success");
      await refresh();
    } catch { notify(t("无法修改客户端状态，请确认应用仍在运行。"), "error"); }
    finally { setBusy(""); }
  }

  const columns = useMemo<DataColumn<PairedClient>[]>(() => [
    { id: "name", label: "客户端", className: "client-name-column", sortValue: row => row.name,
      render: row => <div className="client-identity"><Avatar name={row.name} size={32} shape="square" color={row.enabled ? "brand" : "neutral"} /><div><strong>{row.name}</strong><span>{t(row.enabled ? "已启用" : "已停用")}</span></div></div> },
    { id: "build", label: "客户端版本", className: "client-build-column", sortValue: row => row.build_id,
      render: row => <div className="client-build-cell"><span title={row.build_id || undefined}>{row.build_id ? formatBuild(row.build_id).slice(5) : t("未知")}</span><Badge appearance="tint" size="small" color={row.build_state === "available" ? "warning" : row.build_state === "latest" ? "success" : "subtle"}>{t(row.build_state === "available" ? "可更新" : row.build_state === "latest" ? "最新" : "未知")}</Badge></div> },
    { id: "connected", label: "状态", className: "client-state-column", sortValue: row => row.connected ? 1 : 0,
      render: row => <LiveBadge state={row.connected ? "ok" : "disabled"} pulse={row.connected}>{t(row.connected ? "在线" : "离线")}</LiveBadge> },
    { id: "path", label: "连接路径", className: "client-path-column", sortValue: row => row.path,
      render: row => <span className="path-cell" title={row.connected ? row.remote_addr : t("尚未连接")}>{row.connected ? row.path === "lan" ? <><Wifi1Regular />{t("局域网")}</> : <><PlugConnectedRegular />{t("中转")}</> : "—"}</span> },
    { id: "rtt", label: "延迟", className: "client-rtt-column", sortValue: row => row.rtt_ms ?? -1,
      render: row => <span className="tabular">{row.connected && row.rtt_ms !== null ? <>{formatDecimal(row.rtt_ms, 1, locale)}<small> ms</small></> : "—"}</span> },
    { id: "streams", label: "通道", className: "client-streams-column", sortValue: row => row.streams, render: row => <span className="tabular">{row.streams}</span> },
    { id: "bytes", label: "传输流量", className: "client-bytes-column", sortValue: row => row.bytes_up + row.bytes_down,
      render: row => <div className="traffic-cell"><span><ArrowUploadRegular />{formatBytes(row.bytes_up, locale)}</span><span><ArrowDownloadRegular />{formatBytes(row.bytes_down, locale)}</span></div> },
    { id: "last_seen", label: "最近在线", className: "client-seen-column", sortValue: row => row.last_seen ?? "", render: row => <span className="muted">{relativeTime(row.last_seen, locale)}</span> },
    { id: "actions", label: "操作", className: "client-actions-column", render: row => <div className="row-actions">
      <Tooltip content={t(row.enabled ? "停用并断开连接" : "启用客户端")} relationship="description"><Button appearance="subtle" size="small" icon={row.enabled ? <PlugDisconnectedRegular /> : <PlugConnectedRegular />} disabled={Boolean(busy)} aria-label={t(row.enabled ? "停用并断开连接" : "启用客户端") + " " + t("客户端“{name}”", { name: row.name })} onClick={() => void toggle(row)} /></Tooltip>
      <Tooltip content={t("撤销访问权限")} relationship="description"><Button className="danger-action" appearance="subtle" size="small" icon={<DeleteRegular />} disabled={Boolean(busy)} aria-label={t("撤销客户端“{name}”", { name: row.name })} onClick={() => { setRemoveError(""); setRemoving(row); }} /></Tooltip>
    </div> },
  ], [busy, bridge, refresh, notify, t, locale]);

  async function addClient(event: React.FormEvent) {
    event.preventDefault();
    setBusy("add"); setAddError("");
    try {
      const result = await bridge.AddClient(name.trim());
      if (result.cancelled) return;
      if (!result.ok) { setAddError(result.fields?.name === "duplicate" ? t("客户端名称已存在，请换一个名称。") : result.fields?.name ? t("请输入有效的客户端名称。") : actionError(result, t)); return; }
      setAdding(false); setName("");
      notify(t("已导出 {filename}。请用 U 盘转移，客户端导入后立即删除。", { filename: result.filename ?? "" }), "success");
      await refresh();
    } catch { setAddError(t("配对文件导出失败，请重试。")); }
    finally { setBusy(""); }
  }

  async function removeClient() {
    if (!removing) return;
    setBusy("remove"); setRemoveError("");
    try {
      const result = await bridge.RemoveClient(removing.fingerprint);
      if (!result.ok) { setRemoveError(actionError(result, t)); return; }
      notify(t("已撤销客户端“{name}”的访问权限。", { name: removing.name }), "success"); setRemoving(null);
      await refresh();
    } catch { setRemoveError(t("撤销失败，请确认应用仍在运行。")); }
    finally { setBusy(""); }
  }

  return <>
    <PageHeader title={t("客户端")} actions={<Button appearance="primary" icon={<AddRegular />} onClick={() => { setName(""); setAddError(""); setAdding(true); }}>{t("添加客户端")}</Button>} />
    {!status ? <PageSkeleton /> : <>
      <div className="summary-grid four-columns">
        <KpiCard label="已配对设备" value={clients.length} icon={<PeopleRegular />} secondary={disabled ? <><strong>{formatNumber(disabled, locale)}</strong>{t("台已停用")}</> : null} />
        <KpiCard label="当前在线" value={online.length} icon={<PlugConnectedRegular />} />
        <KpiCard label="局域网直连" value={online.filter(row => row.path === "lan").length} icon={<Wifi1Regular />} secondary={averageRtt("lan")} />
        <KpiCard label="安全中转" value={online.filter(row => row.path === "relay").length} icon={<ShieldCheckmarkRegular />} secondary={averageRtt("relay")} />
      </div>
      <DataTable rows={clients} columns={columns} searchText={searchText} rowKey={rowKey} searchPlaceholder="搜索客户端名称或地址…" emptyText="还没有配对的客户端，添加一台设备开始使用。"
        toolbar={<LiveBadge>{t("每 2 秒更新")}</LiveBadge>}
        footer={<><span /><span>{t("{online} 台在线 / {total} 台设备", { online: formatNumber(online.length, locale), total: formatNumber(clients.length, locale) })}</span></>} />
    </>}
    <Dialog open={adding} onOpenChange={(_, data) => { if (!busy) setAdding(data.open); }}>
      <DialogSurface className="client-dialog"><form onSubmit={event => void addClient(event)}><DialogBody>
      <DialogTitle action={<Button appearance="subtle" icon={<DismissRegular />} aria-label={t("关闭添加客户端")} disabled={Boolean(busy)} onClick={() => setAdding(false)} />}>{t("添加客户端")}</DialogTitle>
        <DialogContent><p className="dialog-description">{t("为新设备创建独立证书，并导出配对文件。")}</p>
          <Field label={t("客户端名称")} required validationState={addError ? "error" : "none"} validationMessage={addError}>
            <Input autoFocus value={name} onChange={(_, data) => setName(data.value)} placeholder={t("例如：工作笔记本")} maxLength={64} disabled={Boolean(busy)} required />
          </Field><div className="pairing-hint"><ShieldCheckmarkRegular /><p>{t("配对文件含私钥。请使用 U 盘转移，客户端导入后立即删除。")}</p></div>
        </DialogContent><DialogActions><Button onClick={() => setAdding(false)} disabled={Boolean(busy)}>{t("取消")}</Button><Button type="submit" appearance="primary" disabled={Boolean(busy) || !name.trim()}>{t(busy === "add" ? "正在导出…" : "创建并导出")}</Button></DialogActions>
      </DialogBody></form></DialogSurface>
    </Dialog>
    <Dialog open={Boolean(removing)} modalType="alert" onOpenChange={(_, data) => { if (!busy && !data.open) setRemoving(null); }}>
      <DialogSurface className="client-dialog"><DialogBody><DialogTitle>{t("撤销客户端访问权限？")}</DialogTitle>
        <DialogContent><p className="dialog-description">{removing && t("客户端“{name}”将立即断开连接，访问权限被撤销。重新连接需要重新配对。", { name: removing.name })}</p>
          {removeError && <MessageBar intent="error"><MessageBarBody>{removeError}</MessageBarBody></MessageBar>}
        </DialogContent><DialogActions><Button autoFocus onClick={() => setRemoving(null)} disabled={Boolean(busy)}>{t("取消")}</Button><Button appearance="primary" className="danger-button" onClick={() => void removeClient()} disabled={Boolean(busy)}>{t(busy === "remove" ? "正在撤销…" : "撤销访问")}</Button></DialogActions>
      </DialogBody></DialogSurface>
    </Dialog>
  </>;
}
