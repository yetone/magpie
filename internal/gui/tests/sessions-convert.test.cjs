// Run with Node's test runner and Playwright on the module path; see README.md.
// A Claude Code session carried on in Codex, and a Codex one in Claude Code
// (0xPlato on X): Continue in offers the other agent, converted only when
// it is picked. Listing posts nothing; picking posts sessions/carry with
// the session's agent and id, to, and open, then copies the command the
// server made, or says it is opening in the session terminal. The details
// say a new session is made, and their copy button converts too. App menu,
// never a <select>; no click moves the page. In every language, Chromium
// and WebKit. An OpenCode session offers Claude Code, Codex, Grok Build, Pi
// and omp, and a Pi session omp's own fork beside the four conversions
// (@Crayon_CN on X); the menu of all five fits a narrow window.
// A Kiro Crew session is only copied, never resumed in place, and a
// folder picker closed without a pick says nothing and copies nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const at = (min) => new Date(Date.now() - min * 60e3).toISOString();
const RESUME = "cd '/work/app' && codex resume 01a17137-db85-7b7d-9a5c-2df13858b071";
const sess = (agent, id, title, min, extra) => ({
  agent, id, cwd: "/work/app", title, start: at(min + 5), last: at(min), models: [], transcript: true,
  resume: `cd '/work/app' && claude --resume ${id}`, path: `~/.claude/projects/-work-app/${id}.jsonl`, size: 4096, messages: 6, files: 1, deletable: true, ...extra,
});

const OC = sess("opencode", "ses_dcdcc590effeKu5CWf3gLQBEW3", "Run a command", 5, {
  resume: "cd '/work/app' && opencode --session ses_dcdcc590effeKu5CWf3gLQBEW3", path: "~/.local/share/opencode/opencode.db#ses_dcdcc590effeKu5CWf3gLQBEW3",
  carry: ["claude", "codex", "grok", "pi", "omp"].map((agent) => ({ agent, convert: true })),
});
const OMP = "cd '/work/app' && omp --resume 01a23333-09fc-7e30-800a-b2111821588c";
const PI = sess("pi", "01a23326-040e-75ca-97f4-b4df48a77a2b", "Run a command please", 5, {
  resume: "cd '/work/app' && pi --session 01a23326-040e-75ca-97f4-b4df48a77a2b", path: "~/.pi/agent/sessions/--work-app--/2026-12-01T19-47-39-151Z_01a23326-040e-75ca-97f4-b4df48a77a2b.jsonl",
  carry: [{ agent: "omp", command: "cd '/work/app' && omp --fork '~/.pi/agent/sessions/--work-app--/2026-12-01T19-47-39-151Z_01a23326-040e-75ca-97f4-b4df48a77a2b.jsonl'" },
    ...["claude", "codex", "opencode", "grok"].map((agent) => ({ agent, convert: true }))],
});

function serve(lang, calls, oc) {
  const store = { claude: [sess("claude", "c-1", "My dog is called Biscuit", 5, { carry: [{ agent: "codex", convert: true }] })] };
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
    if (url.pathname === "/api/sessions/manage" && oc === "crew") {
      const found = [
        { agent: "codex", name: "Codex", icon: "codex" },
        { agent: "claude", name: "Claude Code", icon: "claude" },
        { agent: "pi", name: "Pi", icon: "pi" },
      ];
      return json({
        agents: [{ agent: "kirocrew", count: 1, deletable: false, name: "Kiro Crew", icon: "generic" }],
        agent: "kirocrew", terminal: true, trash: [], trashDir: "~/trash", reads: { asked: true, found },
        sessions: [sess("kirocrew", "crew-1", "Review", 2, {
          resume: "", read_only: true, deletable: false, path: "~/.kiro/crew/sessions/crew-1.jsonl",
          carry: found.map(({ agent }) => ({ agent, convert: true })),
        })],
      });
    }
    if (url.pathname === "/api/sessions/manage" && oc) {
      return json({
        agents: [
          { agent: "claude", count: 0, deletable: true, name: "Claude Code", icon: "claude" },
          { agent: "codex", count: 0, deletable: true, name: "Codex", icon: "codex" },
          { agent: "opencode", count: 1, deletable: true, name: "OpenCode", icon: "opencode" },
          { agent: "grok", count: 0, deletable: true, name: "Grok Build", icon: "grok" },
          { agent: "pi", count: oc === "pi" ? 1 : 0, deletable: true, name: "Pi", icon: "pi" },
          { agent: "omp", count: 0, deletable: true, name: "omp", icon: "omp" },
        ],
        agent: oc === "pi" ? "pi" : "opencode", sessions: [oc === "pi" ? PI : OC], terminal: true, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname === "/api/sessions/manage") {
      return json({
        agents: [
          { agent: "claude", count: 1, deletable: true, name: "Claude Code", icon: "claude" },
          { agent: "codex", count: 0, deletable: true, name: "Codex", icon: "codex" },
        ],
        agent: "claude", sessions: store.claude, terminal: true, trash: [], trashDir: "~/trash",
      });
    }
    if (url.pathname === "/api/sessions/carry") {
      calls.push({ path: "carry", body: route.request().postDataJSON() });
      // the first pick's folder picker is closed, the second gives one
      if (oc === "crew") return json(calls.filter((c) => c.path === "carry").length === 1 ? { canceled: true } : { agent: "codex", id: "01a17137-db85-7b7d-9a5c-2df13858b071", command: RESUME });
      if (oc === "pi") return json({ agent: "codex", id: "01a17137-db85-7b7d-9a5c-2df13858b071", command: RESUME });
      if (oc) return json({ agent: "omp", id: "01a23333-09fc-7e30-800a-b2111821588c", command: OMP });
      return json({ agent: "codex", id: "01a17137-db85-7b7d-9a5c-2df13858b071", command: RESUME });
    }
    if (url.pathname === "/api/copy") {
      calls.push({ path: "copy", body: route.request().postDataJSON() });
      return json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404 }));
  };
}

const KEYS = ["Convert, then copy the command", "Convert, then open in session terminal", "A new {agent} session is made from this conversation",
  "Made a new {agent} session from this one, opening in session terminal", "Made a new {agent} session from this one, and copied the command that opens it"];
const words = {
  en: { nav: "Sessions", line: "Continue in Codex", made: "A new Codex session is made from this conversation", copied: "Made a new Codex session from this one, and copied the command that opens it", opening: "Made a new Codex session from this one, opening in session terminal" },
  zh: { nav: "会话", line: "用 Codex 继续", made: "将从这段对话新建一个 Codex 会话", copied: "已从此会话新建 Codex 会话，并复制了打开它的命令", opening: "已从此会话新建 Codex 会话，正在所选终端中打开" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: Kiro Crew offers copies without in-place resume and honors a canceled folder picker, in a narrow window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 560, height: 600 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const calls = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      await page.route("**/*", serve(lang, calls, "crew"));
      await page.goto("http://magpie.test/?view=providers");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.waitForFunction(() => typeof t === "function" && typeof I18N === "object");
      await page.locator("#nav").getByRole("button", { name: words[lang]?.nav || await tr("Sessions"), exact: true }).click();
      const row = page.locator('.row.sm-sess[data-id="crew-1"]');
      await row.waitFor();
      assert.equal(await row.locator(".sess-resume, .sm-del").count(), 0);
      const carry = row.locator(".sess-carry");
      assert(await carry.isVisible(), "Continue in shows in a narrow window");
      await carry.click();
      const menu = page.locator(".proto-menu.sess-carry-menu");
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Codex", "Codex", "Claude Code", "Claude Code", "Pi", "Pi"]);
      const vw = await page.evaluate(() => [innerWidth, innerHeight]);
      const r = await menu.evaluate((m) => { const r = m.getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; });
      assert(r[0] >= 0 && r[1] >= 0 && r[2] <= vw[0] && r[3] <= vw[1], `the menu is out of the window: ${r} in ${vw}`);
      assert.deepEqual(calls, []);
      await Promise.all([page.waitForResponse("**/api/sessions/carry"), menu.locator(".pm-item").first().click()]);
      // A second pick, answered after the canceled one, copies and says it
      // made a session: once its words show, the first answer has been
      // handled, and only one command was copied.
      await carry.click();
      await menu.waitFor();
      await menu.locator(".pm-item").first().click();
      const copied = words[lang]?.copied || await tr("Made a new {agent} session from this one, and copied the command that opens it", { agent: "Codex" });
      await page.locator("#status", { hasText: copied }).waitFor();
      const carryBody = { agent: "kirocrew", id: "crew-1", to: "codex", open: false };
      assert.deepEqual(calls, [{ path: "carry", body: carryBody }, { path: "carry", body: carryBody }, { path: "copy", body: { text: RESUME } }]);
      assert.deepEqual(errors, []);
    });
  }
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Claude Code session is converted for Codex only when it is picked`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 600 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      const calls = [];
      await page.route("**/*", serve(lang, calls));
      await page.goto("http://magpie.test/?view=providers");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.waitForFunction(() => typeof t === "function" && typeof I18N === "object");
      await page.locator("#nav").getByRole("button", { name: words[lang]?.nav || await tr("Sessions"), exact: true }).click();
      const view = page.locator("#view-sessions");
      const row = view.locator('.row.sm-sess[data-id="c-1"]');
      await row.waitFor();
      // the Sessions page's own words are in once it is shown
      if (lang !== "en") {
        const missing = await page.evaluate(([keys, lang]) => keys.filter((k) => !I18N[lang]?.[k] || I18N[lang][k] === k), [KEYS, lang]);
        assert.deepEqual(missing, [], `every new string has its ${lang}`);
      }
      const w = words[lang] || {
        line: await tr("Continue in {agent}", { agent: "Codex" }), made: await tr(KEYS[2], { agent: "Codex" }),
        copied: await tr(KEYS[4], { agent: "Codex" }), opening: await tr(KEYS[3], { agent: "Codex" }),
      };
      await page.waitForTimeout(200);
      assert.deepEqual(calls.filter((c) => c.path === "carry"), [], "listing converts nothing");
      const top = () => row.evaluate((e) => e.getBoundingClientRect().top);
      const still = async (what, click) => {
        const before = await top();
        await click();
        await page.waitForTimeout(250);
        assert.equal(await top(), before, `${what} moved the page`);
      };
      const wait = async (n) => { for (let i = 0; i < 40 && calls.length < n; i++) await page.waitForTimeout(50); };

      const carry = row.locator(".sess-carry");
      assert.equal(await carry.count(), 1);
      await still("opening Continue in", () => carry.click());
      const menu = page.locator(".proto-menu.sess-carry-menu");
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Codex", "Codex"]);
      assert.deepEqual(await menu.locator(".pm-item .pm-note").allTextContents(), [await tr(KEYS[0]), await tr(KEYS[1])]);
      assert.equal(await menu.locator(".pm-item").first().getAttribute("title"), w.made);
      // actions, nothing ticked: no empty tick column, so each agent's logo
      // starts where the heading's words do
      const [headX, icX] = await menu.evaluate((m) => [m.querySelector(".pm-head"), m.querySelector(".pm-item .ic")].map((e) => e.getBoundingClientRect().left + parseFloat(getComputedStyle(e).paddingLeft)));
      assert(Math.abs(headX - icX) < 1, `the logo lines up with the heading (${icX} vs ${headX})`);
      assert.equal(await page.locator("select").count(), 0, "no native select");
      assert.deepEqual(calls, [], "opening the menu converts nothing");

      // copy: converted, then the server's command copied
      await still("converting and copying", () => menu.locator(".pm-item").nth(0).click());
      await wait(2);
      assert.deepEqual(calls, [
        { path: "carry", body: { agent: "claude", id: "c-1", to: "codex", open: false } },
        { path: "copy", body: { text: RESUME } },
      ]);
      await page.locator("#status", { hasText: w.copied }).waitFor();

      // the session terminal: converted and opened by the server
      calls.length = 0;
      await carry.click();
      await menu.waitFor();
      await still("converting and opening", () => menu.locator(".pm-item").nth(1).click());
      await wait(1);
      assert.deepEqual(calls, [{ path: "carry", body: { agent: "claude", id: "c-1", to: "codex", open: true } }]);
      await page.locator("#status", { hasText: w.opening }).waitFor();

      // the details say a new session is made, and their button converts
      calls.length = 0;
      await still("opening the row", () => row.locator(".who").click());
      const detail = view.locator(".sess-detail");
      await detail.waitFor();
      const line = detail.locator(".sess-line", { has: page.locator(".k", { hasText: w.line }) });
      assert.equal(await line.count(), 1, `the details have ${w.line}`);
      assert((await line.textContent()).includes(w.made));
      assert.deepEqual(calls, [], "opening the details converts nothing");
      await still("the details' copy", () => line.locator("button.copy").click());
      await wait(2);
      assert.deepEqual(calls.map((c) => c.path), ["carry", "copy"]);
      assert.deepEqual(errors, []);
    });
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: an OpenCode session goes on in Claude Code, Codex, Grok Build, Pi or omp, in a narrow window`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 560, height: 600 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      const calls = [];
      await page.route("**/*", serve(lang, calls, true));
      await page.goto("http://magpie.test/?view=sessions");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.waitForFunction(() => typeof t === "function" && typeof I18N === "object");
      const view = page.locator("#view-sessions");
      const row = view.locator(`.row.sm-sess[data-id="${OC.id}"]`);
      if (!(await row.count())) {
        await page.locator("#nav").getByRole("button", { name: words[lang]?.nav || await tr("Sessions"), exact: true }).click();
      }
      await row.waitFor();
      assert.deepEqual(calls, [], "listing converts nothing");
      const carry = row.locator(".sess-carry");
      assert(await carry.isVisible(), "Continue in shows in a narrow window");
      await carry.click();
      const menu = page.locator(".proto-menu.sess-carry-menu");
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Claude Code", "Claude Code", "Codex", "Codex", "Grok Build", "Grok Build", "Pi", "Pi", "omp", "omp"]);
      assert.equal(await menu.locator(".pm-item").nth(8).getAttribute("title"), await tr("A new {agent} session is made from this conversation", { agent: "omp" }));
      // the menu is in the window; an item below its fold is scrolled to
      const vw = await page.evaluate(() => [innerWidth, innerHeight]);
      const inWindow = async (what) => {
        const r = await menu.evaluate((m) => { const r = m.getBoundingClientRect(); return [r.left, r.top, r.right, r.bottom]; });
        assert(r[0] >= 0 && r[1] >= 0 && r[2] <= vw[0] && r[3] <= vw[1], `${what}: the menu is out of the window: ${r} in ${vw}`);
      };
      await inWindow("opened");
      const omp = menu.locator(".pm-item").nth(8);
      await omp.scrollIntoViewIfNeeded();
      await inWindow("scrolled");
      const [m, g] = await Promise.all([menu, omp].map((l) => l.evaluate((e) => { const r = e.getBoundingClientRect(); return [r.top, r.bottom]; })));
      assert(g[0] >= m[0] && g[1] <= m[1] + 1, `omp is in the menu once scrolled to: ${g} in ${m}`);
      assert.equal(await page.locator("select").count(), 0, "no native select");
      assert.deepEqual(calls, [], "opening the menu converts nothing");
      await omp.click();
      for (let i = 0; i < 40 && calls.length < 2; i++) await page.waitForTimeout(50);
      assert.deepEqual(calls, [
        { path: "carry", body: { agent: "opencode", id: OC.id, to: "omp", open: false } },
        { path: "copy", body: { text: OMP } },
      ]);
      await page.locator("#status", { hasText: await tr("Made a new {agent} session from this one, and copied the command that opens it", { agent: "omp" }) }).waitFor();
      assert.deepEqual(errors, []);
    });
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a Pi session forks in omp as it is, or is converted for the other four`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 560, height: 600 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
      const calls = [];
      await page.route("**/*", serve(lang, calls, "pi"));
      await page.goto("http://magpie.test/?view=sessions");
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      await page.waitForFunction(() => typeof t === "function" && typeof I18N === "object");
      const row = page.locator(`#view-sessions .row.sm-sess[data-id="${PI.id}"]`);
      if (!(await row.count())) {
        await page.locator("#nav").getByRole("button", { name: words[lang]?.nav || await tr("Sessions"), exact: true }).click();
      }
      await row.waitFor();
      await row.locator(".sess-carry").click();
      const menu = page.locator(".proto-menu.sess-carry-menu");
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["omp", "omp", "Claude Code", "Claude Code", "Codex", "Codex", "OpenCode", "OpenCode", "Grok Build", "Grok Build"]);
      // omp reads the file as it is: its line is copied, nothing converted
      assert.deepEqual(await menu.locator(".pm-item .pm-note").evaluateAll((n) => n.slice(0, 4).map((e) => e.textContent)),
        [await tr("Copy the command"), await tr("Open in session terminal"), await tr("Convert, then copy the command"), await tr("Convert, then open in session terminal")]);
      assert.equal(await menu.locator(".pm-item").nth(0).getAttribute("title"), PI.carry[0].command);
      await menu.locator(".pm-item").nth(0).click();
      for (let i = 0; i < 40 && calls.length < 1; i++) await page.waitForTimeout(50);
      assert.deepEqual(calls, [{ path: "copy", body: { text: PI.carry[0].command } }]);
      calls.length = 0;
      await row.locator(".sess-carry").click();
      await menu.waitFor();
      await menu.locator(".pm-item").nth(4).click();
      for (let i = 0; i < 40 && calls.length < 2; i++) await page.waitForTimeout(50);
      assert.deepEqual(calls, [
        { path: "carry", body: { agent: "pi", id: PI.id, to: "codex", open: false } },
        { path: "copy", body: { text: RESUME } },
      ]);
      assert.deepEqual(errors, []);
    });
  }
}
