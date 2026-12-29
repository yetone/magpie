// "Always magpie", pressed in the notice of a used-up ChatGPT account, took
// the notice away with nothing left to press back (Wangalan167673 on X:
// "点完就找不到了"). Where it stood the Codex row says what Codex is on now,
// with the way back to switching at the limit. Not on any other sign-in.
// Every language, both engines, wide and narrow. No backend, the API is
// faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const ways = ["", "switch", "api", "gateway"];
const codex = (login, appOut) => ({
  id: "codex", name: "Codex", path: "/fixture/config.toml", wired: true, appOut,
  fields: [
    { key: "model", label: "model", value: "sub/gpt-6.1-sol", options: [{ value: "sub/gpt-6.1-sol", label: "sub/gpt-6.1-sol", ref: "sub/gpt-6.1-sol" }] },
    { key: "login", label: "sign-in", quiet: true, value: login, options: ways.map((value) => ({ value, label: value || "ChatGPT" })) },
  ],
});

const words = {
  en: { stays: "Codex stays on magpie", back: "ChatGPT, magpie at the limit", always: "Always magpie" },
  zh: { stays: "Codex 一直由 magpie 服务", back: "ChatGPT，额度用完时转 magpie", always: "始终 magpie" },
  "zh-TW": { stays: "Codex 一直由 magpie 服務", back: "ChatGPT，額度用完時轉 magpie", always: "始終 magpie" },
  ja: { stays: "Codex はずっと magpie を使います", back: "ChatGPT、上限時は magpie", always: "常に magpie" },
  de: { stays: "Codex bleibt bei magpie", back: "ChatGPT, am Limit magpie", always: "Immer magpie" },
  ko: { stays: "Codex 앱은 계속 magpie를 써요", back: "ChatGPT, 제한에 걸리면 magpie", always: "항상 magpie" },
};

// serve keeps the sign-in as the page sets it, as magpie does; the notice
// goes with a sign-in other than the default.
function serve(lang, first, sets) {
  let agent = first;
  const state = () => ({ agents: [agent], profiles: [], settings: { lang, theme: "light" } });
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/set") {
      const set = route.request().postDataJSON();
      sets.push(set);
      agent = codex(set.value);
      return route.fulfill({ json: state() });
    }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state() });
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

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, width, agent, sets = []) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width, height: 800 } });
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve(lang, agent, sets));
    await page.goto("http://magpie.test/?view=agents");
    await page.locator(`${row} .ag-link`).click();
    return { page, errors };
  };

  for (const lang of Object.keys(words)) {
    for (const width of [980, 440]) {
      test(`${engine} ${lang} ${width}px: Always magpie pressed in the notice leaves the way back where it stood`, async (t) => {
        const w = words[lang], sets = [];
        const { page, errors } = await open(t, lang, width, codex("", { user: "spent@example.com" }), sets);
        const line = (text) => page.locator(`${row} .ag-vl`, { hasText: text });
        await line(w.always).getByRole("button", { name: w.always, exact: true }).click();
        await line(w.stays).waitFor();
        await page.locator(`${row} .ag-app-out`).waitFor({ state: "detached" }); // the notice is gone
        assert.doesNotMatch(await line(w.stays).textContent(), /\{\w+\}/);
        const back = page.locator(`${row} .ag-vl`).getByRole("button", { name: w.back, exact: true });
        const [said, button] = [await line(w.stays).boundingBox(), await back.boundingBox()];
        assert.ok(button.y >= said.y + said.height - 1, "the button lies over the words");
        assert.ok(button.x >= 0 && button.x + button.width <= width, "the button runs out of the window");
        const side = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert.ok(side <= 1, "scrolls sideways: " + side);
        await back.click();
        await line(w.stays).waitFor({ state: "detached" });
        assert.deepEqual(sets.map((s) => [s.agent, s.field, s.value]), [["codex", "login", "gateway"], ["codex", "login", "switch"]]);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: on another sign-in nothing says it stays on magpie`, async (t) => {
    for (const way of ways) {
      const { page } = await open(t, "en", 980, codex(way));
      await page.locator(`${row} .ag-vl`).first().waitFor();
      assert.equal(await page.locator(`${row} .ag-vl`, { hasText: words.en.stays }).count(), way === "gateway" ? 1 : 0, `sign-in ${JSON.stringify(way)}`);
    }
  });
}
