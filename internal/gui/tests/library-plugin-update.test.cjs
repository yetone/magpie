// Run with Node's test runner and Playwright on the module path; see README.md.
// jxqdeyouxiang on X: a Claude plugin's update was only in its dialog, and
// said nothing of whether anything changed. The plugins are checked as the
// skills are: the page checks by itself when the server says it is due, a
// plugin with a change at its source is tagged Update available, the
// heading's Update {n} updates just those, each row has the skill rows'
// Update, and the toast says updated or already up to date. ⋯ holds Check
// for updates and Update all. In en, zh, zh-TW, ja and de, in Chromium and
// WebKit. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/chuan";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const plugin = (name, more) => ({ name, version: "1.0.0", agents: ["claude"], skills: [name + "-a"], source: `https://github.com/acme/${name}`, installed: "2026-12-01", ...more });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: [], hookAgents: [], subagents: [], subagentAgents: [],
  pluginCheckDue: st.due,
  plugins: st.plugins.map((p) => ({ ...p, check: st.checks[p.name] })),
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

function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(st));
    if (url.pathname.startsWith("/api/library/plugins/") && req.method() === "POST") {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "plugins/check") {
        st.due = false;
        st.checks = Object.fromEntries(st.plugins.map((p) => [p.name, { name: p.name, status: st.changed.includes(p.name) ? "update" : "current" }]));
        return json(lib(st));
      }
      const names = what === "plugins/update" ? [body.name] : what === "plugins/update-some" ? body.names : st.plugins.filter((p) => p.source).map((p) => p.name);
      const current = names.filter((n) => !st.changed.includes(n));
      st.changed = st.changed.filter((n) => !names.includes(n));
      for (const n of names) delete st.checks[n];
      return json({ ...lib(st), result: { changed: ["claude"], updated: what === "plugins/update" ? undefined : names, current } });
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

// nothing wider than the window: the page, the Library and its rows
const sideways = (page) => page.evaluate(() => {
  const over = [], w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-plugin, #view-library .lib-pluginshead, #view-library .lib-pluginshead *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Claude plugins are checked and updated as skills are", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { due: true, checks: {}, changed: ["code-kit"], plugins: [plugin("code-kit"), plugin("docs-kit"), plugin("local-kit", { source: "" })] };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width: 420, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "plugins"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const row = (name) => v.locator(".lib-plugin").filter({ has: page.locator(".name", { hasText: name }) });
        const statusIs = (x) => page.waitForFunction((x) => document.querySelector("#status").textContent.trim() === x, x);

        // due: the page checks by itself, and says only what it found
        await statusIs(w("1 Claude plugin has an update"));
        assert.deepEqual(posts.shift(), { what: "plugins/check", body: {} });
        await row("code-kit").locator(".lib-new").waitFor();
        assert.equal((await row("code-kit").locator(".lib-new").textContent()).trim(), w("Update available"));
        assert.equal(await row("docs-kit").locator(".lib-new").count(), 0);
        const head = v.locator(".lib-pluginshead");
        assert.equal((await head.locator(".label").textContent()).trim(), w("In the library"));
        const upN = head.locator("button.action.lib-updall:not(.lib-barmore)");
        assert.equal((await upN.textContent()).trim(), w("Update {n}", { n: 1 }));
        // a plugin with no source has nothing to update from
        assert.equal(await row("local-kit").locator(".lib-rowacts button").count(), 0);
        assert.deepEqual(await sideways(page), [], "sideways scroll at 420");

        // a row's Update on one that hasn't changed says so
        await row("docs-kit").hover();
        await row("docs-kit").locator(".lib-rowacts button.lib-icon").click();
        await statusIs(w("{name} is already up to date", { name: "docs-kit" }));
        assert.deepEqual(posts.shift(), { what: "plugins/update", body: { name: "docs-kit" } });

        // Update 1 updates the changed one only
        await upN.click();
        await statusIs(w("{name} is updated", { name: "code-kit" }));
        assert.deepEqual(posts.shift(), { what: "plugins/update-some", body: { names: ["code-kit"] } });
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-plugin .lib-new"));
        assert.equal(await head.locator("button.action.lib-updall:not(.lib-barmore)").count(), 0, "Update {n} after the update");

        // ⋯: Check for updates says all is current; Update all, the two with a
        // source
        await head.locator(".lib-barmore").click();
        await page.locator(".rm-item.lib-check").click();
        await statusIs(w("Every Claude plugin is up to date"));
        assert.deepEqual(posts.shift(), { what: "plugins/check", body: {} });
        await head.locator(".lib-barmore").click();
        await page.locator(".rm-item.lib-updallnow").click();
        await statusIs(w("{n} Claude plugins up to date", { n: 2 }));
        assert.deepEqual(posts.shift(), { what: "plugins/update-all", body: {} });

        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
