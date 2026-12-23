// Run with Node's test runner and Playwright on the module path; see README.md.
// Smart edit: a group the user has is changed in words. Its editor's
// heading and its row's menu open it; the box takes the group's place in
// the list, with the group as it is, played, and changes a click asks
// for. The change goes to groups/draft with the group as before, and is
// shown before anything is saved: members added light up, those dropped
// fade. Allow and save saves the same group (groups/save under its own
// id): what the draft changed (members, routing, rules) from the draft,
// the rest (its note, affinity, a member's fast mark, its keys) as it
// was. Cancel and Escape fold the box back into the row with nothing
// sent; Edit opens the group's own editor with the change in it, unsaved.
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
// the group changed: what the draft doesn't speak of must stay
const MINE = { id: "mine", name: "Mine", note: "for the night shift", members: ["a/big", "a/small"], routing: "order", affinity: "turn", fast: ["a/small"], keys: ["k1"], rules: [] };
// the change: Big out, Eye in
const CHANGED = {
  group: { id: "mine", name: "Mine", members: ["a/small", "a/eye"], routing: "order", rules: [] },
  summary: "Small first; Eye when a turn has images.",
  roles: { "a/eye": "images" },
  tries: 1,
  model: "a/small",
};

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let mine = MINE;
  const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {},
    groups: [
      { id: "first", name: "First", members: ["a/big"], ready: true, memberInfo: info(["a/big"]) },
      { ...mine, ready: true, memberInfo: info(mine.members) },
      { id: "last", name: "Last", members: ["a/small"], ready: true, memberInfo: info(["a/small"]) },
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
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/draft") {
      const b = body();
      posts.push(["draft", b]);
      await new Promise((res) => setTimeout(res, 400));
      return json(CHANGED);
    }
    if (url.pathname === "/api/groups/save") {
      const b = body();
      posts.push(["save", b]);
      // as SaveGroup: no keys sent keeps the group's
      if (b.id === "mine") mine = { ...b, keys: b.keys ?? mine.keys, members: b.placed || b.members };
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
  const page = await (await browser.newContext({ viewport: { width, height: 1200 } })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-edit-${engine}-${lang}-${width}.png`) }).catch(() => {});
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
// the list's slots, in order: a row's group id, the box's slot
const slots = (page) => page.locator(".rt-groups > [data-gslot]").evaluateAll((ns) => ns.map((n) => (n.classList.contains("rt-gsmart") ? "box:" : "") + n.dataset.gslot));
// the box has opened: it grows with its overflow hidden, so a part
// below is clipped (and can't be clicked) until then. The stage's
// looping animations are left out.
const settled = (loc) => loc.evaluate((b) => Promise.all(b.getAnimations({ subtree: true }).filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      test(`${engine} ${lang} ${width}px: a group changed in words is shown in its place and saved as itself only on Allow and save`, async (t) => {
        const { page, errors, posts, say } = await open(t, engine, lang, width);
        // the group's editor has Smart edit in its heading
        await page.locator('.rt-group[data-id="mine"]').click();
        const ed = page.locator('.rt-gedit[data-gslot="mine"]');
        const btn = ed.locator(".ehead .rt-gsmartedit");
        assert.equal(await btn.getAttribute("aria-label"), await say("Smart edit"));
        await settled(ed);
        await inside(page, width, btn);
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-edit-editor-${engine}-${lang}-${width}.png`) });
        await btn.click();
        // the box stands where the group was, the group as it is in it
        const box = page.locator(".rt-gsmart");
        await box.waitFor();
        assert.deepEqual(await slots(page), ["first", "box:mine", "last"]);
        assert.equal(await page.locator(".rt-gedit").count(), 0, "the editor became the box");
        assert.equal(await box.locator(".rt-gsmart-hd b").textContent(), "Mine");
        assert.deepEqual(await box.locator(".rt-gsmart-mem li .mn").allTextContents(), ["A · Big", "A · Small"]);
        assert.equal(await box.locator(".rt-gf").count(), 1, "the group as it is plays");
        assert.equal(await box.locator(".rt-gsmart-ok").count(), 0, "nothing to allow before a change");
        const more = box.locator(".rt-gsmart-more");
        assert.equal(await more.evaluate((e) => e === document.activeElement), true, "the change box has the focus");
        assert.equal(await more.getAttribute("placeholder"), await say("Say what to change"));
        const ideas = box.locator(".rt-gsmart-idea");
        assert.deepEqual(await ideas.allTextContents(), [await say("Make it cheaper"), await say("Add a model that can see images"), await say("A cheap model at night and on weekends")]);
        await settled(box);
        await inside(page, width, box, more, ...(await ideas.all()));
        assert.equal(posts.length, 0, "opening it asks nothing");
        assert.equal(await box.locator(".rt-gsmart-mem li:is(.add, .gone)").count(), 0, "nothing is changed yet");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-edit-open-${engine}-${lang}-${width}.png`) });

        // the change goes with the group as before; the draft keeps its id
        await more.fill("add one that sees images");
        await more.press("Enter");
        const ok = box.locator(".rt-gsmart-ok");
        await ok.waitFor();
        assert.equal(posts[0][0], "draft");
        assert.equal(posts[0][1].text, "add one that sees images");
        assert.deepEqual(posts[0][1].before, { id: "mine", name: "Mine", members: ["a/big", "a/small"], routing: "order", weights: {}, weightTenths: {}, rules: [], classifier: "" });
        assert.equal((await ok.textContent()).trim(), await say("Allow and save"));
        // what the change does: Eye added and marked, Big dropped and struck
        assert.deepEqual(await box.locator(".rt-gsmart-mem li .mn").allTextContents(), ["A · Small", "A · Eye", "A · Big"]);
        assert.deepEqual(await box.locator(".rt-gsmart-mem li").evaluateAll((ls) => ls.map((l) => [l.className, l.querySelector(".mn").tagName])), [["", "SPAN"], ["add", "INS"], ["gone", "DEL"]]);
        assert.equal(await box.locator(".rt-gsmart-sum").textContent(), CHANGED.summary);
        assert.equal(await box.locator(".rt-gsmart-idea").count(), 0, "the ideas are for the group as it was");
        await settled(box);
        await inside(page, width, ok, box.locator(".rt-gf"));
        assert.equal(posts.filter((p) => p[0] === "save").length, 0, "saved before Allow and save");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-edit-draft-${engine}-${lang}-${width}.png`) });

        // Allow and save: the same group, what the draft didn't speak of
        // as it was, and the box folds back into its row
        await ok.click();
        await box.waitFor({ state: "detached" });
        const saves = posts.filter((p) => p[0] === "save");
        assert.equal(saves.length, 1);
        const b = saves[0][1];
        assert.deepEqual({ id: b.id, from: b.from, name: b.name, members: b.members, placed: b.placed, routing: b.routing, note: b.note, affinity: b.affinity, fast: b.fast, rules: b.rules, keys: b.keys },
          { id: "mine", from: undefined, name: "Mine", members: ["a/small", "a/eye"], placed: ["a/small", "a/eye"], routing: "order", note: MINE.note, affinity: "turn", fast: ["a/small"], rules: [], keys: undefined });
        assert.deepEqual(await slots(page), ["first", "mine", "last"], "no group was added");
        if (lang !== "en") {
          const keys = ["Smart edit", "Say what to change and magpie drafts it from your models", "Say what to change", "Make it cheaper", "Add a model that can see images", "A cheap model at night and on weekends", "Allow and save"];
          const missing = await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l][k]), [lang, keys]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: Smart edit from the row's menu; Escape and Cancel leave the group as it was; Edit opens its editor with the change unsaved`, async (t) => {
    const { page, errors, posts, say } = await open(t, engine, "en", 1024);
    const row = page.locator('.rt-group[data-id="mine"]');
    const fromMenu = async () => {
      await row.click({ button: "right" });
      await page.locator(".row-menu .rm-item", { hasText: await say("Smart edit") }).click();
      await page.locator(".rt-gsmart .rt-gsmart-more").waitFor();
      await settled(page.locator(".rt-gsmart"));
    };
    const box = page.locator(".rt-gsmart"), more = box.locator(".rt-gsmart-more");
    await fromMenu();
    assert.deepEqual(await slots(page), ["first", "box:mine", "last"]);
    await more.press("Escape");
    await box.waitFor({ state: "detached" });
    assert.deepEqual(await slots(page), ["first", "mine", "last"]);

    // a change drafted, then Cancel: nothing saved
    await fromMenu();
    await box.locator(".rt-gsmart-idea").first().click();
    await box.locator(".rt-gsmart-ok").waitFor();
    assert.equal(posts.at(-1)[1].text, await say("Make it cheaper"));
    await box.locator("button", { hasText: await say("Cancel") }).click();
    await box.waitFor({ state: "detached" });
    assert.equal(posts.filter((p) => p[0] === "save").length, 0);

    // Smart create, asked while Smart edit is open, takes the box to the
    // list's top and gives the row back
    await fromMenu();
    await page.locator(".rt-gsmartbtn:not(.rt-gsmartedit)").click();
    await box.locator(".rt-gsmart-text").waitFor();
    assert.deepEqual(await slots(page), ["box:*smart", "first", "mine", "last"]);
    await box.locator(".rt-gsmart-text").press("Escape");
    await box.waitFor({ state: "detached" });

    // Edit: the group's own editor, with the change in it and unsaved
    await fromMenu();
    await more.fill("add one that sees images");
    await more.press("Enter");
    await box.locator(".rt-gsmart-ok").waitFor();
    await box.locator("button", { hasText: await say("Edit") }).click();
    const ed = page.locator('.rt-gedit[data-gslot="mine"]');
    await ed.waitFor();
    assert.equal(await box.count(), 0);
    assert.ok((await ed.textContent()).includes("Eye"), "the change is in the editor");
    assert.equal(await page.evaluate(() => document.querySelector("#view-groups") && true), true);
    // a stray click on its heading keeps the change
    await ed.locator(".ehead b").click();
    assert.equal(await ed.count(), 1, "the heading folded the change away");
    assert.equal(posts.filter((p) => p[0] === "save").length, 0);
    assert.deepEqual(errors, []);
  });
}
