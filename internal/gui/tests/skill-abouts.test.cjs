// Run with Node's test runner and Playwright on the module path; see README.md.
// GoldenLoaf12h on X: the descriptions of the skills installed in the
// Library are in the app's language too, as the market's are. An installed
// skill can be the user's own, private one, so the Library asks about them
// by themselves, over their list, whatever the market's question was
// answered: until a yes one request asks the route and none of them is
// shown translated. A yes saves translateSkills alone, for the provider the
// question named, and translates the list. When they would go to another
// provider, what was translated stays and the question comes again, naming
// it; the original is in each row's tooltip and, in the skill's page, a
// click away; the list's filter finds a skill by either. What is sent is
// the descriptions, never a name, a note or a path. A no is kept: nothing
// is translated and nothing is asked again. A model that fails, or
// settings that can't be read, leave the originals and don't loop. The
// Translation row in Settings says which it is and changes it, and Off is
// off for these too. In English nothing is asked. Every language, 420px and
// 980px, both engines. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { strings } = require("./strings.cjs");
const { reach, settled } = require("./reader.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const { I18N } = strings();
const tr = (lang, key, vars = {}) => {
  let s = key;
  if (lang !== "en") {
    assert.equal(typeof I18N[lang][key], "string", `${lang} has no ${JSON.stringify(key)}`);
    s = I18N[lang][key];
  }
  return s.replace(/\{(\w+)\}/g, (m, k) => (k in vars ? String(vars[k]) : m));
};
const HOME = "/Users/tester";
const MODEL = { to: "openai", model: "openai/gpt-5-mini", name: "GPT-5 mini", provider: "OpenAI" };
// where Automatic goes later
const NEXT = { to: "moonshot", model: "moonshot/kimi-k2", name: "Kimi K2", provider: "Moonshot" };
// name, the description its SKILL.md has, and that in Chinese
const SKILLS = [
  ["pdf-reader", "Reads PDF files, pulls out their text and tables, and fills in forms.", "读取 PDF 文件，提取其中的文字和表格，并填写表单。"],
  ["meeting-notes", "Turns a meeting's transcript into short notes with decisions and owners.", "把会议记录整理成简短的纪要，列出决定和负责人。"],
  ["release-notes", "Writes release notes from the commits since the last tag.", "根据上一个标签之后的提交撰写更新说明。"],
  ["sql-review", "Reviews SQL migrations for locks, missing indexes and data loss.", "检查 SQL 迁移中的锁、缺失的索引和数据丢失风险。"],
  ["slides", "Builds a slide deck from an outline, with speaker notes for each slide.", "根据大纲制作幻灯片，并为每一页写好演讲备注。"],
  ["icon-set", "Draws a set of matching SVG icons from a list of names.", "按名称列表绘制一套风格统一的 SVG 图标。"],
  ["translate-docs", "Translates Markdown documents and keeps their code blocks as they are.", "翻译 Markdown 文档，代码块保持不变。"],
  ["log-digest", "Reads a server's log and says what went wrong first.", "阅读服务器日志，找出最先出错的地方。"],
  ["a11y-check", "Checks a page for contrast, labels and keyboard order.", "检查页面的对比度、标签和键盘操作顺序。"],
  ["weekly-report", "Collects the week's commits and issues into a report for the team.", "汇总一周的提交和问题，写成给团队的周报。"],
].map(([name, description, zh]) => ({ name, description, zh, kind: "local", agents: ["claude"], source: `${HOME}/work/secret-project/${name}` }));
const NOTED = "slides", NOTE = "For the board meeting";
SKILLS.find((s) => s.name === NOTED).note = NOTE;
// one the server finds already in the page's language, whichever that is here
const READ = { name: "house-style", description: "按团队的写作规范检查一段文字。", kind: "local", agents: ["claude"], source: `${HOME}/work/secret-project/house-style` };
const inLang = (lang, text) => (lang === "zh" && SKILLS.find((s) => s.description === text)?.zh) || `〔${lang}〕${text}`;
const fileOf = (s) => `---\nname: ${s.name}\ndescription: ${s.description}\n---\n\n# ${s.name}\n\nRead the file the user names, then answer from it.\n`;

// cur: the settings as the server holds them, and how the route behaves;
// seen: the asks for the skills' descriptions and the settings posted
function serve(lang, cur, seen) {
  const list = () => [...(cur.many ? Array.from({ length: cur.many }, (_, i) => ({ name: `skill-${i}`, description: `Skill number ${i} does a thing.`, kind: "local", agents: ["claude"] })) : SKILLS), READ];
  // where they would go now, what was said of it, and whether what was
  // translated shows, as gui's skillsMay does
  const to = () => {
    const at = cur.at || MODEL, said = cur.translateSkills, kept = Object.values(said).includes("yes");
    return { ...at, said: said[at.to] || (kept && cur.translate ? "yes" : !kept && Object.keys(said).length ? "no" : ""), kept };
  };
  const settings = () => ({
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100, version: "0.1.400", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425",
    proxyNow: "none", proxySource: "none", visionModels: [], lanURLs: [], vision: "", imageGen: "",
    titleModels: [MODEL, NEXT].map((m) => ({ id: m.model, name: m.name, provider: m.to, providerName: m.provider, icon: m.to })),
    translateAuto: (cur.at || MODEL).model, translateSkillsTo: to(), fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
    translate: cur.translate, translateOK: cur.translateOK, translateSkills: cur.translateSkills,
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
        // laid over what is kept, each for its provider
        cur.translateSkills = { ...cur.translateSkills, ...body.translateSkills };
      }
      return json(settings());
    }
    if (url.pathname === "/api/library/market/translate") {
      const body = req.postDataJSON();
      if (!body.installed) return json({ texts: body.items.map(() => "") });
      seen.asks.push(body);
      // as gui's skillAbouts does
      const none = body.items.map(() => ""), { said, kept, ...at } = to();
      if (cur.unreadable) return json({ texts: none, unanswered: true });
      if (cur.translate === "off" || said === "no" && !kept) return json({ texts: none, off: true });
      if (said === "yes" && !cur.failing) body.items.forEach((it) => { if (it.text !== READ.description) cur.had.add(it.text); });
      const texts = kept ? body.items.map((it) => (cur.had.has(it.text) ? inLang(lang, it.text) : "")) : none;
      const left = body.items.some((it, i) => !texts[i] && it.text !== READ.description);
      return json({ texts, kept, ...(said === "" && { unanswered: true, ...(left && { ask: at }) }), ...(said === "yes" && cur.failing && { failed: true }) });
    }
    if (url.pathname === "/api/library") {
      return json({
        dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
        agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json`, projectSkills: ".claude/skills" }],
        instructions: { agents: [], sets: [] }, servers: [], foundServers: [], foundSkills: [], problems: [],
        projects: cur.project ? [{ dir: `${HOME}/work/site`, name: "site", skills: { "pdf-reader": ["claude"] }, servers: {} }] : [],
        skills: structuredClone(list()).map(({ zh, ...s }) => s),
      });
    }
    if (url.pathname === "/api/library/skill") {
      const s = list().find((x) => x.name === url.searchParams.get("name"));
      return json({ file: "SKILL.md", text: fileOf(s), path: `${HOME}/.magpie/library/skills/${s.name}`, files: ["SKILL.md"], about: s.description });
    }
    if (url.pathname.startsWith("/api/library/market/")) return json({ items: [] });
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], excluded: [], gateway: { running: true, window: true }, plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

const until = async (page, f, what) => {
  for (let i = 0; i < 160; i++) { if (await f()) return; await page.waitForTimeout(50); }
  assert.fail("waited for " + what);
};
const LIB = "#view-library";
// each row's line under its name, and that line's tooltip
const rows = (page) => page.locator(`${LIB} .lib-skill`).evaluateAll((rs) => Object.fromEntries(rs.map((r) => {
  const sub = r.querySelector(".who > .sub");
  return [r.querySelector(".who > .name").firstChild.textContent, { text: sub.textContent, title: sub.title }];
})));
// the question over the list, its words and whether it fits
const line = (page) => page.evaluate((scope) => {
  const l = [...document.querySelectorAll(scope + " .tr-ask")].find((x) => !x.hidden && x.getClientRects().length > 0);
  const r = l?.getBoundingClientRect(), box = document.querySelector(scope).getBoundingClientRect();
  return {
    shown: !!l, q: l?.querySelector(".tr-ask-q")?.textContent, buttons: l ? [...l.querySelectorAll("button")].map((b) => b.textContent) : [],
    // its words and its first button start together where it wraps
    starts: l ? [l.querySelector(".tr-ask-q"), l.querySelector("button")].map((e) => { const x = document.createRange(); x.selectNodeContents(e); return x.getClientRects()[0].left; }) : [],
    wraps: l ? l.querySelector("button").offsetTop > l.querySelector(".tr-ask-q").offsetTop + 4 : false,
    inside: !l || (r.left >= box.left - 1 && r.right <= box.right + 1),
    over: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  };
}, LIB);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the installed skills' descriptions are translated once the user says so`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shoot = async (page, lang, name, row) => {
      if (!process.env.ARTIFACT_DIR || lang !== "zh") return;
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.locator("#status:empty").waitFor({ state: "attached" }); // "Saved" gone from over the foot
      if (row) { await page.mouse.move(2, 2); await row.evaluate((r) => r.scrollIntoView({ block: "center" })); }
      await settled(page);
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${name}-${page.viewportSize().width}.png`) });
    };
    const open = async (lang, width, over, url = "/?view=library") => {
      const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
      await context.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "library"); } catch {} });
      const page = await context.newPage();
      page.setDefaultTimeout(8000);
      page.setDefaultNavigationTimeout(60000);
      page.errors = [];
      page.on("pageerror", (e) => page.errors.push(e.message));
      const cur = { translate: "", translateOK: false, translateSkills: {}, had: new Set(), ...over }, seen = { asks: [], posts: [] };
      await page.route("**/*", serve(lang, cur, seen));
      await page.goto("http://magpie.test" + url);
      return { page, cur, seen, close: async () => { assert.deepEqual(page.errors, []); await context.close(); } };
    };
    const press = async (page, loc) => {
      await reach(page, loc);
      const scrolls = () => page.evaluate(() => [...document.querySelectorAll("*")].filter((e) => e.scrollTop).map((e) => (e.id || e.className) + ":" + e.scrollTop).join(" "));
      const top = await scrolls();
      await loc.click();
      await page.waitForTimeout(150);
      assert.equal(await scrolls(), top, "a click never scrolls the page");
    };
    const asWritten = async (page) => {
      const all = await rows(page);
      for (const s of SKILLS) assert.equal(all[s.name].text, s.note || s.description, `${s.name} is shown as written`);
      for (const s of SKILLS) assert.equal(all[s.name].title, [s.note, s.description].filter(Boolean).join("\n\n"));
    };

    for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) for (const width of [420, 980]) {
      await t.test(`${lang}, ${width}px: asked first, then translated`, async () => {
        // the market's own question has its yes: it says nothing of these
        const { page, seen, close } = await open(lang, width, { translateOK: true });
        await page.locator(`${LIB} .lib-skill`).first().waitFor();
        if (lang === "en") {
          await page.waitForTimeout(600);
          assert.deepEqual(seen.asks, [], "in English nothing is asked");
          assert.equal((await line(page)).shown, false);
          await asWritten(page);
          return close();
        }

        await until(page, async () => (await line(page)).shown, "the question");
        const l = await line(page);
        assert.equal(l.q, tr(lang, "Translate these skills' descriptions into this language? Only the descriptions are sent, to {model}.", { model: "GPT-5 mini · OpenAI" }));
        if (lang === "zh") assert.equal(l.q, "要把这些技能的介绍翻译成简体中文吗？只会把介绍发给 GPT-5 mini · OpenAI。");
        assert.deepEqual(l.buttons, [tr(lang, "Translate"), tr(lang, "Keep as written")]);
        assert(l.inside && l.over <= 0, `the question fits at ${width}px: ${JSON.stringify(l)}`);
        if (l.wraps) assert(Math.abs(l.starts[0] - l.starts[1]) < 0.6, `the question and its buttons start together: ${l.starts}`);
        await page.waitForTimeout(300);
        await asWritten(page);
        assert.equal(seen.asks.length, 1, "asked the route once, and not again while the question stands");
        assert.deepEqual(seen.posts, [], "nothing is saved before an answer");
        await shoot(page, lang, "1-question");

        await press(page, page.locator(`${LIB} .tr-ask:visible button`).nth(0));
        await until(page, async () => (await rows(page))["pdf-reader"].text === inLang(lang, SKILLS[0].description), "a translated description");
        assert.deepEqual(seen.posts, [{ ...seen.posts[0], translateSkills: { openai: "yes" } }]);
        for (const k of ["translate", "translateOK"]) assert.equal(k in seen.posts[0], false, `the yes says nothing of ${k}`);
        assert.equal((await line(page)).shown, false, "answered: the question goes");
        const all = await rows(page);
        for (const s of SKILLS) {
          const said = inLang(lang, s.description);
          assert.equal(all[s.name].text, s.note || said);
          assert(all[s.name].title.startsWith([s.note, said, s.description].filter(Boolean).join("\n\n")), `${s.name}'s tooltip has the original: ${all[s.name].title}`);
        }
        assert.equal(all[READ.name].text, READ.description, "one already in this language is left");
        assert.equal(seen.asks.length, 2, "one request for the list");
        await shoot(page, lang, "2-list");

        // only the descriptions went, each once
        for (const a of seen.asks) {
          assert.deepEqual(Object.keys(a).sort(), ["installed", "items", "lang"]);
          for (const it of a.items) assert.deepEqual(Object.keys(it), ["text"]);
        }
        assert.deepEqual(seen.asks[1].items.map((it) => it.text).sort(), [...SKILLS, READ].map((s) => s.description).sort());
        const sent = JSON.stringify(seen.asks);
        for (const s of ["secret-project", NOTE, "pdf-reader", "tester"]) assert.equal(sent.includes(s), false, `${s} went out`);

        // the filter finds one by its translation and by its original
        const filter = page.locator(`${LIB} .lib-skillq`);
        const found = async (q) => { await filter.fill(q); await page.waitForTimeout(200); return Object.keys(await rows(page)); };
        assert.deepEqual(await found(lang === "zh" ? "服务器日志" : `〔${lang}〕Reads a server`), ["log-digest"]);
        assert.deepEqual(await found("missing indexes"), ["sql-review"]);
        await found("");

        // its page: translated, the file's own words a click away, and the
        // file as it is in Edit
        const s = SKILLS[0], said = inLang(lang, s.description);
        await reach(page, page.locator(`${LIB} .lib-skill`, { hasText: s.name }));
        await page.locator(`${LIB} .lib-skill`, { hasText: s.name }).locator(".who .name").click();
        const dd = page.locator("#modal .lib-fm dd").nth(1);
        await dd.waitFor();
        await settled(page);
        const show = tr(lang, "Show original"), back = tr(lang, "Show translation");
        assert.equal(await dd.textContent(), `${said} ${show}`);
        assert.equal(await page.locator("#modal .lib-fm dd").nth(0).textContent(), s.name, "its name is never translated");
        await shoot(page, lang, "3-page-translated");
        // level with its label, the link's own height left out
        const tops = await dd.evaluate((d) => [d.previousElementSibling, d].map((e) => { const r = document.createRange(); r.selectNodeContents(e.firstChild); return r.getClientRects()[0].top; }));
        assert(Math.abs(tops[0] - tops[1]) <= 1.5, `description is level with its text: ${tops}`);
        await dd.locator("button").click();
        assert.equal(await dd.textContent(), `${s.description} ${back}`);
        await shoot(page, lang, "4-page-original");
        await dd.locator("button").click();
        assert.equal(await dd.textContent(), `${said} ${show}`);
        assert((await line(page)).over <= 0);
        await page.locator("#modal .bar button", { hasText: tr(lang, "Edit") }).first().click();
        assert.equal(await page.locator("#modal textarea.lib-skilltext").inputValue(), fileOf(s), "Edit has the file as written");
        assert.equal(seen.asks.length, 2, "nothing is asked again");
        await close();
      });

      if (lang !== "en") await t.test(`${lang}, ${width}px: Settings says which it is, and changes it`, async () => {
        const { page, cur, seen, close } = await open(lang, width, { translateOK: true }, "/?view=settings&tab=models");
        const row = page.locator("#modelsMoreList #translateRow"), said = row.locator(".translate-skills");
        await row.waitFor({ state: "attached" });
        await reach(page, page.locator("#modelsMore summary"));
        await page.locator("#modelsMore summary").click();
        assert.equal(await said.textContent(), tr(lang, "Before it translates your installed skills' descriptions, the Library asks"));
        assert.equal(await said.locator("button").count(), 0, "the question is asked over their list, not here");

        // answered no, then taken back here, and stopped again
        cur.translateSkills = { openai: "no" };
        await page.reload();
        await said.waitFor({ state: "attached" });
        await reach(page, page.locator("#modelsMore summary"));
        await page.locator("#modelsMore summary").click();
        assert.equal(await said.textContent(), `${tr(lang, "Your installed skills' descriptions stay as written")} ${tr(lang, "Translate them too")}`);
        assert.equal(await said.locator("button").getAttribute("title"), tr(lang, "Only the descriptions are sent, to {model}.", { model: "GPT-5 mini · OpenAI" }));
        await press(page, said.locator("button"));
        await until(page, async () => (await said.textContent()).startsWith(tr(lang, "Your installed skills' descriptions are translated too")), "the row to say so");
        assert.equal(seen.posts.length, 1);
        assert.deepEqual(seen.posts[0].translateSkills, { openai: "yes" });
        await shoot(page, lang, "5-settings", row);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
        await press(page, said.locator("button"));
        await until(page, async () => (await said.textContent()).startsWith(tr(lang, "Your installed skills' descriptions stay as written")), "the row to say so");
        assert.deepEqual(seen.posts[1].translateSkills, { openai: "no" });
        for (const p of seen.posts) for (const k of ["translate", "translateOK"]) assert(!(k in p) || p[k] === cur[k], `${k} is as it was`);

        // Off is off for these too, and says nothing of them
        cur.translate = "off";
        await page.reload();
        await row.waitFor({ state: "attached" });
        assert.equal(await said.count(), 0);
        await close();
      });
    }

    await t.test("a no is kept", async () => {
      const { page, cur, seen, close } = await open("zh", 980, {});
      await until(page, async () => (await line(page)).shown, "the question");
      await press(page, page.locator(`${LIB} .tr-ask:visible button`).nth(1));
      await until(page, async () => !(await line(page)).shown, "the question to go");
      assert.equal(seen.posts.length, 1);
      assert.deepEqual(seen.posts[0].translateSkills, { openai: "no" });
      for (const k of ["translate", "translateOK"]) assert.equal(k in seen.posts[0], false);
      await page.waitForTimeout(400);
      await asWritten(page);
      await page.reload();
      await page.locator(`${LIB} .lib-skill`).first().waitFor();
      await page.waitForTimeout(600);
      assert.equal((await line(page)).shown, false, "not asked again");
      await asWritten(page);
      assert.deepEqual(cur.translateSkills, { openai: "no" });
      await close();
    });

    for (const lang of ["zh", "de"]) for (const width of [420, 980]) await t.test(`${lang}, ${width}px: another provider is asked about, and what was translated stays`, async () => {
      const { page, cur, seen, close } = await open(lang, width, { translateSkills: { openai: "yes" } });
      const row = (name) => page.locator(`${LIB} .lib-skill`, { hasText: name }).locator(".who > .sub");
      await until(page, async () => (await rows(page))["pdf-reader"].text === inLang(lang, SKILLS[0].description), "the list translated");
      assert.equal((await line(page)).shown, false);

      // Automatic goes elsewhere, and one skill has no translation yet
      cur.at = NEXT;
      cur.had.delete(SKILLS[3].description);
      await page.reload();
      await until(page, async () => (await line(page)).shown, "the question again");
      const l = await line(page);
      assert.equal(l.q, tr(lang, "Translate these skills' descriptions into this language? Only the descriptions are sent, to {model}.", { model: "Kimi K2 · Moonshot" }));
      assert(l.inside && l.over <= 0, JSON.stringify(l));
      await until(page, async () => (await row("pdf-reader").textContent()) === inLang(lang, SKILLS[0].description), "what was translated");
      assert.equal(await row("sql-review").textContent(), SKILLS[3].description, "the new one is as written");
      assert.deepEqual(seen.posts, []);
      await shoot(page, lang, "6-another-provider");

      // no: kept for that one, and the translated ones stay
      await press(page, page.locator(`${LIB} .tr-ask:visible button`).nth(1));
      await until(page, async () => !(await line(page)).shown, "the question to go");
      assert.deepEqual(seen.posts.map((p) => p.translateSkills), [{ moonshot: "no" }]);
      await page.waitForTimeout(300);
      assert.equal(await row("pdf-reader").textContent(), inLang(lang, SKILLS[0].description));
      assert.equal(await row("sql-review").textContent(), SKILLS[3].description);
      await page.reload();
      await until(page, async () => (await row("pdf-reader").textContent()) === inLang(lang, SKILLS[0].description), "what was translated, after a reload");
      await page.waitForTimeout(300);
      assert.equal((await line(page)).shown, false, "not asked again");

      // Settings says so, and changes it for that provider
      await page.goto("http://magpie.test/?view=settings&tab=models");
      const said = page.locator("#modelsMoreList #translateRow .translate-skills");
      await said.waitFor({ state: "attached" });
      await reach(page, page.locator("#modelsMore summary"));
      await page.locator("#modelsMore summary").click();
      assert.equal(await said.textContent(), `${tr(lang, "No more of your installed skills' descriptions are translated; those that were stay")} ${tr(lang, "Translate them too")}`);
      assert.equal(await said.locator("button").getAttribute("title"), tr(lang, "Only the descriptions are sent, to {model}.", { model: "Kimi K2 · Moonshot" }));
      await shoot(page, lang, "7-settings-no-more", page.locator("#modelsMoreList #translateRow"));
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth));
      await press(page, said.locator("button"));
      await until(page, async () => (await said.textContent()).startsWith(tr(lang, "Your installed skills' descriptions are translated too")), "the row to say so");
      assert.deepEqual(seen.posts.at(-1).translateSkills, { moonshot: "yes" });
      // Stop is for every provider that had a yes, so none stays translated
      await press(page, said.locator("button"));
      await until(page, async () => (await said.textContent()).startsWith(tr(lang, "Your installed skills' descriptions stay as written")), "the row to say so");
      assert.deepEqual(seen.posts.at(-1).translateSkills, { moonshot: "no", openai: "no" });
      await close();
    });

    await t.test("another provider said yes to: the rest is translated, nothing goes back to as written meanwhile", async () => {
      const { page, cur, seen, close } = await open("zh", 980, { translateSkills: { openai: "yes" }, at: NEXT, had: new Set(SKILLS.slice(0, 3).map((s) => s.description)) });
      await until(page, async () => (await line(page)).shown, "the question");
      await until(page, async () => (await rows(page))["pdf-reader"].text === SKILLS[0].zh, "what was translated");
      await page.evaluate((scope) => {
        const sub = [...document.querySelectorAll(scope + " .lib-skill")].find((r) => r.textContent.includes("pdf-reader")).querySelector(".who > .sub");
        window.went = [];
        new MutationObserver(() => window.went.push(sub.textContent)).observe(sub, { childList: true, characterData: true, subtree: true });
      }, LIB);
      await press(page, page.locator(`${LIB} .tr-ask:visible button`).nth(0));
      await until(page, async () => (await rows(page))["sql-review"].text === SKILLS[3].zh, "the rest");
      assert.deepEqual(seen.posts.map((p) => p.translateSkills), [{ moonshot: "yes" }]);
      assert.deepEqual(cur.translateSkills, { openai: "yes", moonshot: "yes" });
      assert.equal((await line(page)).shown, false);
      assert((await page.evaluate(() => window.went)).every((s) => s === SKILLS[0].zh), "a translated one never went back");
      await close();
    });

    await t.test("an answer that can't be saved leaves the question", async () => {
      const { page, seen, close } = await open("zh", 980, {});
      await until(page, async () => (await line(page)).shown, "the question");
      await page.route("**/api/settings", (r) => (r.request().method() === "POST" ? r.fulfill({ status: 500, json: { error: "settings.json: unexpected end of JSON input" } }) : r.fallback()));
      await press(page, page.locator(`${LIB} .tr-ask:visible button`).nth(0));
      await page.waitForTimeout(400);
      assert.equal((await line(page)).shown, true);
      await asWritten(page);
      assert.equal(seen.asks.length, 1);
      await close();
    });

    await t.test("settings that can't be read: as written, and no question", async () => {
      const { page, seen, close } = await open("zh", 980, { unreadable: true, translateSkills: { openai: "yes" } });
      await page.locator(`${LIB} .lib-skill`).first().waitFor();
      await page.waitForTimeout(600);
      assert.equal((await line(page)).shown, false);
      await asWritten(page);
      assert.equal(seen.asks.length, 1);
      await close();
    });

    await t.test("200 skills: a few requests, behind the list; a failure isn't asked for each", async () => {
      const many = await open("zh", 980, { many: 200, translateSkills: { openai: "yes" } });
      await until(many.page, async () => many.seen.asks.length >= 11, "every description asked for");
      await many.page.waitForTimeout(400);
      assert.equal(many.seen.asks.length, 11, "201 descriptions, 20 a request");
      const sent = many.seen.asks.flatMap((a) => a.items.map((it) => it.text));
      assert.equal(new Set(sent).size, 201);
      assert.equal(sent.length, 201, "each once");
      await many.close();

      // another provider's question over them: what was translated comes for
      // the whole list, asked for once
      const next = await open("zh", 980, { many: 200, translateSkills: { openai: "yes" }, at: NEXT });
      await until(next.page, async () => next.seen.asks.length >= 11, "every description asked for");
      await next.page.waitForTimeout(400);
      assert.equal(next.seen.asks.length, 11);
      assert.equal((await line(next.page)).shown, true);
      await next.close();

      const bad = await open("zh", 980, { many: 200, translateSkills: { openai: "yes" }, failing: true });
      await until(bad.page, async () => bad.seen.asks.length === 1, "the first request");
      await bad.page.waitForTimeout(700);
      assert.equal(bad.seen.asks.length, 1, "the rest wait");
      // the list drawn again (another part and back) doesn't ask again
      await bad.page.evaluate(() => { document.querySelector('button[data-view="plugins"]').click(); });
      await bad.page.waitForTimeout(200);
      await bad.page.evaluate(() => { document.querySelector('button[data-view="library"]').click(); });
      await bad.page.waitForTimeout(500);
      assert.equal(bad.seen.asks.length, 1, "nor when the list is drawn again");
      await bad.close();
    });

    await t.test("a skill a project has is translated in its card too", async () => {
      const { page, close } = await open("zh", 980, { project: true, translateSkills: { openai: "yes" } });
      const card = page.locator(`${LIB} .lib-project`);
      await reach(page, card.locator(".lib-projhead"));
      await card.locator(".lib-projhead .who > .name").click();
      const sub = card.locator(".lib-projskill .who .sub").first();
      await until(page, async () => (await sub.textContent()) === SKILLS[0].zh, "its description in Chinese");
      assert((await sub.getAttribute("title")).includes(SKILLS[0].description));
      await close();
    });
  });
}
