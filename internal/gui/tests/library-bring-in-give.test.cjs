// Run with Node's test runner and Playwright on the module path; see README.md.
// @jtbbtnt54249 on X: "从一个agent导入资源库再导入其他agent太麻烦了，而且要一个
// 个点", and then, of the ways offered, "导入时勾选给哪些 Agent 开启，一步到位".
// "In your agents", a part of the Skills and the MCP servers tabs, has a
// Select for skills and for MCP servers: a ⌘-click
// (Ctrl elsewhere) on a row starts it with that row picked, a shift-click
// picks the rows between. Every Bring in (the bar's, a row's) opens the
// app menu of the agents: one that has them already ticked, and kept so,
// the others to tick, Bring in at its foot. That brings them in
// (skills/import-all, servers/import-some, or a row's import) and gives
// them to every agent ticked in one post (agents-some); a click outside
// brings in nothing. One that couldn't be brought in is said, stays in the
// agents' list, and isn't given. A ⌘-click on a library row starts the
// library's Select the same way, in the library's part. Chromium and WebKit, 1100px and 420px,
// en, zh, zh-TW, ja and de; no click moves the page, nothing runs off it
// sideways. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/jt";
const MOD = process.platform === "darwin" ? "Meta" : "Control";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const fsk = (name) => ({ name, description: name + " does a thing", agents: ["claude"] });
const sv = (name, agents) => ({ name, transport: "stdio", command: name + "-mcp", agents });
const STUCK = "the folder couldn't be copied: permission denied";
const lib = (state) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("opencode", "OpenCode"), agent("goose", "Goose")],
  instructions: { agents: [] }, projects: [], problems: [],
  skills: state.skills, foundSkills: state.foundSkills,
  servers: state.servers, foundServers: state.foundServers,
});
const fresh = () => ({
  skills: [{ name: "lib-a", description: "Mine", kind: "local", agents: ["claude"] }],
  foundSkills: ["alpha", "beta", "gamma", "delta", "stuck"].map(fsk),
  servers: [sv("lib-s", ["claude"]), sv("lib-t", ["claude"])],
  foundServers: [{ server: sv("gh", ["claude"]) }, { server: sv("notes", ["claude"]) }, { server: sv("web", ["claude"]) }, { server: sv("node_repl", ["codex"]), own: true }],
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

// as the library answers: import-all brings in all but "stuck", which it
// says; agents-some sets the agents of every one named
function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "skills/import-all") {
        const no = body.names.filter((n) => n === "stuck").map((n) => ({ what: "skill:" + n, error: STUCK }));
        for (const n of body.names.filter((x) => x !== "stuck")) {
          const f = state.foundSkills.find((x) => x.name === n);
          state.foundSkills = state.foundSkills.filter((x) => x !== f);
          state.skills.push({ name: n, description: f.description, kind: "local", agents: [...f.agents] });
        }
        return json({ ...lib(state), result: { changed: ["claude"], unimported: no.length ? no : undefined } });
      }
      if (what === "skills/import") {
        const f = state.foundSkills.find((x) => x.name === body.name);
        state.foundSkills = state.foundSkills.filter((x) => x !== f);
        state.skills.push({ name: f.name, description: f.description, kind: "local", agents: [...f.agents] });
        return json({ ...lib(state), result: { changed: ["claude"] } });
      }
      if (what === "servers/import-some" || what === "servers/import") {
        for (const n of body.names || [body.name]) {
          const f = state.foundServers.find((x) => x.server.name === n);
          state.foundServers = state.foundServers.filter((x) => x !== f);
          state.servers.push({ ...f.server, agents: [...f.server.agents] });
        }
        return json({ ...lib(state), result: { changed: ["claude"] } });
      }
      if (what === "skills/agents-some" || what === "servers/agents-some") {
        for (const it of what.startsWith("skills") ? state.skills : state.servers) {
          if (!body.names.includes(it.name)) continue;
          it.agents = body.on ? [...new Set([...it.agents, ...body.agents])] : it.agents.filter((a) => !body.agents.includes(a));
        }
        return json({ ...lib(state), result: { changed: body.agents } });
      }
      return json(lib(state));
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

// where a click goes: a row's name, not its middle, which may be its
// icons or a server's status, a button of its own
const spot = async (loc) => {
  const name = loc.locator(".who > .name").first();
  return (await name.count()) ? name.boundingBox() : loc.boundingBox();
};
// the reader scrolls (not a click) till what they'll press is out from
// under the bar that stays in view at the list's foot
const still = (page) => page.evaluate(() => new Promise((done) => {
  const at = () => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop).join(" ");
  let last = at(), n = 0;
  const tick = () => { const now = at(); n = now === last ? n + 1 : 0; last = now; n >= 5 ? done() : requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
}));
const reach = async (page, loc) => {
  for (let i = 0; i < 20; i++) {
    // where it is once the wheel has come to rest, not on the way
    await still(page);
    const b = await spot(loc);
    // the row was drawn again (the page's first loads) as it was found
    if (!b) { await page.waitForTimeout(80); continue; }
    if (await loc.evaluate((e, [x, y]) => e.contains(document.elementFromPoint(x, y)), [b.x + Math.min(b.width / 2, 120), b.y + b.height / 2])) return;
    // the wheel over the middle of the view, which is the list
    const vh = page.viewportSize().height, up = b.y + b.height / 2 < vh / 2;
    await page.mouse.move(b.x + Math.min(b.width / 2, 120), vh / 2);
    await page.mouse.wheel(0, up ? -120 : 120);
    await page.waitForTimeout(80);
  }
  const b = await spot(loc);
  const over = b && await page.evaluate(([x, y]) => { const e = document.elementFromPoint(x, y); return e ? e.outerHTML.slice(0, 160) : "nothing"; }, [b.x + Math.min(b.width / 2, 120), b.y + b.height / 2]);
  assert.fail(`${loc} is never out from under the bar: ${JSON.stringify(b)} ${over}`);
};
// a click where the thing is, a key held if asked; nothing scrolls, and
// what was clicked stays put. Some clicks change what is above what was
// clicked (held): a ⌘-click starts a Select, and Done gives each row its
// chips back, which at 420px takes a row a line more. The page then
// follows to keep what was clicked where it was (app.js's hold): for
// Done, gone with its bar, what is below it (keep) stays put
const press = async (page, loc, key, held, keep) => {
  await reach(page, loc);
  await page.waitForFunction(() => !document.querySelector("#view-library").getAnimations({ subtree: true }).some((a) => a.effect?.getComputedTiming().endTime !== Infinity));
  const b = await loc.boundingBox();
  const sel = String(loc);
  const scrolls = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => (e.id || e.className) + ":" + e.scrollTop).join(" "));
  const top = await scrolls();
  const at = await spot(loc), kept = keep && await keep.boundingBox();
  if (key) await page.keyboard.down(key);
  await page.mouse.click(at.x + Math.min(at.width / 2, 120), at.y + at.height / 2);
  if (key) await page.keyboard.up(key);
  await page.waitForTimeout(200);
  if (!held) assert.equal(await scrolls(), top, `${sel}'s click scrolled the page`);
  if (kept) {
    const k = await keep.boundingBox();
    assert(k && Math.abs(k.y - kept.y) <= 1, `${keep} moved on the screen from ${Math.round(kept.y)} to ${k && Math.round(k.y)} under ${sel}`);
  }
  if (!(await loc.count())) return;
  const a = await loc.boundingBox();
  if (a && a.width) assert(Math.abs(a.y - b.y) <= 1, `${sel} moved on the screen from ${Math.round(b.y)} to ${Math.round(a.y)}`);
};
// the agents' menu: its names, which are ticked, and that it is on the
// screen whole
const menuOf = (page) => page.locator(".proto-menu");
const ticks = (page) => menuOf(page).locator(".pm-item").evaluateAll((es) => es.map((e) => (e.getAttribute("aria-checked") === "true" ? "✓ " : "") + e.querySelector(".pm-name").textContent));
const inView = async (page) => {
  const r = await menuOf(page).boundingBox(), vw = page.viewportSize().width, vh = page.viewportSize().height;
  assert(r && r.x >= 0 && r.x + r.width <= vw + 0.5 && r.y >= 0 && r.y + r.height <= vh + 0.5, `the menu runs off the window: ${JSON.stringify(r)}`);
};
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-row, #view-library .lib-foundhead > *, #view-library .lib-pickbar > *, #view-library .lib-pickbar .lib-ag")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what one agent has, brought in and given to the others together", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = fresh();
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { if (!localStorage.getItem("magpie.libTab")) localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "found"); localStorage.setItem("magpie.mcpPart", "found"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const named = (sel, name) => v.locator(sel).filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
        const found = (name) => named(".lib-found", name);
        const mine = (name) => named(".lib-skill", name);
        const fbar = v.locator(".lib-foundbar"), lbar = v.locator(".lib-pickbar:not(.lib-foundbar)");
        const checked = (loc) => loc.locator(":scope > .lib-pickbox").isChecked();
        await found("stuck").waitFor();

        // skills: a ⌘-click starts the Select with that row picked, its
        // own buttons giving way; a shift-click picks those between
        await press(page, found("alpha"), MOD);
        await fbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 1 }) }).waitFor();
        assert.equal(await checked(found("alpha")), true);
        assert.equal(await v.locator(".lib-found button.action").count(), 0, "a row kept its Bring in");
        await press(page, found("gamma"), "Shift");
        await fbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 3 }) }).waitFor();
        for (const n of ["alpha", "beta", "gamma"]) assert.equal(await checked(found(n)), true, n + " left out of the range");
        assert.equal(await checked(found("delta")), false);
        // and a plain click on a row picks it too
        await press(page, found("stuck"));
        await fbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 4 }) }).waitFor();
        const bring = fbar.locator(".lib-pickimport");
        assert.equal((await bring.textContent()).trim(), w("Bring in"));
        assert.deepEqual(await sideways(page), [], "sideways with the agents' Select");
        assert.deepEqual(posts, []);

        // its Bring in asks which agents get them: Claude Code has them
        // and keeps them, the others start unticked
        await press(page, bring);
        await menuOf(page).waitFor();
        assert.equal((await menuOf(page).locator(".pm-head").textContent()).trim(), w("Agents"));
        assert.deepEqual(await ticks(page), ["✓ Claude Code", "Codex", "OpenCode", "Goose", w("Bring in")]);
        await inView(page);
        await menuOf(page).locator(".pm-item", { hasText: "Claude Code" }).click();
        for (const n of ["Codex", "OpenCode"]) await menuOf(page).locator(".pm-item", { hasText: n }).click();
        assert.deepEqual(await ticks(page), ["✓ Claude Code", "✓ Codex", "✓ OpenCode", "Goose", w("Bring in")]);
        assert.deepEqual(posts, [], "a tick posted");

        // brought in and given in the one step; the one that couldn't be
        // brought in is said, stays in the agents' list, and isn't given
        await menuOf(page).locator(".pm-go").click();
        await page.locator("#status").filter({ hasText: w("{n} skills are in the library now, for {agents}", { n: 3, agents: "Claude Code, Codex, OpenCode" }) + " · " + w("{name} wasn't brought in: {error}", { name: "stuck", error: STUCK }) }).waitFor();
        assert.deepEqual(posts.splice(0), [
          { what: "skills/import-all", body: { names: ["alpha", "beta", "gamma", "stuck"] } },
          { what: "skills/agents-some", body: { names: ["alpha", "beta", "gamma"], agents: ["codex", "opencode"], on: true } },
        ]);
        for (const n of ["alpha", "beta", "gamma"]) assert.deepEqual(state.skills.find((s) => s.name === n).agents, ["claude", "codex", "opencode"]);
        assert.equal(await menuOf(page).count(), 0);
        assert.equal(await fbar.count(), 0, "the agents' Select stayed on");
        assert.equal(await v.locator(".lib-pickbar").count(), 0, "a Select started in the library");
        assert.equal(await found("stuck").count(), 1);
        assert.deepEqual(await sideways(page), [], "sideways once brought in");

        // a row's Bring in asks the same; a click outside brings in nothing
        await press(page, found("delta").locator("button.action"));
        await menuOf(page).waitFor();
        await inView(page);
        await page.mouse.click(2, 2);
        await page.waitForTimeout(150);
        assert.equal(await menuOf(page).count(), 0);
        assert.deepEqual(posts, [], "a click outside brought it in");
        await press(page, found("delta").locator("button.action"));
        await menuOf(page).locator(".pm-item", { hasText: "Goose" }).click();
        await menuOf(page).locator(".pm-go").click();
        await page.locator("#status").filter({ hasText: w("{name} is in the library now, for {agents}", { name: "delta", agents: "Claude Code, Goose" }) }).waitFor();
        assert.deepEqual(posts.splice(0), [
          { what: "skills/import", body: { name: "delta" } },
          { what: "skills/agents-some", body: { names: ["delta"], agents: ["goose"], on: true } },
        ]);
        assert.deepEqual(state.skills.find((s) => s.name === "delta").agents, ["claude", "goose"]);

        // MCP: the agents' servers have a Select of their own
        // (a window 420px wide has no tabs in sight: the page opened on it)
        await page.evaluate(() => localStorage.setItem("magpie.libTab", "mcp"));
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        const fserver = (name) => named(".lib-foundserver", name), lserver = (name) => named(".lib-server", name);
        await fserver("web").waitFor();
        assert.equal(await fserver("node_repl").count(), 0);
        const select = v.locator(".lib-foundhead .lib-foundselect");
        assert.equal(await select.getAttribute("title"), w("Pick some of these servers to bring them in together"));
        await press(page, select);
        await fbar.locator(".lib-pickn.none").filter({ hasText: w("Pick servers to bring them in together") }).waitFor();
        assert.equal(await v.locator(".lib-foundserver .lib-pickbox").count(), 3);
        // one Select at a time: the library's is in its own part
        const libSelect = v.locator(".lib-select:not(.lib-foundselect)");
        assert.equal(await libSelect.count(), 0, "the library's Select in the agents' part");
        for (const n of ["gh", "web"]) await press(page, fserver(n));
        await fbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 2 }) }).waitFor();
        assert.equal(await fbar.locator(".lib-pickrm").count(), 0, "a Remove for servers");
        assert.deepEqual(await sideways(page), [], "sideways with the servers' Select");
        await press(page, fbar.locator(".lib-pickimport"));
        await menuOf(page).waitFor();
        await inView(page);
        assert.deepEqual(await ticks(page), ["✓ Claude Code", "Codex", "OpenCode", "Goose", w("Bring in")]);
        await menuOf(page).locator(".pm-item", { hasText: "Goose" }).click();
        await menuOf(page).locator(".pm-go").click();
        await page.locator("#status").filter({ hasText: w("{n} servers are in the library now, for {agents}", { n: 2, agents: "Claude Code, Goose" }) }).waitFor();
        assert.deepEqual(posts.splice(0), [
          { what: "servers/import-some", body: { names: ["gh", "web"] } },
          { what: "servers/agents-some", body: { names: ["gh", "web"], agents: ["goose"], on: true } },
        ]);
        for (const n of ["gh", "web"]) assert.deepEqual(state.servers.find((s) => s.name === n).agents, ["claude", "goose"]);
        assert.equal(await fbar.count(), 0);
        assert.equal(await v.locator(".lib-pickbar").count(), 0);
        assert.deepEqual(await sideways(page), [], "sideways once brought in");
        // a row's Bring in with none ticked brings it in alone, as before
        await press(page, fserver("notes").locator("button.action"));
        await menuOf(page).locator(".pm-go").click();
        await page.locator("#status").filter({ hasText: w("{name} is in the library now", { name: "notes" }) }).waitFor();
        assert.deepEqual(posts.splice(0), [{ what: "servers/import", body: { name: "notes" } }]);

        // in the library's part, a ⌘-click on a library row starts the
        // library's Select, not its editor; a shift-click picks the rows
        // between, as they are drawn. The part is short and at its top, so
        // the row clicked is the first: picking takes the rows' chips away
        // (a line each at 420px), and a row under others that shrink has
        // no room left above to be held in place
        await v.locator('.lib-mcpparts .opt[data-seg="servers"]').click();
        await lserver("lib-s").waitFor();
        const first = (await v.locator(".lib-server .who > .name").allTextContents())[0];
        assert.equal(first, "gh");
        await press(page, lserver(first), MOD, true);
        await lbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 1 }) }).waitFor();
        assert.equal(await page.locator("#modal .lib-editor").count(), 0, "the editor opened");
        const order = await v.locator(".lib-server .who > .name").allTextContents();
        const a = order.indexOf(first), b = order.indexOf("web");
        await press(page, lserver("web"), "Shift", true);
        const n = Math.abs(a - b) + 1;
        await lbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n }) }).waitFor();
        for (const s of order.slice(Math.min(a, b), Math.max(a, b) + 1)) assert.equal(await checked(lserver(s)), true, s + " left out of the range");
        assert.equal(await page.evaluate(() => String(getSelection())), "", "the shift-click selected text");
        await press(page, lbar.locator(".lib-pickdone"));
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
