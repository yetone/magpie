// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (12-16): opening or closing the Routing page's Found by
// magpie fold (zh magpie 自动发现) moved every group's name sideways,
// "DeepSeek V4.1 Flash (manual)" among them. The rows' logo cell was as
// wide as the widest stack drawn, and the found groups, folded away, had
// wider stacks than the user's own. The cell is now as wide as the widest
// stack of every group listed, so a name stays where it is as the fold
// opens and closes and as the filter narrows the list; the place is the
// one the open fold had (chen's ask). Every language, Chromium and
// WebKit, wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const icons = ["deepseek", "openai", "qwen", "google", "claudecode-color"];
const models = icons.map((icon, i) => ({ id: `p${i}/flash`, name: "DeepSeek V4.1 Flash", provider: `p${i}`, providerName: `Provider ${i}`, icon }));
const info = (n) => models.slice(0, n).map((m) => ({ id: m.id, ready: true, icon: m.icon, provider: m.provider, name: m.providerName }));
const grp = (id, name, n, more) => ({ id, name, members: models.slice(0, n).map((m) => m.id), ready: true, memberInfo: info(n), ...more });
const groups = [
  grp("flash", "DeepSeek V4.1 Flash", 2, { routing: "manual" }),
  grp("one", "One", 1),
  // magpie's: the same model on four and five providers, three discs and a "+N"
  grp("auto-four", "Model Four", 4, { auto: true, ref: "auto/four" }),
  grp("auto-five", "Model Five", 5, { auto: true, ref: "auto/five" }),
];
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1280, 390];

function serve(lang, web) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? r.fulfill({ body, contentType }) : r.fulfill({ status: 404 }));
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

// where each own group's name and member line start, and the logo cell's width
const place = (page) => page.evaluate(() => {
  const at = (q) => { const e = document.querySelector(q); return e ? Math.round(e.getBoundingClientRect().x * 10) / 10 : null; };
  return {
    flash: at('#view-groups .rt-group[data-id="flash"] .nm b'),
    one: at('#view-groups .rt-group[data-id="one"] .nm b'),
    lines: at('#view-groups .rt-group[data-id="flash"] .main > .mem'),
    cell: getComputedStyle(document.querySelector("#view-groups .rt-groups")).getPropertyValue("--rt-glogos").trim(),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of WIDTHS) {
      const web = width < 800;
      test(`${engine} ${lang} ${width}px: no name moves as Found by magpie opens and closes, or as the filter narrows`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-found-fold-shift.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, web));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator('#view-groups .rt-group[data-id="one"]').waitFor({ timeout: boot });
        const fold = page.locator("#view-groups .rt-gfoundfold > button");
        await fold.waitFor();
        assert.equal(await fold.getAttribute("aria-expanded"), "false", "folded at first");
        const label = await page.evaluate((lang) => lang === "en" ? "Found by magpie" : I18N[lang]?.["Found by magpie"], lang);
        assert.equal(await fold.locator("span").first().textContent(), label);
        assert.equal(await page.locator('#view-groups .rt-group[data-id="auto-five"]').count(), 0, "the found ones folded away");
        const shut = await place(page);

        await fold.click();
        await page.locator('#view-groups .rt-group[data-id="auto-five"]').waitFor();
        await page.locator('#view-groups .rt-group[data-id="auto-five"] .ic-stack .disc.more').waitFor();
        assert.deepEqual(await place(page), shut, "nothing moved as the fold opened");
        assert.equal(shut.cell, "68px", "where the open fold puts it: three discs and a +N");

        await fold.click();
        await page.locator('#view-groups .rt-group[data-id="auto-five"]').waitFor({ state: "detached" });
        assert.deepEqual(await place(page), shut, "nothing moved as the fold closed");

        // the filter: only the one-logo group left, the fold open
        await fold.click();
        await page.locator('#view-groups .rt-group[data-id="auto-five"]').waitFor();
        await page.locator("#view-groups input.rt-gfilter").fill("One");
        await page.locator('#view-groups .rt-group[data-id="flash"]').waitFor({ state: "detached" });
        await page.locator('#view-groups .rt-group[data-id="auto-five"]').waitFor({ state: "detached" });
        const narrowed = await place(page);
        assert.deepEqual({ one: narrowed.one, cell: narrowed.cell }, { one: shut.one, cell: shut.cell }, "nothing moved as the filter narrowed the list");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
