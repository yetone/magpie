// Run with Node's test runner and Playwright on the module path; see README.md.
// An open provider editor takes its accounts' readings without the page
// and the editor being drawn again (#5310). The readings load after the
// editor opens. When they came in, the whole Providers page was drawn
// again, every row and the editor, and with 600 accounts that was a second
// full draw of the editor in WebKit. Only the accounts list is drawn again
// now. This holds that the page's row and the editor's head are the same
// nodes after the readings come in, that every account shows its readings,
// that the focus stays on the same control of the same account, and that
// the list's inputs are labelled and described as a full draw labels them;
// in both engines and every language.
//
// The accounts of a subscription are read one after another, so the list is
// answered in parts (X-Magpie-Reading): the one in use has its new number at
// once, one read before its last number, and one never read keeps its
// placeholder, not "No allowance reported", till its number comes. Only one
// whose read failed says so (asOf). The asks stop once all are in.
//
// The loading bird on those placeholders is one bird, from the first to the
// last: a redraw keeps the bars of the accounts still to come, so it goes on
// from bar to bar, never landing on an account that is in, and none of the
// numbers waits for it to land.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const at = (ms) => new Date(Date.now() + ms).toISOString();
const N = 12;

function serve(lang, readings, parts, n = N) {
  const settings = { lang, theme: "light", currency: "usd" };
  const users = Array.from({ length: n }, (_, i) => `user${i}@example.com`);
  const quotas = users.map((user, i) => ({ provider: "claude", name: "Claude", user, windows: [
    { name: "5 hours", used: (i * 7) % 100, resetsAt: at(36e5 * ((i % 5) + 1)) },
    { name: "7 days", used: (i * 13) % 100, resetsAt: at(864e5 * ((i % 7) + 1)) },
  ] }));
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, headers) => r.fulfill({ json: data, headers });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [{
      id: "claude", name: "Claude", icon: "claudecode-color", models: [], agents: [], fallback: [], headers: {}, keyList: [],
      account: { agent: "claude", agentName: "Claude Code", user: users[0], plan: "max",
        logins: users.map((user, i) => ({ user, plan: "max", active: i === 0, on: i < 4 })) },
    }], presets: [], excluded: [], gateway: { running: true, window: true } });
    // held until the test lets the readings in
    if (url.pathname === "/api/login/usage" && parts) { const [data, more] = await parts(quotas); return json(data, more ? { "X-Magpie-Reading": "1" } : {}); }
    if (url.pathname === "/api/login/usage") { await readings; return json(Object.fromEntries(quotas.map((q) => [q.user, q]))); }
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ days: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404, body: "" }); }
  };
}

// how the accounts list's inputs are named and described, ids aside
const labels = () => {
  const list = document.querySelector(".editor .accts"), l = list.parentElement.previousElementSibling;
  const inputs = [...list.querySelectorAll("input, select, textarea")];
  const hint = list.parentElement.querySelector(":scope > .hint:last-child");
  return {
    inputs: inputs.map((i) => [i.type, !!i.id, i.getAttribute("aria-label"), !!hint && (i.getAttribute("aria-describedby") || "").split(" ").includes(hint.id)]),
    for: inputs.length ? l.htmlFor === inputs[0].id : l.htmlFor === "",
  };
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the readings fill an open editor's accounts in, not the page drawn again`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 900, height: 800 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(30000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      let let_in;
      const readings = new Promise((r) => (let_in = r));
      await page.route("**/*", serve(lang, readings));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Claude" }).first().click();
      await page.locator(".editor .accts .acc").nth(N - 1).waitFor();
      assert.equal(await page.locator(".editor .accts .aq-w").count(), 0, "no readings before they are let in");
      // the third account's tick holds the focus
      await page.evaluate(() => {
        window.__before = { row: document.querySelector(".row.provider"), head: document.querySelector(".editor .ehead") };
        document.querySelectorAll(".editor .accts .acc")[2].querySelector("button").focus();
      });
      let_in();
      await page.waitForFunction((n) => document.querySelectorAll(".editor .accts .acc .aq-w").length >= n * 2, N);
      const seen = await page.evaluate((labels) => {
        const b = window.__before, f = document.activeElement, acc = f.closest(".editor .accts .acc");
        return {
          row: b.row === document.querySelector(".row.provider") && b.row.isConnected,
          head: b.head === document.querySelector(".editor .ehead") && b.head.isConnected,
          focus: acc && [acc.dataset.accountId, acc.querySelector("button") === f],
          labels: eval(`(${labels})`)(),
        };
      }, labels.toString());
      assert.equal(seen.row, true, "the provider's row is the one drawn before");
      assert.equal(seen.head, true, "the editor's head is the one drawn before");
      assert.deepEqual(seen.focus, ["user2@example.com", true]);
      // a full draw names the list's inputs the same way
      const full = await page.evaluate((labels) => { renderProviders(true); return eval(`(${labels})`)(); }, labels.toString());
      assert.deepEqual(seen.labels, full);
      assert.equal(full.for, true);
      await context.close();
      assert.deepEqual(errors, []);
    });
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: accounts read one after another fill in as they are read`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width: 420, height: 800 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(30000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      // the first two answers: user0 read, user1 at its last number, user2
      // at its last number, its read failed, the others never read
      let asks = 0;
      const old = (q) => ({ ...q, windows: q.windows.map((w) => ({ ...w, used: 12 })), readAt: at(-9 * 6e4) });
      const broken = (q) => ({ ...old(q), readAt: undefined, asOf: at(-9 * 6e4), readError: "the usage read: HTTP 500" });
      const parts = (quotas) => ++asks > 2
        ? [Object.fromEntries(quotas.map((q, i) => [q.user, i === 2 ? broken(q) : q])), false]
        : [{ [quotas[0].user]: quotas[0], [quotas[1].user]: old(quotas[1]), [quotas[2].user]: broken(quotas[2]) }, true];
      await page.route("**/*", serve(lang, null, parts));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Claude" }).first().click();
      const rows = () => page.evaluate(() => [...document.querySelectorAll(".editor .accts .acc[data-account-id]")].map((a) => ({
        windows: [...a.querySelectorAll(".aq-w b")].map((b) => +b.textContent.match(/\d+/)[0]), // "88% left", "剩余 88%"
        turning: !!a.querySelector(".quota-refresh.reading"), waiting: a.querySelectorAll(".aq .skeleton").length > 0, failed: !!a.querySelector(".aq.stale .aq-asof"), none: !!a.querySelector(".aq-none")
      })));
      await page.waitForFunction(() => document.querySelector(".editor .accts .aq-w"));
      const part = await rows();
      assert.equal(part.length, N);
      assert.deepEqual([part[0].windows.length, part[0].waiting], [2, false], "the one in use is in");
      assert.deepEqual([part[1].windows.length, part[1].waiting], [2, false], "one read before shows its last number");
      assert.deepEqual([part[2].windows.length, part[2].waiting], [2, false], "one whose read failed shows its last number");
      for (const r of part.slice(3)) assert.deepEqual([r.windows.length, r.waiting, r.none], [0, true, false], "one never read is being read");
      const failed = part.map((_, i) => i === 2);
      assert.deepEqual(part.map((r) => r.failed), failed, "only the one whose read failed says so");
      assert.ok(part.every((r) => r.turning), "each row's refresh turns while accounts are read");
      await page.waitForFunction((n) => document.querySelectorAll(".editor .accts .acc .aq-w").length >= n * 2, N);
      const all = await rows();
      assert.notDeepEqual(all[1].windows, part[1].windows, "its new number");
      for (const r of all) assert.deepEqual([r.windows.length, r.waiting, r.none, r.turning], [2, false, false, false]);
      assert.deepEqual(all.map((r) => r.failed), failed);
      assert.equal(asks, 3);
      await page.waitForTimeout(2500); // past the next ask, had there been one
      assert.equal(asks, 3, "no ask once all are read");
      await context.close();
      assert.deepEqual(errors, []);
    });
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: accounts signed in anew half way are read once, not on beside the first read`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 980, height: 800 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(30000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    let asks = 0; // the first answer is in part, the next whole
    await page.route("**/*", serve("en", null, (quotas) => [Object.fromEntries((++asks > 1 ? quotas : quotas.slice(0, 1)).map((q) => [q.user, q])), asks < 2]));
    await page.goto("http://magpie.test/?view=providers");
    await page.locator(".row.provider", { hasText: "Claude" }).first().click();
    await page.waitForFunction(() => document.querySelector(".editor .accts .aq-w"));
    // as a sign-in does (what was read before has nothing on the new account)
    await page.evaluate(() => { delete loginUsage.claude; redrawAccounts("claude"); });
    await page.waitForFunction((n) => document.querySelectorAll(".editor .accts .acc .aq-w").length >= n * 2, N);
    await page.waitForTimeout(2500); // past the first read's next ask, had it gone on
    assert.equal(asks, 2);
    await context.close();
    assert.deepEqual(errors, []);
  });
}

// what the page's bird does: how many came, on how many bars it landed, and
// on what (a bar gone, its account in), the bars left as it went; the bars
// drawn anew for an account still to come; and how many landings an answer
// waited for before it showed. Each answer has one account more, the one
// whose bar the bird is on its way to, so that bar goes as it comes; the
// third's read failed
const watchBird = () => {
  const s = window.seen = { birds: 0, lands: 0, astray: 0, ahead: 0, left: [], anew: 0, waited: [], asks: 0 };
  const bars = () => new Map([...document.querySelectorAll(".editor .accts .acc")].filter((a) => a.querySelector(".aq > .skeleton")).map((a) => [a.dataset.accountId, a.querySelector(".aq")]));
  const animate = Element.prototype.animate, rect = Element.prototype.getBoundingClientRect, ask = window.fetch, inn = {};
  let kept = new Map(), answer = null, to = null, since = 0;
  // the bar measured last, with the bird there, is the one it goes to next
  Element.prototype.getBoundingClientRect = function () {
    if (this.matches(".skeleton") && document.querySelector(".sk-bird")) { to = this; since = performance.now(); }
    return rect.call(this);
  };
  Element.prototype.animate = function (...a) {
    if (this.matches(".skeleton")) {
      s.lands++;
      to = null;
      if (!this.isConnected) s.astray++;
    }
    return animate.apply(this, a);
  };
  const until = (ok) => new Promise((done) => { const look = () => ok() ? done() : requestAnimationFrame(look); look(); });
  window.fetch = async (...a) => {
    const r = await ask(...a);
    if (!String(a[0]).includes("login/usage")) return r;
    const all = await r.json(), n = ++s.asks, more = Object.keys(inn).length + 1 < Object.keys(all).length;
    // early in a hop; the last answer is held till the third landing, as any read is
    await until(() => to?.isConnected && performance.now() - since < 100 && (more || s.lands >= 3));
    const now = bars(), user = to.closest(".acc").dataset.accountId;
    for (const [user, q] of now) if (kept.has(user) && kept.get(user) !== q) s.anew++;
    kept = now;
    inn[user] = n === 3 ? { ...all[user], windows: [], error: "the usage read: HTTP 500" } : all[user];
    answer = { lands: s.lands, bars: now.size, to };
    return new Response(JSON.stringify(inn), { headers: { "Content-Type": "application/json", ...(more ? { "X-Magpie-Reading": "1" } : {}) } });
  };
  new MutationObserver((recs) => {
    for (const r of recs) {
      for (const n of r.addedNodes) if (n.classList?.contains("sk-bird")) s.birds++;
      for (const n of r.removedNodes) if (n.classList?.contains("sk-bird")) s.left.push(bars().size);
    }
    if (answer && bars().size < answer.bars) {
      s.waited.push(s.lands - answer.lands);
      if (to === answer.to) s.ahead++; // gone before the bird was there
      answer = null;
    }
  }).observe(document, { childList: true, subtree: true });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [980, 420]) {
    test(`${engine} ${width}: one loading bird stays on the accounts still to come, and holds no number back`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width, height: 860 } });
      const page = await context.newPage();
      page.setDefaultTimeout(30000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.addInitScript(watchBird);
      await page.route("**/*", serve("en", null, async (quotas) => [Object.fromEntries(quotas.map((q) => [q.user, q])), false], 5));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Claude" }).first().click();
      await page.waitForFunction(() => seen.birds && !document.querySelector(".editor .accts .skeleton") && !document.querySelector(".sk-bird"));
      const seen = await page.evaluate(() => window.seen);
      assert.equal(seen.asks, 5);
      assert.equal(await page.locator(".editor .accts .aq-w").count(), 8, "four accounts' numbers");
      assert.equal(await page.locator(".editor .accts .aq-none").count(), 1, "the failed one says so, with no placeholder left");
      assert.equal(seen.anew, 0, "an account still to come keeps its bars");
      assert.deepEqual([seen.birds, seen.left], [1, [0]], "one bird, gone with the last bar");
      assert.ok(seen.ahead, "an account came in as the bird was on its way to it");
      assert.equal(seen.astray, 0, "it lands on no account that is in");
      assert.ok(seen.waited.length === 5 && seen.waited.every((n) => n === 0), `each number shows as it is read: waited for ${seen.waited} landings`);
      await context.close();
      assert.deepEqual(errors, []);
    });
  }
}
