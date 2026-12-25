// NG_shiyu on X: a shared group whose models come from the sharer's own
// provider ("custom/*") matched nothing on their other computer. The
// preview says of such a pattern which provider here it is taken from and
// how many models that has; one with no clear answer says it matches
// nothing. Either opens a menu of the providers that could be it, and the
// pattern as written, and what is picked goes with the import. The gallery
// says the same of a group's patterns. In both engines, narrow and wide.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = ["office/x", "office/y", "spare/x"].map((id) => ({ id, name: id.split("/")[1], providerName: id[0].toUpperCase() + id.slice(1, id.indexOf("/")), icon: "generic" }));
const LINK = "https://usemagpie.ai/g/g9";
const CARD = { id: "g9", url: LINK, title: "Everything", author: "ann", version: 1, members: [], match: ["custom/*", "free:custom/*", "*/x"], models: ["custom/x", "custom/z"], unnamed: 2, routing: "order", rules: 0, uses: 3, likes: 2, public: true, here: 1, of: 2 };
const HAS = { office: 2, spare: 1 };

// plan is the preview as the server answers it: custom/* taken from
// office, unless use says otherwise, free:custom/* from none, and */x,
// which names no provider, as it is
function plan(use = {}) {
  const pattern = (shared, first) => {
    const here = use[shared] ?? first;
    return { shared, here, gone: true, models: HAS[here.replace(/^free:|\/\*$/g, "")] || 0,
      picks: Object.keys(HAS).map((id) => ({ pattern: shared.replace("custom", id), provider: id, name: id[0].toUpperCase() + id.slice(1), models: HAS[id] })) };
  };
  return { name: "Everything", routing: "order", members: [], match: [], patterns: [pattern("custom/*", "office/*"), pattern("free:custom/*", "free:custom/*"), { shared: "*/x", here: "*/x", models: 2 }], rules: 0, dropped: 0,
    models: [{ shared: "custom/x", served: true }, { shared: "custom/z" }], unnamed: 2, serves: 1, of: 2 };
}

async function open(t, engine, lang, width, at = "") {
  const errors = [], posts = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(async () => {
    if (errors.length) t.diagnostic("page errors: " + errors.join(" | "));
    await browser.close();
  });
  const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce", deviceScaleFactor: 2 })).newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop completed with undelivered notifications/.test(e.message)) errors.push(e.stack || e.message); });
  const groups = { models, pools: [], deciders: [], found: true, links: {}, from: {}, groups: [
    { id: "one", name: "One", members: ["office/x"], ready: true, memberInfo: [{ id: "office/x", ready: true }] },
    { id: "auto-x", name: "x", members: ["office/x", "spare/x"], auto: true, ready: true, memberInfo: [] }] };
  await page.route("**/*", async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const b = () => JSON.parse(r.request().postData() || "{}");
    if (url.hostname !== "magpie.test") return r.abort();
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") return url.searchParams.get("wait") ? new Promise(() => {}) : json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/groups/community") return json({ groups: [CARD], more: false });
    if (url.pathname === "/api/groups/updates") return json({ updates: {} });
    if (url.pathname === "/api/groups/preview") {
      posts.push(["preview", b().use || {}]);
      return json({ text: b().text || "", source: { ...CARD }, plan: plan(b().use), into: "", shared: { magpie: "routing-group", version: 1, group: { name: "Everything", match: CARD.match } } });
    }
    if (url.pathname === "/api/groups/import") {
      posts.push(["import", b().use || {}]);
      return json({ ...groups, imported: { id: "everything", name: "Everything", missing: [], instead: ["custom/* → spare/*"], rules: 0 } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  });
  await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
  await page.goto("http://magpie.test/?view=groups" + at);
  await page.locator(".rt-groups > .rt-group").nth(1).waitFor();
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  const snap = async (what, sel) => {
    if (!process.env.ARTIFACT_DIR) return;
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    await page.locator(sel).first().screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${what}-${width}.png`), animations: "disabled" });
  };
  // inside: nothing of loc is past the window or cut off by its row
  const inside = async (loc, what) => {
    const off = await loc.evaluateAll((all) => all.flatMap((row) => [row, ...row.children].filter((e) => { const r = e.getBoundingClientRect(); return r.width && (r.left < 0 || r.right > innerWidth + 0.5); }).map((e) => e.className + ":" + e.textContent)));
    assert.deepEqual(off, [], what + " runs off the window");
  };
  return { page, errors, posts, say, snap, inside };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width] of [["zh", 980], ["zh", 420], ["en", 980], ["en", 420], ["ja", 420], ["zh-TW", 420], ["de", 420], ["ko", 420]]) {
    test(`${engine} ${lang} ${width}: a shared pattern says the provider it is taken from`, async (t) => {
      const { page, errors, posts, say, snap, inside } = await open(t, engine, lang, width);
      await page.locator(".rt-gimportbtn").click();
      await page.locator(".rt-gimport-text").fill(LINK);
      await page.locator(".rt-gimport-go").click();
      const row = (shared) => page.locator(`.rt-gimp-m[data-shared="${shared}"]`);
      const said = (shared) => row(shared).locator(".rt-gimp-pick").textContent();
      await row("custom/*").waitFor();
      assert.equal(await row("*/x").locator(".rt-gimp-pick").count(), 0, "a pattern of any provider asks for one");
      assert.equal(await row("*/x").locator(".to").textContent(), await say("{n} models", { n: 2 }));
      const two = await say("{n} models", { n: 2 }), none = await say("matches nothing now"), by = await say("picked by magpie");
      assert.equal(await said("custom/*"), "office/* · " + two);
      assert.equal(await row("custom/*").locator(".note").textContent(), by);
      assert.equal(await said("free:custom/*"), none);
      assert.equal(await row("free:custom/*").locator(".note").count(), 0, "one magpie didn't pick is said to be");
      assert(!(await page.locator(".rt-gimport-go").isDisabled()), "a group of patterns alone can't be imported");
      await inside(page.locator(".rt-gimp-m"), "a row");
      await snap("pattern", ".rt-gimport");
      // what the patterns matched for who shared it: the market's count,
      // opening to which are here
      const count = page.locator(".rt-gimp-count"), listed = page.locator(".rt-gimport .rt-gal-models");
      assert.equal((await count.textContent()).trim(), await say("{here} of {n} models in your magpie", { here: 1, n: 2 }));
      assert(await listed.isHidden(), "the models are listed unasked");
      await count.click();
      assert.deepEqual(await listed.locator(".from").allInnerTexts(), ["custom/x", "custom/z"]);
      assert.deepEqual(await listed.locator(".rt-gimp-m").evaluateAll((all) => all.map((r) => r.classList.contains("out"))), [false, true]);
      assert.deepEqual(await listed.locator(".to").allInnerTexts(), [await say("Not in your magpie")]);
      assert.equal(await listed.locator(".rt-gimport-note").innerText(), await say("{n} more not named", { n: 2 }));
      await inside(listed.locator(".rt-gimp-m"), "a model's row");
      await snap("pattern-models", ".rt-gimport");
      await count.click();

      const pick = async (shared, name) => {
        await row(shared).locator(".rt-gimp-pick").click();
        const menu = page.locator("#pop");
        await menu.waitFor();
        await inside(menu, "the menu");
        if (name === "Spare") await snap("pattern-menu", "body");
        await menu.locator("#list li").filter({ hasText: name }).first().click();
        await menu.waitFor({ state: "hidden" });
      };
      posts.length = 0;
      await pick("custom/*", "Spare");
      await page.waitForFunction((w) => document.querySelector('.rt-gimp-m[data-shared="custom/*"] .rt-gimp-pick')?.textContent === w, "spare/* · " + await say("1 model"));
      assert.equal(await row("custom/*").locator(".note").count(), 0, "the user's pick is said to be magpie's");
      await pick("custom/*", "custom/*");
      await page.waitForFunction((w) => document.querySelector('.rt-gimp-m[data-shared="custom/*"] .rt-gimp-pick')?.textContent === w, none);
      await pick("custom/*", "Spare");
      await page.waitForFunction((w) => document.querySelector('.rt-gimp-m[data-shared="custom/*"] .rt-gimp-pick')?.textContent.startsWith(w), "spare/*");
      assert.deepEqual(posts.splice(0), ["spare/*", "custom/*", "spare/*"].map((to) => ["preview", { "custom/*": to }]));
      await page.locator(".rt-gimport-go").click();
      await page.locator(".rt-gimport-done").waitFor();
      assert.deepEqual(posts.splice(0), [["import", { "custom/*": "spare/*" }]]);
      assert.deepEqual(errors, []);
    });
  }

  for (const [lang, width] of [["zh", 980], ["zh", 420], ["en", 980], ["en", 420]]) {
    test(`${engine} ${lang} ${width}: the gallery says a pattern's provider here`, async (t) => {
      const { page, errors, say, snap, inside } = await open(t, engine, lang, width);
      await page.locator(".rt-togallery").first().click();
      await page.locator("#view-gallery .rt-gal-card").first().click();
      const list = page.locator("#view-gallery .rt-gal-models .rt-gimp-m");
      await list.filter({ hasText: "office/*" }).waitFor({ state: "attached" });
      // folded under how it plays
      await page.locator("#view-gallery button.rt-gal-sub").click();
      await list.filter({ hasText: "office/*" }).waitFor();
      assert.deepEqual(await page.locator("#view-gallery .rt-gal-sub").evaluateAll((all) => all.map((e) => e.textContent.trim())), [await say("Models"), await say("Patterns")]);
      assert.deepEqual(await list.locator(".from").allTextContents(), ["custom/x", "custom/z", "custom/*", "free:custom/*", "*/x"]);
      const two = await say("{n} models", { n: 2 });
      assert.deepEqual(await list.locator(".to").allTextContents(), [await say("Not in your magpie"), "office/* · " + two, await say("matches nothing now"), two]);
      assert.deepEqual(await list.locator(".note").allTextContents(), [await say("picked by magpie")]);
      // what isn't here has no green dot; the count is of the models
      assert.deepEqual(await list.evaluateAll((all) => all.map((r) => r.classList.contains("out"))), [false, true, false, true, false]);
      const facts = page.locator("#view-gallery .rt-gal-facts .here").first();
      assert.equal((await facts.textContent()).trim(), await say("{here} of {n} models in your magpie", { here: 1, n: 2 }));
      await inside(list, "a row");
      await snap("pattern-gallery", "#view-gallery .rt-gal");
      assert.deepEqual(errors, []);
    });
  }
}
