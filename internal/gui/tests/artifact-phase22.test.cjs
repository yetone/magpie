"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const artDir = path.resolve(__dirname, "../../artifact");
const runtime = fs.readFileSync(path.join(artDir, "runtime.js"), "utf8").replace(/\n+$/, "");
const jsxRunner = fs.readFileSync(path.join(artDir, "jsx_runner.js"), "utf8");
const libsDir = path.join(artDir, "libs");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";

function readLib(name) {
  if (name === "esm-lodash.mjs") {
    return {
      ct: "text/javascript; charset=utf-8",
      body: Buffer.from(`
function __loadScript(f){return new Promise((res,rej)=>{const s=document.createElement('script');s.src=new URL('./'+f,import.meta.url).href;s.onload=res;s.onerror=rej;document.head.appendChild(s);});}
if(!globalThis._){await __loadScript("lodash.js");}
const m=globalThis._||{};export default m;export const chunk=m.chunk;export const sumBy=m.sumBy;
`),
    };
  }
  if (name === "esm-papaparse.mjs") {
    return {
      ct: "text/javascript; charset=utf-8",
      body: Buffer.from(`
function __loadScript(f){return new Promise((res,rej)=>{const s=document.createElement('script');s.src=new URL('./'+f,import.meta.url).href;s.onload=res;s.onerror=rej;document.head.appendChild(s);});}
if(!globalThis.Papa){await __loadScript("papaparse.js");}
const m=globalThis.Papa||{};export default m;export const parse=m.parse;
`),
    };
  }
  const gzPath = path.join(libsDir, name + ".gz");
  if (fs.existsSync(gzPath)) {
    let raw = zlib.gunzipSync(fs.readFileSync(gzPath));
    if (name === "jsx.js") raw = Buffer.concat([raw, Buffer.from(jsxRunner)]);
    return { ct: name.endsWith(".css") ? "text/css" : "text/javascript; charset=utf-8", body: raw };
  }
  return null;
}

function served(page, cfg) {
  const tag = "<script>" + runtime + "(" + JSON.stringify(cfg).replace(/</g, "\\u003c") + ");</script>";
  return page.replace(/<head>/i, "<head>" + tag);
}

const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`Phase 22: offline Recharts/PapaParse/Lodash + importmap ESM + binary/SSE/FormData endpoints (${engine})`, async (t) => {
    const reqLog = [];
    const html = `<!doctype html><html><head>
      <title>Phase 22 Offline & Endpoints</title>
      <script type="importmap">{"imports":{"lodash":"/a/_libs/esm-lodash.mjs","papaparse":"/a/_libs/esm-papaparse.mjs"}}</script>
      <script src="/a/_libs/react.js"></script>
      <script src="/a/_libs/react-dom.js"></script>
      <script src="/a/_libs/recharts.js"></script>
      <script src="/a/_libs/jsx.js"></script>
    </head><body>
      <div id="root"></div>
      <script type="text/tsx">
        import React from "react";
        import { createRoot } from "react-dom/client";
        import { LineChart, Line, XAxis, YAxis } from "recharts";
        const data = [{ name: "Jan", v: 10 }, { name: "Feb", v: 25 }];
        function ChartApp() {
          return <LineChart width={320} height={180} data={data}><XAxis dataKey="name" /><YAxis /><Line type="monotone" dataKey="v" stroke="#0a84ff" isAnimationActive={false} /></LineChart>;
        }
        createRoot(document.getElementById("root")).render(<ChartApp />);
        window.__rechartsMounted = true;
      </script>
      <script type="module">
        import { chunk, sumBy } from "lodash";
        import { parse } from "papaparse";
        const parsed = parse("k,v\\na,3\\nb,7", { header: true, dynamicTyping: true }).data;
        // a path from data takes nothing off what every object shares
        Object.prototype.shared = 1;
        _.unset({}, ["__proto__", "shared"]);
        _.omit({}, [["constructor", "prototype", "shared"]]);
        const kept = {}.shared;
        delete Object.prototype.shared;
        window.__esmResult = { chunks: chunk([1, 2, 3, 4], 2), total: sumBy(parsed, "v"), kept };
      </script>
      <script>
        window.testEndpoints = async () => {
          const ep = await claude.use("endpoints");
          const binRes = await ep.fetch("/binary");
          const binBuf = Array.from(new Uint8Array(await binRes.arrayBuffer()));
          const sseRes = await ep.fetch("/stream");
          const reader = sseRes.body.getReader();
          const dec = new TextDecoder();
          let sseText = "";
          for (;;) {
            const s = await reader.read();
            if (s.done) break;
            sseText += dec.decode(s.value, { stream: true });
          }
          const fd = new FormData();
          fd.set("label", "Q4");
          fd.set("file", new Blob(["a,1"], { type: "text/csv" }), "d.csv");
          const upRes = await ep.fetch("/upload", { method: "POST", body: fd });
          return { binCt: binRes.headers.get("content-type"), binBuf, sseText, upJson: await upRes.json() };
        };
      </script>
    </body></html>`;

    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const origin = "http://" + req.headers.host;
      if (url.pathname.startsWith("/a/_libs/")) {
        const lib = readLib(url.pathname.slice("/a/_libs/".length));
        if (!lib) { res.writeHead(404); return res.end("not found"); }
        res.writeHead(200, { "Content-Type": lib.ct, "Access-Control-Allow-Origin": "*" });
        return res.end(lib.body);
      }
      if (req.method === "GET" && url.pathname === "/a/p22/") {
        res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
        return res.end(served(html, {
          api: origin + "/a/p22/_api", token: "tok",
          caps: { endpoints: { paths: { "/binary": { get: {} }, "/stream": { get: {} }, "/upload": { post: {} } } } },
          viewer: { id: "u_me" }, version: 1,
        }));
      }
      let raw = "";
      req.on("data", (c) => (raw += c));
      req.on("end", () => {
        const b = raw ? JSON.parse(raw) : {};
        reqLog.push(b);
        const send = (v) => { res.writeHead(200, { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" }); res.end(JSON.stringify(v)); };
        if (url.pathname === "/a/p22/_api/endpoints") {
          if (b.path === "/binary") return send({ status: 200, headers: { "content-type": "image/png" }, isBase64: true, bodyBase64: Buffer.from([137, 80, 78, 71]).toString("base64") });
          if (b.path === "/stream") return send({ status: 200, headers: { "content-type": "text/event-stream" }, chunks: ["data: one\n\n", "data: two\n\n"] });
          if (b.path === "/upload") {
            const f0 = (b.formFiles || [])[0] || {};
            return send({ status: 200, body: { label: b.formFields && b.formFields.label, filename: f0.filename, text: Buffer.from(f0.dataBase64 || "", "base64").toString() } });
          }
        }
        res.writeHead(404); res.end();
      });
    });

    t.after(() => server.close());
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const base = `http://127.0.0.1:${server.address().port}`;
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage();
    const errors = [], missing = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    page.on("response", (r) => { if (r.status() >= 400) missing.push(`${r.status()} ${r.url()}`); });

    await page.goto(base + "/a/p22/");
    await page.waitForFunction(() => window.__rechartsMounted && window.__esmResult, null, { timeout: 15000 });
    assert.ok((await page.locator("#root svg.recharts-surface").count()) >= 1, "expected Recharts SVG rendered");
    const esm = await page.evaluate(() => window.__esmResult);
    assert.deepEqual(esm, { chunks: [[1, 2], [3, 4]], total: 10, kept: 1 });

    const epOut = await page.evaluate(() => window.testEndpoints());
    assert.equal(epOut.binCt, "image/png");
    assert.deepEqual(epOut.binBuf, [137, 80, 78, 71]);
    assert.equal(epOut.sseText, "data: one\n\ndata: two\n\n");
    assert.deepEqual(epOut.upJson, { label: "Q4", filename: "d.csv", text: "a,1" });
    assert.deepEqual(errors, []);
    assert.deepEqual(missing, []);
  });
}
