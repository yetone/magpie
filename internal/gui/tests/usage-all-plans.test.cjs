// Run with Node's test runner and Playwright on the module path; see README.md.
// HuanCheng Bai on Discord (screenshot): a Claude Code card of three
// accounts, a Max (5 hours 22% used, 7 days 3%, 7 days · Fable 0%) and two
// Pros (5 hours 100% and 100%, 7 days 73% and 59%). The strip over them
// read "全部 3 个账号 · 5 小时 · pro 已用 100% · 7 天 · pro 已用 66%": the
// Pros' means alone, as the Max was the only account on its plan, and it
// read as all three used up. Each plan of a window the strip shows is now
// in it, the Max's one account too, named with its plan and never added
// to the Pros' (a Max is 5x or 20x a Pro); each window's plans side by
// side, so the tray panel's three rows keep the Max's 5 hours. A window
// no two accounts of a plan have (the Max's Fable week) stays the
// account's own, below. The panel's cut keeps every plan's first row even
// when another plan's rows come first (a Codex Free account, which has a
// week and no 5 hours, beside two Plus). A routing group's line of the
// provider, one figure, says no share for accounts on several plans, as a
// fold's doesn't (foldQuota): two Pros' "5h used up" isn't the Max's.
// Chromium and WebKit; English and Chinese word for word, the other
// languages by their figures. MAGPIE_ASSETS=<dir> runs it against older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const H = 3600e3, D = 24 * H;
const claude = (user, plan, five, week, more = []) => ({ provider: "claude", name: "Claude Code", kind: "subscription", icon: "claudecode-color", plan, user, readAt: iso(now),
  windows: [{ name: "5 hours", used: five, resetsAt: iso(now + 3 * H) }, { name: "7 days", used: week, resetsAt: iso(now + 4 * D) }, ...more] });
const codex = (user, plan, windows) => ({ provider: "codex", name: "Codex", kind: "subscription", icon: "openai", plan, user, readAt: iso(now), windows });
const quotas = () => [
  claude("max@example.com", "max", 22, 3, [{ name: "7 days · Fable", used: 0, resetsAt: iso(now + 4 * D) }]),
  claude("pro-1@example.com", "pro", 100, 73),
  claude("pro-2@example.com", "pro", 100, 59),
  // two Plus with three windows each, and a Free with its week alone
  ...["plus-1", "plus-2"].map((u, i) => codex(u + "@example.com", "plus", [
    { name: "5 hours", used: 40 + 20 * i, resetsAt: iso(now + 2 * H) },
    { name: "Code review", used: 10, resetsAt: iso(now + 5 * D) },
    { name: "7 days", used: 30 + 10 * i, resetsAt: iso(now + 5 * D) },
  ])),
  codex("free@example.com", "free", [{ name: "7 days", used: 12, resetsAt: iso(now + 6 * D) }]),
  // a provider whose accounts add up on any plan, for the routing line
  ...[100, 250].map((amount, i) => ({ provider: "workbuddy-ai", name: "WorkBuddy AI", kind: "subscription", icon: "generic", plan: "Pro", user: `wb-${i}@example.com`, readAt: iso(now),
    windows: [{ name: "Credits", amount, limit: 500, unit: "credits", used: (100 * amount) / 500, resetsAt: iso(now + 9 * D) }] })),
];
const CM = "claude/claude-fable-5", WM = "workbuddy-ai/glm-5";
const models = [{ id: CM, name: "Fable 5", providerName: "Claude Code", provider: "claude", icon: "claudecode-color" }, { id: WM, name: "GLM-5", providerName: "WorkBuddy AI", provider: "workbuddy-ai", icon: "generic" }];
const groups = () => ({ models, pools: [], deciders: [], found: true, groups: [
  { id: "mix", name: "Mix", members: [CM, WM], ready: true, memberInfo: [
    { id: CM, ready: true, provider: "claude", name: "Claude Code", icon: "claudecode-color", model: "claude-fable-5" },
    { id: WM, ready: true, provider: "workbuddy-ai", name: "WorkBuddy AI", icon: "generic", model: "glm-5" },
  ] },
] });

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
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: iso(Date.now()), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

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

// each row of a strip: its name and its figure
const rowsOf = (strip) => strip.locator(".quota-all-w").evaluateAll((ws) => ws.map((w) => [w.querySelector(".quota-all-name").textContent, w.querySelector(".quota-all-n").textContent]));
// what a strip's rows say, by plan and figure, whatever the language
const figures = (rows) => rows.map(([name, n]) => [name.split(" · ").pop(), Number(/([\d.]+)\s*%/.exec(n)?.[1])]);

const words = {
  en: {
    head: "All 3 accounts",
    usage: [["5 hours · max", "22% used"], ["5 hours · pro", "100% used"], ["7 days · max", "3% used"], ["7 days · pro", "66% used"]],
    codex: [["5 hours · plus", "50% used"], ["Code review · plus", "10% used"], ["7 days · plus", "35% used"], ["7 days · free", "12% used"]],
    alone: "One account's alone",
  },
  zh: {
    head: "全部 3 个账号",
    usage: [["5 小时 · max", "已用 22%"], ["5 小时 · pro", "已用 100%"], ["7 天 · max", "已用 3%"], ["7 天 · pro", "已用 66%"]],
  },
  "zh-TW": {}, ja: {}, de: {},
};
const usage = [["max", 22], ["pro", 100], ["max", 3], ["pro", 66]];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: a provider's accounts on several plans leave none of the plans out (HuanCheng Bai)`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());

      // the Usage page: every plan of each window, the Max's 5 hours beside the Pros'
      const { page, errors } = await open(browser, lang, "window", "http://magpie.test/?view=usage", 440, 900);
      const strip = page.locator('#subscriptionUsage > [data-key="claude"] .quota-all');
      await strip.waitFor();
      if (w.head) assert.equal(await strip.locator(".quota-all-head").textContent(), w.head);
      const rows = await rowsOf(strip);
      assert.deepEqual(figures(rows), usage, JSON.stringify(rows));
      if (w.usage) assert.deepEqual(rows, w.usage);
      // the Max's own Fable week is its card's, not the strip's
      assert.ok(!rows.some(([name]) => /Fable/.test(name)), JSON.stringify(rows));
      // the lone Max's row says it is one account's
      const tip = await strip.locator(".quota-all-w").nth(0).getAttribute("title");
      if (w.alone) assert.equal(tip.split("\n")[1], w.alone, tip);
      // each account still below
      assert.equal(await page.locator('#subscriptionUsage > [data-key="claude"] .subscription-account').count(), 3);
      const cx = await rowsOf(page.locator('#subscriptionUsage > [data-key="codex"] .quota-all'));
      assert.deepEqual(figures(cx).slice(2), [["plus", 35], ["free", 12]], JSON.stringify(cx));
      if (w.codex) assert.deepEqual(cx, w.codex);
      assert.deepEqual(errors, []);

      // a routing group's line: no one figure of shares for accounts on
      // two plans; the credits of a provider on one plan still drawn
      await page.goto("http://magpie.test/?view=groups");
      const row = page.locator('.rt-groups > .rt-group[data-id="mix"]');
      await row.locator('.rt-gquota[data-provider="workbuddy-ai"]').waitFor();
      assert.equal(await row.locator('.rt-gquota[data-provider="claude"]').count(), 0, await row.locator(".rt-gquota").allTextContents().then(String));
      assert.deepEqual(errors, []);

      // the tray panel, cut to three rows: the Max's 5 hours kept beside
      // the Pros', and the Free's week though the Plus rows come first
      const panel = await open(browser, lang, "panel", "http://magpie.test/?mode=panel", 360, 760);
      await panel.page.locator('#ptabs [data-ptab="usage"]').click();
      const group = (p) => panel.page.locator("#panelQuota .pq-group").filter({ has: panel.page.locator(`.pq-all[data-fold="${p}"]`) }).locator(".pq-all");
      await group("claude").waitFor();
      const pr = await rowsOf(group("claude"));
      assert.deepEqual(figures(pr), usage.slice(0, 3), JSON.stringify(pr));
      if (w.usage) assert.deepEqual(pr, w.usage.slice(0, 3));
      const pc = await rowsOf(group("codex"));
      assert.equal(pc.length, 3, JSON.stringify(pc));
      assert.deepEqual(figures(pc).at(-1), ["free", 12], JSON.stringify(pc));
      if (w.codex) assert.deepEqual(pc, [w.codex[0], w.codex[1], w.codex[3]]);
      assert.deepEqual(panel.errors, []);
    });
  }
}
