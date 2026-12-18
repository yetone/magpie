// Run with Node's test runner and Playwright on the module path; see README.md.
// What the window shows can be selected and copied: names, versions, errors
// and status lines, not only the few places that opted in (tmr11235 on X:
// magpie很多地方的文字都不能选中复制，各种名字版本报错都选不了). A
// provider's name and its row's line about a signed-out account, a plugin's
// version, the version on About, a status toast, a request's error in Usage ›
// Requests, a dialog's words: each is user-select text, and a selection made
// over it reads back its words. A drag across the provider's name selects it
// and opens nothing; a plain click on the row still opens its editor. The
// window's chrome stays chrome: the navigation, every button, tab and
// segment, the title bar that drags the window. Both engines, English and
// Chinese, wide and narrow. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { server } = require("./app-pages.cjs");

const ERR = "upstream_error: Relay Nine answered 502 Bad Gateway";
const VERSION = "0.1.9876";
const provider = {
  icon: "generic", id: "relay", preset: "relay", name: "Relay Nine", host: "relay.example", chat: "https://relay.example/v1", responses: "", anthropic: "https://relay.example", catalog: "",
  agents: [], fallback: [], headers: {}, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", key: { set: true, masked: "sk-…one" },
  models: [{ id: "claude-opus-9", name: "", on: true }],
};
const sub = {
  id: "zcode", name: "ZCode", icon: "zcode", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "glm-5", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "zcode", agentName: "ZCode", user: "lapsed@example.com", plan: "Pro", logins: [{ user: "lapsed@example.com", plan: "Pro", active: true, on: true, lapsed: true }] },
};
const now = Date.now();
const ROW = {
  route_id: 701, t: new Date(now - 60e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "relay", providerName: "Relay Nine",
  req: "claude-opus-9", model: "claude-opus-9", in: 0, out: 0, ms: 900, status: 502, err: ERR, err_type: "upstream_error", rid: "req_502", ep: "/v1/messages", cost: 0, priced: false,
};

function serve(lang) {
  const base = server(lang);
  const settings = { lang, theme: "light", tray: "panel", currency: "usd", version: VERSION };
  return (route) => {
    const u = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (u.pathname === "/api/providers") return json({ providers: [provider, sub], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999", calls: [] }, plugins: [] });
    if (u.pathname === "/api/settings") return json(settings);
    if (u.pathname === "/api/usage/requests") {
      return json({ period: u.searchParams.get("period"), rows: [ROW], offset: 0, total: 1, calls: 1, errors: 1, input: 0, output: 0, cache_read: 0, cache_write: 0, cost: 0, unpriced: 0, by: { model: [] }, bucket: "hour", series: [], agents: [], speeds: [], provider_speeds: [] });
    }
    return base(route);
  };
}

const selectOf = (loc) => loc.evaluate((e) => { const s = getComputedStyle(e); return s.userSelect || s.webkitUserSelect; });
// what a selection over the element's words reads back, as a copy would take it
const picked = (loc) => loc.evaluate((e) => {
  const s = getSelection();
  s.removeAllRanges();
  s.selectAllChildren(e);
  const got = String(s);
  s.removeAllRanges();
  return got;
});
async function copyable(loc, words, what) {
  await loc.waitFor();
  assert.notEqual(await selectOf(loc), "none", what + " is user-select none");
  const got = await picked(loc);
  assert(got.includes(words), what + ": selected " + JSON.stringify(got) + ", not " + JSON.stringify(words));
}
// a mouse drag across loc's words, as a reader selecting them does
async function drag(page, loc) {
  await page.evaluate(() => getSelection().removeAllRanges());
  await loc.scrollIntoViewIfNeeded();
  const b = await loc.boundingBox();
  const y = b.y + b.height / 2;
  await page.mouse.move(b.x + 1, y);
  await page.mouse.down();
  await page.mouse.move(b.x + b.width / 2, y, { steps: 4 });
  await page.mouse.move(b.x + b.width - 1, y, { steps: 4 });
  await page.mouse.up();
  return page.evaluate(() => String(getSelection()));
}
// every control in sight, and the window's chrome, stays unselectable
const chromeSelectable = (page) => page.evaluate(() => {
  const sel = (e) => { const s = getComputedStyle(e); return s.userSelect || s.webkitUserSelect; };
  const seen = (e) => e.getClientRects().length > 0;
  return [...document.querySelectorAll("nav, nav *, button, button *, [role=tab], .seg, .segs, .opt, header.top, header.top *, #side, #side *")]
    .filter((e) => seen(e) && sel(e) !== "none" && !e.closest("input, textarea, [contenteditable]"))
    .map((e) => e.tagName.toLowerCase() + "." + String(e.className).trim().replace(/\s+/g, ".")).slice(0, 8);
});

const SAY = { en: { out: "is signed out", saved: "Saved" }, zh: { out: "已退出登录", saved: "已保存" } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh"])) {
    for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420])) {
      test(`${engine} ${lang} ${width}: names, versions and errors can be selected, controls can't`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));

        // Providers: a provider's name, its row's line about a signed-out account
        await page.goto("http://magpie.test/?view=providers");
        const row = page.locator(".row.provider", { hasText: "Relay Nine" }).first();
        const name = row.locator(".who .name");
        await copyable(name, "Relay Nine", "a provider's name");
        const out = page.locator(".row.provider", { hasText: "lapsed@example.com" }).first().locator(".who .sub");
        await copyable(out, "lapsed@example.com", "a row's signed-out line");
        const said = await out.textContent();
        assert(said.includes(SAY[lang].out) || said.includes("signed out"), "sub line " + JSON.stringify(said));
        assert.deepEqual(await chromeSelectable(page), [], "chrome selectable on Providers");

        // a drag across the name selects it and opens nothing; a click opens it
        const got = await drag(page, name);
        await page.waitForTimeout(400);
        assert.equal(await page.locator("#modal:not([hidden]) .editor").count(), 0, "the drag opened the editor");
        assert(got.includes("Relay"), "dragged " + JSON.stringify(got));
        await page.evaluate(() => getSelection().removeAllRanges());
        await row.locator(".who .name").click();
        await page.locator("#modal:not([hidden]) .editor").first().waitFor();
        // a dialog's words are text, its buttons aren't
        assert.notEqual(await selectOf(page.locator("#modal .dialog")), "none", "the dialog");
        assert.deepEqual(await chromeSelectable(page), [], "chrome selectable in the dialog");
        await page.keyboard.press("Escape");
        await page.locator("#modal").waitFor({ state: "hidden" });

        // a status toast, a success as much as an error
        await page.evaluate((w) => status(w, "ok", 60000), SAY[lang].saved + " · Relay Nine");
        await copyable(page.locator("#status"), "Relay Nine", "an ok toast");
        await page.evaluate((w) => status(w, "err", 60000), ERR);
        await copyable(page.locator("#status"), ERR, "an error toast");
        await page.evaluate(() => status(""));

        // a plugin's version
        await page.goto("http://magpie.test/?view=plugins");
        await copyable(page.locator('#view-plugins .pm-card[data-pkg="@magpie-community/agent-kilo"] .pm-ver'), "2.5.2", "a plugin's version");
        await copyable(page.locator('#view-plugins .pm-card[data-pkg="@magpie-community/agent-kilo"] .pm-name'), "Kilo Code", "a plugin's name");
        assert.deepEqual(await chromeSelectable(page), [], "chrome selectable on Plugins");

        // Usage › Requests: the failed request's row and its detail
        await page.goto("http://magpie.test/?view=usage");
        await page.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        const tr = page.locator("#ledWrap .led tbody tr").first();
        await tr.waitFor();
        await tr.click();
        await page.locator("#ledReqPane .led-dl").waitFor();
        await copyable(page.locator("#ledReqPane .led-dl dd", { hasText: "Bad Gateway" }).first(), ERR, "a request's error");
        await copyable(page.locator("#ledReqPane .led-req-head .st"), "502", "a request's status");
        await copyable(page.locator("#ledReqPane .led-req-title"), "claude-opus-9", "a request's model");
        assert.deepEqual(await chromeSelectable(page), [], "chrome selectable on Usage");

        // Settings › About: the version
        await page.goto("http://magpie.test/?view=settings&tab=about");
        await copyable(page.locator("#about .row.pref .val code", { hasText: VERSION }).first(), VERSION, "the version on About");
        assert.deepEqual(errors, []);
      });
    }
  }
}
