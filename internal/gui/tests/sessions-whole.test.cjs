// Run with Node's test runner and Playwright on the module path; see README.md.
// shangyuan0818 on X: a Codex conversation's subagents are threads of their
// own, so its row showed the lead thread's tokens and cost alone. A session
// the server summed whole (s.whole: itself and every subagent under it, at
// any depth) shows the whole on its row, in Usage › Sessions and on the
// Sessions page; its details say the whole, then the session's own share
// ("Main agent", "Subagent" for a subagent with its own under it). A
// subagent with none keeps its own amounts and no Total line. The page's
// totals are the stats', never the rows added up, so nothing is counted
// twice. In every language, Chromium and WebKit, at 1100px and 420px; no
// backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const at = (min) => new Date(now - min * 60e3).toISOString();
const spent = (input, output, cache_read, cost) => ({
  input, output, cache_read, cache_write: 0, cost, unpriced: 0,
  models: [{ model: "gpt-5.4", input, output, cache_read, cache_write: 0, cost, priced: true }],
});
const sess = (id, title, min, own, extra) => ({
  agent: "codex", name: "Codex", icon: "codex", id, cwd: "/work/app", title, start: at(min + 5), last: at(min), resume: `codex resume ${id}`,
  path: `/x/${id}.jsonl`, size: 4096, messages: 6, files: 1, deletable: true, transcript: true, ...own, ...extra,
});
// x-1 started x-2 and x-4; x-2 started x-3
const OWN = { "x-1": spent(10000, 1000, 4000, 1), "x-2": spent(20000, 2000, 15000, 2), "x-3": spent(40000, 4000, 35000, 4), "x-4": spent(30000, 3000, 10000, 3) };
const WHOLE1 = { ...spent(100000, 10000, 64000, 10), subagents: 3 };
const WHOLE2 = { ...spent(60000, 6000, 50000, 6), subagents: 1 };
const CODEX = [
  sess("x-1", "Lead the port", 5, OWN["x-1"], { role: "main", whole: WHOLE1 }),
  sess("x-2", "Port the lexer", 6, OWN["x-2"], { role: "subagent", parent_session: "x-1", whole: WHOLE2 }),
  sess("x-3", "Port the tokens", 7, OWN["x-3"], { role: "subagent", parent_session: "x-2" }),
  sess("x-4", "Port the parser", 8, OWN["x-4"], { role: "subagent", parent_session: "x-1" }),
];
const tokensOf = (o) => o.input + o.output;
const ALL = Object.values(OWN).reduce((a, o) => ({ input: a.input + o.input, output: a.output + o.output, cache_read: a.cache_read + o.cache_read, cost: a.cost + o.cost }), { input: 0, output: 0, cache_read: 0, cost: 0 });

const iso = (d) => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const today = iso(new Date(now));
// each thread counted once, as itself, as the server's stats count them
const STATS = {
  from: today, to: today, agents: { codex: "Codex" }, keys: CODEX.map((s) => "codex:" + s.id),
  days: [{ date: today, usage: Object.values(OWN).map((o) => ({ agent: "codex", cwd: "/work/app", model: "gpt-5.4", input: o.input, output: o.output, cache_read: o.cache_read, cache_write: 0, cost: o.cost, priced: true })), active: [] }],
};
const top = (s) => ({ key: "codex:" + s.id, agent: "codex", id: s.id, title: s.title, cwd: s.cwd, last: s.last, input: s.input, output: s.output, cache_read: s.cache_read, cache_write: 0, cost: s.cost, priced: true, active: 60, models: ["gpt-5.4"] });
const OVERVIEW = {
  count: 4, median: 30000, p90: 40000, days: [4], top: { tokens: CODEX.map(top), cost: CODEX.map(top), active: CODEX.map(top) },
  messages: [24], output: [0],
  shape: ["messages", "minutes", "autonomy"].reduce((a, k) => ({ ...a, [k]: { edges: [1, 6, 16, 31, 61, 121], counts: [4], total: 4 } }), {}),
  tools: { calls: 0, sessions: 0, top: [], categories: [], weeks: [] }, skills: { calls: 0, count: 0, top: [] },
};

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    if (url.pathname === "/api/sessions") return json({ sessions: CODEX, dirs: ["/test/sessions"] });
    if (url.pathname === "/api/sessions/stats") return json(STATS);
    if (url.pathname === "/api/sessions/overview") return json(OVERVIEW);
    if (url.pathname === "/api/sessions/manage") {
      return json({
        agents: [{ agent: "codex", count: CODEX.length, deletable: true, name: "Codex", icon: "codex" }],
        agent: "codex", sessions: CODEX, terminal: false, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

async function open(engine, lang, width, t, init) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${t.name.split(":")[1].trim().split(" ")[0]}-whole.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
  await page.addInitScript(init);
  await page.route("**/*", serve(lang));
  const fmt = (n) => page.evaluate((n) => fmtN(n), n);
  const cost = (c) => page.evaluate((c) => fmtCost({ cost: c, unpriced: 0 }), c);
  const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
  return { page, errors, fmt, cost, tr, wide };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: Sessions shows a Codex conversation whole, and the lead thread's own share`, async (t) => {
        const { page, errors, fmt, cost, tr, wide } = await open(engine, lang, width, t, () => localStorage.setItem("magpie.sessionsAgent", "codex"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#nav button[data-view="sessions"]').click();
        const view = page.locator("#view-sessions");
        const row = (id) => view.locator(`.row.sm-sess[data-id="${id}"]`);
        await row("x-1").waitFor();
        if (lang !== "en") {
          const missing = await page.evaluate((lang) => ["Main agent", "Subagent", "Total"].filter((k) => !I18N[lang]?.[k]), lang);
          assert.deepEqual(missing, [], `every new string has its ${lang}`);
        }
        assert.equal((await row("x-1").locator(".num b").textContent()).trim(), await fmt(tokensOf(WHOLE1)), "the conversation's row is its whole");
        assert((await row("x-1").locator(".num small").textContent()).includes(await fmt(WHOLE1.cache_read)), "the whole's cache reads");
        assert.equal((await row("x-1").locator(".cost").textContent()).trim(), await cost(10), "the whole's cost");
        const fold = (id) => row(id).locator("xpath=..").locator(":scope > .sm-subs > .sm-subs-fold");
        await fold("x-1").click();
        await row("x-2").waitFor();
        await fold("x-2").click();
        await row("x-3").waitFor();
        assert.equal((await row("x-2").locator(".num b").textContent()).trim(), await fmt(tokensOf(WHOLE2)), "a subagent with its own is summed with them");
        assert.equal((await row("x-3").locator(".num b").textContent()).trim(), await fmt(tokensOf(OWN["x-3"])), "a subagent alone shows its own");
        assert.equal((await row("x-4").locator(".cost").textContent()).trim(), await cost(3));

        const lines = async (id) => {
          await row(id).locator(".who").click();
          const d = row(id).locator("xpath=..").locator(":scope > .sess-detail");
          await d.waitFor();
          return d.locator(".sess-line").evaluateAll((ls) => ls.map((l) => [l.querySelector(".k")?.textContent.trim(), l.querySelector(".v")?.textContent.trim()]));
        };
        const said = async (o) => [await tr("{n} tokens", { n: await fmt(tokensOf(o)) }), await tr("{n} cached", { n: await fmt(o.cache_read) }), await cost(o.cost)].join(" · ");
        const total = await tr("Total");
        let ls = await lines("x-1");
        const ki = ls.findIndex(([k]) => k === total);
        assert(ki >= 0, `a Total line: ${JSON.stringify(ls)}`);
        assert.deepEqual(ls[ki], [total, await said(WHOLE1)]);
        assert.deepEqual(ls[ki + 1], [await tr("Main agent"), await said(OWN["x-1"])], "then the lead thread's own");
        assert(await wide(), "the page doesn't scroll sideways");
        ls = await lines("x-2");
        assert.deepEqual(ls.slice(ls.findIndex(([k]) => k === total)).slice(0, 2), [[total, await said(WHOLE2)], [await tr("Subagent"), await said(OWN["x-2"])]]);
        ls = await lines("x-3");
        assert.equal(ls.filter(([k]) => k === total).length, 0, "a subagent alone has no Total line");
        assert(await wide(), "the page doesn't scroll sideways");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: Usage lists a Codex conversation whole, its totals counting each thread once`, async (t) => {
        const { page, errors, fmt, cost, wide } = await open(engine, lang, width, t, () => {
          localStorage.setItem("magpie.usageTab", "sessions");
          localStorage.setItem("magpie.sessRange", "all");
          localStorage.setItem("magpie.usageWithCache", "0");
        });
        await page.goto("http://magpie.test/?view=usage");
        await page.locator("#sessGrid:not([hidden])").waitFor();
        await page.waitForFunction(() => !document.querySelector("#sessStats .kpi.stale") && document.querySelectorAll("#sessList .row.sess").length === 4);
        const row = (title) => page.locator("#sessList .row.sess", { hasText: title });
        assert.equal((await row("Lead the port").locator(".num b").textContent()).trim(), await fmt(tokensOf(WHOLE1)), "the conversation's row is its whole");
        assert.equal((await row("Lead the port").locator(".cost").textContent()).trim(), await cost(10));
        assert.equal((await row("Port the lexer").locator(".num b").textContent()).trim(), await fmt(tokensOf(WHOLE2)));
        assert.equal((await row("Port the tokens").locator(".num b").textContent()).trim(), await fmt(tokensOf(OWN["x-3"])));
        assert.equal((await row("Port the parser").locator(".num b").textContent()).trim(), await fmt(tokensOf(OWN["x-4"])));
        // the tiles are the stats', each thread once: not the rows added up
        assert.equal((await page.locator("#sessStats .kpi").nth(1).locator("b").textContent()).trim(), await fmt(tokensOf(ALL)), "the tokens tile");
        assert(await wide(), "the page doesn't scroll sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
