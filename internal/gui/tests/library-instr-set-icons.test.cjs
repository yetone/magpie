// Run with Node's test runner and Playwright on the module path; see README.md.
// CyberCaius on Discord: a set of shared instructions given to some agents
// named them all in a grey chip, "Antigravity CLI, Antigravity CLI · WSL
// Debian-Trixie, CodeBuddy Code · WSL Debian-Trixie, …", which took the
// row's width and, in a small window, a line of its own running off the
// page. The row now shows them as an MCP server's row does: the agents'
// chips, those it is given to lit, each name (with its WSL distro) on the
// chip's tooltip, all on the row's one line. A set for every agent has them
// all lit (wwmmoossyy on X). The reporter's own agents and names; Chromium and
// WebKit, every language, wide and narrow; no backend, the API is faked.
// MAGPIE_ASSETS selects older assets to see it fail; ARTIFACT_DIR keeps
// Chinese screenshots from both engines and widths.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const HOME = "C:\\Users\\caius";
const wsl = " · WSL Debian-Trixie";
const agents = [
  { id: "agy", name: "Antigravity CLI", icon: "antigravity-color" },
  { id: "agy@wsl:Debian-Trixie", name: "Antigravity CLI" + wsl, icon: "antigravity-color" },
  { id: "claude", name: "Claude Code", icon: "claudecode-color" },
  { id: "codebuddy@wsl:Debian-Trixie", name: "CodeBuddy Code" + wsl, icon: "codebuddy-color" },
  { id: "dsh", name: "DeepSeek Harness", icon: "deepseek-color" },
  { id: "omp@wsl:Debian-Trixie", name: "omp" + wsl, icon: "omp" },
  { id: "opencode@wsl:Debian-Trixie", name: "OpenCode" + wsl, icon: "opencode" },
  { id: "workbuddy", name: "WorkBuddy", icon: "workbuddy-color" },
];
const given = agents.map((a) => a.id).filter((id) => id !== "claude");
const library = () => ({
  dir: `${HOME}\\.magpie\\library`, backups: `${HOME}\\.magpie\\backups`, home: HOME,
  agents: agents.map((a) => ({ ...a, instructions: `${HOME}\\.${a.id}\\AGENTS.md` })),
  instructions: {
    shared: "",
    sets: [
      { id: "default", name: "", on: true, text: "1. 基本原则" },
      { id: "global", name: "全局规范", on: true, text: "AGENTS.md\n", agents: given },
      { id: "claude", name: "CLAUDE全局规范", on: true, text: "CLAUDE.md\n", agents: ["claude"] },
    ],
    agents: agents.map((a) => ({ agent: a.id, name: a.name, icon: a.icon, path: `${HOME}\\.${a.id}\\AGENTS.md`, on: true, extra: "" })),
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});

function server(lang, lib, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/share/state") return route.fulfill({ json: { shared: {}, from: {}, liked: [] } });
    if (url.pathname.startsWith("/api/library/")) {
      sent.push({ path: url.pathname, body: route.request().postDataJSON() });
      return route.fulfill({ json: { ...lib, result: { changed: [] } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const view = "#view-library";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a set's agents are its row's chips, on one line, as an MCP server's are", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [980, 420]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        await page.route("**/*", server(lang, library(), sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const sets = page.locator(`${view} .lib-set`);
        await sets.nth(2).waitFor();

        // every part of each row on the one line of its chevron, inside the
        // row: no part wraps under it or runs off the page
        for (let i = 0; i < 3; i++) {
          const parts = await sets.nth(i).evaluate((row) => {
            const r = row.getBoundingClientRect(), chev = row.querySelector(":scope > .chev").getBoundingClientRect();
            return [...row.children].filter((c) => c.getBoundingClientRect().width > 0).map((c) => {
              const b = c.getBoundingClientRect();
              return { cls: c.className, under: b.top >= chev.bottom, out: b.right > r.right + 0.5 || b.left < r.left - 0.5 };
            });
          });
          const bad = parts.filter((p) => p.under || p.out);
          assert.deepEqual(bad, [], `set ${i} at ${width}px: ${JSON.stringify(parts)}`);
        }

        // 全局规范: every agent switched on has a chip, those it is given to
        // lit, each with its whole name (and distro) on its tooltip
        const chips = sets.nth(1).locator(":scope > .lib-agents .lib-ag[data-agent]");
        assert.deepEqual(await chips.evaluateAll((cs) => cs.map((c) => c.dataset.agent + ":" + c.getAttribute("aria-pressed"))),
          agents.map((a) => a.id + ":" + (a.id === "claude" ? "false" : "true")));
        const tips = await chips.evaluateAll((cs) => cs.map((c) => c.title));
        for (const [k, a] of agents.entries()) assert(tips[k].includes(a.name), `${a.id}'s tooltip: ${tips[k]}`);
        assert.equal(await sets.nth(1).locator(".lib-tag").count(), 0, "no names written out on the row");
        assert.equal(await sets.nth(1).locator(":scope > .lib-agents .ic").count(), agents.length, "an icon each");
        // CLAUDE全局规范: Claude Code's alone lit
        assert.deepEqual(await sets.nth(2).locator(":scope > .lib-agents .lib-ag[aria-pressed=\"true\"]").evaluateAll((cs) => cs.map((c) => c.dataset.agent)), ["claude"]);
        // the Default, for every agent, has them all lit
        assert.equal(await sets.nth(0).locator(":scope > .lib-agents .lib-ag[data-agent][aria-pressed=\"true\"]").count(), agents.length, "a set for every agent has them all");

        if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator(`${view} .lib-sets`).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `instr-set-icons-${engine}-${width}.png`) });

        // a chip on the row gives the set to its agent, as in the set, and
        // the row stays shut
        await chips.nth(2).click();
        for (let i = 0; i < 100 && !sent.length; i++) await page.waitForTimeout(20);
        assert.deepEqual(sent.map((x) => [x.path, x.body]), [["/api/library/instructions/save", { setAgents: { global: [...given, "claude"] } }]]);
        assert.equal(await page.locator(`${view} .lib-detail`).count(), 0, "a chip's click doesn't open the set");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
