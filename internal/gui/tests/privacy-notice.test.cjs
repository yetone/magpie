// Run with Node's test runner and Playwright on the module path; see README.md.
// What magpie sends, told once (coldin04, Lovislexus and niyezaimenglima on
// X): when /api/state says privacyNotice, the window shows a quiet card in
// its corner, under any dialog, with Settings › Privacy's two switches.
// Count me as a user and Share the agents, providers, models and plugins I
// use save noStats and noUsageStats through settings/privacy-notice, the
// second gone while the first is off, as on Privacy; Got it saves seen and
// takes the card away; Privacy settings does too and opens Privacy at
// Count me as a user. Without the field, and in the panel, there is no
// card. Whole in sight, its buttons not covered (the phone layout's tab
// bar), with no sideways scroll. Every language, Chromium and WebKit, 1100
// and 420px wide. No backend: the API is faked; MAGPIE_ASSETS selects
// older assets to see it fail, `BROWSER`, `LANGS` and `WIDTHS` narrow a run.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));

function serve(lang, srv) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") {
      const s = { agents: [], profiles: [], settings: { ...srv.settings } };
      if (srv.notice && !srv.settings.privacyNoticeSeen) s.privacyNotice = true;
      return json(s);
    }
    if (url.pathname === "/api/settings/privacy-notice") {
      const b = req.postDataJSON();
      srv.posts.push(b);
      for (const k of ["noStats", "noUsageStats"]) if (k in b) srv.settings[k] = b[k];
      if (b.seen) srv.settings.privacyNoticeSeen = true;
      const { noStats = false, noUsageStats = false, privacyNoticeSeen = false } = srv.settings;
      return json({ noStats, noUsageStats, privacyNoticeSeen });
    }
    if (url.pathname === "/api/settings") return json(srv.settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const WORDS = {
  en: { head: "What magpie sends", count: "Count me as a user", share: "Share the agents, providers, models and plugins I use", on: "On", off: "Off", ok: "Got it", more: "Privacy settings", never: "Your conversations, keys and accounts are never sent." },
  zh: { head: "magpie 会发送什么", count: "计入用户数", share: "分享我用的 agent、provider、模型和插件", on: "开启", off: "关闭", ok: "知道了", more: "隐私设置", never: "你的对话、密钥和账号从不发送。" },
  "zh-TW": { head: "magpie 會傳送什麼", count: "計入使用者數", share: "分享我用的 agent、provider、模型和外掛", on: "開啟", off: "關閉", ok: "知道了", more: "隱私設定", never: "你的對話、金鑰和帳號從不傳送。" },
  ja: { head: "magpie が送信するもの", count: "ユーザー数に含める", share: "使っているエージェント、プロバイダー、モデル、プラグインを共有", on: "オン", off: "オフ", ok: "了解", more: "プライバシー設定", never: "会話、キー、アカウントは送信しません。" },
  ko: { head: "magpie가 보내는 것", count: "사용자 수에 포함", share: "사용하는 에이전트, provider, 모델, 플러그인 공유", on: "켬", off: "끔", ok: "확인", more: "개인정보 보호 설정", never: "대화, 키, 계정은 절대 보내지 않아요." },
  de: { head: "Was magpie sendet", count: "Mich als Nutzer zählen", share: "Meine Agents, Anbieter, Modelle und Plugins teilen", on: "An", off: "Aus", ok: "Verstanden", more: "Datenschutz-Einstellungen", never: "Ihre Unterhaltungen, Schlüssel und Konten werden nie gesendet." },
};
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,ko,de").split(",");
const WIDTHS = (process.env.WIDTHS || "1100,420").split(",").map(Number);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    const w = WORDS[lang];
    test(`${engine} ${lang}: what magpie sends is told once, with its two switches`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const errors = [];
      const open = async (width, srv, query = "", motion = "reduce") => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: motion })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, srv));
        await page.goto("http://magpie.test/" + query);
        return page;
      };
      // the window's first read done: load() ends by asking for the card
      // when the state says so (app.js), so with no field there is none to
      // wait for; one asked for (the panel's) has run once its import has
      const settled = async (page) => {
        await page.waitForFunction(() => typeof load === "function" && load.at > 0);
        return page.evaluate(() => state.privacyNotice ? import("./pnote.js").then(() => "asked") : "not asked");
      };
      const fresh = () => ({ notice: true, settings: { theme: "light", lang, currency: "usd" }, posts: [] });

      for (const width of WIDTHS) {
        const at = `${width}px`;
        const srv = fresh();
        const page = await open(width, srv);
        const card = page.locator(".pnote");
        await card.waitFor();
        await page.waitForFunction(() => getComputedStyle(document.querySelector(".pnote")).opacity === "1");
        assert.equal(await card.locator("h3").textContent(), w.head, at);
        assert.ok((await card.textContent()).includes(w.never), `${at}: it says what is never sent`);
        const row = (name) => card.locator(".pn-row", { has: page.locator(".pn-name", { hasText: new RegExp("^" + name + "$") }) });
        const picked = (name) => row(name).locator(".opt.on").textContent();
        assert.equal(await picked(w.count), w.on, at);
        assert.equal(await picked(w.share), w.on, at);

        // whole in sight, nothing over its buttons, no sideways scroll
        const sight = () => page.evaluate(() => {
          const c = document.querySelector(".pnote"), r = c.getBoundingClientRect();
          const hit = (b) => { const q = b.getBoundingClientRect(); const e = document.elementFromPoint(q.x + q.width / 2, q.y + q.height / 2); return !!e && b.contains(e); };
          return { in: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight,
            buttons: [...c.querySelectorAll("button")].every(hit), wide: document.documentElement.scrollWidth > innerWidth };
        });
        assert.deepEqual(await sight(), { in: true, buttons: true, wide: false }, at);

        // the second switch: noUsageStats alone
        await row(w.share).getByRole("button", { name: w.off, exact: true }).click();
        await page.waitForFunction(() => document.querySelectorAll(".pnote .pn-row").length === 2);
        assert.deepEqual(srv.posts.at(-1), { noUsageStats: true }, at);
        assert.equal(await picked(w.share), w.off, at);
        assert.equal(srv.settings.noUsageStats, true);
        // the first: noStats, and the second gone while it is off, as on Privacy
        await row(w.count).getByRole("button", { name: w.off, exact: true }).click();
        await page.waitForFunction(() => document.querySelectorAll(".pnote .pn-row").length === 1);
        assert.deepEqual(srv.posts.at(-1), { noStats: true }, at);
        await row(w.count).getByRole("button", { name: w.on, exact: true }).click();
        await page.waitForFunction(() => document.querySelectorAll(".pnote .pn-row").length === 2);
        assert.deepEqual(srv.posts.at(-1), { noStats: false }, at);
        assert.equal(await picked(w.share), w.off, `${at}: what was picked stays`);
        assert.ok(!srv.posts.some((p) => p.seen), `${at}: a switch is not a dismissal`);
        assert.deepEqual(await sight(), { in: true, buttons: true, wide: false }, `${at} after the switches`);

        // Got it: seen, and the card goes
        await card.getByRole("button", { name: w.ok, exact: true }).click();
        await card.waitFor({ state: "detached" });
        assert.deepEqual(srv.posts.at(-1), { seen: true }, at);
        // the next start: no card
        const again = await open(width, srv);
        assert.equal(await settled(again), "not asked", at);
        assert.equal(await again.locator(".pnote").count(), 0, `${at}: shown again after Got it`);
        await again.context().close();
        await page.context().close();
      }

      // Privacy settings: dismissed too, and Privacy open at Count me as a user
      {
        const srv = fresh();
        const page = await open(WIDTHS[0], srv);
        await page.locator(".pnote").waitFor();
        // the rows lit, kept: a later read of the page may draw them again
        await page.evaluate(() => {
          window.lit = [];
          new MutationObserver((ms) => { for (const m of ms) if (m.target.matches?.("#setPage-privacy .row.flash")) window.lit.push(m.target.querySelector(".name")?.textContent); })
            .observe(document.body, { subtree: true, attributes: true, attributeFilter: ["class"] });
        });
        await page.locator(".pnote").getByRole("button", { name: w.more, exact: true }).click();
        await page.locator(".pnote").waitFor({ state: "detached" });
        assert.deepEqual(srv.posts.at(-1), { seen: true });
        await page.waitForFunction(() => window.lit.length > 0);
        assert.deepEqual(await page.evaluate(() => [...new Set(window.lit)]), [w.count]);
        assert.ok(await page.locator("#setPage-privacy").isVisible(), "Privacy is the page shown");
        await page.context().close();
      }

      // with motion: it comes in with the strong ease-out, from near its size
      {
        const page = await open(WIDTHS[0], fresh(), "", "no-preference");
        const card = page.locator(".pnote");
        await card.waitFor();
        const css = await card.evaluate((c) => ({ ease: getComputedStyle(c).transitionTimingFunction, dur: getComputedStyle(c).transitionDuration }));
        assert.match(css.ease, /cubic-bezier\(0\.23, 1, 0\.32, 1\)/);
        assert.ok(css.dur.split(",").every((d) => parseFloat(d) * (d.includes("ms") ? 1 : 1000) < 300), css.dur);
        await page.context().close();
      }

      // no field, no card; and the panel never has one
      for (const [srv, query, what, asked] of [[{ ...fresh(), notice: false }, "", "without privacyNotice", "not asked"], [fresh(), "?mode=panel", "in the panel", "asked"]]) {
        const page = await open(WIDTHS.at(-1), srv, query);
        assert.equal(await settled(page), asked, what);
        assert.equal(await page.locator(".pnote").count(), 0, what);
        assert.equal(srv.posts.length, 0, what);
        await page.context().close();
      }
      assert.deepEqual(errors, []);
    });
  }
}
