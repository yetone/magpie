// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord: the sheet that adds Magpie Image from the Library's MCP
// Discover showed one chip and +2 under Agents, while the rows outside, after
// ef283c3a05, show All and a chip for every agent on for any of the list's
// items. Every sheet that picks agents for an item of a list now has the
// hand its list's rows have, and a +n opened in it stays open as its chips
// are clicked. Shown here for the MCP and skill Discover sheets and the
// "Add server" sheet, each on its part of the tab (the owner, 12-20: the
// tabs are in parts). One agent is chosen on the Agents page; Codex and
// Windsurf, not chosen, have servers and skills; three more have nothing.
// Chromium and WebKit, in every language, narrow and wide. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/ggbr";
const IDS = ["claude", "codex", "windsurf", "cursor", "gemini", "opencode"];
const NAMES = { claude: "Claude Code", codex: "Codex", cursor: "Cursor", windsurf: "Windsurf", gemini: "Gemini CLI", opencode: "OpenCode" };
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
// only claude is set up
const stateAgents = IDS.map((id, i) => ({ id, name: NAMES[id], path: `~/.${id}/settings.json`, icon: "generic", wired: i < 1, fields: [field(i < 1 ? "m-" + id : "")] }));
const library = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: IDS.map((id) => ({ id, name: NAMES[id], icon: "generic", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/AGENTS.md` })),
  instructions: { shared: "", sets: [], agents: [] },
  servers: [
    { name: "web", transport: "stdio", command: "web-mcp", agents: ["claude", "codex"] },
    { name: "files", transport: "stdio", command: "files-mcp", agents: ["windsurf"] },
  ],
  skills: [
    { name: "mango", kind: "github", source: "https://github.com/acme/kit/tree/main/skills/mango", description: "d", agents: ["codex"] },
    { name: "cherry", kind: "github", source: "https://github.com/acme/kit/tree/main/skills/cherry", description: "d", agents: ["claude", "windsurf"] },
  ],
  foundServers: [], projects: [], foundSkills: [], problems: [],
});
const IMAGE = { id: "magpie-image", name: "magpie-image", title: "Magpie Image", publisher: "Magpie", description: "Generate images.", transport: "stdio", runs: "magpie", featured: true, optIn: true, have: "" };
const PDF = { id: "acme/skills/pdf", name: "pdf", source: "acme/skills", skillId: "pdf", installs: 1200, description: "PDFs" };

function server(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: stateAgents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(library());
    if (url.pathname === "/api/library/market/servers") return json({ items: [structuredClone(IMAGE)] });
    if (url.pathname === "/api/library/market/skills") return json({ items: [structuredClone(PDF)] });
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";
const sheetChips = "#modal .lib-agents";
const chipsOf = (page) => page.locator(sheetChips).first().evaluate((b) => [...b.children].map((c) => c.dataset.agent || c.dataset.members || (c.dataset.more ? "+" + c.dataset.more : c.dataset.all ? "all" : "?")));
const litOf = (page) => page.locator(sheetChips).first().evaluate((b) => [...b.querySelectorAll(".lib-ag[data-agent].on")].map((c) => c.dataset.agent));
// the hand every row of the list has: All, the one chosen, the two the
// list's items are on for, +3
const HAND = ["all", "claude", "codex", "windsurf", "+3"];
const OPEN = ["all", ...IDS];

async function open(browser, lang, width, tab, errors, part) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  await ctx.addInitScript(([tab, part]) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem(tab === "mcp" ? "magpie.mcpPart" : "magpie.skillPart", part); } catch {} }, [tab, part]);
  const page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(e.message));
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.route("http://magpie.test/**", server(lang));
  await page.goto("http://magpie.test/?view=library");
  await page.locator(`${view} .lib-body:not(.lib-skel) :is(.lib-row, .mk-card)`).first().waitFor();
  return { ctx, page };
}
const noSideways = (page) => page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a sheet's agents have the chips and All its list's rows have", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [420, 1100]) {
        await t.test(`${lang} ${width} MCP Discover`, async () => {
          const { ctx, page } = await open(browser, lang, width, "mcp", errors, "discover");
          await page.locator(`${view} .mk[data-market="mcp"] .mk-card[data-id="magpie-image"]`).click();
          await page.locator(`#modal .mk-sheet ${".lib-agents"}`).waitFor();
          // ggbr's sheet: opt in, nothing ticked, and the rows' hand
          assert.deepEqual(await chipsOf(page), HAND);
          assert.deepEqual(await litOf(page), []);

          // +3 opened stays open as a chip is clicked
          await page.locator(`${sheetChips} > .lib-ag.more`).click();
          assert.deepEqual(await chipsOf(page), OPEN);
          await page.locator(`${sheetChips} > .lib-ag[data-agent="cursor"]`).click();
          assert.deepEqual(await chipsOf(page), OPEN);
          assert.deepEqual(await litOf(page), ["cursor"]);
          await page.locator(`${sheetChips} > .lib-ag.all`).click();
          assert.deepEqual(await litOf(page), IDS);
          assert.deepEqual(await noSideways(page), [true, 0]);
          await ctx.close();
        });

        await t.test(`${lang} ${width} Add server`, async () => {
          const { ctx, page } = await open(browser, lang, width, "mcp", errors, "servers");
          await page.locator(`${view} .after-list > button`).first().click();
          await page.locator(sheetChips).first().waitFor();
          assert.deepEqual(await chipsOf(page), HAND);
          assert.deepEqual(await noSideways(page), [true, 0]);
          await ctx.close();
        });

        await t.test(`${lang} ${width} Skills Discover`, async () => {
          const { ctx, page } = await open(browser, lang, width, "skills", errors, "discover");
          await page.locator(`${view} .mk[data-market="skills"] .mk-card[data-id="acme/skills/pdf"]`).click();
          await page.locator(`#modal .mk-sheet .lib-agents`).waitFor();
          assert.deepEqual(await chipsOf(page), HAND);
          assert.deepEqual(await litOf(page), ["claude"]);
          await page.locator(`${sheetChips} > .lib-ag[data-agent="windsurf"]`).click();
          assert.deepEqual(await chipsOf(page), HAND);
          assert.deepEqual(await litOf(page), ["claude", "windsurf"]);
          assert.deepEqual(await noSideways(page), [true, 0]);
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
