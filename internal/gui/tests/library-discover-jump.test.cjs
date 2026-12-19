// Run with Node's test runner and Playwright on the module path; see README.md.
// #1348 (ttmouse): with dozens of skills in the library the market
// (Discover) sat many screens down, under the list. The Skills and MCP
// tabs are now in parts, and Discover is a part of its own: its segment
// sits over the tab, at the top, beside the library's list, and picking it
// shows the market alone, its search box in sight, the long list gone. The
// head has no Discover button of its own for them any more; the
// Instructions tab keeps its market's button. The segment fits a narrow
// window and browser, has no left border, and only its click moves the
// page. In English and Chinese. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { openLibTab } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const agent = (id, name, icon) => ({ id, name, icon, skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json` });
const skills = Array.from({ length: 60 }, (_, i) => ({ name: `skill-${String(i).padStart(2, "0")}`, kind: "folder", description: `Skill number ${i}`, agents: ["claude"], source: `${HOME}/skills/skill-${i}` }));
const servers = Array.from({ length: 40 }, (_, i) => ({ name: `server-${String(i).padStart(2, "0")}`, transport: "stdio", command: "npx", args: ["-y", `server-${i}`], agents: ["claude"] }));

function serve(lang, web) {
  const view = {
    dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
    agents: [agent("claude", "Claude Code", "claudecode-color")],
    instructions: { agents: [], sets: [] }, servers, foundServers: [], projects: [], foundSkills: [], skills, problems: [],
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") return json(view);
    if (url.pathname === "/api/library/market/servers") return json({ items: [{ id: "fetch", name: "fetch", title: "Fetch", description: "Read the web.", transport: "stdio", runs: "uvx", featured: true }] });
    if (url.pathname === "/api/library/market/skills") return json({ items: [{ id: "acme/skills/pdf", name: "pdf", source: "acme/skills", skillId: "pdf", installs: 1200, description: "PDFs" }] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const words = { en: { discover: "Discover", tabs: ["Instructions", "MCP servers", "Skills"] }, zh: { discover: "发现", tabs: ["指令", "MCP 服务器", "技能"] } };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    for (const [web, width] of [[true, 1000], [true, 560], [false, 1000], [false, 560]]) {
      test(`${engine} ${lang} ${web ? "browser" : "window"} ${width}px: Discover is a part of its own, over a long list`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        page.on("console", (m) => { if (/scroll not asked for/.test(m.text())) errors.push(m.text()); });
        await page.route("**/*", serve(lang, web));
        await page.addInitScript(() => { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); localStorage.setItem("magpie.mcpPart", "servers"); });
        t.after(() => browser.close());
        await page.goto("http://magpie.test/?view=library");
        const view = page.locator("#view-library");
        const head = view.locator(".lib-head");
        await view.locator(".lib-skillshead").waitFor();

        for (const kind of ["skills", "mcp"]) {
          const bar = view.locator(kind === "mcp" ? ".lib-mcpparts" : ".lib-skillparts");
          const list = kind === "mcp" ? ".lib-serverhead" : ".lib-skillshead";
          if (kind === "mcp") {
            await openLibTab(view.page(), words[lang].tabs[1]); // the tabs, the side nav's, or a phone's menu
            await view.locator(list).waitFor();
          }
          await t.test(`${kind}: the list is long, the market a part of its own, and its segment takes the reader there`, async () => {
            await view.evaluate((e) => { e.scrollTop = 0; });
            // the long list's part: the market isn't under it any more,
            // and the head has no button for it
            const long = await view.evaluate((v) => v.scrollHeight - v.clientHeight);
            assert(long > 700, `the list is only ${long}px longer than the view`);
            assert.equal(await view.locator(`.mk[data-market="${kind}"]`).count(), 0, "the market under the list too");
            assert.equal(await head.locator(".lib-discover").count(), 0, "a Discover button in the head too");
            const go = bar.locator('.opt[data-seg="discover"]');
            assert.equal((await go.textContent()).trim(), words[lang].discover);
            // the segment and its Discover fit the window; nothing has a left border
            const fit = await go.evaluate((o) => {
              const b = o.closest(".lib-parts").getBoundingClientRect(), r = o.getBoundingClientRect(), v = o.closest(".view");
              const c = getComputedStyle(o);
              return { bar: [b.left, b.right], width: v.getBoundingClientRect().right, wrapped: o.getClientRects().length > 1 || r.height > 30 || o.scrollWidth > o.clientWidth, side: v.scrollWidth - v.clientWidth, stripe: c.borderLeftWidth !== c.borderRightWidth || c.borderLeftColor !== c.borderRightColor, top: r.top - v.getBoundingClientRect().top };
            });
            assert(fit.bar[1] <= fit.width + 0.5, `the segment runs out of the view: ${JSON.stringify(fit)}`);
            assert.equal(fit.side, 0, "the view scrolls sideways");
            assert(!fit.wrapped, "Discover's label wraps");
            assert(!fit.stripe, "the segment has a left border of its own");
            assert(fit.top < 700, `the segment isn't at the top of the tab: ${fit.top}px down`);
            await go.click();
            // the market alone, its heading and search box in sight under the head
            await view.locator(`.mk[data-market="${kind}"] .mk-card`).first().waitFor();
            assert.equal(await view.locator(list).count(), 0, "the list beside the market");
            assert.equal(await go.getAttribute("aria-pressed"), "true");
            const inSight = (k) => {
              const m = document.querySelector(`.mk[data-market="${k}"]`), v = m.closest(".view"), h = v.querySelector(".lib-head");
              const inp = m.querySelector("input").getBoundingClientRect();
              return m.getBoundingClientRect().top >= h.getBoundingClientRect().bottom - 1 && inp.bottom < v.getBoundingClientRect().bottom;
            };
            await page.waitForFunction(inSight, kind);
            // and stays there once the page has settled
            await page.waitForTimeout(500);
            assert(await page.evaluate(inSight, kind), "the market went out of sight again");
            assert.equal(await view.evaluate((v) => v.scrollWidth - v.clientWidth), 0, "the view scrolls sideways in Discover");
            // back to the list for the next tab's turn
            await bar.locator(`.opt[data-seg="${kind === "mcp" ? "servers" : "library"}"]`).click();
            await view.locator(list).waitFor();
          });
        }

        await t.test("the Instructions tab has no Discover button, only its market's", async () => {
          await openLibTab(view.page(), words[lang].tabs[0]);
          await view.locator(".lib-body").first().waitFor();
          assert.equal(await head.locator(".lib-discover:not(.lib-tomarket)").count(), 0);
          assert.equal(await head.locator(".lib-tomarket").count(), 1);
        });
        assert.deepEqual(errors, []);
      });
    }
  }
}
