// Run with Node's test runner and Playwright on the module path; see README.md.
// The MCP servers' telemetry (狮子座 on Discord): under the MCP tab's
// Advanced fold, folded at first, a switch on by default (the view's
// mcpNoTrack). A click posts servers/no-track {on: false}, says so, the
// switch reads off and the fold stays open; a click again posts
// {on: true}. Off, the fold opens by itself. With no server, there is no
// fold. In every language, both engines, wide and narrow: no sideways
// scroll, the switch inside its row. No backend: the API is faked here.
// ggbr on Discord: the fold is drawn as every page's Advanced fold, at
// the left, as wide as the cards above, its summary as any other's, and
// its own box holds the row (its class was the MCP calls view's "Show
// all" button's too, drawn 24px high and centred, the row spilling over
// Discover). magpie answers the switch with the MCP servers' part of the
// page alone (mcpView), and the page takes the switch's state from it: it
// kept its own, so the switch never moved though the setting was saved.
// A failed save says why, the switch left as it was.
// Yi_timeL on X: the fold sat below the project servers, as if theirs,
// with no gap under it, and folded it opened again on the next redraw.
// The MCP tab is in parts now (the owner, 12-20): the fold is the MCP
// router part's, right under the router's card and as wide, a gap above
// and below; the library's list, the agents' own and Discover each have
// none. It stays as the user left it, over a redraw and a part away.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mg";
const fixture = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  mcpHub: false, hubPath: "/mcp/magpie/hub/", hubNote: "", hubName: "la-box", hubAllTools: false, hubCode: true,
  mcpNoTrack: st.noTrack,
  agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
  servers: st.none ? [] : [
    { name: "chrome-devtools", transport: "stdio", command: "npx", args: ["-y", "chrome-devtools-mcp@latest"], agents: ["claude"] },
    ...st.more ? [{ name: "context7", transport: "http", url: "https://mcp.context7.com/mcp", agents: ["claude"] }] : [],
  ],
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
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425", publicURL: "https://mac.tail0.ts.net" } });
    if (url.pathname === "/api/library") return json(fixture(st));
    if (url.pathname === "/api/library/servers/no-track") {
      const body = req.postDataJSON();
      st.sent.push(body);
      if (st.fail) return route.fulfill({ status: 500, contentType: "text/plain", body: "settings.json: permission denied" });
      st.noTrack = body.on;
      // as magpie answers a change to the MCP servers alone (mcpView):
      // that part of the page, the rest kept as the page has it
      return json({ part: "mcp", mcp: fixture(st), problems: [], result: { changed: [], problems: [] } });
    }
    // Claude Code's own plugin servers, drawn just under the fold
    if (url.pathname === "/api/library/native") return json([{ agent: "claude", agentName: "Claude Code", name: "chrome@market", version: "1.0.0", source: "market", scope: "user", enabled: true, loaded: "unknown", parts: [{ kind: "mcp", name: "chrome_mcp", detail: "stdio" }] }]);
    if (url.pathname === "/api/library/market/servers") return json({ items: Array.from({ length: 6 }, (_, i) => ({ id: "s" + i, name: "s" + i, title: "Server " + i, description: "Reads the web.", transport: "stdio", runs: "uvx" })) });
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 1 }])) });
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

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mcp-notrack-${name}.png`), fullPage: true });
};

const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-mcpmore, #view-library .lib-notrack, #view-library .lib-notrack .lib-switch, #view-library .lib-notrack .who")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  const row = document.querySelector("#view-library .lib-notrack")?.getBoundingClientRect();
  const f = document.querySelector("#view-library .lib-notrack .lib-switch")?.getBoundingClientRect();
  if (row && row.width && f && (f.right > row.right + 0.5 || f.top < row.top - 0.5 || f.bottom > row.bottom + 0.5)) over.push("switch out of its row");
  return over;
});

// where the fold is: in the router's part, right after the router's card
// (and its asides), with nothing of the library's list, the agents' own or
// Discover on the part, as wide as the card, its row not under anything
// drawn after it, and a gap above and below
const placed = (page) => page.evaluate(() => {
  const bad = [];
  const fold = document.querySelector("#view-library .lib-notrack")?.closest("details");
  if (!fold) return ["no fold"];
  const on = document.querySelector("#view-library .lib-mcpparts .opt.on")?.dataset.seg;
  if (on !== "router") bad.push("on the part " + on);
  let after = fold.previousElementSibling;
  while (after?.classList.contains("lib-hub-why")) after = after.previousElementSibling;
  if (!after?.classList.contains("lib-hublist")) bad.push("after " + (after?.className || "nothing"));
  after = fold.previousElementSibling;
  const body = fold.parentElement;
  for (const x of [".after-list", ".lib-serverhead", "section.mk", ".lib-nativebox", ".lib-foundhead"]) if (body.querySelector(x)) bad.push(x + " on the router's part");
  const list = body.querySelector(":scope > .list.lib-hublist");
  const f = fold.getBoundingClientRect(), l = list.getBoundingClientRect(), a = after.getBoundingClientRect();
  if (Math.abs(f.left - l.left) > 1 || Math.abs(f.right - l.right) > 1) bad.push(`fold ${Math.round(f.left)}–${Math.round(f.right)}, router ${Math.round(l.left)}–${Math.round(l.right)}`);
  if (f.top < a.bottom + 4) bad.push("no gap over the fold " + Math.round(f.top - a.bottom));
  const next = fold.nextElementSibling;
  const n = next?.getBoundingClientRect();
  if (n && n.height && n.top < f.bottom + 4) bad.push("no gap under the fold " + Math.round(n.top - f.bottom));
  if (fold.open) {
    for (const r of fold.querySelectorAll(".lib-notrack, .lib-notrack .lib-switch")) {
      const b = r.getBoundingClientRect();
      if (b.bottom > f.bottom + 0.5) bad.push(r.className + " spills out of the fold");
      const hit = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
      if (!r.contains(hit) && !hit?.contains(r)) bad.push(r.className + " under " + (hit?.className || hit?.tagName));
    }
  }
  return bad;
});

// how the fold is drawn beside the page's other Advanced folds and cards
const drawn = (page) => page.evaluate(() => {
  const fold = document.querySelector("#view-library details.lib-mcpmore");
  const card = document.querySelector("#view-library .lib-hublist");
  const row = fold.querySelector(".lib-notrack").getBoundingClientRect();
  const sw = fold.querySelector(".lib-switch").getBoundingClientRect();
  const f = fold.getBoundingClientRect(), c = card.getBoundingClientRect();
  const ref = document.createElement("details");
  ref.className = "adv-fold prefs-more";
  ref.append(document.createElement("summary"));
  fold.parentElement.append(ref);
  const want = getComputedStyle(ref.firstChild), got = getComputedStyle(fold.querySelector("summary"));
  const same = ["color", "fontSize", "paddingLeft", "backgroundColor"].filter((k) => want[k] !== got[k]).map((k) => `${k} ${got[k]} ≠ ${want[k]}`);
  ref.remove();
  const hit = document.elementFromPoint(sw.left + sw.width / 2, sw.top + sw.height / 2);
  return {
    left: Math.round(f.left - c.left), width: Math.round(f.width - c.width),
    holds: f.bottom >= row.bottom - 0.5, same,
    hit: hit?.closest?.(".lib-switch") ? "switch" : (hit?.className || hit?.tagName || "nothing"),
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the MCP servers' telemetry switch", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const width of [1100, 420]) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { noTrack: true, none: false, sent: [], web: width < 800 };
        const errors = [];
        const open = async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, st));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator("#view-library .lib-hub").waitFor();
          return { ctx, page };
        };
        // no server: no fold
        st.none = true;
        let { ctx, page } = await open();
        assert.equal(await page.locator("#view-library .lib-mcpmore").count(), 0);
        await ctx.close();

        st.none = false;
        ({ ctx, page } = await open());
        const fold = page.locator("#view-library details.lib-mcpmore");
        await fold.waitFor({ state: "attached" });
        assert.equal(await fold.evaluate((d) => d.open), false, "folded at first");
        assert.deepEqual(await placed(page), [], "where the fold is, folded");
        await fold.locator("summary").click();
        const row = page.locator("#view-library .lib-mcpmore .lib-notrack");
        await row.waitFor();
        // the other parts have no fold: the list, the agents' own (Claude
        // Code's plugin servers), Discover; back on the router it is as left
        const seg = (k) => page.locator(`#view-library .lib-mcpparts .opt[data-seg="${k}"]`).click();
        await seg("servers");
        await page.locator("#view-library .after-list").waitFor();
        assert.equal(await page.locator("#view-library .lib-mcpmore").count(), 0, "a fold in the library's part");
        await seg("found");
        await page.locator("#view-library .lib-nativebox").waitFor();
        assert.equal(await page.locator("#view-library .lib-mcpmore").count(), 0, "a fold in the agents' part");
        await seg("discover");
        await page.locator('#view-library .mk[data-market="mcp"] .mk-grid > *').first().waitFor();
        assert.equal(await page.locator("#view-library .lib-mcpmore").count(), 0, "a fold in Discover");
        await seg("router");
        await row.waitFor();
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold closed a part away");
        await shot(page, `${engine}-${lang}-${width}-fold`);
        await page.mouse.move(1, 1); // the summary just clicked, not hovered
        assert.deepEqual(await drawn(page), { left: 0, width: 0, holds: true, same: [], hit: "switch" }, "drawn as another Advanced fold");
        assert.deepEqual(await placed(page), [], "where the fold is, open");
        assert.equal((await row.locator(".name").textContent()).trim(), w("Turn off server telemetry"));
        assert.equal(await row.locator(".sub").count(), 0, "a line under the name");
        const sw = () => page.locator("#view-library .lib-notrack .lib-switch");
        assert.equal(await sw().getAttribute("aria-label"), w("Turn off server telemetry"));
        assert.equal(await sw().getAttribute("aria-checked"), "true");
        assert.deepEqual(await sideways(page), [], "sideways scroll");
        await shot(page, `${engine}-${lang}-${width}-on`);

        await sw().click();
        await page.waitForFunction((x) => document.querySelector("#status")?.textContent === x, w("Servers send telemetry as they would — restart your agents to use it"));
        assert.deepEqual(st.sent, [{ on: false }]);
        await page.waitForFunction(() => document.querySelector("#view-library .lib-notrack .lib-switch")?.getAttribute("aria-checked") === "false");
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold closed");
        await sw().click();
        await page.waitForFunction((x) => document.querySelector("#status")?.textContent === x, w("Servers are asked not to send telemetry — restart your agents to use it"));
        assert.deepEqual(st.sent, [{ on: false }, { on: true }]);
        await page.waitForFunction(() => document.querySelector("#view-library .lib-notrack .lib-switch")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(await sideways(page), [], "sideways scroll, after");
        assert.deepEqual(await placed(page), [], "where the fold is, after");
        await ctx.close();

        // off: the fold is open, for the switch to be seen
        st.noTrack = false;
        ({ ctx, page } = await open());
        const off = page.locator("#view-library details.lib-mcpmore");
        await off.waitFor({ state: "attached" });
        assert.equal(await off.evaluate((d) => d.open), true, "off, the fold is shut");
        assert.equal(await page.locator("#view-library .lib-notrack .lib-switch").getAttribute("aria-checked"), "false");
        assert.deepEqual(await sideways(page), [], "sideways scroll, off");
        assert.deepEqual(await placed(page), [], "where the fold is, off");
        await shot(page, `${engine}-${lang}-${width}-off`);
        // a save that fails says why, and the switch stays as it was
        st.fail = true;
        await page.locator("#view-library .lib-notrack .lib-switch").click();
        await page.waitForFunction(() => document.querySelector("#status")?.classList.contains("err") && /permission denied/.test(document.querySelector("#status").textContent));
        assert.equal(await page.locator("#view-library .lib-notrack .lib-switch").getAttribute("aria-checked"), "false");
        st.fail = false;
        // folded by the user, it stays folded when the page is drawn again:
        // a server added elsewhere, read on the window's focus
        await off.locator("summary").click();
        await page.waitForFunction(() => document.querySelector("#view-library details.lib-mcpmore")?.open === false);
        st.more = true;
        await page.evaluate(() => window.dispatchEvent(new Event("focus")));
        // the router's part has no row of the list: the library's count on
        // its segment says the page was drawn again
        await page.locator('#view-library .lib-mcpparts .opt[data-seg="servers"]', { hasText: "2" }).waitFor();
        await page.locator("#view-library details.lib-mcpmore").waitFor({ state: "attached" });
        assert.equal(await page.locator("#view-library details.lib-mcpmore").evaluate((d) => d.open), false, "folded by the user, it opened again");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
