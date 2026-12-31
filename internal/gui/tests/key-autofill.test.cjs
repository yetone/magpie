// Run with Node's test runner and Playwright on the module path; see README.md.
// A browser's password manager leaves magpie's fields alone (#2844). Chrome
// ignores autocomplete="off" on a password field: it filled the saved sign-in
// into a key's field and its user name into the text box before it (Settings'
// search, a provider's address, a proxy's user name), and saved them back. A
// key's field says one-time-code, which no password manager takes for a
// password. The page magpie is signed in to with its key isn't one of these.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const scripts = fs.readdirSync(assets, { recursive: true }).filter((f) => f.endsWith(".js")).map((f) => [f, fs.readFileSync(path.join(assets, f), "utf8")]);

test("every key's field in the page scripts goes through noFill", () => {
  const bad = [];
  let made = 0;
  for (const [file, src] of scripts) {
    const lines = src.split("\n");
    lines.forEach((l, n) => {
      // a field made a password by hand
      if (/\.type = [^;]*"password"/.test(l) && !/^\s*key\.type = on \?/.test(l)) {
        made++;
        // the join password is a new password, and says so
        if (!/noFill\(|"new-password"/.test(lines.slice(n, n + 6).join("\n"))) bad.push(`${file}:${n + 1} ${l.trim()}`);
      }
      // one made by input(), its autocomplete put back
      const m = l.match(/\b(?:const|let)? ?(\w+) = input\(.*"password"/);
      if (!m) return;
      made++;
      const off = lines.slice(n + 1, n + 9).findIndex((x) => x.includes(` ${m[1]}.autocomplete = `));
      if (off >= 0) bad.push(`${file}:${n + 2 + off} ${lines[n + 1 + off].trim()}`);
    });
  }
  assert.deepEqual(bad, []);
  assert.ok(made > 25, `found only ${made} password fields: the pattern no longer reads them`);
});

const PROXY = "socks5://127.0.0.1:1080";
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: true, set: false }, proxy: PROXY,
  keyList: [{ id: "aaaaaaaaaa", name: "Team", masked: "sk-…one", on: true, active: true }],
};
const serve = async (route) => {
  const url = new URL(route.request().url());
  const json = (data) => route.fulfill({ json: data });
  const prefs = { lang: "en", theme: "light", web: true };
  if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(prefs)};` });
  if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
  if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: prefs });
  if (url.pathname === "/api/providers") return json({ providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } });
  if (url.pathname === "/api/groups") return json({ groups: [] });
  if (url.pathname.startsWith("/api/")) return json({});
  const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
  const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
  try { return await route.fulfill({ body: fs.readFileSync(file), contentType }); } catch { return route.fulfill({ status: 404, body: "" }); }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a provider's key, its proxy's login and the search boxes are left alone`, { timeout: 90000 }, async (t) => {
    const b = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => b.close());
    const page = await b.newPage();
    page.setDefaultTimeout(15000);
    page.setDefaultNavigationTimeout(60000);
    await page.route("**/*", serve);
    await page.goto("http://magpie.test/?view=providers");
    await page.locator(".row.provider", { hasText: "Relay" }).first().click();
    const adv = page.locator(".editor details.advanced");
    await adv.waitFor({ state: "attached" });
    if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
    await page.locator('.editor input[type="password"]').first().waitFor();
    const seen = await page.evaluate(() => {
      const told = (i) => ({ type: i.type, auto: i.autocomplete, own: ["data-1p-ignore", "data-bwignore", "data-lpignore"].every((a) => i.hasAttribute(a)) });
      return {
        keys: [...document.querySelectorAll('.editor input[type="password"]')].map(told),
        texts: [...document.querySelectorAll('.editor input[type="text"]')].map(told),
        searches: ["agQ", "pvQ", "setQ", "q"].map((id) => told(document.getElementById(id))),
      };
    });
    assert.ok(seen.keys.length >= 2, `only ${seen.keys.length} password fields in the editor`);
    for (const k of seen.keys) assert.deepEqual(k, { type: "password", auto: "one-time-code", own: true });
    assert.ok(seen.texts.length > 0, "no text field in the editor");
    for (const x of [...seen.texts, ...seen.searches]) assert.deepEqual([x.auto, x.own], ["off", true]);
  });
}
