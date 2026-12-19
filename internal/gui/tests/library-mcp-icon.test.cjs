// Run with Node's test runner and Playwright on the module path; see README.md.
// @qingnianxiaozhe on X: a local MCP server has no icon, and the user wants
// to give it one. In Library > MCP a saved server's editor has its icon as a
// button; it opens the app's menu (Change Icon…, and Remove Custom Icon once
// there is one), the picture comes from the file picker as base64 JSON, and
// the editor and the row show the picture magpie kept at
// /api/library/mcp-icon/<name>. Removed, the glyph is back. A file that
// isn't a picture magpie takes is refused before anything is sent. Every
// language, Chromium and WebKit, 1100 and 390 wide. No backend: the API is
// faked, and any request off the page's own host fails the test.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { reach } = require("./reader.cjs");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const tr = (lang, s) => (lang === "en" ? s : I18N[lang][s]) || s;
const HOME = "/Users/fixture";
const KEPT = "0123456789abcdef.png";
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC", "base64");
const agents = [{ id: "claude", name: "Claude Code", icon: "", mcp: `${HOME}/.claude.json` }];
const mcp = (st) => ({
  agents, foundServers: [], projects: [], plugins: [], mcpHub: false,
  servers: [{ name: "local-tool", transport: "stdio", command: "/opt/mine/mcp", args: [], env: {}, agents: ["claude"], icon: st.own ? "own:" + KEPT : "", ownIcon: st.own ? KEPT : "" }],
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
    if (url.pathname === "/api/library") return json({
      ...mcp(st), dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      instructions: { agents: [], sets: [] }, skills: [], foundSkills: [], problems: [],
    });
    if (url.pathname === "/api/library/mcp-icon" && req.method() === "POST") {
      const body = req.postDataJSON();
      st.posts.push(body);
      st.own = !!body.data;
      return json({ part: "mcp", mcp: mcp(st), problems: [], result: { changed: [] } });
    }
    if (url.pathname.startsWith("/api/library/mcp-icon/")) {
      st.images.push(url.pathname);
      return url.pathname === "/api/library/mcp-icon/" + KEPT && st.own
        ? route.fulfill({ body: PNG, contentType: "image/png" })
        : route.fulfill({ status: 404, body: "" });
    }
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
  test(`${engine}: an MCP server's own icon is set and removed from its editor`, async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      for (const width of [1100, 390]) {
        await t.test(`${lang} ${width}`, async (sub) => {
          const w = (s) => tr(lang, s);
          for (const s of ["Icon", "Change Icon…", "Remove Custom Icon", "Use a PNG, JPEG, WebP or SVG picture"]) {
            if (lang !== "en") assert(I18N[lang][s], `${lang} has no ${JSON.stringify(s)}`);
          }
          const st = { own: false, posts: [], images: [], external: [] }, errors = [];
          const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
          sub.after(() => ctx.close());
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "mcp"); localStorage.setItem("magpie.mcpPart", "servers"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, width < 600, st));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          const name = page.locator("#view-library .lib-server .name", { hasText: "local-tool" });
          await reach(page, name);
          await name.click({ position: { x: 4, y: 4 } });
          const ed = page.locator("#modal .lib-editor");
          await ed.waitFor();
          const pick = ed.locator(".lib-serverhead button.lib-iconpick");
          assert.equal(await pick.getAttribute("aria-label"), w("Icon"));
          assert.equal(await pick.locator(".lib-glyph").count(), 1, "no icon yet: the glyph");

          const menu = page.locator(".proto-menu");
          const items = () => menu.locator(".pm-item .pm-name").allTextContents();
          const inView = async () => {
            const b = await menu.boundingBox();
            assert(b && b.x >= 0 && b.y >= 0 && b.x + b.width <= width + 0.5 && b.y + b.height <= 800.5, `the menu is off screen: ${JSON.stringify(b)}`);
          };

          // not a picture magpie takes: said, and nothing sent
          await pick.click();
          await menu.waitFor();
          assert.deepEqual(await items(), [w("Change Icon…")]);
          await inView();
          let chooser = page.waitForEvent("filechooser");
          await menu.locator(".pm-item", { hasText: w("Change Icon…") }).click();
          await (await chooser).setFiles({ name: "notes.gif", mimeType: "image/gif", buffer: Buffer.from("GIF89a") });
          await page.getByText(w("Use a PNG, JPEG, WebP or SVG picture")).first().waitFor();
          assert.deepEqual(st.posts, []);

          // a PNG: sent as base64, and drawn in the editor and the row
          await pick.click();
          await menu.waitFor();
          chooser = page.waitForEvent("filechooser");
          await menu.locator(".pm-item", { hasText: w("Change Icon…") }).click();
          await (await chooser).setFiles({ name: "icon.png", mimeType: "image/png", buffer: PNG });
          const img = pick.locator("img");
          await img.waitFor();
          assert.equal(await img.evaluate((i) => i.src.slice(location.origin.length)), "/api/library/mcp-icon/" + KEPT);
          await page.waitForFunction(() => document.querySelector("#modal .lib-iconpick img")?.complete);
          assert.equal(await img.evaluate((i) => i.naturalWidth), 1, "the kept picture did not load");
          assert.deepEqual(st.posts, [{ name: "local-tool", data: PNG.toString("base64") }]);
          assert.equal(await ed.isVisible(), true, "the editor stays open");
          assert.equal(await page.locator('#view-library .lib-server[data-server="local-tool"] img').evaluate((i) => i.src.slice(location.origin.length)), "/api/library/mcp-icon/" + KEPT);

          // removed: the glyph again
          await pick.click();
          await menu.waitFor();
          assert.deepEqual(await items(), [w("Change Icon…"), w("Remove Custom Icon")]);
          await inView();
          if (process.env.ARTIFACT_DIR && (lang === "en" || lang === "zh")) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `mcp-icon-${engine}-${lang}-${width}.png`) });
          }
          await menu.locator(".pm-item", { hasText: w("Remove Custom Icon") }).click();
          await pick.locator(".lib-glyph").waitFor();
          assert.equal(await pick.locator("img").count(), 0);
          assert.deepEqual(st.posts.at(-1), { name: "local-tool", data: "" });
          assert.deepEqual(st.external, []);
          assert.deepEqual(errors, []);
        });
      }
    }
  });
}
