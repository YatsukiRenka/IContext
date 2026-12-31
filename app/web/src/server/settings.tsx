import { useEffect, useState } from "react";
import { Badge, Button, Field, Input, MessageBar, MessageBarBody, Switch, Tooltip } from "@fluentui/react-components";
import { ArrowUndoRegular, CheckmarkRegular, FolderOpenRegular, InfoRegular, KeyRegular, LayerRegular, LockClosedRegular, PaintBrushRegular, PlugConnectedRegular, PowerRegular, SaveRegular, ShieldCheckmarkRegular, Wifi1Regular } from "@fluentui/react-icons";
import { actionError } from "../shared/bridge";
import { PageHeader, PageSkeleton } from "../shared/components";
import { formatVersionLabel } from "../shared/format";
import { AppearanceSettings, EmbeddingSettings, SettingsCard } from "../shared/settings-pieces";
import { useI18n } from "../shared/i18n";
import type { ActionResult, ServerBridge, ServerSettings, ServerSettingsUpdate, ServerStatus } from "../shared/types";
import type { Notify } from "./types";

function settingsUpdate(settings: ServerSettings): ServerSettingsUpdate {
  return {
    language: settings.language,
    embedding_provider: settings.embedding_provider, embedding_model: settings.embedding_model,
    embedding_base_url: settings.embedding_base_url, embedding_api_key: null,
    embedding_batch_size: settings.embedding_batch_size, custom_extensions: settings.custom_extensions,
    mcp_package: settings.mcp_package,
    gateway_port: settings.gateway_port, discovery_port: settings.discovery_port, lan_enabled: settings.lan_enabled,
    relay_addr: settings.relay_addr, relay_port: settings.relay_port, relay_enabled: settings.relay_enabled,
    relay_token: null, relay_secret: null, milvus_user: settings.milvus_user, milvus_password: null,
    autostart: settings.autostart,
  };
}

function SecretField({ label, value, saved, onChange, error }: { label: string; value: string | null; saved: boolean; onChange(value: string | null): void; error?: string }) {
  const { t } = useI18n();
  return <Field label={t(label)} validationState={error ? "error" : "none"} validationMessage={error}>
    {value === null && saved ? <Button className="secret-saved" icon={<LockClosedRegular />} onClick={() => onChange("")}><span>{t("已保存")}</span><span className="secret-edit-label">{t("更改")}</span></Button> : <div className="secret-input-row"><Input type="password" autoComplete="new-password" value={value ?? ""} placeholder={t("输入") + t(label)} onChange={(_, data) => onChange(data.value)} />
      {saved && <Tooltip content={t("取消更改，保留已保存的密钥")} relationship="label"><Button appearance="subtle" icon={<ArrowUndoRegular />} aria-label={t("取消更改") + t(label)} onClick={() => onChange(null)} /></Tooltip>}
    </div>}
  </Field>;
}

export function SettingsPage({ bridge, status, notify, refresh }: { bridge: ServerBridge; status: ServerStatus | null; notify: Notify; refresh(): Promise<void> }) {
  const { t } = useI18n();
  const [settings, setSettings] = useState<ServerSettings | null>(null);
  const [draft, setDraft] = useState<ServerSettingsUpdate | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [loadError, setLoadError] = useState("");
  const [saving, setSaving] = useState(false);
  const [desktopBusy, setDesktopBusy] = useState("");

  useEffect(() => {
    let active = true;
    void bridge.Settings().then(value => { if (active) { setSettings(value); setDraft(settingsUpdate(value)); } })
      .catch(() => { if (active) setLoadError("无法读取设置，请重新打开此页面。"); });
    return () => { active = false; };
  }, [bridge]);

  const dirty = settings && draft && JSON.stringify(draft) !== JSON.stringify(settingsUpdate(settings));
  const update = <K extends keyof ServerSettingsUpdate>(key: K, value: ServerSettingsUpdate[K]) => {
    setDraft(previous => previous ? { ...previous, [key]: value } : previous);
    setErrors(previous => { const next = { ...previous }; delete next[key]; return next; });
  };
  const validationMessage = (code: string) => t(({ port: "请输入 1–65535 的有效端口", required: "请填写此项", host: "请输入有效的主机名或 IP 地址", user: "用户名不能包含冒号或控制字符" } as Record<string, string>)[code] ?? "请检查此项");

  async function save(event: React.FormEvent) {
    event.preventDefault();
    if (!draft) return;
    setSaving(true); setErrors({});
    try {
      const result = await bridge.SaveSettings(draft);
      if (!result.ok) {
        setErrors(Object.fromEntries(Object.entries(result.fields ?? {}).map(([field, code]) => [field, validationMessage(code)])));
        notify(actionError(result, t), "error"); return;
      }
      const saved = await bridge.Settings(); setSettings(saved); setDraft(settingsUpdate(saved));
      notify(t("设置已保存，服务已应用更新。"), "success"); await refresh();
    } catch { notify(t("设置保存失败，请确认应用仍在运行。"), "error"); }
    finally { setSaving(false); }
  }

  async function desktopAction(name: string, action: () => Promise<ActionResult>, message: string) {
    setDesktopBusy(name);
    try { const result = await action(); notify(result.ok ? t(message) : actionError(result, t), result.ok ? "success" : "error"); }
    catch { notify(t("操作未完成，请确认应用仍在运行。"), "error"); }
    finally { setDesktopBusy(""); }
  }

  const portField = (label: string, key: "gateway_port" | "discovery_port" | "relay_port") => <Field label={t(label)} validationState={errors[key] ? "error" : "none"} validationMessage={errors[key]}>
    <Input type="number" min={1} max={65535} step={1} value={draft?.[key] ? String(draft[key]) : ""} required={key !== "relay_port" || draft?.relay_enabled} onChange={(_, data) => update(key, Number(data.value))} />
  </Field>;

  return <>
    <PageHeader title={t("设置")} actions={<>
      <span className="save-status">{saving ? t("正在保存…") : dirty ? t("有未保存的更改") : <><CheckmarkRegular />{t("所有更改已保存")}</>}</span>
      <Button type="submit" form="server-settings" appearance="primary" icon={<SaveRegular />} disabled={!dirty || saving}>{saving ? t("正在保存…") : t("保存更改")}</Button>
    </>} />
    {loadError && <MessageBar intent="error"><MessageBarBody>{t(loadError)}</MessageBarBody></MessageBar>}
    {!settings || !draft ? <PageSkeleton /> : <form id="server-settings" className="settings-grid" onSubmit={event => void save(event)}>
      <SettingsCard title="外观" icon={<PaintBrushRegular />} className="appearance-card">
        <AppearanceSettings notify={notify} onLanguageChange={language => {
          update("language", language);
          setSettings(previous => previous ? { ...previous, language } : previous);
        }} />
      </SettingsCard>
      <SettingsCard title="启动" icon={<PowerRegular />} className="startup-card">
        <div className="setting-toggle"><div><strong>{t("登录后自动启动")}</strong><p>{t("登录 Windows 后在托盘启动。")}</p></div><Switch checked={draft.autostart} aria-label={t("登录后自动启动")} onChange={(_, data) => update("autostart", data.checked)} /></div>
        <p className="settings-hint">{t("关闭窗口后继续在系统托盘运行。")}</p>
        {settings.autostart_error && <p className="field-error">{t(settings.autostart_error)}</p>}
      </SettingsCard>
      <EmbeddingSettings value={{
        provider: draft.embedding_provider, baseURL: draft.embedding_base_url, model: draft.embedding_model,
        apiKey: draft.embedding_api_key, batchSize: draft.embedding_batch_size,
        customExtensions: draft.custom_extensions, mcpPackage: draft.mcp_package,
      }} hasAPIKey={settings.has_embedding_api_key} disabled={saving} onChange={(field, value) => {
        switch (field) {
          case "provider": update("embedding_provider", String(value)); break;
          case "baseURL": update("embedding_base_url", String(value)); break;
          case "model": update("embedding_model", String(value)); break;
          case "apiKey": update("embedding_api_key", value as string | null); break;
          case "batchSize": update("embedding_batch_size", Number(value)); break;
          case "customExtensions": update("custom_extensions", String(value)); break;
          case "mcpPackage": update("mcp_package", String(value)); break;
        }
      }} />
      <SettingsCard title="网络" icon={<Wifi1Regular />} className="network-card">
        <div className="settings-field-row">{portField("网关端口 · TCP", "gateway_port")}{portField("发现端口 · UDP", "discovery_port")}</div>
        <div className="setting-toggle compact"><div><strong>{t("允许局域网连接")}</strong><p>{t("同一网络中的设备优先直连。")}</p></div><Switch checked={draft.lan_enabled} aria-label={t("允许局域网连接")} onChange={(_, data) => update("lan_enabled", data.checked)} /></div>
        <div className="firewall-row"><Tooltip content={t("使用已保存的端口，允许专用网络中的本地子网访问")} relationship="description"><Button size="small" icon={<ShieldCheckmarkRegular />} disabled={Boolean(desktopBusy) || saving || draft.gateway_port !== settings.gateway_port || draft.discovery_port !== settings.discovery_port}
          onClick={() => void desktopAction("firewall", () => bridge.AllowLAN(), "防火墙规则已更新：仅允许专用网络中的本地子网访问。")}>{t(desktopBusy === "firewall" ? "正在更新…" : "允许通过防火墙")}</Button></Tooltip><span>{t("需要管理员授权")}</span></div>
      </SettingsCard>
      <SettingsCard title="中转" icon={<PlugConnectedRegular />} className="relay-card">
        <div className="relay-toggle"><span>{t("跨网络安全连接")}</span><Switch checked={draft.relay_enabled} aria-label={t("启用安全中转")} onChange={(_, data) => update("relay_enabled", data.checked)} /></div>
        <div className="settings-field-row relay-address-row"><Field label={t("服务器地址")} validationState={errors.relay_addr ? "error" : "none"} validationMessage={errors.relay_addr}>
          <Input value={draft.relay_addr} placeholder="relay.example.com" required={draft.relay_enabled} onChange={(_, data) => update("relay_addr", data.value)} />
        </Field>{portField("端口", "relay_port")}</div>
        <div className="settings-field-row"><SecretField label="访问 Token" saved={settings.has_relay_token} value={draft.relay_token} onChange={value => update("relay_token", value)} error={errors.relay_token} />
          <SecretField label="STCP 密钥" saved={settings.has_relay_secret} value={draft.relay_secret} onChange={value => update("relay_secret", value)} error={errors.relay_secret} /></div>
      </SettingsCard>
      <SettingsCard title="凭据" icon={<KeyRegular />} className="credentials-card">
        <div className="settings-field-row"><Field label={t("Milvus 用户")} validationState={errors.milvus_user ? "error" : "none"} validationMessage={errors.milvus_user}><Input value={draft.milvus_user} onChange={(_, data) => update("milvus_user", data.value)} autoComplete="off" /></Field>
          <SecretField label="Milvus 密码" saved={settings.has_password} value={draft.milvus_password} onChange={value => update("milvus_password", value)} error={errors.milvus_password} /></div>
        <p className="settings-hint"><LockClosedRegular />{t("敏感信息已加密保存在本机。")}</p>
      </SettingsCard>
      <SettingsCard title="关于" icon={<InfoRegular />} className="about-card">
        <div className="about-product"><span className="about-symbol"><LayerRegular /></span><div><strong>{t("IContext Server")}</strong></div><Badge appearance="tint" color="subtle" size="small">v{formatVersionLabel(status?.version ?? "0.2.0-dev", t)}</Badge></div>
        <div className="about-bottom"><div><span>{t("服务器 ID")}</span><code>{status?.server_id || t("正在读取…")}</code></div><Button size="small" icon={<FolderOpenRegular />} disabled={Boolean(desktopBusy)} onClick={() => void desktopAction("folder", () => bridge.OpenDataFolder(), "已打开应用数据目录。")}>{t("打开数据目录")}</Button></div>
      </SettingsCard>
    </form>}
  </>;
}
