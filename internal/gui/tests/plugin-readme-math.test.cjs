// Run with Node's test runner and Playwright on the module path; see README.md.
// KaCli on Discord: a plugin's page showed its README's TeX as written
// (magpie-speed-lab's "$$T_{\text{turn}} = \underbrace{…}…$$"). Its math is
// now drawn as MathML by Temml, which magpie serves itself (vendor/temml)
// and the page loads only when a README has math: a README with none asks
// for neither mdmath.js nor Temml, and nothing is asked of any other host.
// The README here is that plugin's own lines, and around them what must
// stay words: prices, code spans, a fence, an escaped "\$", a "*" in
// math beside emphasis, and math Temml can't read, which keeps its
// source. A display formula wider than a narrow window scrolls by itself
// and never the page. In all five languages at 980px and 420px on
// Chromium and WebKit; MAGPIE_ASSETS selects older assets to see it fail,
// BROWSER, LANGS and WIDTHS narrow a run, ARTIFACT_DIR keeps screenshots.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const WIDTHS = (process.env.WIDTHS || "980,420").split(",").map(Number);

// chefzejia/magpie-speed-lab's README, lines 23 to 29, as written
const speedLab = String.raw`### 1. 单轮端到端耗时的四阶段物理方程

任何一次经过网关的大模型调用，其挂钟时间（Wall-Clock Time）严格由四个正交阶段相加构成：

$$T_{\text{turn}} = \underbrace{T_{\text{gateway}}}_{\text{本地网关与脱敏}} + \underbrace{T_{\text{prefill}}\big(L_{\text{ctx}}, R_{\text{cache}}\big)}_{\text{网络排队 + 上下文预填充}} + \underbrace{T_{\text{think}}\big(E_{\text{effort}}\big)}_{\text{隐藏/可见思维链生成}} + \underbrace{\frac{N_{\text{out}}}{V_{\text{decode}}}}_{\text{流式 Token 解码传输}}$$

而在多轮 Agent 工具循环中，完成一个任务的总耗时为 $T_{\text{task}} = \sum_{i=1}^{N_{\text{turns}}} \big(T_{\text{turn}, i} + T_{\text{tool}, i}\big)$。由于单步工具调用的输出 $N_{\text{out}}$ 通常极短（100~250 tokens），**前向等待（$\text{TTFT} = T_{\text{gateway}} + T_{\text{prefill}} + T_{\text{think}}$）占到了总耗时的 70% 以上**；相反，在长文/长代码单轮交互中，流式吞吐率 $V_{\text{decode}}$ 才成为主导体感的核心变量。`;

const readme = speedLab + String.raw`

Plans cost $5 and $10 a month, or US$20 for a team.

Code stays code: ` + "`$x$`" + String.raw` and

` + "```sh\necho \"$HOME/$USER\" $1\n```" + String.raw`

An escaped \$x$ is a dollar, and *both $x^*$ and $y^*$* are math.

Broken: $\frac{1}{$ is left as written.

$$
\int_0^1 x^2 \, dx = \frac{1}{3}
$$
`;

const listings = [
  { package: "magpie-speed-lab", name: "Magpie Speed Lab", icon: "", providers: [], community: true,
    summary: { en: "Why requests feel slow." }, npm: { version: "0.1.0", weekly: 3, license: "MIT" } },
  { package: "@magpie-community/opencode-zed-auth", name: "Zed", icon: "zed", providers: ["zed"], community: true,
    summary: { en: "Claude, GPT, Gemini and Grok hosted by Zed, on your Zed plan." },
    npm: { version: "0.1.0", weekly: 120, license: "MIT", repository: "https://github.com/magpie-community/plugins" } },
];

function server(lang, asked) {
  const market = () => ({ listings, state: { bun: true, bunVersion: "1.3.0", plugins: [] } });
  return async (route) => {
    const url = new URL(route.request().url());
    asked.push(url.host + url.pathname);
    const json = (data) => route.fulfill({ json: data });
    if (url.host !== "magpie.test") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/plugins/market" || url.pathname === "/api/plugins" || url.pathname === "/api/plugins/listings") { const m = market(); return json(url.pathname === "/api/plugins" ? m.state : url.pathname === "/api/plugins/listings" ? { listings: m.listings } : m); }
    if (url.pathname === "/api/plugins/page") return json({ readme: url.searchParams.get("name") === "magpie-speed-lab" ? readme : "# Zed\n\nNo math here, $5 a month.", updated: "2026-12-01T00:00:00Z" });
    if (url.pathname.startsWith("/api/")) return json({});
    if (!/^\/[\w./-]*$/.test(url.pathname)) return route.fulfill({ status: 404, body: "" });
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
  test(engine + ": a plugin's README draws its math", { timeout: 600000 }, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of LANGS) for (const width of WIDTHS) {
      await t.test(`${lang} at ${width}px`, async () => {
        const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(15000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], asked = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", server(lang, asked));
          await page.goto("http://magpie.test/?view=plugins");

          // no math, nothing loaded for it
          await open(page, "@magpie-community/opencode-zed-auth");
          assert.match(await page.locator("#modal .pm-readme").innerText(), /\$5 a month/);
          assert.equal(await page.locator("#modal .pm-readme .pm-math").count(), 0);
          assert.deepEqual(asked.filter((u) => /mdmath|temml/i.test(u)), [], "a README with no math loads no renderer");
          await page.keyboard.press("Escape");
          await page.locator("#modal .pm-detail").waitFor({ state: "detached" });

          await open(page, "magpie-speed-lab");
          const md = page.locator("#modal .pm-readme .pm-md");
          await md.locator(".pm-math.drawn").first().waitFor();
          await page.waitForFunction(() => document.querySelectorAll("#modal .pm-readme .pm-math.drawn").length >= 8);
          const got = await md.evaluate((root) => {
            const pieces = [...root.querySelectorAll(".pm-math")];
            const drawn = pieces.filter((e) => e.classList.contains("drawn"));
            const block = root.querySelector(".pm-math.display");
            const blockMath = block.querySelector("math");
            const line = parseFloat(getComputedStyle(root).lineHeight) || 20;
            return {
              pieces: pieces.length,
              drawn: drawn.length,
              display: root.querySelectorAll(".pm-math.display.drawn > math[display=block]").length,
              mathOnly: drawn.every((e) => e.children.length === 1 && e.firstElementChild.namespaceURI === "http://www.w3.org/1998/Math/MathML"),
              underbraces: blockMath.textContent.replace(/\s/g, " "),
              tall: blockMath.getBoundingClientRect().height > line * 1.6,
              inBold: [...root.querySelectorAll("strong")].some((s) => s.querySelector(".pm-math.drawn math") && /前向等待/.test(s.textContent)),
              inEm: [...root.querySelectorAll("em")].some((s) => s.querySelectorAll(".pm-math.drawn").length === 2),
              stray: [...root.querySelectorAll("em")].some((s) => !s.querySelector(".pm-math")),
              text: root.innerText,
              code: [...root.querySelectorAll("code")].map((c) => c.textContent),
              broken: pieces.filter((e) => !e.classList.contains("drawn")).map((e) => [e.textContent, e.children.length]),
              href: [...root.querySelectorAll("math [href]")].length,
              heading: root.querySelector("h5").textContent,
              wide: { page: root.scrollWidth <= root.clientWidth + 1, block: block.scrollWidth, room: block.clientWidth },
            };
          });
          // the plugin's display, its three inline pieces and the one in
          // bold, the two in emphasis and the closing display: 8 drawn, and
          // the broken one left as written
          assert.equal(got.pieces, 9, JSON.stringify(got.broken));
          assert.equal(got.drawn, 8);
          assert.equal(got.display, 2, "both display formulas are block MathML");
          assert.ok(got.mathOnly, "each piece is one <math> element");
          for (const w of ["本地网关与脱敏", "网络排队 + 上下文预填充", "隐藏/可见思维链生成", "流式 Token 解码传输"]) assert.ok(got.underbraces.includes(w), w);
          assert.ok(!got.underbraces.includes("\\underbrace"), "the source is drawn, not shown");
          assert.ok(got.tall, "the display formula is laid out as math, taller than a line");
          assert.ok(got.inBold, "math inside **…** stays inside the bold");
          assert.ok(got.inEm && !got.stray, "a * in math doesn't pair with emphasis outside it");
          assert.match(got.text, /Plans cost \$5 and \$10 a month, or US\$20 for a team\./);
          assert.match(got.text, /An escaped \$x\$ is a dollar/);
          assert.deepEqual(got.code.filter((c) => c.includes("$")), ["$x$", 'echo "$HOME/$USER" $1']);
          assert.deepEqual(got.broken, [["$\\frac{1}{$", 0]], "math Temml can't read keeps its source");
          assert.equal(got.href, 0);
          assert.equal(got.heading, "1. 单轮端到端耗时的四阶段物理方程");
          assert.ok(got.wide.page, "the README never scrolls sideways");
          if (width < 600) assert.ok(got.wide.block > got.wide.room, "the wide formula scrolls inside its own line");
          const modal = await page.locator("#modal .pm-detail").evaluate((e) => e.scrollWidth <= e.clientWidth + 1);
          assert.ok(modal, "the sheet never scrolls sideways");

          // Temml came from magpie, once; nothing went to another host
          assert.deepEqual(asked.filter((u) => !u.startsWith("magpie.test/")), []);
          assert.equal(asked.filter((u) => u === "magpie.test/vendor/temml/temml.min.js").length, 1);
          assert.deepEqual(errors, []);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.locator("#modal .pm-detail").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `readme-math-${engine}-${lang}-${width}.png`) });
          }
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
