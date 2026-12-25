// NG_shiyu on X, two computers: a shared group of "plan/*" and "team/*",
// where the second computer has no team provider. A look at its newer
// version listed one pattern that matched nothing and none of what was new;
// nothing was said after the import; and a rule's model that isn't there
// read as any other. The look says what changes in the group, a part a row,
// with what isn't here marked; the import says which pattern matches
// nothing and leads to a provider or the editor; and such a model in a rule
// is a dashed place that opens the menu of models. In every language,
// narrow and wide, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const models = ["plan/a", "plan/b", "plan/c"].map((id) => ({ id, name: id.split("/")[1].toUpperCase(), providerName: "Plan", icon: "generic" }));
const LINK = "https://usemagpie.ai/g/g9";
const CARD = { id: "g9", url: LINK, title: "Everyday", author: "ann", version: 2, members: [], match: ["plan/*", "team/*"], routing: "order", rules: 2, uses: 3, likes: 2, public: true, here: 1, of: 2 };
const RULES = [{ use: "team/q", tokens: 1000 }, { use: "plan/a", tokens: 9000 }];
const was = { id: "everyday", name: "Everyday", members: ["plan/a"], match: ["plan/*", "team/*"], routing: "order", rules: RULES };
const to = { ...was, name: "Every day", members: ["plan/a", "plan/c"], rules: [RULES[0], { use: "plan/c", tokens: 9000 }] };
const team = { shared: "team/*", here: "team/*", gone: true, models: 0, picks: [{ pattern: "plan/*", provider: "plan", name: "Plan", models: 3 }] };
const plans = {
  // the newer version, looked at
  look: { name: to.name, routing: "order", replaces: "everyday", was, to, rules: 2, dropped: 0,
    members: [{ shared: "plan/a", here: "plan/a", served: true }, { shared: "plan/c", here: "plan/c", served: true }, { shared: "team/z", here: "" }],
    patterns: [{ shared: "plan/*", here: "plan/*", models: 3 }, team] },
  same: { name: was.name, routing: "order", replaces: "everyday", was, to: was, rules: 2, dropped: 0, members: [{ shared: "plan/a", here: "plan/a", served: true }], patterns: [{ shared: "plan/*", here: "plan/*", models: 3 }] },
  // models put in another order: the history doesn't tell it
  order: { name: was.name, routing: "order", replaces: "everyday", was: { ...was, placed: ["plan/a", "plan/b"] }, to: { ...was, placed: ["plan/b", "plan/a"] }, rules: 2, dropped: 0, members: [{ shared: "plan/a", here: "plan/a", served: true }], patterns: [{ shared: "plan/*", here: "plan/*", models: 3 }] },
  pick: { name: was.name, routing: "manual", replaces: "everyday", was: { ...was, pick: "plan/a" }, to: { ...was, pick: "plan/b" }, rules: 2, dropped: 0, members: [{ shared: "plan/a", here: "plan/a", served: true }], patterns: [{ shared: "plan/*", here: "plan/*", models: 3 }] },
  // a preview taller than the window
  long: { name: was.name, routing: "order", rules: 0, dropped: 0, to: was, members: Array.from({ length: 40 }, (_, i) => ({ shared: "plan/m" + i, here: "plan/a", served: true })), patterns: [team] },
  first: { name: was.name, routing: "order", rules: 2, dropped: 0, to: was, members: [], patterns: [{ shared: "plan/*", here: "plan/*", models: 3 }, team] },
};

async function open(t, engine, lang, width, which) {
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
  const held = { ...was, members: ["plan/a", "plan/b", "plan/c"], matched: ["plan/b", "plan/c"], ready: true, memberInfo: ["plan/a", "plan/b", "plan/c"].map((id) => ({ id, ready: true })) };
  const one = { id: "one", name: "One", members: ["plan/a"], ready: true, memberInfo: [{ id: "plan/a", ready: true }] };
  const more = which === "long" ? Array.from({ length: 16 }, (_, i) => ({ ...one, id: "more" + i, name: "More " + i })) : [];
  const st = { models, pools: [], deciders: [], found: true, links: {}, from: {}, groups: [one, ...more] };
  const first = which === "first" || which === "long";
  if (!first) { st.groups = [held, one]; st.from = { everyday: { id: "g9", version: 1 } }; }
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
    if (url.pathname === "/api/groups") return json(st);
    if (url.pathname === "/api/groups/updates") return json({ updates: first ? {} : { everyday: { id: "g9", version: 2, title: "Every day" } } });
    if (url.pathname === "/api/groups/preview") {
      posts.push(["preview", b().use || {}]);
      const plan = structuredClone(plans[which]), use = b().use || {};
      if (use["team/*"]) Object.assign(plan.patterns[1], { here: use["team/*"], models: 3 });
      return json({ text: "", source: { ...CARD }, plan, into: first ? "" : "everyday", shared: { magpie: "routing-group", version: 1, group: { name: "Everyday", match: CARD.match } } });
    }
    if (url.pathname === "/api/groups/import") {
      posts.push(["import", b().use || {}]);
      return json({ ...st, groups: [held, one, ...more], from: { everyday: { id: "g9", version: 2 } }, imported: { id: "everyday", name: "Everyday", missing: [], noMatch: ["team/*"], rules: 0 } });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  });
  await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator(".rt-groups > .rt-group").first().waitFor();
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  const snap = async (what, sel) => {
    if (!process.env.ARTIFACT_DIR) return;
    await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
    await (sel ? page.locator(sel).first() : page).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${what}-${width}.png`), animations: "disabled" });
  };
  // inside: nothing of loc is past the window
  const inside = async (loc, what) => {
    const off = await loc.evaluateAll((all) => all.flatMap((row) => [row, ...row.querySelectorAll("*")].filter((e) => { const r = e.getBoundingClientRect(); return r.width && (r.left < 0 || r.right > innerWidth + 0.5); }).map((e) => e.className + ":" + e.textContent)));
    assert.deepEqual(off, [], what + " runs off the window");
  };
  return { page, errors, posts, say, snap, inside };
}

const LANGS = ["zh", "en", "ja", "zh-TW", "de", "ko"];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [lang, width] of [...LANGS.map((l) => [l, 420]), ["zh", 1280], ["en", 1280]]) {
    test(`${engine} ${lang} ${width}: a newer version's look says what changes, and what isn't here`, async (t) => {
      const { page, errors, posts, say, snap, inside } = await open(t, engine, lang, width, "look");
      await page.locator(".rt-gupdate-review").click();
      const list = page.locator(".rt-gimp-list"), row = async (k) => list.locator(".rt-ghist-row").filter({ has: page.locator(".k", { hasText: new RegExp("^" + await say(k) + "$") }) });
      await list.waitFor();
      const labels = [];
      for (const k of ["Name", "Models", "Patterns", "Rules"]) labels.push(await say(k));
      assert.deepEqual(await list.locator(".rt-ghist-row > .k").allTextContents(), labels);
      assert.equal(await (await row("Name")).locator(".val").textContent(), "Everyday → Every day");
      // the new one and the one that isn't here; the one it has is counted
      const mods = await row("Models"), pats = await row("Patterns");
      assert.deepEqual(await mods.locator(".rt-gimp-m .from").allTextContents(), ["plan/c", "team/z"]);
      assert((await mods.locator(".rt-gimp-m").nth(1).textContent()).includes(await say("Not in your magpie")));
      assert.equal(await mods.locator(".moved").textContent(), await say("{n} unchanged", { n: 1 }));
      // a pattern that matches nothing is told, changed or not
      assert.deepEqual(await pats.locator(".rt-gimp-m .from").allTextContents(), ["team/*"]);
      assert.equal(await pats.locator(".rt-gimp-pick").textContent(), await say("matches nothing now"));
      assert.equal(await pats.locator(".moved").textContent(), await say("{n} unchanged", { n: 1 }));
      const rules = await row("Rules");
      assert.equal(await rules.locator(".minus").count(), 1);
      assert.equal(await rules.locator(".plus").count(), 1);
      assert.equal(await page.locator(".rt-gimport-over").count(), 0, "a newer version is said to have the same id");
      assert.equal((await page.locator(".rt-gimport-go").textContent()).trim(), await say("Replace {name}", { name: "Everyday" }));
      await inside(list, "the look");
      await snap("review", ".rt-gimport");

      // the pattern taken from a provider here: the look stays one
      await pats.locator(".rt-gimp-pick").click();
      await page.locator("#pop #list li").filter({ hasText: "Plan" }).first().click();
      await page.waitForFunction((w) => document.querySelector('.rt-gimp-m[data-shared="team/*"] .rt-gimp-pick')?.textContent.startsWith(w), "plan/*");
      assert.deepEqual(posts.at(-1), ["preview", { "team/*": "plan/*" }]);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang} ${width}: an import says which pattern matches nothing, and its models are places to fill`, async (t) => {
      const { page, errors, say, snap, inside } = await open(t, engine, lang, width, "first");
      await page.locator(".rt-gimportbtn").click();
      await page.locator(".rt-gimport-text").fill(LINK);
      await page.locator(".rt-gimport-go").click();
      const list = page.locator(".rt-gimp-list");
      await list.waitFor();
      // patterns are called patterns, and none is a model
      assert.deepEqual(await list.locator(".rt-ghist-row > .k").allTextContents(), [await say("Patterns")]);
      assert.deepEqual(await list.locator(".rt-gimp-m .from").allTextContents(), ["plan/*", "team/*"]);
      assert.equal(await list.locator(".rt-gimp-m .to").first().textContent(), await say("{n} models", { n: 3 }));
      await snap("first", ".rt-gimport");
      await page.locator(".rt-gimport-go").click();
      const idle = page.locator(".rt-gimport-idle");
      await idle.waitFor();
      assert.equal(await idle.textContent(), await say("Matches nothing here yet: {patterns}", { patterns: "team/*" }));
      const acts = page.locator(".rt-gimport .acts > button");
      assert.deepEqual((await acts.allTextContents()).map((x) => x.trim()), [await say("Add a provider"), await say("Edit"), await say("Done")]);
      await inside(page.locator(".rt-gimport"), "the notice");
      await snap("imported", ".rt-gimport");

      // Edit opens the group, where the rule's model that isn't here is a
      // dashed place with no icon, and the other one as ever
      await acts.nth(1).click();
      const uses = page.locator(".rt-gedit .rt-rule .rt-model");
      await uses.first().waitFor();
      assert.equal(await page.locator(".rt-gimport").count(), 0, "the import's box is still there");
      const look = await uses.evaluateAll((all) => all.map((b) => [b.classList.contains("none"), getComputedStyle(b).borderTopStyle, b.querySelectorAll("img, svg, .icon").length > 0]));
      assert.deepEqual(look, [[true, "dashed", false], [false, "solid", true]]);
      assert((await uses.first().getAttribute("title")).startsWith(await say("Not in your magpie: click to pick another")));
      // down to it as a reader goes: a scroll by script right after a click
      // is put back
      const box = await uses.first().boundingBox();
      await page.mouse.move(width / 2, 400);
      await page.mouse.wheel(0, Math.max(0, box.y - 400));
      await page.waitForFunction(() => { const r = document.querySelector(".rt-gedit .rt-rule .rt-model").getBoundingClientRect(); return r.top > 60 && r.bottom < 700; });
      await snap("chips");
      await uses.first().click();
      await page.locator("#pop #list li").filter({ hasText: "B" }).first().click();
      await page.waitForFunction(() => !document.querySelector(".rt-gedit .rt-rule .rt-model.none"));
      assert.deepEqual(errors, []);
    });
  }

  // the button of a long preview is a scroll below the top, where the
  // import says what it left out: it stayed under the bar of a narrow window
  for (const width of [420, 1280])
    test(`${engine} ${width}: after a long preview, what the import says is in view`, async (t) => {
      const { page, errors } = await open(t, engine, "zh", width, "long");
      await page.locator(".rt-gimportbtn").click();
      await page.locator(".rt-gimport-text").fill(LINK);
      await page.locator(".rt-gimport-go").click();
      await page.locator(".rt-gimp-list").waitFor();
      const go = page.locator(".rt-gimport-go");
      const far = (await go.boundingBox()).y;
      assert(far > 900, "the preview fits the window: nothing is tried");
      await page.mouse.move(width / 2, 500);
      await page.mouse.wheel(0, far - 450);
      await page.waitForFunction(() => { const r = document.querySelector(".rt-gimport-go").getBoundingClientRect(); return r.top > 150 && r.bottom < 780; });
      await page.waitForTimeout(1200); // the wheel's own window shut
      await go.click();
      await page.locator(".rt-gimport-idle").waitFor();
      // what is drawn there is the notice, not the bar over it
      await page.waitForFunction(() => [".rt-gimport-done", ".rt-gimport-idle"].every((s) => { const e = document.querySelector(s), r = e.getBoundingClientRect(); return r.height && e.contains(document.elementFromPoint(r.left + 4, r.top + r.height / 2)); }));
      assert.deepEqual(errors, []);
    });

  test(`${engine}: a look with nothing new says so, and one with a new order or pick doesn't`, async (t) => {
    const same = await open(t, engine, "en", 980, "same");
    await same.page.locator(".rt-gupdate-review").click();
    await same.page.locator(".rt-gimp-list").waitFor();
    assert.equal(await same.page.locator(".rt-gimp-list").textContent(), "The same as Everyday");
    const order = await open(t, engine, "en", 980, "order");
    await order.page.locator(".rt-gupdate-review").click();
    await order.page.locator(".rt-gimp-list").waitFor();
    assert.deepEqual(await order.page.locator(".rt-gimp-list .moved").allTextContents(), ["Order: Plan · B, Plan · A", "1 unchanged"]);
    const pick = await open(t, engine, "en", 980, "pick");
    await pick.page.locator(".rt-gupdate-review").click();
    await pick.page.locator(".rt-gimp-list").waitFor();
    assert.deepEqual(await pick.page.locator(".rt-gimp-list .rt-gimp-m .from").allTextContents(), ["plan/a", "plan/*"]);
    assert.deepEqual([...same.errors, ...order.errors, ...pick.errors], []);
  });
}
