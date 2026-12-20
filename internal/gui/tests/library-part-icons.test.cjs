// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's MCP servers and Skills part bars carry a mark on each
// option (the owner, 12-20), the sidebar's own for what the part is
// (client.js PART_IC), and it plays on hover as the sidebar's does
// (navmotion.js):
// - every option of both bars has its mark first, 14px, at the middle of
//   the option beside its words, and the words are the part's name as
//   before; the bar stays on one line;
// - at rest no mark is moved, dashed or showing a part only for play;
// - the pointer coming onto an option plays its mark, and off it every
//   mark is at rest again;
// - with reduced motion nothing plays.
// Both engines, en zh ja de, 1100px light and 390px dark. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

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
  instructions: { agents: [], sets: [] }, projects: [], problems: [],
  foundSkills: [{ name: "mine", description: "Its own", agents: ["claude"] }],
  skills: [
    { name: "pdf", description: "Read PDFs", kind: "folder", agents: ["claude", "codex"] },
    { name: "deploy", description: "Ship it", kind: "folder", agents: ["claude"] },
  ],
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
    if (url.pathname === "/api/library/market/skills") return json({ items: [{ id: "anthropics/skills/pdf-tools", name: "pdf-tools", source: "anthropics/skills", installs: 1200 }] });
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


// a picture of the bar, mid-play, when ARTIFACT_DIR is set
const shot = async (page, bar, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  const r = await page.$eval(bar, (b) => { const x = b.getBoundingClientRect(); return { x: Math.max(0, x.left - 12), y: Math.max(0, x.top - 12), width: Math.min(innerWidth, x.width + 24), height: x.height + 24 }; });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `part-icons-${name}.png`), clip: r });
};

const BAR = { mcp: ".lib-mcpparts", skills: ".lib-skillparts" };
const SEGS = { mcp: ["router", "servers", "found", "discover"], skills: ["router", "library", "found", "discover"] };

// each option: its mark first, the size of a word, at its middle; its
// words after it, on the option's one line
const marks = (page, bar) => page.$eval(bar, (b) => [...b.querySelectorAll(".opt")].map((o) => {
  const ic = o.firstElementChild, words = o.lastElementChild;
  const r = o.getBoundingClientRect(), i = ic?.getBoundingClientRect(), wr = words?.getBoundingClientRect();
  return {
    seg: o.dataset.seg,
    mark: ic?.tagName === "svg" && ic.classList.contains("lib-partic") && ic.querySelectorAll("path").length > 1,
    size: i ? [Math.round(i.width), Math.round(i.height)] : null,
    middle: i ? Math.abs(i.top + i.height / 2 - (r.top + r.height / 2)) < 1.5 : false,
    before: i && wr ? i.right <= wr.left + 0.5 : false,
    oneLine: r.height <= 30 && Math.abs(r.top - b.getBoundingClientRect().top) < 4,
    words: o.textContent.trim().length > 0 && words?.tagName === "SPAN",
  };
}));

// a mark at rest: nothing on it plays or is moved, what shows only in play
// is hidden, a drawn line is whole (nav-motion.test.cjs atRest)
const atRest = (ic) => {
  const off = [];
  if (ic.classList.contains("nav-play")) off.push("still .nav-play");
  if (ic.getAnimations({ subtree: true }).some((a) => a.animationName)) off.push("still animating");
  for (const e of [ic, ...ic.querySelectorAll("*")]) {
    const cs = getComputedStyle(e), name = e.getAttribute("class") || e.tagName;
    if (cs.transform !== "none") off.push(`${name} moved: ${cs.transform}`);
    if (e.getAttribute("opacity") === "0" ? cs.opacity !== "0" : e !== ic && cs.opacity !== "1") off.push(`${name} opacity ${cs.opacity}`);
    if (e.hasAttribute("pathLength") && e.getAttribute("opacity") !== "0" && cs.strokeDasharray !== "none") off.push(`${name} dashed ${cs.strokeDasharray}`);
  }
  return off;
};

async function open(browser, { lang, width, theme, tab, motion }) {
  const st = { found: true, empty: false, web: width < 800 };
  const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: motion ? "no-preference" : "reduce", colorScheme: theme });
  await ctx.addInitScript((tab) => { try { if (!sessionStorage.getItem("seeded")) { sessionStorage.setItem("seeded", "1"); localStorage.setItem("magpie.libTab", tab); localStorage.removeItem("magpie.mcpPart"); localStorage.removeItem("magpie.skillPart"); } } catch {} }, tab);
  const page = await ctx.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => { if (!/due to access control checks/.test(e.message)) errors.push(e.message); }); // a goto in WebKit can cut off a fetch (#1350)
  await page.route("**/*", server(lang, theme, st));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator(`#view-library ${BAR[tab]} .opt[data-seg="found"]`).waitFor();
  // a part's animation starting is its mark's play: noted as it starts,
  // since a play can be over before a poll comes round
  await page.evaluate(() => {
    window.played = [];
    document.addEventListener("animationstart", (e) => {
      const o = e.animationName.startsWith("nm-") && e.target.closest(".nav-play") && e.target.closest(".lib-parts > .opt");
      if (o && !window.played.includes(o.dataset.seg)) window.played.push(o.dataset.seg);
    }, true);
  });
  return { ctx, page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the MCP and Skills part bars' marks, and their play on hover", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const [width, theme] of [[1100, "light"], [390, "dark"]]) for (const lang of ["en", "zh", "ja", "de"]) for (const tab of ["mcp", "skills"]) {
      await t.test(`${lang} ${width}px ${theme} ${tab}`, async () => {
        const { ctx, page, errors } = await open(browser, { lang, width, theme, tab, motion: true });
        t.after(() => ctx.close());
        const bar = `#view-library ${BAR[tab]}`;
        const got = await marks(page, bar);
        assert.deepEqual(got.map((m) => m.seg), SEGS[tab]);
        for (const m of got) assert.deepEqual(m, { seg: m.seg, mark: true, size: [14, 14], middle: true, before: true, oneLine: true, words: true }, `${m.seg}'s mark`);
        for (const s of SEGS[tab]) assert.deepEqual(await page.$eval(`${bar} .opt[data-seg="${s}"] > svg`, atRest), [], `${s} at rest before any hover`);
        // each option plays as the pointer comes onto it
        for (const s of SEGS[tab]) {
          await page.hover(`${bar} .opt[data-seg="${s}"]`);
          await page.waitForFunction((s) => window.played.includes(s), s);
          if (s === "servers" || s === "library") await shot(page, bar, `${engine}-${lang}-${width}-${theme}-${tab}-hover`);
        }
        assert.deepEqual(await page.evaluate(() => window.played), SEGS[tab], "each plays, in the order pointed at");
        // off the bar, and each comes to rest
        await page.mouse.move(width - 5, 895);
        for (const s of SEGS[tab]) {
          const ic = `${bar} .opt[data-seg="${s}"] > svg`;
          await page.waitForFunction((ic) => !document.querySelector(ic).classList.contains("nav-play"), ic, { timeout: 2000 });
          assert.deepEqual(await page.$eval(ic, atRest), [], `${s} at rest after its play`);
        }
        // a click still opens the part, its mark with it
        await page.click(`${bar} .opt[data-seg="discover"]`);
        await page.locator(`${bar} .opt[data-seg="discover"][aria-pressed="true"] > svg.lib-partic`).waitFor();
        assert.deepEqual(errors, []);
      });
    }
    // with reduced motion a mark never plays
    for (const tab of ["mcp", "skills"]) {
      await t.test(`reduced motion ${tab}`, async () => {
        const { ctx, page, errors } = await open(browser, { lang: "en", width: 1100, theme: "light", tab, motion: false });
        t.after(() => ctx.close());
        const bar = `#view-library ${BAR[tab]}`;
        // a play starts by .nav-play on the mark, put on in the pointer's
        // own event: every time it is put on is noted
        await page.evaluate((bar) => {
          window.marked = 0;
          new MutationObserver((rs) => { for (const r of rs) if (r.target.classList.contains("nav-play")) window.marked++; }).observe(document.querySelector(bar), { attributes: true, attributeFilter: ["class"], subtree: true });
        }, bar);
        for (const s of SEGS[tab]) await page.hover(`${bar} .opt[data-seg="${s}"]`);
        // the motion module is in (loaded on the first hover, which it
        // would play as it came in), and the pointer comes onto each again
        await page.waitForFunction(() => [...document.styleSheets].some((s) => /navmotion\.css$/.test(s.href || "")));
        await page.mouse.move(1095, 895);
        for (const s of SEGS[tab]) await page.hover(`${bar} .opt[data-seg="${s}"]`);
        assert.equal(await page.evaluate(() => window.marked), 0, "a mark was played");
        assert.deepEqual(await page.evaluate(() => window.played), [], "nothing plays");
        assert.equal(await page.locator(`${bar} .nav-play`).count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  });
}
