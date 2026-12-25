// Run with Node's test runner and Playwright on the module path; see README.md.
// How many of a shared group's models are in this magpie: of the models it
// names, its own and those its patterns matched for who shared it. A pattern
// is none of them and is called a pattern, on the card and on the group's
// page (NG_shiyu on X: the market listed patterns under Models and counted
// them). Models left out by name are said as a number, apart from the count.
// A group shared by patterns alone before their models were sent has none to
// count, and is not faint as one with nothing here. On its page each model
// and pattern has its dot, green when it is here now. At 980 and 420 wide, in
// every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const card = (id, title, more) => ({ id, url: `https://usemagpie.ai/g/${id}`, title, author: "ann", version: 1, members: [], routing: "usage", uses: 2, likes: 0, here: 0, of: 0, ...more });
const LONG = "glm-5-preview-20261017";
const CARDS = [
  card("g1", "Named", { members: ["a/x", "custom/y"], here: 1, of: 2 }),
  // shared before the models its patterns match were sent with it
  card("g2", "Whose", { match: ["custom/*"] }),
  card("g3", "Nowhere", { match: ["custom/gpt-*"], models: ["custom/gpt-5.6"], of: 1 }),
  // two providers of who shared it have the same model, by long names
  card("g4", "Everywhere", { match: [`*/${LONG}`], models: [`a/${LONG}`, `bailian-token-plan/${LONG}`], unnamed: 1, here: 2, of: 2 }),
  // the list was read before the user's provider of "c/w" was turned off
  card("g5", "Partly", { members: ["a/x", "b/z", "c/w"], match: ["a/*", "free:custom/*"], models: ["a/v", "custom/u"], unnamed: 12, here: 2, of: 5 }),
];
// what each is here: a member served, one near it picked instead, one of a
// provider that is off, what the patterns matched for who shared it, and
// what they match here
const PLANS = {
  g2: { serves: 0, of: 0, patterns: [{ shared: "custom/*", here: "custom/*", models: 0, gone: true }] },
  g4: { serves: 2, of: 2, unnamed: 1, models: [{ shared: `a/${LONG}`, served: true }, { shared: `bailian-token-plan/${LONG}`, served: true }], patterns: [{ shared: `*/${LONG}`, here: `*/${LONG}`, models: 3 }] },
  g5: { serves: 2, of: 5, unnamed: 12, members: [{ shared: "a/x", here: "a/x", served: true }, { shared: "b/z", here: "a/x", near: "a/x" }, { shared: "c/w", here: "c/w" }],
    models: [{ shared: "a/v", served: true }, { shared: "custom/u" }],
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
    test(`${engine} ${lang}: a shared group's models are counted, and its patterns called patterns`, async (t) => {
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
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `gallery-count-${name}-${engine}-${lang}.png`), animations: "disabled" });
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
        const [comma, patterns, one, twelve] = await page.evaluate(() => [t(", "), t("Patterns"), t("1 more not named"), t("{n} more not named", { n: 12 })]);
        for (const [id, here, of, mem] of [["g1", 1, 2, "x" + comma + "y"], ["g2", 0, 0, patterns + " custom/*"], ["g3", 0, 1, "gpt-5.6"], ["g4", 2, 2, LONG + " · " + one], ["g5", 2, 5, ["x", "z", "w", "v", "u"].join(comma) + " · " + twelve]]) {
          const facts = (await at(id).locator(".rt-gal-facts").innerText()).split("\n").map((s) => s.trim()).filter(Boolean);
          assert.equal(facts.includes(await say(here, of)), of > 0, `${id}: ${facts}`);
          assert.equal(await at(id).locator(".rt-gal-facts .here").count(), of ? 1 : 0, id);
          assert.equal(/(^| )none( |$)/.test(await at(id).getAttribute("class")), of > 0 && !here, id);
          assert.equal((await at(id).locator(".mem").innerText()).trim(), mem, id);
        }
        assert.deepEqual(await past(), [], `${width}: past the window`);
        await shot(String(width));
      }
      // opened, its page has the models, then the patterns under their own
      // name; a dot each
      const none = await page.evaluate(() => t("matches nothing now"));
      const n = (n) => page.evaluate((n) => t(n === 1 ? "1 model" : "{n} models", { n }), n);
      const names = await page.evaluate(() => [t("Models"), t("Patterns")]);
      for (const [id, dots, count, words] of [
        ["g2", [0], null, [none]],
        ["g4", [1, 1, 1], "all", [await n(3)]],
        ["g5", [1, 0, 0, 1, 0, 1, 0], "some", [await n(1), none]],
      ]) {
        await page.setViewportSize({ width: 980, height: 700 });
        await at(id).click();
        await view.locator(".rt-gal-models .to").last().waitFor({ state: "attached" });
        // under its flow, the list is folded
        for (const fold of await view.locator("button.rt-gal-sub").all()) await fold.click();
        await view.locator(".rt-gal-models .to").last().waitFor();
        const p = PLANS[id], rows = [...(p.members || []), ...(p.models || []), ...p.patterns];
        assert.deepEqual((await view.locator(".rt-gal-sub").allTextContents()).map((s) => s.trim()), id === "g2" ? names.slice(1) : names, `${id}: what its lists are called`);
        assert.deepEqual(await view.locator(".rt-gal-models .rt-gimport-note").allInnerTexts(), p.unnamed ? [await page.evaluate((n) => t(n === 1 ? "1 more not named" : "{n} more not named", { n }), p.unnamed)] : [], `${id}: those not named`);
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
        if (count) assert(facts.includes(await say(p.serves, p.of)), `${id}: ${facts}`);
        for (const width of [980, 420]) {
          await page.setViewportSize({ width, height: 700 });
          assert.deepEqual(await past(), [], `${id} at ${width}: past the window`);
          // a model that is here has the row to itself, and what stands under
          // the agent, too long for it, starts at its start
          const cut = await page.evaluate(() => {
            const left = (e) => { const r = document.createRange(); r.selectNodeContents(e); return r.getBoundingClientRect().left; };
            return [...document.querySelectorAll("#view-gallery .rt-gal-models .from:last-child")].filter((e) => e.scrollWidth > e.clientWidth)
              .concat([...document.querySelectorAll("#view-gallery .rt-gf-src small")].filter((e) => left(e) < e.getBoundingClientRect().left - 1)).map((e) => e.textContent);
          });
          assert.deepEqual(cut, [], `${id} at ${width}: names cut short`);
          await shot(`open-${id}-${width}`);
        }
        await page.keyboard.press("Escape");
        await at(id).waitFor();
      }
      assert.deepEqual(errors, []);
    });
  }
}
