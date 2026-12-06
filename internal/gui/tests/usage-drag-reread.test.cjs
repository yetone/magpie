// Run with Node's test runner and Playwright on the module path; see README.md.
// A Usage card held in a drag while the allowances are read again (Emin on
// Discord: "linux上的用量卡片好像不能调整卡片位置了"). Their Linux magpie
// shows a Remote magpie's Claude Code card beside ZCode and Qoder CN, and
// the page reads the allowances again every few seconds (X-Magpie-Reading
// while an account's read is under way, #959; a remote's take seconds).
// Each read drew the cards anew, emptying the list before asking whether a
// card was held, so the held card left the page, the drag ended where it
// was, and letting go saved nothing. Now a read during a drag is drawn
// once the card is let go. Chromium and WebKit, English and Chinese; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const H = 3600e3;
const iso = (ms) => new Date(ms).toISOString();
function fixtures(now, used) {
  const w = (name, u, h) => ({ name, used: u, resetsAt: iso(now + h * H) });
  return [
    { provider: "office/claude", name: "Claude Code · Remote magpie", icon: "claude-color", plan: "Max", user: "c@example.com", from: "Remote magpie", kind: "subscription", readAt: iso(now), windows: [w("5 hours", used, 3), w("7 days", 40, 90)] },
    { provider: "zcode", name: "ZCode", icon: "zai", plan: "GLM Coding Pro", windows: [w("5 hours", 5, 2), w("Weekly", 15, 50), w("MCP · month", 2, 300)] },
    { provider: "qoder-cn", name: "Qoder CN", icon: "qoder", windows: [w("Monthly", 20, 300)] },
  ];
}

function serve(lang, settings, saved, reads, quotas) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, headers) => route.fulfill({ json: data, headers });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (url.pathname === "/api/settings") return json(settings);
    if (url.pathname === "/api/usage/arrange") {
      const { order } = route.request().postDataJSON();
      saved.push(order);
      settings.usageOrder = order;
      return json(settings);
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    // a read under way: the page asks again 1.5s later
    if (url.pathname === "/api/usage/quotas") { reads.push(Date.now()); return json(quotas(), { "X-Magpie-Reading": "1" }); }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a Usage card held while the allowances are read again still moves`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const settings = { theme: "light", lang, tray: "panel", currency: "usd" };
      const saved = [], reads = [], errors = [];
      let used = 12;
      const page = await (await browser.newContext({ viewport: { width: 1100, height: 700 } })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, settings, saved, reads, () => fixtures(Date.now(), used)));
      await page.goto("http://magpie.test/?view=usage");
      const card = (key) => page.locator(`#subscriptionUsage > [data-key="${key}"]`);
      await card("qoder-cn").locator(".us-handle").waitFor();
      await page.waitForTimeout(500);
      const keys = () => page.evaluate(() => [...document.querySelectorAll("#subscriptionUsage > .subscription-card")].map((c) => c.dataset.key));
      assert.deepEqual(await keys(), ["office/claude", "zcode", "qoder-cn"]);

      // Qoder CN's logo held over ZCode's card across a read or two
      const h = await card("qoder-cn").locator(".us-handle").boundingBox(), to = await card("zcode").boundingBox();
      await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2);
      await page.mouse.down();
      const ex = to.x + to.width / 2, ey = to.y + 20;
      for (let i = 1; i <= 12; i++) await page.mouse.move(h.x + (ex - h.x) * i / 12, h.y + (ey - h.y) * i / 12);
      used = 83;
      const n = reads.length;
      const t0 = Date.now();
      while (reads.length <= n && Date.now() - t0 < 6000) await page.waitForTimeout(100);
      assert.ok(reads.length > n, "the allowances were read again while the card was held");
      await page.waitForTimeout(300);
      assert.ok(await page.evaluate(() => !!document.querySelector('#subscriptionUsage > [data-key="qoder-cn"].dragging')), "the held card stays held through the read");
      assert.equal(await page.locator("#subscriptionUsage > .drag-slot").count(), 1, "its slot still shows");
      assert.ok(!/83/.test(await card("office/claude").textContent()), "the read waits for the card to be let go");
      await page.mouse.move(ex + 2, ey + 1);
      await page.mouse.up();
      await page.waitForTimeout(400);
      assert.equal(saved.length, 1, "letting go saves the order");
      assert.equal(saved[0].indexOf("qoder-cn") < saved[0].indexOf("zcode"), true, `Qoder CN before ZCode: ${saved[0]}`);
      assert.deepEqual(await keys(), saved[0].filter((k) => ["office/claude", "zcode", "qoder-cn"].includes(k)));
      // what was read while it was held is drawn once it is let go
      await page.waitForFunction(() => /83/.test(document.querySelector('#subscriptionUsage > [data-key="office/claude"]')?.textContent || ""));
      assert.equal(await page.locator("#subscriptionUsage > .subscription-card.dragging, #subscriptionUsage > .drag-slot").count(), 0);
      assert.deepEqual(errors, []);
    });
  }
}
