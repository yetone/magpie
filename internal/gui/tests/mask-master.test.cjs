// Run with Node's test runner and Playwright on the module path; see README.md.
// Masking's one switch (hgk0x on X: Insights › Masking's Turn off sent
// them to Settings › Privacy & Security, which didn't say whether masking
// as a whole was off, their own words included). The switch is the
// page's first row, on as the masker is: a choice made and masking not
// turned off, the user's own words alone included. Off sends maskingOff
// and nothing else changes: every choice under it is kept, and the
// sections it covers wait out of sight; on again sends maskingOff false,
// and secrets only where nothing was chosen. Every language, Chromium
// and WebKit, a narrow window.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

function serve(lang, box) {
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: box.settings });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const sent = JSON.parse(req.postData());
        box.sent.push(sent);
        // as settingsapi.Merge: a field the page didn't send is kept
        box.settings = { ...box.settings, ...sent };
      }
      return json(box.settings);
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

const ROW = "#maskMasterRow";
const until = async (ok, what) => {
  for (let n = 0; n < 100 && !ok(); n++) await new Promise((r) => setTimeout(r, 50));
  assert(ok(), what);
};
const said = (page, s, vars) => page.evaluate(([s, vars]) => t(s, vars), [s, vars]);
const reads = (page) => page.evaluate((sel) => document.querySelector(`${sel} .segs .opt.on`)?.textContent, ROW);
// the sections the switch covers, shown or not, with their heads
const shown = (page) => page.evaluate(() => Object.fromEntries(["findList", "redactList", "maskActList", "maskTryList", "shareList"].map((id) => {
  const l = document.getElementById(id), h = l.previousElementSibling;
  return [id, !!l.getClientRects().length && !!h.getClientRects().length];
})));
const fits = (page) => page.evaluate((sel) => {
  const l = document.querySelector(sel).getBoundingClientRect();
  const over = [...document.querySelectorAll(`${sel} button, ${sel} .name, ${sel} .sub`)]
    .filter((n) => n.getClientRects().length).filter((n) => { const b = n.getBoundingClientRect(); return b.left < l.left - 1 || b.right > l.right + 1; })
    .map((n) => n.className);
  return { over, page: document.documentElement.scrollWidth > document.documentElement.clientWidth };
}, ROW);

async function open(engine, lang, settings) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 400, height: 1400 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], box = { sent: [], settings: { lang, theme: "light", ...settings } };
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, box));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator(ROW).waitFor();
  await settingsDrawn(page);
  return { browser, page, errors, box };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang} 400px: masking's one switch turns every part of it off and back on`, async (t) => {
      const { browser, page, errors, box } = await open(engine, lang, { redact: true, redactPersonal: true, redactWords: ["Nightjar"] });
      t.after(() => browser.close());
      // first on the page, named Masking, on
      assert.equal(await page.evaluate((sel) => document.querySelector("#setPage-privacy .row") === document.querySelector(sel), ROW), true, "the switch is the page's first row");
      const row = page.locator(ROW);
      assert.equal((await row.locator(".name").textContent()).trim(), await said(page, "Masking"));
      if (lang === "zh") assert.equal((await row.locator(".name").textContent()).trim(), "脱敏");
      assert.equal(await reads(page), await said(page, "On"));
      assert.deepEqual(await shown(page), { findList: true, redactList: true, maskActList: true, maskTryList: true, shareList: true });
      assert.deepEqual(await fits(page), { over: [], page: false }, "the row fits a narrow window");

      // off: masking as a whole, every choice under it kept
      const off = row.locator(".segs .opt").first();
      await reach(page, off);
      await off.click();
      await until(() => box.sent.length === 1, "saved once");
      assert.equal(box.sent[0].maskingOff, true);
      assert.equal(box.sent[0].redact, true, "Mask secrets kept");
      assert.equal(box.sent[0].redactPersonal, true, "Mask personal data kept");
      assert.deepEqual(box.sent[0].redactWords, ["Nightjar"], "the masked words kept");
      await page.waitForFunction((sel) => document.querySelector(`${sel} .sub`), ROW);
      assert.equal(await reads(page), await said(page, "Off"));
      // it says the words go as written too, the reporter's question
      assert.equal(await row.locator(".sub").textContent(), await said(page, "Requests go to vendors as they are, your masked words too"));
      if (lang === "zh") assert.equal(await row.locator(".sub").textContent(), "请求按原样发给厂商，脱敏词也一样");
      assert.deepEqual(await shown(page), { findList: false, redactList: false, maskActList: false, maskTryList: false, shareList: true }, "what it covers waits under it; Sharing stays");
      assert.deepEqual(await fits(page), { over: [], page: false }, "the off row fits a narrow window");
      if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator("#setPage-privacy").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mask-master-off-${engine}.png`) });

      // on again: as it was, nothing else sent on
      const on = row.locator(".segs .opt").last();
      await on.click();
      await until(() => box.sent.length === 2, "saved again");
      assert.equal(box.sent[1].maskingOff, false);
      assert.equal(box.sent[1].redact, true);
      assert.equal(box.sent[1].redactPersonal, true);
      await page.waitForFunction((sel) => !document.querySelector(`${sel} .sub`), ROW);
      assert.equal(await reads(page), await said(page, "On"));
      assert.deepEqual(await shown(page), { findList: true, redactList: true, maskActList: true, maskTryList: true, shareList: true });
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: your own words alone read on, and on with nothing chosen masks secrets`, async (t) => {
    {
      const { browser, page, errors } = await open(engine, "en", { redactWords: ["Nightjar"] });
      t.after(() => browser.close());
      assert.equal(await reads(page), "On", "words alone mask, as masking.Wanted says");
      assert.deepEqual(errors, []);
    }
    const { browser, page, errors, box } = await open(engine, "en", {});
    t.after(() => browser.close());
    assert.equal(await reads(page), "Off", "nothing chosen, nothing masked");
    assert.equal(await page.locator(`${ROW} .sub`).textContent(), "Requests go to vendors as they are");
    // not turned off: the choices stay in sight, to choose from
    assert.equal((await shown(page)).redactList, true);
    await page.locator(`${ROW} .segs .opt`).last().click();
    await until(() => box.sent.length === 1, "saved once");
    assert.equal(box.sent[0].maskingOff, false);
    assert.equal(box.sent[0].redact, true, "on with nothing chosen masks secrets");
    assert.deepEqual(errors, []);
  });

  // saved off, it opens off, the choices out of sight
  test(`${engine}: masking turned off opens off`, async (t) => {
    const { browser, page, errors } = await open(engine, "en", { maskingOff: true, redact: true });
    t.after(() => browser.close());
    assert.equal(await reads(page), "Off");
    assert.equal(await page.locator(`${ROW} .sub`).textContent(), "Requests go to vendors as they are");
    assert.deepEqual(await shown(page), { findList: false, redactList: false, maskActList: false, maskTryList: false, shareList: true });
    assert.deepEqual(errors, []);
  });
}
