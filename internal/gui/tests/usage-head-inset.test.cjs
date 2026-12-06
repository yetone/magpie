// Run with Node's test runner and Playwright on the module path; see README.md.
// 258a14 on X: under a background picture, the Requests tab's "Sent
// upstream" card drew its Agent and Model heads on a strip of the card's
// whole colour that ran square from one side of its table to the other, the
// words flush with its ends; Model speed's head did the same. Every
// .led-spd head (Sent upstream's two, Model speed's by model and by
// provider, Tool calls') is a rounded strip now, its words inside it, and
// each column's figures stay under their head. The strip keeps the card's
// whole colour (rows scroll under it). In both themes over a picture, and
// without one, at 1180 and 420 wide, every language, Chromium and WebKit;
// nothing scrolls sideways. No backend, the API is faked; MAGPIE_ASSETS
// selects older assets to see it fail, ARTIFACT_DIR keeps a screenshot of
// each card.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1180, 420];
const now = Date.now();

// a picture with something in it, so the strip and the card read apart
const PIC = `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300"><rect width="400" height="300" fill="#7d8fb8"/><circle cx="120" cy="110" r="90" fill="#c9a27a"/><rect x="220" y="140" width="180" height="160" fill="#3d4a66"/></svg>`;

const row = (i) => ({ t: new Date(now - (i + 1) * 60e3).toISOString(), agent: "codex", agentName: "Codex", icon: "codex-color", provider: "openai", providerName: "OpenAI", req: "gpt-5", model: "gpt-5", served: "gpt-5", in: 300, out: 40, ms: 2380, ttft_ms: 500, status: 200, rid: "req_" + i, ep: "/v1/chat/completions", cost: 0.01, priced: true, up_bytes: 1_000_000, down_bytes: 3_000 });
const share = (id, name, up, calls) => ({ id, name, calls, input: 1, output: 1, up_bytes: up, up_calls: calls });
const LEDGER = {
  rows: [row(0), row(1)], offset: 0, total: 2, calls: 8169, errors: 0,
  input: 700, output: 80, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.03, unpriced: 0,
  up_bytes: 8_600_000_000, up_calls: 8169, up_measured: 8_000_000_000, up_system: 1_000_000_000, up_tools: 500_000_000, up_images: 100_000_000, down_bytes: 1_000_000_000,
  by: {
    agent: [share("deepseek", "DeepSeek Harness", 734_000_000, 236), share("codex", "Codex", 300_000_000, 120)],
    model: [share("gpt-6-astra", "GPT-6 Astra", 657_000_000, 193), share("gpt-5", "gpt-5", 300_000_000, 120)],
  },
  speeds: [
    { model: "gpt-6-astra", name: "GPT-6 Astra", requests: 193, tps: 75.4, tps_n: 190, ttft_ms: 600 },
    { model: "gpt-5", name: "gpt-5", requests: 120, tps: 40.2, tps_n: 118, ttft_ms: 900 },
  ],
  provider_speeds: [
    { model: "gpt-6-astra", name: "GPT-6 Astra", provider: "openai", provider_name: "OpenAI", requests: 193, tries: 193, tps: 75.4, tps_n: 190, ttft_ms: 600 },
  ],
  speed_min: 100,
  tools: [{ tool: "read_file", server: "fs", calls: 120, per_day: 17, failed: 2 }, { tool: "search", server: "web", calls: 40, per_day: 5.7, failed: 0 }],
  agents: [{ id: "codex", name: "Codex", icon: "codex-color" }],
};

function server(lang, theme, wall) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      const css = wall ? WALL["16"] : "";
      return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme, web: false, look: wall ? ",1" : "," })};` + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme, ...(wall ? { wallpaper: 1 } : {}) }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/appearance/css") return json({ css: wall ? WALL["16"] : "", key: wall ? ",1" : "," });
    if (url.pathname === "/api/appearance/wallpaper") return route.fulfill({ contentType: "image/svg+xml", body: PIC });
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), ...LEDGER });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 0, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// each head: its strip's box and corners, the words' box in its first and
// last cell, and where the figures under those two columns sit
const heads = (card) => card.locator("table.led-spd").evaluateAll((tables) => tables.map((tb) => {
  const ths = [...tb.tHead.rows[0].cells];
  const words = (c) => {
    if (!c || !c.textContent.trim()) return null;
    const r = document.createRange();
    r.selectNodeContents(c);
    const b = r.getBoundingClientRect();
    return { left: b.left, right: b.right };
  };
  const box = (c) => c.getBoundingClientRect();
  const first = ths[0], last = ths[ths.length - 1];
  // the last column with words in its head: by provider ends in the Check… column
  const lastWords = [...ths].reverse().find((c) => c.textContent.trim());
  const col = ths.indexOf(lastWords);
  const bodyRow = tb.tBodies[0].rows[0];
  const bodyWords = (i) => {
    const c = bodyRow.cells[i];
    const r = document.createRange();
    // the name cell's first line: its text, not the meter or the provider under it
    const n = i === 0 ? (c.querySelector("span") || c.firstChild) : c;
    r.selectNodeContents(n);
    const b = r.getBoundingClientRect();
    return { left: b.left, right: b.right };
  };
  const bg = getComputedStyle(first).backgroundColor;
  return {
    name: tb.className,
    strip: { left: box(first).left, right: box(last).right },
    radius: [getComputedStyle(first).borderTopLeftRadius, getComputedStyle(first).borderBottomLeftRadius, getComputedStyle(last).borderTopRightRadius, getComputedStyle(last).borderBottomRightRadius].map(parseFloat),
    firstWords: words(first), lastWords: words(lastWords), lastIsLast: lastWords === last,
    firstBody: bodyWords(0), lastBody: bodyWords(col),
    bg, alpha: (bg.match(/rgba?\(([^)]+)\)/)?.[1].split(/[ ,/]+/).filter(Boolean)[3] ?? "1"),
  };
}));

async function shot(p, card, name) {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await card.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the Requests tab's table heads are rounded strips, inset", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const theme of ["light", "dark"]) {
        for (const wall of [true, false]) {
          for (const width of widths) {
            const where = `${lang} ${theme} ${wall ? "picture" : "plain"} ${width}`;
            await t.test(where, async () => {
              const ctx = await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" });
              await ctx.addInitScript(() => { try { localStorage.setItem("magpie.ledUp", "1"); } catch {} });
              const p = await ctx.newPage();
              p.setDefaultTimeout(5000);
              p.setDefaultNavigationTimeout(60000);
              const errors = [];
              p.on("pageerror", (e) => errors.push(e.message));
              await p.route("**/*", server(lang, theme, wall));
              await p.goto("http://magpie.test/");
              await p.locator('[data-view="usage"]').first().click();
              await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
              await p.locator("#ledUp .led-up-by tbody tr").first().waitFor();
              await p.locator("#ledSpeed .led-spd tbody tr").first().waitFor();
              await p.locator("#ledTools .led-spd tbody tr").first().waitFor();
              if (wall) assert.ok((await p.evaluate(() => getComputedStyle(document.body).backgroundImage)).includes("/api/appearance/wallpaper"), `${where}: the picture is drawn`);

              const check = async (card, label, want) => {
                const hs = await heads(card);
                assert.equal(hs.length, want, `${where} ${label}: ${hs.length} tables`);
                for (const h of hs) {
                  const at = `${where} ${label} ${h.name}`;
                  // the strip is rounded at both ends
                  assert(h.radius.every((r) => r >= 4), `${at}: the strip's corners ${h.radius}`);
                  // the words sit inside it, clear of both ends
                  assert(h.firstWords.left - h.strip.left >= 6, `${at}: the first head's words ${h.firstWords.left - h.strip.left}px from the strip's start`);
                  if (h.lastIsLast) assert(h.strip.right - h.lastWords.right >= 6, `${at}: the last head's words ${h.strip.right - h.lastWords.right}px from the strip's end`);
                  // each column's figures stay under their head
                  assert(Math.abs(h.firstBody.left - h.firstWords.left) <= 1, `${at}: names start ${h.firstBody.left - h.firstWords.left}px off their head`);
                  assert(Math.abs(h.lastBody.right - h.lastWords.right) <= 1.5, `${at}: the last column ends ${h.lastBody.right - h.lastWords.right}px off its head`);
                  // rows scroll under the strip: it keeps the card's whole colour
                  assert.equal(h.alpha, "1", `${at}: the strip's colour ${h.bg}`);
                }
              };
              const up = p.locator("#ledUp"), speed = p.locator("#ledSpeed"), tools = p.locator("#ledTools");
              const tag = `${engine}-${lang}-${theme}-${wall ? "picture" : "plain"}-${width}`;
              await shot(p, up, tag + "-up");
              await shot(p, speed, tag + "-speed");
              await check(up, "sent upstream", 2);
              await check(speed, "model speed", 1);
              await check(tools, "tool calls", 1);
              const fits = (inner) => p.evaluate((inner) => [document.documentElement.scrollWidth - innerWidth, ...[...document.querySelectorAll("#ledUp, #ledSpeed, #ledTools" + (inner ? ", .led-spd-scroll" : ""))].map((b) => b.scrollWidth - b.clientWidth)], inner);
              const sideways = await fits(true);
              assert(sideways.every((n) => n <= 1), `${where}: scrolls sideways: ${sideways}`);
              // by provider: the head ends in the Check… column; a phone
              // scrolls its table in its own box (usage-model-speed), never the card
              await speed.locator(".led-spd-by .opt").nth(1).click();
              await speed.locator("table.led-spd.by-prov tbody tr").first().waitFor();
              await shot(p, speed, tag + "-speed-prov");
              await check(speed, "model speed by provider", 1);

              const prov = await fits(false);
              assert(prov.every((n) => n <= 1), `${where} by provider: scrolls sideways: ${prov}`);
              assert.deepEqual(errors, []);
              await ctx.close();
            });
          }
        }
      }
    }
  });
}
