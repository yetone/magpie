// Run with Node's test runner and Playwright on the module path; see README.md.
// DingTalk and ServerChan beside Pushover (yingxianyu on X): Settings ›
// Usage has a DingTalk row, where a custom robot's webhook and its optional
// signing secret are saved, and a ServerChan row for a SendKey. The page
// never has any of them back: after the save only dots show, and none is in
// any text of the page. Test sends to each, Remove takes it away. The daily
// summary shows with either alone and goes once the last is removed. Every
// language, wide and narrow, both engines; the API is faked here, and
// nothing reaches the network.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const TOKEN = "f3b1c0de9a8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c5b4a392817060f5e";
const HOOK = "https://oapi.dingtalk.com/robot/send?access_token=" + TOKEN;
const SECRET = "SECa1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef0123456789abcdef";
const KEY = "SCT123456TguiTestSendKeyOnly0123";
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
    const sets = ["barkKeySet", "telegramSet", "discordSet", "pushoverSet", "dingtalkSet", "serverChanSet"];
    if (!sets.some((k) => next[k])) delete next.barkDaily;
    for (const k of sets) if (!next[k]) delete next[k];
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
      if ("dingtalkWebhook" in body) next.dingtalkSet = !!body.dingtalkWebhook;
      if ("serverChanKey" in body) next.serverChanSet = !!body.serverChanKey;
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
  en: { ding: "DingTalk", sc: "ServerChan", hook: "Webhook URL", secret: "Secret (optional)", daily: "Daily summary", test: "Test", remove: "Remove", sentDing: "Sent to DingTalk", sentSc: "Sent to ServerChan" },
  zh: { ding: "钉钉", sc: "Server酱", hook: "Webhook 地址", secret: "加签密钥（可选）", daily: "每日汇总", test: "测试", remove: "移除", sentDing: "已发送到钉钉", sentSc: "已发送到 Server酱" },
  "zh-TW": { ding: "釘釘", sc: "Server醬", hook: "Webhook 網址", secret: "加簽密鑰（選填）", daily: "每日彙總", test: "測試", remove: "移除", sentDing: "已傳送到釘釘", sentSc: "已傳送到 Server醬" },
  ja: { ding: "DingTalk", sc: "ServerChan", hook: "Webhook URL", secret: "署名シークレット（任意）", daily: "毎日のまとめ", test: "テスト", remove: "削除", sentDing: "DingTalk に送信しました", sentSc: "ServerChan に送信しました" },
  de: { ding: "DingTalk", sc: "ServerChan", hook: "Webhook-URL", secret: "Signatur-Secret (optional)", daily: "Tagesübersicht", test: "Testen", remove: "Entfernen", sentDing: "An DingTalk gesendet", sentSc: "An ServerChan gesendet" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [900, 380]) {
      test(`${engine} ${lang} ${width}px: DingTalk and ServerChan are set, tried and removed beside Pushover`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce", timezoneId: ZONE })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-alert-dingtalk-serverchan.png`) });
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
          for (const s of [TOKEN, SECRET, KEY]) assert.ok(!all.includes(s), "a webhook, secret or key is in the page");
        };

        const hook = page.locator("#dingtalkBox input.chat-dingtalkWebhook"), secret = page.locator("#dingtalkBox input.chat-dingtalkSecret");
        const key = page.locator("#serverchanBox input.chat-serverChanKey");
        await hook.waitFor();
        // under Pushover, in this order, a name and no words under it, every field hidden as typed
        assert.deepEqual(await page.evaluate(() => [document.querySelector("#pushoverRow").nextElementSibling.id, document.querySelector("#dingtalkRow").nextElementSibling.id]), ["dingtalkRow", "serverchanRow"]);
        assert.equal((await page.locator("#dingtalkRow .name").textContent()).trim(), w.ding);
        assert.equal((await page.locator("#serverchanRow .name").textContent()).trim(), w.sc);
        assert.equal(await page.locator("#dingtalkRow .sub, #serverchanRow .sub").count(), 0, "no words under the names");
        assert.equal(await hook.getAttribute("placeholder"), w.hook);
        assert.equal(await secret.getAttribute("placeholder"), w.secret);
        assert.equal(await key.getAttribute("placeholder"), "SendKey");
        for (const i of [hook, secret, key]) assert.equal(await i.getAttribute("type"), "password");
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "no summary with nothing set");

        // a secret with no webhook saves nothing and asks for the webhook
        await reach(page, page.locator("#dingtalkBox .bark-save"));
        await secret.fill(SECRET);
        await page.locator("#dingtalkBox .bark-save").click();
        await page.waitForTimeout(150);
        assert.equal(posts.length, 0, "saved with no webhook");
        assert.equal(await page.evaluate(() => document.activeElement && document.activeElement.classList.contains("chat-dingtalkWebhook")), true, "the empty webhook is asked for");
        // the secret is optional: wide saves it, narrow saves the webhook alone
        const signed = width > 500;
        if (!signed) await secret.fill("");
        await hook.fill(HOOK);
        await hook.press("Enter");
        assert.deepEqual(await posted(1), { path: "channels", dingtalkWebhook: HOOK, dingtalkSecret: signed ? SECRET : "" });
        await page.locator("#dingtalkBox .bark-key").waitFor();
        assert.equal(await page.locator("#dingtalkBox input").count(), 0, "no field left");
        assert.deepEqual(await page.locator("#dingtalkBox button").allTextContents(), [w.test, w.remove]);

        // the summary is there with DingTalk alone
        await page.locator("#barkDailyRow").waitFor({ state: "visible" });
        assert.equal((await page.locator("#barkDailyRow .name").textContent()).trim(), w.daily);

        // ServerChan: the key alone
        await reach(page, page.locator("#serverchanBox .bark-save"));
        await page.locator("#serverchanBox .bark-save").click();
        await page.waitForTimeout(150);
        assert.equal(posts.length, 1, "saved with no key");
        await key.fill(KEY);
        await key.press("Enter");
        assert.deepEqual(await posted(2), { path: "channels", serverChanKey: KEY });
        await page.locator("#serverchanBox .bark-key").waitFor();
        assert.deepEqual(await page.locator("#serverchanBox button").allTextContents(), [w.test, w.remove]);
        await secretsGone();

        await page.locator("#dingtalkBox .bark-test").click();
        assert.deepEqual(await posted(3), { path: "test", to: "dingtalk" });
        await page.getByText(w.sentDing).first().waitFor();
        await page.locator("#serverchanBox .bark-test").click();
        assert.deepEqual(await posted(4), { path: "test", to: "serverchan" });
        await page.getByText(w.sentSc).first().waitFor();

        const over = await page.evaluate(() => {
          const rows = [...document.querySelectorAll("#dingtalkRow, #serverchanRow, #barkDailyRow")];
          return rows.flatMap((row) => { const r = row.getBoundingClientRect(); return [...row.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > Math.max(r.right, innerWidth) + 1).map((e) => e.className || e.id); });
        });
        assert.deepEqual(over, [], "nothing past the edge");

        // Remove each: the summary stays while one is left, and goes with the last
        await reach(page, page.locator("#dingtalkBox .bark-remove"));
        await page.locator("#dingtalkBox .bark-remove").click();
        assert.deepEqual(await posted(5), { path: "channels", dingtalkWebhook: "", dingtalkSecret: "" });
        await hook.waitFor();
        assert.equal(await page.locator("#barkDailyRow").isHidden(), false, "the summary went with ServerChan still set");
        await reach(page, page.locator("#serverchanBox .bark-remove"));
        await page.locator("#serverchanBox .bark-remove").click();
        assert.deepEqual(await posted(6), { path: "channels", serverChanKey: "" });
        await key.waitFor();
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "a summary with nowhere to go");
        assert.deepEqual(errors, []);
      });
    }
  }
}
