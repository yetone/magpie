// The artifact viewer's Permissions & storage panel, in every language the
// shell speaks, both engines, at a desktop's width and a phone's: no choice,
// label, size or button breaks into a second line or runs out of its box.
// (The three choices were as wide as each other and together only as wide as
// their words, so "不允许" and "Don't allow" broke in two; the Database row
// had its label, its size and two buttons on one line.)
const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { overSockets } = require("./artifact-streams.cjs");

const artDir = path.resolve(__dirname, "../../artifact");
const shellJS = fs.readFileSync(path.join(artDir, "shell.js"), "utf8");
const shellCSS = fs.readFileSync(path.join(artDir, "shell.css"), "utf8");
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const DEVICES = ["camera", "microphone", "geolocation", "midi", "motion", "screenshare", "speech"];
const LONG = "a-company-wide-issue-tracker-with-a-long-name";

function shellPage(cfg) {
  const nonce = "pl";
  return {
    html: `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style nonce="${nonce}">${shellCSS}</style></head><body><iframe id="page"></iframe><div id="ui"></div><script nonce="${nonce}">${shellJS}(${JSON.stringify(cfg)});</script></body></html>`,
    csp: `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; frame-src 'self'; connect-src 'self'; img-src 'self' data:`,
  };
}

// plain: the page it was reported on, with a database and nothing else
function serve(plain) {
  const stats = plain ? { versionsBytes: 1129000000, dbDocs: 33, dbBytes: 35123, assetFiles: 0, assetBytes: 0 }
    : { versionsBytes: 1129000000, dbDocs: 1033, dbBytes: 35123, assetFiles: 128, assetBytes: 734003200 };
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://127.0.0.1"), origin = "http://" + req.headers.host;
    const json = (d) => { res.writeHead(200, { "Content-Type": "application/json" }); res.end(JSON.stringify(d)); };
    if (req.method === "GET" && url.pathname === "/a/x/") {
      if (req.headers["sec-fetch-dest"] === "document") {
        const { html, csp } = shellPage({ api: "/a/x/_api", token: "s", id: "x", title: "Watch", src: "/a/x/", version: 1, origin, lang: url.searchParams.get("lang"), theme: "light", base: "/a/" });
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": csp });
        return res.end(html);
      }
      // a page that has a desktop app, for the Desktop access row
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      return res.end(`<!doctype html><script>parent.postMessage({ magpie: "artifact-shell", type: "hello", desktop: ${!plain} }, "*");</script>`);
    }
    if (req.method === "GET" && url.pathname === "/a/x/_api/shell") {
      res.writeHead(200, { "Content-Type": "text/event-stream" });
      res.write(": ok\n\n");
      return req.on("close", () => res.end());
    }
    if (req.method === "POST") {
      let raw = "";
      req.on("data", (c) => (raw += c));
      return req.on("end", () => {
        const b = JSON.parse(raw || "{}");
        if (url.pathname === "/a/x/_api/comments") return json({ threads: [], version: 1, versions: [], agent: { can: "no_session" }, me: "me" });
        if (url.pathname === "/a/x/_api/mcp") return json({ manifest: plain ? [] : [{ server: "github", tools: ["list_issues"] }, { server: LONG, tools: ["get"] }], servers: [] });
        if (b.op === "stats") return json({ stats });
        json({});
      });
    }
    res.writeHead(404);
    res.end();
  });
  overSockets(server);
  return new Promise((ok) => server.listen(0, "127.0.0.1", () => ok({ server, base: "http://127.0.0.1:" + server.address().port })));
}

// what is wrong with how the panel's words sit; [] when nothing is
function faults(long) {
  const panel = document.querySelector(".pop.perms"), p = panel.getBoundingClientRect(), bad = [];
  if (p.left < 0 || p.right > innerWidth || p.top < 0 || p.bottom > innerHeight) bad.push("the panel leaves the window");
  for (const e of panel.querySelectorAll("button, .perm > span, .statrow > span:not(.stat-acts)")) {
    const word = e.textContent, r = document.createRange();
    r.selectNodeContents(e);
    const lines = new Set([...r.getClientRects()].map((x) => Math.round(x.top))).size;
    const w = r.getBoundingClientRect(), b = e.getBoundingClientRect();
    if (lines > 1) bad.push(`"${word}" breaks into ${lines} lines`);
    if (b.left < p.left || b.right > p.right) bad.push(`"${word}" leaves the panel`);
    // a server's own name may end in an ellipsis
    if (word !== long && (w.left < b.left - 0.5 || w.right > b.right + 0.5)) bad.push(`"${word}" runs out of its box`);
  }
  return bad;
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const [width, plain] of [[900, true], [900, false], [320, true], [320, false]]) {
    test(`every word of the panel keeps to one line, in its box: ${plain ? "a plain page" : "every row"} at ${width}px (${engine})`, async (t) => {
      const { server, base } = await serve(plain);
      t.after(() => { server.closeAllConnections(); server.close(); });
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const bad = {};
      for (const lang of LANGS) {
        const context = await browser.newContext({ viewport: { width, height: width === 320 ? 568 : 1400 }, deviceScaleFactor: 2, reducedMotion: "reduce" });
        await context.addInitScript((devs) => {
          try {
            for (const d of devs) localStorage.setItem("magpie.artifact.x.dev:" + d, "denied");
            if (devs.length) localStorage.setItem("magpie.artifact.x.call", "denied");
          } catch (e) {}
        }, plain ? [] : DEVICES);
        const page = await context.newPage();
        page.setDefaultTimeout(30000);
        page.setDefaultNavigationTimeout(60000);
        await page.goto(`${base}/a/x/?lang=${lang}`);
        await page.locator(".bar button").last().click();
        // Permissions & storage, over Delete
        await page.locator(".more-menu .mi").nth(-2).click();
        await page.locator(".perms.in .statlist .btn").nth(plain ? 1 : 2).waitFor();
        await page.waitForFunction(() => getComputedStyle(document.querySelector(".pop.perms")).opacity === "1");
        if (process.env.SHOT) await page.locator(".pop.perms").screenshot({ path: path.join(process.env.SHOT, `${engine}-${width}-${plain ? "plain-" : ""}${lang}.png`) });
        // dictation, clipboard, comments and files; then a call, two servers,
        // the desktop and the devices: every row there is
        assert.equal(await page.locator(".perms .perm").count(), plain ? 4 : 8 + DEVICES.length, lang);
        const f = await page.evaluate(faults, LONG);
        // with room, magpie's own rows have the name beside its choices
        if (width === 900) f.push(...await page.evaluate((long) => [...document.querySelectorAll(".perms .perm")]
          .filter((r) => r.firstChild.textContent !== long && r.lastChild.getBoundingClientRect().top >= r.firstChild.getBoundingClientRect().bottom)
          .map((r) => `"${r.firstChild.textContent}" is over its choices`), LONG));
        // more rows than the window is high: Close is scrolled to
        await page.locator(".pop.perms .acts .btn").click();
        await page.waitForFunction(() => !document.querySelector(".pop.perms"));
        if (f.length) bad[lang] = f;
        await context.close();
      }
      assert.deepEqual(bad, {});
    });
  }
}
