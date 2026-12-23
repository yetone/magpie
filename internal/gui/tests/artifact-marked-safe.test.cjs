// What a page renders as Markdown is often another viewer's or a model's
// text. The marked.js magpie serves runs none of it: no raw HTML, no
// javascript: link, no alt text that closes its quotes, by any way in
// (parse, parseInline, a Renderer or a Marked of the page's own). The Docs
// starter's own pass holds the same with a marked.js that does nothing.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const artDir = path.resolve(__dirname, "../../artifact");
const upstream = zlib.gunzipSync(fs.readFileSync(path.join(artDir, "libs/marked.js.gz"))).toString();
const guard = fs.readFileSync(path.join(artDir, "marked_safe.js"), "utf8");
const docs = fs.readFileSync(path.join(artDir, "templates/docs.html"), "utf8");
const sanitize = docs.slice(docs.indexOf("function sanitizeHTML(html) {"), docs.indexOf("function render() {"));

const hostile = [
  '<img src=x onerror="hit(1)">',
  "<script>hit(1)</script>",
  "<svg onload=hit(1)></svg>",
  "text <img src=x onerror=hit(1)> text",
  "<details open ontoggle=hit(1)><summary>a</summary></details>",
  "<iframe srcdoc=\"<script>parent.hit(1)</script>\"></iframe>",
  "<code><img src=x onerror=hit(1) </code>",
  "a <pre><img src=x onerror=hit(1) b",
  "a <code>&lt;b <img src=x onerror=hit(1)//",
  "<!-- --><img src=x onerror=hit(1)>",
  "<!<!-- -->img src=x onerror=hit(1)>",
  '![" onerror="hit(1)](x)',
  '![a](x "\\" onerror=\\"hit(1)")',
  "![<img src=x onerror=hit(1)>](javascript:hit(1))",
  "- [ ] <img src=x onerror=hit(1)>",
  "| a |\n| --- |\n| <img src=x onerror=hit(1)> |",
  '```"><img src=x onerror=hit(1)>\ncode\n```',
  "# <img src=x onerror=hit(1)>",
];
const links = [
  "[a](javascript:hit(1))",
  "[a](JaVaScRiPt:hit(1))",
  "[a](<java\tscript:hit(1)>)",
  "[a](<\u0001javascript:hit(1)>)",
  "[a](javascript&colon;hit(1))",
  "[a](java&#115;cript:hit(1))",
  "[a](javascript&#58hit(1))",
  "[a](java&Tab;script:hit(1))",
  "[a](vbscript:hit(1))",
  "[a](data:text/html,<script>hit(1)</script>)",
  "<javascript:hit(1)>",
  "[a][b]\n\n[b]: javascript:hit(1)",
  '<a href="javascript:hit(1)">a</a>',
  '<a href="java&#9;script:hit(1)">a</a>',
  '<form action="javascript:hit(1)"><button>a</button></form>',
  '<svg><a xlink:href="javascript:hit(1)"><text>a</text></a></svg>',
];

// What an element in the page could still do.
const live = `(root) => {
  const bad = [];
  for (const el of root.querySelectorAll("*")) {
    if (/^(script|iframe|object|embed|svg|form|style|base|meta|link)$/i.test(el.tagName)) bad.push(el.outerHTML);
    for (const a of el.attributes) {
      if (/^on/i.test(a.name)) bad.push(el.outerHTML);
      if (/^(href|src|action|formaction|xlink:href)$/i.test(a.name)) {
        const p = new URL(a.value, "https://page.invalid/").protocol;
        if (!/^(https?|mailto|tel):$/.test(p) && !/^data:image\\//.test(a.value)) bad.push(el.outerHTML);
      }
    }
  }
  return bad;
}`;

for (const [name, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`marked.js runs nothing in the Markdown it renders (${name})`, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.setContent('<!doctype html><div id="out"></div><script>window.hits = 0; window.hit = () => { window.hits++; };</script>');
    await page.addScriptTag({ content: upstream + guard });
    const run = (text) => page.evaluate(async ([text, live]) => {
      const out = document.getElementById("out"), bad = [];
      const ways = {
        parse: () => marked.parse(text),
        breaks: () => marked.parse(text, { breaks: true, gfm: true }),
        pedantic: () => marked.parse(text, { pedantic: true, gfm: false }),
        inline: () => marked.parseInline(text),
        "a Renderer of the page's": () => marked.parse(text, { renderer: new marked.Renderer() }),
        "a Marked of the page's": () => new marked.Marked().parse(text),
        "tokens parsed apart": () => marked.parser(marked.lexer(text)),
        "magpie's name for it": () => MagpieMarked.parse(text),
      };
      for (const [way, make] of Object.entries(ways)) {
        out.innerHTML = make();
        for (const b of (0, eval)(live)(out)) bad.push(way + ": " + b);
        out.querySelectorAll("a").forEach((a) => a.setAttribute("target", "_self"));
      }
      await new Promise((r) => setTimeout(r, 30));
      return { bad, hits: window.hits };
    }, [text, live]);
    for (const text of [...hostile, ...links]) {
      assert.deepEqual(await run(text), { bad: [], hits: 0 }, text);
    }
  });

  test(`marked.js still renders what Markdown is for (${name})`, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.setContent("<!doctype html>");
    await page.addScriptTag({ content: upstream + guard });
    const html = (text) => page.evaluate((text) => marked.parse(text).trim(), text);
    const cases = {
      "**b** _i_ ~~d~~ `<c>`": "<p><strong>b</strong> <em>i</em> <del>d</del> <code>&lt;c&gt;</code></p>",
      '[a](https://x.dev/?a=1&b=2 "t")': '<p><a href="https://x.dev/?a=1&b=2" title="t">a</a></p>',
      "[a](page.html#x) [b](#s) [c](/d:e) [d](mailto:a@b.c)":
        '<p><a href="page.html#x">a</a> <a href="#s">b</a> <a href="/d:e">c</a> <a href="mailto:a@b.c">d</a></p>',
      "[a](R&D.md)": '<p><a href="R&D.md">a</a></p>',
      "https://x.dev": '<p><a href="https://x.dev">https://x.dev</a></p>',
      "![A \"B\" & c](/_blob/1)": '<p><img src="/_blob/1" alt="A &quot;B&quot; &amp; c"></p>',
      "![a](data:image/png;base64,AAAA)": '<p><img src="data:image/png;base64,AAAA" alt="a"></p>',
      "a<br>b H<sub>2</sub>O &copy; <kbd>K</kbd>": "<p>a<br>b H<sub>2</sub>O &copy; <kbd>K</kbd></p>",
      "a <!-- not shown --> b": "<p>a  b</p>",
      "a < b && c > d": "<p>a &lt; b &amp;&amp; c &gt; d</p>",
      "[a](javascript:x)": "<p>a</p>",
      "<div class=x>a</div>": "&lt;div class=x&gt;a&lt;/div&gt;",
    };
    for (const [text, want] of Object.entries(cases)) assert.equal(await html(text), want, text);
    assert.match(await html("- [x] done\n- [ ] not"), /<li><input checked="" disabled="" type="checkbox"> done<\/li>/);
    assert.match(await html("| a |\n| --- |\n| 1 |"), /<table>[\s\S]*<td>1<\/td>/);
    assert.match(await html("```js\nx < 1\n```"), /<pre><code class="language-js">x &lt; 1\n<\/code><\/pre>/);
    assert.match(await html("<details>\n<summary>More</summary>\n\ntext\n\n</details>"), /<details>\n<summary>More<\/summary>[\s\S]*<p>text<\/p>[\s\S]*<\/details>/);
    // a page's own renderer is its own business
    assert.equal(await page.evaluate(() => {
      const own = new marked.Marked({ renderer: { html: ({ text }) => text } });
      return own.parseInline('<i class="x">a</i>');
    }), '<i class="x">a</i>');
  });

  test(`the Docs starter keeps others' HTML from running with any marked.js (${name})`, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    const page = await browser.newPage();
    await page.setContent('<!doctype html><div id="out"></div><script>window.hits = 0; window.hit = () => { window.hits++; };</script>');
    await page.addScriptTag({ content: upstream + "\n" + sanitize });
    for (const text of [...hostile, ...links]) {
      const got = await page.evaluate(async ([text, live]) => {
        const out = document.getElementById("out");
        out.replaceChildren(sanitizeHTML(marked.parse(text)));
        const bad = (0, eval)(live)(out);
        await new Promise((r) => setTimeout(r, 30));
        return { bad, hits: window.hits };
      }, [text, live]);
      assert.deepEqual(got, { bad: [], hits: 0 }, text);
    }
    const kept = await page.evaluate(() => {
      const out = document.getElementById("out");
      out.replaceChildren(sanitizeHTML(marked.parse("[a](https://x.dev) ![b](data:image/png;base64,AAAA)\n\n- [x] c\n\n| d |\n| :-: |\n| e |")));
      return [out.querySelector("a").getAttribute("href"), out.querySelector("img").getAttribute("src"),
        out.querySelector("input").type, out.querySelector("td").getAttribute("align")];
    });
    assert.deepEqual(kept, ["https://x.dev", "data:image/png;base64,AAAA", "checkbox", "center"]);
  });
}
