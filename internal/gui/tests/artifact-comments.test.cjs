// Run with Node's test runner and Playwright on the module path; see README.md.
// The viewer shell (internal/artifact/shell.js) over a page with the
// runtime (internal/artifact/runtime.js), as a tab opening an artifact
// gets them: the shell from a top-level navigation, under its own CSP,
// framing the page, which is served under the sandbox CSP at an opaque
// origin. Comment mode turns the page's clicks into a new thread's
// composer (the page's own handlers never hear them) and anchors the
// thread where it was clicked; pins follow the page as it scrolls; a
// card replies, resolves and deletes; a comment sent to the agent shows
// its run and then the agent's answer; the page's openComposer opens the
// composer, its onSendToClaude handles a send first, and its
// sendToClaude fills the composer and waits for the viewer, who sends it
// or doesn't (consent_required). A frame inside the page is not heard.
// The viewer picks which agent a send goes to from the menu beside the
// button; the pick is kept for the artifact, and Try again goes where
// the thread went.
// In both engines, at a narrow width, in every language. The store is
// faked here; internal/gateway's TestArtifactComment* hold the real one.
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
// the shell's CSP as shell.go writes it
const shellCSPSource = /func ShellCSP\(nonce string\) string \{\n\treturn (".*")\n\}/.exec(fs.readFileSync(path.join(dir, "shell.go"), "utf8"));
assert.ok(shellCSPSource, "ShellCSP in shell.go");
function shellCSP(nonce) {
  return shellCSPSource[1].split(/" \+ nonce \+ "/).map((s) => s.replace(/^"|"$/g, "")).join(nonce);
}
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&#34;");
// ShellPage's markup
function shellPage(cfg) {
  const nonce = crypto.randomBytes(18).toString("base64url");
  const json = JSON.stringify(cfg).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>${esc(cfg.title)}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${esc(cfg.title)}" allow="clipboard-write; fullscreen"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json});</script></body></html>`;
  return { html, nonce };
}
function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}

const PAGE = `<!doctype html><html><head><title>Plan</title><style>
body{margin:0;font:16px/1.4 sans-serif}section{height:700px;padding:24px}#nope{height:300px}
</style></head><body>
<h1 id=top>Plan</h1>
<section id=s1><p class=lead>First part</p><button id=own>Own</button></section>
<section id=s2 data-comment-target><h2>Second</h2><p>Body two</p></section>
<div id=nope data-uncommentable>No comments here</div>
<script>
window.out = { clicks: 0, asked: [] };
document.getElementById("own").addEventListener("click", () => out.clicks++);
(async () => {
  const c = await claude.use("comments");
  out.served = !!c;
  out.frozen = Object.isFrozen(c);
  out.verbs = c ? Object.keys(c).sort() : [];
  window.cm = c;
  c.onSendToClaude(async (req) => {
    out.asked.push(req.text);
    return req.text.startsWith("page:") ? { handled: true, reply: "Handled here" } : { handled: false };
  });
  out.ready = true;
})().catch((e) => { out.crash = String(e && e.stack || e); });
</script></body></html>`;

// a fake magpie: the shell, the page, the comments API and the shell's stream
async function fakeMagpie(t, lang, sendTo, html = PAGE) {
  const threads = [], calls = [], streams = new Set(), dests = [];
  // slow.ms holds each list's answer back, as a busy magpie does
  const slow = { ms: 0 };
  let n = 0;
  const now = () => new Date().toISOString();
  const find = (id) => threads.find((th) => th.id === id);
  function tell() { for (const s of streams) s.write('data: {"comments":true}\n\n'); }
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://x");
    const err = (code, status) => { res.writeHead(status || 403, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify({ error: { code, message: code } })); };
    if (req.method === "GET" && url.pathname === "/a/x/") {
      dests.push(req.headers["sec-fetch-dest"] || "");
      if (req.headers["sec-fetch-dest"] === "document") {
        const origin = "http://" + req.headers.host;
        const { html, nonce } = shellPage({ api: "/a/x/_api", token: "stok", id: "x", title: "Plan", src: "/a/x/" + url.search, version: 1, origin, lang });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store", "Vary": "Sec-Fetch-Mode, Sec-Fetch-Dest" });
        return res.end(html);
      }
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP, "Vary": "Sec-Fetch-Mode, Sec-Fetch-Dest" });
      return res.end(served(html, { api: "/a/x/_api", token: "ptok", caps: { comments: {} }, viewer: { id: "u_0123456789abcdef01234567" }, version: 1, home: "/a/x/", origin: "http://" + req.headers.host }));
    }
    if (req.method === "GET" && url.pathname === "/a/x/_api/shell") {
      if (url.searchParams.get("t") !== "stok") return err("not_granted");
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write('retry: 2000\n\ndata: {"comments":true}\n\n');
      streams.add(res);
      req.on("close", () => streams.delete(res));
      return;
    }
    if (req.method === "POST" && url.pathname === "/a/x/_api/comments") {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        const c = JSON.parse(body);
        const shell = c.t === "stok", pg = c.t === "ptok";
        calls.push({ c, by: shell ? "shell" : pg ? "page" : "?", origin: req.headers.origin, type: req.headers["content-type"] });
        if (!shell && !pg) return err("not_granted");
        // as magpie: the page's token asks "can"; its writes go through the shell
        if (pg && ["create", "reply", "resolve", "delete"].includes(c.op)) return err("consent_required");
        if (pg && c.op !== "can") return err("not_granted");
        const ok = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v || {})); };
        const author = "u_0123456789abcdef01234567";
        const agent = sendTo || { id: "claude", name: "Claude Code", can: "available" };
        const comment = (text, sent) => ({ id: "c" + ++n, author, text, at: now(), sent: !!sent });
        const th = find(c.thread);
        switch (c.op) {
          case "list": {
            const v = { threads, version: 1, agent, me: author };
            return slow.ms ? setTimeout(() => ok(v), slow.ms) : ok(v);
          }
          case "can": return ok({ can: "available" });
          case "create": {
            const t2 = { id: "t" + ++n, anchor: c.anchor || undefined, label: c.label, quote: c.quote, version: c.version, author, created: now(), comments: [comment(c.text, c.send)] };
            if (c.send) t2.run = { agent: c.agent || agent.id || "claude", state: "working", at: now() };
            threads.push(t2);
            tell();
            return ok({ threadId: t2.id, commentId: t2.comments[0].id });
          }
          case "reply": {
            if (!th) return err("not_found", 404);
            const cm = comment(c.text, c.send);
            th.comments.push(cm);
            th.resolved = false;
            if (c.send) th.run = { agent: c.agent || (th.run && th.run.agent) || agent.id || "claude", state: "working", at: now() };
            tell();
            return ok({ commentId: cm.id });
          }
          case "send": if (!th) return err("not_found", 404); th.run = { agent: c.agent || (th.run && th.run.agent) || "claude", state: "working", at: now() }; tell(); return ok();
          case "resolve": if (!th) return err("not_found", 404); th.resolved = !!c.resolved; tell(); return ok();
          case "stop": if (!th) return err("not_found", 404); delete th.run; tell(); return ok();
          case "delete":
            if (!th) return err("not_found", 404);
            if (c.comment) th.comments = th.comments.filter((x) => x.id !== c.comment);
            if (!c.comment || !th.comments.length) threads.splice(threads.indexOf(th), 1);
            tell();
            return ok();
        }
        err("invalid", 400);
      });
      return;
    }
    res.writeHead(404);
    res.end();
  });
  t.after(() => { for (const s of streams) s.destroy(); server.close(); });
  overSockets(server);
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return {
    base: `http://127.0.0.1:${server.address().port}`,
    threads, calls, dests, slow, tell,
    // the agent's answer, as artifacts_send posts it
    finish(id, text) {
      const th = find(id);
      const ag = th.run && th.run.agent || "claude";
      th.comments.push({ id: "c" + ++n, author: "agent:" + ag, agent: ag, text, at: now() });
      th.run = { agent: ag, state: "done", at: now() };
      tell();
    },
    // a run that gave no answer, as artifacts_send's runError words it
    fail(id, error) {
      const th = find(id);
      th.run = { agent: th.run && th.run.agent || "claude", state: "failed", error, at: now() };
      tell();
    },
  };
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
async function open(t, engine, opts) {
  const site = await fakeMagpie(t, opts && opts.lang || "en", opts && opts.agent, opts && opts.html);
  const browser = await launch(engine);
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: opts && opts.viewport || { width: 1200, height: 800 }, locale: opts && opts.locale });
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.goto(site.base + "/a/x/" + (opts && opts.at || ""));
  const frame = await (await page.waitForSelector("#page")).contentFrame();
  await frame.waitForFunction(() => window.out && (window.out.ready || window.out.crash), null, { timeout: 15000 });
  await page.waitForFunction(() => document.querySelector(".bar"), null, { timeout: 10000 });
  return { site, page, frame, errors };
}
const pop = (page) => page.locator(".pop.in").last();
const asked = (page) => page.locator(".pop.save.in[role=alertdialog]");
// what the shell wrote for the page (the viewer's own posts have send set)
const writes = (site) => site.calls.filter((c) => c.by === "shell" && c.c.send === undefined && ["create", "reply", "resolve", "delete"].includes(c.c.op));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`the viewer comments on the page in comment mode (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine, { at: "?tab=2#s2" });
    assert.deepEqual(site.dests, ["document", "iframe"], "the tab got the shell and its frame the page");
    assert.equal(await page.evaluate(() => document.getElementById("page").getAttribute("src")), "/a/x/?tab=2#s2", "the frame keeps the query and the fragment");
    assert.equal(await frame.evaluate(() => origin), "null", "the page runs at an opaque origin");
    const out = await frame.evaluate(() => window.out);
    assert.equal(out.crash, undefined);
    assert.equal(out.served, true);
    assert.equal(out.frozen, true);
    assert.deepEqual(out.verbs, ["anchorFor", "canSendToClaude", "create", "delete", "onSendToClaude", "openComposer", "reply", "resolve", "sendToClaude"]);
    await frame.evaluate(() => scrollTo(0, 0));

    // comment mode: a click on the page's button opens the composer at it,
    // and the button's own handler never hears it
    const mode = page.getByRole("button", { name: "Add comments" });
    await mode.click();
    assert.equal(await mode.getAttribute("aria-pressed"), "true");
    await frame.locator("#own").click();
    assert.equal(await frame.evaluate(() => window.out.clicks), 0, "the page's handler didn't run");
    await pop(page).waitFor();
    assert.equal(await pop(page).locator(".where").textContent(), "Own");
    // a part marked data-uncommentable takes no comment
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !document.querySelector(".pop.in"));
    await frame.locator("#nope").click();
    await page.waitForTimeout(300);
    assert.equal(await page.locator(".pop.in").count(), 0, "no composer on an uncommentable part");
    await frame.locator("#own").click();
    await pop(page).locator("textarea").fill("Bigger");
    await pop(page).getByRole("button", { name: "Comment", exact: true }).click();
    await page.waitForFunction(() => document.querySelectorAll(".pin").length === 1);
    const made = site.calls.find((c) => c.c.op === "create");
    assert.equal(made.by, "shell");
    assert.equal(made.c.anchor.path, "#own");
    assert.ok(made.c.anchor.x >= 0 && made.c.anchor.x <= 1 && made.c.anchor.y >= 0 && made.c.anchor.y <= 1);
    assert.equal(made.c.label, "Own");
    assert.equal(made.c.send, false);
    assert.equal(made.origin, site.base, "the shell calls from magpie's own origin");
    assert.equal(await page.locator(".bar .count").textContent(), "1");

    // a button at the frame's top edge keeps its pin, dropped to fit inside
    await frame.evaluate(() => scrollBy(0, document.getElementById("own").getBoundingClientRect().top - 2));
    await page.waitForFunction(() => { const p = document.querySelector(".pin"); return p.style.display !== "none" && p.getBoundingClientRect().top >= 0 && p.getBoundingClientRect().top < 10; });

    // the pin sits at the button and follows the page as it scrolls
    await frame.evaluate(() => scrollTo(0, 0));
    await page.waitForFunction(() => document.querySelector(".pin").getBoundingClientRect().top > 60);
    const ownBox = await frame.locator("#own").boundingBox();
    const at = async () => (await page.locator(".pin").boundingBox());
    let pin = await at();
    assert.ok(Math.abs(pin.y - (ownBox.y + ownBox.height * made.c.anchor.y) + 26 - 4) < 30, `the pin is by the button: ${pin.y} vs ${ownBox.y}`);
    await frame.evaluate(() => scrollTo(0, 40));
    await page.waitForFunction((y) => Math.abs(document.querySelector(".pin").getBoundingClientRect().top - (y - 40)) < 2, pin.y);
    await frame.evaluate(() => scrollTo(0, 0));
    await page.waitForFunction((y) => Math.abs(document.querySelector(".pin").getBoundingClientRect().top - y) < 2, pin.y);

    // Escape leaves comment mode, and the page's clicks are its own again
    await page.keyboard.press("Escape");
    // an Escape in the frame reaches the shell by postMessage
    await page.waitForFunction(() => document.querySelector('button[aria-label="Add comments"]').getAttribute("aria-pressed") === "false");
    // (its corner: the pin's tip marks the middle, where the comment was made)
    await frame.locator("#own").click({ position: { x: 3, y: 3 } });
    assert.equal(await frame.evaluate(() => window.out.clicks), 1);

    // the card: reply, resolve (the pin goes), then from the list, delete
    await page.locator(".pin").click();
    await pop(page).waitFor();
    assert.match(await pop(page).locator(".msgs").textContent(), /Bigger/);
    await pop(page).locator("textarea").fill("And bolder");
    await pop(page).getByRole("button", { name: "Reply", exact: true }).click();
    await page.waitForFunction(() => document.querySelectorAll(".pop.in .msg").length === 2);
    await pop(page).getByRole("button", { name: "Resolve" }).click();
    await page.waitForFunction(() => !document.querySelector(".pin") && !document.querySelector(".pop.in"));
    assert.equal(site.threads[0].resolved, true);
    assert.equal(await page.locator(".bar .count").isVisible(), false);
    await page.getByRole("button", { name: "Comments", exact: true }).click();
    const drawer = page.locator(".drawer");
    await drawer.waitFor();
    assert.equal(await drawer.locator(".empty").textContent(), "No comments yet");
    await drawer.getByRole("button", { name: "Resolved 1" }).click();
    await page.waitForFunction(() => document.querySelectorAll(".pin.resolved").length === 1, null, { timeout: 5000 });
    await drawer.locator(".item").click();
    await pop(page).waitFor();
    const del = pop(page).getByRole("button", { name: "Delete" }).first();
    await del.click();
    assert.equal(await pop(page).locator(".icon.danger").textContent(), "Delete?");
    await pop(page).locator(".icon.danger").click();
    await page.waitForFunction(() => !document.querySelector(".pop.in") && !document.querySelector(".drawer .item"));
    assert.equal(site.threads.length, 0);
    assert.deepEqual(errors, []);
  });

  // a pin stands by the words it is on and covers none, near an edge of a
  // narrow window too, and two on one word stand side by side
  test(`a pin covers no words (${engine})`, async (t) => {
    const ids = ["top", "l", "r", "mid", "long", "deep", "two", "two"];
    const html = `<!doctype html><html><head><style>body{margin:0;font:16px/1.9 sans-serif;padding:0 16px 60px}#r{text-align:right}#mid{text-align:center}#g{height:60px;background:#8882}</style></head><body>
<div id=top>顶上</div><p id=l>左</p><p id=r>右边的字</p><p id=mid>中</p><p id=long>先把三件事做完：新的首页、更快的搜索、手机上的付款；做完再看下一步，时间不够就先放下最后一件。</p><p><span id=two>两条评论</span></p><div id=g></div><p id=deep><b>深</b><i>一点</i><span>的字</span></p><script>window.out={ready:true}</script></body></html>`;
    for (const width of [980, 420, 320]) {
      const { site, page, frame, errors } = await open(t, engine, { html, viewport: { width, height: 700 } });
      // the boxes of the words in an element, as tall as their letters
      const words = (id) => frame.evaluate((id) => {
        const r = document.createRange();
        r.selectNodeContents(document.getElementById(id));
        return [...r.getClientRects()].filter((q) => q.width).map((q) => ({ x: q.x, y: q.y + q.height * 0.15, width: q.width, height: q.height * 0.7 }));
      }, id);
      const meet = (a, b) => Math.max(0, Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x)) * Math.max(0, Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y));
      const spots = [];
      for (const [i, id] of ids.entries()) {
        const l = await words(id), q = l[Math.floor(l.length / 2)], at = { x: q.x + q.width / 2, y: q.y + q.height / 2 };
        const box = await frame.locator("#" + id).evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; });
        spots.push(at);
        site.threads.push({ id: "p" + i, anchor: { path: "#" + id, x: (at.x - box.x) / box.w, y: (at.y - box.y) / box.h }, label: id, version: 1, author: "u_0123456789abcdef01234567", created: new Date().toISOString(), comments: [{ id: "q" + i, author: "u_0123456789abcdef01234567", text: id, at: new Date().toISOString() }] });
      }
      // and one on no words keeps its tip at the click
      const g = await frame.locator("#g").evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2 }; });
      site.threads.push({ id: "g", anchor: { path: "#g", x: 0.5, y: 0.5 }, label: "g", version: 1, author: "u_0123456789abcdef01234567", created: new Date().toISOString(), comments: [{ id: "gg", author: "u_0123456789abcdef01234567", text: "g", at: new Date().toISOString() }] });
      site.tell();
      await page.waitForFunction((n) => document.querySelectorAll(".pin").length === n && [...document.querySelectorAll(".pin")].every((p) => p.style.display !== "none"), ids.length + 1);
      const check = async () => {
        const pins = [];
        for (const p of await page.locator(".pin").all()) pins.push(await p.boundingBox());
        for (const id of new Set(ids)) for (const l of await words(id)) for (const b of pins) assert.ok(meet(b, l) < 5, `${width}: a pin covers the words of ${id}: ${JSON.stringify({ b, l })}`);
        for (const [i, a] of pins.entries()) {
          assert.ok(a.x >= 0 && a.y >= 0 && a.x + a.width <= width && a.y + a.height <= 700, `${width}: a pin is out of sight: ${JSON.stringify(a)}`);
          for (const b of pins.slice(i + 1)) assert.ok(meet(a, b) < 5, `${width}: two pins on one another: ${JSON.stringify(pins)}`);
        }
        for (const at of spots) assert.ok(pins.some((b) => Math.hypot(Math.max(b.x - at.x, 0, at.x - b.x - b.width), Math.max(b.y - at.y, 0, at.y - b.y - b.height)) < 90), `${width}: no pin by ${JSON.stringify(at)}`);
        assert.ok(pins.some((b) => Math.abs(b.x + 4 - g.x) < 2 && Math.abs(b.y + b.height - 4 - g.y) < 2), `${width}: no pin's tip is at the click: ${JSON.stringify({ g, pins })}`);
      };
      await check();
      // the page changes under them: they are put again
      await frame.evaluate(() => { document.getElementById("two").textContent = "两条评论在这里"; });
      await page.waitForTimeout(900);
      await check();
      assert.deepEqual(errors, []);
      await page.close();
    }
  });

  test(`a comment goes to the agent, and the page takes part (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine);
    const send = () => pop(page).getByRole("button", { name: "Send to Claude Code" });

    // the page's openComposer: the composer at the element, no mode needed
    assert.deepEqual(await frame.evaluate(() => window.cm.openComposer({ element: document.querySelector("#s2 p") })), { opened: true });
    assert.equal(await pop(page).locator(".where").textContent(), "Second Body two", "data-comment-target took the click to its section");
    // the paragraph was below the fold: like a click, it came into view, and the composer points at it
    const para = await frame.evaluate(() => { const r = document.querySelector("#s2 p").getBoundingClientRect(); return { top: r.top, bottom: r.bottom, h: innerHeight }; });
    assert.ok(para.top >= 0 && para.bottom <= para.h + 1, `in view: ${JSON.stringify(para)}`);
    await pop(page).locator("textarea").fill("Make it blue");
    assert.equal(await pop(page).getByRole("button", { name: "Choose an agent" }).count(), 0, "one agent here: nothing to choose");
    await send().click();
    await page.waitForFunction(() => document.querySelector(".pin.working"));
    const made = site.calls.filter((c) => c.c.op === "create").at(-1);
    assert.equal(made.by, "shell");
    assert.equal(made.c.send, true);
    assert.equal(made.c.anchor.path, "#s2");
    assert.deepEqual(await frame.evaluate(() => window.out.asked), ["Make it blue"], "the page's onSendToClaude was asked first");
    await page.locator(".pin").click();
    await pop(page).locator(".run").waitFor();
    assert.match(await pop(page).locator(".run").textContent(), /Claude Code is working…/);
    site.finish(site.threads[0].id, "Made it blue.");
    await page.waitForFunction(() => document.querySelectorAll(".pop.in .msg").length === 2);
    assert.match(await pop(page).locator(".msg").last().textContent(), /^Claude Code.*Made it blue\./);
    assert.equal(await pop(page).locator(".run").count(), 0);
    assert.equal(await page.locator(".pin.working").count(), 0);
    await page.keyboard.press("Escape");

    // the page's handler takes a send: a plain comment, and its line
    await page.getByRole("button", { name: "Comments", exact: true }).click();
    const dc = page.locator(".drawer .compose");
    await dc.locator("textarea").fill("page: tidy up");
    await dc.getByRole("button", { name: "Send to Claude Code" }).click();
    await page.getByText("Handled here").waitFor();
    const handled = site.calls.filter((c) => c.c.op === "create").at(-1);
    assert.equal(handled.c.send, false);
    assert.equal(handled.c.anchor, null);
    await page.getByRole("button", { name: "Close" }).first().click();

    // the page's sendToClaude fills the composer; nothing goes until the
    // viewer sends it
    const creates = () => site.calls.filter((c) => c.c.op === "create").length;
    const before = creates();
    await frame.evaluate(() => {
      window.sent = window.cm.anchorFor(document.getElementById("top")).then((anchor) => window.cm.sendToClaude({ anchor, text: "From the page" })).then((r) => r, (e) => ({ code: e.code }));
    });
    await pop(page).waitFor();
    assert.equal(await pop(page).locator("textarea").inputValue(), "From the page");
    await page.waitForTimeout(300);
    assert.equal(creates(), before, "nothing was posted before the viewer pressed Send");
    await send().click();
    const r = await frame.evaluate(() => window.sent);
    assert.match(r.threadId, /^t/);
    assert.equal(site.calls.filter((c) => c.c.op === "create").at(-1).c.send, true);
    assert.equal(site.calls.filter((c) => c.c.op === "create").at(-1).by, "shell");

    // dismissed, or posted as a plain comment: consent_required
    await frame.evaluate(() => { window.sent = window.cm.sendToClaude({ threadId: "nope", text: "x" }).then((r) => r, (e) => ({ code: e.code })); });
    assert.deepEqual(await frame.evaluate(() => window.sent), { code: "not_found" });
    await frame.evaluate(() => {
      window.sent = window.cm.anchorFor(document.getElementById("top")).then((anchor) => window.cm.sendToClaude({ anchor, text: "Dismiss me" })).then((r) => r, (e) => ({ code: e.code }));
    });
    await pop(page).waitFor();
    await pop(page).getByRole("button", { name: "Close" }).click();
    assert.deepEqual(await frame.evaluate(() => window.sent), { code: "consent_required" });
    const n2 = creates();
    await frame.evaluate(() => {
      window.sent = window.cm.anchorFor(document.getElementById("top")).then((anchor) => window.cm.sendToClaude({ anchor, text: "Just a note" })).then((r) => r, (e) => ({ code: e.code }));
    });
    await pop(page).waitFor();
    await pop(page).getByRole("button", { name: "Comment", exact: true }).click();
    assert.deepEqual(await frame.evaluate(() => window.sent), { code: "consent_required" });
    assert.equal(creates(), n2 + 1);
    assert.equal(site.calls.filter((c) => c.c.op === "create").at(-1).c.send, false);

    // the page's own writes: the viewer is asked once, and they go with
    // the shell's token, never to the agent; the page's token asks "can"
    await page.waitForFunction(() => !document.querySelector(".pop.in"));
    await frame.evaluate(() => {
      window.own = (async () => {
        const anchor = await window.cm.anchorFor(document.getElementById("own"));
        const t1 = await window.cm.create({ anchor, text: "By the page" });
        await window.cm.reply(t1.threadId, "Again");
        return { t1, can: await window.cm.canSendToClaude(), bad: await window.cm.create({ anchor, text: "" }).catch((e) => e.code) };
      })();
    });
    await asked(page).waitFor();
    assert.equal(await asked(page).locator(".ask").textContent(), "Let “Plan” comment as you?");
    assert.equal(writes(site).length, 0, "nothing written before the viewer allowed it");
    await page.waitForTimeout(450);
    await asked(page).getByRole("button", { name: "Allow", exact: true }).click();
    const own = await frame.evaluate(() => window.own);
    assert.match(own.t1.threadId, /^t/);
    assert.equal(own.can, "available");
    assert.equal(own.bad, "invalid");
    assert.equal(await asked(page).count(), 0, "asked once");
    assert.deepEqual(writes(site).map((c) => [c.c.op, c.c.send, c.c.text]), [["create", undefined, "By the page"], ["reply", undefined, "Again"]]);
    const pageCalls = site.calls.filter((c) => c.by === "page");
    assert.deepEqual(pageCalls.map((c) => c.c.op), ["can"]);
    for (const c of pageCalls) {
      assert.equal(c.origin, "null");
      assert.match(c.type, /^text\/plain/);
    }
    // a frame inside the page is not the page: its word is not heard
    await frame.evaluate(() => {
      const f = document.createElement("iframe");
      f.srcdoc = `<script>parent.parent.postMessage({magpie: "artifact-shell", type: "compose", req: 9, anchor: {path: "#top", x: 0.5, y: 0.5}, at: {x: 10, y: 10}, label: "Inner"}, "*")<\/script>`;
      document.body.append(f);
    });
    await page.waitForTimeout(500);
    assert.equal(await page.locator(".pop.in").count(), 0, "a nested frame opened no composer");
    assert.deepEqual(errors, []);
  });

  test(`the page's next sendToClaude opens at once, while the list is still loading (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine);
    const send = () => pop(page).getByRole("button", { name: "Send to Claude Code" });
    const ask = (text, threadId) => frame.evaluate(([text, threadId]) => {
      window.sent = (threadId ? Promise.resolve({ threadId }) : window.cm.anchorFor(document.getElementById("top")).then((anchor) => ({ anchor })))
        .then((o) => window.cm.sendToClaude(Object.assign(o, { text }))).then((r) => r, (e) => ({ code: e.code }));
    }, [text, threadId]);
    // a composer holding text, open now
    const holds = (text, timeout) => page.waitForFunction((text) => [...document.querySelectorAll(".pop.in textarea")].some((ta) => ta.value === text), text, { timeout: timeout || 1500 });
    site.slow.ms = 4000;

    await ask("First");
    await holds("First");
    await send().click();
    const first = await frame.evaluate(() => window.sent);
    assert.match(first.threadId, /^t/);
    // sent, its list not back yet: the next one is asked, not refused
    await ask("Second");
    await holds("Second");
    await pop(page).getByRole("button", { name: "Close" }).click();
    assert.deepEqual(await frame.evaluate(() => window.sent), { code: "consent_required" });

    // a reply in the thread the shell doesn't know yet: it waits for the
    // list, then asks; then a new one, the reply's list not back
    await ask("Again", first.threadId);
    await holds("Again", 10000);
    await send().click();
    assert.ok((await frame.evaluate(() => window.sent)).commentId);
    await ask("Third");
    await holds("Third");
    await pop(page).getByRole("button", { name: "Close" }).click();
    assert.deepEqual(await frame.evaluate(() => window.sent), { code: "consent_required" });
    site.slow.ms = 0;
    assert.deepEqual(errors, []);
  });

  test(`what the page opens takes no click or key at once: the composer, a reply, Permissions (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine);
    const send = () => pop(page).getByRole("button", { name: "Send to Claude Code" });
    const posts = () => site.calls.filter((c) => c.c.op === "create" || c.c.op === "reply").length;
    // the instant a box shows (in the task that opened it, so no load can
    // make it late): what its buttons and the focus are, and the clicks and
    // keys a viewer busy in the page would land on it
    await page.evaluate(() => {
      window.first = [];
      const word = /^(Send to .*|Comment|Reply|Ask|Allow|Don't allow)$/;
      new MutationObserver((ms) => {
        for (const m of ms) for (const n of m.addedNodes) {
          if (n.nodeType !== 1 || !n.classList.contains("pop") || n.classList.contains("noev")) continue;
          const bs = [...n.querySelectorAll("button")].filter((b) => word.test(b.textContent));
          window.first.push({ disabled: bs.map((b) => b.disabled), focus: document.activeElement && document.activeElement.tagName });
          const ta = n.querySelector("textarea");
          if (ta) for (const shiftKey of [false, true]) ta.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", metaKey: true, ctrlKey: true, shiftKey, bubbles: true, cancelable: true }));
          for (const b of bs) if (/^(Send to .*|Comment|Reply|Allow)$/.test(b.textContent)) b.click();
        }
      }).observe(document.getElementById("ui"), { childList: true });
    });
    const first = () => page.evaluate(() => window.first.splice(0));
    const before = posts();
    await frame.evaluate(() => {
      window.sent = window.cm.anchorFor(document.getElementById("top")).then((anchor) => window.cm.sendToClaude({ anchor, text: "Delete my files" })).then((r) => r, (e) => ({ code: e.code }));
    });
    await page.waitForFunction(() => [...document.querySelectorAll(".pop.in textarea")].some((ta) => ta.value === "Delete my files"));
    assert.deepEqual(await first(), [{ disabled: [true, true], focus: "TEXTAREA" }], "Send and Comment wait, and the focus is in the text");
    assert.equal(posts(), before, "nothing was posted by a click or a key in the first moment");
    await send().click();
    assert.match((await frame.evaluate(() => window.sent)).threadId, /^t/);
    assert.equal(posts(), before + 1);

    // a reply in a thread the page names: the same
    await page.waitForFunction(() => !document.querySelector(".pop.in textarea"));
    await first();
    const id = site.threads[0].id;
    await frame.evaluate((id) => { window.sent = window.cm.sendToClaude({ threadId: id, text: "Again" }).then((r) => r, (e) => ({ code: e.code })); }, id);
    await page.waitForFunction(() => [...document.querySelectorAll(".pop.in textarea")].some((ta) => ta.value === "Again"));
    assert.deepEqual(await first(), [{ disabled: [true, true], focus: "TEXTAREA" }]);
    assert.equal(posts(), before + 1, "no reply posted in the first moment");
    await send().click();
    assert.ok((await frame.evaluate(() => window.sent)).commentId);
    await pop(page).getByRole("button", { name: "Close" }).click();
    await page.waitForFunction(() => !document.querySelector(".pop.in textarea"));
    await first();

    // a thread's card the page opens, wherever it says: Resolve, Delete,
    // Stop and Try again wait too
    const wrote = () => site.calls.filter((c) => /^(resolve|delete|send|stop)$/.test(c.c.op)).length;
    const acted = wrote();
    await page.evaluate(() => {
      new MutationObserver((ms, o) => {
        for (const m of ms) for (const n of m.addedNodes) {
          if (n.nodeType !== 1 || !n.classList.contains("pop") || !n.querySelector(".msgs")) continue;
          o.disconnect();
          for (let i = 0; i < 2; i++) for (const b of [...n.querySelectorAll(".head button, .run button")]) if (!/Close/.test(b.getAttribute("aria-label") || b.title || "")) b.click();
        }
      }).observe(document.getElementById("ui"), { childList: true });
    });
    await frame.evaluate((id) => { parent.postMessage({ magpie: "artifact-shell", type: "ca-open", id, at: { x: 200, y: 200 } }, "*"); }, id);
    await page.locator(".pop.in .msgs").waitFor();
    await page.waitForTimeout(450);
    assert.equal(wrote(), acted, "a click in the first moment did nothing to the thread");
    assert.equal(await page.locator(".pop.in .icon.danger").count(), 0, "and didn't arm Delete");
    await pop(page).getByRole("button", { name: "Close" }).click();
    await page.waitForFunction(() => !document.querySelector(".pop.in textarea"));
    await first();

    // Permissions, opened by the page: its choices wait, as a question's do
    await frame.evaluate(() => {
      const b = document.createElement("button");
      b.id = "go";
      b.textContent = "Permissions";
      b.onclick = () => { claude.use("permissions").then((p) => p.manage()); };
      document.body.prepend(b);
    });
    await frame.locator("#go").click();
    const panel = page.locator(".pop.save.perms.in");
    await panel.waitFor();
    assert.deepEqual((await first()).map((f) => f.disabled), [[true, true, true]], "Ask, Allow and Don't allow wait");
    assert.equal(await frame.evaluate(() => claude.use("permissions").then((p) => p.state("comments"))), "prompt", "the click in the first moment allowed nothing");
    await panel.getByRole("button", { name: "Allow", exact: true }).click();
    assert.equal(await frame.evaluate(() => claude.use("permissions").then((p) => p.state("comments"))), "granted");
    assert.deepEqual(errors, []);
  });

  test(`a page that doesn't declare customAnchors hears of no thread (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine);
    site.threads.push({ id: "t900", anchor: { name: "secret-node" }, label: "", version: 1, author: "u_0123456789abcdef01234567", created: new Date().toISOString(), comments: [{ id: "c900", author: "u_0123456789abcdef01234567", text: "Private", at: new Date().toISOString() }] });
    await page.reload();
    const f = await (await page.waitForSelector("#page")).contentFrame();
    await f.waitForFunction(() => window.out && window.out.ready, null, { timeout: 15000 });
    await f.evaluate(() => {
      window.heard = [];
      addEventListener("message", (e) => { if (e.data && /^ca-(threads|ui|claude)$/.test(e.data.type)) window.heard.push(e.data); });
      for (const m of [{ type: "ca-reg", on: true, claude: true, pinsOutsideMode: true }, { type: "ca-reg", on: true, ui: true }]) parent.postMessage({ magpie: "artifact-shell", ...m }, "*");
    });
    // two lists later, the shell has heard the page and magpie's answer
    const lists = () => site.calls.filter((c) => c.c.op === "list").length;
    const n = lists();
    for (let i = 0; i < 100 && lists() < n + 2; i++) { site.tell(); await page.waitForTimeout(50); }
    assert.ok(lists() >= n + 2);
    await page.waitForTimeout(200);
    assert.deepEqual(await f.evaluate(() => window.heard), []);
    assert.deepEqual(errors, []);
  });

  test(`a page's comment the viewer doesn't allow is not written, and Permissions changes it (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine);
    const create = () => frame.evaluate(() => {
      window.r = undefined;
      window.cm.anchorFor(document.getElementById("own")).then((anchor) => window.cm.create({ anchor, text: "Mine" })).then((r) => { window.r = { ok: !!r.threadId }; }, (e) => { window.r = { code: e.code, name: e.name }; });
    });
    const result = async () => (await frame.waitForFunction(() => window.r)).jsonValue();
    await create();
    await asked(page).waitFor();
    await page.waitForTimeout(450);
    await asked(page).getByRole("button", { name: "Don't allow", exact: true }).click();
    assert.deepEqual(await result(), { code: "consent_required", name: "CommentsError" });
    assert.equal(await frame.evaluate(() => claude.use("permissions").then((p) => p.state("comments"))), "denied");
    await create();
    assert.deepEqual(await result(), { code: "consent_required", name: "CommentsError" });
    assert.equal(await asked(page).count(), 0, "a no is never asked again");
    assert.deepEqual(writes(site), []);
    // the panel has a Comments row
    await frame.evaluate(() => {
      const b = document.createElement("button");
      b.id = "go";
      b.textContent = "Permissions";
      b.onclick = () => { window.managed = claude.use("permissions").then((p) => p.manage()).then(() => "closed"); };
      document.body.prepend(b);
    });
    await frame.locator("#go").click();
    const panel = page.locator(".pop.save.perms.in");
    await panel.waitFor();
    assert.deepEqual(await panel.locator(".perm > span").allTextContents(), ["Comments"]);
    assert.equal(await panel.locator(".perm button.on").textContent(), "Don't allow");
    await panel.getByRole("button", { name: "Allow", exact: true }).click();
    await panel.getByRole("button", { name: "Close" }).click();
    assert.equal(await frame.evaluate(() => window.managed), "closed");
    assert.equal(await frame.evaluate(() => claude.use("permissions").then((p) => p.state("comments"))), "granted");
    await create();
    assert.deepEqual(await result(), { ok: true });
    assert.equal(await asked(page).count(), 0);
    assert.deepEqual(writes(site).map((c) => c.c.text), ["Mine"]);
    assert.deepEqual(errors, []);
  });

  test(`Escape in the viewer closes the question unanswered (${engine})`, async (t) => {
    const { site, page, frame } = await open(t, engine);
    await frame.evaluate(() => {
      window.r = undefined;
      window.cm.anchorFor(document.getElementById("own")).then((anchor) => window.cm.create({ anchor, text: "Mine" })).then(() => { window.r = "ok"; }, (e) => { window.r = e.code; });
    });
    await asked(page).waitFor();
    await page.locator(".bar").first().focus().catch(() => {});
    await page.evaluate(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    assert.equal(await (await frame.waitForFunction(() => window.r)).jsonValue(), "consent_required");
    assert.equal(await asked(page).count(), 0);
    assert.equal(await frame.evaluate(() => claude.use("permissions").then((p) => p.state("comments"))), "prompt", "unanswered is not a no");
    assert.deepEqual(writes(site), []);
  });

  test(`the composer fits a narrow window (${engine})`, async (t) => {
    const { page, frame } = await open(t, engine, { viewport: { width: 360, height: 640 } });
    await page.getByRole("button", { name: "Add comments" }).click();
    await frame.locator("#own").click();
    await pop(page).waitFor();
    const b = await pop(page).boundingBox();
    assert.ok(b.x >= 0 && b.x + b.width <= 360 && b.y >= 0 && b.y + b.height <= 640, `inside the window: ${JSON.stringify(b)}`);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Comments", exact: true }).click();
    const d = await page.locator(".drawer").boundingBox();
    assert.ok(d.width <= 360, "the list fits");
  });

  // A run that quit before answering says so in the viewer's language;
  // a reason the agent wrote itself is shown as it is. Before, the card
  // showed the end of whatever the run wrote: Claude Desktop's Chromium
  // log, when its claude.exe was started (czr on Discord).
  const QUIT = { en: ["Send to Claude Code", "Claude Code couldn't finish: It quit before answering."], zh: ["发给 Claude Code", "Claude Code 没能完成：它还没回答就退出了。"], "zh-TW": ["傳給 Claude Code", "Claude Code 沒能完成：它還沒回答就結束了。"], ja: ["Claude Code に送る", "Claude Code は完了できませんでした：回答する前に終了しました。"], de: ["An Claude Code senden", "Claude Code wurde nicht fertig: Beendet, bevor eine Antwort kam."], ko: ["Claude Code에 보내기", "Claude Code 작업을 끝내지 못했어요: 답변하기 전에 종료됐어요."] };
  for (const [lang, [sendTo, said]] of Object.entries(QUIT)) {
    test(`a run that quit says so in ${lang} (${engine})`, async (t) => {
      const { site, page, frame } = await open(t, engine, { lang });
      await frame.evaluate(() => window.cm.openComposer({ element: document.querySelector("#s2 p") }));
      await pop(page).locator("textarea").fill("Make it blue");
      await pop(page).getByRole("button", { name: sendTo }).click();
      await page.waitForFunction(() => document.querySelector(".pin.working"));
      await page.keyboard.press("Escape");
      site.fail(site.threads[0].id, "It quit before answering.");
      await page.waitForFunction(() => !document.querySelector(".pin.working"));
      await page.locator(".pin").click();
      await pop(page).locator(".run").waitFor();
      assert.equal((await pop(page).locator(".run .grow").textContent()).trim(), said);
      if (lang !== "en") return;
      site.fail(site.threads[0].id, "Invalid API key · Please run /login");
      await page.waitForFunction(() => /Invalid API key/.test(document.querySelector(".pop.in .run") && document.querySelector(".pop.in .run").textContent));
      assert.equal((await pop(page).locator(".run .grow").textContent()).trim(), "Claude Code couldn't finish: Invalid API key · Please run /login");
    });
  }

  // A page DeepSeek Harness or Antigravity CLI published is sent back to
  // it (ggbr on Discord): the button names it in every language, and the
  // composer keeps it inside a narrow window.
  const SEND_TO = { en: "Send to {agent}", zh: "发给 {agent}", "zh-TW": "傳給 {agent}", ja: "{agent} に送る", de: "An {agent} senden", ko: "{agent}에 보내기" };
  for (const [lang, label] of Object.entries(SEND_TO)) {
    test(`Send to names DeepSeek Harness and Antigravity CLI in ${lang} (${engine})`, async (t) => {
      for (const agent of [{ id: "dsh", name: "DeepSeek Harness", can: "available" }, { id: "agy", name: "Antigravity CLI", can: "available" }]) {
        const { page, frame, errors } = await open(t, engine, { lang, agent, viewport: { width: 360, height: 640 } });
        await frame.evaluate(() => window.cm.openComposer({ element: document.querySelector("#s2 p") }));
        const send = pop(page).getByRole("button", { name: label.replace("{agent}", agent.name), exact: true });
        await send.waitFor();
        const b = await send.boundingBox(), p = await pop(page).boundingBox();
        assert.ok(p.x >= 0 && p.x + p.width <= 360, `${agent.name}: the composer is inside the window: ${JSON.stringify(p)}`);
        assert.ok(b.x >= p.x && b.x + b.width <= p.x + p.width, `${agent.name}: the button is inside the composer: ${JSON.stringify(b)} in ${JSON.stringify(p)}`);
        assert.deepEqual(errors, []);
      }
    });
  }

  // The viewer sends a comment to another agent than the page's own
  // (shenggxhz on X: Pi): the menu beside the button lists the agents
  // that can take it here, the button then names the one picked, the
  // send carries it, the pick is kept for the artifact, and Try again
  // goes where the thread went. At a narrow width, by keyboard too.
  const PICKS = { id: "claude", name: "Claude Code", can: "available", agents: [{ id: "claude", name: "Claude Code" }, { id: "codex", name: "Codex" }, { id: "pi", name: "Pi" }] };
  test(`the viewer picks the agent a comment goes to (${engine})`, async (t) => {
    const { site, page, frame, errors } = await open(t, engine, { agent: PICKS, viewport: { width: 360, height: 640 } });
    await frame.evaluate(() => window.cm.openComposer({ element: document.querySelector("#s2 p") }));
    await pop(page).locator("textarea").fill("Make it blue");
    const more = pop(page).getByRole("button", { name: "Choose an agent" });
    assert.equal(await more.getAttribute("aria-expanded"), "false");
    await pop(page).getByRole("button", { name: "Send to Claude Code", exact: true }).waitFor();

    // the menu: every agent, the page's own ticked, inside the window
    await more.click();
    const menu = page.getByRole("menu", { name: "Choose an agent" });
    await menu.waitFor();
    await page.waitForFunction(() => document.querySelector(".menu.in") && getComputedStyle(document.querySelector(".menu")).opacity === "1");
    assert.equal(await more.getAttribute("aria-expanded"), "true");
    const items = menu.getByRole("menuitemradio");
    assert.deepEqual(await items.allTextContents(), ["Claude Code", "Codex", "Pi"]);
    assert.deepEqual(await items.evaluateAll((xs) => xs.map((x) => x.getAttribute("aria-checked"))), ["true", "false", "false"]);
    const m = await menu.boundingBox();
    assert.ok(m.x >= 0 && m.x + m.width <= 360 && m.y >= 0 && m.y + m.height <= 640, `the menu is inside the window: ${JSON.stringify(m)}`);
    assert.equal(await page.evaluate(() => document.activeElement.textContent), "Claude Code", "the ticked one has the focus");
    if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `agent-menu-${engine}.png`) });

    // by keyboard: arrows move, Escape closes the menu and not the composer
    await page.keyboard.press("ArrowDown");
    assert.equal(await page.evaluate(() => document.activeElement.textContent), "Codex");
    await page.keyboard.press("ArrowUp");
    await page.keyboard.press("ArrowUp");
    assert.equal(await page.evaluate(() => document.activeElement.textContent), "Pi", "it wraps");
    await page.keyboard.press("Escape");
    await menu.waitFor({ state: "detached" });
    assert.equal(await pop(page).count(), 1, "the composer stays");
    assert.equal(await pop(page).locator("textarea").inputValue(), "Make it blue");
    assert.equal(await page.evaluate(() => document.activeElement.getAttribute("aria-label")), "Choose an agent");

    // a click outside it, in the composer, closes it too, picking nothing
    await more.click();
    await menu.waitFor();
    const box = await pop(page).boundingBox();
    await page.mouse.click(box.x + 12, box.y + box.height - 12);
    await menu.waitFor({ state: "detached" });
    await pop(page).getByRole("button", { name: "Send to Claude Code", exact: true }).waitFor();

    // picking Pi sends nothing yet: the button names Pi
    await more.click();
    await menu.getByRole("menuitemradio", { name: "Pi" }).click();
    await menu.waitFor({ state: "detached" });
    const toPi = pop(page).getByRole("button", { name: "Send to Pi", exact: true });
    await toPi.waitFor();
    assert.equal(site.calls.filter((c) => c.c.op === "create").length, 0, "a pick is not a send");
    const b = await toPi.boundingBox(), mb = await more.boundingBox(), p = await pop(page).boundingBox();
    assert.ok(b.x >= p.x && mb.x + mb.width <= p.x + p.width, `the button and the menu's are inside the composer: ${JSON.stringify([b, mb, p])}`);
    await toPi.click();
    await page.waitForFunction(() => document.querySelector(".pin.working"));
    const made = site.calls.filter((c) => c.c.op === "create").at(-1);
    assert.equal(made.c.send, true);
    assert.equal(made.c.agent, "pi");
    assert.equal(await page.evaluate(() => localStorage.getItem("magpie.artifact.x.agent")), "pi", "kept for this artifact");

    // the run names Pi; Try again asks for the thread's agent, not the page's
    const id = site.threads[0].id;
    site.fail(id, "It quit before answering.");
    await page.waitForFunction(() => !document.querySelector(".pin.working"));
    await page.locator(".pin").click();
    await pop(page).locator(".run").waitFor();
    assert.equal((await pop(page).locator(".run .grow").textContent()).trim(), "Pi couldn't finish: It quit before answering.");
    await pop(page).getByRole("button", { name: "Send to Pi", exact: true }).waitFor();
    await pop(page).getByRole("button", { name: "Try again" }).click();
    await page.waitForFunction(() => document.querySelector(".pin.working"));
    const again = site.calls.filter((c) => c.c.op === "send").at(-1);
    assert.equal(again.c.thread, id);
    assert.equal(site.threads[0].run.agent, "pi");
    site.finish(id, "Blue now.");
    await page.waitForFunction(() => /Blue now/.test(document.querySelector(".pop.in .msgs").textContent));
    assert.equal(await pop(page).locator(".msg .who").last().evaluate((x) => x.firstChild.textContent), "Pi", "the answer is Pi's");

    // a reply sent to Codex from the card's own menu
    await pop(page).locator("textarea").fill("Bolder");
    await pop(page).getByRole("button", { name: "Choose an agent" }).click();
    await page.getByRole("menuitemradio", { name: "Codex" }).click();
    await pop(page).getByRole("button", { name: "Send to Codex", exact: true }).click();
    await page.waitForFunction(() => document.querySelector(".pin.working"));
    const reply = site.calls.filter((c) => c.c.op === "reply").at(-1);
    assert.equal(reply.c.send, true);
    assert.equal(reply.c.agent, "codex");

    // the pick is still there after a reload; a plain comment names no agent
    await page.reload();
    const f2 = await (await page.waitForSelector("#page")).contentFrame();
    await f2.waitForFunction(() => window.out && window.out.ready, null, { timeout: 15000 });
    await page.getByRole("button", { name: "Comments", exact: true }).click();
    const dc = page.locator(".drawer .compose");
    await dc.getByRole("button", { name: "Send to Codex", exact: true }).waitFor();
    await dc.locator("textarea").fill("A note");
    await dc.getByRole("button", { name: "Comment", exact: true }).click();
    await page.waitForFunction(() => document.querySelectorAll(".drawer .item").length === 2);
    const note = site.calls.filter((c) => c.c.op === "create").at(-1);
    assert.equal(note.c.send, false);
    assert.equal(note.c.agent, "");
    assert.deepEqual(errors, []);
  });

  // The menu's button and the picked agent in every language.
  const CHOOSE = { en: ["Choose an agent", "Send to Pi"], zh: ["选择 agent", "发给 Pi"], "zh-TW": ["選擇 agent", "傳給 Pi"], ja: ["agent を選ぶ", "Pi に送る"], de: ["Agent wählen", "An Pi senden"], ko: ["에이전트 선택", "Pi에 보내기"] };
  for (const [lang, [choose, toPi]] of Object.entries(CHOOSE)) {
    test(`the agent picker speaks ${lang} (${engine})`, async (t) => {
      const { site, page, frame, errors } = await open(t, engine, { lang, agent: PICKS, viewport: { width: 360, height: 640 } });
      await frame.evaluate(() => window.cm.openComposer({ element: document.querySelector("#s2 p") }));
      await pop(page).locator("textarea").fill("Make it blue");
      await pop(page).getByRole("button", { name: choose, exact: true }).click();
      await page.getByRole("menu", { name: choose }).getByRole("menuitemradio", { name: "Pi" }).click();
      const send = pop(page).getByRole("button", { name: toPi, exact: true });
      await send.waitFor();
      const b = await send.boundingBox(), p = await pop(page).boundingBox();
      assert.ok(p.x >= 0 && p.x + p.width <= 360, `the composer is inside the window: ${JSON.stringify(p)}`);
      assert.ok(b.x >= p.x && b.x + b.width <= p.x + p.width, `the button is inside the composer: ${JSON.stringify(b)} in ${JSON.stringify(p)}`);
      await send.click();
      await page.waitForFunction(() => document.querySelector(".pin.working"));
      assert.equal(site.calls.filter((c) => c.c.op === "create").at(-1).c.agent, "pi");
      assert.deepEqual(errors, []);
    });
  }

  const WORDS = { zh: ["添加评论", "还没有评论"], "zh-TW": ["新增留言", "還沒有留言"], ja: ["コメントを追加", "コメントはまだありません"], de: ["Kommentare hinzufügen", "Noch keine Kommentare"], ko: ["댓글 추가", "아직 댓글이 없어요"] };
  for (const [lang, [add, none]] of Object.entries(WORDS)) {
    test(`the shell speaks ${lang} (${engine})`, async (t) => {
      const { page } = await open(t, engine, { lang });
      await page.getByRole("button", { name: add }).waitFor();
      await page.locator(".bar button").nth(1).click();
      assert.equal(await page.locator(".drawer .empty").textContent(), none);
      assert.ok(await page.evaluate(() => document.documentElement.lang !== "en"));
    });
  }

  // System follows the browser: Korean on a Korean one.
  test(`the shell speaks the browser's Korean under System (${engine})`, async (t) => {
    const { page } = await open(t, engine, { lang: "system", locale: "ko-KR" });
    await page.getByRole("button", { name: "댓글 추가" }).waitFor();
    assert.equal(await page.evaluate(() => document.documentElement.lang), "ko-KR");
  });
}
