// Run with Node's test runner and Playwright on the module path; see README.md.
// gandli on X: Discover's skills, sorted by how many installed them.
// skills.sh tells each skill's installs; Discover's head under the Skills
// tab has a Sort menu, Suggested (the order as it comes: magpie's own,
// then the most installed and what the search finds) or Most installed,
// where a repository's card counts its skills' installs together, as the
// card shows. The order is kept in this browser, and asks nothing of the
// server. Every language, both engines, 1100, 800 and 420 points.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const mp = (id, installs) => ({ id: `mattpocock/skills/${id}`, name: id, source: "mattpocock/skills", skillId: id, installs, icon: "" });
// as MarketSkills answers: magpie's own, the most installed, then the search's
const items = [
  { id: "magpie-community/plugins/magpie-quota", name: "magpie-quota", source: "magpie-community/plugins", skillId: "magpie-quota", installs: 0, official: true, featured: true, icon: "", description: "Check what is left of every subscription." },
  mp("tdd", 3000),
  { id: "acme/skills/pdf", name: "pdf", source: "acme/skills", skillId: "pdf", installs: 1200, icon: "" },
  mp("grill-me", 2000),
  mp("write-a-prd", 1000),
  { id: "zeta/tools/review", name: "review", source: "zeta/tools", skillId: "review", installs: 9000, icon: "" },
  { id: "new/one/fresh", name: "fresh", source: "new/one", skillId: "fresh", installs: 0, icon: "" },
];
const SUGGESTED = ["magpie-community/plugins/magpie-quota", "repo:mattpocock/skills", "acme/skills/pdf", "zeta/tools/review", "new/one/fresh"];
const INSTALLED = ["zeta/tools/review", "repo:mattpocock/skills", "acme/skills/pdf", "magpie-community/plugins/magpie-quota", "new/one/fresh"];
const words = {
  en: { suggested: "Suggested", most: "Most installed", sort: "Sort" },
  zh: { suggested: "推荐", most: "安装最多", sort: "排序" },
  "zh-TW": { suggested: "推薦", most: "安裝最多", sort: "排序" },
  ja: { suggested: "おすすめ", most: "インストール数順", sort: "並べ替え" },
  de: { suggested: "Vorgeschlagen", most: "Meiste Installationen", sort: "Sortierung" },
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
      agents: st.agents || [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
      instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    });
    if (url.pathname === "/api/library") return json(library());
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(items) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/market/about") {
      const { ids } = route.request().postDataJSON();
      st.about.push(...ids);
      return json(Object.fromEntries(ids.map((id) => [id, `About ${id}`])));
    }
    if (url.pathname === "/api/library/skills/probe") {
      st.probed.push(route.request().postDataJSON().source);
      await st.probeGate;
      if (st.tooBig) return json({ error: "mattpocock/skills is too big to download" }, 400);
      return json({ source: "mattpocock/skills", kind: "github", candidates: structuredClone(st.candidates || candidates) });
    }
    if (url.pathname === "/api/library/skills/install" || url.pathname === "/api/library/market/skill") {
      st.installs.push([url.pathname.replace("/api/library/", ""), route.request().postDataJSON()]);
      return json({ ...library(), result: { added: [] } });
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


for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
    const w = words[lang];
    test(`${engine} ${lang}: Discover's skills sort by installs`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const width of [1100, 800, 420]) {
        const where = `${width}px`;
        const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], asked = [];
        // a reload in WebKit can cut off a fetch still out, the description's
        // translation here, and WebKit calls that an error (#1350)
        page.on("pageerror", (e) => { if (!/due to access control checks/.test(e.message)) errors.push(e.message); });
        page.on("request", (r) => { if (new URL(r.url()).pathname === "/api/library/market/skills") asked.push(r.url()); });
        const st = { about: [], probed: [], installs: [] };
        await page.route("**/*", serve(lang, st));
        await context.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "discover"); } catch {} });
        await page.goto("http://magpie.test/?view=library");
        const box = page.locator('#view-library .mk[data-market="skills"]');
        const order = () => box.locator(".mk-card").evaluateAll((cs) => cs.map((c) => c.dataset.id));
        await box.locator('.mk-card[data-id="zeta/tools/review"]').waitFor();
        const sort = box.locator(".row-head .mk-sort");
        assert.equal((await sort.textContent()).trim(), w.suggested, where);
        assert.equal(await sort.getAttribute("aria-label"), w.sort + ": " + w.suggested, where);
        assert.deepEqual(await order(), SUGGESTED, where);
        // the head's Sort is in the window and on one line with Discover
        const head = await box.locator(".row-head").boundingBox(), sb = await sort.boundingBox();
        assert.ok(sb.x >= 0 && sb.x + sb.width <= width + 0.5 && sb.y >= head.y - 0.5 && sb.y + sb.height <= head.y + head.height + 0.5, `${where}: Sort out of its head ${JSON.stringify([sb, head])}`);

        const menu = page.locator(".proto-menu.pm-sortmenu");
        await sort.click();
        await menu.waitFor();
        assert.deepEqual(await menu.locator(".pm-item .pm-name").allTextContents(), [w.suggested, w.most], where);
        await menu.locator(".pm-item", { hasText: w.most }).click();
        await menu.waitFor({ state: "detached" });
        assert.equal((await sort.textContent()).trim(), w.most, where);
        assert.deepEqual(await order(), INSTALLED, where);
        // the repository's card is placed by the count it shows (6K)
        assert.equal((await box.locator('.mk-card[data-id="repo:mattpocock/skills"] .mk-installs').textContent()).trim(), "6K", where);
        const n = asked.length;

        // kept: the page opened again is in that order, and a search too
        await page.reload();
        await box.locator('.mk-card[data-id="zeta/tools/review"]').waitFor();
        assert.equal((await sort.textContent()).trim(), w.most, where);
        assert.deepEqual(await order(), INSTALLED, where);
        await box.locator(".mk-find input").fill("re");
        await page.waitForFunction(() => document.querySelector('#view-library .mk[data-market="skills"] .mk-note')?.textContent.match(/\d/));
        assert.deepEqual(await order(), INSTALLED, where);

        // back to Suggested: the order as it came
        await sort.click();
        await menu.locator(".pm-item", { hasText: w.suggested }).click();
        assert.deepEqual(await order(), SUGGESTED, where);
        assert.ok(asked.length >= n, where);
        assert.equal(await page.locator("select").count(), 0, where);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });
  }
}
