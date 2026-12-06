// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Models › Images' Image recognition picker: Off's note said
// "images turned away" (zh 带图的请求被拒绝), which BoYanZh (Discord
// #feedback) read as Off turning away every request with an image. It
// doesn't: Off only means no model describes images, so a model that can
// see is sent them as before, and only a request whose latest message has
// one and goes to a model that can't see is turned away (vision.go's seer
// and noSeerNote, TestKnownTextOnlyModelRejectsImagesBeforeUpstream). The
// note now says no description is made for models that can't see. Every
// language, wide and at a phone's width, Chromium and WebKit; no backend,
// the API is faked here. MAGPIE_ASSETS selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [{ id: "codex/gpt-6.1-sol", name: "GPT-6.1 Sol", provider: "codex", providerName: "Codex", icon: "openai" }],
    visionAuto: "codex/gpt-6.1-sol",
    imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, cur) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// Off's label and note in each language; a note that says requests or
// images are turned away is the misreading this guards
const want = {
  en: { off: "Off", note: "no description for models that can't see" },
  zh: { off: "关闭", note: "不为看不了图的模型描述图片" },
  "zh-TW": { off: "關閉", note: "不為看不了圖的模型描述圖片" },
  ja: { off: "オフ", note: "画像を認識できないモデルへの説明なし" },
  de: { off: "Aus", note: "keine Bildbeschreibung für Textmodelle" },
};
const refused = /turned away|reject|拒绝|拒絕|拒否|abgelehnt/i;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Image recognition's Off says no description, not that images are turned away", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-vision-off-note-${name}.png`), buf);
      }
      await browser.close();
    });
    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(want))) {
      const w = want[lang];
      for (const width of [1100, 390]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          const page = await context.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, settingsPayload(lang, {})));
          await page.goto("http://magpie.test/?view=settings&tab=models");
          const button = page.locator("#imagesList .row").nth(0).locator("button.rt-cond");
          await button.waitFor();
          const b = await button.boundingBox();
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
          await page.locator("#pop").waitFor({ state: "visible" });
          const off = page.locator("#list li:not(.group)").nth(1);
          assert((await off.innerText()).trim().startsWith(w.off), await off.innerText());
          const note = off.locator("span.n");
          const text = (await note.textContent()).trim();
          assert.equal(text, w.note);
          assert.doesNotMatch(text, refused);
          // the note reads whole, at a phone's width too
          assert.equal(await note.getAttribute("title"), w.note);
          assert.equal(await note.evaluate((n) => n.scrollWidth > n.clientWidth + 1), false, "the note is cut");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 0, "no sideways scroll");
          shots.push([`${lang}-${width}`, await page.screenshot()]);
          assert.deepEqual(errors, []);
          await context.close();
        });
      }
    }
  });
}
