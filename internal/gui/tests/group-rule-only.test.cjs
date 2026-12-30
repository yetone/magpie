// Run with Node's test runner and Playwright on the module path; see README.md.
// A model of a group can take only the requests a rule sends it
// (Yink88564391 on X, #2101): set from the ⋯ of a rule that names it, then
// marked on its chip in the rule and on the model's row, where a menu lets it
// take any request again (group-rule-mark.test.cjs measures the mark). When no rule names it any more the row says so, and nothing
// is drawn in a group that has none. Saved as ruleOnly, a member's changed
// reasoning included. The line-up lists it as left out. In every language,
// Chromium and WebKit, a narrow window too.
// SHOTS=<folder> writes pictures of the editor there.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const GPT = "oa/gpt-6.3-astra", DS = "ds/deepseek-v4.1-flash";
const models = [
  { id: GPT, name: "gpt-6.3-astra", providerName: "OpenAI", icon: "openai", efforts: ["low", "medium", "high"], canFast: true },
  { id: DS, name: "deepseek-v4.1-flash", providerName: "DeepSeek", icon: "deepseek", efforts: ["low", "high"] },
];
const words = {
  en: { keep: "Keep the model for its rules", free: "Let the model take any request", keepOne: "Keep {model} for its rules", freeOne: "Let {model} take any request", edit: "Edit", save: "Save", only: "Only by rule", any: "Any request", out: "kept for its rules", none: "No rule names it", remove: "Remove rule" },
  zh: { keep: "该模型只接规则指定的请求", free: "该模型接所有请求", keepOne: "{model} 只接规则指定的请求", freeOne: "{model} 接所有请求", edit: "编辑", save: "保存", only: "只接规则指定的请求", any: "所有请求", none: "没有规则指定它", remove: "删除规则" },
  "zh-TW": { keep: "該模型只接規則指定的請求", free: "該模型接所有請求", keepOne: "{model} 只接規則指定的請求", freeOne: "{model} 接所有請求", edit: "編輯", save: "儲存", only: "只接規則指定的請求", any: "所有請求", none: "沒有規則指定它", remove: "刪除規則" },
  ja: { keep: "このモデルはルール指定のみにする", free: "このモデルですべてのリクエストを受ける", keepOne: "{model} はルール指定のみにする", freeOne: "{model} ですべてのリクエストを受ける", edit: "編集", save: "保存", only: "ルール指定のみ", any: "すべてのリクエスト", none: "どのルールも指定していません", remove: "ルールを削除" },
  de: { keep: "Modell nur per Regel nutzen", free: "Modell für jede Anfrage nutzen", keepOne: "{model} nur per Regel nutzen", freeOne: "{model} für jede Anfrage nutzen", edit: "Bearbeiten", save: "Speichern", only: "Nur per Regel", any: "Jede Anfrage", none: "Keine Regel nennt es", remove: "Regel entfernen" },
  ko: { keep: "이 모델은 규칙이 지정할 때만 사용", free: "이 모델로 모든 요청 받기", keepOne: "{model} 모델은 규칙이 지정할 때만 사용", freeOne: "{model} 모델로 모든 요청 받기", edit: "편집", save: "저장", only: "규칙이 지정할 때만", any: "모든 요청", none: "지정한 규칙이 없습니다", remove: "규칙 제거" },
};

function serve(lang, theme, posts, rules = [{ use: DS, effort: "low" }]) {
  const members = [GPT, DS];
  const group = { id: "work", name: "Work", members, fast: [], off: [], routing: "order", ready: true,
    rules,
    memberInfo: members.map((id) => ({ id, ready: true, canFast: id === GPT })) };
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], groups: [group] });
    if (url.pathname === "/api/groups/plan") {
      const only = JSON.parse(r.request().postData() || "{}").group?.ruleOnly || [];
      const row = (id) => ({ member: id, provider: id.split("/")[0], name: models.find((m) => m.id === id).providerName, model: id.split("/")[1], kind: "key", ...(only.includes(id) ? { ruleOnly: true } : {}) });
      return json({ routing: "order", rows: members.filter((x) => !only.includes(x)).map(row), out: members.filter((x) => only.includes(x)).map(row) });
    }
    if (url.pathname.startsWith("/api/groups/")) {
      const body = JSON.parse(r.request().postData() || "{}");
      if (Array.isArray(body.ruleOnly)) { posts.push(body); Object.assign(group, { ruleOnly: body.ruleOnly, rules: body.rules, members: body.members }); }
      return json({ models, pools: [], groups: [group] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// what sticks out of the editor, or of the row or rule it is in
const overflow = (page) => page.evaluate(() => {
  const out = [], ed = document.querySelector(".rt-gedit").getBoundingClientRect();
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page");
  for (const e of document.querySelectorAll(".rt-gedit .fbrow > *, .rt-gedit .rt-rule *, .rt-gedit .fbrow .n > *")) {
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < ed.left - 0.5 || b.right > ed.right + 0.5)) out.push(`${e.className} ${Math.round(b.left)}-${Math.round(b.right)} of ${Math.round(ed.left)}-${Math.round(ed.right)}`);
  }
  return out;
});

const shots = process.env.SHOTS;
const runs = Object.keys(words).flatMap((lang) => [[lang, 1100, "light"], [lang, 390, "light"]]).concat(shots ? [["zh", 1100, "dark"], ["zh", 390, "dark"]] : []);
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a model of a group takes only what a rule sends it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, width, theme] of runs) {
      await t.test(`${lang} ${width} ${theme}`, async () => {
        const w = words[lang];
        const context = await browser.newContext({ viewport: { width, height: 1300 }, reducedMotion: "reduce", colorScheme: theme, deviceScaleFactor: shots ? 2 : 1 });
        const page = await context.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme, posts));
        await page.goto("http://magpie.test/?view=groups");
        const edit = () => page.locator(".rt-group", { hasText: "Work" }).locator("button", { hasText: w.edit }).first().click();
        const ed = page.locator(".rt-gedit");
        const row = (id) => ed.locator(".fbrow", { has: page.locator(".n", { hasText: id.split("/")[1] }) });
        const rule = ed.locator(".rt-rule").first();
        const shot = async (name) => {
          if (shots && lang === "zh") await page.screenshot({ path: path.join(shots, `${name}-${width}-${theme}.png`) });
        };
        await edit();
        await rule.waitFor();
        assert.equal(await ed.locator(".rt-ronly").count(), 0, "nothing is drawn while no model is kept");

        // from the rule's ⋯
        await rule.locator(".rt-rmore").click();
        const item = page.locator(".row-menu .rm-item", { hasText: w.keep });
        await item.waitFor();
        await shot("1-menu");
        await item.click();
        assert.equal(await rule.locator(".rt-omark").getAttribute("aria-label"), `${DS.split("/")[1]}: ${w.only}`);
        assert.equal(await row(DS).locator(".rt-omark").getAttribute("aria-label"), `${DS.split("/")[1]}: ${w.only}`);
        assert.equal(await row(GPT).locator(".rt-ronly").count(), 0);
        assert.equal(await row(DS).locator(".rt-ronly.bad").count(), 0);
        // the line-up of any other request leaves it out, and says why
        await ed.locator(".rt-gplan-list > li.off", { hasText: "deepseek" }).filter({ hasText: w.out || w.only }).waitFor();
        assert.deepEqual(await overflow(page), []);
        await shot("2-on");

        // the model's row lets it take any request again, and back
        await row(DS).locator(".rt-ronly").click();
        await page.locator("#list li", { hasText: w.any }).waitFor();
        await shot("3-row-menu");
        await page.locator("#list li", { hasText: w.any }).click();
        assert.equal(await ed.locator(".rt-ronly").count(), 0);
        await rule.locator(".rt-rmore").click();
        await page.locator(".row-menu .rm-item", { hasText: w.keep }).click();
        await rule.locator(".rt-rmore").click();
        await page.locator(".row-menu .rm-item", { hasText: w.free }).waitFor();
        await page.keyboard.press("Escape");

        // saved, and there again
        await ed.locator("button.primary", { hasText: w.save }).click();
        await ed.waitFor({ state: "detached" });
        assert.deepEqual(posts.at(-1).ruleOnly, [DS]);
        await edit();
        await rule.waitFor();
        assert.equal(await row(DS).locator(".rt-omark").getAttribute("aria-label"), `${DS.split("/")[1]}: ${w.only}`);

        // its last rule gone: the row says nothing goes to it
        await rule.locator(".rt-rmore").click();
        await page.locator(".row-menu .rm-item", { hasText: w.remove }).click();
        assert.equal(await row(DS).locator(".rt-ronly.bad").textContent(), w.none);
        assert(await row(DS).locator(".rt-ronly").evaluate((e) => e.scrollWidth <= e.clientWidth), "it can be read whole");
        // and the line-up still lists it as left out
        await ed.locator(".rt-gplan-list > li.off", { hasText: "deepseek" }).filter({ hasText: w.out || w.only }).waitFor();
        assert.equal(await ed.locator(".rt-gplan-list > li:not(.off)", { hasText: "deepseek" }).count(), 0);
        assert.deepEqual(await overflow(page), []);
        await shot("4-no-rule");
        assert.deepEqual(errors, []);
        await context.close();
      });

      // a rule that sends to two models: the menu has a line for each, by
      // its name, and each marks that one only
      await t.test(`${lang} ${width} ${theme}, two models in the rule`, async () => {
        const w = words[lang], says = (key, id) => w[key].replace("{model}", id.split("/")[1]);
        const context = await browser.newContext({ viewport: { width, height: 1300 }, reducedMotion: "reduce", colorScheme: theme, deviceScaleFactor: shots ? 2 : 1 });
        const page = await context.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, theme, posts, [{ use: DS, more: [GPT], effort: "low" }]));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator(".rt-group", { hasText: "Work" }).locator("button", { hasText: w.edit }).first().click();
        const ed = page.locator(".rt-gedit"), rule = ed.locator(".rt-rule").first();
        const row = (id) => ed.locator(".fbrow", { has: page.locator(".n", { hasText: id.split("/")[1] }) });
        const item = (words) => page.locator(".row-menu .rm-item", { hasText: words });
        await rule.locator(".rt-rmore").click();
        await item(says("keepOne", GPT)).waitFor();
        assert.equal(await item(says("keepOne", DS)).count(), 1);
        assert.equal(await item(w.keep).count(), 0, "none says only “the model”");
        if (shots && lang === "zh") await page.screenshot({ path: path.join(shots, `5-menu-two-${width}-${theme}.png`) });
        await item(says("keepOne", DS)).click();
        assert.equal(await row(DS).locator(".rt-omark").getAttribute("aria-label"), `${DS.split("/")[1]}: ${w.only}`);
        assert.equal(await row(GPT).locator(".rt-ronly").count(), 0);
        await rule.locator(".rt-rmore").click();
        await item(says("freeOne", DS)).waitFor();
        await item(says("keepOne", GPT)).click();
        assert.equal(await row(DS).locator(".rt-omark").getAttribute("aria-label"), `${DS.split("/")[1]}: ${w.only}`);
        assert.equal(await row(GPT).locator(".rt-omark").getAttribute("aria-label"), `${GPT.split("/")[1]}: ${w.only}`);
        assert.deepEqual(await overflow(page), []);
        await ed.locator("button.primary", { hasText: w.save }).click();
        await ed.waitFor({ state: "detached" });
        assert.deepEqual(posts.at(-1).ruleOnly.toSorted(), [DS, GPT].toSorted());
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });

  // a new group's draft has no ruleOnly: the editor threw on it, and New
  // group opened nothing (590388a42)
  test(`${engine}: a new group, empty or made from a model, opens its editor`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 1300 }, reducedMotion: "reduce" })).newPage();
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [], posts = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en", "light", posts));
    await page.goto("http://magpie.test/?view=groups");
    const ed = page.locator(".rt-gedit");
    await page.locator(".rt-gnew").click();
    await page.locator(".row-menu .rm-item").nth(1).click(); // its menu's Standard
    await ed.waitFor();
    assert.equal(await ed.locator(".fbrow .n").count(), 0);
    await ed.locator("button", { hasText: "Cancel" }).click();
    await ed.waitFor({ state: "detached" });

    await page.evaluate((id) => window.newGroupWith(id, "Cheap"), DS);
    await ed.locator(".fbrow .n", { hasText: "deepseek-v4.1-flash" }).waitFor();
    await ed.locator("button.primary", { hasText: "Add" }).click();
    await ed.waitFor({ state: "detached" });
    assert.deepEqual([posts.at(-1).members, posts.at(-1).ruleOnly], [[DS], []]);
    assert.deepEqual(errors, []);
  });
}
