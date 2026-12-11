import { formatBuild } from "./format";
import { createMockBridge, mockDashboard } from "./mock";
import { indexUnavailableReason, isIndexRunning } from "./indexing";
import { createMockFolderBrowser } from "./mock-folders";
import { createMockIndexer } from "./mock-indexer";
import type { ActionResult, ClientBridge, ClientSettings, ClientStatus, ClientUpdateStatus, MCPStatus } from "./types";

const success = (): ActionResult => ({ ok: true, cancelled: false });

export function createMockClientBridge(parameters: URLSearchParams): ClientBridge {
  const common = createMockBridge();
  let paired = parameters.get("paired") !== "0" && parameters.get("page") !== "first-run";
  let updatedBuild = parameters.get("update") === "success" ? "20261208.044000" : "";
  const currentBuild = updatedBuild || "20261208.034000";
  const updateCase = parameters.get("update");
  let updateState: ClientUpdateStatus["state"] = updateCase === "available" || updateCase === "ready" ? "ready"
    : updateCase === "downloading" || updateCase === "installing" || updateCase === "unwritable" || updateCase === "failed" ? updateCase : "latest";
  let installRequested = false;
  const initialState = parameters.get("mcp");
  let mcp: MCPStatus = {
    state: initialState === "missing" || initialState === "stale" || initialState === "unknown" ? initialState : "registered",
    registered: initialState !== "missing" && initialState !== "unknown", connected: false,
    connection_state: "", last_checked_at: null, last_error: "",
  };
  if (parameters.get("mcp_test") === "connected") {
    mcp = { ...mcp, connected: mcp.state === "registered", connection_state: "connected", last_checked_at: "2026-12-08T03:40:00+08:00" };
  }
  let settings: ClientSettings = {
    language: "system", embedding_provider: "OpenAI", embedding_model: "papr-embed-code-1-0.6b", embedding_base_url: "",
    has_embedding_api_key: true, embedding_api_key: null, embedding_batch_size: 64, custom_extensions: ".mjs,.cjs,.mts,.cts", mcp_package: "@zilliz/claude-context-mcp@0.1.16",
    auto_repair_enabled: true,
    auto_update: parameters.get("auto_update") !== "0",
    manual_lan_addresses: ["192.168.1.100:27200"], milvus_port: 19530, embedding_port: 8081,
    grafana_port: 3000, grafana_enabled: false, relay_enabled: true, autostart: true,
  };
  let samples = Array.from({ length: 60 }, (_, index) => 2.4 + Math.sin(index / 5) * 0.6 + Math.cos(index / 2.3) * 0.2);
  let polls = 60;
  const path = () => !paired || parameters.get("path") === "offline" ? "offline" : parameters.get("path") === "relay" ? "relay" : "lan";
  const status = (): ClientStatus => {
    const current = path();
    const rtt = current === "offline" ? 0 : current === "relay" ? 38.6 : 2.4;
    if (rtt) { samples = [...samples.slice(-59), rtt + Math.sin(polls++ / 5) * 0.3]; }
    return {
      paired, running: true, connecting: false, server_id: paired ? "a3f87c21e6b04d92" : "", version: "0.1.0 · Build " + formatBuild(currentBuild), build_id: currentBuild,
      update: { state: updateState, build_id: updateState === "latest" ? currentBuild : "20261208.044000", current_build: currentBuild,
        percent: updateState === "downloading" ? 52 : 100, auto_enabled: settings.auto_update, install_requested: installRequested,
        error: updateState === "failed" ? "新版本启动失败，等待更新版本" : "", failed_build: updateState === "failed" ? "20261208.044000" : "", updated_build: updatedBuild },
      path: current, rtt_ms: rtt, rtt_samples_ms: current === "offline" ? [] : samples,
      lan: { state: current === "lan" ? "connected" : "missing", address: current === "lan" ? "192.168.1.100:27200" : "", last_error: "" },
      relay: { state: settings.relay_enabled ? "ready" : "disabled", address: "127.0.0.1:27210", last_error: "" },
      listeners: [
        { target: "milvus", address: "127.0.0.1:" + settings.milvus_port, enabled: true, listening: true, last_error: "" },
        { target: "embed", address: "127.0.0.1:" + settings.embedding_port, enabled: true, listening: true, last_error: "" },
        { target: "grafana", address: "127.0.0.1:" + settings.grafana_port, enabled: settings.grafana_enabled, listening: settings.grafana_enabled, last_error: "" },
      ],
      mcp: { ...mcp }, migration: { checked: true, conflicts: [], last_error: "" },
      tray: current === "offline" ? "offline" : "ok", last_error: current === "offline" ? "pathsel: offline" : "",
    };
  };
  const server = () => mockDashboard("1h").codebases;
  const indexing = createMockIndexer(parameters, () => indexUnavailableReason(status()), server);
  const mcpBlocked = () => {
    const current = indexing.status();
    return isIndexRunning(current.state) || current.queue.length > 0;
  };
  const refusedMCP = () => ({ ok: false, mcp: { ...mcp }, error: "索引任务正在运行或排队，请完成或取消后再检测连接或更改注册。" });
  const folders = createMockFolderBrowser(indexing.local, indexing.status, server);
  return {
    mock: true, dashboardPreview: true,
    GetTheme: common.GetTheme, SetTheme: common.SetTheme, SyncTheme: common.SyncTheme,
    SetLanguage: async language => { settings = { ...settings, language }; return success(); },
    Status: async () => status(),
    Dashboard: async range => {
      if (path() === "offline") throw new Error("clientapp: dashboard: pathsel: offline");
      if (parameters.get("dashboard") === "old-server") throw new Error("clientapp: server is too old or the prometheus target is missing");
      if (parameters.get("dashboard") === "unavailable") throw new Error("metrics: Prometheus unavailable");
      const dashboard = mockDashboard(range);
      dashboard.kpi.clients_online = -1;
      return dashboard;
    },
    Settings: async () => ({ settings: structuredClone(settings), error: "" }),
    Update: async () => status().update,
    SaveSettings: async next => {
      const ports = [next.milvus_port, next.embedding_port, next.grafana_port];
      if (ports.some(port => !Number.isInteger(port) || port < 1 || port > 65535) || new Set(ports).size !== ports.length) {
        return { ok: false, error: "请输入有效且不重复的本地端口。" };
      }
      const changedPorts = settings.milvus_port !== next.milvus_port || settings.embedding_port !== next.embedding_port;
      const hasEmbeddingAPIKey = next.embedding_api_key === null ? settings.has_embedding_api_key : Boolean(next.embedding_api_key);
      settings = { ...structuredClone(next), has_embedding_api_key: hasEmbeddingAPIKey, embedding_api_key: null };
      indexing.SetAutoRepairEnabled(next.auto_repair_enabled);
      if (changedPorts && mcp.registered) mcp = { ...mcp, state: "stale", connected: false };
      return success();
    },
    CheckUpdate: async () => success(),
    RequestUpdateInstall: async () => {
      if (updateState !== "ready") return { ok: false, error: "更新尚未就绪。" };
      installRequested = true;
      if (!mcpBlocked()) updateState = "installing";
      return success();
    },
    OpenInstallFolder: async () => success(),
    ReadyForUpdate: async () => success(),
    DismissUpdatedBuild: async () => { updatedBuild = ""; return success(); },
    ImportPairing: async () => { paired = true; return success(); },
    RegisterMCP: async () => {
      if (mcpBlocked()) return refusedMCP();
      mcp = { state: "registered", registered: true, connected: false, connection_state: "", last_checked_at: mcp.last_checked_at, last_error: "" };
      return { ...success(), mcp: { ...mcp } };
    },
    RemoveMCP: async () => {
      if (mcpBlocked()) return refusedMCP();
      mcp = { state: "missing", registered: false, connected: false, connection_state: "", last_checked_at: mcp.last_checked_at, last_error: "" };
      return { ...success(), mcp: { ...mcp } };
    },
    CheckMCPConnection: async () => {
      if (mcpBlocked()) return refusedMCP();
      const connected = mcp.state === "registered";
      mcp = { ...mcp, connected, connection_state: connected ? "connected" : "failed", last_checked_at: new Date().toISOString(), last_error: connected ? "" : "连接检测未通过，请检查注册配置。" };
      return { ok: connected, mcp: { ...mcp }, error: mcp.last_error };
    },
    Locations: folders.Locations,
    ListFolder: folders.ListFolder,
    StartIndex: indexing.StartIndex,
    CancelIndex: indexing.CancelIndex,
    CancelAllIndex: indexing.CancelAllIndex,
    SetAutoRepairPaused: indexing.SetAutoRepairPaused,
    CancelAutoRepair: indexing.CancelAutoRepair,
    RemoveQueued: indexing.RemoveQueued,
    IndexStatus: async () => indexing.status(),
    LocalCodebases: async () => indexing.local(),
    OpenDataFolder: async () => success(),
    Logs: async () => ({ lines: clientLogs(), error: "" }),
    IndexLogs: async () => ({ lines: ["2026-12-08 02:25:06.000 [mcp-index] job phase=index path=\"D:\\Work\\legacy-tools\"", "2026-12-08 02:25:36.000 [mcp-index] Milvus insert failed: connection closed", "2026-12-08 02:25:36.001 [mcp-index] MILVUS_TOKEN=[redacted]"], error: "" }),
  };
}

function clientLogs(): string[] {
  const messages = [
    ["INFO", "client", "Client started; loading local pairing"],
    ["INFO", "pairing", "Pairing verified · Server a3f87c21e6b04d92"],
    ["INFO", "discovery", "LAN server discovered at 192.168.1.100:27200"],
    ["INFO", "gateway", "Mutual certificates verified; encrypted connection established"],
    ["INFO", "path", "Current path: LAN · RTT 2.4 ms"],
    ["INFO", "relay", "Relay ready as a backup for direct connection"],
    ["INFO", "listener", "Milvus local port ready · 127.0.0.1:19530"],
    ["INFO", "listener", "Embedding local port ready · 127.0.0.1:8081"],
    ["INFO", "mcp", "claude-context registered · Configuration read only; connection not tested"],
    ["INFO", "tunnel", "milvus data channel established · Local search"],
    ["INFO", "tunnel", "embed data channel established · Vector generation"],
    ["INFO", "metrics", "Metrics synchronized · 28 codebases · Data sources healthy"],
    ["INFO", "path", "LAN connection stable; current path unchanged"],
    ["INFO", "metrics", "Dashboard updated · Code indexes and usage synchronized"],
  ];
  return messages.map(([level, source, message], index) => "2026-12-07T22:54:" + (index * 4 % 60).toString().padStart(2, "0") + "+08:00 [" + level + "] [" + source + "] " + message);
}
