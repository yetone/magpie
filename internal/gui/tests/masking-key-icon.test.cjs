// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: a gateway key given a picture on the Gateway page was
// still the plain square on Masking. A caller that goes by its key comes
// in /api/state's callers with the key's name and picture, and Masking
// draws it with them: among the agents it checked requests of, in the
// requests' list and among the agents with something masked. One
// with no picture keeps the square, and an agent its own. Every language,
// Chromium and WebKit, 1100 and 420px; the API is faked, and
// MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const ago = (ms) => new Date(Date.now() - ms).toISOString();
const value = { p: "{{EMAIL_cccc3333}}", k: "EMAIL", b: "rule", h: "a", l: 15, n: 1, known: true };
const AGENTS = ["06-New-Api", "My-Script", "plain", "codex"];
const records = AGENTS.map((agent, i) => ({
  key: "179298765432100000" + i, t: ago((i + 1) * 60e3), what: "chat", agent, provider: "openai", model: "gpt-5", n: 1, values: [value],
}));
const summary = (days) => ({
  days: Array.from({ length: days }, () => ({ day: "2026-11-20", requests: 1, n: 1, distinct: 1 })),
  requests: 4, n: 4, distinct: 1, blocked: 0, hours: [],
  kinds: [{ name: "EMAIL", n: 4, distinct: 1 }], by: { rule: 4, model: 0 },
  agents: AGENTS.map((name) => ({ name, n: 1, distinct: 1 })),
  providers: [{ name: "openai", n: 4, distinct: 1 }],
  checked: AGENTS.map((name) => ({ name, looked: 1300, masked: 1, whole: 0, rules: 0 })), values: [], since: ago(7 * 86400e3),
});
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");

const serve = (lang) => {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd", redact: true, redactPersonal: true };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({
      agents: [{ id: "codex", name: "Codex", icon: "codex", fields: [] }], profiles: [], settings,
      callers: [{ id: "06-New-Api", name: "06-New-Api", icon: "file:key.png" }, { id: "My-Script", name: "My Script", icon: "openai" }],
    });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "openai", name: "OpenAI", agents: [], models: [] }], presets: [], excluded: [], gateway: { running: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/masking/summary") return json(summary(+url.searchParams.get("days")));
    if (url.pathname === "/api/masking/records") return json({ records, more: false });
    if (url.pathname.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/png", body: PNG });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
};

for (const [name, engine] of Object.entries({ chromium, webkit })) {
  if (process.env.BROWSER && process.env.BROWSER !== name) continue;
  test(`${name}: Masking draws a caller with its gateway key's picture`, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",")) for (const width of [1100, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        const page = await ctx.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=masking");
        await page.waitForFunction(() => document.querySelectorAll("#maskList .msk-row").length === 4);
        // the requests: whose each is, by its picture and its name
        const rows = await page.evaluate(() => [...document.querySelectorAll("#maskList .msk-row")].map((r) => {
          const who = r.querySelector(".who"), ic = who.previousElementSibling;
          return [ic?.matches(".ic") ? ic.dataset.icon : null, who.textContent];
        }));
        assert.deepEqual(rows.slice(0, 2), [["file:key.png", "06-New-Api"], ["openai", "My Script"]]);
        assert.equal(rows[3][0], "codex", "an agent keeps its own");
        assert.equal(rows[3][1], "Codex");
        assert.equal(rows[2][1], "plain");
        assert(!["file:key.png", "openai"].includes(rows[2][0]), "one with no key's look has nobody's picture");
        // what was checked, by agent: where chen saw the square
        const checked = await page.evaluate(() => [...document.querySelectorAll(".msk-checked .mo-node")].map((b) => [b.querySelector(".ic").dataset.icon, b.querySelector(".nm").textContent]));
        assert.deepEqual(checked, [["file:key.png", "06-New-Api"], ["openai", "My Script"], ["generic", "plain"], ["codex", "Codex"]]);
        // and the agents' own list
        const icons = await page.evaluate(() => [...document.querySelectorAll("#view-masking .ic")].filter((e) => !e.closest("#maskList, .msk-checked")).map((e) => e.dataset.icon));
        assert(icons.includes("file:key.png"), "the agents' list draws the key's picture: " + icons);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "nothing runs off the page");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
