// Run with Node's test runner and Playwright on the module path; see README.md.
// wheelTo on a control that is in the page but in no .view when it is
// first looked at: a whole-file privacy-model run read its row so, and
// wheelTo asked for the view "#" (#5292). It looks again until the
// control is in a view, then wheels it up to the line; one never in a
// view is named as such. In Chromium and WebKit.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { wheelTo } = require("./reader.cjs");

const html = `<!doctype html><style>
  body { margin: 0 }
  .view { height: 400px; overflow-y: auto }
  .tall { height: 1600px }
  button { height: 30px }
</style>
<div id="out"><button id="go">Go</button></div>
<main class="view" id="view-test"><div class="tall"></div><div id="spot"></div><div class="tall"></div></main>`;

async function open(engine, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 800, height: 600 } });
  await page.setContent(html);
  return page;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: wheelTo looks again when the control is first read in no view`, async (t) => {
    const page = await open(engine, t);
    // the first look for its view reads none, and the control is put in
    // the view right after it, as a redraw puts a row back
    await page.evaluate(() => {
      const go = document.getElementById("go");
      go.closest = function (sel) {
        const at = Element.prototype.closest.call(this, sel);
        if (sel === ".view" && !window.looked) {
          window.looked = true;
          document.getElementById("spot").append(this);
        }
        return at;
      };
    });
    const go = page.locator("#go");
    await wheelTo(page, go, 200);
    const at = await go.evaluate((e) => {
      const v = Element.prototype.closest.call(e, ".view"), r = v.getBoundingClientRect(), b = e.getBoundingClientRect();
      return { looked: window.looked, view: v.id, scrolled: v.scrollTop, top: b.top, bottom: b.bottom, vtop: r.top, vbottom: r.bottom };
    });
    assert.equal(at.looked, true, "the control was read in no view first");
    assert.equal(at.view, "view-test");
    assert(at.scrolled > 0 && at.top >= at.vtop && at.bottom <= at.vbottom, `wheeled into sight: ${JSON.stringify(at)}`);
  });

  test(`${engine}: wheelTo names a control that is never in a view`, async (t) => {
    const page = await open(engine, t);
    await assert.rejects(wheelTo(page, page.locator("#go"), 200), /control not in a view/);
  });
}
