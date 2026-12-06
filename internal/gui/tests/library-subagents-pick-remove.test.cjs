// Run with Node's test runner and Playwright on the module path; see README.md.
// chenxiang on Discord: the library's subagents went one at a time, from
// each one's editor. The Subagents page now has Select and Remove all, as
// Hooks has: Select puts a box on each row (a row's click ticks it, not
// the editor), and the bar's Remove… asks first in the page (no
// window.confirm), naming how many and the agents they're taken from, and
// posts the names picked to subagents/remove-all. Cancel posts nothing.
// Remove all asks the same and takes every one. The bar has no agent
// chips: a subagent's agents are ticked on its own row. Chromium and
// WebKit, 1100px and 390px, in en, zh, zh-TW, ja and de; nothing runs off
// the page sideways. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const sub = (name, agents) => ({ name, description: name + " helps", prompt: "Help.", skills: [], mcp: [], agents });
const lib = (subagents) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  subagents,
  subagentAgents: [{ id: "claude", dir: `${HOME}/.claude/agents`, skills: true, mcp: true, effort: true }, { id: "codex", dir: `${HOME}/.codex/agents`, model: true, effort: true }],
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

// remove-all as RemoveSubagents answers: every name goes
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
      if (what === "subagents/remove-all") {
        state.subagents = state.subagents.filter((s) => !body.names.includes(s.name));
        return json({ ...lib(state.subagents), result: { changed: ["claude", "codex"] } });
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
// nothing wider than the window: the page, the Library, its rows, bar and sheet
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-subagent, #view-library .lib-subagenthead, #view-library .lib-subagenthead > *, #view-library .lib-pickbar, #view-library .lib-pickbar > *, #modal .lib-editor, #modal .lib-editor .bar > *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": some subagents, or all, out of the library at once", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 390]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { subagents: [sub("reviewer", ["claude"]), sub("planner", ["claude", "codex"]), sub("tester", ["codex"]), sub("writer", [])] };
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
        const row = (name) => v.locator(".lib-subagent").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
        const shown = async () => (await v.locator(".lib-subagent .who > .name").evaluateAll((ns) => ns.map((n) => n.firstChild.textContent))).sort();
        await row("writer").waitFor();
        const head = v.locator(".lib-subagenthead"), select = head.locator(".lib-select"), every = head.locator(".lib-everyrm");
        const bar = v.locator(".lib-pickbar"), rm = bar.locator(".lib-pickrm");
        const sheet = page.locator("#modal .lib-editor");

        assert.equal((await select.textContent()).trim(), w("Select"));
        assert.equal(await select.getAttribute("title"), w("Pick some subagents and remove them together"));
        assert.equal((await every.textContent()).trim(), w("Remove all"));
        assert.equal(await every.getAttribute("title"), w("Take all {count} subagents out of the library", { count: 4 }));
        assert.equal(await bar.count(), 0);
        assert.deepEqual(await sideways(page), [], "sideways with the heading");

        // Select: a box on each row, the bar saying what it's for
        await select.click();
        await bar.locator(".lib-pickn.none").filter({ hasText: w("Pick subagents to remove them together") }).waitFor();
        assert.equal(await select.getAttribute("title"), w("Stop picking subagents"));
        assert.equal(await v.locator(".lib-subagent .lib-pickbox").count(), 4);
        assert.equal(await rm.count(), 0, "Remove with nothing picked");
        // a row's click ticks its box; no editor opens
        await row("reviewer").locator(".lib-subagentdesc").click();
        await bar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 1 }) }).waitFor();
        assert.equal(await sheet.count(), 0, "a row's click opened the editor");
        await row("tester").locator(".lib-pickbox").click();
        await bar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 2 }) }).waitFor();
        assert.match(await row("reviewer").getAttribute("class"), /\bpicked\b/);
        assert.doesNotMatch(await row("planner").getAttribute("class"), /\bpicked\b/);
        assert.equal(await bar.locator(".lib-ag").count(), 0, "agent chips on the bar");
        assert.equal((await rm.textContent()).trim(), w("Remove…"));
        assert.equal(await rm.getAttribute("title"), w("Take the subagents picked out of the library"));
        assert.deepEqual(await sideways(page), [], "sideways with the bar");

        // asked first, naming how many and from whom; Cancel posts nothing
        await rm.click();
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove {count} subagents?", { count: 2 }));
        assert.deepEqual((await sheet.locator(".lib-confirm").allTextContents()).map((s) => s.trim()), [
          w("They are taken out of the library and out of {agents}.", { agents: "Claude Code, Codex" }),
          w("Subagents your agents have that aren't in the library stay as they are, and so does one you changed in an agent's file."),
        ]);
        assert.equal((await sheet.locator(".bar button.primary").textContent()).trim(), w("Remove {n}", { n: 2 }));
        assert.deepEqual(await sideways(page), [], "sideways with the sheet");
        await sheet.locator(".bar button", { hasText: w("Cancel") }).click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts, [], "Cancel posted");
        assert.equal((await shown()).length, 4);

        // Remove: the two go, the others stay, nothing is picked
        await rm.click();
        await sheet.waitFor();
        await settled(page);
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts.shift(), { what: "subagents/remove-all", body: { names: ["reviewer", "tester"] } });
        await page.locator("#status").filter({ hasText: w("{count} subagents removed", { count: 2 }) }).waitFor();
        assert.deepEqual(await shown(), ["planner", "writer"]);
        await bar.locator(".lib-pickn.none").waitFor();

        // Done, then Remove all: asked the same, every one taken
        await select.click();
        assert.equal(await v.locator(".lib-pickbox").count(), 0);
        await every.click();
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove all {count} subagents?", { count: 2 }));
        assert.equal((await sheet.locator(".bar button.primary").textContent()).trim(), w("Remove all {n}", { n: 2 }));
        await sheet.locator(".bar button.primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts.shift(), { what: "subagents/remove-all", body: { names: ["planner", "writer"] } });
        await page.locator("#status").filter({ hasText: w("{count} subagents removed", { count: 2 }) }).waitFor();
        assert.deepEqual(await shown(), []);
        assert.equal(await head.count(), 0);
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
