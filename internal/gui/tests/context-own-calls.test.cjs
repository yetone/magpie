// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie's own requests (a routing group's classifier, System One's
// decision, a web search, an image description: usage.Record.ByMagpie)
// are held as the agent "magpie", and the Context tab gave them a card
// named "magpie" beside the user's agents (eiyuuzaki2333 on X: 你也变成
// agent了吗). The card, and the Sessions filter, name them as magpie's
// own requests, as Usage › Accounts by agent does (app.js's ownAgentName),
// and the card's tooltip says what they were, as Usage's own badge does.
// In every language, in both engines, at a phone's width and a desk's,
// nothing wider than the page.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const ago = (m) => new Date(now - m * 60000).toISOString();
const card = (agent, requests, sessions, more = {}) => ({
  agent, requests, sessions, errors: 0, calls: requests, median: 3000, p90: 6000, baseline: 1200, window: 200000, cache: 0, growth: 0, peakFill: 0, compacts: 0,
  shares: { system: 0.4, chat: 0.6 }, mcp: 0, score: 65,
  scores: [{ key: "cache", points: 0, most: 35 }, { key: "lean", points: 25, most: 25 }, { key: "pace", points: 20, most: 20 }, { key: "reliable", points: 20, most: 20 }],
  tags: [], models: ["deepseek-v4"], latestId: 9, latestTime: ago(3), ...more,
});
const point = (id, m) => ({ id, time: ago(m), tokens: 3000 });
const context = {
  days: 7,
  agents: [
    card("magpie", 20, 20, { models: ["deepseek-v4.1-flash"] }),
    card("codex", 5, 1),
  ],
  sessions: [
    { agent: "magpie", key: "s-own", model: "deepseek-v4", first: ago(9), last: ago(3), requests: 2, peak: 3000, window: 200000, latestId: 9, points: [point(8, 9), point(9, 3)] },
    { agent: "codex", key: "s-codex", title: "Port the parser", model: "gpt-5.6", first: ago(20), last: ago(5), requests: 2, peak: 3000, window: 200000, latestId: 7, points: [point(6, 20), point(7, 5)] },
  ],
};

function serve(lang) {
  // the gateway's clients name magpie "magpie" (agent.others)
  const state = {
    agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }],
    clients: [{ id: "codex", name: "Codex", icon: "codex-color" }, { id: "magpie", name: "magpie", icon: "magpie" }],
    profiles: [], settings: { lang, theme: "light" },
  };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/tune") return json({ days: 7, agents: [] });
    if (url.pathname === "/api/context") return json(context);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType, status: 200 });
  };
}

const name = { en: "Magpie's own requests", zh: "magpie 自身的请求", "zh-TW": "magpie 自身的請求", ja: "magpie 自身のリクエスト", de: "Magpies eigene Anfragen" };
const why = {
  en: /^Requests magpie made by itself, not an agent: a routing group's classifier, a web search, an image description, or the Plugins page's and the Library's listings translated\./,
  zh: /^magpie 自身发出的请求，而非 Agent 发出的：路由组的分类器、网页搜索、图片描述，或翻译插件页和资源库里的列表介绍。/,
  "zh-TW": /^magpie 自身發出的請求，而非 Agent 發出的：路由群組的分類器、網頁搜尋、圖片描述，或翻譯外掛頁和資源庫裡的列表介紹。/,
  ja: /^エージェントではなく magpie 自身が送ったリクエストです：ルーティンググループの分類器、Web 検索、画像の説明、プラグインページとライブラリの一覧の翻訳。/,
  de: /^Anfragen, die magpie selbst gestellt hat, nicht ein Agent: der Klassifikator einer Routing-Gruppe, eine Websuche, eine Bildbeschreibung oder die übersetzten Einträge der Erweiterungsseite und der Bibliothek\./,
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: magpie's own requests are named so, not as an agent called magpie`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(name)) for (const [width, height] of [[360, 760], [1100, 760]]) {
      await t.test(`${lang}, ${width}x${height}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.usageTab", "context"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=usage");
        const cards = page.locator(".ctx-agents:not(.ctx-tunes) .ctx-agent");
        await cards.nth(1).waitFor();
        assert.equal(await cards.count(), 2);
        const s = cards.nth(0);
        // the state can answer after the history, naming magpie "magpie"
        await s.locator(".ctx-who b", { hasText: name[lang] }).waitFor();
        await cards.nth(1).locator(".ctx-who b", { hasText: /^Codex$/ }).waitFor();
        assert.equal(await s.locator(".ctx-who b").textContent(), name[lang]);
        assert.match(await s.locator(".ctx-who").getAttribute("title"), why[lang]);
        assert.equal(await cards.nth(1).locator(".ctx-who").getAttribute("title"), null);
        // the Sessions filter names them as the card does, and nothing is
        // named "magpie" alone
        assert.equal(await page.locator(".ctx-sess-head button.opt").filter({ hasText: name[lang] }).count(), 1);
        assert.equal(await page.locator(".ctx-who b, .ctx-sess-head button.opt").filter({ hasText: /^magpie$/i }).count(), 0);

        const over = await page.evaluate(() => {
          const out = [];
          const view = document.querySelector("#view-usage");
          if (view.scrollWidth > view.clientWidth + 1) out.push("page " + view.scrollWidth + ">" + view.clientWidth);
          const c = document.querySelector(".ctx-agent");
          const b = c.getBoundingClientRect();
          for (const e of c.querySelectorAll(".ctx-agent-head *")) {
            const r = e.getBoundingClientRect();
            if (r.width && (r.right > b.right + 1 || r.left < b.left - 1)) out.push((e.className.baseVal ?? e.className) + " " + Math.round(r.left) + "–" + Math.round(r.right) + " of " + Math.round(b.left) + "–" + Math.round(b.right));
          }
          return out;
        });
        assert.deepEqual(over, []);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
