// Run with Node's test runner and Playwright on the module path; see README.md.
// A plugin's page showed a README's ```mermaid block as its source
// (originalFactor's magpie-advanced-provider, 12-22). Its diagrams are now
// drawn by Mermaid 11.17.2, which magpie serves itself (its artifact pages' copy) and
// the page loads only when a README has one: a README with none asks for
// neither mdmermaid.js nor Mermaid, and nothing is asked of any other host.
// Each is shown as a picture (an <img> of its SVG), so nothing a README
// writes in one runs or loads. The README here is that plugin's own lines,
// then privacy-gate's flowchart (edge labels, <br/> in a label, diamonds)
// and powercontext's sequence diagram, as their READMEs have them, a block
// with HTML and a click in it (words, and no link), and one Mermaid can't read, which keeps its
// source. A diagram wider than the window fits it down to 60% and scrolls
// inside its own box past that, never the page. Words on a box its author
// coloured can be read, and charts seen, in both themes (the last tests
// here). In all five languages at
// 980px (light) and 420px (dark) on Chromium and WebKit; MAGPIE_ASSETS
// selects older assets to see it fail, BROWSER, LANGS and WIDTHS narrow a
// run, ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const mermaidJS = require("node:zlib").gunzipSync(require("node:fs").readFileSync(path.join(__dirname, "../../artifact/libs/mermaid.js.gz"))).toString();
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "980,420").split(",").map(Number);

// magpie-advanced-provider's README (npm), lines 22 to 43, as written
const advanced = "Magpie 的多供应商插件。长对话自动压缩，多个供应商统一配置。\n\n## 功能\n\n| | |\n| --- | --- |\n| 多协议 | OpenAI Responses、Chat Completions、Anthropic Messages |\n| 自动压缩 | 消息数超过上限时压缩上下文，长对话继续 |\n| 多供应商 | 模板复用、备用地址、密钥池、接管路由 |\n| 余额查询 | 按账号显示余额 |\n| 供应商签到 | 内置预设定时签到，也支持自定义代码与纯请求 cfsolve 求解 Turnstile / cf_clearance |\n| 配置方式 | 图形化配置页，或编辑 JSON |\n\n```mermaid\nflowchart LR\n    M[\"Magpie\"] --> P[\"高级供应商\"]\n    P --> R[\"OpenAI Responses\"]\n    P --> C[\"Chat Completions\"]\n    P --> A[\"Anthropic Messages\"]\n```\n\n> 仓库与包名：`magpie-advanced-provider`（原 `magpie-autocompact`）。状态目录仍为 `magpie-autocompact`，已有会话与签到状态保留。\n";
// magpie-community/plugins: packages/privacy-gate's and
// packages/powercontext's README, their diagrams as written
const privacyGate = "```mermaid\nflowchart LR\n  A[\"agent request\"] --> B{\"onRequest<br/>inspect body\"}\n  B -->|no binary, no blob| P[\"pass to routing\"]\n  B -->|binary + local model| P\n  B -->|binary + fail| R[\"403: nothing sent\"]\n  B -->|binary + guide| G[\"replace binary parts<br/>with metadata + prompt\"]\n  G --> V{\"bounded re-scan<br/>no binary, no blob\"}\n  V -->|ok| P\n  V -->|not ok| R\n  P --> C[\"Magpie routing\"]\n  C --> D{\"onProvider<br/>provider-known check\"}\n  D -->|provider local| M[\"Magpie Privacy masking\"]\n  D -->|provider not local| X[\"blank content, text-only\"]\n  M --> L[\"provider\"]\n  X --> L\n```\n";
const powerContext = "```mermaid\nsequenceDiagram\n    participant Client\n    participant Magpie\n    participant Plugin as PowerContext hook\n    participant PC as Standalone PowerContext\n    participant Model\n    Client->>Magpie: Request\n    Magpie->>Plugin: onRequest with host-derived origin\n    opt Server configured and recall origin allowed\n        Plugin->>PC: Resolve Scope, latest user turn, latest Handoff\n        PC-->>Plugin: Untrusted reference text\n        Plugin-->>Magpie: Context-enriched request\n    end\n    Magpie->>Model: One inference request\n    Model-->>Client: Live response through Magpie\n    Magpie--)Plugin: Completed response notification\n    opt Server configured, capture enabled and origin allowed\n        Plugin--)PC: Complete conversation Source\n        PC->>PC: Background Memory extraction\n    end\n    Note over PC: Future sessions can recall generated Memory\n```\n";

const readme = advanced + "\n" + privacyGate + "\n" + powerContext +
  "\nLabels are words, not markup:\n\n```mermaid\nflowchart TD\n  X[\"<img src=https://evil.test/x.png onerror=alert(1)>\"] --> Y(\"<script>alert(2)</script>\")\n  click X \"https://evil.test/\"\n```\n" +
  "\nBroken:\n\n```mermaid\nflowchart LR\n  A -->\n```\n";

const listings = [
  { package: "magpie-advanced-provider", name: "高级供应商", icon: "", providers: [], community: false,
    summary: { en: "Magpie 的多供应商插件。" }, npm: { version: "0.1.0", weekly: 3, license: "MIT", publisher: "originalFactor" } },
  { package: "@magpie-community/opencode-zed-auth", name: "Zed", icon: "zed", providers: ["zed"], community: true,
    summary: { en: "Claude, GPT, Gemini and Grok hosted by Zed, on your Zed plan." },
    npm: { version: "0.1.0", weekly: 120, license: "MIT", repository: "https://github.com/magpie-community/plugins" } },
];

// Whatever a diagram writes, the window asks no other host for it, while
// it is drawn or after: a %%{init}%% that turns htmlLabels back on with a
// picture in a label, Mermaid's image shape (its own new Image()), and a
// themeCSS or font url(). Drawn in the window itself, each of the first
// three asked evil.test for its picture. Each is drawn that it can be, the
// image shape kept as its source.
const hostile = "Pictures from anywhere:\n\n" +
  "```mermaid\n%%{init: {\"htmlLabels\": true, \"flowchart\": {\"htmlLabels\": true}}}%%\nflowchart TD\n  A[\"<img src='https://evil.test/label.png'> label\"] --> B\n```\n\n" +
  "```mermaid\nflowchart TD\n  S@{ img: \"https://evil.test/shape.png\", label: \"shape\", pos: \"t\", w: 60, h: 60, constraint: \"on\" }\n```\n\n" +
  "```mermaid\n%%{init: {\"themeCSS\": \".node rect { fill: url(https://evil.test/css.png) }\"}}%%\nflowchart TD\n  C --> D\n```\n\n" +
  "```mermaid\n%%{init: {\"themeVariables\": {\"fontFamily\": \"x;background:url(https://evil.test/font.png)\"}}}%%\nflowchart TD\n  E --> F\n```\n";

function server(lang, theme, asked, text = readme) {
  const market = () => ({ listings, state: { bun: true, bunVersion: "1.3.0", plugins: [] } });
  return async (route) => {
    const url = new URL(route.request().url());
    asked.push(url.host + url.pathname);
    const json = (data) => route.fulfill({ json: data });
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") { const m = market(); return json(url.pathname === "/api/plugins" ? m.state : url.pathname === "/api/plugins/listings" ? { listings: m.listings } : m); }
    if (url.pathname === "/api/plugins/page") return json({ readme: url.searchParams.get("name") === "magpie-advanced-provider" ? text : "# Zed\n\nNo diagram here:\n\n```js\nflowchart()\n```", updated: "2026-12-01T00:00:00Z" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname)) return route.fulfill({ status: 404, body: "" });
    // the server unpacks this one (readme_mermaid.go)
    if (url.pathname === "/vendor/mermaid/mermaid.min.js") return route.fulfill({ contentType: "text/javascript", body: mermaidJS });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".woff2": "font/woff2" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

async function open(page, pkg) {
  await page.locator(`#view-plugins .pm-card[data-pkg="${pkg}"] .pm-sum`).click();
  await page.locator("#modal .pm-detail .pm-readme .pm-md").waitFor();
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a plugin's README draws its mermaid diagrams", { timeout: 600000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      const theme = width < 600 ? "dark" : "light";
      await t.test(`${lang} at ${width}px, ${theme}`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], asked = [], dialogs = [];
          page.on("pageerror", (e) => errors.push(e.message));
          page.on("dialog", (d) => { dialogs.push(d.message()); d.dismiss().catch(() => {}); });
          await page.route("**/*", server(lang, theme, asked));
          await page.goto("http://magpie.test/?view=plugins");

          // no diagram, nothing loaded for it; another code block stays code
          await open(page, "@magpie-community/opencode-zed-auth");
          assert.match(await page.locator("#modal .pm-readme").innerText(), /flowchart\(\)/);
          assert.equal(await page.locator("#modal .pm-readme .pm-mermaid, #modal .pm-readme .pm-diagram").count(), 0);
          assert.deepEqual(asked.filter((u) => /mermaid/i.test(u)), [], "a README with no diagram loads no renderer");
          await page.keyboard.press("Escape");
          await page.locator("#modal .pm-detail").waitFor({ state: "detached" });

          await open(page, "magpie-advanced-provider");
          const md = page.locator("#modal .pm-readme .pm-md");
          await page.waitForFunction(() => document.querySelectorAll("#modal .pm-readme .pm-diagram img").length >= 4, null, { timeout: 60000 });
          const got = await md.evaluate((root) => {
            const imgs = [...root.querySelectorAll(".pm-diagram img")];
            const svgs = imgs.map((i) => decodeURIComponent(i.getAttribute("src").replace(/^data:image\/svg\+xml;charset=utf-8,/, "")));
            const parse = (s) => new DOMParser().parseFromString(s, "image/svg+xml");
            const text = (s) => [...parse(s).querySelectorAll("text, tspan")].map((e) => e.textContent).join(" | ");
            return {
              svg: imgs.map((i) => i.getAttribute("src").startsWith("data:image/svg+xml;")),
              decoded: imgs.map((i) => i.complete && i.naturalWidth > 0),
              xml: svgs.map((s) => !parse(s).querySelector("parsererror")),
              words: svgs.map(text),
              foreign: svgs.some((s) => /<foreignObject/i.test(s)),
              // what could run, link or load: an element or attribute, not
              // a label's words, which may spell one
              active: svgs.flatMap((s) => [...parse(s).querySelectorAll("*")].flatMap((e) =>
                [...(/^(script|a|image|foreignObject|iframe|object|embed|use)$/i.test(e.localName) ? [e.localName] : []),
                  ...[...e.attributes].filter((a) => /^on|href$|^src$/i.test(a.localName)).map((a) => e.localName + "@" + a.name)])),
              colours: svgs[0].toLowerCase(),
              alt: imgs[0].alt,
              left: [...root.querySelectorAll("pre")].map((p) => [p.className, p.textContent]),
              order: [...root.children].map((e) => e.className || e.tagName.toLowerCase()).filter((c) => /pm-diagram|blockquote/.test(c)),
              wide: { page: root.scrollWidth <= root.clientWidth + 1, box: imgs[1].parentElement.scrollWidth, room: imgs[1].parentElement.clientWidth, img: imgs[1].getBoundingClientRect().width, natural: imgs[1].naturalWidth },
            };
          });
          assert.deepEqual(got.svg, [true, true, true, true], "each diagram is a picture of its SVG");
          assert.deepEqual(got.decoded, [true, true, true, true], "each picture is drawn");
          assert.deepEqual(got.xml, [true, true, true, true]);
          assert.ok(!got.foreign, "labels are SVG text, not HTML");
          assert.deepEqual(got.active, [], "nothing in a diagram runs, links or loads");
          // HTML in a label is words (Mermaid's "strict" takes its handlers
          // and scripts out first), never an element
          assert.match(got.words[3], /<img src="https:\/\/evil\.test\/x\.png">/, got.words[3]);
          assert.doesNotMatch(got.words[3], /onerror|alert/, got.words[3]);
          for (const w of ["Magpie", "高级供应商", "OpenAI Responses", "Chat Completions", "Anthropic Messages"]) assert.ok(got.words[0].includes(w), w);
          // edge labels, and a <br/> as two lines
          for (const w of ["no binary, no blob", "binary + local model", "binary + guide", "replace binary parts", "with metadata + prompt", "provider not local"]) assert.ok(got.words[1].includes(w), w + " in " + got.words[1]);
          assert.ok(!/<br/i.test(got.words[1]), "a <br/> is a line break");
          for (const w of ["Client", "PowerContext hook", "Standalone PowerContext", "onRequest with host-derived origin", "Future sessions can recall generated Memory"]) assert.ok(got.words[2].includes(w), w);
          assert.ok(got.alt.startsWith("flowchart LR"), "the picture's text is its source");
          const [card2, fg] = theme === "dark" ? ["#1f1f23", "#ededf1"] : ["#f9f9fb", "#1c1c21"];
          assert.ok(got.colours.includes(card2) && got.colours.includes(fg), "drawn in the window's own colours (" + theme + ")");
          assert.deepEqual(got.left, [["pm-mermaid", "flowchart LR\n  A -->"]], "a block Mermaid can't read keeps its source");
          assert.deepEqual(got.order.slice(0, 2), ["pm-diagram", "blockquote"], "the diagram stays where it was written");
          assert.ok(got.wide.page, "the README never scrolls sideways");
          assert.ok(got.wide.img >= got.wide.natural * 0.6 - 1, "a wide diagram is never under 60% of its size");
          if (width < 600) assert.ok(got.wide.box > got.wide.room, "the wide diagram scrolls inside its own box");
          const modal = await page.locator("#modal .pm-detail").evaluate((e) => e.scrollWidth <= e.clientWidth + 1);
          assert.ok(modal, "the sheet never scrolls sideways");
          // nothing Mermaid made was left in the page outside the README
          assert.equal(await page.locator("body > [id^='dpm-mermaid-'], body > svg[id^='pm-mermaid-']").count(), 0);

          // Mermaid came from magpie, once; nothing went to another host,
          // and nothing a label held ran
          assert.deepEqual(asked.filter((u) => !u.startsWith("magpie.test/")), []);
          assert.equal(asked.filter((u) => u === "magpie.test/vendor/mermaid/mermaid.min.js").length, 1);
          assert.deepEqual(dialogs, []);
          assert.deepEqual(errors, []);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#modal .pm-detail").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `readme-mermaid-${engine}-${lang}-${width}.png`) });
            const figs = page.locator("#modal .pm-readme .pm-diagram");
            for (let i = 0; i < await figs.count(); i++) await figs.nth(i).screenshot({ path: path.join(process.env.ARTIFACT_DIR, `readme-mermaid-${engine}-${lang}-${width}-diagram${i + 1}.png`) });
          }
        } finally {
          await ctx.close();
        }
      });
    }
  });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a diagram asks no other host for anything", { timeout: 120000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "reduce" });
    t.after(() => ctx.close());
    const page = await ctx.newPage();
    page.setDefaultTimeout(15000);
    const asked = [], errors = [], dialogs = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.on("dialog", (d) => { dialogs.push(d.message()); d.dismiss().catch(() => {}); });
    await page.route("**/*", server("en", "light", asked, hostile));
    await page.goto("http://magpie.test/?view=plugins");
    await open(page, "magpie-advanced-provider");
    // drawn in order, so all four are tried once the last is drawn
    await page.waitForFunction(() => {
      const all = document.querySelectorAll("#modal .pm-readme .pm-diagram, #modal .pm-readme pre.pm-mermaid");
      return all.length === 4 && all[3].classList.contains("pm-diagram");
    }, null, { timeout: 60000 });
    // and a picture a style asks for late has had its time
    await page.waitForTimeout(500);
    const got = await page.locator("#modal .pm-readme .pm-md").evaluate((root) => ({
      drawn: root.querySelectorAll(".pm-diagram img").length,
      kept: [...root.querySelectorAll("pre.pm-mermaid")].map((p) => p.textContent.split("\n")[1]),
      label: decodeURIComponent(root.querySelector(".pm-diagram img").getAttribute("src")).includes("label"),
    }));
    assert.deepEqual(asked.filter((u) => !u.startsWith("magpie.test/")), [], "a diagram asked another host");
    assert.ok(got.drawn >= 3, JSON.stringify(got));
    assert.ok(got.label, "the label is drawn, as words");
    assert.deepEqual(dialogs, []);
    assert.deepEqual(errors, []);
  });
}

// With motion on, a README is put in the page only once its card's bounce
// has ended (plugins.js); its diagrams found it not in the page yet and
// stopped before the first, so only reduced motion ever showed one. They
// wait for it now.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a README's diagrams are drawn with motion on", { timeout: 120000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "no-preference" });
    t.after(() => ctx.close());
    const page = await ctx.newPage();
    page.setDefaultTimeout(15000);
    const asked = [], errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", server("en", "light", asked));
    await page.goto("http://magpie.test/?view=plugins");
    await open(page, "magpie-advanced-provider");
    const ok = await page.waitForFunction(() => document.querySelectorAll("#modal .pm-readme .pm-diagram img").length >= 4, null, { timeout: 60000 }).then(() => true, () => false);
    const drawn = await page.locator("#modal .pm-readme .pm-diagram img").count();
    assert.ok(ok, `${drawn} diagrams drawn, want 4`);
    assert.deepEqual(asked.filter((u) => !u.startsWith("magpie.test/")), []);
    assert.ok(errors.every((m) => /syntax|unexpected|expected/i.test(m)), errors.join("\n"));
  });
}

// Where Mermaid can't run (Safari 15.0 on macOS 12 can't parse its class
// static blocks; old-webkit.test.cjs leaves it out for that), the README
// shows each diagram's source, as before magpie drew any, and the rest of
// the page is untouched.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a diagram keeps its source where Mermaid can't run", { timeout: 120000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const ctx = await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "reduce" });
    t.after(() => ctx.close());
    const page = await ctx.newPage();
    page.setDefaultTimeout(15000);
    const errors = [], asked = [];
    page.on("pageerror", (e) => errors.push(e.message));
    const serve = server("en", "light", asked);
    await page.route("**/*", (route) => new URL(route.request().url()).pathname === "/vendor/mermaid/mermaid.min.js"
      ? (asked.push("magpie.test/vendor/mermaid/mermaid.min.js"), route.fulfill({ contentType: "text/javascript", body: "class A { static { (" }))
      : serve(route));
    await page.goto("http://magpie.test/?view=plugins");
    await open(page, "magpie-advanced-provider");
    await page.waitForFunction(() => window.mdMermaid);
    await page.waitForFunction(() => document.querySelectorAll("#modal .pm-readme pre.pm-mermaid").length === 5);
    // give it the time a draw takes: still the source
    await page.waitForTimeout(500);
    const got = await page.locator("#modal .pm-readme .pm-md").evaluate((root) => ({
      pre: [...root.querySelectorAll("pre.pm-mermaid")].map((p) => p.textContent.split("\n")[0]),
      drawn: root.querySelectorAll(".pm-diagram").length,
      text: root.innerText,
    }));
    assert.deepEqual(got.pre, ["flowchart LR", "flowchart LR", "sequenceDiagram", "flowchart TD", "flowchart LR"]);
    assert.equal(got.drawn, 0);
    assert.match(got.text, /Anthropic Messages/);
    assert.ok(errors.every((m) => /syntax|unexpected|expected/i.test(m)), errors.join("\n"));
    assert.equal(asked.filter((u) => u === "magpie.test/vendor/mermaid/mermaid.min.js").length, 1);
  });
}

// A README's author colours a box for a white page and says no text colour:
// in the dark theme its words came in the window's light grey, on pale blue
// or yellow (contrast 1.04). They are dark or light now by what is under
// them, however the fill was set, in both themes; a text colour the author
// gave stays, readable or not. Each word here is given what it lies on, worked
// out from the fill in the block, not measured: a colour, or a fill thinned
// over the window's card ([fill, how much of it]).
const half = (fill) => [fill, 0.5];
const boxes = {
  "style": ["flowchart LR\n  a[Styled] --> b[Plain]\n  style a fill:#e1f5fe,stroke:#01579b", { Styled: "#e1f5fe" }],
  "style, dark fill": ["flowchart LR\n  a[Night] --> b[Teal]\n  style a fill:#181717\n  style b fill:#107e7a", { Night: "#181717", Teal: "#107e7a" }],
  "classDef and class, short": ["flowchart LR\n  a{Classed}\n  classDef soft fill:#fdd,stroke:#c00\n  class a soft", { Classed: "#ffdddd" }],
  ":::, a named colour": ["flowchart LR\n  a([Colons]):::mark\n  classDef mark fill:lightyellow", { Colons: "#ffffe0" }],
  "classDef default": ["flowchart TD\n  a((Default)) --> b[(Second)]\n  classDef default fill:#e8f5e9", { Default: "#e8f5e9", Second: "#e8f5e9" }],
  "a group, an edge label on it": ["flowchart LR\n  subgraph g[Grouped]\n    a[Inside] -->|Between| b[Beside]\n  end\n  style g fill:#fff3e0", { Grouped: "#fff3e0", Between: half("#fff3e0") }],
  "a half-clear fill": ["flowchart LR\n  a[Clear]\n  style a fill:#ffffff80", { Clear: half("#ffffff") }],
  "a half-clear box on a group": ["flowchart LR\n  subgraph g[Under]\n    a[Upper]\n  end\n  style g fill:#fff\n  style a fill:#00000080", { Under: "#ffffff", Upper: "#7f7f7f" }],
  "a state": ["stateDiagram-v2\n  Failed --> Done\n  classDef bad fill:#fee2e2\n  class Failed bad", { Failed: "#fee2e2" }],
  "a class": ["classDiagram\n  class Animal {\n    legs\n  }\n  style Animal fill:#fef9c3", { Animal: "#fef9c3", legs: "#fef9c3" }],
  "a sequence's rect": ["sequenceDiagram\n  Ann->>Bob: Before\n  rect rgb(255, 245, 200)\n  Bob->>Ann: Within\n  end", { Within: "#fff5c8" }],
};
// a text colour the author gave, in the block and as it must be drawn
const authors = {
  "style": ["flowchart LR\n  a[Faint] --> b[Loud]\n  style a fill:#ffffff,color:#dddddd\n  style b fill:#000000,color:#ff0", { Faint: "#dddddd", Loud: "#ffff00" }],
  "classDef": ["flowchart LR\n  a[Pale]:::own\n  classDef own fill:#eeeeee,color:#cfcfcf", { Pale: "#cfcfcf" }],
  "a theme's": ["%%{init: {\"theme\": \"base\", \"themeVariables\": {\"primaryColor\": \"#fff8c5\", \"primaryTextColor\": \"#d0c080\"}}}%%\nflowchart LR\n  a[Themed]", { Themed: "#d0c080" }],
};
// Charts: a pie's slices were the box colours (white or pale grey, black in
// the dark theme), a chart's bars and lines Mermaid's pale yellows. They are
// the colours magpie's own charts tell things apart by, --c1 to --c7, one a
// series; a diagram's own theme or colours stay.
const slices = Array.from({ length: 12 }, (_, i) => `  "Part${i + 1}" : ${40 - i}`).join("\n");
const charts = {
  pie: "pie title Pets\n  \"Dogs\" : 386\n  \"Cats\" : 85\n  \"Rats\" : 65",
  many: "pie\n" + slices,
  bars: "xychart-beta\n  title \"Income\"\n  x-axis [jan, feb]\n  y-axis \"Euro\" 0 --> 9\n  bar [5, 8]\n  line [2, 6]",
  radar: "radar-beta\n  axis Speed, Price, Range\n  curve a[\"One\"]{1, 2, 3}\n  curve b[\"Two\"]{3, 1, 2}",
  ownPie: "%%{init: {\"themeVariables\": {\"pie1\": \"#ff0000\"}}}%%\npie\n  \"Red\" : 3\n  \"Other\" : 2",
  ownBars: "---\nconfig:\n  themeVariables:\n    xyChart:\n      plotColorPalette: \"#00aa00\"\n---\nxychart-beta\n  x-axis [jan, feb]\n  bar [5, 8]",
  forest: "%%{init: {\"theme\": \"forest\"}}%%\npie\n  \"Oak\" : 3\n  \"Elm\" : 2",
};
// Mermaid's own colours: in the dark theme a git graph's branch names and a
// mindmap's root came black on dark grey, and C4, which takes nothing from a
// theme, writes and draws #444 on the card and white on its paler blues,
// those in both themes. What a word lies on is a colour (C4's are fixed), or
// "mark": the fill the drawing itself gives the branch or the root.
const kinds = {
  "a mindmap": ["mindmap\n  root((Stock))\n    Books\n    Games[Boxed]\n    id1(Rounded<br>twice)\n    id2{{Hexed}}\n    id3)Cloudy(\n    id4))Banged((", { Stock: "mark" }],
  "a git graph": ["gitGraph\n  commit id: \"one\"\n  branch dev\n  commit id: \"two\"\n  branch docs\n  commit id: \"three\"\n  checkout main\n  merge dev", { main: "mark", dev: "mark", docs: "mark" }],
  "C4": ["C4Container\n  title Shop map\n  Person(ann, \"Ann\")\n  System_Ext(bank, \"Bank\")\n  Container_Boundary(shop, \"Shopfront\") {\n    Container(web, \"Web\")\n    Component(cart, \"Cart\")\n  }\n  Rel(ann, web, \"Browses\")\n  Rel(cart, bank, \"Pays\")",
    { Ann: "#08427b", Bank: "#999999", Web: "#438dd5", Cart: "#85bbf0", Browses: "card", Pays: "card", Shopfront: "card" }],
};
const authorsKinds = {
  "a git graph's": ["%%{init: {\"themeVariables\": {\"git0\": \"#839192\", \"gitBranchLabel0\": \"#f0f0f0\"}}}%%\ngitGraph\n  commit id: \"one\"\n  branch dev\n  commit id: \"two\"", { main: "#f0f0f0" }],
  "C4's own, said by the author": ["C4Context\n  System(a, \"Pale\")\n  System(b, \"Other\")\n  Rel(a, b, \"Asks\")\n  UpdateElementStyle(a, $fontColor=\"white\", $bgColor=\"#eeeeee\")\n  UpdateRelStyle(a, b, $textColor=\"#444444\", $lineColor=\"#444444\")", { Pale: "#ffffff", Asks: "#444444" }],
};
const coloured = [boxes, authors, kinds, authorsKinds].flatMap((set) => Object.values(set)).map(([src]) => src).concat(Object.values(charts))
  .map((src) => "```mermaid\n" + src + "\n```\n").join("\n");
const channels = (c) => c.startsWith("#") ? [1, 3, 5].map((i) => parseInt(c.slice(i, i + 2), 16)) : c.match(/[\d.]+/g).slice(0, 3).map(Number);
const luminance = (c) => channels(c).map((x) => (x /= 255) <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4).reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
const contrast = (a, b) => { const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const plain = (c) => `rgb(${channels(c).join(", ")})`;

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const theme of ["light", "dark"]) {
    test(`${engine}, ${theme}: words on a coloured box can be read, and charts seen`, { timeout: 180000 }, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const ctx = await browser.newContext({ viewport: { width: 980, height: 820 }, reducedMotion: "reduce" });
      t.after(() => ctx.close());
      const page = await ctx.newPage();
      page.setDefaultTimeout(15000);
      const asked = [], errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server("en", theme, asked, coloured));
      await page.goto("http://magpie.test/?view=plugins");
      await open(page, "magpie-advanced-provider");
      const total = [boxes, authors, kinds, authorsKinds, charts].reduce((sum, set) => sum + Object.keys(set).length, 0);
      await page.waitForFunction((n) => document.querySelectorAll("#modal .pm-readme .pm-diagram img").length === n, total, { timeout: 90000 });
      const { drawn, vars } = await page.locator("#modal .pm-readme .pm-md").evaluate((root) => {
        // in a page of its own: an <img> takes none of the window's styles
        // (app.css's .label is upper case, and would widen a node's words)
        const bare = document.body.appendChild(document.createElement("iframe")), host = bare.contentDocument.body, out = [];
        bare.width = bare.height = 2000;
        const look = (e) => { const c = getComputedStyle(e); return { fill: c.fill, stroke: c.stroke, opacity: c.opacity }; };
        for (const img of root.querySelectorAll(".pm-diagram img")) {
          const src = img.getAttribute("src");
          host.replaceChildren(bare.contentDocument.importNode(new DOMParser().parseFromString(decodeURIComponent(src.slice(src.indexOf(",") + 1)), "image/svg+xml").documentElement, true));
          out.push({
            words: [...host.querySelectorAll("text")].map((e) => [e.textContent.trim(), look([...e.querySelectorAll("tspan")].at(-1) || e).fill]),
            marks: [...host.querySelectorAll(".branchLabelBkg, .section-root :is(circle, rect, path)")].map((e) => look(e).fill),
            // a mindmap's nodes: how far their words are from the middle, and
            // how much of the shape is left at each end of them
            nodes: [...host.querySelectorAll(".mindmap-node")].map((e) => {
              const w = e.querySelector("text").getBoundingClientRect(), o = e.querySelector(":scope > :is(circle, rect, path, polygon)").getBoundingClientRect();
              return { name: e.textContent.trim(), off: (w.left + w.right - o.left - o.right) / 2, room: Math.min(w.left - o.left, o.right - w.right) };
            }),
            arrows: [...host.querySelectorAll("line[marker-end], path[marker-end]")].map((e) => look(e).stroke),
            slices: [...host.querySelectorAll("path.pieCircle")].map(look),
            bars: [...host.querySelectorAll(".plot rect")].map(look), lines: [...host.querySelectorAll(".plot path")].map(look),
            curves: [...host.querySelectorAll("[class^='radarCurve']")].map(look),
          });
        }
        bare.remove();
        const probe = root.appendChild(document.createElement("i")), vars = {};
        for (const name of ["--card", "--fg", ...[1, 2, 3, 4, 5, 6, 7].map((i) => "--c" + i)]) { probe.style.color = `var(${name})`; vars[name] = getComputedStyle(probe).color; }
        probe.remove();
        return { drawn: out, vars };
      });
      const word = (d, name) => d.words.find(([w]) => w === name)?.[1];
      const card = channels(vars["--card"]), wrong = [];
      let at = 0;
      for (const [how, [, words]] of Object.entries(boxes)) {
        const d = drawn[at++];
        for (const [name, on] of Object.entries(words)) {
          const under = Array.isArray(on) ? `rgb(${channels(on[0]).map((x, i) => x * on[1] + card[i] * (1 - on[1])).join(", ")})` : on;
          const fill = word(d, name), got = fill && contrast(fill, under);
          if (!(got >= 4.5)) wrong.push(`${how}: ${name} is ${fill} on ${under}, ${got?.toFixed(2)}`);
        }
      }
      assert.deepEqual(wrong, [], "words that can't be read");
      // a box no one coloured keeps the window's own words
      assert.equal(word(drawn[0], "Plain"), vars["--fg"]);
      assert.equal(word(drawn[5], "Inside"), vars["--fg"]);
      for (const [how, [, words]] of Object.entries(authors)) {
        const d = drawn[at++];
        for (const [name, want] of Object.entries(words)) assert.equal(word(d, name), plain(want), `${how}: the author's colour of ${name}`);
      }
      for (const [how, [, words]] of Object.entries(kinds)) {
        const d = drawn[at++];
        for (const [i, [name, on]] of Object.entries(words).entries()) {
          const under = on === "mark" ? d.marks[i] : on === "card" ? vars["--card"] : on, fill = word(d, name), got = fill && under && contrast(fill, under);
          if (!(got >= 4.5)) wrong.push(`${how}: ${name} is ${fill} on ${under}, ${got?.toFixed(2)}`);
        }
        if (how === "a mindmap") {
          assert.equal(d.nodes.length, 7, "one node of each shape");
          // a bang's outline is itself 2 to 3 px lopsided
          for (const n of d.nodes) if (!(Math.abs(n.off) < 4 && n.room > 0)) wrong.push(`${how}: ${n.name} is ${n.off.toFixed(1)} px off its node's middle, ${n.room.toFixed(1)} left beside it`);
        }
        if (how === "C4") for (const line of d.arrows) if (!(contrast(line, vars["--card"]) >= 3)) wrong.push(`${how}: a line is ${line} on the card`);
      }
      assert.deepEqual(wrong, [], "words Mermaid coloured that can't be read, or put out of their node");
      for (const [how, [, words]] of Object.entries(authorsKinds)) {
        const d = drawn[at++];
        for (const [name, want] of Object.entries(words)) assert.equal(word(d, name), plain(want), `${how}: the author's colour of ${name}`);
        if (how.startsWith("C4")) assert.deepEqual(d.arrows, [plain("#444444")], "the author's line");
      }
      const chart = Object.fromEntries(Object.keys(charts).map((name) => [name, drawn[at++]]));
      const c = (i) => vars["--c" + i];
      assert.deepEqual(chart.pie.slices.map((s) => s.fill), [c(1), c(2), c(3)]);
      assert.deepEqual(chart.pie.slices.map((s) => s.opacity), ["1", "1", "1"]);
      for (const [i, share] of ["72%", "16%", "12%"].entries()) assert.ok(contrast(word(chart.pie, share), c(i + 1)) >= 4.5, `${share}: ${word(chart.pie, share)} on ${c(i + 1)}`);
      assert.equal(word(chart.pie, "Dogs"), vars["--fg"], "the legend is on the card");
      assert.equal(new Set(chart.many.slices.map((s) => s.fill)).size, 12, "no two slices alike");
      assert.deepEqual(chart.bars.bars.map((b) => b.fill), [c(1), c(1)], "one series, one colour");
      assert.deepEqual(chart.bars.lines.map((l) => l.stroke), [c(2)]);
      for (const name of ["Income", "Euro", "jan"]) assert.equal(word(chart.bars, name), vars["--fg"], name);
      assert.deepEqual(chart.radar.curves.map((r) => r.stroke), [c(1), c(2)]);
      assert.equal(chart.ownPie.slices[0].fill, "rgb(255, 0, 0)");
      assert.deepEqual(chart.ownBars.bars.map((b) => b.fill), ["rgb(0, 170, 0)", "rgb(0, 170, 0)"]);
      assert.equal(chart.forest.slices.length, 2);
      assert.ok(!chart.forest.slices.some((s) => Object.values(vars).slice(2).includes(s.fill)), "a theme the author names keeps its own");
      assert.deepEqual(asked.filter((u) => !u.startsWith("magpie.test/")), []);
      assert.deepEqual(errors, []);
    });
  }
}
