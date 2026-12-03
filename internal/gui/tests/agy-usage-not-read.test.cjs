// Run with Node's test runner and Playwright on the module path; see README.md.
// magpie reads no Antigravity account's usage (provider.UsageWithheld:
// agy-cli, agy-tui, the withdrawn Antigravity plugin). The provider's
// editor said "No allowance reported" under each such account, which
// read as a read that failed (KorwinTeo on X, v0.1.5066: 已登录 · 并发 16 ·
// 使用中, then 暂无额度数据). With noUsage on the row's account, each
// account says magpie doesn't read it, with why and where to see it in
// its tooltip, in the reader's language; the editor asks login/usage
// nothing for it and draws no refresh. Another plugin's accounts are read
// and say "No allowance reported" as before. In every language, at a
// narrow width too, in Chromium and WebKit. agy-cli's and agy-tui's are
// read when the user refreshes them (agy-usage-asked.test.cjs, and
// agy-tui's rows have no noUsage since), so the fixture's agy-tui row
// stands for a provider whose row has noUsage, the withdrawn plugin's.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const K = {
  line: "magpie doesn't read Antigravity's usage",
  why: "Reading it runs agy's /usage for the account, about a dozen calls to Google each time, and developers report that can get the account suspended. Run /usage in agy to see it.",
  none: "No allowance reported",
};

function rowOf(id, name, noUsage) {
  return {
    id, name, icon: "generic", chat: "plugin://" + id + "/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
    models: [{ id: "m", name: "M", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {},
    account: { agent: id, agentName: name, user: "ada@gmail.com", builtin: id, noUsage: noUsage || undefined,
      logins: [{ user: "ada@gmail.com", active: true, on: true }] },
  };
}

const plugins = [["agy-tui", "Antigravity TUI", "@magpie-community/opencode-agy-tui-auth"], ["other-plug", "Other Plugin", "opencode-other-plug"]]
  .map(([id, name, spec]) => ({ id, pid: id, name, icon: "generic", spec, signedIn: true, models: 1, methods: [{ type: "oauth", label: "Sign in" }] }));

function server(lang, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") {
      return json({ providers: [rowOf("agy-tui", "Antigravity TUI", true), rowOf("other-plug", "Other Plugin")], presets: [], excluded: [],
        gateway: { running: true, window: true }, plugins });
    }
    if (url.pathname === "/api/login/usage") { asked.push(url.searchParams.get("agent")); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: an Antigravity account says magpie doesn't read its usage`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked));
        await page.goto("http://magpie.test/?view=providers");
        await page.waitForFunction(() => typeof t === "function");
        const tr = (s) => page.evaluate((s) => t(s), s);
        const want = { line: await tr(K.line), why: await tr(K.why), none: await tr(K.none) };
        if (lang !== "en") {
          for (const k of ["line", "why"]) assert.notEqual(want[k], K[k], `${lang} has its own words for ${K[k]}`);
        }

        const agy = page.locator(".row.provider", { hasText: "Antigravity TUI" }).first();
        await agy.waitFor({ timeout: 60000 });
        await agy.click();
        const aq = page.locator(".accts .acc .aq").first();
        await aq.waitFor();
        assert.equal((await aq.locator(".aq-none").textContent()).trim(), want.line);
        assert.equal(await aq.locator(".aq-none").getAttribute("title"), want.why);
        assert.ok(!(await aq.textContent()).includes(want.none), "not No allowance reported");
        assert.equal(await page.locator(".accts .acc .skeleton").count(), 0, "nothing waits for a reading");
        assert.equal(await page.locator(".accts .acc .quota-refresh").count(), 0, "no refresh to ask one");
        const box = await aq.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `the line fits across ${width}`);
        assert.ok(!asked.includes("agy-tui"), `login/usage asked for agy-tui: ${asked}`);

        // another plugin's account is read, and says No allowance reported
        await page.keyboard.press("Escape");
        await page.locator("#modal .editor").waitFor({ state: "detached" }).catch(() => {});
        const other = page.locator(".row.provider", { hasText: "Other Plugin" }).first();
        await other.click();
        await page.locator(".accts .acc .aq-none", { hasText: want.none }).waitFor();
        assert.equal(await page.locator(".accts .acc .aq-none", { hasText: want.line }).count(), 0, "another plugin's account says what Antigravity's does");
        assert.ok(asked.includes("other-plug"), `login/usage not asked for another plugin: ${asked}`);
        assert.ok(!asked.includes("agy-tui"), `login/usage asked for agy-tui: ${asked}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
