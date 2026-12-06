// Run with Node's test runner and Playwright on the module path; see README.md.
// #7337: a Manual group keeps a saved member whose provider stopped listing
// its model. Its card marks that member as unavailable with words and a
// strike-through, not dimming alone, and the selected unavailable member
// says why in both its visible label and its title. The saved selection
// stays until another member is chosen.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [
  { id: "relay/current", name: "Current", providerName: "Relay", icon: "generic" },
];
const words = {
  en: { unavailable: "no provider serves it now", reason: "No provider serves", selected: "Every request goes to" },
  zh: { unavailable: "当前没有提供商可用", reason: "现在没有供应商提供", selected: "所有请求都发给" },
  "zh-TW": { unavailable: "目前沒有供應商可用", reason: "現在沒有供應商提供", selected: "所有請求都發給" },
  ja: { unavailable: "現在使えるプロバイダーなし", reason: "提供しているプロバイダはない", selected: "すべてのリクエストを" },
  de: { unavailable: "derzeit von keinem Anbieter bedient", reason: "Derzeit stellt kein Anbieter", selected: "Jede Anfrage geht an" },
};

function groupsOf(pick) {
  const members = ["relay/retired", "relay/current"];
  return {
    models,
    pools: [],
    groups: [{
      id: "manual",
      name: "Manual",
      members,
      routing: "manual",
      pick,
      picked: pick,
      ready: true,
      memberInfo: [
        { id: members[0], ready: false, provider: "relay", name: "Relay", model: "Retired" },
        { id: members[1], ready: true, provider: "relay", name: "Relay", model: "Current" },
      ],
    }],
  };
}

function serve(lang, posts) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let pick = "relay/retired";
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groupsOf(pick));
    if (url.pathname.startsWith("/api/groups/")) {
      const body = JSON.parse(req.postData() || "{}");
      posts.push({ path: url.pathname, body });
      if (body.pick) pick = body.pick;
      return json(groupsOf(pick));
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: an unavailable Manual member is named and kept`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 440, height: 900 }, reducedMotion: "reduce" })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await page.goto("http://magpie.test/?view=groups");

      const card = page.locator('.rt-group[data-id="manual"]');
      await card.waitFor();
      const old = card.locator('.rt-pick[data-member="relay/retired"]');
      const current = card.locator('.rt-pick[data-member="relay/current"]');
      assert.equal(await old.getAttribute("aria-checked"), "true");
      for (const name of ["on", "off"]) assert.equal(await old.evaluate((x, c) => x.classList.contains(c), name), true, name);
      assert.equal((await old.locator(".rt-pick-unavailable").textContent()).trim(), w.unavailable);
      const title = await old.getAttribute("title");
      assert(title.includes(w.reason) && title.includes("relay/retired") && title.includes(w.selected), title);
      assert.equal(await old.locator(".n").evaluate((x) => getComputedStyle(x).textDecorationLine), "line-through");
      assert((await old.locator(".ic").evaluate((x) => getComputedStyle(x).filter)).includes("grayscale"));
      assert.equal(await current.evaluate((x) => x.classList.contains("off")), false);
      assert.equal(await current.locator(".rt-pick-unavailable").count(), 0);
      assert.equal(await current.getAttribute("aria-checked"), "false");

      await current.click();
      await page.waitForFunction(() => document.querySelector('.rt-pick[data-member="relay/current"]')?.getAttribute("aria-checked") === "true");
      const saved = posts.find((p) => p.path === "/api/groups/save");
      assert(saved, "choosing a replacement saved the group");
      assert.equal(saved.body.pick, "relay/current");
      assert.deepEqual(saved.body.members, ["relay/retired", "relay/current"]);
      assert.equal(await old.getAttribute("aria-checked"), "false");
      assert.equal((await old.locator(".rt-pick-unavailable").textContent()).trim(), w.unavailable);
      assert.deepEqual(errors, []);
    });
  }
}
