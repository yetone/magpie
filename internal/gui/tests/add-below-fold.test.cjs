// Run with Node's test runner and Playwright on the module path; see README.md.
// The catalog under the Providers page's list folds by its own head (chen on
// Discord: 点击「添加供应商」可以折叠下面的内容). It starts open, and the choice
// is kept from run to run. The partners stay in sight whatever it says, and so
// do Custom provider and Import… at the end of the head's line: only what
// comes after the partners folds. A search shows its finds in what is folded,
// Add provider opens it before gliding there, until the page is left, and a
// sign-in under way in it can't be folded away; none changes the choice. The list drawn again keeps it, with the focus on
// the head. The pressed head stays where it was, though the page is shorter
// now, unless that would leave the window nearly blank: then the page shows
// its end, as after any click (app.js hold). Every language, at 1280px, 900px and
// 420px; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { wheelTo, settled } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

const partner = (id, name) => ({ id, name, icon: "generic", kind: "partner", sponsored: true, chat: `https://api.${id}.example.com/v1`, notes: { en: "Fast relay", zh: "快速中转" } });
const partners = [partner("acme", "Acme AI"), partner("beta", "Beta Relay")];
const presets = [
  ...Array.from({ length: 30 }, (_, i) => ({ id: "v" + i, name: "Vendor " + i, icon: "generic", kind: "vendor", chat: `https://v${i}.example.com/v1` })),
  { id: "openrouter", name: "OpenRouter", icon: "openrouter", kind: "relay", chat: "https://openrouter.example.com/v1" },
];
const rows = (n) => Array.from({ length: n }, (_, i) => ({ id: "p" + i, name: "Provider " + i, icon: "generic", chat: `https://p${i}.example.com/v1`, models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }));

function server(lang, list, some) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: list, presets: [...some, ...presets], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/signin")) return json({ id: "s1", agent: "claude", state: "installing" });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const L = { en: "Add a provider", zh: "添加供应商", "zh-TW": "新增供應商", ja: "プロバイダを追加", de: "Anbieter hinzufügen", ko: "Provider 추가" };

// what is in sight under the head, and what the head says of itself
const state = (page) => page.evaluate(() => {
  const seen = (e) => !!e && e.checkVisibility();
  const box = document.querySelector("#pvBelow"), fold = box.querySelector(".row-head .fold");
  const tiles = [...box.querySelectorAll(".tile")].filter(seen);
  return {
    open: fold.getAttribute("aria-expanded"), disabled: fold.disabled, says: fold.textContent, controls: !!document.getElementById(fold.getAttribute("aria-controls")),
    partners: tiles.filter((x) => x.dataset.partner).length, others: tiles.filter((x) => !x.dataset.partner).length,
    tools: [...box.querySelectorAll(".add-tools button")].filter(seen).length,
    sections: [...box.querySelectorAll(".kind")].filter(seen).length,
  };
});
const top = (page, sel) => page.locator(sel).evaluate((e) => e.getBoundingClientRect().top);
const FOLD = "#pvBelow > .row-head .fold";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the catalog under the list folds", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const drawn = async (page) => {
      await page.locator("#providers .row.provider[data-id]").first().waitFor();
      await page.locator("#pvBelow .tile").first().waitFor({ state: "attached" });
      await settled(page);
    };
    const open = async ({ lang = "en", width = 1280, height = 760, n = 4, some = partners } = {}) => {
      const page = await (await browser.newContext({ viewport: { width, height } })).newPage();
      page.setDefaultTimeout(30000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, rows(n), some));
      await page.goto("http://magpie.test/?view=providers");
      await drawn(page);
      return { page, done: async () => { assert.deepEqual(errors, []); await page.context().close(); } };
    };

    for (const lang of Object.keys(L)) for (const width of [1280, 900, 420]) await t.test(lang + " " + width, async () => {
      const { page, done } = await open({ lang, width, n: 10 });
      const was = await state(page);
      assert.deepEqual([was.open, was.says, was.controls, was.partners, was.tools], ["true", L[lang], true, 2, 2]);
      assert(was.others >= presets.length, "starts open");

      await wheelTo(page, page.locator(FOLD), 420);
      const at = await top(page, FOLD);
      assert(await page.locator("#view-providers").evaluate((v) => v.scrollTop) > 50, "the page is scrolled down");
      await page.locator(FOLD).click();
      const shut = await state(page);
      assert.deepEqual([shut.open, shut.partners, shut.tools, shut.others, shut.sections], ["false", 2, 2, 0, 1], "only what comes after the partners folds");
      await settled(page);
      assert(Math.abs(await top(page, FOLD) - at) <= 1, "folding moved the pressed head");
      // nothing sticks out to the side, or lies over the head
      const box = await page.evaluate(() => {
        const v = document.querySelector("#view-providers"), f = document.querySelector("#pvBelow > .row-head .fold").getBoundingClientRect(), tools = document.querySelector("#pvBelow .add-tools").getBoundingClientRect();
        return { wide: v.scrollWidth - v.clientWidth, apart: tools.left >= f.right || tools.top >= f.bottom - 1, right: f.right <= innerWidth };
      });
      assert.deepEqual(box, { wide: 0, apart: true, right: true });
      if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `add-below-fold-${engine}-${lang}-${width}.png`) });

      // kept from run to run, and opened again as it was
      await page.reload();
      await drawn(page);
      assert.deepEqual(await state(page), shut, "the choice is kept");
      await wheelTo(page, page.locator(FOLD));
      await page.locator(FOLD).click();
      assert.deepEqual(await state(page), was);
      await done();
    });

    await t.test("folded at the top of the window, the page shows its end", async () => {
      const { page, done } = await open({ n: 24 });
      await wheelTo(page, page.locator(FOLD), 90);
      assert(await top(page, FOLD) < 140, "the head is at the top of the window");
      await page.locator(FOLD).click();
      await settled(page);
      const got = await page.evaluate(() => {
        const v = document.querySelector("#view-providers"), box = document.querySelector("#pvBelow").getBoundingClientRect(), r = v.getBoundingClientRect();
        return { left: v.scrollHeight - v.clientHeight - v.scrollTop, blank: r.bottom - box.bottom, head: box.top - r.top };
      });
      assert(got.left < 2 && got.blank < 60 && got.head > 0, JSON.stringify(got));
      await done();
    });

    await t.test("by the keyboard, and drawn again", async () => {
      const { page, done } = await open();
      await page.locator(FOLD).focus();
      await page.keyboard.press("Enter");
      assert.equal((await state(page)).open, "false");
      // the page's answers coming in draw the block again: still folded, the
      // chevron doesn't turn anew, and the focus is on the head
      const again = await page.evaluate(() => {
        const old = document.querySelector("#pvBelow > .row-head .fold");
        window.drawBelow();
        const now = document.querySelector("#pvBelow > .row-head .fold");
        return { new: now !== old, moving: document.querySelector("#pvBelow").getAnimations({ subtree: true }).filter((a) => a.transitionProperty).length, focus: document.activeElement === now };
      });
      assert.deepEqual(again, { new: true, moving: 0, focus: true });
      assert.equal((await state(page)).others, 0);
      await page.keyboard.press("Space");
      assert.equal((await state(page)).open, "true");
      await done();
    });

    await t.test("a search shows its finds, and leaves the choice", async () => {
      const { page, done } = await open();
      await wheelTo(page, page.locator(FOLD));
      await page.locator(FOLD).click();
      const shut = await state(page);
      const q = page.locator("#pvQ");
      if (!await q.isVisible()) await page.locator("#pvHead .find").first().click();
      await q.fill("Vendor 12");
      await page.waitForFunction(() => document.querySelectorAll("#pvBelow .tile").length === 1);
      const found = await state(page);
      assert.deepEqual([found.others, found.open, found.disabled], [1, "true", true]);
      await q.fill("");
      await page.waitForFunction(() => document.querySelectorAll("#pvBelow .tile").length > 1);
      assert.deepEqual(await state(page), shut);
      await done();
    });

    await t.test("Add provider opens it on the way, until the page is left", async () => {
      const { page, done } = await open({ n: 24 });
      await page.locator(FOLD).focus();
      await page.keyboard.press("Enter");
      assert.equal((await state(page)).open, "false");
      await page.evaluate(() => { document.querySelector("#view-providers").scrollTop = 0; });
      await page.mouse.move(400, 300);
      await page.mouse.wheel(0, -20000);
      await page.waitForFunction(() => document.querySelector("#view-providers").scrollTop === 0);
      await page.locator("#addProvider").click();
      await page.waitForFunction(() => document.activeElement.id === "pvBelow");
      const got = await state(page);
      assert.equal(got.open, "true");
      assert(got.others >= presets.length);
      // its head under the page's held one, which the folded page was too
      // short for
      const [head, held] = [await top(page, "#pvBelow > .row-head"), await page.locator("#pvHead").evaluate((e) => e.getBoundingClientRect().bottom)];
      assert(head >= held && head - held < 40, `the block's head is ${head - held}px under the held one`);
      // another page and back: as the reader chose it
      await page.evaluate(() => { document.querySelector("#view-providers").hidden = true; });
      await page.waitForFunction(() => document.querySelector("#pvBelow > .row-head .fold").getAttribute("aria-expanded") === "false");
      await page.evaluate(() => { document.querySelector("#view-providers").hidden = false; });
      assert.equal((await state(page)).others, 0);
      await done();
    });

    await t.test("a sign-in under way in it stays in sight", async () => {
      const { page, done } = await open();
      await page.evaluate(() => { localStorage.setItem("magpie.addBelowFolded", "1"); });
      await page.reload();
      await drawn(page);
      assert.equal((await state(page)).open, "false");
      await page.locator("#addProvider").click();
      const tile = page.locator('#pvBelow .tile[data-pick="Claude"]');
      await wheelTo(page, tile, 400);
      await tile.locator(".n").click();
      await page.locator("#pvBelow .signing").waitFor();
      // past the page being left, which ends what Add provider opened
      await page.evaluate(() => { document.querySelector("#view-providers").hidden = true; });
      await page.evaluate(() => { document.querySelector("#view-providers").hidden = false; });
      const got = await state(page);
      assert.deepEqual([got.open, got.disabled], ["true", true]);
      assert(await page.locator("#pvBelow .signing").isVisible());
      assert.equal(await page.evaluate(() => localStorage.getItem("magpie.addBelowFolded")), "1", "the choice is the reader's");
      await done();
    });

    await t.test("with no partner to show, the head stays with its tools", async () => {
      const { page, done } = await open({ some: [] });
      await wheelTo(page, page.locator(FOLD));
      await page.locator(FOLD).click();
      const shut = await state(page);
      assert.deepEqual([shut.open, shut.partners, shut.others, shut.tools, shut.sections], ["false", 0, 0, 2, 0]);
      await page.locator(FOLD).click();
      assert.equal((await state(page)).open, "true");
      await done();
    });
  });
}
