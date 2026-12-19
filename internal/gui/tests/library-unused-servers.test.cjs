// Run with Node's test runner and Playwright on the module path; see README.md.
// gandli on X: the Library's MCP servers with no call for 30+ days, turned
// off or removed in one go. magpie answers which ones
// (/api/library/servers/unused, library.UnusedServers: only servers whose
// every call passes the router); the page shows one quiet line over the
// list, with Turn off and Remove, each opening a checklist of those
// servers, every one ticked, saying when each was last called. Turn off
// says what it does (settings kept, to turn on again) and posts the ticked
// names to servers/on-some; Cancel posts nothing; Remove goes through the
// page's own Remove sheet (servers/remove-all). A server that isn't in the
// list, or is off already, is left out of the line. With no such server
// there is no line. At 440px wide in every language, in both engines: no
// sideways scroll. No backend: the API is faked here.
// The MCP tab opens on its servers' part (the Library's tabs are in parts).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/gandli";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const sv = (name, agents, more = {}) => ({ name, transport: "http", command: "", url: "https://example.com/" + name, agents, ...more });
const lib = (servers) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers, skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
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

const DAY = 24 * 3600 * 1000;
function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state.servers));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname === "/api/library/servers/unused") {
      state.asked++;
      // the ones still in the library, an off one too: the page keeps an
      // answer a minute, and a server turned off on its row since is
      // still named in it
      const there = new Set(state.servers.map((s) => s.name));
      return json({ servers: state.unused.filter((u) => there.has(u.name)) });
    }
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "servers/on-some") state.servers = state.servers.map((x) => (body.names.includes(x.name) ? { ...x, hidden: !body.on, agents: body.on ? x.agents : [] } : x));
      if (what === "servers/remove-all") state.servers = state.servers.filter((x) => !body.names.includes(x.name));
      return json({ ...lib(state.servers), result: { changed: ["claude"] } });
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
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-unused, #view-library .lib-unused *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the servers with no call for 30 days, turned off or removed together", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const now = Date.now();
        const state = {
          asked: 0,
          servers: [sv("quiet", ["claude"]), sv("never", ["claude", "codex"], { signIn: { signedIn: true } }), sv("busy", ["claude"]), sv("shut", [], { hidden: true })],
          // shut is off and gone is no server here: neither is offered
          unused: [
            { name: "quiet", days: 40, lastUsed: new Date(now - 40 * DAY).toISOString() },
            { name: "never", days: 31 },
            { name: "shut", days: 50 },
            { name: "gone", days: 60 },
          ],
        };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width: 440, height: 1000 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-server").first().waitFor();

        // one line over the list, naming how many
        const box = v.locator(".lib-unused:not([hidden])");
        await box.waitFor();
        assert.equal(await v.locator(".lib-unused").count(), 1, "one line");
        assert.equal((await box.locator(".lib-unused-top .grow").textContent()).trim(), w("{n} servers have had no calls for 30+ days", { n: 2 }));
        const off = box.locator(".lib-unused-off"), rm = box.locator(".lib-unused-rm");
        assert.equal((await off.textContent()).trim(), w("Turn off unused servers ({n})", { n: 2 }));
        assert.equal((await rm.textContent()).trim(), w("Remove unused servers ({n})", { n: 2 }));
        assert.equal(await off.getAttribute("aria-expanded"), "false");
        assert.deepEqual(await sideways(page), [], "sideways scroll with the line");

        // Turn off: a checklist, every one ticked, when each was last called,
        // and what turning off does
        await off.click();
        const ask = box.locator(".lib-unused-ask");
        await ask.waitFor();
        assert.equal(await box.locator(".lib-unused-off").getAttribute("aria-expanded"), "true");
        const items = ask.locator(".lib-unused-item");
        assert.deepEqual(await items.locator(".lib-unused-name").allTextContents(), ["quiet", "never"]);
        assert.deepEqual((await items.locator(".lib-unused-meta").allTextContents()).map((x) => x.trim()),
          [w("Last call {n} days ago", { n: 40 }), w("No calls in {n} days", { n: 31 })]);
        assert.deepEqual(await items.locator("input").evaluateAll((cs) => cs.map((c) => c.checked)), [true, true]);
        assert.equal((await ask.locator(".lib-unused-says").textContent()).trim(), w("Turned off, a server is given to no agent, project or app. Its settings are kept, and it can be turned on again."));
        const go = ask.locator(".lib-unused-foot button.action");
        assert.equal((await go.textContent()).trim(), w("Turn off {n} servers", { n: 2 }));
        assert.deepEqual(await sideways(page), [], "sideways scroll with the checklist");

        // Cancel posts nothing
        await ask.locator(".lib-unused-foot button", { hasText: w("Cancel") }).click();
        await ask.waitFor({ state: "detached" });
        await page.waitForTimeout(150);
        assert.deepEqual(posts, [], "Cancel posted");

        // untick never: one turned off, and only it posted
        await box.locator(".lib-unused-off").click();
        await ask.waitFor();
        await items.filter({ hasText: "never" }).locator("input").uncheck();
        assert.equal((await go.textContent()).trim(), w("Turn off 1 server"));
        await items.filter({ hasText: "quiet" }).locator("input").uncheck();
        assert.equal(await go.isDisabled(), true, "nothing ticked, and Turn off can be pressed");
        await items.filter({ hasText: "quiet" }).locator("input").check();
        await go.click();
        await page.locator("#status").filter({ hasText: w("{name} is off; its settings are kept", { name: "quiet" }) }).waitFor();
        assert.deepEqual(posts.shift(), { what: "servers/on-some", body: { names: ["quiet"], on: false } });
        assert.equal(state.servers.find((s) => s.name === "quiet").hidden, true);
        // asked again after it, and drawn from magpie's answer: never alone
        await box.locator(".lib-unused-top .grow").filter({ hasText: w("{name} has had no calls for 30+ days", { name: "never" }) }).waitFor();
        assert.equal((await box.locator(".lib-unused-off").textContent()).trim(), w("Turn off unused servers ({n})", { n: 1 }));
        assert.equal(await box.locator(".lib-unused-ask").count(), 0, "the checklist stayed open");

        // Remove goes through the page's own Remove sheet
        await box.locator(".lib-unused-rm").click();
        await ask.waitFor();
        assert.equal(await ask.locator(".lib-unused-says").count(), 0, "Remove's checklist says what Turn off does");
        assert.equal((await go.textContent()).trim(), w("Remove 1 server…"));
        await go.click();
        const sheet = page.locator("#modal .lib-editor");
        await sheet.waitFor();
        await settled(page);
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Remove {name}?", { name: "never" }));
        const said = (await sheet.locator(".lib-confirm").allTextContents()).map((x) => x.trim());
        assert(said.includes(w("magpie's sign-in to {n} of them is forgotten too.", { n: 1 })), "the sheet doesn't say the sign-in goes: " + said);
        assert.deepEqual(posts, [], "the sheet's question posted");
        await sheet.locator(".bar button.danger-fill").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts.shift(), { what: "servers/remove-all", body: { names: ["never"] } });
        await page.locator("#status").filter({ hasText: w("{name} removed", { name: "never" }) }).waitFor();
        // none left: no line
        await v.locator(".lib-unused").first().waitFor({ state: "hidden" });
        assert.equal(await v.locator(".lib-unused:not([hidden])").count(), 0);
        assert.deepEqual(state.servers.map((s) => s.name), ["quiet", "busy", "shut"]);

        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });

  // magpie offering none (or not answering): no line at all
  test(engine + ": no line with no server 30 days unused", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const answer of [{ servers: [] }, null]) {
      const state = { asked: 0, servers: [sv("quiet", ["claude"])], unused: [] };
      const ctx = await browser.newContext({ viewport: { width: 440, height: 900 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const base = server("en", state, []);
      await page.route("**/*", (route) => {
        if (new URL(route.request().url()).pathname === "/api/library/servers/unused") {
          state.asked++;
          return answer ? route.fulfill({ json: answer }) : route.fulfill({ status: 500, body: "the usage log can't be read" });
        }
        return base(route);
      });
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator("#view-library .lib-server").first().waitFor();
      for (let i = 0; i < 50 && !state.asked; i++) await page.waitForTimeout(50);
      assert(state.asked > 0, "the page never asked");
      await page.waitForTimeout(200);
      assert.equal(await page.locator("#view-library .lib-unused:not([hidden])").count(), 0, "a line with " + JSON.stringify(answer));
      assert.deepEqual(errors, []);
      await ctx.close();
    }
  });
}
