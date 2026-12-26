// Run with Node's test runner; no browser. MAGPIE_ASSETS selects older
// assets to see it fail.
// 0xMixiaoxiao on X: WorkBuddy AI's card said DeepSeek's window in Chinese
// ("deepseek-v4.1-flash token（估算）") and Kimi's in English
// ("kimi-k3.2-flash tokens (est.)"), as the words were kept for the one
// model by name. A window counting a model's tokens says its words in the
// reader's language for any model, the one a plugin adds next too, alone
// or named after its pool, and the model's id stays as it is.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const i18n = fs.readFileSync(path.join(assets, "i18n.js"), "utf8");

function sayer(lang) {
  const ctx = vm.createContext({ window: {}, navigator: { language: "" } });
  vm.runInContext(i18n + "; locale = " + JSON.stringify(lang), ctx);
  return ctx.winWord;
}

const says = {
  en: [(m) => m + " tokens (est.)", (m) => m + " tokens"],
  zh: [(m) => m + " token（估算）", (m) => m + " token"],
  "zh-TW": [(m) => m + " token（估算）", (m) => m + " token"],
  ja: [(m) => m + " のトークン（推定）", (m) => m + " のトークン"],
  de: [(m) => m + "-Token (geschätzt)", (m) => m + "-Token"],
  ko: [(m) => m + " 토큰 (추정)", (m) => m + " 토큰"],
};

for (const [lang, [est, plain]] of Object.entries(says)) {
  test(`${lang}: a window of any model's tokens is said in the reader's language`, () => {
    const word = sayer(lang);
    for (const m of ["deepseek-v4.1-flash", "kimi-k3.2-flash", "vendor/next-9"]) {
      assert.equal(word(m + " tokens (est.)"), est(m));
      assert.equal(word(m + " tokens"), plain(m));
      assert.equal(word("WorkBuddy · " + m + " tokens (est.)"), "WorkBuddy · " + est(m));
    }
    // words that aren't a model's id stay as the vendor gave them, and a
    // name the page has whole keeps its own words
    assert.equal(word("Bonus tokens"), "Bonus tokens");
    if (lang !== "en") assert.notEqual(word("Free model tokens"), "Free model tokens");
  });
}
