// #6635 accepts a tooltip for the windows below the large-context badge
// Run the production model-list insertion without a browser
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");

const assets = path.resolve(__dirname, "../assets");
// modelorder.js imports signsheets.js for proxyName (unrelated to tooltip formatting);
// strip bare side-effect module imports so the file runs in vm.runInNewContext (#10977).
const source = fs.readFileSync(path.join(assets, "modelorder.js"), "utf8").replace(/^\s*import\s+["'][^"']+["'];?\s*$/gm, "");
const i18n = fs.readFileSync(path.join(assets, "i18n.js"), "utf8");
const words = vm.runInNewContext(i18n + "; I18N");

// i18n.js's own windowWords, in lang: the words every model tooltip says a
// window in (plugins#2380)
function sayer(lang) {
  const ctx = vm.createContext({ window: {}, navigator: { language: "" } });
  vm.runInContext(i18n + "; locale = " + JSON.stringify(lang), ctx);
  return ctx.windowWords;
}

function formatter(lang) {
  const page = {
    window: {},
    el: (tag, cls, text) => ({ textContent: text, className: cls }),
    intlLang: () => lang,
    t: (s, vars) => (words[lang]?.[s] || s).replace("{n}", vars.n),
    windowWords: sayer(lang),
  };
  vm.runInNewContext(source, page);
  return (context, name, chip, whole) => {
    const model = { id: "vendor/model", name, context, whole };
    const children = [];
    const order = page.window.modelOrder([model], { append: (child) => children.push(child) });
    order.put(chip, model);
    assert.equal(children[0], chip, "the tooltip is applied to the actual model chip being inserted");
  };
}

for (const [context, want] of [[128000, "128,000"], [200000, "200,000"], [256000, "256,000"], [300000, "300,000"], [960000, "960,000"], [1048576, "1,048,576"]]) {
  test(`a provider model exposes its ${context}-token window in its tooltip`, () => {
    const model = { title: "vendor/model" };
    formatter("en")(context, "Model", model);
    assert.equal(model.title, `vendor/model\nholds ${want} tokens`);
  });
}

for (const [lang, want] of [["en", "holds 300,000 tokens"], ["zh", "上下文 300,000 tokens"], ["zh-TW", "上下文 300,000 tokens"], ["ja", "300,000 トークンまで"], ["de", "fasst 300.000 Token"]]) {
  test(`${lang}: a model with no other tooltip exposes its context`, () => {
    const model = { title: "" };
    formatter(lang)(300000, "Model", model);
    assert.equal(model.title, want);
  });
}

test("a context already in the model name still has its exact token count", () => {
  const model = { title: "vendor/model" };
  formatter("en")(1048576, "Model (1M)", model);
  assert.equal(model.title, "vendor/model\nholds 1,048,576 tokens");
});

// GPT-5.4 and later: 1,050,000 in all, of which a prompt 922,000
// (plugins#2380); a whole no larger than the window says the window alone
for (const [lang, want] of [["en", "holds 1,050,000 tokens, a prompt up to 922,000"], ["zh", "上下文 1,050,000 tokens，输入最多 922,000"], ["ja", "1,050,000 トークンまで（入力は 922,000 まで）"], ["de", "fasst 1.050.000 Token, davon bis 922.000 Eingabe"]]) {
  test(`${lang}: a model's whole window is said with its prompt's share`, () => {
    const model = { title: "" };
    formatter(lang)(922000, "Model", model, 1050000);
    assert.equal(model.title, want);
  });
}

test("a whole no larger than the window is not said", () => {
  for (const whole of [0, 300000]) {
    const model = { title: "" };
    formatter("en")(300000, "Model", model, whole);
    assert.equal(model.title, "holds 300,000 tokens");
  }
});

test("unknown context leaves the model's other tooltip alone", () => {
  for (const n of [undefined, null, 0, -1]) {
    const model = { title: "vendor/model" };
    formatter("en")(n, "Model", model);
    assert.equal(model.title, "vendor/model");
  }
});
