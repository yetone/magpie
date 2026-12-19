// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner (11-27): the Library's MCP page shows each server's calls, and
// has a way into how the servers and their tools are doing. Each server the
// router serves shows its week's calls on its row (a server with none says
// 0; one an agent runs itself says nothing, since magpie can't see its
// calls), with what they were in full behind it. A row under the router
// sums the week and opens the view; a server's count opens it on that
// server, its tools out, each with its last failure. The view: four
// figures (calls against the period before, failed, median, p95), a bar a
// bucket, the servers, the last failures, who called. Another period is
// read and drawn; See each call in Requests takes the reader to Usage ›
// Requests. With no calls it says so. In every language, both engines, a
// wide window and a narrow one: no sideways scroll, no page error.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mg";
const fixture = (on) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  mcpHub: on, hubPath: "/mcp/magpie/hub/",
  agents: [
    { id: "claude", name: "Claude Code", icon: "claudecode-color", mcp: `${HOME}/.claude.json`, ...(on ? { hub: "on" } : {}) },
    { id: "codex", name: "Codex", icon: "codex-color", mcp: `${HOME}/.codex/config.toml`, ...(on ? { hub: "on" } : {}) },
  ],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
  servers: [
    { name: "github", transport: "stdio", command: "npx", args: ["-y", "github-mcp"], agents: ["claude", "codex"] },
    { name: "notes", transport: "stdio", command: "uvx", args: ["notes-mcp"], agents: ["claude"] },
    // run by each agent itself: its calls never reach magpie
    { name: "local-db", transport: "stdio", command: "db-mcp", args: [], agents: ["claude"], hub: "direct" },
  ],
});

const DAY = 86400000;
// a week's or a day's calls, as /api/usage/mcp answers
function activity(period, none) {
  const now = Date.now();
  const hours = period === "24h", n = hours ? 24 : period === "30d" ? 30 : 7, step = hours ? 3600000 : DAY;
  const last = hours ? now - (now % 3600000) : new Date(new Date(now).setHours(0, 0, 0, 0)).getTime();
  const starts = Array.from({ length: n }, (_, i) => new Date(last - (n - 1 - i) * step).toISOString());
  const until = new Date(last + step).toISOString();
  const zero = () => Array(n).fill(0);
  if (none) return { period, starts, bucket: hours ? "hour" : "day", until, calls: 0, failed: 0, p50: 0, p95: 0, series: zero(), failed_series: zero(), prev_calls: 0, prev_failed: 0, servers: [], agents: [], failures: [] };
  const s = (calls, failed) => { const a = zero(), f = zero(); a[n - 1] = calls - 2; a[n - 3] = 2; f[n - 1] = failed; return [a, f]; };
  const k = 1;
  const [gs, gf] = s(12 * k, 2), [is, isf] = s(3 * k, 0);
  const t = (ago) => new Date(now - ago).toISOString();
  return {
    period, starts, bucket: hours ? "hour" : "day", until,
    calls: 15 * k, failed: 2, p50: 120, p95: 2400, last: t(60000),
    series: gs.map((v, i) => v + is[i]), failed_series: gf, prev_calls: 10, prev_failed: 0,
    servers: [
      { name: "github", calls: 12 * k, failed: 2, p50: 120, p95: 2400, last: t(60000), series: gs, failed_series: gf, tools: [
        { name: "create_issue", calls: 8 * k, failed: 2, p50: 300, p95: 2400, last: t(60000), series: gs, failed_series: gf, last_error: "422 Validation Failed: title is too long", last_error_at: t(120000) },
        { name: "list_issues", calls: 4 * k, failed: 0, p50: 80, p95: 90, last: t(300000), series: gs, failed_series: zero() },
      ] },
      { name: "magpie-image", calls: 3 * k, failed: 0, p50: 9000, p95: 12000, last: t(DAY), series: is, failed_series: isf, tools: [
        { name: "generate_image", calls: 3 * k, failed: 0, p50: 9000, p95: 12000, last: t(DAY), series: is, failed_series: isf },
      ] },
    ],
    agents: [{ agent: "claude", calls: 10 * k, failed: 1 }, { agent: "codex", calls: 4 * k, failed: 1 }, { agent: "", calls: k, failed: 0 }],
    // a line a tool and message: create_issue's 422, eleven times, its
    // last eight calls kept; then six that failed once each
    failures: [
      { server: "github", tool: "create_issue", error: "422 Validation Failed: title is too long", count: 11, t: t(120000),
        calls: Array.from({ length: 8 }, (_, i) => ({ t: t(120000 + i * 60000), agent: i % 2 ? "codex" : "claude", ms: 2400 })) },
      ...Array.from({ length: 6 }, (_, i) => ({ server: "magpie-image", tool: "generate_image", error: `upstream 50${i}: the model is busy`, count: 1, t: t(DAY + i * 60000),
        calls: [{ t: t(DAY + i * 60000), agent: "claude", ms: 30000 }] })),
    ],
  };
}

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
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${st.theme || "light"}",web:${st.web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: st.theme || "light", gateway: "http://127.0.0.1:3425" } });
    if (url.pathname === "/api/library") return json(fixture(st.on));
    if (url.pathname === "/api/usage/mcp") {
      st.asked.push(url.searchParams.get("period"));
      return json(activity(url.searchParams.get("period"), st.none));
    }
    if (url.pathname === "/api/library/mcp/check") return json({ servers: Object.fromEntries(req.postDataJSON().names.map((n) => [n, { state: "ok", tools: 2 }])) });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/usage/requests") {
      st.ledger.push(url.search);
      // the MCP tool calls picked: a call, and each tool's count, as
      // usage.ToolCalls
      const mcp = url.searchParams.get("purpose") === "kind:mcp", at = new Date().toISOString();
      const rows = [{ route_id: 1, t: at, kind: "mcp", agent: "claude", agentName: "Claude Code", provider: "github", providerName: "github", model: "create_issue", req: "create_issue", served: "create_issue", in: 0, out: 0, ms: 120, status: 200, cost: 0, priced: true }];
      return json({ rows, offset: 0, total: 1, calls: 1, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0, agents: [], purposes: ["kind:mcp"],
        ...(mcp ? { tools: [{ server: "github", tool: "create_issue", calls: 8, failed: 2, per_day: 1.1, last: at }] } : {}) });
    }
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
  await page.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {}))));
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mcp-calls-${name}.png`) });
};

// nothing wider than the window, and nothing in the view wider than its box
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-library .lib-calls, #view-library .lib-mcpcallsrow, .lib-mcpcalls, .lib-mcpcalls .segs, .lib-mcpsum, .lib-mcpfig, .lib-mcpchart, .lib-mcpread, .lib-mcpsrv, .lib-mcptool, .lib-mcpfailrow, .lib-mcpfaildet, .lib-mcpagent, .lib-mcpcalls .bar button")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push(e.className + " " + Math.round(r.left) + ".." + Math.round(r.right));
  }
  const body = document.querySelector(".lib-mcpcalls > .ebody");
  if (body && body.scrollWidth > body.clientWidth + 1) over.push("ebody " + body.scrollWidth + " > " + body.clientWidth);
  return over;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": each MCP server's calls, and how its tools are doing", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    // every language in light, and English in dark too, wide and narrow
    const runs = [1100, 420].flatMap((width) => [...["en", "zh", "zh-TW", "ja", "de"].map((lang) => [width, lang, "light"]), [width, "en", "dark"]]);
    for (const [width, lang, theme] of runs) {
      const tag = `${lang}-${width}` + (theme === "dark" ? "-dark" : "");
      await t.test(`${lang} ${width}px ${theme}`, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const ms = (n) => w("{n} ms", { n });
        const st = { on: true, none: false, asked: [], ledger: [], web: width < 800, theme };
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", timezoneId: "Asia/Shanghai" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, st));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const v = page.locator("#view-library");

        // each server's week on its row
        const gh = v.locator('.lib-calls[data-server="github"]');
        await gh.waitFor();
        assert.equal((await gh.locator(".lib-callsn").textContent()).trim(), "12");
        assert.equal(await gh.getAttribute("title"), [w("{n} calls in the last 7 days", { n: 12 }), w("{n} failed", { n: 2 }), w("median {time}", { time: ms(120) })].join(" · "));
        assert.equal(await gh.locator(".lib-spark").isVisible(), width > 560, "the bars beside the count, where there is room");
        // served by the router and not called: 0, not nothing
        const notes = v.locator('.lib-calls[data-server="notes"]');
        assert.equal((await notes.locator(".lib-callsn").textContent()).trim(), "0");
        assert.ok(await notes.evaluate((b) => b.classList.contains("none")));
        assert.equal(await notes.getAttribute("title"), w("{n} calls in the last 7 days", { n: 0 }));
        // run by each agent itself: magpie can't tell, so it says nothing
        assert.equal(await v.locator('.lib-calls[data-server="local-db"]').isVisible(), false);
        // the row in the server's line, not under it, in a wide window
        if (width > 560) {
          const [rb, cb] = await Promise.all([v.locator(".lib-server", { has: page.locator('.lib-calls[data-server="github"]') }).boundingBox(), gh.boundingBox()]);
          assert.ok(cb.y >= rb.y && cb.y + cb.height <= rb.y + rb.height, "the count sits in its row");
        }

        // the way in, under the router, in the router's own part: the week in a line
        await v.locator('.lib-mcpparts .opt[data-seg="router"]').click();
        const row = v.locator(".lib-mcpcallsrow");
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), w("MCP calls"));
        const pct = (r) => new Intl.NumberFormat(lang, { style: "percent", maximumFractionDigits: r < 0.1 ? 1 : 0 }).format(r);
        assert.equal((await row.locator(".sub").textContent()).trim(), [w("{n} calls in the last 7 days", { n: 15 }), w("{rate} failed", { rate: pct(2 / 15) }), w("median {time}", { time: ms(120) })].join(" · "));
        const [hubBox, rowBox] = await Promise.all([v.locator(".lib-hub").boundingBox(), row.boundingBox()]);
        assert.ok(rowBox.y >= hubBox.y + hubBox.height - 1, "under the router");
        assert.deepEqual(await sideways(page), [], "sideways scroll, the page");
        await shot(page, `page-${tag}`);

        // a server's count opens the view on that server, its tools out
        await v.locator('.lib-mcpparts .opt[data-seg="servers"]').click();
        await gh.click();
        const view = page.locator(".lib-mcpcalls");
        await view.locator(".lib-mcpsum").waitFor();
        assert.equal((await view.locator(".ehead b").textContent()).trim(), w("MCP calls"));
        await shot(page, `open-${tag}`);
        const tiles = await view.locator(".lib-mcpfig").evaluateAll((xs) => xs.map((x) => [x.querySelector(".lib-mcpfl").textContent, x.querySelector(".lib-mcpfv").textContent]));
        assert.deepEqual(tiles.map((x) => x[0]), [w("Calls"), w("Failed"), w("Median"), "p95"]);
        assert.deepEqual(tiles.map((x) => x[1]), ["15", pct(2 / 15), ms(120), w("{n} s", { n: (2.4).toLocaleString(lang) })]);
        // against the week before: 10, so up 50%
        assert.equal((await view.locator(".lib-mcpdelta").textContent()).trim(), "↑ " + new Intl.NumberFormat(lang, { style: "percent", maximumFractionDigits: 0 }).format(0.5));
        assert.equal(await view.locator(".lib-mcpfig.bad").count(), 1, "the failed figure in red");
        // the figures and the bars are one card
        assert.equal(await view.locator(".lib-mcpsum .lib-mcpplot").count(), 1);
        // a bar a day, the failed part on today's
        assert.equal(await view.locator(".lib-mcpcol").count(), 7);
        assert.equal(await view.locator(".lib-mcpcol").last().locator(".lib-mcpfail").count(), 1);
        assert.equal(await view.locator(".lib-mcpaxis span").count(), 3);
        // the servers, github open on its tools, its last failure in full
        const srv = view.locator(".lib-mcpsrv");
        assert.deepEqual(await srv.locator(".name").allTextContents(), ["github", "magpie-image"]);
        // each heading over its column, the ones a narrow window leaves out
        // gone with their cells
        // (read in one go: a fresh read draws the view again)
        const [heads, cells] = await page.evaluate(() => {
          const rights = (xs) => [...xs].filter((x) => x.getClientRects().length).map((x) => Math.round(x.getBoundingClientRect().right));
          return [rights(document.querySelectorAll(".lib-mcpcalls .lib-mcpcols > .lib-mcpc")), rights(document.querySelector(".lib-mcpcalls .lib-mcpsrv").querySelectorAll(":scope > .lib-mcpc"))];
        });
        assert.equal(heads.length, width > 560 ? 4 : 2);
        assert.deepEqual(heads, cells);
        assert.equal(await srv.first().getAttribute("aria-expanded"), "true");
        assert.equal(await srv.nth(1).getAttribute("aria-expanded"), "false");
        const tools = view.locator(".lib-mcptools").first();
        assert.ok(await tools.isVisible());
        assert.deepEqual(await tools.locator(".lib-mcptool .name").allTextContents(), ["create_issue", "list_issues"]);
        assert.equal((await tools.locator(".lib-mcperr").textContent()).trim(), "422 Validation Failed: title is too long");
        assert.equal(await view.locator(".lib-mcptools").nth(1).isVisible(), false);
        // a click opens the other, another closes github's
        await srv.nth(1).click();
        assert.equal(await srv.nth(1).getAttribute("aria-expanded"), "true");
        await view.locator(".lib-mcptools").nth(1).waitFor();
        await srv.first().click();
        await page.waitForFunction(() => document.querySelector(".lib-mcptools").hidden);
        // what failed: a line a tool and message, the same 422 once with
        // its count; five, then all seven
        const fails = view.locator(".lib-mcpfailrow");
        assert.equal(await fails.count(), 5);
        assert.equal((await fails.first().locator(".lib-mcpx").textContent()).trim(), "×11");
        assert.equal(await fails.nth(1).locator(".lib-mcpx").count(), 0, "one failure has no count");
        assert.equal((await fails.first().locator(".lib-mcperr").textContent()).trim(), "422 Validation Failed: title is too long");
        // opened: the message in full and the calls that met it, the ones
        // not kept counted
        const det = view.locator(".lib-mcpfaildet").first();
        assert.equal(await det.isVisible(), false);
        await fails.first().click();
        assert.equal(await fails.first().getAttribute("aria-expanded"), "true");
        await det.waitFor();
        assert.equal((await det.locator(".lib-mcperrfull").textContent()).trim(), "422 Validation Failed: title is too long");
        assert.equal(await det.locator(".lib-mcpfailcall").count(), 9);
        assert.deepEqual((await det.locator(".lib-mcpfailcall").first().locator("span").allTextContents()).slice(1), ["Claude Code", w("{n} s", { n: (2.4).toLocaleString(lang) })]);
        assert.equal((await det.locator(".lib-mcpfailcall").last().textContent()).trim(), w("{n} earlier", { n: 3 }));
        assert.deepEqual(await sideways(page), [], "sideways scroll, a failure open");
        await view.locator(".lib-mcpall").click();
        assert.equal(await fails.count(), 7);
        assert.equal((await view.locator(".lib-mcpall").textContent()).trim(), w("Show fewer"));
        // drawn again, the failure stays open
        assert.equal(await fails.first().getAttribute("aria-expanded"), "true");
        // who called: the agents by name, a call with no agent another app's
        assert.deepEqual(await view.locator(".lib-mcpagent .name").allTextContents(), ["Claude Code", "Codex", w("Another app")]);
        // the server run by each agent itself is named as not counted
        assert.equal((await view.locator(".lib-mcpnote").textContent()).trim(), w("{servers} is run by each agent itself, so its calls don't pass through magpie and aren't counted here.", { servers: "local-db" }));
        assert.deepEqual(await sideways(page), [], "sideways scroll, the view");
        await shot(page, `view-${tag}`);

        // the pointer over a bar says its day
        if (width > 560) {
          const before = await view.locator(".lib-mcpwhen").textContent();
          await view.locator(".lib-mcpcol").last().hover();
          const day = await view.locator(".lib-mcpwhen").textContent();
          assert.notEqual(day, before);
          assert.equal((await view.locator(".lib-mcpwhat span").first().textContent()).trim(), w("{n} calls", { n: 11 }));
        }

        // another period: read, drawn, kept
        await view.locator('.segs .opt[data-seg="24h"]').click();
        await page.waitForFunction(() => document.querySelectorAll(".lib-mcpcol").length === 24);
        assert.ok(st.asked.includes("24h"));
        assert.equal(await view.locator(".lib-mcpfig .lib-mcpfv").first().textContent(), "15");
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.mcpCallsPeriod")), "24h");

        // each call, in Usage › Requests
        const reqs = view.locator(".bar .lib-mcpreqs");
        assert.equal((await reqs.textContent()).trim(), w("See each call in Requests"));
        await reqs.click();
        await view.waitFor({ state: "detached" });
        await page.locator("#view-usage").waitFor();
        await page.waitForFunction(() => !document.querySelector("#view-usage").hidden);
        // and back: Usage's tool calls open the view, on the period shown
        const more = page.locator("#ledTools .led-tools-more");
        await more.waitFor();
        assert.equal((await more.textContent()).trim(), w("MCP calls") + "›");
        await more.click();
        await page.locator(".lib-mcpcalls .lib-mcpsum").waitFor();
        await page.waitForFunction(() => !document.querySelector("#view-library").hidden);
        assert.equal(await page.locator('.lib-mcpcalls .segs .opt[data-seg="24h"]').getAttribute("aria-pressed"), "true");
        assert.ok(st.ledger.some((q) => new URLSearchParams(q).get("purpose") === "kind:mcp"), "Requests opened on MCP calls");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }

    // nothing called yet, the router off: the rows say nothing, the row
    // under the router says none, and the view says why
    await t.test("none", async () => {
      const st = { on: false, none: true, asked: [], ledger: [], web: false };
      const errors = [];
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.removeItem("magpie.mcpPart"); localStorage.removeItem("magpie.mcpCallsPeriod"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server("en", st));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      const row = page.locator("#view-library .lib-mcpcallsrow");
      await page.waitForFunction(() => document.querySelector("#view-library .lib-mcpcallsrow .sub")?.textContent === "No calls in the last 7 days");
      // the servers' rows, in their own part
      await page.locator('#view-library .lib-mcpparts .opt[data-seg="servers"]').click();
      await page.locator("#view-library .lib-server").first().waitFor();
      assert.equal(await page.locator("#view-library .lib-calls:not([hidden])").count(), 0);
      await page.locator('#view-library .lib-mcpparts .opt[data-seg="router"]').click();
      await row.click();
      const none = page.locator(".lib-mcpcalls .lib-mcpnone");
      await none.waitFor();
      assert.equal((await none.locator("b").textContent()).trim(), "No calls in the last 7 days");
      assert.match(await none.locator("p").textContent(), /turn it on/);
      assert.equal(await page.locator(".lib-mcpsum").count(), 0);
      await page.locator(".lib-mcpcalls .bar .primary").click();
      await page.locator(".lib-mcpcalls").waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await ctx.close();
    });
  });
}
