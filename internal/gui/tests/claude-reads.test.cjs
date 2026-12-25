// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings → Usage → Advanced → Claude allowance (WhiCCX on X):
// Claude's allowance read only when the user asks, the others by
// themselves. The row is there with a Claude account while Allowance reads
// is at Automatic, and at no other time; When I ask posts
// settings/quota-reads {claude:"asked"} and is drawn chosen, a save of
// another setting keeps it, Automatic takes it back; the row fits a narrow
// window and no click moves the page. Every language; no backend, the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openPart, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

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
    claudeUsers: ["a@example.com"],
    ...over,
  };
}

function server(lang, posts, over = {}) {
  let cur = settingsPayload({ lang, ...over });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx });
    if (url.pathname === "/api/settings/quota-reads") {
      const body = req.postDataJSON();
      posts.push(body);
      if ("reads" in body) cur = { ...cur, quotaReads: body.reads || undefined };
      if ("claude" in body) cur = { ...cur, claudeReads: body.claude || undefined };
      return json(cur);
    }
    if (url.pathname === "/api/settings") {
      // the save of every other setting leaves this one as it is (api.go)
      if (req.method() === "POST") cur = { ...cur, ...req.postDataJSON(), quotaReads: cur.quotaReads, claudeReads: cur.claudeReads };
      return json(cur);
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = (page) => page.locator("#view-settings").evaluate((v) => v.scrollTop);

async function opened(browser, t, width, serve) {
  const context = await browser.newContext({ viewport: { width, height: 560 }, reducedMotion: "reduce", colorScheme: "light" });
  t.after(() => context.close());
  const page = await context.newPage(), errors = [];
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve);
  await page.goto("http://magpie.test/?view=usage");
  await page.locator("#prefs").click();
  await openPart(page, "usage");
  await page.locator("#usageMore").evaluate((d) => { d.open = true; });
  await page.locator("#quotaReadsSegs .opt").first().waitFor();
  return { page, errors };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": Claude's allowance read only when asked", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());

    for (const [lang, name, auto, asked] of [
      ["en", "Claude allowance", "Automatic", "When I ask"],
      ["zh", "Claude 额度刷新", "自动", "仅手动"],
      ["zh-TW", "Claude 額度重新整理", "自動", "僅手動"],
      ["ja", "Claude の利用枠の読み込み", "自動", "手動のみ"],
      ["de", "Claude-Kontingent", "Automatisch", "Nur auf Anfrage"],
    ]) {
      for (const width of [980, 360]) {
        await t.test(lang + " " + width, async (t) => {
          const posts = [];
          const { page, errors } = await opened(browser, t, width, server(lang, posts));
          const row = page.locator("#claudeReadsRow"), opts = row.locator(".opt");
          await opts.first().waitFor();
          assert.equal((await row.locator(".name").textContent()).trim(), name);
          assert.equal(await row.locator(".sub").count(), 0, "the row has a line of its own");
          assert.deepEqual((await opts.allTextContents()).map((s) => s.trim()), [auto, asked]);
          assert.equal(await opts.nth(0).evaluate((b) => b.classList.contains("on")), true, "Automatic by default");
          await reach(page, opts.nth(1));
          const fit = await row.evaluate((r) => ({
            segs: r.querySelector("#claudeReadsSegs").getBoundingClientRect().right,
            name: [r.querySelector(".name").scrollWidth, r.querySelector(".name").clientWidth],
            vw: document.documentElement.clientWidth, page: document.scrollingElement.scrollWidth,
          }));
          assert(fit.segs <= fit.vw + 0.5 && fit.page <= fit.vw && fit.name[0] <= fit.name[1] + 1, "the row doesn't fit: " + JSON.stringify(fit));
          if (process.env.ARTIFACT_DIR) {
            await page.mouse.wheel(0, 240); // the whole row in the picture; a scroll that isn't the reader's is put back
            await page.waitForTimeout(300);
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-claude-reads-${lang}-${width}.png`) });
          }

          const before = await view(page);
          await opts.nth(1).click();
          await page.waitForFunction(() => document.querySelectorAll("#claudeReadsSegs .opt")[1]?.classList.contains("on"));
          assert.deepEqual(posts, [{ claude: "asked" }]);
          assert.equal(await page.locator("#quotaReadsSegs .opt").nth(0).evaluate((b) => b.classList.contains("on")), true,
            "the others' choice moved with it");
          assert.equal(await view(page), before, "When I ask moved the page");
          await page.locator("#currencySegs .opt").nth(1).evaluate((b) => b.click());
          await page.waitForTimeout(300);
          assert.equal(await opts.nth(1).evaluate((b) => b.classList.contains("on")), true, "a save of another setting put Automatic back");
          await opts.nth(0).click();
          await page.waitForFunction(() => document.querySelectorAll("#claudeReadsSegs .opt")[0]?.classList.contains("on"));
          assert.deepEqual(posts.at(-1), { claude: "" });

          // every allowance only when asked: nothing left for the row to say
          await page.locator("#quotaReadsSegs .opt").nth(1).evaluate((b) => b.click());
          await row.waitFor({ state: "hidden" });
          await page.locator("#quotaReadsSegs .opt").nth(0).evaluate((b) => b.click());
          await row.waitFor({ state: "visible" });
          assert.deepEqual(errors, []);
        });
      }
    }

    await t.test("no Claude account", async (t) => {
      const { page, errors } = await opened(browser, t, 980, server("en", [], { claudeUsers: undefined }));
      await page.locator("#quotaEveryRow").waitFor();
      assert.equal(await page.locator("#claudeReadsRow").isVisible(), false, "a row about Claude with no Claude account");
      assert.deepEqual(errors, []);
    });
  });
}
