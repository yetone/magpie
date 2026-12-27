// Run with Node's test runner and Playwright on the module path; see README.md.
// Add provider glides the Providers page down to the catalog under its list
// (yetone: 点击这个按钮应该是特别丝滑地滚动到下面。动画要特别令人舒适), and
// opens no sheet. The catalog's head stops right under the page's held one,
// or as far as the page goes. On the way it never goes back or leaps, starts
// and lands softly, and a frame that comes late is a pause. A wheel, or a
// press on the page, takes over; a second press of the button doesn't. The
// next Tab is the catalog's first button, the partners' light waits for the
// page to be at rest, and a row that grows above it on the way is reckoned
// with. Reduced motion goes there at once. A search that finds providers and
// nothing to add is put away; one that finds neither opens the sheet with
// its words. Every language, at 1280px, 900px and 420px; no backend, the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const partner = (id, name) => ({ id, name, icon: "generic", kind: "partner", sponsored: true, chat: `https://api.${id}.example.com/v1`, notes: { en: "Fast relay" } });
const presets = [partner("acme", "Acme AI"), partner("beta", "Beta Relay"),
  ...Array.from({ length: 90 }, (_, i) => ({ id: "v" + i, name: "Vendor " + i, icon: "generic", kind: i < 45 ? "vendor" : "relay", chat: `https://api.v${i}.example.com/v1` }))];
const rows = (n) => Array.from({ length: n }, (_, i) => ({ id: "p" + i, name: "Provider " + i, icon: "generic", chat: `https://p${i}.example.com/v1`, models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }));

function server(lang, list) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/api/partner") return route.fulfill({ status: 204, body: "" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: list, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// The page's frames are told the time by the test, so what is measured is
// the glide and not how busy the machine is: each frame is `tick` after the
// last, but for frame `late.at`, `late.by` after it. Every frame of the way
// is kept in `seen`: where the page is, and whether the partners' light is on.
const clock = () => {
  const raf = window.requestAnimationFrame.bind(window), c = window.clock = { tick: 1000 / 60, late: null, seen: null, at: 0, real: 0 };
  const now = (real) => {
    if (real === c.real) return c.at;
    c.at += !c.real ? real : c.seen ? (c.seen.length === c.late?.at ? c.late.by : c.tick) : real - c.real;
    c.real = real;
    c.seen?.push({ top: document.querySelector("#view-providers").scrollTop, lit: !!document.querySelector("#pvBelow .lit") });
    return c.at;
  };
  // from frame `stop` of the way on, the frames wait for go()
  c.waiting = [];
  c.go = () => { c.stop = 0; for (const f of c.waiting.splice(0)) window.requestAnimationFrame(f); };
  window.requestAnimationFrame = (f) => raf((real) => { if (c.stop && c.seen?.length >= c.stop && real !== c.real) c.waiting.push(f); else f(now(real)); });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Add provider glides to the catalog under the list", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async ({ lang = "en", width = 1280, height = 760, list = rows(24), reducedMotion = "no-preference", tick } = {}) => {
      const page = await (await browser.newContext({ viewport: { width, height }, reducedMotion })).newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(clock);
      await page.route("**/*", server(lang, list));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      await page.locator("#pvBelow .tile").first().waitFor({ state: "attached" });
      await page.evaluate((tick) => {
        if (tick) clock.tick = tick;
        document.querySelector("#addProvider").addEventListener("click", () => { clock.seen ||= []; }, true);
      }, tick);
      return { page, add: page.locator("#addProvider"), done: async () => { assert.deepEqual(errors, []); await page.context().close(); } };
    };
    // the page at rest: ten frames with nothing moved
    const rest = (page) => page.evaluate(() => new Promise((r) => {
      let still = 0, was = -1;
      const f = () => { const top = document.querySelector("#view-providers").scrollTop; still = top === was ? still + 1 : 0; was = top; still > 10 ? r() : requestAnimationFrame(f); };
      requestAnimationFrame(f);
    }));
    const at = (page) => page.evaluate(() => {
      const v = document.querySelector("#view-providers"), box = document.querySelector("#pvBelow"), head = box.querySelector(".row-head"), pinned = document.querySelector("#pvHead").getBoundingClientRect();
      return {
        top: v.scrollTop, end: Math.round(v.scrollHeight - v.clientHeight - v.scrollTop), gap: head ? head.getBoundingClientRect().top - pinned.bottom : null,
        held: Math.round(pinned.top - v.getBoundingClientRect().top), sheet: !document.querySelector("#addSheet").hidden, focus: document.activeElement.id, over: v.scrollWidth - v.clientWidth,
      };
    });
    const landed = (got, what) => {
      assert.equal(got.sheet, false, what + ": no sheet");
      assert(got.gap >= 4 && got.gap <= 24, `${what}: the catalog's head is ${got.gap}px under the held one`);
      assert(got.held <= 16 && got.over <= 0, `${what}: the page's head is held, and nothing is wider than the page: ${JSON.stringify(got)}`);
    };

    for (const lang of langs) for (const width of [1280, 900, 420]) await t.test(lang + " " + width, async () => {
      const { page, add, done } = await open({ lang, width });
      await add.click();
      await rest(page);
      const got = await at(page);
      landed(got, lang + " " + width);
      assert.equal(got.focus, "pvBelow");
      await done();
    });

    await t.test("the way there is smooth", async () => {
      for (const n of [12, 24, 60]) {
        const { page, add, done } = await open({ list: rows(n) });
        await add.click();
        await rest(page);
        const seen = await page.evaluate(() => clock.seen), tops = seen.map((x) => x.top), way = tops.at(-1);
        const by = tops.slice(1).map((x, i) => x - tops[i]), first = by.findIndex((x) => x > 0), last = by.findLastIndex((x) => x > 0), peak = Math.max(...by);
        const frames = last - first + 1, said = `${n} providers, ${way}px in ${frames} frames: ${by.slice(first, last + 1).join(" ")}`;
        assert(way > 300, said);
        assert(by.every((x) => x >= 0), "never back: " + said);
        // under a second, and the longer the way the longer it takes
        assert(frames >= 20 && frames <= 56, said);
        // it answers in the first frames, and the fastest is no leap
        assert(first <= 3, "answers at once: " + said);
        assert(peak <= way / frames * 2.2 + 2, "no frame leaps: " + said);
        // it gathers speed and lets it go: no frame changes it by much, and
        // both ends are soft
        for (let i = 1; i < by.length; i++) assert(Math.abs(by[i] - by[i - 1]) <= Math.max(4, peak * .22), `frame ${i}: ` + said);
        assert(by[first] <= Math.max(4, peak * .2) && by[last] <= Math.max(3, peak * .08), "soft at both ends: " + said);
        // the partners' light is for the page at rest
        assert(!seen.slice(0, last + 1).some((x) => x.lit), "no light on the way");
        await page.locator("#pvBelow .lit").first().waitFor();
        await done();
      }
    });

    await t.test("a frame that comes late is a pause, not a leap", async () => {
      const { page, add, done } = await open();
      await page.evaluate(() => { clock.late = { at: 14, by: 400 }; });
      await add.click();
      await rest(page);
      const tops = await page.evaluate(() => clock.seen.map((x) => x.top)), by = tops.slice(1).map((x, i) => x - tops[i]);
      assert(Math.max(...by) <= tops.at(-1) * .22, by.join(" "));
      landed(await at(page), "after it");
      await done();
    });

    await t.test("the reader takes over", async () => {
      // a slow clock: the glide is far from over when they do
      for (const how of ["wheel", "press", "key"]) {
        const { page, add, done } = await open({ tick: 4 });
        await add.click();
        await page.waitForFunction(() => document.querySelector("#view-providers").scrollTop > 60);
        const view = await page.locator("#view-providers").boundingBox();
        await page.mouse.move(view.x + 3, view.y + view.height / 2);
        if (how === "wheel") await page.mouse.wheel(0, -20);
        else if (how === "press") { await page.mouse.down(); await page.mouse.up(); }
        else await page.keyboard.press("ArrowUp");
        await rest(page);
        const got = await at(page);
        assert(got.gap > 200, `${how}: it stopped on the way: ${JSON.stringify(got)}`);
        assert.equal(got.sheet, false);
        await done();
      }
    });

    // The page's frames wait at the nth of the way for the second press. A
    // click holds the page where it was, and put the glide back: some frames
    // of it (it shook as it set off) or, on a busy machine, all (it stayed).
    // So the way is the one of a single press, frame by frame.
    const way = (page) => page.evaluate(() => clock.seen.map((x) => x.top).filter((x, i, all) => !i || x !== all[i - 1]));
    let once;
    for (const nth of [0, 1, 2, 4, 12, 40]) await t.test(nth ? `pressed again at frame ${nth} of the way, and pressed there` : "pressed once, and pressed there", async () => {
      const { page, add, done } = await open({ tick: 10 });
      await page.evaluate((nth) => { clock.stop = nth; }, nth);
      await add.click();
      if (nth) {
        await page.waitForFunction(() => clock.waiting.length, null, { polling: 20 });
        await add.click({ force: true });
        await page.evaluate(() => clock.go());
      }
      await rest(page);
      const got = await at(page);
      landed(got, "twice");
      const tops = await way(page);
      assert(tops.length > 20 && tops.every((x, i) => !i || x >= tops[i - 1]), "one glide");
      once ||= tops;
      assert.deepEqual(tops, once);
      await add.click();
      await rest(page);
      assert.equal((await at(page)).top, got.top, "it is there already");
      await done();
    });

    await t.test("by the keyboard, the next Tab is the catalog's", async () => {
      const { page, add, done } = await open();
      await add.focus();
      await page.keyboard.press("Enter");
      await rest(page);
      const got = await at(page);
      landed(got, "Enter");
      assert.equal(await page.locator("#pvBelow").evaluate((b) => getComputedStyle(b).outlineStyle), "none");
      await page.keyboard.press(engine === "webkit" ? "Alt+Tab" : "Tab");
      assert.equal(await page.evaluate(() => !!document.activeElement.closest("#pvBelow") && document.activeElement.id !== "pvBelow"), true);
      assert.equal((await at(page)).top, got.top, "nothing moved");
      await done();
    });

    await t.test("a row that grows on the way", async () => {
      const { page, add, done } = await open({ tick: 10 });
      await add.click();
      await page.waitForFunction(() => document.querySelector("#view-providers").scrollTop > 60);
      await page.evaluate(() => { document.querySelector("#providers .row.provider:last-child").style.minHeight = "260px"; });
      await rest(page);
      landed(await at(page), "grown");
      const tops = await page.evaluate(() => clock.seen.map((x) => x.top)), by = tops.slice(1).map((x, i) => x - tops[i]);
      assert(Math.max(...by) <= 90, "glided over, no leap: " + by.join(" "));
      await done();
    });

    await t.test("a short catalog: as far as the page goes", async () => {
      const { page, add, done } = await open({ height: 2600, list: rows(40) });
      await add.click();
      await rest(page);
      const got = await at(page);
      assert.deepEqual([got.sheet, got.end], [false, 0]);
      assert(got.gap > 24, "no room is made under it: " + got.gap);
      await done();
    });

    await t.test("reduced motion goes there at once", async () => {
      const { page, add, done } = await open({ reducedMotion: "reduce" });
      await add.click();
      await rest(page);
      landed(await at(page), "reduced");
      const tops = await page.evaluate(() => clock.seen.map((x) => x.top));
      assert.equal(new Set(tops).size, 1, "no frame on the way: " + tops.join(" "));
      await done();
    });

    await t.test("with a search", async () => {
      const { page, add, done } = await open();
      const q = page.locator("#pvQ");
      // found among the providers, nothing of it to add: put away
      await q.fill("Provider 1");
      await page.locator("#pvBelow").waitFor({ state: "hidden" });
      await add.click();
      await rest(page);
      landed(await at(page), "a search put away");
      assert.equal(await q.inputValue(), "");
      assert.equal(await page.locator("#providers .row.provider:not([hidden])").count(), 24);
      // found in the catalog: kept
      await q.fill("Vendor 12");
      await add.click();
      await rest(page);
      assert.deepEqual([await q.inputValue(), (await at(page)).sheet, await page.locator("#pvBelow .tile").count()], ["Vendor 12", false, 1]);
      // in neither: the sheet, with the words
      await q.fill("nowhere");
      await page.locator("#pvBelow").waitFor({ state: "hidden" });
      await add.click();
      assert.equal(await page.locator("#addSheet .find").inputValue(), "nowhere");
      await done();
    });
  });
}
