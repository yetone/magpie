// Run with Node's test runner and Playwright on the module path; see README.md.
// chen in #help (v0.1.5692): a credit plan's line on a Routing group card
// read "5h used up · Weekly used up · back in 3 d" ahead of "3.94 / 20
// credits left", so the number its bar shows came last. The amount left
// comes first now, and each window used up after it with when it is back:
// "3.94 / 20 credits left · 5h used up · back in 2 h · Weekly used up ·
// back in 3 d". Every language, both engines, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const P = "sol-plan", NAME = "Sol", M = "gpt-6.2";
const later = (h) => new Date(Date.now() + h * 3600e3 + 20e3).toISOString();
// chen's: the 5 hours and the week used up, 3.94 of 20 credits left
const card = () => ({
  provider: P, name: NAME, user: "a@example.com", plan: "Pro", readAt: new Date().toISOString(),
  windows: [
    { name: "5 hours", used: 100, resetsAt: later(2) },
    { name: "Weekly", used: 100, resetsAt: later(72) },
    { name: "Credits", used: 80.3, amount: 16.06, limit: 20, unit: "credits", resetsAt: later(480) },
  ],
});
const models = [{ id: `${P}/${M}`, name: "GPT-6.2", providerName: NAME, icon: "generic" }];
const groups = [{ id: "sol", name: "gpt-6.2-sol", members: models.map((m) => m.id), ready: true, routing: "order", accounts: [],
  memberInfo: [{ id: `${P}/${M}`, ready: true, provider: P, name: NAME }] }];

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/usage/quotas") return json([card()]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const filled = (li) => li.evaluate((e) => { const b = e.querySelector(".rt-pbar") || e.querySelector(".bar"); const i = b.querySelector("i"); return (100 * i.getBoundingClientRect().width) / b.getBoundingClientRect().width; });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a credit plan's line says its credits left first, the windows used up after`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=groups");
        const line = page.locator(`#view-groups .rt-gquota[data-provider="${P}"]`);
        await line.waitFor({ timeout: boot });
        await page.waitForFunction((p) => /\d/.test(document.querySelector(`#view-groups .rt-gquota[data-provider="${p}"] .fig`)?.textContent || ""), P, { timeout: boot });
        // the page's own words, in its language
        const w = await page.evaluate(() => ({
          credits: t("{n} left", { n: countFormat.format(3.94) + " / " + countFormat.format(20) + " " + t("credits") }),
          h5: shortWindow("5 hours") + " " + t("used up") + " · " + t("back in {d}", { d: "\u0000" }),
          wk: shortWindow("Weekly") + " " + t("used up") + " · " + t("back in {d}", { d: "\u0000" }),
        }));
        const fig = (await line.locator(".fig").textContent()).trim();
        // the amount first, whole: it is the bar's number
        assert.ok(fig.startsWith(w.credits + " · "), `${lang}: "${fig}" starts with "${w.credits}"`);
        // then each window used up, the shorter first, with when it is back
        const rest = fig.slice(w.credits.length + 3);
        const re = (s) => new RegExp("^" + s.split("\u0000").map((x) => x.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join(".+?") + "$");
        const restParts = rest.split(" · ");
        assert.equal(restParts.length, 4, `${lang}: "${rest}" is two windows used up, each with when it is back`);
        assert.match(restParts.slice(0, 2).join(" · "), re(w.h5), `${lang}: the 5 hours used up comes next`);
        assert.match(restParts.slice(2).join(" · "), re(w.wk), `${lang}: then the week`);
        // the bar is the credits left, 19.7%
        assert.ok(Math.abs((await filled(line)) - 19.7) <= 1.5, `${lang}: the bar is the credits left`);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
        if (process.env.ARTIFACT_DIR) await page.locator("#view-groups .rt-group").first().screenshot({ path: path.join(process.env.ARTIFACT_DIR, `credits-first-${engine}-${lang}-${width}.png`) });
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  }
}
