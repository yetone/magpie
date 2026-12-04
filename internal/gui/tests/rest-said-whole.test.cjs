// Run with Node's test runner and Playwright on the module path; see README.md.
// What the vendor said about a rest or a limit notice is read whole
// (Zhenbao TONG on Discord, 12-02: agy-cli's account row cut it at
// "Individual quota rea…", and hovering didn't show the rest), and it
// doesn't make the row tall (canlee886 on X, 12-04: agy's "Third-party
// quota reached. Please switch to Gemini models…" beside each model's
// chip). With a mouse each rest's line is its chip (and Try now) alone,
// and resting on it, or a key reaching it, shows the words whole in the
// app's card (settingshints.js), with what the rest means and what Try
// now does, and no native title doubles it. A touch screen keeps the
// words in place, cut nowhere. Three models' notices on an agy-cli
// account and a key's rest with its Try now, in every language, both
// engines, at 1100px and 420px.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// the stored words as the row showed them, with agy's own notice
// (internal/gateway/agy_quota_test.go) after "rea…"
const AGY = "Antigravity (local agy CLI): agy bridge: Antigravity quota reached: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 26h53m41s.";
// canlee886's screenshot: one such sentence for each Claude model
const THIRD = (h) => `agy bridge: Antigravity quota reached: Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in ${h}.`;
const SONNET = THIRD("132h45m20s"), OPUS = THIRD("81h29m28s");
const RELAY = "Rate limit reached for gpt-6-astra in organization org-7f3k2m on tokens per min (TPM): Limit 30000, Used 29871, Requested 2048. Please try again in 3m12s. Visit https://platform.example.com/account/rate-limits to learn more.";
const USER = "zb@gmail.com";
const at = new Date(Date.now() - 3 * 3600e3).toISOString();
const until = new Date(Date.now() + 27 * 3600e3).toISOString();
const back = new Date(Date.now() + 3 * 60e3).toISOString();

const agy = () => ({
  id: "agy-cli", name: "Antigravity (local agy CLI)", icon: "generic", chat: "plugin://agy-cli/v1", responses: "", anthropic: "", catalog: "", routing: "smart",
  models: ["gemini-3.8-flash", "claude-sonnet-5-5", "claude-opus-5-5"].map((id) => ({ id, name: "", on: true })), agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "",
  account: { agent: "agy-cli", agentName: "Antigravity (local agy CLI)", user: USER, builtin: "agy-cli", agyOn: USER,
    logins: [{ user: USER, active: true, on: true }] },
  accountRests: {
    [USER]: [
      { why: "quota", status: 429, until, at, key: `agy-cli@${USER}/gemini-3.8-flash`, model: "gemini-3.8-flash", notice: true, error: AGY },
      { why: "quota", rate: true, status: 429, until, at, key: `agy-cli@${USER}/claude-sonnet-5-5`, model: "claude-sonnet-5-5", notice: true, error: SONNET },
      { why: "quota", rate: true, status: 429, until, at, key: `agy-cli@${USER}/claude-opus-5-5`, model: "claude-opus-5-5", notice: true, error: OPUS },
    ],
  },
});
const relay = () => ({
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-astra", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [{ id: "aaaaaaaaaa", name: "One", masked: "sk-…one", on: true, active: true, rest: { why: "rate", status: 429, until: back, at, key: "relay#aaaaaaaaaa", by: "cooldown", error: RELAY } }],
});

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const providers = { providers: [agy(), relay()], presets: [], excluded: [], gateway: { running: true, window: true },
    plugins: [{ id: "agy-cli", pid: "agy-cli", name: "Antigravity (local agy CLI)", icon: "generic", spec: "@magpie-community/opencode-agy-cli-auth", signedIn: true, models: 1 }] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/login/usage") return json({});
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const LANGS = ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: the vendor's words about a rest are read whole in its card, not on the row`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1100, 420]) {
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const card = page.locator(".set-hint");
        // the line is its chip's height, its words out of sight but there
        // for a screen reader, no native title, nothing scrolls sideways
        const calm = async (row, line, said) => {
          const chip = line.locator(".key-rest"), cb = await chip.boundingBox(), lb = await line.boundingBox(), rb = await row.boundingBox();
          assert.ok(await chip.isVisible() && cb.width > 0 && cb.x + cb.width <= rb.x + rb.width + 1, `${width}px: the rest went missing`);
          // its chip, or its Try now beside it
          const tall = Math.max(cb.height, await line.locator(".key-unrest").count() ? (await line.locator(".key-unrest").boundingBox()).height : 0);
          assert.ok(lb.height <= tall + 2, `${width}px: the line is taller than its chip (${lb.height} vs ${tall})`);
          assert.equal(await line.locator(".key-rest-said").textContent(), said);
          const sb = await line.locator(".key-rest-said").boundingBox();
          assert.ok(!sb || sb.width <= 1 && sb.height <= 1, `${width}px: the words are on the row (${JSON.stringify(sb)})`);
          assert.equal(await chip.getAttribute("title"), null, "a native title doubles the card");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, `no sideways scroll at ${width}px`);
        };
        // the card says each line whole, in the window, clear of its line
        const whole = async (line, lines) => {
          await page.locator(".set-hint.on").waitFor();
          await page.waitForFunction((want) => [...document.querySelectorAll(".set-hint.on > p")].map((p) => p.textContent).join("\n") === want, lines.join("\n"), { timeout: 5000 })
            .catch(async () => assert.deepEqual(await card.locator("p").allTextContents(), lines));
          const cut = await card.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, tall: e.scrollHeight - e.clientHeight }));
          assert.ok(cut.over <= 1 && cut.tall <= 1, `${width}px: the card is cut (${JSON.stringify(cut)})`);
          const kb = await card.boundingBox(), lb = await line.boundingBox();
          assert.ok(kb.x >= 0 && kb.x + kb.width <= width && kb.y >= 0 && kb.y + kb.height <= 800, `${width}px: the card leaves the window (${JSON.stringify(kb)})`);
          assert.ok(kb.y >= lb.y + lb.height - 1 || kb.y + kb.height <= lb.y + 1, `${width}px: the card covers its line`);
        };
        // agy-cli's account, three models' quota notices (canlee886's two among them)
        await page.goto("http://magpie.test/?view=providers");
        const resets = await tr("The gateway asks it again; this shows until the limit resets");
        await page.locator(".row.provider", { hasText: "Antigravity (local agy CLI)" }).first().click();
        const acc = page.locator(`.editor .accts .acc[data-account-id="${USER}"]`);
        await acc.locator(".key-rest-line").first().waitFor();
        const lines = acc.locator(".key-rest-line");
        assert.equal(await lines.count(), 3);
        const saids = [AGY, SONNET, OPUS];
        for (let i = 0; i < 3; i++) {
          assert.ok((await lines.nth(i).locator(".key-rest").textContent()).startsWith(["gemini-3.8-flash", "claude-sonnet-5-5", "claude-opus-5-5"][i] + " 429 "));
          await calm(acc, lines.nth(i), saids[i]);
        }
        // each line as tall as its chip (a long one wraps in its chip on a
        // narrow row), so the three stack close: nothing between them
        const bs = [];
        for (let i = 0; i < 3; i++) bs.push(await lines.nth(i).boundingBox());
        const sum = bs.reduce((n, b) => n + b.height, 0), span = bs[2].y + bs[2].height - bs[0].y;
        assert.ok(span <= sum + 2 * 6, `${width}px: the three notices take ${span}px for ${sum}px of chips`);
        // resting on a chip: its own model's words, whole
        await lines.nth(1).locator(".key-rest").hover();
        await whole(lines.nth(1), [SONNET, resets]);
        await lines.nth(2).locator(".key-rest").hover();
        await whole(lines.nth(2), [OPUS, resets]);
        // the pointer gone: the card goes
        await page.mouse.move(width - 2, 790);
        await page.waitForFunction(() => !document.querySelector(".set-hint.on"));
        // a key reaching the chip (a notice has no Try now to stop on)
        await lines.nth(0).locator(".key-rest").focus();
        await page.keyboard.press("Shift+Tab");
        await page.keyboard.press("Tab");
        assert.equal(await lines.nth(0).locator(".key-rest").evaluate((e) => e === document.activeElement), true, "Tab didn't come back to the chip");
        await whole(lines.nth(0), [AGY, resets]);

        // a key's rest, with its Try now
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).first().click();
        const key = page.locator('.acc[data-account-id="aaaaaaaaaa"]');
        await key.locator(".key-rest-line").waitFor();
        const line = key.locator(".key-rest-line");
        await calm(key, line, RELAY);
        const go = line.locator(".key-unrest"), gb = await go.boundingBox(), rb = await key.boundingBox();
        assert.ok(await go.isVisible() && gb.x + gb.width <= rb.x + rb.width + 1, `${width}px: Try now went off its row`);
        assert.equal(await go.getAttribute("title"), null, "a native title doubles the card");
        await line.locator(".key-rest").hover();
        await whole(line, [RELAY, await tr("The gateway passes this key over until then, and tries the next one"), await tr("Ends the rest: the next request asks it again. Refused again, it rests again.")]);
        assert.deepEqual(errors, []);
        await page.context().close();
      }
    });
  }
}

// a touch screen has no hover: the words stay on the row, whole, and what
// the rest means isn't drawn there (Chromium: WebKit's Playwright has no
// mobile emulation)
test("chromium: on a touch screen the vendor's words stay on the row, whole", { skip: process.env.BROWSER === "webkit" }, async (t) => {
  const browser = await chromium.launch({ channel: "chromium" });
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width: 420, height: 800 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve("zh"));
  await page.goto("http://magpie.test/?view=providers");
  assert.equal(await page.evaluate(() => matchMedia("(hover: hover)").matches), false, "the screen has hover");
  await page.locator(".row.provider", { hasText: "Antigravity (local agy CLI)" }).first().click();
  const acc = page.locator(`.editor .accts .acc[data-account-id="${USER}"]`);
  await acc.locator(".key-rest-line").first().waitFor();
  const s = acc.locator(".key-rest-line").nth(1).locator(".key-rest-said");
  assert.equal(await s.textContent(), SONNET);
  assert.ok(await s.isVisible());
  const cut = await s.evaluate((e) => ({ over: e.scrollWidth - e.clientWidth, tall: e.scrollHeight - e.clientHeight, style: getComputedStyle(e).textOverflow }));
  assert.ok(cut.over <= 1 && cut.tall <= 1 && cut.style !== "ellipsis", `the words are cut (${JSON.stringify(cut)})`);
  assert.equal(await acc.locator(".key-rest-why").first().isVisible(), false);
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0);
  assert.deepEqual(errors, []);
});
