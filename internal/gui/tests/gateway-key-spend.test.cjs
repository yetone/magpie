// What each gateway key has used today, this month and in all, in tokens
// and estimated cost, under its row on the Gateway page, limited or not
// (CorrectRoad on X: each key's spend in dollars, as sub2api shows it).
// A key never used says nothing, and the line wraps whole at 360px.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const day = 864e5;
const spend = (today, month, total) => ({ today, month, total });
const keys = () => [
  { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111",
    spend: spend({ calls: 3, tokens: 1750, cost: 0.004, unpriced: 1 }, { calls: 40, tokens: 125000, cost: 1.25 }, { calls: 120, tokens: 2400000, cost: 31.5 }) },
  { id: "server", name: "Server", masked: "sk-magpie-key-…222222",
    limit: { period: "day", tokens: 1000000 },
    used: { period: "day", start: new Date(Date.now() - day / 2).toISOString(), reset: new Date(Date.now() + day / 2).toISOString(), calls: 12,
      tokens: 250000, cost: 0.8, tokenLimit: 1000000, tokensLeft: 750000, costLeft: 0, spent: false },
    spend: spend({}, {}, { calls: 7, tokens: 9000, cost: 0.02 }) },
  { id: "work", name: "Work", masked: "sk-magpie-key-…333333", spend: spend({}, {}, {}) },
];
const NEW = ["This month", "In all"];
const words = {
  en: { when: ["Today", "This month", "In all"], tokens: "1.8K tokens", calls: "3 calls", unpriced: /1 calls without a known price/ },
  zh: { when: ["今天", "本月", "累计"], tokens: "1.8K token", calls: "3 次调用", unpriced: /1 次调用无价格/ },
  "zh-TW": { when: ["今天", "本月", "累計"], tokens: "1.8K token", calls: "3 次呼叫" },
  ja: { when: ["今日", "今月", "累計"], tokens: "1.8K トークン", calls: "3 回の呼び出し" },
  de: { when: ["Heute", "Dieser Monat", "Insgesamt"], tokens: "1.8K Token", calls: "3 Aufrufe" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1000, 360]) {
      test(`${engine} ${lang} ${width}: a gateway key's spend is under its row, limited or not`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const events = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, "light", events, { lan: true, keys: keys() }));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
        const w = words[lang];
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every new string has its ${lang}`);
        }
        const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
        // a key with no limit shows what it used, in tokens and dollars
        const laptop = row("laptop").locator(".key-spend");
        assert.equal(await laptop.count(), 1);
        assert.equal(await row("laptop").locator(".key-limit").count(), 0, "no limit line without a limit");
        const segs = laptop.locator(":scope > span");
        assert.equal(await segs.count(), 3);
        assert.deepEqual(await laptop.locator(".ks-when").allTextContents(), w.when);
        const [today, month, total] = await segs.allTextContents();
        assert.ok(today.includes(w.tokens) && today.includes("$0.004+"), today);
        assert.ok(month.includes("$1.25"), month);
        assert.ok(total.includes("$31.50"), total);
        const tip = await segs.first().getAttribute("title");
        assert.ok(tip.includes(w.calls), tip);
        if (w.unpriced) assert.match(tip, w.unpriced);
        // a limited key shows its limit and its spend; a window with
        // nothing in it says so
        assert.equal(await row("server").locator(".key-limit").count(), 1);
        const server = await row("server").locator(".key-spend > span").allTextContents();
        assert.ok(server[0].endsWith("—") && server[1].endsWith("—"), server.join(" | "));
        assert.ok(server[2].includes("$0.020"), server[2]);
        // a key never used says nothing
        assert.equal(await row("work").locator(".key-spend").count(), 0);
        // no coloured left border, no overflow, and each part on one line
        const box = await page.evaluate(() => {
          const line = document.querySelector('#gatewayKeys .acc[data-key="laptop"] .key-spend');
          const keysBox = document.querySelector("#gatewayKeys").getBoundingClientRect();
          return {
            border: getComputedStyle(line).borderLeftStyle,
            over: document.documentElement.scrollWidth - document.documentElement.clientWidth,
            out: [...line.children].some((s) => s.getBoundingClientRect().right > keysBox.right + 0.5),
            heights: [...line.children].map((s) => Math.round(s.getBoundingClientRect().height)),
            lh: parseFloat(getComputedStyle(line).lineHeight) || 16,
          };
        });
        assert.equal(box.border, "none");
        assert.ok(box.over <= 0, `page overflows by ${box.over}px`);
        assert.ok(!box.out, "a part of the line runs past the list");
        assert.ok(box.heights.every((h) => h <= box.lh * 1.5), `a part wrapped: ${box.heights} at ${box.lh}`);
        if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator("#gatewayKeys").screenshot({ path: `${process.env.ARTIFACT_DIR}/key-spend-${engine}-${width}.png` });
        assert.deepEqual(errors, []);
      });
    }
  }
}
