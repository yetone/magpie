// Run with Node's test runner and Playwright on the module path; see README.md.
// Users found magpie too much to take in at first. What the user does with
// magpie (usefor.js, usefor.go): a new user is asked once, in a sheet of
// picks, and the window keeps the pages their picks need; the rest wait
// under "More features", each a click from coming back: at the sidebar's
// foot, behind the dots at the end of the header's tabs (which had no way
// back: chaine_ye and tongxiaotuo on X), in a phone's More. A user
// from before is offered it on the Agents page, with what they use ticked,
// and nothing changes until they answer. Settings › General says the picks
// and changes them. A page in use when the user picks goes where the
// picks say; one left out that comes into use later comes back by
// itself, said once, and one whose built-in is turned on comes back with
// it. The panel's tabs follow the picks too. Both engines, a wide and a
// narrow window, every language. No backend: the API is faked here, the
// server's choice of pages with it. ARTIFACT_DIR keeps the way back's
// screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];

// usefor.go's pages by pick, and those every pick has
const PAGES = { own: ["sessions", "library", "artifacts"], sub: [], pool: ["usage"], route: ["routing", "groups"], usage: ["usage"], mask: ["masking"], share: ["gateway"] };
const SOME = Object.values(PAGES).flat();
const hiddenOf = (w) => {
  if (!w.chosen || w.goals.includes("all")) return [];
  const want = new Set([...w.goals.flatMap((g) => PAGES[g] || []), ...w.shown]);
  return [...new Set(SOME)].filter((v) => !want.has(v) && !w.back.includes(v));
};

// world: what the fake server knows, changed by the page's writes
const newWorld = (x = {}) => ({ chosen: false, goals: [], shown: [], hintOff: false, back: [], served: 0, wired: false, builtins: [], ...x });
// builtins.go's rows of the built-ins these tests switch
const feature = (id, name, on, x) => ({ id, name, sub: "", on, chosen: on, source: "user", state: on ? "active" : "off", inUse: 0, ...x });
const SWITCHES = (on) => [
  feature("sessions", "Sessions", on, { page: "sessions", pages: ["sessions"] }),
  feature("routing", "Routing", on, { page: "routing", pages: ["routing", "groups"] }),
  feature("groups", "Routing groups", on, { opens: "groups", pages: ["routing", "groups"] }),
  feature("gateway", "Gateway page", on, { page: "gateway", pages: ["gateway"] }),
];

function server(lang, w, posts, { ask = true } = {}) {
  const settings = () => ({
    lang, theme: w.theme || "light", web: w.web, version: "0.1.400", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [],
    useFor: w.goals, useForChosen: w.chosen || undefined, useForShown: w.shown, useForHintOff: w.hintOff || undefined,
    useForHidden: hiddenOf(w), useForBack: w.back, builtins: w.builtins,
  });
  const raw = () => ({ lang, theme: w.theme || "light", useFor: w.goals, useForChosen: w.chosen || undefined, useForShown: w.shown, useForHintOff: w.hintOff || undefined });
  const agents = () => [{ id: "codex", name: "Codex", icon: "generic", path: "/fixture/codex", wired: w.wired, fields: [{ key: "model", label: "model", value: "", options: [{ value: "gpt-5.4", label: "GPT-5.4" }] }] }];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (d) => route.fulfill({ json: d });
    if (url.pathname === "/boot.js") {
      const boot = { lang, theme: w.theme || "light", web: !!w.web, gateway: !!w.gateway, featuresOff: w.builtins.filter((f) => !f.on).map((f) => f.id), useForHidden: hiddenOf(w), useForBack: w.back, ...(ask ? { useForAsk: !w.chosen && !w.hintOff } : {}) };
      return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(boot)};` });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (req.method() === "POST" && url.pathname.startsWith("/api/usefor")) posts.push([url.pathname, req.postDataJSON()]);
    if (url.pathname === "/api/usefor") {
      w.goals = req.postDataJSON().goals;
      w.chosen = true;
      w.hintOff = true;
      w.shown = [];
      // what is in use now and the picks leave out stays out (UseForLeft)
      w.back = [];
      return json(settings());
    }
    if (url.pathname === "/api/usefor/show" && w.refuse) return route.fulfill({ status: 500, body: w.refuse });
    if (url.pathname === "/api/plugins/builtin" && req.method() === "POST") {
      const { id, on } = req.postDataJSON(), f = w.builtins.find((x) => x.id === id);
      Object.assign(f, { on, chosen: on, state: on ? "active" : "off" });
      if (on && w.chosen) w.shown = [...new Set([...w.shown, ...f.pages])]; // ShowBuiltinPages
      return json(w.builtins);
    }
    if (url.pathname === "/api/plugins/builtin") return json(w.builtins);
    if (url.pathname === "/api/usefor/show") {
      w.shown = [...new Set([...w.shown, ...req.postDataJSON().pages])];
      w.back = w.back.filter((v) => !w.shown.includes(v));
      return json(settings());
    }
    if (url.pathname === "/api/usefor/hint") {
      w.hintOff = true;
      return json(settings());
    }
    if (url.pathname === "/api/state") return json({ agents: agents(), profiles: [], served: w.served, gatewayMode: w.web ? !!w.gateway : undefined, settings: raw() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [], templates: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugin-pages") return json(Array.from({ length: w.pages || 0 }, (_, i) => ({ spec: "/x/p" + i, name: "p" + i, key: "plugin-p" + i, title: ["Agent Office", "Quota Board", "Prompt Shelf", "Team Notes", "Model Diary", "Night Watch"][i % 6], reads: [], url: "/_magpie/plugin/" + "a".repeat(32) + "/index.html" })));
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/") || url.pathname.startsWith("/_magpie/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function opened(browser, lang, w, { width = 1200, at = "/", ask, hid = [] } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
  await context.addInitScript((hid) => { try { localStorage.removeItem("magpie.navLayout"); if (hid.length && !localStorage.getItem("magpie.navHidden")) localStorage.setItem("magpie.navHidden", JSON.stringify(hid)); } catch {} }, hid);
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, w, posts, { ask }));
  await page.goto("http://magpie.test" + at);
  return { context, page, errors, posts };
}

// the built-in pages the sidebar shows
const inNav = (page) => page.evaluate(() => [...document.querySelectorAll("#nav > button[data-view]")].filter((b) => !b.hidden && getComputedStyle(b).display !== "none" && !b.dataset.view.startsWith("plugin-")).map((b) => b.dataset.view));
const ALL = ["agents", "sessions", "library", "artifacts", "providers", "routing", "groups", "gateway", "usage", "masking", "plugins"];
// the dots at the end of the header's tabs, their menu, and whether the
// tabs and the dots fit the window
const menuViews = (page) => page.locator(".uf-menu .pm-item").evaluateAll((rs) => rs.map((r) => r.dataset.view || r.querySelector(".pm-name").textContent));
const openDots = async (page) => {
  await page.locator("#nav > .uf-strip").click();
  await page.locator(".uf-menu").waitFor({ state: "visible" });
};
const strip = (page) => page.evaluate(() => {
  const nav = document.querySelector("#nav"), dots = nav.querySelector(":scope > .uf-strip");
  const n = nav.getBoundingClientRect(), d = dots?.getBoundingClientRect(), a = document.querySelector(".actions").getBoundingClientRect();
  const tabs = [...nav.querySelectorAll(":scope > button[data-view]")].filter((b) => b.offsetParent);
  const at = d && document.elementFromPoint(d.left + d.width / 2, d.top + d.height / 2);
  return {
    top: document.querySelector(".top").className, last: nav.lastElementChild === dots, tabs: tabs.length,
    inside: !!d && d.left >= n.left - 1 && d.right <= n.right + 1 && d.right <= a.left + 1 && d.right <= innerWidth, hit: !!at && dots.contains(at),
    size: d && [d.width, d.height], cut: nav.scrollWidth - nav.clientWidth,
    over: tabs.filter((b) => b.scrollWidth > b.clientWidth + 1).map((b) => b.dataset.view),
    past: d && dots.closest(".packed") ? n.right - d.right : 0,
    page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  };
});
const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.mouse.move(2, 500);
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};
// what the sheet says to someone who has magpie already: what the ticks
// change, and what each button does (enzyme_dev on X couldn't tell)
const SHOWS = {
  en: ["Choose which pages to show", "What you tick keeps its pages in view; the rest move under “More features”. This only changes what shows: it turns nothing on or off.", "Show every page", "Done"],
  zh: ["选择显示哪些页面", "勾上的，页面一直显示；没勾的，收进「更多功能」。这里只管显示，不会开启或关闭任何功能。", "显示全部页面", "完成"],
};
const sheetSays = (page) => page.locator(".uf-sheet").evaluate((e) => [e.querySelector(".ehead b"), e.querySelector(".uf-sub"), ...e.querySelectorAll(".bar button")].map((x) => x.textContent));
const goalsOn = (page) => page.locator(".uf-goal.on").evaluateAll((bs) => bs.map((b) => b.dataset.goal));

// The sheet borrows .editor's framed dialog, so its body must stay one
// column rather than inherit .editor's 2-column form grid (which put
// .uf-sub beside .uf-base and stacked every card into a narrow left strip),
// fill the dialog's full width, put the 6 paired goals in 2 equal columns
// on desktop (1 column when narrow), and keep every card and button inside.
async function checkSheetLayout(page, { cols = 2 } = {}) {
  const m = await page.evaluate(() => {
    const dlg = document.querySelector("#modal .dialog");
    const sheet = document.querySelector(".uf-sheet");
    const body = sheet.querySelector(":scope > .ebody");
    const sub = sheet.querySelector(".uf-sub");
    const base = sheet.querySelector(".uf-base");
    const goals = sheet.querySelector(".uf-goals");
    const cards = [...sheet.querySelectorAll(".uf-goal")];
    const bar = sheet.querySelector(":scope > .bar");
    const rect = (e) => {
      const r = e.getBoundingClientRect();
      return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height };
    };
    const over = [...sheet.querySelectorAll(".uf-goal, .bar button")].filter((e) => e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().right > sheet.getBoundingClientRect().right + 1).map((e) => e.textContent);
    const pad = getComputedStyle(body);
    const innerW = body.clientWidth - parseFloat(pad.paddingLeft) - parseFloat(pad.paddingRight);
    return {
      dlg: rect(dlg),
      sheet: rect(sheet),
      bodyOverflowX: body.scrollWidth - body.clientWidth,
      innerW,
      sub: rect(sub),
      base: rect(base),
      goals: rect(goals),
      bar: rect(bar),
      cards: cards.map((c) => ({ id: c.dataset.goal, ...rect(c) })),
      over,
    };
  });
  assert.deepEqual(m.over, [], "no card or footer button overflows");
  assert.ok(m.bodyOverflowX <= 1, `sheet body overflows horizontally by ${m.bodyOverflowX}px`);
  assert.ok(Math.abs(m.sheet.width - m.dlg.width) <= 1, `sheet width ${m.sheet.width} fills dialog ${m.dlg.width}`);
  assert.ok(Math.abs(m.bar.right - m.dlg.right) <= 1, `bar right ${m.bar.right} meets dialog right ${m.dlg.right}`);
  // .uf-sub, .uf-base and .uf-goals stack vertically at full body width
  assert.ok(m.sub.width >= m.innerW - 2, `sub width ${m.sub.width} spans body ${m.innerW}`);
  assert.ok(m.base.width >= m.innerW - 2, `base width ${m.base.width} spans body ${m.innerW}`);
  assert.ok(m.goals.width >= m.innerW - 2, `goals width ${m.goals.width} spans body ${m.innerW}`);
  assert.ok(m.sub.bottom <= m.base.top + 1, `sub (${m.sub.bottom}) sits above base (${m.base.top})`);
  assert.ok(m.base.bottom <= m.goals.top + 1, `base (${m.base.bottom}) sits above goals (${m.goals.top})`);
  // Featured first card spans full width; the 6 paired goals form cols columns
  const [own, ...rest] = m.cards;
  assert.equal(own.id, "own");
  assert.ok(own.width >= m.goals.width - 2, `own card ${own.width} spans goals ${m.goals.width}`);
  if (cols === 2) {
    assert.equal(rest.length, 6);
    for (let i = 0; i < rest.length; i += 2) {
      const a = rest[i], b = rest[i + 1];
      assert.ok(Math.abs(a.top - b.top) <= 1, `pair ${a.id}/${b.id} shares a row (${a.top} vs ${b.top})`);
      assert.ok(Math.abs(a.height - b.height) <= 1, `pair ${a.id}/${b.id} shares height (${a.height} vs ${b.height})`);
      assert.ok(Math.abs(a.width - b.width) <= 2, `pair ${a.id}/${b.id} shares width (${a.width} vs ${b.width})`);
      assert.ok(b.left > a.right, `pair ${a.id}/${b.id} sits side by side`);
      assert.ok(Math.abs(b.right - m.goals.right) <= 2, `${b.id} right ${b.right} meets grid right ${m.goals.right}`);
    }
  } else {
    for (let i = 0; i < rest.length; i++) {
      assert.ok(rest[i].width >= m.goals.width - 2, `${rest[i].id} width ${rest[i].width} spans narrow grid ${m.goals.width}`);
      if (i > 0) assert.ok(rest[i - 1].bottom <= rest[i].top + 1, `${rest[i - 1].id} sits above ${rest[i].id}`);
    }
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a new user picks what they use magpie for, and the sidebar keeps those pages`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    // one pick is enough for a short sidebar (JNDliuliuM on X, who wants
    // routing and the gateway only): its own pages beside the three
    // everyone has, and a word on what it is for, no longer than a line or two
    await t.test("one pick leaves a short sidebar", async () => {
      const w = newWorld();
      const { context, page, errors, posts } = await opened(browser, "zh", w);
      await page.locator(".uf-sheet").waitFor();
      for (const [title, say] of await page.locator(".uf-goal").evaluateAll((gs) => gs.map((g) => [g.querySelector("b").textContent, g.querySelector("b").nextElementSibling.textContent]))) {
        assert.ok(say && say !== title && [...say].length <= 40, `${title}: ${say}`);
      }
      for (const g of ["own", "sub", "pool", "route"]) await page.locator(`.uf-goal[data-goal="${g}"]`).click();
      await page.locator(".uf-sheet .bar .primary").click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      assert.deepEqual(posts, [["/api/usefor", { goals: ["route"] }]]);
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="usage"]').offsetParent);
      assert.deepEqual(await inNav(page), ["agents", "providers", "routing", "groups", "plugins"]);
      assert.equal(await page.locator(".uf-more-h em").innerText(), "6");
      assert.deepEqual(errors, []);
      await context.close();
    });

    for (const lang of langs) await t.test(lang, async () => {
      const w = newWorld();
      const { context, page, errors, posts } = await opened(browser, lang, w);
      await page.locator(".uf-sheet").waitFor();
      // asked in the reader's language, a subscription, one's data and a
      // pool of accounts ticked to start from
      const title = await page.locator(".uf-sheet .ehead b").innerText();
      if (lang === "en") assert.equal(title, "What do you want to do with magpie?");
      else assert.notEqual(title, "What do you want to do with magpie?", "said in " + lang);
      if (lang === "zh") {
        assert.equal(title, "你想用 magpie 做什么？");
        assert.equal(await page.locator('.uf-goal[data-goal="own"] b').innerText(), "数据归你，不绑定 agent");
      }
      // the line and the buttons, to someone new
      if (SHOWS[lang]) assert.deepEqual((await sheetSays(page)).slice(1), [SHOWS[lang][1], ...{ en: ["Show everything, I'll look around", "Start using magpie"], zh: ["全部显示，我自己看看", "开始使用"] }[lang]]);
      assert.deepEqual(await goalsOn(page), ["own", "sub", "pool"]);
      assert.equal(await page.locator(".uf-goal").count(), 7);
      // nothing has changed while it asks
      assert.deepEqual(await inNav(page), ALL);
      await checkSheetLayout(page, { cols: 2 });

      // pool off, masking on, then started
      await page.locator('.uf-goal[data-goal="pool"]').click();
      await page.locator('.uf-goal[data-goal="mask"]').click();
      assert.equal(await page.locator('.uf-goal[data-goal="mask"]').getAttribute("aria-pressed"), "true");
      await page.locator(".uf-sheet .bar .primary").click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      assert.deepEqual(posts, [["/api/usefor", { goals: ["own", "sub", "mask"] }]]);
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="routing"]').offsetParent);
      assert.deepEqual(await inNav(page), ["agents", "sessions", "library", "artifacts", "providers", "masking", "plugins"]);

      // the rest under More features, folded, a click from each page
      const more = page.locator(".uf-more");
      await more.waitFor();
      assert.equal(await more.locator(".uf-more-h em").innerText(), "4");
      assert.equal(await more.locator(".uf-more-list").isVisible(), false);
      await more.locator(".uf-more-h").click();
      assert.deepEqual(await more.locator(".uf-more-row").evaluateAll((rs) => rs.map((r) => r.dataset.view)), ["routing", "groups", "gateway", "usage"]);
      // each named as its sidebar row is
      assert.equal(await more.locator('.uf-more-row[data-view="usage"] .uf-more-n').innerText(), await page.locator('#nav button[data-view="usage"] span[data-t]').first().evaluate((s) => s.textContent));
      await more.locator('.uf-more-row[data-view="usage"] button').click();
      await page.waitForFunction(() => !document.querySelector("#view-usage").hidden);
      assert.deepEqual(posts.at(-1), ["/api/usefor/show", { pages: ["usage"] }]);
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="usage"]').offsetParent);
      assert.equal(await more.locator(".uf-more-h em").innerText(), "3");

      // Get started follows the picks: a subscription first, no routing
      // step, and the data step
      await page.evaluate(() => window.show("agents"));
      await page.locator(".guide").waitFor();
      await page.locator('.guide-step[data-step="own"]').waitFor();
      assert.deepEqual(await page.locator(".guide-step").evaluateAll((ls) => ls.map((l) => l.dataset.step)), ["source", "agent", "own", "mask"]);
      if (lang === "en") assert.match(await page.locator('.guide-step[data-step="source"] .guide-title').innerText(), /^Sign in to a subscription you pay for$/);

      // a reload keeps it all, from the first paint, and asks nothing
      await page.reload();
      await page.locator(".uf-more").waitFor();
      assert.deepEqual(await inNav(page), ["agents", "sessions", "library", "artifacts", "providers", "usage", "masking", "plugins"]);
      await page.waitForTimeout(400);
      assert.equal(await page.locator(".uf-sheet").count(), 0);

      // Settings › General says the picks, and changes them
      await page.evaluate(() => window.show("settings"));
      const row = page.locator("#useForRow:not([hidden])");
      await row.locator(".sub").waitFor();
      const said = await row.locator(".sub").innerText();
      await row.locator("button").click();
      await page.locator(".uf-sheet").waitFor();
      assert.deepEqual(await goalsOn(page), ["own", "sub", "mask"]);
      if (SHOWS[lang]) assert.deepEqual(await sheetSays(page), SHOWS[lang]);
      // the row names the picks as the sheet does
      assert.equal(said, (await page.locator(".uf-goal.on .uf-words b").allInnerTexts()).join(" · "));
      await page.locator(".uf-sheet .bar button").first().click(); // show everything
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      assert.deepEqual(posts.at(-1), ["/api/usefor", { goals: ["all"] }]);
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="routing"]').offsetParent);
      assert.deepEqual(await inNav(page), ALL);
      assert.equal(await page.locator(".uf-more").count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("pressing the words and ticks in Settings leaves the dialog in place", async () => {
      const w = newWorld({ chosen: true, goals: ["all"], served: 3, wired: true });
      const { context, page, errors } = await opened(browser, "zh", w);
      // With reduced motion the cards never scale on press, hiding the drift.
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await page.locator("#nav button.on").waitFor();
      await page.evaluate(() => window.show("settings"));
      await page.locator("#useForRow:not([hidden]) button").click();
      await page.locator(".uf-sheet").waitFor();
      await page.waitForFunction(() => !document.querySelector("#modal").getAnimations({ subtree: true }).length);
      const top = () => page.locator("#modal .dialog").evaluate((d) => d.getBoundingClientRect().top);
      const start = await top();
      for (const id of ["own", "pool"]) {
        const card = page.locator(`.uf-goal[data-goal="${id}"]`);
        for (const part of [".uf-say", "b", ".uf-tick"]) {
          // Press twice. The second press doesn't get a fresh focus event.
          for (const on of [false, true]) {
            await card.locator(part).click({ delay: 100 });
            assert.equal(await card.getAttribute("aria-pressed"), String(on));
            assert.equal(await top(), start, `${id} ${part}: the dialog stays in place`);
          }
        }
      }
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a backdrop click discards the picks in Settings before Providers has opened", async () => {
      const w = newWorld({ chosen: true, goals: ["own", "sub", "pool"], served: 3, wired: true });
      const { context, page, errors, posts } = await opened(browser, "zh", w);
      await page.locator("#nav button.on").waitFor();
      await page.evaluate(() => window.show("settings"));
      const change = page.locator("#useForRow:not([hidden]) button");
      await change.click();
      await page.locator(".uf-own").click();
      assert.deepEqual(await goalsOn(page), ["sub", "pool"]);
      await page.mouse.click(5, 400);
      await page.waitForFunction(() => document.querySelector("#modal").hidden || document.querySelector("#status.err"));
      assert.deepEqual(await page.locator("#status.err").allTextContents(), []);
      assert.deepEqual(posts, []);
      await change.click();
      await page.locator(".uf-sheet").waitFor();
      assert.deepEqual(await goalsOn(page), w.goals);
      await page.keyboard.press("Escape");
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      assert.deepEqual(posts, []);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("closed without an answer, a new user isn't asked again", async () => {
      const w = newWorld();
      const { context, page, errors, posts } = await opened(browser, "en", w);
      await page.locator(".uf-sheet").waitFor();
      await page.keyboard.press("Escape");
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      await page.waitForFunction(() => document.querySelector("#modal").hidden);
      assert.deepEqual(posts, [["/api/usefor/hint", {}]]);
      assert.deepEqual(await inNav(page), ALL);
      await page.reload();
      await page.locator("#nav button.on").waitFor();
      await page.waitForTimeout(600);
      assert.equal(await page.locator(".uf-sheet, .uf-hint").count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    for (const lang of ["en", "zh"]) await t.test(`a user from before is offered it, with what they use ticked (${lang})`, async () => {
      const w = newWorld({ served: 3, wired: true, builtins: [{ id: "redact", on: true, inUse: 1, use: "Masking is on" }, { id: "library", on: true, inUse: 2, use: "{n} items given to agents" }] });
      const { context, page, errors, posts } = await opened(browser, lang, w);
      const hint = page.locator("#view-agents > .uf-hint");
      await hint.waitFor();
      await page.waitForTimeout(400);
      assert.equal(await page.locator(".uf-sheet").count(), 0, "not asked in a sheet");
      assert.deepEqual(await inNav(page), ALL, "nothing changed until they answer");
      if (lang === "zh") assert.equal(await hint.locator(".uf-hint-t").innerText(), "magpie 现在可以只显示你用得到的页面。");
      await hint.locator(".primary").click();
      await page.locator(".uf-sheet").waitFor();
      await checkSheetLayout(page, { cols: 2 });
      assert.deepEqual(await sheetSays(page), SHOWS[lang]);
      assert.deepEqual(await goalsOn(page), ["own", "mask"]);
      const why = await page.locator('.uf-goal[data-goal="mask"] .uf-why').innerText();
      // the reason is the feature's own line, in the reader's language
      assert.equal(why, await page.evaluate(() => t("In use · {why}", { why: t("Masking is on") })));
      assert.equal(why, { en: "In use · Masking is on", zh: "正在用 · 脱敏已开启" }[lang]);
      // every page stays, and the offer goes
      await page.locator(".uf-sheet .bar button").first().click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      assert.deepEqual(posts, [["/api/usefor", { goals: ["all"] }]]);
      await hint.waitFor({ state: "detached" });
      assert.deepEqual(await inNav(page), ALL);
      assert.deepEqual(errors, []);
      await context.close();
    });

    // the owner ticked only their data in Settings › General and the
    // sidebar kept every page they use: a pick is the user's call
    for (const lang of ["en", "zh"]) await t.test(`a pick puts away pages in use it leaves out (${lang})`, async () => {
      const w = newWorld({ hintOff: true, served: 3, wired: true, back: ["routing", "groups", "gateway", "usage", "masking"] });
      const { context, page, errors, posts } = await opened(browser, lang, w);
      await page.locator("#nav button.on").waitFor();
      assert.deepEqual(await inNav(page), ALL);
      await page.evaluate(() => window.show("settings"));
      await page.locator("#useForRow:not([hidden]) button").click();
      await page.locator(".uf-sheet").waitFor();
      for (const g of ["sub", "pool"]) await page.locator(`.uf-goal[data-goal="${g}"]`).click();
      assert.deepEqual(await goalsOn(page), ["own"]);
      await page.locator(".uf-sheet .bar .primary").click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="routing"]').offsetParent);
      assert.deepEqual(await inNav(page), ["agents", "sessions", "library", "artifacts", "providers", "plugins"]);
      assert.equal(await page.locator(".uf-more .uf-more-h em").innerText(), "5");
      // nothing comes back by itself, and nothing says so
      await page.waitForTimeout(400);
      assert.deepEqual(posts, [["/api/usefor", { goals: ["own"] }]]);
      assert.doesNotMatch(await page.locator("#status").innerText(), /shown again/);
      await page.reload();
      await page.locator(".uf-more").waitFor();
      assert.deepEqual(await inNav(page), ["agents", "sessions", "library", "artifacts", "providers", "plugins"]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("the offer's × puts it away for good", async () => {
      const w = newWorld({ served: 3, wired: true });
      const { context, page, errors, posts } = await opened(browser, "en", w);
      const hint = page.locator("#view-agents > .uf-hint");
      await hint.waitFor();
      await hint.locator(".uf-x").click();
      await hint.waitFor({ state: "detached" });
      assert.deepEqual(posts, [["/api/usefor/hint", {}]]);
      await page.reload();
      await page.locator("#nav button.on").waitFor();
      await page.waitForTimeout(600);
      assert.equal(await hint.count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a page left out that comes into use comes back, said once", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], back: ["masking"], served: 3, wired: true });
      const { context, page, errors, posts } = await opened(browser, "en", w);
      await page.locator("#status", { hasText: "You use" }).waitFor();
      assert.match(await page.locator("#status").innerText(), /You use Masking now, so it is shown again\./);
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="masking"]').offsetParent);
      await page.waitForTimeout(300);
      assert.deepEqual(posts, [["/api/usefor/show", { pages: ["masking"] }]]);
      assert.deepEqual(w.shown, ["masking"]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a narrow window's top strip and the panel follow the picks", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub", "route"], served: 3, wired: true });
      let { context, page, errors } = await opened(browser, "en", w, { width: 820 });
      await page.locator("#nav button.on").waitFor();
      assert.equal(await page.evaluate(() => document.body.classList.contains("side-nav")), false);
      // the strip's own pages, less those the picks leave out
      const strip = await inNav(page);
      for (const v of ["sessions", "library", "artifacts", "usage", "masking", "gateway"]) assert.ok(!strip.includes(v), v + " in " + strip);
      assert.ok(strip.includes("agents") && strip.includes("routing"), JSON.stringify(strip));
      assert.equal(await page.locator(".uf-more").count(), 0, "the sidebar's list is the sidebar's");
      assert.equal(await page.locator("#nav > .uf-strip").count(), 1, "the dots are the strip's");
      assert.deepEqual(errors, []);
      await context.close();

      ({ context, page, errors } = await opened(browser, "en", w, { width: 380, at: "/?mode=panel" }));
      await page.locator('#ptabs button[data-ptab="agents"]').waitFor();
      const tabs = await page.locator("#ptabs button").evaluateAll((bs) => bs.filter((b) => getComputedStyle(b).display !== "none").map((b) => b.dataset.ptab));
      assert.ok(!tabs.includes("art") && !tabs.includes("stats"), JSON.stringify(tabs));
      assert.ok(tabs.includes("routing"), JSON.stringify(tabs));
      assert.equal(await page.locator(".uf-sheet, .uf-hint, .uf-strip, .uf-more").count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    // chaine_ye and tongxiaotuo: with the tabs at the top a page left out
    // was in no list anywhere
    for (const lang of langs) for (const width of [980, 820, 560]) await t.test(`the header's tabs end in a way to the pages left out (${lang}, ${width})`, async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, wired: true });
      const { context, page, errors, posts } = await opened(browser, lang, w, { width });
      const dots = page.locator("#nav > .uf-strip");
      await dots.waitFor();
      assert.deepEqual(await inNav(page), ["agents", "providers", "plugins"]);
      const more = await page.evaluate(() => t("More features"));
      assert.equal(await dots.getAttribute("aria-label"), more);
      if (lang !== "en") assert.notEqual(more, "More features", "said in " + lang);
      const m = await strip(page);
      assert.ok(m.last && m.inside && m.hit, JSON.stringify(m));
      assert.ok(m.size[0] >= 24 && m.size[1] >= 24, JSON.stringify(m.size));
      assert.ok(m.cut <= 1 && m.page <= 0 && !m.over.length, JSON.stringify(m));
      await shot(page, `${engine}-${lang}-${width}-closed`);

      // by the keyboard: the list, a page in it, and Escape back to the dots
      await dots.focus();
      await page.keyboard.press("Enter");
      await page.locator(".uf-menu").waitFor({ state: "visible" });
      assert.equal(await dots.getAttribute("aria-expanded"), "true");
      const adjust = await page.evaluate(() => t("Change how I use magpie…"));
      // groups and artifacts have no tab here: their page's head has them,
      // so they are listed while it is left out too
      assert.deepEqual(await menuViews(page), ["sessions", "library", "artifacts", "routing", "groups", "gateway", "usage", "masking", adjust]);
      assert.deepEqual(await page.locator('.uf-menu [role="menuitem"]').count(), 9);
      assert.equal(await page.locator(".uf-menu [aria-checked]").count(), 0, "nothing to tick");
      assert.equal(await page.locator('.uf-menu .pm-item[data-view="usage"] .pm-name').textContent(), await page.locator('#nav button[data-view="usage"] span[data-t]').first().evaluate((s) => s.textContent));
      const box = await page.locator(".uf-menu").boundingBox();
      assert.ok(box.x >= 0 && box.x + box.width <= width && box.y + box.height <= 860, JSON.stringify(box));
      assert.deepEqual(await page.locator(".uf-menu .pm-item").evaluateAll((rs) => rs.filter((r) => r.scrollWidth > r.clientWidth + 1).map((r) => r.textContent)), []);
      await shot(page, `${engine}-${lang}-${width}-open`);
      assert.equal(await page.evaluate(() => document.activeElement.dataset.view), "sessions");
      await page.keyboard.press("ArrowDown");
      assert.equal(await page.evaluate(() => document.activeElement.dataset.view), "library");
      await page.keyboard.press("Escape");
      await page.locator(".uf-menu").waitFor({ state: "detached" });
      assert.equal(await page.evaluate(() => document.activeElement.classList.contains("uf-strip")), true);

      // a page picked opens, back among the tabs, for good
      await openDots(page);
      await page.locator('.uf-menu .pm-item[data-view="usage"]').click();
      await page.waitForFunction(() => !document.querySelector("#view-usage").hidden);
      assert.deepEqual(posts, [["/api/usefor/show", { pages: ["usage"] }]]);
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="usage"]').offsetParent);
      // one without a tab of its own, with the page whose head has it
      await openDots(page);
      assert.ok(!(await menuViews(page)).includes("usage"));
      await page.locator('.uf-menu .pm-item[data-view="groups"]').click();
      await page.waitForFunction(() => !document.querySelector("#view-groups").hidden);
      assert.deepEqual(posts.at(-1), ["/api/usefor/show", { pages: ["groups", "routing"] }]);
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="routing"]').offsetParent);
      assert.ok((await strip(page)).last);

      // the picks changed from here: with nothing left out, no dots
      await openDots(page);
      await page.locator(".uf-menu .pm-item").last().click();
      await page.locator(".uf-sheet").waitFor();
      await page.locator(".uf-sheet .bar button").first().click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      await dots.waitFor({ state: "detached" });
      assert.deepEqual(errors, []);
      await context.close();
    });

    // full: many plugins' pages, the longest names. The dots stay at the
    // end, in reach, and take no tab away
    for (const lang of ["de", "zh"].filter((l) => langs.includes(l))) for (const width of [980, 820, 560]) await t.test(`a full strip keeps its tabs and the dots (${lang}, ${width})`, async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["own", "usage", "mask", "route"], served: 3, wired: true, pages: 6 });
      const { context, page, errors } = await opened(browser, lang, w, { width });
      await page.locator("#nav > .uf-strip").waitFor();
      await page.waitForFunction(() => document.querySelectorAll('#nav > button[data-view^="plugin-"]').length === 6);
      const m = await strip(page);
      assert.equal(m.tabs, 14, JSON.stringify(m));
      assert.ok(m.last && m.inside && m.hit && m.page <= 0, JSON.stringify(m));
      if (m.cut > 1) assert.ok(m.past < 1, `${m.past}px of a tab shows past the dots`);
      await shot(page, `${engine}-${lang}-${width}-full`);
      // the last tab scrolls clear of them
      const clear = await page.evaluate(() => {
        const nav = document.querySelector("#nav"), dots = nav.querySelector(".uf-strip");
        nav.scrollLeft = nav.scrollWidth;
        const last = [...nav.querySelectorAll(":scope > button[data-view]")].filter((b) => b.offsetParent).at(-1);
        return dots.getBoundingClientRect().left - last.getBoundingClientRect().right;
      });
      assert.ok(clear >= -1, `the last tab ends ${-clear}px under the dots`);
      await openDots(page);
      assert.deepEqual((await menuViews(page)).slice(0, -1), ["gateway"]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("the way back moves with the pages between the sidebar and the top", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, wired: true });
      const { context, page, errors } = await opened(browser, "en", w);
      await page.locator(".uf-more").waitFor();
      assert.equal(await page.locator(".uf-strip").count(), 0);
      // with the window's width
      await page.setViewportSize({ width: 900, height: 860 });
      await page.locator("#nav > .uf-strip").waitFor();
      assert.equal(await page.locator(".uf-more").count(), 0);
      await page.setViewportSize({ width: 1200, height: 860 });
      await page.locator(".uf-more").waitFor();
      assert.equal(await page.locator(".uf-strip").count(), 0);
      // and with the header's button
      await page.locator("#sideToggle").click();
      await page.locator("#nav > .uf-strip").waitFor();
      assert.equal(await page.locator(".uf-more").count(), 0);
      await page.locator("#sideToggle").click();
      await page.locator(".uf-more").waitFor();
      assert.equal(await page.locator(".uf-strip").count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a page the server won't bring back stays in the list, and why is said", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, wired: true, refuse: "disk full" });
      const { context, page, errors } = await opened(browser, "en", w, { width: 980 });
      await page.locator("#nav > .uf-strip").waitFor();
      await openDots(page);
      await page.locator('.uf-menu .pm-item[data-view="usage"]').click();
      await page.locator("#status.err", { hasText: "disk full" }).waitFor();
      assert.deepEqual(await inNav(page), ["agents", "providers", "plugins"]);
      await openDots(page);
      assert.ok((await menuViews(page)).includes("usage"));
      assert.deepEqual(errors, []);
      await context.close();
    });

    // chaine_ye turned Routing, Routing groups and the Gateway page on in
    // Plugins › Built-in, and none of them came
    for (const width of [1200, 980]) await t.test(`a built-in turned on brings its page back at once (${width})`, async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, wired: true, builtins: SWITCHES(false) });
      const { context, page, errors, posts } = await opened(browser, "zh", w, { width, hid: ["sessions"], at: "/?view=plugins" });
      await page.locator("#nav button.on").waitFor();
      await page.locator(width > 1024 ? ".nav-sub:not(.leaving) .nav-s" : "#view-plugins .lib-tabs .opt").first().click();
      const flip = (id) => page.locator(`#builtinList .feat-row[data-id="${id}"] [role="switch"]`).click();
      await page.locator('#builtinList .feat-row[data-id="routing"]').waitFor();
      assert.deepEqual(await inNav(page), ["agents", "providers", "plugins"]);
      await flip("gateway");
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="gateway"]').offsetParent);
      await flip("routing");
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="routing"]').offsetParent);
      // its row leads to it
      await page.locator('#builtinList .feat-row[data-id="routing"] .feat-go .link').waitFor();
      // one the reader hid themselves stays hidden, though it is on
      await flip("sessions");
      await page.waitForFunction(() => document.querySelector('#builtinList .feat-row[data-id="sessions"] [aria-checked="true"]'));
      await page.waitForTimeout(300);
      const want = ["agents", "providers", "routing", "gateway", "plugins"];
      assert.deepEqual((await inNav(page)).filter((v) => v !== "groups"), want);
      // off again is as it was: the page goes, and nothing is written of it
      await flip("gateway");
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="gateway"]').offsetParent);
      assert.deepEqual(posts, [], "the server keeps them, not the page");
      // the server said so too: a reload keeps it
      await page.reload();
      await page.locator("#nav button.on").waitFor();
      assert.deepEqual((await inNav(page)).filter((v) => v !== "groups"), want.filter((v) => v !== "gateway"));
      assert.deepEqual(errors, []);
      await context.close();
    });

    // Settings › Sidebar pages ticked a page the picks had put away, and
    // counted none hidden
    await t.test("Sidebar pages shows what is left out, and a tick brings it back", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub", "own"], served: 3, wired: true });
      const { context, page, errors, posts } = await opened(browser, "en", w, { hid: ["usage"], at: "/?view=settings" });
      const pick = page.locator("#navPagesRow .nav-pages-pick");
      await pick.waitFor();
      await page.waitForFunction(() => document.querySelector("#navPagesRow .nav-pages-pick").textContent === "5 hidden"); // routing, groups, gateway, usage, masking
      // hidden by the reader too: it comes back where it was hidden
      assert.deepEqual(await page.locator(".uf-more .uf-more-row").evaluateAll((rs) => rs.map((r) => r.dataset.view)), ["routing", "groups", "gateway", "masking"]);
      await pick.click();
      const row = (v) => page.locator(`.nav-pages-menu .pm-item[data-v="${v}"]`);
      await row("usage").waitFor();
      for (const v of ["routing", "groups", "gateway", "usage", "masking"]) assert.equal(await row(v).getAttribute("aria-checked"), "false", v);
      assert.equal(await row("sessions").getAttribute("aria-checked"), "true");
      await row("usage").click();
      await page.waitForFunction(() => document.querySelector('#nav button[data-view="usage"]').offsetParent);
      assert.equal(await row("usage").getAttribute("aria-checked"), "true");
      assert.deepEqual(posts, [["/api/usefor/show", { pages: ["usage"] }]]);
      assert.equal(await pick.innerText(), "4 hidden");
      // unticked is the reader's own again: not under More features
      await row("usage").click();
      await page.waitForFunction(() => !document.querySelector('#nav button[data-view="usage"]').offsetParent);
      assert.equal(posts.length, 1);
      assert.equal(await page.locator('.uf-more-row[data-view="usage"]').count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    // magpie web on a phone: More has them, and is there for them alone
    for (const lang of ["en", "zh"].filter((l) => langs.includes(l))) await t.test(`a phone's More has the pages left out (${lang})`, async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, wired: true, web: true });
      const { context, page, errors, posts } = await opened(browser, lang, w, { width: 420 });
      const more = page.locator("#nav > .nav-more");
      await more.waitFor();
      assert.equal(await page.locator(".uf-strip, .uf-more").count(), 0);
      assert.deepEqual(await inNav(page), ["agents", "providers", "plugins"]);
      await shot(page, `${engine}-${lang}-420-closed`);
      await more.click();
      const menu = page.locator(".nav-more-menu");
      await menu.waitFor({ state: "visible" });
      await shot(page, `${engine}-${lang}-420-open`);
      const words = await page.evaluate(() => ({ head: t("More features"), adjust: t("Change how I use magpie…") }));
      const rows = await menu.locator(":scope > :is(.nm-head, .pm-item)").evaluateAll((es) => es.map((e) => e.matches(".nm-head") ? e.textContent : e.querySelector(".pm-name").textContent.trim()));
      const from = rows.indexOf(words.head);
      assert.ok(from > 0, JSON.stringify(rows));
      const names = await page.evaluate(() => ["sessions", "library", "artifacts", "routing", "groups", "gateway", "usage", "masking"].map((v) => document.querySelector(`#nav button[data-view="${v}"] > span`).textContent.trim()));
      assert.deepEqual(rows.slice(from + 1, from + 10), [...names, words.adjust]);
      assert.equal(await menu.locator('.pm-tick svg, [aria-checked="true"]').count(), 0, "nothing is ticked");
      await menu.locator('.pm-item[data-v="usage"]').last().click();
      await page.waitForFunction(() => !document.querySelector("#view-usage").hidden);
      assert.deepEqual(posts, [["/api/usefor/show", { pages: ["usage"] }]]);
      assert.ok((await inNav(page)).includes("usage"));
      // and the picks can be changed there
      await more.click();
      await menu.locator('.pm-item[data-v="adjust"]').click();
      await page.locator(".uf-sheet").waitFor();
      await page.locator(".uf-sheet .bar button").first().click();
      await page.locator(".uf-sheet").waitFor({ state: "detached" });
      await page.waitForFunction(() => !document.querySelector(".uf-sheet") && document.querySelector('#nav button[data-view="sessions"]').offsetParent);
      await more.click();
      assert.equal(await menu.locator('.pm-item[data-v="adjust"]').count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    // a server's window asks nothing about use, but picks made before it
    // was in gateway mode still leave pages out
    await t.test("gateway mode has the way back, without the picks", async () => {
      const w = newWorld({ chosen: true, hintOff: true, goals: ["sub"], served: 3, web: true, gateway: true });
      const { context, page, errors, posts } = await opened(browser, "en", w, { width: 980 });
      await page.locator("#nav > .uf-strip").waitFor();
      await openDots(page);
      const listed = await menuViews(page);
      assert.ok(listed.includes("usage") && !listed.includes("Change how I use magpie…"), JSON.stringify(listed));
      assert.equal(await page.locator(".uf-menu .uf-gap").count(), 0);
      await page.locator('.uf-menu .pm-item[data-view="usage"]').click();
      await page.waitForFunction(() => !document.querySelector("#view-usage").hidden);
      assert.deepEqual(posts, [["/api/usefor/show", { pages: ["usage"] }]]);
      assert.deepEqual(errors, []);
      await context.close();
    });

    // German has the longest words
    for (const lang of ["zh", "de"]) await t.test(`a narrow sheet stacks into one full-width column without overflow (${lang})`, async () => {
      const w = newWorld();
      const { context, page, errors } = await opened(browser, lang, w, { width: 420 });
      await page.locator(".uf-sheet").waitFor();
      await checkSheetLayout(page, { cols: 1 });
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a page that never says useForAsk is never asked", async () => {
      const w = newWorld();
      const { context, page, errors, posts } = await opened(browser, "en", w, { ask: false });
      await page.locator("#nav button.on").waitFor();
      await page.waitForTimeout(800);
      assert.equal(await page.locator(".uf-sheet, .uf-hint, .uf-more").count(), 0);
      assert.deepEqual(posts, []);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
