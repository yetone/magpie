// Run with Node's test runner and Playwright on the module path; see README.md.
// Ethereal499, Isdavexxx and MasterYi (#540): the Codex app greys its Send
// while the ChatGPT account it is signed in to is used up. magpie becomes
// Codex's provider for that account and restarts the app's app-server, so
// the app sends again but turns its ChatGPT side off till the reset. The
// Agents row says so: on magpie until when, and (on hover and in the row
// opened) what is off and that it all comes back. When magpie couldn't
// restart the app-server, it says to quit and reopen the app. What is off
// names browser use, which the Codex app's Chrome control loses with
// magpie its provider, and the row opened offers Keep on ChatGPT right
// there, posted as the sign-in's ChatGPT (eddie.zhan on Discord:
// browser use said it had no permission). It names the phone connection
// too: the Codex app ties "Connect your phone" to its ChatGPT account, which
// it doesn't read while magpie is the provider (Mugenrikka on X: the phone
// stopped connecting and the profile was gone, with nothing saying why or
// that Keep on ChatGPT has them back). Beside it, Always magpie keeps Codex
// on magpie for good, posted as the sign-in's gateway, so nothing switches
// at the limit or the reset (#6140, KeJunMao and yrmkejun on X: "how do I
// make magpie take over all the time"). On the sign-in ChatGPT (usedUp,
// no takeover) the row stays connected and signed in, and says the
// allowance is used up and till when (AGI_on_the_way on X: a used-up
// account read as signed out); nothing switches by itself, and beside the
// words the row offers the takeover as the sign-in ChatGPT, magpie at the
// limit, posted as "switch" (yijinyexingkk on X: the takeover, the default
// before, went with nothing said). Only on the default sign-in, ChatGPT:
// on any other there is no such button. Every language, both engines,
// wide and narrow. No backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const until = new Date(Date.now() + 3 * 3600e3).toISOString();
const codex = (appOut, usedUp, login) => ({
  id: "codex", name: "Codex", path: "/fixture/config.toml", wired: true,
  fields: [
    { key: "model", label: "model", value: "sub/gpt-6.1-sol", options: [{ value: "sub/gpt-6.1-sol", label: "sub/gpt-6.1-sol", ref: "sub/gpt-6.1-sol" }] },
    ...(login === undefined ? [] : [{ key: "login", label: "sign-in", quiet: true, value: login, options: ["", "switch", "api", "gateway"].map((value) => ({ value, label: value || "ChatGPT" })) }]),
  ],
  appOut, usedUp,
});

const words = {
  en: { until: "On magpie until", reset: "On magpie until the reset", stuck: "quit and reopen the Codex app", off: "cloud tasks", browser: "browser use", phone: "its phone connection", keep: "Keep on ChatGPT", always: "Always magpie" },
  zh: { until: "由 magpie 接管至", reset: "由 magpie 接管至额度重置", stuck: "退出并重新打开 Codex 应用", off: "云端任务", browser: "浏览器操作", phone: "手机连接", keep: "保持 ChatGPT", always: "始终 magpie" },
  "zh-TW": { until: "由 magpie 接管至", reset: "由 magpie 接管至額度重設", stuck: "結束並重新開啟 Codex 應用", off: "雲端任務", browser: "瀏覽器操作", phone: "手機連線", keep: "保持 ChatGPT", always: "始終 magpie" },
  ja: { until: "まで magpie が処理", reset: "リセットまで magpie が処理", stuck: "Codex アプリを終了して開き直して", off: "クラウドタスク", browser: "ブラウザ操作", phone: "スマートフォンとの接続", keep: "ChatGPT のまま", always: "常に magpie" },
  de: { until: "Über magpie bis", reset: "Über magpie bis zum Zurücksetzen", stuck: "beende die Codex-App", off: "Cloud-Aufgaben", browser: "Browser-Nutzung", phone: "Verbindung zum Handy", keep: "Bei ChatGPT bleiben", always: "Immer magpie" },
};

function serve(lang, agents, sets = []) {
  const state = { agents, profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/set") {
      sets.push(route.request().postDataJSON());
      return route.fulfill({ json: { ...state, agents: agents.map((a) => ({ ...a, appOut: undefined, usedUp: undefined })) } });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/agents/cli") return route.fulfill({ json: { agents: {}, pending: false } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const row = '.row.agent[data-id="codex"]';
const cases = [
  ["until the reset's time", { user: "spent@example.com", until }, "until"],
  ["until the reset, its time unknown", { user: "spent@example.com" }, "reset"],
  ["the app-server couldn't be restarted", { user: "spent@example.com", until, stuck: true }, "stuck"],
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [980, 440]) {
      test(`${engine} ${lang} ${width}px: the Codex row says it is on magpie till the reset, and what is off`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const [name, appOut, kind] of cases) {
          await t.test(name, async () => {
            const page = await browser.newPage({ viewport: { width, height: 800 } });
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            const sets = [];
            await page.route("**/*", serve(lang, [codex(appOut)], sets));
            await page.goto("http://magpie.test/?view=agents");
            const st = page.locator(`${row} .ag-st-t`);
            await st.waitFor();
            const text = await st.textContent();
            assert.ok(text.includes(w[kind]), `${JSON.stringify(text)} lacks ${JSON.stringify(w[kind])}`);
            assert.doesNotMatch(text, /\{\w+\}/);
            const title = await page.locator(`${row} .ag-st-t`).getAttribute("title");
            assert.ok(title && title.includes(w.off) && title.includes(w.browser) && title.includes(w.phone), "the hover says what is off, browser use and the phone connection too: " + title);
            assert.ok(title.includes(w.keep), "the hover names Keep on ChatGPT: " + title);
            assert.ok(title.includes("spent@example.com"), "the hover names the account: " + title);
            assert.doesNotMatch(title, /\{\w+\}/);

            await page.locator(`${row} .ag-link`).click();
            const said = page.locator(`${row} .ag-app-out`);
            await said.waitFor();
            const s = await said.textContent();
            assert.ok(s.includes(w.off) && s.includes(w.browser) && s.includes(w.phone), "the row opened says what is off, browser use and the phone connection too: " + s);
            assert.doesNotMatch(s, /\{\w+\}/);
            const side = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
            assert.ok(side <= 1, "scrolls sideways: " + side);
            assert.ok(s.includes(w.always), "the row opened names Always magpie: " + s);
            assert.ok(title.includes(w.always), "the hover names Always magpie: " + title);
            const buttons = page.locator(`${row} .ag-app-out + .ag-vl button`);
            assert.deepEqual((await buttons.allTextContents()).map((b) => b.trim()), [w.keep, w.always]);
            const vw = page.viewportSize().width;
            for (const b of await buttons.all()) {
              const box = await b.boundingBox();
              assert.ok(box && box.x >= 0 && box.x + box.width <= vw + 0.5, "the button is on the page: " + JSON.stringify(box));
            }
            // Keep on ChatGPT for the first case, Always magpie for the others
            const pick = kind === "until" ? 0 : 1;
            // the row grows open on a spring: pressed once it has, as a
            // reader would, the button the top thing where it is
            await page.waitForFunction((i) => {
              const b = document.querySelectorAll('.row.agent[data-id="codex"] .ag-app-out + .ag-vl button')[i], r = b.getBoundingClientRect();
              return document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2) === b;
            }, pick);
            await buttons.nth(pick).click();
            await page.waitForFunction(() => !document.querySelector('.row.agent[data-id="codex"] .ag-app-out'));
            assert.deepEqual(sets, [{ agent: "codex", field: "login", value: pick ? "gateway" : "" }]);
            assert.deepEqual(errors, []);
            await page.close();
          });
        }
      });
    }
  }
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [980, 440]) {
      test(`${engine} ${lang} ${width}px: used up on the sign-in ChatGPT, the Codex row stays connected and says till when`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        for (const [name, usedUp, key, login] of [
          ["its reset's time known", { user: "spent@example.com", until }, "ChatGPT allowance used up until {when}", ""],
          ["its reset's time unknown", { user: "spent@example.com" }, "ChatGPT allowance used up until the reset", undefined],
        ]) {
          await t.test(name, async () => {
            const page = await browser.newPage({ viewport: { width, height: 800 } });
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], sets = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, [codex(undefined, usedUp, login)], sets));
            await page.goto("http://magpie.test/?view=agents");
            const st = page.locator(`${row} .ag-st-t`);
            await st.waitFor();
            const text = await st.textContent();
            const want = await page.evaluate(([k, lang]) => lang === "en" ? k : I18N[lang][k], [key, lang]);
            assert.ok(want, `${key} has its ${lang}`);
            for (const part of want.split("{when}").filter(Boolean)) assert.ok(text.includes(part), `${JSON.stringify(text)} lacks ${JSON.stringify(part)}`);
            assert.doesNotMatch(text, /\{\w+\}/);
            assert.ok(!text.includes(w.until), "says it is on magpie: " + text);
            const side = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
            assert.ok(side <= 1, "scrolls sideways: " + side);
            // the takeover offered beside the words, nothing set by itself
            const label = await page.evaluate((lang) => lang === "en" ? "ChatGPT, magpie at the limit" : I18N[lang]["ChatGPT, magpie at the limit"], lang);
            assert.ok(label, `ChatGPT, magpie at the limit has its ${lang}`);
            const take = page.locator(`${row} .ag-st button`);
            assert.deepEqual((await take.allTextContents()).map((b) => b.trim()), [label]);
            const box = await take.boundingBox(), rb = await page.locator(row).boundingBox();
            assert.ok(box && box.x >= rb.x && box.x + box.width <= Math.min(rb.x + rb.width, width) + 0.5, "the button is in the row: " + JSON.stringify({ box, rb }));
            // the words whole, never cut short beside it, and the button the
            // top thing where it is
            assert.ok(await page.evaluate(() => {
              const w = document.querySelector('.row.agent[data-id="codex"] .ag-st-t'), b = w.querySelector("button"), r = b.getBoundingClientRect();
              return w.scrollWidth <= w.clientWidth + 1 && document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2) === b;
            }), "the words are cut short or the button is covered");
            assert.deepEqual(sets, []);
            await page.locator(`${row} .ag-link`).click();
            await page.locator(`${row} .ag-exp`).waitFor();
            assert.equal(await page.locator(`${row} .ag-app-out`).count(), 0, "says it is on magpie");
            assert.deepEqual(sets, [], "opening the row set the sign-in");
            await take.click();
            await page.waitForFunction(() => !document.querySelector('.row.agent[data-id="codex"] .ag-st button'));
            assert.deepEqual(sets, [{ agent: "codex", field: "login", value: "switch" }]);
            assert.deepEqual(errors, []);
            await page.close();
          });
        }
      });
    }
  }
  // the sign-in already another than ChatGPT: the row offers no takeover
  test(`${engine}: used up on a sign-in other than ChatGPT, the row offers no takeover`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const login of ["switch", "api", "gateway"]) {
      await t.test(login, async () => {
        const page = await browser.newPage({ viewport: { width: 980, height: 800 } });
        page.setDefaultTimeout(5000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve("en", [codex(undefined, { user: "spent@example.com", until }, login)]));
        await page.goto("http://magpie.test/?view=agents");
        await page.locator(`${row} .ag-st-t`).waitFor();
        assert.match(await page.locator(`${row} .ag-st-t`).textContent(), /ChatGPT allowance used up until/);
        assert.equal(await page.locator(`${row} .ag-st button`).count(), 0);
        assert.deepEqual(errors, []);
        await page.close();
      });
    }
  });
  test(`${engine}: without appOut the row says nothing of it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 980, height: 800 } });
    await page.route("**/*", serve("en", [codex(undefined)]));
    await page.goto("http://magpie.test/?view=agents");
    await page.locator(`${row} .ag-st-t`).waitFor();
    assert.doesNotMatch(await page.locator(`${row} .ag-st-t`).textContent(), /On magpie until|ChatGPT allowance/);
    await page.locator(`${row} .ag-link`).click();
    await page.locator(`${row} .ag-exp`).waitFor();
    assert.equal(await page.locator(`${row} .ag-app-out`).count(), 0);
  });
}
