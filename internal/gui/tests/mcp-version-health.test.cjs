// Run with Node's test runner and Playwright on the module path; see README.md.
// #6137 (bolin12): NVIDIA Nsight Graphics 2026.4's ngfx-mcp takes only MCP
// 2026-07-28, which has no initialize, and the Library called it "bad
// reply". Through the MCP router its row says the version it needs, and
// its tooltip to turn off Through the MCP router in its editor, which
// has that switch even with the router off; given to each agent directly,
// it is one magpie can't check, as the agents' own clients connect.
// One magpie opened at 2026-07-28 (rackpad's, LagunAPaTa on Discord) is
// fine, and its tooltip says the agents' own clients may not speak it,
// and to turn on the MCP router.
// Every language, Chromium and WebKit, 1100 and 390 wide; nothing scrolls
// sideways. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings(); // i18n.js's and the plugins'
const tr = (lang, s, vars = {}) => ((lang === "en" ? s : I18N[lang][s]) || s).replace(/\{(\w+)\}/g, (_, k) => vars[k]);
const HOME = "/Users/mm";
const agents = [
  { id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` },
  { id: "codex", name: "Codex", icon: "", skills: `${HOME}/.codex/skills`, mcp: `${HOME}/.codex/config.toml` },
];
const V = "2026-07-28";
const WORDS = [
  "needs MCP {v}",
  "It speaks only MCP {v}, which the MCP router doesn't speak yet. Turn off Through the MCP router in its editor, so each agent connects to it itself",
  "MCP {v}",
  "magpie can't check it: it speaks only MCP {v}, which magpie doesn't speak yet. The agents given it connect to it themselves",
  "It speaks only MCP {v}. The agents given it connect with their own clients, which may not speak it yet: turn on the MCP router, and magpie speaks it for them",
  "It speaks only MCP {v}. The agents given it directly connect with their own clients, which may not speak it yet: turn on Through the MCP router in its editor, and magpie speaks it for them",
  "{n} tools",
];
const found = {
  ngfx: { state: "error", why: "version", detail: V },
  "ngfx-own": { state: "error", why: "version-direct", detail: V },
  files: { state: "ok", tools: 12 },
  rackpad: { state: "ok", tools: 9, stateless: V },
};

function server(lang, calls) {
  const lib = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents, mcpHub: false, hubPath: "/mcp/magpie/hub/",
    instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [],
    servers: [
      { name: "ngfx", transport: "stdio", command: "C:\\Program Files\\NVIDIA Corporation\\Nsight Graphics 2026.4.0\\host\\windows-desktop-nomad-x64\\ngfx-mcp.exe", agents: ["claude"] },
      { name: "ngfx-own", transport: "stdio", command: "ngfx-mcp", agents: ["codex"], hub: "direct" },
      { name: "files", transport: "stdio", command: "npx", args: ["files-mcp"], agents: ["claude"] },
      { name: "rackpad", transport: "http", url: "https://rackpad.example/mcp", agents: ["claude"] },
    ],
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/mcp/check") {
      const names = req.postDataJSON().names || Object.keys(found);
      return route.fulfill({ json: { servers: Object.fromEntries(names.map((n) => [n, found[n]])) } });
    }
    if (url.pathname === "/api/library/servers/save") {
      const { old, server: s } = req.postDataJSON();
      calls.push(`${s.name} ${JSON.stringify(s.hub)}`);
      const i = lib.servers.findIndex((x) => x.name === old);
      lib.servers[i] = { ...lib.servers[i], ...s };
      if (!s.hub) delete lib.servers[i].hub;
      return route.fulfill({ json: { ...lib, result: { changed: ["codex"] } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a server of an MCP version the router doesn't speak", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 390]) {
        await t.test(`${lang} ${width}`, async () => {
          const w = (s, v) => tr(lang, s, v);
          if (lang !== "en") for (const s of WORDS) assert.ok(I18N[lang][s], `${lang}: ${s}`);
          const calls = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 } });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, calls));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const status = (name) => page.locator(`#view-library .lib-health[data-server="${name}"]`);
          await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-health").length === 4 && !document.querySelector("#view-library .lib-health.checking"));

          // through the router: the version, and what to do
          assert.equal(await status("ngfx").textContent(), w(WORDS[0], { v: V }));
          assert.ok((await status("ngfx").getAttribute("title")).startsWith(w(WORDS[1], { v: V })), await status("ngfx").getAttribute("title"));
          assert.equal(await status("ngfx").evaluate((b) => b.classList.contains("err")), true);
          // given directly: one magpie can't check, not an error
          assert.equal(await status("ngfx-own").textContent(), w(WORDS[2], { v: V }));
          assert.ok((await status("ngfx-own").getAttribute("title")).startsWith(w(WORDS[3], { v: V })), await status("ngfx-own").getAttribute("title"));
          assert.equal(await status("ngfx-own").evaluate((b) => b.classList.contains("unknown")), true);
          assert.ok((await status("files").getAttribute("title")).startsWith(w("It started and listed its tools")));
          // opened at 2026-07-28: fine, and the agents' own clients may
          // not speak it
          assert.equal(await status("rackpad").textContent(), w(WORDS[6], { n: 9 }) + " · MCP " + V);
          assert.ok((await status("rackpad").getAttribute("title")).startsWith(w(WORDS[4], { v: V }) + "\n"), await status("rackpad").getAttribute("title"));
          assert.equal(await status("rackpad").evaluate((b) => b.classList.contains("err") || b.classList.contains("unknown")), false);

          const rowOf = (name) => page.locator("#view-library .lib-server", { has: page.locator(`.lib-health[data-server="${name}"]`) });
          const ed = page.locator("#modal .lib-editor");
          const sw = ed.getByRole("switch", { name: w("Through the MCP router"), exact: true });
          const open = async (name) => { await rowOf(name).locator(".name").click(); await ed.waitFor(); };
          const cancel = async () => { await ed.locator(":scope > .bar button", { hasText: w("Cancel") }).click(); await ed.waitFor({ state: "detached" }); };
          // the router off, a fine server has nothing to choose
          await open("files");
          assert.equal(await sw.count(), 0, "a switch for a server that is fine");
          await cancel();
          // the one the router can't open can be kept direct
          await open("ngfx");
          assert.equal(await sw.getAttribute("aria-checked"), "true");
          await sw.click();
          await ed.locator(":scope > .bar button.primary").click();
          await ed.waitFor({ state: "detached" });
          assert.deepEqual(calls, ['ngfx "direct"']);
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
