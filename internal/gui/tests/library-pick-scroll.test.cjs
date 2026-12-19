// Run with Node's test runner and Playwright on the module path; see README.md.
// cool_zjy on X: in Library → Discover, a repository's sheet
// (mattpocock/skills, 40 skills), scrolled down its list, a box ticked or
// unticked sent the list back to its first skill. The list stays where
// the reader scrolled it: on a tick, an untick, Select all and Select
// none. Its sibling on the Skills tab, Find skills' list, kept its place
// on a tick but was drawn anew, at its top, on Select all and whenever
// the page was drawn again (a return to the window); it keeps its place
// too. No click moves anything else either. The Skills tab is in parts
// (the owner, 12-20): Discover's sheet on its Discover part, Find skills on
// the library's. English and Chinese, a narrow window, both engines. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS ? path.resolve(process.env.MAGPIE_ASSETS) : path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const names = Array.from({ length: 40 }, (_, i) => `skill-${String(i + 1).padStart(2, "0")}`);
const candidates = names.map((n) => ({ name: n, path: `skills/${n}`, description: `What ${n} does, in a line or two.` }));
const items = names.slice(0, 3).map((n, i) => ({ id: `mattpocock/skills/${n}`, name: n, source: "mattpocock/skills", skillId: n, installs: 1000 - i, icon: "" }));
const words = {
  en: { all: "Select all", none: "Select none", one: "Install 1 skill", n: "Install {n} skills" },
  zh: { all: "全选", none: "全不选", one: "安装 1 个技能", n: "安装 {n} 个技能" },
};

function serve(lang, st) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") {
      st.loads++;
      return json({
        dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups${st.moved ? "-2" : ""}`, home: HOME,
        agents: [
          { id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills` },
          { id: "opencode", name: "OpenCode", icon: "opencode", skills: `${HOME}/.config/opencode/skills` },
        ],
        instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
      });
    }
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(items) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/skills/probe") return json({ source: route.request().postDataJSON().source, kind: "github", candidates: structuredClone(st.candidates || candidates) });
    if (url.pathname === "/api/library/skills/install") {
      st.install = route.request().postDataJSON();
      return json({});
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

async function open(engine, lang, t, st, part = "discover") {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const context = await browser.newContext({ viewport: { width: 420, height: 760 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, st));
  await page.addInitScript((part) => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", part); } catch {} }, part);
  await page.goto("http://magpie.test/?view=library");
  return { page, errors };
}

// every scrolled thing on the page, and where
const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.tagName}:${e.scrollTop},${e.scrollLeft}`)].join(" "));

// the list scrolled to its 30th row, the row in the middle of it, and the
// list in the window: a row out of the window is scrolled to by the click
// itself, which is Playwright's doing, not the page's
async function down(list) {
  await list.scrollIntoViewIfNeeded();
  const top = await list.evaluate((l) => {
    const r = l.querySelectorAll(".lib-pick")[29];
    l.scrollTop = r.offsetTop - l.offsetTop - l.clientHeight / 2;
    return l.scrollTop;
  });
  assert(top > 200, `the list scrolled ${top}px`);
  return top;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const market of [false, true]) {
    test(`${engine}: ${market ? "Discover" : "Find skills"} installs the selected directory`, async (t) => {
      const st = { loads: 0, candidates: [
        { name: names[0], path: `skills/tools/${names[0]}` },
        { name: names[1], path: `skills/tools/${names[1]}` },
        { name: names[2], path: `skills/tools/${names[2]}`, have: true },
        { name: names[3], path: `skills/writing/${names[3]}` },
        { name: names[4], path: names[4] },
      ] };
      const { page, errors } = await open(engine, "en", t, st, market ? "discover" : "library");
      let picker;
      if (market) {
        await page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]').click();
        picker = page.locator("#modal .mk-reposheet");
      } else {
        const src = page.locator('#view-library input[data-lib="source"]');
        await src.fill("mattpocock/skills");
        await src.press("Enter");
        picker = page.locator("#view-library .lib-probe");
      }
      const tools = picker.getByRole("checkbox", { name: "skills/tools", exact: true });
      await tools.waitFor();
      if (market) {
        for (const box of await picker.locator(".lib-pick input:not(:disabled)").all()) {
          await box.uncheck();
        }
      }
      await tools.check();
      assert.equal(await picker.locator(".lib-pick input:checked").count(), 2);
      const first = picker.locator(".lib-pick").filter({ hasText: names[0] }).locator("input");
      await first.uncheck();
      assert.equal(await tools.evaluate((box) => box.indeterminate), true);
      await tools.check();
      await picker.getByRole("button", { name: "Install 2 skills" }).click();
      assert.deepEqual(st.install?.paths.sort(), st.candidates.slice(0, 2).map((x) => x.path));
      assert.deepEqual(errors, []);
    });
  }

  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    const install = (n) => (n === 1 ? w.one : w.n.replace("{n}", n));

    test(`${engine} ${lang}: a repository's sheet keeps its list where it was scrolled`, async (t) => {
      const st = { loads: 0 };
      const { page, errors } = await open(engine, lang, t, st);
      await page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]').click();
      const sheet = page.locator("#modal .mk-reposheet");
      await page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 40);
      const list = sheet.locator(".lib-picks");
      const rows = sheet.locator(".lib-pick");
      const go = sheet.locator(".bar .primary");
      const every = sheet.locator(".mk-repoall");
      // the list's three ticked
      assert.equal((await go.textContent()).trim(), install(3));
      const top = await down(list);
      let before = await scrolled(page);
      // ticked, then unticked, far down the list
      await rows.nth(29).locator("input").click();
      assert.equal(await list.evaluate((l) => l.scrollTop), top, "a tick keeps the list's place");
      assert.equal(await scrolled(page), before, "a tick scrolls nothing");
      assert.equal(await rows.nth(29).locator("input").isChecked(), true);
      assert.equal((await go.textContent()).trim(), install(4));
      await rows.nth(29).locator("input").click();
      assert.equal(await list.evaluate((l) => l.scrollTop), top, "an untick keeps the list's place");
      assert.equal(await scrolled(page), before, "an untick scrolls nothing");
      assert.equal((await go.textContent()).trim(), install(3));
      // the same row, the same box: drawn once
      await rows.nth(29).locator("input").evaluate((b) => { b.dataset.kept = "1"; });
      // Select all, then none, over the list
      before = await scrolled(page);
      assert.equal((await every.textContent()).trim(), w.all);
      await every.click();
      assert.equal(await list.evaluate((l) => l.scrollTop), top, "Select all keeps the list's place");
      assert.equal(await scrolled(page), before, "Select all scrolls nothing");
      assert.equal(await sheet.locator(".lib-pick input:checked").count(), 40);
      assert.equal((await go.textContent()).trim(), install(40));
      assert.equal((await every.textContent()).trim(), w.none);
      await every.click();
      assert.equal(await list.evaluate((l) => l.scrollTop), top, "Select none keeps the list's place");
      assert.equal(await sheet.locator(".lib-pick input:checked").count(), 0);
      assert.equal(await go.isDisabled(), true);
      assert.equal((await every.textContent()).trim(), w.all);
      assert.equal(await rows.nth(29).locator("input").getAttribute("data-kept"), "1", "the row's box was drawn once");
      // a box ticked by hand puts Select all's word back
      await rows.nth(29).locator("input").click();
      assert.equal((await every.textContent()).trim(), w.all);
      assert.equal((await go.textContent()).trim(), install(1));
      // the filter still narrows the list
      const filter = sheet.locator('input[data-lib="repofilter"]');
      assert.equal(await filter.isVisible(), true);
      await filter.fill("skill-3");
      assert.deepEqual(await rows.evaluateAll((rs) => rs.map((r) => r.querySelector(".name").textContent)), names.filter((n) => n.includes("skill-3")));
      assert.equal(await sheet.locator(".mk-repowait").count(), 0);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: Find skills' list keeps its place on Select all and when drawn again`, async (t) => {
      const st = { loads: 0 };
      const { page, errors } = await open(engine, lang, t, st, "library");
      const src = page.locator('#view-library input[data-lib="source"]');
      await src.fill("mattpocock/skills");
      await src.press("Enter");
      const probe = page.locator("#view-library .lib-probe");
      await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-probe .lib-pick").length === 40);
      const list = () => probe.locator(".lib-picks");
      const top = await down(list());
      await probe.locator(".lib-pick").nth(29).locator("input").click();
      assert.equal(await list().evaluate((l) => l.scrollTop), top, "a tick keeps the list's place");
      // Select all updates the boxes and keeps the list in place
      await probe.locator(".lib-probehead button").click();
      assert.equal(await probe.locator(".lib-pick input:checked").count(), 40);
      assert.equal(await list().evaluate((l) => l.scrollTop), top, "Select all keeps the list's place");
      assert.equal((await probe.locator(".lib-probefoot .primary").textContent()).trim(), install(40));
      // back to the window, the library changed meanwhile: read again and
      // the page drawn anew
      await list().evaluate((l) => { l.dataset.old = "1"; });
      const loads = st.loads;
      st.moved = true;
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await page.waitForFunction(() => { const l = document.querySelector("#view-library .lib-probe .lib-picks"); return l && !l.dataset.old; });
      assert(st.loads > loads, "the library was read again");
      assert.equal(await list().evaluate((l) => l.scrollTop), top, "drawn again, the list keeps its place");
      assert.equal(await probe.locator(".lib-pick input:checked").count(), 40);
      assert.deepEqual(errors, []);
    });
  }
}
