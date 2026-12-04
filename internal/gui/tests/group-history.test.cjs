// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's History (groups/history): its row's menu and its editor's
// heading open it. The versions are listed newest first, Now picked and
// told apart from the version before it, field by field: models taken
// out and put in, routing before and after. Another version picked is
// told apart from Now, and Compare with… picks the other side. Restore
// sends groups/restore with the version, and the sheet comes back with
// the restore as the newest version. A group with no history says so.
// At 420px and 1024px, in every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/big", name: "Big", providerName: "A", icon: "generic" },
  { id: "a/small", name: "Small", providerName: "A", icon: "generic" },
  { id: "a/eye", name: "Eye", providerName: "A", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const V1 = { id: "mine", name: "Mine", members: ["a/big", "a/small"], routing: "order" };
const V2 = { id: "mine", name: "Mine", members: ["a/small", "a/eye"], routing: "order" };
// Eye put first, the routing and a note set
const V3 = { id: "mine", name: "Mine", members: ["a/eye", "a/small"], routing: "", note: "night shift" };
const at = (min) => new Date(Date.now() - min * 60000).toISOString();

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let versions = [
    { v: 1, at: at(300), kind: "created", group: V1 },
    { v: 2, at: at(60), kind: "changed", group: V2 },
    { v: 3, at: at(5), kind: "changed", group: V3 },
  ];
  let mine = V3;
  const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {},
    groups: [
      { id: "first", name: "First", members: ["a/big"], ready: true, memberInfo: info(["a/big"]) },
      { ...mine, ready: true, memberInfo: info(mine.members) },
    ] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/history") {
      const b = body();
      posts.push(["history", b]);
      return json({ versions: b.group.id === "mine" ? versions : [] });
    }
    if (url.pathname === "/api/groups/restore") {
      const b = body();
      posts.push(["restore", b]);
      const v = versions.find((x) => x.v === b.version);
      mine = v.group;
      versions = [...versions, { v: 4, at: new Date().toISOString(), kind: "restored", from: v.v, group: v.group }];
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width) {
  const errors = [], posts = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-history-${engine}-${lang}-${width}.png`) }).catch(() => {});
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
  await page.route("**/*", serve(lang, posts));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator('.rt-groups > .rt-group[data-id="mine"]').waitFor();
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  return { page, errors, posts, say };
}

const inside = async (page, width, ...locs) => {
  for (const l of locs) {
    const b = await l.boundingBox();
    assert(b && b.x >= 0 && b.x + b.width <= width + 0.5, `${await l.evaluate((e) => e.className)} is off the window: ${JSON.stringify(b)}`);
  }
};
// the diff's rows: [label, text]
const rows = (sheet) => sheet.locator(".rt-ghist-row").evaluateAll((ns) => ns.map((n) => [n.querySelector(".k").textContent, [...n.querySelector(".val").children].map((c) => c.textContent).join("|")]));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      test(`${engine} ${lang} ${width}px: a group's versions are listed, told apart and restored`, async (t) => {
        const { page, errors, posts, say } = await open(t, engine, lang, width);
        await page.locator('.rt-group[data-id="mine"]').click({ button: "right" });
        await page.locator(".row-menu .rm-item", { hasText: await say("History…") }).click();
        const sheet = page.locator("#modal .rt-ghist");
        await sheet.waitFor();
        assert.equal(await sheet.locator(".ehead b").textContent(), await say("History of {name}", { name: "Mine" }));
        // newest first, Now picked
        const items = sheet.locator(".rt-ghist-v");
        assert.equal(await items.count(), 3);
        assert.match(await items.nth(0).locator(".n").textContent(), /^v3 · /);
        assert.equal(await items.nth(0).getAttribute("aria-pressed"), "true");
        assert.equal(await items.nth(2).locator("b").textContent(), await say("Created"));
        // Now against the version before it: the note, the models' order
        // and the routing changed
        const routing = await say("Routing"), note = await say("Note"), models_ = await say("Models");
        assert.equal(await sheet.locator(".rt-ghist-head > span").textContent(), await say("{from} → {to}", { from: "v2", to: await say("Now") }));
        const now = await rows(sheet);
        assert.deepEqual(now.map((r) => r[0]), [note, models_, routing]);
        assert.equal(now[0][1], `${await say("not set")}| → |night shift`);
        assert.equal(now[1][1], await say("Order: {list}", { list: "A · Eye" + await say(", ") + "A · Small" }));
        // what each changed, under it
        assert.equal(await items.nth(1).locator(".what").textContent(), models_);
        const restore = sheet.locator(".rt-ghist-go");
        assert(await restore.isDisabled(), "Now can't be restored");
        await inside(page, width, sheet.locator(".rt-ghist-list"), sheet.locator(".rt-ghist-diff"), restore);
        // the first version, against Now: what restoring it would change
        await items.nth(2).click();
        assert.equal(await sheet.locator(".rt-ghist-head > span").textContent(), await say("{from} → {to}", { from: await say("Now"), to: "v1" }));
        const back = await rows(sheet);
        const mrow = back.find((r) => r[0] === models_);
        assert.equal(mrow[1], "− A · Eye|+ A · Big");
        assert(back.some((r) => r[0] === routing));
        // Compare with… the version before it
        await sheet.locator(".rt-ghist-cmp").click();
        await page.locator(".row-menu .rm-item", { hasText: "v2 · " }).click();
        assert.equal(await sheet.locator(".rt-ghist-head > span").textContent(), await say("{from} → {to}", { from: "v2", to: "v1" }));
        assert.deepEqual((await rows(sheet)).map((r) => r[0]), [models_]);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-history-diff-${engine}-${lang}-${width}.png`) });
        assert.equal(await restore.textContent(), await say("Restore {v}", { v: "v1" }));
        await restore.click();
        await page.locator("#modal .rt-ghist .rt-ghist-v").nth(3).waitFor();
        assert.deepEqual(posts.find((p) => p[0] === "restore")[1], { group: { id: "mine" }, version: 1 });
        // back as the newest version, picked
        const after = page.locator("#modal .rt-ghist .rt-ghist-v");
        assert.equal(await after.nth(0).locator("b").textContent(), await say("Restored v{n}", { n: 1 }));
        assert.equal(await after.nth(0).getAttribute("aria-pressed"), "true");
        assert.deepEqual(await page.locator('.rt-group[data-id="mine"]').evaluate((r) => r.textContent.includes("Eye")), false);
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: the editor's heading opens History; a group with none says so`, async (t) => {
    const { page, errors, say } = await open(t, engine, "en", 1024);
    await page.locator('.rt-group[data-id="first"]').click();
    const btn = page.locator('.rt-gedit[data-gslot="first"] .ehead .rt-ghistbtn');
    await btn.click();
    const sheet = page.locator("#modal .rt-ghist");
    await sheet.waitFor();
    assert.equal(await sheet.locator(".rt-ghist-none").textContent(), await say("Nothing changed yet. From now on each save of {name} is kept here, to compare and go back to.", { name: "First" }));
    assert.equal(await sheet.locator(".rt-ghist-v").count(), 0);
    assert.deepEqual(errors, []);
  });
}
