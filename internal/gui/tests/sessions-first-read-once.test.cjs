// Run with Node's test runner and Playwright on the module path; see README.md.
// yyhhyyyyyy on X: the Sessions page sat on its indexing show at 99 %,
// "8 / 8 files", and never drew. The page's open and the window's first
// refresh each began a first read: /api/sessions and its stats twice, and
// two watches of the indexing, beside the page's other calls. A browser
// sends six calls at a time to one address, so the watch's next look
// waited behind the long reads and the show kept its last figures. Here
// the first read is held, and asked for once while it is under way. And a
// first read that failed was never asked again, by the reload or the
// timer, so the page stayed on its skeleton: here the reload reads it.
// The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const today = new Date().toISOString().slice(0, 10);
const at = today + "T08:00:00Z";
const session = (agent, id, name) => ({ agent, id, name, title: name + " work", cwd: "/work", start: at, last: at, models: [], input: 10, output: 1, cost: 0, resume: "", path: "/test/" + id });

// fake answers the API; seen counts the reads, hold has /api/sessions wait
// for a held answer, and failing has it answer 500
function fake(lang, seen, opts) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/sessions/progress") {
      seen.progress++;
      return json(opts.done ? { indexing: false, files: 8, done: 8, bytes: 20 << 20, read: 20 << 20 } : { indexing: true, files: 8, done: 3, bytes: 20 << 20, read: 8 << 20 });
    }
    if (url.pathname === "/api/sessions") {
      seen.sessions++;
      if (opts.failing) return route.fulfill({ status: 500, contentType: "text/plain", body: "the session files couldn't be read" });
      const body = { sessions: [session("claude", "a", "Claude Code"), session("codex", "b", "Codex")], dirs: [] };
      if (opts.hold) return new Promise((resolve) => opts.held.push(() => resolve(json(body))));
      return json(body);
    }
    if (url.pathname === "/api/sessions/stats") {
      seen.stats++;
      return json({ from: today, to: today, days: [], agents: { claude: "Claude Code", codex: "Codex" } });
    }
    if (url.pathname === "/api/sessions/overview") return json({ count: 2, days: [], top: { tokens: [], cost: [], active: [] } });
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

// countFrames counts the frames the code in file asks for (asked), and how
// many the screen has drawn since the last one (quiet)
const countFrames = (file) => {
  const raf = window.requestAnimationFrame;
  window.asked = window.quiet = 0;
  window.requestAnimationFrame = (fn) => {
    if (new Error().stack.includes(file)) asked++, quiet = 0;
    return raf.call(window, fn);
  };
  const drawn = () => { quiet++; raf.call(window, drawn); };
  raf.call(window, drawn);
};

async function open(t, engine, lang, width, seen, opts) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 760 } });
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript(countFrames, "usage/page.js");
  await page.route("**/*", fake(lang, seen, opts));
  await page.addInitScript(() => { localStorage.setItem("magpie.usageTab", "sessions"); localStorage.setItem("magpie.sessRange", "today"); });
  await page.goto("http://magpie.test/?view=usage");
  return { page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the first read's dots are drawn only while they are in sight`, async (t) => {
    const seen = { sessions: 0, stats: 0, progress: 0 }, opts = { hold: true, held: [], failing: false };
    const { page, errors } = await open(t, engine, "en", 1100, seen, opts);
    await page.locator(".sess-indexing").waitFor();
    await page.waitForFunction(() => asked > 5);
    await page.evaluate(() => document.querySelector("button[data-view=providers]").click());
    await page.waitForFunction(() => quiet >= 60, null, { timeout: 10000 });
    assert.equal(await page.locator(".sess-indexing").count(), 1, "nothing was left to draw");
    const n = await page.evaluate(() => { document.querySelector("button[data-view=usage]").click(); return asked; });
    await page.waitForFunction((n) => asked > n + 5, n);
    for (const answer of opts.held.splice(0)) answer();
    assert.deepEqual(errors, []);
  });

  for (const [lang, width] of [["en", 1100], ["zh", 1100], ["zh-TW", 900], ["ja", 900], ["de", 420]]) {
    test(`${engine} ${lang} ${width}px: a first read under way is asked for once, and watched once`, async (t) => {
      const seen = { sessions: 0, stats: 0, progress: 0 }, opts = { hold: true, held: [], failing: false };
      const { page, errors } = await open(t, engine, lang, width, seen, opts);
      for (let i = 0; i < 200 && !opts.held.length; i++) await wait(20);
      assert.ok(opts.held.length >= 1, "the page asked for the sessions");
      // the window's first refresh has come and gone, and the watch has
      // looked a few times (every 350 ms)
      await page.locator(".sess-indexing").waitFor();
      await wait(1500);
      assert.equal(seen.sessions, 1, "the sessions were asked for again while the first read was under way");
      assert.equal(seen.stats, 1, "the stats were asked for again while the first read was under way");
      // one watch looks about every 350 ms: two looked twice as often
      const looks = seen.progress;
      await wait(1400);
      assert.ok(seen.progress - looks <= 5, `the indexing was watched more than once: ${seen.progress - looks} looks in 1.4 s`);
      // no bottom hairline/progress bar while indexing or once done
      const checkNoBottomBar = () => page.locator(".sess-indexing").evaluate((h) => {
        const r = h.getBoundingClientRect();
        const strips = [...h.querySelectorAll("*")].filter((e) => {
          const b = e.getBoundingClientRect();
          return b.width >= r.width * 0.5 && b.height > 0 && b.height <= 6 && Math.abs(b.bottom - r.bottom) <= 1.5;
        }).map((e) => e.className || e.tagName);
        return { bar: h.querySelectorAll(".si-bar").length, borderBottom: getComputedStyle(h).borderBottomWidth, strips };
      });
      assert.deepEqual(await checkNoBottomBar(), { bar: 0, borderBottom: "0px", strips: [] });
      opts.done = true;
      await page.locator(".sess-indexing.done").waitFor();
      assert.deepEqual(await checkNoBottomBar(), { bar: 0, borderBottom: "0px", strips: [] });
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.locator("#sessStats").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}.png`) });
      }
      for (const answer of opts.held.splice(0)) answer();
      await page.waitForFunction(() => document.querySelectorAll("#sessList .row.sess").length === 2);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}px: a first read that failed is read again by the reload`, async (t) => {
      const seen = { sessions: 0, stats: 0, progress: 0 }, opts = { hold: false, held: [], failing: true };
      const { page, errors } = await open(t, engine, lang, width, seen, opts);
      for (let i = 0; i < 200 && seen.sessions < 1; i++) await wait(20);
      await wait(800);
      assert.equal(await page.locator("#sessList .row.sess").count(), 0);
      opts.failing = false;
      await page.locator("#usageReload").click();
      await page.waitForFunction(() => document.querySelectorAll("#sessList .row.sess").length === 2);
      assert.deepEqual(errors, []);
    });
  }
}
