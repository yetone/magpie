// Run with Node's test runner and Playwright on the module path; see README.md.
// A pending git update recovered from disk paints from /api/plugins at once.
// A live head already at the installed commit wins when it arrives: the badge
// and every update control go together. A slow or unanswered git head does
// not hold the update controls, and Update all uses the same entry.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const SPEC = "github:owner/repo";
const HAVE = "fdaa691";
const NEXT = "3b411a5";

function server(state) {
  const installed = [{ spec: SPEC, package: "magpie-example", version: "1.0.0", commit: HAVE, head: state.initialHead, providers: [] }];
  const market = () => ({ listings: [], state: { bun: true, bunVersion: "1.3.0", plugins: installed } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:false};' });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-11-30T03:18:11Z", waiting: state.waiting, updated: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") {
      const m = market();
      return json(url.pathname === "/api/plugins" ? m.state : url.pathname === "/api/plugins/listings" ? { listings: m.listings } : m);
    }
    if (url.pathname === "/api/plugins/git") {
      state.gitAsks++;
      if (state.gitGate) await state.gitGate;
      if (state.liveHead) {
        state.waiting = [];
        installed[0].head = state.liveHead;
        return json({ heads: { [SPEC]: state.liveHead } });
      }
      return json({ heads: {} });
    }
    if (url.pathname === "/api/plugins/upgrade" || url.pathname === "/api/plugins/update") {
      state.updates.push({ path: url.pathname, body: route.request().postDataJSON() });
      state.waiting = [];
      installed[0].commit = NEXT;
      installed[0].head = NEXT;
      return json({});
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const pending = () => [{ spec: SPEC, package: "magpie-example", version: HAVE, latest: NEXT, git: true }];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a pending git update follows the repository head", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    await t.test("local waiting paints, then a slow live head caught up", async () => {
      let releaseGit;
      const state = { waiting: pending(), gitAsks: 0, updates: [], initialHead: NEXT, liveHead: HAVE, gitGate: new Promise((resolve) => { releaseGit = resolve; }) };
      const page = await (await browser.newContext({ viewport: { width: 1024, height: 820 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(state));

      await page.goto("http://magpie.test/?view=providers");
      const nav = page.locator('#nav button[data-view="plugins"]');
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));
      const asked = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/plugins/git");
      await nav.click();
      await asked;

      const view = page.locator("#view-plugins");
      const bar = view.locator(".pm-updates");
      await bar.waitFor();
      assert.ok(await nav.evaluate((b) => b.classList.contains("has-dot")));

      const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/plugins/git");
      releaseGit();
      await answered;
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));

      assert.equal(state.gitAsks, 1);
      assert.equal(await view.locator(".pm-updates").count(), 0);
      assert.equal(await view.locator(".pm-row button.pm-up").count(), 0);
      assert.deepEqual(errors, []);
    });

    await t.test("an unanswered git head keeps the pending update and Update all", async () => {
      const state = { waiting: pending(), gitAsks: 0, updates: [], initialHead: NEXT, liveHead: "" };
      const page = await (await browser.newContext({ viewport: { width: 1024, height: 820 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(state));

      await page.goto("http://magpie.test/?view=providers");
      const nav = page.locator('#nav button[data-view="plugins"]');
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));
      const asked = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/plugins/git");
      await nav.click();
      await asked;

      const view = page.locator("#view-plugins");
      const bar = view.locator(".pm-updates");
      const row = view.locator(".pm-row").first();
      await bar.waitFor();
      await row.locator(".pm-chip.up").waitFor();
      assert.equal(await row.locator("button.pm-up").count(), 1);
      const askedUpdate = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/plugins/update");
      await bar.locator("button.pm-up").click();
      await askedUpdate;
      assert.deepEqual(state.updates, [{ path: "/api/plugins/update", body: {} }]);
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));
      assert.equal(await bar.count(), 0);
      assert.deepEqual(errors, []);
    });
  });
}
