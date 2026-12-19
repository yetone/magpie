// A contributor's card (/c/<id>: cards.js, public/card.js) and the wall's
// links to it, in real browsers: Chromium and WebKit, 1280 and 390 wide,
// each language, with script off and with reduced motion. Not a
// *.test.mjs, so CI's `node --test site/*.test.mjs` leaves it out; run it
// by hand where Playwright is on NODE_PATH, with WALL_JSON and REPLAY_JSON
// as wall.browser.mjs takes them:
//   node site/card.browser.mjs [screenshot-dir]
// CARD_FRAME_MS=60 gives the page a busy browser's frames, 60ms apart.
// Pages come from cards.js page(), headers and all, so the card is drawn
// under the CSP it ships with. Pictures come from a fake, never the
// network: a red square for GitHub, nothing for X (the card falls back to
// a letter).
import { createServer } from "node:http";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { deflateSync } from "node:zlib";
import assert from "node:assert/strict";
import { renderWall, cards } from "./credits.mjs";
import { page as cardPage } from "./cards.js";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });
const data = JSON.parse(await readFile(process.env.WALL_JSON || new URL("contributors.json", pub), "utf8"));
const rp = JSON.parse(await readFile(process.env.REPLAY_JSON || new URL("contributors/replay.json", pub), "utf8"));
const times = Object.fromEntries(rp.v.map((v, i) => [v, rp.t0 + rp.t[i] * 60]));
const all = new Map(cards(data.people, times, data.plugins).map((c) => [c.id, c]));
const tables = Object.fromEntries(["en", "zh", "ja"].map((l) => [l, renderWall(data, l)]));

// a 64px red PNG, made here
function png(n, rgb) {
  const crc = (b) => { let c = ~0; for (const x of b) { c ^= x; for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1)); } return ~c >>> 0; };
  const chunk = (t, d) => { const b = Buffer.alloc(12 + d.length); b.writeUInt32BE(d.length); b.write(t, 4); d.copy(b, 8); b.writeUInt32BE(crc(b.subarray(4, 8 + d.length)), 8 + d.length); return b; };
  const ih = Buffer.alloc(13); ih.writeUInt32BE(n); ih.writeUInt32BE(n, 4); ih[8] = 8; ih[9] = 2;
  const row = Buffer.concat([Buffer.from([0]), Buffer.concat(Array(n).fill(Buffer.from(rgb)))]);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ih), chunk("IDAT", deflateSync(Buffer.concat(Array(n).fill(row)))), chunk("IEND", Buffer.alloc(0))]);
}
const RED = png(64, [200, 40, 40]);

const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png" };
const env = { ASSETS: { fetch: async (r) => {
  const m = new URL(r.url).pathname.match(/^\/contributors\/c\/(.+)\.json$/);
  const c = m && all.get(decodeURIComponent(m[1]));
  return c ? Response.json(c) : new Response("", { status: 404 });
} } };
const server = createServer(async (req, res) => {
  const url = new URL(req.url, "http://x");
  if (url.pathname.startsWith("/c/")) {
    const got = await cardPage(new Request("https://usemagpie.ai" + req.url, { headers: { "Accept-Language": req.headers["accept-language"] || "" } }), env);
    res.writeHead(got.status, Object.fromEntries(got.headers));
    res.end(Buffer.from(await got.arrayBuffer()));
    return;
  }
  let p = decodeURIComponent(url.pathname).replace(/^\/+/, "");
  if (!/\.\w+$/.test(p)) p += ".html";
  try {
    let body = await readFile(new URL(p, pub));
    const m = p.match(/^docs\/(?:(zh|ja)\/)?contributors\.html$/);
    if (m) body = String(body).replace(/<div id="wall">[\s\S]*?<\/div>/, () => `<div id="wall">${tables[m[1] || "en"]}</div>`);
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
  // the last route added is asked first: the catch-all goes in first
  await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => r.abort());
  await ctx.route(/^https:\/\/avatars\.githubusercontent\.com\//, (r) => r.fulfill({ status: 200, contentType: "image/png", headers: { "access-control-allow-origin": "*" }, body: RED }));
  await ctx.route(/^https:\/\/pbs\.twimg\.com\//, (r) => r.fulfill({ status: 404, body: "" }));
}

// one of each finish (card.js tierOf): black gold at ten lines or more,
// platinum at three, gold below. The CJK one is found by what it needs,
// a Chinese name and id on a platinum card, not by name: 小八 was it until
// b751729b6a joined them to isdoge
const GH = all.get("xiaozhu1337"), XP = all.get("tmr11235"), CJK = [...all.values()].find((c) => /^[\u3400-\u9fff]+$/.test(c.id) && c.name === c.id && !c.count && c.lines.length >= 3 && c.lines.length < 10);
const GOLD = [...all.values()].find((c) => c.github && c.lines.length === 1 && !c.count);
assert.ok(GH && XP && CJK && GOLD, "the cards this test reads aren't in the data");
const TIERS = new Map([[GH, "black"], [XP, "black"], [CJK, "plat"], [GOLD, "gold"]]);
const words = { en: ["Turn over", "Copied", "Card"], zh: ["翻面", "已复制", "贡献卡"], ja: ["裏返す", "コピーしました", "カード"] };
let fails = 0, runs = 0;

// what the front canvas shows at a point of the card's own units
const pixel = (page, sel, x, y) => page.$eval(sel, (cv, [x, y]) => {
  const k = cv.width / 1000;
  return Array.from(cv.getContext("2d").getImageData(Math.round(x * k), Math.round(y * k), 1, 1).data);
}, [x, y]);

for (const [ename, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  const browser = await engine.launch();
  for (const width of [1280, 390]) {
    for (const [lang, [flip, copied, link]] of Object.entries(words)) {
      for (const who of [GH, XP, CJK, GOLD]) {
        if (who !== GH && (width !== 1280 || lang !== "en") && !(who === CJK && lang === "zh")) continue;
        const tier = TIERS.get(who);
        const name = `${ename} ${width} ${lang} ${who.id}`;
        runs++;
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, locale: lang, acceptDownloads: true, deviceScaleFactor: 2 });
        await fakePictures(ctx);
        if (ename === "chromium") await ctx.grantPermissions(["clipboard-read", "clipboard-write"], { origin: base });
        const page = await ctx.newPage();
        if (process.env.CARD_FRAME_MS) await page.addInitScript((ms) => {
          window.requestAnimationFrame = (cb) => setTimeout(() => cb(performance.now()), ms);
          window.cancelAnimationFrame = (id) => clearTimeout(id);
        }, Number(process.env.CARD_FRAME_MS));
        const errors = [];
        page.on("pageerror", (e) => errors.push(String(e)));
        page.on("console", (m) => { if (m.type() === "error" && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
        try {
          const res = await page.goto(`${base}/c/${encodeURIComponent(who.id)}?lang=${lang}`, { waitUntil: "load" });
          assert.equal(res.status(), 200);
          await page.waitForSelector(".cc-card[data-ready]", { timeout: 5000 });
          await page.waitForFunction(() => !document.querySelector(".cc-stage").getAnimations().length);
          assert.equal(await page.getAttribute(".cc-card", "aria-label"), flip);
          // drawn at the screen's pixels, the card's ratio
          const dims = await page.$eval(".cc-front canvas", (cv) => ({ w: cv.width, h: cv.height, cw: cv.clientWidth, ch: cv.clientHeight }));
          assert.ok(Math.abs(dims.w - dims.cw * 2) <= 1, `canvas not at the screen's pixels: ${JSON.stringify(dims)}`);
          assert.ok(Math.abs(dims.cw / dims.ch - 1000 / 631) < 0.01, `not a card's ratio: ${JSON.stringify(dims)}`);
          // and shown at that size at rest, pixel for pixel: lifted by its
          // thickness under the stage's perspective, the face showed 0.14%
          // wider, and Chrome resampled the whole drawing, blurred (cxzlw)
          const atRest = () => page.$eval(".cc-front canvas", (cv) => cv.getBoundingClientRect().width / cv.clientWidth);
          let shown = await atRest();
          assert.ok(Math.abs(shown - 1) < 1e-4, `the card at rest shows at ${shown} of its size`);
          // the corner is cut round
          assert.equal((await pixel(page, ".cc-front canvas", 2, 2))[3], 0, "the corner isn't round");
          // and so is every layer over it: WebKit composites a canvas and
          // what is drawn over it apart from the face, unclipped by its
          // rounded overflow, and on iPad the foil showed square black corners
          const square = await page.$$eval(".cc-face > *", (els) => els.filter((el) => getComputedStyle(el).borderTopLeftRadius !== getComputedStyle(el.parentElement).borderTopLeftRadius).map((el) => el.className || el.tagName));
          assert.deepEqual(square, [], "a layer of a face isn't rounded as the face is");
          const foilCorner = await page.$eval(".cc-front .cc-foil", (f) => {
            const cv = document.createElement("canvas");
            cv.width = f.width; cv.height = f.height;
            const x = cv.getContext("2d");
            x.drawImage(f, 0, 0);
            return Array.from(x.getImageData(2, 2, 1, 1).data);
          }).catch(() => null);
          if (foilCorner) assert.equal(foilCorner[3], 0, `the foil isn't clear past the round corner: ${foilCorner}`);
          // the shadow lies flat on the stage, outside the card's 3D: inside
          // it, the turning card passed through its plane and went behind it,
          // a black band across a platinum or gold card mid-turn
          assert.ok(await page.evaluate(() => !document.querySelector(".cc-card .cc-ground") && !!document.querySelector(".cc-stage > .cc-ground")), "the card's shadow is inside its 3D");
          // its finish: the card says which, and its body is that metal
          assert.ok(await page.$eval(".cc-card", (el, t) => el.classList.contains("cc-" + t), tier), `not a ${tier} card`);
          const K = await page.evaluate((t) => { const k = window.magpieCard.FINISH[t]; return { body: k.body, chip: k.chip[0] }; }, tier);
          const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
          const near = (px, h, d) => rgb(h).every((v, i) => Math.abs(px[i] - v) <= d);
          const bodyPx = await pixel(page, ".cc-front canvas", 500, 20);
          assert.ok(near(bodyPx, K.body, 40) && bodyPx[3] === 255, `the body isn't ${tier} metal (${K.body}): ${bodyPx}`);
          // black gold's rim is black, as its anodizing goes round the edge:
          // the bevel's hairline catches white light, not gold
          if (tier === "black") {
            for (const x of [300, 500, 700]) {
              const rim = await pixel(page, ".cc-front canvas", x, 1.5);
              assert.ok(rim[0] - rim[2] <= 2, `the black card's rim is gold at ${x}: ${rim}`);
            }
          }
          // the foil's rainbow is the seal's, a hologram's; everywhere else
          // it is mostly the metal's own light, the spectrum only showing
          // through: past the seal, no point of it has green or blue over
          // red by more than about half what the seal has
          const hue = await page.$eval(".cc-front .cc-foil", (f) => {
            const cv = document.createElement("canvas");
            cv.width = f.width; cv.height = f.height;
            const x = cv.getContext("2d");
            x.drawImage(f, 0, 0);
            const d = x.getImageData(0, 0, cv.width, cv.height).data;
            // the seal (card.js SEAL, in a side's 1000 units)
            const k = cv.width / 1000, [sx, sy, sr] = [876, 219, 60].map((v) => v * k);
            let out = 0, seal = 0;
            for (let i = 0; i < d.length; i += 4) {
              if (!d[i + 3]) continue;
              const p = i / 4, px = p % cv.width, py = Math.floor(p / cv.width);
              const v = Math.max(d[i + 1] - d[i], d[i + 2] - d[i]);
              if (Math.hypot(px - sx, py - sy) <= sr + 2 * k) seal = Math.max(seal, v);
              else out = Math.max(out, v);
            }
            return { out, seal };
          }).catch(() => null);
          if (hue !== null) {
            assert.ok(hue.out <= hue.seal * 0.6, `the foil past the seal is as coloured as the seal: ${hue.out} of ${hue.seal}`);
            assert.ok(hue.seal >= 40, `the seal's foil shows no hologram's colours: ${hue.seal}`);
          }
          // the picture: GitHub's in its colours (the fake is red), X's a letter
          const face = await pixel(page, ".cc-front canvas", 64 + 22, 176 + 12);
          if (who.github) assert.ok(face[0] > 140 && face[0] > 2.5 * face[1] && face[0] > 2.5 * face[2], `the picture isn't drawn in its colours: ${face}`);
          else assert.ok(near(face, K.chip, 40), `a missing picture isn't left as the chip (${K.chip}): ${face}`);
          // everything credited is listed as text
          assert.equal(await page.locator(".cc-list li").count(), who.lines.length);
          if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-${who.id}-front.png` });
          // which side the screen shows: the front's wordmark is light where
          // the back's stripe is dark, either way round
          let sides = 0;
          const side = async () => {
            const shot = (await page.locator(".cc-card").screenshot(shots ? { path: `${shots}/${ename}-${width}-${lang}-${who.id}-side${++sides}.png` } : {})).toString("base64");
            return page.evaluate(async ([b64, body]) => {
              const im = new Image();
              im.src = "data:image/png;base64," + b64;
              await im.decode();
              const cv = document.createElement("canvas");
              cv.width = im.width; cv.height = im.height;
              const x = cv.getContext("2d");
              x.drawImage(im, 0, 0);
              let l = 0, r = 0, all = 0;
              for (const [x0, x1] of [[0.13, 0.3], [0.7, 0.87]]) {
                const d = x.getImageData(Math.round(im.width * x0), Math.round(im.height * 0.11), Math.round(im.width * (x1 - x0)), Math.round(im.height * 0.06)).data;
                let n = 0;
                all = d.length / 4;
                for (let i = 0; i < d.length; i += 4) if (Math.abs(d[i] + d[i + 1] + d[i + 2] - body) > 240) n++;
                if (x0 < 0.5) l = n; else r = n;
              }
              // the back's stripe fills both on a light card (on black
              // gold it is as dark as the body), the wordmark is a few strokes
              if (l > all * 0.6 && r > all * 0.6) return "back";
              return l > 20 ? "front" : r > 20 ? "mirrored front" : "back";
            }, [shot, rgb(K.body).reduce((a, b) => a + b)]);
          };
          let seen = await side();
          assert.equal(seen, "front", `at first the screen shows the ${seen}`);
          // turns over, and back
          // Every pose of the turn, held while it is read: the page's clock
          // is Playwright's, so the turn steps 16ms at a time however busy
          // the machine is. Judged from the frames rAF happened to deliver,
          // a busy browser could skip the whole edge-on part of the turn,
          // where the shadow is narrowest (#8569).
          await page.clock.install({ time: 0 });
          await page.clock.pauseAt(60_000);
          await page.click(".cc-card");
          assert.equal(await page.getAttribute(".cc-card", "aria-pressed"), "true");
          const fr = [];
          let midShot = shots;
          for (let elapsed = 0; elapsed < 15000; elapsed += 16) {
            await page.clock.runFor(16);
            const frame = await page.evaluate(() => {
              const q = (s) => document.querySelector(s);
              const flip = q(".cc-flip"), card = q(".cc-card");
              const transform = (el) => new DOMMatrix(getComputedStyle(el).transform);
              const m = transform(flip);
              return {
                m11: m.m11, lift: m.m43, sx: transform(q(".cc-ground")).m11,
                past: card.classList.contains("cc-past"), turning: card.classList.contains("cc-turning"),
                dimBack: +q(".cc-back").style.getPropertyValue("--dim"),
                glareFront: +q(".cc-front").style.getPropertyValue("--glare"),
                edge: flip.style.getPropertyValue("--edge"),
              };
            });
            fr.push(frame);
            if (midShot && Math.abs(frame.m11) < 0.4) {
              await page.locator(".cc-stage").screenshot({ path: `${shots}/${ename}-${width}-${lang}-${who.id}-mid.png` });
              midShot = false;
            }
            if (!frame.turning) break;
          }
          await page.clock.resume();
          const last = fr.at(-1);
          assert.ok(!last.turning && last.m11 < -0.999, `not turned over: ${last.m11}`);
          // the light follows the turn: the card lifts and its shadow narrows,
          // a glare crosses the front as it swings toward the light (above
          // right), and the back comes round dark, turned from it, and lights
          // up as it faces the screen
          // (the turn is fastest edge-on, so a frame may never land within a few
          // degrees of it: look at the first part of the back's way round,
          // as far as the back is still shaded over 0.2, to about -0.9, so a
          // busy machine's sparse frames still land in it)
          const edge = fr.filter((f) => f.past && f.m11 > -0.88);
          assert.ok(edge.length && Math.max(...edge.map((f) => f.dimBack)) > 0.2, `the back doesn't come round dark: ${edge.map((f) => f.dimBack)}`);
          assert.ok(last.dimBack < 0.1, `the back stays dark: ${last.dimBack}`);
          assert.ok(Math.max(...fr.map((f) => f.glareFront)) > 0.15, "no glare crosses the front");
          assert.ok(Math.min(...fr.map((f) => f.sx)) < 0.5, "the shadow doesn't narrow");
          assert.ok(Math.max(...fr.map((f) => f.lift)) > 10, "the card doesn't lift to turn");
          // and its thickness, seen as it turns, is black too
          if (tier === "black") {
            const sides = fr.map((f) => (f.edge.match(/\d+/g) || []).map(Number)).filter((c) => c.length === 3);
            assert.ok(sides.length && sides.every((c) => Math.max(...c) <= 70 && Math.max(...c) - Math.min(...c) <= 6), `the black card's edge isn't black: ${[...new Set(fr.map((f) => f.edge))].slice(0, 4)}`);
          }
          if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-${who.id}-back.png` });
          seen = await side();
          assert.equal(seen, "back", `turned over, the screen shows the ${seen}`);
          await page.click(".cc-card");
          assert.equal(await page.getAttribute(".cc-card", "aria-pressed"), "false");
          await page.waitForFunction(() => new DOMMatrix(getComputedStyle(document.querySelector(".cc-flip")).transform).m11 > 0.999, null, { timeout: 15000 });
          seen = await side();
          assert.equal(seen, "front", `turned back, the screen shows the ${seen}`);
          // and lies flat again once the mouse has left it
          await page.mouse.move(1, 1);
          await page.waitForFunction(() => document.querySelector(".cc-stage").classList.contains("cc-rest"), null, { timeout: 5000 });
          shown = await atRest();
          assert.ok(Math.abs(shown - 1) < 1e-4, `turned and back, the card at rest shows at ${shown} of its size`);
          // saves both sides as one picture
          const [dl] = await Promise.all([page.waitForEvent("download"), page.click(".cc-save")]);
          assert.equal(dl.suggestedFilename(), `magpie-card-${who.id}.png`);
          const file = await readFile(await dl.path());
          assert.equal(file.toString("latin1", 1, 4), "PNG");
          // with room around both sides, on the link preview's ground
          assert.deepEqual([file.readUInt32BE(16), file.readUInt32BE(20)], [(1000 + 208) * 2, (631 * 2 + 56 + 208) * 2]);
          const saved = await page.evaluate(async (b64) => {
            const im = new Image();
            im.src = "data:image/png;base64," + b64;
            await im.decode();
            const cv = document.createElement("canvas");
            cv.width = im.naturalWidth;
            cv.height = im.naturalHeight;
            const x = cv.getContext("2d");
            x.drawImage(im, 0, 0);
            const at = (px, py) => Array.from(x.getImageData(px, py, 1, 1).data);
            // the corners, and the margin left of the cards, down its length
            return { corners: [at(4, 4), at(cv.width - 5, 4), at(4, cv.height - 5), at(cv.width - 5, cv.height - 5)],
              left: Array.from({ length: 600 }, (_, i) => at(100, 20 + i * 4)[1]) };
          }, file.toString("base64"));
          for (const px of saved.corners) assert.ok(px[3] === 255 && px.slice(0, 3).every((v) => v >= 24 && v <= 46), `the saved picture's corner is not the ground: ${px}`);
          assert.ok(Math.max(...saved.left) - Math.min(...saved.left) >= 3, `the saved picture's ground carries no rosette: ${Math.min(...saved.left)}..${Math.max(...saved.left)}`);
          if (shots && width === 1280) await (await import("node:fs/promises")).writeFile(`${shots}/${ename}-${lang}-${who.id}-saved.png`, file);
          // copies its link
          if (ename === "chromium") {
            await page.click(".cc-copy");
            await page.waitForFunction((t) => document.querySelector(".cc-copy").textContent === t, copied);
            assert.equal(await page.evaluate(() => navigator.clipboard.readText()), `https://usemagpie.ai/c/${encodeURIComponent(who.id)}`);
          }
          // tilts under a mouse (not on a phone's width, where none is)
          if (width === 1280) {
            const box = await page.locator(".cc-card").boundingBox();
            await page.mouse.move(box.x + box.width * 0.9, box.y + box.height * 0.2);
            await page.waitForTimeout(350);
            const ry = await page.$eval(".cc-card", (el) => el.style.getPropertyValue("--ry"));
            assert.ok(parseFloat(ry) > 5, `doesn't tilt: ${ry}`);
            if (shots) await page.screenshot({ path: `${shots}/${ename}-${lang}-${who.id}-tilt.png` });
            await page.mouse.move(2, 2);
          }
          assert.deepEqual(errors, []);
        } catch (e) {
          fails++;
          console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}${errors.length ? ` (page: ${errors.join(" | ")})` : ""}`);
          await ctx.close();
          continue;
        }
        await ctx.close();
        console.log(`ok ${name}`);
      }
    }

    // the wall: a link to the card on the row landed on, a row pointed at,
    // and the rows a search narrows to
    for (const [lang, [, , link]] of Object.entries(words)) {
      const name = `${ename} ${width} ${lang} wall`;
      runs++;
      const ctx = await browser.newContext({ viewport: { width, height: 800 } });
      await fakePictures(ctx);
      const page = await ctx.newPage();
      try {
        const dir = lang === "en" ? "/docs/" : `/docs/${lang}/`;
        await page.goto(`${base}${dir}contributors#${XP.id}`, { waitUntil: "load" });
        const a = page.locator(`#${XP.id} .cw-card`);
        assert.equal(await a.getAttribute("href"), `/c/${XP.id}`);
        assert.equal(await a.textContent(), link);
        const before = await page.$eval(`#${XP.id}`, (el) => el.offsetHeight);
        // pinned by id: the row gets data-card once pointed at
        const oid = await page.locator("table.cw tbody tr:not([data-card])").nth(3).getAttribute("id");
        const other = page.locator(`[id="${oid}"]`);
        const h0 = await other.evaluate((el) => el.offsetHeight);
        await other.hover();
        assert.equal(await page.locator(`[id="${oid}"] .cw-card`).count(), 1, "no link on the row pointed at");
        const h1 = await other.evaluate((el) => [el.offsetHeight, el.cells[0].offsetWidth, el.querySelector(".cw-who > div").innerHTML]);
        assert.equal(h1[0], h0, `the row pointed at changed height: ${h0} → ${JSON.stringify(h1)}`);
        assert.ok(before > 0);
        await page.fill("#cw-q", GH.name);
        const shown = await page.locator("table.cw tbody tr:not([hidden])").count();
        assert.ok(shown >= 1 && shown <= 50);
        assert.equal(await page.locator("table.cw tbody tr:not([hidden]) .cw-card").count(), shown, "a row the search narrowed to has no link");
        if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-wall.png` });
        await page.click(`[id="${GH.id}"] .cw-card`);
        await page.waitForSelector(".cc-card[data-ready]");
        assert.match(page.url(), new RegExp(`/c/${GH.id}$`));
      } catch (e) {
        fails++;
        console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}`);
        await ctx.close();
        continue;
      }
      await ctx.close();
      console.log(`ok ${name}`);
    }
  }

  // the card's shadow on the ground stays off the buttons under it, in
  // either theme, at rest and tilted toward them: the buttons' row looks
  // the same with the shadow as without it
  for (const width of [1280, 390]) {
    for (const theme of ["light", "dark"]) {
      const name = `${ename} ${width} ${theme} shadow`;
      runs++;
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, deviceScaleFactor: 2 });
      await fakePictures(ctx);
      const page = await ctx.newPage();
      try {
        await page.goto(`${base}/c/${encodeURIComponent(GH.id)}`, { waitUntil: "load" });
        await page.waitForSelector(".cc-card[data-ready]");
        await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);
        const settled = () => page.waitForFunction(() => !document.querySelector(".cc-stage").getAnimations({ subtree: true }).length);
        await settled();
        const acts = await page.locator(".cc-acts").boundingBox();
        const card = await page.locator(".cc-card").boundingBox();
        const clip = { x: 0, y: acts.y, width, height: acts.height };
        const ground = (on) => page.evaluate((on) => { document.querySelector(".cc-ground").style.visibility = on ? "" : "hidden"; }, on);
        for (const [how, at] of [["at rest", [2, 2]], ["tilted", [card.x + card.width / 2, card.y + card.height + 20]]]) {
          await page.mouse.move(...at);
          await settled();
          const withIt = await page.screenshot({ clip });
          await ground(false);
          const without = await page.screenshot({ clip });
          await ground(true);
          if (shots && !withIt.equals(without)) await writeFile(`${shots}/${ename}-${width}-${theme}-shadow-${how.replace(" ", "-")}.png`, withIt);
          assert.ok(withIt.equals(without), `the card's shadow falls on the buttons ${how}`);
        }
        // the card lies on the link preview's ground in either theme: dark
        // graphite cut with the rosette, all round the card and wide as the
        // window
        const band = await page.evaluate(() => {
          const cv = document.querySelector(".cc-pattern"), b = cv.getBoundingClientRect();
          const x = cv.getContext("2d"), k = cv.width / b.width;
          const at = (px, py) => Array.from(x.getImageData(Math.round(px * k), Math.round(py * k), 1, 1).data);
          const s = document.querySelector(".cc-stage").getBoundingClientRect(), c = document.querySelector(".cc-card").getBoundingClientRect();
          return { w: b.width, top: b.top, bottom: b.bottom, stage: [s.top, s.bottom], corner: at(3, 3),
            ring: Array.from({ length: 300 }, (_, i) => at(4 + i * ((b.width - 8) / 300), c.top - b.top - 12)[1]) };
        });
        assert.equal(band.w, width);
        assert.ok(band.top <= 0 && band.bottom >= band.stage[1], `the ground doesn't hold the stage: ${band.top}..${band.bottom} vs ${band.stage}`);
        assert.ok(band.corner[3] === 255 && band.corner.slice(0, 3).every((v) => v >= 24 && v <= 46), `the page's ground is not dark graphite: ${band.corner}`);
        assert.ok(Math.max(...band.ring) - Math.min(...band.ring) >= 3, `the page's ground carries no rosette: ${Math.min(...band.ring)}..${Math.max(...band.ring)}`);
        if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${theme}-shadow.png` });
      } catch (e) {
        fails++;
        console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}`);
        await ctx.close();
        continue;
      }
      await ctx.close();
      console.log(`ok ${name}`);
    }
  }

  // the link preview's picture, as headless Chrome on Cloudflare reads it
  // (cards.js browserShot): ?og leaves a 2400x1260 JPEG in window.__og
  for (const who of [GH, CJK, GOLD]) {
    const name = `${ename} preview picture ${who.id}`;
    runs++;
    try {
      // a link preview's reader asks for English, whatever the machine's language
      const ctx = await browser.newContext({ locale: "en-US" });
      await fakePictures(ctx);
      const page = await ctx.newPage();
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.goto(`${base}/c/${encodeURIComponent(who.id)}`);
      const meta = await page.getAttribute('meta[property="og:image"]', "content");
      assert.match(meta, new RegExp(`^https://usemagpie\\.ai/c/${encodeURIComponent(who.id).replace(/%/g, "%")}/og\\.jpg\\?lang=en&v=[0-9a-f]{12}$`));
      assert.equal(await page.getAttribute('meta[name="twitter:card"]', "content"), "summary_large_image");
      await page.goto(`${base}/c/${encodeURIComponent(who.id)}?og=1&lang=zh`);
      await page.waitForFunction(() => typeof window.__og === "string", null, { timeout: 15000 });
      const got = await page.evaluate(async () => {
        const im = new Image();
        im.src = window.__og;
        await im.decode();
        const cv = document.createElement("canvas");
        cv.width = im.naturalWidth; cv.height = im.naturalHeight;
        const x = cv.getContext("2d");
        x.drawImage(im, 0, 0);
        const at = (px, py) => Array.from(x.getImageData(px, py, 1, 1).data.slice(0, 3));
        return { w: im.naturalWidth, h: im.naturalHeight, corner: at(20, 20), middle: at(im.width / 2, im.height / 2),
          // the ground left of the card, across the rosette's outer rings
          left: Array.from({ length: 360 }, (_, i) => at(10 + i, im.height / 2)[1]), type: window.__og.slice(0, 23) };
      });
      assert.equal(got.type, "data:image/jpeg;base64,");
      assert.deepEqual([got.w, got.h], [2400, 1260]);
      // the ground is dark graphite (#1e1e24) cut with the card's guilloché,
      // with no shadow around the card
      assert.ok(got.corner.every((v) => v >= 24 && v <= 46), `the ground is dark graphite: ${got.corner}`);
      assert.ok(Math.max(...got.left) - Math.min(...got.left) >= 3, `the ground carries the rosette: ${Math.min(...got.left)}..${Math.max(...got.left)}`);
      // the card in its own metal
      const body = await page.evaluate((t) => window.magpieCard.FINISH[t].body, TIERS.get(who));
      const lum = (v) => v.reduce((a, b) => a + b) / 3;
      const want = lum([1, 3, 5].map((i) => parseInt(body.slice(i, i + 2), 16)));
      assert.ok(Math.abs(lum(got.middle) - want) < 60, `the card isn't its metal (${body}): ${got.middle}`);
      assert.deepEqual(errors, []);
      if (shots) await writeFile(`${shots}/${ename}-og-${who.id}.jpg`, Buffer.from((await page.evaluate(() => window.__og)).split(",")[1], "base64"));
      await ctx.close();
      console.log(`ok ${name}`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}`);
    }
  }

  // no such card; script off; reduced motion
  {
    const name = `${ename} gone, script off, still`;
    runs++;
    let ok = true;
    try {
      let ctx = await browser.newContext();
      let page = await ctx.newPage();
      const res = await page.goto(`${base}/c/nobody-at-all?lang=zh`);
      assert.equal(res.status(), 404);
      assert.equal(await page.getAttribute(".cc-gone a", "href"), "/docs/zh/contributors");
      await ctx.close();
      ctx = await browser.newContext({ javaScriptEnabled: false });
      page = await ctx.newPage();
      await page.goto(`${base}/c/${XP.id}`);
      assert.equal(await page.locator(".cc-stage").isVisible(), false, "a blank card shows with script off");
      assert.equal(await page.locator(".cc-list li").count(), XP.lines.length);
      await ctx.close();
      ctx = await browser.newContext({ reducedMotion: "reduce" });
      await fakePictures(ctx);
      page = await ctx.newPage();
      await page.goto(`${base}/c/${GH.id}`);
      await page.waitForSelector(".cc-card[data-ready]");
      await page.click(".cc-card");
      // the fade's end, not a time: a busy machine runs it late
      await page.waitForFunction(() => document.querySelector(".cc-card").classList.contains("cc-flipped") && !document.querySelector(".cc-back").getAnimations().length);
      const o = await page.$eval(".cc-back", (el) => [getComputedStyle(el).opacity, new DOMMatrix(getComputedStyle(el.parentNode).transform).m11]);
      assert.deepEqual(o, ["1", 1], "reduced motion turns the card rather than fading");
      await ctx.close();
    } catch (e) {
      fails++;
      ok = false;
      console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}`);
    }
    if (ok) console.log(`ok ${name}`);
  }
  await browser.close();
}
server.close();
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
