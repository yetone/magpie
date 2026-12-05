// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts masks a tooltip the page writes again after it was masked.
// The tray panel's Routing stage keeps its nodes and sets each one's title
// on every draw ("bob relay · <the account>"); the masker skipped any
// element it had masked once, so from the second draw on the account was
// in the tooltip in plain text (found beside chen's #help report). A
// tooltip the masker wrote itself is still not masked twice, turning the
// switch off gives back the page's newest text, and a title rewritten
// with no account in it stays as written.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const RELAY = "bob relay", MAIL = "chen.dev@example.com", OTHER = "ann.lee@example.org";
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const providers = () => ({ providers: [
  { ...base, id: "bob-relay", name: RELAY, host: "relay.example.com", chat: "https://relay.example.com/v1",
    models: [{ id: "deepseek-v4.1-flash", name: "DeepSeek V4.1 Flash", on: true }], key: { set: true, masked: "sk-T…7a2f" }, hideWords: ["https://relay.example.com/v1", "relay.example.com"] },
], presets: [], excluded: [], gateway: { running: true, window: true } });
const routes = () => {
  const now = Date.now(), at = (sec) => new Date(now - sec * 1000).toISOString();
  const w = { id: "bob-relay", provider: "bob-relay", name: RELAY, who: MAIL, kind: "account", model: "deepseek-v4.1-flash" };
  return [{ id: 1, seq: 1, time: at(5), agent: "claude", model: "bob-relay/deepseek-v4.1-flash", provider: w.provider, order: [w],
    tries: [{ id: w.id, model: w.model, start: at(4), done: false }], done: false, status: 0 }];
};

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [380, 1280]) {
      test(`${engine} ${lang} ${width}: Hide accounts masks a tooltip the page writes again`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        await context.addInitScript(() => { try { localStorage.setItem("magpie.maskEmails", "1"); } catch {} });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?mode=panel");
        await page.waitForFunction(() => typeof setPanelTab === "function", null, { timeout: boot });
        await page.evaluate(() => setPanelTab("routing"));

        // the stage's node for the relay, drawn again and again: its
        // tooltip names the relay, never the account in plain text
        const node = page.locator("#panelRouting .ps-dst").filter({ hasText: RELAY });
        await node.waitFor({ timeout: boot });
        await page.waitForFunction(() => document.querySelector("#panelRouting .ps-dst .pii"), null, { timeout: boot });
        // a draw rewrites the title; wait for one past the first mask
        await page.evaluate(() => new Promise((r) => setTimeout(r, 1500)));
        for (let i = 0; i < 3; i++) {
          const title = await node.getAttribute("title");
          assert.ok(title.startsWith(RELAY + " · "), title);
          assert.ok(!title.includes(MAIL), `the stage's tooltip hides the account: ${title}`);
          await page.evaluate(() => new Promise((r) => setTimeout(r, 400)));
        }

        // any element: a title written, masked, written again
        const tip = () => page.evaluate(() => document.getElementById("tipProbe").title);
        await page.evaluate((m) => { const e = document.createElement("span"); e.id = "tipProbe"; e.textContent = "x"; e.title = "to " + m; document.querySelector("#panelRouting").append(e); }, MAIL);
        await page.waitForFunction((m) => { const t = document.getElementById("tipProbe").title; return t.startsWith("to ") && !t.includes(m); }, MAIL);
        const once = await tip();
        await page.evaluate((m) => { document.getElementById("tipProbe").title = "now " + m; }, OTHER);
        await page.waitForFunction((m) => { const t = document.getElementById("tipProbe").title; return t.startsWith("now ") && !t.includes(m); }, OTHER);
        assert.ok(!(await tip()).includes(OTHER));
        // its own writing is not masked twice: the dots stay as they were
        await page.evaluate(() => new Promise((r) => setTimeout(r, 300)));
        assert.equal((await tip()).length, ("now " + OTHER).length);
        assert.notEqual(once, await tip());
        // a title with no account in it, written over a masked one, stays
        await page.evaluate(() => { document.getElementById("tipProbe").title = "plain words"; });
        await page.evaluate(() => new Promise((r) => setTimeout(r, 300)));
        assert.equal(await tip(), "plain words");
        // turned off: the newest text the page wrote, never an older one
        await page.evaluate(() => { document.getElementById("tipProbe").title = "last " + "dan@example.net"; });
        await page.waitForFunction(() => !document.getElementById("tipProbe").title.includes("dan@"));
        await page.evaluate(() => window.hideAccounts.set(false));
        await page.waitForFunction(() => document.getElementById("tipProbe").title === "last dan@example.net");
        assert.ok((await node.getAttribute("title")).includes(MAIL), "turned off, the stage names the account again");
        assert.deepEqual(errors, []);
      });
    }
  }
}
