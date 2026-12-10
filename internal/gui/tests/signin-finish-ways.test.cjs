// Run with Node's test runner and Playwright on the module path; see README.md.
// YaCo on Discord (12-10): Claude's page said the sign-in was done while
// the card had nothing to paste into, and only "Sign-in didn't finish".
// The card always offers a way to finish, and says what happened:
// - signed in on this computer, Claude's and ChatGPT's field takes the
//   callback address or the code, and is named so;
// - a failed exchange after the vendor's page was done (afterPage) says
//   the page signed in and magpie didn't get the account;
// - on another computer, the window says to copy the link there, with a
//   Code field for what its page shows, and picking a proxy keeps it for
//   another computer (signInThrough dropped linkOnly and opened the page
//   here), as does ChatGPT's other way (codexWay dropped it too);
// - magpie web seen from another computer asks for Claude's code page
//   (away), which that computer can show.
// English, Chinese, Traditional Chinese, Japanese and German, Chromium
// and WebKit, 1100 and 420 wide. No backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const OPENED = "https://claude.example/oauth/authorize?state=st&redirect_uri=http%3A%2F%2Flocalhost%3A4242%2Fcallback";
const CODEPAGE = "https://claude.example/oauth/authorize?state=st&redirect_uri=https%3A%2F%2Fplatform.claude.com%2Foauth%2Fcode%2Fcallback";
const claude = {
  id: "claude", name: "Claude", icon: "claude-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "m1", name: "M1", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "claude", agentName: "Claude Code", user: "a@example.com", plan: "PRO", logins: [
    { user: "a@example.com", plan: "PRO", active: true, on: true },
    { user: "b@example.com", plan: "PRO", on: true },
  ] },
};

const codex = { ...claude, id: "codex", name: "Codex", icon: "codex-color", account: { ...claude.account, agent: "codex", agentName: "Codex" } };

const W = {
  en: { away: "Sign in on another computer…", here: "Sign in on this computer", direct: "Direct", field: "Callback URL or code", code: "Code",
    paste: "Copy the link below into a browser on the other computer.",
    after: "You signed in on Claude's page, but magpie couldn't get the account" },
  zh: { away: "在另一台电脑上登录…", here: "在这台电脑上登录", direct: "直连", field: "回调 URL 或验证码", code: "验证码",
    paste: "把下面的链接复制到另一台电脑的浏览器里。",
    after: "你已在 Claude 的页面上登录，但 magpie 没能拿到这个账号" },
  "zh-TW": { away: "在另一台電腦上登入…", here: "在這台電腦上登入", direct: "直連", field: "回呼 URL 或驗證碼", code: "驗證碼",
    paste: "把下面的連結複製到另一台電腦的瀏覽器裡。",
    after: "你已在 Claude 的頁面上登入，但 magpie 沒能拿到這個帳號" },
  ja: { away: "別のコンピュータでサインイン…", here: "このコンピュータでサインイン", direct: "直接接続", field: "コールバック URL またはコード", code: "コード",
    paste: "下のリンクを別のコンピュータのブラウザにコピーしてください。",
    after: "Claude のページではサインインしましたが、magpie はアカウントを受け取れませんでした" },
  de: { away: "Auf einem anderen Computer anmelden…", here: "Auf diesem Computer anmelden", direct: "Direkt", field: "Callback-URL oder Code", code: "Code",
    paste: "Kopiere den Link unten in einen Browser auf dem anderen Computer.",
    after: "Du hast dich auf der Seite von Claude angemeldet, aber magpie hat das Konto nicht bekommen" },
};

// serve fakes magpie: a sign-in for another computer (linkOnly or away)
// gets Claude's code page and a Code field, as provider.claudeCLISignIn
// gives it; one here the opened link and a callback field. fail turns
// every sign-in into one whose exchange failed after the page.
function serve(lang, web, seen) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const flows = {};
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.host === "claude.example") return route.fulfill({ contentType: "text/html", body: "<p>page</p>" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers: [claude, codex], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/signin") {
      const b = route.request().postDataJSON();
      seen.posts.push(b);
      const id = "s" + seen.posts.length;
      const away = b.linkOnly || b.away;
      flows[id] = { id, agent: b.agent, state: "waiting", url: away ? CODEPAGE : OPENED, ...(away ? { pasteCode: true } : { pasteCallback: true, opened: true }), ...(b.linkOnly ? { linkOnly: true } : {}) };
      return json(flows[id]);
    }
    const m = url.pathname.match(/^\/api\/signin\/(s\d+)(\/cancel)?$/);
    if (m) {
      if (m[2]) return json({});
      if (seen.fail) return json({ id: m[1], agent: "claude", state: "failed", afterPage: true, error: "Couldn't log in: Proxy connection ended before receiving CONNECT response" });
      return json(flows[m[1]]);
    }
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// the proxy menu's button in sight and its scroll landed before the click,
// which the menu would take for the reader's scroll (signin-proxy.test.cjs)
async function openVia(page, via) {
  await via.scrollIntoViewIfNeeded();
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await via.click();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Claude sign-in always has a way to finish, and says what happened`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) {
      for (const lang of Object.keys(W)) {
        const w = W[lang];
        const open = async (st, web, host = "magpie.test", name = "Claude") => {
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          st.after(() => ctx.close().catch(() => {}));
          const seen = { posts: [], fail: false, errors: [] };
          // the context's route: a page the sign-in opens is faked too
          await ctx.route("**/*", serve(lang, web, seen));
          const page = await ctx.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => seen.errors.push(e.message));
          await page.goto(`http://${host}/?view=providers`);
          await page.locator(".row.provider", { hasText: name }).first().click();
          await page.locator(".editor .acc").first().waitFor();
          return { page, seen };
        };

        await t.test(`${width} ${lang}: here, the field takes the address or the code; a failed exchange says the page signed in`, async (st) => {
          const { page, seen } = await open(st, false);
          await page.locator(".editor .accts .acc.add").filter({ hasNotText: w.away }).first().click();
          await page.locator("button", { hasText: w.here }).first().click();
          const box = page.locator(".editor .signing");
          await box.getByRole("textbox", { name: w.field, exact: true }).waitFor();
          assert.deepEqual(seen.posts, [{ agent: "claude" }]);
          seen.fail = true;
          await box.locator(".tt > .n", { hasText: w.after }).waitFor();
          assert.ok((await box.locator(".tt > .s").first().innerText()).includes("CONNECT"), "Claude Code's words are kept");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "nothing wider than the window");
          assert.deepEqual(seen.errors, []);
        });

        await t.test(`${width} ${lang}: on another computer, the code its page shows; a proxy picked keeps it there`, async (st) => {
          const { page, seen } = await open(st, false);
          await page.locator(".editor .accts .acc.add", { hasText: w.away }).click();
          const box = page.locator(".editor .signing");
          await box.locator(".tt > .s", { hasText: w.paste }).waitFor();
          await box.getByRole("textbox", { name: w.code, exact: true }).waitFor();
          assert.deepEqual(seen.posts, [{ agent: "claude", linkOnly: true }]);
          const via = box.locator(".acts .via");
          await openVia(page, via);
          await page.locator(".proto-menu .pm-item", { hasText: w.direct }).click();
          for (let i = 0; i < 40 && seen.posts.length < 2; i++) await page.waitForTimeout(50);
          assert.deepEqual(seen.posts[1], { agent: "claude", proxy: "direct", linkOnly: true }, "still for another computer");
          await box.locator(".tt > .s", { hasText: w.paste }).waitFor();
          assert.deepEqual(seen.errors, []);
        });

        await t.test(`${width} ${lang}: ChatGPT's other way keeps a sign-in for another computer one`, async (st) => {
          const { page, seen } = await open(st, false, "magpie.test", "Codex");
          await page.locator(".editor .accts .acc.add", { hasText: w.away }).click();
          const way = page.locator(".editor .signing .codex-way");
          await way.click();
          for (let i = 0; i < 40 && seen.posts.length < 2; i++) await page.waitForTimeout(50);
          assert.deepEqual(seen.posts, [{ agent: "codex", linkOnly: true }, { agent: "codex", site: "device", linkOnly: true }]);
          assert.deepEqual(seen.errors, []);
        });

        await t.test(`${width} ${lang}: magpie web on another computer asks for the code page`, async (st) => {
          const { page, seen } = await open(st, true);
          await page.locator(".editor .accts .acc.add").filter({ hasNotText: w.away }).first().click();
          const box = page.locator(".editor .signing");
          await box.getByRole("textbox", { name: w.code, exact: true }).waitFor();
          assert.deepEqual(seen.posts, [{ agent: "claude", away: true }]);
          assert.deepEqual(seen.errors, []);
        });
      }
    }
  });
}
