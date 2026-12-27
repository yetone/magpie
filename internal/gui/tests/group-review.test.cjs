// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group can name one of its members to review the others' final
// answers (Group.Review). The group editor has a Review row under
// Advanced whose button says "Off" until the app's menu picks a member;
// Save sends it, and a member removed takes it with it. A group that has
// one opens Advanced on it, and changing the group's routing from its card
// keeps it. In every language, Chromium and WebKit, at a wide and a narrow
// window; nothing sticks out of the editor.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "rl/glm-5", name: "glm-5", provider: "rl", providerName: "Relay", icon: "generic" },
  { id: "rl/kimi-k2-thinking-with-a-long-name", name: "kimi-k2-thinking-with-a-long-name", provider: "rl", providerName: "Relay", icon: "generic" },
];
const BIG = "rl/kimi-k2-thinking-with-a-long-name";
const groups = (review) => ({
  models, pools: [], accounts: {}, gatewayKeys: [],
  groups: [{ id: "work", name: "Work", members: models.map((m) => m.id), routing: "order", ready: true, accounts: [], ...(review ? { review } : {}),
    memberInfo: models.map((m) => ({ id: m.id, ready: true })) }],
});

const words = {
  en: { edit: "Edit", save: "Save", label: "Review", off: "Off", remove: "Remove" },
  zh: { edit: "编辑", save: "保存", label: "审查", off: "关闭", remove: "移除" },
  "zh-TW": { edit: "編輯", save: "儲存", label: "審查", off: "關閉", remove: "移除" },
  ja: { edit: "編集", save: "保存", label: "レビュー", off: "オフ", remove: "削除" },
  de: { edit: "Bearbeiten", save: "Speichern", label: "Review", off: "Aus", remove: "Entfernen" },
};

function serve(lang, posts, review) {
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
    if (url.pathname === "/api/groups") return json(groups(review));
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    if (r.request().method() !== "GET" && url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups(review));
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, review, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1600 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-group-review.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, review));
  await page.goto("http://magpie.test/?view=groups");
  const card = page.locator(".rt-group", { hasText: "Work" });
  await card.waitFor();
  return { page, card, errors, posts };
}

const option = (page, text) => page.locator("#pop:not([hidden]) #list li:not(.group)", { has: page.locator(".v", { hasText: new RegExp("^" + text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$") }) });
const saved = (posts) => posts.filter((p) => p.path === "/api/groups/save").at(-1)?.body;

async function save(page, w) {
  const b = page.locator(".rt-gedit button.primary", { hasText: w.save });
  await b.scrollIntoViewIfNeeded();
  await b.click();
  await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1100, 420]) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: a group names the member that reviews its answers`, async (t) => {
        const { page, card, errors, posts } = await open(engine, lang, width, "", t);
        await card.locator("button", { hasText: w.edit }).click();
        const ed = page.locator(".rt-gedit");
        await ed.locator(".rt-gadv").waitFor();
        // this group's routing is set, so Advanced may open on it already
        if (!(await ed.locator(".rt-gadv").evaluate((d) => d.open))) await ed.locator(".rt-gadv > summary").click();
        const label = ed.locator(".rt-gadv > .inner > label.rt-greview");
        await label.waitFor();
        assert.equal((await label.textContent()).trim(), w.label);
        const chip = ed.locator("button.rt-greview-b:not(.rt-gcaps-b)");
        const said = async () => (await chip.textContent()).trim();
        assert.equal(await said(), w.off);
        assert.doesNotMatch((await chip.getAttribute("class")) || "", /\bon\b/);
        assert.equal(await ed.locator("select").count(), 0);

        await reach(page, chip);
        const top = () => page.evaluate(() => { let e = document.querySelector(".rt-greview-b:not(.rt-gcaps-b)"); while ((e = e.parentElement) && !(e.scrollHeight > e.clientHeight + 2 && getComputedStyle(e).overflowY !== "visible")); return e ? e.scrollTop : scrollY; });
        const was = await top();
        await chip.click();
        await option(page, "glm-5").waitFor();
        assert.equal(await top(), was, "opening Review's menu scrolled the page");
        assert.deepEqual(await page.locator("#pop #list li:not(.group) .v").allTextContents(), [w.off, "glm-5", models[1].name]);
        await option(page, models[1].name).click();
        await page.waitForFunction(() => document.querySelector("#pop").hidden);
        assert.equal(await said(), models[1].name);
        assert.match((await chip.getAttribute("class")) || "", /\bon\b/);

        const over = await page.evaluate(() => {
          const ed = document.querySelector(".rt-gedit"), b = ed.querySelector(".rt-greview-b:not(.rt-gcaps-b)");
          return { page: document.documentElement.scrollWidth - document.documentElement.clientWidth, row: b.getBoundingClientRect().right - ed.getBoundingClientRect().right };
        });
        assert(over.page <= 0, `the page scrolls sideways by ${over.page}px`);
        assert(over.row <= 1, `the button sticks out of the editor by ${over.row}px`);

        await save(page, w);
        assert.equal(saved(posts).review, BIG);
        assert.deepEqual(errors, []);
      });

      if (width === 1100) {
        test(`${engine} ${lang}: a reviewer is kept by Save and the card's routing, and goes with its member`, async (t) => {
          const { page, card, errors, posts } = await open(engine, lang, width, BIG, t);
          await card.locator("button", { hasText: w.edit }).click();
          const ed = page.locator(".rt-gedit"), chip = ed.locator("button.rt-greview-b:not(.rt-gcaps-b)");
          await chip.waitFor();
          assert.equal(await ed.locator(".rt-gadv").evaluate((d) => d.open), true, "Advanced opens on a reviewer");
          assert.equal((await chip.textContent()).trim(), models[1].name);
          await save(page, w);
          assert.equal(saved(posts).review, BIG, "the editor's Save keeps it");

          // the card's routing menu saves the group whole: the reviewer too
          const n = posts.length;
          await card.locator("button.rt-groute").click();
          const menu = page.locator(".proto-menu");
          await menu.waitFor();
          await menu.locator('.pm-item[aria-checked="false"]').first().click();
          for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(20); // the post is the state waited for
          assert.equal(saved(posts).review, BIG, "the card's routing keeps it");

          // the reviewing member taken out: Off, and none is saved
          await card.locator("button", { hasText: w.edit }).click();
          await chip.waitFor();
          const row = ed.locator(".fbrow", { hasText: models[1].name });
          await row.locator("button.text", { hasText: w.remove }).click();
          assert.equal((await chip.textContent()).trim(), w.off);
          await save(page, w);
          assert.equal(saved(posts).review, "", "a removed member reviews nothing");
          assert.deepEqual(errors, []);
        });
      }
    }
  }
}
