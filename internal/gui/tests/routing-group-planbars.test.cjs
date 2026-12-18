// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's plans as bars (chen2652 on Discord: with Show plans
// on, each provider's line listed every window's numbers, a wall of
// figures to add up by hand). Each provider among a group's members has
// one line: its name, a bar as long as what is left (empty when used
// up) and "left / total" for credits or a window's share left. The bar
// is the plan's longest window, so a 5-hour window gives way to the week,
// the words every window shortest first ("5h 10% · 7d 62% left", chen on
// Discord), and a window the plugin sets aside (WorkBuddy's plan credits
// beside its Total credits) is left out. A provider of one
// account has its line too. The bars stand in one column on every row of
// every card, whatever the names' widths, and the group's name reads
// stronger than its plan lines. With the plans hidden the page is as it
// is with no plans at all. Every language, light and dark, Chromium and
// WebKit, wide and a phone's width. ARTIFACT_DIR=<dir> keeps a screenshot
// of each, with the plans shown and hidden.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const names = { wb: "WorkBuddy AI", cx: "Codex", lp: "A provider with a much longer name" };
const models = ["wb/opus", "cx/opus", "lp/opus", "cx/x", "wb/x"].map((id) => ({ id, name: id.split("/")[1], providerName: names[id.split("/")[0]], icon: "generic" }));
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: names[id.split("/")[0]] }));
const groups = [
  { id: "opus", name: "Claude Opus 4.5", members: ["wb/opus", "cx/opus", "lp/opus"], auto: true, ready: true, memberInfo: info(["wb/opus", "cx/opus", "lp/opus"]) },
  { id: "mine", name: "Mine", members: ["cx/x", "wb/x"], ready: true, memberInfo: info(["cx/x", "wb/x"]) },
];
const at = (days) => new Date(Date.now() + days * 864e5).toISOString();
const card = (provider, user, windows) => ({ provider, name: names[provider], kind: "subscription", icon: "generic", plan: "Pro", user, readAt: new Date().toISOString(), windows });
const quotas = [
  // three WorkBuddy accounts read and one not: their Total credits add up
  // to 355 used of 1,500; the plan's own credits, set aside, are tighter
  // (half left) and must not be the figure
  ...[100, 250, 5].map((amount, i) => card("wb", `${i}@example.com`, [
    { name: "Credits", amount: 50, limit: 100, unit: "credits", aside: true, resetsAt: at(9) },
    { name: "Total credits", amount, limit: 500, unit: "credits", resetsAt: at(9) },
  ])),
  { provider: "wb", name: names.wb, kind: "subscription", icon: "generic", user: "3@example.com", error: "401 Unauthorized" },
  // one Codex account: the 5-hour window nearly spent, the week 62% left
  card("cx", "c@example.com", [
    { name: "5 hours", used: 90, resetsAt: at(0.1) },
    { name: "7 days", used: 38, resetsAt: at(4) },
  ]),
  // two accounts with every credit spent: an empty bar
  ...["1", "2"].map((u) => card("lp", `${u}@example.com`, [{ name: "Credits", amount: 500, limit: 500, unit: "credits", resetsAt: at(20) }])),
];
// [provider]: [what the line says, how much of the bar is filled]
const fill = { wb: 76, cx: 62, lp: 0 };
const words = {
  en: { wb: "1,145 / 1,500 credits left · 1 couldn't be read", cx: "5h 10% · 7d 62% left", lp: "0 / 1,000 credits left", hide: "Hide plans", accounts: "4 accounts" },
  zh: { wb: "剩余 1,145 / 1,500 积分 · 1 个读取失败", cx: "剩余 5h 10% · 7d 62%", lp: "剩余 0 / 1,000 积分", hide: "隐藏套餐", accounts: "4 个账号" },
  "zh-TW": { wb: "剩餘 1,145 / 1,500 積分 · 1 個讀取失敗", cx: "剩餘 5h 10% · 7d 62%", lp: "剩餘 0 / 1,000 積分", hide: "隱藏套餐", accounts: "4 個帳號" },
  ja: { wb: "残り 1,145 / 1,500 クレジット · 1 件は読み取れませんでした", cx: "残り 5h 10% · 7d 62%", lp: "残り 0 / 1,000 クレジット", hide: "プランを隠す", accounts: "4 個のアカウント" },
  de: { wb: "1,145 / 1,500 Credits übrig · 1 nicht lesbar", cx: "5h 10% · 7d 62% übrig", lp: "0 / 1,000 Credits übrig", hide: "Tarife ausblenden", accounts: "4 Konten" },
};

function serve(lang, theme, web, withQuotas) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/usage/quotas") return json(withQuotas ? quotas : []);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

// every card's height and its members' line, to tell a page with its plans
// hidden from one with none
const cardsAsDrawn = (page) => page.$$eval("#view-groups .rt-group", (cs) => cs.map((c) => ({
  id: c.dataset.id, h: Math.round(c.getBoundingClientRect().height * 2) / 2,
  mem: [...c.querySelectorAll(".main > .mem")].filter((m) => m.offsetParent).map((m) => m.textContent),
})));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const theme of ["light", "dark"]) {
      for (const { width, web } of [{ width: 1280, web: false }, { width: 420, web: true }]) {
        const w = words[lang];
        test(`${engine} ${lang} ${theme} ${width}px: a group's plans are one bar of what is left a provider, the bars in one column`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: theme });
          t.after(() => browser.close());
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const shot = async (name) => {
            if (!process.env.ARTIFACT_DIR) return;
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${theme}-${width}-${name}.png`) });
          };
          // the found group (opus) shown, not folded under the user's (group-pin-found.test.cjs)
          await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await page.route("**/*", serve(lang, theme, web, true));
          await page.goto("http://magpie.test/?view=groups");
          const view = page.locator("#view-groups");
          const lines = view.locator(".rt-group .rt-gquota");
          await lines.first().waitFor({ timeout: boot });
          await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length >= 5, null, { timeout: boot });

          // one line a provider: three under the first group, two under Mine
          const drawn = await page.$$eval("#view-groups .rt-group", (cs) => cs.map((c) => [c.dataset.id, [...c.querySelectorAll(".rt-gquota")].map((l) => l.dataset.provider)]));
          assert.deepEqual(Object.fromEntries(drawn), { opus: ["wb", "cx", "lp"], mine: ["cx", "wb"] });

          const got = await page.$$eval("#view-groups .rt-group .rt-gquota", (ls) => ls.map((l) => {
            const box = (e) => { const r = e.getBoundingClientRect(); return { x: r.left, r: r.right, w: r.width, y: r.top, b: r.bottom }; };
            const n = l.querySelector(".pv"), bar = l.querySelector(".rt-pbar"), i = bar?.querySelector("i"), fig = l.querySelector(".fig");
            return {
              p: l.dataset.provider, name: n?.textContent, fig: fig?.textContent, title: l.title,
              line: box(l), n: n && box(n), bar: bar && box(bar), i: i && box(i), f: fig && box(fig),
              over: l.scrollWidth - l.clientWidth,
            };
          }));
          for (const g of got) {
            assert.equal(g.name, names[g.p], `${g.p}: the provider's name`);
            assert.equal(g.fig, w[g.p], `${g.p}: what is left, said once`);
            assert.ok(g.bar && g.bar.w >= 60, `${g.p}: a bar long enough to read (${g.bar?.w}px)`);
            const filled = (100 * g.i.w) / g.bar.w;
            assert.ok(Math.abs(filled - fill[g.p]) <= 2, `${g.p}: the bar is ${fill[g.p]}% filled, as what is left (${filled.toFixed(1)}%)`);
            // name, bar, figure side by side (on a phone the bar under the
            // other two), none over another or out of the line
            const apart = (a, b) => a.r <= b.x + 0.5 || b.r <= a.x + 0.5 || a.b <= b.y + 0.5 || b.b <= a.y + 0.5;
            assert.ok(apart(g.n, g.bar) && apart(g.bar, g.f) && apart(g.n, g.f), `${g.p}: name, bar and figure apart`);
            if (!web) assert.ok(g.n.r <= g.bar.x + 0.5 && g.bar.r <= g.f.x + 0.5, `${g.p}: name, bar and figure in that order`);
            assert.ok(g.f.r <= g.line.r + 0.5 && g.n.x >= g.line.x - 0.5, `${g.p}: inside its line`);
            assert.ok(g.over <= 0, `${g.p}: nothing spills from the line (${g.over}px)`);
            assert.ok(g.bar.y >= g.line.y - 0.5 && g.bar.b <= g.line.b + 0.5, `${g.p}: the bar inside its line`);
          }
          // the plan's own credits (aside) and the 5-hour window are not the figure
          assert.ok(!got.some((g) => / 150 | 300 /.test(" " + g.fig + " ")), "WorkBuddy's plan credits are set aside");
          // every window and the accounts on hover
          const wbTip = got.find((g) => g.p === "wb").title;
          assert.ok(wbTip.includes(w.accounts) && wbTip.split("\n").length >= 4, wbTip);
          assert.ok(got.find((g) => g.p === "cx").title.split("\n").length >= 3, "Codex's two windows on hover");

          // one column for every bar on the page, of one width
          const xs = got.map((g) => g.bar.x), ws = got.map((g) => g.bar.w);
          assert.ok(Math.max(...xs) - Math.min(...xs) <= 0.5, `the bars start in one column (${xs.join(", ")})`);
          assert.ok(Math.max(...ws) - Math.min(...ws) <= 0.5, `the bars are one length (${ws.join(", ")})`);

          // the group's name reads stronger than its plans: heavier, larger,
          // and further from the card's ground than the names, figures and bars
          const look = await page.evaluate(() => {
            const rgb = (s) => {
              const m = s.match(/rgba?\(([^)]+)\)/) || s.match(/color\(srgb ([^)]+)\)/);
              const v = m[1].split(/[\s,/]+/).filter(Boolean).map(Number);
              return s.startsWith("color(") ? [v[0] * 255, v[1] * 255, v[2] * 255, v[3] ?? 1] : [v[0], v[1], v[2], v[3] ?? 1];
            };
            const ground = (e) => {
              for (; e; e = e.parentElement) { const c = rgb(getComputedStyle(e).backgroundColor); if (c[3] > 0.5) return c; }
              return [255, 255, 255, 1];
            };
            const lum = ([r, g, b]) => { const f = (c) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4); return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b); };
            const contrast = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
            const over = (c, a, bg) => [0, 1, 2].map((k) => bg[k] + (c[k] - bg[k]) * a);
            const card = document.querySelector('#view-groups .rt-group[data-id="opus"]');
            const b = card.querySelector(".nm b"), line = card.querySelector(".rt-gquota"), i = line.querySelector(".rt-pbar i");
            const bg = ground(card);
            const st = (e) => getComputedStyle(e);
            const fillC = rgb(st(i).backgroundColor);
            return {
              name: contrast(rgb(st(b).color), bg), pv: contrast(rgb(st(line.querySelector(".pv")).color), bg),
              fig: contrast(rgb(st(line.querySelector(".fig")).color), bg),
              bar: contrast(over(fillC, fillC[3] * Number(st(i).opacity), bg), bg),
              weight: [Number(st(b).fontWeight), Number(st(line).fontWeight)], size: [parseFloat(st(b).fontSize), parseFloat(st(line).fontSize)],
            };
          });
          assert.ok(look.weight[0] >= 600 && look.weight[0] > look.weight[1], `the group's name heavier (${look.weight})`);
          assert.ok(look.size[0] > look.size[1], `the group's name larger (${look.size})`);
          for (const k of ["pv", "fig", "bar"]) assert.ok(look.name > look[k], `the group's name stronger than its plans' ${k} (${look.name.toFixed(2)} > ${look[k].toFixed(2)})`);

          // no sideways scroll anywhere
          const pageOver = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(pageOver <= 0, `no sideways scroll (${pageOver}px)`);
          await lines.first().evaluate((e) => e.scrollIntoView({ block: "center" }));
          await shot("plans-shown");

          // hidden: each card as it is with no plans at all
          await view.locator(".rt-gplans").click({ timeout: boot }); // a loaded WebKit clicks past 5s (#9917)
          assert.notEqual((await view.locator(".rt-gplans").textContent()).trim(), w.hide, "the button says Show plans");
          for (const l of await lines.all()) assert.equal(await l.isVisible(), false);
          const hidden = await cardsAsDrawn(page);
          await shot("plans-hidden");
          const bare = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce", colorScheme: theme })).newPage();
          await bare.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
          await bare.route("**/*", serve(lang, theme, web, false));
          await bare.goto("http://magpie.test/?view=groups");
          await bare.locator('#view-groups .rt-group[data-id="mine"]').waitFor({ timeout: boot });
          await bare.waitForFunction(() => Array.isArray(quotas), null, { timeout: boot });
          assert.deepEqual(hidden, await cardsAsDrawn(bare), "hidden plans leave each card as with none");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
