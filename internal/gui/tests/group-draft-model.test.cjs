// Run with Node's test runner and Playwright on the module path; see README.md.
// YALLFM on X: Smart create drafted a routing group with Image
// recognition's pick, a cheap model, and nothing let the user ask a
// stronger one. The model a group is drafted with is picked now
// (settings.groupDraft): in the draft, Drafted by is a model picker, and
// a pick there is saved and drafts the last ask again with it; in
// Settings › Models › Advanced, Group drafting beside Translation, where
// Automatic names its model. A pick magpie can't find any more is said in
// both places. Every language, at a phone's width and en wide too;
// Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, pickItem } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const widths = (lang) => (lang === "en" ? [1024, 420] : [420]);

const want = {
  en: { adv: "Advanced", name: "Group drafting", auto: "Automatic", missing: "missing", gone: /^gone\/drafter, picked here, isn't set up any more: .+ Small · A, the automatic choice, drafts in its place/, drafted: /^gone\/drafter, picked to draft groups, isn't set up any more: .+ A · Small, the automatic choice, drafted this one/ },
  zh: { adv: "高级", name: "建组模型", auto: "自动", missing: "已失效", gone: /gone\/drafter[^]*Small · A[^]*代替它生成/, drafted: /gone\/drafter[^]*A · Small/ },
  "zh-TW": { adv: "進階", name: "建組模型", auto: "自動", missing: "已失效", gone: /gone\/drafter[^]*Small · A[^]*代替它產生/, drafted: /gone\/drafter[^]*A · Small/ },
  ja: { adv: "詳細設定", name: "グループ作成", auto: "自動", missing: "見つかりません", gone: /gone\/drafter[^]*Small · A[^]*代わりに下書き/, drafted: /gone\/drafter[^]*A · Small/ },
  de: { adv: "Erweitert", name: "Gruppenentwurf", auto: "Automatisch", missing: "fehlt", gone: /gone\/drafter[^]*Small · A[^]*entwirft an seiner Stelle/, drafted: /gone\/drafter[^]*A · Small/ },
};

const models = [
  { id: "a/big", name: "Big", provider: "a", providerName: "A", icon: "generic" },
  { id: "a/small", name: "Small", provider: "a", providerName: "A", icon: "generic" },
];

function settingsPayload(lang, over) {
  return {
    theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", textSize: 100,
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], workbuddyCheckins: [], lanURLs: [],
    titleModels: models,
    translate: "", translateAuto: "a/small",
    groupDraft: "",
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

const GROUP = { id: "mine", name: "Code and chat", members: ["a/big", "a/small"], routing: "order", rules: [] };

// the API: /api/settings saves what it is sent, and a draft is made with
// the model saved (else Automatic's, a/small), as draftModel does
function server(lang, cur, posts) {
  const known = new Set(models.map((m) => m.id));
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const body = () => JSON.parse(req.postData() || "{}");
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const b = body();
        posts.push(["settings", b]);
        Object.assign(cur, b);
        cur.groupDraftMissing = cur.groupDraft && !known.has(cur.groupDraft) ? cur.groupDraft : "";
      }
      return json(cur);
    }
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, links: {}, from: {}, groups: [{ id: "mine", name: "Mine", members: ["a/big"], ready: true, memberInfo: [{ id: "a/big", ready: true }] }] });
    if (url.pathname === "/api/groups/draft" && req.method() === "GET") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/draft") {
      const b = body();
      posts.push(["draft", b]);
      const picked = cur.groupDraft || "", missing = !!picked && !known.has(picked);
      const model = picked && !missing ? picked : "a/small";
      return json({ group: GROUP, summary: "Big for hard work, Small for the rest.", tries: 1, model, picked, auto: "a/small", missing });
    }
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const data = await fs.readFile(file).catch(() => null);
    await (data ? route.fulfill({ body: data, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const fits = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the model a group is drafted with is picked in the draft and in Settings", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const shots = [];
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        for (const [name, buf] of shots) await fs.writeFile(path.join(process.env.ARTIFACT_DIR, `${engine}-group-draft-model-${name}.png`), buf);
      }
      await browser.close();
    });
    const open = async (lang, cur, width, posts, at) => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) page.errors.push(e.message); });
      await page.route("**/*", server(lang, cur, posts));
      await page.goto("http://magpie.test/" + at);
      return page;
    };
    const say = (page, k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
    const settle = (page) => page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    // the box's own motion over (a draft fades in), so what is read and
    // shot is what the reader sees
    const still = (box) => box.evaluate((b) => Promise.all(b.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
    for (const lang of LANGS) {
      const w = want[lang];
      for (const width of widths(lang)) {
        await t.test(`${lang} at ${width}px: Drafted by picks the model, saves it, and drafts again with it`, async () => {
          const posts = [], cur = settingsPayload(lang, {});
          const page = await open(lang, cur, width, posts, "?view=groups");
          await page.locator(".rt-groups > .rt-group").first().waitFor();
          await page.locator(".rt-gsmartbtn").click();
          const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
          await text.fill("big for code");
          await text.press("Enter");
          // the box names its model before a draft too: the draft's own
          // Drafted by is read once the draft is in
          await box.locator(".rt-gsmart-ok").waitFor();
          const by = box.locator("button.rt-gsmart-by");
          await by.waitFor();
          await still(box);
          assert.equal((await by.textContent()).trim(), await say(page, "Drafted by {m}", { m: "A · Small" }));
          assert.equal(await by.getAttribute("aria-haspopup"), "menu");
          assert.equal(await by.locator("svg").count(), 1, "a picker's chevron");
          assert.equal(await box.locator(".rt-gsmart-missing").count(), 0);
          const b = await by.boundingBox();
          assert(b.x >= 0 && b.x + b.width <= width + 0.5, `Drafted by is off the window: ${JSON.stringify(b)}`);
          assert.equal(await fits(page), 0, "no sideways scroll");

          // the picker: Automatic, naming its model, the routing groups,
          // then the models; Big picked
          await by.click();
          await page.locator("#pop").waitFor({ state: "visible" });
          const items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert(items[0].startsWith(w.auto) && items[0].includes("Small"), items.join(" | "));
          assert(items.some((x) => x.includes("Mine")), "a routing group drafts too: " + items.join(" | "));
          assert(items.some((x) => x.includes("Big")), items.join(" | "));
          shots.push([`${lang}-${width}-picker`, await page.screenshot()]);
          const drafts = posts.filter((p) => p[0] === "draft").length;
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Big" }).first());
          await by.filter({ hasText: "Big" }).waitFor();
          assert.equal((await by.textContent()).trim(), await say(page, "Drafted by {m}", { m: "A · Big" }));
          const saved = posts.filter((p) => p[0] === "settings");
          assert.equal(saved.length, 1, JSON.stringify(posts));
          assert.equal(saved[0][1].groupDraft, "a/big");
          assert.equal(saved[0][1].lang, lang, "the rest of Settings is sent as it is");
          const again = posts.filter((p) => p[0] === "draft");
          assert.equal(again.length, drafts + 1, "drafted again");
          assert.equal(again.at(-1)[1].text, "big for code");
          assert.equal(again.at(-1)[1].before, undefined);
          await still(box);
          assert.equal(await by.isVisible(), true);
          shots.push([`${lang}-${width}-picked`, await page.screenshot()]);

          // a change in words drafts with the pick, as the server keeps it;
          // Automatic picked after it asks that change again
          const more = box.locator(".rt-gsmart-more");
          await more.fill("cheaper");
          await more.press("Enter");
          await page.waitForFunction(() => document.querySelector(".rt-gsmart-more")?.value === "");
          await by.click();
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: w.auto }).first());
          await by.filter({ hasText: "Small" }).waitFor();
          assert.equal(posts.filter((p) => p[0] === "settings").at(-1)[1].groupDraft, "");
          const last = posts.filter((p) => p[0] === "draft").at(-1)[1];
          assert.equal(last.text, "cheaper");
          assert.deepEqual(last.before, GROUP);
          // the one picked already changes nothing
          const n = posts.length;
          await by.click();
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: w.auto }).first());
          await settle(page);
          await page.waitForTimeout(300);
          assert.equal(posts.length, n, JSON.stringify(posts.slice(n)));
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });

        // YALLFM on X again: the model showed, and could be changed, only
        // once a first draft was in. Now Smart create (and Smart edit)
        // name it under the words as they open, with the same picker and
        // setting, and the draft's Drafted by takes its place: one switch
        await t.test(`${lang} at ${width}px: before a draft, the box names the model that will draft it, and picks it`, async () => {
          const posts = [], cur = settingsPayload(lang, {});
          const page = await open(lang, cur, width, posts, "?view=groups");
          await page.locator(".rt-groups > .rt-group").first().waitFor();
          await page.locator(".rt-gsmartbtn").click();
          const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
          const by = box.locator("button.rt-gsmart-by");
          await by.waitFor();
          await still(box);
          assert.equal((await by.textContent()).trim(), await say(page, "Drafts with {m}", { m: "A · Small" }), "Automatic's model");
          // it comes in once Settings are read, leaving the focus in the words
          assert.equal(await text.evaluate((e) => e === document.activeElement), true, "the words box kept the focus");
          assert.equal(await by.getAttribute("aria-haspopup"), "menu");
          assert.equal(await by.locator("svg").count(), 1, "a picker's chevron");
          assert.equal(await box.locator(".rt-gsmart-by").count(), 1);
          assert.equal(await box.locator(".acts button.rt-gsmart-by").count(), 1, "in the line under the words");
          const tb = await text.boundingBox(), b = await by.boundingBox();
          assert(b.y > tb.y + tb.height, `under the words: ${JSON.stringify([tb, b])}`);
          assert(b.x >= 0 && b.x + b.width <= width + 0.5, `off the window: ${JSON.stringify(b)}`);
          assert.equal(await fits(page), 0, "no sideways scroll");
          shots.push([`${lang}-${width}-before`, await page.screenshot()]);

          // picked before a word is drafted: saved as the draft's picker
          // saves it, nothing drafted, the words kept
          await text.fill("big for code");
          await by.click();
          await page.locator("#pop").waitFor({ state: "visible" });
          const items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert(items[0].startsWith(w.auto) && items[0].includes("Small"), items.join(" | "));
          assert(items.some((x) => x.includes("Mine")), items.join(" | "));
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Big" }).first());
          await by.filter({ hasText: "Big" }).waitFor();
          assert.equal((await by.textContent()).trim(), await say(page, "Drafts with {m}", { m: "A · Big" }));
          const saved = posts.filter((p) => p[0] === "settings");
          assert.equal(saved.length, 1, JSON.stringify(posts));
          assert.equal(saved[0][1].groupDraft, "a/big");
          assert.equal(saved[0][1].lang, lang, "the rest of Settings is sent as it is");
          assert.equal(posts.filter((p) => p[0] === "draft").length, 0, "nothing drafted yet");
          assert.equal(await text.inputValue(), "big for code");
          // the one picked already changes nothing
          await by.click();
          await page.locator("#pop").waitFor({ state: "visible" });
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Big" }).first());
          await settle(page);
          await page.waitForTimeout(300);
          assert.equal(posts.length, 1, JSON.stringify(posts));

          // drafted with it, and Drafted by is the one switch then
          await text.press("Enter");
          await box.locator(".rt-gsmart-ok").waitFor();
          await still(box);
          assert.equal(posts.filter((p) => p[0] === "draft").length, 1);
          assert.equal(await box.locator(".rt-gsmart-by").count(), 1, "one switch");
          assert.equal((await by.textContent()).trim(), await say(page, "Drafted by {m}", { m: "A · Big" }));
          assert.deepEqual(page.errors, []);
          await page.context().close();

          // a pick that is gone: the box names Automatic's model, which
          // drafts in its place
          const goneCur = settingsPayload(lang, { groupDraft: "gone/drafter", groupDraftMissing: "gone/drafter" });
          const gone = await open(lang, goneCur, width, posts, "?view=groups");
          await gone.locator(".rt-groups > .rt-group").first().waitFor();
          await gone.locator(".rt-gsmartbtn").click();
          const goneBy = gone.locator(".rt-gsmart button.rt-gsmart-by");
          await goneBy.waitFor();
          assert.equal((await goneBy.textContent()).trim(), await say(gone, "Drafts with {m}", { m: "A · Small" }));
          assert.deepEqual(gone.errors, []);
          await gone.context().close();

          // Smart edit, before its first change, names it too
          const edit = await open(lang, settingsPayload(lang, { groupDraft: "a/big" }), width, [], "?view=groups");
          const row = edit.locator('.rt-group[data-id="mine"]');
          await row.waitFor();
          await row.click({ button: "right" });
          await edit.locator(".row-menu .rm-item", { hasText: await say(edit, "Smart edit") }).click();
          const editBy = edit.locator(".rt-gsmart button.rt-gsmart-by");
          await editBy.waitFor();
          assert.equal((await editBy.textContent()).trim(), await say(edit, "Drafts with {m}", { m: "A · Big" }));
          assert.equal(await edit.locator(".rt-gsmart .rt-gsmart-by").count(), 1);
          assert.equal(await fits(edit), 0);
          shots.push([`${lang}-${width}-edit-before`, await edit.screenshot()]);
          assert.deepEqual(edit.errors, []);
          await edit.context().close();
        });

        await t.test(`${lang} at ${width}px: a drafting pick that is gone is said in the draft`, async () => {
          const posts = [], cur = settingsPayload(lang, { groupDraft: "gone/drafter", groupDraftMissing: "gone/drafter" });
          const page = await open(lang, cur, width, posts, "?view=groups");
          await page.locator(".rt-groups > .rt-group").first().waitFor();
          await page.locator(".rt-gsmartbtn").click();
          const box = page.locator(".rt-gsmart");
          await box.locator(".rt-gsmart-text").fill("big for code");
          await box.locator(".rt-gsmart-text").press("Enter");
          const gone = box.locator(".rt-gsmart-missing");
          await gone.waitFor();
          await still(box);
          await gone.scrollIntoViewIfNeeded();
          assert.equal(await gone.evaluate((e) => getComputedStyle(e).opacity), "1", "the error is in sight");
          assert.match((await gone.textContent()).trim(), w.drafted);
          assert.equal(await gone.evaluate((e) => getComputedStyle(e).whiteSpace), "normal");
          assert.equal((await box.locator("button.rt-gsmart-by").textContent()).trim(), await say(page, "Drafted by {m}", { m: "A · Small" }));
          assert.equal(await fits(page), 0);
          shots.push([`${lang}-${width}-draft-gone`, await page.screenshot()]);
          assert.equal(posts.filter((p) => p[0] === "settings").length, 0, "the pick gone is kept");
          assert.deepEqual(page.errors, []);
          await page.context().close();
        });

        await t.test(`${lang} at ${width}px: Settings' Group drafting names Automatic's model, picks one, and says a pick is gone`, async () => {
          const posts = [];
          const page = await open(lang, settingsPayload(lang, {}), width, posts, "?view=settings&tab=models");
          await page.locator("#modelsMoreList #groupDraftRow").waitFor({ state: "attached" });
          const more = page.locator("#modelsMore");
          assert.equal(await more.evaluate((d) => d.open), false, "Advanced is folded at rest");
          await reach(page, more.locator("summary"));
          await more.locator("summary").click();
          await page.waitForFunction(() => document.querySelector("#modelsMore").open);
          const row = page.locator("#groupDraftRow");
          assert.equal((await row.locator(".name").textContent()).trim(), w.name);
          const button = () => row.locator("button.rt-cond");
          assert.equal((await button().textContent()).trim(), `${w.auto} · Small · A`);
          assert.equal(await row.locator(".group-draft-missing").count(), 0);
          assert.equal(await fits(page), 0, "no sideways scroll");
          await reach(page, button());
          shots.push([`${lang}-${width}-settings`, await page.screenshot({ fullPage: true })]);
          await reach(page, button());
          const bb = await button().boundingBox();
          await page.mouse.click(bb.x + bb.width / 2, bb.y + bb.height / 2);
          await page.locator("#pop").waitFor({ state: "visible" });
          const items = await page.locator("#list li:not(.group)").allInnerTexts();
          assert.equal(items.length, 3, items.join(" | "));
          assert(items[0].startsWith(w.auto), items[0]);
          await pickItem(page, page.locator("#list li:not(.group)", { hasText: "Big" }));
          await page.waitForFunction(() => document.querySelector("#groupDraftRow button.rt-cond")?.textContent.includes("Big"));
          assert.equal(posts.length, 1, JSON.stringify(posts));
          assert.equal(posts[0][1].groupDraft, "a/big");
          assert.equal("translate" in posts[0][1], false, "Translation's pick isn't sent with it");
          assert.deepEqual(page.errors, []);
          await page.context().close();

          const gonePage = await open(lang, settingsPayload(lang, { groupDraft: "gone/drafter", groupDraftMissing: "gone/drafter" }), width, posts, "?view=settings&tab=models");
          await gonePage.locator("#modelsMoreList #groupDraftRow").waitFor({ state: "attached" });
          await reach(gonePage, gonePage.locator("#modelsMore summary"));
          await gonePage.locator("#modelsMore summary").click();
          const goneRow = gonePage.locator("#groupDraftRow");
          assert.equal((await goneRow.locator("button.rt-cond").textContent()).trim(), `gone/drafter · ${w.missing}`);
          const gone = goneRow.locator(".group-draft-missing");
          assert.match((await gone.textContent()).trim(), w.gone);
          await reach(gonePage, gone);
          assert.equal(await gone.isVisible(), true, "the error is in sight");
          shots.push([`${lang}-${width}-settings-gone`, await gonePage.screenshot({ fullPage: true })]);
          assert.equal(posts.length, 1, "reading the row changes nothing");
          assert.deepEqual(gonePage.errors, []);
          await gonePage.context().close();
        });
      }
    }
  });
}
