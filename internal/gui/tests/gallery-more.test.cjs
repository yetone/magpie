// Run with Node's test runner and Playwright on the module path; see README.md.
// The group gallery past its first page (ApocalypseYun on X: "路由组市场
// 无法向下获取更多", its button read 多). With more groups than one page,
// scrolling near the end asks for the next page, and so does the button,
// now "Load more", "Loading…" while one is asked; a page that fails says
// so under the list, which stays, and only a press asks again; a group a
// later page repeats is shown once. A group opened plays its rules, each
// a row on its stage that opens to say all of it. In every language, Chromium and WebKit,
// in the window at the reporter's size.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const PER = 24; // site/groups.js PER_PAGE
const card = (i) => ({ id: "g" + String(i).padStart(11, "0"), url: `https://usemagpie.ai/g/${i}`, title: `Group ${i}`, author: "ZYY", description: "x first, then y", version: 1, members: ["a/x", "b/y"], routing: "order", rules: 2, likes: 0, here: 1 });
const ALL = Array.from({ length: 58 }, (_, i) => card(i));
const RULES = [{ images: true, use: "a/x", more: ["b/y"] }, { compact: true, use: "b/y" }];

// pages: 0 and 2 at once; page 1 fails the first time, and is held the
// second until the test lets it go. Page 2 repeats page 1's last group.
function serve(lang, asked, hold) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  let tries = 0;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], pools: [], deciders: [], found: true, groups: [], links: {}, from: {} });
    if (url.pathname === "/api/groups/community") {
      const b = body();
      asked.push(b.page || 0);
      const p = b.page || 0;
      if (p === 1 && !tries++) return json({ error: "offline" }, 502);
      if (p === 1) await hold.promise;
      const groups = p === 2 ? [ALL[2 * PER - 1], ...ALL.slice(2 * PER)] : ALL.slice(p * PER, (p + 1) * PER);
      return json({ groups, more: ALL.length > (p + 1) * PER });
    }
    if (url.pathname === "/api/groups/preview") {
      const b = body();
      return json({ text: "", source: b.source, into: "", plan: { name: "G", routing: "order", members: [{ shared: "a/x", here: "" }, { shared: "b/y", here: "" }], rules: 2, empty: true },
        shared: { magpie: "routing-group", version: 1, group: { name: "G", members: ["a/x", "b/y"], routing: "order", rules: RULES } } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: the gallery reads past its first page, and an opened group shows its rules`, async (t) => {
      const asked = [], errors = [];
      let let_go;
      const hold = { promise: new Promise((r) => { let_go = r; }) };
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1024, height: 691 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        let_go();
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-more-${engine}-${lang}.png`) }).catch(() => {});
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
      await page.route("**/*", serve(lang, asked, hold));
      await page.goto("http://magpie.test/?view=gallery");
      const view = page.locator("#view-gallery");
      const cards = view.locator(".rt-gal-card");
      const more = view.locator(".rt-gal-more");
      const note = view.locator(".rt-gal-none");
      const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
      // the reader's own scroll to the end: a wheel, as a test's scrollTop
      // is put back like any scroll the reader didn't make
      const toEnd = async () => {
        const b = await view.boundingBox();
        await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
        for (let i = 0; i < 40 && (await view.evaluate((v) => v.scrollHeight - v.scrollTop - v.clientHeight > 2)); i++) await page.mouse.wheel(0, 600);
      };

      await cards.nth(PER - 1).waitFor();
      await page.waitForTimeout(300);
      assert.deepEqual(asked, [0], "the next page asked before the reader came near it");
      assert.equal(await more.textContent(), await say("Load more"));
      assert.notEqual(await more.textContent(), await say("More"), "the button reads as the heatmap's More (多)");

      // scrolled to the end: page 1 asked, and its failure said, the list kept
      await toEnd();
      await page.waitForFunction(() => document.querySelector("#view-gallery .rt-gal-none"));
      assert.deepEqual(asked, [0, 1]);
      assert.equal(await note.textContent(), await say("Couldn't reach usemagpie.ai: {error}", { error: "offline" }));
      assert.equal(await cards.count(), PER);
      await toEnd();
      await page.waitForTimeout(400);
      assert.deepEqual(asked, [0, 1], "a failed page asked again without a press");

      // the button asks again; Loading… until it is in
      await more.click();
      await page.waitForFunction((w) => document.querySelector("#view-gallery .rt-gal-more")?.textContent === w, await say("Loading…"));
      assert.equal(await more.getAttribute("aria-disabled"), "true");
      assert.deepEqual(asked, [0, 1, 1]);
      // where the reader is once the click's frame is drawn: the failure's
      // words gone, the view kept at its foot by the click's hold
      const top = () => view.evaluate((v) => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r(Math.round(v.scrollTop))))));
      const was = await top();
      let_go();
      await cards.nth(2 * PER - 1).waitFor();
      await page.waitForTimeout(400);
      // the new groups come in under the ones read, the reader where they were
      assert.equal(await top(), was, "the page scrolled past the groups brought in");
      assert.deepEqual(asked, [0, 1, 1], "the page after asked with no scroll");
      assert.equal(await note.count(), 0, "the failure still said once the page is in");
      assert.equal(await more.textContent(), await say("Load more"));

      // scrolled to the end again: the last page, its repeat shown once
      await toEnd();
      await cards.nth(ALL.length - 1).waitFor();
      await page.waitForTimeout(300);
      assert.deepEqual(asked, [0, 1, 1, 2]);
      const ids = await cards.evaluateAll((cs) => cs.map((c) => c.dataset.id));
      assert.deepEqual(ids, ALL.map((c) => c.id));
      assert.equal(await more.count(), 0, "Load more past the last page");

      // a group opened: its rules in order, in words, a row each on its
      // stage, then what the rest go to
      await cards.nth(5).click();
      const rows = view.locator(".rt-gal-detail .rt-gf-rows > li");
      await rows.nth(2).waitFor();
      assert.deepEqual(await rows.locator("> b").allTextContents(), [await say("has an image"), await say("compacting"), await say("Any other turn")]);
      await rows.nth(0).click();
      const line = rows.nth(0).locator("> small");
      await line.waitFor();
      assert.equal(await rows.nth(0).getAttribute("aria-expanded"), "true");
      assert.deepEqual(await rows.locator("> small").allTextContents(), [`${await say("has an image")} → x, y`, `${await say("compacting")} → y`]);
      assert.equal(await view.locator(".rt-gal-how dt").nth(1).textContent(), await say("Rules"));
      await page.keyboard.press("Escape");
      await cards.nth(ALL.length - 1).waitFor();
      assert.deepEqual(asked, [0, 1, 1, 2], "back from a group asked for a page");
      assert.deepEqual(errors, []);
    });
  }
}
