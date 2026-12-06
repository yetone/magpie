// The request list, the decision line and the request's story name a key by
// its provider too (#6982), once when the key is named as its provider. The
// stage and Accounts and keys head their keys with the provider already.
// Every request is a fixture, every asset local.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");
const assets = path.resolve(__dirname, "../assets");
const now = new Date().toISOString(), M = "gpt-6-astra";
const east = { id: "east#key", provider: "east", name: "Relay East", icon: "openai", who: "sk-4…ab10", kind: "key", model: M };
const west = { id: "west#key", provider: "west", name: "Relay West", icon: "openai", who: "sk-a…eb0c", kind: "key", model: M };
const attempt = (w, extra = {}) => ({ id: w.id, model: M, start: now, done: true, status: 200, ms: 900, ...extra });
function record(id, name, order, extra = {}) {
  return { id, seq: id, time: now, agent: "codex", model: name, provider: order[0].provider, done: true, status: 200, ms: 900, tokens: 1200,
    order, tries: [attempt(order[0])], ...extra };
}
const named = { ...east, who: "Team" }, fallback = { ...east, name: "" };
const account = { ...east, id: "claude#account", provider: "claude", name: "Claude", who: "me@example.test", kind: "account", agent: "claude" };
const provider = { ...east, id: "single", provider: "single", name: "Single provider", kind: "provider", who: "" };
const cases = [
  { route: record(1, "unnamed", [east, west], { left: [{ ...west, id: "west#left", who: "sk-z…1234", unlisted: true, barred: true }] }), label: "Relay East · sk-4…ab10", left: "Relay West · sk-z…1234" },
  { route: record(2, "answering", [east, west], { done: false, status: 0, tries: [attempt(west, { done: false, status: 0 })] }), label: "Relay West · sk-a…eb0c", pending: true, first: "Relay East · sk-4…ab10" },
  { route: record(3, "rerouted", [east, west], { tries: [attempt(east, { status: 503, fail: "busy" }), attempt(west)] }), label: "Relay West · sk-a…eb0c", first: "Relay East · sk-4…ab10" },
  { route: record(4, "kept-turn", [east, west], { affinity: { why: "order", last: west.id, turn: 2, at: now } }), label: "Relay East · sk-4…ab10", other: "Relay West · sk-a…eb0c" },
  { route: record(5, "named", [named, west]), label: "Relay East · Team" },
  { route: record(6, "provider-id", [fallback, west]), label: "east · sk-4…ab10" },
  { route: record(7, "account", [account]), label: "me@example.test" },
  { route: record(8, "provider", [provider]), label: "Single provider" },
  // a key the user named as its provider is named once
  { route: record(9, "same-name", [{ ...east, who: "Relay East" }]), label: "Relay East", once: true },
];
function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url()), json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return new Promise(() => {});
      return json({ mine: true, now, seq: cases.length, totals: { requests: cases.length, rerouted: 1, errors: 0 }, routes: cases.map((c) => c.route) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return r.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try { await r.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] }); }
    catch { await r.fulfill({ status: 404, body: "" }); }
  };
}
async function press(page, row) {
  const list = page.locator(".rt-reqs");
  await reach(page, list);
  const view = await list.boundingBox();
  await page.mouse.move(view.x + view.width / 2, view.y + view.height / 2);
  for (let i = 0; i < 80; i++) {
    const box = await row.boundingBox();
    if (box.y >= view.y && box.y + box.height <= view.y + view.height) break;
    await page.mouse.wheel(0, box.y < view.y ? -20 : 20);
    await page.waitForTimeout(40);
  }
  await row.click();
}
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: keys keep their providers in request rows, decisions and stories`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [1100, 420]) await t.test(`${lang} ${width}px`, async () => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      try {
        const page = await context.newPage(), errors = [];
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-req").nth(cases.length - 1).waitFor();
        for (const c of cases) {
          const where = `${engine} ${lang} ${width} ${c.route.model}`;
          const row = page.locator(".rt-req").filter({ has: page.locator(".asked .m", { hasText: new RegExp(`^${c.route.model}$`) }) });
          const said = (await row.locator(".said").textContent()).trim();
          if (c.pending) assert.ok(said.includes(c.label + " · " + M), `${where}: pending row says ${said}`);
          else assert.equal(said, c.label + " · " + M, where);
          await press(page, row);
          await page.waitForFunction((model) => document.querySelector(".rt-steps")?.textContent.includes(model), c.route.model);
          await page.waitForFunction((name) => document.querySelector(".rt-cap")?.textContent.includes(name), c.first || c.label, { timeout: 10000 }).catch(async (error) => {
            throw new Error(`${where}: decision did not settle: ${await page.locator(".rt-cap").textContent()}`, { cause: error });
          });
          const cap = await page.locator(".rt-cap").textContent(), story = await page.locator(".rt-steps").textContent();
          assert.ok(cap.includes(c.first || c.label), `${where}: decision says ${cap}`);
          assert.ok(story.includes(c.label), `${where}: story says ${story}`);
          if (c.once) assert.ok(!(cap + story).includes(c.label + " · " + c.label), `${where}: named once in ${cap} ${story}`);
          if (c.left) assert.ok(story.includes(c.left), `${where}: skipped key keeps its provider`);
          if (c.other) assert.ok(story.includes(c.other), `${where}: the previous key keeps its provider in ${story}`);
          if (c.route.model === "unnamed") {
            const stage = page.locator(".rt-accts > li").filter({ has: page.locator('b .who', { hasText: /^sk-4…ab10$/ }) }).first();
            assert.equal(await stage.locator("b .prov").textContent(), "Relay East", `${where}: the stage still names its provider once`);
          }
        }
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), `${engine} ${lang} ${width}: fits`);
        assert.deepEqual(errors, []);
      } finally { await context.close(); }
    });
  });
}
