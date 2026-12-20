// Run with Node's test runner and Playwright on the module path; see README.md.
// xiaoyumuxi on Discord: on the live routing stage, an account under a
// request to a group of the user's can be pinned first in that group
// (POST /api/groups/first with the row's provider/accountId). chen on
// Discord: a click anywhere on the row pinned it, so selecting its text
// or a stray click pinned by accident. Only the circle at the start of
// the row pins now: a click on the row's body, or a drag selecting its
// text, sends nothing. The circle is a toggle button (aria-pressed) whose
// tooltip says what a click does; pinned, it shows a pin in place of the
// circle (filled, leaning as 📌 does, in the text's colour, about a fifth
// bigger than the outline it was: chen found that one easy to miss), with
// no arrow after the name and without moving the row, and a second click, here from the keyboard, sends "". Its hit area reaches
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
  en: {
    use: "Pin to use this one first", back: "Pinned, used first. Click to unpin", head: "Pinned first",
    gUse: "Pin this group to use it first", gBack: "Pinned group, used first. Click to unpin", gHead: "Pinned group",
  },
  zh: {
    use: "固定：优先使用这个", back: "已固定，优先使用。点击取消固定", head: "已固定",
    gUse: "固定此组：优先使用组内渠道", gBack: "已固定组，优先使用。点击取消固定", gHead: "已固定组",
  },
};
const center = (b) => ({ x: b.x + b.width / 2, y: b.y + b.height / 2 });
// inkColour: the page's text colour (--fg) in the theme it shows
const inkColour = (page) => page.evaluate(() => { const d = document.createElement("i"); d.style.color = "var(--fg)"; document.body.append(d); const c = getComputedStyle(d).color; d.remove(); return c; });
// glyph draws a pinned circle's pin at 4x and measures its ink: its widest
// side and area in CSS px, and how it leans: the correlation of its ink's
// x with its height, 1 for a line from bottom left to top right, 0 upright
const glyph = (dot) => dot.locator("svg").evaluate(async (s) => {
  const k = 4, w = Math.round(s.getBoundingClientRect().width), c = document.createElement("canvas");
  c.width = c.height = w * k;
  const copy = s.cloneNode(true);
  copy.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  copy.setAttribute("width", w * k);
  copy.setAttribute("height", w * k);
  copy.setAttribute("style", "color: #000");
  const img = new Image();
  img.src = "data:image/svg+xml," + encodeURIComponent(new XMLSerializer().serializeToString(copy));
  await img.decode();
  const x = c.getContext("2d");
  x.drawImage(img, 0, 0);
  const px = x.getImageData(0, 0, w * k, w * k).data, n = w * k;
  let x0 = n, x1 = -1, y0 = n, y1 = -1, ink = 0, sx = 0, sy = 0, sxx = 0, syy = 0, sxy = 0;
  for (let y = 0; y < n; y++) for (let i = 0; i < n; i++) {
    if (px[(y * n + i) * 4 + 3] < 128) continue;
    ink++; sx += i; sy += y; sxx += i * i; syy += y * y; sxy += i * y;
    x0 = Math.min(x0, i); x1 = Math.max(x1, i); y0 = Math.min(y0, y); y1 = Math.max(y1, y);
  }
  const vx = sxx / ink - (sx / ink) ** 2, vy = syy / ink - (sy / ink) ** 2, cxy = sxy / ink - (sx / ink) * (sy / ink);
  return { side: Math.max(x1 - x0 + 1, y1 - y0 + 1) / k, area: ink / k / k, lean: ink ? Math.round(-cxy / Math.sqrt(vx * vy) * 100) / 100 : 0 };
});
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
      // chen on Discord: the head says when one of the group is pinned, so
      // a folded or long stage still tells it; none pinned, it says nothing
      const head = page.locator(".rt-what .rt-pinned");
      assert.equal(await head.count(), 0, "the head says nothing pinned");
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
      await head.waitFor();
      assert.equal((await head.innerText()).trim(), w.head);
      assert.equal(await head.locator("svg path").evaluate((p) => getComputedStyle(p).fill), await inkColour(page));
      assert.ok((await head.boundingBox()).height <= 20, "the head's pin sits on its line");
      // the pin is drawn in the circle, in ink, no arrow after the name,
      // and the row hasn't moved
      const [db, pb] = await Promise.all([dot.boundingBox(), dot.locator("svg").boundingBox()]);
      const dc = center(db), pc = center(pb);
      assert.ok(Math.abs(dc.x - pc.x) < 1.5 && Math.abs(dc.y - pc.y) < 1.5 && pb.width <= 15, JSON.stringify({ db, pb }));
      assert.equal(await dot.locator("svg").evaluate((s) => getComputedStyle(s).color), await inkColour(page));
      assert.equal(await page.locator(".rt-accts .rt-first").count(), 0);
      assert.deepEqual(await beta.locator(".who").boundingBox(), whoAt);
      assert.equal((await beta.boundingBox()).height, b.height, "the row is as tall as before");
      // chen on Discord: the outline pin, as small as the circles, was
      // easy to miss. It is filled, a fifth bigger than the 12px outline
      // was (9.3px at its tallest) and leaning, its head up and right
      const g = await glyph(dot);
      console.log(`${engine} ${lang} stage pin: ${JSON.stringify(g)}`);
      assert.ok(g.side >= 10.8 && g.side <= 13, `the pin's ink is ${g.side}px at its widest`);
      assert.ok(g.area >= 40, `the pin is filled: ${g.area}px² of ink`);
      assert.ok(g.lean > 0.4, `the pin leans, head up and right: ${g.lean}`);
      // in the dark theme too it is the text's colour
      await page.evaluate(() => { document.documentElement.dataset.theme = "dark"; });
      assert.equal(await dot.locator("svg").evaluate((s) => getComputedStyle(s).color), await inkColour(page));
      assert.equal(await dot.locator("svg path").evaluate((p) => getComputedStyle(p).fill), await inkColour(page));
      await page.evaluate(() => { document.documentElement.dataset.theme = "light"; });

      // again, from the keyboard: back to the group's own order
      await dot.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => !document.querySelector(".rt-accts .dot.pinned"));
      assert.deepEqual(f.sent, [{ id: "mine", first: "beta/kb" }, { id: "mine", first: "" }]);
      await page.waitForFunction(() => !document.querySelector(".rt-what .rt-pinned"));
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
      // the plan's pin: filled, a fifth bigger than its 10px outline was
      const g = await glyph(pinned);
      console.log(`${engine} ${lang} plan pin: ${JSON.stringify(g)}`);
      assert.ok(g.side >= 9 && g.area >= 28 && g.lean > 0.4, JSON.stringify(g));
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

  // chen on Discord: a folded multi-account parent row on the Routing stage can
  // be pinned as a group ("member:<provider>/<model>"), showing the same black
  // pin on its circle and "Pinned group" / "已固定组" in the header; pinning a
  // parent group and pinning a single sub-account are mutually exclusive, and
  // clicking the circle never toggles the fold open or closed.
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang}: a folded parent group can be pinned and stays mutually exclusive with single accounts`, { timeout: 60000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const ctx = await browser.newContext({ viewport: { width: 1100, height: 900 }, reducedMotion: "reduce" });
      const page = await ctx.newPage();
      const errors = [], sent = [], wait = [];
      t.after(async () => { for (const w of wait) w(); await browser.close(); });
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
      const acct = (u, rank) => ({ id: "beta@" + u, provider: "beta", name: "Beta", who: u, kind: "account", model: "m", routing: "ordered", rank, accountId: u });
      const order = [
        { id: "alpha", provider: "alpha", name: "Alpha", who: "Alpha key", kind: "key", model: "m", routing: "ordered", rank: 0, accountId: "ka" },
        acct("b1@example.com", 1), acct("b2@example.com", 2), acct("b3@example.com", 3), acct("b4@example.com", 4),
      ];
      const t0 = Date.now() - 2000;
      const route = {
        id: 200, seq: 1, time: new Date(t0).toISOString(), agent: "claude", model: "group/mine", provider: "alpha",
        group: { id: "mine", name: "Mine", routing: "ordered", affinity: "", members: ["alpha/m", "beta/m"] }, order,
        tries: [{ id: "alpha", model: "m", start: new Date(t0 + 10).toISOString(), done: true, status: 200, ms: 200 }], done: true, status: 200, ms: 220, tokens: 80,
      };
      const group = { id: "mine", name: "Mine", members: ["alpha/m", "beta/m"], routing: "ordered", first: "", ready: true, memberInfo: [{ id: "alpha/m", ready: true }, { id: "beta/m", ready: true }] };
      const groupsPayload = () => ({
        models: [{ id: "alpha/m", name: "m", provider: "alpha", providerName: "Alpha", icon: "generic" }, { id: "beta/m", name: "m", provider: "beta", providerName: "Beta", icon: "generic" }],
        groups: [{ ...group }], pools: [], deciders: [], found: true, links: {}, from: {},
      });
      await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
      await page.route("**/*", async (r) => {
        const req = r.request(), url = new URL(req.url());
        const json = (data) => r.fulfill({ json: data });
        if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:true};` });
        if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
        if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude", icon: "generic", path: "/fixture", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
        if (url.pathname === "/api/plugins") return json({ plugins: [] });
        if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
        if (url.pathname === "/api/gateway/trace") {
          const out = (routes) => json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes });
          if (!url.searchParams.get("wait")) return out([route]);
          return new Promise((res) => wait.push(() => res(out([]))));
        }
        if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
        if (url.pathname === "/api/groups") return json(groupsPayload());
        if (req.method() === "POST" && url.pathname === "/api/groups/first") {
          const body = req.postDataJSON();
          sent.push(body);
          group.first = body.first;
          return json(groupsPayload());
        }
        if (url.pathname.startsWith("/api/")) return json({});
        const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
        const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
        return r.fulfill({ body: await fs.readFile(file), contentType });
      });
      await page.goto("http://magpie.test/?view=routing");
      const fold = page.locator(".rt-accts > li.rt-fold", { has: page.locator(".who", { hasText: /^Beta$/ }) });
      await fold.waitFor();
      const fdot = fold.locator(":scope > .dot");
      const head = page.locator(".rt-what .rt-pinned");
      const w = said[lang];
      await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold > .dot.pin"));
      assert.equal(await fdot.getAttribute("role"), "button");
      assert.equal(await fdot.getAttribute("aria-pressed"), "false");
      assert.equal(await fdot.getAttribute("title"), w.gUse);
      assert.equal(await head.count(), 0, "no header pin note before pinning");
      assert.equal(await fold.evaluate((e) => e.classList.contains("open")), false, "fold starts closed");

      // clicking the fold's circle pins the parent group without opening the fold
      await fdot.click();
      await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold > .dot.pinned"));
      assert.deepEqual(sent, [{ id: "mine", first: "member:beta/m" }]);
      assert.equal(await fold.evaluate((e) => e.classList.contains("open")), false, "pin click does not toggle fold");
      assert.equal(await fdot.getAttribute("aria-pressed"), "true");
      assert.equal(await fdot.getAttribute("title"), w.gBack);
      await head.waitFor();
      assert.equal((await head.innerText()).trim(), w.gHead);
      assert.equal(await fdot.locator("svg").evaluate((s) => getComputedStyle(s).color), await inkColour(page));

      // clicking the fold body expands it; sub-accounts stay unpinned
      await fold.locator(".who").click();
      const b2 = page.locator(".rt-accts > li[title]:not(.rt-fold):not(.rt-sub)", { has: page.locator(".who", { hasText: "b2@example.com" }) });
      await b2.waitFor();
      assert.equal(await fold.evaluate((e) => e.classList.contains("open")), true);
      assert.equal(await page.locator(".rt-accts .dot.pinned").count(), 1, "only the parent fold is pinned");

      // pinning a child sub-account replaces the parent group pin (mutually exclusive)
      const b2dot = b2.locator(":scope > .dot");
      await b2dot.click();
      await page.waitForFunction(() => !document.querySelector(".rt-accts > li.rt-fold > .dot.pinned") && document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
      assert.deepEqual(sent.at(-1), { id: "mine", first: "beta/b2@example.com" });
      assert.equal(await fdot.getAttribute("aria-pressed"), "false");
      assert.equal(await b2dot.getAttribute("aria-pressed"), "true");
      assert.equal((await head.innerText()).trim(), w.head);

      // pinning the parent fold again replaces the child sub-account pin
      await fdot.click();
      await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-fold > .dot.pinned") && document.querySelectorAll(".rt-accts .dot.pinned").length === 1);
      assert.deepEqual(sent.at(-1), { id: "mine", first: "member:beta/m" });
      assert.equal(await b2dot.getAttribute("aria-pressed"), "false");
      assert.equal(await fdot.getAttribute("aria-pressed"), "true");
      assert.equal((await head.innerText()).trim(), w.gHead);

      // keyboard Enter on the pinned fold circle unpins and hides the header note
      await fdot.focus();
      await page.keyboard.press("Enter");
      await page.waitForFunction(() => document.querySelectorAll(".rt-accts .dot.pinned").length === 0 && !document.querySelector(".rt-what .rt-pinned"));
      assert.deepEqual(sent.at(-1), { id: "mine", first: "" });
      assert.equal(await fold.evaluate((e) => e.classList.contains("open")), true, "keyboard unpin does not toggle fold");
      assert.deepEqual(errors, []);
    });
  }

  test(`${engine}: history route after restart keeps and toggles the pinned indicator when live trace is empty`, { timeout: 60000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const base = { icon: "generic", chat: "https://example.invalid/v1", models: [{ id: "m", on: true }], agents: [], fallback: [], headers: {}, routing: "ordered" };
    const key = (id, name) => ({ id, name, masked: id, active: true, on: true });
    const providers = { providers: [
      { ...base, id: "alpha", name: "Alpha", key: { set: true, masked: "ka" }, keyList: [key("ka", "Alpha key")] },
      { ...base, id: "beta", name: "Beta", key: { set: true, masked: "kb" }, keyList: [key("kb", "Beta key")] },
    ], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } };
    const seat = (p, k, rank) => ({ id: p, provider: p, name: p[0].toUpperCase() + p.slice(1), who: k.name, kind: "key", model: "m", routing: "ordered", rank, accountId: k.id });
    const t0 = Date.now() - 86400000;
    const dayStr = new Date(t0).toISOString().slice(0, 10);
    const pastRoute = {
      id: 500, seq: 1, time: new Date(t0).toISOString(), agent: "claude", model: "group/mine", provider: "beta",
      group: { id: "mine", name: "Mine", routing: "ordered", affinity: "", members: ["alpha/m", "beta/m"] },
      order: [seat("beta", key("kb", "Beta key"), 0), seat("alpha", key("ka", "Alpha key"), 1)],
      tries: [{ id: "beta", model: "m", start: new Date(t0 + 10).toISOString(), done: true, status: 200, ms: 200 }],
      done: true, status: 200, ms: 210, tokens: 80,
    };
    const group = { id: "mine", name: "Mine", members: ["alpha/m", "beta/m"], routing: "ordered", first: "beta/kb", ready: true, memberInfo: [{ id: "alpha/m", ready: true }, { id: "beta/m", ready: true }] };
    const sent = [];
    const ctx = await browser.newContext({ viewport: { width: 1200, height: 800 }, reducedMotion: "reduce" });
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.message); });
    const waits = [];
    t.after(async () => { for (const f of waits) f(); await browser.close(); });
    await page.addInitScript(() => localStorage.setItem("magpie.routingDepth", "models"));
    await page.route("**/*", async (r) => {
      const req = r.request(), url = new URL(req.url());
      const json = (data) => r.fulfill({ json: data });
      if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: 'window.bootPrefs={lang:"zh",theme:"light",web:true};' });
      if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
      if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude", icon: "generic", path: "/fixture", fields: [] }], profiles: [], settings: { lang: "zh", theme: "light" } });
      if (url.pathname === "/api/plugins") return json({ plugins: [] });
      if (url.pathname === "/api/providers") return json(providers);
      if (url.pathname === "/api/gateway/trace") {
        // Freshly restarted server: live in-memory trace is empty
        const out = () => json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
        if (!url.searchParams.get("wait")) return out();
        return new Promise((res) => waits.push(() => res(out())));
      }
      if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [{ day: dayStr, requests: 1 }], routes: url.searchParams.get("day") ? [pastRoute] : [] });
      if (url.pathname === "/api/groups") return json({ models: [], groups: [{ ...group }], pools: [], deciders: [], found: true, links: {}, from: {} });
      if (req.method() === "POST" && url.pathname === "/api/groups/first") {
        const body = req.postDataJSON();
        sent.push(body);
        group.first = body.first;
        return json({ models: [], groups: [{ ...group }], pools: [], deciders: [], found: true, links: {}, from: {} });
      }
      if (url.pathname.startsWith("/api/")) return json({});
      const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
      const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
      return r.fulfill({ body: await fs.readFile(file), contentType });
    });
    await page.goto("http://magpie.test/?view=routing");
    // Click the history day pill to view yesterday's route on the stage while live trace is empty
    const dayBtn = page.locator(".rt-days button.rt-day").nth(1);
    await dayBtn.waitFor();
    await dayBtn.click();
    const betaRow = page.locator(".rt-accts > li[title]", { has: page.locator(".who", { hasText: "Beta key" }) });
    await betaRow.waitFor();
    const dot = betaRow.locator(":scope > .dot");
    await page.waitForFunction(() => document.querySelector(".rt-accts > li[title] > .dot.pinned"));
    assert.equal(await dot.getAttribute("aria-pressed"), "true", "saved pin shown on history route");
    assert.equal((await page.locator(".rt-what .rt-pinned").innerText()).trim(), said.zh.head);
    await dot.click();
    await page.waitForFunction(() => !document.querySelector(".rt-accts .dot.pinned"));
    assert.deepEqual(sent, [{ id: "mine", first: "" }]);
    assert.deepEqual(errors, []);
  });
}
