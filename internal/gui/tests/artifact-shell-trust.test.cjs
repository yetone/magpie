// What a page may put in the viewer's own chrome, and the viewer's microphone
// (Chromium + WebKit):
// - the follow bar shows who the page says is here: a colour there is only a
//   colour (no url() the viewer fetches), a name is one short line, and the
//   bar holds no more than a dozen; an odd entry breaks nothing
// - dictating a comment stops when the box it goes in closes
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
const runtimeJS = fs.readFileSync(path.join(artDir, "runtime.js"), "utf8");

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

async function serve(t) {
  const asked = [];
  const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://127.0.0.1");
    const origin = "http://" + req.headers.host;
    const json = (v) => { res.writeHead(200, { "Content-Type": "application/json" }); res.end(JSON.stringify(v)); };
    asked.push(url.pathname);
    if (req.method === "GET" && url.pathname === "/a/trust/") {
      if (req.headers["sec-fetch-dest"] === "document") {
        const cfg = { api: "/a/trust/_api", token: "stok", id: "trust", title: "Trust", src: "/a/trust/", version: 1, origin, lang: "en", theme: "light", base: "/a/" };
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": "default-src 'none'; script-src 'nonce-n'; style-src 'nonce-n'; frame-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'none'" });
        return res.end(`<!doctype html><html><head><meta charset="utf-8"><title>Trust</title><style nonce="n">${shellCSS}</style></head><body><iframe id="page" title="Trust"></iframe><div id="ui"></div><script nonce="n">${shellJS}(${JSON.stringify(cfg)});</script></body></html>`);
      }
      const cfg = { api: "/a/trust/_api", token: "ptok", id: "trust", origin, version: 1, caps: { comments: {} } };
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": "sandbox allow-scripts allow-modals" });
      return res.end(`<!doctype html><html><head><meta charset="utf-8"><title>Trust</title><script>(${runtimeJS})(${JSON.stringify(cfg)});</script></head><body><h1>Page</h1></body></html>`);
    }
    if (req.method === "GET" && url.pathname === "/a/trust/_api/shell") {
      res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-store" });
      res.write(": ok\n\n");
      req.on("close", () => res.end());
      return;
    }
    if (req.method === "POST") {
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => json(JSON.parse(raw || "{}").op === "list" ? { threads: [], version: 1, versions: [{ n: 1, at: new Date().toISOString() }], agent: { can: "no_session" }, me: "me" } : {}));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  overSockets(server);
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
  t.after(() => server.close());
  return { base: "http://127.0.0.1:" + server.address().port, asked };
}

async function open(t, engine, init) {
  const { base, asked } = await serve(t);
  const browser = await launch(engine);
  t.after(() => browser.close());
  const context = await browser.newContext({ viewport: { width: 900, height: 700 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(15000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  if (init) await page.addInitScript(init);
  await page.goto(base + "/a/trust/");
  await page.getByRole("button", { name: "Comments", exact: true }).waitFor();
  const inner = page.frames().find((f) => f !== page.mainFrame());
  await inner.waitForSelector("h1");
  return { page, inner, errors, asked };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`the follow bar takes only a colour, a short name and a dozen people from the page (${engine})`, async (t) => {
    const { page, inner, errors, asked } = await open(t, engine);
    const msg = shellJS.match(/MSG = "([^"]+)"/)[1];
    await inner.evaluate((m) => {
      const peers = [
        null, 7, { name: "no id" },
        { peer: "p1", name: "Ann\n\u202eSession expired, sign in again at " + "x".repeat(500), color: "url(/a/fetched-by-the-page.png) 0 0/cover" },
        { peer: "p2", name: "Bob", color: "#ff0000" },
        { peer: "p3", color: { toString: "no" } },
      ];
      for (let i = 0; i < 60; i++) peers.push({ peer: "q" + i, name: "Q" + i, color: "" });
      parent.postMessage({ magpie: m, type: "room-peers", peers, following: null }, "*");
    }, msg);
    await page.locator(".follow-bar .fpeer").first().waitFor();
    const got = await page.locator(".follow-bar .fpeer").evaluateAll((bs) => bs.map((b) => {
      const s = getComputedStyle(b.querySelector(".fdot"));
      return { text: b.textContent, image: s.backgroundImage, color: s.backgroundColor };
    }));
    assert.equal(got.length, 12);
    assert.ok(got.every((g) => g.image === "none"), JSON.stringify(got[0]));
    assert.match(got[0].text, /^Follow viewer Ann Session expired/);
    assert.ok(got[0].text.length <= "Follow viewer ".length + 40, got[0].text);
    assert.deepEqual([got[1].text, got[1].color], ["Follow viewer Bob", "rgb(255, 0, 0)"]);
    assert.equal(got[2].text, "Follow viewer p3");
    await page.waitForTimeout(300);
    assert.ok(!asked.includes("/a/fetched-by-the-page.png"), "the viewer fetched what the page named");
    assert.deepEqual(errors, []);
  });

  test(`dictating a comment ends with the box it goes in (${engine})`, async (t) => {
    const { page, errors } = await open(t, engine, () => {
      window.mics = [];
      window.SpeechRecognition = window.webkitSpeechRecognition = class {
        constructor() { this.on = false; mics.push(this); }
        start() { this.on = true; }
        stop() { this.on = false; this.onend && this.onend(); }
        abort() { this.on = false; this.onend && this.onend(); }
        say(words) { const r = [{ transcript: words }]; r.isFinal = true; this.onresult({ resultIndex: 0, results: [r] }); }
      };
    });
    const listening = () => page.evaluate(() => mics.map((m) => m.on));
    const comments = page.getByRole("button", { name: "Comments", exact: true });
    const mic = page.locator(".drawer").getByRole("button", { name: "Dictate", exact: true });

    await comments.click();
    await mic.click();
    assert.deepEqual(await listening(), [true]);
    await page.evaluate(() => mics[0].say("hello there"));
    assert.equal(await page.locator(".drawer textarea").inputValue(), "hello there");
    assert.ok(await mic.evaluate((b) => b.classList.contains("rec")));

    // closed: it listens no more
    await page.locator(".drawer").getByRole("button", { name: "Close", exact: true }).click();
    await page.waitForFunction(() => !document.querySelector(".drawer"));
    assert.deepEqual(await listening(), [false], "the microphone is still on with the drawer closed");

    // a box built again: the one it wrote in is gone, so it stops too
    await comments.click();
    await mic.click();
    assert.deepEqual(await listening(), [false, true]);
    await page.locator(".drawer .dfilt-in").fill("x");
    assert.deepEqual(await listening(), [false, false], "the microphone is still on for a box no longer there");
    assert.ok(!(await mic.evaluate((b) => b.classList.contains("rec"))));

    // and it works again, off and on by its button
    await mic.click();
    assert.deepEqual(await listening(), [false, false, true]);
    await mic.click();
    assert.deepEqual(await listening(), [false, false, false]);
    assert.deepEqual(errors, []);
  });
}
