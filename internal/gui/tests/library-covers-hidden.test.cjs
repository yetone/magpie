// Run with Node's test runner and Playwright on the module path; see README.md.
// #10378 (AXmake110 on X, xuanyi883-sudo): with magpie-agent-trae on, the
// Library's pickers had TRAE CN twice, magpie's own entry and the
// plugin's trae-local. The Library now lists TRAE CN alone, covering
// trae-local (one_client.go), and trae-local hidden on the Agents page
// hides TRAE CN's chip as it hid trae-local's. Every language, Chromium
// and WebKit, 1100 and 390 wide. MCP and Skills open on their In the
// library part. No backend: the API is faked here.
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
      await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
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

  // #10798 (LisonFan): GitHub Copilot shared only by VS Code / Copilot (JetBrains)
  // hides across Instructions, MCP and Skills once every host in sharedBy is
  // hidden, stays visible while any host remains unhidden, and keeps an
  // already-enabled Instructions row tagged Hidden so it can be turned off.
  test(engine + ": a shared-only entry hides when all its sharedBy hosts are hidden", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const sharedLib = (instrOn) => ({
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      agents: [
        { id: "claude", name: "Claude Code", icon: "", instructions: `${HOME}/.claude/CLAUDE.md`, skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
        { id: "copilot", name: "GitHub Copilot", icon: "githubcopilot", instructions: `${HOME}/.copilot/copilot-instructions.md`, skills: `${HOME}/.copilot/skills`, mcp: `${HOME}/.copilot/mcp-config.json`, sharedBy: ["copilot-jetbrains", "vscode"] },
      ],
      instructions: {
        shared: "Be brief.",
        sets: [{ id: "default", name: "", text: "Be brief.", on: true }],
        agents: [
          { agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: false },
          { agent: "copilot", name: "GitHub Copilot", icon: "githubcopilot", path: `${HOME}/.copilot/copilot-instructions.md`, on: instrOn, sharedBy: ["copilot-jetbrains", "vscode"] },
        ],
      },
      foundServers: [], projects: [], foundSkills: [], problems: [],
      servers: [{ name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] }],
      skills: [{ name: "pdf", kind: "folder", description: "d", source: `${HOME}/skills/pdf`, agents: ["claude"] }],
    });
    const run = async (tab, hidden, instrOn = false) => {
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 800 } });
      await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", async (route) => {
        const url = new URL(route.request().url());
        if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:true};' });
        if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
        if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang: "en", theme: "light", agentsHidden: hidden } } });
        if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
        if (url.pathname === "/api/library") return route.fulfill({ json: sharedLib(instrOn) });
        if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
        if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
        if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
        if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
        const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
        const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
        await route.fulfill({ body: await fs.readFile(file), contentType });
      });
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      if (tab === "instructions") {
        await page.locator("#view-library .lib-row", { hasText: "Claude Code" }).first().waitFor();
        const rows = await page.locator("#view-library .lib-row .name").allTextContents();
        const copilotTags = await page.locator("#view-library .lib-row", { hasText: "GitHub Copilot" }).locator(".lib-tags").allTextContents();
        await ctx.close();
        return { rows, copilotTags };
      }
      const row = page.locator("#view-library .lib-row", { hasText: tab === "mcp" ? "files" : "pdf" }).first();
      await row.locator('.lib-ag[data-agent="claude"]').waitFor();
      const ids = await row.locator(".lib-agents > .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
      await ctx.close();
      return ids;
    };
    // none hidden or only one of two hosts hidden -> GitHub Copilot visible
    for (const hidden of [[], ["vscode"]]) {
      assert.deepEqual(await run("mcp", hidden), ["claude", "copilot"], `mcp hidden=${hidden}`);
      assert.deepEqual(await run("skills", hidden), ["claude", "copilot"], `skills hidden=${hidden}`);
      const inst = await run("instructions", hidden);
      assert.ok(inst.rows.includes("GitHub Copilot"), `instructions hidden=${hidden}: ${inst.rows}`);
    }
    // all hosts hidden (or copilot directly hidden) -> GitHub Copilot hidden
    for (const hidden of [["vscode", "copilot-jetbrains"], ["copilot"]]) {
      assert.deepEqual(await run("mcp", hidden), ["claude"], `mcp hidden=${hidden}`);
      assert.deepEqual(await run("skills", hidden), ["claude"], `skills hidden=${hidden}`);
      const inst = await run("instructions", hidden);
      assert.ok(!inst.rows.includes("GitHub Copilot"), `instructions hidden=${hidden}: ${inst.rows}`);
    }
    // already switched on in Instructions while hosts are hidden -> stays with Hidden tag
    const onHidden = await run("instructions", ["vscode", "copilot-jetbrains"], true);
    assert.ok(onHidden.rows.includes("GitHub Copilot"), `on instructions still listed: ${onHidden.rows}`);
    assert.ok(onHidden.copilotTags.some((s) => s.includes("Hidden")), `on instructions tagged Hidden: ${onHidden.copilotTags}`);
    assert.deepEqual(errors, []);
  });
}
