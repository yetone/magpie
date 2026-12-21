// Run with Node's test runner and Playwright on the module path; see README.md.
// The gateway's chat page (DeepSeek's chat-demo release, served by
// internal/gateway/chatpage.go with magpie.js): the sidebar's head,
// "magpie chat", shows its g and p whole (Kevin8, Chrome on Windows: the
// release's 22px line clipped their descenders flat). The text's box, the
// font's whole height, sits inside the head's clip box, in each language
// the page speaks and at wide and narrow widths, where the conversations
// are in a drawer.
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
const go = fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8");
const MAIN = "static/js/main.9820cd3a.js";
const NAME = /const chatPageName = "([^"]+)"/.exec(go)[1];
const CSP = /const chatPageCSP = "([^"]+)"/.exec(go)[1];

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

// chatPageFiles as internal/gateway/chatpage.go makes them: its API
// origin and its name in both its languages replaced, magpie.js loaded
// before its script.
function pageFiles() {
  const zip = fs.readdirSync(dir).find((n) => /^chat-demo-v.*\.zip$/.test(n));
  const files = unzip(fs.readFileSync(path.join(dir, zip)));
  let main = files.get(MAIN).toString("utf8");
  for (const [from, to] of [
    [`let m="https://api.deepseek.com"`, `let m=location.origin+"/deepseek-chat"`],
    [`appName:"API 使用 demo"`, `appName:"${NAME}"`],
    [`appName:"API usage demo"`, `appName:"${NAME}"`],
  ]) {
    assert.equal(main.split(from).length, 2, `the page's script has ${from} once`);
    main = main.replace(from, to);
  }
  files.set(MAIN, Buffer.from(main));
  const index = files.get("index.html").toString("utf8");
  const tag = `<script defer src="${MAIN}`;
  assert(index.includes(tag));
  files.set("index.html", Buffer.from(index.replace(tag, `<link rel="icon" href="favicon.svg" type="image/svg+xml"><script defer src="${SCRIPT}"></script>${tag}`)));
  files.set(SCRIPT, fs.readFileSync(path.join(dir, "magpie.js")));
  files.set("favicon.svg", fs.readFileSync(path.join(dir, "favicon.svg")));
  return files;
}

const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".svg": "image/svg+xml", ".png": "image/png" };

const files = pageFiles();
const ORIGIN = "http://127.0.0.1:3999";

async function serve(route) {
  const req = route.request(), url = new URL(req.url());
  if (url.origin !== ORIGIN) return route.abort();
  const rest = url.pathname.replace(/^\/deepseek-chat\//, "");
  if (rest === "models") {
    return route.fulfill({
      json: {
        object: "list",
        data: [
          { id: "group/auto", object: "model", display_name: "Auto" },
          { id: "group/gpt", object: "model", display_name: "gpt" },
          { id: "deep/deepseek-flash", object: "model", display_name: "DeepSeek Flash" },
        ],
        default: "group/gpt",
      },
    });
  }
  const name = rest === "" ? "index.html" : rest;
  if (req.method() === "GET" && files.has(name)) {
    return route.fulfill({ status: 200, headers: { "Content-Type": TYPES[path.extname(name)] || "application/octet-stream", "Content-Security-Policy": CSP }, body: files.get(name) });
  }
  return route.fulfill({ status: 404, json: { type: "error", error: { type: "not_found_error", message: "not found" } } });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const locale of ["en-US", "zh-CN", "zh-TW", "ja-JP", "de-DE"]) {
    for (const width of [1100, 800, 420]) {
      test(`${engine} ${locale} ${width}px: the sidebar's head shows its descenders`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, locale, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fsp.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${locale}-${width}-chat-page-heading.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve);
        await page.goto(`${ORIGIN}/deepseek-chat/`);
        await page.locator("textarea").first().waitFor();
        const head = page.locator(".appName-ac14ac");
        // narrow, the sidebar is a drawer the page opens from its header
        if (!(await head.isVisible())) await page.locator('button[aria-label="Open sidebar"], button[aria-label="打开边栏"]').first().click();
        await head.waitFor({ state: "visible" });
        // the drawer's slide has ended
        await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
        assert.equal(await head.textContent(), NAME);
        const m = await head.evaluate((e) => {
          const range = document.createRange();
          range.selectNodeContents(e);
          const text = range.getBoundingClientRect(), box = e.getBoundingClientRect(), cs = getComputedStyle(e);
          // the ink of the descenders, from the font the head is drawn in
          const ctx = document.createElement("canvas").getContext("2d");
          ctx.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
          const ink = ctx.measureText(e.textContent);
          // the baseline, from an empty inline-block on it
          const probe = document.createElement("span");
          probe.style.cssText = "display:inline-block;width:0;height:0;vertical-align:baseline";
          e.appendChild(probe);
          const baseline = probe.getBoundingClientRect().bottom;
          probe.remove();
          return { textTop: text.top, textBottom: text.bottom, top: box.top, bottom: box.bottom, inkBottom: baseline + ink.actualBoundingBoxDescent,
            inkTop: baseline - ink.actualBoundingBoxAscent, overflow: cs.overflow, sw: e.scrollWidth, cw: e.clientWidth, font: cs.fontFamily, lang: document.documentElement.lang };
        });
        assert(m.textBottom <= m.bottom + 0.5 && m.textTop >= m.top - 0.5, `the text's box is inside the head's clip box: ${JSON.stringify(m)}`);
        assert(m.inkBottom <= m.bottom + 0.5 && m.inkTop >= m.top - 0.5, `the g and p's ink is inside the head's clip box: ${JSON.stringify(m)}`);
        assert(m.sw <= m.cw + 1, `the whole name shows, not cut short: ${JSON.stringify(m)}`);
        // it stays in its row, beside the button that folds the sidebar
        const row = await head.evaluate((e) => {
          const r = e.getBoundingClientRect(), p = e.parentElement.getBoundingClientRect(), b = e.parentElement.querySelector("button").getBoundingClientRect();
          return { mid: (r.top + r.bottom) / 2, btn: (b.top + b.bottom) / 2, top: r.top, rowTop: p.top };
        });
        assert(Math.abs(row.mid - row.btn) < 1.5 && row.top >= row.rowTop, `the head is centred in its row with its button: ${JSON.stringify(row)}`);
        // favicon link and sidebar bird icon (Kevin8 on Discord)
        const icon = await page.evaluate(() => {
          const link = document.querySelector('link[rel="icon"]');
          const before = getComputedStyle(document.querySelector(".appName-ac14ac"), "::before");
          return {
            href: link?.getAttribute("href") || "",
            type: link?.getAttribute("type") || "",
            w: parseFloat(before.width),
            h: parseFloat(before.height),
            mask: before.maskImage || before.webkitMaskImage || "",
          };
        });
        assert.equal(icon.href, "favicon.svg");
        assert.equal(icon.type, "image/svg+xml");
        assert.equal(icon.w, 20);
        assert.equal(icon.h, 20);
        assert.match(icon.mask, /favicon\.svg/);
        // model picker trigger & dropdown items show descenders (g, p) whole (Kevin8 on Discord)
        const btnSpan = page.locator("#magpie-model .mm-btn span");
        await btnSpan.waitFor({ state: "visible" });
        const measureSpan = (loc) => loc.evaluate((e) => {
          const range = document.createRange();
          range.selectNodeContents(e);
          const text = range.getBoundingClientRect(), box = e.getBoundingClientRect(), cs = getComputedStyle(e);
          const ctx = document.createElement("canvas").getContext("2d");
          ctx.font = `${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
          const ink = ctx.measureText(e.textContent);
          const probe = document.createElement("span");
          probe.style.cssText = "display:inline-block;width:0;height:0;vertical-align:baseline";
          e.appendChild(probe);
          const baseline = probe.getBoundingClientRect().bottom;
          probe.remove();
          return { textTop: text.top, textBottom: text.bottom, top: box.top, bottom: box.bottom, inkBottom: baseline + ink.actualBoundingBoxDescent, inkTop: baseline - ink.actualBoundingBoxAscent };
        });
        const bm = await measureSpan(btnSpan);
        assert(bm.textBottom <= bm.bottom + 0.5 && bm.inkBottom <= bm.bottom + 0.5, `picker button clipped descenders: ${JSON.stringify(bm)}`);
        await page.locator("#magpie-model .mm-btn").click();
        const gptItem = page.locator('#magpie-model .mm-item[data-id="group/gpt"] span');
        await gptItem.waitFor({ state: "visible" });
        await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
        const im = await measureSpan(gptItem);
        assert(im.textBottom <= im.bottom + 0.5 && im.inkBottom <= im.bottom + 0.5, `picker menu item clipped descenders: ${JSON.stringify(im)}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
