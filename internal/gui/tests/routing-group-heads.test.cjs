// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord, after v0.1.6248: the providers' names on the Routing
// page's stage open their settings, but a routing group's name there
// opened nothing. A group heads its rows on the stage twice over: a group
// in the group (its heading's name), and the route itself once two
// routes are on the stage. Each heading's name now opens the group's
// editor, as the agent's node and the head do, and clicking the rest of
// the heading still folds it; a route to a provider opens the provider.
// Both engines, every language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.ASSET_DIR || path.resolve(__dirname, "../assets"));
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const M = "gpt-6-astra";
const prov = (id, name) => ({
  id, name, icon: "generic", chat: "https://" + id + ".example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: M, name: "", on: true }], agents: [], fallback: [], headers: {}, routing: "",
  key: { set: true, masked: "sk-…aaa" }, balanceToken: { takes: false, set: false }, proxy: "",
});
const providerList = [prov("relay", "Relay"), prov("keyed", "Keyed")];
const key = (i, extra = {}) => ({ id: `keyed#k${i}`, provider: "keyed", name: "Keyed", who: `keyed-${i}`, kind: "key", model: M, ...extra });
const relay = { id: "relay", provider: "relay", name: "Relay", icon: "generic", kind: "provider", model: M, routing: "" };
const grp = (id, name, members) => ({ id, name, routing: "", members, ready: true, memberInfo: members.map((m) => ({ id: m, ready: true })), offers: [], shared: [] });
const groups = [grp("fast", "Fast lane", ["group/inner", "relay/" + M]), grp("inner", "Inner lane", ["keyed/" + M])];

// nested: one route to Fast lane, two of whose keys are its group Inner
// lane's. two: Codex on Fast lane and Claude Code straight to Relay.
function routes(scene) {
  // in flight, so both stay on the stage (a done one lingers 12s)
  const tries = (o) => [{ id: o[0].id, model: M, start: ago(0.02), done: false }];
  const toGroup = (id, agent) => {
    const order = [key(1, { via: ["inner"] }), key(2, { via: ["inner"] }), relay];
    return { id, seq: id, time: ago(0.02), agent, model: "group/fast", provider: "keyed", done: false, order, tries: tries(order),
      group: { id: "fast", name: "Fast lane", routing: "", members: ["group/inner", "relay/" + M], subs: [{ id: "inner", name: "Inner lane", ref: "group/inner", routing: "order", in: "fast" }], via: ["inner", ""] } };
  };
  if (scene === "nested") return [toGroup(1, "codex")];
  const order = [relay];
  return [toGroup(1, "codex"), { id: 2, seq: 2, time: ago(0.02), agent: "claude", model: M, provider: "relay", done: false, order, tries: tries(order) }];
}

function serve(lang, scene) {
  const providers = { providers: providerList, presets: [], excluded: [], gateway: { running: true, window: true } };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }, { id: "claude", name: "Claude Code", path: "/test/settings.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 2, totals: { requests: 2 }, routes: routes(scene) });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [{ id: "relay/" + M, name: M, providerName: "Relay", icon: "generic" }, { id: "keyed/" + M, name: M, providerName: "Keyed", icon: "generic" }], groups, pools: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json(request.request().method() === "POST" ? providers : {});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

async function open(engine, lang, scene, width, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", serve(lang, scene));
  await page.goto("http://magpie.test/?view=routing");
  await page.locator(".rt-accts li.rt-sub").first().waitFor();
  return { page, errors };
}

const tr = (page, k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
const look = (loc) => loc.evaluate((e) => { const s = getComputedStyle(e); return [s.textDecorationLine, s.textDecorationStyle, s.cursor].join(" "); });
// a heading's name opens the group's editor, by the pointer and by Enter,
// and folds nothing on the way
async function opensGroup(page, head, id, name) {
  const b = head.locator("> b");
  await b.waitFor();
  assert.equal((await b.textContent()).trim(), name);
  assert.equal(await b.getAttribute("title"), await tr(page, "Edit routing group {name}", { name }));
  assert.equal(await b.getAttribute("role"), "button");
  assert.equal(await look(b), "underline dashed pointer");
  const was = await head.getAttribute("aria-expanded");
  for (const how of ["click", "Enter"]) {
    await page.evaluate(() => window.show("routing"));
    await page.waitForFunction(() => !document.querySelector("#view-routing").hidden);
    if (how === "click") await b.click();
    else { await b.focus(); await page.keyboard.press("Enter"); }
    await page.locator("#view-groups .rt-gedit").waitFor();
    assert.equal(await page.locator("#view-groups .rt-gedit input").first().inputValue(), name, how);
    assert.equal(await head.getAttribute("aria-expanded"), was, `${how} folded the heading too`);
  }
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: a group in the group opens its editor from its heading's name`, async (t) => {
        const { page, errors } = await open(engine, lang, "nested", width, t);
        const head = page.locator(".rt-accts li.rt-sub:not(.rt-route)", { hasText: "Inner lane" });
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `nested-${engine}-${lang}-${width}.png`) });
        await opensGroup(page, head, "inner", "Inner lane");
        // the rest of the heading still folds it
        await page.evaluate(() => window.show("routing"));
        await page.waitForFunction(() => !document.querySelector("#view-routing").hidden);
        const was = await head.getAttribute("aria-expanded");
        await head.locator("> code.mdl").click();
        await page.waitForFunction(([w]) => document.querySelector(".rt-accts li.rt-sub:not(.rt-route)").getAttribute("aria-expanded") !== w, [was]);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: with two routes on the stage, a group's route heading opens the group and a provider's the provider`, async (t) => {
        const { page, errors } = await open(engine, lang, "two", width, t);
        const relayHead = page.locator(".rt-accts li.rt-sub.rt-route", { hasText: "Relay" }).filter({ hasNotText: "Fast lane" });
        const rb = relayHead.locator("> b");
        await rb.waitFor();
        assert.equal(await rb.getAttribute("title"), await tr(page, "Open {name} in Providers", { name: "Relay" }));
        assert.equal(await look(rb), "underline dashed pointer");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `two-${engine}-${lang}-${width}.png`) });
        await opensGroup(page, page.locator(".rt-accts li.rt-sub.rt-route", { hasText: "Fast lane" }), "fast", "Fast lane");
        await page.evaluate(() => window.show("routing"));
        await page.waitForFunction(() => !document.querySelector("#view-routing").hidden);
        await rb.click();
        await page.waitForFunction(() => editing === "relay" && !document.querySelector("#modal").hidden);
        assert.deepEqual(errors, []);
      });
    }
  }
}
