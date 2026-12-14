// Run with Node's test runner and Playwright on the module path; see README.md.
// zhou on GitHub (#9455): switching to Routing, a group's edge is faint at
// first and grows more visible — it fades in as the page comes into sight,
// as if routing had just lit it. A wire is dashed and .45 while its account
// rests, and a rest ends by its time alone; the page draws only in sight
// (#302), so a rest that ran out while another page was shown took the
// wire's .45 away in the very draw that showed Routing again. That draw set
// the opacity the browser had out of sight, and .rt-wires path's
// transition: opacity .3s glided from it: the fade. The draw that brings
// the page back is now made with no transition (routing.css .settle), so
// the wire is painted as it is. A wire that changes while the page is in
// sight still glides, as it should. English, at 1100px; no backend, the API
// is faked here. MAGPIE_ASSETS points the page at an older asset tree, to
// watch this go red there; BROWSER narrows a run to one engine.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const iso = (ms) => new Date(ms).toISOString();
const now = Date.now();
const M = "deepseek-v4.1-flash";
// a group of three, its first member a provider that rests
const ark = { id: "volcengine", provider: "volcengine", name: "Volcengine Ark", kind: "provider", model: M, routing: "" };
const ent = { id: "dfm@hoob@gmail.com", provider: "dfm", name: "DF Model", kind: "account", who: "hoob@gmail.com", plan: "Enterprise", model: "dfmodel", routing: "", known: true, used: 0 };
const qwen = { id: "qwen-cn", provider: "qwen-cn", name: "Qwen (China)", kind: "provider", model: "vanchin/" + M, routing: "" };
const group = { id: M, ref: "auto/" + M, name: "DeepSeek-V4.1-Flash", routing: "order", auto: true, members: ["volcengine/" + M, "dfm/dfmodel", "qwen-cn/vanchin/" + M] };
// restUntil: when the first member's rest ends; the test moves it
const live = { restUntil: 0 };

function serve(lang) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data }).catch(() => {});
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "dsh", name: "DeepSeek Harness", path: "/test/dsh.json", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      const t = Date.now();
      const order = [live.restUntil > t ? { ...ark, rest: { key: "r-rate", why: "rate", until: iso(live.restUntil), status: 429, error: "" } } : ark, ent, qwen];
      return json({ mine: true, now: iso(t), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [{
        id: 1, seq: 1, time: iso(now - 3000), agent: "dsh", model: "auto/" + M, provider: "volcengine", order, group,
        tries: [{ id: ent.id, model: ent.model, start: iso(now - 3000), done: false }], done: false, status: 0, ms: 0,
      }] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/usage") return json({ calls: 0, input: 0, output: 0, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0, series: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return request.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    if (url.host !== "magpie.test") return request.fulfill({ status: 404, body: "" });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await request.fulfill({ body: await fs.readFile(file), contentType }); } catch { await request.fulfill({ status: 404, body: "" }); }
  };
}

// the sampler, run in the page: each frame until ms, every wire's opacity
// and whether its row rests, and whether the wires' layer is settling
const sampler = (ms) => new Promise((res) => {
  const at = performance.now(), frames = [];
  const look = (t) => {
    const layer = document.querySelector(".rt-wires");
    frames.push({ settle: !!layer?.classList.contains("settle"),
      wires: [...(layer?.querySelectorAll("path") || [])].map((p) => ({ o: Number(getComputedStyle(p).opacity), rest: p.classList.contains("rest") })) });
    if (t - at < ms) requestAnimationFrame(look); else res(frames);
  };
  requestAnimationFrame(look);
});
// the part-way opacities a wire was painted at: a transition's frames
const partway = (frames) => frames.flatMap((f) => f.wires.filter((w) => !w.rest && w.o > 0.45 && w.o < 1).map((w) => w.o));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a rest that ran out while Routing was out of sight doesn't fade its wire in`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const page = await browser.newPage({ viewport: { width: 1100, height: 900 } });
    page.setDefaultTimeout(10000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("en"));
    // the first member rests for a few seconds: its wire is dashed and .45
    const restUntil = Date.now() + 6000;
    live.restUntil = restUntil;
    await page.goto("http://magpie.test/?view=routing");
    await page.waitForFunction(() => [...document.querySelectorAll(".rt-wires path")].some((p) => p.classList.contains("rest")));
    // drawn faint: the wire took its .45 as it was drawn (it glides there
    // in sight, so wait for it to arrive)
    await page.waitForFunction(() => getComputedStyle([...document.querySelectorAll(".rt-wires path")].find((p) => p.classList.contains("rest"))).opacity === "0.45");

    // out of sight, and the rest runs out meanwhile: a hidden page draws
    // nothing, so its wire keeps the .45 it had. The rest ends by its time
    // alone — the trace read before it still names a time now past.
    await page.evaluate(() => document.querySelector('#nav button[data-view="usage"]').click());
    await page.waitForFunction(() => document.querySelector("#view-routing").hidden);
    await page.waitForTimeout(Math.max(0, restUntil - Date.now()) + 1500);
    assert.equal(await page.evaluate(() => [...document.querySelectorAll("#view-routing .rt-wires path")].filter((p) => p.classList.contains("rest")).length), 1, "the hidden page kept its wire as it was");

    // shown again: the wire is drawn as it is, with no fade in
    const shown = await page.evaluate(async ([src, ms]) => {
      const watch = eval(src);
      const w = watch(ms);
      document.querySelector('#nav button[data-view="routing"]').click();
      return w;
    }, [`(${sampler})`, 700]);
    assert(shown.length > 10, `the page drew ${shown.length} frames`);
    // the page's own fade is not the wire's: the wire is whole in the frame
    // it is first drawn without .rest, and at no part-way opacity after
    const firstWhole = shown.findIndex((f) => f.wires.some((w) => !w.rest));
    assert(firstWhole >= 0, "the wire is never drawn without its rest");
    assert.deepEqual(partway(shown), [], `the wire faded in: ${partway(shown).slice(0, 8).join(", ")}`);

    // in sight, a wire's own change still glides: a rest put on its wire and
    // taken off again fades it out to .45 and back, over routing.css's .3s
    const glide = await page.evaluate(async ([src, ms]) => {
      const watch = eval(src);
      const p = document.querySelector(".rt-wires path");
      p.classList.add("rest");
      await new Promise((r) => setTimeout(r, 450)); // out, all the way
      const w = watch(ms);
      p.classList.remove("rest");
      return w;
    }, [`(${sampler})`, 600]);
    const between = glide.flatMap((f) => f.wires.filter((w) => w.o > 0.45 && w.o < 1).map((w) => w.o));
    assert(between.length > 2, `a wire's change in sight didn't glide: ${between.join(", ")}`);
    assert.deepEqual(errors, []);
  });
}
