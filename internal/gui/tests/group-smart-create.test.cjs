// Run with Node's test runner and Playwright on the module path; see README.md.
// Smart create: the user says what a routing group is for, in their own
// words, and a model drafts it from their models (POST groups/draft).
// While it drafts, the box says so and Stop gives the words back. The
// draft is shown before anything is saved: its name and summary, the
// routing played on a stage (flowOf, as the gallery plays a group), each
// member with what it is there for, and what the models can't do. A
// change in words goes back with the draft (before). Allow and create
// saves it (groups/save), under an id no group has now; Cancel leaves
// nothing behind. At 420px and 1024px, in every language, Chromium and
// WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const LANGS = ["en", "zh", "zh-TW", "ja", "de"];
const models = [
  { id: "a/big", name: "Big", providerName: "A", icon: "generic" },
  { id: "a/small", name: "Small", providerName: "A", icon: "generic" },
];
const info = (ids) => ids.map((id) => ({ id, ready: true }));
// the first draft: a rule by intent, and the rest in order. Its id is
// one a group took after it was drafted ("mine").
const FIRST = {
  group: { id: "mine", name: "Code and chat", members: ["a/big", "a/small"], routing: "order", classifier: "a/small", rules: [{ use: "a/small", intent: "A quick question. Anything else is not this." }] },
  summary: "Quick questions go to Small; the rest to Big, then Small.",
  roles: { "a/big": "hard work" },
  unmet: ["No model here sees images."],
  tries: 1,
  model: "a/small",
};
// the change: no rules, so the routing plays
const CHEAPER = {
  group: { id: "mine", name: "Code and chat", members: ["a/small", "a/big"], routing: "order", rules: [] },
  summary: "Small first; Big when Small is rate limited.",
  roles: { "a/small": "most turns" },
  tries: 1,
  model: "a/small",
};

function serve(lang, posts) {
  const state = { agents: [{ id: "claude", name: "Claude Code", path: "/test/claude", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  let saved = null;
  const groups = () => ({ models, pools: [], deciders: [], found: true, links: {}, from: {},
    groups: [{ id: "mine", name: "Mine", members: ["a/big"], ready: true, memberInfo: info(["a/big"]) }, ...(saved ? [{ ...saved, ready: true, memberInfo: info(saved.members) }] : [])] });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data, status = 200) => r.fulfill({ status, json: data });
    const body = () => JSON.parse(r.request().postData() || "{}");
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
    if (url.pathname === "/api/groups/draft") {
      const b = body();
      posts.push(["draft", b]);
      // held while the test looks at the busy box
      await new Promise((res) => setTimeout(res, 400));
      if (b.text === "fail") return json({ error: "the model's group was refused 3 times" }, 500);
      return json(b.before ? CHEAPER : FIRST);
    }
    if (url.pathname === "/api/groups/save") {
      const b = body();
      posts.push(["save", b]);
      saved = b;
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(t, engine, lang, width) {
  const errors = [], posts = [];
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width, height: 1200 } })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-create-${engine}-${lang}-${width}.png`) }).catch(() => {});
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => { if (!/^ResizeObserver loop/.test(e.message)) errors.push(e.stack || e.message); });
  await page.route("**/*", serve(lang, posts));
  await page.goto("http://magpie.test/?view=groups");
  await page.locator(".rt-groups > .rt-group").first().waitFor();
  const say = (k, v) => page.evaluate(([k, v]) => t(k, v), [k, v || {}]);
  return { page, errors, posts, say };
}

const inside = async (page, width, ...locs) => {
  for (const l of locs) {
    const b = await l.boundingBox();
    assert(b && b.x >= 0 && b.x + b.width <= width + 0.5, `${await l.evaluate((e) => e.className)} is off the window: ${JSON.stringify(b)}`);
  }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of LANGS) {
    for (const width of lang === "en" ? [420, 1024] : [420]) {
      test(`${engine} ${lang} ${width}px: a group drafted from words is played, changed in words, and saved only on Allow and create`, async (t) => {
        const { page, errors, posts, say } = await open(t, engine, lang, width);
        const btn = page.locator(".rt-gsmartbtn");
        assert.equal(await btn.getAttribute("aria-label"), await say("Smart create"));
        await btn.click();
        const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
        await text.waitFor();
        assert.equal(await text.evaluate((e) => e === document.activeElement), true, "the words box has the focus");
        assert.equal(await text.getAttribute("placeholder"), await say("Say what you want, e.g. hard coding work to the strongest model, quick questions to a cheap one, and another when one is rate limited"));

        // Stop while it drafts gives the words back, nothing shown
        await text.fill("big for code, small for quick questions");
        await text.press(process.platform === "darwin" && engine === "webkit" ? "Meta+Enter" : "Control+Enter");
        await box.locator(".rt-gsmart-busy").waitFor();
        assert.equal((await box.locator(".rt-gsmart-busy").textContent()).trim(), await say("Drafting…"));
        assert.equal(await text.isDisabled(), true);
        await box.locator("button", { hasText: await say("Stop") }).click();
        await box.locator(".rt-gsmart-busy").waitFor({ state: "detached" });
        assert.equal(await text.inputValue(), "big for code, small for quick questions");
        await page.waitForTimeout(600); // the stopped reply lands, and is dropped
        assert.equal(await box.locator(".rt-gf").count(), 0, "a stopped draft was shown");
        assert.deepEqual(posts[0], ["draft", { text: "big for code, small for quick questions", lang, zone: await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone) }]);

        // the draft: name, summary, a stage of its rule and the rest,
        // the members with their roles, what can't be done
        await box.locator("button.primary", { hasText: await say("Draft it") }).click();
        const flow = box.locator(".rt-gf");
        await flow.waitFor();
        assert.equal(await box.locator(".rt-gsmart-hd b").textContent(), "Code and chat");
        assert.equal(await box.locator(".rt-gsmart-sum").textContent(), FIRST.summary);
        const rows = flow.locator(".rt-gf-rows > li");
        assert.deepEqual(await rows.locator("> b").allTextContents(), ["A quick question", await say("Any other turn")]);
        assert.equal(await rows.nth(0).locator(".rt-gf-mc").getAttribute("class"), "rt-gf-mc", "a draft's model is the user's own, never dashed");
        assert.equal(await rows.nth(0).locator(".rt-gf-mc .mn").textContent(), "Small");
        const mem = box.locator(".rt-gsmart-mem li");
        assert.equal(await mem.count(), 2);
        assert.equal(await mem.nth(0).locator(".role").textContent(), "hard work");
        assert.equal(await mem.nth(1).locator(".role").count(), 0);
        assert.deepEqual(await box.locator(".rt-gsmart-unmet li").allTextContents(), FIRST.unmet);
        assert.equal((await box.locator(".rt-gsmart-by").textContent()).trim(), await say("Drafted by {m}", { m: "A · Small" }));
        const ok = box.locator(".rt-gsmart-ok");
        assert.equal((await ok.textContent()).trim(), await say("Allow and create"));
        await inside(page, width, flow, box.locator(".rt-gsmart-more"), ok, box.locator(".rt-gsmart-by"));
        assert.equal(posts.filter((p) => p[0] === "save").length, 0, "saved before Allow and create");
        if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `group-smart-create-draft-${engine}-${lang}-${width}.png`) });

        // a change in words, with the draft along: its routing plays now
        const more = box.locator(".rt-gsmart-more");
        assert.equal(await more.getAttribute("placeholder"), await say("Change something, e.g. cheaper, or add Kimi"));
        await more.fill("cheaper");
        await more.press("Enter");
        await box.locator(".rt-gsmart-sum", { hasText: CHEAPER.summary }).waitFor();
        assert.deepEqual(posts.at(-1)[1].before, FIRST.group);
        assert.equal(posts.at(-1)[1].text, "cheaper");
        await box.locator(".rt-gf.sim").waitFor();
        assert.equal(await more.inputValue(), "", "the change asked is cleared");

        // Allow and create: saved, under an id no group has now
        await ok.click();
        await box.waitFor({ state: "detached" });
        const save = posts.at(-1);
        assert.equal(save[0], "save");
        assert.deepEqual({ ...save[1], id: undefined }, { ...CHEAPER.group, id: undefined });
        assert.equal(save[1].id, "mine-2");
        await page.locator('.rt-group[data-id="mine-2"]').waitFor();
        if (lang !== "en") {
          const keys = ["Smart create", "Say what you want and magpie drafts the group from your models", "Draft it", "Drafting…", "Drafted by {m}", "Allow and create", "Change something, e.g. cheaper, or add Kimi", "Stop", "Cancel", "Edit", "Change"];
          const missing = await page.evaluate(([l, ks]) => ks.filter((k) => !I18N[l][k]), [lang, keys]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
  test(`${engine}: a draft refused says why and keeps the words; Cancel and Escape leave nothing`, async (t) => {
    const { page, errors, posts, say } = await open(t, engine, "en", 1024);
    await page.locator(".rt-gsmartbtn").click();
    const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
    await text.fill("fail");
    await box.locator("button.primary", { hasText: await say("Draft it") }).click();
    await page.locator("#status", { hasText: "refused 3 times" }).waitFor();
    assert.equal(await text.inputValue(), "fail");
    assert.equal(await text.isDisabled(), false);
    await text.press("Escape");
    await box.waitFor({ state: "detached" });
    // Edit: the draft in the editor, filled, not saved
    await page.locator(".rt-gsmartbtn").click();
    await text.fill("big for code");
    await box.locator("button.primary").click();
    await box.locator(".rt-gf").waitFor();
    await box.locator("button", { hasText: await say("Edit") }).click();
    await page.locator(".rt-gedit").waitFor();
    assert.equal(await page.locator(".rt-gedit input").first().inputValue(), "Code and chat");
    assert.equal(await page.locator(".rt-gsmart").count(), 0);
    assert.equal(posts.filter((p) => p[0] === "save").length, 0);
    assert.deepEqual(errors, []);
  });
}
