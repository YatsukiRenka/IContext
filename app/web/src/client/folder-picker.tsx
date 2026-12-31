import { Fragment, useCallback, useEffect, useRef, useState } from "react";
import { Breadcrumb, BreadcrumbButton, BreadcrumbDivider, BreadcrumbItem, Button, Dialog, DialogBody, DialogContent, DialogSurface, DialogTitle, Input, Switch, Tag, TagGroup, Tooltip } from "@fluentui/react-components";
import { ArrowLeftRegular, ArrowUpRegular, DismissRegular, FolderAddRegular, FolderRegular, InfoRegular, SearchRegular } from "@fluentui/react-icons";
import { folderPathKey, parentFolder, selectionSummary, splitWindowsBreadcrumbs, toggleFolderSelection } from "../shared/folders";
import { useDocumentVisible, useVisibilityTimeout } from "../shared/hooks";
import { useI18n } from "../shared/i18n";
import { MiddlePath } from "../shared/middle-path";
import type { ClientBridge, FolderEntry, FolderListing, FolderLocations } from "../shared/types";
import { ComputerDrives, FolderList } from "./folder-list";
import { FolderLocationsPane } from "./folder-locations";
import "./folder-picker.css";

interface Props {
  bridge: ClientBridge; close(): void; start(paths: string[], force: boolean): void; busy: boolean; error: string; disabledReason: string;
}

function folderError(error: unknown) {
  return error instanceof Error && /[\u3400-\u9fff]/.test(error.message) ? error.message : "无法读取文件夹，请确认磁盘可用后重试。";
}

export function FolderPicker({ bridge, close, start, busy, error, disabledReason }: Props) {
  const { t, locale } = useI18n();
  void locale;
  const [locations, setLocations] = useState<FolderLocations | null>(null);
  const [listing, setListing] = useState<FolderListing | null>(null);
  const [path, setPath] = useState("");
  const [draft, setDraft] = useState("");
  const [history, setHistory] = useState<string[]>([]);
  const [filter, setFilter] = useState("");
  const [showHidden, setShowHidden] = useState(false);
  const [selected, setSelected] = useState<FolderEntry[]>([]);
  const [force, setForce] = useState(false);
  const [loading, setLoading] = useState(true);
  const [navigationError, setNavigationError] = useState("");
  const [notice, setNotice] = useState<{ text: string; id: number } | null>(null);
  const visible = useDocumentVisible();
  const visibleRef = useRef(visible);
  visibleRef.current = visible;
  const wasHidden = useRef(false);
  const resumePending = useRef(false);
  const current = useRef("");
  const hidden = useRef(false);
  const generation = useRef(0);
  const pending = useRef(false);
  const alive = useRef(true);

  const navigate = useCallback(async (target: string, remember = true, quiet = false) => {
    const request = ++generation.current;
    const previous = current.current;
    pending.current = true;
    if (!quiet) { setLoading(true); setNavigationError(""); }
    try {
      const next = target ? await bridge.ListFolder(target, hidden.current) : { path: "", entries: [], truncated: false };
      if (!alive.current || request !== generation.current) return false;
      current.current = next.path;
      setPath(next.path);
      setListing(next);
      setNavigationError("");
      if (!quiet) { setDraft(next.path); setFilter(""); }
      if (remember && folderPathKey(previous) !== folderPathKey(next.path)) setHistory(items => [...items, previous]);
      setSelected(items => items.map(item => next.entries.find(entry => folderPathKey(entry.path) === folderPathKey(item.path)) ?? item));
      return true;
    } catch (error) {
      if (alive.current && request === generation.current) {
        setNavigationError(t(folderError(error)));
        if (!quiet) {
          current.current = target;
          setPath(target);
          setDraft(target);
          setListing(null);
          setFilter("");
          if (remember && folderPathKey(previous) !== folderPathKey(target)) setHistory(items => [...items, previous]);
        }
      }
      return false;
    } finally {
      if (alive.current && request === generation.current) {
        setLoading(false);
        pending.current = false;
        if (resumePending.current) {
          resumePending.current = false;
          if (visibleRef.current && current.current) {
            void navigate(current.current, false, true);
          }
        }
      }
    }
  }, [bridge, t]);

  useEffect(() => {
    alive.current = true;
    void bridge.Locations().then(async places => {
      if (!alive.current) return;
      setLocations(places);
      await navigate(places.last_path || "", false);
    }).catch(error => { if (alive.current) { setNavigationError(t(folderError(error))); setLoading(false); } });
    return () => { alive.current = false; generation.current++; };
  }, [bridge, navigate, t]);

  useEffect(() => {
    if (!visible) {
      wasHidden.current = true;
      resumePending.current = false;
      return;
    }
    if (wasHidden.current) {
      wasHidden.current = false;
      if (current.current) {
        if (pending.current) resumePending.current = true;
        else void navigate(current.current, false, true);
      }
    }
    const timer = window.setInterval(() => { if (!pending.current && current.current) void navigate(current.current, false, true); }, 2000);
    return () => clearInterval(timer);
  }, [visible, navigate]);

  useVisibilityTimeout(Boolean(notice), notice?.id, 6000, () => setNotice(null));

  function toggle(folder: FolderEntry) {
    if (!folder.selectable || busy) return;
    const result = toggleFolderSelection(selected, folder);
    setSelected(result.selected);
    setNotice(result.replaced.length ? { text: t("已替换 {count} 个父级或子级文件夹，避免重复索引。", { count: result.replaced.length }), id: Date.now() } : null);
  }
  async function back() {
    const previous = history.at(-1);
    if (previous !== undefined && await navigate(previous, false)) setHistory(items => items.slice(0, -1));
  }
  const summary = selectionSummary(selected);
  const segments = splitWindowsBreadcrumbs(path);
  const invalidSelection = selected.some(folder => !folder.selectable);
  const startReason = disabledReason || (invalidSelection ? t("部分所选文件夹已在队列中，请移除后重试。") : "");

  return <Dialog open onOpenChange={(_, data) => { if (!busy && !data.open) close(); }}>
    <DialogSurface className="folder-picker-dialog" onKeyDown={event => {
      if (event.key === "Backspace" && path && !(event.target as HTMLElement).closest("input, textarea, [contenteditable=true]")) { event.preventDefault(); void navigate(parentFolder(path)); }
    }}><DialogBody className="picker-dialog-body">
    <DialogTitle className="picker-title" action={<Button appearance="subtle" icon={<DismissRegular />} aria-label={t("关闭文件夹选择")} disabled={busy} onClick={close} />}><span><FolderAddRegular />{t("添加代码库")}</span></DialogTitle>
      <DialogContent className="picker-dialog-content">
        <div className="picker-workspace"><FolderLocationsPane locations={locations} path={path} navigate={target => void navigate(target)} />
          <section className="picker-browser" aria-label={t("浏览文件夹")}>
            <div className="picker-toolbar"><div className="picker-breadcrumb-row">
              <Tooltip relationship="label" content={t("返回")}><Button size="small" appearance="subtle" icon={<ArrowLeftRegular />} aria-label={t("返回上个文件夹")} disabled={!history.length || loading} onClick={() => void back()} /></Tooltip>
              <Tooltip relationship="label" content={t("上一级（Backspace）")}><Button size="small" appearance="subtle" icon={<ArrowUpRegular />} aria-label={t("上一级")} disabled={!path || loading} onClick={() => void navigate(parentFolder(path))} /></Tooltip>
              <Breadcrumb size="small" focusMode="arrow" aria-label={t("当前文件夹路径")} className="picker-breadcrumbs"><BreadcrumbItem><BreadcrumbButton current={!path} onClick={() => void navigate("")}>{t("此电脑")}</BreadcrumbButton></BreadcrumbItem>
                {segments.map((segment, index) => <Fragment key={segment.path}><BreadcrumbDivider /><BreadcrumbItem><BreadcrumbButton current={index === segments.length - 1} title={segment.path} onClick={() => void navigate(segment.path)}>{segment.label}</BreadcrumbButton></BreadcrumbItem></Fragment>)}
              </Breadcrumb>
            </div>
              <Input size="small" className="picker-path-input" contentBefore={<FolderRegular />} aria-label={t("文件夹路径")} aria-invalid={Boolean(navigationError)} aria-describedby={navigationError ? "picker-navigation-error" : undefined} placeholder={t("输入绝对路径，按 Enter 打开")} value={draft} onChange={(_, data) => setDraft(data.value)} onKeyDown={event => { if (event.key === "Enter") { event.preventDefault(); void navigate(draft.trim()); } }} />
              <div className="picker-filter-row"><Input size="small" type="search" contentBefore={<SearchRegular />} aria-label={t("筛选当前文件夹")} placeholder={t("筛选当前文件夹")} value={filter} onChange={(_, data) => setFilter(data.value)} disabled={!path} /><Switch label={t("显示隐藏文件夹")} checked={showHidden} onChange={(_, data) => { setShowHidden(data.checked); hidden.current = data.checked; if (path) void navigate(path, false); }} /></div>
              {navigationError && <p id="picker-navigation-error" className="picker-inline-error" role="alert">{navigationError}</p>}
            </div>
            {!path && !loading ? <ComputerDrives drives={locations?.drives ?? []} open={target => void navigate(target)} /> : <FolderList entries={listing?.entries ?? []} selected={selected} loading={loading} error={navigationError} filter={filter} busy={busy} toggle={toggle} open={target => void navigate(target)} />}
            <div className="picker-list-footer">{notice ? <span role="status">{notice.text}</span> : listing?.truncated ? <span className="picker-truncated"><InfoRegular />{t("仅显示前 2000 个文件夹，请输入完整路径打开其他文件夹。")}</span> : <><span>{path ? t((listing?.entries.length ?? 0) + t(" 个文件夹")) : t("选择驱动器或常用位置")}</span><span>{t("打开 · Space 选择")}</span></>}</div>
          </section>
        </div>
        <div className="picker-tray">
          <div className="picker-selection-row"><strong>{t("已选 ")}<span>{summary.total}</span></strong>
            {selected.length ? <TagGroup size="small" className="picker-selected-tags" aria-label={t("已选文件夹")} onDismiss={(_, data) => setSelected(items => items.filter(item => item.path !== data.value))}>
              {selected.map(folder => <Tag key={folder.path} value={folder.path} dismissible disabled={busy} icon={<FolderRegular />} dismissIcon={{ "aria-label": t(t("移除 ") + folder.name) }}><MiddlePath path={folder.path} /></Tag>)}
            </TagGroup> : <span className="picker-selection-hint">{t("勾选文件夹，可跨位置选择多个项目")}</span>}
            {selected.length > 0 && <Button size="small" appearance="subtle" disabled={busy} onClick={() => setSelected([])}>{t("清空")}</Button>}
          </div>
          {(error || startReason) && <p className="picker-inline-error picker-tray-notice" role="alert">{error || startReason}</p>}
          <div className="picker-action-row"><div className="picker-force" data-required-count={summary.required}><Switch checked={force && summary.indexed > 0} disabled={busy || !summary.indexed} label={t("强制重建（") + summary.indexed + t(" 个已索引") + (summary.required ? "，" + summary.required + t(" 个自动包含") : "") + "）"} onChange={(_, data) => setForce(data.checked)} /><span>{summary.new + t(" 个新项目 · ") + summary.indexed + t(" 个已有索引") + (summary.indexed > 0 && !force ? t("将跳过") : "") + (summary.required > 0 ? " · " + summary.required + t(" 个未完成或来源未知，将自动强制重建") : "")}</span></div>
            <Button disabled={busy} onClick={close}>{t("取消")}</Button><Button appearance="primary" disabled={busy || !summary.total || Boolean(startReason)} onClick={() => start(selected.map(folder => folder.path), force && summary.indexed > 0)}>{busy ? t("正在加入队列…") : t("开始索引（") + summary.total + "）"}</Button>
          </div>
        </div>
      </DialogContent>
    </DialogBody></DialogSurface>
  </Dialog>;
}
