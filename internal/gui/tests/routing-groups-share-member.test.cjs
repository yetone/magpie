// Run with Node's test runner and Playwright on the module path; see README.md.
// Two routing groups that share a member each show it under their own
// heading on the Routing stage (Norethcy on X, v0.1.5853: groups A and B
// both had provider P's model a; with both in use at once, by two agents,
// A's heading showed all its members, and B's had no a). The stage keyed
// a row by the account and model alone, so the shared member was one row,
// under the heading of the first group to have it. Each group's rows are
// its own now: B's DeepSeek row is there, and lights for B's requests,
// not for A's. At 420px nothing spills. Every language, both engines; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const iso = (s = 0) => new Date(Date.now() - s * 1e3).toISOString();
// P's model a: one DeepSeek key, in both groups
const ds = { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-v4", routing: "" };
const kimi = { id: "kimi-code-cn", provider: "kimi-code-cn", name: "Kimi Code (China)", kind: "provider", model: "k3.1-pro", routing: "" };
const ark = { id: "volcengine", provider: "volcengine", name: "Volcengine Ark", kind: "provider", model: "doubao-seed-2", routing: "" };
const groupA = { id: "coding", ref: "group/coding", name: "Coding", routing: "order", members: ["deepseek/deepseek-v4", "kimi-code-cn/k3.1-pro"] };
const groupB = { id: "fast", ref: "group/fast", name: "Fast", routing: "order", members: ["volcengine/doubao-seed-2", "deepseek/deepseek-v4"] };
const route = (id, agent, model, provider, order, live, extra = {}) => ({ id, seq: id, time: iso(2), agent, model, provider, order,
  tries: [{ id: live.id, model: live.model, start: iso(1), done: false }], done: false, ...extra });
// Claude Code on A, answering on DeepSeek; Codex on B, answering on Ark
const onA = (id) => route(id, "claude", "group/coding", "deepseek", [ds, kimi], ds, { group: groupA });
const onB = (id) => route(id, "codex", "group/fast", "volcengine", [ark, ds], ark, { group: groupB });

function serve(lang, feed) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [["claude", "Claude Code"], ["codex", "Codex"]].map(([id, name]) => ({ id, name, path: `/test/${id}.json`, fields: [] })), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (feed.queued.length) return json(feed.queued.shift());
        feed.pending.push(request);
        return;
      }
      return json({ mine: true, now: iso(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [onA(1)] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what the stage lists, top to bottom: a heading ("§" its name and its
// group) or a row (its tooltip's first line, its id, and how far in it hangs)
const stage = (page) => page.locator(".rt-accts > li").evaluateAll((lis) => lis.map((li) => li.classList.contains("rt-sub")
  ? "§" + li.querySelector("b").textContent + " " + li.querySelector("code").textContent
  : (li.title || "").split("\n")[0] + "@" + (li.style.getPropertyValue("--depth") || "0")));
// whether each row is lit, in the stage's order, headings left out
const lit = (page) => page.locator(".rt-accts > li[title]:not(.rt-sub)").evaluateAll((lis) => lis.map((li) => li.classList.contains("on")));

const spills = (page, sel) => page.locator(sel).evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().right > document.documentElement.clientWidth)
  .map((e) => e.className + ": " + e.textContent.trim().slice(0, 60)));

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of engines) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: two groups in use that share a member each show it`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 1600 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(6000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const feed = { pending: [], queued: [], seq: 1 };
        await page.route("**/*", serve(lang, feed));
        const send = (...routes) => {
          const d = { mine: true, now: iso(), seq: ++feed.seq, totals: { requests: feed.seq }, routes };
          const r = feed.pending.shift();
          if (r) r.fulfill({ json: d }); else feed.queued.push(d);
        };
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-accts > li[title]").nth(1).waitFor();

        // Claude Code alone on A: its two members, no heading
        assert.deepEqual(await stage(page), ["deepseek@0", "kimi-code-cn@0"]);

        // Codex starts sending to B while Claude Code is still on A
        send(onA(1), onB(2));
        await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li.rt-sub").length === 2);
        await page.waitForFunction(() => document.querySelectorAll(".rt-srcs .rt-node").length === 2);
        assert.deepEqual(await stage(page), [
          "§Coding group/coding", "deepseek@1", "kimi-code-cn@1",
          "§Fast group/fast", "volcengine@1", "deepseek@1",
        ]);
        // A's DeepSeek answers A's request; B's DeepSeek, the same key,
        // isn't B's answer: B's request is on Ark
        await page.waitForFunction(() => document.querySelectorAll(".rt-accts > li.on:not(.rt-sub)").length === 2);
        assert.deepEqual(await lit(page), [true, false, true, false]);

        assert.deepEqual(await spills(page, ".rt-accts > li"), []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
