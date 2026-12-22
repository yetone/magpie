// Run with Node's test runner and Playwright on the module path; see README.md.
// FremontDango on Discord: a rule can send a conversation a member refused
// for its content to a model of the user's choosing. The condition is
// added from the rule's + menu as "Refused before", flipped to "not" in
// the app's menu, saved as {field: "refused"} in where, and said on the
// group's card. In every language at a narrow width, nothing past the side.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_RULE_OPS_ASSETS || "../assets");
const models = [
  { id: "a/glm", name: "glm", providerName: "A", icon: "generic", context: 200000, ready: true },
  { id: "b/other", name: "other", providerName: "B", icon: "generic", context: 200000, ready: true },
];
const RULES = [{ use: "b/other", tokens: 50000 }];
const SAVED = [{ use: "b/other", where: [{ field: "refused", op: "is" }] }];
const groups = (rules) => ({
  models,
  groups: [{ id: "main", name: "Main", members: ["a/glm", "b/other"], routing: "order", ready: true,
    memberInfo: [{ id: "a/glm", ready: true, context: 200000 }, { id: "b/other", ready: true, context: 200000 }], rules }],
  pools: [],
});

const words = {
  en: { kind: "Refused before", is: "refused earlier in this conversation", not: "not refused earlier in this conversation", save: "Save" },
  zh: { kind: "被拒答过", is: "对话被拒答过", not: "对话没被拒答过", save: "保存" },
  "zh-TW": { kind: "被拒答過", is: "對話被拒答過", not: "對話沒被拒答過", save: "儲存" },
  ja: { kind: "拒否済み", is: "この会話は以前拒否された", not: "この会話は拒否されていない", save: "保存" },
  de: { kind: "Schon abgelehnt", is: "in diesem Gespräch schon abgelehnt", not: "in diesem Gespräch nicht abgelehnt", save: "Speichern" },
  ko: { kind: "거절된 적 있음", is: "이 대화가 전에 거절됨", not: "이 대화가 거절된 적 없음", save: "저장" },
};
const EDIT = { en: "Edit", zh: "编辑", "zh-TW": "編輯", ja: "編集", de: "Bearbeiten", ko: "편집" };

function serve(lang, posts, rules) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }, { id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage") return json({ agents: [] });
    if (url.pathname === "/api/groups") return json(groups(rules));
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups(rules));
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, t, rules) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, rules));
  await page.goto("http://magpie.test/?view=groups");
  const group = page.locator(".rt-group").first();
  await group.waitFor();
  return { page, group, errors, posts };
}
// a click as the reader's: wheeled into the middle of the view first (a
// click never moves the page), then the mouse on it once it holds still
async function press(page, x, still) {
  await page.waitForFunction(() => !document.getAnimations().some((a) => a.playState === "running" && Number.isFinite(a.effect?.getComputedTiming().endTime)));
  const d = await x.evaluate((e) => { const v = document.querySelector("#view-groups");
    return Math.round(e.getBoundingClientRect().top - v.getBoundingClientRect().top - v.clientHeight / 2); });
  if (Math.abs(d) > 100) {
    const v = await page.locator("#view-groups").boundingBox();
    await page.mouse.move(v.x + 10, 300);
    await page.mouse.wheel(0, d);
    await page.waitForTimeout(400);
  }
  await page.waitForTimeout(300); // the page settled (WebKit's folds)
  const before = still && await scrolled(page);
  const b = await x.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
  if (still) {
    await page.waitForTimeout(300);
    assert.equal(await scrolled(page), before, "a click never moves the page");
  }
}
const overrun = (page) => page.evaluate(() => {
  const ed = document.querySelector(".rt-gedit").getBoundingClientRect();
  return [...document.querySelectorAll(".rt-rule, .rt-rule *")].filter((e) => e.offsetParent && e.getBoundingClientRect().right > ed.right + 1).map((e) => e.className || e.tagName);
});
const pick = async (page, label) => {
  const li = page.locator("#list li", { hasText: label });
  await li.first().waitFor();
  await li.first().click();
};
// the scroll of every scroller, to tell that a click moved nothing
const scrolled = (page) => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => `${e.id || e.className}:${e.scrollTop}`).join(";"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    const w = words[lang];
    test(`${engine} ${lang}: a rule's refused condition is added, flipped and saved`, async (t) => {
      const { page, group, errors, posts } = await open(engine, lang, 1100, t, RULES);
      await press(page, group.locator("button", { hasText: EDIT[lang] }));
      const r1 = page.locator(".rt-gedit .rt-rule").first();
      await r1.waitFor();
      await r1.locator(".rt-addc").click();
      await page.locator(".proto-menu .pm-item", { hasText: w.kind }).click();
      const rb = r1.locator(".rt-sub");
      assert.equal(await rb.textContent(), w.is);
      await press(page, rb, true);
      assert.equal(await page.locator("select").count(), 0, "the app menu, not a native select");
      assert.equal(await page.locator("#list li").count(), 2);
      await pick(page, w.not);
      assert.equal(await rb.textContent(), w.not);
      await press(page, page.locator(".rt-gedit button.primary", { hasText: w.save }));
      await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
      const save = posts.find((p) => p.path === "/api/groups/save");
      assert(save, `saved: ${JSON.stringify(posts)}`);
      assert.deepEqual(save.body.rules[0].where, [{ field: "refused", op: "not" }]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a saved refused rule reads back, on the card and at a narrow width`, async (t) => {
      const { page, group, errors } = await open(engine, lang, 560, t, SAVED);
      const title = await group.evaluate((g) => [...g.querySelectorAll("[title]")].map((e) => e.title).join("\n"));
      assert(title.includes(w.is), `the card says the condition: ${title}`);
      await press(page, group.locator("button", { hasText: EDIT[lang] }));
      const r1 = page.locator(".rt-gedit .rt-rule").first();
      await r1.waitFor();
      assert.equal(await r1.locator(".rt-sub").textContent(), w.is);
      assert.deepEqual(await overrun(page), [], "nothing runs past the side");
      assert.deepEqual(errors, []);
    });
  }
}
