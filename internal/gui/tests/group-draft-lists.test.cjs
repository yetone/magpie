// Run with Node's test runner; no browser. A new group's draft holds only
// what its way in gave it (New group, a model, a template, a copied group),
// so groupEditor fills the lists it lacks from one line. A list read there
// and missing from that line throws while the editor is drawn, and New group
// opens nothing: fast did (Add on a group made from a model), then ruleOnly
// (#11664).
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");

const src = fs.readFileSync(path.resolve(__dirname, "../assets/plugins/routing/client.js"), "utf8");

test("every list the group editor reads from its draft is one it fills", () => {
  const from = src.indexOf("\n  function groupEditor(g) {"), to = src.indexOf("\n  }\n", from);
  assert(from > 0 && to > from, "groupEditor is found");
  const editor = src.slice(from, to).replace(/^\s*\/\/.*$/gm, "");
  const fill = /for \(const k of \[([^\]]*)\]\) if \(!Array\.isArray\(d\[k\]\)\) d\[k\] = \[\];/.exec(editor);
  assert(fill, "the line that fills them is found");
  const filled = new Set([...fill[1].matchAll(/"(\w+)"/g)].map((m) => m[1]));
  // d is the draft, o a draft handed to one of the editor's helpers
  const read = new Set();
  const list = "at|concat|every|filter|find|findIndex|findLast|flatMap|forEach|includes|indexOf|join|length|map|pop|push|reduce|shift|slice|some|sort|splice|toSorted|unshift";
  for (const m of editor.matchAll(new RegExp(`(?<![\\w$.])[do]\\.(\\w+)\\.(?:${list})\\b`, "g"))) read.add(m[1]);
  for (const m of editor.matchAll(/(?:\.\.\.|\bof )d\.(\w+)\b(?!\s*(?:\|\||\?|\(|\.))/g)) read.add(m[1]);
  // the reader sees them at all
  for (const k of ["members", "rules", "off", "ruleOnly", "levels"]) assert(read.has(k), `${k} is read as a list`);
  assert.deepEqual([...read].filter((k) => !filled.has(k)), [], "read as a list and not filled: a new group's editor throws on it");
});
