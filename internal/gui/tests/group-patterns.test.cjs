// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's models may be found by patterns (#766). The card says each
// pattern with how many models it matches, and one matching nothing says so.
// In the editor the matched models follow those named, marked "by pattern",
// with an off switch and no Remove; a pattern is added and removed in its
// own box, its models coming and going with it. Saved, the group sends the
// models it names and its patterns, never what they matched, and the
// order of them all (placed). In English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "or/a:free", name: "a:free", providerName: "OpenRouter", icon: "generic" },
  { id: "or/b", name: "b", providerName: "OpenRouter", icon: "generic" },
  { id: "or/c:free", name: "c:free", providerName: "OpenRouter", icon: "generic" },
  { id: "zen/d-free", name: "d-free", providerName: "Zen", icon: "generic" },
  { id: "an/claude-opus-5-5", name: "claude-opus-5-5", providerName: "Anthropic", icon: "generic" },
];
const members = ["an/claude-opus-5-5", "or/a:free", "or/c:free"];
const groups = () => ({
  models, pools: [],
  groups: [{ id: "free", name: "Free", members, match: ["or/*:free", "nope/*", "b*"], matched: ["or/a:free", "or/c:free"], fast: [], off: [], routing: "order", ready: true,
    patterns: [{ pattern: "or/*:free", models: 2 }, { pattern: "nope/*", models: 0 }, { pattern: "b*", models: 0, meant: "*/b*" }],
    memberInfo: members.map((id) => ({ id, ready: true })) }],
});

const words = {
  en: { edit: "Edit", save: "Save", add: "Add pattern", remove: "Remove", two: "or/*:free · 2 models", none: "nope/* · matches nothing now", by: "by pattern", one: "1 model", meant: (a, b) => `Patterns match the whole provider/model id, so ${a} matched nothing; added as ${b}` },
  zh: { edit: "编辑", save: "保存", add: "添加模式", remove: "移除", two: "or/*:free · 2 个模型", none: "nope/* · 目前没有匹配的模型", by: "按模式匹配", one: "1 个模型", meant: (a, b) => `模式匹配的是完整的 provider/model ID，所以 ${a} 没有匹配到任何模型；已按 ${b} 添加` },
};
// what the gateway makes of a pattern typed (groups/patterns, as Go reads
// it): Go's syntax JS refuses ((?i) past the start) or reads otherwise
// ([[:alpha:]]), an id after magpie/, and one JS takes but Go refuses
// (\1 with no group, an octal escape to JS). Any other gets no word,
// and the editor's own reading stands.
const said = {
  "re:or/(?i)B": { clean: "re:or/(?i)B", models: ["or/b"] },
  "re:or/[[:alpha:]]": { clean: "re:or/[[:alpha:]]", models: ["or/b"] },
  "magpie/or/b*": { clean: "or/b*", models: ["or/b"] },
  "re:or/b\\1": { refused: "regexp", error: "reference to undefined group number 1", models: [] },
  // one that matches no whole provider/model id, with the one its writer
  // most likely meant (provider.PatternMeant: justforlxz on X)
  "b*": { clean: "b*", models: [], meant: "*/b*", meantModels: ["or/b"] },
  "re:^b": { clean: "re:^b", models: [], meant: "re:.*/b.*", meantModels: ["or/b"] },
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
      const asked = JSON.parse(r.request().postData() || "{}").patterns || [];
      return json({ patterns: asked.filter((p) => said[p]).map((p) => ({ pattern: p, ...said[p] })) });
    }
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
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
    test(`${engine} ${lang}: a group finds models by patterns`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 2000 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");
      const card = page.locator(".rt-group", { hasText: "Free" });
      await card.waitFor();
      const pats = (await card.locator(".mem.pat").allTextContents()).map((x) => x.trim());
      assert.deepEqual(pats, [w.two, w.none, w.none.replace("nope/*", "b*")], "each pattern with its count");
      assert.equal(await card.locator(".mem.pat.none").count(), 2, "those matching nothing stand out");

      await card.locator("button", { hasText: w.edit }).click();
      const ed = page.locator(".rt-gedit");
      const names = () => ed.locator(".fallback:not(.rt-pats) .fbrow .n > span:first-child").allTextContents();
      const row = (name) => ed.locator(".fallback:not(.rt-pats) .fbrow", { has: page.locator(".n > span:first-child", { hasText: new RegExp("^" + name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$") }) });
      await row("a:free").waitFor();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free"]);
      assert((await row("a:free").textContent()).includes(w.by), "a matched model says so");
      assert.equal(await row("a:free").locator("button", { hasText: w.remove }).count(), 0, "a matched model has no Remove");
      assert.equal(await row("a:free").locator("button.rt-mon").count(), 1, "but can be switched off");
      assert.equal(await row("claude-opus-5-5").locator("button", { hasText: w.remove }).count(), 1);

      const pbox = ed.locator(".rt-pats");
      const exact = (p) => new RegExp("^" + p.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
      const patRow = (p) => pbox.locator(".fbrow", { has: page.locator("code", { hasText: exact(p) }) });
      assert.equal(await pbox.locator(".fbrow").count(), 3);
      // a saved one that matches nothing offers the one meant, in its
      // place at a click
      await patRow("b*").locator("button", { hasText: "*/b*" }).click();
      await patRow("*/b*").locator("small", { hasText: w.one }).waitFor();
      assert.equal(await patRow("b*").count(), 0);
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "b", "c:free"]);
      await patRow("*/b*").locator("button", { hasText: w.remove }).click();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free"]);
      assert.equal(await pbox.locator(".fbrow").count(), 2);
      // one typed that matches nothing is added as the one meant, and
      // the status line says so
      await pbox.locator("input").fill("re:^b");
      await pbox.locator("button", { hasText: w.add }).click();
      await patRow("re:.*/b.*").locator("small", { hasText: w.one }).waitFor();
      assert.equal(await patRow("re:^b").count(), 0, "kept as meant");
      await page.getByText(w.meant("re:^b", "re:.*/b.*")).first().waitFor();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "b", "c:free"]);
      await patRow("re:.*/b.*").locator("button", { hasText: w.remove }).click();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free"]);
      // a pattern added brings its models, after those already in
      await pbox.locator("input").fill("*-free");
      await pbox.locator("button", { hasText: w.add }).click();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free", "d-free"]);
      // a re: pattern matches in any case, as a glob does, and (?-i) makes
      // case matter (provider.compilePattern; usrname1833 on Discord)
      await pbox.locator("input").fill("re:(?-i)OR/B");
      await pbox.locator("button", { hasText: w.add }).click();
      assert.equal(await pbox.locator(".fbrow.none", { hasText: "re:(?-i)OR/B" }).count(), 1, "(?-i) keeps case");
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free", "d-free"]);
      await pbox.locator("input").fill("re:OR/B");
      await pbox.locator("button", { hasText: w.add }).click();
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "b", "c:free", "d-free"], "re: in any case, in the catalog's order");
      for (const p of ["re:OR/B", "re:(?-i)OR/B"]) {
        await pbox.locator(".fbrow", { has: page.locator("code", { hasText: new RegExp("^" + p.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$") }) }).locator("button", { hasText: w.remove }).click();
      }
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free", "d-free"]);
      // the gateway's reading stands over the editor's own: Go's syntax
      // matches what the saved group will route to, kept as it keeps it
      for (const p of ["re:or/(?i)B", "re:or/[[:alpha:]]", "magpie/or/b*"]) {
        await pbox.locator("input").fill(p);
        await pbox.locator("button", { hasText: w.add }).click();
        const prow = pbox.locator(".fbrow", { has: page.locator("code", { hasText: exact(said[p].clean) }) });
        await prow.locator("small", { hasText: w.one }).waitFor();
        assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "b", "c:free", "d-free"], p);
        assert.equal(await pbox.locator("input").inputValue(), "", p);
        await prow.locator("button", { hasText: w.remove }).click();
        assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free", "d-free"], p);
      }
      // one the editor read but the gateway refuses is taken back, and
      // what was typed is back in the box
      await pbox.locator("input").fill("re:or/b\\1");
      await pbox.locator("button", { hasText: w.add }).click();
      await page.waitForFunction(() => document.querySelector(".rt-pats input").value === "re:or/b\\1");
      assert.equal(await pbox.locator(".fbrow", { has: page.locator("code", { hasText: "or/b\\1" }) }).count(), 0, "refused, not kept");
      assert.equal(await pbox.locator(".fbrow").count(), 3);
      assert.deepEqual(await names(), ["claude-opus-5-5", "a:free", "c:free", "d-free"]);
      await pbox.locator("input").fill("");
      // one that is no pattern is refused, the box keeping it
      await pbox.locator("input").fill("or/b");
      await pbox.locator("button", { hasText: w.add }).click();
      assert.equal(await pbox.locator(".fbrow").count(), 3);
      assert.equal(await pbox.locator("input").inputValue(), "or/b");
      await pbox.locator("input").fill("");
      // a pattern removed takes its models with it
      await pbox.locator(".fbrow", { hasText: "or/*:free" }).locator("button", { hasText: w.remove }).click();
      assert.deepEqual(await names(), ["claude-opus-5-5", "d-free"]);
      await row("d-free").locator("button.rt-mon").click();

      const b = ed.locator("button.primary", { hasText: w.save });
      await b.scrollIntoViewIfNeeded();
      await b.click();
      await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
      const sent = posts.find((p) => p.path === "/api/groups/save");
      assert.deepEqual(sent.body.members, ["an/claude-opus-5-5"], "only the models named are sent");
      assert.deepEqual(sent.body.placed, ["an/claude-opus-5-5", "zen/d-free"], "and the order of them all");
      assert.deepEqual(sent.body.match, ["nope/*", "*-free"]);
      assert.deepEqual(sent.body.off, ["zen/d-free"], "a matched model may be off");

      const missing = await page.evaluate(() => [
        "Patterns", "Add pattern", "by pattern", "matches nothing now", "e.g. openrouter/*:free or re:…",
        "Every model this pattern matches is in the group, as providers list them",
        "No model magpie serves matches this pattern now",
        "In the group by a pattern: switch it off to send it nothing",
        "A pattern has a * in it, or starts with re:",
        "Patterns match the whole provider/model id, so {typed} matched nothing; added as {kept}",
        "{pattern} is not a regular expression magpie can read",
        "Every model a pattern matches is in the group, now and as providers list new ones, after the models above: * is any run of characters in provider/model, re: starts a regular expression.",
      ].filter((k) => !I18N.zh[k]));
      assert.deepEqual(missing, [], "every string has its Chinese");
      assert.deepEqual(errors, []);
    });
  }
}
