// A contributor's card (/c/<id>: cards.js, public/card.js) and the wall's
// links to it, in real browsers: Chromium and WebKit, 1280 and 390 wide,
// each language, with script off and with reduced motion. Not a
// *.test.mjs, so CI's `node --test site/*.test.mjs` leaves it out; run it
// by hand where Playwright is on NODE_PATH, with WALL_JSON and REPLAY_JSON
// as wall.browser.mjs takes them:
//   node site/card.browser.mjs [screenshot-dir]
// CARD_FRAME_MS=60 gives the page a busy browser's frames, 60ms apart.
// Pages come from cards.js page(), headers and all, so the card is drawn
// under the CSP it ships with. Nothing is asked of the network.
import { createServer } from "node:http";
import { readFile, mkdir, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { renderWall, cards } from "./credits.mjs";
import { page as cardPage } from "./cards.js";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
// ENGINE=chromium or webkit runs that one alone, so the two can run side by side
const engines = [["chromium", chromium], ["webkit", webkit]].filter(([n]) => !process.env.ENGINE || n === process.env.ENGINE);
assert.ok(engines.length, "ENGINE is chromium or webkit");
const pub = new URL("./public/", import.meta.url);
const shots = process.argv[2];
if (shots) await mkdir(shots, { recursive: true });
const data = JSON.parse(await readFile(process.env.WALL_JSON || new URL("contributors.json", pub), "utf8"));
const rp = JSON.parse(await readFile(process.env.REPLAY_JSON || new URL("contributors/replay.json", pub), "utf8"));
const times = Object.fromEntries(rp.v.map((v, i) => [v, rp.t0 + rp.t[i] * 60]));
const all = new Map(cards(data.people, times, data.plugins).map((c) => [c.id, c]));
const tables = Object.fromEntries(["en", "zh", "ja"].map((l) => [l, renderWall(data, l)]));

const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png", woff2: "font/woff2" };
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

// a card asks for nothing but its own site's files: anything else is
// stopped, and named at the end
const outside = new Set();
async function shut(ctx) {
  await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => {
    // (the contributors page, where the links are tried, shows pictures)
    if (new URL(r.request().frame().url()).pathname.startsWith("/c/")) outside.add(r.request().url());
    return r.abort();
  });
}

// one of each tier (card.js tierOf): night at ten lines or more, moon
// at three, snow below. The CJK one is found by what it needs, a
// Chinese name and id on a moon card, not by name: 小八 was it until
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
// the ground's colour there: the mean of a square, since its grain, random
// on each page, takes any one pixel a few levels off
const ground = (page, sel, x, y) => page.$eval(sel, (cv, [x, y]) => {
  const k = cv.width / 1000, d = cv.getContext("2d").getImageData(Math.round(x * k) - 8, Math.round(y * k) - 8, 16, 16).data;
  return [0, 1, 2, 3].map((c) => Math.round(d.reduce((a, v, i) => (i % 4 === c ? a + v : a), 0) / 256));
}, [x, y]);

// how far the brightness of the back spreads over a piece of it
const spread = (page, x, y, w, h) => page.$eval(".cc-back canvas", (cv, [x, y, w, h]) => {
  const k = cv.width / 1000, d = cv.getContext("2d").getImageData(Math.round(x * k), Math.round(y * k), Math.round(w * k), Math.round(h * k)).data;
  let lo = 255, hi = 0;
  for (let i = 0; i < d.length; i += 4) { lo = Math.min(lo, d[i]); hi = Math.max(hi, d[i]); }
  return hi - lo;
}, [x, y, w, h]);

for (const [ename, engine] of engines) {
  const browser = await engine.launch();
  for (const width of [1280, 390]) {
    for (const [lang, [flip, copied, link]] of Object.entries(words)) {
      for (const who of [GH, XP, CJK, GOLD]) {
        if (who !== GH && (width !== 1280 || lang !== "en") && !(who === CJK && lang === "zh")) continue;
        const tier = TIERS.get(who);
        const name = `${ename} ${width} ${lang} ${who.id}`;
        runs++;
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, locale: lang, acceptDownloads: true, deviceScaleFactor: 2 });
        await shut(ctx);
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
          // the lettering is in the card's own serif, both its weights, let
          // in by the page's CSP (font-src), not the system's
          const faces = await page.evaluate(() => [...document.fonts].filter((f) => f.family.replace(/"/g, "") === "Newsreader" && f.status === "loaded").map((f) => f.weight).sort());
          assert.deepEqual(faces, ["300", "400"], "the card's serif didn't load");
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
          // the shadow lies flat on the stage, outside the card's 3D: inside
          // it, the turning card passed through its plane and went behind it,
          // a black band across a light card mid-turn
          assert.ok(await page.evaluate(() => !document.querySelector(".cc-card .cc-ground") && !!document.querySelector(".cc-stage > .cc-ground")), "the card's shadow is inside its 3D");
          // its tier and edition: the card says which, and its front is
          // that edition's paper above the bird and the lettering
          assert.ok(await page.$eval(".cc-card", (el, t) => el.classList.contains("cc-" + t), tier), `not a ${tier} card`);
          const ed = await page.evaluate(() => [...document.querySelector(".cc-card").classList].map((c) => c.slice(3)).find((c) => c in window.magpieCard.EDITION));
          assert.ok(ed, "the card names no edition");
          if (tier === "black") assert.equal(ed, "night");
          if (tier === "plat") assert.equal(ed, "moon");
          if (tier === "gold") assert.equal(ed, "snow");
          const K = await page.evaluate((e) => window.magpieCard.EDITION[e], ed);
          const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
          const near = (px, h, d) => rgb(h).every((v, i) => Math.abs(px[i] - v) <= d);
          const skyPx = await ground(page, ".cc-front canvas", 500, 20);
          assert.ok(near(skyPx, K.sky, 12) && skyPx[3] === 255, `the front isn't ${ed}'s paper (${K.sky}): ${skyPx}`);
          // the bird stands free: nothing round it, only the paper to
          // either side, over it and between it and the name; and nothing in
          // its beak (it carried a ring there: the last three)
          for (const [px, py] of [[250, 200], [750, 200], [330, 90], [670, 330], [500, 385], [638, 174], [662, 150], [655, 167]]) {
            const free = await ground(page, ".cc-front canvas", px, py);
            assert.ok(near(free, K.sky, 14), `something stands by the bird at ${px},${py}: ${free}`);
          }
          // the back: the wing's metal over its top right, and the paper
          // left alone at its lower left
          const wing = await spread(page, 820, 60, 120, 120), bare = await spread(page, 60, 470, 120, 100);
          assert.ok(wing > (ed === "snow" ? 28 : 90), `no wing on the back: its brightness spreads over ${wing}`);
          assert.ok(bare < 26, `the back's lower left isn't left alone: ${bare}`);
          // everything credited is listed as text
          assert.equal(await page.locator(".cc-list li").count(), who.lines.length);
          if (shots) await page.screenshot({ path: `${shots}/${ename}-${width}-${lang}-${who.id}-front.png` });
          // which side the screen shows: the shot of the card, side by side
          // with the page's own drawings of the front, the front mirrored
          // and the back, is nearest the one it shows
          let sides = 0;
          const side = async () => {
            const shot = (await page.locator(".cc-card").screenshot(shots ? { path: `${shots}/${ename}-${width}-${lang}-${who.id}-side${++sides}.png` } : {})).toString("base64");
            return page.evaluate(async (b64) => {
              const im = new Image();
              im.src = "data:image/png;base64," + b64;
              await im.decode();
              const gw = 100, gh = 63;
              const grid = (draw) => {
                const cv = document.createElement("canvas");
                cv.width = gw; cv.height = gh;
                const x = cv.getContext("2d");
                draw(x);
                return x.getImageData(0, 0, gw, gh).data;
              };
              const seen = grid((x) => x.drawImage(im, 0, 0, gw, gh));
              const f = document.querySelector(".cc-front canvas"), b = document.querySelector(".cc-back canvas");
              const ways = {
                front: grid((x) => x.drawImage(f, 0, 0, gw, gh)),
                "mirrored front": grid((x) => { x.translate(gw, 0); x.scale(-1, 1); x.drawImage(f, 0, 0, gw, gh); }),
                back: grid((x) => x.drawImage(b, 0, 0, gw, gh)),
              };
              const off = (d) => {
                let n = 0;
                // the corners, past the round, are left out
                for (let i = 0; i < d.length; i += 4) if (d[i + 3] === 255) n += Math.abs(d[i] - seen[i]) + Math.abs(d[i + 1] - seen[i + 1]) + Math.abs(d[i + 2] - seen[i + 2]);
                return n;
              };
              return Object.entries(ways).map(([k, d]) => [k, off(d)]).sort((a, b) => a[1] - b[1])[0][0];
            }, shot);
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
          // and the back comes round dark, turned from the light, and lights
          // up as it faces the screen
          // (the turn is fastest edge-on, so a frame may never land within a few
          // degrees of it: look at the first part of the back's way round,
          // as far as the back is still shaded over 0.2, to about -0.9, so a
          // busy machine's sparse frames still land in it)
          const edge = fr.filter((f) => f.past && f.m11 > -0.88);
          assert.ok(edge.length && Math.max(...edge.map((f) => f.dimBack)) > 0.2, `the back doesn't come round dark: ${edge.map((f) => f.dimBack)}`);
          assert.ok(last.dimBack < 0.1, `the back stays dark: ${last.dimBack}`);
          // and no more than that is laid over the drawing: a white glare
          // or sheen on it makes the paper and its metal look like plastic
          const over = await page.evaluate(() => [...document.querySelectorAll(".cc-card, .cc-card *")].flatMap((el) => ["", "::before", "::after"].map((p) => [el, p, getComputedStyle(el, p || null)]))
            .filter(([, p, s]) => (!p || s.content !== "none") && s.display !== "none" && (s.backgroundImage !== "none" || s.mixBlendMode !== "normal" || s.backdropFilter && s.backdropFilter !== "none"))
            .map(([el, p]) => el.className + p));
          assert.deepEqual(over, [], "something shiny is laid over the card");
          assert.ok(Math.min(...fr.map((f) => f.sx)) < 0.5, "the shadow doesn't narrow");
          assert.ok(Math.max(...fr.map((f) => f.lift)) > 10, "the card doesn't lift to turn");
          // and its thickness, seen as it turns, is the night card's black
          if (ed === "night") {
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
          const G = await page.evaluate(() => window.magpieCard.GROUND);
          for (const px of saved.corners) assert.ok(px[3] === 255 && near(px, G, 3), `the saved picture's corner is not the ground (${G}): ${px}`);
          assert.ok(Math.max(...saved.left) - Math.min(...saved.left) <= 2, `the saved picture's ground isn't plain: ${Math.min(...saved.left)}..${Math.max(...saved.left)}`);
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
            // and the light runs over the bird as it does, and is back
            // where it was once the mouse has left. off is how many pixels
            // are more than most levels from the card at rest: WebKit rounds
            // a few of the lettering's a level apart from one time to the
            // next. Looked at now and then, since reading the whole canvas
            // each frame holds the frames up
            await page.evaluate(() => {
              const cv = document.querySelector(".cc-front canvas"), look = () => cv.getContext("2d").getImageData(0, 0, cv.width, cv.height).data, flat = look();
              window.__off = (most) => look().reduce((n, v, i) => n + (Math.abs(v - flat[i]) > most), 0);
            });
            await page.mouse.move(box.x + box.width * 0.9, box.y + box.height * 0.2);
            await page.waitForTimeout(350);
            const ry = await page.$eval(".cc-card", (el) => el.style.getPropertyValue("--ry"));
            assert.ok(parseFloat(ry) > 5, `doesn't tilt: ${ry}`);
            if (shots) await page.screenshot({ path: `${shots}/${ename}-${lang}-${who.id}-tilt.png` });
            const moved = await page.evaluate(() => window.__off(8));
            assert.ok(moved > 5000, `the light on the bird doesn't move as the card tilts: ${moved}`);
            await page.mouse.move(2, 2);
            await page.waitForFunction(() => window.__off(2) === 0, null, { timeout: 20000, polling: 250 });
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
      await shut(ctx);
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
        // and it goes with the pointer; the row landed on keeps its own
        const seen = (id) => page.$eval(`[id="${id}"] .cw-card`, (el) => getComputedStyle(el).opacity);
        assert.equal(await seen(oid), "1", "the link of the row pointed at isn't shown");
        await page.mouse.move(1, 1);
        assert.equal(await seen(oid), "0", "a row the pointer has left keeps its link");
        assert.equal(await seen(XP.id), "1", "the row landed on lost its link");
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
      await shut(ctx);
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
        // the card lies on the page's own plain ground, no pattern drawn
        // behind it in either theme
        assert.equal(await page.locator(".cc-pattern").count(), 0, "a pattern is drawn behind the card");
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
      await shut(ctx);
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
        // the card is 0.8 of the picture's height, in its middle: its sky
        // at the card's (500, 20), over 16 pixels each way: the paper has a
        // grain, which one pixel alone can show
        const s = 0.8 * im.height / 631, cx = (im.width - 1000 * s) / 2, cy = (im.height - 631 * s) / 2;
        const d = x.getImageData(Math.round(cx + 500 * s) - 8, Math.round(cy + 20 * s) - 8, 16, 16).data;
        const sky = [0, 1, 2].map((c) => Math.round(d.reduce((a, v, i) => (i % 4 === c ? a + v : a), 0) / 256));
        return { w: im.naturalWidth, h: im.naturalHeight, corner: at(20, 20), sky,
          left: Array.from({ length: 360 }, (_, i) => at(10 + i, im.height / 2)[1]), type: window.__og.slice(0, 23) };
      });
      assert.equal(got.type, "data:image/jpeg;base64,");
      assert.deepEqual([got.w, got.h], [2400, 1260]);
      // the ground is GROUND, plain, with no shadow around the card
      const near = (px, h, d) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)).every((v, i) => Math.abs(px[i] - v) <= d);
      assert.ok(near(got.corner, "#e8e6e1", 6), `the ground isn't the stone colour: ${got.corner}`);
      assert.ok(Math.max(...got.left) - Math.min(...got.left) <= 4, `the ground isn't plain: ${Math.min(...got.left)}..${Math.max(...got.left)}`);
      // the card in its own edition's sky
      const sky = await page.evaluate(() => { const M = window.magpieCard; return M.EDITION[M.editionOf(JSON.parse(document.getElementById("cc-data").textContent).card)].sky; });
      assert.ok(near(got.sky, sky, 14), `the card isn't its edition's sky (${sky}): ${got.sky}`);
      assert.deepEqual(errors, []);
      if (shots) await writeFile(`${shots}/${ename}-og-${who.id}.jpg`, Buffer.from((await page.evaluate(() => window.__og)).split(",")[1], "base64"));
      await ctx.close();
      console.log(`ok ${name}`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message.replace(/\s+/g, " ").slice(0, 400)}`);
    }
  }

  // a black card's round corners end in the metal of its rim: with its
  // ground under the drawing, a black line showed outside the gold, on both
  // sides. Read along the corner's diagonal, from the page's ground in
  {
    const name = `${ename} corners`;
    runs++;
    try {
      const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2 });
      await shut(ctx);
      const page = await ctx.newPage();
      await page.goto(`${base}/c/${GH.id}`);
      await page.waitForSelector('.cc-card[data-ready="1"]');
      // drawn isn't on the screen yet: a busy machine shows it frames later
      await page.waitForFunction(() => document.querySelector(".cc-stage").classList.contains("cc-rest"), null, { timeout: 15000 });
      await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
      for (const face of ["front", "back"]) {
        if (face === "back") {
          await page.click(".cc-card");
          await page.mouse.move(1, 1);
          await page.waitForFunction(() => document.querySelector(".cc-card").classList.contains("cc-past") && document.querySelector(".cc-stage").classList.contains("cc-rest"), null, { timeout: 15000 });
        }
        const r = await page.evaluate(() => { const b = document.querySelector(".cc-card").getBoundingClientRect(); return { x: b.x, y: b.y, w: b.width }; });
        const n = Math.ceil(r.w * 0.038) + 4;
        const png = await page.screenshot({ clip: { x: Math.floor(r.x) - 3, y: Math.floor(r.y) - 3, width: n, height: n } });
        const least = await page.evaluate(async (b64) => {
          const im = new Image();
          im.src = "data:image/png;base64," + b64;
          await im.decode();
          const cv = document.createElement("canvas"), x = cv.getContext("2d");
          cv.width = im.naturalWidth;
          cv.height = im.naturalHeight;
          x.drawImage(im, 0, 0);
          const d = x.getImageData(0, 0, cv.width, cv.height).data;
          // in each row, what lies between the page's ground and the gold:
          // the darkest of it
          let least = 255;
          for (let j = 0; j < cv.height; j++) {
            let low = 255;
            for (let i = 0; i < cv.width; i++) {
              const k = (j * cv.width + i) * 4, [r, g, b] = [d[k], d[k + 1], d[k + 2]];
              if (r > 170 && r - b > 50) { least = Math.min(least, low); break; }
              low = Math.min(low, r);
            }
          }
          return least;
        }, png.toString("base64"));
        assert.ok(least < 255, `${face}: no gold rim at the corner`);
        assert.ok(least > 160, `${face}: a dark line outside the gold rim: ${least}`);
        console.log(`  ${name}: ${face} darkest outside the gold ${least}`);
      }
      await ctx.close();
      console.log(`ok ${name}`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
    }
  }

  // the deck has a card's bird and wing made a little a frame (prepare), and
  // then draws it: nothing of them may be left to make by then, or the frame
  // it is drawn in stands still for up to half a second. Making the bird
  // reads its outline back, and making the wing takes a picture of the
  // card's own size
  {
    const name = `${ename} made ahead`;
    runs++;
    try {
      const ctx = await browser.newContext();
      await shut(ctx);
      const page = await ctx.newPage();
      await page.goto(`${base}/c/${GH.id}`);
      await page.waitForSelector(".cc-card[data-ready]");
      const got = await page.evaluate(() => {
        const M = window.magpieCard, C = CanvasRenderingContext2D.prototype, read = C.getImageData, make = C.createImageData, c = JSON.parse(document.getElementById("cc-data").textContent).card;
        const out = [];
        let made = 0, wide = 0;
        C.getImageData = function (...a) { made++; return read.apply(this, a); };
        C.createImageData = function (...a) { if (a[0] === wide) made++; return make.apply(this, a); };
        for (const n of [1, 4, 40]) for (const w of [512, 768, 1536]) {
          const card = { ...c, count: n }, ed = M.editionOf(card), art = M.art(card, { role: "", since: "" });
          wide = Math.ceil((1000 * w) / 1000);
          made = 0;
          let steps = 1;
          while (!M.prepare(ed, w / 1000, 0)) steps++;
          const ahead = made;
          made = 0;
          const cv = document.createElement("canvas");
          cv.width = w; cv.height = Math.round(w * 0.631);
          const x = cv.getContext("2d");
          x.setTransform(w / 1000, 0, 0, w / 1000, 0, 0);
          art.front(x); art.back(x);
          out.push({ at: `${ed} ${w}`, steps, ahead, late: made });
        }
        return out;
      });
      for (const g of got) {
        assert.equal(g.late, 0, `${g.at} was made again as it was drawn`);
        // moon and night share a bird, never a wing
        assert.ok(g.ahead >= 1 && g.steps > 200, `${g.at} wasn't made in steps: ${JSON.stringify(g)}`);
      }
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
      await shut(ctx);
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
if (outside.size) { fails++; runs++; console.log(`FAIL asked outside: ${[...outside].slice(0, 5).join(" ")}`); }
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
