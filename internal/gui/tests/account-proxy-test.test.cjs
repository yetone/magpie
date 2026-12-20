// Run with Node's test runner and Playwright on the module path; see README.md.
// An account's or key's own proxy line has the same Test beside its address
// or saved proxy as a provider's picker (#10939): hidden for Provider's proxy
// and Direct, shown in Custom and Saved modes, on its line at 420px too. It
// sends /api/proxies/test only on a click ({custom, url, user, pass} for
// Custom, {id} for Saved), shows the latency and region or the failure in red
// in the line's own result slot (.proxy-out), clears it when the address,
// login, saved proxy or mode changes, translates server refusals, and focuses
// an empty Custom address without sending. Covers both account lines and key
// lines in every language, both engines, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const PASS = "p@ss:w/rd";
const BAD = "proxy must look like http://127.0.0.1:7890 or socks5://127.0.0.1:1080";
const proxies = [
  { id: "px1", name: "Tokyo", url: "http://10.0.0.1:8080" },
  { id: "px2", name: "Down", url: "socks5://10.0.0.9:1080" },
];
const codex = {
  id: "codex", name: "Codex", icon: "openai", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [
      { user: "me@example.com", plan: "PLUS", active: true, on: true },
      { user: "spare@example.com", plan: "PLUS", on: true },
    ],
  },
  proxy: "",
  accountProxies: { "me@example.com": "socks5://10.0.0.5:1080" },
};
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" },
  keyList: [
    { id: "aaaaaaaaaa", masked: "sk-…one", name: "Team", on: true },
    { id: "bbbbbbbbbb", masked: "sk-…two", name: "Spare", on: true },
  ],
  balanceToken: { takes: false, set: false },
  proxy: "",
  accountProxies: { aaaaaaaaaa: "@px1" },
};

function serve(lang, posts, urls) {
  const providers = { providers: [codex, relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const settings = { theme: "light", lang, proxy: "", proxySource: "off", proxies, version: "test", dir: "/test", lanURLs: [] };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    urls.push(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/proxies/test") {
      const b = req.postDataJSON();
      posts.push(b);
      if (b.id) return json(b.id === "px1" ? { ok: true, ms: 42, ip: "203.0.113.9", loc: "JP", at: 1 } : { ok: false, error: "connect: connection refused", at: 1 });
      if (b.url.startsWith("ftp:")) return json({ error: BAD }, 400);
      return json(b.pass === PASS ? { ok: true, ms: 37, ip: "203.0.113.8", loc: "JP", at: 1 } : { ok: false, error: "Proxy Authentication Required", at: 1 });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const japan = { en: "Japan", zh: "日本", "zh-TW": "日本", ja: "日本", de: "Japan", ko: "일본" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(japan)) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: an account's and a key's proxy line each have Test`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" })).newPage();
        t.after(() => browser.close());
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], urls = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, urls));
        await page.goto("http://magpie.test/?view=providers");

        const openEditor = async (name) => {
          await page.locator(".row.provider", { hasText: name }).first().click();
          const adv = page.locator(".editor details.advanced");
          await adv.waitFor({ state: "attached" });
          if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
          await page.locator(".editor .acct-proxy").first().waitFor();
        };
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);

        // --- Account proxy lines (Codex) ---
        await openEditor("Codex");
        const acc0 = page.locator('.editor .acct-proxy[data-user="me@example.com"]');
        const acc1 = page.locator('.editor .acct-proxy[data-user="spare@example.com"]');
        const t0 = acc0.locator("button.proxy-test");
        const t1 = acc1.locator("button.proxy-test");
        const out0 = acc0.locator(".proxy-out");
        const out1 = acc1.locator(".proxy-out");
        await t0.waitFor();
        await t1.waitFor({ state: "attached" });
        assert.equal(await t0.isVisible(), true, "Custom account line shows Test");
        assert.equal(await t1.isVisible(), false, "Provider's proxy account line hides Test");
        assert.equal(await out0.isVisible(), false, "result slot hidden at rest");
        assert.deepEqual(posts, [], "nothing sent before clicking Test");

        // Custom address + login apart, Test beside address on its line
        const addr0 = acc0.locator("input.proxy-url");
        const [u0, p0] = [acc0.locator(".proxy-login .proxy-credential").nth(0), acc0.locator(".proxy-login .proxy-credential").nth(1)];
        await addr0.fill("http://127.0.0.1:7890");
        await u0.fill("acctuser");
        await p0.fill(PASS);
        const [ab, tb] = [await addr0.boundingBox(), await t0.boundingBox()];
        assert(tb.x >= ab.x + ab.width && Math.abs(tb.y + tb.height / 2 - (ab.y + ab.height / 2)) <= 4,
          `account Test ${JSON.stringify(tb)} isn't beside address ${JSON.stringify(ab)}`);

        await t0.click();
        const okCustom = (await tr("Reachable, {ms} ms", { ms: 37 })) + " · " + japan[lang];
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-out')?.textContent === s, [okCustom]);
        assert.deepEqual(posts.at(-1), { custom: true, url: "http://127.0.0.1:7890", user: "acctuser", pass: PASS });
        assert(!urls.some((u) => u.includes("p%40ss") || u.includes(PASS)), "password never in URL");
        assert.equal(await out0.evaluate((e) => e.classList.contains("err")), false);
        assert.equal(await out1.isVisible(), false, "other account line untouched");

        // Editing login clears result; bad password shows red failure
        await p0.fill("wrong");
        await page.waitForFunction(() => document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-out')?.hidden === true);
        await t0.click();
        const authErr = await tr("Unreachable: {error}", { error: "Proxy Authentication Required" });
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-out')?.textContent === s, [authErr]);
        assert.equal(await out0.evaluate((e) => e.classList.contains("err")), true);

        // Server refusal translated
        await addr0.fill("ftp://127.0.0.1:21");
        await page.waitForFunction(() => document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-out')?.hidden === true);
        await t0.click();
        const badErr = await tr("Unreachable: {error}", { error: await tr(BAD) });
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-out')?.textContent === s, [badErr]);

        // Empty address focuses input and sends nothing
        await addr0.fill("");
        const sentBefore = posts.length;
        await t0.click();
        await page.waitForFunction(() => document.activeElement === document.querySelector('.editor .acct-proxy[data-user="me@example.com"] .proxy-url'));
        assert.equal(posts.length, sentBefore);

        // Switching to Direct hides Test and clears result
        await acc0.locator(".proxy-mode .opt").nth(1).click();
        assert.equal(await t0.isVisible(), false, "Direct hides Test");
        assert.equal(await out0.isVisible(), false);

        const over1 = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over1 <= 0, `Codex editor scrolls sideways by ${over1}px`);

        // Close Codex editor (confirming discard of edits) and open Relay (multi-key)
        await page.locator(".editor .bar button", { hasText: await tr("Cancel") }).click();
        await page.locator("dialog.action-confirm button.danger-fill").click();
        await page.locator(".editor").waitFor({ state: "detached" });

        // --- Provider key proxy lines (Relay) ---
        await openEditor("Relay");
        const key0 = page.locator('.editor .acct-proxy[data-key="aaaaaaaaaa"]');
        const key1 = page.locator('.editor .acct-proxy[data-key="bbbbbbbbbb"]');
        const kt0 = key0.locator("button.proxy-test");
        const kt1 = key1.locator("button.proxy-test");
        const kout0 = key0.locator(".proxy-out");
        await kt0.waitFor();
        await kt1.waitFor({ state: "attached" });
        assert.equal(await kt0.isVisible(), true, "Saved key line shows Test");
        assert.equal(await kt1.isVisible(), false, "Provider's proxy key line hides Test");

        // Saved proxy Test on key0
        await kt0.click();
        const okSaved = (await tr("Reachable, {ms} ms", { ms: 42 })) + " · " + japan[lang];
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-key="aaaaaaaaaa"] .proxy-out')?.textContent === s, [okSaved]);
        assert.deepEqual(posts.at(-1), { id: "px1" });
        assert.equal(await kout0.evaluate((e) => e.classList.contains("err")), false);

        // Switching saved proxy clears result, failure shown in red
        await key0.locator("button.proxy-saved").click();
        await page.locator(".proto-menu .pm-item", { hasText: "Down" }).click();
        await page.waitForFunction(() => document.querySelector('.editor .acct-proxy[data-key="aaaaaaaaaa"] .proxy-out')?.hidden === true);
        await kt0.click();
        const downErr = await tr("Unreachable: {error}", { error: "connect: connection refused" });
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-key="aaaaaaaaaa"] .proxy-out')?.textContent === s, [downErr]);
        assert.deepEqual(posts.at(-1), { id: "px2" });
        assert.equal(await kout0.evaluate((e) => e.classList.contains("err")), true);

        // Custom proxy Test on key1
        await key1.locator(".proxy-mode .opt").nth(2).click();
        await kt1.waitFor();
        await key1.locator("input.proxy-url").fill("http://127.0.0.1:7890");
        await key1.locator(".proxy-login .proxy-credential").nth(0).fill("keyuser");
        await key1.locator(".proxy-login .proxy-credential").nth(1).fill(PASS);
        await kt1.click();
        await page.waitForFunction(([s]) => document.querySelector('.editor .acct-proxy[data-key="bbbbbbbbbb"] .proxy-out')?.textContent === s, [okCustom]);
        assert.deepEqual(posts.at(-1), { custom: true, url: "http://127.0.0.1:7890", user: "keyuser", pass: PASS });

        const over2 = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over2 <= 0, `Relay editor scrolls sideways by ${over2}px`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
