// Run with Node's test runner and Playwright on the module path; see README.md.
// 立夏 on Discord: Codex and magpie on Windows, Hermes Agent and magpie on
// Linux, one library through Settings › Sync, and nothing on Windows could
// be ticked for Hermes. An agent on another computer whose library is
// synced with this one (elsewhere, elsewhere.go) is on the MCP, Skills,
// Subagents and Instructions pages with this computer's: its chip lit as
// the library has it, quietly dimmer, its tooltip naming the computer, and
// a click sent as any is, for that computer to write at its next sync. A
// server kept to this computer (Local) isn't offered to it, nor is it in
// the router's agents or the skills' How list. Its Instructions row is at
// its file there, no link to a file here, and says when the change is
// written. Chromium and WebKit, 1100px and 390px, in en, zh, zh-TW, ja and
// de. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { expectStatus } = require("./reader.cjs");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "C:\\Users\\me", PC = "linux-box", HERMES = "Hermes Agent";
const srv = (name, agents, more = {}) => ({ name, transport: "stdio", command: "uvx", args: [name], agents, ...more });
const skill = (name, agents) => ({ name, description: name + " does a thing", kind: "local", agents });
const sub = (name, agents) => ({ name, description: "Reviews a diff", prompt: "Review it.", skills: [], mcp: [], agents });
const instr = (on) => ({
  shared: "Be brief.", sets: [{ id: "default", name: "", on: true, text: "Be brief." }],
  agents: [
    { agent: "codex", name: "Codex", icon: "", path: `${HOME}\\.codex\\AGENTS.md`, on: on.includes("codex"), extra: "" },
    { agent: "hermes", name: HERMES, icon: "", path: "/home/me/.hermes/SOUL.md", on: on.includes("hermes"), extra: "", elsewhere: [PC] },
  ],
});
const lib = (state) => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: [
    { id: "codex", name: "Codex", icon: "", instructions: `${HOME}\\.codex\\AGENTS.md`, mcp: `${HOME}\\.codex\\config.toml`, skills: `${HOME}\\.codex\\skills`, noSSE: true },
    { id: "hermes", name: HERMES, icon: "", instructions: "/home/me/.hermes/SOUL.md", mcp: "/home/me/.hermes/config.yaml", skills: "/home/me/.hermes/skills", elsewhere: [PC] },
  ],
  servers: state.servers, skills: state.skills, subagents: state.subagents,
  subagentAgents: [{ id: "codex", dir: `${HOME}\\.codex\\agents`, model: true, effort: true }, { id: "hermes", dir: "/home/me/.hermes/agents", elsewhere: [PC] }],
  instructions: state.instr, foundServers: [], projects: [], foundSkills: [], problems: [],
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

function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    if (url.pathname === "/api/library/reveal") { (state.reveals ||= []).push(req.postDataJSON()); return json({}); }
    if (url.pathname === "/api/library/market/translate") return json({ texts: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.includes("/check")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      const set = (list) => list.map((x) => (x.name === body.name ? { ...x, agents: [...body.agents].sort() } : x));
      if (what === "instructions/save") {
        state.instr = instr(body.agents);
        return json({ part: "instructions", instructions: state.instr, result: { changed: [] } });
      }
      if (what === "servers/agents") state.servers = set(state.servers);
      if (what === "skills/agents") state.skills = set(state.skills);
      if (what === "subagents/agents") state.subagents = set(state.subagents);
      return json({ ...lib(state), result: { changed: [] } });
    }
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

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-row, #view-library .lib-agents")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

// the pages with chips: the row's class, and the row ticked for Hermes
const PAGES = {
  mcp: { row: ".lib-server", what: "servers/agents", on: "fetch", off: "git" },
  skills: { row: ".lib-skill", what: "skills/agents", on: "pdf", off: "csv" },
  subagents: { row: ".lib-subagent", what: "subagents/agents", on: "planner", off: "reviewer" },
};

async function open(browser, lang, width, tab, state, posts, errors) {
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  // the rows are in the list parts: MCP and Skills open on their router part
  await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.skillPart", "library"); } catch {} }, tab);
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
  await page.route("**/*", server(lang, state, posts));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  return { ctx, page, v: page.locator("#view-library") };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent on another synced computer is ticked here", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const named = { agent: HERMES, computer: PC };
        for (const [tab, g] of Object.entries(PAGES)) {
          const state = {
            servers: [srv("fetch", ["codex", "hermes"]), srv("git", ["codex"]), srv("mine", ["codex"], { local: true })],
            skills: [skill("pdf", ["codex", "hermes"]), skill("csv", ["codex"])],
            subagents: [sub("planner", ["codex", "hermes"]), sub("reviewer", ["codex"])],
            instr: instr([]),
          };
          const posts = [], errors = [];
          const { ctx, page, v } = await open(browser, lang, width, tab, state, posts, errors);
          const row = (name) => v.locator(g.row).filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
          const chips = (name) => row(name).locator(":scope > .lib-agents > .lib-ag[data-agent]").evaluateAll((cs) => cs.map((c) => c.dataset.agent));
          const chip = (name, id) => row(name).locator(`.lib-ag[data-agent="${id}"]`);
          await row(g.off).waitFor();

          assert.deepEqual(await chips(g.on), ["codex", "hermes"], tab);
          assert.deepEqual(await chips(g.off), ["codex", "hermes"], tab);
          for (const [name, has] of [[g.on, true], [g.off, false]]) {
            const h = chip(name, "hermes");
            assert.match(await h.getAttribute("class"), /\belsewhere\b/);
            assert.doesNotMatch(await h.getAttribute("class"), /\b(blocked|asleep|gone)\b/);
            assert.equal(await h.getAttribute("aria-disabled"), null);
            assert.equal(await h.getAttribute("aria-pressed"), String(has));
            assert.equal(await h.getAttribute("title"), has ? w("{agent} on {computer} has it — click to take it away", named) : w("Give it to {agent} on {computer}", named));
          }
          assert.doesNotMatch(await chip(g.off, "codex").getAttribute("class"), /\belsewhere\b/);
          // a server kept to this computer isn't offered to it
          if (tab === "mcp") assert.deepEqual(await chips("mine"), ["codex"]);
          assert.deepEqual(await sideways(page), [], tab + ": sideways with the rows");

          // Hermes given the other: sent as any tick is
          await row(g.off).locator(":scope > .lib-agents").hover();
          await chip(g.off, "hermes").click();
          await page.waitForTimeout(300);
          assert.deepEqual(posts, [{ what: g.what, body: { name: g.off, agents: ["codex", "hermes"] } }], tab);
          assert.deepEqual(errors, [], tab);
          await ctx.close();
        }
      });
    }
  });

  test(engine + ": an agent on another synced computer is on the Instructions page", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { servers: [], skills: [], subagents: [], instr: instr(["codex"]) };
        const posts = [], errors = [];
        const { ctx, page, v } = await open(browser, lang, width, "instructions", state, posts, errors);
        const row = (name) => v.locator(".lib-row:not(.lib-set)").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
        const sw = (name) => row(name).locator(".lib-switch");
        await row(HERMES).waitFor();

        assert.match(await row(HERMES).getAttribute("class"), /\belsewhere\b/);
        assert.doesNotMatch(await row("Codex").getAttribute("class"), /\belsewhere\b/);
        // its file there, no link to a file here
        assert.equal(await row(HERMES).locator(".sub").textContent(), PC + " · /home/me/.hermes/SOUL.md");
        assert.equal(await row(HERMES).locator(".lib-path").count(), 0);
        assert.equal(await sw(HERMES).getAttribute("aria-checked"), "false");
        assert.equal(await sw(HERMES).getAttribute("aria-disabled"), null);
        assert.deepEqual(await sideways(page), [], "sideways with the rows");

        // switched on: sent, and the status says where and when it's written
        const said = w("{computer} writes the change into {agent}'s file at its next sync", { agent: HERMES, computer: PC });
        await sw(HERMES).click();
        await expectStatus(page, said, { posts });
        assert.deepEqual(posts, [{ what: "instructions/save", body: { agents: ["codex", "hermes"] } }]);
        assert.equal(await sw(HERMES).getAttribute("aria-checked"), "true");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
