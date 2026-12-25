// Run with Node's test runner and Playwright on the module path; see README.md.
// qingnianxiaozhe on X: Figma's MCP server, kept out of the router and
// signed in to in Claude Code, Codex and agy themselves, said "needs
// sign-in". The agents connect to a direct server themselves, each with
// its own sign-in, so the row says that (why "own") rather than that the
// server needs one, and isn't painted as wanting a sign-in. A click looks
// for the agents' sign-ins in the keychain (look: true) and starts no
// sign-in of magpie's; what it finds is named, and finding nothing is
// said. A server through the router still needs magpie's sign-in. In
// every language, in both engines. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/qn";
const fixture = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, mcpHub: true, hubPath: "/mcp/magpie/hub/",
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, hub: "on" },
    { id: "codex", name: "Codex", icon: "codex-color", skills: `${HOME}/.codex/skills`, mcp: `${HOME}/.codex/config.toml`, hub: "on" },
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], foundSkills: [], skills: [], projects: [],
  servers: [
    { name: "figma", transport: "http", url: "https://mcp.figma.com/mcp", hub: "direct", agents: ["claude", "codex"] },
    { name: "linear", transport: "http", url: "https://mcp.linear.app/mcp", agents: ["claude", "codex"] },
  ],
});
const own = { state: "auth", code: 401, oauth: true, why: "own", canLook: true };
const answers = {
  figma: [own, { ...own, looked: true }, { ...own, looked: true, agentSignIn: ["claude", "codex"] }],
  linear: [{ state: "auth", code: 401, oauth: true }],
};

function server(lang, seen) {
  const n = { figma: 0, linear: 0 };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: fixture() });
    if (url.pathname === "/api/library/mcp/check") {
      const body = req.postDataJSON();
      seen.push(body);
      const names = body.names?.length ? body.names : Object.keys(answers);
      // a look moves figma on: nothing found first, then both agents
      if (body.look && names.includes("figma")) n.figma++;
      return route.fulfill({ json: { servers: Object.fromEntries(names.map((s) => [s, answers[s][Math.min(n[s], answers[s].length - 1)]])) } });
    }
    if (url.pathname === "/api/library/mcp-signin") {
      seen.push({ signIn: req.postDataJSON() });
      return route.fulfill({ json: {} });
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
  en: { own: "agents sign in", needs: "needs sign-in", tip: "The agents given it connect to it themselves, each with its own sign-in, which magpie can't see. Its check, without one, was asked to sign in", none: "No sign-in of Claude Code's or Codex's to it is in the keychain", look: "Click to look for their sign-ins in the keychain too (macOS may ask first)", signed: "signed in in Claude Code +1", signIn: "Click to sign in" },
  zh: { own: "由 Agent 自行登录", needs: "需要登录", tip: "用它的 Agent 各自直接连接它，用的是自己的登录，magpie 看不到。magpie 的检查没有登录，所以被要求登录", none: "钥匙串里没有 Claude Code 或 Codex 对它的登录", look: "点击也在钥匙串里查找它们的登录（macOS 可能会先询问）", signed: "已在 Claude Code 登录 +1", signIn: "点击登录" },
  "zh-TW": { own: "由 Agent 自行登入", needs: "需要登入", tip: "使用它的 Agent 各自直接連線它，用的是自己的登入，magpie 看不到。magpie 的檢查沒有登入，所以被要求登入", none: "鑰匙圈裡沒有 Claude Code 或 Codex 對它的登入", look: "點選也在鑰匙圈裡查找它們的登入（macOS 可能會先詢問）", signed: "已在 Claude Code 登入 +1", signIn: "點選登入" },
  ja: { own: "エージェントがサインイン", needs: "サインインが必要", tip: "これを使うエージェントはそれぞれ自分で接続し、自分のサインインを使います。それは magpie からは見えません。サインインを持たない magpie のチェックはサインインを求められました", none: "キーチェーンに Claude Code や Codex のこのサーバーへのサインインはありません", look: "クリックするとキーチェーンでもサインインを探します（macOS が確認することがあります）", signed: "Claude Code でサインイン済み +1", signIn: "クリックしてサインイン" },
  de: { own: "Agenten melden sich an", needs: "Anmeldung nötig", tip: "Die Agenten, die ihn bekommen, verbinden sich selbst, jeder mit seiner eigenen Anmeldung, die magpie nicht sieht. Seine Prüfung ohne Anmeldung wurde zur Anmeldung aufgefordert", none: "Im Schlüsselbund ist keine Anmeldung von Claude Code oder Codex dafür", look: "Klicken, um ihre Anmeldungen auch im Schlüsselbund zu suchen (macOS fragt eventuell zuerst)", signed: "in Claude Code angemeldet +1", signIn: "Zum Anmelden klicken" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a direct server the agents sign in to themselves doesn't say it needs a sign-in", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const [lang, w] of Object.entries(words)) {
      await t.test(lang, async () => {
        const ctx = await browser.newContext({ viewport: { width: 980, height: 500 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const seen = [];
        await page.route("http://magpie.test/**", server(lang, seen));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const status = (name) => page.locator(`#view-library .lib-health[data-server="${name}"]`);
        await status("figma").waitFor();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-health:not(.checking):not(.idle)").length >= 2);
        const tip = async (n) => (await status(n).getAttribute("title")).split("\n");
        const cls = (n, c) => status(n).evaluate((b, c) => b.classList.contains(c), c);

        // the page's own check never looks in the keychain
        assert.ok(seen.length && seen.every((b) => !b.look && !b.signIn), JSON.stringify(seen));
        // direct, the agents' own sign-in: said so, not painted as wanting one
        assert.equal(await status("figma").textContent(), w.own);
        assert.equal(await cls("figma", "unknown"), true);
        assert.equal(await cls("figma", "auth"), false);
        assert.deepEqual(await tip("figma"), [w.tip, w.look]);
        // through the router: magpie's sign-in, as before
        assert.equal(await status("linear").textContent(), w.needs);
        assert.equal(await cls("linear", "auth"), true);
        assert.equal((await tip("linear")).at(-1), w.signIn);

        // a click looks in the keychain for figma, and starts no sign-in
        await status("figma").click();
        await page.waitForFunction((none) => document.querySelector('#view-library .lib-health[data-server="figma"]')?.title.includes(none), w.none);
        const look = seen.filter((b) => b.look);
        assert.deepEqual(look.map((b) => b.names), [["figma"]]);
        assert.ok(!seen.some((b) => b.signIn), JSON.stringify(seen));
        assert.equal(await status("figma").textContent(), w.own);
        assert.deepEqual(await tip("figma"), [w.tip, w.none, w.look]);

        // the next look finds Claude Code's and Codex's: named, and ok
        await status("figma").click();
        await page.waitForFunction((s) => document.querySelector('#view-library .lib-health[data-server="figma"]')?.textContent === s, w.signed);
        assert.equal(await cls("figma", "ok"), true);
        assert.match((await tip("figma"))[0], /^Claude Code, Codex/);
        assert.ok(!seen.some((b) => b.signIn), JSON.stringify(seen));
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
