// Run with Node's test runner and Playwright on the module path; see README.md.
// A routing group's card says what its calls of the last 7 days cost and
// how much less that is than the same calls on its priciest member alone
// (/api/groups/savings), so what routing saves is seen where it is set.
// The hover says the alone sum, and calls of no known price. Once the
// week is read, every group of two or more members has a line while
// Savings on group cards is On (chen, 12-16: On, and no card had one): a
// group that saved nothing says $0 less, and one with no calls, or one
// the answer leaves out, or every group when the answer is empty, says $0
// saved and why on hover. No line on a group of one member, nor while
// the week is unknown (no answer, or a failed read). An answer that comes in
// while a group's editor is open is drawn when it closes, nothing moved
// under the field in use. Every language, Chromium and WebKit, wide and a
// phone's width.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/cheap", name: "cheap", providerName: "A", icon: "generic" },
  { id: "b/dear", name: "dear", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[0].toUpperCase() }));
const groups = [
  { id: "mix", name: "Mix", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "even", name: "Even", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "idle", name: "Idle", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "other", name: "Other", members: ["a/cheap", "b/dear"], ready: true, memberInfo: info(["a/cheap", "b/dear"]) },
  { id: "solo", name: "Solo", members: ["a/cheap"], ready: true, memberInfo: info(["a/cheap"]) },
];
const savings = {
  mix: { cost: 1.95, alone: 8.25, member: "b/dear", calls: 2, unpriced: 3 },
  // every call on the priciest: nothing saved
  even: { cost: 4, alone: 4, member: "b/dear", calls: 1 },
  idle: { cost: 0, alone: 0, member: "b/dear", calls: 0, unpriced: 2 },
};

const words = {
  en: { line: "$1.95 in 7 days, $6.30 less than on B · dear alone", tip: ["$8.25", "B · dear", "3 calls had no known price and are not counted"], even: "$4.00 in 7 days, $0 less than on B · dear alone", zero: "$0 saved in 7 days", why: ["priciest member", "2 calls had no known price and are not counted"] },
  zh: { line: "近 7 天 $1.95，比全用 B · dear 省 $6.30", tip: ["$8.25", "B · dear", "3 次调用没有已知价格，未计入"], even: "近 7 天 $4.00，比全用 B · dear 省 $0", zero: "近 7 天已省 $0", why: ["最贵的成员", "2 次调用没有已知价格，未计入"] },
  "zh-TW": { line: "近 7 天 $1.95，比全用 B · dear 省 $6.30", tip: ["$8.25", "B · dear", "3 次呼叫沒有已知價格，未計入"], even: "近 7 天 $4.00，比全用 B · dear 省 $0", zero: "近 7 天已省 $0", why: ["最貴的成員", "2 次呼叫沒有已知價格，未計入"] },
  ja: { line: "直近 7 日で $1.95、B · dear だけより $6.30 安い", tip: ["$8.25", "B · dear", "3 件の呼び出しは価格が不明のため計上されていません"], even: "直近 7 日で $4.00、B · dear だけより $0 安い", zero: "直近 7 日の節約 $0", why: ["最も高いメンバー", "2 件の呼び出しは価格が不明のため計上されていません"] },
  de: { line: "$1.95 in 7 Tagen, $6.30 weniger als nur mit B · dear", tip: ["$8.25", "B · dear", "3 Aufrufe hatten keinen bekannten Preis und werden nicht gezählt"], even: "$4.00 in 7 Tagen, $0 weniger als nur mit B · dear", zero: "$0 gespart in 7 Tagen", why: ["teuersten Mitglied", "2 Aufrufe hatten keinen bekannten Preis und werden nicht gezählt"] },
  ko: { line: "7일간 $1.95, B · dear만 쓸 때보다 $6.30 절감", tip: ["$8.25", "B · dear", "호출 3건은 단가를 알 수 없어 집계하지 않았어요"], even: "7일간 $4.00, B · dear만 쓸 때보다 $0 절감", zero: "7일간 $0 절감", why: ["가장 비싼 멤버", "호출 2건은 단가를 알 수 없어 집계하지 않았어요"] },
};

function serve(lang, web, answer, asked, held) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models, pools: [], deciders: [], found: true, groups, templates: [] });
    if (url.pathname === "/api/groups/savings") {
      asked.push(r.request().method());
      if (held) await held;
      if (answer === "fail") return r.fulfill({ status: 500, contentType: "text/plain", body: "down" });
      return json(answer);
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the page's boot under the whole suite's load (#3478)
const boot = 15000;

async function open(t, engine, lang, width, web, answer, held) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-group-savings.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], asked = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, web, answer, asked, held));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator('#view-groups .rt-group[data-id="solo"]').waitFor({ timeout: boot });
  return { page, errors, asked };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const { width, web } of [{ width: 1280, web: false }, { width: 390, web: true }]) {
      const w = words[lang];
      test(`${engine} ${lang} ${width}px: a group's card says what routing saved in 7 days`, async (t) => {
        const { page, errors, asked } = await open(t, engine, lang, width, web, savings);
        const view = page.locator("#view-groups");
        const line = view.locator('.rt-group[data-id="mix"] .rt-gsave');
        await line.waitFor({ timeout: boot });
        assert.equal((await line.textContent()).trim(), w.line);
        const tip = await line.getAttribute("title");
        for (const s of w.tip) assert(tip.includes(s), `${JSON.stringify(s)} not in the hover: ${tip}`);
        assert(!/\{[a-z]+\}/.test(tip + (await line.textContent())), "no placeholder left");
        // nothing saved, no calls, or left out: each says $0, and why;
        // a group of one member has none
        const text = (id) => view.locator(`.rt-group[data-id="${id}"] .rt-gsave`).textContent().then((s) => s.trim());
        assert.equal(await text("even"), w.even, "nothing saved: $0 less");
        assert.equal(await text("idle"), w.zero, "no calls: $0 saved");
        assert.equal(await text("other"), w.zero, "left out of the answer: $0 saved");
        assert.equal(await view.locator('.rt-group[data-id="solo"] .rt-gsave').count(), 0, "one member: no line");
        assert.equal(await view.locator(".rt-gsave").count(), 4, "one line a group of two or more");
        const why = await view.locator('.rt-group[data-id="idle"] .rt-gsave').getAttribute("title");
        for (const s of w.why) assert(why.includes(s), `${JSON.stringify(s)} not in the hover: ${why}`);
        assert(!(await view.locator('.rt-group[data-id="other"] .rt-gsave').getAttribute("title")).includes(w.why[1]), "no unpriced calls said where there were none");
        assert(!/\{[a-z]+\}/.test(why + (await text("even")) + (await text("other"))), "no placeholder left");
        assert.equal(await line.evaluate((e) => e.parentElement.classList.contains("main") && !!e.previousElementSibling), true, "under the card's lines");
        assert.deepEqual([...new Set(asked)], ["GET"], "asked, not posted");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        const box = await line.boundingBox(), card = await view.locator('.rt-group[data-id="mix"]').boundingBox();
        assert(box.x >= card.x - 0.5 && box.x + box.width <= card.x + card.width + 0.5, "inside its card");
        const border = await line.evaluate((e) => { const c = getComputedStyle(e); return c.borderLeftWidth !== c.borderRightWidth || c.borderLeftColor !== c.borderRightColor; });
        assert.equal(border, false, "no left-border accent");
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: one call of no known price is said in the singular`, async (t) => {
    const { page, errors } = await open(t, engine, "en", 1280, false, { mix: { ...savings.mix, unpriced: 1 } });
    const line = page.locator('#view-groups .rt-group[data-id="mix"] .rt-gsave');
    await line.waitFor({ timeout: boot });
    const tip = await line.getAttribute("title");
    assert(tip.endsWith(" 1 call had no known price and is not counted."), tip);
    assert.deepEqual(errors, []);
  });
  test(`${engine}: a week that comes in under an open editor waits for it to close`, async (t) => {
    let release;
    const held = new Promise((r) => { release = r; });
    const { page, errors, asked } = await open(t, engine, "en", 390, true, savings, held);
    const view = page.locator("#view-groups");
    for (let i = 0; i < 150 && !asked.length; i++) await page.waitForTimeout(100);
    assert(asked.length >= 1, "asked");
    await view.locator('.rt-group[data-id="other"]').getByRole("button", { name: "Edit", exact: true }).click();
    const name = view.locator(".rt-gedit input").first();
    await name.waitFor();
    await name.focus();
    const scrolled = await view.evaluate((v) => v.scrollTop), top = (await name.boundingBox()).y;
    const answered = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/groups/savings");
    release();
    await answered;
    await page.waitForTimeout(500); // its answer drawn, if it drew anything
    assert.equal(await view.locator(".rt-gsave").count(), 0, "not drawn under the open editor");
    assert.equal(await name.evaluate((e) => e === document.activeElement), true, "the field kept its focus");
    assert.equal(await view.evaluate((v) => v.scrollTop), scrolled, "the view didn't scroll");
    assert(Math.abs((await name.boundingBox()).y - top) < 1, "the field stayed where it was");
    await name.press("Escape");
    await view.locator('.rt-group[data-id="mix"] .rt-gsave').waitFor({ timeout: 5000 });
    assert.equal(await view.locator(".rt-gedit").count(), 0, "the editor closed");
    assert.deepEqual(errors, []);
  });
  test(`${engine}: an empty answer says $0 on every group of two, none draws no line`, async (t) => {
    for (const [answer, n] of [[{}, 4], [null, 0]]) {
      const { page, errors, asked } = await open(t, engine, "en", 1280, false, answer);
      for (let i = 0; i < 150 && !asked.length; i++) await page.waitForTimeout(100);
      await page.waitForTimeout(300); // its answer drawn, if it drew anything
      assert(asked.length >= 1, "asked");
      assert.equal(await page.locator("#view-groups .rt-gsave").count(), n, JSON.stringify(answer));
      if (n) assert.deepEqual(new Set(await page.locator("#view-groups .rt-gsave").allTextContents()), new Set(["$0 saved in 7 days"]));
      assert.equal(await page.locator("#view-groups .rt-group").count(), 5);
      assert.deepEqual(errors, []);
    }
  });
  test(`${engine}: a failed read draws no line`, async (t) => {
    const { page, errors, asked } = await open(t, engine, "en", 1280, false, "fail");
    for (let i = 0; i < 150 && !asked.length; i++) await page.waitForTimeout(100);
    await page.waitForTimeout(300);
    assert.equal(await page.locator("#view-groups .rt-gsave").count(), 0);
    assert.deepEqual(errors, []);
  });
}
