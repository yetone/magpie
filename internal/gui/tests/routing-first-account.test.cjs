// Run with Node's test runner and Playwright on the module path; see README.md.
// xiaoyumuxi on Discord: on the live routing stage, an account under a
// request to a group of the user's can be pinned first in that group
// (POST /api/groups/first with the row's provider/accountId). chen on
// Discord: a click anywhere on the row pinned it, so selecting its text
// or a stray click pinned by accident. Only the circle at the start of
// the row pins now: a click on the row's body, or a drag selecting its
// text, sends nothing. The circle is a toggle button (aria-pressed) whose
// tooltip says what a click does; pinned, it shows a pin in place of the
// circle, with no arrow after the name and without moving the row, and
// a second click, here from the keyboard, sends "". Its hit area reaches
// past the 8px circle. The group editor's plan (Advanced › Routing) has
// the same circle. A request to a group magpie found offers no pin.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));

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
  // can be pinned once the groups are read
  const mine = { ...route, id: 101, seq: 2, agent: "codex", model: "group/mine", provider: "gamma", order: [seat("gamma", key("kc", "Gamma key"), 0)],
    group: { id: "mine", name: "Mine too", routing: "ordered", affinity: "", members: ["gamma/m"] }, tries: [{ ...route.tries[0], id: "gamma" }] };
  const routes = auto ? [route, mine] : [route];
  const state = { agents: [{ id: "claude", name: "Claude", icon: "generic", path: "/fixture", fields: [] }, { id: "codex", name: "Codex", icon: "generic", path: "/fixture2", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const group = { id: gid, name: "Mine", members: ["alpha/m", "beta/m"], routing: "ordered", auto, first: "", ready: true, memberInfo: [{ id: "alpha/m", ready: true }, { id: "beta/m", ready: true }] };
  const firsts = {}; // the other group's pin, by its id
  const groups = () => ({ models: [{ id: "alpha/m", name: "m", provider: "alpha", providerName: "Alpha", icon: "generic" }, { id: "beta/m", name: "m", provider: "beta", providerName: "Beta", icon: "generic" }],
    groups: [{ ...group }, ...(auto ? [{ id: "mine", name: "Mine too", members: ["gamma/m"], routing: "ordered", first: firsts.mine || "" }] : [])], pools: [], deciders: [], found: true, links: {}, from: {} });
  const f = { wait: [], sent: [], plans: [] };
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
    if (url.pathname === "/api/groups/draft" && req.method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/plan") {
      // the group's order as it is: the keys of its two members
      f.plans.push(JSON.parse(req.postData() || "{}").group);
      return json({ routing: "order", rows: order.map((s, i) => ({ ...s, member: s.provider + "/m", rank: i })) });
    }
    if (req.method() === "POST" && url.pathname === "/api/groups/first") {
      const body = req.postDataJSON();
      f.sent.push(body);
      if (body.id === group.id) group.first = body.first;
      else firsts[body.id] = body.first;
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
  en: { use: "Pin to use this one first", back: "Pinned, used first. Click to unpin" },
  zh: { use: "固定：优先使用这个", back: "已固定，优先使用。点击取消固定" },
};
const center = (b) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 });
// the page's foot bar can cover the editor's last rows, and the app puts
// back a scroll the reader didn't make (Playwright's own, before a click),
// so the reader's wheel brings the row up, as they would
const bring = async (page, loc) => {
  const b = await loc.boundingBox();
  if (b.y + b.height < 700) return;
  await page.mouse.move(550, 300);
  await page.mouse.wheel(0, b.y - 350);
  await loc.evaluate((e) => new Promise((done) => { const at = () => (e.getBoundingClientRect().bottom < 700 ? done() : requestAnimationFrame(at)); at(); }));
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const open = async (t, lang, auto, view = "routing") => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" })).newPage();
    const f = fixture(lang, auto), errors = [];
    t.after(async () => { for (const w of f.wait) w(); await browser.close(); });
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
    await page.route("**/*", f.route);
    await page.goto("http://magpie.test/?view=" + view);
    return { page, f, errors };
  };
  const stage = async (t, lang, auto) => {
    const o = await open(t, lang, auto);
    const row = (who) => o.page.locator(".rt-accts > li[title]:not(.rt-fold):not(.rt-sub)").filter({ has: o.page.locator(".who", { hasText: who }) });
    await row("Beta key").waitFor();
    return { ...o, row };
  };
  // a drag across a row's text selects it, from its model to what it says
  // (the name opens the provider, so the drag starts past it)
  const selectText = async (page, li) => {
    const [a, b] = await Promise.all([li.locator("code.mdl").boundingBox(), li.locator(":scope > em").boundingBox()]);
    await page.mouse.move(a.x + 2, a.y + a.height / 2);
    await page.mouse.down();
    await page.mouse.move(b.x + b.width - 2, b.y + b.height / 2, { steps: 8 });
    await page.mouse.up();
    return page.evaluate(() => String(getSelection()));
  };
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: only the circle on an account on the stage pins it first in its group, and again unpins`, { timeout: 60000 }, async (t) => {
      const { page, f, errors, row } = await stage(t, lang, false);
      const beta = row("Beta key"), dot = beta.locator(":scope > .dot"), w = said[lang];
      // the groups are read with the page: the circles pin once they are
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pin").length === 2);
      assert.equal(await dot.getAttribute("role"), "button");
      assert.equal(await dot.getAttribute("aria-pressed"), "false");
      assert.equal(await dot.getAttribute("aria-label"), w.use);
      assert.equal(await dot.getAttribute("title"), w.use, "the circle's tooltip says what a click does");
      // the row itself is no button, and its tooltip doesn't say it pins
      assert.equal(await beta.getAttribute("role"), null);
      assert.equal(await beta.getAttribute("tabindex"), null);
      assert.ok(!(await beta.getAttribute("title")).includes(w.use), await beta.getAttribute("title"));
      assert.equal(await page.locator(".rt-accts .dot.pinned").count(), 0, "nothing pinned yet");
      const whoAt = await beta.locator(".who").boundingBox();

      // a click on the row's body, and a drag selecting its text, pin nothing
      const b = await beta.boundingBox();
      await beta.click({ position: { x: b.width - 12, y: b.height / 2 } });
      await beta.locator(":scope > em").click();
      assert.ok((await selectText(page, beta)).length > 0, "the drag selected the row's text");
      // the circle's click is the first and only one sent
      await dot.click();
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }]);
      assert.equal(await dot.getAttribute("aria-pressed"), "true");
      assert.equal(await dot.getAttribute("title"), w.back);
      assert.equal(await row("Alpha key").locator(".dot.pinned").count(), 0, "only the one clicked is pinned");
      // the pin is drawn in the circle, in ink, no arrow after the name,
      // and the row hasn't moved
      const [db, pb] = await Promise.all([dot.boundingBox(), dot.locator("svg").boundingBox()]);
      const dc = center(db), pc = center(pb);
      assert.ok(Math.abs(dc.x - pc.x) < 1.5 && Math.abs(dc.y - pc.y) < 1.5 && pb.width <= 13, JSON.stringify({ db, pb }));
      const ink = await page.evaluate(() => { const d = document.createElement("i"); d.style.color = "var(--fg)"; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; });
      assert.equal(await dot.locator("svg").evaluate((s) => getComputedStyle(s).color), ink);
      assert.equal(await page.locator(".rt-accts .rt-first").count(), 0);
      assert.deepEqual(await beta.locator(".who").boundingBox(), whoAt);

      // again, from the keyboard: back to the group's own order
      await dot.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => !document.querySelector(".rt-accts .dot.pinned"));
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }, { id: "mine", first: "" }]);
      assert.equal(await dot.getAttribute("aria-pressed"), "false");
      assert.equal(await dot.getAttribute("title"), w.use);

      // the hit area reaches 8px past the circle's middle, the 8px circle's
      // own edge 4px away, without anything else under the pointer there
      const c = center(await dot.boundingBox());
      assert.ok(await page.evaluate(({ x, y }) => [[x - 8, y], [x + 8, y], [x, y - 8], [x, y + 8]].every(([px, py]) => document.elementFromPoint(px, py)?.closest(".dot.pin")), c), "the circle's hit area");
      await page.mouse.click(c.x, c.y + 8);
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
      assert.deepEqual(f.sent.at(-1), { id: "mine", first: "beta/kb" });
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: only the circle on a row of the group editor's plan pins it, and again unpins`, { timeout: 60000 }, async (t) => {
      const { page, f, errors } = await open(t, lang, false, "groups");
      await page.locator('.rt-group[data-id="mine"]').click({ position: { x: 40, y: 12 } });
      const ed = page.locator('.rt-gedit[data-gslot="mine"]');
      const rows = ed.locator(".rt-gplan-list > li"), w = said[lang];
      await rows.nth(1).waitFor();
      const beta = rows.filter({ hasText: "Beta key" }), dot = beta.locator(":scope > .dot");
      assert.equal(await dot.getAttribute("role"), "button");
      assert.equal(await dot.getAttribute("aria-pressed"), "false");
      assert.equal(await dot.getAttribute("title"), w.use);
      assert.equal(await beta.getAttribute("role"), null);
      assert.equal(await beta.getAttribute("tabindex"), null);
      // the row's name and its body pin nothing; the circle does
      await bring(page, beta);
      await beta.locator(".mn").click();
      const b = await beta.boundingBox();
      await beta.click({ position: { x: b.width - 4, y: b.height / 2 } });
      await dot.click();
      await page.waitForFunction(() => document.querySelectorAll(".rt-gplan-list .dot.pinned").length === 1);
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }]);
      const pinned = ed.locator(".rt-gplan-list > li").filter({ hasText: "Beta key" }).locator(":scope > .dot");
      assert.equal(await pinned.getAttribute("aria-pressed"), "true");
      assert.equal(await pinned.getAttribute("title"), w.back);
      assert.equal(await pinned.locator("svg").count(), 1);
      assert.equal(await page.locator(".rt-gplan-list .rt-first").count(), 0);
      // the keyboard: Enter on the circle unpins, and the circle keeps the focus
      await pinned.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => !document.querySelector(".rt-gplan-list .dot.pinned") && document.activeElement?.matches(".rt-gplan-list .dot.pin"));
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }, { id: "mine", first: "" }]);
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: a request to a group magpie found offers no pin`, { timeout: 60000 }, async (t) => {
    const { page, f, errors, row } = await stage(t, "en", true);
    // the groups read: the user's group's row can be pinned
    await row("Gamma key").locator(".dot.pin").waitFor();
    const beta = row("Beta key"), dot = beta.locator(":scope > .dot");
    await dot.click({ force: true });
    assert.equal(await dot.getAttribute("role"), null);
    assert.equal(await dot.getAttribute("title"), null);
    assert.ok(!(await dot.evaluate((d) => d.classList.contains("pin"))));
    // the Gamma circle's click is the only one sent
    await row("Gamma key").locator(".dot.pin").click();
    await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
    assert.deepEqual(f.sent, [{ id: "mine", first: "gamma/kc" }]);
    assert.deepEqual(errors, []);
  });
}
