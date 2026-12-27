// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's page starts without the scripts and stylesheets only the
// window's pages need (panel_page.go), which its process held for nothing.
// What it leaves for later is read once, when it is wanted: the Routing tab
// as it is pointed at or opened, all of it before a page of the window's
// opens in the panel. Everything then shows as in a page that had it all
// from the start. In Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const playwright = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const go = fs.readFileSync(path.join(__dirname, "../panel_page.go"), "utf8");
const list = (name) => [...go.split(`var ${name} = []string{`)[1].split("\n}")[0].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
const scripts = list("windowScripts"), styles = [...list("sharedStyles"), ...list("pageStyles")];
// the page as the server gives the panel (panel_page_test.go holds it to this)
function panelPage(html) {
  for (const s of scripts) html = html.replace(`<script src="${s}">`, `<script type="late" src="${s}">`);
  for (const s of styles) html = html.replace(`<link rel="stylesheet" href="${s}">`, `<link rel="late" href="${s}">`);
  return html.replace('<script src="app.js"></script>\n', (s) => s + '<script src="lateparts.js"></script>\n<script src="panelparts.js"></script>\n');
}

const now = Date.now(), H = 3600e3;
const iso = (n) => new Date(n).toISOString();
const seat = { id: "relay:team", provider: "relay", name: "Relay", kind: "key", who: "team", model: "gpt-6-sol" };
const routes = [1, 2, 3].map((i) => ({ id: i, seq: i, time: iso(now - i * 60e3), agent: "codex", session: "s" + i, model: "relay/gpt-6-sol", provider: "relay", order: [seat],
  tries: [{ id: seat.id, model: "gpt-6-sol", start: iso(now - i * 60e3), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 300, tokens: 1000 }));
const agents = ["codex", "claude"].map((id) => ({ id, name: id, path: "/test/" + id, env: true, wired: true, 
  fields: [{ key: "model", label: "model", value: "magpie/relay/gpt-6-sol", options: [{ value: "magpie/relay/gpt-6-sol", ref: "relay/gpt-6-sol", label: "gpt-6-sol", group: "Relay", icon: "generic" }] }] }));
const group = { id: "team", name: "Team", routing: "order", affinity: "", members: ["relay/gpt-6-sol"] };
const quotas = [{ provider: "claude", name: "Claude Code", icon: "claude-color", user: "a@example.com", plan: "Pro", readAt: iso(now), windows: [
  { name: "5 hours", used: 28, period: 5 * 3600, startsAt: iso(now - 3 * H), resetsAt: iso(now + 2 * H) }] }];
const artifacts = [{ id: "art1", title: "Page 1", url: "http://127.0.0.1:3425/a/art1/", updated: iso(now - H), versions: [{ n: 1, url: "http://127.0.0.1:3425/a/art1/v/1/" }] }];
const answers = {
  "/api/state": { agents, profiles: [], settings: { lang: "en", theme: "light", tray: "panel", guideHidden: true } },
  "/api/gateway/trace": { mine: true, now: iso(now), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes },
  "/api/gateway/history": { cut: false, days: [], routes: [] },
  "/api/gateway/session-titles": { titles: {} },
  "/api/groups": { groups: [group], models: [] },
  "/api/groups/saved": { period: "30d", cost: 12.5, alone: 63.8, calls: 40, groups: [], days: [] },
  "/api/providers": { providers: [{ id: "relay", name: "Relay", icon: "generic", kind: "key", on: true, models: [{ id: "gpt-6-sol", name: "gpt-6-sol" }], apis: [] }], presets: [], excluded: [], gateway: { running: true, window: true } },
  "/api/usage/quotas": quotas,
  "/api/plugins": { plugins: [] },
  "/api/artifacts": { artifacts },
  "/api/library": { skills: [], mcp: [], env: [], instructions: [], agents: [{ id: "codex", name: "codex" }], env_agents: ["codex"] },
};

async function open(t, engine, { whole = false, tab = "", saved = true, fail = () => false, motion = "reduce" } = {}) {
  const browser = await playwright[engine].launch();
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 400, height: 640 }, reducedMotion: motion });
  const page = await ctx.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const asked = [], errors = [], apis = [], fits = [];
  page.on("pageerror", (e) => errors.push(e.message));
  if (tab) await page.addInitScript((v) => localStorage.setItem("magpie.panelTab", v), tab);
  await page.route("**/*", async (route) => {
    const url = new URL(route.request().url()), name = url.pathname.slice(1);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs = {lang:"en",theme:"light",web:true};' });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/window/fit") fits.push(url.search);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname === "/api/gateway/trace" && url.searchParams.has("wait")) return new Promise(() => {});
    if (url.pathname === "/api/groups/saved" && !saved) return route.fulfill({ json: {} });
    if (url.pathname.startsWith("/api/")) apis.push(url.pathname + url.search);
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: answers[url.pathname] || {} });
    if (scripts.includes(name) || styles.includes(name)) {
      asked.push(name);
      if (await fail(name)) return route.abort();
      if (name === scripts[0]) await new Promise((r) => setTimeout(r, 300));
    }
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    let body;
    try { body = fs.readFileSync(file); } catch { return route.fulfill({ status: 404 }); }
    if (url.pathname === "/" && !whole) body = panelPage(body.toString());
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".json": "application/json" }[path.extname(file)];
    return route.fulfill({ body, contentType });
  });
  await page.goto("http://magpie.test/?mode=panel");
  await page.locator(tab ? `#ptabs [data-ptab="${tab}"].on` : '.row.agent[data-id="codex"]').waitFor();
  return { page, asked, errors, apis, fits };
}
const tabTo = (page, tab) => page.locator(`#ptabs [data-ptab="${tab}"]`).click();
// what the tab shows, its clock and ages left out: two pages are never asked
// in one second
const routing = async (page) => {
  await page.locator("#panelRouting").getByText("gpt-6-sol").first().waitFor();
  return page.locator("#panelRouting").evaluate((box) => {
    const text = box.innerText.replace(/\d+:\d\d(:\d\d)?|\d+ ?(s|m|min|sec)\b( ago)?/g, "#");
    const seen = [...box.querySelectorAll("*")].slice(0, 60).map((e) => {
      const s = getComputedStyle(e);
      return [e.className?.baseVal ?? e.className, s.display, s.color, s.fontSize, s.padding, s.borderRadius].join("|");
    });
    return { text, seen };
  });
};
const shared = "plugins/routing/shared.css";
const tabParts = [shared, "plugins/routing/routing.css", "plugins/routing/client.js"];

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  test(`${engine}: the panel asks for none of the window's parts until the Routing tab`, { timeout: 90000 }, async (t) => {
    const { page, asked, errors, apis } = await open(t, engine, { saved: false });
    for (const tab of ["art", "usage", "stats", "agents"]) {
      const b = page.locator(`#ptabs [data-ptab="${tab}"]`);
      if (await b.isVisible()) await b.click();
      await page.waitForTimeout(150);
    }
    assert.deepEqual(asked, []);
    // what the kept scripts and styles need of the parts left out
    assert.match(await page.evaluate(() => codexHeld([])), /0\.163/);
    const pii = await page.evaluate(() => {
      const e = document.body.appendChild(Object.assign(document.createElement("i"), { className: "pii" }));
      const s = getComputedStyle(e).filter;
      e.remove();
      return s;
    });
    assert.match(pii, /blur/, "a masked name isn't blurred in the panel");
    await page.locator('.row.agent[data-id="codex"]').click({ button: "right" });
    await page.getByText("Add environment variable", { exact: true }).waitFor();
    // the agent's own settings, whose rows Settings draws
    await page.getByRole("menuitem", { name: "codex settings", exact: true }).click();
    await page.locator("#modal .editor.agent-prefs").waitFor();
    assert.equal(await page.locator("#modal .editor.agent-prefs #fullContextRow").count(), 1);
    await page.keyboard.press("Escape");
    await page.locator("#modal").waitFor({ state: "hidden" });
    await page.evaluate(() => show("agents"));
    assert.deepEqual(asked, []);

    await tabTo(page, "routing");
    const got = await routing(page);
    assert.deepEqual(asked, tabParts);
    // the tab asks for what it shows as in a page that had it
    for (let i = 0; i < 40 && !apis.includes("/api/usage?period=today"); i++) await page.waitForTimeout(50);
    assert.ok(apis.includes("/api/usage?period=today"), apis.join(" "));
    const all = await open(t, engine, { whole: true, saved: false });
    await tabTo(all.page, "routing");
    assert.deepEqual(got, await routing(all.page));
    // and again: it is there already
    await tabTo(page, "agents");
    await tabTo(page, "routing");
    await page.waitForTimeout(150);
    assert.equal(asked.length, tabParts.length);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a pointer over the Routing tab has it ready`, { timeout: 60000 }, async (t) => {
    const { page, asked, errors } = await open(t, engine, { saved: false });
    await page.locator('#ptabs [data-ptab="routing"]').hover();
    await page.waitForFunction(() => window.routingAddMember);
    assert.deepEqual(asked, tabParts);
    assert.equal(await page.evaluate(() => document.body.dataset.ptab), "agents");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the panel goes to Routing's height in one glide`, { timeout: 90000 }, async (t) => {
    const now = await open(t, engine, { saved: false, motion: "no-preference" });
    const was = await open(t, engine, { saved: false, motion: "no-preference", whole: true });
    await was.page.locator("#panelRouting").getByText("gpt-6-sol").first().waitFor({ state: "attached" });
    const went = [];
    for (const { page, fits, errors } of [was, now]) {
      await page.waitForTimeout(400);
      const n = fits.length;
      await tabTo(page, "routing");
      await routing(page);
      await page.waitForTimeout(400);
      went.push(fits.slice(n));
      assert.deepEqual(errors, []);
    }
    assert.equal(went[0].length, 1);
    assert.match(went[0][0], /&ms=240&/);
    assert.deepEqual(went[1], went[0]);
  });

  test(`${engine}: a panel left on Routing opens on it`, { timeout: 60000 }, async (t) => {
    const { page, asked, errors } = await open(t, engine, { tab: "routing" });
    await routing(page);
    assert.deepEqual(asked, tabParts);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a part that didn't come is asked for again`, { timeout: 60000 }, async (t) => {
    let down = true;
    const { page, asked, errors, fits } = await open(t, engine, { saved: false, fail: (name) => down && name === tabParts.at(-1) });
    await page.waitForTimeout(300);
    const n = fits.length;
    await tabTo(page, "routing");
    await page.locator("#status.err").waitFor();
    await page.waitForTimeout(100);
    assert.equal(fits.length, n + 1, "the panel is as tall as what the tab has");
    down = false;
    await tabTo(page, "agents");
    await tabTo(page, "routing");
    await routing(page);
    assert.equal(asked.at(-1), tabParts.at(-1));
    for (const f of tabParts.slice(0, -1)) assert.equal(asked.filter((n) => n === f).length, 1);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: what the groups saved wears its styles without the Routing page's script`, { timeout: 60000 }, async (t) => {
    const look = async (whole) => {
      const { page, asked, errors } = await open(t, engine, { whole });
      const strip = page.locator(".sv-strip");
      await strip.waitFor();
      const got = await strip.evaluate((e) => [e, ...e.querySelectorAll("*")].map((n) => {
        const s = getComputedStyle(n);
        return [n.getAttribute("class"), s.display, s.color, s.padding, s.fontSize, s.background, s.borderRadius].join("|");
      }));
      assert.deepEqual(errors, []);
      return { got, asked };
    };
    const late = await look(false), whole = await look(true);
    assert.deepEqual(late.got, whole.got);
    assert.deepEqual(late.asked, [shared]);
  });

  test(`${engine}: what the groups saved is drawn once its stylesheet is here`, { timeout: 60000 }, async (t) => {
    let come, ask;
    const held = new Promise((ok) => (come = ok)), wanted = new Promise((ok) => (ask = ok));
    const { page, errors } = await open(t, engine, { fail: async (name) => { if (name === shared) { ask(); await held; } } });
    await wanted;
    assert.equal(await page.locator(".sv-strip").count(), 0);
    come();
    await page.locator(".sv-strip").waitFor();
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a page of the window's opens in the panel as it did`, { timeout: 120000 }, async (t) => {
    const late = await open(t, engine), whole = await open(t, engine, { whole: true });
    // each of them once, the scripts run in the page's order, whichever comes
    // first
    await late.page.evaluate(() => {
      window.ran = [];
      document.addEventListener("load", (e) => { if (e.target.localName === "script") ran.push(new URL(e.target.src).pathname.slice(1)); }, true);
    });
    await late.page.evaluate(() => show("library"));
    assert.deepEqual(await late.page.evaluate(() => ran), scripts);
    assert.deepEqual([...late.asked].sort(), [...scripts, ...styles].sort());
    assert.deepEqual(late.asked.filter((n) => n.endsWith(".js")), scripts);
    assert.equal(await late.page.locator('script[type="late"], link[rel="late"]').count(), 0);
    const sheets = (p) => p.evaluate(() => [...document.styleSheets].map((s) => s.href && new URL(s.href).pathname).filter(Boolean));
    assert.deepEqual(await sheets(late.page), await sheets(whole.page));
    const pages = (p) => p.evaluate(() => magpie.pages().sort());
    assert.deepEqual(await pages(late.page), await pages(whole.page));
    const shown = (p, v) => p.evaluate(async (v) => {
      await show(v);
      await new Promise((r) => setTimeout(r, 250));
      const main = document.getElementById("view-" + v);
      return { hidden: main.hidden, text: main.innerText.replace(/\d+:\d\d(:\d\d)?|\d+ ?(s|m|min|sec)\b( ago)?/g, "#") };
    }, v);
    for (const v of ["providers", "plugins", "settings", ...await pages(whole.page)]) {
      const [a, b] = await Promise.all([shown(late.page, v), shown(whole.page, v)]);
      assert.deepEqual(a, b, v);
    }
    assert.deepEqual(late.errors, whole.errors);
  });
}
