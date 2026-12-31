import { useCallback, useEffect, useState } from "react";
import { Badge, Button, Field, Input, MessageBar, MessageBarBody, Switch, Textarea } from "@fluentui/react-components";
import { ArrowUploadRegular, CheckmarkRegular, DocumentKeyRegular, FolderOpenRegular, InfoRegular, LayerRegular, PaintBrushRegular, PlugConnectedRegular, PowerRegular, SaveRegular, ShieldCheckmarkRegular, Wifi1Regular } from "@fluentui/react-icons";
import { EmptyState, PageHeader, PageSkeleton } from "../shared/components";
import { formatVersionLabel } from "../shared/format";
import { AppearanceSettings, EmbeddingSettings, SettingsCard } from "../shared/settings-pieces";
import { useI18n } from "../shared/i18n";
import type { ClientBridge, ClientSettings, ClientStatus, Notify } from "../shared/types";
import type { ClientActions } from "./types";
import { UpdateControls } from "./update";

const addresses = (text: string) => text.split(/\r?\n/).map(value => value.trim()).filter(Boolean);

export function SettingsPage({ bridge, status, actions, notify, refresh }: {
  bridge: ClientBridge; status: ClientStatus; actions: ClientActions; notify: Notify; refresh(): Promise<void>;
}) {
  const { t, locale, language } = useI18n();
  void locale;
  const [saved, setSaved] = useState<ClientSettings | null>(null);
  const [draft, setDraft] = useState<ClientSettings | null>(null);
  const [manual, setManual] = useState("");
  const [loadError, setLoadError] = useState("");
  const [warning, setWarning] = useState("");
  const [validation, setValidation] = useState("");
  const load = useCallback(async () => {
    const response = await bridge.Settings();
    return response;
  }, [bridge]);
  useEffect(() => {
    let active = true;
    void load().then(response => {
      if (!active) return;
      setSaved(response.settings); setDraft(response.settings); setManual(response.settings.manual_lan_addresses.join("\n")); setWarning(response.error);
    }).catch(() => { if (active) setLoadError(t("无法读取设置，请重新打开此页面。")); });
    return () => { active = false; };
  }, [load]);
  useEffect(() => {
    setSaved(previous => previous ? { ...previous, language } : previous);
    setDraft(previous => previous ? { ...previous, language } : previous);
  }, [language]);
  const next = draft && { ...draft, manual_lan_addresses: addresses(manual) };
  const dirty = Boolean(saved && next && JSON.stringify(saved) !== JSON.stringify(next));
  const busy = Boolean(actions.busy);
  const update = <K extends keyof ClientSettings>(key: K, value: ClientSettings[K]) => {
    setDraft(previous => previous ? { ...previous, [key]: value } : previous); setValidation("");
  };

  async function save(event: React.FormEvent) {
    event.preventDefault();
    if (!next) return;
    const ports = [next.milvus_port, next.embedding_port, ...(next.grafana_enabled ? [next.grafana_port] : [])];
    if (ports.some(port => !Number.isInteger(port) || port < 1 || port > 65535) || new Set(ports).size !== ports.length) {
      setValidation(t("请输入 1–65535 的有效端口，已启用服务的端口不能重复。")); return;
    }
    const success = await actions.run("settings", () => bridge.SaveSettings(next), t("设置已保存，连接已应用更新。端口变更后请重新注册 MCP。"));
    if (!success) return;
    try { const response = await load(); setSaved(response.settings); setDraft(response.settings); setManual(response.settings.manual_lan_addresses.join("\n")); setWarning(response.error); }
    catch { notify(t("设置已保存，暂时无法读取最新设置，请重新打开此页面。"), "error"); }
  }

  async function importPairing() {
    if (await actions.run("pairing", () => bridge.ImportPairing(), t("新配对信息已导入。请删除配对文件，并重新注册 MCP。"))) await refresh();
  }

  const portField = (label: string, key: "milvus_port" | "embedding_port" | "grafana_port") => <Field label={label}><Input type="number" min={1} max={65535} step={1} required value={String(draft?.[key] ?? "")} disabled={busy} onChange={(_, data) => update(key, Number(data.value))} /></Field>;
  return <>
    <PageHeader title={t("设置")} actions={<>
      <span className="save-status">{actions.busy === "settings" ? t("正在保存…") : dirty ? t("有未保存的更改") : <><CheckmarkRegular />{t("所有更改已保存")}</>}</span>
      <Button type="submit" form="client-settings" appearance="primary" icon={<SaveRegular />} disabled={!dirty || busy}>{actions.busy === "settings" ? t("正在保存…") : t("保存更改")}</Button>
    </>} />
    {warning && <MessageBar intent="warning"><MessageBarBody>{t(warning)}</MessageBarBody></MessageBar>}
    {validation && <MessageBar intent="error"><MessageBarBody>{t(validation)}</MessageBarBody></MessageBar>}
    {loadError ? <EmptyState text={loadError} /> : !draft ? <PageSkeleton /> : <form id="client-settings" className="settings-grid client-settings-grid" onSubmit={event => void save(event)}>
      <SettingsCard title={t("关于")} icon={<InfoRegular />} className="client-about">
        <div className="about-product"><span className="about-symbol"><LayerRegular /></span><div><strong>{t("IContext Client")}</strong></div><Badge appearance="tint" color="subtle" size="small">{formatVersionLabel(status.version, t)}</Badge></div>
        <UpdateControls bridge={bridge} status={status} actions={actions} autoUpdate={draft.auto_update} setAutoUpdate={value => update("auto_update", value)} />
        <div className="about-bottom"><div><span>{t("服务器 ID")}</span><code>{status.server_id}</code></div><Button size="small" icon={<FolderOpenRegular />} disabled={busy} onClick={() => void actions.run("folder", () => bridge.OpenDataFolder(), t("已打开应用数据目录。"))}>{t("打开数据目录")}</Button></div>
      </SettingsCard>
      <SettingsCard title={t("外观")} icon={<PaintBrushRegular />} className="appearance-card"><AppearanceSettings notify={notify} /></SettingsCard>
      <SettingsCard title={t("启动")} icon={<PowerRegular />} className="startup-card">
        <div className="setting-toggle"><div><strong>{t("登录后自动启动")}</strong><p>{t("登录 Windows 后在托盘启动。")}</p></div><Switch checked={draft.autostart} disabled={busy} aria-label={t("登录后自动启动")} onChange={(_, data) => update("autostart", data.checked)} /></div>
        <p className="settings-hint">{t("关闭窗口后继续在系统托盘运行。")}</p>
      </SettingsCard>
      <EmbeddingSettings value={{
        provider: draft.embedding_provider, baseURL: draft.embedding_base_url, model: draft.embedding_model,
        apiKey: draft.embedding_api_key, batchSize: draft.embedding_batch_size, customExtensions: draft.custom_extensions, mcpPackage: draft.mcp_package,
      }} hasAPIKey={draft.has_embedding_api_key} disabled={busy} onChange={(field, value) => {
        if (field === "provider") update("embedding_provider", String(value));
        else if (field === "baseURL") update("embedding_base_url", String(value));
        else if (field === "model") update("embedding_model", String(value));
        else if (field === "apiKey") update("embedding_api_key", value as string | null);
        else if (field === "batchSize") update("embedding_batch_size", Number(value));
        else if (field === "customExtensions") update("custom_extensions", String(value));
        else update("mcp_package", String(value));
      }} />
      <SettingsCard title={t("索引")} icon={<LayerRegular />} className="auto-repair-settings">
        <div className="setting-toggle"><div><strong>{t("自动修复可疑索引")}</strong><p>{t("连接就绪且空闲时，自动强制重建本机未完成或来源未知的索引。")}</p></div><Switch checked={draft.auto_repair_enabled} disabled={busy} aria-label={t("自动修复可疑索引")} onChange={(_, data) => update("auto_repair_enabled", data.checked)} /></div>
        <p className="settings-hint">{t("手动任务优先；失败后等待 24 小时再试。关闭后，当前任务会完成。")}</p>
      </SettingsCard>
      <SettingsCard title={t("连接")} icon={<Wifi1Regular />}>
        <Field label={t("手动局域网地址")} hint={t("每行一个 host:port，与自动发现一起尝试。")}><Textarea value={manual} rows={2} resize="vertical" spellCheck={false} disabled={busy} placeholder="192.168.1.100:27200" onChange={(_, data) => { setManual(data.value); setValidation(""); }} /></Field>
        <div className="setting-toggle compact"><div><strong>{t("允许安全中转")}</strong><p>{t("局域网不可用时自动使用。")}</p></div><Switch checked={draft.relay_enabled} disabled={busy} aria-label={t("允许安全中转")} onChange={(_, data) => update("relay_enabled", data.checked)} /></div>
      </SettingsCard>
      <SettingsCard title={t("本地端口")} icon={<PlugConnectedRegular />} description={t("仅监听 127.0.0.1")}>
        <div className="client-port-fields">{portField("Milvus", "milvus_port")}{portField("Embedding", "embedding_port")}{portField("Grafana", "grafana_port")}</div>
        <div className="setting-toggle compact"><div><strong>{t("启用 Grafana 端口")}</strong><p>{t("需要时将此端口转发到服务端。")}</p></div><Switch checked={draft.grafana_enabled} disabled={busy} aria-label={t("启用 Grafana 端口")} onChange={(_, data) => update("grafana_enabled", data.checked)} /></div>
        <p className="settings-hint">{t("修改端口并保存后，请重新注册 Claude Code MCP。")}</p>
      </SettingsCard>
      <SettingsCard title={t("配对")} icon={<DocumentKeyRegular />}>
        <div className="pairing-current"><ShieldCheckmarkRegular /><div><strong>{t("已与服务端安全配对")}</strong><code>{status.server_id}</code></div></div>
        <div className="pairing-settings-row"><p>{t("用 U 盘传输配对文件，导入后删除。")}</p><Button size="small" icon={<ArrowUploadRegular />} disabled={busy} onClick={() => void importPairing()}>{actions.busy === "pairing" ? t("正在导入…") : t("导入新配对")}</Button></div>
      </SettingsCard>
    </form>}
  </>;
}
