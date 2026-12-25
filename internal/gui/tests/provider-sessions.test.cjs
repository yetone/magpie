// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's Sessions at once (gakiclin1 on X: conversations held to a
// number on each account or key, as requests are): its editor has the
// field under Advanced, after Requests per minute, empty for no limit;
// Save posts the number typed, 0 when it is empty, and refuses one that
// isn't a whole number from 0 to 1000 before anything is posted. A
// signed-in account (Codex) opens on what it has and saves it with its
// picks. At the narrowest window the label stays on one line and the
// field keeps its placeholder readable. In English, Chinese, Japanese and
// German.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// the editor folds what few need under Advanced, this field among them:
// opened as a reader would, unless something set in it opened it already
const unfold = async (page) => {
  const adv = page.locator(".editor details.advanced");
  await adv.waitFor({ state: "attached" });
  if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
};
const openrouter = {
  id: "openrouter", name: "OpenRouter", icon: "generic", chat: "https://openrouter.ai/api/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "x/free", name: "Free", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", maxConcurrency: null,
};
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "", maxConcurrency: null, maxSessions: 4,
};

function serve(lang, posts) {
  const providers = { providers: [openrouter, codex], presets: [], excluded: [], gateway: { running: true, window: true } };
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

const words = {
  en: { label: "Sessions at once", bad: "Sessions at once: a whole number from 0 to 1000" },
  zh: { label: "同时会话数", bad: "同时会话数：0 到 1000 的整数" },
  ja: { label: "同時セッション数", bad: "同時セッション数：0〜1000 の整数" },
  de: { label: "Sitzungen gleichzeitig", bad: "Sitzungen gleichzeitig: eine ganze Zahl von 0 bis 1000" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "ja", "de"]) {
    const w = words[lang];
    const open = async (t, name, width = 900) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}-${width}-sessions.png`) });
        }
        await browser.close();
      });
      const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posts = [];
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: name }).click();
      await unfold(page);
      await page.locator(".editor input.max-sessions").waitFor();
      await page.waitForTimeout(300); // the editor drawn again as what it asked for comes in
      return { page, errors, posts };
    };
    const box = (page) => page.locator(".editor input.max-sessions");
    const saveName = async (page) => page.evaluate(() => t("Save"));
    const save = async (page, posts) => {
      const n = posts.length;
      await page.locator(".editor .bar").getByRole("button", { name: await saveName(page), exact: true }).click();
      for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
      return posts.at(-1);
    };

    test(`${engine} ${lang}: the field saves a whole number, 0 when empty, and refuses others`, async (t) => {
      const { page, errors, posts } = await open(t, "OpenRouter");
      const label = await box(page).evaluate((e) => e.closest(".editor").querySelector(`label[for="${e.id}"]`)?.textContent || e.parentElement.previousElementSibling?.textContent || "");
      assert.equal(label.trim(), w.label);
      assert.equal(await box(page).inputValue(), "");
      assert.equal(await box(page).getAttribute("placeholder"), await page.evaluate(() => t("No limit")));
      // after Requests per minute
      const order = await page.evaluate(() => {
        const c = document.querySelector(".editor input.rpm"), r = document.querySelector(".editor input.max-sessions");
        return !!(c.compareDocumentPosition(r) & Node.DOCUMENT_POSITION_FOLLOWING);
      });
      assert(order, "after Requests per minute");

      for (const bad of ["2.5", "1001"]) {
        await box(page).fill(bad);
        await page.locator(".editor .bar").getByRole("button", { name: await saveName(page), exact: true }).click();
        await page.locator(".editor .editor-error").waitFor();
        assert.equal(await page.locator(".editor .editor-error").textContent(), w.bad);
        assert.equal(await page.evaluate(() => document.activeElement?.classList.contains("max-sessions")), true, "the field is focused");
        assert.equal(posts.length, 0);
      }

      await box(page).fill("20");
      let saved = await save(page, posts);
      assert.equal(saved.action, "save");
      assert.equal(saved.body.id, "openrouter");
      assert.equal(saved.body.maxSessions, 20);
      assert.equal(saved.body.maxRPM, 0, "Requests per minute goes with it as before");
      assert.equal(saved.body.queueLimit, 0, "the queue goes with it as before");

      await page.locator(".row.provider", { hasText: "OpenRouter" }).click();
      await unfold(page);
      await box(page).fill("");
      saved = await save(page, posts);
      assert(Object.hasOwn(saved.body, "maxSessions"), "an empty field is saved as no limit, not left out");
      assert.equal(saved.body.maxSessions, 0);

      const missing = await page.evaluate(() => [
        "Sessions at once", "Sessions at once: a whole number from 0 to 1000",
        "How many conversations each key or account serves at once; a new one past them goes to the next account, or is turned away when none has room. One ends after 30 minutes idle; a request without a session holds a place as long. 0 or empty is no limit",
      ].flatMap((k) => ["zh", "zh-TW", "ja", "de", "ko"].filter((l) => !I18N[l][k]).map((l) => `${l}: ${k}`)));
      assert.deepEqual(missing, [], "every string has its translations");
      const stripes = await page.evaluate(() => [...document.querySelectorAll(".editor input.max-sessions, .editor input.max-sessions ~ *")].map((e) => getComputedStyle(e)).filter((s) => parseFloat(s.borderLeftWidth) > parseFloat(s.borderRightWidth) || (parseFloat(s.borderLeftWidth) > 0 && s.borderLeftColor !== s.borderRightColor)).length);
      assert.equal(stripes, 0, "no border stripes");
      assert.equal(await page.locator(".editor select").count(), 0, "no native select");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a signed-in account's limit opens as it is and is saved with its picks`, async (t) => {
      const { page, errors, posts } = await open(t, "Codex");
      assert.equal(await box(page).inputValue(), "4");
      await box(page).fill("12");
      const saved = await save(page, posts);
      assert.equal(saved.body.id, "codex");
      assert.equal(saved.body.maxSessions, 12);
      assert.deepEqual(saved.body.models, ["gpt-6"], "its picks go with it");
      assert.deepEqual(errors, []);
    });

    for (const width of [360, 440]) {
      test(`${engine} ${lang} ${width}px: the label is on one line, styled like Requests per minute, nothing runs off the page`, async (t) => {
        const { page, errors } = await open(t, "OpenRouter", width);
        const look = (e) => { const s = getComputedStyle(e); return { bg: s.backgroundColor, border: s.borderTopColor, radius: s.borderTopLeftRadius, height: s.height }; };
        assert.deepEqual(await box(page).evaluate(look), await page.locator(".editor input.rpm").evaluate(look), "styled as Requests per minute");
        const rpmLabel = page.locator(".editor label", { hasText: w.label });
        const ccLabel = page.locator(".editor label", { hasText: await page.evaluate(() => t("Requests per minute")) });
        const [h, one] = [await rpmLabel.evaluate((e) => e.getBoundingClientRect().height), await ccLabel.evaluate((e) => e.getBoundingClientRect().height)];
        assert(h <= one + 1, `the label takes ${h}px, Requests per minute's ${one}px`);
        const fit = await box(page).evaluate((e) => {
          const r = e.getBoundingClientRect();
          return { right: r.right, width: r.width, page: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth };
        });
        assert(fit.right <= fit.page + 0.5, `the field runs to ${fit.right}, the page is ${fit.page}`);
        assert(fit.width >= 80, `the field is ${fit.width}px`);
        assert(fit.scroll <= fit.page + 0.5, `the page scrolls sideways: ${fit.scroll} > ${fit.page}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
