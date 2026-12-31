import type {
  ActionResult, Codebase, Dashboard, DashboardRange, PairedClient,
  SeriesPoint, ServerBridge, ServerSettings, ServerStatus, ThemePreference,
} from "./types";
import { rangeSeconds, rangeToStep } from "./range";
import { formatBuild } from "./format";

const success = (): ActionResult => ({ ok: true, cancelled: false });
const now = () => new Date().toISOString();
const projects = [
  ["IContext", "D:\\Projects\\IContext", 6854, 12.4],
  ["platform-api", "D:\\Work\\platform-api", 4920, 8.2],
  ["design-system", "D:\\Work\\design-system", 3842, 0],
  ["agent-toolkit", "D:\\Projects\\agent-toolkit", 3216, 0],
  ["knowledge-base", "D:\\Work\\knowledge-base", 2847, 0],
  ["cloud-console", "D:\\Work\\cloud-console", 2608, 0],
  ["desktop-client", "D:\\Projects\\desktop-client", 2194, 0],
  ["data-pipeline", "D:\\Work\\data-pipeline", 1746, 0],
  ["search-service", "D:\\Work\\search-service", 1328, 0],
  ["docs-site", "D:\\Projects\\docs-site", 1042, 0],
  ["infra-tools", "D:\\Work\\infra-tools", 984, 0],
] as const;

function codebases(): Codebase[] {
  const rows: Codebase[] = projects.map(([name, path, chunks, write_rate]) => ({
    path, chunks, write_rate, collection: "hybrid_code_chunks_" + name.replaceAll("-", "_"),
  }));
  const extra = ["auth-service", "ui-kit", "gateway", "test-runner", "scheduler", "cli-tools", "storage", "telemetry", "mobile-app", "web-portal", "billing", "notifications", "config", "migration", "worker", "sdk", "examples"];
  return rows.concat(extra.map((name, index) => ({
    path: "D:\\Work\\" + name,
    collection: "hybrid_code_chunks_" + name.replaceAll("-", "_"),
    chunks: 760 - index * 39,
    write_rate: 0,
  })));
}

function series(range: DashboardRange, base: number, phase: number): SeriesPoint[] {
  const seconds = rangeSeconds[range];
  const step = rangeToStep(range);
  const end = Math.floor(Date.now() / 1000 / step) * step;
  return Array.from({ length: 121 }, (_, index) => {
    const wave = Math.sin(index / 8 + phase) * 0.2 + Math.sin(index / 3.1 + phase) * 0.075;
    const peak = Math.exp(-Math.pow((index - 78) / 14, 2)) * 0.4;
    const trend = 0.5 + index / 220;
    return [end - seconds + index * step, Math.max(0, base * (trend + wave + peak))];
  });
}

export function mockDashboard(range: DashboardRange): Dashboard {
  const multiplier = { "1h": 1, "6h": 5.2, "24h": 18.4, "7d": 110 }[range];
  const bases = codebases();
  return {
    range, step_seconds: rangeToStep(range),
    updated_at: now(), sources: { prometheus: true, tei: true, milvus: true },
    kpi: {
      codebases: bases.length, chunks: bases.reduce((sum, row) => sum + row.chunks, 0),
      clients_online: 2, clients_paired: 4, chunks_range: 18640, tokens_total: 8427600, requests_total: 124680,
      texts_total: 632480, searches_total: 9284,
      tokens_range: Math.round(286400 * multiplier), requests_range: Math.round(1860 * multiplier),
      searches_range: Math.round(324 * multiplier), token_rate: 1284,
      queue: 0, latency_p95_seconds: 0.042, writing_codebases: 2,
    },
    series: {
      token_rate: series(range, 1100, 0.5), embed_per_min: series(range, 38, 1.8),
      search_per_min: series(range, 13, 3.2), insert_rate: series(range, 20.6, 1),
    },
    codebases: bases, errors: {},
  };
}

function client(name: string, index: number, path: string, enabled = true): PairedClient {
  return {
    name, fingerprint: ("demo-client-" + index).padEnd(64, "0"), enabled,
    connected: Boolean(path), path, remote_addr: path === "lan" ? "192.168.1.108:52184" : "127.0.0.1:48216",
    rtt_ms: path === "lan" ? 2.4 : path === "relay" ? 38.6 : null,
    streams: path ? index === 1 ? 4 : 2 : 0,
    bytes_up: index * 1698400, bytes_down: index * 24675200,
    last_seen: path ? now() : new Date(Date.now() - 2 * 3600000).toISOString(),
    build_id: index === 3 ? "" : index === 2 ? "20261208.024000" : "20261208.034000",
    build_state: index === 3 ? "unknown" : index === 2 ? "available" : "latest",
  };
}

export function createMockBridge(): ServerBridge {
  let theme: ThemePreference = "system";
  let clients = [client("Work laptop", 1, "lan"), client("Remote workstation", 2, "relay"), client("Development PC", 3, ""), client("Spare laptop", 4, "", false)];
  let settings: ServerSettings = {
    language: "system", embedding_provider: "OpenAI", embedding_model: "papr-embed-code-1-0.6b", embedding_base_url: "", has_embedding_api_key: true,
    embedding_batch_size: 64, custom_extensions: ".mjs,.cjs,.mts,.cts", mcp_package: "@zilliz/claude-context-mcp@0.1.16",
    gateway_port: 27200, discovery_port: 27201, lan_enabled: true,
    relay_addr: "relay.example.com", relay_port: 7000, relay_enabled: true,
    has_relay_token: true, has_relay_secret: true,
    milvus_user: "root", has_password: true, autostart: true, autostart_error: "",
  };
  const status = (): ServerStatus => ({
    state: "ok", server_id: "a3f87c21e6b04d92", short_id: "a3f87c21", version: "0.2.0 · Build " + formatBuild("20261208.034000"), build_id: "20261208.034000",
    error: "", clients: structuredClone(clients),
    services: [
      { id: "milvus", state: "ok", address: "127.0.0.1:19530", detail: "health_ready", last_error: "" },
      { id: "embedding", state: "ok", address: "127.0.0.1:8081", detail: "health_ready", last_error: "" },
      { id: "relay", state: settings.relay_enabled ? "ok" : "disabled", address: "relay.example.com:7000", detail: "relay_ready", last_error: "" },
      { id: "lan", state: settings.lan_enabled ? "ok" : "disabled", address: "0.0.0.0:" + settings.gateway_port, detail: "lan_ready", last_error: "" },
    ],
  });
  return {
    mock: true, dashboardPreview: true,
    GetTheme: async () => theme,
    SetTheme: async (next) => { theme = next; },
    SetLanguage: async language => { settings = { ...settings, language }; return success(); },
    SyncTheme: async () => {},
    Status: async () => status(),
    Dashboard: async (range) => ({ ...mockDashboard(range), kpi: { ...mockDashboard(range).kpi, clients_online: clients.filter(row => row.connected).length, clients_paired: clients.filter(row => row.enabled).length } }),
    Settings: async () => structuredClone(settings),
    SaveSettings: async (update) => {
      const fields: Record<string, string> = {};
      for (const key of ["gateway_port", "discovery_port", "relay_port"] as const) {
        if (!Number.isInteger(update[key]) || update[key] < 1 || update[key] > 65535) fields[key] = "port";
      }
      if (Object.keys(fields).length) return { ok: false, cancelled: false, code: "validation", fields };
      const { embedding_api_key, ...values } = update;
      settings = {
        ...settings, ...values,
        has_relay_token: update.relay_token === null ? settings.has_relay_token : Boolean(update.relay_token),
        has_relay_secret: update.relay_secret === null ? settings.has_relay_secret : Boolean(update.relay_secret),
        has_password: update.milvus_password === null ? settings.has_password : Boolean(update.milvus_password),
        has_embedding_api_key: embedding_api_key === null ? settings.has_embedding_api_key : Boolean(embedding_api_key),
      };
      return success();
    },
    AddClient: async (name) => {
      if (!name.trim() || clients.some(row => row.name.toLowerCase() === name.trim().toLowerCase())) {
        return { ok: false, cancelled: false, code: "validation", fields: { name: name.trim() ? "duplicate" : "name" } };
      }
      clients.push(client(name.trim(), clients.length + 1, ""));
      return { ...success(), filename: name.trim() + ".icontext-pair" };
    },
    SetClientEnabled: async (fingerprint, enabled) => {
      clients = clients.map(row => row.fingerprint === fingerprint ? { ...row, enabled, connected: enabled && row.connected, streams: enabled ? row.streams : 0 } : row);
      return success();
    },
    RemoveClient: async (fingerprint) => { clients = clients.filter(row => row.fingerprint !== fingerprint); return success(); },
    AllowLAN: async () => success(),
    OpenLogs: async () => success(),
    OpenDataFolder: async () => success(),
    Logs: async () => ({ lines: mockLogs(), error: "" }),
  };
}

function mockLogs(): string[] {
  const messages = [
    ["INFO", "server", "Server started; gateway listening on 0.0.0.0:27200"],
    ["INFO", "discovery", "LAN discovery ready · UDP 27201"],
    ["INFO", "relay", "Relay signed in; waiting for clients"],
    ["INFO", "health", "Milvus health check passed · TCP / REST"],
    ["INFO", "health", "Embedding ready · /health 200"],
    ["INFO", "gateway", "Work laptop connected · LAN · 192.168.1.108"],
    ["INFO", "gateway", "Client certificate verified; encrypted session established"],
    ["INFO", "tunnel", "milvus data channel established · Work laptop"],
    ["INFO", "tunnel", "embed data channel established · Work laptop"],
    ["WARN", "relay", "Remote workstation heartbeat delayed 128 ms; connection healthy"],
    ["INFO", "gateway", "Remote workstation connected · Relay"],
    ["INFO", "metrics", "IContext ingesting · 6,854 code chunks"],
    ["INFO", "metrics", "platform-api ingesting · 4,920 code chunks"],
    ["INFO", "health", "All service health checks passed"],
    ["INFO", "gateway", "2 active clients · 6 open channels · Sessions healthy"],
    ["INFO", "metrics", "Dashboard updated · 28 codebases · Data sources healthy"],
  ];
  return messages.map(([level, source, message], index) => "2026-12-07T21:" + (28 + Math.floor(index / 8)).toString().padStart(2, "0") + ":" + ((index * 7) % 60).toString().padStart(2, "0") + "+08:00 [" + level + "] [" + source + "] " + message);
}
