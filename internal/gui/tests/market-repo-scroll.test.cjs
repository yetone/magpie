// Run with Node's test runner and Playwright on the module path; see README.md.
// #8426: in Library > Skills > Discover, opening a repository's skills and
// ticking or clearing one redrew the sheet and sent its skill list back to the
// top. The row's change now keeps the list's scroll. Chromium, WebKit, every
// language. No backend: the API is faked here. A tick's change runs at once,
// so the scroll is read right after it, with no wait.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const SOURCE = "acme/skills";
const items = Array.from({ length: 24 }, (_, i) => ({
  id: `${SOURCE}/skill-${i}`,
  name: `skill-${i}`,
  source: SOURCE,
  skillId: `skill-${i}`,
  installs: 24 - i,
  icon: "",
  description: `Skill number ${i}`,
}));
const candidates = items.map((x, i) => ({
  name: x.name,
  path: `skills/${x.name}`,
  description: `Skill number ${i}`,
}));

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json({
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
      instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    });
    if (url.pathname === "/api/library/market/skills") return json({ items });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/skills/probe") return json({ source: SOURCE, kind: "github", candidates });
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: ticking a repository skill keeps the skill list's scroll`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 620, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "discover"); } catch {} });
      await page.goto("http://magpie.test/?view=library");
      const repo = page.locator('#view-library .mk-card[data-id="repo:acme/skills"]');
      await repo.click();
      const sheet = page.locator("#modal .mk-reposheet");
      await page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 24);
      const list = sheet.locator(".lib-picks");
      const row = list.locator(".lib-pick").filter({ hasText: "skill-18" });
      await list.evaluate((e) => { e.scrollTop = e.scrollHeight; });
      const before = await list.evaluate((e) => Math.round(e.scrollTop));
      assert(before > 100, `the list must already be scrolled: ${before}`);

      const tick = row.locator("input");
      assert.equal(await tick.isChecked(), true);
      await tick.evaluate((e) => e.click());
      assert.equal(await row.locator("input").isChecked(), false);
      assert.equal(await list.evaluate((e) => Math.round(e.scrollTop)), before, "clearing one moved the list");

      await row.locator("input").evaluate((e) => e.click());
      assert.equal(await row.locator("input").isChecked(), true);
      assert.equal(await list.evaluate((e) => Math.round(e.scrollTop)), before, "ticking one moved the list");
      assert.deepEqual(errors, []);
      await context.close();
    });
  }
}
