import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { I18nProvider } from "../shared/i18n";
import { AppThemeProvider } from "../shared/theme";
import { getDefaultBridge, ClientApp } from "./app";
import "../shared/styles.css";
import "../shared/pages.css";
import "./client.css";

const bridge = getDefaultBridge();
createRoot(document.getElementById("root")!).render(<StrictMode><I18nProvider bridge={bridge} product="client" loadLanguage={async () => (await bridge.Settings()).settings.language}><AppThemeProvider bridge={bridge}><ClientApp bridge={bridge} /></AppThemeProvider></I18nProvider></StrictMode>);
