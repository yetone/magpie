// Run with Node's test runner and Playwright on the module path; see README.md.
// #2105 (T_t__biu on X): with "Only through routing groups" a provider's
// models with one source were in no agent's list either, so each needed a
// group of its own. The provider's editor has one choice of which models
// agents list, in the app's own menu: all, all but those in a routing
// group, or none. The middle one names the group on the chip of each model
// that is listed only as it. Saved as picked, for a preset and a provider of
// one's own. Every language, Chromium and WebKit, 980 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ALL = "All models", HALF = "Hide those in a routing group", ONLY = "Only through routing groups";
const LABEL = "In agents' lists", CHIP = "Listed only as {groups}", HINT = "One in a routing group is listed only as that group.", PICKED = "Agents see the models picked.";

const relay = (id, extra) => ({
  id, name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: ["A", "B", "C"].map((m) => ({ id: m, name: m, on: true })), chosen: ["A", "B", "C"],
  groups: { A: ["auto/A"], B: ["auto/B"] }, unlisted: false, agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", ...extra,
});

// still waits out the scroll that brought a button into view: one that ends
// after the click closes the menu it opened
const still = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

function serve(lang, p, posts) {
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (req.method() === "POST" && url.pathname === "/api/provider/save") posts.push(JSON.parse(req.postData() || "{}"));
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], deciders: [], models: [] });
    if (url.pathname === "/api/providers" || url.pathname === "/api/provider/save") return json({ providers: [p], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", groups: [] } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}px: which of a provider's models agents list is one choice of three`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const errors = [], posts = [];
        const open = async (p) => {
          const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, p, posts));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: "Relay" }).click();
          await page.locator(".editor .mchip").first().waitFor();
          return page;
        };
        const shot = async (page, name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
        };

        let page = await open(relay("mine", {}));
        const w = await page.evaluate(([ks, lang]) => Object.fromEntries(ks.map((k) => [k, lang === "en" ? k : I18N[lang][k]])), [[ALL, HALF, ONLY, LABEL, CHIP, HINT, PICKED], lang]);
        assert.deepEqual(Object.entries(w).filter(([, v]) => !v).map(([k]) => k), [], "every string has its words");
        const btn = page.locator(".editor .lists-as .sess-pick"), menu = page.locator(".proto-menu:not(.leaving)");
        assert.equal(await page.locator(".editor select").count(), 0, "the app's own menu, no native select");
        assert.equal(await btn.textContent(), w[ALL], "every model, as before");
        assert.equal(await btn.getAttribute("aria-label"), w[LABEL]);
        await btn.scrollIntoViewIfNeeded();
        await still(page);
        const at = () => page.evaluate(() => [...document.querySelectorAll("main.view")].map((v) => v.scrollTop).join());
        const y = await at();
        await btn.click();
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [w[ALL], w[HALF], w[ONLY]]);
        assert.equal(await menu.locator('[aria-checked="true"] .pm-name').textContent(), w[ALL]);
        const mb = await menu.boundingBox();
        assert.ok(mb.x >= 0 && mb.x + mb.width <= width, `the menu fits: ${JSON.stringify(mb)}`);
        assert.ok(!(await menu.textContent()).includes("undefined"));
        await shot(page, "menu");
        await menu.locator(".pm-item").nth(1).click();
        assert.equal(await btn.textContent(), w[HALF]);
        assert.equal(await at(), y, "a pick moved the page");
        // after what the line says already; no space follows a 。
        assert.ok((await page.locator(".editor").textContent()).includes(w[PICKED] + (/^(zh|ja)/.test(lang) ? "" : " ") + w[HINT]), "said under the models");
        const row = page.locator(".editor .lists-as"), rb = await row.boundingBox(), bb = await btn.boundingBox();
        assert.ok(rb.x >= 0 && bb.x + bb.width <= rb.x + rb.width + 0.5 && rb.x + rb.width <= width, `fits: ${JSON.stringify([rb, bb])}`);
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        assert.equal(await row.evaluate((e) => getComputedStyle(e).borderLeftWidth), "0px", "no left-border accent");

        // saved as picked: one choice, so the other two are off
        const saves = async (want) => {
          const n = posts.length;
          await page.locator(".editor button.primary").last().click();
          for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(50);
          assert.deepEqual([posts.at(-1)?.unlisted, posts.at(-1)?.hideGrouped], want);
        };
        await saves([false, true]);

        // and it opens as saved, naming the group a model is listed as
        for (const extra of [{}, { preset: "deepseek" }]) {
          page = await open(relay("mine", { hideGrouped: true, leftTo: { A: ["A"], B: ["B", "Mine"] }, ...extra }));
          const b = page.locator(".editor .lists-as .sess-pick");
          assert.equal(await b.textContent(), w[HALF]);
          const chip = (id) => page.locator(".editor .mchip", { hasText: new RegExp(`^${id}`) });
          assert.ok((await chip("B").getAttribute("title")).includes(w[CHIP].replace("{groups}", "B, Mine")));
          assert.ok(!(await chip("C").getAttribute("title") || "").includes(w[CHIP].split("{groups}")[0].trim() || w[CHIP]), "C is listed by itself");
          await b.scrollIntoViewIfNeeded();
          await still(page);
          await shot(page, "grouped" + (extra.preset ? "-preset" : ""));
          await b.click();
          await page.locator(".proto-menu:not(.leaving) .pm-item").nth(2).click();
          assert.equal(await b.textContent(), w[ONLY]);
          assert.ok(!(await chip("B").getAttribute("title") || "").includes(w[CHIP].replace("{groups}", "B, Mine")), "all are kept for groups now");
          await saves([true, false]);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
