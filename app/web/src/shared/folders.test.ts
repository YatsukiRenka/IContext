import { describe, expect, it } from "vitest";
import { cleanWindowsPath, folderPathKey, folderStatePresentation, isFolderAncestor, parentFolder, requiresForcedRebuild, selectionSummary, splitWindowsBreadcrumbs, toggleFolderSelection } from "./folders";
import type { FolderEntry, FolderState } from "./types";

const folder = (path: string, state: FolderState = "none", server_only = false): FolderEntry => ({ name: path.split("\\").at(-1)!, path, state, server_only, chunks: 42, hidden: false, readable: true, has_children: false, selectable: true, disabled_reason: "" });

describe("Windows breadcrumbs", () => {
  it("keeps drive roots absolute", () => {
    expect(splitWindowsBreadcrumbs("c:/")).toEqual([{ label: "C:", path: "C:\\" }]);
    expect(parentFolder("C:\\")).toBe("");
  });
  it("builds clickable nested segments and cleans separators and dot segments", () => {
    expect(splitWindowsBreadcrumbs("d:/Work//temporary/../Project/./src/")).toEqual([
      { label: "D:", path: "D:\\" }, { label: "Work", path: "D:\\Work" }, { label: "Project", path: "D:\\Work\\Project" }, { label: "src", path: "D:\\Work\\Project\\src" },
    ]);
    expect(parentFolder("D:\\Work\\Project")).toBe("D:\\Work");
    expect(folderPathKey("d:/WORK/Project/.")).toBe(folderPathKey("D:\\Work\\Project\\"));
    expect(cleanWindowsPath("D:\\..\\Work")).toBe("D:\\Work");
  });
  it("treats UNC shares as indivisible roots", () => {
    expect(splitWindowsBreadcrumbs("\\\\server\\share\\team\\project")).toEqual([
      { label: "\\\\server\\share", path: "\\\\server\\share\\" }, { label: "team", path: "\\\\server\\share\\team" }, { label: "project", path: "\\\\server\\share\\team\\project" },
    ]);
    expect(parentFolder("\\\\server\\share\\")).toBe("");
    expect(splitWindowsBreadcrumbs("relative\\project")).toEqual([]);
  });
});

describe("selection conflicts", () => {
  it("replaces every selected descendant with its selected parent", () => {
    const selected = [folder("D:\\Work\\Project\\api"), folder("d:/work/project/ui/"), folder("E:\\Other")];
    const result = toggleFolderSelection(selected, folder("D:\\Work\\Project"));
    expect(result.replaced).toHaveLength(2);
    expect(result.selected.map(item => item.path)).toEqual(["E:\\Other", "D:\\Work\\Project"]);
    expect(selected).toHaveLength(3);
  });
  it("replaces a selected ancestor with its newly selected child", () => {
    const result = toggleFolderSelection([folder("D:\\Work")], folder("d:\\work\\project"));
    expect(result.replaced).toHaveLength(1);
    expect(result.selected[0].path).toBe("d:\\work\\project");
  });
  it("toggles the same cleaned path and respects component boundaries", () => {
    expect(toggleFolderSelection([folder("D:\\Work\\project")], folder("d:/work/project/.")).selected).toEqual([]);
    expect(toggleFolderSelection([folder("D:\\Work")], folder("D:\\Workspace")).replaced).toEqual([]);
    expect(isFolderAncestor("C:\\", "c:\\Projects")).toBe(true);
    expect(isFolderAncestor("\\\\server\\share", "\\\\server\\share2\\project")).toBe(false);
  });
});

describe("selection summary", () => {
  it("counts new, already indexed and server-only folders once", () => {
    const rows = [folder("D:\\new"), folder("D:\\local", "indexed"), folder("D:\\remote", "indexed", true), folder("D:\\group", "contains_indexed"), folder("d:/local/", "indexed")];
    expect(selectionSummary(rows)).toEqual({ total: 4, indexed: 2, incomplete: 0, recovered: 0, required: 0, new: 2, serverOnly: 1 });
    expect(selectionSummary([])).toEqual({ total: 0, indexed: 0, incomplete: 0, recovered: 0, required: 0, new: 0, serverOnly: 0 });
  });
});

describe("folder state presentation", () => {
  it.each([
    ["indexed", false, "sync-check", "success", false], ["indexed", true, "sync-check", "muted", false],
    ["indexing", false, "sync", "brand", true], ["queued", false, "clock", "muted", false],
    ["failed", false, "warning", "warning", false], ["contains_indexed", false, "dot", "muted", false], ["none", false, "none", "neutral", false],
  ] as const)("maps %s server-only=%s", (state, remote, icon, tone, spin) => {
    expect(folderStatePresentation(state, remote, 3842)).toMatchObject({ icon, tone, spin });
  });
  it("explains index origin and chunk count", () => {
    expect(folderStatePresentation("indexed", false, 3842).tooltip).toBe("已索引 · 3,842 个代码块");
    expect(folderStatePresentation("indexed", true, 3842).tooltip).toContain("服务端已有索引（来自其他设备）");
    expect(folderStatePresentation("contains_indexed").tooltip).toBe("包含已索引的子文件夹");
  });
  it("localizes index presentation", () => {
    expect(folderStatePresentation("indexed", false, 3842, false, false, "en")).toMatchObject({ label: "Indexed", tooltip: "Indexed · 3,842 code chunks" });
  });
  it("warns about incomplete indexes and identifies recovered entries", () => {
    expect(folderStatePresentation("incomplete")).toMatchObject({ label: "未完成", tone: "warning", tooltip: expect.stringContaining("强制重建") });
    expect(folderStatePresentation("indexed", false, 128, true)).toMatchObject({ label: "来源未知", tone: "muted", tooltip: expect.stringContaining("自动强制重建") });
    expect(folderStatePresentation("indexed", false, 128, false, true).tooltip).toContain("本机构建完成");
    const partial = folder("D:\\partial", "incomplete");
    const recovered = { ...folder("D:\\recovered", "indexed"), recovered: true };
    expect(selectionSummary([partial, recovered])).toEqual({ total: 2, indexed: 0, incomplete: 1, recovered: 1, required: 2, new: 0, serverOnly: 0 });
    expect(requiresForcedRebuild(partial)).toBe(true);
    expect(requiresForcedRebuild(recovered)).toBe(true);
    expect(requiresForcedRebuild(folder("D:\\normal", "indexed"))).toBe(false);
  });
});
