export type ThemePreference = "system" | "light" | "dark";
export type LanguageSetting = "system" | "en" | "zh-CN";
export type ResolvedTheme = Exclude<ThemePreference, "system">;
export type DashboardRange = "1h" | "6h" | "24h" | "7d";
export type SeriesPoint = [unixSeconds: number, value: number];
export type HealthState = "ok" | "degraded" | "offline" | "disabled";

export interface DashboardKPI {
  codebases: number;
  chunks: number;
  clients_online: number;
  clients_paired?: number;
  chunks_range?: number;
  tokens_total: number;
  requests_total: number;
  texts_total: number;
  searches_total: number;
  tokens_range: number;
  requests_range: number;
  searches_range: number;
  token_rate: number;
  queue: number;
  latency_p95_seconds: number;
  writing_codebases: number;
}

export interface Codebase {
  path: string;
  collection: string;
  chunks: number;
  write_rate: number;
}

export type IndexState = "idle" | "starting" | "indexing" | "done" | "failed" | "canceled" | "already_indexed";

export interface IndexStatus {
  auto_repair?: boolean;
  auto_repair_enabled?: boolean;
  auto_repair_paused?: boolean;
  auto_repair_remaining?: number;
  auto_repair_queue?: string[];
  state: IndexState;
  path: string;
  percent: number;
  files: number;
  chunks: number;
  message: string;
  started_at: string | null;
  finished_at: string | null;
  queue: string[];
  recent: IndexResult[];
  details?: string[];
}

export type IndexResult = Pick<IndexStatus, "path" | "state" | "files" | "chunks" | "message" | "started_at" | "finished_at" | "details" | "auto_repair">;

export type FolderState = "none" | "indexed" | "indexing" | "queued" | "failed" | "incomplete" | "contains_indexed";
export interface FolderEntry {
  name: string;
  path: string;
  hidden: boolean;
  readable: boolean;
  has_children: boolean;
  state: FolderState;
  chunks: number;
  server_only: boolean;
  recovered?: boolean;
  completed_here?: boolean;
  selectable: boolean;
  disabled_reason: string;
}
export interface FolderListing { path: string; entries: FolderEntry[]; truncated: boolean }
export interface FolderLocation { name: string; path: string; kind: "fixed" | "removable" | "network" | "optical" | "profile" | "desktop" | "documents" | "downloads" | "projects"; free: number; total: number }
export interface FolderLocations { drives: FolderLocation[]; shortcuts: FolderLocation[]; parents: FolderLocation[]; profile_path: string; last_path: string }

export interface LocalCodebase {
  path: string;
  status: "indexing" | "indexed" | "indexfailed" | "incomplete";
  chunks: number;
  files: number;
  last_updated: string;
  exists: boolean;
  incomplete?: boolean;
  completed_here?: boolean;
  recovered?: boolean;
  completed_at?: string;
  last_error?: string;
  repair_after?: string;
}

export interface CodebaseRow extends Codebase {
  local?: LocalCodebase;
}

export interface Dashboard {
  range: DashboardRange;
  step_seconds: number;
  updated_at: string;
  sources: { prometheus: boolean; tei: boolean; milvus: boolean };
  kpi: DashboardKPI;
  series: {
    token_rate: SeriesPoint[];
    embed_per_min: SeriesPoint[];
    search_per_min: SeriesPoint[];
    insert_rate: SeriesPoint[];
  };
  codebases: Codebase[];
  errors: Record<string, string>;
}

export interface ServiceStatus {
  id: "milvus" | "embedding" | "relay" | "lan";
  state: HealthState;
  address: string;
  detail: string;
  last_error: string;
}

export interface PairedClient {
  name: string;
  fingerprint: string;
  enabled: boolean;
  connected: boolean;
  path: string;
  remote_addr: string;
  rtt_ms: number | null;
  streams: number;
  bytes_up: number;
  bytes_down: number;
  last_seen: string | null;
  build_id: string;
  build_state: "unknown" | "latest" | "available";
}

export interface ServerStatus {
  state: HealthState;
  server_id: string;
  short_id: string;
  version: string;
  build_id: string;
  error: string;
  services: ServiceStatus[];
  clients: PairedClient[];
}

export interface ServerSettings {
  language: LanguageSetting;
  embedding_provider: string;
  embedding_model: string;
  embedding_base_url: string;
  has_embedding_api_key: boolean;
  embedding_batch_size: number;
  custom_extensions: string;
  mcp_package: string;
  gateway_port: number;
  lan_enabled: boolean;
  discovery_port: number;
  relay_addr: string;
  relay_port: number;
  relay_enabled: boolean;
  has_relay_token: boolean;
  has_relay_secret: boolean;
  milvus_user: string;
  has_password: boolean;
  autostart: boolean;
  autostart_error: string;
}

export interface ServerSettingsUpdate {
  language: LanguageSetting;
  embedding_provider: string;
  embedding_model: string;
  embedding_base_url: string;
  embedding_api_key: string | null;
  embedding_batch_size: number;
  custom_extensions: string;
  mcp_package: string;
  gateway_port: number;
  lan_enabled: boolean;
  discovery_port: number;
  relay_addr: string;
  relay_port: number;
  relay_enabled: boolean;
  relay_token: string | null;
  relay_secret: string | null;
  milvus_user: string;
  milvus_password: string | null;
  autostart: boolean;
}

export interface ActionResult {
  ok: boolean;
  cancelled?: boolean;
  code?: string;
  error?: string;
  fields?: Record<string, string>;
  filename?: string;
  path_errors?: { path: string; error: string; code?: string }[];
}

export interface LogsResponse {
  lines: string[];
  error: string;
}

export interface ThemeBridge {
  GetTheme(): Promise<ThemePreference>;
  SetTheme(theme: ThemePreference): Promise<void>;
  SyncTheme(theme: ResolvedTheme): Promise<void>;
  SetLanguage(language: LanguageSetting): Promise<ActionResult>;
}

export interface DashboardBridge extends ThemeBridge {
  readonly mock: boolean;
  readonly dashboardPreview: boolean;
  Dashboard(range: DashboardRange): Promise<Dashboard>;
}

export interface ServerBridge extends DashboardBridge {
  Status(): Promise<ServerStatus>;
  Settings(): Promise<ServerSettings>;
  SaveSettings(update: ServerSettingsUpdate): Promise<ActionResult>;
  AddClient(name: string): Promise<ActionResult>;
  SetClientEnabled(fingerprint: string, enabled: boolean): Promise<ActionResult>;
  RemoveClient(fingerprint: string): Promise<ActionResult>;
  AllowLAN(): Promise<ActionResult>;
  OpenLogs(): Promise<ActionResult>;
  OpenDataFolder(): Promise<ActionResult>;
  Logs(): Promise<LogsResponse>;
}

export type Notify = (message: string, intent?: "success" | "error" | "info") => void;

export interface ClientPath {
  state: string;
  address: string;
  last_error: string;
}

export interface ClientListener {
  target: string;
  address: string;
  enabled: boolean;
  listening: boolean;
  last_error: string;
}

export interface MCPStatus {
  state: "checking" | "registered" | "stale" | "missing" | "unknown";
  registered: boolean;
  connected: boolean;
  connection_state: "" | "connected" | "failed" | "missing" | "not_found" | "unknown";
  last_checked_at: string | null;
  last_error: string;
}

export interface ClientStatus {
  paired: boolean;
  running: boolean;
  connecting: boolean;
  server_id: string;
  version: string;
  build_id: string;
  update: ClientUpdateStatus;
  path: "lan" | "relay" | "offline";
  rtt_ms: number;
  rtt_samples_ms: number[];
  lan: ClientPath;
  relay: ClientPath;
  listeners: ClientListener[];
  mcp: MCPStatus;
  migration: {
    checked: boolean;
    conflicts: { target: string; port: number; pid: number; address: string }[];
    last_error: string;
  };
  tray: HealthState;
  last_error: string;
}

export interface ClientUpdateStatus {
  state: "latest" | "downloading" | "ready" | "installing" | "unwritable" | "failed";
  build_id: string;
  current_build: string;
  percent: number;
  auto_enabled: boolean;
  install_requested: boolean;
  error: string;
  failed_build: string;
  updated_build: string;
}

export interface ClientSettings {
  language: LanguageSetting;
  embedding_provider: string;
  embedding_model: string;
  embedding_base_url: string;
  has_embedding_api_key: boolean;
  embedding_api_key: string | null;
  embedding_batch_size: number;
  custom_extensions: string;
  mcp_package: string;
  auto_repair_enabled: boolean;
  auto_update: boolean;
  manual_lan_addresses: string[];
  milvus_port: number;
  embedding_port: number;
  grafana_port: number;
  grafana_enabled: boolean;
  relay_enabled: boolean;
  autostart: boolean;
}

export interface ClientSettingsResponse {
  settings: ClientSettings;
  error: string;
}

export interface MCPResult extends ActionResult {
  mcp: MCPStatus;
}

export interface ClientBridge extends DashboardBridge {
  Status(): Promise<ClientStatus>;
  Update(): Promise<ClientUpdateStatus>;
  Settings(): Promise<ClientSettingsResponse>;
  SaveSettings(settings: ClientSettings): Promise<ActionResult>;
  ImportPairing(): Promise<ActionResult>;
  RegisterMCP(): Promise<MCPResult>;
  RemoveMCP(): Promise<MCPResult>;
  CheckMCPConnection(): Promise<MCPResult>;
  CheckUpdate(): Promise<ActionResult>;
  RequestUpdateInstall(): Promise<ActionResult>;
  OpenInstallFolder(): Promise<ActionResult>;
  ReadyForUpdate(): Promise<ActionResult>;
  DismissUpdatedBuild(): Promise<ActionResult>;
  OpenDataFolder(): Promise<ActionResult>;
  Logs(): Promise<LogsResponse>;
  IndexLogs(): Promise<LogsResponse>;
  Locations(): Promise<FolderLocations>;
  ListFolder(path: string, showHidden: boolean): Promise<FolderListing>;
  StartIndex(paths: string[], force: boolean): Promise<ActionResult>;
  CancelIndex(): Promise<ActionResult>;
  CancelAllIndex(): Promise<ActionResult>;
  SetAutoRepairPaused(paused: boolean): Promise<ActionResult>;
  CancelAutoRepair(): Promise<ActionResult>;
  RemoveQueued(path: string): Promise<ActionResult>;
  IndexStatus(): Promise<IndexStatus>;
  LocalCodebases(): Promise<LocalCodebase[]>;
}
