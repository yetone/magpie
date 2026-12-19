// Run with Node's test runner and Playwright on the module path; see README.md.
// @qingnianxiaozhe on X: on the Library's MCP page, Cloudflare's servers
// signed in and through the router ("Signed in", "Through the router"
// beside the name) left the status beside them no room. Its count was cut
// to nothing, its dot and chevron spilled out of the name's column onto
// the week's calls, and with the tags on two lines the status sat between
// them. A server's status keeps its count whole, stays in the name's
// column clear of everything else on the row, and sits on the name's first
// line. Every language, Chromium and WebKit, wide and narrow. No backend:
// the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s, vars = {}) => ((lang === "en" ? s : I18N[lang][s]) || s).replace(/\{(\w+)\}/g, (_, k) => vars[k]);
const HOME = "/Users/qn";
const cf = (name, host, signedIn) => ({ name, transport: "http", url: `https://${host}/mcp`, agents: ["claude", "codex"], ...(signedIn ? { signIn: { signedIn: true, at: 1 } } : {}) });
// the reporter's five, as their screenshot has them
const SERVERS = [
  cf("cloudflare", "mcp.cloudflare.com", true),
  cf("cloudflare-bindings", "bindings.mcp.cloudflare.com", true),
  cf("cloudflare-builds", "builds.mcp.cloudflare.com", true),
  cf("cloudflare-docs", "docs.mcp.cloudflare.com", false),
  cf("cloudflare-observability", "observability.mcp.cloudflare.com", true),
];
const TOOLS = { cloudflare: 2, "cloudflare-bindings": 25, "cloudflare-builds": 7, "cloudflare-docs": 2, "cloudflare-observability": 10 };

function server(lang) {
  const lib = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, mcpHub: true, hubPath: "/mcp/magpie/hub/",
    agents: [
      { id: "claude", name: "Claude Code", icon: "claudecode-color", mcp: `${HOME}/.claude.json`, hub: "on" },
      { id: "codex", name: "Codex", icon: "codex-color", mcp: `${HOME}/.codex/config.toml`, hub: "on" },
    ],
    instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [], servers: SERVERS,
  };
  const DAY = 86400000, zero = Array(7).fill(0);
  const starts = Array.from({ length: 7 }, (_, i) => new Date(Date.now() - (6 - i) * DAY).toISOString());
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/mcp/check") {
      return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: TOOLS[n], toolList: Array.from({ length: TOOLS[n] }, (_, i) => ({ name: `tool_${i}`, description: "" })) }])) });
    }
    if (url.pathname === "/api/usage/mcp") return json({ period: "7d", starts, bucket: "day", until: new Date(Date.now() + DAY).toISOString(), calls: 0, failed: 0, p50: 0, p95: 0, series: zero, failed_series: zero, prev_calls: 0, prev_failed: 0, servers: [], agents: [], failures: [] });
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

// each row's status against its name's column, its neighbours on the row
// and the name's first line, and whether its words are drawn whole
const measure = (page) => page.evaluate(() => {
  const out = [];
  for (const row of document.querySelectorAll("#view-library .lib-server")) {
    const name = row.dataset.server, h = row.querySelector(".lib-health"), who = row.querySelector(".lib-srvwho");
    const r = h.getBoundingClientRect(), w = who.getBoundingClientRect();
    if (r.left < w.left - 0.5 || r.right > w.right + 0.5) out.push(`${name}: out of the name's column (${r.left.toFixed(1)}..${r.right.toFixed(1)} in ${w.left.toFixed(1)}..${w.right.toFixed(1)})`);
    for (const o of row.children) {
      if (o === who) continue;
      const b = o.getBoundingClientRect();
      if (b.width && b.height && r.left < b.right - 0.5 && r.right > b.left + 0.5 && r.top < b.bottom - 0.5 && r.bottom > b.top + 0.5) out.push(`${name}: over ${o.className}`);
    }
    const words = h.querySelector("span");
    if (words.scrollWidth > words.clientWidth + 1) out.push(`${name}: "${words.textContent}" cut to ${words.clientWidth}px of ${words.scrollWidth}`);
    const text = document.createRange();
    text.selectNodeContents(row.querySelector(".lib-srvwho > .name").firstChild);
    const line = text.getClientRects()[0], mid = (b) => b.top + b.height / 2;
    if (Math.abs(mid(r) - mid(line)) > 1.5) out.push(`${name}: ${(mid(r) - mid(line)).toFixed(1)}px off the name's first line`);
  }
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an MCP server's status keeps its room beside the name", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1180, 900, 760, 420]) {
        await t.test(`${lang} ${width}`, async () => {
          if (lang !== "en") for (const s of ["{n} tools", "Signed in", "Through the router"]) assert.ok(I18N[lang][s], `${lang}: ${s}`);
          const errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const v = page.locator("#view-library");
          for (const s of SERVERS) await v.locator(`.lib-health.ok.has-list[data-server="${s.name}"]`).waitFor();
          await v.locator('.lib-calls[data-server="cloudflare"]').waitFor();
          for (const s of SERVERS) assert.equal((await v.locator(`.lib-health[data-server="${s.name}"]`).textContent()).trim(), tr(lang, "{n} tools", { n: TOOLS[s.name] }));
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await v.locator(".lib-server").first().locator("xpath=..").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `health-room-${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(await measure(page), []);
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
