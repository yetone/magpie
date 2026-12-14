// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord (12-15): a switch to turn off the names that open their
// settings on Routing and Routing groups, their dashed underline with them,
// kept across versions. Settings › General › Advanced › Names open their
// settings, saved in settings.json (settings/name-links; boot.js marks the
// root before the first frame). Off: every such name (the header's group
// and provider, a heading's provider, a row's model, a group card's
// provider, the group editor's) is plain words, with no underline, no
// pointer, no role, tabindex or title, and a click on it does what a
// click beside it does: a group's card opens the group, nothing opens a
// provider. On again brings them back at once, the headings drawn before
// too, and Off takes them away at once. Both engines, every language,
// wide and narrow. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: "Names open their settings",
  zh: "名称可点击跳转",
  "zh-TW": "名稱可點擊跳轉",
  ja: "名前のクリックで設定を開く",
  de: "Namen öffnen ihre Einstellungen",
};
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const prov = (id, name) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});
const who = [["relay", "Relay"], ["moon", "Moon Cloud"]];
const models = who.map(([id, name]) => ({ id: id + "/gpt-6-astra", name: "gpt-6-astra", provider: id, providerName: name, icon: "generic" }));
const fast = {
  id: "fast", name: "Fast lane", routing: "order", ready: true, members: models.map((m) => m.id), offers: [], shared: [],
  memberInfo: models.map((m) => ({ id: m.id, provider: m.provider, name: m.providerName, model: m.name, ready: true })),
};
const seat = { id: "relay", provider: "relay", name: "Relay", icon: "generic", kind: "provider", model: "gpt-6-astra", routing: "" };
const route = {
  id: 1, seq: 1, time: ago(1), agent: "codex", model: "gpt-6-astra", provider: "relay", done: true, status: 200, ms: 900, tokens: 1200,
  order: [seat], tries: [{ id: seat.id, model: "gpt-6-astra", start: ago(1), done: true, status: 200, ms: 900 }],
  group: { id: "fast", name: "Fast lane", routing: "order", members: fast.members },
};

// st: the saved settings, as the server keeps them (api.go's
// settings/name-links; settingsapi.Merge never changes it); log: what
// was posted to it
function serve(lang, st, log) {
  const settings = () => ({ lang, theme: "light", quotaLeft: true, searchVendors: [], searchAPIs: [], ...st });
  const bootPrefs = () => ({ lang, theme: "light", web: true, ...(st.noNameLinks ? { noNameLinks: true } : {}) });
  const providers = { providers: who.map(([id, name]) => prov(id, name)), presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const posted = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(bootPrefs())};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const { noNameLinks: _, ...rest } = posted();
        Object.assign(st, rest);
      }
      return json(settings());
    }
    if (url.pathname === "/api/settings/name-links") {
      const b = posted();
      log.push(b);
      st.noNameLinks = !b.on;
      return json(settings());
    }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, groups: [fast], pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
// names: every name on the page shown that can lead to its settings,
// with how it is drawn and the pointer of the words around it
const names = (page, v) => page.evaluate((v) => [...document.querySelectorAll(`#view-${v} [data-to]`)].filter((e) => e.getClientRects().length).map((e) => {
  const cs = getComputedStyle(e);
  return {
    text: e.textContent.trim(), open: e.classList.contains("rt-open"), role: e.getAttribute("role"), tab: e.getAttribute("tabindex"),
    title: e.getAttribute("title"), line: cs.textDecorationLine, cursor: cs.cursor, around: getComputedStyle(e.parentElement).cursor,
  };
}), v);
const plain = (list, where) => {
  assert.ok(list.length, `no names on ${where}`);
  for (const n of list) {
    // its pointer the words around it have (a group's card is pressed whole)
    assert.deepEqual({ ...n, text: "", around: n.cursor }, { text: "", open: false, role: null, tab: null, title: null, line: "none", cursor: n.around, around: n.cursor }, `${where}: ${n.text} is still a link`);
  }
};
const links = (list, where) => {
  assert.ok(list.length, `no names on ${where}`);
  for (const n of list) {
    assert.equal(n.open && n.role === "button" && n.tab === "0" && !!n.title && n.line === "underline" && n.cursor === "pointer", true, `${where}: ${n.text} isn't a link: ${JSON.stringify(n)}`);
  }
};
const showView = async (page, v) => {
  await page.evaluate((v) => window.show(v), v);
  await page.waitForFunction((v) => !document.querySelector("#view-" + v).hidden && view === v, v);
};
// the Routing page with its one request open, its heading names drawn
const onRouting = async (page) => {
  await showView(page, "routing");
  const req = page.locator(".rt-req").first();
  await req.waitFor({ timeout: boot });
  if (await req.getAttribute("aria-pressed") !== "true") await req.click();
  await page.locator(".rt-what [data-to]").first().waitFor({ timeout: boot });
  await page.locator(".rt-prov [data-to]").first().waitFor({ timeout: boot });
};
// nothing opens: no provider's editor, no group's, the page kept
const stays = async (page, v) => {
  await page.waitForTimeout(400);
  assert.equal(await page.evaluate(() => view), v, "the page changed");
  assert.equal(await page.evaluate(() => editing ?? null), null, "a provider's editor opened");
  assert.equal(await page.locator("#modal:not([hidden]) .editor").count(), 0, "a provider's sheet opened");
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Names open their settings Off leaves every name plain words, and On brings them back at once`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, label] of Object.entries(words)) for (const width of [420, 1100]) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], log = [], st = { noNameLinks: true };
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, st, log));

          // saved Off: plain from the first frame, on Routing
          await page.goto("http://magpie.test/?view=routing");
          await onRouting(page);
          assert.equal(await page.evaluate(() => document.documentElement.dataset.nameLinks), "off");
          plain(await names(page, "routing"), "Routing");
          await page.locator(".rt-what [data-to]", { hasText: "Fast lane" }).click();
          await stays(page, "routing");
          await page.locator(".rt-prov [data-to]").first().click();
          await stays(page, "routing");

          // on Routing groups: a card's provider and the group editor's
          await showView(page, "groups");
          const card = page.locator('.rt-group[data-id="fast"]');
          await card.waitFor({ timeout: boot });
          await card.locator(".mem .pv").first().waitFor();
          plain(await names(page, "groups"), "a group's card");
          // a click on the provider's name opens the group, as beside it
          await card.locator(".mem .pv").nth(1).click();
          await page.locator(".rt-gedit").waitFor();
          await stays(page, "groups");
          await page.locator(".rt-gedit .rt-mrow [data-to]").first().waitFor();
          plain(await names(page, "groups"), "the group's editor");
          if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `name-links-off-${engine}-${lang}-${width}.png`) });
          await page.locator(".rt-gedit .view-foot button", { hasText: await page.evaluate(() => t("Cancel")) }).click();
          await page.locator(".rt-gedit").waitFor({ state: "detached" });

          // Settings › General › Advanced: open while Off, On brings them back
          await showView(page, "settings");
          const pref = page.locator("#nameLinksRow");
          await pref.locator(".segs").waitFor({ timeout: boot });
          assert.equal(await page.locator("#generalMore").evaluate((d) => d.open), true, "Advanced open while the names are off");
          assert.equal((await pref.locator(".name").textContent()).trim(), label);
          assert.equal(await pref.locator(".desc, .sub, .hint").count(), 0, "a description line");
          assert.match(await pref.locator(".opt").nth(0).getAttribute("class"), /\bon\b/, "Off");
          await pref.locator(".opt").nth(1).click();
          await page.waitForFunction(() => !document.documentElement.dataset.nameLinks);
          assert.deepEqual(log, [{ on: true }]);
          assert.equal(st.noNameLinks, false);
          await showView(page, "groups");
          await card.locator(".mem .pv.rt-open").first().waitFor();
          links(await names(page, "groups"), "a group's card, On");
          await onRouting(page);
          links(await names(page, "routing"), "Routing, On");
          await page.locator(".rt-prov .rt-open").first().click();
          await page.waitForFunction(() => editing === "relay" && !document.querySelector("#view-providers").hidden);
          // shut once drawn, or a sheet still on its way opens after
          await page.locator("#modal .editor .ehead").waitFor({ timeout: boot });
          await page.evaluate(() => closeModal());
          await page.waitForFunction(() => document.querySelector("#modal").hidden, null, { timeout: boot });

          // Off again: plain at once, the headings drawn before too
          await showView(page, "settings");
          await pref.locator(".opt").nth(0).click();
          await page.waitForFunction(() => document.documentElement.dataset.nameLinks === "off");
          assert.deepEqual(log.at(-1), { on: false });
          await onRouting(page);
          plain(await names(page, "routing"), "Routing, Off again");
          await showView(page, "groups");
          plain(await names(page, "groups"), "a group's card, Off again");

          // and after a reload (boot.js), still Off
          await page.goto("http://magpie.test/?view=groups");
          await page.locator('.rt-group[data-id="fast"] .mem .pv').first().waitFor({ timeout: boot });
          plain(await names(page, "groups"), "a group's card after a reload");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth <= 1), true, "past the window");
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
