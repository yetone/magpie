// Run with Node's test runner and Playwright on the module path; see README.md.
// LisonFan (#10798; xMopf7RF on X): with no Copilot CLI here, the Library
// lists GitHub Copilot for VS Code and Copilot (JetBrains), which read
// ~/.copilot. With both of them hidden it is hidden too (sharedBy, on MCP,
// Skills, By agent and Instructions), one still shown keeps it, and the
// Agents page's Manage agents lists it, with no row of its own on the page,
// to be hidden as itself. Every language, Chromium and WebKit, 1100 and 390
// wide. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/lf";
const COPILOT = `${HOME}/.copilot/copilot-instructions.md`;
const lib = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, instructions: `${HOME}/.claude/CLAUDE.md` },
    { id: "copilot", name: "GitHub Copilot", icon: "copilot", skills: `${HOME}/.copilot/skills`, mcp: `${HOME}/.copilot/mcp-config.json`, instructions: COPILOT, sharedBy: ["vscode", "copilot-jetbrains"] },
  ],
  instructions: {
    shared: "Be brief.",
    sets: [{ id: "default", name: "", on: true, text: "Be brief." }],
    agents: [
      { agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: true, extra: "", own: 0 },
      { agent: "copilot", name: "GitHub Copilot", icon: "copilot", path: COPILOT, on: true, extra: "", own: 0 },
    ],
  },
  foundServers: [], projects: [], foundSkills: [], problems: [],
  servers: [
    { name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] },
    { name: "web", transport: "stdio", command: "npx", args: ["web-mcp"], agents: ["claude"] },
  ],
  skills: [{ name: "pdf", kind: "folder", description: "d", source: `${HOME}/skills/pdf`, agents: ["claude"] }],
};
// the apps on the Agents page whose GitHub Copilot the Library lists
const agent = (id, name) => ({ id, name, icon: "generic", fields: [] });

function server(lang, settings, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [agent("vscode", "VS Code"), agent("copilot-jetbrains", "Copilot (JetBrains)")], profiles: [], settings } });
    if (url.pathname === "/api/agents/arrange") {
      const b = req.postDataJSON();
      posts.push(b);
      Object.assign(settings, { agentOrder: b.order, agentsHidden: b.hidden, agentsShown: b.shown });
      return route.fulfill({ json: settings });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { return await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { return route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": GitHub Copilot here only for hidden apps is hidden, and Manage agents hides it", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, tab, hidden, posts = []) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      // the list parts: MCP and Skills open on their router part by default
      if (tab) await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      await page.route("**/*", server(lang, { lang, theme: "light", agentsHidden: hidden }, posts));
      await page.goto("http://magpie.test/");
      return { ctx, page };
    };
    const noSideways = async (page) =>
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
    // the agents of an MCP server's or a skill's chips
    const chips = async (page, tab) => {
      await page.locator('button[data-view="library"]').click();
      const row = page.locator(`${view} .lib-row`, { hasText: tab === "mcp" ? "files" : "pdf" }).first();
      await row.locator('.lib-ag[data-agent="claude"]').waitFor();
      return row.locator(".lib-agents > .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
    };
    // the rows of MCP's By agent
    const byAgent = async (page) => {
      await page.locator(`${view} .lib-serverhead .lib-barmore`).click();
      await page.locator(".row-menu .rm-item.lib-byagent").click();
      const sheet = page.locator("#modal .lib-byagent-sheet");
      await sheet.locator('.lib-byagent-row[data-agent="claude"]').waitFor();
      const ids = await sheet.locator(".lib-byagent-row").evaluateAll((rs) => rs.map((r) => r.dataset.agent));
      await page.keyboard.press("Escape");
      return ids;
    };
    // whether GitHub Copilot's instructions row is tagged hidden
    const instructionsHidden = async (page, lang) => {
      await page.locator('button[data-view="library"]').click();
      const row = page.locator(`${view} .lib-row`, { hasText: "GitHub Copilot" }).first();
      await row.waitFor();
      const hiddenWord = await page.evaluate(() => t("Hidden"));
      if (lang !== "en") assert.notEqual(hiddenWord, "Hidden", lang + " has its own word for Hidden");
      return (await row.locator(".lib-tags").innerText()).includes(hiddenWord);
    };

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 390]) {
        await t.test(`${lang} ${width}: listed while an app it is here for is shown`, async () => {
          for (const hidden of [[], ["vscode"], ["copilot-jetbrains"]]) {
            for (const tab of ["mcp", "skills"]) {
              const { ctx, page } = await open(lang, width, tab, hidden);
              assert.deepEqual(await chips(page, tab), ["claude", "copilot"], `${tab} hidden ${hidden}`);
              await noSideways(page);
              await ctx.close();
            }
          }
        });
        await t.test(`${lang} ${width}: hidden with every app it is here for`, async () => {
          for (const hidden of [["vscode", "copilot-jetbrains"], ["copilot"]]) {
            for (const tab of ["mcp", "skills"]) {
              const { ctx, page } = await open(lang, width, tab, hidden);
              assert.deepEqual(await chips(page, tab), ["claude"], `${tab} hidden ${hidden}`);
              if (tab === "mcp") assert.deepEqual(await byAgent(page), ["claude"], `By agent, hidden ${hidden}`);
              await noSideways(page);
              await ctx.close();
            }
            const { ctx, page } = await open(lang, width, "instructions", hidden);
            assert.equal(await instructionsHidden(page, lang), true, `instructions row tagged hidden, hidden ${hidden}`);
            await ctx.close();
          }
          const { ctx, page } = await open(lang, width, "instructions", ["vscode"]);
          assert.equal(await instructionsHidden(page, lang), false, "not tagged with JetBrains shown");
          await ctx.close();
        });
        await t.test(`${lang} ${width}: Manage agents lists it and hides it`, async () => {
          const posts = [];
          const { ctx, page } = await open(lang, width, "mcp", [], posts);
          await page.locator("#agents .ag-manage-button").click();
          const row = page.locator('#modal .ag-manage-row[data-id="copilot"]');
          await row.waitFor();
          const words = await page.evaluate(() => [t("Hidden"), t("Not hidden"), t("Hide selected")]);
          assert.equal((await row.locator(".ag-manage-name").textContent()).trim(), "GitHub Copilot");
          assert.equal((await row.locator(".ag-manage-state").textContent()).trim(), words[1]);
          // its search finds it by name
          await page.locator("#modal .ag-manage-search").fill("copilot");
          assert.deepEqual(await page.locator("#modal .ag-manage-row").evaluateAll((rs) => rs.map((r) => r.dataset.id)), ["copilot-jetbrains", "copilot"]);
          await row.locator('input[type="checkbox"]').check();
          await page.locator("#modal .bar").getByRole("button", { name: words[2], exact: true }).click();
          await page.waitForFunction(() => document.querySelector('#modal .ag-manage-row[data-id="copilot"] .ag-manage-state')?.textContent === t("Hidden"));
          assert.deepEqual(posts.map((p) => p.hidden), [["copilot"]]);
          await noSideways(page);
          await page.keyboard.press("Escape");
          assert.deepEqual(await chips(page, "mcp"), ["claude"], "its chip gone once hidden");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
