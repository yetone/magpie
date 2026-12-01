// Run with Node's test runner and Playwright on the module path; see README.md.
// shangyuan0818 on X: after a Codex conversation's row showed it whole, the
// Sessions page still counted each of its subagents as a session: the
// agent picker, each folder's count, and the bar and dialog that pick and
// delete them; Usage › Sessions listed and counted them too. Every count is
// of conversations, as Claude Code's are: a subagent that is a session of
// its own (role "subagent", parent_session) is part of the conversation
// over it, at any depth. One whose conversation isn't shown stays a
// session of its own, and a chain that loops is counted once a thread. In
// every language, Chromium and WebKit, at 1100px and 420px; no backend,
// the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const at = (min) => new Date(now - min * 60e3).toISOString();
const sess = (id, title, min, extra) => ({
  agent: "codex", name: "Codex", icon: "codex", id, cwd: "/work/app", title, start: at(min + 5), last: at(min), resume: `codex resume ${id}`,
  path: `/x/${id}.jsonl`, size: 4096, messages: 6, files: 1, deletable: true, transcript: true,
  input: 1000, output: 100, cache_read: 0, cache_write: 0, cost: 1, unpriced: 0,
  models: [{ model: "gpt-5.4", input: 1000, output: 100, cache_read: 0, cache_write: 0, cost: 1, priced: true }], ...extra,
});
const sub = (id, parent, min) => sess(id, "Port " + id, min, { role: "subagent", parent_session: parent });
// x-1 started x-2 and x-4, x-2 started x-3; y-1 is a conversation alone;
// l-1 and l-2 name each other, a chain that loops
const CODEX = [
  sess("x-1", "Lead the port", 5, { role: "main", whole: { input: 4000, output: 400, cache_read: 0, cache_write: 0, cost: 4, unpriced: 0, models: [], subagents: 3 } }),
  sub("x-2", "x-1", 6), sub("x-3", "x-2", 7), sub("x-4", "x-1", 8),
  sess("y-1", "Another talk", 9, {}),
];
const LOOP = [sub("l-1", "l-2", 10), sub("l-2", "l-1", 11)];
// the server counts conversations (sessions.agentCounts)
const COUNT = 2;

const iso = (d) => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const today = iso(new Date(now));
const STATS = {
  from: today, to: today, agents: { codex: "Codex" },
  days: [{ date: today, usage: [{ agent: "codex", cwd: "/work/app", model: "gpt-5.4", input: 5000, output: 500, cache_read: 0, cache_write: 0, cost: 5, priced: true }], active: [] }],
};
const OVERVIEW = {
  count: COUNT, median: 1100, p90: 4400, days: [COUNT], top: { tokens: [], cost: [], active: [] }, messages: [12], output: [0],
  shape: ["messages", "minutes", "autonomy"].reduce((a, k) => ({ ...a, [k]: { edges: [1, 6, 16, 31, 61, 121], counts: [COUNT], total: COUNT } }), {}),
  tools: { calls: 0, sessions: 0, top: [], categories: [], weeks: [] }, skills: { calls: 0, count: 0, top: [] },
};

function serve(lang, list) {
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
    if (url.pathname === "/api/sessions") return json({ sessions: list, dirs: ["/test/sessions"] });
    if (url.pathname === "/api/sessions/stats") return json({ ...STATS, keys: list.map((s) => "codex:" + s.id) });
    if (url.pathname === "/api/sessions/overview") return json(OVERVIEW);
    if (url.pathname === "/api/sessions/manage") {
      return json({
        agents: [{ agent: "codex", count: COUNT, deletable: true, name: "Codex", icon: "codex" }],
        agent: "codex", sessions: list, terminal: false, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

async function open(engine, lang, width, t, list, init) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${t.name.split(":")[1].trim().split(" ")[0]}-conversations.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
  await page.addInitScript(init);
  await page.route("**/*", serve(lang, list));
  const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
  return { page, errors, tr, wide };
}

const text = async (l) => (await l.textContent()).trim();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: Sessions counts a Codex conversation with its subagents once`, async (t) => {
        const { page, errors, tr, wide } = await open(engine, lang, width, t, CODEX, () => localStorage.setItem("magpie.sessionsAgent", "codex"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#nav button[data-view="sessions"]').click();
        const view = page.locator("#view-sessions");
        await view.locator('.row.sm-sess[data-id="x-1"]').waitFor();
        const two = await tr("{n} sessions", { n: 2 });
        assert.equal(await text(view.locator(".sm-agent-pick em")), String(COUNT), "the agent's count is the server's, of conversations");
        assert.equal(await text(view.locator(".sm-folder .sm-when .note")), two, "the folder counts its conversations");
        assert(await wide(), "the page doesn't scroll sideways");

        await view.locator(".sm-select").click();
        const n = view.locator(".sm-bar .sm-count");
        await n.waitFor();
        assert.equal(await text(n), two, "the bar counts the conversations shown");
        await view.locator(".sm-folder-check").check();
        await page.waitForFunction(() => document.querySelector("#view-sessions .sm-bar .sm-count")?.textContent.trim() !== "" && document.querySelectorAll("#view-sessions .sm-bar .sm-delete:not([disabled])").length === 1);
        assert.equal(await text(n), await tr("{n} selected", { n: 2 }), "picking the folder picks two conversations");
        await view.locator(".sm-bar .sm-delete").click();
        const ask = page.locator(".sm-ask");
        await ask.waitFor();
        const folder = await text(view.locator(".sm-folder .name"));
        assert.equal(await text(ask.locator(".ehead b")), await tr("Delete all {n} sessions in {folder}?", { n: 2, folder }), "the dialog says two conversations");
        assert.deepEqual(await ask.locator("li").allTextContents(), ["Lead the port", "Another talk"], "and names them");
        assert(await wide(), "the page doesn't scroll sideways");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: Sessions counts a chain of subagents that loops a thread each`, async (t) => {
        const { page, errors, tr } = await open(engine, lang, width, t, LOOP, () => localStorage.setItem("magpie.sessionsAgent", "codex"));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('#nav button[data-view="sessions"]').click();
        const view = page.locator("#view-sessions");
        await view.locator(".sm-folder .sm-when .note").waitFor();
        assert.equal(await text(view.locator(".sm-folder .sm-when .note")), await tr("{n} sessions", { n: 2 }));
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: Usage lists and counts conversations, a subagent in its row`, async (t) => {
        const { page, errors, tr, wide } = await open(engine, lang, width, t, CODEX, () => {
          localStorage.setItem("magpie.usageTab", "sessions");
          localStorage.setItem("magpie.sessRange", "all");
        });
        await page.goto("http://magpie.test/?view=usage");
        await page.locator("#sessGrid:not([hidden])").waitFor();
        await page.waitForFunction(() => !document.querySelector("#sessStats .kpi.stale") && document.querySelectorAll("#sessList .row.sess").length > 0);
        const rows = await page.locator("#sessList .row.sess").count();
        assert.equal(rows, 2, "a row a conversation");
        assert.equal(await page.locator("#sessList .row.sess", { hasText: "Port x-" }).count(), 0, "no subagent row");
        const two = await tr("{n} sessions", { n: 2 });
        assert(await page.locator("#view-usage", { hasText: two }).count(), `the list's note says ${two}`);

        // a search that finds a subagent alone shows it
        await page.locator("#sessQ").fill("Port x-3");
        await page.waitForFunction(() => document.querySelectorAll("#sessList .row.sess").length === 1);
        assert.equal(await page.locator("#sessList .row.sess", { hasText: "Port x-3" }).count(), 1);
        assert(await wide(), "the page doesn't scroll sideways");
        assert.deepEqual(errors, []);
      });
    }
  }
}
