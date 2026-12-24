// Run with Node's test runner. NODE_PATH must resolve Playwright. A plain
// "pageerror" listener, as most tests here have, in the browsers themselves:
// a read the page asks for as it goes isn't told (WebKit calls it a page
// error, #9680), and one that failed on a page that stays is, however like
// it the words are. The context's "weberror" hears both, so the case is
// known to have happened.
const assert = require("node:assert/strict");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const saved = 'fetch("/api/groups/saved?period=30d").catch(() => {})';
const asks = {
  "in pagehide": `addEventListener("pagehide", () => { ${saved}; });`,
  "in visibilitychange": `document.addEventListener("visibilitychange", () => { ${saved}; });`,
  "when the one before is cut off": `fetch("/api/held").catch(() => { ${saved}; });`,
};
const leaves = {
  reload: (page) => page.reload(),
  goto: (page) => page.goto("http://magpie.test/?again"),
  "a link": (page) => Promise.all([page.waitForURL("**/?link"), page.evaluate(() => { location.href = "/?link"; })]),
};
const opens = {
  "browser.newPage": async (browser) => { const page = await browser.newPage(); return [page.context(), page]; },
  "context.newPage": async (browser) => { const context = await browser.newContext(); return [context, await context.newPage()]; },
  popup: async (browser) => {
    const context = await browser.newContext(), from = await context.newPage();
    await routes(context);
    await from.goto("http://magpie.test/");
    const [page] = await Promise.all([context.waitForEvent("page"), from.evaluate(() => { open("/?popup"); })]);
    await page.waitForURL("**/?popup");
    return [context, page];
  },
};
async function routes(on, held = () => {}) {
  await on.route("**/*", (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/held") return held(); // never answered
    if (url.pathname === "/none") return route.fulfill({ status: 204 });
    if (url.pathname === "/download") return route.fulfill({ status: 200, contentType: "application/octet-stream", headers: { "content-disposition": "attachment; filename=a.bin" }, body: "a" });
    if (url.pathname === "/api/denied") return route.abort("accessdenied");
    if (url.pathname.startsWith("/api/")) return route.fulfill({ status: 200, contentType: "application/json", headers: { "access-control-allow-origin": "http://no.test" }, body: "{}" });
    return route.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html><title>page</title>" });
  });
}
async function until(page, ok, what) {
  for (const end = Date.now() + 20000; !ok(); await page.waitForTimeout(20)) if (Date.now() > end) throw new Error("not told: " + what());
}

for (const [engine, type] of Object.entries({ chromium, webkit })) {
  if (process.env.BROWSER && process.env.BROWSER !== engine) continue;
  const start = async (t, how) => {
    const browser = await type.launch({ headless: true });
    t.after(() => browser.close());
    const [context, page] = await opens[how](browser);
    page.setDefaultTimeout(20000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], all = [];
    page.on("pageerror", (e) => errors.push(e.message));
    context.on("weberror", (w) => all.push(w.error().message));
    return { page, errors, all };
  };

  for (const how of Object.keys(opens)) test(`${engine}, ${how}: a read asked as the page goes isn't an error of the page`, { timeout: 180000 }, async (t) => {
    const { page, errors, all } = await start(t, how);
    let held = 0;
    await routes(page, () => { held++; });
    for (const [when, ask] of Object.entries(asks)) for (const [by, leave] of Object.entries(leaves)) {
      await page.goto("http://magpie.test/");
      const before = held, heard = all.length;
      await page.evaluate((code) => { (0, eval)(code); }, ask);
      if (ask.includes("held")) await until(page, () => held > before, () => "the held read");
      await leave(page);
      await page.evaluate(() => 1);
      // the browser did say it, so there was something to leave out
      if (engine === "webkit") assert.equal(all.length, heard + 1, `${when}, ${by}: ${JSON.stringify(all)}`);
    }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a read that failed on a page that stays is told`, { timeout: 120000 }, async (t) => {
    const { page, errors } = await start(t, "context.newPage");
    await routes(page);
    const told = async (re, code) => {
      const n = errors.length;
      await page.evaluate((c) => { (0, eval)(c); }, code);
      await until(page, () => errors.slice(n).some((m) => re.test(m)), () => `${code}: ${JSON.stringify(errors.slice(n))}`);
    };
    await page.goto("http://magpie.test/");
    await told(/boom/, 'setTimeout(() => { throw new Error("boom"); })');
    await told(/boom/, 'Promise.reject(new Error("boom"))');
    if (engine === "webkit") {
      // the words of a read refused as the page goes, and the page caught it
      const denied = () => told(/magpie\.test\/api\/denied due to access control checks/, 'fetch("/api/denied").catch(() => {})');
      await denied();
      await told(/other\.test\/api\/x due to access control checks/, 'fetch("http://other.test/api/x").catch(() => {})');
      // it asks for its next document, and none comes: a 204, a download
      for (const next of ["/none", "/download"]) {
        const failed = page.waitForEvent("requestfailed", (r) => r.isNavigationRequest());
        await page.evaluate((url) => { location.href = url; }, next);
        await failed;
        await denied();
      }
    }
  });
}
