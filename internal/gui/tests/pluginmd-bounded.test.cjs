// Run with Node's test runner and Playwright on the module path; see README.md.
// pluginmd.js draws text that is anyone's: a plugin's README from npm, a
// rule or instructions shared on usemagpie.ai (the Library market's sheet,
// literal). Each pattern looks a bounded way ahead from where it starts, so
// no such text holds the window: a heading of "# a" over 30K spaces ran
// for minutes, and a line of "**a ", "<a " or "![" for seconds. Each case
// here, drawn both ways, must finish in 2s on Chromium and WebKit (a few
// ms now). MAGPIE_ASSETS selects older assets to see it fail, BROWSER
// narrows a run. No words of the UI are drawn, so one language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const engines = { chromium, webkit };
const BAR = 2000;

const sp = " ".repeat(99000);
const cases = {
  "heading over spaces": "# a" + sp + "x",
  "table divider over spaces": "|a|\n" + sp + "x",
  "heading over U+2028": "# " + sp + "a b",
  "item over U+2028": "- " + sp + "a b",
  "bold left open": "**a ".repeat(24990),
  "underlined bold left open": "__a ".repeat(24990),
  "pictures left open": "![".repeat(49990),
  "links left open": "[a](".repeat(24990),
  "HTML links left open": "<a href='x'>".repeat(8000),
  "tags left open": "<a ".repeat(33000),
  "web links left open": "<http://".repeat(12000),
  "comments left open": "<!--".repeat(24990),
  "many comments before style": "<!--x-->".repeat(20000) + "<style>body{}</style>",
  "scripts left open": "<script>".repeat(12000),
  "badges left open": "[![".repeat(33000),
  // math (KaCli on Discord): $ and $$ look a bounded way ahead too. The
  // cases of many lines have 10K: WebKit alone takes ~2s to put 50K
  // pieces of text in one paragraph (#9918), math or not
  "dollars": "$".repeat(99000),
  "math left open": "$a".repeat(49990),
  "math lines left open": "$$a\n".repeat(9990),
  "display lines left open": "$$\n".repeat(9990),
  "display left open over lines": "$$\n" + "a\n".repeat(9990),
  "escaped dollars": "\\$".repeat(49990),
  "code and dollars": "`$".repeat(49990),
  "math in bold left open": "**$a$ ".repeat(19990),
};

for (const [name, launcher] of Object.entries(engines)) {
  if (process.env.BROWSER && process.env.BROWSER !== name) continue;
  test(`pluginmd draws anyone's markdown in bounded time (${name})`, { timeout: 600000 }, async () => {
    const src = await fs.readFile(path.join(assets, "pluginmd.js"), "utf8");
    const browser = await launcher.launch();
    try {
      for (const [what, text] of Object.entries(cases)) {
        for (const literal of [false, true]) {
          // a page each: a held one is closed with its browser, not reused
          const page = await browser.newPage();
          await page.setContent("<!doctype html><body></body>");
          await page.addScriptTag({ content: `function el(t, c, x) { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.textContent = x; return e; } window.api = () => Promise.resolve();` });
          await page.addScriptTag({ content: src });
          const ran = page.evaluate(([t, l]) => {
            const at = performance.now();
            const root = window.pluginMarkdown(t, { literal: l });
            return { ms: performance.now() - at, kids: root.childNodes.length };
          }, [text, literal]);
          let timer;
          const out = await Promise.race([ran, new Promise((r) => { timer = setTimeout(() => r(null), BAR * 5); })]);
          clearTimeout(timer);
          assert.ok(out, `${what}${literal ? " (literal)" : ""} still running after ${BAR * 5}ms`);
          assert.ok(out.ms < BAR, `${what}${literal ? " (literal)" : ""} took ${out.ms.toFixed(0)}ms`);
          ran.catch(() => {});
          await page.close();
        }
      }
      // still drawn as markdown under the bounds
      const page = await browser.newPage();
      await page.setContent("<!doctype html><body></body>");
      await page.addScriptTag({ content: `function el(t, c, x) { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.textContent = x; return e; } window.api = () => Promise.resolve();` });
      await page.addScriptTag({ content: src });
      const html = await page.evaluate(() => [
        window.pluginMarkdown("# A ##\n**b** [c](https://d) <!-- e --> f").innerHTML,
        window.pluginMarkdown("<script>x</script>g<style>y</STYLE>h").innerHTML,
        window.pluginMarkdown("|a|\n  |---|\n|1|").innerHTML,
        window.pluginMarkdown("keep <Button> as written", { literal: true }).innerHTML,
        window.pluginMarkdown("İİ<script>x</script>yz").innerHTML,
        window.pluginMarkdown("$5 and $10, US$20, and $ 3 $.").innerHTML,
        window.pluginMarkdown("`$x$` and \\$y$ and $z$").innerHTML,
        window.pluginMarkdown("**a $x^*$ b** $$y$$").innerHTML,
        window.pluginMarkdown("$$\na < b\n$$").innerHTML,
        window.pluginMarkdown("$HOME/$USER costs $x$", { literal: true }).innerHTML,
        // #10223: comments, scripts, styles, and badges inside fenced code blocks stay verbatim
        window.pluginMarkdown("```html\n<!doctype html>\n<!-- bridge script -->\n<style>body { color: red; }</style>\n<script src=\"_magpie/bridge.js\"></script>\n[![badge](https://img.example/a.svg)](https://example.com)\n```").querySelector("pre code")?.textContent,
        window.pluginMarkdown("~~~html\n<script>1</script>\n~~~").querySelector("pre code")?.textContent,
        window.pluginMarkdown("````markdown\n```html\n<script>nested()</script>\n```\n````").querySelector("pre code")?.textContent,
        window.pluginMarkdown("<!--\n```html\n-->\n<script>gone()</script>kept").innerHTML,
      ]);
      assert.equal(html[0], '<h3 data-slug="a">A</h3><p><strong>b</strong> <a href="https://d">c</a>  f</p>');
      assert.equal(html[1], "<p>gh</p>");
      assert.match(html[2], /<table><tr><th>a<\/th><\/tr><tr><td>1<\/td><\/tr><\/table>/);
      assert.equal(html[3], "<p>keep &lt;Button&gt; as written</p>");
      // a letter whose lower case is longer doesn't move what is cut
      assert.equal(html[4], "<p>İİyz</p>");
      // math: a price is words, code is code, "\\$" a dollar; a piece
      // keeps its TeX (as text, so never markup) until mdmath.js draws it;
      // literal text has none
      assert.equal(html[5], "<p>$5 and $10, US$20, and $ 3 $.</p>");
      assert.equal(html[6], '<p><code>$x$</code> and $y$ and <span class="pm-math" data-tex="z" data-src="$z$">$z$</span></p>');
      assert.equal(html[7], '<p><strong>a <span class="pm-math" data-tex="x^*" data-src="$x^*$">$x^*$</span> b</strong> <span class="pm-math display" data-tex="y" data-src="$$y$$">$$y$$</span></p>');
      assert.equal(html[8], '<span class="pm-math display" data-tex="\na &lt; b\n" data-src="$$\na &lt; b\n$$">$$\na &lt; b\n$$</span>');
      assert.equal(html[9], "<p>$HOME/$USER costs $x$</p>");
      assert.equal(html[10], '<!doctype html>\n<!-- bridge script -->\n<style>body { color: red; }</style>\n<script src="_magpie/bridge.js"></script>\n[![badge](https://img.example/a.svg)](https://example.com)');
      assert.equal(html[11], "<script>1</script>");
      assert.equal(html[12], "```html\n<script>nested()</script>\n```");
      assert.equal(html[13], "<p>kept</p>");
    } finally {
      await browser.close();
    }
  });
}
