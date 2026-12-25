// Run with Node's test runner and Playwright on the module path; see README.md.
// 999gml269557 on X: several Node.js installed, and context-mode's tab said
// only that Node.js was too old. One that is new enough is used by itself
// now (ctxmode_node.go); with none, the tab names those that are here and
// where. An agent that runs context-mode on the terminal's own (Pi) says so
// in its row, and can be switched off but not on. In every language, both
// engines, at a phone's width too. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { expectStatus } = require("./reader.cjs");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/g";
const nvm = (v) => `${HOME}/.nvm/versions/node/v${v}/bin/node`;
const lib = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const row = (id, name, on, more) => ({ id, name, icon: "", on, ...more });
const views = {
  // none will do
  old: () => ({
    node: "22.22.0", nodeMin: "24.15.0", nodeOK: false,
    nodes: [{ version: "22.22.0", path: nvm("22.22.0") }, { version: "20.19.4", path: "/opt/homebrew/opt/node@20/bin/node" }, { version: "20.9.0", path: nvm("20.9.0") }, { version: "18.20.8", path: nvm("18.20.8") }],
    agents: [row("claude", "Claude Code", false), row("pi", "Pi", false)],
  }),
  // one will, but it isn't the terminal's
  pi: (on) => ({ node: "24.15.0", nodeMin: "24.15.0", nodeOK: true, agents: [row("claude", "Claude Code", false), row("pi", "Pi", on.pi, { oldNode: "22.22.0" })] }),
};

function server(lang, view, on, calls) {
  const json = () => ({ url: "https://github.com/mksglu/context-mode", stats: { calls: 0, produced: 0, returned: 0, saved: 0, projects: 0 }, ...views[view](on) });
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
        on[c.agent] = c.on;
      }
      return route.fulfill({ json: json() });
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
  en: { old: "context-mode runs on Node.js 24.15.0 or later, and this computer has Node.js 22.22.0 (~/.nvm/versions/node/v22.22.0/bin/node), 20.19.4 (/opt/homebrew/opt/node@20/bin/node), 20.9.0 (~/.nvm/versions/node/v20.9.0/bin/node) (and 1 more). Update it, then Check again.", off: "context-mode is off for Pi — restart it to see it", tag: "Node.js is too old", why: "Pi runs context-mode on the Node.js your terminal uses, which is 22.22.0. It needs 24.15.0 or later." },
  zh: { old: "context-mode 需要 Node.js 24.15.0 或更高版本，而本机是 Node.js 22.22.0 (~/.nvm/versions/node/v22.22.0/bin/node)、20.19.4 (/opt/homebrew/opt/node@20/bin/node)、20.9.0 (~/.nvm/versions/node/v20.9.0/bin/node) （另有 1 项）。请升级，然后点“重新检测”。", off: "Pi 已关闭 context-mode — 重启后生效", tag: "Node.js 版本过低", why: "Pi 用终端里的 Node.js 运行 context-mode，现在是 22.22.0，而它需要 24.15.0 或更高版本。" },
  "zh-TW": { old: "context-mode 需要 Node.js 24.15.0 或更新版本，而本機是 Node.js 22.22.0 (~/.nvm/versions/node/v22.22.0/bin/node)、20.19.4 (/opt/homebrew/opt/node@20/bin/node)、20.9.0 (~/.nvm/versions/node/v20.9.0/bin/node) （另有 1 項）。請升級，然後按「重新檢測」。", off: "Pi 已關閉 context-mode — 重啟後生效", tag: "Node.js 版本過低", why: "Pi 用終端機裡的 Node.js 執行 context-mode，現在是 22.22.0，而它需要 24.15.0 或更新版本。" },
  ja: { old: "context-mode には Node.js 24.15.0 以降が必要ですが、このコンピュータの Node.js は 22.22.0 (~/.nvm/versions/node/v22.22.0/bin/node)、20.19.4 (/opt/homebrew/opt/node@20/bin/node)、20.9.0 (~/.nvm/versions/node/v20.9.0/bin/node) （ほか 1 件） です。更新してから、「再確認」を押してください。", off: "Pi で context-mode をオフにしました — 再起動すると反映されます", tag: "Node.js が古すぎます", why: "Pi はターミナルの Node.js で context-mode を実行します。現在は 22.22.0 ですが、24.15.0 以降が必要です。" },
  de: { old: "context-mode braucht Node.js 24.15.0 oder neuer, und dieser Computer hat Node.js 22.22.0 (~/.nvm/versions/node/v22.22.0/bin/node), 20.19.4 (/opt/homebrew/opt/node@20/bin/node), 20.9.0 (~/.nvm/versions/node/v20.9.0/bin/node) (und 1 weitere). Aktualisiere es und tippe dann auf Erneut prüfen.", off: "context-mode ist für Pi aus — starte ihn neu, damit es wirkt", tag: "Node.js ist zu alt", why: "Pi führt context-mode mit dem Node.js deines Terminals aus, und das ist 22.22.0. Es braucht 24.15.0 oder neuer." },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": context-mode names the Node.js that are too old", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 380]) for (const view of ["old", "pi"]) {
      await t.test(`${lang} at ${width}px, ${view}`, async () => {
        const w = words[lang], calls = [], on = { pi: true };
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "ctxmode"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, view, on, calls));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-ctx").waitFor();
        const at = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: new RegExp(`^${name}$`) }) });
        const sw = (name) => at(name).getByRole("switch");
        await sw("Claude Code").waitFor();
        if (view === "old") {
          assert.equal(await v.locator(".lib-ctx-node").textContent(), w.old);
          assert.equal(await sw("Claude Code").isDisabled(), true);
          assert.equal(await v.locator(".lib-tag").count(), 0);
        } else {
          assert.equal(await v.locator(".lib-ctx-node").count(), 0);
          assert.equal(await sw("Claude Code").isDisabled(), false);
          assert.equal(await at("Claude Code").locator(".lib-tag").count(), 0);
          const tag = at("Pi").locator(".lib-tag.warn");
          assert.equal((await tag.textContent()).trim(), w.tag);
          assert.equal(await tag.getAttribute("title"), w.why);
          // off always works; on again doesn't
          await sw("Pi").click();
          await expectStatus(page, w.off);
          assert.equal(await sw("Pi").getAttribute("aria-checked"), "false");
          assert.equal(await sw("Pi").isDisabled(), true);
          assert.deepEqual(calls, [{ agent: "pi", on: false }]);
        }
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
