// Run with Node's test runner and Playwright on the module path; see README.md.
// The catalog under the Providers list has Custom provider and Import… in its
// own row. Once that row has gone under the page's held head they dock into
// it, right before Add provider, and are given back as the row comes out
// (yetone: 向上滚动这两个按钮消失之后，为什么不会自动吸附到这个Header上). The
// head never grows, nothing of the page moves but by the reader's wheel, and
// in every language and width they fit: nothing cut, covered or run out. They
// do what the row's do, and the focus comes back to them. Away, the dock is
// empty; it is away in the add sheet, while selecting and with the row not
// there. Every language, wide to a phone; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1590, 1024, 760, 620, 560, 390];

const providers = Array.from({ length: 14 }, (_, i) => ({ id: "relay-" + i, name: "Relay " + i, icon: "openai", preset: "", host: `api.relay-${i}.example.com`, models: [], agents: [], key: { set: true, masked: "sk-…" + String(1000 + i) } }));
// enough of them that the page scrolls on well past the row at every width
const presets = Array.from({ length: 150 }, (_, i) => ({ id: "vendor-" + i, name: "Vendor " + i, icon: "openai", kind: "vendor", chat: `https://api.vendor-${i}.example.com/v1`, added: false }));

function server(lang, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const settled = (page) => page.evaluate(async () => {
  await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
  await Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {})));
  await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
});
// the reader's own wheel until the row's top is px under the head's bottom
// (less than nothing: under the head)
async function rowAt(page, px) {
  const view = await page.locator("#view-providers").boundingBox();
  await page.mouse.move(view.x + view.width / 2, view.y + view.height * 0.7);
  for (let i = 0; i < 20; i++) {
    const [by, at] = await page.evaluate((px) => {
      const row = document.querySelector("#pvBelow .add-tools").getBoundingClientRect(), head = document.querySelector("#pvHead").getBoundingClientRect();
      return [Math.round(row.top - head.bottom - px), document.querySelector("#view-providers").scrollTop];
    }, px);
    if (Math.abs(by) < 2) return settled(page);
    await page.mouse.wheel(0, by);
    await page.waitForFunction((at) => document.querySelector("#view-providers").scrollTop !== at, at);
    await settled(page);
  }
  assert.fail("the row never came to " + px);
}

const look = (page) => page.evaluate(() => {
  const r = (e) => { const b = e.getBoundingClientRect(); return { left: b.left, right: b.right, top: b.top, bottom: b.bottom }; };
  const head = document.querySelector("#pvHead"), dock = document.querySelector("#pvDock"), view = document.querySelector("#view-providers");
  const seen = [...head.querySelectorAll("#pvQ, button")].filter((x) => x.getClientRects().length && !x.closest("[inert]"));
  const clear = (e) => { const b = e.getBoundingClientRect(), hit = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2); return hit === e || e.contains(hit); };
  return {
    docked: !!dock && !dock.hidden && !dock.inert, held: dock?.childElementCount, order: [...head.children].map((x) => x.id),
    head: r(head), boxes: seen.map((x) => ({ is: x.id || x.dataset.pick, ...r(x), clear: clear(x), cut: x.id !== "pvQ" && x.scrollWidth > x.clientWidth + 1 })),
    tall: view.scrollHeight, over: view.scrollWidth - view.clientWidth, scroll: view.scrollTop,
    names: [...(dock?.children || [])].map((x) => x.ariaLabel || x.textContent), row: [...document.querySelectorAll("#pvBelow .add-tools button")].map((x) => x.textContent),
  };
});
const at = (page) => page.locator("#view-providers").evaluate((v) => v.scrollTop);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Custom provider and Import… dock into the Providers head", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, o = {}) => {
      const page = await (await browser.newContext({ viewport: { width, height: 700 }, ...o })).newPage();
      page.setDefaultTimeout(15000); // room for the boot on a loaded machine
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, width < 420));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator("#providers .row.provider[data-id]").nth(13).waitFor({ state: "attached" });
      await page.locator("#pvBelow .add-tools").waitFor({ state: "attached" });
      await settled(page);
      return { page, dock: page.locator("#pvDock"), done: async () => { assert.deepEqual(errors, []); await page.context().close(); } };
    };

    for (const lang of LANGS) for (const width of WIDTHS) await t.test(lang + " " + width, async () => {
      const { page, done } = await open(lang, width);
      await rowAt(page, 8);
      const was = await look(page);
      assert.deepEqual([was.docked, was.held], [false, 0], "the row is there: nothing is docked");

      await rowAt(page, -40);
      const now = await look(page);
      assert.deepEqual([now.docked, now.held], [true, 2], "docked with the row gone");
      assert.deepEqual(now.names, now.row, "the same two, by their whole names");
      assert.equal(now.order.at(-1), "addProvider");
      assert.equal(now.order.at(-2), "pvDock");
      assert.deepEqual(now.boxes.map((b) => b.is), ["pvQ", "pvSelect", "pvMask", "custom", "import", "addProvider"]);
      for (const b of now.boxes) {
        assert(b.clear && !b.cut, "clear to press, its words whole: " + JSON.stringify(b));
        assert(b.left >= now.head.left - 1 && b.right <= now.head.right + 1 && b.top >= now.head.top - 1 && b.bottom <= now.head.bottom + 1, "in the head: " + JSON.stringify([b, now.head]));
        for (const c of now.boxes) if (c !== b) assert(b.right <= c.left + .5 || c.right <= b.left + .5 || b.bottom <= c.top + .5 || c.bottom <= b.top + .5, "apart: " + JSON.stringify([b, c]));
      }
      const add = now.boxes.at(-1), imp = now.boxes.at(-2), high = (b) => b.bottom - b.top;
      if (width > 600) assert(imp.right <= add.left && imp.top < add.bottom && imp.bottom > add.top, "right before Add provider");
      assert(Math.abs(high(now.head) - high(was.head)) < 1, `the head grew: ${high(was.head)} to ${high(now.head)}`);
      assert.deepEqual([now.tall, now.over], [was.tall, was.over], "the page is as long as it was");

      await rowAt(page, 8);
      const back = await look(page);
      assert.deepEqual([back.docked, back.held], [false, 0], "given back with the row");
      assert.deepEqual(back.boxes, was.boxes, "the head as it was");
      await done();
    });

    await t.test("they do what the row's do, and the page stays", async () => {
      const { page, dock, done } = await open("en", 1280);
      await rowAt(page, -200);
      const before = await at(page);
      const focus = () => page.evaluate(() => document.activeElement.closest("#pvDock [data-pick]")?.dataset.pick);
      await dock.locator('[data-pick="custom"]').click();
      await page.locator("#modal .editor").waitFor();
      await page.keyboard.press("Escape");
      await page.locator("#modal .editor").waitFor({ state: "detached" });
      await settled(page);
      assert.equal(await focus(), "custom");
      assert.equal(await at(page), before);
      await dock.locator('[data-pick="import"]').click();
      await page.locator("#modal").waitFor();
      await settled(page);
      await page.keyboard.press("Escape");
      await page.locator("#modal").waitFor({ state: "hidden" });
      await settled(page);
      assert.equal(await at(page), before);
      // drawn again they stay, the focus with them
      await dock.locator('[data-pick="import"]').focus();
      await page.evaluate(() => renderProviders());
      await settled(page);
      assert.deepEqual([(await look(page)).docked, await focus(), await at(page)], [true, "import", before]);
      // and it goes on in the row as that comes out
      await rowAt(page, 8);
      assert.equal(await page.evaluate(() => document.activeElement.closest("#pvBelow .add-tools [data-pick]")?.dataset.pick), "import");
      await done();
    });

    await t.test("away in the sheet, while selecting and with nothing found", async () => {
      const { page, dock, done } = await open("en", 1280);
      const away = () => page.waitForFunction(() => { const d = document.querySelector("#pvDock"); return d.hidden && !d.childElementCount; });
      await rowAt(page, -200);
      await page.locator("#pvSelect").click();
      await away();
      await page.locator("#pvSel .pv-done").click();
      await rowAt(page, -200);
      await dock.locator('[data-pick="custom"]').waitFor();
      await page.locator("#pvQ").fill("no such provider");
      await away();
      await page.locator("#pvQ").fill("");
      await rowAt(page, -200);
      await dock.locator('[data-pick="custom"]').waitFor();
      await openAdd(page);
      await page.locator("#addSheet .tile").first().waitFor();
      assert.equal(await dock.isVisible(), false);
      await done();
    });

    await t.test("a window made narrower and wider again has room for them", async () => {
      const { page, done } = await open("de", 1280);
      await rowAt(page, -200);
      for (const width of [620, 560, 1280]) {
        await page.setViewportSize({ width, height: 700 });
        await settled(page);
        await rowAt(page, -200);
        const { docked, boxes, head } = await look(page);
        assert.equal(docked, true, width + " docked");
        for (const b of boxes) assert(b.clear && !b.cut && b.left >= head.left - 1 && b.right <= head.right + 1, width + ": " + JSON.stringify([b, head]));
      }
      await done();
    });

    for (const reducedMotion of ["no-preference", "reduce"]) await t.test("motion: " + reducedMotion, async () => {
      const { page, done } = await open("en", 1280, { reducedMotion });
      await rowAt(page, 8);
      await page.evaluate(() => {
        window.ran = [];
        const was = Element.prototype.animate;
        Element.prototype.animate = function (...a) {
          const x = was.apply(this, a);
          if (this.closest("#pvHead")) ran.push([this.id, x.effect.getComputedTiming().endTime, x.effect.getKeyframes().some((k) => k.transform && k.transform !== "none")]);
          return x;
        };
      });
      const ran = () => page.evaluate(() => ran.splice(0));
      await rowAt(page, -40);
      const into = await ran();
      await rowAt(page, 8);
      const out = await ran();
      for (const [n, all] of [["in", into], ["out", out]]) {
        const calm = reducedMotion === "reduce";
        assert.deepEqual(all.map((a) => a[0]).sort(), calm ? ["pvDock"] : ["pvDock", "pvMask", "pvQ", "pvSelect"], n);
        for (const [id, ends, moves] of all) assert(ends <= 300 && moves === !calm, `${n} ${id}: ${ends}ms, moves ${moves}`);
      }
      await done();
    });
  });
}
