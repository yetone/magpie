// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord: the names on the Routing page that open their settings
// (routing-open-names.test.cjs) didn't look like they could be clicked,
// and the stage's own names, a row's provider or account and the group
// an agent asked for on its node, opened nothing. Every name that opens
// something is underlined, dashed and quiet, solid under the pointer; the
// stage's rows open their provider's editor, a fold's name too without
// opening the fold, and the agent's node its group's editor. Words that
// open nothing (the model's chip on the stage) stay plain. Both engines,
// every language, wide and narrow; ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const prov = (id, name) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});
const providerList = [prov("relay", "Relay"), prov("keyed", "Keyed")];
const seat = { id: "relay", provider: "relay", name: "Relay", icon: "generic", kind: "provider", model: "gpt-6-astra", routing: "" };
// three keys of one provider for one model fold into one row (FOLD_AT)
const keys = [1, 2, 3].map((i) => ({ id: `keyed#k${i}`, provider: "keyed", name: "Keyed", who: `keyed-${i}`, kind: "key", model: "gpt-6-astra" }));
const fast = { id: "fast", name: "Fast lane", routing: "", members: ["relay/gpt-6-astra"], ready: true, memberInfo: [{ id: "relay/gpt-6-astra", ready: true }], offers: [], shared: [] };

function serve(lang, scene) {
  const order = scene === "keys" ? keys : [seat];
  const route = {
    id: 1, seq: 1, time: ago(1), agent: "codex", model: scene === "group" ? "group/fast" : "gpt-6-astra", provider: order[0].provider, done: true, status: 200, ms: 900, tokens: 1200,
    order, tries: [{ id: order[0].id, model: "gpt-6-astra", start: ago(1), done: true, status: 200, ms: 900 }],
    ...(scene === "group" ? { group: { id: "fast", name: "Fast lane", routing: "", members: ["relay/gpt-6-astra"] } } : {}),
  };
  const providers = { providers: providerList, presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [{ id: "relay/gpt-6-astra", name: "gpt-6-astra", providerName: "Relay", icon: "generic" }], groups: [fast], pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json(request.request().method() === "POST" ? providers : {});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

async function open(engine, lang, scene, width, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", serve(lang, scene));
  await page.goto("http://magpie.test/?view=routing");
  await page.locator(".rt-accts li:not(.idle)").first().waitFor();
  return { page, errors };
}

const tr = (page, lang, k, vars = {}) => page.evaluate(([l, k, vars]) => t(k, vars), [lang, k, vars]);
// how a name is underlined: line and style
const look = (loc) => loc.evaluate((e) => { const s = getComputedStyle(e); return [s.textDecorationLine, s.textDecorationStyle, s.cursor].join(" "); });
const editorOf = (page, id) => page.waitForFunction((id) => editing === id && !document.querySelector("#modal").hidden && !document.querySelector("#view-providers").hidden, id);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a row's name on the stage looks like a link and opens its provider`, async (t) => {
        const { page, errors } = await open(engine, lang, "provider", width, t);
        const name = page.locator(".rt-accts li:not(.rt-sub):not(.rt-fold) > b > .who.rt-open", { hasText: "Relay" });
        await name.waitFor();
        assert.equal(await name.getAttribute("title"), await tr(page, lang, "Open {name} in Providers", { name: "Relay" }));
        assert.equal(await name.getAttribute("role"), "button");
        assert.equal(await look(name), "underline dashed pointer");
        // every other name that opens something reads the same
        for (const sel of [".rt-what b.rt-open", ".rt-prov b.rt-open", ".rt-act .nm b.rt-open"]) {
          const other = page.locator(sel).first();
          await other.waitFor();
          assert.equal(await look(other), "underline dashed pointer", sel);
        }
        // words that open nothing stay plain
        assert.equal((await look(page.locator(".rt-accts li:not(.rt-sub) > b > code.mdl").first())).split(" ")[0], "none");
        // solid under the pointer
        await name.hover();
        await page.waitForFunction(() => getComputedStyle(document.querySelector(".rt-accts .who.rt-open")).textDecorationStyle === "solid");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `stage-${engine}-${lang}-${width}.png`) });
        await name.click();
        await editorOf(page, "relay");
        assert.equal((await page.locator("#modal .editor .ehead b").first().textContent()).trim(), "Relay");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a fold's name opens its provider and leaves the fold shut`, async (t) => {
        const { page, errors } = await open(engine, lang, "keys", width, t);
        const fold = page.locator(".rt-accts li.rt-fold").first();
        await fold.waitFor();
        const name = fold.locator(".who.rt-open");
        await name.waitFor();
        assert.equal((await name.textContent()).trim(), "Keyed");
        assert.equal(await look(name), "underline dashed pointer");
        const was = await fold.getAttribute("aria-expanded");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `fold-${engine}-${lang}-${width}.png`) });
        await name.click();
        await editorOf(page, "keyed");
        assert.equal(await fold.getAttribute("aria-expanded"), was, "the click opened the fold too");
        // from the keyboard the same
        await page.evaluate(() => { closeModal(); window.show("routing"); });
        await page.waitForFunction(() => document.querySelector("#modal").hidden && !document.querySelector("#view-routing").hidden);
        await name.focus();
        await page.keyboard.press("Enter");
        await editorOf(page, "keyed");
        assert.equal(await fold.getAttribute("aria-expanded"), was, "Enter opened the fold too");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: the group an agent asked for opens its editor from the agent's node`, async (t) => {
        const { page, errors } = await open(engine, lang, "group", width, t);
        const asked = page.locator(".rt-src small .m.rt-open");
        await asked.waitFor();
        assert.equal((await asked.textContent()).trim(), "group/fast");
        assert.equal(await asked.getAttribute("title"), await tr(page, lang, "Edit routing group {name}", { name: "Fast lane" }));
        assert.equal(await look(asked), "underline dashed pointer");
        // the agent's own name opens nothing and stays plain
        assert.equal((await look(page.locator(".rt-src > b").first())).split(" ")[0], "none");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-${engine}-${lang}-${width}.png`) });
        await asked.click();
        await page.locator("#view-groups .rt-gedit").waitFor();
        assert.equal(await page.locator("#view-groups").isVisible(), true);
        assert.equal(await page.locator("#view-groups .rt-gedit input").first().inputValue(), "Fast lane");
        assert.deepEqual(errors, []);
      });
    }
  }
}
