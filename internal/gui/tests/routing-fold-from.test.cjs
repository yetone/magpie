// Run with Node's test runner and Playwright on the module path; see README.md.
// From how many accounts a provider's accounts fold is the reader's to
// pick (enocxzlw on X: with many providers, even two accounts read
// cleaner folded). Expand's last item, Fold accounts from, shows the count
// in use (6 accounts, as before, until picked) and opens a menu of 2 to 6
// accounts and Never. Picking 2 folds every provider's accounts, two or
// more, on the stage and in Accounts and keys; Never leaves them open;
// either sets Automatic and is kept across a reload, and before a pick the
// page is as it was. In Chromium and WebKit, in every language, at 1100
// and 420 wide; no backend, the API is faked here. MAGPIE_ASSETS selects
// older assets to see it fail; BROWSER, LANGS and WIDTHS narrow a run and
// ARTIFACT_DIR keeps a screenshot of each.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach, recordNavigationErrors } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const now = new Date();
const ago = (s) => new Date(now.getTime() - s * 1e3).toISOString();
// a rest runs from when the test builds it, not from when the file loaded:
// under load the webkit half runs minutes after, past a 3-minute rest
const ahead = (m) => new Date(Date.now() + m * 60e3).toISOString();
const M = "gpt-6";
const rest = (k) => ({ why: "rate", until: ahead(3), key: k, for: 180e9 });
const acct = (p, name, user, extra = {}) => ({ id: `${p}@${user}`, provider: p, name, who: user, kind: "account", model: M, plan: "Pro", ...extra });
// the group: a group in it of eight ChatGPT accounts, then a team of
// three accounts, a provider of seven and one key
const pool = Array.from({ length: 8 }, (_, i) => `p${i + 1}@x.test`);
const big = Array.from({ length: 7 }, (_, i) => `b${i + 1}@x.test`);
const team = ["t1@x.test", "t2@x.test", "t3@x.test"];
const duo = ["d1@x.test", "d2@x.test"];
const order = (resting = ["p2@x.test"]) => [
  ...pool.map((u) => acct("chatgpt", "ChatGPT", u, { via: ["pool"], ...(resting.includes(u) ? { rest: rest(`chatgpt@${u}`) } : {}) })),
  ...team.map((u) => acct("team", "Team", u)),
  ...big.map((u) => acct("big", "Big", u)),
  ...duo.map((u) => acct("duo", "Duo", u)),
  { id: "solo#s1", provider: "solo", name: "Solo", who: "solo-1", kind: "key", model: M },
];
const group = { id: "main", name: "Main", routing: "", members: ["chatgpt/" + M, "team/" + M, "big/" + M, "duo/" + M, "solo/" + M],
  subs: [{ id: "pool", name: "Pool", routing: "order", in: "main" }], via: ["pool", "", "", "", ""] };
const route = (id, tries, extra = {}) => ({ id, seq: id, time: ago(60 - id), agent: "codex", model: "main", provider: "chatgpt", done: tries.every((x) => x.done),
  status: 200, ms: 900, tokens: 1200, group, order: order(), tries, ...extra });
const first = route(1, [{ id: "chatgpt@p1@x.test", model: M, start: ago(59), done: true, status: 200, ms: 900 }]);

function serve(lang, live) {
  return async (request) => {
    const url = new URL(request.request().url());
    const json = (data) => request.fulfill({ json: data });
    if (url.pathname === "/boot.js") return request.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return request.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/config.toml", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) {
        if (live.queued.length) return json(live.queued.shift());
        live.pending.push(request);
        return;
      }
      return json({ mine: true, now: now.toISOString(), seq: 1, totals: { requests: 1, rerouted: 0, errors: 0 }, routes: [first] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await request.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width = 1100) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  // tall enough for the whole stage open, at 420 too: a route too tall for
  // the window starts folded (routing-big-group-fold.test.cjs), and here
  // it is the accounts' folds that are tested
  const page = await browser.newPage({ viewport: { width, height: 1800 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  // WebKit reports a read a reload cuts off as a page error even when the
  // page catches it (the savings read on the Routing page; #8841 is the class)
  recordNavigationErrors(page, engine, errors);
  const live = { pending: [], queued: [], seq: 1 };
  await page.route("**/*", serve(lang, live));
  const ready = async () => {
    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-accts li.rt-sub").first().waitFor();
    // drawn once the route has been read: the row that answered it is lit
    // (a fold of accounts all free to take requests says nothing beside
    // its count, chen on Discord)
    await page.waitForFunction(() => document.querySelector(".rt-accts li.on"));
  };
  await ready();
  const send = (...routes) => {
    const d = { mine: true, now: new Date().toISOString(), seq: ++live.seq, totals: { requests: live.seq }, routes };
    const r = live.pending.shift();
    if (r) r.fulfill({ json: d }); else live.queued.push(d);
  };
  const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
    const s = (lang !== "en" && I18N[lang]?.[key]) || key;
    return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
  }, [lang, key, vars]);
  const sub = page.locator(".rt-accts li.rt-sub");
  const fold = (name) => page.locator(".rt-accts li.rt-fold", { has: page.locator(".who", { hasText: new RegExp(`^${name}$`) }) });
  // what the stage lists, top to bottom: a group in the group's heading,
  // a fold (+ open or - folded), or an account's or key's row
  const names = () => page.locator(".rt-accts > li").evaluateAll((lis) => lis.map((li) => li.classList.contains("rt-sub") ? "sub:" + li.querySelector("b").textContent + (li.classList.contains("open") ? "+" : "-")
    : li.classList.contains("rt-fold") ? "fold:" + li.querySelector(".who").textContent + (li.classList.contains("open") ? "+" : "-") : li.querySelector(".who")?.textContent));
  const viewTop = () => page.evaluate(() => document.querySelector("#view-routing").scrollTop);
  return { page, errors, send, say, sub, fold, names, ready, viewTop };
}

const spills = (page, sel) => page.locator(sel).evaluateAll((els) => els.filter((e) => !e.hidden && e.offsetParent && (e.scrollWidth > e.clientWidth + 1 || e.getBoundingClientRect().right > document.documentElement.clientWidth))
  .map((e) => e.className + ": " + e.textContent.trim().slice(0, 60)));

// Accounts and keys, top to bottom: a provider's sum of its accounts or
// keys (+ open, - folded), or an account's or key's own row
const acts = (page) => page.locator(".rt-acts .rt-act").evaluateAll((rs) => rs.filter((r) => r.offsetParent).map((r) => r.classList.contains("rt-keys")
  ? "sum:" + r.querySelector(".nm b").textContent + (r.getAttribute("aria-expanded") === "true" ? "+" : "-") : "row"));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : ["en", "zh", "zh-TW", "ja", "de"])) {
    for (const width of (process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420])) {
      test(`${engine} ${lang} ${width}: Fold accounts from folds a provider's accounts from the count picked, kept across a reload`, async (t) => {
        const { page, errors, say, names, ready } = await open(t, engine, lang, width);
        const n = (k) => say("{n} accounts", { n: k });
        const shot = async (name) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}.png`) });
        };
        // as before any pick: Team's three open under their fold, Big's
        // seven folded, Duo's two each in its row
        const auto = ["sub:Pool-", "fold:Team+", ...team, "fold:Big-", ...duo, "solo-1"];
        assert.deepEqual(await names(), auto);
        const autoActs = await acts(page);
        assert.ok(autoActs.includes(`sum:${await n(3)}+`) && autoActs.includes(`sum:${await n(7)}-`) && !autoActs.includes(`sum:${await n(2)}-`), autoActs.join(" "));
        const menu = page.locator(".proto-menu.rt-depth-menu");
        const expand = async () => {
          await page.locator("#rtDepth").click();
          await menu.waitFor();
          const item = menu.locator(".pm-item.rt-foldat");
          assert.equal(await item.locator(".pm-name").textContent(), await say("Fold accounts from"));
          assert.equal(await item.getAttribute("role"), "menuitem");
          assert.equal(await item.getAttribute("aria-haspopup"), "menu");
          assert.equal(await item.getAttribute("aria-checked"), null);
          // the menu's other items are as they were, Fold accounts from last
          assert.deepEqual(await menu.locator(".pm-name").allTextContents(), [await say("Automatic"), await say("Models"), await say("Accounts"), await say("Bars show the shortest window"), await say("Fold accounts from")]);
          const box = await menu.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width, `menu at ${box.x}+${box.width}`);
          return item;
        };
        const pick = async (count) => {
          const item = await expand();
          await shot("expand");
          await item.click();
          // its own menu, at Expand, the count in use ticked
          await page.waitForFunction(() => document.querySelector(".proto-menu.rt-foldat-menu"));
          const sub = page.locator(".proto-menu.rt-foldat-menu");
          assert.equal(await sub.locator(".pm-head").textContent(), await say("Fold accounts from"));
          assert.deepEqual(await sub.locator(".pm-name").allTextContents(), [await n(2), await n(3), await n(4), await n(5), await n(6), await say("Never")]);
          assert.equal(await page.locator(".proto-menu").count(), 1);
          const box = await sub.boundingBox();
          assert.ok(box.x >= 0 && box.x + box.width <= width, `menu at ${box.x}+${box.width}`);
          await shot("fold-from-" + count);
          const name = count === "never" ? await say("Never") : await n(count);
          await sub.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) }).click();
          await sub.waitFor({ state: "detached" });
        };
        const note = async () => {
          const item = await expand();
          const s = await item.locator(".pm-note").textContent();
          await page.keyboard.press("Escape");
          await menu.waitFor({ state: "detached" });
          return s;
        };
        assert.equal(await note(), await n(6));
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingFoldAt")), null);

        // two: every provider's accounts, two or more, fold, Duo's too
        const two = ["sub:Pool-", "fold:Team-", "fold:Big-", "fold:Duo-", "solo-1"];
        await pick(2);
        await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li").length === n, two.length);
        assert.deepEqual(await names(), two);
        const twoActs = async () => {
          const a = await acts(page);
          for (const k of [2, 3, 7, 8]) assert.ok(a.includes(`sum:${await n(k)}-`), `${k}: ${a.join(" ")}`);
          assert.ok(!a.some((x) => x.endsWith("+")), a.join(" "));
        };
        await twoActs();
        await shot("two");
        await ready();
        assert.deepEqual(await names(), two);
        await twoActs();
        assert.equal(await note(), await n(2));
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingFoldAt")), "2");

        // picked while Models is in use, it sets Automatic: Never leaves
        // every provider's accounts open, the group in the group as before
        await page.locator("#rtDepth").click();
        await menu.locator(".pm-item", { has: page.locator(".pm-name", { hasText: new RegExp(`^${await say("Models")}$`) }) }).click();
        await page.waitForFunction(() => document.querySelector(".rt-accts > li.rt-sub.open"));
        const never = ["sub:Pool-", "fold:Team+", ...team, "fold:Big+", ...big, ...duo, "solo-1"];
        await pick("never");
        await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li").length === n, never.length);
        assert.deepEqual(await names(), never);
        const neverActs = await acts(page);
        assert.ok(!neverActs.some((x) => x.endsWith("-")), neverActs.join(" "));
        await ready();
        assert.deepEqual(await names(), never);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingDepth")), null);
        await page.locator("#rtDepth").click();
        assert.equal(await menu.locator(".pm-item.on .pm-name").textContent(), await say("Automatic"));
        await page.keyboard.press("Escape");
        await menu.waitFor({ state: "detached" });

        // six, as before any pick, and kept as picked
        await pick(6);
        await page.waitForFunction((n) => document.querySelectorAll(".rt-accts > li").length === n, auto.length);
        assert.deepEqual(await names(), auto);
        assert.equal(await page.evaluate(() => localStorage.getItem("magpie.routingFoldAt")), "6");
        assert.deepEqual(await spills(page, ".rt-toprow > *"), []);
        assert.deepEqual(errors, []);
      });
    }
  }
}
