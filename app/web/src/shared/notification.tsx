import { Button } from "@fluentui/react-components";
import { CheckmarkCircleRegular, DismissRegular, ErrorCircleRegular, InfoRegular } from "@fluentui/react-icons";
import { useI18n } from "./i18n";

export interface Notice { message: string; intent: "success" | "error" | "info"; id: number }

export function Notification({ notice, dismiss }: { notice: Notice | null; dismiss(): void }) {
  const { t } = useI18n();
  return notice && <div className="notification" data-intent={notice.intent} role={notice.intent === "error" ? "alert" : "status"}>
    <span className="notification-icon">{notice.intent === "success" ? <CheckmarkCircleRegular /> : notice.intent === "error" ? <ErrorCircleRegular /> : <InfoRegular />}</span>
    <span>{notice.message}</span><Button appearance="subtle" size="small" icon={<DismissRegular />} aria-label={t("关闭通知")} onClick={dismiss} />
  </div>;
}
