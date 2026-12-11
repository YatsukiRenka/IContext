// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMockClientBridge } from "../shared/mock-client";
import { I18nProvider } from "../shared/i18n";
import type { ClientBridge, ClientStatus, IndexStatus } from "../shared/types";
import { ClaudeCodePage } from "./claude-code";
import type { ClientActions } from "./types";

let host: HTMLDivElement;
let root: Root;
let bridge: ClientBridge;
let status: ClientStatus;
let index: IndexStatus;
let actions: ClientActions;
const i18nBridge = createMockClientBridge(new URLSearchParams("lang=zh-CN"));

beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  bridge = createMockClientBridge(new URLSearchParams("index=idle"));
  status = await bridge.Status();
  index = await bridge.IndexStatus();
  actions = { busy: "", run: vi.fn(async (_name, action) => (await action()).ok) };
});

afterEach(async () => { await act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

async function render(indexError = "") {
  await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
    createElement(FluentProvider, { theme: webLightTheme }, createElement(ClaudeCodePage, { bridge, status, index, indexError, actions })) })));
}

function button(text: string): HTMLButtonElement {
  const found = Array.from(host.querySelectorAll("button")).find(button => button.textContent === text);
  expect(found, "Missing button " + text).toBeDefined();
  return found!;
}

describe("MCP registration and explicit connection check", () => {
  it.each([
    ["registered", true, "已注册"], ["missing", false, "未注册"],
    ["stale", true, "配置已过期"], ["unknown", false, "状态未知"],
  ] as const)("shows read-only %s without claiming connection health", async (state, registered, label) => {
    status.mcp = { state, registered, connected: false, connection_state: "", last_checked_at: null, last_error: "" };
    await render();
    expect(host.querySelector(".mcp-hero .live-badge")?.textContent).toBe(label);
    expect(host.textContent).toContain("尚未检测连接");
    expect(host.textContent).not.toContain("连接正常");
    expect(button("检测连接").disabled).toBe(false);
  });

  it("runs connection check only after click and displays last explicit check time", async () => {
    const check = vi.spyOn(bridge, "CheckMCPConnection");
    status.mcp = { state: "registered", registered: true, connected: true, connection_state: "connected", last_checked_at: "2026-12-08T03:40:00+08:00", last_error: "" };
    await render();
    expect(host.querySelector("time")?.getAttribute("dateTime")).toBe(status.mcp.last_checked_at);
    expect(host.textContent).toContain("上次检测连接");
    expect(host.textContent).toContain("连接正常");
    expect(check).not.toHaveBeenCalled();
    await act(() => button("检测连接").click());
    expect(check).toHaveBeenCalledTimes(1);
    expect(actions.run).toHaveBeenCalledWith("check-mcp", expect.any(Function), expect.any(String));
  });

  it.each(["starting", "indexing", "queued"] as const)("disables commands during %s and explains on keyboard focus", async state => {
    index = { ...index, state: state === "queued" ? "done" : state, queue: state === "queued" ? ["D:\\Work\\pending"] : [] };
    const check = vi.spyOn(bridge, "CheckMCPConnection");
    const register = vi.spyOn(bridge, "RegisterMCP");
    const remove = vi.spyOn(bridge, "RemoveMCP");
    await render();
    for (const label of ["检测连接", "重新注册", "移除注册"]) {
      expect(button(label).disabled).toBe(true);
      await act(() => button(label).click());
    }
    const target = button("检测连接").parentElement!;
    expect(target.tabIndex).toBe(0);
    await act(() => target.focus());
    await act(() => new Promise(resolve => setTimeout(resolve, 350)));
    expect(document.querySelector('[role="tooltip"]')?.textContent).toContain("索引任务正在运行或排队");
    expect(check).not.toHaveBeenCalled();
    expect(register).not.toHaveBeenCalled();
    expect(remove).not.toHaveBeenCalled();
  });

  it("blocks commands until index state is known and when refresh failed", async () => {
    await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
      createElement(FluentProvider, { theme: webLightTheme }, createElement(ClaudeCodePage, { bridge, status, index: null, indexError: "", actions })) })));
    expect(button("检测连接").disabled).toBe(true);
    await render("index status unavailable");
    expect(button("检测连接").disabled).toBe(true);
    await render();
    expect(button("检测连接").disabled).toBe(false);
    expect(button("重新注册").disabled).toBe(false);
  });

  it.each(["idle", "done", "failed", "canceled"] as const)("enables commands after %s with empty queue", async state => {
    index = { ...index, state, queue: [] };
    await render();
    expect(button("检测连接").disabled).toBe(false);
    expect(button("重新注册").disabled).toBe(false);
    expect(button("移除注册").disabled).toBe(false);
  });

  it("shows unknown config quietly and explicit test errors separately", async () => {
    status.mcp = { state: "unknown", registered: false, connected: false, connection_state: "", last_checked_at: null, last_error: "" };
    await render();
    expect(host.querySelector(".mcp-connection-error")).toBeNull();
    expect(host.textContent).toContain("无法读取用户配置");
    status.mcp = { ...status.mcp, connection_state: "not_found", last_checked_at: "2026-12-08T03:40:00+08:00", last_error: "mcpreg: claude not found" };
    await render();
    expect(host.querySelector(".mcp-connection-error")?.textContent).toContain("请先安装 Claude Code");
  });
});
