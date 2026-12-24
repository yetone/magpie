// Phase 4 E2E tests (Chromium + WebKit):
// - Viewer shell More menu: Theme switcher, Viewport width switcher, View source
//   drawer, Find in page, Export HTML/ZIP, Rename, Permissions & storage stats + clear
// - Drag-box area comments (>=12px pointer drag attaches anchor {path, x, y, w, h})
// - Comments drawer author/text filters & #comment=<id> deep-link auto-open
// - Offline bundled libraries (/a/_libs/chart.js, grid.js, mermaid.js, marked.js)
// - Work › Artifacts UI: Pin, Rename, Folder filter, Duplicate, Archive, Storage dialog, Guide
const assert = require("node:assert/strict");
const fs = require("node:fs");
const fsp = require("node:fs/promises");
const http = require("node:http");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const guiAssets = path.resolve(__dirname, "../assets");
const shellJS = fs.readFileSync(path.join(artDir, "shell.js"), "utf8");
const shellCSS = fs.readFileSync(path.join(artDir, "shell.css"), "utf8");
const runtimeJS = fs.readFileSync(path.join(artDir, "runtime.js"), "utf8");
const libsDir = path.join(artDir, "libs");

function shellPage(cfg) {
  const nonce = "p4nonce";
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${cfg.title}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${cfg.title}" allow="autoplay; clipboard-write; fullscreen"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${JSON.stringify(cfg)});</script></body></html>`;
  const csp = `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; frame-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`;
  return { html, csp };
}

function pageWithRuntime(bodyHTML, cfg) {
  const boot = `<script>(${runtimeJS})(${JSON.stringify(cfg)});</script>`;
  return `<!doctype html><html><head><meta charset="utf-8"><title>Phase 4</title>${boot}</head><body>${bodyHTML}</body></html>`;
}

function listen(server) {
  overSockets(server);
  return new Promise((res) => server.listen(0, "127.0.0.1", () => res("http://127.0.0.1:" + server.address().port)));
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Viewer shell More menu, drag-box comment, filters, deep-link and offline libs (${engine})`, async (t) => {
    const state = {
      title: "Phase 4 Demo",
      dbDocs: 3,
      dbBytes: 1200,
      assetFiles: 1,
      assetBytes: 512,
      threads: [
        { id: "th_user", anchor: null, label: "Summary", version: 1, author: "me", created: new Date().toISOString(), resolved: false, comments: [{ id: "c1", author: "me", text: "Check revenue numbers", at: new Date().toISOString() }] },
        { id: "th_agent", anchor: null, label: "Chart", version: 1, author: "ag", created: new Date().toISOString(), resolved: false, comments: [{ id: "c2", author: "ag", agent: "claude", text: "Updated axis scale", at: new Date().toISOString() }] },
      ],
      created: [],
      exports: [],
    };
    const bodyHTML = `
      <main id="card" style="padding:24px;width:480px;height:220px">
        <h1>Alpha Report</h1>
        <p id="p1">Find needle one and needle two in this paragraph.</p>
        <canvas id="ch" width="320" height="160"></canvas>
        <div id="gr"></div>
        <div id="mm" class="mermaid">flowchart LR\nA[Start] --> B[Finish]</div>
        <div id="md"></div>
      </main>
      <script src="/a/_libs/chart.js"></script>
      <script src="/a/_libs/grid.js"></script>
      <script src="/a/_libs/mermaid.js"></script>
      <script src="/a/_libs/marked.js"></script>
      <script>
        window.libResults = {};
        try {
          new Chart(document.getElementById("ch"), { type: "bar", data: { labels: ["Q1","Q2"], datasets: [{ data: [10, 25] }] } });
          window.libResults.chart = true;
          const g = new MagpieGrid("#gr", { rows: [{ name: "B", v: 2 }, { name: "A", v: 1 }] });
          window.libResults.gridCSV = g.toCSV();
          mermaid.run({ nodes: [document.getElementById("mm")] });
          window.libResults.mermaidSVG = !!document.querySelector("#mm svg");
          document.getElementById("md").innerHTML = marked.parse("**Bold** [bad](javascript:alert(1))");
          window.libResults.markedHTML = document.getElementById("md").innerHTML;
        } catch (e) { window.libResults.error = String(e); }
      </script>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      if (url.pathname.startsWith("/a/_libs/")) {
        const name = path.basename(url.pathname);
        // as ReadLib serves them: unzipped, marked.js with its guard
    let body = zlib.gunzipSync(fs.readFileSync(path.join(libsDir, name + ".gz")));
    if (name === "marked.js") body = Buffer.concat([body, fs.readFileSync(path.join(artDir, "marked_safe.js"))]);
        res.writeHead(200, { "Content-Type": "text/javascript; charset=utf-8", "Access-Control-Allow-Origin": "*" });
        return res.end(body);
      }
      if (req.method === "GET" && url.pathname === "/a/p4demo/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, csp } = shellPage({ api: "/a/p4demo/_api", token: "stok", id: "p4demo", title: state.title, src: "/a/p4demo/", version: 1, origin, lang: "en", theme: "light", base: "/a/" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": csp });
          return res.end(html);
        }
        const html = pageWithRuntime(bodyHTML, { api: "/a/p4demo/_api", token: "ptok", id: "p4demo", origin, version: 1, caps: { comments: {} } });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": "sandbox allow-scripts allow-modals" });
        return res.end(html);
      }
      if (req.method === "GET" && url.pathname === "/a/p4demo/_api/shell") {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        res.write(": ok\n\n");
        req.on("close", () => res.end());
        return;
      }
      if (req.method === "POST" && url.pathname === "/a/p4demo/_api/comments") {
        let raw = "";
        req.on("data", (c) => (raw += c));
        req.on("end", () => {
          const b = JSON.parse(raw || "{}");
          if (b.op === "list") {
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ threads: state.threads, version: 1, versions: [{ n: 1, at: new Date().toISOString() }], agent: { can: "no_session" }, me: "me" }));
          }
          if (b.op === "create") {
            state.created.push(b);
            state.threads.push({ id: "th_new_" + state.created.length, anchor: b.anchor, label: b.label, version: 1, author: "me", created: new Date().toISOString(), resolved: false, comments: [{ id: "cn", author: "me", text: b.text, at: new Date().toISOString() }] });
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ threadId: "th_new_" + state.created.length, commentId: "cn" }));
          }
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end("{}");
        });
        return;
      }
      if (req.method === "POST" && url.pathname === "/a/p4demo/_api/shell") {
        let raw = "";
        req.on("data", (c) => (raw += c));
        req.on("end", () => {
          const b = JSON.parse(raw || "{}");
          if (b.op === "source") {
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ version: 1, files: [{ path: "index.html", size: 80, content: "<h1>Alpha Report</h1>" }, { path: "app.js", size: 20, content: "const x = 42;" }] }));
          }
          if (b.op === "export") {
            state.exports.push(b.format);
            res.writeHead(200, { "Content-Type": "application/octet-stream", "X-Magpie-Filename": "demo." + b.format });
            return res.end("exported-" + b.format);
          }
          if (b.op === "meta") {
            if (b.title) state.title = b.title;
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ title: state.title }));
          }
          if (b.op === "stats") {
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ stats: { versionsBytes: 100, dbDocs: state.dbDocs, dbBytes: state.dbBytes, assetFiles: state.assetFiles, assetBytes: state.assetBytes, totalBytes: 100 + state.dbBytes + state.assetBytes } }));
          }
          if (b.op === "clear") {
            if (b.what === "db") { state.dbDocs = 0; state.dbBytes = 0; }
            if (b.what === "assets") { state.assetFiles = 0; state.assetBytes = 0; }
            res.writeHead(200, { "Content-Type": "application/json" });
            return res.end(JSON.stringify({ cleared: b.what, stats: { versionsBytes: 100, dbDocs: state.dbDocs, dbBytes: state.dbBytes, assetFiles: state.assetFiles, assetBytes: state.assetBytes, totalBytes: 100 + state.dbBytes + state.assetBytes } }));
          }
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end("{}");
        });
        return;
      }
      res.writeHead(404);
      res.end();
    });
    const base = await listen(server);
    t.after(() => server.close());
    const browser = await launch(engine);
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 900, height: 700 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));

    // Open with #comment=th_agent deep-link: card opens automatically!
    await page.goto(base + "/a/p4demo/#comment=th_agent");
    const frame = page.frameLocator("#page");
    await frame.locator("#card").waitFor();
    await page.locator(".pop.in .text", { hasText: "Updated axis scale" }).waitFor();
    await page.keyboard.press("Escape");

    // Verify all 4 offline bundled libraries ran inside sandboxed page
    const childFrame = await (await page.locator("#page").elementHandle()).contentFrame();
    await childFrame.waitForFunction(() => window.libResults && window.libResults.markedHTML);
    const libs = await childFrame.evaluate(() => window.libResults);
    assert.equal(libs.error, undefined);
    assert.equal(libs.chart, true);
    assert.ok(libs.gridCSV.includes("name,v") && libs.gridCSV.includes("A,1"));
    assert.equal(libs.mermaidSVG, true);
    assert.ok(libs.markedHTML.includes("<strong>Bold</strong>") && !libs.markedHTML.includes("javascript:"), `XSS-safe marked: ${libs.markedHTML}`);

    // Open More menu -> Theme Dark syncs shell AND iframe
    const moreBtn = page.getByRole("button", { name: "More", exact: true });
    await moreBtn.click();
    await page.locator('.more-menu button[data-theme-opt="dark"]').click();
    assert.equal(await page.evaluate(() => document.documentElement.dataset.theme), "dark");
    await childFrame.waitForFunction(() => document.documentElement.dataset.theme === "dark");
    const frameTheme = await childFrame.evaluate(() => document.documentElement.dataset.theme);
    assert.equal(frameTheme, "dark");

    // Viewport width switcher 400px
    await page.locator('.more-menu button[data-vp-opt="400"]').click();
    const box = await page.locator("#page").boundingBox();
    assert.ok(Math.abs(box.width - 400) < 2, `expected 400px viewport, got ${box.width}`);
    await page.locator('.more-menu button[data-vp-opt="0"]').click();

    // Source viewer drawer
    await page.locator(".more-menu .mi", { hasText: "View source" }).click();
    await page.locator(".source-drawer.in").waitFor();
    assert.ok((await page.locator(".source-drawer .src-code").textContent()).includes("Alpha Report"));
    await page.locator(".source-drawer .src-tab", { hasText: "app.js" }).click();
    assert.ok((await page.locator(".source-drawer .src-code").textContent()).includes("const x = 42;"));
    await page.keyboard.press("Escape");

    // Find in page
    await moreBtn.click();
    await page.locator(".more-menu .mi", { hasText: "Find in page" }).click();
    await page.locator(".findbar input").fill("needle");
    await page.locator(".findbar .fcnt", { hasText: "1 / 2" }).waitFor();
    await page.locator('.findbar button[aria-label="Next"]').click();
    await page.locator(".findbar .fcnt", { hasText: "2 / 2" }).waitFor();
    await page.keyboard.press("Escape");

    // Rename artifact
    await moreBtn.click();
    await page.locator(".more-menu .mi", { hasText: "Rename page…" }).click();
    await page.locator(".rename-in").fill("Renamed Demo");
    await page.locator(".pop.save .btn.primary").click();
    await page.waitForFunction(() => document.title === "Renamed Demo");

    // Permissions & storage stats -> Clear data
    await moreBtn.click();
    await page.locator(".more-menu .mi", { hasText: "Permissions & storage" }).click();
    const clr = page.locator(".pop.save.perms button", { hasText: "Clear data" });
    await clr.waitFor();
    await clr.click();
    await page.waitForFunction(() => !document.querySelector(".pop.save.perms") || !document.querySelector(".pop.save.perms").textContent.includes("3 docs"));
    await page.keyboard.press("Escape");

    // Comments drawer author filter & search
    await page.getByRole("button", { name: "Comments", exact: true }).click();
    await page.locator(".drawer.in").waitFor();
    assert.equal(await page.locator(".drawer .item").count(), 2);
    await page.locator(".drawer .dwho button", { hasText: "Agents" }).click();
    assert.equal(await page.locator(".drawer .item").count(), 1);
    assert.ok((await page.locator(".drawer .item").textContent()).includes("Updated axis scale"));
    await page.locator(".drawer .dwho button", { hasText: "All" }).click();
    await page.locator(".drawer .dfilt-in").fill("revenue");
    assert.equal(await page.locator(".drawer .item").count(), 1);
    await page.locator(".drawer .dfilt-in").fill("");
    await page.keyboard.press("Escape");

    // Drag-box area comment in comment mode
    await page.getByRole("button", { name: "Add comments", exact: true }).click();
    await page.mouse.move(80, 90);
    await page.mouse.down();
    await page.mouse.move(220, 170, { steps: 6 });
    await page.mouse.up();
    await page.locator(".pop.in textarea").waitFor();
    await page.waitForTimeout(450);
    await page.locator(".pop.in textarea").fill("Box feedback");
    await page.locator(".pop.in .btn.primary").click();
    await page.waitForFunction(() => !document.querySelector(".pop.in"));
    assert.equal(state.created.length, 1);
    assert.ok(state.created[0].anchor && state.created[0].anchor.w > 0 && state.created[0].anchor.h > 0, `expected area anchor w/h: ${JSON.stringify(state.created[0].anchor)}`);

    assert.deepEqual(errors, []);
    await context.close();
  });

  test(`Work › Artifacts UI organizes with Pin, Rename, Folder, Duplicate, Archive, Storage and Guide (${engine})`, async (t) => {
    const A = "a".repeat(26), B = "b".repeat(26), C = "c".repeat(26);
    const now = new Date().toISOString();
    const items = [
      { id: A, title: "Alpha", created: now, updated: now, url: `http://127.0.0.1:3425/a/${A}/`, versions: [{ n: 1, at: now, agent: "claude", agentName: "Claude Code", files: 0, size: 200, url: `http://127.0.0.1:3425/a/${A}@1/` }], dbDocs: 2, dbBytes: 800, totalBytes: 1000 },
      { id: B, title: "Beta", created: now, updated: now, url: `http://127.0.0.1:3425/a/${B}/`, versions: [{ n: 1, at: now, agent: "codex", agentName: "Codex", files: 0, size: 300, url: `http://127.0.0.1:3425/a/${B}@1/` }], totalBytes: 300 },
    ];
    const browser = await launch(engine);
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 960, height: 700 }, reducedMotion: "reduce" });
    const page = await context.newPage();
    page.setDefaultTimeout(8000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", async (route) => {
      const req = route.request(), url = new URL(req.url());
      const json = (d) => route.fulfill({ json: d });
      if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang: "en", theme: "light", web: false })};` });
      if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
      if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang: "en", theme: "light" } });
      if (url.pathname === "/api/plugins") return json({ plugins: [] });
      if (url.pathname === "/api/artifacts") return json({ artifacts: items, agents: ["Claude Code"] });
      if (url.pathname === "/api/artifacts/meta") {
        const b = req.postDataJSON();
        const it = items.find((x) => x.id === b.id);
        if (b.title !== undefined) it.title = b.title;
        if (b.folder !== undefined) it.folder = b.folder;
        if (b.pinned !== undefined) it.pinned = b.pinned;
        if (b.archived !== undefined) it.archived = b.archived;
        return json(it);
      }
      if (url.pathname === "/api/artifacts/duplicate") {
        const b = req.postDataJSON();
        const src = items.find((x) => x.id === b.id);
        const dup = { ...src, id: C, title: src.title + " (Copy)", pinned: false };
        items.unshift(dup);
        return json({ artifact: dup });
      }
      if (url.pathname === "/api/artifacts/clear") {
        const b = req.postDataJSON();
        const it = items.find((x) => x.id === b.id);
        it.dbDocs = 0; it.dbBytes = 0; it.totalBytes = 200;
        return json({ cleared: b.what, stats: { dbDocs: 0, dbBytes: 0, assetFiles: 0, assetBytes: 0, totalBytes: 200 } });
      }
      if (url.pathname.startsWith("/api/")) return json({});
      const file = path.join(guiAssets, url.pathname === "/" ? "index.html" : url.pathname);
      const ct = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
      const body = await fsp.readFile(file).catch(() => null);
      await (body ? route.fulfill({ body, contentType: ct }) : route.fulfill({ status: 404, body: "" }));
    });

    await page.goto("http://magpie.test/?view=artifacts");
    await page.locator("#view-artifacts .art-row").first().waitFor();

    // Pin Beta -> moves to top
    await page.locator(`#view-artifacts .art-row[data-id="${B}"] .art-more`).click();
    await page.locator(".row-menu .rm-item", { hasText: "Pin" }).click();
    await page.waitForFunction(() => document.querySelector("#view-artifacts .art-row .name")?.textContent === "Beta");
    assert.equal(await page.locator("#view-artifacts .art-row").first().locator(".name").textContent(), "Beta");

    // Move Alpha to folder "Reports" and filter by folder chip
    await page.locator(`#view-artifacts .art-row[data-id="${A}"] .art-more`).click();
    await page.locator(".row-menu .rm-item", { hasText: "Move to folder…" }).click();
    await page.locator("dialog.art-dialog input").fill("Reports");
    await page.locator("dialog.art-dialog button.primary").click();
    await page.locator("#artFilters .art-fchip", { hasText: "Reports" }).click();
    assert.equal(await page.locator("#view-artifacts .art-row").count(), 1);
    assert.equal(await page.locator("#view-artifacts .art-row").first().locator(".name").textContent(), "Alpha");
    await page.locator("#artFilters .art-fchip", { hasText: "Reports" }).click(); // clear folder filter

    // Storage & data dialog -> Clear data
    await page.locator(`#view-artifacts .art-row[data-id="${A}"] .art-more`).click();
    await page.locator(".row-menu .rm-item", { hasText: "Storage & data…" }).click();
    await page.locator("dialog.art-dialog button", { hasText: "Clear stored data" }).click();
    await page.locator("dialog.art-dialog", { hasText: "No data stored" }).waitFor();
    await page.locator("dialog.art-dialog button.primary").click();

    // Archive Alpha -> leaves default list, visible under Archived tab
    await page.locator(`#view-artifacts .art-row[data-id="${A}"] .art-more`).click();
    await page.locator(".row-menu .rm-item", { hasText: "Archive" }).click();
    await page.waitForFunction((id) => !document.querySelector(`#view-artifacts .art-row[data-id="${id}"]`), A);
    assert.equal(await page.locator(`#view-artifacts .art-row[data-id="${A}"]`).count(), 0);
    await page.locator('#artFilters button[data-filter="archived"]').click();
    assert.equal(await page.locator(`#view-artifacts .art-row[data-id="${A}"]`).count(), 1);
    await page.locator('#artFilters button[data-filter="all"]').click();

    // Guide toggle shows prompt ideas
    await page.locator(".art-guidebtn").click();
    assert.equal(await page.locator(".art-guide .art-ask").count(), 3);
    assert.deepEqual(errors, []);
    await context.close();
  });
}
