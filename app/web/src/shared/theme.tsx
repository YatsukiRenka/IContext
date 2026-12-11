import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { FluentProvider, webDarkTheme, webLightTheme } from "@fluentui/react-components";
import { useMediaQuery } from "./hooks";
import { isThemePreference, resolveTheme } from "./theme-resolution";
import { useI18n } from "./i18n";
import type { ResolvedTheme, ThemeBridge, ThemePreference } from "./types";

interface ThemeContextValue {
  preference: ThemePreference;
  resolved: ResolvedTheme;
  saving: boolean;
  error: string;
  setPreference(theme: ThemePreference): Promise<void>;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

export function AppThemeProvider({ bridge, children }: { bridge: ThemeBridge; children: ReactNode }) {
  const { t } = useI18n();
  const parameters = new URLSearchParams(window.location.search);
  const override = parameters.get("mock") === "1" ? parameters.get("theme") : null;
  const [preference, setValue] = useState<ThemePreference>(isThemePreference(override) ? override : "system");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const dark = useMediaQuery("(prefers-color-scheme: dark)");
  const resolved = resolveTheme(preference, dark);

  useEffect(() => {
    let active = true;
    if (isThemePreference(override)) return;
    void bridge.GetTheme().then(theme => {
      if (active) setValue(isThemePreference(theme) ? theme : "system");
    }).catch(() => { if (active) setError(t("无法读取外观设置，请重试。")); });
    return () => { active = false; };
  }, [bridge, override, t]);

  useEffect(() => {
    document.documentElement.dataset.theme = resolved;
    document.documentElement.style.colorScheme = resolved;
    void bridge.SyncTheme(resolved).then(() => {
      document.documentElement.classList.toggle("native", Boolean((window as Window & { _wails?: unknown })._wails));
    }).catch(() => setError(t("无法同步窗口外观，请重试。")));
  }, [bridge, resolved, dark, t]);

  const setPreference = useCallback(async (theme: ThemePreference) => {
    setSaving(true);
    setError("");
    try {
      await bridge.SetTheme(theme);
      setValue(theme);
    } catch (error) {
      setError(t("外观设置保存失败，请重试。"));
      throw error;
    } finally { setSaving(false); }
  }, [bridge, t]);

  const value = useMemo(() => ({ preference, resolved, saving, error, setPreference }), [preference, resolved, saving, error, setPreference]);
  return (
    <ThemeContext.Provider value={value}>
      <FluentProvider theme={resolved === "dark" ? webDarkTheme : webLightTheme} className="fluent-root" style={{ backgroundColor: "transparent" }}>
        {children}
      </FluentProvider>
    </ThemeContext.Provider>
  );
}

export function useAppTheme(): ThemeContextValue {
  const context = useContext(ThemeContext);
  if (!context) throw new Error("AppThemeProvider is required");
  return context;
}
