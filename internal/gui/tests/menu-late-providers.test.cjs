// Run with Node's test runner and Playwright on the module path; see README.md.
// Providers' list is asked for as magpie opens and again after many a change,
// and can answer after the reader went on to another page. Drawing it closed
// whatever menu was open, on any page. A menu elsewhere, or in an ask, now
// stays and works; one on what Providers draws again still closes with it.
// Nothing here is about words, so it is in one language, in Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { intoSight } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const settings = {
  theme: "light", lang: "en", version: "test", dir: "/test", lanURLs: [], proxy: "", proxySource: "off",
  proxies: [{ id: "px1", name: "Tokyo", url: "http://10.0.0.1:8080", uses: [{ provider: "relay" }] }, { id: "px2", name: "Osaka", url: "http://10.0.0.2:8080" }],
};
const relay = (name) => ({
  id: "relay", name, icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "@px1",
});
const session = {
  id: "claude:s-1", agent: "claude", native: "s-1", title: "a task", dir: "/home/me/app", modified: new Date().toISOString(),
  resume: "claude --resume s-1", path: "~/.claude/projects/x/s-1.jsonl", size: 1024, messages: 4, files: 1, deletable: true,
};
const reset = {
  provider: "codex", user: "me", name: "Codex", windows: [{ name: "5h", used: 40 }],
  resets: { count: 2, each: [{ id: "c1", until: "2099-01-01T00:00:00Z" }, { id: "c2", until: "2099-02-01T00:00:00Z" }] },
};

// st.hold: /api/providers answers only when let go, with st.name
function serve(st) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") {
      if (st.hold) await new Promise((go) => st.held.push(go));
      return json({ providers: [relay(st.name)], presets: [], excluded: [], gateway: { running: true, window: true } });
    }
    if (url.pathname === "/api/sessions/manage") return json({ sessions: [session], home: "/home/me" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }).catch(() => {}); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, st) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 800 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    page.errors = [];
    page.on("pageerror", (e) => page.errors.push(e.message));
    await page.route("**/*", serve(st));
    await page.goto("http://magpie.test/?view=providers");
    return page;
  };
  const menu = (page) => page.locator(".proto-menu");
  // the list in with this name, and drawn where Providers is the page shown
  // (under another page it is drawn when Providers is opened)
  const drawn = (page, name) => page.waitForFunction((n) => providers?.providers[0]?.name === n
    && (view !== "providers" || document.querySelector("#providers .row.provider .name")?.textContent === n), name);
  // the answer comes in now, and the list is drawn of it
  const answer = async (page, st) => {
    st.hold = false;
    for (const go of st.held.splice(0)) go();
    await drawn(page, st.name);
  };

  // magpie opened on Providers, another page picked before its list came
  const away = {
    sessions: { at: "#view-sessions .sm-find-opts", pick: async (page) => {
      await menu(page).locator(".pm-item", { hasText: "As a list" }).click();
      await page.waitForFunction(() => localStorage.getItem("magpie.sessionsFolders") === "flat");
    } },
    settings: { at: "#langPick", pick: (page) => menu(page).locator(".pm-item.on").click() },
  };
  for (const [view, { at, pick }] of Object.entries(away)) {
    test(`${engine}: a menu open on ${view} stays as Providers' list comes in late`, async (t) => {
      const st = { hold: true, held: [], name: "Relay" };
      const page = await open(t, st);
      await page.evaluate((v) => show(v), view);
      await page.locator(at).click();
      await menu(page).waitFor();
      assert.ok(st.held.length, "the list is still on its way");
      await menu(page).evaluate((m) => { m.dataset.same = "1"; });
      await answer(page, st);
      assert.equal(await menu(page).count(), 1, "the menu is open");
      assert.equal(await menu(page).getAttribute("data-same"), "1", "and is the one the reader opened");
      assert.ok(await page.locator(at).evaluate((b) => b.classList.contains("open")), "its button says so");
      await pick(page);
      assert.equal(await menu(page).count(), 0);
      assert.deepEqual(page.errors, []);
    });
  }

  for (const view of ["usage", "providers"]) {
    test(`${engine}: a menu in an ask over ${view} stays as the list is drawn again`, async (t) => {
      const st = { held: [], name: "Relay" };
      const page = await open(t, st);
      await drawn(page, "Relay");
      if (view !== "providers") await page.locator(`#nav [data-view=${view}]`).click();
      await page.locator(`#view-${view}`).waitFor();
      await page.evaluate((q) => askReset(q), reset);
      const pick = page.locator("#modal .reset-card");
      await pick.click();
      await menu(page).waitFor();
      st.name = "Relay 2";
      await page.evaluate(() => loadProviders());
      await drawn(page, "Relay 2");
      assert.equal(await menu(page).count(), 1, "the menu is open");
      await menu(page).locator(".pm-item").nth(1).click();
      assert.equal(await menu(page).count(), 0);
      assert.ok(await pick.evaluate((b) => b.isConnected && b.classList.contains("set")), "the ask took the pick");
      assert.deepEqual(page.errors, []);
    });
  }

  test(`${engine}: a menu in a provider's editor closes as the list is drawn again`, async (t) => {
    const st = { held: [], name: "Relay" };
    const page = await open(t, st);
    await page.locator(".row.provider", { hasText: "Relay" }).click();
    const adv = page.locator(".editor details.advanced"), saved = page.locator(".editor button.proxy-saved");
    await adv.waitFor({ state: "attached" });
    if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
    // as a reader would: scrolled to first, since a scroll closes a menu,
    // and the editor no longer drawn again as what it asked for comes in
    const settle = async () => {
      await intoSight(saved);
      await page.waitForFunction(() => {
        const s = (window.settled ||= {}), b = document.querySelector(".editor button.proxy-saved"), y = b?.getBoundingClientRect().top;
        if (s.b !== b || s.y !== y) Object.assign(s, { b, y, at: performance.now() });
        return b && performance.now() - s.at > 300;
      });
    };
    await settle();
    await saved.click();
    await menu(page).waitFor();
    // closed before the redraw, not after: a menu hands the focus back to its
    // field as it closes, and the redraw finds the field that has it
    await saved.evaluate((b) => { window.pressed = b; protoMenu.done = () => { window.wasThere = b.isConnected; }; });
    st.name = "Relay 2";
    await page.evaluate(() => loadProviders());
    await drawn(page, "Relay 2");
    assert.equal(await page.evaluate(() => window.pressed.isConnected), false, "the button it hung on was drawn again");
    assert.equal(await menu(page).count(), 0, "the menu went with it");
    assert.equal(await page.evaluate(() => window.wasThere), true, "while its button was still there");
    // and the one in its place opens
    await settle();
    await saved.click();
    await menu(page).waitFor();
    assert.deepEqual(page.errors, []);
  });

  test(`${engine}: a menu left open on another page closes as Providers is shown`, async (t) => {
    const st = { held: [], name: "Relay" };
    const page = await open(t, st);
    await drawn(page, "Relay");
    await page.locator("#nav [data-view=sessions]").click();
    await page.locator(away.sessions.at).click();
    await menu(page).waitFor();
    st.name = "Relay 2";
    // as the keyboard's page keys do, no click to close it
    await page.evaluate(() => show("providers"));
    await page.evaluate(() => loadProviders());
    await drawn(page, "Relay 2");
    assert.equal(await menu(page).count(), 0, "its button is on a page no longer shown");
    assert.deepEqual(page.errors, []);
  });
}
