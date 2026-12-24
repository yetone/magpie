// Run with Node's test runner and Playwright on the module path; see README.md.
// The viewer shell's bottom-toolbar version switcher (internal/artifact/shell.js):
// hidden when an artifact has a single unpinned version; shown as v<n> beside
// Comments when multiple versions exist or when opened pinned. Switching goes
// to <base><id>@<n>/ for older versions and <base><id>/ (unpinned) for the
// newest, works behind a signed-in magpie web prefix, updates on SSE publish,
// handles keyboard/outside/blur dismissal, stays inside 360x640, and speaks
// all six languages in both Chromium and WebKit.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const dir = path.resolve(__dirname, "../../artifact");
const shellJS = fs.readFileSync(path.join(dir, "shell.js"), "utf8").replace(/\n+$/, "");
const shellCSS = fs.readFileSync(path.join(dir, "shell.css"), "utf8");
const PAGE_CSP = "sandbox allow-scripts";
const shellCSPSource = /func ShellCSP\(nonce string\) string \{\n\treturn (".*")\n\}/.exec(fs.readFileSync(path.join(dir, "shell.go"), "utf8"));
assert.ok(shellCSPSource, "ShellCSP in shell.go");
function shellCSP(nonce) {
  return shellCSPSource[1].split(/" \+ nonce \+ "/).map((s) => s.replace(/^"|"$/g, "")).join(nonce);
}
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&#34;");
function shellPage(cfg) {
  const nonce = crypto.randomBytes(18).toString("base64url");
  const json = JSON.stringify(cfg).replace(/</g, "\\u003c").replace(/>/g, "\\u003e").replace(/&/g, "\\u0026");
  const html = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><meta name="referrer" content="no-referrer"><title>${esc(cfg.title)}</title><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page" title="${esc(cfg.title)}"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${json});</script></body></html>`;
  return { html, nonce };
}

async function fakeSite(t, { base = "/a/", lang = "en", versions = [] } = {}) {
  let list = versions.slice();
  let listCalls = 0, docLoads = 0, frameLoads = 0;
  const streams = new Set(), creates = [];
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://x");
    if (!url.pathname.startsWith(base)) { res.writeHead(404); return res.end(); }
    const rest = url.pathname.slice(base.length);
    const m = /^x(?:@(\d+))?\/(.*)$/.exec(rest);
    if (!m) { res.writeHead(404); return res.end(); }
    const pin = m[1] ? Number(m[1]) : 0;
    const sub = m[2];
    const ref = pin ? `x@${pin}` : "x";
    const latest = list[0]?.n || 1;
    const shown = pin || latest;
    if (sub === "") {
      if (req.headers["sec-fetch-dest"] === "document") {
        docLoads++;
        const origin = "http://" + req.headers.host;
        const { html, nonce } = shellPage({
          api: `${base}${ref}/_api`, token: "stok", id: "x", title: "Deck",
          src: `${base}${ref}/`, version: shown, pinned: pin > 0, origin, lang, base,
        });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
        return res.end(html);
      }
      frameLoads++;
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
      return res.end(`<!doctype html><html><body><h1 id="v">Version body ${shown}</h1></body></html>`);
    }
    if (sub === "_api/shell") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write("retry: 2000\n\n");
      streams.add(res);
      req.on("close", () => streams.delete(res));
      return;
    }
    if (sub === "_api/comments" && req.method === "POST") {
      let body = "";
      req.on("data", (c) => (body += c));
      req.on("end", () => {
        const c = JSON.parse(body);
        if (c.t !== "stok") { res.writeHead(403); return res.end("{}"); }
        if (c.op === "list") {
          listCalls++;
          res.writeHead(200, { "Content-Type": "application/json" });
          return res.end(JSON.stringify({ threads: [], version: latest, versions: list, agent: { can: "no_session" }, me: "u_1" }));
        }
        if (c.op === "create") creates.push(c);
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end("{}");
      });
      return;
    }
    res.writeHead(404);
    res.end();
  });
  overSockets(server);
  await new Promise((r) => server.listen(0, "127.0.0.1", r));
  t.after(() => { for (const s of streams) s.end(); server.close(); });
  const { port } = server.address();
  return {
    origin: `http://127.0.0.1:${port}`,
    creates,
    get counts() { return { listCalls, docLoads, frameLoads }; },
    publish(v) {
      list = [v, ...list];
      for (const s of streams) s.write(`data: ${JSON.stringify({ version: v.n })}\n\n`);
    },
    waitStream() {
      return new Promise((resolve) => {
        const tick = () => (streams.size > 0 ? resolve() : setTimeout(tick, 15));
        tick();
      });
    },
  };
}

async function openPage(t, engine, opts) {
  const site = await fakeSite(t, opts);
  const browser = await ({ chromium, webkit })[engine].launch();
  t.after(() => browser.close());
  const ctx = await browser.newContext({ viewport: { width: 360, height: 640 } });
  const page = await ctx.newPage();
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  await page.goto(site.origin + (opts.path || `${opts.base || "/a/"}x/`), { waitUntil: "domcontentloaded" });
  await page.waitForSelector(".bar");
  await site.waitStream();
  return { site, page, errors };
}

const now = new Date().toISOString();
const TWO = [
  { n: 2, at: now, label: "Polish", agent: "page" },
  { n: 1, at: now, label: "Draft", agent: "claude", agentName: "Claude Code" },
];

for (const engine of ["chromium", "webkit"]) {
  test(`hidden with one version, switches between versions and back to latest (${engine})`, async (t) => {
    const { site, page, errors } = await openPage(t, engine, { versions: [TWO[1]] });
    assert.equal(await page.locator(".bar button.ver").count(), 0);
    assert.equal(await page.locator(".bar button").count(), 3); // comment mode, comments list, More menu

    // SSE publish reveals v2 in toolbar after reload
    const beforeFrame = site.counts.frameLoads;
    site.publish(TWO[0]);
    const verBtn = page.getByRole("button", { name: "Versions", exact: true });
    await verBtn.waitFor();
    assert.equal(await verBtn.textContent(), "v2");
    assert.equal(await page.locator(".bar button").nth(2).textContent(), "v2");
    await page.frameLocator("#page").locator("#v").filter({ hasText: "Version body 2" }).waitFor();
    assert.ok(site.counts.frameLoads > beforeFrame);

    // Fits inside 360x640 viewport
    const bb = await page.locator(".bar").boundingBox();
    assert.ok(bb.x >= 0 && bb.x + bb.width <= 360, `bar fits: ${JSON.stringify(bb)}`);

    // Open menu: newest first, metadata & Latest tag, keyboard nav & Escape
    await verBtn.click();
    const menu = page.locator(".menu.ver-menu");
    await menu.waitFor();
    const mb = await menu.boundingBox();
    assert.ok(mb.x >= 0 && mb.x + mb.width <= 360 && mb.y >= 0 && mb.y + mb.height <= bb.y, `menu above bar inside viewport: ${JSON.stringify({ mb, bb })}`);
    const items = menu.locator('[role="menuitemradio"]');
    assert.equal(await items.count(), 2);
    assert.equal(await items.nth(0).getAttribute("aria-checked"), "true");
    assert.match(await items.nth(0).textContent(), /Version 2 · Polish.*Latest.*Saved from the page/);
    assert.equal(await items.nth(1).getAttribute("aria-checked"), "false");
    assert.match(await items.nth(1).textContent(), /Version 1 · Draft.*Claude Code/);

    await page.keyboard.press("ArrowDown");
    assert.equal(await items.nth(1).evaluate((e) => e === document.activeElement), true);
    await page.keyboard.press("Home");
    assert.equal(await items.nth(0).evaluate((e) => e === document.activeElement), true);
    await page.keyboard.press("Escape");
    await menu.waitFor({ state: "detached" });
    assert.equal(await verBtn.evaluate((e) => e === document.activeElement), true);

    // Outside click closes menu
    await verBtn.click();
    await menu.waitFor();
    await page.mouse.click(20, 20);
    await menu.waitFor({ state: "detached" });

    // Switch to v1 (pinned)
    await verBtn.click();
    await menu.waitFor();
    await Promise.all([
      page.waitForURL(site.origin + "/a/x@1/", { waitUntil: "domcontentloaded" }),
      items.nth(1).click(),
    ]);
    await page.waitForSelector(".bar button.ver");
    assert.equal(await page.locator(".bar button.ver").textContent(), "v1");
    assert.equal(await page.frameLocator("#page").locator("#v").textContent(), "Version body 1");

    // Clicking active v1 does not reload
    const docsBefore = site.counts.docLoads;
    await page.locator(".bar button.ver").click();
    await page.locator('.menu.ver-menu [role="menuitemradio"]').nth(1).click();
    await page.locator(".menu.ver-menu").waitFor({ state: "detached" });
    assert.equal(site.counts.docLoads, docsBefore);

    // SSE v3 on pinned v1 keeps v1 displayed and adds v3 as Latest
    await site.waitStream();
    site.publish({ n: 3, at: now, label: "Hotfix", agent: "codex", agentName: "Codex" });
    await page.locator(".bar button.ver").click();
    await page.waitForFunction(() => document.querySelectorAll('.menu.ver-menu [role="menuitemradio"]').length === 3);
    assert.equal(await page.locator(".bar button.ver").textContent(), "v1");
    assert.match(await page.locator('.menu.ver-menu [role="menuitemradio"]').nth(0).textContent(), /Version 3 · Hotfix.*Latest.*Codex/);

    // Switch back to Latest -> unpinned /a/x/
    await Promise.all([
      page.waitForURL(site.origin + "/a/x/", { waitUntil: "domcontentloaded" }),
      page.locator('.menu.ver-menu [role="menuitemradio"]').nth(0).click(),
    ]);
    await page.waitForSelector(".bar button.ver");
    assert.equal(await page.locator(".bar button.ver").textContent(), "v3");
    assert.deepEqual(errors, []);
  });

  test(`pinned latest unpins to /a/x/ and signed-in web prefix is preserved (${engine})`, async (t) => {
    const base = "/magpie/_magpie/a/tok123/";
    const { site, page, errors } = await openPage(t, engine, { base, path: `${base}x@2/`, versions: TWO });
    const verBtn = page.locator(".bar button.ver");
    await verBtn.waitFor();
    await verBtn.click();
    await Promise.all([
      page.waitForURL(site.origin + `${base}x/`, { waitUntil: "domcontentloaded" }),
      page.locator('.menu.ver-menu [role="menuitemradio"]').nth(0).click(),
    ]);
    await page.locator(".bar button.ver").waitFor();
    await page.locator(".bar button.ver").click();
    await Promise.all([
      page.waitForURL(site.origin + `${base}x@1/`, { waitUntil: "domcontentloaded" }),
      page.locator('.menu.ver-menu [role="menuitemradio"]').nth(1).click(),
    ]);
    assert.deepEqual(errors, []);
  });

  // #10729: a comment on a pinned version was recorded against the newest
  test(`a comment is recorded on the version shown (${engine})`, async (t) => {
    const comment = async (site, page, text) => {
      const n = site.creates.length;
      await page.getByRole("button", { name: "Comments", exact: true }).click();
      await page.locator(".drawer .compose textarea").fill(text);
      await page.locator(".drawer .compose").getByRole("button", { name: "Comment", exact: true }).click();
      while (site.creates.length === n) await new Promise((r) => setTimeout(r, 15));
      // the list covers the bar at this width
      await page.locator(".drawer").getByRole("button", { name: "Close", exact: true }).click();
      await page.locator(".drawer").waitFor({ state: "detached" });
      const made = site.creates.at(-1);
      assert.equal(made.text, text);
      return made.version;
    };
    const three = { n: 3, at: now, label: "Hotfix", agent: "codex", agentName: "Codex" };
    const menuHas = async (page, n) => {
      await page.locator(".bar button.ver").click();
      await page.waitForFunction((n) => document.querySelectorAll('.menu.ver-menu [role="menuitemradio"]').length === n, n);
      await page.keyboard.press("Escape");
    };

    const old = await openPage(t, engine, { path: "/a/x@1/", versions: TWO });
    await menuHas(old.page, 2);
    assert.equal(await comment(old.site, old.page, "on the first"), 1, "pinned to version 1, with 2 out");
    old.site.publish(three);
    await menuHas(old.page, 3);
    assert.equal(await comment(old.site, old.page, "still on the first"), 1, "and with 3 out since");

    const top = await openPage(t, engine, { versions: TWO });
    await menuHas(top.page, 2);
    assert.equal(await comment(top.site, top.page, "on the newest"), 2);
    top.site.publish(three);
    await menuHas(top.page, 3);
    assert.equal(await comment(top.site, top.page, "on the one it moved to"), 3, "the page went on to version 3");
    assert.deepEqual([...old.errors, ...top.errors], []);
  });

  const LOCALES = {
    zh: ["版本", "版本 2", "最新", "由页面保存"],
    "zh-TW": ["版本", "版本 2", "最新", "由頁面儲存"],
    ja: ["バージョン", "バージョン 2", "最新", "ページから保存"],
    de: ["Versionen", "Version 2", "Aktuell", "Von der Seite gespeichert"],
    ko: ["버전", "버전 2", "최신", "페이지에서 저장함"],
  };
  for (const [lang, [btn, v2, latest, saved]] of Object.entries(LOCALES)) {
    test(`localized in ${lang} (${engine})`, async (t) => {
      const { page, errors } = await openPage(t, engine, { lang, versions: TWO });
      const b = page.getByRole("button", { name: btn, exact: true });
      await b.waitFor();
      await b.click();
      const first = await page.locator('.menu.ver-menu [role="menuitemradio"]').nth(0).textContent();
      assert.ok(first.includes(v2) && first.includes(latest) && first.includes(saved), `${lang}: ${first}`);
      assert.deepEqual(errors, []);
    });
  }
}
