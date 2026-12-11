import type { ReactNode } from "react";
import { Button, Card, Field, Input, Select } from "@fluentui/react-components";
import { CheckmarkRegular, DesktopRegular, PlugConnectedRegular, WeatherMoonRegular, WeatherSunnyRegular } from "@fluentui/react-icons";
import { resolveLanguage, translate, useI18n } from "./i18n";
import { useAppTheme } from "./theme";
import type { LanguageSetting, Notify, ThemePreference } from "./types";

export function SettingsCard({ title, icon, children, className = "", description }: { title: string; icon: ReactNode; children: ReactNode; className?: string; description?: string }) {
  const { t } = useI18n();
  return <Card className={"surface settings-card " + className}><div className="settings-card-heading"><span className="settings-icon">{icon}</span><h2>{t(title)}</h2>{description && <span>{t(description)}</span>}</div>{children}</Card>;
}

const themeOptions: { value: ThemePreference; label: string; icon: ReactNode }[] = [
  { value: "system", label: "跟随系统", icon: <DesktopRegular /> },
  { value: "light", label: "浅色", icon: <WeatherSunnyRegular /> },
  { value: "dark", label: "深色", icon: <WeatherMoonRegular /> },
];

export function ThemePicker({ notify }: { notify: Notify }) {
  const theme = useAppTheme();
  const { t } = useI18n();
  return <div className="theme-options" role="group" aria-label={t("主题设置")}>{themeOptions.map(option => <Button key={option.value} className={"theme-option theme-" + option.value} aria-pressed={theme.preference === option.value} disabled={theme.saving}
    onClick={() => void theme.setPreference(option.value).then(() => notify(t("外观已切换并保存。"), "success")).catch(error => notify(error instanceof Error ? error.message : String(error), "error"))}>
    <span className="theme-thumbnail" aria-hidden="true"><i className="theme-thumb-nav" /><i className="theme-thumb-card" /><i className="theme-thumb-line" /></span>
    <span className="theme-option-label">{option.icon}{t(option.label)}{theme.preference === option.value && <CheckmarkRegular className="theme-check" />}</span>
  </Button>)}</div>;
}

export function AppearanceSettings({ notify, onLanguageChange }: { notify: Notify; onLanguageChange?(language: LanguageSetting): void }) {
  const { language, setLanguage, t } = useI18n();
  return <div className="appearance-settings">
    <Field label={t("Theme")}><ThemePicker notify={notify} /></Field>
    <Field label={t("Language")}>
      <Select value={language} onChange={(_, data) => {
        const next = data.value as LanguageSetting;
        void setLanguage(next).then(() => { onLanguageChange?.(next); notify(translate(resolveLanguage(next), "Language setting saved."), "success"); })
          .catch(error => notify(error instanceof Error ? error.message : String(error), "error"));
      }}>
        <option value="system">{t("Follow system")}</option>
        <option value="en">English</option>
        <option value="zh-CN">简体中文</option>
      </Select>
    </Field>
  </div>;
}

export interface EmbeddingValues {
  provider: string;
  baseURL: string;
  model: string;
  apiKey: string | null;
  batchSize: number;
  customExtensions: string;
  mcpPackage: string;
}

export type EmbeddingField = keyof EmbeddingValues;

export function EmbeddingSettings({ value, hasAPIKey, disabled, onChange }: {
  value: EmbeddingValues;
  hasAPIKey: boolean;
  disabled?: boolean;
  onChange(field: EmbeddingField, value: string | number | null): void;
}) {
  const { t } = useI18n();
  return <SettingsCard title={t("Embedding & MCP")} icon={<PlugConnectedRegular />} className="embedding-settings-card">
    <div className="settings-field-row">
      <Field label={t("Provider")}><Input value={value.provider} disabled={disabled} onChange={(_, data) => onChange("provider", data.value)} /></Field>
      <Field label={t("Base URL")} hint={t("Optional; leave blank to use the local tunnel")}><Input value={value.baseURL} disabled={disabled} onChange={(_, data) => onChange("baseURL", data.value)} /></Field>
    </div>
    <div className="settings-field-row">
      <Field label={t("Model")}><Input value={value.model} disabled={disabled} onChange={(_, data) => onChange("model", data.value)} /></Field>
      <Field label={t("API Key")}>
        <Input type="password" autoComplete="new-password" value={value.apiKey ?? ""} placeholder={hasAPIKey ? t("Leave blank to keep the saved key") : ""} disabled={disabled}
          onChange={(_, data) => onChange("apiKey", data.value === "" ? null : data.value)} />
      </Field>
    </div>
    <div className="settings-field-row">
      <Field label={t("Batch Size")}><Input type="number" min={1} step={1} value={value.batchSize > 0 ? String(value.batchSize) : ""} disabled={disabled} onChange={(_, data) => onChange("batchSize", Number(data.value))} /></Field>
      <Field label={t("Custom Extensions")}><Input value={value.customExtensions} disabled={disabled} onChange={(_, data) => onChange("customExtensions", data.value)} /></Field>
    </div>
    <Field label={t("MCP Package")}><Input value={value.mcpPackage} disabled={disabled} onChange={(_, data) => onChange("mcpPackage", data.value)} /></Field>
  </SettingsCard>;
}
