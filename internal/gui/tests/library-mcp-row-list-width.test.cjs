// Run with Node's test runner and Playwright on the module path; see README.md.
// LockUrLep on X: in a window that isn't wide, the MCP servers' rows ran
// out of their list. The agents' icons were cut at its edge, and the switch
// after them was out of sight, while the name was broken up in what was
// left. The rows went to two lines by the window's width (560px), but it is
// the list that has to hold them: the sidebar, open from 1000px, takes
// room, and so does each agent. The list says it now, by its own width and
// its agents. With 8 and 14 agents, windows from 561 to 1200 wide: nothing
// leaves the row, the switch is in it, no name's word is broken and nothing
// of its line is cut, and every row of a list has one layout. A wide
// window keeps one line. The list follows the window both ways, with the
// tools open too. Six languages, Chromium and WebKit. No backend: the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const HOME = "/Users/qn", DAY = 864e5;
const AGENTS = ["claude", "codex", "gemini", "opencode", "kimi", "cursor", "droid", "qwen", "crush", "goose", "amp", "zed", "kiro", "windsurf"]
  .map((id) => ({ id, name: id, icon: "codex-color", mcp: `${HOME}/.${id}/mcp.json` }));
const SERVERS = [
  { name: "browse", transport: "stdio", command: HOME + "/.local/bin/browse", args: ["mcp"] },
  { name: "cua-driver", transport: "stdio", command: "npx", args: ["-y", "cua-driver@latest"] },
  { name: "cloudflare-observability", transport: "http", url: "https://observability.mcp.cloudflare.com/mcp" },
];
const names = SERVERS.map((s) => s.name);

function server(lang, count) {
  const agents = AGENTS.slice(0, count);
  const lib = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, mcpHub: true, hubPath: "/mcp/magpie/hub/",
    agents, instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    servers: SERVERS.map((s) => ({ ...s, agents: agents.map((a) => a.id) })),
  };
  const zero = Array(7).fill(0), starts = zero.map((_, i) => new Date(Date.now() - (6 - i) * DAY).toISOString());
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/mcp/check") {
      return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 25, toolList: Array.from({ length: 25 }, (_, i) => ({ name: `tool_${i}`, description: "" })) }])) });
    }
    // one server with calls this week, so its row alone counts them
    if (url.pathname === "/api/usage/mcp") {
      const one = { name: "browse", calls: 128, failed: 2, p50: 90, p95: 300, series: [0, 0, 30, 0, 50, 48, 0], failed_series: [0, 0, 0, 2, 0, 0, 0] };
      return json({ period: "7d", starts, bucket: "day", until: new Date(Date.now() + DAY).toISOString(), calls: 128, failed: 2, p50: 90, p95: 300, series: one.series, failed_series: one.failed_series, prev_calls: 0, prev_failed: 0, servers: [one], tools: [], agents: [], errors: [] });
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

const measure = (page) => page.evaluate(() => {
  const rows = [...document.querySelectorAll("#view-library .lib-server")].map((row) => {
    const R = row.getBoundingClientRect(), pad = parseFloat(getComputedStyle(row).paddingRight);
    const box = (sel) => row.querySelector(sel).getBoundingClientRect();
    const drawn = [...row.children].filter((c) => c.getClientRects().length);
    const nm = row.querySelector(".who .name"), health = row.querySelector(".lib-health");
    // the lines the name's own text takes
    const r = document.createRange(); r.selectNodeContents(nm.firstChild);
    const lines = new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size;
    return {
      over: Math.round(Math.max(...drawn.map((c) => c.getBoundingClientRect().right)) - (R.right - pad)),
      switchIn: box(":scope > .lib-switch").right <= R.right && box(":scope > .lib-switch").width > 20,
      cut: Math.max(nm.scrollWidth - nm.clientWidth, health.scrollWidth - health.clientWidth), lines,
      two: box(":scope > .lib-agents").top >= box(".who").bottom - 1,
      tools: row.querySelector(":scope > .lib-tools:not([hidden])") ? Math.round(box(":scope > .lib-tools").top - Math.max(box(".who").bottom, box(":scope > .lib-agents").bottom)) : null,
    };
  });
  return { list: document.querySelector("#view-library .lib-server").parentElement.clientWidth, rows };
});

for (const [engine, launch] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`a server's row stays in its list at every window width, ${engine}`, async (t) => {
    const browser = await launch.launch();
    try {
      for (const lang of ["en", "zh", "zh-TW", "ja", "ko", "de"]) for (const count of [8, 14]) {
        await t.test(`${lang}, ${count} agents`, async () => {
          const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 }, reducedMotion: "reduce" });
          try {
            await ctx.addInitScript(() => { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); });
            const page = await ctx.newPage(), errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", server(lang, count));
            await page.goto("http://magpie.test/?mode=window");
            await page.locator('button[data-view="library"]').click();
            for (const x of names) await page.locator(`.lib-health.has-list[data-server="${x}"]`).waitFor();
            const at = async (width) => {
              await page.setViewportSize({ width, height: 800 });
              // the list's width reaches its rows a frame or two later
              await page.waitForFunction((w) => innerWidth === w, width);
              await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
              const m = await measure(page), where = `${width}px: ${JSON.stringify(m)}`;
              for (const row of m.rows) {
                assert.ok(row.over <= 0, `out of its row at ${where}`);
                assert.ok(row.switchIn, `no switch in sight at ${where}`);
                assert.ok(row.cut <= 1, `a tag or its status is cut at ${where}`);
                assert.equal(row.two, m.rows[0].two, `two layouts in one list at ${where}`);
              }
              for (const i of [0, 2]) assert.equal(m.rows[i].lines, 1, `a short name is broken at ${where}`);
              return m;
            };
            const widths = [1200, 1040, 980, 860, 720, 640, 561];
            const down = [];
            for (const w of widths) down.push(await at(w));
            assert.equal(down.at(-1).rows[0].two, true, "two lines in the narrowest window");
            if (count === 8) assert.equal(down[0].rows[0].two, false, `one line in a wide window: ${JSON.stringify(down[0])}`);
            // open, its tools go under all of it, and the row still follows
            await page.locator('.lib-health.has-list[data-server="browse"]').click();
            await page.locator('.lib-server[data-server="browse"] > .lib-tools:not([hidden])').waitFor();
            for (const w of [640, 860, 1200]) {
              const m = await at(w);
              assert.ok(m.rows.some((r) => r.tools !== null && r.tools >= 0), `the tools aren't under the row at ${w}px: ${JSON.stringify(m)}`);
            }
            assert.deepEqual(errors, []);
          } finally { await ctx.close(); }
        });
      }
    } finally { await browser.close(); }
  });
}

for (const [engine, launch] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`the rows are laid out before they are seen, and go back a step wider, ${engine}`, async () => {
    const browser = await launch.launch();
    try {
      const page = await browser.newPage({ viewport: { width: 640, height: 800 }, reducedMotion: "reduce" });
      // every frame's look at the first row, once it has its agents: a
      // frame's callbacks run before a ResizeObserver could mend the row
      await page.addInitScript(() => {
        localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers");
        window.frames2 = { one: 0, two: 0 };
        const look = () => {
          const row = document.querySelector("#view-library .lib-server"), agents = row?.querySelector(":scope > .lib-agents");
          if (agents?.getClientRects().length) window.frames2[agents.getBoundingClientRect().top >= row.querySelector(".who").getBoundingClientRect().bottom - 1 ? "two" : "one"]++;
          requestAnimationFrame(look);
        };
        requestAnimationFrame(look);
      });
      await page.route("**/*", server("en", 8));
      await page.goto("http://magpie.test/?mode=window");
      await page.locator('button[data-view="library"]').click();
      await page.locator('.lib-health.has-list[data-server="browse"]').waitFor();
      await page.waitForFunction(() => window.frames2.one + window.frames2.two > 5);
      assert.equal((await page.evaluate(() => window.frames2)).one, 0, "a frame with the narrow window's rows in one line");
      const two = async (width) => {
        await page.setViewportSize({ width, height: 800 });
        await page.waitForFunction((w) => innerWidth === w, width);
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))));
        return (await measure(page)).rows[0].two;
      };
      // the widest window whose rows are in two lines, coming from a wide one
      let w = 990;
      assert.equal(await two(w), false, "one line at 990px");
      while (!(await two(w)) && w > 600) w -= 5;
      while (w < 990 && (await two(990), await two(w + 1))) w++;
      // a scrollbar shorter rows took away gives the list up to 17px: that
      // alone never puts the rows back in one line, or they would flap
      for (const more of [1, 10, 17]) {
        assert.equal(await two(w), true, `two lines at ${w}px again`);
        assert.equal(await two(w + more), true, `back in one line only ${more}px wider than ${w}px`);
      }
      assert.equal(await two(w + 24), false, `still two lines 24px wider than ${w}px`);
    } finally { await browser.close(); }
  });
}
