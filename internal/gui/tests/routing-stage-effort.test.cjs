// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing stage's agent node says the effort beside its model
// (aodlaodl261224 on X: "模型推理强度能不能加上"): the level its last try
// was sent at, else the one it asked for, after the model, which gives way
// to it short of room; on hover, how that level came to be. A node naming
// its folders says no effort, and a request with none says nothing more.
// In every language, Chromium and WebKit, at 1100 and 420. No backend: the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function fixture() {
  const now = Date.now(), at = (s) => new Date(now - s * 1000).toISOString();
  const seat = { id: "relay", provider: "relay", name: "Relay", who: "team", kind: "key", model: "m1" };
  const req = (id, agent, model, ago, tryExtra, extra = {}) => ({ id, seq: id, time: at(ago), agent, session: "s-" + agent,
    model, provider: "relay", order: [seat], tries: [{ id: seat.id, model: "m1", start: at(ago), done: true, status: 200, ms: 500, ...tryExtra }],
    done: true, status: 200, ms: 500, tokens: 1000, ...extra });
  return [
    // as asked
    req(1, "claude", "relay/m1", 3, { effort: "high" }, { effort: "high" }),
    // a group's member fixed at its own level
    req(2, "codex", "relay/a-model-name-long-enough-to-be-cut-on-a-narrow-window", 2, { effort: "low", fixed: true }, { effort: "xhigh" }),
    // no effort at all
    req(3, "pi", "relay/m1", 1, {}),
  ];
}

function serve(lang, routes) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "claude", name: "Claude Code", fields: [] }, { id: "codex", name: "Codex", fields: [] }, { id: "pi", name: "Pi", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.has("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// the hover lines as the plugin's i18n.js has them
const words = {
  en: { asked: "high reasoning, as Claude Code asked", fixed: "low reasoning, fixed on this model in the group; Codex asked for xhigh" },
  zh: { asked: "high 推理强度，按 Claude Code 的要求", fixed: "low 推理强度，路由组为此模型固定；Codex 原要求 xhigh" },
  "zh-TW": { asked: "high 推理強度，按 Claude Code 的要求", fixed: "low 推理強度，路由組為此模型固定；Codex 原要求 xhigh" },
  ja: { asked: "high の推論（Claude Code の指定どおり）", fixed: "low の推論、グループでこのモデルに固定。Codex の指定は xhigh" },
  de: { asked: "high Reasoning, wie von Claude Code verlangt", fixed: "low Reasoning, in der Gruppe für dieses Modell festgelegt; Codex verlangte xhigh" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: the stage's agent says its effort beside its model`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const w = words[lang], errors = [];
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, fixture()));
        await page.goto("http://magpie.test/?view=routing");
        await page.locator(".rt-src").nth(2).waitFor();
        await page.waitForFunction(() => document.querySelectorAll(".rt-src small .m").length === 3 && [...document.querySelectorAll(".rt-src small .m")].every((e) => e.textContent));
        const nodes = await page.locator(".rt-src").evaluateAll((es) => es.map((e) => {
          const s = e.querySelector("small"), m = s.querySelector(".m"), ef = s.querySelector(".ef"), box = ef.getBoundingClientRect(), sb = s.getBoundingClientRect();
          return { name: e.querySelector("b").textContent, model: m.textContent, effort: ef.textContent, shown: getComputedStyle(ef).display !== "none" && box.width > 0,
            whole: ef.scrollWidth <= ef.clientWidth + 1, inside: box.left >= sb.left - 1 && box.right <= sb.right + 1, line: s.scrollWidth <= s.clientWidth + 1, title: e.title };
        }));
        const of = (name) => nodes.find((n) => n.name === name) || assert.fail(`no node ${name}: ${JSON.stringify(nodes)}`);
        const claude = of("Claude Code"), codex = of("Codex"), pi = of("Pi");
        assert.equal(claude.model, "relay/m1");
        assert.equal(claude.effort, "high");
        assert.ok(claude.shown && claude.whole && claude.inside, JSON.stringify(claude));
        assert.ok(claude.title.split("\n").includes(w.asked), claude.title);
        // the level sent, never cut by the model's ellipsis
        assert.equal(codex.effort, "low");
        assert.ok(codex.shown && codex.whole && codex.inside, JSON.stringify(codex));
        assert.ok(codex.title.split("\n").includes(w.fixed), codex.title);
        // none asked or sent: the model alone, its title as before
        assert.equal(pi.effort, "");
        assert.equal(pi.shown, false);
        assert.equal(pi.title.split("\n").at(-1), "relay/m1", pi.title);
        for (const n of nodes) assert.ok(n.line, `${n.name}'s small line overflows: ${JSON.stringify(n)}`);

        const fit = await page.evaluate(() => ({ client: document.documentElement.clientWidth, scroll: document.documentElement.scrollWidth }));
        assert(fit.scroll <= fit.client + 1, `the page overflows at ${width}: ${JSON.stringify(fit)}`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-stage-effort.png`) });
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}
