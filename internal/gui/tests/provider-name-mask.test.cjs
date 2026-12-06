// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts hides a provider's own address too (canlee886 on X): the
// address the user gave it. /api/providers names it (hideWords). A
// provider's name stays in sight, the one the user wrote too (chen in
// #help: without it no one can tell whose plan a row is), even from a
// server that still sends it among hideWords. The address is hidden on
// Providers, in a tooltip and in the tray panel, which reads the list
// for it; a list read after the switch was on hides what is drawn
// already. The editor's fields keep what the user types: masking changes
// what is shown, never a field's value. Every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const NAME = "bob 的中转 Plus", ID = "bob-relay", URL_ = "https://relay.example.com/v1", HOST = "relay.example.com", MAIL = "dev.one@example.com";
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const providers = () => ({ providers: [
  { ...base, id: ID, name: NAME, host: HOST, chat: URL_, models: [{ id: "gpt-5", name: "GPT-5", on: true }], key: { set: true, masked: "sk-T…7a2f" },
    hideWords: [NAME, ID, URL_, HOST] },
  { ...base, id: "deepseek", name: "DeepSeek", preset: "deepseek", host: "api.deepseek.com", chat: "https://api.deepseek.com/v1", models: [{ id: "deepseek-chat", name: "DeepSeek Chat", on: true }], key: { set: true, masked: "sk-u…91c0" } },
  { ...base, id: "codex", name: "Codex", icon: "codex-color", models: [{ id: "gpt-6", name: "GPT-6", on: true }], account: { agent: "codex", agentName: "Codex", user: MAIL, plan: "PLUS", logins: [{ agent: "codex", user: MAIL, plan: "PLUS", active: true, on: true }] } },
], presets: [{ id: "deepseek", name: "DeepSeek", icon: "deepseek-color", kind: "vendor", chat: "https://api.deepseek.com/v1" }], excluded: [], gateway: { running: true, window: true } });
const quotas = () => [
  { provider: ID, name: NAME, icon: "generic", plan: "", user: MAIL, windows: [{ name: "Credits", used: 10 }] },
  { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", plan: "", windows: [{ name: "Balance", used: 40 }] },
];

function serve(lang, panel, reads) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${!panel}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") { reads.push(url.search); return json(providers()); }
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what of an element is in sight: its text and every tooltip in it
const seen = (loc) => loc.evaluate((e) => [e.innerText, ...[e, ...e.querySelectorAll("[title]")].map((x) => x.title || "")].join(" | "));
const raws = (loc) => loc.evaluate((e) => [...new Set([...e.querySelectorAll(".pii")].map((p) => p.dataset.raw))].sort());

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: Hide accounts hides a provider's own address, never its name`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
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

        // Providers: the user's address hidden, every name in sight (the
        // user's own too), the account hidden as before
        const page = await open("http://magpie.test/?view=providers");
        await page.waitForFunction((n) => document.querySelector("#providers")?.innerText.includes(n), NAME);
        await page.evaluate((u) => {
          const d = document.createElement("div");
          d.id = "sample";
          d.textContent = "bob-relay/gpt-5 at " + u + "/chat/completions";
          d.title = "Base URL " + u;
          document.querySelector("#view-providers").append(d);
        }, URL_);
        await page.evaluate(() => hideAccounts.set(true));
        await page.waitForFunction(() => document.querySelector("#providers .pii"));
        const list = await seen(page.locator("#providers"));
        for (const w of [HOST, MAIL]) assert.ok(!list.includes(w), `${w} is hidden on Providers: ${list}`);
        for (const w of [NAME, "DeepSeek", "api.deepseek.com", "Codex"]) assert.ok(list.includes(w), `${w} stays in sight: ${list}`);
        assert.deepEqual(await raws(page.locator("#sample")), [URL_]);
        assert.match(await page.locator("#sample").textContent(), /^bob-relay\/gpt-5 at \S+\/chat\/completions$/);
        assert.equal(await page.locator("#sample").getAttribute("title"), "Base URL " + "•".repeat(URL_.length));

        // the editor: its fields hold what the user wrote
        await page.locator("#providers .row .who", { hasText: NAME }).first().click();
        await page.waitForFunction((u) => [...document.querySelectorAll("input")].some((i) => i.value === u), URL_);
        const values = await page.evaluate(() => [...document.querySelectorAll("input")].map((i) => i.value));
        assert.ok(values.includes(NAME), "the name field keeps the name: " + values);
        await page.keyboard.press("Escape");

        // off: every word back as it was
        await page.evaluate(() => hideAccounts.set(false));
        await page.waitForFunction(() => !document.querySelector(".pii"));
        assert.ok((await page.locator("#providers").innerText()).includes(NAME));
        assert.equal(await page.locator("#sample").getAttribute("title"), "Base URL " + URL_);

        // Usage, the switch on from the start: the card's title, the
        // user's name, in sight, its account hidden
        const usage = await open("http://magpie.test/?view=usage", true);
        await usage.waitForFunction(() => document.querySelector("#view-usage .pii"));
        await usage.waitForFunction(() => document.querySelector("#view-usage").innerText.includes("DeepSeek"));
        const u = await usage.locator("#view-usage").innerText();
        assert.ok(u.includes(NAME) && !u.includes(MAIL), u);

        // the tray panel reads the list for its words: the name stays
        const panel = await open("http://magpie.test/?mode=panel", true);
        await panel.evaluate(() => setPanelTab("usage"));
        await panel.waitForFunction(() => document.querySelector("#panelQuota")?.innerText.includes("DeepSeek"));
        await panel.waitForFunction(() => document.querySelector("#panelQuota .pii"));
        // its group's head is set in capitals by CSS: the text, not innerText
        assert.ok((await panel.locator("#panelQuota").textContent()).includes(NAME));
        assert.equal(await panel.locator("#panelQuota .pii").evaluateAll((ps, n) => ps.some((p) => p.dataset.raw === n), NAME), false);
        assert.ok(reads.length > 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
