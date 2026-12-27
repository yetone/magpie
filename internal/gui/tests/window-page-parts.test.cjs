// Run with Node's test runner and Playwright on the module path; see README.md.
// The window's page starts without the scripts of the Library's and
// Routing's pages (mainPage in panel_page.go), the two largest it has but
// for its own, and without the stylesheets only one page wears. Each is read
// as one of their pages is first opened, or a
// button that opens one is pressed, and everything then shows as in a page
// that had it from the start: the sidebar and its tabs, the page itself,
// what other pages ask of them, a link into them. In Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const playwright = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const go = fs.readFileSync(path.join(__dirname, "../panel_page.go"), "utf8");
const list = (name) => [...go.split(`var ${name} = []string{`)[1].split("\n}")[0].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
const scripts = list("pageScripts"), styles = list("pageStyles");
// a page's stylesheet is asked for ahead of its scripts
const partsOf = (plugin) => [...styles, ...scripts].filter((s) => s.startsWith(`plugins/${plugin}/`));
const LIBRARY = partsOf("library"), ROUTING = partsOf("routing");
// the page as the server gives the window (panel_page_test.go holds it to this)
function mainPage(html) {
  for (const s of scripts) html = html.replace(`<script src="${s}">`, `<script type="late" src="${s}">`);
  for (const s of styles) html = html.replace(`<link rel="stylesheet" href="${s}">`, `<link rel="late" href="${s}">`);
  return html.replace(`src="${scripts.at(-1)}"></script>\n`, (s) => s + '<script src="lateparts.js"></script>\n<script src="windowparts.js"></script>\n');
}

const now = Date.now(), H = 3600e3;
const iso = (n) => new Date(n).toISOString();
const seat = { id: "relay:team", provider: "relay", name: "Relay", kind: "key", who: "team", model: "gpt-6-sol" };
const route = (i) => ({ id: i, seq: i, time: iso(now - i * 60e3), agent: "codex", session: "s" + i, model: "relay/gpt-6-sol", provider: "relay", order: [seat], routing: "order", reason: "first",
  tries: [{ id: seat.id, model: "gpt-6-sol", start: iso(now - i * 60e3), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 300, tokens: 1000 });
const group = { id: "team", name: "Team", routing: "order", affinity: "", members: ["relay/gpt-6-sol"] };
const quotas = [{ provider: "claude", name: "Claude Code", icon: "claude-color", user: "ada@example.com", plan: "Pro", readAt: iso(now), windows: [
  { name: "5 hours", used: 28, period: 5 * 3600, startsAt: iso(now - 3 * H), resetsAt: iso(now + 2 * H) }] }];
const answers = {
  "/api/state": { agents: [], profiles: [], settings: { lang: "en", theme: "light", guideHidden: true } },
  "/api/gateway/trace": { mine: true, now: iso(now), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes: [1, 2, 3].map(route) },
  "/api/gateway/history": { cut: false, days: [], routes: [] },
  "/api/gateway/session-titles": { titles: {} },
  "/api/groups": { groups: [group], models: [{ id: "relay/gpt-6-sol", name: "gpt-6-sol", provider: "relay", providerName: "Relay", icon: "generic" }] },
  "/api/groups/saved": { period: "30d", cost: 0, alone: 0, calls: 0, groups: [], days: [] },
  "/api/providers": { providers: [{ id: "relay", name: "Relay", icon: "generic", kind: "key", on: true, models: [{ id: "gpt-6-sol", name: "gpt-6-sol" }], apis: [] }], presets: [], subs: [] },
  "/api/usage/quotas": quotas,
  "/api/plugins": { plugins: [] },
  "/api/artifacts": { artifacts: [{ id: "art1", title: "Page 1", url: "http://127.0.0.1:3425/a/art1/", updated: iso(now - H), versions: [{ n: 1, url: "http://127.0.0.1:3425/a/art1/v/1/" }] }] },
  "/api/library": {
    dir: "/test/library", backups: "/test/backups", home: "/test", agents: [{ id: "codex", name: "Codex", icon: "generic", instructions: "/test/AGENTS.md" }],
    instructions: { shared: "Be brief.", sets: [{ id: "default", name: "", on: true, text: "Be brief." }], agents: [{ agent: "codex", name: "Codex", icon: "generic", path: "/test/AGENTS.md", on: true, extra: "", own: 0 }] },
    foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
  },
};

async function open(t, engine, { whole = false, url = "/?view=usage", kept = {}, lang = "en", hide = "", slow = 0, fail = () => false, broken = false, adds = 0, api = {}, boot = {} } = {}) {
  const browser = await playwright[engine].launch();
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 1100, height: 760 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const asked = [], errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.addInitScript((o) => { if (!sessionStorage.up) { sessionStorage.up = 1; for (const [k, v] of Object.entries(o)) localStorage.setItem(k, v); } }, kept);
  const said = { ...answers, "/api/state": { ...answers["/api/state"], settings: { ...answers["/api/state"].settings, lang } }, ...api };
  await page.route("**/*", async (route) => {
    const at = new URL(route.request().url()), name = at.pathname.slice(1);
    if (at.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true, ...boot, pluginConfig: hide ? { library: { hide } } : {} })};` });
    if (at.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (at.pathname === "/api/gateway/trace" && at.searchParams.has("wait")) return new Promise(() => {});
    if (at.pathname.startsWith("/api/")) return route.fulfill({ json: said[at.pathname] || {} });
    if (name === "quotaall.js" && adds) await new Promise((r) => setTimeout(r, adds));
    if (scripts.includes(name) || styles.includes(name)) {
      asked.push(name);
      if (fail(name)) return route.abort();
      if (slow) await new Promise((r) => setTimeout(r, slow));
      if (broken && scripts.includes(name)) return route.fulfill({ contentType: "text/javascript", body: `throw new Error("broken")` });
    }
    const file = path.join(assets, at.pathname === "/" ? "index.html" : at.pathname);
    let body;
    try { body = fs.readFileSync(file); } catch { return route.fulfill({ status: 404 }); }
    if (at.pathname === "/" && !whole) body = mainPage(body.toString());
    // what is late still as app.js has run
    if (name === "app.js") body = body + `\n;window.lateThen = [...document.querySelectorAll('script[type="late"]')].map((s) => s.getAttribute("src").split("?")[0]);`;
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".json": "application/json" }[path.extname(file)];
    return route.fulfill({ body, contentType });
  });
  await page.goto("http://magpie.test" + url);
  await page.waitForFunction(() => document.querySelector("main.view:not([hidden])"));
  return { page, asked, errors, says: said };
}
const nav = (page, v) => page.locator(`#nav button[data-view="${v}"]`).first();
const shown = (page) => page.evaluate(() => document.querySelector("main.view:not([hidden])")?.id.slice(5));
const shows = (page, v) => page.waitForFunction((v) => document.querySelector("main.view:not([hidden])")?.id === "view-" + v, v);
// what a page shows, its clock and ages left out, and how it is styled
const looks = (page, v) => page.locator("#view-" + v).evaluate((box) => ({
  text: box.innerText.replace(/\d+:\d\d(:\d\d)?|\d+ ?(s|m|min|sec)\b( ago)?/g, "#"),
  seen: [...box.querySelectorAll("*")].slice(0, 120).map((e) => {
    const s = getComputedStyle(e), b = e.getBoundingClientRect();
    return [e.className?.baseVal ?? e.className, s.display, s.color, s.fontSize, s.padding, Math.round(b.x), Math.round(b.width)].join("|");
  }),
}));
// the two pages show the same v, once either has come to rest
async function same(late, whole, v) {
  let is, was;
  for (const end = Date.now() + 15000; Date.now() < end; await late.waitForTimeout(150)) {
    [is, was] = await Promise.all([looks(late, v), looks(whole, v)]);
    if (JSON.stringify(is) === JSON.stringify(was)) return;
  }
  assert.deepEqual(is, was, v);
}
const READY = { routing: "gpt-6-sol", groups: "Team", artifacts: "Page 1", library: "Codex" };
const ready = (page, v) => page.locator("#view-" + v).getByText(READY[v]).first().waitFor();

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  test(`${engine}: the window asks for a page's script as the page is opened, and shows it as ever`, { timeout: 180000 }, async (t) => {
    const late = await open(t, engine), whole = await open(t, engine, { whole: true });
    await late.page.waitForTimeout(800);
    assert.deepEqual(late.asked, [], "a script or stylesheet came before its page was wanted");
    const side = (page) => page.evaluate(() => [[...document.querySelectorAll("#nav [data-view]")].map((b) => [b.dataset.view, b.hidden, b.innerText]), [...document.querySelectorAll("main.view")].map((m) => m.id)]);
    assert.deepEqual(await side(late.page), await side(whole.page), "the sidebar, or the pages' order");
    const named = (page) => page.evaluate(() => ["routing", "groups", "gallery", "library", "artifacts"].map((v) => {
      const { title, icon, under, loads } = magpie.page(v);
      return { v, name: pageName(v), title, icon, under, loads };
    }));
    assert.deepEqual(await named(late.page), await named(whole.page), "what a page is said to be before its script is here");
    let had = [];
    for (const [v, files] of [["routing", ROUTING], ["artifacts", LIBRARY], ["library", []], ["groups", []]]) {
      for (const { page } of [late, whole]) {
        await nav(page, v).click();
        await shows(page, v);
        await ready(page, v);
      }
      had = [...had, ...files];
      assert.deepEqual(late.asked, had, v);
      await same(late.page, whole.page, v);
    }
    assert.deepEqual(late.errors, []);
    assert.equal(await late.page.evaluate(() => document.querySelectorAll('script[type="late"]').length), 0);
  });

  for (const [v, sheet] of [["sessions", "plugins/sessions/sessions.css"], ["masking", "plugins/redact/redact.css"], ["skydive", "plugins/skydive/page.css"]]) {
    test(`${engine}: ${v} is shown once its stylesheet is here, in its place among the others`, { timeout: 120000 }, async (t) => {
      const boot = { skydive: true }; // as in the Mac app's own window, which alone has it
      const late = await open(t, engine, { slow: 500, boot }), whole = await open(t, engine, { whole: true, boot });
      const sheets = (page) => page.evaluate(() => [...document.styleSheets].map((s) => s.href && new URL(s.href).pathname.slice(1)).filter(Boolean));
      assert.deepEqual(await sheets(late.page), (await sheets(whole.page)).filter((s) => !styles.includes(s)));
      await late.page.evaluate((v) => { window.come = show(v); }, v);
      await late.page.waitForTimeout(150);
      assert.deepEqual(late.asked, [sheet]);
      assert.equal(await shown(late.page), "usage", "the page came before its stylesheet");
      await whole.page.evaluate((v) => show(v), v);
      for (const { page } of [late, whole]) await shows(page, v);
      await same(late.page, whole.page, v);
      assert.deepEqual(await sheets(late.page), (await sheets(whole.page)).filter((s) => s === sheet || !styles.includes(s)));
      assert.deepEqual(late.asked, [sheet]);

      // a window that opens on it: not a moment of it without
      const first = await open(t, engine, { slow: 500, url: "/", boot, kept: { "magpie.lastView": v } });
      await shows(first.page, v);
      assert.ok((await sheets(first.page)).includes(sheet), "the page came before its stylesheet");
      assert.deepEqual(await sheets(first.page), await sheets(late.page));
      assert.deepEqual(first.asked, [sheet]);
      for (const { errors } of [late, whole, first]) assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the page's styles are up to date while a stylesheet is on its way`, { timeout: 60000 }, async (t) => {
    const { page, errors } = await open(t, engine, { slow: 500 });
    const got = await page.evaluate(async () => {
      const b = document.querySelector('#nav [data-view="usage"]'), display = () => getComputedStyle(b).display;
      const had = display(), out = [];
      const come = lateParts.styles("plugins/library/library.css").then(() => out.push("here"));
      await new Promise((ok) => setTimeout(ok, 100));
      b.style.display = "none";
      out.push(display());
      b.style.display = "";
      out.push(display() === had);
      await come;
      return out;
    });
    assert.deepEqual(got, ["none", true, "here"]);
    assert.deepEqual(errors, []);
  });

  for (const [v, files] of [["library", LIBRARY], ["groups", ROUTING]]) {
    test(`${engine}: a window that opens on ${v} has its script from the start`, { timeout: 120000 }, async (t) => {
      const { page, asked, errors } = await open(t, engine, { url: v === "library" ? "/?view=library" : "/", kept: { "magpie.lastView": v } });
      await ready(page, v);
      assert.equal(await shown(page), v);
      assert.deepEqual(asked, files);
      // run where it stood, ahead of app.js
      assert.deepEqual(await page.evaluate(() => window.lateThen), scripts.filter((f) => !files.includes(f)));
      const order = await page.evaluate(() => [...document.scripts].map((s) => new URL(s.src || "x:/", location).pathname.slice(1)));
      assert.ok(order.indexOf(files.at(-1)) > 0 && order.indexOf(files.at(-1)) < order.indexOf("app.js"), order.join());
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: the sidebar lists the Library's tabs before its script is here`, { timeout: 180000 }, async (t) => {
    const kept = { "magpie.libUntaken": "rules,commands" };
    const { page, asked } = await open(t, engine, { kept, hide: "hooks, rtk", lang: "de" });
    const was = await page.evaluate(() => magpie.call("library", "tabs"));
    assert.deepEqual(asked, []);
    const { page: whole } = await open(t, engine, { whole: true, kept, hide: "hooks, rtk", lang: "de" });
    // the same until the library is read
    assert.deepEqual(was.map(([id]) => id).filter((id) => ["rules", "commands", "hooks", "rtk"].includes(id)), []);
    const { page: gate } = await open(t, engine, { kept: { "magpie.libAgentless": "1" } });
    assert.deepEqual((await gate.evaluate(() => magpie.call("library", "tabs"))).map(([id]) => id), ["instructions", "memory", "mcp", "skills"]);
    const real = await whole.evaluate(() => magpie.call("library", "tabs"));
    const plain = (l) => l.map(([id, name]) => [id, String(name).replace(/ ?\d+$/, "")]);
    for (const [id, name] of plain(real)) if (was.some(([w]) => w === id)) assert.deepEqual(plain(was).find(([w]) => w === id), [id, name]);
    assert.ok(was.length > 5, JSON.stringify(was));
  });

  test(`${engine}: the button that hides the accounts is one with the others from the start`, { timeout: 120000 }, async (t) => {
    const { page, errors } = await open(t, engine);
    await page.evaluate(() => { window.maskWas = document.querySelector("#rtMask"); });
    const pressed = () => page.evaluate(() => ["#rtMask", "#usageMask"].map((s) => document.querySelector(s).getAttribute("aria-pressed")));
    const was = await pressed();
    assert.equal(was[0], was[1]);
    await nav(page, "routing").click();
    await shows(page, "routing");
    await ready(page, "routing");
    assert.equal(await page.evaluate(() => document.querySelectorAll("#rtMask").length === 1 && document.querySelector("#rtMask") === window.maskWas), true);
    assert.deepEqual(await pressed(), was);
    await page.locator("#rtMask").evaluate((b) => b.click());
    await page.waitForFunction((was) => document.querySelector("#rtMask").getAttribute("aria-pressed") !== was, was[0]);
    const is = await pressed();
    assert.equal(is[0], is[1], "Usage's button didn't follow");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a press has the script on its way, and the last page asked for is shown`, { timeout: 120000 }, async (t) => {
    const { page, asked, errors } = await open(t, engine, { slow: 700 });
    await nav(page, "routing").dispatchEvent("pointerdown", { button: 0 });
    await page.waitForTimeout(150);
    assert.deepEqual(asked, ROUTING);
    await nav(page, "routing").click();
    assert.equal(await shown(page), "usage", "an empty page was shown");
    await nav(page, "providers").click();
    await shows(page, "providers");
    await page.waitForFunction(() => window.routingFind);
    await page.waitForTimeout(300);
    assert.equal(await shown(page), "providers", "the page left for another came all the same");
    assert.deepEqual(asked, ROUTING);
    assert.deepEqual(errors, []);
  });

  // Agents, the page a window starts from, is gone in gateway mode: the way off
  // it is not taken while the page asked for is still on its way
  for (const v of ["sessions", "library", "groups"]) {
    test(`${engine}: in gateway mode a window that opens on ${v} stays on it`, { timeout: 60000 }, async (t) => {
      const views = [], gateway = { gatewayMode: "on", gatewayOn: true, gatewayWhy: "on" };
      const { page, errors } = await open(t, engine, {
        slow: 300, kept: { "magpie.lastView": v }, url: v === "groups" ? "/" : `/?view=${v}`, boot: { gateway: true },
        api: { "/api/state": { ...answers["/api/state"], settings: { ...answers["/api/state"].settings, web: true, ...gateway } } },
      });
      await shows(page, v);
      await page.waitForLoadState("networkidle").catch(() => {});
      views.push(await shown(page), await page.evaluate(() => view));
      assert.deepEqual(views, [v, v]);
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: in gateway mode a page whose stylesheet didn't come gives way to Providers, not Agents`, { timeout: 60000 }, async (t) => {
    const { page } = await open(t, engine, { fail: () => true, url: "/?view=sessions", boot: { gateway: true } });
    await shows(page, "providers");
    assert.equal(await page.evaluate(() => view), "providers");
  });

  test(`${engine}: a script that didn't come is said, and asked for again`, { timeout: 120000 }, async (t) => {
    let down = true;
    const { page, asked } = await open(t, engine, { fail: () => down });
    await nav(page, "groups").click();
    await page.locator("#status").getByText("This page stopped working").waitFor();
    assert.equal(await shown(page), "usage");
    assert.equal(await page.evaluate(() => window.routingGroupsFor("relay/gpt-6-sol")), null);
    down = false;
    // come to from Usage by a link of its own, there is a way back to it
    await page.evaluate(() => { jumpFrom("groups"); show("groups"); });
    await shows(page, "groups");
    await ready(page, "groups");
    await page.locator('#navBack[aria-label="Back to Usage"]').waitFor();
    assert.ok(asked.length >= 2 && asked.every((f) => ROUTING.includes(f)), asked.join());
  });

  test(`${engine}: a script that came broken is said, not asked over and over`, { timeout: 60000 }, async (t) => {
    const { page } = await open(t, engine, { broken: true });
    assert.equal(await page.evaluate(() => window.routingGroupsFor("relay/gpt-6-sol")), null);
    await page.locator("#status").getByText("This page stopped working").waitFor();
    assert.equal(await shown(page), "usage");
  });

  test(`${engine}: what other pages ask of Routing's script has it read`, { timeout: 180000 }, async (t) => {
    const a = await open(t, engine);
    const offered = await a.page.evaluate(() => window.routingGroupsFor("relay/gpt-6-sol"));
    assert.ok(offered?.groups?.length, JSON.stringify(offered));
    assert.deepEqual(a.asked, ROUTING);
    assert.equal(await shown(a.page), "usage");
    const b = await open(t, engine);
    await b.page.evaluate(() => { window.newGroupWith("relay/gpt-6-sol", "gpt-6-sol"); });
    await shows(b.page, "groups");
    await b.page.locator("#view-groups .rt-gedit input").first().waitFor();
    const c = await open(t, engine);
    await c.page.evaluate((time) => { window.openRoute(2, time); }, iso(now - 2 * 60e3));
    await shows(c.page, "routing");
    for (const { errors } of [a, b, c]) assert.deepEqual(errors, []);
  });

  test(`${engine}: the search finds the groups before their page was opened`, { timeout: 120000 }, async (t) => {
    const { page, asked, errors } = await open(t, engine, { url: "/?view=settings" });
    assert.deepEqual(asked, []);
    await page.locator("#setQ").fill("Team");
    await page.locator('#setElse .find-page[data-page="groups"]').getByText("Team").first().waitFor();
    assert.deepEqual(asked, ROUTING);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the groups' first draw waits for what their plan lines are made of`, { timeout: 60000 }, async (t) => {
    const { page, errors } = await open(t, engine, { adds: 250 });
    await page.evaluate(() => {
      new MutationObserver((_, o) => {
        if (!document.querySelector("#view-groups .rt-group")) return;
        o.disconnect();
        window.drawnWith = typeof window.mergeQuotas;
      }).observe(document.body, { childList: true, subtree: true });
    });
    await nav(page, "groups").click();
    await ready(page, "groups");
    assert.equal(await page.evaluate(() => window.drawnWith), "function");
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the built-in Library's line in Plugins has its sections`, { timeout: 60000 }, async (t) => {
    const late = await open(t, engine), whole = await open(t, engine, { whole: true });
    for (const { page } of [late, whole]) {
      await page.evaluate(() => {
        const box = document.createElement("div");
        box.id = "feats";
        document.body.append(box);
        renderBuiltins(box, [
          { id: "library", name: "Library", sub: "Shared", on: true, schema: { properties: { hide: {} } }, config: { hide: "memory" } },
        ]);
      });
      await page.locator("#feats .feat-go button.lib-sections").getByText("Sections · 1 hidden").waitFor();
    }
    const [is, was] = await Promise.all([late, whole].map(({ page }) => page.locator("#feats .feat-row .who").evaluate((e) => e.innerHTML)));
    assert.equal(is, was);
    assert.deepEqual(late.asked, LIBRARY);
    // one that is off has none, and nothing is read for it
    const off = await open(t, engine);
    await off.page.evaluate(() => renderBuiltins(document.createElement("div"), [{ id: "library", name: "Library", sub: "Shared", on: false }]));
    await off.page.waitForTimeout(200);
    assert.deepEqual(off.asked, []);
  });

  test(`${engine}: a language picked before a page was opened is the page's`, { timeout: 180000 }, async (t) => {
    const late = await open(t, engine), whole = await open(t, engine, { whole: true });
    for (const { page, says } of [late, whole]) {
      says["/api/state"].settings.lang = "zh";
      await page.evaluate(() => load());
      await page.locator('#nav [data-view="routing"]').getByText("路由").first().waitFor();
    }
    assert.deepEqual(late.asked, []);
    for (const v of ["routing", "library"]) {
      for (const { page } of [late, whole]) { await nav(page, v).click(); await shows(page, v); await ready(page, v); }
      await same(late.page, whole.page, v);
    }
    assert.match((await looks(late.page, "library")).text, /[\u4e00-\u9fff]{4}/);
    assert.deepEqual(late.errors, []);
  });
}
