// Run with Node's test runner and Playwright on the module path; see README.md.
// An X user: after installing a plugin from GitHub there seemed no way to
// update it by hand, nor to tell when it was last checked. A plugin's page
// says when its source was last asked (Last checked, among its facts) and
// checks it alone with Check (/api/plugins/check with its spec), saying
// Checking… meanwhile. A look that got no answer says Couldn't check, why
// on its hover, never that it is up to date; an answer clears it. A
// folder has no versions and no Last checked. Every language, wide and
// narrow; the API is faked here.
// gaubeebangeel on X then asked: only GitHub's? A plugin from npm, from
// the community repo's dist branch, or pinned to a version on npm, has the
// same Last checked and Check, and a look npm didn't answer says why in
// npm's words on hover.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const GIT = "github:me/opencode-x-auth", QUIET = "github:me/opencode-y-auth";
const FOLDER = "/Users/me/plugins/opencode-mine";
const NPM = "opencode-npm-auth", DIST = "@magpie-community/opencode-distonly-auth", PINNED = "opencode-pinned-auth@1.0.0", NPMDOWN = "opencode-npmdown-auth";
// what npm (or the dist branch, for DIST) has of each npm one now
const NEWEST = { [NPM]: "1.1.0", [DIST]: "0.1.4", [PINNED]: "1.1.0", [NPMDOWN]: "1.0.0" };
const npmName = (spec) => spec.replace(/(.)@.*$/, "$1");

function server(lang, posted) {
  const earlier = new Date(Date.now() - 3 * 3600e3).toISOString();
  const installed = [
    { spec: GIT, package: "opencode-x-auth", providers: ["X"], version: "1.0.0", commit: "abc1234", head: "abc1234", moved: [], looked: { at: earlier } },
    { spec: QUIET, package: "opencode-y-auth", providers: ["Y"], version: "1.0.0", commit: "abc1234", moved: [],
      looked: { at: earlier, failed: new Date(Date.now() - 600e3).toISOString(), why: "limited", error: "GitHub's rate limit for requests without a token (60 an hour) is used up", limited: { until: "2030-01-02T03:04:00Z" } } },
    { spec: FOLDER, ownName: "Mine", providers: ["Mine"], version: "1.0.0", moved: [] },
    { spec: NPM, ownName: "Npm One", providers: ["N"], version: "1.0.0", moved: [], looked: { at: earlier } },
    { spec: DIST, ownName: "Dist One", providers: ["D"], version: "0.1.3", moved: [], auto: true, looked: { at: earlier } },
    { spec: PINNED, ownName: "Pinned One", providers: ["P"], version: "1.0.0", pinned: true, moved: [], looked: { at: earlier } },
    { spec: NPMDOWN, ownName: "Npm Down", providers: ["M"], version: "1.0.0", moved: [],
      looked: { at: earlier, failed: new Date(Date.now() - 600e3).toISOString(), why: "registry", error: "https://registry.npmjs.org/opencode-npmdown-auth/latest: 500 Internal Server Error" } },
  ];
  const state = () => ({ bun: true, bunVersion: "1.3.0", plugins: installed, movable: [] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: earlier, waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: {} });
    if (url.pathname === "/api/plugins/check") {
      const body = JSON.parse(route.request().postData() || "{}");
      posted.push(body);
      // held a moment, for Checking… to show
      await new Promise((r) => setTimeout(r, 400));
      const at = new Date().toISOString();
      const e = installed.find((x) => x.spec === body.spec);
      if (!e) return route.fulfill({ status: 400, json: { error: "no plugin " + body.spec } });
      e.looked = { at };
      if (NEWEST[e.spec]) {
        // npm's: an update but for NPMDOWN, which answers again
        const latest = NEWEST[e.spec];
        const c = { spec: e.spec, package: npmName(e.spec), version: e.version, latest, status: latest === e.version ? "current" : "update", auto: !!e.auto, off: false };
        return json({ at, plugins: [c], state: state() });
      }
      // GIT's repository has moved on; QUIET answers again, at its commit
      if (e.spec === GIT) e.head = "def5678";
      else e.head = "abc1234";
      const c = { spec: e.spec, package: e.package, version: "1.0.0", commit: "abc1234", head: e.head, status: e.spec === GIT ? "update" : "current", auto: false, off: false };
      return json({ at, plugins: [c], state: state() });
    }
    if (url.pathname === "/api/plugins") return json(state());
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/page") return json({ readme: "# README", updated: earlier });
    if (url.pathname === "/api/plugins/changes") return json({ changes: {} });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname) || url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what the window says, as i18n.js has it: checked word for word, so a key
// renamed in one place and not the other turns this red
const L = {
  en: { npmError: "npm answered with an error: https://registry", installed: "Installed", last: "Last checked", check: "Check", checking: "Checking…", couldnt: "Couldn't check", close: "Close", limit: "GitHub allows 60 requests an hour without a token" },
  zh: { npmError: "npm 返回错误：https://registry", installed: "已安装", last: "上次检查", check: "检查", checking: "检查中…", couldnt: "无法检查", close: "关闭", limit: "GitHub 不带令牌每小时仅允许 60 次请求" },
  "zh-TW": { npmError: "npm 返回錯誤：https://registry", installed: "已安裝", last: "上次檢查", check: "檢查", checking: "檢查中…", couldnt: "無法檢查", close: "關閉", limit: "GitHub" },
  ja: { npmError: "npm がエラーを返しました：https://registry", installed: "インストール済み", last: "最終確認", check: "確認", checking: "確認中…", couldnt: "確認できませんでした", close: "閉じる", limit: "GitHub はトークンなしでは" },
  de: { npmError: "npm meldet einen Fehler: https://registry", installed: "Installiert", last: "Zuletzt geprüft", check: "Prüfen", checking: "Wird geprüft…", couldnt: "Prüfung fehlgeschlagen", close: "Schließen", limit: "GitHub erlaubt ohne Token 60 Anfragen" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's page says when it was last checked, and checks it alone", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.GUI_LANG ? [process.env.GUI_LANG] : Object.keys(L))) for (const width of [980, 420]) {
      await t.test(lang + " " + width, async () => {
        const w = L[lang];
        const where = `${engine} ${lang} ${width}`;
        const posted = [];
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posted));
        await page.goto("http://magpie.test/?view=plugins");
        const view = page.locator("#view-plugins");
        await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: w.installed }).click();
        const row = (n) => view.locator(".pm-row").filter({ has: page.locator(".name span", { hasText: new RegExp("^" + n.replace(/[/@.-]/g, "\\$&") + "$") }) });
        const detail = page.locator(".pm-detail");
        const fact = detail.locator(".pm-fact").filter({ has: page.locator(".k", { hasText: new RegExp("^" + w.last + "$") }) });
        const button = fact.locator("button.pm-recheck");
        const chip = fact.locator(".pm-chip.warn");
        const open = async (n) => {
          await row(n).locator(".name span").first().click();
          await detail.waitFor();
        };
        const close = async () => {
          await detail.getByRole("button", { name: w.close, exact: true }).click();
          await detail.waitFor({ state: "detached" });
        };
        await row("opencode-x-auth").waitFor();

        // answered three hours ago: when, and a Check of its own
        await open("opencode-x-auth");
        await button.waitFor();
        assert.equal((await button.textContent()).trim(), w.check, where);
        assert.equal(await chip.count(), 0, where);
        const was = (await fact.locator(".when").textContent()).trim();
        assert.ok(was && was !== "—", `${where}: ${was}`);
        // it fits the page, wide or narrow
        assert.ok(await fact.evaluate((f) => { const r = f.getBoundingClientRect(), d = f.closest(".pm-detail").getBoundingClientRect(); return r.width > 0 && r.left >= d.left - 0.5 && r.right <= d.right + 0.5; }), `${where}: Last checked fits`);
        await button.click();
        await fact.locator("button.pm-recheck.busy", { hasText: w.checking }).waitFor();
        assert.ok(await button.isDisabled(), `${where}: Check while checking`);
        await fact.locator("button.pm-recheck:not(.busy)").waitFor();
        assert.deepEqual(posted, [{ spec: GIT }], where);
        assert.notEqual((await fact.locator(".when").textContent()).trim(), was, `${where}: Last checked moved`);
        // its repository moved on: the page offers the update
        await close();
        await row("opencode-x-auth").locator(".pm-up").waitFor();

        // GitHub's limit kept the other from being checked: said, why on
        // hover, never up to date
        await open("opencode-y-auth");
        await chip.waitFor();
        assert.equal((await chip.textContent()).trim(), w.couldnt, where);
        // ARTIFACT_DIR keeps Chinese screenshots, wide and narrow
        if (process.env.ARTIFACT_DIR && lang === "zh") await detail.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `last-checked-${engine}-${width}.png`) });
        const why = await chip.getAttribute("title");
        assert.ok(why.includes(w.limit), `${where}: ${why}`);
        await button.click();
        await fact.locator("button.pm-recheck:not(.busy)").waitFor();
        await chip.waitFor({ state: "detached" });
        assert.deepEqual(posted.at(-1), { spec: QUIET }, where);
        await close();

        // npm's, the dist branch's and one pinned on npm: the same Last
        // checked and Check as a git one's, each asking for itself
        for (const [spec, n] of [[NPM, "Npm One"], [DIST, "Dist One"], [PINNED, "Pinned One"]]) {
          await open(n);
          await button.waitFor();
          assert.equal((await button.textContent()).trim(), w.check, `${where} ${n}`);
          assert.equal(await chip.count(), 0, `${where} ${n}`);
          const was = (await fact.locator(".when").textContent()).trim();
          assert.ok(was && was !== "—", `${where} ${n}: ${was}`);
          assert.ok(await fact.evaluate((f) => { const r = f.getBoundingClientRect(), d = f.closest(".pm-detail").getBoundingClientRect(); return r.width > 0 && r.left >= d.left - 0.5 && r.right <= d.right + 0.5; }), `${where} ${n}: Last checked fits`);
          await button.click();
          await fact.locator("button.pm-recheck.busy", { hasText: w.checking }).waitFor();
          await fact.locator("button.pm-recheck:not(.busy)").waitFor();
          assert.deepEqual(posted.at(-1), { spec }, `${where} ${n}`);
          assert.notEqual((await fact.locator(".when").textContent()).trim(), was, `${where} ${n}: Last checked moved`);
          await close();
          // npm has a newer version: the row offers it
          await row(n).locator(".pm-up").waitFor();
        }

        // npm answered the last look with an error: said in npm's words
        // on hover, never up to date, and gone once it answers
        await open("Npm Down");
        await chip.waitFor();
        assert.equal((await chip.textContent()).trim(), w.couldnt, `${where} npm`);
        const npmWhy = await chip.getAttribute("title");
        assert.ok(npmWhy.includes(w.npmError), `${where}: ${npmWhy}`);
        if (process.env.ARTIFACT_DIR && lang === "zh") await detail.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `last-checked-npm-${engine}-${width}.png`) });
        await button.click();
        await fact.locator("button.pm-recheck:not(.busy)").waitFor();
        await chip.waitFor({ state: "detached" });
        assert.deepEqual(posted.at(-1), { spec: NPMDOWN }, where);
        await close();

        // a folder has no versions to check
        await open("Mine");
        await detail.locator(".pm-fact").first().waitFor();
        await page.waitForTimeout(300);
        assert.equal(await fact.count(), 0, `${where}: a folder has no Last checked`);
        await close();
        assert.equal(posted.length, 6, where);
        assert.deepEqual(errors, [], where);
        await context.close();
      });
    }
  });
}
