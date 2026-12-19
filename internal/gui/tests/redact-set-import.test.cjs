// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Privacy & Security's All masking settings (eachg0 on X: magpies on a LAN
// that forward through one magpie mask once only when their masking
// settings match, and only the words could be copied over; Sync & Backup
// brought every other setting along). Copy puts the whole set, as the
// server writes it, on the clipboard; Import… opens a box that takes it
// back and sends it to /api/masking/import whole, and the page then draws
// what was imported. Text that isn't a set imports nothing; a refusal
// says why, in the reader's language, and keeps what was pasted. The
// fingerprint's start shows beside the name, the same on two magpies that
// mask alike. Every language, Chromium and WebKit, narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

const setOf = (s) => JSON.stringify({
  kind: "magpie-masking", version: 1, redact: !!s.redact, shape: false, personal: !!s.redactPersonal, kinds: {},
  words: s.redactWords || [], anyCase: false, whole: !!s.redactWordsWhole, rules: [], actions: {}, allow: s.redactAllow || [],
  model: { on: false, name: "", scores: {} },
}, null, 2);
const printOf = (s) => (s.redactWords || []).length ? ("ab12cd34" + (s.redactWords || []).join("").length).padEnd(64, "0") : "";
const withSet = (s) => ({ ...s, maskingSet: setOf(s), maskingPrint: printOf(s) });

function serve(lang, box) {
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: box.settings });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") box.settings = withSet(JSON.parse(req.postData()));
      return json(box.settings);
    }
    if (url.pathname === "/api/masking/import") {
      const text = req.postDataJSON().text;
      box.imported.push(text);
      if (box.refuse) return r.fulfill({ status: 400, json: { error: box.refuse } });
      const j = JSON.parse(text);
      box.settings = withSet({ ...box.settings, redact: j.redact, redactPersonal: j.personal, redactWords: j.words, redactWordsWhole: j.whole, redactAllow: j.allow });
      return json(box.settings);
    }
    if (url.pathname === "/api/copy") {
      box.copied.push(req.postDataJSON().text);
      return json({});
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const ROW = "#maskSetRow";
const until = async (ok, what) => {
  for (let n = 0; n < 100 && !ok(); n++) await new Promise((r) => setTimeout(r, 50));
  assert(ok(), what);
};
const said = (page, s, vars) => page.evaluate(([s, vars]) => t(s, vars), [s, vars]);
const words = (page) => page.evaluate(() => [...document.querySelectorAll('.word-list[data-list="words"] input[data-word]')].map((i) => i.dataset.word));
// nothing in the row past its section's edge, and no sideways scroll
const fits = (page) => page.evaluate((sel) => {
  const l = document.querySelector(sel).getBoundingClientRect();
  const over = [...document.querySelectorAll(`${sel} button, ${sel} textarea, ${sel} .hint, ${sel} .name, ${sel} .sub`)]
    .filter((n) => n.getClientRects().length).filter((n) => { const b = n.getBoundingClientRect(); return b.left < l.left - 1 || b.right > l.right + 1; })
    .map((n) => n.className);
  return { over, page: document.documentElement.scrollWidth > document.documentElement.clientWidth };
}, ROW);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang} 400px: every masking setting is copied out and imported whole`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 400, height: 1400 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      const box = { imported: [], copied: [], refuse: "",
        settings: withSet({ lang, theme: "light", redact: true, redactPersonal: false, redactWords: ["Nightjar"], redactAllow: [] }) };
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, box));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=settings&tab=privacy");
      await page.locator(ROW).waitFor();
      await settingsDrawn(page);

      // one row, after every setting it copies, named in the reader's words,
      // with the fingerprint's start; nothing native
      const row = page.locator(ROW);
      assert.equal(await page.locator(`#maskActList > ${ROW}`).count(), 1, "the row is in When a value is found");
      assert.equal(await page.evaluate((sel) => document.querySelector(sel) === document.querySelector("#maskActList").lastElementChild, ROW), true, "last in its section");
      assert.equal((await row.locator(".name").textContent()).trim(), await said(page, "All masking settings"));
      if (lang === "zh") assert.equal((await row.locator(".name").textContent()).trim(), "全部脱敏设置");
      assert.equal(await row.locator(".mask-print").textContent(), box.settings.maskingPrint.slice(0, 8));
      assert.equal(await row.locator("select").count(), 0);
      const area = row.locator("textarea.word-import-in");
      assert.equal(await area.isVisible(), false, "the import box is closed at first");
      assert.deepEqual(await fits(page), { over: [], page: false }, "the row fits a narrow window");

      // Copy: the set as the server wrote it
      const copy = row.locator(".word-copy");
      assert.equal((await copy.textContent()).trim(), await said(page, "Copy"));
      await reach(page, copy);
      await copy.click();
      await until(() => box.copied.length === 1, "copied once");
      assert.equal(box.copied[0], box.settings.maskingSet);
      await page.waitForFunction((want) => document.querySelector("#status").textContent === want, await said(page, "Masking settings copied"));

      // the other magpie's set: other words, Never mask, whole-word on
      const theirs = setOf({ redact: true, redactPersonal: true, redactWords: ["Kestrel", "Osprey"], redactWordsWhole: true, redactAllow: ["ops@company.com"] });
      const open = row.locator(".word-import-open");
      assert.equal((await open.textContent()).trim(), await said(page, "Import…"));
      await reach(page, open);
      await open.click();
      await page.waitForFunction((sel) => document.activeElement?.matches(`${sel} textarea.word-import-in`), ROW);
      assert.deepEqual(await fits(page), { over: [], page: false }, "the open box fits a narrow window");
      if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator("#maskActList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mask-set-${engine}.png`) });

      // text that isn't a set: said, and Import can't be pressed
      const count = row.locator(".word-import-count");
      const go = row.locator(".word-import-bar button.primary");
      await area.fill("Kestrel\nOsprey");
      assert.equal(await count.textContent(), await said(page, "Not masking settings as Copy writes them"));
      assert.equal(await go.isDisabled(), true);
      await area.fill(theirs);
      assert.equal(await count.textContent(), await said(page, "Replaces this magpie's masking settings"));
      assert.equal(await go.isDisabled(), false);

      // a redraw keeps the box open with what it holds
      await page.evaluate(() => renderSettings());
      await row.locator("textarea.word-import-in").waitFor({ state: "visible" });
      assert.equal(await area.inputValue(), theirs);
      assert.equal(box.imported.length, 0, "typing in the box imports nothing");

      // a refusal: said in the reader's words, the box and its text kept
      box.refuse = "a masked word is empty, so nothing was imported";
      await reach(page, go);
      await go.click();
      await until(() => box.imported.length === 1, "sent once");
      const why = await said(page, box.refuse);
      if (lang !== "en") assert.notEqual(why, box.refuse, "the refusal has the reader's words");
      await page.waitForFunction((want) => document.querySelector("#maskSetRow .word-import-count")?.textContent === want, why);
      assert.equal(await area.inputValue(), theirs);
      assert.deepEqual(await words(page), ["Nightjar"], "nothing was imported");

      // imported: the whole text sent once, and the page draws the result
      box.refuse = "";
      await area.press(process.platform === "darwin" ? "Meta+Enter" : "Control+Enter");
      await until(() => box.imported.length === 2, "sent again");
      assert.equal(box.imported[1], theirs);
      await page.waitForFunction(() => JSON.stringify([...document.querySelectorAll('.word-list[data-list="words"] input[data-word]')].map((i) => i.dataset.word)) === '["Kestrel","Osprey"]');
      await page.waitForFunction((want) => document.querySelector("#status").textContent === want, await said(page, "Masking settings imported"));
      assert.equal(await area.isVisible(), false, "the box closes once imported");
      assert.equal(await row.locator(".mask-print").textContent(), box.settings.maskingPrint.slice(0, 8), "the new fingerprint is shown");
      const allow = await page.evaluate(() => [...document.querySelectorAll('.word-list[data-list="allow"] input[data-word]')].map((i) => i.dataset.word));
      assert.deepEqual(allow, ["ops@company.com"]);

      // Escape closes the box and sends nothing
      await open.click();
      await area.fill(theirs);
      await area.press("Escape");
      assert.equal(await area.isVisible(), false);
      assert.equal(box.imported.length, 2, "closing sends nothing");

      // what was imported is drawn again on the next load
      await page.reload();
      await page.locator(ROW).waitFor();
      await settingsDrawn(page);
      assert.deepEqual(await words(page), ["Kestrel", "Osprey"]);
      assert.deepEqual(errors, []);
    });
  }
}
