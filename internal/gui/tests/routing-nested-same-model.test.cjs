// Run with Node's test runner and Playwright on the module path; see README.md.
// abcd___1 on Discord: groups A and B each have the same relay model, on
// accounts of their own, and a Drain group has A then B. The gateway now
// keeps them two members (provider/group.go viaHolds), and the live stage
// has each one's account under its own group: A's key under A, B's under
// B, in the group's order, not both at A's place because the model is the
// same. Both engines, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const now = new Date();
const M = "gpt-6-astra";
// B's key is first in the relay's own list, so a seat placed by the
// provider's order alone goes before A's
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: M, name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
  keyList: [{ id: "work", name: "Work key", masked: "w1", active: true, on: true }, { id: "mine", name: "My key", masked: "m1", active: false, on: true }],
};
const seat = (k, who, via, extra = {}) => ({ id: "relay#" + k, provider: "relay", name: "Relay", who, kind: "key", model: M, via, ...extra });
const grp = (id, name, members, routing = "") => ({ id, name, routing, members, ready: true, memberInfo: members.map((m) => ({ id: m, ready: true })), offers: [], shared: [] });
const groups = [grp("parent", "Parent", ["group/a", "group/b"], "drain"), grp("a", "Group A", ["relay/" + M]), grp("b", "Group B", ["relay/" + M])];

function route() {
  // A's key used up: B's is the one asked, A's is left at its cap
  const mine = seat("mine", "My key", ["a"], { capped: 100, used: 100 });
  const work = seat("work", "Work key", ["b"]);
  return { id: 1, seq: 1, time: new Date(now.getTime() - 1000).toISOString(), agent: "codex", model: "group/parent", provider: "relay", done: false,
    order: [work], left: [mine], tries: [{ id: work.id, model: M, start: now.toISOString(), done: false }],
    group: { id: "parent", name: "Parent", routing: "drain", members: ["relay/" + M, "relay/" + M], via: ["a", "b"],
      subs: [{ id: "a", name: "Group A", ref: "group/a", routing: "", in: "parent" }, { id: "b", name: "Group B", ref: "group/b", routing: "", in: "parent" }] } };
}

function serve(lang) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route()] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [{ id: "relay/" + M, name: M, providerName: "Relay", icon: "generic" }], groups, pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    test(`${engine} ${width}px: two groups with the same model each have their own key under them`, { timeout: 60000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (error) => errors.push(error.message));
      await page.route("**/*", serve("en"));
      await page.goto("http://magpie.test/?view=routing");
      await page.locator(".rt-accts li.rt-sub").nth(1).waitFor();
      await page.locator(".rt-accts > li[title]:not(.rt-sub)").nth(1).waitFor();
      if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `nested-same-model-${engine}-${width}.png`) });
      // the stage top to bottom: each heading, then the keys under it
      const rows = await page.locator(".rt-accts > li").evaluateAll((ls) => ls.filter((li) => li.classList.contains("rt-sub") || li.hasAttribute("title"))
        .map((li) => li.classList.contains("rt-sub") ? "# " + (li.querySelector(":scope > b")?.textContent || "").trim() : (li.querySelector(".who")?.textContent || "").trim()));
      const at = (s) => rows.indexOf(s);
      assert.ok(at("# Group A") >= 0 && at("# Group B") >= 0, `both groups head their rows: ${JSON.stringify(rows)}`);
      assert.ok(at("# Group A") < at("My key") && at("My key") < at("# Group B") && at("# Group B") < at("Work key"),
        `A's key under A, B's under B, in the group's order: ${JSON.stringify(rows)}`);
      assert.deepEqual(errors, []);
    });
  }
}
