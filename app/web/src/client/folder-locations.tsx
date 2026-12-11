import { Button, ProgressBar, Skeleton, SkeletonItem, Tooltip } from "@fluentui/react-components";
import { ArrowDownloadRegular, DesktopRegular, DocumentRegular, FolderRegular, HardDriveRegular, PersonRegular, UsbStickRegular } from "@fluentui/react-icons";
import { formatBytes } from "../shared/format";
import { folderPathKey } from "../shared/folders";
import { useI18n } from "../shared/i18n";
import type { FolderLocation, FolderLocations } from "../shared/types";

export function LocationIcon({ kind }: { kind: FolderLocation["kind"] }) {
  const Icon = kind === "removable" ? UsbStickRegular : ["fixed", "network", "optical"].includes(kind) ? HardDriveRegular : kind === "profile" ? PersonRegular : kind === "desktop" ? DesktopRegular : kind === "documents" ? DocumentRegular : kind === "downloads" ? ArrowDownloadRegular : FolderRegular;
  return <Icon />;
}

export function driveLabel(drive: FolderLocation, t: (key: string) => string = value => value) {
  const label = drive.name || t(drive.kind === "removable" ? "可移动磁盘" : "本地磁盘");
  const path = drive.path.endsWith(String.fromCharCode(92)) ? drive.path.slice(0, -1) : drive.path;
  return label + " (" + path + ")";
}

export function DriveUsage({ drive }: { drive: FolderLocation }) {
  const { t, locale } = useI18n();
  void locale;
  return <div className="picker-drive-usage"><ProgressBar value={drive.total > 0 ? Math.max(0, Math.min(1, 1 - drive.free / drive.total)) : 0} aria-label={t("已用空间") + " " + driveLabel(drive, t)} />
    <span>{formatBytes(drive.free)} {t("可用")} / {formatBytes(drive.total)}</span>
  </div>;
}

export function FolderLocationsPane({ locations, path, navigate }: { locations: FolderLocations | null; path: string; navigate(path: string): void }) {
  const { t, locale } = useI18n();
  void locale;
  const selected = (location: FolderLocation) => folderPathKey(path) === folderPathKey(location.path);
  return <nav className="picker-locations" aria-label={t("文件夹位置")}>
    <Button appearance="subtle" className="picker-place" icon={<DesktopRegular />} data-active={!path} aria-current={!path ? "location" : undefined} onClick={() => navigate("")}>{t("此电脑")}</Button>
    {!locations ? <Skeleton aria-label={t("正在读取位置")}>{Array.from({ length: 6 }, (_, i) => <SkeletonItem key={i} style={{ height: 28, marginTop: 8 }} />)}</Skeleton> : <>
      <h3>{t("常用位置")}</h3>
      {locations.shortcuts.map(location => <Tooltip key={location.path} relationship="description" content={location.path}><Button appearance="subtle" icon={<LocationIcon kind={location.kind} />} className="picker-place" data-active={selected(location)} aria-current={selected(location) ? "location" : undefined} onClick={() => navigate(location.path)}>{t(location.name)}</Button></Tooltip>)}
      <h3>{t("驱动器")}</h3>
      {locations.drives.map(drive => <Tooltip key={drive.path} relationship="description" content={drive.path}><Button appearance="subtle" className="picker-place picker-drive-place" data-active={path.toLowerCase().startsWith(drive.path.toLowerCase())} onClick={() => navigate(drive.path)}>
        <span className="picker-drive-name"><LocationIcon kind={drive.kind} /><span>{driveLabel(drive, t)}</span></span><DriveUsage drive={drive} />
      </Button></Tooltip>)}
      {locations.parents.length > 0 && <><h3>{t("本机项目位置")}</h3>{locations.parents.map(location => <Tooltip key={location.path} relationship="description" content={location.path}><Button appearance="subtle" icon={<FolderRegular />} className="picker-place" data-active={selected(location)} onClick={() => navigate(location.path)}>{t(location.name)}</Button></Tooltip>)}</>}
    </>}
  </nav>;
}
