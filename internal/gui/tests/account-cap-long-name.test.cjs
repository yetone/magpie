// Run with Node's test runner and Playwright on the module path; see README.md.
// A long model name never squeezes an account's usage cap (chen on Discord,
// Docker web UI, zh: a long model name pushed 上限 xx% out of its row).
// On the account's line, "{models} at its cap" names every model held, any
// length: it ends in an ellipsis, and the set cap pill beside it keeps its
// whole words. Under it, a window named for a long model ends in an
// ellipsis inside the row, and its meter's own cap (上限 50%) stays whole
// and inside the row too. Both engines, every language, at 420px and
// 1100px. MAGPIE_ASSETS runs it on older assets.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const inHours = (h) => new Date(Date.now() + h * 3600e3 + 60e3).toISOString();
const LONG = "Claude Opus 4.5 (Thinking) · gemini-3-pro-high-preview-2025-12-01-experimental";
const win = (name, used, h, x = {}) => ({ name, capId: name.toLowerCase(), used, resetsAt: inHours(h), capped: true, ...x });
const provider = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }, { user: "friend@example.com", plan: "PLUS", on: true }],
  },
  // the friend stops at 50% of each window; me's long window has a cap of its own
  accountCaps: { "friend@example.com": 50 },
  accountWindowCaps: { "me@example.com": { [LONG.toLowerCase()]: 50 } },
});
// the friend's long window is one of some models (#760), past its 50%:
// its line says those models are at the cap
const usage = () => ({
  "me@example.com": { provider: "codex", windows: [win(LONG, 10, 4), win("Weekly", 10, 100)] },
  "friend@example.com": { provider: "codex", windows: [win(LONG, 70, 4, { capsSome: true }), win("Weekly", 10, 100)] },
});
const serve = (lang) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
  if (url.pathname === "/api/providers") return json({ providers: [provider()], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? usage() : {});
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  await route.fulfill({ body: await fs.readFile(file), contentType });
};
// a cap's words as each language says 50%
const cap50 = { en: "Cap 50%", zh: "上限 50%", "zh-TW": "上限 50%", ja: null, de: null };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [420, 1100])) {
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
      test(`${engine} ${width} ${lang}: a long model name ends in an ellipsis and the cap keeps its words`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-cap-long-name.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.setDefaultTimeout(15000); // room for the boot on a loaded machine (#9917)
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        const row = (id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
        await row("friend@example.com").locator(".acap-held").waitFor();
        await row("me@example.com").locator(".aq-own").waitFor();
        // what is measured: its box against the row's, and whether its words fit it
        const box = (l) => l.evaluate((e) => {
          const b = e.getBoundingClientRect(), r = e.closest(".acc").getBoundingClientRect();
          return { left: b.left, right: b.right, rowLeft: r.left, rowRight: r.right, cut: e.scrollWidth > e.clientWidth, text: e.textContent, ellipsis: getComputedStyle(e).textOverflow };
        });

        // the friend's line: the held note gives way, the cap pill doesn't
        const pill = await box(row("friend@example.com").locator(".acc-line > .acap"));
        if (cap50[lang]) assert.equal(pill.text, cap50[lang]);
        assert.equal(pill.cut, false, `the cap pill "${pill.text}" is cut short: ${JSON.stringify(pill)}`);
        assert.ok(pill.right <= pill.rowRight + 0.5 && pill.left >= pill.rowLeft - 0.5, `the cap pill is outside its row: ${JSON.stringify(pill)}`);
        const held = await box(row("friend@example.com").locator(".acc-line > .acap-held"));
        assert.ok(held.text.includes(LONG), held.text);
        assert.equal(held.cut, true, "the held note isn't the one that gives way");
        assert.equal(held.ellipsis, "ellipsis");
        assert.ok(held.right <= held.rowRight + 0.5, `the held note runs out of its row: ${JSON.stringify(held)}`);
        // the line ends at the row's edge
        const ends = await row("friend@example.com").locator(".acc-line").evaluate((e) => [...e.children].map((c) => c.getBoundingClientRect().right));
        const rr = (await box(row("friend@example.com").locator(".acc-line"))).rowRight;
        assert.ok(ends.every((r) => r <= rr + 0.5), `the line runs past its row: ${ends} > ${rr}`);

        // me's long window: its name ends in an ellipsis in the row, its own cap whole
        const name = await box(row("me@example.com").locator(".aq-n").first());
        assert.equal(name.text, LONG);
        assert.ok(name.right <= name.rowRight + 0.5, `the window's name runs out of its row: ${JSON.stringify(name)}`);
        // wider than its row (a narrow window), it ends in an ellipsis
        if (name.cut) assert.equal(name.ellipsis, "ellipsis");
        else assert.ok(width > 700, "the long name is whole in a narrow row, past its edge");
        const own = await box(row("me@example.com").locator(".aq-own"));
        if (cap50[lang]) assert.equal(own.text, cap50[lang]);
        assert.equal(own.cut, false, `the window's cap "${own.text}" is cut short`);
        assert.ok(own.right <= own.rowRight + 0.5 && own.left >= own.rowLeft - 0.5, `the window's cap is outside its row: ${JSON.stringify(own)}`);
        // a short name is whole
        const weekly = await box(row("me@example.com").locator(".aq-n").nth(1));
        assert.equal(weekly.cut, false);
        assert.deepEqual(errors, []);
      });
    }
  }
}
