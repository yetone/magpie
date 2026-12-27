// Run with Node's test runner and Playwright on the module path; see README.md.
// A device sign-in's code copies itself when it first shows (孙悟元 on
// Discord): once a sign-in, through magpie's clipboard (/api/copy) else the
// page's API, and the code's button holds its tick. Polls, a code that
// changes and Open again copy nothing more, and a new code's button has no
// tick. One no clipboard takes says
// nothing and leaves the Copy button as it was. Every language, Chromium
// and WebKit; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const CODE = "WDJB-MJHT";
const LATER = "QXRT-PLMN";
const LINK = "https://factory.example/device?code=" + CODE;

// magpie: /api/copy copies. The poll's sign-in gives a new code once
// seen.later is set, the same sign-in all along.
function server(lang, magpie, seen) {
  let polls = 0;
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [{ id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/signin") return json({ id: "s1", agent: "factory", state: "waiting", url: LINK, code: CODE });
    if (url.pathname === "/api/signin/s1") {
      seen.polls = ++polls;
      return json({ id: "s1", agent: "factory", state: "waiting", url: LINK, code: seen.later ? LATER : CODE });
    }
    if (url.pathname === "/api/open") { seen.opens++; return route.fulfill({ status: 204, body: "" }); }
    if (url.pathname === "/api/copy") {
      seen.copies.push(JSON.parse(route.request().postData() || "{}").text);
      return route.fulfill({ status: magpie ? 204 : 501, body: "" });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function until(ok, what) {
  for (const end = Date.now() + 10000; !ok(); await new Promise((r) => setTimeout(r, 50))) {
    if (Date.now() > end) assert.fail(what);
  }
}

const ANYWAY = { en: "Sign in anyway", zh: "仍然登录", "zh-TW": "仍然登入", ja: "それでもサインイン", de: "Trotzdem anmelden" };

// magpie: /api/copy copies; api: the clipboard API copies
const CASES = [
  { name: "magpie copies it", magpie: true, api: true, copied: true, writes: [] },
  { name: "magpie refuses, the clipboard API copies it", magpie: false, api: true, copied: true, writes: [CODE] },
  { name: "nothing copies it", magpie: false, api: false, copied: false, writes: [CODE] },
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(ANYWAY)) {
    for (const c of CASES) {
      test(`${engine} ${lang}: ${c.name}`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" })).newPage();
        t.after(() => browser.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        await page.addInitScript(({ api }) => {
          window.__writes = [];
          Object.defineProperty(navigator, "clipboard", {
            configurable: true,
            value: { writeText: (s) => { window.__writes.push(s); return api ? Promise.resolve() : Promise.reject(new DOMException("refused", "NotAllowedError")); } },
          });
          document.execCommand = () => false;
        }, { api: c.api });
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const seen = { copies: [], opens: 0, polls: 0 };
        await page.route("**/*", server(lang, c.magpie, seen));
        await page.goto("http://magpie.test/?view=providers");
        await openAdd(page);
        const sheet = page.locator("#addSheet");
        await sheet.locator('.tile[data-pick="Factory"] .n').click();
        const box = sheet.locator(".signing");
        await box.locator("button", { hasText: ANYWAY[lang] }).click();
        const cp = box.locator(".devcode button.copy");
        await cp.waitFor();

        if (c.copied) await box.locator(".devcode button.copy.done").waitFor();
        else await until(() => seen.copies.length === 1, "magpie asked to copy");
        // a few polls, and past the 1.2s a clicked copy's tick lasts
        const first = seen.polls;
        await until(() => seen.polls >= first + 2, "two polls");
        await page.waitForTimeout(1300);
        if (c.copied) {
          assert.ok(await cp.evaluate((b) => b.classList.contains("done")), "the code's button holds its tick");
        } else {
          assert.equal(await cp.evaluate((b) => b.classList.contains("done")), false, "the button doesn't say it copied");
          assert.ok(await cp.isVisible(), "the code's Copy is there");
          assert.equal(await page.locator("#status").textContent(), "", "a copy that didn't happen says nothing");
        }
        await box.locator(".signlink button.link").click();
        await until(() => seen.opens === 1, "Open again opened the page");
        seen.later = true;
        await page.waitForFunction((s) => document.querySelector(".devcode code")?.textContent === s, LATER);
        const polled = seen.polls;
        await until(() => seen.polls > polled, "a poll after the new code");

        assert.deepEqual(seen.copies, [CODE], "magpie was asked to copy the first code, once");
        assert.deepEqual(await page.evaluate(() => window.__writes), c.writes, "clipboard API calls");
        assert.equal(await cp.evaluate((b) => b.classList.contains("done")), false, "the new code, not copied, has no tick");
        assert.ok(await cp.isVisible(), "the new code's Copy is there");
        assert.equal(await box.locator(".signlink button.copy.done").count(), 0, "the link's button isn't touched");
        assert.deepEqual(errors, []);
      });
    }
  }
}
