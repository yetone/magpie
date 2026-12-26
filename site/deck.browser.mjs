// The deck (/cards: cards.js deckPage, public/deck.js, public/deck.css) in
// real browsers: Chromium and WebKit, 1280 and 390 wide, each language,
// with reduced motion, and with WebGL turned off. Not a *.test.mjs, so CI's
// `node --test site/*.test.mjs` leaves it out; run it by hand where
// Playwright is on NODE_PATH, with WALL_JSON and REPLAY_JSON as
// card.browser.mjs takes them:
//   node site/deck.browser.mjs [screenshot-dir]
// The page comes from deckPage(), headers and all, so it runs under the
// CSP it ships with; deck.json is made from the same data as the build
// makes it. Nothing is asked of the network.
import { createServer } from "node:http";
import { readFile, mkdir } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { cards, deck } from "./credits.mjs";
import { deckPage } from "./cards.js";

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
const list = deck(cards(data.people, times, data.plugins));
const deckJSON = JSON.stringify(list) + "\n";

const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", json: "application/json", svg: "image/svg+xml", png: "image/png", woff2: "font/woff2" };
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

// a card asks for nothing but its own site's files: anything else is
// stopped, and named at the end
const outside = new Set();
async function shut(ctx) {
  await ctx.route(/^https?:\/\/(?!127\.0\.0\.1)/, (r) => { outside.add(r.request().url()); return r.abort(); });
}

// a card found by a name in Chinese: the first whose name the finder
// (main.js lookup) takes to it, not a name fixed here, as people's names
// change (小八 became isdoge on 12-10)
const CJK = list.find((c, i) => /[\u4e00-\u9fff]/.test(c.name) && list.findIndex((o) => [o.name, o.id, o.github || o.x || ""].some((s) => s.toLowerCase().startsWith(c.name.toLowerCase()))) === i);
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
// how light the search's glass shows at its brightest, as a share of the
// colour it is drawn in: 1 when nothing lies over it
async function glass(page) {
  const b64 = (await page.locator(".dk-find svg").screenshot()).toString("base64");
  return page.evaluate(async (b64) => {
    const im = new Image();
    im.src = "data:image/png;base64," + b64;
    await im.decode();
    const cv = document.createElement("canvas");
    cv.width = im.width; cv.height = im.height;
    const x = cv.getContext("2d");
    x.drawImage(im, 0, 0);
    const d = x.getImageData(0, 0, im.width, im.height).data;
    let top = 0;
    for (let i = 0; i < d.length; i += 4) top = Math.max(top, d[i + 1]);
    return top / Number(getComputedStyle(document.querySelector(".dk-find svg")).stroke.match(/\d+/g)[1]);
  }, b64);
}
// how light the middle of the screen is, 0 to 255, on the card's face in
// the hand and in the deal's shot alike; its glare, the share of a
// wider middle lit over 120 (the night card's own gold bird stays
// under it face on; a glare's veil over its dark ground doesn't); and its
// ground, the middle's median level, which is the card's own black
async function tone(page) {
  const b64 = (await page.screenshot()).toString("base64");
  return page.evaluate(async (b64) => {
    const im = new Image();
    im.src = "data:image/png;base64," + b64;
    await im.decode();
    const cv = document.createElement("canvas");
    cv.width = im.width; cv.height = im.height;
    const x = cv.getContext("2d");
    x.drawImage(im, 0, 0);
    const box = (fw, fh) => { const w = Math.round(im.width * fw), h = Math.round(im.height * fh); return x.getImageData(Math.round((im.width - w) / 2), Math.round((im.height - h) / 2), w, h).data; };
    let p = box(0.3, 0.16), t = 0;
    for (let i = 0; i < p.length; i += 4) t += (p[i] + p[i + 1] + p[i + 2]) / 3;
    const mean = t / (p.length / 4);
    p = box(0.56, 0.44), t = 0;
    const lum = new Float32Array(p.length / 4);
    for (let i = 0; i < p.length; i += 4) { lum[i / 4] = (p[i] + p[i + 1] + p[i + 2]) / 3; if (lum[i / 4] > 120) t++; }
    // busy: the share of the middle off the middle's median by more than
    // 12 levels; the bare backdrop, a smooth dark, is near none of it
    const med = Float32Array.from(lum).sort()[lum.length >> 1];
    let busy = 0;
    for (const v of lum) if (Math.abs(v - med) > 12) busy++;
    return { mean, ground: med, glare: t / (p.length / 4), busy: busy / lum.length };
  }, b64);
}
// Which two cards pass through each other, now: for each pair of cards in
// sight that aren't near parallel, the line their planes meet on, clipped
// to each card; a stretch inside both over 2% of a card's width is a
// crossing. Runs in the page, on the deck's own P, Q and S.
const CHECK = () => {
  const d = window.__deck, { P, Q, S, CW, CH } = d, N = P.length;
  const rot = (q, x, y, z) => { const ix = q.w * x + q.y * z - q.z * y, iy = q.w * y + q.z * x - q.x * z, iz = q.w * z + q.x * y - q.y * x, iw = -q.x * x - q.y * y - q.z * z; return [ix * q.w + iw * -q.x + iy * -q.z - iz * -q.y, iy * q.w + iw * -q.y + iz * -q.x - ix * -q.z, iz * q.w + iw * -q.z + ix * -q.y - iy * -q.x]; };
  const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
  const sub = (a, b) => [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
  const cross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
  const vis = [];
  // the lifted card is drawn in a pass of its own over the deck: it never
  // shows through one (put back, it is in the deck again once clear)
  const up = d.lifted ? d.lifted() : -1;
  for (let i = 0; i < N; i++) if (S[i] > 0.05 && i !== up) vis.push(i);
  const C = {};
  for (const i of vis) C[i] = { c: [P[i].x, P[i].y, P[i].z], u: rot(Q[i], 1, 0, 0), v: rot(Q[i], 0, 1, 0), n: rot(Q[i], 0, 0, 1), hu: CW / 2 * S[i], hv: CH / 2 * S[i], r: 0.595 * S[i] };
  vis.sort((a, b) => C[a].c[0] - C[b].c[0]);
  const clip = (A, p, dd) => {
    let lo = -1e9, hi = 1e9;
    for (const [ax, h] of [[A.u, A.hu], [A.v, A.hv]]) {
      const o = dot(sub(p, A.c), ax), k = dot(dd, ax);
      if (Math.abs(k) < 1e-9) { if (Math.abs(o) > h) return null; continue; }
      let t0 = (-h - o) / k, t1 = (h - o) / k; if (t0 > t1) [t0, t1] = [t1, t0];
      lo = Math.max(lo, t0); hi = Math.min(hi, t1);
    }
    return lo < hi ? [lo, hi] : null;
  };
  const hits = [];
  for (let a = 0; a < vis.length; a++) {
    const A = C[vis[a]];
    for (let b = a + 1; b < vis.length; b++) {
      const B = C[vis[b]];
      if (B.c[0] - A.c[0] > A.r + B.r) break;
      const dc = sub(B.c, A.c);
      if (dot(dc, dc) > (A.r + B.r) ** 2) continue;
      const dd = cross(A.n, B.n), s = Math.hypot(...dd);
      if (s < 0.07) continue; // near parallel: a pile, not a crossing
      const dn = [dd[0] / s, dd[1] / s, dd[2] / s];
      const h1 = dot(A.n, A.c), h2 = dot(B.n, B.c), c12 = dot(A.n, B.n), den = 1 - c12 * c12;
      const k1 = (h1 - h2 * c12) / den, k2 = (h2 - h1 * c12) / den;
      const p = [k1 * A.n[0] + k2 * B.n[0], k1 * A.n[1] + k2 * B.n[1], k1 * A.n[2] + k2 * B.n[2]];
      const ia = clip(A, p, dn), ib = ia && clip(B, p, dn);
      if (!ib) continue;
      const len = Math.min(ia[1], ib[1]) - Math.max(ia[0], ib[0]);
      if (len > 0.02 * Math.min(A.hu, B.hu) * 2) hits.push([vis[a], vis[b], +len.toFixed(3), +(Math.asin(Math.min(1, s)) * 57.3).toFixed(0)]);
    }
  }
  return hits;
};
// Which two cards pass through each other however flat the angle: the four
// corners of the one, clipped to the other's outline, lie on both sides of
// its plane. CHECK leaves near parallel cards out, and those are the ones a
// change of view tore into bands (chen, 12-26). The one drawn over the rest
// (lifted) shows through none.
const FLAT = () => {
  const d = window.__deck, { P, Q, S, CW, CH } = d, up = d.lifted(), C = [];
  const dot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
  for (let i = 0; i < P.length; i++) {
    if (S[i] <= 0.05 || i === up) continue;
    const { x, y, z, w } = Q[i];
    C.push({
      i, c: P[i].toArray(), hu: (CW / 2) * S[i], hv: (CH / 2) * S[i], r: (Math.hypot(CW, CH) / 2) * S[i],
      u: [1 - 2 * (y * y + z * z), 2 * (x * y + w * z), 2 * (x * z - w * y)],
      v: [2 * (x * y - w * z), 1 - 2 * (x * x + z * z), 2 * (y * z + w * x)],
      n: [2 * (x * z + w * y), 2 * (y * z - w * x), 1 - 2 * (x * x + y * y)],
    });
  }
  C.sort((a, b) => a.c[0] - b.c[0]);
  const hits = [];
  for (let a = 0; a < C.length; a++) {
    const A = C[a];
    for (let b = a + 1; b < C.length; b++) {
      const B = C[b], dc = B.c.map((v, k) => v - A.c[k]);
      if (dc[0] > A.r + B.r) break;
      if (dot(dc, dc) > (A.r + B.r) ** 2) continue;
      let poly = [[-1, -1], [1, -1], [1, 1], [-1, 1]].map(([m, n]) => {
        const w = dc.map((v, k) => v + B.u[k] * m * B.hu + B.v[k] * n * B.hv);
        return [dot(w, A.u), dot(w, A.v), dot(w, A.n)];
      });
      for (const [ax, h] of [[0, A.hu], [0, -A.hu], [1, A.hv], [1, -A.hv]]) {
        const inside = (q) => (h > 0 ? q[ax] <= h : q[ax] >= h), next = [];
        poly.forEach((q, k) => {
          const r = poly[(k + 1) % poly.length];
          if (inside(q)) next.push(q);
          if (inside(q) !== inside(r)) { const t = (h - q[ax]) / (r[ax] - q[ax]); next.push(q.map((v, j) => v + (r[j] - v) * t)); }
        });
        poly = next;
      }
      if (poly.length < 3) continue;
      const deep = Math.min(-Math.min(...poly.map((q) => q[2])), Math.max(...poly.map((q) => q[2])));
      if (deep > 0.0004) hits.push([A.i, B.i, +deep.toFixed(4)]);
    }
  }
  return hits;
};
// The card drawn over the rest (lifted) hides what lies nearer the eye than
// it does: how many cards stand before it, from the eye to a grid of points
// over its face. Let go, they'd all burst through it at once (chen, C001).
const HIDES = () => {
  const d = window.__deck, { P, Q, S, CW, CH } = d, up = d.lifted();
  if (up < 0) return [];
  const eye = d.camera.position, got = [];
  const far = P.map((p, i) => S[i] > 0.05 && i !== up && { i, o: eye.clone().sub(p).applyQuaternion(Q[i].clone().invert()), q: Q[i].clone().invert() }).filter(Boolean);
  for (let a = -3; a <= 3; a++) for (let b = -3; b <= 3; b++) {
    const ray = P[up].clone().set((a / 7) * CW * S[up], (b / 7) * CH * S[up], 0).applyQuaternion(Q[up]).add(P[up]).sub(eye);
    for (const { i, o, q } of far) {
      const r = ray.clone().applyQuaternion(q), t = -o.z / r.z;
      // (one that touches it, a pile's next card, isn't before it)
      if (t > 0 && t < 0.99 && Math.abs(o.x + r.x * t) < (CW / 2) * S[i] && Math.abs(o.y + r.y * t) < (CH / 2) * S[i] && !got.includes(i)) got.push(i);
    }
  }
  return got;
};
// the deck is still: wait on its own measure, not a duration
const settle = (page, most = 0.01) => page.waitForFunction((m) => window.__deck.state.motion < m, most, { timeout: 30000, polling: 100 });
// a frame drawn since: the deck's measures are taken once a frame, so read
// just after a key they are still the frame's before it (a card taken
// already drawn wide was waited for no frame, and measured still on its way
// up into the hand)
const aFrame = (page) => page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
const readOut = (page) => page.$eval(".dk-read", (r) => [r.querySelector(".dk-no").textContent, r.querySelector(".dk-name").textContent]);
const no = (c) => "No. " + String(c.no).padStart(4, "0");

for (const [ename, engine] of engines) {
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
        await shut(ctx);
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
          const g = await glass(page);
          assert.ok(g > 0.85, `the search's glass is covered: ${g.toFixed(2)} of its colour`);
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
          await aFrame(page);
          await settle(page);
          const held = await lit(page, `${name}-held`);
          seen.push(held);
          assert.ok(held > 0.12, `the card in the hand isn't drawn: ${held}`);
          await page.click(".dk-acts [data-a=turn]");
          await settle(page);
          await lit(page, `${name}-held-back`);
          await page.keyboard.press("Escape");
          await page.waitForFunction(() => !document.documentElement.classList.contains("dk-held"));
          // card sound starts OFF by default, persists across reload, and fires on deck actions (chen B21)
          if (width === 1280 && lang === "zh" && motion === "no-preference") {
            assert.equal(await page.getAttribute(".dk-sound", "aria-pressed"), "false");
            assert.equal(await page.evaluate(() => window.__deck.sound.events.length), 0);
            const look = () => page.locator(".dk-sound").evaluate((b) => { const s = getComputedStyle(b); return { bg: s.backgroundColor, ring: s.boxShadow, ink: s.color }; });
            const wasOff = await look();
            await page.click(".dk-sound");
            assert.equal(await page.getAttribute(".dk-sound", "aria-pressed"), "true");
            assert.equal(await page.evaluate(() => localStorage.getItem("magpie.deck.sound")), "1");
            // how loud (chen, #general): a slider right under the button while the pointer is there
            const shut = async (on) => page.waitForFunction((on) => getComputedStyle(document.querySelector(".dk-vol")).visibility === (on ? "hidden" : "visible"), on, { timeout: 3000 });
            const level = () => page.evaluate(() => [Number(document.querySelector(".dk-vol input").value), Math.round(window.__deck.sound.volume() * 100), window.__deck.sound.enabled()]);
            const track = async (at) => { const b = await page.locator(".dk-vol input").boundingBox(); return [b.x + 19 + (b.width - 38) * at, b.y + b.height / 2]; };
            const away = async () => { await page.mouse.move(640, 500); await shut(true); };
            await away();
            // on, it is as dark as off and only its icon is brighter (chen, #general)
            await page.waitForFunction((was) => getComputedStyle(document.querySelector(".dk-sound")).boxShadow === was, wasOff.ring, { timeout: 3000 });
            const nowOn = await look();
            assert.equal(nowOn.bg, wasOff.bg, `${name}: the sound button's background, on`);
            assert.notEqual(nowOn.ink, wasOff.ink, `${name}: the sound button's icon, on`);
            assert.deepEqual(await level(), [50, 50, true], `${name}: a new visitor's volume`);
            await page.locator(".dk-sound").hover();
            await shut(false);
            await page.waitForTimeout(250);
            const [btn, vol] = [await page.locator(".dk-sound").boundingBox(), await page.locator(".dk-vol input").boundingBox()];
            assert.ok(vol.y - btn.y - btn.height >= 0 && vol.y - btn.y - btn.height <= 8 && Math.abs(vol.x + vol.width / 2 - btn.x - btn.width / 2) < 1, `${name}: the slider isn't under the button: ${JSON.stringify([btn, vol])}`);
            if (shots) await page.screenshot({ path: `${shots}/${name}-volume.png`, clip: { x: 640, y: 0, width: 640, height: 160 } });
            // down to it a pixel at a time, across the gap, and then a drag that leaves it
            for (let y = btn.y + btn.height / 2; y < vol.y + vol.height / 2; y++) await page.mouse.move(btn.x + btn.width / 2, y);
            await shut(false);
            await page.mouse.move(...(await track(0.5)));
            await page.mouse.down();
            await page.mouse.move(...(await track(0.7)), { steps: 5 });
            const [to] = await track(0.8);
            await page.mouse.move(to, vol.y + 160, { steps: 5 });
            await shut(false);
            await page.mouse.up();
            const [shown, kept] = await level();
            assert.ok(Math.abs(shown - 80) <= 2 && kept === shown, `${name}: dragged to 80%: ${shown}, ${kept}`);
            await away();
            // let go of, the arrow keys turn cards again and leave the volume alone
            const card = () => page.evaluate(() => document.querySelector(".dk-no").textContent);
            const first = await card();
            await page.keyboard.press("ArrowRight");
            await page.waitForFunction((n) => document.querySelector(".dk-no").textContent !== n, first, { timeout: 3000 });
            assert.deepEqual(await level(), [shown, shown, true], `${name}: a card's turn moved the volume`);
            // with the keyboard on the slider they set it, and turn nothing
            const second = await card();
            await page.locator(".dk-sound").focus();
            await page.keyboard.press("Tab");
            await page.locator(".dk-vol input").focus(); // WebKit's Tab goes to text boxes only, as the Mac is set
            await shut(false);
            await page.keyboard.press("ArrowRight");
            assert.deepEqual(await level(), [shown + 1, shown + 1, true], `${name}: the arrow key on the slider`);
            await page.waitForTimeout(300);
            assert.equal(await card(), second, `${name}: the slider's arrow key turned a card`);
            await page.evaluate(() => document.activeElement.blur());
            // all the way down is off, and the button brings the level back
            await page.locator(".dk-sound").hover();
            await shut(false);
            await page.mouse.move(...(await track(0.8)));
            await page.mouse.down();
            await page.mouse.move((await track(0))[0] - 30, vol.y + vol.height / 2, { steps: 5 });
            await page.mouse.up();
            assert.deepEqual([...(await level()).slice(0, 1), (await level())[2], await page.locator(".dk-sound").getAttribute("aria-pressed")], [0, false, "false"], `${name}: down at 0`);
            await page.locator(".dk-sound").click();
            const [back, , on] = await level();
            assert.ok(on && back > 0 && back <= shown + 1, `${name}: turned on again at ${back}`);
            await page.evaluate(() => window.__deck.sound.setVolume(0.8, { save: true }));
            await away();
            await page.evaluate(() => { window.__deck.sound.events.length = 0; });
            await page.keyboard.press("ArrowRight");
            await page.waitForTimeout(160);
            await page.click('.dk-modes button[data-m="spread"]');
            await page.click('.dk-modes button[data-m="book"]');
            await page.evaluate(() => { window.__deck.take(1); window.__deck.flip(); window.__deck.drop(); });
            const kinds = await page.evaluate(() => [...new Set(window.__deck.sound.events.map((e) => e.kind))]);
            for (const req of ["page", "spread", "fold", "take", "flip", "drop"]) {
              assert.ok(kinds.includes(req), `${name}: missing sound event ${req} in ${JSON.stringify(kinds)}`);
            }
            await page.reload({ waitUntil: "load" });
            await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
            assert.equal(await page.getAttribute(".dk-sound", "aria-pressed"), "true");
            assert.deepEqual(await level(), [80, 80, true], `${name}: the volume wasn't kept`);
            await page.click(".dk-sound");
            assert.equal(await page.getAttribute(".dk-sound", "aria-pressed"), "false");
          }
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
  // The card being read is drawn at least as wide as it shows, in every
  // layout with one, on a 2560x1440 screen at 150% (cxzlw's) and a phone.
  // 卡夹's stood behind the cards fallen forward, which took every
  // full-size place, so it was drawn from its atlas cell, a few dozen
  // pixels wide; 翻阅's and 铺开's were 512 wide over ~1100 pixels.
  for (const [width, height, dpr] of [[1707, 960, 1.5], [390, 844, 2]]) {
    const name = `${ename}-${width}@${dpr}-read-card-sharp`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height }, locale: "en", deviceScaleFactor: dpr, hasTouch: width < 600, isMobile: width < 600 && ename === "chromium" });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      const got = [];
      for (const m of ["book", "wheel", "spread"]) {
        await page.evaluate((m) => { window.__deck.setMode(m); window.__deck.state.ft = 5; }, m);
        await settle(page);
        // how wide the card read shows, in the screen's pixels, and how
        // wide the drawing it is shown from is (0: none of its own)
        const read = () => {
          const d = window.__deck, i = Math.round(d.state.f), b = d.big.get(i);
          const shown = d.pool.some((p) => p.visible && p.userData.i === i);
          const W = innerWidth * Math.min(devicePixelRatio, 2), H = innerHeight * Math.min(devicePixelRatio, 2);
          const V = d.camera.position.constructor;
          const c = [[-1, 1], [1, 1], [-1, -1], [1, -1]].map(([x, y]) => { const v = new V((x * d.CW * d.S[i]) / 2, (y * d.CH * d.S[i]) / 2, 0).applyQuaternion(d.Q[i]).add(d.P[i]).project(d.camera); return [((v.x + 1) / 2) * W, ((1 - v.y) / 2) * H]; });
          const e = (a, b) => Math.hypot(c[a][0] - c[b][0], c[a][1] - c[b][1]);
          return { w: Math.round(Math.max(e(0, 1), e(2, 3), (Math.max(e(0, 2), e(1, 3)) * d.CW) / d.CH)), tex: shown && b ? b.w : 0 };
        };
        // asked again from here: the page's policy lets no eval run later on,
        // so a drawing not ready at the first look was called one never made
        let r = await page.evaluate(read);
        for (const end = Date.now() + 30000; r.tex < Math.min(r.w, 2048) && !r.late; r = { ...(await page.evaluate(read)), late: Date.now() > end }) await page.waitForTimeout(200);
        got.push(`${m} ${r.tex}/${r.w}`);
        assert.ok(!r.late, `${m}: the card read shows ${r.w}px wide, drawn ${r.tex ? r.tex + "px wide" : "from the atlas"}`);
      }
      assert.deepEqual(errors, []);
      console.log(`ok ${name} (drawn/shown ${got.join(", ")})`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}${errors.length ? "\n  errors: " + errors.join("\n  ") : ""}`);
      if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
    }
    await ctx.close();
  }
  // The light goes over a card as it does on the card's own page (cxzlw,
  // #general): the card under the pointer is lit from where the pointer is,
  // the one in the hand leans under it and is lit as it leans, white paper
  // and black are as light as on the page, and nothing is drawn again while
  // nothing moves, nor ever with reduced motion.
  for (const still of [false, true]) {
    const name = `${ename}-light${still ? "-reduced" : ""}`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 }, locale: "en", reducedMotion: still ? "reduce" : "no-preference" });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await settle(page);
      const lit = (i) => page.evaluate((i) => { const b = window.__deck.big.get(i); return b && b.g ? [b.g[0], b.g[1]] : [0, 0]; }, i);
      const count = () => page.evaluate(() => window.__deck.state.relit || 0);
      // where a place on card i shows, from its middle in shares of its size
      const spot = (i, x, y) => page.evaluate(([i, x, y]) => { const d = window.__deck, V = d.camera.position.constructor, v = new V(x * d.CW * d.S[i], y * d.CH * d.S[i], 0).applyQuaternion(d.Q[i]).add(d.P[i]).project(d.camera); return [((v.x + 1) / 2) * innerWidth, ((1 - v.y) / 2) * innerHeight]; }, [i, x, y]);
      // the card's own light come to rest: two looks alike, a while apart
      const rested = async (i) => { let was = await lit(i); for (const end = Date.now() + 15000; Date.now() < end;) { await page.waitForTimeout(250); const now = await lit(i); if (Math.abs(now[0] - was[0]) + Math.abs(now[1] - was[1]) < 1e-4) return now; was = now; } throw new Error("the light never came to rest"); };
      const go = async (i, x, y) => { const to = await spot(i, x, y); await page.mouse.move(to[0], to[1], { steps: 6 }); await page.waitForTimeout(150); return rested(i); };
      const top = await page.evaluate(() => Math.round(window.__deck.state.f));
      await page.mouse.move(4, 796);
      await rested(top);
      const before = await count();
      await page.waitForTimeout(600);
      assert.equal(await count(), before, "a card is drawn again while nothing moves");
      const left = await go(top, -0.3, 0.2), right = await go(top, 0.3, -0.2);
      if (still) {
        assert.deepEqual([left, right], [[0, 0], [0, 0]], "the light moves with reduced motion");
      } else {
        assert.ok(Math.abs(left[0] - right[0]) > 0.1 && Math.abs(left[1] - right[1]) > 0.05, `the light on the card under the pointer stays where it is: ${left} and ${right}`);
        assert.ok((await count()) > before, "the card under the pointer was never drawn again");
      }
      // in the hand
      const face = async (kind) => {
        const i = await page.evaluate((kind) => { const d = window.__deck, i = d.cards.findIndex((c) => window.magpieCard.editionOf(c) === kind); d.take(i); return i; }, kind);
        await page.mouse.move(600, 400);
        await page.waitForFunction((i) => { const d = window.__deck, b = d.big.get(i); return d.state.held === i && b && b.w >= 512; }, i, { timeout: 15000 });
        await settle(page);
        return i;
      };
      const normal = (i) => page.evaluate((i) => { const d = window.__deck, V = d.camera.position.constructor, v = new V(0, 0, 1).applyQuaternion(d.Q[i]).applyQuaternion(d.camera.quaternion.clone().invert()); return [v.x, v.y]; }, i);
      const shown = [];
      for (const kind of ["night", "snow"]) {
        const i = await face(kind);
        const at = async (x, y) => { await page.mouse.move(x, y, { steps: 6 }); await page.waitForTimeout(700); return { g: await rested(i), n: await normal(i) }; };
        const l = await at(330, 260), r = await at(870, 540);
        if (still) {
          assert.ok(Math.hypot(l.n[0] - r.n[0], l.n[1] - r.n[1]) < 0.002, `the ${kind} card leans with reduced motion: ${l.n} and ${r.n}`);
          assert.deepEqual([l.g, r.g], [[0, 0], [0, 0]], `the light on the ${kind} card moves with reduced motion`);
        } else {
          assert.ok(Math.abs(l.n[0] - r.n[0]) > 0.1 && Math.abs(l.n[1] - r.n[1]) > 0.05, `the ${kind} card in the hand doesn't lean: ${l.n.map((v) => v.toFixed(3))} and ${r.n.map((v) => v.toFixed(3))}`);
          assert.ok(Math.abs(l.g[0] - r.g[0]) > 0.1 && Math.abs(l.g[1] - r.g[1]) > 0.05, `the light on the ${kind} card in the hand stays where it is: ${l.g} and ${r.g}`);
        }
        await page.mouse.move(600, 400);
        await page.waitForTimeout(700);
        await rested(i);
        // the paper, clear of the bird and the words
        const [x, y] = await spot(i, -0.36, -0.3);
        const b64 = (await page.screenshot({ clip: { x: Math.round(x), y: Math.round(y), width: 24, height: 24 } })).toString("base64");
        const level = await page.evaluate(async (b64) => { const im = new Image(); im.src = "data:image/png;base64," + b64; await im.decode(); const c = document.createElement("canvas"); c.width = im.width; c.height = im.height; const x = c.getContext("2d"); x.drawImage(im, 0, 0); const d = x.getImageData(0, 0, im.width, im.height).data; let t = 0; for (let i = 0; i < d.length; i += 4) t += (d[i] + d[i + 1] + d[i + 2]) / 3; return t / (d.length / 4); }, b64);
        shown.push(level);
        // the same place in the drawing, which its own page shows as it is
        const own = await page.evaluate((i) => { const im = window.__deck.big.get(i).tex[0].image, c = document.createElement("canvas"); c.width = c.height = 24; const x = c.getContext("2d"); x.drawImage(im, Math.round(im.width * 0.14), Math.round(im.height * 0.8), 24, 24, 0, 0, 24, 24); const d = x.getImageData(0, 0, 24, 24).data; let t = 0; for (let k = 0; k < d.length; k += 4) t += (d[k] + d[k + 1] + d[k + 2]) / 3; return t / (d.length / 4); }, i);
        assert.ok(Math.abs(level - own) < 5, `the ${kind} card's paper shows ${level.toFixed(1)} in the hand and ${own.toFixed(1)} on its own page`);
        shown.push(own);
        await page.keyboard.press("Escape");
        await settle(page);
      }
      assert.deepEqual(errors, []);
      console.log(`ok ${name} (paper ${shown.map((v) => v.toFixed(1)).join(", ")})`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}${errors.length ? "\n  errors: " + errors.join("\n  ") : ""}`);
      if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
    }
    await ctx.close();
  }
  // No two cards ever cross, in any move of the deck, and every move comes
  // to rest: each frame of each move is checked, and each move waits on the
  // deck's own measure of what is left to go.
  for (const width of [1280, 390]) {
    const name = `${ename}-${width}-no-crossing`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height: width > 600 ? 820 : 844 }, locale: "en", deviceScaleFactor: 1 });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await page.evaluate((src) => {
        const check = eval("(" + src + ")");
        window.__cross = { move: "deal", hits: {} };
        const f = () => {
          const c = window.__cross, h = check();
          if (h.length) (c.hits[c.move] ||= []).push(h[0]);
          requestAnimationFrame(f);
        };
        requestAnimationFrame(f);
      }, CHECK.toString());
      const box = await page.$eval("#dk-gl", (c) => { const r = c.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; });
      const flick = async (dx, dy) => {
        await page.mouse.move(box[0], box[1]);
        await page.mouse.down();
        for (let k = 1; k <= 6; k++) { await page.mouse.move(box[0] + (dx * k) / 6, box[1] + (dy * k) / 6); await page.waitForTimeout(16); }
        await page.mouse.up();
      };
      const unsettled = [], back = [];
      const move = async (m, most, fn) => {
        await page.evaluate((m) => { window.__cross.move = m; }, m);
        await fn();
        await page.waitForTimeout(150);
        await settle(page, most).catch(() => unsettled.push(m));
      };
      await move("deal", 0.01, async () => {});
      for (const m of ["book", "wheel", "spread", "sky"]) {
        const most = m === "sky" ? 0.25 : 0.01, wh = m === "wheel";
        if (m !== "book") await move(`to-${m}`, most, () => page.click(`.dk-modes button[data-m=${m}]`));
        await move(`${m}-step`, most, () => page.keyboard.press("ArrowRight"));
        await move(`${m}-keys`, most, async () => { for (let k = 0; k < 10; k++) { await page.keyboard.press("ArrowRight"); await page.waitForTimeout(40); } });
        await move(`${m}-flick`, most, () => flick(wh ? 0 : -300, wh ? 300 : 0));
        await move(`${m}-back`, most, () => flick(wh ? 0 : 300, wh ? -300 : 0));
        await page.mouse.move(box[0], box[1]);
        await move(`${m}-take`, 0.01, () => page.keyboard.press("Enter"));
        await page.evaluate(() => {
          const d = window.__deck, i = d.state.held, b = window.__back = { i, p0: d.P[i].toArray(), at: null };
          const f = () => { if (b.at) return; if (d.lifted() < 0) b.at = d.P[i].toArray(); else requestAnimationFrame(f); };
          requestAnimationFrame(f);
        });
        await move(`${m}-drop`, most, () => page.keyboard.press("Escape"));
        // put back, it goes in among the other cards (behind those in front
        // of its place) from early on its way, not over them all until it
        // lies in its place
        const left = await page.evaluate(() => {
          const d = window.__deck, b = window.__back, p = d.P[b.i].toArray(), far = (a) => Math.hypot(a[0] - p[0], a[1] - p[1], a[2] - p[2]);
          return b.at ? far(b.at) / Math.max(1e-6, far(b.p0)) : -1;
        });
        if (left < 0.5) back.push(`${m}: ${left < 0 ? "never" : (left * 100).toFixed(0) + "% of the way left"}`);
      }
      for (const [m, most] of [["book", 0.01], ["sky", 0.25], ["spread", 0.01], ["wheel", 0.01], ["book", 0.01]]) {
        await move(`then-${m}`, most, () => page.click(`.dk-modes button[data-m=${m}]`));
      }
      const hits = await page.evaluate(() => window.__cross.hits);
      const bad = Object.entries(hits).map(([m, h]) => `${m}: ${h.length} frames, e.g. cards ${h[0][0]} and ${h[0][1]} (${h[0][2]} long, ${h[0][3]}°)`);
      assert.deepEqual(bad, [], `cards cross: ${bad.join("; ")}`);
      assert.deepEqual(unsettled, [], `the deck never comes to rest after: ${unsettled.join(", ")}`);
      assert.deepEqual(back, [], `a card put back is drawn over the deck until it is nearly in its place: ${back.join("; ")}`);
      assert.deepEqual(errors, []);
      console.log(`ok ${name}`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
      if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
    }
    await ctx.close();
  }
  // From any view to any other no card passes through another, flat ones
  // too, and the whole of it is over soon: 铺开 stood still, then tore its
  // cards through each other for two seconds (chen, 12-26). So is one that
  // is changed for another on its way, turned a page on its way, or made
  // with a card in the hand. How long is the deck's own time, so a slow
  // machine's frames don't count.
  for (const width of [1280, 390]) {
    const name = `${ename}-${width}-change-of-view`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height: width > 600 ? 720 : 844 }, locale: "en", deviceScaleFactor: 1 });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await page.evaluate(([src, src2]) => {
        const flat = eval("(" + src + ")"), hides = eval("(" + src2 + ")");
        const w = (window.__view = { move: "", t0: 0, still: {}, hits: {}, hid: {}, up: -1, hidden: [] });
        const f = () => {
          const d = window.__deck;
          if (w.move) {
            const h = flat();
            // a page turned in the spread goes in under the ones before it,
            // at rest too, by up to a fifth of its thickness: not the
            // change of view's
            const cut = w.move.startsWith("spread, and") ? h.filter((x) => x[2] > 0.003) : h;
            if (cut.length) (w.hits[w.move] ||= []).push([cut.length, ...cut[0]]);
            // the card carried over is drawn over the rest: when it's let go,
            // none it hid stands before it, or it bursts through its face
            const up = d.lifted();
            const burst = up < 0 && w.up >= 0 ? w.hidden.filter((i) => d.S[i] > 0.05).length : 0;
            if (burst) w.hid[w.move] = [burst, d.state.t - w.t0];
            w.up = up;
            w.hidden = d.state.held < 0 && !w.move.startsWith("put back") ? hides() : [];
            // the last moment it was still on its way
            if (d.state.motion > 0.01) w.still[w.move] = d.state.t - w.t0;
          }
          requestAnimationFrame(f);
        };
        requestAnimationFrame(f);
      }, [FLAT.toString(), HIDES.toString()]);
      const go = (m) => page.evaluate((m) => window.__deck.setMode(m), m);
      const views = ["book", "wheel", "spread", "sky"], late = [], moves = [];
      const rest = (m) => settle(page, m === "sky" ? 0.25 : 0.01);
      const move = async (what, to, fn) => {
        // (and the page before it all the way in)
        await page.waitForFunction(() => Math.abs(window.__deck.state.f - window.__deck.state.ft) < 0.001);
        await page.evaluate((what) => { const w = window.__view; w.move = what; w.t0 = window.__deck.state.t; }, what);
        await go(to);
        await fn?.();
        await aFrame(page);
        await rest(to);
        await page.evaluate(() => { window.__view.move = ""; });
        moves.push(what);
      };
      for (const from of views) {
        for (const to of views) {
          if (from === to) continue;
          await go(from); await aFrame(page); await rest(from);
          await page.evaluate(() => window.__deck.jumpQuiet(40));
          await aFrame(page); await rest(from);
          await move(`${from} to ${to}`, to);
        }
      }
      const timed = await page.evaluate(() => window.__view.still);
      // (0.9 to 1.45s here; the deck before took 1.8s and more.) A galaxy never
      // stands still: its cards are in their places by then
      for (const [m, t] of Object.entries(timed)) if (!m.endsWith("sky") && t > 1.6) late.push(`${m}: ${t.toFixed(2)}s`);
      for (const [a, b, ms] of [["wheel", "spread", 60], ["spread", "book", 200], ["sky", "spread", 350], ["book", "wheel", 500]]) {
        await move(`${a}, then ${b} ${ms}ms later`, a, async () => { await page.waitForTimeout(ms); await go(b); });
      }
      for (const m of ["spread", "book", "wheel"]) await move(`${m}, and on a page`, m, async () => { await page.waitForTimeout(250); await page.keyboard.press("ArrowRight"); });
      await page.evaluate(() => window.__deck.take(window.__deck.state.ft));
      await aFrame(page); await settle(page);
      await move("spread, a card in the hand", "spread");
      await page.evaluate(() => { window.__view.move = "put back in spread"; window.__deck.drop(); });
      await aFrame(page); await settle(page);
      const { hits, hid } = await page.evaluate(() => window.__view);
      const burst = Object.entries(hid).map(([m, h]) => `${m}: ${h[0]} at ${h[1].toFixed(2)}s`);
      const bad = Object.entries(hits).map(([m, h]) => `${m}: ${h.length} frames, up to ${Math.max(...h.map((x) => x[0]))} pairs, ${Math.max(...h.map((x) => x[3]))} deep, e.g. cards ${h[0][1]} and ${h[0][2]}`);
      assert.deepEqual(bad, [], `cards pass through each other: ${bad.join("; ")}`);
      assert.deepEqual(burst, [], `cards come out through the one carried over as it is let go: ${burst.join("; ")}`);
      assert.deepEqual(late, [], `still on its way after 1.6s: ${late.join("; ")}`);
      assert.deepEqual(errors, []);
      console.log(`ok ${name} (${moves.length} moves, the longest ${Math.max(...Object.entries(timed).filter(([m]) => !m.endsWith("sky")).map(([, t]) => t)).toFixed(2)}s)`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message.slice(0, 1500)}`);
      if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
    }
    await ctx.close();
  }
  // Into the binder from any other way of looking, no card is left a speck
  // on its way: one out of sight went on its way at a hundredth of its size,
  // and one squeezed small was held there, so 30 cards flew about for up to
  // 3.6 seconds the size of a stamp (chen on Discord, A003). Each card's time
  // small is told in the deck's own time, and only for cards the binder shows.
  {
    const name = `${ename}-1280-no-specks`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 820 }, locale: "en", deviceScaleFactor: 1 });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await settle(page);
      await page.evaluate(() => {
        const d = window.__deck;
        let t = d.state.t;
        const f = () => {
          const dt = d.state.t - t, small = window.__small;
          t = d.state.t;
          if (small) for (let i = 0; i < d.S.length; i++) if (d.S[i] > 0.005 && d.S[i] < 0.4) small[i] += dt;
          requestAnimationFrame(f);
        };
        requestAnimationFrame(f);
      });
      const got = [], bad = [];
      // from the galaxy each card is small until its turn comes, so its bar
      // is higher
      for (const [from, most, bar] of [["book", 0.01, 0.6], ["spread", 0.01, 0.6], ["sky", 0.25, 1.1]]) for (const how of ["still", "keys", "wheel"]) {
        await page.click(`.dk-modes button[data-m=${from}]`);
        await settle(page, most);
        await page.evaluate(() => { window.__deck.jumpQuiet(40); });
        await page.waitForTimeout(400);
        await settle(page, most);
        await page.evaluate(() => { window.__small = new Float32Array(window.__deck.S.length); });
        await page.click(".dk-modes button[data-m=wheel]");
        await page.waitForTimeout(150);
        if (how === "keys") for (let k = 0; k < 12; k++) { await page.keyboard.press("ArrowRight"); await page.waitForTimeout(60); }
        if (how === "wheel") { await page.mouse.move(640, 410); for (let k = 0; k < 20; k++) { await page.mouse.wheel(0, 120); await page.waitForTimeout(30); } }
        await settle(page);
        await page.waitForTimeout(500);
        const r = await page.evaluate((bar) => {
          const d = window.__deck, small = window.__small, f = Math.round(d.state.f), near = (i) => Math.abs(i - f) <= 17;
          window.__small = null;
          let long = 0, top = 0, less = 0;
          for (let i = 0; i < small.length; i++) if (near(i)) { top = Math.max(top, small[i]); if (small[i] > bar) long++; if (d.S[i] < 0.98) less++; }
          return { long, top, less };
        }, bar);
        got.push(`${from}/${how} ${r.top.toFixed(2)}s`);
        if (r.long || r.less) bad.push(`${from}, ${how}: ${r.long} cards small for more than ${bar}s (the longest ${r.top.toFixed(2)}s), ${r.less} not full size at rest`);
      }
      assert.deepEqual(bad, [], `cards left small in the binder: ${bad.join("; ")}`);
      assert.deepEqual(errors, []);
      console.log(`ok ${name} (${got.join(", ")})`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
      if (shots) await page.screenshot({ path: `${shots}/${name}-FAIL.png` }).catch(() => {});
    }
    await ctx.close();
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
    await shut(ctx);
    const page = await ctx.newPage();
    try {
      await page.goto(`${base}/cards?lang=zh`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await page.click(`.dk-modes button[data-m=${m}]`);
      await settle(page, most);
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => { const d = window.__deck; return d.big.has(d.state.held) && d.big.get(d.state.held).w >= 640; }, null, { timeout: 8000 });
      await aFrame(page);
      // the card itself still too (its turn as it came up), each time the
      // same pose
      const still = () => page.waitForFunction(() => window.__deck.state.hand < 2e-4, null, { timeout: 30000, polling: 100 });
      await settle(page, most);
      await still();
      // a drag across the card turns it 0.0105 rad a pixel; held there.
      // Until the page has taken the moves the card is still where it was,
      // and still too, so it is waited for to have turned (most of the
      // 1.26 rad) before it is waited for to stop: WebKit under load gave
      // it a shot face on
      const turn = () => { const d = window.__deck; return d.Q[d.state.held].toArray(); };
      const q0 = await page.evaluate(turn);
      await page.mouse.move(960, 480);
      await page.mouse.down();
      for (let k = 1; k <= 10; k++) await page.mouse.move(960 + k * 12, 480);
      await page.waitForFunction((q0) => {
        const d = window.__deck, q = d.Q[d.state.held];
        const dot = Math.abs(q.x * q0[0] + q.y * q0[1] + q.z * q0[2] + q.w * q0[3]);
        return 2 * Math.acos(Math.min(1, dot)) > 1;
      }, q0, { timeout: 30000, polling: 100 });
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

  // a night card's sides are black too, its core's colour, as the card page draws them:
  // held, alone over one bright colour, and turned by a drag until it is
  // narrowest (edge on), the ends of each of its rows are its side (the
  // rest, in perspective, a sliver of a face), and they are dark and have
  // no gold in them but the face's own gold line, where a row ends on it at
  // the top and bottom (3% to 4% of them; a gold side is half)
  {
    const name = `${ename}-black-side`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 820 }, deviceScaleFactor: 1 });
    await shut(ctx);
    const page = await ctx.newPage();
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      const i = await page.evaluate(() => window.__deck.cards.findIndex((c) => window.magpieCard.tierOf(c) === "black"));
      assert.ok(i >= 0, "no night card in the deck");
      await page.evaluate((i) => { window.__deck.find(i); window.__deck.take(i); }, i);
      await settle(page);
      await page.waitForFunction(() => window.__deck.state.hand < 2e-4, null, { timeout: 30000, polling: 100 });
      await page.evaluate(() => { window.__deck.state.solo = true; document.body.style.background = "#f0f"; });
      await page.$eval("#dk-gl", (c) => { c.style.visibility = "hidden"; });
      const none = (await page.screenshot()).toString("base64");
      await page.$eval("#dk-gl", (c) => { c.style.visibility = ""; });
      // in the page: of a shot against the one without the canvas, the
      // card's columns, and where it covers the magenta whole (its
      // outline's smoothing is magenta mixed in) the 6 pixels at each end
      // of each row: how many, the gold ones among them and the brightest,
      // at the end nearer the camera, the taller, where its side shows (the
      // other end is the far edge of its face, whose rim is gold)
      const measure = (b64) => page.evaluate(async (b64s) => {
        const [w, b] = await Promise.all(b64s.map(async (b64) => {
          const im = new Image();
          im.src = "data:image/png;base64," + b64;
          await im.decode();
          const cv = document.createElement("canvas");
          cv.width = im.width; cv.height = im.height;
          const x = cv.getContext("2d");
          x.drawImage(im, 0, 0);
          return x.getImageData(0, 0, im.width, im.height).data;
        }));
        const W = 1280, cols = new Set();
        const ends = [{ n: 0, gold: 0, light: 0, rows: [] }, { n: 0, gold: 0, light: 0, rows: [] }];
        const on = (j) => Math.abs(w[j] - b[j]) + Math.abs(w[j + 1] - b[j + 1]) + Math.abs(w[j + 2] - b[j + 2]) >= 160;
        for (let y = 0; y < w.length / 4 / W; y++) {
          const row = [];
          for (let x = 0; x < W; x++) if (on((y * W + x) * 4)) { row.push(x); cols.add(x); }
          if (row.length) for (const [e, xs] of [[ends[0], row.slice(0, 6)], [ends[1], row.slice(-6)]]) {
            e.rows.push(xs[0]);
            for (const x of xs) {
              const j = (y * W + x) * 4;
              e.n++;
              if (w[j] - w[j + 2] > 14) e.gold++;
              e.light = Math.max(e.light, w[j] + w[j + 1] + w[j + 2]);
            }
          }
        }
        // an end is as tall as the rows that reach its outermost columns
        const [x0, x1] = [Math.min(...cols), Math.max(...cols)];
        const tall = [ends[0].rows.filter((x) => x < x0 + 8).length, ends[1].rows.filter((x) => x > x1 - 14).length];
        const { n, gold, light } = ends[tall[1] > tall[0] ? 1 : 0];
        return { cols: cols.size, n, gold, light, tall };
      }, [b64, none]);
      const shot = async (path) => (await page.screenshot(path ? { path } : {})).toString("base64");
      const frames = () => page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
      // a drag across turns it; step until it is narrowest, then back to there
      await page.mouse.move(640, 410);
      await page.mouse.down();
      let best = { cols: Infinity }, at = 0;
      for (let x = 0; x <= 300; x += 5) {
        await page.mouse.move(640 + x, 410);
        await frames();
        const m = await measure(await shot());
        if (m.cols < best.cols) { best = m; at = x; }
        else if (m.cols > best.cols + 40) break;
      }
      await page.mouse.move(640 + at, 410);
      await frames();
      const m = await measure(await shot(shots && `${shots}/${name}.png`));
      await page.mouse.up();
      assert.ok(m.cols < 120, `the card never turned edge on: ${m.cols} columns wide at best`);
      assert.ok(m.n > 1500, `the card's side isn't drawn: ${m.n} px`);
      assert.ok(Math.abs(m.tall[0] - m.tall[1]) > 40, `neither end of the card is the nearer: ${m.tall} px tall`);
      assert.ok(m.gold / m.n < 0.1, `the night card's side is gold: ${m.gold} of its ${m.n} px`);
      console.log(`ok ${name} (${m.cols} px wide, ${m.gold} of ${m.n} px gold, brightest ${m.light})`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
    }
    await ctx.close();
  }
  // a pile is layers: two cards lying one on the other never share a
  // depth, or their sides fight, and a night card in the pile shows
  // the gold of the ones over and under it. Both books, wide and narrow,
  // after turning a few pages, and a shot of a night card on top
  for (const width of [1280, 390]) {
    const name = `${ename}-${width}-pile-layers`;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height: width > 600 ? 820 : 844 }, deviceScaleFactor: 2 });
    await shut(ctx);
    const page = await ctx.newPage();
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      const i = await page.evaluate(() => { const d = window.__deck, t = (k) => window.magpieCard.tierOf(d.cards[k]); for (let k = 8; k < d.cards.length - 1; k++) if (t(k) === "black" && t(k + 1) !== "black") return k; return -1; });
      assert.ok(i >= 0, "no night card over another in the deck");
      await page.evaluate((i) => window.__deck.find(i), i);
      await settle(page);
      // every card in sight lies in its place, at its size: one still
      // sliding in is a few mm off for a moment
      await page.waitForFunction(() => { const d = window.__deck; if (!d.pin) return true; for (let k = 0; k < d.cards.length; k++) if (d.S[k] > 0.5 && (!d.pin[k] || d.S[k] < 0.995)) return false; return true; }, null, { timeout: 30000, polling: 100 });
      if (shots) await page.screenshot({ path: `${shots}/${name}.png` });
      const bad = await page.evaluate((i) => {
        const d = window.__deck, T = d.T ?? 0.011, th = (k) => (d.TH ? d.TH[k] : 1);
        const n = (k) => { const q = d.Q[k], x = q.x, y = q.y, z = q.z, w = q.w; return [2 * (x * z + w * y), 2 * (y * z - w * x), 1 - 2 * (x * x + y * y)]; };
        const on = [];
        for (let k = 0; k < d.cards.length; k++) if (d.S[k] > 0.5) on.push(k);
        const out = [];
        for (const a of on) for (const b of on) {
          if (b <= a) continue;
          const na = n(a), nb = n(b);
          if (Math.abs(na[0] * nb[0] + na[1] * nb[1] + na[2] * nb[2]) < 0.999) continue;
          const v = [d.P[b].x - d.P[a].x, d.P[b].y - d.P[a].y, d.P[b].z - d.P[a].z];
          const along = v[0] * na[0] + v[1] * na[1] + v[2] * na[2];
          const flat = Math.hypot(v[0] - along * na[0], v[1] - along * na[1], v[2] - along * na[2]);
          if (flat > d.CH * 0.9 * Math.min(d.S[a], d.S[b])) continue;
          const need = ((th(a) * d.S[a] + th(b) * d.S[b]) / 2) * T;
          if (Math.abs(along) < need - 1e-5) out.push([a, b, +Math.abs(along).toFixed(5), +need.toFixed(5)]);
        }
        // the three under the top one stay inside its outline
        const inv = (q, v) => { const x = -q.x, y = -q.y, z = -q.z, w = q.w, tx = 2 * (y * v[2] - z * v[1]), ty = 2 * (z * v[0] - x * v[2]), tz = 2 * (x * v[1] - y * v[0]); return [v[0] + w * tx + y * tz - z * ty, v[1] + w * ty + z * tx - x * tz, v[2] + w * tz + x * ty - y * tx]; };
        const rot = (q, v) => inv({ x: -q.x, y: -q.y, z: -q.z, w: q.w }, v);
        let peek = 0;
        for (let k = i + 1; k <= i + 3 && k < d.cards.length; k++)
          for (const [cx, cy] of [[-1, -1], [1, -1], [1, 1], [-1, 1]]) {
            const c = rot(d.Q[k], [(cx * d.CW * d.S[k]) / 2, (cy * d.CH * d.S[k]) / 2, 0]);
            const l = inv(d.Q[i], [d.P[k].x + c[0] - d.P[i].x, d.P[k].y + c[1] - d.P[i].y, d.P[k].z + c[2] - d.P[i].z]);
            peek = Math.max(peek, Math.abs(l[0]) - (d.CW * d.S[i]) / 2, Math.abs(l[1]) - (d.CH * d.S[i]) / 2);
          }
        return { n: on.length, out, top: d.TH ? d.TH[i] : 1, peek };
      }, i);
      assert.ok(bad.n > 20, `the piles aren't drawn: ${bad.n} cards`);
      assert.equal(bad.out.length, 0, `cards lying one on another share a depth: ${bad.out.length} pairs, e.g. ${JSON.stringify(bad.out.slice(0, 3))}`);
      // the night card on top shows a side of its own, not a hair
      assert.ok(bad.top > 0.99, `the card on top is ${bad.top.toFixed(2)} of a card thick`);
      // nor does the face of one under it show out from under its side
      assert.ok(bad.peek < 1e-4, `a card under the one on top shows ${(bad.peek * 100).toFixed(2)}% of a card past its edge`);
      console.log(`ok ${name} (${bad.n} cards in sight, under it ${(bad.peek * 100).toFixed(3)}% out)`);
    } catch (e) {
      fails++;
      console.log(`FAIL ${name}: ${e.message}`);
    }
    await ctx.close();
  }

  // A flick up deals the card in the hand: it flies off as thrown, the
  // camera follows it out, it stops up in the air wide side level, the
  // view kicked in at the stop, and holds still while the camera goes once
  // round it, then holds it face on, large, the bar out of the way. A touch brings
  // camera and card back. A flick deals after the finger rested first, and
  // up at a slant; a fast one deals before the finger lifts, which a
  // trackpad does late and a phone's edge swipe never; ↑ deals too, and a
  // touch on the strip beside the card's buttons reaches the card. A slow
  // drag, or a middling one that stopped before the finger lifted, only
  // turns it, and so does any flick or ↑ with reduced motion. A harder
  // flick throws it further.
  for (const [width, motion] of [[1280, "no-preference"], [390, "no-preference"], [1280, "reduce"]]) {
    const name = `${ename}-${width}-deal${motion === "reduce" ? "-still" : ""}`, H = width > 600 ? 820 : 844;
    runs++;
    const ctx = await browser.newContext({ viewport: { width, height: H }, locale: "en", deviceScaleFactor: 2, reducedMotion: motion });
    await shut(ctx);
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    try {
      await page.goto(`${base}/cards?lang=en`, { waitUntil: "load" });
      await page.waitForFunction(() => window.__deck && window.__deck.big.size > 0, null, { timeout: 15000 });
      await settle(page);
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => { const d = window.__deck; return d.big.has(d.state.held) && d.big.get(d.state.held).w >= 640; }, null, { timeout: 8000 });
      await aFrame(page);
      const still = () => page.waitForFunction(() => window.__deck.state.hand < 2e-4, null, { timeout: 30000, polling: 100 });
      await settle(page);
      await still();
      const held = await page.evaluate(() => window.__deck.state.held);
      const view = () => page.evaluate(() => {
        const d = window.__deck, i = d.state.held, c = d.camera;
        let x0 = 9, x1 = -9, y0 = 9, y1 = -9;
        for (const [x, y] of [[-1, -1], [1, -1], [1, 1], [-1, 1]]) {
          const v = d.P[i].clone().set((x * d.CW) / 2, (y * d.CH) / 2, 0).multiplyScalar(d.S[i]).applyQuaternion(d.Q[i]).add(d.P[i]).project(c);
          x0 = Math.min(x0, v.x); x1 = Math.max(x1, v.x); y0 = Math.min(y0, v.y); y1 = Math.max(y1, v.y);
        }
        const n = d.P[i].clone().set(0, 0, 1).applyQuaternion(d.Q[i]), to = c.position.clone().sub(d.P[i]).normalize(), m = d.P[i].clone().project(c);
        return { w: (x1 - x0) / 2, h: (y1 - y0) / 2, cx: (x0 + x1) / 2, cy: (y0 + y1) / 2, mx: m.x, my: m.y, face: n.dot(to), fov: c.fov, cam: c.position.toArray() };
      });
      const before = await view(), heldAt0 = await page.evaluate(() => window.__deck.P[window.__deck.state.held].toArray()), hand = await tone(page), handTone = hand.mean;
      const cx = width / 2, cy = H / 2;
      // the finger down, resting `rest` ms, n moves of (dx, dy) `gap` ms
      // apart, resting `stop` ms more, and up
      const fling = async (x, y, dx, dy, n, gap, rest = 0, stop = 0) => {
        await page.mouse.move(x, y);
        await page.mouse.down();
        if (rest) await page.waitForTimeout(rest);
        for (let k = 1; k <= n; k++) { await page.mouse.move(x + k * dx, y + k * dy); if (gap) await page.waitForTimeout(gap); }
        if (stop) await page.waitForTimeout(stop);
        await page.mouse.up();
      };
      const dealt = () => page.evaluate(() => window.__deck.state.deal);
      const undeal = async () => {
        await page.mouse.click(cx, cy);
        await page.waitForFunction(() => window.__deck.state.deal === null, null, { timeout: 2000 });
        await settle(page);
        await still();
      };
      // slow, up the card: a turn
      await fling(cx, cy, 0, -8, 12, 30);
      assert.equal(await dealt(), null, "a slow drag dealt the card");
      await still();
      // a middling drag that stopped before the finger lifted: a turn
      await fling(cx, cy + 80, 0, -8, 8, 16, 0, 250);
      assert.equal(await dealt(), null, "a middling drag the finger stopped before lifting dealt the card");
      await still();
      // the strip the card's buttons sit in reaches the card beside them
      const strip = await page.evaluate(() => { const r = document.querySelector(".dk-acts").getBoundingClientRect(); return [6, r.top + r.height / 2]; });
      assert.equal(await page.evaluate(([x, y]) => document.elementFromPoint(x, y).id, strip), "dk-gl", "the buttons' strip covers the card beside them");
      if (motion !== "reduce") {
        // the finger rests first, then flicks: a deal
        await fling(cx, cy + 80, 0, -45, 4, 0, 600);
        assert.ok(await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 }).catch(() => null), "a flick after the finger rested didn't deal the card");
        await undeal();
        // fast, and the finger never lifts (a trackpad's late click, a
        // phone's edge swipe): a deal at once, and the lift then is nothing
        await page.mouse.move(cx, cy + 80);
        await page.mouse.down();
        for (let k = 1; k <= 4; k++) await page.mouse.move(cx, cy + 80 - k * 45);
        assert.ok(await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 }).catch(() => null), "a fast flick didn't deal before the finger lifted");
        await page.mouse.move(cx + 200, cy - 300);
        await page.mouse.up();
        await page.waitForTimeout(100);
        assert.ok(await dealt(), "the lift after a deal undid it");
        await undeal();
        // ↑: a deal
        await page.keyboard.press("ArrowUp");
        assert.ok(await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 }).catch(() => null), "↑ didn't deal the card");
        await undeal();
        // up at a slant: a deal
        await fling(cx - 60, cy + 80, 36, -40, 4, 0);
        assert.ok(await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 }).catch(() => null), "a flick up at a slant didn't deal the card");
        await undeal();
        // a harder flick throws it further
        const reach = async (dy) => {
          await fling(cx, cy + 100, 0, dy, 6, 16);
          await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 });
          const d = await dealt();
          await undeal();
          return d;
        };
        const soft = await reach(-24), hard = await reach(-70);
        assert.ok(hard.speed > soft.speed * 1.5 && hard.reach > soft.reach * 1.3, `a harder flick didn't throw it further: ${JSON.stringify([soft, hard])}`);
        // a hard one goes a long way, many times its own length off
        assert.ok(hard.reach > 45, `a hard flick doesn't go far: ${hard.reach.toFixed(2)}`);
        console.log(`  ${name}: soft ${soft.speed.toFixed(1)}/s reaches ${soft.reach.toFixed(2)}, hard ${hard.speed.toFixed(1)}/s reaches ${hard.reach.toFixed(2)}`);
      }
      // the held card's turn, each frame of the deal's flight, for its spin
      if (motion !== "reduce") await page.evaluate(() => {
        const d = window.__deck, got = (window.__spin = []);
        const tick = () => {
          const g = d.state.deal;
          if (g && g.land && d.state.t - g.t0 > g.land + 0.1) return;
          if (g) got.push([d.state.t - g.t0, ...d.Q[d.state.held].toArray(), d.state.smear || 0]);
          requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      });
      // quick, short, up: a deal
      await fling(cx, cy + 80, 8, -45, 4, 0);
      if (motion === "reduce") {
        await page.waitForTimeout(300);
        assert.equal(await page.evaluate(() => window.__deck.state.deal), null, "dealt with reduced motion");
        await page.keyboard.press("ArrowUp");
        await page.waitForTimeout(300);
        assert.equal(await page.evaluate(() => window.__deck.state.deal), null, "↑ dealt with reduced motion");
        console.log(`ok ${name}`);
        await ctx.close();
        continue;
      }
      await page.waitForFunction(() => window.__deck.state.deal, null, { timeout: 2000 });
      const at = (t) => page.waitForFunction((t) => { const d = window.__deck; return d.state.deal && d.state.t - d.state.deal.t0 > t; }, t, { timeout: 8000, polling: "raf" });
      // it is a while in the air, and the camera goes with it from the
      // start: the card in the middle of the frame, the camera about as
      // near it as in the hand, and gone about as far as it has
      const d0 = await dealt();
      assert.ok(d0.land >= 3.2, `the card isn't long in the air: ${d0.land}s`);
      assert.ok(d0.reach >= 3, `the card doesn't go far: ${d0.reach}`);
      assert.ok(d0.turns / d0.land >= 3, `the card doesn't spin fast: ${d0.turns} turns in ${d0.land}s`);
      const near = await page.evaluate((p) => window.__deck.camera.position.distanceTo(new window.__deck.P[0].constructor(...p)), heldAt0);
      for (const t of [0.25, 0.3 * d0.land, 0.5 * d0.land, 0.7 * d0.land]) {
        await at(t);
        const fly = await view();
        const [gone, far, went] = await page.evaluate(([p, c]) => {
          const d = window.__deck, V = d.P[0].constructor, i = d.state.held;
          return [d.P[i].distanceTo(new V(...p)), d.camera.position.distanceTo(d.P[i]), d.camera.position.distanceTo(new V(...c))];
        }, [heldAt0, before.cam]);
        if (shots) await page.screenshot({ path: `${shots}/${name}-${t.toFixed(2)}.png` });
        if (t === 0.25) {
          // smeared, it is still there in the frame's middle: its rim and
          // its face, not the bare backdrop, and not blown out to white
          const k = await page.evaluate(() => window.__deck.state.smear), tn = await tone(page);
          assert.ok(k >= 2, `the card spinning as it leaves isn't smeared: ${k}`);
          assert.ok(tn.busy > 0.05, `the smeared card isn't drawn: ${tn.busy.toFixed(3)} of the middle off the backdrop`);
          assert.ok(tn.glare < 0.2, `the smeared card is blown out: ${tn.glare.toFixed(3)} of the middle white`);
          console.log(`  ${name}: smeared from ${k} turns at ${t}s, ${tn.busy.toFixed(3)} of the middle drawn, ${tn.glare.toFixed(3)} white`);
        }
        assert.ok(gone > 0.3, `at ${t}s the card hasn't gone far: ${gone}`);
        assert.ok(went > gone * 0.4, `at ${t}s the camera hasn't gone with it: ${went} of ${gone}`);
        if (t === 0.25) continue;
        // its middle: spinning, it stands up near the camera now and then,
        // and its near end, drawn big, would pull its corners' middle off
        assert.ok(Math.abs(fly.mx) < 0.35 && Math.abs(fly.my) < 0.35, `at ${t}s the card isn't in the middle: ${JSON.stringify(fly)}`);
        assert.ok(far < near * 1.4, `at ${t}s the camera fell behind: ${far} from it, ${near} in the hand`);
        assert.ok(went > gone * 0.7, `at ${t}s the camera hasn't gone with it: ${went} of ${gone}`);
      }
      // it stops in the air, over where it left the hand, its wide side
      // level and standing up, and holds still while the camera, after the
      // punch in at the stop, goes once round it and comes back before its
      // face, low under its middle
      const d = await dealt();
      assert.ok(typeof d.land === "number" && Array.isArray(d.at), `the card never stops: ${JSON.stringify(d)}`);
      const rest = () => page.evaluate(() => {
        const d = window.__deck, i = d.state.held, c = d.camera, q = d.Q[i], V = d.P[0].constructor;
        const x = new V(1, 0, 0).applyQuaternion(q), n = new V(0, 0, 1).applyQuaternion(q), to = c.position.clone().sub(d.P[i]);
        return { xy: x.y, ny: n.y, p: d.P[i].toArray(), q: q.toArray(), y: d.P[i].y, camy: c.position.y, fov: c.fov, a: Math.atan2(to.z, to.x), far: to.length() };
      });
      await at(d.land + 0.05);
      // it spins fast as it leaves the hand, ten turns a second or so, and
      // keeps much of that half way, the air braking it to still as it
      // stops. A turn
      // from frames under 1/30s apart, where it can't alias
      const spin = await page.evaluate(() => window.__spin);
      const rate = (a, b) => {
        const r = [];
        for (let k = 1; k < spin.length; k++) {
          const [t0, ...p] = spin[k - 1].slice(0, 5), [t1, ...q] = spin[k].slice(0, 5), dt = t1 - t0;
          if (t0 < a * d.land || t1 > b * d.land || dt <= 0 || dt > 1 / 30) continue;
          const dot = Math.min(1, Math.abs(p[0] * q[0] + p[1] * q[1] + p[2] * q[2] + p[3] * q[3]));
          r.push((2 * Math.acos(dot)) / (2 * Math.PI) / dt);
        }
        r.sort((x, y) => x - y);
        return r.length >= 3 ? r[r.length >> 1] : NaN;
      };
      const w = [rate(0, 0.03), rate(0.45, 0.55), rate(0.9, 1)], qs = [rate(0.22, 0.28)];
      console.log(`  ${name}: spins ${w.map((x) => x.toFixed(2))} turns/s leaving, half way, stopping; ${qs[0].toFixed(2)} a quarter way`);
      assert.ok(w[0] >= 12 && w[0] <= 17, `the card doesn't spin fast as it leaves the hand, or spins too fast: ${w[0]} turns/s`);
      // the air brakes it hardest near the hand, where the card is fast:
      // it loses more of its spin over the first quarter than the second
      assert.ok(w[0] - qs[0] > qs[0] - w[1], `the spin isn't braked hardest near the hand: ${w[0]}, ${qs[0]}, ${w[1]} turns/s leaving, a quarter and half way`);
      // that fast, each frame is drawn smeared over its turn, from many
      // turns while it spins fastest, and sharp again as it slows to a stop
      const sub = (a, b) => spin.filter((r) => r[0] >= a * d.land && r[0] <= b * d.land).map((r) => r[5]);
      const fast = sub(0, 0.2), slow = sub(0.97, 1);
      assert.ok(fast.length >= 3 && fast.filter((k) => k >= 6).length >= fast.length * 0.8, `the fast spin isn't smeared: ${fast.join(" ")}`);
      assert.ok(slow.every((k) => k === 0), `the card is still smeared as it stops: ${slow.join(" ")}`);
      assert.ok(w[1] > w[0] * 0.25, `the spin dies early: ${w[1]} turns/s half way, ${w[0]} leaving`);
      assert.ok(w[1] < w[0] * 0.6, `the air doesn't brake the spin: ${w[1]} turns/s half way, ${w[0]} leaving`);
      assert.ok(w[2] < 0.5, `the card still spins as it stops: ${w[2]} turns/s`);
      const kick = await rest(), glare = [(await tone(page)).glare];
      if (shots) await page.screenshot({ path: `${shots}/${name}-stop.png` });
      const go = [kick];
      for (const o of [0.25, 0.5, 0.75]) {
        await at(d.land + d.wait + o * d.orbit);
        go.push(await rest());
        if (shots) await page.screenshot({ path: `${shots}/${name}-round-${o}.png` });
      }
      await at(d.land + d.wait + d.orbit + 0.3);
      const r2 = await rest();
      go.push(r2);
      const r1 = go[1];
      assert.ok(r2.y > d.from[1] + 0.2, `the card didn't stop up in the air: at ${r2.y}, thrown from ${d.from[1]}`);
      assert.ok(Math.abs(r2.xy) < 0.15 && Math.abs(r2.ny) < 0.3, `the card isn't wide side level and standing: ${JSON.stringify(r2)}`);
      const turned = 2 * Math.acos(Math.min(1, Math.abs(r1.q.reduce((a, v, k) => a + v * r2.q[k], 0))));
      assert.ok(r1.p.every((v, k) => Math.abs(v - r2.p[k]) < 1e-4) && r1.p.every((v, k) => Math.abs(v - d.at[k]) < 1e-4) && turned < 1e-3, `the card didn't hold still: ${JSON.stringify([r1, r2])}`);
      // once round: each step the same way, a quarter or more, and all of them a whole turn
      let way = 0;
      const steps = go.slice(1).map((g, k) => { let s = g.a - go[k].a; while (s > Math.PI) s -= 2 * Math.PI; while (s < -Math.PI) s += 2 * Math.PI; return s; });
      for (const s of steps) way += s;
      assert.ok(steps.every((s) => Math.sign(s) === Math.sign(steps[0]) && Math.abs(s) > 0.6) && Math.abs(Math.abs(way) - 2 * Math.PI) < 0.1, `the camera didn't go once round it: ${JSON.stringify(steps)}`);
      assert.ok(go.every((g) => g.far > r2.far * 0.95 && g.far < r2.far * 1.15), `the camera didn't keep its distance going round: ${JSON.stringify(go.map((g) => g.far))}`);
      assert.ok(r2.camy < r2.y, `the camera isn't low: ${JSON.stringify(r2)}`);
      assert.ok(kick.fov < r2.fov * 0.99, `the view didn't kick in at the stop: ${JSON.stringify([kick.fov, r2.fov])}`);
      const shot = await view();
      if (shots) await page.screenshot({ path: `${shots}/${name}-3.png` });
      // the shot: large, in the middle, face on, larger than in the hand
      assert.ok(shot.w > 0.6 && shot.w < 0.95 && shot.h < 0.95, `the card isn't large in the shot: ${JSON.stringify(shot)}`);
      assert.ok(shot.w * shot.h > before.w * before.h * 1.1, `the card is no larger than in the hand: ${JSON.stringify([shot, before])}`);
      assert.ok(Math.abs(shot.cx) < 0.15 && Math.abs(shot.cy) < 0.2, `the card isn't in the middle of the shot: ${JSON.stringify(shot)}`);
      assert.ok(shot.face > 0.9, `the card doesn't face the camera: ${shot.face}`);
      assert.ok(shot.fov < before.fov - 1, `the camera didn't narrow: ${shot.fov}`);
      const got = await tone(page), shotTone = got.mean;
      glare.push(got.glare);
      console.log(`  ${name}: face ${shotTone.toFixed(1)} in the shot, ${handTone.toFixed(1)} in the hand; glare ${glare.map((g) => g.toFixed(3))}, ${hand.glare.toFixed(3)} in the hand; ground ${got.ground.toFixed(1)}, ${hand.ground.toFixed(1)} in the hand`);
      // close up, the key light's glare isn't a veil on its face (not a
      // quarter round: there the night card's bird faces the key light and
      // is lit full, paint as bright as any glare)
      assert.ok(Math.max(...glare) < 0.05, `the key light's glare sits on the card's face: ${glare.map((g) => g.toFixed(3))} at the stop and in the shot`);
      // nor the room's light a milky veil over the black, in the shot or in
      // the hand: a clear coat's was, and the card looked laminated
      assert.ok(Math.max(got.ground, hand.ground) < 30, `the black card is grey: ${got.ground.toFixed(1)} in the shot, ${hand.ground.toFixed(1)} in the hand`);
      assert.ok(shotTone < handTone * 0.6, `the card's face is washed out in the shot: ${shotTone.toFixed(1)}, ${handTone.toFixed(1)} in the hand`);
      assert.equal(await page.$eval(".dk-bar", (b) => getComputedStyle(b).visibility), "hidden");
      assert.equal(await page.$eval(".dk-acts", (b) => getComputedStyle(b).visibility), "hidden", "the card's buttons are over the shot");
      // a touch: both come back, the card still in the hand, not turned over
      await page.mouse.click(cx, cy);
      await page.waitForFunction(() => window.__deck.state.deal === null, null, { timeout: 2000 });
      await settle(page);
      await still();
      const after = await view();
      assert.equal(await page.evaluate(() => window.__deck.state.held), held, "the touch put the card down");
      assert.ok(Math.abs(after.fov - before.fov) < 0.05 && after.cam.every((v, k) => Math.abs(v - before.cam[k]) < 1e-3), `the camera didn't come back: ${JSON.stringify([before, after])}`);
      assert.ok(Math.abs(after.w - before.w) < 0.02 && after.face > 0.99, `the card isn't back in the hand: ${JSON.stringify([before, after])}`);
      assert.equal(await page.$eval(".dk-bar", (b) => getComputedStyle(b).visibility), "visible");
      assert.equal(await page.$eval(".dk-acts", (b) => getComputedStyle(b).visibility), "visible");
      assert.deepEqual(errors, []);
      console.log(`ok ${name} (shot ${shot.w.toFixed(2)} wide, hand ${before.w.toFixed(2)})`);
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
  await shut(ctx);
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
if (outside.size) { fails++; runs++; console.log(`FAIL asked outside: ${[...outside].slice(0, 5).join(" ")}`); }
console.log(`${runs - fails}/${runs} ok`);
process.exit(fails ? 1 : 0);
