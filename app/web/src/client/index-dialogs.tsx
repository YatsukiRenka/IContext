import { Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle, MessageBar, MessageBarBody, Switch } from "@fluentui/react-components";
import { FolderRegular } from "@fluentui/react-icons";
import { baseName } from "../shared/format";
import { useI18n } from "../shared/i18n";

export interface IndexSelection { path: string; force: boolean; alreadyIndexed: boolean }

export function IndexDialog({ selection, change, close, start, busy, error, disabledReason }: {
  selection: IndexSelection | null; change(selection: IndexSelection): void; close(): void; start(): void; busy: boolean; error: string; disabledReason: string;
}) {
  const { t, locale } = useI18n();
  void locale;
  return <Dialog open={Boolean(selection)} onOpenChange={(_, data) => { if (!busy && !data.open) close(); }}>
    <DialogSurface className="client-dialog index-dialog"><DialogBody>
      <DialogTitle>{t(selection?.force ? t("重建代码库索引") : t("添加代码库"))}</DialogTitle>
      <DialogContent>
        <div className="index-dialog-path"><FolderRegular /><div><strong>{baseName(selection?.path ?? "")}</strong><code>{selection?.path}</code></div></div>
        <div className="index-rebuild-setting"><Switch label={t("强制重建")} checked={selection?.force ?? false} disabled={busy} onChange={(_, data) => selection && change({ ...selection, force: data.checked })} /><p>{t(selection?.alreadyIndexed ? t("此项目已建立索引，将重新构建现有索引。") : t("重新处理全部文件并替换已有索引。首次索引无需开启。"))}</p></div>
        {selection?.force && <MessageBar intent="warning"><MessageBarBody>{t("重建将替换此代码库的现有索引。")}</MessageBarBody></MessageBar>}
        {(error || disabledReason) && <MessageBar intent="error"><MessageBarBody>{error || disabledReason}</MessageBarBody></MessageBar>}
      </DialogContent>
      <DialogActions><Button disabled={busy} onClick={close}>{t("取消")}</Button><Button appearance="primary" disabled={busy || Boolean(disabledReason)} onClick={start}>{busy ? t("正在启动…") : selection?.force ? t("开始重建") : t("开始索引")}</Button></DialogActions>
    </DialogBody></DialogSurface>
  </Dialog>;
}

export function CancelIndexDialog({ mode, pending, close, cancel, busy }: { mode: "current" | "all" | "auto" | null; pending: number; close(): void; cancel(): void; busy: boolean }) {
  const { t, locale } = useI18n();
  void locale;
  return <Dialog open={Boolean(mode)} onOpenChange={(_, data) => { if (!busy && !data.open) close(); }}>
    <DialogSurface className="client-dialog"><DialogBody><DialogTitle>{mode === "auto" ? t("取消全部自动修复？") : mode === "all" ? t("取消全部索引？") : t("取消当前索引？")}</DialogTitle>
      <DialogContent>{mode === "auto" ? t("将取消 ") + pending + t(" 个自动修复任务，手动添加的任务会继续处理。自动修复将保持暂停，可随时继续。") : (mode === "all" ? t("将停止当前任务，并取消队列中的 ") + pending + t(" 个等待项。") : t("将停止当前任务，队列中的其他项目会继续处理。")) + t("已写入的部分索引可在稍后通过“重新索引”重建。")}</DialogContent>
      <DialogActions><Button disabled={busy} onClick={close}>{t("继续索引")}</Button><Button appearance="primary" disabled={busy} onClick={cancel}>{busy ? t("正在取消…") : mode === "current" ? t("取消当前") : t("全部取消")}</Button></DialogActions>
    </DialogBody></DialogSurface>
  </Dialog>;
}
