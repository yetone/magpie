// Run with Node's test runner and Playwright on the module path; see README.md.
// cryingLiu on X: 30 newer Codex sessions and one older Claude Code session
// all say 数据库连接. Searched on the Codex page, Other agents showed
// nothing, while the Claude Code page found its session: the page asked
// /api/sessions/said for every agent's hits, cut at a limit, and only then
// left out the agent shown, so the 30 newer Codex hits took the whole
// limit. The page now asks with not= the agent shown, and the server
// leaves its sessions out before it counts the limit. The fake server here
// answers as the real one does: newest first, ?agent= and ?not= picked
// before ?limit= cuts. Chromium and WebKit, English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const WORDS = "数据库连接";

// the reporter's case: 30 Codex sessions, all newer than the one Claude
// Code session, every one saying the words
const ALL = [];
for (let i = 1; i <= 30; i++) {
  ALL.push({ agent: "codex", id: `x-${i}`, cwd: "/work/app", title: `Codex task ${i}`, start: at(i * 10 + 5), last: at(i * 10), models: [], size: 4096, messages: 6, deletable: true, transcript: true });
}
ALL.push({ agent: "claude", id: "c-1", cwd: "/work/db", title: "Pool settings", start: at(24 * 60 + 5), last: at(24 * 60), models: [], size: 4096, messages: 6, deletable: true, transcript: true });
const hit = { role: "user", kind: "text", before: "the ", match: WORDS, after: " times out" };

function serve(lang, log) {
  const agents = [
    { agent: "codex", count: 30, deletable: true, name: "Codex", icon: "codex" },
    { agent: "claude", count: 1, deletable: true, name: "Claude Code", icon: "claude" },
  ];
  const reads = { asked: true, all: true, found: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const q = url.searchParams;
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/reads") return json(reads);
    if (url.pathname === "/api/sessions/manage") {
      const agent = q.get("agent") || "codex";
      return json({ agents, agent, sessions: ALL.filter((s) => s.agent === agent), terminal: false, trash: [], trashDir: "~/trash", reads });
    }
    if (url.pathname === "/api/sessions/search") {
      const own = q.get("q") === WORDS ? ALL.filter((s) => s.agent === q.get("agent")) : [];
      return json({ hits: own.map((s) => ({ id: s.id, ...hit })), searched: own.length, total: own.length });
    }
    if (url.pathname === "/api/sessions/said") {
      log.said.push(Object.fromEntries(q));
      const limit = Math.min(Math.max(Number(q.get("limit")) || 1, 1), 100);
      const picked = q.get("q") === WORDS ? ALL.filter((s) => (!q.get("agent") || s.agent === q.get("agent")) && (!q.get("not") || s.agent !== q.get("not"))) : [];
      return json({ hits: picked.slice(0, limit).map((s) => ({ ...s, hit })), indexed: ALL.length, total: ALL.length, cut: picked.length > limit || undefined });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const nav = { en: "Sessions", zh: "会话" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Other agents isn't filled by the agent shown`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const context = await browser.newContext({ viewport: { width: 1100, height: 700 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const log = { said: [] };
        await page.route("**/*", serve(lang, log));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#nav").getByRole("button", { name: nav[lang], exact: true }).click();
        const view = page.locator("#view-sessions");
        await view.locator('.row.sm-sess[data-id="x-1"]').waitFor();
        const tr = (k) => page.evaluate((k) => t(k), k);

        // on the Codex page: the older Claude Code session is under
        // Other agents, and the server was asked to leave Codex out
        await view.locator(".sm-filter").fill(WORDS);
        await view.locator(".sm-filter").press("Enter");
        const box = view.locator(".list.sm-else");
        const rows = box.locator(".sm-else-row");
        await rows.first().waitFor();
        assert.equal(await box.locator(".sm-else-head .name").textContent(), await tr("Other agents"));
        assert.deepEqual(await rows.evaluateAll((l) => l.map((r) => r.dataset.agent + ":" + r.dataset.id)), ["claude:c-1"]);
        assert.equal(await rows.first().locator(".sm-hit mark").textContent(), WORDS);
        assert.equal(log.said.at(-1).not, "codex");
        assert.equal(log.said.at(-1).q, WORDS);

        // on the Claude Code page: its own session in its list, and the
        // Codex sessions, the newest first, under Other agents
        await view.locator(".sm-agents .opt").filter({ hasText: "Claude Code" }).click();
        await view.locator('.row.sm-sess[data-id="c-1"] .sm-hit mark').waitFor();
        await box.locator('.sm-else-row[data-agent="codex"]').first().waitFor();
        const ids = await rows.evaluateAll((l) => l.map((r) => r.dataset.agent + ":" + r.dataset.id));
        assert.equal(ids.length, 20);
        assert.deepEqual(ids.slice(0, 2), ["codex:x-1", "codex:x-2"]);
        assert(!ids.includes("claude:c-1"), "the agent shown isn't under Other agents");
        assert.equal(log.said.at(-1).not, "claude");

        // and back on Codex, the Claude Code session again
        await view.locator(".sm-agents .opt").filter({ hasText: "Codex" }).click();
        await box.locator('.sm-else-row[data-agent="claude"]').waitFor();
        assert.deepEqual(await rows.evaluateAll((l) => l.map((r) => r.dataset.agent + ":" + r.dataset.id)), ["claude:c-1"]);
        assert.equal(log.said.at(-1).not, "codex");

        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
