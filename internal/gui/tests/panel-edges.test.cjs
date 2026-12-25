// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's tabs, the smart routing line and every tab's cards have
// one left and one right edge, and the last card stands as far over the foot
// as from the panel's sides (singkid9527 on X: the line was 12px further in
// on both sides, and the list all but touched the foot). Every tab, language
// and look, in Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now(), H = 3600e3;
const iso = (n) => new Date(n).toISOString();
const agents = ["codex", "claude", "gemini", "opencode", "kimi"].map((id) => ({ id, name: id, path: "/test/" + id, wired: true, fields: [{ key: "model", label: "model", value: "magpie/relay/gpt-6-sol", options: [{ value: "magpie/relay/gpt-6-sol", ref: "relay/gpt-6-sol", label: "gpt-6-sol", group: "Relay", icon: "generic" }] }] }));
const relay = { id: "relay:team", provider: "relay", name: "Relay", kind: "key", who: "team", model: "gpt-6-sol" };
const routes = [1, 2, 3].map((i) => ({
  id: 100 + i, seq: 100 + i, time: iso(now - i * 60e3), agent: "codex", model: "relay/gpt-6-sol", provider: "relay", order: [relay],
  tries: [{ id: relay.id, model: "gpt-6-sol", start: iso(now - i * 60e3), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 300, tokens: 1000,
}));
const quotas = ["a@example.com", "b@example.com"].map((user) => ({ provider: "claude", name: "Claude Code", icon: "claude-color", user, plan: "Pro", readAt: iso(now), windows: [
  { name: "5 hours", used: 28, period: 5 * 3600, startsAt: iso(now - 3 * H), resetsAt: iso(now + 2 * H) },
  { name: "7 days", used: 64, period: 7 * 24 * 3600, startsAt: iso(now - 96 * H), resetsAt: iso(now + 72 * H) },
] }));
const share = { id: "relay", name: "Relay", icon: "generic", calls: 42, errors: 0, input: 1e6, output: 234000, cache_write: 0, cache_read: 0, cost: 1.2 };
const usage = { period: "today", rows: [], offset: 0, total: 1, calls: 42, errors: 0, input: 1e6, output: 234000, cache_read: 0, cache_write: 0, reasoning: 0, cost: 1.2, unpriced: 0, bucket: "hour",
  series: Array.from({ length: 24 }, (_, i) => ({ label: String(i), time: iso(now - (23 - i) * H), calls: 2, errors: 0, input: 4e4, output: 9000, cache_write: 0, cache_read: 0, cost: 0.05, by: { provider: { relay: { calls: 2, tokens: 49000, cost: 0.05 } }, agent: {}, model: { "gpt-6-sol": { calls: 2, tokens: 49000, cost: 0.05 } } } })),
  by: { provider: [share], agent: [], model: [{ ...share, id: "gpt-6-sol", name: "gpt-6-sol" }] } };
const artifacts = [1, 2, 3].map((i) => ({ id: "art" + i, title: "Page " + i, url: `http://127.0.0.1:3425/a/art${i}/`, updated: iso(now - i * H), versions: [{ n: 1, url: `http://127.0.0.1:3425/a/art${i}@1/` }] }));
const saved = { period: "30d", cost: 12.5, alone: 63.8, calls: 40, groups: [], days: [] };

// the panel's window takes the height it asks for, as the tray's does
async function open(t, browser, lang, theme) {
  const page = await (await browser.newContext({ viewport: { width: 380, height: 500 }, colorScheme: theme, reducedMotion: "reduce", deviceScaleFactor: 2 })).newPage();
  page.setDefaultTimeout(10000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const settings = { lang, theme, tray: "panel", guideHidden: true };
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), json = (data) => route.fulfill({ json: data });
    // the tray's own page, not the web one: a phone's rules (body.web) have
    // another padding under the view
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}"};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents, profiles: [], settings });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: iso(now), seq: 103, totals: { requests: 3, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/window/fit") {
      await page.setViewportSize({ width: 380, height: Number(url.searchParams.get("h")) }).catch(() => {});
      return route.fulfill({ status: 204 });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/groups/saved") return json(saved);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json(quotas);
    if (url.pathname === "/api/usage" || url.pathname === "/api/usage/requests") return json(usage);
    if (url.pathname === "/api/artifacts") return json({ artifacts });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  });
  await page.goto("http://magpie.test/?mode=panel");
  await page.locator(".sv-strip .sv-pct").waitFor({ timeout: 60000 });
  return { page, errors };
}

// each tab's cards, and its section: what is drawn lowest in it, a card or a
// button, is what the room over the foot is measured from
const TABS = { agents: ["#agents", "#agents"], usage: ["#panelQuota .pq-card", "#panelQuota"], stats: ["#panelUsage :is(.pu-tot, .pu-card)", "#panelUsage"], routing: ["#panelRouting .pr-req", "#panelRouting"], art: ["#panelArt .list", "#panelArt"] };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, theme] of [["zh", "light"], ["zh", "dark"], ["en", "light"], ["zh-TW", "dark"], ["ja", "light"], ["de", "dark"], ["ko", "light"]]) {
    test(`${engine} ${lang} ${theme}: the tray panel has one left and one right edge on every tab`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const { page, errors } = await open(t, browser, lang, theme);
      const all = {};
      for (const [tab, [cards, section]] of Object.entries(TABS)) {
        await page.locator(`#ptabs [data-ptab="${tab}"]`).click();
        await page.locator(cards).first().waitFor();
        // the fitted height has come: nothing to scroll, and the same twice
        let last = "", m;
        for (let i = 0; i < 40; i++) {
          m = await page.evaluate(([cards, section]) => {
            const r = (e) => { const b = e.getBoundingClientRect(); return { l: b.left, r: innerWidth - b.right, t: b.top, b: b.bottom }; };
            // a request's row is in a card of its own or its list's
            const card = (e) => { while (e.parentElement && getComputedStyle(e).boxShadow === "none" && !e.id) e = e.parentElement; return e; };
            const v = document.querySelector("#view-agents"), foot = document.querySelector("footer.foot");
            const on = [...new Set([...document.querySelectorAll(cards)].map(card))].filter((e) => e.offsetWidth), cs = on.map(r);
            const drawn = [...document.querySelector(section).querySelectorAll("*")].filter((e) => e.offsetWidth && !e.children.length && !on.some((c) => c.contains(e))).map(r);
            return { tabs: r(document.querySelector("#ptabs")), strip: r(document.querySelector(".sv-strip")), cards: cs, end: Math.max(...[...cs, ...drawn].map((b) => b.b)), foot: r(foot).t, over: v.scrollHeight - v.clientHeight };
          }, [cards, section]);
          const s = JSON.stringify(m);
          if (s === last && m.over <= 0) break;
          last = s;
          await page.waitForTimeout(100);
        }
        const px = (n) => Math.round(n * 10) / 10;
        all[tab] = { tabs: [px(m.tabs.l), px(m.tabs.r)], line: [px(m.strip.l), px(m.strip.r)], cards: [...new Set(m.cards.map((c) => px(c.l) + "/" + px(c.r)))], foot: px(m.foot - m.end), over: m.over };
        if (process.env.SHOTS) await page.screenshot({ path: path.join(process.env.SHOTS, `panel-${engine}-${lang}-${theme}-${tab}.png`) });
      }
      if (process.env.SHOTS) console.log(`${engine} ${lang} ${theme} ` + JSON.stringify(all));
      for (const [tab, m] of Object.entries(all)) {
        const said = `${tab}: ${JSON.stringify(m)}`;
        const [l, r] = m.tabs;
        assert(Math.abs(l - r) <= 0.5, "the tabs' two sides are the same, " + said);
        assert.deepEqual(m.line, m.tabs, "the routing line stands under the tabs, " + said);
        assert.deepEqual(m.cards, [l + "/" + r], "the cards stand under the tabs, " + said);
        assert(Math.abs(m.foot - l) <= 1, "as much room over the foot as at the sides, " + said);
        assert(m.over <= 0, "nothing to scroll in the height the panel asked for, " + said);
      }
      // the line's × stays inside it
      const x = await page.evaluate(() => { const a = document.querySelector(".sv-strip").getBoundingClientRect(), b = document.querySelector(".sv-stripbox > .sv-x").getBoundingClientRect(); return { l: b.left - a.left, r: a.right - b.right, t: b.top - a.top, b: a.bottom - b.bottom }; });
      assert(x.r >= 2 && x.r <= 8 && x.t >= 2 && x.b >= 2, `the × in the line's own corner: ${JSON.stringify(x)}`);
      assert.deepEqual(errors, []);
    });
  }
}
