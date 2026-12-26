// Run with Node's test runner and Playwright on the module path; see README.md.
// ntfy beside ServerChan (KFCMacdonald_s on X): Settings › Allowances has an
// ntfy row for a topic alone and, under Advanced, one for a server of one's
// own and its access token. The page never has the topic or the token back:
// after a save only the server and dots show, and neither is in any text of
// the page. Test sends to it, Remove takes the server and the token with the
// topic. The daily summary shows with it alone and goes with it. Every
// language, wide, a narrow window (560) and a phone, both engines; the API is
// faked here, and nothing reaches the network.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const TOPIC = "guiTest_alerts-topic-0123";
const TOKEN = "tk_guiTestTokenOnly0123456789abcde";
const OWN = "https://ntfy.example.com";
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
  // as api.go answers: whether it is set and on which server,
  // never the topic or the token; the summary goes with the last channel
  const answer = (next) => {
    const sets = ["barkKeySet", "telegramSet", "discordSet", "pushoverSet", "dingtalkSet", "serverChanSet", "ntfySet"];
    if (!next.ntfyTokenSet) delete next.ntfyTokenSet;
    if (!sets.some((k) => next[k])) delete next.barkDaily;
    if (!next.ntfyServer) delete next.ntfyServer;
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
      if ("ntfyServer" in body) next.ntfyServer = body.ntfyServer;
      if ("ntfyToken" in body) next.ntfyTokenSet = !!body.ntfyToken;
      if ("ntfyTopic" in body && !(next.ntfySet = !!body.ntfyTopic)) next.ntfyServer = next.ntfyTokenSet = "";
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
  en: { topic: "Topic", server: "ntfy server", token: "Access token (optional)", daily: "Daily summary", test: "Test", remove: "Remove", sent: "Sent to ntfy" },
  zh: { topic: "主题", server: "ntfy 服务器", token: "访问令牌（可选）", daily: "每日汇总", test: "测试", remove: "移除", sent: "已发送到 ntfy" },
  "zh-TW": { topic: "主題", server: "ntfy 伺服器", token: "存取權杖（選填）", daily: "每日彙總", test: "測試", remove: "移除", sent: "已傳送到 ntfy" },
  ja: { topic: "トピック", server: "ntfy サーバー", token: "アクセストークン（任意）", daily: "毎日のまとめ", test: "テスト", remove: "削除", sent: "ntfy に送信しました" },
  de: { topic: "Thema", server: "ntfy-Server", token: "Zugriffstoken (optional)", daily: "Tagesübersicht", test: "Testen", remove: "Entfernen", sent: "An ntfy gesendet" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [900, 560, 380]) {
      test(`${engine} ${lang} ${width}px: ntfy is set, tried and removed beside ServerChan`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce", timezoneId: ZONE })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-alert-ntfy.png`) });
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
          for (const s of [TOPIC, TOKEN]) assert.ok(!all.includes(s), "the topic or the token is in the page");
        };

        const topic = page.locator("#ntfyBox input.chat-ntfyTopic"), own = page.locator("#ntfyServerBox input.chat-ntfyServer"), token = page.locator("#ntfyServerBox input.chat-ntfyToken");
        // nothing in a row is past its edge, and its name is read whole
        const fits = async (id, what) => assert.deepEqual(await page.evaluate((id) => {
          const row = document.querySelector(id), r = row.getBoundingClientRect(), name = row.querySelector(".name");
          const out = [...row.querySelectorAll("*")].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.right > Math.min(r.right, innerWidth) + 1 || b.left < r.left - 1); }).map((e) => e.className || e.id);
          return name.scrollWidth > name.clientWidth + 1 ? [...out, "the name is cut off"] : out;
        }, id), [], what);
        await topic.waitFor();
        // under ServerChan, a name and no words under it; the topic shows as it
        // is typed, for ntfy takes any name, and the token doesn't
        assert.deepEqual(await page.evaluate(() => [document.querySelector("#serverchanRow").nextElementSibling.id, document.querySelector("#telegramApiRow").nextElementSibling.id]), ["ntfyRow", "ntfyServerRow"]);
        assert.equal((await page.locator("#ntfyRow .name").textContent()).trim(), "ntfy");
        assert.equal((await page.locator("#ntfyServerRow .name").textContent()).trim(), w.server);
        assert.equal(await page.locator("#ntfyRow .sub, #ntfyServerRow .sub").count(), 0, "no words under the names");
        assert.equal(await page.locator("#ntfyBox input").count(), 1, "the row asks for the topic alone");
        assert.equal(await own.isVisible(), false, "Advanced is folded with no server set");
        for (const [i, label, hint, type] of [[topic, w.topic, w.topic, "text"], [own, w.server, "https://ntfy.sh", "url"], [token, w.token, w.token, "password"]]) {
          assert.deepEqual([await i.getAttribute("aria-label"), await i.getAttribute("placeholder"), await i.getAttribute("type")], [label, hint, type]);
        }
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "no summary with nothing set");
        await reach(page, page.locator("#ntfyBox .bark-save"));
        await fits("#ntfyRow", "the topic");

        // no topic saves nothing and asks for it
        await page.locator("#ntfyBox .bark-save").click();
        await page.waitForTimeout(150);
        assert.equal(posts.length, 0, "saved with no topic");
        assert.equal(await topic.evaluate((e) => document.activeElement === e), true, "the empty topic is asked for");
        await topic.fill(TOPIC);
        await topic.press("Enter");
        assert.deepEqual(await posted(1), { path: "channels", ntfyTopic: TOPIC });
        await page.locator("#ntfyBox .bark-key").waitFor();
        assert.equal(await page.locator("#ntfyBox input").count(), 0, "no field left");
        assert.equal(await page.locator("#ntfyBox .bark-server").textContent(), "ntfy.sh");
        assert.deepEqual(await page.locator("#ntfyBox button").allTextContents(), [w.test, w.remove]);
        assert.equal(await own.isVisible(), false, "Advanced opened for ntfy.sh");
        await fits("#ntfyRow", "once set");

        // the summary is there with ntfy alone
        await page.locator("#barkDailyRow").waitFor({ state: "visible" });
        assert.equal((await page.locator("#barkDailyRow .name").textContent()).trim(), w.daily);

        // a server of one's own, with its access token wide and alone narrow
        await reach(page, page.locator("#usageMore > summary"));
        await page.locator("#usageMore > summary").click();
        await reach(page, page.locator("#ntfyServerBox .bark-save"));
        await fits("#ntfyServerRow", "the server");
        for (const i of [own, token]) assert.equal(await i.evaluate((e) => {
          const c = document.createElement("canvas").getContext("2d"), s = getComputedStyle(e);
          c.font = s.font;
          return c.measureText(e.placeholder).width <= e.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight);
        }), true, "what the empty field says is cut off");
        const signed = width > 600;
        await own.fill(OWN);
        if (signed) await token.fill(TOKEN);
        await page.locator("#ntfyServerBox .bark-save").click();
        assert.deepEqual(await posted(2), { path: "channels", ntfyServer: OWN, ntfyToken: signed ? TOKEN : "" });
        await page.locator("#ntfyServerBox .bark-server").waitFor();
        assert.equal(await page.locator("#ntfyServerBox .bark-server").textContent(), "ntfy.example.com");
        assert.equal(await page.locator("#ntfyServerBox .bark-key").count(), signed ? 1 : 0, "dots for a token, and only for one");
        assert.deepEqual(await page.locator("#ntfyServerBox button").allTextContents(), [w.remove]);
        assert.equal(await page.locator("#ntfyBox .bark-server").textContent(), "ntfy.example.com");
        await fits("#ntfyServerRow", "the server once set");
        await fits("#ntfyRow", "once on one's own server");
        await secretsGone();

        await reach(page, page.locator("#ntfyBox .bark-test"));
        await page.locator("#ntfyBox .bark-test").click();
        assert.deepEqual(await posted(3), { path: "test", to: "ntfy" });
        await page.getByText(w.sent).first().waitFor();

        // the server removed alone leaves the topic, on ntfy.sh again
        if (!signed) {
          await reach(page, page.locator("#ntfyServerBox .bark-remove"));
          await page.locator("#ntfyServerBox .bark-remove").click();
          assert.deepEqual(await posted(4), { path: "channels", ntfyServer: "", ntfyToken: "" });
          await own.waitFor();
          assert.equal(await page.locator("#ntfyBox .bark-server").textContent(), "ntfy.sh");
          assert.equal(await page.locator("#ntfyBox .bark-key").count(), 1, "the topic went with its server");
          await reach(page, page.locator("#ntfyBox .bark-remove"));
        }
        // Remove takes the server and the token too, and the summary with them
        await page.locator("#ntfyBox .bark-remove").click();
        assert.deepEqual(await posted(signed ? 4 : 5), { path: "channels", ntfyTopic: "" });
        await topic.waitFor();
        await own.waitFor();
        for (const i of [topic, own, token]) assert.equal(await i.inputValue(), "");
        assert.equal(await page.locator("#barkDailyRow").isHidden(), true, "a summary with nowhere to go");
        assert.deepEqual(errors, []);
      });
    }
  }
}
