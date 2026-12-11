import { readFile, writeFile } from "node:fs/promises";
import { setTimeout as wait } from "node:timers/promises";
import { resolve } from "node:path";

const [profile, url, output] = process.argv.slice(2);
if (!profile || !url || !output || !process.argv.includes("--attach")) {
  throw new Error("Usage: node edge-capture.mjs BROKER_PROFILE URL OUTPUT --attach; borrow Edge from the external broker first");
}
const pending = new Map();
let socket;
let nextID = 0;
const exceptions = [];

function send(method, params = {}) {
  const id = ++nextID;
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => { pending.delete(id); reject(new Error("CDP timed out: " + method)); }, 10000);
    pending.set(id, { resolve, reject, timer });
    socket.send(JSON.stringify({ id, method, params }));
  });
}

async function evaluate(expression) {
  const value = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true });
  if (value.exceptionDetails) throw new Error(value.exceptionDetails.exception?.description ?? value.exceptionDetails.text);
  return value.result.value;
}

try {
  let port;
  for (let attempt = 0; attempt < 80; attempt++) {
    try { port = Number((await readFile(resolve(profile, "DevToolsActivePort"), "utf8")).split("\n")[0]); break; }
    catch { await wait(100); }
  }
  if (!port) throw new Error("Borrowed Edge did not open its local debugging port");
  const pages = await fetch("http://127.0.0.1:" + port + "/json/list").then(response => response.json());
  const target = pages.find(page => page.type === "page");
  socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => { socket.addEventListener("open", resolve, { once: true }); socket.addEventListener("error", reject, { once: true }); });
  socket.addEventListener("message", event => {
    const message = JSON.parse(event.data);
    if (message.method === "Runtime.exceptionThrown") exceptions.push(message.params.exceptionDetails.exception?.description ?? message.params.exceptionDetails.text);
    const request = pending.get(message.id);
    if (!request) return;
    pending.delete(message.id); clearTimeout(request.timer);
    if (message.error) request.reject(new Error(message.error.message)); else request.resolve(message.result);
  });
  await send("Page.enable"); await send("Runtime.enable");
  await send("Emulation.setDeviceMetricsOverride", { width: 1180, height: 760, deviceScaleFactor: 1, mobile: false });
  await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-motion", value: "reduce" }] });
  await send("Page.navigate", { url });
  let ready = false;
  for (let attempt = 0; attempt < 100; attempt++) {
    ready = await evaluate("Boolean(document.querySelector('.server-page h1, .client-page h1, .welcome-page h1') && !document.querySelector('.fui-Skeleton'))");
    if (ready) break;
    if (exceptions.length) throw new Error(exceptions.join("\n"));
    await wait(100);
  }
  if (!ready) throw new Error("App page did not become ready: " + await evaluate("document.body.innerText"));
  await evaluate("document.fonts.ready.then(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))");
  if (process.argv.includes("--index-dialog")) {
    await evaluate("Array.from(document.querySelectorAll('button')).find(button => button.textContent === '添加代码库').click()");
    let dialogReady = false;
    for (let attempt = 0; attempt < 80; attempt++) {
      dialogReady = await evaluate("Boolean(document.querySelector('.folder-picker-dialog') && !document.querySelector('.picker-skeleton'))");
      if (dialogReady) break;
      await wait(100);
    }
    if (!dialogReady) throw new Error("Index dialog did not open");
  }
  if (process.argv.includes("--auto-repair")) {
    const repair = await evaluate("(() => { const notice=document.querySelector('.auto-repair-notice'); const actions=Array.from(notice?.querySelectorAll('button') ?? []).map(button=>button.textContent); return { text:notice?.textContent, aboveProgress:notice?.nextElementSibling?.classList.contains('index-progress-card'), actions, queue:document.querySelectorAll('section[aria-label=等待队列] .auto-repair-tag').length, recent:document.querySelectorAll('section[aria-label=最近完成] .auto-repair-tag').length }; })()");
    if (!repair.text?.includes("正在自动重建 2 个无法确认完整性的索引") || !repair.aboveProgress || !repair.actions.includes("暂停") || !repair.actions.includes("全部取消") || repair.queue < 1 || repair.recent < 1) throw new Error("Automatic repair UI incomplete: " + JSON.stringify(repair));
    const table = await evaluate("(() => { const viewport=document.querySelector('.table-scroll')?.getBoundingClientRect(); const row=document.querySelector('.data-table tbody tr')?.getBoundingClientRect(); return { height:viewport?.height, bottom:viewport?.bottom, rowBottom:row?.bottom, firstRowVisible:Boolean(viewport && row && row.bottom<=viewport.bottom+1 && viewport.bottom<=innerHeight) }; })()");
    if (!table.firstRowVisible) throw new Error("Automatic repair hides codebase rows: " + JSON.stringify(table));
  }
  if (process.argv.includes("--repair-setting")) {
    const setting = await evaluate("(() => { const input=document.querySelector('input[aria-label=自动修复可疑索引]'); const box=input?.closest('.auto-repair-settings')?.getBoundingClientRect(); return { checked:input?.checked, visible:box && box.top>=0 && box.bottom<=innerHeight }; })()");
    if (!setting.checked || !setting.visible) throw new Error("Automatic repair setting missing or outside viewport");
  }
  if (process.argv.includes("--update-ready")) {
    const update = await evaluate("(() => { const about=document.querySelector('.client-about'); const rect=about?.getBoundingClientRect(); const hint=document.querySelector('.nav-update-hint'); return { state:about?.querySelector('.update-status-row')?.dataset.state, automatic:about?.querySelector('input[aria-label=自动更新]')?.checked, install:Array.from(about?.querySelectorAll('button') ?? []).some(button=>button.textContent==='立即更新'), visible:rect && rect.top>=0 && rect.bottom<=innerHeight, hint:hint?.textContent }; })()");
    if (update.state !== "ready" || !update.automatic || !update.install || !update.visible || !update.hint?.includes("更新就绪")) throw new Error("Ready update UI incomplete: " + JSON.stringify(update));
  }
  if (process.argv.includes("--update-success")) {
    const message = await evaluate("(() => { const bar=document.querySelector('.updated-build-message'); const rect=bar?.getBoundingClientRect(); return { text:bar?.textContent, dismiss:Boolean(bar?.querySelector('button[aria-label=关闭更新提示]')), visible:rect && rect.top>=0 && rect.bottom<=innerHeight }; })()");
    if (!message.text?.includes("已更新到构建 2026-12-08 04:40") || !message.dismiss || !message.visible) throw new Error("Post-update notice missing: " + JSON.stringify(message));
  }
  if (process.argv.includes("--client-builds")) {
    const builds = await evaluate("Array.from(document.querySelectorAll('.client-build-cell')).map(cell=>cell.textContent)");
    if (!builds.some(text=>text.includes('可更新')) || !builds.some(text=>text.includes('最新')) || !builds.some(text=>text.includes('未知'))) throw new Error("Client build states missing: " + JSON.stringify(builds));
  }
  await send("Page.bringToFront");
  await wait(250);
  const diagnostics = await evaluate("({ title: document.querySelector('h1').innerText, theme: document.documentElement.dataset.theme, viewport: [innerWidth,innerHeight], content: (() => { const e=document.querySelector('.page-content, .welcome-content'); return [e.clientHeight,e.scrollHeight,e.clientWidth,e.scrollWidth]; })(), cards: document.querySelectorAll('.surface').length, body: getComputedStyle(document.body).backgroundColor })");
  const screenshot = await send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false, fromSurface: true });
  await writeFile(output, Buffer.from(screenshot.data, "base64"));
  console.log(JSON.stringify({ output, ...diagnostics, exceptions }));
  if (exceptions.length) throw new Error(exceptions.join("\n"));
} finally {
  if (socket?.readyState === WebSocket.OPEN) {
    socket.close();
  }
  for (const request of pending.values()) { clearTimeout(request.timer); request.reject(new Error("Browser closed")); }
}
