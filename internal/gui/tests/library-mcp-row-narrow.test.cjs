// Run with Node's test runner and Playwright on the module path; see README.md.
// On a narrow window an MCP server with a long address had the whole first
// line to itself, and Test and its switch wrapped under it, at another
// place on each row: a middling address left Test beside it and sent the
// switch alone to the row's left. On every row the switch ends the first
// line, the address is cut for it (whole in its title), the name is read
// whole with no word of it broken, and under it are Test from the name's
// start and the agents' chips at the row's end, so a count of calls moves
// neither. Its opened tools are under all of it, from the name to the
// row's end. Every language, Chromium and WebKit, 420 and 360 wide, in a
// browser and in the app's window. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/qn";
const AGENTS = [["claude", "Claude Code", "claudecode-color"], ["codex", "Codex", "codex-color"], ["gemini", "Gemini CLI", "gemini-color"], ["opencode", "OpenCode", "opencode"], ["kimi", "Kimi Code", "kimi-color"]]
  .map(([id, name, icon]) => ({ id, name, icon, mcp: `${HOME}/.${id}/mcp.json` }));
const web = (name, url, more = {}) => ({ name, transport: "http", url, ...more });
const SERVERS = [
  web("cf-bindings", "https://bindings.mcp.cloudflare.com/mcp?space=production&region=weur"),
  web("docs-cf", "https://docs.mcp.cloudflare.com/mcp"),
  { name: "files", transport: "stdio", command: "npx", args: ["-y", "@modelcontextprotocol/server-filesystem", HOME + "/code"] },
  web("gitmcp", "https://gitmcp.io/docs"),
  web("cloudflare-observability", "https://observability.mcp.cloudflare.com/mcp"),
  web("local", "http://localhost:9/mcp", { hidden: true }),
];
const names = SERVERS.map((s) => s.name);
const DAY = 86400000;

function server(lang, st) {
  const lib = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, mcpHub: !st.agents, hubPath: "/mcp/magpie/hub/",
    agents: st.agents ? AGENTS : [], instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    servers: SERVERS.map((s) => ({ ...s, agents: st.agents && !s.hidden ? AGENTS.map((a) => a.id) : [] })),
  };
  const zero = Array(7).fill(0), starts = zero.map((_, i) => new Date(Date.now() - (6 - i) * DAY).toISOString());
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(lib);
    if (url.pathname === "/api/library/mcp/check") {
      return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 25, toolList: Array.from({ length: 25 }, (_, i) => ({ name: `tool_${i}`, description: "" })) }])) });
    }
    // one server with calls this week, so its row alone counts them
    if (url.pathname === "/api/usage/mcp") {
      const one = { name: "gitmcp", calls: 128, failed: 2, p50: 90, p95: 300, series: [0, 0, 30, 0, 50, 48, 0], failed_series: [0, 0, 0, 2, 0, 0, 0] };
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

// what is wrong on the rows: `agents` says whether they have chips
const measure = (page, agents) => page.evaluate((agents) => {
  const out = [], at = {};
  const rows = [...document.querySelectorAll("#view-library .lib-server")];
  // where any other row starts, in a browser and in the app's window
  const plain = document.createElement("div");
  plain.className = "row";
  rows[0].parentElement.append(plain);
  const edge = parseFloat(getComputedStyle(plain).paddingLeft);
  plain.remove();
  for (const row of rows) {
    const name = row.dataset.server, box = (sel) => row.querySelector(sel).getBoundingClientRect();
    const say = (s) => out.push(`${name}: ${s}`);
    const r = row.getBoundingClientRect(), right = r.right - parseFloat(getComputedStyle(row).paddingRight);
    const who = box(":scope > .who"), nm = box(".who > .name"), sw = box(":scope > .lib-switch"), try_ = box(":scope > .lib-test");
    const mid = (b) => b.top + b.height / 2;
    const icon = box(":scope > :is(.lib-glyph, .lib-logo)").left - r.left - row.clientLeft;
    if (Math.abs(icon - edge) > 0.5) say(`its icon is ${icon.toFixed(1)} in, other rows' ${edge.toFixed(1)}`);
    if (Math.abs(sw.right - right) > 1) say(`the switch ends at ${sw.right.toFixed(1)}, the row's inside at ${right.toFixed(1)}`);
    if (mid(sw) < who.top || mid(sw) > who.bottom) say(`the switch isn't on the name's line (${mid(sw).toFixed(1)}, the name's column ${who.top.toFixed(1)}..${who.bottom.toFixed(1)})`);
    const el = row.querySelector(".who > .name"), text = document.createRange();
    text.selectNodeContents(el);
    if (text.getBoundingClientRect().right > nm.right + 1 || el.scrollWidth > el.clientWidth + 1) say("its name is cut");
    // it goes onto a second line after a hyphen, never inside a word
    let from = 0;
    for (const word of name.split(/(?<=-)/)) {
      text.setStart(el.firstChild, from); text.setEnd(el.firstChild, from += word.length);
      const lines = new Set([...text.getClientRects()].filter((b) => b.width).map((b) => Math.round(b.top)));
      if (lines.size !== 1) say(`"${word}" of its name is on ${lines.size} lines`);
    }
    const sub = row.querySelector(".who > .sub"), line = { x: sub.getBoundingClientRect(), css: getComputedStyle(sub) };
    if (line.x.height > 20) say(`its address takes ${line.x.height.toFixed(0)}px, more than a line`);
    if (sub.scrollWidth > sub.clientWidth && line.css.textOverflow !== "ellipsis") say("its address is cut with no ellipsis");
    if (sub.title.length < sub.textContent.length) say("its address isn't whole in its title");
    if (try_.top < who.bottom) say("Test is beside the name");
    if (Math.abs(try_.left + parseFloat(getComputedStyle(row.querySelector(":scope > .lib-test")).paddingLeft) - nm.left) > 1) say(`Test starts at ${try_.left.toFixed(1)}, the name at ${nm.left.toFixed(1)}`);
    if (agents) {
      const chips = box(":scope > .lib-agents");
      if (Math.abs(mid(chips) - mid(try_)) > 2) say("the agents aren't on Test's line");
      if (Math.abs(chips.right - right) > 1) say(`the agents end at ${chips.right.toFixed(1)}, the row's inside at ${right.toFixed(1)}`);
    }
    // nothing on the row lies over anything else on it
    const kids = [...row.children].filter((c) => c.getClientRects().length).map((c) => [c.className, c.getBoundingClientRect()]).filter(([, b]) => b.width && b.height);
    kids.forEach(([a, x], i) => kids.slice(i + 1).forEach(([b, y]) => {
      if (x.left < y.right - 0.5 && y.left < x.right - 0.5 && x.top < y.bottom - 0.5 && y.top < x.bottom - 0.5) say(`${a} over ${b}`);
    }));
    for (const [k, b] of Object.entries({ switch: sw, Test: try_, name: nm })) (at[k] ||= new Set()).add(Math.round(b.left));
  }
  for (const [k, xs] of Object.entries(at)) if (xs.size > 1) out.push(`${k} starts at ${[...xs].join(", ")}`);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) out.push(`the page scrolls sideways by ${v.scrollWidth - v.clientWidth}px`);
  return { out, rows: rows.length };
}, agents);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": on a narrow window an MCP server's switch ends its first line", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const agents of [false, true]) for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const [width, web] of [[420, true], [360, true], [420, false]]) {
      await t.test(`${lang} ${width}px ${web ? "browser" : "window"}, ${agents ? "five agents" : "no agent"}`, async (st) => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", deviceScaleFactor: process.env.ARTIFACT_DIR ? 2 : 1 });
        st.after(() => ctx.close());
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); localStorage.setItem("magpie.offServersOpen", "1"); } catch {} });
        const page = await ctx.newPage(), errors = [];
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, { agents, web }));
        await page.goto("http://magpie.test/" + (web ? "" : "?mode=window"));
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");
        for (const n of names) await v.locator(`.lib-server[data-server="${n}"] > .lib-switch`).waitFor();
        await v.locator('.lib-calls[data-server="gitmcp"]').waitFor();
        await v.locator('.lib-health.has-list[data-server="cf-bindings"]').waitFor();
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mcp-row-${engine}-${lang}-${width}-${web ? "web" : "window"}-${agents ? "agents" : "alone"}.png`) });
        }
        const got = await measure(page, agents);
        assert.equal(got.rows, names.length);
        assert.deepEqual(got.out, []);

        // its tools, opened, from the name to the row's end, under the rest
        const row = v.locator('.lib-server[data-server="cf-bindings"]');
        await row.locator(".lib-health").click();
        await row.locator(".lib-tools li").first().waitFor();
        const under = await row.evaluate((r) => {
          const b = r.querySelector(".lib-tools").getBoundingClientRect(), n = r.querySelector(".name").getBoundingClientRect(), out = [];
          const right = r.getBoundingClientRect().right - parseFloat(getComputedStyle(r).paddingRight);
          if (Math.abs(b.left - n.left) > 1 || Math.abs(b.right - right) > 1) out.push(`the tools run ${b.left.toFixed(1)}..${b.right.toFixed(1)}, not ${n.left.toFixed(1)}..${right.toFixed(1)}`);
          for (const c of r.children) if (!c.classList.contains("lib-tools") && c.getClientRects().length && c.getBoundingClientRect().bottom > b.top + 0.5) out.push(`${c.className} is beside the tools`);
          return out;
        });
        assert.deepEqual(under, []);
        assert.deepEqual((await measure(page, agents)).out.filter((x) => !x.includes(" over ")), [], "with its tools opened");
        assert.deepEqual(errors, []);
      });
    }
  });
}
