import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { I18nProvider } from "../shared/i18n";
import { AppThemeProvider } from "../shared/theme";
import { bridge, ClientApp } from "./app";
import "../shared/styles.css";
import "../shared/pages.css";
import "./client.css";

createRoot(document.getElementById("root")!).render(<StrictMode><I18nProvider bridge={bridge} product="client" loadLanguage={async () => (await bridge.Settings()).settings.language}><AppThemeProvider bridge={bridge}><ClientApp /></AppThemeProvider></I18nProvider></StrictMode>);
