// Run with Node's test runner and Playwright on the module path; see README.md.
// Lemon on Discord: "provider 每日签到的方法能放到插件里面去做吗". A plugin
// whose auth hook has checkin presses its vendor's daily check-in itself, and
// magpie shows it as it shows its own: the account's Usage card has the row
// (checkinBy "plugin:<provider>"), with Auto check-in posting
// /api/settings/plugin-checkin {provider, on} and Check in now posting
// /api/usage/plugin-checkin {provider}; a captcha the vendor asks for is said
// as such, never as a failure, as magpie never solves one. The plugin's
// provider editor has its check-in, a switch with Off/On. English, Simplified and Traditional Chinese, Japanese and German,
// the window and the panel's 440px; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, provPrefsProviders, openProvPrefs, inEditor, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
test("plugin check-in saved choices take precedence over derived defaults", async () => {
  const source = await fs.readFile(path.join(assets, "app.js"), "utf8");
  const fn = source.match(/const PLUGIN_CHECKIN_INHERITS = \{[\s\S]*?\n\};\nfunction pluginCheckinOn\(id\) \{[\s\S]*?\n\}/)[0];
  const on = (settings, id = "fakeco") => vm.runInNewContext(`${fn}; pluginCheckinOn(${JSON.stringify(id)})`, { state: { settings } });
  assert.equal(on({ pluginCheckins: { fakeco: true } }), true);
  assert.equal(on({ pluginCheckins: { fakeco: false }, checkinPlugins: [{ id: "fakeco", on: true }] }), false);
  assert.equal(on({ pluginCheckins: { fakeco: true }, checkinPlugins: [{ id: "fakeco", on: false }] }), true);
  assert.equal(on({ checkinPlugins: [{ id: "fakeco", on: true }] }), true);
  assert.equal(on({ checkinPlugins: [{ id: "another", on: true }] }), false);
  assert.equal(on({}), false);
  assert.equal(on(undefined), false);
  // a plugin that took a built-in's check-in over follows the built-in's
  // switch until its own is set, as provider.PluginCheckinOn does, also in
  // /api/state's shape, which has no list (#1912)
  assert.equal(on({ traeCheckin: true }, "trae-cn"), true);
  assert.equal(on({ traeCheckin: true, pluginCheckins: { "trae-cn": false } }, "trae-cn"), false);
  assert.equal(on({ workbuddyCheckin: true }, "workbuddy"), true);
  assert.equal(on({ minimaxCheckin: true }, "minimax-code-global"), true);
  assert.equal(on({ qoderCheckin: true }, "qoder-cn"), true);
  assert.equal(on({ traeCheckin: true }, "fakeco"), false);
  assert.equal(on({ traeCheckin: true }, "constructor"), false);
});

// the built-ins a plugin's check-in inherits are the ones Go's
// PluginCheckinOn names, each by the setting's own JSON key
test("the inherited switches are provider.PluginCheckinOn's", async () => {
  const root = path.resolve(__dirname, "../../..");
  const go = await fs.readFile(path.join(root, "internal/provider/plugin_checkin.go"), "utf8");
  const sw = go.match(/func PluginCheckinOn\([\s\S]*?\n\}/)[0];
  const cases = [...sw.matchAll(/case ([^:]+):\s*return s\.(\w+)/g)].map((m) => [m[1].split(",").map((x) => x.trim()), m[2]]);
  const ids = { "wbCN.id": "workbuddy", TraeCNID: "trae-cn", MiniMaxCodeID: "minimax-code", MiniMaxCodeGlobalID: "minimax-code-global", '"qoder"': "qoder", QoderCNID: "qoder-cn" };
  const settings = await fs.readFile(path.join(root, "internal/settings/settings.go"), "utf8");
  const want = {};
  for (const [names, field] of cases) {
    const key = settings.match(new RegExp(`\\b${field} +bool +\`json:"(\\w+)`))[1];
    for (const n of names) {
      assert(ids[n], "an id the test doesn't know: " + n);
      want[ids[n]] = key;
    }
  }
  const source = await fs.readFile(path.join(assets, "app.js"), "utf8");
  const got = vm.runInNewContext(source.match(/const PLUGIN_CHECKIN_INHERITS = \{[\s\S]*?\n\};/)[0] + "; PLUGIN_CHECKIN_INHERITS");
  assert.deepEqual({ ...got }, want);
});

const today = new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10);
// #9960: a claim only the user can finish on the vendor's page
const ACT = "pick a billing account and accept the terms at https://fake.example/credits";
const quotas = () => [
  { provider: "plugin:fakeco", name: "FakeCo", plan: "Pro", user: "ann", windows: [{ name: "Credits", used: 12 }],
    checkins: true, checkinBy: "plugin:fakeco", checkin: { user: "ann", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "claimed", credit: 50, streak: 3 } },
  { provider: "plugin:fakeco", name: "FakeCo", plan: "Free", user: "bob", windows: [{ name: "Credits", used: 2 }],
    checkins: true, checkinBy: "plugin:fakeco", checkin: { user: "bob", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "captcha", msg: "slide the puzzle" } },
  { provider: "plugin:fakeco", name: "FakeCo", plan: "Free", user: "cy", windows: [{ name: "Credits", used: 0 }],
    checkins: true, checkinBy: "plugin:fakeco", checkin: { user: "cy", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "action_required", msg: ACT } },
  { provider: "codex", name: "Codex", icon: "openai", plan: "Plus", windows: [{ name: "5 hours", used: 20 }] },
];

function serve(lang, asked, more = [], gateway = false) {
  const settings = { theme: "light", lang, quotaLeft: false, currency: "usd", pluginCheckins: { fakeco: false }, web: true, gatewayOn: gateway,
    checkinPlugins: [{ id: "fakeco", name: "FakeCo", on: false, checkins: [
      { user: "ann", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "claimed", credit: 50, streak: 3 },
      { user: "bob", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "captcha", msg: "slide the puzzle" },
      { user: "cy", by: "plugin:fakeco", vendor: "FakeCo", day: today, outcome: "action_required", msg: ACT },
    ] }, ...more] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true${gateway ? ",gateway:true" : ""}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      // stateJSON embeds settings.Settings; only settingsJSON adds this list.
      const { checkinPlugins, ...saved } = settings;
      return json({ agents: [], profiles: [], settings: saved });
    }
    if (url.pathname === "/api/settings/plugin-checkin") {
      const b = route.request().postDataJSON();
      asked.push(["set", b]);
      settings.pluginCheckins[b.provider] = b.on;
      settings.checkinPlugins = settings.checkinPlugins.map((p) => (p.id === b.provider ? { ...p, on: b.on } : p));
      return json(settings);
    }
    if (url.pathname === "/api/usage/plugin-checkin") {
      asked.push(["now", route.request().postDataJSON()]);
      return json([{ user: "bob", by: "plugin:fakeco", day: today, outcome: "captcha" }]);
    }
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(provPrefsProviders(["fakeco", ...more.map((p) => p.id)], Object.fromEntries([["fakeco", "FakeCo"], ...more.map((p) => [p.id, p.name])])));
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// a captcha's plugin message says where to answer it, and stands for
// magpie's "in its own app" on the card and in the editor (plugins#2220);
// an action_required says the user's to do and the plugin's words (#9960)
const words = {
  en: { done: "Checked in today +50 · 3-day streak", captcha: "Asks for a captcha · slide the puzzle", action: "Needs your action · " + ACT, auto: "Auto check-in", sub: /FakeCo plugin check each signed-in account.*bob is asked for a captcha · slide the puzzle.*cy needs your action · pick a billing account/ },
  zh: { done: "今日已签到 +50 · 连续 3 天", captcha: "需要验证码 · slide the puzzle", action: "需用户操作 · " + ACT, auto: "自动签到", sub: /FakeCo 插件.*bob 需要验证码 · slide the puzzle.*cy 需用户操作 · pick a billing account/ },
  "zh-TW": { captcha: "需要驗證碼 · slide the puzzle", action: "需使用者操作 · " + ACT, sub: /FakeCo 外掛.*bob 需要驗證碼 · slide the puzzle.*cy 需使用者操作 · pick a billing account/ },
  ja: { captcha: "CAPTCHA が必要です · slide the puzzle", action: "ユーザーの操作が必要です · " + ACT, sub: /FakeCo プラグイン.*bob は CAPTCHA が必要です · slide the puzzle.*cy はユーザーの操作が必要です · pick a billing account/ },
  de: { captcha: "Verlangt ein Captcha · slide the puzzle", action: "Aktion von Ihnen erforderlich · " + ACT, sub: /FakeCo-Plugin.*bob soll ein Captcha lösen · slide the puzzle.*cy: Aktion von Ihnen erforderlich · pick a billing account/ },
};

// plugins#2220: raccoon answers a daily claim behind a captcha with where
// to take it (its client, its web page, by 24:00). Every line that says a
// captcha says the plugin's message in place of magpie's "in its own app":
// the card, Settings' lines, and Check in now's answer; a relay's message
// is the site's refusal and follows magpie's sentence; with none, magpie's
// sentence alone.
test("a captcha says the plugin's own message wherever it is said", async () => {
  const app = await fs.readFile(path.join(assets, "app.js"), "utf8");
  const now = await fs.readFile(path.join(assets, "checkinnow.js"), "utf8");
  const fn = (src, name) => src.match(new RegExp(`\\nfunction ${name}\\([\\s\\S]*?\\n\\}`))[0];
  const hint = "今日每日积分待领取：请在今天 24:00 前到小浣熊客户端或网页版（https://xiaohuanxiong.com/work）「资源用量 › 积分明细」点「每日积分领取」，完成验证后到账";
  const t = (k, v) => k.replace(/\{(\w+)\}/g, (_, n) => v[n]);
  const ctx = { t, checkinVendorName: (r) => r.vendor };
  vm.runInNewContext([fn(app, "captchaSaid"), fn(now, "checkinNowLine"), "this.captchaSaid = captchaSaid; this.checkinNowLine = checkinNowLine;"].join("\n"), ctx);
  const plugin = { outcome: "captcha", by: "plugin:raccoon", vendor: "Raccoon", msg: hint };
  assert.equal(ctx.captchaSaid(plugin.by, plugin.msg), "Asks for a captcha · " + hint, "the card");
  assert.equal(ctx.captchaSaid(plugin.by, plugin.msg, "ann"), "ann is asked for a captcha · " + hint, "Settings' line");
  assert.equal(ctx.checkinNowLine(plugin, "ann").text, "ann is asked for a captcha · " + hint, "Check in now");
  assert.equal(ctx.checkinNowLine(plugin, "ann").bad, undefined, "a captcha isn't a failure");
  // no message, or only blanks: magpie's sentence
  for (const msg of [undefined, "", "  \n"]) {
    assert.equal(ctx.captchaSaid("plugin:raccoon", msg), "Asks for a captcha; check in in its own app");
    assert.equal(ctx.checkinNowLine({ ...plugin, msg }, "ann").text, "ann is asked for a captcha; check in in the app");
  }
  // a relay's message follows magpie's sentence, as the card always said it
  assert.equal(ctx.captchaSaid("relay:any", "Turnstile token is empty"), "Asks for a captcha; check in in its own app · Turnstile token is empty");
  assert.equal(ctx.checkinNowLine({ outcome: "captcha", by: "relay:any", msg: "Turnstile token is empty" }, "ann").text, "ann is asked for a captcha; check in in the app · Turnstile token is empty");
});

// #9960: an action_required is the user's to do, on every line that says
// a check-in: the card's Check in now stays for it (checkinDue), Settings'
// and Check in now's answers say it with the plugin's words, and it is
// never a failure.
test("an action_required is the user's to do, never a failure", async () => {
  const app = await fs.readFile(path.join(assets, "app.js"), "utf8");
  const now = await fs.readFile(path.join(assets, "checkinnow.js"), "utf8");
  const fn = (src, name) => src.match(new RegExp(`\\nfunction ${name}\\([\\s\\S]*?\\n\\}`))[0];
  const t = (k, v) => k.replace(/\{(\w+)\}/g, (_, n) => v[n]);
  const ctx = { t, checkinVendorName: (r) => r.vendor, wbToday: () => today, ciWho: (r) => r.name || r.user };
  vm.runInNewContext([fn(app, "pluginCheckinPending"), fn(app, "checkinDue"), fn(now, "wbCheckinLine"), fn(now, "checkinNowLine"),
    "this.checkinDue = checkinDue; this.wbCheckinLine = wbCheckinLine; this.checkinNowLine = checkinNowLine;"].join("\n"), ctx);
  const r = { user: "cy", by: "plugin:aistudio", vendor: "Google AI Studio", day: today, outcome: "action_required", msg: ACT };
  assert.equal(ctx.wbCheckinLine(r), "cy needs your action · " + ACT, "Settings' line");
  assert.equal(ctx.wbCheckinLine({ ...r, msg: "" }), "cy needs your action", "with no message");
  // the answer is the vm's own object: compared as JSON, not by prototype
  assert.equal(JSON.stringify(ctx.checkinNowLine(r, "cy")), JSON.stringify({ text: "cy needs your action · " + ACT }), "Check in now, not bad");
  assert.equal(ctx.checkinDue({ checkins: true, checkinBy: r.by, checkin: r }, today), true, "asked again by hand once done");
  assert.equal(ctx.checkinDue({ checkins: true, checkinBy: r.by, checkin: { ...r, outcome: "captcha" } }, today), false, "a captcha, as before");
});

const scrolls = (page) => page.evaluate(() => [scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop)].join(","));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    const w = words[lang];
    test(`${engine} ${lang}: a plugin's own check-in on its Usage card`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], asked = [];
      recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(lang, asked));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=usage");
      await settingsDrawn(page); // rows found are the ones that stay (#1659)
      const card = page.locator(".subscription-card", { hasText: "FakeCo" });
      await card.locator(".wb-checkin").first().waitFor();
      const rows = card.locator(".wb-checkin");
      assert.equal(await rows.count(), 3, "one line an account");
      const says = (await rows.locator(".ci-say").allInnerTexts()).map((s) => s.trim());
      if (w.done) assert.equal(says[0], w.done);
      assert.equal(says[1], w.captcha, "a captcha is said as such");
      assert.notEqual(await rows.nth(1).getAttribute("data-state"), "bad", "a captcha isn't a failure");
      // #9960: the user's to do, in the plugin's words: not no event, not failed
      assert.equal(says[2], w.action, "an action_required is said as the user's");
      assert.equal(await rows.nth(2).getAttribute("data-state"), "wait", "an action_required isn't a failure");
      // and Check in now stays, to ask again once the user has acted
      assert.equal(await card.locator(".ci-now").count(), 1, "Check in now for the action_required account");
      assert.match(await rows.first().locator(".ci-say").getAttribute("title"), /FakeCo/);
      assert.equal(await page.locator(".subscription-card", { hasText: "Codex" }).locator(".wb-checkin").count(), 0);
      const auto = card.locator(".ci-auto");
      assert.equal(await auto.count(), 1);
      if (w.auto) assert.equal((await auto.innerText()).trim(), w.auto);
      assert.match(await auto.getAttribute("title"), /FakeCo/);
      assert.equal(await auto.getAttribute("aria-pressed"), "false");

      const y = await scrolls(page);
      await auto.click();
      await page.waitForFunction(() => document.querySelector(".ci-auto")?.getAttribute("aria-pressed") === "true");
      assert.deepEqual(asked, [["set", { provider: "fakeco", on: true }]]);
      assert.equal(await scrolls(page), y, "the toggle moved the page");

      // Returning to the window calls load(true), replacing settings with
      // /api/state's raw shape. Wait for its allowance redraw as well.
      await page.evaluate(async () => { await load(true); await loadQuotas(); });
      assert.equal(await auto.getAttribute("aria-pressed"), "true", "saved auto check-in stays on after a state refresh");
      await auto.click();
      await page.waitForFunction(() => document.querySelector(".ci-auto")?.getAttribute("aria-pressed") === "false");
      assert.deepEqual(asked, [
        ["set", { provider: "fakeco", on: true }],
        ["set", { provider: "fakeco", on: false }],
      ], "the next click turns the saved setting off");
      await page.evaluate(async () => { await load(true); await loadQuotas(); });
      assert.equal(await auto.getAttribute("aria-pressed"), "false", "saved off stays off after a state refresh");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: two plugins checking in, each in its own provider's editor`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(lang, [], [{ id: "otherco", name: "OtherCo", on: true, checkins: [] }]));
      await watchSettingsReads(page);
      for (const [id, other] of [["fakeco", "otherco"], ["otherco", "fakeco"]]) {
        await openProvPrefs(page, id);
        await settingsDrawn(page);
        await page.locator(`.editor .prov-prefs .ci-plugin[data-provider="${id}"]`).waitFor();
        assert.equal(await page.locator(`.editor .prov-prefs .ci-plugin[data-provider="${other}"]`).count(), 0, "only its own");
      }
      assert.deepEqual(errors, []);
    });

    // #1065 (wolfing88, magpie in Docker): magpie web serving other
    // computers' agents still checks in with its own plugin accounts, so the
    // provider's editor keeps the check-in there too
    test(`${engine} ${lang}: a plugin's check-in in its provider's editor in gateway mode`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(lang, [], [], true));
      await watchSettingsReads(page);
      await openProvPrefs(page, "fakeco");
      await settingsDrawn(page);
      assert.equal(await page.evaluate(() => gatewayMode), true, "the page is in gateway mode");
      const row = page.locator('.editor .prov-prefs .ci-plugin[data-provider="fakeco"] > .row.pref:first-child');
      await row.waitFor();
      assert.match(await row.locator(".name").innerText(), /FakeCo/);
      assert.match((await row.locator(".sub").innerText()).replace(/\s+/g, " "), w.sub);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a plugin's check-in in its provider's editor at 440px`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 440, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], asked = [];
      recordNavigationErrors(page, engine, errors); // a goto in WebKit can cut off a fetch (#1350)
      await page.route("**/*", serve(lang, asked));
      await watchSettingsReads(page);
      await openProvPrefs(page, "fakeco");
      await settingsDrawn(page); // rows found are the ones that stay (#1659)
      assert.equal(await page.locator("#qoderList").isHidden(), true, "Qoder's check-in with no Qoder account");
      const row = page.locator('.editor .prov-prefs .ci-plugin[data-provider="fakeco"] > .row.pref:first-child');
      await row.waitFor();
      assert.match(await row.locator(".name").innerText(), /FakeCo/);
      assert.match((await row.locator(".sub").innerText()).replace(/\s+/g, " "), w.sub);
      const box = await row.boundingBox();
      assert(box.width > 0 && box.x + box.width <= 440, "the row fits at 440px");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "no sideways scroll");
      if (process.env.ARTIFACT_DIR) await row.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `plugin-checkin-${engine}-${lang}.png`) });
      // and on to its switch, under the editor's foot in a long language
      const on = row.locator(".segs button").nth(1);
      await inEditor(page, on);
      const y = await scrolls(page);
      const saved = page.waitForRequest((r) => new URL(r.url()).pathname === "/api/settings/plugin-checkin");
      await on.click();
      await saved;
      assert.deepEqual(asked, [["set", { provider: "fakeco", on: true }]]);
      await page.waitForFunction(() => document.querySelector('.editor .ci-plugin[data-provider="fakeco"] > .row.pref:first-child .segs .opt.on') === document.querySelectorAll('.editor .ci-plugin[data-provider="fakeco"] > .row.pref:first-child .segs .opt')[1]);
      assert.equal(await scrolls(page), y, "the switch moved the page");
      assert.equal(await page.locator("select").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
