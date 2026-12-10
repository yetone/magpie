// Run with Node's test runner and Playwright on the module path; see README.md.
// A list box with nothing in it (the owner, 12-10): the Gateway page's
// Account groups editor drew "No account groups yet" flush against its
// box's rounded border, in the body's text. The gateway keys' own empty
// line had been mended on 10-25 with a rule for #gatewayKeys alone, so the
// next list box to say it was empty met the same bare line. The rule is
// now the box's (.accts > .none), and this test holds every list box to
// it, not one page's: the editor's real line is measured, and then every
// .accts on the page and in the editor is given an empty line of its own
// and measured too, so a box drawn somewhere new, or a rule of its
// surroundings that takes the inset away, is red here. Any other line of
// text a box holds outside its rows keeps off the border the same way.
// Chromium and WebKit, every language, wide and narrow, light and dark.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const NONE = { en: "No account groups yet", zh: "还没有账号组", "zh-TW": "還沒有帳號組", ja: "アカウントグループはまだありません", de: "Noch keine Kontogruppen" };
const OPEN = { en: "Account groups", zh: "账号组", "zh-TW": "帳號組", ja: "アカウントグループ", de: "Kontogruppen" };

// every .accts in the document: its own lines of text outside its rows,
// and an empty line of its own put in for the measure and taken out again
const boxes = (page) => page.evaluate(() => {
  const ref = getComputedStyle(document.querySelector("#activity .none"));
  const inset = (line, box) => {
    const b = box.getBoundingClientRect(), bs = getComputedStyle(box);
    const r = document.createRange();
    r.selectNodeContents(line);
    const t = r.getBoundingClientRect();
    return Math.min(t.left - b.left - parseFloat(bs.borderLeftWidth), b.right - parseFloat(bs.borderRightWidth) - t.right,
      t.top - b.top - parseFloat(bs.borderTopWidth), b.bottom - parseFloat(bs.borderBottomWidth) - t.bottom);
  };
  const out = [];
  for (const box of document.querySelectorAll(".accts")) {
    if (!box.getClientRects().length) continue;
    const where = (box.closest("[id]")?.id || "") + " ." + [...box.classList].join(".");
    for (const line of box.children) {
      if (line.classList.contains("acc") || ![...line.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim())) continue;
      out.push({ where, what: line.textContent.trim(), inset: inset(line, box), probe: false });
    }
    const probe = document.createElement("div");
    probe.className = "none";
    probe.textContent = "Nothing here yet";
    box.prepend(probe);
    const cs = getComputedStyle(probe);
    out.push({ where, what: "probe", inset: inset(probe, box), probe: true, muted: cs.color === ref.color, size: cs.fontSize === ref.fontSize });
    probe.remove();
  }
  return out;
});

const holds = (seen, label) => {
  assert(seen.length, `${label}: a list box to measure`);
  for (const s of seen) {
    assert(s.inset >= 10, `${label}: ${s.where}'s “${s.what}” is ${s.inset}px from its border`);
    if (s.probe) assert(s.muted && s.size, `${label}: ${s.where}'s empty line is muted and small, as Recent calls' is`);
  }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 390]) {
    for (const lang of Object.keys(NONE)) {
      for (const theme of ["light", "dark"]) {
        test(`${engine} ${width} ${lang} ${theme}: a list box with nothing in it says so inset from its border`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: theme })).newPage();
          page.setDefaultTimeout(6000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", fixture(lang, theme, [], { lan: true }));
          await page.goto("http://magpie.test/?view=gateway");
          await page.locator("#gatewayKeys .acc[data-key]").last().waitFor();
          await page.locator("#activity .none").waitFor();
          holds(await boxes(page), "the Gateway page");

          await page.getByRole("button", { name: OPEN[lang], exact: true }).click();
          const none = page.locator("#modal .acct-groups .accts > .none");
          await none.waitFor();
          assert.equal((await none.textContent()).trim(), NONE[lang]);
          const seen = await boxes(page);
          assert(seen.some((s) => s.where.includes("agp-list") && s.what === NONE[lang]), "the editor's own empty line measured");
          holds(seen, "the Account groups editor");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
