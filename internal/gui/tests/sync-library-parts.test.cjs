// Run with Node's test runner and Playwright on the module path; see README.md.
// The Library's skills and MCP servers, each left out on its own
// (GenevaVelm7852 on X: one library on Ubuntu and Windows 11, each with
// skills and MCP servers of its own). Every place that makes a backup or a
// sync has the same two switches, on until turned off:
// - Sync's form: Skills and MCP servers under Advanced, folded and ticked;
//   hidden while the Library isn't ticked. Unticked, Save posts mcp false
//   and nothing for skills; opened again, Advanced is open and MCP servers
//   unticked; ticked again, Save posts mcp true.
// - Export and Import: an Advanced fold under the ticks, folded, gone
//   while the library isn't ticked; each posts skills and mcp as ticked.
// - Back up by itself: a row whose options post skills and mcp, and whose
//   line says what a restore keeps.
// In all five languages, at 1100 and 420px, Chromium and WebKit, nothing
// wider than the window. The API is faked; nothing is synced or written.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, openPart } = require("./reader.cjs");
const { strings } = require("./strings.cjs");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = strings();
const tr = (lang, k, vars = {}) => {
  const s = lang === "en" ? k : I18N[lang][k];
  assert.equal(typeof s, "string", `${lang} has ${JSON.stringify(k)}`);
  return s.replace(/\{(\w+)\}/g, (_, v) => vars[v]);
};

const base = { on: true, kind: "webdav", url: "https://dav.example.invalid/dav/", user: "me", passwordSet: true, passphraseSet: true, keys: true, agents: true, library: true, skills: true, mcp: true, memory: true, last: new Date(Date.now() - 60000).toISOString() };

function serve(lang, posts) {
  const settings = {
    theme: "light", lang, tray: "panel", version: "test", dir: "/tmp/magpie",
    gateway: "http://127.0.0.1:3425", visionModels: [], imageGenModels: [],
    fx: { rate: 7.2, stale: false },
  };
  let sync = { ...base };
  let auto = { on: true, hours: 24, keep: 7, dir: "/home/me/auto-backups", custom: false, skills: true, mcp: true, backups: [] };
  return async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const json = (data) => route.fulfill({ json: data });
    const post = () => { const body = request.postDataJSON(); posts.push({ path: pathname, body }); return body; };
    if (pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (pathname === "/api/state") return json({ agents: [], profiles: [], settings });
    if (pathname === "/api/settings") return json(settings);
    if (pathname === "/api/usage/quotas") return json([]);
    if (pathname === "/api/groups") return json({ groups: [], models: [] });
    if (pathname === "/api/plugins") return json({ plugins: [] });
    if (pathname === "/api/davsync") return json(sync);
    if (pathname === "/api/davsync/save") {
      const b = post();
      sync = { ...sync, skills: b.skills !== false, mcp: b.mcp !== false };
      return json(sync);
    }
    if (pathname === "/api/backup/export") { post(); return json({ path: "/home/me/magpie.magpie-backup" }); }
    if (pathname === "/api/backup/import") { post(); return json({ Added: 1, Replaced: 0, Profiles: 0, Agents: 0 }); }
    if (pathname === "/api/autobackup") return json(auto);
    if (pathname === "/api/autobackup/set") {
      const b = post();
      auto = { ...auto, ...(b.skills != null ? { skills: b.skills } : {}), ...(b.mcp != null ? { mcp: b.mcp } : {}) };
      return json(auto);
    }
    if (pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, pathname === "/" ? "index.html" : pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// nothing wider than the window: the rows, this change's picker (Sync by
// itself's and This computer's run past a narrow window, #8743), the form
async function noneWider(page) {
  const wide = await page.evaluate(() => {
    const out = [];
    if (document.scrollingElement.scrollWidth > innerWidth) out.push("page " + document.scrollingElement.scrollWidth);
    for (const r of document.querySelectorAll("#syncList .row.pref, #syncList .auto-backup-library .segs, #syncList .sync-form, #syncList .sync-form .tick, #syncList .sync-form summary")) {
      const b = r.getBoundingClientRect();
      if (b.right > innerWidth + 0.5) out.push((r.querySelector(".name")?.textContent || r.textContent.slice(0, 40)) + " " + b.right);
    }
    return out;
  });
  assert.deepEqual(wide, [], "wider than the window");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const width of [1100, 420]) {
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
      const w = (k, vars) => tr(lang, k, vars);
      test(`${engine} ${width}px ${lang}: skills and MCP servers are left out on their own everywhere`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" })).newPage();
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts));
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${width}-${lang}-sync-library-parts.png`), fullPage: true });
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const all = (p) => posts.filter((x) => x.path === p);
        const waitPosts = async (p, n) => {
          for (let i = 0; i < 250 && all(p).length < n; i++) await page.waitForTimeout(20);
          assert.equal(all(p).length, n, `${p} posted ${n} times`);
          return all(p).at(-1).body;
        };
        const click = async (loc) => { await reach(page, loc); await loc.click(); };

        await page.goto("http://magpie.test/");
        await page.locator("#prefs").click();
        await openPart(page, "sync");
        const list = page.locator("#syncList");
        const exact = (s) => new RegExp("^" + s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
        const rowNamed = (name) => list.locator(".row.pref").filter({ has: page.locator(".name", { hasText: exact(name) }) });
        const tickIn = (box, label) => box.locator("label.tick").filter({ hasText: exact(label) }).locator("input");
        const first = list.locator(".row.pref").first();
        await first.waitFor({ state: "visible" });

        // Sync's form: under Advanced, folded and ticked
        await click(first.locator("button", { hasText: exact(w("Edit")) }));
        let form = list.locator(".sync-form");
        const advanced = form.locator("details.sync-advanced");
        assert.equal(await advanced.evaluate((d) => d.open), false, "Advanced open with nothing in it set");
        const sk = tickIn(advanced, w("Skills")), mcp = tickIn(advanced, w("MCP servers"));
        assert.equal(await mcp.isVisible(), false, "MCP servers shows outside Advanced");
        await click(form.locator("details.sync-advanced summary"));
        assert.equal(await sk.isChecked(), true);
        assert.equal(await mcp.isChecked(), true);
        // gone while the library isn't ticked
        const lib = tickIn(form, w("Library: instructions, MCP servers, skills, hooks, subagents and Claude plugins"));
        await click(lib);
        assert.equal(await mcp.isVisible(), false, "MCP servers with the library unticked");
        await click(lib);
        await mcp.waitFor({ state: "visible" });
        await click(mcp);
        await noneWider(page);
        await click(form.locator("button.primary"));
        let saved = await waitPosts("/api/davsync/save", 1);
        assert.equal(saved.mcp, false);
        assert.equal(saved.library, true);
        assert.equal("skills" in saved, false, "skills sent though never turned off");
        await form.waitFor({ state: "detached" });
        // opened again: Advanced open, MCP servers unticked; ticked, sent as on
        await click(first.locator("button", { hasText: exact(w("Edit")) }));
        form = list.locator(".sync-form");
        assert.equal(await advanced.evaluate((d) => d.open), true, "Advanced folded over MCP servers left out");
        assert.equal(await mcp.isChecked(), false);
        assert.equal(await sk.isChecked(), true);
        await click(mcp);
        await click(form.locator("button.primary"));
        saved = await waitPosts("/api/davsync/save", 2);
        assert.equal(saved.mcp, true, "turned back on, not sent");
        await form.waitFor({ state: "detached" });

        // Export: Advanced, folded; skills unticked goes as skills false
        const exportRow = rowNamed(w("Export"));
        await click(exportRow.locator("button"));
        form = list.locator(".sync-form");
        let parts = form.locator("details.sync-library-parts");
        assert.equal(await parts.evaluate((d) => d.open), false, "Export's Advanced open");
        const exLib = tickIn(form, w("With the library: instructions, MCP servers, skills, hooks, subagents and Claude plugins"));
        await click(exLib);
        assert.equal(await parts.isVisible(), false, "Export's Advanced with the library unticked");
        await click(exLib);
        await click(parts.locator("summary"));
        await click(tickIn(parts, w("Skills")));
        await form.locator("input[type=password]").nth(0).fill("correct horse");
        await form.locator("input[type=password]").nth(1).fill("correct horse");
        await noneWider(page);
        await click(form.locator("button.primary"));
        const exported = await waitPosts("/api/backup/export", 1);
        assert.equal(exported.library, true);
        assert.equal(exported.skills, false);
        assert.equal(exported.mcp, true);
        await form.locator(".done").waitFor();
        await click(exportRow.locator("button"));

        // Import: the same, MCP servers unticked
        await click(rowNamed(w("Import")).locator("button"));
        form = list.locator(".sync-form");
        parts = form.locator("details.sync-library-parts");
        assert.equal(await parts.evaluate((d) => d.open), false, "Import's Advanced open");
        await form.locator("input[type=file]").setInputFiles({ name: "magpie.magpie-backup", mimeType: "application/octet-stream", buffer: Buffer.from("sealed") });
        await form.locator(".fname", { hasText: "magpie.magpie-backup" }).waitFor();
        await form.locator("input[type=password]").fill("correct horse");
        await click(parts.locator("summary"));
        await click(tickIn(parts, w("MCP servers")));
        await noneWider(page);
        await click(form.locator("button.primary"));
        const imported = await waitPosts("/api/backup/import", 1);
        assert.equal(imported.skills, true);
        assert.equal(imported.mcp, false);
        await form.locator(".done").first().waitFor();

        // Back up by itself: All, and each option says what a restore keeps
        const row = rowNamed(w("Skills and MCP servers"));
        await row.waitFor();
        assert.equal(await row.locator(".segs .opt.on").textContent(), w("All"));
        assert.equal(await row.locator(".sub").textContent(), w("The Library's skills and MCP servers go in each backup"));
        await click(row.locator(".segs .opt", { hasText: exact(w("Skills only")) }));
        const set = await waitPosts("/api/autobackup/set", 1);
        assert.deepEqual(set, { skills: true, mcp: false });
        await page.waitForFunction((s) => [...document.querySelectorAll("#syncList .auto-backup-library .sub")].some((e) => e.textContent === s), w("MCP servers stay out: a restore keeps this computer's"));
        assert.equal(await rowNamed(w("Skills and MCP servers")).locator(".segs .opt.on").textContent(), w("Skills only"));
        await click(rowNamed(w("Skills and MCP servers")).locator(".segs .opt", { hasText: exact(w("None")) }));
        assert.deepEqual(await waitPosts("/api/autobackup/set", 2), { skills: false, mcp: false });
        await page.waitForFunction((s) => [...document.querySelectorAll("#syncList .auto-backup-library .sub")].some((e) => e.textContent === s), w("Skills and MCP servers stay out: a restore keeps this computer's"));
        await noneWider(page);
        assert.deepEqual(errors, []);
      });
    }
  }
}
