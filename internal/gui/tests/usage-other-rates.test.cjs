// Run with Node's test runner. Usage › Overview's folded Other row sums
// its agents with usageSum, and its speed is the median of all their
// replies, as the Requests' Other is: the sum keeps the speeds'
// histograms (#8806, ManTouMT). Without them it fell back to all tokens
// over all time, 9 tok/s for nine fast replies and one slow one.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const { test } = require("node:test");

const assets = path.resolve(__dirname, "../assets");

function extractBlock(src, anchor, endAnchor) {
  const start = src.indexOf(anchor);
  assert(start >= 0, `anchor not found: ${anchor}`);
  const end = src.indexOf(endAnchor, start + anchor.length);
  assert(end > start, `end anchor not found: ${endAnchor}`);
  return src.slice(start, end);
}

test("usageSum merges speed rate histograms so folded Other reports the median tok/s", () => {
  const appSrc = fs.readFileSync(path.join(assets, "app.js"), "utf8");
  const pageSrc = fs.readFileSync(path.join(assets, "plugins/usage/page.js"), "utf8");
  const ctx = {};
  const code = [
    extractBlock(appSrc, "function ledHistMedian(", "\nfunction ledGroupSpeed("),
    extractBlock(pageSrc, "function ledRatesPlus(", "\nfunction renderUsage("),
    "this.api = { ledSpeed, ledFloor, usageSum };",
  ].join("\n");
  vm.runInNewContext(code, ctx);
  const { ledSpeed, ledFloor, usageSum } = ctx.api;

  // Bin 400 ≈ 1 tok/s; bin 632 ≈ 100 tok/s (1.02 ** (632 - 399.5) ≈ 99.96).
  // 1 slow reply (100 tok / 100s) + 9 fast replies (100 tok / 1s each).
  // Median is ~100 tok/s; fallback total tokens / total time is 1000 / 109 ≈ 9 tok/s.
  const slow = { calls: 1, output: 100, decode_n: 1, decode_out: 100, decode_ms: 100000, floor_n: 1, floor_out: 100, floor_ms: 100000, rates: { s: { 400: 1 }, f: { 400: 1 } } };
  const fast = { calls: 9, output: 900, decode_n: 9, decode_out: 900, decode_ms: 9000, floor_n: 9, floor_out: 900, floor_ms: 9000, rates: { s: { 632: 9 }, f: { 632: 9 } } };

  const summed = usageSum([slow, fast]);
  assert.equal(summed.calls, 10);
  assert.ok(summed.rates, "usageSum must preserve and merge rates histogram");
  assert.equal(Math.round(ledSpeed(summed)), 100, `expected median 100 tok/s, got ${ledSpeed(summed)}`);
  assert.equal(Math.round(ledFloor(summed)), 100, `expected floor median 100 tok/s, got ${ledFloor(summed)}`);
});
