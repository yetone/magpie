// Run with Node's test runner and Playwright on the module path; see README.md.
// NG_shiyu on X keeps one shared group on two computers, its models found
// by patterns, and one of the computers has a provider less. Opened there
// the group said it was changed, each time, with nothing changed: what it
// says of that provider's models (rules, off, fast) was dropped from the
// draft. It folds again as it was opened, a pattern only the gateway
// reads included; a change made there saves with all it says of the
// models away; and what is said of one goes with the pattern that took it.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = ["near/a", "near/b", "odd/oddly"].map((id) => ({ id, name: id.split("/")[1], providerName: id.split("/")[0], icon: "generic" }));
// as the gateway answers on the computer without "far": its models are no
// members, and what the group says of them is there. odd/oddly was listed
// after the groups were read: the patterns' answer brings it in
const group = () => ({
  id: "ours", name: "Ours", members: ["near/a", "near/b"], matched: ["near/a", "near/b"],
  match: ["near/*", "far/*", "re:odd/(?i)ODDLY"], placed: ["far/big", "near/a", "near/b", "far/small"],
  fast: ["far/big"], ultra: [], standard: [], off: ["far/small"], routing: "weight", weights: { "far/big": 5, "near/a": 2 }, caps: { "far/big": 3 },
  effortMaps: { "far/big": { low: "high" } }, review: "far/big", ready: true,
  rules: [{ use: "far/big", tokens: 50000 }, { use: "near/a", more: ["far/small"], images: true }, { use: "near/b", tokens: 9000 }],
  patterns: [{ pattern: "near/*", models: 2 }, { pattern: "far/*", models: 0 }, { pattern: "re:odd/(?i)ODDLY", models: 0 }],
  memberInfo: ["near/a", "near/b"].map((id) => ({ id, ready: true })),
});
const groups = () => ({ models, pools: [], groups: [group()] });
const words = {
  en: { edit: "Edit", save: "Save", remove: "Remove", unsaved: "Save or Cancel your changes first" },
  zh: { edit: "编辑", save: "保存", remove: "移除", unsaved: "有未保存的修改，请先保存或取消" },
};

function serve(lang, posts) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/patterns") {
      const has = { "near/*": ["near/a", "near/b"], "far/*": [], "re:odd/(?i)ODDLY": ["odd/oddly"] };
      const asked = JSON.parse(r.request().postData() || "{}").patterns || [];
      return json({ patterns: asked.filter((p) => has[p]).map((p) => ({ pattern: p, clean: p, models: has[p] })) });
    }
    if (url.pathname.startsWith("/api/groups/")) {
      if (url.pathname === "/api/groups/save") posts.push(JSON.parse(r.request().postData() || "{}"));
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    test(`${engine} ${lang}: a group whose pattern's provider isn't here is not changed by being opened`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 2000 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Ours" });
      await card.waitFor();
      const ed = page.locator(".rt-gedit"), pats = ed.locator(".rt-pats");
      let first = true;
      const odd = ed.locator(".fallback:not(.rt-pats) .fbrow", { hasText: "oddly" });
      const open = async () => {
        await card.locator("button", { hasText: w.edit }).click();
        // asked once over a list of models, the gateway's word on the
        // patterns is in once the model only it finds is drawn
        await (first ? odd : ed).waitFor();
        first = false;
      };
      const save = async () => {
        const n = posts.length;
        await ed.getByRole("button", { name: w.save, exact: true }).click();
        for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.equal(posts.length, n + 1, "one save");
        return posts[n];
      };

      // opened and folded, twice: nothing asks to be saved
      for (let i = 0; i < 2; i++) {
        await open();
        await ed.locator(".folds").click();
        await ed.waitFor({ state: "detached" });
      }
      assert.equal(await page.getByText(w.unsaved).count(), 0);
      assert.deepEqual(posts, []);

      // a change made here is that change alone
      await open();
      await ed.locator("input").first().fill("Ours two");
      await ed.locator(".folds").click();
      await page.getByText(w.unsaved).first().waitFor();
      const g = group(), sent = await save();
      assert.equal(sent.name, "Ours two");
      assert.deepEqual(sent.members, [], "a pattern's models are no members named");
      for (const k of ["weights", "caps", "effortMaps", "review", "fast", "off"]) assert.deepEqual(sent[k], g[k], k);
      assert.deepEqual(sent.rules.map((r) => [r.use, ...(r.more || [])]), [["far/big"], ["near/a", "far/small"], ["near/b"]]);

      // the pattern taken out, all that was said of its models goes too
      await open();
      await pats.locator(".fbrow", { has: page.locator("code", { hasText: /^far\/\*$/ }) }).getByRole("button", { name: w.remove, exact: true }).click();
      const less = await save();
      assert.deepEqual(less.match, ["near/*", "re:odd/(?i)ODDLY"]);
      assert.deepEqual([less.weights, less.caps, less.effortMaps, less.review, less.fast, less.off], [{ "near/a": 2 }, {}, {}, "", [], []]);
      assert.deepEqual(less.rules.map((r) => [r.use, ...(r.more || [])]), [["near/a"], ["near/b"]]);
      assert.deepEqual(errors, []);
    });
  }
}
