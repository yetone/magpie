// Run with Node's test runner and Playwright on the module path; see README.md.
// (yue_chen_0218 on X) One project's instructions used in more projects:
// on an open card of the Instructions tab, a menu picks the other projects
// that share its text, a project with instructions of its own is told
// they are replaced, and closing the menu sends the pick. The button then
// names them. Text typed in one is in every open card of them, and the
// page's Save sends it once. The clicks scroll nothing. Every language at
// 860px and 420px on Chromium and WebKit; no backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const HOME = "/Users/emo";
const APP = HOME + "/code/app", API = HOME + "/code/api", WEB = HOME + "/code/web";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/AGENTS.md`, ...more });
const proj = (dir, more) => ({ dir, name: path.basename(dir), copy: false, skills: {}, placed: [], servers: {}, subagents: {}, wrote: {}, instrFiles: [], instrWith: [], ...more });
const lib = (ps) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code", { projectInstructions: "CLAUDE.md" }), agent("codex", "Codex", { projectInstructions: "AGENTS.md" })],
  instructions: {
    shared: "", sets: [{ id: "default", name: "", text: "", on: true }],
    agents: [{ agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: true, extra: "", own: 0 }],
  },
  servers: [], subagents: [], skills: [], foundServers: [], foundSkills: [],
  projects: Object.values(ps),
});

// what library.ProjectInstructions does with a text and a pick
function server(lang, posts) {
  const ps = {
    [API]: proj(API, { instr: "Api own.", instrAgents: ["codex"] }),
    [APP]: proj(APP, { instr: "Use pnpm.", instrAgents: ["claude"] }),
    [WEB]: proj(WEB, { instr: "", instrAgents: [] }),
  };
  const group = (d) => [d, ...ps[d].instrWith];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(ps) });
    if (url.pathname === "/api/library/projects/instructions") {
      const b = req.postDataJSON();
      posts.push(b);
      const p = ps[b.dir];
      if (b.instr !== undefined) p.instr = b.instr;
      if (b.agents) p.instrAgents = b.agents;
      if (b.with) {
        for (const d of p.instrWith) if (!b.with.includes(d)) ps[d].instrWith = [];
        const all = [b.dir, ...b.with];
        for (const d of all) {
          ps[d].instrWith = all.filter((x) => x !== d);
          if (!ps[d].instrAgents.length) ps[d].instrAgents = [...p.instrAgents];
        }
        if (!b.with.length) p.instrWith = [];
      }
      for (const d of group(b.dir)) ps[d].instr = p.instr;
      return route.fulfill({ json: { ...lib(ps), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));
const boxOf = async (page, loc) => {
  // The Library draws again as its reads settle; wait for visibility and retry
  // if boundingBox() returns null between redraws (#10963).
  await loc.waitFor({ state: "visible" });
  for (let i = 0; i < 40; i++) {
    const b = await loc.boundingBox().catch(() => null);
    if (b) return b;
    await page.waitForTimeout(50);
  }
  throw new Error("element never had a bounding box: " + loc);
};
const press = async (page, loc) => {
  const b = await boxOf(page, loc);
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};

const words = {
  en: { use: "Use in more projects", head: "Projects that share these instructions", replaced: "Its own instructions are replaced", also: "Also in api, web", shared: "app's instructions are shared with api, web" },
  zh: { use: "用于更多项目", head: "共用这份指令的项目", replaced: "它自己的指令会被替换", also: "也用于 api, web", shared: "app 的指令已共用给 api, web" },
  "zh-TW": { use: "用於更多專案", head: "共用這份指令的專案", replaced: "它自己的指令會被取代", also: "也用於 api, web", shared: "app 的指令已共用給 api, web" },
  ja: { use: "ほかのプロジェクトでも使う", head: "この指示を共有するプロジェクト", replaced: "そのプロジェクト自身の指示は置き換えられます", also: "api, web でも使用", shared: "app の指示を api, web と共有しました" },
  de: { use: "In weiteren Projekten verwenden", head: "Projekte mit diesen Anweisungen", replaced: "Seine eigenen Anweisungen werden ersetzt", also: "Auch in api, web", shared: "Die Anweisungen von app gelten jetzt auch für api, web" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [860, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a project's instructions used in more projects", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of langs) for (const width of widths) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = words[lang], posts = [];
        const ctx = await browser.newContext({ viewport: { width, height: 1000 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const card = (name) => page.locator("#view-library .lib-project").filter({ has: page.locator(".lib-projhead .name", { hasText: new RegExp(`^${name}$`) }) });
        await card("app").waitFor();

        // a project with no text has nothing to share
        await press(page, card("web").locator(".lib-projhead"));
        await card("web").locator("textarea.lib-text").waitFor();
        assert.equal(await card("web").locator(".lib-projinstr-with").count(), 0);
        await press(page, card("web").locator(".lib-projhead"));
        await card("web").locator("textarea.lib-text").waitFor({ state: "detached" });

        await press(page, card("app").locator(".lib-projhead"));
        const pick = card("app").locator(".lib-projinstr-with");
        await pick.waitFor();
        // the page settled (its fonts in, the card's motion done) before
        // the scroll the clicks are held to is read
        await page.evaluate(() => document.fonts.ready);
        await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running"));
        const before = await scrolled(page);
        assert.equal((await pick.textContent()).trim(), w.use);
        await press(page, pick);
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.head);
        const item = (name) => menu.locator(".pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) });
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), ["api", "web"]);
        assert.equal((await item("api").locator(".pm-note").textContent()).trim(), w.replaced);
        assert.equal((await item("web").locator(".pm-note").textContent()).trim(), "");
        // the menu and its notes stay inside the window
        const mb = await boxOf(page, menu);
        assert.ok(mb.x >= 0 && mb.x + mb.width <= width + 0.5, `menu at ${mb.x}+${mb.width} of ${width}`);
        await press(page, item("api"));
        await press(page, item("web"));
        assert.equal(posts.length, 0, "the pick is sent when the menu closes");
        await page.keyboard.press("Escape");
        await page.waitForFunction((s) => document.querySelector("#status").textContent.trim() === s, w.shared);
        assert.deepEqual(posts, [{ dir: APP, with: [API, WEB] }]);
        await page.waitForFunction((s) => document.querySelector("#view-library .lib-project .lib-projinstr-with")?.textContent.trim() === s, w.also);
        const pb = await boxOf(page, card("app").locator(".lib-projinstr-with"));
        const cb = await boxOf(page, card("app"));
        assert.ok(pb.x + pb.width <= cb.x + cb.width + 0.5, "the button stays inside its card");

        // typed in app, it is in api's open card too; Save sends it once
        await press(page, card("api").locator(".lib-projhead"));
        await card("api").locator("textarea.lib-text").waitFor();
        assert.equal(await card("api").locator("textarea.lib-text").inputValue(), "Use pnpm.");
        // (fill below brings the field into view itself)
        assert.equal(await scrolled(page), before, "the clicks scroll nothing");
        await card("app").locator("textarea.lib-text").fill("Use bun.");
        assert.equal(await card("api").locator("textarea.lib-text").inputValue(), "Use bun.");
        const bar = page.locator("#view-library .lib-savebar");
        await bar.waitFor();
        await press(page, bar.locator("button.primary"));
        await bar.waitFor({ state: "hidden" });
        assert.equal(posts.length, 2, JSON.stringify(posts));
        assert.ok([APP, API].includes(posts[1].dir) && posts[1].instr === "Use bun." && !posts[1].agents, JSON.stringify(posts[1]));
        assert.equal(await card("api").locator("textarea.lib-text").inputValue(), "Use bun.");
        assert.equal(await card("app").locator("textarea.lib-text").inputValue(), "Use bun.");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
