import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import type { ActionResult, LanguageSetting } from "./types";
import { en } from "./locales/en";
import { zhCN } from "./locales/zh-CN";

export type Locale = "en" | "zh-CN";
export type Translate = (key: string, vars?: Record<string, string | number>) => string;

export interface LanguageBridge {
  readonly mock: boolean;
  SetLanguage(language: LanguageSetting): Promise<ActionResult>;
}

interface I18nContextValue {
  language: LanguageSetting;
  locale: Locale;
  error: string;
  t: Translate;
  setLanguage(language: LanguageSetting): Promise<void>;
}

export function isLanguageSetting(value: string | null | undefined): value is LanguageSetting {
  return value === "system" || value === "en" || value === "zh-CN";
}

export function resolveLanguage(setting: LanguageSetting, navigatorLang?: string): Locale {
  if (setting === "en") return "en";
  if (setting === "zh-CN") return "zh-CN";
  const language = (navigatorLang ?? (typeof navigator === "undefined" ? "en" : navigator.language)).toLowerCase();
  return language.startsWith("zh") ? "zh-CN" : "en";
}

export function translate(locale: Locale, key: string, vars?: Record<string, string | number>): string {
  const catalog = locale === "en" ? en : zhCN;
  const message = catalog[key] ?? key;
  if (!vars) return message;
  return message.replace(/\{([^{}]+)\}/g, (placeholder, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : placeholder);
}

const defaultContext: I18nContextValue = {
  language: "system",
  locale: "zh-CN",
  error: "",
  t: (key, vars) => translate("zh-CN", key, vars),
  setLanguage: async () => { throw new Error("Language changes require I18nProvider"); },
};

const I18nContext = createContext(defaultContext);

function mockLanguageOverride(bridge: LanguageBridge): LanguageSetting | null {
  if (!bridge.mock) return null;
  const value = new URLSearchParams(window.location.search).get("lang");
  return value === "en" || value === "zh-CN" ? value : null;
}

export function I18nProvider({ bridge, product, loadLanguage, initialLanguage, children }: {
  bridge: LanguageBridge;
  product: "server" | "client";
  loadLanguage(): Promise<LanguageSetting>;
  initialLanguage?: LanguageSetting;
  children: ReactNode;
}) {
  const queryLanguage = mockLanguageOverride(bridge);
  const [language, setLanguageValue] = useState<LanguageSetting>(() => queryLanguage ?? initialLanguage ?? "system");
  const [error, setError] = useState("");
  const locale = resolveLanguage(language);
  const t = useCallback<Translate>((key, vars) => translate(locale, key, vars), [locale]);

  useEffect(() => {
    if (queryLanguage) return;
    let active = true;
    void loadLanguage().then(value => {
      if (active) setLanguageValue(value);
    }).catch(reason => {
      if (active) setError(reason instanceof Error ? reason.message : String(reason));
    });
    return () => { active = false; };
  }, [loadLanguage, queryLanguage]);

  useEffect(() => {
    document.documentElement.lang = locale;
    document.title = t(product === "server" ? "IContext Server" : "IContext Client");
  }, [locale, product, t]);

  const setLanguage = useCallback(async (next: LanguageSetting) => {
    try {
      const result = await bridge.SetLanguage(next);
      if (!result.ok) throw new Error(result.error ? t(result.error) : t("语言设置无法保存。"));
      setError("");
      setLanguageValue(next);
    } catch (reason) {
      const message = reason instanceof Error ? reason.message : String(reason);
      setError(message);
      throw new Error(message);
    }
  }, [bridge, t]);

  const value = useMemo(() => ({ language, locale, error, t, setLanguage }), [language, locale, error, t, setLanguage]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  return useContext(I18nContext);
}
