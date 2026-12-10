// Run with Node's test runner and Playwright on the module path; see README.md.
// ferock (@JonahFu on X, 2026-12-05, after v0.1.5620): on Routing a
// member's bar became its week, which hardly moves from one request to
// the next, while its 5 hours still had all of it left; "期望提供选项，选择
// 显示5小时额度还是周额度". The plan's longest window stays the default
// bar (the owner's call for chen: one kind of bar in a group), and the
// stage head's Expand menu has "Bars show the shortest window": ticked,
// a key's and an account's bar, a fold's and the groups page's lines are
// their 5 hours, the status naming it; kept across a reload, and
// unticked it is the week again. A key bought as a plan (5 hours 100%
// left, week 12%) and two accounts on one plan in a fold, in each
// engine, every language, at a window's width and at 420px, and with
// bars of what is used. ARTIFACT_DIR=<dir> keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const M = "glm-5";
const KP = "glm-coding", AC = "codex";
const names = { [KP]: "GLM Coding Plan", [AC]: "Codex" };
const days = (n) => iso(now + n * 864e5);
// the key: its 5 hours untouched, its week 88% used
const key = { provider: KP, name: names[KP], user: "", plan: "Pro", readAt: iso(now),
  windows: [{ name: "5 hours", used: 0, resetsAt: iso(now + 4 * 3600e3) }, { name: "Weekly", used: 88, resetsAt: days(2) }] };
// two accounts on one plan: 5 hours 0% and 10% used, weeks 80% and 90%
const accts = [[0, 80], [10, 90]].map(([h5, wk], i) => ({
  provider: AC, name: names[AC], user: `${i}@example.com`, plan: "Plus", readAt: iso(now),
  windows: [{ name: "5 hours", used: h5, resetsAt: iso(now + 3 * 3600e3) }, { name: "Weekly", used: wk, resetsAt: days(4) }],
}));

// the trace's seats, each with the window routing went by (its fullest)
function order() {
  const top = (q) => q.windows.reduce((a, b) => (b.used > a.used ? b : a));
  const seat = (q, extra) => { const w = top(q); return { provider: q.provider, name: q.name, model: M, known: true, used: w.used, usedWindow: w.name, usedRenews: w.resetsAt, ...extra }; };
  // a key with no plan answered, so the others each say what they have
  return [{ id: "deepseek", kind: "provider", provider: "deepseek", name: "DeepSeek", model: M, known: false }, seat(key, { id: KP, kind: "provider" }), ...accts.map((q) => seat(q, { id: `${AC}@${q.user}`, who: q.user, kind: "account", plan: "Plus" }))];
}
const models = [KP, AC].map((p) => ({ id: `${p}/${M}`, name: "GLM-5", providerName: names[p], icon: "generic" }));
const groups = [{ id: "g", name: "GLM", members: models.map((m) => m.id), ready: true, memberInfo: [KP, AC].map((p) => ({ id: `${p}/${M}`, ready: true, provider: p, name: names[p] })) }];

function serve(lang, quotaLeft) {
  const route = {
    id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: M, provider: "deepseek", done: true, status: 200, ms: 900, tokens: 1500,
    order: order(), tries: [{ id: "deepseek", model: M, start: iso(now - 2000), done: true, ms: 800, status: 200 }],
  };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json([key, ...accts]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;
const filled = (li) => li.evaluate((e) => { const b = e.querySelector(".rt-pbar") || e.querySelector(".bar"); const i = b.querySelector("i"); return (100 * i.getBoundingClientRect().width) / b.getBoundingClientRect().width; });

const runs = [];
for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) runs.push({ lang, width, quotaLeft: true });
runs.push({ lang: "en", width: 1100, quotaLeft: false }, { lang: "zh", width: 420, quotaLeft: false });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Expand's "Bars show the shortest window" makes every member's bar its 5 hours, kept, and back to the week`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const { lang, width, quotaLeft } of runs) {
      await t.test(`${lang} at ${width}px, ${quotaLeft ? "left" : "used"}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(page, engine, errors);
          await page.addInitScript(() => { if (!sessionStorage.getItem("seeded")) { localStorage.setItem("magpie.routingDepth", "models"); sessionStorage.setItem("seeded", "1"); } });
          await page.route("**/*", serve(lang, quotaLeft));
          const open = async () => {
            await page.goto("http://magpie.test/?view=routing");
            await page.locator(".rt-accts > li").first().waitFor({ timeout: boot });
            await page.waitForFunction("typeof quotas !== \"undefined\" && Array.isArray(quotas) && quotas.length > 0", null, { timeout: boot });
          };
          await open();
          const say = (key) => page.evaluate((k) => t(k), key);
          const k5 = await page.evaluate(() => shortWindow("5 hours")), wk = await page.evaluate(() => shortWindow("Weekly"));
          const fig = (n) => quotaLeft ? n : 100 - n; // a share left as the bar draws it
          // the key's seat: its bar and the words over it
          const seat = () => page.$$eval(".rt-accts > li", (ls) => ls.filter((l) => l.title.split("\n")[0] === "glm-coding").map((l) => ({
            nobar: l.classList.contains("nobar"), w: parseFloat(l.querySelector(".bar > i").style.width), st: l.querySelector(":scope > em").textContent }))[0]);
          const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${names[AC]}$`) }) });
          const waitBar = (want) => page.waitForFunction((want) => { const i = [...document.querySelectorAll(".rt-accts > li")].find((l) => l.title.split("\n")[0] === "glm-coding")?.querySelector(".bar > i"); return i && Math.abs(parseFloat(i.style.width) - want) <= 0.5; }, want, { timeout: boot }).catch(() => {});

          // a fold's bar is drawn once quotaall.js is in (foldQuota)
          const waitFold = (want) => page.waitForFunction((want) => { const b = document.querySelector(".rt-accts > li.rt-fold .bar"); const i = b?.querySelector("i"); return i && Math.abs(100 * i.getBoundingClientRect().width / b.getBoundingClientRect().width - want) <= 1.5; }, want, { timeout: boot }).catch(() => {});
          // as before: the plan's longest window, its week
          await waitBar(fig(12));
          let s = await seat();
          assert.ok(s && !s.nobar && Math.abs(s.w - fig(12)) <= 0.5, `${lang}: the key's bar is its week, ${fig(12)}% (${s?.w}%)`);
          assert.ok(s.st.startsWith(wk + " "), `${lang}: its words name the week ("${s.st}")`);
          await fold.waitFor();
          await waitFold(fig(15));
          assert.ok(Math.abs((await filled(fold)) - fig(15)) <= 1.5, `${lang}: the fold's bar is the accounts' week, ${fig(15)}%`);

          // the pick, in the Expand menu, apart from the depths
          const pick = async (on) => {
            await page.locator("#rtDepth").click();
            const menu = page.locator(".proto-menu.rt-depth-menu");
            await menu.waitFor();
            const item = menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: await say("Bars show the shortest window") }) });
            assert.equal(await item.getAttribute("role"), "menuitemcheckbox");
            assert.equal(await item.getAttribute("aria-checked"), String(!on), `${lang}: ticked ${!on} before the click`);
            const box = await menu.boundingBox(), ib = await item.boundingBox();
            assert.ok(box.x >= 0 && box.x + box.width <= width, `${lang}: menu at ${box.x}+${box.width}`);
            assert.ok(await item.evaluate((e) => e.scrollWidth <= e.clientWidth + 1 && e.querySelector(".pm-name").scrollWidth <= e.querySelector(".pm-name").clientWidth + 1), `${lang}: the item's words fit`);
            const prev = await menu.locator(".pm-item").nth(2).boundingBox();
            assert.ok(ib.y >= prev.y + prev.height + 6, `${lang}: the pick stands apart from Accounts (${prev.y + prev.height} → ${ib.y})`);
            if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `menu-${engine}-${lang}-${width}-${on}.png`) });
            await item.click();
            await menu.waitFor({ state: "detached" });
          };
          await pick(true);
          assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingBarWindow")), "short");
          const shortNow = async (when) => {
            await waitBar(fig(100));
            s = await seat();
            assert.ok(!s.nobar && Math.abs(s.w - fig(100)) <= 0.5, `${lang} ${when}: the key's bar is its 5 hours, ${fig(100)}% (${s.w}%)`);
            assert.ok(s.st.startsWith(k5 + " "), `${lang} ${when}: its words name the 5 hours ("${s.st}")`);
            await waitFold(fig(95));
            assert.ok(Math.abs((await filled(fold)) - fig(95)) <= 1.5, `${lang} ${when}: the fold's bar is the accounts' 5 hours, ${fig(95)}% (${await filled(fold)}%)`);
          };
          await shortNow("ticked");
          const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
          assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
          if (process.env.ARTIFACT_DIR) await page.locator("#view-routing").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `routing-${engine}-${lang}-${width}-${quotaLeft ? "left" : "used"}.png`) });

          // the groups page's lines follow it (their bars always what is left)
          await page.goto("http://magpie.test/?view=groups");
          await page.waitForFunction(() => document.querySelectorAll("#view-groups .rt-group .rt-gquota").length === 2, null, { timeout: boot });
          const line = (p) => page.locator(`#view-groups .rt-gquota[data-provider="${p}"]`);
          assert.ok(Math.abs((await filled(line(KP))) - 100) <= 1.5, `${lang}: the key's line is its 5 hours (${await filled(line(KP))}%)`);
          assert.ok(Math.abs((await filled(line(AC))) - 95) <= 1.5, `${lang}: the accounts' line is their 5 hours (${await filled(line(AC))}%)`);

          // kept across a reload, then unticked: the week again
          await open();
          await shortNow("after a reload");
          await pick(false);
          assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingBarWindow")), null);
          await waitBar(fig(12));
          s = await seat();
          assert.ok(Math.abs(s.w - fig(12)) <= 0.5 && s.st.startsWith(wk + " "), `${lang}: unticked, the week again (${s.w}%, "${s.st}")`);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
