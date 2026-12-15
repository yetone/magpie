// Run with Node's test runner and Playwright on the module path; see README.md.
// Folding a Routing provider group detaches its cached account <li> rows while
// keeping them in memory; toggling Hide accounts off while collapsed must still
// unmask those cached rows (and their masked tooltips) so expanding the fold
// afterward shows the real account names, not stale blurred .pii spans (#10305).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const accts = [
  { id: "codex@alice@example.com", provider: "codex", name: "Codex", who: "alice@example.com", kind: "account", model: "gpt-5.4", known: true, used: 15, plan: "Plus" },
  { id: "codex@bob@example.com", provider: "codex", name: "Codex", who: "bob@example.com", kind: "account", model: "gpt-5.4", known: true, used: 25, plan: "Plus" },
  { id: "codex@carol@example.com", provider: "codex", name: "Codex", who: "carol@example.com", kind: "account", model: "gpt-5.4", known: true, used: 35, plan: "Plus" },
];
const route = {
  id: 11, seq: 11, time: iso(now - 2000), agent: "claude", model: "gpt-5.4", provider: "codex", done: true, status: 200, ms: 700, tokens: 1200,
  order: accts, tries: [{ id: accts[0].id, model: "gpt-5.4", start: iso(now - 2000), done: true, ms: 650, status: 200 }],
};
const cards = accts.map((a, i) => ({
  provider: "codex", name: "Codex", user: a.who, plan: "Plus",
  windows: [{ name: "5 hours", used: 15 + i * 10, resetsAt: iso(now + 120 * 60e3) }],
}));

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 11, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: unmasking while a Routing fold is collapsed clears masking on cached rows (#10305)`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang));
          await page.goto("http://magpie.test/?view=routing");

          const fold = page.locator(".rt-accts > li.rt-fold").first();
          await fold.waitFor();
          // Ensure fold is open with all 3 account rows visible
          if (!(await fold.evaluate((e) => e.classList.contains("open")))) await fold.click();
          const rows = page.locator(".rt-accts > li:not(.rt-fold)");
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold)").length === 3);

          // 1. Turn masking ON while expanded -> all 3 rows and their titles are masked
          await page.click("#rtMask");
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold) .who .pii").length === 3);
          const maskedTitles = await rows.evaluateAll((ls) => ls.map((l) => ({ title: l.title, raw: l.dataset.piiTitle || "" })));
          for (const mt of maskedTitles) {
            assert.ok(!mt.title.includes("example.com"), `expected masked title, got ${mt.title}`);
            assert.ok(mt.raw.includes("example.com"), `expected raw data-pii-title, got ${mt.raw}`);
          }

          // 2. Collapse fold -> cached <li> rows are detached from the document
          await fold.click();
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold)").length === 0);

          // 3. Turn masking OFF while collapsed
          await page.click("#rtMask");
          await page.waitForFunction(() => document.querySelector("#rtMask").getAttribute("aria-pressed") === "false");

          // 4. Re-expand fold -> cached rows must show raw account names and unmasked titles with zero .pii spans
          await fold.click();
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold)").length === 3);
          const after = await rows.evaluateAll((ls) => ls.map((l) => ({
            text: l.querySelector(".who").textContent,
            pii: l.querySelectorAll(".pii, .pii-run").length,
            title: l.title,
            piiAttr: l.hasAttribute("data-pii-title"),
          })));
          assert.deepEqual(after.map((x) => x.text), ["alice@example.com", "bob@example.com", "carol@example.com"]);
          for (let i = 0; i < after.length; i++) {
            assert.equal(after[i].pii, 0, `row ${i} still has .pii spans: ${JSON.stringify(after[i])}`);
            assert.equal(after[i].piiAttr, false, `row ${i} still has data-pii-title`);
            assert.ok(after[i].title.includes(accts[i].who), `row ${i} title not restored: ${after[i].title}`);
          }

          // 5. Re-masking while collapsed, then expanding -> MutationObserver masks newly attached rows
          await fold.click();
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold)").length === 0);
          await page.click("#rtMask");
          await page.waitForFunction(() => document.querySelector("#rtMask").getAttribute("aria-pressed") === "true");
          await fold.click();
          await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li:not(.rt-fold) .who .pii").length === 3);

          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
