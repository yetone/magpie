// Run with Node's test runner and Playwright on the module path; see README.md.
// A user on X: on Library › Instructions, a right-click on an agent's file
// path copies it. The menu is the app's own (row-menu), its first item
// copies the whole path, the home folder written out, and the second shows
// it in the file manager. A path in a stopped WSL distro is only copied:
// showing it would start the distro. The right-click neither opens the row
// nor reveals the file. Chromium and WebKit, every language, wide and
// narrow; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/foobra";
const D = "Ubuntu";
const CC = `${HOME}/.claude/CLAUDE.md`;
const CX = `${HOME}/.codex/AGENTS.md`;
const WSL = "\\\\wsl.localhost\\" + D + "\\home\\me\\.codex\\AGENTS.md";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    { id: "claude", name: "Claude Code", icon: "claude", instructions: CC },
    { id: "codex", name: "Codex", icon: "codex", instructions: CX },
    { id: "codex-wsl", name: "Codex · WSL " + D, icon: "", instructions: WSL, asleep: D },
  ],
  instructions: {
    shared: "Be brief.",
    sets: [{ id: "default", name: "", active: true, text: "Be brief." }],
    agents: [
      { agent: "claude", name: "Claude Code", icon: "claude", path: CC, on: true, extra: "", own: 0 },
      { agent: "codex", name: "Codex", icon: "codex", path: CX, on: false, extra: "", own: 0 },
      { agent: "codex-wsl", name: "Codex · WSL " + D, icon: "", path: WSL, on: false, extra: "", own: 0, asleep: D },
    ],
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};

function server(lang, calls) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: library });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname === "/api/copy" || url.pathname === "/api/library/reveal") {
      calls.push([url.pathname, JSON.parse(req.postData() || "{}")]);
      return route.fulfill({ json: {} });
    }
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const view = "#view-library";
const words = {
  en: { copy: "Copy path", copied: "Path copied" },
  zh: { copy: "复制路径", copied: "已复制路径" },
  "zh-TW": { copy: "複製路徑", copied: "已複製路徑" },
  ja: { copy: "パスをコピー", copied: "パスをコピーしました" },
  de: { copy: "Pfad kopieren", copied: "Pfad kopiert" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a right-click on an instructions file's path copies it whole", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const width of [980, 420]) {
      for (const lang of Object.keys(words)) {
        await t.test(lang + " at " + width, async () => {
          const calls = [];
          const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, calls));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const w = words[lang];
          const row = (name) => page.locator(`${view} .lib-row`, { hasText: name }).first();
          const menu = page.locator(".pop.row-menu");

          const cc = row("Claude Code").locator(".lib-path");
          await cc.waitFor();
          assert.equal(await cc.textContent(), "~/.claude/CLAUDE.md");
          await cc.click({ button: "right" });
          await menu.waitFor();
          const items = menu.locator(".rm-item");
          assert.equal(await items.count(), 2, "copy and show in the file manager");
          assert.equal((await items.nth(0).textContent()).trim(), w.copy);
          // the menu stays on screen at a narrow width
          const box = await menu.boundingBox();
          assert(box.x >= 0 && box.x + box.width <= width + 0.5, `menu off screen: ${JSON.stringify(box)} at ${width}`);
          assert.equal(await page.locator(`${view} .lib-detail[data-detail="agent:claude"]`).count(), 0, "the right-click opened the row");
          assert.deepEqual(calls, [], "the right-click revealed or copied by itself");
          const asked = (p) => page.waitForRequest((r) => new URL(r.url()).pathname === p);
          let sent = asked("/api/copy");
          await items.nth(0).click();
          await menu.waitFor({ state: "detached" });
          assert.deepEqual((await sent).postDataJSON(), { text: CC });
          await page.waitForFunction((want) => document.querySelector("#status")?.textContent === want, w.copied).catch(() => {});
          assert.equal(await page.locator("#status").textContent(), w.copied);
          assert.deepEqual(calls, [["/api/copy", { text: CC }]]);

          // the second item shows it in the file manager
          await row("Codex").locator(".lib-path").click({ button: "right" });
          await menu.waitFor();
          sent = asked("/api/library/reveal");
          await menu.locator(".rm-item").nth(1).click();
          await menu.waitFor({ state: "detached" });
          assert.deepEqual((await sent).postDataJSON(), { path: CX });

          // a stopped distro's path: copy only
          await row("WSL").locator(".lib-path").click({ button: "right" });
          await menu.waitFor();
          assert.equal(await menu.locator(".rm-item").count(), 1, "a stopped distro's path offers to show it");
          sent = asked("/api/copy");
          await menu.locator(".rm-item").first().click();
          assert.deepEqual((await sent).postDataJSON(), { text: WSL });
          assert.equal(calls.filter(([p]) => p === "/api/library/reveal").length, 1, "the stopped distro's path was revealed");

          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
