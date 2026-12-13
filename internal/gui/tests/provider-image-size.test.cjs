// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's editor sets the size its requests' images are fitted to
// (loved0ln on X: a relay strict about a request's bytes), under
// Advanced, beside Images per request: folded on a provider with nothing
// advanced set and Full size picked, open on one with a size, which shows
// picked. A pick is sent with the Save as imageSide, 0 for full size, and
// an editor opened and saved as it was sends what was set. A size set by
// hand from the CLI shows as its own. A subscription's editor has it too.
// In every language, at 900px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-1", name: "Model 1", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", maxConcurrency: null,
};
const plain = { ...base, id: "plain", name: "Plain", chat: "https://plain.example.com/v1" };
const sized = { ...base, id: "sized", name: "Sized", chat: "https://sized.example.com/v1", imageSide: 768 };
const byHand = { ...base, id: "byhand", name: "ByHand", chat: "https://byhand.example.com/v1", imageSide: 1500 };
const codex = {
  ...base, id: "codex", name: "Codex", icon: "codex-color", chat: "", key: undefined,
  models: [{ id: "gpt-6", name: "GPT-6", on: true }],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
};

function serve(lang, posts) {
  const providers = { providers: [plain, sized, byHand, codex], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [900, 420]) {
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: name }).first().click();
        await page.locator(".editor details.advanced .segs.image-side").waitFor({ state: "attached" });
        const words = await page.evaluate((l) => Object.fromEntries(["Image size", "Full size", "{n} px", "Save"].map((k) => [k, l === "en" ? k : I18N[l][k]])), lang);
        for (const [k, v] of Object.entries(words)) assert(v && (lang === "en" || k === "{n} px" || v !== k), `${lang} has ${k}`);
        return { page, errors, posts, words };
      };
      const fold = (page) => page.locator(".editor details.advanced");
      const seg = (page) => fold(page).locator(".segs.image-side");
      const picked = (page) => seg(page).locator(".opt.on").textContent();
      const px = (words, n) => words["{n} px"].replace("{n}", n);
      const save = (page, words) => page.locator(".editor .bar").getByRole("button", { name: words.Save, exact: true }).click();
      const saved = async (page, posts) => {
        await page.waitForFunction(() => !document.querySelector(".segs.image-side"));
        return posts.find((p) => p.action === "save")?.body;
      };

      test(`${engine} ${lang} ${width}px: a provider's image size is picked under Advanced, full size by default`, async (t) => {
        const { page, errors, posts, words } = await open(t, "Plain");
        assert.equal(await fold(page).evaluate((d) => d.open), false, "nothing set: Advanced stays folded");
        assert.equal(await seg(page).isVisible(), false);
        await fold(page).locator(":scope > summary").click();
        assert.equal(await page.locator(".editor").getByText(words["Image size"], { exact: true }).count(), 1, "labelled");
        assert.equal(await picked(page), words["Full size"]);
        assert.deepEqual(await seg(page).locator(".opt").allTextContents(), [words["Full size"], px(words, 2048), px(words, 1024), px(words, 768)]);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing runs off the side");
        await seg(page).getByRole("button", { name: px(words, 1024), exact: true }).click();
        assert.equal(await picked(page), px(words, 1024));
        await save(page, words);
        assert.equal((await saved(page, posts))?.imageSide, 1024);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a size set opens Advanced, shows picked, and full size clears it`, async (t) => {
        const { page, errors, posts, words } = await open(t, "Sized");
        assert.equal(await fold(page).evaluate((d) => d.open), true, "a size set opens Advanced");
        assert.equal(await picked(page), px(words, 768));
        await seg(page).getByRole("button", { name: words["Full size"], exact: true }).click();
        await save(page, words);
        assert.equal((await saved(page, posts))?.imageSide, 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a size set by hand shows as its own and saves as it was`, async (t) => {
        const { page, errors, posts, words } = await open(t, "ByHand");
        assert.equal(await picked(page), px(words, 1500));
        await save(page, words);
        assert.equal((await saved(page, posts))?.imageSide, 1500);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a subscription's editor sets the image size too`, async (t) => {
        const { page, errors, posts, words } = await open(t, "Codex");
        await fold(page).locator(":scope > summary").click();
        await seg(page).getByRole("button", { name: px(words, 2048), exact: true }).click();
        await save(page, words);
        assert.equal((await saved(page, posts))?.imageSide, 2048);
        assert.deepEqual(errors, []);
      });
    }
  }
}
