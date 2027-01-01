// Run with Node's test runner and Playwright on the module path; see README.md.
// Keep pace (chet030714 on X): a usage window can stop its account while
// more of it is used than is free so far, so it lasts until it resets: its
// share of the time gone by, or over a day long an even share a day (#12135).
// It is an item of its own at the end of the meter's menu, beside the cap:
// both can be on. It is offered only where the window's time is known
// (canPace), posted to provider/windowcap as pace, and said on the meter.
// An account ahead of its pace says so and when it goes on, the day too
// once that is over a day away; one no longer ahead, or not kept to it,
// says nothing. Of a cap and a pace that both hold, the one that ends last
// is said. A key's row says it too, and is set from its own meters. Where a
// row has no meter (its usage can't be read, or a key's with Usage switched
// off) its usage cap's menu turns the pace off. Narrow and wide, in every
// language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
// a window of h hours with used% used and gone% of its time gone by, as
// provider.WithWindowStarts gives it: ahead of its pace, it says when more
// of it is free (two points past its use, or over a day long the day its use
// is into) and how much is now
const win = (name, h, used, gone, extra = {}) => {
  const now = Date.now(), start = now - (gone / 100) * h * H, day = 2400 / h;
  const free = h > 24 ? Math.min(100, day * (Math.floor((gone / 100) * h / 24) + 1)) : gone;
  const back = start + (h > 24 ? Math.floor(used / day + 1e-9) * 24 : ((used + 2) / 100) * h) * H;
  return { name, capId: name.toLowerCase(), used, startsAt: iso(start), resetsAt: iso(start + h * H), capped: true, canPace: true,
    ...(used >= 5 && used >= free ? { aheadUntil: iso(back), paceFree: Math.floor(free * 10 + 1e-9) / 10 } : {}), ...extra };
};
const ME = "me@example.com", PAL = "Friend@Example.com", pal = PAL.toLowerCase();
const card = (...windows) => ({ provider: "codex", windows });
const idle = () => card(win("5 hours", 5, 20, 60), win("Weekly", 168, 10, 50));
// its five hours 70% used with 40% gone: on again at 72%, 1.6 hours away
const ahead = () => card(win("5 hours", 5, 70, 40), win("Weekly", 168, 10, 50));
// its week 45% used on its second day, 28.5% free: on again on its fourth,
// 38 hours away
const farAhead = () => card(win("5 hours", 5, 20, 60), win("Weekly", 168, 45, 20));
const both = (w) => ({ accountWindowPaces: { [pal]: { "5 hours": true, weekly: true } }, ...w });

const fresh = (own) => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: ME, plan: "PLUS", logins: [{ user: ME, plan: "PLUS", active: true, on: true }, { user: PAL, plan: "PLUS", on: true }] },
  ...own,
});
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" },
  keyList: [
    { id: "k1", name: "Main", masked: "sk-…one", on: true, usageCap: true, capHeld: { used: 70, cap: 40, back: iso(Date.now() + 1.6 * H), pace: true, window: "5 hours" } },
    { id: "k2", name: "Team", masked: "sk-…two", on: true, usageCap: true, capHeld: { used: 70, cap: 40, back: iso(Date.now() + 45 * H), pace: true, window: "Weekly", free: ["free-a"] } },
    { id: "k3", name: "Spare", masked: "sk-…six", on: true, usageCap: true },
  ],
  balanceToken: { takes: false, set: false }, proxy: "",
  accountWindowPaces: { k1: { "5 hours": true }, k2: { weekly: true } },
});
// what each key's plan has used, as /api/usage/quotas gives it
const keyCard = (key, user, ...windows) => ({ provider: "relay", name: "Relay", icon: "generic", key, user, windows });
const keyCards = () => [
  keyCard("k1", "Main", win("5 hours", 5, 70, 40), win("Weekly", 168, 10, 50)),
  keyCard("k2", "Team", win("5 hours", 5, 20, 60), win("Weekly", 168, 70, 40)),
  keyCard("k3", "Spare", win("5 hours", 5, 20, 60), win("Weekly", 168, 10, 50)),
];
const unread = () => keyCards().map((c) => ({ ...c, windows: [], error: "HTTP 500" }));

function serve(lang, posts, own, use, { featuresOff = [], cards = keyCards } = {}) {
  const providers = { providers: [fresh(own), relay()], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, featuresOff })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json(cards());
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? use() : {});
    if (url.pathname === "/api/provider/windowcap" && route.request().method() === "POST") {
      const body = route.request().postDataJSON();
      posts.push(body);
      const p = providers.providers.find((x) => x.id === body.id);
      const k = body.account.toLowerCase(), put = (field, v) => {
        const all = structuredClone(p[field] || {}), mine = { ...all[k] };
        for (const w of body.windows || [body.window]) if (v) mine[w] = v; else delete mine[w];
        if (Object.keys(mine).length) all[k] = mine; else delete all[k];
        p[field] = all;
      };
      // the pace is kept beside the cap: neither post takes the other away
      if ("pace" in body) put("accountWindowPaces", body.pace);
      else put("accountWindowCaps", body.cap);
      const key = p.keyList.find((x) => x.id === k);
      if (key && body.pace === false) delete key.capHeld; // it is free at once
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { pace: "Keep pace", note: "Stops while its use is ahead of time", cap: "Cap 50%", soon: "Ahead of its pace · back in 2h", far: "Ahead of its pace · back ", capped: "At its cap · back in 3h", paid: "Paid models · Ahead of its pace · back " },
  zh: { pace: "按配速", note: "用得比时间快就先停", cap: "上限 50%", soon: "超出配速 · 2 小时后恢复", far: "超出配速 · ", capped: "已达上限 · 3 小时后恢复", paid: "付费模型 · 超出配速 · " },
  "zh-TW": { pace: "按配速", note: "用得比時間快就先停", cap: "上限 50%", soon: "超出配速 · 2 小時後恢復", far: "超出配速 · ", capped: "已達上限 · 3 小時後恢復", paid: "付費模型 · 超出配速 · " },
  ja: { pace: "ペースを守る", note: "使用が時間より速い間は停止", cap: "上限 50%", soon: "ペース超過 · 2 時間後に復帰", far: "ペース超過 · ", capped: "上限に到達 · 3 時間後に復帰", paid: "有料モデル · ペース超過 · " },
  de: { pace: "Tempo halten", note: "Hält an, solange die Nutzung der Zeit voraus ist", cap: "Limit 50 %", soon: "Dem Tempo voraus · wieder in 2 Std.", far: "Dem Tempo voraus · wieder ", capped: "Am Limit · wieder in 3 Std.", paid: "Bezahlte Modelle · Dem Tempo voraus · wieder " },
  ko: { pace: "소진 속도 맞추기", note: "시간보다 빨리 쓰면 잠시 멈춰요", cap: "상한 50%", soon: "소진 속도 초과 · 2시간 후 복귀", far: "소진 속도 초과 · ", capped: "상한 도달 · 3시간 후 복귀", paid: "유료 모델 · 소진 속도 초과 · " },
};
const NEW = [
  "Keep pace", "Stops while its use is ahead of time", "Paid models",
  "{window} is kept to its pace: magpie stops using this account once what is free so far is used, and goes on when more is. Over a day long, it frees an even share each day, and unused shares stay free; a shorter one frees it as time goes by. Click to change",
  "{window} of {who} is kept to its pace", "{window} of {who} is no longer kept to its pace", "{who} is no longer kept to its pace",
  "Ahead of its pace · back {in}", "Ahead of its pace · back {when}", "Ahead of its pace · {agent} still uses it",
  "{window} is {n}% used with {gone}% of it free so far, and is kept to its pace: magpie sends this account nothing {window} counts until {when}",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [420, 980]) {
    for (const lang of Object.keys(words)) {
      const w = words[lang], label = `${engine} ${width} ${lang}`;
      const open = async (t, name, own, use, provider = "Codex", opts = {}) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        const shot = async (as) => {
          if (!process.env.ARTIFACT_DIR || !page) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${as}-window-pace.png`) });
        };
        t.after(async () => { await shot(name); await browser.close(); });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, own, use, opts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: provider }).first().click();
        await page.locator(opts.ready || (provider === "Codex" ? ".editor .accts .acc .aq-w" : ".editor .accts .acc .key-cap-line")).first().waitFor();
        return { page, errors, posts, shot };
      };
      const row = (page, id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
      const meter = (page, id, i) => row(page, id).locator('.aq-set[role="button"]').nth(i);
      const menu = (page) => page.locator(".proto-menu");
      const names = (page) => menu(page).locator(".pm-name").allTextContents();
      const paceItem = (page) => menu(page).locator(".pm-item", { has: page.getByText(w.pace, { exact: true }) });
      const note = (page, id = PAL) => row(page, id).locator(".acap-held");
      const tidy = async (page) => {
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "no page scroll sideways");
        const past = await page.evaluate(() => [...document.querySelectorAll(".editor .accts .acc, .editor .accts .acap-held, .editor .accts .aq-set")].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).map((e) => e.className));
        assert.deepEqual(past, [], "past the window's edge");
      };
      // when it goes on is read whole, under the account's windows: on its
      // first line it was cut to its first word at 420px
      const whole = async (page) => {
        const [cut, under] = await note(page).evaluate((e) => [e.scrollWidth - e.clientWidth, e.getBoundingClientRect().top - e.closest(".acc").querySelector(".aq").getBoundingClientRect().bottom]);
        assert.ok(cut <= 0, `${await note(page).textContent()} is cut by ${cut}px`);
        assert.ok(under >= -1, `${under}px under its windows`);
      };
      // a click on a meter opens its menu and moves nothing
      const press = async (page, id, i) => {
        const b = meter(page, id, i);
        await b.scrollIntoViewIfNeeded();
        await page.waitForTimeout(150);
        const top = () => row(page, id).evaluate((e) => Math.round(e.getBoundingClientRect().top)), before = await top();
        await b.click();
        await menu(page).waitFor();
        assert.equal(await top(), before, `${id}'s row moved`);
      };
      const posted = async (posts, n) => {
        for (let i = 0; i < 60 && posts.length === n; i++) await new Promise((r) => setTimeout(r, 50));
        assert.equal(posts.length, n + 1, "one post");
        return posts.at(-1);
      };

      test(`${label}: Keep pace is set from the meter, beside the cap, and turned off`, async (t) => {
        // the week's time isn't known: no pace to keep there
        const use = () => ({ [ME]: card(win("5 hours", 5, 20, 60), win("Weekly", 168, 10, 50, { canPace: undefined, startsAt: undefined })), [PAL]: idle() });
        const { page, errors, posts, shot } = await open(t, "set", {}, use);
        assert.equal(await page.locator(".aq-paced").count(), 0);
        await press(page, ME, 1);
        assert.ok(!(await names(page)).includes(w.pace), "offered on a window whose time isn't known");
        await page.keyboard.press("Escape");
        await menu(page).waitFor({ state: "detached" });

        await press(page, ME, 0);
        assert.equal((await names(page)).at(-1), w.pace);
        assert.ok((await paceItem(page).textContent()).includes(w.note), await paceItem(page).textContent());
        assert.equal(await paceItem(page).evaluate((e) => e.classList.contains("on")), false);
        await shot("menu");
        let n = posts.length;
        await paceItem(page).click();
        assert.deepEqual(await posted(posts, n), { id: "codex", account: ME, window: "5 hours", pace: true });
        await row(page, ME).locator(".aq-paced").waitFor();
        assert.deepEqual(await row(page, ME).locator(".aq-own").allTextContents(), [w.pace]);

        // a cap beside it: both stay, and the menu ticks both
        await press(page, ME, 0);
        n = posts.length;
        await menu(page).locator(".pm-item", { has: page.getByText("50%", { exact: true }) }).click();
        assert.deepEqual(await posted(posts, n), { id: "codex", account: ME, window: "5 hours", cap: 50 });
        await page.waitForFunction((id) => document.querySelectorAll(`.editor .acc[data-account-id="${id}"] .aq-own`).length === 2, ME);
        assert.deepEqual(await row(page, ME).locator(".aq-own").allTextContents(), [w.cap, w.pace]);
        await tidy(page);
        await press(page, ME, 0);
        assert.deepEqual(await menu(page).locator(".pm-item.on .pm-name").allTextContents(), ["50%", w.pace]);
        await shot("menu-both");
        // and off again, the cap kept
        n = posts.length;
        await paceItem(page).click();
        assert.deepEqual(await posted(posts, n), { id: "codex", account: ME, window: "5 hours", pace: false });
        await row(page, ME).locator(".aq-paced").waitFor({ state: "detached" });
        assert.deepEqual(await row(page, ME).locator(".aq-own").allTextContents(), [w.cap]);
        if (lang !== "en") assert.deepEqual(await page.evaluate(([l, keys]) => keys.filter((k) => !I18N[l][k]), [lang, NEW]), [], `every string has its ${lang}`);
        assert.deepEqual(errors, []);
      });

      test(`${label}: an account ahead of its pace says so and when it goes on`, async (t) => {
        const { page, errors } = await open(t, "held", both(), () => ({ [ME]: ahead(), [PAL]: ahead() }));
        assert.equal(await note(page).textContent(), w.soon);
        const title = await note(page).getAttribute("title");
        assert.ok(title.includes("70") && title.includes("40"), title);
        // the bar's tick stands at the time gone by it is judged by
        const tick = await row(page, PAL).locator(".q-elapsed").first().evaluate((e) => parseFloat(e.style.getPropertyValue("--e")));
        assert.ok(Math.abs(tick - 40) < 0.5, String(tick));
        // me is as far ahead and not kept to it: nothing said
        assert.equal(await note(page, ME).count(), 0);
        await whole(page);
        await tidy(page);
        assert.deepEqual(errors, []);
      });

      test(`${label}: over a day away it says the day, and of two holds the one that ends last`, async (t) => {
        // the five hours past their own 50% cap, back at their reset in 3
        // hours; the week ahead of its pace for 38: the account is back then
        const use = () => ({ [ME]: idle(), [PAL]: card(win("5 hours", 5, 60, 39), win("Weekly", 168, 45, 20)) });
        const { page, errors } = await open(t, "far", both({ accountWindowCaps: { [pal]: { "5 hours": 50 } } }), use);
        const day = await page.evaluate((ms) => resetClock(new Date(ms)), Date.parse(use()[PAL].windows[1].aheadUntil));
        const said = await note(page).textContent();
        assert.ok(said.startsWith(w.far), said);
        // a minute may turn between the page's reading and this one
        assert.ok(said.includes(day.replace(/\d\d(?=\D*$)/, "")), `${said} · ${day}`);
        // the day in place of the hours to it (38, 39 rounded up), the
        // clock's own minutes apart
        assert.ok(!/38|39/.test(said.replace(/\d+:\d\d/, "")), said);
        await whole(page);
        await tidy(page);
        assert.deepEqual(errors, []);
      });

      test(`${label}: a cap that ends later is the one said; time caught up, or a pace off, holds nothing`, async (t) => {
        const cap = both({ accountWindowCaps: { [pal]: { "5 hours": 50 } } });
        const one = await open(t, "cap", cap, () => ({ [ME]: idle(), [PAL]: card(win("5 hours", 5, 60, 39), win("Weekly", 168, 10, 50)) }));
        assert.equal(await note(one.page).textContent(), w.capped);
        // the week's time caught up a minute ago, its reading an old one
        const two = await open(t, "caught-up", both(), () => ({ [ME]: idle(), [PAL]: card(win("5 hours", 5, 20, 60), win("Weekly", 168, 45, 47, { aheadUntil: iso(Date.now() - 60e3) })) }));
        assert.equal(await note(two.page).count(), 0);
        assert.deepEqual([...one.errors, ...two.errors], []);
      });

      test(`${label}: a key ahead of its pace says so too, its free models apart`, async (t) => {
        const { page, errors } = await open(t, "key", {}, () => ({}), "Relay");
        assert.equal(await row(page, "k1").locator(".key-cap-line").textContent(), w.soon);
        const paid = await row(page, "k2").locator(".key-cap-line").textContent();
        assert.ok(paid.startsWith(w.paid), paid);
        assert.equal(await row(page, "k3").locator(".key-cap-line").count(), 0);
        await tidy(page);
        assert.deepEqual(errors, []);
      });

      const openCap = async (page, id) => {
        await row(page, id).locator("button.acap").click();
        await menu(page).waitFor();
      };

      test(`${label}: a key's pace is turned off and on from the meter on its row`, async (t) => {
        const { page, errors, posts, shot } = await open(t, "key-set", {}, () => ({}), "Relay", { ready: ".editor .accts .acc .aq-w" });
        assert.deepEqual(await row(page, "k1").locator(".aq-own").allTextContents(), [w.pace]);
        // the meter is there to turn it off on: the cap's menu is caps alone
        await openCap(page, "k1");
        assert.ok(!(await names(page)).includes(w.pace), "the cap's menu offers it too");
        await page.keyboard.press("Escape");
        await menu(page).waitFor({ state: "detached" });
        await press(page, "k1", 0);
        assert.equal(await paceItem(page).evaluate((e) => e.classList.contains("on")), true);
        await shot("key-menu");
        let n = posts.length;
        await paceItem(page).click();
        assert.deepEqual(await posted(posts, n), { id: "relay", account: "k1", window: "5 hours", pace: false });
        await row(page, "k1").locator(".aq-paced").waitFor({ state: "detached" });
        await row(page, "k1").locator(".key-cap-line").waitFor({ state: "detached" });
        await press(page, "k3", 1);
        n = posts.length;
        await paceItem(page).click();
        assert.deepEqual(await posted(posts, n), { id: "relay", account: "k3", window: "weekly", pace: true });
        await row(page, "k3").locator(".aq-paced").waitFor();
        await tidy(page);
        assert.deepEqual(errors, []);
      });

      test(`${label}: a row with no meter turns its pace off from its usage cap's menu`, async (t) => {
        const bad = () => ({ [ME]: idle(), [PAL]: { provider: "codex", windows: [], error: "HTTP 500" } });
        const cases = [
          ["key-usage-off", "Relay", "k1", ["5 hours"], {}, () => ({}), { featuresOff: ["usage"] }],
          ["key-unread", "Relay", "k1", ["5 hours"], {}, () => ({}), { cards: unread }],
          ["unread", "Codex", PAL, ["5 hours", "weekly"], both(), bad, {}],
        ];
        for (const [name, provider, id, windows, own, use, opts] of cases) {
          const { page, errors, posts, shot } = await open(t, name, own, use, provider, opts);
          assert.equal(await row(page, id).locator(".aq-w").count(), 0, `${name}: a meter`);
          await openCap(page, id);
          assert.deepEqual((await names(page)).slice(-2), [w.pace, await page.evaluate(() => t("Stops"))], name);
          assert.equal(await paceItem(page).evaluate((e) => e.classList.contains("on")), true, name);
          await shot(name + "-menu");
          const n = posts.length;
          await paceItem(page).click();
          assert.deepEqual(await posted(posts, n), { id: provider.toLowerCase(), account: id, window: windows[0], windows, pace: false }, name);
          // off: the pill has no window left to speak of
          await page.waitForFunction((id) => !document.querySelector(`.editor .acc[data-account-id="${id}"] button.acap`).classList.contains("set"), id);
          await tidy(page);
          assert.deepEqual(errors, []);
        }
      });
    }
  }
}

// a pool's window (agy's Claude and GPT models apart from Gemini's) holds
// its own models only, and says whose; an account its agent uses by itself
// goes on being used by it, and says that
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a pool's pace names its models, and a lone sign-in says its agent still uses it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const said = async (own, windows) => {
      const page = await (await browser.newContext({ viewport: { width: 980, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      await page.route("**/*", serve("en", [], own, () => ({ [ME]: card(...windows), [PAL]: card(...windows) })));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "Codex" }).first().click();
      const n = page.locator(".editor .accts .acc .acap-held");
      await n.first().waitFor();
      return n.first().evaluate((e) => [e.textContent, e.title, e.className]);
    };
    const [pool] = await said(both(), [win("5 hours", 5, 70, 40, { capsSome: true, pool: "Claude" })]);
    assert.equal(pool, "Claude · 5 hours · Ahead of its pace · back in 2h");
    const lone = { ...both({ accountWindowPaces: { [ME]: { "5 hours": true } } }), account: { agent: "codex", agentName: "Codex", user: ME, plan: "PLUS", logins: [{ user: ME, plan: "PLUS", active: true, on: true }] } };
    const [text, , cls] = await said(lone, [win("5 hours", 5, 70, 40)]);
    assert.equal(text, "Ahead of its pace · Codex still uses it");
    assert.ok(cls.includes("acap-direct"), cls);
  });
}
