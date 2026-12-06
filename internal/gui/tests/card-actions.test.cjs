// Run with Node's test runner and Playwright on the module path; see README.md.
// neighbads on X: a plugin could show its vendor's banked resets on its
// card, but nothing let the user press one. A plugin's card now names
// buttons of its own (auth.usage's actions), shown where a built-in card's
// are: on the Usage page and in the menu bar panel. A press asks the plugin
// to run it (POST /api/usage/plugin-action {provider, user, id}), never
// anything before the press. An action with a question asks it first, in
// the app's own sheet (no confirm()); Escape or Cancel runs nothing, a
// failure is said and the sheet stays to try again. What came of it is said,
// a page the plugin gives is opened, and the cards are read again. The Usage
// page at 900px and 390px and the panel at 440px; English, Chinese (both),
// Japanese and German; Chromium and WebKit. No backend, the API is faked.
// A plugin may give its words in the window's language too (labels,
// confirms, messages: MiniMax's reset cards, CryptoSarom on X): a Chinese
// window shows them, a Traditional one without its own takes Chinese's,
// and the others keep the plugin's English.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const day = 864e5, base = Date.now();
const windows = [{ name: "5 hours", used: 100, resetsAt: new Date(base + 3600e3).toISOString() }, { name: "7 days", used: 60, resetsAt: new Date(base + 3 * day).toISOString() }];
const ASK = "Spends one of me@fake.example's banked resets.";
const DOWN = "FakeCo's resets are down";
const TOP = "https://fake.example/top-up?acct=me%40fake.example";
const ASK_ZH = "用掉 me@fake.example 存着的一张重置卡。";
const USED_ZH = "额度已重置";
// the use button's words in a window of lang, and what the plugin says after
const useLabel = (lang, left) => (lang.startsWith("zh") ? `用一张重置卡（剩 ${left} 张）` : `Use a banked reset (${left} left)`);
const askIn = (lang) => (lang.startsWith("zh") ? ASK_ZH : ASK);

// left is how many banked resets the plugin's card says are left
function card(left) {
  return {
    provider: "fakeco", name: "FakeCo", icon: "fakeco", user: "me@fake.example", plan: "Pro", kind: "subscription", windows,
    actions: [
      { id: "use-reset", label: `Use a banked reset (${left} left)`, confirm: ASK, labels: { zh: useLabel("zh", left) }, confirms: { zh: ASK_ZH } },
      { id: "top-up", label: "Top up on FakeCo" },
    ],
  };
}

function serve(lang, seen, answer) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsages: ["fakeco"], trayUsageEvery: 3 };
  let left = 3;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") {
      seen.reads++;
      return json([card(left)]);
    }
    if (url.pathname === "/api/usage/plugin-action") {
      const b = JSON.parse(req.postData() || "{}");
      seen.pressed.push(b);
      if (answer.error) return json({ error: answer.error }, 400);
      if (b.id === "use-reset") left--;
      return json(b.id === "top-up" ? { message: "Opening FakeCo's top-up page", url: TOP } : { messages: { zh: USED_ZH } });
    }
    if (url.pathname === "/api/open") {
      seen.opened.push(JSON.parse(req.postData() || "{}").url);
      return json({});
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join(","));
const statusIs = (page, want) => page.waitForFunction((want) => document.querySelector("#status")?.textContent.trim() === want, want, { timeout: 3000 })
  .catch(async () => assert.fail(`the status says ${JSON.stringify(await page.locator("#status").textContent())}, not ${JSON.stringify(want)}`));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a plugin's card actions run on the user's press, asked first when the plugin asks`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const errors = [];

      const run = async (url, viewport, rowSel) => {
        const seen = { reads: 0, pressed: [], opened: [] }, answer = {};
        const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
        await page.route("**/*", serve(lang, seen, answer));
        await page.goto(url);
        if (url.includes("panel")) await page.locator('#ptabs [data-ptab="usage"]').click();
        const w = await page.evaluate((lang) => {
          const tr = (s) => (lang === "en" ? s : I18N[lang]?.[s]);
          return { done: tr("Done"), cancel: tr("Cancel") };
        }, lang);
        for (const [k, v] of Object.entries(w)) assert.ok(v, `${lang} has no words for ${k}`);

        // the plugin's two buttons, in its own words, and nothing pressed
        const row = page.locator(rowSel);
        await row.locator("button").first().waitFor();
        const labels = async () => (await row.locator("button").allTextContents()).map((s) => s.trim());
        assert.deepEqual(await labels(), [useLabel(lang, 3), "Top up on FakeCo"]);
        assert.deepEqual(seen.pressed, [], "nothing runs before the user presses it");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing wider than the page");
        const fits = await row.evaluate((r) => { const b = r.getBoundingClientRect(); return [...r.querySelectorAll("button")].every((n) => { const x = n.getBoundingClientRect(); return x.left >= b.left - 0.5 && x.right <= b.right + 0.5; }); });
        assert.equal(fits, true, "a button runs past its card");
        // a card drawn again (each reading, each poll) has them at once,
        // not a frame later with the card a line short in between
        const again = await page.evaluate(([sel, panel]) => { (panel ? renderPanelQuota : renderQuotas)(); return document.querySelectorAll(sel + " button").length; }, [rowSel, url.includes("panel")]);
        assert.equal(again, 2, "a card drawn again is without its buttons until a later frame");

        // no question: it runs at the press, its page opens, the card reads again
        const reads = seen.reads;
        const top = await scrolls(page);
        await row.locator("button", { hasText: "Top up on FakeCo" }).click();
        await statusIs(page, "me@fake.example · Top up on FakeCo: Opening FakeCo's top-up page");
        assert.deepEqual(seen.pressed, [{ provider: "fakeco", user: "me@fake.example", id: "top-up" }]);
        await expectSoon(() => seen.opened.length === 1, "the plugin's page wasn't opened");
        assert.deepEqual(seen.opened, [TOP]);
        await expectSoon(() => seen.reads > reads, "the cards weren't read again");
        assert.equal(await scrolls(page), top, "the press moved the page");

        // a question: Escape runs nothing
        const ask = page.locator(".card-act-ask");
        const use = row.locator("button", { hasText: useLabel(lang, 3) });
        await use.click();
        await ask.waitFor();
        assert.equal((await ask.locator(".ehead b").textContent()).trim(), useLabel(lang, 3));
        assert.ok((await ask.textContent()).includes(askIn(lang)), "the plugin's question isn't asked in the window's language");
        assert.equal((await ask.locator("button.primary").textContent()).trim(), useLabel(lang, 3));
        assert.ok((await ask.textContent()).includes("me@fake.example"), "the sheet doesn't name the account");
        assert.equal(await page.evaluate(() => { const e = document.querySelector(".card-act-ask").getBoundingClientRect(); return e.right <= innerWidth && e.left >= 0; }), true, "the question fits");
        await page.keyboard.press("Escape");
        await ask.waitFor({ state: "detached" });
        // and Cancel, in the user's language
        await use.click();
        await ask.locator("button", { hasText: w.cancel }).click();
        await ask.waitFor({ state: "detached" });
        assert.equal(seen.pressed.length, 1, "nothing runs before the user says so");

        // the plugin fails: said in its words, the sheet stays to try again
        answer.error = DOWN;
        await use.click();
        await ask.locator("button.primary").click();
        await page.locator("#status.err").waitFor();
        await statusIs(page, "me@fake.example · " + useLabel(lang, 3) + ": " + DOWN);
        assert.equal(await ask.isVisible(), true, "the question stays to try again");

        // it runs: Done when the plugin says nothing, and the card's new reading
        delete answer.error;
        await ask.locator("button.primary").click();
        await ask.waitFor({ state: "detached" });
        await statusIs(page, "me@fake.example · " + useLabel(lang, 3) + ": " + (lang.startsWith("zh") ? USED_ZH : w.done));
        await page.waitForFunction(([sel, want]) => document.querySelector(sel + " button")?.textContent.trim() === want, [rowSel, useLabel(lang, 2)], { timeout: 3000 })
          .catch(async () => assert.fail(`the card still says ${(await labels()).join(", ")}`));
        assert.deepEqual(seen.pressed.map((p) => p.id), ["top-up", "use-reset", "use-reset"]);
        assert.ok(seen.pressed.every((p) => p.provider === "fakeco" && p.user === "me@fake.example"));
        assert.deepEqual(seen.opened, [TOP], "only the page the plugin gave was opened");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `card-actions-${engine}-${lang}-${viewport.width}.png`) });
        await page.context().close();
      };

      for (const width of [900, 390]) await run("http://magpie.test/?view=usage", { width, height: 800 }, ".quota-acts");
      await run("http://magpie.test/?mode=panel", { width: 440, height: 700 }, ".pq-acts");
      assert.deepEqual(errors, []);
    });
  }
}

async function expectSoon(ok, why) {
  for (let i = 0; i < 60 && !ok(); i++) await new Promise((r) => setTimeout(r, 50));
  assert.ok(ok(), why);
}
