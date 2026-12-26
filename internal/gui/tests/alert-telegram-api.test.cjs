// Run with Node's test runner and Playwright on the module path; see README.md.
// Telegram's Bot API server of one's own (Hexguu on X: api.telegram.org is
// blocked where they are): its row is the last in Settings › Allowances'
// one Advanced, at the page's foot after Alerts (devjia on Discord: Alerts
// had an Advanced of its own beside the page's), shut until a server is
// set. The
// address is saved through alert-channels on Save or Enter, kept as typed
// while Telegram's own row is saved beside it, refused when it isn't one,
// opens the fold once saved, and goes back to Telegram's own when cleared.
// Every language, wide and narrow, both engines; the API is faked here, and
// nothing reaches the network.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, settingsDrawn, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const TOKEN = "7123456789:AAHguiTokenForTestsOnly_abcdefghij";
const OWN = "https://tg.example.com/bot-api";

function server(lang, posts, start = {}) {
  const fixed = {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", dock: false, dockWindow: false, proxy: "",
    redact: true, redactPersonal: false, redactWords: [], codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "",
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "", version: "0.1.900", dir: "~/.config/magpie",
    gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, turnDoneAlert: 0, featuresOff: [], ...start,
  };
  let cur = fixed;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false,featuresOff:[]};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: fixed.fx });
    if (url.pathname === "/api/settings/alert-channels") {
      const body = req.postDataJSON();
      posts.push({ path: "channels", ...body });
      const next = { ...cur };
      // as api.go keeps it: trimmed, no slash at its end, Telegram's own as ""
      if ("telegramAPI" in body) {
        const v = body.telegramAPI.trim().replace(/\/+$/, "");
        if (v && !/^https?:\/\/[^/@?#\s]+/.test(v)) return route.fulfill({ status: 400, json: { error: "a Telegram Bot API server is an http:// or https:// address" } });
        if (v && v !== "https://api.telegram.org") next.telegramAPI = v; else delete next.telegramAPI;
      }
      if ("telegramToken" in body) next.telegramSet = !!body.telegramToken && !!body.telegramChat;
      if ("telegramChat" in body) next.telegramChat = body.telegramChat;
      if (!next.telegramSet) delete next.telegramSet;
      cur = next;
      return json(cur);
    }
    if (url.pathname === "/api/settings") return json(cur);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { more: "Advanced", name: "Telegram API server", save: "Save" },
  zh: { more: "高级", name: "Telegram API 服务器", save: "保存" },
  "zh-TW": { more: "進階", name: "Telegram API 伺服器", save: "儲存" },
  ja: { more: "詳細設定", name: "Telegram API サーバー", save: "保存" },
  de: { more: "Erweitert", name: "Telegram-API-Server", save: "Speichern" },
};

async function open(engine, lang, width, t, posts, start) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-alert-telegram-api.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, posts, start));
  await watchSettingsReads(page);
  await page.goto("http://magpie.test/?view=settings&tab=usage");
  await settingsDrawn(page);
  return { page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [900, 380]) {
      test(`${engine} ${lang} ${width}px: Telegram's Bot API server is set under Allowances' Advanced and cleared`, async (t) => {
        const posts = [];
        const { page, errors } = await open(engine, lang, width, t, posts);
        const w = words[lang];
        const posted = async (n) => { for (let i = 0; i < 250 && posts.length < n; i++) await page.waitForTimeout(20); assert.equal(posts.length, n, "posts " + JSON.stringify(posts)); return posts[n - 1]; };
        const fold = page.locator("#usageMore"), api = page.locator("#telegramApiBox input.tg-api-input");
        await api.waitFor({ state: "attached" });

        // the page's one Advanced, under the Alerts list, shut; its row is
        // the fold's last but ntfy's server, with no words under it
        assert.equal(await page.evaluate(() => document.querySelector("#alertList").nextElementSibling.id), "usageMore");
        assert.equal(await page.locator("#setPage-usage details.adv-fold").count(), 1, "one Advanced");
        assert.deepEqual(await fold.evaluate((d) => [...d.querySelector(".list").children].slice(-2).map((r) => r.id)), ["telegramApiRow", "ntfyServerRow"]);
        assert.equal(await fold.evaluate((d) => d.open), false, "the fold is open with nothing set");
        assert.equal((await fold.locator("summary").textContent()).trim(), w.more);
        await reach(page, fold.locator("summary"));
        await fold.locator("summary").click();
        await api.waitFor();
        assert.equal((await page.locator("#telegramApiRow .name").textContent()).trim(), w.name);
        assert.equal(await page.locator("#telegramApiRow .sub").count(), 0, "no words under the name");
        assert.equal(await api.getAttribute("placeholder"), "https://api.telegram.org");
        assert.equal(await api.getAttribute("type"), "url");
        assert.equal(await api.getAttribute("aria-label"), w.name);
        assert.equal(await api.inputValue(), "");
        assert.deepEqual(await page.locator("#telegramApiBox button").allTextContents(), [w.save]);
        // the fold leaves room above it
        const gap = await page.evaluate(() => document.querySelector("#usageMore").getBoundingClientRect().top - document.querySelector("#alertList").getBoundingClientRect().bottom);
        assert.ok(gap >= 6, "gap above the fold " + gap);

        // not an address: refused, and what was typed stays
        await api.fill("tg.example.com");
        await api.press("Enter");
        assert.deepEqual(await posted(1), { path: "channels", telegramAPI: "tg.example.com" });
        await page.waitForTimeout(150);
        assert.equal(await api.inputValue(), "tg.example.com");

        // typed, then Telegram's own row is saved: the draft stays through the repaint
        await api.fill(OWN + "/");
        await page.locator("#telegramBox input.chat-telegramToken").fill(TOKEN);
        await page.locator("#telegramBox input.chat-telegramChat").fill("42");
        await page.locator("#telegramBox .bark-save").click();
        assert.deepEqual(await posted(2), { path: "channels", telegramToken: TOKEN, telegramChat: "42" });
        await page.locator("#telegramBox .bark-key").waitFor();
        assert.equal(await api.inputValue(), OWN + "/", "the draft was lost in the repaint");
        await api.press("Enter");
        assert.deepEqual(await posted(3), { path: "channels", telegramAPI: OWN + "/" });
        await page.waitForFunction((v) => document.querySelector("#telegramApiBox input").value === v, OWN);
        assert.equal(await fold.evaluate((d) => d.open), true);

        const over = await page.evaluate(() => {
          const rows = [...document.querySelectorAll("#telegramApiRow, #telegramRow")];
          return rows.flatMap((row) => { const r = row.getBoundingClientRect(); return [...row.querySelectorAll("*")].filter((e) => e.getBoundingClientRect().right > Math.max(r.right, innerWidth) + 1).map((e) => e.className || e.id); });
        });
        assert.deepEqual(over, [], "nothing past the edge");
        const box = await api.boundingBox();
        assert.ok(box.width >= 120, "the field is too narrow to type in: " + box.width);

        // A settings repaint between pressing and releasing Save must still
        // submit the draft once, restoring Telegram's own server.
        await api.fill("");
        const go = page.locator("#telegramApiBox .bark-save");
        await reach(page, go);
        await go.hover();
        await page.mouse.down();
        await page.mouse.move(1, 1);
        await page.mouse.up();
        assert.equal(posts.length, 3, "dragging away cancels Save");
        await go.evaluate((b) => b.addEventListener("mousedown", () => renderSettings(), { once: true }));
        await go.click();
        assert.deepEqual(await posted(4), { path: "channels", telegramAPI: "" });
        await page.waitForFunction(() => !document.querySelector("#telegramApiBox input").value);
        assert.deepEqual(errors, []);
      });
    }
    test(`${engine} ${lang}: a saved Bot API server opens Allowances' Advanced on its own`, async (t) => {
      const { page, errors } = await open(engine, lang, 900, t, [], { telegramAPI: OWN, telegramSet: true, telegramChat: "42" });
      const api = page.locator("#telegramApiBox input.tg-api-input");
      await api.waitFor();
      assert.equal(await page.locator("#usageMore").evaluate((d) => d.open), true);
      assert.equal(await api.inputValue(), OWN);
      assert.deepEqual(errors, []);
    });
  }
}
