// Run with Node's test runner and Playwright on the module path; see README.md.
// try2relax_top on X (magpie 0.1.5853, Windows): "导入本地MCP时，导入按钮在最下面，
// 一开始没看到，需要滚动到最下面，能不能把导入按钮固定". A found server's Bring
// in opens the app menu of the agents to give it to, Bring in at its foot;
// with many agents the menu scrolls, and Bring in was the last of its
// rows, under the fold. It now stays at the menu's foot, over the agents
// as they scroll: in sight with the menu at its top, its middle and its
// end, with the last agent clear of it at the end, and with the focus
// stepped down the agents by the keyboard never under it. Forty servers
// in the agents' Select keep its bar's Bring in in the window too, and the
// skills' Bring in is the same menu. Chromium and WebKit, 1100x900 and
// 420x640, en, zh, zh-TW, ja and de. `MAGPIE_ASSETS` selects older assets
// to see it fail; `BROWSER`, `LANGS` and `WIDTHS` narrow a run. No
// backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "C:/Users/user";
const NAMES = ["Codex", "Claude Code", "Antigravity", "OpenCode", "MiMo Code", "Pi", "Cursor", "Zed", "Goose", "Kimi Code", "Qwen Code", "Crush", "Droid", "Hermes", "Kilo Code", "Cline"];
const agents = NAMES.map((name) => {
  const id = name.toLowerCase().replace(/ /g, "-");
  return { id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` };
});
const sv = (name) => ({ name, transport: "stdio", command: "npx", args: ["-y", name + "-mcp"], agents: ["codex"] });
const SERVERS = Array.from({ length: 40 }, (_, i) => "server-" + String(i + 1).padStart(2, "0"));
const lib = (state) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents, instructions: { agents: [] }, projects: [], problems: [],
  skills: [], foundSkills: [{ name: "alpha", description: "Does a thing", agents: ["codex"] }],
  servers: state.servers, foundServers: state.foundServers,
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
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${process.env.THEME || "light"}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: process.env.THEME || "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "servers/import-some" || what === "servers/import") {
        for (const n of body.names || [body.name]) {
          const f = state.foundServers.find((x) => x.server.name === n);
          state.foundServers = state.foundServers.filter((x) => x !== f);
          state.servers.push({ ...f.server, agents: [...f.server.agents] });
        }
        return json({ ...lib(state), result: { changed: ["codex"] } });
      }
      if (what === "servers/agents-some") {
        for (const it of state.servers) if (body.names.includes(it.name)) it.agents = [...new Set([...it.agents, ...body.agents])];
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

const menuOf = (page) => page.locator(".proto-menu");
// what the reader sees at loc's middle is loc: in the window, and in the
// part of every box around it that isn't scrolled away
const seen = (loc) => loc.evaluate((e) => {
  const r = e.getBoundingClientRect();
  if (!r.width || !r.height) return "not drawn";
  const x = r.left + Math.min(r.width / 2, 60), y = r.top + r.height / 2;
  if (x < 0 || y < 0 || x > innerWidth || y > innerHeight) return `out of the window at ${Math.round(x)},${Math.round(y)}`;
  const at = document.elementFromPoint(x, y);
  return e.contains(at) ? "" : `under ${at ? (at.className || at.tagName) + " " + JSON.stringify((at.textContent || "").slice(0, 40)) : "nothing"}`;
});
// the menu's foot in sight wherever its list is scrolled, the last agent
// clear of it at the end; a menu that doesn't scroll proves nothing here
async function footHolds(page, w) {
  const m = menuOf(page), go = m.locator(".pm-go");
  await m.waitFor();
  assert.equal((await go.textContent()).trim(), w("Bring in"));
  const [sh, ch] = await m.evaluate((e) => [e.scrollHeight, e.clientHeight]);
  assert(sh > ch + 60, `the agents' menu doesn't scroll (${sh} in ${ch}): too few agents to test`);
  for (const at of ["top", "middle", "end"]) {
    await m.evaluate((e, at) => { e.scrollTop = at === "top" ? 0 : at === "middle" ? (e.scrollHeight - e.clientHeight) / 2 : e.scrollHeight; }, at);
    await page.waitForTimeout(30);
    assert.equal(await seen(go), "", `Bring in with the menu scrolled to its ${at}`);
  }
  const last = m.locator(".pm-item:not(.pm-go)").last();
  assert.equal((await last.locator(".pm-name").textContent()).trim(), NAMES.at(-1));
  assert.equal(await seen(last), "", "the last agent at the menu's end");
  const [lb, gb] = [await last.boundingBox(), await go.boundingBox()];
  assert(lb.y + lb.height <= gb.y + 0.5, `the last agent (${Math.round(lb.y + lb.height)}) runs under Bring in (${Math.round(gb.y)})`);
  // the keyboard's focus, stepped down from the top, is never under it
  await m.evaluate((e) => { e.scrollTop = 0; });
  await m.locator(".pm-item").first().focus();
  for (let i = 0; i < NAMES.length - 1; i++) {
    await page.keyboard.press("ArrowDown");
    const f = await page.evaluate(() => { const a = document.activeElement, r = a.getBoundingClientRect(), g = document.querySelector(".proto-menu .pm-go").getBoundingClientRect(); return { name: a.textContent, bottom: r.bottom, go: g.top, pm: a.matches(".pm-go") }; });
    if (f.pm) break;
    assert(f.bottom <= f.go + 0.5, `the focus on ${f.name} (${Math.round(f.bottom)}) is under Bring in (${Math.round(f.go)})`);
  }
  await m.evaluate((e) => { e.scrollTop = 0; });
}
// every scroll come to rest (a scroll outside an open menu closes it)
const still = (page) => page.evaluate(() => new Promise((done) => {
  const at = () => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop).join(" ");
  let last = at(), n = 0;
  const tick = () => { const now = at(); n = now === last ? n + 1 : 0; last = now; n >= 5 ? done() : requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
}));
// brought near the middle of the window by the reader's wheel (the page
// puts back a scroll no reader made), or as near as the page goes: the
// first rows of a part at its top stay above the middle, in the window
const centre = async (page, loc) => {
  await loc.waitFor();
  const vh = page.viewportSize().height;
  let last;
  for (let i = 0; i < 40; i++) {
    await still(page);
    const b = await loc.boundingBox(), mid = b.y + b.height / 2;
    if (mid > vh * 0.3 && mid < vh * 0.7) return;
    if (last !== undefined && Math.abs(b.y - last) < 1 && b.y >= 0 && b.y + b.height <= vh) return;
    last = b.y;
    await page.mouse.move(Math.min(b.x + 20, page.viewportSize().width - 20), vh / 2);
    await page.mouse.wheel(0, Math.max(-300, Math.min(300, mid - vh / 2)));
    await page.waitForTimeout(60);
  }
  assert.fail(`${loc} never came near the middle of the window`);
};
// a click where it is on the screen, as the reader's, never scrolled to
const clickSeen = async (page, loc) => {
  await still(page);
  assert.equal(await seen(loc), "", String(loc));
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + Math.min(b.width / 2, 60), b.y + b.height / 2);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Bring in stays in sight however many agents and servers", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const sizes = [[1100, 900], [420, 640]].filter(([w]) => !process.env.WIDTHS || process.env.WIDTHS.split(",").includes(String(w)));
    const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
    for (const [width, height] of sizes) for (const lang of langs) {
      await t.test(`${lang} at ${width}x${height}`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const state = { servers: [{ ...sv("lib-s"), agents: ["codex"] }], foundServers: SERVERS.map((n) => ({ server: sv(n) })) };
        const posts = [], errors = [];
        const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { if (!localStorage.getItem("magpie.libTab")) localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "found"); localStorage.setItem("magpie.skillPart", "found"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", server(lang, state, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        const fserver = (name) => v.locator(".lib-foundserver").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name + "$") }) });
        await fserver("server-01").waitFor();

        // a row's Bring in: the menu of sixteen agents, its foot in sight
        const row = fserver("server-01").locator("button.action");
        await centre(page, row);
        await clickSeen(page, row);
        await footHolds(page, w);
        const zed = menuOf(page).locator(".pm-item", { hasText: "Zed" });
        await zed.evaluate((e) => e.scrollIntoView({ block: "nearest" }));
        await clickSeen(page, zed);
        await clickSeen(page, menuOf(page).locator(".pm-go"));
        await page.locator("#status").filter({ hasText: w("{name} is in the library now, for {agents}", { name: "server-01", agents: "Codex, Zed" }) }).waitFor();
        assert.deepEqual(posts.splice(0), [
          { what: "servers/import", body: { name: "server-01" } },
          { what: "servers/agents-some", body: { names: ["server-01"], agents: ["zed"], on: true } },
        ]);

        // the agents' Select with 39 left: its bar's Bring in is in the
        // window from the list's top, and its menu is the same
        const select = v.locator(".lib-foundhead .lib-foundselect");
        await centre(page, select);
        await clickSeen(page, select);
        const fbar = v.locator(".lib-foundbar");
        await fbar.waitFor();
        await centre(page, fserver("server-02"));
        await clickSeen(page, fserver("server-02"));
        await fbar.locator(".lib-pickn").filter({ hasText: w("{n} selected", { n: 1 }) }).waitFor();
        assert.equal(await v.locator(".lib-foundserver").count(), 39);
        const go = fbar.locator(".lib-pickimport");
        assert.equal(await seen(go), "", "the Select bar's Bring in with the list's top in view");
        await clickSeen(page, go);
        await footHolds(page, w);
        await clickSeen(page, menuOf(page).locator(".pm-go"));
        await page.locator("#status").filter({ hasText: w("{name} is in the library now", { name: "server-02" }) }).waitFor();
        assert.deepEqual(posts.splice(0), [{ what: "servers/import", body: { name: "server-02" } }]);

        // the skills' Bring in is the same menu
        await page.evaluate(() => localStorage.setItem("magpie.libTab", "skills"));
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        const skill = v.locator(".lib-found").filter({ has: page.locator(".name", { hasText: /^alpha$/ }) }).locator("button.action");
        await centre(page, skill);
        await clickSeen(page, skill);
        await footHolds(page, w);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `bring-in-pinned-${engine}-${lang}-${width}.png`) });
        await page.keyboard.press("Escape");
        assert.deepEqual(posts, []);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
