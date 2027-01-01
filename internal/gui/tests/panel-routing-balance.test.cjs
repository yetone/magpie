// Run with Node's test runner and Playwright on the module path; see README.md.
// The tray panel's Routing stage gave its agents half of what magpie
// leaves, so with short agents (Codex, Memory) their wires into magpie were
// about three times as long as magpie's wires out, while the providers'
// half cut "Remote Magpie (…)" at its bracket and the computer it goes to
// was never shown (Will, #feedback, after v0.1.5622). Now the agents'
// column is as wide as its widest agent (half at most), magpie stands one
// gap past it as the providers stand one gap past magpie, the providers
// get the rest, and a provider's name is kept whole while only the account
// beside it ellipsizes. The window's Routing stage is unchanged. At 380,
// 440 and 520px, in every language, in both engines. No backend: the API is
// faked here. MEASURE=1 prints the numbers; MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const at = (min) => new Date(now.getTime() - min * 60e3).toISOString();
const REMOTE = "Remote Magpie (Mac mini)";
const ACCOUNT = "will.wang.longer.account.name@example-company.com";
const remote = { id: "studio@will", provider: "studio", name: REMOTE, kind: "account", who: ACCOUNT, model: "gpt-6-sol" };
const claude = { id: "claude:a", provider: "claude", name: "Claude", kind: "account", who: "ann@example.com", model: "claude-opus-5" };
const ok = (w, min, extra = {}) => ({ id: w.id, model: w.model, start: at(min), done: true, status: 200, ms: 1500, ...extra });
const routes = [
  { id: 101, seq: 101, time: at(6), agent: "codex", model: "studio/gpt-6-sol", provider: "studio", order: [remote],
    tries: [ok(remote, 6)], done: true, status: 200, ms: 1500, tokens: 900 },
  { id: 102, seq: 102, time: at(3), agent: "memory", model: "claude/claude-opus-5", provider: "claude", order: [claude],
    tries: [ok(claude, 3)], done: true, status: 200, ms: 1500, tokens: 3000 },
];

function serve(lang) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }, { id: "memory", name: "Memory", path: "/test/memory.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 102, totals: { requests: 2, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType }).catch(() => {});
  };
}

// measure reads the stage: each node's box, magpie's, the wires' lengths
// across (an agent's from its node to magpie, an account's from magpie to
// its node), and the words of each provider's place that can be seen
function measure(s) {
  const b = s.getBoundingClientRect(), hub = s.querySelector(".ps-hub").getBoundingClientRect();
  // seen: the part of e's words not cut off by the box that clips them
  const seen = (e, clip) => {
    const c = clip.getBoundingClientRect(), r = document.createRange(), walk = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
    // a box cut short draws an ellipsis over its last letters
    let edge = c.right + 0.5;
    if (clip.scrollWidth > clip.clientWidth + 0.5) {
      const m = document.createElement("span");
      m.style.cssText = `position:absolute;visibility:hidden;white-space:pre;font:${getComputedStyle(clip).font}`;
      m.textContent = "\u2026";
      document.body.append(m);
      edge -= m.getBoundingClientRect().width;
      m.remove();
    }
    let out = "", cut = false;
    for (let n; (n = walk.nextNode());) {
      for (let i = 0; i < n.length; i++) {
        r.setStart(n, i); r.setEnd(n, i + 1);
        const x = r.getBoundingClientRect();
        // WebKit gives a letter under the ellipsis no width
        if ((!x.width && n.data[i].trim()) || x.right > edge) { cut = true; break; }
        out += n.data[i];
      }
      if (cut) break;
    }
    // an ellipsis is drawn over the last letters that fit
    return { text: out, cut: cut || clip.scrollWidth > clip.clientWidth + 0.5 };
  };
  const ag = [...s.querySelectorAll(".ps-ag")].map((n) => {
    const r = n.getBoundingClientRect();
    return { name: n.querySelector(".ps-name").textContent, left: r.left - b.left, right: r.right - b.left, wire: hub.left - r.right };
  });
  const dst = [...s.querySelectorAll(".ps-dst")].map((n) => {
    const r = n.getBoundingClientRect(), nm = n.querySelector(".ps-name"), sub = nm.querySelector("small");
    // the provider's own words: a part of their own, or the text before the account
    const own = nm.querySelector(".ps-of");
    const ownSeen = own ? seen(own, own) : seen(nm, nm);
    const ownText = own ? own.textContent : [...nm.childNodes].filter((x) => x.nodeType === 3).map((x) => x.data).join("");
    return {
      text: nm.textContent, own: ownText, left: r.left - b.left, right: r.right - b.left, wire: r.left - hub.right,
      ownWhole: own ? !ownSeen.cut : sub ? ownSeen.text.length > ownText.length : !ownSeen.cut,
      sub: sub ? { whole: sub.textContent, cut: sub.scrollWidth > sub.clientWidth + 0.5 || seen(nm, nm).text.length < nm.textContent.length } : null,
      seen: seen(nm, nm).text,
    };
  });
  return { width: b.width, pad: parseFloat(getComputedStyle(s).paddingLeft), hub: { left: hub.left - b.left, right: hub.right - b.left }, ag, dst };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    test(`${engine} ${lang}: the panel's magpie stands between the agents and the providers, whose names are kept`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const errors = [], pages = [];
      t.after(async () => {
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          for (const [name, p] of pages) if (!p.isClosed()) await p.locator(name.startsWith("panel") ? ".pr-stage" : ".rt-stage").first().screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${name}.png`) }).catch(() => {});
        }
        await browser.close();
      });
      const open = async (url, viewport, name) => {
        const page = await (await browser.newContext({ viewport, reducedMotion: "reduce" })).newPage();
        pages.push([name, page]);
        page.setDefaultTimeout(10000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        await page.goto(url);
        return page;
      };

      // the window's Routing page is as it was: its agent at its stage's
      // edge, and none of the panel's stage on it, wide and narrow
      for (const width of [1100, 420]) {
        const win = await open("http://magpie.test/?view=routing", { width, height: 760 }, `window-${width}`);
        await win.locator(".rt-stage .rt-src").first().waitFor();
        const w = await win.locator(".rt-stage").evaluate((s) => ({
          left: s.querySelector(".rt-src").getBoundingClientRect().left - s.getBoundingClientRect().left,
          cols: getComputedStyle(s).gridTemplateColumns,
          panel: s.querySelectorAll(".ps-node, .ps-of").length,
          // every box on the stage, to compare with older assets
          boxes: [...s.querySelectorAll("*")].map((e) => { const r = e.getBoundingClientRect(); return [Math.round(r.left), Math.round(r.top), Math.round(r.width), Math.round(r.height)].join(","); }).join(";"),
        }));
        if (process.env.MEASURE) console.log(`MEASURE ${engine} ${lang} window-${width} ${JSON.stringify(w)}`);
        // 2px in at 1100px, at the edge at 420px, before this as after
        assert(Math.abs(w.left - (width > 600 ? 2 : 0)) <= 1, `the window's agent starts ${w.left}px in at ${width}px`);
        assert.equal(w.panel, 0);
      }

      const seen = [];
      for (const width of [380, 440, 520]) {
        const page = await open("http://magpie.test/?mode=panel", { width, height: 640 }, `panel-${width}`);
        await page.locator('[data-ptab="routing"]').click();
        await page.locator(".pr-stage .ps-ag").nth(1).waitFor();
        await page.locator(".pr-stage .ps-dst").nth(1).waitFor();
        await page.waitForFunction(() => [...document.querySelectorAll(".pr-stage .ps-wire")].filter((w) => (w.getAttribute("d") || "").startsWith("M")).length === 4);
        const got = await page.locator(".pr-stage").evaluate(measure);
        if (process.env.MEASURE) console.log(`MEASURE ${engine} ${lang} ${width} ${JSON.stringify(got)}`);
        seen.push([width, got]);
      }
      for (const [width, got] of seen) {
        const what = `${width}px ${JSON.stringify(got)}`;
        assert.deepEqual(got.ag.map((a) => a.name).sort(), ["Codex", "Memory"], what);
        // the agents still start at the stage's inner edge (v0.1.5622)
        for (const a of got.ag) assert(Math.abs(a.left - got.pad) <= 1, `${a.name} starts ${a.left.toFixed(1)}px in: ${what}`);
        // the widest agent's wire is as long as the providers' (a pixel or two)
        const agWire = Math.min(...got.ag.map((a) => a.wire)), dstWire = Math.min(...got.dst.map((d) => d.wire));
        assert(Math.abs(agWire - dstWire) <= 2, `the agents' wire is ${agWire.toFixed(1)}px, the providers' ${dstWire.toFixed(1)}px: ${what}`);
        // and the shortest agent's no more than its name's width longer
        const span = (xs) => Math.max(...xs) - Math.min(...xs);
        assert(Math.max(...got.ag.map((a) => a.wire)) - agWire <= span(got.ag.map((a) => a.right)) + 1, what);
        // the providers start together, inside the stage
        assert(Math.abs(got.dst[0].left - got.dst[1].left) <= 1, what);
        for (const d of got.dst) assert(d.right <= got.width - got.pad + 1, `${d.own} runs past the stage: ${what}`);
        // a provider's name and computer are whole; only the account may be cut
        const far = got.dst.find((d) => d.own === REMOTE);
        assert(far, what);
        // at 440px (the panel's own width) and wider every name is whole;
        // narrower, a name is cut only once its account is gone
        for (const d of got.dst) {
          if (width >= 440) assert(d.ownWhole, `${d.own} is cut to "${d.seen}": ${what}`);
          else if (!d.ownWhole) assert(d.seen.length <= d.own.length, `${d.own} is cut to "${d.seen}" while its account shows: ${what}`);
        }
        assert.equal(far.sub.whole, ACCOUNT, what);
        if (width === 380) assert(far.sub.cut, `at 380px the account fits whole, so nothing shows it is the one cut: ${what}`);
      }

      assert.deepEqual(errors, []);
    });
  }
}
