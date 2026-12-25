// Run with Node's test runner and Playwright on the module path; see README.md.
// The routing behind a Remote magpie, on the stage (enocxzlw on X: 我希望
// 这个图也能体现出 remote magpie 背后的路由): a routing group's member
// that is another magpie's group has that group hung under its seat, as a
// group in the group is: its name and routing, the group in it, each
// member with how many keys or accounts serve it, never whose; the one
// that answered there lit while the seat is. It is read once, not on every
// redraw; its heading folds it; a read that fails leaves the seat a leaf.
// Nothing spills out of the panel, no left-border accent. Every language,
// 980px and 420px wide, both engines; the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const iso = (ms) => new Date(ms).toISOString();
const now = Date.now();
const seat = { id: "office", provider: "office", name: "Office", preset: "remote-magpie", icon: "magpie", kind: "provider", model: "group/r", known: false, routing: "order" };
const local = { id: "ds", provider: "ds", name: "DeepSeek", kind: "provider", model: "deepseek-v4.1-flash", known: false, routing: "order" };
const route = {
  id: 7, seq: 7, time: iso(now - 2000), agent: "claude", model: "flash", provider: "group/flash", done: true, status: 200, ms: 900, tokens: 1500,
  order: [local, seat],
  tries: [
    { id: "ds", model: "deepseek-v4.1-flash", start: iso(now - 2000), done: true, ms: 50, status: 429, fail: "rate" },
    { id: "office", model: "group/r", start: iso(now - 1900), done: true, ms: 800, status: 200, remote: { model: "rk/m", route: 77, key: "a1b2c3d4e5" } },
  ],
};
// as the other magpie tells it (gateway remote_plan.go)
const plan = {
  id: "r", ref: "group/r", name: "R", routing: "order",
  subs: [{ id: "s", name: "S", routing: "rotate", in: "r" }],
  members: [
    { provider: "ra", name: "RA", model: "m", kind: "provider", n: 1, ready: 1 },
    { provider: "rk", name: "RK", model: "m", kind: "key", n: 2, ready: 2 },
    { provider: "rs", name: "RS", model: "n", kind: "provider", via: ["s"], n: 1, ready: 1 },
    { provider: "rz", name: "RZ", model: "z", fixed: "high", kind: "account", fallback: true, n: 3, ready: 0 },
  ],
};

function serve(lang, asked, mode) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 7, totals: { requests: 1, rerouted: 1, errors: 0 }, routes: [mode.route || route] });
    }
    if (url.pathname === "/api/gateway/remote-plan") {
      asked.push(Object.fromEntries(url.searchParams));
      if (mode.v === "error") return json({ error: "couldn't reach the remote magpie office.local:3425: dial tcp: connection refused" });
      return json({ plan: mode.plan || plan });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/quotas/history") return json([]);
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const keys = ["In order", "In turn", "{n} keys", "{n} accounts", "fallback", "{n} on", "Fold this group into one row", "Show what this group routes to"];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a Remote magpie's own routing hangs under its seat`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",")) {
      for (const width of [980, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const errors = [], asked = [], mode = { v: "" };
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, asked, mode));
            await page.goto("http://magpie.test/?view=routing");
            const say = (k, n) => page.evaluate(([l, k, n]) => { const s = (l !== "en" && I18N[l]?.[k]) || k; return s.replace("{n}", n); }, [lang, k, n]);
            if (["zh", "zh-TW", "ja", "de"].includes(lang)) {
              const missing = await page.evaluate(([l, keys]) => keys.filter((k) => !I18N[l]?.[k] || I18N[l][k] === k), [lang, keys]);
              assert.deepEqual(missing, [], `every string has its ${lang}`);
            }
            const far = page.locator(".rt-accts li.rt-far");
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far").length === 6);

            // read once, with the key the try went with
            assert.equal(asked.length, 1);
            assert.deepEqual({ ...asked[0], fresh: asked[0].fresh || "" }, { provider: "office", model: "group/r", key: "a1b2c3d4e5", fresh: "" });

            // its heading, the group in it, each member, in the group's order
            const lines = await far.evaluateAll((ls) => ls.map((l) => ({
              cls: l.className.replace(/\b(on|now|in)\b/g, "").trim().replace(/\s+/g, " "),
              d: +l.style.getPropertyValue("--depth"),
              text: [...l.children].map((c) => c.textContent.trim()).filter(Boolean).join(" | "),
            })));
            const seatLi = page.locator(".rt-accts li:not(.rt-far):not(.rt-sub)", { hasText: "Office" }).first();
            const d0 = +(await seatLi.evaluate((l) => l.style.getPropertyValue("--depth") || "0"));
            assert.deepEqual(lines, [
              { cls: "rt-sub rt-far rt-farhead open", d: d0 + 1, text: `R | group/r | ${await say("In order")}` },
              { cls: "rt-sub rt-far", d: d0 + 2, text: "RA | m" },
              { cls: "rt-sub rt-far", d: d0 + 2, text: `RK | m | ${await say("{n} keys", 2)}` },
              { cls: "rt-sub rt-far", d: d0 + 2, text: `S | ${await say("In turn")}` },
              { cls: "rt-sub rt-far", d: d0 + 3, text: "RS | n" },
              { cls: "rt-sub rt-far rest", d: d0 + 2, text: `RZ | z:high | ${await say("{n} accounts", 3)} | ${await say("fallback")}` },
            ]);
            // the member that answered there is lit, and the way down to it
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far.on").length === 2);
            assert.deepEqual(await page.locator(".rt-accts li.rt-far.on").evaluateAll((ls) => ls.map((l) => l.querySelector("b").textContent)), ["R", "RK"]);
            // the seat's lines start under it, and each wire is drawn
            const order = await page.evaluate(() => {
              const ls = [...document.querySelectorAll(".rt-accts li")];
              const s = ls.findIndex((l) => !l.classList.contains("rt-far") && !l.classList.contains("rt-sub") && l.textContent.includes("Office"));
              return ls.indexOf(document.querySelector(".rt-accts li.rt-far")) - s;
            });
            assert.equal(order, 1, "the lines hang right under the seat");

            // inside the panel, wrapped not spilled, no left-border accent
            const look = await page.evaluate(() => {
              const box = document.querySelector(".rt-accts").getBoundingClientRect();
              const ls = [...document.querySelectorAll(".rt-accts li.rt-far")];
              const out = ls.filter((e) => { const b = e.getBoundingClientRect(); return b.left < box.left - 0.5 || b.right > box.right + 0.5; }).map((e) => e.textContent);
              const border = ls.flatMap((e) => [e, ...e.querySelectorAll("*")]).map((e) => getComputedStyle(e).borderLeftWidth).filter((b) => parseFloat(b) > 1);
              return { out, border, doc: document.documentElement.scrollWidth <= innerWidth };
            });
            assert.deepEqual(look, { out: [], border: [], doc: true });
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-remote-plan.png`), fullPage: true });
            }

            // its heading folds it, as a group in the group folds, and moves nothing
            const head = far.first();
            assert.equal(await head.getAttribute("aria-expanded"), "true");
            assert.equal(await head.getAttribute("title"), await say("Fold this group into one row"));
            const top = await head.evaluate((e) => e.getBoundingClientRect().top);
            const scrolled = await page.evaluate(() => document.querySelector("#view-routing").scrollTop);
            await head.click();
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far").length === 1);
            assert.equal(await head.getAttribute("aria-expanded"), "false");
            assert.equal((await head.locator(".n").textContent()).trim(), await say("{n} on", 4));
            assert.equal(Math.round(await head.evaluate((e) => e.getBoundingClientRect().top)), Math.round(top), "folding it moved the page");
            assert.equal(await page.evaluate(() => document.querySelector("#view-routing").scrollTop), scrolled);
            // folded, what answered there is under it: it is lit
            assert.ok(await head.evaluate((e) => e.classList.contains("on")));
            await head.press("Enter");
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far").length === 6);
            // nothing read again on every redraw
            assert.equal(asked.length, 1, "the plan was read again on a redraw");
            assert.deepEqual(errors, []);

            // a read that fails: the seat is a leaf, as it was
            mode.v = "error";
            await page.reload();
            await page.waitForFunction(() => [...document.querySelectorAll(".rt-accts li")].some((l) => l.textContent.includes("Office")));
            // the read answered (the state, not a time), then a redraw past it
            for (let i = 0; i < 200 && asked.length < 2; i++) await page.evaluate(() => new Promise((r) => requestAnimationFrame(r)));
            assert.ok(asked.length >= 2, "the failed read was never asked");
            await page.evaluate(() => new Promise((r) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(r)), 0)));
            assert.equal(await far.count(), 0, "a failed read drew lines");
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

// What rests there is told where the key may see that magpie's usage
// (#6211: 完全显示我 studio 的路由): why a member with none ready waits and
// until when, in the words a row resting here has, or that it is at its
// cap; of one with some of its accounts resting, how many. A rest that is
// past is no longer said, and the plan is read again for it.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: what rests behind a Remote magpie is said`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of (process.env.LANGS || "en,zh,zh-TW,ja,de,ko").split(",")) {
      for (const width of [1280, 420]) {
        await t.test(`${lang} at ${width}px`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          try {
            const page = await ctx.newPage();
            page.setDefaultTimeout(5000);
            page.setDefaultNavigationTimeout(60000);
            const soon = iso(Date.now() + 2 * 3600e3 + 30e3), errors = [], asked = [];
            const mode = { v: "", plan: { ...plan, rests: true, members: [
              { provider: "rk", name: "RK", model: "m", kind: "account", n: 3, ready: 2, resting: 1 },
              { provider: "ra", name: "RA", model: "m", kind: "provider", n: 1, ready: 0, resting: 1, rest: { why: "rate", status: 429, until: soon } },
              { provider: "rs", name: "RS", model: "n", kind: "provider", via: ["s"], n: 1, ready: 0, resting: 1, rest: { why: "quota", cap: true, until: soon } },
              { provider: "rz", name: "RZ", model: "z", kind: "account", fallback: true, n: 1, ready: 0, resting: 1, rest: { why: "rate", status: 429, until: iso(Date.now() - 60e3) } },
            ] } };
            page.on("pageerror", (e) => errors.push(e.message));
            await page.route("**/*", serve(lang, asked, mode));
            await page.goto("http://magpie.test/?view=routing");
            const say = (k, n) => page.evaluate(([l, k, n]) => ((l !== "en" && I18N[l]?.[k]) || k).replace("{n}", n), [lang, k, n]);
            const far = page.locator(".rt-accts li.rt-far:not(.rt-farhead)");
            await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far em")[1]?.textContent);
            const said = Object.fromEntries(await far.evaluateAll((ls) => ls.map((l) => [l.querySelector("b").textContent, [l.querySelector(".n")?.textContent.trim(), l.querySelector("em")?.textContent.trim()]])));
            assert.deepEqual(said.RK, [`${await say("{n} accounts", 3)} · ${await say("{n} resting", 1)}`, ""]);
            assert.match(said.RA[1], /2/, "RA is said to be back in two hours");
            assert.match(said.RS[1], /2/, "RS is said to be back in two hours");
            assert.ok(said.RS[1].startsWith(await say("at its usage cap")), said.RS[1]);
            assert.ok(!said.RA[1].startsWith(await say("at its usage cap")) && said.RA[1].length > 4, said.RA[1]);
            assert.equal(said.RZ[1], "", "a rest that is past is still said");
            // read again for the one that is past, not on every redraw
            // (ten seconds on, so seen once)
            if (lang === (process.env.LANGS || "en").split(",")[0] && width === 1280) {
              for (let i = 0; i < 240 && asked.length < 2; i++) await page.waitForTimeout(250);
              assert.ok(asked.length === 2 && asked[1].fresh === "1", JSON.stringify(asked));
            }

            const look = await page.evaluate(() => {
              const box = document.querySelector(".rt-accts").getBoundingClientRect(), ls = [...document.querySelectorAll(".rt-accts li.rt-far")];
              const past = (e) => { const b = e.getBoundingClientRect(); return b.width > 0 && (b.left < box.left - 0.5 || b.right > box.right + 0.5); };
              return {
                out: ls.flatMap((l) => [l, ...l.children]).filter(past).map((e) => e.textContent),
                cut: ls.map((l) => l.querySelector("em")).filter((e) => e?.textContent && e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent),
                empty: ls.map((l) => l.querySelector("em")).filter((e) => e && !e.textContent && e.getBoundingClientRect().height > 0).length,
                doc: document.documentElement.scrollWidth <= innerWidth,
              };
            });
            assert.deepEqual(look, { out: [], cut: [], empty: 0, doc: true });
            if (process.env.ARTIFACT_DIR) {
              await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
              await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-remote-rests.png`), fullPage: true });
            }
            assert.deepEqual(errors, []);
          } finally {
            await ctx.close();
          }
        });
      }
    }
  });
}

// A provider with no name of its own there is called what it is, in this
// page's language (usageapi.StagePlan, with an id made up for it), and is
// lit all the same when it answered: the reply says the id it has there.
// With two that could be the one, neither is.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a custom provider behind a Remote magpie`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const [, office] = route.tries;
    const answered = { ...route, tries: [route.tries[0], { ...office, remote: { ...office.remote, model: "10-0-0-5/m" } }] };
    const custom = (id, more) => ({ provider: "custom-" + id, name: "Custom provider", custom: true, model: "m", kind: "provider", n: 1, ready: 1, ...more });
    const ra = plan.members[0];
    for (const [what, members, lit] of [
      ["one with the model", [ra, custom("1a2b"), custom("3c4d", { model: "n" })], ["R", 2]],
      ["two with it", [ra, custom("1a2b"), custom("3c4d")], null],
      ["none with it", [ra, custom("3c4d", { model: "n" })], null],
    ]) {
      await t.test(what, async () => {
        const ctx = await browser.newContext({ viewport: { width: 980, height: 900 }, reducedMotion: "reduce" });
        try {
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], asked = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve("zh", asked, { v: "", route: answered, plan: { ...plan, subs: [], members } }));
          await page.goto("http://magpie.test/?view=routing");
          await page.waitForFunction((n) => document.querySelectorAll(".rt-accts li.rt-far").length === n, members.length + 1);
          const far = page.locator(".rt-accts li.rt-far");
          assert.deepEqual(await far.evaluateAll((ls) => ls.map((l) => l.querySelector("b").textContent)), ["R", ...members.map((m) => (m.custom ? "自定义供应商" : m.name))]);
          if (lit) await page.waitForFunction(() => document.querySelectorAll(".rt-accts li.rt-far.on").length === 2);
          else await page.evaluate(() => new Promise((r) => setTimeout(() => requestAnimationFrame(() => requestAnimationFrame(r)), 0)));
          assert.deepEqual(await far.evaluateAll((ls) => ls.flatMap((l, i) => (l.classList.contains("on") ? [i] : []))), lit ? [0, lit[1]] : []);
          assert.deepEqual(errors, []);
        } finally {
          await ctx.close();
        }
      });
    }
  });
}
