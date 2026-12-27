// Run with Node's test runner and Playwright on the module path; see README.md.
// 0xYaCo on X, again on v0.1.5362: adding a Claude account opened the local
// browser at once, with no "Sign in on another computer…". v0.1.5353 put it
// under Claude's ban warning, which shows only before the first account
// magpie knows of. A Claude Code already signed in here is an account magpie
// knows (its discovered sign-in), so the Add sheet's Claude tile skipped the
// warning and opened the page; ChatGPT's tile always opened it at once, with
// the choice only in the window waiting on a page already open.
//
// Every Add sheet sign-in of Claude or ChatGPT now asks before anything
// opens: "Sign in on another computer…" beside the button that opens the
// page here, as buttons of the sign-in's own row, not a grey link in its
// text. Nothing is posted until one is pressed. With Settings keeping
// sign-in pages to their link nothing opens here, so nothing is asked.
// Moer on Discord: accounts exported from another magpie couldn't come in
// here, as the sheet offered only signing in; both have Import instead….
// Claude and ChatGPT, with no account and with one, English, Chinese,
// Japanese and German, Chromium and WebKit, 1100 and 420 wide. No backend.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LINK = "https://claude.example/oauth/authorize?state=abc";
const away = {
  en: "Sign in on another computer…",
  zh: "在另一台电脑上登录…",
  "zh-TW": "在另一台電腦上登入…",
  ja: "別のコンピュータでサインイン…",
  de: "Auf einem anderen Computer anmelden…",
};
const instead = {
  en: "Import instead…",
  zh: "改为导入…",
  "zh-TW": "改為匯入…",
  ja: "代わりにインポート…",
  de: "Stattdessen importieren…",
};
const copyThere = {
  en: "Copy the link below into a browser on the other computer.",
  zh: "把下面的链接复制到另一台电脑的浏览器里。",
  "zh-TW": "把下面的連結複製到另一台電腦的瀏覽器裡。",
  ja: "下のリンクを別のコンピュータのブラウザにコピーしてください。",
  de: "Kopiere den Link unten in einen Browser auf dem anderen Computer.",
};

// a provider for the subscription, signed in already (Claude Code's own
// sign-in, found by discovery), or none
const signedIn = (id, name) => ({
  id, name, icon: id + "-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "m1", name: "M1", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: id, agentName: name, user: "a@example.com", plan: "PRO", logins: [{ user: "a@example.com", plan: "PRO", active: true, on: true }] },
});
// another provider, so the Add sheet is opened by its button
const other = {
  id: "deepseek", name: "DeepSeek", icon: "deepseek", chat: "https://api.deepseek.com/v1", responses: "", anthropic: "", catalog: "", routing: "",
  models: [{ id: "deepseek-chat", name: "DeepSeek Chat", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  preset: "deepseek", key: { set: true, masked: "sk-…ab12" },
};

function serve(lang, id, have, linkOnly, posts) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light", ...(linkOnly ? { signInLinkOnly: true } : {}) } };
  const list = have ? [signedIn(id, id === "claude" ? "Claude" : "Codex")] : [other];
  let n = 0;
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    const st = (sid, kept) => ({ id: sid, agent: id, state: "waiting", url: LINK, pasteCallback: true, ...(kept ? { linkOnly: true } : { opened: true }) });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/signin") {
      const body = route.request().postDataJSON();
      posts.push(body);
      return json(st("s" + ++n, body.linkOnly || linkOnly));
    }
    const m = url.pathname.match(/^\/api\/signin\/(s\d)(\/cancel)?$/);
    if (m && m[2]) return json({});
    if (m) return json(st(m[1], posts[Number(m[1].slice(1)) - 1]?.linkOnly || linkOnly));
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(browser, width, lang, id, have, linkOnly) {
  const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, id, have, linkOnly, posts));
  await page.goto("http://magpie.test/?view=providers");
  await page.locator("#providers .row[data-id]").first().waitFor();
  await openAdd(page);
  const sheet = page.locator("#addSheet");
  await sheet.locator(`.tile[data-pick="${id === "claude" ? "Claude" : "ChatGPT"}"] .n`).click();
  return { ctx, page, sheet, box: sheet.locator(".signing"), errors, posts };
}

const ARTS = process.env.ARTIFACT_DIR;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Claude or ChatGPT sign-in from the Add sheet offers another computer before anything opens`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) {
      for (const lang of Object.keys(away)) {
        for (const id of ["claude", "codex"]) {
          for (const have of [false, true]) {
            await t.test(`${width} ${lang} ${id} ${have ? "with an account" : "first"}`, async (st) => {
              const { ctx, page, box, errors, posts } = await open(browser, width, lang, id, have, false);
              st.after(() => ctx.close().catch(() => {}));
              const b = box.locator("button.another-computer");
              await b.waitFor();
              assert.equal(posts.length, 0, "nothing started, so no page opened, before the choice");
              assert.equal(await b.count(), 1);
              assert.equal(await b.textContent(), away[lang]);
              // a button of the sign-in's row, beside the one that opens the page here
              assert.equal(await b.evaluate((x) => x.parentElement.classList.contains("signing") && x.classList.contains("text")), true, "a button of the row, not a link in its text");
              const go = box.locator(":scope > button.primary");
              assert.equal(await go.count(), 1);
              const imp = box.locator(":scope > button.text", { hasText: instead[lang] });
              assert.equal(await imp.count(), 1, "an account's file comes in from here too");
              for (const x of [b, go, imp]) {
                const r = await x.boundingBox();
                assert.ok(r && r.x >= 0 && r.x + r.width <= width, `inside ${width}: ${JSON.stringify(r)}`);
              }
              if (ARTS) {
                const name = `${engine}-${width}-${lang}-${id}-${have ? "have" : "first"}`;
                // tall enough for the box under every tile at 420 too
                await page.setViewportSize({ width, height: 1500 });
                await page.screenshot({ path: path.join(ARTS, name + ".png") });
                await page.setViewportSize({ width, height: 760 });
              }
              await b.click();
              await box.locator(".tt > .s", { hasText: copyThere[lang] }).first().waitFor();
              await box.locator(".signlink code").waitFor();
              assert.deepEqual(posts, [{ agent: id, linkOnly: true }]);
              assert.equal(await box.locator("button.another-computer").count(), 0, "not offered again once kept to its link");
              assert.equal(await box.locator(".callback-form").count(), 1, "the address the other browser ends on is pasted back");
              assert.deepEqual(errors, []);
            });
          }
        }
      }
    }
    // the other choice signs in here, as before
    for (const id of ["claude", "codex"]) {
      for (const have of [false, true]) {
        await t.test(`${id} ${have ? "with an account" : "first"}: here signs in here`, async (st) => {
          const { ctx, box, errors, posts } = await open(browser, 1100, "en", id, have, false);
          st.after(() => ctx.close().catch(() => {}));
          await box.locator("button.another-computer").waitFor();
          await box.locator(":scope > button.primary").click();
          await box.locator(".signlink code").waitFor();
          assert.deepEqual(posts, [{ agent: id }]);
          assert.deepEqual(errors, []);
        });
      }
    }
    // or takes them from a file, with no sign-in started
    for (const id of ["claude", "codex"]) {
      for (const have of [false, true]) {
        await t.test(`${id} ${have ? "with an account" : "first"}: import opens the file's sheet`, async (st) => {
          const { ctx, sheet, box, errors, posts } = await open(browser, 1100, "en", id, have, false);
          st.after(() => ctx.close().catch(() => {}));
          await box.locator("button", { hasText: instead.en }).click();
          await sheet.locator(".signing.import textarea").waitFor();
          assert.deepEqual(posts, []);
          assert.deepEqual(errors, []);
        });
      }
    }
    // Settings keeps sign-in pages to their link: nothing would open here,
    // so a sign-in with nothing to warn of starts at once
    for (const id of ["claude", "codex"]) {
      await t.test(`${id}: kept to its link by Settings, nothing is asked`, async (st) => {
        const { ctx, box, errors, posts } = await open(browser, 1100, "en", id, true, true);
        st.after(() => ctx.close().catch(() => {}));
        await box.locator(".signlink code").waitFor();
        assert.deepEqual(posts, [{ agent: id }]);
        assert.equal(await box.locator("button.another-computer").count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  });
}
