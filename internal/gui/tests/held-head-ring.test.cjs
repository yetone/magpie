// Run with Node's test runner and Playwright on the module path; see README.md.
// A page's head that stays at the top while the page scrolls under it keeps
// the whole focus ring of each control in it: the Providers search, clicked
// with the list scrolled down, had its ring's top cut off (the owner,
// 01-02). The heads were held 2px up into the view's top padding, which is
// just the 3px a ring takes. focus-ring-room.test.cjs reads every page
// unscrolled, where each head is in its own place and nothing is cut.
// Each head is scrolled to where it is held, and every control in it that
// draws a ring is focused in turn and measured against the view's edge: the
// Agents, Settings and groups toolbars (the tabs across the top), and in
// both layouts the Providers list's, the add sheet's, the gallery's, an open
// masked request's, the Library's and the Plugins'. At 1100 and 420px, in
// Chromium and WebKit; the API is faked. Every head is the same box in every
// language, so one is enough. `MAGPIE_ASSETS` selects older assets to see it
// fail, `BROWSER` narrows a run, `RING_SHOTS` is a folder for pictures.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const many = (n, f) => Array.from({ length: n }, (_, i) => f(i));
const KEY = "1792987654321000002";

const agents = many(24, (i) => ({ id: "agent" + i, name: "Agent " + i, path: "/test/agent" + i, wired: true, fields: [{ key: "model", label: "model", value: "", options: [] }] }));
const providers = many(40, (i) => ({ id: "relay-" + i, name: "Relay " + i, icon: "openai", preset: "", host: `api.relay-${i}.example.com`, models: [], agents: [], key: { set: true, masked: "sk-…" + (1000 + i) } }));
const presets = many(60, (i) => ({ id: "vendor-" + i, name: "Vendor " + i, icon: "openai", kind: "vendor", chat: `https://api.vendor-${i}.example.com/v1`, added: false }));
const groups = many(30, (i) => ({ id: "g" + i, name: "Group " + i, members: ["an/opus"], match: [], fast: [], off: [], routing: "order", ready: true, memberInfo: [{ id: "an/opus", ready: true }] }));
const shared = many(40, (i) => ({ id: "s" + i, url: `https://usemagpie.ai/g/s${i}`, title: `Shared group ${i}`, author: "ann", version: 1, members: ["a/x"], routing: "order", likes: i, here: 1 }));
const listings = many(40, (i) => ({ package: `@magpie-community/opencode-p${i}-auth`, name: "Plan " + i, community: true, providers: ["p" + i], summary: { en: "Signs in to plan " + i }, npm: { version: "0.1." + i } }));
const plugins = { bun: true, bunVersion: "1.3.0", plugins: [], picker: true, registry: { url: "https://registry.npmjs.org", from: "npmrc", path: "~/.npmrc" } };
const library = {
  dir: "/Users/ann/.magpie/library", backups: "/Users/ann/.magpie/backups", home: "/Users/ann",
  agents: [{ id: "codex", name: "Codex", icon: "", skills: "/Users/ann/.codex/skills", mcp: "/Users/ann/.codex/mcp.json" }],
  instructions: { agents: [], sets: [] }, foundServers: [], projects: [], foundSkills: [],
  skills: many(30, (i) => ({ name: "skill-" + i, description: "Skill " + i, agents: ["codex"] })),
  servers: many(30, (i) => ({ name: "server-" + i, transport: "stdio", command: "npx", args: ["fs-mcp"], agents: ["codex"] })),
};
const values = many(40, (i) => ({ p: `{{EMAIL_${String(i).padStart(8, "0")}}}`, k: "EMAIL", b: "rule", h: "a", l: 15, n: 1 }));
const masked = [0, 1, 2].map((d) => ({
  key: KEY.slice(0, -1) + (1 + d), t: new Date(Date.now() - d * 60e3).toISOString(), route: "messages", what: "chat", agent: "claude", provider: "anthropic", model: "claude-opus-4-1",
  n: values.length, took: 900, values, snips: Object.fromEntries(values.map((v) => [v.p, `mail ${v.p}`])),
}));

function serve(r) {
  const url = new URL(r.request().url());
  const json = (data) => r.fulfill({ json: data });
  const api = {
    "/api/state": { agents, profiles: [], settings: { lang: "en", theme: "light", guideHidden: true } },
    "/api/settings": { theme: "light", lang: "en", tray: "panel", currency: "usd", textSize: 100, redact: true, redactPersonal: true, redactActions: {}, redactWords: [], version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [], workbuddyCheckins: [], lanURLs: [], fx: { rate: 7.2, at: new Date().toISOString(), stale: false } },
    "/api/providers": { providers, presets, excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } },
    "/api/groups": { groups, pools: [], deciders: [], found: true, links: {}, from: {}, models: [{ id: "an/opus", name: "opus", providerName: "AN", icon: "generic" }] },
    "/api/groups/community": { groups: shared, more: false },
    "/api/gateway/history": { cut: false, days: [], routes: [] },
    "/api/library": library,
    "/api/plugins": plugins,
    "/api/plugins/listings": { listings },
    "/api/plugins/market": { listings, state: plugins },
    "/api/plugins/github": { repos: [], topic: "magpie-plugin" },
    "/api/plugins/search": { hits: [] },
    "/api/usage/quotas": [],
    "/api/masking/summary": { days: [], requests: 3, n: 120, distinct: 40, blocked: 0, putBack: 0, notPutBack: 0, hours: [], kinds: [], by: {}, agents: [], providers: [], checked: [], values: [], since: new Date().toISOString() },
    "/api/masking/records": { records: masked, more: false },
    "/api/masking/record": masked[1],
    "/api/masking/sent": { body: JSON.stringify({ model: "claude-opus-4-1", messages: values.map((v) => ({ role: "user", content: `mail ${v.p}` })) }) },
    "/api/masking/values": { values: {} },
  };
  if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:false};` });
  if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
  if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
  if (api[url.pathname]) return json(api[url.pathname]);
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  return fs.readFile(file).then((body) => r.fulfill({ body, contentType }), () => r.fulfill({ status: 404, body: "" }));
}

// the page, its head, a control the head must show, and the layouts it is
// held in (beside the sidebar some of these are in the title bar instead)
const HEADS = [
  { view: "providers", head: "#pvHead", has: "#pvQ", navs: ["side", "top"] },
  { view: "providers", name: "add sheet", head: "#addSheet > .row-head", has: "#addSheet .find", navs: ["side", "top"], open: async (page) => { await openAdd(page); await page.locator("#addSheet .tile").first().waitFor(); } },
  { view: "gallery", head: ".rt-gal-head", has: ".rt-gal-q", navs: ["side", "top"] },
  { view: "masking", query: "&key=" + KEY, head: ".msk-onebar", has: ".msk-back", navs: ["side", "top"] },
  { view: "agents", head: ".ag-head", has: "#agQ", navs: ["top"] },
  { view: "settings", head: ".set-head", has: "#setQ", navs: ["top"] },
  { view: "groups", head: ".rt-gsec > .row-head:first-child", has: ".rt-gnew", navs: ["top"] },
  { view: "library", head: ".lib-head", has: ".lib-tabs > button", navs: ["top"] },
  { view: "plugins", head: ".pm-head", has: ".lib-tabs > button", navs: ["top"] },
];

const frames = (page) => page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(ok))));

// the reader's own wheel, until the head is held: the page has gone further
// than the head's own way to the top
async function hold(page, v, head) {
  const b = await page.locator(v).boundingBox();
  await page.mouse.move(b.x + b.width / 2, b.y + b.height * 0.7);
  const at = () => page.evaluate(([v, head]) => {
    const view = document.querySelector(v), h = view.querySelector(head);
    return { scroll: view.scrollTop, end: view.scrollTop + view.clientHeight >= view.scrollHeight - 1, gap: h.getBoundingClientRect().top - view.getBoundingClientRect().top, position: getComputedStyle(h).position };
  }, [v, head]);
  let a = await at();
  for (let i = 0; i < 40 && a.scroll < 250 && !a.end; i++) {
    const was = a.scroll;
    await page.mouse.wheel(0, 120);
    await page.waitForFunction(([v, was]) => document.querySelector(v).scrollTop !== was, [v, was], { timeout: 5000 }).catch(() => {});
    a = await at();
  }
  await frames(page);
  return at();
}

// each control in the head focused in turn, and how far its ring reaches
// past the top of the view or its sides, where the view clips it
function rings([v, head]) {
  const view = document.querySelector(v), h = view.querySelector(head), vr = view.getBoundingClientRect();
  const out = [], read = [];
  for (const e of h.querySelectorAll("button, input, a[href], [tabindex='0']")) {
    const r = e.getBoundingClientRect();
    if (!r.width || !r.height || e.disabled || getComputedStyle(e).visibility === "hidden") continue;
    e.focus({ preventScroll: true });
    if (document.activeElement !== e || !e.matches(":focus-visible")) continue;
    const s = getComputedStyle(e);
    if (s.outlineStyle === "none") continue;
    const ring = parseFloat(s.outlineWidth) + parseFloat(s.outlineOffset);
    const name = e.id ? "#" + e.id : e.tagName.toLowerCase() + [...e.classList].map((c) => "." + c).join("");
    read.push(name);
    const top = vr.top + view.clientTop - (r.top - ring), left = vr.left + view.clientLeft - (r.left - ring), right = r.right + ring - (vr.left + view.clientLeft + view.clientWidth);
    for (const [side, d] of Object.entries({ top, left, right })) if (d > 0.5) out.push(`${name}'s ring cut ${d.toFixed(1)}px at the ${side}`);
  }
  return { out, read };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a held head keeps its controls' whole focus ring`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const c of HEADS) for (const nav of c.navs) for (const width of [1100, 420]) {
      const name = `${c.name || c.view}, tabs ${nav === "side" ? "in the sidebar" : "across the top"}, ${width}px`;
      await t.test(name, async () => {
        const context = await browser.newContext({ viewport: { width, height: 380 }, reducedMotion: "reduce" });
        await context.addInitScript((n) => { try { localStorage.setItem("magpie.navLayout", n); } catch {} }, nav);
        try {
          const page = await context.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
          await page.route("**/*", serve);
          await page.goto(`http://magpie.test/?view=${c.view}${c.query || ""}`);
          const v = "#view-" + c.view;
          await page.locator(v).waitFor();
          if (c.open) await c.open(page);
          await page.locator(c.has.startsWith("#") ? c.has : `${v} ${c.head} ${c.has}`).first().waitFor();
          const at = await hold(page, v, c.head);
          assert.equal(at.position, "sticky", "the head is one that is held");
          assert(at.scroll > 60, `the page scrolled under it: ${at.scroll}`);
          assert(at.gap >= -2.5 && at.gap <= 4, `held at the view's top: ${at.gap}`);
          // a key pressed first, so a focus that follows is the keyboard's
          await page.keyboard.press("Shift");
          const { out, read } = await page.evaluate(rings, [v, c.head]);
          assert(read.length > 0, "a control of the head was read");
          if (c.has.startsWith("#") && !c.has.includes(" ")) assert(read.includes(c.has), `${c.has} was read: ${read}`);
          if (process.env.RING_SHOTS) {
            await page.locator(c.has.startsWith("#") ? c.has : `${v} ${c.head} ${c.has}`).first().evaluate((e) => e.focus({ preventScroll: true }));
            await page.screenshot({ path: path.join(process.env.RING_SHOTS, `${engine}-${(c.name || c.view).replace(" ", "-")}-${nav}-${width}.png`) });
          }
          assert.deepEqual(out, []);
          assert.deepEqual(errors, []);
        } finally {
          await context.close();
        }
      });
    }
  });
}
