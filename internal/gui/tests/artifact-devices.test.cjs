// Run with Node's test runner and Playwright on the module path; see README.md.
// The viewer's side of a page's devices and clipboard: what the page posts
// is not trusted. A device is asked for once however often the page names
// it; the pill shows what the frame holds, whatever the page says it uses;
// a device taken back reloads the page at any address; and an allowed
// clipboard is read when the viewer clicks, not while they are elsewhere.
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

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

const ID = "aaaaaaaaaaaaaaaaaaaaaaaaaa";
// the page reads the clipboard by itself as it opens, and on a click
const PAGE = `<!doctype html><html><head><title>Devices</title></head><body><h2 id="part">Part</h2><button id="read">Read</button><script>
window.said = [];
window.addEventListener("message", (e) => { if (e.source === parent && e.data && e.data.magpie) said.push(e.data); });
window.tell = (m) => parent.postMessage(Object.assign({ magpie: "artifact-shell" }, m), "*");
claude.use("paste").then((p) => {
  const read = (k) => p.read().then((r) => { window[k] = r.text; }, (e) => { window[k] = "error " + e.code; });
  document.getElementById("read").onclick = () => read("clicked");
  read("opened").then(() => console.log("opened " + window.opened));
});
</script></body></html>`;

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
const ASK = ".pop.save.in";

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  // open serves the page and opens its viewer at hash, with the grants
  // the viewer gave before
  const open = async (t, grants, hash = "", bare = false) => {
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://x"), origin = "http://" + req.headers.host;
      if (req.method === "GET" && url.pathname === `/a/${ID}/`) {
        if (req.headers["sec-fetch-dest"] === "document") {
          const { html, nonce } = shellPage({ api: `/a/${ID}/_api`, token: "stok", id: ID, title: "Devices", src: `/a/${ID}/`, version: 1, origin, lang: "en" });
          res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": shellCSP(nonce), "Cache-Control": "no-store" });
          return res.end(html);
        }
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP, "Access-Control-Allow-Origin": "*" });
        if (bare) return res.end("<!doctype html><title>Devices</title><p>Nothing said");
        return res.end(served(PAGE, { id: ID, api: `/a/${ID}/_api`, token: "ptok", viewer: { id: "u_me" }, version: 1, home: `/a/${ID}/`, origin, contract: "0.2.110", caps: { camera: {}, microphone: {}, geolocation: {}, paste: {} } }));
      }
      if (req.method === "GET" && url.pathname === `/a/${ID}/_api/shell`) {
        res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
        return res.write("retry: 2000\n\n");
      }
      if (req.method === "POST" && url.pathname === `/a/${ID}/_api/comments`) {
        req.resume();
        return req.on("end", () => {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ threads: [], version: 1, agent: { can: "no_session" }, me: "u_me" }));
        });
      }
      res.writeHead(404); res.end();
    });
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const browser = await launch(engine);
    t.after(async () => { await browser.close(); server.closeAllConnections(); server.close(); });
    const page = await browser.newPage({ viewport: { width: 1100, height: 800 } });
    page.setDefaultTimeout(30000);
    page.setDefaultNavigationTimeout(60000);
    await page.addInitScript(({ id, grants }) => {
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { readText: async () => "copied", writeText: async () => {} } });
      try {
        if (sessionStorage.getItem("set")) return;
        sessionStorage.setItem("set", "1");
        for (const k of Object.keys(grants)) localStorage.setItem("magpie.artifact." + id + "." + k, grants[k]);
      } catch (e) {} // the sandboxed page has no storage
    }, { id: ID, grants });
    // Playwright looks into a page with a click's rights, which the viewer
    // didn't give: nothing is looked at until the page has read by itself
    const read = bare ? null : page.waitForEvent("console", (m) => m.text().startsWith("opened "));
    await page.goto(`http://127.0.0.1:${server.address().port}/a/${ID}/${hash}`);
    const opened = read && (await read).text().slice("opened ".length);
    const frame = await (await page.waitForSelector("#page")).contentFrame();
    if (!bare) await frame.waitForFunction(() => window.said && said.some((m) => m.type === "hi"));
    return { page, frame, opened };
  };
  const answered = (frame, req) => frame.waitForFunction((n) => said.some((m) => m.type === "grants" && m.req === n), req);

  test(`a device is asked for once, however often the page names it (${engine})`, async (t) => {
    const { page, frame } = await open(t, { paste: "denied" });
    await frame.evaluate(() => tell({ type: "dev-ask", req: 7, devices: ["camera", "camera", "microphone"] }));
    await page.waitForSelector(ASK + " .btn:not(.primary):not([disabled])");
    assert.match(await page.textContent(ASK + " .ask"), /Camera/);
    await page.click(ASK + " .btn:not(.primary)");
    await page.waitForFunction((s) => { const q = document.querySelector(s + " .ask"); return q && !document.querySelector(s + " .btn[disabled]"); }, ASK);
    assert.match(await page.textContent(ASK + " .ask"), /Microphone/, "the camera the viewer refused is asked for again");
    await page.click(ASK + " .btn:not(.primary)");
    await answered(frame, 7);
    assert.equal(await page.evaluate((id) => localStorage.getItem("magpie.artifact." + id + ".dev:camera"), ID), "denied");
  });

  test(`a question closed without an answer ends the page's list (${engine})`, async (t) => {
    const { page, frame } = await open(t, { paste: "denied" });
    await frame.evaluate(() => tell({ type: "dev-ask", req: 8, devices: ["camera", "microphone", "geolocation"] }));
    await page.waitForSelector(ASK + " .ask");
    await frame.evaluate(() => tell({ type: "escape" }));
    // the page is answered at once, with nothing else asked
    await Promise.race([
      answered(frame, 8),
      page.waitForFunction((s) => /Microphone/.test((document.querySelector(s + " .ask") || {}).textContent || ""), ASK).then(() => { throw new Error("the next device is asked for right after the viewer closed a question"); }),
    ]);
  });

  test(`the pill shows a device the page doesn't own up to (${engine})`, async (t) => {
    const { page, frame } = await open(t, { "dev:camera": "granted", paste: "denied" });
    assert.match(await page.getAttribute("#page", "allow"), /camera/, "the frame holds the camera");
    await frame.evaluate(() => { said.length = 0; tell({ type: "hello", devices: [] }); });
    await frame.waitForFunction(() => said.some((m) => m.type === "hi"));
    assert.equal(await page.locator(".hw-pill").count(), 1, "a page that leaves its camera out hides that it has it");
    assert.match(await page.textContent(".hw-pill"), /Camera/);
  });

  test(`the pill is there for a page that says nothing (${engine})`, async (t) => {
    const { page } = await open(t, { "dev:camera": "granted" }, "", true);
    assert.match(await page.textContent(".hw-pill"), /Camera/);
  });

  for (const hash of ["", "#part"]) {
    test(`a device taken back is gone from the page at once, at ${hash || "its plain address"} (${engine})`, async (t) => {
      const { page, frame } = await open(t, { "dev:camera": "granted", paste: "denied" }, hash);
      await frame.evaluate(() => { window.old = true; });
      await page.click(".hw-pill");
      const row = page.locator(".perms .perm", { hasText: "Camera" });
      await row.getByText("Don't allow").click();
      await page.waitForFunction(() => !document.querySelector(".hw-pill"));
      assert.doesNotMatch(await page.getAttribute("#page", "allow"), /camera/);
      // the frame keeps what it was opened with until it is opened again
      const end = Date.now() + 15000;
      for (;;) {
        const now = await (await page.$("#page")).contentFrame();
        const old = !now || await now.evaluate(() => window.old === true).catch(() => true);
        if (!old) break;
        assert.ok(Date.now() < end, "the page still runs with the camera it was opened with");
        await page.waitForTimeout(50);
      }
    });
  }

  test(`an allowed clipboard is read on the viewer's click, not by itself (${engine})`, async (t) => {
    const { page, frame, opened } = await open(t, { paste: "granted" });
    assert.equal(opened, "error not_granted", "a page read the clipboard with no click");
    await page.frameLocator("#page").locator("#read").click();
    await frame.waitForFunction(() => window.clicked !== undefined);
    assert.equal(await frame.evaluate(() => window.clicked), "copied");
  });
}
