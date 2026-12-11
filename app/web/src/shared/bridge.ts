import { createMockBridge } from "./mock";
import { createMockClientBridge } from "./mock-client";
import type {
  ActionResult, ClientBridge, ClientSettings, ClientSettingsResponse, ClientStatus,
  Dashboard, DashboardBridge, FolderListing, FolderLocations, IndexStatus, LocalCodebase, LogsResponse, MCPResult,
  LanguageSetting, ResolvedTheme, ServerBridge, ServerSettings, ServerSettingsUpdate, ServerStatus, ThemePreference, ClientUpdateStatus,
} from "./types";

const parameters = new URLSearchParams(window.location.search);
export const isMock = parameters.get("mock") === "1";
const serverService = "icontext/cmd/icontext-server/serverui.Service.";
const clientService = "main.ClientService.";
const themeService = "icontext/internal/gui.ThemeService.";
let runtime: Promise<typeof import("@wailsio/runtime")> | undefined;

async function invoke<T>(method: string, ...args: unknown[]): Promise<T> {
  runtime ??= import("@wailsio/runtime");
  const { Call } = await runtime;
  return Call.ByName(method, ...args) as Promise<T>;
}

function nativeDashboardBridge(service: string): DashboardBridge {
  return {
    mock: false,
    dashboardPreview: false,
    GetTheme: () => invoke<ThemePreference>(themeService + "GetTheme"),
    SetTheme: (theme: ThemePreference) => invoke<void>(themeService + "SetTheme", theme),
    SetLanguage: (language: LanguageSetting) => invoke<ActionResult>(service + "SetLanguage", language),
    SyncTheme: (theme: ResolvedTheme) => invoke<void>(themeService + "SyncTheme", theme),
    async Dashboard(range): Promise<Dashboard> {
      const dashboard = await invoke<Dashboard>(service + "Dashboard", range);
      if (dashboard.errors?.dashboard) throw new Error(dashboard.errors.dashboard);
      return dashboard;
    },
  };
}

export function createServerBridge(): ServerBridge {
  if (isMock) return createMockBridge();
  const dashboard = nativeDashboardBridge(serverService);
  return {
    ...dashboard,
    Status: () => invoke<ServerStatus>(serverService + "Status"),
    Settings: () => invoke<ServerSettings>(serverService + "Settings"),
    SaveSettings: (update: ServerSettingsUpdate) => invoke<ActionResult>(serverService + "SaveSettings", update),
    AddClient: (name: string) => invoke<ActionResult>(serverService + "AddClient", name),
    SetClientEnabled: (fingerprint: string, enabled: boolean) => invoke<ActionResult>(serverService + "SetClientEnabled", fingerprint, enabled),
    RemoveClient: (fingerprint: string) => invoke<ActionResult>(serverService + "RemoveClient", fingerprint),
    AllowLAN: () => invoke<ActionResult>(serverService + "AllowLAN"),
    OpenLogs: () => invoke<ActionResult>(serverService + "OpenLogs"),
    OpenDataFolder: () => invoke<ActionResult>(serverService + "OpenDataFolder"),
    Logs: () => invoke<LogsResponse>(serverService + "Logs"),
  };
}

export function createClientBridge(): ClientBridge {
  if (isMock) return createMockClientBridge(parameters);
  return {
    ...nativeDashboardBridge(clientService),
    Status: () => invoke<ClientStatus>(clientService + "Status"),
    Update: () => invoke<ClientUpdateStatus>(clientService + "Update"),
    Settings: () => invoke<ClientSettingsResponse>(clientService + "Settings"),
    SaveSettings: (settings: ClientSettings) => invoke<ActionResult>(clientService + "SaveSettings", settings),
    ImportPairing: () => invoke<ActionResult>(clientService + "ImportPairing"),
    RegisterMCP: () => invoke<MCPResult>(clientService + "RegisterMCP"),
    RemoveMCP: () => invoke<MCPResult>(clientService + "RemoveMCP"),
    CheckMCPConnection: () => invoke<MCPResult>(clientService + "CheckMCPConnection"),
    CheckUpdate: () => invoke<ActionResult>(clientService + "CheckUpdate"),
    RequestUpdateInstall: () => invoke<ActionResult>(clientService + "RequestUpdateInstall"),
    OpenInstallFolder: () => invoke<ActionResult>(clientService + "OpenInstallFolder"),
    ReadyForUpdate: () => invoke<ActionResult>(clientService + "ReadyForUpdate"),
    DismissUpdatedBuild: () => invoke<ActionResult>(clientService + "DismissUpdatedBuild"),
    Locations: () => invoke<FolderLocations>(clientService + "Locations"),
    ListFolder: (path, showHidden) => invoke<FolderListing>(clientService + "ListFolder", path, showHidden),
    StartIndex: (paths, force) => invoke<ActionResult>(clientService + "StartIndex", paths, force),
    CancelIndex: () => invoke<ActionResult>(clientService + "CancelIndex"),
    CancelAllIndex: () => invoke<ActionResult>(clientService + "CancelAllIndex"),
    SetAutoRepairPaused: paused => invoke<ActionResult>(clientService + "SetAutoRepairPaused", paused),
    CancelAutoRepair: () => invoke<ActionResult>(clientService + "CancelAutoRepair"),
    RemoveQueued: path => invoke<ActionResult>(clientService + "RemoveQueued", path),
    IndexStatus: () => invoke<IndexStatus>(clientService + "IndexStatus"),
    LocalCodebases: () => invoke<LocalCodebase[]>(clientService + "LocalCodebases"),
    OpenDataFolder: () => invoke<ActionResult>(clientService + "OpenDataFolder"),
    Logs: () => invoke<LogsResponse>(clientService + "Logs"),
    IndexLogs: () => invoke<LogsResponse>(clientService + "IndexLogs"),
  };
}

export function actionError(result: ActionResult, t: (key: string) => string = key => key): string {
  if (result.error) return t(result.error);
  const messages: Record<string, string> = {
    validation: "请检查标记的字段。",
    pairing_settings: "请先在设置中填写中转与 Milvus 凭据，再添加客户端。",
    export: "配对文件保存失败，请重试。",
    firewall: "防火墙规则更新失败，请完成管理员授权后重试。",
    gateway_start: "设置已保存，但网关启动失败。请检查端口是否被占用。",
    autostart: "无法更新开机启动设置。",
  };
  return t(messages[result.code ?? ""] ?? "操作未完成，请重试。");
}
