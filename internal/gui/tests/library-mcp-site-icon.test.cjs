// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X: an MCP server by URL shows its website's icon. magpie
// asks for it behind the page (iconsDue), so Library > MCP reads itself
// again a few times: the icon shows with nothing pressed, a read with
// nothing new redraws no row, an open menu is left alone, and a site that
// never answers has it read three times more and no further. A site's SVG is
// drawn as a picture, never put into the page. Every language, Chromium and
// WebKit, 980 and 420 wide. No backend: the API is faked, and
// any request off the page's own host fails the test.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/fixture";
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC", "base64");
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8" id="from-site"><script>top.ran = 1</script><rect width="8" height="8"/></svg>';
const agents = [{ id: "claude", name: "Claude Code", icon: "", mcp: `${HOME}/.claude.json` }];
const library = (st) => ({
  agents, foundServers: [], projects: [], plugins: [], mcpHub: false, iconsDue: st.due,
  servers: [{ name: "docs", transport: "http", url: "https://mcp.example.com/mcp", agents: ["claude"], icon: st.icon }],
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  instructions: { agents: [], sets: [] }, skills: [], foundSkills: [], problems: [],
});

function serve(lang, web, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.host !== "magpie.test") { st.external.push(req.url()); return route.abort(); }
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:${JSON.stringify(lang)},theme:"light",web:${web}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window={};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/library") {
      if (url.searchParams.get("glance")) return json({ ...library(st), iconsDue: undefined });
      st.reads++;
      return json(library(st));
    }
    if (url.pathname === "/api/icons/site.png") return route.fulfill({ body: PNG, contentType: "image/png" });
    if (url.pathname === "/api/icons/site.svg") return route.fulfill({ body: SVG, contentType: "image/svg+xml" });
    if (url.pathname === "/api/library/mcp/check") return json({ servers: {} });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    return body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a server's website's icon shows once it is there`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const open = async (sub, lang, width, st) => {
      const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      sub.after(() => ctx.close());
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
      const page = await ctx.newPage(), errors = [];
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.clock.install();
      await page.route("**/*", serve(lang, width < 600, st));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      const row = page.locator('#view-library .lib-server[data-server="docs"]');
      await row.waitFor();
      // the whole page is read after the glance
      const read = async (n) => {
        for (const end = Date.now() + 5000; st.reads < n && Date.now() < end;) await new Promise((r) => setTimeout(r, 20));
        assert.equal(st.reads, n, "reads of the whole page");
        // its answer is taken: a round trip through the page after it
        await page.evaluate(() => fetch("/api/groups").then((r) => r.text()));
      };
      // time goes by, and nothing is read in it
      const still = async (ms) => {
        const n = st.reads;
        await page.clock.fastForward(ms);
        await page.evaluate(() => fetch("/api/groups").then((r) => r.text()));
        assert.equal(st.reads, n, `read again within ${ms} ms`);
      };
      return { page, row, read, still, errors };
    };
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
      for (const width of [980, 420]) {
        await t.test(`${lang} ${width}`, async (sub) => {
          const st = { icon: "", due: true, reads: 0, external: [] };
          const { page, row, read, still, errors } = await open(sub, lang, width, st);
          await read(1);
          assert.equal(await row.locator(".lib-glyph").count(), 1, "no icon yet: the glyph");
          await row.evaluate((e) => { e._kept = true; });

          // nothing came yet: the row is the one drawn before
          await still(2500);
          await page.clock.fastForward(1000);
          await read(2);
          assert.equal(await row.evaluate((e) => e._kept), true, "a read with nothing new drew the row again");

          const pic = width === 420 ? "site.svg" : "site.png";
          st.icon = "file:" + pic;
          st.due = false;
          await page.clock.fastForward(8500);
          await read(3);
          const img = row.locator(".lib-logo img");
          await img.waitFor();
          assert.equal(await img.evaluate((i) => i.src.slice(location.origin.length)), "/api/icons/" + pic);
          assert(await img.evaluate((i) => i.decode().then(() => i.naturalWidth)) > 0, "the picture isn't drawn");
          assert.equal(await page.locator("#from-site").count(), 0, "the site's SVG is in the page");
          assert.equal(await page.evaluate(() => window.ran), undefined, "the site's script ran");
          await still(300000);
          assert.deepEqual(st.external, []);
          assert.deepEqual(errors, []);
        });
      }
    }
    await t.test("a site that never answers", async (sub) => {
      const st = { icon: "", due: true, reads: 0, external: [] };
      const { page, read, still } = await open(sub, "en", 980, st);
      await read(1);
      for (const [n, ms] of [[2, 3500], [3, 8500], [4, 20500]]) {
        await page.clock.fastForward(ms);
        await read(n);
      }
      await still(600000);
    });
    await t.test("a site with none, and a menu open", async (sub) => {
      const st = { icon: "", due: true, reads: 0, external: [] };
      const { page, row, read, still, errors } = await open(sub, "en", 980, st);
      await read(1);
      await row.evaluate((e) => { e._kept = true; });
      await page.evaluate(() => { const m = document.createElement("div"); m.className = "proto-menu"; document.body.append(m); });
      await still(3500); // the first turn, a menu open
      await page.evaluate(() => document.querySelector(".proto-menu").remove());
      await page.clock.fastForward(8500);
      await read(2);
      st.due = false; // it was asked, and had none
      await page.clock.fastForward(20500);
      await read(3);
      assert.equal(await row.evaluate((e) => e._kept), true, "asked for nothing drew the row again");
      await still(600000);
      assert.deepEqual(errors, []);
    });
  });
}
