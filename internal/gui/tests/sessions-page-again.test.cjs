// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page asks for its agent's first 500 sessions (~500 KB) on
// every visit. Each ask says the tag of the list the page has: the same one
// comes with no body, and one with a session changed comes with that
// session's row alone, the others as where they are in the list it has. The
// next 500 (offset=) are asked for whole and leave the kept list alone, and
// what the page does to its rows never reaches the kept ones. Chromium and
// WebKit, in English and Chinese; no backend, the API is faked.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const PAGE = 500;
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const list = (agent, n) => Array.from({ length: n }, (_, i) => ({
  agent, id: `${agent}-${i}`, cwd: "/work/big", title: `${agent} task ${i}`, start: at(i + 5), last: at(i + 1), input: 1000, output: 100, cost: 0.1, priced: true,
  models: i % 2 ? null : [{ model: "claude-sonnet-5", input: 1000, output: 100, cost: 0.1, priced: true }],
  messages: 6, files: 1, size: 4096, deletable: true, resume: `${agent} --resume ${agent}-${i}`,
}));

function serve(lang, back) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    // as writeJSONRows answers
    const rowsOf = (data, key) => {
      const body = JSON.stringify(data);
      const tag = String(body.length) + ":" + [...body].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 7);
      const had = req.headers()["x-magpie-had"], was = back.sent.get(had);
      const texts = data[key].map((r) => JSON.stringify(r));
      back.sent.set(tag, texts);
      const ask = { offset: url.searchParams.get("offset"), agent: data.agent, had: !!had, rows: texts.length };
      back.asks.push(ask);
      const headers = { "X-Magpie-Tag": tag, "Content-Type": "application/json" };
      if (had === tag) { ask.rows = 0; return route.fulfill({ status: 200, headers: { ...headers, "X-Magpie-Same": "1" }, body: "" }); }
      if (!was) return route.fulfill({ status: 200, headers, body });
      const out = [];
      ask.rows = 0;
      texts.forEach((s, i) => {
        const j = was.indexOf(s), last = out.at(-1);
        if (j < 0) { out.push(data[key][i]); ask.rows++; }
        else if (Array.isArray(last) && last[0] + last[1] === j) last[1]++;
        else out.push([j, 1]);
      });
      return route.fulfill({ status: 200, headers: { ...headers, "X-Magpie-Delta": key }, body: JSON.stringify({ ...data, [key]: out }) });
    };
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      const agent = url.searchParams.get("agent") === "codex" ? "codex" : "claude", all = back[agent];
      const from = +url.searchParams.get("offset") || 0, n = +url.searchParams.get("limit") || all.length;
      const agents = [{ agent: "claude", name: "Claude Code", icon: "claudecode-color", count: back.claude.length, deletable: true }, { agent: "codex", name: "Codex", icon: "openai", count: back.codex.length, deletable: true }];
      return rowsOf({ sessions: all.slice(from, from + n), agents, agent, trash: [], total: all.length, more: from + n < all.length }, "sessions");
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: the Sessions page gone back to is sent the rows that changed`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const back = { claude: list("claude", PAGE + 40), codex: list("codex", 3), asks: [], sent: new Map() };
      await page.route("**/*", serve(lang, back));
      await page.goto("http://magpie.test/");
      const view = page.locator("#view-sessions");
      const visit = async (says) => {
        await page.locator('#nav button[data-view="agents"]').click();
        back.asks.length = 0;
        await page.locator('#nav button[data-view="sessions"]').click();
        await view.locator(".row.sm-sess", { hasText: says }).first().waitFor();
        await page.waitForLoadState("networkidle");
        return back.asks.map((a) => [a.agent, a.had, a.rows]);
      };
      assert.deepEqual(await visit("claude task 0"), [["claude", false, PAGE]], "the first visit reads the list whole");
      assert.deepEqual(await visit("claude task 0"), [["claude", true, 0]], "nothing changed, and rows are sent again");

      // an agent worked on in one session: its row is sent, first now
      const [old] = back.claude.splice(3, 1);
      back.claude.unshift({ ...old, title: "went on", last: at(0) });
      assert.deepEqual(await visit("went on"), [["claude", true, 1]], "one row changed");
      const shown = await view.locator(".row.sm-sess").evaluateAll((els) => els.slice(0, 5).map((e) => e.dataset.id));
      assert.deepEqual(shown, ["claude-3", "claude-0", "claude-1", "claude-2", "claude-4"], "the rows it has are where they were sent to be");

      // the next page of them is no answer to the list's own ask
      back.asks.length = 0;
      await view.locator(".sm-older").first().click();
      await page.waitForFunction(() => !document.querySelector("#view-sessions .sm-older"));
      assert.deepEqual(back.asks.map((a) => [a.offset, a.had, a.rows]), [[String(PAGE), false, 40]]);
      // every row loaded is asked for now: the 40 more alone are sent
      assert.deepEqual(await visit("went on"), [["claude", true, 40]], "the rows the page has are sent again");

      // another agent's list has none of them, and coming back is whole again
      await page.evaluate(() => magpie.call("sessions", "reveal", { agent: "codex" }));
      await view.locator('.row.sm-sess[data-id="codex-0"]').waitFor();
      assert.equal(await view.locator(".row.sm-sess").count(), 3);
      assert.deepEqual(errors, []);
    });
  }
}
