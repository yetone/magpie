// Run with Node's test runner and Playwright on the module path; see README.md.
// A ChatGPT account's Skydive allowance (#11412, LiaoGuoYin; #10973): a line
// of its own under the account's Codex windows, on its Usage card (in full
// and in brief) and in its row in the Providers editor, while Skydive is on.
// What ChatGPT didn't tell says Unknown, never a percent; a trial says so.
// It is asked for once for each reading of the Codex allowance, again while
// magpie is still reading it, and with ?kept=1 when the page is not to ask
// (Refresh every at Off). It changes nothing of the Codex windows beside it.
// No line, and nothing asked, with Skydive off, nor for another magpie's
// account, another provider's, one whose Codex read failed or one magpie
// has no word of. Every language, Chromium and WebKit, at 980 px and in a
// phone's browser; no backend, the API is faked here. MAGPIE_SHOTS names a
// folder to save pictures in, light and dark.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_SKYLEFT_ASSETS || path.resolve(__dirname, "../assets"));
const shots = process.env.MAGPIE_SHOTS;
const now = Date.now(), H = 3600e3;
const later = (h) => new Date(now + h * H + 60e3).toISOString();
const windows = () => [{ name: "5 hours", used: 12, resetsAt: later(2) }, { name: "7 days", used: 40, resetsAt: later(90) }];
const FULL = "full@example.com", QUIET = "quiet@example.com", GONE = "gone@example.com", BROKEN = "broken@example.com", FAR = "far@example.com";

// data: what the fake magpie has; asked, the Skydive asks it got
function world(on, lang, theme) {
  const card = (user, more) => ({ provider: "codex", name: "Codex", icon: "codex-color", user, plan: "Plus", windows: windows(), readAt: new Date(now).toISOString(), ...more });
  return {
    settings: { theme, lang, tray: "panel", currency: "usd", skydive: on },
    lang, theme, asked: [], reading: 0,
    quotas: [
      card(FULL), card(QUIET), card(GONE), card(BROKEN, { windows: [], error: "unauthorized" }),
      card(FAR, { provider: "office/codex", name: "Codex · Office", from: "Office" }),
      { provider: "claude", name: "Claude Code", icon: "claude-color", user: "me@example.com", plan: "Max 5x", windows: windows(), readAt: new Date(now).toISOString() },
    ],
    // GONE isn't in the answer: it isn't signed in on this computer
    left: [
      { user: "Full@example.com", readAt: new Date(now).toISOString(), windows: [
        { name: "2 days", used: 100, resetsAt: later(20) }, { name: "14 days", used: 38, resetsAt: later(200), trial: true }, { name: "30 days", used: null }] },
      { user: QUIET, windows: [], unknown: true },
    ],
  };
}
const codex = () => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", agentIcon: "codex-color", user: FULL, plan: "plus",
    logins: [FULL, QUIET, GONE].map((user, i) => ({ user, plan: "plus", active: !i, on: true })) },
});
const serve = (data, web) => async (route) => {
  const url = new URL(route.request().url());
  const json = (body, headers) => route.fulfill({ json: body, headers });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(data.lang)},theme:"${data.theme}",web:${web}};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: data.settings });
  if (url.pathname === "/api/settings") return json(data.settings);
  if (url.pathname === "/api/providers") return json({ providers: [codex()], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/usage/quotas") return json(data.quotas);
  if (url.pathname.startsWith("/api/usage/quotas/history")) return json([]);
  if (url.pathname === "/api/usage/skydive") {
    data.asked.push({ users: url.searchParams.getAll("user"), kept: url.searchParams.get("kept") });
    if (data.fails) return route.fulfill({ status: 500, body: "no" });
    if (data.reading-- > 0) return json(data.left.map((u) => ({ user: u.user, windows: [], unknown: true })), { "X-Magpie-Reading": "1" });
    return json(data.left.filter((u) => url.searchParams.getAll("user").includes(u.user.toLowerCase())));
  }
  if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cost: 0, agents: [], accounts: [], models: [], series: [], days: [] });
  if (url.pathname === "/api/login/usage") return json(Object.fromEntries(data.quotas.filter((q) => q.provider === "codex").map((q) => [q.user, q])));
  if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
};

const frames = (page) => page.evaluate(() => new Promise((r) => {
  const next = (n) => n ? requestAnimationFrame(() => next(n - 1)) : r();
  document.fonts.ready.then(() => next(4));
}));
const users = (data) => data.asked.flatMap((a) => a.users).sort();
// the Skydive lines in sight: whose, their words, whether in their box, and
// the Codex windows over them as they are drawn
const lines = (page, box) => page.evaluate((box) => [...document.querySelectorAll(".quota-sky")].filter((l) => l.textContent && l.getClientRects().length).map((l) => {
  const b = l.closest(box).getBoundingClientRect(), r = l.getBoundingClientRect();
  return { who: l.dataset.skydive, brief: l.classList.contains("brief"), text: [...l.querySelectorAll("span, b")].filter((e) => !e.children.length).map((e) => e.textContent),
    title: [...l.querySelectorAll(".sky-w")].map((e) => e.title), wide: l.scrollWidth - l.clientWidth, inside: r.left >= b.left && r.right <= b.right + 0.5 && r.bottom <= b.bottom + 0.5, h: r.height };
}), box);
// the words the page says, in its language
const words = (page, used) => page.evaluate((used) => ({
  sky: t("Skydive"), unknown: t("Unknown"), trial: t("trial"), days: [2, 14, 30].map((n) => t("{n} days", { n })),
  used: used.map((n) => quotaText({ used: n })),
}), used);

const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: each ChatGPT account's Skydive allowance`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const errors = [];
    const open = async (data, view, width = 980, web = false, before) => {
      const context = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce", colorScheme: data.theme });
      const page = await context.newPage();
      page.setDefaultTimeout(10000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.clock.setFixedTime(new Date(now)); // "in 2h" stays that
      if (before) await page.addInitScript(before);
      page.loaded = [];
      page.on("request", (r) => page.loaded.push(new URL(r.url()).pathname));
      await page.route("**/*", serve(data, web));
      await page.goto("http://magpie.test/?view=" + view);
      if (view === "usage") await page.locator('.subscription-card .quota-window, .subscription-card .subscription-account').first().waitFor();
      else {
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        await page.locator(".editor .accts .acc .aq .aq-w").first().waitFor();
        await page.mouse.move(0, 0); // off the rows: no tooltip over them
      }
      await frames(page);
      return page;
    };
    const shot = async (page, name, sel) => {
      if (shots) await page.locator(sel).first().screenshot({ path: path.join(shots, `${engine}-${name}.png`) });
    };
    // the lines on the page that is open: Usage's stay in the document, hidden
    const told = (page, n) => page.waitForFunction((n) => [...document.querySelectorAll(".quota-sky")].filter((l) => l.getClientRects().length && l.querySelector("b")).length === n, n);

    for (const [lang, width, web, theme] of [...langs.map((l) => [l, 980, false, "light"]), ["zh", 420, true, "dark"], ["de", 420, true, "light"], ["zh", 980, false, "dark"]]) {
      await t.test(`${lang} ${width} ${theme}: on Usage and in Providers`, async () => {
        const data = world(true, lang, theme);
        let page = await open(data, "usage", width, web);
        await told(page, 2);
        const w = await words(page, [100, 38]);
        for (const which of ["as it opens", "in full"]) {
          const got = await lines(page, ".subscription-card");
          assert.deepEqual(got.map((l) => l.who).sort(), [FULL, QUIET], which);
          const full = got.find((l) => l.who === FULL), quiet = got.find((l) => l.who === QUIET);
          assert.deepEqual(quiet.text, [w.sky, w.unknown], "nothing told is unknown, no percent");
          const at = (i) => full.text.indexOf(w.days[i]);
          assert.equal(full.text[0], w.sky);
          assert.deepEqual([0, 1, 2].map((i) => full.text[at(i) + 1]), [w.used[0], w.used[1], w.unknown], `each window's own: ${full.text}`);
          assert.equal(full.text.filter((s) => s === w.trial).length, full.brief ? 0 : 1, "the trial is said once, in brief in its tooltip");
          assert.ok(full.title[1].includes(w.trial) && !full.title[0].includes(w.trial) && full.title[0] && !full.title[2], `their tooltips: ${full.title}`);
          for (const l of got) assert.ok(l.inside && l.wide <= 0, `${which}: ${l.who}'s line stays in its card`);
          if (which === "in full") assert.ok(!full.brief && !quiet.brief);
          else {
            await shot(page, `usage-${lang}-${width}-${theme}`, ".subscription-card");
            await page.evaluate(() => { setUsageAccts(quotas.filter((q) => q.provider === "codex"), true); renderQuotas(); });
            await frames(page);
          }
        }
        await shot(page, `usage-full-${lang}-${width}-${theme}`, ".subscription-card");
        await page.context().close();

        page = await open(data, "providers", width, web);
        for (const u of [FULL, QUIET, GONE]) { // a line asks once it is in sight
          await page.locator(`.acc[data-account-id="${u}"] .aq`).scrollIntoViewIfNeeded();
          await frames(page);
        }
        await told(page, 2);
        const rows = await lines(page, ".acc");
        assert.deepEqual(rows.map((l) => l.who), [FULL, QUIET]);
        assert.deepEqual(rows[1].text, [w.sky, w.unknown]);
        for (const l of rows) assert.ok(l.inside && l.wide <= 0, `${l.who}'s line stays in its row`);
        const under = await page.evaluate((u) => {
          const aq = document.querySelector(`.acc[data-account-id="${u}"] .aq`), sky = aq.querySelector(".quota-sky").getBoundingClientRect();
          return [...aq.querySelectorAll(".aq-w")].every((w) => w.getBoundingClientRect().bottom <= sky.top + 1);
        }, FULL);
        assert.ok(under, "it is under the Codex windows");
        await shot(page, `providers-${lang}-${width}-${theme}`, ".editor .accts");
        await page.context().close();
      });
    }

    await t.test("Codex's windows are as with Skydive off", async () => {
      const drawn = async (on) => {
        const page = await open(world(on, "en", "light"), "usage");
        if (on) await told(page, 2);
        const all = await page.evaluate(() => [...document.querySelectorAll(".subscription-card")].map((c) => {
          const copy = c.cloneNode(true);
          copy.querySelectorAll(".quota-sky").forEach((l) => l.remove());
          copy.removeAttribute("style");
          return copy.outerHTML.replace(/<!--.*?-->/g, "");
        }));
        await page.context().close();
        return all;
      };
      assert.deepEqual(await drawn(true), await drawn(false));
    });

    await t.test("Skydive off: no line, nothing asked, nothing loaded for it", async () => {
      for (const view of ["usage", "providers"]) {
        const data = world(false, "en", "light");
        const page = await open(data, view);
        await page.waitForTimeout(300);
        assert.equal(await page.locator(".quota-sky").count(), 0);
        assert.deepEqual(data.asked, []);
        assert.ok(!page.loaded.includes("/skydiveleft.js"));
        await page.context().close();
      }
    });

    await t.test("asked once for each Codex reading", async () => {
      const data = world(true, "en", "light");
      const page = await open(data, "usage");
      await told(page, 2);
      assert.deepEqual(users(data), [FULL, GONE, QUIET], "each account of this computer's once, no other");
      assert.ok(data.asked.every((a) => a.kept === null));
      const again = async () => {
        await page.locator('#nav button[data-view="agents"]').click();
        await page.locator('#nav button[data-view="usage"]').click();
        await page.evaluate(() => loadQuotas());
        await frames(page);
      };
      data.asked = [];
      for (let i = 0; i < 3; i++) await again();
      await page.waitForTimeout(200);
      assert.deepEqual(data.asked, [], "drawn again from the same reading, nothing is asked");
      assert.equal((await lines(page, ".subscription-card")).length, 2, "and the lines stand");
      data.quotas = data.quotas.map((q) => q.user === FULL ? { ...q, readAt: new Date(now + 90e3).toISOString() } : q);
      data.left[0].windows = [{ name: "2 days", used: 7, resetsAt: later(20) }];
      await again();
      await page.waitForFunction(([u, s]) => [...document.querySelectorAll(".quota-sky")].some((l) => l.dataset.skydive === u && l.textContent.includes(s)), [FULL, "2 days"]);
      await page.waitForFunction((u) => document.querySelector(`.quota-sky[data-skydive="${u}"]`).querySelectorAll(".sky-w").length === 1, FULL);
      assert.deepEqual(users(data), [FULL], "a new Codex reading of one asks for that one");
      await page.context().close();
    });

    await t.test("asked again while magpie is reading", async () => {
      const data = world(true, "en", "light");
      data.reading = 1;
      const page = await open(data, "usage");
      await page.waitForFunction(() => document.querySelectorAll(".quota-sky").length >= 2);
      assert.equal((await lines(page, ".subscription-card")).filter((l) => l.text.length > 1).length, 0, "one being read for the first time isn't said to be unknown");
      await told(page, 2);
      assert.equal(users(data).filter((u) => u === FULL).length, 2);
      await page.context().close();
    });

    await t.test("a failed ask is unknown", async () => {
      const data = world(true, "en", "light");
      data.fails = true;
      const page = await open(data, "usage");
      await told(page, 3);
      const got = await lines(page, ".subscription-card");
      for (const l of got) assert.deepEqual(l.text, ["Skydive", "Unknown"]);
      await page.context().close();
    });

    await t.test("Refresh every at Off asks for what is kept", async () => {
      const data = world(true, "en", "light");
      const page = await open(data, "usage", 980, false, () => localStorage.setItem("magpie.usageEvery", "0"));
      await told(page, 2);
      assert.ok(data.asked.length && data.asked.every((a) => a.kept === "1"), JSON.stringify(data.asked));
      await page.context().close();
    });

    assert.deepEqual(errors, []);
  });
}
