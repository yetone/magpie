// Run with Node's test runner and Playwright on the module path; see README.md.
// Fetch models lists by a plugin's options as the form holds them (withtee
// on X): with WorkBuddy's "Free models only" saved on, turning it off in
// the editor and pressing Fetch models listed the free models alone until
// a Save. WorkBuddy here is as the reporter has it: moved onto its plugin
// (onPlugins). The fetch now carries the switches changed in the form,
// and saves none of them: no option is posted until Save. A switch put
// back as saved is not sent. Both engines, 1100 and 420 wide, every
// language.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const plugin = { id: "workbuddy", pid: "workbuddy", name: "WorkBuddy", icon: "generic", spec: "@magpie-community/opencode-workbuddy-auth", signedIn: true, models: 1,
  methods: [{ type: "oauth", label: "Sign in" }],
  options: [
    { key: "free_only", label: "Free models only", filtersModels: true, on: true },
    { key: "estimate", label: "Estimate windows", on: false },
  ] };

function serve(lang, posts) {
  const provider = { id: "workbuddy", name: "WorkBuddy", icon: "generic", chat: "plugin://workbuddy/v1", responses: "", anthropic: "", catalog: "",
    models: [{ id: "hy3", name: "hy3", on: true }], agents: [], fallback: [], headers: {}, keyList: [], key: {}, proxy: "", maxConcurrency: null,
    account: { agent: "workbuddy", agentName: "WorkBuddy", agentIcon: "generic", user: "me@fake", logins: [{ user: "me@fake", active: true, on: true }] } };
  const payload = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [plugin], onPlugins: ["workbuddy"] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(payload);
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/settings/plugin-option") {
      posts.push(["option", route.request().postDataJSON()]);
      return json({ lang, theme: "light" });
    }
    if (url.pathname === "/api/provider/models") {
      posts.push(["models", route.request().postDataJSON()]);
      return json({ count: 1, provider });
    }
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      posts.push([url.pathname.slice("/api/provider/".length), route.request().postDataJSON()]);
      return json(payload);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const W = {
  en: { off: "Off", on: "On", save: "Save" },
  zh: { off: "关闭", on: "开启", save: "保存" },
  "zh-TW": { off: "關閉", on: "開啟", save: "儲存" },
  ja: { off: "オフ", on: "オン", save: "保存" },
  de: { off: "Aus", on: "An", save: "Speichern" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Fetch models lists by the options in the form", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [1100, 420]) for (const lang of Object.keys(W)) {
      await t.test(`${width} ${lang}`, async () => {
        const w = W[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(".row.provider", { hasText: "WorkBuddy" }).click();
        const ed = page.locator("#modal .editor");
        const box = ed.locator(".plugin-options");
        await box.waitFor();
        await page.waitForTimeout(300); // the editor drawn again as what it asked for comes in
        const row = (k) => box.locator(`.plugin-option[data-key="${k}"]`);
        const state = async (k) => (await row(k).locator(".opt.on").innerText()).trim();
        const fetched = async () => {
          const n = posts.filter(([k]) => k === "models").length;
          await ed.locator("button.fetch-models").click();
          for (let i = 0; i < 100 && posts.filter(([k]) => k === "models").length === n; i++) await page.waitForTimeout(20);
          const got = posts.filter(([k]) => k === "models");
          assert.equal(got.length, n + 1, "Fetch models asked");
          return got[n][1];
        };
        assert.equal(await state("free_only"), w.on, "saved on");

        // as saved: nothing of the options is sent
        assert.equal((await fetched()).pluginOptions, undefined);
        // turned off in the form, not saved: the fetch lists by it
        await row("free_only").locator(".opt", { hasText: w.off }).click();
        assert.equal(await state("free_only"), w.off);
        const off = await fetched();
        assert.deepEqual(off.pluginOptions, { free_only: false });
        assert.equal(off.id, "workbuddy");
        // the editor stays open, the switch as the user left it
        await page.waitForTimeout(300);
        assert.equal(await state("free_only"), w.off, "the fetch's redraw keeps the form's value");
        // another switch changed too goes beside it
        await row("estimate").locator(".opt", { hasText: w.on }).click();
        assert.deepEqual((await fetched()).pluginOptions, { free_only: false, estimate: true });
        // put back as saved: sent no more
        await row("free_only").locator(".opt", { hasText: w.on }).click();
        await row("estimate").locator(".opt", { hasText: w.off }).click();
        assert.equal((await fetched()).pluginOptions, undefined);
        assert.ok(!posts.some(([k]) => k === "option" || k === "save"), "Fetch models saved nothing: " + JSON.stringify(posts.map(([k]) => k)));

        // Save posts the switch as the form has it, once
        await row("free_only").locator(".opt", { hasText: w.off }).click();
        await fetched();
        await ed.locator(".bar").getByRole("button", { name: w.save, exact: true }).click();
        for (let i = 0; i < 50 && !posts.some(([k]) => k === "save"); i++) await page.waitForTimeout(50);
        assert.deepEqual(posts.filter(([k]) => k === "option").map(([, b]) => b), [{ provider: "workbuddy", key: "free_only", on: false }]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
