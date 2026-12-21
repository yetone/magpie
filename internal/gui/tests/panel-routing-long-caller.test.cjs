// Run with Node's test runner and Playwright on the module path; see README.md.
// #10994: In the tray panel's Routing tab, a long caller string combining an
// agent, a long gateway key name, and a Tailscale MagicDNS hostname (e.g.
// "Infinitary · infinitary-cage-codex-responses · work-mac.tailnet-abc.ts.net")
// must truncate with an ellipsis inside .pr-a without overlapping the timestamp
// (.at) or triggering horizontal scrolling in the panel. Full caller details
// remain available in the row's hover title.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const at = (min) => new Date(now.getTime() - min * 60e3).toISOString();

const LONG_KEY = "infinitary-cage-codex-responses";
const LONG_HOST = "workstation-alpha.tailnet-demo.ts.net";
const target = { id: "codex:a", provider: "codex", name: "ChatGPT", kind: "account", who: "user@example.com", model: "gpt-6.3-astra" };
const routes = [
  {
    id: 502, seq: 502, time: at(1),
    agent: "infinitary",
    callerKey: "k-long",
    callerKeyName: LONG_KEY,
    client: "100.64.0.12",
    clientName: LONG_HOST,
    model: "codex/gpt-6.3-astra",
    provider: "codex",
    order: [target],
    tries: [{ id: target.id, model: target.model, start: at(1), done: true, status: 200, ms: 900 }],
    done: true, status: 200, ms: 900, tokens: 1200,
  },
  {
    id: 501, seq: 501, time: at(3),
    agent: "codex",
    model: "codex/gpt-6.3-astra",
    provider: "codex",
    order: [target],
    tries: [{ id: target.id, model: target.model, start: at(3), done: true, status: 200, ms: 600 }],
    done: true, status: 200, ms: 600, tokens: 400,
  },
];

function serve(lang) {
  const state = {
    agents: [
      { id: "infinitary", name: "Infinitary", path: "/test/inf.json", fields: [] },
      { id: "codex", name: "Codex", path: "/test/config.toml", fields: [] },
    ],
    profiles: [],
    settings: { lang, theme: "light" },
  };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 502, totals: { requests: 2, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/keys") return json({ keys: [{ id: "k-long", name: LONG_KEY }] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/window/main" || url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [440, 360]) {
    test(`${engine} ${width}px: long gateway key + MagicDNS hostname truncates without overlapping timestamp or causing horizontal scroll`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const errors = [];
      t.after(async () => { await browser.close(); });
      const ctx = await browser.newContext({ viewport: { width, height: 600 }, reducedMotion: "reduce" });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "routing"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve("zh"));
      await page.goto("http://magpie.test/?mode=panel");
      await page.locator("#panelRouting .pr-req").nth(1).waitFor();

      const check = await page.evaluate(() => {
        const doc = document.documentElement;
        const body = document.body;
        const rows = [...document.querySelectorAll("#panelRouting .pr-req")].map((r) => {
          const rr = r.getBoundingClientRect();
          const a = r.querySelector(".pr-a").getBoundingClientRect();
          const who = r.querySelector(".pr-who");
          const wr = who.getBoundingClientRect();
          const mdl = r.querySelector(".pr-a .m");
          const mr = mdl.getBoundingClientRect();
          const atEl = r.querySelector(".at");
          const ar = atEl.getBoundingClientRect();
          const cs = getComputedStyle(who);
          return {
            title: r.title,
            rowOverflow: r.scrollWidth - r.clientWidth,
            rowRight: rr.right,
            askedRight: a.right,
            whoRight: wr.right,
            whoScroll: who.scrollWidth,
            whoClient: who.clientWidth,
            whoEllipsis: cs.textOverflow,
            whoWhiteSpace: cs.whiteSpace,
            modelWidth: mr.width,
            atLeft: ar.left,
            atRight: ar.right,
            atWidth: ar.width,
            atClipped: atEl.scrollWidth > atEl.clientWidth + 1,
          };
        });
        return {
          innerWidth: window.innerWidth,
          docScrollWidth: doc.scrollWidth,
          bodyScrollWidth: body.scrollWidth,
          rows,
        };
      });

      assert.ok(check.docScrollWidth <= check.innerWidth + 1, `document horizontal overflow: ${check.docScrollWidth} > ${check.innerWidth}`);
      assert.ok(check.bodyScrollWidth <= check.innerWidth + 1, `body horizontal overflow: ${check.bodyScrollWidth} > ${check.innerWidth}`);
      const longRow = check.rows.find((r) => r.title.includes(LONG_KEY));
      assert.ok(longRow, `long caller row missing: ${JSON.stringify(check.rows)}`);
      assert.ok(longRow.rowOverflow <= 1, `long row overflows its box: ${JSON.stringify(longRow)}`);
      assert.ok(longRow.askedRight <= longRow.atLeft + 0.5, `left header overlaps timestamp: ${JSON.stringify(longRow)}`);
      assert.ok(longRow.whoRight <= longRow.atLeft + 0.5, `.pr-who overlaps timestamp: ${JSON.stringify(longRow)}`);
      assert.ok(longRow.atRight <= longRow.rowRight + 0.5 && !longRow.atClipped, `timestamp clipped or pushed outside row: ${JSON.stringify(longRow)}`);
      assert.ok(longRow.whoScroll > longRow.whoClient, `expected .pr-who to truncate long caller: ${JSON.stringify(longRow)}`);
      assert.equal(longRow.whoEllipsis, "ellipsis");
      assert.equal(longRow.whoWhiteSpace, "nowrap");
      assert.ok(longRow.modelWidth > 20, `model pill squeezed away: ${JSON.stringify(longRow)}`);
      assert.ok(longRow.title.includes(LONG_KEY) && longRow.title.includes(LONG_HOST), `hover title missing full key/host: ${longRow.title}`);
      assert.deepEqual(errors, []);
    });
  }
}
