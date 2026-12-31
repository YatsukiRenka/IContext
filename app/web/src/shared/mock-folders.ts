import { cleanWindowsPath, folderPathKey, isFolderAncestor, parentFolder } from "./folders";
import type { Codebase, FolderEntry, FolderListing, FolderLocations, IndexStatus, LocalCodebase } from "./types";

export const mockProfile = "C:\\Users\\Demo";
export const mockWork = "D:\\Work";
const tree: Record<string, string[]> = {
  "C:\\": ["Program Files", "Users", "Windows"],
  "C:\\Users": ["Demo", "Public"],
  [mockProfile]: ["Desktop", "Documents", "Downloads", "Restricted", ".private"],
  [mockProfile + "\\Documents"]: ["customer-platform"],
  [mockProfile + "\\Documents\\customer-platform"]: ["services"],
  [mockProfile + "\\Documents\\customer-platform\\services"]: ["search-project"],
  "D:\\": ["Archive", "Projects", "Work"],
  "D:\\Projects": ["IContext", "agent-toolkit", "desktop-client", "docs-site"],
  [mockWork]: [".private", "api-service", "cloud-console", "IContext", "legacy-tools", "mobile-app", "packages", "playground", "recovered-project"],
  [mockWork + "\\packages"]: ["design-tokens", "shared-utils"],
  [mockWork + "\\api-service"]: ["src", "tests"],
  [mockWork + "\\playground"]: ["examples", "experiments"],
  [mockWork + "\\playground\\examples"]: ["a-project-with-a-long-name-for-path-preview"],
  "E:\\": ["Backups", "Shared"],
  "D:\\Archive": Array.from({ length: 2012 }, (_, index) => "project-" + String(index + 1).padStart(4, "0")),
};
const directories = new Set(Object.entries(tree).flatMap(([parent, children]) => [parent, ...children.map(name => parent.replace(/\\$/, "") + "\\" + name)]).map(folderPathKey));
const lookup = (path: string) => Object.entries(tree).find(([parent]) => folderPathKey(parent) === folderPathKey(path))?.[1] ?? [];
export const mockFolderExists = (path: string) => directories.has(folderPathKey(path));

export function mockPathReason(path: string): string {
  if (!/^(?:[a-z]:[\\/]|[\\/]{2}[^\\/]+[\\/][^\\/]+)/i.test(path)) return "请选择文件夹的绝对路径。";
  const clean = cleanWindowsPath(path);
  if (!parentFolder(clean) || folderPathKey(clean) === folderPathKey(mockProfile)) return "不能索引磁盘根目录或用户主目录，请选择项目文件夹。";
  if (!mockFolderExists(clean)) return "文件夹不存在，请重新选择。";
  if (clean.endsWith("\\Restricted")) return "没有权限读取此文件夹。";
  return "";
}

export function createMockFolderBrowser(local: () => LocalCodebase[], index: () => IndexStatus, server: () => Codebase[]) {
  let lastPath = mockWork;
  const locations = (): FolderLocations => ({
    drives: [
      { name: "Windows", path: "C:\\", kind: "fixed", free: 188 * 2 ** 30, total: 512 * 2 ** 30 },
      { name: "Workspace", path: "D:\\", kind: "fixed", free: 672 * 2 ** 30, total: 1024 * 2 ** 30 },
      { name: "Projects", path: "E:\\", kind: "removable", free: 84 * 2 ** 30, total: 256 * 2 ** 30 },
    ],
    shortcuts: [
      { name: "用户主目录", path: mockProfile, kind: "profile", free: 0, total: 0 },
      { name: "桌面", path: mockProfile + "\\Desktop", kind: "desktop", free: 0, total: 0 },
      { name: "文档", path: mockProfile + "\\Documents", kind: "documents", free: 0, total: 0 },
      { name: "下载", path: mockProfile + "\\Downloads", kind: "downloads", free: 0, total: 0 },
    ],
    parents: [...new Set(local().filter(row => row.status === "indexed").map(row => parentFolder(row.path)))].filter(Boolean).slice(0, 3).map(path => ({ name: path.split("\\").at(-1)!, path, kind: "projects", free: 0, total: 0 })),
    profile_path: mockProfile, last_path: lastPath,
  });
  function records() {
    const states = new Map<string, Pick<FolderEntry, "state" | "server_only" | "chunks" | "recovered" | "completed_here">>();
    for (const row of server()) states.set(folderPathKey(row.path), { state: "indexed", server_only: true, chunks: row.chunks });
    for (const row of local()) {
      if (!row.exists) continue;
      states.set(folderPathKey(row.path), { state: row.incomplete ? "incomplete" : row.status === "indexfailed" ? "failed" : row.status, server_only: false, chunks: row.chunks, recovered: row.recovered, completed_here: row.completed_here });
    }
    const status = index();
    for (const result of status.recent) {
      const key = folderPathKey(result.path);
      const previous = states.get(key);
      if (previous?.state === "incomplete") continue;
      if (result.state === "canceled" && previous?.state !== "indexing") continue;
      states.set(key, { state: result.state === "failed" ? "failed" : result.state === "canceled" ? "none" : "indexed", server_only: result.state === "already_indexed" && Boolean(previous?.server_only), chunks: result.chunks, completed_here: result.state === "done" || previous?.completed_here, recovered: result.state === "done" ? false : previous?.recovered });
    }
    for (const path of status.queue) states.set(folderPathKey(path), { state: "queued", server_only: false, chunks: 0 });
    if (status.state === "starting" || status.state === "indexing") states.set(folderPathKey(status.path), { state: "indexing", server_only: false, chunks: status.chunks });
    return states;
  }
  return {
    Locations: async () => structuredClone(locations()),
    ListFolder: async (path: string, showHidden: boolean): Promise<FolderListing> => {
      if (!mockFolderExists(path)) throw new Error("文件夹不存在，请检查路径。");
      if (folderPathKey(path).endsWith("\\restricted")) throw new Error("没有权限访问此文件夹。");
      const clean = cleanWindowsPath(path);
      const states = records();
      const names = lookup(clean).filter(name => showHidden || !name.startsWith(".")).sort((a, b) => a.toLowerCase().localeCompare(b.toLowerCase(), "en"));
      const entries: FolderEntry[] = names.slice(0, 2000).map(name => {
        const full = clean.replace(/\\$/, "") + "\\" + name;
        const key = folderPathKey(full);
        const state = states.get(key) ?? { state: [...states].some(([child, state]) => isFolderAncestor(key, child) && state.state === "indexed") ? "contains_indexed" : "none", server_only: false, chunks: 0 };
        const readable = name !== "Restricted";
        const disabledReason = state.state === "queued" || state.state === "indexing" ? "此文件夹已在索引队列中。" : !readable ? "没有权限读取此文件夹。" : folderPathKey(full) === folderPathKey(mockProfile) ? "用户主目录不能索引，请选择其中的项目文件夹。" : "";
        return { name, path: full, hidden: name.startsWith("."), readable, has_children: lookup(full).length > 0, ...state, selectable: !disabledReason, disabled_reason: disabledReason };
      });
      lastPath = clean;
      return { path: clean, entries, truncated: names.length > 2000 };
    },
  };
}
