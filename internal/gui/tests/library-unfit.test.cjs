// Run with Node's test runner and Playwright on the module path; see README.md.
// WaiooT on X: "资源库有部分内容未能写入", and under it five rows of
// "Claude Desktop · MCP 服务器 … no-remote", with Claude Desktop never
// turned on. Desktop off magpie's gateway takes no remote server, which is
// what it is, not a write that failed: magpie marks such a problem unfit
// (library.Problem.Unfit). The card isn't shown for it, while the
// server's chip still says why; a real failure (Desktop's config
// unreadable) still brings the card. And a new remote server isn't given
// to Desktop: its chip was lit but greyed, so it couldn't be taken off,
// and the save sent it. Chinese and English, Chromium and WebKit, 980 and
// 390 wide. No backend: the API answers as internal/gui/library.go does.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings(); // i18n.js's and the plugins'
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;
const HOME = "/Users/wa";
const desktopConfig = `${HOME}/Library/Application Support/Claude/claude_desktop_config.json`;
const agents = [
  { id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
  // off magpie's gateway: no remote server (library.go's noRemote)
  { id: "claude-desktop", name: "Claude Desktop", icon: "", skills: `${HOME}/Library/Application Support/Claude/skills`, mcp: desktopConfig, noRemote: true },
];
const names = ["context7", "exa", "github", "linear", "notion"];
// what a sync answers for the reporter's library: each remote server ticked
// on Desktop, said unfit
const unfit = names.map((name) => ({ agent: "claude-desktop", what: "mcp:" + name, error: "no-remote", unfit: true }));
const unreadable = { agent: "claude-desktop", what: "mcp", error: `${desktopConfig}: unexpected end of JSON input` };

function server(lang, st) {
  const view = () => ({
    dir: `${HOME}/.config/magpie/library`, backups: `${HOME}/.config/magpie/backups`, home: HOME, agents,
    instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [],
    servers: st.servers,
    ...(st.problems.length ? { problems: st.problems } : {}),
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: view() });
    if (url.pathname === "/api/library/mcp/check") return route.fulfill({ json: { servers: {} } });
    if (url.pathname === "/api/library/servers/save") {
      const { server: s } = req.postDataJSON();
      st.saved.push(s);
      st.servers.push({ ...s, problems: {} });
      return route.fulfill({ json: { ...view(), result: { changed: s.agents, problems: st.problems } } });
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what an agent can't take by what it is isn't a write that failed", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["zh", "en"]) {
      for (const width of [980, 390]) {
        await t.test(`${lang} ${width}`, async () => {
          const w = (s) => tr(lang, s);
          const failed = w("Some of the Library couldn't be written");
          assert.notEqual(failed, "", "the card's title has words");
          const open = async (problems) => {
            const st = {
              problems,
              saved: [],
              servers: names.map((name) => ({ name, transport: "http", url: `https://${name}.example.com/mcp`, agents: ["claude", "claude-desktop"], problems: { "claude-desktop": "no-remote" } })),
            };
            const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
            await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("http://magpie.test/**", server(lang, st));
            await page.goto("http://magpie.test/");
            await page.locator('button[data-view="library"]').click({ timeout: 20000 });
            await page.locator("#view-library .lib-body:not(.lib-skel)").first().waitFor();
            await page.locator(`#view-library .lib-health[data-server="${names[0]}"]`).waitFor({ state: "attached" });
            return { ctx, page, st };
          };
          const card = (page) => page.locator("#view-library > .lib-problems");
          const row = (page, name) => page.locator("#view-library .lib-server", { has: page.locator(`.lib-health[data-server="${name}"]`) });
          const why = w("{agent} takes a remote server only while it is on magpie's gateway").replace("{agent}", "Claude Desktop");

          // the reporter's case: no card, and the row still says why
          {
            const { ctx, page, st } = await open(unfit);
            assert.equal(await card(page).count(), 0, "a card for what Desktop can't take");
            const chip = row(page, "github").locator('.lib-ag[data-agent="claude-desktop"]');
            assert.equal(await chip.getAttribute("title"), why, "the row says why");

            // a new remote server: Desktop's chip isn't lit, and the save leaves it out
            await page.locator("#view-library").hover();
            await page.mouse.wheel(0, 4000);
            await page.waitForFunction(() => { const v = document.querySelector("#view-library"); return v.scrollTop + v.clientHeight >= v.scrollHeight - 1; });
            await page.locator("#view-library .after-list button").click();
            const ed = page.locator("#modal .lib-editor");
            await ed.waitFor();
            await ed.getByPlaceholder(w("e.g. github")).fill("search");
            await ed.locator(".segs .opt", { hasText: /^HTTP$/ }).click();
            await ed.locator("input.mono").first().fill("https://search.example.com/mcp");
            const sheetChip = (id) => ed.locator(`.lib-ag[data-agent="${id}"]`);
            await page.waitForFunction(() => document.querySelector('#modal .lib-editor .lib-ag[data-agent="claude-desktop"]')?.getAttribute("aria-pressed") === "false");
            assert.equal(await sheetChip("claude").getAttribute("aria-pressed"), "true", "Claude Code is given it");
            assert.equal(await sheetChip("claude-desktop").getAttribute("title"), why, "Desktop's chip says why");
            // a command is a server Desktop does take: its chip lights again
            await ed.locator(".segs .opt", { hasText: new RegExp("^" + w("Command") + "$") }).click();
            await page.waitForFunction(() => document.querySelector('#modal .lib-editor .lib-ag[data-agent="claude-desktop"]')?.getAttribute("aria-pressed") === "true");
            await ed.locator(".segs .opt", { hasText: /^HTTP$/ }).click();
            await ed.locator("input.mono").first().fill("https://search.example.com/mcp");
            await ed.locator(":scope > .bar button.primary").click();
            await ed.waitFor({ state: "detached" });
            await page.locator('#view-library .lib-health[data-server="search"]').waitFor({ state: "attached" });
            assert.deepEqual(st.saved.map((s) => s.agents), [["claude"]], "the save gave Desktop the remote server");
            assert.equal(await card(page).count(), 0, "a card after the save");
            await ctx.close();
          }

          // a write that did fail: the card, naming it
          {
            const { ctx, page } = await open([...unfit, unreadable]);
            await card(page).waitFor();
            assert.equal((await card(page).locator(".lib-problems-head b").textContent()).trim(), failed);
            const text = await card(page).textContent();
            assert.match(text, /unexpected end of JSON input/);
            assert.doesNotMatch(text, /no-remote/, "the card lists what Desktop can't take");
            await ctx.close();
          }
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
