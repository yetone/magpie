// Run with Node's test runner and Playwright on the module path; see README.md.
// 33333 on Discord: a relay whose list changes by the hour, glm-6.3 picked
// alone. While its list lacks glm-6.3 it serves none, not all the others:
// its card says which model isn't listed (it read "no models exposed"), its
// editor opens in Picked only with the reason under the chips, and a Save of
// another setting goes through and says nothing of the pick, so it is still
// waited for. Vendor's list clicked and saved gives the pick up (an empty
// delisted). Fetch models that drops the only pick leaves the open editor
// waiting for it too, not on Vendor's list.
// In every language, Chromium and WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", responses: "", anthropic: "", catalog: "", chosen: [], fetched: new Date(Date.now() - 3600e3).toISOString(), agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
};
const off = ["qwen-4", "deepseek-v5"].map((id) => ({ id, name: id, on: false }));
const relay = { ...base, id: "router", name: "Router", host: "router.example.com", chat: "https://router.example.com/v1", models: off, exposed: 0, picksAway: ["glm-6.3"] };
const two = { ...base, id: "pair", name: "Pair", host: "pair.example.com", chat: "https://pair.example.com/v1", models: off, exposed: 0, picksAway: ["glm-6.3", "glm-5.1"] };
const live = { ...base, id: "live", name: "Live", host: "live.example.com", chat: "https://live.example.com/v1", chosen: ["glm-6.3"], exposed: 1, models: [{ id: "glm-6.3", name: "glm-6.3", on: true }, ...off] };

function serve(lang, saves) {
  let now = live;
  const list = () => ({ providers: [relay, two, now], presets: [], excluded: [], gateway: { running: true, window: true } });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(list());
    if (url.pathname === "/api/provider/models") {
      now = { ...live, chosen: [], exposed: 0, models: off, picksAway: ["glm-6.3"] };
      return json({ count: 2, dropped: ["glm-6.3"], provider: now });
    }
    if (url.pathname === "/api/provider/save") { saves.push(req.postDataJSON()); return json(list()); }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { save: "Save", one: "glm-6.3 isn't listed now", two: "2 picked models aren't listed now", hint: "glm-6.3: not in its list now" },
  zh: { save: "保存", one: "glm-6.3 目前不在列表中", two: "所选的 2 个模型目前不在列表中", hint: "glm-6.3：不在供应商当前的模型列表中" },
  "zh-TW": { save: "儲存", one: "glm-6.3 目前不在列表中", two: "所選的 2 個模型目前不在列表中", hint: "glm-6.3：不在供應商目前的模型清單中" },
  ja: { save: "保存", one: "glm-6.3 は現在リストにありません", two: "選択した 2 件のモデルは現在リストにありません", hint: "glm-6.3：現在リストにないため" },
  de: { save: "Speichern", one: "glm-6.3 ist derzeit nicht gelistet", two: "2 gewählte Modelle sind derzeit nicht gelistet", hint: "glm-6.3: derzeit nicht in der Liste" },
  ko: { save: "저장", one: "glm-6.3은(는) 지금 목록에 없음", two: "선택한 모델 2개가 지금 목록에 없음", hint: "glm-6.3: 지금 목록에 없어서" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a provider whose only pick isn't listed now waits for it and says so`, async (t) => {
        const w = words[lang];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-provider-picks-away.png`) });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], saves = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, saves));
        await page.goto("http://magpie.test/?view=providers");
        const row = (name) => page.locator(".row.provider", { hasText: name });
        const sub = async (name) => (await row(name).locator(".sub").innerText()).trim();
        await row("Router").waitFor();
        assert.ok((await sub("Router")).endsWith(w.one), await sub("Router"));
        assert.ok((await sub("Pair")).endsWith(w.two), await sub("Pair"));

        const editor = page.locator("#modal:not([hidden]) .editor");
        const chip = (id) => editor.locator(".mchips .mchip", { hasText: id });
        const mode = () => editor.locator(".mserves .opt.on").getAttribute("data-serves");
        const hint = editor.getByText(w.hint, { exact: false });
        const save = async () => {
          const n = saves.length;
          await editor.locator(".bar").getByRole("button", { name: w.save, exact: true }).click();
          for (let i = 0; i < 100 && saves.length === n; i++) await page.waitForTimeout(50);
          assert.equal(saves.length, n + 1, "saved");
          await editor.waitFor({ state: "detached" }).catch(() => {});
          return saves[n];
        };

        // opened: Picked only, none drawn as served, the reason said
        await row("Router").click();
        await hint.waitFor();
        assert.equal(await mode(), "picked");
        assert.equal(await editor.locator(".mchips .mchip.on, .mchips .mchip.auto").count(), 0, "none drawn as served");
        // saved as it is: the pick is still waited for
        let sent = await save();
        assert.ok(!("delisted" in sent), "nothing said of the pick away");
        assert.deepEqual([sent.models || [], !!sent.noModels], [[], false]);

        // Vendor's list and back is as opened
        await row("Router").click();
        await hint.waitFor();
        await editor.locator(".mserves .opt[data-serves=list]").click();
        assert.equal(await hint.count(), 0, "no reason under Vendor's list");
        await editor.locator(".mserves .opt[data-serves=picked]").click();
        await hint.waitFor();
        // Vendor's list saved gives it up
        await editor.locator(".mserves .opt[data-serves=list]").click();
        sent = await save();
        assert.deepEqual(sent.delisted, [], "the pick given up");
        assert.deepEqual([sent.models || [], !!sent.noModels], [[], false]);

        // Fetch models that drops the only pick: waiting for it
        await row("Live").click();
        await chip("glm-6.3").waitFor();
        assert.equal(await mode(), "picked");
        await editor.locator(".fetch-models").click();
        await hint.waitFor();
        assert.equal(await mode(), "picked");
        sent = await save();
        assert.ok(!("delisted" in sent), "still waited for after Fetch models");
        assert.deepEqual(errors, []);
      });
    }
  }
}
