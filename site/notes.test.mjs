// node --test site/: a release's notes grouped by area (tw2k on X), each
// entry's area read from the subjects of the commits it names.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { AREAS, KINDS, areaOf, entries, render, zhTexts, zhPrompt, prompt, isAreaHeading, withoutAreas } from "./notes.mjs";

const area = (s) => AREAS[areaOf(s)].key;
const A = (k) => AREAS.findIndex((a) => a.key === k);

test("notes: a subject's area is the first one its prefix names", () => {
  // subjects as they are on main (v0.1.6880 to v0.1.6886 and around)
  const cases = [
    ["gateway(gemini): keep placeholder notes out of model-role functionResponse turns (#10836)", "Routing"],
    ["gateway: a relay's echoed request is never read as its refusal", "Routing"],
    ["provider: a saved Claude account refused after a failed refresh is tried again", "Providers"],
    ["redact: a signed turn's tool call input goes upstream as the vendor wrote it", "Masking"],
    ["sessions: a cached file's calls are read into a slice made for them", "Sessions"],
    ["library, gui: the MCP tab keeps its scroll", "Library"],
    ["provider, gui: a hidden account keeps its name", "Providers"],
    ["usage/gateway: a call's cost is kept", "Usage"],
    ["agent, gateway, library: support DataElement DSH Desktop (#10781)", "Agents"],
    ["provider, gateway, catalog: a base URL asked about again is parsed once", "Providers"],
    ["catalog, provider: ignore provider prefixes in media model checks (#10826)", "Providers"],
    ["gui, provider: the editor keeps its rows", "Providers"],
    ["plugin host: a plugin's fetch keeps its headers", "Plugins"],
    ["routing groups: a group's members keep their order", "Routing"],
    ["codex: the app-server is restarted when stale", "Agents"],
    ["update: the Daily channel waits for CI", "Settings"],
    ["gui tests: the card gap is measured on every page", "Interface"],
    // a conventional type(scope) is about its scope
    ["perf(gateway): a Chat parse reads the body as a view and copies only what it keeps", "Routing"],
    ["fix(gateway): an item inside a tool run goes after the run in a translated Responses request (#7975)", "Routing"],
    ["perf(plugin): a gateway hook's request and reply go into the host's line once", "Plugins"],
    ["test(gui): the Routing page's savings card is measured", "Routing"],
    ["fix(gateway, provider): retry routing failure", "Routing"],
    ["feat(provider/gui): keep provider keys", "Providers"],
    ["refactor(docs and gateway): clean fallback path", "Routing"],
    ["fix(gui, provider): keep provider rows", "Providers"],
    ["whatsnew: with an update waiting, Since the last update lists only what is not installed", "Settings"],
    ["quotas: each card names its account's pin, so a client finds a model's allowance (#9883)", "Providers"],
  ];
  for (const [s, want] of cases) assert.equal(area(s), want, s);
});

test("notes: a GUI-wide prefix is read by the subject's words, else Interface", () => {
  assert.equal(area("gui: a Providers refresh builds its model-id sets once for every provider"), "Providers");
  assert.equal(area("gui: a group's member ids are written into one buffer"), "Routing");
  assert.equal(area("gui: the Usage page's chart keeps its range"), "Usage");
  assert.equal(area("gui: DSH Desktop's description is translated in every language"), "Interface");
  assert.equal(area("tui: the list scrolls with the mouse wheel"), "Interface");
});

test("notes: a subject with no prefix, or one nothing names, is Other", () => {
  assert.equal(area("Bump the version"), "Other");
  assert.equal(area("site: the home page's sponsors"), "Other");
  assert.equal(area(""), "Other");
  assert.equal(AREAS.at(-1).key, "Other");
});

test("notes: an entry takes the area most of its commits name, the more important on a tie", () => {
  const subjects = ["gui: the Agents page sorts hidden agents last", "gateway: a fallback keeps the stream", "redact: a file name is not an email"];
  const got = entries('Sure:\n```json\n{"entries": [' +
    '{"kind": "fix", "commits": [3, 2], "text": "Fallback keeps the stream."},' +
    '{"kind": "feature", "commits": [1], "text": "Hidden agents go last."},' +
    '{"kind": "nonsense", "commits": [9], "text": "  Something   else. "},' +
    '{"kind": "fix", "commits": [3], "text": ""}' +
    ']}\n```', subjects);
  assert.deepEqual(got.map((e) => [e.kind, AREAS[e.area].key, e.text]), [
    ["fix", "Routing", "Fallback keeps the stream."],
    ["feature", "Agents", "Hidden agents go last."],
    ["improvement", "Other", "Something else."],
  ]);
  // a speed-up over six provider commits, one gateway and one agent's:
  // Providers, though Routing is more important
  const perf = ["gui: a Providers refresh builds its sets once", "provider: a key's fingerprint is written once", "provider: a held-list key is made once",
    "gateway: a base URL is parsed once", "provider, gui: protocols in one allocation", "agent: a look's key is made once", "provider: picks without a set", "catalog, provider: prefixes once"];
  assert.equal(AREAS[entries('{"entries": [{"kind": "performance", "commits": [1, 2, 3, 4, 5, 6, 7, 8, 4], "text": "x"}]}', perf)[0].area].key, "Providers");
  // unrecognized commits count for nothing and never outvote a named area (#10855)
  const mixed = ["gateway: retry routing", "chore: tidy notes", "Bump version"];
  assert.equal(AREAS[entries('{"entries": [{"kind": "fix", "commits": [1, 2, 3], "text": "Retry routing."}]}', mixed)[0].area].key, "Routing");
  // with only unrecognized commits, the entry still lands in Other
  assert.equal(AREAS[entries('{"entries": [{"kind": "fix", "commits": [2, 3], "text": "Maintenance."}]}', mixed)[0].area].key, "Other");
  for (const bad of ["", "no json", "{", '{"entries": []}', '{"entries": [{"kind": "fix"}]}', '{"x": 1}']) {
    assert.equal(entries(bad, subjects), null, bad);
  }
});

test("notes: render puts kinds and areas in their order, the model's order kept inside an area", () => {
  const list = [
    { kind: "fix", area: A("Other"), text: "f-other" },
    { kind: "feature", area: A("Interface"), text: "replays scroll with the mouse" },
    { kind: "feature", area: A("Routing"), text: "groups fall back" },
    { kind: "fix", area: A("Routing"), text: "f-routing" },
    { kind: "feature", area: A("Routing"), text: "groups warm up" },
    { kind: "performance", area: A("Sessions"), text: "p-sessions" },
  ];
  assert.equal(render(list), [
    "## Features", "### Routing", "- groups fall back", "- groups warm up", "### Interface", "- replays scroll with the mouse",
    "", "## Performance Improvements", "### Sessions", "- p-sessions",
    "", "## Bug Fixes", "### Routing", "- f-routing", "### Other", "- f-other",
  ].join("\n"));
  const zh = render(list, "zh", ["f其他", "回放", "回退", "f路由", "预热", "p会话"]);
  assert.equal(zh, [
    "## 新功能", "### 路由", "- 回退", "- 预热", "### 界面", "- 回放",
    "", "## 性能改进", "### 会话", "- p会话",
    "", "## 错误修复", "### 路由", "- f路由", "### 其他", "- f其他",
  ].join("\n"));
});

test("notes: the Chinese is one non-empty line for each entry, or none", () => {
  const list = [{ text: "a" }, { text: "b" }];
  assert.deepEqual(zhTexts('```json\n["一", " 二 "]\n```', list), ["一", "二"]);
  for (const bad of ['["一"]', '["一", ""]', '["一", 2]', "一\n二", ""]) assert.equal(zhTexts(bad, list), null, bad);
  assert.match(zhPrompt(list), /JSON array of 2 strings/);
  assert.match(prompt(["gateway: x", "gui: y"]), /\n1\. gateway: x\n2\. gui: y$/);
});

// The headings are the GUI's own words: whatsnew.js reads them, and the
// Chinese ones are what i18n.js shows for the same page.
test("notes: each heading's Chinese is the GUI's", () => {
  const src = readFileSync(new URL("../internal/gui/assets/i18n.js", import.meta.url), "utf8");
  const zh = src.slice(src.indexOf("\n  zh: {"), src.indexOf('\n  "zh-TW": {'));
  assert.ok(zh.length > 1000, "i18n.js's zh table not found");
  const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  for (const { key, zh: want } of [...AREAS, ...KINDS.map((k) => ({ key: k.en, zh: k.zh }))]) {
    if (key === want) continue;
    const m = new RegExp(`^\\s*${esc(JSON.stringify(key))}: (".*?"),\\s*$`, "m").exec(zh);
    assert.ok(m, `no zh for ${key}`);
    assert.equal(JSON.parse(m[1]), want, key);
  }
});

test("notes: an app from before areas gets each entry under its kind", () => {
  const md = render([
    { kind: "feature", area: 0, text: "a" }, { kind: "feature", area: 1, text: "b" }, { kind: "fix", area: A("Other"), text: "c" },
  ]) + "\n\n### Install\n\n- x";
  assert.equal(withoutAreas(md), "## Features\n- a\n- b\n\n## Bug Fixes\n- c\n\n### Install\n\n- x");
  assert.equal(withoutAreas(md.replace(/### Routing/, "### 路由")), withoutAreas(md));
  // a heading of another kind stays
  for (const l of ["### Install", "### 安装", "## Routing", "### Routing changes", "### Performance: Responses replies"]) assert.equal(isAreaHeading(l), false, l);
  for (const l of ["### Routing", "### 资源库", "### other", "### Artifacts"]) assert.equal(isAreaHeading(l), true, l);
});
