// Run with Node's test runner and Playwright on the module path; see README.md.
// Norethcy on X: a first Sessions open on All took minutes, and the range
// picker at the top couldn't be switched until it was over. Here All's
// stats and overview never answer: a range picked while they are read
// takes at once, its own figures are drawn without waiting for All's, and
// All's reads are stopped, not left holding the browser's calls to magpie.
// The Overview's period picker is the same while its period loads. The
// API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const today = new Date().toISOString().slice(0, 10);
const at = today + "T08:00:00Z";
const session = (agent, id, name) => ({ agent, id, name, title: name + " work", cwd: "/work", start: at, last: at, models: [], input: 10, output: 1, cost: 0, resume: "", path: "/test/" + id });
const day = { date: today, usage: [{ agent: "claude", cwd: "/work", model: "m", input: 7000, output: 300, cost: 0, priced: false, messages: 3, sessions: 1 }], active: [] };

// fake answers the API. All's (days=0) stats and overview are held until
// the test ends, and so is the Overview's All; seen has every path asked,
// and gone the held ones the page stopped
function fake(lang, seen, gone) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    seen.push(url.pathname + url.search);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") return json({ indexing: false });
    const held = (url.pathname === "/api/sessions/stats" || url.pathname === "/api/sessions/overview") && url.searchParams.get("days") === "0" ||
      url.pathname === "/api/usage" && url.searchParams.get("period") === "all";
    if (held) {
      // answered never: the page's stop shows as the request failing
      req.response().catch(() => {}).finally(() => gone.push(url.pathname + url.search));
      return new Promise(() => {});
    }
    if (url.pathname === "/api/sessions") return json({ sessions: [session("claude", "a", "Claude Code")], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: today, to: today, days: [day], agents: { claude: "Claude Code" } });
    if (url.pathname === "/api/sessions/overview") return json({ count: 1, days: [{ date: today, sessions: 1 }], top: { tokens: [], cost: [], active: [] } });
    if (url.pathname === "/api/usage") return json({ period: url.searchParams.get("period"), calls: 3, errors: 0, input: 7000, output: 300, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const body = await fs.readFile(file).catch(() => null);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(file)];
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

const wait = (ms) => new Promise((r) => setTimeout(r, ms));

async function open(t, engine, lang, width, tab, seen, gone) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 760 } });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // a stopped read is no error the reader is told of
  page.on("console", (m) => { if (m.type() === "error" && !/abort|cancel/i.test(m.text())) errors.push(m.text()); });
  page.on("requestfailed", (r) => gone.push(new URL(r.url()).pathname + new URL(r.url()).search));
  await page.route("**/*", fake(lang, seen, gone));
  await page.addInitScript((tab) => {
    localStorage.setItem("magpie.usageTab", tab);
    localStorage.setItem("magpie.sessRange", "all");
    localStorage.setItem("magpie.usagePeriod", "all");
  }, tab);
  await page.goto("http://magpie.test/?view=usage");
  return { page, errors };
}

// pick clicks the strip's option, or on a phone the head's menu's. All's reads
// never answer, so on a picker held off while they are read the click
// never lands: the wait is long only to leave room for a loaded machine
async function pick(page, strip, index) {
  const menu = page.locator("#usageRangeMenu");
  if (await page.locator(strip).isVisible()) {
    const opt = page.locator(`${strip} > .opt`).nth(index);
    await opt.click({ timeout: 10000 });
    return;
  }
  await menu.click({ timeout: 10000 });
  await page.locator(".pm-item").nth(index).click({ timeout: 10000 });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width] of [["en", 1100], ["zh", 1100], ["zh-TW", 900], ["ja", 900], ["de", 420]]) {
    test(`${engine} ${lang} ${width}px: Sessions' range picked while All loads is drawn at once`, async (t) => {
      const seen = [], gone = [];
      const { page, errors } = await open(t, engine, lang, width, "sessions", seen, gone);
      await page.waitForFunction(() => document.querySelector("#sessRange .opt"));
      for (let i = 0; i < 500 && !seen.some((p) => p.startsWith("/api/sessions/stats?days=0")); i++) await wait(20);
      assert.ok(seen.some((p) => p.startsWith("/api/sessions/stats?days=0")), "All's stats were asked for");
      assert.ok(await page.locator("#view-usage.loading").count(), "All is loading");
      // 30 days, the third option, while All's reads are still under way
      await pick(page, "#sessRange", 2);
      await page.waitForFunction(() => !document.querySelector("#view-usage.loading") && document.querySelectorAll("#sessList .row.sess").length === 1, null, { timeout: 15000 });
      assert.equal(await page.locator("#sessRange > .opt.on").textContent(), await page.locator("#sessRange > .opt").nth(2).textContent());
      assert.ok(seen.some((p) => p.startsWith("/api/sessions/stats?days=30")), "30 days' stats were asked for");
      for (let i = 0; i < 500 && !(gone.some((p) => p.startsWith("/api/sessions/stats?days=0")) && gone.some((p) => p.startsWith("/api/sessions/overview?days=0"))); i++) await wait(20);
      assert.ok(gone.some((p) => p.startsWith("/api/sessions/stats?days=0")), "All's stats read was stopped: " + JSON.stringify(gone));
      assert.ok(gone.some((p) => p.startsWith("/api/sessions/overview?days=0")), "All's overview read was stopped: " + JSON.stringify(gone));
      // nothing said went wrong for the read stopped
      assert.equal(await page.locator("#status.err").count(), 0);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}px: the Overview's period picked while All loads is drawn at once`, async (t) => {
      const seen = [], gone = [];
      const { page, errors } = await open(t, engine, lang, width, "usage", seen, gone);
      await page.waitForFunction(() => document.querySelector("#period .opt"));
      for (let i = 0; i < 500 && !seen.some((p) => p.startsWith("/api/usage?period=all")); i++) await wait(20);
      assert.ok(seen.some((p) => p.startsWith("/api/usage?period=all")), "All's figures were asked for");
      assert.ok(await page.locator("#view-usage.loading").count(), "All is loading");
      await pick(page, "#period", 0);
      await page.waitForFunction(() => !document.querySelector("#view-usage.loading"), null, { timeout: 15000 });
      for (let i = 0; i < 500 && !gone.some((p) => p.startsWith("/api/usage?period=all")); i++) await wait(20);
      assert.ok(gone.some((p) => p.startsWith("/api/usage?period=all")), "All's read was stopped: " + JSON.stringify(gone));
      assert.equal(await page.locator("#status.err").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
