// The Gateway page's Hide usage (chen on Discord): beside Account groups
// in the Gateway keys header, it leaves every key's usage line (today,
// this month, in all) off the list, so it reads clean, and Show usage
// brings them back. The choice is magpie's (settings.json,
// gateway-key-usage), so it holds over a reload, a restart and an
// update, a Docker image pulled again included. A key's limit line
// stays; with no usage line to hide there is no button.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const day = 864e5;
const spend = (today, month, total) => ({ today, month, total });
const keys = () => [
  { id: "laptop", name: "Laptop", masked: "sk-magpie-key-…111111",
    spend: spend({ calls: 3, tokens: 1750, cost: 0.004 }, { calls: 40, tokens: 125000, cost: 1.25 }, { calls: 120, tokens: 10800, cost: 0.18 }) },
  { id: "server", name: "Server", masked: "sk-magpie-key-…222222",
    limit: { period: "day", tokens: 1000000 },
    used: { period: "day", start: new Date(Date.now() - day / 2).toISOString(), reset: new Date(Date.now() + day / 2).toISOString(), calls: 12,
      tokens: 250000, cost: 0.8, tokenLimit: 1000000, tokensLeft: 750000, costLeft: 0, spent: false },
    spend: spend({}, {}, { calls: 7, tokens: 9000, cost: 0.02 }) },
  { id: "work", name: "Work", masked: "sk-magpie-key-…333333", spend: spend({}, {}, {}) },
];
const NEW = ["Hide usage", "Show usage"];
const words = {
  en: ["Hide usage", "Show usage"],
  zh: ["隐藏用量", "显示用量"],
  "zh-TW": ["隱藏用量", "顯示用量"],
  ja: ["使用量を隠す", "使用量を表示"],
  de: ["Nutzung ausblenden", "Nutzung zeigen"],
  ko: ["사용량 숨기기", "사용량 표시"],
};

async function open(engine, lang, width, t, options = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const events = [], errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", fixture(lang, "light", events, { lan: true, keys: keys(), ...options }));
  const load = async () => {
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
  };
  await load();
  return { page, events, errors, load };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1000, 360]) {
      test(`${engine} ${lang} ${width}: Hide usage leaves the keys' usage lines off, through a reload`, async (t) => {
        const { page, events, errors, load } = await open(engine, lang, width, t);
        const [hide, show] = words[lang];
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, keys]) => keys.filter((k) => !I18N[lang]?.[k]), [lang, NEW]);
          assert.deepEqual(missing, [], `every new string has its ${lang}`);
        }
        const btn = page.locator("#gatewayKeysBlock .row-head #gatewayKeysUsage");
        const spends = page.locator("#gatewayKeys .key-spend");
        const limits = page.locator('#gatewayKeys .acc[data-key="server"] .key-limit');
        // shown by default, as before; the button is the header's own
        // kind, before Account groups and Add gateway key
        assert.equal(await spends.count(), 2);
        assert.equal(await btn.textContent(), hide);
        assert.ok(await btn.isVisible());
        const looks = await page.evaluate(() => {
          const b = document.querySelector("#gatewayKeysUsage"), g = document.querySelector("#accountGroups");
          const css = (e) => { const s = getComputedStyle(e); return [e.className, s.fontSize, s.fontWeight, s.color, s.backgroundColor, s.borderStyle, s.padding, s.height]; };
          const head = b.parentElement, r = head.getBoundingClientRect();
          return {
            same: JSON.stringify(css(b)) === JSON.stringify(css(g)), b: css(b), g: css(g),
            order: [...head.querySelectorAll("button")].map((e) => e.id),
            inside: [...head.querySelectorAll("button")].every((e) => { const x = e.getBoundingClientRect(); return x.left >= r.left - 0.5 && x.right <= r.right + 0.5; }),
            over: document.documentElement.scrollWidth - document.documentElement.clientWidth,
          };
        });
        assert.ok(looks.same, `looks unlike Account groups: ${looks.b} vs ${looks.g}`);
        assert.deepEqual(looks.order, ["gatewayKeysUsage", "accountGroups", "addGatewayKey"]);
        assert.ok(looks.inside, "a header button runs past its row");
        assert.ok(looks.over <= 0, `page overflows by ${looks.over}px`);
        // hidden: no usage line, the limit line stays, and it is saved.
        // The list changes at the click, before magpie has the choice, so
        // each click waits for the save's answer before a reload. The wait
        // starts before the click and the click is awaited on its own, so
        // a click that can't land says so. Both get 20s: on a busy Mac,
        // WebKit can take over 6s to answer a click it has already sent
        // (the same hang as #4680).
        const click = async () => {
          const saved = page.waitForResponse((r) => r.url().includes("/api/settings/gateway-key-usage"), { timeout: 20000 });
          saved.catch(() => {}); // a failed click is the error, not this
          await btn.click({ timeout: 20000 });
          await saved;
        };
        await click();
        await page.waitForFunction(() => !document.querySelector("#gatewayKeys .key-spend"));
        assert.equal(await btn.textContent(), show);
        assert.equal(await limits.count(), 1, "the limit line stays");
        assert.deepEqual(events.filter((e) => e.action === "gateway-key-usage").map((e) => e.body), [{ hidden: true }]);
        // as left after a reload (a restart, an update)
        await load();
        assert.equal(await spends.count(), 0, "a usage line came back after a reload");
        assert.equal(await btn.textContent(), show);
        assert.equal(await limits.count(), 1);
        // and Show usage brings them back, through a reload too
        await click();
        await spends.nth(1).waitFor();
        assert.equal(await btn.textContent(), hide);
        await load();
        assert.equal(await spends.count(), 2);
        assert.equal(await btn.textContent(), hide);
        assert.deepEqual(events.filter((e) => e.action === "gateway-key-usage").map((e) => e.body), [{ hidden: true }, { hidden: false }]);
        if (process.env.ARTIFACT_DIR && lang === "zh") await page.locator("#gatewayKeysBlock").screenshot({ path: `${process.env.ARTIFACT_DIR}/key-usage-hide-${engine}-${width}.png` });
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: a Hide usage that can't be saved puts the lines back and says why`, async (t) => {
    const { page, errors } = await open(engine, "en", 1000, t, { refuseUsage: "settings.json can't be read" });
    await page.locator("#gatewayKeysUsage").click();
    await page.locator("#gatewayKeys .key-spend").nth(1).waitFor();
    assert.equal(await page.locator("#gatewayKeysUsage").textContent(), "Hide usage");
    await page.getByText("settings.json can't be read").first().waitFor();
    assert.deepEqual(errors, []);
  });

  test(`${engine}: no key has used anything, so there is no Hide usage`, async (t) => {
    const { page, errors } = await open(engine, "en", 1000, t, { keys: [{ id: "work", name: "Work", masked: "sk-magpie-key-…333333", spend: spend({}, {}, {}) }] });
    assert.ok(await page.locator("#accountGroups").isVisible());
    assert.ok(await page.locator("#gatewayKeysUsage").isHidden());
    assert.deepEqual(errors, []);
  });
}
