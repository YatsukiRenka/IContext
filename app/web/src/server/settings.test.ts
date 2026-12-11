// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { I18nProvider } from "../shared/i18n";
import { createMockBridge } from "../shared/mock";
import { AppThemeProvider } from "../shared/theme";
import { SettingsPage } from "./settings";

let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});

afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});

it("preserves unsaved server settings and uses the target language for saved toasts", async () => {
  const bridge = createMockBridge();
  const load = vi.spyOn(bridge, "Settings");
  const save = vi.spyOn(bridge, "SaveSettings");
  const notify = vi.fn();
  await act(async () => root.render(createElement(I18nProvider, {
    bridge, product: "server", initialLanguage: "en", loadLanguage: async () => "en" as const,
    children: createElement(AppThemeProvider, { bridge, children: createElement(SettingsPage, { bridge, status: null, notify, refresh: async () => {} }) }),
  })));

  const autostart = host.querySelector<HTMLInputElement>(".startup-card input")!;
  const language = host.querySelector<HTMLSelectElement>(".appearance-settings select")!;
  const submit = host.querySelector<HTMLButtonElement>('button[form="server-settings"]')!;
  expect(autostart.checked).toBe(true);
  expect(Array.from(language.options).map(option => option.text)).toEqual(["Follow system", "English", "简体中文"]);
  await act(async () => autostart.click());
  expect(autostart.checked).toBe(false);
  expect(submit.disabled).toBe(false);

  for (const [locale, message, draftLabel] of [
    ["zh-CN", "语言设置已保存。", "有未保存的更改"],
    ["en", "Language setting saved.", "Unsaved changes"],
  ]) {
    await act(async () => { language.value = locale; language.dispatchEvent(new Event("change", { bubbles: true })); });
    expect(document.documentElement.lang).toBe(locale);
    expect(autostart.checked).toBe(false);
    expect(submit.disabled).toBe(false);
    expect(host.querySelector(".save-status")?.textContent).toBe(draftLabel);
    expect(notify).toHaveBeenLastCalledWith(message, "success");
    expect(language.querySelector('option[value="zh-CN"]')?.textContent).toBe("简体中文");
    expect(language.querySelector('option[value="en"]')?.textContent).toBe("English");
  }

  expect(load).toHaveBeenCalledTimes(1);
  expect(save).not.toHaveBeenCalled();
  await act(async () => host.querySelector<HTMLFormElement>("#server-settings")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));
  expect(save).toHaveBeenCalledWith(expect.objectContaining({ language: "en", autostart: false }));
});
