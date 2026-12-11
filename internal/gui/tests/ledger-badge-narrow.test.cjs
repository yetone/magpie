// Run with Node's test runner and Playwright on the module path; see README.md.
// The Requests table's provider and account cell at narrow widths
// (@moonnoon94237 on X, magpie web in Firefox: "供应商 账号" 列在窄屏下长文本
// 内容 badge 会出现生硬的截断). The cell is capped and cuts what is wider than
// it; the badges under the name (Subscription, the protocol, Local session,
// OFFICIAL …) didn't shrink, so the cell's edge cut one off mid-letter, its
// right side and border gone. Now a long badge too wide for the cell ends
// in an ellipsis inside it with a letter left, keeps its height, and says
// itself whole in its tooltip; a short one stays whole. magpie web and the
// app, at 420, 700 and 900 wide and wide, in every language, Chromium and
// WebKit (Firefox with BROWSER=firefox); the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit, firefox } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const now = Date.now();
const at = (i) => new Date(now - i * 60000).toISOString();
const BASE = { agent: "claude", agentName: "Claude Code", icon: "claudecode-color", req: "claude-sonnet-5", model: "claude-sonnet-5", served: "claude-sonnet-5", in: 1200, out: 300, cache_read: 0, cache_write: 0, ms: 2100, status: 200, cost: 0.01, priced: true };
const ROWS = [
  // a subscription with a long name, translated upstream over the WebSocket:
  // two badges, the second long
  { ...BASE, t: at(1), route_id: 1, rid: "a", provider: "claudemax", providerName: "Claude Max · Team Workspace (Acme Corporation)", host: "api.anthropic.com", access: "subscription", ep: "/v1/chat/completions → /v1/responses", ws: true },
  // a session file's own account: OFFICIAL and Local session
  { ...BASE, t: at(2), rid: "b", source: "log", session: "s1", session_account: "frederick.longname-lastname@enterprise-example.com", session_official_login: true },
  // magpie's search for an agent's model
  { ...BASE, t: at(3), rid: "c", source: "search", provider: "zai", providerName: "Z.ai Coding Plan", host: "open.bigmodel.cn", providerKeyName: "work key", req: "Tavily" },
  // an app's own report, an API key's request
  { ...BASE, t: at(4), rid: "d", source: "reported", provider: "openrouter", providerName: "OpenRouter", access: "api", ep: "/v1/messages" },
  // three badges, the first long in Japanese: a subscription's test from
  // the provider's editor, translated
  { ...BASE, t: at(5), rid: "e", agent: "magpie", agentName: "magpie", icon: "", source: "probe", kind: "provider_test", provider: "claudemax", providerName: "Claude Max", access: "subscription", ep: "/v1/chat/completions → /v1/responses", ws: true },
];
const PROVIDERS = [{ id: "claudemax", name: "Claude Max", icon: "claude-color" }, { id: "zai", name: "Z.ai", icon: "zai" }, { id: "openrouter", name: "OpenRouter", icon: "openrouter" }];

function server(lang, web) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: { rate: 7.2, at: new Date().toISOString() } });
    if (url.pathname === "/api/providers") return json({ providers: PROVIDERS, presets: [], excluded: [], models: [], gateway: { running: false } });
    if (url.pathname === "/api/usage/requests") return json({
      period: "today", rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 4800, output: 1200, cache_write: 0, cache_read: 0, cost: 0.04, reasoning: 0, unpriced: 0,
      bucket: "hour", series: [], by: { provider: [], agent: [], model: [] },
      agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }], providers: PROVIDERS,
    });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 1, output: 1, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 1, bucket: "day", series: [], agents: [], models: [], path: "" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), status: 200, contentType });
  };
}

// every provider cell's badges: each inside the cell's content box, each one
// cut short drawn with its ellipsis, the badge's height and its full text
const measure = (p) => p.locator("table.led tbody td.where").evaluateAll((tds) => tds.map((td) => {
  const cs = getComputedStyle(td), box = td.getBoundingClientRect();
  const left = box.left + parseFloat(cs.paddingLeft) + parseFloat(cs.borderLeftWidth), right = box.right - parseFloat(cs.paddingRight) - parseFloat(cs.borderRightWidth);
  const badges = [...td.querySelectorAll(".src")].map((b) => {
    const r = b.getBoundingClientRect();
    // the box the badge's words are laid out in: the badge, or a span of
    // its own inside it
    const node = [...b.childNodes].find((n) => n.nodeType === 3 && n.textContent.trim()) ? b : [...b.querySelectorAll("*")].find((e) => [...e.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim()));
    const ns = getComputedStyle(node);
    const cut = node.scrollWidth > node.clientWidth + 1;
    // an inline-flex box's words are in an anonymous flex item, which
    // text-overflow doesn't reach: no ellipsis is drawn there
    const ellipsis = ns.textOverflow === "ellipsis" && /^(hidden|clip)$/.test(ns.overflowX) && ns.whiteSpace === "nowrap" && !/flex|grid/.test(ns.display);
    // the room the words have, in ems: a letter and the ellipsis need two
    const room = node.clientWidth / parseFloat(ns.fontSize);
    return { text: b.textContent, title: b.title, left: r.left, right: r.right, height: r.height, cut, ellipsis, room };
  });
  const row = td.querySelector(".source-badges");
  const name = td.querySelector(".where-name");
  return { where: td.title, left, right, badges, rowOver: row ? row.scrollWidth > row.clientWidth + 1 : false, nameCut: name.scrollWidth > name.clientWidth + 1, nameEllipsis: getComputedStyle(name).textOverflow === "ellipsis" };
}));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a long badge in the provider column ends in an ellipsis inside its cell", async (t) => {
    // Firefox, the reporter's, where Playwright has it: BROWSER=firefox
    assert(["chromium", "webkit", "firefox"].includes(engine), "BROWSER must be chromium, webkit or firefox");
    const browser = await (engine === "webkit" ? webkit.launch() : engine === "firefox" ? firefox.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const web of [true, false]) {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
        await t.test(`${web ? "web" : "app"} ${lang}`, async () => {
          // every width is looked at before the test says what failed, so a
          // red names each width and cell it was seen at
          let height = 0, cutSeen = 0;
          const bad = [];
          const check = (ok, msg) => { if (!ok) bad.push(msg); };
          for (const width of [1400, 900, 700, 420]) {
            const errors = [];
            const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
            try {
              const p = await context.newPage();
              p.setDefaultTimeout(8000);
              p.setDefaultNavigationTimeout(60000);
              p.on("pageerror", (e) => errors.push(e.message));
              await p.route("**/*", server(lang, web));
              await p.goto("http://magpie.test/?view=usage&tab=requests");
              await p.locator("table.led tbody tr.led-row").nth(ROWS.length - 1).waitFor();
              await p.locator("table.led tbody td.where .src").first().waitFor();
              await p.waitForTimeout(200);
              const cells = await measure(p);
              const say = (c) => `${web ? "web" : "app"} ${lang} at ${width}: ${JSON.stringify(c)}`;
              assert.equal(cells.length, ROWS.length);
              for (const c of cells) {
                check(c.badges.length > 0, "every row has a badge: " + say(c));
                check(!c.rowOver, "the badges' row holds them all: " + say(c));
                check(!c.nameCut || c.nameEllipsis, "a long name ends in an ellipsis: " + say(c));
                for (const b of c.badges) {
                  check(b.left >= c.left - 0.5 && b.right <= c.right + 0.5, "the badge is inside its cell: " + say(c));
                  check(!b.cut || b.ellipsis, "a badge cut short ends in an ellipsis: " + say(c));
                  check(!b.cut || [...b.text].length > 3, "a short badge stays whole: " + say(c));
                  check(!b.cut || b.room >= 1.9, "a badge cut short keeps a letter and its ellipsis: " + say(c));
                  if (b.cut) { cutSeen++; check(b.title.split("\n")[0] === b.text, "and its tooltip starts with it whole: " + say(c)); }
                  if (!height) height = b.height;
                  check(Math.abs(b.height - height) < 0.5, "the badge keeps its height: " + say(c));
                }
              }
              check(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), `the page doesn't scroll sideways at ${width}`);
              if (process.env.ARTIFACT_DIR) {
                await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
                // the totals and chart above folded away, so the rows are in
                // the picture; the app puts back a scroll it didn't ask for
                await p.addStyleTag({ content: ".led-dash { display: none !important; }" });
                await p.waitForTimeout(100);
                await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${web ? "web" : "app"}-${lang}-${width}.png`) });
              }
              check(errors.length === 0, `page errors at ${width}: ${errors.join("; ")}`);
            } finally {
              await context.close();
            }
          }
          assert.deepEqual(bad, []);
          // the narrow windows do cut a badge: the test sees the case it is about
          assert(cutSeen > 0, "a badge is cut short somewhere");
        });
      }
    }
  });
}
