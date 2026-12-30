// Run with Node's test runner and Playwright on the module path; see README.md.
// Puremilk_chun on X: a Qwen (China) pay-as-you-go key, DashScope telling
// no balance to read, had no card on Usage → Overview at all, while
// DeepSeek's balance had one, and there was no switch for it. A provider
// the period's calls went to that has no card of its own now gets one in
// the cards' own look: what its calls cost, then how many and their
// tokens (usage.providers, from the summary); its count where no price is
// known. One with a balance card keeps that card alone. It hides and
// comes back as any card does, and the table has its row. Every
// language, both engines, a wide window and a narrow one; no backend,
// the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { isDeepStrictEqual } = require("node:util");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const QUOTAS = [
  { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", windows: [], balance: "¥12.00", readAt: new Date().toISOString() },
];
const tot = (calls, input, output, cost, unpriced = 0) => ({ calls, errors: 0, input, output, cache_read: 0, cache_write: 0, reasoning: 0, cost, unpriced });
const QWEN = { id: "qwen", provider: "qwen", name: "Qwen (China)", icon: "qwen-color", ...tot(3, 1200, 300, 0.0126) };
const RELAY = { id: "relay", provider: "relay", name: "My relay", icon: "generic", ...tot(1, 40, 10, 0, 1) };
const SEEK = { id: "deepseek", provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", ...tot(2, 600, 100, 0.002) };
const USAGE = {
  ...tot(6, 1840, 410, 0.0146, 1), bucket: "day", path: "~/.config/magpie/usage.jsonl",
  series: [{ label: "Mon", input: 1840, output: 410, calls: 6, cost: 0.0146 }],
  agents: [{ id: "codex", name: "Codex", icon: "generic", ...tot(6, 1840, 410, 0.0146, 1) }],
  models: [
    { id: "qwen/qwen3-max", provider: "qwen", model: "qwen3-max", name: "qwen3-max", sub: "Qwen (China)", ...tot(2, 1000, 250, 0.0101) },
    { id: "qwen/qwen-plus", provider: "qwen", model: "qwen-plus", name: "qwen-plus", sub: "Qwen (China)", ...tot(1, 200, 50, 0.0025) },
    { id: "relay/m", provider: "relay", model: "m", name: "m", sub: "My relay", ...tot(1, 40, 10, 0, 1) },
    { id: "deepseek/deepseek-chat", provider: "deepseek", model: "deepseek-chat", name: "deepseek-chat", sub: "DeepSeek", ...tot(2, 600, 100, 0.002) },
  ],
  accounts: [], callerKeys: [],
  providers: [QWEN, RELAY, SEEK],
};

function server(lang, saved, posts, data) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (body) => route.fulfill({ json: body });
    const settings = () => ({ lang, theme: "light", currency: "usd", usageCardsHidden: saved.hidden });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: [], profiles: [], settings: settings(), fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/usage/arrange") {
      const body = JSON.parse(req.postData() || "{}");
      posts.push(body);
      if (body.cardsHidden) saved.hidden = body.cardsHidden;
      return json(settings());
    }
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json(data.quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json(data.usage);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const L = {
  en: { cost: "Cost", reqs: "Requests", calls: "3 calls", tok: /tokens$/, merge: "Merge into…", hide: "Hide from Overview", n: "1 hidden", unhide: "Unhide", table: "Table" },
  zh: { cost: "费用", reqs: "请求", calls: "3 次调用", tok: /token$/, merge: "合并到…", hide: "从概览中隐藏", n: "已隐藏 1 个", unhide: "取消隐藏", table: "表格" },
  "zh-TW": { cost: "費用", reqs: "請求", calls: "3 次呼叫", tok: /token$/, merge: "合併到…", hide: "從概覽中隱藏", n: "已隱藏 1 個", unhide: "取消隱藏", table: "表格" },
  ja: { cost: "費用", reqs: "リクエスト", calls: "3 回の呼び出し", tok: /トークン$/, merge: "統合先…", hide: "概要から隠す", n: "1 件非表示", unhide: "再表示", table: "表" },
  de: { cost: "Kosten", reqs: "Anfragen", calls: "3 Aufrufe", tok: /Token$/, merge: "Zusammenführen mit…", hide: "In der Übersicht ausblenden", n: "1 ausgeblendet", unhide: "Einblenden", table: "Tabelle" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a provider with no balance to read has a card of its calls", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      for (const width of [900, 420]) {
        const w = L[lang];
        await t.test(`${lang} ${width}px`, async () => {
          const errors = [];
          const saved = { hidden: [] }, posts = [], data = { quotas: QUOTAS, usage: USAGE };
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          t.after(() => ctx.close());
          const open = async () => {
            const p = await ctx.newPage();
            p.setDefaultTimeout(5000);
            p.setDefaultNavigationTimeout(60000);
            p.on("pageerror", (e) => errors.push(e.message));
            await p.route("**/*", server(lang, saved, posts, data));
            await p.goto("http://magpie.test/?view=usage");
            // the first load of the whole app, on a busy machine
            await p.locator('#subscriptionUsage .subscription-card[data-provider="qwen"]').waitFor({ timeout: 20000 });
            return p;
          };
          const cards = (p) => p.locator("#subscriptionUsage > .subscription-card").evaluateAll((cs) => cs.map((c) => c.dataset.provider));
          const card = (p, id) => p.locator(`#subscriptionUsage > .subscription-card[data-provider="${id}"]`);
          const savedAs = async (want) => {
            for (const end = Date.now() + 5000; !isDeepStrictEqual(saved.hidden, want) && Date.now() < end;) await new Promise((ok) => setTimeout(ok, 20));
            assert.deepEqual(saved.hidden, want);
          };

          let p = await open();
          // DeepSeek keeps its balance card alone; the two keys with none
          // have one each
          assert.deepEqual(await cards(p), ["deepseek", "qwen", "relay"]);
          assert.equal(await card(p, "deepseek").locator(".quota-spend").count(), 0, "a balance card is not doubled by a spend card");
          assert.equal(await p.locator("#quotaHead").isHidden(), false);

          // Qwen's: named as set up, its cost as the lead figure, then its
          // calls and tokens, laid out as a balance is
          const q = card(p, "qwen");
          assert.equal((await q.locator(".subscription-head b").textContent()).trim(), "Qwen (China)");
          const spend = q.locator(".quota-balance.quota-spend");
          assert.equal((await spend.locator(":scope > span").textContent()).trim(), w.cost);
          assert.equal((await spend.locator(":scope > b").textContent()).trim(), "$0.013");
          const read = (await spend.locator(".quota-read").textContent()).trim();
          assert.ok(read.startsWith(w.calls + " · "), read);
          assert.match(read, w.tok);
          assert.ok(await spend.getAttribute("title"), "what it counts, in its tooltip");
          assert.equal(await q.locator(".quota-windows, .quota-track, .subscription-error").count(), 0, "no invented allowance");

          // no price known: its count leads, and its calls aren't said twice
          const r = card(p, "relay").locator(".quota-spend");
          assert.equal((await r.locator(":scope > span").textContent()).trim(), w.reqs);
          assert.equal((await r.locator(":scope > b").textContent()).trim(), "1");
          assert.match((await r.locator(".quota-read").textContent()).trim(), w.tok);

          // every figure inside its card, nothing wider than the page
          const out = await p.evaluate(() => [...document.querySelectorAll("#subscriptionUsage .quota-spend")].filter((s) => {
            const c = s.closest(".subscription-card").getBoundingClientRect();
            return [...s.querySelectorAll("b, .quota-read")].some((x) => { const b = x.getBoundingClientRect(); return b.right > c.right + 0.5 || b.left < c.left - 0.5; });
          }).length);
          assert.equal(out, 0, "the figures stay inside their cards");
          // the cards' section, with a balance card too; the head above it
          // fits the window in usage-quota-head-fit (#8175)
          const wide = await p.evaluate(() => { const s = document.querySelector("#subscriptionUsage"); return [s.scrollWidth, s.clientWidth]; });
          assert(wide[0] <= wide[1] + 1, "no sideways scroll in the cards: " + wide);

          // hidden from its menu, kept by its kind, and back from the line
          await reader.inView(p, q);
          await q.locator(".subscription-head").click({ button: "right" });
          await p.locator(".row-menu").waitFor();
          assert.deepEqual(await p.locator(".row-menu .rm-item").allTextContents(), [w.hide, w.merge]);
          await p.locator(".row-menu .rm-item").filter({ hasText: w.hide }).click();
          await p.waitForFunction(() => !document.querySelector('#subscriptionUsage > [data-provider="qwen"]'));
          await savedAs(["qwen|spend"]);
          const line = p.locator("#quotaHid .us-hidline");
          assert.equal((await line.textContent()).trim(), w.n);
          await reader.click(p, line);
          const row = p.locator('#quotaHid .row.stat[data-id="qwen|spend"]');
          assert.match(await row.textContent(), new RegExp("Qwen \\(China\\).*" + w.cost));
          await reader.click(p, row.locator(".us-unhide"));
          await p.waitForFunction(() => !!document.querySelector('#subscriptionUsage > [data-provider="qwen"]'));
          await savedAs([]);

          // the table: its row says the same in one line
          await reader.click(p, p.locator("#quotaView .opt", { hasText: w.table }));
          const msg = p.locator('#subscriptionUsage tr[data-provider="qwen"] .qt-msg');
          await msg.waitFor();
          assert.equal((await msg.textContent()).trim(), "$0.013 · " + w.calls);
          await reader.click(p, p.locator("#quotaView .opt").first());
          await p.close();

          // no other card at all: the section and its head still show
          data.quotas = [];
          p = await open();
          assert.deepEqual(await cards(p), ["qwen", "relay", "deepseek"]);
          assert.equal(await p.locator("#quotaHead").isHidden(), false);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
