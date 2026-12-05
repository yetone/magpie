// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Allowances tab in Minimal (Axel Burks on Discord): off
// until the foot's pill turns it on, kept across a reload, and then each
// account is a card with its name and one line a window the account has
// (its name and span, a meter with the window's time gone by on it, the
// share and when it resets), the meters of a card in one column, no rings
// and no heads. A window of models the account doesn't serve stays out, a
// pool is one line and a family's models are a line each. The refresh
// after the name opens on hover or focus and reads that account alone.
// Both engines, every language, at 440 and 360px; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_QUOTA_ASSETS || path.resolve(__dirname, "../assets");
const iso = (n) => new Date(n).toISOString();
const words = {
  en: { minimal: "Minimal", detailed: "Detailed", toMin: "Show each window on one line", toFull: "Show the details of each window", h: "in 2h", d: "in 3d", label: "Refresh this card" },
  zh: { minimal: "极简", detailed: "详细", toMin: "每个额度窗口一行显示", toFull: "显示每个额度窗口的详细信息", h: "2 小时后", d: "3 天后", label: "刷新这张卡片" },
  "zh-TW": { minimal: "極簡", detailed: "詳細", toMin: "每個額度時段一行顯示", toFull: "顯示每個額度時段的詳細資訊", h: "2 小時後", d: "3 天后", label: "重新整理這張卡片" },
  ja: { minimal: "シンプル", detailed: "詳細", toMin: "各ウィンドウを1行で表示", toFull: "各ウィンドウの詳細を表示", h: "2 時間後", d: "3 日後", label: "このカードを更新" },
  de: { minimal: "Minimal", detailed: "Ausführlich", toMin: "Jedes Zeitfenster in einer Zeile zeigen", toFull: "Jedes Zeitfenster ausführlich zeigen", h: "in 2 Std.", d: "in 3 T.", label: "Diese Karte aktualisieren" },
};
function fixtures() {
  const now = Date.now(), H = 3600000;
  const win = (name, used, hours, gone, more = {}) => ({ name, used, period: hours * 3600, startsAt: iso(now - gone * H), resetsAt: iso(now - gone * H + hours * H + 10000), ...more });
  return [
    { provider: "claude", name: "Claude Code", icon: "claude-color", user: "a@example.com", plan: "Pro", readAt: iso(now), windows: [
      win("5 hours", 28, 5, 3),
      win("7 days", 64, 7 * 24, 4 * 24),
      win("7 days · Opus", 92, 7 * 24, 4 * 24),
      win("7 days · Sonnet", 50, 7 * 24, 4 * 24, { modelsOff: true }),
    ] },
    { provider: "antigravity", name: "Antigravity", icon: "antigravity-color", user: "b@example.com", plan: "Pro", readAt: iso(now), windows: [
      win("5 hours", 40, 5, 3, { pool: "Gemini" }),
      win("Gemini 3 Flash", 40, 5, 3, { pool: "Gemini", family: "Gemini" }),
      win("Claude Opus 4.6", 30, 5, 3, { family: "Claude" }),
      win("Claude Sonnet 4.6", 20, 5, 3, { family: "Claude" }),
    ] },
    { provider: "kimi", name: "Kimi", error: "HTTP 503", windows: [] },
    { provider: "unlimited", name: "Unlimited plan", readAt: iso(now), windows: [{ name: "Requests", unlimited: true }] },
  ];
}
function serve(lang, theme, data) {
  const settings = { theme, lang, tray: "panel", quotaLeft: false, currency: "usd" };
  return async (route) => {
    const url = new URL(route.request().url()), json = (body) => route.fulfill({ json: body });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(data.quotas);
    if (url.pathname === "/api/usage/quotas/refresh") {
      assert.equal(route.request().method(), "POST");
      data.posts.push(url.search);
      const q = data.quotas.find((q) => q.provider === url.searchParams.get("provider") && (q.user || "") === (url.searchParams.get("user") || ""));
      assert.ok(q, "refresh addressed a different account");
      q.windows[0].used = 61;
      return json(data.quotas);
    }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, cost: 0, days: [], agents: [], models: [], keys: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
    catch { await route.fulfill({ status: 404, body: "" }); }
  };
}
async function open(t, engine, lang, width, theme = "light", more = []) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 720 }, reducedMotion: "reduce", colorScheme: theme });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], data = { quotas: [...fixtures(), ...more], posts: [] };
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, theme, data));
  await page.goto("http://magpie.test/?mode=panel");
  await page.locator('#ptabs [data-ptab="usage"]').click();
  await page.locator('.pq-card[data-card="claude|a@example.com"]').waitFor();
  return { page, data, errors };
}
const CLAUDE = '.pq-card[data-card="claude|a@example.com"]', AGY = '.pq-card[data-card="antigravity|b@example.com"]';
const shown = (b) => b.evaluate((x) => x.getBoundingClientRect().width >= 12 && getComputedStyle(x).opacity === "1");
// each line of a card: its cells' texts, and where its meter sits
const lines = (page, card) => page.locator(card).evaluate((c) => [...c.querySelectorAll(".pc-name")].map((n) => {
  const cells = [n];
  for (let x = n.nextElementSibling; x && !x.matches(".pc-name, .pq-sub, .quota-balance"); x = x.nextElementSibling) cells.push(x);
  const track = cells.find((x) => x.matches(".pc-track")), r = track?.getBoundingClientRect(), fill = track?.querySelector("i");
  return {
    name: n.textContent, top: Math.round(n.getBoundingClientRect().top),
    tops: cells.map((x) => Math.round(x.getBoundingClientRect().top + x.getBoundingClientRect().height / 2)),
    pct: cells.find((x) => x.matches(".pc-pct"))?.textContent, reset: cells.find((x) => x.matches(".pc-reset"))?.textContent,
    text: cells.find((x) => x.matches(".pc-text"))?.textContent,
    full: !!track?.classList.contains("full"), tick: !!track?.querySelector(".q-elapsed"),
    left: r && Math.round(r.left), right: r && Math.round(r.right), width: r && Math.round(r.width),
    fill: fill && Math.round((100 * fill.getBoundingClientRect().width) / r.width),
  };
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    for (const width of [440, 360]) {
      test(`${engine} ${lang} ${width}px: Minimal is off until its pill, which names the way drawn now, then a line a window, kept across a reload`, async (t) => {
        const { page, data, errors } = await open(t, engine, lang, width);
        const pill = page.locator("#panelQuota .pq-foot .pq-compact");
        await pill.waitFor();
        // off: the cards in full, as before. The pill names the way they
        // are drawn now and its tip what a click does (zyh6036 on X: grey
        // or black text alone didn't say which was on)
        assert.equal(await pill.textContent(), w.detailed);
        assert.equal(await pill.getAttribute("title"), w.toMin);
        assert.equal(await pill.getAttribute("aria-pressed"), null, "its name changes, so it is no pressed toggle");
        const fits = () => page.locator("#panelQuota .pq-foot").evaluate((f) => f.scrollWidth <= f.clientWidth + 1 && [...f.children].every((c) => c.scrollWidth <= c.clientWidth + 1 && c.getBoundingClientRect().height <= 22));
        assert.ok(await fits(), "the foot holds the pill's longer name on one line");
        assert.equal(await page.locator(".pq-compact-card").count(), 0, "off by default");
        assert.ok(await page.locator(`${CLAUDE} .pq-dial`).count() > 0, "off, the card has its rings");

        await pill.click();
        await page.locator(`${CLAUDE}.pq-compact-card`).waitFor();
        assert.equal(await pill.textContent(), w.minimal);
        assert.equal(await pill.getAttribute("title"), w.toFull);
        assert.ok(await fits(), "the foot holds the pill's name on one line");
        assert.ok(await pill.evaluate((b) => b === document.activeElement), "the pill keeps the focus through the redraw");
        await page.locator(`${CLAUDE}.pq-compact-card`).waitFor();
        assert.equal(await page.locator("#panelQuota .pq-dial, #panelQuota .pq-rings").count(), 0, "no rings");
        assert.equal(await page.locator("#panelQuota th, #panelQuota [role=columnheader]").count(), 0, "no heads");

        const claude = await lines(page, CLAUDE);
        assert.deepEqual(claude.map((l) => l.name), ["5h", "7d", "Opus · 7d"], "a line a window it has, the one of a model it doesn't serve left out");
        assert.deepEqual(claude.map((l) => l.pct), ["28%", "64%", "92%"]);
        assert.deepEqual(claude.map((l) => l.fill), [28, 64, 92], "each meter filled to its share");
        assert.deepEqual(claude.map((l) => l.full), [false, false, true], "a window almost used up in amber");
        assert.ok(claude.every((l) => l.tick), "each meter has the window's time gone by on it");
        assert.ok(claude[0].reset.endsWith(" · " + w.h), `the 5 hours resets ${w.h}, got ${claude[0].reset}`);
        assert.ok(claude[1].reset.endsWith(" · " + w.d), `the week resets ${w.d}, got ${claude[1].reset}`);
        for (const l of claude) {
          assert.ok(Math.max(...l.tops) - Math.min(...l.tops) <= 2, `${l.name}: its name, meter, share and reset on one line (${l.tops})`);
          assert.equal(l.left, claude[0].left, "the meters start together");
          assert.equal(l.right, claude[0].right, "and end together");
          assert.ok(l.width >= 28, `${l.name}'s meter has room (${l.width}px)`);
        }
        assert.ok(claude[0].top < claude[1].top && claude[1].top < claude[2].top, "in the account's order");

        const agy = await lines(page, AGY);
        assert.deepEqual(agy.map((l) => l.name), ["Gemini · 5h", "Claude Opus 4.6 · 5h", "Claude Sonnet 4.6 · 5h"], "a pool one line, a family's models a line each");
        assert.deepEqual(await lines(page, '.pq-card[data-card="unlimited"]').then((ls) => ls.map((l) => [!!l.name, l.text, l.pct])), [[true, await page.evaluate(() => t("Unlimited")), undefined]], "an unlimited window says so, with no meter");
        assert.equal(await page.locator('.pq-card[data-card="kimi"] .pq-sub.err').count(), 1, "an error is said");

        // the refresh after the name: closed at rest, open on hover or focus
        const card = page.locator(CLAUDE), button = card.locator(".pq-who > .quota-refresh");
        assert.equal(await button.getAttribute("aria-label"), w.label);
        await page.mouse.move(1, 1);
        assert.equal(await shown(button), false, "the refresh is closed until the card is hovered");
        await card.hover({ position: { x: 20, y: 40 } });
        await page.waitForFunction((b) => b.getBoundingClientRect().width >= 12, await button.elementHandle());
        assert.ok(await shown(button), "hovering anywhere on the card opens it");
        const [name, refresh] = await Promise.all([card.locator(".pq-user"), button].map((x) => x.evaluate((e) => e.getBoundingClientRect().toJSON())));
        assert.ok(refresh.left >= name.right - 1 && refresh.left - name.right < 12, "right after the name");
        assert.ok(Math.abs(refresh.top + refresh.height / 2 - (name.top + name.height / 2)) <= 2, "on the name's line");
        await page.mouse.move(1, 1);
        const tab = engine === "webkit" && process.platform === "darwin" ? "Alt+Tab" : "Tab";
        for (let i = 0; i < 60 && !(await button.evaluate((b) => b === document.activeElement)); i++) await page.keyboard.press(tab);
        assert.ok(await button.evaluate((b) => b === document.activeElement), "the refresh is reachable by keyboard");
        assert.ok(await shown(button), "focused, it is in sight");
        await page.keyboard.press("Enter");
        await card.locator(".pc-pct", { hasText: "61%" }).waitFor();
        assert.deepEqual(data.posts, ["?provider=claude&user=a%40example.com"], "that account alone");
        assert.ok(await page.locator(`${CLAUDE} .quota-refresh`).evaluate((b) => b === document.activeElement), "the redraw keeps the focus");
        assert.deepEqual((await lines(page, AGY)).map((l) => l.pct), ["40%", "30%", "20%"], "another account left as it was");

        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "nothing wider than the panel");
        const over = await page.locator("#panelQuota .pq-compact-card").evaluateAll((cs) => cs.filter((c) => c.scrollWidth > c.clientWidth + 1).map((c) => c.dataset.card));
        assert.deepEqual(over, [], "no card runs past its edge");

        // kept: a reload opens it as it was left, and off is the cards in full again
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.panelCompact")), "true");
        await page.reload();
        await page.locator(`${CLAUDE}.pq-compact-card`).waitFor();
        await page.locator("#panelQuota .pq-compact").click();
        await page.locator(`${CLAUDE} .pq-dial`).first().waitFor();
        assert.equal(await page.locator(".pq-compact-card").count(), 0);
        assert.equal(await pill.textContent(), w.detailed);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.panelCompact")), "false");
        assert.deepEqual(errors, []);
      });
    }
  }
}

// a window at 0 used tells its reset as the full card does, a month's
// on a date of its own; one not started does not: a ChatGPT window starts
// at the first request, and till then its reset is a whole window from
// the reading, moving on with each one (Axel Burks on Discord: Minimal
// left every reset at 0 used out)
function unused() {
  const now = Date.now(), H = 3600000, read = now - 60000;
  return [
    { provider: "copilot", name: "GitHub Copilot", user: "c@example.com", plan: "Pro", readAt: iso(now), windows: [
      { name: "Month", used: 0, period: 30 * 24 * 3600, startsAt: iso(now - 27 * 24 * H), resetsAt: iso(now + 3 * 24 * H + 10000) },
    ] },
    { provider: "codex", name: "Codex", user: "d@example.com", plan: "Plus", readAt: iso(read), windows: [
      { name: "5 hours", used: 0, period: 5 * 3600, resetsAt: iso(read + 5 * H) },
      { name: "7 days", used: 10, period: 7 * 24 * 3600, startsAt: iso(now - 4 * 24 * H), resetsAt: iso(now + 3 * 24 * H + 10000) },
    ] },
  ];
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, w] of Object.entries(words)) {
    test(`${engine} ${lang}: Minimal tells a reset at 0 used, but not a window's not started`, async (t) => {
      const more = unused();
      const { page, errors } = await open(t, engine, lang, 440, "light", more);
      await page.locator("#panelQuota .pq-compact").click();
      const COP = '.pq-card[data-card="copilot|c@example.com"]', CDX = '.pq-card[data-card="codex|d@example.com"]';
      await page.locator(`${COP}.pq-compact-card`).waitFor();
      const [month] = await lines(page, COP);
      assert.equal(month.pct, "0%");
      assert.ok(month.reset.endsWith(" · " + w.d), `a month at 0 used resets ${w.d}, got ${JSON.stringify(month.reset)}`);
      const [five, week] = await lines(page, CDX);
      assert.equal(five.reset, "", "a window not started has no reset to tell");
      assert.ok(week.reset.endsWith(" · " + w.d), `the week resets ${w.d}, got ${JSON.stringify(week.reset)}`);
      // as the full card's ring tells the month's
      await page.locator("#panelQuota .pq-compact").click();
      await page.locator(`${COP} .pq-ring`).waitFor();
      const tip = await page.evaluate((at) => resetTip(new Date(at)), more[0].windows[0].resetsAt);
      assert.ok((await page.locator(`${COP} .pq-ring`).getAttribute("title")).includes(tip), "the full card's ring tells the month's reset");
      assert.deepEqual(errors, []);
    });
  }
}

// a window's span is told once, read from the name as reported and not
// from its translation, and "Daily" is a day's allowance, not the update
// channel (Axel Burks on Discord: zh read "gpt-5.6-sol · 每日版 · 1d" and
// every language "gpt-5.6-sol · 1d · 1d")
const DAILY = { en: "Daily", zh: "每日", "zh-TW": "每日", ja: "日次", de: "Täglich" };
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    test(`${engine} ${lang}: a window's span is said once, a day's as a day's`, async (t) => {
      const now = Date.now(), H = 3600000;
      const day = (name, used) => ({ name, used, period: 86400, startsAt: iso(now - 10 * H), resetsAt: iso(now + 14 * H) });
      const { page, errors } = await open(t, engine, lang, 440, "light", [
        { provider: "sol", name: "Sol", user: "e@example.com", readAt: iso(now), windows: [
          day("Daily", 40), day("gpt-5.6-sol · Daily", 10), day("gpt-5.6-sol · 1d", 20), day("gpt-5.6-sol · 1 day", 30),
        ] },
      ]);
      const SOL = '.pq-card[data-card="sol|e@example.com"]';
      await page.locator("#panelQuota .pq-compact").click();
      await page.locator(`${SOL}.pq-compact-card`).waitFor();
      assert.deepEqual((await lines(page, SOL)).map((l) => l.name), ["1d", "gpt-5.6-sol · 1d", "gpt-5.6-sol · 1d", "gpt-5.6-sol · 1d"]);
      // the full card's rings (three at most) name a "Daily" window as a window's
      await page.locator("#panelQuota .pq-compact").click();
      await page.locator(`${SOL} .pq-ring`).first().waitFor();
      const titles = await page.locator(`${SOL} .pq-ring`).evaluateAll((rs) => rs.map((r) => r.title.split("\n")[0]));
      assert.ok(titles[0].startsWith(DAILY[lang] + " · "), `a ring named ${DAILY[lang]}, got ${JSON.stringify(titles)}`);
      const channel = await page.evaluate(() => t("Daily"));
      if (channel !== DAILY[lang]) assert.ok(!(await page.locator(SOL).textContent()).includes(channel) && !titles.join().includes(channel), `no ${channel} on the card`);
      assert.deepEqual(errors, []);
    });
  }
}

// pictures for the review, light and dark (ARTIFACT_DIR)
for (const theme of ["light", "dark"]) {
  test(`chromium zh 380px ${theme}: Minimal, pictured`, { skip: !process.env.ARTIFACT_DIR }, async (t) => {
    const { page } = await open(t, "chromium", "zh", 380, theme);
    await page.locator("#panelQuota .pq-compact").click();
    await page.locator(`${CLAUDE}.pq-compact-card`).waitFor();
    await page.locator(CLAUDE).hover();
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `panel-minimal-${theme}.png`) });
  });
}
