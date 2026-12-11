import { request } from "node:http";
import { mkdir, writeFile } from "node:fs/promises";
import { fileURLToPath } from "node:url";
import { setTimeout as wait } from "node:timers/promises";

const broker = (process.env.ICONTEXT_EDGE_BROKER || "http://127.0.0.1:47219").replace(/\/$/, "");
const base = process.argv[2] || "http://127.0.0.1:4184/client/client.html";
const output = fileURLToPath(new URL("../../docs/screens/", import.meta.url));
const reliability = process.argv.includes("--reliability");

function json(url, method = "GET") {
  return new Promise((resolve, reject) => {
    const call = request(url, { method, agent: false, timeout: 5000 }, response => {
      const buffers = [];
      response.on("data", data => buffers.push(data));
      response.on("end", () => {
        if (response.statusCode < 200 || response.statusCode >= 300) { reject(new Error("HTTP " + response.statusCode)); return; }
        try { resolve(JSON.parse(Buffer.concat(buffers).toString("utf8") || "{}")); } catch (error) { reject(error); }
      });
    });
    call.on("timeout", () => call.destroy(new Error("Local endpoint timed out")));
    call.on("error", reject);
    call.end();
  });
}

async function connect(port) {
  const pages = await json("http://127.0.0.1:" + port + "/json/list");
  const target = pages.find(page => page.type === "page");
  if (!target) throw new Error("Borrowed Edge has no page target");
  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => { socket.addEventListener("open", resolve, { once: true }); socket.addEventListener("error", reject, { once: true }); });
  const pending = new Map();
  const errors = [];
  let nextID = 0;
  socket.addEventListener("message", event => {
    const value = JSON.parse(event.data);
    if (value.method === "Runtime.exceptionThrown") errors.push(value.params.exceptionDetails.exception?.description || value.params.exceptionDetails.text);
    if (value.method === "Runtime.consoleAPICalled" && value.params.type === "error") errors.push(value.params.args.map(arg => arg.value || arg.description).join(" "));
    const call = pending.get(value.id);
    if (!call) return;
    pending.delete(value.id); clearTimeout(call.timer);
    if (value.error) call.reject(new Error(value.error.message)); else call.resolve(value.result);
  });
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++nextID;
    const timer = setTimeout(() => { pending.delete(id); reject(new Error("CDP timed out: " + method)); }, 10000);
    pending.set(id, { resolve, reject, timer });
    socket.send(JSON.stringify({ id, method, params }));
  });
  const evaluate = async (fn, ...args) => {
    const result = await send("Runtime.evaluate", { expression: "(" + fn.toString() + ")(..." + JSON.stringify(args) + ")", awaitPromise: true, returnByValue: true });
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  };
  const until = async (fn, ...args) => {
    const predicate = new Function("...args", "return Boolean((" + fn.toString() + ")(...args));");
    for (let attempt = 0; attempt < 100; attempt++) {
      if (errors.length) throw new Error(errors.join("\n"));
      if (await evaluate(predicate, ...args)) return;
      await wait(75);
    }
    throw new Error("UI condition timed out: " + fn.toString() + "\n" + await evaluate(() => document.body.innerText));
  };
  const key = async (key, code, windowsVirtualKeyCode) => {
    await send("Input.dispatchKeyEvent", { type: "keyDown", key, code, windowsVirtualKeyCode });
    await send("Input.dispatchKeyEvent", { type: "keyUp", key, code, windowsVirtualKeyCode });
  };
  const typePath = async path => {
    await evaluate(() => { const input = document.querySelector('input[aria-label="文件夹路径"]'); input.focus(); input.select(); });
    await send("Input.insertText", { text: path });
    await key("Enter", "Enter", 13);
  };
  const capture = async name => {
    await evaluate(() => document.fonts.ready.then(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))));
    await wait(150);
    const screenshot = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false, fromSurface: true });
    await writeFile(output + name + ".png", Buffer.from(screenshot.data, "base64"));
    const diagnostics = await evaluate(() => {
      const dialog = document.querySelector(".folder-picker-dialog");
      const list = document.querySelector(".picker-list-scroll");
      const box = dialog?.getBoundingClientRect();
      const luminance = color => {
        const channels = color.match(/[\d.]+/g).slice(0, 3).map(value => { const channel = Number(value) / 255; return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4; });
        return channels[0] * 0.2126 + channels[1] * 0.7152 + channels[2] * 0.0722;
      };
      const background = dialog ? luminance(getComputedStyle(dialog).backgroundColor) : 0;
      const failure = document.querySelector(".index-result-message");
      const failureForeground = failure ? luminance(getComputedStyle(failure).color) : 0;
      const failureBackground = failure ? luminance(getComputedStyle(failure.closest(".index-progress-card")).backgroundColor) : 0;
      return {
        viewport: [innerWidth, innerHeight],
        dialog: box ? [box.x, box.y, box.width, box.height] : null,
        failureContrast: failure ? Number(((Math.max(failureForeground, failureBackground) + 0.05) / (Math.min(failureForeground, failureBackground) + 0.05)).toFixed(2)) : null,
        list: list ? [list.clientWidth, list.scrollWidth, list.clientHeight, list.scrollHeight] : null,
        stateMarks: Array.from(document.querySelectorAll(".folder-state")).map(node => {
          const box = node.getBoundingClientRect();
          const boundary = list?.getBoundingClientRect();
          const foreground = luminance(getComputedStyle(node).color);
          return { state: node.dataset.state, tone: node.dataset.tone, contrast: Number(((Math.max(foreground, background) + 0.05) / (Math.min(foreground, background) + 0.05)).toFixed(2)), visible: !boundary || box.top >= boundary.top && box.bottom <= boundary.bottom };
        }),
      };
    });
    if (reliability && !diagnostics.dialog && diagnostics.failureContrast < 4.5) throw new Error("Failure details contrast is below 4.5:1");
    if (diagnostics.dialog) {
      const [x, y, width, height] = diagnostics.dialog;
      if (x < 0 || y < 0 || x + width > diagnostics.viewport[0] || y + height > diagnostics.viewport[1]) throw new Error("Picker exceeds viewport");
      if (diagnostics.list && diagnostics.list[1] > diagnostics.list[0]) throw new Error("Folder list overflows horizontally");
      if (diagnostics.stateMarks.some(mark => !mark.visible)) throw new Error("Folder state clipped in screenshot");
      if (diagnostics.list) {
        const states = new Set(diagnostics.stateMarks.map(mark => mark.state));
        const required = ["none", "indexed", "indexing", "queued", reliability ? "incomplete" : "failed", "contains_indexed"];
        if (required.some(state => !states.has(state)) || !diagnostics.stateMarks.some(mark => mark.state === "indexed" && mark.tone === "muted")) throw new Error("Required folder states missing from screenshot");
      }
    }
    console.log(JSON.stringify({ screenshot: name + ".png", ...diagnostics }));
  };
  return { send, evaluate, until, key, typePath, capture, errors, close: () => { for (const call of pending.values()) { clearTimeout(call.timer); call.reject(new Error("Browser closed")); } socket.close(); } };
}

async function reviewReliability(theme, browser) {
  const { evaluate, until, capture } = browser;
  await evaluate(() => document.querySelector('.index-result[data-result="failed"] button').click());
  await until(() => document.querySelector('.index-result[data-result="failed"] button')?.getAttribute("aria-expanded") === "true" && document.querySelector(".index-stderr")?.textContent.includes("MILVUS_TOKEN=[redacted]"));
  await capture("client-index-failure-details-" + theme);
  await evaluate(() => Array.from(document.querySelectorAll("button")).find(button => button.textContent === "添加代码库").click());
  await until(() => document.querySelector(".picker-folder-table") && !document.querySelector(".picker-skeleton"));
  const states = await evaluate(() => Array.from(document.querySelectorAll(".folder-state")).map(node => ({ text: node.textContent, tone: node.dataset.tone })));
  if (!states.some(state => state.text === "未完成" && state.tone === "warning") || !states.some(state => state.text === "来源未知" && state.tone === "muted")) throw new Error("Reliability picker states missing");
  await capture("client-folder-picker-reliability-" + theme);
  if (browser.errors.length) throw new Error(browser.errors.join("\n"));
  console.log(JSON.stringify({ theme, interactions: "passed", checks: ["expanded redacted failure details", "incomplete warning", "unknown provenance"] }));
}

async function review(theme, browser) {
  const { send, evaluate, until, key, typePath, capture } = browser;
  await send("Page.enable"); await send("Runtime.enable");
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  await send("Emulation.setDeviceMetricsOverride", { width: 1180, height: 760, deviceScaleFactor: 1, mobile: false });
  await send("Page.navigate", { url: base + "?mock=1&page=codebases&theme=" + theme + (reliability ? "&reliability=1" : "") });
  await until(() => document.querySelector(".index-queue-grid") && !document.querySelector(".fui-Skeleton"));
  await send("Page.bringToFront");
  if (reliability) return reviewReliability(theme, browser);
  await capture("client-codebases-queue-" + theme);
  await evaluate(() => Array.from(document.querySelectorAll("button")).find(button => button.textContent === "添加代码库").click());
  await until(() => document.querySelector(".picker-folder-table") && !document.querySelector(".picker-skeleton"));
  await evaluate(() => document.querySelector('.picker-filter-row input[type="checkbox"]').click());
  await until(() => document.querySelector('[data-hidden="true"]'));
  await evaluate(() => Array.from(document.querySelectorAll("[data-folder-row]")).find(row => row.dataset.path.endsWith("\\api-service")).focus());
  await key(" ", "Space", 32);
  await until(() => document.querySelectorAll(".picker-selected-tags .fui-Tag").length === 1);
  await evaluate(() => Array.from(document.querySelectorAll("[data-folder-row]")).find(row => row.dataset.path.endsWith("\\playground")).querySelector("input").click());
  await evaluate(() => Array.from(document.querySelectorAll("[data-folder-row]")).find(row => row.dataset.path.endsWith("\\playground")).dispatchEvent(new MouseEvent("dblclick", { bubbles: true })));
  await until(() => document.querySelector('input[aria-label="文件夹路径"]').value === "D:\\Work\\playground" && !document.querySelector(".picker-skeleton"));
  await evaluate(() => Array.from(document.querySelectorAll("[data-folder-row]")).find(row => row.dataset.path.endsWith("\\examples")).focus());
  await key("Enter", "Enter", 13);
  await until(() => document.querySelector('input[aria-label="文件夹路径"]').value.endsWith("\\examples") && !document.querySelector(".picker-skeleton"));
  await evaluate(() => document.querySelector("[data-folder-row] input").click());
  await until(() => document.querySelector('.picker-list-footer [role="status"]')?.textContent.includes("父级或子级"));
  await evaluate(() => document.querySelector("[data-folder-row]").focus());
  await key("Backspace", "Backspace", 8);
  await until(() => document.querySelector('input[aria-label="文件夹路径"]').value === "D:\\Work\\playground" && !document.querySelector(".picker-skeleton"));
  await evaluate(() => document.querySelector("[data-folder-row]").focus());
  await key("Backspace", "Backspace", 8);
  await until(() => document.querySelector('input[aria-label="文件夹路径"]').value === "D:\\Work" && !document.querySelector(".picker-skeleton"));
  await evaluate(() => document.querySelector('.picker-force input[type="checkbox"]').click());
  await until(() => document.querySelectorAll(".picker-selected-tags .fui-Tag").length === 2);
  await capture("client-folder-picker-" + theme);
  await evaluate(() => Array.from(document.querySelectorAll(".picker-locations button")).find(button => button.textContent === "此电脑").click());
  await until(() => document.querySelectorAll("[data-drive-row]").length === 3);
  const rootsDisabled = await evaluate(() => Array.from(document.querySelectorAll("[data-drive-row] input")).every(input => input.disabled));
  if (!rootsDisabled) throw new Error("Drive roots were selectable");
  await capture("client-folder-picker-computer-" + theme);
  await typePath("D:\\Work");
  await until(() => document.querySelector(".picker-folder-table") && !document.querySelector(".picker-skeleton"));
  await send("Emulation.setDeviceMetricsOverride", { width: 960, height: 640, deviceScaleFactor: 1, mobile: false });
  await capture("client-folder-picker-960x640-" + theme);
  await typePath("D:\\missing");
  await until(() => document.querySelector("#picker-navigation-error")?.textContent.includes("不存在"));
  await evaluate(() => document.querySelector('button[aria-label="关闭文件夹选择"]').click());
  await until(() => !document.querySelector(".folder-picker-dialog"));
  await evaluate(() => document.querySelector('button[aria-label="重新索引 api-service"]').click());
  await until(() => document.querySelector(".index-dialog-path"));
  const rowDialog = await evaluate(() => Boolean(document.querySelector(".index-dialog .fui-Switch input").checked && !document.querySelector(".folder-picker-dialog")));
  if (!rowDialog) throw new Error("Row rebuild lost its single-folder confirmation");
  await evaluate(() => Array.from(document.querySelectorAll(".index-dialog button")).find(button => button.textContent === "取消").click());
  await until(() => !document.querySelector(".index-dialog-path"));
  await evaluate(() => document.querySelector('button[aria-label^="移除等待项"]').click());
  await until(() => document.querySelectorAll('section[aria-label="等待队列"] .index-queue-item').length === 1);
  await evaluate(() => Array.from(document.querySelectorAll(".index-cancel-actions button")).find(button => button.textContent === "取消当前").click());
  await until(() => Array.from(document.querySelectorAll('[role="dialog"]')).some(dialog => dialog.textContent.includes("队列中的其他项目会继续处理")));
  await evaluate(() => Array.from(document.querySelectorAll('[role="dialog"] button')).find(button => button.textContent === "继续索引").click());
  await evaluate(() => Array.from(document.querySelectorAll(".index-cancel-actions button")).find(button => button.textContent === "全部取消").click());
  await until(() => Array.from(document.querySelectorAll('[role="dialog"]')).some(dialog => dialog.textContent.includes("取消全部索引？")));
  await evaluate(() => Array.from(document.querySelectorAll('[role="dialog"] button')).find(button => button.textContent === "全部取消").click());
  await until(() => document.querySelector('.index-progress-card[data-state="canceled"]'));
  await evaluate(() => Array.from(document.querySelectorAll("button")).find(button => button.textContent === "添加代码库").click());
  await until(() => document.querySelector('input[aria-label="文件夹路径"]')?.value === "D:\\Work" && !document.querySelector(".picker-skeleton"));
  await typePath("D:\\Archive");
  await until(() => document.querySelectorAll("[data-folder-row]").length === 2000 && document.querySelector(".picker-truncated"));
  await evaluate(() => document.querySelector('input[aria-label="筛选当前文件夹"]').focus());
  await send("Input.insertText", { text: "project-0001" });
  await until(() => document.querySelectorAll("[data-folder-row]").length === 1);
  await typePath("C:\\Users\\Demo\\Desktop");
  await until(() => document.querySelector(".picker-empty")?.textContent.includes("没有可显示"));
  await typePath("C:\\Users\\Demo\\Restricted");
  await until(() => document.querySelector("#picker-navigation-error")?.textContent.includes("权限") && document.querySelector(".picker-empty")?.textContent.includes("无法读取"));
  await typePath("C:\\Users");
  await until(() => Array.from(document.querySelectorAll("[data-folder-row]")).some(row => row.dataset.path.endsWith("\\Demo") && row.querySelector("input").disabled));
  if (browser.errors.length) throw new Error(browser.errors.join("\n"));
  console.log(JSON.stringify({ theme, interactions: "passed", checks: ["Space", "Enter", "Backspace", "cross-location selection", "nested replacement", "hidden folders", "drive roots", "last folder", "invalid path", "row rebuild", "queue removal", "cancel confirmations", "truncation", "filter", "empty folder", "permission error", "profile root"] }));
}

await mkdir(output, { recursive: true });
for (const theme of ["light", "dark"]) {
  let instance;
  let browser;
  try {
    try { instance = await json(broker + "/launch", "POST"); }
    catch (error) { console.log(JSON.stringify({ skipped: true, reason: "Edge broker unavailable: " + error.message })); break; }
    if (!instance.id || !instance.port) throw new Error("Edge broker returned an invalid launch response");
    browser = await connect(instance.port);
    await review(theme, browser);
  } finally {
    browser?.close();
    if (instance?.id) await json(broker + "/close?id=" + encodeURIComponent(instance.id), "POST");
  }
}
