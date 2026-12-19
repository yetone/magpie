// Run with Node's test runner and Playwright on the module path; see README.md.
// Moer on Discord: a request sent Fast or Ultrafast (a model's settings, the
// Agents page) shows it at a glance in Usage › Requests, the bolt the
// pickers draw after a fast model (fastTag): one for Fast (priority sent,
// Claude's fast, or a reply that named priority), two for Ultrafast, none
// for a Fast only asked for (the upstream turned it away, #8107) or a tier
// that isn't fast. It follows the model sent, and the model served where a
// narrow window leaves the Sent column out; it never changes a row's height
// and a long name gives way to it. Its tooltip says Fast or Ultrafast.
// In Chromium and WebKit, in every language, wide and narrow; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = Date.now();

const req = (i, x) => ({
  t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color",
  provider: "openai", providerName: "OpenAI", req: "gpt-5.5", model: "gpt-5.5", served: "gpt-5.5",
  ms: 3000, status: 200, rid: "r-" + i, ep: "/v1/responses", cost: 0.01, priced: true, in: 500, out: 19, ...x,
});
// [row, bolts expected]
const CASES = [
  [req(0, { tier_asked: "priority", tier_sent: "priority", tier_served: "default" }), 1],
  [req(1, { tier_asked: "ultrafast", tier_sent: "ultrafast" }), 2],
  // Fast asked, sent without it: no bolt
  [req(2, { tier_asked: "priority" }), 0],
  [req(3, {}), 0],
  [req(4, { provider: "anthropic", providerName: "Anthropic", req: "claude-opus-4.6", model: "claude-opus-4.6", served: "claude-opus-4.6", tier_asked: "fast", tier_sent: "fast" }), 1],
  // a reply that said it ran at priority, with no tier kept as sent
  [req(5, { tier_served: "priority" }), 1],
  [req(6, { tier_asked: "flex", tier_sent: "default" }), 0],
  // a name longer than the cell: the bolt stays in it
  [req(7, { req: "gpt-5.5-codex-max-preview-2026-12-01-long", model: "gpt-5.5-codex-max-preview-2026-12-01-long", served: "gpt-5.5-codex-max-preview-2026-12-01-long", tier_sent: "ultrafast" }), 2],
  // the last row, half a pixel shorter for its collapsed border in
  // Chromium, is a plain one and has no height compared
  [req(8, {}), 0],
];
const ROWS = CASES.map(([r]) => r);
const page = (q) => ({ period: q.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, output: 19 * ROWS.length, reasoning: 0, cost: 0.08, unpriced: 0,
  input: 500 * ROWS.length, bucket: "day", series: [], by: { provider: [], agent: [], model: [] }, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });

function serve(lang) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: new Date(now).toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, calls: [], groups: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") return json(page(url.searchParams));
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404 }); }
  };
}

const LANGS = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const WIDTHS = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1600, 820];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a request sent Fast or Ultrafast shows its bolt in the Requests list`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} ${width}px`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" });
        const errors = [];
        try {
          const p = await context.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", serve(lang));
          await p.goto("http://magpie.test/?view=usage");
          await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
          const rows = p.locator(".led tbody tr.led-row");
          await rows.nth(ROWS.length - 1).waitFor({ timeout: 15000 });
          await p.waitForTimeout(300);
          const [fastWord, ultraWord] = await p.evaluate(() => [t("Fast"), t("Ultrafast")]);
          if (lang !== "en") assert.notEqual(fastWord, "Fast", "translated");
          const look = () => p.locator(".led").evaluate((table) => {
            const shown = (e) => !!e && e.getClientRects().length > 0 && getComputedStyle(e).visibility !== "hidden";
            const rows = [...table.tBodies[0].rows];
            return {
              tight: table.classList.contains("tight"),
              rows: rows.map((tr) => {
                const sent = tr.cells[4], served = tr.cells[5];
                const tags = [...tr.querySelectorAll(".fast-tag")].filter(shown);
                const tag = tags[0];
                const cell = tag?.closest("td");
                const box = tag?.getBoundingClientRect(), cb = cell?.getBoundingClientRect();
                return {
                  height: tr.getBoundingClientRect().height,
                  tags: tags.length,
                  bolts: tag ? [...tag.querySelectorAll("svg")].filter(shown).length : 0,
                  title: tag?.title || "",
                  in: !tag ? "" : cell === sent ? "sent" : cell === served ? "served" : "other",
                  sentShown: shown(sent),
                  inside: !tag || (box.width > 0 && box.left >= cb.left - 0.5 && box.right <= cb.right + 0.5),
                  // the bolt is what is drawn at its own middle, not clipped under anything
                  hit: !tag || tag.contains(document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2)),
                };
              }),
            };
          });
          const check = (seen, how) => {
            const plain = seen.rows[3].height;
            CASES.forEach(([, want], i) => {
              const r = seen.rows[i], at = `${how}, row ${i}`;
              assert.equal(r.bolts, want, `${at}: ${want} bolt(s)`);
              assert.equal(r.tags, want ? 1 : 0, `${at}: one tag at most in sight`);
              if (i < CASES.length - 1) assert(Math.abs(r.height - plain) < 0.5, `${at}: height ${r.height}, a plain row's ${plain}`);
              assert.equal(r.sentShown, !seen.tight, `${at}: Sent is left out exactly while the table is narrowed`);
              if (!want) return;
              assert.equal(r.in, r.sentShown ? "sent" : "served", `${at}: after the model sent, or served while Sent is left out`);
              assert.equal(r.title, want === 2 ? ultraWord : fastWord, `${at}: its tooltip`);
              assert(r.inside, `${at}: the bolt is inside its cell`);
              assert(r.hit, `${at}: the bolt is drawn, not covered`);
            });
          };
          // as the window fits it: Sent is left out at 820px (and, with
          // these rows, at 1600px too: the page is never wider than ~1200)
          const fitted = await look();
          if (width < 1000) assert(fitted.tight, `the table is narrowed at ${width}px`);
          check(fitted, "fitted");
          // every column shown, as a window with room for them has it: the
          // fit held where it is, or the wider table it makes is narrowed again
          await p.locator(".led").evaluate((table) => {
            window.ledFit = () => {};
            table.classList.remove("tight", "tighter", "tight2");
          });
          const wide = await look();
          assert(!wide.tight);
          check(wide, "every column");
          assert.deepEqual(errors, []);
        } finally {
          await context.close();
        }
      });
    }
  });
}
