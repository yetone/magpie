// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie's quotas as a group of their own (huige545 on X: they
// stood merged among this computer's). On the Usage page they are one card
// named for that computer, each of its providers a box there named without
// the computer ("Codex", not "Codex · Office"), the card where it was
// dragged to (one with one provider's cards keeps that card, "GLM · Home"); in the tray panel's Allowances tab they come after this
// computer's, under the computer's name, and its balance is not counted
// among this computer's Balances. A computer that couldn't be read keeps its
// own card saying why. Measured for the gap to the cards beside them, in
// every language at a wide and a narrow width. The card's providers stand
// in columns where they fit, and move among themselves by their logos
// (Emin on Discord: on a wide window they stood in one tall column, and
// sent the patch); no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();

function fixtures(now, panel) {
  const at = iso(now - 5 * 60e3);
  // in the panel, a balance of this computer's last and the remote's first:
  // one run of balances, were they not kept apart
  if (panel) return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
  ];
  return [
    { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", user: "b@x.com", readAt: at, windows: [{ name: "5 hours", used: 50, resetsAt: iso(now + 2 * H) }] },
    { provider: "office/codex", name: "Codex · Office", icon: "openai", plan: "Pro", user: "a@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 30, resetsAt: iso(now + 2 * H) }] },
    { provider: "deepseek", name: "DeepSeek", icon: "deepseek-color", balance: "$4.00", readAt: at, windows: [] },
    { provider: "office/claude", name: "Claude Code · Office", icon: "claude-color", plan: "Max", user: "c@x.com", from: "Office", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 12, resetsAt: iso(now + 3 * H) }, { name: "Week", used: 40 }] },
    { provider: "office/kimi", name: "Kimi · Office", icon: "kimi-color", balance: "¥12.00", from: "Office", kind: "balance", readAt: at, windows: [] },
    { provider: "claude", name: "Claude Code", icon: "claude-color", plan: "Pro", user: "d@x.com", readAt: at, windows: [{ name: "5 hours", used: 70, resetsAt: iso(now + H) }] },
    { provider: "attic", name: "Attic", icon: "magpie", from: "Attic", kind: "subscription", windows: [],
      error: "remote magpie doesn't share its quotas; update magpie on that computer" },
    // one provider's cards: its own card, named for both already
    { provider: "home/zai", name: "GLM · Home", icon: "zai", plan: "Lite", user: "e@x.com", from: "Home", kind: "subscription", readAt: at, windows: [{ name: "5 hours", used: 5, resetsAt: iso(now + H) }] },
  ];
}

function serve(lang, order, panel, remoteOnly = false, control = {}) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", usageOrder: order };
  const quotas = fixtures(Date.now(), panel).filter((q) => !remoteOnly || q.from === "Office");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/creditscap.js" && control.credits) await control.credits;
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const next = route.request().postDataJSON().order;
      if (control.fail) return route.fulfill({ status: 500, json: { error: "Couldn't save order" } });
      if (control.hold) await control.hold;
      settings.usageOrder = next;
      control.saved?.push(next);
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") {
      control.reads = (control.reads || 0) + 1;
      return route.fulfill({ json: quotas, headers: control.poll ? { "X-Magpie-Reading": "1" } : {} });
    }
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

async function open(browser, lang, width, url, order = [], control = {}) {
  const errors = [];
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  recordNavigationErrors(page, browser.browserType().name(), errors);
  await page.route("**/*", serve(lang, order, url.includes("mode=panel"), url.includes("remote-only"), control));
  await page.goto(url);
  return { page, errors };
}

// the Usage page's cards: each card's provider, head, its boxes' names and box
const usageCards = (page) => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => ({
  provider: c.dataset.provider,
  head: c.querySelector(":scope > .subscription-head b").textContent,
  boxes: [...c.querySelectorAll(":scope > .subscription-bound > .subscription-account b")].map((b) => b.textContent),
  text: c.textContent,
  r: c.getBoundingClientRect().toJSON(),
  headBottom: c.querySelector(":scope > .subscription-head").getBoundingClientRect().bottom,
  boxTop: c.querySelector(":scope > .subscription-bound")?.getBoundingClientRect().top,
})));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a card that gains credit controls fits on their first frame`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    let release;
    const credits = new Promise((r) => { release = r; });
    t.after(release);
    const { page, errors } = await open(browser, "en", 1600, "http://magpie.test/?view=usage", [], { credits });
    const card = page.locator('#subscriptionUsage.packed > [data-provider="codex"]');
    await card.locator(".quota-credits").waitFor();
    // Leave the first packing behind. Waiting for the buttons before
    // measuring misses the one frame before the resize observer packs
    // again, when the second card covered part of the first one (#11391).
    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    assert.equal(await card.locator(".ar-credits-first").count(), 0);
    await page.evaluate(() => {
      const measure = () => {
        const row = document.querySelector('#subscriptionUsage [data-provider="codex"] .ar-credits-first');
        if (!row) return requestAnimationFrame(measure);
        const c = row.closest(".subscription-card"), r = c.getBoundingClientRect();
        const below = [...c.parentElement.children].filter((e) => e !== c)
          .map((e) => e.getBoundingClientRect()).filter((b) => b.left < r.right && b.right > r.left && b.top >= r.top);
        window.firstCreditFrame = { gap: Math.min(...below.map((b) => b.top - r.bottom)) };
      };
      requestAnimationFrame(measure);
    });
    release();
    const { gap } = await (await page.waitForFunction(() => window.firstCreditFrame)).jsonValue();
    assert.ok(gap >= 6, `a card below Codex on the first frame had a gap of ${gap}px`);
    assert.deepEqual(errors, []);
  });

  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: providers reorder inside a remote and keep their saved places`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1600, 1000, 420]) {
        const control = { saved: [], poll: true };
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?view=usage&remote-only", ["office/hidden", "other/kept"], control);
        const card = page.locator('.subscription-card[data-provider="office"]');
        const boxes = card.locator(":scope > .subscription-bound");
        const keys = () => boxes.evaluateAll((cs) => cs.map((c) => c.dataset.bound));
        const handle = (id) => card.locator(`[data-bound="office/${id}"] > .subscription-account .us-handle`);
        const shown = (want, focus) => page.waitForFunction(([want, focus]) => {
          const got = [...document.querySelectorAll('.subscription-card[data-provider="office"] > .subscription-bound')].map((c) => c.dataset.bound);
          return got.join() === want.join() && (!focus || document.activeElement?.closest("[data-bound]")?.dataset.bound === focus);
        }, [want, focus]);
        const arranged = () => page.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/arrange");
        await card.waitFor();
        assert.equal(await handle("kimi").count(), 1, "remote providers need a reorder handle");
        await page.waitForFunction(() => document.querySelector("#subscriptionUsage").classList.contains("packed"));
        const before = ["office/codex", "office/claude", "office/kimi"];
        assert.deepEqual(await keys(), before);
        // a box's grip: 4px or more inside its border, shown on its own box's hover only
        await handle("claude").hover();
        const grips = () => boxes.evaluateAll((cs) => cs.map((c) => {
          const g = getComputedStyle(c.querySelector(".us-handle"), "::before"), h = c.querySelector(".us-handle").getBoundingClientRect();
          return { inset: h.left + parseFloat(g.left) - (c.getBoundingClientRect().left + c.clientLeft), opacity: g.opacity };
        }));
        await page.waitForFunction(() => getComputedStyle(document.querySelector('[data-bound="office/claude"] .us-handle'), "::before").opacity === "1");
        for (const g of await grips()) assert.ok(g.inset >= 4 - .01, `grip ${g.inset}px inside its box at ${width}px`);
        assert.deepEqual((await grips()).map((g) => g.opacity), ["0", "1", "0"]);
        // dragged from the last row or column to the first; a quota read
        // leaves the held boxes as they are until it is let go
        const h = await handle("kimi").boundingBox(), dest = await handle("codex").boundingBox();
        await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
        await page.mouse.down();
        await page.mouse.move(dest.x + dest.width / 2, dest.y + dest.height / 2, { steps: 12 });
        await card.locator(":scope > .subscription-bound.dragging").waitFor();
        const n = control.reads;
        await page.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/quotas");
        assert.ok(control.reads > n);
        assert.equal(await card.locator(":scope > .subscription-bound.dragging").count(), 1);
        assert.equal(await card.locator(":scope > .drag-slot").count(), 1);
        assert.deepEqual(await keys(), before);
        let saved = arranged();
        await page.mouse.up();
        await saved;
        await shown(["office/kimi", "office/codex", "office/claude"]);
        // what the order named that isn't shown is kept
        assert.ok(control.saved.at(-1).includes("office/hidden"));
        assert.ok(control.saved.at(-1).includes("other/kept"));
        assert.equal(await page.locator(".dragging, .drag-slot").count(), 0);
        await page.reload();
        await handle("kimi").waitFor();
        assert.deepEqual(await keys(), ["office/kimi", "office/codex", "office/claude"]);
        await handle("kimi").focus();
        saved = arranged();
        await page.keyboard.press("Alt+ArrowRight");
        await saved;
        await shown(["office/codex", "office/kimi", "office/claude"], "office/kimi");
        // a failed save puts the order back, the keyboard still on its handle
        control.fail = true;
        saved = arranged();
        await page.keyboard.press("Alt+ArrowRight");
        assert.equal((await saved).status(), 500);
        await shown(["office/codex", "office/kimi", "office/claude"], "office/kimi");
        control.fail = false;
        // shown at once, as a card's move is, while its save is held
        let release;
        control.hold = new Promise((resolve) => { release = resolve; });
        saved = arranged();
        await page.keyboard.press("Alt+ArrowLeft");
        await shown(["office/kimi", "office/codex", "office/claude"], "office/kimi");
        release();
        control.hold = null;
        await saved;
        // Escape ends a drag with nothing saved
        const count = control.saved.length, k = await handle("kimi").boundingBox();
        await page.mouse.move(k.x + 10, k.y + 10);
        await page.mouse.down();
        await page.mouse.move(k.x + 50, k.y + 20, { steps: 8 });
        await page.keyboard.press("Escape");
        await page.mouse.up();
        assert.equal(control.saved.length, count);
        assert.equal(await page.locator(".dragging, .drag-slot").count(), 0);
        assert.deepEqual(await keys(), ["office/kimi", "office/codex", "office/claude"]);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
      // beside this computer's cards: the remote's card stays where it was
      const control = { saved: [] };
      const { page, errors } = await open(browser, lang, 1600, "http://magpie.test/?view=usage", [], control);
      const outer = () => page.locator("#subscriptionUsage > .subscription-card").evaluateAll((cs) => cs.map((c) => c.dataset.key));
      const inner = () => page.locator('.subscription-card[data-provider="office"] > [data-bound]').evaluateAll((cs) => cs.map((c) => c.dataset.bound));
      const h = page.locator('[data-bound="office/claude"] .us-handle');
      await h.waitFor();
      const original = await outer();
      await h.focus();
      let saved = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/arrange");
      await page.keyboard.press("Alt+ArrowLeft");
      await saved;
      assert.deepEqual(await outer(), original);
      await page.reload();
      await h.waitFor();
      assert.deepEqual(await outer(), original);
      assert.deepEqual(await inner(), ["office/claude", "office/codex", "office/kimi"]);
      // the card moved afterwards keeps its providers' order
      await page.locator('.subscription-card[data-provider="office"] > .subscription-head .us-handle').focus();
      saved = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/arrange");
      await page.keyboard.press("Alt+ArrowLeft");
      await saved;
      await page.reload();
      await h.waitFor();
      const moved = [...original], i = moved.indexOf("office");
      moved.splice(i - 1, 0, ...moved.splice(i, 1));
      assert.deepEqual(await outer(), moved);
      assert.deepEqual(await inner(), ["office/claude", "office/codex", "office/kimi"]);
      // a remote's card of one provider ("GLM · Home") moves by its own
      // place, though its computer's id is in the order from before
      const solo = moved.filter((k) => k !== "home/zai");
      const { page: two, errors: twoErrors } = await open(browser, lang, 1600, "http://magpie.test/?view=usage", ["home", ...solo], { saved: [] });
      const outer2 = () => two.locator("#subscriptionUsage > .subscription-card").evaluateAll((cs) => cs.map((c) => c.dataset.key));
      await two.locator('#subscriptionUsage > [data-key="home/zai"] .us-handle').waitFor();
      assert.equal((await outer2())[0], "home/zai");
      await two.locator('#subscriptionUsage > [data-key="home/zai"] .us-handle').focus();
      saved = two.waitForResponse((r) => new URL(r.url()).pathname === "/api/usage/arrange");
      await two.keyboard.press("Alt+ArrowRight");
      await saved;
      await two.reload();
      await two.locator('#subscriptionUsage > [data-key="home/zai"]').waitFor();
      assert.equal((await outer2())[1], "home/zai");
      assert.deepEqual(twoErrors, []);
      // the tray's Usage tab: the remote's providers in their order
      const { page: panel, errors: panelErrors } = await open(browser, lang, 440, "http://magpie.test/?mode=panel", control.saved.at(-1));
      await panel.locator('#ptabs [data-ptab="usage"]').click();
      const names = panel.locator('#panelQuota .pq-remote[data-from="office"] > .pq-group > .pq-gh .pq-gn');
      await names.first().waitFor();
      assert.deepEqual((await names.allTextContents()).filter((name) => name.startsWith("C")), ["Claude Code", "Codex"]);
      assert.deepEqual(errors, []);
      assert.deepEqual(panelErrors, []);
    });

    test(`${engine} ${lang}: a remote-only overview uses columns within its heading`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const { page, errors } = await open(browser, lang, 1600, "http://magpie.test/?view=usage&remote-only");
      const card = page.locator('.subscription-card[data-provider="office"]');
      await card.waitFor();
      await page.waitForFunction(() => document.querySelector("#subscriptionUsage").classList.contains("packed"));
      // Resize the same page in both directions, expanded and folded.
      for (const folded of [false, true, false]) {
        if ((await card.getAttribute("data-folded") !== null) !== folded) {
          await card.locator(":scope > .subscription-head .quota-acct-fold").click();
        }
        for (const width of [1600, 1000, 420, 360, 1600]) {
          await page.setViewportSize({ width, height: 900 });
          await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
          const got = await card.evaluate((c) => {
            const rect = (n) => n.getBoundingClientRect().toJSON();
            return {
              card: rect(c), head: rect(c.querySelector(":scope > .subscription-head")),
              boxes: [...c.querySelectorAll(":scope > .subscription-bound")].map(rect),
              overflow: document.documentElement.scrollWidth > innerWidth,
            };
          });
          const label = `${width}px, folded=${folded}`;
          const cols = new Set(got.boxes.map((r) => Math.round(r.left))).size;
          if (width >= 1000) assert.ok(cols >= 2, `remote providers still stacked at ${label}`);
          else assert.equal(cols, 1, `narrow remote has multiple columns at ${label}`);
          assert.equal(got.boxes.length, 3);
          assert.ok(Math.abs(Math.max(...got.boxes.map((r) => r.right)) - got.head.right) <= 1, `empty trailing column at ${label}`);
          assert.ok(got.head.width >= got.card.width - 30, `heading doesn't span group at ${label}`);
          assert.ok(!got.overflow, `page overflows at ${label}`);
          for (const a of got.boxes) {
            assert.ok(a.left >= got.card.left && a.right <= got.card.right + 1 && a.bottom <= got.card.bottom + 1, `provider outside group at ${label}`);
            assert.ok(a.top >= got.head.bottom + 6, `provider touches heading at ${label}`);
            for (const b of got.boxes) {
              if (a === b) continue;
              assert.ok(a.right + 6 <= b.left || b.right + 6 <= a.left || a.bottom + 6 <= b.top || b.bottom + 6 <= a.top, `providers overlap or lack a gap at ${label}`);
            }
          }
          if (process.env.ARTIFACT_DIR && lang === "zh" && !folded) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `remote-${engine}-${width}.png`), fullPage: true });
          }
        }
      }
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a Remote magpie's cards on a card of their own`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1600, 1000, 420]) {
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?view=usage");
        await page.locator('.subscription-card[data-provider="office"]').waitFor();
        await page.waitForFunction(() => !document.querySelector("#subscriptionUsage .skeleton"));
        const cards = await usageCards(page);
        assert.deepEqual(cards.map((c) => c.provider), ["codex", "office", "deepseek", "claude", "attic", "home/zai"], `${width}px`);
        assert.equal(cards.at(-1).head, "GLM · Home");
        const office = cards.find((c) => c.provider === "office");
        assert.equal(office.head, "Office");
        assert.deepEqual(office.boxes, ["Codex", "Claude Code", "Kimi"]);
        assert.ok(!office.text.includes("· Office"), "a box repeats the computer's name");
        const boxes = await page.locator('.subscription-card[data-provider="office"] > .subscription-bound').evaluateAll((nodes) => nodes.map((n) => n.getBoundingClientRect().toJSON()));
        for (const box of boxes) assert.ok(box.left >= office.r.left && box.right <= office.r.right + 1 && box.bottom <= office.r.bottom + 1, `provider outside mixed overview's remote at ${width}px`);
        if (office.r.width < 546) assert.equal(new Set(boxes.map((r) => Math.round(r.left))).size, 1, "a narrow remote beside local cards keeps one column");
        // no card of this computer's holds the remote's, and none of the remote's stands alone
        for (const c of cards.filter((c) => c.provider !== "office")) assert.ok(!c.text.includes("Office"), c.provider);
        // a computer not read keeps its card saying why
        assert.equal(await page.locator('.subscription-card[data-provider="attic"] .subscription-error').count(), 1);
        // its first box a head's gap under the computer's name
        const under = office.boxTop - office.headBottom;
        assert.ok(under >= 4 && under <= 12, `head to box ${under}px at ${width}px`);
        // a gap to every card beside it, none on another
        for (const a of cards) for (const b of cards) {
          if (a === b) continue;
          const side = Math.max(a.r.left, b.r.left) < Math.min(a.r.right, b.r.right);
          if (!side || b.r.top < a.r.top) continue;
          const gap = b.r.top - a.r.bottom;
          if (b.r.top >= a.r.bottom - 1) assert.ok(gap >= 6, `${a.provider} → ${b.provider} ${gap}px at ${width}px`);
          else assert.fail(`${a.provider} and ${b.provider} overlap at ${width}px`);
        }
        // its menu has no way to take one of its own out of it
        await page.locator('.subscription-card[data-provider="office"] > .subscription-head').hover();
        await page.locator('.subscription-card[data-provider="office"] > .subscription-head .us-more').click();
        const items = page.locator(".row-menu .rm-item");
        await items.first().waitFor();
        assert.ok(await items.count() >= 1);
        assert.equal(await items.filter({ hasText: /Codex|Claude Code|Kimi/ }).count(), 0);
        await page.keyboard.press("Escape");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
      // dragged first, the computer's card stays first
      const { page, errors } = await open(browser, lang, 1000, "http://magpie.test/?view=usage", ["office", "claude"]);
      await page.locator('.subscription-card[data-provider="office"]').waitFor();
      assert.deepEqual((await usageCards(page)).map((c) => c.provider).slice(0, 2), ["office", "claude"]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the panel's Allowances, a Remote magpie's under its name`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [440, 360]) {
        const { page, errors } = await open(browser, lang, width, "http://magpie.test/?mode=panel");
        await page.locator('#ptabs [data-ptab="usage"]').click();
        await page.locator('.panel-quota > .pq-remote[data-from="office"]').waitFor();
        const got = await page.evaluate(() => {
          const kids = [...document.querySelector(".panel-quota").children];
          const sec = kids.find((c) => c.dataset.from === "office");
          return {
            kids: kids.map((c) => c.className.split(" ")[0]),
            at: kids.indexOf(sec),
            head: sec.querySelector(":scope > .pq-rh").textContent,
            groups: [...sec.querySelectorAll(":scope > .pq-group > .pq-gh .pq-gn")].map((n) => n.textContent).filter((n) => n.startsWith("C")),
            bals: [...sec.querySelectorAll(".pq-bal, .pq-group")].map((n) => n.textContent).join("|"),
            local: kids.slice(0, kids.indexOf(sec)).map((c) => c.textContent).join("|"),
            gap: sec.getBoundingClientRect().top - kids[kids.indexOf(sec) - 1].getBoundingClientRect().bottom,
            line: getComputedStyle(sec.querySelector(".pq-rh"), "::after").height,
          };
        });
        assert.equal(got.head, "Office");
        // after every group of this computer's
        assert.ok(got.kids.slice(0, got.at).every((k) => k === "pq-group"), got.kids.join(","));
        assert.ok(!got.kids.slice(got.at + 1).includes("pq-group"), got.kids.join(","));
        assert.deepEqual(got.groups, ["Codex", "Claude Code"]);
        assert.ok(got.bals.includes("Kimi") && !got.bals.includes("· Office"), got.bals);
        // this computer's Balances hold its own alone
        assert.ok(got.local.includes("DeepSeek") && !got.local.includes("Kimi") && !got.local.includes("Office"), got.local);
        assert.ok(got.gap >= 12, `gap above ${got.gap}px at ${width}px`);
        assert.equal(got.line, "1px");
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}
