// Run with Node's test runner and Playwright on the module path; see README.md.
// canlee886 on X: a group opened in the gallery didn't say which model
// tells a turn's intent; only its page on usemagpie.ai did, or the group
// once imported. The group's view now says it beside its routing, as a
// member is said: the shared one → what importing makes it here, magpie's
// pick in place of one this magpie can't ask said so. A click picks
// another before Import, the stage playing on as it was, and Import's
// preview and the import itself take that pick (use.classifier). A group
// that needs none says none. At 1024px and 420px, in every language,
// Chromium and WebKit; MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "a/x", name: "x", providerName: "A", icon: "generic" },
];
const deciders = [{ id: "typesafe/jev", name: "Jev", providerName: "TypeSafe", icon: "generic" }];
const words = {
  en: { by: "Intent told by", picked: "picked by magpie" },
  zh: { by: "意图判断模型", picked: "由 magpie 挑选" },
  "zh-TW": { by: "意圖判斷模型", picked: "由 magpie 挑選" },
  ja: { by: "インテント判定", picked: "magpie が選択" },
  de: { by: "Absicht bestimmt durch", picked: "von magpie gewählt" },
  ko: { by: "의도 판단 모델", picked: "magpie가 고름" },
};
const card = (id, title, more) => ({ id, url: `https://usemagpie.ai/g/${id}`, title, author: "ann", version: 1, members: ["a/m", "a/x"], routing: "order", likes: 0, here: 2, ...more });
const RULES = [{ use: "a/m", intent: "A quick question." }, { use: "a/x", intent: "Hard work." }];
const SMART = { magpie: "routing-group", version: 1, group: { id: "smart", name: "Smart", members: ["a/m", "a/x"], routing: "order", classifier: "offp/judge", rules: RULES } };
const PLAIN = { magpie: "routing-group", version: 1, group: { id: "plain", name: "Plain", members: ["a/m", "a/x"], routing: "order" } };
const members = [{ shared: "a/m", here: "a/m", served: true }, { shared: "a/x", here: "a/x", served: true }];

function serve(lang, posts) {
  const groups = () => ({ models, pools: [], deciders, found: true, links: {}, from: {}, groups: [{ id: "mine", name: "Mine", members: ["a/m"], ready: true, memberInfo: [{ id: "a/m", ready: true }] }] });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/community") return json({ groups: [card("g1", "Smart", { rules: 2 }), card("g2", "Plain")], more: false });
    if (url.pathname === "/api/groups/preview") {
      // provider.PlanImport: offp/judge can't be asked here, so magpie
      // picks a/m unless use.classifier names the user's own
      const b = body(), use = b.use || {};
      posts.push(["preview", b.source, use]);
      if (b.source === "g2") return json({ text: "", source: "g2", into: "", shared: PLAIN, plan: { name: "Plain", routing: "order", members } });
      const mine = "classifier" in use, classifier = mine ? use.classifier : "a/m";
      return json({ text: "", source: "g1", into: "", shared: SMART,
        plan: { name: "Smart", routing: "order", members, rules: 2, dropped: classifier ? 0 : 2, classifier, classifierShared: "offp/judge", classifierPicked: !mine, asks: true } });
    }
    if (url.pathname === "/api/groups/import") {
      posts.push(["import", body().source, body().use || {}]);
      return json({ ...groups(), imported: { id: "smart", name: "Smart" } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1024, 420]) {
    for (const lang of langs) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: a gallery group says its intent model as importing makes it, and a pick goes along to Import`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-classifier-${engine}-${lang}-${width}.png`) }).catch(() => {});
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator(".rt-groups > .rt-group").first().waitFor();
        await page.locator(".rt-togallery").click();
        const view = page.locator("#view-gallery");

        // a group that needs no classifier says none
        await view.locator(".rt-gal-card[data-id=g2]").click();
        await view.locator(".rt-gal-detail .rt-gal-models .rt-gimp-m .to").nth(1).waitFor({ state: "attached" });
        assert.equal(await view.locator(".rt-gal-how .rt-gimp-cls").count(), 0, "a group without rules by intent says a classifier");
        await page.keyboard.press("Escape");

        await view.locator(".rt-gal-card[data-id=g1]").click();
        const how = view.locator(".rt-gal-how"), row = how.locator(".rt-gimp-cls"), pick = row.locator(".rt-gimp-pick");
        await row.waitFor();
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await view.locator(".rt-gal-detail").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-classifier-group-${engine}-${lang}-${width}.png`) });
        }
        assert.equal((await how.locator("dt").last().textContent()).trim(), w.by);
        assert.equal((await row.locator(".from").textContent()).trim(), "offp/judge");
        assert.equal((await pick.textContent()).trim(), "m · A");
        assert.equal((await row.locator(".note").textContent()).trim(), w.picked);
        // Compare the label's first line with the models even when the note wraps.
        // The picker's padding used to put both models 3px below the label.
        const dt = await how.locator("dt").last().evaluate((d) => { const r = document.createRange(); r.selectNodeContents(d); const b = r.getClientRects()[0]; return { y: b.y, height: b.height }; });
        const [pb, fb] = [await pick.boundingBox(), await row.locator(".from").boundingBox()];
        for (const b of [pb, fb]) {
          const offset = b.y + b.height / 2 - (dt.y + dt.height / 2);
          assert(Math.abs(offset) <= 2, `the intent model is ${offset}px off its label`);
        }
        // the model here is read whole, not cut to a letter
        assert(await pick.locator("span").evaluate((s) => s.scrollWidth <= s.clientWidth), "the model here is cut short");
        for (const e of [row, pick, row.locator(".note")]) {
          const b = await e.boundingBox();
          assert(b && b.x >= 0 && b.x + b.width <= width, "off the window");
        }

        // another, from the classifier picker: the plan asked again with
        // it, the stage left playing
        await page.evaluate(() => { window.stage = document.querySelector("#view-gallery .rt-gf"); });
        await pick.click();
        await page.locator("#pop #list li", { hasText: "Jev" }).first().click();
        await page.waitForFunction(() => document.querySelector(".rt-gal-how .rt-gimp-pick")?.textContent.trim() === "Jev · TypeSafe");
        assert.deepEqual(posts.at(-1), ["preview", "g1", { classifier: "typesafe/jev" }]);
        assert.equal(await row.locator(".note").count(), 0, "said picked by magpie after the user's pick");
        assert(await page.evaluate(() => !!window.stage && window.stage === document.querySelector("#view-gallery .rt-gf")), "the stage started over");

        // Import's preview and the import take it along
        await view.locator(".rt-gal-import").click();
        const cls = page.locator(".rt-gimport .rt-gimp-cls .rt-gimp-pick");
        await cls.waitFor();
        assert.deepEqual(posts.at(-1), ["preview", "g1", { classifier: "typesafe/jev" }]);
        assert.equal((await cls.textContent()).trim(), "Jev · TypeSafe");
        await page.locator(".rt-gimport-go").click();
        await page.locator(".rt-gimport-done").waitFor();
        assert.deepEqual(posts.at(-1), ["import", "g1", { classifier: "typesafe/jev" }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
