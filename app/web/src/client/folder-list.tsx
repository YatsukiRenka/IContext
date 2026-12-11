import { useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { Checkbox, Skeleton, SkeletonItem, Table, TableBody, TableCell, TableHeader, TableHeaderCell, TableRow, Tooltip } from "@fluentui/react-components";
import { ChevronRightRegular, FolderOpenRegular, FolderRegular } from "@fluentui/react-icons";
import { EmptyState } from "../shared/components";
import { useI18n } from "../shared/i18n";
import { folderPathKey } from "../shared/folders";
import type { FolderEntry, FolderLocation } from "../shared/types";
import { DriveUsage, driveLabel, LocationIcon } from "./folder-locations";
import { FolderStateMark } from "./folder-state";

interface Props {
  entries: FolderEntry[]; selected: FolderEntry[]; loading: boolean; error: string; filter: string; busy: boolean;
  toggle(folder: FolderEntry): void; open(path: string): void;
}

export function FolderList({ entries, selected, loading, error, filter, busy, toggle, open }: Props) {
  const { t, locale } = useI18n();
  void locale;
  const list = useRef<HTMLTableElement>(null);
  const [focus, setFocus] = useState("");
  const visible = entries.filter(folder => folder.name.toLocaleLowerCase().includes(filter.trim().toLocaleLowerCase()));
  const selectedKeys = new Set(selected.map(folder => folderPathKey(folder.path)));
  const focusKey = visible.some(folder => folder.path === focus) ? focus : visible[0]?.path;
  function keydown(event: KeyboardEvent<HTMLTableRowElement>, folder: FolderEntry, index: number) {
    if (event.key === "Enter") { event.preventDefault(); open(folder.path); }
    if (event.key === " " && event.target === event.currentTarget && folder.selectable && !busy) { event.preventDefault(); toggle(folder); }
    if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const next = event.key === "Home" ? 0 : event.key === "End" ? visible.length - 1 : Math.min(Math.max(index + (event.key === "ArrowUp" ? -1 : 1), 0), visible.length - 1);
    list.current?.querySelectorAll<HTMLTableRowElement>("[data-folder-row]")[next]?.focus();
  }
  if (loading) return <Skeleton className="picker-skeleton" aria-label={t("正在读取文件夹")}>{Array.from({ length: 7 }, (_, i) => <div key={i}><SkeletonItem shape="square" style={{ width: 16, height: 16 }} /><SkeletonItem style={{ width: 24, height: 24 }} /><SkeletonItem style={{ width: (i % 3 + 2) * 48, height: 12 }} /><SkeletonItem style={{ width: 64, height: 12, marginLeft: "auto" }} /></div>)}</Skeleton>;
  if (!visible.length) return <div className="picker-empty"><EmptyState text={t(error ? t("无法读取此文件夹，请检查路径或选择其他位置。") : filter ? t("没有匹配的文件夹，试试其他关键词。") : t("此文件夹没有可显示的子文件夹。"))} /></div>;
  return <div className="picker-list-scroll"><Table ref={list} role="grid" aria-label={t("文件夹列表")} aria-multiselectable="true" size="small" className="picker-folder-table">
    <TableHeader><TableRow><TableHeaderCell className="picker-check-column"><span className="sr-only">{t("选择")}</span></TableHeaderCell><TableHeaderCell>{t("名称")}</TableHeaderCell><TableHeaderCell className="picker-state-column">{t("索引状态")}</TableHeaderCell><TableHeaderCell className="picker-open-column"><span className="sr-only">{t("打开")}</span></TableHeaderCell></TableRow></TableHeader>
    <TableBody>{visible.map((folder, index) => <TableRow key={folder.path} data-folder-row data-path={folder.path} data-hidden={folder.hidden} aria-selected={selectedKeys.has(folderPathKey(folder.path))} tabIndex={folder.path === focusKey ? 0 : -1}
      onFocus={() => setFocus(folder.path)} onClick={event => { if (!(event.target as HTMLElement).closest(".fui-Checkbox, .folder-state")) event.currentTarget.focus(); }}
      onDoubleClick={event => { if (!(event.target as HTMLElement).closest(".fui-Checkbox")) open(folder.path); }} onKeyDown={event => keydown(event, folder, index)}>
      <TableCell role="gridcell"><Tooltip relationship="description" content={folder.disabled_reason ? t(folder.disabled_reason) : t("选择 ") + folder.name}><span className="picker-check-target" tabIndex={!folder.selectable ? 0 : undefined}>
        <Checkbox aria-label={t("选择 ") + folder.name} checked={selectedKeys.has(folderPathKey(folder.path))} disabled={busy || !folder.selectable} onChange={() => toggle(folder)} />
      </span></Tooltip></TableCell>
      <TableCell role="gridcell"><span className="picker-folder-name" title={folder.path}>{folder.has_children ? <FolderRegular /> : <FolderOpenRegular />}<span>{folder.name}</span>{folder.hidden && <small>{t("隐藏")}</small>}</span></TableCell>
      <TableCell role="gridcell"><FolderStateMark folder={folder} /></TableCell>
      <TableCell role="gridcell"><ChevronRightRegular className="picker-open-chevron" /></TableCell>
    </TableRow>)}</TableBody>
  </Table></div>;
}

export function ComputerDrives({ drives, open }: { drives: FolderLocation[]; open(path: string): void }) {
  const { t, locale } = useI18n();
  void locale;
  return <div className="picker-computer"><h3>{t("设备和驱动器")} <span>{drives.length}</span></h3>
    {drives.length ? <div className="picker-drive-cards">{drives.map(drive => <div key={drive.path} className="picker-drive-card" data-drive-row tabIndex={0} role="button" aria-label={t("打开 ") + driveLabel(drive, t)} onDoubleClick={() => open(drive.path)} onKeyDown={event => { if (event.key === "Enter") { event.preventDefault(); open(drive.path); } }}>
      <Tooltip relationship="description" content={t("磁盘根目录不能索引，请进入后选择项目文件夹。")}><span tabIndex={0}><Checkbox disabled aria-label={t("不能选择磁盘根目录 ") + drive.path} /></span></Tooltip>
      <span className="picker-drive-symbol"><LocationIcon kind={drive.kind} /></span><div><strong>{driveLabel(drive, t)}</strong><DriveUsage drive={drive} /><small>{drive.kind === "removable" ? t("可移动磁盘") : drive.kind === "network" ? t("网络驱动器") : t("固定磁盘")}</small></div><ChevronRightRegular />
    </div>)}</div> : <EmptyState text={t("没有可用的驱动器。请在上方输入文件夹路径。")} />}
    <p className="picker-computer-hint">{t("双击驱动器，或选中后按 Enter，进入并选择项目文件夹。")}</p>
  </div>;
}
