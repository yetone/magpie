// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin turned off is left at its version: Update all skips it, so the
// banner on Installed neither names nor counts it (swang20201 on X: "the
// plugins that are turned off shouldn't be updated automatically"; four
// turned off, npm's Gemini MCP Bridge at 1.3.5 with 1.3.8 out, and the
// banner offered it with "Update all (1)"). With updates out for ones that
// are off only there is no banner; their rows still say what is out, and
// what it changed. With one that is on behind too, the banner names that
// one alone, and after Update all the ones off still say theirs, a git
// one's "New commits" as well, before its repository is asked again.
// Switched on, one is in the banner again. The API is faked and no request
// leaves the page. Every language, both engines, 980px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const ON = "@magpie-community/opencode-zed-auth", BRIDGE = "gemini-mcp-bridge";
const ARMOR = "github:hg552/magpie-armor", MUSE = "github:owner/magpie-muse-web", TXHY = "github:owner/opencode-txhy-translate-auth";
// the commit each repository is at: armor's has moved on, as in the report
const HEADS = { [ARMOR]: "77aa001", [MUSE]: "1111111", [TXHY]: "2222222" };

const fixture = () => ({
  newest: { [ON]: "0.1.4", [BRIDGE]: "1.3.8" },
  updates: [], gitGate: null, fetched: [],
  list: [
    { spec: ON, ownName: "Zed", providers: [], version: "0.1.4", moved: [] },
    { spec: ARMOR, ownName: "@hg552/magpie-armor", providers: [], version: "0.3.37", commit: "5981e05", moved: [], off: true },
    { spec: BRIDGE, ownName: "Gemini MCP Bridge", providers: [], version: "1.3.5", moved: [], off: true },
    { spec: MUSE, ownName: "magpie-muse-web", providers: [], version: "0.1.0", commit: "1111111", moved: [], off: true },
    { spec: TXHY, ownName: "opencode-txhy-translate-auth", providers: [], version: "0.2.0", commit: "2222222", moved: [], off: true },
  ],
});

function server(lang, st) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.4.2", plugins: st.list, picker: false, movable: [] });
    if (url.pathname === "/api/plugins/updates") return json({ checked: "2026-12-23T00:00:00Z", waiting: [], updated: [] });
    if (url.pathname === "/api/plugins/npm") return json({ npm: Object.fromEntries(Object.entries(st.newest).map(([p, version]) => [p, { version }])) });
    if (url.pathname === "/api/plugins/git") {
      if (st.gitGate) await st.gitGate;
      return json({ heads: HEADS });
    }
    if (url.pathname === "/api/plugins/changes") return json({ changes: { [BRIDGE]: [{ version: "1.3.8", date: "2026-12-20", text: "the bridge's newest" }] } });
    if (url.pathname === "/api/plugins/off") {
      const { spec, off } = route.request().postDataJSON();
      for (const e of st.list) if (e.spec === spec) e.off = off;
      return json({});
    }
    if (url.pathname === "/api/plugins/update") {
      // as plugin.Update does: the ones that are on
      st.updates.push(route.request().postDataJSON());
      for (const e of st.list) if (!e.off && st.newest[e.spec]) e.version = st.newest[e.spec];
      return json({});
    }
    if (url.pathname === "/api/plugins/listings") return json({ listings: [] });
    if (url.pathname === "/api/plugins/github") return json({ repos: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test" || !/^\/[\w./-]*$/.test(url.pathname)) { st.fetched.push(url.href); return route.fulfill({ status: 404, body: "" }); }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// what the page says: the banner of one plugin and of two, its button, and
// the two chips on a row
const W = {
  en: { one: (n) => `A newer version of ${n} is out`, two: (a, b) => `Newer versions of 2 plugins are out: ${a}, ${b}`, all: (n) => `Update all (${n})`, out: "v1.3.8 out", commits: "New commits" },
  zh: { one: (n) => `${n} 有新版本`, two: (a, b) => `2 个插件有新版本：${a}、${b}`, all: (n) => `全部更新（${n}）`, out: "v1.3.8 可用", commits: "有新提交" },
  "zh-TW": { one: (n) => `${n} 有新版本`, two: (a, b) => `2 個外掛有新版本：${a}、${b}`, all: (n) => `全部更新（${n}）`, out: "v1.3.8 可用", commits: "有新提交" },
  ja: { one: (n) => `${n} の新しいバージョンがあります`, two: (a, b) => `2 個のプラグインに新しいバージョンがあります：${a}、${b}`, all: (n) => `すべてアップデート（${n}）`, out: "v1.3.8 公開", commits: "新しいコミット" },
  de: { one: (n) => `Eine neue Version von ${n} ist da`, two: (a, b) => `Neue Versionen von 2 Erweiterungen sind da: ${a}, ${b}`, all: (n) => `Alle aktualisieren (${n})`, out: "v1.3.8 verfügbar", commits: "Neue Commits" },
  ko: { one: (n) => `${n} 새 버전이 나왔어요`, two: (a, b) => `플러그인 2개의 새 버전이 나왔어요: ${a}, ${b}`, all: (n) => `모두 업데이트 (${n})`, out: "v1.3.8 출시", commits: "새 커밋" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin turned off is not in the update banner", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(W)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}px`, async () => {
        const w = W[lang], st = fixture();
        const ctx = await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" });
        // the ones turned off in sight, as in the report's screenshot
        await ctx.addInitScript(() => localStorage.setItem("magpie.offPluginsOpen", "1"));
        const page = await ctx.newPage();
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/due to access control checks/.test(e.message)) errors.push(e.message); }); // a reload in WebKit can cut off a fetch (#1350)
        await page.route("**/*", server(lang, st));
        const view = page.locator("#view-plugins"), bar = view.locator(".pm-updates");
        const row = (spec) => view.locator(`.pm-row[data-spec="${spec}"]`);
        const chips = (spec) => row(spec).locator(".pm-chip.up").allTextContents();
        const tr = (s) => page.evaluate((s) => t(s), s);
        const installed = async () => {
          await view.locator(".lib-tabs").waitFor({ state: "attached" });
          // the tabs are in the sidebar's list on some widths
          await page.locator(":is(.lib-tabs .opt, .nav-s):visible", { hasText: await tr("Installed") }).first().click();
          // npm and the repositories have answered: the rows say so
          await row(BRIDGE).locator(".pm-chip.up").waitFor();
          await row(ARMOR).locator(".pm-chip.up").waitFor();
        };
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-off-update-${name}.png`) });
        };
        const says = async (text, n) => {
          await page.waitForFunction((s) => document.querySelector("#view-plugins .pm-updates .grow")?.textContent === s, text)
            .catch(async () => assert.deepEqual(await bar.locator(".grow").allTextContents(), [text]));
          assert.equal(await bar.locator(".pm-up").textContent(), w.all(n));
        };
        try {
          // the report: updates out for two that are off, nothing else
          await page.goto("http://magpie.test/?view=plugins");
          await installed();
          assert.equal((await view.locator(".pm-offhead .note").textContent()).trim(), "4");
          // its row keeps What's new, asked for with no banner to ask it;
          // drawn once the page has what changed, so the banner would be too
          await row(BRIDGE).locator(".pm-chgs").waitFor();
          assert.deepEqual(await chips(BRIDGE), [w.out]);
          assert.deepEqual(await chips(ARMOR), [w.commits]);
          assert.deepEqual(await chips(MUSE), []);
          assert.deepEqual(await chips(TXHY), []);
          await shot("none");
          assert.deepEqual(await bar.allTextContents(), [], "no banner for plugins that are off");
          assert.equal(await page.locator('#nav button[data-view="plugins"].has-dot').count(), 0, "no dot either");

          // one that is on is behind too: it alone is named and counted
          st.newest[ON] = "0.1.5";
          await page.reload();
          await installed();
          await row(ON).locator(".pm-chip.up").waitFor();
          await says(w.one("Zed"), 1);
          await shot("one");

          // Update all; the repositories aren't answering this time
          let answer;
          st.gitGate = new Promise((r) => { answer = r; });
          await bar.locator(".pm-up").click();
          await bar.waitFor({ state: "detached" });
          await row(ON).locator(".pm-ver", { hasText: "v0.1.5" }).waitFor();
          assert.deepEqual(st.updates, [{}]);
          assert.deepEqual(await chips(ON), []);
          assert.deepEqual(await chips(BRIDGE), [w.out], "the npm one off is still behind");
          assert.deepEqual(await chips(ARMOR), [w.commits], "and so is the git one");
          answer();
          st.gitGate = null;

          // switched on, each is in the banner again
          const switchOn = async (spec) => row(spec).locator(".val button", { hasText: new RegExp("^" + await tr("Switch on") + "$") }).click();
          await switchOn(BRIDGE);
          await says(w.one("Gemini MCP Bridge"), 1);
          await switchOn(ARMOR);
          await says(w.two("@hg552/magpie-armor", "Gemini MCP Bridge"), 2);

          const overflow = await page.evaluate(() => {
            const v = document.querySelector("#view-plugins");
            return [v.scrollWidth - v.clientWidth, document.documentElement.scrollWidth - innerWidth].map((x) => Math.max(0, x));
          });
          assert.deepEqual(overflow, [0, 0], "nothing wider than the page");
          assert.deepEqual(errors, []);
          assert.deepEqual(st.fetched, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
