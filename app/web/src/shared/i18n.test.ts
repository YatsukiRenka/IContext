// @vitest-environment happy-dom
import { act, createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { createRoot, type Root } from "react-dom/client";
import { I18nProvider, resolveLanguage, translate, useI18n } from "./i18n";

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;
let container: HTMLDivElement | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  container?.remove();
  root = undefined;
  container = undefined;
});

describe("language resolution", () => {
  it.each([
    ["system", "en-US", "en"],
    ["system", "zh-CN", "zh-CN"],
    ["system", "zh-TW", "zh-CN"],
    ["en", "zh-CN", "en"],
    ["zh-CN", "en-US", "zh-CN"],
  ] as const)("resolves %s with %s to %s", (setting, navigatorLanguage, expected) => {
    expect(resolveLanguage(setting, navigatorLanguage)).toBe(expected);
  });
});

describe("translation", () => {
  it("interpolates string and numeric variables", () => {
    expect(translate("en", "Last {count} RTT samples, in milliseconds", { count: 3 })).toBe("Last 3 RTT samples, in milliseconds");
    expect(translate("zh-CN", "{count} 个代码块", { count: 12 })).toBe("12 个代码块");
  });
});

describe("I18nProvider", () => {
  it("updates translated content and document language when locale changes", async () => {
    const bridge = { mock: false, SetLanguage: vi.fn(async () => ({ ok: true })) };
    const loadLanguage = vi.fn(async () => "zh-CN" as const);
    function Probe() {
      const { language, locale, t, setLanguage } = useI18n();
      return createElement("button", { onClick: () => void setLanguage(language === "en" ? "zh-CN" : "en") }, t("服务端") + "|" + locale);
    }

    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    await act(async () => {
      root?.render(createElement(I18nProvider, { bridge, product: "server", loadLanguage, initialLanguage: "zh-CN", children: createElement(Probe) }));
    });
    expect(container.textContent).toBe("服务端|zh-CN");
    expect(document.documentElement.lang).toBe("zh-CN");
    expect(document.title).toBe("IContext 服务端");

    const button = container.querySelector("button");
    if (!button) throw new Error("Provider probe button was not rendered");
    await act(async () => button.dispatchEvent(new MouseEvent("click", { bubbles: true })));
    expect(container.textContent).toBe("Server|en");
    expect(document.documentElement.lang).toBe("en");
    expect(document.title).toBe("IContext Server");
    expect(bridge.SetLanguage).toHaveBeenCalledWith("en");
  });
});
