// Run with Node's test runner and Playwright on the module path; see README.md.
// xiaoyumuxi on Discord: on the live routing stage, a click on an account
// under a request to a group of the user's puts it first in that group
// (POST /api/groups/first with the row's provider/accountId), and the row
// shows an arrow after its name and says in its tooltip that a click goes
// back to the group's order; a second click, here from the keyboard,
// sends "" and the arrow goes. A request to a group magpie found offers no
// such click.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function fixture(lang, auto) {
  const base = { icon: "generic", chat: "https://example.invalid/v1", models: [{ id: "m", on: true }], agents: [], fallback: [], headers: {}, routing: "ordered" };
  const key = (id, name) => ({ id, name, masked: id, active: true, on: true });
  const providers = { providers: [
    { ...base, id: "alpha", name: "Alpha", key: { set: true, masked: "ka" }, keyList: [key("ka", "Alpha key")] },
    { ...base, id: "beta", name: "Beta", key: { set: true, masked: "kb" }, keyList: [key("kb", "Beta key")] },
    { ...base, id: "gamma", name: "Gamma", key: { set: true, masked: "kc" }, keyList: [key("kc", "Gamma key")] },
  ], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
  const seat = (p, k, rank) => ({ id: p, provider: p, name: p[0].toUpperCase() + p.slice(1), who: k.name, kind: "key", model: "m", routing: "ordered", rank, accountId: k.id });
  const order = [seat("alpha", key("ka", "Alpha key"), 0), seat("beta", key("kb", "Beta key"), 1)];
  const gid = auto ? "auto-m" : "mine";
  const t0 = Date.now() - 2000;
  const route = { id: 100, seq: 1, time: new Date(t0).toISOString(), agent: "claude", model: "group/" + gid, provider: "alpha",
    group: { id: gid, name: "Mine", routing: "ordered", affinity: "", members: ["alpha/m", "beta/m"], auto }, order,
    tries: [{ id: "alpha", model: "m", start: new Date(t0 + 10).toISOString(), done: true, status: 200, ms: 300 }], done: true, status: 200, ms: 320, tokens: 100 };
  // beside the found group's, a request to a group of the user's: its row
  // can be clicked once the groups are read
  const mine = { ...route, id: 101, seq: 2, agent: "codex", model: "group/mine", provider: "gamma", order: [seat("gamma", key("kc", "Gamma key"), 0)],
    group: { id: "mine", name: "Mine too", routing: "ordered", affinity: "", members: ["gamma/m"] }, tries: [{ ...route.tries[0], id: "gamma" }] };
  const routes = auto ? [route, mine] : [route];
  const state = { agents: [{ id: "claude", name: "Claude", icon: "generic", path: "/fixture", fields: [] }, { id: "codex", name: "Codex", icon: "generic", path: "/fixture2", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const group = { id: gid, name: "Mine", members: ["alpha/m", "beta/m"], routing: "ordered", auto, first: "" };
  const groups = () => ({ models: [], groups: [{ ...group }, ...(auto ? [{ id: "mine", name: "Mine too", members: ["gamma/m"], routing: "ordered" }] : [])], pools: [] });
  const f = { wait: [], sent: [] };
  f.route = async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/gateway/trace") {
      const out = (routes) => json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
      if (!url.searchParams.get("wait")) return out(routes);
      return new Promise((res) => f.wait.push(() => res(out([])))); // no more requests
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (req.method() === "POST" && url.pathname === "/api/groups/first") {
      const body = req.postDataJSON();
      f.sent.push(body);
      group.first = body.first;
      return json(groups());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return r.fulfill({ body: await fs.readFile(file), contentType });
  };
  return f;
}

const said = {
  en: { use: "Click to use this one first", back: "Used first. Click to go back to the group's order", mark: "Used first" },
  zh: { use: "点击优先使用这个", back: "优先使用中。点击恢复路由组原来的顺序", mark: "优先使用" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, auto) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" })).newPage();
    const f = fixture(lang, auto), errors = [];
    t.after(async () => { for (const w of f.wait) w(); await browser.close(); });
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", f.route);
    await page.goto("http://magpie.test/?view=routing");
    const row = (who) => page.locator(".rt-accts > li[title]:not(.rt-fold):not(.rt-sub)").filter({ has: page.locator(".who", { hasText: who }) });
    await row("Beta key").waitFor();
    // a click on the row away from its names, which open their settings
    const press = async (li) => { const b = await li.boundingBox(); await li.click({ position: { x: b.width - 12, y: b.height / 2 } }); };
    return { page, f, errors, row, press };
  };
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a click on an account on the stage puts it first in its group, and another lets the group's order go first`, { timeout: 60000 }, async (t) => {
      const { page, f, errors, row, press } = await open(t, lang, false);
      const beta = row("Beta key"), w = said[lang];
      // the groups are read with the page: the rows can be clicked once they are
      await page.waitForFunction(() => document.querySelector(".rt-accts li.jump"));
      assert.equal(await beta.getAttribute("role"), "button");
      assert.equal(await beta.getAttribute("aria-pressed"), "false");
      assert.ok((await beta.getAttribute("title")).endsWith(w.use), await beta.getAttribute("title"));
      assert.equal(await page.locator(".rt-accts .rt-first").count(), 0, "nothing first yet");

      await press(beta);
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts .rt-first").length === 1);
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }]);
      assert.equal(await beta.getAttribute("aria-pressed"), "true");
      assert.equal(await beta.locator(".rt-first").getAttribute("aria-label"), w.mark);
      assert.ok((await beta.getAttribute("title")).endsWith(w.back), await beta.getAttribute("title"));
      assert.equal(await row("Alpha key").locator(".rt-first").count(), 0, "only the one clicked is marked");
      // the arrow sits after the name, on the name's line
      const [nb, mb] = await Promise.all([beta.locator(".who").boundingBox(), beta.locator(".rt-first").boundingBox()]);
      assert.ok(mb.x >= nb.x + nb.width - 1 && Math.abs((mb.y + mb.height / 2) - (nb.y + nb.height / 2)) < 6, JSON.stringify({ nb, mb }));

      // again, from the keyboard: back to the group's own order
      await beta.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => !document.querySelector(".rt-accts .rt-first"));
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }, { id: "mine", first: "" }]);
      assert.equal(await beta.getAttribute("aria-pressed"), "false");
      assert.ok((await beta.getAttribute("title")).endsWith(w.use));
      assert.equal((await beta.getAttribute("title")).split(w.use).length, 2, "the tooltip says it once");
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: a request to a group magpie found offers no click`, { timeout: 60000 }, async (t) => {
    const { page, f, errors, row, press } = await open(t, "en", true);
    // the groups read: the user's group's row can be clicked
    await row("Gamma key").and(page.locator("li.jump")).waitFor();
    const beta = row("Beta key");
    await press(beta);
    assert.equal(await beta.getAttribute("role"), null);
    assert.ok(!(await beta.evaluate((li) => li.classList.contains("jump"))));
    assert.deepEqual(f.sent, []);
    assert.deepEqual(errors, []);
  });
}
