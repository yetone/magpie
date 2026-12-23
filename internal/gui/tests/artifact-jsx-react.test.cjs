"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const http = require("node:http");
const fs = require("node:fs");
const path = require("node:path");
const zlib = require("node:zlib");
const { chromium, webkit } = require("playwright");

const LIBS_DIR = path.resolve(__dirname, "../../artifact/libs");
const JSX_RUNNER = fs.readFileSync(path.resolve(__dirname, "../../artifact/jsx_runner.js"));

function readLib(name) {
  const rawPath = path.join(LIBS_DIR, name);
  if (fs.existsSync(rawPath)) return fs.readFileSync(rawPath);
  const gzPath = path.join(LIBS_DIR, name + ".gz");
  if (!fs.existsSync(gzPath)) return null;
  let buf = zlib.gunzipSync(fs.readFileSync(gzPath));
  if (name === "jsx.js") buf = Buffer.concat([buf, JSX_RUNNER]);
  return buf;
}

function startOfflineLibServer(htmlPage) {
  const srv = http.createServer((req, res) => {
    const url = new URL(req.url, "http://127.0.0.1");
    if (url.pathname === "/") {
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
      return res.end(htmlPage);
    }
    if (url.pathname.startsWith("/a/_libs/")) {
      const name = url.pathname.slice("/a/_libs/".length);
      const data = readLib(name);
      if (!data) {
        res.writeHead(404);
        return res.end("missing " + name);
      }
      const ct = name.endsWith(".css") ? "text/css; charset=utf-8"
        : name.endsWith(".woff2") ? "font/woff2"
        : "text/javascript; charset=utf-8";
      res.writeHead(200, { "Content-Type": ct });
      return res.end(data);
    }
    res.writeHead(404);
    res.end("not found");
  });
  return new Promise((resolve) => {
    srv.listen(0, "127.0.0.1", () => {
      const { port } = srv.address();
      resolve({ srv, url: `http://127.0.0.1:${port}/` });
    });
  });
}

const DEMO_HTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Offline React TSX + Tailwind + Ecosystem</title>
  <link rel="stylesheet" href="/a/_libs/fonts.css">
  <link rel="stylesheet" href="/a/_libs/katex.css">
  <script src="/a/_libs/tailwind.js"></script>
  <script src="/a/_libs/react.js"></script>
  <script src="/a/_libs/react-dom.js"></script>
  <script src="/a/_libs/lucide.js"></script>
  <script src="/a/_libs/d3.js"></script>
  <script src="/a/_libs/three.js"></script>
  <script src="/a/_libs/katex.js"></script>
  <script src="/a/_libs/jsx.js"></script>
</head>
<body>
  <div id="root"></div>
  <script type="text/tsx">
    import React, { useState, useEffect, useRef } from "react";
    import { Sparkles } from "lucide-react";
    import * as d3 from "d3";
    import * as THREE from "three";
    import katex from "katex";

    interface CardProps { label: string; }

    function App({ label }: CardProps) {
      const [count, setCount] = useState<number>(0);
      const mathRef = useRef<HTMLDivElement | null>(null);
      const scaled = d3.scaleLinear().domain([0, 10]).range([0, 100])(count);
      const vecLen = new THREE.Vector3(3, 4, 0).length();

      useEffect(() => {
        if (mathRef.current) {
          katex.render("E = mc^2", mathRef.current, { throwOnError: true });
        }
      }, []);

      return (
        <main id="app" className="p-6 bg-slate-900 text-white rounded-xl">
          <h1 className="text-xl font-bold flex items-center gap-2">
            <Sparkles size={20} className="text-emerald-400" />
            <span>{label}</span>
          </h1>
          <button id="inc" className="mt-4 px-4 py-2 bg-emerald-500 rounded" onClick={() => setCount((c) => c + 1)}>
            Count: {count} / D3: {scaled} / 3D: {vecLen}
          </button>
          <div id="math" ref={mathRef} className="mt-4" />
        </main>
      );
    }

    const root = ReactDOM.createRoot(document.getElementById("root")!);
    root.render(<App label="Magpie Offline React" />);
  </script>
</body>
</html>`;

for (const [name, browserType] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`Offline React 18 + TSX + Tailwind + Lucide + D3 + Three + KaTeX (${name})`, async () => {
    const { srv, url } = await startOfflineLibServer(DEMO_HTML);
    const browser = await browserType.launch();
    try {
      const page = await browser.newPage();
      const errors = [];
      const failed = [];
      page.on("pageerror", (e) => errors.push(String(e)));
      page.on("response", (r) => { if (r.status() >= 400) failed.push(`${r.status()} ${r.url()}`); });

      await page.goto(url, { waitUntil: "networkidle" });
      await page.locator("#inc").waitFor({ state: "visible" });

      assert.match(await page.locator("#inc").textContent(), /Count: 0 \/ D3: 0 \/ 3D: 5/);
      await page.locator("#inc").click();
      assert.match(await page.locator("#inc").textContent(), /Count: 1 \/ D3: 10 \/ 3D: 5/);

      // Verify LucideReact rendered a real SVG icon with paths
      const svgPaths = await page.locator("#app svg path, #app svg line, #app svg circle").count();
      assert.ok(svgPaths >= 1, "expected Lucide SVG primitives rendered");

      // Verify KaTeX rendered real math markup with zero 404 font requests
      assert.ok((await page.locator("#math .katex").count()) >= 1, "expected KaTeX output");

      // Verify Twind (Tailwind CSS) actually styled bg-slate-900 & p-6!
      const styles = await page.locator("#app").evaluate((el) => {
        const cs = getComputedStyle(el);
        return { bg: cs.backgroundColor, pad: cs.paddingTop };
      });
      assert.equal(styles.pad, "24px", "Tailwind p-6 must apply 24px padding");
      assert.notEqual(styles.bg, "rgba(0, 0, 0, 0)", "Tailwind bg-slate-900 must apply background color");

      assert.deepEqual(failed, [], "zero 404/500 network responses offline");
      assert.deepEqual(errors, [], "zero uncaught page errors");
    } finally {
      await browser.close();
      srv.close();
    }
  });
}
