// Run with Node's test runner. NODE_PATH must resolve Playwright. A page
// error no one listens for fails its test (page-unheard.cjs), in Chromium and
// WebKit: asked of a test file run by itself, since the point is that the
// runner calls it red. One that is listened for is the test's own to judge,
// and a read WebKit refuses as the page goes (page-going.cjs) is none.
const assert = require("node:assert/strict");
const { spawn } = require("node:child_process");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

const file = (engine, listen, act) => `
const { test } = require("node:test");
const { ${engine} } = require(${JSON.stringify(path.join(__dirname, "playwright.cjs"))});
test("the page", async (t) => {
  const browser = await ${engine}.launch();
  t.after(() => browser.close());
  const page = await browser.newPage();
  page.setDefaultNavigationTimeout(60000);
  await page.route("**/*", (r) => r.fulfill({ contentType: "text/html", body: "<title>page</title>" }));
  await page.goto("http://magpie.test/");
  ${listen}
  ${act}
  await page.evaluate(() => new Promise((done) => setTimeout(done, 300)));
});
`;
const boom = 'await page.evaluate(() => { setTimeout(() => { throw new Error("boom"); }); });';

async function run(t, engine, listen, act) {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), "page-unheard-"));
  t.after(() => fs.rm(dir, { recursive: true, force: true }));
  const at = path.join(dir, "one.test.cjs");
  await fs.writeFile(at, file(engine, listen, act));
  const env = { ...process.env };
  delete env.NODE_TEST_CONTEXT; // a runner of its own
  const child = spawn(process.execPath, ["--test", at], { env });
  t.after(() => child.kill("SIGKILL"));
  let out = "";
  for (const s of [child.stdout, child.stderr]) s.on("data", (d) => { out += d; });
  const code = await new Promise((done) => child.on("close", done));
  return { code, out };
}

for (const engine of ["chromium", "webkit"]) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  test(`${engine}: a page error no one listens for fails its test`, { timeout: 180000 }, async (t) => {
    const { code, out } = await run(t, engine, "", boom);
    assert.notEqual(code, 0, out);
    assert.match(out, /boom/);
    assert.match(out, /not ok \d+ - the page|✖ the page/);
  });
  for (const [who, listen] of [["the page", 'page.on("pageerror", () => {});'], ["its context", 'page.context().on("weberror", () => {});']]) {
    test(`${engine}: one listened for on ${who} is the test's own to judge`, { timeout: 180000 }, async (t) => {
      const { code, out } = await run(t, engine, listen, boom);
      assert.equal(code, 0, out);
    });
  }
  test(`${engine}: a read asked as the page goes fails nothing`, { timeout: 180000 }, async (t) => {
    const { code, out } = await run(t, engine, "", 'await page.evaluate(() => { addEventListener("pagehide", () => { fetch("/api/saved").catch(() => {}); }); }); await page.reload();');
    assert.equal(code, 0, out);
  });
  const other = (init, open) => `const context = await browser.newContext();
  ${init}
  const other = await context.newPage();
  ${open}
  await other.evaluate(() => new Promise((done) => setTimeout(done, 300)));`;
  // a context's init scripts run on the blank page it opens with too, where
  // Chromium's localStorage refuses them, before the test has the page
  test(`${engine}: an init script the blank page refuses fails nothing`, { timeout: 180000 }, async (t) => {
    const { code, out } = await run(t, engine, "", other('await context.addInitScript(() => { localStorage.setItem("a", "kept"); });', `
  await other.route("**/*", (r) => r.fulfill({ contentType: "text/html", body: "<title>page</title>" }));
  await other.goto("http://magpie.test/", { timeout: 60000 });
  if (await other.evaluate(() => localStorage.getItem("a")) !== "kept") throw new Error("the init script didn't run");`));
    assert.equal(code, 0, out);
  });
  test(`${engine}: what a test draws on its blank page can fail it`, { timeout: 180000 }, async (t) => {
    const { code, out } = await run(t, engine, "", other("", `await other.setContent("<script>setTimeout(() => { throw new Error('boom'); });</script>");`));
    assert.notEqual(code, 0, out);
    assert.match(out, /boom/);
  });
}
