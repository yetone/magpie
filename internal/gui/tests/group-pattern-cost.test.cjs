// Run with Node's test runner and Playwright on the module path; see README.md.
// A group somebody shared may hold patterns written to backtrack without
// end: a glob of thirty stars, a regular expression of repeats in repeats
// or of alternatives in a row. Its editor opens at once all the same, a glob
// is read here as before, and what this file could take long over waits for
// the gateway's word, which counts it and names its models.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const word = "a".repeat(60);
const models = Array.from({ length: 40 }, (_, i) => ({ id: `or/${word}-${i}`, name: `${word}-${i}`, providerName: "OpenRouter", icon: "generic" }));
const endless = {
  repeats: "re:or/(?!x)(.*)*(.*)*(.*)*(-7|!)",
  nested: "re:or/(a*)*(-7|!)",
  either: "re:or/" + "(a|a|.)".repeat(40) + "a*(-7|!)",
  maybe: "re:or/" + "a?".repeat(60) + "a".repeat(60) + "(-7|!)",
  // a class to Go up to the last ], any character and then repeats to JS
  hidden: "re:or/[^](.*)*(.*)*(.*)*!]+-7",
};
const stars = "or/" + "*a".repeat(30) + "*!", some = "or/*A-1*";
const match = [...Object.values(endless), stars, some];
const groups = () => ({
  models, pools: [],
  groups: [{ id: "shared", name: "Shared", members: [], match, matched: [], fast: [], off: [], routing: "order", ready: true,
    patterns: match.map((pattern) => ({ pattern, models: 0 })), memberInfo: [] }],
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a pattern that never ends doesn't hold the group's editor`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 2000 }, reducedMotion: "reduce" })).newPage();
    // closing waits for a page that is busy for good: end the test anyway
    t.after(() => Promise.race([browser.close(), new Promise((r) => setTimeout(r, 5000))]));
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    let say, asked;
    const held = new Promise((r) => { say = r; }), askedOnce = new Promise((r) => { asked = r; });
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", async (r) => {
      const url = new URL(r.request().url());
      const json = (data) => r.fulfill({ json: data });
      if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
      if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang: "en", theme: "light" } });
      if (url.pathname === "/api/plugins") return json({ plugins: [] });
      if (url.pathname === "/api/gateway/trace") {
        if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
        return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
      }
      if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
      if (url.pathname === "/api/groups") return json(groups());
      if (url.pathname === "/api/groups/patterns") {
        const { patterns } = JSON.parse(r.request().postData() || "{}");
        asked(patterns);
        await held;
        return json({ patterns: patterns.map((p) => Object.values(endless).includes(p) ? { pattern: p, clean: p, models: [`or/${word}-7`] } : p === some ? { pattern: p, clean: p, models: models.filter((m) => /-1/.test(m.id)).map((m) => m.id) } : { pattern: p, clean: p, models: [] }) });
      }
      if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
      if (url.pathname.startsWith("/api/")) return json({});
      const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
      const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
      await r.fulfill({ body: await fs.readFile(file), contentType });
    });
    await page.goto("http://magpie.test/?view=groups");
    const card = page.locator(".rt-group", { hasText: "Shared" });
    await card.waitFor();
    await card.locator("button", { hasText: "Edit" }).click();
    assert.deepEqual([...await askedOnce].sort(), [...match].sort(), "the gateway is asked about each");
    const pats = page.locator(".rt-gedit .rt-pats .fbrow");
    await page.waitForFunction((n) => document.querySelectorAll(".rt-gedit .rt-pats .fbrow").length === n, match.length);
    const counts = () => pats.evaluateAll((rows) => rows.map((r) => r.querySelector("small").textContent.trim()));
    const eleven = "11 models"; // -1 and -10 to -19
    assert.deepEqual(await counts(), [...Object.values(endless).map(() => "matches nothing now"), "matches nothing now", eleven], "the globs are read here, the rest wait");
    say();
    await page.waitForFunction(() => document.querySelector(".rt-gedit .rt-pats .fbrow small").textContent.includes("1 model"));
    assert.deepEqual(await counts(), [...Object.values(endless).map(() => "1 model"), "matches nothing now", eleven], "the gateway's word stands");
    assert.deepEqual(errors, []);
  });
}
