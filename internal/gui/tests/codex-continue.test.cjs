// Run with Node's test runner and Playwright on the module path; see README.md.
// AAAblwzw on X: once magpie has switched Codex off a used-up account, a
// Codex task that account stopped goes on by itself. It is a tick of its
// own under Codex's accounts, off unless the user turns it on, shown only
// under Only switch Codex's sign-in with switching by itself on, where
// Codex's requests go straight to OpenAI. Ticking it posts
// provider/codexcontinue with "Continue" in the user's language (the word
// sent), the redraw keeps it ticked, unticking posts it off. The page
// doesn't move. In English, Chinese, Traditional Chinese, Japanese and
// German, Chromium and WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const codex = ({ codexContinue = "", spare = true, switchOnly = true, autoSwitch = true } = {}) => ({
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "", switchOnly, autoSwitch, codexContinue,
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "codex", agentName: "Codex", user: "work@example.com", plan: "PLUS",
    logins: [
      { user: "work@example.com", plan: "PLUS", active: true, on: true },
      { user: "spare@example.com", plan: "PRO", on: spare },
    ],
  },
});

function serve(lang, first, posts) {
  let list = [first];
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  const providers = () => ({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers());
    if (url.pathname === "/api/provider/codexcontinue") {
      const body = route.request().postDataJSON();
      posts.push(body);
      list = [{ ...list[0], codexContinue: body.codexContinue }];
      return json(providers());
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const label = {
  en: ["Continue the task after switching", "Continue"],
  zh: ["切换后自动继续任务", "继续"],
  "zh-TW": ["切換後自動繼續任務", "繼續"],
  ja: ["切り替え後にタスクを自動で続ける", "続けて"],
  de: ["Aufgabe nach dem Wechsel fortsetzen", "Weiter"],
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(label)) {
      const open = async (t, opts) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, codex(opts), posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "Codex" }).first().click();
        await page.locator(".editor .acc").first().waitFor();
        return { page, errors, posts };
      };

      test(`${engine} ${width} ${lang}: a tick has magpie go on with the task a used-up account stopped`, async (t) => {
        const { page, errors, posts } = await open(t, {});
        const tick = page.locator(".editor .accts .codex-continue label");
        await tick.waitFor();
        assert.equal((await tick.textContent()).trim(), label[lang][0]);
        assert.equal(await tick.locator("input").isChecked(), false, "off unless turned on");
        if (lang === "en") {
          const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l][k]).map((k) => `${l}: ${k}`)), label.en);
          assert.deepEqual(missing, [], "every string has its translations");
        }
        await tick.scrollIntoViewIfNeeded();
        const box = await tick.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `the tick fits across ${width}`);
        const scrollers = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop).concat(document.scrollingElement.scrollTop));
        const before = await scrollers();
        await tick.locator("input").click();
        await page.waitForFunction(() => document.querySelector(".editor .accts .codex-continue input")?.checked === true);
        assert.deepEqual(posts, [{ id: "codex", codexContinue: label[lang][1] }]);
        assert.deepEqual(await scrollers(), before, "the page doesn't move");
        await page.locator(".editor .accts .codex-continue input").click();
        await page.waitForFunction(() => document.querySelector(".editor .accts .codex-continue input")?.checked === false);
        assert.deepEqual(posts, [{ id: "codex", codexContinue: label[lang][1] }, { id: "codex", codexContinue: "" }]);
        // the tick sits under the switch, beside the other ticks, and isn't
        // counted one of them
        assert.equal(await page.locator(".editor .accts .auto-switch [role=switch]").count(), 1);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width} ${lang}: drawn ticked; not at all with one account, switching off, or through the gateway`, async (t) => {
        const ticked = await open(t, { codexContinue: label[lang][1] });
        assert.equal(await ticked.page.locator(".editor .accts .codex-continue input").isChecked(), true);
        const shown = [];
        for (const opts of [{ spare: false }, { autoSwitch: false }, { switchOnly: false, codexContinue: "继续" }]) {
          const o = await open(t, opts);
          shown.push(await o.page.locator(".editor .accts .codex-continue").count());
          assert.deepEqual(o.errors, []);
        }
        assert.deepEqual(shown, [0, 0, 0]);
        assert.deepEqual(ticked.errors, []);
      });
    }
  }
}
