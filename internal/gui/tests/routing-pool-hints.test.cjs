// The multi-account/key pickers explain the option hovered or reached by
// keyboard, without selecting it. The same settings hint card must stay
// within the window, leave clicks through and keep account names separate.
// All API traffic is local fixtures; no running gateway or account is used.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const plugin = { id: "example/by-load", plugin: "example", name: "by-load" };
const keyHint = "Quota first: keys that suit the request go first — one made for the model's own API — then in their order. One resting after a failure goes last.";

function fixture(lang, theme, web, posts) {
  const pools = [
    { provider: "codex", name: "ChatGPT", icon: "generic", kind: "account", who: ["first@example.test", "second@example.test", "third@example.test"], routing: "pace-drain", affinity: "", sink: false },
    { provider: "relay", name: "Relay", icon: "generic", kind: "key", protocol: "responses", who: ["key-one", "key-two"], routing: "removed/route", affinity: "", sink: false },
  ];
  const groups = () => ({ models: [], groups: [], pools, jsRoutings: [plugin] });
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/update") return json({ current: "0.1.1", latest: "0.1.1", state: "current" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme }, jsRoutings: [plugin] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (req.method() === "POST" && url.pathname.startsWith("/api/provider/")) {
      const body = JSON.parse(req.postData());
      posts.push({ path: url.pathname, body });
      const p = pools.find((p) => p.provider === body.id);
      if (url.pathname === "/api/provider/route") p.routing = body.routing;
      if (url.pathname === "/api/provider/affinity") p.affinity = body.affinity;
      if (url.pathname === "/api/provider/sink") p.sink = body.sink;
      return json({ ok: true });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = url.pathname === "/plugins/routing/client.js" && process.env.MAGPIE_ROUTING_CLIENT
      ? process.env.MAGPIE_ROUTING_CLIENT : path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function shows(page, text) {
  try {
    await page.waitForFunction((want) => {
      const tip = document.querySelector(".set-hint.on:not([hidden])");
      return tip?.textContent.trim() === want;
    }, text);
  } catch {
    const actual = await page.locator(".set-hint").evaluate((e) => ({ hidden: e.hidden, on: e.classList.contains("on"), text: e.textContent }));
    if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, "hint-failure.png") });
    assert.fail(`the hovered/focused option has no matching explanation bubble: ${text}; actual: ${JSON.stringify(actual)}`);
  }
}

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
  for (const [width, theme, web] of [[1100, "light", false], [420, "dark", true]]) {
    test(`${engine} ${lang} ${width}px: pool options explain without saving`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      const context = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const posts = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await context.route("**/*", fixture(lang, theme, web, posts));
      await page.goto("http://magpie.test/?view=groups");
      const pool = page.locator('.rt-pool[data-provider="codex"]');
      await pool.waitFor();
      // The existing provider-editor words are the source of truth, including
      // plugin explanations; assert the rendered bubble against those words.
      const expected = await page.evaluate(() => ({
        route: Object.fromEntries([...ROUTINGS.map(([id, , words]) => [id, t(words)]), ...jsRoutings().map(([id, , words]) => [id, words])]),
        affinity: Object.fromEntries(STAYS.map(([id, , words]) => [id, t(words)])),
        sink: Object.fromEntries(SINKS.map(([on, , words]) => [on ? "sink" : "", t(words)])),
      }));
      const tip = page.locator(".set-hint.on:not([hidden])");
      const selected = async () => pool.locator('.opt[aria-pressed="true"]').evaluateAll((bs) => bs.map((b) => b.dataset.seg));
      assert.deepEqual(await selected(), ["pace-drain", "", ""]);
      assert.equal(await pool.getAttribute("title"), null);
      assert.equal(await pool.locator(".nm").getAttribute("title"), "first@example.test, second@example.test, third@example.test");

      for (const [field, words] of Object.entries(expected)) {
        const picker = pool.locator(".segs").nth(["route", "affinity", "sink"].indexOf(field));
        await reach(page, picker);
        for (const b of await picker.locator(".opt").all()) {
          const id = await b.getAttribute("data-seg"), text = words[id];
          assert.ok(text, `${field}/${id} has existing explanation text`);
          const before = await pool.boundingBox();
          await b.hover();
          await shows(page, text);
          assert.deepEqual(await pool.boundingBox(), before, "showing a bubble must not move the row");
          assert.equal(await tip.evaluate((e) => getComputedStyle(e).pointerEvents), "none", "the bubble leaves clicks through");
          const box = await tip.boundingBox();
          assert.ok(box.x >= 15 && box.x + box.width <= width - 15 && box.y >= 0 && box.y + box.height <= 1000,
            `bubble must fit inside the viewport: ${JSON.stringify(box)}`);
          assert.equal(await b.evaluate((e) => document.getElementById(e.getAttribute("aria-describedby"))?.textContent), text,
            "each option has its own accessible description");
          assert.equal(await b.getAttribute("title"), null, "no competing native account-list tooltip");
        }
        // Tab reaches an unselected option and describes it without clicking.
        await page.mouse.move(1, 1);
        await picker.locator(".opt").first().focus();
        await page.keyboard.press(engine === "webkit" ? "Alt+Tab" : "Tab");
        const focused = page.locator(":focus");
        assert.equal(await picker.evaluate((e) => e.contains(document.activeElement)), true, "Tab stays in this picker");
        const id = await focused.getAttribute("data-seg");
        assert.ok(words[id], "keyboard focus remains on an option of this picker");
        await shows(page, words[id]);
        const focusedElement = await focused.elementHandle();
        await page.keyboard.press("Escape");
        await page.locator(".set-hint").waitFor({ state: "hidden" });
        if (web && width <= 760) {
          // The existing phone-page Escape shortcut returns to Routing.
          await page.locator('#view-routing:not([hidden])').waitFor();
          await page.evaluate(() => show("groups"));
          await pool.waitFor();
        } else {
          assert.equal(await page.evaluate((e) => e === document.activeElement, focusedElement), true,
            "Escape keeps focus on the option");
        }
      }
      assert.deepEqual(await selected(), ["pace-drain", "", ""]);
      assert.deepEqual(posts, [], "hover, keyboard focus and Escape save nothing");
      await page.mouse.move(1, 1);
      await page.locator(".set-hint").waitFor({ state: "hidden" });

      const keys = page.locator('.rt-pool[data-provider="relay"]');
      const smart = keys.locator('.segs').first().locator('.opt[data-seg=""]');
      await reach(page, keys.locator(".segs").first());
      await smart.hover();
      await shows(page, await page.evaluate((s) => t(s), keyHint));
      const missing = keys.locator('.opt[data-seg="removed/route"]');
      await missing.hover();
      await shows(page, await page.evaluate(() => jsRoutings("removed/route").find(([id]) => id === "removed/route")[2]));
      const ids = await page.locator('.rt-pool [id]').evaluateAll((es) => es.map((e) => e.id));
      assert.equal(new Set(ids).size, ids.length, "different pools and fields have distinct description IDs");
      assert.deepEqual(posts, []);

      // A bubble stays transparent to the real click. Saves still target only
      // the picked field, and the next render has explanations too.
      const order = pool.locator('.opt[data-seg="order"]');
      await reach(page, order);
      await order.hover();
      await shows(page, expected.route.order);
      if (process.env.ARTIFACT_DIR && lang === "zh") {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-routing-hint.png`) });
      }
      const pick = async (button, endpoint, keyboard = false) => {
        const saved = page.waitForResponse((r) => new URL(r.url()).pathname === endpoint && r.request().method() === "POST");
        if (keyboard) { await button.focus(); await page.keyboard.press("Enter"); }
        else await button.click();
        assert.equal((await saved).status(), 200);
      };
      await pick(order, "/api/provider/route");
      await pick(pool.locator('.opt[data-seg="session"]'), "/api/provider/affinity", true);
      await pick(pool.locator('.opt[data-seg="sink"]'), "/api/provider/sink");
      assert.deepEqual(posts, [
        { path: "/api/provider/route", body: { id: "codex", routing: "order" } },
        { path: "/api/provider/affinity", body: { id: "codex", affinity: "session" } },
        { path: "/api/provider/sink", body: { id: "codex", sink: true } },
      ]);
      assert.deepEqual(await pool.locator(".expl:not([hidden])").allTextContents(),
        [expected.route.order, expected.affinity.session, expected.sink.sink], "the row's current descriptions follow saved choices");
      assert.deepEqual(errors, []);
      // A fresh window reads the choices back, without aborting the old
      // window's background requests during a WebKit navigation.
      const reopened = await context.newPage();
      reopened.setDefaultTimeout(5000);
      reopened.setDefaultNavigationTimeout(60000);
      reopened.on("pageerror", (e) => errors.push(e.message));
      await reopened.goto("http://magpie.test/?view=groups");
      const nextPool = reopened.locator('.rt-pool[data-provider="codex"]');
      await nextPool.waitFor();
      assert.deepEqual(await nextPool.locator('.opt[aria-pressed="true"]').evaluateAll((bs) => bs.map((b) => b.dataset.seg)),
        ["order", "session", "sink"], "saved choices survive opening another window");
      const drain = nextPool.locator('.opt[data-seg="pace-drain"]');
      await reach(reopened, drain);
      await drain.hover();
      await shows(reopened, expected.route["pace-drain"]);
      assert.deepEqual(errors, []);
    });
  }
}
