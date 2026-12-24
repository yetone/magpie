// Run with Node's test runner and Playwright on the module path; see README.md.
// Add gateway key opens its form where the click was (Yi_timeL on X: with
// many keys the form came after the last of them, out of sight, so the
// button seemed to do nothing). The form is the list's first row, right
// under the button, its name box focused, and the page stays where it is;
// with the button at the window's foot the page moves just enough to show
// the form whole. Cancel and Escape leave the page where it was. Typed
// words, the focus and the caret stay through a redraw (another key turned
// off, a drag, Add gateway key pressed again) and nothing scrolls again.
// The key made is added last: Create brings its row into sight when it is
// out of it, as the toast points at that row's Copy, and moves nothing when
// it is in sight already. In every language, at 980 and 420px, both
// engines, the API faked.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const keys = (n) => Array.from({ length: n }, (_, i) => ({ id: "k" + i, name: "Machine " + i, masked: "sk-magpie-key-…" + String(100000 + i) }));
const V = "#view-gateway";

async function open(browser, lang, width, options) {
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], events = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", fixture(lang, "light", events, { lan: true, ...options }));
  await page.goto("http://magpie.test/?view=gateway");
  await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
  const at = () => page.locator(V).evaluate((v) => v.scrollTop);
  // the reader's own scroll, by the wheel, until #sel's bottom is y px down
  // the view, or the view ends
  const wheelTo = async (sel, y) => {
    await page.mouse.move(width / 2, 400);
    for (let i = 0, still = 0; i < 80 && still < 4; i++) {
      const d = await page.evaluate(([v, sel, y]) => Math.round(document.querySelector(sel).getBoundingClientRect().bottom - document.querySelector(v).getBoundingClientRect().top - y), [V, sel, y]);
      if (Math.abs(d) <= 1) break;
      const was = await at();
      await page.mouse.wheel(0, Math.max(-300, Math.min(300, d)));
      await page.waitForFunction(([v, was]) => document.querySelector(v).scrollTop !== was, [V, was], { timeout: 600 }).catch(() => {});
      still = (await at()) === was ? still + 1 : 0;
    }
    return at();
  };
  // where the form is, and whether all of it is on the screen
  const form = () => page.evaluate((v) => {
    const f = document.querySelector("#gatewayKeys .adding");
    if (!f) return null;
    const r = f.getBoundingClientRect(), b = document.querySelector(v).getBoundingClientRect(), add = document.querySelector("#addGatewayKey").getBoundingClientRect();
    const name = f.querySelector(".kf input");
    return { whole: r.top >= b.top - 1 && r.bottom <= Math.min(b.bottom, innerHeight) + 1, first: f === f.parentElement.firstElementChild, gap: Math.round(r.top - add.bottom),
      focused: document.activeElement === name, value: name.value, caret: name.selectionStart };
  }, V);
  const inSight = (sel) => page.evaluate(([v, sel]) => {
    const r = document.querySelector(sel).getBoundingClientRect(), b = document.querySelector(v).getBoundingClientRect();
    return r.top >= b.top - 1 && r.bottom <= Math.min(b.bottom, innerHeight) + 1;
  }, [V, sel]);
  // the guard puts a scroll back a frame or two after it
  const settle = () => page.evaluate(() => new Promise((r) => setTimeout(r, 400)));
  return { page, errors, events, at, wheelTo, form, inSight, settle };
}

const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de", "ko"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Add gateway key shows its form where it was pressed", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}px, thirty keys`, async () => {
        const { page, errors, events, at, wheelTo, form, inSight, settle } = await open(browser, lang, width, { keys: keys(30) });
        const add = page.locator("#addGatewayKey"), rows = page.locator("#gatewayKeys .acc[data-key]");

        // the button up in the view, the last key far below it
        const y = await wheelTo("#addGatewayKey", 200);
        assert(!(await inSight("#gatewayKeys .acc[data-key]:last-of-type")), "thirty keys end out of sight");
        await add.click();
        await settle();
        let f = await form();
        assert(f?.whole, "the form is in sight: " + JSON.stringify(f));
        assert(f.focused, "its name box has the focus");
        assert(f.first && f.gap >= 0 && f.gap < 80, "right under the button: " + JSON.stringify(f));
        assert.equal(await at(), y, "opening it moved the page");
        assert(await page.evaluate((v) => document.querySelector(v).scrollWidth <= document.querySelector(v).clientWidth, V), "nothing wider than the view");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: `${process.env.ARTIFACT_DIR}/key-form-${engine}-${lang}-${width}.png` });

        // Escape, then Cancel: gone, the page where it was
        await page.keyboard.press("Escape");
        assert.equal(await form(), null);
        await add.click();
        await page.locator("#gatewayKeys .adding .kb button").nth(0).click();
        assert.equal(await form(), null, "Cancel puts it away");
        await settle();
        assert.equal(await at(), y, "putting it away moved the page");

        // a redraw keeps the words, the focus and the caret, and stays put
        await add.click();
        await page.keyboard.type("Lapp");
        await page.keyboard.press("ArrowLeft");
        await page.evaluate(() => renderGatewayKeys());
        f = await form();
        assert.deepEqual([f.value, f.focused, f.caret], ["Lapp", true, 3], "a redraw keeps what is typed and the caret");
        // another key turned off beside it: its words stay, and the focus
        // isn't taken from where the reader went
        await rows.nth(1).locator(".tick").click();
        await page.waitForFunction(() => document.querySelectorAll("#gatewayKeys .acc[data-key]")[1].classList.contains("off"));
        await settle();
        f = await form();
        assert.equal(f?.value, "Lapp", "turning another key off dropped the form");
        assert(!f.focused, "the focus was taken back to the form");
        assert.equal(await at(), y, "a redraw moved the page");
        // pressed again, it is the same form
        await add.click();
        f = await form();
        assert.deepEqual([f.value, f.focused], ["Lapp", true], "Add gateway key again keeps what is typed");

        // the keys below it are still dragged into order
        const order = () => rows.evaluateAll((rs) => rs.slice(0, 4).map((r) => r.dataset.key).join(","));
        assert.equal(await order(), "k0,k1,k2,k3");
        const from = await rows.nth(2).boundingBox(), to = await rows.nth(0).boundingBox();
        const x = from.x + 6, fy = from.y + 12;
        await page.mouse.move(x, fy);
        await page.mouse.down();
        for (let i = 1; i <= 12; i++) await page.mouse.move(x, fy + (to.y + 4 - fy) * i / 12);
        await page.mouse.up();
        await page.waitForFunction(() => document.querySelector("#gatewayKeys .acc[data-key]").dataset.key === "k2");
        await page.waitForFunction(() => document.querySelector("#status")?.classList.contains("ok"));
        assert.equal(await order(), "k2,k0,k1,k3");
        assert.deepEqual(events.filter((e) => e.action === "move-key").map((e) => e.body), [{ key: "k2", index: 0 }], "the place is counted among the keys");
        f = await form();
        assert.deepEqual([f?.value, f?.first], ["Lapp", true], "a drag keeps the form and its words");

        // read on down the list: a redraw doesn't bring the form back
        const down = await wheelTo("#addGatewayKey", -500);
        assert(down > y + 300, "the wheel took the page down");
        await page.evaluate(() => renderGatewayKeys());
        await settle();
        assert.equal(await at(), down, "a redraw jumped to the form");

        // made: the key is added last, and its row is what comes next
        await wheelTo("#addGatewayKey", 200);
        await page.locator("#gatewayKeys .adding .primary").click();
        await page.waitForFunction(() => document.querySelectorAll("#gatewayKeys .acc[data-key]").length === 31);
        await settle();
        assert.equal(await form(), null);
        assert(await inSight('#gatewayKeys .acc[data-key="new-key-1"]'), "the key made is in sight");
        const made = await at();
        await page.evaluate(() => renderGatewayKeys());
        await settle();
        assert.equal(await at(), made, "a redraw after it moved the page");

        // the button at the window's foot: just enough to show the form. A
        // short page can't be taken down that far, so the window is made
        // shorter up to it
        const h = await page.locator(V).evaluate((v) => v.clientHeight);
        await wheelTo("#addGatewayKey", h - 6);
        const spare = await page.evaluate((v) => Math.round(document.querySelector(v).getBoundingClientRect().bottom - document.querySelector("#addGatewayKey").getBoundingClientRect().bottom) - 6, V);
        if (spare > 0) await page.setViewportSize({ width, height: page.viewportSize().height - spare });
        await settle();
        const low = await at();
        assert(await inSight("#addGatewayKey"), "the button is in sight at the window's foot");
        await add.click();
        await settle();
        f = await form();
        assert(f?.whole && f.focused, "the form is shown whole from the window's foot: " + JSON.stringify(f));
        assert((await at()) > low, "the page moved to show it");
        assert(await inSight("#addGatewayKey"), "the button is still in sight");
        // Enter makes it, as Create does
        await page.keyboard.type("Second");
        await page.keyboard.press("Enter");
        await page.waitForFunction(() => document.querySelectorAll("#gatewayKeys .acc[data-key]").length === 32);
        await settle();
        assert(await inSight('#gatewayKeys .acc[data-key="new-key-2"]'), "the key made by Enter is in sight");
        assert.deepEqual(events.filter((e) => e.action === "add-key").map((e) => e.body), [{ name: "Lapp" }, { name: "Second" }]);
        assert.deepEqual(errors, []);
        await page.context().close();
      });

      await t.test(`${lang} ${width}px, two keys: nothing moves`, async () => {
        const { page, errors, at, wheelTo, form, inSight, settle } = await open(browser, lang, width, { keys: keys(2) });
        const y = await wheelTo("#addGatewayKey", 300);
        await page.locator("#addGatewayKey").click();
        await settle();
        const f = await form();
        assert(f?.whole && f.focused && f.first, JSON.stringify(f));
        assert.equal(await at(), y, "opening it moved the page");
        await page.keyboard.type("Laptop");
        await page.locator("#gatewayKeys .adding .primary").click();
        await page.locator('#gatewayKeys .acc[data-key="new-key-1"]').waitFor();
        await settle();
        assert(await inSight('#gatewayKeys .acc[data-key="new-key-1"]'));
        assert.equal(await at(), y, "a key made in sight moved the page");
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
