// Phase 5 E2E tests (Chromium + WebKit):
// - claude.use("endpoints"): openapi(), fetch() -> standard Response, Set-Cookie stripped, undeclared path rejected
// - claude.use("server"): journal.append(), offline unsent queue + flush, computed, text.splice + onChange, files
// - claude.use("call"): start() with page tools, .call-bar UI, type() -> tool execute -> toolResult -> onReplyText, mute, end;
//   the microphone asks the viewer, in the shell, and ends with the call
// - claude.use("desktop"): os.platform, fs appdata, window.setBounds, CSS app-region drag regions,
//   3-tier Full Computer Access consent prompt (.dwarn), childProcess.exec after grant, Desktop tier selector in Permissions
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const shellJS = fs.readFileSync(path.join(artDir, "shell.js"), "utf8");
const shellCSS = fs.readFileSync(path.join(artDir, "shell.css"), "utf8");
const runtimeJS = fs.readFileSync(path.join(artDir, "runtime.js"), "utf8");

function shellPage(cfg) {
  const nonce = "p5nonce";
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>${cfg.title}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${cfg.title}" allow="autoplay; clipboard-write; fullscreen"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${JSON.stringify(cfg)});</script></body></html>`;
  const csp = `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; frame-src 'self'; connect-src 'self'; img-src 'self' data:; media-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`;
  return { html, csp };
}

function pageWithRuntime(bodyHTML, cfg) {
  const boot = `<script>(${runtimeJS})(${JSON.stringify(cfg)});</script>`;
  return `<!doctype html><html><head><meta charset="utf-8"><title>Phase 5</title>${boot}</head><body>${bodyHTML}</body></html>`;
}

function listen(server) {
  overSockets(server);
  return new Promise((res) => server.listen(0, "127.0.0.1", () => res("http://127.0.0.1:" + server.address().port)));
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium", args: ["--autoplay-policy=no-user-gesture-required"] }));

// the shell's microphone: a tone, how often it was opened, and each stream
const MIC = `(() => {
  if (window.top !== window) return;
  window.__mic = { calls: 0, streams: [], hold: null };
  const md = window.MediaDevices ? MediaDevices.prototype : {};
  if (!navigator.mediaDevices) Object.defineProperty(navigator, "mediaDevices", { value: md });
  md.getUserMedia = async () => {
    __mic.calls++;
    await __mic.hold;
    const ctx = new (window.AudioContext || window.webkitAudioContext)();
    const osc = ctx.createOscillator(), dst = ctx.createMediaStreamDestination();
    osc.connect(dst);
    osc.start();
    ctx.resume();
    __mic.streams.push(dst.stream);
    return dst.stream;
  };
})();`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 5 capabilities: endpoints, server, call, desktop (${engine})`, async (t) => {
    const srvState = {
      offline: false,
      seq: 0,
      journal: [],
      state: {},
      texts: {},
      files: {},
      seenOps: new Set(),
      batches: [],
      desktopTier: "default",
      desktopFiles: {},
      desktopCalls: [],
      asks: 0, asksUp: new Set(), holdReply: null,
      callOps: [],
      dragRegions: [],
      callToolResults: [],
      callEnded: false,
      callRealtime: false,
      wsMsgs: [],
    };

    const caps = {
      endpoints: {
        openapi: "3.1.0",
        info: { title: "Demo API", version: "1.0" },
        paths: { "/tasks": { get: {}, post: {} } },
      },
      server: { scope: "artifact" },
      call: { voice: "buttery", canShare: true },
      desktop: { title: "Native Demo", width: 960, height: 640 },
    };

    const bodyHTML = `
      <div id="dragbar" style="app-region:drag;-webkit-app-region:drag;width:300px;height:36px">Titlebar</div>
      <div id="out"></div>
      <script>
        window.runEndpoints = async () => {
          const ep = await claude.use("endpoints");
          const spec = await ep.openapi();
          const res = await ep.fetch("/tasks", { method: "POST", body: { title: "Ship" } });
          const data = await res.json();
          let blocked = "";
          try { await ep.fetch("/nope"); } catch (e) { blocked = e.code; }
          return {
            openapi: spec.openapi,
            status: res.status,
            header: res.headers.get("x-ep"),
            setCookie: res.headers.get("set-cookie"),
            data,
            blocked,
          };
        };

        window.runServer = async (phase) => {
          const srv = await claude.use("server");
          if (phase === "online") {
            const changes = [];
            srv.text.onChange("note", (v) => changes.push(v));
            await srv.journal.append({ kind: "set", key: "count", value: 7 });
            await srv.text.set("note", "Hello");
            await srv.text.splice("note", 5, 0, " Sync");
            await srv.files.put("a.txt", "hello-file", "text/plain");
            const files = await srv.files.list();
            const lazyVal = await srv.lazy.load("count");
            const hash1 = await srv.digest.hash();
            const verified = await srv.digest.verify(hash1);
            const snap = srv.capture.snapshot();
            await srv.journal.append({ kind: "set", key: "temp", value: 99 });
            await srv.capture.restore(snap);
            const followLog = [];
            const offFollow = srv.follow.onFollow((p) => followLog.push(p));
            srv.follow.follow("peer-42");
            srv.follow.unfollow();
            offFollow();
            return {
              computed: srv.computed.all(),
              note: srv.text.get("note"),
              changes,
              unsent: srv.unsent.count(),
              fileNames: files.map((f) => f.name),
              lazyVal,
              lazyLoaded: srv.lazy.loaded(),
              verified,
              hashLen: hash1.length,
              restoredTemp: srv.state().temp === undefined,
              followLog,
            };
          }
          if (phase === "offline_queue") {
            await srv.journal.append({ kind: "set", key: "queued", value: "later" });
            return { unsent: srv.unsent.count() };
          }
          if (phase === "flush") {
            await srv.unsent.flush();
            return { unsent: srv.unsent.count(), state: srv.state() };
          }
        };

        window.runCallStart = async () => {
          const c = await claude.use("call");
          window._callLog = { states: [], replies: [], toolCalls: [] };
          c.onState((s) => window._callLog.states.push(s.state));
          c.onReplyText((r) => window._callLog.replies.push(r.text));
          await c.start({
            prompt: "Be brief",
            tools: [{
              name: "get_temp",
              description: "Returns temp",
              inputSchema: { type: "object", properties: { city: { type: "string" } } },
              execute: async (inp) => {
                window._callLog.toolCalls.push(inp);
                return { city: inp.city, tempC: 22 };
              }
            }]
          });
          await c.type("What is the weather in Tokyo?");
          await new Promise((r) => setTimeout(r, 80));
          const muted = await c.mute(true);
          return { active: c.active(), muted, log: window._callLog };
        };
        window.runCallEnd = async () => {
          const c = await claude.use("call");
          await c.end();
          return { active: c.active() };
        };
        window.runCallRealtime = async () => {
          const c = await claude.use("call");
          const words = [], replies = [];
          c.onWord((w) => words.push(w.word));
          c.onReply((r) => replies.push(r.text));
          await c.start({ prompt: "Live WS test" });
          await new Promise((r) => setTimeout(r, 150));
          const cv = document.createElement("canvas");
          cv.width = 64; cv.height = 64;
          const ctx = cv.getContext("2d");
          ctx.fillStyle = "#3366ff"; ctx.fillRect(0, 0, 64, 64);
          await c.share(cv);
          await new Promise((r) => setTimeout(r, 260));
          await c.holdTurn(true);
          await c.type("Hello realtime");
          await new Promise((r) => setTimeout(r, 200));
          await c.endTurn();
          await c.interrupt();
          await new Promise((r) => setTimeout(r, 80));
          await c.share(null);
          await c.end();
          return { words, replies };
        };

        window.runDesktopBasic = async () => {
          const d = await claude.use("desktop");
          const plat = await d.os.platform();
          await d.fs.writeFile("state.json", JSON.stringify({ ok: true }));
          const content = await d.fs.readFile("state.json");
          const bounds = await d.window.setBounds({ x: 10, y: 20, width: 800, height: 500 });
          let blockedCode = "";
          try { await d.childProcess.exec("echo nope"); } catch (e) { blockedCode = e.code || e.message; }
          return { plat, content, bounds, blockedCode, hasGlobal: window.__claudeDesktop === d };
        };
        window.requestDesktopFull = () => claude.use("desktop").then((d) => d.permissions.request("full"));
        window.runDesktopExec = () => claude.use("desktop").then((d) => d.childProcess.exec("echo granted"));
        window.openDesktopPerms = () => claude.use("desktop").then((d) => d.permissions.manage());
      </script>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      const sendJSON = (code, obj) => {
        res.writeHead(code, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" });
        res.end(JSON.stringify(obj));
      };
      if (req.method === "GET" && url.pathname === "/a/p5demo/") {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, csp } = shellPage({ api: "/a/p5demo/_api", token: "stok", id: "p5demo", title: "Phase 5 Demo", src: "/a/p5demo/", version: 1, origin, lang: "en", theme: "light", base: "/a/" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": csp });
          return res.end(html);
        }
        const html = pageWithRuntime(bodyHTML, { api: "/a/p5demo/_api", token: "ptok", id: "p5demo", origin, version: 1, caps });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": "sandbox allow-scripts allow-modals" });
        return res.end(html);
      }
      if (req.method === "GET" && (url.pathname === "/a/p5demo/_api/shell" || url.pathname === "/a/p5demo/_api/server/events" || url.pathname === "/a/p5demo/_api/desktop/events")) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
        res.write(": ok\n\n");
        req.on("close", () => res.end());
        return;
      }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const b = raw ? JSON.parse(raw) : {};
        if (url.pathname === "/a/p5demo/_api/comments") {
          return sendJSON(200, { threads: [], version: 1, versions: [{ n: 1, at: new Date().toISOString() }], agent: { can: "no_session" }, me: "me" });
        }
        if (url.pathname === "/a/p5demo/_api/shell") {
          if (b.op === "stats") return sendJSON(200, { stats: { versionsBytes: 100, dbDocs: 0, dbBytes: 0, assetFiles: 0, assetBytes: 0 } });
          return sendJSON(200, { ok: true });
        }
        if (url.pathname === "/a/p5demo/_api/endpoints") {
          return sendJSON(200, {
            status: 201,
            headers: { "X-Ep": "ok", "Set-Cookie": "secret=1" },
            body: { created: b.body && b.body.title },
          });
        }
        if (url.pathname === "/a/p5demo/_api/server") {
          if (srvState.offline) return sendJSON(503, { error: { code: "unavailable", message: "offline" } });
          if (b.op === "file_put") {
            srvState.files[b.name] = { name: b.name, text: b.text, contentType: b.contentType };
            return sendJSON(200, { file: srvState.files[b.name] });
          }
          if (Array.isArray(b.ops)) {
            srvState.batches.push({ n: b.ops.length, size: Buffer.byteLength(JSON.stringify(b)) });
            if (b.ops.length > 200) return sendJSON(400, { error: { code: "invalid_argument", message: "at most 200 ops per sync" } });
            if (b.ops.some((o) => o.key === "toobig")) return sendJSON(413, { error: { code: "limit_reached", message: "full" } });
            for (const op of b.ops) {
              if (srvState.seenOps.has(op.id)) continue;
              srvState.seenOps.add(op.id);
              srvState.seq++;
              srvState.journal.push({ ...op, seq: srvState.seq });
              if (op.kind === "set") srvState.state[op.key] = op.value;
              if (op.kind === "delete") delete srvState.state[op.key];
              if (op.kind === "text" && op.textOp) {
                let cur = srvState.texts[op.key] || "";
                if (typeof op.textOp.set === "string") cur = op.textOp.set;
                else cur = cur.slice(0, op.textOp.index) + (op.textOp.insert || "") + cur.slice(op.textOp.index + (op.textOp.delete || 0));
                srvState.texts[op.key] = cur;
              }
            }
          }
          return sendJSON(200, {
            seq: srvState.seq,
            state: srvState.state,
            computed: { ...srvState.state, opCount: srvState.seq },
            texts: srvState.texts,
            files: srvState.files,
            journal: srvState.journal.filter((o) => o.seq > (b.sinceSeq || 0)),
          });
        }
        if (url.pathname === "/a/p5demo/_api/call") {
          srvState.callOps.push(b);
          if (b.op === "start") {
            if (srvState.callRealtime) return sendJSON(200, { callId: "call_rt", mode: "realtime", wsPath: "/a/p5demo/_api/call/ws", canShare: true });
            return sendJSON(200, { callId: "call_1", mode: "pipeline", canShare: true });
          }
          if (b.op === "turn") {
            return sendJSON(200, { toolCalls: [{ id: "tc_1", name: "get_temp", input: { city: "Tokyo" } }] });
          }
          if (b.op === "toolResult") {
            srvState.callToolResults.push(b.results);
            return sendJSON(200, { replyText: "Tokyo is 22 degrees Celsius." });
          }
          if (b.op === "end") {
            srvState.callEnded = true;
            return sendJSON(200, { ended: true });
          }
          return sendJSON(200, { ok: true });
        }
        if (url.pathname === "/a/p5demo/_api/desktop") {
          srvState.desktopCalls.push(b);
          // a question holds the windows; the answer to "on" waits for them
          if (b.ask === "on") {
            const id = "ask" + ++srvState.asks;
            return void (srvState.holdReply || Promise.resolve()).then(() => { srvState.asksUp.add(id); sendJSON(200, { ok: true, value: id }); });
          }
          if (b.ask) { if (b.ask === "off") srvState.asksUp.delete(b.id); return sendJSON(200, { ok: true, value: true }); }
          if (b.tier && b.tier !== "default" && !srvState.asksUp.has(b.id)) return sendJSON(403, { ok: false, error: { code: "EPERM", message: "no question is up" } });
          if (b.tier) { srvState.desktopTier = b.tier; return sendJSON(200, { ok: true, value: { tier: b.tier } }); }
          if (b.module === "permissions") {
            if (b.method === "state") return sendJSON(200, { ok: true, value: { tier: srvState.desktopTier } });
            // as a gateway that trusts the relay would: the shell alone holds here
            if (b.method === "setTier") { srvState.desktopTier = b.args[0]; return sendJSON(200, { ok: true, value: { tier: srvState.desktopTier } }); }
          }
          if (b.module === "os" && b.method === "platform") return sendJSON(200, { ok: true, value: "darwin" });
          if (b.module === "fs" && b.method === "writeFile") { srvState.desktopFiles[b.args[0]] = b.args[1]; return sendJSON(200, { ok: true, value: true }); }
          if (b.module === "fs" && b.method === "readFile") return sendJSON(200, { ok: true, value: srvState.desktopFiles[b.args[0]] || "" });
          if (b.module === "window" && b.method === "setBounds") return sendJSON(200, { ok: true, value: b.args[0] });
          if (b.module === "window" && b.method === "setDraggableRegions") { srvState.dragRegions = b.args[0] || []; return sendJSON(200, { ok: true, value: true }); }
          if (b.module === "install") {
            if (b.method === "request") srvState.installed = true;
            return sendJSON(200, { ok: true, value: srvState.installed ? "installed" : "available" });
          }
          if (b.module === "childProcess" && b.method === "exec") {
            if (srvState.desktopTier !== "full") return sendJSON(403, { ok: false, error: { code: "EPERM", message: "Full Computer Access required" } });
            return sendJSON(200, { ok: true, value: { stdout: "granted\n", stderr: "", code: 0 } });
          }
          return sendJSON(200, { ok: true, value: true });
        }
        res.writeHead(404);
        res.end();
      });
    });

    const base = await listen(server);
    server.on("upgrade", (req, sock) => {
      if (!req.url.startsWith("/a/p5demo/_api/call/ws")) return; // the events' (overSockets)
      const accept = crypto.createHash("sha1").update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
      sock.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n");
      const sendFrame = (obj) => {
        const body = Buffer.from(JSON.stringify(obj));
        const head = body.length < 126 ? Buffer.from([0x81, body.length]) : Buffer.from([0x81, 126, body.length >> 8, body.length & 255]);
        if (!sock.destroyed) sock.write(Buffer.concat([head, body]));
      };
      sendFrame({ type: "ready", protocol: "openai-realtime", model: "mock/gpt-realtime" });
      let buf = Buffer.alloc(0);
      sock.on("data", (d) => {
        buf = Buffer.concat([buf, d]);
        while (buf.length >= 2) {
          const op = buf[0] & 15;
          let len = buf[1] & 127, at = 2;
          if (len === 126) { if (buf.length < 4) return; len = buf.readUInt16BE(2); at = 4; }
          if (buf.length < at + 4 + len) return;
          const mask = buf.subarray(at, at + 4), body = Buffer.from(buf.subarray(at + 4, at + 4 + len));
          for (let i = 0; i < body.length; i++) body[i] ^= mask[i & 3];
          buf = buf.subarray(at + 4 + len);
          if (op === 8) { sock.end(); return; }
          if (op === 1) {
            const msg = JSON.parse(body.toString());
            srvState.wsMsgs.push(msg);
            if (msg.type === "text") {
              sendFrame({ type: "word", word: "Live" });
              sendFrame({ type: "word", word: "OK" });
              sendFrame({ type: "reply", text: "Live OK" });
            }
          }
        }
      });
    });
    t.after(() => server.close());
    const browser = await launch(engine);
    t.after(() => browser.close());
    const context = await browser.newContext({ viewport: { width: 1100, height: 760 } });
    const page = await context.newPage();
    await page.addInitScript(MIC);
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);

    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(`${base}/a/p5demo/`, { waitUntil: "networkidle" });
    const frame = await (await page.locator("#page").elementHandle()).contentFrame();
    assert.ok(frame, "artifact iframe loaded");

    // 1. endpoints
    const epRes = await frame.evaluate(() => window.runEndpoints());
    assert.equal(epRes.openapi, "3.1.0");
    assert.equal(epRes.status, 201);
    assert.equal(epRes.header, "ok");
    assert.equal(epRes.setCookie, null, "Set-Cookie stripped from Response");
    assert.equal(epRes.data.created, "Ship");
    assert.equal(epRes.blocked, "invalid_request");

    // 2. server (online + offline unsent queue + flush + Phase 10 sub-modules)
    const srvOn = await frame.evaluate(() => window.runServer("online"));
    assert.equal(srvOn.computed.count, 7);
    assert.equal(srvOn.note, "Hello Sync");
    assert.equal(srvOn.unsent, 0);
    assert.deepEqual(srvOn.fileNames, ["a.txt"]);
    assert.equal(srvOn.lazyVal, 7);
    assert.deepEqual(srvOn.lazyLoaded, ["count"]);
    assert.equal(srvOn.verified, true);
    assert.ok(srvOn.hashLen >= 8);
    assert.equal(srvOn.restoredTemp, true);
    assert.deepEqual(srvOn.followLog, ["peer-42", null]);

    srvState.offline = true;
    const srvOff = await frame.evaluate(() => window.runServer("offline_queue"));
    assert.equal(srvOff.unsent, 1, "offline op queued in unsent");
    srvState.offline = false;
    const srvFlushed = await frame.evaluate(() => window.runServer("flush"));
    assert.equal(srvFlushed.unsent, 0, "unsent queue flushed once online");
    assert.equal(srvFlushed.state.queued, "later");

    // a long queue goes in parts, each what a sync takes, and an op that is
    // refused for good doesn't hold back the rest
    srvState.offline = true;
    await frame.evaluate(async () => {
      const srv = await claude.use("server");
      for (let i = 0; i < 450; i++) await srv.journal.append({ kind: "set", key: i === 300 ? "toobig" : "q" + i, value: i });
      for (let i = 0; i < 4; i++) await srv.journal.append({ kind: "set", key: "large" + i, value: "é".repeat(200000) });
    });
    srvState.offline = false;
    srvState.batches.length = 0;
    const long = await frame.evaluate(async () => {
      const srv = await claude.use("server");
      let code = "";
      try { await srv.sync(); } catch (e) { code = e.code; }
      return { code, unsent: srv.unsent.count(), keys: Object.keys(srv.state()).filter((k) => /^(q|large)\d|toobig/.test(k)).length };
    });
    assert.deepEqual(long, { code: "limit_reached", unsent: 0, keys: 453 });
    assert.ok(srvState.batches.every((b) => b.n <= 200 && b.size < 1 << 20), JSON.stringify(srvState.batches));

    // 3. call (tools + .call-bar + mute + end)
    const callRes = await frame.evaluate(() => window.runCallStart());
    assert.equal(callRes.active, true);
    assert.equal(callRes.muted, true);
    assert.equal(callRes.log.toolCalls.length, 1);
    assert.equal(callRes.log.toolCalls[0].city, "Tokyo");
    assert.ok(callRes.log.replies.includes("Tokyo is 22 degrees Celsius."), "reply delivered after toolResult");
    await page.locator(".call-bar").waitFor({ state: "visible" });
    const callEnd = await frame.evaluate(() => window.runCallEnd());
    assert.equal(callEnd.active, false);
    assert.equal(srvState.callEnded, true);
    await page.locator(".call-bar").waitFor({ state: "hidden" });

    // 3b. call realtime WebSocket mode (true full-duplex WS + frame streaming + holdTurn/endTurn + words + barge-in interrupt)
    srvState.callRealtime = true;
    const rtRes = await frame.evaluate(() => window.runCallRealtime());
    assert.deepEqual(rtRes.words, ["Live", "OK"]);
    assert.deepEqual(rtRes.replies, ["Live OK"]);
    assert.ok(srvState.wsMsgs.some((m) => m.type === "frame" && m.mime === "image/jpeg" && m.data && m.data.length > 20), "continuous video/canvas frame streamed over WS");
    assert.ok(srvState.wsMsgs.some((m) => m.type === "holdTurn" && m.held === true), "holdTurn forwarded over WS");
    assert.ok(srvState.wsMsgs.some((m) => m.type === "commit"), "endTurn commit forwarded over WS");
    assert.ok(srvState.wsMsgs.some((m) => m.type === "text" && m.text === "Hello realtime"));
    assert.ok(srvState.wsMsgs.some((m) => m.type === "interrupt"));

    // 3c. the call's microphone opens when the viewer says so, and not before
    const startCall = () => frame.evaluate(() => claude.use("call").then((c) => c.start({ prompt: "Listen" })).then(() => {}));
    const endCall = () => frame.evaluate(() => window.runCallEnd());
    const pageMute = (on) => frame.evaluate((v) => claude.use("call").then((c) => c.mute(v)), on);
    const mics = () => page.evaluate(() => __mic.calls);
    const live = () => page.evaluate(() => __mic.streams.filter((x) => x.getTracks().some((k) => k.readyState === "live")).length);
    const until = async (what, fn) => {
      for (let i = 0; i < 200; i++) { if (await fn()) return; await page.waitForTimeout(50); }
      assert.fail("never: " + what);
    };
    const micBtn = (name) => page.locator(".call-bar button", { hasText: new RegExp("^" + name + "$") });
    const ask = page.locator(".pop.save.in .ask", { hasText: "Microphone" });
    const answer = async (yes) => {
      await page.locator(yes ? ".pop.save.in .acts .btn.primary:enabled" : ".pop.save.in .acts .btn:not(.primary):enabled").click();
      await page.locator(".pop.save").waitFor({ state: "detached" });
    };
    const inPerms = async (choice) => {
      const closed = frame.evaluate(() => claude.use("permissions").then((p) => p.manage()));
      await page.locator(".perms .perm", { hasText: "Voice call" }).locator("button:enabled", { hasText: new RegExp("^" + choice + "$") }).click();
      await page.locator(".perms > .acts .btn").click();
      await closed;
      await page.locator(".perms").waitFor({ state: "detached" });
    };
    assert.equal(await mics(), 0, "a call opened the microphone before the viewer was asked");

    // the call that ended took its question with it, and the next asks by
    // itself once a closed question may be asked again
    assert.equal(await page.locator(".pop.save.in").count(), 0, "the question outlived its call");
    await page.waitForTimeout(3000);
    await startCall();
    await ask.waitFor();
    await micBtn("Unmute").waitFor();
    assert.equal(await mics(), 0);

    // one right after it doesn't: a page can't ask call after call. The call
    // goes on without a microphone, and says it is muted
    const took = await frame.evaluate(async () => {
      const c = await claude.use("call"), at = Date.now();
      await c.end();
      await c.start({ prompt: "Listen" });
      await new Promise((r) => setTimeout(r, 200));
      return Date.now() - at;
    });
    if (took < 3000) assert.equal(await ask.count(), 0, "a page asked again at once");
    await micBtn("Unmute").waitFor();
    assert.equal(await pageMute(false), true, "the page can't turn on what the viewer didn't allow");
    assert.equal(await mics(), 0);

    // the viewer's own click asks; a no is kept, for the next call too
    await micBtn("Unmute").click();
    await ask.waitFor();
    assert.equal(await ask.textContent(), "Let “Phase 5 Demo” use Microphone?");
    await answer(false);
    await micBtn("Unmute").waitFor();
    await endCall();
    await startCall();
    await micBtn("Unmute").waitFor();
    await page.waitForTimeout(300);
    assert.equal(await ask.count(), 0, "a page asked again over the viewer's no");
    assert.equal(await mics(), 0);

    // a yes opens it in the shell alone: the page's frame has no microphone
    await micBtn("Unmute").click();
    await ask.waitFor();
    assert.equal(await mics(), 0);
    await answer(true);
    await micBtn("Mute").waitFor();
    assert.equal(await mics(), 1);
    assert.doesNotMatch(await page.locator("#page").getAttribute("allow"), /microphone/, "the page was handed the microphone");
    const sent = () => srvState.wsMsgs.filter((m) => m.type === "audio").length;
    srvState.wsMsgs.length = 0;
    await until("sound reaches the call", async () => sent() > 0);

    // the viewer's Mute is theirs: the page doesn't undo it
    await micBtn("Mute").click();
    await micBtn("Unmute").waitFor();
    assert.equal(await pageMute(false), true, "the page took back the viewer's Mute");
    await page.waitForTimeout(150);
    srvState.wsMsgs.length = 0;
    await page.waitForTimeout(400);
    assert.equal(sent(), 0, "sound went out while the viewer had it muted");
    await micBtn("Unmute").click();
    await micBtn("Mute").waitFor();
    assert.equal(await mics(), 1);

    // it ends with the call, and the next one doesn't ask again
    await endCall();
    assert.equal(await live(), 0, "the microphone outlived its call");
    await startCall();
    await micBtn("Mute").waitFor();
    assert.equal(await mics(), 2);
    assert.equal(await ask.count(), 0);

    // taken back in Permissions it stops at once
    await inPerms("Don't allow");
    await micBtn("Unmute").waitFor();
    assert.equal(await live(), 0, "the microphone went on after the viewer took it back");
    await endCall();

    // a microphone that opens after its call ended is closed again
    await inPerms("Allow");
    await page.evaluate(() => { __mic.hold = new Promise((r) => { __mic.go = r; }); });
    await startCall();
    await until("the microphone is asked of the browser", async () => (await mics()) === 3);
    await endCall();
    await startCall();
    await until("the next call's too", async () => (await mics()) === 4);
    await page.evaluate(() => { __mic.go(); __mic.hold = null; });
    await micBtn("Mute").waitFor();
    await until("both opened", async () => (await page.evaluate(() => __mic.streams.length)) === 4);
    await page.waitForTimeout(100);
    assert.equal(await live(), 1, "an ended call's microphone stayed open");

    // the page that called is gone: so is its call
    await frame.evaluate(() => { setTimeout(() => location.reload(), 0); });
    await page.locator(".call-bar").waitFor({ state: "detached" });
    assert.equal(await live(), 0, "the microphone outlived the page");
    await frame.waitForFunction(() => typeof window.runCallEnd === "function" && !!window.claude);
    srvState.callRealtime = false;

    // The page posts to the shell itself, past runtime.js: what it adds to a
    // start stays out of the call's op, token and version
    srvState.callOps.length = 0;
    await frame.evaluate(() => parent.postMessage({ magpie: "artifact-shell", type: "call-rpc", req: "raw-call", method: "start", args: [{ prompt: "hi", op: "end", callId: "other", t: "x", version: 9 }] }, "*"));
    for (let i = 0; i < 100 && !srvState.callOps.length; i++) await page.waitForTimeout(50);
    const { t: callTok, ...rawStart } = srvState.callOps[0];
    assert.deepEqual(rawStart, { op: "start", prompt: "hi", version: 1 });
    assert.notEqual(callTok, "x", "the call keeps the shell's token");
    await frame.evaluate(() => window.runCallEnd());

    // 4. desktop (default tier + app-region drag + 3-tier full prompt + exec + Permissions selector)
    const deskBasic = await frame.evaluate(() => window.runDesktopBasic());
    assert.equal(deskBasic.plat, "darwin");
    assert.equal(deskBasic.content, '{"ok":true}');
    assert.equal(deskBasic.bounds.width, 800);
    assert.equal(deskBasic.blockedCode, "EPERM");
    assert.equal(deskBasic.hasGlobal, true);

    // Wait briefly for CSS app-region drag observer to report draggable regions
    await page.waitForTimeout(220);
    assert.ok(srvState.dragRegions.length >= 1, "app-region:drag reported via setDraggableRegions");

    // No message of the page's own may set the tier, and none may show a
    // question that names another tier than the one it gives
    const raw = (msg) => frame.evaluate((m) => new Promise((res) => {
      const req = "raw" + Math.random();
      addEventListener("message", function on(e) {
        if (!e.data || e.data.type !== "desktop-done" || e.data.req !== req) return;
        removeEventListener("message", on);
        res({ value: e.data.value, code: e.data.error && e.data.error.code });
      });
      parent.postMessage(Object.assign({ magpie: "artifact-shell", type: "desktop-rpc", req }, m), "*");
      setTimeout(() => res({ code: "TIMEOUT" }), 60000); // every one gets an answer; a busy machine takes seconds over a question
    }), msg);
    for (const m of [
      { module: "permissions", method: "setTier", args: ["full"] },
      { module: ["permissions"], method: "setTier", args: ["full"] },
      { module: "permissions", method: ["setTier"], args: ["full"] },
      { module: "permissions", method: "request", args: ["Full"] },
      { module: "permissions", method: "request", args: [["full"]] },
      { module: "permissions", method: "request", args: [" full "] },
      { module: "os", method: "platform", args: [], tier: "full" },
    ]) {
      const got = await raw(m);
      const what = JSON.stringify(m);
      assert.equal(srvState.desktopTier, "default", what + " set the tier");
      if (m.module !== "os") assert.match(got.code || "", /^(EPERM|EINVAL)$/, what + " got " + JSON.stringify(got));
      assert.equal(await page.locator(".pop.save").count(), 0, what + " asked");
    }
    assert.deepEqual(srvState.desktopCalls.filter((c) => c.tier || c.method === "setTier"), [], "nothing the page sent carried a tier");

    // A question's buttons wait for the windows to be held plain, whatever
    // the page says of itself; it ends with the answer
    let held;
    srvState.holdReply = new Promise((res) => (held = res));
    await frame.evaluate(() => parent.postMessage({ magpie: "artifact-shell", type: "hello", desktop: false }, "*"));
    const slow = raw({ module: "permissions", method: "request", args: ["app"] });
    await page.locator(".pop.save .ask").waitFor({ state: "visible" });
    await page.waitForTimeout(900);
    assert.equal(await page.locator(".pop.save .acts .btn:enabled").count(), 0, "a question took an answer before the windows were held");
    held();
    srvState.holdReply = null;
    await page.locator(".pop.save .acts .btn.primary:enabled").waitFor();
    assert.equal(srvState.asksUp.size, 1);
    await page.locator(".pop.save .acts .btn:not(.primary)").click();
    assert.equal((await slow).code, "EPERM");
    await page.locator(".pop.save").waitFor({ state: "detached" });
    await page.waitForTimeout(100);
    assert.equal(srvState.asksUp.size, 0, "the windows are held after the answer");

    // A window of the page's own on the desktop opens when the viewer says
    // so, and not before; once they did, it opens again without asking
    const installs = () => srvState.desktopCalls.filter((c) => c.module === "install" && c.method === "request").length;
    const install = () => frame.evaluate(() => claude.use("desktop").then((d) => d.install.request()).then((v) => v, (e) => e.code));
    let asked = install();
    await page.locator(".pop.save .ask").waitFor({ state: "visible" });
    assert.match(await page.locator(".pop.save .ask").textContent(), /^Install “.+”\?$/);
    assert.equal(await page.locator(".pop.save .acts .btn.primary").isDisabled(), true, "a click meant for the page doesn't answer");
    assert.equal((await raw({ module: "permissions", method: "request", args: ["full"] })).code, "EBUSY", "another question while this one is up");
    await page.locator(".pop.save .acts .btn.primary:enabled").waitFor();
    assert.equal(installs(), 0, "a window opened before the viewer answered");
    await page.locator(".pop.save .acts .btn:not(.primary)").click();
    assert.equal(await asked, "EPERM");
    assert.equal(installs(), 0, "a window opened after the viewer said no");
    await page.locator(".pop.save").waitFor({ state: "detached" });
    asked = install();
    await page.locator(".pop.save .acts .btn.primary:enabled").click();
    assert.equal(await asked, "installed");
    assert.equal(installs(), 1);
    await page.locator(".pop.save").waitFor({ state: "detached" });
    assert.equal(await install(), "installed");
    assert.equal(installs(), 2, "asked once");

    // Request Full Computer Access -> consent alertdialog with red .dwarn appears
    const reqFullP = frame.evaluate(() => window.requestDesktopFull());
    await page.locator(".dwarn").waitFor({ state: "visible" });
    await page.locator(".pop.save .acts .btn.primary:enabled").click();
    const granted = await reqFullP;
    assert.equal(granted.tier, "full");

    // Now childProcess.exec succeeds
    const execOut = await frame.evaluate(() => window.runDesktopExec());
    assert.equal(execOut.stdout, "granted\n");

    // Open Permissions panel from desktop.permissions.manage() -> Desktop access row shown with Full tier active
    const permsP = frame.evaluate(() => window.openDesktopPerms());
    await page.locator(".perms").waitFor({ state: "visible" });
    const permsText = await page.locator(".perms").textContent();
    assert.match(permsText, /Desktop access/);
    // In the panel less access is one click, and Full says what it is first
    const tierBtn = (name) => page.locator(".perms .perm", { hasText: "Desktop access" }).locator("button", { hasText: name });
    await tierBtn("Default tier").click();
    await page.locator(".perms button.on", { hasText: "Default tier" }).waitFor();
    assert.equal(srvState.desktopTier, "default");
    await tierBtn("App tier").click();
    await page.locator(".perms button.on", { hasText: "App tier" }).waitFor();
    assert.equal(srvState.desktopTier, "app");
    await tierBtn("Full tier").click();
    await page.locator(".dwarn").waitFor({ state: "visible" });
    assert.equal(srvState.desktopTier, "app", "Full was given without its warning");
    await page.locator(".pop.save:not(.perms) .acts .btn.primary:enabled").click();
    await page.locator(".perms button.on", { hasText: "Full tier" }).waitFor();
    assert.equal(srvState.desktopTier, "full");
    await page.locator(".perms > .acts .btn").click();
    await permsP;
    await page.waitForTimeout(100);
    assert.equal(srvState.asksUp.size, 0, "the windows are held after the panel closed");

    assert.deepEqual(errors, [], "no uncaught page errors");
  });
}
