// @vitest-environment happy-dom
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Root } from "react-dom/client";
import { FluentProvider, webLightTheme } from "@fluentui/react-components";
import { I18nProvider } from "../shared/i18n";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { IndexDetails } from "./index-details";
import { IndexProgress } from "./index-progress";
import { FolderStateMark } from "./folder-state";
import { CodebasesPage } from "../shared/codebases-page";
import { LogsPage } from "../shared/logs-page";
import { createMockClientBridge } from "../shared/mock-client";
import type { IndexStatus, LocalCodebase } from "../shared/types";

let host: HTMLDivElement;
let root: Root;
const i18nBridge = createMockClientBridge(new URLSearchParams("lang=zh-CN"));

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => { await act(() => root.unmount()); host.remove(); vi.unstubAllGlobals(); });

async function render(element: React.ReactNode) {
  await act(() => root.render(createElement(I18nProvider, { bridge: i18nBridge, product: "client", loadLanguage: async () => "zh-CN" as const, children:
    createElement(FluentProvider, { theme: webLightTheme }, element) })));
}

describe("failed job details", () => {
  it("expands and collapses redacted stderr using an accessible control", async () => {
    const lines = Array.from({ length: 35 }, (_, index) => "stderr-" + index + " [redacted]");
    await render(createElement(IndexDetails, { message: "Milvus 连接中断", lines }));
    const button = host.querySelector("button")!;
    const body = host.querySelector<HTMLDivElement>(".index-details-body")!;
    expect(button.textContent).toBe("详细信息");
    expect(button.getAttribute("aria-expanded")).toBe("false");
    expect(button.getAttribute("aria-controls")).toBe(body.id);
    expect(body.hidden).toBe(true);
    await act(() => button.click());
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(body.hidden).toBe(false);
    expect(body.textContent).toContain("Milvus 连接中断");
    expect(host.querySelector("pre")?.textContent?.split("\n")).toEqual(lines.slice(-30));
    await act(() => button.click());
    expect(body.hidden).toBe(true);
    expect(button.getAttribute("aria-expanded")).toBe("false");
  });

  it("keeps failed item expanded across status polls while next job runs", async () => {
    const bridge = createMockClientBridge(new URLSearchParams("reliability=1"));
    const status: IndexStatus = await bridge.IndexStatus();
    const props = { status, cancel: vi.fn(), removeQueued: vi.fn(), busy: false };
    await render(createElement(IndexProgress, props));
    const failed = host.querySelector('.index-result[data-result="failed"]')!;
    const button = failed.querySelector("button")!;
    await act(() => button.click());
    expect(failed.querySelector<HTMLElement>(".index-details-body")?.hidden).toBe(false);
    expect(failed.querySelector("pre")?.textContent).toContain("MILVUS_TOKEN=[redacted]");
    expect(host.querySelectorAll('.index-result[data-result="done"] button')).toHaveLength(0);
    await render(createElement(IndexProgress, { ...props, status: { ...status, percent: 75 } }));
    expect(host.querySelector('.index-result[data-result="failed"] button')?.getAttribute("aria-expanded")).toBe("true");
    const completed = { ...status.recent[0], path: "D:\\Work\\next-project", finished_at: "2026-12-08T00:01:00Z" };
    await render(createElement(IndexProgress, { ...props, status: { ...status, recent: [...status.recent, completed] } }));
    expect(host.querySelector('.index-result[data-result="failed"] button')?.getAttribute("aria-expanded")).toBe("true");
  });

  it("shows a clear empty diagnostic state and renders text safely", async () => {
    await render(createElement(IndexDetails, { message: "<script>fake</script>" }));
    await act(() => host.querySelector("button")!.click());
    expect(host.querySelector("script")).toBeNull();
    expect(host.querySelector(".index-result-message")?.textContent).toBe("<script>fake</script>");
    expect(host.textContent).toContain("没有标准错误输出");
  });
});

describe("index provenance states", () => {
  it("renders warning incomplete and muted recovered picker marks", async () => {
    await render(createElement("div", {},
      createElement(FolderStateMark, { folder: { state: "incomplete", server_only: false, chunks: 64 } }),
      createElement(FolderStateMark, { folder: { state: "indexed", server_only: false, chunks: 128, recovered: true } })));
    expect(host.querySelector('[data-state="incomplete"]')?.textContent).toBe("未完成");
    expect(host.querySelector('[data-state="incomplete"]')?.getAttribute("data-tone")).toBe("warning");
    expect(host.querySelector('[data-state="indexed"]')?.textContent).toBe("来源未知");
    expect(host.querySelector('[data-state="indexed"]')?.getAttribute("data-tone")).toBe("muted");
  });

  it("shows provenance in table and ignores missing local snapshot paths", async () => {
    const local: LocalCodebase[] = [
      { path: "D:\\Work\\partial", exists: true, status: "incomplete", incomplete: true, chunks: 64, files: 1, last_updated: "" },
      { path: "D:\\Work\\recovered", exists: true, status: "indexed", recovered: true, chunks: 128, files: 128, last_updated: "" },
      { path: "D:\\Work\\completed", exists: true, status: "indexed", completed_here: true, chunks: 128, files: 3, completed_at: "2026-12-08T00:00:00Z", last_updated: "" },
      { path: "D:\\OtherDevice\\missing", exists: false, status: "indexed", chunks: 128, files: 128, last_updated: "" },
    ];
    await render(createElement(CodebasesPage, { dashboard: null, preview: false, refresh: vi.fn(), refreshing: false, localCodebases: local }));
    expect(host.textContent).toContain("未完成");
    expect(host.textContent).toContain("来源未知");
    expect(host.textContent).toContain("本机构建完成");
    expect(host.querySelectorAll(".local-codebase-badge")).toHaveLength(3);
    expect(host.textContent).not.toContain("OtherDevice");
  });
});

it("switches log source to indexer stderr", async () => {
  const bridge = createMockClientBridge(new URLSearchParams());
  const indexLogs = vi.spyOn(bridge, "IndexLogs");
  await render(createElement(LogsPage, { bridge, notify: vi.fn() }));
  const select = host.querySelector<HTMLSelectElement>('select[aria-label="日志来源"]')!;
  await act(() => { select.value = "index"; select.dispatchEvent(new Event("change", { bubbles: true })); });
  expect(indexLogs).toHaveBeenCalled();
  expect(host.querySelector(".log-viewport")?.textContent).toContain("MILVUS_TOKEN=[redacted]");
  expect(host.querySelector(".log-source")?.textContent).toBe("mcp-index");
});
