import { folderPathKey } from "./folders";
import { isIndexRunning } from "./indexing";
import { mockFolderExists, mockPathReason, mockWork } from "./mock-folders";
import type { ActionResult, Codebase, IndexResult, IndexStatus, LocalCodebase } from "./types";

export function createMockIndexer(parameters: URLSearchParams, unavailable: () => string, server: () => Codebase[]) {
  const now = () => new Date().toISOString();
  const autoDemo = parameters.get("auto_repair") === "1";
  const reliability = parameters.get("reliability") === "1" || autoDemo;
  const pending: { path: string; force: boolean; auto_repair?: boolean }[] = [];
  let autoEnabled = true;
  let autoPaused = false;
  let recent: IndexResult[] = [];
  let status: IndexStatus = { state: "idle", path: "", percent: 0, files: 0, chunks: 0, message: "", started_at: null, finished_at: null, queue: [], recent: [] };
  let local: LocalCodebase[] = [
    { path: mockWork + "\\api-service", status: "indexed", files: 206, chunks: 3842, last_updated: now(), exists: true, completed_here: true, completed_at: now() },
    { path: mockWork + "\\packages\\design-tokens", status: "indexed", files: 12, chunks: 128, last_updated: now(), exists: true },
    { path: mockWork + "\\legacy-tools", status: "indexfailed", files: 64, chunks: 1200, last_updated: now(), exists: true },
  ];
  if (reliability) {
    local[2] = { ...local[2], status: "incomplete", incomplete: true, chunks: 64 };
    local.push({ path: mockWork + "\\recovered-project", status: "indexed", files: 128, chunks: 128, last_updated: now(), exists: true, recovered: true });
  }
  let simulating = false;
  let simulationStart = Date.now();
  let simulationBase = 0;
  const finish = (state: IndexResult["state"], message: string) => {
    status = { ...status, state, message, finished_at: now() };
    const { path, files, chunks, started_at, finished_at, details, auto_repair } = status;
    recent = [...recent, { path, state, files, chunks, message, started_at, finished_at, details, auto_repair }].slice(-32);
    simulating = false;
  };
  function promote() {
    while (!isIndexRunning(status.state) && pending.length) {
      if (pending[0].auto_repair && (autoPaused || !autoEnabled || unavailable())) return;
      const job = pending.shift()!;
      const existing = local.find(row => folderPathKey(row.path) === folderPathKey(job.path) && row.status === "indexed");
      const known = server().find(row => folderPathKey(row.path) === folderPathKey(job.path));
      status = { ...status, auto_repair: Boolean(job.auto_repair), state: "starting", path: job.path, percent: 0, files: 0, chunks: 0, message: "正在启动索引服务…", started_at: now(), finished_at: null };
      const required = local.some(row => folderPathKey(row.path) === folderPathKey(job.path) && (row.incomplete || row.status === "incomplete" || row.recovered));
      if (!job.force && !required && (existing || known)) {
        status = { ...status, percent: 100, files: existing?.files ?? 0, chunks: existing?.chunks ?? known?.chunks ?? 0 };
        finish("already_indexed", "此代码库已建立索引，已跳过并继续队列。");
        continue;
      }
      simulating = true;
      simulationBase = 0;
      simulationStart = Date.now();
    }
  }
  function advance() {
    if (!simulating || !isIndexRunning(status.state)) return;
    const percent = Math.min(simulationBase + (Date.now() - simulationStart) / 100, 100);
    status = { ...status, state: "indexing", percent, files: Math.floor(percent * 2.3), chunks: Math.floor(percent * 42) };
    const entry: LocalCodebase = { path: status.path, status: percent >= 100 ? "indexed" : "indexing", files: status.files, chunks: status.chunks, last_updated: now(), exists: true, completed_here: percent >= 100, completed_at: percent >= 100 ? now() : undefined };
    local = [...local.filter(row => folderPathKey(row.path) !== folderPathKey(entry.path)), entry];
    if (percent >= 100) { finish("done", "索引完成，可用于语义搜索。"); promote(); }
  }
  if (parameters.get("index") !== "idle") {
    status = { ...status, state: "indexing", path: mockWork + "\\IContext", percent: 64, files: 148, chunks: 2938, message: "正在处理本地文件并生成语义索引…", started_at: new Date(Date.now() - 138000).toISOString() };
    local.push({ path: status.path, status: "indexing", files: 148, chunks: 2938, last_updated: now(), exists: true });
    pending.push({ path: mockWork + "\\mobile-app", force: false }, { path: "C:\\Users\\Demo\\Documents\\customer-platform\\services\\search-project", force: false });
    recent = [
      { path: mockWork + "\\api-service", state: "done", files: 206, chunks: 3842, message: "索引完成", started_at: new Date(Date.now() - 700000).toISOString(), finished_at: new Date(Date.now() - 600000).toISOString() },
      { path: mockWork + "\\cloud-console", state: "already_indexed", files: 0, chunks: 2608, message: "服务端已有索引，已跳过", started_at: new Date(Date.now() - 500000).toISOString(), finished_at: new Date(Date.now() - 499000).toISOString() },
      { path: mockWork + "\\legacy-tools", state: "failed", files: 64, chunks: 64, message: "Milvus 连接中断。部分索引清理失败，已标记为未完成；下次将强制重建。", details: ["[BACKGROUND-INDEX] Processing batch 2 (64 chunks)", "Milvus insert failed: connection closed", "MILVUS_TOKEN=[redacted]", "[BACKGROUND-INDEX] Indexing failed: connection closed"], started_at: new Date(Date.now() - 400000).toISOString(), finished_at: new Date(Date.now() - 370000).toISOString() },
    ];
  }
  if (autoDemo) {
    status = { ...status, auto_repair: true, path: mockWork + "\\legacy-tools", state: "indexing" };
    pending.splice(0, pending.length, { path: mockWork + "\\recovered-project", force: true, auto_repair: true });
    recent = recent.map((result, index) => ({ ...result, auto_repair: index !== 1 }));
  }
  if (parameters.get("index") === "failed") { pending.length = 0; finish("failed", "索引失败。Milvus 连接已中断，请检查连接后重试。"); }
  return {
    status: () => {
      advance();
      const autoQueue = pending.filter(job => job.auto_repair).map(job => job.path);
      return structuredClone({ ...status, auto_repair_enabled: autoEnabled, auto_repair_paused: autoPaused, auto_repair_queue: autoQueue, auto_repair_remaining: autoQueue.length + Number(isIndexRunning(status.state) && status.auto_repair), queue: pending.map(job => job.path), recent });
    },
    local: () => { advance(); return structuredClone(local); },
    StartIndex: async (paths: string[], force: boolean): Promise<ActionResult> => {
      advance();
      const reason = unavailable();
      if (reason) return { ok: false, error: reason };
      const seen = new Set([...pending.filter(job => !job.auto_repair).map(job => folderPathKey(job.path)), ...(isIndexRunning(status.state) ? [folderPathKey(status.path)] : [])]);
      const failures: { path: string; error: string }[] = [];
      for (const path of paths) {
        const error = mockPathReason(path) || (seen.has(folderPathKey(path)) ? "此文件夹已在队列中或正在索引。" : "");
        if (error) failures.push({ path, error });
        seen.add(folderPathKey(path));
      }
      if (!paths.length || failures.length) return { ok: false, error: failures.map(item => item.path + ": " + item.error).join("\n") || "请至少选择一个文件夹。", path_errors: failures };
      const keys = paths.map(folderPathKey);
      const repairs = pending.filter(job => job.auto_repair && !keys.includes(folderPathKey(job.path)));
      const users = pending.filter(job => !job.auto_repair);
      pending.splice(0, pending.length, ...users, ...paths.map(path => ({ path, force: force || local.some(row => folderPathKey(row.path) === folderPathKey(path) && (row.incomplete || row.status === "incomplete" || row.recovered)) })), ...repairs);
      if (isIndexRunning(status.state) && !simulating) { simulationBase = status.percent; simulationStart = Date.now(); simulating = true; }
      promote();
      return { ok: true };
    },
    CancelIndex: async () => { if (isIndexRunning(status.state)) { finish("canceled", "已取消当前任务，继续处理等待队列。"); promote(); } return { ok: true }; },
    CancelAllIndex: async () => {
      autoPaused = true;
      const waiting = pending.splice(0);
      if (isIndexRunning(status.state)) finish("canceled", "已取消全部索引任务。");
      recent = [...recent, ...waiting.map(job => ({ path: job.path, auto_repair: job.auto_repair, state: "canceled" as const, files: 0, chunks: 0, message: "已从队列中取消。", started_at: null, finished_at: now() }))].slice(-32);
      return { ok: true };
    },
    SetAutoRepairPaused: async (paused: boolean) => { autoPaused = paused; if (!paused) promote(); return { ok: true }; },
    CancelAutoRepair: async () => {
      autoPaused = true;
      const waiting = pending.filter(job => job.auto_repair);
      pending.splice(0, pending.length, ...pending.filter(job => !job.auto_repair));
      recent = [...recent, ...waiting.map(job => ({ path: job.path, auto_repair: true, state: "canceled" as const, files: 0, chunks: 0, message: "已取消自动修复。", started_at: null, finished_at: now() }))].slice(-32);
      if (isIndexRunning(status.state) && status.auto_repair) { finish("canceled", "已取消自动修复。"); promote(); }
      return { ok: true };
    },
    SetAutoRepairEnabled: (enabled: boolean) => {
      autoEnabled = enabled;
      if (!enabled) pending.splice(0, pending.length, ...pending.filter(job => !job.auto_repair));
    },
    RemoveQueued: async (path: string) => {
      const position = pending.findIndex(job => folderPathKey(job.path) === folderPathKey(path));
      if (position < 0) return { ok: false, error: "此文件夹不在等待队列中，请刷新。" };
      pending.splice(position, 1);
      return { ok: true };
    },
    exists: mockFolderExists,
  };
}
