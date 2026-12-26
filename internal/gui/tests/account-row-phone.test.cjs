// ErEbus on Discord: a ChatGPT account's row on a phone, with caps by window, a
// tick for Pi, ⋯ and Make first on one line, left its name four letters and its
// plan a "C…", and ran the last button past the row. There the line is two: who
// it is, the plan and the refresh, then its controls.
const assert = require("node:assert/strict");
const test = require("node:test");
const fs = require("node:fs/promises"), path = require("node:path");
const { chromium, webkit } = require("playwright");
const assets = path.resolve(__dirname, "../assets");
const users = ["ferdinand.long@example.com", "sales@example.ai", "shiro@example.com", "work@example.ai", "five@example.ai"];
const at = (ms) => new Date(Date.now() + ms).toISOString();
const quotas = Object.fromEntries(users.map((user, i) => [user, { provider: "chatgpt", name: "ChatGPT", user, until: at(864e5 * 25), windows: [
  { name: "5 hours", capId: "5h", used: [0, 40, 0, 100, 12][i], resetsAt: at(36e5 * 4) },
  { name: "7 days", capId: "7d", used: [14, 60, 30, 100, 5][i], resetsAt: at(864e5 * 7) }] }]));
const caps = Object.fromEntries(users.map((u) => [u, { "5h": 90, "7d": 95 }]));
const serve = (lang) => async (route) => {
  const url = new URL(route.request().url()), json = (d) => route.fulfill({ json: d });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [{ id: "pi", name: "Pi", icon: "pi", fields: [], models: [] }], profiles: [], settings: { lang, theme: "dark" } });
  if (url.pathname === "/api/providers") return json({ providers: [{ id: "chatgpt", name: "ChatGPT", icon: "codex-color", host: "chatgpt.com", models: [], agents: [], fallback: [], headers: {}, keyList: [], accountWindowCaps: caps,
    account: { agent: "codex", agentName: "Codex", user: users[0], plan: "plus", logins: users.map((user, i) => ({ user, plan: ["plus", "pro", "team", "plus", "plus"][i], active: i === 0, on: true, pi: i === 4 })) } }], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/login/usage") return json(quotas);
  if (url.pathname === "/api/usage/quotas") return json(Object.values(quotas));
  if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/plugin-panels") return json({ panels: [] });
  if (url.pathname === "/api/plugin-pages") return json({ pages: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};
// each control of a row: where it is in it, and whether its words are cut
const lines = () => [...document.querySelectorAll(".editor .acc.with-aq")].map((row) => {
  const R = row.getBoundingClientRect(), line = row.querySelector(".acc-line");
  const who = line.querySelector(".acct-who"), name = who.querySelector(".n") || who;
  const kids = [...line.children].filter((c) => c.offsetWidth && !c.matches(".grow, .tick:first-child"));
  const box = (c) => c.getBoundingClientRect(), mid = (c) => box(c).top + box(c).height / 2;
  return {
    who: name.textContent, name: Math.round(who.getBoundingClientRect().width), whole: name.scrollWidth <= name.clientWidth + 1,
    out: kids.filter((c) => box(c).right > R.right + .5 || box(c).left < R.left).map((c) => c.className),
    cut: kids.filter((c) => c !== who && c.clientWidth && c.scrollWidth > c.clientWidth + 1).map((c) => c.className),
    rows: new Set(kids.map((c) => Math.round(mid(c) / 8))).size,
    plan: Math.abs(mid(line.querySelector(".plan")) - mid(who)) < 3,
    ends: Math.round(R.right - Math.max(...kids.slice(-1).map((c) => box(c).right))),
    order: kids.every((c, i) => !i || mid(c) > mid(kids[i - 1]) + 4 || box(c).left >= box(kids[i - 1]).left),
  };
});

for (const [name, engine] of [["chromium", chromium], ["webkit", webkit]]) test(`an account's row fits a phone (${name})`, async () => {
  const browser = await (name === "chromium" ? engine.launch({ channel: "chromium" }) : engine.launch());
  try {
    await Promise.all(["en", "zh", "zh-TW", "ja", "de", "ko"].map(async (lang) => {
      const page = await browser.newPage({ viewport: { width: 390, height: 1000 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(20000); page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "ChatGPT" }).first().click();
      await page.waitForFunction(() => document.querySelectorAll(".editor .acc.with-aq .aq-w").length === 10);
      for (const width of [360, 390, 430, 600]) {
        await page.setViewportSize({ width, height: 1000 });
        const at = `${lang} ${width}px`, rows = await page.evaluate(lines);
        assert.equal(rows.length, users.length);
        for (const r of rows) {
          assert.deepEqual(r.out, [], `${at}: ${r.who}: nothing runs past the row`);
          assert.deepEqual(r.cut, [], `${at}: ${r.who}: no plan or button is cut`);
          assert.ok(r.whole || r.name >= 140, `${at}: ${r.who}: its name can be read (${r.name}px)`);
          assert.ok(r.plan, `${at}: ${r.who}: the plan is beside the name`);
          assert.ok(r.order, `${at}: ${r.who}: what is drawn follows what is tabbed`);
          assert.ok(r.ends <= 12, `${at}: ${r.who}: its last control ends the row (${r.ends}px)`);
        }
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${at}: the page doesn't scroll sideways`);
      }
      await page.close();
    }));
    // a wide window keeps the one line
    const page = await browser.newPage({ viewport: { width: 1200, height: 900 }, reducedMotion: "reduce" });
    page.setDefaultTimeout(20000); page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", serve("en"));
    await page.goto("http://magpie.test/?view=providers");
    await page.locator(".row.provider", { hasText: "ChatGPT" }).first().click();
    await page.waitForFunction(() => document.querySelectorAll(".editor .acc.with-aq .aq-w").length === 10);
    assert.deepEqual([...new Set((await page.evaluate(lines)).map((r) => r.rows))], [1]);
  } finally { await browser.close(); }
});
