"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const runtime = fs.readFileSync(path.join(artDir, "runtime.js"), "utf8").replace(/\n+$/, "");
const shellJS = fs.readFileSync(path.join(artDir, "shell.js"), "utf8");
const shellCSS = fs.readFileSync(path.join(artDir, "shell.css"), "utf8");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";

function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 23: embed.picture + embed.render handle + ui.comment avoid + call.onClosing + shared user.search (${engine})`, async (t) => {
    const childId = "aaaaaaaaaaaaaaaaaaaaaaaaaa";
    const parentId = "bbbbbbbbbbbbbbbbbbbbbbbbbb";

    const childHTML = `<!doctype html><html><head><title>Child</title></head><body>
      <div id="c">child</div>
      <script>
        let seenTakes = null;
        window.addEventListener("message", (e) => {
          const t = e.data && (e.data.__frame_embed_takes || (e.data.__frame_embed_init && e.data.__frame_embed_init.takes));
          if (t) seenTakes = t;
        });
        (async () => {
          const emb = await claude.use("embed");
          const initial = emb.input();
          emb.emit({ kind: "ready", input: initial });
          if (seenTakes) emb.emit({ kind: "takes", takes: seenTakes });
          emb.onInput((next) => emb.emit({ kind: "updated", input: next }));
          window.addEventListener("message", (e) => {
            const t = e.data && (e.data.__frame_embed_takes || (e.data.__frame_embed_init && e.data.__frame_embed_init.takes));
            if (t) emb.emit({ kind: "takes", takes: t });
          });
          setTimeout(() => {
            window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
            window.dispatchEvent(new WheelEvent("wheel", { ctrlKey: true, deltaY: -40, clientX: 50, clientY: 50, bubbles: true }));
          }, 80);
        })();
      </script>
    </body></html>`;

    const parentHTML = `<!doctype html><html><head><title>Parent</title></head><body>
      <div id="toolbar" style="position:fixed;top:120px;left:120px;width:300px;height:60px;background:#111;color:#fff">Toolbar</div>
      <div id="host" style="width:320px;height:260px"></div>
      <div id="picHost" style="width:240px;height:160px"></div>
      <div id="overflow"></div>
      <script>
        window.runEmbedChecks = async () => {
          const emb = await claude.use("embed");
          const host = document.getElementById("host");
          const msgs = [], keys = [], zooms = [], statuses = [];
          const h = await emb.render(host, {
            server: "Artifacts",
            tool: "render_artifact",
            input: { slug: "${childId}", topic: "v1" },
          });
          h.onStatus((s) => statuses.push(s));
          h.onMessage((m) => msgs.push(m));
          h.onKey((k) => keys.push(k));
          h.zooms((z) => zooms.push(z));
          h.takes({ scrolls: true, drags: true });
          h.chip({ label: "Child Preview", href: "/a/${childId}/" });

          await new Promise((r) => setTimeout(r, 350));
          h.update({ server: "Artifacts", tool: "render_artifact", input: { slug: "${childId}", topic: "v2" } });
          await new Promise((r) => setTimeout(r, 120));

          const chipText = host.shadowRoot.querySelector(".mp-embed-chip")?.textContent || "";
          h.chip(null);
          const chipAfterClear = !!host.shadowRoot.querySelector(".mp-embed-chip");

          // Picture snapshot API
          const picHost = document.getElementById("picHost");
          const pic = await emb.picture(picHost, "/a/${childId}/");
          await new Promise((r) => setTimeout(r, 120));
          const picFrame = picHost.shadowRoot && picHost.shadowRoot.querySelector("iframe");
          const picInert = !!(picFrame && picFrame.inert);
          const picSandbox = picFrame ? picFrame.getAttribute("sandbox") : "";
          pic.remove();
          const picAfterRemove = !!(picHost.shadowRoot && picHost.shadowRoot.querySelector("iframe"));

          // over_cap parking when >16 frames rendered
          const extraHandles = [];
          let parked = false;
          h.onStatus((s) => { if (s.status === "fallback" && s.reason === "over_cap") parked = true; });
          const ov = document.getElementById("overflow");
          for (let i = 0; i < 16; i++) {
            const box = document.createElement("div");
            ov.appendChild(box);
            extraHandles.push(await emb.render(box, "${childId}"));
          }
          for (const eh of extraHandles) eh.remove();
          h.remove();

          return { msgs, keys, zooms, chipText, chipAfterClear, picInert, picSandbox, picAfterRemove, parked };
        };

        window.runAvoidAndCall = async () => {
          const ui = await claude.use("ui");
          const tb = document.getElementById("toolbar");
          const ctl = await ui.comment({ at: tb, change: () => {} });
          await ctl.set({ avoid: tb });
          const cm = await claude.use("comments");
          const opened = await cm.openComposer({ element: tb });

          const call = await claude.use("call");
          const closingEvents = [];
          call.onClosing((ev) => closingEvents.push(ev));
          await call.start({ prompt: "Be concise." });
          await new Promise((r) => setTimeout(r, 250));
          await call.end();
          return { opened, closingEvents };
        };
      </script>
    </body></html>`;

    const sharedHTML = `<!doctype html><html><head><title>Shared Search</title></head><body>
      <script>
        window.runSharedSearch = async () => {
          const u = await claude.use("user");
          const hits = await u.search("ali", { familiar: true });
          return hits.map((x) => ({ id: x.id, name: x.name, guest: x.guest, email: x.email }));
        };
      </script>
    </body></html>`;

    let searchReq = null;
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      if (url.pathname === "/shell") {
        const cfg = {
          id: parentId, title: "Parent", version: 1, latest: 1, pinned: false,
          api: origin + "/a/" + parentId + "/_api", token: "shell_tok",
          src: origin + "/a/" + parentId + "/",
          origin, base: "/a/", theme: "light",
          caps: { embed: { frames: true }, ui: {}, comments: {}, call: {} },
          lang: "en",
        };
        const html = `<!doctype html><html><head><meta charset="utf-8"><style>${shellCSS}</style></head><body><iframe id="page" title="Parent" allow="autoplay; clipboard-write; fullscreen"></iframe><div id="ui"></div><script>${shellJS}(${JSON.stringify(cfg).replace(/</g, "\\u003c")});</script></body></html>`;
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
        return res.end(html);
      }
      if (req.method === "GET" && url.pathname === `/a/${parentId}/_api/shell`) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        res.write(": ok\n\n");
        req.on("close", () => res.end());
        return;
      }
      if (url.pathname === `/a/${parentId}/`) {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(parentHTML, {
          id: parentId, api: origin + `/a/${parentId}/_api`, home: origin + `/a/${parentId}/`,
          origin, token: "page_tok",
          caps: { embed: { frames: true }, ui: {}, comments: {}, call: {} },
          viewer: { id: "u_me" }, version: 1,
        }));
      }
      if (url.pathname === `/a/${childId}/`) {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(childHTML, {
          id: childId, api: origin + `/a/${childId}/_api`, home: origin + `/a/${childId}/`,
          token: "child_tok", caps: { embed: {} }, viewer: { id: "u_me" }, version: 1,
        }));
      }
      if (url.pathname === "/shared") {
        const hostHTML = `<!doctype html><html><body>
          <iframe id="sf" src="${origin}/shared-frame#magpie-share=shkey23"></iframe>
          <script>
            window.addEventListener("message", (e) => {
              if (e.data && e.data.magpie === "artifact-share" && e.data.type === "hello" && e.ports && e.ports[0]) {
                e.ports[0].postMessage({
                  magpie: "artifact-share",
                  type: "session",
                  api: ${JSON.stringify(origin + "/rt")},
                  token: "rt_tok",
                  viewer: { id: "u_bob", name: "Bob", owner: false, level: "interact", guest: false },
                  caps: { user: { scopes: ["profile"] } },
                });
              }
            });
          </script>
        </body></html>`;
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
        return res.end(hostHTML);
      }
      if (url.pathname === "/shared-frame") {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(sharedHTML, {
          id: "sh23", shared: true, api: "", token: "",
          caps: { user: { scopes: ["profile"] } }, viewer: {}, version: 1,
        }));
      }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const b = raw ? JSON.parse(raw) : {};
        const send = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
        if (url.pathname === `/a/${parentId}/_api/comments`) return send({ threads: [], versions: [{ n: 1 }], me: "u_me", agent: { can: "none" } });
        if (url.pathname === `/a/${parentId}/_api/call`) {
          if (b.op === "start") return send({ callId: "call_1", mode: "pipeline", canShare: false, maxDurationMs: 120, closingLeadMs: 60 });
          if (b.op === "end") return send({ ended: true });
          return send({});
        }
        if (url.pathname === `/a/${parentId}/_api/desktop`) return send({ ok: true, value: false });
        if (url.pathname === "/rt/search") {
          searchReq = b;
          return send({ users: [{ id: "u_alice", name: "Alice Lead", guest: false }] });
        }
        res.writeHead(404); res.end();
      });
    });

    t.after(() => server.close());
    overSockets(server);
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const base = `http://127.0.0.1:${server.address().port}`;
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1000, height: 700 } });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));

    await page.goto(base + "/shell");
    const frame = page.frameLocator("#page");
    await frame.locator("#toolbar").waitFor();

    const frameObj = page.frames().find((f) => f.url().includes(`/a/${parentId}/`));
    assert.ok(frameObj, "parent artifact frame found");

    const embRes = await frameObj.evaluate(() => window.runEmbedChecks());
    assert.ok(embRes.msgs.some((m) => (m.kind === "ready" || m.kind === "updated") && m.input && m.input.topic === "v1"), "child received initial input: " + JSON.stringify(embRes));
    assert.ok(embRes.msgs.some((m) => m.kind === "updated" && m.input && m.input.topic === "v2"), "child received updated input: " + JSON.stringify(embRes));
    assert.ok(embRes.msgs.some((m) => m.kind === "takes" && m.takes && m.takes.scrolls === true), "child received takes: " + JSON.stringify(embRes));
    assert.ok(embRes.keys.includes("Escape"), "parent received forwarded Escape key: " + JSON.stringify(embRes));
    assert.ok(embRes.zooms.some((z) => z.type === "zoom" && z.deltaY === -40), "parent received forwarded zoom event: " + JSON.stringify(embRes));
    assert.equal(embRes.chipText, "Child Preview");
    assert.equal(embRes.chipAfterClear, false);
    assert.equal(embRes.picInert, true);
    assert.equal(embRes.picSandbox, "allow-scripts");
    assert.equal(embRes.picAfterRemove, false);
    assert.equal(embRes.parked, true, "oldest embed frame parked with over_cap when >16 mounted");

    const acRes = await frameObj.evaluate(() => window.runAvoidAndCall());
    assert.deepEqual(acRes.opened, { opened: true });
    assert.ok(acRes.closingEvents.length >= 1 && acRes.closingEvents[0].reason === "time_limit", `expected closing event, got ${JSON.stringify(acRes.closingEvents)}`);

    // Verify shell comment popover avoided overlapping #toolbar (120..420 x 120..180).
    const popRect = await page.locator(".pop").first().boundingBox();
    assert.ok(popRect, "comment popover visible");
    const overlaps = popRect.x < 420 && popRect.x + popRect.width > 120 && popRect.y < 180 && popRect.y + popRect.height > 120;
    assert.equal(overlaps, false, `popover ${JSON.stringify(popRect)} should avoid toolbar rect [120..420, 120..180]`);

    // Verify shared user.search hits /rt/search and returns frozen profile objects.
    const sp = await browser.newPage();
    await sp.goto(base + "/shared");
    await sp.waitForFunction(() => document.querySelector("#sf"));
    const sf = sp.frames().find((f) => f.url().includes("/shared-frame"));
    assert.ok(sf, "shared frame loaded");
    const hits = await sf.evaluate(() => window.runSharedSearch());
    assert.deepEqual(searchReq, { t: "rt_tok", query: "ali", familiar: true });
    assert.deepEqual(hits, [{ id: "u_alice", name: "Alice Lead", guest: false, email: null }]);
    assert.deepEqual(errors, []);
  });
}
