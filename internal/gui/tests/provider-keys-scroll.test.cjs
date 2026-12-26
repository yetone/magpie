// Run with Node's test runner and Playwright on the module path; see README.md.
// Every key of a provider is reached by scrolling its Accounts list
// (Yink88564391 on X: past 50 keys the rest showed "type to narrow them
// down", hard to look through; scroll them all, a scrollbar at the right).
// With 0, 49, 50, 51 and 300 keys: opened, the rows are in a box of their
// own that scrolls, 50 drawn at first and the next 50 as the wheel nears
// its end, to the last key. Nothing sends the rest to the filter; the filter
// still narrows them and starts again from the top. A redraw keeps the
// place and the rows drawn; a key drawn late moves by Alt+↑ with every
// other key where it was; a click scrolls nothing. In English and Chinese;
// 300 keys at a narrow width in every language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const idOf = (i) => i.toString(16).padStart(10, "0");
const masked = (i) => String(i).padStart(4, "0");
const relay = (N) => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: N ? { set: true, masked: "sk-…0000" } : { set: false }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: Array.from({ length: N }, (_, i) => ({ id: idOf(i), name: "", masked: "sk-…" + masked(i), on: true, active: i === 0 })),
});

function serve(lang, N, posts) {
  const providers = { providers: [relay(N)], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/update/using") return json({});
    if (url.pathname.startsWith("/api/") && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push({ path: url.pathname, body });
      if (url.pathname !== "/api/provider/arrange") return json({});
      // the order sent, as the server keeps it
      const p = providers.providers[0], byId = new Map(p.keyList.map((k) => [k.id, k]));
      p.keyList = body.accountOrder.map((id) => byId.get(id));
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const ROWS = ".editor .accts.keys .acc[data-account-id]";
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(r, 30)))));
// every scrolled place in the page but the keys' own box
const scrolled = (page) => page.evaluate(() => [window.scrollY, ...[...document.querySelectorAll("*")]
  .filter((e) => e.scrollTop > 0 && !e.matches(".keys-scroll")).map((e) => `${e.className}:${e.scrollTop}`)].join(" "));
// the wheel's scroll has come to rest: WebKit on Linux glides to its end
const rested = async (page) => {
  for (let was, same = 0, i = 0; same < 5 && i < 200; i++) {
    const now = await scrolled(page);
    same = now === was ? same + 1 : 0;
    was = now;
    await frames(page);
  }
};

const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    const open = async (t, N, name, width = 900) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      let page;
      t.after(async () => {
        if (process.env.ARTIFACT_DIR && page) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}-keys-scroll.png`) });
        }
        await browser.close();
      });
      page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posts = [];
      await page.route("**/*", serve(lang, N, posts));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Relay" }).first().click();
      await page.locator(".editor").waitFor();
      await frames(page);
      return { page, errors, posts };
    };
    const ids = (page) => page.locator(ROWS).evaluateAll((rs) => rs.map((r) => r.dataset.accountId));
    // the wheel over the keys' box until n rows are drawn and it is at its end
    const scrollTo = async (page, n) => {
      const box = page.locator(".editor .accts.keys .keys-scroll");
      const atEnd = () => box.evaluate((b) => b.scrollTop + b.clientHeight >= b.scrollHeight - 1);
      for (let i = 0; i < 40 && (await page.locator(ROWS).count() < n || !await atEnd()); i++) {
        await box.hover({ position: { x: 40, y: 20 } });
        await page.mouse.wheel(0, 3000);
        await frames(page);
      }
      assert.equal(await page.locator(ROWS).count(), n, `scrolled to its end, ${n} rows drawn`);
    };

    for (const N of ["en", "zh"].includes(lang) ? [0, 49, 50, 51, 300] : []) {
      test(`${engine} ${lang}: ${N} keys are each reached by scrolling`, async (t) => {
        const { page, errors, posts } = await open(t, N, `n${N}`);
        if (N === 0) {
          assert.equal(await page.locator(ROWS).count(), 0);
          assert.equal(await page.locator(".editor .keys-more, .editor .keys-scroll").count(), 0);
          assert.deepEqual(errors, []);
          return;
        }
        await page.locator(".editor .keys-more").click();
        const box = page.locator(".editor .accts.keys > .keys-scroll");
        await box.waitFor();
        await frames(page);
        assert.equal(await page.locator(ROWS).count(), Math.min(N, 50), "opened, 50 rows drawn at most");
        assert.equal(await page.locator(".editor .keys-scroll > .keys-rows > .acc[data-account-id]").count(), Math.min(N, 50), "the rows are in the box that scrolls");
        // its own scrollbar, at the list's right edge
        const shape = await box.evaluate((b) => {
          const r = b.getBoundingClientRect(), list = b.closest(".accts").getBoundingClientRect();
          return { overflow: getComputedStyle(b).overflowY, overflows: b.scrollHeight > b.clientHeight, right: Math.round(list.right - r.right), tall: r.height <= innerHeight * .6 };
        });
        assert.deepEqual(shape, { overflow: "auto", overflows: true, right: 1, tall: true });
        assert.equal(await page.getByText(/type to narrow|缩小范围/).count(), 0, "no line sends the rest to the filter");
        await scrollTo(page, N);
        assert.deepEqual(await ids(page), Array.from({ length: N }, (_, i) => idOf(i)), "every key once, in order");
        assert.ok(await page.locator(ROWS).last().evaluate((r) => {
          const b = r.closest(".keys-scroll").getBoundingClientRect(), x = r.getBoundingClientRect();
          return x.top >= b.top - 1 && x.bottom <= b.bottom + 1;
        }), "the last key is in sight in the box");
        await frames(page);
        assert.equal(await page.locator(ROWS).count(), N, "nothing more is drawn past the last key");

        // a redraw keeps the rows drawn and the place
        const top = await box.evaluate((b) => b.scrollTop);
        assert.ok(top > 0);
        await page.evaluate(() => renderProviders());
        await frames(page);
        assert.equal(await page.locator(ROWS).count(), N, "a redraw keeps the rows drawn");
        assert.ok(Math.abs(await page.locator(".editor .accts.keys > .keys-scroll").evaluate((b) => b.scrollTop) - top) <= 1, "a redraw keeps the place");

        // a click on a row moves nothing (the wheel over the dialog puts the
        // row in sight first, as a reader's would; a scroll by script is undone)
        const last = page.locator(ROWS).last();
        const eb = await page.locator(".editor .ebody").boundingBox();
        await page.mouse.move(eb.x + eb.width / 2, eb.y + 30);
        await page.mouse.wheel(0, 3000);
        await rested(page);
        const keysTop = () => page.locator(".editor .accts.keys > .keys-scroll").evaluate((b) => b.scrollTop);
        const sc = await scrolled(page), before = await keysTop();
        // a point of the row's own, not a control of it
        const at = await last.evaluate((r) => {
          const b = r.getBoundingClientRect();
          for (let y = b.top + 3; y < b.bottom - 2; y += 4) for (let x = b.right - 3; x > b.left; x -= 6) {
            const hit = document.elementFromPoint(x, y);
            if (hit === r || hit?.matches(".grow") && r.contains(hit)) return { x, y };
          }
          return null;
        });
        assert.ok(at, "a point of the row is in sight");
        await page.mouse.click(at.x, at.y);
        await rested(page);
        assert.equal(await keysTop(), before, "a click scrolled the keys");
        assert.equal(await scrolled(page), sc, "a click scrolled the page");

        // the last key, drawn late, moves up by Alt+↑; every other stays
        await last.evaluate((r) => r.focus({ preventScroll: true }));
        await page.keyboard.press("Alt+ArrowUp");
        for (let i = 0; i < 60 && !posts.some((p) => p.path === "/api/provider/arrange"); i++) await new Promise((r) => setTimeout(r, 50));
        const want = Array.from({ length: N }, (_, i) => idOf(i));
        [want[N - 2], want[N - 1]] = [want[N - 1], want[N - 2]];
        assert.deepEqual(posts.find((p) => p.path === "/api/provider/arrange")?.body.accountOrder, want);
        await frames(page);
        // the box keeps its place and the moved key is in sight in it and in
        // the dialog (the dialog's body may give a few pixels, as it does
        // for a short list moved at its foot: its labels settle after a
        // redraw)
        assert.ok(Math.abs(await keysTop() - before) <= 1, "a move scrolled the keys");
        const moved = page.locator(`${ROWS}[data-account-id="${idOf(N - 1)}"]`);
        assert.equal(await moved.evaluate((r) => r === document.activeElement), true, "the moved key keeps the focus");
        assert.ok(await moved.evaluate((r) => {
          const x = r.getBoundingClientRect();
          return [r.closest(".keys-scroll"), r.closest(".ebody")].every((p) => { const b = p.getBoundingClientRect(); return x.top >= b.top - 1 && x.bottom <= b.bottom + 1; });
        }), "the moved key is in sight");

        // the filter narrows them and starts from the top
        const filter = page.locator(".editor .keys-filter");
        await filter.fill(masked(N - 1));
        await page.waitForFunction((sel) => document.querySelectorAll(sel).length === 1, ROWS);
        await filter.fill("");
        await page.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length === n, [ROWS, Math.min(N, 50)]);
        assert.equal(await page.locator(".editor .accts.keys > .keys-scroll").evaluate((b) => b.scrollTop), 0, "a new filter starts at the top");
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: 300 keys scroll at a narrow width`, async (t) => {
      const { page, errors } = await open(t, 300, "narrow", 480);
      await page.locator(".editor .keys-more").click();
      await page.locator(".editor .accts.keys > .keys-scroll").waitFor();
      await frames(page);
      assert.equal(await page.locator(ROWS).count(), 50);
      assert.equal(await page.locator(".editor .keys-rest").count(), 0, "no line sends the rest to the filter");
      await scrollTo(page, 300);
      assert.equal(await page.locator(ROWS).last().getAttribute("data-account-id"), idOf(299));
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing wider than the window");
      assert.deepEqual(errors, []);
    });
  }
}
