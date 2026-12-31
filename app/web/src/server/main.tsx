import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { AppThemeProvider } from "../shared/theme";
import { I18nProvider } from "../shared/i18n";
import { getDefaultBridge, ServerApp } from "./app";
import "../shared/styles.css";
import "../shared/pages.css";

const bridge = getDefaultBridge();
const loadLanguage = () => bridge.Settings().then(settings => settings.language);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <I18nProvider bridge={bridge} product="server" loadLanguage={loadLanguage}>
      <AppThemeProvider bridge={bridge}><ServerApp bridge={bridge} /></AppThemeProvider>
    </I18nProvider>
  </StrictMode>,
);
