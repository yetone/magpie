// Run with Node's test runner and Playwright on the module path; see README.md.
// Share on the Routing groups page's savings card hands on a picture, not
// a sentence (the owner, 12-05: 应该分享的是个图片吧？是一个完美的截图):
// sharecard.js draws the card on a canvas, 1200×630 at twice the pixels,
// and the window copies it through /api/image. Here the picture copied is
// a PNG of that size, drawn (not a blank card), with the sum in large type
// where the card puts it, nothing run past its column into the margin
// (German's key did), in the window's own light and dark, and every
// word on it in the reader's language. Every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = ["mix", "even"].map((id) => ({ id, name: id[0].toUpperCase() + id.slice(1), members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) }));
const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
const all = Array.from({ length: 30 }, (_, i) => ({ day: dayOf(29 - i), cost: i % 3 ? 12.5 / 20 : 0, alone: i % 3 ? 63.8 / 20 : 0 }));
const saved = {
  period: "30d", cost: 12.5, alone: 63.8, calls: 40, unpriced: 0, days: all,
  groups: [
    { id: "mix", name: "Mix", cost: 5, alone: 44.66, member: "b/dear", calls: 30, daily: all.map((d) => [d.cost * 0.4, d.alone * 0.7]) },
    { id: "even", name: "Even", cost: 7.5, alone: 19.14, member: "b/dear", calls: 10, daily: all.map((d) => [d.cost * 0.6, d.alone * 0.3]) },
  ],
};

// what the card says in each language, beside the sum, the groups and usemagpie.ai
const words = {
  en: { k: "Smart routing", s: "Saved $51.30", pct: "80% less", when: "Past 30 days", spent: "Spent with routing" },
  zh: { k: "智能路由", s: "已省 $51.30", pct: "少花 80%", when: "近 30 天", spent: "用路由实际花费" },
  "zh-TW": { k: "智慧路由", s: "已省 $51.30", pct: "少花 80%", when: "近 30 天", spent: "用路由實際花費" },
  ja: { k: "スマートルーティング", s: "節約額 $51.30", pct: "80% 削減", when: "過去 30 日", spent: "ルーティングでの支出" },
  de: { k: "Smartes Routing", s: "Gespart: $51.30", pct: "80 % weniger", when: "Letzte 30 Tage", spent: "Mit Routing ausgegeben" },
  ko: { k: "스마트 라우팅", s: "절감액 $51.30", pct: "80% 절감", when: "최근 30일", spent: "라우팅을 쓴 비용" },
};

function serve(lang, theme, seen, answer) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/saved") return json(answer);
    if (url.pathname === "/api/image") {
      const b = r.request().postDataJSON();
      seen.images.push(b);
      return json(b.action === "save" ? { path: "~/Downloads/" + b.name + ".png" } : { ok: true });
    }
    if (url.pathname === "/api/copy") {
      seen.copied.push(r.request().postDataJSON().text);
      return json({});
    }
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const boot = 15000;

// share: the page open on the groups, Share pressed, the PNG it copied
async function share(t, engine, lang, theme = "light", answer = saved) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" })).newPage();
  t.after(() => browser.close());
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], seen = { images: [], copied: [] };
  page.on("pageerror", (e) => errors.push(e.message));
  // the page's own address only: WebKit routes the picture's blob: URL too
  await page.route("http://magpie.test/**", serve(lang, theme, seen, answer));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator("#view-groups .sv-share").waitFor({ timeout: boot });
  await page.locator("#view-groups .sv-share").click();
  await page.locator("#modal .sv-sheet .sv-copy.done").waitFor();
  assert.equal(seen.images.length, 1, "copied as the sheet opened");
  assert.deepEqual(seen.copied, [], "no sentence copied");
  const png = Buffer.from(seen.images[0].png, "base64");
  if (process.env.ARTIFACT_DIR) {
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-saved-card.png`), png);
    await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-saved-card-sheet.png`) });
  }
  return { page, errors, png, said: await page.evaluate(() => window.savedCard.said) };
}

// look: the picture read back in the page, pixel by pixel: how many differ
// from the backdrop, how many in the sum's place are near the ink's colour
// (the card's left column, under its label), and the backdrop's colour
async function look(page, png) {
  return page.evaluate(async (b64) => {
    const img = new Image();
    img.src = "data:image/png;base64," + b64;
    await img.decode();
    const c = document.createElement("canvas");
    c.width = img.naturalWidth;
    c.height = img.naturalHeight;
    const ctx = c.getContext("2d");
    ctx.drawImage(img, 0, 0);
    const d = ctx.getImageData(0, 0, c.width, c.height).data;
    const at = (x, y) => { const i = (y * c.width + x) * 4; return [d[i], d[i + 1], d[i + 2]]; };
    const bg = at(4, 4), card = at(1200, 280);
    const far = (p, q, n) => Math.abs(p[0] - q[0]) + Math.abs(p[1] - q[1]) + Math.abs(p[2] - q[2]) > n;
    let drawn = 0;
    for (let y = 0; y < c.height; y += 3) for (let x = 0; x < c.width; x += 3) if (far(at(x, y), card, 24) && far(at(x, y), bg, 24)) drawn++;
    // the rows with ink in the left column, from the label down: each line
    // of type a band, and the room between one and the next
    const rows = [];
    for (let y = 2 * 160; y < 2 * 420; y++) {
      let on = false;
      for (let x = 2 * 72; x < 2 * 560 && !on; x++) on = far(at(x, y), card, 60);
      const last = rows.at(-1);
      if (on && last && y - last[1] <= 8) last[1] = y;
      else if (on) rows.push([y, y]);
    }
    const gaps = rows.slice(1, 3).map((b, i) => (b[0] - rows[i][1]) / 2);
    let ink = 0;
    for (let y = 2 * 214; y < 2 * 306; y += 2) for (let x = 2 * 72; x < 2 * 360; x += 2) if (far(at(x, y), card, 200)) ink++;
    // the card's right margin, past the column's end (1128) to its edge
    // (1176): a word or a line run past the column shows here
    let margin = 0;
    for (let y = 2 * 40; y < 2 * 590; y += 2) for (let x = 2 * 1134; x < 2 * 1170; x += 2) if (far(at(x, y), card, 24)) margin++;
    return { w: c.width, h: c.height, drawn, ink, gaps, margin, bg, card };
  }, png.toString("base64"));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: Share copies a picture of the card, drawn with the sum in the reader's words`, async (t) => {
      const { page, errors, png, said } = await share(t, engine, lang);
      // a PNG of the card's size, twice its pixels
      assert.equal(png.subarray(1, 4).toString(), "PNG");
      assert.deepEqual([png.readUInt32BE(16), png.readUInt32BE(20)], [2400, 1260]);
      const px = await look(page, png);
      assert.deepEqual([px.w, px.h], [2400, 1260]);
      assert(px.drawn > 4000, `a card drawn, not a blank one: ${px.drawn}`);
      assert(px.ink > 800, `the sum in large type in its place: ${px.ink}`);
      // the sum's type shrinks to its words; the room round it doesn't grow
      assert(px.gaps.length === 2 && px.gaps.every((g) => g >= 18 && g <= 46), `the label, the sum and the percent close together: ${px.gaps}`);
      assert(Math.abs(px.gaps[0] - px.gaps[1]) <= 16, `and evenly: ${px.gaps}`);
      assert.deepEqual(px.card, [255, 255, 255], "the light card");
      assert.equal(px.margin, 0, "nothing drawn past the column, into the card's margin");
      for (const want of [w.s, w.k, w.pct, w.when, w.spent, "Mix", "$39.66", "Even", "$11.64", "usemagpie.ai", "magpie"]) assert(said.includes(want), `${want} on the card: ${JSON.stringify(said)}`);
      for (const s of said) {
        assert(!/\{[a-z]+\}/.test(s), `a placeholder left in ${JSON.stringify(s)}`);
        if (lang !== "en") assert(!/^(Smart routing|Saved .*|Spent with routing|Today)$/.test(s), `English on a ${lang} card: ${s}`);
      }
      const sheet = page.locator("#modal .sv-sheet");
      if (lang !== "en") assert.notEqual(await sheet.locator(".sv-save").textContent(), "Save image");
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the card is drawn in the window's dark colours too`, async (t) => {
    const { page, errors, png } = await share(t, engine, "en", "dark");
    const px = await look(page, png);
    assert.deepEqual(px.bg, [0x1a, 0x1a, 0x1e], "the dark backdrop");
    assert.deepEqual(px.card, [0x23, 0x23, 0x27], "the dark card");
    assert(px.drawn > 4000, `drawn: ${px.drawn}`);
    assert(px.ink > 800, `the sum in light ink: ${px.ink}`);
    assert.equal(px.margin, 0, "nothing in the card's margin");
    assert.deepEqual(errors, []);
  });

  // the page's chart had its cost line leave over the top (iTialx on X,
  // 12-24); the card's is the same two lines, under its key at 179
  test(`${engine}: a day dearer than the priciest member alone stays under the chart's key`, async (t) => {
    const at = saved.days.findIndex((d) => d.alone > 0);
    const over = { ...saved, days: saved.days.map((d, i) => (i === at ? { ...d, cost: 3 * Math.max(...saved.days.map((x) => x.alone)) } : d)) };
    const green = async (answer) => {
      const { page, errors, png } = await share(t, engine, "en", "light", answer);
      assert.deepEqual(errors, []);
      // the solid line's green, in the chart's own columns: over its top
      // (CY 214, less the stroke) under the key, and in it
      return page.evaluate(async (b64) => {
        const img = new Image();
        img.src = "data:image/png;base64," + b64;
        await img.decode();
        const c = document.createElement("canvas");
        c.width = img.naturalWidth;
        c.height = img.naturalHeight;
        const ctx = c.getContext("2d");
        ctx.drawImage(img, 0, 0);
        const count = (y0, y1) => {
          const d = ctx.getImageData(2 * 640, 2 * y0, 2 * 488, 2 * (y1 - y0)).data;
          let n = 0;
          for (let i = 0; i < d.length; i += 4) if (d[i + 1] > d[i] + 40 && d[i + 1] > d[i + 2] + 20) n++;
          return n;
        };
        return { above: count(192, 214), inside: count(214, 366) };
      }, png.toString("base64"));
    };
    const px = await green(over);
    assert(px.inside > 200, `the line drawn in its place: ${px.inside}`);
    assert.equal(px.above, 0, "none of it over the chart's top");
  });
}
