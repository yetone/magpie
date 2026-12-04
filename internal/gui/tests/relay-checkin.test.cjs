// Run with Node's test runner and Playwright on the module path; see README.md.
// dsl_492 on X: a relay's (New API's) daily check-in, and one provider's
// own check-in time, set by hand. A relay whose balance has an access
// token (takesCheckin) has a Check in field under its editor's Advanced:
// Daily check-in Off/On (POST /api/settings/relay-checkin), and once on,
// This provider's check-in time, Every vendor's or Own time at 09:00 or
// the time typed (POST /api/settings/checkin-at with the browser's zone,
// "" back to every vendor's). Its Usage card, not checked in yet, says
// its own time, and Auto check-in turns the relay's switch off. Chromium
// and WebKit, the window at 1100 and 420, in English, Chinese,
// Traditional Chinese, Japanese and German; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, inEditor } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const ZONE = "Asia/Shanghai";
const yesterday = new Date(Date.now() + 8 * 3600e3 - 86400e3).toISOString().slice(0, 10);

const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [],
  balanceURL: "https://relay.example.com/api/user/self", balancePath: "",
  balanceToken: { takes: true, set: true }, takesCheckin: true,
};

function serve(lang, sent, { on = false, own = "" } = {}) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd", checkinAt: "08:00",
    relayCheckins: on ? { relay: true } : undefined, checkinAtOf: own ? { "relay:relay": own } : undefined,
    checkinRelays: [{ id: "relay", name: "Relay", on, checkins: [] }],
    checkinAccounts: [{ key: "relay|1", by: "relay:relay", user: "", on: true }] };
  const quotas = () => [
    { provider: "relay", name: "Relay", windows: [{ name: "Balance", used: 1 }], checkins: true, checkinBy: "relay:relay", checkinKey: "relay|1",
      checkin: { user: "", day: yesterday, outcome: "claimed", credit: 0.5, by: "relay:relay", vendor: "Relay" } },
  ];
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const post = route.request().method() === "POST";
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings/relay-checkin" && post) {
      const b = route.request().postDataJSON();
      sent.push(["relay-checkin", b]);
      settings.relayCheckins = b.on ? { [b.provider]: true } : undefined;
      settings.checkinRelays[0].on = b.on;
      return json(settings);
    }
    if (url.pathname === "/api/settings/checkin-at" && post) {
      const b = route.request().postDataJSON();
      sent.push(["checkin-at", b]);
      settings.checkinAtOf = b.at ? { [b.by]: b.at } : undefined;
      return json(settings);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } });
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
  en: { field: "Check in", name: "Daily check-in", sub: "Checks each account in on Relay's site once a day, with the access token saved for its balance", onOff: ["Off", "On"],
    at: "This provider's check-in time", segs: ["Every vendor's", "Own time"], all: "From 08:00 each day, as every vendor's check-in", own: "From 21:30 each day, for this provider only",
    card: "Not checked in yet today · checks in from 21:30", auto: "On: magpie checks Relay's accounts in on its site once a day, with the access token saved for its balance. Click to turn it off." },
  zh: { field: "签到", name: "每日自动签到", sub: "每天用为余额保存的访问令牌，在 Relay 的站点上为各账号签到一次", onOff: ["关闭", "开启"],
    at: "此服务商的签到时间", segs: ["跟随所有服务商", "单独时间"], all: "每天 08:00 起，与所有服务商的签到相同", own: "每天 21:30 起，仅此服务商",
    card: "今日尚未签到 · 21:30 起签到", auto: "已开启：magpie 每天用为余额保存的访问令牌，在 Relay 的站点上为各账号签到一次。点击关闭。" },
  "zh-TW": { field: "簽到", name: "每日自動簽到", sub: "每天用為餘額儲存的存取權杖，在 Relay 的網站上為各帳號簽到一次", onOff: ["關閉", "開啟"],
    at: "此服務商的簽到時間", segs: ["跟隨所有服務商", "單獨時間"], all: "每天 08:00 起，與所有服務商的簽到相同", own: "每天 21:30 起，僅此服務商",
    card: "今日尚未簽到 · 21:30 起簽到", auto: "已開啟：magpie 每天用為餘額儲存的存取權杖，在 Relay 的網站上為各帳號簽到一次。點擊關閉。" },
  ja: { field: "チェックイン", name: "毎日のチェックイン", sub: "残高用に保存したアクセストークンで、Relay のサイトで各アカウントを 1 日 1 回チェックインします", onOff: ["オフ", "オン"],
    at: "このプロバイダーのチェックイン時刻", segs: ["すべてと同じ", "個別の時刻"], all: "毎日 08:00 から、すべてのサービスのチェックインと同じ", own: "毎日 21:30 から、このプロバイダーのみ",
    card: "今日はまだチェックインしていません · 21:30 からチェックイン", auto: "オン：magpie は残高用に保存したアクセストークンで、Relay のサイトで各アカウントを 1 日 1 回チェックインします。クリックでオフ。" },
  de: { field: "Einchecken", name: "Täglicher Check-in", sub: "Checkt jedes Konto einmal täglich auf der Website von Relay ein, mit dem für das Guthaben gespeicherten Zugriffstoken", onOff: ["Aus", "An"],
    at: "Check-in-Zeit dieses Anbieters", segs: ["Wie alle Anbieter", "Eigene Zeit"], all: "Ab 08:00 täglich, wie der Check-in aller Anbieter", own: "Ab 21:30 täglich, nur für diesen Anbieter",
    card: "Heute noch nicht eingecheckt · Check-in ab 21:30", auto: "An: magpie checkt die Konten von Relay einmal täglich auf der Website ein, mit dem für das Guthaben gespeicherten Zugriffstoken. Klicken zum Ausschalten." },
};

function launch(engine) {
  return engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });
}

const texts = (l) => l.allInnerTexts().then((xs) => xs.map((x) => x.trim()));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(words)) {
      const w = words[lang];
      test(`${engine} ${width} ${lang}: a relay's daily check-in and its own time, under its editor's Advanced`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", timezoneId: ZONE })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sent = [];
        page.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(e.message)) return; errors.push(e.message); });
        await page.route("**/*", serve(lang, sent));
        await page.goto("http://magpie.test/?view=providers&edit=relay");
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ timeout: 60000 });
        // opened by itself when the balance's token is saved (advancedSet)
        if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
        const box = page.locator(".editor .ci-relay");
        const row = box.locator(":scope > .row").first();
        await row.locator(".name").waitFor({ timeout: 60000 });
        assert.equal(await box.evaluate((b) => b.parentElement.parentElement.previousElementSibling?.textContent.trim()), w.field);
        assert.equal((await row.locator(".name").innerText()).trim(), w.name);
        assert.equal((await row.locator(".sub").innerText()).trim(), w.sub);
        assert.deepEqual(await texts(row.locator(".segs .opt")), w.onOff);
        assert.equal(await box.locator(".ci-own-at").count(), 0, "no time while it is off");
        assert.equal(await box.locator(".ci-now-row").count(), 1, "Check in now, the switch left as it is");

        const on = row.locator(".segs .opt").nth(1);
        await inEditor(page, on);
        await on.click();
        const at = box.locator(".ci-own-at");
        await at.locator(".sub").waitFor();
        assert.deepEqual(sent, [["relay-checkin", { provider: "relay", on: true }]]);
        assert.equal((await at.locator(".name").innerText()).trim(), w.at);
        assert.equal((await at.locator(".sub").innerText()).trim(), w.all);
        assert.deepEqual(await texts(at.locator(".segs .opt")), w.segs);
        assert.equal(await at.locator("input.at").count(), 0, "no time while it follows every vendor's");

        const ownSeg = at.locator(".segs .opt").nth(1);
        await inEditor(page, ownSeg);
        await ownSeg.click();
        await page.waitForFunction(() => document.querySelector(".editor .ci-relay .ci-own-at input.at")?.value === "08:00");
        const time = box.locator(".ci-own-at input.at");
        await time.fill("21:30");
        await time.press("Enter");
        await page.waitForFunction((want) => document.querySelector(".editor .ci-relay .ci-own-at .sub")?.textContent.trim() === want, w.own);
        await box.locator(".ci-own-at .segs .opt").nth(0).click();
        await page.waitForFunction((want) => document.querySelector(".editor .ci-relay .ci-own-at .sub")?.textContent.trim() === want, w.all);
        assert.deepEqual(sent.slice(1), [
          ["checkin-at", { by: "relay:relay", at: "08:00", zone: ZONE }],
          ["checkin-at", { by: "relay:relay", at: "21:30", zone: ZONE }],
          ["checkin-at", { by: "relay:relay", at: "", zone: ZONE }],
        ]);
        for (const b of await box.locator(":scope > .row").all()) {
          const r = await b.boundingBox();
          assert(r.width > 0 && r.x + r.width <= width, "the row fits");
        }
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        if (process.env.ARTIFACT_DIR) await box.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `relay-checkin-${engine}-${width}-${lang}.png`) });

        await row.locator(".segs .opt").nth(0).click();
        await page.waitForFunction(() => !document.querySelector(".editor .ci-relay .ci-own-at"));
        assert.deepEqual(sent.at(-1), ["relay-checkin", { provider: "relay", on: false }]);
        assert.equal(await page.locator("select").count(), 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width} ${lang}: a relay's card says its own time, and its Auto check-in turns the relay's off`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], sent = [];
        page.on("pageerror", (e) => { if (engine === "webkit" && /due to access control checks/.test(e.message)) return; errors.push(e.message); });
        await page.route("**/*", serve(lang, sent, { on: true, own: "21:30" }));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=usage");
        await settingsDrawn(page);
        const ci = page.locator(".subscription-card", { hasText: "Relay" }).locator(".wb-checkin");
        await ci.first().waitFor();
        assert.equal((await ci.first().locator(".ci-say").innerText()).trim().split(" · ").slice(0, 2).join(" · "), w.card);
        const auto = ci.first().locator(".ci-auto");
        assert.equal(await auto.getAttribute("aria-pressed"), "true");
        assert.equal(await auto.getAttribute("title"), w.auto);
        await auto.click();
        await page.waitForFunction(() => document.querySelector(".subscription-card .ci-auto")?.getAttribute("aria-pressed") !== "true");
        assert.deepEqual(sent, [["relay-checkin", { provider: "relay", on: false }]]);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
        assert.deepEqual(errors, []);
      });
    }
  }
}
