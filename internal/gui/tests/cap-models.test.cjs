// Run with Node's test runner and Playwright on the module path; see README.md.
// An account's usage caps can stop chosen models alone (qzcn2 on X): the
// row Stops is on both of its menus, the cap's and a meter's, once a cap or
// Keep pace is set and never before, saying All models, the one model or
// how many. It opens the app's own menu of the provider's models, with
// ticks and a search, and posts them once to provider/accountcap when that
// closes, without the cap. The pill says how many and names them in its
// title; the note of an account held says which model waits, and only the
// ones the window counts; a key's row says it too and isn't dimmed. A model
// the provider no longer has stays on the list under its id.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const H = 3600e3;
const inHours = (h) => new Date(Date.now() + h * H - 60e3).toISOString();
const ME = "me@example.com", PAL = "Friend@Example.com", pal = PAL.toLowerCase();
const MODELS = [["gpt-6.3-astra", "GPT-6.3 Astra"], ["gpt-6.3", "GPT-6.3"], ["gpt-6.3-mini", "GPT-6.3 Mini"], ["gpt-5.5", "GPT-5.5"], ["gpt-5.5-codex", "GPT-5.5 Codex"], ["gpt-5.4", "GPT-5.4"], ["gpt-5.2", "GPT-5.2"], ["gpt-5.1", "GPT-5.1"], ["gpt-5", "GPT-5"]];

const week = (used, extra) => ({ name: "Weekly", capId: "weekly", used, resetsAt: inHours(120), capped: true, canPace: true, ...extra });
const hours = (used, extra) => ({ name: "5 hours", capId: "5 hours", used, resetsAt: inHours(3), capped: true, canPace: true, ...extra });
const both = (mine, pals) => ({ [ME]: { provider: "codex", windows: mine }, [PAL]: { provider: "codex", windows: pals } });
const idle = () => both([hours(20), week(10)], [hours(20), week(10)]);
const past = () => both([hours(20), week(10)], [hours(20), week(82)]);

const codex = (own) => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [...MODELS.map(([id, name]) => ({ id, name, on: true })), { id: "hidden", name: "Hidden", on: false }],
  agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: ME, plan: "PRO", logins: [{ user: ME, plan: "PRO", active: true, on: true }, { user: PAL, plan: "PRO", on: true }] },
  ...own,
});
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }, { id: "model-b", name: "Model B", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" },
  keyList: [
    { id: "k1", name: "Main", masked: "sk-…one", on: true, usageCap: true, capHeld: { used: 85, cap: 80, back: inHours(3), stops: ["model-b"] } },
    { id: "k2", name: "Team", masked: "sk-…two", on: true, usageCap: true, capHeld: { used: 85, cap: 80, back: inHours(3) } },
  ],
  balanceToken: { takes: false, set: false }, proxy: "",
  accountCaps: { k1: 80, k2: 80 }, accountCapModels: { k1: ["model-b"] },
});

function serve(lang, posts, own, use) {
  const providers = { providers: [codex(own), relay()], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? use() : {});
    if (route.request().method() === "POST" && ["/api/provider/accountcap", "/api/provider/windowcap"].includes(url.pathname)) {
      const body = route.request().postDataJSON();
      posts.push({ to: url.pathname.split("/").pop(), ...body });
      const p = providers.providers.find((x) => x.id === body.id), k = body.account.toLowerCase();
      const put = (field, v) => {
        const all = { ...p[field] };
        if (v) all[k] = v; else delete all[k];
        p[field] = all;
      };
      // each leaves the other as it is, as provider.SetAccountCap does
      if (url.pathname.endsWith("windowcap")) put("accountWindowPaces", body.pace ? { ...p.accountWindowPaces?.[k], [body.window]: true } : null);
      else {
        if ("cap" in body) put("accountCaps", body.cap);
        if ("capModels" in body) put("accountCapModels", body.capModels.length ? body.capModels : null);
      }
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { stops: "Stops", all: "All models", none: "No cap", cap: "Cap 80%", one: "Cap 80% · 1 model", two: "Cap 80% · 2 models", n: "2 models", pace: "Keep pace",
    title: "Stops only GPT-6.3 Astra: this account's other models go on past the cap", held: /^GPT-6\.3 Astra at its cap · back in /, why: /past this account's 80% cap, which stops only the models chosen for it: magpie sends the requests for GPT-6\.3 Astra to the other accounts/,
    whole: /^At its cap · back in /, key: "Model B at its cap · back in 3h", keyAll: "At its cap · back in 3h", ahead: "GPT-6.3 Astra · Ahead of its pace · back in 2h", said: "The cap of Friend@Example.com stops only GPT-6.3 Astra" },
  zh: { stops: "只停", all: "全部模型", none: "不设上限", cap: "上限 80%", one: "上限 80% · 1 个模型", two: "上限 80% · 2 个模型", n: "2 个模型", pace: "按配速",
    title: "只停 GPT-6.3 Astra：此账号的其他模型超过上限后照常使用", held: /^GPT-6\.3 Astra 已达上限 · /, why: /超过该账号的 80% 上限。这个上限只停选中的模型：窗口重置前，GPT-6\.3 Astra 的请求发给其他账号/,
    whole: /^已达上限 · /, key: "Model B 已达上限 · 3 小时后恢复", keyAll: "已达上限 · 3 小时后恢复", ahead: "GPT-6.3 Astra · 超出配速 · 2 小时后恢复", said: "Friend@Example.com 的上限只停 GPT-6.3 Astra" },
};
const NEW = [
  "Stops", "Stops only {models}: this account's other models go on past the cap", "The cap of {who} stops only {models}", "The cap of {who} stops every model", "1 model", "{n} models", "All models", "Search models",
  "{window} is {n}% used with {gone}% of it free so far, and is kept to its pace: magpie sends this account nothing for {names} until {when}. Its other models still use it",
  "A usage window is at {n}%, past this account's {cap}% cap, which stops only the models chosen for it: magpie sends the requests for {names} to the other accounts until it renews, and this account's other models still use it",
  "The cap stops only the models chosen for it: this account's other models go on.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [420, 980, 1280]) {
    for (const lang of Object.keys(words)) {
      const w = words[lang], label = `${engine} ${width} ${lang}`;
      const open = async (t, name, own, use = idle, provider = "Codex") => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        const shot = async (as) => {
          if (!process.env.ARTIFACT_DIR || !page) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.waitForTimeout(250); // a menu fades in
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-${as}-cap-models.png`) });
        };
        t.after(async () => { await shot(name); await browser.close(); });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, own, use));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: provider }).first().click();
        await page.locator(provider === "Codex" ? ".editor .accts .acc .aq-w" : ".editor .accts .acc .key-cap-line").first().waitFor();
        return { page, errors, posts, shot };
      };
      const row = (page, id) => page.locator(`.editor .accts .acc[data-account-id="${id}"]`);
      const pill = (page, id = PAL) => row(page, id).locator("button.acap");
      const menu = (page) => page.locator(".proto-menu");
      const item = (page, name) => menu(page).locator(".pm-item").filter({ has: page.locator(".pm-name").getByText(name, { exact: true }) });
      const press = async (page, b) => {
        await b.scrollIntoViewIfNeeded();
        await b.click();
        await menu(page).waitFor();
      };
      const shut = async (page) => { await page.keyboard.press("Escape"); await menu(page).waitFor({ state: "detached" }); };
      const posted = async (posts, n) => {
        for (let i = 0; i < 60 && posts.length === n; i++) await new Promise((r) => setTimeout(r, 50));
        assert.equal(posts.length, n + 1, "one post");
        return posts.at(-1);
      };
      const tidy = async (page) => {
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "no page scroll sideways");
        const past = await page.evaluate(() => [...document.querySelectorAll(".editor .accts .acc, .editor .accts .acap, .editor .accts .acap-held, .proto-menu, .proto-menu .pm-item")].filter((e) => e.getBoundingClientRect().right > innerWidth + 1).map((e) => e.className));
        assert.deepEqual(past, [], "past the window's edge");
      };

      test(`${label}: Stops is there only once a cap or Keep pace is set, on both menus`, async (t) => {
        const { page, errors, posts } = await open(t, "row", { accountCaps: { [pal]: 80 }, accountCapModels: { [ME]: ["gpt-5.5"] } });
        // me has no cap: neither menu says it, though a list was kept from one
        assert.equal(await pill(page, ME).textContent(), w.none);
        await row(page, ME).hover();
        await row(page, ME).locator(".acc-more").click(); // a pill with nothing set is under ⋯
        await press(page, pill(page, ME));
        assert.equal(await item(page, w.stops).count(), 0);
        await shut(page);
        await press(page, row(page, ME).locator('.aq-set[role="button"]').first());
        assert.equal(await item(page, w.stops).count(), 0);
        // Keep pace alone is one of the account's caps
        await item(page, w.pace).click();
        assert.deepEqual(await posted(posts, 0), { to: "windowcap", id: "codex", account: ME, window: "5 hours", pace: true });
        await row(page, ME).locator(".aq-paced").waitFor();
        await press(page, row(page, ME).locator('.aq-set[role="button"]').first());
        assert.equal(await item(page, w.stops).locator(".pm-note").textContent(), "GPT-5.5");
        await shut(page);
        await press(page, pill(page, ME));
        assert.equal(await item(page, w.stops).count(), 1);
        await shut(page);
        // the friend's cap stops every model
        assert.equal(await pill(page).textContent(), w.cap);
        await press(page, pill(page));
        assert.equal(await item(page, w.stops).locator(".pm-note").textContent(), w.all);
        await shut(page);
        await press(page, row(page, PAL).locator('.aq-set[role="button"]').nth(1));
        assert.equal(await item(page, w.stops).locator(".pm-note").textContent(), w.all);
        assert.deepEqual(errors, []);
      });

      test(`${label}: the models are ticked in the app's menu, posted once, and all of them again`, async (t) => {
        const { page, errors, posts, shot } = await open(t, "set", { accountCaps: { [pal]: 80 } }, past);
        await press(page, pill(page));
        await tidy(page);
        await shot("cap-menu");
        await item(page, w.stops).click();
        await item(page, "GPT-6.3 Astra").waitFor();
        assert.equal(await page.locator(".editor select").count(), 0);
        // what the provider offers, none it has switched off
        assert.deepEqual(await menu(page).locator(".pm-name").allTextContents(), [w.all, ...MODELS.map(([, name]) => name)]);
        assert.deepEqual(await menu(page).locator(".pm-item.on .pm-name").allTextContents(), [w.all]);
        await menu(page).locator("input").fill("astra");
        assert.deepEqual(await menu(page).locator(".pm-item:visible .pm-name").allTextContents(), ["GPT-6.3 Astra"]);
        await item(page, "GPT-6.3 Astra").click();
        await tidy(page);
        await menu(page).locator("input").fill("");
        await shot("models-menu");
        assert.equal(posts.length, 0, "posted before it closed");
        await shut(page);
        assert.deepEqual(await posted(posts, 0), { to: "accountcap", id: "codex", account: PAL, capModels: ["gpt-6.3-astra"] });
        await page.getByText(w.said, { exact: true }).first().waitFor();
        await page.waitForFunction(([id, s]) => document.querySelector(`.editor .acc[data-account-id="${id}"] .acap`)?.textContent === s, [PAL, w.one]);
        assert.ok((await pill(page).getAttribute("title")).includes(w.title), await pill(page).getAttribute("title"));
        assert.match(await row(page, PAL).locator(".acap-held").textContent(), w.held);
        assert.match(await row(page, PAL).locator(".acap-held").getAttribute("title"), w.why);
        await tidy(page);
        await shot("held");

        // a second one, then the menu closed with nothing changed: no post
        await press(page, pill(page));
        assert.equal(await item(page, w.stops).locator(".pm-note").textContent(), "GPT-6.3 Astra");
        await item(page, w.stops).click();
        await item(page, "GPT-5.5").click();
        await shut(page);
        assert.deepEqual((await posted(posts, 1)).capModels.sort(), ["gpt-5.5", "gpt-6.3-astra"]);
        await page.waitForFunction(([id, s]) => document.querySelector(`.editor .acc[data-account-id="${id}"] .acap`)?.textContent === s, [PAL, w.two]);
        await press(page, pill(page));
        assert.equal(await item(page, w.stops).locator(".pm-note").textContent(), w.n);
        await item(page, w.stops).click();
        assert.deepEqual((await menu(page).locator(".pm-item.on .pm-name").allTextContents()).sort(), ["GPT-5.5", "GPT-6.3 Astra"]);
        await shut(page);
        await page.waitForTimeout(200);
        assert.equal(posts.length, 2, "posted with nothing changed");

        // and every model again
        await press(page, pill(page));
        await item(page, w.stops).click();
        await item(page, w.all).click();
        assert.deepEqual((await posted(posts, 2)).capModels, []);
        await page.waitForFunction(([id, s]) => document.querySelector(`.editor .acc[data-account-id="${id}"] .acap`)?.textContent === s, [PAL, w.cap]);
        assert.match(await row(page, PAL).locator(".acap-held").textContent(), w.whole);
        assert.deepEqual(errors, []);
      });

      test(`${label}: a held account names the models that wait, a model gone from the list by its id`, async (t) => {
        // the Astra week counts Astra alone, and 5.5 isn't of it; the model
        // gone is on no window's list, and ticked in the menu by its id
        const use = () => both([hours(20), week(10)], [hours(20, { forModels: MODELS.map(([id]) => id) }), week(82, { name: "Astra week", capId: "astra week", forModels: ["gpt-6.3-astra"] })]);
        const { page, errors, posts } = await open(t, "names", { accountCaps: { [pal]: 80 }, accountCapModels: { [pal]: ["gpt-6.3-astra", "gpt-5.5", "gone-model"] } }, use);
        await row(page, PAL).locator(".acap-held").waitFor();
        assert.match(await row(page, PAL).locator(".acap-held").textContent(), w.held);
        await press(page, pill(page));
        await item(page, w.stops).click();
        assert.deepEqual(await menu(page).locator(".pm-item.on .pm-name").allTextContents(), ["GPT-6.3 Astra", "GPT-5.5", "gone-model"]);
        await item(page, "GPT-5.5").click();
        await shut(page);
        assert.deepEqual((await posted(posts, 0)).capModels, ["gpt-6.3-astra", "gone-model"]);
        // none of those chosen is counted by the window past the cap
        const other = await open(t, "none-held", { accountCaps: { [pal]: 80 }, accountCapModels: { [pal]: ["gpt-5.5"] } }, use);
        assert.equal(await row(other.page, PAL).locator(".acap-held").count(), 0);
        // ahead of its pace, for the one model
        const now = Date.now(), ahead = () => both([hours(20), week(10)], [hours(70, { startsAt: new Date(now - 2 * H).toISOString(), resetsAt: new Date(now + 3 * H).toISOString(), aheadUntil: new Date(now + 1.6 * H).toISOString(), paceFree: 31 }), week(10)]);
        const paced = await open(t, "ahead", { accountWindowPaces: { [pal]: { "5 hours": true } }, accountCapModels: { [pal]: ["gpt-6.3-astra"] } }, ahead);
        await row(paced.page, PAL).locator(".acap-held").waitFor();
        assert.equal(await row(paced.page, PAL).locator(".acap-held").textContent(), w.ahead);
        // the share free so far is the one routing goes by, not the time gone (40%)
        const why = await row(paced.page, PAL).locator(".acap-held").getAttribute("title");
        assert.ok(why.includes("70%") && why.includes("31%") && !why.includes("40%"), why);
        await tidy(paced.page);
        assert.deepEqual([...errors, ...other.errors, ...paced.errors], []);
      });

      // a cap on Claude's usage credits is money: past it no model goes on,
      // whichever the account's own cap stops
      test(`${label}: a cap on the usage credits holds every model, the list or not`, async (t) => {
        const credits = (used) => ({ name: "Usage credits", capId: "usage credits", used, resetsAt: inHours(240), aside: true, extra: true, capped: true, ownCap: true });
        const spent = { [pal]: { "usage credits": 40 } }, list = { [pal]: ["gpt-6.3-astra"] };
        // alone: nothing for the list to stop, so it isn't offered
        const alone = await open(t, "credits", { accountWindowCaps: spent, accountCapModels: list }, () => both([hours(20), week(10)], [hours(20), week(10), credits(60)]));
        await row(alone.page, PAL).locator(".acap-held").waitFor();
        assert.match(await row(alone.page, PAL).locator(".acap-held").textContent(), w.whole);
        await press(alone.page, pill(alone.page));
        await item(alone.page, "80%").waitFor();
        assert.equal(await item(alone.page, w.stops).count(), 0);
        await tidy(alone.page);
        // beside the account's own, held too: still every model
        const beside = await open(t, "credits-and-own", { accountCaps: { [pal]: 80 }, accountWindowCaps: spent, accountCapModels: list }, () => both([hours(20), week(10)], [hours(20), week(82), credits(60)]));
        await row(beside.page, PAL).locator(".acap-held").waitFor();
        assert.match(await row(beside.page, PAL).locator(".acap-held").textContent(), w.whole);
        await press(beside.page, pill(beside.page));
        await item(beside.page, w.stops).waitFor();
        await tidy(beside.page);
        // and under its own cap, the account's stops the one model
        const under = await open(t, "credits-under", { accountCaps: { [pal]: 80 }, accountWindowCaps: spent, accountCapModels: list }, () => both([hours(20), week(10)], [hours(20), week(82), credits(30)]));
        await row(under.page, PAL).locator(".acap-held").waitFor();
        assert.match(await row(under.page, PAL).locator(".acap-held").textContent(), w.held);
        assert.deepEqual([...alone.errors, ...beside.errors, ...under.errors], []);
      });

      test(`${label}: a key held for one model says it and isn't dimmed; every string is translated`, async (t) => {
        const { page, errors } = await open(t, "key", {}, idle, "Relay");
        assert.equal(await row(page, "k1").locator(".key-cap-line").textContent(), w.key);
        assert.equal(await row(page, "k2").locator(".key-cap-line").textContent(), w.keyAll);
        assert.deepEqual(await page.evaluate(() => ["k1", "k2"].map((id) => document.querySelector(`.editor .acc[data-account-id="${id}"]`).classList.contains("resting"))), [false, true]);
        assert.equal(await pill(page, "k1").textContent(), w.one);
        await press(page, pill(page, "k1"));
        await item(page, w.stops).click();
        // few enough to be read at a glance: no search
        assert.equal(await menu(page).locator("input").count(), 0);
        assert.deepEqual(await menu(page).locator(".pm-item.on .pm-name").allTextContents(), ["Model B"]);
        await tidy(page);
        if (lang === "zh") assert.deepEqual(await page.evaluate((keys) => Object.keys(I18N).flatMap((l) => keys.filter((k) => !I18N[l][k]).map((k) => l + ": " + k)), NEW), []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
