// Run with Node's test runner and Playwright on the module path; see README.md.
// Download Claude Code automatically in Claude's sign-in (Alex on Discord):
// a user with no Claude subscription yet never sees the Claude editor's
// switch, and the sign-in the Add sheet's Claude starts is where magpie
// downloads Claude Code. Its sheet has the same switch, one row under the
// proxy, with no line of its own: on unless the user turned it off,
// unticking posts settings/claude-code-download off at once and the sheet
// stays open, ticking posts it on. Off, "Sign in anyway" fails with
// magpie's "install Claude Code first" and the sheet says so, not waiting.
// Every language, Chromium and WebKit, at 900 and 420 wide;
// `MAGPIE_ASSETS` selects older assets to see it fail, `BROWSER`, `LANGS`
// and `WIDTHS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
// provider.startClaudeSignIn's words with the download off (claudecode.Hint)
const refused = "install Claude Code first, the `claude` command line (the Claude desktop app is not it): magpie signs in to Claude through it; install it with `curl -fsSL https://claude.ai/install.sh | bash`";

function serve(lang, posts) {
  let prefs = { lang, theme: "light" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: prefs });
    if (url.pathname === "/api/settings") return json(prefs);
    if (url.pathname === "/api/settings/claude-code-download") {
      const body = route.request().postDataJSON();
      posts.push(["download", body]);
      prefs = { ...prefs, claudeCodeNoDownload: !body.on || undefined };
      return json(prefs);
    }
    // no Claude subscription: an API key's provider only
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/signin") {
      posts.push(["signin", route.request().postDataJSON()]);
      if (prefs.claudeCodeNoDownload) return json({ error: refused }, 400);
      return json({ id: "s1", agent: "claude", state: "installing" });
    }
    if (url.pathname.startsWith("/api/signin/")) return json({ id: "s1", agent: "claude", state: "installing" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const label = {
  en: "Download Claude Code automatically",
  zh: "自动下载 Claude Code",
  "zh-TW": "自動下載 Claude Code",
  ja: "Claude Code を自動でダウンロード",
  de: "Claude Code automatisch herunterladen",
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(label);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of widths) {
    for (const lang of langs) {
      test(`${engine} ${width} ${lang}: Claude's sign-in offers Download Claude Code automatically with no Claude subscription`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        // the first draw waits on the page's first reads: a load's room, not a click's (#4470)
        await openAdd(page, { timeout: 60000 });
        const sheet = page.locator("#addSheet");
        const tile = sheet.locator('.tile[data-pick="Claude"]');
        await tile.waitFor();
        await tile.locator(".n").click();
        const box = sheet.locator(".signing");
        await box.waitFor();

        const l = box.locator("label.tick", { hasText: label[lang] });
        await l.waitFor();
        const c = l.locator("input[type=checkbox]");
        assert.equal(await c.isChecked(), true, "on by default");
        // one row in the sheet's words, under the proxy, with no line of its own
        const at = await l.evaluate((e) => {
          const tt = e.closest(".tt"), via = tt?.querySelector(".acts .via");
          const row = e.closest(".claude-dl");
          return { inWords: !!tt, underProxy: !!via && via.getBoundingClientRect().bottom <= e.getBoundingClientRect().top + 1, lines: row.querySelectorAll(".s, .hint").length, rows: tt.querySelectorAll("label.tick").length };
        });
        assert.deepEqual(at, { inWords: true, underProxy: true, lines: 0, rows: 1 });
        const lb = await l.boundingBox(), bb = await box.boundingBox();
        assert.ok(lb.x >= bb.x && lb.x + lb.width <= bb.x + bb.width + 0.5, `the switch fits in the sheet at ${width}`);
        assert.deepEqual(posts, [], "nothing asked before a click");

        await c.click();
        await page.waitForFunction(() => !document.querySelector("#addSheet .signing .claude-dl input").checked);
        assert.deepEqual(posts, [["download", { on: false }]], "unticked, it is saved off at once");
        assert.equal(await box.isVisible(), true, "the sheet stays open");

        await box.locator(".claude-dl input").click();
        await page.waitForFunction(() => document.querySelector("#addSheet .signing .claude-dl input").checked);
        assert.deepEqual(posts, [["download", { on: false }], ["download", { on: true }]]);

        // off, the sign-in fails at once with magpie's own words
        await box.locator(".claude-dl input").click();
        await page.waitForFunction(() => !document.querySelector("#addSheet .signing .claude-dl input").checked);
        await box.locator("button.primary").click();
        const failed = sheet.locator(".signing.failed");
        await failed.waitFor();
        assert.match(await failed.textContent(), /install Claude Code first/);
        assert.deepEqual(posts.slice(2), [["download", { on: false }], ["signin", { agent: "claude" }]]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
