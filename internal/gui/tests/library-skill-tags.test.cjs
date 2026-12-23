// Library › Skills: a skill's tags are read whole, its name gives way (#5512,
// found in our own tests: at 420px a long name left "Lädt Code her…" and a
// dot of the tags after it). The name keeps the first line and is what is
// cut, in the library to one line, in your agents to two; a tag that doesn't
// fit goes under it, in the description's room, so a check that answers
// moves no row whose tags have one line there. A row taller than its list
// counted on is counted again, and what is being read stays where it is.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");
const { serve } = require("./skills-win-fixture.cjs");

const LONG = "Simplifies code for clarity and maintainability while preserving exact behavior. Use when refactoring, reviewing a diff, or when asked to make code easier to read, without changing what it does.";
const N = "vercel-react-best-practices-and-composition-patterns";
const skill = (name, extra = {}) => ({ name, description: LONG, kind: "github", source: "https://github.com/acme/skills/tree/main/skills/" + name, agents: ["claude"], ...extra });
// every tag a row can have, but for the check's
const ALL = { check: { status: "update", held: { warns: 1 }, url: "https://github.com/acme/skills" }, edited: true, behind: ["claude"], pending: true, frontmatterError: "yaml", manual: true, bundle: "acme-kit" };
const OWN = [skill(N, ALL), skill("short", ALL), skill(N + "-off", { ...ALL, offHere: true }), skill(N + "-one", { check: { status: "update", url: "https://github.com/acme" } }), skill(N + "-man", { manual: true }), skill(N + "-warned"), skill(N + "-bare", { description: "" }), skill("tdd", { manual: true }), skill("here-off", { offHere: true }), skill("calls", { calls: [{ name: "grilling", path: "skills/grilling" }] }), skill("bare", { description: "" }), skill("warned"), skill("plain")];
const FOUND = [
  { name: N, description: LONG, agents: ["codex"], manual: true, frontmatterError: "yaml" },
  { name: N + "-link", description: LONG, agents: ["codex", "claude"], manual: true, link: "C:\\x\\notes" },
  { name: "short", description: LONG, agents: ["claude"], manual: true },
  { name: "plain", description: LONG, agents: ["claude"] },
  { name: "bare", description: "", agents: ["claude"], link: "C:\\x\\bare" },
  { name: N + "-warned", description: LONG, agents: ["claude"] },
  { name: "a".repeat(90), description: LONG, agents: ["claude"] },
];
const WARNED = new Set([N, "short", N + "-off", N + "-warned", N + "-bare", N + "-link", "warned"]);
const warns = (names) => Object.fromEntries([...names].map((n) => [n, { warns: 1, kinds: ["download"] }]));

// the page at width, its two checks held until page.answer(); own is the
// library's skills, page.next(own) what the page reads the next time
async function open(browser, lang, width, own = OWN, check = warns(WARNED), height = 2600) {
  const ctx = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
  await ctx.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); });
  const page = await ctx.newPage();
  const s = serve(lang), errors = [];
  recordNavigationErrors(page, browser.browserType().name(), errors); // the reload can cut off a fetch in WebKit
  let answer, held;
  page.hold = () => { held = new Promise((r) => { answer = r; }); };
  page.answer = () => answer();
  page.hold();
  page.next = (v) => { own = v; };
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url());
    if (/^\/api\/library\/check\/(found-)?skills$/.test(url.pathname) && !url.searchParams.has("name")) {
      await held;
      return route.fulfill({ json: check }).catch(() => {}); // the page may be gone
    }
    if (url.pathname === "/api/library") {
      let got;
      await s({ request: () => route.request(), fulfill: async (x) => { got = x; } });
      return route.fulfill({ json: { ...got.json, skills: own, foundSkills: FOUND, sameNameSkills: [{ ...got.json.sameNameSkills[0], name: N, manual: true, frontmatterError: "yaml" }] } });
    }
    return s(route);
  });
  await page.goto("http://magpie.test/");
  await page.locator('button[data-view="library"]').click();
  await page.locator("#view-library .lib-vl > .row.lib-skill").first().waitFor();
  await settled(page);
  return { ctx, page, errors };
}

// two frames: a list counted again has been drawn
const settled = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
const tagged = (page, n) => page.waitForFunction((n) => document.querySelectorAll("#view-library .row.lib-row .lib-scantag").length === n, n).then(() => settled(page));

// each row by its name: where it, its name, its tags and its description are
const rows = (page, sel) => page.evaluate((sel) => Object.fromEntries([...document.querySelectorAll("#view-library " + sel)].map((row) => {
  const top = row.getBoundingClientRect().top;
  const box = (e) => { const b = e.getBoundingClientRect(); return { top: b.top - top, bottom: b.bottom - top, left: b.left, right: b.right, width: b.width, height: b.height }; };
  const whole = (e) => e.scrollWidth <= e.clientWidth && e.scrollHeight <= e.clientHeight + 1;
  const who = row.querySelector(":scope > .who"), nm = who.querySelector(":scope > .name > .nm");
  const sub = who.querySelector(":scope > .sub"), line = who.querySelector(":scope > .lib-hereline, :scope > .sub:empty + .lib-src"), state = row.querySelector(":scope > .lib-tag");
  const text = document.createRange();
  if (sub?.firstChild) text.selectNodeContents(sub);
  return [nm.textContent + (row.classList.contains("lib-samename") ? " copy" : ""), {
    at: top, height: row.getBoundingClientRect().height, who: box(who), name: { ...box(nm), whole: whole(nm) }, says: nm.title || row.title,
    tags: [...who.querySelectorAll(":scope > .name > .lib-tag")].map((e) => ({ ...box(e), says: e.textContent, whole: whole(e) })),
    sub: sub?.firstChild ? text.getBoundingClientRect().top - top : null, line: line && box(line), state: state && { ...box(state), whole: whole(state) },
  }];
})), sel);
const near = (a, b, by = 0.6) => Math.abs(a - b) <= by;
// a line between a name and its description (Off on this computer, what a
// skill calls), or its source's in place of one, is as far from them as
// before tags had lines of their own: a pixel under where a description's
// text starts, two over it
const spaced = (r, plain) => near(r.line.top - r.name.bottom, plain.sub - plain.name.bottom + 1) && (r.sub === null || near(r.sub - r.line.bottom, 2));

const engines = process.env.BROWSER === "webkit" ? [["webkit", webkit]] : process.env.BROWSER === "chromium" ? [["chromium", chromium]] : [["chromium", chromium], ["webkit", webkit]];
for (const [engineName, engine] of engines) {
  test(`${engineName}: a skill's tags are whole, its name is cut, and the check's answer moves no row`, { timeout: 300000 }, async () => {
    const browser = await engine.launch();
    try {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [360, 420, 640, 980]) {
        const { ctx, page, errors } = await open(browser, lang, width);
        const at = `${lang} ${width}px`;
        // what holds of a row in either list; gives how many lines of tags
        // are under its name
        const reads = (name, r, plain, most) => {
          const where = `${at}: ${name}: ${JSON.stringify(r)}`;
          assert.ok(r.says.includes(name.replace(/ copy$/, "")), `the whole name isn't in its tooltip, ${where}`);
          assert.ok(Math.round(r.name.height / plain.name.height) <= most, `the name has more than ${most} lines, ${where}`);
          for (const x of r.tags) {
            assert.ok(x.whole || near(x.width, r.who.width, 1), `"${x.says}" is cut with room left, ${where}`);
            assert.ok(x.top >= r.name.top - 1 && x.bottom <= r.height && x.right <= r.who.right + 0.5, `"${x.says}" is out of its row, ${where}`);
          }
          const tops = [...new Set(r.tags.map((x) => Math.round(x.top)))].sort((a, b) => a - b);
          for (let i = 1; i < tops.length; i++) assert.ok(tops[i] - tops[i - 1] >= 20, `lines of tags touch, ${where}`);
          return tops.filter((y) => y > r.name.bottom - 4).length;
        };
        try {
          const before = await rows(page, ".lib-vl > .row.lib-skill");
          assert.equal(Object.keys(before).length, OWN.length, at);
          page.answer();
          await tagged(page, OWN.filter((s) => WARNED.has(s.name)).length);
          const after = await rows(page, ".lib-vl > .row.lib-skill");
          for (const [name, r] of Object.entries(after)) {
            const under = reads(name, r, after.plain, 1), was = before[name], where = `${at}: ${name}: ${JSON.stringify([was, r])}`;
            const h = r.line ? 74 : 51;
            if (under <= 1) assert.deepEqual([was.height, r.height], [h, h], `a row its tags fit in has another height, ${where}`);
            // name and tags on one line: the description is where it is with none
            if (!under && r.sub !== null && name !== "calls") assert.ok(near(r.sub - (h - 51), after.plain.sub), `the description moved, ${where}`);
          }
          for (const n of ["here-off", "calls"]) assert.ok(spaced(after[n], after.plain), `${at}: ${n}'s line isn't in its place: ${JSON.stringify([after[n], after.plain])}`);
          // and the text of a row with such a line is in its middle, as plain's is
          const middle = (r) => (r.name.top + r.sub) / 2;
          for (const n of ["here-off", "calls"]) assert.ok(near(middle(after[n]) - 11.5, middle(after.plain)), `${at}: ${n}'s text isn't in its row's middle: ${JSON.stringify([after[n], after.plain])}`);
          assert.ok(near((after.bare.name.top + after.bare.name.bottom) / 2, 25.5), `${at}: a name alone isn't in its row's middle: ${JSON.stringify(after.bare)}`);
          if (width === 420) assert.ok(after[N].height > 100, `${at}: all the tags have lines of their own: ${JSON.stringify(after[N])}`);
          // the list counted on what its rows came to
          const room = await page.evaluate(() => [...document.querySelectorAll("#view-library .lib-vl")].map((v) => [v.getBoundingClientRect().height, [...v.children].reduce((n, r) => n + r.getBoundingClientRect().height, 0)]));
          for (const [has, needs] of room) assert.ok(near(has, needs, 1), `${at}: a list has ${has}px for ${needs}px of rows`);

          // read again, with the check still out: its last answer at once
          page.hold();
          page.next(OWN.map((s) => s.name === "plain" ? { ...s, description: "Another. " + LONG } : s));
          await page.evaluate(() => { for (const r of document.querySelectorAll("#view-library .lib-skill")) r.old = true; });
          await page.locator('button[data-view="library"]').click();
          await page.waitForFunction(() => { const rs = [...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")]; return rs.length && !rs.some((r) => r.old); });
          await settled(page);
          const again = await rows(page, ".lib-vl > .row.lib-skill");
          for (const [name, r] of Object.entries(after)) {
            assert.equal(again[name].tags.length, r.tags.length, `${at}: ${name} lost a tag while the check is asked again`);
            assert.ok(near(again[name].at, r.at) && near(again[name].height, r.height), `${at}: ${name} moved when the list was drawn again: ${JSON.stringify([r, again[name]])}`);
          }

          // In your agents
          await page.locator('#view-library .lib-skillparts .opt[data-seg="found"]').click();
          await page.locator("#view-library .lib-samename").waitFor();
          await settled(page);
          const bare = await rows(page, ".row.lib-found");
          assert.equal(Object.keys(bare).length, FOUND.length + 1, at);
          page.answer();
          await tagged(page, FOUND.filter((f) => WARNED.has(f.name)).length);
          const found = await rows(page, ".row.lib-found");
          for (const [name, r] of Object.entries(found)) {
            const under = reads(name, r, found.plain, 2), was = bare[name], where = `${at}: ${name}: ${JSON.stringify([was, r])}`;
            if (under <= 1) assert.ok(near(r.height, was.height, 0.1), `the check's answer moved the rows under it, ${where}`);
            if (!under && r.sub !== null && !name.endsWith(" copy")) assert.ok(near(r.sub - r.name.bottom, found.plain.sub - found.plain.name.bottom), `the description moved, ${where}`);
          }
          assert.ok(spaced(found.bare, found.plain), `${at}: the source of a skill with no description isn't in its place: ${JSON.stringify([found.bare, found.plain])}`);
          const long = found["a".repeat(90)], copy = found[N + " copy"];
          if (width <= 420) assert.ok(Math.round(long.name.height / found.plain.name.height) === 2 && !long.name.whole, `${at}: a long name has two lines and is cut there: ${JSON.stringify(long)}`);
          assert.ok(copy.state.whole && (copy.name.whole || width === 640 && copy.who.width >= 159), `${at}: "not the library's" or the name beside it is cut: ${JSON.stringify(copy)}`);

          // its Remove says the whole name, and the agent it is taken out of
          if (width === 360) {
            await page.locator("#view-library .row.lib-found:not(.lib-samename)").first().locator("button.lib-icon.danger").click();
            await page.locator(".lib-editor .ehead b").waitFor();
            const said = await page.evaluate(() => {
              const b = document.querySelector(".lib-editor .ehead b"), ed = b.closest(".lib-editor"), r = document.createRange();
              r.selectNodeContents(b);
              const t = r.getBoundingClientRect(), e = ed.getBoundingClientRect();
              return { head: b.textContent, text: ed.textContent, inside: t.left >= e.left && t.right <= e.right && b.scrollWidth <= b.clientWidth + 1 };
            });
            assert.ok(said.head.includes(N) && said.inside, `${at}: the dialog cuts the name: ${JSON.stringify(said)}`);
            assert.ok(said.text.includes("Codex"), `${at}: the dialog names no agent: ${JSON.stringify(said)}`);
          }
          assert.deepEqual(errors, [], at);
        } finally {
          page.answer();
          await ctx.close();
        }
      }
    } finally {
      await browser.close();
    }
  });

  test(`${engineName}: rows made taller above the view leave what is read where it is`, { timeout: 120000 }, async () => {
    const browser = await engine.launch();
    try {
      // the check's tag is on a third line under the name
      const many = Array.from({ length: 60 }, (_, i) => skill(`${N}-${String(i).padStart(2, "0")}`, { manual: true, frontmatterError: "yaml", pending: true }));
      const { ctx, page, errors } = await open(browser, "de", 420, many, warns(many.map((s) => s.name)), 900);
      try {
        const v = await page.locator("#view-library").boundingBox();
        await page.mouse.move(v.x + v.width / 2, v.y + v.height / 2);
        await page.mouse.wheel(0, 900);
        await page.waitForFunction(() => document.querySelector("#view-library").scrollTop > 800);
        let last = -1; // until the wheel's scroll has ended
        for (let y; (y = await page.evaluate(() => document.querySelector("#view-library").scrollTop)) !== last; last = y) await page.waitForTimeout(200);
        const view = () => page.evaluate(() => {
          const p = document.querySelector("#view-library"), edge = p.getBoundingClientRect().top;
          window.readRow ||= [...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].find((r) => r.getBoundingClientRect().top >= edge);
          return { name: window.readRow.querySelector(".nm").textContent, top: window.readRow.getBoundingClientRect().top, live: window.readRow.isConnected, room: document.querySelector("#view-library .lib-vl").getBoundingClientRect().height, scroll: p.scrollTop };
        });
        const was = await view();
        page.answer();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-scantag").length > 5);
        await settled(page);
        await settled(page);
        const is = await view();
        assert.ok(is.live && is.scroll > was.scroll + 20, `nothing above the view grew: ${JSON.stringify([was, is])}`);
        assert.ok(near(is.top, was.top, 1.5), `the row being read moved: ${JSON.stringify([was, is])}`);
        // and to the foot: every row has its room, none over another
        const lastShown = () => page.evaluate(() => [...document.querySelectorAll("#view-library .lib-vl .nm")].pop().textContent);
        for (let i = 0; i < 40 && await lastShown() !== many.at(-1).name; i++) { await page.mouse.wheel(0, 1500); await page.waitForTimeout(80); }
        await settled(page);
        const foot = await page.evaluate(() => { const rs = [...document.querySelectorAll("#view-library .lib-vl > .row.lib-skill")].map((r) => r.getBoundingClientRect()); return { rows: rs.length, apart: rs.slice(1).map((r, i) => r.top - rs[i].bottom).filter((d) => Math.abs(d) > 1) }; });
        assert.equal(await lastShown(), many.at(-1).name);
        assert.ok(foot.rows > 1 && !foot.apart.length, JSON.stringify(foot));

        // opened again, the reminder over the list is there before the
        // check answers, as it had warnings the last time
        page.hold();
        await page.reload();
        await page.locator('button[data-view="library"]').click();
        await page.locator("#view-library .lib-scanlisthint").waitFor();
        await settled(page);
        const top = () => page.evaluate(() => document.querySelector("#view-library .lib-vl > .row.lib-skill").getBoundingClientRect().top);
        const first = await top();
        assert.equal(await page.locator("#view-library .lib-scantag").count(), 0);
        page.answer();
        await page.locator("#view-library .lib-scantag").first().waitFor();
        await settled(page);
        assert.ok(near(await top(), first), `the list moved from ${first} to ${await top()}`);
        assert.deepEqual(errors, []);
      } finally {
        page.answer();
        await ctx.close();
      }
    } finally {
      await browser.close();
    }
  });
}
