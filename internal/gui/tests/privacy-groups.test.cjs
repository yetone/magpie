// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings' rule packs (magpie.privacyRules): under Mask personal data,
// while it is on, a group for each plugin with a switch for the group and
// one for each kind under it, showing the user's choice or the kind's
// default; a click saves those kinds with the rest of the settings as they
// were.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const groups = [{
  id: "plugin:pack",
  name: "Pack",
  categories: [
    { id: "plugin:pack:uscc", name: "USCC", summary: "Company codes", on: false },
    { id: "plugin:pack:plate", name: "Plate", on: true },
  ],
}, {
  id: "plugin:other",
  name: "Other",
  summary: "Other rules",
  categories: [{ id: "plugin:other:code", name: "Code", on: false }],
}, {
  id: "plugin:broken",
  name: "Broken",
  error: "Missing launcher",
  categories: null,
}];

function serve(lang, personal, saved) {
  const kinds = { ssn: false, ip: true, "plugin:pack:plate": true };
  const settings = () => ({ lang, theme: "light", redact: true, redactPersonal: personal, redactKinds: kinds, privacyGroups: groups });
  const state = { agents: [], profiles: [], settings: settings() };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        saved.push(body);
        return json({ ...settings(), ...body });
      }
      return json(settings());
    }
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, personal, width = 1100, lang = "en") {
  const saved = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, personal, saved));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=privacy");
  await page.locator("#redactList .row").first().waitFor();
  await settingsDrawn(page);
  return { browser, page, errors, saved };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a rule pack is a group with a switch each`, async (t) => {
    const { browser, page, errors, saved } = await open(engine, true);
    t.after(() => browser.close());
    const group = page.locator('#redactList .row.redact-kind[data-redact="plugin:pack"]');
    await group.waitFor();
    assert.equal(await group.locator(".name").textContent(), "Pack");
    assert.equal(await group.locator(".sub").textContent(), "USCC · Plate");
    // one of its kinds is on, so the group is on
    assert.equal(await group.locator(".segs .opt.on").getAttribute("data-seg"), "on");
    const uscc = page.locator('#redactList .row.redact-kind[data-redact="plugin:pack:uscc"]');
    assert.equal(await uscc.locator(".sub").textContent(), "Company codes");
    assert.equal(await uscc.locator(".segs .opt.on").getAttribute("data-seg"), "off");

    // a kind alone: that kind is saved, the rest as they were
    const firstSave = page.waitForResponse((response) => response.url().endsWith("/api/settings") && response.request().method() === "POST");
    await uscc.locator('.segs .opt[data-seg="on"]').click();
    await firstSave;
    await page.waitForFunction(() => document.querySelector('#redactList .row.redact-kind[data-redact="plugin:pack:uscc"] .segs .opt.on')?.dataset.seg === "on");
    assert.equal(saved.length, 1, "one save");
    assert.deepEqual(saved[0].redactKinds, { ssn: false, ip: true, "plugin:pack:plate": true, "plugin:pack:uscc": true });
    assert.equal(saved[0].redactPersonal, true);

    // the group's switch sets every kind under it
    const secondSave = page.waitForResponse((response) => response.url().endsWith("/api/settings") && response.request().method() === "POST");
    await group.locator('.segs .opt[data-seg="off"]').click();
    await secondSave;
    await page.waitForFunction(() => document.querySelector('#redactList .row.redact-kind[data-redact="plugin:pack"] .segs .opt.on')?.dataset.seg === "off");
    assert.equal(saved.length, 2, "one more save");
    assert.deepEqual(saved[1].redactKinds, { ssn: false, ip: true, "plugin:pack:plate": false, "plugin:pack:uscc": false });
    assert.deepEqual(errors, []);
  });

  test(`${engine}: summaries and read-only errors on a narrow page`, async (t) => {
    const { browser, page, errors, saved } = await open(engine, true, 420);
    t.after(() => browser.close());
    const other = page.locator('#redactList [data-redact="plugin:other"]');
    assert.equal(await other.locator(".sub").textContent(), "Other rules");
    const broken = page.locator('#redactList [data-redact="plugin:broken"]');
    assert.equal(await broken.locator(".sub.err").textContent(), "Missing launcher");
    assert.equal(await broken.locator(".segs, button").count(), 0);
    assert.deepEqual(saved, []);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: no groups while personal data isn't masked`, async (t) => {
    const { browser, page, errors } = await open(engine, false);
    t.after(() => browser.close());
    await page.locator("#redactList .row", { hasText: "Mask personal data" }).waitFor();
    assert.equal(await page.locator('#redactList .row.redact-kind[data-redact^="plugin:"]').count(), 0);
    assert.deepEqual(errors, []);
  });

  // the groups' names are the plugin's; what magpie draws around them is
  // in each language, and fits a narrow page in every one
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine}: ${lang}: groups fit a narrow page`, async (t) => {
      const { browser, page, errors, saved } = await open(engine, true, 420, lang);
      t.after(() => browser.close());
      const group = page.locator('#redactList .row.redact-kind[data-redact="plugin:pack"]');
      await group.waitFor();
      assert.equal(await group.locator(".segs .opt").count(), 2);
      for (const id of ["plugin:pack", "plugin:pack:uscc", "plugin:pack:plate", "plugin:other", "plugin:broken"]) {
        const row = page.locator(`#redactList .row.redact-kind[data-redact="${id}"]`);
        const over = await row.evaluate((r) => {
          const box = r.getBoundingClientRect();
          return [...r.querySelectorAll("*")].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.right > box.right + 1 || b.left < box.left - 1); }).map((e) => e.className);
        });
        assert.deepEqual(over, [], `${id} spills out of its row`);
      }
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "the page scrolls sideways");
      assert.deepEqual(saved, []);
      assert.deepEqual(errors, []);
    });
  }
}
