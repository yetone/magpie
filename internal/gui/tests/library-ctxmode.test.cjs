// Run with Node's test runner and Playwright on the module path; see README.md.
// KwenSiu on X: context-mode beside RTK and billion-context in the
// Library. Its tab lists the agents it can be given, each with a switch
// that posts {agent, on} and says to restart it; with a Node.js older
// than context-mode runs on, the card says so with Check again, and an
// agent that has it can still be switched off while one that hasn't can't
// be switched on. In every language, both engines, at a phone's width
// too. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/kwen";
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const view = (node, on) => ({
  node, nodeMin: "24.15.0", nodeOK: node === "24.15.0", url: "https://github.com/mksglu/context-mode",
  agents: [
    { id: "claude", name: "Claude Code", icon: "", on: on.has("claude") },
    { id: "codex", name: "Codex", icon: "", on: on.has("codex") },
    { id: "gemini", name: "Gemini CLI", icon: "", on: on.has("gemini") },
  ],
});

function server(lang, node, calls) {
  const on = new Set(["codex"]);
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/ctxmode") {
      if (req.method() === "POST") {
        const c = req.postDataJSON();
        calls.push(c);
        if (c.on) on.add(c.agent);
        else on.delete(c.agent);
        return route.fulfill({ json: { ...view(node, on), restart: [c.agent] } });
      }
      return route.fulfill({ json: view(node, on) });
    }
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
  en: { on: "context-mode is on for Claude Code — restart it to use it", off: "context-mode is off for Codex — restart it to see it", old: "context-mode runs on Node.js 24.15.0 or later, and this computer has Node.js 22.22.0", again: "Check again", get: "Get context-mode" },
  zh: { on: "Claude Code 已打开 context-mode — 重启后生效", off: "Codex 已关闭 context-mode — 重启后生效", old: "context-mode 需要 Node.js 24.15.0 或更高版本，而本机是 Node.js 22.22.0", again: "重新检测", get: "获取 context-mode" },
  "zh-TW": { on: "Claude Code 已開啟 context-mode — 重啟後生效", off: "Codex 已關閉 context-mode — 重啟後生效", old: "context-mode 需要 Node.js 24.15.0 或更新版本，而本機是 Node.js 22.22.0", again: "重新檢測", get: "取得 context-mode" },
  ja: { on: "Claude Code で context-mode をオンにしました — 再起動すると使えます", off: "Codex で context-mode をオフにしました — 再起動すると反映されます", old: "context-mode には Node.js 24.15.0 以降が必要ですが、このコンピュータの Node.js は 22.22.0 です", again: "再確認", get: "context-mode を入手" },
  de: { on: "context-mode ist für Claude Code an — starte ihn neu, um es zu nutzen", off: "context-mode ist für Codex aus — starte ihn neu, damit es wirkt", old: "context-mode braucht Node.js 24.15.0 oder neuer, und dieser Computer hat Node.js 22.22.0", again: "Erneut prüfen", get: "context-mode holen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": context-mode is switched on and off for each agent", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 380]) for (const node of ["24.15.0", "22.22.0"]) {
      await t.test(`${lang} at ${width}px, Node.js ${node}`, async () => {
        const w = words[lang], calls = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "ctxmode"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, node, calls));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        // the tab sits beside billion-context's, named as context-mode names itself
        const tabBtn = v.locator('.lib-tabs button[data-seg="ctxmode"]');
        await tabBtn.waitFor({ state: "attached" });
        assert.equal((await tabBtn.textContent()).trim(), "context-mode");
        const segs = await v.locator(".lib-tabs button").evaluateAll((bs) => bs.map((b) => b.dataset.seg));
        assert.equal(segs.indexOf("ctxmode"), segs.indexOf("bili") + 1, segs.join());
        const card = v.locator(".lib-ctx");
        await card.waitFor();
        assert.equal(await card.getByRole("button", { name: w.get, exact: true }).count(), 1);

        const row = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: new RegExp(`^${name}$`) }) });
        const sw = (name) => row(name).getByRole("switch");
        await sw("Claude Code").waitFor();

        if (node === "22.22.0") {
          const p = card.locator(".lib-ctx-node");
          assert((await p.textContent()).startsWith(w.old), await p.textContent());
          assert.equal(await card.getByRole("button", { name: w.again, exact: true }).count(), 1);
          // nothing switched on with a Node.js context-mode can't run on
          assert.equal(await sw("Claude Code").isDisabled(), true);
          assert.equal(await sw("Codex").isDisabled(), false);
        } else {
          assert.equal(await card.locator(".lib-ctx-node").count(), 0);
          assert.equal(await card.getByRole("button", { name: w.again, exact: true }).count(), 0);
          await sw("Claude Code").click();
          await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.on).catch(() => {});
          assert.equal(await page.locator("#status").textContent(), w.on);
          assert.equal(await sw("Claude Code").getAttribute("aria-checked"), "true");
        }
        await sw("Codex").click();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.off).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.off);
        assert.deepEqual(calls, node === "22.22.0" ? [{ agent: "codex", on: false }] : [{ agent: "claude", on: true }, { agent: "codex", on: false }]);
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
