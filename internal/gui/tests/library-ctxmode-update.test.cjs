// Run with Node's test runner and Playwright on the module path; see README.md.
// KwenSiu on X: Codex's context-mode 2.2.12 hook timed out on Windows, and
// an agent's context-mode stays at the version it was installed at. Each
// agent that has it shows a newer release with Upgrade, which posts
// {agent} to library/ctxmode/update (its own update command); one whose
// version magpie can't read (OpenCode) always has Upgrade, one that is up
// to date or off has none. While it runs, the button says so and the
// agent's switch waits; after, it says to restart, and for Codex to trust
// the new hooks. In every language, both engines, at a phone's width too.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/kwen";
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const view = (codex) => ({
  stats: { calls: 0, produced: 0, returned: 0, saved: 0, projects: 0 },
  node: "24.15.0", nodeMin: "24.15.0", nodeOK: true, url: "https://github.com/mksglu/context-mode", latest: "2.2.17",
  agents: [
    { id: "claude", name: "Claude Code", icon: "", on: true, version: "2.2.17" },
    { id: "codex", name: "Codex", icon: "", on: true, version: codex },
    { id: "gemini", name: "Gemini CLI", icon: "", on: false },
    { id: "opencode", name: "OpenCode", icon: "", on: true },
  ],
});

function server(lang, calls, hold) {
  let codex = "2.2.12";
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/ctxmode/update") {
      const c = req.postDataJSON();
      calls.push(c);
      await hold.promise;
      if (c.agent === "codex") codex = "2.2.17";
      return route.fulfill({ json: { ...view(codex), restart: [c.agent] } });
    }
    if (url.pathname === "/api/library/ctxmode") return route.fulfill({ json: view(codex) });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { url: "http://127.0.0.1:3425", running: true, window: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { out: "v2.2.17 is out", up: "Upgrade", busy: "Upgrading…", codex: "context-mode is updated for Codex — restart it, then trust its new hooks: “Trust all and continue”, or /hooks", oc: "context-mode is updated for OpenCode — restart it to use it" },
  zh: { out: "v2.2.17 可升级", up: "升级", busy: "升级中…", codex: "Codex 的 context-mode 已升级 — 重启后信任新的 hooks：选“Trust all and continue”，或输入 /hooks", oc: "OpenCode 的 context-mode 已升级 — 重启后生效" },
  "zh-TW": { out: "v2.2.17 可升級", up: "升級", busy: "升級中…", codex: "Codex 的 context-mode 已升級 — 重啟後信任新的 hooks：選「Trust all and continue」，或輸入 /hooks", oc: "OpenCode 的 context-mode 已升級 — 重啟後生效" },
  ja: { out: "v2.2.17 公開済み", up: "アップグレード", busy: "アップグレード中…", codex: "Codex の context-mode をアップグレードしました — 再起動して新しいフックを信頼してください（「Trust all and continue」か /hooks）", oc: "OpenCode の context-mode をアップグレードしました — 再起動すると使えます" },
  de: { out: "v2.2.17 ist da", up: "Aktualisieren", busy: "Wird aktualisiert…", codex: "context-mode ist für Codex aktualisiert — starte ihn neu und vertraue den neuen Hooks: „Trust all and continue“ oder /hooks", oc: "context-mode ist für OpenCode aktualisiert — starte ihn neu, um es zu nutzen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": context-mode is upgraded for each agent with its own command", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 380]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = words[lang], calls = [];
        let release;
        const hold = { promise: new Promise((r) => { release = r; }) };
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "ctxmode"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", server(lang, calls, hold));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-ctx").waitFor();
        const row = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: new RegExp(`^${name}$`) }) });
        const up = (name) => row(name).locator(".lib-ctx-update");
        await row("Codex").getByRole("switch").waitFor();

        // behind: the release and Upgrade; up to date or off: neither;
        // a version magpie can't read: Upgrade alone
        assert.equal(await row("Codex").locator(".lib-new").textContent(), w.out);
        assert.equal((await up("Codex").textContent()).trim(), w.up);
        for (const name of ["Claude Code", "Gemini CLI"]) {
          assert.equal(await up(name).count(), 0, name);
          assert.equal(await row(name).locator(".lib-new").count(), 0, name);
        }
        assert.equal(await row("OpenCode").locator(".lib-new").count(), 0);
        assert.equal((await up("OpenCode").textContent()).trim(), w.up);
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        for (const name of ["Codex", "OpenCode"]) {
          const b = await up(name).boundingBox(), r = await row(name).boundingBox();
          assert(b && b.x >= r.x && b.x + b.width <= r.x + r.width + 0.5, `${name}'s Upgrade is outside its row at ${width}px`);
        }

        await up("Codex").click();
        await page.waitForFunction(() => document.querySelector("#view-library .lib-ctx-update")?.disabled);
        assert.equal((await up("Codex").textContent()).trim(), w.busy);
        assert.equal(await up("Codex").isDisabled(), true);
        assert.equal(await row("Codex").getByRole("switch").isDisabled(), true);
        assert.equal(await row("Codex").locator(".lib-new").count(), 0);
        release();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.codex).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.codex);
        // at the latest now: neither
        assert.equal(await up("Codex").count(), 0);
        assert.equal(await row("Codex").locator(".lib-new").count(), 0);
        assert.equal(await row("Codex").getByRole("switch").isDisabled(), false);

        await up("OpenCode").click();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.oc).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.oc);
        assert.deepEqual(calls, [{ agent: "codex" }, { agent: "opencode" }]);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
