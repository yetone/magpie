// Run with Node's test runner and Playwright on the module path; see README.md.
// The model picker on the gateway's chat page says which provider serves
// each model (big fish on Discord: 多个提供商的模型名相同的话完全无法区分):
// beside every name in the menu, and on the button and under a reply only
// where another model has the same name. A routing group is called one, in
// the page's language. A long name and a long provider both keep a
// readable part, inside the menu. Both engines, wide and narrow, in each
// language magpie has. The page is served as chat-page-model.test.cjs
// serves it.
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
const LONG = "Qwen3 Coder Next 480B A35B Instruct Preview With A Long Name";
const REMOTE = "The magpie on my office computer";
const MODELS = [
  { id: "deep/deepseek-flash", object: "model", display_name: "DeepSeek Flash", by: "DeepSeek" },
  { id: "relaya/gpt-6.3-astra", object: "model", display_name: "GPT-6.3 Astra", by: "Relay A" },
  { id: "relayb/gpt-6.3-astra", object: "model", display_name: "GPT-6.3 astra", by: "Relay B" },
  { id: "own/glm", object: "model", display_name: "GLM of Relay B" },
  { id: "group/fast", object: "model", display_name: "Fast", group: true },
  { id: "long/coder", object: "model", display_name: LONG, by: "A Provider With Quite A Long Name Of Its Own" },
  // a Remote magpie's: several of one name, told apart by who serves them
  // there; one of them called what a provider here is
  { id: "home/deepseek/deepseek-v4.1-flash", object: "model", display_name: "DeepSeek V4.1 Flash", by: "DeepSeek", via: REMOTE },
  { id: "home/provider1/deepseek-v4.1-flash", object: "model", display_name: "DeepSeek V4.1 Flash", by: "provider1", via: REMOTE },
  { id: "deep/deepseek-v4.1-flash", object: "model", display_name: "DeepSeek V4.1 Flash", by: "DeepSeek" },
  { id: "home/group/sol", object: "model", display_name: "Sol", group: true, via: REMOTE },
];
const GROUP = { "en-US": "Routing group", "zh-CN": "路由组", "zh-TW": "路由組", "ja-JP": "ルーティンググループ", "de-DE": "Weiterleitungsgruppe", "ko-KR": "라우팅 그룹" };

function server(context) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.origin !== ORIGIN) return route.abort();
    const rest = url.pathname.replace(/^\/deepseek-chat\//, "");
    if (rest === "models") return route.fulfill({ json: { object: "list", data: MODELS, default: MODELS[0].id, images: true } });
    if (rest === "anthropic/v1/messages" && req.method() === "POST") {
      const cookie = (await context.cookies(req.url())).find((c) => c.name === "magpie_chat_model");
      return route.fulfill({ status: 200, headers: { "Content-Type": "text/event-stream" },
        body: reply(cookie ? decodeURIComponent(cookie.value) : MODELS[0].id, "Hello there.") });
    }
    const name = rest === "" ? "index.html" : rest;
    if (req.method() === "GET" && files.has(name)) {
      return route.fulfill({ status: 200, headers: { "Content-Type": TYPES[path.extname(name)] || "application/octet-stream", "Content-Security-Policy": CSP }, body: files.get(name) });
    }
    return route.fulfill({ status: 404, json: { type: "error", error: { type: "not_found_error", message: "not found" } } });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const locale of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(GROUP))) {
    for (const width of [1100, 360]) {
      test(`${engine} ${locale} ${width}: the chat page's picker says which provider serves a model`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 760 }, locale, reducedMotion: "reduce" });
        const page = await context.newPage();
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fsp.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${locale}-${width}-chat-page-provider-${name}.png`) });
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
        const btn = page.locator("#magpie-model .mm-btn");
        const says = () => btn.locator("span").allTextContents();
        const pick = async (id) => {
          await btn.click();
          await page.locator(`#magpie-model .mm-item[data-id="${id}"]`).click();
          await page.waitForFunction((i) => document.querySelector("#magpie-model .mm-btn").title === i, id);
        };
        await btn.filter({ hasText: "DeepSeek Flash" }).waitFor();
        assert.deepEqual(await says(), ["DeepSeek Flash"], "a name no other model has stands alone on the button");

        await btn.click();
        const rows = await page.locator("#magpie-model .mm-item").evaluateAll((its) => its.map((it) => {
          const menu = it.parentElement.getBoundingClientRect(), box = it.getBoundingClientRect();
          return { id: it.dataset.id, says: [...it.querySelectorAll("span")].map((s) => s.textContent), title: it.title,
            wide: [...it.querySelectorAll("span")].map((s) => Math.round(s.getBoundingClientRect().width)),
            line: [...it.querySelectorAll("span")].every((s) => { const b = s.getBoundingClientRect(); return Math.abs(b.top + b.bottom - box.top - box.bottom) < 3; }),
            inside: [...it.children].every((c) => c.getBoundingClientRect().right <= box.right + 0.5) && box.right <= menu.right + 0.5 && menu.left >= 0 && menu.right <= innerWidth };
        }));
        // faded in: a shot taken at once shows an empty page
        await page.waitForFunction(() => getComputedStyle(document.querySelector("#magpie-model .mm-menu")).opacity === "1");
        await shot("menu");
        assert.deepEqual(rows.map((r) => r.says), [["DeepSeek Flash", "DeepSeek"], ["GPT-6.3 Astra", "Relay A"], ["GPT-6.3 astra", "Relay B"],
          ["GLM of Relay B"], ["Fast", GROUP[locale]], [LONG, MODELS[5].by],
          ["DeepSeek V4.1 Flash", `${REMOTE} › DeepSeek`], ["DeepSeek V4.1 Flash", `${REMOTE} › provider1`], ["DeepSeek V4.1 Flash", "DeepSeek"],
          ["Sol", `${REMOTE} › ${GROUP[locale]}`]], "each model's provider is beside its name");
        for (const r of rows) {
          assert(r.inside && r.line, `${r.id} fits the menu: ${JSON.stringify(r)}`);
          assert.equal(r.title, r.id);
        }
        const long = rows[5].wide;
        assert(long[0] >= 100 && long[1] >= 90, `a long name and a long provider both keep a readable part: ${long}`);
        // a long Remote's name gives way, not the provider's there
        const far = await page.locator("#magpie-model .mm-item .mm-far").evaluateAll((ns) => ns.map((n) => {
          const [via, of] = n.children;
          return { says: of.textContent, whole: of.scrollWidth <= of.clientWidth + 1, via: Math.round(via.getBoundingClientRect().width),
            inside: of.getBoundingClientRect().right <= n.getBoundingClientRect().right + 0.5 };
        }));
        assert.equal(far.length, 3);
        // (a group's word is long in some languages, on a narrow page)
        for (const f of far) assert((f.whole || width < 640 && f.says.endsWith(GROUP[locale])) && f.inside && f.via >= 20, `the provider there is read whole: ${JSON.stringify(f)}`);
        await page.keyboard.press("Escape");

        // two of one name: the button and the reply say whose it is
        await pick("relayb/gpt-6.3-astra");
        assert.deepEqual(await says(), ["GPT-6.3 astra", "Relay B"], "the button tells two of one name apart");
        const input = page.locator("textarea").first();
        await input.fill("Say hello");
        await input.press("Enter");
        await page.getByText("Hello there.", { exact: true }).waitFor();
        const by = page.locator(".magpie-by").last();
        await by.waitFor();
        assert.equal(await by.textContent(), "GPT-6.3 astra · Relay B", "so does the reply");
        assert.equal(await by.getAttribute("title"), "relayb/gpt-6.3-astra");
        await shot("reply");

        // a Remote's: the provider there tells it apart, unless one of the
        // same name is by a provider called the same
        await pick("home/provider1/deepseek-v4.1-flash");
        assert.deepEqual(await says(), ["DeepSeek V4.1 Flash", "provider1"]);
        await pick("home/deepseek/deepseek-v4.1-flash");
        assert.deepEqual(await says(), ["DeepSeek V4.1 Flash", `${REMOTE} › DeepSeek`]);
        const whole = await btn.locator(".mm-far > i").last().evaluate((n) => n.scrollWidth <= n.clientWidth + 1 && n.getBoundingClientRect().right <= n.parentElement.getBoundingClientRect().right + 0.5);
        assert(whole, "the button reads the provider there whole");
        await shot("remote");
        await pick("deep/deepseek-v4.1-flash");
        assert.deepEqual(await says(), ["DeepSeek V4.1 Flash", "DeepSeek"]);

        await pick("group/fast");
        assert.deepEqual(await says(), ["Fast"]);
        await pick("long/coder");
        const fit = await btn.evaluate((b) => { const r = b.getBoundingClientRect(); return { left: r.left, right: r.right, inner: innerWidth, wide: r.width }; });
        assert(fit.left >= 0 && fit.right <= fit.inner && fit.wide <= 260.5, `a long name fits the bar: ${JSON.stringify(fit)}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
