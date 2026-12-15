const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const vm = require("node:vm");

// Exercise the list selection in renderSessTop before it builds the DOM.
const page = fs.readFileSync(path.join(__dirname, "../assets/plugins/usage/page.js"), "utf8");
const count = page.match(/const cacheOf = [^;]+;\s*const usageTokens = [^;]+;/)[0];
const select = page.match(/function renderSessTop\(\)[\s\S]*?slide\(seg, "sessTop"\);([\s\S]*?)const body =/)[1];
function rows(top, usageWithCache, sessTopBy = "tokens") {
  return vm.runInNewContext(count + select + "list", {
    ov: { top }, sessTopBy, usageWithCache, tokensOf: s => s.input + s.output,
  });
}

test("Top sessions switches between two complete rankings", () => {
  const tokens = Array.from({ length: 8 }, (_, i) => ({ id: i + 1, input: 99 - i, output: 1 }));
  for (const last of [
    { input: 91, output: 1, cache_read: 10000 },
    { input: 91, output: 1, cache_write: 10000 },
    { input: 0, output: 0, cache_read: 10000 },
  ]) {
    const top = { tokens, cost: tokens, tokens_with_cache: [{ id: 9, ...last }, ...tokens.slice(0, 7)] };
    for (const on of [false, true, false]) {
      const list = rows(top, on);
      assert.equal(list.length, 8);
      assert.equal(list[0].id, on ? 9 : 1);
      assert.equal(list[7].id, on ? 7 : 8);
    }
    assert.equal(rows(top, true, "cost"), tokens);
  }
  const old = { tokens: [tokens[0], { ...tokens[1], cache_write: 10 }] };
  assert.equal(rows(old, true)[0].id, 2);
  assert.equal(rows(old, false)[0].id, 1);
});
