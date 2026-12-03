// Run with Node's test runner and Playwright on the module path; see README.md.
// Sun QAQ on Discord: a routing group of Hy4-Flash, Hy-Image-3.5-preview
// and seedance-2-5 sent its chats on to the image and video models once
// Hy4-Flash failed. The gateway passes such members over for a chat now
// (provider.MakesOnly), and the Routing page says so from the same answer
// (/api/groups' makes):
// - In the editor, the image and video members' rows say what they are,
//   have their names struck, say chats skip them with why on hover, and
//   offer no reasoning; the chat member's row is as it was.
// - On a manual group's card, their pick chips are struck and say it.
// - A group of image models only says nothing of chats: it is one to draw on.
// In every language, Chromium and WebKit. Not one <select>.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const hy = "tokenhub/Hy4-Flash", img = "tokenhub/Hy-Image-3.5-preview", video = "tokenhub/seedance-2-5";
const models = [
  { id: hy, name: "Hy4-Flash", providerName: "TokenHub", icon: "generic", efforts: ["low", "high"] },
  { id: img, name: "Hy-Image-3.5-preview", providerName: "TokenHub", icon: "generic", makes: "image" },
  { id: video, name: "seedance-2-5", providerName: "TokenHub", icon: "generic", makes: "video" },
  { id: "tokenhub/Hy-Image-3", name: "Hy-Image-3", providerName: "TokenHub", icon: "generic", makes: "image" },
];
const info = (id) => ({ id, ready: true, provider: "tokenhub", makes: models.find((m) => m.id === id).makes });
const group = (id, routing, members) => ({ id, name: id, members, off: [], routing, ready: true, memberInfo: members.map(info) });

const words = {
  en: { edit: "Edit", image: "Image model", video: "Video model", skip: "chats skip it", why: "answers no chat" },
  zh: { edit: "编辑", image: "生图模型", video: "视频模型", skip: "对话不走它", why: "不回复对话" },
  "zh-TW": { edit: "編輯", image: "生圖模型", video: "影片模型", skip: "對話不走它", why: "不回覆對話" },
  ja: { edit: "編集", image: "画像モデル", video: "動画モデル", skip: "チャットは送られません", why: "チャットには答えない" },
  de: { edit: "Bearbeiten", image: "Bildmodell", video: "Videomodell", skip: "Chats überspringen es", why: "beantwortet keinen Chat" },
};

function serve(lang) {
  const groups = () => ({
    models, drawers: [], pools: [],
    groups: [group("group-3", "order", [hy, img, video]), group("pick", "manual", [hy, img, video]), group("drawn", "order", [img, "tokenhub/Hy-Image-3"])],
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
    test(`${engine} ${lang}: a group's image and video members say chats skip them`, async (t) => {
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
      assert.equal(await chip(hy).evaluate((b) => b.classList.contains("off")), false, "the chat member's chip is struck");
      assert.equal(await chip(hy).getByText(w.skip).count(), 0);
      for (const [id, kind] of [[img, w.image], [video, w.video]]) {
        assert.equal(await chip(id).evaluate((b) => b.classList.contains("off")), true, `${id}'s chip isn't struck`);
        assert((await chip(id).textContent()).includes(kind), `${id}'s chip doesn't say it is an ${kind}`);
        assert.equal(await chip(id).getByText(w.skip).count(), 1, `${id}'s chip doesn't say chats skip it`);
        assert((await chip(id).getAttribute("title")).includes(w.why), `${id}'s chip doesn't say why on hover`);
      }

      // the editor's rows
      const card = page.locator('.rt-group[data-id="group-3"]');
      await card.locator("button", { hasText: w.edit }).click();
      const rows = page.locator(".rt-gedit .fbl").first().locator(".fbrow");
      await rows.nth(2).waitFor();
      assert.equal(await rows.count(), 3);
      const first = rows.nth(0);
      assert.equal(await first.evaluate((r) => r.classList.contains("nochat")), false, "the chat member is said to skip chats");
      assert.equal(await first.getByText(w.skip).count(), 0);
      assert.equal(await first.locator(".rt-fixed").count(), 1, "the chat member lost its reasoning button");
      for (const [i, kind] of [[1, w.image], [2, w.video]]) {
        const row = rows.nth(i);
        assert.equal(await row.evaluate((r) => r.classList.contains("nochat")), true, `row ${i} isn't marked`);
        assert((await row.locator(".n small").first().textContent()).includes(kind), `row ${i} doesn't say it is an ${kind}`);
        assert.equal(await row.locator(".n small.rt-nochat").textContent(), w.skip);
        assert((await row.getAttribute("title")).includes(w.why), `row ${i} doesn't say why on hover`);
        assert.equal(await row.locator(".rt-fixed").count(), 0, `row ${i} offered a reasoning level`);
        const name = row.locator(".n > span").first();
        assert.match(await name.evaluate((e) => getComputedStyle(e).textDecorationLine), /line-through/, `row ${i}'s name isn't struck`);
        assert.doesNotMatch(await row.locator(".n small.rt-nochat").evaluate((e) => getComputedStyle(e).textDecorationLine), /line-through/, "the note is struck");
      }
      await page.keyboard.press("Escape");

      // a group of image models only
      const drawn = page.locator('.rt-group[data-id="drawn"]');
      await drawn.locator("button", { hasText: w.edit }).click();
      const dRows = page.locator('.rt-gedit .fbl').first().locator(".fbrow");
      await dRows.nth(1).waitFor();
      assert.equal(await page.locator(".rt-gedit .fbrow.nochat").count(), 0, "a group to draw on says chats skip its members");
      assert.equal(await page.locator(".rt-gedit").getByText(w.skip).count(), 0);

      assert.equal(await page.locator("select").count(), 0, "a native select");
      assert.deepEqual(errors, []);
    });
  }
}
