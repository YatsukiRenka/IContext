import { Badge, Button, Card, MessageBar, MessageBarBody, Select } from "@fluentui/react-components";
import { ArrowUploadRegular, DesktopRegular, DocumentKeyRegular, LayerRegular, ShieldCheckmarkRegular, UsbStickRegular } from "@fluentui/react-icons";
import { useAppTheme } from "../shared/theme";
import { useI18n } from "../shared/i18n";
import type { ClientBridge, ThemePreference } from "../shared/types";
import type { ClientActions } from "./types";

export function WelcomePage({ bridge, actions, error }: { bridge: ClientBridge; actions: ClientActions; error: string }) {
  const { t, locale } = useI18n();
  void locale;
  const theme = useAppTheme();
  return <main className="welcome-page">
    <header className="welcome-topline"><div className="brand"><span className="brand-symbol"><LayerRegular /></span><div className="brand-text"><strong>IContext</strong><span>{t("客户端")}</span></div></div>
      <Select aria-label={t("主题设置")} value={theme.preference} disabled={theme.saving} onChange={(_, data) => void theme.setPreference(data.value as ThemePreference).catch(() => {})}>
        <option value="system">{t("跟随系统")}</option><option value="light">{t("浅色")}</option><option value="dark">{t("深色")}</option>
      </Select>
    </header>
    <div className="welcome-content"><Card className="surface welcome-card">
      <span className="welcome-symbol" aria-hidden="true"><DocumentKeyRegular /></span><Badge appearance="tint" color="informative" className="welcome-eyebrow">{t("首次连接")}</Badge>
      <h1>{t("连接服务端")}</h1>
      <div className="welcome-steps">
        <div><span><DesktopRegular /></span><strong>{t("1. 服务端导出")}</strong><p>{t("添加客户端，保存配对文件")}</p></div>
        <i aria-hidden="true" /><div><span><UsbStickRegular /></span><strong>{t("2. U 盘传输")}</strong><p>{t("将文件带到这台电脑")}</p></div>
        <i aria-hidden="true" /><div><span><ArrowUploadRegular /></span><strong>{t("3. 导入并连接")}</strong><p>{t("自动选择局域网或中转")}</p></div>
      </div>
      {error && <MessageBar intent="error"><MessageBarBody>{t(error)}</MessageBarBody></MessageBar>}
      <Button appearance="primary" size="large" icon={<ArrowUploadRegular />} disabled={Boolean(actions.busy)} onClick={() => void actions.run("pairing", () => bridge.ImportPairing(), t("配对信息已导入，正在连接服务端。导入后请删除配对文件。"))}>{actions.busy === "pairing" ? t("正在导入…") : t("导入配对文件")}</Button>
      <p className="welcome-file">{t("选择服务端导出的") + " "}<code>.icontext-pair</code> {t("文件")}</p>
      <div className="welcome-security"><ShieldCheckmarkRegular /><span>{t("配对文件含连接凭据，请使用 U 盘传输，导入后删除。")}</span></div>
    </Card></div>
  </main>;
}
