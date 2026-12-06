// Run with Node's test runner and Playwright on the module path; see README.md.
// kawa_tsura on X: a group from the gallery named a classifier this magpie
// couldn't ask, the import had no way to change it, and it failed with
// "magpie knows no model ... to classify with". The preview now shows the
// classifier as importing makes it (magpie's pick in place of the shared
// one, said so), a click picks another or none, and Import posts that
// pick (use.classifier). At 420px, in every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "a/x", name: "x", providerName: "A", icon: "generic" },
];
const deciders = [{ id: "typesafe/jev", name: "Jev", providerName: "TypeSafe", icon: "generic" }];
const words = {
  en: { by: "Intent told by", picked: "picked by magpie", none: "Left out" },
  zh: { by: "意图判断模型", picked: "由 magpie 挑选", none: "不加入" },
  "zh-TW": { by: "意圖判斷模型", picked: "由 magpie 挑選", none: "不加入" },
  ja: { by: "インテント判定", picked: "magpie が選択", none: "含めない" },
  de: { by: "Absicht bestimmt durch", picked: "von magpie gewählt", none: "Weggelassen" },
};
const RULES = [{ use: "a/m", intent: "a quick question" }, { use: "a/x", intent: "hard work" }];
const SHARED = { magpie: "routing-group", version: 1, group: { id: "smart", name: "Smart", members: ["a/m", "a/x"], routing: "order", classifier: "offp/judge", rules: RULES } };

function serve(lang, posts) {
  const groups = () => ({ models, pools: [], deciders, found: true, groups: [{ id: "mine", name: "Mine", members: ["a/m"], ready: true, memberInfo: [{ id: "a/m", ready: true }] }] });
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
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
      // provider.PlanImport: offp/judge can't be asked here, so magpie
      // picks a/m unless use.classifier names the user's own ("" none,
      // and the two rules by intent go with it)
      const b = body(), use = b.use || {};
      posts.push(["preview", use]);
      const mine = "classifier" in use;
      const classifier = mine ? use.classifier : "a/m";
      return json({ text: JSON.stringify(SHARED), source: null, into: "", shared: SHARED,
        plan: { name: "Smart", members: [{ shared: "a/m", here: "a/m" }, { shared: "a/x", here: "a/x" }], rules: 2, dropped: classifier ? 0 : 2,
          classifier, classifierShared: "offp/judge", classifierPicked: !mine, asks: true } });
    }
    if (url.pathname === "/api/groups/import") {
      posts.push(["import", body().use || {}]);
      return json({ ...groups(), imported: { id: "smart", name: "Smart" } });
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
    test(`${engine} ${lang}: an imported group's classifier is magpie's pick in place of one it can't ask, or the user's`, async () => {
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
        await page.locator(".rt-gimportbtn").click();
        await page.locator(".rt-gimport-text").fill(JSON.stringify(SHARED));
        await page.locator(".rt-gimport-go").click();
        const row = page.locator(".rt-gimp-cls"), pick = row.locator(".rt-gimp-pick");
        await row.waitFor();
        assert.equal((await page.locator(".rt-gimp-sub").textContent()).trim(), w.by);
        assert.equal((await row.locator(".from").textContent()).trim(), "offp/judge");
        assert.equal((await pick.textContent()).trim(), "m · A");
        assert.equal((await row.locator(".note").textContent()).trim(), w.picked);
        for (const e of [row, pick, row.locator(".note"), page.locator(".rt-gimport-go")]) {
          const b = await e.boundingBox();
          assert(b && b.x >= 0 && b.x + b.width <= 420, "off the window");
        }
        assert.equal(await page.locator(".rt-gimport-note").count(), 0, "a rule said left out");

        // the user's own: Jev, from the classifier picker
        await pick.click();
        await page.locator("#pop #list li", { hasText: "Jev" }).first().click();
        await page.waitForFunction(() => document.querySelector(".rt-gimp-cls .rt-gimp-pick")?.textContent.trim() === "Jev · TypeSafe");
        assert.deepEqual(posts.at(-1), ["preview", { classifier: "typesafe/jev" }]);
        assert.equal(await row.locator(".note").count(), 0, "said picked by magpie after the user's pick");

        // none: the rules by intent are said to go
        await pick.click();
        await page.locator("#pop #list li.reset").first().click();
        await page.waitForFunction((none) => document.querySelector(".rt-gimp-cls .rt-gimp-pick")?.textContent.trim() === none, w.none);
        assert.deepEqual(posts.at(-1), ["preview", { classifier: "" }]);
        assert.equal(await page.locator(".rt-gimport-note").count(), 1);
        assert(await row.evaluate((e) => e.classList.contains("out")));

        // and back to Jev, which Import posts
        await pick.click();
        await page.locator("#pop #list li", { hasText: "Jev" }).first().click();
        await page.waitForFunction(() => document.querySelector(".rt-gimp-cls .rt-gimp-pick")?.textContent.trim() === "Jev · TypeSafe");
        assert.equal(posts.filter((p) => p[0] === "import").length, 0, "imported before Import was pressed");
        await page.locator(".rt-gimport-go").click();
        await page.locator(".rt-gimport-done").waitFor();
        assert.deepEqual(posts.at(-1), ["import", { classifier: "typesafe/jev" }]);
        if (lang !== "en") {
          const keys = ["Intent told by", "picked by magpie", "Left out", "Leave out", "routing group"];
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
