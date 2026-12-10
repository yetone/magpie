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

test("md: plain words keep the lines, lose the marks", () => {
  assert.equal(mdPlain("# A\n## B **c** `d`\n- e\n> f\n---\n[g](https://h)\n```\n# kept\n```"), "A\nB c d\ne\nf\ng\n# kept");
});
