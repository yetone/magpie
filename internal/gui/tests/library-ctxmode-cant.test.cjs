// Run with Node's test runner and Playwright on the module path; see README.md.
// jtbbtnt54249 on X (Windows): context-mode's tab said none of their
// agents could take it, while billion-context's listed Claude Code. Their
// Claude Code was here by its folder alone (Claude Desktop's Code tab, no
// claude command), and an agent in WSL was left out with no reason. Now
// such a Claude Code has its switch, and switching it on says Claude Code
// is downloaded first; an agent in WSL, and one whose command isn't here,
// is listed with why and no switch, never "none of your agents". In every
// language, both engines, at a phone's width too. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "C:\\Users\\jt";
const lib = () => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}\\.claude\\skills`, mcp: `${HOME}\\.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});
const view = (on) => ({
  node: "24.16.0", nodeMin: "24.15.0", nodeOK: true, url: "https://github.com/mksglu/context-mode",
  stats: { calls: 0, produced: 0, returned: 0, saved: 0, projects: 0 },
  agents: [
    { id: "claude", name: "Claude Code", icon: "", on, get: !on, version: on ? "2.2.17" : undefined },
    { id: "claude@wsl:Ubuntu", name: "Claude Code", icon: "", on: false, wsl: "Ubuntu" },
    { id: "zcode", name: "ZCode", icon: "", on: false, noCLI: true },
  ],
});

function server(lang, calls, answer) {
  let on = false;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/ctxmode") {
      if (req.method() === "POST") {
        calls.push(req.postDataJSON());
        // the download and install take a while: answered when the test says
        await answer;
        on = true;
        return route.fulfill({ json: { ...view(on), restart: ["claude"] } });
      }
      return route.fulfill({ json: view(on) });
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
  en: { unused: "Not used yet", wsl: "Not in WSL", wslWhy: "Claude Code in WSL Ubuntu runs the distro's own Node.js and commands, so magpie can't switch context-mode on there.", cli: "CLI not found", cliWhy: "context-mode is installed with ZCode's own command line, which isn't on this computer.", get: "Downloading Claude Code to install context-mode with… this can take a minute.", on: "context-mode is on for Claude Code — restart it to use it" },
  zh: { unused: "还没用过", wsl: "WSL 中不可用", wslWhy: "WSL Ubuntu 中的 Claude Code 使用该发行版自己的 Node.js 和命令，magpie 无法在那里为它开启 context-mode。", cli: "未找到 CLI", cliWhy: "context-mode 要用 ZCode 自己的命令行安装，而这台电脑上没有它。", get: "正在下载 Claude Code，用它安装 context-mode… 可能需要一分钟。", on: "Claude Code 已打开 context-mode — 重启后生效" },
  "zh-TW": { unused: "還沒用過", wsl: "WSL 中不可用", wslWhy: "WSL Ubuntu 中的 Claude Code 使用該發行版自己的 Node.js 和命令，magpie 無法在那裡為它開啟 context-mode。", cli: "未找到 CLI", cliWhy: "context-mode 要用 ZCode 自己的命令列安裝，而這台電腦上沒有它。", get: "正在下載 Claude Code，用它安裝 context-mode… 可能需要一分鐘。", on: "Claude Code 已開啟 context-mode — 重啟後生效" },
  ja: { unused: "未使用", wsl: "WSL では不可", wslWhy: "WSL Ubuntu の Claude Code はディストリビューション自身の Node.js とコマンドで動くため、magpie はそこで context-mode をオンにできません。", cli: "CLI が見つかりません", cliWhy: "context-mode は ZCode 自身のコマンドラインでインストールしますが、このコンピュータにはありません。", get: "context-mode のインストールに使う Claude Code をダウンロードしています… 1 分ほどかかることがあります。", on: "Claude Code で context-mode をオンにしました — 再起動すると使えます" },
  de: { unused: "Noch nicht verwendet", wsl: "Nicht in WSL", wslWhy: "Claude Code in WSL Ubuntu nutzt Node.js und Befehle der Distribution, daher kann magpie context-mode dort nicht einschalten.", cli: "CLI nicht gefunden", cliWhy: "context-mode wird mit der eigenen Kommandozeile von ZCode installiert, die auf diesem Computer fehlt.", get: "Claude Code wird heruntergeladen, um context-mode damit zu installieren… das kann eine Minute dauern.", on: "context-mode ist für Claude Code an — starte ihn neu, um es zu nutzen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent context-mode can't reach from here says why", async (t) => {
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
        let answer;
        const answered = new Promise((r) => { answer = r; });
        const ctx = await browser.newContext({ viewport: { width, height: 900 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "ctxmode"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, calls, answered));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-ctx").waitFor();
        const named = (name) => v.locator(".lib-row").filter({ has: page.locator(".name", { hasText: new RegExp(`^${name}$`) }) });
        // two Claude Code rows: this computer's has a switch, WSL's a tag
        const row = (name, wsl) => name === "Claude Code" && !wsl ? named(name).filter({ has: page.getByRole("switch") }) : named(name).filter({ hasNot: page.getByRole("switch") });
        await row("Claude Code").getByRole("switch").waitFor();
        assert.equal(await named("Claude Code").count(), 2);

        // never "none of your agents" while agents are listed
        assert.equal(await v.locator(".lib-none").count(), 0);
        // each that can't take it from here: why, and no switch
        for (const [name, text, why] of [["Claude Code (WSL)", w.wsl, w.wslWhy], ["ZCode", w.cli, w.cliWhy]]) {
          const r = name === "Claude Code (WSL)" ? row("Claude Code", true) : row(name);
          assert.equal(await r.getByRole("switch").count(), 0, name);
          const tg = r.locator(".lib-tag");
          assert.equal((await tg.textContent()).trim(), text, name);
          assert.equal(await tg.getAttribute("title"), why, name);
        }

        // Claude Code with no claude command: on says the download first
        await row("Claude Code").getByRole("switch").click();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.get).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.get);
        answer();
        await page.waitForFunction((want) => document.querySelector("#status").textContent === want, w.on).catch(() => {});
        assert.equal(await page.locator("#status").textContent(), w.on);
        assert.equal(await row("Claude Code").getByRole("switch").getAttribute("aria-checked"), "true");
        assert.deepEqual(calls, [{ agent: "claude", on: true }]);
        // what it kept out is this computer's Claude Code's: WSL's row,
        // which keeps its record in the distro, doesn't make it two of a kind
        assert.deepEqual(await row("Claude Code").locator(".lib-ctx-use").evaluateAll((ts) => ts.map((x) => x.textContent)), [w.unused]);
        // nothing runs off the side at a phone's width
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
