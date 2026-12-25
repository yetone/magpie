// Run with Node's test runner and Playwright on the module path; see README.md.
// WebKit keeps the style of every element of a page each time the page is
// shown, until a style sheet changes: 1 to 2 MB a switch, for as long as the
// window lives. So a rule nothing matches is put in a sheet and taken out:
// once the page rests after eight switches. The browser's memory can't be read
// here, so what is held is the rule put in and out, when, and that what moves
// goes on.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

async function serve(route) {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light"};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang: "en", theme: "light" } });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  await route.fulfill({ body: await fs.readFile(file), contentType });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the styles kept of pages shown before are let go`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 760 } })).newPage();
    page.setDefaultTimeout(20000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.clock.install();
    await page.addInitScript(() => {
      window.letGo = { in: 0, out: 0 };
      const put = CSSStyleSheet.prototype.insertRule, take = CSSStyleSheet.prototype.deleteRule;
      CSSStyleSheet.prototype.insertRule = function (rule, i) { if (/^magpie-none/.test(rule)) { letGo.in++; letGo.sheet = this; } return put.call(this, rule, i); };
      CSSStyleSheet.prototype.deleteRule = function (i) { if (this === letGo.sheet) letGo.out++; return take.call(this, i); };
    });
    await page.route("**/*", serve);
    await page.goto("http://magpie.test/");
    await page.locator("#view-agents").waitFor();
    const did = () => page.evaluate(() => [letGo.in, letGo.out, letGo.sheet ? letGo.sheet.cssRules.length : 0]);
    let to = "agents";
    const flip = async () => {
      to = to === "agents" ? "providers" : "agents";
      await page.locator(`#nav button[data-view="${to}"]`).click();
      await page.locator("#view-" + to).waitFor();
    };
    // something of the page's own that moves all the while
    await page.evaluate(() => {
      const e = document.createElement("i");
      e.id = "moving";
      document.body.append(e);
      window.moving = e.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 1e6, iterations: Infinity });
      const s = document.createElement("style");
      s.textContent = "@keyframes on-and-on { to { opacity: .5 } } #moving { animation: on-and-on 1000s linear infinite }";
      document.head.append(s);
      window.styled = e.getAnimations().find((a) => a.animationName === "on-and-on");
    });

    for (let i = 0; i < 7; i++) await flip();
    await page.clock.fastForward(10000);
    assert.deepEqual(await did(), [0, 0, 0], "seven switches: nothing yet");
    await flip();
    await page.clock.fastForward(1500);
    await flip();
    await page.clock.fastForward(1500);
    assert.deepEqual(await did(), [0, 0, 0], "not while pages are being switched");
    await page.clock.fastForward(1500);
    assert.deepEqual(await did(), [1, 1, 0], "at rest after the eighth, once, and the sheet is empty again");
    await page.clock.fastForward(60000);
    assert.deepEqual(await did(), [1, 1, 0], "and not again at rest");

    // it counts from none again
    for (let i = 0; i < 7; i++) await flip();
    await page.clock.fastForward(10000);
    assert.deepEqual(await did(), [1, 1, 0], "seven more switches: nothing yet");
    await flip();
    await page.clock.fastForward(3000);
    assert.deepEqual(await did(), [2, 2, 0], "and once more after the eighth");

    assert.deepEqual(await page.evaluate(() => [styled.playState, document.getElementById("moving").getAnimations().includes(styled), document.querySelectorAll("style").length > 0]), ["running", true, true], "what moved goes on, the same");
    assert.equal(await page.locator("#view-" + to).isVisible(), true);
    assert.deepEqual(errors, []);
  });
}
