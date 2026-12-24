// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's row on the Routing groups page's savings card unfolds how its
// figure was worked out (the owner, 12-05: 每一个组节省钱的证据也要列出来，
// 点击的时候展示出来): each member's calls, tokens and list price, what
// they cost and what the same tokens would have cost on the group's
// priciest member, named with its prices; a total that is the row's
// figure; the calls of no known price; and the latest calls. Clicking the
// row again folds it; another row's click moves it there. The chart's
// focus on the group is kept. Every language, Chromium and WebKit, wide
// and a phone's width, motion on and reduced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ROUTING_ASSETS || path.join(__dirname, "../assets"));
const info = (ids) => ids.map((id) => ({ id, ready: true, provider: id.split("/")[0], name: id.split("/")[1] }));
const models = [
  { id: "cheap/m-cheap", name: "m-cheap", providerName: "Cheap", icon: "generic" },
  { id: "dear/m-dear", name: "m-dear", providerName: "Dear", icon: "generic" },
  { id: "odd/m-odd", name: "m-odd", providerName: "Odd", icon: "generic" },
];
const members = ["cheap/m-cheap", "dear/m-dear", "odd/m-odd"];
const groups = [
  { id: "mix", name: "Mix", members, ready: true, memberInfo: info(members) },
  { id: "even", name: "Even", members: members.slice(0, 2), ready: true, memberInfo: info(members.slice(0, 2)) },
];
const dayOf = (back) => {
  const d = new Date();
  d.setDate(d.getDate() - back);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
};
// TestRoutingSavedProof's week: 1M in and 100K out on cheap ($1.20, $7.50
// on dear), 100K in and 10K out on dear ($0.75 both ways), one call on
// odd of no known price; Even: one call, $1 of $3
const days = Array.from({ length: 7 }, (_, i) => dayOf(6 - i));
const daily = (cost, alone) => days.map((_, i) => (i === 6 ? [cost, alone] : [0, 0]));
const saved = {
  period: "30d", cost: 2.95, alone: 11.25, calls: 3, unpriced: 1,
  days: days.map((day, i) => (i === 6 ? { day, cost: 2.95, alone: 11.25 } : { day, cost: 0, alone: 0 })),
  groups: [
    { id: "mix", name: "Mix", cost: 1.95, alone: 8.25, member: "dear/m-dear", calls: 2, unpriced: 1, daily: daily(1.95, 8.25) },
    { id: "even", name: "Even", cost: 1, alone: 3, member: "dear/m-dear", calls: 1, daily: daily(1, 3) },
  ],
};
const at = (h) => new Date(Date.now() - h * 3600e3).toISOString();
const cheapP = { input: 1, output: 2, cache_read: 0.1, cache_write: 1.25 };
const dearP = { input: 5, output: 25, cache_read: 0.5, cache_write: 6.25 };
const proofs = {
  mix: {
    id: "mix", name: "Mix", period: "30d", cost: 1.95, alone: 8.25, member: "dear/m-dear", calls: 2, unpriced: 1,
    memberName: "m-dear", memberProvider: "Dear", price: dearP,
    members: [
      { member: "cheap/m-cheap", name: "m-cheap", provider: "Cheap", calls: 1, in: 1000000, out: 100000, cache_read: 0, cache_write: 0, cost: 1.2, alone: 7.5, price: cheapP },
      { member: "dear/m-dear", name: "m-dear", provider: "Dear", calls: 1, in: 100000, out: 10000, cache_read: 0, cache_write: 0, cost: 0.75, alone: 0.75, price: dearP },
      { member: "odd/m-odd", name: "m-odd", provider: "Odd", calls: 0, unpriced: 1, in: 0, out: 0, cache_read: 0, cache_write: 0, cost: 0, alone: 0, price: null },
    ],
    recent: [
      { t: at(1), agent: "claude", agentName: "Claude Code", member: "odd/m-odd", name: "m-odd", in: 1000000, out: 0, cache_read: 0, cache_write: 0, priced: false, cost: 0, alone: 0 },
      { t: at(2), agent: "claude", agentName: "Claude Code", member: "dear/m-dear", name: "m-dear", in: 100000, out: 10000, cache_read: 0, cache_write: 0, priced: true, cost: 0.75, alone: 0.75 },
      { t: at(3), agent: "codex", agentName: "Codex", member: "cheap/m-cheap", name: "m-cheap", in: 1000000, out: 100000, cache_read: 0, cache_write: 0, priced: true, cost: 1.2, alone: 7.5 },
    ],
  },
  even: {
    id: "even", name: "Even", period: "30d", cost: 1, alone: 3, member: "dear/m-dear", calls: 1,
    memberName: "m-dear", memberProvider: "Dear", price: dearP,
    members: [{ member: "cheap/m-cheap", name: "m-cheap", provider: "Cheap", calls: 1, in: 1000000, out: 0, cache_read: 0, cache_write: 0, cost: 1, alone: 3, price: cheapP }],
    recent: [{ t: at(1), agent: "claude", agentName: "Claude Code", member: "cheap/m-cheap", name: "m-cheap", in: 1000000, out: 0, cache_read: 0, cache_write: 0, priced: true, cost: 1, alone: 3 }],
  },
};

const words = {
  en: { model: "Model", at: "At m-dear", diff: "Difference", total: "Total", latest: "Latest calls", none: "1 call had no known price and is not counted.", lead: "against the same tokens at m-dear (Dear)'s: $5 input, $25 output, $0.5 cache read, $6.25 cache write per 1M tokens." },
  zh: { model: "模型", at: "全用 m-dear", diff: "省下", total: "合计", latest: "最近的调用", none: "1 次调用没有已知价格，未计入.", lead: "按 m-dear (Dear) 的标价计算：每 1M token 输入 $5、输出 $25、缓存读取 $0.5、缓存写入 $6.25。" },
  "zh-TW": { model: "模型", at: "全用 m-dear", diff: "省下", total: "合計", latest: "最近的呼叫", none: "1 次呼叫沒有已知價格，未計入.", lead: "按 m-dear (Dear) 的標價計算：每 1M token 輸入 $5、輸出 $25、快取讀取 $0.5、快取寫入 $6.25。" },
  ja: { model: "モデル", at: "m-dear の場合", diff: "差額", total: "合計", latest: "最近の呼び出し", none: "1 件の呼び出しは価格が不明のため計上されていません.", lead: "m-dear (Dear) の定価で計算したものと比べています：1M トークンあたり入力 $5、出力 $25、キャッシュ読み取り $0.5、キャッシュ書き込み $6.25。" },
  de: { model: "Modell", at: "Mit m-dear", diff: "Differenz", total: "Gesamt", latest: "Letzte Aufrufe", none: "1 Aufruf hatte keinen bekannten Preis und wird nicht gezählt.", lead: "zum Preis von m-dear (Dear): $5 Eingabe, $25 Ausgabe, $0.5 Cache-Lesen, $6.25 Cache-Schreiben pro 1M Tokens." },
};

// a call's 1-hour cache writes, said apart with their rate (ManTouMT,
// #9328): 80K of m-cheap's 100K writes, at $2 a 1M on m-cheap and $10 on
// m-dear
const oneHour = {
  en: { lead: "against the same tokens at m-dear (Dear)'s: $5 input, $25 output, $0.5 cache read, $6.25 5-minute cache write, $10 1-hour cache write per 1M tokens.", price: "$1 input, $2 output, $0.1 cache read, $1.25 5-minute cache write, $2 1-hour cache write per 1M tokens", cache: ["Cache read", "Cache write 5m", "Cache write 1h"] },
  zh: { lead: "按 m-dear (Dear) 的标价计算：每 1M token 输入 $5、输出 $25、缓存读取 $0.5、5 分钟缓存写入 $6.25、1 小时缓存写入 $10。", price: "每 1M token：输入 $1、输出 $2、缓存读取 $0.1、5 分钟缓存写入 $1.25、1 小时缓存写入 $2", cache: ["缓存读取", "5 分钟缓存写入", "1 小时缓存写入"] },
  "zh-TW": { lead: "按 m-dear (Dear) 的標價計算：每 1M token 輸入 $5、輸出 $25、快取讀取 $0.5、5 分鐘快取寫入 $6.25、1 小時快取寫入 $10。", price: "每 1M token：輸入 $1、輸出 $2、快取讀取 $0.1、5 分鐘快取寫入 $1.25、1 小時快取寫入 $2", cache: ["快取讀取", "5 分鐘快取寫入", "1 小時快取寫入"] },
  ja: { lead: "m-dear (Dear) の定価で計算したものと比べています：1M トークンあたり入力 $5、出力 $25、キャッシュ読み取り $0.5、5 分キャッシュ書き込み $6.25、1 時間キャッシュ書き込み $10。", price: "1M トークンあたり：入力 $1、出力 $2、キャッシュ読み取り $0.1、5 分キャッシュ書き込み $1.25、1 時間キャッシュ書き込み $2", cache: ["キャッシュ読み取り", "5 分キャッシュ書き込み", "1 時間キャッシュ書き込み"] },
  de: { lead: "zum Preis von m-dear (Dear): $5 Eingabe, $25 Ausgabe, $0.5 Cache-Lesen, $6.25 Cache-Schreiben 5 min, $10 Cache-Schreiben 1 h pro 1M Tokens.", price: "$1 Eingabe, $2 Ausgabe, $0.1 Cache-Lesen, $1.25 Cache-Schreiben 5 min, $2 Cache-Schreiben 1 h pro 1M Tokens", cache: ["Cache-Lesen", "Cache-Schreiben 5 min", "Cache-Schreiben 1 h"] },
};
function withOneHour() {
  const p = structuredClone(proofs);
  p.mix.price = { ...dearP, cache_write_1h: 10 };
  Object.assign(p.mix.members[0], { cache_write: 100000, cache_write_1h: 80000, price: { ...cheapP, cache_write_1h: 2 } });
  Object.assign(p.mix.recent[2], { cache_write: 100000, cache_write_1h: 80000 });
  for (const m of p.mix.members.slice(1)) if (m.price) m.price = { ...m.price, cache_write_1h: m.price.cache_write };
  return { saved, proofs: p };
}

// calls made in a member's peak hours, billed at twice the prices the
// evidence lists (chen on Discord, 12-23)
const atPeak = {
  en: ["1 call was made in peak hours, when m-cheap (Cheap) cost twice the list price; it is weighed against the group's priciest member at that hour.", "2 calls were made in peak hours, when m-cheap (Cheap) and m-dear (Dear) cost twice the list price; each is weighed against the group's priciest member at that hour."],
  zh: ["1 次调用在高峰时段，m-cheap (Cheap) 此时按标价的两倍计费；与该时刻组内最贵的成员比较。", "2 次调用在高峰时段，m-cheap (Cheap) 和 m-dear (Dear) 此时按标价的两倍计费；与该时刻组内最贵的成员比较。"],
  "zh-TW": ["1 次呼叫在尖峰時段，m-cheap (Cheap) 此時按標價的兩倍計費；與該時刻組內最貴的成員比較。", "2 次呼叫在尖峰時段，m-cheap (Cheap) 和 m-dear (Dear) 此時按標價的兩倍計費；與該時刻組內最貴的成員比較。"],
  ja: ["1 件の呼び出しはピーク時間帯で、m-cheap (Cheap) は定価の 2 倍になります。その時刻にグループ内で最も高いメンバーと比べています。", "2 件の呼び出しはピーク時間帯で、m-cheap (Cheap)、m-dear (Dear) は定価の 2 倍になります。その時刻にグループ内で最も高いメンバーと比べています。"],
  de: ["1 Aufruf fiel in die Spitzenzeit, in der für m-cheap (Cheap) der doppelte Listenpreis gilt; verglichen wird mit dem zu dieser Stunde teuersten Mitglied der Gruppe.", "2 Aufrufe fielen in die Spitzenzeit, in der für m-cheap (Cheap) und m-dear (Dear) der doppelte Listenpreis gilt; verglichen wird jeweils mit dem zu dieser Stunde teuersten Mitglied der Gruppe."],
  ko: ["호출 1건은 혼잡 시간에 이루어졌고, 그때 m-cheap (Cheap) 단가는 목록 단가의 두 배예요. 그 시각에 그룹에서 가장 비싼 멤버와 비교해요.", "호출 2건은 혼잡 시간에 이루어졌고, 그때 m-cheap (Cheap) 및 m-dear (Dear) 단가는 목록 단가의 두 배예요. 그 시각에 그룹에서 가장 비싼 멤버와 비교해요."],
};
function withPeak(two) {
  const p = structuredClone(proofs), cheap = { member: "cheap/m-cheap", name: "m-cheap", provider: "Cheap" };
  Object.assign(p.mix, { peakCalls: two ? 2 : 1, peakMembers: two ? [cheap, { member: "dear/m-dear", name: "m-dear", provider: "Dear" }] : [cheap] });
  return { saved, proofs: p };
}

// calls weighed at their own price, dearer than the priciest member's, and
// calls that cost more than on it all the same: each says why (iTialx on
// X, 12-24). One call and several; the cache alone, and the input too
const dearer = {
  en: [["1 call ran at a higher list price than m-dear (Dear)'s, for example on a model no longer in the group or past a long prompt's price step. It is weighed at its own price, so it saved nothing.", "1 call cost $1.83 more than it would have on the group's priciest member, because of its cached input."],
    ["4 calls ran at a higher list price than m-dear (Dear)'s, for example on a model no longer in the group or past a long prompt's price step. Each is weighed at its own price, so it saved nothing.", "200 calls cost $1.83 more than they would have on the group's priciest member, because of their cached input."], "200 calls cost $1.83 more than they would have on the group's priciest member, because of their input."],
  zh: [["1 次调用的标价高于 m-dear (Dear)（例如所用模型已不在组内，或长输入按更高一档计费），按它自己的价格算，所以没有省下。", "1 次调用比用组内最贵的成员多花了 $1.83，因为缓存输入更贵。"],
    ["4 次调用的标价高于 m-dear (Dear)（例如所用模型已不在组内，或长输入按更高一档计费），按它自己的价格算，所以没有省下。", "200 次调用比用组内最贵的成员多花了 $1.83，因为缓存输入更贵。"], "200 次调用比用组内最贵的成员多花了 $1.83，因为输入更贵。"],
  "zh-TW": [["1 次呼叫的標價高於 m-dear (Dear)（例如所用模型已不在組內，或長輸入按更高一級計費），按它自己的價格算，所以沒有省下。", "1 次呼叫比用組內最貴的成員多花了 $1.83，因為快取輸入更貴。"],
    ["4 次呼叫的標價高於 m-dear (Dear)（例如所用模型已不在組內，或長輸入按更高一級計費），按它自己的價格算，所以沒有省下。", "200 次呼叫比用組內最貴的成員多花了 $1.83，因為快取輸入更貴。"], "200 次呼叫比用組內最貴的成員多花了 $1.83，因為輸入更貴。"],
  ja: [["1 件の呼び出しは m-dear (Dear) より定価が高いものでした（グループから外れたモデルや、長い入力で上の価格帯になった場合など）。それ自身の価格で計算するため、節約はありません。", "1 件の呼び出しは、キャッシュ入力の料金のため、グループ内で最も高いメンバーより $1.83 多くかかりました。"],
    ["4 件の呼び出しは m-dear (Dear) より定価が高いものでした（グループから外れたモデルや、長い入力で上の価格帯になった場合など）。それ自身の価格で計算するため、節約はありません。", "200 件の呼び出しは、キャッシュ入力の料金のため、グループ内で最も高いメンバーより $1.83 多くかかりました。"], "200 件の呼び出しは、入力の料金のため、グループ内で最も高いメンバーより $1.83 多くかかりました。"],
  de: [["1 Aufruf hatte einen höheren Listenpreis als m-dear (Dear), etwa bei einem Modell, das nicht mehr in der Gruppe ist, oder in einer höheren Preisstufe für lange Eingaben. Er wird mit seinem eigenen Preis gerechnet und hat daher nichts gespart.", "1 Aufruf kostete wegen seiner Eingabe aus dem Cache $1.83 mehr als mit dem teuersten Mitglied der Gruppe."],
    ["4 Aufrufe hatten einen höheren Listenpreis als m-dear (Dear), etwa bei einem Modell, das nicht mehr in der Gruppe ist, oder in einer höheren Preisstufe für lange Eingaben. Jeder wird mit seinem eigenen Preis gerechnet und hat daher nichts gespart.", "200 Aufrufe kosteten wegen ihrer Eingabe aus dem Cache $1.83 mehr als mit dem teuersten Mitglied der Gruppe."], "200 Aufrufe kosteten wegen ihrer Eingabe $1.83 mehr als mit dem teuersten Mitglied der Gruppe."],
  ko: [["호출 1건은 m-dear (Dear)보다 목록 단가가 높았어요(예: 그룹에서 빠진 모델이거나, 긴 입력이라 더 높은 단가 구간인 경우). 자체 단가로 계산하므로 절감액이 없어요.", "호출 1건은 캐시 입력 비용 때문에 그룹에서 가장 비싼 멤버보다 $1.83 더 들었어요."],
    ["호출 4건은 m-dear (Dear)보다 목록 단가가 높았어요(예: 그룹에서 빠진 모델이거나, 긴 입력이라 더 높은 단가 구간인 경우). 자체 단가로 계산하므로 절감액이 없어요.", "호출 200건은 캐시 입력 비용 때문에 그룹에서 가장 비싼 멤버보다 $1.83 더 들었어요."], "호출 200건은 입력 비용 때문에 그룹에서 가장 비싼 멤버보다 $1.83 더 들었어요."],
};
function withDearer(more) {
  const p = structuredClone(proofs);
  Object.assign(p.mix, more);
  // less than a cent is no line
  Object.assign(p.even, { moreCalls: 3, more: 0.004 });
  return { saved, proofs: p };
}

function serve(lang, web, asked, data = { saved, proofs }) {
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
    if (url.pathname === "/api/groups/saved") return json(data.saved);
    if (url.pathname === "/api/groups/saved/proof") {
      const g = url.searchParams.get("group");
      asked.push(g + " " + url.searchParams.get("period"));
      return data.proofs[g] ? json(data.proofs[g]) : r.fulfill({ status: 404, body: "no such group" });
    }
    if (url.pathname === "/api/window/fit") return r.fulfill({ status: 204 });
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

async function open(t, engine, { lang = "en", width = 1280, motion = "reduce", name = "", data } = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: motion })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-routing-saved-proof${name}.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], asked = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, width < 600, asked, data));
  await page.goto("http://magpie.test/?view=groups");
  return { page, errors, asked };
}

const settled = (page) => page.waitForFunction(() => !document.querySelector("#view-groups .sv-hero").getAnimations({ subtree: true }).some((a) => a.playState === "running"), null, { timeout: 3000 });
const cells = (rows) => rows.evaluateAll((trs) => trs.map((tr) => [...tr.children].map((c) => c.textContent)));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [1280, 390]) {
      test(`${engine} ${lang} ${width}px: a group's row unfolds how its figure was worked out, adding up to it, and folds it again`, async (t) => {
        const { page, errors, asked } = await open(t, engine, { lang, width, name: `-${width}` });
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator(".sv-group").first().waitFor({ timeout: boot });
        await settled(page);
        const row = hero.locator('.sv-group[data-id="mix"]');
        assert.equal(await hero.locator(".sv-proof").count(), 0, "nothing unfolded at first");
        assert.equal(await row.getAttribute("aria-expanded"), "false");
        const figure = await row.locator(".sv-gsaved").textContent();
        assert.equal(figure, "$6.30");
        const y0 = (await row.boundingBox()).y;

        await row.click();
        const proof = hero.locator(".sv-proof");
        await proof.locator(".sv-pmembers").waitFor();
        await settled(page);
        // the row stays where it was (a click never scrolls), picked, the chart its own
        assert(Math.abs((await row.boundingBox()).y - y0) < 1, "the row didn't move");
        assert.equal(await row.getAttribute("aria-pressed"), "true");
        assert.equal(await row.getAttribute("aria-expanded"), "true");
        assert.equal(await row.getAttribute("aria-controls"), await proof.getAttribute("id"));
        assert.equal(await hero.locator(".sv-read").textContent().then((s) => s.startsWith("Mix")), true, "the chart shows Mix's days");
        // right under its row
        assert.equal(await row.evaluate((r) => r.nextElementSibling?.classList.contains("sv-proof")), true);
        assert.deepEqual(asked, ["mix 30d"]);

        // the priciest member, named with its prices
        assert((await proof.locator(".sv-plead").textContent()).includes(w.lead), await proof.locator(".sv-plead").textContent());
        const heads = await proof.locator(".sv-pmembers thead th").allTextContents();
        assert.equal(heads[0], w.model);
        assert.equal(heads[7], w.at);
        assert.equal(heads[8], w.diff);
        const tokens = await page.evaluate(() => [fmtN(1000000), fmtN(100000), fmtN(100000), fmtN(10000)]);
        const rows = await cells(proof.locator(".sv-pmembers tbody tr"));
        assert.deepEqual(rows, [
          ["m-cheap", "$1 / $2", "1", tokens[0], tokens[1], "0", "$1.20", "$7.50", "$6.30"],
          ["m-dear", "$5 / $25", "1", tokens[2], tokens[3], "0", "$0.75", "$0.75", "$0.00"],
          ["m-odd", "—", "1", "—", "—", "—", "—", "—", "—"],
        ]);
        // green only for what was less
        assert.deepEqual(await proof.locator(".sv-pmembers td.less").allTextContents(), ["$6.30", "$6.30"]);
        // the total is the row's figure
        const total = (await cells(proof.locator(".sv-pmembers tfoot tr")))[0];
        assert.deepEqual(total, [w.total, "", "2", "", "", "", "$1.95", "$8.25", figure]);
        assert.equal(await proof.locator(".sv-pnote").textContent(), w.none);
        // tabular digits, and nothing wider than the page
        assert.equal(await proof.locator(".sv-ptbl").first().evaluate((e) => getComputedStyle(e).fontVariantNumeric), "tabular-nums");
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll of the page (${over}px)`);
        const box = await proof.boundingBox(), card = await hero.boundingBox();
        assert(box.x >= card.x - 1 && box.x + box.width <= card.x + card.width + 1, "inside the card");

        // the latest calls, one by one
        const more = proof.locator(".sv-pmore");
        assert.equal(await more.textContent(), w.latest);
        assert.equal(await more.getAttribute("aria-expanded"), "false");
        assert.equal(await proof.locator(".sv-pcalls").isVisible(), false);
        await more.click();
        assert.equal(await more.getAttribute("aria-expanded"), "true");
        const calls = await cells(proof.locator(".sv-pcalls tbody tr"));
        assert.deepEqual(calls.map((c) => c.slice(1)), [
          ["Claude Code", "m-odd", tokens[0], "0", "0", "—", "—"],
          ["Claude Code", "m-dear", tokens[2], tokens[3], "0", "$0.75", "$0.75"],
          ["Codex", "m-cheap", tokens[0], tokens[1], "0", "$1.20", "$7.50"],
        ]);
        await more.click();
        assert.equal(await proof.locator(".sv-pcalls").isVisible(), false);

        // again: folded away, the chart every group's
        await row.click();
        await settled(page);
        assert.equal(await hero.locator(".sv-proof").count(), 0, "folded away");
        assert.equal(await row.getAttribute("aria-expanded"), "false");
        assert.equal(await row.getAttribute("aria-pressed"), "false");
        // and opened again from what was read: not asked again
        await row.click();
        await proof.locator(".sv-pmembers").waitFor();
        assert.deepEqual(asked, ["mix 30d"]);
        // another row: it moves there
        // once Mix's has opened, Even's row brought into the middle (on a
        // phone the box pushes it under the bar on top)
        await settled(page);
        const even = hero.locator('.sv-group[data-id="even"]');
        await even.evaluate((e) => e.scrollIntoView({ block: "center" }));
        await even.click();
        await hero.locator('.sv-group[data-id="even"] + .sv-proof .sv-pmembers').waitFor();
        await settled(page);
        assert.equal(await hero.locator(".sv-proof").count(), 1, "one at a time");
        assert.deepEqual((await cells(hero.locator(".sv-proof .sv-pmembers tfoot tr")))[0].slice(-3), ["$1.00", "$3.00", "$2.00"]);
        assert.deepEqual(asked, ["mix 30d", "even 30d"]);
        assert.deepEqual(errors, []);
      });
    }
  }

  for (const [lang, w] of Object.entries(oneHour)) {
    for (const width of lang === "en" ? [1280, 390] : [1280]) {
      test(`${engine} ${lang} ${width}px: a call's 1-hour cache writes are said apart, with their rate (#9328)`, async (t) => {
        const { page, errors } = await open(t, engine, { lang, width, name: `-1h-${width}`, data: withOneHour() });
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator(".sv-group").first().waitFor({ timeout: boot });
        await settled(page);
        await hero.locator('.sv-group[data-id="mix"]').click();
        const proof = hero.locator(".sv-proof");
        await proof.locator(".sv-pmembers").waitFor();
        const lead = await proof.locator(".sv-plead").textContent();
        assert(lead.includes(w.lead), lead);
        const [cheap, dear] = await proof.locator(".sv-pmembers tbody tr").evaluateAll((trs) => trs.slice(0, 2).map((tr) => [...tr.children].map((c) => c.title)));
        assert.equal(cheap[1], w.price);
        const [k20, k80, k100] = await page.evaluate(() => [fmtN(20000), fmtN(80000), fmtN(100000)]);
        assert.equal(cheap[5], `${w.cache[0]} 0 · ${w.cache[1]} ${k20} · ${w.cache[2]} ${k80}`);
        assert.equal((await cells(proof.locator(".sv-pmembers tbody tr")))[0][5], k100);
        // a member with none says its writes as one, at one rate
        assert.equal(dear[1].split("$6.25").length, 2, dear[1]);
        assert(!dear[5].includes(w.cache[1]) && !dear[5].includes(w.cache[2]), dear[5]);
        // and the call itself, in the latest calls
        await proof.locator(".sv-pmore").click();
        const call = await proof.locator(".sv-pcalls tbody tr").nth(2).evaluate((tr) => tr.children[5].title);
        assert.equal(call, `${w.cache[0]} 0 · ${w.cache[1]} ${k20} · ${w.cache[2]} ${k80}`);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll of the page (${over}px)`);
        assert.deepEqual(errors, []);
      });
    }
  }

  for (const [lang, said] of Object.entries(atPeak)) {
    for (const [i, w] of said.entries()) {
      test(`${engine} ${lang}: ${i + 1} call${i ? "s" : ""} in peak hours, said under the figures`, async (t) => {
        const width = i ? 390 : 1280;
        const { page, errors } = await open(t, engine, { lang, width, name: `-peak-${i + 1}`, data: withPeak(!!i) });
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator(".sv-group").first().waitFor({ timeout: boot });
        // the group nothing was billed at peak in says nothing of it
        await hero.locator('.sv-group[data-id="even"]').click();
        await hero.locator(".sv-proof .sv-pmembers").waitFor();
        assert.equal(await hero.locator(".sv-proof .sv-pnote").count(), 0);
        await hero.locator('.sv-group[data-id="mix"]').click();
        await page.waitForFunction(() => document.querySelectorAll("#view-groups .sv-proof .sv-pnote").length === 2);
        assert.equal(await hero.locator(".sv-proof .sv-pnote").nth(1).textContent(), w);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        assert.deepEqual(errors, []);
      });
    }
  }

  for (const [lang, [one, some, input]] of Object.entries(dearer)) {
    for (const [what, width, more, said] of [
      ["one call", 1280, { own: 1, moreCalls: 1, more: 1.83 }, one],
      ["several", 390, { own: 4, moreCalls: 200, more: 1.83 }, some],
      ["several, for their input too", 1280, { moreCalls: 200, more: 1.83, moreInput: true }, [input]],
    ]) {
      test(`${engine} ${lang}: ${what} dearer than the priciest member, the evidence says why`, async (t) => {
        const { page, errors } = await open(t, engine, { lang, width, name: `-dearer-${said.length}-${width}`, data: withDearer(more) });
        const hero = page.locator("#view-groups .sv-hero");
        await hero.locator(".sv-group").first().waitFor({ timeout: boot });
        await hero.locator('.sv-group[data-id="even"]').click();
        await hero.locator(".sv-proof .sv-pmembers").waitFor();
        assert.equal(await hero.locator(".sv-proof .sv-pnote").count(), 0, "a group with none says nothing of it");
        await hero.locator('.sv-group[data-id="mix"]').click();
        await page.waitForFunction((n) => document.querySelectorAll("#view-groups .sv-proof .sv-pnote").length === n, said.length + 1);
        assert.deepEqual((await hero.locator(".sv-proof .sv-pnote").allTextContents()).slice(1), said);
        const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
        assert(over <= 0, `no sideways scroll (${over}px)`);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: a call of no known price since the evidence was read reads it again (#9323)`, async (t) => {
    // the row's next reading differs from the evidence's in its unpriced
    // calls alone: a call of no known price adds to no sum
    const data = { saved: structuredClone(saved), proofs: structuredClone(proofs) };
    const { page, errors, asked } = await open(t, engine, { data });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-group").first().waitFor({ timeout: boot });
    await settled(page);
    await hero.locator('.sv-group[data-id="mix"]').click();
    const proof = hero.locator(".sv-proof");
    await proof.locator(".sv-pmembers").waitFor();
    assert.equal(await proof.locator(".sv-pnote").textContent(), words.en.none);
    data.saved.unpriced = 2;
    data.saved.groups[0].unpriced = 2;
    data.proofs.mix.unpriced = 2;
    data.proofs.mix.members[2].unpriced = 2;
    // the next reading, a minute on
    await page.evaluate(() => {
      const now = Date.now;
      Date.now = () => now() + 61e3;
      window.dispatchEvent(new Event("focus"));
    });
    await page.waitForFunction(() => document.querySelector("#view-groups .sv-proof .sv-pnote")?.textContent === "2 calls had no known price and are not counted.");
    assert.deepEqual(asked, ["mix 30d", "mix 30d"]);
    assert.equal((await cells(proof.locator(".sv-pmembers tbody tr")))[2][2], "2");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: with motion on, the evidence glides open from nothing and shut, a little faster, and is gone after`, async (t) => {
    const { page, errors } = await open(t, engine, { motion: "no-preference", name: "-motion" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-group").first().waitFor({ timeout: boot });
    await settled(page);
    // the glides it starts are held as they start, in the page's own tick
    await page.evaluate(() => {
      window.glides = [];
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (frames, opts) {
        const a = animate.call(this, frames, opts);
        if (this.classList.contains("sv-proof")) window.glides.push({ frames: frames.map((f) => ({ height: f.height, opacity: f.opacity })), ms: opts.duration, easing: opts.easing, opened: this.isConnected });
        return a;
      };
    });
    const row = hero.locator('.sv-group[data-id="mix"]');
    await row.click();
    await hero.locator(".sv-proof .sv-pmembers").waitFor();
    await settled(page);
    const tall = (await hero.locator(".sv-proof").boundingBox()).height;
    let g = await page.evaluate(() => window.glides);
    assert.equal(g.length, 1, JSON.stringify(g));
    assert.equal(g[0].frames[0].height, "0px", "from nothing");
    assert(Math.abs(parseFloat(g[0].frames[1].height) - tall) < 1, `to its height: ${JSON.stringify(g[0])} ${tall}`);
    assert(g[0].ms <= 260 && g[0].easing.replace(/ /g, "") === "cubic-bezier(.23,1,.32,1)", JSON.stringify(g[0]));
    await page.evaluate(() => (window.glides = []));
    await row.click();
    // while it closes it is still there, under its row, and can't be reached
    const going = await page.evaluate(() => {
      const p = document.querySelector("#view-groups .sv-proof");
      return p && { under: p.previousElementSibling?.dataset.id, inert: p.inert, hidden: p.getAttribute("aria-hidden") };
    });
    assert.deepEqual(going, { under: "mix", inert: true, hidden: "true" });
    g = await page.evaluate(() => window.glides);
    assert.equal(g.length, 1, JSON.stringify(g));
    assert(Math.abs(parseFloat(g[0].frames[0].height) - tall) < 1 && g[0].frames[1].height === "0px", JSON.stringify(g[0]));
    assert(g[0].ms < 240, "closing is faster than opening");
    await settled(page);
    assert.equal(await hero.locator(".sv-proof").count(), 0, "gone once shut");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: with motion reduced, the evidence only fades`, async (t) => {
    const { page, errors } = await open(t, engine, { name: "-calm" });
    const hero = page.locator("#view-groups .sv-hero");
    await hero.locator(".sv-group").first().waitFor({ timeout: boot });
    await settled(page);
    await page.evaluate(() => {
      window.glides = [];
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (frames, opts) {
        if (this.classList.contains("sv-proof")) window.glides.push(frames.flatMap((f) => Object.keys(f)));
        return animate.call(this, frames, opts);
      };
    });
    const row = hero.locator('.sv-group[data-id="mix"]');
    await row.click();
    await hero.locator(".sv-proof .sv-pmembers").waitFor();
    await settled(page);
    await row.click();
    await settled(page);
    assert.equal(await hero.locator(".sv-proof").count(), 0);
    const g = await page.evaluate(() => window.glides);
    assert.equal(g.length, 2, JSON.stringify(g));
    assert(g.every((keys) => keys.every((k) => k === "opacity")), `only fades: ${JSON.stringify(g)}`);
    assert.deepEqual(errors, []);
  });
}
