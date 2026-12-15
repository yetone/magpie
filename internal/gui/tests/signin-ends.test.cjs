// Run with Node's test runner and Playwright on the module path; see README.md.
// DIYgod on X: two idle Claude accounts on a remote magpie ended at their
// sign-in's 30 days with nothing said. A Claude sign-in's end is fixed when
// it is made, and no refresh moves it, so magpie says it: within a week of
// it the account's row on Providers reads "Sign-in ends in 5 days" under
// its name (登录将在 5 天后失效), past it "Sign-in ran out", the whole
// date in its tooltip; an account the API gives no signInEnds, or one
// signed out already (its row says Sign in again), says nothing. A Remote
// magpie's account says it on its Usage card, from the cards that magpie
// told (signInEnds), and the menu bar panel's card in its tooltip. In
// every language, Chromium and WebKit, wide and narrow, the words are
// whole and inside their row or card.
// No backend; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const soon = (h) => new Date(Date.now() + h * 3600e3).toISOString();
const ends = soon(4.5 * 24), ended = soon(-2);
const claude = () => ({
  id: "claude", name: "Claude", icon: "claudecode-color", models: [], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "claude", agentName: "Claude Code", user: "soon@example.com", plan: "max",
    logins: [
      { user: "soon@example.com", plan: "max", active: true, on: true, signInEnds: ends },
      { user: "ended@example.com", plan: "max", on: true, signInEnds: ended },
      { user: "far@example.com", plan: "max", on: true },
      { user: "out@example.com", plan: "max", on: true, lapsed: "Signed out", signInEnds: ended },
    ],
  },
});
const win = () => [{ name: "5 hours", used: 10, resetsAt: soon(2) }, { name: "7 days", used: 30, resetsAt: soon(50) }];
const usage = Object.fromEntries(["soon", "ended", "far"].map((u) => [u + "@example.com", { plan: "max", windows: win() }]));
const quotas = [
  { provider: "mini/claude", name: "Claude Code · mini", icon: "claude-color", from: "mini", plan: "max", user: "remote@example.com", signInEnds: ends, windows: win() },
  { provider: "mini/claude", name: "Claude Code · mini", icon: "claude-color", from: "mini", plan: "max", user: "calm@example.com", windows: win() },
];
const serve = (lang, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"dark",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
  if (url.pathname === "/api/providers") return json({ providers: [claude()], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "claude" ? usage : {});
  if (url.pathname === "/api/usage/quotas") return json(quotas);
  if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 0, totals: {}, routes: [] });
  if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

const want = {
  en: ["Sign-in ends in 5 days", "Sign-in ran out"],
  zh: ["登录将在 5 天后失效", "登录已失效"],
  "zh-TW": ["登入將在 5 天後失效", "登入已失效"],
  ja: ["サインインはあと 5 日で切れます", "サインインの期限切れ"],
  de: ["Anmeldung endet in 5 Tagen", "Anmeldung abgelaufen"],
};
// whole, seen, inside the box it belongs to, and the page not scrolling sideways
const fits = (e, box) => {
  const b = e.getBoundingClientRect(), r = e.closest(box).getBoundingClientRect();
  return { cut: e.scrollWidth - e.clientWidth, w: b.width, inside: b.left >= r.left - 1 && b.right <= r.right + 1, vis: getComputedStyle(e).visibility,
    wide: document.documentElement.scrollWidth - document.documentElement.clientWidth };
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(want);
for (const engine of engines) {
  test(engine + ": a Claude account's row says when its sign-in ends, within a week of it", async (t) => {
    const browser = await (engine === "webkit" ? webkit : chromium).launch();
    t.after(() => browser.close());
    for (const [web, width] of [[false, 1000], [false, 560], [true, 390]]) for (const lang of langs) {
      const at = `${lang} ${web ? "web " : ""}${width}`;
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve(lang, web));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Claude" }).first().click();
      const row = (who) => page.locator(`.editor .accts .acc[data-account-id="${who}@example.com"]`);
      await row("far").locator(".aq .aq-w").first().waitFor();
      const s = row("soon").locator(".aq .signin-ends");
      assert.equal(await s.textContent(), want[lang][0], `${at}: in 5 days`);
      assert.equal(await s.getAttribute("title"), await page.evaluate((x) => new Date(x).toLocaleString(intlLang()), ends), `${at}: the whole date in its tooltip`);
      assert.equal(await row("ended").locator(".aq .signin-ends").textContent(), want[lang][1], `${at}: past`);
      assert.equal(await row("far").locator(".signin-ends").count(), 0, `${at}: none given, none said`);
      assert.equal(await row("out").locator(".signin-ends").count(), 0, `${at}: signed out says Sign in again only`);
      const m = await s.evaluate(fits, ".acc");
      assert.ok(m.w > 0 && m.cut <= 0 && m.vis === "visible", `${at}: shown whole (${m.cut}px cut)`);
      assert.ok(m.inside, `${at}: inside its row`);
      const wide = await page.evaluate(() => { const b = document.querySelector(".modal .ebody"); return b.scrollWidth - b.clientWidth; });
      assert.ok(wide <= 0, `${at}: the sheet doesn't scroll sideways (${wide}px)`);

      // the menu bar panel's card says it in its tooltip
      const tip = await page.evaluate((q) => panelQuotaCard(q).title, quotas[0]);
      assert.ok(tip.includes(want[lang][0]), `${at}: panel tooltip ${tip}`);
      assert.ok(!(await page.evaluate((q) => panelQuotaCard(q).title, quotas[1])).includes(want[lang][0]), `${at}: a calm card's tooltip`);

      // a Remote magpie's account, on the Usage page
      await page.goto("http://magpie.test/?view=usage");
      const card = (who) => page.locator(".subscription-account", { hasText: who + "@example.com" });
      await card("calm").waitFor();
      const r = card("remote").locator(".signin-ends");
      assert.equal(await r.textContent(), want[lang][0], `${at}: the remote's account on Usage`);
      assert.equal(await card("calm").locator(".signin-ends").count(), 0, `${at}: a remote account not ending says nothing`);
      const u = await r.evaluate(fits, ".subscription-card");
      assert.ok(u.w > 0 && u.cut <= 0 && u.vis === "visible", `${at}: shown whole on Usage (${u.cut}px cut)`);
      assert.ok(u.inside, `${at}: inside its card`);
      assert.ok(u.wide <= 0, `${at}: Usage doesn't scroll sideways (${u.wide}px)`);
      await context.close();
    }
  });
}
