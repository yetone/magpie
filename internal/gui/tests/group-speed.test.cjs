// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's own speed (connor_yang on Discord: a group of GPT models from
// several providers had its speed set one member at a time). Under
// Advanced, beside Levels, Speed is the agent's, Fast or Ultrafast (where
// an account offers it on one of its models) for the whole group; a
// group none of whose models has a fast mode shows no such row. A member
// that follows it says "Group's speed", not lit; one of its own, or held
// at the usual speed, is lit, as a fixed reasoning is. With a speed of the
// group's, a member's menu has Follow the group and Standard speed apart;
// without one, it is as it was. The group's card says "· fast" of a member
// the group's speed sends fast, and not of one held at the usual. Saved,
// the group's speed and the members held go with it. In every language,
// Chromium and WebKit, narrow and wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "oa/gpt-6.1-sol", name: "gpt-6.1-sol", providerName: "OpenAI", icon: "generic", efforts: ["low", "medium", "high", "xhigh"], canFast: true, ultraOK: true },
  { id: "rl/gpt-6.1-sol", name: "gpt-6.1-sol", providerName: "Relay", icon: "generic", canFast: true, ownFast: true },
  { id: "an/claude-opus-5-5", name: "claude-opus-5-5", providerName: "Anthropic", icon: "generic", canFast: true },
  { id: "rl/glm-5", name: "glm-5", providerName: "Relay", icon: "generic" },
];
const members = ["oa/gpt-6.1-sol", "rl/gpt-6.1-sol", "an/claude-opus-5-5", "rl/glm-5"];
const info = (id) => ({ id, ready: true, canFast: id !== "rl/glm-5", ownFast: id === "rl/gpt-6.1-sol", ultraOK: id === "oa/gpt-6.1-sol" });
const groups = () => ({
  models, pools: [],
  groups: [
    { id: "gpt", name: "GPT", members, speed: "priority", standard: ["an/claude-opus-5-5"], routing: "order", ready: true, memberInfo: members.map(info) },
    { id: "glm", name: "GLM", members: ["rl/glm-5"], routing: "order", ready: true, memberInfo: [info("rl/glm-5")] },
  ],
});

// the page's own words in each language
const wordsIn = (page, lang) => page.evaluate((lang) => {
  const T = (k) => (lang === "en" ? null : I18N[lang][k]) || k;
  return { edit: T("Edit"), save: T("Save"), cancel: T("Cancel"), advanced: T("Advanced"), speed: T("Speed"), agents: T("Agent's"), fast: T("Fast"), fastWord: T("fast"),
    ultra: T("Ultrafast"), std: T("Standard speed"), follow: T("Follow the group"), groups: T("Group's speed"), followTitle: T("Sent at the group's speed whatever the agent asks") };
}, lang);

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
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [420, 1100]) {
      test(`${engine} ${lang} ${width}: a group's own speed`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 1200 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-group-speed.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        const card = page.locator('.rt-group[data-id="gpt"]');
        await card.waitFor();
        const w = await wordsIn(page, lang);
        const said = await card.locator(".mem").allTextContents();
        assert(said.some((x) => x.includes(`gpt-6.1-sol · ${w.fastWord}`)), `the card says the group's speed sends gpt-6.1-sol fast: ${said}`);
        assert(!said.some((x) => x.includes(`claude-opus-5-5 · ${w.fastWord}`)), `nor the member held at the usual: ${said}`);

        const ed = page.locator(".rt-gedit");
        const speedRow = ed.locator(".rt-gadv .segs[data-kind^='|priority']");
        // a group with no model that has a fast mode has no speed of its own
        await page.locator('.rt-group[data-id="glm"]').locator("button", { hasText: w.edit }).click();
        const adv = ed.locator("details.rt-gadv");
        await adv.waitFor({ state: "attached" });
        if (!(await adv.evaluate((e) => e.open))) await adv.locator(":scope > summary").click();
        await page.waitForFunction(() => document.querySelector(".rt-gedit details.rt-gadv")?.open);
        assert.equal(await speedRow.count(), 0, "no Speed where nothing has a fast mode");
        await ed.locator("button", { hasText: new RegExp("^" + w.cancel + "$") }).click();
        await ed.waitFor({ state: "detached" });

        await card.locator("button", { hasText: w.edit }).click();
        const row = (name, by) => ed.locator(".fbrow", { has: page.locator(".n", { hasText: name }) }).filter({ hasText: by });
        const fast = (name, by) => row(name, by).locator("button.rt-fast");
        const option = (text) => page.locator("#pop:not([hidden]) #list li:not(.group)", { has: page.locator(".v", { hasText: new RegExp("^" + text + "$") }) });
        const opts = async () => page.locator("#pop:not([hidden]) #list li:not(.group) .v").allTextContents();
        const pick = async (name, by, what) => {
          await fast(name, by).click();
          await option(w.std).waitFor();
          const offered = await opts();
          await option(what).click();
          await page.waitForFunction(() => document.querySelector("#pop").hidden);
          return offered;
        };
        const lit = async (name, by) => (await fast(name, by).getAttribute("class")).split(" ").includes("on");
        // the group has a speed: Advanced is open, and says it
        await speedRow.waitFor();
        assert.deepEqual(await speedRow.locator(".opt").allTextContents(), [w.agents, w.fast, w.ultra]);
        assert.equal(await speedRow.locator(".opt.on").textContent(), w.fast);
        const label = await speedRow.evaluate((s) => s.parentElement.previousElementSibling?.textContent);
        assert.equal(label, w.speed);
        assert.equal(await fast("gpt-6.1-sol", "OpenAI").textContent(), w.groups);
        assert.equal(await fast("gpt-6.1-sol", "OpenAI").getAttribute("title"), w.followTitle);
        assert.equal(await lit("gpt-6.1-sol", "OpenAI"), false, "following the group isn't lit");
        assert.equal(await fast("claude-opus-5-5", "Anthropic").textContent(), w.std);
        assert.equal(await lit("claude-opus-5-5", "Anthropic"), true, "held at the usual is its own");
        assert.equal(await fast("glm-5", "Relay").count(), 0, "no fast mode, no button");

        // the menu has following and the usual speed apart
        assert.deepEqual(await pick("claude-opus-5-5", "Anthropic", w.follow), [w.follow, w.std, w.fast, w.ultra]);
        assert.equal(await fast("claude-opus-5-5", "Anthropic").textContent(), w.groups);
        await pick("gpt-6.1-sol", "Relay", w.std);
        assert.equal(await fast("gpt-6.1-sol", "Relay").textContent(), w.std);
        assert.equal(await lit("gpt-6.1-sol", "Relay"), true);

        // no speed of the group's: as it was, the one held kept for later
        await speedRow.locator(".opt", { hasText: new RegExp("^" + w.agents + "$") }).click();
        assert.equal(await fast("gpt-6.1-sol", "OpenAI").textContent(), w.std);
        assert.equal(await lit("gpt-6.1-sol", "Relay"), false);
        await fast("claude-opus-5-5", "Anthropic").click();
        await option(w.std).waitFor();
        assert.deepEqual(await opts(), [w.std, w.fast, w.ultra], "the menu as it was");
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelector("#pop").hidden);

        await speedRow.locator(".opt", { hasText: new RegExp("^" + w.ultra + "$") }).click();
        assert.equal(await fast("gpt-6.1-sol", "OpenAI").textContent(), w.groups);
        assert.equal(await fast("gpt-6.1-sol", "Relay").textContent(), w.std);
        assert.equal(await lit("gpt-6.1-sol", "Relay"), true);

        const box = await ed.evaluate((e) => e.getBoundingClientRect().right);
        assert(box <= width + 1, `the editor fits: ${box}`);
        await ed.locator("button.primary", { hasText: w.save }).click();
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        const sent = posts.find((p) => p.path === "/api/groups/save");
        assert.equal(sent.body.speed, "ultrafast");
        assert.deepEqual(sent.body.standard, ["rl/gpt-6.1-sol"]);
        assert.deepEqual(sent.body.fast, []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
