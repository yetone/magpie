// Run with Node's test runner and Playwright on the module path; see README.md.
// chenxiang on Discord: "是否考虑加个按agent批量启用". The Subagents
// page's heading has By agent, as the skills' and servers' have (#475): a
// sheet listing each agent that takes subagents, WSL's OpenCode among
// them, with how many it has, a Turn all on and a Turn all off. Each posts
// that one agent to subagents/agents-all, and every row's chip follows;
// the other agents keep theirs. An agent magpie can't write into (a WSL
// one whose folder is a link it couldn't follow) isn't given more.
// Chromium and WebKit, 1100px and 390px, in en, zh, zh-TW, ja and de;
// nothing runs off the page sideways. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const WSL = "opencode@wsl:Ubuntu", DEAD = "claude@wsl:Ubuntu";
const NO = "~/.claude in WSL Ubuntu is a link magpie couldn't follow (readlink -f there failed), so nothing is written through it; check where it points from a shell there";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const sub = (name, agents) => ({ name, description: name + " helps", prompt: "Help.", skills: [], mcp: [], agents });
const lib = (subagents) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("opencode", "OpenCode"), agent(WSL, "OpenCode (Ubuntu)"), agent(DEAD, "Claude Code (Ubuntu)")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  subagents,
  subagentAgents: [{ id: "claude", dir: `${HOME}/.claude/agents`, skills: true, mcp: true, effort: true }, { id: "opencode", dir: `${HOME}/.config/opencode/agents` }, { id: WSL, wsl: true }, { id: DEAD, wsl: true, no: NO }],
});

let I18N;
// the words the page says in lang; a string missing from a language fails
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

// agents-all as EverySubagentAgents answers
function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state.subagents));
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "subagents/agents-all") {
        state.subagents = state.subagents.map((s) => ({ ...s, agents: body.on ? [...new Set([...s.agents, ...body.agents])].sort() : s.agents.filter((a) => !body.agents.includes(a)) }));
        return json({ ...lib(state.subagents), result: { changed: body.agents } });
      }
      return json(lib(state.subagents));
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

const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);
// nothing wider than the window: the page, the Library, its heading and the sheet
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-subagent, #view-library .lib-subagenthead, #view-library .lib-subagenthead > *, #modal .lib-editor, #modal .lib-byagent-row, #modal .lib-byagent-row button, #modal .lib-editor .bar > *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": every subagent on or off for one agent, WSL's too", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { subagents: [sub("reviewer", ["claude"]), sub("planner", ["claude", "opencode"]), sub("tester", [])] };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "subagents"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-subagent").first().waitFor();
        const lit = (id) => v.locator(`.lib-subagent .lib-ag.on[data-agent="${id}"]`).count();
        const by = v.locator(".lib-subagenthead .lib-byagent");
        assert.equal((await by.textContent()).trim(), w("By agent"));
        assert.equal(await by.getAttribute("title"), w("Turn every subagent on or off for one agent"));
        assert.deepEqual(await sideways(page), [], "sideways with the heading");

        await by.click();
        const sheet = page.locator("#modal .lib-byagent-sheet");
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Subagents by agent"));
        assert.equal((await sheet.locator(".lib-confirm").textContent()).trim(), w("Every subagent on or off for one agent; the others keep theirs. Turned off, they stay in the library."));
        assert.deepEqual(await sheet.locator(".lib-byagent-row").evaluateAll((rs) => rs.map((r) => r.dataset.agent)), ["claude", "opencode", WSL, DEAD]);
        const row = (id) => sheet.locator(`.lib-byagent-row[data-agent="${id}"]`);
        const n = (id) => row(id).locator(".sub").textContent().then((s) => s.trim());
        assert.equal(await n(WSL), w("{n} of {m} subagents", { n: 0, m: 3 }));
        assert.equal(await row(DEAD).locator("button.lib-agenton").isDisabled(), true, "an agent magpie can't write into isn't given more");
        assert.equal(await row(WSL).locator("button.lib-agenton").getAttribute("title"), w("Give {agent} every subagent", { agent: "OpenCode (Ubuntu)" }));
        assert.deepEqual(await sideways(page), [], "sideways with the sheet");

        // every one on for WSL's OpenCode; the others keep theirs
        await row(WSL).locator("button.lib-agenton").click();
        await page.locator("#status").filter({ hasText: w("{count} subagents are on for {agent}", { count: 3, agent: "OpenCode (Ubuntu)" }) }).waitFor();
        assert.deepEqual(posts.shift(), { what: "subagents/agents-all", body: { agents: [WSL], on: true } });
        assert.equal(await n(WSL), w("{n} of {m} subagents", { n: 3, m: 3 }));
        assert.equal(await row(WSL).locator("button.lib-agenton").isDisabled(), true, "nothing left to turn on");
        assert.equal(await lit(WSL), 3, "every row's chip for it is lit");
        assert.equal(await lit("claude"), 2, "Claude Code keeps what it had");

        // and off for Claude Code
        await row("claude").locator("button.lib-agentoff").click();
        await page.locator("#status").filter({ hasText: w("Every subagent is off for {agent}", { agent: "Claude Code" }) }).waitFor();
        assert.deepEqual(posts.shift(), { what: "subagents/agents-all", body: { agents: ["claude"], on: false } });
        assert.equal(await lit("claude"), 0);
        assert.equal(await lit(WSL), 3);
        assert.equal(await lit("opencode"), 1);

        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
