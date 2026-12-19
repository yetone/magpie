// Run with Node's test runner and Playwright on the module path; see README.md.
// xMopf7RF on X: Library's "Skills by agent" and "MCP servers by agent"
// listed Antigravity and Antigravity CLI as two rows, though both read
// ~/.gemini/config (one skills folder, one mcp_config.json): turning one
// off took the other's too. Agents that read the very same skills folder
// (sameSkills) or MCP file (sameMCP) are one row there, named for both,
// shortest first, as the Instructions page's row is ("Antigravity ·
// Antigravity CLI"), with what that one switch is for said over the name;
// its count is what the shared file has, and Turn all off / on posts both
// ids. The MCP router's Connect… sheet lists them as one switch too, and
// counts them as one agent. Grok and Grok CLI, which read files of their
// own, stay two rows. In every language, both engines, at 860px and 420px,
// with no sideways scroll. No backend: the API is faked here;
// MAGPIE_ASSETS selects older assets to see it fail, BROWSER, LANGS and
// WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/emo";
const G = `${HOME}/.gemini/config`;
const agents = (st) => [
  { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, hub: "on" },
  { id: "agy", name: "Antigravity CLI", icon: "antigravity-color", skills: `${G}/skills`, mcp: `${G}/mcp_config.json`, sameSkills: ["antigravity"], sameMCP: ["antigravity"], ...(st.twinsHub ? { hub: "on" } : {}) },
  { id: "antigravity", name: "Antigravity", icon: "antigravity-color", skills: `${G}/skills`, mcp: `${G}/mcp_config.json`, sameSkills: ["agy"], sameMCP: ["agy"], ...(st.twinsHub ? { hub: "on" } : {}) },
  { id: "grok", name: "Grok CLI", icon: "grok", skills: `${HOME}/.grok/skills`, mcp: `${HOME}/.grok/config.toml` },
  { id: "grok-app", name: "Grok", icon: "grok", skills: `${HOME}/Library/Application Support/Grok/agent-home/skills`, mcp: `${HOME}/Library/Application Support/Grok/agent-home/config.toml` },
];
const sk = (name, agents) => ({ name, description: name, kind: "folder", agents });
const sv = (name, agents) => ({ name, transport: "stdio", command: name, args: [], agents });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  mcpHub: !!st.hub, hubPath: "/mcp/magpie/hub/", hubOnDemandQuery: "tools=on-demand", hubOnDemandOver: 10, hubAllTools: true,
  agents: agents(st), instructions: { agents: [], sets: [] }, servers: st.servers, skills: st.skills,
  foundServers: [], projects: [], foundSkills: [], problems: [],
});

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(lib(st));
    const every = url.pathname.match(/^\/api\/library\/(skills|servers)\/agents-all$/);
    if (every) {
      const { agents: ids, on } = req.postDataJSON();
      st.posts.push({ what: every[1], agents: ids, on });
      // what the gateway does: twins are written as one file
      const put = (x) => ({ ...x, agents: on ? [...new Set([...x.agents, ...ids])].sort() : x.agents.filter((a) => !ids.includes(a)) });
      if (every[1] === "skills") st.skills = st.skills.map(put);
      else {
        st.servers = st.servers.map(put);
        if (st.hub && ids.includes("agy")) st.twinsHub = on;
      }
      return json({ ...lib(st), result: { changed: ids } });
    }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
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

// a click where the button is, as the reader's, once it is drawn
const press = async (page, loc) => {
  await loc.waitFor();
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};
const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal")?.getAnimations({ subtree: true }).length);
// what sticks out of the window sideways in the sheet open
const sideways = (page) => page.evaluate(() => {
  const w = document.documentElement.clientWidth, over = [];
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#modal .editor, #modal .row, #modal .row .name, #modal .row button, #modal .row .lib-switch, #modal .bar button")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

const TWINS = "Antigravity · Antigravity CLI";
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "860,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": twins that read one file are one row by agent", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, width, st, tab) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.skillPart", "library"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} }, tab);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, st));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
      return page;
    };
    const byAgent = async (page, head) => {
      await press(page, page.locator(`#view-library ${head} .lib-barmore`));
      const it = page.locator(".row-menu .rm-item.lib-byagent");
      await it.waitFor();
      await press(page, it);
      const sheet = page.locator("#modal .lib-byagent-sheet");
      await sheet.waitFor();
      await settled(page);
      return sheet;
    };
    const rowsOf = (sheet, cls) => sheet.locator(cls).evaluateAll((rs) => rs.map((r) => [r.dataset.agent, r.dataset.members || "", r.querySelector(".name").firstChild.textContent.trim()]));
    const tip = (w) => w("{agents} read the same files: this one switch is for all of them", { agents: "Antigravity, Antigravity CLI" });

    for (const width of WIDTHS) for (const lang of LANGS) {
      const w = (key, vars) => tr(lang, key, vars);
      for (const [kind, tab, head] of [["skills", "skills", ".lib-skillshead"], ["servers", "mcp", ".lib-serverhead"]]) {
        await t.test(`${lang} ${width}px: ${kind} by agent`, async () => {
          const st = { posts: [], skills: [sk("pdf", ["agy", "antigravity"]), sk("tdd", ["claude"]), sk("grill-me", ["grok"])], servers: [sv("fs", ["agy", "antigravity"]), sv("notes", ["claude"]), sv("web", ["grok-app"])] };
          const page = await open(lang, width, st, tab);
          const sheet = await byAgent(page, head);
          const count = (n) => kind === "skills" ? w("{n} of {m} skills", { n, m: 3 }) : w("{n} of {m} servers", { n, m: 3 });
          assert.deepEqual(await rowsOf(sheet, ".lib-byagent-row"), [
            ["claude", "", "Claude Code"],
            ["antigravity", "antigravity\tagy", TWINS],
            ["grok", "", "Grok CLI"],
            ["grok-app", "", "Grok"],
          ], "the twins are one row, Grok's two read files of their own");
          const tw = sheet.locator('.lib-byagent-row[data-agent="antigravity"]');
          assert.equal(await tw.locator(".name").getAttribute("title"), tip(w));
          assert.equal((await tw.locator(".sub").textContent()).trim(), count(1));
          assert.deepEqual(await sideways(page), [], "sideways scroll");

          await press(page, tw.locator("button.lib-agentoff"));
          await page.waitForFunction(() => document.querySelector('#modal .lib-byagent-row[data-agent="antigravity"] .sub')?.textContent.match(/^0/));
          assert.deepEqual(st.posts, [{ what: kind, agents: ["antigravity", "agy"], on: false }]);
          assert.equal((await page.locator("#status").textContent()).trim(), kind === "skills" ? w("Every skill is off for {agent}", { agent: TWINS }) : w("Every server is off for {agent}", { agent: TWINS }));
          assert.equal((await tw.locator(".sub").textContent()).trim(), count(0));

          await press(page, tw.locator("button.lib-agenton"));
          await page.waitForFunction(() => document.querySelector('#modal .lib-byagent-row[data-agent="antigravity"] .sub')?.textContent.match(/^3/));
          assert.deepEqual(st.posts[1], { what: kind, agents: ["antigravity", "agy"], on: true });
          assert.equal((await page.locator("#status").textContent()).trim(), kind === "skills" ? w("{n} skills are on for {agent}", { n: 3, agent: TWINS }) : w("{n} servers are on for {agent}", { n: 3, agent: TWINS }));
          assert.equal(await tw.locator("button.lib-agenton").isDisabled(), true, "nothing left to turn on");
          assert.equal(await sheet.locator(".lib-byagent-row").count(), 4);
          await page.context().close();
        });
      }

      await t.test(`${lang} ${width}px: the MCP router's agents`, async () => {
        const st = { posts: [], hub: true, skills: [], servers: [sv("fs", ["claude", "agy", "antigravity"]), sv("notes", ["claude"])] };
        const page = await open(lang, width, st, "mcp");
        // the router's own part; the list's was opened
        await page.locator('#view-library .lib-mcpparts .opt[data-seg="router"]').click();
        await page.locator("#view-library .lib-hubat .lib-hubconnect").click();
        const sheet = page.locator(".lib-hubsheet");
        await sheet.waitFor();
        const ids = () => sheet.locator(".lib-hubagent").evaluateAll((rs) => rs.map((r) => [r.dataset.agent, r.dataset.members || "", r.dataset.state]));
        const lead = () => sheet.locator(".lib-hublead").textContent().then((x) => x.trim());
        assert.deepEqual((await ids()).sort(), [["antigravity", "antigravity\tagy", "none"], ["claude", "", "on"], ["grok", "", "none"], ["grok-app", "", "none"]]);
        assert.equal(await lead(), w("{on} of {all} agents use the library's servers through magpie", { on: 1, all: 4 }));
        const tw = sheet.locator('.lib-hubagent[data-agent="antigravity"]');
        assert.equal((await tw.locator(".name").first().evaluate((n) => n.firstChild.textContent)).trim(), TWINS);
        assert.equal(await tw.locator(".name").first().getAttribute("title"), tip(w));
        assert.deepEqual(await sideways(page), [], "sideways scroll");

        await tw.locator(".lib-switch").click();
        await page.waitForFunction(() => document.querySelector('.lib-hubagent[data-agent="antigravity"]')?.dataset.state === "on");
        assert.deepEqual(st.posts, [{ what: "servers", agents: ["antigravity", "agy"], on: true }]);
        assert.equal((await page.locator("#status").textContent()).trim(), w("{agent} is connected — restart it to use magpie's tools", { agent: TWINS }));
        assert.equal(await lead(), w("{on} of {all} agents use the library's servers through magpie", { on: 2, all: 4 }));
        assert.equal(await sheet.locator(".lib-hubagent").count(), 4);
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
