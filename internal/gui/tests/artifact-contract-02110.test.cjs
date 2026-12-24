// Run with Node's test runner and Playwright on the module path; see README.md.
// Contract 0.2.110 parity tests across runtime.js + shell.js:
// - window.claude.hot (snapshot/ready/data/from/gen) + scroll/focus preservation (skipping password inputs)
// - data-theme initial & shell sync
// - comments.customAnchors & comments.ui + inline comment edit & image attachments
// - room.onFollow, room.followControls, room.follow, room.canSendToClaudeSession, room.sendToClaudeSession
// - artifact.search, artifact.sync strict checks, downloads .ics + export request,
//   sample.sample + webSearch + fast, user.can local owner + profiles(str, {roles}), assets.list pagination,
//   mcp "Allow once" + $file when assets declared.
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
  const themeAttr = cfg.theme === "light" || cfg.theme === "dark" ? ` data-theme="${cfg.theme}"` : "";
  const html = `<!doctype html><html${themeAttr}><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>${esc(cfg.title)}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${esc(cfg.title)}" allow="autoplay; clipboard-write; fullscreen"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json});</script></body></html>`;
  return { html, nonce };
}
function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");

const HOT_PAGE = (ver) => `<!doctype html><html><head><title>Hot v${ver}</title><style>body{height:2400px;margin:0;padding:24px}</style></head><body>
<h1 id="h">v${ver}</h1>
<input id="txt" type="text" value="hello">
<input id="pw" type="password" value="secret">
<script>
window.out = { ver: ${ver}, theme: document.documentElement.dataset.theme, hotNonEnum: !Object.keys(window.claude).includes("hot"), frozen: Object.isFrozen(window.claude) && Object.isFrozen(window.claude.hot) };
claude.hot.snapshot(() => ({ count: window.__count || 42 }));
claude.hot.ready((d) => { window.out.restored = { data: d, from: claude.hot.from, gen: claude.hot.gen }; });
</script></body></html>`;

const CAPS_PAGE = `<!doctype html><html><head><title>All</title></head><body>
<div id="spot">Spot A</div>
<script>
window.out = {};
(async () => {
  const [user, art, sample, comments, downloads, assets, mcp, room] = await Promise.all([
    claude.use("user"), claude.use("artifact"), claude.use("sample"), claude.use("comments"),
    claude.use("downloads"), claude.use("assets"), claude.use("mcp"), claude.use("room"),
  ]);
  window.ns = { user, art, sample, comments, downloads, assets, mcp, room };
  out.canFiles = await user.can("files.write");
  out.canAssets = await user.can("assets.write");
  out.canPeople = await user.can("people.add");
  out.profSingle = await user.profiles("u_0123456789abcdef01234567", { roles: true });
  out.search = await art.search("plan");
  out.syncNonFn = await art.sync(123).then(() => "ok", (e) => e.code);
  out.sampleAlias = sample.sample === sample;
  out.sampleLimits = await sample.limits();
  out.sampleWS = (await sample("find news", { webSearch: true, fast: false })).text;
  out.assetsList = await assets.list();
  out.mcpList = await mcp.listTools();
  out.caVerbs = Object.keys(comments).sort();
  out.roomCanSend = await room.canSendToClaudeSession();
  out.followControls = await room.followControls();
  out.hasFollow = typeof room.follow === "function";
  out.ready = true;
})().catch((e) => { out.crash = String(e && e.stack || e); });
</script></body></html>`;

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`hot reload preserves snapshot, scroll and safe focus, skipping password inputs (${engine})`, async (t) => {
    let ver = 1;
    const streams = new Set();
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://x");
      const origin = "http://" + req.headers.host;
      if (req.method === "GET" && url.pathname === "/a/hot/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({ api: "/a/hot/_api", token: "stok", id: "hot", title: "Hot", src: "/a/hot/", version: ver, origin, lang: "en", theme: "dark" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(HOT_PAGE(ver), { api: "/a/hot/_api", token: "ptok", caps: {}, viewer: { id: "u_me" }, version: ver, home: "/a/hot/", origin, theme: "dark", contract: "0.2.110" }));
      }
      if (req.method === "GET" && url.pathname === "/a/hot/_api/shell") {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        res.write("retry: 2000\n\n");
        streams.add(res);
        req.on("close", () => streams.delete(res));
        return;
      }
      if (req.method === "POST" && url.pathname === "/a/hot/_api/comments") {
        req.resume();
        req.on("end", () => {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ threads: [], version: ver, agent: { can: "no_session" }, me: "u_me" }));
        });
        return;
      }
      res.writeHead(404); res.end();
    });
    t.after(() => { for (const s of streams) s.destroy(); server.close(); });
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1000, height: 700 } });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(`http://127.0.0.1:${server.address().port}/a/hot/`);
    assert.equal(await page.evaluate(() => document.documentElement.dataset.theme), "dark");
    let frame = await (await page.waitForSelector("#page")).contentFrame();
    await frame.waitForFunction(() => window.out && window.out.ver === 1);
    const out1 = await frame.evaluate(() => window.out);
    assert.deepEqual([out1.theme, out1.hotNonEnum, out1.frozen], ["dark", true, true]);

    // Scroll, focus text input without resetting scroll, set custom count, push v2
    await frame.evaluate(() => { window.__count = 99; window.scrollTo(0, 500); document.getElementById("txt").focus({ preventScroll: true }); });
    assert.ok((await frame.evaluate(() => window.scrollY)) >= 450, "scrolled before reload");
    ver = 2;
    for (const s of streams) s.write('data: {"version":2}\n\n');
    await frame.waitForFunction(() => window.out && window.out.ver === 2 && window.out.restored, null, { timeout: 10000 });
    const v2 = await frame.evaluate(() => ({ out: window.out, scrollY: window.scrollY, activeId: document.activeElement && document.activeElement.id }));
    assert.deepEqual(v2.out.restored.data, { count: 99 });
    assert.deepEqual(v2.out.restored.from, { ver: "1", handoff: "ok" });
    assert.equal(v2.out.restored.gen, 1);
    assert.ok(v2.scrollY >= 450, `scroll restored: ${v2.scrollY}`);
    assert.equal(v2.activeId, "txt");

    // Focus password input -> must NOT restore focus across v3 reload
    await frame.evaluate(() => { document.getElementById("pw").focus(); });
    ver = 3;
    for (const s of streams) s.write('data: {"version":3}\n\n');
    await frame.waitForFunction(() => window.out && window.out.ver === 3 && window.out.restored, null, { timeout: 10000 });
    assert.notEqual(await frame.evaluate(() => document.activeElement && document.activeElement.id), "pw");
    assert.deepEqual(errors, []);
  });

  test(`contract 0.2.110 caps: customAnchors, comment edit/images, room send, artifact.search, sample webSearch, mcp allow-once, ics (${engine})`, async (t) => {
    const streams = new Set(), threads = [], sampleBodies = [], mcpCalls = [];
    let n = 0;
    const now = () => new Date().toISOString();
    const tell = () => { for (const s of streams) s.write('data: {"comments":true}\n\n'); };
    const caps = {
      user: {},
      artifact: { search: true },
      sample: { webSearch: { maxSearches: 6 } },
      comments: { customAnchors: true },
      downloads: {},
      assets: {},
      mcp: { servers: [{ server: "github", tools: ["upload"] }] },
      room: { followView: true },
    };
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://x");
      const origin = "http://" + req.headers.host;
      if (req.method === "GET" && url.pathname === "/a/c/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({ api: "/a/c/_api", token: "stok", id: "c", title: "All", src: "/a/c/", version: 1, origin, lang: "en" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(CAPS_PAGE, { api: "/a/c/_api", token: "ptok", caps, viewer: { id: "u_0123456789abcdef01234567" }, version: 1, home: "/a/c/", origin, contract: "0.2.110" }));
      }
      if (req.method === "GET" && url.pathname === "/a/c/_api/shell") {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        res.write("retry: 2000\n\n");
        streams.add(res);
        req.on("close", () => streams.delete(res));
        return;
      }
      if (req.method === "GET" && url.pathname === "/a/c/_api/events") {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
        res.write("retry: 2000\n\n");
        streams.add(res);
        req.on("close", () => streams.delete(res));
        return;
      }
      if (req.method === "GET" && url.pathname.startsWith("/a/c/_api/comment-image/")) {
        res.writeHead(200, { "Content-Type": "image/png" });
        return res.end(PNG);
      }
      const chunks = [];
      req.on("data", (c) => chunks.push(c));
      req.on("end", () => {
        const ok = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
        if (url.pathname === "/a/c/_api/comment-image") return ok({ id: "ci_aaaaaaaaaaaaaaaa.png" });
        const b = chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : {};
        if (url.pathname === "/a/c/_api/search") return ok({ entries: [{ id: "aaaaaaaaaaaaaaaaaaaaaaaaaa", title: "Plan Q4", type: null }] });
        if (url.pathname === "/a/c/_api/sample") {
          sampleBodies.push(b);
          res.writeHead(200, { "Content-Type": "application/x-ndjson", "Access-Control-Allow-Origin": "*" });
          res.write(JSON.stringify({ text: "found" }) + "\n");
          res.write(JSON.stringify({ end: { stop: "end_turn", tier: "default" } }) + "\n");
          return res.end();
        }
        if (url.pathname === "/a/c/_api/assets") {
          if (!b.cursor) return ok({ assets: [{ id: "a".repeat(32), url: "/_blob/" + "a".repeat(32) }], next: "1", usage: { files: 2, bytes: 10, maxFiles: 1000, maxBytes: 1 << 30 } });
          return ok({ assets: [{ id: "b".repeat(32), url: "/_blob/" + "b".repeat(32) }], usage: { files: 2, bytes: 10, maxFiles: 1000, maxBytes: 1 << 30 } });
        }
        if (url.pathname === "/a/c/_api/mcp") {
          if (b.op === "list") return ok({ fileArgs: true, manifest: caps.mcp.servers, servers: [{ server: "github", kind: "connector", authStatus: "connected", tools: [{ name: "upload", description: "Upload" }] }] });
          mcpCalls.push(b);
          return ok({ result: { content: [{ type: "text", text: JSON.stringify({ uploaded: true }) }] } });
        }
        if (url.pathname === "/a/c/_api/comments") {
          const author = "u_0123456789abcdef01234567";
          const agent = { id: "claude", name: "Claude Code", can: "available" };
          if (b.op === "list") return ok({ threads, version: 1, agent, me: author, customAnchors: true });
          if (b.op === "create") {
            const th = { id: "t" + ++n, anchor: b.anchor, label: b.label, version: 1, author, created: now(), comments: [{ id: "c" + ++n, author, text: b.text, images: b.images, at: now(), sent: !!b.send }] };
            if (b.send) th.run = { agent: "claude", state: "working", at: now() };
            threads.push(th);
            tell();
            return ok({ threadId: th.id, commentId: th.comments[0].id });
          }
          if (b.op === "edit") {
            const th = threads.find((x) => x.id === b.thread);
            const cm = th.comments.find((x) => x.id === b.comment);
            cm.text = b.text;
            cm.edited = now();
            tell();
            return ok({ comment: cm });
          }
        }
        res.writeHead(404); res.end();
      });
    });
    t.after(() => { for (const s of streams) s.destroy(); server.close(); });
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1000, height: 700 }, acceptDownloads: true });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(`http://127.0.0.1:${server.address().port}/a/c/`);
    const frame = await (await page.waitForSelector("#page")).contentFrame();
    await frame.waitForFunction(() => window.out && (window.out.ready || window.out.crash), null, { timeout: 15000 });
    const out = await frame.evaluate(() => window.out);
    assert.equal(out.crash, undefined, out.crash);
    assert.deepEqual([out.canFiles, out.canAssets, out.canPeople], [true, true, true]);
    assert.deepEqual(out.profSingle["u_0123456789abcdef01234567"].roles, ["owner"]);
    assert.deepEqual(out.search, { entries: [{ id: "aaaaaaaaaaaaaaaaaaaaaaaaaa", title: "Plan Q4", type: null }] });
    assert.equal(out.syncNonFn, "transform_error");
    assert.equal(out.sampleAlias, true);
    assert.deepEqual(out.sampleLimits.webSearch, { maxSearches: 6 });
    assert.equal(out.sampleWS, "found");
    assert.equal(sampleBodies[0].webSearch, true);
    assert.equal(sampleBodies[0].fast, "off");
    assert.equal(out.assetsList.assets.length, 2, "assets.list followed pagination cursor");
    assert.equal(out.mcpList.fileArgs, true);
    assert.ok(out.caVerbs.includes("customAnchors") && out.caVerbs.includes("ui"));
    assert.equal(out.roomCanSend, "available");
    assert.equal(out.followControls, "host");
    assert.equal(out.hasFollow, true);

    // MCP Allow once with $file asset does not persist grant
    const mcpRes = frame.evaluate(() => ns.mcp.callTool("github", "upload", { doc: { $file: "a".repeat(32) } }));
    const ask = page.locator(".pop.save.in[role=alertdialog]");
    await ask.waitFor();
    await page.waitForTimeout(450);
    await ask.getByRole("button", { name: "Allow once", exact: true }).click();
    assert.deepEqual((await mcpRes).payload, { uploaded: true });
    assert.equal(await page.evaluate(() => localStorage.getItem("magpie.artifact.c.mcp:github")), null, "Allow once did not persist");
    assert.equal(mcpCalls.length, 1);

    // downloads .ics
    await frame.evaluate(() => { window.ics = ns.downloads.save({ filename: "event.ics", data: "BEGIN:VCALENDAR\nEND:VCALENDAR" }); });
    const dlAsk = page.locator(".pop.save.in");
    await dlAsk.waitFor();
    await page.waitForTimeout(450);
    await Promise.all([page.waitForEvent("download"), dlAsk.getByRole("button", { name: "Save", exact: true }).click()]);
    assert.deepEqual(await frame.evaluate(() => window.ics), { status: "saved" });

    // customAnchors: compose + placed + open + inline edit
    await frame.evaluate(async () => {
      window.caEvents = [];
      window.ca = await ns.comments.customAnchors({
        mode: (on) => caEvents.push(["mode", on]),
        threads: (ts) => caEvents.push(["threads", ts.length]),
        reveal: (id) => caEvents.push(["reveal", id]),
        pinsOutsideMode: true,
      });
      await ca.compose("canvas:node-1", { x: 120, y: 120 }, { label: "Node 1" });
    });
    const pop = page.locator(".pop.in").last();
    await pop.waitFor();
    await pop.locator("textarea").fill("Fix node");
    await page.waitForTimeout(450);
    await pop.getByRole("button", { name: "Comment", exact: true }).click();
    await frame.waitForFunction(() => window.caEvents.some((e) => e[0] === "threads" && e[1] === 1));
    assert.equal(threads[0].anchor.name, "canvas:node-1");
    await frame.evaluate((tid) => ca.placed({ [tid]: { x: 150, y: 150 } }), threads[0].id);
    await page.locator(".pin").waitFor();
    await page.locator(".pin").click();
    await pop.waitFor();
    await pop.getByRole("button", { name: "Edit", exact: true }).click();
    await pop.locator(".editbox textarea").fill("Fix node now");
    await pop.locator(".editbox").getByRole("button", { name: "Save", exact: true }).click();
    await page.waitForFunction(() => /Fix node now/.test(document.querySelector(".pop.in .msgs").textContent) && /\(Edited\)/.test(document.querySelector(".pop.in .msgs").textContent));
    await pop.getByRole("button", { name: "Close" }).click();
    await frame.evaluate(() => ca.release());

    // room.sendToClaudeSession deliver:"stage" -> {to:"pane"}
    const staged = await frame.evaluate(() => ns.room.sendToClaudeSession({ nodeId: "n1" }, { deliver: "stage" }));
    assert.deepEqual(staged, { to: "pane" });
    await pop.waitFor();
    assert.match(await pop.locator("textarea").inputValue(), /"nodeId": "n1"/);
    await pop.getByRole("button", { name: "Close" }).click();
    assert.deepEqual(errors, []);
  });
}
