// pele.js (Pele) draws Mermaid's diagram text for an artifact page, with no
// network: by a script tag, by an import through the import map, and by an
// import in a TSX page. It sits beside mermaid.js, which draws as before.
// A diagram's text is often another viewer's or a model's: what pele draws
// from it runs nothing, by render or by mount.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const http = require("node:http");
const path = require("node:path");
const zlib = require("node:zlib");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const artDir = path.resolve(__dirname, "../../artifact");
const PAGE_CSP = "sandbox allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";
const libsGo = fs.readFileSync(path.join(artDir, "libs.go"), "utf8");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const launch = (engine) => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

// esm-pele.mjs as readVirtualESMLib in libs.go writes it
function shim() {
  const spec = libsGo.match(/\{esmFile: "esm-pele\.mjs", umdFile: "([^"]+)", global: "([^"]+)", exports: \[\]string\{([^}]*)\}\}/);
  assert.ok(spec, "libs.go has esm-pele.mjs");
  const [, file, glob, names] = spec;
  return `function __loadScript(f){return new Promise((res,rej)=>{const s=document.createElement('script');s.src=new URL('./'+f,import.meta.url).href;s.onload=res;s.onerror=rej;document.head.appendChild(s);});}
if(!globalThis.${glob}){await __loadScript("${file}");}
const __mod=globalThis.${glob}||{};export default __mod;
` + [...names.matchAll(/"(\w+)"/g)].map(([, n]) => `export const ${n}=__mod.${n};`).join("\n");
}
function readLib(name) {
  if (name === "esm-pele.mjs") return Buffer.from(shim());
  const file = path.join(artDir, "libs", name + ".gz");
  if (!fs.existsSync(file)) return null;
  const raw = zlib.gunzipSync(fs.readFileSync(file));
  return name === "jsx.js" ? Buffer.concat([raw, fs.readFileSync(path.join(artDir, "jsx_runner.js"))]) : raw;
}

const FLOW = "flowchart LR\\n  A[Start] --> B{Ok?}\\n  B -->|yes| C[Done]";
const SEQ = "sequenceDiagram\\n  Alice->>Bob: Hi\\n  Bob-->>Alice: Hello";
const pages = {
  tag: `<script src="/a/_libs/pele.js"></script></head><body><div id="a"></div><div id="b"></div><script src="/a/_libs/jsx.js"></script>
    <script>
      document.getElementById("a").innerHTML = pele.render("${FLOW}").svg;
      window.mounted = pele.mount(document.getElementById("b"), "${SEQ}");
      window.ready = true;
    </script>`,
  import: `<script type="importmap">{"imports":{"pele":"/a/_libs/esm-pele.mjs"}}</script></head><body><div id="a"></div><div id="b"></div>
    <script type="module">
      import whole, { render, mount, PeleError } from "pele";
      import * as all from "pele";
      document.getElementById("a").innerHTML = render("${FLOW}").svg;
      mount(document.getElementById("b"), "${SEQ}");
      let refused = false;
      try { render("not a diagram"); } catch (e) { refused = e instanceof PeleError; }
      window.same = refused && whole.render === render && all.mount === mount && (await import("pele")).default === whole;
      window.ready = true;
    </script>`,
  tsx: `<script src="/a/_libs/react.js"></script><script src="/a/_libs/react-dom.js"></script><script src="/a/_libs/pele.js"></script><script src="/a/_libs/jsx.js"></script></head><body><div id="root"></div>
    <script type="text/tsx">
      import React, { useEffect, useRef } from "react";
      import { createRoot } from "react-dom/client";
      import * as pele from "pele";
      import { render } from "pele";
      function Seq({ text }: { text: string }) {
        const at = useRef<HTMLDivElement>(null);
        useEffect(() => { const m = pele.mount(at.current!, text); return () => m.destroy(); }, [text]);
        return <div id="b" ref={at} />;
      }
      createRoot(document.getElementById("root")).render(<>
        <div id="a" dangerouslySetInnerHTML={{ __html: render("${FLOW}").svg }} />
        <Seq text={"${SEQ}"} />
      </>);
      window.ready = true;
    </script>`,
  mermaid: `<script src="/a/_libs/mermaid.js"></script><script src="/a/_libs/pele.js"></script></head><body><div id="a"></div><div id="b"></div>
    <script>
      mermaid.initialize({ startOnLoad: false, securityLevel: "strict" });
      mermaid.render("m1", "${FLOW}").then(({ svg }) => {
        document.getElementById("a").innerHTML = svg;
        document.getElementById("b").innerHTML = pele.render("${SEQ}").svg;
        window.ready = true;
      }, (e) => { window.ready = String(e); });
    </script>`,
};

for (const engine of engines) {
  test(`pele.js draws in an artifact page by script tag and by import, offline (${engine})`, async (t) => {
    const server = http.createServer((req, res) => {
      const url = new URL(req.url, "http://127.0.0.1");
      const lib = url.pathname.startsWith("/a/_libs/") && readLib(url.pathname.slice("/a/_libs/".length));
      if (lib) {
        res.writeHead(200, { "Content-Type": "text/javascript; charset=utf-8", "Access-Control-Allow-Origin": "*", "Content-Security-Policy": PAGE_CSP });
        return res.end(lib);
      }
      const body = pages[url.pathname.slice(1)];
      if (!body) { res.writeHead(404); return res.end(); }
      res.writeHead(200, { "Content-Type": "text/html; charset=utf-8", "Content-Security-Policy": PAGE_CSP });
      res.end(`<!doctype html><html><head><meta charset="utf-8"><link rel="icon" href="data:,">${body}</body></html>`);
    });
    t.after(() => server.close());
    await new Promise((r) => server.listen(0, "127.0.0.1", r));
    const base = `http://127.0.0.1:${server.address().port}`;
    const browser = await launch(engine);
    t.after(() => browser.close());
    for (const name of Object.keys(pages)) {
      const page = await browser.newPage({ viewport: { width: 900, height: 700 } });
      const errors = [], asked = [];
      page.on("pageerror", (e) => errors.push(String(e)));
      page.on("request", (r) => { if (!r.url().startsWith(base) && !/^(data|blob):/.test(r.url())) asked.push(r.url()); });
      page.on("response", (r) => { if (r.status() >= 400) errors.push(`${r.status()} ${r.url()}`); });
      await page.goto(`${base}/${name}`);
      await page.waitForFunction(() => window.ready && document.querySelector("#a svg") && document.querySelector("#b svg"), null, { timeout: 20000 })
        .catch((e) => { throw new Error(`${name}: ${errors.join("; ") || e.message}`); });
      const seen = await page.evaluate(() => Object.fromEntries(["a", "b"].map((id) => {
        const svg = document.querySelector(`#${id} svg`), box = svg.getBoundingClientRect();
        return [id, { text: svg.textContent.replace(/\s+/g, " "), drawn: box.width > 60 && box.height > 40 }];
      })));
      for (const word of ["Start", "Ok?", "yes", "Done"]) assert.ok(seen.a.text.includes(word), `${name}: the flowchart shows ${word}: ${seen.a.text}`);
      for (const word of ["Alice", "Bob", "Hello"]) assert.ok(seen.b.text.includes(word), `${name}: the sequence shows ${word}: ${seen.b.text}`);
      assert.deepEqual([seen.a.drawn, seen.b.drawn], [true, true], `${name}: both have a size`);
      if (name === "import") assert.equal(await page.evaluate(() => window.same), true, "every way to import it is one pele");
      if (name === "tag") {
        // A file compiled from .tsx is a script of its own after pele.js,
        // whose top-level var a const can't follow.
        const drew = await page.evaluate(() => {
          let failed = "";
          addEventListener("error", (e) => { failed = e.message; }, { once: true });
          for (const how of ['import * as pele from "pele";', 'import pele from "pele";', 'import pele, { render as draw } from "pele";\nwindow.drew2 = draw("pie\\n \\"a\\" : 1").type;']) {
            const el = document.createElement("script");
            el.textContent = MagpieJSX.transform(how + '\nwindow.drew = pele.render("pie\\n \\"a\\" : 1").type;', { transforms: ["typescript"] });
            document.head.appendChild(el);
          }
          return failed || [window.drew, window.drew2, typeof pele.render];
        });
        assert.deepEqual(drew, ["pie", "pie", "function"]);
      }
      assert.deepEqual(errors, [], name);
      assert.deepEqual(asked, [], `${name}: asked the network`);
      await page.close();
    }
  });

  test(`pele.js runs nothing in the diagrams it draws (${engine})`, async (t) => {
    const browser = await launch(engine);
    t.after(() => browser.close());
    const page = await browser.newPage();
    const asked = [];
    page.on("request", (r) => { if (/^https?:/.test(r.url())) asked.push(r.url()); });
    await page.setContent('<!doctype html><div id="out"></div><script>window.hits = 0; window.hit = () => { window.hits++; };</script>');
    await page.addScriptTag({ content: readLib("pele.js").toString() });
    const run = (text) => page.evaluate(async (text) => {
      const out = document.getElementById("out"), bad = [];
      let drew = 0;
      const look = (way, root) => {
        for (const el of root.querySelectorAll("*")) {
          if (/^(script|iframe|object|embed|foreignobject|form|style|base|meta|link|img|use|animate|set|handler|image)$/i.test(el.localName)) bad.push(`${way}: ${el.outerHTML}`);
          for (const a of el.attributes) {
            if (/^on/i.test(a.name)) bad.push(`${way}: ${el.outerHTML}`);
            if (/^(href|src|action|formaction|xlink:href|from|to|values)$/i.test(a.name)) {
              const p = new URL(a.value, "https://page.invalid/").protocol;
              if (!/^(https?|mailto|tel):$/.test(p)) bad.push(`${way}: ${el.outerHTML}`);
            }
            if (/url\(\s*["']?(?!#)|expression|@import|javascript:/i.test(a.name === "style" || a.name === "fill" ? a.value : "")) bad.push(`${way}: ${el.outerHTML}`);
          }
        }
      };
      const press = async () => {
        out.querySelectorAll("a").forEach((a) => a.setAttribute("target", "_self"));
        addEventListener("click", (e) => { if (/^https?:/.test(e.target.closest?.("a")?.href?.baseVal || "")) e.preventDefault(); }, { once: false });
        for (const el of out.querySelectorAll("a, .pele-node")) el.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
        await new Promise((r) => setTimeout(r, 20));
      };
      try {
        const { svg } = pele.render(text);
        drew++;
        out.innerHTML = svg;
        look("render", out);
        const doc = new DOMParser().parseFromString(svg, "image/svg+xml");
        if (doc.querySelector("parsererror")) bad.push("not XML: " + doc.querySelector("parsererror").textContent.slice(0, 200));
        look("a file of it", doc);
        await press();
      } catch (e) {
        if (!(e instanceof pele.PeleError)) bad.push(String(e));
        out.textContent = "";
      }
      const m = pele.mount(out, text);
      if (!m.error) drew++;
      look("mount", out);
      await press();
      m.destroy();
      out.textContent = "";
      return { bad, hits: window.hits, drew, why: m.error ? m.error.message.slice(0, 200) : "" };
    }, text);

    const X = "<img src=x onerror=hit(1)>", S = "<script>hit(1)</script>", J = "javascript:hit(1)";
    const drawn = {
      "a node's label": `flowchart LR\n A["${X}"] --> B["${S}"]\n A -->|"${X}"| C["<svg onload=hit(1)>"]\n C --> D["<iframe srcdoc='${S}'></iframe>"]`,
      "a quote in a label": `flowchart LR\n A["#quot;> ${X}"] --> B["#lt;img src=x onerror=hit(1)#gt;"]\n B --> C["\`**a** ${X}\`"]`,
      "a foreignObject": `flowchart LR\n A["</text><foreignObject><body xmlns='http://www.w3.org/1999/xhtml' onload='hit(1)'>${X}</body></foreignObject>"]`,
      "a subgraph's title": `flowchart LR\n subgraph s ["${X}"]\n  A --> B\n end`,
      "script links": `flowchart LR\n A --> B --> C --> D --> E\n click A "${J}"\n click B href "JaVaScRiPt:hit(1)" "tip ${X}" _self\n click C href "java#9;script:hit(1)"\n click D href "data:text/html,${S}"\n click E href "vbscript:hit(1)"`,
      "callbacks": `flowchart LR\n A --> B\n click A hit "tip"\n click B call hit(1)`,
      "a config that loosens it": `%%{init: {"securityLevel": "loose", "htmlLabels": true, "themeCSS": "*{background:url(https://evil.invalid/a)}", "fontFamily": "x\\"><img src=x onerror=hit(1)>", "themeVariables": {"primaryColor": "\\"><img src=x onerror=hit(1)>"}}}%%\nflowchart LR\n A["${X}"] --> B\n click A "${J}"`,
      "frontmatter": `---\ntitle: "${X}"\nconfig:\n  securityLevel: loose\n  themeCSS: "@import url(https://evil.invalid/b)"\n---\nflowchart LR\n A --> B`,
      "theme colours": `%%{init: {"theme": "base", "themeVariables": {"primaryColor": "url(https://evil.invalid/c)", "lineColor": "red;background:url(https://evil.invalid/d)", "fontFamily": "x;background:url(https://evil.invalid/e)"}}}%%\nflowchart LR\n A --> B`,
      "an accessible title": `flowchart LR\n accTitle: </title>${X}\n accDescr: </desc>${S}\n A --> B`,
      "a sequence": `sequenceDiagram\n participant A as ${X}\n participant B\n link A: Go @ ${J}\n links B: {"Go": "${J}", "Two": "data:text/html,x"}\n A->>B: ${X}\n Note over A,B: ${S}`,
      "a class": `classDiagram\n class A["${X}"]\n A : +go(${X})\n A --> B : ${X}\n click A href "${J}" "tip"\n link B "${J}"`,
      "a state": `stateDiagram-v2\n s1 : ${X}\n [*] --> s1 : ${S}\n note right of s1\n  ${X}\n end note\n click s1 href "${J}"`,
      "entities": `erDiagram\n "${X}" ||--o{ B : "${S}"\n B {\n  string a "${X}"\n }`,
      "a gantt": `gantt\n title ${X}\n dateFormat YYYY-MM-DD\n section ${S}\n Task ${X} :a1, 2026-01-01, 3d\n click a1 href "${J}"\n click a1 call hit(1)`,
      "a pie": `pie title ${X}\n "${X}" : 3\n "b" : 2`,
      "a mindmap": `mindmap\n  root(("${X}"))\n    n1["${S}"]\n    b\n    ::icon(fa fa-x" onload="hit)`,
      "a journey": `journey\n title ${X}\n section ${S}\n  Go ${X}: 5: Me, ${X}`,
      "a git graph": `gitGraph\n commit id: "${X}" tag: "${S}"\n branch "b"\n commit msg: "${X}"`,
      "a timeline": `timeline\n title ${X}\n 2026 : ${X} : ${S}`,
      "a board": `---\nconfig:\n  kanban:\n    ticketBaseUrl: "${J}//#TICKET#"\n---\nkanban\n  todo["${X}"]\n    t1["${S}"]@{ ticket: "A-1", assigned: "${X}" }`,
      "a chart": `xychart-beta\n title "${X}"\n x-axis ["${X}", b]\n bar [1, 2]`,
    };
    const wrong = {};
    for (const [what, text] of Object.entries(drawn)) {
      const got = await run(text);
      if (got.bad.length || got.hits || got.drew !== 2) wrong[what] = got;
    }
    assert.deepEqual(wrong, {}, "each is drawn, by render and by mount, and runs nothing");
    // text it can't read: the page's box shows why, as text
    for (const text of [X, `flowchart LR\n A[${X} --> `, `${S}\nflowchart LR`, `sequenceDiagram\n ${X}`,
      `flowchart LR\n A --> B\n style A fill:url(https://evil.invalid/f),stroke:red`, `flowchart LR\n A --> B\n style A fill:red" onload="hit(1)`]) {
      const { why, ...got } = await run(text);
      assert.deepEqual(got, { bad: [], hits: 0, drew: 0 }, text);
      assert.ok(why, "it says why: " + text);
    }
    assert.deepEqual(asked, [], "nothing in a diagram asked the network");

    // A picture in a diagram is the author's, as one in Markdown is: from
    // the web by default, from nowhere when the page says so, a script never.
    const img = (src, opts) => page.evaluate(([src, opts]) => {
      const { svg } = pele.render(`flowchart LR\n A@{ img: "${src}", label: "a", w: 60, h: 60 }`, opts);
      return [...new DOMParser().parseFromString(svg, "image/svg+xml").querySelectorAll("image")].map((el) => el.getAttribute("href"));
    }, [src, opts]);
    assert.deepEqual(await img("https://x.dev/a.png"), ["https://x.dev/a.png"]);
    assert.deepEqual(await img("https://x.dev/a.png", { images: false }), []);
    assert.deepEqual(await img(J), []);
    // and an ordinary link still goes where it says
    assert.deepEqual(await page.evaluate(() => {
      const { svg } = pele.render('flowchart LR\n A --> B\n click A "https://x.dev/a?b=1&c=2" "Read"');
      return [...new DOMParser().parseFromString(svg, "image/svg+xml").querySelectorAll("a")].map((a) => [a.getAttribute("href"), a.getAttribute("rel")]);
    }), [["https://x.dev/a?b=1&c=2", "noopener"]]);
  });
}
