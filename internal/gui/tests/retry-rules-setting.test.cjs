// Run with Node's test runner and Playwright on the module path; see README.md.
// #10287 (HeavenZhi on X): retries set by the user, for every request and
// for one provider. Settings › Models › Advanced has "Retries"
// (Default pressed, then 0, 1, 3 and 5), "Retry on" and "Pass to the
// agent", lists of status codes; the fold stays closed while all are
// magpie's own. 5 saves retryCount 5 with the rest of the settings kept,
// Default saves null; a list typed saves as typed. One set opens the fold
// with its value, a count set by hand offered beside the others. A
// provider's editor, under Advanced beside "Ask again in place", has its
// own: "As in Settings" pressed, the lists empty with Settings' as their
// placeholder; set, its Save sends them, and one saved with them opens
// Advanced as saved. Unticking "Ask again in place" hides its count. No
// native select. Every language, wide and narrow, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const strings = [
  "Retries", "Retry on", "Pass to the agent", "Default", "As in Settings", "Times",
  "How many times a failed request is asked again before its agent is told. A refusal of what the request says, or of the account, is never asked again, and a 429 waits no less than magpie's own pause",
  "Status codes asked again, such as 429, 500-599. Empty: magpie's own",
  "Status codes asked again, such as 429, 500-599. Empty: as in Settings",
  "Status codes the agent gets at once, never asked again or sent on",
];
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "glm-5", name: "glm-5", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…agg" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const relay = { ...base, id: "relay", name: "Some Relay", chat: "http://127.0.0.1:8317/v1" };
const ruled = { ...base, id: "ruled", name: "Ruled Relay", chat: "http://127.0.0.1:8318/v1", retryCount: 1, retryCodes: "500-599", passCodes: "429" };

function serve(lang, saved, posts, set) {
  const settings = { lang, theme: "light", redact: true, ...set };
  const state = { agents: [], profiles: [], settings };
  const providers = { providers: [relay, ruled], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        saved.push(JSON.parse(r.request().postData()));
        Object.assign(settings, saved.at(-1));
      }
      return json(settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname.startsWith("/api/provider/") && r.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: r.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) {
    const launch = async (t, name, set, at) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      let page;
      t.after(async () => {
        if (process.env.ARTIFACT_DIR && page) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-retry-rules.png`), fullPage: true });
        }
        await browser.close();
      });
      page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const saved = [], posts = [];
      await page.route("**/*", serve(lang, saved, posts, set));
      if (at === "settings") await watchSettingsReads(page);
      await page.goto(at === "settings" ? "http://magpie.test/?view=settings&tab=models" : "http://magpie.test/?view=providers");
      if (at === "settings") await settingsDrawn(page);
      const w = await page.evaluate((ks) => Object.fromEntries(ks.map((k) => [k, t(k)])), [...strings, "Advanced", "Save", "Ask again in place"]);
      return { page, errors, saved, posts, w };
    };
    // the page's scroll capsule (.view-ends) comes on a frame after a
    // wheel, over the lower right where the row's last button sits at
    // 420px. A wheel there lands on the capsule, not the page, so the
    // button is brought to the middle of the view instead, clear of it.
    const pressed = async (page, loc) => {
      for (let i = 0; ; i++) {
        await reach(page, loc);
        try {
          return await loc.click({ timeout: 1500 });
        } catch (e) {
          if (i === 3) throw e;
          await loc.evaluate((b) => b.scrollIntoView({ block: "center" }));
          await page.waitForTimeout(200);
        }
      }
    };
    const fits = async (loc) => loc.evaluate((e) => {
      const r = e.getBoundingClientRect();
      return r.width > 0 && r.left >= -1 && r.right <= innerWidth + 1;
    });

    test(`${engine} ${lang} ${width}: Settings' retries are magpie's own, and are saved`, async (t) => {
      const { page, errors, saved, w } = await launch(t, "settings-unset", {}, "settings");
      if (lang !== "en") {
        const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
        assert.deepEqual(missing, [], `every string has its ${lang}`);
      }
      const fold = page.locator("#modelsMore");
      const count = page.locator("#modelsMoreList #retryCountRow");
      await count.waitFor({ state: "attached" });
      assert.equal(await fold.evaluate((d) => d.open), false, "the fold stays closed while they are magpie's own");
      await reach(page, fold.locator(":scope > summary"));
      await fold.locator(":scope > summary").click();
      await count.waitFor();
      assert.equal(await count.locator(".name").textContent(), w.Retries);
      assert.equal(await count.locator(".sub").textContent(), w[strings[6]]);
      assert.deepEqual(await count.locator(".segs button").allTextContents(), [w.Default, "0", "1", "3", "5"]);
      assert.equal(await count.locator(".segs button[aria-pressed=true]").textContent(), w.Default);
      assert.equal(await page.locator("#view-settings select").count(), 0, "no native select");
      const press = async (name) => {
        const n = saved.length;
        const b = count.locator(".segs").getByRole("button", { name, exact: true });
        await pressed(page, b);
        for (let i = 0; i < 200 && saved.length === n; i++) await page.waitForTimeout(50);
        return saved.at(-1);
      };
      const five = await press("5");
      assert.equal(five.retryCount, 5);
      assert.equal(five.redact, true, "the rest kept");
      await page.waitForFunction(() => document.querySelector("#retryCountRow .segs button[aria-pressed=true]")?.textContent === "5", null, { timeout: 10000 });
      const back = await press(w.Default);
      assert.ok("retryCount" in back && back.retryCount === null, `Default is magpie's own, sent as null: ${JSON.stringify(back)}`);
      for (const [id, name, sub, key, typed] of [["retryCodesRow", w["Retry on"], w[strings[7]], "retryCodes", "429, 500-599"], ["passCodesRow", w["Pass to the agent"], w[strings[9]], "passCodes", "400-403"]]) {
        const row = page.locator("#modelsMoreList #" + id);
        await row.waitFor();
        assert.equal(await row.locator(".name").textContent(), name);
        assert.equal(await row.locator(".sub").textContent(), sub);
        const f = row.locator("input");
        assert.equal(await f.inputValue(), "");
        await reach(page, f);
        assert(await fits(f), `${id}'s field fits at ${width}`);
        const n = saved.length;
        await f.fill(typed);
        await f.press("Enter");
        for (let i = 0; i < 200 && saved.length === n; i++) await page.waitForTimeout(50);
        assert.equal(saved.at(-1)?.[key], typed, `${key} saved as typed`);
      }
      assert.equal(await fold.evaluate((d) => d.open), true, "the fold stays as the reader left it");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}: Settings' retries set open the fold as saved`, async (t) => {
      const { page, errors } = await launch(t, "settings-set", { retryCount: 7, passCodes: "400" }, "settings");
      const count = page.locator("#modelsMoreList #retryCountRow");
      await count.waitFor({ state: "attached" });
      assert.equal(await page.locator("#modelsMore").evaluate((d) => d.open), true, "the fold opens with them set");
      assert.deepEqual(await count.locator(".segs button").allTextContents().then((x) => x.slice(1)), ["0", "1", "3", "5", "7"], "the count set by hand is offered");
      assert.equal(await count.locator(".segs button[aria-pressed=true]").textContent(), "7");
      assert.equal(await page.locator("#passCodesRow input").inputValue(), "400");
      assert.deepEqual(errors, []);
    });

    const adv = (page) => page.locator(".editor details.advanced");
    const unfold = async (page) => {
      await adv(page).waitFor({ state: "attached" });
      if (!(await adv(page).evaluate((d) => d.open))) await adv(page).locator(":scope > summary").click();
    };
    const save = async (page, posts, w) => {
      const n = posts.length;
      await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
      for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
      return posts.at(-1);
    };

    test(`${engine} ${lang} ${width}: a provider's own retries are Settings' until set`, async (t) => {
      const { page, errors, posts, w } = await launch(t, "provider", { retryCodes: "502, 503" }, "providers");
      await page.locator(".row.provider", { hasText: "Some Relay" }).click();
      await page.locator(".editor .bar").waitFor();
      assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while they are Settings'");
      await unfold(page);
      const seg = page.locator(".editor .segs.retry-count");
      await seg.waitFor();
      assert.deepEqual(await seg.getByRole("button").allTextContents(), [w["As in Settings"], "0", "1", "3", "5"]);
      assert.equal(await seg.locator("button[aria-pressed=true]").textContent(), w["As in Settings"]);
      const retry = page.locator(".editor input.retryCodes"), pass = page.locator(".editor input.passCodes");
      assert.equal(await retry.getAttribute("placeholder"), "502, 503", "Settings' list as the placeholder");
      assert.equal(await pass.getAttribute("placeholder"), w["As in Settings"]);
      assert.equal(await page.locator(".editor select").count(), 0, "no native select");
      await seg.getByRole("button", { name: "3", exact: true }).scrollIntoViewIfNeeded();
      assert(await fits(seg), `the count fits at ${width}`);
      await seg.getByRole("button", { name: "3", exact: true }).click();
      await retry.scrollIntoViewIfNeeded();
      assert(await fits(retry), `the list fits at ${width}`);
      await retry.fill("429, 500-599");
      await pass.fill("400-403");
      // asked again in place off: no count to set
      const again = page.locator(".editor label.tick.retry-in-place input[type=checkbox]");
      await again.scrollIntoViewIfNeeded();
      await again.uncheck();
      assert.equal(await seg.isVisible(), false, "the count is hidden while it isn't asked again in place");
      await again.check();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
      const saved = await save(page, posts, w);
      assert.equal(saved.body.id, "relay");
      assert.equal(saved.body.retryCount, 3);
      assert.equal(saved.body.retryCodes, "429, 500-599");
      assert.equal(saved.body.passCodes, "400-403");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}: a provider saved with its own retries opens Advanced as saved, and goes back to Settings'`, async (t) => {
      const { page, errors, posts, w } = await launch(t, "provider-set", {}, "providers");
      await page.locator(".row.provider", { hasText: "Ruled Relay" }).click();
      await page.locator(".editor .bar").waitFor();
      assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with them set");
      const seg = page.locator(".editor .segs.retry-count");
      await seg.waitFor();
      assert.equal(await seg.locator("button[aria-pressed=true]").textContent(), "1");
      assert.equal(await page.locator(".editor input.retryCodes").inputValue(), "500-599");
      assert.equal(await page.locator(".editor input.passCodes").inputValue(), "429");
      await seg.getByRole("button", { name: w["As in Settings"], exact: true }).scrollIntoViewIfNeeded();
      await seg.getByRole("button", { name: w["As in Settings"], exact: true }).click();
      await page.locator(".editor input.passCodes").fill("");
      const saved = await save(page, posts, w);
      assert.equal(saved.body.retryCount, -1, "As in Settings is sent as -1");
      assert.equal(saved.body.retryCodes, "500-599", "kept");
      assert.equal(saved.body.passCodes, "");
      assert.deepEqual(errors, []);
    });
  }
}
