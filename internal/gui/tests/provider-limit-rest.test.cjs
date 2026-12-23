// Run with Node's test runner and Playwright on the module path; see README.md.
// zoecats (Discord #feedback, 10-25): a local aggregator answers "quota
// exhausted" for the moment it switches upstreams, and magpie set its key
// aside for half an hour. asterwyx (X): that switched off as a whole kept
// a week's quota at 100% from resting too. A provider the user added has,
// under Advanced, "Rests": out of quota or rate limited (the default),
// only out of quota (rateRestOff), or never (limitRestOff). A Save posts
// both, one saved with either opens with Advanced open on it. A preset's
// and a signed-in account have no such row, and a preset's Save sends
// none. The app's menu, never a native select, each choice whole on its
// button. Every language, wide and narrow.
// A user on X: SenseNova's plugin answers 429s that pass in a moment. A
// plugin's provider (takesLimitRestOff), a moved built-in's among them,
// has the row too, and saves it the
// same way; a subscription signed in in magpie still has none, never
// asks for limitrest.js (the row's script), and its Save sends none.
// #1421 (LoneFireBlossom): beside it, "Longest rest for a limit" (the
// vendor's time pressed by default, hidden only while it never rests for one)
// saves limitRestCap in minutes, and "Ask again in place", ticked by
// default, saves retryInPlaceOff unticked. One saved with either opens
// Advanced with them as saved, a cap set by hand offered beside the others;
// a preset's and a subscription's Save sends neither.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "glm-5", name: "glm-5", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…agg" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const agg = { ...base, id: "agg", name: "Local Aggregator", chat: "http://127.0.0.1:8317/v1", limitRestOff: false };
const kept = { ...base, id: "kept", name: "Kept Relay", chat: "http://127.0.0.1:8318/v1", limitRestOff: true, limitRestCap: 45, retryInPlaceOff: true };
const spent = { ...base, id: "spent", name: "Spent Relay", chat: "http://127.0.0.1:8319/v1", limitRestOff: false, rateRestOff: true };
const openai = { ...base, id: "openai", name: "OpenAI", preset: "openai", chat: "https://api.openai.example/v1" };
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "",
};
const sense = {
  id: "sensenova", name: "SenseNova", icon: "generic", chat: "plugin://sensenova/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "sensenova-6", name: "SenseNova 6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "plugin", agentName: "SenseNova", user: "key:ab12", plan: "" },
  proxy: "", limitRestOff: false, takesLimitRestOff: true,
};
const cursor = {
  id: "cursor", name: "Cursor", icon: "cursor", chat: "plugin://cursor/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "auto", name: "Auto", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "plugin", agentName: "Cursor", user: "me@example.com", plan: "Pro" },
  move: { package: "@magpie-community/opencode-cursor-auth", state: "plugin" },
  proxy: "", limitRestOff: true, takesLimitRestOff: true,
};

function serve(lang, posts, got) {
  const providers = {
    providers: [agg, kept, spent, openai, codex, sense, cursor],
    presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.example/v1", added: true }],
    excluded: [], gateway: { running: true, window: true },
  };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    got.push(url.pathname);
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const strings = [
  "Rests", "Out of quota or rate limited", "Only out of quota", "Never",
  "Longest rest for a limit", "Vendor's time",
  "The most it sits out after a 429 or an out-of-quota refusal, a reset time the vendor names included.",
  "Retries", "Ask again in place",
  "Off: when it is the last one left, a 429, a busy moment or a dropped connection goes to the agent at once, with no pause and no second try.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [980, 420]) {
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-limit-rest.png`), fullPage: true });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [], got = [];
        await page.route("**/*", serve(lang, posts, got));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || k])), [lang, [...strings, "Save"]]);
        await page.locator(".row.provider", { hasText: name }).click();
        await page.locator(".editor .bar").waitFor();
        // the row is limitrest.js's: one that never asks for it has none
        const noRow = async () => {
          await page.waitForLoadState("networkidle");
          assert.equal(got.includes("/limitrest.js"), false, "no row's script is asked for");
          assert.equal(await pick(page).count(), 0);
        };
        return { page, errors, posts, w, noRow };
      };
      const adv = (page) => page.locator(".editor details.advanced");
      const unfold = async (page) => {
        await adv(page).waitFor({ state: "attached" });
        if (!(await adv(page).evaluate((d) => d.open))) await adv(page).locator(":scope > summary").click();
      };
      const pick = (page) => page.locator(".editor .limit-rests");
      const picked = async (page) => (await pick(page).innerText()).trim();
      const menu = (page) => page.locator(".proto-menu.sess-menu");
      const open3 = async (page) => {
        await pick(page).scrollIntoViewIfNeeded();
        await pick(page).click();
        await menu(page).waitFor();
      };
      const choose = async (page, label) => {
        await open3(page);
        await menu(page).getByRole("menuitemradio", { name: label, exact: true }).click();
        await menu(page).waitFor({ state: "detached" });
        assert.equal(await picked(page), label);
      };
      const marked = (page) => menu(page).getByRole("menuitemradio").evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-checked")));
      // the button, its words whole, inside the window
      const fits = async (page) => {
        const r = await pick(page).boundingBox();
        assert.ok(r.width > 40 && r.x >= 0 && r.x + r.width <= width, `the button fits: ${JSON.stringify(r)}`);
        const words = await pick(page).locator("span").first().evaluate((e) => {
          const c = document.createRange();
          c.selectNodeContents(e);
          return { need: c.getBoundingClientRect().width, has: e.getBoundingClientRect().width, scroll: e.scrollWidth, client: e.clientWidth, tall: c.getBoundingClientRect().height, box: e.parentElement.clientHeight };
        });
        assert.ok(words.scroll <= words.client + 1 && words.need <= words.has + 1 && words.tall <= words.box, `its words are whole: ${JSON.stringify(words)}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
      };
      const caps = (page) => page.locator(".editor .segs.limit-rest-cap");
      const cap = (page, name) => caps(page).getByRole("button", { name, exact: true });
      const again = (page, w) => page.locator(".editor label.tick.retry-in-place", { hasText: w["Ask again in place"] }).locator("input[type=checkbox]");
      const n = (page, k, v) => page.evaluate(([k, v]) => t(k, { n: v }), [k, v]);
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };

      test(`${engine} ${lang} ${width}: a provider of the user's rests for both by default, and is saved never to`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Local Aggregator");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while it is as by default");
        await unfold(page);
        await pick(page).waitFor(); // limitrest.js is imported as the editor draws
        assert.equal(await picked(page), w["Out of quota or rate limited"], "both by default");
        assert.equal(await page.locator(".editor select").count(), 0, "no native select");
        // the three choices, the one it is on marked, whole in the window
        await open3(page);
        const names = ["Out of quota or rate limited", "Only out of quota", "Never"].map((k) => w[k]);
        assert.deepEqual((await menu(page).getByRole("menuitemradio").allInnerTexts()).map((x) => x.trim()), names);
        assert.deepEqual(await marked(page), ["true", "false", "false"]);
        const mr = await menu(page).boundingBox();
        assert.ok(mr.x >= 0 && mr.x + mr.width <= width && mr.y >= 0 && mr.y + mr.height <= 760, `the menu fits: ${JSON.stringify(mr)}`);
        if (process.env.ARTIFACT_DIR) {
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-menu-limit-rest.png`) });
        }
        await page.keyboard.press("Escape");
        await menu(page).waitFor({ state: "detached" });
        await fits(page);
        await choose(page, w["Only out of quota"]);
        await fits(page);
        assert.equal(await caps(page).isVisible(), true, "a quota's rest still has its longest");
        // the longest rest: the vendor's time at first, then 30 min
        assert.deepEqual(await caps(page).getByRole("button").allTextContents(),
          [w["Vendor's time"], await n(page, "{n} min", 5), await n(page, "{n} min", 30), await n(page, "{n} h", 2)]);
        assert.equal(await cap(page, w["Vendor's time"]).getAttribute("aria-pressed"), "true", "the vendor's time by default");
        await cap(page, await n(page, "{n} min", 30)).scrollIntoViewIfNeeded();
        await cap(page, await n(page, "{n} min", 30)).click();
        const cr = await caps(page).boundingBox();
        assert.ok(cr.x >= 0 && cr.x + cr.width <= width, `the cap's options fit: ${JSON.stringify(cr)}`);
        // asked again in place by default; unticked
        assert.equal(await again(page, w).isChecked(), true, "asked again in place by default");
        await again(page, w).scrollIntoViewIfNeeded();
        await again(page, w).uncheck();
        // not resting for a limit at all: no longest rest to set (Save
        // closes the editor, so one Save holds all three)
        await choose(page, w.Never);
        await fits(page);
        assert.equal(await caps(page).isVisible(), false, "the longest rest is hidden while it rests for none");
        assert.equal(await again(page, w).isVisible(), true, "asking again is apart from resting");
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "agg");
        assert.equal(saved.body.limitRestOff, true);
        assert.equal(saved.body.rateRestOff, false);
        assert.equal(saved.body.limitRestCap, 30, "the cap set is kept while it rests for none");
        assert.equal(saved.body.retryInPlaceOff, true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved never to rest opens so with Advanced open, and is saved to rest for both`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Kept Relay");
        assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with it set");
        await pick(page).waitFor();
        assert.equal(await picked(page), w.Never);
        assert.equal(await caps(page).isVisible(), false, "no longest rest to set");
        assert.equal(await again(page, w).isChecked(), false, "not asked again in place, as saved");
        await choose(page, w["Out of quota or rate limited"]);
        // its cap, set by hand, offered and pressed
        await caps(page).waitFor();
        assert.equal(await cap(page, await n(page, "{n} min", 45)).getAttribute("aria-pressed"), "true", "the cap as saved");
        await again(page, w).scrollIntoViewIfNeeded();
        await again(page, w).check();
        const saved = await save(page, posts, w);
        assert.equal(saved.body.id, "kept");
        assert.equal(saved.body.limitRestOff, false);
        assert.equal(saved.body.rateRestOff, false);
        assert.equal(saved.body.limitRestCap, 45, "the cap kept as it was");
        assert.equal(saved.body.retryInPlaceOff, false);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved to rest only out of quota opens so, is kept by a Save, and goes to never`, async (t) => {
        {
          const { page, errors, posts, w } = await open(t, "Spent Relay");
          assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with it set");
          await pick(page).waitFor();
          assert.equal(await picked(page), w["Only out of quota"]);
          assert.equal(await caps(page).isVisible(), true);
          await open3(page);
          assert.deepEqual(await marked(page), ["false", "true", "false"]);
          await page.keyboard.press("Escape");
          await menu(page).waitFor({ state: "detached" });
          // something else changed: the choice goes with it as it was
          await again(page, w).scrollIntoViewIfNeeded();
          await again(page, w).uncheck();
          const saved = await save(page, posts, w);
          assert.equal(saved.body.id, "spent");
          assert.equal(saved.body.limitRestOff, false);
          assert.equal(saved.body.rateRestOff, true);
          assert.equal(saved.body.retryInPlaceOff, true);
          assert.deepEqual(errors, []);
        }
        const { page, errors, posts, w } = await open(t, "Spent Relay");
        await pick(page).waitFor();
        await choose(page, w.Never);
        const saved = await save(page, posts, w);
        assert.equal(saved.body.limitRestOff, true);
        assert.equal(saved.body.rateRestOff, false);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a preset's and a sign-in's have no row, and a preset's Save sends none`, async (t) => {
        {
          const { page, errors, posts, w, noRow } = await open(t, "OpenAI");
          await unfold(page);
          await noRow();
          const saved = await save(page, posts, w);
          assert.equal(saved.action, "save");
          for (const k of ["limitRestOff", "rateRestOff", "limitRestCap", "retryInPlaceOff"]) assert.equal(k in saved.body, false, `a preset's Save sends no ${k}: ${JSON.stringify(saved.body)}`);
          assert.deepEqual(errors, []);
        }
        const { page, errors, posts, w, noRow } = await open(t, "Codex");
        await unfold(page);
        await noRow();
        const saved = await save(page, posts, w);
        for (const k of ["limitRestOff", "rateRestOff", "limitRestCap", "retryInPlaceOff"]) assert.equal(k in saved.body, false, `a subscription's Save sends no ${k}: ${JSON.stringify(saved.body)}`);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a plugin's provider rests for both by default, and is saved only out of quota`, async (t) => {
        const { page, errors, posts, w } = await open(t, "SenseNova");
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded while it is as by default");
        await unfold(page);
        await pick(page).waitFor(); // limitrest.js is imported as the editor draws
        assert.equal(await picked(page), w["Out of quota or rate limited"], "both by default");
        assert.equal(await page.locator(".editor select").count(), 0, "no native select");
        await choose(page, w["Only out of quota"]);
        await fits(page);
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "sensenova");
        assert.equal(saved.body.limitRestOff, false);
        assert.equal(saved.body.rateRestOff, true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a moved built-in saved never to rest opens so with Advanced open, and is saved to rest for both`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Cursor");
        assert.equal(await adv(page).evaluate((d) => d.open), true, "Advanced opens with it set");
        await pick(page).waitFor();
        assert.equal(await picked(page), w.Never);
        await choose(page, w["Out of quota or rate limited"]);
        const saved = await save(page, posts, w);
        assert.equal(saved.body.id, "cursor");
        assert.equal(saved.body.limitRestOff, false);
        assert.equal(saved.body.rateRestOff, false);
        assert.deepEqual(errors, []);
      });
    }
  }
}
