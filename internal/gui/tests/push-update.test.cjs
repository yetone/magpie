// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord (本机网络质量好但是上游网络不太行…从本地推给远程一个
// 升级包): a saved Remote magpie's editor has an Update row while that
// magpie runs an older release than the one out and can put one in. It
// says both versions; Push update sends it from here and says the remote
// restarts into it, or the remote's reason, in red, and can be pressed
// again. A remote that is current or can't take one shows no row. Every
// language, both engines, narrow, no sideways scroll. No backend.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const remote = (id, name) => ({ id, name, icon: "magpie", preset: "remote-magpie", chat: `http://${id}/v1`, responses: `http://${id}/v1`, anthropic: `http://${id}`,
  models: [{ id: "lib/m1", name: "Chat", on: true }], agents: [], key: { set: true, masked: "sk-…ab12" } });
const presets = [{ id: "remote-magpie", name: "Remote magpie", icon: "magpie", kind: "remote", added: true, endpoint: "http://192.168.1.20:3425" }];
const looks = {
  office: { state: "behind", have: "v0.1.6200", latest: "v0.1.6300" },
  nas: { state: "unsupported", have: "v0.1.6200", why: "container" },
  lab: { state: "current", have: "v0.1.6300", latest: "v0.1.6300" },
};

function server(lang, asked, answer) {
  const list = [remote("office", "Office"), remote("nas", "NAS"), remote("lab", "Lab")];
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ json: data, status });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: list, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/provider/pushlook") return json(looks[req.postDataJSON().id]);
    if (url.pathname === "/api/provider/pushupdate") {
      asked.push(req.postDataJSON());
      const a = answer.shift();
      return a.error ? json({ error: a.error }, 502) : json(a);
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const strings = [
  "It runs {have} · {latest} is out",
  "Push update",
  "Pushing…",
  "Pushed. It restarts into {v} once nothing is in flight.",
  "It runs the latest",
  "Update",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a Remote magpie behind the release out is pushed its update from here", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const asked = [], answer = [{ error: "release v0.1.6300: the signature does not match; not installed" }, { state: "updating", version: "v0.1.6300" }];
        const page = await (await browser.newContext({ viewport: { width: 420, height: 800 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, asked, answer));
        await page.goto("http://magpie.test/?view=providers");
        const tr = (k, vars = {}) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
        const ed = page.locator(".editor");
        const open = async (id, name) => {
          await page.locator(`#providers .row[data-id="${id}"]`).click();
          await ed.locator(".ehead b", { hasText: name }).waitFor();
        };
        const close = async () => {
          await page.keyboard.press("Escape");
          await ed.waitFor({ state: "detached" });
        };

        await open("office", "Office");
        const row = ed.locator(".push-update");
        await row.waitFor();
        assert.equal(await row.locator(".hint").textContent(), await tr(strings[0], { have: "v0.1.6200", latest: "v0.1.6300" }));
        const go = row.locator("button.push-go");
        assert.equal(await go.textContent(), await tr("Push update"));
        assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");

        // refused there: its reason, and it can be pressed again
        await go.click();
        await row.locator(".hint.err").waitFor();
        assert.match(await row.locator(".hint.err").textContent(), /signature/);
        assert.equal(await go.isEnabled(), true);
        assert.equal(await go.textContent(), await tr("Push update"));

        // taken: it restarts into it, and the button is gone
        await go.click();
        await go.waitFor({ state: "detached" });
        assert.equal(await row.locator(".hint").textContent(), await tr(strings[3], { v: "v0.1.6300" }));
        assert.equal(await go.count(), 0);
        assert.deepEqual(asked, [{ id: "office" }, { id: "office" }]);
        await close();

        // current, or can't take one: no row
        for (const [id, name] of [["nas", "NAS"], ["lab", "Lab"]]) {
          const looked = page.waitForResponse((r) => r.url().endsWith("/api/provider/pushlook"));
          await open(id, name);
          await looked;
          // what the answer leads to is drawn within a frame or two; a
          // row that would show has had ample time
          await page.waitForTimeout(200);
          assert.equal(await ed.locator(".push-update").count(), 0, name);
          await close();
        }

        if (lang === "en") {
          const missing = await page.evaluate((ks) => ["zh", "zh-TW", "ja", "de"].flatMap((l) => ks.filter((k) => !I18N[l][k]).map((k) => `${l}: ${k}`)), strings);
          assert.deepEqual(missing, [], "every string has its translations");
        }
        assert.deepEqual(errors, []);
        await page.context().close();
      });
    }
  });
}
