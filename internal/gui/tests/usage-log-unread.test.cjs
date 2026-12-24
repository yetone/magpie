// Run with Node's test runner and Playwright on the module path; see README.md.
// Opened while magpie can't read its usage log (another program holds the
// file; Yanzhongixuy on X and qq101251, #11204), with nothing read of it
// since the start, Usage and Requests said "No calls today." They name the
// file and say that calls may be missing, and where calls are shown say it
// under them; read again, the page is as ever. The figures beside it are
// "—" while none could be read, not $0.000 and "0 requests", on the page and
// in the tray panel, and 0 once they are known to be. The page of a gateway key's
// holder said 0 tokens and "Nothing yet". In every language, both engines,
// wide and narrow; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { recordNavigationErrors } = require("./reader.cjs");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const LOG = "~/.config/magpie/usage.jsonl";
const SAID = "Couldn't read {file}, so calls may be missing here. magpie keeps trying.";
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];

const sums = (calls) => ({ calls, errors: 0, input: 500 * calls, output: 20 * calls, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, unpriced: 0 });
// has: what the log could be read of
function serve(lang, has) {
  const unread = () => (has.unread ? { unread: LOG } : {});
  const row = { t: new Date(Date.now() - 60e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex", provider: "relay", providerName: "Relay",
    req: "m", model: "m", served: "m", ms: 3000, status: 200, rid: "r-1", ep: "/v1/chat/completions", cost: 0, priced: false, in: 500, out: 20, cache_read: 0, cache_write: 0 };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light", currency: "usd", ...(has.bound && { usageBound: { "relay-quota": "relay" } }) } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, calls: [], groups: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    // Claude Code's session files not allowed yet: what an empty page says
    // of them isn't said on top of this
    if (url.pathname === "/api/sessions/reads") return json({ asked: false, found: [{ agent: "claude", name: "Claude Code" }] });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: has.calls ? [row] : [], offset: 0, total: has.calls, ...sums(has.calls), bucket: "day", series: [],
      by: { provider: [], agent: [], model: [] }, agents: [], providers: [], accounts: [], callerKeys: [], ...unread() });
    // has.bound: one provider's card with another's on it, so with a row of its calls
    if (url.pathname === "/api/usage/quotas") return json(!has.bound ? [] : [
      { provider: "relay", name: "Relay", icon: "generic", windows: [], balance: "$87.50", readAt: new Date().toISOString() },
      { provider: "relay-quota", name: "Relay quota", icon: "generic", readAt: new Date().toISOString(), windows: [{ name: "Month", used: 12.5 }] },
    ]);
    if (url.pathname === "/api/usage") return json({ period: url.searchParams.get("period"), ...sums(has.calls), bucket: "day", series: [], path: LOG,
      agents: has.calls ? [{ id: "codex", name: "Codex", icon: "codex", ...sums(has.calls) }] : [], models: [], ...unread() });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404 }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Usage says that its log couldn't be read, not that there were no calls`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of [980, 420]) {
      await t.test(`${lang} at ${width}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" });
        try {
          const p = await context.newPage();
          p.setDefaultTimeout(10000);
          p.setDefaultNavigationTimeout(60000);
          const errors = [];
          recordNavigationErrors(p, engine, errors);
          const has = { calls: 0, unread: true };
          await p.route("**/*", serve(lang, has));
          const shot = async (name) => {
            if (!process.env.ARTIFACT_DIR) return;
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
          };
          const open = (tab) => p.goto("http://magpie.test/?view=usage" + tab);
          for (const [tab, box, note] of [["", "#stats .none", "#usageNote"], ["&tab=requests", "#ledWrap .led-none", "#ledNote"]]) {
            const what = tab ? "Requests" : "Usage";
            has.calls = 0, has.unread = true;
            await open(tab);
            const none = p.locator(box);
            await none.waitFor();
            const said = await p.evaluate(([s, file]) => t(s, { file }), [SAID, LOG]);
            assert(said.includes(LOG), said);
            if (lang !== "en") assert.notEqual(said, SAID.replace("{file}", LOG), "translated");
            assert.equal(await none.textContent(), said, what + " with nothing read");
            const out = await none.evaluate((e) => e.scrollWidth - e.clientWidth);
            assert(out <= 0, `${what}: the line runs ${out}px out of its box`);
            const figures = () => p.evaluate((led) => ({ cost: document.querySelector("#usageCost").textContent, sum: led ? document.querySelector("#ledSum").textContent : "" }), !!tab);
            const requests = (n) => p.evaluate((n) => t(n === 1 ? "{n} request" : "{n} requests", { n }), n);
            assert.deepEqual(await figures(), { cost: "—", sum: tab ? await requests("—") : "" }, what + " with nothing read");
            assert.equal(await p.locator("#usageCost").getAttribute("title"), said);
            await shot((tab ? "requests" : "usage") + "-unread");

            // some of it read: said under what there is
            has.calls = 3;
            await open(tab);
            await p.waitForFunction(([note, said]) => document.querySelector(note)?.textContent.startsWith(said + " "), [note, said]);
            assert.equal(await p.locator(box).count(), 0, what + " with calls shows them");
            const some = await figures();
            assert(some.cost.startsWith("$0.000") && (!tab || some.sum.startsWith(await requests(3))), what + " with calls read keeps their figures: " + JSON.stringify(some));

            // read whole
            has.unread = false;
            await open(tab);
            await p.waitForFunction((note) => document.querySelector(note)?.textContent, note);
            assert(!(await p.locator(note).textContent()).includes(said), what + " read whole says nothing of it");
            has.calls = 0;
            await open(tab);
            await none.waitFor();
            const today = await p.evaluate(() => t("No calls today."));
            assert((await none.textContent()).startsWith(today), what + " with no calls today: " + await none.textContent());
            const zero = await figures();
            assert(zero.cost.startsWith("$0.000") && (!tab || zero.sum === await requests(0)), what + " read whole has a real 0: " + JSON.stringify(zero));
          }
          assert.deepEqual(errors, []);
        } finally { await context.close(); }
      });
    }
  });

  test(`${engine}: the tray panel's Usage tab says so too`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) await t.test(lang, async () => {
      const context = await browser.newContext({ viewport: { width: 420, height: 560 }, reducedMotion: "reduce" });
      try {
        const p = await context.newPage();
        p.setDefaultTimeout(10000);
        p.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(p, engine, errors);
        const has = { calls: 0, unread: true };
        await p.route("**/*", serve(lang, has));
        await p.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "stats"); } catch {} });
        const none = p.locator("#panelUsage .pu-none"), note = p.locator("#panelUsage .usage-note");
        const open = async () => {
          await p.goto("http://magpie.test/?mode=panel");
          await (has.calls ? p.locator("#panelUsage .pu-tot") : none).waitFor();
          return p.evaluate(([s, file]) => ({ said: t(s, { file }), always: t("Calls through magpie or not; local rejections excluded from totals.") }), [SAID, LOG]);
        };
        const { said, always } = await open();
        assert.equal(await none.textContent(), said, "with nothing read");
        assert.equal(await note.textContent(), always);
        const out = await none.evaluate((e) => e.scrollWidth - e.clientWidth);
        assert(out <= 0, `the line runs ${out}px out of its box`);
        if (process.env.ARTIFACT_DIR) await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-420-panel-unread.png`) });
        has.calls = 3; // some of it read
        await open();
        assert.equal(await note.textContent(), said + " " + always);
        has.unread = false; // read whole
        await open();
        assert.equal(await note.textContent(), always);
        has.calls = 0;
        await open();
        assert((await none.textContent()).startsWith(await p.evaluate(() => t("No requests today"))), await none.textContent());
        assert.deepEqual(errors, []);
      } finally { await context.close(); }
    });
  });

  test(`${engine}: a provider's card with another's on it has no 0 requests either`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const p = await browser.newPage({ viewport: { width: 980, height: 640 }, reducedMotion: "reduce" });
    p.setDefaultTimeout(10000);
    p.setDefaultNavigationTimeout(60000);
    const has = { calls: 0, unread: true, bound: true };
    await p.route("**/*", serve("en", has));
    const row = p.locator('#subscriptionUsage > [data-provider="relay"] > .quota-spend');
    for (const [unread, want] of [[true, "—"], [false, "0"]]) {
      has.unread = unread;
      await p.goto("http://magpie.test/?view=usage");
      await row.waitFor();
      assert.equal(await row.locator("b").textContent(), want, unread ? "with nothing read" : "read whole");
    }
  });

  test(`${engine}: a gateway key's own page has no figure for a log not read, not a 0`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const html = await fs.readFile(path.resolve(__dirname, "../../gateway/keypage.html"), "utf8");
    for (const lang of LANGS) await t.test(lang, async () => {
      const context = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: lang });
      try {
        const p = await context.newPage();
        const errors = [];
        p.on("pageerror", (e) => errors.push(e.message));
        const has = { calls: 0, unread: true };
        await p.route("**/*", (route) => {
          const at = new URL(route.request().url()).pathname, u = sums(has.calls);
          if (at === "/me") return route.fulfill({ contentType: "text/html; charset=utf-8", body: html });
          if (at === "/v1/magpie/me") return route.fulfill({ json: { name: "Alice", readOnly: false, version: "dev", unread: has.unread, usage: { today: u, "7d": u, "30d": u },
            topModels: has.calls ? [{ id: "m1", ...u }] : [], models: [{ id: "plan/m1", label: "m1" }], limits: [] } });
          return route.fulfill({ status: 404, body: "" });
        });
        await p.goto("http://gw.test:3999/me");
        await p.fill("#key", "sk-magpie-alice-0123456789");
        await p.click("#go");
        const see = async () => {
          await p.locator("#info").waitFor();
          return { figures: await p.locator("#stats .v").allTextContents(), said: await p.locator("#usageUnread").isVisible(), top: await p.locator("#top li").allTextContents() };
        };
        assert.deepEqual(await see(), { figures: ["—", "—", "—"], said: true, top: ["—"] }, "with nothing read");
        assert.equal(await p.locator("#usageUnread").textContent(), await p.evaluate(() => t("useUnread")));
        assert.doesNotMatch(await p.locator("#stats").textContent(), /(?<!\d)0/); // "30 days" has one
        assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "it runs out sideways");
        if (process.env.ARTIFACT_DIR) await p.locator("#stats").evaluate((e) => e.scrollIntoView({ block: "center" })).then(() => p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-390-key-page-unread.png`) }));
        has.calls = 3; // some of it read: 1560 tokens, 1.6K by language
        await p.reload();
        const some = await see();
        assert.ok(some.said && some.figures.every((f) => /^1(.?560$|.6)/.test(f)) && some.top.length === 1 && some.top[0].startsWith("m1"), JSON.stringify(some));
        has.calls = 0, has.unread = false; // read whole
        await p.reload();
        const none = await see();
        assert.deepEqual([none.figures, none.said], [["0", "0", "0"], false]);
        assert.deepEqual(none.top, [await p.evaluate(() => t("none"))]);
        assert.deepEqual(errors, []);
      } finally { await context.close(); }
    });
  });
}
