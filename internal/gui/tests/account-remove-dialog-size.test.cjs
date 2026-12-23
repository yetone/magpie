// Run with Node's test runner and Playwright on the module path; see README.md.
// huige545 (X): "在 ChatGPT 供应商弹窗里点「移除」撤销 Codex 授权登录后，
// Magpie 窗口会缩小到极小，基本没法操作，只能重启恢复" (Windows, 0.1.7094,
// the ChatGPT provider's dialog). Removing an account redraws the dialog
// without the pressed Remove. The bar's own Remove, the provider's, says the
// same and was taken for it: it got the focus, and holding it where the
// account's had been cut the dialog down to a strip of its head and its bar.
// A removal leaves the dialog as tall as it was, or as its content needs,
// where it was, its list where it was scrolled to, and the focus never, not
// for a moment, on the button that deletes the provider, nor on the Remove of
// another list (a fallback's, which asks nothing): an account of ChatGPT and
// of a plugin's subscription, and an API key, by the mouse and by the keyboard
// (WebKit focuses no button that is clicked, so only its keyboard showed it).
// In every language, large, the window's smallest and a phone's browser;
// Chromium as Windows has it (WebView2), WebKit as the Mac. MAGPIE_ASSETS
// selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = { en: "Remove", zh: "移除", "zh-TW": "移除", ja: "削除", de: "Entfernen", ko: "제거" };
const names = ["one@example.com", "two@example.com", "three@example.com", "four@example.com", "five@example.com"];
const mime = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" };
const kinds = {
  codex: { name: "ChatGPT", path: "/api/login/forget" },
  kiro: { name: "Kiro", path: "/api/login/forget" },
  acme: { name: "Acme", path: "/api/keys/remove" },
};

function serve(lang, web, id, n, posts, fallback) {
  const keys = id === "acme", plugin = id === "kiro", { name } = kinds[id];
  let rows = names.slice(0, n).map((user, i) => ({ user, active: i === 0 && n > 1 })); // (Codex's only one in use has Sign out)
  const providers = () => ({
    providers: [{
      id, name, icon: "generic", chat: keys ? "https://acme.test/v1" : "", responses: "", anthropic: "", catalog: "", routing: "smart",
      models: Array.from({ length: 8 }, (_, i) => ({ id: "m" + i, name: "M" + i, on: true })), agents: [], fallback, headers: {},
      ...keys
        ? { key: { set: true }, keyList: rows.map((r, i) => ({ id: r.user, name: r.user, masked: "sk-…" + i, active: r.active, on: true })) }
        : { keyList: [], key: {}, account: rows[0] && { agent: id, agentName: name, agentIcon: "generic", user: rows[0].user, plan: "plus", logins: rows.map((r) => ({ ...r, plan: "plus", on: true })) } },
    }],
    presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: plugin ? [{ id, pid: id, name, icon: "generic", signedIn: true, methods: [{ type: "oauth" }] }] : [],
    onPlugins: plugin ? [id] : [],
  });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === kinds[id].path) {
      const body = route.request().postDataJSON(), gone = body.user || body.ref;
      posts.push(gone);
      rows = rows.filter((r) => r.user !== gone);
      if (rows[0] && !rows.some((r) => r.active)) rows[0].active = true;
      await new Promise((resolve) => setTimeout(resolve, 60));
      return json(providers());
    }
    // (the title bar's colour, on Windows, is no size)
    if (url.pathname.startsWith("/api/window") && url.pathname !== "/api/window/titlebar") posts.push(url.pathname + url.search);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await route.fulfill({ body: await fs.readFile(file), contentType: mime[path.extname(file)] }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the dialog's place, and the height its content asks for in this window
const size = (page) => page.evaluate(() => {
  const m = document.querySelector("#modal"), d = m.firstElementChild, b = d.querySelector(".ebody"), c = getComputedStyle(m), r = d.getBoundingClientRect();
  const space = m.clientHeight - parseFloat(c.paddingTop) - parseFloat(c.paddingBottom);
  return { scroll: b.scrollTop, room: b.scrollHeight - b.clientHeight, bar: !!document.activeElement.closest("#modal .bar"), moving: d.getAnimations().some((a) => a.playState !== "finished"), top: r.top, height: r.height, needs: Math.min(space, r.height + b.scrollHeight - b.clientHeight), hidden: m.hidden };
});
// two reads alike in a row, a few frames apart, a redraw's animation over: it
// starts 2px low, and a busy Mac held its first frame for both
async function still(page) {
  let was = await size(page);
  for (let i = 0; i < 200; i++) {
    await page.waitForTimeout(80);
    const now = await size(page);
    if (!now.moving && JSON.stringify(now) === JSON.stringify(was)) return now;
    was = now;
  }
  return was;
}
async function open(browser, lang, web, width, height, id, n, fallback = []) {
  const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
  const page = await context.newPage();
  const win = browser.browserType() === chromium;
  await page.addInitScript((p) => Object.defineProperty(navigator, "platform", { get: () => p }), win ? "Win32" : "MacIntel");
  page.setDefaultTimeout(60000); // a first draw took over 20s on a busy Mac
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, web, id, n, posts, fallback));
  await page.goto("http://magpie.test/?view=providers");
  await page.locator(".row.provider", { hasText: kinds[id].name }).first().click();
  await page.locator(".editor .accts .acc").nth(n - 1).waitFor();
  await still(page);
  assert.equal(await page.evaluate(() => document.documentElement.classList.contains("win")), win, "the page of the right system");
  return { context, page, errors, posts };
}

const sizes = [[false, 1100, 800], [false, 560, 420], [true, 420, 760]];
// how many accounts there are, which one goes (the last, of a provider still
// listed without it), and the fallbacks below them
const cases = [["codex", 1, 0], ["codex", 2, 0], ["codex", 3, 2], ["codex", 5, 4], ["codex", 3, 2, ["x/a", "x/b"]], ["kiro", 3, 2], ["acme", 3, 2]];

for (const [engine, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  for (const lang of Object.keys(words)) {
    test(`${engine} ${lang}: an account removed leaves the dialog its height`, async (t) => {
      const browser = await browserType.launch();
      t.after(() => browser.close());
      const wrong = [];
      for (const [web, width, height] of sizes) for (const [id, n, which, fallback] of cases) for (const by of ["mouse", "keyboard"]) {
        const at = `${width}x${height} ${id} ${which + 1} of ${n}${fallback ? ", with fallbacks," : ""} by ${by}`;
        const { context, page, errors, posts } = await open(browser, lang, web, width, height, id, n, fallback);
        if (fallback) await page.locator(".editor .fbrow").nth(1).waitFor();
        const row = page.locator(".editor .accts .acc", { hasText: names[which] });
        const press = (b) => by === "mouse" ? b.click() : b.press("Enter");
        const more = row.locator(".acc-more");
        await row.hover();
        if (await more.count() && await more.getAttribute("aria-expanded") === "false") await press(more);
        const remove = row.getByRole("button", { name: words[lang], exact: true });
        await remove.scrollIntoViewIfNeeded(); // as the press would, once measured
        const was = await still(page);
        await page.evaluate(() => { window.onDelete = 0; document.addEventListener("focusin", (e) => { if (e.target.matches("#modal .bar .danger")) window.onDelete++; }); });
        await press(remove);
        await press(page.locator("dialog.action-confirm[open] button").last());
        await row.waitFor({ state: "detached" });
        const now = await still(page);
        assert.deepEqual(posts, [names[which]], `${at}: it was removed, and nothing asked for another window size`);
        assert.equal(now.hidden, false, `${at}: the dialog is still open`);
        if (now.height < Math.min(was.height, now.needs) - 1) wrong.push(`${at}: ${was.height}px tall, then ${now.height}px (its content asks for ${now.needs}px)`);
        else if (Math.abs(now.top - was.top) > 1) wrong.push(`${at}: at ${was.top}px, then ${now.top}px`);
        else if (Math.abs(now.scroll - Math.min(was.scroll, now.room)) > 1) wrong.push(`${at}: scrolled to ${was.scroll}px, then ${now.scroll}px of ${now.room}px`);
        const { deletes, typing, other } = await page.evaluate((word) => { const a = document.activeElement; return { deletes: window.onDelete, typing: a.matches("input, textarea"), other: a.textContent.trim() === word && !a.closest(".accts") && (a.closest(".bar") ? "the provider" : a.parentElement.className) }; }, words[lang]);
        if (deletes || now.bar) wrong.push(`${at}: the focus was on the bar's button that deletes the provider`);
        if (other) wrong.push(`${at}: the focus is on the Remove of ${other}`);
        if (typing) wrong.push(`${at}: the focus is in a field, which nobody asked to type in`);
        assert.deepEqual(errors, [], `${at}: page errors`);
        await context.close();
      }
      assert.deepEqual(wrong, []);
    });
  }

  // whatever a redraw leaves to be held, the dialog isn't cut short for it
  test(`${engine}: a hold never makes the dialog shorter`, async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    for (const [web, width, height] of sizes) {
      const at = `${width}x${height}`;
      // the pressed element gone from a part drawn again, the focus on the bar
      let { context, page } = await open(browser, "zh", web, width, height, "codex", 5);
      let was = await still(page);
      await page.evaluate(() => {
        document.querySelector("#modal .bar button").focus({ preventScroll: true });
        const row = document.querySelector(".editor .accts .acc");
        row.querySelector("button").dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
        row.remove();
      });
      let now = await still(page);
      assert.ok(now.height >= Math.min(was.height, now.needs) - 1, `${at}: a pressed row gone, ${was.height}px then ${now.height}px (needs ${now.needs}px)`);
      assert.ok(Math.abs(now.top - was.top) <= 1, `${at}: a pressed row gone, at ${was.top}px then ${now.top}px`);
      await context.close();
      // a button of the bar asked for at the very top
      ({ context, page } = await open(browser, "zh", web, width, height, "codex", 5));
      was = await still(page);
      await page.evaluate(() => {
        document.querySelector("#modal .bar button").dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
        modalHold.y = 0;
        holdModal();
      });
      now = await still(page);
      assert.ok(now.height >= Math.min(was.height, now.needs) - 1, `${at}: held too high, ${was.height}px then ${now.height}px (needs ${now.needs}px)`);
      await context.close();
    }
  });
  // a control gone with nothing like it left: the one with its number gets
  // the focus, but for the button that deletes the provider
  test(`${engine}: a control found by its number is never the provider's Remove`, async (t) => {
    const browser = await browserType.launch();
    t.after(() => browser.close());
    const { page } = await open(browser, "zh", false, 1100, 800, "codex", 2);
    const on = await page.evaluate(() => {
      const d = document.querySelector("#modal").firstElementChild, ctl = "input, textarea, select, button";
      const last = (n) => { const b = document.createElement("button"); b.textContent = "only one of these"; n.querySelector(".bar").before(b); return b; };
      last(d.firstElementChild).focus({ preventScroll: true });
      const all = [...d.querySelectorAll(ctl)], next = all[all.indexOf(document.activeElement) + 1];
      const again = d.firstElementChild.cloneNode(true);
      again.querySelector(".bar").previousElementSibling.remove();
      openModal(again, true);
      return { next: next.matches(".bar .danger"), pressed: document.activeElement.matches(".bar .danger"), inside: d.contains(document.activeElement) };
    });
    assert.deepEqual(on, { next: true, pressed: false, inside: true });
  });
}
