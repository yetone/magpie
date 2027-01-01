// Run with Node's test runner and Playwright on the module path; see README.md.
// Whether an Open Design account spends its wallet balance past its plan:
// Open Design bills a request to the account's wallet once a plan window is
// used up, so magpie holds such an account unless it is let (gaubeebangeel
// on X). Every named Open Design account's card in full has a Use wallet
// balance row with a switch, off until turned on, that posts
// settings/plugin-wallet for that account, never Codex's credits; it has
// no first or last cases, and an account of a plugin that bills no wallet
// gets none. The Routing page says why such an account was left out. On the
// Usage page and the menu bar panel, at narrow widths too, nothing of the
// row is cut off or wider than its card, and a click moves nothing.
// English, Chinese (both), Japanese and German, Chromium and WebKit; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const later = new Date(Date.now() + 3 * 864e5).toISOString();
const now = new Date();
const quotas = [
  { provider: "opendesign", name: "Open Design", user: "Me@example.com", plan: "Pro", wallet: "opendesign", lastServedAt: now.toISOString(),
    windows: [{ name: "5 hours", used: 100, resetsAt: later }, { name: "7 days", used: 40, resetsAt: later }] },
  // a second account: its say is set ahead
  { provider: "opendesign", name: "Open Design", user: "two@example.com", plan: "Pro", wallet: "opendesign",
    windows: [{ name: "5 hours", used: 10, resetsAt: later }, { name: "7 days", used: 20, resetsAt: later }] },
  // a plugin that bills no wallet past its plan
  { provider: "kimi-work", name: "Kimi Work", user: "kimi@example.com", plan: "Pro",
    windows: [{ name: "7 days", used: 100, resetsAt: later }] },
];
const day = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((n) => String(n).padStart(2, "0")).join("-");
const at = new Date(now.getTime() - 60e3).toISOString();
const spare = { id: "opendesign@two@example.com", provider: "opendesign", name: "Open Design", kind: "account", who: "two@example.com", model: "claude-opus-4-7" };
const held = { id: "opendesign", provider: "opendesign", name: "Open Design", kind: "account", who: "Me@example.com", model: "claude-opus-4-7",
  unlisted: true, capped: 100, used: 100, capBack: later, noCredits: true, wallet: true };
const routes = [{ id: 7, seq: 7, time: at, agent: "claude", model: "claude-opus-4-7", provider: "opendesign", order: [spare], left: [held],
  tries: [{ id: spare.id, model: "claude-opus-4-7", start: at, done: true, status: 200, ms: 400 }], done: true, status: 200, ms: 400 }];

function serve(lang, posts) {
  let on = [];
  const settings = () => ({ theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd", trayUsages: ["opendesign", "kimi-work"], trayUsageEvery: 3, pluginSpendsWallet: on });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/settings/codex-credits") { posts.push({ codexCredits: req.postDataJSON() }); return json(settings()); }
    if (url.pathname === "/api/settings/plugin-wallet") {
      const body = req.postDataJSON();
      posts.push(body);
      const key = body.wallet + ":" + body.user.toLowerCase();
      on = on.filter((k) => k !== key);
      if (body.on) on.push(key);
      return json(settings());
    }
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") {
      const d = url.searchParams.get("day");
      return json({ cut: false, days: [{ day, requests: routes.length }], routes: d ? routes : [] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: {
    on: "Use wallet balance: past the plan, so a task goes on", off: "Use wallet balance: no — held when a window runs out", label: "Use wallet balance",
    turnedOff: (who) => `${who} no longer spends its wallet balance: held when a window runs out`, turnedOn: (who) => `${who} spends its wallet balance when its windows run out`,
    left: "is left out: a usage window is used up, and the account isn't let spend its wallet balance past the plan, so it counts as used up until that window renews.",
  },
  zh: {
    on: "使用钱包余额： 套餐用尽后接着用，任务不中断", off: "使用钱包余额： 否，额度用尽即暂停使用", label: "使用钱包余额",
    turnedOff: (who) => `${who} 不再使用钱包余额：额度用尽即暂停使用`, turnedOn: (who) => `${who} 额度用尽时将使用钱包余额`,
    left: "不参与：某个额度窗口已用完，且该账号未允许在套餐外使用钱包余额，窗口重置前视为已用完。",
  },
  "zh-TW": {
    on: "使用錢包餘額： 方案用盡後接著用，任務不中斷", off: "使用錢包餘額： 否，額度用盡即暫停使用", label: "使用錢包餘額",
    turnedOff: (who) => `${who} 不再使用錢包餘額：額度用盡即暫停使用`, turnedOn: (who) => `${who} 額度用盡時將使用錢包餘額`,
    left: "不參與：某個額度時段已用完，且該帳號未允許在方案外使用錢包餘額，時段重置前視為已用完。",
  },
  ja: {
    on: "ウォレット残高を使用： プランを使い切った後も使用し、タスクを続行", off: "ウォレット残高を使用： しない — 枠を使い切ったら停止", label: "ウォレット残高を使用",
    turnedOff: (who) => `${who} はウォレット残高を使用しなくなりました：枠を使い切ったら停止します`, turnedOn: (who) => `${who} は枠を使い切るとウォレット残高を使用します`,
    left: "は除外：使用量ウィンドウの 1 つを使い切り、アカウントはプランを超えてウォレット残高を使う設定ではないため、そのウィンドウが更新されるまで使い切ったものとみなします。",
  },
  de: {
    on: "Wallet-Guthaben nutzen: über den Plan hinaus, damit eine Aufgabe weiterläuft", off: "Wallet-Guthaben nutzen: nein – angehalten, wenn ein Kontingent aufgebraucht ist", label: "Wallet-Guthaben nutzen",
    turnedOff: (who) => `${who} verbraucht kein Wallet-Guthaben mehr: angehalten, wenn ein Kontingent aufgebraucht ist`, turnedOn: (who) => `${who} verbraucht Wallet-Guthaben, wenn die Kontingente aufgebraucht sind`,
    left: "wird übergangen: Ein Zeitfenster ist aufgebraucht, und das Konto darf über den Plan hinaus kein Wallet-Guthaben verbrauchen, daher gilt es bis zur Erneuerung des Zeitfensters als aufgebraucht.",
  },
};

const keys = [
  "Use wallet balance", "Use wallet balance:", "past the plan, so a task goes on", "no — held when a window runs out",
  "On: once one of this account's windows is used up, its provider bills further requests to the account's wallet balance, so a task goes on. Click to turn it off.",
  "Off: once one of this account's windows is used up, by magpie's latest reading (refreshed about every minute), magpie holds it till the window renews, and requests go to your other accounts, groups and fallbacks rather than spending its wallet balance. With none of them left, a request is refused with why.",
  "{who} no longer spends its wallet balance: held when a window runs out", "{who} spends its wallet balance when its windows run out",
  "held: its allowance used up, not let spend its wallet balance",
  "{who} is left out: a usage window is used up, and the account isn't let spend its wallet balance past the plan, so it counts as used up until that window renews.",
  "Its wallet balance is spent only past 100%, so this cap holds it before any is used.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    const w = words[lang];
    test(`${engine} ${lang}: an Open Design account spends its wallet balance only when let, a standing say on its card`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const pages = [];
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          for (const [i, p] of pages.entries()) if (!p.isClosed()) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-opendesign-wallet-${i}.png`) });
        }
        await browser.close();
      });
      const errors = [];
      const open = async (url, viewport, posts) => {
        const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
        pages.push(page);
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        await page.goto(url);
        return page;
      };
      const wait = async (posts, n) => { for (let i = 0; i < 60 && posts.length < n; i++) await new Promise((r) => setTimeout(r, 50)); };
      const text = (loc) => loc.evaluate((e) => e.textContent.replace(/\s+/g, " ").trim());
      // a switch's click: it posts, turns, says so, and moves nothing
      const flip = async (page, row, posts, who, want) => {
        const sel = row + " .use-credits";
        const b = page.locator(sel);
        const spot = () => b.evaluate((e) => [e.getBoundingClientRect().top, document.scrollingElement.scrollTop, ...[...document.querySelectorAll(".view")].map((v) => v.scrollTop)]);
        const was = await spot();
        const n = posts.length;
        await b.click();
        await wait(posts, n + 1);
        assert.deepEqual(posts.at(-1), { wallet: "opendesign", user: who, on: want });
        await page.locator(sel + `[aria-checked="${want}"]`).waitFor();
        assert.equal(await b.evaluate((e) => e.classList.contains("on")), want);
        assert.equal(await page.locator("#status").textContent(), want ? w.turnedOn(who) : w.turnedOff(who));
        assert.equal(await text(page.locator(row + " .ar-say")), want ? w.on : w.off);
        await page.waitForTimeout(200);
        assert.deepEqual(await spot(), was, "the click moved the page");
      };
      // the row fits its card: the switch whole and inside it, the words
      // wrapping rather than cut off. Found and measured in one go: a read
      // of the accounts landing between a locator finding the row and
      // measuring it draws the cards anew, and the row found is then out
      // of the page, all zeros (#1622)
      const fits = (page, row, card) => page.evaluate(([row, card]) => {
        const r = document.querySelector(row);
        const c = r.closest(card).getBoundingClientRect(), b = r.getBoundingClientRect(), s = r.querySelector(".use-credits").getBoundingClientRect();
        const say = r.querySelector(".ar-say");
        return b.right <= c.right + 0.5 && s.right <= c.right + 0.5 && s.width >= 27 && s.height >= 15 && say.scrollWidth <= say.clientWidth + 1;
      }, [row, card]);

      for (const width of [900, 440]) {
        const posts = [];
        const page = await open("http://magpie.test/?view=usage", { width, height: 760 }, posts);
        const me = '.quota-credits[data-user="Me@example.com"]';
        await page.locator(me).waitFor();
        assert.equal(await page.locator(".quota-credits").count(), 1, "only Open Design's accounts in full have the say; Kimi Work's doesn't");
        assert.equal(await text(page.locator(me + " .ar-say")), w.off);
        const sw = page.locator(me + " .use-credits");
        assert.equal(await sw.getAttribute("role"), "switch");
        assert.equal(await sw.getAttribute("aria-checked"), "false", "off until turned on");
        assert.equal(await page.locator(me + " .ar-case").count(), 0, "no first or last cases: those are Codex's");
        assert.equal(await sw.getAttribute("aria-label"), w.label);
        assert(await sw.getAttribute("title"));
        assert(await fits(page, me, ".subscription-card"), `the say fits the card at ${width}px`);
        await flip(page, me, posts, "Me@example.com", true);
        assert(await fits(page, me, ".subscription-card"), `the say, on, fits the card at ${width}px`);
        assert.equal(await page.locator(me + " .ar-case").count(), 0);
        await flip(page, me, posts, "Me@example.com", false);
        // the second account has it too, once in full, set on its own
        await page.locator('.subscription-account.brief[data-card="opendesign|two@example.com"] .quota-acct-fold').click();
        const two = '.quota-credits[data-user="two@example.com"]';
        await page.locator(two).waitFor();
        assert.equal(await page.locator(two + " .use-credits").getAttribute("aria-checked"), "false");
        await flip(page, two, posts, "two@example.com", true);
        assert.equal(await page.locator(me + " .use-credits").getAttribute("aria-checked"), "false", "one account's say leaves the other's alone");
        await flip(page, two, posts, "two@example.com", false);
        const border = await page.evaluate(() => [...document.querySelectorAll(".quota-credits, .quota-credits *")].map((e) => getComputedStyle(e).borderLeftWidth).filter((b) => parseFloat(b) > 1));
        assert.deepEqual(border, [], "no left-border accent");
      }

      // the menu bar panel's card, at its own width and narrower
      for (const width of [440, 360]) {
        const posts = [];
        const panel = await open("http://magpie.test/?mode=panel", { width, height: 640 }, posts);
        const psel = '.pq-credits[data-user="Me@example.com"]';
        await panel.locator('#ptabs [data-ptab="usage"]').click();
        await panel.locator(psel).waitFor();
        // the tab, opened, reads the accounts again and draws its cards anew
        // when they come: what follows is about the cards drawn from that
        await panel.waitForFunction(() => !quotasLoading);
        assert.equal(await panel.locator(".pq-credits").count(), 1, "only the Open Design account in sight has it");
        assert.equal(await text(panel.locator(psel + " .ar-say")), w.off);
        assert(await fits(panel, psel, ".pq-card"), `the say fits the panel's card at ${width}px`);
        await flip(panel, psel, posts, "Me@example.com", true);
        assert(await fits(panel, psel, ".pq-card"), `the say, on, fits the panel's card at ${width}px`);
      }

      // the Routing page says why an account held for its wallet was left out
      const routing = await open("http://magpie.test/?view=routing", { width: 1100, height: 760 }, []);
      await routing.locator(".rt-days .rt-day").nth(1).click();
      await routing.locator(".rt-req").first().click();
      await routing.waitForTimeout(300);
      const steps = await routing.locator(".rt-steps li").evaluateAll((ls) => ls.map((l) => l.textContent));
      assert(steps.some((s) => s.includes(w.left)), JSON.stringify(steps));

      if (lang !== "en") {
        const missing = await routing.evaluate(([keys, lang]) => keys.filter((k) => !I18N[lang][k]), [keys, lang]);
        assert.deepEqual(missing, [], `every string has its ${lang}`);
      }
      assert.deepEqual(errors, []);
    });
  }
}
