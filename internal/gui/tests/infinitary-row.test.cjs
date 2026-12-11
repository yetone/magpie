// Run with Node's test runner and Playwright on the module path; see README.md.
// Infinitary takes magpie's connection file (agent.ChosenIn) only once the
// user chooses it in Infinitary's Settings › Intelligence › Connection file
// and approves it there, typing the key in Infinitary's own form: magpie
// never writes its account store (jinpwng on X). So the connected row says
// where to choose it, and copies the file's whole path (macOS hides
// ~/.config from a file picker) and the key, each with its own button.
// Not connected, it reads as any other row. Every language, Chromium and
// WebKit, wide and narrow, the words whole.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const where = "Settings › Intelligence › Connection file";
const file = "/Users/u/.config/magpie/infinitary/models.json";

function server(lang, wired, copied) {
  const agents = [{
    id: "infinitary", name: "Infinitary", path: "~/.config/magpie/infinitary/models.json", icon: "infinitary-color", wired, menu: true,
    chosenIn: { where, path: file, key: "magpie-infinitary" },
    fields: [{ key: "provider", label: "provider", value: wired ? "magpie" : "", options: [{ value: "magpie", label: "magpie", icon: "magpie", note: "every magpie model in Infinitary, once its connection file is approved there" }] }],
    models: wired ? { shown: 100, listed: 100, by: [{ name: "DeepSeek", n: 100 }], names: [] } : undefined,
  }];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { lang, theme: "light", guideHidden: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/copy") { copied.push(JSON.parse(route.request().postData()).text); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const f = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(f)];
    const body = await fs.readFile(f).catch(() => null);
    await route.fulfill(body ? { body, contentType } : { status: 404, body: "" });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 560]) {
      test(`${engine} ${lang} ${width}px: the Infinitary row says where to choose magpie's file, and copies its path and key`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const wired of [true, false]) {
          const copied = [];
          const page = await browser.newPage({ viewport: { width, height: 800 } });
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, wired, copied));
          await page.goto("http://magpie.test/");
          const row = page.locator('.row.agent[data-id="infinitary"]');
          await row.waitFor();
          const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
          const line = row.locator(".ag-st").first();
          const buttons = line.locator("button.ag-quiet");
          if (!wired) {
            assert.equal(await buttons.count(), 0, "copy buttons on a row not connected");
            assert.ok(!(await row.textContent()).includes(where));
            assert.deepEqual(errors, []);
            await page.close();
            continue;
          }
          const want = await tr("Connected · choose this file in {agent}'s {where} and approve it there", { agent: "Infinitary", where });
          assert.ok(!want.includes("{"), `${lang} left a slot: ${want}`);
          if (lang !== "en") assert.notEqual(want, `Connected · choose this file in Infinitary's ${where} and approve it there`, `${lang} isn't translated`);
          assert.equal(await line.locator(".ag-st-t").evaluate((w) => w.firstChild.textContent), want);
          assert.deepEqual(await buttons.allTextContents(), [await tr("Copy file path"), await tr("Copy key")]);
          // the count of a menu it may not have yet isn't claimed
          assert.ok(!(await row.textContent()).includes(await tr("Connected · {n} models in {agent}'s model menu", { n: 100, agent: "Infinitary" })));
          const look = await line.evaluate((l) => {
            const w = l.querySelector(".ag-st-t");
            const cut = [w, ...l.querySelectorAll("button")].some((x) => x.scrollWidth > x.clientWidth + 1);
            // the words keep the line's width, the buttons wrapping with them, never squeezed into a column beside the buttons
            const squeezed = w.getBoundingClientRect().width < l.getBoundingClientRect().width * 0.7;
            return { cut, squeezed, overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth };
          });
          assert.deepEqual(look, { cut: false, squeezed: false, overflow: 0 });
          const expanded = () => row.evaluate((r) => r.classList.contains("open") || !!r.querySelector(".ag-link.open"));
          const open = await expanded();
          await buttons.nth(0).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Path") }));
          await buttons.nth(1).click();
          await page.waitForFunction((n) => document.body.textContent.includes(n), await tr("{what} copied", { what: await tr("Key") }));
          assert.deepEqual(copied, [file, "magpie-infinitary"]);
          // a copy doesn't open or close the row
          assert.equal(await expanded(), open);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}.png`) });
          }
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  }
}
