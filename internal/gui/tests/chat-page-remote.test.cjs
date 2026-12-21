// Run with Node's test runner and Playwright on the module path; see README.md.
// GeorgeGogoC on X: the Gateway card's Chat page opened 127.0.0.1 on a page
// another computer opened (the app's Browser access, magpie web), which is
// that computer's own address, with no magpie behind it. It opens in that
// browser at the address the page was opened at, whose port hands the chat
// page to the gateway, while magpie is shared; not shared, no address of
// magpie's answers that browser, so it opens nothing and says to choose
// Local network, and once that is chosen it opens there. On this computer
// (localhost) and in the app it opens 127.0.0.1 as before. Chromium and
// WebKit, every language, wide and narrow.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const LOCAL = "http://127.0.0.1:3999";
const LAN = "http://192.168.1.10:3999";
const AT = "http://203.0.113.7:8080"; // another computer's way to the page's port
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const share = {
  en: "Another computer opens the chat page only while magpie is shared: choose Local network below",
  zh: "从其他电脑打开聊天页面，需要先共享 magpie：在下方选「局域网」",
  "zh-TW": "從其他電腦開啟聊天頁面，需要先共享 magpie：在下方選「區域網」",
  ja: "別のコンピューターからチャットページを開くには、magpie を共有してください：下の「ローカルネットワーク」を選びます",
  de: "Ein anderer Computer öffnet die Chat-Seite nur, solange magpie geteilt ist: unten „Lokales Netzwerk“ wählen",
  ko: "다른 컴퓨터에서 채팅 페이지를 열려면 magpie를 공유해야 해요: 아래에서 「로컬 네트워크」를 선택하세요",
};

async function setup(t, engine, lang, width, at, options) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // a page in a browser opens a link in a tab of its own (app.js api
  // "open"); the app asks magpie to open it (/api/open)
  await page.addInitScript(() => { window.__opened = []; window.open = (u) => { window.__opened.push(u); return null; }; });
  const asked = [];
  page.on("request", (r) => { if (new URL(r.url()).pathname === "/api/open") asked.push(r.postDataJSON().url); });
  const opened = async () => [...await page.evaluate(() => window.__opened), ...asked];
  await page.route("**/*", fixture(lang, "light", [], { lanURLs: [LAN], settings: { gateway: LOCAL }, ...options }));
  await page.goto(at + "/?view=gateway");
  await page.locator("#gateway .gw-chat").waitFor();
  const chat = async () => {
    await page.locator("#gateway .gw-chat").click();
    // a tab opened, magpie asked to open it, or the line said why not
    for (let i = 0; i < 60; i++) {
      if ((await opened()).length || await page.evaluate(() => !!document.querySelector("#status")?.textContent)) break;
      await page.waitForTimeout(100);
    }
  };
  return { page, errors, opened, chat };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: not shared, another computer's page opens no 127.0.0.1 and says to share, then opens its own address`, async (t) => {
        const { page, errors, opened, chat } = await setup(t, engine, lang, width, AT, { lan: false, web: true });
        await chat();
        assert.equal((await page.locator("#status").textContent()).trim(), share[lang]);
        assert.deepEqual(await opened(), []);
        // Local network, on the switch below the card
        await page.locator('#gatewayLan .gw-share button[data-seg="on"]').click();
        await page.locator('#gatewayLan .gw-share button[data-seg="on"].on').waitFor();
        await page.waitForFunction(() => document.querySelector("#gatewayLan .gw-url code"));
        await page.evaluate(() => { document.querySelector("#status").textContent = ""; });
        await chat();
        assert.deepEqual(await opened(), [AT + "/deepseek-chat/"]);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "Gateway wider than the window");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: shared, another computer's page opens the chat page at its own address`, async (t) => {
        const { errors, opened, chat } = await setup(t, engine, lang, width, AT, { lan: true, web: true });
        await chat();
        assert.deepEqual(await opened(), [AT + "/deepseek-chat/"]);
        assert.deepEqual(errors, []);
      });
    }
  }

  // this computer's browser, and the app: 127.0.0.1, as before
  for (const [name, at, options] of [
    ["not shared, opened on this computer", "http://localhost:3430", { lan: false, web: true }],
    ["shared, opened on this computer", "http://127.0.0.1:3430", { lan: true, web: true }],
    ["the app", "http://magpie.test", { lan: false, web: false }],
  ]) {
    test(`${engine}: ${name}, the chat page opens at 127.0.0.1`, async (t) => {
      const { errors, opened, chat } = await setup(t, engine, "en", 1100, at, options);
      await chat();
      assert.deepEqual(await opened(), [LOCAL + "/deepseek-chat/"]);
      assert.deepEqual(errors, []);
    });
  }
}
