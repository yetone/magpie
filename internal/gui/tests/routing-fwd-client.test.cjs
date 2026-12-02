// Run with Node's test runner and Playwright on the module path; see README.md.
// justforlxz on X: magpie in a cluster behind an ingress drew every client as
// the ingress's pod, by the odd name the cluster's DNS gives it. A request a
// proxy passed on (the route's clientFwd) is named by the client the proxy
// says it came from, by the proxy's address ("192.168.50.5 via 10.42.0.7"),
// each such client its own node; under the pointer it says that address is
// the proxy's word. The request rows, the tray panel and the Usage page's
// request say the same. In every language, at 1100 and 420; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const INGRESS = "10.42.0.7", POD = "ingress-nginx-controller-7d9f.ingress-nginx.svc";

const L = {
  en: { via: (c, p) => `${c} via ${p}`, word: (c, p) => `${c}, as the proxy at ${p} reported it`, computer: "Computer", ip: "Source IP" },
  zh: { via: (c, p) => `${c}（经 ${p}）`, word: (c, p) => `${c}，由 ${p} 上的代理报告`, computer: "电脑", ip: "来源 IP" },
  "zh-TW": { via: (c, p) => `${c}（經 ${p}）`, word: (c, p) => `${c}，由 ${p} 上的代理回報`, computer: "電腦", ip: "來源 IP" },
  ja: { via: (c, p) => `${c}（${p} 経由）`, word: (c, p) => `${c}（${p} のプロキシが伝えたアドレス）`, computer: "コンピューター", ip: "送信元 IP" },
  de: { via: (c, p) => `${c} über ${p}`, word: (c, p) => `${c}, wie der Proxy unter ${p} es meldet`, computer: "Computer", ip: "Quell-IP" },
};

function routes() {
  const now = Date.now(), at = (s) => new Date(now - s * 1000).toISOString();
  const seat = { id: "ds", provider: "deepseek", name: "DeepSeek", who: "key", kind: "key", model: "deepseek-v4" };
  // under way, so each stays on the stage
  const req = (id, extra) => ({ id, seq: id, time: at(5 - id), agent: "dsh", ...extra,
    model: "deepseek-v4", provider: "deepseek", order: [seat], tries: [{ id: seat.id, model: "deepseek-v4", start: at(4), done: false }],
    done: false, status: 0 });
  return [
    req(1, { client: INGRESS, clientName: POD, clientFwd: "192.168.50.5" }),
    req(2, { client: INGRESS, clientName: POD, clientFwd: "192.168.50.6" }), // another client of the same ingress
    req(3, {}), // made on this computer
  ];
}

const gw = { agent: "codex", agentName: "Codex", icon: "codex-color", provider: "relay", providerName: "Relay", host: "team", req: "sol", model: "gpt-6-sol", served: "gpt-6-sol", in: 300, out: 40, ms: 900, status: 200, cost: 0.01, priced: true };
const ROWS = [{ ...gw, t: new Date(Date.now() - 60e3).toISOString(), client_ip: INGRESS, client_fwd: "192.168.50.5" }];

function serve(lang, web = true) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "dsh", name: "DeepSeek Harness", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait") || Number(url.searchParams.get("after"))) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes: routes() });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/caller-keys") return json({ keys: [], accountNames: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/requests") return json({ period: url.searchParams.get("period"), rows: ROWS, offset: 0, total: ROWS.length, calls: ROWS.length, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.01, unpriced: 0, agents: [{ id: "codex", name: "Codex", icon: "codex-color" }] });
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.01, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const launch = (engine) => engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" });

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(L)) {
    const w = L[lang];
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a client a proxy passed on is drawn by its own address`, async (t) => {
        const browser = await launch(engine);
        t.after(() => browser.close());
        const errors = [];
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto("http://magpie.test/?view=routing");
        await page.waitForFunction(() => document.querySelectorAll(".rt-src").length === 3);
        const nodes = await page.locator(".rt-src").evaluateAll((es) => es.map((e) => ({
          sub: e.querySelector("small").textContent, title: e.title, hue: e.style.getPropertyValue("--agent").trim(),
        })));
        const a = w.via("192.168.50.5", INGRESS), b = w.via("192.168.50.6", INGRESS);
        // each client its own node, by its own address, never the pod's
        // cluster name; the proxy's under the pointer
        assert.deepEqual(nodes.map((n) => n.sub).sort(), ["192.168.50.5", "192.168.50.6", "deepseek-v4"], JSON.stringify(nodes));
        const of = (sub) => nodes.find((n) => n.sub === sub || n.sub === sub.split(/[ （]/)[0]);
        assert.equal(of(a).title.split("\n")[0], "DeepSeek Harness · " + a, of(a).title);
        assert.equal(of(b).title.split("\n")[0], "DeepSeek Harness · " + b, of(b).title);
        assert(of(a).title.split("\n").includes(w.word("192.168.50.5", `${POD} (${INGRESS})`)), "the proxy's word under the pointer: " + of(a).title);
        assert.match(of("deepseek-v4").title, /^DeepSeek Harness\ndeepseek-v4/);
        assert.equal(new Set(nodes.map((n) => n.hue)).size, 3, "each client its own colour: " + nodes.map((n) => n.hue));
        // the text itself, not its box: the line's .m cuts it with an ellipsis
        const cut = await page.locator(".rt-src small").evaluateAll((es) => es.filter((e) => [...e.querySelectorAll("*")].concat(e).some((x) => x.scrollWidth > x.clientWidth + 1)).map((e) => e.textContent));
        assert.deepEqual(cut, [], "each small line whole");
        // the rows say it under the pointer, in their node's colour
        await page.locator(".rt-req").nth(2).waitFor();
        const rows = await page.locator(".rt-req").evaluateAll((es) => es.map((e) => ({
          title: e.title, hue: e.querySelector(".asked .ag").style.getPropertyValue("--agent").trim(),
        })));
        const line = (c) => w.computer + ": " + w.word(c, `${POD} (${INGRESS})`);
        const row = (c) => rows.filter((r) => r.title.split("\n").includes(line(c)));
        assert.equal(row("192.168.50.5").length, 1, JSON.stringify(rows));
        assert.equal(row("192.168.50.6").length, 1, JSON.stringify(rows));
        assert.equal(row("192.168.50.5")[0].hue, of(a).hue);
        assert.equal(row("192.168.50.6")[0].hue, of(b).hue);
        const fit = await page.evaluate(() => ({ client: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
        assert(fit.scroll <= fit.client + 1, `the page overflows at ${width}: ${JSON.stringify(fit)}`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-fwd-client.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: the tray panel names a proxy's clients apart`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 360, height: 560 }, reducedMotion: "no-preference" });
    await ctx.addInitScript(() => { try { localStorage.setItem("magpie.panelTab", "routing"); } catch {} });
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", serve("en"));
    await page.goto("http://magpie.test/?mode=panel");
    await page.locator("#panelRouting .pr-req").nth(2).waitFor();
    const who = await page.locator("#panelRouting .pr-who").allTextContents();
    assert.deepEqual(who.slice().sort(), ["DeepSeek Harness", "DeepSeek Harness · 192.168.50.5 via 10.42.0.7", "DeepSeek Harness · 192.168.50.6 via 10.42.0.7"], JSON.stringify(who));
    await page.waitForFunction(() => document.querySelectorAll("#panelRouting .ps-ag").length === 3);
    const on = await page.locator("#panelRouting .ps-ag .ps-name").evaluateAll((es) => es.map((e) => e.querySelector("small")?.textContent || ""));
    assert.deepEqual(on.slice().sort(), ["", "192.168.50.5", "192.168.50.6"], JSON.stringify(on));
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the Usage page's request names the client by the proxy`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      const w = L[lang];
      await t.test(lang, async () => {
        const errors = [];
        const ctx = await browser.newContext({ viewport: { width: 1180, height: 700 }, reducedMotion: "reduce" });
        const p = await ctx.newPage();
        p.setDefaultTimeout(5000);
        p.setDefaultNavigationTimeout(60000);
        p.on("pageerror", (e) => errors.push(e.message));
        await p.route("**/*", serve(lang, false));
        await p.goto("http://magpie.test/");
        await p.locator('[data-view="usage"]').first().click();
        await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
        const rows = p.locator("#ledWrap .led tbody tr.led-row");
        await rows.first().waitFor();
        const ipOf = (d) => d.locator("dt").evaluateAll((dts, label) => {
          const dd = dts.find((dt) => dt.textContent === label)?.nextElementSibling;
          return dd ? { text: dd.textContent, title: dd.title } : null;
        }, w.ip);
        const want = { text: w.via("192.168.50.5", INGRESS), title: w.word("192.168.50.5", INGRESS) };
        let d = await reader.openRequest(p, rows.nth(0));
        assert.deepEqual(await ipOf(d), want);
        await reader.closeRequest(p);
        // the narrowest window: whole, and nothing scrolls sideways
        await p.setViewportSize({ width: 560, height: 700 });
        d = await reader.openRequest(p, rows.nth(0));
        assert.deepEqual(await ipOf(d), want);
        const fit = await p.evaluate(() => {
          const v = document.querySelector("#view-usage"), box = document.querySelector("#ledReqPane .led-box").getBoundingClientRect();
          return { doc: document.documentElement.scrollWidth <= document.documentElement.clientWidth + 1, view: v.scrollWidth <= v.clientWidth + 1, box: box.right <= v.getBoundingClientRect().right + 1 };
        });
        assert.deepEqual(fit, { doc: true, view: true, box: true }, "no sideways scroll at 560");
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
