// Run with Node's test runner and Playwright on the module path; see README.md.
// 629911dw on X: Claude Code had its own aside-browser in ~/.claude/skills,
// and the library another aside-browser, not given to Claude Code. With
// Claude Code picked, "In your agents" didn't list Claude Code's own: a
// name the library has was left out of it. Lighting Claude Code's chip on
// the library's row only warned, with no way to keep its own or take the
// library's. Now its own is listed there (sameNameSkills), saying it isn't
// the library's, with Use the library's (and Keep Claude Code's while the
// library's is given to it); and lighting the chip asks first: Keep posts
// nothing, Use the library's posts skills/use-library-all (its own set
// aside with the backups). An agent with no skill of its own by the name is
// given it at once, as before. The library's rows are the Skills tab's "In
// the library" part, the agents' own its "In your agents" part: the test
// picks Claude Code over the library's list, then opens the other part by
// its segment. Chromium and WebKit, 980px and 420px, en,
// zh, zh-TW, ja and de; no click moves the page. No backend: the API is
// faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/me";
const OWN = `${HOME}/.claude/skills/aside-browser`;
const agent = (id, name) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const lib = (s) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [agent("claude", "Claude Code"), agent("codex", "Codex"), agent("gemini", "Gemini CLI")],
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: s.found || [], problems: [],
  skills: [
    { name: "aside-browser", description: "The library's", kind: "local", agents: s.given },
    { name: "notes", description: "Notes", kind: "local", agents: ["claude"] },
  ],
  sameNameSkills: s.own ? [{ name: "aside-browser", description: "Mine", agents: ["claude"], given: s.given.filter((id) => id === "claude"), path: OWN }] : undefined,
});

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
    // the page's own ask for the descriptions in its language, not the
    // test's
    if (url.pathname === "/api/library/market/translate") return json({ texts: [] });
    if (url.pathname.startsWith("/api/library/") && req.method() === "POST" && !url.pathname.endsWith("/reveal")) {
      const body = req.postDataJSON(), what = url.pathname.replace("/api/library/", "");
      posts.push({ what, body });
      // as UseLibrarySkills and KeepAgentSkills answer: its own set aside
      // and the library's ticked, or the library's taken off it
      if (what === "skills/use-library-all") { state.own = false; state.given = [...new Set([...state.given, ...Object.keys(body.own)])]; }
      if (what === "skills/keep-own-all") state.given = state.given.filter((id) => !(id in body.own));
      if (what === "skills/agents") state.given = body.agents;
      return json({ ...lib(state), result: { changed: ["claude"], problems: [] } });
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

// the posts are the test's, not the page's: waited on here, up to 5s
const until = async (f) => { for (let i = 0; i < 200 && !f(); i++) await new Promise((r) => setTimeout(r, 25)); assert.ok(f(), "nothing was posted"); };
const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));
// A row's chips sit stacked like a hand of cards and fan out under the
// pointer, Claude Code's sliding furthest. Measured stacked, its middle is
// another chip's once the hand has fanned, so a press that comes late (a
// loaded runner) missed it and no sheet came (#9181). As a reader's hand
// does: the pointer comes to the chip, the hand fans out until nothing
// moves and the chip is the one under its own middle, and it is pressed
// there.
const press = async (page, chip) => {
  const a = await chip.boundingBox();
  await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2);
  await page.waitForFunction((x) => {
    const r = x.getBoundingClientRect();
    return !x.getAnimations().length && document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2)?.closest(".lib-ag") === x;
  }, await chip.elementHandle());
  const b = await chip.boundingBox();
  await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
};
const langs = process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an agent's own skill by a library skill's name", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    I18N = strings().I18N;
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    // part: the Skills tab's part it opens on, the library's list or the
    // agents' own
    const open = async (lang, width, state, posts, part = "library") => {
      const ctx = await browser.newContext({ viewport: { width, height: 760 } });
      await ctx.addInitScript((part) => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", part); } catch {} }, part);
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, state, posts));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator(part === "found" ? "#view-library .lib-found" : "#view-library .lib-skill").first().waitFor();
      return page;
    };
    const wide = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

    for (const lang of langs) for (const width of [980, 420]) {
      const own = tr(lang, "Keep {agent}'s", { agent: "Claude Code" }), use = tr(lang, "Use the library's"), cmp = tr(lang, "Compare");
      const used = tr(lang, "{agent} has the library's {name} now; its own is kept with the backups", { agent: "Claude Code", name: "aside-browser" });

      await t.test(`${lang} ${width}: Claude Code picked lists its own, and Use the library's sets it aside`, async () => {
        const posts = [], state = { own: true, given: ["codex"] };
        const page = await open(lang, width, state, posts);
        const v = page.locator("#view-library");
        const pick = v.locator(".lib-skillshead .lib-skillagent");
        await pick.click();
        const menu = page.locator(".lib-agentmenu");
        await menu.waitFor();
        // notes, and its own aside-browser: the library's isn't Claude Code's
        assert.deepEqual(await menu.locator(".pm-item", { hasText: "Claude Code" }).locator(".pm-note").textContent(), "2");
        await menu.locator(".pm-item", { hasText: "Claude Code" }).click();
        await menu.waitFor({ state: "detached" });
        await v.locator(".lib-skillagent.set").waitFor();
        assert.equal(await v.locator(".lib-skill").filter({ has: page.locator(".name", { hasText: /^aside-browser/ }) }).count(), 0, "the library's isn't Claude Code's");
        assert.equal(await v.locator(".lib-samename").count(), 0, "the agents' own beside the library's list");
        // its own is in the tab's In your agents part
        const found = v.locator('.lib-skillparts .opt[data-seg="found"]');
        assert.equal((await found.textContent()).startsWith(tr(lang, "In your agents")), true, await found.textContent());
        await found.click();
        await v.locator('.lib-skillparts .opt[data-seg="found"][aria-pressed="true"]').waitFor();
        const row = v.locator(".lib-samename");
        await row.waitFor();
        assert.equal(await row.count(), 1);
        assert.equal((await row.locator(".who > .name").textContent()).trim(), "aside-browser");
        assert.equal(await row.locator(".who > .sub").textContent(), "Mine");
        assert.equal(await row.locator(".lib-tag").textContent(), tr(lang, "not the library's"));
        assert.match(await row.locator(".lib-src").textContent(), /aside-browser/);
        // not given the library's: nothing to keep it from, only Use (and
        // Compare, #9872)
        assert.deepEqual(await row.locator("button.action").allTextContents(), [cmp, use]);
        assert.ok((await wide(page)) <= 0, "the page runs off sideways");
        assert.equal(await v.locator(".lib-skill").count(), 0, "the library's list beside the agents' own");
        await row.getByRole("button", { name: use, exact: true }).click();
        await page.locator("#status").filter({ hasText: used }).waitFor();
        assert.deepEqual(posts, [{ what: "skills/use-library-all", body: { own: { claude: ["aside-browser"] } } }]);
        await row.waitFor({ state: "detached" });
        // Claude Code has the library's now, listed as its: with nothing of
        // the agents' own left, the tab is back on the library's list
        await v.locator('.lib-skillparts .opt[data-seg="library"][aria-pressed="true"]').waitFor();
        assert.equal(await v.locator('.lib-skillparts .opt[data-seg="found"]').count(), 0);
        await v.locator(".lib-skill").filter({ has: page.locator(".name", { hasText: /^aside-browser/ }) }).waitFor();
        await page.context().close();
      });

      await t.test(`${lang} ${width}: given the library's, Keep Claude Code's takes it off`, async () => {
        const posts = [], state = { own: true, given: ["codex", "claude"] };
        const page = await open(lang, width, state, posts, "found");
        const row = page.locator("#view-library .lib-samename");
        await row.waitFor();
        assert.deepEqual(await row.locator("button.action").allTextContents(), [cmp, use, own]);
        await row.getByRole("button", { name: own, exact: true }).click();
        await page.locator("#status").filter({ hasText: tr(lang, "{agent} keeps its own {name}", { agent: "Claude Code", name: "aside-browser" }) }).waitFor();
        assert.deepEqual(posts, [{ what: "skills/keep-own-all", body: { own: { claude: ["aside-browser"] } } }]);
        // still listed, its own, now with Use alone
        await row.locator("button.action", { hasText: own }).waitFor({ state: "detached" });
        assert.deepEqual(await row.locator("button.action").allTextContents(), [cmp, use]);
        await page.context().close();
      });

      await t.test(`${lang} ${width}: its card stands apart from the other found skills'`, async () => {
        const found = [{ name: "weather", description: "The weather", path: `${HOME}/.claude/skills/weather`, agents: ["claude"] }];
        const page = await open(lang, width, { own: true, given: ["codex"], found }, [], "found");
        const own = page.locator("#view-library .lib-samename"), other = page.locator("#view-library .lib-found:not(.lib-samename)");
        await own.waitFor();
        assert.equal(await other.count(), 1);
        const card = (row) => row.evaluate((e) => { const r = e.closest(".lib-list").getBoundingClientRect(); return [r.top, r.bottom]; });
        const [a, b] = [await card(other), await card(own)].sort((x, y) => x[0] - y[0]);
        assert.ok(b[0] - a[1] >= 8, `${b[0] - a[1]}px between the two cards`);
        await page.context().close();
      });

      for (const which of ["keep", "use"]) {
        await t.test(`${lang} ${width}: lighting Claude Code's chip asks first, then ${which}`, async () => {
          const posts = [], state = { own: true, given: ["codex"] };
          const page = await open(lang, width, state, posts);
          const skillRow = page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: /^aside-browser/ }) });
          const chip = skillRow.locator('.lib-agents .lib-ag[data-agent="claude"]');
          assert.doesNotMatch(await chip.getAttribute("class"), /\bon\b/);
          // The library can replace this row while a scroll waits for stability
          await chip.evaluate((el) => el.scrollIntoView({ block: "nearest", inline: "nearest", behavior: "instant" }));
          const before = await scrolled(page);
          await press(page, chip);
          const sheet = page.locator("#modal .lib-ownask");
          await sheet.waitFor();
          assert.equal(await sheet.locator(".ehead b").textContent(), tr(lang, "{agents} has its own {name}", { agents: "Claude Code", name: "aside-browser" }));
          assert.match(await sheet.locator(".lib-src").textContent(), /aside-browser/);
          assert.deepEqual(await sheet.locator(".bar button").allTextContents(), [own, use]);
          // nothing is written before the choice, the chip not lit
          assert.deepEqual(posts, []);
          assert.doesNotMatch(await chip.getAttribute("class"), /\bon\b/);
          if (which === "keep") {
            await sheet.getByRole("button", { name: own, exact: true }).click();
            await sheet.waitFor({ state: "detached" });
            assert.deepEqual(posts, []);
            assert.doesNotMatch(await chip.getAttribute("class"), /\bon\b/);
          } else {
            await sheet.getByRole("button", { name: use, exact: true }).click();
            await page.locator("#status").filter({ hasText: used }).waitFor();
            await sheet.waitFor({ state: "detached" });
            assert.deepEqual(posts, [{ what: "skills/use-library-all", body: { own: { claude: ["aside-browser"] } } }]);
            await page.locator('#view-library .lib-skill .lib-agents .lib-ag.on[data-agent="claude"]').first().waitFor();
          }
          assert.equal(await scrolled(page), before, "the click scrolled the page");
          await page.context().close();
        });
      }

      await t.test(`${lang} ${width}: an agent with none of its own is given it at once`, async () => {
        const posts = [], state = { own: true, given: ["codex"] };
        const page = await open(lang, width, state, posts);
        const skillRow = page.locator("#view-library .lib-skill").filter({ has: page.locator(".name", { hasText: /^aside-browser/ }) });
        await skillRow.locator('.lib-agents .lib-ag[data-agent="gemini"]').click({ force: true });
        await until(() => posts.length);
        assert.equal(await page.locator("#modal .lib-ownask").count(), 0);
        assert.deepEqual(posts.map((p) => p.what), ["skills/agents"]);
        assert.deepEqual(posts[0].body, { name: "aside-browser", agents: ["codex", "gemini"] });
        await page.context().close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
