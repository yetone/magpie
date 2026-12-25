// Run with Node's test runner and Playwright on the module path; see README.md.
// The Sessions page showed one agent at a time, so finding the latest session
// meant opening each agent's tab (eachg0 on X). With two agents or more a tab
// before theirs lists every agent's sessions, newest first and without
// folders: each row says whose it is and its folder. A reader of one agent
// sees no tab, the page opens on the agent it opened on before, and the tab
// is remembered only once the reader picks it. Two agents can hold the same
// session id: opening, finding and deleting one leaves the other alone. The
// fake server answers a page at a time, newest first, as the real one does.
// Chromium and WebKit, six languages, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const NAMES = { claude: ["Claude Code", "claudecode-color"], codex: ["Codex", "openai"], amp: ["Amp", "amp-color"] };
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const row = (agent, id, min, title, cwd, more) => ({
  agent, id, cwd, title, start: at(min + 5), last: at(min), input: 1200, output: 300, cost: 0.12, priced: true,
  models: [{ model: "claude-sonnet-5", input: 1200, output: 300, cost: 0.12, priced: true }],
  messages: 6, files: 1, size: 4096, deletable: agent !== "amp", resume: `${agent} resume ${id}`, transcript: true, ...more,
});
const few = () => [
  row("codex", "same-1", 5, "Fix the login flow", "/work/app"),
  row("claude", "c-1", 20, "Size the connection pool", "/work/db"),
  row("amp", "a-1", 40, "Rename the release job", "/work/site"),
  row("claude", "same-1", 60, "Write the changelog", "/work/app"),
  row("codex", "x-2", 90, "Explain the cache", "/work/app"),
  row("codex", "x-3", 95, "Look for the cache's readers", "/work/app", { role: "subagent", parent_session: "x-2" }),
];

function serve(lang, theme, state) {
  return async (route) => {
    const url = new URL(route.request().url());
    const q = url.searchParams;
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      state.manage.push(Object.fromEntries(q));
      const rows = [...state.rows].sort((a, b) => b.last.localeCompare(a.last));
      const agents = Object.keys(NAMES).filter((id) => rows.some((s) => s.agent === id))
        .map((id) => ({ agent: id, name: NAMES[id][0], icon: NAMES[id][1], count: rows.filter((s) => s.agent === id).length, deletable: id !== "amp" }));
      let agent = q.get("agent");
      if (!(agent === "*" && agents.length > 1) && !agents.some((a) => a.agent === agent)) agent = agents[0].agent;
      const all = rows.filter((s) => agent === "*" || s.agent === agent);
      const from = Number(q.get("offset")) || 0, limit = Number(q.get("limit")) || all.length;
      return json({ agents, agent, sessions: all.slice(from, from + limit), total: all.length, more: from + limit < all.length, terminal: true, trash: [], trashDir: "~/trash", reads: { asked: true, all: true, found: [] } });
    }
    if (url.pathname === "/api/sessions/search") {
      state.search.push(Object.fromEntries(q));
      const done = state.search.length > 1;
      const hit = (agent, id) => ({ agent, id, role: "user", kind: "text", before: "the ", match: "moonstone", after: " is slow" });
      return json({ hits: done ? [hit("claude", "same-1"), hit("codex", "x-2")] : [hit("codex", "x-2")], searched: done ? 6 : 2, total: 6, indexed: done ? 6 : 2, listed: 6 });
    }
    if (url.pathname === "/api/sessions/said") { state.said.push(Object.fromEntries(q)); return json({ hits: [], indexed: 6, total: 6 }); }
    if (url.pathname === "/api/sessions/delete") {
      const body = JSON.parse(route.request().postData());
      state.deleted.push(body);
      state.rows = state.rows.filter((s) => s.agent !== body.agent || !body.ids.includes(s.id));
      return json({ deleted: body.ids, refused: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

const fresh = (rows) => ({ rows, manage: [], search: [], said: [], deleted: [] });
const SAVED = "magpie.sessionsAgent";

async function open(browser, lang, width, state, { theme = "light", saved } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  page.errors = [];
  page.on("pageerror", (e) => page.errors.push(e.message + " " + e.stack));
  await page.route("**/*", serve(lang, theme, state));
  if (saved) await page.addInitScript(([k, v]) => { if (!sessionStorage.seeded) { sessionStorage.seeded = 1; localStorage.setItem(k, v); } }, [SAVED, saved]);
  await page.goto("http://magpie.test/");
  await enter(page);
  return page;
}
async function enter(page) {
  await page.locator('#nav button[data-view="sessions"]').click();
  await page.locator("#view-sessions .row.sm-sess").first().waitFor();
}
const savedAs = (page) => page.evaluate((k) => localStorage.getItem(k), SAVED);
// the list's rows, agent/id, those folded under another left out
const listed = (page) => page.locator("#view-sessions .sm-every > .sm-item > .row.sm-sess").evaluateAll((l) => l.map((r) => r.dataset.agent + "/" + r.dataset.id));
const every = ["codex/same-1", "claude/c-1", "amp/a-1", "claude/same-1", "codex/x-2"];
const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });

  test(`${engine}: every agent's sessions in one list, newest first`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const state = fresh(few());
    const page = await open(browser, "en", 1200, state);
    const view = page.locator("#view-sessions");
    const tabs = view.locator(".sm-agents .opt");

    // the page opens on an agent, as before; the tab is there, unpicked
    assert.equal(await tabs.count(), 4);
    assert.equal(await tabs.first().innerText().then((x) => x.replace(/\s+/g, " ")), "All 6");
    assert.equal(await tabs.first().getAttribute("class").then((c) => c.includes("on")), false);
    assert((await view.locator(".sm-agents .opt.on").innerText()).includes("Claude Code"));
    assert(await view.locator(".sm-folder").count() > 0, "an agent's own tab keeps its folders");
    assert.equal(await view.locator(".sm-whose").count(), 0);
    assert.equal(await savedAs(page), null, "the tab isn't remembered before it is picked");
    assert.deepEqual(state.manage.map((q) => q.agent), [""]);

    await tabs.first().click();
    await view.locator(".sm-every").waitFor();
    assert.equal(await savedAs(page), "*");
    assert.deepEqual(state.manage.at(-1), { agent: "*", limit: "500", effort: "0" });
    assert.deepEqual(await listed(page), every);
    assert.equal(await view.locator(".sm-folder").count(), 0);
    assert.equal(await view.locator(".sm-select").isVisible(), false, "no Select over agents that differ in what can be deleted");
    // whose each row is, and its folder in the line under the title
    assert.deepEqual(await view.locator(".sm-every > .sm-item > .row .sm-whose").evaluateAll((l) => l.map((x) => x.getAttribute("aria-label"))),
      ["Codex", "Claude Code", "Amp", "Claude Code", "Codex"]);
    const subs = await view.locator(".sm-every > .sm-item > .row .sub").allInnerTexts();
    for (const [i, folder] of ["app", "db", "site", "app", "app"].entries()) assert.match(subs[i], new RegExp(` · ${folder} · `), subs[i]);
    // Amp's row has no Delete and keeps its room, so the columns line up
    assert.equal(await view.locator('.row.sm-sess[data-agent="amp"] .sm-del').count(), 0);
    const lefts = await view.locator(".sm-every > .sm-item > .row .sess-resume").evaluateAll((l) => l.map((x) => Math.round(x.getBoundingClientRect().left)));
    assert.equal(new Set(lefts).size, 1, `Resume's column: ${lefts}`);
    assert(await fits(page));

    // the thread a Codex session started stays folded under it
    await view.locator('.sm-item:has(> .row[data-id="x-2"]) .sm-subs-fold').click();
    await view.locator('.sm-item .sm-item > .row[data-id="x-3"]').waitFor();

    // two agents' sessions of one id: one opens, the other stays closed
    const cx = view.locator('.row.sm-sess[data-agent="codex"][data-id="same-1"]'), cl = view.locator('.row.sm-sess[data-agent="claude"][data-id="same-1"]');
    const openRows = () => view.locator(".sm-item.open > .row").evaluateAll((l) => l.map((r) => r.dataset.agent + "/" + r.dataset.id));
    await cx.click();
    assert.deepEqual(await openRows(), ["codex/same-1"]);
    await cl.click();
    assert.deepEqual(await openRows(), ["claude/same-1"]);
    await cl.click();
    assert.deepEqual(await openRows(), []);

    // and deleting one asks for, and takes, that agent's alone
    await cx.hover();
    await cx.locator(".sm-del").click();
    const ask = page.locator("#modal .sm-ask");
    await ask.waitFor();
    assert.deepEqual(await ask.locator(".sm-ask-list li").allInnerTexts(), ["Fix the login flow"]);
    assert((await ask.innerText()).includes("as Codex may still be running it"), "the dialog names the session's agent");
    await ask.locator(".danger-fill").click();
    await cx.waitFor({ state: "detached" });
    assert.deepEqual(state.deleted, [{ agent: "codex", ids: ["same-1"] }]);
    assert.deepEqual(await listed(page), every.slice(1), "the page stays on every agent's");

    // picked, it is where the page opens next time
    await page.reload();
    await enter(page);
    assert.deepEqual(await listed(page), every.slice(1));

    // back on an agent, its folders and its own Select are back
    await tabs.filter({ hasText: "Claude Code" }).click();
    await view.locator(".sm-folder").first().waitFor();
    assert.equal(await savedAs(page), "claude");
    assert(await view.locator(".sm-select").isVisible());
    assert.deepEqual(page.errors, []);
  });

  test(`${engine}: searching every agent's sessions`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const state = fresh(few());
    const page = await open(browser, "en", 1200, state, { saved: "*" });
    const view = page.locator("#view-sessions");
    assert.deepEqual(await listed(page), every);
    await view.locator(".sm-filter").fill("moonstone");
    await view.locator(".sm-filter").press("Enter");
    // the first answer comes while two of six are in the index: said, and
    // asked again until all are
    const note = view.locator(".sm-search-note");
    await note.filter({ hasText: "Indexing 2 of 6 sessions…" }).waitFor();
    assert.deepEqual(await listed(page), ["codex/x-2"]);
    await cond(async () => state.search.length === 2);
    await note.waitFor({ state: "detached" });
    assert.deepEqual(await listed(page), ["claude/same-1", "codex/x-2"], "Codex's session of the same id didn't say it");
    assert.equal(await view.locator(".sm-hit mark").count(), 2);
    assert.deepEqual(state.search, [{ agent: "*", q: "moonstone" }, { agent: "*", q: "moonstone" }]);
    assert.deepEqual(state.said, [], "no second search for other agents: there are none");
    assert.deepEqual(page.errors, []);
  });

  test(`${engine}: a long list of every agent's comes a page at a time`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    // the same id in two agents on either side of a page's end
    const rows = Array.from({ length: 620 }, (_, i) => row(i % 2 ? "claude" : "codex", i === 499 || i === 500 ? "same" : `s-${i}`, i + 1, `Task ${i}`, "/work/app"));
    const state = fresh(rows);
    const page = await open(browser, "en", 1200, state, { saved: "*" });
    const view = page.locator("#view-sessions");
    assert.equal((await listed(page)).length, 100);
    const more = view.locator(".sm-more"), older = view.locator(".sm-older");
    while (await more.count()) await more.evaluate((e) => e.click());
    if (await older.count()) await older.evaluate((e) => e.click());
    await cond(async () => (await more.count()) > 0 || (await listed(page)).length === 620);
    while (await more.count()) await more.evaluate((e) => e.click());
    assert.deepEqual(await listed(page), rows.map((s) => s.agent + "/" + s.id));
    assert.deepEqual(state.manage.map((q) => [q.agent, q.limit, q.offset || ""]), [["*", "500", ""], ["*", "500", "500"]]);
    assert.deepEqual(page.errors, []);
  });

  test(`${engine}: with one agent there is no such tab`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    // even for a reader who had picked it while there were two
    for (const saved of [undefined, "*"]) for (const width of [1200, 420]) {
      const page = await open(browser, "en", width, fresh(few().filter((s) => s.agent === "claude")), { saved });
      const view = page.locator("#view-sessions");
      assert.deepEqual((await view.locator(".sm-agents .opt").allTextContents()), ["Claude Code2"]);
      assert(await view.locator(".sm-folder").count() > 0);
      assert.equal(await view.locator(".sm-every, .sm-whose").count(), 0);
      assert.deepEqual(page.errors, []);
      await page.context().close();
    }
  });

  test(`${engine}: the tab and its rows in six languages, wide and narrow`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const [lang, name] of [["en", "All"], ["zh", "全部"], ["zh-TW", "全部"], ["ja", "すべて"], ["de", "Alle"], ["ko", "전체"]]) {
      for (const [width, theme] of [[1100, "light"], [780, "light"], [420, "dark"]]) {
        const state = fresh(few());
        const page = await open(browser, lang, width, state, { theme });
        const view = page.locator("#view-sessions");
        const pick = view.locator(".sm-agent-pick"), tab = view.locator(".sm-agents .opt").first();
        await page.waitForLoadState("networkidle");
        if (await pick.isVisible()) {
          assert((await pick.textContent()).startsWith("Claude Code"));
          await pick.click();
          const first = page.locator(".sm-agent-menu .pm-item").first();
          assert.equal(await first.locator(".pm-name").textContent(), name);
          await first.click();
        } else {
          assert.equal(await tab.locator("span").textContent(), name);
          await tab.click();
        }
        await view.locator(".sm-every").waitFor();
        assert.deepEqual(await listed(page), every);
        if (await pick.isVisible()) assert.equal(await pick.textContent(), name + "6");
        assert(await fits(page), `${lang} ${width}: no page overflow`);
        // the icon is on the title's line, and the title has room
        for (const r of await view.locator(".sm-every > .sm-item > .row.sm-sess").evaluateAll((l) => l.map((r) => {
          const w = r.querySelector(".sm-whose").getBoundingClientRect(), n = r.querySelector(".who").getBoundingClientRect(), box = r.getBoundingClientRect();
          return { beside: w.right <= n.left && w.top < n.bottom && w.bottom > n.top, wide: n.width, inside: n.right <= box.right + 1 };
        }))) assert(r.beside && r.inside && r.wide > 150, `${lang} ${width}: ${JSON.stringify(r)}`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.mouse.move(2, 2);
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${theme}-every-agent.png`) });
        }
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    }
  });
}

async function cond(f) {
  for (let i = 0; i < 200; i++) { if (await f()) return; await new Promise((r) => setTimeout(r, 50)); }
  assert.fail("waited 10s: " + f);
}
