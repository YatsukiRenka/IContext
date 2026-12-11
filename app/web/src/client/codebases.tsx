import { useState } from "react";
import { Button, MessageBar, MessageBarBody, Tooltip } from "@fluentui/react-components";
import { AddRegular } from "@fluentui/react-icons";
import { actionError } from "../shared/bridge";
import { useI18n } from "../shared/i18n";
import { CodebasesPage } from "../shared/codebases-page";
import { codebasePathKey, indexUnavailableReason } from "../shared/indexing";
import type { ClientBridge, ClientStatus, Dashboard, IndexStatus, LocalCodebase, Notify } from "../shared/types";
import { CancelIndexDialog, IndexDialog } from "./index-dialogs";
import type { IndexSelection } from "./index-dialogs";
import { FolderPicker } from "./folder-picker";
import { IndexProgress } from "./index-progress";
import { AutoRepairNotice } from "./auto-repair-notice";

interface Props {
  bridge: ClientBridge;
  status: ClientStatus;
  index: IndexStatus | null;
  localCodebases: LocalCodebase[];
  dashboard: Dashboard | null;
  error: string;
  indexError: string;
  localError: string;
  refreshing: boolean;
  refresh(): Promise<void>;
  refreshIndex(): Promise<void>;
  notify: Notify;
}

export function ClientCodebasesPage({ bridge, status, index, localCodebases, dashboard, error, indexError, localError, refreshing, refresh, refreshIndex, notify }: Props) {
  const { t, locale } = useI18n();
  void locale;
  const [selection, setSelection] = useState<IndexSelection | null>(null);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [cancelMode, setCancelMode] = useState<"current" | "all" | "auto" | null>(null);
  const [busy, setBusy] = useState("");
  const [dialogError, setDialogError] = useState("");
  const disabledReason = t(indexUnavailableReason(status)) || (indexError ? t("无法读取索引任务状态，请刷新后重试。") : "");

  function choose(path: string) {
    setDialogError("");
    setSelection({ path, force: true, alreadyIndexed: localCodebases.some(row => codebasePathKey(row.path) === codebasePathKey(path) && row.status === "indexed") });
  }

  async function start(paths: string[], force: boolean) {
    if (busy) return;
    setBusy("start");
    setDialogError("");
    try {
      const result = await bridge.StartIndex(paths, force);
      if (!result.ok) { setDialogError(t(actionError(result))); return; }
      setSelection(null);
      setPickerOpen(false);
      notify(t("已加入索引队列，将按顺序处理所选文件夹。"), "success");
      await refreshIndex();
    } catch { setDialogError(t("无法启动索引，请确认应用仍在运行后重试。")); }
    finally { setBusy(""); }
  }

  async function cancel() {
    if (busy || !cancelMode) return;
    setBusy("cancel");
    try {
      const result = await (cancelMode === "auto" ? bridge.CancelAutoRepair() : cancelMode === "all" ? bridge.CancelAllIndex() : bridge.CancelIndex());
      if (!result.ok) { notify(t(actionError(result)), "error"); return; }
      setCancelMode(null);
      await refreshIndex();
    } catch { notify(t("无法取消索引，请重试。"), "error"); }
    finally { setBusy(""); }
  }

  async function removeQueued(path: string) {
    if (busy) return;
    setBusy("remove");
    try {
      const result = await bridge.RemoveQueued(path);
      if (!result.ok) notify(t(actionError(result)), "error");
      await refreshIndex();
    } catch { notify(t("无法移除此等待项，请刷新后重试。"), "error"); }
    finally { setBusy(""); }
  }

  async function pauseAutoRepair(paused: boolean) {
    if (busy) return;
    setBusy("repair-pause");
    try {
      const result = await bridge.SetAutoRepairPaused(paused);
      if (!result.ok) { notify(t(actionError(result)), "error"); return; }
      await refreshIndex();
    } catch { notify(t("无法更改自动修复状态，请重试。"), "error"); }
    finally { setBusy(""); }
  }

  const queuedPaths = [index?.path ?? "", ...(index?.queue ?? [])].map(codebasePathKey);
  return <>
    <CodebasesPage dashboard={dashboard} preview={bridge.dashboardPreview} error={t(error)} refresh={() => void refresh()} refreshing={refreshing}
      localCodebases={localCodebases} onReindex={choose} reindexDisabled={disabledReason || (busy ? t("正在处理当前操作，请稍候。") : "")}
      reindexPathDisabled={path => index && (index.state === "indexing" || index.state === "starting") && queuedPaths.includes(codebasePathKey(path)) ? t("此文件夹已在索引队列中。") : ""}
      actions={<Tooltip relationship="description" content={disabledReason || t("选择多个本机项目文件夹，加入索引队列")}>
      <span className="index-add-target" tabIndex={disabledReason ? 0 : undefined}><Button appearance="primary" icon={<AddRegular />} disabled={Boolean(disabledReason || busy)} onClick={() => { setDialogError(""); setPickerOpen(true); }}>{t("添加代码库")}</Button></span>
      </Tooltip>}
      beforeTable={<>
        {(indexError || localError) && <MessageBar intent="error"><MessageBarBody>{indexError ? t("无法读取索引任务状态，请刷新后重试。") : t("无法读取本机代码库记录，请刷新后重试。")}</MessageBarBody></MessageBar>}
        <AutoRepairNotice status={index} busy={Boolean(busy)} pause={paused => void pauseAutoRepair(paused)} cancel={() => setCancelMode("auto")} />
        <IndexProgress status={index} cancel={setCancelMode} removeQueued={path => void removeQueued(path)} busy={Boolean(busy)} />
      </>} />
    {pickerOpen && <FolderPicker bridge={bridge} close={() => setPickerOpen(false)} start={(paths, force) => void start(paths, force)} busy={busy === "start"} error={dialogError} disabledReason={disabledReason} />}
    <IndexDialog selection={selection} change={setSelection} close={() => setSelection(null)} start={() => selection && void start([selection.path], selection.force)} busy={busy === "start"} error={dialogError} disabledReason={disabledReason} />
    <CancelIndexDialog mode={cancelMode} pending={cancelMode === "auto" ? index?.auto_repair_remaining ?? 0 : index?.queue.length ?? 0} close={() => setCancelMode(null)} cancel={() => void cancel()} busy={busy === "cancel"} />
  </>;
}
