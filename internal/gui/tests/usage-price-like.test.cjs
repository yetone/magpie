// Run with Node's test runner and Playwright on the module path; see README.md.
// Kelen_Yc on X: a relay renames the models it serves
// (gemini-4-neon-cc-format, claude-opus-5-5-medium-thinking, hy4std), no
// list prices them, and Usage said "15 models unpriced". A model's Set
// price… sheet with no price at all offers the known model it most likely
// is, with that one's price ("Use the price of gemini-4-neon"), a click
// that keeps it (POST /api/model-price {model, like}) and reads the page
// again. Other model… searches every model a maker prices in the app's
// menu, over the sheet. Opened again, the sheet says which model it is
// counted at, its boxes greyed at that model's price, cache read and write
// too (StudyingPython on X), and Restore default takes that away with any
// price. A model
// with a list price is offered none of it. Narrow window, both engines,
// every language; no backend, the API is faked, and MAGPIE_ASSETS selects
// older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

const G = (id, name, tokens, extra) => ({ id, name, icon: "generic", calls: 10, input: tokens - 100, output: 100, cache_read: 0, cache_write: 0, cost: 0, ...extra });
const NEON = "gemini-4-neon-cc-format", OPUS = "claude-opus-5-5-medium-thinking";
const usage = {
  calls: 30, errors: 0, input: 1499700, output: 300, reasoning: 0, cache_read: 0, cache_write: 0, unpriced: 20, cost: 1.5, bucket: "day",
  series: [], path: "~/.config/magpie/usage.jsonl", agents: [G("pi", "Pi", 1500000)],
  models: [
    G("relay/sol-7", "sol-7", 900000, { provider: "relay", model: "sol-7", cost: 1.5 }),
    G("relay/" + NEON, NEON, 400000, { provider: "relay", model: NEON, unpriced: 10 }),
    G("relay/" + OPUS, OPUS, 200000, { provider: "relay", model: OPUS, unpriced: 10 }),
  ],
};
const P = (input, output) => ({ input, output, cache_read: input / 10, cache_write: 0 });
const KNOWN = [
  { model: "claude-opus-5", name: "Claude Opus 5", price: P(5, 25) },
  { model: "claude-opus-5-5", name: "Claude Opus 5.5", price: { ...P(4, 20), cache_write: 5, cache_write_1h: 8 } },
  { model: "gemini-4-neon", name: "Gemini 4 Neon", price: P(3, 15) },
  { model: "gpt-6-astra", name: "GPT-6 Astra", price: P(10, 40) },
  ...Array.from({ length: 40 }, (_, i) => ({ model: "filler-model-" + i, name: "Filler " + i, price: P(1, 2) })),
];
const LIKELY = { [NEON]: KNOWN[2], [OPUS]: KNOWN[1] };

function serve(lang, state, asks) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [{ id: "pi", name: "Pi", icon: "pi" }], profiles: [], settings: settings() });
    if (url.pathname === "/api/model-price/models") { asks.known++; return json(KNOWN); }
    if (url.pathname === "/api/model-price") {
      const body = req.method() === "POST" ? JSON.parse(req.postData()) : null;
      const model = body ? body.model : url.searchParams.get("model");
      if (body) {
        asks.posts.push(body);
        // a price typed keeps the link; Restore default (null) ends it
        if ("like" in body) state.like[model] = body.like; else if (body.price === null) delete state.like[model];
      } else asks.gets.push(model);
      const like = KNOWN.find((k) => k.model === state.like[model]);
      const maker = model === "sol-7" ? P(0.5, 2) : undefined;
      return json({ model, price: null, maker, like, likely: like || maker ? undefined : LIKELY[model] });
    }
    if (url.pathname === "/api/usage") { asks.usage++; return json(usage); }
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: ["/test/sessions"] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const L = {
  en: { use: "Use the price of gemini-4-neon", other: "Other model…", now: "Counted at the price of gemini-4-neon", head: "Count it at the price of", search: "Search models", linked: `${NEON} is counted at the price of gemini-4-neon`, back: "Restore default", list: `${NEON} is counted at its list price again` },
  zh: { use: "使用 gemini-4-neon 的价格", other: "其他模型…", now: "按 gemini-4-neon 的价格计算", head: "按哪个模型的价格计算", search: "搜索模型", linked: `${NEON} 已按 gemini-4-neon 的价格计算`, back: "恢复默认", list: `${NEON} 已恢复按标价计算` },
  "zh-TW": { use: "使用 gemini-4-neon 的價格", other: "其他模型…", now: "按 gemini-4-neon 的價格計算", head: "按哪個模型的價格計算", search: "搜尋模型", linked: `${NEON} 已按 gemini-4-neon 的價格計算` },
  ja: { use: "gemini-4-neon の価格を使う", other: "別のモデル…", now: "gemini-4-neon の価格で計算", head: "どのモデルの価格で計算するか", search: "モデルを検索", linked: `${NEON} は gemini-4-neon の価格で計算されます` },
  de: { use: "Preis von gemini-4-neon verwenden", other: "Anderes Modell…", now: "Zum Preis von gemini-4-neon gezählt", head: "Zum Preis welches Modells zählen", search: "Modelle suchen", linked: `${NEON} wird zum Preis von gemini-4-neon gezählt` },
};

// the sheet fits the window: nothing in it wider than the dialog, no
// sideways scroll
const fits = (p) => p.evaluate(() => {
  const ed = document.querySelector(".price-ask"), r = ed.getBoundingClientRect();
  const out = [...ed.querySelectorAll("input, button, b, p, span")].filter((n) => !n.hidden && n.getClientRects().length && n.getBoundingClientRect().right > r.right + 1).map((n) => n.outerHTML.slice(0, 80));
  return { out, wide: document.documentElement.scrollWidth <= innerWidth + 1, inside: r.left >= 0 && r.right <= innerWidth };
});
// what is drawn at an element's middle is that element: nothing over it
const onTop = (loc) => loc.evaluate((n) => { const r = n.getBoundingClientRect(); const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2); return !!at && (at === n || n.contains(at)) && r.left >= 0 && r.right <= innerWidth; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a renamed model is priced like the model it is", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(L))) {
      const w = L[lang];
      for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [420, 1100])) {
        await t.test(lang + " " + width, async () => {
          const errors = [];
          const state = { like: {} }, asks = { posts: [], gets: [], usage: 0, known: 0 };
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", serve(lang, state, asks));
          await p.goto("http://magpie.test/?view=usage");

          // the Overview's "2 models unpriced": a pick opens its sheet
          const note = p.locator("#usageCost .unpriced.pick");
          await note.waitFor();
          await note.click();
          const menu = p.locator(".proto-menu.sess-menu");
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: NEON }).click();
          const sheet = p.locator("#modal .price-ask");
          await sheet.waitFor();
          assert.equal(asks.gets.at(-1), NEON);

          // the likeliest model, its price beside it, and Other model…
          const use = sheet.locator(".price-like-use");
          assert.equal((await use.evaluate((b) => b.firstChild.textContent)).trim(), w.use);
          assert.equal((await use.locator(".price-like-per").textContent()).trim(), "$3 / $15");
          assert.equal((await sheet.locator(".price-like-other").textContent()).trim(), w.other);
          assert.equal(await sheet.locator(".bar button", { hasText: w.back || "Restore default" }).count(), 0, "nothing set: nothing to restore");
          let f = await fits(p);
          assert.deepEqual(f.out, []);
          assert.ok(f.wide && f.inside, JSON.stringify(f));
          assert.ok(await onTop(use), "the offer is in sight");

          // one click keeps it, and the page is read again
          let before = asks.usage;
          await use.click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(asks.posts, [{ model: NEON, like: "gemini-4-neon" }]);
          await p.locator("#status", { hasText: w.linked }).waitFor();
          for (let i = 0; i < 50 && asks.usage === before; i++) await p.waitForTimeout(20);
          assert.ok(asks.usage > before, "the page is read again");

          // opened again: what it is counted at; Other model… searches
          await note.click();
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: NEON }).click();
          await sheet.waitFor();
          assert.equal((await sheet.locator(".price-like-now").textContent()).trim(), w.now);
          assert.equal(await sheet.locator(".price-like-use").count(), 0);
          const other = sheet.locator(".price-like-other");
          await other.click();
          const pick = p.locator(".proto-menu.price-like-menu");
          await pick.waitFor();
          assert.equal((await pick.locator(".pm-head").textContent()).trim(), w.head);
          const q = pick.locator(".sc-q");
          assert.equal(await q.getAttribute("placeholder"), w.search);
          assert.equal(await pick.locator(".pm-item").count(), KNOWN.length);
          assert.equal(await pick.locator(".pm-item.on .pm-name").textContent(), "gemini-4-neon", "the one it is priced like is ticked");
          await q.fill("opus 5.5");
          assert.deepEqual(await pick.locator(".pm-item:not([hidden]) .pm-name").allTextContents(), ["claude-opus-5-5"], "found by its name too");
          const item = pick.locator(".pm-item:not([hidden])").first();
          assert.equal((await item.locator(".pm-note").textContent()).trim(), "$4 / $20");
          assert.ok(await onTop(item), "the menu is over the sheet and in the window");
          before = asks.usage;
          await item.click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(asks.posts.at(-1), { model: NEON, like: "claude-opus-5-5" });
          assert.equal(asks.known, 1);
          for (let i = 0; i < 50 && asks.usage === before; i++) await p.waitForTimeout(20);

          // StudyingPython on X: opened again, its boxes show greyed what
          // it is counted at, cache read and write too, and a box left
          // empty keeps that part, the hour-long cache write with it
          await note.click();
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: NEON }).click();
          await sheet.waitFor();
          const boxes = sheet.locator(".price-ask-parts input");
          assert.deepEqual(await boxes.evaluateAll((l) => l.map((i) => i.placeholder)), ["4", "20", "0.4", "5"]);
          assert.deepEqual(await boxes.evaluateAll((l) => l.map((i) => i.value)), ["", "", "", ""]);
          await boxes.first().fill("2");
          await sheet.locator(".bar .primary").click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(asks.posts.at(-1), { model: NEON, price: { input: 2, output: 20, cache_read: 0.4, cache_write: 5, cache_write_1h: 8 } });

          // Restore default takes the link away
          await note.click();
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: NEON }).click();
          await sheet.waitFor();
          const back = sheet.locator(".bar button").first();
          if (w.back) assert.equal((await back.textContent()).trim(), w.back);
          await back.click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(asks.posts.at(-1), { model: NEON, price: null });
          if (w.list) await p.locator("#status", { hasText: w.list }).waitFor();

          // the other renamed model is offered its own, at its own price
          await note.click();
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: OPUS }).click();
          await sheet.waitFor();
          assert.equal((await sheet.locator(".price-like-use .price-like-per").textContent()).trim(), "$4 / $20");
          f = await fits(p);
          assert.deepEqual(f.out, []);
          assert.ok(f.wide && f.inside, JSON.stringify(f));
          await sheet.locator("input").first().press("Escape");
          await sheet.waitFor({ state: "detached" });

          // a model with a list price is offered none of it
          const row = p.locator('#usageModels .row.stat[data-id="relay/sol-7"]');
          await row.click({ button: "right" }); // it scrolls to the row, and finds a redrawn one again (#10646)
          await p.locator(".row-menu .rm-item").first().click();
          await sheet.waitFor();
          assert.equal(await sheet.locator(".price-like").count(), 0);
          await sheet.locator("input").first().press("Escape");

          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
