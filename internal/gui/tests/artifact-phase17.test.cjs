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
const ask = (page) => page.locator(".pop.save.in[role=alertdialog]");

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 17: db offline queue, block-level artifact.sync, and MCP resources/prompts (${engine})`, async (t) => {
    const state = { dbDown: true, dbWrites: [], publishBodies: [], mcpOps: [] };
    const streams = new Set();
    const caps = {
      db: {},
      artifact: { publish: true, kind: "live_doc" },
      mcp: { servers: [{ server: "docs-srv", tools: ["search"], resources: true, prompts: true }] },
    };
    const bodyHTML = `<!doctype html><html><head><title>Phase 17 Test</title></head><body>
      <artifact-sync id="sec1"><p>Original block</p></artifact-sync>
      <div id="other">Untouched sibling</div>
      <script>
        window.readyP17 = true;
        window.testDBOffline = async () => {
          const db = await claude.use("db");
          await db.doc("notes/n1").set({ text: "queued offline" }, { offlineQueue: true });
          return { pendingBefore: db.pendingCount(), dbKeys: Object.keys(db).sort() };
        };
        window.testDBFlush = async () => {
          const db = await claude.use("db");
          const res = await db.flush();
          return { res, pendingAfter: db.pendingCount() };
        };
        window.testBlockSync = async () => {
          const art = await claude.use("artifact");
          return art.sync(() => {
            document.getElementById("sec1").innerHTML = "<p>Updated block</p>";
          });
        };
        window.testMCPPrims = async () => {
          const mcp = await claude.use("mcp");
          const resList = await mcp.listResources("docs-srv");
          const resBody = await mcp.readResource("docs-srv", "doc://guide");
          const prList = await mcp.listPrompts("docs-srv");
          const prBody = await mcp.getPrompt("docs-srv", "summarize", { topic: "magpie" });
          return { resList, resBody, prList, prBody, mcpKeys: Object.keys(mcp).sort() };
        };
      </script></body></html>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      const sendJSON = (code, obj) => {
        res.writeHead(code, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" });
        res.end(JSON.stringify(obj));
      };
      if (req.method === "GET" && url.pathname === "/a/p17/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({ api: "/a/p17/_api", token: "stok", id: "p17", title: "Phase 17", src: "/a/p17/", version: 1, origin, lang: "en" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        const html = served(bodyHTML, { api: "/a/p17/_api", token: "ptok", caps, viewer: { id: "u_0123456789abcdef01234567" }, version: 1, home: "/a/p17/", origin });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(html);
      }
      if (req.method === "GET" && (url.pathname === "/a/p17/_api/shell" || url.pathname === "/a/p17/_api/events")) {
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
        if (url.pathname === "/a/p17/_api/comments") return sendJSON(200, { threads: [], version: 1, agent: { can: "no_session" }, me: "u_0123456789abcdef01234567" });
        if (url.pathname === "/a/p17/_api/shell") return sendJSON(200, { ok: true });
        if (url.pathname === "/a/p17/_api/db") {
          if (state.dbDown) return sendJSON(503, { error: { code: "unavailable", message: "offline" } });
          if (b.op === "set") state.dbWrites.push(b);
          return sendJSON(200, { ok: true });
        }
        if (url.pathname === "/a/p17/_api/publish") {
          state.publishBodies.push(b);
          return sendJSON(200, { version: 2 });
        }
        if (url.pathname === "/a/p17/_api/mcp") {
          state.mcpOps.push(b.op);
          if (b.op === "list") {
            return sendJSON(200, {
              servers: [{ server: "docs-srv", kind: "connector", authStatus: "connected", tools: [{ name: "search", description: "search docs" }] }],
              manifest: caps.mcp.servers,
            });
          }
          if (b.op === "list_resources") return sendJSON(200, { result: { resources: [{ uri: "doc://guide", name: "Guide" }] } });
          if (b.op === "read_resource") return sendJSON(200, { result: { contents: [{ uri: b.uri, text: "Guide body" }] } });
          if (b.op === "list_prompts") return sendJSON(200, { result: { prompts: [{ name: "summarize" }] } });
          if (b.op === "get_prompt") return sendJSON(200, { result: { messages: [{ role: "user", content: { text: "Topic: " + (b.input && b.input.topic) } }] } });
          return sendJSON(200, { result: {} });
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

    await page.goto(base + "/a/p17/");
    const child = await (await page.waitForSelector("#page")).contentFrame();
    await child.waitForFunction(() => window.readyP17 === true, null, { timeout: 15000 });

    // 1. db offline queue queues while DB is unavailable, then replays on flush()
    const q1 = await child.evaluate(() => window.testDBOffline());
    assert.equal(q1.pendingBefore, 1);
    assert.deepEqual(q1.dbKeys, ["collection", "doc"]);
    assert.equal(state.dbWrites.length, 0);

    state.dbDown = false;
    const q2 = await child.evaluate(() => window.testDBFlush());
    assert.equal(q2.res.flushed, 1);
    assert.equal(q2.pendingAfter, 0);
    assert.equal(state.dbWrites.length, 1);
    assert.equal(state.dbWrites[0].data.text, "queued offline");

    // 2. MCP resources/prompts go through viewer consent once and return real data
    const mcpP = child.evaluate(() => window.testMCPPrims());
    await ask(page).waitFor();
    await page.waitForTimeout(450);
    await ask(page).getByRole("button", { name: "Allow", exact: true }).click();
    const mcpOut = await mcpP;
    assert.deepEqual(mcpOut.mcpKeys, ["callTool", "describeTool", "invalidate", "listTools", "server", "watchTool"]);
    assert.equal(mcpOut.resList.resources[0].uri, "doc://guide");
    assert.equal(mcpOut.resBody.contents[0].text, "Guide body");
    assert.equal(mcpOut.prList.prompts[0].name, "summarize");
    assert.equal(mcpOut.prBody.messages[0].content.text, "Topic: magpie");

    // 3. Block-level artifact.sync(fn) sends surgical edits for changed <artifact-sync id="sec1">
    await child.evaluate(() => { window.testBlockSync().catch(() => {}); });
    await page.waitForFunction(() => true);
    for (let i = 0; i < 40 && state.publishBodies.length === 0; i++) {
      await page.waitForTimeout(50);
    }
    assert.equal(state.publishBodies.length, 1);
    assert.ok(Array.isArray(state.publishBodies[0].edits), "expected targeted edits array from block-level sync");
    assert.equal(state.publishBodies[0].edits.length, 1);
    assert.match(state.publishBodies[0].edits[0].old_str, /Original block/);
    assert.match(state.publishBodies[0].edits[0].new_str, /Updated block/);
    assert.deepEqual(errors, []);
  });
}
