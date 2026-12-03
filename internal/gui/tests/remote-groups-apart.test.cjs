// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie's routing groups stand with the routing groups, not
// among its models' makers (maohy915 on X: 我添加远程 magpie，路由组是混在各
// 模型厂家里的哇). Its list says which of its models are groups (magpie_by,
// the model's route here). In an agent's model list, by maker and by
// provider alike, they are a group of their own, "Routing groups · Office",
// right after the user's own routing groups, drawn as those are (the fan,
// no maker's logo), and the Remote's other models keep its name. Office's
// tick takes out its groups alone. In the Order view a group says whose it
// is. In the Remote's editor they come first, under Routing groups, even
// the one named like a Claude model. Every language, Chromium and WebKit,
// wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = () => [
  { id: "anthropic/claude-opus-4-5", name: "Claude Opus 4.5", group: "Anthropic", icon: "claude-color", logo: "claude-color", maker: "claude-color", context: 200e3 },
  { id: "codex/gpt-5.5", name: "GPT-5.5", group: "Codex", icon: "codex-color", logo: "openai", maker: "openai", context: 272e3, inUse: true },
  { id: "office/relaya/claude-opus-5-5", name: "Claude Opus 5.5 · RelayA", group: "Office", icon: "magpie", logo: "claude-color", maker: "claude-color", context: 1e6, server: true },
  { id: "office/group/claude-pool", name: "Claude Opus pool", group: "Office", icon: "magpie", context: 200e3, server: true, route: true },
  { id: "office/relaya/gpt-6.1", name: "GPT-6.1 · RelayA", group: "Office", icon: "magpie", logo: "openai", maker: "openai", context: 400e3, server: true },
  { id: "office/group/fast", name: "Fast", group: "Office", icon: "magpie", context: 272e3, server: true, route: true },
  { id: "group/mine", name: "mine", group: "Routing groups", icons: ["anthropic", "codex-color"], context: 200e3 },
];

const W = {
  en: { byMaker: "By maker", allProviders: "All providers", allMakers: "All makers", routes: "Routing groups" },
  zh: { byMaker: "按厂商", allProviders: "全部供应商", allMakers: "全部厂商", routes: "路由组" },
  "zh-TW": { byMaker: "按廠商", allProviders: "全部供應商", allMakers: "全部廠商", routes: "路由組" },
  ja: { byMaker: "メーカー別", allProviders: "すべてのプロバイダ", allMakers: "すべてのメーカー", routes: "ルーティンググループ" },
  de: { byMaker: "Je Hersteller", allProviders: "Alle Anbieter", allMakers: "Alle Hersteller", routes: "Weiterleitungsgruppen" },
};

const base = {
  icon: "generic", responses: "", anthropic: "", catalog: "", chosen: [], fetched: new Date(Date.now() - 3600e3).toISOString(), agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
// the Remote's editor: its list's order, a group named like a Claude model
const office = {
  ...base, id: "office", name: "Office", icon: "magpie", preset: "remote-magpie", host: "office", chat: "http://office/v1", responses: "http://office/v1", anthropic: "http://office",
  models: [
    { id: "relaya/claude-opus-5-5", name: "Claude Opus 5.5 · RelayA", maker: "claude-color", by: "RelayA", on: false },
    { id: "group/claude-pool", name: "Claude Opus pool", by: "routing group", route: true, on: false },
    { id: "relaya/gpt-6.1", name: "GPT-6.1 · RelayA", maker: "openai", by: "RelayA", on: false },
    { id: "group/fast", name: "Fast", by: "routing group", route: true, on: false },
  ],
};

function fixture(lang) {
  const list = models();
  const posts = [];
  const count = () => ({ shown: list.filter((m) => !m.hidden).length, listed: list.length, by: [] });
  const state = () => ({
    agents: [{
      id: "codex", name: "Codex", path: "/test/config.toml", icon: "codex-color", wired: true,
      fields: [{ key: "model", label: "model", value: "magpie/codex/gpt-5.5", options: [{ value: "magpie/codex/gpt-5.5", label: "GPT-5.5", ref: "codex/gpt-5.5" }] }],
      models: count(),
    }],
    profiles: [], settings: { lang, theme: "light" },
  });
  async function serve(route) {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/agent-models/codex") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        if (body.hidden) {
          posts.push(body.hidden);
          for (const m of list) m.hidden = body.hidden.includes(m.id) && !m.inUse;
        }
        return json({ models: list, count: count() });
      }
      return json({ models: list });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [office], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    if (!body) return route.fulfill({ status: 404, body: "" });
    await route.fulfill({ body, contentType });
  }
  return { serve, posts };
}

async function launch(engine, t, width, name) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${name}.png`) });
    }
    await browser.close();
  });
  return { page, errors };
}

// wait on what the click changes, never on a duration
const until = async (ok, what) => {
  for (const end = Date.now() + 5000; Date.now() < end; await new Promise((r) => setTimeout(r, 25))) if (await ok()) return;
  assert.fail("timed out waiting for " + what);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const width of [1000, 420]) {
      test(`${engine} ${lang} ${width}px: a Remote magpie's routing groups stand with the routing groups`, async (t) => {
        const w = W[lang], theirs = `${w.routes} · Office`;
        const { page, errors } = await launch(engine, t, width, `${engine}-${lang}-${width}-remote-groups-list`);
        const fx = fixture(lang);
        await page.route("**/*", fx.serve);
        await page.goto("http://magpie.test/");
        const row = page.locator('.row.agent[data-id="codex"]');
        await row.locator(".ag-link").click();
        const entry = row.locator(".ag-exp .ag-chips .ag-quiet");
        await entry.waitFor();
        const pop = page.locator(".am-pop:not(.leaving)");
        await entry.click();
        await pop.waitFor();
        const seg = pop.locator(".am-head .am-by button");
        const sections = () => pop.locator(".am-g .am-gh .gn").allInnerTexts();
        const names = (i) => pop.locator(".am-g").nth(i).locator(".am-mr .n").allInnerTexts();

        // by provider: the user's groups, Office's, then the providers,
        // Office's models under its name, its groups not among them
        await until(async () => (await sections()).length === 5, "the providers");
        assert.deepEqual(await sections(), [w.routes, theirs, "Anthropic", "Codex", "Office"]);
        assert.deepEqual(await names(1), ["Claude Opus pool", "Fast"], "as Office lists them");
        assert.deepEqual((await names(4)).sort(), ["Claude Opus 5.5 · RelayA", "GPT-6.1 · RelayA"], "Office's models, its groups not among them");

        // by maker: the same two groups first, then Office's models, then
        // the makers; no maker has a group
        await seg.nth(1).click();
        await until(async () => (await sections())[2] === "Office", "by maker");
        assert.deepEqual(await sections(), [w.routes, theirs, "Office", "Anthropic", "OpenAI"]);
        assert.deepEqual(await names(1), ["Claude Opus pool", "Fast"]);
        assert.deepEqual(await names(3), ["Claude Opus 4.5"], "the pool is not Anthropic's");
        // drawn as the routing groups are: the fan, no maker's logo, no provider tag
        const sec = pop.locator(".am-g").nth(1);
        assert.match(await sec.getAttribute("class"), /\broutes\b/);
        assert.equal(await sec.locator(".am-gh svg").count() >= 1, true);
        assert.equal(await sec.locator(".am-mr .lg[data-icon]").count(), 0, "a maker's logo on a group");
        assert.equal(await sec.locator(".am-mr .am-pv").count(), 0);
        assert.equal(await sec.locator(".am-mr .lg svg").count(), 2, "each group its fan");

        // the name fits, or ends in an ellipsis, at a narrow width too
        const fits = await sec.locator(".am-gh .gn").evaluate((e) => e.scrollWidth <= e.clientWidth + 1 || getComputedStyle(e).textOverflow === "ellipsis");
        assert.ok(fits, "the group's name runs past its header");

        if (width >= 600) {
          const rail = () => pop.locator(".am-rail .am-ri .rn").allInnerTexts();
          assert.deepEqual(await rail(), [w.allMakers, w.routes, theirs, "Office", "Anthropic", "OpenAI"]);
          assert.deepEqual(await pop.locator(".am-rail .am-ri .c").allInnerTexts(), ["7/7", "1/1", "2/2", "2/2", "1/1", "1/1"]);
          // Office's groups' tick takes out its two groups alone
          await pop.locator(".am-rail .am-rk").nth(2).click();
          await until(() => fx.posts.length === 1, "a post");
          assert.deepEqual([...fx.posts[0]].sort(), ["office/group/claude-pool", "office/group/fast"]);
          await pop.locator(".am-rail .am-rk").nth(2).click();
          await until(() => fx.posts.length === 2, "a second post");
          assert.deepEqual(fx.posts[1], []);
          // one picked: its groups alone
          await pop.locator(".am-rail .am-ri").nth(2).click();
          await until(async () => (await sections()).join() === theirs, "Office's groups alone");
          assert.deepEqual(await names(0), ["Claude Opus pool", "Fast"]);
        } else assert.equal(await pop.locator(".am-rail").count(), 0);

        // the Order view: a group of Office's says whose it is
        await pop.locator(".am-seg button").nth(2).click();
        const fast = pop.locator('.am-or[data-id="office/group/fast"]');
        await fast.waitFor();
        assert.equal(await fast.locator(".x").innerText(), theirs);
        assert.equal(await fast.locator(".lg").evaluate((e) => e.tagName.toLowerCase()), "svg");

        const box = await pop.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width, JSON.stringify(box));
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a Remote magpie's editor draws its routing groups first`, async (t) => {
        const w = W[lang];
        const { page, errors } = await launch(engine, t, width, `${engine}-${lang}-${width}-remote-groups-editor`);
        const fx = fixture(lang);
        await page.route("**/*", fx.serve);
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Office" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        await editor.locator(".mchips .mchip").first().waitFor();
        await page.waitForFunction(() => document.querySelector("#modal:not([hidden]) .editor .mchips .mmaker"));
        const drawn = await editor.locator(".mchips").first().evaluate((box) =>
          [...box.querySelectorAll(":scope > .mmaker, :scope > .mchip")].map((e) => (e.classList.contains("mmaker") ? [e.textContent] : e.querySelector("span").textContent)));
        assert.deepEqual(drawn, [[w.routes], "Claude Opus pool", "Fast", ["Anthropic"], "Claude Opus 5.5 · RelayA", ["OpenAI"], "GPT-6.1 · RelayA"]);
        const over = await editor.locator(".mchips").first().evaluate((b) => b.scrollWidth - b.clientWidth);
        assert.ok(over <= 0, `the chips run ${over}px past their box`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
