// Run with Node's test runner and Playwright on the module path; see README.md.
// seeridia on X: many skills tell the agent to run another skill of their
// own repository. mattpocock/skills' grill-with-docs says to call grilling
// and domain-modeling, and grill-me grilling; added alone, they do
// nothing. Where a skill is added, the picker says what a picked one calls
// under the list, in words with a link that picks those too (Find skills
// and a repository's sheet in Discover); in the Library a skill that calls
// one the library hasn't, or has and doesn't give its agents, says so on a
// line under its name, with Add or Give, and so does its sheet when it is
// opened (seeridia again: "本地启动（打开这个 skill）的时候也应该提示"), a
// skill added from a folder on this computer as one from GitHub. Nothing
// is added unasked. Every language, wide and narrow, both engines. No
// backend: the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
// the repository's real SKILL.md files, as the Go tests read them
const repo = path.resolve(__dirname, "../../library/testdata/skillcalls/mattpocock");
const HOME = "/Users/seeridia";
const P = { gwd: "skills/engineering/grill-with-docs", gm: "skills/productivity/grill-me", gr: "skills/productivity/grilling", dm: "skills/engineering/domain-modeling", tdd: "skills/engineering/tdd", h: "skills/productivity/handoff" };
// as the Library's probe of mattpocock/skills answers (skill_calls.go):
// calls are the paths of the candidates a candidate calls
const candidates = () => [
  { name: "grill-with-docs", path: P.gwd, description: "A relentless interview to sharpen a plan, which also creates docs.", calls: [P.gr, P.dm] },
  { name: "grill-me", path: P.gm, description: "A relentless interview about a plan.", calls: [P.gr] },
  { name: "grilling", path: P.gr, description: "Grill the user." },
  { name: "domain-modeling", path: P.dm, description: "Model the domain." },
  { name: "tdd", path: P.tdd, description: "Test first." },
  // calls one the library has: nothing to pick
  { name: "handoff", path: P.h, description: "Hand the work over.", calls: [P.gr] },
];
const agents = [{ id: "claude", name: "Claude Code", icon: "", skills: `${HOME}/.claude/skills` }, { id: "codex", name: "Codex", icon: "", skills: `${HOME}/.codex/skills` }];
const gh = (name, p, extra) => ({ name, description: `About ${name}`, kind: "github", repo: "mattpocock/skills", source: `https://github.com/mattpocock/skills/tree/main/${p}`, agents: ["claude"], ...extra });
const skills = () => [
  gh("grill-with-docs", P.gwd, { calls: [{ name: "grilling", path: P.gr }, { name: "domain-modeling", path: P.dm }] }),
  gh("grill-me", P.gm, { agents: ["claude", "codex"], calls: [{ name: "handoff", have: "handoff", lacks: ["codex"] }] }),
  gh("handoff", P.h),
  gh("tdd", P.tdd),
];
const items = [{ id: "mattpocock/skills/grill-with-docs", name: "grill-with-docs", source: "mattpocock/skills", skillId: "grill-with-docs", installs: 100, icon: "" },
  { id: "mattpocock/skills/tdd", name: "tdd", source: "mattpocock/skills", skillId: "tdd", installs: 90, icon: "" }];

function serve(lang, st) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    const library = () => ({
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, agents,
      instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], newSkills: [], skills: st.skills,
    });
    if (url.pathname === "/api/library") return json(library());
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(items) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/market/about") return json({});
    if (url.pathname === "/api/library/skill") {
      const s = st.skills.find((x) => x.name === url.searchParams.get("name"));
      const dir = s.kind === "folder" ? s.source : `${HOME}/.magpie/library/skills/${s.name}`;
      return json({ file: "SKILL.md", files: ["SKILL.md"], path: `${dir}/SKILL.md`, text: await fs.readFile(path.join(repo, P[s.key], "SKILL.md"), "utf8") });
    }
    if (url.pathname === "/api/library/skills/probe") return json({ source: "mattpocock/skills", kind: "github", candidates: candidates().map((c) => c.name === "grilling" ? { ...c, have: st.haveGrilling } : c) });
    if (url.pathname.startsWith("/api/library/skills/") && req.method() === "POST" && !url.pathname.endsWith("/probe")) {
      st.posts.push([url.pathname.replace("/api/library/", ""), req.postDataJSON()]);
      st.after?.(url.pathname.replace("/api/library/", ""));
      return json({ ...library(), result: { changed: [], problems: [], installed: ["grilling", "domain-modeling"] } });
    }
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// the words in each language (plugins/library/i18n.js); {names} is the
// language's own list of the names
const words = {
  en: { one: "{skill} calls {names}.", many: "The skills you picked call {names}.", pickIt: "Pick it too", pickThem: "Pick them too", missing: "Calls {names}, not in the library yet.", addThem: "Add them too", ungiven: "Calls {names}, not given to {agents}.", giveIt: "Give it too", install: "Install {n} skills" },
  zh: { one: "{skill} 会调用 {names}。", many: "所选技能会调用 {names}。", pickIt: "一并选上", pickThem: "一并选上", missing: "会调用 {names}，资源库里还没有。", addThem: "一并添加", ungiven: "会调用 {names}，{agents} 还没有启用。", giveIt: "一并启用", install: "安装 {n} 个技能" },
  "zh-TW": { one: "{skill} 會呼叫 {names}。", many: "所選技能會呼叫 {names}。", pickIt: "一併選取", pickThem: "一併選取", missing: "會呼叫 {names}，資源庫裡還沒有。", addThem: "一併加入", ungiven: "會呼叫 {names}，{agents} 還沒有啟用。", giveIt: "一併啟用", install: "安裝 {n} 個技能" },
  ja: { one: "{skill} は {names} を呼び出します。", many: "選んだスキルは {names} を呼び出します。", pickIt: "これも選ぶ", pickThem: "これらも選ぶ", missing: "{names} を呼び出しますが、まだライブラリにありません。", addThem: "これらも追加", ungiven: "{names} を呼び出しますが、{agents} では有効になっていません。", giveIt: "これも有効にする", install: "{n} 個のスキルをインストール" },
  de: { one: "{skill} ruft {names} auf.", many: "Die gewählten Skills rufen {names} auf.", pickIt: "Auch auswählen", pickThem: "Auch auswählen", missing: "Ruft {names} auf, noch nicht in der Bibliothek.", addThem: "Auch hinzufügen", ungiven: "Ruft {names} auf, für {agents} nicht aktiviert.", giveIt: "Auch aktivieren", install: "{n} Skills installieren" },
};
const fill = (s, v) => s.replace(/\{(\w+)\}/g, (_, k) => v[k]);

async function open(browser, lang, width, part, st) {
  const ctx = await browser.newContext({ viewport: { width, height: 820 }, reducedMotion: "reduce" });
  await ctx.addInitScript((p) => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", p); } catch {} }, part);
  const page = await ctx.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, st));
  await page.goto("http://magpie.test/?view=library");
  // the page's own list of names, as Intl.ListFormat makes it in this language
  const list = (names) => page.evaluate(([l, n]) => new Intl.ListFormat(l).format(n), [lang, names]);
  return { ctx, page, errors, list };
}

// nothing of the hint goes past its box: the words cut short, never the link
async function fits(line) {
  return line.evaluate((l) => {
    const b = l.getBoundingClientRect(), box = (l.closest(".lib-probe, .mk-repopicks, .lib-skill") || l.parentElement).getBoundingClientRect();
    const link = l.querySelector("button.link").getBoundingClientRect();
    return b.right <= box.right + 0.5 && link.right <= box.right + 0.5 && link.width > 10;
  });
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a skill that calls others of its repository says so where it is added", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const width of [980, 420]) for (const lang of Object.keys(words)) {
      const w = words[lang];
      await t.test(`Find skills, ${lang} at ${width}px`, async () => {
        const st = { skills: [], posts: [], haveGrilling: false };
        const { ctx, page, errors, list } = await open(browser, lang, width, "library", st);
        const src = page.locator('#view-library input[data-lib="source"]');
        await src.fill("mattpocock/skills");
        await src.press("Enter");
        const probe = page.locator("#view-library .lib-probe");
        const row = (n) => probe.locator(".lib-pick", { has: page.locator(".name", { hasText: new RegExp("^" + n + "$") }) });
        await row("grill-with-docs").waitFor();
        const hint = probe.locator(".lib-callspick");
        const go = probe.locator(".lib-probefoot button.primary");
        // six to pick from: none is picked for you, and nothing is said
        assert.equal(await probe.locator(".lib-pick input:checked").count(), 0);
        assert.equal(await hint.isVisible(), false);
        // one that calls nothing says nothing
        await row("tdd").locator("input").check();
        assert.equal(await hint.isVisible(), false);
        await row("tdd").locator("input").uncheck();
        // grill-with-docs alone: the two it calls, named, picked only on the click
        await row("grill-with-docs").locator("input").check();
        await hint.waitFor();
        assert.equal((await hint.locator("span").textContent()).trim(), fill(w.one, { skill: "grill-with-docs", names: await list(["grilling", "domain-modeling"]) }));
        assert.equal((await hint.locator("button.link").textContent()).trim(), w.pickThem);
        assert(await fits(hint), "the hint goes past the list");
        assert.equal(await row("grilling").locator("input").isChecked(), false, "picked unasked");
        await hint.locator("button.link").click();
        assert.equal(await row("grilling").locator("input").isChecked(), true);
        assert.equal(await row("domain-modeling").locator("input").isChecked(), true);
        assert.equal(await hint.isVisible(), false, "the hint stays once they are picked");
        assert.equal((await go.textContent()).trim(), fill(w.install, { n: 3 }));
        // grilling unpicked again: named alone; grill-me picked too, both call it
        await row("grilling").locator("input").uncheck();
        assert.equal((await hint.locator("span").textContent()).trim(), fill(w.one, { skill: "grill-with-docs", names: "grilling" }));
        assert.equal((await hint.locator("button.link").textContent()).trim(), w.pickIt);
        await row("grill-me").locator("input").check();
        assert.equal((await hint.locator("span").textContent()).trim(), fill(w.many, { names: "grilling" }));
        // handoff calls grilling too, and isn't counted till it is picked
        await hint.locator("button.link").click();
        assert.equal(await hint.isVisible(), false);
        await go.click();
        await probe.waitFor({ state: "detached" });
        assert.deepEqual(st.posts.map(([a, b]) => [a, [...b.paths].sort()]), [["skills/install", [P.dm, P.gm, P.gr, P.gwd].sort()]]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`Find skills, one it calls in the library already, ${lang} at ${width}px`, async () => {
        const st = { skills: [], posts: [], haveGrilling: true };
        const { ctx, page, errors } = await open(browser, lang, width, "library", st);
        const src = page.locator('#view-library input[data-lib="source"]');
        await src.fill("mattpocock/skills");
        await src.press("Enter");
        const probe = page.locator("#view-library .lib-probe");
        const row = (n) => probe.locator(".lib-pick", { has: page.locator(".name", { hasText: new RegExp("^" + n + "$") }) });
        await row("handoff").waitFor();
        await row("handoff").locator("input").check();
        await row("grill-me").locator("input").check();
        assert.equal(await probe.locator(".lib-callspick").isVisible(), false, "named one the library has");
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`a repository's sheet in Discover, ${lang} at ${width}px`, async () => {
        const st = { skills: [], posts: [], haveGrilling: false };
        const { ctx, page, errors, list } = await open(browser, lang, width, "discover", st);
        await page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]').click();
        const sheet = page.locator("#modal .mk-reposheet");
        await page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 6);
        // the list's two ticked; grill-with-docs among them names what it calls
        const hint = sheet.locator(".lib-callspick");
        await hint.waitFor();
        assert.equal((await hint.locator("span").textContent()).trim(), fill(w.one, { skill: "grill-with-docs", names: await list(["grilling", "domain-modeling"]) }));
        assert(await fits(hint), "the hint goes past the sheet");
        await hint.locator("button.link").click();
        assert.equal(await hint.isVisible(), false);
        await sheet.locator(".bar .primary").click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(st.posts.map(([a, b]) => [a, [...b.paths].sort()]), [["skills/install", [P.dm, P.gr, P.gwd, P.tdd].sort()]]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`the Library's rows, ${lang} at ${width}px`, async () => {
        const st = { skills: skills(), posts: [] };
        const { ctx, page, errors, list } = await open(browser, lang, width, "library", st);
        const v = page.locator("#view-library");
        const row = (n) => v.locator(".lib-skill", { has: page.locator(".name", { hasText: new RegExp("^" + n) }) });
        await row("grill-with-docs").waitFor();
        const line = (n) => row(n).locator(".lib-callsline");
        assert.equal((await line("grill-with-docs").locator(".note").textContent()).trim(), fill(w.missing, { names: await list(["grilling", "domain-modeling"]) }));
        assert.equal((await line("grill-with-docs").locator("button.link").textContent()).trim(), w.addThem);
        assert.equal((await line("grill-me").locator(".note").textContent()).trim(), fill(w.ungiven, { names: "handoff", agents: "Codex" }));
        assert.equal((await line("grill-me").locator("button.link").textContent()).trim(), w.giveIt);
        assert.equal(await line("handoff").count(), 0);
        assert.equal(await line("tdd").count(), 0);
        // every line of the row inside its padding, as the off-here line's
        for (const n of ["grill-with-docs", "grill-me", "tdd"]) {
          const lines = await row(n).evaluate((r) => {
            const cs = getComputedStyle(r), rb = r.getBoundingClientRect();
            const bottom = rb.bottom - parseFloat(cs.borderBottomWidth) - parseFloat(cs.paddingBottom);
            return [...r.querySelectorAll(":scope > .who > *")].map((e) => { const b = e.getBoundingClientRect(); return { line: e.className, over: b.bottom - bottom, h: b.height }; });
          });
          assert.deepEqual(lines.map((l) => l.line), n === "tdd" ? ["name", "sub"] : ["name", "lib-hereline lib-callsline", "sub"], `${n}'s lines`);
          for (const l of lines) assert(l.over <= 2, `${n}'s ${l.line} is cut off at the row's bottom by ${l.over.toFixed(1)}px: ${JSON.stringify(lines)}`);
        }
        assert(await fits(line("grill-with-docs")), "the line goes past its row");
        // the row's hover actions sit over the end of its column, never
        // over the link (at 420px they hid Add)
        for (const n of ["grill-with-docs", "grill-me"]) {
          await row(n).hover();
          await row(n).locator(".lib-rowacts .lib-icon").first().waitFor();
          assert(await line(n).locator("button.link").evaluate((b) => { const r = b.getBoundingClientRect(); return b.contains(document.elementFromPoint(r.right - 2, r.top + r.height / 2)); }), `${n}'s link is under the row's actions`);
        }
        // Add and Give do only that, and open no sheet
        const posted = (p) => page.waitForResponse((r) => new URL(r.url()).pathname === "/api/library/" + p);
        await Promise.all([posted("skills/add-calls"), line("grill-with-docs").locator("button.link").click()]);
        await Promise.all([posted("skills/agents-some"), line("grill-me").locator("button.link").click()]);
        assert.deepEqual(st.posts, [["skills/add-calls", { name: "grill-with-docs" }], ["skills/agents-some", { names: ["handoff"], agents: ["codex"], on: true }]]);
        assert.equal(await page.locator("#modal .lib-editor").count(), 0, "a click on the line opened the skill");
        assert.deepEqual(errors, []);
        await ctx.close();
      });

      await t.test(`a skill opened, added from a folder, ${lang} at ${width}px`, async () => {
        // a clone of mattpocock/skills on this computer: grill-with-docs and
        // grill-me linked from it, as the Library answers for a folder
        // (skill_calls.go callViews): neither has what it calls yet
        const dir = `${HOME}/code/skills/`;
        const fold = (key, name, agents, extra) => ({ key, name, description: `About ${name}`, kind: "folder", source: dir + P[key], agents, ...extra });
        const st = { posts: [], skills: [
          fold("gwd", "grill-with-docs", ["claude"], { calls: [{ name: "grilling", path: P.gr }, { name: "domain-modeling", path: P.dm }] }),
          fold("gm", "grill-me", ["codex"], { calls: [{ name: "grilling", path: P.gr }] }),
        ] };
        // Add links the two for Claude Code, so grill-me's grilling is in
        // the library and not given to Codex; Give gives it
        st.after = (p) => {
          if (p === "skills/add-calls") st.skills = [fold("gwd", "grill-with-docs", ["claude"]), fold("gm", "grill-me", ["codex"], { calls: [{ name: "grilling", have: "grilling", lacks: ["codex"] }] }),
            fold("gr", "grilling", ["claude"]), fold("dm", "domain-modeling", ["claude"])];
          if (p === "skills/agents-some") st.skills = st.skills.map((s) => s.name === "grilling" ? { ...s, agents: ["claude", "codex"] } : { ...s, calls: undefined });
        };
        const { ctx, page, errors, list } = await open(browser, lang, width, "library", st);
        const v = page.locator("#view-library");
        const row = (n) => v.locator(".lib-skill", { has: page.locator(".name", { hasText: new RegExp("^" + n) }) });
        await row("grill-with-docs").waitFor();
        assert.equal((await row("grill-with-docs").locator(".lib-callsline .note").textContent()).trim(), fill(w.missing, { names: await list(["grilling", "domain-modeling"]) }));
        const sheet = page.locator("#modal .lib-skillfile"), line = sheet.locator(".lib-skillcalls .lib-callsline");
        // the whole line in the sheet, under where it came from, its words
        // not cut short, and the reader's file under it
        const whole = () => line.evaluate((l) => {
          const box = l.closest(".dialog").getBoundingClientRect(), b = l.getBoundingClientRect(), src = l.closest(".lib-skillfile").querySelector(".lib-skillsrc").getBoundingClientRect();
          return { inside: b.left >= box.left - 0.5 && b.right <= box.right + 0.5, under: b.top >= src.bottom - 0.5, cut: [...l.querySelectorAll(".note")].some((n) => n.scrollWidth > n.clientWidth + 1) };
        });
        await row("grill-with-docs").locator(".name").click();
        await sheet.locator(".lib-mdview").waitFor();
        assert.equal((await line.locator(".note").textContent()).trim(), fill(w.missing, { names: await list(["grilling", "domain-modeling"]) }));
        assert.equal((await line.locator("button.link").textContent()).trim(), w.addThem);
        assert.deepEqual(await whole(), { inside: true, under: true, cut: false });
        assert.equal(st.posts.length, 0, "added unasked");
        // Add brings the two, and the sheet, still open, says nothing more
        await line.locator("button.link").click();
        await line.waitFor({ state: "detached" });
        assert.equal(await sheet.isVisible(), true, "Add closed the sheet");
        assert.deepEqual(st.posts, [["skills/add-calls", { name: "grill-with-docs" }]]);
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        // grill-me's grilling, now in the library, isn't Codex's: said in its sheet
        await row("grill-me").locator(".name").click();
        await sheet.locator(".lib-mdview").waitFor();
        assert.equal((await line.locator(".note").textContent()).trim(), fill(w.ungiven, { names: "grilling", agents: "Codex" }));
        assert.equal((await line.locator("button.link").textContent()).trim(), w.giveIt);
        assert.deepEqual(await whole(), { inside: true, under: true, cut: false });
        await line.locator("button.link").click();
        await line.waitFor({ state: "detached" });
        assert.deepEqual(st.posts[1], ["skills/agents-some", { names: ["grilling"], agents: ["codex"], on: true }]);
        // one that calls nothing says nothing in its sheet
        await page.keyboard.press("Escape");
        await sheet.waitFor({ state: "detached" });
        await row("grilling").locator(".name").click();
        await sheet.locator(".lib-mdview").waitFor();
        assert.equal(await sheet.locator(".lib-callsline").count(), 0);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
