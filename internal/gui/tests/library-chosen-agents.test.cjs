// Run with Node's test runner and Playwright on the module path; see README.md.
// Norethcy on X: only some agents are chosen on the Agents page (set up,
// the rest under Not set up), and the Library still listed every agent.
// It lists the chosen ones now, and any agent an item of the same list is
// on for, on every row of it (ggbr on Discord: a row without that agent
// had no chip for it); the rest wait behind one +n chip, or one folded
// row, that opens them. A server's
// row stays open once opened, a click on an agent it opened included; so
// does a set of instructions' row. A new server starts with the chosen
// agents, its sheet showing the agents the rows show. With none chosen, every agent
// is listed as before (the other Library tests). Chromium and WebKit, in
// English and Chinese, narrow and wide. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/noreth";
const IDS = ["claude", "codex", "cursor", "windsurf", "gemini", "opencode"];
const NAMES = { claude: "Claude Code", codex: "Codex", cursor: "Cursor", windsurf: "Windsurf", gemini: "Gemini CLI", opencode: "OpenCode" };
const field = (value) => ({ key: "model", label: "model", value, options: value ? [{ value, label: value, icon: "generic" }] : [] });
// claude and codex are set up; the rest have nothing set
const stateAgents = IDS.map((id, i) => ({ id, name: NAMES[id], path: `~/.${id}/settings.json`, icon: "generic", wired: i < 2, fields: [field(i < 2 ? "m-" + id : "")] }));
const library = (servers, instructions) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: IDS.map((id) => ({ id, name: NAMES[id], icon: "generic", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/AGENTS.md` })),
  instructions: instructions || {
    shared: "Be brief.",
    sets: [{ id: "default", name: "", on: true, text: "Be brief." }],
    // Windsurf reads them, though it isn't chosen
    agents: IDS.map((id) => ({ agent: id, name: NAMES[id], icon: "generic", path: `${HOME}/.${id}/AGENTS.md`, on: ["claude", "windsurf"].includes(id), extra: "" })),
  },
  servers, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
});

function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: stateAgents, profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library/servers/agents" && req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push(body);
      st.servers = st.servers.map((s) => (s.name === body.name ? { ...s, agents: body.agents } : s));
      return json({ ...library(st.servers), result: { changed: body.agents } });
    }
    if (url.pathname === "/api/library/instructions/save" && req.method() === "POST") {
      const body = req.postDataJSON();
      posts.push(body);
      st.instructions.sets = st.instructions.sets.map((x) => (body.setAgents?.[x.id] ? { ...x, agents: body.setAgents[x.id] } : x));
      return json({ ...library(st.servers, st.instructions), result: { changed: [] } });
    }
    if (url.pathname === "/api/library") return json(library(st.servers, st.instructions));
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
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const chipsOf = (page, box) => page.locator(box).first().evaluate((b) => [...b.children].map((c) => c.dataset.agent || c.dataset.members || (c.dataset.more ? "+" + c.dataset.more : c.dataset.all ? "all" : "?")));
const litOf = (page, box) => page.locator(box).first().evaluate((b) => [...b.querySelectorAll(".lib-ag[data-agent].on")].map((c) => c.dataset.agent));
const rowChips = (name) => `${view} .lib-server:has(.lib-health[data-server="${name}"]) > .lib-agents`;

async function open(browser, lang, width, tab, st, posts, errors) {
  const ctx = await browser.newContext({ viewport: { width, height: 760 } });
  await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.skillPart", "library"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} }, tab);
  await ctx.addInitScript(() => {
    // a row whose chips' gap changes can wrap the words beside them and so
    // change its own height; if it is still watched when its delivery
    // ends, WebKit reports an undelivered ResizeObserver round, and only
    // sometimes, under load (#8833). Every row the Library's observer is
    // given is timed here: none still watched changes size in its delivery.
    const Native = window.ResizeObserver;
    window.__handResizes = [];
    window.ResizeObserver = class extends Native {
      constructor(callback) {
        const watched = new Set();
        super((entries, observer) => {
          const rows = entries.map((e) => e.target).filter((row) => row.matches(".lib-row.with-agents"));
          const sizes = () => rows.map((row) => watched.has(row) ? [row.offsetWidth, row.offsetHeight] : null);
          const before = sizes();
          callback.call(observer, entries, observer);
          const after = sizes();
          if (after.some((a, i) => a && JSON.stringify(a) !== JSON.stringify(before[i]))) window.__handResizes.push({ before, after });
        });
        this.watched = watched;
      }
      observe(target, options) { this.watched.add(target); return super.observe(target, options); }
      unobserve(target) { this.watched.delete(target); return super.unobserve(target); }
    };
  });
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

const noHandResize = async (page) => assert.deepEqual(await page.evaluate(() => window.__handResizes), [], "no row still watched changes size while its ResizeObserver delivery runs");

const { I18N } = strings();
const say = (lang, key, v) => (lang === "en" ? key : I18N[lang][key]).replace(/\{(\w+)\}/g, (_, k) => v[k]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Library lists the agents chosen on the Agents page, the rest folded", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh"]) {
      for (const width of [420, 1100]) {
        await t.test(`${lang} ${width} MCP`, async () => {
          const st = {
            servers: [
              { name: "files", transport: "stdio", command: "files-mcp", agents: ["claude"] },
              { name: "web", transport: "stdio", command: "web-mcp", agents: ["claude", "windsurf"] },
            ],
          };
          const posts = [];
          const { ctx, page } = await open(browser, lang, width, "mcp", st, posts, errors);
          await page.locator(rowChips("files")).waitFor();

          // the chosen two, and Windsurf, which has a server, on both rows
          assert.deepEqual(await chipsOf(page, rowChips("files")), ["all", "claude", "codex", "windsurf", "+3"]);
          assert.deepEqual(await chipsOf(page, rowChips("web")), ["all", "claude", "codex", "windsurf", "+3"]);
          const more = page.locator(`${rowChips("files")} > .lib-ag.more`);
          assert.equal(await more.textContent(), "+3");
          assert.equal(await more.getAttribute("title"), say(lang, "Show {n} more", { n: 3 }));
          assert.equal(await more.getAttribute("aria-label"), say(lang, "Show {n} more", { n: 3 }));
          // All gives it to the agents shown
          const all = page.locator(`${rowChips("files")} > .lib-ag.all`);
          assert.equal(await all.getAttribute("title"), say(lang, "Give it to all {n} agents that can take it", { n: 3 }));

          // +3 opens them, the focus on the first it opened
          await more.click();
          assert.deepEqual(await chipsOf(page, rowChips("files")), ["all", ...IDS]);
          assert.deepEqual(await litOf(page, rowChips("files")), ["claude"]);
          assert.equal(await page.evaluate(() => document.activeElement?.dataset.agent), "cursor");
          // the other row stays as it was
          assert.deepEqual(await chipsOf(page, rowChips("web")), ["all", "claude", "codex", "windsurf", "+3"]);

          // one of them given it: written, and the row stays open
          await page.locator(`${rowChips("files")} > .lib-ag[data-agent="gemini"]`).click();
          for (let i = 0; i < 100 && !posts.length; i++) await page.waitForTimeout(20);
          assert.deepEqual(posts[0], { name: "files", agents: ["claude", "gemini"] });
          await page.waitForTimeout(300);
          assert.deepEqual(await chipsOf(page, rowChips("files")), ["all", ...IDS]);
          assert.deepEqual(await litOf(page, rowChips("files")), ["claude", "gemini"]);

          // a new server starts with the chosen agents; its sheet shows
          // the agents the rows show (Windsurf and Gemini have servers),
          // the rest folded (ggbr on Discord: one chip and +n in a sheet)
          await page.locator(`${view} .after-list button`).first().click();
          const pick = "#modal .lib-agents";
          await page.locator(pick).first().waitFor();
          assert.deepEqual(await chipsOf(page, pick), ["all", "claude", "codex", "windsurf", "gemini", "+2"]);
          assert.deepEqual(await litOf(page, pick), ["claude", "codex"]);
          await page.locator(`${pick} > .lib-ag.more`).click();
          assert.deepEqual((await chipsOf(page, pick)).filter((x) => x !== "all"), IDS);
          assert.deepEqual(await litOf(page, pick), ["claude", "codex"]);

          // nothing runs off a narrow window
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await noHandResize(page);
          await ctx.close();
        });

        await t.test(`${lang} ${width} a set's agents`, async () => {
          // a set given to Claude Code, which every agent reads
          const st = {
            servers: [],
            instructions: {
              shared: "Be brief.",
              sets: [{ id: "default", name: "", on: true, text: "Be brief." }, { id: "team", name: "Team", on: true, text: "Team rules", agents: ["claude"] }],
              agents: IDS.map((id) => ({ agent: id, name: NAMES[id], icon: "generic", path: `${HOME}/.${id}/AGENTS.md`, on: true, extra: "" })),
            },
          };
          const posts = [];
          const { ctx, page } = await open(browser, lang, width, "instructions", st, posts, errors);
          const chips = `${view} .lib-set:has(.name:text-is("Team")) > .lib-agents`;
          await page.locator(chips).waitFor();
          assert.deepEqual(await chipsOf(page, chips), ["all", "claude", "codex", "+4"]);
          await page.locator(`${chips} > .lib-ag.more`).click();
          assert.deepEqual(await chipsOf(page, chips), ["all", ...IDS]);
          assert.equal(await page.locator(`${view} .lib-set.open, ${view} .lib-setagents`).count(), 0, "the set didn't open");
          // one of them given it: written, and the row stays open after the redraw
          await page.locator(`${chips} > .lib-ag[data-agent="gemini"]`).click();
          for (let i = 0; i < 100 && !posts.length; i++) await page.waitForTimeout(20);
          assert.deepEqual(posts[0], { setAgents: { team: ["claude", "gemini"] } });
          await page.locator(`${chips} > .lib-ag[data-agent="gemini"].on`).waitFor();
          await page.waitForTimeout(300);
          assert.deepEqual(await chipsOf(page, chips), ["all", ...IDS]);
          assert.deepEqual(await litOf(page, chips), ["claude", "gemini"]);
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await noHandResize(page);
          await ctx.close();
        });

        await t.test(`${lang} ${width} Instructions`, async () => {
          const { ctx, page } = await open(browser, lang, width, "instructions", { servers: [] }, [], errors);
          const list = page.locator(`${view} .lib-list:has(> .lib-hubfolded)`);
          await list.waitFor();
          const names = () => list.evaluate((l) => [...l.children].filter((r) => !r.classList.contains("lib-hubfolded")).map((r) => r.querySelector(".name")?.firstChild?.textContent));
          // the chosen two, and Windsurf, which reads them
          assert.deepEqual(await names(), ["Claude Code", "Codex", "Windsurf"]);
          const fold = list.locator("> .lib-hubfolded");
          assert.equal((await fold.locator(".name").textContent()).trim(), say(lang, "{first} and {n} more", { first: "Cursor, Gemini CLI", n: 1 }));
          // folded as the Agents page folds them, and it says so (ggbr)
          assert.equal(await fold.locator(".lib-foldwhy").textContent(), say(lang, "Not set up", {}));
          await fold.click();
          await page.waitForFunction(() => !document.querySelector("#view-library .lib-hubfolded"));
          const all = page.locator(`${view} .lib-list .lib-row.click .name`);
          const shown = await all.evaluateAll((ns) => ns.map((n) => n.firstChild?.textContent));
          for (const id of IDS) assert(shown.includes(NAMES[id]), NAMES[id]);
          assert.deepEqual(await page.evaluate(() => [document.documentElement.scrollWidth <= innerWidth, scrollX]), [true, 0]);
          await noHandResize(page);
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
