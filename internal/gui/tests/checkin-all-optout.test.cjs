// Run with Node's test runner and Playwright on the module path; see README.md.
// #9907 (wxkwxk666 on X, 参与一键签到): the user leaves a vendor's
// check-in, or one of its accounts, out of the Usage page's Check in all.
// In the provider's editor (its Advanced) each check-in list ends with Take
// part in Check in all: Off/On for one account, and for two or more the
// app's menu of them (no <select>), ticked for the ones it takes; each
// change is one POST /api/settings/checkin-all {by, off, skip}, and the
// row's line says what Check in all leaves out. On the Usage page Check in
// all then presses only the accounts left in, and says so when those are
// all in today. Chromium and WebKit, 1100 and 420 wide, en, zh, zh-TW, ja,
// de; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, provPrefsProviders, openProvPrefs, inEditor, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const today = new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10);

// the server's SetCheckinAll, for the accounts listed here
function setCheckinAll(settings, { by, off, skip }) {
  const mine = new Set([...settings.checkinAccounts.filter((a) => (a.by || "") === by).map((a) => a.key), ...skip]);
  const k = by || "workbuddy";
  settings.checkinAllOff = (settings.checkinAllOff || []).filter((x) => !mine.has(x)).concat(off ? [] : skip);
  settings.checkinAllOffBy = (settings.checkinAllOffBy || []).filter((x) => x !== k).concat(off ? [k] : []);
}

function serve(lang, asked, settings, extra = () => null) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings/checkin-all") {
      const b = req.postDataJSON();
      asked.push([url.pathname, b]);
      setCheckinAll(settings, b);
      return json(settings);
    }
    if (req.method() === "POST" && /^\/api\/(usage|settings|provider)/.test(url.pathname)) asked.push([url.pathname, req.postDataJSON()]);
    if (url.pathname.startsWith("/api/settings/")) return json(settings);
    if (url.pathname === "/api/settings") return json(settings);
    const own = await extra(url, req);
    if (own !== null) return json(own);
    if (url.pathname === "/api/providers") return json(provPrefsProviders(["workbuddy", "trae-cn"], { workbuddy: "WorkBuddy", "trae-cn": "Trae CN" }));
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { name: "Take part in Check in all", all: "All accounts", oneOf: "1 of 2", none: "None", on: "Check in all on the Usage page checks it in", skipsBob: "Check in all skips Bob", off: "Check in all skips it; Check in now and the daily check-in still check it in", segOff: "Off", segOn: "On", usageAll: "Check in all", leftIn: "Every account left in Check in all is checked in today" },
  zh: { name: "参与「全部签到」", all: "全部账号", oneOf: "1 / 2", none: "无", on: "用量页的「全部签到」会给它签到", skipsBob: "「全部签到」会跳过 Bob", off: "「全部签到」会跳过它；立即签到和每日自动签到照常签到", segOff: "关闭", segOn: "开启", usageAll: "全部签到", leftIn: "参与「全部签到」的账号今天都已签到" },
  "zh-TW": { name: "參與「全部簽到」", all: "全部帳號", oneOf: "1 / 2", none: "無", on: "用量頁的「全部簽到」會幫它簽到", skipsBob: "「全部簽到」會跳過 Bob", off: "「全部簽到」會跳過它；立即簽到和每日自動簽到照常簽到", segOff: "關閉", segOn: "開啟", usageAll: "全部簽到", leftIn: "參與「全部簽到」的帳號今天都已簽到" },
  ja: { name: "「すべてチェックイン」に含める", all: "すべてのアカウント", oneOf: "1 / 2", none: "なし", on: "使用量ページの「すべてチェックイン」でチェックインします", skipsBob: "「すべてチェックイン」では Bob を飛ばします", off: "「すべてチェックイン」では飛ばします。今すぐチェックインと毎日のチェックインはこれまでどおりです", segOff: "オフ", segOn: "オン", usageAll: "すべてチェックイン", leftIn: "「すべてチェックイン」の対象アカウントは今日すべてチェックイン済みです" },
  de: { name: "Bei „Alle einchecken“ dabei", all: "Alle Konten", oneOf: "1 von 2", none: "Keine", on: "„Alle einchecken“ auf der Nutzungsseite checkt es ein", skipsBob: "„Alle einchecken“ lässt Bob aus", off: "„Alle einchecken“ lässt es aus; „Jetzt einchecken“ und der tägliche Check-in checken es weiter ein", segOff: "Aus", segOn: "An", usageAll: "Alle einchecken", leftIn: "Alle Konten in „Alle einchecken“ sind heute eingecheckt" },
};

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });
const text = async (loc) => (await loc.innerText()).trim();
const sideways = (page) => page.evaluate(() => {
  const out = [];
  for (const r of document.querySelectorAll(".row.ci-all-row")) {
    if (!r.offsetParent) continue;
    const rr = r.getBoundingClientRect();
    for (const e of r.querySelectorAll(".name, .sub, button")) {
      const b = e.getBoundingClientRect();
      if (b.right > rr.right + 0.5 || b.left < rr.left - 0.5) out.push(r.dataset.by + " " + e.className);
    }
  }
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    const w = W[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a vendor or an account is left out of Check in all`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        recordNavigationErrors(page, engine, errors);
        const settings = { theme: "light", lang, quotaLeft: false, currency: "usd", workbuddy: true, workbuddyCheckin: true, trae: true, traeCheckin: false,
          checkinAccounts: [
            { key: "workbuddy|u1", by: "", user: "Ann", on: true },
            { key: "workbuddy|u2", by: "", user: "Bob", on: true },
            { key: "trae-cn|u9", by: "trae", user: "Cat", on: true },
          ] };
        await page.route("**/*", serve(lang, asked, settings));
        await watchSettingsReads(page);
        await openProvPrefs(page, "workbuddy");
        await settingsDrawn(page);

        // WorkBuddy, two accounts: the menu of them, every one taken in
        const row = page.locator('.editor .prov-prefs #wbList .ci-all-row[data-by=""]');
        const go = row.locator("button.ci-all-go");
        await go.waitFor();
        await inEditor(page, go);
        assert.equal(await text(row.locator(".name")), w.name);
        assert.equal(await text(row.locator(".sub")), w.on);
        assert.equal(await text(go), w.all);
        assert.equal(await go.getAttribute("aria-haspopup"), "menu");
        assert.deepEqual(await sideways(page), []);

        // Bob left out: one write, when the menu closes
        await go.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await text(menu.locator(".pm-head")), w.name);
        assert.deepEqual((await menu.locator(".pm-name").allInnerTexts()).map((s) => s.trim()), ["Ann", "Bob"]);
        assert.deepEqual(await menu.locator(".pm-item").evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked"))), ["true", "true"]);
        await menu.locator(".pm-item").nth(1).click();
        assert.deepEqual(asked, [], "a tick wrote before the menu closed");
        await page.keyboard.press("Escape");
        await page.waitForFunction(([s, want]) => document.querySelector(s)?.textContent === want, ['.editor #wbList .ci-all-row[data-by=""] .ci-all-go', w.oneOf]);
        assert.deepEqual(asked, [["/api/settings/checkin-all", { by: "", off: false, skip: ["workbuddy|u2"] }]]);
        assert.equal(await text(page.locator('.editor #wbList .ci-all-row[data-by=""] .sub')), w.skipsBob);
        if (process.env.ARTIFACT_DIR) await page.locator("#wbList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `checkin-all-optout-${engine}-${lang}-${width}-bob.png`) });

        // Ann too: the vendor left out whole
        await page.locator('.editor #wbList .ci-all-row[data-by=""] .ci-all-go').click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item").evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked"))), ["true", "false"]);
        await menu.locator(".pm-item").nth(0).click();
        await page.keyboard.press("Escape");
        await page.waitForFunction(([s, want]) => document.querySelector(s)?.textContent === want, ['.editor #wbList .ci-all-row[data-by=""] .ci-all-go', w.none]);
        assert.deepEqual(asked[1], ["/api/settings/checkin-all", { by: "", off: true, skip: [] }]);
        assert.equal(await text(page.locator('.editor #wbList .ci-all-row[data-by=""] .sub')), w.off);
        assert.deepEqual(settings.checkinAllOffBy, ["workbuddy"]);
        assert.deepEqual(settings.checkinAllOff, []);

        // the menu closed with nothing changed writes nothing
        await page.locator('.editor #wbList .ci-all-row[data-by=""] .ci-all-go').click();
        await menu.waitFor();
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });
        assert.equal(asked.length, 2);

        // Trae CN, one account: Off and On
        await openProvPrefs(page, "trae-cn");
        await settingsDrawn(page);
        const trow = page.locator('.editor .prov-prefs #traeList .ci-all-row[data-by="trae"]');
        await trow.locator(".segs").waitFor();
        await inEditor(page, trow.locator(".segs"));
        assert.equal(await text(trow.locator(".name")), w.name);
        assert.deepEqual((await trow.locator(".segs .opt").allInnerTexts()).map((s) => s.trim()), [w.segOff, w.segOn]);
        assert.equal(await trow.locator('.segs .opt[data-seg="on"]').getAttribute("aria-pressed"), "true");
        await trow.locator('.segs .opt[data-seg="off"]').click();
        await page.waitForFunction(([s, want]) => document.querySelector(s)?.textContent === want, ['.editor #traeList .ci-all-row[data-by="trae"] .sub', w.off]);
        assert.deepEqual(asked[2], ["/api/settings/checkin-all", { by: "trae", off: true, skip: [] }]);
        assert.deepEqual(settings.checkinAllOffBy, ["workbuddy", "trae"]);
        if (process.env.ARTIFACT_DIR) await page.locator("#traeList").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `checkin-all-optout-${engine}-${lang}-${width}-trae.png`) });
        await page.locator('.editor #traeList .ci-all-row[data-by="trae"] .segs .opt[data-seg="on"]').click();
        await page.waitForFunction(([s, want]) => document.querySelector(s)?.textContent === want, ['.editor #traeList .ci-all-row[data-by="trae"] .sub', w.on]);
        assert.deepEqual(asked[3], ["/api/settings/checkin-all", { by: "trae", off: false, skip: [] }]);
        assert.deepEqual(settings.checkinAllOffBy, ["workbuddy"]);

        assert.equal(asked.length, 4, "nothing else was written");
        assert.deepEqual(await sideways(page), []);
        assert.equal(await page.locator("select").count(), 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: Check in all on the Usage page presses only the accounts left in`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        recordNavigationErrors(page, engine, errors);
        // Trae CN's hu left out by account, FakeCo's check-in left out whole
        const settings = { theme: "light", lang, quotaLeft: false, currency: "usd", workbuddyCheckin: true, traeCheckin: true,
          checkinAccounts: [], checkinAllOff: ["trae|hu"], checkinAllOffBy: ["plugin:fakeco"] };
        const done = new Set();
        const ci = (key, by, user) => done.has(key) ? { user, by, day: today, outcome: "claimed", credit: 10 } : { user, by, day: "2026-10-01", outcome: "claimed", credit: 10 };
        await page.route("**/*", serve(lang, asked, settings, (url, req) => {
          if (url.pathname === "/api/usage/checkin-account") {
            const { by, key } = req.postDataJSON();
            done.add(key);
            return { user: key, by, day: today, outcome: "claimed", asked: true, credit: 10 };
          }
          if (url.pathname === "/api/usage/quotas") return [
            { provider: "workbuddy", name: "WorkBuddy", icon: "workbuddy-color", plan: "Pro", user: "lilei", windows: [{ name: "Credits", used: 8 }],
              checkins: true, checkinKey: "wb|lilei", checkin: ci("wb|lilei", "", "lilei") },
            { provider: "trae-cn", name: "Trae CN", plan: "Free", user: "hu", windows: [{ name: "Credits", used: 3 }],
              checkins: true, checkinBy: "trae", checkinKey: "trae|hu", checkin: ci("trae|hu", "trae", "hu") },
          ];
          if (url.pathname === "/api/usage/checkins/off") return [
            { provider: "fakeco", name: "FakeCo", icon: "", user: "alice", windows: [], checkins: true, checkinBy: "plugin:fakeco", checkinKey: "fakeco|a", checkin: ci("fakeco|a", "plugin:fakeco", "alice") },
          ];
          return null;
        }));
        await page.goto("http://magpie.test/?view=usage");
        await page.locator("#quotaOff .us-hidline").waitFor();
        const all = page.locator("#usageCheckinAll");
        assert.equal(await text(all), w.usageAll);
        // done when both lists are read again after the presses
        const reread = Promise.all(["/api/usage/quotas", "/api/usage/checkins/off"].map((p) => page.waitForResponse((r) => new URL(r.url()).pathname === p)));
        await all.click();
        await reread;
        await page.waitForFunction((s) => { const b = document.querySelector("#usageCheckinAll"); return !b.disabled && b.textContent === s; }, w.usageAll);
        await page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));
        assert.deepEqual(asked.filter(([p]) => p === "/api/usage/checkin-account").map(([, b]) => b.key), ["wb|lilei"], "an account left out was pressed");
        assert.deepEqual(asked.filter(([p]) => p !== "/api/usage/checkin-account"), [], "nothing else was written");

        // pressed again: the ones left in are all in today, and it says so
        const before = asked.length;
        await all.click();
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.leftIn);
        assert.equal(asked.length, before);
        assert.deepEqual(errors, []);
      });
    }
  }
}
