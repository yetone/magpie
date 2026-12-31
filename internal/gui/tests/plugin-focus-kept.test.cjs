// Run with Node's test runner and Playwright on the module path; see README.md.
// A draw of the Plugins page makes its cards and rows anew, and a button
// pressed by keyboard went with the old ones: after Enter on Install the
// focus was on the page's top, and the next Tab began there. It goes back to
// the same plugin's button, or its card or row while that one can't be
// pressed or is gone, or the next plugin (pluginfocus.js); never once the
// reader has gone elsewhere, never scrolling, never for a mouse. Both
// engines; the API is faked, and each answer is held till the test wants it.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const MIME = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };
const settings = { lang: "en", theme: "light", tray: "panel", currency: "usd", window: true };
const pkg = (id) => "@magpie-community/opencode-" + id + "-auth";
const listing = (id, i) => ({
  package: pkg(id), name: id[0].toUpperCase() + id.slice(1), providers: [id], community: true, github: { stars: 900 - i, owner: "a" },
  summary: { en: "The " + id + " subscription." }, npm: { version: "1.1.0", publisher: "a", weekly: 9000 - i },
});
const plugin = (id, more) => ({ spec: pkg(id), providers: [id], version: "1.1.0", latest: "1.1.0", ...more });

// open shows the page; S is what the API answers with, and hold(p) keeps
// p's answer back till what it returns is called
async function open(st, browser, S) {
  S = { plugins: [], listings: ["river", "lake", "sea"].map(listing), tab: "discover", width: 1100, ...S };
  const gates = {}, sent = [];
  const hold = (p) => { let go; gates[p] = new Promise((r) => { go = r; }); return () => { delete gates[p]; go(); }; };
  const ctx = await browser.newContext({ viewport: { width: S.width, height: 800 }, reducedMotion: "reduce" });
  st.after(() => ctx.close());
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  st.after(() => assert.deepEqual(errors, []));
  await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.pluginTab", tab); } catch {} }, S.tab);
  const state = () => ({ bun: true, bunVersion: "1.3.0", plugins: S.plugins, movable: [] });
  const one = (spec, d) => { const e = S.plugins.find((x) => x.spec === spec); if (e) Object.assign(e, d); };
  const does = {
    add: (b) => { S.plugins = [...S.plugins, plugin(b.spec.match(/opencode-(.*)-auth/)[1])]; },
    upgrade: (b) => one(b.spec, { version: "1.1.0" }),
    update: () => S.plugins.forEach((e) => { e.version = e.latest; }),
    remove: (b) => { S.plugins = S.plugins.filter((e) => e.spec !== b.spec); },
    off: (b) => one(b.spec, { off: b.off }),
    options: (b) => one(b.spec, { options: b.options }),
    autoupdate: (b) => one(b.spec, { autoWanted: b.value === "on" }),
    check: () => {},
  };
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), p = url.pathname;
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:false};' });
    if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (p.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"/>' });
    if (!p.startsWith("/api/")) {
      const file = path.join(assets, p === "/" ? "index.html" : p);
      try { return await route.fulfill({ body: await fs.readFile(file), contentType: MIME[path.extname(file)] }); } catch { return route.fulfill({ status: 404, body: "" }); }
    }
    await gates[p];
    const op = p.split("/api/plugins/")[1];
    if (route.request().method() === "POST" && does[op]) {
      const body = JSON.parse(route.request().postData() || "{}");
      sent.push(op + " " + (body.spec || "*"));
      if (S.fails === op) return json({ error: "no" }, 500);
      does[op](body);
      return json(op === "check" ? { at: "2026-12-25T00:00:00Z", plugins: [], state: state() } : state());
    }
    if (p === "/api/state") return json({ agents: [], profiles: [], settings });
    if (p === "/api/settings") return json(settings);
    if (p === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", calls: [] }, plugins: S.plugins.filter((e) => !e.off).flatMap((e) => e.providers.map((id) => ({ id, pid: id, name: id, icon: "generic", spec: e.spec, signedIn: false, models: [] }))) });
    if (p === "/api/plugins") return json(state());
    if (p === "/api/plugins/listings") return json({ listings: S.listings });
    if (p === "/api/plugins/market") return json({ listings: S.listings, state: state() });
    if (p === "/api/plugins/counts") return json({ plugins: {}, liked: [] });
    if (p === "/api/plugins/npm") return json({ npm: Object.fromEntries(S.listings.map((l) => [l.package, l.npm])) });
    if (p === "/api/plugins/page") return json({ readme: "# Read me" });
    return json({});
  });
  await page.goto("http://magpie.test/?view=plugins");
  const view = page.locator("#view-plugins");
  // where the keyboard is: the plugin, what the control says, its ring
  const at = () => page.evaluate(() => {
    const n = document.activeElement, box = n.closest("[data-pkg], [data-spec]");
    if (n === document.body || n.id === "view-plugins") return "lost";
    const where = n.closest("#modal") ? "sheet" : box ? (box.dataset.pkg || box.dataset.spec).replace(/.*opencode-|-auth$/g, "") : "page";
    const what = n === box ? "itself" : n.matches(".dialog, .pm-rest") ? n.classList[0] : n.textContent.trim();
    return where + ": " + what + (n.matches(":focus-visible") ? "" : " (no ring)");
  });
  const is = async (want, why) => {
    let got;
    for (const end = Date.now() + 6000; (got = await at()) !== want && Date.now() < end; ) await page.waitForTimeout(30);
    assert.equal(got, want, why);
  };
  // stays is is, still true a while after
  const stays = async (want, why) => { await is(want, why); await page.waitForTimeout(250); assert.equal(await at(), want, why); };
  const box = (id) => view.locator(`:is([data-pkg="${pkg(id)}"], [data-spec="${pkg(id)}"]):visible`).first();
  const button = (id, says) => box(id).getByRole("button", { name: says, exact: true });
  const press = async (on, key = "Enter") => { await on.and(page.locator(":enabled")).focus(); await page.keyboard.press(key); };
  const top = () => view.evaluate((v) => v.scrollTop);
  // ten frames with no scroll: Playwright's focus() may move the page, unlike
  // the app's own, and a menu opened before that scroll is told of closes
  const still = () => page.evaluate(() => new Promise((ok) => {
    let n = 0;
    const moved = () => { n = 0; }, f = () => { if (++n < 10) return requestAnimationFrame(f); document.removeEventListener("scroll", moved, true); ok(); };
    document.addEventListener("scroll", moved, true);
    requestAnimationFrame(f);
  }));
  await (S.tab === "installed" ? view.locator(".pm-row, .pm-none") : view.locator(".pm-card")).first().waitFor();
  // the cards don't wait for what keeps the focus (pluginfocus.js): a press
  // before it is there loses it at the next draw, in a slow browser
  await page.waitForFunction(() => window.pmKeepFocus);
  return { page, view, S, sent, hold, is, stays, box, button, press, top, still, tab: () => page.keyboard.press(st.webkit ? "Alt+Tab" : "Tab") };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the keyboard's focus is kept over a draw of the Plugins page", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch(process.env.PW_CHANNEL ? { channel: process.env.PW_CHANNEL } : {}));
    t.after(() => browser.close());
    const it = (name, S, f) => t.test(name, async (st) => { st.webkit = engine === "webkit"; await f(await open(st, browser, S)); });

    await it("Install: its card while it installs, then its button", {}, async (p) => {
      for (const [id, key] of [["river", "Enter"], ["sea", "Space"]]) {
        const done = p.hold("/api/plugins/add");
        await p.press(p.button(id, "Install"), key);
        await p.stays(id + ": itself", "while it installs, its card has the focus");
        done();
        await p.stays(id + ": Sign in", "the button that took Install's place has it");
      }
      assert.equal(p.sent.length, 2);
      await p.page.keyboard.press("Shift+" + (engine === "webkit" ? "Alt+" : "") + "Tab");
      await p.is("sea: itself", "and Shift+Tab goes on from there");
    });

    await it("Install that fails: Install again", { fails: "add" }, async (p) => {
      await p.press(p.button("lake", "Install"));
      await p.stays("lake: Install");
    });

    await it("Enter held down on Install presses nothing else", {}, async (p) => {
      await p.button("river", "Install").and(p.page.locator(":enabled")).focus();
      for (let i = 0; i < 12; i++) { await p.page.keyboard.down("Enter"); await p.page.waitForTimeout(40); }
      await p.is("river: Sign in");
      assert.equal(await p.page.locator("#modal").isHidden(), true, "the card's sheet is not opened by the key held down");
      await p.page.keyboard.up("Enter");
      assert.deepEqual(p.sent, ["add " + pkg("river")]);
      // let go and pressed again, it is pressed
      await p.box("lake").focus();
      await p.page.keyboard.press("Enter");
      await p.page.locator("#modal .pm-detail").waitFor();
    });

    await it("a reader who has moved on keeps the new place", {}, async (p) => {
      let go = p.hold("/api/plugins/add");
      await p.press(p.button("river", "Install"));
      await p.is("river: itself");
      await p.box("lake").focus();
      go();
      await p.button("river", "Sign in").waitFor();
      await p.stays("lake: itself", "another card");
      go = p.hold("/api/plugins/add");
      await p.press(p.button("sea", "Install"));
      await p.is("sea: itself");
      await p.page.locator('#nav button[data-view="plugins"]').focus();
      const was = await p.page.evaluate(() => { window.was = document.activeElement; return was.tagName; });
      assert.equal(was, "BUTTON");
      go();
      await p.button("sea", "Sign in").waitFor();
      await p.page.waitForTimeout(250);
      assert.equal(await p.page.evaluate(() => document.activeElement === was), true, "the sidebar's button");
      // Shift+Tab out of the page, as Linux's own window names it: key
      // "Unidentified", code Tab. blur() plays the focus leaving the page
      go = p.hold("/api/plugins/add");
      await p.press(p.button("lake", "Install"));
      await p.is("lake: itself");
      await p.page.evaluate(() => {
        const card = document.activeElement;
        card.dispatchEvent(new KeyboardEvent("keydown", { key: "Unidentified", code: "Tab", shiftKey: true, bubbles: true, cancelable: true }));
        card.blur();
      });
      go();
      await p.button("lake", "Sign in").waitFor();
      await p.page.waitForTimeout(250);
      assert.equal(await p.page.evaluate(() => document.activeElement === document.body), true, "Shift+Tab out of the page isn't undone by the draw");
    });

    await it("a mouse's press leaves no ring", {}, async (p) => {
      await p.button("river", "Install").and(p.page.locator(":enabled")).click();
      await p.button("river", "Sign in").waitFor();
      await p.page.waitForTimeout(250);
      assert.equal(await p.view.locator(":focus-visible").count(), 0);
      assert.equal(await p.view.locator(".pm-card:focus, .pm-rest").count(), 0);
    });

    await it("Update on a card, and See all", { plugins: [plugin("river", { version: "1.0.0", providers: [] })], listings: [listing("river", 0), ...Array.from({ length: 59 }, (_, i) => listing("n" + i, i + 1))] }, async (p) => {
      const go = p.hold("/api/plugins/upgrade");
      await p.press(p.button("river", "Update"));
      await p.stays("river: itself");
      go();
      await p.box("river").getByText("Installed", { exact: true }).waitFor();
      await p.stays("river: itself", "Installed can't be pressed: the card keeps it");
      await p.press(p.view.locator(".pm-more:visible").first());
      await p.view.locator(".pm-virtual").waitFor();
      const first = (await p.view.locator(".pm-virtual .pm-card").first().getAttribute("data-pkg")).replace(/.*opencode-|-auth$/g, "");
      await p.is(first + ": itself", "See all is gone: the first card of what it shows");
      // the kinds' strip, and a menu whose button is drawn again
      const kinds = p.view.locator(".pm-bar button").first();
      const said = (await kinds.textContent()).trim();
      await p.press(kinds);
      await p.is("page: " + said);
      const sort = p.view.locator(".pm-bar button", { hasText: "Sort" });
      await sort.focus();
      await p.still();
      await p.page.keyboard.press("Enter");
      await p.page.locator(".proto-menu").waitFor();
      await p.page.keyboard.press("ArrowDown");
      await p.page.keyboard.press("Enter");
      await p.page.locator(".proto-menu").waitFor({ state: "detached" });
      await p.page.waitForFunction(() => document.activeElement?.closest(".pm-bar"));
      assert.equal(await sort.evaluate((n) => n === document.activeElement), true, "Sort has it again");
    });

    await it("a card partly below the window's edge, with no scroll", {}, async (p) => {
      await p.button("river", "Install").and(p.page.locator(":enabled")).focus();
      const edge = await p.box("river").evaluate((n) => Math.round(n.getBoundingClientRect().bottom) - 20);
      await p.page.setViewportSize({ width: 1100, height: edge });
      const cut = () => p.box("river").evaluate((n) => n.getBoundingClientRect().bottom - n.closest(".view").getBoundingClientRect().bottom);
      assert.ok(await cut() > 5 && await p.view.evaluate((v) => v.scrollHeight - v.clientHeight) > 40, "cut off, and the page can scroll");
      await p.page.waitForTimeout(1200); // the app's own window for a reader's scroll
      const y = await p.top(), go = p.hold("/api/plugins/add");
      await p.page.keyboard.press("Enter");
      await p.stays("river: itself");
      assert.equal(await p.top(), y);
      go();
      await p.stays("river: Sign in");
      assert.equal(await p.top(), y);
    });

    // a list long enough to be drawn in part: the card with focus is far
    // above the view when an answer draws the page again
    await it("a card far from the view, with no scroll", { listings: Array.from({ length: 90 }, (_, i) => listing("n" + i, i)) }, async (p) => {
      await p.press(p.view.locator(".pm-more:visible").first());
      await p.view.locator(".pm-virtual").waitFor();
      const go = p.hold("/api/plugins/add");
      await p.press(p.button("n1", "Install"));
      await p.is("n1: itself");
      // the reader's own scroll, with the wheel, till it has come to rest
      await p.page.mouse.move(700, 500);
      for (const end = Date.now() + 8000; await p.top() < 2000 && Date.now() < end; await p.page.waitForTimeout(60)) await p.page.mouse.wheel(0, 700);
      await p.box("n1").and(p.page.locator(".pm-held")).waitFor();
      let y;
      do { y = await p.top(); await p.page.waitForTimeout(150); } while (Math.abs(await p.top() - y) >= 1);
      go();
      await p.stays("n1: Sign in");
      assert.ok(Math.abs(await p.top() - y) < 1, `the page stays at ${y}: ${await p.top()}`);
    });

    await it("a sheet closed gives it back to the card it was opened from", { plugins: [] }, async (p) => {
      await p.box("lake").focus();
      await p.page.keyboard.press("Enter");
      const act = p.page.locator("#modal .pm-dact button");
      await act.waitFor();
      // the sheet's own button, drawn again as it goes
      const go = p.hold("/api/plugins/add");
      await p.press(act);
      await p.stays("sheet: dialog", "while it installs, the sheet has it");
      go();
      await p.stays("sheet: Sign in");
      await p.page.keyboard.press("Escape");
      await p.stays("lake: itself", "the cards were drawn again under the sheet");
    });

    await it("a plugin's sheet: its Check and its switch", { plugins: [plugin("river")] }, async (p) => {
      await p.box("river").focus();
      await p.page.keyboard.press("Enter");
      const sheet = p.page.locator("#modal .pm-detail");
      const go = p.hold("/api/plugins/check");
      await p.press(sheet.locator(".pm-recheck"));
      await p.stays("sheet: dialog");
      go();
      await p.stays("sheet: Check");
      await p.press(sheet.locator(".pm-auto"), "Space");
      const on = () => p.page.evaluate(() => document.activeElement.matches(".pm-auto") && document.activeElement.getAttribute("aria-checked"));
      await p.page.waitForFunction(() => document.activeElement.matches(".pm-auto[aria-checked=true]"));
      await p.page.waitForTimeout(250);
      assert.equal(await on(), "true", "the switch, drawn again on");
    });

    const three = () => ({ tab: "installed", plugins: ["river", "lake", "sea"].map((id) => plugin(id, { version: "1.0.0", providers: [] })) });
    await it("Installed: Update, Update all", three(), async (p) => {
      let go = p.hold("/api/plugins/upgrade");
      await p.press(p.button("lake", "Update"));
      await p.stays("lake: itself", "while it updates, its row has it");
      go();
      await p.button("lake", "Update").waitFor({ state: "detached" });
      await p.stays("lake: itself", "Update is gone: the row keeps it");
      await p.tab();
      const next = await p.box("lake").getByRole("button").first().textContent();
      await p.is("lake: " + next.trim(), "and Tab goes to the row's first button");

      const all = p.view.locator(".pm-updates .pm-up");
      p.S.fails = "update";
      await p.press(all);
      await p.stays("page: Update all (2)", "it failed: Update all again");
      p.S.fails = "";
      go = p.hold("/api/plugins/update");
      await p.press(all);
      await p.stays("page: pm-updates", "while they update, the banner has it");
      go();
      await p.view.locator(".pm-updates").waitFor({ state: "detached" });
      const first = (await p.view.locator(".pm-row").first().getAttribute("data-spec")).match(/opencode-(.*)-auth/)[1];
      await p.stays(first + ": itself", "the banner is gone: the first row");
    });

    await it("Installed: Remove, Switch off, Check for updates", three(), async (p) => {
      const ids = () => p.view.locator(".pm-row:visible").evaluateAll((rs) => rs.map((r) => r.dataset.spec.replace(/.*opencode-|-auth$/g, "")));
      const order = await ids();
      const dialog = p.page.locator(".action-confirm");
      await p.press(p.button(order[1], "Remove"));
      await dialog.locator("button:focus").waitFor();
      await p.page.keyboard.press("Escape");
      await p.is(order[1] + ": Remove", "not removed: Remove has it again");
      let go = p.hold("/api/plugins/remove");
      await p.page.keyboard.press("Enter");
      await dialog.locator("button:focus").waitFor();
      await dialog.locator("button.primary").focus();
      await p.page.keyboard.press("Enter");
      await p.stays(order[1] + ": itself", "while it is removed, its row has it");
      go();
      await p.stays(order[2] + ": itself", "the next plugin's row took its place");

      go = p.hold("/api/plugins/check");
      await p.press(p.view.locator(".pm-check"));
      await p.stays("page: Checking…", "the button that asks keeps the keyboard");
      go();
      await p.stays("page: Check for updates");

      // off, it goes into the list folded away
      await p.press(p.button(order[0], "Switch off"));
      await p.stays(order[2] + ": itself");
      // the last one gone too: what the page offers then
      await p.press(p.button(order[2], "Switch off"));
      await p.button(order[2], "Switch on").waitFor();
      await p.stays(order[2] + ": Switch on", "all are off, so they are the list: the same button's other half");
    });

    await it("Installed: a row that asks, and its options", { tab: "installed", plugins: [plugin("river", { version: "1.0.0", moved: ["grok"], optionsExample: { a: 1 }, options: { port: 1234 } }), plugin("lake")] }, async (p) => {
      await p.press(p.button("river", "Switch off"));
      await p.is("river: Cancel", "the row asks: its Cancel");
      await p.page.keyboard.press("Enter");
      await p.stays("river: Switch off");
      await p.press(p.button("river", "Options"));
      const ta = p.box("river").locator("textarea");
      await ta.waitFor();
      await ta.evaluate((n) => n.setSelectionRange(4, 7));
      // an answer draws the row again while the reader types in it
      p.S.plugins[1].version = "1.0.0";
      await p.page.evaluate(() => { window.was = document.activeElement; loadPlugins(); });
      await p.page.waitForFunction(() => !was.isConnected);
      await p.page.waitForTimeout(250);
      assert.deepEqual(await p.page.evaluate(() => { const n = document.activeElement; return [n.matches(".pm-opts textarea"), n.selectionStart, n.selectionEnd]; }), [true, 4, 7], "the caret where it was");
      await p.page.keyboard.press("Escape");
      await p.stays("river: Options", "the editor closed: Options");
    });

    // a window too narrow for the sidebar's own tabs shows the page's
    await it("the page's tabs", { width: 900, plugins: [plugin("river")] }, async (p) => {
      const tab = p.view.locator(".lib-tabs .opt[data-seg=installed]");
      await tab.waitFor();
      await p.press(tab);
      await p.view.locator(".pm-row").waitFor();
      await p.stays("page: Installed · 1");
    });
  });
}
