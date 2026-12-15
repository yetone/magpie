// Run with Node's test runner and Playwright on the module path; see README.md.
// A Usage card whose provider says a lot is dragged like any other
// (kokodayoxie on X: 「用量-概览里如果某一个provider的信息过长，会导致无法正确拖
// 动位置。」). Two things went wrong with such a card. Its name, one long
// word, ran out of the card, over the next card and past the page's side,
// so the page scrolled sideways and the card's own fold was pushed out
// after it. And held at the view's edge, a card taller than the view took
// the page on scrolling into room it made for itself (its transform grows
// what the view can scroll), for as long as it was held: let go, it went
// to the end and the page sprang back. Let go down the page, the cards
// drawn anew took the page back up to a scroll's length (WebKit, and
// Chromium when let go at the edge), so a card landed away from its slot.
// Now a long name ends in an ellipsis with the whole of it in its tooltip,
// nothing runs out sideways, the edge scrolls to the page's end and stops
// there, and the long card and its neighbours, dragged up and down past
// it, land where their slot showed with the page where it was let go. The
// edge holds for what else moves by dragCards: a remote's
// provider boxes on its card, and the panel's Allowances rows when
// arranged. Chromium and WebKit, every language, a wide and a narrow
// window; no backend, the API is faked here. MAGPIE_ASSETS runs it on
// older assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
const LONG = "MyTeamsInternalGatewayForEveryModelAndEveryRegionWithoutASingleSpaceInItsName";

function fixtures(now, kind) {
  const w = (name, used, h) => ({ name, used, resetsAt: iso(now + h * H) });
  // forty windows with names that wrap: a card taller than the window
  const many = Array.from({ length: 40 }, (_, i) => w(`Model window ${i + 1} of this provider's own plan`, (i * 7) % 100, 5 + i));
  if (kind === "remote") return [
    { provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", windows: [w("5 hours", 23, 3)] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", windows: [w("5 hours", 30, 2)] },
    { provider: "office/long", name: LONG + " · Office", icon: "openai", user: "team@example.com", plan: "Enterprise", from: "Office", kind: "subscription", windows: many },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", windows: [] },
  ];
  const quotas = [
    { provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", windows: [w("5 hours", 23, 3), w("7 days", 41, 90)] },
    { provider: "codex", name: "Codex", icon: "codex-color", user: "me@example.com", plan: "Plus", windows: [w("5 hours", 8, 2)] },
    { provider: "long", name: LONG, icon: "openai", plan: "Enterprise Unlimited Annual Plan For Every Seat", windows: many },
    { provider: "kimi", name: "Kimi", icon: "kimi", windows: [w("Weekly", 55, 90)] },
    { provider: "zai", name: "Z.ai", icon: "zai", windows: [w("5 hours", 5, 2), w("7 days", 15, 50), w("MCP", 2, 50)] },
  ];
  // the panel: enough subscriptions that its arranging scrolls
  if (kind === "panel") for (let i = 1; i <= 8; i++) quotas.push({ provider: `p${i}`, name: `Provider ${i}`, icon: "generic", windows: [w("Daily", i * 9, 5)] });
  return quotas;
}

function serve(lang, kind, saved) {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd", quotaLeft: false, usageOrder: [] };
  const quotas = fixtures(Date.now(), kind);
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const { order } = route.request().postDataJSON();
      if (order) { saved.push(order); settings.usageOrder = order; }
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, lang, width, height, kind, url, init) {
  const saved = [], errors = [];
  const ctx = await browser.newContext({ viewport: { width, height } });
  if (init) await ctx.addInitScript(init);
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, kind, saved));
  await page.goto(url);
  return { ctx, page, saved, errors };
}

// the box the edge scrolls: where it is, and how far it scrolls
const scroller = (page, sel) => page.evaluate((sel) => {
  let s = document.querySelector(sel).parentElement;
  while (s && !/(auto|scroll)/.test(getComputedStyle(s).overflowY)) s = s.parentElement;
  s ||= document.scrollingElement;
  const r = s.getBoundingClientRect();
  return { top: Math.max(0, r.top), bottom: Math.min(innerHeight, r.bottom), at: s.scrollTop, end: s.scrollHeight - s.clientHeight };
}, sel);
// reveal: the scroller wheeled, as a reader would, until the handle is
// well inside it (the page keeps its own scroll through a redraw, so a
// scrollTop set from outside can be put back)
async function reveal(page, sel, handle) {
  for (let i = 0; i < 20; i++) {
    const v = await scroller(page, sel), h = await handle().boundingBox();
    const m = Math.min(60, (v.bottom - v.top) / 4), mid = (v.top + v.bottom - h.height) / 2;
    if (h.y >= v.top + m && h.y + h.height <= v.bottom - m) return h;
    const by = Math.round(h.y - mid);
    await page.mouse.move(h.x + h.width / 2, (v.top + v.bottom) / 2);
    await page.mouse.wheel(0, by);
    await page.waitForTimeout(150);
  }
  throw new Error(`${sel}: couldn't bring the handle into sight`);
}

// holdAtEdge: the handle pressed and held at the scroller's foot, then at
// its head; the edge scrolls to the end and the head and stops there,
// what is held making no room of its own to scroll into
async function holdAtEdge(page, sel, handle) {
  const h = await reveal(page, sel, handle);
  const view = await scroller(page, sel);
  assert.ok(view.end > 0, `${sel} scrolls`);
  const x = h.x + h.width / 2;
  await page.mouse.move(x, h.y + h.height / 2);
  await page.mouse.down();
  // out of the edge first, as a reader's pointer comes to it (a frame
  // there, as the edge waits to see it has been left), then into it
  await page.mouse.move(x, h.y + h.height / 2 + 6, { steps: 2 });
  await page.mouse.move(x, view.bottom - 50, { steps: 4 });
  await page.waitForTimeout(100);
  assert.equal(await page.locator(".dragging").count(), 1, "it is held");
  await page.mouse.move(x, view.bottom - 4, { steps: 4 });
  let at = -1, still = 0;
  for (let i = 0; i < 200 && (still < 5 || at <= 0); i++) {
    await page.waitForTimeout(100);
    const now = (await scroller(page, sel)).at;
    assert.ok(now <= view.end + 1, `held at the foot, ${sel} scrolls no further than its end: ${now} > ${view.end}`);
    still = Math.abs(now - at) < .5 ? still + 1 : 0;
    at = now;
  }
  assert.ok(Math.abs(at - view.end) <= 1, `held at the foot, ${sel} scrolls to its end: ${at} of ${view.end}`);
  // and back up: to the head, no further
  await page.mouse.move(x, view.top + 4, { steps: 4 });
  await page.waitForFunction((sel) => {
    let s = document.querySelector(sel).parentElement;
    while (s && !/(auto|scroll)/.test(getComputedStyle(s).overflowY)) s = s.parentElement;
    return (s || document.scrollingElement).scrollTop === 0;
  }, sel, { timeout: 30000 });
  await page.keyboard.press("Escape");
  await page.mouse.up();
  await page.waitForTimeout(300);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Usage card with a long name and many windows stays in its box and drags`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) await t.test(`${lang} ${width}px`, async (st) => {
      const { ctx, page, saved, errors } = await open(browser, lang, width, 700, "page", "http://magpie.test/?view=usage");
      st.after(() => ctx.close());
      const list = "#subscriptionUsage";
      const card = (key) => page.locator(`${list} > [data-key="${key}"]`);
      const handle = (key) => card(key).locator(":scope > .subscription-head .us-handle");
      await handle("zai").waitFor();
      await page.waitForFunction(() => document.querySelector("#subscriptionUsage").classList.contains("packed"));
      await page.evaluate(() => document.fonts.ready);
      await page.waitForTimeout(300);

      // nothing runs out of its card, or the page, sideways
      const spill = await page.evaluate(() => {
        const v = document.querySelector("#subscriptionUsage").closest(".view"), bad = [];
        if (v.scrollWidth > v.clientWidth + 1) bad.push(`the page scrolls sideways: ${v.scrollWidth} > ${v.clientWidth}`);
        for (const c of document.querySelectorAll("#subscriptionUsage > .subscription-card")) {
          if (c.scrollWidth > c.clientWidth + 1) bad.push(`${c.dataset.key} runs out of its card: ${c.scrollWidth} > ${c.clientWidth}`);
          const r = c.getBoundingClientRect();
          for (const e of c.querySelectorAll(":scope > .subscription-head > *")) {
            const b = e.getBoundingClientRect();
            if (b.width && (b.right > r.right + .5 || b.left < r.left - .5)) bad.push(`${c.dataset.key}'s ${e.className || e.tagName} is out of its card`);
          }
        }
        return bad;
      });
      assert.deepEqual(spill, []);
      const name = card("long").locator(":scope > .subscription-head > b");
      assert.equal(await name.getAttribute("title"), LONG, "the long name is whole in its tooltip");
      assert.ok(await name.evaluate((b) => b.scrollWidth > b.clientWidth), "the long name is cut short in the head");

      // held at the view's foot, the long card scrolls the page to its
      // end and no further; at its head, back to the top
      await holdAtEdge(page, list, () => handle("long"));
      assert.deepEqual(saved, [], "Escape puts it back");

      const box = (loc) => loc.evaluate((e) => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].map(Math.round); });
      const shown = () => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#subscriptionUsage > .subscription-card")]
        .map((c) => { const r = c.getBoundingClientRect(); return [c.dataset.key, [r.x, r.y, r.width, r.height].map(Math.round)]; })));
      const near = (a, b, msg) => a.forEach((v, i) => assert.ok(Math.abs(v - b[i]) <= 2, `${msg}: ${a} vs ${b}`));
      const keys = () => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => c.dataset.key));
      // key's handle carried toward target's, the edge carrying it when the
      // two aren't in sight together, and on past it till its slot moves:
      // in a grid of cards this tall the slot is the place nearest the
      // card's corner, and that place may be past the target's head. Let go
      // inside the page, or with edge at its edge while it scrolls, key
      // lands in the slot shown, the cards it leaves
      // are where they were shown, and the page stays where it was let go.
      const drag = async (key, target, edge = false) => {
        const was = await keys(), at0 = (await scroller(page, list)).at;
        const home = (await shown())[key];
        const h = await reveal(page, list, () => handle(key));
        const x = h.x + h.width / 2;
        await page.mouse.move(x, h.y + h.height / 2);
        await page.mouse.down();
        await page.mouse.move(x, h.y + h.height / 2 + 6, { steps: 2 });
        const view = await scroller(page, list);
        const goal = async () => (await handle(target).boundingBox()).y;
        for (let i = 0; i < 100 && await goal() < view.top + 60; i++) {
          await page.mouse.move(x, view.top + 6, { steps: 2 });
          await page.waitForTimeout(100);
        }
        for (let i = 0; i < 100 && await goal() > view.bottom - 60; i++) {
          await page.mouse.move(x, view.bottom - 6, { steps: 2 });
          await page.waitForTimeout(100);
        }
        const way = Math.sign(was.indexOf(target) - was.indexOf(key));
        // where the slot is in the page, not on the screen
        const slotIn = async () => {
          const at = (await scroller(page, list)).at, b = await box(page.locator(`${list} > .drag-slot`));
          return [b[0], b[1] + at];
        };
        let moved = false, px = x;
        for (let i = 0; i < 20 && !moved; i++) {
          const to = await handle(target).boundingBox();
          px = to.x + to.width / 2;
          const ty = to.y + to.height / 2 + i * 30 * way;
          if (ty < view.top + 50 || ty > view.bottom - 50) {
            // past the page's edge: the edge carries it, then it is
            // brought back in, out of the edge
            await page.mouse.move(to.x + to.width / 2, ty < view.top + 50 ? view.top + 6 : view.bottom - 6, { steps: 4 });
            await page.waitForTimeout(150);
            await page.mouse.move(to.x + to.width / 2, ty < view.top + 50 ? view.top + 50 : view.bottom - 50, { steps: 4 });
          } else await page.mouse.move(to.x + to.width / 2, ty, { steps: 6 });
          await page.waitForTimeout(250);
          assert.equal(await page.locator(`${list} > .drag-slot`).count(), 1, `a slot shows where ${key} lands`);
          const s = await slotIn();
          moved = Math.abs(s[0] - home[0]) > 2 || Math.abs(s[1] - (home[1] + at0)) > 2;
        }
        assert.ok(moved, `${key}'s slot moves as it is carried past ${target}`);
        if (edge) {
          // and on to the page's edge, let go there while the edge still
          // scrolls it, or once it is at its end when it was nearly there;
          // straight there, in the target's column: back in its own, a
          // card of this height is nearest its own slot again
          const from = (await scroller(page, list)).at;
          await page.mouse.move(px, way > 0 ? view.bottom - 4 : view.top + 4, { steps: 4 });
          await page.waitForFunction(([sel, from, way]) => {
            let s = document.querySelector(sel).parentElement;
            while (s && !/(auto|scroll)/.test(getComputedStyle(s).overflowY)) s = s.parentElement;
            s ||= document.scrollingElement;
            const end = way > 0 ? s.scrollTop >= s.scrollHeight - s.clientHeight - 1 : s.scrollTop <= 0;
            return Math.abs(s.scrollTop - from) > 40 || end;
          }, [list, from, way], { timeout: 30000 });
          // the slot follows the pointer's last move before it is let go
          await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
          assert.equal(await page.locator(`${list} > .drag-slot`).count(), 1, `a slot shows where ${key} lands`);
        }
        // what shows the moment it is let go, in the page (a capturing
        // listener runs before the drag's own)
        await page.evaluate(([sel, key]) => {
          let s = document.querySelector(sel).parentElement;
          while (s && !/(auto|scroll)/.test(getComputedStyle(s).overflowY)) s = s.parentElement;
          s ||= document.scrollingElement;
          window.addEventListener("pointerup", () => {
            // the slot and the cards still gliding are measured where they go
            for (const a of document.getAnimations()) if (a instanceof CSSTransition) a.finish();
            const at = s.scrollTop, inPage = (e) => { const r = e.getBoundingClientRect(); return [r.x, r.y + at, r.width, r.height].map(Math.round); };
            window.__up = { at, slot: inPage(document.querySelector(`${sel} > .drag-slot`)), cards: Object.fromEntries([...document.querySelectorAll(`${sel} > .subscription-card`)]
              .filter((c) => c.dataset.key !== key).map((c) => [c.dataset.key, inPage(c)])) };
          }, { capture: true, once: true });
        }, [list, key]);
        const n = saved.length;
        await page.mouse.up();
        // the save is what tells it was moved; a busy machine answers late
        for (let i = 0; i < 100 && saved.length === n; i++) await page.waitForTimeout(100);
        assert.equal(saved.length, n + 1, `${key} let go in another slot is moved`);
        // and the cards drawn anew once it is saved
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        const up = await page.evaluate(() => window.__up);
        // the page stays where it was let go: letting go at the edge
        // scrolled it on, and the cards drawn anew clamped it short, or
        // put it back where a part was kept, a scroll's length off
        const at = (await scroller(page, list)).at;
        assert.ok(Math.abs(at - up.at) <= 1, `the page stays where ${key} was let go: ${at} vs ${up.at}`);
        const after = Object.fromEntries(Object.entries(await shown()).map(([k, b]) => [k, [b[0], b[1] + at, b[2], b[3]]]));
        near(after[key], up.slot, `${key} lands in its slot`);
        for (const a of Object.keys(up.cards)) near(after[a], up.cards[a], `${a} stays where it was shown`);
        const now = await keys();
        assert.deepEqual(now, saved.at(-1), "the order shown is the order saved");
        assert.equal(Math.sign(now.indexOf(key) - was.indexOf(key)), way, `${key} goes toward ${target}: ${was} to ${now}`);
      };
      // the long card up past its neighbours and back down past them, and
      // its neighbours down and up past it; twice let go at the edge
      await drag("long", "claude");
      await drag("long", "zai");
      await drag("claude", "long");
      await drag("long", "codex", true);
      await drag("zai", "long");
      await drag("long", "claude", true);
      assert.deepEqual(errors, []);
    });
  });

  test(`${engine}: a remote's long provider box and the panel's arranging stop at the edge`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) await t.test(`${lang} ${width}px`, async (st) => {
      // a remote's providers: the long one's box held at the edge
      const remote = await open(browser, lang, width, 700, "remote", "http://magpie.test/?view=usage");
      st.after(() => remote.ctx.close());
      const office = remote.page.locator('.subscription-card[data-provider="office"]');
      const boxHandle = (id) => office.locator(`[data-bound="office/${id}"] > .subscription-account .us-handle`);
      await boxHandle("long").waitFor();
      await remote.page.waitForFunction(() => document.querySelector("#subscriptionUsage").classList.contains("packed"));
      await remote.page.evaluate(() => document.fonts.ready);
      await remote.page.waitForTimeout(300);
      const spill = await office.evaluate((c) => [...c.querySelectorAll(":scope > .subscription-bound")]
        .filter((b) => b.scrollWidth > b.clientWidth + 1 || b.querySelector(".subscription-account > b").getBoundingClientRect().right > b.getBoundingClientRect().right + .5)
        .map((b) => b.dataset.bound));
      assert.deepEqual(spill, [], "a long name stays in its box");
      assert.ok(await office.evaluate((c) => c.scrollWidth <= c.clientWidth + 1), "nothing runs out of the remote's card");
      assert.equal(await boxHandle("long").locator("xpath=following-sibling::b[1]").getAttribute("title"), LONG, "the long name is whole in its tooltip");
      await holdAtEdge(remote.page, "#subscriptionUsage", () => boxHandle("long"));
      assert.deepEqual(remote.saved, []);
      assert.deepEqual(remote.errors, []);

      // the panel's Allowances, arranged: a row held at the panel's edge
      const panel = await open(browser, lang, 440, 300, "panel", "http://magpie.test/?mode=panel", () => {
        try { localStorage.setItem("magpie.panelTab", "usage"); } catch {}
      });
      st.after(() => panel.ctx.close());
      await panel.page.waitForFunction(() => document.querySelectorAll("#panelQuota .pq-card").length >= 3);
      await panel.page.locator("#panelQuota .pq-arrange").click();
      await panel.page.waitForSelector("#panelQuota .pq-arow");
      await panel.page.waitForTimeout(200);
      assert.ok(await panel.page.evaluate(() => [...document.querySelectorAll("#panelQuota .pq-arow")].every((r) => r.scrollWidth <= r.clientWidth + 1)), "a long name stays in its row");
      await holdAtEdge(panel.page, "#panelQuota .pq-alist", () => panel.page.locator('#panelQuota .pq-arow[data-key="long"] .pq-ahandle'));
      assert.deepEqual(panel.saved, []);
      assert.deepEqual(panel.errors, []);
    });
  });
}
