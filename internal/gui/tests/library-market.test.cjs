// Run with Node's test runner and Playwright on the module path; see README.md.
// The rules and instructions markets: the rules and sets of instructions
// people shared on usemagpie.ai, opened from the head of the Rules and
// Instructions tabs (not the sidebar). The market takes the tab's list's
// place: a search, a Sort menu (Most used, Most popular, Most liked,
// Newest), Share… for one of the user's own, a card each with who shared it,
// its files for a rule, how many use and like it. A card opens its text;
// Import puts a rule in the rule editor as a new one, under the name the
// library has free, and saves it with where it came from; a set of
// instructions is added as a set of its own and opened on its tab. Back
// brings the list again. Share… in a rule's editor and on a set puts it at
// a link: the sheet shows what goes out under Advanced, Share sends the
// title, description, author and whether it is listed, and the row says
// it is in the market; Stop sharing takes it back. A magpie://rule link
// (libshared= on the window's address) opens the market with the item.
// At 420 and 1100 wide in en, zh, zh-TW, ja and de: no sideways scroll.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/ada";
const SITE = "https://usemagpie.ai";
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/CLAUDE.md` });
const lib = (st) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code")],
  instructions: {
    shared: "",
    sets: st.sets,
    agents: [{ agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: true, extra: "" }],
  },
  servers: [], skills: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  hooks: [], hookAgents: [], subagents: [], subagentAgents: [], commands: [], commandAgents: [],
  rules: st.rules, ruleAgents: [{ id: "claude", dir: `${HOME}/.claude/rules`, paths: true }],
});

const GO = "bbbbbbbbbbbb", COMMIT = "cccccccccccc", REVIEW = "dddddddddddd", API_ID = "aaaaaaaaaaaa", STYLE_ID = "eeeeeeeeeeee";
const cards = {
  rules: [
    { id: GO, url: `${SITE}/r/${GO}`, title: "Go tests", author: "ada", version: 1, name: "testing", paths: ["**/*_test.go"], excerpt: "Run go test -race first.", uses: 12, likes: 3 },
    { id: COMMIT, url: `${SITE}/r/${COMMIT}`, title: "Commit style", description: "One goal a commit", version: 2, name: "commits", excerpt: "One goal a commit." },
  ],
  instructions: [
    { id: REVIEW, url: `${SITE}/i/${REVIEW}`, title: "Reviewer", version: 1, name: "Reviewer", excerpt: "Review like a peer.", uses: 1 },
  ],
};
const pages = {
  [GO]: { kind: "rules", item: { magpie: "rule", version: 1, rule: { name: "testing", paths: ["**/*_test.go"], body: "Run go test -race first.\n测试要覆盖边界。" } }, free: "testing-2" },
  [COMMIT]: { kind: "rules", item: { magpie: "rule", version: 1, rule: { name: "commits", body: "One goal a commit." } } },
  [REVIEW]: {
    kind: "instructions",
    item: {
      magpie: "instructions",
      version: 1,
      instructions: {
        name: "Reviewer",
        text: "## Review\n- like a **peer**\n- keep <Button> as written",
        subs: [
          { name: "guides/testing.md", text: "## Testing\nRun `go test -race` and keep <Input> literal." },
          { name: "style.md", text: "Keep names short." },
        ],
      },
    },
  },
};
const pageOf = (id) => { const kind = pages[id].kind; return { ...cards[kind].find((c) => c.id === id), ...pages[id], public: true }; };

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang, st, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(st));
    if (url.pathname === "/api/library/share/state" && req.method() === "GET") return json({ shared: st.shared, from: {}, liked: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST") {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "share/list") {
        const q = (body.q || "").toLowerCase();
        let items = cards[body.kind].filter((c) => !q || c.title.toLowerCase().includes(q)).map((c) => ({ ...c, liked: st.liked.has(c.id), likes: (c.likes || 0) + (st.liked.has(c.id) ? 1 : 0) }));
        if (body.sort === "new" || body.sort === "hot") items = items.slice().reverse();
        return json({ items });
      }
      if (what === "share/get") return json(pageOf(body.id));
      if (what === "share/like") {
        if (body.on) st.liked.add(body.id); else st.liked.delete(body.id);
        const c = Object.values(cards).flat().find((x) => x.id === body.id);
        return json({ likes: (c.likes || 0) + (body.on ? 1 : 0) });
      }
      if (what === "share/public") return json({ item: { magpie: "rule", version: 1, rule: { name: body.name, body: st.rules.find((r) => r.name === body.name).body } } });
      if (what === "share/publish") {
        const m = { ...body.meta, id: STYLE_ID, url: `${SITE}/r/${STYLE_ID}`, version: 1 };
        st.shared = { ...st.shared, [body.kind + ":" + body.name]: m };
        return json({ published: m, state: { shared: st.shared, from: {}, liked: [] } });
      }
      if (what === "share/unpublish") {
        st.shared = { ...st.shared };
        delete st.shared[body.kind + ":" + body.name];
        return json({ state: { shared: st.shared, from: {}, liked: [] } });
      }
      if (what === "rules/save") st.rules = [...st.rules.filter((x) => x.name !== body.old), { ...body.rule, files: {} }];
      if (what === "instructions/from-market") st.sets = [...st.sets, { id: "reviewer", name: "Reviewer", text: pages[body.id].item.instructions.text }];
      return json({ ...lib(st), result: { changed: ["claude"] } });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const settled = (page) => page.waitForFunction(() => !document.querySelector("#modal")?.getAnimations({ subtree: true }).length && !document.querySelector("#view-library").getAnimations({ subtree: true }).some((a) => a.effect?.getComputedTiming().endTime !== Infinity));
const sideways = (page) => page.evaluate(() => {
  const over = [];
  const w = document.documentElement.clientWidth;
  if (document.documentElement.scrollWidth > w) over.push("page " + document.documentElement.scrollWidth);
  const v = document.querySelector("#view-library");
  if (v.scrollWidth > v.clientWidth + 1) over.push("library " + v.scrollWidth + ">" + v.clientWidth);
  for (const e of document.querySelectorAll("#view-library .lib-headacts *, #view-library .lib-mkt *, #view-library .lib-rule, #modal .lib-mktsheet *, #modal .lib-share *")) {
    const r = e.getBoundingClientRect();
    if (r.width && (r.right > w + 0.5 || r.left < -0.5)) over.push((e.className || e.tagName) + " " + Math.round(r.left) + "–" + Math.round(r.right));
  }
  return over;
});
const text = async (loc) => (await loc.textContent()).trim();

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the rules and instructions markets", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());

    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      await t.test(lang, async () => {
        const w = (key, vars) => tr(lang, key, vars);
        const st = {
          rules: [
            { name: "api", paths: [], body: "# API\n\nEvery endpoint validates its input.", agents: ["claude"], files: {} },
            { name: "style", paths: [], body: "Tabs, not spaces.", agents: ["claude"], files: {} },
          ],
          sets: [{ id: "default", name: "", on: true, text: "Be brief." }],
          shared: { "rules:api": { id: API_ID, url: `${SITE}/r/${API_ID}`, title: "api", public: true, version: 1 } },
          liked: new Set(),
        };
        const posts = [], errors = [];
        const asked = (what) => posts.filter((p) => p.what === what);
        const open = async (width, tab, at = "/") => {
          const ctx = await browser.newContext({ viewport: { width, height: 1000 }, reducedMotion: "reduce" });
          await ctx.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); } catch {} }, tab);
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { errors.push("a browser dialog: " + d.message()); d.dismiss(); });
          await page.route("**/*", server(lang, st, posts));
          await page.goto("http://magpie.test" + at);
          if (at === "/") await page.locator('button[data-view="library"]').click();
          return { ctx, page };
        };

        // ---- the rules market, 420 wide ----
        {
          const { ctx, page } = await open(420, "rules");
          const v = page.locator("#view-library");
          const row = (name) => v.locator(".lib-rule").filter({ has: page.locator(".name", { hasText: new RegExp("^" + name) }) });
          await row("api").waitFor();
          // a rule shared from here says so on its row
          await row("api").locator(".lib-tag", { hasText: w("In the market") }).waitFor();
          assert.equal(await row("style").locator(".lib-tag", { hasText: w("In the market") }).count(), 0);

          // the market's door is in the tab's head, not the sidebar
          assert.equal(await page.locator("#nav").getByText(w("Rules market"), { exact: true }).count(), 0, "a market in the sidebar");
          const door = v.locator(".lib-tomarket");
          assert.equal(await text(door), w("Rules market"));
          assert.equal(await door.getAttribute("aria-pressed"), "false");
          await door.click();
          const mkt = v.locator('.lib-mkt[data-libmkt="rules"]');
          await mkt.waitFor();
          assert.equal(await door.getAttribute("aria-pressed"), "true");
          assert.equal(await v.locator(".lib-rule").count(), 0, "the list beside the market");
          assert.equal(await text(mkt.locator(".lib-mkttitle")), w("Rules market"));
          const card = (title) => mkt.locator(".lib-mktcard").filter({ has: page.locator(".mk-title", { hasText: title }) });
          await card("Go tests").waitFor();
          assert.deepEqual(asked("share/list").shift()?.body, { kind: "rules", sort: "top", q: "", page: 0 });
          const q = mkt.locator(".lib-mktq");
          assert.equal(await q.getAttribute("placeholder"), w("Search shared rules"));
          assert(await q.evaluate((e) => e === document.activeElement), "the search not focused");
          // a card: who shared it, its files, how many use it
          assert.equal(await text(card("Go tests").locator(".mk-pub")), w("by {name}", { name: "ada" }));
          assert.equal(await text(card("Go tests").locator(".mk-badge")), "**/*_test.go");
          assert.equal(await card("Go tests").locator(".mk-installs").getAttribute("title"), w("used by {n}", { n: 12 }));
          assert.equal(await text(card("Commit style").locator(".mk-pub")), w("Anonymous"));
          assert.equal(await text(card("Commit style").locator(".mk-desc")), "One goal a commit");
          assert.deepEqual(await sideways(page), [], "sideways scroll in the market at 420");

          // the search, and nothing found
          await q.fill("commit");
          await page.waitForFunction(() => document.querySelectorAll(".lib-mkt .lib-mktcard").length === 1);
          assert.equal(posts.filter((p) => p.what === "share/list").at(-1).body.q, "commit");
          await q.fill("zzz");
          await mkt.locator(".mk-msg", { hasText: w("Nothing matches “{q}”.", { q: "zzz" }) }).waitFor();
          // Escape clears the search, a second one closes the market
          await q.press("Escape");
          await page.waitForFunction(() => document.querySelectorAll(".lib-mkt .lib-mktcard").length === 2);
          assert.equal(await q.inputValue(), "");
          // the Sort menu: each order asks the market for it, and the
          // button says which is on
          const sort = mkt.locator(".lib-mkthead .mk-sort");
          const menu = page.locator(".proto-menu.pm-sortmenu");
          assert.equal(await text(sort), w("Most used"));
          for (const [v, name, first] of [["hot", "Most popular", "Commit style"], ["liked", "Most liked", "Go tests"], ["new", "Newest", "Commit style"]]) {
            posts.length = 0;
            await sort.click();
            await menu.waitFor();
            assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), ["Most used", "Most popular", "Most liked", "Newest"].map((k) => w(k)));
            assert.deepEqual(await sideways(page), [], "the Sort menu off the window at 420");
            await menu.locator(".pm-item", { hasText: w(name) }).click();
            await menu.waitFor({ state: "detached" });
            await page.waitForFunction((first) => document.querySelector(".lib-mkt .lib-mktcard .mk-title")?.textContent === first, first);
            assert.deepEqual(asked("share/list").at(-1).body, { kind: "rules", sort: v, q: "", page: 0 });
            assert.equal(await text(sort), w(name));
          }
          await sort.click();
          assert.equal(await menu.locator('.pm-item[aria-checked="true"]').textContent(), w("Newest"));
          await page.keyboard.press("Escape");
          await menu.waitFor({ state: "detached" });

          // Share… in the market's head: the user's own rules, the one
          // shared saying so; a pick opens its share sheet over the market
          const mshare = mkt.locator(".lib-mkthead .lib-mktshare");
          assert.equal(await text(mshare), w("Share…"));
          await mshare.click();
          const smenu = page.locator(".proto-menu.lib-sharemenu");
          await smenu.waitFor();
          assert.deepEqual(await smenu.locator(".pm-item .pm-name").allTextContents(), ["api", "style"]);
          assert.deepEqual(await smenu.locator(".pm-item .pm-note").allTextContents(), [w("In the market"), ""]);
          await smenu.locator(".pm-item", { hasText: "style" }).click();
          const msheet = page.locator("#modal .lib-share");
          await msheet.waitFor();
          await settled(page);
          assert.equal(await text(msheet.locator(".ehead b")), w("Share {name}", { name: "style" }));
          await msheet.locator(".bar button", { hasText: w("Cancel") }).click();
          await msheet.waitFor({ state: "detached" });
          assert.equal(await mkt.count(), 1, "the market closed under the share sheet");
          assert.deepEqual(asked("share/publish"), []);

          // a like counts at once, and posts
          const like = card("Go tests").locator(".lib-like");
          assert.equal(await text(like), "3");
          await like.click();
          await page.waitForFunction(() => [...document.querySelectorAll(".lib-mkt .lib-like")].some((b) => b.getAttribute("aria-pressed") === "true"));
          assert.equal(await text(like), "4");
          assert.deepEqual(asked("share/like"), [{ what: "share/like", body: { id: GO, on: true } }]);
          assert.equal(await mkt.count(), 1, "a like opened the card");
          assert.equal(await page.locator("#modal .lib-mktsheet").count(), 0, "a like opened the card");

          // a card opens its text and files
          posts.length = 0;
          await card("Go tests").locator(".mk-desc").click();
          const sheet = page.locator("#modal .lib-mktsheet");
          await sheet.waitFor();
          await page.waitForFunction(() => document.querySelector("#modal .lib-mkttext")?.textContent !== "…");
          await settled(page);
          // the text drawn as markdown, its lines kept
          assert.equal(await sheet.locator(".lib-mkttext.lib-mktmd").evaluate((e) => e.innerText), "Run go test -race first.\n测试要覆盖边界。");
          assert.equal(await text(sheet.locator(".lib-mktpaths")), "**/*_test.go");
          assert.deepEqual(asked("share/get"), [{ what: "share/get", body: { kind: "rules", id: GO } }]);
          assert.deepEqual(await sideways(page), [], "sideways scroll in a card's sheet at 420");
          // Import from it: the rule editor, as a new rule under the free name
          await sheet.locator(".bar button.primary").click();
          const ed = page.locator("#modal .lib-ruleedit");
          await ed.waitFor();
          await settled(page);
          assert.equal(await text(ed.locator(".ehead b")), w("Import {name}", { name: "Go tests" }));
          assert.equal(await ed.locator("input").first().inputValue(), "testing-2");
          assert.equal(await ed.locator(".lib-rulebody").inputValue(), "Run go test -race first.\n测试要覆盖边界。");
          assert.equal(await ed.locator("details.lib-rulemore").evaluate((d) => d.open), true, "Advanced closed on an import with files");
          assert.equal(await ed.locator(".lib-rulepaths").inputValue(), "**/*_test.go");
          assert.equal(await ed.locator(".lib-ruleshare").count(), 0, "Share… on a rule not saved yet");
          assert.equal(asked("share/get").length, 1, "the page read again");
          await ed.locator(".bar button.primary").click();
          await ed.waitFor({ state: "detached" });
          assert.deepEqual(asked("rules/save").map((p) => p.body), [{ old: "", rule: { name: "testing-2", paths: ["**/*_test.go"], body: "Run go test -race first.\n测试要覆盖边界。", agents: ["claude"] }, from: { id: GO, version: 1, title: "Go tests" } }]);
          // the card says it is here now, under its name
          await card("Go tests").locator(".mk-have", { hasText: w("Imported as {name}", { name: "testing-2" }) }).waitFor();
          assert.equal(await card("Go tests").locator(".mk-add").count(), 0);

          // Cancel in the editor imports nothing, and the card's Import is
          // pressable again
          posts.length = 0;
          await card("Commit style").locator(".mk-add").click();
          await ed.waitFor();
          await settled(page);
          assert.equal(await ed.locator("input").first().inputValue(), "commits");
          assert.equal(await ed.locator("details.lib-rulemore").evaluate((d) => d.open), false, "Advanced open on an import with no files");
          await ed.locator(".bar button", { hasText: w("Cancel") }).click();
          await ed.waitFor({ state: "detached" });
          assert.deepEqual(asked("rules/save"), []);
          assert.equal(await card("Commit style").locator(".mk-add").isDisabled(), false);

          // Back: the list, where it was
          await mkt.locator(".lib-mktback").click();
          await row("testing-2").waitFor();
          assert.equal(await mkt.count(), 0);
          assert.equal(await door.getAttribute("aria-pressed"), "false");

          // ---- Share… a rule ----
          posts.length = 0;
          await row("style").click();
          await ed.waitFor();
          await settled(page);
          await ed.locator(".lib-ruleshare").click();
          const share = page.locator("#modal .lib-share");
          await share.waitFor();
          await settled(page);
          assert.equal(await text(share.locator(".ehead b")), w("Share {name}", { name: "style" }));
          assert.equal(await share.locator("input").first().inputValue(), "style");
          const listed = share.locator('input[type="checkbox"]');
          assert.equal(await listed.isChecked(), true, "a new share not listed");
          assert.equal(await share.locator(".lib-sharestop").count(), 0);
          // what goes out, under Advanced, read when opened
          const adv = share.locator("details.advanced");
          assert.equal(await adv.evaluate((d) => d.open), false);
          assert.deepEqual(asked("share/public"), []);
          await adv.locator("summary").click();
          await page.waitForFunction(() => document.querySelector("#modal .lib-sharejson")?.textContent);
          assert.deepEqual(JSON.parse(await share.locator(".lib-sharejson").textContent()), { magpie: "rule", version: 1, rule: { name: "style", body: "Tabs, not spaces." } });
          assert.deepEqual(asked("share/public").map((p) => p.body), [{ kind: "rules", name: "style" }]);
          await share.locator("textarea").first().fill("How we indent");
          assert.deepEqual(await sideways(page), [], "sideways scroll in the share sheet at 420");
          await share.locator(".lib-sharego").click();
          // shared: the sheet again, with the link and Stop sharing
          await share.locator(".lib-sharelink code", { hasText: `${SITE}/r/${STYLE_ID}` }).waitFor();
          assert.deepEqual(asked("share/publish").map((p) => p.body), [{ kind: "rules", name: "style", meta: { title: "style", description: "How we indent", author: "", public: true } }]);
          assert.equal(await text(share.locator(".ehead b")), w("{name} is shared", { name: "style" }));
          assert.equal(await text(share.locator(".lib-sharego")), w("Update"));
          await settled(page);
          await share.locator(".bar button", { hasText: w("Done") }).click();
          await share.waitFor({ state: "detached" });
          await row("style").locator(".lib-tag", { hasText: w("In the market") }).waitFor();
          // Stop sharing, from the rule's editor again
          await row("style").click();
          await ed.waitFor();
          await settled(page);
          await ed.locator(".lib-ruleshare").click();
          await share.locator(".lib-sharestop").waitFor();
          await settled(page);
          await share.locator(".lib-sharestop").click();
          await share.waitFor({ state: "detached" });
          assert.deepEqual(asked("share/unpublish").map((p) => p.body), [{ kind: "rules", name: "style" }]);
          await page.waitForFunction(() => ![...document.querySelectorAll("#view-library .lib-rule")].some((r) => r.querySelector(".name")?.textContent.startsWith("style") && r.querySelector(".lib-tag")));
          // an edit not saved is not what Share… would send
          await row("api").click();
          await ed.waitFor();
          await settled(page);
          await ed.locator(".lib-rulebody").fill("changed");
          posts.length = 0;
          await ed.locator(".lib-ruleshare").click();
          await page.waitForTimeout(150);
          assert.equal(await share.count(), 0, "Share… with an edit not saved");
          await ed.locator(".bar button", { hasText: w("Cancel") }).click();
          const discard = page.locator("dialog.action-confirm");
          await discard.waitFor();
          await discard.locator("button.danger-fill").click();
          await ed.waitFor({ state: "detached" });
          assert.deepEqual(asked("share/publish"), []);

          assert.deepEqual(errors, []);
          await ctx.close();
        }

        // ---- the instructions market ----
        {
          const { ctx, page } = await open(420, "instructions");
          const v = page.locator("#view-library");
          await v.locator(".lib-set").first().waitFor();
          const idoor = v.locator(".lib-tomarket");
          assert.equal(await text(idoor), w("Instructions market"));
          await idoor.click();
          const imkt = v.locator('.lib-mkt[data-libmkt="instructions"]');
          await imkt.waitFor();
          assert.equal(await imkt.locator(".lib-mktq").getAttribute("placeholder"), w("Search shared instructions"));
          // Share… lists the sets with text, and the Sort menu is the rules'
          assert.equal(await text(imkt.locator(".mk-sort")), w("Most used"));
          await imkt.locator(".lib-mktshare").click();
          const ismenu = page.locator(".proto-menu.lib-sharemenu");
          await ismenu.waitFor();
          assert.equal(await ismenu.locator(".pm-item").count(), 1);
          await ismenu.locator(".pm-item").click();
          const isheet = page.locator("#modal .lib-share");
          await isheet.waitFor();
          await settled(page);
          await isheet.locator(".bar button", { hasText: w("Cancel") }).click();
          await isheet.waitFor({ state: "detached" });
          const rcard = imkt.locator(".lib-mktcard").filter({ hasText: "Reviewer" });
          await rcard.waitFor();
          assert.equal(await rcard.locator(".mk-installs").getAttribute("title"), w("used by 1"));
          posts.length = 0;
          await rcard.locator(".mk-add").click();
          // added as a set of its own, opened on the tab, the market closed
          await v.locator(".lib-set.open").filter({ hasText: "Reviewer" }).waitFor();
          assert.equal(await imkt.count(), 0);
          assert.deepEqual(asked("instructions/from-market").map((p) => p.body), [{ id: REVIEW }]);
          // an open set with text can be shared
          await v.locator(".lib-setshare").first().waitFor();
          // the market again: the card says it is here
          await idoor.click();
          await imkt.locator(".lib-mktcard .mk-have", { hasText: w("Imported as {name}", { name: "Reviewer" }) }).waitFor();
          assert.deepEqual(await sideways(page), [], "sideways scroll in the instructions market at 420");
          assert.deepEqual(errors, []);
          await ctx.close();
        }

        // ---- a magpie://instructions link, 1100 wide ----
        {
          const { ctx, page } = await open(1100, "rules", `/?view=library&libshared=instructions:${REVIEW}`);
          const sheet = page.locator("#modal .lib-mktsheet");
          await sheet.waitFor();
          await page.waitForFunction(() => document.querySelector("#modal .lib-mktmd"));
          // markdown drawn: a heading, a list, bold; what looks like HTML kept as words
          assert.deepEqual(await sheet.locator(".lib-mktmd").evaluate((e) => [e.querySelector("h4")?.textContent, [...e.querySelectorAll("li")].map((l) => l.textContent), e.querySelector("li strong")?.textContent]),
            ["Review", ["like a peer", "keep <Button> as written"], "peer"]);
          // #10981: sub-rules appear beside Main rule in the market preview sheet
          const tabs = sheet.locator(".lib-mktsubs .lib-subtab");
          assert.equal(await tabs.count(), 3, "Main rule + 2 sub-rules in preview");
          assert.deepEqual(await tabs.allTextContents(), [w("Main rule"), "guides/testing", "style"]);
          assert.equal(await tabs.nth(0).getAttribute("aria-selected"), "true");
          await tabs.nth(1).click();
          assert.equal(await tabs.nth(1).getAttribute("aria-selected"), "true");
          assert.match(await text(sheet.locator(".lib-mktmd")), /Run go test -race and keep <Input> literal\./);
          await tabs.nth(2).click();
          assert.equal(await text(sheet.locator(".lib-mktmd")), "Keep names short.");
          await tabs.nth(0).click();
          assert.equal(await tabs.nth(0).getAttribute("aria-selected"), "true");
          await page.locator('#view-library .lib-mkt[data-libmkt="instructions"]').waitFor();
          assert.equal(await page.evaluate(() => new URLSearchParams(location.search).get("libshared")), null, "the link kept on the address");
          await settled(page);
          assert.deepEqual(await sideways(page), [], "sideways scroll in a linked item's sheet at 1100");
          await sheet.locator(".bar button", { hasText: w("Cancel") }).click();
          await sheet.waitFor({ state: "detached" });
          assert.deepEqual(await sideways(page), [], "sideways scroll in the market at 1100");
          assert.deepEqual(errors, []);
          await ctx.close();
        }
      });
    }
  });
}
