// Run with Node's test runner and Playwright on the module path; see README.md.
// What is dragged to reorder shows the grab and grabbing hands, except on
// Windows: there the webview draws them itself, small and white whatever
// pointer the user set, and Kevin8 lost the pointer on a light card while
// dragging a WorkBuddy account. On Windows a row to drag, and a row being
// dragged, show the user's own arrow; on the Mac and Linux, the system's
// hands. Every grab and grabbing cursor in the GUI's styles goes through
// the same two properties, so every list to sort follows.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const assets = path.resolve(__dirname, "../assets");

function fixture() {
  const base = { icon: "generic", chat: "https://example.invalid/v1", models: [], agents: [], fallback: [], headers: {}, key: { set: true, masked: "fixture" }, routing: "" };
  const logins = Array.from({ length: 4 }, (_, i) => ({ agent: "workbuddy", user: `account-${i + 1}@example.test`, plan: "Free plan", active: i === 0, on: true }));
  const providers = { providers: [
    { ...base, id: "workbuddy", name: "WorkBuddy", keyList: [], account: { agent: "workbuddy", agentName: "WorkBuddy", user: logins[0].user, logins } },
  ], presets: [], excluded: [], gateway: { running: false, window: true } };
  const state = { agents: [], profiles: [], settings: { lang: "en", theme: "light", guideHidden: true } };
  return async (route) => {
    const request = route.request(), url = new URL(request.url());
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs={lang:"en",theme:"light",web:true};' });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/login/usage") return json(Object.fromEntries(logins.map((l) => [l.user, { windows: [{ label: "Monthly", used: 10, limit: 500 }] }])));
    if (url.pathname.startsWith("/api/")) return json(request.method() === "POST" ? providers : {});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fsp.readFile(file), contentType });
  };
}

const rows = (page) => page.locator(".accts [data-account-id]");

// the platform as the webview reports it, which layout.js reads
const PLATFORMS = { windows: "Win32", mac: "MacIntel", linux: "Linux x86_64" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [os, platform] of Object.entries(PLATFORMS)) {
    test(`${engine} ${os}: dragging an account shows ${os === "windows" ? "the user's arrow" : "the system's hands"}`, { timeout: 90000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 1000, height: 850 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript((p) => Object.defineProperty(Navigator.prototype, "platform", { get: () => p, configurable: true }), platform);
      await page.route("**/*", fixture());
      await page.goto("http://magpie.test/?view=providers&edit=workbuddy");
      await rows(page).nth(1).waitFor({ timeout: 60000 });
      await page.waitForFunction(() => !loginUsage.workbuddy?.loading && loginUsage.workbuddy?.at);
      assert.equal(await page.evaluate(() => document.documentElement.classList.contains("win")), os === "windows");
      const [grab, grabbing] = os === "windows" ? ["default", "default"] : ["grab", "grabbing"];

      // the cursor of what is under the pointer, as the browser shows it
      const under = (x, y) => page.evaluate(([x, y]) => getComputedStyle(document.elementFromPoint(x, y)).cursor, [x, y]);
      const first = rows(page).first(), second = rows(page).nth(1);
      await first.scrollIntoViewIfNeeded();
      const at = await first.evaluate((r) => { const b = r.getBoundingClientRect(), g = r.querySelector(".grow").getBoundingClientRect(); return { x: g.width > 8 ? g.left + g.width / 2 : b.right - 5, y: b.top + b.height / 2 }; });
      const to = await second.evaluate((r) => r.getBoundingClientRect().bottom - 2);
      await page.mouse.move(at.x, at.y);
      assert.equal(await under(at.x, at.y), grab, "a row to drag");
      await page.mouse.down();
      await page.mouse.move(at.x, to, { steps: 12 });
      await page.locator(".accts.sorting > .acc.dragging").waitFor();
      // the row has followed the pointer (a frame later, on a busy machine)
      await page.waitForFunction(([x, y]) => document.elementFromPoint(x, y)?.closest(".dragging"), [at.x, to]);
      assert.equal(await under(at.x, to), grabbing, "the row being dragged, under the pointer");
      // the row's own words (its plan, where Kevin8's pointer was) too
      const words = await page.locator(".accts.sorting > .dragging").evaluate((r) => [...r.querySelectorAll("*")].filter((e) => !e.closest("button, a, input, .rename")).map((e) => getComputedStyle(e).cursor));
      assert.deepEqual([...new Set(words)], [grabbing], "everything in the dragged row but its buttons and its name, which is renamed by a click");
      await page.keyboard.press("Escape");
      await page.mouse.up();
      await page.waitForFunction(() => !document.querySelector(".accts.sorting"));

      // every other list to sort, held as sorting, shows the same: a
      // handle under an id (#agents) as much as a row
      const lists = await page.evaluate(() => {
        const out = [];
        const walk = (rules) => {
          for (const r of rules) {
            if (r.style && /grab/.test(r.style.cursor)) out.push({ sel: r.selectorText, cursor: r.style.cursor });
            if (r.cssRules) walk(r.cssRules);
          }
        };
        for (const sheet of document.styleSheets) {
          try { walk(sheet.cssRules); } catch { continue; }
        }
        return out;
      });
      assert(lists.length >= 10, `the GUI's styles name grab or grabbing ${lists.length} times`);
      for (const { sel, cursor } of lists) {
        assert.match(cursor, /^var\(--grab(bing)?\)$/, `${sel} goes through --grab or --grabbing`);
        const want = cursor === "var(--grabbing)" ? grabbing : grab;
        const got = await page.evaluate((c) => { const e = document.createElement("i"); e.style.cursor = c; document.body.appendChild(e); const v = getComputedStyle(e).cursor; e.remove(); return v; }, cursor);
        assert.equal(got, want, sel);
      }
      assert.deepEqual(errors, []);
    });
  }
}

// No style the GUI loads names a grab or grabbing cursor but through the
// two properties: a new list to sort follows Windows' arrow too.
test("every grab and grabbing cursor goes through --grab or --grabbing", () => {
  const found = [];
  const walk = (dir) => {
    for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
      const p = path.join(dir, e.name);
      if (e.isDirectory()) walk(p);
      else if (/\.(css|js|html)$/.test(e.name)) {
        fs.readFileSync(p, "utf8").split("\n").forEach((line, i) => {
          if (/cursor\s*[:=]\s*["'`]?\s*grab(bing)?\b/.test(line)) found.push(`${path.relative(assets, p)}:${i + 1}`);
        });
      }
    }
  };
  walk(assets);
  assert.deepEqual(found, []);
});
