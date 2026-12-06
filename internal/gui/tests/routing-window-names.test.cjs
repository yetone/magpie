// Run with Node's test runner and Playwright on the module path; see README.md.
// Yi_timeL on X, after v0.1.5816: "可以正常显示了，还需要修复一下文本显示不统一的
// 问题". An In order group of two Remote magpie providers: the Claude
// members, which routing weighed, said "7d 已用 45% · 20 小时后重置", and the
// ChatGPT ones, drawn from the card their computer read (remoteWinsOf),
// "7 天 已用 34% · 4 天后重置". Every row of a group names a window by one
// short name, the 5 hours, the week and a model's own week alike ("7d ·
// Opus"), with the whole name on hover. In every language, at a window's
// width and at 420px, in both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const remote = (id, name, model, fixed, more) => ({ id, provider: id, name, preset: "remote-magpie", icon: "magpie", kind: "provider", model, fixed, known: false, routing: "order", ...more });
const weighed = (used, usedWindow) => ({ known: true, used, usedWindow, renews: [iso(now + 20 * 3600e3 + 120e3)] });
// the reporter's group, and a model's own week on both paths, and a 5
// hours one
const accts = [
  remote("claude", "Claude", "claude/claude-sonnet-5-5", "medium", weighed(45, "7 days")),
  remote("chatgpt", "ChatGPT", "codex/gpt-6.2-sol", "medium"),
  remote("claude", "Claude", "claude/claude-opus-5-5", "high", weighed(30, "7 days · Opus")),
  remote("chatgpt", "ChatGPT", "codex/gpt-6.2-astra", "high"),
  remote("den", "Den", "claude/claude-sonnet-5-5", "low"),
  remote("attic", "Attic", "codex/gpt-6.2-sol", "low"),
];
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "frontend", provider: "group/frontend", done: true, status: 200, ms: 900, tokens: 1500,
  order: accts, tries: [{ id: "claude", model: "claude/claude-sonnet-5-5", start: iso(now - 2000), done: true, ms: 800, status: 200 }],
};
const cards = [
  { provider: "claude/claude", name: "Claude · Claude", kind: "subscription", user: "a@example.com", from: "Claude", windows: [{ name: "7 days", used: 45, resetsAt: iso(now + 20 * 3600e3 + 120e3) }] },
  { provider: "chatgpt/codex", name: "Codex · ChatGPT", kind: "subscription", user: "c@example.com", from: "ChatGPT", windows: [
    { name: "7 days", used: 34, resetsAt: iso(now + 98 * 3600e3) },
    { name: "5 hours", used: 10, resetsAt: iso(now + 130 * 60e3) },
  ] },
  { provider: "den/claude", name: "Claude · Den", kind: "subscription", user: "d@example.com", from: "Den", windows: [
    { name: "7 days · Sonnet", used: 20, resetsAt: iso(now + 73 * 3600e3) },
    { name: "5 hours", used: 50, resetsAt: iso(now + 130 * 60e3) },
  ] },
  { provider: "attic/codex", name: "Codex · Attic", kind: "subscription", user: "e@example.com", from: "Attic", windows: [{ name: "5 hours", used: 40, resetsAt: iso(now + 130 * 60e3) }] },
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

// each row: its model code, the short name its line starts with, and in
// en and zh the line as written (a weighed row's start only: its renewal
// is the routing's words)
const rows = [
  { code: "claude/claude-sonnet-5-5:medium", from: "Claude", k: "7d", en: "7d 45% used", zh: "7d 已用 45%" },
  { code: "codex/gpt-6.2-sol:medium", from: "ChatGPT", k: "7d", en: "7d 34% used · resets in 4d", zh: "7d 已用 34% · 4 天后重置", whole: true },
  { code: "claude/claude-opus-5-5:high", from: "Claude", k: "7d · Opus", en: "7d · Opus 30% used", zh: "7d · Opus 已用 30%" },
  { code: "codex/gpt-6.2-astra:high", from: "ChatGPT", k: "7d", en: "7d 34% used · resets in 4d", zh: "7d 已用 34% · 4 天后重置", whole: true },
  { code: "claude/claude-sonnet-5-5:low", from: "Den", k: "7d · Sonnet", en: "7d · Sonnet 20% used · resets in 3d", zh: "7d · Sonnet 已用 20% · 3 天后重置", whole: true },
  { code: "codex/gpt-6.2-sol:low", from: "Attic", k: "5h", en: "5h 40% used · resets in 2h", zh: "5h 已用 40% · 2 小时后重置", whole: true },
];
// what a remote's tooltip keeps, by the window's whole name
const tips = {
  en: { chatgpt: "7 days 34% used · resets in 4d", den: "7 days · Sonnet 20% used · resets in 3d" },
  zh: { chatgpt: "7 天 已用 34% · 4 天后重置", den: "7 天 · Sonnet 已用 20% · 3 天后重置" },
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: every member row of a group names a window the same way`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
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
            const row = (x) => page.locator(".rt-stage li", { has: page.locator("code.mdl", { hasText: x.code }) }).filter({ hasText: x.from }).first();
            // the remotes' windows come with the cards, after the stage is drawn
            await page.waitForFunction(() => {
              const ls = [...document.querySelectorAll(".rt-stage li")].filter((e) => /codex\/|:low/.test(e.querySelector("code.mdl")?.textContent || ""));
              return ls.length === 4 && ls.every((e) => /\d/.test(e.querySelector("em")?.textContent || ""));
            });
            // the whole names, in this language, that no row's line may say
            const whole = await page.evaluate(() => ["5 hours", "7 days", "7 days · Opus", "7 days · Sonnet"].map((n) => winWord(n)));
            for (const x of rows) {
              const said = (await row(x).locator("em").first().textContent()).trim();
              assert.ok(said.startsWith(x.k + " "), `${lang} ${x.code} (${x.from}): ${said}`);
              for (const n of whole) assert.ok(!said.includes(n), `${lang} ${x.code} (${x.from}) says "${n}": ${said}`);
              if (x[lang]) {
                if (x.whole) assert.equal(said, x[lang], `${lang} ${x.code} (${x.from})`);
                else assert.ok(said.startsWith(x[lang]), `${lang} ${x.code} (${x.from}): ${said}`);
              }
            }
            // on hover a remote's windows keep their whole names
            if (tips[lang]) {
              const tip = (x) => row(x).getAttribute("title").then((s) => s.split("\n"));
              assert.ok((await tip(rows[1])).includes(tips[lang].chatgpt), `${lang} chatgpt tooltip: ${await tip(rows[1])}`);
              assert.ok((await tip(rows[4])).includes(tips[lang].den), `${lang} den tooltip: ${await tip(rows[4])}`);
            }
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
