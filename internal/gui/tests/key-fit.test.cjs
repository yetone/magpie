// Run with Node's test runner and Playwright on the module path; see README.md.
// Each key's models from Test models (RainsFlyToDead on X: keys of one
// provider may not use the same models, and checking each by hand was
// the user's job). After a test of every ticked key, "Keys: working only"
// sits beside Working only. Its tooltip names, per key, the models the
// key was turned away from (refused); a click sets each such key's own
// models without them, through the key's own model list, narrowing a
// list the key has and never widening it. A timeout, a 429 or a dead
// key's 401 (refused false) drops nothing, and a key refused nothing is
// left alone. Once set, the action is gone; a provider whose keys
// answered everything never shows it. In every language, Chromium and
// WebKit, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { recordNavigationErrors } = require("./reader.cjs");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const ids = ["m1", "m2", "m3", "m4"];
const models = ids.map((id) => ({ id, name: id, on: true }));
const base = {
  icon: "generic", chat: "https://dashscope.example.com/v1", responses: "", anthropic: "", catalog: "",
  models, agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…a1" },
  balanceToken: { takes: false, set: false }, proxy: "",
};
const keyList = ["a", "b", "c", "d"].map((x, i) => ({ id: "aaaaaaaa" + x, name: "Key " + x.toUpperCase(), masked: "sk-…" + x, on: true, active: i === 0 }));
const ok = (model) => ({ ok: true, ms: 120, model, protocol: "chat" });
const no = (model, status, error, refused) => ({ ok: false, ms: 90, model, protocol: "chat", ...(status ? { status } : {}), error, ...(refused ? { refused } : {}) });
const timeout = (model) => no(model, 0, "no answer in 20s");
// what each key answered, by model
const answers = {
  multi: {
    // all models: m2 refused, m4 timed out
    aaaaaaaaa: [ok("m1"), no("m2", 403, "Model access denied.", true), ok("m3"), timeout("m4")],
    // its own m1, m2, m3: m1 timed out, m3 refused, m4 (not its) refused
    aaaaaaaab: [timeout("m1"), ok("m2"), no("m3", 404, "model_not_found", true), no("m4", 404, "model_not_found", true)],
    // a dead key: refused itself, not its models
    aaaaaaaac: ids.map((m) => no(m, 401, "Invalid API key")),
    // a rate limit drops nothing
    aaaaaaaad: [ok("m1"), no("m2", 429, "rate limit reached"), ok("m3"), ok("m4")],
  },
};
answers.fine = Object.fromEntries(keyList.map((k) => [k.id, ids.map(ok)]));

function serve(lang, posts) {
  const own = { multi: { aaaaaaaab: ["m1", "m2", "m3"] }, fine: {} };
  const list = () => ({
    providers: [
      { ...base, id: "multi", name: "Qwen keys", keyList, accountModels: own.multi },
      { ...base, id: "fine", name: "Fine keys", keyList, accountModels: own.fine },
    ], presets: [], excluded: [], gateway: { running: true, window: true },
  });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/provider/test") {
      const body = route.request().postDataJSON();
      assert.equal(body.every, true, "every ticked key is tested");
      const by = answers[body.id];
      return json({ keys: keyList.map((k) => ({ id: k.id, name: k.name, results: (body.test || []).map((m) => by[k.id][ids.indexOf(m)]) })) });
    }
    if (url.pathname === "/api/provider/accountmodels") {
      const body = route.request().postDataJSON();
      posts.push(body);
      own[body.id][body.account] = body.allow;
      return json(list());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const widths = (process.env.WIDTHS || "900,390").split(",").map(Number);
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}: Test models sets each key's models from what it was refused`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-key-fit.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang, posts));
        const tr = (s, v) => page.evaluate(([s, v]) => t(s, v), [s, v]);
        const open = async (row) => {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: row }).first().click();
          await page.locator(".editor .mchips .mchip").first().waitFor();
          await page.locator(".editor .mfoot").getByRole("button", { name: await tr("Test models"), exact: true }).click();
          await page.locator(".editor .works-only").waitFor();
        };

        // every key answered every model: nothing to set
        await open("Fine keys");
        assert.equal(await page.locator(".editor .key-fit").count(), 0, "no action when every key answered");

        await open("Qwen keys");
        const fit = page.locator(".editor .key-fit");
        await fit.waitFor();
        assert.equal((await fit.textContent()).trim(), await tr("Keys: working only"));
        // beside Working only, on its row, inside the window
        const [w, f] = [await page.locator(".editor .works-only").boundingBox(), await fit.boundingBox()];
        assert(f.x >= 0 && f.x + f.width <= width + 1, `in the window: ${JSON.stringify(f)}`);
        assert(Math.abs(f.y - w.y) < 2 || f.y > w.y, `after Working only: ${JSON.stringify([w, f])}`);
        const title = await fit.getAttribute("title");
        const wantTip = [await tr("{who} no longer serves {models}", { who: "Key A", models: "m2" }), await tr("{who} no longer serves {models}", { who: "Key B", models: "m3" })].join("\n");
        assert.equal(title, wantTip, "names each key and the models it was refused, nothing timed out, rate limited or dead");

        await fit.click();
        await page.waitForFunction(() => !document.querySelector(".editor .key-fit"));
        assert.deepEqual(posts.map(({ id, account, allow }) => ({ id, account, allow })), [
          { id: "multi", account: "aaaaaaaaa", allow: ["m1", "m3", "m4"] },
          { id: "multi", account: "aaaaaaaab", allow: ["m1", "m2"] },
        ], "each key keeps what it wasn't refused, its own list narrowed, the others untouched");
        assert.deepEqual(posts[0].offered, ids, "picked from the provider's models, as the key's pill picks");
        // the keys' pills say it, as any key's own list does
        const pills = await page.locator(".amodels.set").allTextContents();
        assert.deepEqual(pills.map((x) => x.trim()).sort(), [await tr("{n} models", { n: 2 }), await tr("{n} models", { n: 3 })].sort());
        assert.deepEqual(errors, []);
      });
    }
  }
}
