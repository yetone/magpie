// Run with Node's test runner and Playwright on the module path; see README.md.
// ggbr on Discord: in the Library's MCP servers and Skills, a server turned
// off and a source no agent has showed one grey chip and +2, while the rows
// that were on showed All and a chip for each agent; a click on the grey
// chip still gave no All. Now an agent on for any item of a list is shown on
// every row of it, so every row has the same chips and All, and a server
// turned off takes a click as a server on does: a chip turns it on for that
// agent, and All for every one, and its row goes up among those on.
// Two agents are chosen on the Agents page and four aren't; Windsurf, not
// chosen, has one server and one source. Chromium and WebKit, in every
// language, narrow and wide. Each tab opens on its list's part (the
// Library's tabs are in parts). No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/ggbr";
const IDS = ["claude", "codex", "cursor", "windsurf", "gemini", "opencode"];
const NAMES = { claude: "Claude Code", codex: "Codex", cursor: "Cursor", windsurf: "Windsurf", gemini: "Gemini CLI", opencode: "OpenCode" };
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
// claude and codex are set up; the rest have nothing set
const stateAgents = IDS.map((id, i) => ({ id, name: NAMES[id], path: `~/.${id}/settings.json`, icon: "generic", wired: i < 2, fields: [field(i < 2 ? "m-" + id : "")] }));
const gh = (repo, name, agents) => ({ name, kind: "github", source: `https://github.com/${repo}/tree/main/skills/${name}`, description: "d", agents });
const library = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: IDS.map((id) => ({ id, name: NAMES[id], icon: "generic", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/AGENTS.md` })),
  instructions: { shared: "", sets: [], agents: [] },
  servers: st.servers, skills: st.skills, foundServers: [], projects: [], foundSkills: [], problems: [],
});

function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: stateAgents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library/servers/agents" && req.method() === "POST") {
      const b = req.postDataJSON();
      posts.push(b);
      // as library.ServerAgents and Library.save: a server turned off and
      // given an agent is on again, and forgets whom it was off for
      st.servers = st.servers.map((s) => (s.name !== b.name ? s : b.agents.length ? { ...s, agents: [...b.agents].sort(), hidden: false, paused: undefined } : { ...s, agents: [] }));
      return json({ ...library(st), result: { changed: b.agents } });
    }
    if (url.pathname === "/api/library/skills/agents-some" && req.method() === "POST") {
      const b = req.postDataJSON();
      posts.push(b);
      for (const s of st.skills) {
        if (!b.names.includes(s.name)) continue;
        const kept = s.agents.filter((a) => !b.agents.includes(a));
        s.agents = (b.on ? [...kept, ...b.agents] : kept).sort();
      }
      return json({ ...library(st), result: { changed: b.agents } });
    }
    if (url.pathname === "/api/library") return json(library(st));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";
const chipsOf = (page, box) => page.locator(box).first().evaluate((b) => [...b.children].map((c) => c.dataset.agent || c.dataset.members || (c.dataset.more ? "+" + c.dataset.more : c.dataset.all ? "all" : "?")));
const litOf = (page, box) => page.locator(box).first().evaluate((b) => [...b.querySelectorAll(".lib-ag[data-agent].on")].map((c) => c.dataset.agent));
const onList = `${view} .lib-list:not(.lib-offlist):not(.lib-hublist)`;
const rowChips = (name, list = `${view} .lib-list`) => `${list} > .lib-server[data-server="${name}"] > .lib-agents`;
const headChips = (title) => `${view} .lib-grouphead:has(.name:text-is("${title}")) > .lib-agents`;
const HAND = ["all", "claude", "codex", "windsurf", "+3"];

async function open(browser, lang, width, tab, st, posts, errors) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); localStorage.setItem("magpie.offServersOpen", "1"); } catch {} }, tab);
  const page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(e.message));
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.route("http://magpie.test/**", server(lang, st, posts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator(`${view} .lib-body:not(.lib-skel) .lib-row`).first().waitFor();
  return { ctx, page };
}
const waitPosts = async (page, posts, n) => { for (let i = 0; i < 150 && posts.length < n; i++) await page.waitForTimeout(20); };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": rows turned off or given to no agent have the chips and All the rows on have", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [420, 1100]) {
        await t.test(`${lang} ${width} MCP`, async () => {
          const st = {
            servers: [
              { name: "web", transport: "stdio", command: "web-mcp", agents: ["claude", "windsurf"] },
              { name: "files", transport: "stdio", command: "files-mcp", agents: ["claude"] },
              { name: "dbx", transport: "stdio", command: "dbx-mcp", agents: [], hidden: true, paused: ["claude"] },
              { name: "lceda", transport: "stdio", command: "lceda-mcp", agents: [], hidden: true, paused: ["claude", "windsurf"] },
            ],
            skills: [],
          };
          const posts = [];
          const { ctx, page } = await open(browser, lang, width, "mcp", st, posts, errors);
          await page.locator(rowChips("dbx", `${view} .lib-offlist`)).waitFor();

          // every row the same hand: All, the chosen two, Windsurf, +3
          for (const name of ["web", "files"]) assert.deepEqual(await chipsOf(page, rowChips(name, onList)), HAND, name);
          for (const name of ["dbx", "lceda"]) {
            assert.deepEqual(await chipsOf(page, rowChips(name, `${view} .lib-offlist`)), HAND, name);
            assert.deepEqual(await litOf(page, rowChips(name, `${view} .lib-offlist`)), [], name);
          }

          // a chip on a server turned off turns it on for that agent: its
          // row goes up among those on, its switch on, Codex lit
          await page.locator(`${rowChips("dbx", `${view} .lib-offlist`)} > .lib-ag[data-agent="codex"]`).click();
          await waitPosts(page, posts, 1);
          assert.deepEqual(posts[0], { name: "dbx", agents: ["codex"] });
          await page.locator(rowChips("dbx", onList)).waitFor();
          assert.equal(await page.locator(`${view} .lib-server[data-server="dbx"]`).evaluate((r) => r.classList.contains("off")), false);
          assert.equal(await page.locator(`${view} .lib-server[data-server="dbx"] > .lib-switch`).evaluate((s) => s.classList.contains("on")), true);
          assert.deepEqual(await chipsOf(page, rowChips("dbx", onList)), HAND);
          assert.deepEqual(await litOf(page, rowChips("dbx", onList)), ["codex"]);

          // All on a server turned off gives it to every agent shown
          await page.locator(`${rowChips("lceda", `${view} .lib-offlist`)} > .lib-ag.all`).click();
          await waitPosts(page, posts, 2);
          assert.deepEqual(posts[1].name, "lceda");
          assert.deepEqual([...posts[1].agents].sort(), ["claude", "codex", "windsurf"]);
          await page.locator(rowChips("lceda", onList)).waitFor();
          assert.deepEqual(await litOf(page, rowChips("lceda", onList)), ["claude", "codex", "windsurf"]);
          assert.equal(await page.locator(`${view} .lib-offlist`).evaluate((l) => l.hidden), true, "nothing is left off");

          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await ctx.close();
        });

        await t.test(`${lang} ${width} Skills`, async () => {
          const st = {
            servers: [],
            skills: [gh("acme/kit", "mango", ["claude", "windsurf"]), gh("acme/kit", "cherry", ["claude", "windsurf"]), gh("easyeda/skills", "pcb", []), gh("easyeda/skills", "schematic", [])],
          };
          const posts = [];
          const { ctx, page } = await open(browser, lang, width, "skills", st, posts, errors);
          await page.locator(headChips("easyeda/skills")).waitFor();

          // a source no agent has: the same hand as one given to them
          assert.deepEqual(await chipsOf(page, headChips("acme/kit")), HAND);
          assert.deepEqual(await chipsOf(page, headChips("easyeda/skills")), HAND);
          assert.deepEqual(await litOf(page, headChips("easyeda/skills")), []);

          // a click on one of its agents gives it every skill of the source,
          // and All is still there
          await page.locator(`${headChips("easyeda/skills")} > .lib-ag[data-agent="codex"]`).click();
          await waitPosts(page, posts, 1);
          assert.deepEqual(posts[0], { names: ["pcb", "schematic"], agents: ["codex"], on: true });
          await page.locator(`${headChips("easyeda/skills")} > .lib-ag[data-agent="codex"].on`).waitFor();
          assert.deepEqual(await chipsOf(page, headChips("easyeda/skills")), HAND);
          assert.deepEqual(await litOf(page, headChips("easyeda/skills")), ["codex"]);

          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
