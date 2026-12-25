// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing page says why the first went first for an image, video,
// embedding, rerank or audio request by what orders those (cheez_ai on X,
// #11426): Least used first by the requests, not "the fewest tokens — 0";
// Speed first by the listed order, as nothing times them, not "its answer
// measures it"; Cheapest first and Free, then cheapest by the price of an
// image, a second and the like, and by the listed order when the prices
// aren't of one unit. A Skydive session's accounts go by their plans. A
// chat's lines are as before.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const now = new Date();
const ago = (minutes) => new Date(now.getTime() - minutes * 60e3).toISOString();
const ahead = (hours) => new Date(now.getTime() - 60e3 + hours * 36e5).toISOString(); // from the request, made a minute ago

const seat = (id, more) => ({ id, provider: id, name: "Relay " + id.toUpperCase(), kind: "key", model: "m-1", ...more });
// a group of two, a and b, on routing
const two = (routing, a, b, more) => ({ group: { id: "g", name: "Daily", routing }, order: [seat("a", { routing, ...a }), seat("b", { routing, ...b })], ...more });
const image = (each) => ({ price: { input: 0, output: 0, unit: "image", each } });
const text = (input, output) => ({ price: { input, output } });
const media = { media: true };
// one more, whose price nobody knows: it goes last, and is no other unit
const unknown = (scene, routing) => ({ ...scene, order: [...scene.order, seat("c", { routing })] });

const scenes = {
  usage: two("usage", { calls: 2.2 }, { calls: 7 }, media),
  none: two("usage", { calls: 0 }, { calls: 7 }, media),
  usageChat: two("usage", { tokens: 0 }, { tokens: 900 }),
  fast: two("fast", {}, {}, media),
  fastRests: { ...two("fast", {}, {}, media), order: [seat("a", { routing: "fast" }), seat("b", { routing: "fast", rest: { until: ahead(1) } })] },
  fastChat: two("fast", {}, {}),
  cheap: two("cheap", image(.04), image(.08), media),
  cheapFree: two("cheap", { price: { input: 0, output: 0, free: true } }, image(.08), media),
  cheapUnits: two("cheap", image(.04), text(5, 40), media),
  cheapUnknown: unknown(two("cheap", image(.04), image(.08), media), "cheap"),
  cheapNone: two("cheap", {}, {}, media),
  cheapChat: two("cheap", text(1, 4), text(5, 40)),
  freeCheap: two("free-cheap", image(.04), image(.08), media),
  freeCheapTie: two("free-cheap", { ...image(.04), expires: ahead(5) }, { ...image(.04), expires: ahead(50) }, media),
  freeCheapSoon: two("free-cheap", { ...image(.04), expires: ahead(5) }, text(5, 40), media),
  freeCheapUnknown: unknown(two("free-cheap", image(.04), image(.08), media), "free-cheap"),
  freeCheapUnits: two("free-cheap", image(.04), text(5, 40), media),
  skydive: { skydive: true, order: [seat("codex", { kind: "account", agent: "codex", who: "me@example.com" }), seat("codex@b", { provider: "codex", kind: "account", agent: "codex", who: "b@example.com" })] },
};

function serve(lang, scene) {
  const s = scenes[scene];
  const route = {
    id: 1, seq: 1, time: ago(1), agent: "codex", model: s.group ? "group/g" : s.order[0].model, provider: s.order[0].provider, done: true, status: 200, ms: 900,
    ...s,
    tries: [{ id: s.order[0].id, model: s.order[0].model, start: ago(1), done: true, status: 200, ms: 900 }],
  };
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [route] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, scene, width = 1100) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.route("**/*", serve(lang, scene));
  await page.goto("http://magpie.test/?view=routing");
  // the one request is opened already; below the fold at 440px, WebKit
  // never finds it still enough to click
  const req = page.locator(".rt-req").first();
  await req.waitFor();
  if (await req.getAttribute("aria-pressed") !== "true") await req.click();
  await page.locator(".rt-steps li.why").first().waitFor();
  // each row's state is filled on the next frame, after the story
  await page.waitForFunction(() => [...document.querySelectorAll("li")].filter((li) => li.querySelector(".who")).every((li) => li.querySelector("em")?.textContent.trim()));
  // what a string says in lang, its {names} filled in
  const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
    const s = (lang !== "en" && I18N[lang]?.[key]) || key;
    return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
  }, [lang, key, vars]);
  const row = (who) => page.locator("li", { has: page.locator(".who", { hasText: who }) }).first();
  return { page, errors, say, row, why: () => page.locator(".rt-steps li.why").first().textContent() };
}

const A = "Relay A";
const h = (say, n) => say("{n} h", { n: String(n) });
// what each scene says
const wants = {
  usage: (say) => say("Least used first: {who} took the fewest requests lately — {n}.", { who: A, n: 2 }),
  none: (say) => say("Least used first: {who} took the fewest requests lately — {n}.", { who: A, n: 0 }),
  usageChat: (say) => say("Least used first: {who} served the fewest tokens lately — {n}.", { who: A, n: 0 }),
  fast: (say) => say("Speed first: these models' speed isn't measured, so they keep the listed order: {who} first.", { who: A }),
  fastRests: async (say) => await say("With {rested} resting after a failure, {who} goes first: ", { rested: "Relay B", who: A }) + await say("the others go in their order."),
  fastChat: (say) => say("Speed first: none has answered {model} lately, so {who}, first in the list, goes first and its answer measures it.", { who: A, model: "m-1" }),
  cheap: async (say) => say("Cheapest first: {model} costs least on {who} now — {price}.", { who: A, model: "m-1", price: await say("{p} an image", { p: "$0.040" }) }),
  cheapFree: async (say) => say("Cheapest first: {model} costs least on {who} now — {price}.", { who: A, model: "m-1", price: await say("free") }),
  cheapUnits: (say) => say("Cheapest first: the prices are in different units, so they keep the listed order: {who} first.", { who: A }),
  cheapUnknown: (say) => wants.cheap(say),
  cheapNone: (say) => say("Cheapest first: no price is known for {model} on {who}, so it goes in its listed place after every one that has a price.", { who: A, model: "m-1" }),
  cheapChat: async (say) => say("Cheapest first: {model} costs least on {who} now — {price}.", { who: A, model: "m-1", price: await say("{in} in, {out} out a million tokens", { in: "$1.00", out: "$4.00" }) }),
  freeCheap: async (say) => say("Free, then cheapest: no free one has quota left, so {model} on {who}, which costs least now, is next — {price}.", { who: A, model: "m-1", price: await say("{p} an image", { p: "$0.040" }) }),
  freeCheapUnknown: (say) => wants.freeCheap(say),
  freeCheapTie: async (say) => say("Free, then cheapest: no free one has quota left; {model} costs least on {who} now — {price} — and of those that cost as much its quota is lost soonest, in {d}.", { who: A, model: "m-1", price: await say("{p} an image", { p: "$0.040" }), d: await h(say, 5) }),
  freeCheapSoon: async (say) => say("Free, then cheapest: no free one has quota left and the prices are in different units, so {who}, whose quota is lost soonest, in {d}, is next.", { who: A, d: await h(say, 5) }),
  freeCheapUnits: (say) => say("Free, then cheapest: no free one has quota left and the prices are in different units, so they keep the listed order: {who} first.", { who: A }),
  skydive: (say) => say("{who} goes first: a Skydive session asks the accounts whose plan has Skydive first, Pro before Business and Enterprise, then by routing.", { who: "me@example.com" }),
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const scene of Object.keys(wants)) {
    test(`${engine}: ${scene} is told by what ordered it`, async (t) => {
      const { errors, say, why } = await open(t, engine, "en", scene);
      assert.equal((await why()).trim(), (await wants[scene](say)).trim());
      assert.deepEqual(errors, []);
    });
  }
  // every language has the new lines, and they fit a narrow window
  for (const lang of ["zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang} 440px: the new lines are translated`, async (t) => {
      for (const scene of ["usage", "fast", "cheapUnits", "freeCheapSoon", "freeCheapUnits", "skydive"]) {
        const { page, errors, say, why } = await open(t, engine, lang, scene, 440);
        const want = (await wants[scene](say)).trim();
        assert.equal((await why()).trim(), want);
        assert.notEqual(want, (await wants[scene](async (k, v = {}) => k.replace(/\{(\w+)\}/g, (_, x) => v[x] ?? `{${x}}`))).trim(), `${scene} isn't translated`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "the page scrolls sideways");
        assert.deepEqual(errors, []);
        await page.context().browser().close();
      }
    });
  }
}
