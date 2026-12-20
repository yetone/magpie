// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord: Library › Skills › In your agents showed two Antigravity
// icons on one skill. Antigravity's app and agy, its CLI, read the very
// same ~/.gemini/config/skills folder (and mcp_config.json), so a skill
// found there is both agents', and each got an icon of its own, the same
// picture twice. A row of what agents have now shows twins as one icon,
// titled with both names: a found skill (its agents and its copies), an
// agent's own skill by a library skill's name, a skill new in a repository,
// and a found MCP server. agy in a WSL distro reads a folder of its own:
// it keeps its own icon. What a row does still names each agent. Both
// engines, every language, 980px and 420px. Found rows are in the Skills
// and MCP tabs' In your agents part, a skill new in a repository in In the
// library. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const HOME = "/Users/mo";
const CFG = `${HOME}/.gemini/config`;
const WSL = "agy@wsl:Ubuntu";
const both = "Antigravity · Antigravity CLI";
const fixture = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
    { id: "agy", name: "Antigravity CLI", icon: "antigravity-color", skills: `${CFG}/skills`, mcp: `${CFG}/mcp_config.json`, sameSkills: ["antigravity"], sameMCP: ["antigravity"] },
    { id: "antigravity", name: "Antigravity", icon: "antigravity-color", skills: `${CFG}/skills`, mcp: `${CFG}/mcp_config.json`, sameSkills: ["agy"], sameMCP: ["agy"] },
    { id: WSL, name: "Antigravity CLI · WSL Ubuntu", icon: "antigravity-color", skills: "\\\\wsl.localhost\\Ubuntu\\home\\mo\\.gemini\\config\\skills", mcp: "\\\\wsl.localhost\\Ubuntu\\home\\mo\\.gemini\\config\\mcp_config.json" },
  ],
  instructions: { agents: [], sets: [] }, problems: [], projects: [],
  servers: [{ name: "fs", transport: "stdio", command: "npx", args: ["-y", "fs"], agents: ["claude"] }],
  skills: [{ name: "pdf", kind: "folder", description: "Read PDFs", source: `${HOME}/skills/pdf`, agents: ["claude"] }],
  foundSkills: [
    // ggbr's: one folder both read
    { name: "lint", description: "Lint twins", agents: ["antigravity", "agy"] },
    // the twins hold a copy of Claude Code's
    { name: "fmt", description: "Format copies", agents: ["claude"], copies: ["agy", "antigravity"] },
    // agy in WSL has a folder of its own: two icons, rightly
    { name: "wsl", description: "Two folders", agents: ["agy", "antigravity"], copies: [WSL] },
  ],
  sameNameSkills: [{ name: "pdf", description: "Their own PDFs", agents: ["agy", "antigravity"], path: `${CFG}/skills/pdf` }],
  newSkills: [{ id: "https://github.com/o/r/tree/main/new", name: "new", description: "New in the repository", kind: "github", repo: "o/r", path: "new", agents: ["agy", "antigravity"] }],
  foundServers: [
    { server: { name: "gh", transport: "stdio", command: "gh", args: ["mcp"], agents: ["antigravity", "agy"] } },
    { server: { name: "web", transport: "stdio", command: "web", args: [], agents: ["claude", "agy", "antigravity"] } },
  ],
});

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(fixture());
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname.startsWith("/api/library/market/")) return json({ items: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// each icon of a row: its picture and its title
const icons = (row) => row.locator(".lib-have > *").evaluateAll((xs) => xs.map((x) => [x.dataset.icon, x.title]));

const sideways = (page) => page.evaluate(() => {
  const w = document.documentElement.clientWidth;
  const over = [];
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-row")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": twins are one icon in the rows of what agents have", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    const open = async (lang, width, tab, errors) => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      // what agents have is in the In your agents part
      await ctx.addInitScript((x) => { try { localStorage.setItem("magpie.libTab", x); localStorage.setItem("magpie.mcpPart", "found"); localStorage.setItem("magpie.skillPart", "found"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      return { ctx, page, v: page.locator("#view-library") };
    };
    const row = (v, sel, text) => v.locator(sel, { hasText: text }).filter({ has: v.page().locator(".lib-have") }).first();
    const AG = "antigravity-color", CC = "claudecode-color";

    for (const width of [980, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px skills`, async () => {
        const errors = [];
        const { ctx, page, v } = await open(lang, width, "skills", errors);
        const copy = (name) => name + " — " + tr(lang, "{agents} has the very same files; bringing it in gives it the library's, its copy kept with the backups", { agents: name });
        const lint = row(v, ".lib-found", "Lint twins");
        await lint.waitFor();
        assert.deepEqual(await icons(lint), [[AG, both]], "found in the one folder both read");
        assert.deepEqual(await icons(row(v, ".lib-found", "Format copies")), [[CC, "Claude Code"], [AG, copy(both)]], "the twins' copy");
        assert.deepEqual(await icons(row(v, ".lib-found", "Two folders")), [[AG, both], [AG, copy("Antigravity CLI · WSL Ubuntu")]], "WSL's own folder");
        assert.deepEqual(await icons(row(v, ".lib-samename", "Their own PDFs")), [[AG, both]], "their own by a library skill's name");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), true, "sideways scroll");
        assert.deepEqual(await sideways(page), [], "past the row's edge");
        // a skill new in a repository is in the In the library part
        await v.locator('.lib-skillparts .opt[data-seg="library"]').click();
        const fresh = row(v, ".lib-newskill", "New in the repository");
        await fresh.waitFor();
        assert.deepEqual(await icons(fresh), [[AG, both]], "new in its repository");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), true, "sideways scroll");
        assert.deepEqual(await sideways(page), [], "past the row's edge");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
      await t.test(`${lang} ${width}px mcp`, async () => {
        const errors = [];
        const { ctx, page, v } = await open(lang, width, "mcp", errors);
        const gh = row(v, ".lib-row", "gh mcp");
        await gh.waitFor();
        assert.deepEqual(await icons(gh), [[AG, both]], "a server in the one file both read");
        assert.deepEqual(await icons(row(v, ".lib-row", "web")), [[CC, "Claude Code"], [AG, both]], "with Claude Code's");
        assert.deepEqual(await sideways(page), [], "past the row's edge");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
