// A gateway key's account limit can stop at a share of the account's own
// window (pppuuu on Discord): "stop at 80% account use" leaves the rest of
// that week for the owner. The field shows for an account's window only,
// a stop alone is a limit Save sends as usedPct, a percent out of 1 to 100
// is said and not saved, and a key's row says how much of the account is
// used against its stop, or that it can't be read and the key is held. In
// every language, both engines, and at a narrow width, with no native
// select.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { clickUnset } = require("./fixtures/key-badge.cjs");

const src = fs.readFileSync(path.resolve(__dirname, "../assets/i18n.js"), "utf8");
const I18N = new Function(src.slice(0, src.indexOf("\n};") + 3) + "; return I18N;")();

const hour = 36e5;
const accountWindows = () => [
  { account: "codex/me@example.com", window: "5h", provider: "Codex", user: "me@example.com",
    start: new Date(Date.now() - 2 * hour).toISOString(), reset: new Date(Date.now() + 3 * hour).toISOString() },
  { account: "codex/me@example.com", window: "Weekly", provider: "Codex", user: "me@example.com", used: 42,
    start: new Date(Date.now() - 48 * hour).toISOString(), reset: new Date(Date.now() + 120 * hour).toISOString() },
];
// Laptop stops at 50% of Claude's 5 hours, whose use can't be read now:
// held until it can
const limits = () => ({
  laptop: {
    limit: { period: "account", account: "claude/me@example.com", accountWindow: "5h", usedPct: 50 },
    used: { period: "account", account: "claude/me@example.com", accountWindow: "5h", usedPct: 50, accountUsedUnknown: true, stopped: true,
      start: new Date(Date.now() - 4 * hour).toISOString(), reset: new Date(Date.now() + hour).toISOString(), calls: 9,
      tokens: 1200, cost: 0, tokensLeft: 0, costLeft: 0, spent: true },
  },
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a key's account limit stops at a share of the account`, async (t) => {
      const tr = (k, vars = {}) => {
        const s = lang === "en" ? k : I18N[lang][k];
        assert.equal(typeof s, "string", `${lang} has ${k}`);
        return s.replace(/\{(\w+)\}/g, (_, v) => String(vars[v]));
      };
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 700 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const events = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", events, { lan: true, limits: limits(), accountWindows: accountWindows() }));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
      const row = (id) => page.locator(`#gatewayKeys .acc[data-key="${id}"]`);
      const sent = (action) => events.filter((e) => e.action === action);
      const label = tr("Stop at account use, %");
      if (lang === "zh") assert.equal(label, "账号用量到（%）时停用");

      // Laptop: its share can't be read, so it is held until it can
      assert.match(await row("laptop").locator(".amodels.limit").textContent(), /\? \/ 50%/);
      const line = (await row("laptop").locator(".key-limit").first().textContent());
      assert(line.includes(tr("stops at {pct}% of the account · its use can't be read now", { pct: 50 })), line);
      assert(line.includes(tr("refused until the account's use can be read")), line);

      // a new limit on Work: the stop shows for an account's window only
      await clickUnset(row("work"), row("work").getByRole("button", { name: tr("Set a limit for this key"), exact: true }));
      const wed = row("work").locator(".key-limit-ed");
      await wed.waitFor();
      const stop = wed.getByRole("textbox", { name: label, exact: true });
      assert.equal(await stop.isVisible(), false, "the stop shows for a day");
      await wed.getByRole("button", { name: tr("Limit window"), exact: true }).click();
      const items = page.locator(".proto-menu .pm-item");
      await items.first().waitFor();
      await items.filter({ hasText: tr("An account's window") }).click();
      await stop.waitFor();
      assert.equal(await stop.getAttribute("placeholder"), tr("No stop"));
      await wed.getByRole("button", { name: tr("Account window"), exact: true }).click();
      await page.locator(".proto-menu .pm-item").nth(1).click();
      const save = wed.getByRole("button", { name: tr("Save"), exact: true });
      assert.equal(await save.isDisabled(), true, "nothing to save before a cap or a stop");
      // out of 1 to 100: said, not saved
      await stop.fill("120");
      assert((await wed.textContent()).includes(tr("Stop at is a whole percent from 1 to 100")));
      assert.equal(await save.isDisabled(), true);
      // a stop alone is a limit
      await stop.fill("80%");
      assert.equal(await save.isDisabled(), false);
      assert.equal(await wed.locator("select").count(), 0, "no native select");
      // the label fits its field, and the editor fits at a narrow width
      assert.equal(await wed.locator(".klf-stop .klf-name").evaluate((e) => e.scrollWidth > e.parentElement.clientWidth + 1), false, "the stop's label overflows");
      await page.setViewportSize({ width: 500, height: 740 });
      await page.waitForTimeout(100);
      assert.equal(await wed.evaluate((e) => e.scrollWidth > e.clientWidth || e.getBoundingClientRect().right > window.innerWidth), false, "the editor overflows at 500px");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth), false, "the page overflows at 500px");
      await page.setViewportSize({ width: 1000, height: 700 });
      await save.click();
      await wed.waitFor({ state: "detached" });
      assert.deepEqual(sent("limit-key").map((e) => e.body), [{ key: "work", limit: { period: "account", tokens: 0, cost: 0, cacheReads: false, usedPct: 80, account: "codex/me@example.com", accountWindow: "Weekly" } }]);
      // its row: the account's week used against the stop
      assert.match(await row("work").locator(".amodels.limit").textContent(), /42% \/ 80%/);
      const wline = await row("work").locator(".key-limit").first().textContent();
      assert(wline.includes(tr("stops at {pct}% of the account · {used}% used", { pct: 80, used: 42 })), wline);

      // reopened: the stop is kept, and moving to another window hides it
      // and saves none
      await row("work").getByRole("button", { name: tr("Change this key's limit"), exact: true }).click();
      const ed = row("work").locator(".key-limit-ed");
      await ed.waitFor();
      const kept = ed.getByRole("textbox", { name: label, exact: true });
      assert.equal(await kept.inputValue(), "80");
      await ed.getByRole("textbox", { name: tr("Estimated cost limit, US$"), exact: true }).fill("5");
      await ed.getByRole("button", { name: tr("Limit window"), exact: true }).click();
      await page.locator(".proto-menu .pm-item").first().click();
      assert.equal(await kept.isVisible(), false);
      await ed.getByRole("button", { name: tr("Save"), exact: true }).click();
      await ed.waitFor({ state: "detached" });
      const last = sent("limit-key").at(-1).body.limit;
      assert.equal(last.usedPct, undefined, JSON.stringify(last));
      assert.equal(last.cost, 5);
      assert.deepEqual(errors, []);
    });
  }
}
