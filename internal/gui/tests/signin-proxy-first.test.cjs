// Run with Node's test runner and Playwright on the module path; see README.md.
// YaCo on Discord: signing in to Claude, the proxy couldn't be set first.
// The sign-in had to be started, canceled, the proxy set, and started
// again; and there was no way to test the proxy before the authorization
// link was made.
//
// Claude's Add another account asks first, before anything is started:
// the proxy it goes through (a link to the proxy menu) and a Test. A proxy
// picked or typed there (Custom…, then Use) is only kept, nothing posted;
// Test checks the one shown through /api/proxies/test as {choice}, and
// says what it found under the link. A proxy that fails says the sign-in
// won't go direct in its place, and to pick Direct for that. Sign in on
// this computer then starts once, through the picked proxy, and the
// waiting sheet with its link says the same proxy. The Test names the
// sign-in (agent, site), and a proxy that carries the trace page but not
// the sign-in's host says which host it wouldn't carry (YaCo again: the
// Test passed, and Claude Code's token exchange at platform.claude.com
// ended "Proxy connection ended before receiving CONNECT response"). A
// sign-in failed that way says, in the card, which proxy hung up on which
// host and what to do, in the GUI's language. Every language,
// Chromium and WebKit, 900 and 380 wide; nothing wider than the window.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const TYPED = "http://127.0.0.1:8888";
const WHY = "{addr} won't carry connections to {host}, which the sign-in needs: it may block that site, or need a login";
const SAID = "Couldn't log in: Proxy connection ended before receiving CONNECT response";
const HUNG = SAID + " — the proxy 美国 hung up when asked for platform.claude.com: it may block that site, need a login, or not be an HTTP proxy. Test it, or sign in through another proxy";
const claude = {
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "claude-opus-5", name: "Claude Opus 5", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "claude", agentName: "Claude Code", user: "alice@example.com", plan: "MAX", logins: [{ user: "alice@example.com", plan: "MAX", active: true, on: true }] },
  proxy: "",
};

function serve(lang, seen) {
  const providers = { providers: [claude], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const flows = {};
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/proxies/test") {
      const b = route.request().postDataJSON();
      seen.tests.push(b);
      // the global proxy is reached; the typed one carries the trace
      // page, but not the sign-in's host (testChoice)
      if (b.choice === "") return json({ ok: true, ms: 42, ip: "203.0.113.9", loc: "JP", at: 1 });
      return json({ ok: false, why: WHY, addr: "127.0.0.1:8888", host: "platform.claude.com", error: "proxyconnect tcp: EOF", at: 1 });
    }
    if (url.pathname === "/api/signin") {
      const b = route.request().postDataJSON();
      seen.starts.push(b);
      const id = "s" + seen.starts.length;
      flows[id] = { id, agent: b.agent, state: "waiting", url: "https://claude.example/oauth?state=" + id, proxy: b.proxy };
      return json(flows[id]);
    }
    const m = url.pathname.match(/^\/api\/signin\/(s\d+)(\/cancel)?$/);
    if (m) {
      if (m[2]) flows[m[1]].state = "canceled";
      // the sign-in fails once the test says so (provider.claudeProxySaid)
      if (seen.fail && flows[m[1]].state === "waiting") Object.assign(flows[m[1]], { state: "failed", error: HUNG });
      return json(flows[m[1]]);
    }
    if (url.pathname === "/api/open") { seen.opened.push(route.request().postDataJSON()); return json({}); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { add: "Add another Claude account", via: "Proxy: {p}", global: "Global proxy", custom: "Custom…", use: "Use", test: "Test", here: "Sign in on this computer", reach: "Reachable, 42 ms", never: "The sign-in won't go direct in its place. Pick Direct to sign in without a proxy.", down: "Unreachable: ", host: "127.0.0.1:8888 won't carry connections to platform.claude.com, which the sign-in needs", failed: "Sign-in didn't finish", hung: "the proxy 美国 hung up when asked for platform.claude.com: it may block that site, need a login, or not be an HTTP proxy. Test it, or sign in through another proxy" },
  zh: { add: "添加另一个 Claude 账号", via: "代理：{p}", global: "全局代理", custom: "自定义…", use: "使用", test: "测试", here: "在这台电脑上登录", reach: "可连接，42 毫秒", never: "登录不会改为直连。不用代理登录请选「直连」。", down: "无法连接：", host: "127.0.0.1:8888 连不上登录需要的 platform.claude.com", failed: "登录未完成", hung: "代理「美国」在连接 platform.claude.com 时直接断开了：它可能屏蔽了这个网站、需要登录，或者不是 HTTP 代理。点「测试」检查它，或换一个代理再登录" },
  "zh-TW": { add: "新增另一個 Claude 帳號", via: "代理：{p}", global: "全域代理", custom: "自訂…", use: "使用", test: "測試", here: "在這台電腦上登入", reach: "可連線，42 毫秒", never: "登入不會改為直連。不用代理登入請選「直連」。", down: "無法連線：", host: "127.0.0.1:8888 連不上登入需要的 platform.claude.com", failed: "登入未完成", hung: "代理「美国」在連線 platform.claude.com 時直接中斷了：它可能封鎖了這個網站、需要登入，或者不是 HTTP 代理。點「測試」檢查它，或換一個代理再登入" },
  ja: { add: "別の Claude アカウントを追加", via: "プロキシ：{p}", global: "グローバルプロキシ", custom: "カスタム…", use: "使用", test: "テスト", here: "このコンピュータでサインイン", reach: "接続できます、42 ms", never: "サインインが直接接続に切り替わることはありません。プロキシなしでサインインするには「直接接続」を選んでください。", down: "接続できません：", host: "127.0.0.1:8888 はサインインに必要な platform.claude.com への接続を通しません", failed: "サインインが完了しませんでした", hung: "プロキシ「美国」は platform.claude.com への接続を頼まれると切断しました。このサイトをブロックしているか、ログインが必要か、HTTP プロキシではない可能性があります。「テスト」で確認するか、別のプロキシでサインインしてください" },
  de: { add: "Weiteres Claude-Konto hinzufügen", via: "Proxy: {p}", global: "Globaler Proxy", custom: "Eigener…", use: "Verwenden", test: "Testen", here: "Auf diesem Computer anmelden", reach: "Erreichbar, 42 ms", never: "Die Anmeldung weicht nicht auf eine direkte Verbindung aus. Wähle „Direkt“, um ohne Proxy anzumelden.", down: "Nicht erreichbar: ", host: "127.0.0.1:8888 leitet keine Verbindungen zu platform.claude.com weiter, das die Anmeldung braucht", failed: "Anmeldung nicht abgeschlossen", hung: "Der Proxy „美国“ hat aufgelegt, als er nach platform.claude.com gefragt wurde: Er sperrt die Seite vielleicht, braucht eine Anmeldung oder ist kein HTTP-Proxy. Teste ihn oder melde dich über einen anderen Proxy an" },
};

const sizes = [{ width: 900, height: 800 }, { width: 380, height: 760 }];

// in sight first, and that scroll let land, as signin-proxy's openVia.
// What comes in after the editor opens draws the accounts again, so an
// element found before that is gone ("not attached"): find it again.
async function press(page, b) {
  for (let i = 0; ; i++) {
    try { await b.scrollIntoViewIfNeeded({ timeout: 1000 }); break; }
    catch (e) { if (i > 8 || !/not attached|Timeout/.test(e.message)) throw e; }
  }
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await b.click();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const size of sizes) {
      test(`${engine} ${lang} ${size.width}: the proxy is picked and tested before the sign-in starts`, async (t) => {
        const w = W[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: size, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${size.width}-signin-proxy-first.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], seen = { starts: [], tests: [], opened: [] };
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, seen));
        await page.goto("http://magpie.test/?view=providers");
        const wide = () => page.evaluate(() => document.documentElement.scrollWidth > innerWidth);

        await page.locator(".row.provider", { hasText: "Claude" }).first().click();
        await press(page, page.locator(".editor .accts .acc.add", { hasText: w.add }));
        const box = page.locator(".editor .signing");
        const via = box.locator(".acts .via");
        const testBtn = box.locator(".acts button", { hasText: new RegExp("^" + w.test + "$") });
        await via.waitFor();
        assert.equal((await via.textContent()).trim(), w.via.replace("{p}", w.global));
        assert.deepEqual(seen.starts, [], "nothing started before the proxy is set");

        // Test: the global proxy, reached, said under the link
        await press(page, testBtn);
        const line = box.locator(".proxy-check");
        await line.waitFor();
        assert.deepEqual(seen.tests, [{ choice: "", agent: "claude", site: "" }]);
        assert((await line.textContent()).startsWith(w.reach), await line.textContent());
        assert.equal(await line.evaluate((e) => e.classList.contains("why")), false);

        // Custom…, typed and used: kept, nothing started
        await press(page, via);
        const menu = page.locator(".proto-menu");
        await menu.locator(".pm-item", { hasText: w.custom }).click();
        const form = box.locator("form.proxy-ask");
        await form.waitFor();
        await form.locator("input").first().fill(TYPED);
        await form.locator("button", { hasText: new RegExp("^" + w.use + "$") }).click();
        await page.waitForFunction(() => document.querySelector(".editor .signing .acts .via")?.textContent.includes("8888"));
        assert.equal(await box.locator("form.proxy-ask").count(), 0, "the address isn't asked again");
        assert.equal(await line.count(), 0, "the global proxy's result isn't said of the typed one");
        assert.deepEqual(seen.starts, [], "a proxy picked before the start starts nothing");

        // its Test fails, and says the sign-in won't go direct instead
        await press(page, testBtn);
        await line.waitFor();
        assert.deepEqual(seen.tests[1], { choice: TYPED, agent: "claude", site: "" });
        const said = await line.textContent();
        assert(said.startsWith(w.down + w.host), said);
        assert(said.includes(w.never), said);
        assert.equal(await line.evaluate((e) => e.classList.contains("why")), true);
        assert.equal(await wide(), false, "nothing wider than the window");

        // then signed in on this computer, once, through it; the link and
        // its proxy are in the waiting sheet
        await press(page, box.locator("button.primary", { hasText: w.here }));
        await box.locator(".signlink").waitFor();
        assert.deepEqual(seen.starts, [{ agent: "claude", proxy: TYPED }]);
        assert.equal((await via.textContent()).trim(), w.via.replace("{p}", TYPED));
        assert.equal(await testBtn.count(), 1, "the waiting sheet tests its proxy too");
        assert.equal(await wide(), false, "nothing wider than the window");

        // the token exchange through it fails: the card says which proxy
        // hung up on which host, and what to do, in the GUI's language
        seen.fail = true;
        const failed = box.locator(".tt .s:not(.proxy-check)", { hasText: "platform.claude.com" });
        await failed.waitFor({ timeout: 15000 });
        assert.equal((await failed.textContent()).trim(), SAID + " — " + w.hung);
        assert((await box.textContent()).includes(w.failed), await box.textContent());
        // the reason reads as lines, not a letter a line beside the buttons
        const reasonW = (await failed.boundingBox()).width, boxW = (await box.boundingBox()).width;
        assert(reasonW >= boxW * 0.4, `the reason is ${reasonW}px wide in a ${boxW}px card`);
        assert.equal(await wide(), false, "nothing wider than the window");
        assert.deepEqual(errors, []);
      });
    }
  }
}
