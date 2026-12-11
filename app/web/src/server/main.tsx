import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { AppThemeProvider } from "../shared/theme";
import { I18nProvider } from "../shared/i18n";
import { bridge, ServerApp } from "./app";
import "../shared/styles.css";
import "../shared/pages.css";

const loadLanguage = () => bridge.Settings().then(settings => settings.language);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <I18nProvider bridge={bridge} product="server" loadLanguage={loadLanguage}>
      <AppThemeProvider bridge={bridge}><ServerApp /></AppThemeProvider>
    </I18nProvider>
  </StrictMode>,
);
