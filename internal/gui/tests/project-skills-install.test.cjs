// Run with Node's test runner and Playwright on the module path; see README.md.
// Kxsg79bEYFP4 on X: project skills should be set up as agent skills are.
// Installing a skill now has Install to, the agents themselves or one
// project: a project picked lists the agents that read a project's skills,
// lit as its card's Skills menu would, and the install is sent with the
// project's dir. The Skills tab's ⋯ has By project beside By agent: each
// project, the skills it has of its own, and its Skills menu to put
// several in at once. Every language, 1100px and 420px, in both engines.
// No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { skillPart, skillSource } = require("./skill-find.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/kx";
const APP = HOME + "/code/app", WEB = HOME + "/code/web";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, ...more });
const sk = (name) => ({ name, description: name + " things", agents: ["claude", "codex"] });
const probe = {
  source: "https://github.com/acme/sheets", kind: "github",
  candidates: [{ path: ".", name: "sheets", description: "Spreadsheets", have: false }],
};

function server(lang, posts) {
  const projects = { [APP]: { pdf: ["codex"] }, [WEB]: {} };
  const lib = () => ({
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [
      agent("claude", "Claude Code", { projectSkills: ".claude/skills" }),
      agent("codex", "Codex", { projectSkills: ".agents/skills" }),
      agent("goose", "Goose"),
    ],
    instructions: { agents: [], sets: [] }, servers: [], skills: [sk("pdf"), sk("docx"), sk("xlsx")], foundServers: [], foundSkills: [], problems: [],
    projects: Object.entries(projects).map(([dir, skills]) => ({ dir, name: path.basename(dir), copy: false, skills: { ...skills }, placed: [], servers: {}, wrote: {} })),
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib() });
    if (url.pathname === "/api/library/skills/probe") return route.fulfill({ json: probe });
    if (url.pathname === "/api/library/skills/install") {
      const b = req.postDataJSON();
      posts.push(["install", b]);
      if (b.dir) for (const id of b.agents) projects[b.dir].sheets = [...new Set([...(projects[b.dir].sheets || []), id])].sort();
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [], installed: ["sheets"] } } });
    }
    if (url.pathname === "/api/library/projects/skills") {
      const b = req.postDataJSON();
      posts.push(["skills", b]);
      for (const n of b.names) {
        if (b.agents.length) projects[b.dir][n] = b.agents;
        else delete projects[b.dir][n];
      }
      return route.fulfill({ json: { ...lib(), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/library/market")) return route.fulfill({ json: { items: [] } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { agents: "Agents", to: "Install to", installed: "1 skill installed in app", by: "By project", sheet: "Skills by project", none: "No skills yet", both: "docx, xlsx are in web for Claude Code, Codex" },
  zh: { agents: "Agent", to: "安装到", installed: "已在 app 中安装 1 个技能", by: "按项目", sheet: "按项目管理技能", none: "还没有技能", both: "docx, xlsx 已放入 web，供 Claude Code, Codex 使用" },
  "zh-TW": { agents: "Agent", to: "安裝到", installed: "已在 app 中安裝 1 個技能", by: "按專案", sheet: "按專案管理技能", none: "還沒有技能", both: "docx, xlsx 已放入 web，供 Claude Code, Codex 使用" },
  ja: { agents: "エージェント", to: "インストール先", installed: "app に 1 個のスキルをインストールしました", by: "プロジェクト別", sheet: "プロジェクト別のスキル", none: "スキルはまだありません", both: "docx, xlsx を web に配置しました（Claude Code, Codex 用）" },
  de: { agents: "Agenten", to: "Installieren in", installed: "1 Skill in app installiert", by: "Nach Projekten", sheet: "Skills nach Projekten", none: "Noch keine Skills", both: "docx, xlsx liegen in web für Claude Code, Codex" },
};

const lit = (box) => box.locator(".lib-ag[data-agent]").evaluateAll((cs) => cs.filter((c) => c.getAttribute("aria-pressed") === "true").map((c) => c.dataset.agent));
const chips = (box) => box.locator(".lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
const pastSide = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const press = async (page, loc) => {
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a skill installed into a project, and skills by project", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) {
      for (const width of [1100, 420]) {
        await t.test(`${lang}, ${width}px`, async () => {
          const w = words[lang], posts = [];
          const ctx = await browser.newContext({ viewport: { width, height: 900 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, posts));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const status = (s) => page.waitForFunction((s) => document.querySelector("#status").textContent.trim() === s, s);
          const menu = page.locator(".proto-menu");

          // Install to: the agents themselves first, as before
          const src = await skillSource(page);
          await src.fill(probe.source);
          await src.press("Enter");
          const foot = page.locator("#view-library .lib-probefoot");
          const where = foot.locator(".lib-installwhere");
          await where.waitFor();
          assert.equal((await where.textContent()).trim(), w.agents);
          assert.deepEqual(await chips(foot), ["claude", "codex", "goose"]);
          await press(page, where);
          await menu.waitFor();
          assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.to);
          assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [w.agents, "app", "web"]);
          await menu.locator(".pm-item", { hasText: "app" }).click();
          // the project's agents, lit as its Skills menu would: those its
          // skills are for already
          await page.waitForFunction(() => document.querySelector("#view-library .lib-installwhere")?.textContent.trim() === "app");
          assert.deepEqual(await chips(foot), ["claude", "codex"], "Goose reads no project's skills");
          assert.deepEqual(await lit(foot), ["codex"]);
          assert.ok(await pastSide(page) <= 0, "nothing runs past the page's side");
          await foot.locator("button.primary").click();
          await status(w.installed);
          assert.deepEqual(posts, [["install", { source: probe.source, paths: ["."], agents: ["codex"], dir: APP }]]);

          // By project, under the Skills heading's ⋯
          await skillPart(page, "library");
          await press(page, page.locator("#view-library .lib-skillshead .lib-barmore"));
          const item = page.locator(".row-menu .rm-item.lib-byproject");
          await item.waitFor();
          assert.equal((await item.locator(".rm-name").textContent()).trim(), w.by);
          await item.click();
          const sheet = page.locator("#modal .lib-byproject-sheet");
          await sheet.waitFor();
          assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w.sheet);
          const row = (dir) => sheet.locator(`.lib-byproject-row[data-dir="${dir}"]`);
          assert.equal((await row(APP).locator(".sub").textContent()).trim(), "pdf, sheets");
          assert.equal((await row(WEB).locator(".sub").textContent()).trim(), w.none);
          await press(page, row(WEB).locator(".lib-projpick"));
          await menu.waitFor();
          await menu.locator(".pm-item", { hasText: "docx" }).click();
          await menu.locator(".pm-item", { hasText: "xlsx" }).click();
          assert.equal(posts.length, 1, "nothing is written while the menu is open");
          // a click beside the menu, on the sheet, closes it and writes
          await press(page, sheet.locator(".ehead"));
          await status(w.both);
          assert.deepEqual(posts.at(-1), ["skills", { dir: WEB, names: ["docx", "xlsx"], agents: ["claude", "codex"] }]);
          await page.waitForFunction((d) => document.querySelector(`#modal .lib-byproject-row[data-dir="${d}"] .sub`)?.textContent.trim() === "docx, xlsx", WEB);
          assert.ok(await sheet.isVisible(), "the sheet stays open");
          assert.ok(await pastSide(page) <= 0, "nothing runs past the page's side");
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
