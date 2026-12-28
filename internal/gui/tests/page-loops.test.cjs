// WebKit's notice of a ResizeObserver loop is no page error of a test's, but
// for one that asks for it; any other error still is (page-loops.cjs, #9155).
const test = require("node:test");
const assert = require("node:assert/strict");
const { chromium, webkit } = require("playwright");
const { loopNoticeCounts } = require("./page-loops.cjs");

const engines = Object.entries({ chromium, webkit }).filter(([e]) => !process.env.BROWSER || e === process.env.BROWSER);

// a watch that changes what it watches, and then an error of the page's own
const looping = `<!doctype html><div id="a" style="width:10px;height:10px"></div><script>
  let n = 0;
  new ResizeObserver(() => { if (n++ < 5) a.style.width = 10 + n + "px"; }).observe(a);
</script>`;

for (const [engine, type] of engines) {
  test(`${engine}: a ResizeObserver loop's notice is told only to a test that asks`, { timeout: 120000 }, async () => {
    const browser = await type.launch();
    try {
      for (const asked of [false, true]) {
        const page = await browser.newPage();
        page.setDefaultNavigationTimeout(60000);
        if (asked) loopNoticeCounts(page);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.setContent(looping);
        await page.waitForFunction(() => n > 5);
        const own = page.waitForEvent("pageerror", { predicate: (e) => e.message === "the page's own", timeout: 30000 });
        await page.evaluate(() => { setTimeout(() => { throw new Error("the page's own"); }); });
        await own;
        assert.equal(errors.at(-1), "the page's own", "the page's own error is told");
        const notices = errors.slice(0, -1);
        if (asked && engine === "webkit") assert.match(notices[0] || "", /^ResizeObserver loop/, "a test that asks is told");
        else assert.deepEqual(notices, [], "no notice");
        await page.close();
      }
    } finally {
      await browser.close();
    }
  });
}
