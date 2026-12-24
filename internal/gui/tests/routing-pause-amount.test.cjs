// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's pause can wait for an amount (IsaacInJoy on X: from 08:30
// to 17:30 a model has 100M tokens, then the group's others take over, and no
// limit outside those hours). The rule reads "08:30–17:30 · after 100M tokens
// → pause <model>"; the trace tells what was used and when it is back, or that
// it couldn't be read; the preview of a new session says it is used up; in the
// editor the token limit is one more condition, a pause's alone: typed as 100M
// or 1亿, with cache reads counted or not, "a day" once the hours are gone, and
// never saved without a count, which would pause the model for all its hours.
// The server keeps the conditions inside the amount (provider.PauseAfter), and
// the page sends them beside it. In every language, and at a phone's width
// inside the editor. MAGPIE_ASSETS selects older assets to see it fail,
// BROWSER and LANGS narrow a run, ARTIFACT_DIR keeps pictures of the editor.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/opus", name: "opus", providerName: "A", icon: "generic", context: 1000000, ready: true },
  { id: "b/opus", name: "opus", providerName: "B", icon: "generic", context: 1000000, ready: true },
];
const HOURS = { from: "08:30", to: "17:30", zone: "Asia/Shanghai" };
const groups = (after) => ({
  models,
  clock: { offset: 8 * 3600 },
  groups: [{ id: "main", name: "Main", members: ["a/opus", "b/opus"], routing: "order", ready: true,
    memberInfo: [{ id: "a/opus", ready: true, context: 1000000 }, { id: "b/opus", ready: true, context: 1000000 }],
    rules: [{ use: "a/opus", pause: true, after }] }],
  pools: [],
});
const soon = (ms) => new Date(Date.now() + ms).toISOString();
const used = () => ({ tokens: 1e8, used: 102934117, until: soon(2 * 3600e3 + 60e3) });
const routeWith = (after) => ({
  id: 7, seq: 7, time: soon(-2000), agent: "claude", model: "main", provider: "b", done: true, status: 200, ms: 900, tokens: 9000,
  group: { id: "main", name: "Main", members: ["b/opus"], paused: [{ member: "a/opus", rule: 1, use: "a/opus", when: ["time 08:30–17:30 (Asia/Shanghai)", "after 100M tokens with cache reads"], after }] },
  order: [{ id: "b", provider: "b", name: "B", kind: "key", model: "opus", known: true, used: 0.2 }],
  tries: [{ id: "b", model: "opus", start: soon(-2000), done: true, ms: 800, status: 200 }],
});

const words = {
  en: { edit: "Edit", save: "Save", pause: "pause", limit: "Token limit",
    amount: "after 100M tokens", day: ["after", "tokens a day"], hours: ["after", "tokens"], reads: ["cache reads left out", "cache reads included"],
    trace: "It had used 103M tokens; back", unread: "magpie's usage can't be read right now", plan: "used up · back in 2",
    out: "left out of the group once they are used: not tried, not a fallback",
    none: "Rule 1: a token limit is a count above 0, as 500K, 100M or 2B" },
  zh: { edit: "编辑", save: "保存", pause: "暂停", limit: "Token 限额",
    amount: "用满 100M token 后", day: ["每天用满", "token 后"], hours: ["用满", "token 后"], reads: ["不计缓存读取", "计入缓存读取"],
    trace: "它当时已用 103M token，", unread: "暂时读不到 magpie 的用量", plan: "已用满 · 2",
    out: "用满后移出路由组：不会被调用，也不做备用",
    none: "第 1 条规则：Token 限额是大于 0 的数量，如 500K、100M 或 2B" },
  "zh-TW": { edit: "編輯", save: "儲存", pause: "暫停", limit: "Token 限額",
    amount: "用滿 100M token 後", day: ["每天用滿", "token 後"], hours: ["用滿", "token 後"], reads: ["不計快取讀取", "計入快取讀取"],
    trace: "它當時已用 103M token，", unread: "暫時讀不到 magpie 的用量", plan: "已用滿 · 2",
    out: "用滿後移出路由組：不會被呼叫，也不做備用",
    none: "第 1 條規則：Token 限額是大於 0 的數量，如 500K、100M 或 2B" },
  ja: { edit: "編集", save: "保存", pause: "一時停止", limit: "トークン上限",
    amount: "100M トークン使用後", day: ["1 日", "トークン使用後"], hours: ["", "トークン使用後"], reads: ["キャッシュ読み取りを含まない", "キャッシュ読み取りを含む"],
    trace: "このとき 103M トークン使用済み、", unread: "magpie の使用量を今は読めない", plan: "使い切り · 2",
    out: "使い切るとグループから外す：使われず、フォールバックにもならない",
    none: "ルール 1：トークン上限は 0 より大きい数です（500K、100M、2B など）" },
  de: { edit: "Bearbeiten", save: "Speichern", pause: "pausieren", limit: "Token-Limit",
    amount: "nach 100M Token", day: ["nach", "Token am Tag"], hours: ["nach", "Token"], reads: ["ohne Cache-Lesevorgänge", "Cache-Lesevorgänge gezählt"],
    trace: "Es hatte 103M Token verbraucht; ", unread: "magpies Nutzung lässt sich gerade nicht lesen", plan: "aufgebraucht · zurück in 2",
    out: "danach aus der Gruppe genommen: nicht versucht, kein Ausweichmodell",
    none: "Regel 1: ein Token-Limit ist eine Anzahl über 0, etwa 500K, 100M oder 2B" },
  ko: { edit: "편집", save: "저장", pause: "", limit: "토큰 제한",
    amount: "토큰 100M 사용 후", day: ["하루 토큰", "사용 후"], hours: ["토큰", "사용 후"], reads: ["캐시 읽기 제외", "캐시 읽기 포함"],
    trace: "그때까지 토큰 103M을 사용했고, ", unread: "지금은 magpie 사용량을 읽을 수 없어", plan: "다 씀 · 2",
    out: "다 쓰면 그룹에서 제외: 시도하지 않고 대체용으로도 쓰지 않음",
    none: "규칙 1: 토큰 제한은 0보다 큰 수여야 해요 (예: 500K, 100M, 2B)" },
};
const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words);
const ENGINES = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];

function serve(lang, theme, posts, after, was) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme } };
  let first = true;
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      const routes = first ? [routeWith(was)] : [];
      first = false;
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json(groups(after));
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      if (url.pathname !== "/api/groups/plan") return json(groups(after));
      const row = (p) => ({ member: `${p}/opus`, id: p, kind: "provider", provider: p, name: p.toUpperCase(), model: "opus", known: true, used: 0.2 });
      return json({ routing: "order", rows: [row("b"), { ...row("a"), paused: true, after: used() }] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, { width = 1100, theme = "light", after = { tokens: 1e8, time: HOURS }, was = used() } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce", colorScheme: theme, timezoneId: "Asia/Shanghai" })).newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, theme, posts, after, was));
  await page.goto("http://magpie.test/?view=routing");
  const group = page.locator(".rt-group").first();
  await group.waitFor({ state: "attached" });
  return { page, group, errors, posts };
}

// the view wheeled to a button, as the reader would (the page keeps
// still for any other scroll), and the button clicked where it is
async function press(page, b) {
  await page.mouse.move(Math.min(550, page.viewportSize().width / 2), 600);
  for (let i = 0; i < 20; i++) {
    const y = (await b.boundingBox()).y;
    if (y > 80 && y < 1400 - 260) break;
    await page.mouse.wheel(0, y < 80 ? -300 : 300);
    await page.waitForTimeout(150);
  }
  // WebKit goes on scrolling after the wheel's last event
  let bb = await b.boundingBox();
  for (let was = null; was !== bb.y;) { was = bb.y; await page.waitForTimeout(80); bb = await b.boundingBox(); }
  await page.mouse.click(bb.x + bb.width / 2, bb.y + bb.height / 2);
}
async function edit(page, group, w) {
  await page.evaluate(() => window.show("groups"));
  await group.waitFor();
  await press(page, group.locator("button", { hasText: w.edit }));
  const row = page.locator(".rt-gedit .rt-rule").first();
  await row.waitFor();
  return row;
}
const saveOf = (page, w) => page.locator(".rt-gedit button.primary", { hasText: w.save });
const closed = (page) => page.waitForFunction(() => !document.querySelector(".rt-gedit"));
const says = (page, s) => page.waitForFunction((s) => document.documentElement.innerText.includes(s), s);
const text = (page) => page.evaluate(() => document.documentElement.innerText);
// the words on either side of the pill's box
const around = (pill) => pill.evaluate((e) => [...e.querySelectorAll("span")].map((x) => x.textContent));
// what the + offers, its menu left open
const offered = async (page, row) => {
  await press(page, row.locator(".rt-addc"));
  await page.locator(".proto-menu .pm-item").first().waitFor();
  return page.locator(".proto-menu .pm-item .pm-name").allTextContents();
};
const saves = (posts) => posts.filter((p) => p.path === "/api/groups/save").map((p) => p.body.rules);
const planned = (posts) => posts.findLast((p) => p.path === "/api/groups/plan")?.body.group.rules;
const until = async (ok, what) => {
  for (let i = 0; i < 150; i++) { if (ok()) return; await new Promise((r) => setTimeout(r, 100)); }
  assert.fail(what());
};
const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

for (const engine of ENGINES) {
  for (const lang of LANGS) {
    const w = words[lang];
    test(`${engine} ${lang}: a pause that waits for an amount`, async (t) => {
      const { page, group, errors, posts } = await open(t, engine, lang);

      // the trace: by which rule, what was used and when it is back
      await says(page, w.trace);
      const said = await text(page);
      assert(said.includes(`${w.amount} · ${w.reads[1]}`), `the rule's conditions are told: ${said.slice(0, 2000)}`);

      // the group's rule in words, and its editor with the hours that are
      // kept inside the amount
      await page.evaluate(() => window.show("groups"));
      await group.waitFor();
      const title = await group.evaluate((g) => [...g.querySelectorAll("[title]")].map((e) => e.title).join("\n"));
      assert(title.includes(`08:30–17:30 · ${w.amount} → ${w.pause}`), `the rule reads by its hours and amount: ${title}`);
      const row = await edit(page, group, w);
      const am = row.locator(".rt-cond.am"), box = am.locator("input"), reads = row.locator(".rt-cond.am + .rt-cond");
      assert.equal(await am.getAttribute("class"), "rt-cond am on");
      assert.equal(await box.inputValue(), "100M");
      assert.deepEqual(await around(am), w.hours);
      assert.equal(await reads.textContent(), w.reads[0]);
      assert.equal(await row.locator(".rt-cond.tm input").first().inputValue(), "08:30");
      assert(!(await offered(page, row)).includes(w.limit), "set already, so not offered");
      await page.keyboard.press("Escape");

      // out once they are used, not for the whole of the hours
      assert.equal(await row.locator(".rt-rwarn").textContent(), w.out);

      // the preview of a new session: used up, and when it is back
      await says(page, w.plan);

      // counts as people write them; the box says them back the short way
      for (const [typed, shows, tokens] of [["1亿", "100M", 1e8], ["1.5b", "1.5B", 15e8], ["250,000", "250K", 25e4], ["123456789", "123,456,789", 123456789], ["200 m tokens", "200M", 2e8]]) {
        await box.fill(typed);
        await box.blur();
        assert.equal(await box.inputValue(), shows, typed);
        await until(() => planned(posts)?.[0]?.after?.tokens === tokens, () => `${typed} in the preview: ${JSON.stringify(planned(posts))}`);
      }

      // left with nothing changed, it writes no word again (WebKit moves
      // Save from under the pointer that leaves the box)
      assert.deepEqual(await box.evaluate((b) => {
        b.focus({ preventScroll: true });
        const o = new MutationObserver(() => {});
        o.observe(b.closest(".rt-rule"), { subtree: true, childList: true });
        b.blur();
        const again = o.takeRecords().filter((m) => m.addedNodes.length).map((m) => m.target.textContent);
        o.disconnect();
        return again;
      }), [], "leaving the box wrote words that hadn't changed");

      // not a count: refused with its box focused, nothing saved, marked
      // once left, and the preview isn't of a pause without its amount
      for (const bad of ["lots", "0", ""]) {
        await box.fill(bad);
        await press(page, saveOf(page, w));
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, w.none);
        assert.equal(await box.evaluate((e) => e === document.activeElement), true, `${bad}: the box to mend is focused`);
        await box.blur();
        assert.equal(await am.getAttribute("class"), "rt-cond am bad", bad);
        assert.deepEqual(saves(posts), []);
        await until(() => planned(posts)?.length === 0, () => `${bad} in the preview: ${JSON.stringify(planned(posts))}`);
      }

      // cache reads included, picked in the app's menu
      await box.fill("100m");
      await box.blur();
      await press(page, reads);
      assert.equal(await page.locator("select").count(), 0, "the app menu, not a native select");
      await page.locator("#pop #list li", { hasText: w.reads[1] }).click();
      assert.equal(await reads.textContent(), w.reads[1]);

      await press(page, saveOf(page, w));
      await closed(page);
      const [r] = saves(posts)[0];
      assert.deepEqual([r.use, r.pause, r.after, r.time], ["a/opus", true, { tokens: 1e8, cacheReads: true }, { ...HOURS, days: [] }]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a token limit with no hours is a day's`, async (t) => {
      // what was used couldn't be read: said so, never told as a number
      const { page, group, errors, posts } = await open(t, engine, lang, { was: { ...used(), unread: "permission denied" } });
      await says(page, w.unread);
      assert(!(await text(page)).includes("103M"));
      const row = await edit(page, group, w);
      // the hours taken off by their ×
      const tm = row.locator('.rt-c[data-k="time"]');
      await tm.hover();
      await press(page, tm.locator(".rt-cx"));
      assert.equal(await row.locator(".rt-cond.tm").count(), 0);
      assert.deepEqual(await around(row.locator(".rt-cond.am")), w.day);
      await press(page, saveOf(page, w));
      await closed(page);
      const [r] = saves(posts)[0];
      assert.deepEqual([r.after, r.time], [{ tokens: 1e8, cacheReads: false }, { from: "00:00", to: "00:00", days: [], zone: "Asia/Shanghai" }]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the token limit at a phone's width`, async (t) => {
      // a day's in another zone: no hours are drawn, whose day it is is said
      const { page, group, errors } = await open(t, engine, lang, { width: 390, after: { tokens: 111111111, cacheReads: true, time: { from: "00:00", to: "00:00", zone: "America/New_York" } } });
      const row = await edit(page, group, w);
      const am = row.locator(".rt-cond.am");
      assert.equal(await row.locator(".rt-cond.tm").count(), 0);
      assert.deepEqual(await around(am), w.day);
      assert((await row.locator(".rt-zone").textContent()).includes("America/New_York"));
      const r = await row.boundingBox();
      for (const c of await row.locator(".rt-cond, .rt-addc, .rt-model, .rt-zone, .rt-cond.am > *").all()) {
        if (!(await c.isVisible())) continue;
        const b = await c.boundingBox();
        assert(b.x >= r.x - 1 && b.x + b.width <= r.x + r.width + 1, `inside its rule: ${JSON.stringify([await c.textContent(), b, r])}`);
      }
      const box = await am.locator("input").evaluate((e) => ({ value: e.value, has: e.clientWidth, needs: e.scrollWidth, font: getComputedStyle(e).font }));
      assert(box.needs <= box.has + 1, `the whole count shows in its box: ${JSON.stringify(box)}`);
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      assert(wide <= 0, `no sideways scroll: ${wide}px`);
      assert.deepEqual(errors, []);
    });
  }

  if (LANGS.includes("en")) test(`${engine}: only a pause takes a token limit`, async (t) => {
    const w = words.en;
    const { page, group, errors, posts } = await open(t, engine, "en", { after: { tokens: 1e8 } });
    const row = await edit(page, group, w), am = row.locator(".rt-cond.am");
    const turn = async (label) => {
      await press(page, row.locator(".rt-rmore"));
      await page.locator(".row-menu .rm-item", { hasText: label }).click();
    };
    // sent to instead: the amount goes with the pause, and isn't offered
    await turn("Send to the model instead");
    assert.equal(await am.count(), 0);
    assert.equal(await row.locator(".rt-cond.tm").count(), 0, "nor its day, as midnight to midnight");
    assert(!(await offered(page, row)).includes(w.limit), "a send-to rule takes no token limit");
    await page.keyboard.press("Escape");
    // a pause again, with nothing to hold by: refused, told what it takes
    await turn("Pause the model instead");
    await press(page, saveOf(page, w));
    await page.waitForFunction(() => document.querySelector("#status")?.textContent.startsWith("Rule 1: a pause needs hours, days, agents, folders or a token limit."));
    // the token limit from the +: empty, ready to type
    assert((await offered(page, row)).includes(w.limit));
    await page.locator(".proto-menu .pm-item", { hasText: w.limit }).click();
    assert.equal(await am.locator("input").evaluate((e) => e === document.activeElement), true, "ready to type");
    assert.equal(await am.locator("input").inputValue(), "");
    await page.keyboard.insertText("1亿");
    assert.deepEqual(await around(am), w.day);
    // hours added to it start empty, and the words follow them
    assert((await offered(page, row)).includes("Hours and days"));
    await page.locator(".proto-menu .pm-item", { hasText: "Hours and days" }).click();
    const box = row.locator(".rt-cond.tm input");
    assert.equal(await box.first().inputValue(), "");
    await box.first().fill("22:00");
    await box.last().fill("06:00");
    await box.last().blur();
    assert.deepEqual(await around(am), w.hours);
    await press(page, saveOf(page, w));
    await closed(page);
    const [r] = saves(posts)[0];
    assert.deepEqual([r.pause, r.after, r.time], [true, { tokens: 1e8, cacheReads: false }, { from: "22:00", to: "06:00", days: [], zone: "Asia/Shanghai" }]);
    assert.deepEqual(errors, []);
  });

  // pictures for a person to look at
  if (process.env.ARTIFACT_DIR) for (const width of [980, 390]) for (const theme of ["light", "dark"]) {
    test(`${engine}: a picture at ${width}, ${theme}`, async (t) => {
      const { page, group } = await open(t, engine, "zh", { width, theme });
      await says(page, words.zh.trace);
      await shot(page, `${engine}-zh-${theme}-${width}-trace`);
      const row = await edit(page, group, words.zh);
      await says(page, words.zh.plan);
      await press(page, row.locator(".rt-cond.am"));
      await page.waitForTimeout(400);
      await shot(page, `${engine}-zh-${theme}-${width}-editor`);
    });
  }
}
