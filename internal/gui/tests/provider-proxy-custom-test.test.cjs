// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's Custom proxy is tested from its editor as typed (7up6666 on
// X), with no proxy saved in Settings: a Test beside the address, shown in
// Custom mode only, sends /api/proxies/test the address and the login typed
// beside it apart ({custom, url, user, pass}), nothing before it is
// clicked and the password in no address. What it found is said where the
// picker's hint is, until the address or login is typed over or another
// mode is chosen; a server's refusal is said in the reader's language, and
// an empty address asks for one, sending nothing. In every language, both
// engines, wide and narrow, the Test on the address's line.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const PASS = "p@ss:w/rd";
const BAD = "proxy must look like http://127.0.0.1:7890 or socks5://127.0.0.1:1080";

function serve(lang, posts, urls) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const settings = { theme: "light", lang, proxy: "", proxySource: "off", proxies: [], version: "test", dir: "/test", lanURLs: [] };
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
      if (b.url.startsWith("ftp:")) return json({ error: BAD }, 400);
      return json(b.pass === PASS ? { ok: true, ms: 42, ip: "203.0.113.9", loc: "JP", at: 1 } : { ok: false, error: "Proxy Authentication Required", at: 1 });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the region the trace page's JP names, as the reader's language says it
const japan = { en: "Japan", zh: "日本", "zh-TW": "日本", ja: "日本", de: "Japan", ko: "일본" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(japan)) {
    for (const width of [900, 420]) {
      test(`${engine} ${lang} ${width}px: a provider's Custom proxy is tested as typed`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator(".editor .proxy-pick").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-proxy-custom-test.png`) }).catch(() => {});
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [], urls = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, urls));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Relay" }).click();
        const adv = page.locator(".editor details.advanced");
        await adv.waitFor({ state: "attached" });
        if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
        const pick = page.locator(".editor .proxy-pick");
        const row = pick.locator(".proxy-row");
        const test = row.locator("button.proxy-test");
        const addr = row.locator("input.proxy-url");
        const [user, pass] = [pick.locator(".proxy-login .proxy-credential").nth(0), pick.locator(".proxy-login .proxy-credential").nth(1)];
        const hint = pick.locator(".hint");
        const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
        const hintIs = (s) => page.waitForFunction(([s]) => document.querySelector(".editor .proxy-pick .hint")?.textContent === s, [s]);
        // no saved proxy: Global proxy, Direct and Custom, the Test there for Custom
        await test.waitFor({ state: "attached" });
        assert.equal(await row.locator(".proxy-mode .opt").count(), 3);
        assert.equal(await test.isVisible(), false, "no Test for the global proxy");

        await row.locator(".proxy-mode .opt").nth(2).click();
        await test.waitFor();
        const customHint = await tr("Requests to it go through this proxy: http://, https:// or socks5://");
        assert.equal(await hint.textContent(), customHint);
        assert.equal(await test.textContent(), await tr("Test"));
        await addr.fill("http://127.0.0.1:7890");
        await user.fill("me");
        await pass.fill(PASS);
        // beside the address, on its line
        const [a, b] = [await addr.boundingBox(), await test.boundingBox()];
        assert(b.x >= a.x + a.width && Math.abs(b.y + b.height / 2 - (a.y + a.height / 2)) <= 4, `Test ${JSON.stringify(b)} isn't beside the address ${JSON.stringify(a)}`);
        assert.deepEqual(posts, [], "nothing is tested before Test is clicked");

        // the address and its login, apart; the latency and the region
        await test.click();
        await hintIs((await tr("Reachable, {ms} ms", { ms: 42 })) + " · " + japan[lang]);
        assert.deepEqual(posts, [{ custom: true, url: "http://127.0.0.1:7890", user: "me", pass: PASS }]);
        assert(!urls.some((u) => u.includes("p%40ss") || u.includes(PASS)), "the password is in no address");
        assert.equal(await hint.evaluate((e) => e.classList.contains("err")), false);
        const grey = await page.evaluate(() => getComputedStyle(document.querySelector(".editor .proxy-pick .hint")).color);

        // the login typed over puts the hint back; the next Test says why it failed, in red
        await pass.fill("wrong");
        await hintIs(customHint);
        await test.click();
        await hintIs(await tr("Unreachable: {error}", { error: "Proxy Authentication Required" }));
        assert.deepEqual(posts.at(-1), { custom: true, url: "http://127.0.0.1:7890", user: "me", pass: "wrong" });
        assert.equal(await hint.evaluate((e) => e.classList.contains("err")), true);
        assert.notEqual(await hint.evaluate((e) => getComputedStyle(e).color), grey, "a failure isn't the hint's grey");

        // the server's refusal, in the reader's language
        await addr.fill("ftp://127.0.0.1:21");
        await hintIs(customHint);
        await test.click();
        await hintIs(await tr("Unreachable: {error}", { error: await tr(BAD) }));
        if (lang !== "en") assert.notEqual(await tr(BAD), BAD, "the refusal is translated");

        // no address: it is asked for, nothing sent
        await addr.fill("");
        const sent = posts.length;
        await test.click();
        await page.waitForFunction(() => document.activeElement?.classList.contains("proxy-url"));
        assert.equal(posts.length, sent);
        assert.equal(await hint.textContent(), customHint);

        // another mode: the Test goes, the hint is that mode's
        await addr.fill("http://127.0.0.1:7890");
        await test.click();
        await hintIs(await tr("Unreachable: {error}", { error: "Proxy Authentication Required" }));
        await row.locator(".proxy-mode .opt").nth(1).click();
        await hintIs(await tr("Requests to it go direct, whatever the proxy in Settings"));
        assert.equal(await hint.evaluate((e) => e.classList.contains("err")), false);
        assert.equal(await test.isVisible(), false, "Test is for Custom or a saved proxy only");

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);
        assert.equal(posts.length, 4, "one request a click");
        assert.deepEqual(errors, []);
      });
    }
  }
}
