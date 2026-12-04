// Run with Node's test runner and Playwright on the module path; see README.md.
// An X user: a group from the gallery sent its rules to
// opencode-go/deepseek-v4.1-flash, which their magpie hadn't, while it had
// DeepSeek V4, and the import left the member and its rules out. The
// preview now sends such a member to the nearest model of its family here
// (provider.WithNear), said picked by magpie; a click picks any of the
// user's models from the app's picker, or leaves it out, and Import posts
// that pick. At 420px, in every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "ds/deepseek-v4-pro", name: "deepseek-v4-pro", providerName: "DeepSeek", icon: "generic" },
  { id: "ds/deepseek-v4-flash", name: "deepseek-v4-flash", providerName: "DeepSeek", icon: "generic" },
  { id: "a/x", name: "x", providerName: "A", icon: "generic" },
];
const words = {
  en: { picked: "picked by magpie", none: "Left out" },
  zh: { picked: "由 magpie 挑选", none: "不加入" },
  "zh-TW": { picked: "由 magpie 挑選", none: "不加入" },
  ja: { picked: "magpie が選択", none: "含めない" },
  de: { picked: "von magpie gewählt", none: "Weggelassen" },
};
const MISSING = "opencode-go/deepseek-v4.1-flash", NEAR = "ds/deepseek-v4-flash";
const RULES = [{ use: MISSING, tokens: 1000 }, { use: MISSING, tokens: 2000 }, { use: "a/x", tokens: 9000 }];
const SHARED = { magpie: "routing-group", version: 1, group: { id: "cheap", name: "Cheap", members: [MISSING, "a/x"], routing: "order", rules: RULES } };

function serve(lang, posts) {
  const groups = () => ({ models, pools: [], found: true, groups: [{ id: "mine", name: "Mine", members: ["a/x"], ready: true, memberInfo: [{ id: "a/x", ready: true }] }] });
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  // provider.WithNear then PlanImport: the missing member goes to the
  // nearest unless use names it ("" leaves it out, with its two rules)
  const hereOf = (use) => (MISSING in use ? use[MISSING] : NEAR);
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/preview") {
      const use = body().use || {};
      posts.push(["preview", use]);
      const here = hereOf(use);
      return json({ text: JSON.stringify(SHARED), source: null, into: "", shared: SHARED,
        plan: { name: "Cheap", members: [{ shared: MISSING, here, near: NEAR }, { shared: "a/x", here: "a/x" }], rules: 3, dropped: here ? 0 : 2 } });
    }
    if (url.pathname === "/api/groups/import") {
      const use = body().use || {};
      posts.push(["import", use]);
      return json({ ...groups(), imported: { id: "cheap", name: "Cheap", other: [MISSING + " → " + hereOf(use)], rules: 3 } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a shared member none of whose model is here goes to the nearest, or the user's pick, or none`, async () => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      try {
        const page = await (await browser.newContext({ viewport: { width: 420, height: 1400 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator(".rt-groups > .rt-group").first().waitFor();
        await page.waitForTimeout(500);
        const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
        await page.locator(".rt-gimportbtn").click();
        await page.locator(".rt-gimport-text").fill(JSON.stringify(SHARED));
        await page.locator(".rt-gimport-go").click();
        const row = page.locator(`.rt-gimp-m[data-shared="${MISSING}"]`), pick = row.locator(".rt-gimp-pick");
        await row.waitFor();
        assert.deepEqual(posts.splice(0).map((p) => p[1]), [{}]);
        const label = (id) => page.evaluate((id) => document.querySelector(`.rt-gimp-m[data-shared="${id}"] .rt-gimp-pick`)?.textContent.trim(), MISSING);
        assert.match(await label(), /deepseek-v4-flash/);
        assert.equal((await row.locator(".note").textContent()).trim(), w.picked);
        assert.equal(await page.locator(".rt-gimport-note").count(), 0, "a rule said left out");
        for (const e of [row, pick, row.locator(".note"), page.locator(".rt-gimport-go")]) {
          const b = await e.boundingBox();
          assert(b && b.x >= 0 && b.x + b.width <= 420, "off the window");
        }
        // the one exactly here is as before: no note, no picker of all
        assert.equal(await page.locator('.rt-gimp-m[data-shared="a/x"] .note').count(), 0);

        // the user's own, from the app's picker (never a <select>)
        assert.equal(await page.locator(".rt-gimport select").count(), 0);
        await pick.click();
        await page.locator("#pop #list li", { hasText: "deepseek-v4-pro" }).first().click();
        await page.waitForFunction(() => /deepseek-v4-pro/.test(document.querySelector(".rt-gimp-m .rt-gimp-pick")?.textContent));
        assert.deepEqual(posts.at(-1), ["preview", { [MISSING]: "ds/deepseek-v4-pro" }]);
        assert.equal(await row.locator(".note").count(), 0, "said picked by magpie after the user's pick");

        // none: the member and its two rules are said to go
        await pick.click();
        await page.locator("#pop #list li.reset").first().click();
        await page.waitForFunction((none) => document.querySelector(".rt-gimp-m .rt-gimp-pick")?.textContent.trim() === none, w.none);
        assert.deepEqual(posts.at(-1), ["preview", { [MISSING]: "" }]);
        assert(await row.evaluate((e) => e.classList.contains("out")));
        const notes = await page.locator(".rt-gimport .rt-gimport-note").allTextContents();
        assert(notes.includes(await say("1 model left out: not in your magpie")), notes.join(" | "));

        // and to the nearest again, which Import posts
        await pick.click();
        await page.locator("#pop #list li", { hasText: "deepseek-v4-flash" }).first().click();
        await page.waitForFunction(() => /deepseek-v4-flash/.test(document.querySelector(".rt-gimp-m .rt-gimp-pick")?.textContent));
        assert.equal(posts.filter((p) => p[0] === "import").length, 0, "imported before Import was pressed");
        await page.locator(".rt-gimport-go").click();
        await page.locator(".rt-gimport-done").waitFor();
        assert.deepEqual(posts.at(-1), ["import", { [MISSING]: NEAR }]);
        const done = await page.locator(".rt-gimport .rt-gimport-note").allTextContents();
        assert(done.includes(await say("Sent to another of your models: {models}", { models: MISSING + " → " + NEAR })), done.join(" | "));
        if (lang !== "en") {
          const keys = ["picked by magpie", "Left out", "Leave out", "Not in your magpie", "Sent to another of your models: {models}"];
          const missing = await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l][k]), [lang, keys]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.deepEqual(errors, []);
      } finally {
        await browser.close();
      }
    });
  }
}
