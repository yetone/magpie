// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's classifier is a decision model, asked on System One,
// or a chat model, asked in words (IceCodeNew in #10832, new_niu_ma on X:
// under their providers' names the two read alike). The classifier
// picker lists the decision models in a section of their own, System One,
// and a chat model of the same provider under the provider. The ⓘ beside
// the pick says what a turn does when no classifier can say. The intent
// confidence (Group.IntentSure, #10601) is under Advanced while a
// classifier is asked on System One, in percent: a value past 100 is
// not saved, one typed is, and an empty box saves none. A trace says when
// the one that decided was asked on System One. Chromium and WebKit,
// every language, at a wide and a phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/opus", name: "opus", providerName: "A", icon: "generic", context: 1000000, ready: true },
  { id: "b/flash", name: "flash", providerName: "B", icon: "generic", context: 1000000, ready: true },
  { id: "ts/chat-mini", name: "chat-mini", providerName: "TypeSafe", icon: "generic", context: 200000, ready: true },
  { id: "ts/chat-big", name: "chat-big", providerName: "TypeSafe", icon: "generic", context: 200000, ready: true },
];
const deciders = [{ id: "ts/jev-latest", name: "jev-latest", providerName: "TypeSafe", icon: "generic" }];
const member = (id) => ({ id, ready: true, context: 1000000 });
const group = (id, name, extra) => ({ id, name, members: ["a/opus", "b/flash"], routing: "order", ready: true,
  rules: [{ use: "a/opus", intent: "complex" }], memberInfo: ["a/opus", "b/flash"].map(member), ...extra });
const groups = () => ({
  models, deciders, pools: [],
  groups: [group("so", "Decided", { classifier: "ts/jev-latest", intentSure: 0.25 }), group("chat", "Chatted", { classifier: "ts/chat-mini" })],
});
const now = Date.now();
const route = {
  id: 7, seq: 7, time: new Date(now - 2000).toISOString(), agent: "claude", model: "so", provider: "a", done: true, status: 200, ms: 900, tokens: 9000,
  group: { id: "so", name: "Decided", members: ["a/opus", "b/flash"] },
  order: [{ id: "a", provider: "a", name: "A", kind: "key", model: "opus", known: true }],
  tries: [{ id: "a", model: "opus", start: new Date(now - 2000).toISOString(), done: true, ms: 800, status: 200 }],
  rule: { n: 1, use: "a/opus", turn: 2, tokens: 9000,
    classified: { by: "ts/jev-latest", via: "systemone", intents: ["complex"], intent: "complex", said: "complex", ms: 300 } },
};

const words = {
  en: { edit: "Edit", save: "Save", so: "ts/jev-latest on System One", sure: "Intent confidence",
    none: "When no classifier can say, the turn keeps the intent the turn before had" },
  zh: { edit: "编辑", save: "保存", so: "ts/jev-latest（System One）", sure: "意图置信度", none: "所有意图判断模型都无法判断时" },
  "zh-TW": { edit: "編輯", save: "儲存", so: "ts/jev-latest（System One）", sure: "意圖置信度", none: "所有意圖判斷模型都無法判斷時" },
  ja: { edit: "編集", save: "保存", so: "ts/jev-latest（System One）", sure: "インテントの確信度", none: "どの分類モデルも答えられない場合" },
  de: { edit: "Bearbeiten", save: "Speichern", so: "ts/jev-latest über System One", sure: "Absichtssicherheit", none: "Kann kein Klassifikator antworten" },
};

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let first = true;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      const routes = first ? [route] : [];
      first = false;
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// wheel to a control, as the reader would (the page keeps still for any
// other scroll), and click it where it is
async function press(page, loc) {
  const height = page.viewportSize().height;
  await page.mouse.move(Math.min(550, (page.viewportSize().width / 2) | 0), 300);
  for (let i = 0; i < 30; i++) {
    const y = (await loc.boundingBox()).y;
    if (y > 80 && y < height - 160) break;
    await page.mouse.wheel(0, y < 80 ? -300 : 300);
    await page.waitForTimeout(150);
  }
  const b = await loc.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
}
const saves = (posts) => posts.filter((p) => p.path === "/api/groups/save");
// the picker's list as [section, [labels]], in order
const sections = (page) => page.locator("#list").evaluate((list) => {
  const out = [];
  for (const li of list.children) {
    if (li.classList.contains("group")) out.push([li.textContent.trim(), []]);
    else if (out.length) out.at(-1)[1].push(li.querySelector(".v")?.textContent.trim());
  }
  return out;
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a classifier on System One is told apart`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-group").first().waitFor({ state: "attached" });

        // the trace: the one that decided was asked on System One
        await page.waitForFunction((s) => document.documentElement.innerText.includes(s), w.so).catch(() => {});
        const said = await page.evaluate(() => document.documentElement.innerText);
        assert(said.includes(w.so), `asked on System One: ${said.slice(0, 3000)}`);
        await page.evaluate(() => window.show("groups"));
        const so = page.locator('.rt-group[data-id="so"]');
        await so.waitFor();

        await press(page, so.locator("button", { hasText: w.edit }));
        const ed = page.locator(".rt-gedit");
        const cls = ed.locator(".rt-classifier");
        await cls.waitFor();

        // the ⓘ says what a turn does when none can say
        const tip = await cls.locator(".rt-pickrow > .rt-info").getAttribute("aria-label");
        assert(tip.includes(w.none), `the fallback said: ${tip}`);
        assert(tip.includes("System One"), `asked on System One: ${tip}`);

        // Advanced opens with the group's own confidence, in percent
        const sure = ed.locator("input.rt-sure-in");
        await sure.waitFor();
        assert(await sure.isVisible(), "under Advanced, shown");
        assert.equal(await sure.inputValue(), "25");
        assert.equal(await ed.locator("label", { hasText: w.sure }).count(), 1);
        const over = await page.evaluate(() => {
          const e = document.querySelector(".rt-gedit").getBoundingClientRect();
          return [...document.querySelectorAll(".rt-sure-wrap, .rt-sure-wrap *")].filter((x) => x.offsetParent && x.getBoundingClientRect().right > e.right + 1).map((x) => x.className || x.tagName);
        });
        assert.deepEqual(over, [], "nothing past the editor's side");

        // past 100 isn't saved
        await sure.fill("150");
        assert.equal(await sure.getAttribute("aria-invalid"), "true");
        const n = saves(posts).length;
        await press(page, ed.locator("button.primary", { hasText: w.save }));
        await page.waitForTimeout(200); // a save would post at once
        assert.equal(saves(posts).length, n, "not saved");
        assert(await ed.isVisible(), "the editor stays");

        await sure.fill("60");
        assert.equal(await sure.getAttribute("aria-invalid"), "false");
        await press(page, ed.locator("button.primary", { hasText: w.save }));
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        assert.equal(saves(posts).at(-1).body.intentSure, 0.6);

        // emptied, it saves none: magpie's 40%
        await press(page, so.locator("button", { hasText: w.edit }));
        await sure.waitFor();
        await sure.fill("");
        await press(page, ed.locator("button.primary", { hasText: w.save }));
        await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
        assert.equal(saves(posts).at(-1).body.intentSure ?? null, null);

        // a group asking a chat model has no such box
        const chat = page.locator('.rt-group[data-id="chat"]');
        await press(page, chat.locator("button", { hasText: w.edit }));
        await ed.locator(".rt-classifier").waitFor();
        assert.equal(await ed.locator("input.rt-sure-in").isVisible(), false, "no confidence for a chat model");
        const chatTip = await ed.locator(".rt-classifier .rt-pickrow > .rt-info").getAttribute("aria-label");
        assert(chatTip.includes(w.none), `the fallback said for a chat model too: ${chatTip}`);
        assert(!chatTip.includes("System One"), `a chat model isn't on System One: ${chatTip}`);
        // the picker (the current one first, out of its section): the
        // decision model under System One, a chat model of the same
        // provider under the provider
        await press(page, ed.locator(".rt-classifier .rt-cls").first());
        await page.locator("#list li", { hasText: "chat-big" }).first().waitFor();
        const list = await sections(page);
        assert.deepEqual(list.find(([s]) => s === "System One")?.[1], ["jev-latest"], `System One's section: ${JSON.stringify(list)}`);
        assert.deepEqual(list.find(([s]) => s === "TypeSafe")?.[1], ["chat-big"], `the provider's section: ${JSON.stringify(list)}`);
        assert.equal(await page.locator("select").count(), 0, "the app menu, not a native select");
        await page.keyboard.press("Escape");
        assert.deepEqual(errors, []);
      });
    }
  }
}
