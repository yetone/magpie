// Run with Node's test runner and Playwright on the module path; see README.md.
// Zaneyunlive on X couldn't find Antigravity CLI's models in a routing
// group's Add a model picker. With "Only switch agy's sign-in" ticked the
// provider serves nothing through magpie, so its models aren't offered,
// and nothing said so: its Providers row read "signed in · 2 models".
// - A model picker's filter that finds such a model (state.keptToAgent)
//   ends with one line per provider: it only switches the agent's sign-in,
//   and how to use its models here, with Open … in Providers (the editor
//   in the window; the panel asks the window for it). Claude Code's
//   switch-only alike. The agent's own picker says none of it.
// - The Providers row says "only switching agy's sign-in", not its models.
// Nothing scrolls the page, nothing spills at 420, no left-border accent.
// In English and Chinese, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const AGY = "Antigravity CLI";
const models = [{ id: "a/sol", name: "sol", providerName: "A Cloud", icon: "generic" }];
const keptToAgent = [
  { id: "agy-cli/gemini-3.5-pro", name: "Gemini 3.5 Pro", provider: AGY, providerId: "agy-cli", icon: "antigravity-color", agent: "agy" },
  { id: "agy-cli/gemini-3.5-flash", name: "Gemini 3.5 Flash", provider: AGY, providerId: "agy-cli", icon: "antigravity-color", agent: "agy" },
  { id: "claude/claude-sonnet-5", name: "Claude Sonnet 5", provider: "Claude", providerId: "claude", icon: "anthropic", agent: "Claude Code" },
];
const options = [{ value: "magpie/a/sol", label: "sol", note: "A Cloud · via magpie", group: "A Cloud", ref: "a/sol", icon: "generic" }];
const account = (agent, agentName) => ({ agent, agentName, user: "a@example.com", plan: "", logins: [{ user: "a@example.com", on: true, active: true }] });
const providers = [
  { id: "agy-cli", name: AGY, icon: "antigravity-color", models: ["gemini-3.5-pro", "gemini-3.5-flash"].map((id) => ({ id, name: id, on: true })), chosen: [],
    account: account("plugin", "agy"), keptTo: "agy", switchOnly: true, agents: [], fallback: [], headers: {}, key: { set: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "" },
  { id: "claude", name: "Claude", icon: "anthropic", models: [{ id: "claude-sonnet-5", name: "Claude Sonnet 5", on: true }], chosen: [],
    account: account("claude", "Claude Code"), keptTo: "Claude Code", switchOnly: true, agents: [], fallback: [], headers: {}, key: { set: false }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "" },
  { id: "a", name: "A Cloud", icon: "generic", chat: "https://a.example.com/v1", models: [{ id: "sol", name: "sol", on: true }], chosen: ["sol"],
    agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "" },
];

const words = {
  en: {
    agy: "Only switches agy's sign-in, so its models don't go through magpie. To use them here, untick Only switch agy's sign-in under its accounts.",
    claude: "Only switches Claude Code's sign-in, so its models don't go through magpie. To use them here, untick Only switch Claude Code's sign-in under its accounts.",
    open: `Open ${AGY} in Providers`, edit: "Edit", add: "Add another model", row: "only switching agy's sign-in", rowClaude: "only switching Claude Code's sign-in",
  },
  zh: {
    agy: "只切换 agy 的登录，它的模型不经过 magpie。要在这里使用，请在它的账号下取消勾选「只切换 agy 的登录」。",
    claude: "只切换 Claude Code 的登录，它的模型不经过 magpie。要在这里使用，请在它的账号下取消勾选「只切换 Claude Code 的登录」。",
    open: `在供应商中打开 ${AGY}`, edit: "编辑", add: "再添加一个模型", row: "只切换 agy 的登录", rowClaude: "只切换 Claude Code 的登录",
  },
};

function serve(lang, posts) {
  const agents = [
    { id: "codex", name: "Codex", path: "/test/codex", wired: true, fields: [{ key: "model", label: "model", value: "magpie/a/sol", options }] },
    { id: "agy", name: "Antigravity CLI", path: "/test/agy", wired: true, fields: [{ key: "model", label: "model", value: "magpie/a/sol", options }] },
  ];
  const groups = { models, pools: [], groups: [
    { id: "g", name: "G", members: ["a/sol"], off: [], routing: "order", ready: true, memberInfo: [{ id: "a/sol", ready: true }] },
  ] };
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (req.method() === "POST" && url.pathname.startsWith("/api/")) posts.push(url.pathname + url.search);
    if (url.pathname === "/api/state") return json({ agents, profiles: [], keptToAgent, settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups" || url.pathname.startsWith("/api/groups/")) return json(groups);
    if (url.pathname === "/api/providers") return json({ providers, presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", groups: [] } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const leftBorders = (page, sel) => page.evaluate((s) => [...document.querySelectorAll(s)].map((e) => getComputedStyle(e).borderLeftWidth).filter((b) => parseFloat(b) > 1), sel);
const spills = (page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    test(`${engine} ${lang}: models kept to an agent's sign-in are said in a picker`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const errors = [];
      const open = async (url, posts, viewport = { width: 1100, height: 900 }) => {
        const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto(url);
        return page;
      };
      const notes = (page) => page.locator("#pop:not([hidden]) #list li.kept-agent");

      for (const width of [1100, 420]) {
        // a routing group's Add a model: agy's models found, said once
        const posts = [];
        const page = await open("http://magpie.test/?view=groups", posts, { width, height: 900 });
        const card = page.locator('.rt-group[data-id="g"]');
        await card.waitFor();
        await card.locator("button", { hasText: w.edit }).dispatchEvent("click");
        const ed = page.locator(".rt-gedit");
        await ed.locator("button.rt-gadd", { hasText: w.add }).dispatchEvent("click");
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        const at = () => page.evaluate(() => [...document.querySelectorAll(".view")].map((v) => v.scrollTop).join());
        const before = await at();
        await page.locator("#q").fill("gemini");
        await notes(page).first().waitFor();
        assert.equal(await notes(page).count(), 1, "one line for the provider, not one a model");
        assert.equal(await notes(page).locator(".kept-words b").textContent(), AGY);
        assert.equal(await notes(page).locator(".kept-words span").textContent(), w.agy);
        assert.deepEqual(await leftBorders(page, "#pop, #pop *"), [], "no left-border accent");
        assert.equal(await spills(page), false, `nothing spills at ${width}`);
        assert.equal(await at(), before, "the filter moved the page");
        // by the provider's name too, and Claude Code's switch-only alike
        await page.locator("#q").fill("sonnet");
        await page.locator("#list li.kept-agent .kept-words b", { hasText: "Claude" }).waitFor();
        assert.equal(await notes(page).count(), 1);
        assert.equal(await notes(page).locator(".kept-words span").textContent(), w.claude);
        await page.locator("#q").fill(AGY.toLowerCase());
        await notes(page).first().waitFor();
        assert.equal(await notes(page).locator(".kept-words b").textContent(), AGY);
        // what the filter doesn't find says nothing
        await page.locator("#q").fill("sol");
        await page.locator("#list li[data-i]").first().waitFor();
        assert.equal(await notes(page).count(), 0);
        await page.locator("#q").fill("gemini");
        await notes(page).first().waitFor();
        // the way to the tick: the provider's editor
        await notes(page).getByRole("button", { name: w.open }).click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        await page.locator(".editor", { hasText: AGY }).first().waitFor();
        await page.close();
      }

      // the Providers rows say what they do instead of their models
      let page = await open("http://magpie.test/?view=providers", []);
      const sub = (name) => page.locator(".row.provider", { hasText: name }).first();
      await sub(AGY).waitFor();
      const subText = async (name) => (await sub(name).textContent()).replace(/\s+/g, " ");
      assert.ok((await subText(AGY)).includes(w.row), await subText(AGY));
      assert.ok(!/2 models|2 个模型/.test(await subText(AGY)), "still counts its models: " + await subText(AGY));
      assert.ok((await subText("Claude")).includes(w.rowClaude), await subText("Claude"));
      assert.ok(!(await subText("A Cloud")).includes(w.row));

      // the agent's own picker offers them, so says none of it; another's does
      page = await open("http://magpie.test/", []);
      const field = (id) => page.locator(`.row.agent[data-id="${id}"] > .field.ag-start[data-key="model"]`);
      await field("agy").waitFor();
      await field("agy").click();
      await page.locator("#pop:not([hidden]) #list li").first().waitFor();
      await page.locator("#q").fill("gemini");
      await page.locator("#pop:not([hidden]) #list li[data-i], #pop:not([hidden]) #list .none").first().waitFor();
      await page.waitForTimeout(300); // picknotes.js would be in by now
      assert.equal(await notes(page).count(), 0, "agy's own picker says agy's kept models");
      await page.keyboard.press("Escape");

      // the tray panel asks the window for the provider's editor
      const posts = [];
      page = await open("http://magpie.test/?mode=panel", posts, { width: 440, height: 620 });
      const row = '.row.agent[data-id="codex"]';
      await page.locator(`${row} .ag-sum`).click();
      await page.waitForTimeout(500);
      await page.locator(`${row} .ag-open .field[data-key="model"]`).click();
      await page.locator("#pop:not([hidden]) #list li").first().waitFor();
      await page.locator("#q").fill("gemini");
      await notes(page).getByRole("button", { name: w.open }).click();
      for (let i = 0; i < 40 && !posts.some((p) => p.startsWith("/api/window/main")); i++) await page.waitForTimeout(50);
      assert.equal(posts.find((p) => p.startsWith("/api/window/main")), "/api/window/main?view=providers&edit=agy-cli");

      const keys = ["only switching {agent}'s sign-in", "Only switches {agent}'s sign-in, so its models don't go through magpie. To use them here, untick Only switch {agent}'s sign-in under its accounts.", "Open {name} in Providers"];
      const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l]?.[k]).map((k) => `${l}: ${k}`)), keys);
      assert.deepEqual(missing, [], "every string in every language");
      assert.deepEqual(errors, []);
    });
  }
}
