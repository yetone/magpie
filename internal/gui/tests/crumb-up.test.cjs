// Run with Node's test runner and Playwright on the module path; see README.md.
// The title bar's breadcrumb leads back from a page under another's tab
// (chen on Discord: on 模型 / 路由组 / 路由组市场, scrolled down, the
// page's own "‹ 路由组" is gone, and the way out was back up at the top).
// Beside the sidebar, the Group gallery's crumb has the tab it is under,
// Routing groups, as a button: in sight however far the page is scrolled,
// a pointer over it, reached by the keyboard, and a click or Enter opens
// Routing groups as the page's own back does. The group's name and the
// page's own stay text, and a page with a tab of its own has no button in
// its crumb. The title bar's room is measured with the button in it. In
// every language, Chromium and WebKit, at 1200px and the sidebar's least
// width; LANGS, WIDTHS and BROWSER narrow a run, MAGPIE_ASSETS selects
// older assets to see it fail, and ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1200, 1024];
const card = (i) => ({ id: "g" + String(i).padStart(11, "0"), url: `https://usemagpie.ai/g/${i}`, title: `Group ${i}`, author: "ZYY", description: "x first, then y", version: 1, members: ["a/x", "b/y"], routing: "order", rules: 0, likes: 0, here: 1 });
// a page of groups, more than the window holds
const CARDS = Array.from({ length: 24 }, (_, i) => card(i));

function serve(lang) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") return json({ groups: CARDS, more: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const frame = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

// the crumb as drawn: each part's tag and words, and where the page's own
// back and the crumb's button are against the view
const look = (page) => page.evaluate(() => {
  const crumb = document.getElementById("crumb"), view = document.getElementById("view-gallery");
  const parts = [...crumb.children].filter((e) => e.tagName !== "I").map((e) => [e.tagName, e.textContent]);
  const up = crumb.querySelector("button"), own = view.querySelector(".rt-gal-up");
  const v = view.getBoundingClientRect(), o = own?.getBoundingClientRect();
  let clear = false, right = 0;
  if (up) {
    const u = up.getBoundingClientRect(), hit = document.elementFromPoint(u.left + u.width / 2, u.top + u.height / 2);
    clear = hit === up || up.contains(hit);
  }
  for (const e of crumb.children) if (e.getClientRects().length) right = Math.max(right, e.getBoundingClientRect().right);
  return {
    parts, buttons: crumb.querySelectorAll("button").length, clear,
    cursor: up && getComputedStyle(up).cursor, tabIndex: up?.tabIndex, drag: up && getComputedStyle(up).getPropertyValue("--wails-draggable").trim(),
    ownInSight: !!o && o.bottom > v.top && o.top < v.bottom, scrolled: view.scrollTop,
    toolsL: parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--tools-l")), right,
    readAloud: crumb.getAttribute("aria-hidden") !== "true",
  };
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the crumb's tab leads back from the group gallery", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async (st) => {
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        st.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `crumb-up-${engine}-${lang}-${width}.png`) }).catch(() => {});
          }
          await context.close();
        });
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=gallery");
        const view = page.locator("#view-gallery");
        await view.locator(".rt-gal-card").nth(CARDS.length - 1).waitFor({ timeout: 15000 });
        assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), true, "beside the sidebar");
        const say = (k) => page.evaluate((k) => t(k), k);
        const [models, groups, gallery] = [await say("My models"), await say("Routing groups"), await say("Group gallery")];
        await frame(page);

        // at the top: the tab's part a button, the rest text
        let w = await look(page);
        assert.deepEqual(w.parts, [["SPAN", models], ["BUTTON", groups], ["B", gallery]], "the crumb's parts");
        assert.equal(w.buttons, 1, "only the tab's part is a button");
        assert.equal(w.cursor, "pointer");
        assert.equal(w.tabIndex, 0, "reached by the keyboard");
        assert.equal(w.drag, "no-drag", "a press on it drags the window");
        assert.equal(w.readAloud, true, "a button in a part read to nobody");
        // the title bar's room is measured with the button in it
        assert(w.toolsL >= w.right, `the tools' room starts inside the crumb: ${w.toolsL} < ${w.right}`);

        // scrolled down, the page's own back gone: the crumb's is there
        const b = await view.boundingBox();
        await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
        for (let i = 0; i < 20 && (await look(page)).ownInSight; i++) {
          await page.mouse.wheel(0, 400);
          await frame(page);
        }
        w = await look(page);
        assert.equal(w.ownInSight, false, "the page's own back still in sight: the page didn't scroll");
        assert(w.scrolled > 0);
        assert.equal(w.clear, true, "something lies over the crumb's button");

        // a click: Routing groups, its tab lit, its crumb no button
        await page.locator("#crumb button").click();
        await page.waitForFunction(() => !document.getElementById("view-groups").hidden && document.getElementById("view-gallery").hidden);
        assert.equal(await page.locator('#nav button[data-view="groups"]').evaluate((e) => e.classList.contains("on")), true, "Routing groups' tab lit");
        await frame(page);
        assert.equal(await page.locator("#crumb button").count(), 0, "a page with a tab of its own has no way up in its crumb");
        assert.equal(await page.locator("#crumb").getAttribute("aria-hidden"), "true");

        // the keyboard: Enter on it does the same
        await page.evaluate(() => show("gallery"));
        await page.locator("#crumb button").waitFor();
        await page.locator("#crumb button").focus();
        assert.equal(await page.evaluate(() => document.activeElement === document.querySelector("#crumb button")), true);
        await page.keyboard.press("Enter");
        await page.waitForFunction(() => !document.getElementById("view-groups").hidden && document.getElementById("view-gallery").hidden);
        assert.deepEqual(errors, []);
      });
    }
  });
}
