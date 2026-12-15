// Run with Node's test runner and Playwright on the module path; see README.md.
// Jiabubu on Discord: with a late check-in time, nothing on the Usage page
// said whether yesterday's and the day before's check-in had gone through.
// An account's check-in line now has its week: a dot a day, the oldest
// left and today last (checked in, failed as an x, an answer that is
// neither, or a hollow dot for a day not tried), each saying its day in
// its tooltip. A click folds out the days before today, newest first,
// each with its reason, and it stays open through the page's redraws; a
// second click folds it. An account with no day before today known has
// no week. The table's account rows have it too, a folded vendor's row
// not. English, Simplified and Traditional Chinese, Japanese and German,
// the window and the panel's 440px; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const today = new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10);
const d = (n) => new Date(Date.parse(today + "T00:00:00Z") - n * 864e5).toISOString().slice(0, 10);
const checkins = [
  // the reporter's case: today's time not reached, yesterday failed
  { user: "ann", by: "plugin:workbuddy", day: d(1), outcome: "failed", msg: "502 Bad Gateway", past: [{ day: d(2), outcome: "claimed", credit: 5 }] },
  { user: "bob", by: "plugin:workbuddy", day: today, outcome: "claimed", credit: 3, past: [
    { day: d(1), outcome: "failed", msg: "rate limited" }, { day: d(3), outcome: "done" }, { day: d(5), outcome: "inactive", msg: "no campaign" },
    { day: d(9), outcome: "claimed" }, // before the week
  ] },
  { user: "cat", by: "plugin:workbuddy", day: today, outcome: "claimed", credit: 3 },
];
const quotas = () => checkins.map((c) => ({
  provider: "workbuddy", name: "WorkBuddy", plan: "Pro", user: c.user, windows: [{ name: "Credits", used: 1 }],
  checkins: true, checkinBy: "plugin:workbuddy", checkin: c,
}));

function serve(lang) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd", checkinAt: "23:30", pluginCheckins: { workbuddy: true } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const words = {
  en: { in: "Checked in", failed: "Check-in failed", none: "Not tried", event: "No check-in event", week: "Last 7 days" },
  zh: { in: "已签到", failed: "签到失败", none: "未尝试", event: "没有签到活动", week: "最近 7 天" },
  "zh-TW": { in: "已簽到", failed: "簽到失敗", none: "未嘗試", event: "沒有簽到活動", week: "最近 7 天" },
  ja: { in: "チェックイン済み", failed: "チェックインに失敗しました", none: "未実行", event: "チェックインイベントなし", week: "過去 7 日間" },
  de: { in: "Eingecheckt", failed: "Check-in fehlgeschlagen", none: "Nicht versucht", event: "Keine Check-in-Aktion", week: "Letzte 7 Tage" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    const w = words[lang];
    for (const width of [900, 440]) {
      test(`${engine} ${lang} ${width}px: a check-in line has its week, and folds out each day's answer`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
        await page.route("**/*", serve(lang));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=usage");
        await settingsDrawn(page);
        const of = (user) => page.locator("#subscriptionUsage .wb-checkin").nth(checkins.findIndex((c) => c.user === user));
        await of("bob").locator(".ci-days").waitFor();
        const name = (day) => page.evaluate((day) => new Date(day + "T00:00:00Z").toLocaleDateString(intlLang(), { month: "short", day: "numeric", timeZone: "UTC" }), day);
        const dots = (user) => of(user).locator(".ci-days .ci-day").evaluateAll((es) => es.map((e) => e.className));

        // oldest left, today last; a day not tried is hollow
        assert.deepEqual(await dots("ann"), ["ci-day ok", "ci-day bad", "ci-day none"], "ann: in, failed, today not yet");
        // bob's record reaches before the week, so all seven days are known
        assert.deepEqual(await dots("bob"), ["ci-day none", "ci-day", "ci-day none", "ci-day ok", "ci-day none", "ci-day bad", "ci-day ok"]);
        assert.equal(await of("cat").locator(".ci-days").count(), 0, "no day before today known: no week");
        // right after the line's words, before Auto check-in
        assert.ok(await of("ann").locator(".ci-say").evaluate((e) => e.nextElementSibling?.classList.contains("ci-days")));
        assert.equal(await of("ann").locator(".ci-days").getAttribute("aria-label"), w.week);
        assert.equal(await of("ann").locator(".ci-days").getAttribute("aria-expanded"), "false");
        // each dot says its day
        const titles = await of("bob").locator(".ci-days .ci-day").evaluateAll((es) => es.map((e) => e.title));
        assert.equal(titles[0], (await name(d(6))) + " · " + w.none);
        assert.equal(titles[1], (await name(d(5))) + " · " + w.event + " · no campaign");
        assert.equal(titles[2], (await name(d(4))) + " · " + w.none);
        assert.equal(titles[3], (await name(d(3))) + " · " + w.in);
        assert.equal(titles[5], (await name(d(1))) + " · " + w.failed + " · rate limited");
        assert.ok(titles[6].startsWith((await name(today)) + " · "), titles[6]);
        assert.ok((await name(d(1))).match(/\d/), "a day is a date");
        assert.equal(await page.locator(".ci-past").count(), 0, "folded");

        // a click folds out the days before today, newest first, in place
        const y = await page.evaluate(() => document.scrollingElement.scrollTop);
        await of("ann").locator(".ci-days").click();
        const past = of("ann").locator(".ci-past");
        await past.waitFor();
        const read = async () => ({
          days: await past.locator(".ci-past-day").allInnerTexts(),
          said: await past.locator("div > span:last-child").allInnerTexts(),
          dots: await past.locator(".ci-day").evaluateAll((es) => es.map((e) => e.className)),
        });
        const want = { days: [await name(d(1)), await name(d(2))], said: [w.failed + " · 502 Bad Gateway", w.in + " +5"], dots: ["ci-day bad", "ci-day ok"] };
        assert.deepEqual(await read(), want);
        assert.equal(await of("ann").locator(".ci-days").getAttribute("aria-expanded"), "true");
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollTop), y, "the page did not move");
        // under the line, the line's width
        const [line, fold] = await Promise.all([of("ann").boundingBox(), past.boundingBox()]);
        assert.ok(fold.y > (await of("ann").locator(".ci-say").boundingBox()).y + 4, "below the words");
        assert.ok(fold.x + fold.width <= line.x + line.width + 1, "inside the line");
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll");

        // a redraw keeps it open
        await page.evaluate(() => renderQuotas());
        await of("ann").locator(".ci-past").waitFor();
        assert.deepEqual(await read(), want);
        assert.equal(await of("bob").locator(".ci-past").count(), 0, "only the one opened");

        // a second click folds it
        await of("ann").locator(".ci-days").click();
        await page.waitForFunction(() => !document.querySelector(".ci-past"));
        assert.equal(await of("ann").locator(".ci-days").getAttribute("aria-expanded"), "false");

        // the table: each account's row has its week; the folded vendor's
        // row has only its switch
        await page.evaluate(() => localStorage.setItem("magpie.quotaView", JSON.stringify("table")));
        await page.reload();
        await page.waitForSelector("#subscriptionUsage .qt");
        const group = page.locator('.qt tr.qt-group[data-provider="workbuddy"]');
        await group.locator(".ci-auto").waitFor();
        assert.equal(await group.locator(".ci-days, .ci-past").count(), 0, "a folded vendor's row has no week");
        await group.locator(".qt-fold").click();
        const rows = page.locator('.qt tr[data-provider="workbuddy"]:not(.qt-group)');
        await rows.first().locator(".ci-days").waitFor();
        assert.equal(await rows.locator(".ci-days").count(), 2);
        await rows.first().locator(".ci-days").click();
        await rows.first().locator(".ci-past").waitFor();
        assert.deepEqual(await rows.first().locator(".ci-past .ci-past-day").allInnerTexts(), want.days);
        assert.deepEqual(errors, []);
      });
    }
  }
}
