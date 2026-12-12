// Run with Node's test runner and Playwright on the module path; see README.md.
// The group gallery's head (pdzebkbd0701 on Discord: 最热, 最受好评 and a
// way to put one's own up): Sort is a menu of Most used, Most popular,
// Most liked and Newest, each asking the gallery for its order
// (groups/community's sort) and named on the button once picked; Share…
// lists the user's own groups, the pinned first, not one magpie found nor
// one hidden, a
// shared one saying so, and a pick opens that group's share sheet, whose
// Share asks the gallery again. With none of one's own there is no
// Share…. At 420 and 1100 wide, nothing goes off the window. In every
// language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/x", name: "Ex", providerName: "A", icon: "generic" },
  { id: "b/z", name: "Zed", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const group = (id, name, more) => ({ id, name, members: ["a/x", "b/z"], ready: true, memberInfo: info(["a/x", "b/z"]), ...more });
const card = (id, title) => ({ id, url: `https://usemagpie.ai/g/${id}`, title, author: "ann", version: 1, members: ["a/x"], routing: "order", likes: 0, here: 1 });
const ORDER = { top: ["Busy", "Fresh"], hot: ["Fresh", "Busy"], liked: ["Busy", "Fresh"], new: ["Fresh", "Busy"] };

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function serve(lang, own, asked) {
  let list = own ? [group("mine", "Mine"), group("other", "Other", { pinned: true }), group("auto-x", "x", { auto: true }), group("tucked", "Tucked", { hidden: true })] : [group("auto-x", "x", { auto: true })];
  let links = own ? { other: { id: "abc", url: "https://usemagpie.ai/g/abc", version: 1, title: "Other", public: true } } : {};
  const groups = () => ({ models, pools: [], deciders: [], found: true, groups: list, links, from: {} });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/community") {
      const b = body();
      asked.push(["community", b]);
      return json({ groups: ORDER[b.sort].map((t) => card(t.toLowerCase(), t)), more: false });
    }
    if (url.pathname === "/api/groups/publish") {
      const b = body();
      asked.push(["publish", b]);
      links = { ...links, [b.id]: { ...b.meta, id: "def", url: "https://usemagpie.ai/g/def", version: 1 } };
      return json({ ...groups(), published: links[b.id] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width, own) {
  const errors = [], asked = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-sort-share-${width}${own ? "" : "-none"}-${engine}-${lang}.png`) }).catch(() => {});
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
  page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
  await page.route("**/*", serve(lang, own, asked));
  await page.goto("http://magpie.test/?view=gallery");
  return { page, view: page.locator("#view-gallery"), errors, asked };
}

// what of the gallery's page or a menu over it is off the window
const sideways = (page) => page.evaluate(() => {
  const w = document.documentElement.clientWidth, over = [];
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  for (const e of document.querySelectorAll("#view-gallery .rt-gal-head *, .proto-menu, .proto-menu *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className?.baseVal ?? e.className ?? e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});
// what of the gallery's head is covered or clipped: each control's middle
// is itself there, and the first card starts under the head
const covered = (page) => page.evaluate(() => {
  const head = document.querySelector("#view-gallery .rt-gal-head"), out = [];
  for (const e of head.querySelectorAll(":scope > button, :scope > input")) {
    if (e.hidden) continue;
    const r = e.getBoundingClientRect();
    const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    if (!at || !(e === at || e.contains(at))) out.push(e.className + " under " + (at?.className || "nothing"));
  }
  const card = document.querySelector("#view-gallery .rt-gal-card");
  if (card && card.getBoundingClientRect().top < head.getBoundingClientRect().bottom) out.push("the first card over the head");
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of [420, 1100]) {
      test(`${engine} ${lang} ${width}: the gallery's Sort menu asks for each order; Share… opens one's own group's sheet`, async (t) => {
        I18N ||= strings().I18N;
        const w = (k, v) => tr(lang, k, v);
        const { page, view, errors, asked } = await open(t, engine, lang, width, true);
        const head = view.locator(".rt-gal-head");
        const sort = head.locator(".mk-sort");
        await view.locator(".rt-gal-card[data-id=busy]").waitFor();
        assert.equal((await sort.textContent()).trim(), w("Most used"));
        assert.equal(await sort.getAttribute("aria-label"), w("Sort") + ": " + w("Most used"));
        assert.equal(asked.filter(([a]) => a === "community").at(-1)[1].sort, "top");
        const firstCard = () => view.locator(".rt-gal-card").first().getAttribute("data-id");
        assert.equal(await firstCard(), "busy");
        assert.deepEqual(await sideways(page), [], "the gallery's head off the window");
        assert.deepEqual(await covered(page), [], "the gallery's head covered");
        assert(await view.locator(".rt-gal-head .rt-gal-q").isVisible());

        const menu = page.locator(".proto-menu.pm-sortmenu");
        for (const [v, name] of [["hot", "Most popular"], ["liked", "Most liked"], ["new", "Newest"], ["top", "Most used"]]) {
          await sort.click();
          await menu.waitFor();
          assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Most used", "Most popular", "Most liked", "Newest"].map((k) => w(k)));
          assert.deepEqual(await sideways(page), [], "the Sort menu off the window");
          await menu.locator(".pm-item", { hasText: w(name) }).click();
          await menu.waitFor({ state: "detached" });
          await page.waitForFunction((id) => document.querySelector("#view-gallery .rt-gal-card")?.dataset.id === id, ORDER[v][0].toLowerCase());
          assert.equal(asked.filter(([a]) => a === "community").at(-1)[1].sort, v);
          assert.equal((await sort.textContent()).trim(), w(name));
        }
        // the one on is ticked
        await sort.click();
        assert.equal((await menu.locator('.pm-item[aria-checked="true"] .pm-name').textContent()), w("Most used"));
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });

        // Share…: the user's own groups, the shared one saying so
        const share = head.locator(".rt-gal-share");
        assert.equal((await share.textContent()).trim(), w("Share…"));
        await share.click();
        const smenu = page.locator(".proto-menu.rt-sharemenu");
        await smenu.waitFor();
        assert.deepEqual(await smenu.locator(".pm-item .pm-name").allTextContents(), ["Other", "Mine"], "the pinned one not first, as on the Routing page");
        assert.deepEqual(await smenu.locator(".pm-item .pm-note").allTextContents(), [w("Shared"), ""]);
        assert.deepEqual(await sideways(page), [], "the Share menu off the window");
        await smenu.locator(".pm-item", { hasText: "Mine" }).click();
        const sheet = page.locator("#modal .rt-gshare");
        await sheet.waitFor();
        assert.equal((await sheet.locator(".ehead b").textContent()).trim(), w("Share {name}", { name: "Mine" }));
        // shared from here: the gallery is asked again, in its order
        const before = asked.filter(([a]) => a === "community").length;
        await sheet.locator(".rt-gshare-go").click();
        await sheet.locator(".rt-gshare-link code", { hasText: "https://usemagpie.ai/g/def" }).waitFor();
        assert.deepEqual(asked.filter(([a]) => a === "publish").map(([, b]) => b.id), ["mine"]);
        for (let i = 0; i < 50 && asked.filter(([a]) => a === "community").length <= before; i++) await page.waitForTimeout(100);
        assert(asked.filter(([a]) => a === "community").length > before, "the gallery not asked again after sharing");
        assert.equal(asked.filter(([a]) => a === "community").at(-1)[1].sort, "top");
        assert.deepEqual(errors, []);
      });
    }
    test(`${engine} ${lang}: no Share… in the gallery without a group of one's own`, async (t) => {
      I18N ||= strings().I18N;
      const { view, errors } = await open(t, engine, lang, 420, false);
      await view.locator(".rt-gal-card[data-id=busy]").waitFor();
      await view.locator(".rt-gal-head .mk-sort").waitFor();
      assert.equal(await view.locator(".rt-gal-head .rt-gal-share").isVisible(), false);
      assert.deepEqual(errors, []);
    });
  }
}
