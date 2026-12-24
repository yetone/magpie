// Run with Node's test runner and Playwright on the module path; see README.md.
// Comments by version in the viewer shell (internal/artifact/shell.js): a
// version shows its own threads, in its pins, its list and the count on
// Comments. The others are folded under the list, each with its version,
// and one opens that version at the thread; so does a link to it. A
// conversation goes on with the reader to the version the agent published,
// a card that is open stays open, and words not sent yet are never lost to
// a click. A page that places its own pins is told of its version's
// threads alone. A page with one version is as it was.
// In both engines, behind magpie web's prefix, narrow and in every
// language. Which versions a thread is on is magpie's word, faked here:
// internal/artifact's TestListThreads and internal/gateway's
// TestArtifactCommentsByVersion hold the rule.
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
// a page with two parts to comment on; own: it places its own pins, by
// customAnchors ("anchors") or comments.ui ("ui"), and draws its own
// Comments button
const page = (v, own) => `<!doctype html><html><head><title>Plan</title><style>
body{margin:0;font:16px/1.5 -apple-system,sans-serif}section{padding:20px 24px;min-height:150px}h1{font-size:22px;margin:0}
</style></head><body><section><h1 id=a>Plan, version ${v}</h1><p>What we ship this week.</p></section><section><h2 id=b>Costs</h2><p>Hosting and mail.</p></section>
<script>
window.out = { threads: null, runs: [], count: null };
(async () => {
  const c = await claude.use("comments");
  if (${!!own}) {
    if (${own === "ui"}) await c.ui({ change(s) { out.threads = Object.keys(s.comments).join(" "); } });
    else await c.customAnchors({ mode() {}, reveal() {}, threads(ts) { out.threads = ts.map((t) => t.id).join(" "); }, claude(i) { out.runs.push(i.id); }, pinsOutsideMode: true });
    const ui = await claude.use("ui");
    await ui.comment({ change(s) { if (s) out.count = s.count; } });
  }
  out.ready = true;
})().catch((e) => { out.crash = String(e && e.stack || e); });
</script></body></html>`;

const ME = "u_0123456789abcdef01234567";
const now = new Date().toISOString();
const ver = (n) => ({ n, at: now, label: "", agent: "claude", agentName: "Claude Code" });
// a thread on the versions on, opening from another at home
const thread = (id, text, on, more = {}) => ({
  id, label: more.path ? "Heading" : "", anchor: more.path ? { path: more.path, x: 0.5, y: 0.5 } : undefined, version: on[0], author: ME, created: now,
  comments: [{ id: "c" + id, author: ME, text, at: now }], on, home: on[0], ...more,
});

async function fakeMagpie(t, { base = "/a/", lang = "en", versions = 2, threads = [], own = false } = {}) {
  const streams = new Set(), calls = [];
  let latest = versions;
  const tell = (m) => { for (const s of streams) s.write(`data: ${JSON.stringify(m)}\n\n`); };
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://x");
    const m = url.pathname.startsWith(base) && /^x(?:@(\d+))?\/(.*)$/.exec(url.pathname.slice(base.length));
    if (!m) { res.writeHead(404); return res.end(); }
    const pin = Number(m[1] || 0), shown = pin || latest, api = `${base}x${pin ? "@" + pin : ""}/_api`;
    if (m[2] === "") {
      if (req.headers["sec-fetch-dest"] === "document") {
        const { html, nonce } = shellPage({ api, token: "stok", id: "x", title: "Plan", src: api.replace(/_api$/, ""), version: shown, pinned: pin > 0, origin: "http://" + req.headers.host, lang, base });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
        return res.end(html);
      }
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
      const cfg = { api, token: "ptok", caps: own ? { comments: { customAnchors: true }, ui: {} } : { comments: {} }, viewer: { id: ME }, version: shown, home: base + "x/", origin: "http://" + req.headers.host };
      return res.end(page(shown, own).replace("<head>", () => "<head><script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>"));
    }
    if (m[2] === "_api/shell") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write("retry: 2000\n\n");
      streams.add(res);
      req.on("close", () => streams.delete(res));
      return;
    }
    if (m[2] !== "_api/comments") { res.writeHead(404); return res.end(); }
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      const c = JSON.parse(body);
      calls.push(c);
      const ok = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v || {})); };
      if (c.op === "list") {
        const n = c.version || shown;
        // as artifact.ListThreads says it; a thread with no `on` is an
        // older magpie's, which says nothing
        const list = threads.map(({ on, home, ...th }) => (on ? { ...th, here: on.includes(n), home } : th));
        return ok({ threads: list, version: latest, versions: Array.from({ length: latest }, (_, i) => ver(latest - i)), agent: { id: "claude", name: "Claude Code", can: "available" }, me: ME, customAnchors: own });
      }
      if (c.op === "reply") {
        const th = threads.find((x) => x.id === c.thread);
        th.comments.push({ id: "c" + calls.length, author: ME, text: c.text, at: now, sent: !!c.send });
        if (c.send) th.run = { agent: "claude", state: "working", at: now };
        tell({ comments: true });
      }
      ok({ commentId: "c" });
    });
  });
  t.after(() => { for (const s of streams) s.destroy(); server.close(); });
  overSockets(server);
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  return {
    origin: `http://127.0.0.1:${server.address().port}`, threads, calls,
    add(th) { threads.push(th); tell({ comments: true }); },
    // the agent publishes the next version, with the threads in its hands on it
    publish() {
      latest++;
      for (const th of threads) if (th.run && th.run.state === "working") th.on.push(latest);
      tell({ version: latest });
    },
    answer(id, text) {
      const th = threads.find((x) => x.id === id);
      th.comments.push({ id: "a" + id, author: "agent:claude", agent: "claude", text, at: now });
      th.run = { agent: "claude", state: "done", at: now, version: latest };
      tell({ comments: true });
    },
    connected: async () => { while (!streams.size) await new Promise((r) => setTimeout(r, 15)); },
  };
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
async function open(t, engine, opts = {}) {
  const site = await fakeMagpie(t, opts);
  const browser = await launch(engine);
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: opts.viewport || { width: 980, height: 720 } });
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await page.goto(site.origin + (opts.base || "/a/") + (opts.at || "x/"));
  await page.waitForSelector(".bar");
  await site.connected();
  return { site, page, errors };
}
const pinsAre = (page, want) => page.waitForFunction((want) => Array.from(document.querySelectorAll(".pin")).filter((p) => p.style.display !== "none").map((p) => p.textContent + ":" + p.title).sort().join("|") === want, want.join("|"));
const countIs = (page, want) => page.waitForFunction((want) => { const c = document.querySelector(".bar .count"); return (c.style.display === "none" ? "" : c.textContent) === want; }, want);
const openList = async (page, name = "Comments") => { await page.getByRole("button", { name, exact: true }).click(); await page.locator(".drawer.in").waitFor(); };
// the texts listed, and those shown under Other versions
const listed = (page) => page.locator(".drawer .list>.item .first").allTextContents();
const fold = (page) => page.locator(".drawer .others");
const others = (page) => page.locator(".drawer .list>div:not(.empty) .item:visible").allTextContents();
const card = (page) => page.locator(".pop.in");
const at = (page) => page.evaluate(() => location.pathname + location.hash);
// two versions' threads: a, b and done on the first, c on the second
const TWO = () => [
  thread("a", "Say which week", [1], { path: "#a" }),
  thread("b", "Too long", [1]),
  thread("done", "Typo", [1], { path: "#a", resolved: true }),
  thread("c", "Split the costs", [2], { path: "#b" }),
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const base of ["/a/", "/web/tok_1/a/"]) {
    test(`a version shows its own comments, and the others are a click away (${engine}, ${base})`, async (t) => {
      const { page, errors } = await open(t, engine, { base, threads: TWO() });
      // the newest: its one thread, in the pins, the count and the list
      await pinsAre(page, ["1:Split the costs"]);
      await countIs(page, "1");
      await openList(page);
      assert.deepEqual(await listed(page), ["Split the costs"]);
      assert.deepEqual(await page.locator(".drawer .seg").first().locator("button").allTextContents(), ["Open 1", "Resolved 0"]);

      // the first one's, folded under it: nothing shows until it's opened
      assert.equal(await fold(page).textContent(), "Other versions (2)");
      assert.equal(await fold(page).getAttribute("aria-expanded"), "false");
      assert.deepEqual(await others(page), []);
      await fold(page).click();
      assert.equal(await fold(page).getAttribute("aria-expanded"), "true");
      const shown = await others(page);
      assert.equal(shown.length, 2);
      assert.match(shown[0], /^The whole pageToo longv1 · You · /);
      assert.match(shown[1], /^HeadingSay which weekv1 · You · /);

      // it stays open as the list is filled again, and is filtered with it
      await page.locator(".drawer .dfilt-in").fill("week");
      assert.equal(await fold(page).textContent(), "Other versions (1)");
      assert.equal((await others(page)).length, 1);
      await page.locator(".drawer .dfilt-in").fill("");
      // Resolved has its own
      await page.locator(".drawer .seg button").nth(1).click();
      assert.deepEqual(await listed(page), []);
      assert.equal(await fold(page).textContent(), "Other versions (1)");
      assert.match((await others(page))[0], /Typo/);
      await page.locator(".drawer .seg button").first().click();

      // one opens its version, at the thread
      await page.locator(".drawer .item", { hasText: "Say which week" }).click();
      await page.waitForURL("**/x@1/#comment=a");
      await card(page).waitFor();
      assert.match(await card(page).locator(".msgs").textContent(), /Say which week/);
      await pinsAre(page, ["1:Say which week"]);
      await countIs(page, "2");
      await openList(page);
      assert.deepEqual(await listed(page), ["Too long", "Say which week"]);
      assert.equal(await fold(page).textContent(), "Other versions (1)");

      // and back: the newest's address names no version
      await fold(page).click();
      await page.locator(".drawer .item", { hasText: "Split the costs" }).click();
      await page.waitForURL("**" + base + "x/#comment=c");
      await card(page).waitFor();
      await pinsAre(page, ["1:Split the costs"]);
      assert.deepEqual(errors, []);
    });
  }

  test(`a conversation goes on to the version it made (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { threads: [thread("a", "Say which week", [1], { path: "#a" }), thread("b", "Split the costs", [1], { path: "#b" })], versions: 1 });
    await pinsAre(page, ["1:Say which week", "2:Split the costs"]);
    await page.locator(".pin", { hasText: "1" }).click();
    await card(page).locator("textarea").fill("The dates too");
    await page.getByRole("button", { name: "Send to Claude Code", exact: true }).click();
    await card(page).locator(".run .spin").waitFor();
    // version 2 is out, and the agent hasn't answered yet: the viewer is
    // on it, with the card, its run and its pin
    site.publish();
    await page.waitForFunction(() => document.querySelector(".bar .ver span")?.textContent === "v2");
    await pinsAre(page, ["1:Say which week"]);
    await countIs(page, "1");
    assert.equal(await card(page).locator(".run .spin").count(), 1);
    site.answer("a", "It says the week now.");
    await page.waitForFunction(() => /It says the week now\./.test(document.querySelector(".pop.in .msgs")?.textContent || ""));
    await pinsAre(page, ["1:Say which week"]);
    await page.getByRole("button", { name: "Close", exact: true }).click();
    await openList(page);
    assert.deepEqual(await listed(page), ["Say which week"]);
    assert.equal(await fold(page).textContent(), "Other versions (1)");
    assert.deepEqual(errors, []);
  });

  test(`a card stays open, with the words in it, when its thread is left behind (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { threads: [thread("a", "Say which week", [1], { path: "#a" })], versions: 1 });
    await pinsAre(page, ["1:Say which week"]);
    await page.locator(".pin").click();
    await card(page).locator("textarea").fill("Not sent yet");
    site.publish();
    await pinsAre(page, []);
    await countIs(page, "");
    assert.equal(await card(page).locator("textarea").inputValue(), "Not sent yet");
    // another version's thread doesn't leave the page over them
    site.add(thread("b", "Older still", [1]));
    await openList(page);
    await page.waitForFunction(() => document.querySelector(".drawer .others")?.textContent === "Other versions (2)");
    await fold(page).click();
    await page.locator(".drawer .item", { hasText: "Older still" }).click();
    assert.equal(await page.evaluate(() => document.activeElement.value), "Not sent yet", "the box with the words is pointed to");
    assert.equal(await at(page), "/a/x/");
    // nor over a comment on the page, half written under the list
    await card(page).locator("textarea").fill("");
    await page.locator(".drawer .compose textarea").fill("On the page");
    await page.locator(".drawer .item", { hasText: "Older still" }).click();
    assert.equal(await page.evaluate(() => document.activeElement.value), "On the page");
    assert.equal(await at(page), "/a/x/");
    await page.locator(".drawer .compose textarea").fill("");
    await page.locator(".drawer .item", { hasText: "Older still" }).click();
    await page.waitForURL("**/a/x@1/#comment=b");
    assert.deepEqual(errors, []);
  });

  test(`a link opens a thread on its version (${engine})`, async (t) => {
    const { site, page, errors } = await open(t, engine, { threads: TWO(), at: "x/#comment=a" });
    await page.waitForURL("**/a/x@1/#comment=a");
    await card(page).waitFor();
    assert.match(await card(page).locator(".msgs").textContent(), /Say which week/);
    // one that is on the version shown opens there
    await page.goto(site.origin + "/a/x@1/");
    await page.waitForSelector(".bar .ver");
    await page.evaluate(() => { window.same = true; location.hash = "#comment=b"; });
    await card(page).waitFor();
    assert.equal(await page.evaluate(() => window.same), true);
    // and a resolved one elsewhere, on its version, among the resolved
    await page.goto(site.origin + "/a/x/#comment=done");
    await page.waitForURL("**/a/x@1/#comment=done");
    await card(page).waitFor();
    assert.match(await card(page).locator(".msgs").textContent(), /Typo/);
    assert.deepEqual(errors, []);
  });

  for (const own of ["anchors", "ui"]) {
    test(`a page that places its own pins hears of its version's threads (${engine}, ${own})`, async (t) => {
      const threads = TWO();
      for (const th of threads) th.run = { agent: "claude", state: "done", at: now };
      const { page, errors } = await open(t, engine, { threads, own });
      const inside = async (threads, count) => {
        const frame = await (await page.waitForSelector("#page")).contentFrame();
        await frame.waitForFunction(() => window.out && (out.ready || out.crash), null, { timeout: 15000 });
        assert.equal(await frame.evaluate(() => out.crash), undefined);
        // comments.ui has no word of the runs
        await frame.waitForFunction(([threads, count, runs]) => out.threads === threads && out.count === count && Array.from(new Set(out.runs)).join(" ") === runs, [threads, count, own === "anchors" ? threads : ""]);
      };
      await inside("c", 1);
      await page.goto(new URL("/a/x@1/", page.url()).href);
      await inside("a b done", 2);
      assert.deepEqual(errors, []);
    });
  }

  test(`one version, or a magpie that names none, is as it was (${engine})`, async (t) => {
    const plain = (id, text, more) => { const { on, home, ...th } = thread(id, text, [1], more); return th; };
    for (const threads of [[thread("a", "Say which week", [1], { path: "#a" }), thread("b", "Too long", [1])], [plain("a", "Say which week", { path: "#a" }), plain("b", "Too long")]]) {
      const { page, errors } = await open(t, engine, { threads, versions: 1 });
      await pinsAre(page, ["1:Say which week"]);
      await countIs(page, "2");
      await openList(page);
      assert.deepEqual(await listed(page), ["Too long", "Say which week"]);
      assert.equal(await fold(page).count(), 0);
      assert.doesNotMatch(await page.locator(".drawer .list").textContent(), /v1/);
      assert.equal(await page.locator(".bar .ver").count(), 0);
      assert.deepEqual(errors, []);
    }
  });

  const WORDS = {
    en: ["Comments", "Other versions (12)"], zh: ["评论", "其他版本（12）"], "zh-TW": ["留言", "其他版本（12）"],
    ja: ["コメント", "他のバージョン（12）"], de: ["Kommentare", "Andere Versionen (12)"], ko: ["댓글", "다른 버전(12)"],
  };
  for (const [lang, [comments, words]] of Object.entries(WORDS)) {
    test(`Other versions fits a narrow window (${engine}, ${lang})`, async (t) => {
      const { page, errors } = await open(t, engine, { lang, viewport: { width: 360, height: 640 }, threads: Array.from({ length: 20 }, (_, i) => thread("t" + i, "Comment " + i, [i < 12 ? 1 : 2])) });
      await openList(page, comments);
      assert.equal(await fold(page).textContent(), words);
      // opened in place: the list, longer than its box, keeps its place
      await fold(page).scrollIntoViewIfNeeded();
      const top = () => page.locator(".drawer .list").evaluate((l) => l.scrollTop);
      const was = await top();
      assert.ok(was > 100, `the list scrolls: ${was}`);
      await fold(page).evaluate((b) => b.click());
      assert.equal((await others(page)).length, 12);
      assert.equal(await top(), was);
      assert.deepEqual(await page.evaluate(() => {
        const list = document.querySelector(".drawer .list"), f = document.querySelector(".others").getBoundingClientRect();
        return { sideways: list.scrollWidth > list.clientWidth, oneLine: f.height < 34, inside: f.right <= innerWidth };
      }), { sideways: false, oneLine: true, inside: true });
      assert.deepEqual(errors, []);
    });
  }
}
