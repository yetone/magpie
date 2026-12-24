// Run with Node's test runner and Playwright on the module path; see README.md.
// freefcw on X found the listings' translation under Magpie's own requests
// and said magpie must ask first ("不要擅自发起请求，这不是你的本职工作，
// 必须征询用户的意见"). With nothing picked in Settings › Models › Advanced
// › Translation and no yes given, the route translates nothing and names
// the model it would use (gui.translateAsks); the Plugins page and the
// Library then show one quiet line over the listings, asking whether to
// translate them with that model, with Translate (saves translateOK) and
// Keep as written (saves Off). The descriptions stay as written until the
// yes; after it they are translated and the line goes; after Keep as
// written nothing is translated and the line goes. In English nothing is
// asked. Off picked in Settings later shows what was translated as written
// again at once, and Automatic picked there translates it, also when the
// page was opened under Off. Every
// language, a phone's width and a desk's, both engines; the
// line never runs over. No backend: the API is faked here.
// MAGPIE_ASSETS picks another assets folder (the old code, to see it red).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const { reach, pickItem } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const { I18N } = strings();
const tr = (lang, key) => {
  if (lang === "en") return key;
  assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
  return I18N[lang][key];
};
const HOME = "/Users/tester";
const skills = Array.from({ length: 12 }, (_, i) => ({
  id: `o${i}/skills/s${i}`, name: `s${i}`, source: `o${i}/skills`, skillId: `s${i}`, installs: 5000 - i, icon: "",
  description: `Skill number ${i} reads files and writes a short report.`,
}));
// English only, so the page asks for its translation
const listings = [
  { package: "opencode-gemini-auth", name: "Gemini", icon: "gemini-color", providers: ["google"], summary: { en: "Gemini with a Google account." }, npm: { version: "1.4.0", weekly: 9100 } },
  { package: "opencode-zen-auth", name: "Zen", icon: "generic", providers: ["zen"], summary: { en: "Free models from Zen." }, npm: { version: "0.1.0", weekly: 120 } },
];
const translated = (s) => "译：" + s;
// a description the server finds already in the page's language
const already = "(already in this language)";

// cur: the saved Translation and yes, as the server holds them; asks and
// posts, what the page sent
function serve(lang, cur, seen) {
  const settings = () => ({
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], lanURLs: [], vision: "", imageGen: "",
    titleModels: [{ id: "openai/gpt-5-mini", name: "GPT-5 mini", provider: "openai", providerName: "OpenAI", icon: "openai" }],
    translateAuto: "openai/gpt-5-mini", fx: { rate: 7.2, at: new Date().toISOString(), stale: false }, ...cur,
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,textSize:100};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", textSize: 100 } });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const body = JSON.parse(req.postData() || "{}");
        seen.posts.push(body);
        for (const k of ["translate", "translateOK"]) if (k in body) cur[k] = body[k];
      }
      return json(settings());
    }
    if (url.pathname === "/api/library/market/translate") {
      const body = req.postDataJSON();
      seen.asks.push(body);
      // the listings' answer waits for the later batch to be asked, and
      // that one's for the question to be up
      const read = body.items.every((it) => it.text === already);
      const at = { ...cur };
      if (read) seen.later.asked.resolve();
      await (read ? seen.later.answer : seen.later.asked).promise;
      // as gui's route does, by the settings as they were when asked
      if (at.translate === "off") return json({ texts: body.items.map(() => "") });
      if (!at.translate && !at.translateOK) return json({ texts: body.items.map(() => ""), unanswered: true, ...(body.items.some((it) => it.text !== already) && { ask: { model: "openai/gpt-5-mini" } }) });
      return json({ texts: body.items.map((it) => translated(it.text)) });
    }
    if (url.pathname === "/api/plugins") return json({ bun: true, bunVersion: "1.3.0", plugins: [] });
    if (url.pathname === "/api/plugins/listings") return json({ listings });
    if (url.pathname === "/api/plugins/search") return json({ hits: [] });
    if (url.pathname === "/api/library") {
      return json({
        dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
        agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
        instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
      });
    }
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(skills) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/market/about") return json({});
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// the page's ask line, its words and whether it fits
const line = (page, scope) => page.evaluate((scope) => {
  const l = [...document.querySelectorAll(scope + " .tr-ask")].find((x) => !x.hidden && x.getClientRects().length > 0);
  const shown = !!l;
  const r = l?.getBoundingClientRect();
  const box = document.querySelector(scope)?.getBoundingClientRect();
  return {
    shown,
    q: shown ? l.querySelector(".tr-ask-q")?.textContent : null,
    buttons: shown ? [...l.querySelectorAll("button")].map((b) => b.textContent) : [],
    inside: !shown || (r.left >= box.left - 1 && r.right <= box.right + 1),
    over: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  };
}, scope);
const until = async (page, f, what) => {
  for (let i = 0; i < 100; i++) { if (await f()) return; await page.waitForTimeout(50); }
  assert.fail("waited for " + what);
};

const places = [
  // [name, the URL, the page's scope, the descriptions there, their texts, a store set first]
  ["Plugins", "/?view=plugins", "#view-plugins", ".pm-sum", listings.map((l) => l.summary.en), null],
  ["Library", "/?view=library", "#view-library", '.mk[data-market="skills"] .mk-desc', skills.map((s) => s.description), "skills"],
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the listings' translation is asked for first`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) for (const width of [420, 1100]) for (const [name, url, scope, desc, texts, tab] of places) {
      await t.test(`${lang}, ${width}px, ${name}`, async () => {
        const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(8000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const cur = { translate: "", translateOK: false };
        const seen = { asks: [], posts: [], later: { asked: Promise.withResolvers(), answer: Promise.withResolvers() } };
        await page.route("**/*", serve(lang, cur, seen));
        // the Library's market of skills is the Skills tab's Discover part
        if (tab) await page.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.skillPart", "discover"); } catch {} }, tab);
        await page.goto("http://magpie.test" + url);
        await page.locator(`${scope} ${desc}`).first().waitFor();
        const shownTexts = () => page.locator(`${scope} ${desc}`).allTextContents();

        if (lang === "en") {
          await page.waitForTimeout(800);
          assert.deepEqual(seen.asks, [], "in English nothing is asked");
          assert.equal((await line(page, scope)).shown, false);
          assert.deepEqual(errors, []);
          return context.close();
        }

        // while the listings' are asked for, a later batch goes: one
        // description the server finds already in the page's language
        await until(page, async () => seen.asks.length > 0, "the listings' descriptions asked for");
        await page.evaluate((text) => {
          const p = document.createElement("p");
          p.style.cssText = "position:fixed;top:0;left:0;pointer-events:none";
          document.body.append(p);
          window.aboutIn(p, "read", text);
        }, already);

        // not answered: asked, the line shows, and nothing is translated
        await until(page, async () => (await line(page, scope)).shown, "the ask line");
        const l = await line(page, scope);
        assert.equal(l.q, tr(lang, "Translate the descriptions into this language with {model}?").replace("{model}", "gpt-5-mini"));
        assert.deepEqual(l.buttons, [tr(lang, "Translate"), tr(lang, "Keep as written")]);
        assert(l.inside && l.over <= 0, `the line fits at ${width}px: ${JSON.stringify(l)}`);
        if (lang === "zh") assert.equal(l.q, "要用 gpt-5-mini 把介绍翻译成简体中文吗？");
        for (const s of await shownTexts()) assert(texts.includes(s), `shown as written before the yes: ${s}`);
        assert.equal(await page.locator(`${scope} [data-translated]`).count(), 0);
        assert.deepEqual(seen.posts, [], "nothing is saved before an answer");
        // the later batch, already in the page's language, has nothing to
        // ask about and isn't an answer: the line stays
        seen.later.answer.resolve();
        await page.waitForTimeout(300);
        assert.equal((await line(page, scope)).shown, true, "the question stands");

        if (name === "Library") {
          // yes: saved once, the line goes, the descriptions translated
          await page.locator(`${scope} .tr-ask:visible button`).nth(0).click();
          await until(page, async () => (await shownTexts()).some((s) => s.startsWith("译：")), "a translated description");
          assert.equal(seen.posts.length, 1, JSON.stringify(seen.posts));
          assert.equal(seen.posts[0].translateOK, true);
          assert.equal("translate" in seen.posts[0], false, "the yes leaves Translation on Automatic");
          assert.equal((await line(page, scope)).shown, false, "answered: the line goes");
        } else {
          // Keep as written: Off saved, the line goes, nothing translated
          await page.locator(`${scope} .tr-ask:visible button`).nth(1).click();
          await until(page, async () => !(await line(page, scope)).shown, "the line to go");
          assert.equal(seen.posts.length, 1, JSON.stringify(seen.posts));
          assert.equal(seen.posts[0].translate, "off");
          assert.equal("translateOK" in seen.posts[0], false);
          await page.waitForTimeout(500);
          for (const s of await shownTexts()) assert(texts.includes(s), `kept as written: ${s}`);
        }
        assert.deepEqual(errors, []);
        await context.close();
      });
    }
  });

  test(`${engine}: Off in Settings shows the listings as written again, and Automatic translates them`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const from = [
      ["", false, false],
      [", picked while the translations are on their way", false, true],
      [", opened under Off", true, false],
      [", opened under Off and turned on before the answer", true, true],
    ];
    for (const width of [420, 1100]) for (const [name, url, scope, desc, texts, tab] of places) for (const [how, off, late] of from) await t.test(`zh, ${width}px, ${name}${how}`, async () => {
      const context = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const cur = { translate: off ? "off" : "", translateOK: true };
      const seen = { asks: [], posts: [], later: { asked: Promise.withResolvers(), answer: Promise.withResolvers() } };
      if (!late) seen.later.asked.resolve();
      await page.route("**/*", serve("zh", cur, seen));
      if (tab) await page.addInitScript((tab) => { try { localStorage.setItem("magpie.libTab", tab); localStorage.setItem("magpie.skillPart", "discover"); } catch {} }, tab);
      await page.goto("http://magpie.test" + url);
      const now = () => page.locator(`${scope} ${desc}`).evaluateAll((ps) => ps.map((p) => ({ text: p.textContent, title: p.title, marked: "translated" in p.dataset })));
      if (off || late) await until(page, async () => seen.asks.length > 0, "the descriptions asked for");
      else await until(page, async () => (await now()).some((p) => p.text.startsWith("译：")), "a translated description");
      const titled = name === "Library";

      // Settings, from this page: its state is what is asked about
      const pick = async (label) => {
        await page.evaluate(() => show("settings"));
        await page.evaluate(() => $("#setTab-models").click()); // the sidebar has it at some widths
        const more = page.locator("#modelsMore");
        await more.waitFor();
        if (!(await more.evaluate((d) => d.open))) {
          await reach(page, more.locator("summary"));
          await more.locator("summary").click();
        }
        const b = page.locator("#modelsMoreList #translateRow button.rt-cond");
        await reach(page, b);
        await b.click();
        await page.locator("#pop").waitFor({ state: "visible" });
        const n = seen.posts.length;
        await pickItem(page, page.locator("#list li:not(.group):not(.cur)", { hasText: label }).first());
        await until(page, async () => seen.posts.length > n, "the pick saved");
      };
      const answered = async () => {
        const come = page.waitForResponse((r) => r.url().includes("/api/library/market/translate"));
        seen.later.asked.resolve();
        await (await come).finished();
        await page.waitForTimeout(300);
      };
      if (!off) await pick(tr("zh", "shown as written"));
      assert.equal(cur.translate, "off");
      if (late && !off) await answered();
      // nothing translated is left in the page, before it is drawn again
      await until(page, async () => (await now()).every((p) => texts.includes(p.text)), "the descriptions as written");
      for (const p of await now()) {
        assert.equal(p.marked, false);
        assert.equal(p.title, titled ? p.text : "", "the tooltip no longer says a model translated it");
      }
      await page.evaluate((view) => show(view), name.toLowerCase());
      await page.locator(`${scope} ${desc}`).first().waitFor();
      await page.waitForTimeout(500);
      for (const p of await now()) assert(texts.includes(p.text), `as written: ${p.text}`);

      // on again: they are asked for anew, at once
      const n = seen.asks.length;
      await pick(tr("zh", "Automatic"));
      if (late && off) await answered();
      await page.evaluate((view) => show(view), name.toLowerCase());
      await until(page, async () => (await now()).some((p) => p.text.startsWith("译：")), "translated again");
      assert(seen.asks.length > n);
      assert.deepEqual(errors, []);
      await context.close();
    });
  });
}
