// Run with Node's test runner and Playwright on the module path; see README.md.
// WorkBuddy's own sign-in switched (Kevendryr on X): magpie keeps a copy of
// each account the WorkBuddy app has been signed in to (provider.AppSignIns),
// and the Agents row of a WorkBuddy not connected says the account it is
// signed in to. Its menu, headed Switch accounts only, lists them; a pick
// signs the app in to that one again (POST /api/agents/signin/{id} switch),
// the button says Switched and the status line names the account. Add an
// account… says to sign in to another in the app; Forget an account… asks,
// then forgets one that isn't signed in now. With no account kept, or
// connected, there is no entry. In every language, at a narrow width too, in
// Chromium and WebKit; no click moves the page. MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const own = [{ value: "auto", label: "Auto" }];
const agents = (w) => [
  { id: "workbuddy", name: "WorkBuddy", icon: "generic", path: "/fixture/workbuddy", wired: !!w.wired, signIns: w.wired || !w.signIns.length ? undefined : w.signIns, fields: [{ key: "model", label: "model", value: "auto", options: own }] },
  { id: "workbuddy-ai", name: "WorkBuddy AI", icon: "generic", path: "/fixture/workbuddy-ai", fields: [{ key: "model", label: "model", value: "auto", options: own }] },
];
const kept = () => [
  { user: "Bob", uid: "200" },
  { user: "李雷", uid: "100", active: true },
  { user: "Sam", uid: "300", lapsed: true },
];

function server(lang, w, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const state = () => ({ agents: agents(w), profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (req.method() === "POST" && url.pathname === "/api/agents/signin/workbuddy") {
      const body = req.postDataJSON();
      posts.push([url.pathname, body]);
      if (body.action === "switch") w.signIns = w.signIns.map((l) => ({ ...l, active: l.uid === body.uid || undefined }));
      if (body.action === "forget") w.signIns = w.signIns.filter((l) => l.uid !== body.uid);
      return json(state());
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const K = {
  head: "Switch accounts only",
  title: "Switch accounts only: {agent} is signed in as {user}. Pick another of its accounts to sign {agent} in to it, without connecting it to magpie.",
  switched: "Switched",
  said: "{agent} is now signed in as {user}",
  lapsed: "Sign-in required",
  add: "Add an account…",
  addSaid: "Sign in to another account in {agent}; magpie keeps each one it is signed in to",
  forget: "Forget an account…",
  forgetQ: "Forget {name}?",
  forgetSaid: "magpie forgets this account; {agent} stays signed in as it is. Sign in to it in {agent} again to have it back.",
  forgetBtn: "Forget",
};
const row = (id) => `.row.agent[data-id="${id}"]`;

async function open(engine, lang, width, w, t) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await (await browser.newContext({ viewport: { width, height: 640 }, reducedMotion: "reduce" })).newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], dialogs = [], posts = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("dialog", (d) => { dialogs.push(d.message()); d.dismiss(); });
  await page.route("**/*", server(lang, w, posts));
  await page.goto("http://magpie.test/?view=agents");
  await page.locator(`${row("workbuddy")} .ag-st`).waitFor();
  const tr = async (k, vars = {}) => {
    const s = await page.evaluate(([k, lang]) => (lang === "en" ? k : I18N[lang]?.[k]), [k, lang]);
    assert.ok(s, `${lang} has ${k.slice(0, 40)}`);
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, v), s);
  };
  const scrolled = () => page.evaluate(() => [document.scrollingElement.scrollTop, document.querySelector("#view-agents")?.scrollTop]);
  return { page, errors, dialogs, posts, tr, scrolled };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [980, 420]) {
      test(`${engine} ${lang} ${width}px: WorkBuddy's row switches the app to another of its sign-ins`, async (t) => {
        const w = { signIns: kept() };
        const { page, errors, dialogs, posts, tr, scrolled } = await open(engine, lang, width, w, t);
        const wb = { agent: "WorkBuddy" };
        for (const k of Object.values(K)) await tr(k);
        const st = page.locator(`${row("workbuddy")} .ag-st`);
        const who = st.locator("button.ag-acc.ag-who");
        await who.waitFor();
        assert.equal(await who.locator(".v").textContent(), "李雷");
        assert.equal(await who.getAttribute("title"), await tr(K.title, { ...wb, user: "李雷" }));
        assert.equal(await who.locator(".ok").isVisible(), false);
        // WorkBuddy AI keeps none here: no entry
        assert.equal(await page.locator(`${row("workbuddy-ai")} .ag-who`).count(), 0);
        const wide = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
        assert.ok(wide <= 0, `the page scrolls sideways by ${wide}px`);
        const box = await who.boundingBox();
        assert.ok(box && box.x >= 0 && box.x + box.width <= width, `button off screen: ${JSON.stringify(box)}`);
        const top = await scrolled();

        await who.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), await tr(K.head));
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Bob", "李雷", "Sam", await tr(K.add), await tr(K.forget)]);
        assert.equal(await menu.locator(".pm-item.on .pm-name").allTextContents().then((x) => x.join()), "李雷");
        assert.equal(await menu.locator(".pm-item", { hasText: "Sam" }).locator(".pm-note").textContent(), await tr(K.lapsed));
        const mb = await menu.boundingBox();
        assert.ok(mb.x >= 0 && mb.x + mb.width <= width, `menu off screen: ${JSON.stringify(mb)}`);
        await menu.locator(".pm-item", { hasText: "Bob" }).click();
        await page.waitForFunction(() => document.querySelector('.row.agent[data-id="workbuddy"] .ag-who .v')?.textContent === "Bob");
        assert.deepEqual(posts, [["/api/agents/signin/workbuddy", { action: "switch", uid: "200" }]]);
        const now = st.locator("button.ag-who");
        assert.ok(await now.locator(".ok").isVisible(), "Switched shows on the button");
        assert.equal((await now.locator(".ok").textContent()).trim(), await tr(K.switched));
        assert.equal(await page.locator("#status").textContent(), await tr(K.said, { ...wb, user: "Bob" }));

        // Add an account…: says where; nothing is sent
        await now.click();
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: await tr(K.add) }).click();
        await page.waitForFunction((s) => document.querySelector("#status")?.textContent === s, await tr(K.addSaid, wb));
        assert.equal(posts.length, 1);

        // Forget an account…: the ones not signed in now, asked first
        await now.click();
        await menu.waitFor();
        await menu.locator(".pm-item", { hasText: await tr(K.forget) }).click();
        await page.waitForFunction((s) => document.querySelector(".proto-menu .pm-head")?.textContent === s, await tr(K.forget));
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["李雷", "Sam"]);
        await menu.locator(".pm-item", { hasText: "Sam" }).click();
        const ask = page.locator("dialog.action-confirm");
        await ask.waitFor();
        assert.equal(await ask.locator("h2").textContent(), await tr(K.forgetQ, { name: "Sam" }));
        assert.equal(await ask.locator("p").textContent(), await tr(K.forgetSaid, wb));
        await ask.locator("button.primary", { hasText: await tr(K.forgetBtn) }).click();
        await page.waitForFunction(() => !document.querySelector("dialog.action-confirm"));
        await page.locator(`${row("workbuddy")} .ag-who`).click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Bob", "李雷", await tr(K.add), await tr(K.forget)]);
        assert.deepEqual(posts[1], ["/api/agents/signin/workbuddy", { action: "forget", uid: "300" }]);
        await page.keyboard.press("Escape");

        assert.equal(posts.length, 2);
        assert.deepEqual(dialogs, []);
        assert.deepEqual(errors, []);
        assert.ok(top.every((v) => v === 0 || v === undefined), `page was scrolled ${top}`);
      });
    }
  }

  test(`${engine}: a cancelled Forget sends nothing`, async (t) => {
    const w = { signIns: kept() };
    const { page, errors, posts } = await open(engine, "en", 980, w, t);
    await page.locator(`${row("workbuddy")} .ag-who`).click();
    const menu = page.locator(".proto-menu");
    await menu.locator(".pm-item", { hasText: K.forget }).click();
    await page.waitForFunction((s) => document.querySelector(".proto-menu .pm-head")?.textContent === s, K.forget);
    await menu.locator(".pm-item", { hasText: "Bob" }).click();
    const ask = page.locator("dialog.action-confirm");
    await ask.waitFor();
    await ask.locator("button", { hasText: "Cancel" }).click();
    await page.waitForFunction(() => !document.querySelector("dialog.action-confirm"));
    assert.deepEqual(posts, []);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: no entry with no account kept, or connected`, async (t) => {
    for (const w of [{ signIns: [] }, { signIns: kept(), wired: true }]) {
      const { page, errors } = await open(engine, "en", 980, w, t);
      await page.locator(`${row("workbuddy")} .ag-st`).waitFor();
      assert.equal(await page.locator(`${row("workbuddy")} .ag-who`).count(), 0, JSON.stringify(w));
      assert.deepEqual(errors, []);
    }
  });
}
