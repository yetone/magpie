// Run with Node's test runner; needs no browser. A provider that can't be
// saved says why in the window's language (tRefusal in i18n.js), whatever
// names stand before the reason and whatever reason it ends in. That every
// reason in Go has its words is TestEveryRefusalIsTranslated's.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");

const assets = path.resolve(__dirname, "../assets");
const src = fs.readFileSync(path.join(assets, "i18n.js"), "utf8");
const page = new Function("window", "document", "navigator", "localStorage", `${src}
  return { I18N, REFUSALS, tRefusal, set: (l) => { locale = l; } };`)(
  globalThis, { documentElement: {}, querySelectorAll: () => [] }, { language: "en", languages: ["en"] }, { getItem: () => null, setItem() {} });
const fill = (s, vars) => s.replace(/\{(\w+)\}/g, (_, k) => vars[k]);

for (const lang of Object.keys(page.I18N)) {
  const say = (en, vars = {}) => fill(page.I18N[lang][en], vars);
  test(`${lang}: each refusal with its values reads as its translation`, () => {
    page.set(lang);
    for (const en of page.REFUSALS) {
      const vars = { id: "my co", sub: "Codex", name: "My: Co", v: "a.b*c", n: "12", path: "/a b/c.pem", key: "sk-…12", date: "2026-01-02", why: "open /x: no such file", h: "X-Key", f: "stream" };
      assert.equal(page.tRefusal(fill(en, vars)), say(en, vars));
    }
  });

  test(`${lang}: the names before a reason are kept, and a reason in one is read too`, () => {
    page.set(lang);
    const bare = "give a bare host name, as in the URL: no scheme, port or path";
    const port = "the port isn't a number from 1 to 65535";
    const wait = "a request waits from 0 (as long as it takes) to {n} seconds, not {v}";
    const host = "needs a host name: {why}";
    for (const [said, want] of [
      [`myco: resolve: "x y": ${bare}`, `myco: resolve: "x y": ${say(bare)}`],
      [`myco: resolve: a.example: ${port}`, `myco: resolve: a.example: ${say(port)}`],
      [`myco: resolve: a.example: dns: needs a host name: ${bare}`, `myco: resolve: a.example: dns: ${say(host, { why: say(bare) })}`],
      [`myco: ${fill(wait, { n: "3600", v: "-1" })}`, `myco: ${say(wait, { n: "3600", v: "-1" })}`],
      ["That name is taken", say("That name is taken")],
    ]) assert.equal(page.tRefusal(said), want);
  });

  test(`${lang}: any other text stays as it is`, () => {
    page.set(lang);
    for (const s of ["", "read tcp 10.0.0.1:1: connection reset", "myco: ", ": x", "a: b: c: d", "NOT a base url"]) assert.equal(page.tRefusal(s), s);
  });
}

test("the editor's refusals and the status line go through tRefusal", () => {
  const app = fs.readFileSync(path.join(assets, "app.js"), "utf8");
  assert.ok(!/editorError\((tNotice\()?e\.message/.test(app), "an error in the editor as it came");
  assert.match(app, /function statusErr\(e\) \{ status\(tRefusal\(e\.message\)/);
});
