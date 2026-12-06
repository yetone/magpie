// Run with Node's test runner and Playwright on the module path; see README.md.
// Pushover beside Telegram and Discord (VersunPan on X): Settings › Usage has
// a Pushover row, where the user's key and an app's API token are saved. The
// page never has either back: after the save only dots show, and neither is
// in any text of the page. Test sends to Pushover, Remove takes it away. The
// daily summary shows with Pushover alone and goes once it is removed. Every
// language, wide and narrow, both engines; the API is faked here, and nothing
// reaches the network.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const USER = "uQiRzpo4DXghDmr9QzzfQu27cmVRsG";
const TOKEN = "azGDORePK8gMaC0QOYAMyEEuzJnyUi";
const ZONE = "Asia/Shanghai";

function server(lang, posts) {
  const fixed = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", dock: false, dockWindow: false, proxy: "",
    redact: true, redactPersonal: false, redactWords: [], codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "",
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "", version: "0.1.900", dir: "~/.config/magpie",
    gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, turnDoneAlert: 0, featuresOff: [],
  };
  let cur = fixed;
  // as api.go answers: whether it is set, never the token or the key; the
  // summary goes with the last channel
  const answer = (next) => {
    if (!next.barkKeySet && !next.telegramSet && !next.discordSet && !next.pushoverSet) delete next.barkDaily;
    for (const k of ["barkKeySet", "telegramSet", "discordSet", "pushoverSet"]) if (!next[k]) delete next[k];
    cur = next;
    return cur;
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,featuresOff:[]};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: fixed.fx });
    if (url.pathname === "/api/settings/alert-channels") {
      const body = req.postDataJSON();
      posts.push({ path: "channels", ...body });
      const next = { ...cur };
      if ("pushoverToken" in body || "pushoverUser" in body) next.pushoverSet = !!body.pushoverToken && !!body.pushoverUser;
      return json(answer(next));
    }
    if (url.pathname === "/api/settings/bark") {
      const body = req.postDataJSON();
      posts.push({ path: "bark", ...body });
      const next = { ...cur };
      if ("daily" in body) next.barkDaily = body.daily;
      return json(answer(next));
    }
    if (url.pathname === "/api/alert-channels/test") { posts.push({ path: "test", ...req.postDataJSON() }); return json({ ok: true }); }
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { user: "User key", token: "API token", daily: "Daily summary", test: "Test", remove: "Remove", sent: "Sent to Pushover" },
  zh: { user: "用户密钥", token: "API Token", daily: "每日汇总", test: "测试", remove: "移除", sent: "已发送到 Pushover" },
  "zh-TW": { user: "使用者金鑰", token: "API Token", daily: "每日彙總", test: "測試", remove: "移除", sent: "已傳送到 Pushover" },
  ja: { user: "ユーザーキー", token: "API トークン", daily: "毎日のまとめ", test: "テスト", remove: "削除", sent: "Pushover に送信しました" },
  de: { user: "Benutzerschlüssel", token: "API-Token", daily: "Tagesübersicht", test: "Testen", remove: "Entfernen", sent: "An Pushover gesendet" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [900, 380]) {
      test(`${engine} ${lang} ${width}px: Pushover is set, tried and removed beside Telegram and Discord`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce", timezoneId: ZONE })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-alert-pushover.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", server(lang, posts));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=settings&tab=usage");
        await settingsDrawn(page);
        const w = words[lang];
        const posted = async (n) => { for (let i = 0; i < 100 && posts.length < n; i++) await page.waitForTimeout(20); assert.equal(posts.length, n, "posts " + JSON.stringify(posts)); return posts[n - 1]; };
        const secretsGone = async () => {
          const all = await page.evaluate(() => document.documentElement.outerHTML + JSON.stringify([...document.querySelectorAll("input")].map((i) => i.value)));
          assert.ok(!all.includes(USER) && !all.includes(TOKEN), "the user key or the token is in the page");
        };

        const user = page.locator("#pushoverBox input.chat-pushoverUser"), token = page.locator("#pushoverBox input.chat-pushoverToken");
        await user.waitFor();
        // under Discord, a name and no words under it, both fields hidden as typed
        assert.equal(await page.evaluate(() => document.querySelector("#discordRow").nextElementSibling.id), "pushoverRow");
        assert.equal((await page.locator("#pushoverRow .name").textContent()).trim(), "Pushover");
        assert.equal(await page.locator("#pushoverRow .sub").count(), 0, "no words under the name");
        assert.equal(await user.getAttribute("placeholder"), w.user);
        assert.equal(await token.getAttribute("placeholder"), w.token);
        assert.equal(await user.getAttribute("type"), "password");
        assert.equal(await token.getAttribute("type"), "password");
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "no summary with nothing set");

        // a user key with no token saves nothing and asks for the token
        await reach(page, page.locator("#pushoverBox .bark-save"));
        await user.fill(USER);
        await page.locator("#pushoverBox .bark-save").click();
        await page.waitForTimeout(150);
        assert.equal(posts.length, 0, "saved with no token");
        assert.equal(await page.evaluate(() => document.activeElement && document.activeElement.classList.contains("chat-pushoverToken")), true, "the empty token is asked for");
        await token.fill(TOKEN);
        await token.press("Enter");
        assert.deepEqual(await posted(1), { path: "channels", pushoverUser: USER, pushoverToken: TOKEN });

        // written and never shown: dots, Test and Remove
        await page.locator("#pushoverBox .bark-key").waitFor();
        assert.equal(await page.locator("#pushoverBox input").count(), 0, "no field left");
        assert.equal(await page.locator("#pushoverBox .bark-server").count(), 0, "the user key is shown");
        assert.deepEqual(await page.locator("#pushoverBox button").allTextContents(), [w.test, w.remove]);
        await secretsGone();

        // the daily summary is there with Pushover alone
        await page.locator("#barkDailyRow").waitFor({ state: "visible" });
        assert.equal((await page.locator("#barkDailyRow .name").textContent()).trim(), w.daily);
        await page.locator("#barkDailySegs .opt").nth(1).click();
        assert.deepEqual(await posted(2), { path: "bark", daily: "21:00", zone: ZONE });
        await page.locator("#barkDailySegs input.at").waitFor();

        await page.locator("#pushoverBox .bark-test").click();
        assert.deepEqual(await posted(3), { path: "test", to: "pushover" });
        await page.getByText(w.sent).first().waitFor();

        const over = await page.evaluate(() => {
          const rows = [...document.querySelectorAll("#pushoverRow, #barkDailyRow")];
          return rows.flatMap((row) => { const r = row.getBoundingClientRect(); return [...row.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > Math.max(r.right, innerWidth) + 1).map((e) => e.className || e.id); });
        });
        assert.deepEqual(over, [], "nothing past the edge");

        // Remove: both go, and the summary with them
        await reach(page, page.locator("#pushoverBox .bark-remove"));
        await page.locator("#pushoverBox .bark-remove").click();
        assert.deepEqual(await posted(4), { path: "channels", pushoverUser: "", pushoverToken: "" });
        await user.waitFor();
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "a summary with nowhere to go");
        assert.deepEqual(errors, []);
      });
    }
  }
}
