// Run with Node's test runner and Playwright on the module path; see README.md.
// Sign-ins that work on one computer at a time, kept on the server for the
// computer that has them (migken, plugins#2476):
// - under Sign-ins in Sync's form, Advanced has the tick, shown only while
//   Sign-ins is on; Save posts signInsPark, and a setup from before posts
//   none at all;
// - another computer's set is a line under the sync's status with the
//   computer, its subscriptions and a "Take them here…" button; Cancel in
//   the confirmation posts nothing, Take posts davsync/take-parked with
//   that computer's id and the line goes once the reply has no set; a take
//   that fails says why in the line.
// In all five languages, at 1100 and 420px, Chromium and WebKit, nothing
// wider than the window. The API is faked; nothing is synced.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const base = { on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, signIns: true, last: new Date(Date.now() - 60000).toISOString() };
const parked = [
  { computer: "c-old", name: "Old MacBook", at: new Date(Date.now() - 3 * 86400000).toISOString(), subs: ["MiniMax Code", "WorkBuddy"] },
  { computer: "c-gone", name: "Studio PC", at: new Date(Date.now() - 9 * 86400000).toISOString(), subs: ["Qoder"] },
];

function serve(lang, posts, takes, opts) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let sync = { ...base, parked };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/davsync/save") {
      const b = request.postDataJSON();
      posts.push(b);
      sync = { ...sync, signIns: !!b.signIns, signInsPark: !!b.signInsPark };
      return json(sync);
    }
    if (pathname === "/api/davsync/take-parked") {
      const b = request.postDataJSON();
      takes.push(b);
      if (opts.fail) return route.fulfill({ status: 400, json: { error: opts.fail } });
      sync = { ...sync, parked: sync.parked.filter((p) => p.computer !== b.computer) };
      return json({ ...sync, took: { Added: 2, Replaced: 0, Kept: 0 } });
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function noneWider(page) {
  const wide = await page.evaluate(() => {
    const out = [];
    if (document.scrollingElement.scrollWidth > innerWidth) out.push("page " + document.scrollingElement.scrollWidth);
    for (const r of document.querySelectorAll("#syncList .sync-form, #syncList .sync-parked, #syncList .sync-parked button, #syncList .sync-park, dialog.action-confirm")) {
      const b = r.getBoundingClientRect();
      if (b.right > innerWidth + 0.5) out.push(r.className + " " + b.right);
    }
    return out;
  });
  assert.deepEqual(wide, [], "wider than the window");
}

async function open(engine, width, lang, t, opts = {}) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
  const errors = [], posts = [], takes = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, posts, takes, opts));
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-sync-parked${opts.fail ? "-fail" : ""}.png`), fullPage: true });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  await page.goto("http://magpie.test/");
  await page.locator("#prefs").click();
  await openPart(page, "sync");
  const list = page.locator("#syncList");
  const first = list.locator(".row.pref").first();
  await first.waitFor({ state: "visible" });
  return { page, list, first, errors, posts, takes };
}

const click = async (page, loc) => { await reach(page, loc); await loc.click(); };
const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
const waitFor = async (page, arr, n, what) => {
  for (let i = 0; i < 250 && arr.length < n; i++) await page.waitForTimeout(20);
  assert.equal(arr.length, n, what);
  return arr[n - 1];
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const w = (k, vars) => tr(lang, k, vars);
      test(`${engine} ${width}px ${lang}: another computer's kept sign-ins are taken only when asked`, async (t) => {
        const { page, list, errors, takes } = await open(engine, width, lang, t);
        const lines = list.locator(".sync-parked");
        await lines.first().waitFor();
        assert.equal(await lines.count(), 2, "a line for each computer");
        const texts = await lines.allTextContents();
        for (const [i, p] of parked.entries()) {
          const head = w("{names}: kept on the server for {computer}, updated {when}.", { names: p.subs.join(", "), computer: p.name, when: "@" }).split("@")[0];
          assert.ok(texts[i].startsWith(head), `line ${i} reads ${JSON.stringify(texts[i])}, want it to start ${JSON.stringify(head)}`);
          assert.ok(texts[i].endsWith(w("Take them here…")), `line ${i} has its button`);
        }
        assert.ok(await lines.first().isVisible(), "the line shows without hovering");
        await noneWider(page);

        // Cancel takes nothing
        const take = lines.first().locator("button", { hasText: exact(w("Take them here…")) });
        await click(page, take);
        const dialog = page.locator("dialog.action-confirm");
        await dialog.waitFor();
        assert.equal(await dialog.locator("h2").textContent(), w("Take the sign-ins from {computer}?", { computer: "Old MacBook" }));
        assert.equal(await dialog.locator("p").textContent(), w("{names} will be signed in here and taken off the server. {computer} lets go of them the next time it syncs; until then both use the same sign-in, and the vendor may sign one of them out. Take them only from a computer that's gone or no longer used.", { names: "MiniMax Code, WorkBuddy", computer: "Old MacBook" }));
        await noneWider(page);
        await click(page, dialog.locator("button", { hasText: exact(w("Cancel")) }));
        await dialog.waitFor({ state: "detached" });
        await page.waitForTimeout(100);
        assert.equal(takes.length, 0, "Cancel took the sign-ins");

        // Take: that computer's id, and its line goes
        await click(page, take);
        await dialog.waitFor();
        await click(page, dialog.locator("button", { hasText: exact(w("Take them here")) }));
        assert.deepEqual(await waitFor(page, takes, 1, "takes posted"), { computer: "c-old" });
        await page.waitForFunction(() => document.querySelectorAll("#syncList .sync-parked").length === 1);
        assert.ok((await lines.first().textContent()).includes("Studio PC"), "the other computer's set is still offered");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width}px ${lang}: a take that fails says why`, async (t) => {
        const { page, list, errors, takes } = await open(engine, width, lang, t, { fail: "those sign-ins aren't kept on the server any more" });
        const line = list.locator(".sync-parked").first();
        await click(page, line.locator("button", { hasText: exact(w("Take them here…")) }));
        const dialog = page.locator("dialog.action-confirm");
        await dialog.waitFor();
        await click(page, dialog.locator("button", { hasText: exact(w("Take them here")) }));
        await waitFor(page, takes, 1, "takes posted");
        await page.waitForFunction(() => document.querySelector("#syncList .sync-parked")?.classList.contains("bad"));
        assert.equal(await line.textContent(), "those sign-ins aren't kept on the server any more");
        await noneWider(page);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${width}px ${lang}: this computer keeps its own on the server only when ticked`, async (t) => {
        const { page, list, first, errors, posts } = await open(engine, width, lang, t);
        const edit = async () => {
          await click(page, first.locator("button", { hasText: exact(w("Edit")) }));
          return list.locator(".sync-form");
        };
        let form = await edit();
        assert.equal(await form.locator("details.sync-advanced").evaluate((d) => d.open), true, "Advanced folded with sign-ins on");
        const row = form.locator("label.sync-park");
        await row.waitFor({ state: "visible" });
        assert.equal((await row.textContent()).trim(), w("Keep the ones that work on one computer at a time on the server, for this computer"));
        const box = row.locator("input");
        assert.equal(await box.isChecked(), false);
        await noneWider(page);
        await click(page, form.locator("button.primary"));
        assert.ok(!("signInsPark" in await waitFor(page, posts, 1, "saves posted")), "an old setup posted signInsPark");
        await form.waitFor({ state: "detached" });

        form = await edit();
        await click(page, box);
        await click(page, form.locator("button.primary"));
        assert.equal((await waitFor(page, posts, 2, "saves posted")).signInsPark, true);
        await form.waitFor({ state: "detached" });

        // opened again: ticked; the sign-ins unticked hide it and save it off
        form = await edit();
        await row.waitFor({ state: "visible" });
        assert.equal(await box.isChecked(), true);
        const siTick = form.locator("label.tick", { hasText: w("Sign-ins: subscription accounts and plugin sign-ins") }).locator("input");
        await click(page, siTick);
        await row.waitFor({ state: "hidden" });
        await click(page, form.locator("button.primary"));
        const off = await waitFor(page, posts, 3, "saves posted");
        assert.equal(off.signIns, false);
        assert.equal(off.signInsPark, false);
        await form.waitFor({ state: "detached" });
        assert.deepEqual(errors, []);
      });
    }
  }
}
