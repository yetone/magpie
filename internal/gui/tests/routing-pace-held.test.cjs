// Run with Node's test runner and Playwright on the module path; see README.md.
// An account held as its window is kept to its pace (Keep pace, chet030714
// on X) is told so wherever a request says who was left out, never that it
// is at a cap: Routing's seat, the request's story, magpie's own 429 in the
// row and in the Gateway page's Recent calls, with what turns it off (its
// meter, or its usage cap's pill where its row has none), and the group
// editor's preview. Every language, Chromium and WebKit; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const acct = (who, extra = {}) => ({ id: `codex@${who}`, provider: "codex", name: "Codex", who, kind: "account", model: "gpt-5.5", plan: "Plus", ...extra });
// as the gateway records it: 70% of the five hours used with 40.2% of its
// time gone by, which is the line it is held at
const held = { ...acct("me@example.com"), unlisted: true, capped: 41, capShare: 40.2, used: 70, capBack: iso(now + 96 * 60e3), capWindow: "5 hours", capOwn: true, capPace: true };
const spare = acct("spare@example.com", { known: true, used: 20 });
const member = "codex/gpt-5.5";
const group = { id: "day", name: "Day", routing: "order", members: [member] };
const error = "every account at its usage cap";
const served = { id: 2, seq: 2, time: iso(now - 30e3), agent: "claude", model: "day", provider: "codex", group, order: [spare], left: [held],
  tries: [{ id: spare.id, model: "gpt-5.5", start: iso(now - 30e3), done: true, status: 200, ms: 900 }], done: true, status: 200, ms: 900, tokens: 1200 };
const refused = { id: 1, seq: 1, time: iso(now - 90e3), agent: "codex", model: "gpt-5.5", provider: "codex", order: [], tries: [], done: true, status: 429, ms: 3, error, capHeld: held };
const call = { id: 1, time: iso(now - 90e3), agent: "codex", model: "gpt-5.5", from: "codex", to: "codex", status: 429, ms: 3, error, capHeld: held };
const card = (user, used) => ({ provider: "codex", name: "Codex", icon: "codex-color", user, plan: "Plus", readAt: iso(now), windows: [{ name: "5 hours", capId: "5 hours", used, resetsAt: iso(now + 3 * 36e5), capped: true }] });
const codex = { id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-5.5", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: held.who, plan: "PLUS", logins: [{ user: held.who, active: true, on: true }, { user: spare.who, on: true }] },
  accountWindowPaces: { [held.who]: { "5 hours": true } } };
const plan = { routing: "", rows: [{ ...spare, member }], out: [{ ...held, member }] };

// a relay's key held the same way
const key = { id: "relay#k1", provider: "relay", name: "Relay", who: "Main", kind: "key", model: "model-a", unlisted: true, capped: 41, capShare: 40.2, used: 70, capBack: held.capBack, capWindow: "5 hours", capOwn: true, capPace: true };
const relay = { id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "model-a", name: "Model A", on: true }], agents: [], fallback: [], headers: {}, key: { set: true, masked: "sk-…one" },
  keyList: [{ id: "k1", name: "Main", masked: "sk-…one", on: true, usageCap: true }], balanceToken: { takes: false, set: false }, proxy: "", accountWindowPaces: { k1: { "5 hours": true } } };
const keyCard = { ...card("Main", 70), provider: "relay", name: "Relay", icon: "generic", key: "k1" };
const unread = (c) => ({ ...c, windows: [], error: "HTTP 500" });

function serve(lang, { who = held, cards = [card(held.who, 70), card(spare.who, 20), keyCard], featuresOff = [], codexOwn = {} } = {}) {
  const settings = { lang, theme: "light" };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, featuresOff })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }, { id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: iso(Date.now()), seq: 2, totals: { requests: 2, rerouted: 0, errors: 1 }, routes: [served, refused] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") {
      return json({ models: [{ id: member, name: "gpt-5.5", provider: "codex", providerName: "Codex", icon: "codex-color" }], pools: [], deciders: [], found: true, links: {}, from: {},
        groups: [{ ...group, ready: true, memberInfo: [{ id: member, ready: true }] }] });
    }
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/plan") return json(plan);
    if (url.pathname === "/api/providers") return json({ providers: [{ ...codex, ...codexOwn }, relay], plugins: [], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls: [{ ...call, capHeld: who }], groups: [] } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { seat: "held: ahead of its pace", row: "ahead of its pace", short: "5 hours at 70%, past its pace: 40.2% of its time gone by",
    left: "is left out: 5 hours is 70% used with 41% of its time gone by, and is kept to its pace", off: "To use it now, turn off Keep pace: Providers → the account → click its “5 hours” meter" },
  zh: { seat: "超出配速，先停用", row: "超出配速", short: "5 小时已用 70%，超出配速：时间才过去 40.2%",
    left: "不参与：5 小时已用 70%，时间才过去 41%，超出配速", off: "要现在就用，请关掉「按配速」：供应商 → 该账号 → 点击它的「5 小时」用量条" },
  "zh-TW": { seat: "超出配速，先停用", row: "超出配速", short: "5 小時已用 70%，超出配速：時間才過去 40.2%",
    left: "不參與：5 小時已用 70%，時間才過去 41%，超出配速", off: "要現在就用，請關掉「按配速」：供應商 → 該帳號 → 點擊它的「5 小時」用量條" },
  ja: { seat: "ペース超過で停止中", row: "ペース超過", short: "5 時間は 70% 使用済みでペース超過：過ぎた時間は 40.2%",
    left: "は除外：5 時間は 70% 使用済みで、過ぎた時間は 41% です", off: "今すぐ使うには「ペースを守る」をオフにしてください" },
  de: { seat: "angehalten: dem Tempo voraus", row: "dem Tempo voraus", short: "5 Stunden bei 70 %, dem Tempo voraus: 40.2 % der Zeit vergangen",
    left: "wird übergangen: 5 Stunden ist zu 70", off: "Um es jetzt zu nutzen, „Tempo halten“ ausschalten" },
  ko: { seat: "소진 속도 초과로 멈춤", row: "소진 속도 초과", short: null, left: "제외: 5시간 사용량은 70%인데 시간은 41%만 지나", off: null },
};
const boot = 15000; // the page's boot under the whole suite's load (#3478)

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: an account ahead of its pace is told so, and how to use it now`, async (t) => {
      const w = want[lang];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const pages = [];
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          for (const [i, p] of pages.entries()) if (!p.isClosed()) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${i}-routing-pace-held.png`) });
        }
        await browser.close();
      });
      const errors = [];
      const open = async (view, width) => {
        const page = await (await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" })).newPage();
        pages.push(page);
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
        await page.route("**/*", serve(lang));
        await page.goto(`http://magpie.test/?view=${view}`);
        await page.waitForFunction("providers?.providers?.length > 0", null, { timeout: boot });
        return page;
      };
      const text = (loc) => loc.evaluate((e) => e.textContent.replace(/\s+/g, " ").trim());
      const over = async (page) => assert.ok(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth) <= 1, "the page scrolls sideways");

      for (const width of [980, 420]) {
        // its seat, and the story of the request the other one took
        const rt = await open("routing", width);
        const seat = rt.locator(`.rt-accts > li[title^="${held.id}"]`);
        await seat.first().waitFor({ timeout: boot });
        // its words come a paint after its row
        await rt.waitForFunction((id) => document.querySelector(`.rt-accts > li[title^="${id}"] em`)?.textContent.trim(), held.id, { timeout: boot });
        assert.equal(await text(seat.first().locator("em").first()), w.seat);
        const told = async (status, words) => {
          const row = rt.locator(".rt-req", { hasText: status === 429 ? "429" : /^(?!.*429)/ }).first();
          await row.click();
          let steps = [];
          for (let i = 0; i < 40; i++) {
            steps = await rt.locator(".rt-steps li").evaluateAll((ls) => ls.map((l) => l.textContent.replace(/\s+/g, " ")));
            if (steps.some((s) => s.includes(words))) return steps;
            await rt.waitForTimeout(50);
          }
          assert.fail(`${words} · ${JSON.stringify(steps)}`);
        };
        const left = await told(200, w.left);
        assert.ok(left.find((s) => s.includes(w.left)).includes(held.who), JSON.stringify(left));
        // magpie's own 429: the row's words, then who and what turns it off
        const row = await text(rt.locator(".rt-req", { hasText: "429" }).first());
        if (w.short) assert.ok(row.includes("429 " + w.short), row);
        assert.ok(!row.includes(error), row);
        if (w.off) await told(429, w.off);
        await over(rt);

        // the group editor's preview
        const gr = await open("groups", width);
        await gr.locator(`.rt-group[data-id="${group.id}"]`).click();
        await gr.waitForFunction(() => document.querySelectorAll(".rt-gplan-list > li").length === 2, null, { timeout: boot });
        assert.equal(await text(gr.locator(".rt-gplan-list > li").nth(1).locator("em").first()), w.row);
        await over(gr);
      }

      // Gateway's Recent calls: the same first words, the rest in its title
      const gw = await open("gateway", 980);
      const st = gw.locator("#activity .call-item .st").first();
      await st.waitFor();
      if (w.short) assert.equal(await text(st), "429 " + w.short);
      const title = await st.getAttribute("title");
      if (w.off) assert.ok(title.includes(w.off), title);
      assert.deepEqual(errors, []);
    });
  }
}

// where the row of the one held has no meter, the words name what it has:
// its usage cap's pill, whose menu turns the pace off (window-pace's test)
const pills = {
  en: ["To use it now, turn off Keep pace: Providers → the account's “Caps by window”", "To use it now, turn off Keep pace: Providers → the account's “Cap 80%”", "meter"],
  zh: ["要现在就用，请关掉「按配速」：供应商 → 该账号的「按窗口设上限」", "要现在就用，请关掉「按配速」：供应商 → 该账号的「上限 80%」", "用量条"],
};
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(pills)) {
    test(`${engine} ${lang}: with no meter on its row, the words name its usage cap instead`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const [byWindow, cap80, bar] = pills[lang];
      const said = async (opts) => {
        const page = await (await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", serve(lang, opts));
        await page.goto("http://magpie.test/?view=gateway");
        await page.waitForFunction("providers?.providers?.length > 0", null, { timeout: boot });
        const st = page.locator("#activity .call-item .st").first();
        await st.waitFor();
        // Routing reads the usage as it opens; here it is asked for
        await page.evaluate("loadQuotas()");
        return page.evaluate((h) => capHeldSaid(h, h.who).long, opts.who || held);
      };
      const cards = [card(held.who, 70), card(spare.who, 20), keyCard];
      for (const [what, opts, want] of [
        ["a key whose meter is there", { who: key }, bar],
        ["an account whose neighbours can't be read", { cards: [cards[0], unread(cards[1]), unread(keyCard)] }, bar],
        ["a key with Usage switched off", { who: key, featuresOff: ["usage"] }, byWindow],
        ["a key that can't be read", { who: key, cards: [cards[0], unread(keyCard)] }, byWindow],
        ["a provider's only key", { who: { ...key, id: "relay", kind: "provider" }, featuresOff: ["usage"] }, byWindow],
        ["an account that can't be read", { cards: [unread(cards[0]), cards[1]] }, byWindow],
        ["and capped at 80%", { cards: [unread(cards[0]), cards[1]], codexOwn: { accountCaps: { [held.who]: 80 } } }, cap80],
      ]) {
        const long = await said(opts);
        assert.ok(long.includes(want), `${what}: ${long}`);
        assert.equal(long.includes(bar), want === bar, `${what}: ${long}`);
      }
    });
  }
}
