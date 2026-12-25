// Run with Node's test runner and Playwright on the module path; see README.md.
// The owner's side of comments on a shared link, in the viewer shell
// (internal/artifact/shell.js): the invite button and its menu, a visitor's
// thread among the owner's own, its answer, and the line when the link
// can't be read. What a visitor typed is shown as typed, however long and
// whatever it looks like, with the word that says a visitor wrote it.
// A thread given to an agent: whether it can be and why not, what the agent
// changed, looked at before it is a version, and the version put on the link.
// In both engines, at 390, 420 and 980, in every language. magpie is faked:
// internal/artifact's visitors_test.go and internal/gateway's
// artifacts_link_comments_test.go and artifacts_visitors_test.go hold what
// it answers.
// SHOTS=<folder> keeps pictures.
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
// ShellPage's markup
function shellPage(cfg) {
  const nonce = crypto.randomBytes(18).toString("base64url");
  const json = JSON.stringify(cfg).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>Plan</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="Plan"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json});</script></body></html>`;
  return { html, nonce };
}
const PAGE = `<!doctype html><html><head><title>Plan</title><style>
body{margin:0;font:16px/1.5 -apple-system,sans-serif;background:light-dark(#fff,#1b1b1d);color:light-dark(#1d1d1f,#f2f2f3);color-scheme:light dark}
section{padding:20px 24px;min-height:150px}h1{font-size:22px;margin:0}</style></head><body>
<section><h1 id=a>Autumn plan</h1><p>What we ship this week.</p></section><section><h2 id=b>Costs</h2><p>Hosting and mail.</p></section>
<script>window.claude && claude.use("comments")</script></body></html>`;
const ME = "u_0123456789abcdef01234567", HOST = "pages.example";
const now = new Date().toISOString();
const own = (id, text) => ({ id, label: "", version: 1, author: ME, created: now, comments: [{ id: "c" + id, author: ME, text, at: now }], here: true, home: 1 });
// a visitor's thread, as artifact.ListAll says it
const theirs = (id, name, text, more = {}) => ({
  id, label: "Heading", anchor: { path: "#b", x: 0.5, y: 0.5 }, version: 1, author: "visitor", created: now, link: true, onLink: true, here: true, home: 1,
  comments: [{ id, author: "visitor", visitor: name, text, at: now }], ...more,
});

// can: the site takes comments; on: the link does; up: there is a link
async function fakeMagpie(t, { lang = "en", threads = [], can = true, on = true, up = on, failed = false, at = now, theme, visitorAgent, held = 0, files = [], title = "Autumn plan", lan = null } = {}) {
  const streams = new Set(), calls = [];
  const state = { threads, can, on, up, failed, at, refuse: "", visitorAgent, held, files, sum: "s1", lan };
  const link = "https://" + HOST + "/a/aaaaaaaaaaaaaaaa";
  const invite = () => ({ can: state.can, host: HOST, ...(state.up ? { url: link, on: state.on } : {}) });
  const server = http.createServer((req, res) => {
    const p = new URL(req.url, "http://x").pathname, api = "/a/x/_api";
    const json = (status, v) => { res.writeHead(status, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
    if (p === "/a/x/") {
      if (req.headers["sec-fetch-dest"] === "document") {
        const { html, nonce } = shellPage({ api, token: "stok", id: "x", title, src: "/a/x/", version: 1, pinned: false, origin: "http://" + req.headers.host, lang, base: "/a/" });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
        return res.end(theme ? html.replace("<html>", `<html data-theme="${theme}">`) : html);
      }
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
      const cfg = { api, token: "ptok", caps: { comments: {} }, viewer: { id: ME }, version: 1, home: "/a/x/", origin: "http://" + req.headers.host };
      return res.end(PAGE.replace("<head>", () => "<head><script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>"));
    }
    if (p === "/a/x/_api/shell" && req.method === "GET") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write("retry: 2000\n\n");
      streams.add(res);
      req.on("close", () => streams.delete(res));
      return;
    }
    if (p !== "/a/x/_api/shell" && p !== "/a/x/_api/comments") { res.writeHead(404); return res.end(); }
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const c = JSON.parse(body), th = state.threads.find((x) => x.id === c.thread);
      calls.push(c);
      if (p.endsWith("/shell")) {
        if (state.lan && c.op.startsWith("lan")) {
          if (c.op !== "lan") state.lan = { ...state.lan, on: c.op === "lan-on" };
          const { urls, ...rest } = state.lan;
          return json(200, rest.on && urls ? { ...rest, urls } : rest);
        }
        if (state.refuse && c.op !== "invite") return json(502, { error: { code: state.refuse, message: "raw words" } });
        if (c.op === "invite-on") state.up = state.on = true;
        else if (c.op === "invite-off") state.on = false;
        else if (c.op === "unshare") state.up = state.on = false;
        else if (c.op === "link-update") state.held = 0;
        else if (c.op !== "invite") return json(400, { error: { code: "bad", message: "?" } });
        return json(200, invite());
      }
      if (c.op === "list" || c.op === "pull") {
        return json(200, {
          threads: state.threads, version: 1, ...(state.visitorAgent ? { visitorAgent: state.visitorAgent } : {}), versions: [{ n: 1, at: now, label: "" }], agent: { id: "claude", name: "Claude Code", can: "available" }, me: ME,
          ...(state.up && state.can ? { link: { on: state.on, ...(state.at ? { at: state.at } : {}), ...(state.failed ? { failed: true } : {}), ...(state.held ? { held: state.held } : {}) } } : {}),
        });
      }
      if (state.refuse) return json(502, { error: { code: state.refuse, message: "raw words" } });
      if (c.op === "send") th.run = { agent: "claude", state: "working", at: now };
      if (c.op === "changes" || c.op === "use") {
        if (state.gone || c.op === "use" && c.sum !== state.sum) return json(409, { error: { code: "changed", message: "raw words" } });
        if (c.op === "changes") return json(200, { version: 1, sum: state.sum, files: state.files });
      }
      if (c.op === "use" || c.op === "discard") delete th.draft;
      if (c.op === "discard" || c.op === "stop") delete th.run;
      if (c.op === "use") { state.held = 2; th.run = { agent: "claude", state: "done", at: now, version: 2 }; }
      if (c.op === "reply") th.comments.push({ id: "r" + calls.length, author: ME, text: c.text, at: now });
      if (c.op === "resolve") th.resolved = c.resolved;
      if (c.op === "delete" && c.comment) th.comments = th.comments.filter((x) => x.id !== c.comment);
      else if (c.op === "delete") state.threads = state.threads.filter((x) => x !== th);
      json(200, {});
    });
  });
  t.after(() => { for (const s of streams) s.destroy(); server.close(); });
  overSockets(server);
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return {
    origin: `http://127.0.0.1:${server.address().port}`, state, calls,
    tell() { for (const s of streams) s.write('data: {"link":true}\n\n'); },
    connected: async () => { while (!streams.size) await new Promise((r) => setTimeout(r, 15)); },
  };
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
async function open(t, engine, opts = {}) {
  const site = await fakeMagpie(t, opts);
  const browser = await launch(engine);
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: opts.width || 980, height: opts.height || 720 }, colorScheme: opts.theme || "light" });
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  // __copied: what went to the clipboard, which is this computer's own and
  // isn't touched
  if (opts.copies) await page.addInitScript(() => {
    if (window !== top) return;
    window.__copied = [];
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: {
      writeText: async (s) => { window.__copied.push(s); },
      write: async ([item]) => { window.__copied.push(await (await item.getType("text/plain")).text()); },
    } });
  });
  await page.goto(site.origin + "/a/x/");
  await page.waitForSelector(".bar");
  await site.connected();
  if (site.state.can) await page.waitForSelector(".bar .inv");
  await page.frameLocator("#page").locator("#b").waitFor();
  return { site, page, errors };
}
const menu = (page) => page.locator(".inv-menu.in");
const items = (page) => page.locator(".inv-menu .mi:visible").allTextContents();
const card = (page) => page.locator(".pop.in:not(.noev)"); // noev: what flash says
const closed = (page) => page.waitForFunction(() => !document.querySelector(".pop:not(.noev)"));
const listOpen = (page) => page.locator(".drawer.in").count();
const pills = (page) => page.locator(".drawer .dwho button");
// the list lies over the bar's buttons
const closeList = async (page) => {
  await page.keyboard.press("Escape");
  await page.waitForFunction(() => !document.querySelector(".drawer.in"));
};
const openList = async (page) => {
  if (await listOpen(page)) return;
  await page.locator(".bar button", { has: page.locator(".count") }).click();
  await page.locator(".drawer.in").waitFor();
};
// nothing in sel is past the window's edge or wider than what holds it
const fits = (page, sel) => page.evaluate((sel) => Array.from(document.querySelectorAll(sel)).flatMap((e) => {
  const r = e.getBoundingClientRect(), out = [];
  if (r.left < -0.5 || r.right > innerWidth + 0.5) out.push(e.className + " is off the window: " + [r.left, r.right, innerWidth]);
  if (e.scrollWidth > e.clientWidth + 1) out.push(e.className + " scrolls sideways: " + e.scrollWidth + " > " + e.clientWidth);
  return out;
}), sel);
const still = (page) => page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
const shot = async (page, name) => {
  fs.mkdirSync(process.env.SHOTS, { recursive: true });
  await still(page);
  await page.waitForTimeout(150);
  await page.screenshot({ path: path.join(process.env.SHOTS, name + ".png") });
};
const ENGINES = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const HTML = '<img src=x onerror="top.pwned=1"><b>bold</b>';
const LONG = "W".repeat(400), NAME = "N".repeat(60);
const CLAUDE = { can: true, id: "claude", name: "Claude Code" };
const no = (why, more) => ({ can: false, id: "claude", name: "Claude Code", why, ...more });
const WHY = { old: no("old", { needs: "2.1.356" }), key: no("key"), model: no("model"), subscription: no("subscription"), system: no("system") };
const DRAFT = { run: { agent: "claude", state: "done", at: now }, draft: { said: "The costs are split.", changes: true } };
const FILES = [{ name: "index.html", rows: [
  { k: "…", n: 41 }, { k: "=", t: "<h2 id=b>Costs</h2>" }, { k: "-", t: "<p>Hosting and mail.</p>" }, { k: "+", t: "<p>Hosting: 12</p>" }, { k: "+", t: "<img src=x onerror=\"top.pwned=1\">" },
  { k: "=", t: "" }, { k: "+", t: "x".repeat(900), before: 5210, after: 88 }, { k: "…", n: 3 },
] }];
const drawer = (page) => page.locator(".source-drawer.in");
const drawerGone = (page) => page.waitForFunction(() => !document.querySelector(".source-drawer"));
const press = (box, name) => box.getByRole("button", { name, exact: true });
const LANGS = {
  en: ["Invite comments", "Visitor", "Try again", "Visitors"],
  zh: ["邀请评论", "访客", "重试", "访客"],
  "zh-TW": ["邀請留言", "訪客", "重試", "訪客"],
  ja: ["コメントに招待", "訪問者", "再試行", "訪問者"],
  de: ["Zum Kommentieren einladen", "Besucher", "Erneut versuchen", "Besucher"],
  ko: ["댓글 초대", "방문자", "다시 시도", "방문자"],
};

// what a title is in front of the link it is sent with; none is no words
const long = "长".repeat(199) + "…"; // as long as the store keeps one
const TITLES = [["Autumn plan", "Autumn plan "], [" Autumn\n plan,\r\n\tsecond\u2028draft ", "Autumn plan, second draft "], [long, long + " "], ["", ""], [" \n ", ""], ["Untitled", ""]];

for (const engine of ENGINES) {
  test(`the shared link is copied with the page's title in front (${engine})`, async (t) => {
    for (const [title, front] of TITLES) {
      const { site, page, errors } = await open(t, engine, { on: false, copies: true, title, threads: [own("mine", "Shorter")] });
      const said = JSON.stringify(title.slice(0, 30));
      const line = front + "https://" + HOST + "/a/aaaaaaaaaaaaaaaa";
      const copied = async (n) => { await page.waitForFunction((n) => window.__copied.length >= n, n); return page.evaluate(() => window.__copied); };
      await page.locator(".bar .inv").click();
      await page.locator(".inv-ask .btn").click();
      assert.deepEqual(await copied(1), [line], said + ": Invite and copy link");
      await page.waitForSelector(".bar .inv.live");
      await page.waitForFunction(() => !document.querySelector(".inv-menu"));
      await page.locator(".bar .inv").click();
      await page.locator(".inv-menu .mi", { hasText: "Copy link" }).click();
      assert.deepEqual(await copied(2), [line, line], said + ": Copy link");
      // a comment's link is this computer's own, and goes as it is
      await openList(page);
      await page.locator(".drawer .item", { hasText: "Shorter" }).click();
      await card(page).getByRole("button", { name: "Copy comment link" }).click();
      assert.equal((await copied(3))[2], site.origin + "/a/x/#comment=mine", said + ": Copy comment link");
      assert.deepEqual(errors, []);
      await page.context().browser().close();
    }
  });

  test(`the owner invites, stops comments and stops sharing (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { on: false });
    const b = page.locator(".bar .inv");
    await b.click();
    await menu(page).waitFor();
    assert.ok((await menu(page).textContent()).startsWith("Anyone with the link can open this page on " + HOST + ", comment, and see each other's comments. Your own stay on this computer, except answers to visitors."));
    assert.deepEqual(await items(page), []); // no link yet to copy or stop
    // asked once, however fast it is pressed
    await page.locator(".inv-ask .btn").dblclick();
    await page.waitForSelector(".bar .inv.live");
    assert.equal(site.calls.filter((c) => c.op === "invite-on").length, 1);
    // copied and closed, or, where the browser let it copy nothing, open on Copy link
    await page.waitForFunction(() => !document.querySelector(".inv-ask"));
    if (!await menu(page).count()) await b.click();
    await menu(page).waitFor();
    assert.deepEqual(await items(page), ["Copy link", "Stop comments", "Stop sharing"]);
    // Escape closes it, back to the button
    await page.keyboard.press("Escape");
    await menu(page).waitFor({ state: "detached" });
    assert.ok(await b.evaluate((e) => e === document.activeElement));

    // with comments on the link, what becomes of them is said
    await b.click();
    await page.locator(".inv-menu .mi", { hasText: "Stop sharing" }).click();
    await card(page).waitFor();
    assert.match(await card(page).textContent(), /Stop sharing\?The link stops working\. The page and visitors' comments stay on this computer\./);
    await page.keyboard.press("Escape");
    await closed(page);

    await b.click();
    await page.locator(".inv-menu .mi", { hasText: "Stop comments" }).click();
    await page.waitForSelector(".bar .inv:not(.live)");
    await b.click();
    assert.deepEqual(await items(page), ["Copy link", "Stop sharing"]);

    // Stop sharing asks first, and Enter there is Cancel; no visitor wrote
    await page.locator(".inv-menu .mi", { hasText: "Stop sharing" }).click();
    await card(page).waitFor();
    assert.match(await card(page).textContent(), /Stop sharing\?The link stops working\. The page stays on this computer\./);
    await page.keyboard.press("Enter");
    await closed(page);
    assert.equal(site.calls.filter((c) => c.op === "unshare").length, 0);
    // a site that can't be reached: it says so, and the question stays
    site.state.refuse = "link_unreachable";
    await b.click();
    await page.locator(".inv-menu .mi", { hasText: "Stop sharing" }).click();
    const stop = card(page).getByRole("button", { name: "Stop sharing", exact: true });
    await stop.click();
    await page.getByText("The link can't be reached right now").waitFor();
    assert.equal(await card(page).count(), 1);
    site.state.refuse = "";
    await stop.click();
    await closed(page);
    await b.click();
    await menu(page).waitFor();
    assert.deepEqual(await items(page), []);
    assert.deepEqual(errors, []);
  });

  test(`the owner shares on the local network, apart from the internet's link (${engine})`, async (t) => {
    const at = ["http://192.168.1.5:3428/tok/", "http://10.0.0.7:3428/tok/"], asks = "If it doesn't open for others, allow magpie in this computer's firewall.";
    const { site, page, errors } = await open(t, engine, { on: false, copies: true, lan: { on: false, urls: at, asks: true } });
    const b = page.locator(".bar .inv"), row = (name) => page.locator(".inv-menu .mi", { hasText: name });
    const copied = async (n) => { await page.waitForFunction((n) => window.__copied.length >= n, n); return page.evaluate(() => window.__copied); };
    await b.click();
    await menu(page).waitFor();
    assert.deepEqual(await items(page), ["Share on local network"]);
    assert.ok(!(await menu(page).textContent()).includes("firewall"), "a firewall before there is a link");
    await row("Share on local network").click();
    assert.deepEqual(await copied(1), ["Autumn plan " + at[0]]);
    await page.waitForSelector(".bar .inv.live");
    await page.waitForFunction(() => document.querySelectorAll(".inv-menu.in .mi").length === 3);
    assert.deepEqual(await items(page), ["Copy link · 192.168.1.5", "Copy link · 10.0.0.7", "Stop sharing"]);
    assert.ok((await menu(page).textContent()).endsWith(asks));
    assert.equal(site.calls.filter((c) => c.op === "invite-on").length, 0, "on the internet too");
    await row("10.0.0.7").click();
    assert.equal((await copied(2))[1], "Autumn plan " + at[1]);

    // on the internet as well: each has its own stop, which says which
    site.state.lan.urls = at.slice(0, 1);
    await page.keyboard.press("Escape");
    await b.click();
    await page.locator(".inv-ask .btn").click();
    await page.waitForFunction(() => !document.querySelector(".inv-ask"));
    await page.reload();
    await page.waitForSelector(".bar .inv.live");
    await b.click();
    await menu(page).waitFor();
    await page.waitForFunction(() => document.querySelectorAll(".inv-menu.in .mlbl").length === 2 || !document.querySelector(".inv-menu"));
    assert.deepEqual(await page.locator(".inv-menu .mlbl").allTextContents(), ["Internet", "Local network"]);
    assert.deepEqual(await items(page), ["Copy link", "Stop comments", "Stop sharing", "Copy link", "Stop sharing"]);
    await row("Stop sharing").nth(1).click();
    await card(page).waitFor();
    assert.match(await card(page).textContent(), /^Stop sharing on the local network\?The link stops working\./);
    await card(page).getByRole("button", { name: "Stop sharing", exact: true }).click();
    await closed(page);
    assert.deepEqual([site.state.lan.on, site.state.up], [false, true]);
    await b.click();
    await menu(page).waitFor();
    assert.deepEqual(await items(page), ["Copy link", "Stop comments", "Stop sharing", "Share on local network"]);
    await row("Share on local network").click();
    await page.waitForFunction(() => document.querySelectorAll(".inv-menu.in .mi").length === 5);
    await row("Stop sharing").nth(0).click();
    await card(page).waitFor();
    assert.match(await card(page).textContent(), /^Stop sharing on the internet\?/);
    await card(page).getByRole("button", { name: "Stop sharing", exact: true }).click();
    await closed(page);
    assert.deepEqual([site.state.lan.on, site.state.up], [true, false]);
    assert.deepEqual(errors, []);
  });

  // one sentence says why it can't be shared there, or why its link doesn't
  // open, and a site that takes no comments has no say in it
  test(`what the local network's link needs is said in one line (${engine})`, async (t) => {
    const url = ["http://192.168.1.5:3428/tok/"];
    for (const [lan, words] of [
      [{ on: false, cant: "container", asks: true }, "magpie runs in a container, which others on your network can't reach."],
      [{ on: false, cant: "address", asks: true }, "This computer isn't on a local network, so it can't share there."],
      [{ on: true, cant: "address" }, "This computer isn't on a local network, so it can't share there."],
      [{ on: true, urls: url, was: 3428, asks: true }, "Another program took the port, so links sent before don't open. Send this one."],
      [{ on: true, down: true, asks: true }, "The link can't be opened right now. Check that magpie's gateway is running."],
      [{ on: true, away: true, asks: true }, "This computer is on another network now. The link opens again once it's back."],
      [{ on: true, urls: url }, ""],
    ]) {
      const { page, errors } = await open(t, engine, { can: false, on: false, lan, width: 390 });
      await page.locator(".bar .inv").click();
      await menu(page).waitFor();
      assert.equal(await page.locator(".bar .inv").getAttribute("aria-label"), "Share");
      assert.deepEqual(await page.locator(".inv-menu .whynot").allTextContents(), words ? [words] : []);
      if (!lan.on) assert.ok(await page.locator(".inv-menu .mi").isDisabled(), words);
      assert.deepEqual((await items(page)).includes("Share on this network"), !!lan.away, words);
      assert.deepEqual(await fits(page, ".inv-menu, .inv-menu *"), []);
      assert.deepEqual(errors, []);
      await page.context().browser().close();
    }
  });

  // moved to another network: shared here instead, with a new link
  test(`a page shared on another network is shared on this one with one click (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { on: false, copies: true, lan: { on: true, away: true, asks: true } });
    await page.locator(".bar .inv").click();
    await menu(page).waitFor();
    assert.deepEqual(await items(page), ["Share on this network", "Stop sharing"]);
    // why there is no link is read before what to do about it
    assert.ok(await page.locator(".inv-menu").evaluate((m) => !!(m.querySelector(".whynot").compareDocumentPosition(m.querySelector(".mi")) & 4)));
    site.state.lan = { on: true, urls: ["http://10.0.0.7:3428/new/"], asks: true };
    await page.locator(".inv-menu .mi", { hasText: "Share on this network" }).click();
    await page.waitForFunction(() => window.__copied.length);
    assert.deepEqual(await page.evaluate(() => window.__copied), ["Autumn plan http://10.0.0.7:3428/new/"]);
    assert.deepEqual(site.calls.filter((c) => /^lan-/.test(c.op)).map((c) => c.op), ["lan-on"]);
    await page.waitForFunction(() => /Copy link/.test(document.querySelector(".inv-menu.in")?.textContent));
    assert.deepEqual(await items(page), ["Copy link", "Stop sharing"]);
    assert.deepEqual(errors, []);
  });

  test(`a site that takes no comments shows no button (${engine})`, async (t) => {
    const { site, page } = await open(t, engine, { can: false, on: false, threads: [own("o", "Mine")] });
    await openList(page);
    await page.locator(".drawer .item").waitFor();
    assert.ok(site.calls.some((c) => c.op === "invite"));
    assert.equal(await page.locator(".bar .inv").count(), 0);
    assert.equal(await page.locator(".drawer .run").count(), 0);
    assert.deepEqual(await pills(page).allTextContents(), ["All", "You", "Agents"]);
  });

  test(`visitors have a filter while there is a comment of theirs (${engine})`, async (t) => {
    const agents = own("g", "Agent's");
    agents.comments[0] = { ...agents.comments[0], author: "", agent: "claude" };
    const { site, page, errors } = await open(t, engine, { threads: [own("o", "Mine"), agents] });
    await openList(page);
    const shown = async (name) => {
      await pills(page).filter({ hasText: new RegExp("^" + name + "$") }).click();
      return (await page.locator(".drawer .item .first").allTextContents()).sort();
    };
    assert.deepEqual(await pills(page).allTextContents(), ["All", "You", "Agents"]);
    // one that says no author is still no comment of the owner's
    const v = theirs("v", "Ada", "Theirs");
    v.comments[0].author = "";
    site.state.threads = site.state.threads.concat(v);
    site.tell();
    await pills(page).nth(3).waitFor();
    assert.deepEqual(await pills(page).allTextContents(), ["All", "You", "Agents", "Visitors"]);
    assert.deepEqual(await shown("You"), ["Mine"]);
    assert.deepEqual(await shown("Agents"), ["Agent's"]);
    assert.deepEqual(await shown("All"), ["Agent's", "Mine", "Theirs"]);
    assert.deepEqual(await shown("Visitors"), ["Theirs"]);
    // comments stopped with some of theirs here: they stay too
    site.state.on = false;
    site.tell();
    await page.waitForSelector(".bar .inv:not(.live)");
    await closeList(page);
    await page.locator(".bar .inv").click();
    await page.locator(".inv-menu .mi", { hasText: "Stop sharing" }).click();
    assert.match(await card(page).textContent(), /The page and visitors' comments stay/);
    await page.keyboard.press("Escape");
    await closed(page);
    await openList(page);
    assert.deepEqual(await shown("Visitors"), ["Theirs"]);
    // with the last of theirs its filter goes, and shows the rest again
    site.state.threads = site.state.threads.filter((x) => x !== v);
    site.tell();
    await pills(page).nth(3).waitFor({ state: "detached" });
    assert.equal(await page.locator(".drawer .dwho button.on").textContent(), "All");
    assert.equal(await page.locator(".drawer .item").count(), 2);
    assert.deepEqual(errors, []);
  });

  test(`a visitor's words are shown as typed, and answered by the owner alone (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { threads: [theirs("v", "You", HTML), own("o", "Mine")] });
    await openList(page);
    const it = page.locator(".drawer .item", { hasText: "bold" });
    assert.equal(await it.locator(".first").textContent(), HTML);
    assert.match(await it.locator(".meta").textContent(), /^You · Visitor · /);
    assert.doesNotMatch(await page.locator(".drawer .item", { hasText: "Mine" }).locator(".meta").textContent(), /Visitor/);
    await it.click();
    await card(page).waitFor();
    assert.match(await card(page).locator(".msgs").textContent(), /YouVisitor/);
    assert.equal(await page.locator("#ui img, #ui b").count(), 0);
    assert.equal(await page.evaluate(() => window.pwned), undefined);
    // no agent, no picture, no editing it; its first comment goes with the thread
    assert.doesNotMatch(await card(page).innerHTML(), /Claude Code/);
    assert.equal(await card(page).locator('input[type="file"], .msgs .icon').count(), 0);
    const ta = card(page).locator("textarea");
    assert.equal(await ta.getAttribute("maxlength"), "2000");
    await ta.fill("Thank you");
    await ta.press("ControlOrMeta+Enter");
    await page.waitForFunction(() => /Thank you/.test(document.querySelector(".pop:not(.noev) .msgs").textContent));
    const said = site.calls.find((c) => c.op === "reply");
    assert.equal(said.text, "Thank you");
    assert.ok(!said.send && !said.agent && !(said.images || []).length, JSON.stringify(said));

    // what the link refuses is said, and keeps the words
    site.state.refuse = "link_closed";
    await ta.fill("One more");
    await ta.press("ControlOrMeta+Enter");
    await page.getByText("The link takes no comments any more").waitFor();
    assert.equal(await ta.inputValue(), "One more");
    site.state.refuse = "";
    // the owner's own answer can go
    await card(page).locator(".msgs .icon").first().click({ force: true });
    await page.waitForFunction(() => !/Thank you/.test(document.querySelector(".pop:not(.noev) .msgs").textContent));
    assert.ok(site.calls.some((c) => c.op === "delete" && c.thread === "v" && c.comment));

    // comments stopped elsewhere: words in the box stay in sight, an empty
    // box goes
    site.state.on = false;
    site.tell();
    await page.waitForSelector(".bar .inv:not(.live)");
    assert.equal(await ta.isVisible(), true);
    await ta.fill("");
    site.tell();
    await ta.waitFor({ state: "hidden" });
    // it is still resolved from here
    await card(page).locator('[aria-label="Resolve"], [title="Resolve"]').first().click();
    await closed(page);
    assert.ok(site.calls.some((c) => c.op === "resolve" && c.thread === "v" && c.resolved === true));
    assert.deepEqual(errors, []);
  });

  test(`a thread is given to the agent, its change looked at, used and put on the link (${engine})`, async (t) => {
    const v = theirs("v", "Ada", "Split the costs");
    v.comments.push({ id: "v2", author: "visitor", visitor: "Bo", text: "Yes please", at: now });
    const { site, page, errors } = await open(t, engine, { threads: [v], visitorAgent: CLAUDE, files: FILES });
    const ops = (op) => site.calls.filter((c) => c.op === op);
    await openList(page);
    await page.locator(".drawer .item").click();
    await card(page).waitFor();
    // the comments in sight go with it, by id
    await press(card(page), "Have Claude Code change the page").click();
    await card(page).getByText("Claude Code is working…").waitFor();
    assert.deepEqual(ops("send").map((c) => [c.thread, c.comments]), [["v", ["v", "v2"]]]);
    assert.equal(await card(page).locator(".give, .whynot").count(), 0);
    await press(card(page), "Stop").click();
    await card(page).locator(".give").waitFor();
    assert.equal(ops("stop").length, 1);

    // one that failed says so, and is given again the same way
    v.run = { agent: "claude", state: "failed", error: "it asked for something other than the page's files", at: now };
    site.tell();
    await card(page).getByText("Claude Code couldn't finish: it asked for something other than the page's files").waitFor();
    assert.equal(await card(page).locator(".give").count(), 0);
    await press(card(page), "Try again").click();
    await card(page).getByText("Claude Code is working…").waitFor();
    assert.deepEqual(ops("send")[1].comments, ["v", "v2"]);

    // what it says is words, however they look: nothing in it to press
    const said = HTML + '<a href="https://x.example/">here</a> [it](javascript:top.pwned=1) https://x.example/a';
    Object.assign(v, { run: DRAFT.run, draft: { said, changes: true } });
    site.tell();
    await card(page).locator(".said").waitFor();
    assert.equal(await card(page).locator(".said").textContent(), said);
    assert.equal(await card(page).locator(".said *").count(), 0);
    assert.equal(await card(page).locator(".give").count(), 0);
    await press(card(page), "See the change").click();
    await drawer(page).locator(".dl").first().waitFor();
    assert.deepEqual(await drawer(page).locator(".dfile").allTextContents(), ["index.html"]);
    assert.deepEqual(await drawer(page).locator(".dskip").allTextContents(), ["Unchanged lines: 41", "Unchanged lines: 3"]);
    assert.deepEqual(await drawer(page).locator(".dl").evaluateAll((ls) => ls.map((l) => l.className + "|" + l.children[0].textContent + "|" + l.children[1].textContent)), [
      "dl| |<h2 id=b>Costs</h2>", "dl del|-|<p>Hosting and mail.</p>", "dl add|+|<p>Hosting: 12</p>", 'dl add|+|<img src=x onerror="top.pwned=1">', "dl| |", "dl add|+|…5210…" + "x".repeat(900) + "…88…",
    ]);
    assert.equal(await page.locator("#ui img, #ui b").count(), 0);
    assert.equal(await page.evaluate(() => window.pwned), undefined);
    // Enter chooses nothing, and Escape only closes it
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await drawerGone(page);
    assert.equal(ops("use").length + ops("discard").length, 0);

    // another change than the one looked at is shown first
    await openList(page);
    await page.locator(".drawer .item").click();
    await press(card(page), "See the change").click();
    await drawer(page).locator(".dl").first().waitFor();
    site.state.sum = "s2";
    site.state.files = [{ name: "a.css", rows: [{ k: "+", t: "p{color:red}" }] }];
    await press(drawer(page), "Use it").click();
    await page.getByText("The page has changed. Look again.").waitFor();
    await drawer(page).getByText("p{color:red}").waitFor();
    assert.equal(v.draft.changes, true);
    await press(drawer(page), "Use it").click();
    await drawerGone(page);
    assert.deepEqual(ops("use").map((c) => c.sum), ["s1", "s2"]);

    // a version here, and on the link only once the owner says so
    await card(page).getByText("Version 2 isn't on the link yet").waitFor();
    assert.equal(await card(page).locator(".said").count(), 0);
    await page.keyboard.press("Escape");
    await closed(page);
    await page.locator(".bar .inv").click();
    assert.match(await menu(page).locator(".run").textContent(), /^Version 2 isn't on the link yet/);
    assert.deepEqual(await items(page), ["Copy link", "Stop comments", "Stop sharing"]);
    assert.equal(ops("link-update").length, 0);
    await press(menu(page), "Update link").click();
    await page.getByText("Link updated", { exact: true }).waitFor();
    assert.deepEqual(ops("link-update").map((c) => c.version), [2]);
    await menu(page).waitFor({ state: "detached" });
    await openList(page);
    await page.locator(".drawer .item").click();
    await card(page).locator(".give").waitFor();
    assert.equal(await card(page).locator(".run").count(), 0);
    assert.deepEqual(errors, []);
  });

  test(`the end of a long line of a change is in view (${engine})`, async (t) => {
    const END = "<script src=//x.example/a.js></script>", name = "n".repeat(400) + "." + END;
    const rows = ["W".repeat(3000), " ".repeat(3000), "\t".repeat(500), "x ".repeat(1500)].map((s) => ({ k: "+", t: s + END })).concat({ k: "+", t: "y".repeat(120) + END, before: 9000 });
    const { page, errors } = await open(t, engine, { threads: [theirs("v", "Ada", "Split the costs", DRAFT)], visitorAgent: CLAUDE, files: [{ name, rows }] });
    await openList(page);
    await page.locator(".drawer .item").click();
    await press(card(page), "See the change").click();
    await drawer(page).locator(".dl").first().waitFor();
    for (const width of [390, 420, 980]) {
      await page.setViewportSize({ width, height: 640 });
      await still(page);
      const seen = await page.evaluate((END) => {
        const list = document.querySelector(".source-drawer .diff"), box = list.getBoundingClientRect();
        return [...list.querySelectorAll(".dfile, .dl .dt")].map((e) => {
          const text = e.lastChild, r = document.createRange();
          if (text.nodeType !== 3 || !text.data.endsWith(END)) return "no end";
          e.scrollIntoView({ block: "end" });
          // each letter of it is inside the list, with nothing over it
          for (let i = text.data.length - END.length; i < text.data.length; i++) {
            if (text.data[i] === " ") continue;
            r.setStart(text, i);
            r.setEnd(text, i + 1);
            const c = r.getBoundingClientRect(), at = document.elementFromPoint(c.left + c.width / 2, c.top + c.height / 2);
            if (!c.width || c.left < box.left || c.right > box.right + 0.5 || at !== e) return "not seen: " + i + " at " + [c.left, c.right, box.right];
          }
          return "";
        });
      }, END);
      assert.deepEqual(seen, ["", "", "", "", "", ""], String(width));
    }
    assert.deepEqual(errors, []);
  });

  test(`a change that can't be looked through can't be used (${engine})`, async (t) => {
    const v = theirs("v", "Ada", "Split the costs", DRAFT);
    const { site, page, errors } = await open(t, engine, { threads: [v], visitorAgent: CLAUDE, files: [{ name: "index.html", much: true, rows: null }] });
    const see = async () => {
      await openList(page);
      await page.locator(".drawer .item").click();
      await press(card(page), "See the change").click();
      await drawer(page).waitFor();
    };
    const off = async () => [await press(drawer(page), "Use it").isDisabled(), await press(drawer(page), "Discard").isDisabled()];
    await see();
    await drawer(page).getByText("Too much changed to show here.").waitFor();
    assert.deepEqual(await off(), [true, false]);
    await page.keyboard.press("Escape");
    await drawerGone(page);
    // the page went on without it
    site.state.gone = true;
    await see();
    await drawer(page).getByText("The page has changed since, and this no longer fits it.").waitFor();
    assert.deepEqual(await off(), [true, false]);
    await press(drawer(page), "Discard").click();
    await drawerGone(page);
    await card(page).locator(".give").waitFor();
    assert.deepEqual(site.calls.filter((c) => /use|discard/.test(c.op)).map((c) => c.op), ["discard"]);
    assert.deepEqual(site.state.threads, [v]);
    // nothing changed: said, with nothing to look at, and it can be asked again
    Object.assign(v, { run: DRAFT.run, draft: { said: "It is split already.", changes: false } });
    site.tell();
    await card(page).getByText("Claude Code changed nothing").waitFor();
    assert.equal(await press(card(page), "See the change").count(), 0);
    assert.equal(await card(page).locator(".give").count(), 1);
    assert.deepEqual(errors, []);
  });

  test(`where no agent may take a visitor's words, one line says why (${engine})`, async (t) => {
    const v = theirs("v", "Ada", "Split the costs");
    const { site, page, errors } = await open(t, engine, { threads: [v, own("o", "Mine")], visitorAgent: WHY.old });
    await openList(page);
    await page.locator(".drawer .item", { hasText: "costs" }).click();
    const line = card(page).locator(".whynot"), give = card(page).locator(".give");
    for (const [why, say] of [
      ["old", "Claude Code can change the page from version 2.1.356 on"], ["key", "Claude Code can change the page only with Magpie's key"],
      ["model", "Pick a model for Claude Code in Magpie to have it change the page"], ["subscription", "Visitors' comments aren't given to a Claude subscription"],
      ["system", "Claude Code can't change the page on Windows yet"],
    ]) {
      site.state.visitorAgent = WHY[why];
      site.tell();
      await line.filter({ hasText: say }).waitFor();
      assert.equal(await line.textContent(), say);
      assert.equal(await give.count(), 0);
    }
    // answered as before, and one that failed isn't given again
    assert.equal(await card(page).locator("textarea").isVisible(), true);
    v.run = { agent: "claude", state: "failed", error: "", at: now };
    site.tell();
    await press(card(page), "Try again").waitFor();
    assert.equal(await press(card(page), "Try again").isDisabled(), true);
    // nothing is said of it once resolved, or with no Claude Code here
    delete v.run;
    v.resolved = true;
    site.tell();
    await line.waitFor({ state: "detached" });
    v.resolved = false;
    site.tell();
    await line.waitFor();
    site.state.visitorAgent = null;
    site.tell();
    await line.waitFor({ state: "detached" });
    assert.equal(await give.count(), 0);
    // nor on the owner's own comment
    site.state.visitorAgent = CLAUDE;
    site.tell();
    await give.waitFor();
    await page.keyboard.press("Escape");
    await closed(page);
    await openList(page);
    await page.locator(".drawer .item", { hasText: "Mine" }).click();
    await card(page).waitFor();
    assert.equal(await card(page).locator(".whynot, .give").count(), 0);
    assert.deepEqual(errors, []);
  });

  test(`what can't be read is said, never no comments (${engine})`, async (t) => {
    const yesterday = new Date(Date.now() - 26 * 3600e3).toISOString();
    const { site, page, errors } = await open(t, engine, { failed: true, at: "" });
    await openList(page);
    const line = page.locator(".drawer .run");
    assert.equal(await line.textContent(), "Comments on the link can't be read right now.Try again");
    assert.equal(await page.locator(".drawer .empty").count(), 0);
    // what was read before stays, with when
    site.state.threads = [theirs("v", "Ada", "Hello")];
    site.state.at = yesterday;
    site.tell();
    await page.locator(".drawer .item").waitFor();
    const when = await page.evaluate((s) => new Date(s).toLocaleString("en", { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" }), yesterday);
    assert.ok((await line.textContent()).includes("Last read " + when), await line.textContent() + " / " + when);
    // Try again asks the link, and the line goes once it answers
    site.state.failed = false;
    site.state.threads = [];
    const pulls = site.calls.filter((c) => c.op === "pull").length;
    await line.getByRole("button").click();
    await line.waitFor({ state: "detached" });
    assert.equal(site.calls.filter((c) => c.op === "pull").length, pulls + 1);
    assert.equal(await page.locator(".drawer .empty").textContent(), "No comments yet");
    assert.deepEqual(errors, []);
  });

  for (const [lang, words] of Object.entries(LANGS)) {
    test(`390, 420 and 980 hold long names and words (${engine}, ${lang})`, async (t) => {
      const { site, page, errors } = await open(t, engine, { lang, threads: [theirs("v", NAME, LONG), theirs("w", "Ada", "Hello there", { comments: [{ id: "w", author: "visitor", visitor: "Ada", text: "Hello there", at: now }, { id: "w2", author: ME, text: LONG, at: now }] })], failed: true });
      const b = page.locator(".bar .inv");
      for (const width of [390, 420, 980]) {
        await page.setViewportSize({ width, height: 640 });
        assert.equal(await b.getAttribute("aria-label"), words[0]);
        assert.deepEqual(await fits(page, ".bar"), []);
        for (const on of [false, true]) {
          site.state.on = on;
          site.tell();
          await page.waitForSelector(on ? ".bar .inv.live" : ".bar .inv:not(.live)");
          await b.click();
          await menu(page).waitFor();
          await still(page);
          assert.deepEqual(await fits(page, ".inv-menu, .inv-menu .mi, .inv-ask, .inv-ask .btn"), []);
          await page.locator(".inv-menu .mi").last().click();
          await card(page).waitFor();
          await still(page);
          assert.deepEqual(await fits(page, ".pop, .pop .btn"), []);
          await page.keyboard.press("Escape");
          await closed(page);
        }
        await openList(page);
        await still(page);
        assert.equal(await page.locator(".drawer .run button").textContent(), words[2]);
        assert.equal(await page.locator(".drawer .guest").first().textContent(), words[1]);
        assert.deepEqual(await fits(page, ".drawer, .drawer .run, .drawer .item"), []);
        // the filters are one line, each on one line of its own
        assert.equal(await pills(page).last().textContent(), words[3]);
        assert.deepEqual(await fits(page, ".drawer .dwho, .drawer .dwho button"), []);
        const rows = await pills(page).evaluateAll((bs) => bs.map((b) => { const r = document.createRange(); r.selectNodeContents(b); return [b.getBoundingClientRect().top, r.getClientRects().length]; }));
        assert.deepEqual(rows, rows.map(() => [rows[0][0], 1]));
        // the line keeps clear of the first comment's box
        const gap = await page.evaluate(() => document.querySelector(".drawer .item").getBoundingClientRect().top - document.querySelector(".drawer .run").getBoundingClientRect().bottom);
        assert.ok(gap >= 8, "the gap is " + gap);
        await page.locator(".drawer .item", { hasText: "NNN" }).click();
        await card(page).waitFor();
        await still(page);
        assert.deepEqual(await fits(page, ".pop, .pop .msgs"), []);
        // a long name leaves the word after it in sight
        const g = await card(page).locator(".guest").boundingBox(), c = await card(page).boundingBox();
        assert.ok(g.width > 8 && g.x + g.width <= c.x + c.width, JSON.stringify([g, c]));
        await page.keyboard.press("Escape");
        await closed(page);
        if (await listOpen(page)) await page.keyboard.press("Escape");
        await page.waitForFunction(() => !document.querySelector(".drawer.in"));
      }
      assert.deepEqual(errors, []);
    });

    test(`390, 420 and 980 hold what an agent did (${engine}, ${lang})`, async (t) => {
      const v = theirs("v", NAME, LONG);
      const { site, page, errors } = await open(t, engine, { lang, threads: [v], visitorAgent: CLAUDE, files: FILES });
      const said = [];
      // sel is inside its box, on as many lines as it needs
      const holds = async (sel, box) => {
        await still(page);
        assert.deepEqual(await fits(page, sel + ", " + box), []);
        said.push(...await page.locator(sel).allTextContents());
      };
      // what sel says once it isn't was
      const next = async (sel, change) => {
        const was = await page.locator(".pop:not(.noev)").innerText();
        change();
        site.tell();
        await page.waitForFunction(([sel, was]) => document.querySelector(sel) && document.querySelector(".pop:not(.noev)").innerText !== was, [sel, was]);
        await holds(sel, ".pop");
      };
      for (const width of [390, 420, 980]) {
        await page.setViewportSize({ width, height: 640 });
        delete v.run;
        delete v.draft;
        site.state.held = 0;
        site.tell();
        await openList(page);
        await page.locator(".drawer .item").click();
        await card(page).locator(".give").waitFor();
        await holds(".pop .give .btn", ".pop");
        for (const why of Object.keys(WHY)) await next(".pop .whynot", () => { site.state.visitorAgent = WHY[why]; });
        for (const error of ["it asked for something other than the page's files", "it couldn't open the page's files"]) await next(".pop .run", () => { v.run = { agent: "claude", state: "failed", error, at: now }; });
        site.state.visitorAgent = CLAUDE;
        await next(".pop .run", () => { Object.assign(v, { run: DRAFT.run, draft: { said: "", changes: false } }); });
        await next(".pop .run", () => { v.draft = { said: LONG, changes: true }; });
        assert.deepEqual(await fits(page, ".pop .said"), []);
        await card(page).locator(".run button").click();
        await drawer(page).locator(".dl").first().waitFor();
        await holds(".source-drawer h2, .source-drawer .dskip, .source-drawer .acts .btn", ".source-drawer, .source-drawer .diff, .source-drawer .dl, .source-drawer .acts");
        await drawer(page).locator(".btn.primary").click();
        await drawerGone(page);
        await card(page).locator(".run").waitFor();
        await holds(".pop .run", ".pop");
        await page.keyboard.press("Escape");
        await closed(page);
        await page.locator(".bar .inv").click();
        await menu(page).waitFor();
        await holds(".inv-menu .run", ".inv-menu");
        await page.keyboard.press("Escape");
        await menu(page).waitFor({ state: "detached" });
      }
      // each in this language
      const left = said.filter((s) => /Have |the page|Magpie's|given|Unchanged|Changes|Discard|Use it|See the|ready|Update link|nothing|finish/.test(s));
      if (lang === "en") assert.equal(left.length, said.length, JSON.stringify(said));
      else assert.deepEqual(left, []);
      assert.deepEqual(errors, []);
    });
  }
}

// pictures for a review, not a check
if (process.env.SHOTS) for (const lang of ["zh", "en"]) for (const theme of ["light", "dark"]) for (const width of [980, 420]) {
  test(`pictures ${lang} ${theme} ${width}`, async (t) => {
    const zh = lang === "zh", tag = [lang, theme, width].join("-");
    const th = theirs("v", zh ? "小林" : "Ada", zh ? "这里的费用能分开写吗？" : "Could the costs be split up here?");
    const o = own("o", zh ? "标题再短一点" : "A shorter title");
    const { site, page } = await open(t, "chromium", { lang, theme, width, height: width < 500 ? 780 : 720, on: false, threads: [o] });
    const b = page.locator(".bar .inv");
    await b.click(); await menu(page).waitFor(); await shot(page, "1-invite-" + tag);
    await page.keyboard.press("Escape");
    site.state.threads = [th, o]; site.state.up = site.state.on = true; site.tell();
    await page.waitForSelector(".bar .inv.live");
    await b.click(); await menu(page).waitFor(); await shot(page, "2-menu-" + tag);
    await page.locator(".inv-menu .mi").last().click(); await card(page).waitFor(); await shot(page, "3-confirm-" + tag);
    await page.keyboard.press("Escape");
    await closed(page);
    th.comments.push({ id: "r", author: ME, text: zh ? "可以，下一版拆开。" : "Yes, they will be in the next version.", at: now }); site.tell();
    await openList(page);
    await page.locator(".drawer .item", { hasText: zh ? "费用" : "costs" }).click(); await card(page).waitFor(); await shot(page, "4-thread-" + tag);
    await page.keyboard.press("Escape");
    await closed(page);
    site.state.failed = true; site.tell();
    await openList(page);
    await page.locator(".drawer .run").waitFor(); await shot(page, "5-unread-" + tag);
  });
  test(`pictures of the local network ${lang} ${theme} ${width}`, async (t) => {
    const tag = [lang, theme, width].join("-"), size = { lang, theme, width, height: width < 500 ? 780 : 720 };
    const { page } = await open(t, "chromium", { ...size, on: false, copies: true, lan: { on: false, urls: ["http://192.168.1.5:3428/tok/"], asks: true } });
    const b = page.locator(".bar .inv");
    await b.click(); await menu(page).waitFor(); await shot(page, "9-lan-offer-" + tag);
    await page.locator(".inv-menu .mi").last().click();
    await page.waitForSelector(".bar .inv.live"); await page.waitForFunction(() => document.querySelectorAll(".inv-menu.in .mi").length === 2); await shot(page, "10-lan-on-" + tag);
    await page.locator(".inv-menu .mi").last().click(); await card(page).waitFor(); await shot(page, "11-lan-stop-" + tag);
    const both = await open(t, "chromium", { ...size, on: true, lan: { on: true, urls: ["http://192.168.1.5:3428/tok/"], asks: true } });
    await both.page.locator(".bar .inv").click(); await menu(both.page).waitFor(); await shot(both.page, "12-lan-both-" + tag);
    const away = await open(t, "chromium", { ...size, on: false, lan: { on: true, away: true, asks: true } });
    await away.page.locator(".bar .inv").click(); await menu(away.page).waitFor(); await shot(away.page, "13-lan-away-" + tag);
  });
  test(`pictures of an agent's change ${lang} ${theme} ${width}`, async (t) => {
    const zh = lang === "zh", tag = [lang, theme, width].join("-");
    const v = theirs("v", zh ? "小林" : "Ada", zh ? "这里的费用能分开写吗？" : "Could the costs be split up here?");
    const files = [{ name: "index.html", rows: [
      { k: "…", n: 41 }, { k: "=", t: "<section>" }, { k: "=", t: zh ? "  <h2 id=b>费用</h2>" : "  <h2 id=b>Costs</h2>" }, { k: "-", t: zh ? "  <p>服务器和邮件。</p>" : "  <p>Hosting and mail.</p>" },
      { k: "+", t: "  <ul>" }, { k: "+", t: zh ? "    <li>服务器：每月 120 元</li>" : "    <li>Hosting: 12 a month</li>" }, { k: "+", t: zh ? "    <li>邮件：每月 30 元</li>" : "    <li>Mail: 3 a month</li>" },
      { k: "+", t: "  </ul>" }, { k: "=", t: "</section>" }, { k: "…", n: 18 },
    ] }];
    const { site, page } = await open(t, "chromium", { lang, theme, width, height: width < 500 ? 780 : 720, threads: [v], visitorAgent: CLAUDE, files });
    await openList(page);
    await page.locator(".drawer .item").click();
    await card(page).locator(".give").waitFor(); await shot(page, "6-offer-" + tag);
    site.state.visitorAgent = WHY.subscription; site.tell();
    await card(page).locator(".whynot").waitFor(); await shot(page, "7-why-" + tag);
    Object.assign(v, { run: DRAFT.run, draft: { said: zh ? "费用拆成了服务器和邮件两项。" : "I split the costs into hosting and mail.", changes: true } });
    site.state.visitorAgent = CLAUDE; site.tell();
    await card(page).locator(".said").waitFor(); await shot(page, "8-ready-" + tag);
    await card(page).locator(".run button").click();
    await drawer(page).locator(".dl").first().waitFor(); await shot(page, "9-change-" + tag);
    await drawer(page).locator(".btn.primary").click();
    await drawerGone(page);
    await card(page).locator(".run").waitFor(); await shot(page, "10-used-" + tag);
    await page.keyboard.press("Escape");
    await closed(page);
    await page.locator(".bar .inv").click(); await menu(page).waitFor(); await shot(page, "11-update-" + tag);
  });
}
