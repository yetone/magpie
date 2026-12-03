// Run with Node's test runner and Playwright on the module path; see README.md.
// Oxidane1 on X: Claude Code in WSL couldn't have billion-context from a
// magpie on Windows. An agent in a WSL distro is listed, with its distro's
// own billion-context in a card of its own: one not installed there has
// Install billion-context in WSL <distro> (npm, run in the distro), and the
// agent's switch waits for it; a distro without a Node.js billion-context
// runs on says so, with what to do and no install; one that isn't running
// says so, and its agents' switches are off limits, since magpie never
// starts it; Hermes in WSL, whose lane is this computer's bili start, says
// why it can't be switched. In every language, both engines, at a phone's
// width too. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "C:\\Users\\ox";
const lib = () => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}\\.claude\\skills`, mcp: `${HOME}\\.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const INSTALL = "npm install -g billion-context --prefix=~/.local";
const biliView = (installed) => ({
  path: `${HOME}\\AppData\\Roaming\\npm\\bili.cmd`, version: "0.1.218", url: "https://github.com/billion-context",
  agents: [
    { id: "claude", name: "Claude Code", icon: "", on: false },
    { id: "claude@wsl:Ubuntu", name: "Claude Code · WSL Ubuntu", icon: "", on: false, wsl: "Ubuntu" },
    { id: "hermes@wsl:Ubuntu", name: "Hermes Agent · WSL Ubuntu", icon: "", on: false, wsl: "Ubuntu", noLane: true },
    { id: "pi@wsl:Debian", name: "Pi · WSL Debian", icon: "", on: false, wsl: "Debian" },
    { id: "claude@wsl:Arch", name: "Claude Code · WSL Arch", icon: "", on: false, wsl: "Arch", asleep: true },
  ],
  wsl: [
    installed ? { name: "Ubuntu", path: "/home/ox/.local/bin/bili", version: "0.1.218", node: "22.11.0" } : { name: "Ubuntu", node: "22.11.0", install: INSTALL },
    { name: "Debian", node: "18.19.1", need: "node-old" },
    { name: "Arch", asleep: true },
  ],
});

function server(lang, calls) {
  let installed = false;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/bili") return route.fulfill({ json: biliView(installed) });
    if (url.pathname === "/api/library/bili/install") {
      calls.push(req.postDataJSON());
      installed = true;
      return route.fulfill({ json: biliView(true) });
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
  en: { title: "billion-context in WSL Ubuntu", button: "Install billion-context in WSL Ubuntu", asleep: "Not running", noLane: "Not in WSL", stopped: "WSL Arch isn't running", old: "billion-context runs on Node.js 20 or later, and WSL Debian has Node.js 18.19.1", done: "billion-context is installed in WSL Ubuntu — switch it on for its agents below" },
  zh: { title: "WSL Ubuntu 中的 billion-context", button: "在 WSL Ubuntu 中安装 billion-context", asleep: "未运行", noLane: "WSL 中不可用", stopped: "WSL Arch 没有在运行", old: "billion-context 需要 Node.js 20 或更高版本，而 WSL Debian 中是 Node.js 18.19.1", done: "billion-context 已安装到 WSL Ubuntu — 在下方为其中的 Agent 开启" },
  "zh-TW": { title: "WSL Ubuntu 中的 billion-context", button: "在 WSL Ubuntu 中安裝 billion-context", asleep: "未執行", noLane: "WSL 中不可用", stopped: "WSL Arch 沒有在執行", old: "billion-context 需要 Node.js 20 或更新版本，而 WSL Debian 中是 Node.js 18.19.1", done: "billion-context 已安裝到 WSL Ubuntu — 在下方為其中的 Agent 開啟" },
  ja: { title: "WSL Ubuntu の billion-context", button: "WSL Ubuntu に billion-context をインストール", asleep: "停止中", noLane: "WSL では不可", stopped: "WSL Arch は起動していません", old: "billion-context には Node.js 20 以降が必要ですが、WSL Debian の Node.js は 18.19.1 です", done: "WSL Ubuntu に billion-context をインストールしました — 下でそのエージェントに対してオンにしてください" },
  de: { title: "billion-context in WSL Ubuntu", button: "billion-context in WSL Ubuntu installieren", asleep: "Läuft nicht", noLane: "Nicht in WSL", stopped: "WSL Arch läuft nicht", old: "billion-context braucht Node.js 20 oder neuer, und WSL Debian hat Node.js 18.19.1", done: "billion-context ist in WSL Ubuntu installiert — schalte es unten für seine Agents ein" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent in WSL gets its distro's own billion-context", async (t) => {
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
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "bili"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, calls));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const cards = v.locator(".lib-bili-wsl");
        await cards.first().waitFor();
        assert.equal(await cards.count(), 3);
        const ubuntu = cards.nth(0), debian = cards.nth(1), arch = cards.nth(2);
        assert.equal(await ubuntu.locator(".lib-cardhead b").textContent(), w.title);
        assert.equal(await ubuntu.locator(".lib-rtk-cmd").textContent(), INSTALL);
        // too old a Node.js: said, with no install that would fail
        assert((await debian.locator(".lib-bili-need").textContent()).startsWith(w.old), await debian.locator(".lib-bili-need").textContent());
        assert.equal(await debian.locator(".lib-rtk-cmd").count(), 0);
        assert.equal(await debian.getByRole("button", { name: w.button.replace("Ubuntu", "Debian"), exact: true }).count(), 0);
        assert((await arch.locator(".lib-rtk-gain").textContent()).startsWith(w.stopped), await arch.locator(".lib-rtk-gain").textContent());
        // a stopped distro offers no install: that would start it
        assert.equal(await arch.getByRole("button", { name: w.button.replace("Ubuntu", "Arch"), exact: true }).count(), 0);

        const row = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: name }) });
        const sw = (name) => row(name).getByRole("switch");
        // Windows' bili is there for Windows' Claude Code, not the distro's
        assert.equal(await sw("Claude Code").first().isDisabled(), false);
        assert.equal(await sw("Claude Code · WSL Ubuntu").isDisabled(), true);
        assert.equal(await sw("Pi · WSL Debian").isDisabled(), true);
        assert.equal(await sw("Claude Code · WSL Arch").isDisabled(), true);
        assert.deepEqual(await row("Claude Code · WSL Arch").locator(".lib-tag").allTextContents(), [w.asleep]);
        assert.deepEqual(await row("Hermes Agent · WSL Ubuntu").locator(".lib-tag").allTextContents(), [w.noLane]);

        await ubuntu.getByRole("button", { name: w.button, exact: true }).click();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.done).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.done);
        assert.deepEqual(calls, [{ distro: "Ubuntu" }]);
        assert.equal(await sw("Claude Code · WSL Ubuntu").isDisabled(), false);
        assert.equal(await sw("Hermes Agent · WSL Ubuntu").isDisabled(), true);
        assert.equal(await sw("Claude Code · WSL Arch").isDisabled(), true);
        assert.equal(await ubuntu.locator(".note.mono").textContent(), "v0.1.218");
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
