// Run with Node's test runner and Playwright on the module path; see README.md.
// JiYiice on X: the Library's tabs (Claude plugins, RTK, context-mode, …)
// are many, and some are never used. A right-click on a tab, in the strip
// or the sidebar's list (from 1024 points), opens the app's menu with Hide;
// the tab goes at once, saved as the plugin's hide setting (the one
// Plugins › Built-in › Library's Sections writes), and the status line
// says where to bring it back. The same menu on any tab lists each hidden
// one to Show, which brings it back and opens it. The last tab shown can't
// be hidden, and says why. Nothing else is posted, no native select. Every
// language, both engines, 1100, 800 and 420 points. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const view = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code")],
  instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
  hooks: [{ name: "lint", event: "turn-end", command: "echo", agents: ["claude"] }],
};

// as plugins/library's manifest says it, and pluginrt.SchemaOf its settings
const SCHEMA = {
  type: "object",
  properties: { hide: { type: "string", title: "Hidden sections", description: "The Library's tabs left out of its page; agents are given what they hold as before", default: "" } },
  "x-order": ["hide"],
};
const TABS = ["instructions", "memory", "mcp", "skills", "hooks", "env", "subagents", "commands", "rules", "plugins", "rtk", "bili", "ctxmode"];

function serve(lang, config, posts) {
  const list = () => [{ id: "library", name: "Library", sub: "Instructions, MCP servers, skills and hooks, kept once and given to every agent", on: true, chosen: true, source: "preset", state: "active", inUse: 0, page: "library", schema: SCHEMA, config: { ...config } }];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    // what the page asks to change: the built-ins and the library (what agents are given)
    if (req.method() === "POST" && /^\/api\/(plugins\/builtin|library)/.test(url.pathname)) posts.push([url.pathname, req.postDataJSON()]);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",featuresOff:[],pluginConfig:{library:${JSON.stringify(config)}}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", builtins: list() } });
    if (url.pathname === "/api/settings") return json({ lang, theme: "light", builtins: list() });
    if (url.pathname === "/api/plugins/builtin") {
      if (req.method() === "POST") Object.assign(config, req.postDataJSON().config);
      return json(list());
    }
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: [], picker: false, movable: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/library") return json(view);
    if (url.pathname === "/api/library/rtk") return json({ path: "", agents: [] });
    if (url.pathname === "/api/library/market/servers" || url.pathname === "/api/library/market/skills") return json({ items: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const words = {
  en: { hooks: "Hooks", rtk: "RTK", instructions: "Instructions", hide: (n) => `Hide ${n}`, show: (n) => `Show ${n}`, said: (n) => `${n} hidden. Right-click a section to show it again`, last: "One section always shows" },
  zh: { hooks: "Hooks", rtk: "RTK", instructions: "指令", hide: (n) => `隐藏 ${n}`, show: (n) => `显示 ${n}`, said: (n) => `已隐藏 ${n}。右键点按任一分区可以重新显示`, last: "至少保留一个分区" },
  "zh-TW": { hooks: "Hooks", rtk: "RTK", instructions: "指令", hide: (n) => `隱藏 ${n}`, show: (n) => `顯示 ${n}`, said: (n) => `已隱藏 ${n}。在任一分區上按右鍵可以重新顯示`, last: "至少保留一個分區" },
  ja: { hooks: "フック", rtk: "RTK", instructions: "指示", hide: (n) => `${n} を非表示`, show: (n) => `${n} を表示`, said: (n) => `${n} を非表示にしました。セクションを右クリックすると再表示できます`, last: "少なくとも 1 つのセクションは表示されます" },
  de: { hooks: "Hooks", rtk: "RTK", instructions: "Anweisungen", hide: (n) => `${n} ausblenden`, show: (n) => `${n} einblenden`, said: (n) => `${n} ausgeblendet. Ein Rechtsklick auf einen Bereich blendet ihn wieder ein`, last: "Ein Bereich bleibt immer sichtbar" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    test(`${engine} ${lang}: a Library tab is hidden and shown again from its right-click`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1100, 800, 420]) {
        const where = `${width}px`, side = width >= 1024;
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        await context.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "hooks"); } catch {} });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const config = { hide: "" }, posts = [];
        await page.route("**/*", serve(lang, config, posts));
        await page.goto("http://magpie.test/?view=library");
        await page.waitForFunction((n) => document.querySelectorAll("#view-library .lib-tabs .opt").length === n, TABS.length);
        // the tab as the reader sees it: the sidebar's row, or the strip's
        const tabOf = (id) => side
          ? page.locator(".nav-sub:not(.leaving) .nav-s").nth(TABS.indexOf(id) - TABS.filter((x) => config.hide.split(",").includes(x) && TABS.indexOf(x) < TABS.indexOf(id)).length)
          : page.locator(`#view-library .lib-tabs .opt[data-seg="${id}"]`);
        const ids = () => page.evaluate(() => [...document.querySelectorAll("#view-library .lib-tabs .opt")].map((b) => b.dataset.seg));
        const menu = page.locator(".row-menu");
        const saved = () => page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/plugins/builtin");
        if (side) await page.waitForFunction((n) => document.querySelectorAll(".nav-sub:not(.leaving) .nav-s").length === n, TABS.length);

        // Hooks, open: its right-click has Hide alone, nothing hidden yet
        if (side) assert.ok((await tabOf("hooks").textContent()).startsWith(w.hooks), where);
        await tabOf("hooks").click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [w.hide(w.hooks)], where);
        await Promise.all([saved(), menu.locator(".rm-item").first().click()]);
        assert.deepEqual(posts.map(([p, b]) => [p, b.config]), [["/api/plugins/builtin", { hide: "hooks" }]], where);
        await page.waitForFunction((n) => document.querySelectorAll("#view-library .lib-tabs .opt").length === n, TABS.length - 1);
        assert.deepEqual(await ids(), TABS.filter((x) => x !== "hooks"), where);
        // the tab open gave way to the first shown
        assert.equal(await page.locator("#view-library .lib-tabs .opt.on").getAttribute("data-seg"), "instructions", where);
        if (side) {
          await page.waitForFunction((n) => document.querySelectorAll(".nav-sub:not(.leaving) .nav-s").length === n, TABS.length - 1);
          const rows = await page.locator(".nav-sub:not(.leaving) .nav-s").allTextContents();
          assert.ok(!rows.some((r) => r.startsWith(w.hooks)), `${where}: the sidebar still lists Hooks: ${rows}`);
        }
        await page.locator("#status", { hasText: w.said(w.hooks) }).waitFor();
        await menu.waitFor({ state: "detached" });

        // RTK hidden too; then any tab's right-click lists them to show
        await tabOf("rtk").click({ button: "right" });
        await menu.waitFor();
        await Promise.all([saved(), menu.locator(".rm-item").first().click()]);
        await page.waitForFunction((n) => document.querySelectorAll("#view-library .lib-tabs .opt").length === n, TABS.length - 2);
        await tabOf("instructions").click({ button: "right" });
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".rm-item .rm-name").allTextContents(), [w.hide(w.instructions), w.show(w.hooks), w.show(w.rtk)], where);
        assert.equal(await menu.locator(".rm-sep").count(), 1, where);
        // the menu is in the window
        const box = await menu.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width + 0.5, `${where}: the menu runs out of the window`);
        await Promise.all([saved(), menu.locator(".rm-item", { hasText: w.show(w.hooks) }).click()]);
        assert.deepEqual(posts.at(-1)[1].config, { hide: "rtk" }, where);
        await page.waitForFunction(() => document.querySelector('#view-library .lib-tabs .opt[data-seg="hooks"]')?.classList.contains("on"));
        assert.deepEqual(await ids(), TABS.filter((x) => x !== "rtk"), where);

        // the last tab shown can't be hidden, and says why
        config.hide = TABS.filter((x) => x !== "instructions").join(",");
        await page.goto("http://magpie.test/?view=library");
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-tabs .opt").length === 1);
        if (side) await page.waitForFunction(() => document.querySelectorAll(".nav-sub:not(.leaving) .nav-s").length <= 1);
        const one = side && (await page.locator(".nav-sub:not(.leaving) .nav-s").count()) === 0 ? null : tabOf("instructions");
        if (one) {
          const before = posts.length;
          await one.click({ button: "right" });
          await menu.waitFor();
          const hide = menu.locator(".rm-item").first();
          assert.equal(await hide.isDisabled(), true, where);
          assert.equal(await hide.getAttribute("title"), w.last, where);
          assert.equal(await menu.locator(".rm-item").count(), TABS.length, where);
          await page.keyboard.press("Escape");
          await page.mouse.click(5, 750);
          assert.equal(posts.length, before, where);
        }

        // nothing but the setting was posted, and no native select
        assert.deepEqual([...new Set(posts.map(([p]) => p))], ["/api/plugins/builtin"], where);
        assert.equal(await page.locator("select").count(), 0, where);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });
  }
}
