// Run with Node's test runner and Playwright on the module path; see README.md.
// The gateway's chat page draws (heyiwei5 on X): an image a model draws
// comes in the reply as a markdown image at magpie's image file URL on
// the page's own origin (chatTurn.draw in internal/gateway), which the
// page's markdown shows as a link with the URL for its text. magpie.js
// shows the image instead, under the page's CSP, after a reload too; a
// link whose hour is up says so; and with no image model the model
// picker says where one is set. Both engines, wide and narrow, in every
// language magpie has. The page is served as the gateway serves it.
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

// the CSP the gateway serves the page's files with (chatPageCSP)
const CSP = /const chatPageCSP = "([^"]+)"/.exec(fs.readFileSync(path.join(dir, "..", "chatpage.go"), "utf8"))[1];

// png is a width×height PNG of one colour.
function png(width, height) {
  const chunk = (type, data) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(zlib.crc32(td) >>> 0);
    return Buffer.concat([len, td, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; ihdr[9] = 2; // 8-bit RGB
  const row = Buffer.alloc(1 + width * 3);
  for (let x = 0; x < width; x++) row.set([40, 90, 160], 1 + x * 3);
  const raw = Buffer.concat(Array.from({ length: height }, () => row));
  return Buffer.concat([Buffer.from("\x89PNG\r\n\x1a\n", "binary"), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

const TYPES = { ".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
  ".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".svg": "image/svg+xml", ".png": "image/png" };

// reply is the gateway's answer to a question the model drew for: the
// image's block (chatTurn.text), then the model's words.
function reply(blocks) {
  const ev = (type, data) => `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`;
  let out = ev("message_start", { message: { id: "msg_1", type: "message", role: "assistant", model: "deep/deepseek-flash", content: [], stop_reason: null, usage: { input_tokens: 3, output_tokens: 0 } } });
  blocks.forEach((text, index) => {
    out += ev("content_block_start", { index, content_block: { type: "text", text: "" } }) +
      ev("content_block_delta", { index, delta: { type: "text_delta", text } }) +
      ev("content_block_stop", { index });
  });
  return out + ev("message_delta", { delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 2 } }) + ev("message_stop", {});
}

const files = pageFiles();
const ORIGIN = "http://127.0.0.1:3999";
const FILES = "/mcp/magpie/image/files/";
const DRAWN = `${ORIGIN}${FILES}0123456789abcdef0123456789abcdef.png?t=1999999999.c2lnbmVk`;
const GONE = `${ORIGIN}${FILES}fedcba9876543210fedcba9876543210.png?t=1000000000.b2xk`;
const IMAGE = png(1024, 640);

// what the page says, in each language magpie has: its own (zh-CN,
// en-US) as the browser's language picks it
const WORDS = {
  "en-US": { gone: "Images are kept for an hour; this one has expired.", draw: "To draw images, pick a model in magpie: Settings › Models › Images" },
  "zh-CN": { gone: "图片只保留一小时，这张已过期。", draw: "要生成图片，请在 magpie 的 设置 › 模型 › 图像 中选择模型" },
  "zh-TW": { gone: "圖片只保留一小時，這張已過期。", draw: "要生成圖片，請在 magpie 的 設定 › 模型 › 影像 中選擇模型" },
  "ja-JP": { gone: "画像は 1 時間だけ保存されます。この画像は期限切れです。", draw: "画像を生成するには、magpie の 設定 › モデル › 画像 でモデルを選んでください" },
  "de-DE": { gone: "Bilder werden eine Stunde lang aufbewahrt; dieses ist abgelaufen.", draw: "Zum Erzeugen von Bildern ein Modell in magpie wählen: Einstellungen › Modelle › Bilder" },
  "ko-KR": { gone: "이미지는 1시간만 보관돼요. 이 이미지는 만료됐어요.", draw: "이미지를 생성하려면 magpie의 설정 › 모델 › 이미지에서 모델을 선택해 주세요" },
};

function server(images, blocks) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.origin !== ORIGIN) return route.abort();
    if (url.pathname.startsWith(FILES)) {
      if (req.url() === DRAWN) return route.fulfill({ status: 200, headers: { "Content-Type": "image/png", "X-Content-Type-Options": "nosniff" }, body: IMAGE });
      return route.fulfill({ status: 404, headers: { "Content-Type": "text/plain" }, body: "no such image" });
    }
    const rest = url.pathname.replace(/^\/deepseek-chat\//, "");
    if (rest === "models") {
      return route.fulfill({ json: { object: "list", data: [{ id: "deep/deepseek-flash", object: "model", display_name: "DeepSeek Flash" }], default: "deep/deepseek-flash", images } });
    }
    if (rest === "anthropic/v1/messages" && req.method() === "POST") {
      return route.fulfill({ status: 200, headers: { "Content-Type": "text/event-stream" }, body: reply(blocks) });
    }
    const name = rest === "" ? "index.html" : rest;
    if (req.method() === "GET" && files.has(name)) {
      return route.fulfill({ status: 200, headers: { "Content-Type": TYPES[path.extname(name)] || "application/octet-stream", "Content-Security-Policy": CSP }, body: files.get(name) });
    }
    return route.fulfill({ status: 404, json: { type: "error", error: { type: "not_found_error", message: "not found" } } });
  };
}

async function open(t, engine, locale, width, images, blocks, name) {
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
  page.on("console", (m) => { if (/Content.Security.Policy|Refused to load/i.test(m.text())) errors.push(m.text()); });
  await page.route("**/*", server(images, blocks));
  await page.goto(`${ORIGIN}/deepseek-chat/`);
  return { page, errors };
}

// stored is all the page keeps: localStorage and every IndexedDB store.
async function stored() {
  const out = [JSON.stringify(Object.assign({}, localStorage))];
  for (const { name } of await indexedDB.databases()) {
    const db = await new Promise((ok, no) => { const r = indexedDB.open(name); r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error); });
    for (const store of db.objectStoreNames) {
      out.push(JSON.stringify(await new Promise((ok, no) => { const r = db.transaction(store).objectStore(store).getAll(); r.onsuccess = () => ok(r.result); r.onerror = () => no(r.error); })));
    }
    db.close();
  }
  return out.join("\n");
}

async function ask(page, q) {
  const input = page.locator("textarea").first();
  await input.waitFor();
  await input.fill(q);
  await input.press("Enter");
}

// the image is shown in place of its link: drawn, within the answer and
// 512px, the link's URL not shown, and the link still opens it
async function shown(page, width) {
  const img = page.locator(`a[data-magpie-image][href="${DRAWN}"] img`);
  await img.waitFor();
  await page.waitForFunction((u) => { const i = document.querySelector(`a[data-magpie-image][href="${u}"] img`); return i && i.complete && i.naturalWidth > 0; }, DRAWN);
  const got = await img.evaluate((i) => {
    const a = i.closest("a"), r = i.getBoundingClientRect(), ar = a.getBoundingClientRect(), p = a.parentElement.getBoundingClientRect();
    return { src: i.src, href: a.href, target: a.target, natural: i.naturalWidth, w: r.width, h: r.height, aw: ar.width, ah: ar.height, pw: p.width, right: r.right };
  });
  assert.equal(got.src, DRAWN);
  assert.equal(got.href, DRAWN, "the image still opens at its URL");
  assert.equal(got.target, "_blank");
  assert.equal(got.natural, 1024);
  assert(got.w > 100 && got.w <= 512 && got.w <= got.pw + 0.5 && got.right <= width, `the image fits the answer: ${JSON.stringify(got)}`);
  assert(Math.abs(got.h - got.w * 640 / 1024) < 1.5, `its shape is kept: ${JSON.stringify(got)}`);
  assert(Math.abs(got.ah - got.h) < 1.5 && Math.abs(got.aw - got.w) < 1.5, `the link's URL takes no room beside it: ${JSON.stringify(got)}`);
  const text = await img.evaluate((i) => {
    const r = document.createRange();
    r.selectNodeContents(i.closest("a"));
    r.setEndBefore(i);
    const b = r.getBoundingClientRect();
    return { text: r.toString(), w: b.width, h: b.height };
  });
  assert(text.text.includes("/mcp/magpie/image/files/") && text.w < 1 && text.h < 1, `the URL isn't shown as text: ${JSON.stringify(text)}`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const locale of Object.keys(WORDS)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${locale} ${width}px: a drawn image is shown, after a reload too, and an expired one says so`, async (t) => {
        const { page, errors } = await open(t, engine, locale, width, true, [`![image](${DRAWN})`, "Here is your magpie.", `![image](${GONE})`], "chat-page-images");
        await ask(page, "Draw a magpie");
        await page.getByText("Here is your magpie.").waitFor();
        await shown(page, width);
        const gone = page.locator('a[data-magpie-image="gone"] .mi-gone');
        await gone.waitFor();
        assert.equal(await gone.textContent(), WORDS[locale].gone);
        assert.equal(await page.locator('a[data-magpie-image="gone"] img').evaluate((i) => getComputedStyle(i).display), "none");

        // the conversation the page keeps has the URL, not the image
        const kept = await page.evaluate(stored);
        assert(kept.includes(DRAWN.split("?")[0]), "the page's history has the image's URL");
        assert(!kept.includes("data:image") && !kept.includes("iVBORw0KGgo"), "no image's bytes are kept in the page's history");

        // the picker, with an image model, says nothing of one
        await page.locator("#magpie-model .mm-btn").click();
        await page.locator("#magpie-model.open").waitFor();
        assert.equal(await page.locator("#magpie-model .mm-note").count(), 0);
        await page.keyboard.press("Escape");

        // read back from the page's history, as the model drew it
        await page.reload();
        await page.locator("textarea").first().waitFor();
        if (!(await page.getByText("Here is your magpie.").isVisible())) {
          const past = page.locator(".item-ff6fc9").first();
          // narrow, the conversations are in a drawer
          if (!(await past.isVisible())) await page.locator('button[aria-label="Open sidebar"], button[aria-label="打开边栏"]').first().click();
          await past.click();
        }
        await page.getByText("Here is your magpie.").waitFor();
        await shown(page, width);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${locale} ${width}px: with no image model the picker says where one is set`, async (t) => {
        const { page, errors } = await open(t, engine, locale, width, false, ["I can't draw here."], "chat-page-no-images");
        const btn = page.locator("#magpie-model .mm-btn");
        await btn.waitFor();
        await btn.click();
        const note = page.locator("#magpie-model.open .mm-note");
        await note.waitFor({ state: "visible" });
        assert.equal(await note.textContent(), WORDS[locale].draw);
        const b = await note.evaluate((e) => { const r = e.getBoundingClientRect(), m = e.closest(".mm-menu").getBoundingClientRect(); return { l: r.left, r: r.right, ml: m.left, mr: m.right, sw: e.scrollWidth, cw: e.clientWidth }; });
        assert(b.l >= 0 && b.r <= width && b.l >= b.ml && b.r <= b.mr && b.sw <= b.cw + 1, `the note fits the menu and the window: ${JSON.stringify(b)}`);
        // it is no item: the keys go past it
        assert.equal(await note.getAttribute("role"), null);
        await page.keyboard.press("ArrowDown");
        assert.equal(await page.evaluate(() => document.activeElement.className), "mm-item");
        assert.deepEqual(errors, []);
      });
    }
  }
}
