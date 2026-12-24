// Run with Node's test runner and Playwright on NODE_PATH; both engines, or
// one with BROWSER=chromium|webkit. listNames (i18n.js) joins every list of
// names the GUI says in a sentence, as its language does. Intl.ListFormat
// puts Chinese's 和 right against the names, which read
// "Claude Fable 6和Claude Opus 5.5": it takes a space beside Latin letters,
// digits and their signs, and none beside Chinese.
const assert = require("node:assert/strict");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const words = path.resolve(__dirname, "../assets/i18n.js");
const LISTS = [
  [["Codex", "Claude Code"], "Codex 和 Claude Code"],
  [["Claude Fable 6", "Claude Opus 5.5"], "Claude Fable 6 和 Claude Opus 5.5"],
  [["Codex", "Qoder CN", "Pi"], "Codex、Qoder CN 和 Pi"],
  [["09:00–12:00", "14:00–18:00"], "09:00–12:00 和 14:00–18:00"],
  [["m-cheap (Cheap)", "m-dear (Dear)"], "m-cheap (Cheap) 和 m-dear (Dear)"],
  [["Écrit", "été"], "Écrit 和 été"],
  // each side of it by itself
  [["豆包", "Codex"], "豆包和 Codex"],
  [["Codex", "豆包"], "Codex 和豆包"],
  [["通义", "豆包"], "通义和豆包"],
  // a name's own 和 is the name's
  [["A和B", "和", "C"], "A和B、和和 C"],
  [["Codex"], "Codex"],
  [[], ""],
  [["", "Codex"], "和 Codex"],
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": names are joined as the GUI's language joins them", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.addScriptTag({ path: words });
    const joined = (lang) => page.evaluate(([lang, lists]) => {
      locale = lang;
      return lists.map((l) => [listNames(l), new Intl.ListFormat(intlLang()).format(l)]);
    }, [lang, LISTS.map(([l]) => l)]);
    for (const lang of ["zh", "zh-TW"]) assert.deepEqual((await joined(lang)).map(([ours]) => ours), LISTS.map(([, want]) => want), lang);
    // the others' lists are right as they come
    for (const lang of ["en", "ja", "ko", "de"]) for (const [ours, theirs] of await joined(lang)) assert.equal(ours, theirs, lang);
  });
}
