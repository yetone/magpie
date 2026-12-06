// Run with Node's test runner and Playwright on the module path; see README.md.
// A ClinePass key the Cline API answers 401 "Please make sure you're using
// the latest version of Cline and re-authenticate your Cline account"
// (jjiabdhhdhjiann on X: version or key?). magpie puts what that means
// after Cline's words (provider.ClineKeyHint): the key isn't taken, and a
// new one is made at app.cline.bot. The provider's Test under Endpoints,
// a model's own test and the Routing page's story say it in the page's
// language, with Cline's words as they were.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const hint = "Cline didn't take this provider's API key: it is mistyped, deleted, or not a Cline API key. Its advice to update applies to Cline's own app, not to magpie; make a key at app.cline.bot under Settings › API Keys and paste it into this provider";
const said = "Unauthorized: Please make sure you're using the latest version of Cline and re-authenticate your Cline account.";
const model = "cline-pass/deepseek-v4.1-flash-1017";
const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
// the preset as /api/providers lists it: a preset's provider has Test
// under Endpoints
const presets = [{ id: "clinepass", name: "ClinePass", icon: "cline", kind: "relay", chat: "https://api.cline.bot/api/v1", keysURL: "https://app.cline.bot", added: true }];
const providers = [{
  ...base, id: "clinepass", name: "ClinePass", preset: "clinepass", chat: "https://api.cline.bot/api/v1",
  models: [{ id: model, name: "", on: true }], key: { set: true, masked: "sk-…bad" },
}];
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const member = { id: "clinepass", provider: "clinepass", name: "ClinePass", kind: "provider", model };
const routes = [said + " — " + hint, ""].map((e, i) => {
  const error = e && "ClinePass: 401 Unauthorized: " + e, status = error ? 401 : 200;
  return {
    id: 10 - i, seq: 10 - i, time: at(i), agent: "claude", model: "clinepass/" + model, provider: "clinepass",
    order: [member], tries: [{ id: member.id, model, start: at(i), done: true, status, ms: 300, ...(error ? { error } : {}) }],
    done: true, status, ms: 300, ...(error ? { error } : {}),
  };
});

function serve(lang, tests) {
  const list = { providers, presets, excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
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
      const no = { protocol: "chat", ok: false, status: 401, ms: 300, model, error: said + " — " + hint };
      return json({ results: body.test ? body.test.map(() => no) : [no] });
    }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day, requests: routes.length }], routes: url.searchParams.get("day") ? routes : [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { test: "Test", item: "Test this model", hint, said: "It said: ClinePass: 401 Unauthorized: " + said },
  zh: {
    test: "测试", item: "测试此模型", said: "原话：ClinePass: 401 Unauthorized: " + said,
    hint: "Cline 不接受此供应商的 API 密钥：密钥输错、已删除，或不是 Cline 的 API 密钥。它让你更新的提示是对 Cline 自己的应用说的，与 magpie 无关；请在 app.cline.bot 的 Settings › API Keys 中创建密钥，再粘贴到此供应商",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    const open = async (t, name, view) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" })).newPage();
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}-clinepass-key.png`), fullPage: true });
        }
        await browser.close();
      });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], tests = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, tests));
      await page.goto("http://magpie.test/?view=" + view);
      return { page, errors, tests };
    };

    test(`${engine} ${lang}: a refused ClinePass key's Test says the key, in the page's language`, async (t) => {
      const { page, errors, tests } = await open(t, "test", "providers");
      await page.locator(".row.provider", { hasText: "ClinePass" }).first().click();
      await page.locator(".editor .mchips .mchip").first().waitFor();
      await page.waitForTimeout(300); // the editor is drawn again once its provider is in
      // Test under Endpoints: the chat endpoint's line
      const tb = page.locator(".editor .eps button[data-tests]");
      assert.equal(await tb.textContent(), w.test);
      await tb.click();
      const res = page.locator(".editor .eps .res.bad").first();
      await res.waitFor();
      assert.equal(await res.textContent(), "401 · " + said + " — " + w.hint);
      assert.equal(await res.getAttribute("title"), said + " — " + w.hint);
      // a model's own test: the status line under the page
      const c = page.locator(".editor .mchips .mchip", { hasText: model });
      await c.click({ button: "right", trial: true });
      await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
      await c.click({ button: "right" });
      await page.locator(".pop.row-menu").getByRole("menuitem", { name: w.item }).click();
      await c.locator(".tdot.bad").waitFor();
      const status = await page.locator("#status").textContent();
      assert(status.endsWith("401 · " + said + " — " + w.hint), status);
      assert.equal((await c.getAttribute("title")).split("\n")[0], "OpenAI · 401 · " + said + " — " + w.hint);
      assert.deepEqual(tests.map((x) => x.test || null), [null, [model]]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: Routing says a refused ClinePass key apart from Cline's words`, async (t) => {
      const { page, errors } = await open(t, "routing", "routing");
      await page.locator(".rt-days .rt-day").nth(1).click();
      await page.locator(".rt-req").nth(routes.length - 1).waitFor();
      await page.locator(".rt-req").nth(0).click();
      await page.waitForTimeout(400);
      const got = await page.locator(".rt-steps li").evaluateAll((ls) => ls.map((l) => [l.className, l.textContent]));
      assert.deepEqual(got.filter(([c]) => c === "aside said").map(([, s]) => s), [w.said]);
      assert.deepEqual(got.filter(([, s]) => s === w.hint).map(([c]) => c), ["aside"]);
      assert.deepEqual(errors, []);
    });
  }
}
