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

// the page with the answer held until answer(status, body), which every later
// ask gets too until next(body). Its clock runs on, and can be put forward
async function open(browser, lang, width, motion = "reduce", dark = false) {
  const ctx = await browser.newContext({ viewport: { width, height: 4200 }, reducedMotion: motion });
  await ctx.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); });
  const page = await ctx.newPage(), s = serve(lang), errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.clock.install();
  let answer, asked = 0, later = null;
  const held = new Promise((r) => { answer = (status, json) => r({ status, json }); });
  await page.route("**/*", async (route) => {
    if (new URL(route.request().url()).pathname !== "/api/sessions/library-skills") return s(route);
    asked++;
    const first = await held;
    return route.fulfill(later || first);
  });
  const came = page.waitForResponse((r) => r.url().endsWith("/api/sessions/library-skills"));
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-vl > .row.lib-skill").length >= 30);
  await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-scantag").length >= 2);
  await settled(page);
  if (dark) await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
  return { ctx, page, errors, answer, came, asked: () => asked, next: (json) => { later = { status: 200, json }; } };
}

const expectAsked = async (page, asked, n) => {
  for (let i = 0; i < 100 && asked() < n; i++) await settled(page);
  assert.equal(asked(), n);
  await settled(page);
};
// the window put out of sight, and back
// nothing more was asked: the page's own request comes back only after any it
// sent before, so one that shouldn't have gone is counted by then
const askedNoMore = async (page, asked, n, why) => {
  await page.evaluate(() => fetch(location.href).then((r) => r.text()));
  assert.equal(asked(), n, why);
};
const hide = (page, hidden) => page.evaluate((h) => {
  Object.defineProperty(document, "hidden", { configurable: true, get: () => h });
  document.dispatchEvent(new Event("visibilitychange"));
}, hidden);

const settled = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));

// each row by its skill's name: its box, its line's words as drawn, whether
// the mark's colour and dot are on, and where the line's box ends
const rows = (page) => page.evaluate(() => Object.fromEntries([...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].map((row) => {
  const sub = row.querySelector(":scope > .who > .sub"), b = row.getBoundingClientRect(), l = sub.getBoundingClientRect();
  const c = getComputedStyle(sub, "::before"), before = c.content === "none" || c.content === "normal" ? "" : sub.dataset.used;
  return [row.querySelector(".nm").textContent, { top: b.top, height: b.height, before, dot: /gradient/.test(c.backgroundImage), colour: c.color, about: sub.textContent, title: sub.title, line: l.height, at: l.top - b.top, name: row.querySelector(".nm").getBoundingClientRect().top - b.top, left: l.left, right: l.right, inRow: l.bottom <= b.bottom && l.right <= b.right, wrapped: [...row.querySelectorAll(":scope > .who > .name > .lib-tag")].some((g) => g.getBoundingClientRect().top >= row.querySelector(".nm").getBoundingClientRect().bottom - 4) }];
})));

// the rows drawn as in use now, and those whose dot pulses
const lit = (page) => page.evaluate(() => {
  const name = (x) => x.closest(".lib-skill").querySelector(".nm").textContent;
  return {
    rows: [...document.querySelectorAll("#view-library .lib-skill")].filter((r) => !/^rgba\(0, 0, 0, 0\)$|^transparent$/.test(getComputedStyle(r).backgroundColor)).map(name).sort(),
    pulse: document.getAnimations().filter((a) => a.animationName === "lib-live" && a.effect.getTiming().iterations === Infinity && a.effect.target.matches(".sub")).map((a) => name(a.effect.target)).sort(),
  };
});
// every row's flash from now on, by its skill, kept in the page
const watchFlashes = (page) => page.evaluate(() => {
  window.flashes = [];
  document.addEventListener("animationstart", (e) => { if (e.animationName === "lib-used") window.flashes.push(e.target.querySelector(".nm").textContent); });
});
const flashes = (page) => page.evaluate(() => window.flashes.splice(0).sort());
const using = (more) => ({ days: 30, skills: { ...USE.skills, ...more } });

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
    const { ctx, page, errors, answer, came, asked } = await open(browser, lang, width, "reduce", width < 600); // the narrow ones in the dark
    const was = await rows(page);
    assert.ok(Object.values(was).every((r) => !r.before), "nothing is said before the answer");
    await page.clock.fastForward(11000);
    await askedNoMore(page, asked, 1, "not asked again while an answer is on its way");
    assert.deepEqual(await lit(page), { rows: [], pulse: [] });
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
    // less motion: their rows are tinted, and nothing pulses
    assert.deepEqual(await lit(page), { rows: ["pdf", "pptx"], pulse: [] });
    assert.deepEqual(errors, []);
    if (process.env.ARTIFACT_DIR) await page.screenshot({ path: `${process.env.ARTIFACT_DIR}/use-${name}-${lang}-${width}.png`, clip: { x: 0, y: Math.max(0, now.pdf.top - 300), width, height: 620 } });
    await ctx.close();
  });

  // the page is left open while an agent works (CHENGJIAHEGOXIS on X)
  await t.test("a skill taken up while the page is open lights its row by itself", async () => {
    const { ctx, page, errors, answer, came, asked, next } = await open(browser, "en", 1180, "no-preference");
    await watchFlashes(page);
    answer(200, USE);
    await came;
    await page.waitForFunction(() => document.querySelectorAll("#view-library .sub[data-used]").length === 6);
    await settled(page);
    assert.deepEqual(await lit(page), { rows: ["pdf", "pptx"], pulse: ["pdf", "pptx"] });
    assert.deepEqual(await flashes(page), [], "what the page opened with is no news");
    const was = await rows(page);
    await page.evaluate(() => document.querySelectorAll("#view-library .lib-skill").forEach((r) => { r.kept = true; }));

    // pdf is called again, tdd and weather are taken up, pptx's session ended
    next(using({ pdf: { calls: 4, ago: 0, now: true }, tdd: { calls: 3, ago: 0, now: true }, weather: { calls: 1, ago: 0, now: true }, pptx: { calls: 5, ago: 0 } }));
    await page.clock.fastForward(5000);
    await page.waitForFunction(() => document.querySelectorAll("#view-library .sub[data-used]").length === 7);
    await page.waitForFunction(() => window.flashes.length >= 3);
    assert.equal(asked(), 2);
    assert.deepEqual(await flashes(page), ["pdf", "tdd", "weather"], "a new call flashes its row");
    await page.waitForFunction(() => !document.querySelector("#view-library .lib-skill.justused"));
    await page.clock.fastForward(300); // the ground's own fade
    await page.waitForFunction(() => !document.getAnimations().some((a) => a.transitionProperty));
    assert.deepEqual(await lit(page), { rows: ["pdf", "tdd", "weather"], pulse: ["pdf", "tdd", "weather"] });
    const now = await rows(page);
    assert.equal(now.pptx.before, "Used today");
    assert.equal(now.tdd.before, "In use now");
    assert.match(now.weather.title, /^1 call in the last 30 days\n/);
    for (const [n, r] of Object.entries(now)) assert.deepEqual([r.top, r.height], [was[n].top, was[n].height], `${n}: its row stays where it was`);
    assert.ok(await page.evaluate(() => [...document.querySelectorAll("#view-library .lib-skill")].every((r) => r.kept)), "no row is drawn again");

    // the same answer again is no news
    await page.clock.fastForward(5000);
    await expectAsked(page, asked, 3);
    assert.deepEqual(await flashes(page), []);

    // out of sight, or on another tab, nothing is asked; back on it, at once,
    // and the calls made meanwhile don't all flash
    await hide(page, true);
    await page.clock.fastForward(30000);
    await askedNoMore(page, asked, 3, "nothing is asked while the window is out of sight");
    next(using({ pdf: { calls: 9, ago: 0, now: true }, planning: { calls: 1240, ago: 0, now: true } }));
    await hide(page, false);
    await askedNoMore(page, asked, 4, "asked at once when the window is back, not at the next turn");
    await page.waitForFunction(() => /In use now/.test([...document.querySelectorAll("#view-library .lib-skill")].find((r) => r.querySelector(".nm").textContent === "planning").querySelector(".sub").dataset.used));
    await settled(page);
    assert.deepEqual(await flashes(page), []);
    await page.evaluate(() => document.querySelector('#view-library .lib-tabs .opt[data-seg="mcp"]').click());
    await page.waitForFunction(() => !document.querySelector("#view-library .lib-skill"));
    await page.clock.fastForward(30000);
    await askedNoMore(page, asked, 4, "nothing is asked on another tab");
    assert.deepEqual(errors, []);
    await ctx.close();
  });

  // a folded heading says that one of its skills is in use
  await t.test("a folded group has the dot of its skills in use", async () => {
    const { ctx, page, answer, came, next } = await open(browser, "en", 1180, "no-preference");
    answer(200, USE);
    await came;
    await page.waitForFunction(() => document.querySelectorAll("#view-library .sub[data-used]").length === 6);
    const groups = await page.evaluate(() => [...document.querySelectorAll("#view-library .lib-group")].map((g) => [g.dataset.group, [...g.querySelectorAll(".lib-skill .nm")].map((n) => n.textContent)]));
    const dots = () => page.evaluate(() => [...document.querySelectorAll("#view-library .lib-group")].filter((g) => [...g.querySelectorAll(".lib-livedot")].some((d) => d.getBoundingClientRect().width > 0)).map((g) => g.dataset.group));
    assert.deepEqual(await dots(), [], "an open group says it on its rows");
    for (const [key] of groups) await page.locator(`#view-library .lib-group[data-group="${key}"] > .lib-grouphead .lib-glyph, #view-library .lib-group[data-group="${key}"] > .lib-grouphead .lib-logo`).first().click();
    await page.waitForFunction(() => !document.querySelector("#view-library .lib-grouphead.open"));
    const has = groups.filter(([, names]) => names.includes("pdf") || names.includes("pptx")).map(([k]) => k);
    assert.ok(has.length && has.length < groups.length, JSON.stringify(groups));
    assert.deepEqual(await dots(), has);
    if (process.env.ARTIFACT_DIR) await page.screenshot({ path: `${process.env.ARTIFACT_DIR}/folded-${name}.png`, clip: { x: 0, y: 0, width: 1180, height: 700 } });
    next(using({ pdf: { calls: 3, ago: 0 }, pptx: { calls: 5, ago: 0 } }));
    await page.clock.fastForward(5000);
    await page.waitForFunction(() => ![...document.querySelectorAll("#view-library .lib-livedot")].some((d) => !d.hidden));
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
