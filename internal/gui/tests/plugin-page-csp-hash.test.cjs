// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin page served to a browser comes as one document whose inline
// scripts are allowed by hash (pageinline.go). The hash is of the exact
// bytes between the tags, the newline before </script> included; a hash of
// the body alone blocks the script and leaves the page blank (zhangly1 on X).
// pluginpage_test.go checks the hashes Go sends against the bytes it serves;
// this checks the browsers agree, with no violation, and that a hash of the
// body without the newline would have been blocked.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const tok = "d".repeat(32);
const sha = (s) => `'sha256-${crypto.createHash("sha256").update(s).digest("base64")}'`;
const body = "window.ran = 1;";

function serve(hash, script = body) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname !== `/_magpie/plugin/${tok}/index.html`) return route.fulfill({ status: 404, body: "" });
    const doc = `<!doctype html><meta charset="utf-8"><script>${script}\n</script><p id=p>page</p>`;
    return route.fulfill({ headers: { "Content-Type": "text/html", "Content-Security-Policy": `sandbox allow-scripts; default-src 'none'; script-src ${hash}` }, body: doc });
  };
}

async function open(browser, hash, script) {
  const p = await browser.newPage();
  p.setDefaultNavigationTimeout(60000);
  await p.addInitScript(() => { window.violations = []; document.addEventListener("securitypolicyviolation", (e) => window.violations.push(e.violatedDirective)); });
  await p.route("**/*", serve(hash, script));
  await p.goto(`http://magpie.test/_magpie/plugin/${tok}/index.html`);
  return p;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a hash of the served bytes runs the page's script`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ok = await open(browser, sha(body + "\n"));
    assert.equal(await ok.evaluate(() => window.ran), 1);
    assert.deepEqual(await ok.evaluate(() => window.violations), []);
    // the old hash, of the body without the newline served after it
    const bad = await open(browser, sha(body));
    assert.equal(await bad.evaluate(() => window.ran), undefined);
  });

  // The parser turns CRLF and a lone CR into LF before CSP hashes the
  // text, so a hash of a Windows file's bytes blocked it (m0eaki on X, the
  // magpie-compress-core page and panel); pageinline.go writes the text in
  // with LF, and hashes that.
  test(`${engine}: a script saved with CRLF or a lone CR runs by the hash of its LF text`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const raw = "// view\r\nwindow.ran = 1;\r// lone CR\rwindow.ran2 = `a\r\nb`;\r\n";
    const lf = raw.replace(/\r\n?/g, "\n");
    // the old hash, of the bytes as the file had them
    const old = await open(browser, sha(raw + "\n"), raw);
    assert.equal(await old.evaluate(() => window.ran), undefined);
    // the bytes as the file had them, by the hash of the text parsed
    const parsed = await open(browser, sha(lf + "\n"), raw);
    assert.equal(await parsed.evaluate(() => window.ran), 1);
    // what magpie serves now: the LF text, by its hash
    const ok = await open(browser, sha(lf + "\n"), lf);
    assert.equal(await ok.evaluate(() => window.ran), 1);
    assert.equal(await ok.evaluate(() => window.ran2), "a\nb");
    assert.deepEqual(await ok.evaluate(() => window.violations), []);
  });
}
