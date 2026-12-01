// Run with Node's test runner and Playwright on the module path; see README.md.
// billprestigio on X: after magpie moved Claude Code to another account,
// an open session stopped with "This session belongs to another account"
// (Claude Code 2.1.32x records the account a session began on). Claude's
// accounts note said "Sessions already running keep theirs until
// restarted", which Claude Code's don't: it takes the new sign-in up as it
// runs. Wherever magpie moves Claude Code's sign-in (not routed, or routed
// with only its sign-in switched) its note says a session begun on another
// account may ask, and that Copy to … and continue keeps the conversation.
// Routed through the gateway, the sign-in stays and the note doesn't say
// it; Codex's note is as it was. In English, Chinese (both), Japanese and
// German, Chromium and WebKit, at 1100 and 420 wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const sub = (id, name, agentName, plan, { routing = "", switchOnly = false } = {}) => ({
  id, name, icon: `${id}-color`, chat: "", responses: "", anthropic: "", catalog: "", routing, switchOnly,
  models: [{ id: "m", name: "M", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: id, agentName, user: "work@example.com", plan,
    logins: [{ user: "work@example.com", plan, active: true, on: true }, { user: "spare@example.com", plan, on: true }],
  },
});

function serve(lang, list) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const first = "{agent} signs in to the first. Tick more and magpie moves on to the next when the one before it is out of quota.";
const asks = "A session begun on another account may ask first; Copy to … and continue keeps the conversation.";
const keeps = "{agent} signs in to the first. Tick more and magpie moves on to the next when the one before it is out of quota. Sessions already running keep theirs until restarted.";
const words = {
  en: { asks: /A session begun on another account may ask first; Copy to … and continue keeps the conversation\./, keeps: /Sessions already running keep theirs until restarted\./ },
  zh: { asks: /在其他账号上开始的会话继续前可能会先询问，选「Copy to … and continue」会带着完整对话继续。/, keeps: /已在运行的会话保持原账号，重启后切换。/ },
  "zh-TW": { asks: /在其他帳號上開始的會話繼續前可能會先詢問，選「Copy to … and continue」會帶著完整對話繼續。/, keeps: /已在執行的會話保持原帳號，重啟後切換。/ },
  ja: { asks: /別のアカウントで始めたセッションは続ける前に確認されることがあり、「Copy to … and continue」で会話をそのまま引き継げます。/, keeps: /実行中のセッションは再起動するまで元のアカウントのままです。/ },
  de: { asks: /Eine mit einem anderen Konto begonnene Sitzung fragt eventuell vor dem Weitermachen nach; „Copy to … and continue“ übernimmt das Gespräch\./, keeps: /Laufende Sitzungen behalten ihres bis zum Neustart\./ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of Object.keys(words)) {
      const w = words[lang];
      const launch = async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        return async (list, name) => {
          const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, list));
          await page.goto("http://magpie.test/?view=providers");
          // the first draw waits on the page's first reads: a load's room, not a click's (#4470)
          const row = page.locator(".row.provider", { hasText: name }).first();
          await row.waitFor({ timeout: 60000 });
          await row.click();
          await page.locator(".editor .acc").first().waitFor();
          return { page, errors, note: await page.locator(".editor").textContent() };
        };
      };

      test(`${engine} ${width} ${lang}: where magpie moves Claude Code's sign-in, its note says an open session may ask`, async (t) => {
        const open = await launch(t);
        for (const how of [{}, { switchOnly: true }, { routing: "order", switchOnly: true }]) {
          const { page, errors, note } = await open([sub("claude", "Claude", "Claude Code", "MAX", how)], "Claude");
          assert.match(note, w.asks, JSON.stringify(how));
          assert.doesNotMatch(note, w.keeps, `Claude Code's running sessions take the new sign-in up (${JSON.stringify(how)})`);
          if (lang === "en") {
            const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l][k]).map((k) => `${l}: ${k}`)), [first, asks, keeps]);
            assert.deepEqual(missing, [], "every string has its translations");
          }
          assert.deepEqual(errors, []);
        }
      });

      test(`${engine} ${width} ${lang}: routed, Claude Code keeps its sign-in and nothing is said; Codex's running sessions keep theirs`, async (t) => {
        const open = await launch(t);
        const routed = await open([sub("claude", "Claude", "Claude Code", "MAX", { routing: "order" })], "Claude");
        assert.doesNotMatch(routed.note, w.asks);
        const codex = await open([sub("codex", "Codex", "Codex", "PLUS")], "Codex");
        assert.match(codex.note, w.keeps);
        assert.doesNotMatch(codex.note, w.asks);
        assert.deepEqual([...routed.errors, ...codex.errors], []);
      });
    }
  }
}
