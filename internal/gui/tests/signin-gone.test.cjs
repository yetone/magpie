// Run with Node's test runner and Playwright on the module path; see README.md.
// A sign-in magpie no longer has (it restarted, or another sign-in to the
// same subscription took its place) answers 404 to the window's status
// read. The window asked again every 800ms for ever, so the card spun on
// "Sign in to … in the browser; this finishes by itself" with nothing
// left to finish it (Bjing on Discord, WorkBuddy). Now it says the
// sign-in didn't finish, why, and offers Try again. In every language,
// Chromium and WebKit, at a window's and a phone's width; the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openAdd } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

const plugin = { id: "fakeco", pid: "fakeco", name: "FakeCo", icon: "generic", spec: "opencode-fakeco-auth", signedIn: false, models: 3,
  methods: [{ type: "oauth", label: "Sign in in the browser" }] };

function server(lang, gone) {
  const flow = { id: "p1", agent: "fakeco", state: "waiting", url: "https://fakeco.test/login?state=s1", instructions: "Sign in to FakeCo in the browser; this finishes by itself." };
  const payload = () => ({ providers: [{ id: "openai", name: "OpenAI", icon: "openai", preset: "openai", models: [], agents: [], key: { set: true, masked: "sk-…ab12" } }], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [plugin] });
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(payload());
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname === "/api/plugin-signin/prompt") return json({ prompt: null, inputs: {} });
    if (url.pathname === "/api/plugin-signin") return json(flow);
    // what Go's http.NotFound writes for a sign-in it doesn't have
    if (url.pathname === "/api/signin/p1") return gone.now ? route.fulfill({ status: 404, contentType: "text/plain; charset=utf-8", body: "404 page not found\n" }) : json(flow);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const FAILED = { en: "Sign-in didn't finish", zh: "登录未完成", "zh-TW": "登入未完成", ja: "サインインが完了しませんでした", de: "Anmeldung nicht abgeschlossen" };
const WHY = { en: "another sign-in to this subscription", zh: "另一次登录", "zh-TW": "另一次登入", ja: "別のサインイン", de: "eine andere Anmeldung" };
const sizes = [{ width: 1100, height: 800 }, { width: 420, height: 800 }];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a sign-in magpie no longer has stops spinning and says so", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(FAILED)) {
      for (const size of sizes) {
        await t.test(`${lang} ${size.width}`, async () => {
          const page = await (await browser.newContext({ viewport: size, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [];
          page.on("pageerror", (e) => errors.push(e.message));
          const gone = { now: false };
          await page.route("**/*", server(lang, gone));
          await page.goto("http://magpie.test/?view=providers");
          await openAdd(page);
          const sheet = page.locator("#addSheet");
          await sheet.locator('.tile[data-pick="FakeCo"]').click();
          const box = sheet.locator(".signing");
          await box.locator(".s", { hasText: "this finishes by itself" }).waitFor();
          // a status read while magpie still had it: still waiting
          await page.waitForResponse((r) => r.url().endsWith("/api/signin/p1"));
          assert.equal(await sheet.locator(".signing.failed").count(), 0);
          gone.now = true;
          const failed = sheet.locator(".signing.failed");
          await failed.waitFor();
          assert.ok((await failed.locator(".n").innerText()).includes(FAILED[lang]));
          assert.ok((await failed.locator(".s").innerText()).includes(WHY[lang]), await failed.locator(".s").innerText());
          assert.equal(await failed.locator("button.primary").count(), 1, "Try again is offered");
          if (process.env.ARTIFACT_DIR) await failed.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `signin-gone-${engine}-${lang}-${size.width}.png`) });
          // and it asks no more
          let asked = 0;
          page.on("request", (r) => { if (r.url().endsWith("/api/signin/p1")) asked++; });
          await page.waitForTimeout(2000);
          assert.equal(asked, 0, "the window kept asking for a sign-in magpie doesn't have");
          assert.deepEqual(errors, []);
          await page.context().close();
        });
      }
    }
  });
}
