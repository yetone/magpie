// Run with Node's test runner and Playwright on the module path; see README.md.
// #10378 (AXmake110 on X, xuanyi883-sudo): with magpie-agent-trae on, the
// Library's pickers had TRAE CN twice, magpie's own entry and the
// plugin's trae-local. The Library now lists TRAE CN alone, covering
// trae-local (one_client.go), and trae-local hidden on the Agents page
// hides TRAE CN's chip as it hid trae-local's. Every language, Chromium
// and WebKit, 1100 and 390 wide. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/xv";
const lib = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
    { id: "trae-cn", name: "TRAE CN", icon: "trae", skills: `${HOME}/.trae-cn/skills`, mcp: `${HOME}/Library/Application Support/Trae CN/User/mcp.json`, instructions: `${HOME}/.trae-cn/user_rules/magpie.md`, covers: ["trae-local"] },
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], problems: [],
  servers: [{ name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] }],
  skills: [{ name: "pdf", kind: "folder", description: "d", source: `${HOME}/skills/pdf`, agents: ["claude"] }],
};

function server(lang, hidden) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light", agentsHidden: hidden } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an entry covering a plugin's agent is one chip, hidden with it", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const chips = async (lang, width, tab, hidden) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 } });
      await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, hidden));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      const row = page.locator("#view-library .lib-row", { hasText: tab === "mcp" ? "files" : "pdf" }).first();
      await row.locator('.lib-ag[data-agent="claude"]').waitFor();
      const ids = await row.locator(".lib-agents > .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
      await ctx.close();
      return ids;
    };
    // one TRAE CN chip, in every language and width
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 390]) {
        await t.test(`${lang} ${width}`, async () => {
          for (const tab of ["mcp", "skills"]) assert.deepEqual(await chips(lang, width, tab, []), ["claude", "trae-cn"], tab);
        });
      }
    }
    // hidden on the Agents page as trae-local, or as itself: no chip
    await t.test("hidden with the plugin's agent it covers", async () => {
      for (const tab of ["mcp", "skills"]) {
        for (const hidden of [["trae-local"], ["trae-cn"]]) {
          assert.deepEqual(await chips("en", 1100, tab, hidden), ["claude"], `${tab} hidden ${hidden}`);
        }
      }
    });
    assert.deepEqual(errors, []);
  });
}
