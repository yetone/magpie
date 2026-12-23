// Run with Node's test runner and Playwright on the module path; see README.md.
// #5749 (shin4; IceCodeNew's reference): an OpenAI API key's provider
// takes an address its Decisions API is asked at, apart from its chat.
// new_niu_ma on X: Endpoints showed it and tested it, and the field to
// change it was at the foot of Advanced; and it was shown with its last
// path, which OpenAI's and Responses' rows leave out. It is shown, tested
// and changed on Endpoints' Decisions row: the base, read as its
// neighbours' until its pencil or the address is pressed, then a field
// with the same text. Enter or leaving it keeps what is typed, one pasted
// whole (…/decisions) as its base; Escape what was there; emptied, it is
// the default again. Advanced has no such row and doesn't open for one
// saved. The OpenAI preset's Add has the row; an OpenAI preset's key whose
// chat goes to a relay says it isn't set; a relay's own provider has none,
// never asks for decisionsurl.js, and its Save sends no decisions, so the
// server keeps what it has. A custom provider with one saved has it under
// More endpoints. Every language, wide and narrow, Chromium and WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6-luna", name: "gpt-6-luna", on: true }], agents: [], fallback: [], headers: {},
  key: { set: true, masked: "sk-…abc" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const openai = { ...base, id: "openai", name: "OpenAI", preset: "openai", chat: "https://api.openai.com/v1", responses: "https://api.openai.com/v1", takesDecisions: true };
const kept = { ...base, id: "openai-2", name: "OpenAI Work", preset: "openai", chat: "https://api.openai.com/v1", responses: "https://api.openai.com/v1", decisions: "https://dec.example/v1", takesDecisions: true };
const moved = { ...base, id: "openai-3", name: "OpenAI Moved", preset: "openai", chat: "https://relay.example/v1", responses: "https://relay.example/v1", takesDecisions: true };
const relay = { ...base, id: "relay", name: "My Relay", chat: "https://relay.example/v1" };
const custom = { ...base, id: "mine", name: "Mine", chat: "https://mine.example/v1", decisions: "https://dec.example/v1", takesDecisions: true };

function serve(lang, posts, got) {
  const list = [openai, kept, moved, relay, custom].map((p) => ({ ...p }));
  const providers = {
    providers: list,
    presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.com/v1", responses: "https://api.openai.com/v1", added: true }],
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
      const action = url.pathname.slice("/api/provider/".length), body = route.request().postDataJSON();
      posts.push({ action, body });
      if (action === "test") return json({ results: [{ protocol: "chat", ok: true, ms: 420, model: "gpt-6-sol" }, { protocol: "decisions", ok: true, ms: 310, model: "gpt-6-luna" }] });
      // kept as the server keeps it: a base, "" for the default
      if (action === "save" && "decisions" in body) list.find((p) => p.id === body.id).decisions = body.decisions || undefined;
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const OPENAI = "https://api.openai.com/v1", DEC = "https://dec.example/v1";
const strings = ["Decisions URL", "Edit", "Not set", "Where this key asks OpenAI's Decisions API. Empty, it goes where chat does."];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name, tag) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        const shot = async (n) => {
          if (!process.env.ARTIFACT_DIR || !page) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${n}-decisions-url.png`) });
        };
        t.after(async () => { await shot(tag); await browser.close(); });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [], got = [];
        await page.route("**/*", serve(lang, posts, got));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || k])), [lang, [...strings, "Save"]]);
        if (name) await page.locator(`.row.provider[data-id="${name}"]`).click();
        else {
          await page.locator(".row.provider").first().waitFor();
          await page.evaluate(() => { adding = true; editing = { preset: "openai" }; draft = null; renderProviders(); });
        }
        await page.locator(".editor .bar").waitFor();
        return { page, errors, posts, got, w, shot };
      };
      const adv = (page) => page.locator(".editor details.advanced");
      const row = (page) => page.locator(".editor .eps .ep").filter({ has: page.locator(".ep-at") });
      const other = (page, name) => page.locator(".editor .eps .ep").filter({ has: page.locator(".pl", { hasText: name }) }).first();
      const box = (page) => page.locator(".editor input.decisions-url");
      const reads = async (page, want, why) => {
        await row(page).locator("code").waitFor();
        assert.equal(await row(page).locator("code").textContent(), want, why);
        assert.equal(await box(page).count(), 0, "text, not a field");
      };
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };
      const fits = async (page) => {
        await box(page).scrollIntoViewIfNeeded();
        const r = await box(page).boundingBox();
        assert.ok(r.width > 60 && r.x >= 0 && r.x + r.width <= width, `the field fits: ${JSON.stringify(r)}`);
        if (!await row(page).count()) return;
        // a phone's fields are taller: it covered half the row above
        const above = await other(page, "Responses").boundingBox(), test = await page.locator(".editor .eps button[data-tests]").boundingBox();
        assert.ok(r.y >= above.y + above.height && r.y + r.height <= test.y, `it covers neither neighbour: ${JSON.stringify([above, r, test])}`);
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
      };

      test(`${engine} ${lang} ${width}: an OpenAI key's Decisions address is read, changed, tested and saved on its Endpoints row`, async (t) => {
        const { page, errors, posts, w, shot } = await open(t, "openai", "set");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        await reads(page, OPENAI, "where chat goes, without the endpoint");
        for (const name of ["OpenAI", "Responses"]) assert.equal(await other(page, name).locator("code").textContent(), OPENAI, name + "'s, the same form");
        await shot("read");
        // it looks as its neighbours do, and starts where they start
        const look = (l) => l.locator("code").evaluate((e) => { const c = getComputedStyle(e); return [c.fontSize, c.color, c.fontFamily, Math.round(e.getBoundingClientRect().x)]; });
        assert.deepEqual(await look(row(page)), await look(other(page, "Responses")));
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded");
        assert.equal(await adv(page).locator("input.decisions-url").count(), 0, "and has no second place for it");
        assert.equal(await page.locator(".editor select").count(), 0, "no native select");

        // the pencil: a field with the same text, all of it selected, in a
        // row no taller than it was; a phone's fields are 44px, and its row too
        const pen = row(page).locator(".key-edit");
        assert.equal(await pen.getAttribute("aria-label"), w["Decisions URL"]);
        assert.equal(await pen.getAttribute("title"), w.Edit);
        const tall = (await row(page).boundingBox()).height;
        await pen.click();
        assert.equal(await box(page).inputValue(), OPENAI);
        assert.equal(await box(page).evaluate((e) => e === document.activeElement && e.selectionStart === 0 && e.selectionEnd === e.value.length), true, "ready to be typed over");
        assert.equal((await row(page).boundingBox()).height, width <= 760 ? 44 : tall, "the rows under it stay where they were");
        await fits(page);
        await shot("edit");
        // left as it was, the default stays the default
        await box(page).press("Enter");
        await reads(page, OPENAI);
        assert.equal(await page.evaluate(() => draft.decisions ?? null), null, "the default isn't saved as the user's");
        assert.equal(await pen.evaluate((e) => e === document.activeElement), true, "the keyboard is back on the pencil");

        // Escape: what was there, the editor still open
        await pen.press("Enter");
        await box(page).fill("https://nope.example/v1");
        await box(page).press("Escape");
        await reads(page, OPENAI, "Escape keeps what was there");

        // the address itself, one pasted whole; left by a click elsewhere
        await row(page).locator("code").click();
        await box(page).fill(" https://dec.example/v1/decisions ");
        await page.locator(".editor .eps .ep .pl").first().click();
        await reads(page, DEC, "its base, as the others show theirs");
        await page.locator('.editor .eps button[data-tests="openai"]').click();
        await row(page).locator(".res.ok").waitFor();
        assert.equal(posts.at(-1).action, "test");
        assert.equal(posts.at(-1).body.decisions, DEC, "Test asks where it says");
        // changed again, the result was another address's; typed with Save
        // pressed while the field is still open
        await row(page).locator("code").click();
        await box(page).fill("https://dec2.example/v1/Decisions/");
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "openai");
        assert.equal(saved.body.decisions, "https://dec2.example/v1");
        await page.locator(".editor").waitFor({ state: "detached" }).catch(() => {});
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved with a Decisions URL shows it on the row, Advanced folded, and emptied goes back to the default`, async (t) => {
        const { page, errors, posts, w } = await open(t, "openai-2", "kept");
        await reads(page, DEC);
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced doesn't open for it");
        await page.locator('.editor .eps button[data-tests="openai-2"]').click();
        await row(page).locator(".res.ok").waitFor();
        await row(page).locator(".key-edit").click();
        assert.equal(await box(page).inputValue(), DEC, "the field shows the same form");
        await fits(page);
        await box(page).fill("");
        assert.equal(await box(page).getAttribute("placeholder"), OPENAI, "where it goes when it is empty");
        await box(page).press("Enter");
        await reads(page, OPENAI, "the default again");
        assert.equal(await row(page).locator(".res").textContent(), "", "no result of the address before");
        const saved = await save(page, posts, w);
        assert.equal(saved.body.id, "openai-2");
        assert.equal(saved.body.decisions, "", "asked where chat goes again");
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: the OpenAI preset's Add has the row; a copy keeps the address`, async (t) => {
        const { page, errors, posts, w } = await open(t, null, "add");
        await reads(page, OPENAI);
        assert.equal(await adv(page).evaluate((d) => d.open), false, "Advanced stays folded");
        await row(page).locator(".key-edit").click();
        await fits(page);
        await box(page).press("Escape");
        // duplicating a provider with an address of its own
        await page.evaluate(() => { duplicateProvider(providers.providers.find((p) => p.id === "openai-2")); });
        await page.waitForFunction((u) => document.querySelector(".editor .ep-at code")?.textContent === u, DEC);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: an OpenAI preset's key on a relay says no address is set, and takes one`, async (t) => {
        const { page, errors, posts, w } = await open(t, "openai-3", "moved");
        await reads(page, w["Not set"]);
        await row(page).locator(".key-edit").click();
        assert.equal(await box(page).inputValue(), "");
        assert.equal(await box(page).getAttribute("placeholder"), OPENAI);
        await box(page).fill("dec.example/v1");
        await box(page).press("Enter");
        await reads(page, DEC);
        assert.equal((await save(page, posts, w)).body.decisions, DEC);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: a relay's provider has no row, and its Save sends none; a custom one with a saved address has it under More endpoints`, async (t) => {
        const { page, errors, posts, got, w } = await open(t, "relay", "relay");
        await page.waitForLoadState("networkidle");
        assert.equal(got.includes("/decisionsurl.js"), false, "the row's script is never asked for");
        assert.equal(await box(page).count() + await row(page).count(), 0);
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal("decisions" in saved.body, false, `a relay's Save sends no decisions: ${JSON.stringify(saved.body)}`);
        await page.goto("http://magpie.test/?view=providers");
        await page.locator('.row.provider[data-id="mine"]').click();
        await box(page).waitFor({ state: "attached" });
        assert.equal(await box(page).count(), 1);
        await box(page).evaluate((e) => { for (let d = e; (d = d.parentElement?.closest("details"));) d.open = true; });
        assert.equal(await box(page).inputValue(), DEC);
        await fits(page);
        assert.ok(await page.locator(".editor", { hasText: w["Decisions URL"] }).count() > 0, "its label");
        assert.deepEqual(errors, []);
      });
    }
  }
}
