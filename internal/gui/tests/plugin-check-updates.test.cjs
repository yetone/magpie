// Run with Node's test runner and Playwright on the module path; see README.md.
// Check for updates on Plugins (the owner: 插件的检查更新按钮还是得做): the
// button asks npm now, says it is checking, and each row then says what it
// found — an update with the version installed and the one on npm, up to
// date, or why it couldn't be checked; Update installs the one found. npm
// not reached says so. The click never scrolls the page. English and
// Chinese; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const COPILOT = "opencode-copilot-auth", ZED = "@magpie-community/opencode-zed-auth", KIRO = "@magpie-community/opencode-kiro-auth";

function server(lang, calls, only) {
  // what npm said within the hour: nothing newer than what's installed
  const installed = [
    { spec: COPILOT, providers: ["GitHub Copilot"], version: "0.0.7", latest: "0.0.7", moved: [] },
    { spec: ZED, providers: ["Zed"], version: "0.1.4", latest: "0.1.4", moved: [] },
    { spec: KIRO, providers: ["Kiro"], version: "0.1.2", latest: "0.1.2", moved: [] },
    { spec: "github:me/opencode-x-auth", package: "opencode-x-auth", providers: ["X"], version: "1.0.0", moved: [] },
  ];
  for (let i = 0; i < 14; i++) installed.push({ spec: "opencode-filler-" + String(i).padStart(2, "0"), providers: ["F"], version: "1.0.0", latest: "1.0.0", moved: [] });
  if (only) installed.splice(0, installed.length, ...installed.filter(only));
  let offline = false, gate = null;
  const state = () => ({ bun: true, bunVersion: "1.3.0", plugins: installed, movable: [] });
  const fn = async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-10-01T00:00:00Z", waiting: installed.filter((e) => e.spec === COPILOT && e.latest !== e.version).map((e) => ({ spec: e.spec, package: e.spec, version: e.version, latest: e.latest })), updated: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins") return json(state());
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/check") {
      calls.push("check");
      if (gate) await gate;
      const at = "2026-10-02T09:30:00Z";
      if (offline) return json({ at, state: state(), plugins: installed.filter((e) => !e.spec.startsWith("github:")).map((e) => ({ spec: e.spec, package: e.spec, version: e.version, status: "unknown", why: "offline", error: "dial tcp: no route to host", auto: false, off: false })) });
      installed[0].latest = "0.0.9";
      const plugins = installed.map((e) => e.spec.startsWith("github:") ? { spec: e.spec, package: e.package, version: e.version, status: "git", auto: false, off: false }
        : e.spec === KIRO ? { spec: e.spec, package: e.spec, version: e.version, status: "unknown", why: "limited", error: "429 Too Many Requests", auto: true, off: false }
        : { spec: e.spec, package: e.spec, version: e.version, latest: e.latest, status: e.latest === e.version ? "current" : "update", auto: e.spec === ZED, off: false });
      return json({ at, state: state(), plugins });
    }
    if (url.pathname === "/api/plugins/upgrade") {
      const body = route.request().postDataJSON();
      calls.push("upgrade " + body.spec);
      installed[0].version = "0.0.9";
      return json(state());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
  fn.offline = () => { offline = true; };
  fn.hold = () => { let open; gate = new Promise((r) => { open = r; }); return () => { gate = null; open(); }; };
  return fn;
}

// The reader's press: at the button's middle, by the mouse. Playwright's own
// click scrolls a button in a held (sticky) bar "into view" first, which no
// reader does and which these tests are about.
async function press(page, b) {
  const r = await b.boundingBox();
  await page.mouse.click(r.x + r.width / 2, r.y + r.height / 2);
}

const L = {
  en: {
    installed: "Installed", check: "Check for updates", checking: "Checking…", update: "Update", out: "v0.0.9 out", outTitle: "v0.0.7 installed, v0.0.9 on npm",
    current: "Up to date", couldnt: "Couldn't check", limited: /too many/, found: /1 plugin has an update · 1 couldn't be checked: npm is turning requests away/,
    updated: "opencode-copilot-auth updated to v0.0.9", offline: /^Couldn't check for updates: npm couldn't be reached — check your connection or proxy$/,
  },
  zh: {
    installed: "已安装", check: "检查更新", checking: "检查中…", update: "更新", out: "v0.0.9 可用", outTitle: "已安装 v0.0.7，npm 上有 v0.0.9",
    current: "已是最新", couldnt: "无法检查", limited: /请求过多/, found: /1 个插件有更新 · 1 个无法检查：npm 暂时拒绝请求/,
    updated: /opencode-copilot-auth/, offline: /^无法检查更新：无法连接 npm，请检查网络或代理$/,
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": plugins check for updates", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const w = L[lang];
        const calls = [];
        const page = await (await browser.newContext({ viewport: { width: 980, height: 560 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const srv = server(lang, calls);
        await page.route("**/*", srv);

        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await view.page().locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).click();
        const row = (spec) => view.locator(".pm-row").filter({ has: page.locator(".name span", { hasText: new RegExp("^" + spec.replace(/[/@-]/g, "\\$&") + "$") }) });
        await row(COPILOT).waitFor();
        // nothing newer known yet: no Update offered
        assert.equal(await row(COPILOT).getByRole("button", { name: w.update, exact: true }).count(), 0);

        // the reader scrolls down, and the button is still there: it is in
        // the bar held over the list, not at its foot (chen on Discord)
        const check = view.locator(".pm-listhead.pm-bar .pm-check");
        const box = await view.boundingBox();
        await page.mouse.move(box.x + box.width / 2, box.y + 60);
        for (let i = 0; i < 80; i++) { await page.mouse.wheel(0, 60); await page.waitForTimeout(15); }
        await page.waitForTimeout(200);
        const top = await view.evaluate((v) => v.scrollTop);
        assert(top > 0, "the view must have scrolled");
        assert.equal((await check.textContent()).trim(), w.check);
        const seen = await check.boundingBox();
        assert(seen.y >= box.y && seen.y + seen.height < box.y + 120, "held at the view's top: " + JSON.stringify([seen, box]));
        await view.locator(".pm-listhead").evaluate((b) => { window.barWas = b; });

        const open = srv.hold();
        await press(page, check);
        await page.waitForFunction((s) => document.querySelector("#view-plugins .pm-listhead.pm-bar .pm-check")?.textContent.trim() === s, w.checking);
        assert.equal(await check.getAttribute("aria-disabled"), "true");
        assert.equal(await check.locator(".spin").count(), 1);
        assert((await check.boundingBox()).width >= seen.width, "never narrower than it was");
        // another press while it asks is no second question
        await press(page, check);
        open();
        await page.waitForFunction((s) => document.querySelector("#view-plugins .pm-listhead.pm-bar .pm-check")?.textContent.trim() === s, w.check);
        assert.equal(await check.locator(".spin").count(), 0);
        assert.equal(await check.getAttribute("aria-disabled"), "false");
        assert(await view.locator(".pm-listhead").evaluate((b) => b === window.barWas), "the bar stays through a check");
        assert.match(await page.locator("#status").textContent(), w.found);
        assert.equal(await view.evaluate((v) => v.scrollTop), top, "the check must not scroll the page");

        // each row says what npm said now
        const out = row(COPILOT).locator(".pm-chip.up");
        assert.equal(await out.textContent(), w.out);
        assert.equal(await out.getAttribute("title"), w.outTitle);
        assert.equal(await row(ZED).locator(".pm-chip.soft").textContent(), w.current);
        const warn = row(KIRO).locator(".pm-chip.warn");
        assert.equal(await warn.textContent(), w.couldnt);
        assert.match(await warn.getAttribute("title"), w.limited);
        assert.equal(await warn.locator(".dot").count(), 1);
        // a git one isn't npm's to check: nothing said of it
        assert.equal(await row("opencode-x-auth").locator(".pm-chip.soft, .pm-chip.warn").count(), 0);
        // the dot on Plugins: someone else's update waits
        await page.waitForFunction(() => document.querySelector('#nav button[data-view="plugins"]')?.classList.contains("has-dot"));

        // Update installs the one found, as before: the reader scrolls back up to it
        for (let i = 0; i < 80; i++) { await page.mouse.wheel(0, -60); await page.waitForTimeout(15); }
        await page.waitForTimeout(200);
        const top2 = await view.evaluate((v) => v.scrollTop);
        await row(COPILOT).getByRole("button", { name: w.update, exact: true }).click();
        await row(COPILOT).locator(".pm-chip.soft", { hasText: w.current }).waitFor();
        assert.deepEqual(calls, ["check", "upgrade " + COPILOT]);
        assert.match(await page.locator("#status").textContent(), w.updated instanceof RegExp ? w.updated : new RegExp(w.updated.replace(/\./g, "\\.")));
        assert.equal(await view.evaluate((v) => v.scrollTop), top2, "updating must not scroll the page");

        // npm not reached: said so, plainly
        for (let i = 0; i < 80; i++) { await page.mouse.wheel(0, 60); await page.waitForTimeout(15); }
        await page.waitForTimeout(200);
        const top3 = await view.evaluate((v) => v.scrollTop);
        srv.offline();
        await press(page, check);
        await page.waitForFunction(() => /npm/.test(document.querySelector("#status")?.textContent || ""));
        assert.match(await page.locator("#status").textContent(), w.offline);
        assert(await page.locator("#status").evaluate((s) => s.classList.contains("err")));
        assert.equal(await view.evaluate((v) => v.scrollTop), top3);
        assert.deepEqual(errors, []);
      });
    }
  });
}

// Where it is (chen on Discord: 检查更新 at the foot had to be scrolled to):
// in the bar over the list, left of Origin and as tall, in every language
// and at a phone's width; with one plugin too, with one from a folder only
// there is nothing to ask.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Check for updates is in the bar over the list, left of Origin", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [1100, 760, 390]) for (const what of ["all", "one", "local"]) {
      if (what !== "all" && lang !== "en" && lang !== "de") continue;
      await t.test(`${lang} ${width}px, ${what}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 700 } });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(6000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], calls = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const srv = server(lang, calls, what === "one" ? (e) => e.spec === COPILOT : what === "local" ? (e) => e.spec === ZED && (e.spec = "file:///Users/me/opencode-zed-auth") : null);
          await page.route("**/*", srv);
          await page.goto("http://magpie.test/?view=plugins");
          const view = page.locator("#view-plugins"), tr = (s) => page.evaluate((s) => t(s), s);
          await page.waitForFunction(() => typeof t === "function");
          await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: await tr("Installed") }).first().click();
          await view.locator(".pm-list .pm-row").first().waitFor();
          const check = view.locator(".pm-check");
          assert.equal(await view.locator(".pm-foot button").count(), 0, "none at the foot");
          if (what === "local") {
            assert.equal(await check.count(), 0, "a folder's plugin has nothing to ask");
            return assert.equal(await view.locator(".pm-listhead").count(), 0);
          }
          assert.equal(await check.count(), 1);
          assert.equal((await check.textContent()).trim(), await tr("Check for updates"));
          const at = () => view.evaluate((v) => {
            const r = (s) => { const n = v.querySelector(".pm-listhead " + s), b = n?.getBoundingClientRect(); return b && { x: b.x, y: b.y, r: b.right, h: b.height }; };
            const list = v.querySelector(".pm-list").getBoundingClientRect();
            return { check: r(".pm-check"), pop: r(".pm-pop"), list: { y: list.y, r: list.right }, over: Math.max(v.scrollWidth - v.clientWidth, document.documentElement.scrollWidth - innerWidth) };
          });
          // the view just opened still comes in: measured once it stands
          let a = await at();
          for (let i = 0; i < 40; i++) {
            await page.waitForTimeout(50);
            const was = JSON.stringify(a);
            a = await at();
            if (JSON.stringify(a) === was) break;
          }
          assert(a.over <= 0, "nothing scrolls sideways: " + a.over);
          assert(a.check.y + a.check.h <= a.list.y, "over the list");
          if (what === "all") {
            assert.equal(a.check.h, a.pop.h, "as tall as Origin");
            if (width > 390) {
              assert.equal(a.check.y, a.pop.y, "on Origin's line");
              assert(Math.abs(a.pop.x - a.check.r - 8) < 0.6, "8px left of it: " + (a.pop.x - a.check.r));
            }
          } else {
            assert.equal(await view.locator(".pm-listhead .pm-pop, .pm-listhead .segs").count(), 0, "one plugin: nothing to narrow or sort");
            assert(Math.abs(a.list.r - a.check.r) <= 3, "at the list's right end: " + (a.list.r - a.check.r));
          }
          if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `check-${engine}-${lang}-${width}-${what}.png`) });
          // asking: nothing beside it moves
          const open = srv.hold();
          await press(page, check);
          await check.locator(".spin").waitFor();
          const b = await at();
          assert.deepEqual([b.pop, b.list, b.check.y, b.check.h], [a.pop, a.list, a.check.y, a.check.h]);
          assert(b.over <= 0, "asking, nothing scrolls sideways: " + b.over);
          if (process.env.SHOTS && what === "all") await page.screenshot({ path: path.join(process.env.SHOTS, `check-${engine}-${lang}-${width}-asking.png`) });
          open();
          await check.locator(".spin").waitFor({ state: "detached" });
          assert.deepEqual(calls, ["check"]);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
