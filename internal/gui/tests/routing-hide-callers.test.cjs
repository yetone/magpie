// Run with Node's test runner and Playwright on the module path; see README.md.
// Norharbor_ on X: with Hide accounts on, the Routing page still said the
// other computers' addresses at its left. Hide accounts hides the computers
// requests came from too, their addresses and their names: on the stage, in
// the request rows, in the tray panel, in Usage's requests and under the
// agents from other computers, and under every pointer. An agent's own name
// and 127.0.0.1, which is magpie itself, stay, and switched off they are all
// back. At 1100 and 420; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const ago = (s) => new Date(Date.now() - s * 1000).toISOString();

const seat = { id: "ds", provider: "deepseek", name: "DeepSeek", who: "key", kind: "key", model: "deepseek-v4" };
const req = (id, from) => ({ id, seq: id, time: ago(5 - id), agent: "dsh", ...from, model: "deepseek-v4", provider: "deepseek",
  order: [seat], tries: [{ id: seat.id, model: "deepseek-v4", start: ago(4), done: false }], done: false, status: 0 });
const ROUTES = [
  req(1, { client: "192.168.1.20", clientName: "studio" }),
  req(2, { client: "192.168.1.21" }),
  req(3, { client: "127.0.0.1", clientFwd: "203.0.113.9" }), // through a proxy on this computer
  req(4, {}), // made here
];
// on a day before the trace's, read from the history alone
const OLD = [{ ...req(5, { client: "192.168.1.22", clientName: "attic" }), time: ago(30), done: true, status: 200,
  tries: [{ id: seat.id, model: "deepseek-v4", start: ago(30), done: true, status: 200 }] }];
const gw = { agent: "dsh", agentName: "DeepSeek Harness", icon: "generic", provider: "deepseek", providerName: "DeepSeek", req: "deepseek-v4", model: "deepseek-v4", served: "deepseek-v4",
  in: 10, out: 5, ms: 900, status: 200, cost: 0.01, priced: true };
const ROWS = [
  { ...gw, t: ago(60), client_ip: "192.168.1.24" },
  { ...gw, t: ago(70), client_ip: "127.0.0.1", client_fwd: "203.0.113.7" },
];
const REMOTE = { agents: [
  { addr: "192.168.1.21", device: "192.168.1.21", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k1", keyName: "team", last: ago(5), model: "m-1", provider: "openai", calls: 4 },
  { addr: "192.168.1.20", device: "studio", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k1", keyName: "team", last: ago(10), model: "m-1", provider: "openai", calls: 9 },
  { addr: "127.0.0.1", fwd: "203.0.113.9", device: "203.0.113.9", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k1", keyName: "team", last: ago(20), model: "m-1", provider: "openai", calls: 2 },
  { addr: "10.0.0.5", via: "gpu-1", device: "gpu-1", agent: "opencode", name: "OpenCode", icon: "opencode", keyId: "k1", keyName: "team", last: ago(30), model: "m-1", provider: "openai", calls: 1 },
], devices: [] };
const WHO = /192\.168\.1\.2\d|203\.0\.113\.\d|10\.0\.0\.5|studio|attic|gpu-1/;

async function serve(route) {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"en",theme:"light",web:true};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [{ id: "dsh", name: "DeepSeek Harness", fields: [] }], profiles: [], settings: { lang: "en", theme: "light", guideHidden: true } });
  if (url.pathname === "/api/gateway/trace") {
    if (url.searchParams.has("wait") || Number(url.searchParams.get("after"))) return new Promise(() => {});
    return json({ mine: true, now: new Date().toISOString(), seq: 4, totals: { requests: 4, rerouted: 0, errors: 0 }, routes: ROUTES });
  }
  if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day: "2026-12-30", requests: 1 }], routes: url.searchParams.get("day") ? OLD : [] });
  if (url.pathname === "/api/agents/remote") return json(REMOTE);
  if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
  if (url.pathname === "/api/caller-keys") return json({ keys: [], accountNames: {} });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname === "/api/plugins") return json({ plugins: [] });
  if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", calls: [] } });
  if (url.pathname === "/api/usage/quotas") return json([]);
  const sums = { calls: 2, errors: 0, input: 20, output: 10, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.02 };
  if (url.pathname === "/api/usage/requests") return json({ ...sums, period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, prices: {}, agents: [{ id: "dsh", name: "DeepSeek Harness", icon: "generic" }] });
  if (url.pathname === "/api/usage") return json({ ...sums, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
  if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  return route.fulfill({ body: await fs.readFile(file), contentType });
}

// said is every word under sel a person can read, the tooltips and what a
// screen reader says among them, a line each.
const said = (page, sel) => page.locator(sel).evaluateAll((es) => es.flatMap((e) => [e, ...e.querySelectorAll("*")].flatMap((x) =>
  [...[...x.childNodes].filter((n) => n.nodeType === 3).map((n) => n.data), x.title, x.getAttribute("aria-label")])).filter((s) => s && s.trim()).join("\n"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420, 360]) {
    const panel = width === 360;
    test(`${engine} ${panel ? "tray panel" : width}: Hide accounts hides the computers requests came from`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const open = async (url, hidden) => {
        const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        await ctx.addInitScript((on) => { try {
          localStorage.setItem("magpie.panelTab", "routing");
          localStorage.setItem("magpie.maskEmails", on ? "1" : "0");
        } catch {} }, hidden);
        const page = await ctx.newPage();
        page.errors = [];
        page.on("pageerror", (e) => page.errors.push(e.message));
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        await page.route("**/*", serve);
        await page.goto("http://magpie.test/" + url);
        return page;
      };
      // each place, with what it must say with the accounts shown, so a
      // place that says nothing can't pass as hidden
      const places = panel ? [["the panel", "?mode=panel", "#panelRouting", ["studio", "192.168.1.21", "203.0.113.9"], async (page) => {
        await page.locator("#panelRouting .pr-req").nth(3).waitFor();
      }]] : [
        ["the stage", "?view=routing", ".rt-src", ["studio", "192.168.1.20", "192.168.1.21", "203.0.113.9"], async (page) => {
          await page.waitForFunction(() => document.querySelectorAll(".rt-src").length === 4);
        }],
        ["the rows", "?view=routing", ".rt-req", ["studio", "192.168.1.20", "192.168.1.21", "203.0.113.9"], async (page) => {
          await page.locator(".rt-req").nth(3).waitFor();
        }],
        ["a past day's rows", "?view=routing", ".rt-req", ["attic", "192.168.1.22"], async (page) => {
          await page.locator(".rt-req").nth(3).waitFor();
          await page.locator(".rt-day").nth(1).evaluate((b) => b.click());
          await page.waitForFunction(() => document.querySelectorAll(".rt-req").length === 1);
        }],
        // a request's own page, opened from Usage's list as the reader does
        ...[["a request from another computer", "192.168.1.24"], ["a request a proxy passed on", "203.0.113.7"]].map(([name, ip], i) =>
          [name, "?view=usage&tab=requests", "#ledReqPane .led-detail", [ip], async (page) => {
            await reader.openRequest(page, page.locator("#ledWrap .led tbody tr.led-row").nth(i));
          }]),
        ["Other computers", "?view=agents", "#agents + .remote-agents", ["studio", "192.168.1.20", "192.168.1.21", "203.0.113.9", "gpu-1"], async (page) => {
          await page.locator("#view-agents .ra-head .opt").first().waitFor({ state: "attached" });
          const tab = page.locator('#view-agents .ra-head .opt[data-seg="others"]');
          if (await tab.isVisible()) await tab.click();
          else await tab.evaluate((b) => b.click());
          await page.locator("#agents + .remote-agents .ra-row").nth(3).waitFor();
        }],
      ];
      for (const [name, url, sel, words, ready] of places) {
        const shown = await open(url, false);
        await ready(shown);
        const plain = await said(shown, sel);
        for (const w of words) assert(plain.includes(w), `${name} says ${w} with the accounts shown:\n${plain}`);
        assert.deepEqual(shown.errors, []);
        await shown.context().close();

        const page = await open(url, true);
        await ready(page);
        const hidden = await said(page, sel);
        assert.doesNotMatch(hidden, WHO, `${name} with the accounts hidden`);
        // the whole page, wherever else it says them
        assert.doesNotMatch(await said(page, "body"), WHO, `the page of ${name} with the accounts hidden`);
        assert.match(hidden, name === "Other computers" ? /OpenCode/ : name.startsWith("a request ") ? /deepseek-v4/ : /DeepSeek/, `${name} still says its agents`);
        if (plain.includes("127.0.0.1")) assert(hidden.includes("127.0.0.1"), `${name} keeps 127.0.0.1:\n${hidden}`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${name.replace(/\W+/g, "-")}.png`) });
        }
        // the switch on the page itself has them back
        if (name === "the stage") {
          await page.locator("#rtMask").click();
          await page.waitForFunction(() => [...document.querySelectorAll(".rt-src small")].some((e) => e.textContent === "studio"));
          assert.match(await said(page, sel), /192\.168\.1\.20/, "the address under the pointer is back");
        }
        assert.deepEqual(page.errors, []);
        await page.context().close();
      }
    });
  }
}
