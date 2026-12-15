// Run with Node's test runner and Playwright on the module path; see README.md.
// A Claude Code session goes on between plain claude and claude-magpie,
// both ways (baranwang on X). One run in plain claude offers
// claude-magpie; one whose last turn went through magpie resumes in
// claude-magpie and offers plain claude. Each is named by the command
// that starts it, under Claude Code's logo, so the two are told apart;
// picking copies the server's line, or asks the server to open it in the
// session terminal by the carry's agent, nothing converted. Every
// language, Chromium and WebKit, in a narrow window; app menu, never a
// <select>.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const PLAIN_ID = "0b5a7b2e-1c4d-4f7e-9a3b-2d1e5f6a7b8c";
const MAGPIE_ID = "7d3c2b1a-9e8f-4a6b-8c5d-1e2f3a4b5c6d";
const line = (run, id) => `cd '/work/app' && ${run} --resume ${id}`;
const sess = (id, title, min, resume, carry) => ({
  agent: "claude", id, cwd: "/work/app", title, start: at(min + 5), last: at(min), models: [], transcript: true,
  resume, carry, path: `~/.claude/projects/-work-app/${id}.jsonl`, size: 4096, messages: 6, files: 1, deletable: true,
});
const PLAIN = sess(PLAIN_ID, "Started in plain claude", 5, line("claude", PLAIN_ID),
  [{ agent: "claude-magpie", command: line("claude-magpie", PLAIN_ID) }, { agent: "codex", convert: true }]);
const MAGPIE = sess(MAGPIE_ID, "Last turn through magpie", 10, line("claude-magpie", MAGPIE_ID),
  [{ agent: "claude", command: line("claude", MAGPIE_ID) }, { agent: "codex", convert: true }]);

function serve(lang, calls) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions/manage") {
      return json({
        agents: [
          { agent: "claude", count: 2, deletable: true, name: "Claude Code", icon: "claude" },
          { agent: "codex", count: 0, deletable: true, name: "Codex", icon: "codex" },
        ],
        agent: "claude", sessions: [PLAIN, MAGPIE], terminal: true, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname === "/api/sessions/terminal" || url.pathname === "/api/sessions/carry" || url.pathname === "/api/copy") {
      calls.push({ path: url.pathname.slice(5), body: route.request().postDataJSON() });
      return url.pathname === "/api/sessions/terminal" ? route.fulfill({ status: 204 }) : json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404 }));
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Claude Code session goes on between plain claude and claude-magpie`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 560, height: 640 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      const calls = [];
      await page.route("**/*", serve(lang, calls));
      await page.goto("http://magpie.test/?view=sessions");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.waitForFunction(() => typeof t === "function" && typeof I18N === "object");
      const view = page.locator("#view-sessions");
      const rowOf = (s) => view.locator(`.row.sm-sess[data-id="${s.id}"]`);
      if (!(await rowOf(PLAIN).count())) {
        await page.locator("#nav").getByRole("button", { name: await tr("Sessions"), exact: true }).click();
      }
      const menu = page.locator(".proto-menu.sess-carry-menu");
      const wait = async (n) => { for (let i = 0; i < 40 && calls.length < n; i++) await page.waitForTimeout(50); };
      const vw = await page.evaluate(() => [innerWidth, innerHeight]);
      for (const [s, to] of [[PLAIN, "claude-magpie"], [MAGPIE, "claude"]]) {
        const row = rowOf(s);
        await row.waitFor();
        const carry = row.locator(".sess-carry");
        assert(await carry.isVisible(), `Continue in shows in a narrow window (${to})`);
        await carry.click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [to, to, "Codex", "Codex"]);
        assert.deepEqual(await menu.locator(".pm-item .pm-note").evaluateAll((n) => n.slice(0, 2).map((e) => e.textContent)),
          [await tr("Copy the command"), await tr("Open in session terminal")]);
        assert.equal(await menu.locator(".pm-item").first().getAttribute("title"), s.carry[0].command);
        // under Claude Code's logo, as the Codex item is under Codex's
        const logos = await menu.locator(".pm-item").evaluateAll((items) => items.map((b) => b.querySelector(".ic, svg, img") ? 1 : 0));
        assert.deepEqual(logos, [1, 1, 1, 1], `each item has its logo: ${logos}`);
        const r = await menu.evaluate((m) => { const r = m.getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; });
        assert(r[0] >= 0 && r[2] <= vw[0], `the menu is in the window: ${r} in ${vw}`);
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.deepEqual(calls, [], "opening the menu does nothing");
        // copy: the server's line, nothing converted
        await menu.locator(".pm-item").nth(0).click();
        await wait(1);
        assert.deepEqual(calls, [{ path: "copy", body: { text: s.carry[0].command } }]);
        // the session terminal: the server opens the carry's own line
        calls.length = 0;
        await carry.click();
        await menu.waitFor();
        await menu.locator(".pm-item").nth(1).click();
        await wait(1);
        assert.deepEqual(calls, [{ path: "sessions/terminal", body: { agent: "claude", id: s.id, in: to } }]);
        await page.locator("#status", { hasText: await tr("Opening in session terminal") }).waitFor();
        calls.length = 0;
        // the details: Resume is the side it is on, and the other is a line to copy
        await row.locator(".who").click();
        const detail = row.locator("xpath=..").locator(".sess-detail");
        await detail.waitFor();
        const k = await tr("Continue in {agent}", { agent: to });
        const other = detail.locator(".sess-line", { has: page.locator(".k", { hasText: k }) });
        assert.equal(await other.count(), 1, `the details have ${k}`);
        assert.equal(await other.locator("code").textContent(), s.carry[0].command);
        assert((await detail.textContent()).includes(s.resume), "Resume is the side it is on");
        await other.locator("button.copy").click();
        await wait(1);
        assert.deepEqual(calls, [{ path: "copy", body: { text: s.carry[0].command } }]);
        calls.length = 0;
        await row.locator(".who").click();
      }
      assert.deepEqual(errors, []);
    });
  }
}
