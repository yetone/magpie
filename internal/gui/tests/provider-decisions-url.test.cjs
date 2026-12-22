// Run with Node's test runner and Playwright on the module path; see README.md.
// #5749 (shin4; IceCodeNew's reference): an OpenAI API key's provider
// has, under Advanced, "Decisions URL": where its Decisions API is asked,
// apart from its chat. Empty by default, its placeholder the chat address
// (where it is asked then), and Advanced stays folded. Typed and saved,
// it posts decisions as typed (trimmed; the server keeps it as a base);
// one saved so opens Advanced with it, and cleared posts "". The OpenAI
// preset's Add has the row too. A relay's provider (no takesDecisions)
// has no row, never asks for decisionsurl.js, and its Save sends no
// decisions, so the server keeps what it has. Every language, wide and
// narrow, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-luna", name: "gpt-6-luna", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…abc" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const openai = { ...base, id: "openai", name: "OpenAI", preset: "openai", chat: "https://api.openai.com/v1", takesDecisions: true };
const kept = { ...base, id: "openai-2", name: "OpenAI Work", preset: "openai", chat: "https://api.openai.com/v1", decisions: "https://dec.example/v1", takesDecisions: true };
const relay = { ...base, id: "relay", name: "My Relay", chat: "https://relay.example/v1" };

function serve(lang, posts, got) {
  const providers = {
    providers: [openai, kept, relay],
    presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.com/v1", added: true }],
    excluded: [], gateway: { running: true, window: true },
  };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    got.push(url.pathname);
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const strings = ["Decisions URL", "Where this key asks OpenAI's Decisions API. Empty, it goes where chat does."];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name, tag) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${tag}-decisions-url.png`), fullPage: true });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [], got = [];
        await page.route("**/*", serve(lang, posts, got));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || k])), [lang, [...strings, "Save"]]);
        if (name) await page.locator(`.row.provider[data-id="${name}"]`).click();
        else {
          await page.locator(".row.provider").first().waitFor();
          await page.evaluate(() => { adding = true; editing = { preset: "openai" }; draft = null; renderProviders(); });
        }
        await page.locator(".editor .bar").waitFor();
        return { page, errors, posts, got, w };
      };
      const adv = (page) => page.locator(".editor details.advanced");
      const unfold = async (page) => {
        await adv(page).waitFor({ state: "attached" });
        if (!(await adv(page).evaluate((d) => d.open))) await adv(page).locator(":scope > summary").click();
      };
      const box = (page) => page.locator(".editor input.decisions-url");
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };
      const fits = async (page) => {
        await box(page).scrollIntoViewIfNeeded();
        const r = await box(page).boundingBox();
        assert.ok(r.width > 60 && r.x >= 0 && r.x + r.width <= width, `the field fits: ${JSON.stringify(r)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
      };

      test(`${engine} ${lang} ${width}: an OpenAI key's Decisions URL sits under a folded Advanced, empty, and is saved as typed`, async (t) => {
        const { page, errors, posts, w } = await open(t, "openai", "set");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while it is empty");
        await unfold(page);
        await box(page).waitFor(); // decisionsurl.js is imported as the editor draws
        assert.equal(await adv(page).locator("input.decisions-url").count(), 1, "the row is under Advanced");
        assert.equal(await box(page).inputValue(), "", "empty by default: no address of magpie's stands for the user's");
        assert.equal(await box(page).getAttribute("placeholder"), "https://api.openai.com/v1", "its placeholder is where chat goes");
        assert.ok(await page.locator(".editor", { hasText: w[strings[0]] }).count() > 0, "its label");
        assert.ok(await page.locator(".editor", { hasText: w[strings[1]] }).count() > 0, "its note");
        assert.equal(await page.locator(".editor select").count(), 0, "no native select");
        await fits(page);
        await box(page).fill(" https://dec.example/v1/decisions ");
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "openai");
        assert.equal(saved.body.decisions, "https://dec.example/v1/decisions");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved with a Decisions URL opens Advanced with it, and cleared is saved empty`, async (t) => {
        const { page, errors, posts, w } = await open(t, "openai-2", "kept");
        assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with it set");
        await box(page).waitFor();
        assert.equal(await box(page).inputValue(), "https://dec.example/v1");
        await fits(page);
        await box(page).fill("");
        const saved = await save(page, posts, w);
        assert.equal(saved.body.id, "openai-2");
        assert.equal(saved.body.decisions, "", "cleared, it is asked where chat goes again");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: the OpenAI preset's Add has the row, empty`, async (t) => {
        const { page, errors } = await open(t, null, "add");
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded");
        await unfold(page);
        await box(page).waitFor();
        assert.equal(await box(page).inputValue(), "");
        await fits(page);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a relay's provider has no row, and its Save sends none`, async (t) => {
        const { page, errors, posts, got, w } = await open(t, "relay", "relay");
        await unfold(page);
        await page.waitForLoadState("networkidle");
        assert.equal(got.includes("/decisionsurl.js"), false, "the row's script is never asked for");
        assert.equal(await box(page).count(), 0);
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal("decisions" in saved.body, false, `a relay's Save sends no decisions: ${JSON.stringify(saved.body)}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
