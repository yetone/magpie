// Run with Node's test runner and Playwright on the module path; see README.md.
// The routing behind a Remote magpie (enocxzlw on X: 显示remote magpie后的
// 路由): a request this magpie sent to another magpie says, in its story on
// the Routing page, the member that answered there, and "Routing there"
// unfolds that magpie's own routing of it, read only when opened: its
// group and mode, each member it tried, why one fell over, and the account
// it went with. A read that fails says why, never an empty routing; a
// magpie too old to tell its route has the line and no fold. Opening it
// moves nothing (click-scroll guards picking a request), nothing spills
// out of the panel, no left-border accent. Every language, 980px and
// 420px wide; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const seat = { id: "office", provider: "office", name: "Office", kind: "provider", model: "group/r" };
// newest first: one whose routing there reads, one whose read fails, and
// one from a magpie that names its member alone
const remotes = [{ model: "rc/m", route: 77, key: "a1b2c3d4e5" }, { model: "rc/m", route: 78, key: "a1b2c3d4e5" }, { model: "rb/m" }];
const routes = remotes.map((remote, i) => ({
  id: 100 - i, seq: 100 - i, time: at(i), agent: "codex", model: "office/group/r", provider: "office",
  order: [seat], tries: [{ id: "office", model: "group/r", start: at(i), done: true, status: 200, ms: 900, served: "group/r", remote }],
  done: true, status: 200, ms: 900, tokens: 1200, served: "group/r",
}));
const there = {
  id: 77, model: "rc/m", group: "group/r", group_name: "R", routing: "order", done: true, status: 200,
  tries: [
    { model: "ra/m", name: "RA", kind: "provider", status: 429, fail: "rate", done: true },
    { model: "rk/m", name: "RK", kind: "key", who: "carol@example.com", status: 200, done: true },
  ],
};

function serve(lang, asked) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/gateway/remote-route") {
      const q = Object.fromEntries(url.searchParams);
      asked.push(q);
      if (q.route === "77") return json({ route: there });
      return json({ error: "couldn't reach the remote magpie office.local:3425: dial tcp: connection refused" });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: { line: "Office answered it with rc/m", older: "Office answered it with rb/m", fold: "Routing there", group: "Routing group R · In order", ok: "answered this request", err: /Couldn't reach that computer's magpie/ },
  zh: { line: "Office 用 rc/m 回答了", older: "Office 用 rb/m 回答了", fold: "那边的路由", group: "路由组 R · ", ok: "回答了这个请求", err: /连不上那台电脑的 magpie/ },
  "zh-TW": { line: "Office 用 rc/m 回答了", older: "Office 用 rb/m 回答了", fold: "那邊的路由", group: "路由組 R · ", ok: "回答了這個請求", err: /連不上那臺電腦的 magpie/ },
  ja: { fold: null }, de: { fold: null }, ko: { fold: null },
};
const keys = ["{name} routed it", "{name} answered it with {model}", "{name} last tried {model}", "Routing there", "Routing group {name}",
  "answering…", "answered this request", "Nothing was tried there", "That magpie no longer has this request's routing, or is too old to tell it",
  "The gateway key this request went with is no longer in this provider", "Couldn't read the routing there: {error}"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",")) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}px: the routing behind a Remote magpie`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, asked));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-remote-there.png`), fullPage: true });
          }
          await browser.close();
        });
        await page.goto("http://magpie.test/?view=routing");
        // a browser started cold draws the days late
        await page.locator(".rt-day").nth(1).waitFor({ state: "visible", timeout: 15000 });
        await page.locator(".rt-day").nth(1).click();
        await page.locator(".rt-req").nth(routes.length - 1).waitFor();

        // every string the line and the fold say has this language's words
        if (lang !== "en") {
          const missing = await page.evaluate(([l, keys]) => keys.filter((k) => !I18N[l]?.[k] || I18N[l][k] === k), [lang, keys]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        const w = want[lang];

        // the request whose routing there reads: a line, folded, nothing read
        const row = page.locator(".rt-req").nth(0);
        await row.click();
        const line = page.locator(".rt-steps li.there");
        await line.waitFor();
        assert.equal(await line.count(), 1);
        if (w.line) assert.ok((await line.textContent()).startsWith(w.line), await line.textContent());
        else assert.match(await line.textContent(), /Office.*rc\/m/);
        const fold = line.locator("button.link");
        if (w.fold) assert.equal(await fold.textContent(), w.fold);
        assert.equal(await fold.getAttribute("aria-expanded"), "false");
        assert.equal(await line.locator(".rt-there").isVisible(), false);
        assert.deepEqual(asked, [], "nothing is read before it is opened");

        // opened: read once, with the try's key and route, and drawn
        const top = await fold.evaluate((e) => e.getBoundingClientRect().top);
        await fold.click();
        const lines = line.locator(".rt-there > li");
        await page.waitForFunction(() => document.querySelectorAll(".rt-steps li.there .rt-there > li").length === 3);
        assert.equal(Math.round(await fold.evaluate((e) => e.getBoundingClientRect().top)), Math.round(top), "opening it moved the page");
        assert.equal(await fold.getAttribute("aria-expanded"), "true");
        assert.equal(asked.length, 1);
        assert.equal(asked[0].provider, "office");
        assert.equal(asked[0].key, "a1b2c3d4e5");
        assert.equal(asked[0].route, "77");
        assert.equal(asked[0].at, String(new Date(routes[0].time).getTime()));
        const said = await lines.allTextContents();
        if (w.group) assert.ok(said[0].startsWith(w.group), said[0]);
        assert.match(said[1], /^ra\/m · 429 · /);
        assert.ok(said[2].startsWith("rk/m (carol@example.com) · "), said[2]);
        if (w.ok) assert.ok(said[2].endsWith(w.ok), said[2]);
        assert.deepEqual(await lines.evaluateAll((ls) => ls.map((l) => l.className)), ["aside", "bad", "ok"]);

        // inside the panel, wrapped not cut, no left-border accent
        const look = await line.evaluate((li) => {
          const box = li.closest(".rt-steps").getBoundingClientRect();
          const out = [...li.querySelectorAll("*")].filter((e) => { const b = e.getBoundingClientRect(); return b.width && (b.left < box.left - 0.5 || b.right > box.right + 0.5); }).map((e) => e.outerHTML.slice(0, 80));
          const cut = [...li.querySelectorAll(".rt-there > li")].filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent);
          const border = [li, ...li.querySelectorAll("*")].map((e) => getComputedStyle(e).borderLeftWidth).filter((b) => parseFloat(b) > 1);
          return { out, cut, border, doc: document.documentElement.scrollWidth <= innerWidth };
        });
        assert.deepEqual(look, { out: [], cut: [], border: [], doc: true });
        if (process.env.ARTIFACT_DIR) await line.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-remote-there-open.png`) });

        // folded again and opened: what was read stays, nothing read again
        await fold.click();
        assert.equal(await line.locator(".rt-there").isVisible(), false);
        await fold.click();
        assert.equal(await lines.count(), 3);
        assert.equal(asked.length, 1);

        // a read that fails says why, and opening it again reads again
        await page.locator(".rt-req").nth(1).click();
        await page.waitForFunction(() => document.querySelectorAll(".rt-steps li.there").length === 1 && !document.querySelector(".rt-steps li.there .rt-there > li"));
        const bad = page.locator(".rt-steps li.there");
        await bad.locator("button.link").click();
        await page.waitForFunction(() => document.querySelector(".rt-steps li.there .rt-there > li.bad"));
        const why = await bad.locator(".rt-there > li").allTextContents();
        assert.equal(why.length, 1);
        if (w.err) assert.match(why[0], w.err);
        assert.equal(asked.length, 2);
        await bad.locator("button.link").click();
        await bad.locator("button.link").click();
        await page.waitForFunction(() => document.querySelector(".rt-steps li.there .rt-there > li.bad"));
        assert.equal(asked.length, 3, "a failed read is read again");

        // a magpie before route ids: the member it named, no fold
        await page.locator(".rt-req").nth(2).click();
        await page.waitForFunction(() => document.querySelectorAll(".rt-steps li.there").length === 1 && !document.querySelector(".rt-steps li.there button"));
        const older = page.locator(".rt-steps li.there");
        if (w.older) assert.equal(await older.textContent(), w.older);
        assert.equal(await older.locator("button").count(), 0);
        assert.equal(asked.length, 3);
        assert.deepEqual(errors, []);
      });
    }
  }
}
