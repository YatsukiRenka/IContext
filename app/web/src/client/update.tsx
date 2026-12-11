import { Button, MessageBar, MessageBarBody, ProgressBar, Switch, Tooltip } from "@fluentui/react-components";
import { ArrowDownloadRegular, ArrowSyncRegular, DismissRegular, FolderOpenRegular } from "@fluentui/react-icons";
import type { ClientBridge, ClientStatus, ClientUpdateStatus } from "../shared/types";
import type { ClientActions } from "./types";
import { formatBuild } from "../shared/format";
import { useI18n } from "../shared/i18n";

export { formatBuild };

export function updateLabel(update: ClientUpdateStatus): string {
  switch (update.state) {
    case "latest": return "Latest";
    case "downloading": return "正在下载 " + update.percent + "%";
    case "ready": return "已就绪，索引空闲后安装";
    case "installing": return "正在安装，即将重启";
    case "unwritable": return "无法写入安装目录";
    case "failed": return "更新失败: " + update.error;
  }
}

export function UpdateControls({ bridge, status, actions, autoUpdate, setAutoUpdate }: {
  bridge: ClientBridge; status: ClientStatus; actions: ClientActions;
  autoUpdate: boolean; setAutoUpdate(value: boolean): void;
}) {
  const { t, locale } = useI18n();
  void locale;
  const update = status.update;
  const busy = Boolean(actions.busy);
  const working = update.state === "downloading" || update.state === "installing";
  const stamped = Boolean(status.build_id);
  return <div className="update-controls" aria-label={t("应用更新")}>
    <div className="setting-toggle"><div><strong>{t("自动更新")}</strong><p>{t("索引空闲后自动安装。关闭后仍会检查并下载，等待你点击立即更新。")}</p></div>
      <Switch checked={autoUpdate} disabled={busy || update.state === "installing"} aria-label={t("自动更新")} onChange={(_, data) => setAutoUpdate(data.checked)} /></div>
    <div className="update-status-row" data-state={update.state}>
      <span role="status" aria-live="polite">{t(stamped ? updateLabel(update) : t("开发构建不参与更新"))}</span>
      {update.build_id && update.state !== "latest" && <span className="update-build-id" title={update.build_id}>{t("构建") + " "}{formatBuild(update.build_id)}</span>}
    </div>
    {update.state === "downloading" && <ProgressBar value={update.percent / 100} max={1} aria-label={t("正在下载 ") + update.percent + "%"} />}
    {update.state === "ready" && !update.auto_enabled && !update.install_requested && <p className="settings-hint">{t("自动更新已关闭，等待手动安装；排队的手动索引任务优先完成。")}</p>}
    <div className="update-actions">
      <Button size="small" icon={<ArrowSyncRegular />} disabled={busy || working || !stamped || status.path === "offline"}
        onClick={() => void actions.run("check-update", () => bridge.CheckUpdate(), t("正在检查更新。"))}>{t("检查更新")}</Button>
      {update.state === "ready" && <Button size="small" appearance="primary" icon={<ArrowDownloadRegular />} disabled={busy || update.install_requested}
        onClick={() => void actions.run("install-update", () => bridge.RequestUpdateInstall(), t("将在索引空闲后安装更新并重启客户端。"))}>{update.install_requested ? t("等待索引空闲") : t("立即更新")}</Button>}
      {update.state === "unwritable" && <Button size="small" icon={<FolderOpenRegular />} disabled={busy}
        onClick={() => void actions.run("install-folder", () => bridge.OpenInstallFolder(), t("已打开客户端安装目录。"))}>{t("打开安装目录")}</Button>}
    </div>
  </div>;
}

export function UpdateFooterHint({ update, openSettings }: { update: ClientUpdateStatus; openSettings(): void }) {
  const { t, locale } = useI18n();
  void locale;
  if (update.state !== "ready" && update.state !== "installing") return null;
  const text = t(update.state === "installing" ? t("正在安装更新") : update.auto_enabled || update.install_requested ? t("更新就绪，等待索引空闲") : t("更新就绪，前往设置安装"));
  return <div className="nav-update-hint" data-state={update.state}>
    <Tooltip content={text} relationship="label" positioning="after">
      <Button appearance="subtle" size="small" aria-label={text} icon={update.state === "installing" ? <ArrowSyncRegular /> : <ArrowDownloadRegular />} onClick={openSettings}>
        <span className="nav-update-text">{text}</span>
      </Button>
    </Tooltip>
  </div>;
}

export function UpdatedBuildMessage({ build, dismiss, busy = false }: { build: string; dismiss(): void; busy?: boolean }) {
  const { t, locale } = useI18n();
  void locale;
  if (!build) return null;
  return <MessageBar intent="success" className="updated-build-message">
    <MessageBarBody><span>{t("已更新到构建")} {formatBuild(build)}</span>
      <Button appearance="transparent" size="small" icon={<DismissRegular />} aria-label={t("关闭更新提示")} disabled={busy} onClick={dismiss} />
    </MessageBarBody>
  </MessageBar>;
}
