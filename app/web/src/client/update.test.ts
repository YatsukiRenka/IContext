// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMockClientBridge } from "../shared/mock-client";
import { I18nProvider } from "../shared/i18n";
import type { ActionResult, ClientBridge, ClientStatus, Notify } from "../shared/types";
import { AppThemeProvider } from "../shared/theme";
import type { ClientActions } from "./types";
import { SettingsPage } from "./settings";
import { OverviewPage } from "./overview";
import { formatBuild, UpdatedBuildMessage, UpdateFooterHint } from "./update";

let host: HTMLDivElement;
let root: Root;
let bridge: ClientBridge;
let status: ClientStatus;
let actions: ClientActions;
let notify: Notify;
const i18nBridge = createMockClientBridge(new URLSearchParams("lang=zh-CN"));

beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  bridge = createMockClientBridge(new URLSearchParams("index=idle&update=available"));
  status = await bridge.Status();
  actions = { busy: "", run: vi.fn(async (_name: string, action: () => Promise<ActionResult>) => (await action()).ok) };
  notify = vi.fn();
});

afterEach(async () => { await act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

async function render() {
  await act(async () => {
    root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
      createElement(AppThemeProvider, { bridge, children: createElement(SettingsPage, { bridge, status, actions, notify, refresh: async () => {} }) }) }));
    await Promise.resolve();
  });
}

function button(label: string): HTMLButtonElement {
  const found = Array.from(host.querySelectorAll("button")).find(item => item.textContent?.trim() === label);
  expect(found, "Missing button " + label).toBeDefined();
  return found!;
}

describe("remote update settings", () => {
  it("shows a verified offer and lets the user request install", async () => {
    await render();
    expect(host.querySelector(".client-about")?.textContent).toContain("已就绪，索引空闲后安装");
    expect(host.textContent).toContain(formatBuild("20261208.044000"));
    const install = vi.spyOn(bridge, "RequestUpdateInstall");
    await act(() => button("立即更新").click());
    expect(install).toHaveBeenCalledOnce();
    expect(actions.run).toHaveBeenCalledWith("install-update", expect.any(Function), expect.any(String));
  });

  it("shows download progress and blocks manual checks while offline", async () => {
    bridge = createMockClientBridge(new URLSearchParams("index=idle&update=downloading&path=offline"));
    status = await bridge.Status();
    await render();
    expect(host.querySelector('[role="progressbar"]')).not.toBeNull();
    expect(button("检查更新").disabled).toBe(true);
  });

  it("shows failure suppression without offering a failed build again", async () => {
    bridge = createMockClientBridge(new URLSearchParams("index=idle&update=failed"));
    status = await bridge.Status();
    await render();
    expect(host.textContent).toContain("更新失败:");
    expect(host.textContent).toContain("新版本启动失败");
    expect([...host.querySelectorAll("button")].some(item => item.textContent === "立即更新")).toBe(false);
  });

  it("persists automatic update preference", async () => {
    const save = vi.spyOn(bridge, "SaveSettings");
    await render();
    const toggle = host.querySelector<HTMLInputElement>('input[aria-label="自动更新"]');
    expect(toggle?.checked).toBe(true);
    await act(() => toggle?.click());
    expect(button("保存更改").disabled).toBe(false);
    await act(() => button("保存更改").click());
    expect(save).toHaveBeenCalledWith(expect.objectContaining({ auto_update: false }));
    expect((await bridge.Settings()).settings.auto_update).toBe(false);
  });

  it("keeps checks available with automatic installation disabled", async () => {
    bridge = createMockClientBridge(new URLSearchParams("index=idle&auto_update=0&update=available"));
    status = await bridge.Status();
    const check = vi.spyOn(bridge, "CheckUpdate");
    const install = vi.spyOn(bridge, "RequestUpdateInstall");
    await render();
    expect(host.textContent).toContain("自动更新已关闭，等待手动安装");
    await act(() => button("检查更新").click());
    expect(check).toHaveBeenCalledOnce();
    expect(install).not.toHaveBeenCalled();
    expect(button("立即更新").disabled).toBe(false);
  });

  it("shows unwritable state with an install-folder action", async () => {
    bridge = createMockClientBridge(new URLSearchParams("update=unwritable"));
    status = await bridge.Status();
    const open = vi.spyOn(bridge, "OpenInstallFolder");
    await render();
    expect(host.textContent).toContain("无法写入安装目录");
    await act(() => button("打开安装目录").click());
    expect(open).toHaveBeenCalledOnce();
    expect([...host.querySelectorAll("button")].some(item => item.textContent === "立即更新")).toBe(false);
  });

  it("shows latest state and disables updates for unstamped builds", async () => {
    bridge = createMockClientBridge(new URLSearchParams("index=idle"));
    status = await bridge.Status();
    await render();
    expect(host.textContent).toContain("已是最新");
    status = { ...status, build_id: "", version: "0.1.0" };
    await render();
    expect(host.textContent).toContain("开发构建不参与更新");
    expect(button("检查更新").disabled).toBe(true);
  });
});

describe("update shell messages", () => {
  it.each(["ready", "installing"] as const)("shows clickable footer hint while %s", async state => {
    const navigate = vi.fn();
    status.update.state = state;
    await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
      createElement(AppThemeProvider, { bridge, children: createElement(UpdateFooterHint, { update: status.update, openSettings: navigate }) }) })));
    expect(host.querySelector(".nav-update-hint")?.getAttribute("data-state")).toBe(state);
    expect(host.textContent).toContain(state === "ready" ? "更新就绪" : "正在安装更新");
    const action = host.querySelector("button")!;
    expect(action.getAttribute("aria-label")).toContain(state === "ready" ? "更新就绪" : "正在安装更新");
    await act(() => action.click());
    expect(navigate).toHaveBeenCalledOnce();
  });

  it("hides footer hint outside ready/installing", async () => {
    status.update.state = "latest";
    await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
      createElement(UpdateFooterHint, { update: status.update, openSettings: vi.fn() }) })));
    expect(host.textContent).toBe("");
  });

  it("keeps a dismissible post-update MessageBar with exact build time", async () => {
    bridge = createMockClientBridge(new URLSearchParams("update=success"));
    status = await bridge.Status();
    const dismiss = vi.fn(async () => {
      await bridge.DismissUpdatedBuild();
      status = await bridge.Status();
    });
    const message = () => createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
      createElement(AppThemeProvider, { bridge, children: createElement(UpdatedBuildMessage, { build: status.update.updated_build, dismiss }) }) });
    await act(() => root.render(message()));
    expect(host.querySelector(".fui-MessageBar")?.textContent).toContain("已更新到构建 " + formatBuild("20261208.044000"));
    expect(status.version).toContain(formatBuild("20261208.044000"));
    await act(() => host.querySelector<HTMLButtonElement>('[aria-label="关闭更新提示"]')!.click());
    expect(dismiss).toHaveBeenCalledOnce();
    await act(() => root.render(message()));
    expect(host.querySelector(".fui-MessageBar")).toBeNull();
  });
});

describe("client page localization", () => {
  it("renders overview heading in English and Simplified Chinese", async () => {
    async function renderOverview(language: "en" | "zh-CN") {
      const languageBridge = createMockClientBridge(new URLSearchParams("lang=" + language));
      const pageStatus = await languageBridge.Status();
      const page = createElement(OverviewPage, {
        status: pageStatus, dashboard: null, range: "1h", setRange: vi.fn(), preview: false,
        error: "", refreshing: false, refresh: vi.fn(),
      });
      await act(() => root.render(createElement(I18nProvider, { bridge: languageBridge, product: "client", loadLanguage: async () => language, children:
        createElement(FluentProvider, { theme: webLightTheme, children: page }) })));
    }

    await renderOverview("en");
    expect(host.textContent).toContain("Overview");
    await renderOverview("zh-CN");
    expect(host.textContent).toContain("概览");
  });
});
