// Run with Node's test runner and Playwright on the module path; see README.md.
// What a provider's accounts lose within a week, together (煮酒 on Discord:
// 多账号汇总的总积分旁边，也显示即将过期的积分合计). Each CodeArts account's 总积分
// says when its soonest still-funded credit lapses (runsOutAt) and how much
// (runsOut). The "All N accounts" strip on the Usage page and in the tray
// panel adds up those within 7 days under the window's figure: one in two
// days and one in five are counted, one in nine days, one already past and
// one with nothing lapsing are not. The tooltip says when the first is and
// that each account tells only its soonest batch. A provider whose accounts
// lose nothing within the week says nothing of it. No account is named. At
// 440px and in the 360px panel nothing is cut. Every language; no backend,
// the API is faked here. SHOTS=<dir> keeps a screenshot of each place.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const day = 864e5;
const iso = (ms) => new Date(ms).toISOString();
// the plugin's 总积分 window (usageFromStatistics), with its 赠送积分包 bucket aside
const codearts = (user, used, lapse) => ({ provider: "codearts", name: "CodeArts", kind: "subscription", icon: "generic", plan: "专业版", user, readAt: iso(now),
  windows: [
    { name: "总积分", used: (100 * used) / 3000, display: `${used} / 3000`, amount: used, limit: 3000, unit: "credits", resetsAt: iso(now + 20 * day), ...lapse },
    { name: "赠送积分包", used: 0, display: "0 / 300", amount: 0, limit: 300, unit: "credits", aside: true },
  ] });
const firstAt = now + 2 * day;
const quotas = () => [
  codearts("ca-1@example.com", 1000, { runsOutAt: iso(firstAt), runsOut: 100.2 }),
  codearts("ca-2@example.com", 500, { runsOutAt: iso(now + 5 * day), runsOut: 132.2 }),
  codearts("ca-3@example.com", 200, { runsOutAt: iso(now + 9 * day), runsOut: 400 }), // past the week
  codearts("ca-4@example.com", 0, { runsOutAt: iso(now - 3600e3), runsOut: 30 }), // already lapsed
  codearts("ca-5@example.com", 2900, {}), // nothing lapses
  // a provider whose accounts lose nothing within the week
  ...["wb-1@example.com", "wb-2@example.com"].map((user, i) => ({ provider: "workbuddy-ai", name: "WorkBuddy AI", kind: "subscription", icon: "generic", plan: "Pro", user, readAt: iso(now),
    windows: [{ name: "Credits", amount: 100, limit: 500, unit: "credits", used: 20, resetsAt: iso(now + 9 * day), runsOutAt: iso(now + (10 + i) * day), runsOut: 50 }] })),
];

function serve(lang, tray) {
  const settings = { theme: "light", lang, tray, quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/usage/quotas") return json(quotas());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: iso(Date.now()), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const ONLY = "Each account says only its soonest batch; later ones within the week aren't counted, so at least this much expires";
const words = {
  en: { out: "232.4 credits expire within 7 days", only: ONLY },
  zh: { out: "232.4 积分 将在 7 天内过期", only: "每个账号只报告最早到期的一批，同一周内之后到期的不计入，所以至少会过期这么多" },
  "zh-TW": { out: "232.4 積分 將在 7 天內過期", only: "每個帳號只回報最早到期的一批，同一週內之後到期的不計入，所以至少會過期這麼多" },
  ja: { out: "232.4 クレジットは 7 日以内に失効", only: "各アカウントが伝えるのは最も早く失効する分だけで、その週のうちに後から失効する分は含まれないため、少なくともこれだけ失効します" },
  de: { out: "232.4 Credits verfallen innerhalb von 7 Tagen", only: "Jedes Konto meldet nur seinen frühesten Posten; spätere innerhalb der Woche sind nicht mitgezählt, also verfällt mindestens so viel" },
};

// nothing in the strip cut short or past its box, nor the page sideways
const fits = (page, sel) => page.evaluate((sel) => {
  const bad = [];
  if (document.documentElement.scrollWidth > innerWidth) bad.push("page scrolls sideways");
  for (const box of document.querySelectorAll(sel)) {
    const b = box.getBoundingClientRect();
    if (box.scrollWidth > box.clientWidth + 0.5) bad.push("strip spills");
    for (const e of box.querySelectorAll("*")) {
      const r = e.getBoundingClientRect();
      if (!r.width) continue;
      if (r.left < b.left - 0.5 || r.right > b.right + 0.5) bad.push(`${e.className || e.tagName} past the strip`);
    }
  }
  return bad;
}, sel);

const shot = async (page, name) => {
  if (!process.env.SHOTS) return;
  await fs.mkdir(process.env.SHOTS, { recursive: true });
  await page.screenshot({ path: path.join(process.env.SHOTS, name + ".png") });
};

async function open(browser, lang, tray, url, width, height) {
  const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, tray));
  await page.addInitScript(() => { try { if (!sessionStorage.getItem("set")) { localStorage.clear(); localStorage.setItem("magpie.quotaRange", "off"); sessionStorage.setItem("set", "1"); } } catch {} });
  await page.goto(url);
  return { page, errors };
}

// the 总积分 item of a strip: its expiring line, and its tooltip
async function check(page, strip, w) {
  await strip.waitFor();
  const item = strip.locator(".quota-all-w").filter({ hasText: "总积分" });
  assert.equal(await item.count(), 1);
  assert.ok((await item.locator(".quota-all-n").textContent()).includes("4,600 / 15,000"), "the five accounts' figure as before");
  const out = item.locator(".quota-all-out");
  assert.equal(await out.count(), 1, "what lapses within the week is said under the figure");
  assert.equal(await out.textContent(), w.out);
  const tip = await item.getAttribute("title");
  const first = await page.evaluate((at) => t("The first of them expires {when}", { when: resetClock(new Date(at)) }), firstAt);
  assert.ok(tip.includes(first), tip);
  assert.ok(tip.includes(w.only), tip);
  // the 赠送积分包 bucket, with nothing lapsing, says nothing of it
  assert.equal(await strip.locator(".quota-all-w").filter({ hasText: "赠送积分包" }).locator(".quota-all-out").count(), 0);
  // no account named in it
  assert.ok(!(await strip.textContent()).includes("@example.com"));
  assert.ok(!tip.includes("@example.com"));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: the accounts' credits expiring within 7 days, added up beside their total (煮酒)`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());

      // the Usage page
      const { page, errors } = await open(browser, lang, "window", "http://magpie.test/?view=usage", 440, 900);
      const strip = page.locator('#subscriptionUsage > [data-key="codearts"] .quota-all');
      await check(page, strip, w);
      if (lang !== "en") assert.notEqual(await page.evaluate((k) => t(k), ONLY), ONLY, "said in the page's language");
      // none within the week: nothing said
      await page.locator('#subscriptionUsage > [data-key="workbuddy-ai"] .quota-all').waitFor();
      assert.equal(await page.locator('#subscriptionUsage > [data-key="workbuddy-ai"] .quota-all-out').count(), 0);
      assert.deepEqual(await fits(page, ".quota-all"), []);
      await shot(page, `expiring-usage-${engine}-${lang}`);
      assert.deepEqual(errors, []);

      // the tray panel
      const panel = await open(browser, lang, "panel", "http://magpie.test/?mode=panel", 360, 760);
      await panel.page.locator('#ptabs [data-ptab="usage"]').click();
      const pq = panel.page.locator("#panelQuota .pq-group .pq-all").filter({ hasText: "总积分" });
      await check(panel.page, pq, w);
      assert.equal(await panel.page.locator("#panelQuota .pq-all .quota-all-out").count(), 1, "WorkBuddy AI's strip says nothing of it");
      assert.deepEqual(await fits(panel.page, ".pq-all"), []);
      await shot(panel.page, `expiring-panel-${engine}-${lang}`);
      assert.deepEqual(panel.errors, []);
    });
  }
}
