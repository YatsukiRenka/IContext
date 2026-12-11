// @vitest-environment happy-dom
import { act, createElement } from "react";
import type { ReactNode } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webDarkTheme, webLightTheme } from "@fluentui/react-components";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createMockClientBridge } from "../shared/mock-client";
import { AppThemeProvider } from "../shared/theme";
import { I18nProvider } from "../shared/i18n";
import type { ClientBridge } from "../shared/types";
import { AutoRepairNotice } from "./auto-repair-notice";
import { ClientCodebasesPage } from "./codebases";
import { FolderPicker } from "./folder-picker";
import { IndexProgress } from "./index-progress";
import { SettingsPage } from "./settings";
import type { ClientActions } from "./types";

let host: HTMLDivElement;
let root: Root;
const i18nBridge = createMockClientBridge(new URLSearchParams("lang=zh-CN"));

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  // Exercise Fluent's fallback because happy-dom rejects canceled animation promises.
  vi.spyOn(Element.prototype, "animate").mockImplementation(() => { throw new Error("Web Animations unavailable in DOM fixture"); });
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => { await act(() => root.unmount()); host.remove(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

async function render(element: ReactNode, dark = false) {
  await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
    createElement(FluentProvider, { theme: dark ? webDarkTheme : webLightTheme }, element) })));
}

function button(label: string, scope: ParentNode = host) {
  const result = [...scope.querySelectorAll("button")].find(button => button.textContent === label);
  expect(result, "Missing button: " + label).toBeDefined();
  return result!;
}

async function renderCodebases(bridge: ClientBridge) {
  const props = {
    bridge, status: await bridge.Status(), index: await bridge.IndexStatus(), localCodebases: await bridge.LocalCodebases(), dashboard: null,
    error: "", indexError: "", localError: "", refreshing: false, refresh: vi.fn(), refreshIndex: vi.fn(), notify: vi.fn(),
  };
  await render(createElement(ClientCodebasesPage, props));
  return props;
}

describe("automatic repair notice", () => {
  it.each([false, true])("shows count and actions in dark=%s", async dark => {
    const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
    const status = await bridge.IndexStatus();
    const pause = vi.fn(), cancel = vi.fn();
    await render(createElement(AutoRepairNotice, { status, busy: false, pause, cancel }), dark);
    expect(host.querySelector(".fui-MessageBar")?.textContent).toContain("正在自动重建 2 个无法确认完整性的索引");
    await act(() => button("暂停").click());
    expect(pause).toHaveBeenCalledWith(true);
    await act(() => button("全部取消").click());
    expect(cancel).toHaveBeenCalledOnce();
  });

  it("hides while idle or disabled and exposes resume after cancellation", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("index=idle"));
    const status = await bridge.IndexStatus();
    const props = { status, busy: false, pause: vi.fn(), cancel: vi.fn() };
    await render(createElement(AutoRepairNotice, props));
    expect(host.querySelector(".auto-repair-notice")).toBeNull();
    await render(createElement(AutoRepairNotice, { ...props, status: { ...status, auto_repair_paused: true } }));
    expect(host.textContent).toContain("自动修复已暂停");
    await act(() => button("继续").click());
    expect(props.pause).toHaveBeenCalledWith(false);
    expect(button("全部取消").disabled).toBe(true);
    await render(createElement(AutoRepairNotice, { ...props, status: { ...status, auto_repair_paused: true, auto_repair_enabled: false } }));
    expect(host.querySelector(".auto-repair-notice")).toBeNull();
  });

  it("disables controls during an action", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
    await render(createElement(AutoRepairNotice, { status: await bridge.IndexStatus(), busy: true, pause: vi.fn(), cancel: vi.fn() }));
    expect(button("暂停").disabled).toBe(true);
    expect(button("全部取消").disabled).toBe(true);
  });

  it("pauses through the bound bridge and refreshes the queue", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
    const pause = vi.spyOn(bridge, "SetAutoRepairPaused");
    const props = await renderCodebases(bridge);
    const notice = host.querySelector(".auto-repair-notice")!;
    expect(notice.nextElementSibling?.classList.contains("index-progress-card")).toBe(true);
    await act(() => button("暂停", notice).click());
    expect(pause).toHaveBeenCalledWith(true);
    expect(props.refreshIndex).toHaveBeenCalledOnce();
    expect((await bridge.IndexStatus()).state).toBe("indexing");
  });

  it("confirms cancellation of auto jobs only", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
    const cancel = vi.spyOn(bridge, "CancelAutoRepair"), all = vi.spyOn(bridge, "CancelAllIndex");
    await renderCodebases(bridge);
    await act(() => button("全部取消", host.querySelector(".auto-repair-notice")!).click());
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain("取消全部自动修复？");
    expect(dialog.textContent).toContain("手动添加的任务会继续处理");
    expect(cancel).not.toHaveBeenCalled();
    await act(() => button("全部取消", dialog).click());
    expect(cancel).toHaveBeenCalledOnce();
    expect(all).not.toHaveBeenCalled();
  });
});

it("tags automatic current, queued, and recent jobs without tagging user jobs", async () => {
  const bridge = createMockClientBridge(new URLSearchParams("auto_repair=1"));
  const status = await bridge.IndexStatus();
  status.queue.unshift("D:\\Work\\user-project");
  await render(createElement(IndexProgress, { status, cancel: vi.fn(), removeQueued: vi.fn(), busy: false }));
  expect(host.querySelectorAll(".index-progress-title .auto-repair-tag")).toHaveLength(1);
  const queued = host.querySelector('section[aria-label="等待队列"]')!;
  expect(queued.querySelectorAll(".auto-repair-tag")).toHaveLength(1);
  expect(queued.querySelector("li")!.querySelector(".auto-repair-tag")).toBeNull();
  expect(host.querySelectorAll('section[aria-label="最近完成"] .auto-repair-tag')).toHaveLength(2);
});

it("saves the default-on automatic repair switch in client settings", async () => {
  const bridge = createMockClientBridge(new URLSearchParams("index=idle"));
  const save = vi.spyOn(bridge, "SaveSettings");
  const actions: ClientActions = { busy: "", run: vi.fn(async (_name, action) => (await action()).ok) };
  const element = createElement(SettingsPage, { bridge, status: await bridge.Status(), actions, notify: vi.fn(), refresh: vi.fn() });
  await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
    createElement(AppThemeProvider, { bridge, children: element }) })));
  const toggle = host.querySelector<HTMLInputElement>('input[aria-label="自动修复可疑索引"]')!;
  expect(toggle.checked).toBe(true);
  await act(() => toggle.click());
  expect(toggle.checked).toBe(false);
  await act(() => host.querySelector("form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
  expect(save).toHaveBeenCalledWith(expect.objectContaining({ auto_repair_enabled: false }));
  expect((await bridge.Settings()).settings.auto_repair_enabled).toBe(false);
});

it("automatically includes incomplete and recovered picker selections in force rebuilding", async () => {
  const bridge = createMockClientBridge(new URLSearchParams("index=idle&reliability=1"));
  const start = vi.fn();
  await render(createElement(FolderPicker, { bridge, close: vi.fn(), start, busy: false, error: "", disabledReason: "" }));
  for (const name of ["legacy-tools", "recovered-project"]) {
    const input = document.querySelector<HTMLInputElement>('input[aria-label="选择 ' + name + '"]')!;
    expect(input.disabled).toBe(false);
    await act(() => input.click());
  }
  const tray = document.querySelector(".picker-force")!;
  expect(tray.textContent).toContain("2 个自动包含");
  expect(tray.textContent).toContain("2 个未完成或来源未知，将自动强制重建");
  expect(tray.textContent).not.toContain("将跳过");
  expect(tray.querySelector<HTMLInputElement>("input")?.disabled).toBe(true);
  await act(() => button("开始索引（2）", document).click());
  expect(start).toHaveBeenCalledWith(["D:\\Work\\legacy-tools", "D:\\Work\\recovered-project"], false);
});
