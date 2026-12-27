// node --test site/: markdown as shared rules and instructions are drawn (md.js)
import { test } from "node:test";
import assert from "node:assert/strict";
import { mdHTML, mdPlain } from "./md.js";

test("md: headings, lists nested by indent, emphasis and code", () => {
  const src = "# Global\n## One\n1. Lead with the answer.\n2. Ask about **unclear goals** first:\n   - `npm` stays\n   - *not* this\n\n- a\n- [x] done";
  assert.equal(mdHTML(src),
    "<h2>Global</h2><h3>One</h3><ol><li>Lead with the answer.</li><li>Ask about <strong>unclear goals</strong> first:<ul><li><code>npm</code> stays</li><li><em>not</em> this</li></ul></li></ol><ul><li>a</li><li>☑ done</li></ul>");
});

test("md: HTML is words, a link its words and address, code as written", () => {
  assert.equal(mdHTML('<script>alert(1)</script> [x](https://evil.example "t") ![p](https://img)'),
    '<p>&lt;script&gt;alert(1)&lt;/script&gt; x <span class="md-url">https://evil.example</span> p</p>');
  assert.equal(mdHTML("```js\nconst a = \"<b>\";\n```"), "<pre><code>const a = &quot;&lt;b&gt;&quot;;</code></pre>");
  assert.equal(mdHTML("snake_case and 2*3*4"), "<p>snake_case and 2*3*4</p>");
});

test("md: quotes, tables, rules and lines of a paragraph", () => {
  assert.equal(mdHTML("> a **b**\n> c\n\n---\n\n| h | i |\n|---|:-:|\n| 1 | 2 |\nx\ny"),
    '<blockquote><p>a <strong>b</strong><br>c</p></blockquote><hr><div class="md-table"><table><thead><tr><th>h</th><th>i</th></tr></thead><tbody><tr><td>1</td><td>2</td></tr></tbody></table></div><p>x<br>y</p>');
});

// the 17th line of a paragraph on was taken for 17 deep, its marks shown
test("md: every line of a long paragraph is drawn", () => {
  const lines = Array.from({ length: 40 }, (_, i) => `line ${i} is **bold**`);
  assert.equal(mdHTML(lines.join("\n")), `<p>${lines.map((_, i) => `line ${i} is <strong>bold</strong>`).join("<br>")}</p>`);
});

test("md: plain words keep the lines, lose the marks", () => {
  assert.equal(mdPlain("# A\n## B **c** `d`\n- e\n> f\n---\n[g](https://h)\n```\n# kept\n```"), "A\nB c d\ne\nf\ng\n# kept");
});

// A shared item is anyone's text, drawn on every view of its page. Each
// of these took seconds to minutes, or threw, before every pattern was
// bounded (a "# a" heading over 30K spaces ran past two minutes; "> " 50K
// deep overflowed the stack). Each now takes a few ms; 1s leaves room.
test("md: anyone's text is drawn in bounded time and depth", () => {
  const sp = " ".repeat(99000);
  const cases = {
    "deep quote": ">".repeat(99990) + " a",
    "deep items": "- ".repeat(49000) + "a",
    "heading over spaces": "# a" + sp + "x",
    "divider over spaces": "|a|\n" + sp + "x",
    "heading over U+2028": "# " + sp + "a b",
    "item over U+2028": "- " + sp + "a b",
    "closing #s": "# " + "#".repeat(99000) + "x",
    "backtick runs": Array.from({ length: 440 }, (_, k) => "`".repeat(k + 1)).join(" "),
    "bold left open": "**a ".repeat(24990),
    "struck left open": "~~a ".repeat(24990),
    "pictures left open": "![".repeat(49990),
    "links left open": "[a](".repeat(24990),
    "titles left open": '[a](b "'.repeat(14000),
    "blank lines in a list": "- a\n" + "\n".repeat(99000) + "x",
  };
  for (const [name, src] of Object.entries(cases)) {
    for (const draw of [mdHTML, mdPlain]) {
      // the work it takes, not how long a busy machine keeps it waiting
      const from = process.cpuUsage();
      draw(src);
      const used = process.cpuUsage(from);
      const ms = (used.user + used.system) / 1000;
      assert.ok(ms < 1000, `${draw.name} of ${name} took ${ms.toFixed(0)}ms`);
    }
  }
  // still drawn as markdown under the bounds
  assert.equal(mdHTML("# A ##"), "<h2>A</h2>");
  assert.equal(mdHTML("## B#"), "<h3>B</h3>");
  assert.equal(mdPlain("## A ##\nC# and F#"), "A\nC# and F#");
  assert.equal(mdHTML("``a ` b``"), "<p><code>a ` b</code></p>");
  assert.equal(mdHTML("- a\n\n\n  b\n- c"), "<ul><li><p>a</p><p>b</p></li><li>c</li></ul>");
  assert.equal(mdHTML("|a|\n  |---|  \n|1|"), '<div class="md-table"><table><thead><tr><th>a</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table></div>');
});
