// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings › Usage › Advanced › Background refresh (Axel Burks on Discord):
// how often magpie reads the allowances by itself, Off (the default), 5,
// 10, 15, 20 or 30 minutes, picked from the app's menu and posted to
// settings/quota-every; the fold is open when it is on, and the row isn't
// there while allowances are read only when asked. With it on, the tray
// panel's Allowances opened ask for what was read last (?open=1), shown at
// once, and Refresh still reads them now (&all=1); with it off, opening
// asks as before (#1588). Chromium and WebKit, every language, a narrow
// window; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

function settingsPayload(over) {
  return {
    theme: "light", lang: "en", tray: "panel", quotaLeft: false, currency: "usd",
    dock: false, dockWindow: false, proxy: "", redact: false, redactPersonal: false, redactWords: [],
    codexWarmup: "", claudeWarmup: "", codexWarmAt: "", claudeWarmAt: "", workbuddyCheckin: false, noStats: false,
    trayUsage: "", trayUsages: [], trayUsageEvery: 3, vision: "", imageGen: "",
    version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", login: false,
    visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    ...over,
  };
}

function server(lang, over, posts, reads) {
  let cur = settingsPayload({ lang, ...over });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: cur, fx: cur.fx });
    if (url.pathname === "/api/settings/quota-every") {
      const body = req.postDataJSON();
      posts.push(body);
      cur = { ...cur, quotaEvery: body.every || undefined };
      return json(cur);
    }
    if (url.pathname === "/api/settings") {
      // the save of every other setting leaves this one as it is (api.go)
      if (req.method() === "POST") cur = { ...cur, ...req.postDataJSON(), quotaEvery: cur.quotaEvery };
      return json(cur);
    }
    if (url.pathname === "/api/usage/quotas") {
      reads.push(url.search);
      return json([{ provider: "codex", name: "Codex", user: "a@example.com", plan: "plus",
        windows: [{ name: "5 hours", used: 40, resetsAt: "2030-01-01T00:00:00Z" }] }]);
    }
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, input: 100, output: 10, cost: 0.01, series: [], agents: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function newPage(browser, t, width, lang, over, posts, reads) {
  const context = await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" });
  t.after(() => context.close());
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, over, posts, reads));
  return { page, errors };
}

async function openUsagePrefs(page) {
  await page.goto("http://magpie.test/?view=usage");
  await page.locator("#prefs").click();
  await openPart(page, "usage");
  await page.locator("#quotaEveryPick .proto").waitFor({ state: "attached" });
}

const LANGS = [
  ["en", "Background refresh", "Off", (n) => n + " min"],
  ["zh", "后台刷新额度", "关闭", (n) => n + " 分钟"],
  ["zh-TW", "背景重新整理額度", "關閉", (n) => n + " 分鐘"],
  ["ja", "バックグラウンド更新", "オフ", (n) => n + " 分"],
  ["de", "Im Hintergrund abrufen", "Aus", (n) => n + " min"],
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Background refresh, under Advanced, off by default", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    for (const [lang, name, off, min] of LANGS) {
      for (const width of [900, 360]) {
        await t.test(lang + " " + width, async (t) => {
          const posts = [], reads = [];
          const { page, errors } = await newPage(browser, t, width, lang, {}, posts, reads);
          await openUsagePrefs(page);
          const row = page.locator("#usageMore #quotaEveryRow");
          assert.equal(await page.locator("#usageMore").evaluate((d) => d.open), false, "Advanced folded while it is off");
          await page.locator("#usageMore > summary").click();
          assert.equal((await row.locator(".name").textContent()).trim(), name);
          assert.equal(await row.locator(".sub").count(), 0, "no second line");
          const pill = row.locator("#quotaEveryPick .proto");
          assert.equal((await pill.textContent()).trim(), off);
          assert.equal(await row.locator("select").count(), 0, "no native select");

          await reach(page, pill);
          const fit = await row.evaluate((r) => ({
            right: r.querySelector("#quotaEveryPick").getBoundingClientRect().right,
            vw: document.documentElement.clientWidth,
            sideways: document.scrollingElement.scrollWidth > document.documentElement.clientWidth,
          }));
          assert(fit.right <= fit.vw + 0.5, "the pick runs out of the window: " + JSON.stringify(fit));
          assert.equal(fit.sideways, false, "the page scrolls sideways");

          await pill.click();
          const items = page.locator(".proto-menu .pm-item .pm-name");
          await items.first().waitFor();
          assert.deepEqual((await items.allTextContents()).map((s) => s.trim()), [off, ...[5, 10, 15, 20, 30].map(min)]);
          assert.equal((await page.locator(".proto-menu .pm-head").textContent()).trim(), name);
          await page.locator(".proto-menu .pm-item").nth(3).click();
          await page.waitForFunction(() => document.querySelector("#quotaEveryPick .proto")?.classList.contains("set"));
          assert.deepEqual(posts, [{ every: 15 }]);
          assert.equal((await row.locator("#quotaEveryPick .proto").textContent()).trim(), min(15));

          // another setting saved keeps it
          await page.locator("#currencySegs .opt").nth(1).evaluate((b) => b.click());
          await page.waitForTimeout(300);
          assert.equal((await row.locator("#quotaEveryPick .proto").textContent()).trim(), min(15), "a save of another setting put Off back");

          // picking the same again posts nothing; Off takes it back
          await row.locator("#quotaEveryPick .proto").click();
          await page.locator(".proto-menu .pm-item").nth(3).click();
          await row.locator("#quotaEveryPick .proto").click();
          await page.locator(".proto-menu .pm-item").first().click();
          await page.waitForFunction(() => !document.querySelector("#quotaEveryPick .proto")?.classList.contains("set"));
          assert.deepEqual(posts, [{ every: 15 }, { every: 0 }]);
          assert.deepEqual(errors, []);
          if (process.env.ARTIFACT_DIR && width === 360) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-quota-background-${lang}-${width}.png`) });
          }
        });
      }
    }

    await t.test("set: Advanced open; read only when asked: no row", async (t) => {
      let { page, errors } = await newPage(browser, t, 900, "en", { quotaEvery: 10 }, [], []);
      await openUsagePrefs(page);
      assert.equal(await page.locator("#usageMore").evaluate((d) => d.open), true, "Advanced folded with it on");
      assert.equal((await page.locator("#quotaEveryPick .proto").textContent()).trim(), "10 min");
      assert.deepEqual(errors, []);
      ({ page, errors } = await newPage(browser, t, 900, "en", { quotaEvery: 10, quotaReads: "asked" }, [], []));
      await openUsagePrefs(page);
      assert.equal(await page.locator("#quotaEveryRow").isHidden(), true, "the row is there with reads held");
      assert.deepEqual(errors, []);
    });
  });

  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: the tray panel's Allowances, background refresh on and off`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const every of [5, 0]) {
        const reads = [];
        const { page, errors } = await newPage(browser, t, 360, lang, { quotaEvery: every }, [], reads);
        await page.clock.install();
        await page.goto("http://magpie.test/?mode=panel");
        await page.locator(".pq-card").first().waitFor({ state: "attached" });
        const settle = () => page.waitForFunction(() => !quotasLoading);
        await settle();
        const tab = (v) => page.locator(`#ptabs [data-ptab="${v}"]`).click();
        const since = (n) => reads.slice(n);

        let n = reads.length;
        await tab("usage");
        await settle();
        assert.deepEqual(since(n), [every ? "?asked=1&open=1" : "?asked=1"], `opened, every ${every}: ${reads}`);
        // opened again at once: with it on, what was read last again
        // (served kept, cheap); off, nothing asked within 30s
        n = reads.length;
        await tab("agents");
        await tab("usage");
        await settle();
        assert.deepEqual(since(n).filter((q) => q.includes("asked")), every ? ["?asked=1&open=1"] : [], `reopened, every ${every}: ${reads}`);
        // Refresh reads now either way
        n = reads.length;
        await page.locator("#sync").click();
        await settle();
        assert.deepEqual(since(n), ["?asked=1&all=1"], `Refresh, every ${every}: ${reads}`);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the panel fits");
        assert.deepEqual(errors, []);
      }
    });
  }
}
