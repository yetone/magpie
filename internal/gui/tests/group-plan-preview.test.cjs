// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's editor previews where requests would go now under the routing
// picked (humorce on Discord, as the homepage's routing diagram draws
// it): under the routing picker, the members' keys and accounts in the
// order the gateway's own dry plan gives (POST groups/plan), each with the
// one thing that put it there — its price, its turn, its share, its
// usage — and those that can't take a request after them, saying why.
// Picking another routing asks again, once; one the request decides says
// so instead of an order. At 420px and 1024px, in every language,
// Chromium and WebKit. At 420px the routing's segments sit below the
// window: the reader wheels them into sight (reach), since the page puts
// back a scroll that isn't theirs (#10109).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { reach } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/big", name: "big", provider: "a", providerName: "Alpha", icon: "generic", context: 1000000 },
  { id: "b/small", name: "small", provider: "b", providerName: "Beta", icon: "generic", context: 128000 },
];
const members = models.map((m) => m.id);
const later = (h) => new Date(Date.now() + h * 3600000).toISOString();
const BIG = { member: "a/big", id: "a", provider: "a", name: "Alpha", kind: "provider", model: "big" };
const SMALL = { member: "b/small", id: "b", provider: "b", name: "Beta", kind: "provider", model: "small" };
// what the gateway's PlanGroup answers for each routing
const PLANS = {
  cheap: { routing: "cheap", rows: [{ ...SMALL, price: { input: 0.5, output: 1 } }, { ...BIG, price: { input: 3, output: 15 } }],
    out: [{ ...BIG, id: "a2", rest: { why: "rate" } }, { ...SMALL, id: "b2", paused: true }] },
  rotate: { routing: "rotate", rows: [BIG, SMALL] },
  weight: { routing: "weight", rows: [{ ...SMALL, share: 0.75 }, { ...BIG, share: 0.25 }] },
  fit: { routing: "fit", depends: "fit", rows: [{ ...SMALL, window: 128000 }, { ...BIG, window: 1000000 }] },
  "": { routing: "", rows: [{ ...SMALL, known: true, used: 20, renews: [later(3)] }, { ...BIG, known: true, used: 70 }] },
  // Outer holds Duo as a member (zysicyj on X): Duo's first channel rate
  // limited, its next one first; each of Duo's rows names its channel
  order: { routing: "order", rows: [{ ...SMALL, member: "group/duo" }, SMALL, { ...BIG, member: "group/duo", rest: { why: "rate", until: later(9) } }] },
};

const SPEECH = [["a/say", "say", "a", "Alpha"], ["b/tts", "tts", "b", "Beta"]].map(([id, name, provider, providerName]) => ({ id, name, provider, providerName, icon: "generic", serves: "speech" }));
const grouped = (id, ms, routing) => ({ id, name: id, members: ms.map((m) => m.id), routing, ready: true, memberInfo: ms.map((m) => ({ id: m.id, ready: true, serves: m.serves })) });
function serve(lang, posts, planOverride, more = []) {
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  const groups = () => ({ models, media: SPEECH, pools: [], deciders: [], found: true, links: {}, from: {},
    groups: [...more, { id: "duo", name: "Duo", members, routing: "cheap", ready: true, memberInfo: members.map((id) => ({ id, ready: true })) },
      { id: "outer", name: "Outer", members: ["group/duo", "b/small"], routing: "order", ready: true, memberInfo: [{ id: "group/duo", group: true, name: "Duo", ready: true }, { id: "b/small", ready: true }] }] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") return r.fulfill({ status: 204 });
    if (url.pathname === "/api/groups/plan") {
      const b = JSON.parse(r.request().postData() || "{}");
      posts.push(b.group);
      const next = await planOverride?.(b.group);
      return json(next || PLANS[b.group.routing] || { routing: b.group.routing, rows: [] });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const inside = async (width, ...locs) => {
  for (const l of locs) {
    const b = await l.boundingBox();
    assert(b && b.width > 0 && b.x >= 0 && b.x + b.width <= width + 0.5, `${await l.evaluate((e) => e.outerHTML.slice(0, 80))} is off the window: ${JSON.stringify(b)}`);
  }
};
// what the routing picked does, in the words over the preview
const hintOf = (ed) => ed.locator(".rt-gplan").locator("xpath=preceding-sibling::*[contains(@class,'hint')]");
const HINT = {
  usage: "Least used first: the account or key with the most of its allowance left goes first.",
  fast: "Speed first: the member that answered fastest lately goes first, by its time to the first token and how fast it writes, each of its accounts or keys weighed on its own; those within a tenth keep their listed order, and one not measured lately gets one request in five, so it is measured again.",
  cheap: "Cheapest first: the member whose model costs least now goes first, by its price a million tokens in and out at this hour — so a model billed double in its vendor's peak hours, as DeepSeek's own API and Ollama Cloud's DeepSeek models are, goes behind a provider charging less then, and ahead of it off-peak. Those that cost the same keep their listed order; one with no known price goes last.",
  "free-cheap": "Free, then cheapest: the accounts on a free plan, or whose model costs nothing there, go first, the one whose free quota is lost soonest first. Once no free one has quota left, the member whose model costs least now, by its price a million tokens in and out at this hour; of those that cost the same, the one whose quota renews or expires soonest. One with no known price goes after those that have one.",
};
const MEDIA_HINT = {
  usage: "Least used first: the one with the fewest requests lately goes first.",
  known: "Least used first: the account or key with the most of its allowance left goes first, then the one with the fewest requests lately.",
  fast: "Speed first: these models' speed isn't measured, so they keep the listed order.",
  cheap: "Cheapest first: a free model goes first, then the lowest price per image, second or other unit; one with no known price goes last. Billed by different units, they keep the listed order.",
  "free-cheap": "Free, then cheapest: the accounts on a free plan, or whose model costs nothing there, go first, the one whose free quota is lost soonest first. Then the lowest price per image, second or other unit; one with no known price goes last. Billed by different units, the one whose quota renews or expires soonest.",
};
const settled = (loc) => loc.evaluate((b) => Promise.all(b.getAnimations({ subtree: true }).filter((a) => a.effect?.getTiming().iterations !== Infinity).map((a) => a.finished.catch(() => {}))));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      test(`${engine} ${lang} ${width}px: the editor previews where requests would go by the routing picked`, async (t) => {
        const errors = [], posts = [];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-plan-${engine}-${lang}-${width}.png`), fullPage: true }).catch(() => {});
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        await page.locator('.rt-group[data-id="duo"]').click();
        const ed = page.locator('.rt-gedit[data-gslot="duo"]');
        await settled(ed);
        const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
        const box = ed.locator(".rt-gplan");
        // a routing picked, held mid-window: the editor's Save bar sits over its foot
        const pick = async (v) => {
          const b = ed.locator(".segs", { has: page.locator('.opt[data-seg="fit"]') }).locator(`.opt[data-seg="${v}"]`);
          await reach(page, b);
          await b.click();
        };
        const rows = box.locator(".rt-gplan-list > li");
        const facts = () => rows.locator("em").allTextContents();
        const names = () => rows.locator(".mn").allTextContents();
        // the box shows routing's answer once it is in: its first row's
        // name and the rows' count are what that plan gives
        const shows = async (routing) => {
          const want = PLANS[routing], n = want.rows.length + (want.out?.length || 0);
          const label = (r) => models.find((m) => m.id === r.member).providerName + " · " + r.model;
          await page.waitForFunction(([n, first, hint]) => {
            const ls = document.querySelectorAll(".rt-gplan-list > li");
            return ls.length === n && ls[0].querySelector(".mn")?.textContent === first && !!document.querySelector(".rt-gplan > .hint") === hint;
          }, [n, label(want.rows[0]), !!want.depends]);
          await settled(box);
        };

        // Cheapest first, as saved: the cheaper one first with its price,
        // then those that can't take it now, saying why
        await rows.first().waitFor();
        await settled(box);
        assert.equal(posts.length, 1);
        assert.equal(posts[0].routing, "cheap");
        assert.deepEqual(posts[0].members, members);
        assert.deepEqual(await names(), ["Beta · small", "Alpha · big", "Alpha · big", "Beta · small"]);
        const price = (i, o) => page.evaluate(([i, o]) => t("{in} in, {out} out a million tokens", { in: fmtCost({ cost: i }, "b"), out: fmtCost({ cost: o }, "b") }), [i, o]);
        assert.deepEqual(await facts(), [await price(0.5, 1), await price(3, 15), await say("rate limited"), await say("paused")]);
        assert.deepEqual(await rows.evaluateAll((ls) => ls.map((l) => l.className.trim())), ["on", "", "off", "off"]);
        await inside(width, ...(await rows.all()), ...(await rows.locator("em").all()));

        // In turn: the one next in turn first
        await pick("rotate");
        await shows("rotate");
        assert.deepEqual(await names(), ["Alpha · big", "Beta · small"]);
        assert.deepEqual(await facts(), [await say("next turn")]);

        // By weight: each member's share
        await pick("weight");
        await shows("weight");
        assert.deepEqual(await facts(), [await say("{n} of requests", { n: "75%" }), await say("{n} of requests", { n: "25%" })]);

        // Small context first: the request decides, and the box says so
        await pick("fit");
        await shows("fit");
        assert.equal(await box.locator(".hint").textContent(), await say("The request's length decides: the smallest window that holds it goes first."));
        assert.deepEqual(await facts(), [await say("{n} context", { n: "128K" }), await say("{n} context", { n: "1M" })]);

        // Smart: each one's usage, a bar beside it where there's room
        await pick("");
        await shows("");
        const [first, second] = await facts();
        const [pre] = (await say("{n} used · renews in {d}", { n: "20%", d: "\u0000" })).split("\u0000");
        assert.ok(first.startsWith(pre) && first.length > pre.length, first);
        assert.equal(second, await say("{n} used", { n: "70%" }));
        assert.equal(await rows.locator(".bar").first().isVisible(), width > 520);
        await inside(width, ...(await rows.locator("em").all()));

        // each pick asked once, each with the draft's routing
        assert.deepEqual(posts.map((g) => g.routing), ["cheap", "rotate", "weight", "fit", ""]);
        assert.deepEqual(errors, []);
      });

      // a group in the group: each of its rows says which of its own
      // channels it is, so the one resting reads as that one alone, not
      // the whole group (zysicyj on X)
      test(`${engine} ${lang} ${width}px: a group in the group names the channel each of its rows is`, async (t) => {
        const errors = [], posts = [];
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        const page = await (await browser.newContext({ viewport: { width, height: 1400 } })).newPage();
        t.after(async () => {
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-plan-nested-${engine}-${lang}-${width}.png`), fullPage: true }).catch(() => {});
          }
          await browser.close();
        });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=groups");
        // on its name: a provider named on the card opens the provider
        await page.locator('.rt-group[data-id="outer"]').click({ position: { x: 40, y: 12 } });
        const ed = page.locator('.rt-gedit[data-gslot="outer"]');
        await settled(ed);
        const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
        const rows = ed.locator(".rt-gplan-list > li");
        await rows.nth(2).waitFor();
        await settled(ed.locator(".rt-gplan"));
        assert.deepEqual(posts.map((g) => g.routing), ["order"]);
        const rg = await say("routing group");
        assert.deepEqual(await rows.locator(".mn").allTextContents(), [`${rg} · Duo · Beta · small`, "Beta · small", `${rg} · Duo · Alpha · big`]);
        assert.deepEqual(await rows.evaluateAll((ls) => ls.map((l) => l.className.trim())), ["on", "", "off"]);
        const [lead] = (await say("rate limited · back in {d}", { d: "\u0000" })).split("\u0000");
        const fact = await rows.nth(2).locator("em").textContent();
        assert.ok(fact.startsWith(lead) && fact.length > lead.length, fact);
        await inside(width, ...(await rows.all()), ...(await rows.locator("em").all()));
        assert.deepEqual(errors, []);
      });
    }
  }
}

// Returning to an open group editor after editing a provider's rate window
// or price on Providers re-asks /api/groups/plan (enocxzlw on X): before,
// the memoized draft key stayed the same and the preview kept stale prices.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine} zh 1024px: returning from Providers refreshes an open Cheapest preview`, async (t) => {
    const errors = [], posts = [];
    let scaled = false;
    const planFor = () => scaled
      ? { routing: "cheap", rows: [{ ...BIG, price: { input: 3, output: 15 } }, { ...SMALL, price: { input: 50, output: 100 } }] }
      : { routing: "cheap", rows: [{ ...SMALL, price: { input: 0.5, output: 1 } }, { ...BIG, price: { input: 3, output: 15 } }] };
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1024, height: 1400 } })).newPage();
    t.after(() => browser.close());
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
    await page.route("**/*", serve("zh", posts, planFor));
    await page.goto("http://magpie.test/?view=groups");
    await page.locator('.rt-group[data-id="duo"]').click();
    const ed = page.locator('.rt-gedit[data-gslot="duo"]');
    await settled(ed);
    const rows = ed.locator(".rt-gplan-list > li");
    await rows.nth(1).waitFor();
    assert.equal(posts.length, 1);
    assert.deepEqual(await rows.locator(".mn").allTextContents(), ["Beta · small", "Alpha · big"]);

    // Leave to Providers without closing the clean group editor, turn on
    // Beta's ×100 rate window, and switch back to Routing groups.
    await page.evaluate(() => window.show("providers"));
    scaled = true;
    await page.evaluate(() => window.show("groups"));
    await page.waitForFunction(() => document.querySelector(".rt-gplan-list > li .mn")?.textContent === "Alpha · big");
    await settled(ed.locator(".rt-gplan"));
    assert.equal(posts.length, 2);
    assert.deepEqual(await rows.locator(".mn").allTextContents(), ["Alpha · big", "Beta · small"]);
    const secondFact = await rows.nth(1).locator("em").textContent();
    assert.match(secondFact, /\$50\.00.*\$100\.00/);
    assert.deepEqual(errors, []);
  });
}

// A group no chat goes to (images, videos, speech, transcriptions,
// embeddings, rerank) is weighed by what the gateway knows of such requests
// (cheez_ai on X): Least used first by how many each answered lately, and
// Speed first keeps the list's order, so no member is said to be measured
// some day, as a chat's is.
// Cheapest first shows what each is billed for, ranked or not
const PRICED = [["image", 0.02], ["megapixel", 0.003], ["second", 0.05], ["minute", 0.006], ["character", 15], ["token", 40]];
const EACH = { image: "{p} an image", megapixel: "{p} a megapixel", second: "{p} a second", minute: "{p} a minute", character: "{p} a million characters", token: "{p} a million tokens" };
const LONG = { ...BIG, member: "siliconflow/FunAudioLLM/CosyVoice2-0.5B-Instruct-2512" };
const VOICE = {
  cheap: { routing: "cheap", media: true, rows: [...PRICED.map(([unit, each], i) => ({ ...(i % 2 ? SMALL : LONG), id: "k" + i, kind: "key", price: { input: 0, output: 0, unit, each } })), { ...LONG, id: "k6", kind: "key", price: { input: 0, output: 0, free: true } }, { ...SMALL, id: "k7", kind: "key" }] },
  usage: { routing: "usage", media: true, rows: [{ ...SMALL, kind: "key", calls: 0 }, { ...SMALL, member: "c/small", id: "c", provider: "c", name: "Gamma", kind: "key", calls: 0.98 }, { ...LONG, kind: "key", calls: 11.6 }] },
  fast: { routing: "fast", media: true, rows: [BIG, SMALL] },
  rotate: { routing: "rotate", media: true, rows: [SMALL, BIG] },
};
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    test(`${engine} ${lang} 420px: a group no chat goes to previews its requests' count, and no speed`, async (t) => {
      const errors = [], posts = [];
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 420, height: 1400 } })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
      await page.route("**/*", serve(lang, posts, (g) => VOICE[g.routing]));
      await page.goto("http://magpie.test/?view=groups");
      await page.locator('.rt-group[data-id="duo"]').click();
      const ed = page.locator('.rt-gedit[data-gslot="duo"]');
      await settled(ed);
      const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
      const rows = ed.locator(".rt-gplan-list > li");
      await rows.first().waitFor();
      const pick = async (v, first) => {
        const b = ed.locator(".segs", { has: page.locator('.opt[data-seg="fit"]') }).locator(`.opt[data-seg="${v}"]`);
        await reach(page, b);
        await b.click();
        await page.waitForFunction(([v, first]) => document.querySelector(".rt-gplan-list > li .mn")?.textContent === first, [v, first]);
        await settled(ed.locator(".rt-gplan"));
      };
      const facts = () => rows.locator("em").allTextContents();
      // a long name is cut, never the price or the count beside it
      const cut = (sel) => rows.locator(sel).evaluateAll((l) => l.map((e) => e.scrollWidth > e.clientWidth + 1));
      const prices = await facts();
      assert.equal(prices.length, PRICED.length + 2);
      for (const [i, [unit, each]] of PRICED.entries()) {
        const p = await page.evaluate((each) => fmtCost({ cost: each }, "alpha"), each);
        assert.ok(Number(p.replace(/[^0-9.]/g, "")) > 0, `${each} ${unit} reads ${p}`);
        assert.equal(prices[i], await say(EACH[unit], { p }));
        if (lang !== "en") assert.notEqual(prices[i], EACH[unit].replace("{p}", p));
      }
      assert.deepEqual(prices.slice(-2), [await say("free"), await say("no price known")]);
      await inside(420, ...(await rows.all()), ...(await rows.locator("em").all()));
      assert.deepEqual(await cut("em"), prices.map(() => false));
      assert.equal((await cut(".mn"))[0], true);
      assert.equal(await hintOf(ed).textContent(), await say(MEDIA_HINT.cheap));
      if (lang !== "en") assert.notEqual(await say(MEDIA_HINT.cheap), MEDIA_HINT.cheap);
      await inside(420, hintOf(ed));
      // each pick is waited for by its own first row
      await pick("rotate", "Beta \u00b7 small");
      await pick("fast", "Alpha \u00b7 big");
      assert.equal(posts.at(-1).routing, "fast");
      assert.deepEqual(await facts(), []);
      // the words over the rows are of what orders them
      assert.equal(await hintOf(ed).textContent(), await say(MEDIA_HINT.fast));
      await pick("usage", "Beta \u00b7 small");
      assert.equal(await hintOf(ed).textContent(), await say(MEDIA_HINT.usage));
      await inside(420, hintOf(ed));
      assert.equal(posts.at(-1).routing, "usage");
      assert.deepEqual(await facts(), [await say("no requests lately"), await say("1 request lately"), await say("{n} requests lately", { n: 12 })]);
      if (lang !== "en") assert.notEqual(await say("{n} requests lately", { n: 12 }), "12 requests lately");
      await inside(420, ...(await rows.all()), ...(await rows.locator("em").all()));
      assert.deepEqual(await cut("em"), [false, false, false]);
      assert.deepEqual(await cut(".mn"), [false, false, true]);
      assert.deepEqual(errors, []);
    });
  }
}

// The words over the preview, and those the card's routing menu tells each
// routing by, are of what orders the group's requests: a group of speech
// models alone goes by its requests' count, behind an account whose
// allowance is known, and by no speed. One with a chat model in it, and
// one of chat models, say what they always did.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    test(`${engine} ${lang} 1024px: Least used and Speed first are told by what orders the group's requests`, async (t) => {
      const errors = [], posts = [];
      const [spk, tts] = SPEECH.map((m) => ({ member: m.id, id: m.provider, provider: m.provider, name: m.providerName, kind: "key", model: m.name }));
      let known = false, hold = null;
      const planFor = async (g) => {
        await hold;
        if (g.id === "talk") return { routing: g.routing, rows: [{ ...SMALL, kind: "key" }, { ...BIG, kind: "key" }] };
        if (g.id === "both") return { routing: g.routing, rows: [{ ...BIG, kind: "key" }] };
        return { routing: g.routing, media: true, rows: g.routing !== "usage" ? [spk, tts] : known ? [{ ...spk, kind: "account", who: "me", known: true, used: 12 }, { ...tts, calls: 0 }] : [{ ...tts, calls: 0 }, { ...spk, calls: 2 }] };
      };
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      const page = await (await browser.newContext({ viewport: { width: 1024, height: 1400 } })).newPage();
      t.after(() => browser.close());
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
      await page.route("**/*", serve(lang, posts, planFor, [grouped("voice", SPEECH, "usage"), grouped("both", [models[0], SPEECH[1]], "usage"), grouped("talk", models, "usage")]));
      await page.goto("http://magpie.test/?view=groups");
      const say = (k) => page.evaluate((k) => t(k), k);
      const open = async (id) => {
        await page.locator(`.rt-group[data-id="${id}"]`).click({ position: { x: 40, y: 12 } });
        const ed = page.locator(`.rt-gedit[data-gslot="${id}"]`);
        await settled(ed);
        return ed;
      };
      const hint = async (ed, want) => {
        const words = await say(want);
        await page.waitForFunction(([id, words]) => {
          const box = document.querySelector(`.rt-gedit[data-gslot="${id}"] .rt-gplan`);
          return [...(box?.parentElement.children || [])].find((e) => e.classList.contains("hint"))?.textContent === words;
        }, [await ed.getAttribute("data-gslot"), words]).catch(async () => assert.equal(await hintOf(ed).textContent(), words));
      };
      const pick = async (ed, v) => {
        const n = posts.length, b = ed.locator(".segs", { has: page.locator('.opt[data-seg="fit"]') }).locator(`.opt[data-seg="${v}"]`);
        await reach(page, b);
        await b.click();
        for (let i = 0; i < 100 && posts.length === n; i++) await page.waitForTimeout(50);
        assert.equal(posts.at(-1).routing, v);
      };
      // the card's menu tells each routing in the same words
      const titles = async (id) => {
        await page.locator(`.rt-group[data-id="${id}"] .rt-groute`).click();
        const all = await page.evaluate((ks) => ks.map((k) => [...document.querySelectorAll("[title]")].some((e) => e.title === t(k))), [HINT.usage, HINT.fast, HINT.cheap, HINT["free-cheap"], MEDIA_HINT.usage, MEDIA_HINT.known, MEDIA_HINT.fast, MEDIA_HINT.cheap, MEDIA_HINT["free-cheap"]]);
        await page.keyboard.press("Escape");
        return all;
      };
      assert.deepEqual(await titles("voice"), [false, false, false, false, false, true, true, true, true]);
      assert.deepEqual(await titles("both"), [true, true, true, true, false, false, false, false, false]);
      assert.deepEqual(await titles("talk"), [true, true, true, true, false, false, false, false, false]);

      // before the gateway's plan is in, the page's own look at the members
      let go;
      hold = new Promise((r) => { go = r; });
      let ed = await open("voice");
      assert.equal(await hintOf(ed).textContent(), await say(MEDIA_HINT.usage));
      go();
      await ed.locator(".rt-gplan-list > li").nth(1).waitFor();
      await hint(ed, MEDIA_HINT.usage);
      await pick(ed, "fast");
      await hint(ed, MEDIA_HINT.fast);
      // an account whose allowance is known goes first by it
      known = true;
      await pick(ed, "usage");
      await hint(ed, MEDIA_HINT.known);
      for (const v of ["cheap", "free-cheap"]) {
        await pick(ed, v);
        await hint(ed, MEDIA_HINT[v]);
      }
      // a routing with no words of its own for these keeps the usual ones
      await pick(ed, "order");
      await hint(ed, "In order: the first model until it can't answer, then the next — each over its own accounts or keys as its provider routes them.");
      // clean again, so another group opens without a question
      await pick(ed, "usage");
      for (const id of ["both", "talk"]) {
        ed = await open(id);
        await ed.locator(".rt-gplan-list > li").first().waitFor();
        await hint(ed, HINT.usage);
        await pick(ed, "fast");
        await hint(ed, HINT.fast);
        await pick(ed, "usage");
      }
      assert.deepEqual(errors, []);
    });
  }
}

test("every word the preview says is in each language", async () => {
  const src = await fs.readFile(path.join(assets, "plugins/routing/i18n.js"), "utf8");
  const strings = {};
  globalThis.magpie = { strings: (o) => Object.assign(strings, o) };
  new Function(src)();
  // the words the core says too are the core's (i18n-keys: a plugin's words are its own)
  const core = new Function((await fs.readFile(path.join(assets, "i18n.js"), "utf8")) + ";return I18N")();
  for (const lang of Object.keys(core)) strings[lang] = { ...core[lang], ...strings[lang] };
  for (const k of ["The request's length decides: the smallest window that holds it goes first.", "Every request goes to the member picked.", "The plugin orders each request as it comes.",
    "rate limited · back in {d}", "resting · back in {d}", "rate limited", "resting", "paused", "at its usage cap", "can't take it now", "usage not known",
    "{in} in, {out} out a million tokens", "no price known", "next turn", "{n} of requests", "free", "paid", "first token {s}s · {n} tokens/s", "first token {s}s",
    "not measured yet", "in use", "free quota lost in {d}", "{n} context", "{n} used", "{n} used · renews in {d}", "{n} tokens lately",
    "{n} requests lately", "1 request lately", "no requests lately", ...Object.values(MEDIA_HINT), ...Object.values(EACH)]) {
    for (const lang of ["zh", "zh-TW", "ja", "de"]) assert.ok(strings[lang]?.[k], `${lang} lacks ${k}`);
  }
});

// The pin a row's dot makes is saved at once, apart from the draft, and a
// save whose order puts another first lets an older pin go (missdeerme on
// X). Which of the two is newer is known here alone: the preview and Save
// both say whether the pin came after the order.
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine} zh 1024px: a pin made after the draft's order is said to be the newer one, and one before it isn't`, async (t) => {
    const errors = [], posts = [], firsts = [], saves = [];
    const row = (r, acct) => ({ ...r, kind: "key", who: acct, accountId: acct });
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await (await browser.newContext({ viewport: { width: 1024, height: 1400 } })).newPage();
    t.after(() => browser.close());
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
    let first = "";
    const all = serve("zh", posts, () => ({ routing: "order", rows: [row(BIG, "ka"), row(SMALL, "kb")] }));
    const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {},
      groups: [{ id: "duo", name: "Duo", members, routing: "order", first, ready: true, memberInfo: members.map((id) => ({ id, ready: true })) }] });
    await page.route("**/*", (r) => {
      const at = new URL(r.request().url()).pathname;
      if (at === "/api/groups/first") {
        firsts.push(r.request().postDataJSON());
        first = firsts.at(-1).first;
      }
      if (at === "/api/groups/save") saves.push(r.request().postDataJSON());
      return ["/api/groups", "/api/groups/first", "/api/groups/save"].includes(at) ? r.fulfill({ json: groups() }) : all(r);
    });
    await page.goto("http://magpie.test/?view=groups");
    await page.locator('.rt-group[data-id="duo"]').click();
    const ed = page.locator('.rt-gedit[data-gslot="duo"]');
    await settled(ed);
    // the last preview asked for, once it is of this order and pin
    const asked = async (placed, pin, since) => {
      const want = JSON.stringify([placed, pin, since]);
      const last = () => { const g = posts.at(-1); return JSON.stringify([g?.placed, g?.first, g?.pinnedSince]); };
      for (let i = 0; i < 100 && last() !== want; i++) await page.waitForTimeout(50);
      assert.equal(last(), want);
    };
    const [a, b] = members;
    await asked([a, b], "", false);
    assert.equal(posts[0].from, "duo");
    // the second put first, then the other pinned: the pin is the newer
    const up = () => ed.locator('.rt-mhandle[data-at="1"]').press("Alt+ArrowUp");
    await up();
    await asked([b, a], "", false);
    await ed.locator(".rt-gplan-list > li").first().locator(".dot.pin").click();
    await asked([b, a], "a/ka", true);
    assert.deepEqual(firsts, [{ id: "duo", first: "a/ka" }]);
    // moved again, the order is; and as it was when pinned, the pin
    await up();
    await asked([a, b], "a/ka", false);
    await up();
    await asked([b, a], "a/ka", true);
    await ed.getByRole("button", { name: await page.evaluate(() => t("Save")), exact: true }).click();
    for (let i = 0; i < 100 && !saves.length; i++) await page.waitForTimeout(50);
    assert.deepEqual(saves.map((s) => [s.placed, s.pinnedSince]), [[[b, a], true]]);
    assert.deepEqual(errors, []);
  });
}
