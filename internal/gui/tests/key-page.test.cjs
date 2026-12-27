const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

// zytszone on X: magpie shared with a whole department, whose people can't
// be given the admin's app. Each opens the gateway's /me with their own
// gateway key and sees that key's limits, usage and models, and the setup
// for Claude Code, Codex and an OpenAI-compatible client with the address
// they opened it at. The page is the gateway's own file
// (internal/gateway/keypage.html), served as the gateway serves it, under
// its Content-Security-Policy; its data is a fixture that answers only the
// key sent as Authorization, never in the address.
const html = fs.readFileSync(path.resolve(__dirname, "../../gateway/keypage.html"), "utf8");
const CSP = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";
const KEY = "sk-magpie-alice-0123456789";
const BASE = "http://gw.test:3999";
const ME = {
  name: "Alice", readOnly: false, version: "dev",
  limits: [{ period: "day", start: "2026-10-30T00:00:00Z", reset: "2026-10-31T00:00:00Z", calls: 4, tokens: 750, cost: 0, tokenLimit: 1000, tokensLeft: 250, costLeft: 0, spent: false }],
  usage: {
    today: { calls: 4, errors: 0, input: 600, output: 150, cache_read: 0, cache_write: 0, cost: 0.12, unpriced: 0 },
    "7d": { calls: 9, errors: 0, input: 1200, output: 300, cache_read: 0, cache_write: 0, cost: 0.3, unpriced: 0 },
    "30d": { calls: 20, errors: 1, input: 3000, output: 700, cache_read: 500, cache_write: 0, cost: 0.8, unpriced: 0 },
  },
  topModels: [{ id: "m2", calls: 12, errors: 0, input: 2000, output: 500, cache_read: 0, cache_write: 0, cost: 0.5, unpriced: 0 }],
  models: [{ id: "plan/m1", label: "m1 · Plan" }, { id: "plan/m2", label: "m2 · Plan" }],
};
const TITLE = { en: "Your gateway key", zh: "你的网关密钥", "zh-TW": "你的閘道金鑰", ja: "あなたのゲートウェイキー", de: "Ihr Zugangsschlüssel" };
const LOCALE = { en: "en-US", zh: "zh-CN", "zh-TW": "zh-TW", ja: "ja-JP", de: "de-DE" };

async function open(engine, lang, me = ME) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 390, height: 844 }, locale: LOCALE[lang], reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(6000);
  page.setDefaultNavigationTimeout(60000);
  const seen = { urls: [], errors: [] };
  page.on("pageerror", (e) => seen.errors.push(e.message));
  page.on("request", (r) => seen.urls.push(r.url()));
  await page.route("**/*", (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/me") return route.fulfill({ contentType: "text/html; charset=utf-8", headers: { "Content-Security-Policy": CSP }, body: html });
    if (url.pathname === "/v1/magpie/me") {
      if (url.searchParams.has("key")) return route.fulfill({ status: 400, json: {} });
      if (req.headers().authorization !== "Bearer " + KEY) return route.fulfill({ status: 401, json: { error: { message: "no" } } });
      return route.fulfill({ json: me });
    }
    return route.fulfill({ status: 404, body: "" });
  });
  await page.goto(BASE + "/me");
  return { browser, page, seen };
}

const signIn = async (page, key) => {
  await page.fill("#key", key);
  await page.click("#go");
};
const snippet = (page) => page.locator("#snip pre").first().textContent();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a key's holder sees their own key and its setup`, async (t) => {
      const { browser, page, seen } = await open(engine, lang);
      t.after(() => browser.close());
      assert.equal(await page.locator("#signin h1").textContent(), TITLE[lang]);
      // a wrong key is told so, in the page's language, and shows nothing
      await signIn(page, "sk-magpie-wrong");
      await page.locator("#err").waitFor();
      const err = await page.locator("#err").textContent();
      assert.ok(err.length > 10, err);
      if (lang !== "en") assert.doesNotMatch(err, /enabled gateway key/);
      assert.equal(await page.locator("#info").isHidden(), true);
      await signIn(page, KEY);
      await page.locator("#info").waitFor();
      assert.equal(await page.locator("#name").textContent(), "Alice");
      assert.equal(await page.locator("#key").inputValue(), "", "the key is taken out of the field");
      // its limit, with how much is used
      assert.equal(await page.locator("#limits .bar").count(), 1);
      assert.equal(await page.locator("#limits .bar").getAttribute("aria-valuenow"), "75");
      // its usage: three periods
      assert.equal(await page.locator("#stats .stat").count(), 3);
      assert.match(await page.locator("#top").textContent(), /m2/);
      // the model it called most is picked; the setup has the address it
      // was opened at and a placeholder, not the key
      assert.equal(await page.locator('#models button[aria-checked="true"]').getAttribute("data-id"), "plan/m2");
      let s = await snippet(page);
      const claude = JSON.parse(s);
      assert.equal(claude.env.ANTHROPIC_BASE_URL, BASE);
      assert.equal(claude.env.ANTHROPIC_MODEL, "plan/m2");
      assert.equal(claude.env.ANTHROPIC_AUTH_TOKEN, "YOUR_GATEWAY_KEY");
      await page.check("#withKey");
      assert.equal(JSON.parse(await snippet(page)).env.ANTHROPIC_AUTH_TOKEN, KEY);
      // Codex: its provider at /v1, the picked model
      await page.click('#tabs [data-tab="codex"]');
      await page.click('#models [data-id="plan/m1"]');
      s = await snippet(page);
      assert.match(s, /^model = "plan\/m1"\nmodel_provider = "magpie"\n/);
      assert.match(s, /base_url = "http:\/\/gw\.test:3999\/v1"/);
      assert.match(s, /wire_api = "responses"/);
      assert.match(s, new RegExp(`experimental_bearer_token = "${KEY}"`));
      // the header Codex offers its image tool for, in magpie's own table
      assert.match(s, /\n\[model_providers\.magpie\]\n(?:[^\n[]+\n)*http_headers = \{ "x-openai-actor-authorization" = "magpie" \}$/);
      await page.click('#tabs [data-tab="openai"]');
      assert.deepEqual(await page.locator("#snip .kv code").allTextContents(), [BASE + "/v1", KEY, "plan/m1"]);
      await page.click('#tabs [data-tab="curl"]');
      assert.match(await snippet(page), /curl http:\/\/gw\.test:3999\/v1\/chat\/completions/);
      // filtering the models
      await page.fill("#filter", "m1");
      assert.equal(await page.locator("#models button").count(), 1);
      // nothing sideways at a phone's width
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      // a reload in the tab keeps it; Forget takes it away
      await page.reload();
      await page.locator("#info").waitFor();
      await page.click("#forget");
      await page.locator("#signin").waitFor();
      assert.equal(await page.evaluate(() => sessionStorage.getItem("magpie-key")), null);
      await page.reload();
      await page.locator("#signin").waitFor();
      assert.equal(await page.locator("#info").isHidden(), true);
      // the key never went in an address
      assert.deepEqual(seen.urls.filter((u) => u.includes("alice") || u.includes("key=")), []);
      assert.deepEqual(seen.errors, []);
    });
  }

  // strinah on Discord: picking claude/claude-opus-5 wrote it into every
  // tier too, so Claude Code's haiku asks and /model's sonnet ran on Opus.
  // The pick is ANTHROPIC_MODEL alone; each tier is the gateway's model of
  // its family for the key, and a tier it has none for is left out.
  test(`${engine}: the pick is the main model, the tiers keep their families`, async (t) => {
    const me = {
      ...ME, topModels: [],
      models: [{ id: "claude/claude-opus-5", label: "Opus 5" }, { id: "claude/claude-sonnet-5", label: "Sonnet 5" }, { id: "claude/claude-haiku-4-5", label: "Haiku 4.5" }, { id: "plan/m1", label: "m1" }],
      tiers: { opus: "claude/claude-opus-5", sonnet: "claude/claude-sonnet-5", haiku: "claude/claude-haiku-4-5" },
    };
    const { browser, page, seen } = await open(engine, "en", me);
    t.after(() => browser.close());
    await signIn(page, KEY);
    await page.locator("#info").waitFor();
    const tiers = { ANTHROPIC_DEFAULT_OPUS_MODEL: "claude/claude-opus-5", ANTHROPIC_DEFAULT_SONNET_MODEL: "claude/claude-sonnet-5", ANTHROPIC_DEFAULT_HAIKU_MODEL: "claude/claude-haiku-4-5" };
    for (const pick of ["claude/claude-opus-5", "plan/m1", "claude/claude-haiku-4-5"]) {
      await page.click(`#models [data-id="${pick}"]`);
      const env = JSON.parse(await snippet(page)).env;
      assert.deepEqual(env, { ANTHROPIC_BASE_URL: BASE, ANTHROPIC_AUTH_TOKEN: "YOUR_GATEWAY_KEY", ANTHROPIC_MODEL: pick, ...tiers }, pick);
    }
    // a key with no Claude of a family gets no tier for it
    await browser.close();
    const two = await open(engine, "en", { ...me, tiers: { opus: "claude/claude-opus-5" } });
    t.after(() => two.browser.close());
    await signIn(two.page, KEY);
    await two.page.locator("#info").waitFor();
    await two.page.click('#models [data-id="plan/m1"]');
    const env = JSON.parse(await snippet(two.page)).env;
    assert.deepEqual(Object.keys(env).filter((k) => k.startsWith("ANTHROPIC_DEFAULT_")), ["ANTHROPIC_DEFAULT_OPUS_MODEL"]);
    assert.equal(env.ANTHROPIC_MODEL, "plan/m1");
    assert.deepEqual(seen.errors, []);
    assert.deepEqual(two.seen.errors, []);
  });

  // Where the gateway says the plain name gets the row's model (plain;
  // claude in Claude Code's tab, codex in Codex's), every tab writes that, so a copied setup goes
  // on working once another provider serves the model. A row without one
  // writes its own id: another provider's, picked as such.
  test(`${engine}: a setup names the model by the name the gateway gave it`, async (t) => {
    const me = {
      ...ME, topModels: [],
      models: [
        { id: "company/claude-sonnet-5", label: "Sonnet 5", plain: "claude-sonnet-5", claude: "claude-sonnet-5", codex: "claude-sonnet-5" },
        { id: "newplan/claude-sonnet-5", label: "Sonnet 5" },
        { id: "company/claude-opus-5", label: "Opus 5", plain: "claude-opus-5", codex: "claude-opus-5" },
        { id: "company/gpt-6", label: "GPT-6", plain: "gpt-6", claude: "gpt-6" },
      ],
      tiers: { sonnet: "claude-sonnet-5" },
    };
    const { browser, page, seen } = await open(engine, "en", me);
    t.after(() => browser.close());
    await signIn(page, KEY);
    await page.locator("#info").waitFor();
    for (const [id, plain, claude, codex] of [
      ["company/claude-sonnet-5", "claude-sonnet-5", "claude-sonnet-5", "claude-sonnet-5"],
      ["newplan/claude-sonnet-5", "newplan/claude-sonnet-5", "newplan/claude-sonnet-5", "newplan/claude-sonnet-5"],
      ["company/claude-opus-5", "claude-opus-5", "company/claude-opus-5", "claude-opus-5"],
      ["company/gpt-6", "gpt-6", "gpt-6", "company/gpt-6"],
    ]) {
      await page.click(`#models [data-id="${id}"]`);
      const wrote = {};
      for (const tab of ["claude", "codex", "openai", "curl"]) {
        await page.click(`#tabs [data-tab="${tab}"]`);
        if (tab === "openai") wrote[tab] = await page.locator("#snip .kv code").last().textContent();
        else {
          const s = await snippet(page);
          wrote[tab] = tab === "claude" ? JSON.parse(s).env.ANTHROPIC_MODEL : s.match(tab === "codex" ? /^model = "([^"]+)"/ : /"model":"([^"]+)"/)[1];
        }
      }
      assert.deepEqual(wrote, { claude, codex, openai: plain, curl: plain }, id);
      // the list says which provider's it is, as before
      assert.equal(await page.locator('#models button[aria-checked="true"] .mono').textContent(), id);
    }
    assert.deepEqual(seen.errors, []);
  });

  // Oranguice on X (#8362): $50 in total for one model and $50 for another
  // were two bars both headed "total", untranslated. Each limit is named
  // as the Gateway page names it, its window and the models it counts,
  // with several listed under it, in every language, at a phone's width.
  // no hyphen, so nothing but overflow-wrap breaks it
  const LONG = "openrouter/qwen/qwen3.5_coder_480b_a35b_instruct_turbo_preview_20261101";
  // as keyInfo sends them: a total started when it was set, its reset a
  // century on; an account's window with no account and no reset read
  const SCOPED = [
    { period: "total", start: "2026-11-30T06:21:25Z", reset: "2126-11-30T06:21:25Z", calls: 3, tokens: 0, cost: 12.5, costLimit: 50, costLeft: 37.5, tokensLeft: 0, spent: false, models: ["plan/m1"] },
    { period: "total", start: "2026-11-30T06:21:25Z", reset: "2126-11-30T06:21:25Z", calls: 9, tokens: 0, cost: 50, costLimit: 50, costLeft: 0, tokensLeft: 0, spent: true, models: [LONG] },
    { period: "day", start: "2026-10-30T00:00:00Z", reset: "2026-10-31T00:00:00Z", calls: 1, tokens: 100, cost: 0, tokenLimit: 1000, tokensLeft: 900, costLeft: 0, spent: false, models: ["plan/m1", "plan/m2", "gemini/*"] },
    { period: "account", start: "2026-11-30T06:21:25Z", reset: "0001-01-01T00:00:00Z", calls: 0, tokens: 0, cost: 0, tokenLimit: 1000, tokensLeft: 1000, costLeft: 0, spent: false, accountWindow: "5h", resetUnknown: true },
  ];
  const NAMED = {
    en: ["Total · plan/m1", "Total · " + LONG, "Daily · 3 models", "An account's 5h", "Used up", "Resets with the account's window"],
    zh: ["总额 · plan/m1", "总额 · " + LONG, "每天 · 3 个模型", "账号的 5h", "已用完", "随账号的周期重置"],
    "zh-TW": ["總額 · plan/m1", "總額 · " + LONG, "每天 · 3 個模型", "帳號的 5h", "已用完", "隨帳號的週期重設"],
    ja: ["合計 · plan/m1", "合計 · " + LONG, "毎日 · 3 件のモデル", "アカウントの 5h", "使い切りました", "アカウントの期間とともにリセット"],
    de: ["Insgesamt · plan/m1", "Insgesamt · " + LONG, "Täglich · 3 Modelle", "5h eines Kontos", "Aufgebraucht", "Zurückgesetzt mit dem Zeitraum des Kontos"],
  };
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: each limit says the models it counts`, async (t) => {
      const { browser, page, seen } = await open(engine, lang, { ...ME, limits: SCOPED });
      t.after(() => browser.close());
      await signIn(page, KEY);
      await page.locator("#info").waitFor();
      const [one, two, day, acct, spent, resets] = NAMED[lang];
      assert.deepEqual(await page.locator("#limits .limit strong").allTextContents(), [one, two, day, acct]);
      // the one used up says so without "until it resets": a total doesn't
      assert.deepEqual(await page.locator("#limits .tag.bad").allTextContents(), [spent]);
      // the three a limit counts are listed under it, the others list none
      assert.deepEqual(await page.locator("#limits .limit .of").allTextContents(), ["plan/m1, plan/m2, gemini/*"]);
      assert.equal(await page.locator("#limits .limit").nth(2).locator(".of").count(), 1);
      // a total says no reset (keyInfo's is a century away), the day says
      // its own, the account's window that it goes with the account's
      const notes = await Promise.all([0, 1, 2, 3].map((i) => page.locator("#limits .limit").nth(i).locator(".note").allTextContents()));
      assert.deepEqual(notes.map((n) => n.length), [0, 0, 1, 1]);
      assert.doesNotMatch(notes[2][0], /2126/);
      assert.equal(notes[3][0], resets);
      assert.equal(await page.locator("#limits .bar").count(), 4);
      // nothing sideways at a phone's width, the long model name included
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      for (const s of await page.locator("#limits .limit strong").all()) {
        const box = await s.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= 390, JSON.stringify(box));
      }
      assert.deepEqual(seen.errors, []);
    });
  }

  // pppuuu on Discord: a key that stops at 80% of an account's week shows
  // how near that week is to the stop, and one whose use can't be read
  // says so, as a full bar: it is refused until it can
  const STOPS = [
    { period: "account", start: "2026-11-28T00:00:00Z", reset: "2026-12-05T00:00:00Z", calls: 2, tokens: 10, cost: 0, tokensLeft: 0, costLeft: 0, spent: false, accountWindow: "Weekly", usedPct: 80, accountUsed: 40 },
    { period: "account", start: "2026-11-28T00:00:00Z", reset: "2026-12-05T00:00:00Z", calls: 2, tokens: 10, cost: 0, tokensLeft: 0, costLeft: 0, spent: true, stopped: true, accountWindow: "5h", usedPct: 50, accountUsedUnknown: true },
  ];
  const STOPPED = {
    en: ["Account 40% used, stops at 80%", "Stops at 50% of the account; its use can't be read now"],
    zh: ["账号已用 40%，到 80% 时停用", "账号用到 50% 时停用；现在读不到账号用量"],
    "zh-TW": ["帳號已用 40%，到 80% 時停用", "帳號用到 50% 時停用；現在讀不到帳號用量"],
    ja: ["アカウント 40% 使用済み、80% で停止", "アカウント 50% で停止。今は使用率を読めません"],
    de: ["Konto zu 40% genutzt, stoppt bei 80%", "Stoppt bei 50% des Kontos; Nutzung gerade nicht lesbar"],
  };
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: a key's stop at the account's use`, async (t) => {
      const { browser, page, seen } = await open(engine, lang, { ...ME, limits: STOPS });
      t.after(() => browser.close());
      await signIn(page, KEY);
      await page.locator("#info").waitFor();
      const bars = page.locator("#limits .bar");
      assert.equal(await bars.count(), 2);
      assert.equal(await bars.nth(0).getAttribute("aria-valuenow"), "50");
      assert.equal(await bars.nth(1).getAttribute("aria-valuenow"), "100");
      assert.deepEqual(await page.locator("#limits .limit .sub.num").allTextContents(), STOPPED[lang]);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      assert.deepEqual(seen.errors, []);
    });
  }

  test(`${engine}: a read-only key is shown its usage and no setup`, async (t) => {
    const { browser, page } = await open(engine, "en", { ...ME, readOnly: true, models: [], limits: [] });
    t.after(() => browser.close());
    await signIn(page, KEY);
    await page.locator("#info").waitFor();
    assert.equal(await page.locator("#setupBlock").isHidden(), true);
    assert.equal(await page.locator("#readOnly").isVisible(), true);
    assert.equal(await page.locator("#limits").textContent(), "No limit on this key.");
  });

  // the admin finds the page's address under the gateway keys, the one
  // other machines reach, and copies it: on a page opened from another
  // computer, the address it was opened at (KaCli on Discord)
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    test(`${engine} ${lang}: the gateway keys say where their holders look`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 390, height: 844 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(6000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", fixture(lang, "light", [], { lan: true, web: true }));
      await page.goto("http://magpie.test/?view=gateway");
      const line = page.locator("#gatewayKeys .gw-key-page");
      await line.waitFor();
      assert.equal(await line.locator("code").textContent(), "http://magpie.test/me");
      const text = await line.locator("span").first().textContent();
      if (lang === "en") assert.equal(text, "Key holders see their usage and setup at");
      else assert.notEqual(text, "Key holders see their usage and setup at");
      assert.equal(await line.locator("button.copy").count(), 1);
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: MAGPIE_PUBLIC_URL is the address given, and no keys gives none`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 1000, height: 800 }, reducedMotion: "reduce" });
    let page = await ctx.newPage();
    page.setDefaultTimeout(6000);
    page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", fixture("en", "light", [], { lan: true, web: true, publicURL: "https://ai.corp.example" }));
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gatewayKeys .gw-key-page").waitFor();
    assert.equal(await page.locator("#gatewayKeys .gw-key-page code").textContent(), "https://ai.corp.example/me");
    page = await ctx.newPage();
    await page.route("**/*", fixture("en", "light", [], { lan: true, web: true, keys: [] }));
    await page.goto("http://magpie.test/?view=gateway");
    await page.locator("#gatewayKeys .none").waitFor();
    assert.equal(await page.locator("#gatewayKeys .gw-key-page").count(), 0);
  });
}
