// Run with Node's test runner and Playwright on the module path; see README.md.
// 小八 on Discord: a routing group of embedding models, whose providers are
// "routing only", answered /v1/embeddings from its second member, and its
// editor drew that member grey, "No provider serves it now": the page asked
// the chat lists alone, which keep an embedding model out. The server says
// a member is ready by the API its model is made for (/api/groups' ready
// and serves), and the page goes by it:
// - In the editor, the row isn't struck; it has the model's own name, the
//   provider's icon and name, and says it is an embedding model. It offers
//   no reasoning. A member no provider serves is struck as before.
// - A manual group's chip says the same.
// - A speech model's Test says magpie has no request to test it with.
// In every language, Chromium and WebKit. Not one <select>.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const emb = "moark/emb-a", lost = "nobody/emb-b", tts = "apis/tts-a", chat = "apis/text";
const models = [{ id: chat, name: "text", provider: "apis", providerName: "APIs", icon: "generic", efforts: ["low", "high"] }];
const infos = {
  [emb]: { ready: true, provider: "moark", name: "Moark", icon: "openai", model: "emb-a", on: 1, serves: "embedding" },
  [lost]: { ready: false },
  [tts]: { ready: true, provider: "apis", name: "APIs", icon: "generic", model: "tts-a", on: 1, serves: "speech" },
  [chat]: { ready: true, provider: "apis", name: "APIs", icon: "generic", model: "text", on: 1 },
};
const group = (id, routing, members) => ({ id, name: id, members, off: [], routing, ready: true, memberInfo: members.map((m) => ({ id: m, ...infos[m] })) });

const words = {
  en: { edit: "Edit", emb: "Embedding model", tts: "Speech model" },
  zh: { edit: "编辑", emb: "嵌入模型", tts: "语音合成模型" },
  "zh-TW": { edit: "編輯", emb: "嵌入模型", tts: "語音合成模型" },
  ja: { edit: "編集", emb: "埋め込みモデル", tts: "音声合成モデル" },
  de: { edit: "Bearbeiten", emb: "Embedding-Modell", tts: "Sprachsynthesemodell" },
  ko: { edit: "편집", emb: "임베딩 모델", tts: "음성 합성 모델" },
};

function serve(lang) {
  const groups = () => ({
    models, drawers: [], pools: [],
    groups: [group("vectors", "order", [emb, lost]), group("pick", "manual", [emb, lost]), group("mixed", "order", [chat, emb, tts])],
  });
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) return json(groups());
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: a member made for another API than chat reads as served`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 1400 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang));
      await page.goto("http://magpie.test/?view=groups");

      // the manual group's chips
      const pick = page.locator('.rt-group[data-id="pick"]');
      await pick.waitFor();
      const chip = (id) => pick.locator(`.rt-pick[data-member="${id}"]`);
      assert.equal(await chip(emb).evaluate((b) => b.classList.contains("off")), false, "the embedding member's chip is struck");
      assert.equal(await chip(emb).locator(".n").textContent(), "emb-a");
      assert.equal(await chip(emb).locator("small").first().textContent(), `Moark · ${w.emb}`);
      assert.equal(await chip(lost).evaluate((b) => b.classList.contains("off")), true, "a member no provider serves isn't struck");

      // the editor's rows
      const open = async (id, n) => {
        await page.locator(`.rt-group[data-id="${id}"]`).locator("button", { hasText: w.edit }).click();
        const rows = page.locator(".rt-gedit .fbl").first().locator(".fbrow");
        await rows.nth(n - 1).waitFor();
        assert.equal(await rows.count(), n);
        return rows;
      };
      const off = (row) => row.evaluate((r) => r.classList.contains("off") || r.classList.contains("nochat"));
      const struck = (row) => row.locator(".n > span").first().evaluate((e) => getComputedStyle(e).textDecorationLine.includes("line-through"));
      const rows = await open("vectors", 2);
      assert.equal(await off(rows.nth(0)), false, "the embedding member's row is greyed");
      assert.equal(await struck(rows.nth(0)), false, "the embedding member's name is struck");
      assert.equal(await rows.nth(0).getAttribute("title") || "", "", "its row says something is wrong with it");
      assert.equal(await rows.nth(0).locator(".n > span").first().textContent(), "emb-a");
      assert.equal(await rows.nth(0).locator(".n small").first().textContent(), `Moark · ${w.emb}`);
      assert.equal(await rows.nth(0).locator(".rt-fixed").count(), 0, "an embedding model is offered a reasoning level");
      assert.equal(await off(rows.nth(1)), true, "a member no provider serves isn't greyed");
      assert((await rows.nth(1).getAttribute("title")).includes(lost), "it doesn't say no provider serves it");
      await page.keyboard.press("Escape");

      // beside a chat model, whose row is as it was
      const mixed = await open("mixed", 3);
      for (const i of [0, 1, 2]) assert.equal(await off(mixed.nth(i)), false, `row ${i} is greyed`);
      assert.equal(await mixed.nth(0).locator(".rt-fixed").count(), 1, "the chat member lost its reasoning button");
      assert.equal(await mixed.nth(0).locator(".n small").first().textContent(), "APIs");
      assert.equal(await mixed.nth(2).locator(".n small").first().textContent(), `APIs · ${w.tts}`);
      const test = (i) => mixed.nth(i).locator(".rt-mtest").getAttribute("title");
      assert((await test(2)).startsWith(w.tts), "a speech model's Test doesn't say it can't be tested");
      assert.equal(await test(1), await test(0), "an embedding model can't be tested as a chat model is");

      assert.equal(await page.locator("select").count(), 0, "a native select");
      assert.deepEqual(errors, []);
    });
  }
}
