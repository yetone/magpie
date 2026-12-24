// Run with Node's test runner and Playwright on the module path; see README.md.
// Phase 3 runtime capabilities (0.2.110) parity tests across runtime.js + shell.js:
// - 7 browser device permissions (camera/microphone/geolocation/midi/motion/screenshare/speech)
//   with shims, consent dialogs, dynamic iframe allow delegation, hot-reload & hardware indicator pill
// - paste.read() with viewer consent & Blob image support
// - network.origins() & Permissions panel disclosure
// - reads.source(alias) read-only doc/collection/query + live SSE onSnapshot
// - embed.list/render + <artifact-embed> (pinned template, local artifact iframe, self-recursion guard)
// - ui (share/comment/people/composer + <claude-header>/<claude-comment>/<claude-composer> custom elements)
// - trace (shows/from/writes/with/on/toJSON/inspecting/onInspect)
// - session.open() (warm, send, stop, live SSE onMessages)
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

const SELF_ID = "aaaaaaaaaaaaaaaaaaaaaaaaaa";
const OTHER_ID = "bbbbbbbbbbbbbbbbbbbbbbbbbb";
const PIN_UUID = "123e4567-e89b-12d3-a456-426614174000";

const CHILD_PAGE = `<!doctype html><html><head><title>Child</title></head><body><div id="c">Child OK</div><script>
claude.use("embed").then((e) => { if (e) { e.fit(180); e.emit({ fromChild: true }); } });
</script></body></html>`;

const PIN_HTML = `<!doctype html><html><body><template shadowrootmode="open"><div class="pin-box">Pinned Shadow Component</div></template></body></html>`;

const P3_PAGE = `<!doctype html><html><head><title>Phase 3</title></head><body>
<claude-header id="hdr"><span id="brand">App</span></claude-header>
<div id="traced">Value</div>
<div id="render-host"></div>
<artifact-embed id="emb-pin" src="${PIN_UUID}"></artifact-embed>
<artifact-embed id="emb-other" src="${OTHER_ID}"></artifact-embed>
<artifact-embed id="emb-self" src="${SELF_ID}"></artifact-embed>
<claude-composer id="comp"></claude-composer>
<script>
window.out = { embedEvents: [], readsSnaps: [], sessionSnaps: [], inspectLog: [], childMsgs: [] };
document.addEventListener("claude:embed", (e) => { window.out.embedEvents.push({ id: e.target.id, state: e.detail.state }); });
(async () => {
  const [perms, paste, net, reads, embed, ui, trace, session] = await Promise.all([
    claude.use("permissions"), claude.use("paste"), claude.use("network"),
    claude.use("reads"), claude.use("embed"), claude.use("ui"),
    claude.use("trace"), claude.use("session"),
  ]);
  window.ns = { perms, paste, net, reads, embed, ui, trace, session };
  window.out.camUseIsNull = (await claude.use("camera")) === null;
  window.out.camState = await perms.state("camera");
  window.out.geoState = await perms.state("geolocation");
  window.out.origins = await net.origins();

  // trace
  const el = document.getElementById("traced");
  const tNode = trace.shows({ path: "items/a", get: () => {} }, "price").from([{ path: "raw/1", get: () => {} }]).with({ label: "Total" });
  tNode.on(el);
  window.out.traceAttrs = { path: el.getAttribute("data-path"), field: el.getAttribute("data-field") };
  window.out.traceJSON = tNode.toJSON();
  const offInspect = trace.onInspect((on) => window.out.inspectLog.push(on));
  document.documentElement.setAttribute("data-inspecting", "");
  const tNode2 = trace.shows({ path: "items/a", get: () => {} }, "price").with({ label: "Total" });
  tNode2.on(el);
  window.out.traceInspectLabel = el.getAttribute("data-trace-label");
  document.documentElement.removeAttribute("data-inspecting");
  offInspect();

  // reads
  try { reads.source("bogus"); window.out.readsBad = "no_throw"; } catch (e) { window.out.readsBad = e.name; }
  const inv = reads.source("inv");
  window.out.readsReadOnly = inv.doc("items/a").set === undefined && inv.collection("items").add === undefined;
  const docSnap = await inv.doc("items/a").get();
  window.out.readsDoc = { exists: docSnap.exists, data: docSnap.data() };
  inv.doc("items/a").onSnapshot((s) => window.out.readsSnaps.push(s.data()));

  // embed.list + embed.render
  window.out.embedList = await embed.list();
  const h = await embed.render(document.getElementById("render-host"), { slug: "${OTHER_ID}" });
  h.onMessage((m) => window.out.childMsgs.push(m));
  window.embedHandle = h;

  // session
  const chat = session.open("main");
  window.chat = chat;
  await chat.warm();
  chat.onMessages((msgs) => window.out.sessionSnaps.push(msgs));

  // ui.comment observer
  window.uiCommentStates = [];
  await ui.comment({ change: (s) => window.uiCommentStates.push(s) });

  window.out.ready = true;
})().catch((e) => { window.out.crash = String(e && e.stack || e); });
</script></body></html>`;

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 3 capabilities end-to-end (${engine})`, async (t) => {
    let invName = "Apple";
    let sessMsgs = [];
    const readsSSE = new Set();
    const sessSSE = new Set();
    let stoppedCalled = false;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://x");
      const origin = "http://" + req.headers.host;
      if (req.method === "GET" && url.pathname === `/a/${SELF_ID}/`) {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({ api: `/a/${SELF_ID}/_api`, token: "stok", id: SELF_ID, title: "Phase 3", src: `/a/${SELF_ID}/`, version: 1, origin, lang: "en" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP, "Access-Control-Allow-Origin": "*" });
        return res.end(served(P3_PAGE, {
          id: SELF_ID, api: `/a/${SELF_ID}/_api`, token: "ptok", viewer: { id: "u_me" }, version: 1, home: `/a/${SELF_ID}/`, origin, contract: "0.2.110",
          caps: {
            camera: {}, geolocation: {}, paste: {},
            network: { origins: ["https://api.example.com"] },
            reads: { sources: { inv: OTHER_ID } },
            embed: { frames: true, pins: [{ uuid: PIN_UUID, path: "_dep/0/" }] },
            ui: { composer: true }, trace: {}, session: {},
          },
        }));
      }
      if (req.method === "GET" && url.pathname === `/a/${SELF_ID}/_dep/0/index.html`) {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Access-Control-Allow-Origin": "*" });
        return res.end(PIN_HTML);
      }
      if (req.method === "GET" && url.pathname === `/a/${OTHER_ID}/`) {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP, "Access-Control-Allow-Origin": "*" });
        return res.end(served(CHILD_PAGE, { id: OTHER_ID, api: `/a/${OTHER_ID}/_api`, token: "ctok", viewer: { id: "u_me" }, version: 1, home: `/a/${OTHER_ID}/`, origin, caps: { embed: {} } }));
      }
      if (req.method === "GET" && url.pathname === `/a/${SELF_ID}/_api/shell`) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        res.write("retry: 2000\n\n");
        return;
      }
      if (req.method === "GET" && url.pathname === `/a/${SELF_ID}/_api/reads/events`) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
        res.write("retry: 2000\n: reads\n\n");
        readsSSE.add(res);
        req.on("close", () => readsSSE.delete(res));
        return;
      }
      if (req.method === "GET" && url.pathname === `/a/${SELF_ID}/_api/session/events`) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
        res.write(`data: ${JSON.stringify({ messages: sessMsgs })}\n\n`);
        sessSSE.add(res);
        req.on("close", () => sessSSE.delete(res));
        return;
      }
      if (req.method === "POST" && url.pathname === `/a/${SELF_ID}/_api/comments`) {
        req.resume();
        req.on("end", () => {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ threads: [], version: 1, agent: { can: "no_session" }, me: "u_me" }));
        });
        return;
      }
      if (req.method === "POST" && url.pathname === `/a/${SELF_ID}/_api/reads`) {
        let body = "";
        req.on("data", (c) => body += c);
        req.on("end", () => {
          res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" });
          res.end(JSON.stringify({ doc: { id: "a", path: "items/a", data: { name: invName }, version: invName === "Apple" ? 1 : 2, updated: "2026-01-01T00:00:00Z" } }));
        });
        return;
      }
      if (req.method === "POST" && url.pathname === `/a/${SELF_ID}/_api/session`) {
        let body = "";
        req.on("data", (c) => body += c);
        req.on("end", () => {
          const j = JSON.parse(body || "{}");
          res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" });
          if (j.op === "warm") return res.end(JSON.stringify({ ok: true }));
          if (j.op === "list") return res.end(JSON.stringify({ messages: sessMsgs }));
          if (j.op === "stop") { stoppedCalled = true; return res.end(JSON.stringify({ stopped: true })); }
          if (j.op === "send") {
            const um = { id: "u1", thread: j.thread || "", role: "user", text: j.text, status: "done" };
            const am = { id: "a1", thread: j.thread || "", role: "assistant", text: "Echo: " + j.text, status: "done" };
            sessMsgs = sessMsgs.concat([um, am]);
            for (const s of sessSSE) s.write(`data: ${JSON.stringify({ messages: sessMsgs })}\n\n`);
            return res.end(JSON.stringify({ id: am.id, userMessage: um, assistantMessage: am }));
          }
          res.end(JSON.stringify({}));
        });
        return;
      }
      res.writeHead(404); res.end();
    });
    t.after(() => { for (const s of [...readsSSE, ...sessSSE]) s.destroy(); server.close(); });
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));

    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1100, height: 800 } });
    // Mock clipboard in shell window so paste.read() is deterministic in headless Chromium & WebKit
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: {
          readText: async () => "hello clipboard",
          read: async () => [{
            types: ["text/plain", "image/png"],
            getType: async (t) => t === "text/plain" ? new Blob(["hello clipboard"], { type: "text/plain" }) : new Blob([new Uint8Array([137, 80, 78, 71])], { type: "image/png" }),
          }],
          writeText: async () => {},
        },
      });
    });

    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(`http://127.0.0.1:${server.address().port}/a/${SELF_ID}/`);
    let frame = await (await page.waitForSelector("#page")).contentFrame();
    await frame.waitForFunction(() => window.out && window.out.ready, null, { timeout: 10000 });
    const o = await frame.evaluate(() => window.out);
    assert.equal(o.crash, undefined, `page crash: ${o.crash}`);
    assert.equal(o.camUseIsNull, true);
    assert.equal(o.camState, "prompt");
    assert.equal(o.geoState, "prompt");
    assert.deepEqual(o.origins, ["https://api.example.com"]);
    assert.deepEqual(o.traceAttrs, { path: "items/a", field: "price" });
    assert.equal(o.traceJSON.label, "Total");
    assert.equal(o.traceInspectLabel, '"Total"');
    assert.equal(o.readsBad, "TypeError");
    assert.equal(o.readsReadOnly, true);
    assert.deepEqual(o.readsDoc, { exists: true, data: { name: "Apple" } });
    assert.equal(o.embedList.length, 1);

    // Live reads SSE update
    invName = "Apricot";
    for (const s of readsSSE) s.write('data: {"alias":"inv","paths":["items/a"]}\n\n');
    await frame.waitForFunction(() => window.out.readsSnaps.some((x) => x && x.name === "Apricot"), null, { timeout: 5000 });

    // Embed events: pin ready, other ready, self unresolved, plus child emit message
    await frame.waitForFunction(() => {
      const evs = window.out.embedEvents;
      return evs.some((e) => e.id === "emb-pin" && e.state === "ready") &&
        evs.some((e) => e.id === "emb-other" && e.state === "ready") &&
        evs.some((e) => e.id === "emb-self" && e.state === "unresolved") &&
        window.out.childMsgs.some((m) => m && m.fromChild === true);
    }, null, { timeout: 8000 });

    // Session send + live SSE + stop
    await frame.evaluate(() => window.chat.send("Ping"));
    await frame.waitForFunction(() => window.out.sessionSnaps.some((ms) => ms.some((m) => m.text === "Echo: Ping")), null, { timeout: 5000 });
    await frame.evaluate(() => window.chat.stop());
    assert.equal(stoppedCalled, true);

    // UI custom element toggles shell comment mode
    await frame.waitForFunction(() => window.uiCommentStates.some((s) => s && s.label === "Comments"), null, { timeout: 5000 });
    await frame.evaluate(() => {
      const hdr = document.getElementById("hdr");
      const commentEl = hdr.shadowRoot.querySelector("claude-comment");
      commentEl.shadowRoot.querySelector("button").click();
    });
    await frame.waitForFunction(() => window.uiCommentStates.some((s) => s && s.mode === true), null, { timeout: 5000 });

    // Paste with viewer consent dialog -> returns text + Blob image
    const pastePromise = frame.evaluate(() => window.ns.paste.read().then((r) => ({ text: r.text, isBlob: r.image instanceof Blob, size: r.image ? r.image.size : 0 })));
    await page.waitForSelector(".pop.save .btn.primary:not([disabled])", { timeout: 5000 });
    await page.click(".pop.save .btn.primary");
    const pasted = await pastePromise;
    assert.deepEqual(pasted, { text: "hello clipboard", isBlob: true, size: 4 });

    // Permissions panel discloses Network origins & shows Clipboard + Camera + Location
    const manageP = frame.evaluate(() => window.ns.perms.manage());
    await page.waitForSelector(".pop.save.perms", { timeout: 5000 });
    const permsText = await page.textContent(".pop.save.perms");
    assert.ok(permsText.includes("https://api.example.com"), "network origin disclosed");
    assert.ok(permsText.includes("Clipboard") && permsText.includes("Camera") && permsText.includes("Location"), "perms rows shown");
    await page.click(".pop.save.perms .acts .btn");
    await manageP;

    // Device permission request ("camera") -> Allow -> updates iframe.allow + shows hardware pill + hot-reloads
    const camReq = frame.evaluate(() => window.ns.perms.request(["camera"]));
    await page.waitForSelector(".pop.save .btn.primary:not([disabled])", { timeout: 5000 });
    await page.click(".pop.save .btn.primary");
    await camReq;
    await page.waitForSelector(".hw-pill", { timeout: 5000 });
    const allowAttr = await page.getAttribute("#page", "allow");
    assert.ok(allowAttr.includes("camera"), `iframe allow updated: ${allowAttr}`);
    // Wait for hot-reload after grant and verify camera state is now granted
    await page.waitForTimeout(300);
    frame = await (await page.waitForSelector("#page")).contentFrame();
    await frame.waitForFunction(() => window.out && window.out.ready && window.out.camState === "granted", null, { timeout: 10000 });

    assert.deepEqual(errors, [], `unexpected pageerrors: ${errors.join("; ")}`);
  });
}
