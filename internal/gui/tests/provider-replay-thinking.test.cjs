// Run with Node's test runner and Playwright on the module path; see README.md.
// mx_albert (Discord): a model on their own server stopped thinking after its
// first tool call, and the switch that sends a conversation's thinking back
// (provider.ReplayReasoning) was in the command line only. Under Advanced,
// "Thinking" has a tick, off by default; ticked and saved, it posts
// replayReasoning: true, and one saved so opens with Advanced open and the
// tick on. Left alone, a Save sends none, so what the command line set stays.
// Only a provider with a Chat address shows it, as the address is typed or
// its API picked; a signed-in account has none. Every language, wide and
// narrow, both engines.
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
const local = { ...base, id: "local", name: "Local Qwen", chat: "http://192.168.1.9:8080/v1", replayReasoning: false, takesPassErrors: true };
const on = { ...base, id: "on", name: "Thinking Qwen", chat: "http://192.168.1.9:8081/v1", replayReasoning: true, takesPassErrors: true };
const claude = { ...base, id: "msgs", name: "Messages Relay", anthropic: "https://relay.example", replayReasoning: false, takesPassErrors: true };
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "",
};

function serve(lang, posts) {
  const providers = {
    providers: [local, on, claude, codex],
    presets: [],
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
  "Thinking", "Send earlier thinking back to the model",
  "For a model on your own server, such as Qwen on llama.cpp, that stops thinking after its first tool call. DeepSeek, and Kimi's own API, get it either way.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-replay-thinking.png`), fullPage: true });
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
      const box = (page) => page.locator(".editor .replay-thinking input");
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };

      test(`${engine} ${lang} ${width}: off by default, ticked and saved it is sent`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Local Qwen");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while it is as by default");
        await unfold(page);
        await box(page).waitFor();
        assert.equal(await box(page).isChecked(), false);
        assert.equal((await page.locator(".editor .replay-thinking").innerText()).trim(), w["Send earlier thinking back to the model"]);
        assert.equal(await page.evaluate(() => {
          let n = document.querySelector(".editor .replay-thinking").closest(".fld");
          while (n && !n.classList.contains("adv-head")) n = n.previousElementSibling;
          return n?.textContent === t("Models");
        }), true, "it sits under Models");
        const r = await page.locator(".editor .replay-thinking").boundingBox();
        assert.ok(r.x >= 0 && r.x + r.width <= width, `the row fits: ${JSON.stringify(r)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
        assert.equal(await page.evaluate(() => providerDirty()), false, "drawn and left alone, it leaves nothing to discard");
        await box(page).check();
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "local");
        assert.equal(saved.body.replayReasoning, true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved on opens Advanced ticked, and unticks`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Thinking Qwen");
        assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with it set");
        await box(page).waitFor();
        assert.equal(await box(page).isChecked(), true);
        await box(page).uncheck();
        assert.equal((await save(page, posts, w)).body.replayReasoning, false);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: left alone it isn't sent; no Chat address or an account has none`, async (t) => {
        {
          const { page, posts, w } = await open(t, "Local Qwen");
          await unfold(page);
          await box(page).waitFor();
          const saved = await save(page, posts, w);
          assert.equal("replayReasoning" in saved.body, false, `an untouched switch isn't sent: ${JSON.stringify(saved.body)}`);
        }
        {
          const { page, errors } = await open(t, "Messages Relay");
          await unfold(page);
          await box(page).waitFor({ state: "attached" });
          assert.equal(await box(page).isVisible(), false, "a Messages relay is sent no reasoning_content");
          await page.locator('.editor .base-apis [data-api="openai"]').click();
          await page.locator(".editor .base-url").fill("https://relay.example/v1");
          await box(page).waitFor();
          await page.locator(".editor .base-url").fill("");
          await box(page).waitFor({ state: "hidden" });
          assert.deepEqual(errors, []);
        }
        const { page } = await open(t, "Codex");
        await unfold(page);
        assert.equal(await page.locator(".editor .replay-thinking").count(), 0);
      });
    }
  }
}
