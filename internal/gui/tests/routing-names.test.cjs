// Run with Node's test runner; needs no browser. Smart routing (智能路由)
// names one thing: the routing that rates each turn and picks the model for
// it (provider.Dynamic, "dynamic" where it is stored). It had named the
// default too, which readers took for the one that judges the task
// (canlee886 on X, 11-20; now Quota first), and the card of what every
// routing group saved. This fails when a name here is given to a second
// thing, or the old Dynamic comes back to the page.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { strings } = require("./strings.cjs");

const routing = path.resolve(__dirname, "../assets/plugins/routing");
const { I18N } = strings();
const NAME = { zh: "智能路由", "zh-TW": "智慧路由", ja: "スマートルーティング", de: "Smartes Routing", ko: "스마트 라우팅" };
// what every group saved, whichever way it routes, and the default's name
const OTHERS = ["Routing", "Routing savings", "Saved by routing", "Share what routing saved", "Quota first", "Standard routing group"];

test("Smart routing is the turn by turn routing's name only, in every language", () => {
  assert.deepEqual(Object.keys(I18N).sort(), Object.keys(NAME).sort());
  for (const [lang, name] of Object.entries(NAME)) {
    const words = I18N[lang];
    assert.equal(words["Smart routing"], name, lang);
    const shares = Object.keys(words).filter((k) => /^magpie's routing groups (have )?saved me/.test(k));
    assert.equal(shares.length, 3, `${lang}: the share texts read`);
    const hidden = Object.keys(words).filter((k) => k.includes("Routing savings in Settings"));
    assert.equal(hidden.length, 2, `${lang}: the hidden card's notes read`);
    for (const k of [...OTHERS, ...shares, ...hidden]) {
      assert.ok(words[k], `${lang}: ${k} has its words`);
      assert.ok(!words[k].toLowerCase().includes(name.toLowerCase()), `${lang}: ${JSON.stringify(k)} is called ${name} too: ${words[k]}`);
    }
  }
});

test("the page says Smart routing, not Dynamic", () => {
  const old = /\bDynamic (routing|policy|pool|top candidates)\b|\b[Dd]ynamic routing group\b|动态(路由|策略|模型池)|動態(路由|策略|模型池)|動的(ルーティング|ポリシー|モデルプール)|Dynamisch(es Routing|er Pool|e Routing|e Richtlinie)|동적 (라우팅|정책|모델 풀)/;
  const found = [];
  for (const [lang, words] of Object.entries(I18N)) for (const [k, v] of Object.entries(words)) if (old.test(k) || old.test(v) || k === "Dynamic") found.push(`${lang}: ${k}`);
  assert.deepEqual(found, []);
  for (const f of fs.readdirSync(routing)) if (f.endsWith(".js")) {
    const src = fs.readFileSync(path.join(routing, f), "utf8");
    assert.equal(src.match(old)?.[0], undefined, f);
  }
  const client = fs.readFileSync(path.join(routing, "client.js"), "utf8");
  assert.match(client, /\["dynamic", "Smart routing"\]/, "what is stored stays dynamic");
});
