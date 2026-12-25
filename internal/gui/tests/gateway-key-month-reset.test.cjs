// A gateway key's month with a reset of its own (OoopsHh on X), as a
// provider key's spend cap has: "Per month with a custom reset…" in the
// window menu, its day, time and time zone in a row under the caps, kept
// as a "month" limit with its monthly. A month without one still renews
// on the 1st. In every language, both engines, and at a narrow width.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { clickUnset } = require("./fixtures/key-badge.cjs");

const src = fs.readFileSync(path.resolve(__dirname, "../assets/i18n.js"), "utf8");
const I18N = new Function(src.slice(0, src.indexOf("\n};") + 3) + "; return I18N;")();

const day = 864e5;
const own = { day: 15, hour: 9, minute: 30, zone: "Asia/Shanghai" };
const limits = () => ({
  laptop: {
    limit: { period: "month", tokens: 1000000, monthly: own },
    used: { period: "month", monthly: own, start: new Date(Date.now() - 5 * day).toISOString(), reset: new Date(Date.now() + 25 * day).toISOString(), calls: 12,
      tokens: 250000, cost: 0.8, tokenLimit: 1000000, tokensLeft: 750000, costLeft: 0, spent: false },
  },
  server: {
    limit: { period: "month", cost: 5 },
    used: { period: "month", start: new Date(Date.now() - 3 * day).toISOString(), reset: new Date(Date.now() + 3 * day).toISOString(), calls: 40,
      tokens: 900000, cost: 2, costLimit: 5, tokensLeft: 0, costLeft: 3, spent: false },
  },
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: a key's month with a reset of its own`, async (t) => {
      const tr = (k, vars = {}) => {
        const s = lang === "en" ? k : I18N[lang][k];
        assert.equal(typeof s, "string", `${lang} has ${k}`);
        return s.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
      };
      const re = (s) => new RegExp(s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      // the browser's own zone held, as a new reset's zone comes from it
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 700 }, reducedMotion: "reduce", timezoneId: "Asia/Tokyo" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const events = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", events, { lan: true, limits: limits() }));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      const sent = () => events.filter((e) => e.action === "limit-key");

      // the row says the month's own day, and its title the time and zone
      assert.match(await row("laptop").locator(".amodels.limit").textContent(), re(tr("per month from day {day}", { day: 15 })));
      const title = await row("laptop").locator(".key-limit").first().getAttribute("title");
      assert(title.includes(tr("Renews on day {day} at {time} ({zone}). Next reset: {next}", { day: 15, time: "09:30", zone: "Asia/Shanghai", next: "\u0000" }).split("\u0000")[0]), title);
      // a month without one is the calendar month, as before
      assert.match(await row("server").locator(".amodels.limit").textContent(), re(tr("per month")));
      assert.doesNotMatch(await row("server").locator(".amodels.limit").textContent(), re(tr("per month from day {day}", { day: 1 })));

      // its editor: the window, then the day, time and zone it has
      await row("laptop").getByRole("button", { name: tr("Change this key's limit"), exact: true }).click();
      const ed = row("laptop").locator(".key-limit-ed");
      await ed.waitFor();
      assert.equal(await ed.locator("select").count(), 0, "no native select");
      const win = ed.getByRole("button", { name: tr("Limit window"), exact: true });
      assert.equal(await win.getAttribute("data-value"), "monthly-reset");
      assert.equal((await win.textContent()).trim(), tr("Custom monthly reset"));
      const rDay = ed.getByRole("textbox", { name: tr("Reset day of the month"), exact: true });
      const rAt = ed.getByLabel(tr("Reset time"), { exact: true });
      const rZone = ed.getByRole("textbox", { name: tr("Time zone"), exact: true });
      assert.equal(await rDay.inputValue(), "15");
      assert.equal(await rAt.inputValue(), "09:30");
      assert.equal(await rZone.inputValue(), "Asia/Shanghai");
      assert.equal(await ed.locator(".munsaved").isVisible(), false, "nothing changed yet");
      assert.equal(await ed.locator(".klf-renew").evaluate((e) => getComputedStyle(e).borderLeftStyle), "none");
      // day 31: February's last day, said on the row
      await rDay.fill("31");
      assert.equal(await ed.locator(".munsaved").isVisible(), true);
      assert.equal(await ed.locator(".klf-renew").getAttribute("title"), tr("Days 29–31 use the month's last day. An empty time zone follows magpie's time zone"));
      await ed.getByRole("button", { name: tr("Save"), exact: true }).click();
      await ed.waitFor({ state: "detached" });
      assert.deepEqual(sent().map((e) => e.body), [{ key: "laptop", limit: { period: "month", tokens: 1000000, cost: 0, cacheReads: false, monthly: { day: 31, hour: 9, minute: 30, zone: "Asia/Shanghai" } } }]);
      assert.match(await row("laptop").locator(".amodels.limit").textContent(), re(tr("per month from day {day}", { day: 31 })));

      // the calendar month's editor shows no reset row, and keeps the 1st
      await row("server").getByRole("button", { name: tr("Change this key's limit"), exact: true }).click();
      const sed = row("server").locator(".key-limit-ed");
      await sed.waitFor();
      assert.equal(await sed.getByRole("button", { name: tr("Limit window"), exact: true }).getAttribute("data-value"), "month");
      assert.equal(await sed.locator(".klf-renew").isVisible(), false, "a calendar month shows a reset row");
      await sed.getByRole("button", { name: tr("Cancel"), exact: true }).click();
      await sed.waitFor({ state: "detached" });

      // a new one: picked from the menu, its day, time and zone checked
      await clickUnset(row("work"), row("work").getByRole("button", { name: tr("Set a limit for this key"), exact: true }));
      const wed = row("work").locator(".key-limit-ed");
      await wed.waitFor();
      assert.equal(await wed.locator(".klf-renew").isVisible(), false, "a day's limit shows a reset row");
      await wed.getByRole("textbox", { name: tr("Token limit"), exact: true }).fill("2M");
      await wed.getByRole("button", { name: tr("Limit window"), exact: true }).click();
      const item = page.locator(".proto-menu .pm-item", { hasText: tr("Per month with a custom reset…") });
      assert.match(await item.textContent(), re(tr("Choose the day, time and time zone")));
      await item.click();
      assert.equal(await page.locator(".proto-menu").count(), 0, "a pick closes it");
      const wDay = wed.getByRole("textbox", { name: tr("Reset day of the month"), exact: true });
      const wAt = wed.getByLabel(tr("Reset time"), { exact: true });
      const wZone = wed.getByRole("textbox", { name: tr("Time zone"), exact: true });
      assert.equal(await wed.locator(".klf-renew").isVisible(), true);
      assert.equal(await wDay.evaluate((e) => e === document.activeElement), true, "the pick goes to the day");
      assert.equal(await wDay.inputValue(), "1");
      assert.equal(await wAt.inputValue(), "00:00");
      assert.equal(await wZone.inputValue(), "Asia/Tokyo", "a new reset is in this browser's zone");
      const save = wed.getByRole("button", { name: tr("Save"), exact: true });
      for (const bad of ["0", "32", "1.5", "x"]) {
        await wDay.fill(bad);
        assert.equal(await save.isDisabled(), true, bad);
        assert.equal(await wed.locator(".klf-err").textContent(), tr("A reset day is a whole number from 1 to 31"));
      }
      await wDay.fill("20");
      await wZone.fill("Mars/Olympus");
      assert.equal(await save.isDisabled(), true, "an unknown zone");
      assert.equal(await wed.locator(".klf-err").textContent(), tr("The time zone is an IANA name such as Asia/Shanghai"));
      await wZone.fill("");
      await wAt.fill("18:45");
      assert.equal(await wed.locator(".klf-err").isVisible(), false);
      // narrow, under the editor's one-column width: the row fits
      await page.setViewportSize({ width: 500, height: 740 });
      await page.waitForFunction(() => getComputedStyle(document.querySelector("#gatewayKeys .klf")).gridTemplateColumns.split(" ").length === 1);
      assert.equal(await wed.evaluate((e) => e.scrollWidth > e.clientWidth || e.getBoundingClientRect().right > window.innerWidth), false, "the editor overflows at 500px");
      for (const [name, f, min] of [["day", wDay, 40], ["time", wAt, 60], ["zone", wZone, 100]]) {
        const box = await f.boundingBox();
        assert(box && box.width >= min && box.x + box.width <= 500, `the ${name} field is squeezed: ${JSON.stringify(box)}`);
      }
      await page.setViewportSize({ width: 560, height: 740 });
      await page.waitForFunction(() => document.documentElement.scrollWidth <= window.innerWidth, null, { timeout: 3000 }).catch(async () => {
        assert.fail(`sideways scroll at 560px: ${await page.evaluate(() => document.documentElement.scrollWidth)}`);
      });
      await page.setViewportSize({ width: 1000, height: 700 });
      assert.equal(sent().length, 1, "sent before Save");
      await save.click();
      await wed.waitFor({ state: "detached" });
      assert.deepEqual(sent().at(-1).body, { key: "work", limit: { period: "month", tokens: 2000000, cost: 0, cacheReads: false, monthly: { day: 20, hour: 18, minute: 45, zone: "" } } });
      assert.match(await row("work").locator(".amodels.limit").textContent(), re(tr("per month from day {day}", { day: 20 })));

      // back to a calendar month: the reset goes with it
      await row("work").getByRole("button", { name: tr("Change this key's limit"), exact: true }).click();
      await wed.waitFor();
      await wed.getByRole("button", { name: tr("Limit window"), exact: true }).click();
      await page.locator(".proto-menu .pm-item").nth(2).click();
      assert.equal(await wed.getByRole("button", { name: tr("Limit window"), exact: true }).getAttribute("data-value"), "month");
      assert.equal(await wed.locator(".klf-renew").isVisible(), false);
      await wed.getByRole("button", { name: tr("Save"), exact: true }).click();
      await wed.waitFor({ state: "detached" });
      assert.deepEqual(sent().at(-1).body, { key: "work", limit: { period: "month", tokens: 2000000, cost: 0, cacheReads: false } });
      assert.deepEqual(errors, []);
    });
  }
}
