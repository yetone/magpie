// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie's models a server on that computer runs (its Ollama's)
// stand apart from its other models, as the user's own Ollama's do
// (maohy915 on X: 远程magpie中Ollama的还没有单独列出). Its list says which
// (magpie_local; the model's local, runBy and runIcon here). In an agent's
// model list, by provider and by maker alike, they are a group of their
// own, "Ollama · Office", with Ollama's logo, right after the user's own
// Ollama, and Office keeps its other models. Its tick takes out those
// alone. In the Order view such a model says whose it is. In the Remote's
// editor they come after its routing groups, under Ollama, not among the
// makers. Every language, Chromium and WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = () => [
  { id: "anthropic/claude-opus-4-5", name: "Claude Opus 4.5", group: "Anthropic", icon: "claude-color", logo: "claude-color", maker: "claude-color", context: 200e3 },
  { id: "codex/gpt-5.5", name: "GPT-5.5", group: "Codex", icon: "codex-color", logo: "openai", maker: "openai", context: 272e3, inUse: true },
  { id: "office/ollama/qwen3:8b", name: "qwen3:8b · Ollama", group: "Office", icon: "magpie", logo: "qwen-color", maker: "qwen-color", context: 40e3, server: true, local: true, runBy: "Ollama", runIcon: "ollama" },
  { id: "office/relaya/claude-opus-5-5", name: "Claude Opus 5.5 · RelayA", group: "Office", icon: "magpie", logo: "claude-color", maker: "claude-color", context: 1e6, server: true },
  { id: "office/ollama/gpt-oss:20b", name: "gpt-oss:20b · Ollama", group: "Office", icon: "magpie", logo: "openai", maker: "openai", context: 128e3, server: true, local: true, runBy: "Ollama", runIcon: "ollama" },
  { id: "office/group/fast", name: "Fast", group: "Office", icon: "magpie", context: 272e3, server: true, route: true },
  { id: "ollama/qwen3:4b", name: "qwen3:4b", group: "Ollama", icon: "ollama", logo: "qwen-color", maker: "qwen-color", context: 40e3, server: true, local: true },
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
// the Remote's editor: its list's order, its Ollama's models among the rest
const office = {
  ...base, id: "office", name: "Office", icon: "magpie", preset: "remote-magpie", host: "office", chat: "http://office/v1", responses: "http://office/v1", anthropic: "http://office",
  models: [
    { id: "relaya/claude-opus-5-5", name: "Claude Opus 5.5 · RelayA", maker: "claude-color", by: "RelayA", on: false },
    { id: "ollama/qwen3:8b", name: "qwen3:8b · Ollama", maker: "qwen-color", by: "Ollama", local: true, on: false },
    { id: "group/fast", name: "Fast", by: "routing group", route: true, on: false },
    { id: "ollama/gpt-oss:20b", name: "gpt-oss:20b · Ollama", maker: "openai", by: "Ollama", local: true, on: false },
    { id: "relaya/gpt-6.1", name: "GPT-6.1 · RelayA", maker: "openai", by: "RelayA", on: false },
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
      test(`${engine} ${lang} ${width}px: a Remote magpie's Ollama models stand apart`, async (t) => {
        const w = W[lang], groups = `${w.routes} · Office`, theirs = "Ollama · Office";
        const { page, errors } = await launch(engine, t, width, `${engine}-${lang}-${width}-remote-local-list`);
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
        // the name alone, not the Current tag beside it
        const names = (i) => pop.locator(".am-g").nth(i).locator(".am-mr .n").evaluateAll((es) => es.map((e) => e.firstChild.textContent));
        const ours = ["qwen3:8b · Ollama", "gpt-oss:20b · Ollama"];

        // by provider: Office's Ollama models after the user's own Ollama,
        // though Office comes before it, and not in Office's
        await until(async () => (await sections()).length === 7, "the providers");
        assert.deepEqual(await sections(), [w.routes, groups, "Anthropic", "Codex", "Office", "Ollama", theirs]);
        assert.deepEqual(await names(6), ours, "as Office lists them");
        assert.deepEqual(await names(4), ["Claude Opus 5.5 · RelayA"], "Office's other models");
        assert.deepEqual(await names(5), ["qwen3:4b"]);
        // with Ollama's logo, not Office's
        assert.equal(await pop.locator(".am-g").nth(6).locator('.am-gh [data-icon="ollama"]').count(), 1);

        // by maker: the same, before the makers; no maker has them
        await seg.nth(1).click();
        await until(async () => (await sections())[2] === "Office", "by maker");
        assert.deepEqual(await sections(), [w.routes, groups, "Office", "Ollama", theirs, "Anthropic", "OpenAI"]);
        assert.deepEqual(await names(4), ours);
        assert.deepEqual(await names(6), ["GPT-5.5"], "gpt-oss is not OpenAI's");
        const g = pop.locator(".am-g").nth(4);
        assert.doesNotMatch(await g.getAttribute("class"), /\broutes\b/);
        assert.equal(await g.locator('.am-gh [data-icon="ollama"]').count(), 1);
        // each row its maker's logo, no provider tag
        assert.deepEqual(await g.locator(".am-mr .lg").evaluateAll((es) => es.map((e) => e.dataset.icon)), ["qwen-color", "openai"]);
        assert.equal(await g.locator(".am-mr .am-pv").count(), 0);
        const fits = await g.locator(".am-gh .gn").evaluate((e) => e.scrollWidth <= e.clientWidth + 1 || getComputedStyle(e).textOverflow === "ellipsis");
        assert.ok(fits, "the group's name runs past its header");

        if (width >= 600) {
          const rail = () => pop.locator(".am-rail .am-ri .rn").allInnerTexts();
          assert.deepEqual(await rail(), [w.allMakers, w.routes, groups, "Office", "Ollama", theirs, "Anthropic", "OpenAI"]);
          assert.deepEqual(await pop.locator(".am-rail .am-ri .c").allInnerTexts(), ["8/8", "1/1", "1/1", "1/1", "1/1", "2/2", "1/1", "1/1"]);
          // their tick takes out those two alone
          await pop.locator(".am-rail .am-rk").nth(5).click();
          await until(() => fx.posts.length === 1, "a post");
          assert.deepEqual([...fx.posts[0]].sort(), ["office/ollama/gpt-oss:20b", "office/ollama/qwen3:8b"]);
          await pop.locator(".am-rail .am-rk").nth(5).click();
          await until(() => fx.posts.length === 2, "a second post");
          assert.deepEqual(fx.posts[1], []);
          // picked: those alone
          await pop.locator(".am-rail .am-ri").nth(5).click();
          await until(async () => (await sections()).join() === theirs, "Office's Ollama alone");
          assert.deepEqual(await names(0), ours);
        } else assert.equal(await pop.locator(".am-rail").count(), 0);

        // the Order view: one says whose it is
        await pop.locator(".am-seg button").nth(2).click();
        const qwen = pop.locator('.am-or[data-id="office/ollama/qwen3:8b"]');
        await qwen.waitFor();
        assert.equal(await qwen.locator(".x").innerText(), theirs);
        assert.equal(await pop.locator('.am-or[data-id="office/relaya/claude-opus-5-5"] .x').innerText(), "Office");

        const box = await pop.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width, JSON.stringify(box));
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a Remote magpie's editor draws its Ollama models under Ollama`, async (t) => {
        const w = W[lang];
        const { page, errors } = await launch(engine, t, width, `${engine}-${lang}-${width}-remote-local-editor`);
        const fx = fixture(lang);
        await page.route("**/*", fx.serve);
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Office" }).click();
        const editor = page.locator("#modal:not([hidden]) .editor");
        await editor.locator(".mchips .mchip").first().waitFor();
        await page.waitForFunction(() => document.querySelector("#modal:not([hidden]) .editor .mchips .mmaker"));
        const drawn = await editor.locator(".mchips").first().evaluate((box) =>
          [...box.querySelectorAll(":scope > .mmaker, :scope > .mchip")].map((e) => (e.classList.contains("mmaker") ? [e.textContent] : e.querySelector("span").textContent)));
        assert.deepEqual(drawn, [[w.routes], "Fast", ["Ollama"], "qwen3:8b · Ollama", "gpt-oss:20b · Ollama", ["Anthropic"], "Claude Opus 5.5 · RelayA", ["OpenAI"], "GPT-6.1 · RelayA"]);
        const over = await editor.locator(".mchips").first().evaluate((b) => b.scrollWidth - b.clientWidth);
        assert.ok(over <= 0, `the chips run ${over}px past their box`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
