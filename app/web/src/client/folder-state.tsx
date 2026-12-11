import { Tooltip } from "@fluentui/react-components";
import { ArrowSyncCheckmarkRegular, ArrowSyncRegular, CircleSmallFilled, ClockRegular, WarningRegular } from "@fluentui/react-icons";
import { folderStatePresentation } from "../shared/folders";
import { useI18n } from "../shared/i18n";
import type { FolderEntry } from "../shared/types";

const icons = { "sync-check": ArrowSyncCheckmarkRegular, sync: ArrowSyncRegular, clock: ClockRegular, warning: WarningRegular, dot: CircleSmallFilled };

export function FolderStateMark({ folder }: { folder: Pick<FolderEntry, "state" | "server_only" | "chunks" | "recovered" | "completed_here"> }) {
  const { t, locale } = useI18n();
  void locale;
  const state = folderStatePresentation(folder.state, folder.server_only, folder.chunks, folder.recovered, folder.completed_here);
  const Icon = state.icon === "none" ? null : icons[state.icon];
  return <Tooltip relationship="description" content={t(state.tooltip)}><span className="folder-state" data-tone={state.tone} data-state={folder.state} tabIndex={0}>
    {Icon && <Icon className={state.spin ? "folder-sync-spin" : undefined} />}<span>{t(state.label)}</span>
  </span></Tooltip>;
}
