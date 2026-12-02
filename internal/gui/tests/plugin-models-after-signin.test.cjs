// Run with Node's test runner and Playwright on the module path; see README.md.
// #8562 (wcqqq1214): a plugin's provider signed in a moment ago (Qoder)
// offered its fallback models in the Agents page's picker opened next,
// and its own only once the picker was closed and opened again. While a
// plugin's account offers the models from before its sign-in the state
// says so (fetching), the page reads it again, and a picker open then
// shows the account's models when they come, the filter and the picker
// kept. English and Chinese, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const opt = (m, label) => ({ value: m, ref: "qoder/" + m, label, group: "Qoder" });
const before = [opt("fb-1", "Fallback One"), opt("fb-2", "Fallback Two")];
const after = [opt("live-1", "Live One"), opt("live-2", "Live Two")];
const agentsWith = (options) => [{ id: "claude", name: "Claude Code", path: "/test/claude", wired: true, fields: [{ key: "model", label: "model", value: "", options }] }];

function server(lang, s) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      s.reads++;
      return json({ agents: agentsWith(s.listed ? after : before), fetching: !s.listed, profiles: [], settings: { lang, theme: "light" } });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const button = '.row.agent[data-id="claude"] .field[data-key="model"]';
const listed = (page) => page.locator("#pop:not([hidden]) #list li").allInnerTexts();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an open picker gets a plugin account's models once they are listed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(() => browser.close());
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const s = { listed: false, reads: 0 };
        const page = await (await browser.newContext({ viewport: { width: 1280, height: 800 } })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, s));
        await page.goto("http://magpie.test/");
        await page.locator(button).first().click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        await page.locator("#q").fill("one");
        await page.waitForFunction(() => [...document.querySelectorAll("#list li")].some((li) => li.innerText.includes("Fallback One")));
        assert.ok(!(await listed(page)).some((x) => x.includes("Live")), "before the listing, the fallback models");

        // the plugin's listing comes in: the state read next has the
        // account's models, and the picker still open shows them
        s.listed = true;
        const reads = s.reads;
        try {
          await page.waitForFunction(() => [...document.querySelectorAll("#pop:not([hidden]) #list li")].some((li) => li.innerText.includes("Live One")));
        } catch {
          assert.fail(`the open picker kept ${JSON.stringify(await listed(page))} after ${s.reads - reads} state reads`);
        }
        const now = await listed(page);
        assert.ok(!now.some((x) => x.includes("Fallback")), "the fallback models are gone: " + JSON.stringify(now));
        assert.equal(await page.locator("#q").inputValue(), "one", "the filter kept");
        assert.equal(await page.locator(`${button}.open`).count(), 1, "the picker on its field's button, drawn again");

        // and once listed, the page stops asking
        const settled = s.reads;
        await page.waitForTimeout(3500);
        assert.equal(s.reads, settled, "no more state reads once the models are in");

        // closed and opened again, the same models
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        await page.locator(button).first().click();
        await page.locator("#pop:not([hidden]) #list li").first().waitFor();
        const again = await listed(page);
        assert.ok(again.some((x) => x.includes("Live One")) && !again.some((x) => x.includes("Fallback")), "opened again: " + JSON.stringify(again));
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
