// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Network and sharing › Advanced › Require a key on this
// computer (mrchi110108 on X: the gateway on loopback answered any token,
// so any program on this computer could use it). Off by default, under
// Advanced, which stays closed until it is on; On posts
// /api/settings/localkey and Advanced opens on the next draw; a reply
// that names agents magpie couldn't set again (rekeyed) is shown. Drawn
// with sharing on or off, after the tunnels' row. Every language, Chromium
// and WebKit, 360px; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const LABEL = "Require a key on this computer";

function server(lang, posts, over) {
  const s = {
    lang, theme: "light", tray: "panel", currency: "usd", version: "0.1.900", dir: "/config/magpie",
    gateway: "http://127.0.0.1:3425", lan: false, lanURLs: [], allowIPs: [], tunnels: false, localKey: false, nameEnv: "nas",
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, ...over,
  };
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: s.fx });
    if (url.pathname === "/api/settings") return json(s);
    if (url.pathname === "/api/settings/localkey") {
      const body = req.postDataJSON();
      posts.push(body);
      s.localKey = body.on;
      return json(body.on && over.rekeyed ? { ...s, rekeyed: over.rekeyed } : s);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Advanced › Require a key on this computer", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const pages = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [i, p] of pages.entries()) if (!p.isClosed()) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-lan-keyhere-${i}.png`), fullPage: true });
      }
      await browser.close();
    });
    const open = async (lang, over = {}, width = 360) => {
      const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
      pages.push(page);
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts, over));
      await watchSettingsReads(page);
      await page.goto("http://localhost:3430/?view=settings&tab=network");
      await settingsDrawn(page);
      return { page, errors, posts };
    };

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const { page, errors, posts } = await open(lang);
        const label = await page.evaluate((s) => t(s), LABEL);
        if (lang !== "en") assert.notEqual(label, LABEL, `no ${lang} translation`);
        const more = page.locator("#netMore");
        const row = page.locator("#netMoreList .keyhere-row");
        await row.waitFor({ state: "attached" });
        // and the name's row, first, beside it
        await page.locator("#netMoreList .instance-name-row").waitFor({ state: "attached" });
        assert.deepEqual(await page.locator("#netMoreList > .row").evaluateAll((rs) => rs.map((r) => r.classList.contains("instance-name-row") ? "name" : r.classList.contains("tunnels-row") ? "tunnels" : r.classList.contains("keyhere-row") ? "keyhere" : r.className)), ["name", "tunnels", "keyhere"]);
        assert.equal(await more.evaluate((d) => d.open), false, "under Advanced, closed while off");
        await more.locator("summary").click();
        await row.waitFor();
        assert.equal((await row.locator(".name").textContent()).trim(), label);
        assert.equal(await row.locator(".sub").count(), 0, "no description");
        assert.deepEqual(await row.locator("button.opt").evaluateAll((bs) => bs.map((b) => [b.dataset.seg, b.classList.contains("on")])), [["off", true], ["on", false]]);
        const on = row.locator("button.opt").last();
        await reach(page, on);
        const saved = page.waitForResponse((r) => r.url().endsWith("/api/settings/localkey"));
        await on.click();
        await saved;
        await page.waitForFunction(() => document.querySelector("#netMoreList .keyhere-row .opt.on")?.dataset.seg === "on" && document.querySelector("#netMore").open);
        assert.deepEqual(posts, [{ on: true }]);
        // the row fits a narrow window, its label whole
        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `wider than the window by ${over}px`);
        const box = await page.locator("#netMoreList .keyhere-row").boundingBox();
        assert(box.x >= 0 && box.x + box.width <= 360, `row at ${box.x}+${box.width}`);
        const name = await row.locator(".name").evaluate((n) => ({ cut: n.scrollWidth > n.clientWidth + 1, ellipsis: getComputedStyle(n).textOverflow, wraps: getComputedStyle(n).whiteSpace }));
        assert(!name.cut, `the label is cut at 360px: ${JSON.stringify(name)}`);
        const seg = await row.locator(".seg, .val").first().boundingBox();
        assert(seg.x + seg.width <= box.x + box.width + 0.5, "the control stays inside the row");
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }

    await t.test("on: Advanced opens; Off turns it off", async () => {
      const { page, errors, posts } = await open("en", { localKey: true });
      const row = page.locator("#netMoreList .keyhere-row");
      await row.waitFor();
      assert.equal(await page.locator("#netMore").evaluate((d) => d.open), true);
      assert.equal(await row.locator(".opt.on").getAttribute("data-seg"), "on");
      const off = row.locator("button.opt").first();
      await reach(page, off);
      const saved = page.waitForResponse((r) => r.url().endsWith("/api/settings/localkey"));
      await off.click();
      await saved;
      await page.waitForFunction(() => document.querySelector("#netMoreList .keyhere-row .opt.on")?.dataset.seg === "off");
      assert.deepEqual(posts, [{ on: false }]);
      assert.deepEqual(errors, []);
      await page.context().close();
    });

    await t.test("drawn with sharing on, after the name's", async () => {
      const { page, errors } = await open("en", { lan: true, lanURLs: ["http://192.168.1.20:3425"] });
      await page.locator("#netMoreList .keyhere-row").waitFor({ state: "attached" });
      assert.deepEqual(await page.locator("#netMoreList > .row").evaluateAll((rs) => rs.map((r) => r.classList.contains("instance-name-row") ? "name" : r.classList.contains("tunnels-row") ? "tunnels" : r.classList.contains("keyhere-row") ? "keyhere" : r.className)), ["name", "keyhere"]);
      assert.deepEqual(errors, []);
      await page.context().close();
    });

    await t.test("an agent magpie couldn't set again is said", async () => {
      const { page, errors, posts } = await open("en", { rekeyed: "Cursor: settings.json can't be read" });
      await page.locator("#netMore summary").click();
      const on = page.locator("#netMoreList .keyhere-row button.opt").last();
      await reach(page, on);
      await on.click();
      await page.waitForFunction(() => [...document.querySelectorAll("#status, .status, [role=status]")].some((n) => n.textContent.includes("settings.json can't be read")));
      assert.deepEqual(posts, [{ on: true }]);
      assert.deepEqual(errors, []);
      await page.context().close();
    });
  });
}
