// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group in a group follows that group's reasoning (「跟随 Inner
// 组」), and could only be changed on Inner's own card, for every group that
// uses it (tmr11235 on X). Its chip now opens the same menu a model member's
// does: follow Inner, or one of the levels Inner offers, each sent whatever
// the agent asks, and the way to Inner's card. A level picked is saved on the
// member (groupEfforts), the member's id unchanged; the card says it; Follow
// takes it away again. Nothing on the page moves, and a narrow window doesn't
// scroll sideways. In every language, Chromium and WebKit, at 1100px and
// 420px; `MAGPIE_ASSETS` selects older assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "p/eye", name: "Eye", providerName: "P", icon: "generic", context: 1048576, efforts: ["low", "medium", "high", "xhigh"] },
  { id: "p/text", name: "Text", providerName: "P", icon: "generic", context: 200000, efforts: ["low", "medium", "high"] },
];
const inner = {
  id: "inner", name: "Inner", routing: "", ready: true,
  members: ["p/eye", "p/text"],
  memberInfo: [
    { id: "p/eye", ready: true, name: "Eye", provider: "p", model: "p/eye", icon: "generic", context: 1048576 },
    { id: "p/text", ready: true, name: "Text", provider: "p", model: "p/text", icon: "generic", context: 200000 },
  ],
};
// the outer group: a model, then Inner, offered the levels both its models have
const outer = (groupEfforts) => ({
  id: "outer", name: "Outer", routing: "", ready: true,
  members: ["p/text", "group/inner"], ...(groupEfforts ? { groupEfforts } : {}),
  memberInfo: [
    { id: "p/text", ready: true, name: "Text", provider: "p", model: "p/text", icon: "generic", context: 200000 },
    { id: "group/inner", ready: true, name: "Inner", icon: "generic", group: true, on: 2, context: 1048576, efforts: ["low", "medium", "high"] },
  ],
});

const words = {
  en: { edit: "Edit", save: "Save", follows: "Follows Inner", follow: "Follow Inner", high: "high reasoning", open: "Edit routing group Inner",
    title: "Through this group, every model in Inner is sent at high reasoning whatever the agent asks, at its nearest level; Inner on its own is unchanged" },
  zh: { edit: "编辑", save: "保存", follows: "跟随 Inner 组", follow: "跟随 Inner 组", high: "high 推理强度", open: "编辑路由组 Inner" },
  "zh-TW": { edit: "編輯", save: "儲存", follows: "跟隨 Inner 組", follow: "跟隨 Inner 組", high: "high 推理強度", open: "編輯路由組 Inner" },
  ja: { edit: "編集", save: "保存", follows: "Inner に従う", follow: "Inner に従う", open: "ルーティンググループ Inner を編集" },
  de: { edit: "Bearbeiten", save: "Speichern", follows: "Folgt Inner", follow: "Inner folgen", open: "Weiterleitungsgruppe Inner bearbeiten" },
  ko: { edit: "편집", save: "저장", follows: "Inner 설정 따름", follow: "Inner 설정 따름", open: "라우팅 그룹 Inner 편집" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];

function serve(lang, posts, groupEfforts) {
  const groups = () => ({ models, pools: [], deciders: [], found: false, groups: [inner, outer(groupEfforts)] });
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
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
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, width, groupEfforts, t, shot) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${shot}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, groupEfforts));
  await page.goto("http://magpie.test/?view=groups");
  const card = page.locator(".rt-group[data-id=outer]");
  await card.waitFor();
  return { page, card, errors, posts };
}

const items = (page) => page.locator("#pop:not([hidden]) #list li:not(.group)");
const option = (page, text) => items(page).filter({ has: page.locator(".v", { hasText: new RegExp("^" + text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$") }) });
const chipOf = (page) => page.locator(".rt-gedit .fbrow", { has: page.locator(".n", { hasText: "Inner" }) }).locator("button.rt-inner");

async function save(page, w) {
  const b = page.locator(".rt-gedit button.primary", { hasText: w.save });
  await b.scrollIntoViewIfNeeded();
  await b.click();
  await page.waitForFunction(() => !document.querySelector(".rt-gedit"));
}

const keys = [
  "Follow {name}", "as {name} says", "Reasoning of the groups in it",
  "Its models reason as {name} says, or at a level you pick here for this group",
  "Through this group, every model in {name} is sent at {level} reasoning whatever the agent asks, at its nearest level; {name} on its own is unchanged",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    const w = words[lang];
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: a group in a group is set at a level of its own`, async (t) => {
        const { page, card, errors, posts } = await open(engine, lang, width, null, t, "group-effort-set");
        await card.click();
        const chip = chipOf(page);
        await chip.waitFor();
        assert.equal((await chip.textContent()).trim(), w.follows, "it follows Inner at first");
        assert.doesNotMatch(await chip.getAttribute("class"), /\bon\b/);

        await chip.evaluate((x) => x.scrollIntoView({ block: "center" })); // by the test, as the reader would
        await page.waitForTimeout(200);
        const at = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop && !e.closest("#pop")).map((e) => [e.id || e.className, e.scrollTop]).join(";") + "|" + Math.round(document.querySelector(".rt-gedit").getBoundingClientRect().top));
        const before = await at();

        // the menu: follow Inner (picked now), the levels Inner offers, and
        // Inner's own card
        await chip.click();
        await option(page, w.follow).waitFor();
        assert.match(await option(page, w.follow).getAttribute("class"), /\bcur\b/, "following is what it is now");
        const said = await items(page).locator(".v").allTextContents();
        assert.equal(said.length, 5, `follow, three levels and the card: ${JSON.stringify(said)}`);
        assert.equal(said[4], w.open);
        for (const [i, v] of ["low", "medium", "high"].entries()) assert(said[i + 1].includes(v), `level ${v} offered: ${said[i + 1]}`);
        assert(!said.some((s) => /xhigh|max|minimal/.test(s)), `only the levels Inner offers: ${JSON.stringify(said)}`);
        if (w.high) assert.equal(said[3], w.high);
        await items(page).nth(3).click(); // high
        await page.waitForFunction(() => document.querySelector("#pop").hidden);

        const now = (await chip.textContent()).trim();
        assert(now.includes("high") && now !== w.follows, `the chip says the level: ${now}`);
        if (w.high) assert.equal(now, w.high);
        assert.match(await chip.getAttribute("class"), /\bon\b/);
        if (lang === "en") assert.equal(await chip.getAttribute("title"), w.title);
        assert.equal(await at(), before, "the pick moved nothing");

        // the menu says what it is now
        await chip.click();
        await option(page, w.follow).waitFor();
        assert.match(await items(page).nth(3).getAttribute("class"), /\bcur\b/, "high is what it is now");
        await page.keyboard.press("Escape");
        await page.waitForFunction(() => document.querySelector("#pop").hidden);

        const fits = await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth);
        assert(fits, "no sideways scroll");
        const missing = await page.evaluate((keys) => keys.filter((k) => !I18N.zh[k] || !I18N["zh-TW"][k] || !I18N.ja[k] || !I18N.de[k] || !I18N.ko[k]), keys);
        assert.deepEqual(missing, [], "every string has each language");

        await save(page, w);
        const sent = posts.find((p) => p.path === "/api/groups/save");
        assert.deepEqual(sent.body.members, ["p/text", "group/inner"], "the member's id is unchanged");
        assert.deepEqual(sent.body.groupEfforts, { "group/inner": "high" }, "the level is kept on the member");
        assert.deepEqual(errors, []);
      });
    }

    test(`${engine} ${lang}: a group in a group set at a level follows it again`, async (t) => {
      const { page, card, errors, posts } = await open(engine, lang, 1100, { "group/inner": "medium" }, t, "group-effort-follow");
      // the card says the level beside the group
      const line = (await card.textContent()) || "";
      assert(line.includes("Inner") && line.includes("medium"), `the card says Inner's level: ${line}`);
      await card.click();
      const chip = chipOf(page);
      await chip.waitFor();
      assert((await chip.textContent()).includes("medium"), "the chip says the saved level");
      await chip.click();
      await option(page, w.follow).waitFor();
      assert.match(await items(page).nth(2).getAttribute("class"), /\bcur\b/, "medium is what it is now");
      await option(page, w.follow).click();
      await page.waitForFunction(() => document.querySelector("#pop").hidden);
      assert.equal((await chip.textContent()).trim(), w.follows);
      await save(page, w);
      const sent = posts.find((p) => p.path === "/api/groups/save");
      assert.deepEqual(sent.body.members, ["p/text", "group/inner"]);
      assert.deepEqual(sent.body.groupEfforts, {}, "following Inner keeps no level");
      assert.deepEqual(errors, []);
    });
  }
}
