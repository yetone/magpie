// The deck (/cards: cards.js deckPage, public/deck.js, public/deck.css) in
// real browsers: Chromium and WebKit, 1280 and 390 wide, each language,
// with reduced motion, and with WebGL turned off. Not a *.test.mjs, so CI's
// `node --test site/*.test.mjs` leaves it out; run it by hand where
// Playwright is on NODE_PATH, with WALL_JSON and REPLAY_JSON as
// card.browser.mjs takes them:
//   node site/deck.browser.mjs [screenshot-dir]
// The page comes from deckPage(), headers and all, so it runs under the
// CSP it ships with; deck.json is made from the same data as the build
// makes it. Pictures come from a fake, never the network.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import { deflateSync } from "node:zlib";
import assert from "node:assert/strict";
import { cards, deck } from "./credits.mjs";
import { deckPage } from "./cards.js";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });
const data = JSON.parse(await readFile(process.env.WALL_JSON || new URL("contributors.json", pub), "utf8"));
const rp = JSON.parse(await readFile(process.env.REPLAY_JSON || new URL("contributors/replay.json", pub), "utf8"));
const times = Object.fromEntries(rp.v.map((v, i) => [v, rp.t0 + rp.t[i] * 60]));
const list = deck(cards(data.people, times, data.plugins));
const deckJSON = JSON.stringify(list) + "\n";

function png(n, rgb) {
  const crc = (b) => { let c = ~0; for (const x of b) { c ^= x; for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1)); } return ~c >>> 0; };
  const chunk = (t, d) => { const b = Buffer.alloc(12 + d.length); b.writeUInt32BE(d.length); b.write(t, 4); d.copy(b, 8); b.writeUInt32BE(crc(b.subarray(4, 8 + d.length)), 8 + d.length); return b; };
  const ih = Buffer.alloc(13); ih.writeUInt32BE(n); ih.writeUInt32BE(n, 4); ih[8] = 8; ih[9] = 2;
  const row = Buffer.concat([Buffer.from([0]), Buffer.concat(Array(n).fill(Buffer.from(rgb)))]);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ih), chunk("IDAT", deflateSync(Buffer.concat(Array(n).fill(row)))), chunk("IEND", Buffer.alloc(0))]);
}
const RED = png(64, [200, 40, 40]);

const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png" };
const server = createServer(async (req, res) => {
  const url = new URL(req.url, "http://x");
  if (url.pathname === "/cards" || url.pathname === "/cards/") {
    const got = await deckPage(new Request("https://usemagpie.ai" + req.url, { headers: { "Accept-Language": req.headers["accept-language"] || "" } }));
    res.writeHead(got.status, Object.fromEntries(got.headers));
    res.end(Buffer.from(await got.arrayBuffer()));
    return;
  }
  if (url.pathname === "/contributors/deck.json") {
    res.writeHead(200, { "content-type": types.json });
    res.end(deckJSON);
    return;
  }
  const p = decodeURIComponent(url.pathname).replace(/^\/+/, "");
  try {
    const body = await readFile(new URL(p, pub));
    res.writeHead(200, { "content-type": types[p.split(".").pop()] || "application/octet-stream" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
const base = `http://127.0.0.1:${server.address().port}`;

async function fakePictures(ctx) {
  await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => r.abort());
  await ctx.route(/^https:\/\/avatars\.githubusercontent\.com\//, (r) => r.fulfill({ status: 200, contentType: "image/png", headers: { "access-control-allow-origin": "*" }, body: RED }));
  await ctx.route(/^https:\/\/pbs\.twimg\.com\//, (r) => r.fulfill({ status: 404, body: "" }));
}

const CJK = list.find((c) => c.name === "小八");
const LATE = list[Math.floor(list.length * 0.8)];
assert.ok(CJK && LATE, "the cards this test reads aren't in the data");
const words = { en: ["Leaf", "File", "Spread", "Sky"], zh: ["翻阅", "卡夹", "铺开", "星河"], ja: ["めくる", "ファイル", "広げる", "星空"] };
let fails = 0, runs = 0;

// how much of the screen the deck covers: the screen with the canvas and
// without it, pixel by pixel
async function lit(page, name) {
  const take = async (path) => (await page.screenshot(path ? { path } : {})).toString("base64");
  const a = await take(shots && `${shots}/${name}.png`);
  await page.$eval("#dk-gl", (c) => { c.style.visibility = "hidden"; });
  const b = await take();
  await page.$eval("#dk-gl", (c) => { c.style.visibility = ""; });
  return page.evaluate(async ([a, b]) => {
    const px = async (b64) => {
      const im = new Image();
      im.src = "data:image/png;base64," + b64;
      await im.decode();
      const cv = document.createElement("canvas");
      cv.width = im.width; cv.height = im.height;
      const x = cv.getContext("2d");
      x.drawImage(im, 0, 0);
      return x.getImageData(0, 0, im.width, im.height).data;
    };
    const [p, q] = [await px(a), await px(b)];
    let n = 0;
    for (let i = 0; i < p.length; i += 4) if (Math.abs(p[i] - q[i]) + Math.abs(p[i + 1] - q[i + 1]) + Math.abs(p[i + 2] - q[i + 2]) > 6) n++;
    return n / (p.length / 4);
  }, [a, b]);
}
// the deck is still: wait on its own measure, not a duration
const settle = (page, most = 0.01) => page.waitForFunction((m) => window.__deck.state.motion < m, most, { timeout: 30000, polling: 100 });
const readOut = (page) => page.$eval(".dk-read", (r) => [r.querySelector(".dk-no").textContent, r.querySelector(".dk-name").textContent]);
const no = (c) => "No. " + String(c.no).padStart(4, "0");

for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  // Chromium on the GPU, as people have it, not headless SwiftShader
  const browser = await engine.launch(ename === "chromium" ? { args: ["--use-angle=metal", "--enable-gpu", "--ignore-gpu-blocklist"] } : {});
  for (const width of [1280, 390]) {
    for (const [lang, labels] of Object.entries(words)) {
      for (const motion of ["no-preference", "reduce"]) {
        if (motion === "reduce" && (lang !== "en" || width !== 1280)) continue;
        if (width === 390 && lang === "ja") continue;
        const name = `${ename}-${width}-${lang}${motion === "reduce" ? "-still" : ""}`;
        runs++;
        const ctx = await browser.newContext({ viewport: { width, height: width > 600 ? 820 : 844 }, locale: lang, deviceScaleFactor: 2, reducedMotion: motion, hasTouch: width < 600, isMobile: width < 600 && ename === "chromium" });
        await fakePictures(ctx);
        const page = await ctx.newPage();
        const errors = [];
        page.on("pageerror", (e) => errors.push(String(e)));
        page.on("console", (m) => { if (m.type() === "error" && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
        try {
          const res = await page.goto(`${base}/cards?lang=${lang}`, { waitUntil: "load" });
          assert.equal(res.status(), 200);
          await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
          assert.equal(await page.$eval("html", (h) => h.classList.contains("dk-on")), true);
          assert.equal(await page.isVisible(".dk-none"), false);
          assert.deepEqual(await page.$$eval(".dk-modes button", (b) => b.map((x) => x.textContent)), labels);
          // the first card is up, and the cards are drawn
          assert.deepEqual(await readOut(page), [no(list[0]), list[0].name]);
          await settle(page);
          const l0 = await lit(page, `${name}-book`);
          const seen = [l0];
          assert.ok(l0 > 0.04, `the deck isn't drawn: ${l0}`);
          // the frame rate this machine gives it, for the record
          const fps = await page.evaluate(() => new Promise((ok) => { let n = 0; const t0 = performance.now(); const f = () => { n++; if (performance.now() - t0 < 1000) requestAnimationFrame(f); else ok(n); }; requestAnimationFrame(f); }));
          const gl = await page.evaluate(() => { const g = document.createElement("canvas").getContext("webgl2"), d = g && g.getExtension("WEBGL_debug_renderer_info"); return d ? g.getParameter(d.UNMASKED_RENDERER_WEBGL) : "?"; });
          // the arrow keys leaf through
          await page.keyboard.press("ArrowRight");
          await page.keyboard.press("ArrowRight");
          await page.waitForFunction((s) => document.querySelector(".dk-no").textContent === s, no(list[2]), { timeout: 3000 });
          // each layout, from its button; the pill follows
          for (const [i, m] of ["wheel", "spread", "sky", "book"].entries()) {
            await page.click(`.dk-modes button[data-m=${m}]`);
            assert.equal(await page.getAttribute(`.dk-modes button[data-m=${m}]`, "aria-pressed"), "true");
            await settle(page, m === "sky" ? 0.25 : 0.01); // the sky turns slowly for ever
            // the pill slides under the button pressed
            await page.waitForFunction((m) => {
              const p = document.querySelector(".dk-pill").getBoundingClientRect(), b = document.querySelector(`.dk-modes button[data-m=${m}]`).getBoundingClientRect();
              return Math.abs(p.width - b.width) < 1 && Math.abs(p.left - b.left) < 1;
            }, m, { timeout: 2000 });
            if (i < 3) {
              const l = await lit(page, `${name}-${m}`);
              seen.push(l);
              assert.ok(l > 0.04, `${m} isn't drawn: ${l}`);
            }
          }
          // a name finds its card; Enter takes it up
          await page.fill(".dk-find input", CJK.name);
          await page.waitForFunction((s) => document.querySelector(".dk-no").textContent === s, no(CJK), { timeout: 3000 });
          await page.press(".dk-find input", "Enter");
          await page.waitForFunction(() => document.documentElement.classList.contains("dk-held"));
          assert.equal(await page.getAttribute(".dk-acts a", "href"), `/c/${encodeURIComponent(CJK.id)}`);
          await page.waitForFunction((i) => { const d = window.__deck; return d.big.has(i) && d.big.get(i).w >= 640; }, list.indexOf(CJK), { timeout: 5000 });
          await settle(page);
          const held = await lit(page, `${name}-held`);
          seen.push(held);
          assert.ok(held > 0.12, `the card in the hand isn't drawn: ${held}`);
          await page.click(".dk-acts [data-a=turn]");
          await settle(page);
          await lit(page, `${name}-held-back`);
          await page.keyboard.press("Escape");
          await page.waitForFunction(() => !document.documentElement.classList.contains("dk-held"));
          // a number finds its card too
          await page.fill(".dk-find input", String(LATE.no));
          await page.waitForFunction((s) => document.querySelector(".dk-no").textContent === s, no(LATE), { timeout: 3000 });
          // the atlas fills in the end
          await page.waitForFunction(() => window.__deck.filled(), null, { timeout: 60000, polling: 500 });
          // /cards#<id> opens at that card
          await page.goto(`${base}/cards?lang=${lang}#${encodeURIComponent(LATE.id)}`, { waitUntil: "load" });
          await page.waitForFunction((s) => document.querySelector(".dk-no").textContent === s, no(LATE), { timeout: 10000 });
          assert.deepEqual(errors, []);
          console.log(`ok ${name} (${fps} fps, ${gl}; drawn ${seen.map((x) => x.toFixed(3)).join(" ")})`);
        } catch (e) {
          fails++;
          console.log(`FAIL ${name}: ${e.message}${errors.length ? "\n  errors: " + errors.join("\n  ") : ""}`);
          if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
        }
        await ctx.close();
      }
    }
  }
  // The card in the hand, turned far round, is never cut by the deck behind
  // it: inside its own outline (the card drawn alone) the whole scene draws
  // what it draws. 1920x960 is where 翻阅's pile is nearest it (a wider
  // screen doesn't back the camera off); turned some 70 degrees, as a drag or
  // a 翻面 on its way turns it, its far edge went into the pile.
  for (const m of ["book", "wheel", "spread", "sky"]) {
    const name = `${ename}-1920-${m}-turned`, most = m === "sky" ? 0.25 : 0.01;
    runs++;
    const ctx = await browser.newContext({ viewport: { width: 1920, height: 960 }, locale: "zh-CN", deviceScaleFactor: 1 });
    await fakePictures(ctx);
    const page = await ctx.newPage();
    try {
      await page.goto(`${base}/cards?lang=zh`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await page.click(`.dk-modes button[data-m=${m}]`);
      await settle(page, most);
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => { const d = window.__deck; return d.big.has(d.state.held) && d.big.get(d.state.held).w >= 640; }, null, { timeout: 8000 });
      // the card itself still too (its turn as it came up), each time the
      // same pose
      const still = () => page.waitForFunction(() => window.__deck.state.hand < 2e-4, null, { timeout: 30000, polling: 100 });
      await settle(page, most);
      await still();
      // a drag across the card turns it 0.0105 rad a pixel; held there
      await page.mouse.move(960, 480);
      await page.mouse.down();
      for (let k = 1; k <= 10; k++) await page.mouse.move(960 + k * 12, 480);
      await settle(page, most);
      await still();
      const shot = async (path) => (await page.screenshot(path ? { path } : {})).toString("base64");
      const whole = await shot(shots && `${shots}/${name}.png`);
      // alone, over a page of one bright colour (the canvas is see-through),
      // so its outline is all of it, the black card's dark face too
      await page.evaluate(() => { window.__deck.state.solo = true; document.body.style.background = "#f0f"; });
      await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
      const alone = await shot(shots && `${shots}/${name}-alone.png`);
      await page.evaluate(() => { window.__deck.state.solo = false; });
      await page.$eval("#dk-gl", (c) => { c.style.visibility = "hidden"; });
      const none = await shot();
      await page.$eval("#dk-gl", (c) => { c.style.visibility = ""; });
      await page.evaluate(() => { document.body.style.background = ""; });
      await page.mouse.up();
      const [card, off] = await page.evaluate(async (b64s) => {
        let W = 0;
        const [w, a, n] = await Promise.all(b64s.map(async (b64) => {
          const im = new Image();
          im.src = "data:image/png;base64," + b64;
          await im.decode();
          const cv = document.createElement("canvas");
          cv.width = W = im.width; cv.height = im.height;
          const x = cv.getContext("2d");
          x.drawImage(im, 0, 0);
          return x.getImageData(0, 0, im.width, im.height).data;
        }));
        const d = (p, q, i) => Math.abs(p[i] - q[i]) + Math.abs(p[i + 1] - q[i + 1]) + Math.abs(p[i + 2] - q[i + 2]);
        // the card's outline, less its edge (smoothed over what is behind it)
        const M = new Uint8Array(w.length / 4);
        for (let j = 0; j < M.length; j++) M[j] = d(a, n, j * 4) > 24;
        let card = 0, off = 0;
        for (let j = 2 * W; j < M.length - 2 * W; j++) {
          if (!(M[j] && M[j - 2] && M[j + 2] && M[j - 2 * W] && M[j + 2 * W])) continue;
          card++;
          if (d(w, a, j * 4) > 24) off++;
        }
        return [card, off];
      }, [whole, alone, none]);
      assert.ok(card > 20000, `the card in the hand isn't drawn: ${card} px`);
      assert.ok(off / card < 0.01, `the deck cuts into the card in the hand: ${off} of its ${card} px`);
      console.log(`ok ${name} (${off} of ${card} px differ)`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
    }
    await ctx.close();
  }
  await browser.close();
}

// with no WebGL, the page says where everyone is instead
{
  runs++;
  const browser = await chromium.launch({ args: ["--disable-webgl", "--disable-3d-apis"] });
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 820 } });
  await fakePictures(ctx);
  const page = await ctx.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  try {
    await page.goto(`${base}/cards?lang=zh`, { waitUntil: "load" });
    await page.waitForTimeout(800);
    assert.equal(await page.isVisible(".dk-none a"), true);
    assert.equal(await page.getAttribute(".dk-none a", "href"), "/docs/zh/contributors");
    assert.equal(await page.isVisible("#dk-gl"), false);
    assert.equal(await page.isVisible(".dk-modes"), false);
    assert.deepEqual(errors, []);
    if (shots) await page.screenshot({ path: `${shots}/no-webgl.png` });
    console.log("ok no-webgl");
  } catch (e) {
    fails++;
    console.log(`FAIL no-webgl: ${e.message}`);
  }
  await browser.close();
}

server.close();
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
