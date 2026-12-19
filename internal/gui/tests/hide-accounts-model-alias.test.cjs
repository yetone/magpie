// Run with Node's test runner and Playwright on the module path; see README.md.
// A model's alias is no account (TonyRL on Discord): with Mask personal
// data on, Hide accounts follows it, and claude-opus-4-5 and
// claude-haiku-4-5 typed into Settings › Privacy & Security's Try it came back
// blurred, while the preview said nothing would be masked. /api/state's
// model options name the alias a dated id is another name of
// ({value: "claude-opus-4-5-20251101", alias: "claude-opus-4-5"}, #496),
// and every "alias" an answer held was noted as an account's name. An
// alias is an account's only on an account's record, which names its
// provider (a usage card, a key's window): a plugin's name for its
// account (a masked phone, #4416) is still hidden, in the same text.
// Every language, Chromium and WebKit, 1100 and 420px; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const PHONE = "138****5678";
const own = (value, note, alias) => ({ value, note, icon: "claude-color", group: "Claude Code", direct: "Anthropic", ...(alias ? { alias } : {}) });
const options = [
  own("claude-opus-4-5", "Claude Opus 4.5 (latest)"),
  own("claude-opus-4-5-20251101", "Claude Opus 4.5", "claude-opus-4-5"),
  own("claude-haiku-4-5", "Claude Haiku 4.5 (latest)"),
  own("claude-haiku-4-5-20251001", "Claude Haiku 4.5", "claude-haiku-4-5"),
  { value: "claude/claude-opus-4-5", label: "Claude Opus 4.5", note: "via magpie", group: "Claude Code", ref: "claude-opus-4-5", same: true },
  { value: "claude/claude-opus-4-5-20251101", label: "Claude Opus 4.5", note: "via magpie", group: "Claude Code", ref: "claude-opus-4-5", same: true, alias: "claude/claude-opus-4-5" },
];

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", redact: true, redactPersonal: true };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ settings, profiles: [],
      agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", path: "/test/settings.json", wired: true,
        fields: [{ key: "model", label: "model", value: "claude-opus-4-5", options }] }] });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    // a plugin's name for its account, on the account's card
    if (url.pathname === "/api/usage/quotas") return json([{ provider: "fakeco", name: "FakeCo", plan: "Team", user: "iam::42:user:ops", alias: PHONE, windows: [{ name: "Credits", used: 10 }] }]);
    if (url.pathname === "/api/masking/preview") return json({ text: req.postDataJSON().text, hits: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Try it shows a model's alias, and hides an account's`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=settings&tab=privacy");
        // Hide accounts follows Mask personal data
        await page.waitForFunction(() => window.hideAccounts?.on());
        // the account's card read, as Usage and the tray read it
        await page.evaluate(() => api("usage/quotas"));

        const box = page.locator("#maskTryList textarea.mask-try-in");
        await box.waitFor();
        const typed = `pick claude-opus-4-5 or claude-haiku-4-5 (claude/claude-opus-4-5), not ${PHONE}`;
        await box.fill(typed);
        const out = page.locator("#maskTryList .mask-try-out .mask-try-text");
        await out.waitFor();
        // the account is hidden here, so this text was looked through
        await page.waitForFunction(() => document.querySelector("#maskTryList .mask-try-text .pii"));
        const raws = await out.evaluate((e) => [...e.querySelectorAll(".pii")].map((p) => p.dataset.raw));
        assert.deepEqual(raws, [PHONE], "only the account is hidden");
        const shown = await out.textContent();
        for (const id of ["claude-opus-4-5", "claude-haiku-4-5", "claude/claude-opus-4-5"]) assert.ok(shown.includes(id), `${id} in sight: ${shown}`);
        assert.ok(!shown.includes(PHONE), "the account's own text is not shown: " + shown);

        // and elsewhere on the page: a model id written anywhere stays, a
        // routing group's reference too (auto/<model> on its card, #7407)
        await page.evaluate(() => {
          const d = document.createElement("div");
          d.id = "sample";
          d.innerHTML = '<span class="mdl">auto/claude-opus-4-5</span> claude-opus-4-5 · claude-haiku-4-5';
          d.title = "claude-haiku-4-5";
          document.querySelector("#setPage-privacy").append(d);
        });
        await page.evaluate(() => hideAccounts.again());
        assert.equal(await page.locator("#sample .pii").count(), 0);
        assert.equal(await page.locator("#sample").getAttribute("title"), "claude-haiku-4-5");
        assert.equal(await page.locator("#sample .mdl").textContent(), "auto/claude-opus-4-5");
        assert.deepEqual(errors, []);
      });
    }
  }
}
