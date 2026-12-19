// Run with Node's test runner and Playwright on the module path; see README.md.
// skills.sh lists a repository's skills one by one (Ethereal499 on X:
// mattpocock/skills' all apart). Two or more from one repository are one
// card, the repository, where it first comes; a repository with one skill
// listed, and magpie's own, keep their own cards. Opened, the card lists
// the repository's skills, the whole repository once Find skills has read
// it, the list's ticked, and installs the ones picked in one go. A
// repository too big to read whole keeps the list's skills, each installed
// as its card's Add does. The repository read after the sheet opened is
// not a change: closed or left untouched it asks no Discard (as the
// provider editor's late fields, @iXerol on X); a box unticked does.
// Every language, a narrow window, both engines.
// No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/tester";
const mp = (id, installs) => ({ id: `mattpocock/skills/${id}`, name: id, source: "mattpocock/skills", skillId: id, installs, icon: "" });
const items = [
  { id: "magpie-community/plugins/magpie-quota", name: "magpie-quota", source: "magpie-community/plugins", skillId: "magpie-quota", installs: 0, official: true, featured: true, icon: "", description: "Check what is left of every subscription." },
  { id: "magpie-community/plugins/magpie-setup", name: "magpie-setup", source: "magpie-community/plugins", skillId: "magpie-setup", installs: 0, official: true, featured: true, icon: "", description: "Set magpie up." },
  mp("tdd", 3000),
  { id: "acme/skills/pdf", name: "pdf", source: "acme/skills", skillId: "pdf", installs: 1200, icon: "" },
  mp("grill-me", 2000),
  mp("write-a-prd", 1000),
];
// the whole repository, as Find skills reads it: two more than the list
// has, one of them in the library already
const candidates = [
  { name: "tdd", path: "skills/tdd", description: "Test first." },
  { name: "grill-me", path: "skills/grill-me", description: "Asks hard questions." },
  { name: "write-a-prd", path: "skills/write-a-prd", description: "Writes a PRD." },
  { name: "triage", path: "skills/triage", description: "Triage issues: reads each new one, asks for what is missing, labels it, links the ones it repeats, and says which can wait and which cannot, so the list stays short and every report gets an answer." },
  { name: "caveman", path: "skills/caveman", description: "Talks less.", have: true },
];
const words = {
  en: { skills: "3 skills", five: "5 skills", choose: "Choose…", install: "Install {n} skills", one: "Install 1 skill" },
  zh: { skills: "3 个技能", five: "5 个技能", choose: "选择…", install: "安装 {n} 个技能", one: "安装 1 个技能" },
  "zh-TW": { skills: "3 個技能", five: "5 個技能", choose: "選擇…", install: "安裝 {n} 個技能", one: "安裝 1 個技能" },
  ja: { skills: "3 件のスキル", five: "5 件のスキル", choose: "選択…", install: "{n} 個のスキルをインストール", one: "1 個のスキルをインストール" },
  de: { skills: "3 Skills", five: "5 Skills", choose: "Auswählen…", install: "{n} Skills installieren", one: "1 Skill installieren" },
};

function serve(lang, st) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    const library = () => ({
      dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
      agents: st.agents || [{ id: "claude", name: "Claude Code", icon: "claudecode-color", skills: `${HOME}/.claude/skills`, mcp: `${HOME}/.claude.json` }],
      instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [],
    });
    if (url.pathname === "/api/library") return json(library());
    if (url.pathname === "/api/library/market/skills") return json({ items: structuredClone(items) });
    if (url.pathname === "/api/library/market/servers") return json({ items: [] });
    if (url.pathname === "/api/library/market/about") {
      const { ids } = route.request().postDataJSON();
      st.about.push(...ids);
      return json(Object.fromEntries(ids.map((id) => [id, `About ${id}`])));
    }
    if (url.pathname === "/api/library/skills/probe") {
      st.probed.push(route.request().postDataJSON().source);
      await st.probeGate;
      if (st.tooBig) return json({ error: "mattpocock/skills is too big to download" }, 400);
      return json({ source: "mattpocock/skills", kind: "github", candidates: structuredClone(st.candidates || candidates) });
    }
    if (url.pathname === "/api/library/skills/install" || url.pathname === "/api/library/market/skill") {
      st.installs.push([url.pathname.replace("/api/library/", ""), route.request().postDataJSON()]);
      return json({ ...library(), result: { added: [] } });
    }
    if (url.pathname === "/api/library/icon") return route.fulfill({ status: 404, body: "" });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

async function open(engine, lang, t, st, width = 420) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  t.after(() => browser.close());
  const context = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, st));
  await page.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); localStorage.setItem("magpie.skillPart", "discover"); } catch {} });
  await page.goto("http://magpie.test/?view=library");
  return { page, errors };
}

const gate = () => { let go; const p = new Promise((ok) => { go = ok; }); return [p, go]; };

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the last skill stays visible above wrapped agent choices`, async (t) => {
    const agents = Object.entries({ claude: "Claude Code", codex: "Codex", agy: "Antigravity CLI", antigravity: "Antigravity", opencode: "OpenCode", pi: "Pi", cursor: "Cursor", copilot: "GitHub Copilot", kimi: "Kimi Code", grok: "Grok Build", trae: "TRAE CN" })
      .map(([id, name]) => ({ id, name, skills: `${HOME}/.${id}/skills` }));
    const many = Array.from({ length: 68 }, (_, i) => ({ name: `skill-${i}`, path: `skills/${i}`, description: `Description of skill ${i}` }));
    const { page } = await open(engine, "zh", t, { agents, candidates: many, about: [], probed: [] }, 610);
    await page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]').click();
    const sheet = page.locator("#modal .mk-reposheet");
    await sheet.getByText("Description of skill 67", { exact: true }).waitFor({ state: "attached" });
    for (const height of [490, 630]) {
      await page.setViewportSize({ width: 610, height });
      const bounds = await sheet.evaluate((s) => {
        const list = s.querySelector(".lib-picks");
        list.scrollTop = list.scrollHeight;
        const sub = list.lastElementChild.querySelector(".sub");
        const last = sub.getBoundingClientRect();
        const agents = s.querySelector(".lib-agents").getBoundingClientRect();
        return { visible: sub.contains(document.elementFromPoint(last.left + 2, last.bottom - 1)),
          listBottom: list.getBoundingClientRect().bottom, agentsTop: agents.top, agentsBottom: agents.bottom, footerTop: s.querySelector(".bar").getBoundingClientRect().top };
      });
      assert(bounds.visible, `last description is covered at ${height}px: ${JSON.stringify(bounds)}`);
      assert(bounds.listBottom <= bounds.agentsTop + 1 && bounds.agentsBottom <= bounds.footerTop + 1, `agent choices overlap at ${height}px: ${JSON.stringify(bounds)}`);
    }
  });
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    const w = words[lang];
    test(`${engine} ${lang}: a repository's skills are one card, opened to pick all or a few`, async (t) => {
      const [probeGate, letProbe] = gate();
      const st = { about: [], probed: [], installs: [], probeGate };
      const { page, errors } = await open(engine, lang, t, st);
      const box = page.locator('#view-library .mk[data-market="skills"]');
      const repo = box.locator('.mk-card[data-id="repo:mattpocock/skills"]');
      await repo.waitFor();
      // where its first skill came, after magpie's own two, before acme's
      assert.deepEqual(await box.locator(".mk-card").evaluateAll((cs) => cs.map((c) => c.dataset.id)),
        ["magpie-community/plugins/magpie-quota", "magpie-community/plugins/magpie-setup", "repo:mattpocock/skills", "acme/skills/pdf"]);
      assert.equal((await repo.locator(".mk-title").textContent()).trim(), "mattpocock/skills");
      assert.equal((await repo.locator(".mk-count").textContent()).trim(), w.skills);
      assert.equal((await repo.locator(".mk-desc").textContent()).trim(), "tdd, grill-me, write-a-prd");
      assert.equal((await repo.locator(".mk-installs").textContent()).trim(), "6K");
      assert.equal((await repo.locator(".mk-add").textContent()).trim(), w.choose);
      // only a skill's own card asks for its about
      await page.waitForFunction(() => !document.querySelector(".mk-desc.wait"));
      assert.deepEqual(st.about, ["acme/skills/pdf"]);
      // the card fits the narrow window
      assert(await repo.evaluate((c) => c.getBoundingClientRect().right <= document.documentElement.clientWidth));

      await repo.click();
      const sheet = page.locator("#modal .mk-reposheet");
      await sheet.waitFor();
      const rows = sheet.locator(".lib-pick");
      const go = sheet.locator(".bar .primary");
      // the list's three at once, ticked, while the repository is read
      await sheet.locator(".mk-repowait").waitFor();
      assert.equal(await rows.count(), 3);
      assert.equal(await sheet.locator(".lib-pick input:checked").count(), 3);
      assert.equal((await go.textContent()).trim(), w.install.replace("{n}", 3));
      letProbe();
      await page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 5);
      assert.deepEqual(st.probed, ["mattpocock/skills"]);
      assert.equal(await sheet.locator(".mk-repowait").count(), 0);
      // the card behind now counts what the sheet lists, not skills.sh
      assert.equal((await repo.locator(".mk-count").textContent()).trim(), w.five);
      // the list's still ticked, the rest not, the one had greyed
      assert.deepEqual(await rows.evaluateAll((rs) => rs.map((r) => [r.querySelector(".name").textContent, r.querySelector("input").checked, r.querySelector("input").disabled])),
        [["tdd", true, false], ["grill-me", true, false], ["write-a-prd", true, false], ["triage", false, false], ["caveman", false, true]]);
      // Select all takes every one not had; then a few
      await sheet.locator(".mk-repoall").click();
      assert.equal((await go.textContent()).trim(), w.install.replace("{n}", 4));
      await sheet.locator(".mk-repoall").click();
      assert.equal(await go.isDisabled(), true);
      await rows.nth(1).locator("input").check();
      await rows.nth(3).locator("input").check();
      assert.equal((await go.textContent()).trim(), w.install.replace("{n}", 2));
      // the sheet fits the narrow window
      assert(await go.evaluate((b) => b.getBoundingClientRect().right <= document.documentElement.clientWidth));
      await go.click();
      await sheet.waitFor({ state: "detached" });
      assert.deepEqual(st.installs, [["skills/install", { source: "mattpocock/skills", paths: ["skills/grill-me", "skills/triage"], agents: ["claude"] }]]);
      // drawn again, the card keeps the sheet's count
      assert.equal((await repo.locator(".mk-count").textContent()).trim(), w.five);
      // opened again, the sheet lists the read repository at once, the
      // two just installed greyed, while it is read again
      const [again, letAgain] = gate();
      st.probeGate = again;
      await repo.click();
      await sheet.waitFor();
      assert.equal(await sheet.locator(".mk-repowait").count(), 0);
      assert.deepEqual(await rows.evaluateAll((rs) => rs.map((r) => [r.querySelector(".name").textContent, r.querySelector("input").checked, r.querySelector("input").disabled])),
        [["tdd", true, false], ["grill-me", false, true], ["write-a-prd", true, false], ["triage", false, true], ["caveman", false, true]]);
      letAgain();
      await page.waitForFunction(() => document.querySelector("#modal .mk-reposheet") && !document.querySelector(".mk-repowait"));
      assert.equal(st.probed.length, 2);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a repository too big to read whole keeps the list's skills, each installed by itself`, async (t) => {
      const st = { about: [], probed: [], installs: [], probeGate: Promise.resolve(), tooBig: true };
      const { page, errors } = await open(engine, lang, t, st);
      const repo = page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]');
      await repo.locator(".mk-add").click();
      const sheet = page.locator("#modal .mk-reposheet");
      await sheet.locator(".mk-repoerr").waitFor();
      assert.match(await sheet.locator(".mk-repoerr").textContent(), /too big to download/);
      const rows = sheet.locator(".lib-pick");
      assert.equal(await rows.count(), 3);
      await rows.nth(1).locator("input").uncheck();
      await sheet.locator(".bar .primary").click();
      await sheet.waitFor({ state: "detached" });
      assert.deepEqual(st.installs, [
        ["market/skill", { source: "mattpocock/skills", id: "tdd", agents: ["claude"] }],
        ["market/skill", { source: "mattpocock/skills", id: "write-a-prd", agents: ["claude"] }],
      ]);
      assert.deepEqual(errors, []);
    });

    // AXmake110 on X: in a window wider than a phone's, each skill's name
    // and about stood against the sheet's right edge, far from its tick:
    // the row is a label, and an editor's labels (a form's names, beside
    // their fields) are set right. Each row reads from its tick, as every
    // other list does; an about long enough to wrap, each of its lines too.
    test(`${engine} ${lang}: a repository's skills read from their ticks in a wide window`, async (t) => {
      const st = { about: [], probed: [], installs: [], probeGate: Promise.resolve() };
      const { page, errors } = await open(engine, lang, t, st, 1100);
      await page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]').click();
      const sheet = page.locator("#modal .mk-reposheet");
      await page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 5);
      const rows = await sheet.locator(".lib-pick").evaluateAll((rs) => rs.map((r) => {
        const lines = (e) => { const g = document.createRange(); g.selectNodeContents(e); return [...g.getClientRects()].filter((x) => x.width > 0).map((x) => Math.round(x.left)); };
        return { name: r.querySelector(".name").textContent, row: r.getBoundingClientRect().width, tick: r.querySelector("input").getBoundingClientRect().right, nameAt: lines(r.querySelector(".name")), subAt: lines(r.querySelector(".sub")) };
      }));
      assert.equal(rows.length, 5);
      // triage's about wraps, so its second line is measured too
      assert(rows.find((r) => r.name === "triage").subAt.length >= 2);
      for (const r of rows) {
        // the row is wide, so a name set right would be hundreds of px off
        assert(r.row > 500, `${r.name}: row ${r.row}px wide`);
        // the gap between tick and words is the row's 10px
        const at = r.nameAt[0];
        assert(at - r.tick >= 6 && at - r.tick <= 14, `${r.name}: name ${at - r.tick}px from its tick`);
        for (const x of r.subAt) assert(Math.abs(x - at) <= 1, `${r.name}: about's line at ${x}, name at ${at}`);
      }
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: the repository read after the sheet opened asks no Discard; a box unticked does`, async (t) => {
      const [probeGate, letProbe] = gate();
      const st = { about: [], probed: [], installs: [], probeGate };
      const { page, errors } = await open(engine, lang, t, st);
      const repo = page.locator('#view-library .mk-card[data-id="repo:mattpocock/skills"]');
      const sheet = page.locator("#modal .mk-reposheet"), modal = page.locator("#modal"), ask = page.getByRole("alertdialog");
      const five = () => page.waitForFunction(() => document.querySelectorAll("#modal .mk-reposheet .lib-pick").length === 5);
      const leave = async (asked, how = () => page.keyboard.press("Escape")) => {
        await how();
        await Promise.race([modal.waitFor({ state: "hidden" }), ask.waitFor()]);
        assert.equal(await ask.count(), asked ? 1 : 0, asked ? "Discard asked" : "no Discard asked");
      };
      // the card's click as one event: on a loaded box a pointer's press
      // landed on the card and its release on another element (the page
      // drew again between them), which is no click at all
      const pick = async () => { await repo.waitFor(); await repo.dispatchEvent("click"); };
      await page.waitForFunction(() => !document.querySelector(".mk-desc.wait"));
      // read while the sheet is open
      await pick();
      await sheet.locator(".mk-repowait").waitFor();
      letProbe();
      await five();
      await leave(false);
      // read before: drawn as it opens, and read again behind it
      await pick();
      await five();
      await page.waitForFunction(() => !document.querySelector(".mk-repowait"));
      await leave(false);
      // a box unticked is a change
      await pick();
      await five();
      await sheet.locator(".lib-pick input").first().uncheck();
      await leave(true);
      await ask.getByRole("button", { name: await page.evaluate(() => t("Discard")), exact: true }).click();
      await modal.waitFor({ state: "hidden" });
      // left for another page, untouched
      await pick();
      await five();
      await leave(false, () => page.evaluate(() => show("providers")));
      assert.equal(await page.locator("#view-providers").isVisible(), true);
      assert.deepEqual(st.installs, []);
      assert.deepEqual(errors, []);
    });
  }
}
