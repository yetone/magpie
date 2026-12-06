// Run with Node's test runner and Playwright on the module path; see README.md.
// YujunT46308 on X, a Windows user's Library › Skills: "the columns don't
// line up, worse further down". Each row's All sat at its own x (a row
// whose agents wait behind +n had a narrower hand), a part's heading had
// its buttons after the chips, and a group's heading ended its chips at
// the chevron, so heading, part and row drew All and the chips' end at
// three x's. Down the list, on every row, part and heading, All starts at
// one x and the chips end at one x: with no agent chosen and with two,
// with an agent's profiles as one chip and a gone agent one skill still
// names, in both engines, Chinese and English, wide and narrow. A row
// too narrow for the whole hand (seven agents at 560px) keeps its name's
// least and gives up the room between All and the chips: its All may sit
// right of the column, its chips still end there.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { open } = require("./skills-win-fixture.cjs");

const columns = (page) => page.evaluate(() => {
  const x = (e) => Math.round(e.getBoundingClientRect().left * 10) / 10;
  const end = (e) => Math.round(e.getBoundingClientRect().right * 10) / 10;
  const out = [];
  const lines = [
    ...[...document.querySelectorAll("#view-library .lib-groups .lib-grouphead")].map((h) => ["heading", h.querySelector(".who")?.textContent, h]),
    ...[...document.querySelectorAll("#view-library .lib-groups .lib-subhead")].map((h) => ["part", h.querySelector(".name")?.textContent, h]),
    ...[...document.querySelectorAll("#view-library .lib-groups .lib-vl > .row.lib-skill")].map((r) => ["row", r.querySelector(".name")?.firstChild?.textContent, r]),
  ];
  for (const [kind, name, line] of lines) {
    const hand = line.querySelector(":scope > .lib-agents");
    if (!hand) continue;
    const all = hand.querySelector(":scope > .lib-ag.all");
    // a name at its least (min(140px, 32%) of the row): the row hasn't the
    // width for the whole hand, and the room in it gives way first
    const who = line.querySelector(":scope > .who"), cs = getComputedStyle(line);
    const inner = line.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
    const squeezed = !!who && line.classList.contains("with-agents") && who.getBoundingClientRect().width <= Math.min(140, 0.32 * inner) + 0.5;
    out.push({ kind, name: (name || "").trim().slice(0, 28), all: all ? x(all) : null, end: end(hand), squeezed });
  }
  return out;
});

// the x's and the lines at each, for the message
const spread = (lines, key) => {
  const at = new Map();
  for (const l of lines) if (l[key] != null) at.set(l[key], [...(at.get(l[key]) || []), l.kind + " " + l.name]);
  const xs = [...at.keys()];
  return { width: xs.length ? Math.max(...xs) - Math.min(...xs) : 0, at: Object.fromEntries([...at].map(([k, v]) => [k, v.slice(0, 4)])) };
};

const CASES = [];
for (const chosen of [false, true]) for (const lang of ["zh", "en"]) for (const width of [1180, 560]) CASES.push({ lang, width, opts: { chosen } });
CASES.push({ lang: "en", width: 1180, opts: { profiles: true } }, { lang: "zh", width: 560, opts: { profiles: true, chosen: true } });

for (const [engineName, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`skills: All and the chips' end at one x down the list (${engineName})`, { timeout: 600000 }, async () => {
    const browser = await engine.launch();
    try {
      for (const { lang, width, opts } of CASES) {
        const { ctx, page, errors } = await open(browser, lang, width, opts);
        try {
          const what = `${lang} ${width}px${opts.chosen ? ", two agents chosen" : ""}${opts.profiles ? ", profiles and a gone agent" : ""}`;
          const lines = await columns(page);
          assert.ok(lines.filter((l) => l.kind === "heading").length >= 2 && lines.filter((l) => l.kind === "part").length >= 2 && lines.filter((l) => l.kind === "row").length >= 30, `${what}: the list drew ${lines.length} hands`);
          const withAll = lines.filter((l) => l.all != null);
          assert.ok(withAll.some((l) => l.kind === "heading") && withAll.some((l) => l.kind === "part"), `${what}: All on a heading and a part`);
          const roomy = lines.filter((l) => !l.squeezed), squeezed = lines.filter((l) => l.squeezed);
          // the reporter's five agents fit every row, at 560px too
          if (!opts.profiles) assert.deepEqual(squeezed.map((l) => l.kind + " " + l.name), [], `${what}: rows without the width for their hand`);
          const all = spread(roomy, "all"), end = spread(lines, "end");
          assert.ok(all.width <= 0.5, `${what}: All at ${Object.keys(all.at).length} x's: ${JSON.stringify(all.at)}`);
          assert.ok(end.width <= 0.5, `${what}: the chips end at ${Object.keys(end.at).length} x's: ${JSON.stringify(end.at)}`);
          // a row without the width gives up the room before All, never more
          const column = Math.min(...roomy.filter((l) => l.all != null).map((l) => l.all));
          for (const l of squeezed) if (l.all != null) assert.ok(l.all >= column - 0.5, `${what}: ${l.kind} ${l.name}'s All at ${l.all}, left of the column at ${column}`);
          if (opts.profiles) {
            const rows = await page.evaluate(() => ({
              family: document.querySelectorAll("#view-library .lib-vl > .row.lib-skill .lib-ag[data-members]").length,
              gone: !!document.querySelector('#view-library .lib-vl > .row.lib-skill .lib-ag[data-agent="workbuddy"]'),
            }));
            assert.ok(rows.family > 0 && rows.gone, `${what}: Hermes' profiles as one chip and the gone WorkBuddy on its row: ${JSON.stringify(rows)}`);
          }
          assert.deepEqual(errors, [], what);
        } finally {
          await ctx.close();
        }
      }
    } finally {
      await browser.close();
    }
  });
}
