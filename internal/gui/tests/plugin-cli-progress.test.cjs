// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's sign-in that installs its CLI first says how far the download
// is. OpenCode is 113 MB, and "Installing OpenCode…" over a spinner alone
// read as stuck in magpie's Docker image (tmr11235 on X). The sign-in's
// installDone and installTotal show as "50 MB of 113 MB downloaded" under
// it, moving as they do, "50 MB downloaded" when the size isn't known, and
// nothing before a byte is in. Every language, Chromium and WebKit, at
// 900 and 420 wide; the API is faked here. `MAGPIE_ASSETS` selects older
// assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");

const plugin = { id: "fakeco", pid: "fakeco", name: "FakeCo", icon: "generic", spec: "opencode-fakeco-auth", signedIn: false, models: 3,
  methods: [{ type: "oauth", label: "Sign in with Google" }, { type: "api", label: "API key" }] };

// st is what /api/signin/p1 answers now; the test moves it on
function server(lang, st) {
  const payload = () => ({ providers: [{ id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [plugin] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(payload());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugin-signin/prompt") return json({ prompt: null, inputs: {} });
    if (url.pathname === "/api/plugin-signin") return json({ id: "p1", agent: "fakeco", state: "installing", installing: "OpenCode" });
    if (url.pathname === "/api/signin/p1") return json(st.now);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const said = {
  en: ["50 MB of 113 MB downloaded", "100 MB of 113 MB downloaded", "50 MB downloaded"],
  zh: ["已下载 50 MB / 113 MB", "已下载 100 MB / 113 MB", "已下载 50 MB"],
  "zh-TW": ["已下載 50 MB / 113 MB", "已下載 100 MB / 113 MB", "已下載 50 MB"],
  ja: ["50 MB / 113 MB をダウンロード済み", "100 MB / 113 MB をダウンロード済み", "50 MB をダウンロード済み"],
  de: ["50 MB von 113 MB heruntergeladen", "100 MB von 113 MB heruntergeladen", "50 MB heruntergeladen"],
  ko: ["113 MB 중 50 MB 다운로드됨", "113 MB 중 100 MB 다운로드됨", "50 MB 다운로드됨"],
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(said);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420];
const installing = (more) => ({ id: "p1", agent: "fakeco", state: "installing", installing: "OpenCode", ...more });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's sign-in says how far its CLI's download is", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of widths) {
      for (const lang of langs) {
        await t.test(`${width} ${lang}`, async () => {
          const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(15000); // a busy machine takes seconds over a click
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const st = { now: installing() };
          await page.route("**/*", server(lang, st));
          await page.goto("http://magpie.test/?view=providers");
          // the first draw waits on the page's first reads: a load's room, not a click's (#4470)
          await openAdd(page, { timeout: 60000 });
          const sheet = page.locator("#addSheet");
          await sheet.locator('.tile[data-pick="FakeCo"]').click();
          const box = sheet.locator(".signing");
          await box.locator("button", { hasText: "Sign in with Google" }).press("Enter");
          const got = box.locator(".cli-got");
          await box.locator(".spinner").waitFor();
          // nothing in yet: no line
          await page.waitForTimeout(1000);
          assert.equal(await got.count(), 0, "no line before a byte is in");

          st.now = installing({ installDone: 50_000_000, installTotal: 113_215_689 });
          await got.filter({ hasText: said[lang][0] }).waitFor();
          st.now = installing({ installDone: 100_000_000, installTotal: 113_215_689 });
          await got.filter({ hasText: said[lang][1] }).waitFor();
          assert.equal(await got.count(), 1, "one line");
          // it sits in the sheet's words, inside the sheet at this width
          const fits = await got.evaluate((e) => {
            const s = e.closest(".signing").getBoundingClientRect(), r = e.getBoundingClientRect();
            return !!e.closest(".tt") && r.left >= s.left - 0.5 && r.right <= s.right + 0.5 && e.scrollWidth <= e.clientWidth + 1;
          });
          assert.equal(fits, true, `the line fits at ${width}`);

          // a server that doesn't say the size
          st.now = installing({ installDone: 50_000_000 });
          await got.filter({ hasText: said[lang][2] }).waitFor();
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
