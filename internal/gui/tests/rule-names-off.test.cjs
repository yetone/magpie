// Run with Node's test runner and Playwright on the module path; see README.md.
// A rule that names a model switched off in the group sends it nothing, and
// the editor said nothing of it (SUSTYuxiao in #1915, #2101): now the rule's
// hint does. One of several off is named; all off says the rule sends to none
// and what decides then. It follows the members' switches at once, and a
// group switched off itself is said too. Nothing is said where it would be
// untrue or is said already: no member off, one whose provider is off or that
// magpie has no more (their chips have it), one a group in the group still
// has (#625), a pause, and a group picked by hand. In every language,
// Chromium and WebKit, a narrow window too.
// SHOTS=<folder> writes pictures of the editor there.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const GPT = "oa/gpt-6.3-astra", DS = "ds/deepseek-v4.1-flash", GLM = "zp/glm-5.2", QWEN = "qw/qwen-lite", RELAY = "rl/relay-large", GONE = "gone/old-model";
const INNER = "group/inner", SLEEP = "group/sleep";
const models = [
  { id: GPT, name: "gpt-6.3-astra", providerName: "OpenAI", icon: "openai", efforts: ["low", "medium", "high"] },
  { id: DS, name: "deepseek-v4.1-flash", providerName: "DeepSeek", icon: "deepseek", efforts: ["low", "high"] },
  { id: GLM, name: "glm-5.2", providerName: "Zhipu", icon: "zhipu" },
  { id: QWEN, name: "qwen-lite", providerName: "Qwen", icon: "qwen" },
];
const words = {
  en: { edit: "Edit", some: "{models}: off, skipped by this rule", all: "all are off, so this rule sends to none: the next matching rule decides, else the routing", one: "it is off, so this rule sends it nothing: the next matching rule decides, else the routing", and: ", " },
  zh: { edit: "编辑", some: "{models}：已关闭，这条规则会跳过", all: "它们都已关闭，这条规则一个也不发：请求按后面命中的规则走，没有就按路由方式走", one: "它已关闭，这条规则不会发给它：请求按后面命中的规则走，没有就按路由方式走", and: "、" },
  "zh-TW": { edit: "編輯", some: "{models}：已關閉，這條規則會跳過", all: "它們都已關閉，這條規則一個也不發：請求按後面命中的規則走，沒有就按路由方式走", one: "它已關閉，這條規則不會發給它：請求按後面命中的規則走，沒有就按路由方式走", and: "、" },
  ja: { edit: "編集", some: "{models}：オフのため、このルールではスキップします", all: "すべてオフで送りません。次に一致するルールかルーティングに従います", one: "オフなので送りません。次に一致するルールかルーティングに従います", and: "、" },
  de: { edit: "Bearbeiten", some: "{models}: aus, von dieser Regel übersprungen", all: "alle aus, erhalten nichts: Es gilt die nächste passende Regel, sonst das Routing", one: "ist aus, erhält nichts: Es gilt die nächste passende Regel, sonst das Routing", and: ", " },
  ko: { edit: "편집", some: "{models}: 꺼져 있어 이 규칙에서 건너뛰어요", all: "모두 꺼져 있어 보내지 않아요. 다음에 일치하는 규칙, 없으면 라우팅 방식을 따라요", one: "꺼져 있어 보내지 않아요. 다음에 일치하는 규칙, 없으면 라우팅 방식을 따라요", and: ", " },
};

// the rules of the group Work, by what each is about
const RULES = [
  ["one", { use: DS, effort: "low" }],
  ["some", { use: DS, more: [GLM, GPT], images: true }], // DS and GLM take none: moot while they are off
  ["all", { use: DS, more: [GLM], compact: true }],
  ["on", { use: GPT, effort: "high" }],
  ["pause", { use: DS, pause: true, time: { from: "09:00", to: "18:00" } }],
  ["providerOff", { use: RELAY, effort: "low" }],
  ["gone", { use: GONE, effort: "low" }],
  ["groupOff", { use: SLEEP, effort: "low" }],
  ["inside", { use: QWEN, effort: "low" }],
];
const infoOf = (id) => id === RELAY ? { id, ready: false, providerOff: true, offWhy: "off", name: "Relay", model: "relay-large" }
  : id === GONE ? { id, ready: false } : id.startsWith("group/") ? { id, ready: true, group: true } : { id, ready: true, images: id === GPT };
const group = (id, name, members, more = {}) => ({ id, name, members, fast: [], off: [], routing: "order", ready: true, rules: [], memberInfo: members.map(infoOf), ...more });
const groups = () => [
  group("work", "Work", [GPT, DS, GLM, QWEN, RELAY, GONE, INNER, SLEEP], { off: [DS, GLM, QWEN, GONE], rules: RULES.map(([, r]) => r) }),
  group("byhand", "Byhand", [GPT, DS], { routing: "manual", pick: GPT, off: [DS], rules: [{ use: DS, effort: "low" }] }),
  group("study", "Study", [GPT, DS, GLM], { off: [DS, GLM], rules: [{ use: DS, effort: "low" }, { use: GLM, more: [GPT], images: true }, { use: DS, more: [GLM], tokens: 20000 }] }),
  group("inner", "Inner", [QWEN]),
  group("sleep", "Sleep", [GPT], { disabled: true }),
];

function serve(lang, theme) {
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
    if (url.pathname === "/api/groups/plan") return json({ routing: "order", rows: [], out: [] });
    if (url.pathname === "/api/groups" || url.pathname.startsWith("/api/groups/")) return json({ models, pools: [], groups: groups() });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await r.fulfill({ body: await fs.readFile(file), contentType }); } catch { await r.fulfill({ status: 404 }); }
  };
}

// what sticks out of the editor or the page
const overflow = (page) => page.evaluate(() => {
  const out = [], ed = document.querySelector(".rt-gedit").getBoundingClientRect();
  if (document.documentElement.scrollWidth > document.documentElement.clientWidth) out.push("page");
  for (const e of document.querySelectorAll(".rt-gedit .rt-rule *")) {
    const b = e.getBoundingClientRect();
    if (b.width && (b.left < ed.left - 0.5 || b.right > ed.right + 0.5)) out.push(`${e.className} ${Math.round(b.left)}-${Math.round(b.right)} of ${Math.round(ed.left)}-${Math.round(ed.right)}`);
  }
  return out;
});

const shots = process.env.SHOTS;
const nameOf = (id) => id.split("/")[1];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a rule says which of its models are switched off in the group`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries(words)) for (const width of [1100, 390]) {
      await t.test(`${lang} ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1300 }, reducedMotion: "reduce", colorScheme: "light", deviceScaleFactor: shots ? 2 : 1 });
        const page = await context.newPage();
        page.setDefaultTimeout(15000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, "light"));
        const ed = page.locator(".rt-gedit");
        const open = async (name) => {
          await page.goto("http://magpie.test/?view=groups");
          await page.locator(".rt-group", { hasText: name }).locator("button", { hasText: w.edit }).first().click();
          await ed.locator(".rt-rule").first().waitFor();
        };
        // what each rule's hint says, by the rule's name above
        const said = async () => Object.fromEntries((await ed.locator(".rt-rule .rt-rwarn").allTextContents()).map((s, i) => [RULES[i][0], s]));
        // the member's switch clicked, which stays under the pointer
        const flip = async (name) => {
          const sw = ed.locator(".fbrow", { has: page.locator(".n", { hasText: name }) }).locator("button.rt-mon");
          const top = async () => Math.round((await sw.boundingBox()).y);
          // to the middle of the window with the wheel, as the reader would,
          // and pressed with the mouse, which scrolls nothing of its own
          await page.mouse.move(width / 2, 650);
          for (let i = 0, y; i < 20 && ((y = await top()) < 400 || y > 900); i++) {
            await page.mouse.wheel(0, y - 650);
            await page.waitForTimeout(150);
          }
          const at = await top(), on = await sw.getAttribute("aria-checked"), b = await sw.boundingBox();
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
          assert.equal(await sw.getAttribute("aria-checked"), on === "true" ? "false" : "true");
          assert.equal(await top(), at, "the click moves nothing");
        };
        const some = (...ids) => w.some.replace("{models}", ids.map(nameOf).join(w.and));

        await open("Work");
        let now = await said();
        const pause = now.pause;
        assert(pause && !pause.includes(w.one), `a pause says only what a pause does: ${pause}`);
        assert.deepEqual(now, { one: w.one, some: some(DS, GLM), all: w.all, on: "", pause, providerOff: "", gone: "", groupOff: w.one, inside: "" });
        // said already by their chips, so not twice
        assert.match(await ed.locator(".rt-rule").nth(5).locator(".rt-model").textContent(), /relay-large · Relay · ./);
        assert.equal(await ed.locator(".rt-rule").nth(6).locator(".rt-model.none").count(), 1);
        assert.deepEqual(await overflow(page), []);

        // on again: nothing said of it, at once
        await flip(nameOf(DS));
        now = await said();
        assert.deepEqual(now, { one: "", some: now.some, all: some(GLM), on: "", pause, providerOff: "", gone: "", groupOff: w.one, inside: "" });
        assert(now.some.startsWith(some(GLM) + " · " + nameOf(DS) + ": "), `what its models on take is said after it: ${now.some}`);
        await flip(nameOf(GLM));
        now = await said();
        assert.deepEqual([now.one, now.all, now.on], ["", "", ""]);
        assert(!now.some.includes(some(GLM)));
        // off again
        await flip(nameOf(DS));
        now = await said();
        assert.deepEqual([now.one, now.all], [w.one, some(DS)]);
        assert(now.some.startsWith(some(DS) + " · "));
        // the group that still had one off here, off too
        await flip("Inner");
        assert.equal((await said()).inside, w.one);
        assert.deepEqual(await overflow(page), []);

        // picked by hand, the rules wait and the page says so
        await open("Byhand");
        assert.deepEqual(await ed.locator(".rt-rule .rt-rwarn").allTextContents(), [""]);

        // a group as people set one up: each says it in one line where the
        // window has the room
        await open("Study");
        const hints = await ed.locator(".rt-rule .rt-rwarn").evaluateAll((xs) => xs.map((x) => [x.textContent, x.getClientRects().length && new Set([...(() => { const r = document.createRange(); r.selectNodeContents(x); return r.getClientRects(); })()].map((b) => Math.round(b.top / 6))).size]));
        assert.deepEqual(hints.map((x) => x[0]), [w.one, some(GLM), w.all]);
        if (width === 1100) assert.deepEqual(hints.map((x) => x[1]), [1, 1, 1], "one line each");
        assert.deepEqual(await overflow(page), []);
        if (shots && lang === "zh") {
          await page.mouse.move(width / 2, 650);
          await page.mouse.wheel(0, Math.round((await ed.locator(".rt-rule").first().boundingBox()).y) - 650);
          await page.waitForTimeout(300);
          await page.screenshot({ path: path.join(shots, `rule-off-${width}-light-${engine}.png`) });
        }
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });
}
