// Run with Node's test runner and Playwright on the module path; see README.md.
// #9872 (IceCodeNew): Claude Code has its own aside-browser, the library
// another, given to Claude Code too. Switched on the first time, Update by
// themselves lists it (the library's and Claude Code's, each with its
// place and time) and asks how it is settled from now on: Keep, Use the
// library's or Ask each time, posted before the switch; closed, nothing is
// posted and the switch stays off. The way is under Advanced (the Skill
// router part's), in the app's own menu; Use the library's picked there
// with one in the way asks first. Kept, the row (In your agents) says the
// library's is newer, and the list lights the chip without asking.
// Compare shows both copies with their times, what differs, and posts the
// one used. Chromium and WebKit, 980px and 420px, en, zh,
// zh-TW, ja and de; no click moves the page. No backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/ice";
const OWN = `${HOME}/.claude/skills/aside-browser`;
const LIB = `${HOME}/.magpie/library/skills/aside-browser`;
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (s) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], problems: [],
  autoUpdateSkills: s.on, skillOwnWay: s.way,
  skills: [
    { name: "aside-browser", description: "The library's", kind: "local", agents: s.given },
    { name: "notes", description: "Notes", kind: "local", agents: ["codex"] },
  ],
  sameNameSkills: s.own ? [{
    name: "aside-browser", description: "Mine", agents: ["claude"], given: s.given.filter((id) => id === "claude"), path: OWN,
    changed: "2026-12-01T08:00:00Z", libChanged: "2026-12-10T08:00:00Z", libPath: LIB,
  }] : [],
});
const DIFF = [{ path: "SKILL.md", lines: [{ op: " ", text: "---" }, { op: "-", text: "description: The library's" }, { op: "+", text: "description: Mine" }, { op: " ", text: "---" }] }];

let I18N;
function tr(lang, key, vars = {}) {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
}

function server(lang, state, posts) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/library") return json(lib(state));
    // the list's own ask for its descriptions in the page's language
    if (url.pathname === "/api/library/market/translate") return json({ texts: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      if (what === "skills/diff") return json(DIFF);
      // as SetSkillOwnWay, SetAutoUpdateSkills and PickSkillCopy answer:
      // the library's way settles every one in the way at once
      if (what === "skills/own-way") { state.way = body.how; if (body.how === "library") state.own = false; }
      if (what === "skills/auto-update") state.on = body.on;
      if (what === "skills/pick-copy") state.own = false;
      if (what === "skills/agents") state.given = body.agents;
      return json({ ...lib(state), result: { changed: ["claude"], problems: [], updated: [] } });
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

const until = async (f) => { for (let i = 0; i < 200 && !f(); i++) await new Promise((r) => setTimeout(r, 25)); assert.ok(f(), "nothing was posted"); };
const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": how an agent's own skill by a library skill's name is settled", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    // the Skills tab's part: Advanced is the router part's, a skill by an
    // agent's own one's name In your agents', the list the library part's
    const open = async (lang, width, state, posts, part = "router") => {
      const ctx = await browser.newContext({ viewport: { width, height: 760 } });
      await ctx.addInitScript((part) => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", part); } catch {} }, part);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, state, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator({ router: "#view-library .lib-skillrouter", found: "#view-library .lib-foundhead" }[part] || "#view-library .lib-skill").first().waitFor();
      return page;
    };
    const wide = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    // a box inside the window, sideways
    const settle = (page) => page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity).map((a) => a.finished.catch(() => {}))));
    // measured once it has grown in from what opened it
    const fits = async (page, loc, width, what) => {
      await settle(page);
      const b = await loc.boundingBox();
      assert.ok(b && b.x >= 0 && b.x + b.width <= width + 0.5, `${what} runs out of the window: ${JSON.stringify(b)}`);
    };
    const advanced = async (page) => {
      const more = page.locator("#view-library .lib-skillmore");
      await more.waitFor({ state: "attached" });
      if (!(await more.evaluate((d) => d.open))) await more.locator("> summary").click();
      return more;
    };

    for (const lang of langs) for (const width of [980, 420]) {
      const ways = { keep: tr(lang, "Keep the agent's own"), library: tr(lang, "Use the library's"), ask: tr(lang, "Ask each time") };
      const label = tr(lang, "When an agent has its own by the same name");
      const autoOn = tr(lang, "Skills update by themselves now");

      for (const way of ["keep", "library", "ask", "closed"]) {
        await t.test(`${lang} ${width}: switched on the first time, it asks, then ${way}`, async () => {
          const posts = [], state = { on: false, way: undefined, own: true, given: ["codex", "claude"] };
          const page = await open(lang, width, state, posts);
          const more = await advanced(page);
          const row = more.locator(".lib-ownway");
          await row.waitFor();
          assert.equal(await row.locator(".label").textContent(), label);
          assert.equal((await row.locator(".lib-ownwaypick").textContent()).trim(), ways.ask);
          await fits(page, row, width, "the way's row");
          const sw = more.locator('.lib-skillauto [role="switch"]');
          // scrolled to by the reader's wheel: a scroll the reader didn't
          // make is put back (app.js's backToReader)
          await page.mouse.move(width / 2, 380);
          for (let i = 0; i < 40; i++) {
            const r = await sw.boundingBox();
            if (r && r.y > 80 && r.y + r.height < 600) break;
            await page.mouse.wheel(0, 120);
            await page.waitForTimeout(50);
          }
          const a = await sw.boundingBox();
          await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
          await page.waitForFunction((x) => {
            const r = x.getBoundingClientRect();
            return document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest('[role="switch"]') === x;
          }, await sw.elementHandle());
          const before = await scrolled(page);
          const b = await sw.boundingBox();
          await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
          const sheet = page.locator("#modal .lib-ownwayask");
          await sheet.waitFor();
          assert.equal(await sheet.locator(".ehead b").textContent(), tr(lang, "{agents} has its own {name}", { agents: "Claude Code", name: "aside-browser" }));
          // both sources, each with its place and time
          const copy = sheet.locator(".lib-owncopy");
          assert.equal(await copy.locator("> b").textContent(), "aside-browser");
          const srcs = copy.locator(".lib-src");
          assert.equal(await srcs.count(), 2);
          assert.equal(await srcs.nth(0).locator(".lib-copywho").textContent(), tr(lang, "Library"));
          assert.equal(await srcs.nth(0).locator(".lib-path").textContent(), "~/.magpie/library/skills/aside-browser");
          assert.equal(await srcs.nth(1).locator(".lib-copywho").textContent(), "Claude Code");
          assert.equal(await srcs.nth(1).locator(".lib-path").textContent(), "~/.claude/skills/aside-browser");
          for (const when of await srcs.locator(".lib-when").allTextContents()) assert.match(when, /2026/);
          assert.equal(await sheet.locator(".lib-confirm").count(), 3);
          assert.deepEqual(await sheet.locator(".bar button").allTextContents(), [ways.ask, ways.library, ways.keep]);
          await fits(page, sheet, width, "the sheet");
          assert.deepEqual(posts, [], "posted before the choice");
          if (way === "closed") {
            await page.keyboard.press("Escape");
            await sheet.waitFor({ state: "detached" });
            assert.deepEqual(posts, []);
            assert.equal(await sw.getAttribute("aria-checked"), "false");
          } else {
            await sheet.getByRole("button", { name: ways[way], exact: true }).click();
            await page.locator("#status").filter({ hasText: autoOn }).waitFor();
            await sheet.waitFor({ state: "detached" });
            assert.deepEqual(posts, [{ what: "skills/own-way", body: { how: way } }, { what: "skills/auto-update", body: { on: true } }]);
            assert.equal(await more.locator('.lib-skillauto [role="switch"]').getAttribute("aria-checked"), "true");
            assert.equal((await more.locator(".lib-ownwaypick").textContent()).trim(), ways[way]);
          }
          // Choosing "Use the library's" removes the sameNameSkills conflict card,
          // shrinking #view-library's max scrollTop (e.g. 240 -> 238 at en 980px),
          // so the browser clamps scrollTop to scrollHeight - clientHeight (#10815).
          const maxTop = await page.evaluate(() => { const v = document.querySelector("#view-library"); return Math.max(0, v.scrollHeight - v.clientHeight); });
          const want = way === "library"
            ? before.replace(/view:(\d+),0/, (_, n) => `view:${Math.min(Number(n), maxTop)},0`)
            : before;
          assert.equal(await scrolled(page), want, "the click scrolled the page");
          assert.ok((await wide(page)) <= 0, "the page runs off sideways");
          await page.context().close();
        });
      }

      await t.test(`${lang} ${width}: a way chosen, the switch doesn't ask again`, async () => {
        const posts = [], state = { on: false, way: "keep", own: true, given: ["codex", "claude"] };
        const page = await open(lang, width, state, posts);
        const more = await advanced(page);
        await more.locator('.lib-skillauto [role="switch"]').click();
        await page.locator("#status").filter({ hasText: autoOn }).waitFor();
        assert.equal(await page.locator("#modal .lib-ownwayask").count(), 0);
        assert.deepEqual(posts, [{ what: "skills/auto-update", body: { on: true } }]);
        await page.context().close();
      });

      await t.test(`${lang} ${width}: changed in its menu; the library's asks first`, async () => {
        const posts = [], state = { on: true, way: "keep", own: true, given: ["codex", "claude"] };
        const page = await open(lang, width, state, posts);
        const more = await advanced(page);
        const b = more.locator(".lib-ownwaypick");
        await b.click();
        const menu = page.locator(".proto-menu");
        await menu.waitFor();
        assert.equal(await menu.locator(".pm-head").textContent(), label);
        assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [ways.keep, ways.library, ways.ask]);
        assert.equal(await menu.locator(".pm-item.on .pm-name").textContent(), ways.keep);
        await fits(page, menu, width, "the menu");
        await menu.locator(".pm-item", { hasText: ways.library }).click();
        const sheet = page.locator("#modal .lib-ownwayask");
        await sheet.waitFor();
        assert.deepEqual(posts, []);
        assert.equal(await sheet.locator(".lib-confirm").count(), 1);
        assert.deepEqual(await sheet.locator(".bar button").allTextContents(), [tr(lang, "Cancel"), ways.library]);
        await sheet.getByRole("button", { name: ways.library, exact: true }).click();
        await page.locator("#status").filter({ hasText: tr(lang, "Agents get the library's skills in place of their own; theirs are kept with the backups") }).waitFor();
        assert.deepEqual(posts, [{ what: "skills/own-way", body: { how: "library" } }]);
        // nothing in the way now: Ask is picked at once
        await more.locator(".lib-ownwaypick").click();
        await page.locator(".proto-menu .pm-item", { hasText: ways.ask }).click();
        await page.locator("#status").filter({ hasText: tr(lang, "The Library asks about each agent's own skill by a library skill's name") }).waitFor();
        assert.deepEqual(posts.slice(1), [{ what: "skills/own-way", body: { how: "ask" } }]);
        await page.context().close();
      });

      await t.test(`${lang} ${width}: kept, marked newer; Compare shows both and what differs, and uses one`, async () => {
        const posts = [], state = { on: true, way: "keep", own: true, given: ["codex", "claude"] };
        const page = await open(lang, width, state, posts, "found");
        const row = page.locator("#view-library .lib-samename");
        await row.waitFor();
        assert.equal(await row.locator(".lib-tag").textContent(), tr(lang, "the library's is newer"));
        assert.match(await row.locator(".lib-when").textContent(), /2026/);
        assert.ok((await wide(page)) <= 0, "the page runs off sideways");
        // the page's reads done and laid out: a redraw under the click
        // would take the button it landed on
        await page.waitForLoadState("networkidle");
        await settle(page);
        await row.getByRole("button", { name: tr(lang, "Compare"), exact: true }).click();
        const sheet = page.locator("#modal .lib-copies");
        await sheet.waitFor();
        const copies = sheet.locator(".lib-copy");
        assert.equal(await copies.count(), 2);
        assert.equal(await copies.nth(0).locator(".name").textContent(), tr(lang, "Library"));
        assert.equal(await copies.nth(1).locator(".name").textContent(), "Claude Code");
        assert.equal(await copies.nth(1).locator(".lib-path").textContent(), "~/.claude/skills/aside-browser");
        assert.equal(await copies.locator(".lib-when").count(), 2);
        await fits(page, sheet, width, "the sheet");
        const diff = copies.nth(1).getByRole("button", { name: tr(lang, "Differences"), exact: true });
        await diff.click();
        await sheet.locator(".ag-diff-file").waitFor();
        assert.equal(await diff.getAttribute("aria-expanded"), "true");
        assert.equal(await sheet.locator(".ag-diff-path").textContent(), "SKILL.md");
        assert.equal(await sheet.locator(".ag-diff-line.del code").textContent(), "description: The library's");
        assert.equal(await sheet.locator(".ag-diff-line.add code").textContent(), "description: Mine");
        assert.equal(await sheet.locator(".lib-diffkey").textContent(), tr(lang, "− the library's · + {agent}'s", { agent: "Claude Code" }));
        assert.deepEqual(posts, [{ what: "skills/diff", body: { name: "aside-browser", path: OWN } }]);
        await copies.nth(1).getByRole("button", { name: tr(lang, "Use this one"), exact: true }).click();
        await page.locator("#status").filter({ hasText: tr(lang, "{agent}'s {name} is the library's now; the others are kept with the backups", { agent: "Claude Code", name: "aside-browser" }) }).waitFor();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(posts.slice(1), [{ what: "skills/pick-copy", body: { name: "aside-browser", path: OWN } }]);
        await row.waitFor({ state: "detached" });
        await page.context().close();
      });

      await t.test(`${lang} ${width}: kept, a chip lights without asking`, async () => {
        const posts = [], state = { on: true, way: "keep", own: true, given: ["codex"] };
        const page = await open(lang, width, state, posts, "library");
        const skillRow = page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: /^aside-browser/ }) });
        await skillRow.locator('.lib-agents .lib-ag[data-agent="claude"]').click({ force: true });
        await until(() => posts.length);
        assert.equal(await page.locator("#modal .lib-ownask").count(), 0);
        assert.deepEqual(posts, [{ what: "skills/agents", body: { name: "aside-browser", agents: ["codex", "claude"] } }]);
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
