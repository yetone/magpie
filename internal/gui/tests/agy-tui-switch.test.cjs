// agy TUI's accounts sign agy in too (Paid_Lin on X). Its editor has the tick
// and Switch automatically Antigravity CLI's has, and says that magpie goes on
// serving requests on these accounts, never that they don't go through it.
// agy's and the Antigravity app's rows switch the accounts of the plugin that
// does it: agy TUI's with Only switch on, or with no Antigravity CLI's.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const own = [{ value: "gemini-3-pro", label: "Gemini 3 Pro" }];
const agents = () => [
  { id: "agy", name: "Antigravity CLI", icon: "antigravity-color", path: "/fixture/agy", source: "", wired: false, fields: [{ key: "model", label: "model", value: "gemini-3-pro", options: own }] },
  { id: "antigravity", name: "Antigravity", icon: "antigravity-color", path: "/fixture/antigravity", source: "", wired: false, fields: [{ key: "model", label: "model", value: "gemini-3-pro", options: own }] },
];

// w.cli: Antigravity CLI's accounts are there too
function providersOf(w) {
  const of = (id, name, users, active, more) => ({
    id, name, icon: "antigravity-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "smart",
    models: [{ id: "gemini-3-pro", name: "Gemini 3 Pro", on: true }], agents: [], fallback: [], headers: {}, keyList: [], ...more,
    account: { agent: id, agentName: name, user: active, logins: users.map((user) => ({ user, active: user === active, on: true })) },
  });
  const both = [of("agy-tui", TUI, ["work@example.com", "home@example.com"], w.active, { switchOnly: w.switchOnly || undefined, autoSwitch: w.autoSwitch || undefined, agyWait: w.agyWait })];
  if (w.cli) both.unshift(of("agy-cli", "Antigravity CLI", ["cli@example.com", "cli2@example.com"], "cli@example.com", {}));
  const spec = { "agy-tui": "@magpie-community/opencode-agy-tui-auth", "agy-cli": "@magpie-community/opencode-agy-cli" };
  return { providers: both, presets: [], excluded: [], gateway: { running: true, window: true }, plugins: both.map((p) => ({ id: p.id, pid: p.id, name: p.name, icon: p.icon, spec: spec[p.id] })) };
}

function server(lang, w, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: agents(), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (req.method() === "POST" && ["/api/login/switch", "/api/provider/switchonly", "/api/provider/autoswitch"].includes(url.pathname)) {
      const body = req.postDataJSON();
      posts.push([url.pathname, body]);
      if (url.pathname === "/api/login/switch") w.active = body.user;
      if (url.pathname === "/api/provider/switchonly") w.switchOnly = body.switchOnly;
      if (url.pathname === "/api/provider/autoswitch") w.autoSwitch = body.autoSwitch;
      return json(providersOf(w));
    }
    if (url.pathname === "/api/providers") return json(providersOf(w));
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const TUI = "Antigravity (agy TUI)";
const K = {
  head: "Switch accounts only",
  only: "Only switch {agent}'s sign-in",
  tip: "Using an account signs agy and the Antigravity app in to it. magpie goes on serving requests on these accounts.",
  goesOn: "magpie goes on serving requests on these accounts",
  cliTip: "Using an account signs agy and the Antigravity app in to it. Requests on these accounts don't go through magpie.",
  cliNote: "magpie only switches {agent}'s own sign-in between these accounts; no requests go through magpie.",
  onlyLine: "Switching accounts only",
  manage: "Manage accounts…",
  auto: "Switch {agent}'s account automatically",
  waits: "{from} has used its allowance. magpie signs agy in to {to} once agy and the Antigravity app have quit",
  turnOn: "Turn on",
};
const row = (id) => `.row.agent[data-id="${id}"]`;

async function open(engine, lang, width, w, view, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, w, posts));
  await page.goto(`http://magpie.test/?view=${view}`);
  const tr = async (k, vars = {}) => {
    const s = await page.evaluate(([k, lang]) => (lang === "en" ? k : I18N[lang]?.[k]), [k, lang]);
    assert.ok(s, `${lang} has ${k.slice(0, 40)}`);
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), s);
  };
  const scrolled = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => e.scrollTop).concat(document.scrollingElement.scrollTop));
  return { page, errors, posts, tr, scrolled };
}

const editor = async (page) => {
  const prow = page.locator('.row.provider[data-id="agy-tui"], .row.provider', { hasText: TUI }).first();
  await prow.waitFor({ timeout: 60000 });
  await prow.click({ timeout: 30000 });
  await page.locator(".editor .acc").first().waitFor();
};
const fits = (b, width, what) => assert.ok(b.x >= 0 && b.x + b.width <= width, `${what} fits across ${width}: ${JSON.stringify(b)}`);
// what the page says after a change, wherever it says it
const says = (page, s) => page.waitForFunction((s) => [...document.querySelectorAll("#status, .toast, [role=status]")].some((e) => e.textContent.includes(s)), s);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: agy TUI's tick switches agy's sign-in and says requests go on`, async (t) => {
        const w = { active: "work@example.com", agyWait: undefined };
        const { page, errors, posts, tr, scrolled } = await open(engine, lang, width, w, "providers", t);
        for (const k of Object.values(K)) await tr(k);
        await editor(page);
        const only = page.locator(".editor .accts .switch-only label");
        assert.equal((await only.textContent()).trim(), await tr(K.only, { agent: "agy" }));
        assert.equal(await only.getAttribute("title"), await tr(K.tip));
        assert.equal(await only.locator("input").isChecked(), false);
        assert.equal(await page.locator(".editor .accts .auto-switch").count(), 0, "no automatic switch while Only switch is off");
        await only.scrollIntoViewIfNeeded();
        fits(await only.boundingBox(), width, "the tick");
        const before = await scrolled();
        await only.locator("input").click();
        await page.waitForFunction(() => document.querySelector(".editor .accts .switch-only input")?.checked === true);
        assert.deepEqual(posts, [["/api/provider/switchonly", { id: "agy-tui", switchOnly: true }]]);
        await says(page, await tr(K.goesOn));
        assert.deepEqual(await scrolled(), before, "the page doesn't move");
        const auto = page.locator(".editor .accts .auto-switch .as-head");
        await auto.waitFor();
        assert.equal((await auto.locator(".as-name").textContent()).trim(), await tr(K.auto, { agent: "agy" }));
        fits(await auto.boundingBox(), width, "Switch automatically");
        await auto.locator("button.lib-switch").click();
        await page.waitForFunction(() => document.querySelector(".editor .accts .auto-switch button.lib-switch")?.getAttribute("aria-checked") === "true");
        assert.deepEqual(posts[1], ["/api/provider/autoswitch", { id: "agy-tui", autoSwitch: true }]);
        // nowhere does the editor say these accounts' requests skip magpie
        const text = await page.locator(".editor").first().evaluate((e) => e.textContent + [...e.querySelectorAll("[title]")].map((x) => x.title).join("\n"));
        for (const k of [K.cliTip, K.cliNote]) assert.ok(!text.includes(await tr(k, { agent: TUI })), `the editor says: ${k}`);
        // a switch held back names what must quit, not the other plugin's agy
        w.agyWait = { from: "work@example.com", to: "home@example.com", plugin: [60] };
        await page.evaluate(() => accountAction("provider/autoswitch", { id: "agy-tui", autoSwitch: true }, ""));
        await page.waitForFunction((s) => document.querySelector(".editor .accts .auto-switch .as-wait")?.textContent === s, await tr(K.waits, { from: "work@example.com", to: "home@example.com" }));
        fits(await page.locator(".editor .accts .auto-switch .as-wait").boundingBox(), width, "the line");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: agy's rows switch agy TUI's accounts, with Antigravity CLI's there too`, async (t) => {
        const w = { active: "work@example.com", switchOnly: true, cli: true };
        const { page, errors, posts, tr, scrolled } = await open(engine, lang, width, w, "agents", t);
        for (const id of ["agy", "antigravity"]) {
          const st = page.locator(`${row(id)} .ag-st`);
          await st.locator("button.ag-who").waitFor({ timeout: 60000 });
          assert.equal(await st.locator(".ag-st-t").textContent(), await tr(K.onlyLine), id);
          assert.equal(await st.locator("button.ag-who .v").textContent(), "work@example.com", id);
        }
        const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
        assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
        const top = await scrolled();
        await page.locator(`${row("antigravity")} .ag-st button.ag-who`).click({ timeout: 30000 });
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["work@example.com", "home@example.com", await tr(K.only, { agent: "agy" }), await tr(K.manage)]);
        fits(await menu.boundingBox(), width, "the menu");
        await menu.locator(".pm-item", { hasText: "home@example.com" }).click();
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="agy"] .ag-who .v')?.textContent === "home@example.com");
        assert.deepEqual(posts, [["/api/login/switch", { agent: "agy-tui", user: "home@example.com" }]]);
        assert.deepEqual(await scrolled(), top, "the page doesn't move");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: with only agy TUI there, a pick turns Only switch on first and says requests go on`, async (t) => {
        const w = { active: "work@example.com" };
        const { page, errors, posts, tr } = await open(engine, lang, width, w, "agents", t);
        const who = page.locator(`${row("agy")} .ag-st button.ag-who`);
        await who.waitFor({ timeout: 60000 });
        await who.click({ timeout: 30000 });
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: "home@example.com" }).click();
        const ask = page.locator("dialog.action-confirm");
        await ask.waitFor();
        assert.equal(await ask.locator("p").textContent(), await tr(K.tip));
        fits(await ask.boundingBox(), width, "the question");
        await ask.locator("button.primary").click();
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="agy"] .ag-who .v')?.textContent === "home@example.com");
        assert.deepEqual(posts, [["/api/provider/switchonly", { id: "agy-tui", switchOnly: true }], ["/api/login/switch", { agent: "agy-tui", user: "home@example.com" }]]);
        // turned off from the same menu: the requests went on all along
        await who.click();
        await menu.locator(".pm-item", { hasText: await tr(K.only, { agent: "agy" }) }).click();
        await says(page, await tr(K.goesOn));
        assert.deepEqual(posts.slice(2), [["/api/provider/switchonly", { id: "agy-tui", switchOnly: false }]]);
        assert.deepEqual(errors, []);
      });
    }
  }

  test(`${engine}: with both plugins there and agy TUI's Only switch off, the rows are Antigravity CLI's`, async (t) => {
    const { page, errors, posts } = await open(engine, "en", 1100, { active: "work@example.com", cli: true }, "agents", t);
    await page.locator(`${row("agy")} .ag-st button.ag-who`).click({ timeout: 60000 });
    const menu = page.locator(".proto-menu");
    await menu.waitFor();
    assert.deepEqual((await menu.locator(".pm-item .pm-name").allTextContents()).slice(0, 2), ["cli@example.com", "cli2@example.com"]);
    assert.deepEqual(posts, []);
    assert.deepEqual(errors, []);
  });
}
