// Run with Node's test runner and Playwright on the module path; see README.md.
// zwm_vincent on X: a ChatGPT account with Use credits on and a 99% cap on
// its five hours, at 98%, had every request refused 429 "every account at
// its usage cap", and nothing said which window, which cap, that its
// credits are never reached under that cap, or where the cap is changed.
// magpie's own 429 at a cap the user set says the window, its use and the
// cap first, in the Routing page's row and the Gateway page's Recent calls,
// so a cut row keeps them; the request's story says who, the credits and
// where to change the cap, in the page's language. The account's Use
// credits line on its Providers card says the cap holds it first. English, Chinese, Japanese and
// German, Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const later = new Date(now.getTime() + 3 * 3600e3).toISOString();
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = (i) => new Date(now.getTime() - (i + 1) * 60e3).toISOString();
const error = "every account at its usage cap";
// as the gateway records it: the one account held, at 98% of its five
// hours' own 99% cap, its next turn past it, set to spend its credits
const hold = (own) => ({ id: "codex", provider: "codex", name: "Codex", kind: "account", who: "me@example.com", model: "gpt-5.5",
  unlisted: true, capped: 99, used: 98, capBack: later, capTurn: 11, capAhead: 1, capWindow: "5 hours", capOwn: own, capSpends: "credits" });
const routes = [true, false].map((own, i) => ({ id: 10 - i, seq: 10 - i, time: at(i), agent: "codex", model: "gpt-5.5", provider: "codex",
  order: [], tries: [], done: true, status: 429, ms: 3, error, capHeld: hold(own) }));
const calls = [{ id: 1, time: at(0), agent: "codex", model: "gpt-5.5", from: "codex", to: "codex", status: 429, ms: 3, error, capHeld: hold(true) }];
const quotas = [{ provider: "codex", name: "Codex", icon: "codex-color", user: "me@example.com", plan: "Team", lastServedAt: now.toISOString(),
  windows: [{ name: "5 hours", used: 98, resetsAt: later, capped: true, capId: "5 hours" }, { name: "7 days", used: 69, resetsAt: later, capped: true, capId: "7 days" }] }];
const codex = { id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-5.5", name: "", on: true }], agents: [], fallback: [], headers: {}, keyList: [], proxy: "",
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "TEAM", logins: [{ user: "me@example.com", plan: "TEAM", active: true, on: true }] },
  // its caps set by window (按窗口设上限): the five hours' own 99%
  accountCaps: {}, accountWindowCaps: { "me@example.com": { "5 hours": 99 } } };

function serve(lang) {
  const settings = { theme: "light", lang, tray: "panel", currency: "usd", codexNoCredits: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/login/usage") return json(url.searchParams.get("agent") === "codex" ? { "me@example.com": { provider: "codex", windows: quotas[0].windows } } : {});
    if (url.pathname === "/api/providers") return json({ providers: [codex], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls, groups: [] } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const want = {
  en: {
    short: "5 hours at 98%, its next turn would pass the 99% cap you set",
    who: "is held: 5 hours at 98%, its next turn would pass the 99% cap you set.",
    credits: "Its credits are spent only past 100%, so this cap holds it before any are used.",
    meter: "To use it now, raise or lift the cap: Providers → the account → click its “5 hours” meter",
    pill: "To use it now, raise or lift the cap: Providers → the account's “Cap 99%”",
    say: "Use credits: only past 100%, so the cap you set holds it first",
  },
  zh: {
    short: "5 小时已用 98%，下一轮会超过你设的上限 99%",
    who: "已暂停使用：5 小时已用 98%，下一轮会超过你设的上限 99%。",
    credits: "额度用完后才会消耗积分；此上限先生效，不会消耗积分。",
    meter: "要现在就用，请调高或取消上限：供应商 → 该账号 → 点击它的「5 小时」用量条",
    pill: "要现在就用，请调高或取消上限：供应商 → 该账号的「上限 99%」",
    say: "使用积分： 额度用完后才会消耗，你设的上限先生效",
  },
  "zh-TW": {
    short: "5 小時已用 98%，下一輪會超過你設的上限 99%",
    who: "已暫停使用：5 小時已用 98%，下一輪會超過你設的上限 99%。",
    credits: "額度用完後才會消耗積分；此上限先生效，不會消耗積分。",
    meter: "要現在就用，請調高或取消上限：供應商 → 該帳號 → 點擊它的「5 小時」用量條",
    pill: "要現在就用，請調高或取消上限：供應商 → 該帳號的「上限 99%」",
  },
  ja: {
    short: "5 時間は 98% 使用済み、次のターンで設定した上限 99% を超えます",
    who: "は止められています：5 時間は 98% 使用済み、次のターンで設定した上限 99% を超えます。",
    credits: "クレジットは 100% を超えてから使われるため、この上限がその前に止め、クレジットは使われません。",
    meter: "今すぐ使うには上限を上げるか外してください：プロバイダ → このアカウント → 「5 時間」のメーターをクリック",
    pill: "今すぐ使うには上限を上げるか外してください：プロバイダ → このアカウントの「上限 99%」",
  },
  de: {
    short: "5 Stunden bei 98 %, die nächste Runde ginge über das gesetzte Limit von 99 %",
    who: "wird angehalten: 5 Stunden bei 98 %, die nächste Runde ginge über das gesetzte Limit von 99 %.",
    credits: "Credits werden erst über 100 % genutzt, daher hält dieses Limit es an, bevor welche genutzt werden.",
    meter: "Um es jetzt zu nutzen, das Limit anheben oder aufheben: Anbieter → das Konto → auf seine Anzeige „5 Stunden“ klicken",
    pill: "Um es jetzt zu nutzen, das Limit anheben oder aufheben: Anbieter → „Limit 99 %“ des Kontos",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(want)) {
    test(`${engine} ${lang}: magpie's 429 at the cap the user set says the window, the cap, the credits and where`, async (t) => {
      const w = want[lang];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const pages = [];
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          for (const [i, p] of pages.entries()) if (!p.isClosed()) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-cap-held-said-${i}.png`), fullPage: true });
        }
        await browser.close();
      });
      const errors = [];
      const open = async (url, width) => {
        const page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        pages.push(page);
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto(url);
        return page;
      };
      const text = (loc) => loc.evaluate((e) => e.textContent.replace(/\s+/g, " ").trim());

      // Routing: the row says the window, its use and the cap, not the
      // record's English; the story says who, the credits and where
      const rt = await open("http://magpie.test/?view=routing", 1100);
      await rt.locator(".rt-days .rt-day").nth(1).click();
      await rt.locator(".rt-req").nth(routes.length - 1).waitFor();
      for (const i of [0, 1]) {
        const row = await text(rt.locator(".rt-req").nth(i));
        assert(row.includes("429 " + w.short), row);
        assert(!row.includes(error), row);
      }
      for (const [i, where] of [[0, w.meter], [1, w.pill]]) {
        await rt.locator(".rt-req").nth(i).click();
        await rt.waitForTimeout(400);
        const story = await rt.locator(".rt-steps li.bad").evaluateAll((ls) => ls.map((l) => l.textContent));
        const said = story.find((s) => s.includes(w.who));
        assert(said, JSON.stringify(story));
        assert(said.includes("me@example.com"), said);
        assert(said.includes(w.credits), said);
        assert(said.includes(where), said);
        assert(!story.some((s) => s.includes(error)), JSON.stringify(story));
      }

      // Gateway's Recent calls: the same first words, the rest in its title
      const gw = await open("http://magpie.test/?view=gateway", 1000);
      const st = gw.locator("#activity .call-item .st").first();
      await st.waitFor();
      assert.equal(await text(st), "429 " + w.short);
      const title = await st.getAttribute("title");
      assert(title.includes(w.credits) && title.includes(w.meter), title);

      // the account's Use credits line on its Providers card, beside the
      // window's cap: the cap holds it before its credits
      if (w.say) {
        const pv = await open("http://magpie.test/?view=providers", 1000);
        await pv.locator(".row.provider", { hasText: "Codex" }).first().click();
        const acc = pv.locator(".editor .acc", { hasText: "me@example.com" });
        await acc.waitFor();
        await acc.hover();
        await acc.locator(".acc-more").click();
        const say = pv.locator('.acc-credits[data-user="me@example.com"] .ar-say');
        await say.waitFor();
        assert.equal(await text(say), w.say);
      }
      assert.deepEqual(errors, []);
    });
  }
}
