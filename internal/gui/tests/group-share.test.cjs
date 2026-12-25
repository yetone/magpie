// Run with Node's test runner and Playwright on the module path; see README.md.
// Sharing a routing group (laincatx and earayu on X). A group's menu has
// Share…, a sheet that publishes it at a usemagpie.ai link (groups/publish)
// with a title, words and an author, copies the link, then shows it with
// Stop sharing; its Advanced shows what goes out (groups/public) and
// copies the group as text (groups/share). A group magpie found can't be
// shared. Import opens a box: a link or text is previewed first
// (groups/preview), each member as it would be here, sent to another
// provider's same model or left out from its menu, and Import adds what
// the preview showed (groups/import, with the picks). The groups others
// shared (groups/community) are a page of their own, the gallery, opened
// beside Import on the groups page, under its tab: ♥ likes a card,
// a card opens its group with each model as it would be here, Import takes
// it to the groups page's preview, whose Back goes back to the gallery. A
// group taken down is said in the reader's language (the server's said
// key). A group imported from a link whose author shared a
// newer version has a line under it (Not now: groups/passover).
// magpie://group opens the window at ?shared=<id>, the group's preview.
// No click moves the page. At 420px, in every language, Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const linkOut = require("./linkglyph.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = [
  { id: "a/m", name: "m", providerName: "A", icon: "generic" },
  { id: "a/x", name: "x", providerName: "A", icon: "generic" },
  { id: "b/x", name: "x", providerName: "B", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
const group = (id, name, members, more = {}) => ({ id, name, members, ready: true, memberInfo: info(members), ...more });
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const KEYS = ["Share…", "Shared…", "Share {name}", "{name} is shared", "Title", "Description", "By", "Gallery", "Anonymous",
  "What it is for, and how it routes", "List it on usemagpie.ai/groups", "Link", "Advanced", "Copy as text",
  "What goes to usemagpie.ai: no key or account, and a provider you added yourself is named custom.",
  "{name} as text to paste into another magpie: its models, routing and rules, no key",
  "{name} copied: paste it into Import on another magpie's Routing page", "{name} is shared: its link is copied",
  "{name} updated at {url}", "Stop sharing", "{name} is no longer shared", "Update",
  "Its link stops opening and it leaves the gallery; groups others imported from it stay theirs",
  "A link anyone can import {name} from: its models, routing and rules, never a key",
  "Import", "Add a routing group someone shared from their magpie", "Paste a usemagpie.ai/g/… link, or a group copied as text",
  "A routing group someone shared: its models, routing and rules come with it, never a key", "Preview", "Back", "Cancel",
  "This is not a routing group shared from magpie: paste its link, or the text from Copy as text",
  "by {name}", "Its page", "Left out", "Leave out", "Not in your magpie", "1 model left out: not in your magpie",
  "{n} models left out: not in your magpie", "1 rule left out with them", "Added {name}", "Done", "Replaced {name}",
  "Not in your magpie, left out: {models}", "The same model from your own provider: {models}", "Sent to another of your models: {models}",
  "Group gallery", "Search shared groups", "Most used", "Newest", "Like", "{here} of {n} models in your magpie",
  "The models its patterns match are listed.", "The models its patterns match are listed; {n} more only as a number.", "{n} more not named", "1 more not named",
  "used by 1", "used by {n}", "Yours", "Imported", "No shared group matches", "No group is shared yet",
  "This group is no longer shared: its author stopped sharing it, or it was taken down", "Sharing isn't available in this magpie",
  "Couldn't reach usemagpie.ai: {error}", "None of its models is in your magpie: add a provider that serves one first",
  "Its author shared a newer version", "Take a look", "Not now", "Found by magpie: change it first to make it yours"];
const SHARED = '{"magpie":"routing-group","version":1,"group":{"name":"One","members":["a/x","a/m"]}}';
// a share's management token, as groups/token answers it: no one's
const TOKEN = "mgs_abcdefghijkl_" + "page-canary-".repeat(4).slice(0, 43);
const CARD = { id: "g9", url: "https://usemagpie.ai/g/g9", title: "Cheap first", description: "deepseek, then x", author: "ann", version: 1, members: ["deepseek/deepseek-v4", "a/x"], routing: "order", rules: 2, uses: 3, likes: 2, here: 1, of: 2, updated: Date.now() - 2 * 86400e3 };
// a card with less to say beside it: its foot level with CARD's all the same
const BARE = { id: "g8", url: "https://usemagpie.ai/g/g8", title: "Bare", version: 1, members: ["a/x"], likes: 0, here: 1, of: 1 };

// plan is the preview of a shared group here: a/x is here, with b/x the
// same model; custom/y isn't; a pick in use goes with it
function plan(use) {
  const m = [{ shared: "a/x", here: "a/x", served: true, same: ["b/x"] }, { shared: "custom/y", here: "" }];
  if (use && "a/x" in use) m[0].here = use["a/x"];
  return { name: "One", routing: "order", members: m, rules: 1, dropped: 1, empty: !m[0].here, serves: 1, of: 2 };
}

function serve(lang, posts, start = {}) {
  let list = [
    group("one", "One", ["a/x", "a/m"], { routing: "order" }),
    group("two", "Two", ["a/m"]),
    group("auto-x", "x", ["a/x", "b/x"], { auto: true }),
  ];
  for (const g of list) if (start.notes?.[g.id]) g.note = start.notes[g.id];
  let links = start.links || {};
  // what another computer did to the share (groups/status), and what
  // stands in the way here: a test sets them
  const look = posts.look = { status: {}, updates: start.updates || { two: { id: "g7", version: 2, title: "Two" } } };
  let from = { two: { id: "g7", version: 1, title: "Two", at: "2026-11-20T00:00:00Z" } };
  const groups = () => ({ models, pools: [], deciders: [], found: true, groups: list, links, from });
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
    // the editor's dry plan of where requests would go: a read, not a save
    if (url.pathname === "/api/groups/plan") return json({});
    const act = url.pathname.startsWith("/api/groups/") && url.pathname.slice(12);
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
    if (url.pathname === "/api/copy" && look.nocopy) return json({ error: "no clipboard" }, 500);
    if (url.pathname === "/api/copy") { posts.push(["copy", body().text]); return json({}); }
    if (url.pathname === "/api/open") { posts.push(["open", body().url]); return json({}); }
    if (act) {
      const b = body();
      // what the page reads on its own (the gallery, updates, a card's
      // savings, what the groups saved over them) isn't a step taken
      if (act !== "community" && act !== "updates" && act !== "savings" && act !== "saved" && act !== "status") posts.push([act, b]);
      switch (act) {
        case "share": return json({ ...groups(), shared: SHARED });
        case "public": return json({ shared: { magpie: "routing-group", version: 1, group: { name: "One", members: ["custom/x", "deepseek/deepseek-v4"], match: ["custom/glm-*"] }, models: ["custom/glm-5.2"], unnamed: 3 } });
        case "token": return json({ token: TOKEN });
        case "status": {
          if (!look.status.gone) return json({ status: look.status });
          const { [b.id]: _, ...rest } = links;
          links = rest;
          return json({ status: look.status, groups: groups() });
        }
        case "manage": {
          if (b.into) links = { ...links, [b.into]: { id: "abc", url: "https://usemagpie.ai/g/abc", version: 1, title: "Cheap first" } };
          else list = [...list, group("one-2", "One 2", ["b/x"])];
          return json({ ...groups(), published: { id: "abc" }, ...(b.into ? {} : { imported: { id: "one-2", name: "One 2" } }) });
        }
        case "publish": {
          if (look.status.newer && b.over !== look.status.newer) return json({ error: "newer", code: "share_newer", said: "A newer version was shared from another computer" }, 409);
          look.status = {};
          links = { ...links, [b.id]: { ...b.meta, id: "abc", url: "https://usemagpie.ai/g/abc", version: (links[b.id]?.version || 0) + 1 } };
          return json({ ...groups(), published: links[b.id] });
        }
        case "unpublish": { const { [b.id]: _, ...rest } = links; links = rest; return json(groups()); }
        case "community": return json({ groups: [CARD, BARE], more: false });
        case "like": return json({ likes: b.on ? 3 : 2 });
        case "updates": {
          posts.asked = (posts.asked || 0) + 1;
          await start.held;
          // one taken by itself as it was asked for: the groups come along
          if (look.took) { links = { ...links, one: { ...links.one, version: look.took } }; list = list.map((g) => (g.id === "one" ? { ...g, name: "One anew" } : g)); }
          return json({ updates: look.updates, ...(look.took ? { groups: groups() } : {}) });
        }
        case "auto": {
          if (look.noauto) return json({ error: "the disk is full" }, 500);
          links = { ...links, [b.id]: { ...links[b.id], auto: b.on } };
          return json(groups());
        }
        case "passover": { from = { ...from, two: { ...from.two, seen: b.version } }; return json(groups()); }
        case "preview": case "import": {
          if (act === "preview" && String(b.text).startsWith("mgs_")) return json({ text: "", manage: true, source: { ...CARD, id: "abc" }, plan: plan(b.use), into: "two" });
          // a pasted link is its group's source, as the server reads it
          const source = b.source || String(b.text || "").match(/usemagpie\.ai\/g\/(\w+)/)?.[1];
          if (source === "gone") return json({ error: "gone", code: "group_gone", said: "This group is no longer shared: its author stopped sharing it, or it was taken down" }, 404);
          if (!source && !String(b.text).includes("routing-group")) return json({ error: "not shared", code: "share", share: "not_shared", format: "0", models: "" }, 400);
          const src = source ? { ...CARD, id: source, url: "https://usemagpie.ai/g/" + source } : null;
          if (act === "preview") return json({ text: b.text || "", source: src, plan: plan(b.use), into: b.into || "" });
          list = [...list, group("one-2", "One 2", ["b/x"])];
          return json({ ...groups(), imported: { id: "one-2", name: "One 2", missing: ["custom/y"], instead: [], rules: 1 } });
        }
      }
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, at, width = 420, start) {
  const errors = [], posts = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1800 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    // a step that timed out says what the page threw on the way
    if (errors.length) t.diagnostic("page errors: " + errors.join(" | "));
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${t.name.replace(/\W+/g, "-")}.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  // WebKit reports a ResizeObserver round left to the next frame as a
  // page error; see group-duplicate.test.cjs
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.stack || e.message); });
  await page.route("**/*", serve(lang, posts, start));
  // a web link opens in the browser (api's open): kept here, never fetched
  await page.addInitScript(() => { window.open = (u) => { window.opened = u; return null; }; });
  // the found groups shown, not folded below the user's (group-pin-found.test.cjs)
  await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
  await page.goto("http://magpie.test/?view=groups" + (at || ""));
  await page.locator(".rt-groups > .rt-group").nth(1).waitFor();
  // the page settles its own scroll as it loads
  await page.waitForTimeout(500);
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  const status = async (k, v) => {
    const m = await say(k, v);
    await page.waitForFunction((m) => document.querySelector("#status").textContent.includes(m), m);
  };
  const scrolled = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e.id || e.className, e.scrollTop]).join(";") + "|" + scrollX);
  // snap: a step as it looks, kept with ARTIFACT_DIR
  // (an element's shot scrolls it into view: every scroll is put back)
  const snap = async (what, sel) => {
    if (!process.env.ARTIFACT_DIR) return;
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    const file = path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${what}.png`);
    if (!sel) return void (await page.screenshot({ path: file }));
    const was = await page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => [e, e.scrollTop]).map(([e, y], i) => (e.dataset.snapAt = i, [i, y])));
    await page.locator(sel).first().screenshot({ path: file, animations: "disabled" });
    await page.evaluate((was) => {
      for (const e of document.querySelectorAll("*")) if (e.scrollTop && e.dataset.snapAt === undefined) e.scrollTop = 0;
      for (const [i, y] of was) { const e = document.querySelector(`[data-snap-at="${i}"]`); e.scrollTop = y; delete e.dataset.snapAt; }
    }, was);
  };
  return { page, errors, posts, say, status, scrolled, snap };
}

async function within(loc, what, width = 420) {
  const b = await loc.boundingBox();
  assert(b && b.x >= 0 && b.x + b.width <= width, `${what} off the window: ${JSON.stringify(b)}`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: a group is shared at a link, then no longer`, async (t) => {
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang);
      const before = await scrolled();
      const menu = page.locator(".row-menu");

      // a group magpie found isn't the user's to share
      await page.locator(".rt-group[data-id=auto-x] .main").click({ button: "right" });
      await menu.waitFor();
      // off, saying why under its name
      const off = menu.locator("[role=menuitem].has-why", { hasText: await say("Share…") });
      assert(await off.isDisabled(), "a found group can be shared");
      assert.equal(await off.locator(".rm-why").textContent(), await say("Found by magpie: change it first to make it yours"));
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });

      await page.locator(".rt-group[data-id=one] .main").click({ button: "right" });
      await menu.waitFor();
      await within(menu, "menu");
      const item = menu.getByRole("menuitem", { name: await say("Share…"), exact: true });
      // it opens a sheet here, not a page: not drawn as a link out
      const drawn = await item.locator("svg path").first().getAttribute("d");
      assert.equal(linkOut(drawn), false, `Share is drawn as a link out: ${drawn}`);
      await item.click();
      const sheet = page.locator("#modal .rt-gshare");
      await sheet.waitFor();
      await within(sheet, "share sheet");
      assert.equal(await sheet.locator(".ehead b").textContent(), await say("Share {name}", { name: "One" }));
      const inputs = sheet.locator("input:not([type=checkbox])");
      assert.equal(await inputs.first().inputValue(), "One", "the title starts as the group's name");
      assert.equal(await sheet.locator(".rt-gshare-stop").count(), 0, "Stop sharing on a group not shared");
      await sheet.locator("textarea").fill("x first, then m");
      await inputs.nth(1).fill("yetone");
      await snap("sheet");

      // Advanced: what goes out, and the group as text
      await sheet.locator("details.advanced summary").click();
      await page.waitForFunction(() => document.querySelector(".rt-gshare-json")?.textContent.includes("custom/x"));
      // the models its patterns match, and how many go only as a number
      const goes = JSON.parse(await sheet.locator(".rt-gshare-json").textContent());
      assert.deepEqual([goes.models, goes.unnamed], [["custom/glm-5.2"], 3]);
      const told = await sheet.locator("details.advanced .hint").first().textContent();
      const listed = await say("The models its patterns match are listed; {n} more only as a number.", { n: 3 });
      assert(told.endsWith(listed), told);
      assert.match(told.slice(0, -listed.length), /[^ ] $|。$/, "how the two sentences meet");
      await sheet.locator("details.advanced button.text").click();
      await status("{name} copied: paste it into Import on another magpie's Routing page", { name: "One" });
      assert.deepEqual(posts.splice(0), [["public", { id: "one" }], ["share", { id: "one" }], ["copy", SHARED]]);

      await sheet.locator(".rt-gshare-go").click();
      await status("{name} is shared: its link is copied", { name: "One" });
      assert.deepEqual(posts.splice(0), [
        ["publish", { id: "one", meta: { title: "One", description: "x first, then m", author: "yetone", public: true } }],
        ["copy", "https://usemagpie.ai/g/abc"],
      ]);
      // the sheet again, as shared: its link and Stop sharing
      await page.waitForFunction((h) => document.querySelector("#modal .rt-gshare .ehead b")?.textContent === h, await say("{name} is shared", { name: "One" }));
      assert.equal(await sheet.locator(".rt-gshare-link code").textContent(), "https://usemagpie.ai/g/abc");
      await snap("sheet-shared");
      assert.equal(await sheet.locator("textarea").inputValue(), "x first, then m");
      await sheet.locator(".rt-gshare-stop").click();
      await status("{name} is no longer shared", { name: "One" });
      assert.deepEqual(posts.splice(0), [["unpublish", { id: "one" }]]);
      await page.waitForFunction(() => !document.querySelector("#modal .rt-gshare"));

      assert.equal(await scrolled(), before, "a click moved the page");
      if (lang !== "en") {
        const missing = await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l][k]), [lang, KEYS]);
        assert.deepEqual(missing, [], `every string has its ${lang}`);
      }
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a shared group is previewed, picked and imported`, async (t) => {
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang);
      const before = await scrolled();
      await page.locator(".rt-gimportbtn").click();
      const text = page.locator(".rt-gimport-text");
      await text.waitFor();
      await within(page.locator(".rt-gimport"), "import box");
      assert.equal(await page.locator(".rt-gimport .rt-gal-card").count(), 0, "the gallery is a page of its own, not in the box");
      await text.fill("a group, honest");
      await page.locator(".rt-gfilter").fill("o");
      await page.locator(".rt-gfilter").fill("");
      assert.equal(await text.inputValue(), "a group, honest", "the redraw lost the text");
      await page.locator(".rt-gimport-go").click();
      await status("This is not a routing group shared from magpie: paste its link, or the text from Copy as text");
      assert.equal(await text.count(), 1, "a refused text closed the box");
      posts.length = 0;

      await text.fill("```\n" + SHARED + "\n```");
      await page.locator(".rt-gimport-go").click();
      const rows = page.locator(".rt-gimp-m");
      await rows.nth(1).waitFor();
      assert.deepEqual(posts.splice(0), [["preview", { use: {}, text: "```\n" + SHARED + "\n```" }]]);
      assert.equal(await rows.nth(1).locator(".rt-gimp-pick").textContent(), await say("Not in your magpie"));
      await snap("preview", ".rt-gimport");
      const notes = await page.locator(".rt-gimport .rt-gimport-note").allTextContents();
      for (const w of [await say("1 rule left out with them"), await say("1 model left out: not in your magpie")]) assert(notes.includes(w), `${notes.join(" | ")} lacks ${w}`);
      // a/x to B's x, then left out: each pick is previewed again
      const pick = rows.nth(0).locator(".rt-gimp-pick");
      const menu = page.locator(".row-menu");
      await pick.click();
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: "B · x", exact: true }).click();
      await page.waitForFunction(() => document.querySelector(".rt-gimp-m .rt-gimp-pick")?.textContent.startsWith("B"));
      assert.deepEqual(posts.splice(0)[0][1].use, { "a/x": "b/x" });
      await pick.click();
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: await say("Leave out"), exact: true }).click();
      await page.waitForFunction((w) => document.querySelector(".rt-gimp-m .rt-gimp-pick")?.textContent === w, await say("Left out"));
      assert(await page.locator(".rt-gimport-go").isDisabled(), "Import with nothing of the group here");
      assert.deepEqual(posts.splice(0)[0][1].use, { "a/x": "" });
      await pick.click();
      await menu.waitFor();
      await menu.getByRole("menuitem", { name: "B · x", exact: true }).click();
      await page.waitForFunction(() => document.querySelector(".rt-gimport-go") && !document.querySelector(".rt-gimport-go").disabled);
      posts.length = 0;

      await page.locator(".rt-gimport-go").click();
      await page.locator(".rt-gimport-done").waitFor();
      assert.deepEqual(posts.splice(0), [["import", { use: { "a/x": "b/x" }, text: "```\n" + SHARED + "\n```" }]]);
      assert.equal(await page.locator(".rt-gimport-done").textContent(), await say("Added {name}", { name: "One 2" }));
      assert.equal(await page.locator(".rt-gimport-missing").textContent(), await say("Not in your magpie, left out: {models}", { models: "custom/y" }));
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Done"), exact: true }).click();
      assert.equal(await page.locator(".rt-gimport").count(), 0, "Done left the box");
      assert((await page.locator(".rt-groups > .rt-group").evaluateAll((rs) => rs.map((r) => r.dataset.id))).includes("one-2"));

      assert.equal(await scrolled(), before, "a click moved the page");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the gallery, an update and a magpie://group link`, async (t) => {
      const { page, errors, posts, say, status, snap } = await open(t, engine, lang, "&shared=g9");
      // the link's group, previewed at once, and the address no longer asks it
      const hd = page.locator(".rt-gimp-hd");
      await hd.waitFor();
      assert.equal(await hd.locator("b").textContent(), "Cheap first");
      assert.equal(await hd.locator(".note").textContent(), await say("by {name}", { name: "ann" }));
      assert(!(await page.evaluate(() => location.search)).includes("shared"), "the address still asks the shared group");
      assert.deepEqual(posts.find((p) => p[0] === "preview"), ["preview", { use: {}, source: "g9" }]);
      posts.length = 0;
      await page.locator(".rt-gimp-page").click();
      assert.equal(await page.evaluate(() => window.opened), "https://usemagpie.ai/g/g9");
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Back"), exact: true }).click();

      // the gallery, from the groups page: a card, its like, its group
      await page.locator(".rt-togallery").click();
      const gal = page.locator("#view-gallery");
      await gal.waitFor();
      const card = gal.locator(".rt-gal-card[data-id=g9]");
      await card.waitFor();
      await within(card, "card");
      await snap("gallery", "#view-gallery .rt-gal");
      const facts = await card.locator(".rt-gal-facts").textContent();
      for (const w of [await say("{here} of {n} models in your magpie", { here: 1, n: 2 }), await say("used by {n}", { n: 3 })]) assert(facts.includes(w), `${facts} lacks ${w}`);
      assert.equal(await card.locator(".by").textContent(), await say("by {name}", { name: "ann" }));
      const like = card.locator(".rt-gal-like");
      await like.click();
      await page.waitForFunction(() => document.querySelector(".rt-gal-card[data-id=g9] .rt-gal-like")?.getAttribute("aria-pressed") === "true");
      assert.equal(await like.textContent(), "3");
      assert.deepEqual(posts.splice(0), [["like", { source: "g9", on: true }]]);
      await card.click();
      const det = gal.locator(".rt-gal-detail");
      await det.locator(".rt-gal-models .rt-gimp-m .to").nth(1).waitFor();
      assert.equal(await det.locator("h2").textContent(), "Cheap first");
      assert.deepEqual(posts.splice(0), [["preview", { source: "g9", into: "", use: {} }]]);
      assert.equal(await det.locator(".rt-gimp-m .to").nth(1).textContent(), await say("Not in your magpie"));
      assert((await det.locator(".rt-gal-facts").textContent()).includes(await say("{here} of {n} models in your magpie", { here: 1, n: 2 })), "its page counts as its card");
      assert.deepEqual(await det.locator(".rt-gal-how dd").allTextContents(), [await say("In order"), await say("{n} rules", { n: 2 })]);
      await within(det, "the group");
      await snap("gallery-group", "#view-gallery .rt-gal");
      // Escape goes back to the cards, the group's card with the keyboard
      await page.keyboard.press("Escape");
      await card.waitFor();
      assert.equal(await page.evaluate(() => document.activeElement?.dataset.id), "g9");
      // Import: the groups page's preview, whose Back is the gallery again
      await card.click();
      await gal.locator(".rt-gal-import").click();
      await hd.waitFor();
      assert(await gal.isHidden(), "Import stayed on the gallery");
      assert.deepEqual(posts.filter((p) => p[0] === "preview").slice(-1), [["preview", { use: {}, source: "g9" }]]);
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Back"), exact: true }).click();
      await gal.waitFor();
      assert.equal(await page.locator(".rt-gimport").count(), 0, "Back left the box open on the groups page");
      await page.evaluate(() => show("groups"));
      await page.locator(".rt-gimportbtn").click();

      // a group taken down, said in the reader's language
      await page.locator(".rt-gimport-text").fill("https://usemagpie.ai/g/gone");
      await page.locator(".rt-gimport-go").click();
      await status("This group is no longer shared: its author stopped sharing it, or it was taken down");
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Cancel"), exact: true }).click();

      // the author shared a newer version of Two: Not now leaves it be
      const up = page.locator(".rt-group[data-id=two] .rt-gupdate");
      await up.waitFor();
      assert((await up.textContent()).includes(await say("Its author shared a newer version")));
      await snap("update", ".rt-group[data-id=two]");
      await up.locator(".rt-gupdate-later").click();
      await up.waitFor({ state: "detached" });
      assert.deepEqual(posts.filter((p) => p[0] === "passover"), [["passover", { id: "two", version: 2 }]]);
      assert.deepEqual(errors, []);
    });
  }
}

// the gallery beside the sidebar: no tab of its own but opened beside
// Import on the groups page, whose tab stays lit, with the way back at its
// toolbar's leading edge (chen on Discord: it had its own tab and a
// "Shared by others" link, two ways to the same place); the cards of a row
// level at the top and at their feet whatever each has to say, a card's
// words at one left edge (the cards' feet sat indented, 11-30)
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang}: the gallery is opened beside Import, under Routing groups, its cards in line`, async (t) => {
      const { page, errors, say, snap } = await open(t, engine, lang, "", 1200);
      assert.equal(await page.locator('#nav button[data-view="gallery"]').count(), 0, "the gallery has a tab of its own");
      const imp = page.locator(".rt-gimportbtn");
      const gal = page.locator(".rt-togallery");
      assert(await gal.isVisible(), "no way to the gallery on the groups page");
      assert(await gal.evaluate((b) => b.nextElementSibling?.classList.contains("rt-gimportbtn")), "the gallery isn't beside Import");
      assert.equal((await gal.textContent()).trim(), await say("Group gallery"));
      const [gb, ib] = [await gal.boundingBox(), await imp.boundingBox()];
      assert.equal(Math.round(gb.y + gb.height / 2), Math.round(ib.y + ib.height / 2), "the gallery and Import aren't on one line");
      await snap("groups-toolbar", "#view-groups .row-head:has(.rt-togallery)");
      await gal.click();
      const cards = page.locator("#view-gallery .rt-gal-card");
      await cards.nth(1).waitFor();
      // the groups' tab is the one lit, and the trail says where under it
      assert.deepEqual(await page.locator("#nav button[data-view].on").evaluateAll((bs) => bs.map((b) => b.dataset.view)), ["groups"]);
      await snap("gallery-wide", "#view-gallery .rt-gal");
      const box = await cards.evaluateAll((cs) => cs.map((c) => {
        const r = c.getBoundingClientRect(), f = c.querySelector(".rt-gal-facts").getBoundingClientRect(), b = c.querySelector(".hd b").getBoundingClientRect();
        return { top: r.top, bottom: r.bottom, factsBottom: f.bottom, factsLeft: f.left, titleLeft: b.left };
      }));
      assert.equal(box[0].top, box[1].top, "the two cards aren't in one row");
      assert.equal(box[0].bottom, box[1].bottom, "a row's cards differ in height");
      assert.equal(box[0].factsBottom, box[1].factsBottom, "a row's feet aren't level");
      for (const b of box) assert.equal(b.factsLeft, b.titleLeft, "a card's foot is indented from its title");
      assert.equal(await page.evaluate(() => document.querySelector("#pageTitle").textContent), await say("Group gallery"));
      // its way back leads to the groups, and so does Escape
      const up = page.locator("#view-gallery .rt-gal-up");
      assert.equal((await up.textContent()).replace(/\s+/g, " ").trim(), "‹ " + (await say("Routing groups")));
      await up.click();
      await page.locator("#view-groups").waitFor();
      assert(await page.locator("#view-gallery").isHidden());
      await gal.click();
      await cards.nth(1).waitFor();
      await page.keyboard.press("Escape");
      await page.locator("#view-gallery").waitFor({ state: "hidden" });
      assert(await page.locator("#view-groups").isVisible(), "Escape didn't go back to the groups");
      assert.deepEqual(errors, []);
    });
  }
}

// A share managed from two of the user's computers (NG_shiyu on X). Its
// sheet's Advanced copies the management token, saying what it is once it
// is copied and showing it nowhere, not when the copy fails either.
// Another computer's newer version is told of in the sheet, over Update,
// with Review and Replace with mine, and its stop makes the sheet Share
// again. In Import the token previews its share with the group here it
// goes to, or one added from it. 420 and 980 wide.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // an answer that lands while Import's box has the keyboard waits for it;
  // the press that leaves the box still does what it is for, held as long
  // as a finger does
  test(`${engine}: a press on Cancel closes Import with the groups waiting to be drawn`, async (t) => {
    let answer;
    const { page, errors } = await open(t, engine, "en", "", 980, { held: new Promise((r) => { answer = r; }) });
    const box = page.locator(".rt-gimport"), up = page.locator(".rt-gupdate");
    await page.locator(".rt-gimportbtn").click();
    await page.waitForFunction(() => document.activeElement?.matches(".rt-gimport-text"));
    const answered = page.waitForResponse(/groups\/updates/);
    answer();
    await answered;
    await page.waitForTimeout(300);
    assert.equal(await up.count(), 0, "drawn under the reader's hands");
    await box.getByRole("button", { name: "Cancel", exact: true }).click({ delay: 150 });
    await box.waitFor({ state: "detached" });
    await up.waitFor();
    assert.deepEqual(errors, []);
  });

  // NG_shiyu on X: the note is what a share is described with. The sheet
  // opens with it, says it will be public, and types nothing back into it
  for (const [lang, width] of [...LANGS.map((l) => [l, 420]), ["ko", 420], ["zh", 1280]]) {
    test(`${engine} ${lang} ${width}: a group's note opens in its share sheet`, async (t) => {
      const url = "https://usemagpie.ai/g/abc";
      const two = { id: "abc", url, version: 3, title: "Old", description: "as it was", public: true, opens: { title: "Two", description: "for the office", author: "ann", public: false } };
      const { page, errors, posts, say, status, snap } = await open(t, engine, lang, "", width, { links: { two }, updates: {}, notes: { one: "my own card", two: "for the office" } });
      const sheet = page.locator("#modal .rt-gshare"), about = sheet.locator("textarea"), hint = sheet.locator(".fld .hint");
      const share = async (id, item) => {
        await page.locator(`.rt-group[data-id=${id}] .main`).click({ button: "right" });
        await page.locator(".row-menu").getByRole("menuitem", { name: await say(item), exact: true }).click();
        await sheet.waitFor();
      };
      await share("one", "Share…");
      assert.equal(await about.inputValue(), "my own card");
      assert.equal(await hint.textContent(), await say("This is the group’s note. Once shared, anyone can read it."));
      await within(hint, "the note's hint", width);
      const pads = await sheet.locator("input:not([type=checkbox]), textarea").evaluateAll((all) => all.map((e) => getComputedStyle(e).paddingLeft));
      assert.deepEqual(pads, ["9px", "9px", "9px"], "the words sit on their field's edge");
      // the sheet in place, not on its way there
      await page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running" || a.effect.getComputedTiming().endTime === Infinity));
      // Description's name: level with its first line, or over it on a phone
      const [named, box] = [await sheet.locator("label:has(+ div > textarea)").evaluate((e) => {
        const r = document.createRange();
        r.selectNodeContents(e);
        const b = r.getBoundingClientRect();
        return { mid: (b.top + b.bottom) / 2, bottom: b.bottom, right: b.right };
      }), await about.boundingBox()];
      if (named.right <= box.x) assert(Math.abs(named.mid - box.y - 15) <= 2, `Description's name is ${named.mid - box.y}px down its field`);
      else assert(named.bottom <= box.y, "Description's name is over its words");
      await snap(`note-${width}`);
      // something else typed is no note
      await about.fill("for everyone");
      assert(await hint.isHidden(), "words typed for the share are called the note");
      await about.fill("my own card");
      assert(await hint.isVisible(), "the note typed again isn't said to be it");
      await sheet.locator(".rt-gshare-go").click();
      await status("{name} is shared: its link is copied", { name: "One" });
      const sent = posts.splice(0).filter(([act]) => act !== "copy");
      assert.deepEqual(sent, [["publish", { id: "one", meta: { title: "One", description: "my own card", author: "", public: true } }]]);
      await sheet.locator(".rt-gshare-stop").waitFor();
      assert.equal(await hint.count(), 0, "a note already shared is said to go out");
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "detached" });
      // shared before, its note written since: as the server says it opens
      await share("two", "Shared…");
      assert.deepEqual([await sheet.locator("input:not([type=checkbox])").first().inputValue(), await about.inputValue(), await hint.isVisible()], ["Two", "for the office", true]);
      if (lang !== "en") assert.notEqual(await hint.textContent(), "This is the group’s note. Once shared, anyone can read it.", "in English");
      assert.deepEqual(errors, []);
    });
  }

  for (const [lang, width] of [...LANGS.map((l) => [l, 420]), ["zh", 980]]) {
    test(`${engine} ${lang} ${width}: the management token is copied, and another computer's changes told`, async (t) => {
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang, "", width);
      const before = await scrolled(), look = posts.look;
      const sheet = page.locator("#modal .rt-gshare");
      const shareIt = async (item) => {
        await page.locator(".rt-group[data-id=one] .main").click({ button: "right" });
        await page.locator(".row-menu").getByRole("menuitem", { name: await say(item), exact: true }).click();
        await sheet.waitFor();
      };
      const shown = () => page.evaluate(() => document.body.innerText + [...document.querySelectorAll("input, textarea, [title]")].map((e) => (e.value || "") + e.title).join());
      await shareIt("Share…");
      const adv = sheet.locator("details.advanced summary");
      await adv.click();
      assert.equal(await sheet.locator(".rt-gshare-token").count(), 0, "a group not shared has a token to copy");
      await sheet.locator(".rt-gshare-go").click();
      await status("{name} is shared: its link is copied", { name: "One" });
      await sheet.locator(".rt-gshare-stop").waitFor();
      assert.equal(await sheet.locator(".rt-gshare-token").isVisible(), false, "the token's button isn't under Advanced");
      await adv.click();
      await page.waitForFunction(() => document.querySelector(".rt-gshare-json")?.textContent.includes("custom/x"));
      const says = sheet.locator(".rt-gshare-carried"), copy = sheet.locator(".rt-gshare-token");
      assert.equal(await copy.textContent(), await say("Copy management token"));
      assert(await says.isHidden(), "words about the token before it is copied");
      posts.length = 0;
      await copy.click();
      await says.waitFor();
      assert.equal(await says.textContent(), await say("Copied. Paste it into Import on another computer to manage this share there. Anyone who has it can change or take down the share."));
      assert.deepEqual(posts.splice(0), [["token", { id: "one" }], ["copy", TOKEN]]);
      await within(sheet, "share sheet", width);
      await within(says, "the copy's words", width);
      // what goes out has the sheet's whole width, not a column beside its hint
      const [wide, json] = await Promise.all([sheet.locator("details.advanced .inner"), sheet.locator(".rt-gshare-json")].map(async (l) => (await l.boundingBox()).width));
      assert(json > wide * 0.9, `the JSON is ${json}px of ${wide}px`);
      await snap(`token-${width}`);
      look.nocopy = true;
      await page.evaluate(() => { document.execCommand = () => false; });
      await copy.click();
      await status("Couldn't copy the management token");
      look.nocopy = false;
      assert(!(await shown()).includes("mgs_"), "the token is shown");

      // refused: another computer shared a newer version meanwhile
      const line = sheet.locator(".rt-gshare-newer"), go = sheet.locator(".rt-gshare-go");
      assert(await line.isHidden(), "a newer version with none shared");
      look.status = { newer: 3 };
      posts.length = 0;
      await go.click();
      await line.waitFor();
      await status("A newer version was shared from another computer");
      assert((await line.textContent()).includes(await say("A newer version was shared from another computer")));
      assert(await go.isDisabled(), "Update beside a newer version");
      await within(line, "the newer version's line", width);
      await snap(`newer-${width}`);
      await sheet.locator("textarea").fill("mine");
      await line.locator(".rt-gshare-over").click();
      await status("{name} updated at {url}", { name: "One", url: "https://usemagpie.ai/g/abc" });
      const meta = { title: "One", description: "", author: "", public: true };
      assert.deepEqual(posts.splice(0), [["publish", { id: "one", meta }], ["publish", { id: "one", meta: { ...meta, description: "mine" }, over: 3 }]]);
      await line.waitFor({ state: "hidden" });
      assert(await go.isEnabled());

      // told as the sheet opens: Review previews it over this group
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "detached" });
      look.status = { newer: 5 };
      await shareIt("Shared…");
      await line.waitFor();
      await line.locator(".rt-gshare-review").click();
      await page.locator(".rt-gimp-hd").waitFor();
      assert.deepEqual(posts.splice(0), [["preview", { use: {}, source: "abc", into: "one" }]]);
      await sheet.waitFor({ state: "detached" }); // not over the preview
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Cancel"), exact: true }).click();

      // stopped there: Share again, with what it said here
      look.status = { gone: true };
      await shareIt("Shared…");
      await page.waitForFunction((h) => document.querySelector("#modal .rt-gshare .ehead b")?.textContent === h, await say("Share {name}", { name: "One" }));
      await status("This group is no longer shared: its author stopped sharing it, or it was taken down");
      assert.equal(await sheet.locator("textarea").inputValue(), "mine");
      assert.equal(await sheet.locator(".rt-gshare-stop").count(), 0);
      assert.deepEqual(posts.splice(0), []);
      assert.equal(await scrolled(), before, "a click moved the page");
      assert.deepEqual(errors, []);
    });

    // the same is told on the group's own row, no sheet opened: a dot, the
    // words and Take a look, which previews it over this group. It has no Not
    // now, and goes once the version is replaced or the sheet finds none
    test(`${engine} ${lang} ${width}: another computer's newer version on the group's row`, async (t) => {
      const mine = { id: "abc", url: "https://usemagpie.ai/g/abc", version: 1, title: "One" };
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang, "", width, {
        links: { one: mine }, updates: { one: { id: "abc", version: 5, title: "One", own: true } },
      });
      const before = await scrolled(), look = posts.look;
      const row = page.locator(".rt-group[data-id=one]"), up = row.locator(".rt-gupdate"), sheet = page.locator("#modal .rt-gshare");
      await up.waitFor();
      assert.equal(await page.locator(".rt-gupdate").count(), 1, "a mark on a group with nothing newer");
      assert.equal((await up.locator("span").first().textContent()).trim(), await say("A newer version was shared from another computer"));
      assert.deepEqual(await up.locator("button").allTextContents(), [await say("Take a look")], "the row's buttons");
      await within(up, "the row's line", width);
      await within(up.locator("button"), "Take a look", width);
      // over nothing: under the row's own words, inside its card
      const [card, line, name] = await Promise.all([row, up, row.locator(".nm").first()].map((l) => l.boundingBox()));
      assert(line.y >= name.y + name.height && line.y + line.height <= card.y + card.height, "the line isn't under the group's name, in its card");
      assert.equal(await up.evaluate((e) => getComputedStyle(e).backgroundImage + getComputedStyle(e).borderLeftWidth), "none0px");
      await snap(`row-newer-${width}`, ".rt-group[data-id=one]");
      await snap(`row-newer-page-${width}`);
      assert.equal(posts.asked, 1, "asked again as the groups were drawn again");
      posts.length = 0;
      await up.locator("button").click();
      await page.locator(".rt-gimp-hd").waitFor();
      assert.deepEqual(posts.splice(0), [["preview", { use: {}, source: "abc", into: "one" }]]);
      await page.locator(".rt-gimport").getByRole("button", { name: await say("Cancel"), exact: true }).click();
      await up.waitFor(); // not taken: still told

      // its sheet: Replace with mine, and the row says nothing more
      const shareIt = async () => {
        await row.locator(".main").click({ button: "right" });
        await page.locator(".row-menu").getByRole("menuitem", { name: await say("Shared…"), exact: true }).click();
        await sheet.waitFor();
      };
      look.status = { newer: 5 };
      await shareIt();
      await sheet.locator(".rt-gshare-over").click();
      await status("{name} updated at {url}", { name: "One", url: mine.url });
      await up.waitFor({ state: "detached" });
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "detached" });
      // what the sheet is told, the row says at once; and takes back
      look.status = { newer: 9 };
      await shareIt();
      await sheet.locator(".rt-gshare-newer").waitFor();
      await up.waitFor();
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "detached" });
      look.status = {};
      await shareIt();
      await up.waitFor({ state: "detached" });
      await sheet.locator(".rt-gshare-stop").click();
      await sheet.waitFor({ state: "detached" });
      assert.equal(await up.count(), 0);
      assert.equal(await scrolled(), before, "a click moved the page");
      assert.deepEqual(errors, []);
    });

    // the page stays open for days: asked again once magpie's own answer
    // is an hour old, as the groups are drawn, and no sooner
    if (lang === "en") test(`${engine} ${lang}: newer versions are asked about again after an hour`, async (t) => {
      const { page, errors, posts, say } = await open(t, engine, lang, "", width, {
        links: { one: { id: "abc", url: "https://usemagpie.ai/g/abc", version: 1, title: "One" } }, updates: {},
      });
      const up = page.locator(".rt-group[data-id=one] .rt-gupdate");
      assert.equal(await up.count(), 0);
      posts.look.updates = { one: { id: "abc", version: 2, title: "One", own: true } };
      const later = (min) => page.evaluate((ms) => { const at = Date.now() + ms; Date.now = () => at; }, min * 60e3);
      // Import opened and put away draws the groups again
      const redraw = async () => {
        await page.locator(".rt-gimportbtn").click();
        await page.locator(".rt-gimport").getByRole("button", { name: await say("Cancel"), exact: true }).click();
        await page.locator(".rt-gimport").waitFor({ state: "detached" });
        await page.waitForTimeout(200);
      };
      await later(50);
      await redraw();
      assert.equal(posts.asked, 1, "asked again within the hour");
      await later(20);
      await redraw();
      await up.waitFor();
      assert.equal(posts.asked, 2);
      // taken by itself as it was asked for: the row is the group it is now
      posts.look.updates = {};
      posts.look.took = 2;
      await later(61);
      await redraw();
      await page.locator(".rt-group[data-id=one]", { hasText: "One anew" }).waitFor();
      await up.waitFor({ state: "detached" });
      assert.equal(posts.asked, 3);
      assert.deepEqual(errors, []);
    });

    // the same person's: newer versions from another computer taken with
    // nobody asked, once ticked under Advanced of the share's sheet
    test(`${engine} ${lang} ${width}: a shared group takes newer versions once ticked`, async (t) => {
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang, "", width);
      const before = await scrolled(), look = posts.look;
      const sheet = page.locator("#modal .rt-gshare"), tick = sheet.locator(".rt-gshare-auto"), box = tick.locator("input");
      const adv = sheet.locator("details.advanced summary");
      const shareIt = async (item) => {
        await page.locator(".rt-group[data-id=one] .main").click({ button: "right" });
        await page.locator(".row-menu").getByRole("menuitem", { name: await say(item), exact: true }).click();
        await sheet.waitFor();
      };
      await shareIt("Share…");
      await adv.click();
      assert.equal(await tick.count(), 0, "a group not shared yet");
      await sheet.locator(".rt-gshare-go").click();
      await sheet.locator(".rt-gshare-stop").waitFor();
      assert.equal(await tick.isVisible(), false, "it isn't under Advanced");
      await adv.click();
      await tick.waitFor();
      assert.equal(await box.isChecked(), false, "on with nobody asking for it");
      assert.equal((await tick.innerText()).trim(), await say("Update the group on this computer automatically"));
      assert.equal(await tick.getAttribute("title"), await say("When another of your computers shares a newer version. If you changed the group here too, yours stays and you look first."));
      if (lang !== "en") assert.notEqual((await tick.innerText()).trim(), "Update the group on this computer automatically", `said in ${lang}`);
      await within(sheet, "share sheet", width);
      await within(tick, "the tick", width);
      await snap(`auto-${width}`);
      // not saved: as it was, and why. What goes out is read on the side
      const asked = () => posts.splice(0).filter(([act]) => act === "auto");
      look.noauto = true;
      await tick.click();
      await status("the disk is full");
      assert.equal(await box.isChecked(), false, "ticked with nothing saved");
      look.noauto = false;
      await tick.click();
      await page.waitForFunction(() => { const b = document.querySelector(".rt-gshare-auto input"); return b.checked && !b.disabled; });
      assert.deepEqual(asked(), [["auto", { id: "one", on: true }], ["auto", { id: "one", on: true }]]);
      await page.keyboard.press("Escape");
      await sheet.waitFor({ state: "detached" });
      await shareIt("Shared…");
      await adv.click();
      await tick.waitFor();
      assert(await box.isChecked(), "forgotten once the sheet closed");
      await tick.click();
      await page.waitForFunction(() => { const b = document.querySelector(".rt-gshare-auto input"); return !b.checked && !b.disabled; });
      assert.deepEqual(asked(), [["auto", { id: "one", on: false }]]);
      assert.equal(await scrolled(), before, "a click moved the page");
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}: a management token pasted into Import`, async (t) => {
      const { page, errors, posts, say, status, scrolled, snap } = await open(t, engine, lang, "", width);
      const before = await scrolled();
      const box = page.locator(".rt-gimport"), pick = box.locator(".rt-gimp-into .rt-gimp-pick"), menu = page.locator(".row-menu"), go = box.locator(".rt-gimport-go");
      const paste = async () => {
        await page.locator(".rt-gimportbtn").click();
        await page.locator(".rt-gimport-text").fill(TOKEN);
        await go.click();
        await pick.waitFor();
      };
      await paste();
      assert.deepEqual(posts.splice(0), [["preview", { use: {}, text: TOKEN }]]);
      // the group it came from first: that stays as it is, so no models
      assert.equal(await pick.textContent(), "Two");
      assert.equal((await box.locator(".rt-gimp-into .note").textContent()).trim(), await say("Routing group"));
      assert.equal(await box.locator(".rt-gimp-list").count(), 0, "models planned for a group that stays as it is");
      assert.equal(await go.textContent(), await say("Manage here"));
      await within(box, "import box", width);
      await snap(`manage-${width}`, ".rt-gimport");
      await pick.click();
      await menu.waitFor();
      assert.deepEqual(await menu.locator(".rm-name").allTextContents(), ["One", "Two", await say("Add it from the share")], "only the user's own groups");
      await within(menu, "the groups", width);
      await snap(`manage-menu-${width}`);
      await menu.getByRole("menuitem", { name: await say("Add it from the share"), exact: true }).click();
      // added: each model as it would be here, a pick kept with it
      await box.locator(".rt-gimp-list .rt-gimp-pick").first().click();
      await menu.getByRole("menuitem", { name: "B · x", exact: true }).click();
      await page.waitForFunction(() => document.querySelector(".rt-gimp-list .rt-gimp-pick")?.textContent.startsWith("B"));
      assert.equal(await pick.textContent(), await say("Add it from the share"));
      await snap(`manage-add-${width}`, ".rt-gimport");
      assert.deepEqual(posts.splice(0), [["preview", { use: { "a/x": "b/x" }, text: TOKEN }]]);
      await go.click();
      await status("{name} is shared", { name: "One 2" });
      assert.deepEqual(posts.splice(0), [["manage", { text: TOKEN, into: "", use: { "a/x": "b/x" } }]]);
      assert.equal(await box.locator(".rt-gimport-done").textContent(), await say("Added {name}", { name: "One 2" }));
      await box.getByRole("button", { name: await say("Done"), exact: true }).click();

      // with a group here: it is shared, and the box is done
      await paste();
      assert.equal(await page.evaluate(() => document.querySelector(".rt-gimport-text")?.value || ""), "", "the token stays in the box");
      posts.length = 0;
      await go.click();
      await status("{name} is shared", { name: "Two" });
      assert.deepEqual(posts.splice(0), [["manage", { text: TOKEN, into: "two", use: {} }]]);
      assert.equal(await box.count(), 0);
      // one shared at a link already takes no other share
      await paste();
      await pick.click();
      await menu.waitFor();
      assert(!(await menu.locator(".rm-name").allTextContents()).includes("Two"), "a shared group is offered");
      await page.keyboard.press("Escape");
      assert.equal(await scrolled(), before, "a click moved the page");
      if (lang !== "en") {
        const words = ["Copy management token", "Couldn't copy the management token", "Replace with mine", "Routing group", "Add it from the share", "Manage here", "A newer version was shared from another computer"];
        assert.deepEqual(await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l][k]), [lang, words]), [], `every string has its ${lang}`);
      }
      assert.deepEqual(errors, []);
    });
  }
}
