// Run with Node's test runner and Playwright on the module path; see README.md.
// How often each member's answers were corrected is said on a routed
// group's card, beside what routing saved (groupJSON.corrections): each
// member by its model's name with how many of its turns in the week the
// next message said went wrong, the most answered first; its provider in
// the hover. A group with no turns counted, or one that decides for an
// agent, has no line. Every language, Chromium and WebKit, wide and a
// phone's width. The API is faked.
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
  { id: "smart", name: "Smart", ...base, corrections: [{ member: "a/cheap", turns: 9, corrected: 3 }, { member: "b/dear", turns: 4, corrected: 0 }] },
  { id: "quiet", name: "Quiet", ...base, corrections: [] },
  { id: "deciders", name: "Deciders", ...base, decides: true, corrections: [{ member: "a/cheap", turns: 2, corrected: 1 }] },
];

const W = {
  en: { line: "Corrected: cheap 3 of 9, dear 0 of 4", tip: "A · cheap 3 of 9, B · dear 0 of 4" },
  zh: { line: "被纠正：cheap 9 轮中 3 轮、dear 4 轮中 0 轮", tip: "A · cheap 9 轮中 3 轮、B · dear 4 轮中 0 轮" },
  "zh-TW": { line: "被糾正：cheap 9 輪中 3 輪、dear 4 輪中 0 輪", tip: "A · cheap 9 輪中 3 輪、B · dear 4 輪中 0 輪" },
  ja: { line: "訂正：cheap 9 回中 3 回、dear 4 回中 0 回", tip: "A · cheap 9 回中 3 回、B · dear 4 回中 0 回" },
  de: { line: "Korrigiert: cheap 3 von 9, dear 0 von 4", tip: "A · cheap 3 von 9, B · dear 0 von 4" },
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
      test(`${engine} ${lang} ${width}px: a group's card says how often each member was corrected`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-corrections.png`) });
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
        const line = view.locator('.rt-group[data-id="smart"] .rt-gcorr');
        await line.waitFor({ timeout: boot });
        assert.equal((await line.textContent()).trim(), w.line);
        const tip = await line.getAttribute("title");
        assert(tip.endsWith(w.tip), `${w.tip} not at the end of ${tip}`);
        assert(tip.length > w.tip.length + 20, "the hover says what is counted");
        assert(!/\{[a-z]+\}/.test(tip + (await line.textContent())), "no placeholder left");
        assert.equal(await view.locator('.rt-group[data-id="quiet"] .rt-gcorr').count(), 0, "no turns, no line");
        assert.equal(await view.locator('.rt-group[data-id="deciders"] .rt-gcorr').count(), 0, "a deciders group has no line");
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
