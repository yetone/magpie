// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's newest artifacts (plugins/library/panelart.js; asked on
// X by @WJaunita45604): the panel's Artifacts tab, beside Agents (out of
// the Agents tab for Phoen1xCode on Discord), the five newest, each opened
// in the browser as Work › Artifacts opens it, and Open Artifacts opening
// the window there. None, or the Library turned off, and the tab isn't
// there; a panel left on it opens on it again. It is that tab's alone: the
// others, Agents too, are as tall as without it. A narrow panel cuts a
// long title, never the row, and the panel's width holds every tab's name.
// APIs are mocked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOUR = 3600e3;
const arts = Array.from({ length: 7 }, (_, i) => ({
  id: "art" + i,
  title: i === 0 ? "A very long title for the weekly report of every commit, with its chart and its notes" : "Page " + i,
  url: "http://127.0.0.1:3425/a/art" + i + "/",
  updated: new Date(Date.now() - (i + 1) * HOUR).toISOString(),
  versions: [{ n: 1, url: "http://127.0.0.1:3425/a/art" + i + "@1/" }],
}));
const agents = [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }];

function serve(lang, seen, opts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,featuresOff:${JSON.stringify(opts.off || [])}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings: { theme: "light", lang, tray: "panel" } });
    if (url.pathname === "/api/artifacts") {
      seen.reads.push(url.search);
      return json({ artifacts: opts.arts() });
    }
    if (url.pathname === "/api/open") { seen.posts.push(["open", req.postDataJSON()]); return json({}); }
    if (url.pathname === "/api/window/main") { seen.posts.push(["main", url.search]); return json({}); }
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function panel(browser, lang, opts, width = 340, tab = "agents") {
  const seen = { reads: [], posts: [] }, errors = [];
  const context = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" });
  await context.addInitScript((tab) => { try { localStorage.setItem("magpie.panelTab", tab); } catch {} }, tab);
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, seen, opts));
  await page.goto("http://magpie.test/?mode=panel");
  await page.waitForFunction(() => typeof fit === "function" && document.querySelector("#agents .row.agent"));
  return { page, seen, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the panel's Artifacts tab shows the newest artifacts`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(async () => { await browser.close(); });
      let list = arts;
      const { page, seen, errors } = await panel(browser, lang, { arts: () => list });
      await page.waitForFunction(() => document.querySelectorAll("#panelArt .pa-row").length);
      const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);

      // a tab of its own, beside Agents, named in the panel's language; the
      // Agents tab has none of it
      const tab = page.locator('#ptabs [data-ptab="art"]');
      await tab.waitFor();
      assert.equal(await tab.textContent(), await tr("Artifacts"));
      assert.equal(await page.evaluate(() => document.querySelector('#ptabs [data-ptab="art"]').previousElementSibling.dataset.ptab), "agents");
      assert.equal(await page.locator("#panelArt").isVisible(), false, "the Agents tab shows no artifacts");
      await tab.click();
      assert.equal(await page.evaluate(() => [panelTab, document.body.dataset.ptab].join()), "art,art");
      assert.equal(await page.locator("#panelArt").isVisible(), true);
      assert.equal(await page.locator("#agents").isVisible(), false);

      // the five newest, in the page's order, read five at a time
      assert.deepEqual(await page.$$eval("#panelArt .pa-row", (rs) => rs.map((r) => r.dataset.id)), ["art0", "art1", "art2", "art3", "art4"]);
      assert.deepEqual(seen.reads, ["?recent=5"]);
      assert.equal(await page.locator("#panelArt .pa-row .name").nth(1).textContent(), "Page 1");
      assert.equal(await page.locator("#panelArt .pa-row .pa-ago").first().textContent(), await page.evaluate((w) => ago(w), arts[0].updated));
      // its head in the panel's language: the way to the rest (the tab
      // names it, so no title)
      const all = await tr("Open Artifacts");
      if (lang !== "en") assert.notEqual(all, "Open Artifacts", "Open Artifacts is said in " + lang);
      assert.equal(await page.locator("#panelArt .pa-all").textContent(), all);
      assert.equal(await page.locator("#panelArt .label").count(), 0);

      // a narrow panel: the long title is cut, the row and its time are whole
      const fits = await page.evaluate(() => {
        const sec = document.querySelector("#panelArt"), r = sec.querySelector(".pa-row"), n = r.querySelector(".name"), a = r.querySelector(".pa-ago"), all = sec.querySelector(".pa-all");
        const rb = r.getBoundingClientRect(), ab = a.getBoundingClientRect(), sb = sec.getBoundingClientRect(), hb = all.getBoundingClientRect();
        return { cut: n.scrollWidth > n.clientWidth, inRow: ab.right <= rb.right + 0.5 && ab.width > 0, rowFits: r.scrollWidth <= r.clientWidth, head: hb.right <= sb.right + 0.5, view: document.querySelector("#view-agents").scrollWidth <= document.querySelector("#view-agents").clientWidth };
      });
      assert.deepEqual(fits, { cut: true, inRow: true, rowFits: true, head: true, view: true });

      // a row opens the page in the browser; Open Artifacts, the window's page
      await page.locator("#panelArt .pa-row").nth(2).click();
      await page.locator("#panelArt .pa-row").nth(3).focus();
      await page.keyboard.press("Enter");
      await page.locator("#panelArt .pa-all").click();
      await expectPosts(seen, [["open", { url: arts[2].url }], ["open", { url: arts[3].url }], ["main", "?view=artifacts"]]);

      // the Artifacts tab's alone: another tab is as tall with it as
      // without it, and the Artifacts tab grows by it (each pair measured
      // in one go, so a tab drawing what it read can't come between)
      const both = () => page.evaluate(() => {
        const sec = document.querySelector("#panelArt"), cs = getComputedStyle(sec);
        const tall = () => { fit.last = undefined; fit(); return fit.last; };
        const own = sec.offsetHeight + parseFloat(cs.marginTop) + parseFloat(cs.marginBottom), on = tall();
        sec.hidden = true;
        const off = tall();
        sec.hidden = false;
        return { on, off, own };
      });
      const ag = await both();
      assert(ag.own > 100 && Math.abs(ag.on - ag.off - ag.own) <= 1, `the Artifacts tab grows by the section: ${JSON.stringify(ag)}`);
      for (const tab of ["agents", "usage", "stats", "routing"]) {
        // the tab as app.css and fit read it (a tab with nothing to show,
        // as Usage here with no plan, has no button for setPanelTab)
        await page.evaluate((tab) => { document.body.dataset.ptab = tab; }, tab);
        assert.equal(await page.locator("#panelArt").isVisible(), false, "no artifacts on " + tab);
        const m = await both();
        assert.equal(m.on, m.off, tab + " is as tall without the artifacts");
      }
      await page.evaluate(() => setPanelTab("art"));
      assert.equal(await page.locator("#panelArt").isVisible(), true);

      // the panel's own width holds every tab's name, Allowances and
      // Routing too, in every language
      await page.setViewportSize({ width: 440, height: 640 });
      const names = await page.evaluate(() => {
        const bar = document.querySelector("#ptabs"), usage = bar.querySelector('[data-ptab="usage"]'), was = usage.hidden;
        usage.hidden = false;
        const shown = [...bar.querySelectorAll("button")].filter((b) => b.offsetWidth);
        const out = { n: shown.length, cut: shown.filter((b) => b.scrollWidth > b.clientWidth || b.querySelector("span").getBoundingClientRect().right > b.getBoundingClientRect().right + 0.5).map((b) => b.dataset.ptab), bar: bar.scrollWidth <= bar.clientWidth };
        usage.hidden = was;
        return out;
      });
      assert.deepEqual(names, { n: 5, cut: [], bar: true });

      // all of them deleted: shown again, the tab is gone and the panel is
      // on Agents (a show within two seconds of the last read keeps what
      // it read)
      list = [];
      await page.waitForTimeout(2100);
      await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
      await page.waitForFunction(() => document.querySelector("#panelArt").hidden);
      assert.equal(await page.locator("#panelArt").isVisible(), false);
      assert.equal(await tab.isVisible(), false);
      assert.equal(await page.evaluate(() => [panelTab, document.body.dataset.ptab].join()), "agents,agents");
      assert.equal(await page.locator("#agents").isVisible(), true);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: no artifacts, or the Library off, and there is no tab; a panel left on it opens on it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(async () => { await browser.close(); });
    // left on the tab: opened on it again
    const left = await panel(browser, "en", { arts: () => arts }, 340, "art");
    await left.page.waitForFunction(() => document.querySelectorAll("#panelArt .pa-row").length === 5);
    assert.equal(await left.page.evaluate(() => [panelTab, document.body.dataset.ptab].join()), "art,art");
    assert.equal(await left.page.locator("#panelArt").isVisible(), true);
    assert.deepEqual(left.errors, []);

    // left on it, and there are none now: no tab, the panel on Agents
    const none = await panel(browser, "en", { arts: () => [] }, 340, "art");
    for (let i = 0; i < 250 && !none.seen.reads.length; i++) await new Promise((r) => setTimeout(r, 20));
    assert.deepEqual(none.seen.reads, ["?recent=5"]);
    await none.page.waitForFunction(() => document.querySelector("#panelArt").hidden && !document.querySelector("#panelArt .pa-row"));
    await none.page.waitForFunction(() => document.querySelector('#ptabs [data-ptab="art"]').hidden);
    assert.equal(await none.page.locator("#panelArt").isVisible(), false);
    assert.equal(await none.page.evaluate(() => [panelTab, document.body.dataset.ptab].join()), "agents,agents");
    assert.equal(await none.page.locator("#agents").isVisible(), true);
    assert.deepEqual(none.errors, []);

    const off = await panel(browser, "en", { arts: () => arts, off: ["library"] });
    // shown again too: still nothing read
    await off.page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await off.page.evaluate(() => new Promise((r) => setTimeout(r, 50)));
    assert.equal(await off.page.locator("#panelArt").isVisible(), false);
    assert.equal(await off.page.locator('#ptabs [data-ptab="art"]').isVisible(), false, "no tab while the Library is off");
    assert.deepEqual(off.seen.reads, [], "nothing is read while the Library is off");
    assert.deepEqual(off.errors, []);
  });
}

async function expectPosts(seen, want) {
  for (let i = 0; i < 50 && seen.posts.length < want.length; i++) await new Promise((r) => setTimeout(r, 20));
  assert.deepEqual(seen.posts, want);
}
