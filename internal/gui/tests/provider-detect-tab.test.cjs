// Run with Node's test runner and Playwright on the module path; see README.md.
// "Use these" moves the Base URL's tab to an API that answered (the owner,
// 12-31: a relay's root typed under OpenAI compatible, every API but
// Anthropic's refused with 400, and the tab stayed on OpenAI compatible).
// The tab stays when its own API answered, and when one saved model alone
// is asked on another API. An API not found (404) at the URL typed is
// cleared too where it was asked at …/v1 of the root typed. The thumb is
// under the tab, and no click moves the page. In every language, Chromium
// and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const ROOT = "https://relay.example.com";
const BASES = { chat: ROOT + "/v1", responses: ROOT + "/v1", anthropic: ROOT, gemini: ROOT + "/v1beta" };
const REFUSED = "model 'claude-haiku-5-5' is served through the Anthropic Messages API only";

const ctx = {};
vm.runInNewContext(fs.readFileSync(path.join(assets, "i18n.js"), "utf8") + "\nthis.I18N = I18N;", ctx);
const tr = (lang, s) => (lang === "en" ? s : ctx.I18N[lang][s] || assert.fail(`${lang} has no "${s}"`));

function serve(lang, posts, status) {
  const saved = { id: "relay", name: "Relay", icon: "generic", chat: ROOT + "/v1", responses: "", anthropic: "", models: [{ id: "m-one", name: "m-one", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…1234" }, keyList: [], ready: true };
  const providers = { providers: [saved], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/provider/")) {
      const body = route.request().postDataJSON();
      posts.push({ path: url.pathname, body });
      if (url.pathname !== "/api/provider/detect") return json(providers);
      return json({ results: Object.entries(BASES).map(([protocol, base]) => status[protocol] === 200
        ? { protocol, ok: true, ms: 1100, model: "claude-haiku-5-5", base }
        : { protocol, ok: false, status: status[protocol], error: REFUSED, model: "claude-haiku-5-5", base }) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fsp.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Use these moves the Base URL's tab to an API that answered`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      const T = (s) => tr(lang, s);

      // a page of its own, with what each API answers
      const open = async (status) => {
        const page = await (await browser.newContext({ viewport: { width: 900, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, status));
        await page.goto("http://magpie.test/?view=providers");
        return { page, posts, errors };
      };
      const add = async (status) => {
        const o = await open(status);
        await openAdd(o.page);
        await o.page.locator("#addSheet .row-head .custom").click();
        const ed = o.page.locator(".editor.new");
        await ed.locator(".base-url").fill(ROOT);
        await ed.locator('input[type="password"]').first().fill("sk-typed");
        await ed.getByRole("button", { name: T("Detect APIs"), exact: true }).click();
        await ed.locator(".detect-out .ep").nth(3).waitFor();
        return { ...o, ed };
      };
      const tab = (ed) => ed.locator(".base-apis .opt.on").evaluateAll((es) => es.map((e) => e.dataset.api).join());
      // Use these, whose words change once taken
      const take = (ed) => ed.locator(".detect-acts button").first();
      const more = (ed, label) => ed.locator("details.more:not(.advanced) label", { hasText: T(label) }).evaluate((l) => l.nextElementSibling.querySelector("input")?.value ?? l.nextElementSibling.value);
      const still = async (page, loc, what) => {
        await loc.scrollIntoViewIfNeeded();
        await page.waitForTimeout(150);
        const at = () => loc.evaluate((e) => [e.getBoundingClientRect().top, scrollY, ...[...document.querySelectorAll("*")].map((x) => x.scrollTop).filter(Boolean)].map(Math.round).join());
        const before = await at();
        await loc.click();
        await page.waitForTimeout(250);
        assert.equal(await at(), before, what + " moved the page");
      };

      // the owner's: only Anthropic answers, the others 400
      {
        const { page, posts, errors, ed } = await add({ chat: 400, responses: 400, anthropic: 200, gemini: 400 });
        assert.equal(await tab(ed), "openai", "the detection alone moves nothing");
        await still(page, take(ed), "Use these");
        assert.equal(await tab(ed), "anthropic", "the tab is on the API that answered");
        assert.equal(await ed.locator(".base-url").inputValue(), ROOT);
        assert.equal(await ed.locator(".base-url").getAttribute("placeholder"), "https://…");
        const off = await ed.locator(".base-apis").evaluate((s) => {
          const a = s.querySelector(".opt.on").getBoundingClientRect(), b = s.querySelector(".thumb").getBoundingClientRect();
          return Math.max(Math.abs(a.left - b.left), Math.abs(a.top - b.top), Math.abs(a.width - b.width));
        });
        assert(off <= 1, `the thumb is ${off}px off the tab`);
        if (process.env.ARTIFACT_DIR) {
          await fsp.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await ed.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-provider-detect-tab.png`) });
        }
        // the Save keeps the tab
        await ed.locator("input").first().fill("naive");
        await ed.getByRole("button", { name: T("Add"), exact: true }).click();
        for (let i = 0; i < 60 && !posts.some((p) => p.path === "/api/provider/save"); i++) await page.waitForTimeout(50);
        const save = posts.find((p) => p.path === "/api/provider/save");
        assert(save, "saved");
        assert.equal(save.body.baseAPI, "anthropic");
        assert.equal(save.body.anthropic, ROOT);
        assert.deepEqual(errors, []);
      }

      // the tab's own API answered beside another: it stays
      {
        const { errors, ed } = await add({ chat: 200, responses: 400, anthropic: 200, gemini: 400 });
        await take(ed).click();
        assert.equal(await tab(ed), "openai", "OpenAI answered: the tab stays");
        assert.equal(await ed.locator(".base-url").inputValue(), ROOT + "/v1");
        assert.equal(await more(ed, "Anthropic URL"), ROOT);
        assert.deepEqual(errors, []);
      }

      // OpenAI's not found at …/v1 of the root typed: the root goes too
      {
        const { errors, ed } = await add({ chat: 404, responses: 404, anthropic: 200, gemini: 404 });
        await take(ed).click();
        assert.equal(await tab(ed), "anthropic");
        assert.equal(await more(ed, "OpenAI URL"), "", "an API not found keeps no URL");
        assert.deepEqual(errors, []);
      }

      // one model of a saved provider asked on Anthropic alone: its Base
      // URL's tab is every other model's, and stays
      {
        const { page, errors } = await open({ chat: 400, responses: 400, anthropic: 200, gemini: 400 });
        await page.locator('#providers .row[data-id="relay"]').click();
        const ed = page.locator(".editor");
        await ed.locator(".detect-model").fill("m-one");
        await ed.getByRole("button", { name: T("Detect APIs"), exact: true }).click();
        await ed.locator(".detect-acts .pick-api").click();
        assert.equal(await tab(ed), "openai", "one model's API leaves the tab");
        assert.equal(await more(ed, "Anthropic URL"), ROOT, "its URL is set");
        assert.deepEqual(errors, []);
      }
    });
  }
}
