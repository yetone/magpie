// Run with Node's test runner and Playwright on the module path; see README.md.
// An API's own price rate (@iXerol on X: one router's key serves OpenAI's
// and Google's models, each maker's at its own rate, told apart by the API
// asked). A provider with two APIs or more has a line for each under
// Advanced, beside its Price rate; one left empty shows the provider's
// rate as its placeholder. Save posts the APIs that have one, {} when none
// has, and refuses a rate that is 0, out of range or has more than three
// decimals before anything is posted. A provider of one API has no lines
// and posts none, so the server keeps what it had. In every language, and
// the lines fit a narrow window. ARTIFACT_DIR keeps a Chinese screenshot
// from each engine. Drawing the lines changes nothing: an editor opened
// and left untouched asks no Discard (@iXerol on X), at any width, beside
// every other rate field drawn once its module loads; a rate typed does.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const unfold = async (page) => {
  const adv = page.locator(".editor details.advanced");
  await adv.waitFor({ state: "attached" });
  if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
};
const base = {
  icon: "generic", chat: "https://router.example.com/v1", responses: "", anthropic: "", gemini: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [{ id: "aaaaaaaaaa", masked: "sk-…one", active: true, on: true }],
  balanceToken: { takes: false, set: false }, proxy: "", maxConcurrency: null,
};
const router = { ...base, id: "router", name: "Router", gemini: "https://router.example.com/v1beta", rateEndpoints: ["chat", "gemini"], endpointPriceRates: { gemini: 0.5 } };
const fresh = { ...base, id: "fresh", name: "Fresh", anthropic: "https://fresh.example.com", rateEndpoints: ["chat", "anthropic"] };
const single = { ...base, id: "single", name: "Single" };
const key = (id, name) => ({ id, name, masked: `sk-…${id.slice(0, 3)}`, active: id === "aaaaaaaaaa", on: true });
// every rate field the editor draws late: an API's, a key's, the top-up
// rate's with its factors and hours, the rate windows, and billing
const full = { ...base, id: "full", name: "Full", anthropic: "https://full.example.com", gemini: "https://full.example.com/v1beta",
  rateEndpoints: ["chat", "anthropic", "gemini"], endpointPriceRates: { chat: 0.9, gemini: 1.2 }, priceRate: 0.8, billing: "payg",
  keyList: [key("aaaaaaaaaa", "Cheap"), key("bbbbbbbbbb", "Pro")], keyPriceRates: { bbbbbbbbbb: 0.3 }, topUpRate: 0.07, rateReadHours: 3,
  keyGroupRates: { aaaaaaaaaa: 1, bbbbbbbbbb: 2.5 }, keyRateFactors: { aaaaaaaaaa: 1.5 },
  rateWindows: [{ days: [1, 2, 3, 4, 5], start: "09:00", end: "18:00", rate: 3 }] };

function serve(lang, posts) {
  const providers = { providers: [router, fresh, single, full], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const strings = ["Save", "Price rate per API", "Price rate of {user}", "OpenAI compatible", "Gemini compatible",
  "Price rate of {user}: a number above 0 up to 1000, at most three decimals"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    const open = async (t, name, width = 900) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posts = [];
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: name }).click();
      await page.locator(".editor details.advanced").waitFor({ state: "attached" });
      await page.waitForTimeout(300);
      const w = await page.evaluate(([lang, strings]) => Object.fromEntries(strings.map((s) => [s, lang === "en" ? s : I18N[lang]?.[s]])), [lang, strings]);
      return { page, errors, posts, w };
    };
    const saveButton = async (page) => page.locator(".editor .bar").getByRole("button", { name: await page.evaluate((lang) => lang === "en" ? "Save" : I18N[lang].Save, lang), exact: true });
    const rate = (page, ep) => page.locator(`.editor .ep-rate[data-ep="${ep}"] input.ep-price-rate`);
    const save = async (page, posts) => {
      const n = posts.length;
      await (await saveButton(page)).click();
      for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
      return posts.at(-1);
    };

    test(`${engine} ${lang}: each API gets its own price rate, the rest the provider's`, async (t) => {
      const { page, errors, posts, w } = await open(t, "Router");
      for (const s of strings) assert(w[s], `${s} has its ${lang}`);
      assert(await page.locator(".editor details.advanced").evaluate((d) => d.open), "an API's own rate opens Advanced");
      assert.equal(await page.locator(".editor label", { hasText: w["Price rate per API"] }).count(), 1);
      assert.equal(await page.locator(".editor .ep-rate").count(), 2);
      assert.equal(await page.locator(".editor .ep-rate .who").first().textContent(), w["OpenAI compatible"]);
      assert.equal(await page.locator(".editor .ep-rate .who").last().textContent(), w["Gemini compatible"]);
      assert.equal(await rate(page, "gemini").inputValue(), "0.5");
      assert.equal(await rate(page, "chat").inputValue(), "");
      assert.equal(await rate(page, "chat").getAttribute("placeholder"), "1", "the official price when the provider has no rate");
      assert.equal(await rate(page, "gemini").getAttribute("aria-label"), w["Price rate of {user}"].replace("{user}", w["Gemini compatible"]));
      if (process.env.ARTIFACT_DIR && lang === "zh") {
        await page.locator(".editor .ep-rates").scrollIntoViewIfNeeded();
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `endpoint-price-rate-${engine}.png`) });
      }

      // the provider's rate is what an empty API shows
      await page.locator(".editor input.price-rate").fill("0.8");
      assert.equal(await rate(page, "chat").getAttribute("placeholder"), "0.8");

      const bad = w["Price rate of {user}: a number above 0 up to 1000, at most three decimals"].replace("{user}", w["OpenAI compatible"]);
      for (const v of ["0", "0.1234", "1001", "-1", "abc"]) {
        await rate(page, "chat").fill(v);
        await (await saveButton(page)).click();
        await page.locator(".editor .editor-error").waitFor();
        assert.equal(await page.locator(".editor .editor-error").textContent(), bad, v);
        assert.equal(posts.length, 0, `${v} is not posted`);
      }
      // a comma for the decimal point, as some keyboards type it
      await rate(page, "chat").fill("1,25");
      let saved = await save(page, posts);
      assert.equal(saved.action, "save");
      assert.equal(saved.body.priceRate, 0.8);
      assert.deepEqual(saved.body.endpointPriceRates, { chat: 1.25, gemini: 0.5 });

      await page.locator(".row.provider", { hasText: "Router" }).click();
      await unfold(page);
      await rate(page, "gemini").fill("");
      saved = await save(page, posts);
      assert.deepEqual(saved.body.endpointPriceRates, {}, "every API back on the provider's rate is {}, not left out");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: no API rated keeps Advanced shut, and a rate typed is posted`, async (t) => {
      const { page, errors, posts } = await open(t, "Fresh");
      assert(!(await page.locator(".editor details.advanced").evaluate((d) => d.open)), "nothing under Advanced is set");
      await unfold(page);
      assert.equal(await page.locator(".editor .ep-rate").count(), 2);
      await rate(page, "anthropic").fill("2");
      const saved = await save(page, posts);
      assert.deepEqual(saved.body.endpointPriceRates, { anthropic: 2 });
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: one API has no lines and posts none`, async (t) => {
      const { page, errors, posts } = await open(t, "Single");
      await unfold(page);
      await page.locator(".editor input.price-rate").waitFor();
      assert.equal(await page.locator(".editor .ep-rates").count(), 0);
      const saved = await save(page, posts);
      assert(!Object.hasOwn(saved.body, "endpointPriceRates"), "the server keeps what it had");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the lines fit a narrow window`, async (t) => {
      const { page, errors } = await open(t, "Router", 420);
      await unfold(page);
      for (const ep of ["chat", "gemini"]) {
        const line = page.locator(`.editor .ep-rate[data-ep="${ep}"]`);
        await line.scrollIntoViewIfNeeded();
        const [l, b, who] = await Promise.all([line.boundingBox(), rate(page, ep).boundingBox(), line.locator(".who").boundingBox()]);
        assert(b.x + b.width <= l.x + l.width + 0.5, `${ep}'s box inside its line`);
        assert(who.x + who.width <= b.x + 0.5, `${ep}'s name clear of its box`);
        assert(b.width >= 60, `${ep}'s box wide enough to type in: ${b.width}`);
      }
      assert.deepEqual(errors, []);
    });

    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}: an editor left untouched asks no Discard; a rate typed does`, async (t) => {
        const { page, errors, posts } = await open(t, "Router", width);
        const modal = page.locator("#modal"), ask = page.getByRole("alertdialog");
        // every late field drawn, as the reader sees the editor
        const drawn = async (name) => {
          await page.locator(".editor input.ep-price-rate").first().waitFor({ state: "attached" });
          if (name === "Full") {
            await page.locator(".editor input.key-rate-factor").first().waitFor({ state: "attached" });
            await page.locator(".editor .rate-windows > *").first().waitFor({ state: "attached" });
          }
          await page.waitForTimeout(100);
        };
        const leave = async (asked) => {
          await page.keyboard.press("Escape");
          await Promise.race([modal.waitFor({ state: "hidden" }), ask.waitFor()]);
          assert.equal(await ask.count(), asked ? 1 : 0, asked ? "Discard asked" : "no Discard asked");
        };
        await drawn("Router");
        await leave(false);
        for (const name of ["Fresh", "Full", "Router"]) {
          await page.locator(".row.provider", { hasText: name }).click();
          await drawn(name);
          await leave(false);
        }
        // Advanced unfolded and the lines on screen, still nothing changed
        await page.locator(".row.provider", { hasText: "Full" }).click();
        await unfold(page);
        await drawn("Full");
        await rate(page, "gemini").scrollIntoViewIfNeeded();
        assert.equal(await rate(page, "gemini").inputValue(), "1.2");
        await page.locator(".editor .bar .ed-cancel").click();
        await Promise.race([modal.waitFor({ state: "hidden" }), ask.waitFor()]);
        assert.equal(await ask.count(), 0, "Close asks no Discard");
        // a rate typed is a change
        await page.locator(".row.provider", { hasText: "Router" }).click();
        await unfold(page);
        await rate(page, "chat").fill("2");
        await rate(page, "chat").blur();
        await leave(true);
        assert.equal(posts.length, 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
