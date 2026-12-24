// Run with Node's test runner and Playwright on the module path; see README.md.
// More artifact pages open at once than a browser has connections to a
// host (chiyan171, #9043; cheez_ai on X): a browser keeps six to an
// HTTP/1.1 address, for all its tabs together, and a viewer and its page
// that follows anything each held one for its events, so the fourth such
// page, or the seventh of any, never loaded. The events come over
// WebSockets (stream in internal/artifact/runtime.js and shell.js), which
// aren't among the six. Fourteen pages in one browser, all in sight, two
// for each stream an artifact has, all load and all hear what changes. A
// stream lost and back brings what came meanwhile, each its own way, long
// before the reading again that goes on without one (every 15 or 30
// seconds). Where no WebSocket gets through, an EventSource still tells it
// all. In both engines, against a real HTTP/1.1 server. Magpie is faked,
// on the same wire: internal/gateway's TestArtifactStreamsAreWebSockets
// holds its ends.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const dir = path.resolve(__dirname, "../../artifact");
const read = (f) => fs.readFileSync(path.join(dir, f), "utf8").replace(/\n+$/, "");
const runtime = read("runtime.js"), shellJS = read("shell.js"), shellCSS = read("shell.css");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";
const shellCSPSource = /func ShellCSP\(nonce string\) string \{\n\treturn (".*")\n\}/.exec(read("shell.go"));
assert.ok(shellCSPSource, "ShellCSP in shell.go");
const shellCSP = (nonce) => shellCSPSource[1].split(/" \+ nonce \+ "/).map((s) => s.replace(/^"|"$/g, "")).join(nonce);
const json = (v) => JSON.stringify(v).replace(/</g, "\\u003c");
// ShellPage's markup
function shellPage(cfg) {
  const nonce = crypto.randomBytes(18).toString("base64url");
  const html = `<!doctype html><html><head><meta charset="utf-8"><title>${cfg.title}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${cfg.title}"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json(cfg)});</script></body></html>`;
  return { html, nonce };
}

// Each kind of page has one stream of its own beside its viewer's, and
// writes in #saw the value it last heard of.
const KINDS = {
  // a page that publishes itself goes to each new version
  version: { end: "events", caps: { artifact: {} }, js: "" },
  data: { end: "events", caps: { db: {} }, js: `(await claude.use("db")).doc("items/a").onSnapshot((s) => saw(s.data().v));` },
  reads: { end: "reads/events", caps: { reads: { sources: { src: "source" } } }, js: `(await claude.use("reads")).source("src").doc("items/a").onSnapshot((s) => saw(s.data().v));` },
  session: { end: "session/events", caps: { session: {} }, js: `(await claude.use("session")).open("main").onMessages((ms) => ms.length && saw(ms[ms.length - 1].text));` },
  server: { end: "server/events", caps: { server: {} }, js: `const s = await claude.use("server"); s.onState(() => saw(s.state().v)); await s.sync();` },
  desktop: {
    end: "desktop/events", caps: { desktop: {} },
    js: `addEventListener("message", (e) => { if (e.data && e.data.type === "desktop-ev") saw(e.data.ev.payload); }); await (await claude.use("desktop")).os.platform();`,
  },
  // the viewer's own stream alone: comments, versions, the link
  plain: { end: "shell", caps: {}, js: "" },
};
const pageHTML = (a) => `<!doctype html><html><head><title>${a.id}</title></head><body><p id=saw>${a.kind === "version" || a.kind === "plain" ? "v" + a.version : "nothing"}</p><script>
const saw = (v) => { document.getElementById("saw").textContent = v; };
(async () => { ${KINDS[a.kind].js} })().catch((e) => saw("crash: " + (e && e.stack || e)));
</script></body></html>`;

// fakeMagpie serves an artifact per id, "<kind>-<n>". sockets false: no
// WebSocket gets through, as behind a proxy that knows none.
async function fakeMagpie(t, { sockets = true } = {}) {
  const arts = new Map(), open = new Set(), held = new Set();
  let away = false, late = null;
  const art = (id) => {
    if (!arts.has(id)) arts.set(id, { id, kind: id.split("-")[0], v: "first", version: 1, seq: 1, threads: [], link: false });
    return arts.get(id);
  };
  const messages = (a) => ({ messages: [{ id: "m" + a.seq, thread: "main", role: "assistant", text: a.v, status: "done" }] });
  // what magpie says on opening (artifacts_api.go, _session.go, _server.go)
  const hello = (a, end, url) => {
    if (end === "session/events") return messages(a);
    if (end === "server/events") return { seq: a.seq };
    if (end === "events" && Number(url.searchParams.get("v")) > 0 && a.version > Number(url.searchParams.get("v"))) return { version: a.version };
  };
  const tell = (a, end, m) => { for (const s of open) if (s.a === a && s.end === end) s.send(m); };
  const at = (req) => {
    const url = new URL(req.url, "http://x"), m = /^\/a\/([a-z]+-\d+)\/(.*)$/.exec(url.pathname);
    return m && KINDS[m[1].split("-")[0]] ? { url, a: art(m[1]), rest: m[2].replace(/^_api\//, "") } : null;
  };
  const ends = new Set(Object.values(KINDS).map((k) => k.end));
  const server = http.createServer((req, res) => {
    const to = at(req);
    if (!to) { res.writeHead(404); return res.end(); }
    const { url, a, rest } = to, base = `/a/${a.id}/`, origin = "http://" + req.headers.host;
    if (rest === "") {
      const viewer = req.headers["sec-fetch-dest"] === "document";
      const cfg = { id: a.id, api: base + "_api", token: viewer ? "stok" : "ptok", title: a.id, version: a.version, origin };
      const { html, nonce } = viewer ? shellPage({ ...cfg, src: base, lang: "en" }) : {};
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": viewer ? shellCSP(nonce) : PAGE_CSP, "Cache-Control": "no-store" });
      return res.end(viewer ? html : pageHTML(a).replace("<head>", () => "<head><script>" + runtime + "(" + json({ ...cfg, caps: KINDS[a.kind].caps, viewer: { id: "u_me" }, home: base }) + ");</script>"));
    }
    if (req.method === "GET" && ends.has(rest)) {
      if (away) { res.writeHead(503); return res.end(); }
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*" });
      const s = { a, end: rest, send: (m) => res.write(`data: ${JSON.stringify(m)}\n\n`), cut: () => res.destroy() };
      res.write("retry: 2000\n: magpie\n\n");
      const first = hello(a, rest, url);
      if (first) s.send(first);
      open.add(s);
      if (!res.socketed) held.add(a.id + " " + rest);
      return res.on("close", () => open.delete(s));
    }
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const ok = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
      if (rest === "comments") {
        const versions = Array.from({ length: a.version }, (_, i) => ({ n: a.version - i, at: "2026-01-01T00:00:00Z", label: "", agent: "claude", agentName: "Claude Code" }));
        return ok({ threads: a.threads, version: a.version, versions, agent: { can: "no_session" }, me: "u_me" });
      }
      if (rest === "shell") return ok({ can: true, host: "example.com", ...(a.link ? { url: "https://example.com/a/x", on: true } : {}) });
      if (rest === "db" || rest === "reads") return ok({ doc: { id: "a", path: "items/a", data: { v: a.v }, version: a.seq, updated: "2026-01-01T00:00:00Z" } });
      if (rest === "session") return ok(messages(a));
      if (rest === "server") {
        const snap = { seq: a.seq, state: { v: a.v }, computed: {}, texts: {}, files: {}, journal: [] };
        return late ? late.push(() => ok(snap)) : ok(snap);
      }
      if (rest === "desktop") return ok({ ok: true, value: "darwin" });
      ok({});
    });
  });
  if (sockets) overSockets(server);
  else server.on("upgrade", (req, sock) => sock.destroy());
  t.after(() => { server.closeAllConnections(); for (const s of [...open]) s.cut(); server.close(); });
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return {
    held, // the streams that held one of the browser's six connections
    address: (id) => `http://127.0.0.1:${server.address().port}/a/${id}/`,
    // the artifact's streams that are open
    streams: (id) => [...open].filter((s) => s.a.id === id).map((s) => s.end).sort(),
    // something new to say on every stream of the artifact; heard by none
    // while they are away
    change(id, v) {
      const a = art(id);
      a.v = v;
      a.seq++;
      a.threads = [...a.threads, { id: "t" + a.seq, label: "", version: a.version, author: "u_me", created: "2026-01-01T00:00:00Z", comments: [{ id: "c" + a.seq, author: "u_me", text: v, at: "2026-01-01T00:00:00Z" }] }];
      if (a.kind === "version" || a.kind === "plain") {
        a.version++;
        tell(a, "events", { version: a.version });
        tell(a, "shell", { version: a.version });
      }
      a.link = true;
      tell(a, "shell", { comments: true, link: true });
      if (a.kind === "data") tell(a, "events", { paths: ["items/a"] });
      if (a.kind === "reads") tell(a, "reads/events", { alias: "src", paths: ["items/a"] });
      if (a.kind === "session") tell(a, "session/events", messages(a));
      if (a.kind === "server") tell(a, "server/events", { seq: a.seq });
      if (a.kind === "desktop") tell(a, "desktop/events", { id: "app", event: "x", payload: v });
    },
    // answers to a page's sync are kept back until they are let go
    keepSyncs() { late = []; return { kept: () => late.length, letGo() { const l = late; late = null; for (const f of l) f(); } }; },
    // magpie away: every stream ends, and none opens
    away(on) {
      away = on;
      if (on) for (const s of [...open]) s.cut();
    },
  };
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
const until = async (what, ok, ms = 10000) => {
  for (const end = Date.now() + ms; !ok();) {
    assert.ok(Date.now() < end, what());
    await new Promise((r) => setTimeout(r, 25));
  }
};
// the streams a page of this kind has open, with its viewer's
const its = (kind) => [...new Set([KINDS[kind].end, "shell"])].sort();
const connected = (site, id) => until(() => `${id} has [${site.streams(id)}] open`, () => String(site.streams(id)) === String(its(id.split("-")[0])));
const gone = (site, id) => until(() => `${id} still has [${site.streams(id)}] open`, () => !site.streams(id).length);
// what the page itself shows, and what its viewer does: the open comments
// and the link
const saw = (page, v) => page.frameLocator("#page").locator("#saw", { hasText: v }).waitFor({ timeout: 12000 });
const viewerSaw = async (page, comments) => {
  await page.locator(".bar .count", { hasText: String(comments) }).waitFor({ timeout: 12000 });
  await page.locator(".bar .inv.live").waitFor({ timeout: 12000 });
};
const say = (id, p) => p.catch((e) => assert.fail(`${id}: ${e.message}`));
const before = { version: "v1", plain: "v1", desktop: "nothing" };
const after = { version: "v2", plain: "v2" };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`fourteen artifact pages open at once load and hear (${engine})`, async (t) => {
    const site = await fakeMagpie(t);
    const browser = await launch(engine);
    t.after(() => browser.close());
    // one context is one browser profile: its pages share the connections
    const context = await browser.newContext();
    const pages = new Map(), errors = [];
    for (const n of [1, 2]) for (const kind of Object.keys(KINDS)) {
      const id = `${kind}-${n}`, page = await context.newPage(), which = `page ${pages.size + 1}, ${id}`;
      page.on("pageerror", (e) => errors.push(id + ": " + e));
      await say(which, page.goto(site.address(id), { timeout: 15000 }));
      await say(which, saw(page, before[kind] || "first"));
      pages.set(id, page);
    }
    assert.equal(pages.size, 14);
    for (const [id, page] of pages) {
      assert.equal(await page.evaluate(() => document.visibilityState), "visible");
      await connected(site, id);
    }
    assert.deepEqual([...site.held], [], "held a connection of the six");
    for (const id of pages.keys()) site.change(id, "second");
    for (const [id, page] of pages) {
      await say(id, saw(page, after[id.split("-")[0]] || "second"));
      await say(id + "'s viewer", viewerSaw(page, 1));
    }
    assert.deepEqual([...site.held], [], "held a connection of the six");
    assert.deepEqual(errors, []);
  });

  for (const kind of Object.keys(KINDS)) {
    test(`a ${kind} page's streams lost and back bring what came meanwhile (${engine})`, async (t) => {
      const site = await fakeMagpie(t);
      const browser = await launch(engine);
      t.after(() => browser.close());
      const page = await browser.newPage(), id = kind + "-1";
      await page.goto(site.address(id));
      await saw(page, before[kind] || "first");
      await connected(site, id);
      site.away(true);
      await gone(site, id);
      site.change(id, "second");
      site.away(false);
      await say("the viewer", viewerSaw(page, 1));
      await connected(site, id);
      // a desktop event is said once, to who is there: its stream comes back
      if (kind === "desktop") site.change(id, "second");
      await say("the page", saw(page, after[kind] || "second"));
      // one that has been a WebSocket comes back as one
      assert.deepEqual([...site.held], []);
    });
  }

  test(`a server page told of a change while it syncs syncs again (${engine})`, async (t) => {
    const site = await fakeMagpie(t);
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage(), id = "server-1";
    await page.goto(site.address(id));
    await saw(page, "first");
    await connected(site, id);
    const syncs = site.keepSyncs();
    site.change(id, "second");
    await until(() => "no sync came", syncs.kept);
    site.change(id, "third");
    await viewerSaw(page, 2); // the page has been told by now
    syncs.letGo();
    await saw(page, "third");
  });

  test(`with no WebSocket through, a page hears by EventSource (${engine})`, async (t) => {
    const site = await fakeMagpie(t, { sockets: false });
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage();
    for (const kind of Object.keys(KINDS)) {
      const id = kind + "-1";
      await page.goto(site.address(id));
      await say(id, saw(page, before[kind] || "first"));
      await connected(site, id);
      site.change(id, "second");
      await say(id, saw(page, after[kind] || "second"));
      await say(id + "'s viewer", viewerSaw(page, 1));
      await connected(site, id);
      site.away(true);
      await gone(site, id);
      site.change(id, "third");
      site.away(false);
      await say(id + "'s viewer, back", viewerSaw(page, 2));
      await connected(site, id);
      if (kind === "desktop") site.change(id, "third");
      await say(id + ", back", saw(page, after[kind] ? "v3" : "third"));
    }
    assert.ok(site.held.size > Object.keys(KINDS).length, [...site.held].join());
  });
}
