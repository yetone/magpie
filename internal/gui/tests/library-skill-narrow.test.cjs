// Library › Skills on a narrow page (#8883): a skill keeps its name and
// description inside the row the virtual list counts on (its source line,
// with Manage in magpie, is in its sheet since YujunT46308 on X), and a
// found skill's Add and remove (In your agents) stay beside its text. A name
// whose clickable check tag wraps under it (code-simplification at 560px) is
// another case, left out here
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { open, part } = require("./skills-win-fixture.cjs");

const engines = process.env.BROWSER === "webkit" ? [["webkit", webkit]] : process.env.BROWSER === "chromium" ? [["chromium", chromium]] : [["chromium", chromium], ["webkit", webkit]];
for (const [name, engine] of engines) {
  test(`${name}: narrow skill rows hold their text, found actions stay beside it`, { timeout: 180000 }, async () => {
    const browser = await engine.launch();
    try {
      for (const width of [560, 760]) {
        const { ctx, page, errors } = await open(browser, "zh", width, {});
        try {
          const r = await page.evaluate(() => {
            const out = [];
            for (const row of document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")) {
              if (row.querySelector(".name > .lib-tag.link")) continue;
              const rb = row.getBoundingClientRect();
              const parts = ["name", "lib-hereline", "sub", "lib-src"].map((c) => row.querySelector(`:scope > .who > .${c}`)?.getBoundingClientRect()).filter(Boolean);
              out.push({ name: row.querySelector(".name")?.firstChild?.textContent, row: [rb.top, rb.bottom], parts: parts.map((b) => [b.top, b.bottom]) });
            }
            return { rows: out };
          });
          // the found skills: the In your agents part
          await part(page, "found");
          r.found = await page.evaluate(() => [...document.querySelectorAll("#view-library .lib-list > .row.lib-found")].map((row) => {
            const who = row.querySelector(":scope > .who").getBoundingClientRect();
            const act = row.querySelector(":scope > button.action")?.getBoundingClientRect();
            const rm = row.querySelector(":scope > button.lib-icon.danger")?.getBoundingClientRect();
            return { who: [who.top, who.bottom], act: act && [act.top, act.bottom], rm: rm && [rm.top, rm.bottom] };
          }));
          assert.ok(r.rows.length >= 10, `skill rows drawn at ${width}: ${r.rows.length}`);
          for (const x of r.rows) for (const [top, bottom] of x.parts) {
            assert.ok(top >= x.row[0] - 0.5 && bottom <= x.row[1] + 0.5, `${width}px: ${x.name}'s text stays in its row: ${JSON.stringify(x)}`);
          }
          assert.ok(r.found.length >= 2, `found skills listed at ${width}`);
          for (const f of r.found) {
            assert.ok(f.act, `a found skill has its Add at ${width}`);
            assert.ok(f.act[0] < f.who[1] && f.act[1] > f.who[0], `${width}px: a found skill's Add is beside its text, not under it: ${JSON.stringify(f)}`);
            if (f.rm) assert.ok(f.rm[0] < f.who[1] && f.rm[1] > f.who[0], `${width}px: a found skill's remove is beside its text: ${JSON.stringify(f)}`);
          }
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      }
    } finally {
      await browser.close();
    }
  });
}
