// Run with Node's test runner and Playwright on the module path; see README.md.
// LockUrLep on X: Discover's skills were searched on skills.sh only. One
// search now asks GitHub too, shows a repository's stars, and reads an
// address typed in it, as Find skills did in the library's part before.
// GitHub is asked beside skills.sh and waited for only briefly: what it finds
// later goes under the cards already there, and moves none of them. A folder's
// path is sent to neither. Both engines, 1100 and 420 points.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/tester";
const listed = [
  { id: "mattpocock/skills/tdd", name: "tdd", source: "mattpocock/skills", skillId: "tdd", installs: 3000, icon: "" },
  { id: "mattpocock/skills/grill-me", name: "grill-me", source: "mattpocock/skills", skillId: "grill-me", installs: 2000, icon: "" },
  { id: "zeta/tools/review", name: "review", source: "zeta/tools", skillId: "review", installs: 9000, icon: "" },
  { id: "omega/lint/lint", name: "lint", source: "omega/lint", skillId: "lint", installs: 100, icon: "" },
];
const repos = [
  { repo: "acme/review-skills", stars: 4200, about: "Reviews a pull request.", icon: "" },
  { repo: "MattPocock/skills", stars: 100000, about: "Skills for real engineers.", icon: "" },
  { repo: "tiny/review", stars: 3, icon: "" },
];
const LISTED = ["repo:mattpocock/skills", "zeta/tools/review", "omega/lint/lint"];
// one of GitHub's after every two of skills.sh's
const FOUND = ["repo:mattpocock/skills", "zeta/tools/review", "repo:acme/review-skills", "omega/lint/lint", "repo:tiny/review"];
const LATE = [...LISTED, "repo:acme/review-skills", "repo:tiny/review"];
const BY_STARS = ["repo:mattpocock/skills", "repo:acme/review-skills", "repo:tiny/review", "zeta/tools/review", "omega/lint/lint"];
const words = {
  en: { sorts: ["Suggested", "Most installed", "Most stars"], stars: "4,200 stars on GitHub", limited: /GitHub's search didn't answer \(GitHub takes only a few searches a minute/, at: "Find skills reads what is at ~/my skills.", todiscover: "Discover" },
  zh: { sorts: ["推荐", "安装最多", "Star 最多"], stars: "GitHub 上 4,200 个 Star", limited: /GitHub 的搜索这次没有响应（GitHub 每分钟只接受几次搜索/, at: "点「查找技能」读取 ~/my skills 里的技能。", todiscover: "发现" },
  de: { sorts: ["Vorgeschlagen", "Meiste Installationen", "Meiste Sterne"], todiscover: null },
};

function serve(lang, st) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    const library = () => ({
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
      instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    });
    if (url.pathname === "/api/library") return json(library());
    if (url.pathname === "/api/library/market/skills") { st.list.push(url.searchParams.get("q")); return json({ items: structuredClone(listed), ...(st.down ? { error: "skills.sh: " + st.down, failed: "skills.sh", cause: st.down } : {}) }); }
    if (url.pathname === "/api/library/market/skill-repos") {
      st.github.push(url.searchParams.get("q"));
      await st.gate;
      return json(st.limited ? { items: [], error: "GitHub: " + st.limited, failed: "GitHub", cause: st.limited } : { items: structuredClone(repos) });
    }
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/skills/probe") {
      const { source } = route.request().postDataJSON();
      st.probed.push(source);
      await st.probeGate;
      return json({ source, kind: "github", candidates: [{ name: "review-pr", path: "skills/review-pr", description: "Reviews a pull request." }] });
    }
    if (url.pathname === "/api/library/skills/install") {
      st.installs.push(route.request().postDataJSON());
      return json({ ...library(), result: { added: ["review-pr"] } });
    }
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}
const gate = () => { let open; const p = new Promise((ok) => { open = ok; }); return [p, open]; };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: Discover searches GitHub too`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, part = "discover") => {
      const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(15000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const st = { list: [], github: [], probed: [], installs: [] };
      await page.route("**/*", serve(lang, st));
      await context.addInitScript((p) => { try { localStorage.setItem("magpie.libTab", "skills"); if (!localStorage.getItem("magpie.skillPart")) localStorage.setItem("magpie.skillPart", p); } catch {} }, part);
      await page.goto("http://magpie.test/?view=library");
      const box = page.locator('#view-library .mk[data-market="skills"]');
      return {
        page, st, box, field: page.locator('#view-library input[data-lib="market-skills"]'),
        card: (id) => box.locator(`.mk-card[data-id="${id}"]`),
        order: () => box.locator(".mk-card").evaluateAll((cs) => cs.map((c) => c.dataset.id)),
        until: async (ok, what) => {
          for (const end = Date.now() + 15000; !ok(); await page.waitForTimeout(20)) assert.ok(Date.now() < end, "not within 15s: " + what);
        },
        done: async () => {
          assert.deepEqual(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, "nothing scrolls sideways");
          assert.deepEqual(errors, []);
          await context.close();
        },
      };
    };

    for (const lang of ["en", "zh", "de"]) for (const width of [1100, 420]) {
      const w = words[lang];
      await t.test(`a word: GitHub's repositories and stars, ${lang} at ${width}px`, async () => {
        const { page, st, box, field, card, order, done } = await open(lang, width);
        await card("zeta/tools/review").waitFor();
        assert.deepEqual(st.github, [], "nothing typed asks GitHub nothing");
        assert.deepEqual(await page.locator("#view-library .mk-stars").count(), 0);
        await field.fill("review");
        await card("repo:tiny/review").waitFor();
        // the repository both have is one card
        assert.deepEqual(await order(), FOUND);
        assert.deepEqual(st.github, ["review"]);
        assert.equal((await card("repo:acme/review-skills").locator(".mk-stars").textContent()).trim(), "4.2K");
        assert.equal((await card("repo:mattpocock/skills").locator(".mk-stars").textContent()).trim(), "100K");
        assert.equal(await card("zeta/tools/review").locator(".mk-stars").count(), 0, "stars nobody told aren't shown");
        assert.equal((await card("repo:acme/review-skills").locator(".mk-count").textContent()).trim(), "GitHub");
        if (w.stars) assert.equal(await card("repo:acme/review-skills").locator(".mk-stars").getAttribute("title"), w.stars);

        const sort = box.locator(".row-head .mk-sort"), menu = page.locator(".proto-menu.pm-sortmenu");
        await sort.click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), w.sorts);
        await menu.locator(".pm-item", { hasText: w.sorts[2] }).click();
        await menu.waitFor({ state: "detached" });
        assert.deepEqual(await order(), BY_STARS);

        // a card of GitHub's opens on what the repository holds
        await card("repo:acme/review-skills").locator(".mk-add").click();
        await page.locator("#modal", { hasText: "review-pr" }).waitFor();
        assert.deepEqual(st.probed, ["acme/review-skills"]);
        await done();
      });
    }

    await t.test("GitHub's late answer goes under the cards and moves none", async () => {
      const { page, st, field, card, order, until, done } = await open("en", 1100);
      await card("zeta/tools/review").waitFor();
      let let_;
      [st.gate, let_] = gate();
      await field.fill("review");
      // the words' own answer, not the list from before drawn under them
      await until(() => st.list.includes("review"), "skills.sh asked for the word");
      await page.locator('#view-library .mk[data-market="skills"]:not(.loading)').waitFor();
      assert.deepEqual(await order(), LISTED, "the list doesn't wait for GitHub");
      // settled first: a card comes in from 2px lower
      const settled = () => page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running" || a.effect.getTiming().iterations === Infinity));
      await settled();
      const before = await card("zeta/tools/review").boundingBox();
      await page.evaluate(() => document.querySelectorAll("#view-library .mk-card").forEach((c) => { c.shownBefore = true; }));
      let_();
      await card("repo:tiny/review").waitFor();
      assert.deepEqual(await order(), LATE);
      assert.deepEqual(await card("zeta/tools/review").boundingBox(), before);
      // the very cards that were there, not new ones that fade in again
      assert.deepEqual(await page.$$eval("#view-library .mk-card", (cs) => cs.map((c) => !!c.shownBefore)), LATE.map((_, i) => i < LISTED.length));
      assert.equal(await card("repo:mattpocock/skills").locator(".mk-foot .mk-stars").getAttribute("title"), "100,000 stars on GitHub");
      await card("repo:mattpocock/skills").click();
      await page.locator("#modal", { hasText: "100K stars" }).waitFor();
      await done();
    });

    await t.test("a word typed over at once asks GitHub nothing", async () => {
      const { st, field, card, done } = await open("en", 1100);
      await card("zeta/tools/review").waitFor();
      await field.evaluate((f) => {
        for (const q of ["rev", "review"]) {
          f.value = q;
          f.dispatchEvent(new InputEvent("input", { bubbles: true }));
          f.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
        }
      });
      await card("repo:tiny/review").waitFor();
      assert.deepEqual([st.list.slice(-2), st.github], [["rev", "review"], ["review"]]);
      await done();
    });

    await t.test("skills.sh not answering stays said once, over the cards, when GitHub's come late", async () => {
      const { page, st, field, card, order, done } = await open("en", 1100);
      await card("zeta/tools/review").waitFor();
      let let_;
      [st.gate, let_] = gate();
      st.down = "HTTP 503";
      await field.fill("review");
      const said = page.locator("#view-library .mk-grid > .mk-partial");
      await said.filter({ hasText: "so these are only the matches among magpie's picks" }).waitFor();
      let_();
      await card("repo:tiny/review").waitFor();
      assert.deepEqual(await order(), LATE);
      assert.deepEqual(await said.allTextContents(), ["skills.sh's search didn't answer (HTTP 503), so most of its matches are missing here."]);
      assert.ok(await page.$eval("#view-library .mk-grid", (g) => g.firstElementChild.matches(".mk-partial")), "over the cards");
      await done();
    });

    for (const lang of ["en", "zh"]) await t.test(`GitHub not answering is said over skills.sh's, ${lang}`, async () => {
      const { page, st, field, card, order, done } = await open(lang, 420);
      await card("zeta/tools/review").waitFor();
      st.limited = "GitHub takes only a few searches a minute; try again in a minute";
      await field.fill("review");
      const line = page.locator("#view-library .mk-partial");
      await line.waitFor();
      assert.match(await line.textContent(), words[lang].limited);
      assert.deepEqual(await order(), LISTED);
      await done();
    });

    for (const width of [1100, 420]) await t.test(`an address is read there, and installed, at ${width}px`, async () => {
      const { page, st, field, card, until, done } = await open("en", width);
      await card("zeta/tools/review").waitFor();
      const find = page.locator('#view-library [data-lib="find-skills"]');
      assert.equal(await find.isVisible(), false, "no address, nothing to read");
      await field.fill("https://github.com/acme/review-skills");
      await find.waitFor();
      const box = await find.evaluate((b) => {
        const i = b.getBoundingClientRect(), o = b.parentElement.getBoundingClientRect();
        const x = i.left + i.width / 2, hit = (y) => document.elementFromPoint(x, y) === b;
        return { within: i.top >= o.top && i.bottom <= o.bottom && i.right <= o.right, reach: hit(i.top - 7) && hit(i.bottom + 7) };
      });
      assert.equal(box.within, true, "the button is inside its field");
      if (width < 760) assert.equal(box.reach, true, "and is as easy to touch as any");
      // the search over, GitHub would have been asked by now
      await until(() => st.list.includes("acme/review-skills"), "skills.sh asked for the repository");
      await page.locator('#view-library .mk[data-market="skills"]:not(.loading)').waitFor();
      assert.deepEqual(st.github, [], "an address isn't words to search GitHub for");
      await find.click();
      const pick = page.locator("#view-library .lib-probe .lib-pick", { hasText: "review-pr" });
      await pick.waitFor();
      assert.deepEqual(st.probed, ["https://github.com/acme/review-skills"]);
      await page.locator("#view-library .lib-probefoot button.primary").click();
      await page.locator("#view-library .lib-probe").waitFor({ state: "detached" });
      assert.equal(st.installs.length, 1);
      assert.equal(st.installs[0].source, "https://github.com/acme/review-skills");
      await done();
    });

    await t.test("words typed over an address let go of what was read", async () => {
      const { page, st, field, card, done } = await open("en", 1100);
      await card("zeta/tools/review").waitFor();
      let let_;
      [st.probeGate, let_] = gate();
      await field.fill("acme/review-skills");
      await field.press("Enter");
      await page.locator("#view-library .lib-dlbox").waitFor();
      await field.fill("review");
      await page.locator("#view-library .lib-dlbox").waitFor({ state: "hidden" });
      let_();
      await card("repo:tiny/review").waitFor();
      assert.equal(await page.locator("#view-library .lib-probe .lib-pick").count(), 0, "the late answer isn't shown");
      await done();
    });

    await t.test("another address over one still being read is the one read", async () => {
      const { page, st, field, card, until, done } = await open("en", 1100);
      await card("zeta/tools/review").waitFor();
      let let_;
      [st.probeGate, let_] = gate();
      await field.fill("acme/review-skills");
      await field.press("Enter");
      await page.locator("#view-library .lib-dlbox").waitFor();
      await field.evaluate((f) => {
        f.value = "acme/other-skills";
        f.dispatchEvent(new InputEvent("input", { bubbles: true }));
        f.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
      });
      await until(() => st.probed.length === 2, "the second address read");
      assert.equal(await page.locator("#view-library .lib-dlbox").count(), 1, "giving the first up leaves the second's progress shown");
      let_();
      await page.locator("#view-library .lib-probe .lib-pick", { hasText: "review-pr" }).waitFor();
      assert.deepEqual(st.probed, ["acme/review-skills", "acme/other-skills"]);
      await done();
    });

    for (const lang of ["en", "zh"]) await t.test(`a folder's path is sent to no list, ${lang}`, async () => {
      const { page, st, field, card, done } = await open(lang, 420);
      await card("zeta/tools/review").waitFor();
      const before = st.list.length;
      await field.fill("~/my skills");
      await page.locator("#view-library .mk-msg", { hasText: words[lang].at }).waitFor();
      assert.deepEqual([st.list.slice(before), st.github], [[], []]);
      await done();
    });

    for (const lang of ["en", "zh"]) await t.test(`an empty library leads to Discover, ${lang}`, async () => {
      const { page, field, done } = await open(lang, 420, "library");
      const go = page.locator("#view-library .lib-todiscover");
      await go.waitFor();
      assert.equal((await go.textContent()).trim(), words[lang].todiscover);
      assert.equal(await page.locator('#view-library [data-lib="new-skill"]').isVisible(), true);
      await go.click();
      await field.waitFor();
      await done();
    });
  });
}
