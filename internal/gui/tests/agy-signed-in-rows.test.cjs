// Run with Node's test runner and Playwright on the module path; see README.md.
// #1762: Antigravity CLI's rows marked magpie's own pick, which says only
// what magpie last did, while agy and the Antigravity app may have been
// signed in to another account outside magpie. /api/providers marks the
// account agy's keyring names (agyOn) and names magpie's pick when it
// differs (agyPicked): the rows put agy's account first and marked, one
// line under them says which is which, as `magpie accounts agy-cli` does,
// with a dot, not a coloured edge. A keyring magpie couldn't read is said
// the same way, why in its tooltip; with Only switch off, nothing is said.
// The agy and Antigravity rows of Agents name agy's account, in magpie's
// list or not. In every language, Chromium and WebKit, wide and narrow;
// the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const own = [{ value: "gemini-3-pro", label: "Gemini 3 Pro" }];
const agents = () => [
  { id: "agy", name: "Antigravity CLI", icon: "antigravity-color", path: "/fixture/agy", source: "", wired: false, fields: [{ key: "model", label: "model", value: "gemini-3-pro", options: own }] },
  { id: "antigravity", name: "Antigravity", icon: "antigravity-color", path: "/fixture/antigravity", source: "", wired: false, fields: [{ key: "model", label: "model", value: "gemini-3-pro", options: own }] },
];
const USERS = ["work@example.com", "home@example.com"];

// w.on: the account agy's keyring names; w.picked: magpie's own pick
// when it differs; w.unread: why the keyring couldn't be read
function providersOf(w) {
  const active = w.unread ? w.picked : w.on;
  const agy = {
    id: "agy-cli", name: "Antigravity CLI", icon: "antigravity-color", chat: "", responses: "", anthropic: "", catalog: "", routing: "smart",
    models: [{ id: "gemini-3-pro", name: "Gemini 3 Pro", on: true }], agents: [], fallback: [], headers: {}, keyList: [], switchOnly: w.switchOnly || undefined,
    account: {
      agent: "agy-cli", agentName: "Antigravity CLI", user: "work@example.com",
      logins: USERS.map((user) => ({ user, active: user === active, on: true })),
      agyOn: w.on || undefined, agyPicked: w.picked !== w.on && !w.unread ? w.picked : undefined, agyUnread: w.unread,
    },
  };
  return { providers: [agy], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [{ id: "agy-cli", pid: "agy-cli", name: "Antigravity CLI", icon: "antigravity-color", spec: "@magpie-community/opencode-agy-cli" }] };
}

function server(lang, w) {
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
    if (url.pathname === "/api/providers") return json(providersOf(w));
    // the test sets what the keyring says, then has the editor read it again
    if (req.method() === "POST" && url.pathname === "/api/provider/switchonly") return json(providersOf(w));
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const K = {
  outside: "agy and the Antigravity app are signed in to {user}, not {picked}: signed in outside magpie",
  unread: "magpie couldn't read which account agy is signed in to",
};

async function open(engine, lang, width, w, view, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", server(lang, w));
  await page.goto(`http://magpie.test/?view=${view}`);
  const tr = async (k, vars = {}) => {
    const s = await page.evaluate(([k, lang]) => (lang === "en" ? k : I18N[lang]?.[k]), [k, lang]);
    assert.ok(s, `${lang} has ${k.slice(0, 40)}`);
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), s);
  };
  return { page, errors, tr };
}

async function editor(page) {
  const prow = page.locator(".row.provider", { hasText: "Antigravity CLI" }).first();
  await prow.waitFor({ timeout: 60000 });
  await prow.click();
  await page.locator(".editor .accts .switch-only").waitFor();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Antigravity CLI's rows mark the account agy is signed in to`, async (t) => {
        const w = { switchOnly: true, on: "home@example.com", picked: "work@example.com" };
        const { page, errors, tr } = await open(engine, lang, width, w, "providers", t);
        for (const k of Object.values(K)) await tr(k);
        await editor(page);
        // agy's account first and marked; magpie's pick isn't
        const accs = page.locator(".editor .accts .acc");
        assert.equal(await accs.first().getAttribute("data-account-id"), "home@example.com");
        const line = page.locator(".editor .accts .agy-on");
        await line.waitFor();
        assert.equal(await line.textContent(), await tr(K.outside, { user: "home@example.com", picked: "work@example.com" }));
        assert.equal(await line.getAttribute("title"), null);
        const look = await line.evaluate((e) => { const s = getComputedStyle(e), d = getComputedStyle(e, "::before"); return { edge: s.borderLeftWidth, dot: d.content !== "none" && d.width === d.height && parseFloat(d.width) > 0 }; });
        assert.equal(look.edge, "0px", "no coloured edge");
        assert.ok(look.dot, "a dot says it");
        // under the rows, over Only switch
        assert.ok(await line.evaluate((e) => e.previousElementSibling?.classList.contains("acc") && e.nextElementSibling?.classList.contains("switch-only")), "between the rows and Only switch");
        const b = await line.boundingBox();
        assert.ok(b.x >= 0 && b.x + b.width <= width, `the line fits across ${width}`);
        const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
        assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);

        // the same account in magpie and in agy: nothing said
        w.picked = w.on;
        await page.evaluate(() => accountAction("provider/switchonly", { id: "agy-cli", switchOnly: true }, ""));
        await page.waitForFunction(() => !document.querySelector(".editor .accts .agy-on"));

        // a keyring magpie couldn't read: said, why in its tooltip, magpie's pick left as it was
        Object.assign(w, { on: "", picked: "work@example.com", unread: "the macOS keychain: access denied" });
        await page.evaluate(() => accountAction("provider/switchonly", { id: "agy-cli", switchOnly: true }, ""));
        await page.waitForFunction(() => document.querySelector(".editor .accts .agy-on")?.title);
        assert.equal(await line.textContent(), await tr(K.unread));
        assert.equal(await line.getAttribute("title"), "the macOS keychain: access denied");
        assert.equal(await accs.first().getAttribute("data-account-id"), "work@example.com");

        // Only switch off: magpie doesn't sign agy in, so nothing is said
        Object.assign(w, { switchOnly: false, unread: undefined, on: "home@example.com" });
        await page.evaluate(() => accountAction("provider/switchonly", { id: "agy-cli", switchOnly: false }, ""));
        await page.waitForFunction(() => document.querySelector(".editor .accts .switch-only input")?.checked === false);
        assert.equal(await page.locator(".editor .accts .agy-on").count(), 0);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}px: agy's and the Antigravity app's rows name the account agy is signed in to`, async (t) => {
        // signed in outside magpie, to an account magpie doesn't have
        const w = { switchOnly: true, on: "else@example.com", picked: "work@example.com" };
        const { page, errors } = await open(engine, lang, width, w, "agents", t);
        for (const id of ["agy", "antigravity"]) {
          const who = page.locator(`.row.agent[data-id="${id}"] .ag-st button.ag-who`);
          await who.waitFor({ timeout: 60000 });
          assert.equal(await who.locator(".v").textContent(), "else@example.com", id);
          const b = await who.boundingBox();
          assert.ok(b.x >= 0 && b.x + b.width <= width, `${id}'s switch fits across ${width}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
