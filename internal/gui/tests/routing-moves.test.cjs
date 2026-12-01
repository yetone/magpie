// Run with Node's test runner and Playwright on the module path; see README.md.
// How a routed group's turns moved between its members within them is
// said on its card, beside what routing saved (groupJSON.moves): how many
// of the week's turns moved up and for how many requests (the median),
// and how many down; the hover says the 95th percentile and how many came
// back down. A group whose turns only moved down says that alone; one
// with no moves, or one that decides for an agent, has no line. Every
// language, Chromium and WebKit, wide and a phone's width. The API is
// faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const rules = [{ when: [{ intent: "hard" }], use: "b/dear" }, { when: [{ intent: "easy" }], use: "a/cheap" }];
const base = { members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]), rules };
const groups = [
  { id: "smart", name: "Smart", ...base, moves: { turns: 80, up: 12, down: 9, upFor: 6, upP95: 31, back: 7 } },
  { id: "once", name: "Once", ...base, moves: { turns: 5, up: 1, down: 0, upFor: 1, upP95: 1 } },
  { id: "downs", name: "Downs", ...base, moves: { turns: 40, up: 0, down: 3 } },
  { id: "quiet", name: "Quiet", ...base },
  { id: "deciders", name: "Deciders", ...base, decides: true, moves: { turns: 2, up: 1, down: 0, upFor: 2, upP95: 2 } },
];

const W = {
  en: { smart: "Moved up in 12 of 80 turns, for 6 requests, down in 9", once: "Moved up in 1 of 5 turns, for 1 request", downs: "Moved down in 3 of 40 turns", tip: ["31", "7 of them"] },
  zh: { smart: "80 轮中 12 轮中途升档，停留 6 个请求；9 轮降档", once: "5 轮中 1 轮中途升档，停留 1 个请求", downs: "40 轮中 3 轮中途降档", tip: ["31", "7 轮"] },
  "zh-TW": { smart: "80 輪中 12 輪中途升檔，停留 6 個請求；9 輪降檔", once: "5 輪中 1 輪中途升檔，停留 1 個請求", downs: "40 輪中 3 輪中途降檔", tip: ["31", "7 輪"] },
  ja: { smart: "80 回中 12 回で途中から上位へ、6 リクエスト滞在、9 回で下位へ", once: "5 回中 1 回で途中から上位へ、1 リクエスト滞在", downs: "40 回中 3 回で途中から下位へ", tip: ["31", "7 回"] },
  de: { smart: "In 12 von 80 Runden hochgestuft, für 6 Anfragen, heruntergestuft in 9", once: "In 1 von 5 Runden hochgestuft, für 1 Anfrage", downs: "In 3 von 40 Runden heruntergestuft", tip: ["31", "7 davon"] },
};

function serve(lang, web) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    const w = W[lang];
    for (const { width, web } of [{ width: 1280, web: false }, { width: 390, web: true }]) {
      test(`${engine} ${lang} ${width}px: a group's card says how its turns moved`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-moves.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=groups");
        const view = page.locator("#view-groups");
        await view.locator('.rt-group[data-id="quiet"]').waitFor({ timeout: boot });
        const line = view.locator('.rt-group[data-id="smart"] .rt-gmove');
        await line.waitFor({ timeout: boot });
        assert.equal((await line.textContent()).trim(), w.smart);
        assert.equal((await view.locator('.rt-group[data-id="once"] .rt-gmove').textContent()).trim(), w.once);
        assert.equal((await view.locator('.rt-group[data-id="downs"] .rt-gmove').textContent()).trim(), w.downs);
        const tip = await line.getAttribute("title");
        for (const part of w.tip) assert(tip.includes(part), `${part} not in ${tip}`);
        const downTip = await view.locator('.rt-group[data-id="downs"] .rt-gmove').getAttribute("title");
        assert(downTip.includes("40") && downTip.includes("3"), downTip);
        for (const x of [tip, downTip]) assert(!/\{[a-z0-9]+\}/i.test(x), `no placeholder left: ${x}`);
        assert.equal(await view.locator('.rt-group[data-id="quiet"] .rt-gmove').count(), 0, "no moves, no line");
        assert.equal(await view.locator('.rt-group[data-id="deciders"] .rt-gmove').count(), 0, "a deciders group has no line");
        assert.equal(await line.evaluate((e) => e.parentElement.classList.contains("main") && !!e.previousElementSibling), true, "under the card's lines");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        const box = await line.boundingBox(), card = await view.locator('.rt-group[data-id="smart"]').boundingBox();
        assert(box.x >= card.x - 0.5 && box.x + box.width <= card.x + card.width + 0.5, "inside its card");
        assert.deepEqual(errors, []);
      });
    }
  }
}
