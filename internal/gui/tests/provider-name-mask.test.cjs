// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts hides a provider's own name and address (canlee886 on X):
// the name the user wrote for it, which many fill with an account, a team
// or an Azure resource, and the address they gave it. /api/providers names
// them (hideWords). v0.1.5686 hid both; from v0.1.5703 the name showed
// again (canlee886 again: "azure-…" and "Az-FT…" in clear on Providers,
// on and under the providers turned off). A name of vendors' words alone
// ("Opencode" for an OpenCode Go key) says whose plan a row is and stays
// in sight (chen in #help), as do a preset's ("DeepSeek") and a sign-in's
// ("Codex"). They are hidden on every page the switch reaches: Providers'
// rows on and off, a tooltip, Usage's card titles (a label), Sessions (only
// addresses and these words hide there), Routing's provider headings, and
// the tray panel's Usage and Routing tabs, which read the list for them.
// The editor's fields keep what the user wrote: masking changes what is
// shown, never a field's value. Every language, both engines, wide and
// narrow.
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
const seen = (loc) => loc.evaluate((e) => [e.textContent, e.innerText, ...[e, ...e.querySelectorAll("[title]")].map((x) => x.title || "")].join(" | "));
const raws = (loc) => loc.evaluate((e) => [...new Set([...e.querySelectorAll(".pii")].map((p) => p.dataset.raw))].sort());
const hidden = (text, ws, where) => { for (const w of ws) assert.ok(!text.includes(w), `${w} is hidden on ${where}: ${text}`); };
const inSight = (text, ws, where) => { for (const w of ws) assert.ok(text.includes(w), `${w} stays in sight on ${where}: ${text}`); };
// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"])) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: Hide accounts hides a provider's own name and address on every page`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        // the providers turned off are unfolded, as in canlee886's list
        await context.addInitScript(() => { try { localStorage.setItem("magpie.offProvidersOpen", "1"); } catch {} });
        const errors = [], reads = [];
        const open = async (url, on) => {
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          if (on) await page.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); } catch {} });
          await page.route("**/*", serve(lang, url.includes("mode=panel"), reads));
          await page.goto(url);
          return page;
        };

        // Providers: the switch turned on there. The user's names and
        // addresses are hidden on the rows on and off; Opencode, DeepSeek
        // and Codex stay in sight, Codex's account hidden as before
        const page = await open("http://magpie.test/?view=providers");
        await page.waitForFunction(([a, o]) => document.querySelector("#providers")?.innerText.includes(a) && !document.querySelector("#offProviders").hidden && document.querySelector("#offProviders").innerText.includes(o), [AZ, OFF], { timeout: boot });
        await page.evaluate((u) => {
          const d = document.createElement("div");
          d.id = "sample";
          d.textContent = "azure-contoso-eus2/gpt-4o at " + u + "/chat/completions";
          d.title = "Base URL " + u;
          document.querySelector("#view-providers").append(d);
        }, AZ_URL);
        await page.evaluate(() => hideAccounts.set(true));
        await page.waitForFunction(() => document.querySelector("#offProviders .pii"));
        const on = await seen(page.locator("#providers")), off = await seen(page.locator("#offProviders"));
        hidden(on, [AZ, AZ_HOST, MAIL], "Providers");
        hidden(off, [OFF, OFF_HOST], "the providers turned off");
        inSight(on, [OC, "DeepSeek", "api.deepseek.com", "Codex"], "Providers");
        assert.ok((await raws(page.locator("#providers"))).includes(AZ));
        assert.ok((await raws(page.locator("#offProviders"))).includes(OFF));
        assert.equal(await page.locator("#providers .pii").evaluateAll((ps, n) => ps.filter((p) => p.dataset.raw.includes(n)).length, OC), 0, "Opencode is never hidden");
        // a tooltip can't blur: its words are dots
        assert.deepEqual(await raws(page.locator("#sample")), [AZ, AZ_URL].sort());
        assert.match(await page.locator("#sample").textContent(), /^\S+\/gpt-4o at \S+\/chat\/completions$/);
        assert.equal(await page.locator("#sample").getAttribute("title"), "Base URL " + "•".repeat(AZ_URL.length));

        // the editor: its fields hold what the user wrote
        await page.locator(`#providers .row:has(.pii[data-raw="${AZ}"]) .who`).first().click();
        // (an Azure provider's editor asks for its resource, not a Base URL)
        await page.waitForFunction((n) => [...document.querySelectorAll("input")].some((i) => i.value === n), AZ);
        await page.keyboard.press("Escape");

        // off: every word back as it was
        await page.evaluate(() => hideAccounts.set(false));
        await page.waitForFunction(() => !document.querySelector(".pii"));
        inSight(await page.locator("#providers").innerText(), [AZ], "Providers, the switch off");
        inSight(await page.locator("#offProviders").innerText(), [OFF], "the providers turned off, the switch off");
        assert.equal(await page.locator("#sample").getAttribute("title"), "Base URL " + AZ_URL);

        // Usage, the switch on from the start: a card's title is a label,
        // and the user's name is hidden there too; Sessions hides only
        // addresses and these words
        const usage = await open("http://magpie.test/?view=usage", true);
        await usage.waitForFunction((n) => document.querySelector("#view-usage .pii") && document.querySelector("#view-usage").innerText.includes(n), OC, { timeout: boot });
        await usage.waitForFunction((n) => [...document.querySelectorAll("#view-usage .pii")].some((p) => p.dataset.raw === n), AZ);
        const u = await seen(usage.locator("#view-usage"));
        hidden(u, [AZ, MAIL], "Usage");
        inSight(u, [OC, "DeepSeek"], "Usage");
        await usage.evaluate(([a, o]) => {
          const d = document.createElement("div");
          d.id = "sessSample";
          d.textContent = `${a}/gpt-4o and ${o}/minimax-m4`;
          document.querySelector("#sessionsPane").append(d);
        }, [AZ, OC]);
        await usage.waitForFunction(() => document.querySelector("#sessSample .pii"));
        assert.deepEqual(await raws(usage.locator("#sessSample")), [AZ]);
        assert.match(await usage.locator("#sessSample").textContent(), new RegExp(`^\\S+/gpt-4o and ${OC}/minimax-m4$`));

        // Routing: each provider's heading in the right column; the user's
        // name hidden, Opencode's in sight
        const flow = await open("http://magpie.test/?view=routing", true);
        const heads = flow.locator(".rt-acts .rt-prov");
        await flow.waitForFunction(() => document.querySelector(".rt-acts .rt-prov .pii"), null, { timeout: boot });
        assert.deepEqual(await heads.locator(".pii").evaluateAll((ps) => [...new Set(ps.map((p) => p.dataset.raw))]), [AZ]);
        assert.equal(await heads.filter({ has: flow.locator("b", { hasText: OC }) }).count(), 1, "Opencode's heading says its name");
        hidden(await seen(flow.locator("#view-routing")), [AZ], "Routing");

        // the tray panel reads the list for its words: its Usage tab's
        // group heads and its Routing tab's stage
        const panel = await open("http://magpie.test/?mode=panel", true);
        await panel.evaluate(() => setPanelTab("usage"));
        await panel.waitForFunction(() => document.querySelector("#panelQuota")?.innerText.includes("DeepSeek"), null, { timeout: boot });
        await panel.waitForFunction((n) => [...document.querySelectorAll("#panelQuota .pii")].some((p) => p.dataset.raw === n), AZ);
        const pq = await seen(panel.locator("#panelQuota"));
        hidden(pq, [AZ, MAIL], "the panel's Usage");
        inSight(pq, [OC], "the panel's Usage");
        await panel.evaluate(() => setPanelTab("routing"));
        await panel.waitForFunction((n) => [...document.querySelectorAll("#panelRouting .ps-dst .pii")].some((p) => p.dataset.raw === n), AZ, { timeout: boot });
        const pr = await seen(panel.locator("#panelRouting"));
        hidden(pr, [AZ], "the panel's Routing");
        inSight(pr, [OC], "the panel's Routing");
        assert.ok(reads.length > 0);
        // no page hid a word of Opencode's
        for (const p of [page, usage, flow, panel]) assert.equal(await p.locator(".pii").evaluateAll((ps, n) => ps.filter((x) => x.dataset.raw.includes(n)).length, OC), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
