// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord: Antigravity's app and agy, its CLI, read the very same
// skills folder and MCP file (~/.gemini/config), so the Library shows
// them as one chip, named Antigravity: lit when they have it, and a click
// gives it to both or takes it from both. With the app alone it is the
// app's own chip, as before. MCP and skills, 980px and 420px, every
// language, both engines, each on its In the library part. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mo";
const CFG = `${HOME}/.gemini/config`;
let alone = false;
const fixture = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
    ...(alone ? [] : [{ id: "agy", name: "Antigravity CLI", icon: "antigravity-color", skills: `${CFG}/skills`, mcp: `${CFG}/mcp_config.json`, sameSkills: ["antigravity"], sameMCP: ["antigravity"] }]),
    { id: "antigravity", name: "Antigravity", icon: "antigravity-color", skills: `${CFG}/skills`, mcp: `${CFG}/mcp_config.json`, ...(alone ? {} : { sameSkills: ["agy"], sameMCP: ["agy"] }) },
  ],
  instructions: { agents: [], sets: [] }, foundSkills: [], problems: [], foundServers: [], projects: [],
  servers: [{ name: "fs", transport: "stdio", command: "npx", args: ["-y", "fs"], agents: ["claude"] }],
  skills: [{ name: "pdf", kind: "folder", description: "Read PDFs", source: `${HOME}/skills/pdf`, agents: alone ? ["antigravity"] : ["agy", "antigravity"] }],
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

function server(lang, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(fixture());
    if ((url.pathname === "/api/library/servers/agents" || url.pathname === "/api/library/skills/agents") && req.method() === "POST") {
      posts.push({ path: url.pathname, ...req.postDataJSON() });
      return json({ ...fixture(), result: { problems: [] } });
    }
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

const sideways = (page) => page.evaluate(() => {
  const w = document.documentElement.clientWidth;
  const over = [];
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-row, #view-library .lib-agents")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Antigravity's app and CLI are one chip on Skills and MCP", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    const open = async (lang, width, tab, posts, errors) => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      await ctx.addInitScript((x) => { try { localStorage.setItem("magpie.libTab", x); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      const v = page.locator("#view-library");
      const row = tab === "mcp" ? v.locator('.lib-server[data-server="fs"]') : v.locator(".lib-row", { hasText: "Read PDFs" }).first();
      await row.locator(".lib-agents").waitFor();
      return { ctx, page, row };
    };
    const posted = (page) => page.waitForResponse((r) => /\/api\/library\/(servers|skills)\/agents$/.test(new URL(r.url()).pathname) && r.request().method() === "POST");

    for (const width of [980, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const tab of ["mcp", "skills"]) {
      await t.test(`${lang} ${width}px ${tab}`, async () => {
        alone = false;
        const errors = [], posts = [];
        const { ctx, page, row } = await open(lang, width, tab, posts, errors);
        // one chip for both, none of their own
        for (const id of ["agy", "antigravity"]) assert.equal(await row.locator(`.lib-ag[data-agent="${id}"]`).count(), 0, `${tab}: ${id} has a chip of its own`);
        const chip = row.locator('.lib-ag[data-members="agy\tantigravity"]');
        assert.equal(await chip.count(), 1, `${tab}: no one chip for both`);
        const on = tab === "skills";
        assert.equal(await chip.getAttribute("aria-pressed"), on ? "true" : "false");
        assert.equal(await chip.evaluate((c) => c.classList.contains("some")), false, "half lit");
        const tip = on ? tr(lang, "{agent} has it — click to take it away", { agent: "Antigravity" }) : tr(lang, "Give it to {agent}", { agent: "Antigravity" });
        assert.deepEqual((await chip.getAttribute("title")).split("\n"), [tip, tr(lang, "{agents} read the same files: this one switch is for all of them", { agents: "Antigravity CLI, Antigravity" })]);
        assert.equal(await chip.getAttribute("aria-haspopup"), null, "opens a menu");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), true, "sideways scroll");
        assert.deepEqual(await sideways(page), [], "past the row's edge");

        // a click gives it to both, or takes it from both
        let sent = posted(page);
        await chip.click();
        await sent;
        assert.equal(posts.length, 1, "nothing posted");
        assert.equal(posts[0].path, tab === "mcp" ? "/api/library/servers/agents" : "/api/library/skills/agents");
        assert.deepEqual([...posts[0].agents].sort(), on ? [] : ["agy", "antigravity", "claude"]);
        // the others' chips work as before
        sent = posted(page);
        await row.locator('.lib-ag[data-agent="claude"]').click();
        await sent;
        assert.equal(posts.length, 2);
        assert.equal(posts[1].agents.includes("claude"), !(tab === "mcp"), "Claude Code's chip");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    await t.test("the app alone has its own chip", async () => {
      alone = true;
      const errors = [], posts = [];
      for (const tab of ["mcp", "skills"]) {
        const { ctx, row } = await open("en", 980, tab, posts, errors);
        assert.equal(await row.locator(".lib-ag[data-members]").count(), 0, `${tab}: a group chip`);
        const chip = row.locator('.lib-ag[data-agent="antigravity"]');
        assert.equal(await chip.count(), 1, `${tab}: no chip for the app`);
        assert.equal(await chip.getAttribute("aria-pressed"), tab === "skills" ? "true" : "false");
        assert.equal(await chip.getAttribute("title"), tab === "skills" ? "Antigravity has it — click to take it away" : "Give it to Antigravity");
        await ctx.close();
      }
      alone = false;
      assert.deepEqual(errors, []);
    });
  });
}
