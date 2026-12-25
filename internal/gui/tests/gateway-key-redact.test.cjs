// A gateway key's masking (y0ngb1n on X): a badge on the key's row, shown
// always while set and on hover while not, opens the app's menu (no native
// select): as Settings say, On or Off. It sends "redact-key"; a read-only
// key has none. A key that follows the settings says what they do now,
// on or off, styled as not set (CNSA0422 on X: a bare "Masking" read as
// off while the key's requests were masked).
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { clickUnset } = require("./fixtures/key-badge.cjs");
const { watchSettingsReads, settingsDrawn } = require("./reader.cjs");

const words = {
  en: { label: "Masking", follow: "Follow Settings", on: "On", off: "Off", badgeOn: "Masking on", badgeOff: "Masking off", followTip: "This key's requests are masked as Settings › Privacy & Security says" },
  zh: { label: "脱敏", follow: "跟随设置", on: "开启", off: "关闭", badgeOn: "脱敏：开", badgeOff: "脱敏：关", followTip: "这个密钥的请求按设置 › 隐私与安全的脱敏规则处理" },
  "zh-TW": { label: "脫敏", follow: "跟隨設定", on: "開啟", off: "關閉", badgeOn: "脫敏：開", badgeOff: "脫敏：關", followTip: "這個金鑰的請求依設定 › 隱私與安全的脫敏規則處理" },
  ja: { label: "マスク", follow: "設定に従う", on: "オン", off: "オフ", badgeOn: "マスク オン", badgeOff: "マスク オフ", followTip: "このキーのリクエストは設定 › プライバシーと安全のとおりにマスクされます" },
  de: { label: "Maskierung", follow: "Wie in den Einstellungen", on: "An", off: "Aus", badgeOn: "Maskierung an", badgeOff: "Maskierung aus", followTip: "Anfragen dieses Schlüssels werden maskiert, wie es Einstellungen › Datenschutz & Sicherheit sagt" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const [lang, w] of Object.entries(words)) for (const [masks, settings] of [[true, { redact: true }], [true, { redactWords: ["acmecorp"] }], [false, {}]]) {
      test(`${engine} ${width} ${lang} ${JSON.stringify(settings)}: a key's masking is set from the app's menu`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, settings, keyHolds: { server: { redact: "off" }, laptop: { readOnly: true } } }));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=gateway");
        // the page draws its keys again once its settings are in (renderGatewayOwn):
        // a row read before then can be the one replaced (#9099)
        await settingsDrawn(page);
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        const badge = (id) => row(id).locator(".key-redact");
        const item = (name) => page.locator(".proto-menu .pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) });
        const sent = () => events.filter((e) => e.action === "redact-key").map((e) => e.body);
        const reads = (id, text) => page.waitForFunction(([id, text]) => document.querySelector(`#gatewayKeys .acc[data-key="${id}"] .key-redact`)?.textContent === text, [id, text]);

        // set: said always, not only on hover; a read-only key has none
        await page.mouse.move(0, 0);
        assert.equal(await badge("server").textContent(), w.badgeOff);
        await page.waitForFunction(() => { const b = document.querySelector('#gatewayKeys .acc[data-key="server"] .key-redact'); return b && getComputedStyle(b).opacity === "1"; });
        assert.equal(await badge("server").getAttribute("aria-label"), w.label);
        assert.equal(await badge("laptop").count(), 0);
        // unset: on hover only, saying what Settings › Privacy & Security does now,
        // styled as not set, with the follow tooltip
        const follows = masks ? w.badgeOn : w.badgeOff;
        await page.waitForFunction(() => { const b = document.querySelector('#gatewayKeys .acc[data-key="work"] .key-redact'); return b && getComputedStyle(b).opacity === "0"; });
        await row("work").hover();
        assert.equal(await badge("work").textContent(), follows);
        assert.equal(await badge("work").evaluate((b) => b.classList.contains("set")), false);
        assert.equal(await badge("work").getAttribute("title"), w.followTip);

        await clickUnset(row("work"), badge("work"));
        await page.locator(".proto-menu").waitFor();
        assert.equal(await page.locator(".proto-menu .pm-head").textContent(), w.label);
        await item(w.on).click();
        await reads("work", w.badgeOn);
        assert.deepEqual(sent(), [{ key: "work", redact: "on" }]);

        await row("server").hover();
        await badge("server").click();
        await item(w.follow).click();
        // off and follow-while-off read the same: the badge is drawn again,
        // not set
        await page.waitForFunction(([text]) => { const b = document.querySelector('#gatewayKeys .acc[data-key="server"] .key-redact'); return b?.textContent === text && !b.classList.contains("set"); }, [follows]);
        assert.deepEqual(sent().at(-1), { key: "server", redact: "" });

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.equal(await page.locator("select").count(), 0, "no native select");
        assert.deepEqual(errors, []);
      });
    }
  }
}
