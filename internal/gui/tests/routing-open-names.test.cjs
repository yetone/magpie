// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli Core H on Discord: the Routing page names a group, a provider and
// a model, and none of them led to its settings. Each name now opens
// them: the header's group its editor, the header's and a heading's
// provider its editor on Providers, a provider's own row's model that
// editor with the model's chip lit. The editor itself is never lit: it
// opens as Providers opens it, not tinted green and then fading (enocxzlw
// on X, Windows 11: the DeepSeek sheet flashed). The chip is moved into sight only
// because the reader's click asked (scrollOnPurpose): a click the page
// makes itself lights it where it is. A heading's Switch off asks how long
// (provider-offfor.test.cjs). Both engines, every language, wide and
// narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
// the model asked for last among thirty, so its chip is far down the list
const models = [...Array.from({ length: 30 }, (_, i) => ({ id: "m-" + String(i).padStart(2, "0"), name: "", on: true })), { id: "gpt-6-astra", name: "", on: true }];
const prov = (id, name, more) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "", ...more,
});
// providers above Relay, so its editor opens below the window's fold
const providerList = [...Array.from({ length: 24 }, (_, i) => prov("p" + i, "Filler " + i)), prov("relay", "Relay", { models })];
const seat = { id: "relay", provider: "relay", name: "Relay", icon: "generic", kind: "provider", model: "gpt-6-astra", routing: "" };
const fast = { id: "fast", name: "Fast lane", routing: "", members: ["relay/gpt-6-astra"], ready: true, memberInfo: [{ id: "relay/gpt-6-astra", ready: true }], offers: [], shared: [] };

function serve(lang, scene, posts) {
  const route = {
    id: 1, seq: 1, time: ago(1), agent: "codex", model: "gpt-6-astra", provider: "relay", done: true, status: 200, ms: 900, tokens: 1200,
    order: [seat], tries: [{ id: seat.id, model: "gpt-6-astra", start: ago(1), done: true, status: 200, ms: 900 }],
    ...(scene === "group" ? { group: { id: "fast", name: "Fast lane", routing: "", members: ["relay/gpt-6-astra"] } } : {}),
  };
  const providers = { providers: providerList, presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [{ id: "relay/gpt-6-astra", name: "gpt-6-astra", providerName: "Relay", icon: "generic" }], groups: [fast], pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/") && request.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/".length), body: request.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

async function open(engine, lang, scene, width, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const posts = [];
  // every sheet lit, from the first frame: the modal, its editor, a body,
// a group's editor
  await page.addInitScript(() => {
    window.litSheets = [];
    new MutationObserver((ms) => {
      for (const m of ms) {
        const n = m.target;
        if (n.nodeType === 1 && /\b(find-lit|flash)\b/.test(n.className) && n.matches("#modal, #modal .editor, #modal .ebody, #modal .modal-card, #modal > *, .rt-gedit"))
          window.litSheets.push((n.id ? "#" + n.id : "") + "." + [...n.classList].join("."));
      }
    }).observe(document, { subtree: true, attributes: true, attributeFilter: ["class"] });
  });
  await page.route("**/*", serve(lang, scene, posts));
  await page.goto("http://magpie.test/?view=routing");
  const req = page.locator(".rt-req").first();
  await req.waitFor();
  if (await req.getAttribute("aria-pressed") !== "true") await req.click();
  return { page, errors, posts };
}

const tr = (page, lang, k, vars = {}) => page.evaluate(([l, k, vars]) => t(k, vars), [lang, k, vars]);
// whether el is in sight: inside the window and every box that clips it
const inSight = (page, sel) => page.evaluate((sel) => {
  const e = document.querySelector(sel);
  if (!e) return null;
  const r = e.getBoundingClientRect();
  if (!r.height || r.top < 0 || r.bottom > innerHeight) return false;
  for (let p = e.parentElement; p; p = p.parentElement) {
    if (!/(auto|scroll|hidden)/.test(getComputedStyle(p).overflowY)) continue;
    const b = p.getBoundingClientRect();
    if (r.top < b.top - 1 || r.bottom > b.bottom + 1) return false;
  }
  return true;
}, sel);
// what every box on the page is scrolled by
const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.className + ":" + e.scrollTop)].join());
const lit = (page, sel) => page.waitForFunction((sel) => document.querySelector(sel)?.classList.contains("find-lit"), sel);
// the editor open and left as it is: its chip search (two looks 100ms
// apart, as openNamed has it) done, and nothing of the sheet lit. The wait
// can only miss a light that comes late, never see one that didn't come.
const unlit = async (page) => {
  await page.locator("#modal .editor .ehead").waitFor();
  await page.waitForTimeout(700);
  assert.deepEqual(await page.evaluate(() => window.litSheets), [], "the provider's sheet was lit");
  assert.equal(await page.locator("#modal .find-lit, #modal .flash").count(), 0);
};
// the editor closed, its lit marks gone, and back on Routing
const shut = async (page) => {
  await page.evaluate(() => { closeModal(); document.querySelectorAll(".find-lit").forEach((n) => n.classList.remove("find-lit")); });
  await page.waitForFunction(() => document.querySelector("#modal").hidden);
  await page.evaluate(() => window.show("routing"));
  await page.waitForFunction(() => !document.querySelector("#view-routing").hidden);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a provider's name opens its editor, in sight as the click asked`, async (t) => {
        const { page, errors } = await open(engine, lang, "provider", width, t);
        const named = page.locator(".rt-what b.rt-open");
        await named.waitFor();
        assert.equal(await named.getAttribute("title"), await tr(page, lang, "Open {name} in Providers", { name: "Relay" }));
        assert.equal(await named.getAttribute("role"), "button");
        await named.click();
        await page.waitForFunction(() => !document.querySelector("#view-providers").hidden && editing === "relay");
        // ARTIFACT_DIR: the sheet as it opens, at its light if one comes
        // (600ms at most), in both themes
        if (process.env.ARTIFACT_DIR && lang === "en" && width === 1100) {
          await page.locator("#modal .editor .ehead").waitFor();
          await page.waitForFunction(() => window.litSheets.length, null, { timeout: 600 }).catch(() => {});
          for (const theme of ["light", "dark"]) {
            await page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `routing-open-provider-${engine}-${theme}.png`) });
          }
          await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });
        }
        await unlit(page);
        assert.equal((await page.locator("#modal .editor .ehead b").first().textContent()).trim(), "Relay");
        assert.equal(await inSight(page, "#modal .editor .ehead"), true, "the editor is out of sight");

        // a heading's name the same, from the keyboard too
        await shut(page);
        const head = page.locator(".rt-prov b.rt-open").first();
        await head.waitFor();
        assert.equal((await head.textContent()).trim(), "Relay");
        await head.focus();
        await page.keyboard.press("Enter");
        await page.waitForFunction(() => editing === "relay" && !document.querySelector("#modal").hidden);
        await unlit(page);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a model's name opens its provider's editor at its chip`, async (t) => {
        const { page, errors } = await open(engine, lang, "provider", width, t);
        const model = page.locator(".rt-act .nm b.rt-open", { hasText: "gpt-6-astra" }).first();
        await model.waitFor();
        assert.equal(await model.getAttribute("title"), await tr(page, lang, "Show {model} in {name}'s models", { model: "gpt-6-astra", name: "Relay" }));
        const chip = '#modal .editor .mchip[data-model="gpt-6-astra"]';
        // a click the page makes itself: lit where it is, nothing scrolled to it
        const before = await scrolls(page);
        await model.evaluate((b) => b.click());
        await lit(page, chip);
        await page.waitForTimeout(300);
        assert.equal(await scrolls(page), before, "an unasked click scrolled");
        // the reader's click: in sight
        await shut(page);
        await model.click();
        await lit(page, chip);
        assert.equal(await inSight(page, chip), true, "the chip asked for is out of sight");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a group's name opens its editor`, async (t) => {
        const { page, errors } = await open(engine, lang, "group", width, t);
        const named = page.locator(".rt-what b.rt-open");
        await named.waitFor();
        assert.equal((await named.textContent()).trim(), "Fast lane");
        assert.equal(await named.getAttribute("title"), await tr(page, lang, "Edit routing group {name}", { name: "Fast lane" }));
        await named.click();
        await page.locator("#view-groups .rt-gedit").waitFor();
        assert.equal(await page.locator("#view-groups").isVisible(), true);
        assert.equal(await page.locator("#view-groups .rt-gedit input").first().inputValue(), "Fast lane");
        // opened as Groups opens it: the editor itself never lit green
        await page.waitForTimeout(300);
        assert.deepEqual(await page.evaluate(() => window.litSheets), [], "the group's editor was lit");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: a heading's Switch off asks how long`, async (t) => {
        const { page, errors, posts } = await open(engine, lang, "provider", width, t);
        const head = page.locator(".rt-prov", { has: page.locator("b.rt-open") }).first();
        await head.waitFor();
        await head.hover();
        const off = head.locator(".rt-off");
        assert.equal((await off.textContent()).trim(), await tr(page, lang, "Switch off"));
        // what is posted to a provider (the page posts other things of its own)
        const sent = () => posts.filter((p) => p.action.startsWith("provider/"));
        await off.click();
        const menu = page.locator(".proto-menu.off-for");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), await tr(page, lang, "Stop using this provider"));
        const box = await menu.boundingBox();
        assert(box.x >= 0 && box.x + box.width <= width && box.y >= 0 && box.y + box.height <= 700, JSON.stringify(box));
        assert.deepEqual(sent(), [], "posted before a pick");
        await menu.locator(".pm-item").nth(1).click();
        for (let i = 0; i < 50 && !sent().length; i++) await page.waitForTimeout(50);
        assert.deepEqual(sent(), [{ action: "provider/off", body: { id: "relay", hours: 1 } }]);
        assert.deepEqual(errors, []);
      });
    }
  }
}
