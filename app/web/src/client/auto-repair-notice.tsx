import { Button, MessageBar, MessageBarActions, MessageBarBody } from "@fluentui/react-components";
import { useI18n } from "../shared/i18n";
import type { IndexStatus } from "../shared/types";

export function AutoRepairNotice({ status, busy, pause, cancel }: {
  status: IndexStatus | null; busy: boolean; pause(paused: boolean): void; cancel(): void;
}) {
  const { t, locale } = useI18n();
  void locale;
  const count = status?.auto_repair_remaining ?? 0;
  const paused = Boolean(status?.auto_repair_paused);
  const enabled = status?.auto_repair_enabled !== false;
  if (!status || !count && (!paused || !enabled)) return null;
  return <MessageBar className="auto-repair-notice" intent="info" layout="auto">
    <MessageBarBody>
      {t(paused ? t("自动修复已暂停") + (count ? " · " + count + t(" 个索引等待重建") : "") : t("正在自动重建 ") + count + t(" 个无法确认完整性的索引"))}
      <span className="auto-repair-hint">{t(!enabled ? t("设置已关闭，当前任务完成后停止。") : paused ? t("当前任务会完成，手动任务继续优先。") : t("手动添加的任务优先处理。"))}</span>
    </MessageBarBody>
    <MessageBarActions>
      <Button size="small" appearance="transparent" disabled={busy || !enabled} onClick={() => pause(!paused)}>{t(paused ? t("继续") : t("暂停"))}</Button>
      <Button size="small" appearance="transparent" disabled={busy || !count} onClick={cancel}>{t("全部取消")}</Button>
    </MessageBarActions>
  </MessageBar>;
}
