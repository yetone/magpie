// Run with Node's test runner and Playwright on the module path; see README.md.
// A model whose connection was reset before it answered says whose
// connection it was, in the reader's language (L_8ang on X: an OpenCode Go
// key's Test models said only Bun's "ECONNRESET: The socket connection was
// closed unexpectedly. For more information, pass `verbose: true` in the
// second argument to fetch()"). The plugin host writes the host into the
// hint after " — " (host.js closedSaid); tHinted says it in each language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = { icon: "opencode", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const providers = [{
  ...base, id: "opencode-go", name: "OpenCode Go", preset: "opencode-go", chat: "https://opencode.ai/inference/go/openai/v1",
  models: [{ id: "deepseek-v4.1-flash", name: "", on: true }], chosen: ["deepseek-v4.1-flash"], key: { set: true, masked: "sk-…7c" },
}];
const said = "ECONNRESET: The socket connection was closed unexpectedly — opencode.ai or something on the way there (a proxy, VPN or firewall) closed the connection before it answered";

function serve(lang, tests) {
  const list = { providers, presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(list);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      tests.push(body);
      return json({ results: (body.test || []).map((model) => ({ ok: false, model, error: said })) });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const hint = {
  en: "opencode.ai or something on the way there (a proxy, VPN or firewall) closed the connection before it answered",
  zh: "opencode.ai 或途中的代理、VPN、防火墙在它回复前断开了连接",
  "zh-TW": "opencode.ai 或途中的代理、VPN、防火牆在它回覆前中斷了連線",
  ja: "opencode.ai または途中のプロキシ・VPN・ファイアウォールが、応答の前に接続を切りました",
  de: "opencode.ai oder etwas auf dem Weg dorthin (ein Proxy, VPN oder eine Firewall) hat die Verbindung vor der Antwort getrennt",
};
const lead = {
  en: "1 of 1 models didn't answer; deepseek-v4.1-flash: ",
  zh: "1 个模型中有 1 个没有响应；deepseek-v4.1-flash：",
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(hint)) {
    test(`${engine} ${lang}: a reset connection says whose, in the reader's language`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-model-test-reset.png`) });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const tests = [];
      await page.route("**/*", serve(lang, tests));
      await page.goto("http://magpie.test/?view=providers");
      await page.locator(".row.provider", { hasText: "OpenCode Go" }).first().click();
      await page.locator(".editor .mchips .mchip").first().waitFor();
      await page.waitForTimeout(300);
      const label = await page.evaluate(() => t("Test models"));
      await page.locator(".editor .mfoot").getByRole("button", { name: label, exact: true }).click();
      await page.locator(".editor .mchips .mchip .tdot.bad").waitFor();
      assert.deepEqual(tests[0]?.test, ["deepseek-v4.1-flash"]);
      const status = await page.locator("#status").textContent();
      const want = "ECONNRESET: The socket connection was closed unexpectedly — " + hint[lang];
      if (lead[lang]) assert.equal(status, lead[lang] + want);
      else assert(status.endsWith(want), `status: ${status}`);
      if (lang !== "en") assert(!status.includes("closed the connection before"), "the hint is not left in English");
      const title = await page.locator(".editor .mchips .mchip").first().getAttribute("title");
      assert(title.includes(want), `the chip's title: ${title}`);
      assert.deepEqual(errors, []);
    });
  }
}
