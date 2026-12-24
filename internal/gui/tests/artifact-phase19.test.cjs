"use strict";

const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const dir = path.resolve(__dirname, "../../artifact");
const runtime = fs.readFileSync(path.join(dir, "runtime.js"), "utf8").replace(/\n+$/, "");
const shellJS = fs.readFileSync(path.join(dir, "shell.js"), "utf8").replace(/\n+$/, "");
const shellCSS = fs.readFileSync(path.join(dir, "shell.css"), "utf8");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";
const shellCSPSource = /func ShellCSP\(nonce string\) string \{\n\treturn (".*")\n\}/.exec(fs.readFileSync(path.join(dir, "shell.go"), "utf8"));
assert.ok(shellCSPSource, "ShellCSP in shell.go");
function shellCSP(nonce) {
  return shellCSPSource[1].split(/" \+ nonce \+ "/).map((s) => s.replace(/^"|"$/g, "")).join(nonce);
}
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&#34;");
function shellPage(cfg) {
  const nonce = crypto.randomBytes(18).toString("base64url");
  const json = JSON.stringify(cfg).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>${esc(cfg.title)}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${esc(cfg.title)}" allow="autoplay; clipboard-write; fullscreen"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json});</script></body></html>`;
  return { html, nonce };
}
function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 19: shell trace inspector, version diff drawer, and DB browser (${engine})`, async (t) => {
    const docs = { "items/a": { title: "Alpha", qty: 2 } };
    const streams = new Set();
    const bodyHTML = `<!doctype html><html><head><title>Trace & DB</title></head><body>
      <h1 id="traced" style="padding:16px">Alpha Item</h1>
      <script>
        window.traceEvents = [];
        (async () => {
          const [db, tr] = await Promise.all([claude.use("db"), claude.use("trace")]);
          window.__tr = tr;
          tr.onInspect((on) => window.traceEvents.push(on));
          tr.shows(db.doc("items/a"), "title").with({ label: "Item Title" }).on(document.getElementById("traced"));
          window.readyP19 = true;
        })();
      </script></body></html>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      const sendJSON = (code, obj) => {
        res.writeHead(code, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" });
        res.end(JSON.stringify(obj));
      };
      if (req.method === "GET" && url.pathname === "/a/p19/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({
            api: "/a/p19/_api", token: "stok", id: "p19", title: "Phase 19", src: "/a/p19/", version: 2, origin, lang: "en", base: "/a/",
          });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        const html = served(bodyHTML, { api: "/a/p19/_api", token: "ptok", caps: { db: {}, trace: {} }, viewer: { id: "u_me" }, version: 2, home: "/a/p19/", origin });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(html);
      }
      if (req.method === "GET" && (url.pathname === "/a/p19/_api/shell" || url.pathname === "/a/p19/_api/events")) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
        res.write("retry: 2000\n\n");
        streams.add(res);
        req.on("close", () => streams.delete(res));
        return;
      }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const b = raw ? JSON.parse(raw) : {};
        if (url.pathname === "/a/p19/_api/comments") {
          return sendJSON(200, {
            threads: [], version: 2,
            versions: [{ n: 2, at: new Date().toISOString() }, { n: 1, at: new Date().toISOString() }],
            agent: { can: "no_session" }, me: "u_me",
          });
        }
        if (url.pathname === "/a/p19/_api/shell") {
          if (b.op === "diff") {
            return sendJSON(200, {
              fromVersion: b.compareVersion || 1,
              toVersion: b.version || 2,
              files: [{
                name: "index.html",
                status: "modified",
                rows: [
                  { k: "-", t: "<h1>Old v1</h1>" },
                  { k: "+", t: "<h1>New v2</h1>" },
                ],
              }],
            });
          }
          if (b.op === "db_browse") {
            const list = Object.keys(docs).sort().map((p) => ({ path: p, data: docs[p], version: 1 }));
            return sendJSON(200, { total: list.length, docs: list });
          }
          if (b.op === "db_put") {
            docs[b.path] = b.data;
            return sendJSON(200, { ok: true, path: b.path });
          }
          if (b.op === "db_delete") {
            delete docs[b.path];
            return sendJSON(200, { ok: true, path: b.path });
          }
          return sendJSON(200, { ok: true });
        }
        res.writeHead(404);
        res.end();
      });
    });

    t.after(() => { for (const s of streams) s.destroy(); server.close(); });
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const base = `http://127.0.0.1:${server.address().port}`;
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1200, height: 800 } });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(base + "/a/p19/");
    const child = await (await page.waitForSelector("#page")).contentFrame();
    await child.waitForFunction(() => window.readyP19 === true, null, { timeout: 15000 });

    // 1. Toggle Trace Inspector via More menu -> activates data-inspecting & hover provenance card
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Inspect data trace" }).click();
    await child.waitForFunction(() => window.__tr && window.__tr.inspecting() === true);
    assert.deepEqual(await child.evaluate(() => window.traceEvents), [true]);
    await child.locator("#traced").hover();
    const tipText = await child.locator("#__magpie_trace_tip").textContent();
    assert.match(tipText, /items\/a\.title/);
    assert.match(tipText, /Item Title/);

    // Turn off Trace Inspector -> cleans up overlay and triggers onInspect(false)
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Stop inspecting trace" }).click();
    await child.waitForFunction(() => window.__tr && window.__tr.inspecting() === false);
    assert.deepEqual(await child.evaluate(() => window.traceEvents), [true, false]);
    assert.equal(await child.locator("#__magpie_trace_tip").count(), 0);

    // 2. Compare versions diff drawer
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Compare versions" }).click();
    await page.locator(".src-code.diff .dl.add").waitFor({ state: "visible" });
    assert.match(await page.locator(".src-code.diff").textContent(), /New v2/);
    await page.locator(".source-drawer .top button").click();

    // 3. Browse data drawer -> edit and save doc -> delete doc
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Browse data" }).click();
    await page.locator(".db-item", { hasText: "items/a" }).waitFor({ state: "visible" });
    await page.locator(".db-json").fill('{"title":"Beta","qty":9}');
    await page.getByRole("button", { name: "Save document" }).click();
    await page.waitForFunction(() => true);
    for (let i = 0; i < 30 && docs["items/a"].title !== "Beta"; i++) await page.waitForTimeout(50);
    assert.equal(docs["items/a"].title, "Beta");
    await page.locator(".db-ed .acts").getByRole("button", { name: "Delete" }).click();
    for (let i = 0; i < 30 && "items/a" in docs; i++) await page.waitForTimeout(50);
    assert.equal("items/a" in docs, false);
    assert.deepEqual(errors, []);
  });
}
