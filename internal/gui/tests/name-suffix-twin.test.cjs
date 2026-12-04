// Run with Node's test runner and Playwright on the module path; see README.md.
// An X user (我在路由组这里看，他告诉我GPT 6.1 Sol 不会显示routing group但是我在
// agent里面还是看到了): with "Names in agents’ lists" off, a routing group's
// editor said its plain name while the agents' lists kept "· routing group".
// The lists were right (provider.LabelsFor): a model listed by the same
// name keeps it to be told apart. The editor now says the label the lists
// show and why, and follows Model lists: with the group alone in the lists
// its name stands alone. Providers' model editor says a model whose name
// another model has keeps its provider's under Off too. Every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { sheetIn } = require("./model-sheet.cjs");

const assets = path.resolve(__dirname, "../assets");
const KEYS = {
  shows: "Agents’ lists show “{label}”",
  member: "A model of the group is listed by this name too, so “· routing group” tells them apart: rename the group, or set Model lists under Advanced to The group alone",
  model: "A model is listed by this name too, so “· routing group” tells them apart: rename the group to drop it",
  group: "Another routing group has this name, so “· routing group” tells them apart: rename one of them",
  above: "“· routing group” is set for every group, under the list",
};

function serve(lang) {
  const cur = { lang, theme: "light", plainNames: true, plainOwnNames: false };
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: cur };
  const models = [{ id: "sol", name: "Sol", on: true, efforts: [], images: false, twin: true }];
  const provider = { id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example/v1", responses: "", anthropic: "", models, agents: [], key: { set: true, masked: "sk-…1234" }, ready: true };
  const info = (id) => ({ id, ready: true });
  const groups = {
    models: [{ id: "relay/sol", name: "Sol", providerName: "Relay", icon: "generic" }, { id: "other/sol", name: "Sol", providerName: "Other", icon: "generic" }],
    pools: [],
    groups: [
      { id: "sol", name: "Sol", members: ["relay/sol", "other/sol"], routing: "order", ready: true, memberInfo: [info("relay/sol"), info("other/sol")] },
      { id: "fast", name: "Fast", members: ["relay/sol"], routing: "order", ready: true, memberInfo: [info("relay/sol")] },
      { id: "quick", name: "Quick", members: ["other/sol"], routing: "order", ready: true, memberInfo: [info("other/sol")] },
    ],
    // what the lists show by each name (provider.NamesListed)
    names: { sol: { models: 2, groups: 1 }, fast: { groups: 1 }, quick: { groups: 1 } },
  };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/providers") return json({ providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function launch(t, engine, lang) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 900, height: 1200 }, reducedMotion: "reduce" })).newPage();
  t.after(() => browser.close());
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang));
  return { page, errors };
}

async function says(loc, want) {
  for (let i = 0; i < 100 && (await loc.textContent()) !== want; i++) await new Promise((r) => setTimeout(r, 20));
  assert.equal(await loc.textContent(), want);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    // the page's own words, each one there in this language
    const words = async (page) => {
      const w = await page.evaluate(([lang, keys]) => {
        const tr = (k) => (lang === "en" ? k : I18N[lang]?.[k]);
        const out = {};
        for (const [n, k] of Object.entries(keys)) out[n] = tr(k);
        return out;
      }, [lang, { ...KEYS, edit: "Edit", advanced: "Advanced", alone: "The group alone", label: "In agents’ lists", names: "Model settings" }]);
      assert.deepEqual(Object.entries(w).filter(([, v]) => !v).map(([k]) => k), [], `untranslated in ${lang}`);
      w.line = (label, why) => w.shows.replace("{label}", label) + " · " + why;
      return w;
    };

    test(`${engine} ${lang}: a group's editor says "· routing group" stays for a name a model has, and goes with the group alone`, async (t) => {
      const { page, errors } = await launch(t, engine, lang);
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Sol" }).first();
      await card.waitFor();
      const w = await words(page);
      if (lang === "zh") assert.equal(w.model, "有模型以同一名称列出，所以要带「· routing group」来区分：给组改个名就不带了");
      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      const hint = ed.locator("label", { hasText: new RegExp(`^${w.label}$`) }).locator("xpath=following-sibling::div[1]").locator(".hint");
      await hint.waitFor();
      // both models named Sol are its own: The group alone drops it
      assert.equal(await hint.textContent(), w.line("Sol · routing group", w.member));
      const adv = ed.locator(".rt-gadv");
      if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
      await adv.locator(".list-pick .opt", { hasText: w.alone }).click();
      await says(hint, w.line("Sol", w.above));
      // its models back in the lists: told apart again
      await adv.locator(".list-pick .opt").first().click();
      await says(hint, w.line("Sol · routing group", w.member));
      // another group's name, and a name no one has
      const name = ed.locator("input").first();
      await name.fill("Fast");
      await says(hint, w.line("Fast · routing group", w.group));
      await name.fill("Sol 2");
      await says(hint, w.line("Sol 2", w.above));
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a group of one Sol among two says a model has its name`, async (t) => {
      const { page, errors } = await launch(t, engine, lang);
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Fast" });
      await card.waitFor();
      const w = await words(page);
      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      const hint = ed.locator("label", { hasText: new RegExp(`^${w.label}$`) }).locator("xpath=following-sibling::div[1]").locator(".hint");
      await hint.waitFor();
      assert.equal(await hint.textContent(), w.line("Fast", w.above));
      await ed.locator("input").first().fill("Sol");
      // Other's Sol isn't its own, so The group alone wouldn't drop it
      await says(hint, w.line("Sol · routing group", w.model));
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: Model settings says a model another model's name keeps its provider's under Off`, async (t) => {
      const { page, errors } = await launch(t, engine, lang);
      await page.goto("http://magpie.test/?view=providers");
      await page.locator('.row.provider[data-id="relay"]').click();
      const w = await words(page);
      if (!(await page.locator(".mnames:not([hidden])").count())) await page.getByRole("button", { name: w.names, exact: true }).click();
      await sheetIn(page);
      const hint = page.locator(".mnames:not([hidden]) .msuffix .hint");
      await hint.waitFor();
      assert.equal(await hint.textContent(), w.shows.replace("{label}", "Sol · Relay"));
      assert.deepEqual(errors, []);
    });
  }
}
