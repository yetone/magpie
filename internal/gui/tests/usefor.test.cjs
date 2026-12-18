// Run with Node's test runner and Playwright on the module path; see README.md.
// Users found magpie too much to take in at first. What the user does with
// magpie (usefor.js, usefor.go): a new user is asked once, in a sheet of
// picks, and the sidebar keeps the pages their picks need; the rest wait
// under "More features" at its foot, each a click from coming back. A user
// from before is offered it on the Agents page, with what they use ticked,
// and nothing changes until they answer. Settings › General says the picks
// and changes them. A page in use when the user picks goes where the
// picks say; one left out that comes into use later comes back by
// itself, said once. The panel's tabs follow the picks too. Both engines,
// a wide and a narrow window, every language. No backend: the API is
// faked here, the server's choice of pages with it.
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

function server(lang, w, posts, { ask = true } = {}) {
  const settings = () => ({
    lang, theme: "light", version: "0.1.400", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], lanURLs: [],
    useFor: w.goals, useForChosen: w.chosen || undefined, useForShown: w.shown, useForHintOff: w.hintOff || undefined,
    useForHidden: hiddenOf(w), useForBack: w.back, builtins: w.builtins,
  });
  const raw = () => ({ lang, theme: "light", useFor: w.goals, useForChosen: w.chosen || undefined, useForShown: w.shown, useForHintOff: w.hintOff || undefined });
  const agents = () => [{ id: "codex", name: "Codex", icon: "generic", path: "/fixture/codex", wired: w.wired, fields: [{ key: "model", label: "model", value: "", options: [{ value: "gpt-5.4", label: "GPT-5.4" }] }] }];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (d) => route.fulfill({ json: d });
    if (url.pathname === "/boot.js") {
      const boot = { lang, theme: "light", web: false, useForHidden: hiddenOf(w), useForBack: w.back, ...(ask ? { useForAsk: !w.chosen && !w.hintOff } : {}) };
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
    if (url.pathname === "/api/usefor/show") {
      w.shown = [...new Set([...w.shown, ...req.postDataJSON().pages])];
      w.back = w.back.filter((v) => !w.shown.includes(v));
      return json(settings());
    }
    if (url.pathname === "/api/usefor/hint") {
      w.hintOff = true;
      return json(settings());
    }
    if (url.pathname === "/api/state") return json({ agents: agents(), profiles: [], served: w.served, settings: raw() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [], templates: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugin-pages") return json([]);
    if (url.pathname === "/api/plugin-panels") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/") || url.pathname.startsWith("/_magpie/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function opened(browser, lang, w, { width = 1200, at = "/", ask } = {}) {
  const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
  await context.addInitScript(() => { try { localStorage.removeItem("magpie.navLayout"); } catch {} });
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
      if (lang === "zh") assert.equal(await hint.locator(".uf-hint-t").innerText(), "magpie 现在能按你的用法精简侧边栏。");
      await hint.locator(".primary").click();
      await page.locator(".uf-sheet").waitFor();
      await checkSheetLayout(page, { cols: 2 });
      assert.deepEqual(await goalsOn(page), ["own", "mask"]);
      const why = await page.locator('.uf-goal[data-goal="mask"] .uf-why').innerText();
      // the reason is the feature's own line, in the reader's language
      assert.equal(why, await page.evaluate(() => t("In use · {why}", { why: t("Masking is on") })));
      if (lang === "en") assert.equal(why, "In use · Masking is on");
      // kept as it is: every page stays, and the offer goes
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
      // nothing comes back by itself, and no "back in the sidebar"
      await page.waitForTimeout(400);
      assert.deepEqual(posts, [["/api/usefor", { goals: ["own"] }]]);
      assert.doesNotMatch(await page.locator("#status").innerText(), /back in the sidebar/);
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
      assert.match(await page.locator("#status").innerText(), /back in the sidebar/);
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
      assert.equal(await page.locator(".uf-more").count(), 0, "More is the sidebar's");
      assert.deepEqual(errors, []);
      await context.close();

      ({ context, page, errors } = await opened(browser, "en", w, { width: 380, at: "/?mode=panel" }));
      await page.locator('#ptabs button[data-ptab="agents"]').waitFor();
      const tabs = await page.locator("#ptabs button").evaluateAll((bs) => bs.filter((b) => getComputedStyle(b).display !== "none").map((b) => b.dataset.ptab));
      assert.ok(!tabs.includes("art") && !tabs.includes("stats"), JSON.stringify(tabs));
      assert.ok(tabs.includes("routing"), JSON.stringify(tabs));
      assert.equal(await page.locator(".uf-sheet, .uf-hint").count(), 0);
      assert.deepEqual(errors, []);
      await context.close();
    });

    await t.test("a narrow sheet stacks into one full-width column without overflow", async () => {
      const w = newWorld();
      const { context, page, errors } = await opened(browser, "zh", w, { width: 420 });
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
