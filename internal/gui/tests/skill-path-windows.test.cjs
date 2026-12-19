// Run with Node's test runner and Playwright on the module path; see README.md.
// YujunT46308 on X, a Windows user's Library › Skills: a group's count
// said "13 in ~/.agents/skills" over a part headed ~\.agents\skills, and
// the rows' paths had backslashes too. On Windows every place the Skills
// page names that folder writes it as the paths beside it do: the count
// (the library part), Put skills in (the router part's Advanced), and
// every tooltip in each part, the agents' own too, in each language, in
// both engines.
// On a Mac it stays ~/.agents/skills (skill-group-shared.test.cjs).
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { open, part } = require("./skills-win-fixture.cjs");

const WIN = "~\\.agents\\skills";

const said = (page) => page.evaluate(() => {
  const root = document.querySelector("#view-library");
  const out = { slash: [], note: [...root.querySelectorAll(".lib-grouphead .lib-itself")].map((e) => e.textContent), where: [...root.querySelectorAll(".lib-skillwhere button")].map((e) => e.textContent) };
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let n; (n = walk.nextNode());) if (n.data.includes("~/.agents/skills")) out.slash.push("text: " + n.data.trim().slice(0, 80));
  for (const e of root.querySelectorAll("*")) for (const a of e.attributes) if (a.value.includes("~/.agents/skills")) out.slash.push(`${e.className || e.tagName} [${a.name}]: ${a.value.slice(0, 80)}`);
  return out;
});

for (const [engineName, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`skills on Windows name ~\\.agents\\skills as their paths do (${engineName})`, { timeout: 300000 }, async () => {
    const browser = await engine.launch();
    try {
      for (const [lang, width] of [["en", 1180], ["zh", 1180], ["zh-TW", 1180], ["ja", 1180], ["de", 1180], ["zh", 560]]) {
        const { ctx, page, errors } = await open(browser, lang, width);
        try {
          // each part of the tab: the list (open first), Put skills in under
          // the router part's Advanced, and the agents' own
          const s = await said(page);
          await page.locator('#view-library .lib-skillparts .opt[data-seg="router"]').click();
          await page.locator("#view-library .lib-skillrouter").waitFor();
          if (!(await page.locator("#view-library .lib-skillmore").evaluate((d) => d.open))) await page.locator("#view-library .lib-skillmore > summary").click();
          await page.locator("#view-library .lib-skillwhere button").first().waitFor();
          const r = await said(page);
          await part(page, "found");
          const f = await said(page);
          s.slash.push(...r.slash, ...f.slash);
          s.where = r.where;
          assert.deepEqual(s.slash, [], `${lang} ${width}px: ~/.agents/skills on a Windows page`);
          assert.ok(s.note.length >= 2 && s.note.every((x) => x.includes(WIN)), `${lang} ${width}px: the groups' counts ${JSON.stringify(s.note)}`);
          assert.ok(s.note.some((x) => /\b13\b/.test(x)), `${lang} ${width}px: On this computer's count ${JSON.stringify(s.note)}`);
          assert.ok(s.where.includes(WIN), `${lang} ${width}px: Put skills in ${JSON.stringify(s.where)}`);
          assert.deepEqual(errors, [], `${lang} ${width}px`);
        } finally {
          await ctx.close();
        }
      }
    } finally {
      await browser.close();
    }
  });
}
