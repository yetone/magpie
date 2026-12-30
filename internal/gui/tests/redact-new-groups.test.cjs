// Run with Node's test runner and Playwright on the module path; see README.md.
// How a new routing group starts masked (bxgz233 on X, who makes groups
// often and set Masking by hand in each). Settings › Privacy & Security
// has one quiet row for it under Advanced, New routing groups, in the
// group editor's own words: Follow providers until Always masked is
// picked, which saves redactNewGroups and nothing else of the page. It is
// out of sight while nothing is masked or routing groups are off. The
// new-group editor then shows Always masked already chosen: untouched it
// saves so, and Follow providers picked there is saved as picked. With the
// setting off an untouched editor says nothing of masking, so the gateway
// goes by the setting as it is then; a group there is says what it has.
// In every language, Chromium and WebKit, in a wide window and a narrow
// one. `ARTIFACT_DIR` keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const words = {
  en: { row: "New routing groups", follow: "Follow providers", on: "Always masked" },
  zh: { row: "新建的路由组", follow: "跟随各供应商", on: "始终脱敏" },
  "zh-TW": { row: "新增的路由組", follow: "跟隨各供應商", on: "一律脫敏" },
  ja: { row: "新しいルーティンググループ", follow: "プロバイダに従う", on: "常にマスクする" },
  de: { row: "Neue Weiterleitungsgruppen", follow: "Den Anbietern folgen", on: "Immer maskiert" },
  ko: { row: "새 라우팅 그룹", follow: "Provider 설정 따르기", on: "항상 마스킹" },
};
const models = [{ id: "rl/glm-5", name: "glm-5", provider: "rl", providerName: "Relay", icon: "generic" }];

function serve(lang, over, saved, posts) {
  let settings = { lang, theme: "light", redact: true, redactPersonal: true, redactWords: ["Nightjar"], imageReader: "Vision", ...over };
  const groups = () => ({
    models, pools: [], accounts: {}, gatewayKeys: [], deciders: [], templates: [],
    defaults: { sink: false, firstToken: 0, patience: 0, redact: !!settings.redactNewGroups },
    groups: [{ id: "work", name: "Work", members: ["rl/glm-5"], routing: "", ready: true, accounts: [], memberInfo: [{ id: "rl/glm-5", ready: true }] }],
  });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, featuresOff: over.featuresOff || [] })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") {
      if (r.request().method() === "POST") {
        const body = JSON.parse(r.request().postData());
        saved.push(body);
        settings = { ...settings, ...body, imageReader: "Vision" };
      }
      return json(settings);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

async function open(t, engine, lang, width, view, over = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1500 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${t.name.replace(/[^\w-]+/g, "_").slice(0, 90)}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], saved = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, over, saved, posts));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=" + view);
  return { page, errors, saved, posts };
}

const privacy = async (page) => {
  await page.locator("#redactList .row").first().waitFor({ state: "attached" }); // out of sight with masking off
  await settingsDrawn(page);
  await page.locator("#privacyMoreList > .row").first().waitFor({ state: "attached" });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: New routing groups under Privacy's Advanced`, async (t) => {
        const { page, errors, saved } = await open(t, engine, lang, width, "settings&tab=privacy");
        await privacy(page);
        const row = page.locator("#privacyMoreList > #redactNewGroupsRow");
        await row.waitFor({ state: "attached" });
        const fold = page.locator("#privacyMore");
        assert.equal(await fold.evaluate((d) => d.open), false, "folded while it is as magpie has it");
        const sum = fold.locator("> summary");
        await reach(page, sum);
        await sum.click();
        await reach(page, row);
        assert.equal(await row.locator(".name").textContent(), w.row);
        assert.equal(await row.locator(".sub").count(), 0, "no secondary words");
        assert.deepEqual(await row.locator(".segs .opt").allTextContents(), [w.follow, w.on]);
        assert.equal(await row.locator(".segs .opt.on").textContent(), w.follow);
        const box = await row.evaluate((r) => {
          const l = r.parentElement.getBoundingClientRect();
          const name = r.querySelector(".name");
          return {
            inside: [...r.querySelectorAll(".name, .segs, .segs .opt")].every((n) => { const b = n.getBoundingClientRect(); return b.left >= l.left - 1 && b.right <= l.right + 1; }),
            lines: new Set([...r.querySelectorAll(".segs .opt")].map((n) => Math.round(n.getBoundingClientRect().top))).size,
            cut: name.scrollWidth > name.clientWidth + 1,
            wide: document.documentElement.scrollWidth > document.documentElement.clientWidth,
          };
        });
        assert.deepEqual(box, { inside: true, lines: 1, cut: false, wide: false });

        await row.locator(".segs .opt", { hasText: w.on }).click();
        await page.waitForFunction((on) => document.querySelector("#redactNewGroupsRow .segs .opt.on")?.textContent === on, w.on);
        await settingsDrawn(page);
        assert.equal(saved.length, 1, "one save");
        assert.equal(saved[0].redactNewGroups, true);
        assert.deepEqual(saved[0].redactWords, ["Nightjar"], "the rest as it was");
        assert.equal(await fold.evaluate((d) => d.open), true, "the fold stays open after the save");
        await row.locator(".segs .opt", { hasText: w.follow }).click();
        await page.waitForFunction((on) => document.querySelector("#redactNewGroupsRow .segs .opt.on")?.textContent === on, w.follow);
        assert.equal(saved.at(-1).redactNewGroups, false);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: set, Privacy's Advanced opens on it`, async (t) => {
    const { page, errors } = await open(t, engine, "en", 1100, "settings&tab=privacy", { redactNewGroups: true });
    await privacy(page);
    await page.locator("#redactNewGroupsRow").waitFor();
    assert.equal(await page.locator("#redactNewGroupsRow .segs .opt.on").textContent(), "Always masked");
    assert.deepEqual(errors, []);
  });

  for (const [what, over] of Object.entries({
    "masking off": { maskingOff: true, redactNewGroups: true },
    "routing groups off": { featuresOff: ["groups"], redactNewGroups: true },
  })) {
    test(`${engine}: no row with ${what}`, async (t) => {
      const { page, errors } = await open(t, engine, "en", 1100, "settings&tab=privacy", over);
      await privacy(page);
      assert.equal(await page.locator("#redactNewGroupsRow").count(), 0);
      assert.deepEqual(errors, []);
    });
  }

  const pick = async (page, chip, text) => {
    await reach(page, chip);
    await chip.click();
    await page.locator("#pop:not([hidden]) #list li:not(.group)", { has: page.locator(".v", { hasText: text }) }).click();
    await page.waitForFunction(() => document.querySelector("#pop").hidden);
  };
  const make = async (page) => {
    await page.locator(".rt-group", { hasText: "Work" }).waitFor();
    await page.locator("#view-groups .rt-gsec > .row-head .rt-gnew").click();
    await page.locator(".row-menu .rm-item").nth(1).click();
    const ed = page.locator(".rt-gedit");
    await ed.waitFor();
    await ed.locator("input").first().fill("Fresh");
    return ed;
  };
  const addModel = async (page) => {
    const b = page.locator(".rt-gedit button.rt-gadd").first();
    await reach(page, b);
    await b.click();
    await page.locator("#pop:not([hidden]) #list li:not(.group)", { hasText: "glm-5" }).first().click();
    await page.keyboard.press("Escape"); // the picker stays open for more
    await page.waitForFunction(() => document.querySelector("#pop").hidden);
    assert.equal(await page.locator(".rt-gedit").count(), 1);
  };
  const chipOf = async (page, ed) => {
    const adv = ed.locator(".rt-gadv");
    if (!(await adv.evaluate((d) => d.open))) {
      await reach(page, adv.locator("> summary"));
      await adv.locator("> summary").click();
    }
    return ed.locator("button.rt-gredact-b");
  };
  const add = async (page, ed) => {
    const b = ed.locator("button.primary").last();
    await reach(page, b);
    await b.click();
    await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
  };

  for (const lang of ["en", "zh", "zh-TW"]) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a new group starts Always masked, and is saved as picked`, async (t) => {
        const { page, errors, posts } = await open(t, engine, lang, width, "groups", { redactNewGroups: true });
        const last = () => posts.filter((p) => p.path === "/api/groups/save").at(-1).body;
        let ed = await make(page);
        assert.equal(await ed.locator(".rt-gadv").evaluate((d) => d.open), false, "Advanced stays folded on a value no one set here");
        await addModel(page);
        let chip = await chipOf(page, ed);
        assert.equal((await chip.textContent()).trim(), w.on);
        await add(page, ed);
        assert.equal(last().redact, "on");

        ed = await make(page);
        await addModel(page);
        chip = await chipOf(page, ed);
        await pick(page, chip, w.follow);
        assert.equal((await chip.textContent()).trim(), w.follow);
        await add(page, ed);
        assert.equal(last().redact, "follow", "Follow providers, picked, is said");
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: with the setting off a new group follows, and one there is doesn't take it`, async (t) => {
    const { page, errors, posts } = await open(t, engine, "en", 1100, "groups");
    const last = () => posts.filter((p) => p.path === "/api/groups/save").at(-1).body;
    const ed = await make(page);
    await addModel(page);
    assert.equal((await (await chipOf(page, ed)).textContent()).trim(), "Follow providers");
    await add(page, ed);
    assert.equal(last().redact, "", "untouched, the gateway goes by the setting as it is then");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a group there is keeps following with the setting on`, async (t) => {
    const { page, errors, posts } = await open(t, engine, "en", 1100, "groups", { redactNewGroups: true });
    await page.locator(".rt-group", { hasText: "Work" }).locator("button", { hasText: "Edit" }).click();
    const ed = page.locator(".rt-gedit");
    await ed.waitFor();
    assert.equal((await (await chipOf(page, ed)).textContent()).trim(), "Follow providers");
    await ed.locator("input").first().fill("Work 2");
    await add(page, ed);
    assert.equal(posts.filter((p) => p.path === "/api/groups/save").at(-1).body.redact, "follow");
    assert.deepEqual(errors, []);
  });

  // not a change of the user's: New group again asks nothing
  test(`${engine}: the default chosen for them is no unsaved change`, async (t) => {
    const { page, errors } = await open(t, engine, "en", 1100, "groups", { redactNewGroups: true });
    await page.locator(".rt-group", { hasText: "Work" }).waitFor();
    const head = page.locator("#view-groups .rt-gsec > .row-head .rt-gnew");
    await head.click();
    await page.locator(".row-menu .rm-item").nth(1).click();
    await page.locator(".rt-gedit").waitFor();
    await head.click();
    await page.locator(".row-menu .rm-item").nth(1).click();
    assert.equal(await page.locator("dialog.action-confirm[open]").count(), 0);
    assert.deepEqual(errors, []);
  });
}
