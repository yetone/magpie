// Run with Node's test runner and Playwright on the module path; see README.md.
// The Gateway page's Share on local network lists every address the
// gateway answers at. A computer on many networks listed them all, 25 in
// rgb_cn's case on X, and the list couldn't be folded. Past three local
// network addresses the rest fold under Show all {n}, which opens them
// and turns into Show fewer, keeping the focus; an internet address is
// never folded away. Four local ones are listed whole. Every language,
// Chromium and WebKit, at 900px and 420px; no backend, the API is faked.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");
const { strings } = require("./strings.cjs");

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [900, 420];

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

const local = ["192.168.1.63", "192.168.1.10", "10.8.0.2", "172.20.10.3", "10.0.0.5", "192.168.50.2", "10.10.1.4", "172.16.4.9"]
  .map((h) => `http://${h}:3999`);
const far = "http://203.236.50.70:3999";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": many local addresses fold under Show all", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N ||= strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, lanURLs, lanPublic) => {
      const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", [], { lan: true, lanURLs, lanPublic }));
      await page.goto("http://magpie.test/?view=gateway");
      await page.locator("#gatewayLan .gw-url").first().waitFor();
      return { ctx, page, errors };
    };
    const codes = async (page) => (await page.locator("#gatewayLan .gw-url code").allTextContents()).map((x) => x.trim());
    for (const lang of LANGS) {
      for (const width of WIDTHS) {
        await t.test(`${lang} ${width}px`, async () => {
          {
            const { ctx, page, errors } = await open(lang, width, [...local, far], [far]);
            const box = page.locator("#gatewayLan");
            await page.waitForFunction(() => document.querySelectorAll("#gatewayLan .gw-url").length === 5);
            assert.deepEqual(await codes(page), ["http://127.0.0.1:3999", ...local.slice(0, 3), far],
              "three local addresses, and the internet one stays in sight");
            const more = box.locator(".gw-urls-more");
            assert.equal(await more.count(), 1);
            assert.equal((await more.textContent()).trim(), tr(lang, "Show all {n}", { n: local.length }));
            assert.equal(await more.getAttribute("aria-expanded"), "false");
            // the button sits after the local ones, before the internet one
            assert.equal(await page.evaluate(() => {
              const b = document.querySelector("#gatewayLan .gw-urls-more");
              return b.previousElementSibling.querySelector("code").textContent.trim();
            }), local[2]);
            await more.click();
            await page.waitForFunction(() => document.querySelectorAll("#gatewayLan .gw-url").length === 10);
            assert.deepEqual(await codes(page), ["http://127.0.0.1:3999", ...local, far]);
            assert.equal((await more.textContent()).trim(), tr(lang, "Show fewer"));
            assert.equal(await more.getAttribute("aria-expanded"), "true");
            assert.equal(await page.evaluate(() => document.activeElement?.classList.contains("gw-urls-more")), true, "the focus stays on the button");
            // a local network label heads the local ones once, the
            // internet one has its own
            const labels = (await box.locator(".gw-url-label").allTextContents()).map((x) => x.trim());
            assert.deepEqual(labels, [tr(lang, "This computer"), tr(lang, "Local network"), ...Array(local.length - 1).fill(""), tr(lang, "On the internet")]);
            // nothing runs past the card at this width
            assert.equal(await box.evaluate((b) => b.scrollWidth <= b.clientWidth + 1), true, "the list fits its card");
            const r = await more.boundingBox();
            assert(r && r.x >= 0 && r.x + r.width <= width, `Show fewer in view: ${JSON.stringify(r)}`);
            await page.keyboard.press("Enter");
            await page.waitForFunction(() => document.querySelectorAll("#gatewayLan .gw-url").length === 5);
            assert.equal((await more.textContent()).trim(), tr(lang, "Show all {n}", { n: local.length }));
            assert.deepEqual(errors, []);
            await ctx.close();
          }
          {
            // four local addresses are listed whole, with nothing to open
            const { ctx, page, errors } = await open(lang, width, local.slice(0, 4));
            await page.waitForFunction(() => document.querySelectorAll("#gatewayLan .gw-url").length === 5);
            assert.deepEqual(await codes(page), ["http://127.0.0.1:3999", ...local.slice(0, 4)]);
            assert.equal(await page.locator("#gatewayLan .gw-urls-more").count(), 0);
            assert.deepEqual(errors, []);
            await ctx.close();
          }
        });
      }
    }
  });
}
