// Run with Node's test runner and Playwright on the module path; see README.md.
// A server shown as not working is asked about again (李飞 on Discord: a
// local HTTP server another app starts three minutes after magpie stayed
// "connection refused" in the Library while every call through the router
// worked, and only a restart of magpie changed it). While the MCP tab is
// open the page asks again every 20s, quietly: the row keeps what it shows
// until the answer comes and isn't painted "checking…"; the gateway says
// whether the failure's wait is over. Coming back to the tab asks it
// fresh. A server that works isn't asked again. In English and Chinese, on
// Chromium and WebKit, at 980px and 420px. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const HOME = "/Users/lf";
const fixture = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, projectMCP: ".mcp.json" }],
  instructions: { agents: [], sets: [] }, foundServers: [], foundSkills: [], skills: [], projects: [],
  servers: [
    { name: "late", transport: "http", url: "http://127.0.0.1:21454/mcp", agents: ["claude"] },
    { name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] },
  ],
});

// checks holds each check asked for; a check's answer waits for release()
function server(lang, checks, up) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: fixture() });
    if (url.pathname === "/api/library/mcp/check") {
      const body = req.postDataJSON();
      let release;
      const held = new Promise((r) => (release = r));
      checks.push({ ...body, release });
      await held;
      const late = up.now
        ? { state: "ok", tools: 43 }
        : { state: "error", why: "refused", detail: 'Post "http://127.0.0.1:21454/mcp": dial tcp 127.0.0.1:21454: connect: connection refused' };
      const all = { late, files: { state: "ok", tools: 12 } };
      return route.fulfill({ json: { servers: Object.fromEntries(body.names.map((n) => [n, all[n]])) } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { refused: "connection refused", ok: "43 tools", skills: "Skills" },
  zh: { refused: "连接被拒绝", ok: "43 个工具", skills: "技能" },
};

const LANGS = (process.env.LANGS || "en,zh").split(",");
const WIDTHS = (process.env.WIDTHS || "980,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a server that wasn't working is asked about again", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });

    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = words[lang], checks = [], up = { now: false };
        const ctx = await browser.newContext({ viewport: { width, height: 700 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.clock.install();
        await page.route("http://magpie.test/**", server(lang, checks, up));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
        const status = (name) => page.locator(`#view-library .lib-health[data-server="${name}"]`);
        const asked = async (n) => { for (let i = 0; i < 100 && checks.length < n; i++) await page.waitForTimeout(20); assert.equal(checks.length, n, "checks asked"); };
        // the text a row showed at any time while a check was held
        await page.evaluate(() => {
          window.__seen = new Set();
          new MutationObserver(() => { const b = document.querySelector('.lib-health[data-server="late"]'); if (b) window.__seen.add(b.textContent); })
            .observe(document.querySelector("#view-library"), { subtree: true, childList: true, characterData: true });
        });

        // at start, nothing listening at its address yet
        await asked(1);
        checks[0].release();
        await page.waitForFunction((x) => document.querySelector('.lib-health[data-server="late"]')?.textContent === x, w.refused);
        assert.equal(await status("files").textContent(), lang === "en" ? "12 tools" : "12 个工具");

        // 20s on: asked again quietly, the failed one alone, not fresh; the
        // row keeps "connection refused" while it is asked
        await page.evaluate(() => window.__seen.clear());
        await page.clock.fastForward(21000);
        await asked(2);
        assert.deepEqual({ names: checks[1].names, fresh: checks[1].fresh }, { names: ["late"], fresh: false });
        assert.equal(await status("late").textContent(), w.refused);
        checks[1].release();
        await page.waitForTimeout(100);
        assert.deepEqual([...await page.evaluate(() => [...window.__seen])].filter((x) => x !== w.refused), [], "the row was painted something else meanwhile");

        // back to the page, or to its MCP tab where the tabs show, after
        // a while: asked fresh
        const back = async (leave, come) => {
          await leave.click();
          await page.clock.fastForward(11000);
          const before = checks.length;
          await come.click();
          await asked(before + 1);
          assert.deepEqual({ names: checks[before].names, fresh: checks[before].fresh }, { names: ["late"], fresh: true });
          checks[before].release();
          await page.waitForTimeout(100);
          assert.equal(await status("late").textContent(), w.refused);
        };
        await back(page.locator('button[data-view="providers"]'), page.locator('button[data-view="library"]'));
        const skills = page.locator(":is(#view-library .lib-tabs .opt, .nav-s):visible", { hasText: w.skills });
        if (width > 600) assert.ok(await skills.count(), "no Skills tab to click");
        if (await skills.count()) await back(skills.first(), page.locator(":is(#view-library .lib-tabs .opt, .nav-s):visible", { hasText: /MCP/ }).first());

        // the other app's server is up now: the next quiet ask shows it
        // working, with no restart, no click, no "checking…"
        up.now = true;
        await page.evaluate(() => window.__seen.clear());
        const n = checks.length;
        await page.clock.fastForward(21000);
        await asked(n + 1);
        assert.deepEqual(checks[n].names, ["late"]);
        checks[n].release();
        await page.waitForFunction((x) => document.querySelector('.lib-health[data-server="late"]')?.textContent === x, w.ok);
        assert.deepEqual([...await page.evaluate(() => [...window.__seen])].filter((x) => x !== w.refused && x !== w.ok), []);

        // working, it isn't asked about again
        const m = checks.length;
        await page.clock.fastForward(61000);
        await page.waitForTimeout(150);
        assert.equal(checks.length, m, "a working server was asked about again");
        await ctx.close();
      });
    }
  });
}
