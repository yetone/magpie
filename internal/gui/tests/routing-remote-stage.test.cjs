// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X: "路由页面gpt模型没有正确显示额度用量和重置时间，只显示一个Key，
// 而claude是正常的". An In order group of two Remote magpie providers, named
// Claude and ChatGPT: routing weighed the Claude members by the week their
// computer read, and each ChatGPT member said "one key". A member of
// another computer's magpie that routing didn't weigh now says what the
// Usage page read from there, the card of the provider its model goes to
// (codex/… Codex's, kimi/… Kimi's plan, never another's), or why it
// couldn't be read; all of its windows are in the row's tooltip, by their
// whole names, the line by the short one every row says (Yi_timeL again:
// "7 天" beside "7d"). In every
// language, at a window's width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const remote = (id, name, model, fixed, more) => ({ id, provider: id, name, preset: "remote-magpie", icon: "magpie", kind: "provider", model, fixed, known: false, routing: "order", ...more });
const week = { known: true, used: 43, usedWindow: "7 days", renews: [iso(now + 22 * 3600e3 + 120e3)] };
// the reporter's group, row for row, and two more: a Kimi plan on a
// third computer, and a ChatGPT on one whose key may not read its cards
const accts = [
  remote("claude", "Claude", "claude/claude-sonnet-5-5", "medium", week),
  remote("chatgpt", "ChatGPT", "codex/gpt-6.2-sol", "medium"),
  remote("claude", "Claude", "claude/claude-opus-5-5", "high", week),
  remote("chatgpt", "ChatGPT", "codex/gpt-6.2-astra", "high"),
  remote("den", "Den", "kimi/kimi-k3", ""),
  remote("attic", "Attic", "codex/gpt-6.2-sol", ""),
];
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "frontend", provider: "group/frontend", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: "claude", model: "claude/claude-sonnet-5-5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const held = "this key may not read the remote's allowances";
const cards = [
  { provider: "claude/claude", name: "Claude · Claude", kind: "subscription", user: "a@example.com", from: "Claude", windows: [{ name: "7 days", used: 43, resetsAt: iso(now + 22 * 3600e3 + 120e3) }] },
  { provider: "chatgpt", name: "ChatGPT", icon: "magpie", kind: "subscription", from: "ChatGPT", windows: [] },
  { provider: "chatgpt/codex", name: "Codex · ChatGPT", kind: "subscription", user: "c@example.com", from: "ChatGPT", windows: [
    { name: "5 hours", used: 40, resetsAt: iso(now + 130 * 60e3) },
    { name: "7 days", used: 12, resetsAt: iso(now + 73 * 3600e3) },
  ] },
  { provider: "den/kimi", name: "Kimi · Den", kind: "plan", from: "Den", windows: [{ name: "7 days", used: 12, resetsAt: iso(now + 73 * 3600e3) }] },
  // Den's Codex is not its Kimi's
  { provider: "den/codex", name: "Codex · Den", kind: "subscription", user: "d@example.com", from: "Den", windows: [{ name: "5 hours", used: 77 }] },
  { provider: "attic", name: "Attic", icon: "magpie", kind: "subscription", from: "Attic", windows: [], error: held },
];

function serve(lang) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light", quotaLeft: false } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/usage/quotas") return json(cards);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { lines: ["5h 40% used · resets in 2h", "7d 12% used · resets in 3d"], wins: ["5 hours 40% used · resets in 2h", "7 days 12% used · resets in 3d"], unknown: "Allowance unavailable — hover for why", key: "one key" },
  zh: { lines: ["5h 已用 40% · 2 小时后重置", "7d 已用 12% · 3 天后重置"], wins: ["5 小时 已用 40% · 2 小时后重置", "7 天 已用 12% · 3 天后重置"], unknown: "暂时无法获取额度 — 悬停查看原因", key: "一个 Key" },
  "zh-TW": { lines: ["5h 已用 40% · 2 小時後重置", "7d 已用 12% · 3 天後重置"], wins: ["5 小時 已用 40% · 2 小時後重置", "7 天 已用 12% · 3 天後重置"], unknown: "暫時無法取得額度 — 懸停查看原因", key: "一個 Key" },
  ja: { lines: ["5h 使用済み 40% · 2 時間後にリセット", "7d 使用済み 12% · 3 日後にリセット"], wins: ["5 時間 使用済み 40% · 2 時間後にリセット", "7 日 使用済み 12% · 3 日後にリセット"], unknown: "利用枠を取得できません — ホバーで理由を表示", key: "キー 1 つ" },
  de: { lines: ["5h 40% verbraucht · Reset in 2 Std.", "7d 12% verbraucht · Reset in 3 T."], wins: ["5 Stunden 40% verbraucht · Reset in 2 Std.", "7 Tage 12% verbraucht · Reset in 3 T."], unknown: "Kontingent nicht verfügbar — für den Grund darüberfahren", key: "ein Schlüssel" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Remote magpie member routing didn't weigh says its card, not "one key"`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(words)) {
      for (const width of [1100, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [];
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang));
            await page.goto("http://magpie.test/?view=routing");
            const w = words[lang];
            const row = (code) => page.locator(".rt-stage li", { has: page.locator("code.mdl", { hasText: code }) }).first();
            const st = (code) => row(code).locator("em").first();
            // the windows come with the cards, after the stage is drawn
            await page.waitForFunction((want) => [...document.querySelectorAll(".rt-stage li")].some((e) => e.textContent.includes("codex/gpt-6.2-sol:medium") && e.textContent.includes(want)), w.lines[0]);
            for (const code of ["codex/gpt-6.2-sol:medium", "codex/gpt-6.2-astra:high"]) {
              const said = (await st(code).textContent()).trim();
              assert.ok(said.startsWith(w.lines[0]), `${code}: ${said}`);
              assert.ok(!said.includes(w.key), `${code} still says one key: ${said}`);
              const tip = (await row(code).getAttribute("title")).split("\n");
              for (const x of w.wins) assert.ok(tip.includes(x), `${code} tooltip: ${tip}`);
            }
            // the weighed Claude members keep their own week
            for (const code of ["claude/claude-sonnet-5-5:medium", "claude/claude-opus-5-5:high"]) {
              assert.ok((await st(code).textContent()).includes("43"), code + ": " + (await st(code).textContent()));
            }
            // a Kimi plan's member says the plan's window, not the Codex beside it
            const den = (await st("kimi/kimi-k3").textContent()).trim();
            assert.ok(den.startsWith(w.lines[1]), "den: " + den);
            assert.ok(!(await row("kimi/kimi-k3").getAttribute("title")).includes("77"), "den shows its Codex");
            // a remote whose cards couldn't be read says so, why on hover
            const attic = row("codex/gpt-6.2-sol").filter({ hasText: "Attic" });
            assert.equal((await attic.locator("em").first().textContent()).trim(), w.unknown);
            assert.ok((await attic.getAttribute("title")).split("\n").includes(held));
            const over = await page.evaluate(() => document.documentElement.scrollWidth - innerWidth);
            assert.ok(over <= 1, `${lang} at ${width}: ${over}px past`);
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}
