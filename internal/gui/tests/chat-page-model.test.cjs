// Run with Node's test runner and Playwright on the module path; see README.md.
// A reply on the gateway's chat page says which model wrote it
// (toastiety on Discord: "how do I know what model it's using????"). The
// page keeps DeepSeek's deepseek-flash on every reply and shows none;
// served by magpie it keeps the model magpie's message_start names, and
// its name, as the model picker has it, ends the reply's actions. A
// reply from before names no model, since nobody knows which one wrote
// it. Picked in the picker, the next reply names the new model and the
// one before keeps its own, after a reload too. Both engines, wide and
// narrow, in each language magpie has. The page is served as the gateway
// serves it: the release's files from the embedded zip, its API origin
// replaced, chatpage.go's reply edits made, magpie.js loaded before its
// script, under the gateway's CSP.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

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

const dir = path.join(__dirname, "..", "..", "gateway", "chatpage");
// SCRIPT is the path chatpage.go serves magpie.js at (chatPageScript).
const SCRIPT = /\bchatPageScript = "([^"]+)"/.exec(fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8"))[1];
const MAIN = "static/js/main.9820cd3a.js";
const GO = fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8");
// goConst is a backquoted string constant of chatpage.go's, null when it
// has none (the code before replies named their model).
const goConst = (name) => (new RegExp("\\b" + name + "\\s*=\\s*`([^`]*)`").exec(GO) || [])[1] ?? null;

// chatPageFiles as internal/gateway/chatpage.go makes them, with the
// edits that name a reply's model.
function pageFiles() {
  const zip = fs.readdirSync(dir).find((n) => /^chat-demo-v.*\.zip$/.test(n));
  const files = unzip(fs.readFileSync(path.join(dir, zip)));
  let main = files.get(MAIN).toString("utf8");
  const edits = [[`let m="https://api.deepseek.com"`, `let m=location.origin+"/deepseek-chat"`]];
  for (const [from, to] of [["chatStartFrom", "chatStartTo"], ["chatByFrom", "chatByTo"]]) {
    if (goConst(from) !== null) edits.push([goConst(from), goConst(to)]);
  }
  for (const [from, to] of edits) {
    assert.equal(main.split(from).length, 2, `the page's script has ${from} once`);
    main = main.replace(from, () => to);
  }
  files.set(MAIN, Buffer.from(main));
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
const CSP = /const chatPageCSP = "([^"]+)"/.exec(GO)[1];

// a reply as chatTurn streams it: message_start names the model that
// answers (no model: a reply as the page's own API gave it)
function reply(model, text) {
  const ev = (type, data) => `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`;
  const message = { id: "msg_" + text.length, type: "message", role: "assistant", content: [], stop_reason: null, usage: { input_tokens: 3, output_tokens: 0 } };
  if (model) message.model = model;
  return ev("message_start", { message }) +
    ev("content_block_start", { index: 0, content_block: { type: "text", text: "" } }) +
    ev("content_block_delta", { index: 0, delta: { type: "text_delta", text } }) +
    ev("content_block_stop", { index: 0 }) +
    ev("message_delta", { delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 2 } }) +
    ev("message_stop", {});
}

const files = pageFiles();
const ORIGIN = "http://127.0.0.1:3999";
const MODELS = [
  { id: "deep/deepseek-flash", object: "model", display_name: "DeepSeek Flash" },
  { id: "anth/claude-sonnet-4-5", object: "model", display_name: "Claude Sonnet 4.5" },
];
// the reply each question gets, and whether its message_start names the
// model (chatModel: the picker's cookie, else the default)
const ANSWERS = { "Say hello": ["Hello there.", true], "And you?": ["Fine, thanks.", true], "Old one": ["As before.", false] };

function server(context) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.origin !== ORIGIN) return route.abort();
    const rest = url.pathname.replace(/^\/deepseek-chat\//, "");
    if (rest === "models") return route.fulfill({ json: { object: "list", data: MODELS, default: MODELS[0].id } });
    if (rest === "anthropic/v1/messages" && req.method() === "POST") {
      // the browser's cookie for the call: Playwright's WebKit leaves
      // Cookie out of a routed request's headers, which a real WebKit sends
      const cookie = (await context.cookies(req.url())).find((c) => c.name === "magpie_chat_model");
      const model = cookie ? decodeURIComponent(cookie.value) : MODELS[0].id;
      const q = JSON.parse(req.postData()).messages.filter((m) => m.role === "user").at(-1).content;
      const text = typeof q === "string" ? q : q.map((b) => b.text || "").join("");
      const [answer, named] = ANSWERS[text.trim()] || ["?", true];
      return route.fulfill({ status: 200, headers: { "Content-Type": "text/event-stream" }, body: reply(named ? model : null, answer) });
    }
    const name = rest === "" ? "index.html" : rest;
    if (req.method() === "GET" && files.has(name)) {
      return route.fulfill({ status: 200, headers: { "Content-Type": TYPES[path.extname(name)] || "application/octet-stream", "Content-Security-Policy": CSP }, body: files.get(name) });
    }
    return route.fulfill({ status: 404, json: { type: "error", error: { type: "not_found_error", message: "not found" } } });
  };
}

const LOCALES = ["en-US", "zh-CN", "zh-TW", "ja-JP", "de-DE"];

// byline is each reply's model, in order: its name, or null for none.
async function bylines(page) {
  return page.locator(".ds-assistant-message-main-content").evaluateAll((replies) => replies.map((r) => {
    let box = r;
    while (box && !box.querySelector(".magpie-by, [class*='actions-']")) box = box.parentElement;
    const by = box && box.querySelector(".magpie-by");
    return by ? by.textContent : null;
  }));
}

async function ask(page, text, answer) {
  const input = page.locator("textarea").first();
  await input.fill(text);
  await input.press("Enter");
  await page.getByText(answer, { exact: true }).waitFor();
  // the reply's actions come once it has ended
  await page.waitForFunction((n) => document.querySelectorAll(".ds-assistant-message-main-content").length === n &&
    !document.querySelector("[class*='loading']"), await page.locator(".ds-assistant-message-main-content").count());
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const locale of (process.env.LANGS ? process.env.LANGS.split(",") : LOCALES)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${locale} ${width}: a reply on the chat page names the model that wrote it`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 760 }, locale, reducedMotion: "reduce" });
        const page = await context.newPage();
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fsp.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${locale}-${width}-chat-page-model-${name}.png`) });
        };
        t.after(async () => { await shot("end"); await browser.close(); });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("console", (m) => { if (/Content.Security.Policy|Refused to/i.test(m.text())) errors.push(m.text()); });
        await page.route("**/*", server(context));
        await page.goto(`${ORIGIN}/deepseek-chat/`);
        await page.locator("textarea").first().waitFor();
        const picker = page.locator("#magpie-model .mm-btn");
        await assert.doesNotReject(picker.filter({ hasText: "DeepSeek Flash" }).waitFor(), "the picker shows the default model");

        await ask(page, "Say hello", "Hello there.");
        assert.deepEqual(await bylines(page), ["DeepSeek Flash"], "the reply names the model that wrote it");
        const by = page.locator(".magpie-by").last();
        assert(await by.isVisible(), "the last reply's model is shown without hovering it");
        assert.equal(await by.getAttribute("title"), "deep/deepseek-flash", "its id is the name's tooltip");
        // on the reply's line of actions, inside the page, clear of the picker
        const fit = await by.evaluate((s) => {
          const b = s.getBoundingClientRect(), row = s.parentElement.getBoundingClientRect();
          const icon = s.parentElement.querySelector("button, [role=button], svg")?.getBoundingClientRect();
          const p = document.querySelector("#magpie-model").getBoundingClientRect();
          return { inside: b.left >= 0 && b.right <= innerWidth, line: !icon || Math.abs((b.top + b.bottom) / 2 - (icon.top + icon.bottom) / 2) < 4,
            clear: b.bottom <= p.top || b.top >= p.bottom || b.right <= p.left || b.left >= p.right, inRow: b.top >= row.top - 0.5 && b.bottom <= row.bottom + 0.5, h: b.height };
        });
        assert(fit.inside && fit.inRow && fit.line && fit.clear && fit.h > 0, `the name sits on the reply's actions: ${JSON.stringify(fit)}`);
        await shot("first");

        await picker.click();
        await page.locator("#magpie-model .mm-item", { hasText: "Claude Sonnet 4.5" }).click();
        await picker.filter({ hasText: "Claude Sonnet 4.5" }).waitFor();
        await ask(page, "And you?", "Fine, thanks.");
        assert.deepEqual(await bylines(page), ["DeepSeek Flash", "Claude Sonnet 4.5"], "each reply keeps the model that wrote it");

        // a reply whose model isn't known names none
        await ask(page, "Old one", "As before.");
        assert.deepEqual(await bylines(page), ["DeepSeek Flash", "Claude Sonnet 4.5", null], "a reply of no known model names none");
        await shot("picked");

        // saved with the conversation: a reload names them again
        // it opens on a new chat; the conversation is the sidebar's first
        // (the narrow page keeps its sidebar behind a button)
        await page.reload();
        await page.locator("textarea").first().waitFor();
        const row = page.locator(".item-ff6fc9").first();
        if (!(await row.isVisible())) await page.getByRole("button", { name: /^(Open sidebar|打开边栏)$/ }).first().click();
        await row.click();
        await page.getByText("Fine, thanks.", { exact: true }).waitFor();
        await page.waitForFunction(() => [...document.querySelectorAll(".magpie-by")].every((s) => s.textContent));
        assert.deepEqual(await bylines(page), ["DeepSeek Flash", "Claude Sonnet 4.5", null], "a reload keeps each reply's model");
        assert.deepEqual(errors, []);
      });
    }
  }
}
