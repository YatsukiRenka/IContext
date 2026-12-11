import { useId, useState } from "react";
import { Button } from "@fluentui/react-components";
import { ChevronDownRegular, ChevronRightRegular } from "@fluentui/react-icons";
import { useI18n } from "../shared/i18n";

export function IndexDetails({ message, lines = [] }: { message: string; lines?: string[] }) {
  const { t, locale } = useI18n();
  void locale;
  const [expanded, setExpanded] = useState(false);
  const id = useId();
  return <div className="index-details">
    <Button size="small" appearance="subtle" icon={expanded ? <ChevronDownRegular /> : <ChevronRightRegular />} aria-expanded={expanded} aria-controls={id} onClick={() => setExpanded(value => !value)}>{t("详细信息")}</Button>
    <div id={id} className="index-details-body" hidden={!expanded}>
      <p className="index-result-message">{t(message)}</p>
      {lines.length > 0 ? <><span className="index-stderr-label">{t("MCP 标准错误 · 最近") + " "}{Math.min(lines.length, 30)} {t("行 · 已脱敏")}</span><pre className="index-stderr" tabIndex={0} aria-label={t("MCP 错误详情")}>{lines.slice(-30).join("\n")}</pre></> : <p className="index-stderr-empty">{t("此任务没有标准错误输出，可在日志页查看索引日志。")}</p>}
    </div>
  </div>;
}
