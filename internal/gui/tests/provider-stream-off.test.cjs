// Run with Node's test runner and Playwright on the module path; see README.md.
// Jacknam23118929 (X): a relay whose Gemini API answers generateContent
// and leaves streamGenerateContent hanging. Under Advanced, "Streaming"
// has a tick, on by default; off, every reply is asked whole and magpie
// streams it to the agent. Unticked and saved, it posts streamOff: true;
// one saved so opens with Advanced open and the tick off, and ticking it
// posts false. A Save before it is drawn sends none. A provider of a key
// has it, a signed-in account has none and its Save sends none. Every
// language, wide and narrow, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gemini-3-pro", name: "gemini-3-pro", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…agg" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const agg = { ...base, id: "agg", name: "Gemini Relay", gemini: "http://127.0.0.1:8317/v1beta", streamOff: false, streamOnly: false, takesPassErrors: true };
const kept = { ...base, id: "kept", name: "Whole Relay", gemini: "http://127.0.0.1:8318/v1beta", streamOff: true, streamOnly: false, takesPassErrors: true };
const only = { ...base, id: "only", name: "Stream Only Relay", chat: "http://127.0.0.1:8319/v1", streamOff: false, streamOnly: true, takesPassErrors: true };
const openai = { ...base, id: "openai", name: "OpenAI", preset: "openai", chat: "https://api.openai.example/v1", streamOff: false, streamOnly: false, takesPassErrors: true };
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "",
};

function serve(lang, posts) {
  const providers = {
    providers: [agg, kept, only, openai, codex],
    presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.example/v1", added: true }],
    excluded: [], gateway: { running: true, window: true },
  };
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

const strings = [
  "Streaming", "Default", "Stream only", "Whole replies only",
  "Stream only: non-streaming requests are asked streamed and gathered back into JSON. Whole replies only: every reply is asked whole and streamed to the agent.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-stream-off.png`), fullPage: true });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || k])), [lang, [...strings, "Save"]]);
        await page.locator(".row.provider", { hasText: name }).click();
        await page.locator(".editor .bar").waitFor();
        return { page, errors, posts, w };
      };
      const adv = (page) => page.locator(".editor details.advanced");
      const unfold = async (page) => {
        await adv(page).waitFor({ state: "attached" });
        if (!(await adv(page).evaluate((d) => d.open))) await adv(page).locator(":scope > summary").click();
      };
      const pick = (page) => page.locator(".editor .stream-mode");
      const choose = async (page, label) => {
        await pick(page).scrollIntoViewIfNeeded();
        await pick(page).click();
        await page.locator(".proto-menu.sess-menu").getByRole("menuitemradio", { name: label, exact: true }).click();
      };
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };

      test(`${engine} ${lang} ${width}: a provider of a key starts on Default and saves Stream only or Whole replies only`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Gemini Relay");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while it is as by default");
        await unfold(page);
        await pick(page).waitFor();
        assert.equal((await pick(page).innerText()).trim(), w.Default);
        await pick(page).scrollIntoViewIfNeeded();
        const r = await pick(page).boundingBox();
        assert.ok(r.x >= 0 && r.x + r.width <= width, `the menu button fits: ${JSON.stringify(r)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
        await choose(page, w["Whole replies only"]);
        assert.equal((await pick(page).innerText()).trim(), w["Whole replies only"]);
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "agg");
        assert.equal(saved.body.streamOff, true);
        assert.equal(saved.body.streamOnly, false);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: Whole replies only and Stream only open with Advanced open and switch cleanly`, async (t) => {
        {
          const { page, errors, posts, w } = await open(t, "Whole Relay");
          assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with streamOff set");
          await pick(page).waitFor();
          assert.equal((await pick(page).innerText()).trim(), w["Whole replies only"]);
          await choose(page, w["Stream only"]);
          assert.equal((await pick(page).innerText()).trim(), w["Stream only"]);
          const saved = await save(page, posts, w);
          assert.equal(saved.body.id, "kept");
          assert.equal(saved.body.streamOff, false);
          assert.equal(saved.body.streamOnly, true);
          assert.deepEqual(errors, []);
        }
        {
          const { page, errors, posts, w } = await open(t, "Stream Only Relay");
          assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with streamOnly set");
          await pick(page).waitFor();
          assert.equal((await pick(page).innerText()).trim(), w["Stream only"]);
          await choose(page, w.Default);
          assert.equal((await pick(page).innerText()).trim(), w.Default);
          const saved = await save(page, posts, w);
          assert.equal(saved.body.id, "only");
          assert.equal(saved.body.streamOff, false);
          assert.equal(saved.body.streamOnly, false);
          assert.deepEqual(errors, []);
        }
      });

      test(`${engine} ${lang} ${width}: a preset of a key has it and keeps it as it was, a sign-in's has none and sends none`, async (t) => {
        {
          const { page, errors, posts, w } = await open(t, "OpenAI");
          await unfold(page);
          await pick(page).waitFor();
          // drawn and left alone, it leaves nothing to discard
          assert.equal(await page.evaluate(() => providerDirty()), false, "an untouched editor is not changed by its Streaming row");
          const saved = await save(page, posts, w);
          assert.equal(saved.action, "save");
          assert.equal(saved.body.streamOff ?? false, false, `a preset's Save keeps it as it was: ${JSON.stringify(saved.body)}`);
          assert.equal(saved.body.streamOnly ?? false, false, `a preset's Save keeps streamOnly as it was: ${JSON.stringify(saved.body)}`);
          assert.deepEqual(errors, []);
        }
        const { page, errors, posts, w } = await open(t, "Codex");
        await unfold(page);
        assert.equal(await pick(page).count(), 0);
        const saved = await save(page, posts, w);
        if (saved) {
          assert.equal("streamOff" in saved.body, false, `a sign-in's Save sends no streamOff: ${JSON.stringify(saved.body)}`);
          assert.equal("streamOnly" in saved.body, false, `a sign-in's Save sends no streamOnly: ${JSON.stringify(saved.body)}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
