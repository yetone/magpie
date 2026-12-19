// Run with Node's test runner and Playwright on the module path; see README.md.
// Library › MCP servers (#10802): each server row has an explicit visible
// "Test" button (while its health text remains clickable), and the "In the
// library" header has a "Test all" button that asks /api/library/mcp/check
// fresh for every server (including unused ones) and paints every row in
// place. Five languages, wide and narrow, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const HOME = "/Users/me";
const fixture = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], foundSkills: [], skills: [], projects: [],
  servers: [
    { name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] },
    { name: "idle", transport: "http", url: "http://127.0.0.1:21455/mcp", agents: [] },
  ],
});

function serve(lang, checks) {
  let pass = 0;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(fixture());
    if (url.pathname === "/api/library/mcp/check") {
      const body = req.postDataJSON();
      let release;
      const held = new Promise((r) => (release = r));
      checks.push({ ...body, release });
      await held;
      pass++;
      const all = {
        files: { state: "ok", tools: pass > 1 ? 15 : 12 },
        idle: { state: "ok", tools: 4 },
      };
      return json({ servers: Object.fromEntries(body.names.map((n) => [n, all[n]])) });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": MCP server rows have visible Test and header has Test all", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1180, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const checks = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("http://magpie.test/**", serve(lang, checks));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-server").first().waitFor();
        const tr = (s, v) => page.evaluate(([x, vars]) => t(x, vars), [s, v]);

        const asked = async (n) => { for (let i = 0; i < 100 && checks.length < n; i++) await page.waitForTimeout(20); assert.equal(checks.length, n); };
        // Startup auto-check checks only in-use server ("files"), not unused ("idle")
        await asked(1);
        assert.deepEqual(checks[0].names, ["files"]);
        checks[0].release();

        const testBtn = (name) => page.locator(`#view-library .lib-server[data-server="${name}"] button.lib-test`);
        const healthBtn = (name) => page.locator(`#view-library .lib-health[data-server="${name}"]`);
        const testAll = page.locator("#view-library .lib-serverhead button.lib-testall");

        await page.waitForFunction(() => !document.querySelector('.lib-test[data-server="files"]')?.disabled);
        assert.equal(await testBtn("files").isVisible(), true);
        assert.equal(await testBtn("idle").isVisible(), true);
        assert.equal(await testAll.isVisible(), true);
        assert.equal((await testBtn("idle").textContent()).trim(), await tr("Test"));
        assert.equal((await testAll.textContent()).trim(), await tr("Test all"));
        assert.equal((await healthBtn("idle").textContent()).trim(), await tr("not checked"));

        // Clicking per-row Test on unused server checks it fresh without opening the editor
        await testBtn("idle").click();
        await asked(2);
        assert.deepEqual({ names: checks[1].names, fresh: checks[1].fresh }, { names: ["idle"], fresh: true });
        assert.equal(await page.locator("#modal .editor").count(), 0, "clicking Test must not open the editor");
        assert.equal(await testBtn("idle").isDisabled(), true);
        assert.equal((await testBtn("idle").textContent()).trim(), await tr("Testing…"));
        checks[1].release();
        await page.waitForFunction(() => !document.querySelector('.lib-test[data-server="idle"]')?.disabled);
        assert.equal((await healthBtn("idle").textContent()).trim(), await tr("{n} tools", { n: 4 }));
        assert.equal((await testBtn("idle").textContent()).trim(), await tr("Test"));

        // Clicking Test all asks fresh for every server in one request and paints all rows
        await testAll.click();
        await asked(3);
        assert.deepEqual({ names: checks[2].names, fresh: checks[2].fresh }, { names: ["files", "idle"], fresh: true });
        assert.equal(await testAll.isDisabled(), true);
        assert.equal((await testAll.textContent()).trim(), await tr("Testing…"));
        assert.equal(await testBtn("files").isDisabled(), true);
        assert.equal(await testBtn("idle").isDisabled(), true);
        checks[2].release();
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-serverhead button.lib-testall")?.disabled);
        assert.equal((await healthBtn("files").textContent()).trim(), await tr("{n} tools", { n: 15 }));
        assert.equal((await testAll.textContent()).trim(), await tr("Test all"));

        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
