// Run with Node's test runner and Playwright on the module path; see README.md.
// #8542: an old Switch accounts only configuration still starts with
// Codex's automatic switch on. The user can then turn it off, the explicit
// choice survives a reload, and the existing account rows still make a
// manual switch. The API is faked; no sign-in files or gateway are touched.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function codex(w) {
  const autoSwitch = w.autoSwitch !== false;
  return {
    id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "",
    models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
    switchOnly: true,
    autoSwitch,
    signInMoves: autoSwitch ? { mode: "moves", share: 98, back: false, byMagpie: true } : { mode: "off" },
    account: {
      agent: "codex", agentName: "Codex", user: w.active, plan: "PLUS",
      logins: [
        { user: "work@example.com", plan: "PLUS", active: w.active === "work@example.com", on: true },
        { user: "spare@example.com", plan: "PRO", active: w.active === "spare@example.com", on: true },
      ],
    },
  };
}

function server(lang, w, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [codex(w)], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (req.method() === "POST" && ["/api/provider/autoswitch", "/api/login/switch"].includes(url.pathname)) {
      const body = req.postDataJSON();
      posts.push([url.pathname, body]);
      if (url.pathname === "/api/provider/autoswitch") w.autoSwitch = body.autoSwitch;
      if (url.pathname === "/api/login/switch") w.active = body.user;
      return json({ providers: [codex(w)], presets: [], excluded: [], gateway: { running: true, window: true } });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, w, posts, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.route("**/*", server("en", w, posts));
  await page.goto("http://magpie.test/?view=providers");
  await page.locator(".row.provider", { hasText: "Codex" }).first().click();
  await page.locator(".editor .acc").first().waitFor();
  return page;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Codex can turn off switch-only's automatic switch and still pick an account`, async (t) => {
    const w = { active: "work@example.com" };
    const posts = [];
    const errors = [];
    const page = await open(engine, w, posts, t);
    page.on("pageerror", (e) => errors.push(e.message));

    const sw = page.locator(".editor .accts .auto-switch [role=switch]");
    assert.equal(await sw.getAttribute("aria-checked"), "true", "an old configuration starts on");
    assert.equal(await sw.isDisabled(), false, "the old default can be turned off");

    await sw.click();
    await page.waitForFunction(() => document.querySelector(".editor .accts .auto-switch [role=switch]")?.getAttribute("aria-checked") === "false");
    assert.deepEqual(posts[0], ["/api/provider/autoswitch", { id: "codex", autoSwitch: false }]);

    // Reloading the page reads the explicit choice back from the provider.
    await page.reload();
    await page.locator(".editor .acc").first().waitFor();
    assert.equal(await page.locator(".editor .accts .auto-switch [role=switch]").getAttribute("aria-checked"), "false");

    const spare = page.locator('.editor .accts .acc[data-account-id="spare@example.com"]');
    await spare.locator("button.text:not(.quiet)").click();
    await page.waitForFunction(() => document.querySelector("#status")?.textContent.includes("spare@example.com"));
    assert.deepEqual(posts[1], ["/api/login/switch", { agent: "codex", user: "spare@example.com", first: true }]);
    assert.equal(w.autoSwitch, false, "the manual pick leaves the automatic switch off");
    assert.deepEqual(errors, []);
  });
}
