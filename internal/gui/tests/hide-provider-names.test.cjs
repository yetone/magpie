// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide provider names too (Settings › Privacy & Security, under Hide
// accounts): off, the names the user gave providers stay in sight, and only
// their addresses and accounts hide (Jiabubu on Discord tells providers
// apart by the names on a shared screen; canlee886 on X names them by Azure
// resources and needs them hidden, so it is on until turned off). The row
// shows only while accounts are hidden, the choice is kept, and the tray
// panel, a page of its own, follows it. Every language, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
// canlee886's: two Azure resources named by the user, one turned off
const AZ = "azure-contoso-eus2", AZ_URL = "https://contoso-eus2.openai.azure.com/openai/v1", AZ_HOST = "contoso-eus2.openai.azure.com";
const OFF = "Az-FT lab", OFF_ID = "az-ft-lab", OFF_URL = "https://ftlab.cognitiveservices.azure.com/openai/v1", OFF_HOST = "ftlab.cognitiveservices.azure.com";
// chen's: an OpenCode Go key named "Opencode", vendors' words alone
const OC = "Opencode", MAIL = "dev.one@example.com";
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const gpt = [{ id: "gpt-4o", name: "GPT-4o", on: true }];
// hideWords as provider_hide.go gives them (TestHideWordsAreTheUsersOwn)
const providers = () => ({ providers: [
  { ...base, id: AZ, name: AZ, preset: "azure", icon: "azure-color", host: AZ_HOST, chat: AZ_URL, models: gpt, key: { set: true, masked: "sk-T…7a2f" },
    hideWords: [AZ, AZ_URL, AZ_HOST] },
  { ...base, id: "opencode", name: OC, preset: "opencode-go", icon: "opencode", host: "opencode.ai", chat: "https://opencode.ai/zen/go/v1",
    models: [{ id: "minimax-m4", name: "MiniMax M4", on: true }], key: { set: true, masked: "sk-o…9f3e" } },
  { ...base, id: "deepseek", name: "DeepSeek", preset: "deepseek", icon: "deepseek-color", host: "api.deepseek.com", chat: "https://api.deepseek.com/v1", models: [{ id: "deepseek-chat", name: "DeepSeek Chat", on: true }], key: { set: true, masked: "sk-u…91c0" } },
  { ...base, id: "codex", name: "Codex", icon: "codex-color", models: [{ id: "gpt-6", name: "GPT-6", on: true }], account: { agent: "codex", agentName: "Codex", user: MAIL, plan: "PLUS", logins: [{ agent: "codex", user: MAIL, plan: "PLUS", active: true, on: true }] } },
  { ...base, id: OFF_ID, name: OFF, preset: "azure", icon: "azure-color", host: OFF_HOST, chat: OFF_URL, models: gpt, key: { set: true, masked: "sk-F…0b1d" }, off: true,
    hideWords: [OFF, OFF_ID, OFF_URL, OFF_HOST] },
], presets: [
  { id: "azure", name: "Azure OpenAI", icon: "azure-color", kind: "vendor" },
  { id: "opencode-go", name: "OpenCode Go", icon: "opencode", kind: "relay", chat: "https://opencode.ai/zen/go/v1" },
  { id: "deepseek", name: "DeepSeek", icon: "deepseek-color", kind: "vendor", chat: "https://api.deepseek.com/v1" },
], excluded: [], gateway: { running: true, window: true } });
const quotas = () => [
  { provider: AZ, name: AZ, icon: "azure-color", plan: "", windows: [{ name: "Credits", used: 10 }] },
  { provider: "opencode", name: OC, kind: "subscription", icon: "opencode", plan: "Go", user: MAIL, windows: [{ name: "5h", used: 20 }] },
  { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", plan: "", windows: [{ name: "Balance", used: 40 }] },
];
// two requests under way: one to the Azure resource's key, one to
// Opencode's key minimax-m4
const routes = () => {
  const now = Date.now(), at = (sec) => new Date(now - sec * 1000).toISOString();
  const req = (id, w) => ({ id, seq: id, time: at(5 - id), agent: "claude", model: w.provider + "/" + w.model, provider: w.provider, order: [w],
    tries: [{ id: w.id, model: w.model, start: at(4), done: false }], done: false, status: 0 });
  return [
    req(1, { id: AZ, provider: AZ, name: AZ, who: "prod-key", kind: "key", model: "gpt-4o" }),
    req(2, { id: "opencode", provider: "opencode", name: OC, who: "minimax-m4", kind: "key", model: "minimax-m4" }),
  ];
};

function serve(lang, panel, reads) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${!panel}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") { reads.push(url.search); return json(providers()); }
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 2, totals: { requests: 2, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what of an element is in sight: its text and every tooltip in it
// (read in front: a page behind another answers too seldom in Chromium)
const seen = async (loc) => (await loc.page().bringToFront(), loc.evaluate((e) => [e.textContent, e.innerText, ...[e, ...e.querySelectorAll("[title]")].map((x) => x.title || "")].join(" | ")));
const hidden = (text, ws, where) => { for (const w of ws) assert.ok(!text.includes(w), `${w} is hidden on ${where}: ${text}`); };
const inSight = (text, ws, where) => { for (const w of ws) assert.ok(text.includes(w), `${w} stays in sight on ${where}: ${text}`); };
// the page's boot under the whole suite's load (#3478)
const boot = 15000;


const offs = { en: "Off", zh: "关闭", "zh-TW": "關閉", ja: "オフ", de: "Aus", ko: "끔" };
const labels = { en: "Hide provider names too", zh: "供应商名称也打码", "zh-TW": "供應商名稱也打碼", ja: "プロバイダ名も隠す", de: "Auch Anbieternamen verbergen", ko: "provider 이름도 숨기기" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
    test(`${engine} ${lang}: Hide provider names too, off, leaves the names and hides the addresses`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      const errors = [], reads = [];
      const open = async (url) => {
        const page = await context.newPage();
        page.setDefaultTimeout(boot);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, url.includes("mode=panel"), reads));
        await page.goto(url);
        return page;
      };
      const rows = "#setPage-privacy #hideProviderNamesRow";
      // each page is read in front: Chromium draws one behind another too
      // seldom for a redraw to be seen in time on a slow machine
      const pii = async (page, sel, w) => (await page.bringToFront(), page.waitForFunction(([s, w]) => [...document.querySelectorAll(s + " .pii")].some((p) => p.dataset.raw === w), [sel, w]));
      const plain = async (page, sel, w) => (await page.bringToFront(), page.waitForFunction(([s, w]) => document.querySelector(s)?.innerText.includes(w) && ![...document.querySelectorAll(s + " .pii")].some((p) => p.dataset.raw === w), [sel, w]));

      // accounts shown: no row
      const page = await open("http://magpie.test/?view=settings&tab=privacy");
      await page.waitForFunction(() => document.querySelector("#setPage-privacy .list .row"));
      assert.equal(await page.locator(rows).count(), 0, "no row while accounts show");
      // hidden: the row under Hide accounts, on
      await page.evaluate(() => { hideAccounts.set(true); renderSettings(); });
      const row = page.locator(rows);
      await row.waitFor();
      assert.equal((await row.locator(".name").textContent()).trim(), labels[lang]);
      assert.equal(await page.evaluate(() => hideAccounts.names()), true, "on until turned off");

      // the panel, open beside it, hides the name
      const panel = await open("http://magpie.test/?mode=panel");
      await panel.evaluate(() => setPanelTab("usage"));
      await pii(panel, "#panelQuota", AZ);
      const list = await open("http://magpie.test/?view=providers");
      await pii(list, "#providers", AZ);

      // turned off in Settings: the names show in every page, the panel
      // too, while the address and the account stay hidden
      // in front, as a user's own click is: Chromium draws a tab behind
      // too seldom for a click there on a slow machine
      await page.bringToFront();
      await row.getByRole("button", { name: offs[lang], exact: true }).click();
      await page.waitForFunction(() => hideAccounts.names() === false && localStorage.getItem("magpie.maskNames") === "0");
      await plain(panel, "#panelQuota", AZ);
      await plain(list, "#providers", AZ);
      const text = await seen(list.locator("#providers"));
      inSight(text, [AZ, OC, "DeepSeek"], "Providers");
      hidden(text, [AZ_HOST, MAIL], "Providers");
      hidden(await seen(panel.locator("#panelQuota")), [MAIL], "the panel");

      // kept: a page opened again starts that way
      await list.reload();
      await plain(list, "#providers", AZ);
      hidden(await seen(list.locator("#providers")), [AZ_HOST, MAIL], "Providers, opened again");
      // and on again hides them
      await page.evaluate(() => hideAccounts.names(true));
      await pii(list, "#providers", AZ);
      await pii(panel, "#panelQuota", AZ);
      assert.deepEqual(errors, []);
    });
  }
}
