// Run with Node's test runner and Playwright on the module path; see README.md.
// chen on Discord: Smart create let them pick the model a routing group is
// drafted with, but not how hard it thinks. Now both places that pick the
// model pick its level too (settings.groupDraftEffort): Smart create's box,
// beside Drafts with and Drafted by, where a level picked in a draft drafts
// the last ask again at it, and Settings › Models › Advanced › Group
// drafting, beside its model. The menu is Default, then only the model's
// own levels, and a model whose levels aren't known shows no chip. Every
// language, at a phone's width and en wide too; Chromium and WebKit; the
// API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: { head: "Thinking", dflt: "Default", off: "thinking off" },
  zh: { head: "思考", dflt: "默认", off: "不思考" },
  "zh-TW": { head: "思考", dflt: "預設", off: "不思考" },
  ja: { head: "思考", dflt: "デフォルト", off: "思考オフ" },
  de: { head: "Denken", dflt: "Standard", off: "Denken aus" },
};
const widths = (lang) => (lang === "en" ? [1024, 420] : [420]);
const LEVELS = ["low", "medium", "high"];

const models = [
  { id: "a/big", name: "Big", provider: "a", providerName: "A", icon: "generic" },
  { id: "a/small", name: "Small", provider: "a", providerName: "A", icon: "generic" },
];

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], workbuddyCheckins: [], lanURLs: [],
    titleModels: models,
    translate: "", translateAuto: "a/small",
    groupDraft: "", groupDraftEffort: "", groupDraftEfforts: LEVELS, groupDraftEffortNow: "",
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

const GROUP = { id: "mine", name: "Code and chat", members: ["a/big", "a/small"], routing: "order", rules: [] };

// the API: /api/settings saves what it is sent, and fits the level as the
// server does (a level the model has is itself); a draft is answered
// with the level it was drafted at
function server(lang, cur, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const body = () => JSON.parse(req.postData() || "{}");
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const b = body();
        posts.push(["settings", b]);
        Object.assign(cur, b);
        cur.groupDraftEffortNow = cur.groupDraftEffort || "";
      }
      return json(cur);
    }
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, links: {}, from: {}, groups: [{ id: "mine", name: "Mine", members: ["a/big"], ready: true, memberInfo: [{ id: "a/big", ready: true }] }] });
    if (url.pathname === "/api/groups/draft" && req.method() === "GET") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/draft") {
      posts.push(["draft", { ...body(), effort: cur.groupDraftEffort || "" }]);
      return json({ group: GROUP, summary: "Big for hard work, Small for the rest.", tries: 1, model: "a/small", picked: "", auto: "a/small", missing: false });
    }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const data = await fs.readFile(file).catch(() => null);
    await (data ? route.fulfill({ body: data, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const press = async (page, loc) => {
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the level a group is drafted at is picked in Smart create and in Settings", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, cur, width, posts, at) => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) page.errors.push(e.message); });
      await page.route("**/*", server(lang, cur, posts));
      await page.goto("http://magpie.test/" + at);
      return page;
    };
    const tr = (page, k) => page.evaluate((k) => t(k), k);
    const shot = async (page, name) => {
      if (!process.env.ARTIFACT_DIR) return;
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-group-draft-effort-${name}.png`) });
    };
    // the menu: its head, Default saying thinking off, then the model's levels in the reader's words
    const menuOf = async (page, w, ticked) => {
      const menu = page.locator(".proto-menu.side-effort-menu");
      await menu.waitFor({ state: "visible" });
      assert.equal(await menu.locator(".pm-head").innerText(), w.head);
      assert.deepEqual(await menu.locator(".pm-name").allInnerTexts(), [w.dflt, ...await Promise.all(LEVELS.map((l) => tr(page, l)))]);
      assert.equal(await menu.locator(".pm-item").first().locator(".pm-note").innerText(), w.off);
      assert.equal(await menu.locator(".pm-item.on .pm-name").innerText(), ticked);
      const mb = await menu.boundingBox(), vw = page.viewportSize().width;
      assert(mb.x >= 0 && mb.x + mb.width <= vw + 1, `menu off the window: ${JSON.stringify(mb)}`);
      return menu;
    };
    for (const lang of Object.keys(words)) {
      const w = words[lang];
      for (const width of widths(lang)) {
        await t.test(`${lang} at ${width}px: Smart create picks the level, before a draft and in one`, async () => {
          const posts = [], cur = settingsPayload(lang, {});
          const page = await open(lang, cur, width, posts, "?view=groups");
          await page.locator(".rt-groups > .rt-group").first().waitFor();
          await page.locator(".rt-gsmartbtn").click();
          const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
          const chip = box.locator("button.rt-gsmart-effort");
          await chip.waitFor();
          assert.equal((await chip.textContent()).trim(), `${w.head}: ${w.dflt}`);
          assert.equal(await chip.getAttribute("aria-haspopup"), "menu");
          assert.equal(await box.locator(".acts button.rt-gsmart-by + button.rt-gsmart-effort").count(), 1, "beside the model");
          assert.equal(await text.evaluate((e) => e === document.activeElement), true, "the words box kept the focus");
          const cb = await chip.boundingBox();
          assert(cb.x >= 0 && cb.x + cb.width <= width + 0.5, `off the window: ${JSON.stringify(cb)}`);
          assert.equal(await fits(page), 0, "no sideways scroll");

          // before a draft: saved, nothing drafted, the words kept
          await text.fill("big for code");
          await press(page, chip);
          let menu = await menuOf(page, w, w.dflt);
          await press(page, menu.locator(".pm-item").nth(2)); // medium
          const medium = await tr(page, "medium");
          await box.locator("button.rt-gsmart-effort", { hasText: medium }).waitFor();
          assert.equal(posts.filter((p) => p[0] === "settings").at(-1)[1].groupDraftEffort, "medium");
          assert.equal(posts.filter((p) => p[0] === "draft").length, 0, "nothing drafted");
          assert.equal(await text.inputValue(), "big for code");
          assert.equal(await box.locator("button.rt-gsmart-effort").count(), 1, "one chip");

          // drafted at it; in the draft a level drafts the last ask again
          await text.press("Enter");
          await box.locator(".rt-gsmart-ok").waitFor();
          assert.equal(posts.filter((p) => p[0] === "draft").at(-1)[1].effort, "medium");
          const inDraft = box.locator("button.rt-gsmart-effort");
          await inDraft.waitFor();
          assert.equal(await inDraft.count(), 1, "one chip in the draft");
          assert.equal((await inDraft.textContent()).trim(), `${w.head}: ${medium}`);
          await shot(page, `${lang}-${width}-draft`);
          const drafts = posts.filter((p) => p[0] === "draft").length;
          await press(page, inDraft);
          menu = await menuOf(page, w, medium);
          await press(page, menu.locator(".pm-item").nth(3)); // high
          await box.locator("button.rt-gsmart-effort", { hasText: await tr(page, "high") }).waitFor();
          const again = posts.filter((p) => p[0] === "draft");
          assert.equal(again.length, drafts + 1, "drafted again");
          assert.equal(again.at(-1)[1].text, "big for code");
          assert.equal(again.at(-1)[1].effort, "high");
          assert.equal("groupDraft" in posts.filter((p) => p[0] === "settings").at(-1)[1], false, "the model's pick is left as it is");

          // the one picked already changes nothing; Default sends empty
          const n = posts.length;
          await press(page, box.locator("button.rt-gsmart-effort"));
          menu = await menuOf(page, w, await tr(page, "high"));
          await press(page, menu.locator(".pm-item").nth(3));
          await page.waitForTimeout(300);
          assert.equal(posts.length, n, JSON.stringify(posts.slice(n)));
          await press(page, box.locator("button.rt-gsmart-effort"));
          menu = await menuOf(page, w, await tr(page, "high"));
          await press(page, menu.locator(".pm-item").first());
          await box.locator("button.rt-gsmart-effort", { hasText: w.dflt }).waitFor();
          assert.equal(posts.filter((p) => p[0] === "settings").at(-1)[1].groupDraftEffort, "");
          assert.equal(posts.filter((p) => p[0] === "draft").at(-1)[1].effort, "");
          assert.equal(await fits(page), 0, "no sideways scroll");
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });

        await t.test(`${lang} at ${width}px: a model whose levels aren't known shows no level`, async () => {
          const posts = [];
          const page = await open(lang, settingsPayload(lang, { groupDraftEfforts: undefined }), width, posts, "?view=groups");
          await page.locator(".rt-groups > .rt-group").first().waitFor();
          await page.locator(".rt-gsmartbtn").click();
          const box = page.locator(".rt-gsmart");
          await box.locator("button.rt-gsmart-by").waitFor();
          assert.equal(await box.locator(".rt-gsmart-effort").count(), 0);
          await page.context().close();
          const sp = await open(lang, settingsPayload(lang, { groupDraftEfforts: undefined }), width, posts, "?view=settings&tab=models");
          await sp.locator("#modelsMoreList #groupDraftRow").waitFor({ state: "attached" });
          assert.equal(await sp.locator("#groupDraftRow .group-draft-effort").count(), 0);
          assert.deepEqual(sp.errors, []);
          await sp.context().close();
        });

        await t.test(`${lang} at ${width}px: Settings' Group drafting picks the level beside its model`, async () => {
          const posts = [];
          const page = await open(lang, settingsPayload(lang, {}), width, posts, "?view=settings&tab=models");
          await page.locator("#modelsMoreList #groupDraftRow").waitFor({ state: "attached" });
          const more = page.locator("#modelsMore");
          await reach(page, more.locator("summary"));
          await more.locator("summary").click();
          await page.waitForFunction(() => document.querySelector("#modelsMore").open);
          const chip = () => page.locator("#groupDraftRow button.group-draft-effort");
          await reach(page, chip());
          assert.equal(await chip().innerText(), w.dflt);
          const fit = await chip().evaluate((c) => {
            const r = c.closest(".row").getBoundingClientRect(), b = c.getBoundingClientRect(), m = c.previousElementSibling.getBoundingClientRect();
            return { inside: b.left >= r.left - 1 && b.right <= r.right + 1, beside: m.right <= b.left + 1 || m.bottom <= b.top + 1 };
          });
          assert(fit.inside && fit.beside, JSON.stringify(fit));
          assert.equal(await fits(page), 0, "no sideways scroll");
          await press(page, chip());
          const menu = await menuOf(page, w, w.dflt);
          await press(page, menu.locator(".pm-item").nth(3));
          const high = await tr(page, "high");
          await page.waitForFunction((k) => document.querySelector("#groupDraftRow button.group-draft-effort")?.innerText === k, high);
          assert.equal(posts.length, 1, JSON.stringify(posts));
          assert.equal(posts[0][1].groupDraftEffort, "high");
          assert.equal("translate" in posts[0][1], false, "Translation's pick isn't sent with it");
          await reach(page, chip());
          await shot(page, `${lang}-${width}-settings`);
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });
      }
    }
  });
}
