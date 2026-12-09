// Run with Node's test runner and Playwright on the module path; see README.md.
// A Mistral Vibe key's row on magpie's own requests (mistral_plan.go, #7727)
// links to the Mistral Vibe plugin, which spends the Vibe month (dalek on
// Discord asked how to use it): on the row's second line, in the reader's
// language and whole, at 360 and 1000px, both engines. Not installed, it
// opens the plugin on the Plugins page; installed, its sign-in; signed in,
// there is no link (quotaPlugin in quotafix.js).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const reset = new Date(Date.now() + 20 * 24 * 3600e3).toISOString();
const says = "Use the Vibe budget through the Mistral Vibe plugin";
const row = { name: "Requests from magpie", used: 0, text: true, aside: true, display: "Count toward API · Month from 12-01", plugin: "mistral-vibe", pluginSays: says };
const quotas = [{
  provider: "mistral", name: "Mistral", icon: "mistral-color", plan: "Pro", user: "vibe-key",
  windows: [
    { name: "Month", used: 42.5, amount: 127.5, limit: 300, unit: "EUR", resetsAt: reset },
    { name: "API · Month", used: 3, amount: 1.5, limit: 50, unit: "EUR", resetsAt: reset, aside: true },
    row,
  ],
}];
const vibe = (signedIn) => ({ id: "mistral-vibe", pid: "mistral-vibe", name: "Mistral Vibe", icon: "mistral-color", spec: "@magpie-community/opencode-mistral-vibe-auth", methods: [{ type: "oauth", label: "Sign in with Mistral" }], signedIn, models: 0 });

function serve(lang, plugins) {
  const settings = { lang, theme: "light", currency: "usd", chineseUnits: false };
  const state = { agents: [], profiles: [], settings };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], plugins, gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], movable: [] });
    // the community's list, as the plugins registry has it
    if (url.pathname === "/api/plugins/listings") return json({ listings: [{ package: "@magpie-community/opencode-mistral-vibe-auth", name: "Mistral Vibe", icon: "mistral-color", providers: ["mistral-vibe"], community: true, summary: "Mistral's Vibe plan through vibe-acp" }] });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    // the sign-in the link starts, held open
    if (url.pathname === "/api/plugin-signin/prompt") return new Promise(() => {});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { name: "Requests from magpie", link: says },
  zh: { name: "magpie 发出的请求", link: "通过 Mistral Vibe 插件使用 Vibe 预算" },
  "zh-TW": { name: "magpie 發出的請求", link: "透過 Mistral Vibe 外掛使用 Vibe 預算" },
  ja: { name: "magpie からのリクエスト", link: "Mistral Vibe プラグインで Vibe の予算を使う" },
  de: { name: "Anfragen von magpie", link: "Vibe-Budget über die Mistral-Vibe-Erweiterung nutzen" },
};

async function open(browser, lang, width, plugins) {
  const page = await (await browser.newContext({ viewport: { width, height: 1200 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, plugins));
  await page.goto("http://magpie.test/?view=usage");
  await page.waitForFunction((n) => document.body.textContent.includes(n), words[lang].name);
  return { page, errors };
}

// the row: the quota that names it
const rowOf = (page, lang) => page.locator(".subscription-card .quota").filter({ hasText: words[lang].name });

for (const [name, engine] of [["webkit", webkit], ["chromium", chromium]]) {
  test(`${name}: a Mistral Vibe key's row links to the Mistral Vibe plugin on its second line, in every language, at 360 and 1000px`, async () => {
    const browser = await engine.launch();
    try {
      for (const lang of Object.keys(words)) {
        for (const width of [360, 1000]) {
          const at = `${lang} ${width}px`;
          const { page, errors } = await open(browser, lang, width, []);
          const link = rowOf(page, lang).locator(".quota-reset button.quota-fix");
          await link.waitFor();
          const got = await link.evaluate((b) => {
            const q = b.closest(".quota"), box = b.getBoundingClientRect(), qb = q.getBoundingClientRect();
            return {
              text: b.textContent,
              cut: b.scrollWidth > b.clientWidth + 1 || box.right > qb.right + 1 || box.left < qb.left - 1,
              pageScroll: document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
              // the only one: no other row grows a link
              links: document.querySelectorAll(".subscription-card .quota-reset .quota-fix").length,
            };
          });
          assert.equal(got.text, words[lang].link, at);
          assert.equal(got.cut, false, `${at}: the link is cut off`);
          assert.equal(got.pageScroll, false, `${at}: the page scrolls sideways`);
          assert.equal(got.links, 1, at);
          assert.deepEqual(errors, [], at);
          await page.close();
        }
      }
    } finally { await browser.close(); }
  });

  test(`${name}: the link opens the plugin on the Plugins page, its sign-in once installed, and is gone once signed in`, async () => {
    const browser = await engine.launch();
    try {
      // not installed: Discover, looking for the plugin's provider id
      {
        const { page, errors } = await open(browser, "en", 1000, []);
        await rowOf(page, "en").getByRole("button", { name: says }).click();
        await page.waitForFunction(() => view === "plugins");
        await page.waitForFunction(() => document.querySelector("#view-plugins .pm-find input")?.value === "mistral-vibe");
        // and the plugin is the one found
        await page.locator("#view-plugins .pm-card").filter({ hasText: "Mistral Vibe" }).first().waitFor();
        assert.deepEqual(errors, []);
        await page.close();
      }
      // installed, not signed in: its sign-in on the Providers page
      {
        const { page, errors } = await open(browser, "en", 1000, [vibe(false)]);
        const asked = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/plugin-signin/prompt");
        await rowOf(page, "en").getByRole("button", { name: says }).click();
        await page.waitForFunction(() => view === "providers" && signing?.agent === "mistral-vibe");
        assert.equal((await asked).postDataJSON().provider, "mistral-vibe");
        assert.deepEqual(errors, []);
        await page.close();
      }
      // signed in: no link, once quotafix.js has read the list
      {
        const { page, errors } = await open(browser, "en", 1000, [vibe(true)]);
        await page.waitForFunction(() => window.quotaPlugin && (providers || providersEarly?.got));
        // every await left in quotaPlugin is a microtask, done before a task
        await page.evaluate(() => new Promise((ok) => setTimeout(ok)));
        assert.equal(await rowOf(page, "en").locator(".quota-fix").count(), 0);
        assert.equal(await rowOf(page, "en").textContent().then((s) => s.includes(says)), false);
        assert.deepEqual(errors, []);
        await page.close();
      }
    } finally { await browser.close(); }
  });
}
