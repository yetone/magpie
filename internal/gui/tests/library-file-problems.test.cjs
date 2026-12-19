// File-wide write failures stay beside the affected agent when the
// dismissible summary is hidden (#3987)
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const instr = { agent: "grok", what: "instructions", error: "stat /fixture/grok/AGENTS.md: permission denied" };
const mcp = { agent: "grok", what: "mcp", error: "read /fixture/grok/mcp.json: invalid JSON" };
const item = { agent: "codex", what: "mcp:calculator", error: "server entry could not be written" };
const unrelated = { agent: "codex", what: "skill:one", error: "skill could not be copied" };
const agents = ["grok", "codex"].map((id) => ({ id, name: id === "grok" ? "Grok Build" : "Codex", icon: "generic", mcp: `/fixture/${id}/mcp.json`, instructions: `/fixture/${id}/AGENTS.md`, skills: `/fixture/${id}/skills` }));
const words = {
  en: { hide: "Hide until something new can't be written", instructions: "Instructions", mcp: "MCP servers" },
  zh: { hide: "隐藏，直到又有新的内容未能写入", instructions: "指令", mcp: "MCP 服务器" },
  "zh-TW": { hide: "隱藏，直到又有新的內容未能寫入", instructions: "指令", mcp: "MCP 伺服器" },
  ja: { hide: "新たに書き込めないものが出るまで非表示にする", instructions: "指示", mcp: "MCP サーバー" },
  de: { hide: "Ausblenden, bis etwas Neues nicht geschrieben werden kann", instructions: "Anweisungen", mcp: "MCP-Server" },
};

function serve(lang, state, posts) {
  const view = () => ({
    agents, home: "/fixture", dir: "/fixture/library", backups: "/fixture/backups",
    instructions: { shared: "Rules", sets: [{ id: "default", name: "", on: true, text: "Rules" }], agents: agents.map((a) => ({ agent: a.id, name: a.name, icon: a.icon, path: a.instructions, on: true, extra: "" })) },
    servers: state.servers, foundServers: [], skills: [], foundSkills: [], projects: [],
    ...(state.problems.length ? { problems: state.problems } : {}),
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(view());
    if (url.pathname === "/api/library/servers/agents") {
      posts.push(url.pathname);
      state.servers[0].agents = req.postDataJSON().agents;
      state.problems = posts.length === 1 ? [instr, item, unrelated] : [instr, mcp, item, unrelated];
      return json({ ...view(), result: { changed: [], problems: state.problems } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], plugins: [], gateway: { running: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ contentType, body: await fs.readFile(file) }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: hidden Library summary keeps each failed file marked`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) for (const width of [420, 1180]) {
      await t.test(`${lang} ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1100 }, reducedMotion: "reduce" });
        t.after(() => context.close());
        await context.addInitScript(() => localStorage.setItem("magpie.libTab", "instructions"));
        const page = await context.newPage(), errors = [], posts = [];
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const state = { problems: [instr, mcp, item, unrelated], servers: [] };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, state, posts));
        await page.goto("http://magpie.test/?view=library");
        const summary = page.locator("#view-library > .lib-problems");
        await summary.getByRole("button", { name: w.hide, exact: true }).click();
        await summary.waitFor({ state: "detached" });
        const grok = page.locator(".lib-row").filter({ has: page.locator(".name", { hasText: /^Grok Build$/ }) });
        const mark = grok.getByRole("img", { name: new RegExp(instr.error.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")) });
        assert.equal(await mark.count(), 1, "hiding the summary must leave the failed instructions file marked on its agent row");
        await mark.waitFor();
        assert.equal(await mark.getAttribute("title"), instr.error);
        assert.equal(await page.locator('.lib-row .name [role="img"]').count(), 1, "unaffected instructions have no failure mark");
        if (width <= 760) {
          await page.locator('#view-library .sub-menu').click();
          await page.locator('.sub-menu-pop .pm-item', { hasText: w.mcp }).click();
        } else {
          await page.locator('.nav-sub[data-view="library"] .nav-s', { hasText: w.mcp }).click();
        }
        await summary.waitFor({ state: "detached" });
        const files = page.locator(".lib-mcpfiles");
        await files.getByRole("img", { name: new RegExp("invalid JSON") }).waitFor();
        assert.equal(await files.locator(".row").count(), 1, "only file-wide MCP failures get an agent file row");
        assert.equal(await files.locator(".name").textContent(), "Grok Build");
        assert.equal(await files.locator('[role="img"]').getAttribute("title"), mcp.error);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "file warning fits the viewport");
        if (process.env.ARTIFACT_DIR && lang === "zh") {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `library-file-problems-${engine}-${width}.png`), fullPage: true });
        }
        assert.deepEqual(posts, [], "hiding or reading a warning writes nothing");
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
    await t.test("a server chip's completed write refreshes the file warning", async () => {
      const context = await browser.newContext({ viewport: { width: 1180, height: 1100 }, reducedMotion: "reduce" });
      t.after(() => context.close());
      await context.addInitScript(() => { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); });
      const page = await context.newPage(), posts = [];
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const state = { problems: [instr, mcp, item, unrelated], servers: [{ name: "calculator", transport: "stdio", command: "fixture-tool", args: [], agents: ["grok"] }] };
      await page.route("**/*", serve("en", state, posts));
      await page.goto("http://magpie.test/?view=library");
      const files = page.locator(".lib-mcpfiles");
      await page.locator('.lib-server').waitFor();
      assert.equal(await files.getByRole("img", { name: /invalid JSON/ }).count(), 1, "an MCP file failure must have an agent mark before a write");
      await files.getByRole("img", { name: /invalid JSON/ }).waitFor();
      await page.locator('#view-library > .lib-problems').getByRole("button", { name: words.en.hide, exact: true }).click();
      const chips = page.locator('.lib-server').filter({ has: page.locator('.name', { hasText: /^calculator$/ }) }).locator('.lib-ag[data-agent="grok"]');
      await chips.click();
      await page.waitForFunction(() => document.querySelector('.lib-mcpfiles')?.children.length === 0);
      await chips.click();
      await files.getByRole("img", { name: /invalid JSON/ }).waitFor();
      assert.deepEqual(posts, ["/api/library/servers/agents", "/api/library/servers/agents"]);
      await context.close();
    });
  });
}
