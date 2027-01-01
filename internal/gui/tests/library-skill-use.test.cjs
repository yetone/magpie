// Library › Skills: a skill's row starts its line with when an agent last
// called it up, and marks one in use now (CHENGJIAHEGOXIS on X, #12176).
// The line is the row's own, before its description: no row moves or
// changes its height when the answer comes, a skill without a description
// has the line to itself, one nobody called says nothing, and the
// description stays in the tooltip under the calls. A narrow window's row
// whose tag went under its name has no such line, as it has no description. An answer that failed
// leaves the page as it was. In every language, both engines, a wide
// window and a narrow one. No backend: the API is faked here.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { serve } = require("./skills-win-fixture.cjs");
const { strings } = require("./strings.cjs");

const USE = {
  days: 30,
  skills: {
    pdf: { calls: 3, last: "2027-01-02", ago: 0, now: true },
    "code-simplification": { calls: 1, last: "2027-01-02", ago: 0 },
    tdd: { calls: 2, last: "2027-01-01", ago: 1 },
    planning: { calls: 1234, last: "2026-12-21", ago: 12 },
    // these two have no description
    debugging: { calls: 2, last: "2026-12-30", ago: 3 },
    pptx: { calls: 5, last: "2027-01-02", ago: 0, now: true },
  },
};

// the page with the answer held until answer(status, body)
async function open(browser, lang, width) {
  const ctx = await browser.newContext({ viewport: { width, height: 4200 }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); });
  const page = await ctx.newPage(), s = serve(lang), errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  let answer, asked = 0;
  const held = new Promise((r) => { answer = (status, json) => r({ status, json }); });
  await page.route("**/*", async (route) => {
    if (new URL(route.request().url()).pathname !== "/api/sessions/library-skills") return s(route);
    asked++;
    return route.fulfill(await held);
  });
  const came = page.waitForResponse((r) => r.url().endsWith("/api/sessions/library-skills"));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-vl > .row.lib-skill").length >= 30);
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-scantag").length >= 2);
  await settled(page);
  return { ctx, page, errors, answer, came, asked: () => asked };
}

const settled = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

// each row by its skill's name: its box, its line's words as drawn, whether
// the mark's colour and dot are on, and where the line's box ends
const rows = (page) => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].map((row) => {
  const sub = row.querySelector(":scope > .who > .sub"), b = row.getBoundingClientRect(), l = sub.getBoundingClientRect();
  const c = getComputedStyle(sub, "::before"), before = c.content === "none" || c.content === "normal" ? "" : sub.dataset.used;
  return [row.querySelector(".nm").textContent, { top: b.top, height: b.height, before, dot: /gradient/.test(c.backgroundImage), colour: c.color, about: sub.textContent, title: sub.title, line: l.height, at: l.top - b.top, name: row.querySelector(".nm").getBoundingClientRect().top - b.top, left: l.left, right: l.right, inRow: l.bottom <= b.bottom && l.right <= b.right, wrapped: [...row.querySelectorAll(":scope > .who > .name > .lib-tag")].some((g) => g.getBoundingClientRect().top >= row.querySelector(".nm").getBoundingClientRect().bottom - 4) }];
})));

const I18N = strings().I18N;
const ENGINES = process.env.BROWSER ? { [process.env.BROWSER]: { chromium, webkit }[process.env.BROWSER] } : { chromium, webkit };
for (const [name, engine] of Object.entries(ENGINES)) test(name, async (t) => {
  const browser = await engine.launch();
  t.after(() => browser.close());
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [1180, 420]) await t.test(`${lang} ${width}`, async () => {
    const say = (k, v = {}) => {
      const s = lang === "en" ? k : I18N[lang][k];
      assert.ok(s, `${lang} has ${k}`);
      return s.replace(/\{(\w+)\}/g, (_, n) => v[n]);
    };
    const { ctx, page, errors, answer, came, asked } = await open(browser, lang, width);
    const was = await rows(page);
    assert.ok(Object.values(was).every((r) => !r.before), "nothing is said before the answer");
    answer(200, USE);
    await came;
    await page.waitForFunction(() => document.querySelectorAll("#view-library .sub[data-used]").length === 6);
    await settled(page);
    const now = await rows(page);

    const want = {
      pdf: say("In use now"), pptx: say("In use now"), "code-simplification": say("Used today"), tdd: say("Used yesterday"),
      planning: say("Used {n} days ago", { n: 12 }), debugging: say("Used {n} days ago", { n: 3 }),
    };
    for (const [n, r] of Object.entries(now)) {
      assert.equal(r.before, want[n] || "", n);
      assert.equal(r.dot, n === "pdf" || n === "pptx", `${n}: a dot for one in use now alone`);
      assert.deepEqual([r.top, r.height], [was[n].top, was[n].height], `${n}: its row stays where it was`);
      assert.equal(r.about, was[n].about, `${n}: its description is as it was`);
      if (r.before && r.line > 8) assert.ok(r.inRow, `${n}: its line is in its row: ${JSON.stringify(r)}`);
    }
    // in a narrow window a tag that went under the name has the line: the
    // description isn't drawn there either, and these words are in it
    const undrawn = Object.entries(now).filter(([, r]) => r.before && r.line <= 8);
    assert.deepEqual(undrawn.map(([n]) => n), width === 420 ? ["code-simplification"] : [], "the rows without their line");
    for (const [n, r] of undrawn) assert.ok(r.wrapped && was[n].line <= 8, `${n}: its tag has the line: ${JSON.stringify(r)}`);
    assert.notEqual(now.pdf.colour, now.tdd.colour, "one in use now has its own colour");
    assert.equal(now.debugging.about, "", "a skill without a description has the line to itself");
    // laid out as a row with a description, not as one with no line at all
    if (width === 1180) for (const k of ["at", "name"]) assert.ok(Math.abs(now.debugging[k] - now.tdd[k]) < 0.5, `debugging's ${k} ${now.debugging[k]}, tdd's ${now.tdd[k]}`);

    const locale = { en: "en-US", zh: "zh-CN", "zh-TW": "zh-TW", ja: "ja-JP", de: "de-DE", ko: "ko-KR" }[lang];
    const calls = (n) => (n === 1 ? say("1 call in the last 30 days") : say("{n} calls in the last 30 days", { n: n.toLocaleString(locale) }));
    assert.equal(now.pdf.title, calls(3) + "\n" + say("A session that called it today is still going") + "\n\n" + was.pdf.title);
    assert.equal(now["code-simplification"].title, calls(1) + "\n\n" + was["code-simplification"].title);
    assert.equal(now.planning.title, calls(1234) + "\n\n" + was.planning.title);
    assert.equal(now.debugging.title, calls(2));
    assert.equal(now.weather.title, was.weather.title, "one nobody called has its description alone");
    assert.ok(was.pdf.title.length > 20, "the description was in the tooltip");

    // the words fit before the description starts, and the page has no sideways scroll
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "no sideways scroll");
    assert.equal(asked(), 1, "asked once");
    assert.deepEqual(errors, []);
    await ctx.close();
  });

  await t.test("an answer that failed leaves the page as it was", async () => {
    const { ctx, page, errors, answer, came } = await open(browser, "en", 1180);
    const was = await rows(page);
    answer(500, { error: "no" });
    await (await came).finished();
    await settled(page);
    assert.deepEqual(await rows(page), was);
    assert.equal(await page.locator(".toast.show, .toast.err").count(), 0, "nothing is said of it");
    assert.deepEqual(errors, []);
    await ctx.close();
  });

  // rows are made as the list scrolls: one made after the answer has it too
  await t.test("a row made after the answer says it", async () => {
    const { ctx, page, answer, came } = await open(browser, "en", 1180);
    answer(200, USE);
    await came;
    await page.waitForFunction(() => document.querySelectorAll("#view-library .sub[data-used]").length === 6);
    await page.locator('#view-library .lib-skillparts .opt[data-seg="found"]').click();
    await page.locator('#view-library .lib-skillparts .opt[data-seg="library"]').click();
    await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-vl > .row.lib-skill").length >= 30);
    const now = await rows(page);
    assert.equal(now.pdf.before, "In use now");
    assert.equal(now.debugging.before, "Used 3 days ago");
    await ctx.close();
  });
});
