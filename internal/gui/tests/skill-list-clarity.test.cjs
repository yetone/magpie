// Run with Node's test runner and Playwright on the module path; see README.md.
// Library › Skills visual clarity audit:
// 1. Hover-only row actions take no resting width so GitHub rows (3 icons) and
//    local rows (2 icons) share the same description right edge and hovering
//    moves neither text nor agent chips.
// 2. Group-headed skill rows omit the repetitive grey icon and parted rows
//    align their names directly under the subhead's label (without double
//    indent in Select mode).
// 3. Row All is borderless and hidden at rest on fine pointers until hover,
//    and inactive agent chips stay recessed without borders until hovered.
// 4. On narrow web viewports (560px, 420px), toolbar controls match 32px
//    height and Select + ⋯ stay paired on the same line with no sideways
//    scroll.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { open } = require("./skills-win-fixture.cjs");

const engines = process.env.BROWSER === "webkit" ? [["webkit", webkit]]
  : process.env.BROWSER === "chromium" ? [["chromium", chromium]]
  : [["chromium", chromium], ["webkit", webkit]];

for (const [name, engine] of engines) {
  test(`${name}: Library Skills layout clarity, hover actions, quiet chips and narrow toolbar`, { timeout: 180000 }, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());

    for (const lang of ["zh", "en"]) {
      await t.test(`${lang} 1100px desktop`, async () => {
        const { ctx, page, errors } = await open(browser, lang, 1100, {});
        try {
          await page.mouse.move(5, 5);
          await page.waitForTimeout(150);

          const m = await page.evaluate(() => {
            const row = (n) => [...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].find((r) => r.querySelector(".name")?.firstChild?.textContent.trim() === n);
            const sub = [...document.querySelectorAll("#view-library .lib-vl > .row.lib-subhead")].find((r) => r.querySelector(".name")?.textContent.trim() === "ego");
            const citadel = row("citadel"), mem = row("ego-memory"), recall = row("ego-recall");
            const rect = (e) => e.getBoundingClientRect();
            const cs = (e) => getComputedStyle(e);
            const picW = (r) => {
              const p = r.querySelector(":scope > .lib-glyph, :scope > .lib-logo");
              return p ? rect(p).width : 0;
            };
            const allBtn = mem.querySelector(":scope > .lib-agents > .lib-ag.all");
            const onChip = recall.querySelector(":scope > .lib-agents > .lib-ag.on:not(.all)");
            const offChip = recall.querySelector(":scope > .lib-agents > .lib-ag:not(.on):not(.all):not(.more)");
            return {
              citadelWhoR: rect(citadel.querySelector(":scope > .who")).right,
              memWhoR: rect(mem.querySelector(":scope > .who")).right,
              citadelActsW: rect(citadel.querySelector(":scope > .lib-rowacts")).width,
              memActsW: rect(mem.querySelector(":scope > .lib-rowacts")).width,
              citadelPicW: picW(citadel),
              memPicW: picW(mem),
              subNameL: rect(sub.querySelector(".name")).left,
              memNameL: rect(mem.querySelector(".name")).left,
              allOpacity: parseFloat(cs(allBtn).opacity),
              allBorder: cs(allBtn).borderTopColor,
              offBorder: cs(offChip).borderTopColor,
              onBorder: cs(onChip).borderTopColor,
              offIconOpacity: parseFloat(cs(offChip.querySelector(".ic")).opacity),
              onIconOpacity: parseFloat(cs(onChip.querySelector(".ic")).opacity),
              memChipsL: rect(mem.querySelector(":scope > .lib-agents")).left,
              sideways: document.documentElement.scrollWidth > innerWidth,
            };
          });

          assert.equal(m.sideways, false, "page scrolls sideways at 1100px");
          assert.equal(m.citadelActsW, 0, "GitHub skill hover actions reserve width at rest");
          assert.equal(m.memActsW, 0, "local skill hover actions reserve width at rest");
          assert.ok(Math.abs(m.citadelWhoR - m.memWhoR) <= 1, `description right edge differs: citadel=${m.citadelWhoR}, ego-memory=${m.memWhoR}`);
          assert.equal(m.citadelPicW, 0, "grouped GitHub row still shows duplicate icon");
          assert.equal(m.memPicW, 0, "grouped local row still shows repetitive icon");
          assert.ok(Math.abs(m.memNameL - m.subNameL) <= 1.5, `parted skill name not aligned under subhead label: row=${m.memNameL}, sub=${m.subNameL}`);
          assert.equal(m.allOpacity, 0, "off row All is visible at rest on fine pointer");
          assert.match(m.allBorder, /rgba\(0, 0, 0, 0\)|transparent/, `All has visible border: ${m.allBorder}`);
          assert.match(m.offBorder, /rgba\(0, 0, 0, 0\)|transparent/, `inactive chip has visible border at rest: ${m.offBorder}`);
          assert.ok(!/rgba\(0, 0, 0, 0\)|transparent/.test(m.onBorder), `active chip lacks border: ${m.onBorder}`);
          assert.ok(m.offIconOpacity < m.onIconOpacity * 0.5, `inactive icon not recessed: off=${m.offIconOpacity}, on=${m.onIconOpacity}`);

          // Hovering ego-memory reveals row actions and All without moving text or chips
          const memLoc = page.locator("#view-library .lib-vl > .row.lib-skill", { hasText: "ego-memory" });
          const mb = await memLoc.boundingBox();
          await page.mouse.move(mb.x + 80, mb.y + mb.height / 2);
          await page.waitForTimeout(200);
          const hovered = await memLoc.evaluate((r) => ({
            actsOpacity: parseFloat(getComputedStyle(r.querySelector(":scope > .lib-rowacts")).opacity),
            allOpacity: parseFloat(getComputedStyle(r.querySelector(":scope > .lib-agents > .lib-ag.all")).opacity),
            whoR: r.querySelector(":scope > .who").getBoundingClientRect().right,
            chipsL: r.querySelector(":scope > .lib-agents").getBoundingClientRect().left,
          }));
          assert.equal(hovered.actsOpacity, 1, "row actions did not appear on hover");
          assert.equal(hovered.allOpacity, 1, "All did not appear on row hover");
          assert.ok(Math.abs(hovered.whoR - m.memWhoR) <= 0.5, "hovering shifted description box");
          assert.ok(Math.abs(hovered.chipsL - m.memChipsL) <= 0.5, "hovering shifted agent chips");

          // Select mode keeps checkboxes aligned without double-indenting parted rows
          await page.locator("#view-library .lib-skillshead .lib-select").click();
          await page.locator("#view-library .lib-vl > .row.lib-skill .lib-pickbox").first().waitFor();
          const pickAlign = await page.evaluate(() => {
            const sub = [...document.querySelectorAll("#view-library .lib-vl > .row.lib-subhead")].find((r) => r.querySelector(".name")?.textContent.trim() === "ego");
            const mem = [...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].find((r) => r.querySelector(".name")?.firstChild?.textContent.trim() === "ego-memory");
            return {
              subBoxL: sub.querySelector(".lib-pickbox").getBoundingClientRect().left,
              memBoxL: mem.querySelector(".lib-pickbox").getBoundingClientRect().left,
            };
          });
          assert.ok(Math.abs(pickAlign.subBoxL - pickAlign.memBoxL) <= 1, `Select checkboxes misaligned: ${JSON.stringify(pickAlign)}`);

          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });

      for (const width of [560, 420]) {
        await t.test(`${lang} ${width}px narrow toolbar`, async () => {
          const { ctx, page, errors } = await open(browser, lang, width, {});
          try {
            const tb = await page.evaluate(() => {
              const h = document.querySelector("#view-library .lib-skillshead");
              const rect = (sel) => h.querySelector(sel).getBoundingClientRect();
              return {
                q: rect("input.lib-skillq"),
                ag: rect(".lib-skillagent"),
                sel: rect(".lib-select"),
                more: rect(".lib-barmore"),
                sideways: document.documentElement.scrollWidth > innerWidth,
              };
            });
            assert.equal(tb.sideways, false, `page scrolls sideways at ${width}px`);
            for (const [k, r] of [["q", tb.q], ["ag", tb.ag], ["sel", tb.sel], ["more", tb.more]]) {
              assert.ok(Math.abs(r.height - 32) <= 1, `${width}px ${k} height=${r.height}, want 32`);
            }
            assert.ok(Math.abs(tb.sel.top - tb.more.top) <= 1, `${width}px ⋯ wrapped away from Select: sel.top=${tb.sel.top}, more.top=${tb.more.top}`);
            assert.ok(tb.more.right <= width + 0.5, `${width}px ⋯ overflows viewport: ${tb.more.right}`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
