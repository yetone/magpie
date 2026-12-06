// Run with Node's test runner and Playwright on the module path; see README.md.
// Sinian__ on X: magpie's models should read grouped by provider in the
// agents' own pickers. Settings › General › Advanced has Provider before
// model names, Off and On: "DeepSeek · DeepSeek V4", which a picker
// sorting by name keeps together. On posts settings/plain-names with mode
// first; Provider in model names above then lights none of its three, and
// Off posts the mode that row had, kept for it. It and Model IDs as names
// turn each other off, and a pick in Provider in model names turns it
// off. Saved on, the fold is open when Settings is. Neither click scrolls
// the page, and the row fits wide and narrow. Every language, Chromium
// and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const words = {
  en: { name: "Provider before model names", off: "Off", on: "On", own: "Not on names I set" },
  zh: { name: "供应商写在模型名前", off: "关闭", on: "开启", own: "自定义名称不带供应商" },
  "zh-TW": { name: "供應商寫在模型名稱前", off: "關閉", on: "開啟", own: "自定義名稱不帶供應商" },
  ja: { name: "プロバイダをモデル名の前に", off: "オフ", on: "オン", own: "自分で付けた名前には付けない" },
  de: { name: "Anbieter vor dem Modellnamen", off: "Aus", on: "An", own: "Nicht bei eigenen Namen" },
};

// what provider.SetSuffixMode keeps: first or id over the other two,
// which stay, and never both
function server(lang, posted, start) {
  let cur = { lang, theme: "light", searchVendors: [], searchAPIs: [], plainOwnNames: true, ...start };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur });
    if (url.pathname === "/api/settings/plain-names") {
      const body = req.postDataJSON();
      posted.push(body);
      cur = body.mode === "id" ? { ...cur, idNames: true, providerFirst: false } : body.mode === "first" ? { ...cur, idNames: false, providerFirst: true }
        : { ...cur, idNames: false, providerFirst: false, plainNames: body.mode === "off", plainOwnNames: body.mode === "own" };
      return json(cur);
    }
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [], pools: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, posted, start, name) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 900, height: 600 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}-provider-first.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, posted, start));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=general");
  await settingsDrawn(page);
  await page.locator("#firstNamesSegs .opt").first().waitFor({ state: "attached" });
  return { page, errors };
}

const lit = (page, sel) => page.locator(sel + " .opt.on").evaluateAll((os) => os.map((o) => o.textContent.trim()));
const view = (page) => page.locator("#view-settings").evaluate((v) => v.scrollTop);
const settle = (page) => page.waitForFunction(() => prefsBusy === 0);
// a frame drawn at the new size: the tab bar fits itself to it in one
const frames = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: Provider before model names, under General's Advanced`, async (t) => {
      const posted = [];
      const { page, errors } = await open(t, engine, lang, posted, {}, "off");
      const more = page.locator("#generalMore");
      assert.equal(await more.evaluate((d) => d.open), false, "the fold is closed while it is off");
      await more.locator("summary").click();
      const row = page.locator("#firstNamesRow");
      await row.waitFor();
      assert.equal((await row.locator(".name").textContent()).trim(), w.name);
      assert.equal(await row.locator(".sub").count(), 0, "no line under it");
      assert.deepEqual(await lit(page, "#firstNamesSegs"), [w.off]);
      assert.deepEqual(await lit(page, "#plainNamesSegs"), [w.own]);

      // the row fits, wide and narrow
      for (const width of [900, 560]) {
        await page.setViewportSize({ width, height: 600 });
        await frames(page);
        const r = await row.boundingBox(), s = await page.locator("#firstNamesSegs .segs").boundingBox();
        assert(s.x >= r.x - 0.5 && s.x + s.width <= r.x + r.width + 0.5, `${width}px: the options overflow the row`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, `${width}px: the page scrolls sideways`);
      }
      await page.setViewportSize({ width: 900, height: 600 });
      await frames(page);

      // On: posted as first; Provider in model names lights none; nothing moves.
      // The row is brought into sight by a real wheel at the 900px layout,
      // as plain-names does: the app puts back a scroll the reader didn't
      // make, so a scrollIntoView, or Playwright's own scroll to the row
      // before its click, could be undone around the click (60 to 68px
      // under load on mote).
      await page.waitForLoadState("networkidle");
      await page.waitForFunction(() => innerWidth === 900);
      const box = await page.locator("#view-settings").boundingBox();
      await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      const top = () => row.evaluate((e) => e.getBoundingClientRect().top);
      for (let i = 0; i < 40 && (await top()) > 240; i++) { await page.mouse.wheel(0, 100); await page.waitForTimeout(30); }
      await frames(page);
      const seen = await row.boundingBox();
      assert(seen.y >= 0 && seen.y + seen.height <= 600, `the row is in sight before the click (${seen.y})`);
      const before = await view(page);
      await row.locator(".opt", { hasText: w.on }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.on }).waitFor();
      await settle(page);
      assert.deepEqual(posted, [{ mode: "first" }]);
      assert.deepEqual(await lit(page, "#plainNamesSegs"), [], "a mode lit under first");
      assert.deepEqual(await lit(page, "#idNamesSegs"), [w.off]);
      assert.equal(await more.evaluate((d) => d.open), true, "the fold closed on the redraw");
      assert.equal(await view(page), before, "On scrolled the page");

      // Off: back to the mode the row above had
      await page.locator("#firstNamesSegs .opt", { hasText: w.off }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.off }).waitFor();
      await settle(page);
      assert.deepEqual(posted, [{ mode: "first" }, { mode: "own" }]);
      assert.equal(await page.locator("#plainNamesSegs .opt.on").count(), 1);
      assert.equal(await view(page), before, "Off scrolled the page");

      // IDs turn it off, and it turns IDs off; Off then gives the row
      // above's mode, not IDs
      await page.locator("#firstNamesSegs .opt", { hasText: w.on }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.on }).waitFor();
      await settle(page);
      await page.locator("#idNamesSegs .opt", { hasText: w.on }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.off }).waitFor();
      await settle(page);
      assert.deepEqual(posted.at(-1), { mode: "id" });
      assert.deepEqual(await lit(page, "#idNamesSegs"), [w.on]);
      await page.locator("#firstNamesSegs .opt", { hasText: w.on }).click();
      await page.locator("#idNamesSegs .opt.on", { hasText: w.off }).waitFor();
      await settle(page);
      assert.deepEqual(posted.at(-1), { mode: "first" });
      await page.locator("#firstNamesSegs .opt", { hasText: w.off }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.off }).waitFor();
      await settle(page);
      assert.deepEqual(posted.at(-1), { mode: "own" });

      // a pick in Provider in model names turns it off
      await page.locator("#firstNamesSegs .opt", { hasText: w.on }).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.on }).waitFor();
      await settle(page);
      await page.locator("#plainNamesSegs .opt").nth(2).click();
      await page.locator("#firstNamesSegs .opt.on", { hasText: w.off }).waitFor();
      assert.deepEqual(posted.at(-1), { mode: "on" });
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: saved on, Advanced opens with it`, async (t) => {
      const { page, errors } = await open(t, engine, lang, [], { providerFirst: true }, "on");
      assert.equal(await page.locator("#generalMore").evaluate((d) => d.open), true);
      assert.deepEqual(await lit(page, "#firstNamesSegs"), [w.on]);
      assert.deepEqual(await lit(page, "#idNamesSegs"), [w.off]);
      assert.deepEqual(await lit(page, "#plainNamesSegs"), []);
      assert.deepEqual(errors, []);
    });
  }
}
