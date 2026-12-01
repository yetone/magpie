// public/deck.js is built from deck/ (deck/build.mjs); it says the hash of
// what it was built from, so a change to deck/ or to three's version that
// wasn't built fails here
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { sourceHash } from "./deck/build.mjs";

const first = () => readFileSync(new URL("./public/deck.js", import.meta.url), "utf8").split("\n", 1)[0];

test("public/deck.js is built from deck/ as it is now", () => {
  const got = first().match(/\(source ([0-9a-f]{16})\)/);
  assert.ok(got, first());
  assert.equal(got[1], sourceHash(), "deck/ changed since public/deck.js was built: cd site && npm ci && bun deck/build.mjs");
});

test("public/deck.js carries three's licence line", () => {
  assert.match(first(), /three\.js, MIT/);
});

test("the contributors page leads to the deck, in its own language", () => {
  for (const [f, href] of [["docs/contributors.html", "/cards"], ["docs/zh/contributors.html", "/cards?lang=zh"], ["docs/ja/contributors.html", "/cards?lang=ja"]]) {
    const text = readFileSync(new URL(`./public/${f}`, import.meta.url), "utf8");
    assert.ok(text.includes(`<a href="${href}">`), f);
  }
});
