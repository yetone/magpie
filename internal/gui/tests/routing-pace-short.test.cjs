// Run with Node's test runner and Playwright on the module path; see README.md.
// Use before expiry (pace): when an account's five hours, beside its
// week, decide its pace, the Routing page's story says so, with what the
// five hours have left and when they reset (xianhongtao on Discord). An
// account whose week decides is told as before. In every language, wide
// and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const ahead = (hours) => new Date(now.getTime() + hours * 36e5).toISOString();
const base = { provider: "codex", name: "Codex", kind: "account", agent: "codex", model: "gpt-5.6-sol", known: true };
// A: its week 30% used, 100 hours to go; its five hours 60% used,
// renewing in 2 hours: 40 / 7 / 2 ≈ 2.9 an hour, under the week's
const a = (fields) => ({ ...base, id: "codex#a", who: "a@example.com", routing: "pace", used: 60, renews: [ahead(2), ahead(100)], ...fields });
const b = () => ({ ...base, id: "codex#b", who: "b@example.com", routing: "pace", used: 50, renews: [ahead(100)], pace: 0.5, due: ahead(100) });
const route = (id, order) => ({
  id, seq: id, time: ago(1), agent: "codex", model: "gpt-5.6-sol", provider: "codex", done: true, status: 200, ms: 900, tokens: 1200,
  order, tries: [{ id: order[0].id, model: "gpt-5.6-sol", start: ago(1), done: true, status: 200, ms: 900 }],
});
const routes = [
  route(2, [a({ pace: 40 / 7 / 2, due: ahead(2), dueBy: "short", dueLeft: 40 }), b()]),
  route(1, [b(), a({ pace: 0.4, due: ahead(2), dueBy: "short", dueLeft: 2.8 })]),
];

function serve(lang) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 4, totals: { requests: routes.length }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// short: the five hours' own 40% left, resetting in 2 hours; week: the
// reason an account whose week decides is told by
const words = {
  en: { short: /its short window counted — 40\s?% of that window left, resets in/, week: /per hour until reset/ },
  zh: { short: /已算上短窗口），该窗口剩余 40\s?%/, week: /÷ 距重置小时数最高/ },
  "zh-TW": { short: /已算上短窗口），該窗口剩餘 40\s?%/, week: /÷ 距重置小時數最高/ },
  ja: { short: /短い枠も含めて.*その枠の残り 40\s?%/, week: /リセットまでの 1 時間あたりの残り利用枠/ },
  de: { short: /sein kurzes Fenster mitgerechnet – 40\s?% dieses Fensters übrig/, week: /Restkontingent pro Stunde bis zum Zurücksetzen/ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: five hours that decide the pace are told with what they have left`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 1200 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-req").nth(routes.length - 1).waitFor();
        const w = words[lang];
        const why = () => page.locator(".rt-steps li.why").first().textContent();
        const open = async (n, who, want) => {
          await page.locator(".rt-req").nth(n).click();
          await page.waitForFunction(([who, src]) => {
            const li = document.querySelector(".rt-steps li.why");
            return li && li.textContent.includes(who) && new RegExp(src).test(li.textContent);
          }, [who, want.source]);
        };
        await open(0, "a@example.com", w.short);
        assert.doesNotMatch(await why(), w.week);
        // the week decides: as before
        await open(1, "b@example.com", w.week);
        assert.doesNotMatch(await why(), w.short);
        const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
