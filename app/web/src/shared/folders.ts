import type { FolderEntry, FolderState } from "./types";
import { translate } from "./i18n";
import type { Locale } from "./i18n";
import { formatNumber } from "./format";

export interface PathSegment { label: string; path: string }

export function cleanWindowsPath(value: string): string {
  const path = value.replace(/\//g, "\\");
  const unc = /^\\\\([^\\]+)\\([^\\]+)(?:\\|$)/.exec(path);
  const drive = /^([a-z]:)(?:\\|$)/i.exec(path);
  const root = unc ? "\\\\" + unc[1] + "\\" + unc[2] + "\\" : drive ? drive[1].toUpperCase() + "\\" : "";
  const parts: string[] = [];
  for (const part of path.slice(unc?.[0].length ?? drive?.[0].length ?? 0).split(/\\+/)) {
    if (!part || part === ".") continue;
    if (part === ".." && parts.length && parts.at(-1) !== "..") parts.pop();
    else if (part !== ".." || !root) parts.push(part);
  }
  return root + parts.join("\\");
}

export const folderPathKey = (path: string) => cleanWindowsPath(path).replace(/\\+$/, "").toLowerCase();
export const isFolderAncestor = (parent: string, child: string) => folderPathKey(child).startsWith(folderPathKey(parent) + "\\");

export function splitWindowsBreadcrumbs(value: string): PathSegment[] {
  const path = cleanWindowsPath(value);
  const unc = /^\\\\[^\\]+\\[^\\]+\\/.exec(path);
  const drive = /^[a-z]:\\/i.exec(path);
  const root = unc?.[0] ?? drive?.[0];
  if (!root) return [];
  const result: PathSegment[] = [{ label: root.replace(/\\$/, ""), path: root }];
  let current = root;
  for (const part of path.slice(root.length).split("\\").filter(Boolean)) {
    current += (current.endsWith("\\") ? "" : "\\") + part;
    result.push({ label: part, path: current });
  }
  return result;
}

export function parentFolder(path: string): string {
  const segments = splitWindowsBreadcrumbs(path);
  return segments.length > 1 ? segments.at(-2)!.path : "";
}

export function toggleFolderSelection(selected: FolderEntry[], folder: FolderEntry): { selected: FolderEntry[]; replaced: FolderEntry[] } {
  const key = folderPathKey(folder.path);
  if (selected.some(entry => folderPathKey(entry.path) === key)) return { selected: selected.filter(entry => folderPathKey(entry.path) !== key), replaced: [] };
  const replaced = selected.filter(entry => isFolderAncestor(entry.path, folder.path) || isFolderAncestor(folder.path, entry.path));
  return { selected: [...selected.filter(entry => !replaced.includes(entry)), folder], replaced };
}

export const requiresForcedRebuild = (folder: Pick<FolderEntry, "state" | "recovered">) => folder.state === "incomplete" || Boolean(folder.recovered);

export function selectionSummary(selected: Pick<FolderEntry, "path" | "state" | "server_only" | "recovered">[]) {
  const unique = [...new Map(selected.map(entry => [folderPathKey(entry.path), entry])).values()];
  const indexed = unique.filter(entry => entry.state === "indexed" && !entry.recovered).length;
  const incomplete = unique.filter(entry => entry.state === "incomplete").length;
  const recovered = unique.filter(entry => entry.state !== "incomplete" && entry.recovered).length;
  return { total: unique.length, indexed, incomplete, recovered, required: incomplete + recovered, new: unique.length - indexed - incomplete - recovered, serverOnly: unique.filter(entry => entry.state === "indexed" && entry.server_only).length };
}

export const incompleteIndexTooltip = "此索引未完成，需要强制重建；下次索引将自动启用强制重建。";
export const recoveredIndexTooltip = "此记录从共享数据库恢复，无法确认完整性；添加时会自动强制重建。自动修复开启时将在空闲期间重建。";

export function folderStatePresentation(state: FolderState, serverOnly = false, chunks = 0, recovered = false, completedHere = false, locale: Locale = "zh-CN") {
  const t = (key: string, vars?: Record<string, string | number>) => translate(locale, key, vars);
  const count = t("{count} 个代码块", { count: formatNumber(Math.max(chunks, 0), locale) });
  switch (state) {
    case "indexed": {
      const description = recovered ? t(recoveredIndexTooltip) : serverOnly ? t("服务端已有索引（来自其他设备）") : completedHere ? t("本机构建完成") : t("已索引");
      return { icon: "sync-check", tone: serverOnly || recovered ? "muted" : "success", label: recovered ? t("来源未知") : serverOnly ? t("服务端已有") : t("已索引"), tooltip: t("{description} · {count}", { description, count }), spin: false } as const;
    }
    case "incomplete": return { icon: "warning", tone: "warning", label: t("未完成"), tooltip: t(incompleteIndexTooltip), spin: false } as const;
    case "indexing": return { icon: "sync", tone: "brand", label: t("索引中"), tooltip: t("正在构建索引"), spin: true } as const;
    case "queued": return { icon: "clock", tone: "muted", label: t("等待中"), tooltip: t("已加入索引队列"), spin: false } as const;
    case "failed": return { icon: "warning", tone: "warning", label: t("索引失败"), tooltip: t("上次索引失败，可以重新索引"), spin: false } as const;
    case "contains_indexed": return { icon: "dot", tone: "muted", label: t("包含索引"), tooltip: t("包含已索引的子文件夹"), spin: false } as const;
    default: return { icon: "none", tone: "neutral", label: t("未索引"), tooltip: t("尚未建立索引"), spin: false } as const;
  }
}
