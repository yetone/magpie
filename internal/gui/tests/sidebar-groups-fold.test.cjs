// Run with Node's test runner and Playwright on the module path; see README.md.
// The sidebar's groups, My data, My models, Insights and Extend, fold under their
// headings as Plugins does (chen in #help, 12-06): the heading's word is a
// button (a click, Enter) saying whether its group is open (aria-expanded),
// with a chevron after the word only while folded, and the empty width
// beside the word folds nothing. The open page's row stays in its folded
// group. The folds are kept by magpie (nav/fold, faked here as
// settings.json is), so a fresh browser context opens folded from the
// first paint. With every group folded the headings are as far apart as
// each other. A narrow window's top strip and the tray panel keep every
// page; the reader's own order (no headings) shows every page, and the
// home order brings the headings back folded as they were, in the
// reader's language. `MAGPIE_ASSETS` points at older assets to see it
// fail; `BROWSER` and `LANGS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const entry = (name) => ({ spec: "/x/" + name, name, key: "plugin-" + name, title: name, reads: [], url: `/_magpie/plugin/${"a".repeat(32)}/${name}.html` });
// a plugin's own page (the Plugin pages group) and one in Usage's place (Insights)
const pages = [entry("alpha"), { ...entry("dash"), replaces: "usage" }];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const GROUPS = ["work", "models", "insights", "extend", "plugins"];
const words = {
  en: ["My data", "My models", "Insights", "Extend", "Plugin pages"],
  zh: ["我的数据", "我的模型", "观测", "扩展", "插件页面"],
  "zh-TW": ["我的資料", "我的模型", "觀測", "擴充", "外掛頁面"],
  ja: ["マイデータ", "マイモデル", "観測", "拡張", "プラグインのページ"],
  de: ["Meine Daten", "Meine Modelle", "Einblick", "Zusätze", "Erweiterungsseiten"],
  ko: ["내 데이터", "내 모델", "인사이트", "확장", "플러그인 페이지"],
};

// magpie's side: settings.json's folds, shared by every context
function server(lang, kept) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, ...(kept.folded.length ? { navFolded: kept.folded } : {}) })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/nav/fold") {
      const b = req.postDataJSON();
      kept.posts.push(b);
      kept.folded = b.folded ? [...new Set([...kept.folded, b.group])] : kept.folded.filter((g) => g !== b.group);
      return json({});
    }
    if (url.pathname === "/api/plugin-pages/fold") return route.fulfill({ status: 500, body: "the old route" });
    if (url.pathname === "/api/plugin-pages") return json(pages);
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname.startsWith("/api/") || url.pathname.startsWith("/_magpie/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function opened(browser, lang, kept, { width = 1200, layout = "", reducedMotion = "no-preference", at = "/" } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion });
  if (layout) await context.addInitScript((l) => { try { localStorage.setItem("magpie.navLayout", l); } catch {} }, layout);
  // whether a page of a folded group was ever drawn, from the first frame
  await context.addInitScript(() => {
    window.__drawnFolded = [];
    const look = () => {
      const nav = document.querySelector("#nav");
      const shut = (window.bootPrefs?.navFolded || []).filter((g) => g !== "plugins");
      if (nav && document.body?.classList.contains("side-nav")) for (const b of nav.querySelectorAll(":scope > button[data-gl]")) if (shut.includes(b.dataset.gl) && !b.classList.contains("on") && b.offsetParent && !window.__drawnFolded.includes(b.dataset.view)) window.__drawnFolded.push(b.dataset.view);
      if (performance.now() < 4000) requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, kept));
  await page.goto("http://magpie.test" + at);
  return { context, page, errors };
}

const head = (page, g) => page.locator(g === "plugins" ? "#nav .nav-gl[data-plugin-pages] > button.nav-gl-fold" : `#nav .nav-gl[data-gl="${g}"] > button.nav-gl-fold`);
// the pages each group shows, by heading, in the sidebar's order
const shown = (page) => page.evaluate(() => {
  // Agents, over every group, under "top"
  const out = { top: [] };
  let g = "top";
  for (const n of document.querySelector("#nav").children) {
    if (n.matches(".nav-gl")) out[g = n.dataset.gl || "plugins"] = [];
    else if (g && n.matches("button[data-view]") && n.offsetParent) out[g].push(n.dataset.view);
  }
  return out;
});
// shown, once two reads 400ms apart agree
const steady = async (page) => {
  let last = await shown(page);
  for (let i = 0; i < 40; i++) {
    await page.waitForTimeout(400);
    const now = await shown(page);
    if (JSON.stringify(now) === JSON.stringify(last)) return now;
    last = now;
  }
  return last;
};
// the pages the layout leaves out, with the folds or (open) without them
const away = (page, open) => page.evaluate((open) => {
  const root = document.documentElement, kept = root.dataset.navShut;
  if (open) delete root.dataset.navShut;
  const out = [...document.querySelectorAll("#nav > button[data-view]")].filter((r) => getComputedStyle(r).display === "none").map((r) => r.dataset.view);
  if (open && kept !== undefined) root.dataset.navShut = kept;
  return out;
}, open);
const settled = (page) => page.waitForFunction(() => [...document.querySelectorAll("#nav > button")].every((r) => !r.getAnimations().length));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the sidebar's My data, My models, Insights and Extend fold under their headings, kept by magpie`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const [width, layout] of [[1200, ""], [900, "side"]]) await t.test(`${lang} ${width}px`, async () => {
      const kept = { folded: [], posts: [] };
      let { context, page, errors } = await opened(browser, lang, kept, { width, layout });
      assert.ok(await page.evaluate(() => document.body.classList.contains("side-nav")), "the sidebar shows");
      for (const g of GROUPS) await head(page, g).waitFor();
      // open by default: each heading's word, nothing after it
      for (const [i, g] of GROUPS.entries()) {
        assert.equal((await head(page, g).innerText()).trim(), words[lang][i]);
        assert.equal(await head(page, g).getAttribute("aria-expanded"), "true");
        assert.equal(await head(page, g).locator(".nav-gl-chev").isVisible(), false, `no chevron while ${g} is open`);
      }
      // the sidebar's rows as they come to rest: a page shown once its
      // read answers (Plugins, under load) is in it
      const open = await steady(page);
      assert.ok(open.models.length >= 2 && open.insights.includes("plugin-dash") && open.plugins.includes("plugin-alpha"), JSON.stringify(open));

      // the empty width beside a heading's word folds nothing: only the
      // word and its chevron are the button
      const [line, word] = await Promise.all([page.locator('#nav .nav-gl[data-gl="models"]').boundingBox(), head(page, "models").boundingBox()]);
      assert.ok(word.width < line.width - 40, `the button is the word's width: ${JSON.stringify({ line, word })}`);
      await page.mouse.click(line.x + line.width - 6, word.y + word.height / 2);
      await page.waitForTimeout(300); // a fold would be under way by now
      assert.deepEqual(kept.posts, [], "a press beside the word");
      assert.deepEqual(await shown(page), open);

      // Models folded by a click on its word
      await head(page, "models").click();
      await page.waitForFunction(() => [...document.querySelectorAll('#nav > button[data-gl="models"]')].every((r) => !r.offsetParent));
      assert.deepEqual(kept.posts, [{ group: "models", folded: true }]);
      assert.equal(await head(page, "models").getAttribute("aria-expanded"), "false");
      const chev = head(page, "models").locator(".nav-gl-chev");
      await chev.waitFor({ state: "visible" });
      const [w, c] = await Promise.all([head(page, "models").locator("span").boundingBox(), chev.boundingBox()]);
      assert.ok(c.x >= w.x + w.width - 1 && c.x < w.x + w.width + 16, `the chevron comes right after ${words[lang][1]}`);
      assert.deepEqual((await shown(page)).work, open.work, "the other groups stay");

      // Insights from the keyboard, the page in Usage's place with it
      await head(page, "insights").focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="plugin-dash"]').offsetParent);
      assert.equal(await head(page, "insights").getAttribute("aria-expanded"), "false");
      assert.ok(await page.evaluate(() => document.activeElement?.closest(".nav-gl")?.dataset.gl === "insights"), "the focus stays on the heading");

      // every group folded: Agents, over the groups, stays with the open
      // page's row, and the folded headings are as far apart as each other
      // one at a time, as a reader does: a fold's end moves the headings
      // under it up, so a press sent while it ends lands on the row below
      for (const g of ["work", "extend", "plugins"]) {
        await head(page, g).click();
        await settled(page);
        assert.equal(await head(page, g).getAttribute("aria-expanded"), "false", g);
      }
      assert.deepEqual(await shown(page), { top: ["agents"], work: [], models: [], insights: [], extend: [], plugins: [] });
      assert.deepEqual(kept.folded.slice().sort(), GROUPS.slice().sort());
      const tops = await page.evaluate(() => ["models", "insights", "extend"].map((g) => document.querySelector(`#nav .nav-gl[data-gl="${g}"]`).getBoundingClientRect().top).concat(document.querySelector("#nav .nav-gl[data-plugin-pages]").getBoundingClientRect().top));
      const gaps = tops.slice(1).map((y, i) => y - tops[i]);
      assert.ok(Math.max(...gaps) - Math.min(...gaps) <= 0.5, `even: ${gaps}`);
      const hh = await page.locator('#nav .nav-gl[data-gl="insights"]').evaluate((e) => e.getBoundingClientRect().height);
      assert.ok(gaps[0] - hh <= 2, `nothing between folded headings: ${gaps[0]} for a ${hh} heading`);

      // a page opened in a folded group shows its own row there
      await page.evaluate(() => window.show("providers"));
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="providers"]').offsetParent);
      assert.deepEqual((await shown(page)).models, ["providers"]);
      assert.deepEqual((await shown(page)).work, []);
      await page.evaluate(() => window.show("agents"));
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="agents"]').offsetParent);
      assert.deepEqual(errors, []);
      await context.close();

      // a new version or another browser: nothing in the browser kept,
      // every group folded from the first paint, nothing posted
      const posts = kept.posts.length;
      ({ context, page, errors } = await opened(browser, lang, kept, { width, layout }));
      for (const g of GROUPS) await head(page, g).waitFor();
      await page.locator('#nav button[data-view="plugin-alpha"]').waitFor({ state: "attached" });
      await page.waitForTimeout(500);
      assert.deepEqual(await page.evaluate(() => window.__drawnFolded), [], "no folded group's page drawn");
      assert.deepEqual(await shown(page), { top: ["agents"], work: [], models: [], insights: [], extend: [], plugins: [] });
      for (const g of GROUPS) assert.equal(await head(page, g).getAttribute("aria-expanded"), "false", g);
      assert.equal(kept.posts.length, posts);

      // Models opened again
      await head(page, "models").click();
      await page.waitForFunction(() => [...document.querySelectorAll('#nav > button[data-gl="models"]:not([data-replaced])')].some((r) => r.offsetParent));
      await settled(page);
      assert.deepEqual((await shown(page)).models, open.models);
      assert.deepEqual(kept.posts.at(-1), { group: "models", folded: false });
      assert.equal(await head(page, "models").getAttribute("aria-expanded"), "true");
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a narrow window's top strip keeps the pages of folded groups", async () => {
      const kept = { folded: [...GROUPS], posts: [] };
      const { context, page, errors } = await opened(browser, "en", kept, { width: 820 });
      await page.locator('#nav button[data-view="plugin-alpha"]').waitFor({ state: "attached" });
      assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), false);
      assert.deepEqual(await away(page), await away(page, true));
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("the tray panel has no fold", async () => {
      const kept = { folded: [...GROUPS], posts: [] };
      const { context, page, errors } = await opened(browser, "en", kept, { width: 380, at: "/?mode=panel" });
      await page.waitForLoadState("load");
      await page.waitForTimeout(800);
      assert.equal(await page.locator("#nav .nav-gl-fold").count(), 0);
      assert.deepEqual(await away(page), await away(page, true));
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("the reader's own order shows every page; the home order folds again, in the reader's language", async () => {
      const kept = { folded: ["models"], posts: [] };
      const order = ["providers", "agents", "sessions", "library", "artifacts", "routing", "groups", "gateway", "usage", "masking", "plugins"];
      const { context, page, errors } = await opened(browser, "zh", kept);
      await head(page, "models").waitFor();
      await page.evaluate((o) => { localStorage.setItem("magpie.navOrder", JSON.stringify(o)); }, order);
      await page.reload();
      await page.waitForFunction(() => document.querySelector("#nav").classList.contains("nav-own"));
      assert.equal(await page.locator("#nav > .nav-gl[data-gl]").count(), 0, "the groups' names are away");
      assert.ok(await page.locator('#nav button[data-view="routing"]').isVisible(), "a folded group's page shows in the reader's order");
      // back to the home order
      await page.evaluate(() => { localStorage.removeItem("magpie.navOrder"); window.navArrange(); });
      await head(page, "models").waitFor();
      assert.equal((await head(page, "models").innerText()).trim(), "我的模型");
      assert.equal((await head(page, "work").innerText()).trim(), "我的数据");
      assert.equal(await head(page, "models").getAttribute("aria-expanded"), "false");
      assert.equal(await page.locator('#nav button[data-view="routing"]').isVisible(), false, "folded again");
      assert.ok(await page.locator('#nav button[data-view="sessions"]').isVisible());
      await head(page, "models").click();
      await page.locator('#nav button[data-view="routing"]').waitFor({ state: "visible" });
      assert.deepEqual(kept.posts, [{ group: "models", folded: false }]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    for (const reducedMotion of ["no-preference", "reduce"]) await t.test(`motion, ${reducedMotion}`, async () => {
      const kept = { folded: [], posts: [] };
      const { context, page } = await opened(browser, "en", kept, { reducedMotion });
      await head(page, "models").waitFor();
      for (const fold of [true, false]) {
        const motion = await page.evaluate(() => {
          document.querySelector('#nav .nav-gl[data-gl="models"] .nav-gl-fold').click();
          const as = [...document.querySelectorAll('#nav > button[data-gl="models"]')].flatMap((r) => r.getAnimations());
          return as.map((a) => ({ easing: a.effect.getTiming().easing, duration: a.effect.getTiming().duration, keys: a.effect.getKeyframes().map((k) => [String(k.opacity), k.transform]) }));
        });
        assert.ok(motion.length >= 2, (fold ? "fold" : "open") + ": each row moves");
        for (const m of motion) {
          assert.match(m.easing.replace(/\s/g, ""), /^cubic-bezier\(0?\.23,1,0?\.32,1\)$/);
          assert.ok(m.duration > 0 && m.duration < 250, `${m.duration}ms`);
          assert.deepEqual(m.keys.map((k) => k[0]), fold ? ["1", "0"] : ["0", "1"], "it fades");
          assert.equal(m.keys.some((k) => k[1] && k[1] !== "none"), reducedMotion !== "reduce", reducedMotion === "reduce" ? "no movement" : "it moves");
        }
        await settled(page);
      }
      await context.close();
    });
  });
}
