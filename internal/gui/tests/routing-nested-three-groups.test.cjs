// Run with Node's test runner and Playwright on the module path; see README.md.
// abcd___1 on Discord: 总组 (in order) holds A组, B组 and C组, each with
// one ZCode account of its own (a1, b1, c1) on the same model. The
// gateway's trace has each account in order under its own group, and
// again in left as held by each other group, with that group's via
// (fallback.go planLevel). The stage took each row's via from the last
// of those, so in the order A, B, C it drew "C组" over a1 and b1 and
// "B组" over c1, with no A组; in C, B, A "A组" over c1 and b1. Each
// account is under its own group, in the group's order, both ways round.
// Both engines, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const now = new Date();
const M = "glm-5.3-flash";
const subs = { a: "A组", b: "B组", c: "C组" };
const user = { a: "a1", b: "b1", c: "c1" };
const seat = (g, extra = {}) => ({ id: "zcode@" + user[g], provider: "zcode", name: "ZCode", who: user[g], kind: "account", model: M, plan: "Start Plan", via: [g], ...extra });
const grp = (id, name, members, routing = "") => ({ id, name, routing, members, ready: true, memberInfo: members.map((m) => ({ id: m, ready: true })), offers: [], shared: [] });

// the route as the gateway traces it: in order each account by its own
// group; in left each one again, held by every other group in turn
function route(seq) {
  const left = seq.flatMap((g) => seq.filter((x) => x !== g).map((x) => seat(x, { held: true, heldBy: subs[g], via: [g] })));
  return { id: 1, seq: 1, time: new Date(now.getTime() - 1000).toISOString(), agent: "codex", model: "group/group", provider: "zcode", done: false,
    order: seq.map((g) => seat(g)), left, tries: [{ id: "zcode@" + user[seq[0]], model: M, start: now.toISOString(), done: false }],
    group: { id: "group", name: "总组", routing: "order", members: seq.map(() => "zcode/" + M), via: seq,
      subs: seq.map((g) => ({ id: g, name: subs[g], ref: "group/" + g, routing: "", in: "group" })) } };
}

function serve(seq) {
  const groups = [grp("group", "总组", seq.map((g) => "group/" + g), "order"), ...["a", "b", "c"].map((g) => ({ ...grp(g, subs[g], ["zcode/" + M]), accounts: ["zcode/" + user[g]] }))];
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang: "en", theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1 }, routes: [route(seq)] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [{ id: "zcode/" + M, name: "GLM-5.3-Flash", providerName: "ZCode", icon: "generic" }], groups, pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const seq of [["a", "b", "c"], ["c", "b", "a"]]) {
      test(`${engine} ${width}px: ${seq.join(",")}: each account is under its own group`, { timeout: 60000 }, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (error) => errors.push(error.message));
        await page.route("**/*", serve(seq));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-accts li.rt-sub").nth(1).waitFor(); // two at least: the bug drew two, not three
        await page.locator(".rt-accts > li[title]:not(.rt-sub)").nth(2).waitFor();
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `nested-three-${seq.join("")}-${engine}-${width}.png`) });
        // the stage top to bottom: each heading, then the accounts under it
        const rows = await page.locator(".rt-accts > li").evaluateAll((ls) => ls.filter((li) => li.classList.contains("rt-sub") || li.hasAttribute("title"))
          .map((li) => li.classList.contains("rt-sub") ? "# " + (li.querySelector(":scope > b")?.textContent || "").trim() : (li.querySelector(".who")?.textContent || "").trim()));
        assert.deepEqual(rows, seq.flatMap((g) => ["# " + subs[g], user[g]]), `each account under its own group, in the group's order: ${JSON.stringify(rows)}`);
        assert.deepEqual(errors, []);
      });
    }
  }
}
