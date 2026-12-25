// Run with Node's test runner and Playwright on the module path; see README.md.
// How many of a shared group's models are in this magpie is said only when
// the group names some: one whose patterns say only whose models ("custom/*")
// has none to count, and was said to have 0 of 0 here, faint as one with
// nothing for this magpie (NG_shiyu on X). Its card and page say its
// patterns, where another's say its models. On its page each model and
// pattern has its dot, green when it is here now, and the count is of those
// dots: a pattern that matches nothing says so, and is never behind a full
// count and a green dot. At 980 and 420 wide, in every language, Chromium
// and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const card = (id, title, more) => ({ id, url: `https://usemagpie.ai/g/${id}`, title, author: "ann", version: 1, members: [], routing: "usage", uses: 2, likes: 0, here: 0, of: 0, ...more });
const CARDS = [
  card("g1", "Named", { members: ["a/x", "custom/y"], here: 1, of: 2 }),
  card("g2", "Whose", { match: ["custom/*"] }),
  card("g3", "Nowhere", { match: ["custom/gpt-*"], of: 1 }),
  card("g4", "Everywhere", { match: ["*/glm-*"], here: 1, of: 1 }),
  // the list was read before the user's provider of "a/*" was turned off
  card("g5", "Partly", { members: ["a/x", "b/z", "c/w"], match: ["a/*", "free:custom/*"], here: 4, of: 5 }),
];
// what each is here: a member served, one near it picked instead, one of a
// provider that is off, and patterns by how many models they match
const PLANS = {
  g2: { patterns: [{ shared: "custom/*", here: "custom/*", models: 0, gone: true }] },
  g4: { patterns: [{ shared: "*/glm-*", here: "*/glm-*", models: 3 }] },
  g5: { members: [{ shared: "a/x", here: "a/x", served: true }, { shared: "b/z", here: "a/x", near: "a/x" }, { shared: "c/w", here: "c/w" }],
    patterns: [{ shared: "a/*", here: "a/*", models: 1 }, { shared: "free:custom/*", here: "free:custom/*", models: 0, gone: true }] },
};
const models = [{ id: "a/x", name: "Ex", providerName: "A", icon: "generic" }];

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups: [] });
    if (url.pathname === "/api/groups/community") return json({ groups: CARDS, more: false });
    if (url.pathname === "/api/groups/preview") {
      const c = CARDS.find((c) => c.id === JSON.parse(r.request().postData()).source);
      const group = { name: c.title, members: c.members, match: c.match, routing: c.routing };
      return json({ text: "", source: c.id, into: "", plan: { name: c.title, routing: c.routing, match: c.match, members: [], empty: c.id === "g2", ...PLANS[c.id] }, shared: { magpie: "routing-group", version: 1, group } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a shared group's models are counted only when it names some`, async (t) => {
      const errors = [];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 980, height: 700 } })).newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
      const shot = async (name) => {
        if (!process.env.ARTIFACT_DIR) return;
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-count-${name}-${engine}-${lang}.png`) });
      };
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=gallery");
      const view = page.locator("#view-gallery");
      const at = (id) => view.locator(`.rt-gal-card[data-id=${id}]`);
      const say = (here, n) => page.evaluate((v) => t("{here} of {n} models in your magpie", v), { here, n });
      // what runs past the window's edge, by name. The page is laid out for a
      // width a frame after it has it, so it is given time to be.
      const past = async () => {
        const look = `[...document.querySelectorAll("#view-gallery .rt-gal *, #view-gallery .rt-gal-card *")].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).map((e) => e.tagName + " " + e.getAttribute("class"))`;
        await page.waitForFunction(`!${look}.length`, null, { timeout: 5000 }).catch(() => {});
        return page.evaluate(look);
      };
      await at("g4").waitFor();
      for (const width of [980, 420]) {
        await page.setViewportSize({ width, height: 700 });
        for (const [id, here, of, mem] of [["g1", 1, 2, ["x", "y"].join(await page.evaluate(() => t(", ")))], ["g2", 0, 0, "custom/*"], ["g3", 0, 1, "custom/gpt-*"], ["g4", 1, 1, "*/glm-*"]]) {
          const facts = (await at(id).locator(".rt-gal-facts").innerText()).split("\n").map((s) => s.trim()).filter(Boolean);
          assert.equal(facts.includes(await say(here, of)), of > 0, `${id}: ${facts}`);
          assert.equal(await at(id).locator(".rt-gal-facts .here").count(), of ? 1 : 0, id);
          assert.equal(/(^| )none( |$)/.test(await at(id).getAttribute("class")), of > 0 && !here, id);
          assert.equal((await at(id).locator(".mem").innerText()).trim(), mem, id);
        }
        assert.deepEqual(await past(), [], `${width}: past the window`);
        await shot(String(width));
      }
      // opened, its page lists the patterns, each dot and the count alike
      const none = await page.evaluate(() => t("matches nothing now"));
      const n = (n) => page.evaluate((n) => t(n === 1 ? "1 model" : "{n} models", { n }), n);
      for (const [id, dots, count, words] of [
        ["g2", [0], null, [none]],
        ["g4", [1], "all", [await n(3)]],
        ["g5", [1, 0, 0, 1, 0], "some", [await n(1), none]],
      ]) {
        await page.setViewportSize({ width: 980, height: 700 });
        await at(id).click();
        await view.locator(".rt-gal-models .to").last().waitFor({ state: "attached" });
        // under its flow, the list is folded
        for (const fold of await view.locator("button.rt-gal-sub").all()) await fold.click();
        await view.locator(".rt-gal-models .to").last().waitFor();
        const p = PLANS[id], rows = [...(p.members || []), ...p.patterns];
        assert.deepEqual(await view.locator(".rt-gal-models .from").allInnerTexts(), rows.map((x) => x.shared), id);
        assert.deepEqual((await view.locator(".rt-gal-models .to").allInnerTexts()).slice(-p.patterns.length), words, `${id}: what its patterns match`);
        assert.deepEqual(await view.locator(".rt-gal-models .note").allInnerTexts(), id === "g5" ? await page.evaluate(() => [t("picked by magpie"), t("Unavailable")]) : [], `${id}: why a member is grey`);
        const got = await page.evaluate(() => {
          const paint = (v) => { const e = document.createElement("i"); e.style.color = `var(${v})`; document.body.append(e); const c = getComputedStyle(e).color; e.remove(); return c; };
          const green = paint("--green"), at = (s) => [...document.querySelectorAll("#view-gallery " + s)].map((e) => getComputedStyle(e).backgroundColor);
          return { rows: at(".rt-gal-models .dot").map((c) => c === green ? 1 : 0), count: at(".rt-gal-facts .dot").map((c) => c === green ? "all" : c === paint("--amber") ? "some" : "none") };
        });
        assert.deepEqual(got.rows, dots, `${id}: its green dots`);
        assert.deepEqual(got.count, count ? [count] : [], `${id}: its count's dot`);
        const facts = await view.locator(".rt-gal-facts").innerText();
        if (count) assert(facts.includes(await say(dots.filter(Boolean).length, dots.length)), `${id}: ${facts}`);
        for (const width of [980, 420]) {
          await page.setViewportSize({ width, height: 700 });
          assert.deepEqual(await past(), [], `${id} at ${width}: past the window`);
          await shot(`open-${id}-${width}`);
        }
        await page.keyboard.press("Escape");
        await at(id).waitFor();
      }
      assert.deepEqual(errors, []);
    });
  }
}
