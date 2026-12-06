// Run with Node's test runner and Playwright on the module path; see README.md.
// ZeroRay_1995 on X: with magpie as a gateway server (Docker, the WebUI in
// a browser) and Magpie Memory in the Library, the Library's list had no
// Memory, where the desktop app has it. With no agent shown the page drew
// only Instructions, MCP servers and Skills (AGENTLESS_TABS). Agents on
// other computers save to memory through the MCP router with a gateway key
// let use it, and the routes are /api, the web page's key alone, so the
// owner reads and tidies it here: the tab is there, in gateway mode and
// in the app with no agents, beside the other three. Nothing here reads
// the summary in its instructions, so its switch and Include reasons in
// summary are left out and the intro names the router and the key. A
// memory is edited and saved, and the pick is kept across a reload. In
// every language, both engines, 1100px (the side nav) and 420px (gateway
// mode in a browser): no sideways scroll, no native select. No backend:
// the API is faked here. MAGPIE_ASSETS picks another assets folder (the
// old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/config/home";
const fixture = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  mcpHub: true, hubPath: "/mcp/magpie/hub/",
  // in gateway mode this computer's agents are there, and not shown
  agents: st.gateway ? [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, instructions: `${HOME}/.claude/CLAUDE.md` }] : [],
  instructions: { agents: [], sets: [{ id: "default", name: "", on: true, text: "" }] },
  skills: [], foundSkills: [], projects: [], problems: [], foundServers: [],
  servers: [{ name: "magpie-memory", command: "magpie", args: ["mcp", "memory"], agents: [] }],
});
const at = (d) => `2026-11-0${d}T10:00:00Z`;
const memories = () => ({
  memories: [
    { id: "m1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "project:p1", origin: "agent", status: "active", created: at(1), updated: at(5) },
    { id: "m2", text: "Answers in Chinese, code comments in English", kind: "preference", scope: "global", origin: "agent", status: "active", created: at(1), updated: at(2) },
  ],
  projects: { p1: { key: "p1", name: "app", roots: [] } },
  // the summary was on before: still nothing here to read it
  digest: true, digestOmitWhy: true, agents: [], suggestions: [], globalKinds: ["profile", "preference", "rule"],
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

function server(lang, st, mem, sent) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${st.web}${st.gateway ? ",gateway:true" : ""}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(fixture(st));
    if (url.pathname.startsWith("/api/library/market/")) return json({ items: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/memory/distill") return json({ on: false, model: "", auto: "dt/small", running: false, efforts: [], days: 0, ranges: [7, 30], models: [] });
    if (url.pathname === "/api/memory/semantic") return json({ on: false, installed: false, size: 1, downloading: false, done: 0, read: 0, of: 0, reading: false });
    if (url.pathname === "/api/memory/claudemem") return json({ new: 0 });
    if (url.pathname === "/api/memory/rank") return json({ ids: null });
    if (url.pathname === "/api/memory/stats") return json({ days: [] });
    if (url.pathname === "/api/memory") {
      if (req.method() === "POST") {
        const body = req.postDataJSON();
        sent.push({ path: url.pathname, body });
        if (body.id) Object.assign(mem.memories.find((m) => m.id === body.id), body);
      }
      return json(mem);
    }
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
  for (const e of document.querySelectorAll("#view-library .lib-tabs, #view-library .lib-intro, #view-library .lib-row, #view-library .lib-membar > *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});

const clean = (x) => x.trim().replace(/\s*(· )?\d+$/, "");
const tabName = async (v) => clean(await v.locator(".lib-tabs .opt.on").textContent());
// the page's tabs, or the side nav's at a wide window
const tabs = (page) => page.locator(":is(#view-library .lib-tabs .opt, .nav-s):visible");
const pick = async (page, name) => {
  await page.waitForFunction(() => !document.querySelector(".nav-sub .nav-s") || window.navSections);
  const names = (await tabs(page).allTextContents()).map(clean);
  const i = names.indexOf(name);
  assert.ok(i >= 0, `no ${name} tab in ${JSON.stringify(names)}`);
  await tabs(page).nth(i).click();
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Memory in the Library with no agent here", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const web = width < 800;
        const st = { web, gateway: web };
        const where = web ? "gateway mode" : "no agents";
        const errors = [], sent = [];
        const mem = memories();
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st, mem, sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        await v.locator(".lib-hub").waitFor();

        // Memory is a tab beside the other three, where the desktop has it
        assert.deepEqual((await v.locator(".lib-tabs .opt").allTextContents()).map(clean), [w("Instructions"), w("Memory"), w("MCP servers"), w("Skills")], `${where}: the tabs`);
        if (!web) {
          await tabs(page).first().waitFor();
          const side = (await tabs(page).allTextContents()).map(clean);
          assert.ok(side.includes(w("Memory")), `${where}: no Memory in the side nav: ${side}`);
        }

        await pick(page, w("Memory"));
        const rows = v.locator(".lib-mems .lib-mem");
        await rows.first().waitFor();
        assert.equal(await tabName(v), w("Memory"));
        assert.equal(await rows.count(), 2, `${where}: the memories`);
        assert.equal((await v.locator(".lib-intro").first().textContent()).trim(), w("What your agents know about you and your projects. Agents on another computer search it and save to it with Magpie Memory, through the MCP router and a gateway key let use it."), where);
        // nothing here reads the summary: no switch for it, nor its reasons
        assert.equal(await v.locator(".lib-memdigest, .lib-memwhy").count(), 0, `${where}: the summary's rows`);
        const text = await v.textContent();
        for (const gone of [w("In the agents' instructions"), w("No agent is switched on under Instructions"), w("Include reasons in summary"), "Claude Code"]) assert.ok(!text.includes(gone), `${where}: ${gone} is shown`);
        // the server is in the library: not offered again
        assert.equal(await v.locator(".lib-memtools").count(), 0, `${where}: Magpie Memory offered again`);
        // and no empty card where the summary's row was
        for (const c of await v.locator(".lib-memcard").all()) assert.ok(await c.evaluate((e) => e.childElementCount > 0), `${where}: an empty card`);
        assert.equal(await page.locator("select").count(), 0);
        assert.deepEqual(await sideways(page), [], `${where}: sideways scroll`);

        // an agent's memory edited and saved by the owner
        await rows.filter({ hasText: "pnpm" }).first().click();
        const ta = v.locator(".lib-detail textarea").first();
        await ta.waitFor();
        await ta.fill("Use pnpm in this repo");
        await v.locator(".lib-detail").getByRole("button", { name: w("Save"), exact: true }).click();
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-detail"));
        assert.deepEqual(sent.map((s) => [s.path, s.body.id, s.body.text]), [["/api/memory", "m1", "Use pnpm in this repo"]], where);
        assert.ok((await v.locator(".lib-mems").textContent()).includes("Use pnpm in this repo"), `${where}: the edit isn't shown`);

        // the pick is kept: the page opens on Memory again
        await page.reload();
        await page.locator('button[data-view="library"]').waitFor();
        if (!(await v.isVisible())) await page.locator('button[data-view="library"]').click();
        await rows.first().waitFor();
        assert.equal(await tabName(v), w("Memory"), `${where}: the pick wasn't kept`);

        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
