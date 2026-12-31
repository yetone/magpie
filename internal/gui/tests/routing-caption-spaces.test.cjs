const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

// The Routing page's caption is one paragraph, the account it names a part
// of its line: a flex box had made each part a column, "dev@example.comis
// the only account on", and the words after a name wrapped under
// themselves instead of from the caption's edge.
const WHO = "dev@example.com";

function routes(now) {
  const time = new Date(now.getTime() - 5000).toISOString();
  const a = { id: "claude", provider: "claude", name: "Claude", kind: "account", who: WHO, model: "claude-sonnet-5-6" };
  return [{ id: 1, seq: 1, time, agent: "codex", model: "claude/claude-sonnet-5-6", provider: "claude", order: [a], done: true, status: 200, ms: 20,
    tries: [{ id: a.id, model: a.model, start: time, done: true, status: 200, ms: 20 }] }];
}

function serve(lang, getRoutes, now) {
  const assets = path.resolve(__dirname, "../assets");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return;
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: getRoutes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"]) {
  test(`${engine}: the caption's words flow round the account it names`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [1100, 420]) {
      const page = await browser.newPage({ viewport: { width, height: 900 } });
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const now = new Date();
      await page.route("**/*", serve(lang, () => routes(now), now));
      await page.goto("http://magpie.test/?view=routing");
      await page.waitForFunction((who) => { const c = document.querySelector(".rt-cap"); return c?.textContent.includes(who) && c.offsetWidth > 0; }, WHO);
      const got = await page.evaluate((who) => {
        const cap = document.querySelector(".rt-cap"), text = cap.textContent, at = text.indexOf(who);
        const nodes = [], w = document.createTreeWalker(cap, NodeFilter.SHOW_TEXT);
        for (let n; (n = w.nextNode());) nodes.push(n);
        // where the character at i of the caption's text is drawn
        const box = (i) => {
          for (const n of nodes) {
            if (i < n.length) { const r = document.createRange(); r.setStart(n, i); r.setEnd(n, i + 1); const b = r.getBoundingClientRect(); return { l: b.left, r: b.right, t: b.top }; }
            i -= n.length;
          }
        };
        const boxes = [...text].map((c, i) => /\s/.test(c) ? null : box(i)), end = at + who.length;
        const gap = (i, j) => boxes[i] && boxes[j] && Math.abs(boxes[i].t - boxes[j].t) < 4 ? boxes[j].l - boxes[i].r : null;
        const lines = new Map();
        for (const b of boxes) if (b) { const k = Math.round(b.t / 8); lines.set(k, Math.min(lines.get(k) ?? 1e9, b.l)); }
        return { text, spaced: text[end] === " ", after: gap(end - 1, end + 1), before: at > 1 && text[at - 1] === " " ? gap(at - 2, at) : null, left: cap.getBoundingClientRect().left, starts: [...lines.values()] };
      }, WHO);
      const where = `${lang} at ${width}px: ${JSON.stringify(got)}`;
      assert.ok(got.spaced, where);
      if (got.after !== null) assert.ok(got.after > 2, "a space after the account: " + where);
      if (got.before !== null) assert.ok(got.before > 2, "a space before it: " + where);
      for (const x of got.starts) assert.ok(Math.abs(x - got.left) < 3, "each line starts at the caption's edge: " + where);
      if (width === 1100) assert.notEqual(got.after ?? got.before, null, "the account and its next word are on one line: " + where);
      await page.close();
    }
  });
}
