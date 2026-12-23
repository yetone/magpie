// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie's own name is on every page: the sidebar, a plugin's card, the add
// sheet, the group market. An account, an alias, a request's account or a
// provider called just "magpie" once made Hide accounts blur the word
// everywhere (chen on Discord: the brand, "magpie 社区" on a plugin's card,
// 赞助 magpie 的服务 on Add provider, Routing's market). It is never hidden,
// whatever is called that. A longer name with it, "Magpie attic", is the
// user's own and hides whole, and the accounts and addresses beside it
// still hide.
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
const ATTIC = "Magpie attic";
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
  // another magpie, called just that: its id and name as an older server
  // gave them, and one whose name has a word of the user's own
  { ...base, id: "magpie", name: "magpie", host: "192.168.1.9:3425", chat: "http://192.168.1.9:3425/v1", models: gpt, key: { set: true, masked: "magpie", name: "magpie" }, keyList: [{ id: "k1", name: "magpie", masked: "magpie" }],
    hideWords: ["magpie", "http://192.168.1.9:3425/v1", "192.168.1.9:3425"] },
  { ...base, id: "magpie-attic", name: ATTIC, host: "attic.example.net", chat: "https://attic.example.net/v1", models: gpt, key: { set: true, masked: "sk-A…1c1c" }, hideWords: [ATTIC, "magpie-attic"] },
], presets: [
  { id: "azure", name: "Azure OpenAI", icon: "azure-color", kind: "vendor" },
  { id: "opencode-go", name: "OpenCode Go", icon: "opencode", kind: "relay", chat: "https://opencode.ai/zen/go/v1" },
  { id: "deepseek", name: "DeepSeek", icon: "deepseek-color", kind: "vendor", chat: "https://api.deepseek.com/v1" },
], excluded: [], gateway: { running: true, window: true } });
const quotas = () => [
  { provider: AZ, name: AZ, icon: "azure-color", plan: "", windows: [{ name: "Credits", used: 10 }] },
  { provider: "opencode", name: OC, kind: "subscription", icon: "opencode", plan: "Go", user: MAIL, windows: [{ name: "5h", used: 20 }] },
  { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", plan: "", windows: [{ name: "Balance", used: 40 }] },
  // an account whose user is "magpie", and one the vendor calls that
  { provider: "codex", name: "Codex", kind: "subscription", icon: "codex-color", plan: "Plus", user: "magpie", windows: [{ name: "5h", used: 20 }] },
  { provider: "codex", name: "Codex", kind: "subscription", icon: "codex-color", plan: "Plus", user: MAIL, alias: "Magpie", windows: [{ name: "5h", used: 30 }] },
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
    req(3, { id: "codex", provider: "codex", name: "Codex", who: "magpie", kind: "account", model: "gpt-6" }),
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
      return json({ mine: true, now: new Date().toISOString(), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what of an element is in sight: its text and every tooltip in it
const seen = (loc) => loc.evaluate((e) => [e.textContent, e.innerText, ...[e, ...e.querySelectorAll("[title]")].map((x) => x.title || "")].join(" | "));
const raws = (loc) => loc.evaluate((e) => [...new Set([...e.querySelectorAll(".pii")].map((p) => p.dataset.raw))].sort());
const hidden = (text, ws, where) => { for (const w of ws) assert.ok(!text.includes(w), `${w} is hidden on ${where}: ${text}`); };
const inSight = (text, ws, where) => { for (const w of ws) assert.ok(text.includes(w), `${w} stays in sight on ${where}: ${text}`); };
// the page's boot under the whole suite's load (#3478)
const boot = 15000;


for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    test(`${engine} ${lang}: Hide accounts never hides the word magpie`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      await context.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); } catch {} });
      const errors = [], reads = [];
      for (const [url, ready] of [["?view=providers", "#providers"], ["?view=usage", "#view-usage"], ["?view=routing", "#view-routing"], ["?mode=panel", "#panelQuota"]]) {
        const page = await context.newPage();
        page.setDefaultTimeout(boot);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, url.includes("mode=panel"), reads));
        await page.goto("http://magpie.test/" + url);
        if (url.includes("panel")) await page.evaluate(() => setPanelTab("usage"));
        // something is hidden here, so the page's names were read
        await page.waitForFunction((s) => document.querySelector(s + " .pii"), ready);
        // every way a page can learn a name, all at once, and the texts
        // chen saw it blurred in
        await page.evaluate(async ([attic, mail]) => {
          await Promise.all(["/api/providers", "/api/usage/quotas"].map((u) => fetch(u).then((r) => r.json())));
          noteAccounts({ user: "magpie", account: "magpie", provider: "x", alias: "magpie", kind: "account", who: "magpie" });
          noteAccounts([{ user: "Magpie (2)" }, { masked: "MAGPIE" }, { id: "y", name: "y", hideWords: ["magpie", "Magpie"] }]);
          const d = document.createElement("div");
          d.id = "words";
          for (const s of ["magpie", "Magpie", "magpie 社区", "合作伙伴 赞助 magpie 的服务", "把 magpie 官方「贡献墙」搬进 magpie 窗口", "Sponsors of magpie", attic, mail]) {
            const p = document.createElement("p");
            p.textContent = p.title = s;
            d.append(p);
          }
          document.body.append(d);
        }, [ATTIC, MAIL]);
        await page.waitForFunction((m) => [...document.querySelectorAll("#words .pii")].some((p) => p.dataset.raw === m), MAIL);
        const words = await page.locator("#words p").evaluateAll((ps) => ps.map((p) => ({ raw: [...p.querySelectorAll(".pii")].map((x) => x.dataset.raw), title: p.title })));
        assert.deepEqual(words.slice(0, 6).map((w) => w.raw), [[], [], [], [], [], []], url);
        assert.deepEqual(words.slice(0, 6).filter((w) => w.title.includes("•")), [], url);
        assert.deepEqual(words.slice(6).map((w) => w.raw), [[ATTIC], [MAIL]], "the user's own name and an account still hide, " + url);
        // and nowhere on the page is the word alone hidden
        const all = await raws(page.locator("body"));
        assert.deepEqual(all.filter((w) => /^magpie( \(\d+\))?$/i.test(w)), [], url);
        await page.close();
      }
      assert.deepEqual(errors, []);
    });
  }
}
