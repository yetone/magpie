// Run with Node's test runner and Playwright on the module path; see README.md.
// Smart create: the user says what a routing group is for, in their own
// words, and a model drafts it from their models (POST groups/draft).
// While it drafts, the box says so and Stop gives the words back. The
// draft is shown before anything is saved: its name and summary, the
// routing played on a stage (flowOf, as the gallery plays a group), each
// member with what it is there for, and what the models can't do. A
// change in words goes back with the draft (before). Allow and create
// saves it (groups/save), under an id no group has now; Cancel leaves
// nothing behind. Enter drafts, a suggestion drafts at a click, the busy
// box says which model drafts and when it is asked again (polled at GET
// groups/draft?job=), and the draft's Allow and create has the focus, so
// Enter saves it. At 420px and 1024px, in every language, Chromium and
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
  let saved = null, drafting = null;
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
    if (url.pathname === "/api/groups/draft" && r.request().method() === "GET") {
      // how far the draft under way has got: asked again for "again"
      if (!drafting || url.searchParams.get("job") !== drafting.job) return r.fulfill({ status: 204 });
      return json({ model: "a/small", try: /again/.test(drafting.text) ? 2 : 1 });
    }
    if (url.pathname === "/api/groups/draft") {
      const b = body();
      drafting = b;
      posts.push(["draft", b]);
      // held while the test looks at the busy box. A draft whose busy
      // box the test clicks or reads is held until the test lets it go
      // (posts.release), not for a time: on a loaded runner it landed
      // first, and the box had drawn the draft in Stop's place
      const first = posts.filter((p) => p[0] === "draft" && p[1].text === b.text).length === 1;
      if (/slow|again/.test(b.text) || (first && b.text === "big for code, small for quick questions")) await new Promise((res) => { posts.release = res; });
      else await new Promise((res) => setTimeout(res, 400));
      if (drafting === b) drafting = null;
      (posts.landed ||= []).push(b);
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
        // the box says what it can be asked: an example in it, in the
        // reader's words
        const eg = box.locator(".rt-gsmart-eg");
        assert.equal(await eg.locator(".k").textContent(), await say("Say what you want, e.g."));
        const first = await say("Hard coding work to the strongest model, quick questions to a cheap one, and another when one is rate limited");
        assert.ok((await eg.locator(".x").textContent()).includes(first), "the first example is shown");
        assert.equal(await eg.evaluate((e) => getComputedStyle(e).opacity), "1");
        await inside(page, width, eg.locator(".x"));
        const egBox = await eg.boundingBox(), textBox = await text.boundingBox();
        assert.ok(egBox.y + egBox.height <= textBox.y + textBox.height, `the example is inside the box: ${JSON.stringify([egBox, textBox])}`);

        // Stop while it drafts gives the words back, nothing shown. Asked
        // once the box has opened, so Stop isn't still moving into place
        await box.evaluate((b) => Promise.all(b.getAnimations({ subtree: true }).map((a) => a.finished.catch(() => {}))));
        await text.fill("big for code, small for quick questions");
        await text.press(process.platform === "darwin" && engine === "webkit" ? "Meta+Enter" : "Control+Enter");
        await box.locator(".rt-gsmart-busy").waitFor();
        assert(
          [await say("Drafting…"), await say("{m} is drafting…", { m: "A · Small" })].includes((await box.locator(".rt-gsmart-busy").textContent()).trim()),
          await box.locator(".rt-gsmart-busy").textContent(),
        );
        assert.equal(await text.isDisabled(), true);
        await box.locator("button", { hasText: await say("Stop") }).click();
        await box.locator(".rt-gsmart-busy").waitFor({ state: "detached" });
        assert.equal(await text.inputValue(), "big for code, small for quick questions");
        // the stopped reply lands, and is dropped
        posts.release();
        while (!posts.landed?.length) await page.waitForTimeout(50);
        await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
        assert.equal(await box.locator(".rt-gf").count(), 0, "a stopped draft was shown");
        assert.equal(typeof posts[0][1].job, "string");
        assert.deepEqual(posts[0], ["draft", { text: "big for code, small for quick questions", lang, zone: await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone), job: posts[0][1].job }]);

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
          const keys = ["Smart create", "Say what you want and magpie drafts the group from your models", "Draft it", "Drafting…", "Drafted by {m}", "Allow and create", "Change something, e.g. cheaper, or add Kimi", "Stop", "Cancel", "Edit", "Change",
            "Hard coding work to the strongest model, quick questions to a cheap one", "The cheapest first, another when one is rate limited", "Take turns across my models so none runs out",
            "{m} is drafting…", "{m}'s answer didn't pass magpie's checks; asking it again…",
            "Say what you want, e.g.", "“{x}”", "Hard coding work to the strongest model, quick questions to a cheap one, and another when one is rate limited",
            "Claude Code gets the strongest model, every other agent a cheap one", "The strongest model in working hours, a cheap one at night and on weekends",
            "Requests with images go to a model that can see them", "Compact long conversations with the cheapest model",
            "Deep thinking goes to the best reasoning model, the rest to a fast one"];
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
  // hhhhhhhhhhh on Discord: a draft that failed said why in the status line
  // only, gone in seconds, and the box looked as if nothing had been asked
  for (const lang of [...new Set([...LANGS, "ko"])]) {
    test(`${engine} ${lang}: why a draft failed stays in the box until the next ask`, async (t) => {
      const { page, errors, posts, say } = await open(t, engine, lang, 420);
      await page.locator(".rt-gsmartbtn").click();
      const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text"), why = box.locator(".rt-gsmart-why");
      const words = await say("No draft: {e}", { e: "the model's group was refused 3 times" });
      if (lang !== "en") assert.doesNotMatch(words, /^No draft/);
      const failed = async () => {
        await page.locator("#status", { hasText: "refused 3 times" }).waitFor();
        await page.evaluate(() => status("")); // as its time running out does
        assert.deepEqual(await why.allTextContents(), [words]);
        await inside(page, 420, why);
      };
      await text.fill("fail");
      await box.locator("button.primary").click();
      await failed();
      assert.equal(await text.inputValue(), "fail");
      // the next ask takes it away, and Stop doesn't bring it back
      await text.fill("slow one");
      await box.locator("button.primary").click();
      await box.locator(".rt-gsmart-busy").waitFor();
      assert.equal(await why.count(), 0);
      await box.locator("button", { hasText: await say("Stop") }).click();
      await box.locator("button.primary").waitFor();
      assert.equal(await why.count(), 0);
      posts.release();
      // a change to a draft that failed: the draft is still there, with why
      await text.fill("big for code");
      await box.locator("button.primary").click();
      await box.locator(".rt-gf").waitFor();
      const more = box.locator(".rt-gsmart-change input");
      await more.fill("fail");
      await more.press("Enter");
      await failed();
      assert.equal(await box.locator(".rt-gf").count(), 1);
      await more.fill("cheaper");
      await more.press("Enter");
      await page.waitForFunction(() => !document.querySelector(".rt-gsmart-why") && !document.querySelector(".rt-gsmart-busy"));
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: the example in the empty box turns to the next, and goes under the first key typed`, async (t) => {
    const { page, errors, say } = await open(t, engine, "zh", 420);
    await page.locator(".rt-gsmartbtn").click();
    const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text"), x = box.locator(".rt-gsmart-eg .x");
    await text.waitFor();
    const first = await x.textContent();
    // every 3.6s, while the box is empty: waited for, not timed
    await page.waitForFunction((was) => { const e = document.querySelector(".rt-gsmart-eg .x"); return e && e.textContent !== was && getComputedStyle(e).opacity === "1"; }, first, { timeout: 15000 });
    const second = await x.textContent();
    assert.ok(second.includes(await say("Claude Code gets the strongest model, every other agent a cheap one")), second);
    const eg = box.locator(".rt-gsmart-eg");
    await text.pressSequentially("写");
    await page.waitForFunction(() => getComputedStyle(document.querySelector(".rt-gsmart-eg")).opacity === "0");
    // nothing turns under the words
    await page.waitForTimeout(4200);
    assert.equal(await x.textContent(), second);
    await text.fill("");
    await page.waitForFunction(() => getComputedStyle(document.querySelector(".rt-gsmart-eg")).opacity === "1");
    assert.equal(await eg.getAttribute("aria-hidden"), "true");
    assert.deepEqual(errors, []);
  });
  test(`${engine}: Enter drafts, the busy box names the model and its retry, and Enter on the draft creates it`, async (t) => {
    const { page, errors, posts, say } = await open(t, engine, "en", 1024);
    await page.locator(".rt-gsmartbtn").click();
    const box = page.locator(".rt-gsmart"), text = box.locator(".rt-gsmart-text");
    await text.waitFor();
    // Shift+Enter is a new line; Enter drafts
    await text.fill("slow");
    await text.press("Shift+Enter");
    assert.equal(await text.inputValue(), "slow\n");
    assert.equal(posts.length, 0);
    await text.press("Enter");
    const busy = box.locator(".rt-gsmart-busy");
    await busy.locator("span", { hasText: await say("{m} is drafting…", { m: "A · Small" }) }).waitFor();
    assert.equal(await box.locator(".rt-gsmart-skel").count(), 1, "the preview's shape while it drafts");
    await busy.locator(".sec", { hasText: await say("{n}s", { n: 2 }) }).waitFor();
    await box.locator("button", { hasText: await say("Stop") }).click();
    await busy.waitFor({ state: "detached" });
    posts.release();
    assert.equal(await box.locator(".rt-gsmart-skel").count(), 0);
    // asked again: the box says so
    await text.fill("again");
    await text.press("Enter");
    await busy.locator("span", { hasText: await say("{m}'s answer didn't pass magpie's checks; asking it again…", { m: "A · Small" }) }).waitFor();
    posts.release();
    // the draft: one key from here, Allow and create has the focus
    const ok = box.locator(".rt-gsmart-ok");
    await ok.waitFor({ timeout: 8000 });
    await page.waitForFunction(() => document.activeElement?.classList.contains("rt-gsmart-ok"));
    await page.keyboard.press("Enter");
    await box.waitFor({ state: "detached" });
    assert.equal(posts.at(-1)[0], "save");
    await page.locator('.rt-group[data-id="mine-2"]').waitFor();
    assert.deepEqual(errors, []);
  });
  test(`${engine}: a suggestion is drafted at a click, in the words it shows`, async (t) => {
    const { page, errors, posts, say } = await open(t, engine, "zh", 1024);
    await page.locator(".rt-gsmartbtn").click();
    const ideas = page.locator(".rt-gsmart-idea");
    assert.equal(await ideas.count(), 3);
    const words = await say("Hard coding work to the strongest model, quick questions to a cheap one");
    assert.equal((await ideas.first().textContent()).trim(), words);
    await ideas.first().click();
    await page.locator(".rt-gsmart .rt-gf").waitFor();
    assert.equal(posts[0][1].text, words);
    assert.equal(posts[0][1].lang, "zh");
    assert.deepEqual(errors, []);
  });
}
