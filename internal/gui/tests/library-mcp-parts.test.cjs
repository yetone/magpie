// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's MCP tab in parts (the owner, 12-20: the router's settings,
// the library's servers and the agents' own were one long page). A segment
// over the tab picks one: MCP router, first and open at first (the switch,
// the calls, the address, Router name, Tools on demand, Code mode), In the
// library · n (the list, its heading's Select and ⋯, Add server), In your
// agents · n (the servers the agents have that the library doesn't, every
// one shown, and only while there are some), and Discover (the market, in
// place of the head's Discover button). Each part shows only its own; the
// pick is kept over a reload; a Select ends with its part; an empty
// library offers the agents' part. In every language, both engines,
// light and dark, wide and narrow: no sideways scroll, the segment on one
// line. No backend: the API is faked here.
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
  mcpHub: true, hubPath: "/mcp/magpie/hub/", hubNote: "", hubName: "la-box", hubAllTools: false, hubCode: true,
  hubOnDemandOver: 12, hubFindsItself: [],
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, hub: "on" },
    { id: "codex", name: "Codex", icon: "codex-color", mcp: `${HOME}/.codex/config.toml`, hub: "on" },
  ],
  instructions: { agents: [], sets: [] }, projects: [], foundSkills: [], skills: [], problems: [],
  foundServers: st.found ? [
    { server: { name: "github", transport: "http", url: "https://api.githubcopilot.com/mcp/", agents: ["codex"] }, agents: ["codex"] },
    { server: { name: "sqlite", transport: "stdio", command: "uvx", args: ["mcp-server-sqlite"], agents: ["claude"] }, agents: ["claude"] },
  ] : [],
  servers: st.empty ? [] : [
    { name: "fetch", transport: "stdio", command: "uvx", args: ["mcp-server-fetch"], agents: ["claude", "codex"] },
    { name: "notes", transport: "stdio", command: "uvx", args: ["notes-mcp"], agents: ["claude"] },
    { name: "time", transport: "stdio", command: "uvx", args: ["mcp-server-time"], agents: ["codex"] },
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

function server(lang, theme, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, gateway: "http://127.0.0.1:3425", publicURL: "https://mac.tail0.ts.net" } });
    if (url.pathname === "/api/library") return json(fixture(st));
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [{ id: "brave", name: "brave-search", description: "Search the web", transport: "stdio", command: "npx" }] });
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
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mcp-parts-${name}.png`) });
};

// no sideways scroll, and the segment's options each on one line, inside it
const laidOut = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const bar = document.querySelector("#view-library .lib-mcpparts");
  const b = bar.getBoundingClientRect();
  if (b.right > w + 0.5 || b.left < -0.5) over.push("segment " + Math.round(b.left) + "–" + Math.round(b.right));
  for (const o of bar.querySelectorAll(".opt")) {
    const r = o.getBoundingClientRect();
    if (r.height > 30) over.push("option on two lines: " + o.textContent);
    if (Math.abs(r.top - b.top) > 4) over.push("option off the segment's line: " + o.textContent);
  }
  const on = bar.querySelector(".opt.on")?.getBoundingClientRect();
  if (on && (on.left < b.left - 0.5 || on.right > b.right + 0.5)) over.push("the part shown out of the segment's sight");
  return over;
});

// the segment's thumb comes to rest under the part picked
const settled = async (page) => {
  // the part is brought into sight in the frame after a redraw, before it is
  // painted: read once that frame has run
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(r)));
  await page.waitForFunction(() => {
    const bar = document.querySelector("#view-library .lib-mcpparts");
    const on = bar?.querySelector(".opt.on")?.getBoundingClientRect(), th = bar?.querySelector(".thumb")?.getBoundingClientRect();
    return on && (!th || (Math.abs(th.left - on.left) < 1.5 && Math.abs(th.width - on.width) < 1.5));
  });
};

const parts = (page) => page.locator("#view-library .lib-mcpparts .opt").evaluateAll((os) => os.map((o) => [o.dataset.seg, o.textContent.trim(), o.getAttribute("aria-pressed")]));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the MCP tab in parts", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const [width, theme] of [[1100, "light"], [390, "dark"]]) for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      await t.test(`${lang} ${width}px ${theme}`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = { found: true, empty: false, web: width < 800 };
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", colorScheme: theme });
        // the tab, once: what the page keeps after is its own
        await ctx.addInitScript(() => { try { if (!sessionStorage.getItem("seeded")) { sessionStorage.setItem("seeded", "1"); localStorage.setItem("magpie.libTab", "mcp"); localStorage.removeItem("magpie.mcpPart"); } } catch {} });
        t.after(() => ctx.close());
        const page = await ctx.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, theme, st));
        const v = page.locator("#view-library");
        const load = async () => {
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await v.locator(".lib-mcpparts").waitFor();
        };
        await load();

        // the router's part first, and open at first: its settings and
        // nothing of the list
        assert.deepEqual(await parts(page), [
          ["router", w("MCP router"), "true"],
          ["servers", w("In the library") + " · 3", "false"],
          ["found", w("In your agents") + " · 2", "false"],
          ["discover", w("Discover"), "false"],
        ]);
        for (const x of [".lib-hub", ".lib-hubat", ".lib-hubnoterow", ".lib-hubtoolsrow", ".lib-hubcoderow"]) await v.locator(x).waitFor();
        assert.equal((await v.locator(".lib-hubcoderow .name").textContent()).trim(), w("Code mode"));
        for (const x of [".lib-serverhead", ".after-list", ".mk", ".lib-foundhead", ".lib-intro"]) assert.equal(await v.locator(x).count(), 0, x + " in the router's part");
        // the market is a part of its own, not a button in the head
        assert.equal(await page.locator("#view-library .lib-head .lib-discover").count(), 0, "a Discover in the head too");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, router");
        await shot(page, `${engine}-${lang}-${width}-${theme}-router`);

        // the library's part: the list and what acts on it
        await v.locator('.lib-mcpparts .opt[data-seg="servers"]').click();
        await v.locator(".lib-serverhead").waitFor();
        assert.equal(await v.locator(".lib-serverhead .label").count(), 0, "the segment names the part, not a heading under it too");
        assert.ok(await v.locator(".lib-serverhead .lib-select").count(), "Select");
        assert.ok(await v.locator(".lib-serverhead .lib-barmore").count(), "⋯");
        assert.equal(await v.locator(".after-list").count(), 1, "Add server");
        // its words start where the note over the list does (yetone)
        const [note, add] = await page.evaluate(() => [".lib-intro", ".after-list .text"].map((x) => {
          const r = document.createRange();
          r.selectNodeContents(document.querySelector("#view-library " + x));
          return r.getBoundingClientRect().left;
        }));
        assert.ok(Math.abs(note - add) < 0.6, `the note starts at ${note}, Add server at ${add}`);
        for (const x of [".lib-hub", ".lib-hubcoderow", ".lib-hubtoolsrow", ".lib-hubnoterow", ".lib-foundhead", ".mk"]) assert.equal(await v.locator(x).count(), 0, x + " in the library's part");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, library");
        await shot(page, `${engine}-${lang}-${width}-${theme}-library`);

        // kept over a reload
        await load();
        await v.locator(".lib-serverhead").waitFor();
        assert.equal(await v.locator('.lib-mcpparts .opt[data-seg="servers"]').getAttribute("aria-pressed"), "true");

        // a Select ends with its part
        await v.locator(".lib-serverhead .lib-select").click();
        await v.locator(".lib-pickbar").waitFor();

        // Discover: the market alone
        await v.locator('.lib-mcpparts .opt[data-seg="discover"]').click();
        await v.locator('.mk[data-market="mcp"] .mk-card').first().waitFor();
        for (const x of [".lib-hub", ".lib-serverhead", ".lib-pickbar", ".after-list", ".lib-foundhead"]) assert.equal(await v.locator(x).count(), 0, x + " in Discover");
        assert.equal(await v.locator('.mk[data-market="mcp"] > .row-head > .label').isVisible(), false, "a Discover heading under the segment's Discover");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, discover");
        await shot(page, `${engine}-${lang}-${width}-${theme}-discover`);
        await v.locator('.lib-mcpparts .opt[data-seg="servers"]').click();
        await v.locator(".lib-serverhead").waitFor();
        assert.equal(await v.locator(".lib-pickbar").count(), 0, "the Select ended");

        // the agents' part: every server they have that the library doesn't
        await v.locator('.lib-mcpparts .opt[data-seg="found"]').click();
        await v.locator(".lib-foundhead").waitFor();
        assert.equal(await v.locator(".lib-foundhead .label").count(), 0, "the segment names the part");
        assert.equal((await v.locator(".lib-foundhead .note").textContent()).trim(), w("not in the library — bring one in to manage it here"));
        assert.ok(await v.locator(".lib-foundhead .note").evaluate((n) => n.scrollWidth <= n.clientWidth + 1 && getComputedStyle(n).display !== "none"), "the note whole, not cut off");
        assert.equal(await v.locator(".lib-foundserver").count(), 2);
        for (const x of [".lib-hub", ".lib-serverhead", ".after-list", ".mk"]) assert.equal(await v.locator(x).count(), 0, x + " in the agents' part");
        await settled(page);
        assert.deepEqual(await laidOut(page), [], "laid out, agents");
        await shot(page, `${engine}-${lang}-${width}-${theme}-agents`);

        // none left in the agents: no such part, and the library's shows,
        // the pick kept for when there are some again
        st.found = false;
        await load();
        await v.locator(".lib-serverhead").waitFor();
        assert.deepEqual((await parts(page)).map(([k]) => k), ["router", "servers", "discover"]);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.mcpPart")), "found");

        // an empty library offers what the agents have
        st.found = true;
        st.empty = true;
        await load();
        await v.locator('.lib-mcpparts .opt[data-seg="servers"]').click();
        await v.locator(".lib-empty").waitFor();
        assert.equal((await parts(page))[1][1], w("In the library"));
        const go = v.locator(".lib-empty .lib-tofound");
        assert.equal((await go.textContent()).trim(), w("In your agents") + " · 2");
        await go.click();
        await v.locator(".lib-foundserver").first().waitFor();
        assert.equal(await v.locator('.lib-mcpparts .opt[data-seg="found"]').getAttribute("aria-pressed"), "true");
        assert.deepEqual(errors, []);
      });
    }
  });
}
