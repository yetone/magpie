// Run with Node's test runner and Playwright on the module path; see README.md.
// cheez_ai on X: a group's Add a model picker offered chat, image and
// decision models alone, so a group of speech, transcription, embedding,
// rerank or video models couldn't be made there.
// - The picker offers each model in /api/groups' media beside them, its
//   note saying what it is for in the words image models are said in, a
//   provider's models of one kind together, the newest first.
// - A click adds it. Its row says what it is for too and offers no
//   reasoning, as it answers no chat. Saved, the group holds it as written.
// - One among the chat models that the user marked says its kind as well.
// - A group of decision models is offered none.
// Every language, wide and narrow, Chromium and WebKit; no backend, the API
// is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const { I18N } = require("./strings.cjs").strings();
const say = (lang, k) => lang === "en" ? k : I18N[lang][k];
const ref = (id, more) => ({ id, name: id.split("/")[1], provider: "a", providerName: "A", icon: "generic", ...more });
// voice-9: listed to chat with, but marked a Speech model by the user, and
// not known to chat (provider.ServesOnly)
const models = [ref("a/one"), ref("a/voice-9", { serves: "speech" })];
const drawers = [ref("a/gpt-image-2")];
const deciders = [ref("a/jev-latest")];
const media = [ref("a/sora-2", { makes: "video", released: "2025-09-30" }), ref("a/text-embedding-3-small", { serves: "embedding" }), ref("a/rerank-1", { serves: "rerank" }),
  ref("a/tts-1", { serves: "speech", released: "2023-11-06" }), ref("a/tts-2", { serves: "speech", released: "2026-08-01" }), ref("a/whisper-1", { serves: "transcription", released: "2026-09-01" })];
// in the picker's order: a kind's models together, the newest first
const KIND = { "gpt-image-2": "Image model", "sora-2": "Video model", "text-embedding-3-small": "Embedding model", "rerank-1": "Rerank model",
  "tts-2": "Speech model", "tts-1": "Speech model", "whisper-1": "Transcription model" };

function serve(lang, posts) {
  const group = (id, member, more) => ({ id, name: id.toUpperCase(), members: [member], off: [], routing: "order", ready: true, memberInfo: [{ id: member, ready: true, ...more }] });
  const groups = () => ({ models, drawers, deciders, media, pools: [], groups: [group("g", "a/one"), group("j", "a/jev-latest")] });
  const state = { agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } };
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {}); // nothing more comes
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups());
    if (url.pathname.startsWith("/api/groups/")) {
      posts.push({ path: url.pathname, body: JSON.parse(r.request().postData() || "{}") });
      return json(groups());
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a group's picker offers the models of the APIs that are no chat`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [1100, 420]) {
      await t.test(`${lang}, ${width}px`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 1400 }, reducedMotion: "reduce" });
        try {
          const page = await context.newPage();
          page.setDefaultTimeout(10000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, posts));
          await page.goto("http://magpie.test/?view=groups");
          const pop = page.locator("#pop"), ed = page.locator(".rt-gedit");
          const opt = (name) => pop.locator("li", { has: page.locator(".v", { hasText: new RegExp(`^${name}$`) }) });
          const pick = async (id) => {
            const card = page.locator(`.rt-group[data-id="${id}"]`);
            await card.waitFor();
            await card.locator("button", { hasText: say(lang, "Edit") }).click();
            await ed.locator("button.rt-gadd", { hasText: say(lang, "Add another model") }).click();
            await pop.locator("li").first().waitFor();
          };
          await pick("g");
          const rows = ed.locator(".fbl").first().locator(".fbrow");
          assert.equal(await rows.count(), 1);
          for (const [name, kind] of Object.entries(KIND)) {
            assert.equal(await opt(name).count(), 1, `${name} isn't offered once`);
            assert((await opt(name).locator(".n").textContent()).includes(`A · ${say(lang, kind)}`), `${name}: the picker says ${await opt(name).locator(".n").textContent()}`);
          }
          for (const kind of Object.values(KIND)) assert(!(await opt("one").locator(".n").textContent()).includes(say(lang, kind)), `a chat model said to be a ${kind}`);
          assert((await opt("voice-9").locator(".n").textContent()).includes(`A · ${say(lang, "Speech model")}`), `voice-9: the picker says ${await opt("voice-9").locator(".n").textContent()}`);
          assert.equal(await opt("jev-latest").count(), 0, "a decision model offered to a chat group");
          const names = Object.keys(KIND);
          assert.deepEqual((await pop.locator("li .v").allTextContents()).filter((v) => names.includes(v)), names, "a provider's models of one kind aren't together");
          for (const [i, name] of names.entries()) {
            await opt(name).click();
            assert.equal(await rows.count(), i + 2, `clicked, ${name} was not added`);
          }
          await page.keyboard.press("Escape");
          await pop.waitFor({ state: "hidden" });
          for (const [i, name] of names.entries()) {
            const row = rows.nth(i + 1);
            assert((await row.locator("small").first().textContent()).includes(say(lang, KIND[name])), `${name}: its row says ${await row.textContent()}`);
            assert.equal(await row.locator(".rt-fixed").count(), 0, `${name} offered a reasoning level`);
            assert(!(await row.getAttribute("class")).split(" ").includes("off"), `${name} shown as served by no provider`);
          }
          assert.equal(await rows.nth(0).locator(".rt-fixed").count(), 1, "the chat model lost its reasoning button");
          assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, "the page scrolls sideways");
          const save = ed.locator("button.primary", { hasText: say(lang, "Save") });
          await save.scrollIntoViewIfNeeded();
          await save.click();
          await ed.waitFor({ state: "detached" });
          const sent = posts.find((p) => p.path === "/api/groups/save");
          assert.deepEqual(sent.body.members, ["a/one", ...names.map((n) => "a/" + n)]);

          await pick("j");
          assert.equal(await opt("jev-latest").count(), 1);
          for (const name of names) assert.equal(await opt(name).count(), 0, `a group of decision models is offered ${name}`);
          assert.equal(await page.locator("select").count(), 0, "a native select");
          assert.deepEqual(errors, []);
        } finally {
          await context.close();
        }
      });
    }
  });
}
