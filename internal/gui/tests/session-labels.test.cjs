// Run with Node's test runner and Playwright on the module path; see README.md.
// The labels a user puts on sessions (cheez_ai on X): put on an opened
// session, or on several selected, from one menu that finds a label or makes
// the one typed; shown on the session's row and found by the page's search;
// and picked by on Usage › Sessions and Usage › Requests, where the server is
// asked for the label's alone. Someone with no label sees the one Add on an
// opened session, and no filter. Every language, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, process.env.MAGPIE_ASSETS || "../assets");
const ago = (m) => new Date(Date.now() - m * 60e3).toISOString();
const models = [{ model: "claude-opus-5-5", input: 1000, output: 100, cost: 0.1, priced: true }];
const session = (id, title, m) => ({
  key: "claude:" + id, agent: "claude", name: "Claude Code", icon: "claudecode-color", id, title, cwd: "/work/app", start: ago(m + 30), last: ago(m),
  size: 4096, files: 1, messages: 4, deletable: true, transcript: true, keys: ["claude|" + id], input: 1000, output: 100, cost: 0.1, priced: true, models, resume: "claude --resume " + id, path: "/t/" + id });
const call = (id, m, away) => ({
  t: ago(m), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "relay", providerName: "Relay", session: id, rid: "r_" + id,
  req: "m", model: "m", served: "m", in: 300, out: 40, ms: 2000, status: 200, ep: "/v1/messages", cost: 0.01, priced: true, ...(away && { computer: "a1b2c3d4e5f60718", computerName: "studio" }) });

// server keeps the labels as magpie does: by session, the first spelling of
// one standing, and none named where there are none
function server(lang, on) {
  const all = [session("one", "compare the routes", 5), session("two", "write the tests", 20), session("three", "tidy the notes", 40)];
  const calls = [call("one", 5), call("two", 20), call("far", 30, true)];
  const s = { posts: [], asked: [], on };
  const counts = () => {
    const n = new Map();
    for (const ls of Object.values(on)) for (const l of ls) n.set(l, (n.get(l) || 0) + 1);
    return [...n.keys()].sort().map((name) => ({ name, n: n.get(name) }));
  };
  const labelled = (x, id) => ({ ...x, ...(on[id]?.length && { labels: [...on[id]] }) });
  const listed = () => { const c = counts(); return c.length ? { labels: c } : {}; };
  s.route = async (route) => {
    const req = route.request(), url = new URL(req.url()), p = url.pathname, label = url.searchParams.get("label") || "";
    const json = (data) => route.fulfill({ json: data });
    const under = (id) => !label || !!on[id]?.includes(label);
    if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (p === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (p === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (p === "/api/plugins") return json({ plugins: [] });
    if (p === "/api/groups") return json({ groups: [], models: [] });
    if (p === "/api/usage/quotas") return json([]);
    if (p === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (p === "/api/sessions/reads") return json({ asked: true, all: true, found: [] });
    if (p === "/api/sessions/labels") {
      const b = req.postDataJSON();
      s.posts.push(b);
      if (s.refuse) return route.fulfill({ status: 400, body: s.refuse });
      const name = counts().find((l) => l.name.toLowerCase() === b.label.toLowerCase())?.name || b.label;
      for (const x of b.sessions) on[x.id] = [...(on[x.id] || []).filter((l) => l !== name), ...(b.on ? [name] : [])].sort();
      return json({ label: name, labels: counts() });
    }
    if (p === "/api/sessions/manage") {
      return json({ agents: [{ agent: "claude", count: 3, deletable: true, name: "Claude Code", icon: "claudecode-color" }], agent: "claude", ...listed(),
        sessions: all.map((x) => labelled(x, x.id)), terminal: false, trash: [], trashDir: "~/trash" });
    }
    if (p === "/api/sessions") return json({ sessions: all.map((x) => labelled(x, x.id)), dirs: [], ...listed() });
    if (p === "/api/sessions/progress") return json({ indexing: false });
    if (p === "/api/sessions/stats") {
      s.asked.push(url);
      if (label && s.hold) await s.hold;
      const day = ago(0).slice(0, 10), mine = all.filter((x) => under(x.id));
      return json({ from: day, to: day, agents: { claude: "Claude Code" }, days: [{ date: day, active: [],
        usage: mine.map((x) => ({ agent: "claude", cwd: x.cwd, model: "claude-opus-5-5", input: 1000, output: 100, cache_read: 0, cache_write: 0, cost: 0.1, priced: true })) }] }).catch(() => {});
    }
    if (p === "/api/sessions/overview") {
      s.asked.push(url);
      return json({ count: all.filter((x) => under(x.id)).length, median: 1000, p90: 2000, days: [1], messages: [3], output: [100], top: { tokens: [], cost: [], active: [] } });
    }
    if (p === "/api/usage/heatmap") { s.asked.push(url); return json({ from: ago(0).slice(0, 10), to: ago(0).slice(0, 10), days: [] }); }
    if (p === "/api/usage/requests") {
      s.asked.push(url);
      const rows = calls.filter((c) => under(c.session)).map((c) => labelled(c, c.session));
      return json({ period: "all", rows, offset: 0, total: rows.length, calls: rows.length, errors: 0, input: 300 * rows.length, output: 40 * rows.length, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.01 * rows.length, unpriced: 0,
        bucket: "hour", series: [], agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }], providers: [{ id: "relay", name: "Relay", icon: "generic" }], by: { provider: [], agent: [], model: [] }, ...listed() });
    }
    if (p === "/api/usage") return json({ calls: 3, errors: 0, input: 900, output: 120, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.03, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (p.startsWith("/api/")) return json({});
    const file = path.join(assets, p === "/" ? "index.html" : p), body = await fs.readFile(file).catch(() => null);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
  return s;
}

const KEYS = ["Labels", "All labels", "Find or add a label", "New label “{name}”"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: labels on sessions`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (sub, lang, width, on, url, init = "") => {
      const context = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
      sub.after(() => context.close());
      const page = await context.newPage(), s = server(lang, on), errors = [];
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      if (init) await page.addInitScript(init);
      await page.route("**/*", s.route);
      await page.goto("http://magpie.test/?view=" + url);
      const tr = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v]);
      const done = async () => {
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth) <= 0, "the page scrolls sideways");
        assert.deepEqual(errors, []);
      };
      return { page, s, tr, done };
    };
    const until = async (what, f) => {
      for (const end = Date.now() + 8000; !(await f());) {
        if (Date.now() > end) throw new Error("never came: " + what);
        await new Promise((r) => setTimeout(r, 25));
      }
    };

    for (const [lang, width] of [["en", 980], ["zh", 420], ["zh-TW", 980], ["ja", 420], ["de", 420], ["ko", 980]]) {
      await t.test(`${lang} at ${width}: put on, shown, found and taken off`, async (sub) => {
        const { page, s, tr, done } = await open(sub, lang, width, {}, "sessions");
        const view = page.locator("#view-sessions"), row = (id) => view.locator(`.row.sm-sess[data-id="${id}"]`);
        await row("one").waitFor();
        if (lang !== "en") for (const k of KEYS) assert.ok(await tr(k) !== k || k === "Labels" && lang === "de", `${lang} has no words for ${k}`);
        // with none in use: no chip, and one Add on an opened session
        assert.equal(await view.locator(".sm-label, .sm-label-add").count(), 0);
        await row("one").locator(".name").click();
        const add = view.locator(".sm-labels .sm-label-add"), menu = page.locator(".sm-label-menu"), find = menu.locator(".sc-q");
        await add.click();
        assert.equal(await menu.locator(".pm-item:visible").count(), 0, "no label to offer yet");
        assert.equal(await find.getAttribute("placeholder"), await tr("Find or add a label"));
        assert.ok(await find.evaluate((q) => q === document.activeElement), "typing makes one at once");
        await find.fill("  Routing   work ");
        assert.equal(await menu.locator(".pm-item:visible").innerText(), await tr("New label “{name}”", { name: "Routing work" }));
        await find.press("Enter");
        await row("one").locator(".sm-label").waitFor();
        assert.deepEqual(s.posts, [{ sessions: [{ agent: "claude", id: "one", keys: ["claude|one"] }], label: "Routing work", on: true }]);
        assert.deepEqual(await row("one").locator(".sm-label").allTextContents(), ["Routing work"]);
        assert.deepEqual(await view.locator(".sm-labels .sm-label").allTextContents(), ["Routing work"]);
        assert.equal(await row("two").locator(".sm-label").count(), 0);

        // the opened one has it ticked; typed in another case it is no new
        // one; a tick taken off takes it off once the menu closes
        await add.click();
        const item = menu.locator(".pm-item[role=menuitemcheckbox]");
        assert.equal(await item.getAttribute("aria-checked"), "true");
        await find.fill("ROUTING work");
        assert.equal(await menu.locator(".pm-item:visible").count(), 1);
        await item.click();
        assert.equal(s.posts.length, 1, "nothing is sent while the menu is open");
        await page.keyboard.press("Escape");
        await until("the label gone", async () => !(await view.locator(".sm-label").count()));
        assert.deepEqual(s.posts.at(-1), { sessions: [{ agent: "claude", id: "one", keys: ["claude|one"] }], label: "Routing work", on: false });

        // what the server refuses is said, and no chip says it was put on
        s.refuse = "session-labels.json: broken";
        await add.click();
        await find.fill("lost");
        await menu.locator(".pm-item:visible").click();
        await page.locator("#status", { hasText: "session-labels.json" }).waitFor();
        assert.equal(await view.locator(".sm-label").count(), 0);
        s.refuse = "";
        await done();
      });
    }

    for (const width of [980, 420]) {
      await t.test(`several selected at ${width}, and the search`, async (sub) => {
        const { page, s, done } = await open(sub, "en", width, { two: ["docs"] }, "sessions");
        const view = page.locator("#view-sessions"), row = (id) => view.locator(`.row.sm-sess[data-id="${id}"]`);
        await row("two").locator(".sm-label").waitFor();
        await view.locator("button.sm-select").click();
        const bar = view.locator(".sm-bar .sm-label-add");
        assert.ok(await bar.isDisabled(), "nothing is selected yet");
        await row("one").locator(".sm-check").check();
        await row("two").locator(".sm-check").check();
        await bar.click();
        // only one of the two has it: not ticked, and a tick gives it to both
        const item = page.locator(".sm-label-menu .pm-item[role=menuitemcheckbox]");
        assert.equal(await item.getAttribute("aria-checked"), "false");
        await item.click();
        await page.keyboard.press("Escape");
        await row("one").locator(".sm-label").waitFor();
        assert.deepEqual(s.posts.map((p) => [p.sessions.map((x) => x.id).sort(), p.label, p.on]), [[["one", "two"], "docs", true]]);
        assert.deepEqual(await row("two").locator(".sm-label").allTextContents(), ["docs"]);
        await view.locator(".sm-filter").fill("docs");
        await until("the two found by their label", async () => await view.locator(".row.sm-sess").count() === 2);
        await done();
      });

      await t.test(`Usage › Sessions at ${width}`, async (sub) => {
        const init = `localStorage.setItem("magpie.usageTab","sessions");localStorage.setItem("magpie.sessRange","all");`;
        const none = await open(sub, "en", width, {}, "usage", init);
        await none.page.locator("#sessGrid:not([hidden])").waitFor();
        assert.ok(await none.page.locator("#sessLabel").isHidden(), "no label, no filter");
        assert.ok(none.s.asked.every((u) => !u.searchParams.has("label")), "and none asked for");

        const { page, s, done } = await open(sub, "en", width, { one: ["docs"], two: ["docs", "tests"] }, "usage", init);
        const rows = page.locator("#sessList .sess-item"), pick = page.locator("#sessLabel");
        await until("every session", async () => await rows.count() === 3);
        assert.equal((await pick.textContent()).trim(), "All labels");
        assert.deepEqual(await rows.nth(1).locator(".sm-label").allTextContents(), ["docs", "tests"]);
        const choose = async (name) => { await pick.click(); await page.locator(".sess-menu .pm-item", { hasText: name }).click(); };
        await choose("docs");
        await until("the two under it", async () => await rows.count() === 2);
        assert.equal((await pick.textContent()).trim(), "docs");
        for (const p of ["stats", "overview"]) assert.equal(s.asked.filter((u) => u.pathname.endsWith(p)).at(-1).searchParams.get("label"), "docs", p);
        // the pick changed while its answer was out: the late one isn't drawn
        let let1;
        s.hold = new Promise((r) => { let1 = r; });
        await choose("tests");
        await until("tests asked for", () => s.asked.at(-1).searchParams.get("label") === "tests" || s.asked.at(-2).searchParams.get("label") === "tests");
        assert.ok(await pick.isVisible(), "the pick can be changed while a long history is summed");
        await choose("All labels");
        await until("every session again", async () => await rows.count() === 3);
        let1();
        await page.waitForTimeout(300);
        assert.equal(await rows.count(), 3);
        await done();
      });

      await t.test(`Usage › Requests at ${width}`, async (sub) => {
        const init = `localStorage.setItem("magpie.usageTab","requests");`;
        const none = await open(sub, "en", width, {}, "usage", init);
        await none.page.locator(".led-row").first().waitFor();
        assert.ok(await none.page.locator("#ledLabel").isHidden(), "no label, no filter");

        const { page, s, done } = await open(sub, "en", width, { one: ["docs"], far: ["docs", "tests"] }, "usage", init);
        const rows = page.locator(".led-row"), pick = page.locator("#ledLabel");
        await until("every request", async () => await rows.count() === 3);
        await pick.click();
        await page.locator(".sess-menu .pm-item", { hasText: "docs" }).click();
        await until("the two under it", async () => await rows.count() === 2);
        await until("the heatmap of them", () => s.asked.filter((u) => u.pathname.endsWith("heatmap")).at(-1)?.searchParams.get("label") === "docs");
        // another computer's call has its session's labels
        await rows.nth(1).click();
        await page.locator("#ledReqPane .led-dl").waitFor();
        assert.match(await page.locator("#ledReqPane .led-dl").innerText(), /docs · tests/);
        await done();
      });
    }
  });
}
