// Run with Node's test runner and Playwright on the module path; see README.md.
// Wing8Aqua on X: adding a Claude account opened the local browser, and the
// account to add signs in on another computer (another region). Under a
// subscription's accounts, "Sign in on another computer…" starts the
// sign-in kept to its link: /api/signin gets linkOnly, and the window shows
// the link to copy, no page opened here. The ordinary "Add another …" row
// posts no linkOnly. Codex and Claude both have the row; English, Chinese,
// Japanese and German, Chromium and WebKit, 1100 and 420 wide. No backend.
//
// 0xYaCo on X: the first account has no accounts list, so its sign-in
// opened the local browser with no other way. Claude's first sign-in offers
// it beside its ban warning, before any page is opened; ChatGPT's, which
// opens the page at once, in the window that waits on it. Either starts the
// sign-in again kept to its link, and the window says to copy the link to
// the other computer, not that Settings kept it there.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LINK = "https://claude.example/oauth/authorize?state=abc";
const sub = (id, name) => ({
  id, name, icon: id + "-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "m1", name: "M1", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: id, agentName: name, user: "a@example.com", plan: "PRO", logins: [
    { user: "a@example.com", plan: "PRO", active: true, on: true },
    { user: "b@example.com", plan: "PRO", on: true },
  ] },
});
const label = {
  en: ["Sign in on another computer…", "Add another"],
  zh: ["在另一台电脑上登录…", "再添加一个"],
  ja: ["別のコンピュータでサインイン…", "別の"],
  de: ["Auf einem anderen Computer anmelden…", "Weiteres"],
};
// what the window says of a sign-in kept to its link here
const copyThere = {
  en: "Copy the link below into a browser on the other computer.",
  zh: "把下面的链接复制到另一台电脑的浏览器里。",
  "zh-TW": "把下面的連結複製到另一台電腦的瀏覽器裡。",
  ja: "下のリンクを別のコンピュータのブラウザにコピーしてください。",
  de: "Kopiere den Link unten in einen Browser auf dem anderen Computer.",
};
const awayLabel = { ...Object.fromEntries(Object.entries(label).map(([k, v]) => [k, v[0]])), "zh-TW": "在另一台電腦上登入…" };

function serve(lang, id, name, posts) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers: [sub(id, name)], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/signin") {
      const body = route.request().postDataJSON();
      posts.push(body);
      return json({ id: "s1", agent: id, state: "waiting", url: LINK, ...(body.linkOnly ? { linkOnly: true } : {}) });
    }
    if (url.pathname === "/api/signin/s1") return json({ id: "s1", agent: id, state: "waiting", url: LINK, linkOnly: true });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(label)) {
      for (const [id, name] of [["claude", "Claude"], ["codex", "Codex"]]) {
        test(`${engine} ${width} ${lang} ${id}: Sign in on another computer posts linkOnly and shows the link`, async (t) => {
          const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
          t.after(() => browser.close());
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, id, name, posts));
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: name }).first().click();
          await page.locator(".editor .acc").first().waitFor();
          const row = page.locator(".editor .accts .acc.add", { hasText: label[lang][0] });
          assert.equal(await row.count(), 1, "the row is there");
          await row.click();
          await page.locator(".signing .signlink code").waitFor();
          assert.equal(posts.length, 1);
          assert.equal(posts[0].linkOnly, true);
          assert.equal(posts[0].agent, id);
          assert.ok((await page.locator(".signing .signlink code").textContent()).includes("claude.example"));
          // asked here, not kept by Settings: no "as set in Settings"
          await page.locator(".signing .tt > .s", { hasText: copyThere[lang] }).first().waitFor();
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}

// first: no account yet, so the Add sheet; each sign-in by its id, s1 the
// ordinary one (its page opened here), s2 kept to its link
function serveFirst(lang, id, posts, cancels) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  let n = 0;
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const st = (sid, linkOnly) => ({ id: sid, agent: id, state: "waiting", url: LINK, pasteCallback: true, ...(linkOnly ? { linkOnly: true } : { opened: true }) });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/signin") {
      const body = route.request().postDataJSON();
      posts.push(body);
      return json(st("s" + ++n, body.linkOnly));
    }
    const m = url.pathname.match(/^\/api\/signin\/(s\d)(\/cancel)?$/);
    if (m && m[2]) { cancels.push(m[1]); return json({}); }
    if (m) return json(st(m[1], m[1] !== "s1"));
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the first Claude and ChatGPT accounts can sign in on another computer`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) {
      for (const lang of Object.keys(copyThere)) {
        for (const [id, tile] of [["claude", "Claude"], ["codex", "ChatGPT"]]) {
          await t.test(`${width} ${lang} ${id}`, async (st) => {
            const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
            st.after(() => ctx.close().catch(() => {}));
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], posts = [], cancels = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serveFirst(lang, id, posts, cancels));
            await page.goto("http://magpie.test/?view=providers");
            // no provider yet: the Add sheet is open on its own
            const sheet = page.locator("#addSheet");
            await sheet.locator(`.tile[data-pick="${tile}"]`).click();
            const box = sheet.locator(".signing");
            const away = box.locator("button.another-computer");
            if (id === "claude") {
              // its ban warning comes first: the way is offered there,
              // before any page is opened
              await away.waitFor();
              assert.equal(posts.length, 0, "nothing started under the warning");
            } else {
              // ChatGPT's page opens at once: the window waiting on it offers it
              await box.locator(".signlink code").waitFor();
              await away.waitFor();
              assert.deepEqual(posts, [{ agent: "codex" }]);
            }
            assert.equal(await away.count(), 1, "the first account is offered it");
            assert.equal(await away.textContent(), awayLabel[lang]);
            const r = await away.boundingBox();
            assert.ok(r && r.x >= 0 && r.x + r.width <= width, `inside ${width}: ${JSON.stringify(r)}`);
            await away.click();
            await box.locator(".tt > .s", { hasText: copyThere[lang] }).first().waitFor();
            await box.locator(".signlink code").waitFor();
            assert.deepEqual(posts.at(-1), { agent: id, linkOnly: true });
            if (id === "codex") {
              assert.equal(posts.length, 2);
              for (let i = 0; i < 50 && !cancels.length; i++) await page.waitForTimeout(50);
              assert.deepEqual(cancels, ["s1"], "the sign-in opened here is ended");
            } else assert.equal(posts.length, 1);
            assert.equal(await box.locator("button.another-computer").count(), 0, "not offered again once kept to its link");
            assert.equal(await box.locator(".tt > .s > button", { hasText: /›/ }).count(), 0, "no Settings link: Settings didn't keep it");
            assert.equal(await box.locator(".callback-form").count(), 1, "the address the other browser ends on is pasted back");
            assert.deepEqual(errors, []);
          });
        }
      }
    }
  });
}
