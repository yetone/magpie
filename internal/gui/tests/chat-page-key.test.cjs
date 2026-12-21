// Run with Node's test runner and Playwright on the module path; see README.md.
// The gateway's chat page asks for no key on this computer (canlee886 on
// X: magpie's gateway key is fixed, yet the page's Settings › Data said
// "Enter an API Key to get started"). Opened at a loopback address,
// magpie.js gives it magpie's own key on every load, a key typed before
// included, and Settings › Data has no API key cell, nor a line left
// where it was. Opened at another computer's address, the page still
// stores no key, shows the cell and asks for the key before it sends.
// Both engines, wide and narrow, in each language magpie has (the page
// picks its own zh-CN or en-US from the browser's). The page is served
// as the gateway serves it: the release's files from the embedded zip,
// its API origin replaced, magpie.js loaded before its script, under the
// gateway's CSP.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const dir = path.join(__dirname, "..", "..", "gateway", "chatpage");
// SCRIPT is the path chatpage.go serves magpie.js at (chatPageScript).
const SCRIPT = /\bchatPageScript = "([^"]+)"/.exec(fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8"))[1];
const MAIN = "static/js/main.9820cd3a.js";
const KEY = "chat-demo:api-key";
const OWN = "magpie-deepseek-chat";

// unzip is the zip's files by name (stored or deflated entries).
function unzip(buf) {
  let end = buf.length - 22;
  while (end >= 0 && buf.readUInt32LE(end) !== 0x06054b50) end--;
  assert(end >= 0, "the chat page's zip has no end record");
  const count = buf.readUInt16LE(end + 10);
  let at = buf.readUInt32LE(end + 16);
  const files = new Map();
  for (let i = 0; i < count; i++) {
    assert.equal(buf.readUInt32LE(at), 0x02014b50);
    const method = buf.readUInt16LE(at + 10), size = buf.readUInt32LE(at + 20);
    const nameLen = buf.readUInt16LE(at + 28), extraLen = buf.readUInt16LE(at + 30), commentLen = buf.readUInt16LE(at + 32);
    const local = buf.readUInt32LE(at + 42);
    const name = buf.toString("utf8", at + 46, at + 46 + nameLen);
    at += 46 + nameLen + extraLen + commentLen;
    if (name.endsWith("/")) continue;
    const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28);
    const data = buf.subarray(start, start + size);
    files.set(path.posix.normalize(name), method === 8 ? zlib.inflateRawSync(data) : Buffer.from(data));
  }
  return files;
}

// chatPageFiles as internal/gateway/chatpage.go makes them.
function pageFiles() {
  const zip = fs.readdirSync(dir).find((n) => /^chat-demo-v.*\.zip$/.test(n));
  const files = unzip(fs.readFileSync(path.join(dir, zip)));
  const main = files.get(MAIN).toString("utf8");
  const origin = `let m="https://api.deepseek.com"`;
  assert.equal(main.split(origin).length, 2, "the page's script names its API origin once");
  files.set(MAIN, Buffer.from(main.replace(origin, `let m=location.origin+"/deepseek-chat"`)));
  const index = files.get("index.html").toString("utf8");
  const tag = `<script defer src="${MAIN}`;
  assert(index.includes(tag));
  files.set("index.html", Buffer.from(index.replace(tag, `<script defer src="${SCRIPT}"></script>${tag}`)));
  files.set(SCRIPT, fs.readFileSync(path.join(dir, "magpie.js")));
  files.set("favicon.svg", fs.readFileSync(path.join(dir, "favicon.svg")));
  return files;
}

const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".svg": "image/svg+xml", ".png": "image/png" };
// the CSP the gateway serves the page's files with (chatPageCSP)
const CSP = /const chatPageCSP = "([^"]+)"/.exec(fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8"))[1];

function reply(text) {
  const ev = (type, data) => `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`;
  return ev("message_start", { message: { id: "msg_1", type: "message", role: "assistant", model: "deep/deepseek-flash", content: [], stop_reason: null, usage: { input_tokens: 3, output_tokens: 0 } } }) +
    ev("content_block_start", { index: 0, content_block: { type: "text", text: "" } }) +
    ev("content_block_delta", { index: 0, delta: { type: "text_delta", text } }) +
    ev("content_block_stop", { index: 0 }) +
    ev("message_delta", { delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 2 } }) +
    ev("message_stop", {});
}

const files = pageFiles();
const LOCAL = "http://127.0.0.1:3999";
// the gateway shared, opened from another computer
const LAN = "http://192.168.1.20:3999";

// sent records each call's key: Authorization's bearer or x-api-key.
function server(origin, sent) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.origin !== origin) return route.abort();
    const rest = url.pathname.replace(/^\/deepseek-chat\//, "");
    const h = req.headers();
    const key = (h.authorization || "").replace(/^Bearer /, "") || h["x-api-key"] || "";
    if (rest === "models") {
      sent.push(["models", key]);
      return route.fulfill({ json: { object: "list", data: [{ id: "deep/deepseek-flash", object: "model", display_name: "DeepSeek Flash" }], default: "deep/deepseek-flash" } });
    }
    if (rest === "anthropic/v1/messages" && req.method() === "POST") {
      sent.push(["messages", key]);
      return route.fulfill({ status: 200, headers: { "Content-Type": "text/event-stream" }, body: reply("Hello there.") });
    }
    const name = rest === "" ? "index.html" : rest;
    if (req.method() === "GET" && files.has(name)) {
      return route.fulfill({ status: 200, headers: { "Content-Type": TYPES[path.extname(name)] || "application/octet-stream", "Content-Security-Policy": CSP }, body: files.get(name) });
    }
    return route.fulfill({ status: 404, json: { type: "error", error: { type: "not_found_error", message: "not found" } } });
  };
}

// each language magpie has, and the page's words for it: its own zh-CN
// for a Chinese browser, en-US for any other
const LOCALES = ["en-US", "zh-CN", "zh-TW", "ja-JP", "de-DE"];
const words = (locale) => locale.startsWith("zh")
  ? { settings: "设置", data: "数据管理", ask: "输入 API Key 开始使用", import: "导入历史对话", sider: "打开边栏" }
  : { settings: "Settings", data: "Data", ask: "Enter an API Key to get started", import: "Import chat history", sider: "Open sidebar" };

async function open(t, engine, locale, width, origin, name) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, locale, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fsp.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${locale}-${width}-${name}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (/Content.Security.Policy|Refused to/i.test(m.text())) errors.push(m.text()); });
  const sent = [];
  await page.route("**/*", server(origin, sent));
  await page.goto(`${origin}/deepseek-chat/`);
  return { page, errors, sent };
}

// openData opens the page's Settings on its Data tab, from the sidebar's
// Settings (the narrow page keeps its sidebar behind a button).
async function openData(page, w) {
  const entry = page.getByText(w.settings, { exact: true }).first();
  if (!(await entry.isVisible())) await page.getByRole("button", { name: w.sider }).first().click();
  await entry.click();
  const dialog = page.locator("[class*='dialog-_85c1b']");
  await dialog.waitFor();
  await dialog.getByRole("tab", { name: w.data }).click();
  await dialog.getByText(w.import, { exact: true }).waitFor();
  return dialog;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const locale of LOCALES) {
    for (const width of [1100, 420]) {
      test(`${engine} ${locale} ${width}: on this computer the chat page asks for no key`, async (t) => {
        const w = words(locale);
        const { page, errors, sent } = await open(t, engine, locale, width, LOCAL, "chat-page-key");
        const input = page.locator("textarea").first();
        await input.waitFor();
        assert.equal(await page.evaluate((k) => localStorage.getItem(k), KEY), OWN, "magpie's own key is stored");
        await input.fill("Say hello");
        await input.press("Enter");
        await page.getByText("Hello there.").waitFor();
        assert(sent.some(([what]) => what === "messages"), "the message went out");
        for (const [what, key] of sent) assert.equal(key, OWN, `${what} went with magpie's own key`);

        const dialog = await openData(page, w);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${locale}-${width}-chat-page-key-data.png`) });
        assert(!(await dialog.getByText(w.ask, { exact: true }).isVisible()), "Settings › Data asks for no key");
        const cells = await dialog.locator(".cell-_85c1b").evaluateAll((cs) => cs.filter((c) => getComputedStyle(c).display !== "none")
          .map((c) => ({ key: !!c.querySelector(".apiKey-_85c1b"), line: getComputedStyle(c).boxShadow })));
        assert(cells.length >= 3, `the other cells stay: ${JSON.stringify(cells)}`);
        assert(!cells.some((c) => c.key), "no API key cell is shown");
        assert.equal(cells[0].line, "none", "no line is left above the first cell");
        assert.notEqual(cells[1].line, "none", "the cells after it keep their lines");

        // a key typed before (canlee886 typed "magpie"; one could be a
        // gateway key since disabled) gives way to magpie's on the next load
        await page.evaluate((k) => localStorage.setItem(k, "sk-magpie-disabled"), KEY);
        sent.length = 0;
        await page.reload();
        await page.locator("textarea").first().waitFor();
        assert.equal(await page.evaluate((k) => localStorage.getItem(k), KEY), OWN, "a key typed before is replaced");
        for (let i = 0; i < 100 && !sent.length; i++) await page.waitForTimeout(20);
        assert.deepEqual(sent, [["models", OWN]], "the model picker reads the models with magpie's key");
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${locale}: from another computer the chat page still asks for a key`, async (t) => {
      const w = words(locale);
      const { page, errors, sent } = await open(t, engine, locale, 1100, LAN, "chat-page-key-lan");
      const input = page.locator("textarea").first();
      await input.waitFor();
      assert.equal(await page.evaluate((k) => localStorage.getItem(k), KEY), null, "no key is stored for another computer");
      await input.fill("Say hello");
      await input.press("Enter");
      // the page opens Settings › Data to ask for the key before it sends
      const dialog = page.locator("[class*='dialog-_85c1b']");
      await dialog.waitFor();
      await dialog.getByText(w.ask, { exact: true }).waitFor();
      assert(await dialog.locator(".apiKey-_85c1b input").isVisible(), "the key's field is shown");
      const line = await dialog.locator(".cell-_85c1b").evaluateAll((cs) => cs.map((c) => getComputedStyle(c).boxShadow));
      assert.notEqual(line[1], "none", "the cell after the key's keeps its line");
      assert.deepEqual(sent, [], "nothing went out without a key");

      // the gateway key typed (GeorgeGogoC on X opened the page from
      // another computer): the model picker reads the models with it
      await dialog.locator(".apiKey-_85c1b input").fill("sk-magpie-lan");
      await dialog.locator(".apiKey-_85c1b .confirm-_85c1b").click();
      await page.locator("#magpie-model .mm-btn").waitFor();
      assert.deepEqual(sent[0], ["models", "sk-magpie-lan"], "the model picker reads the models with the typed key");
      assert.deepEqual(errors, []);
    });
  }
}
