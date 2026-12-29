// Run with Node's test runner and Playwright on the module path; see README.md.
// normalcoder_ on X: an app puts its one skill into every agent it finds, so
// the Library's warning about agents' own skills by the library's names had
// the same three lines sixteen times, down the whole page, and how it goes
// from now on stood under Advanced in another part of the tab, never found.
// Agents whose own go by the very same names are one row, settled together
// with one write; an agent with other names, and Claude Desktop (its own are
// only ever kept), keep a row of their own. Under the rows the warning has
// the standing choice, until one is made. All five languages, Chromium and
// WebKit, at 980px and 360px. No backend: the API is faked here.
// ARTIFACT_DIR keeps screenshots of the card. MAGPIE_ASSETS selects older
// assets to see it fail.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const HOME = "/Users/n";
const NAMES = ["Claude Code", "Codex", "Gemini CLI", "OpenCode", "Cursor", "Copilot", "Qwen Code", "Kimi Code", "Droid", "Amp", "Goose", "Hermes", "Pi", "Trae", "Windsurf", "Zed"];
const agents = [...NAMES.map((name) => ({ id: name.toLowerCase().replaceAll(" ", "-"), name })), { id: "claude-desktop", name: "Claude Desktop" }].map((a) => ({ ...a, icon: "", skills: `${HOME}/.${a.id}/skills` }));
const ids = agents.slice(0, 16).map((a) => a.id);
const ownOf = (id, ...names) => names.map((n) => ({ agent: id, what: "skill:" + n, error: `${id} already has a skill of its own called ${n}`, own: true }));
const all = ids.flatMap((id) => ownOf(id, "ego-browser"));
const lib = (problems, way) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME, agents,
  instructions: { agents: [] }, servers: [], foundServers: [], projects: [], foundSkills: [],
  // as LibrarySkills answers: the agents' own by the library's name
  sameNameSkills: [...new Set(problems.map((p) => p.what.slice(6)))].map((name) => ({ name, path: `${HOME}/.claude/skills/${name}`, libPath: `${HOME}/.magpie/library/skills/${name}`, agents: problems.filter((p) => p.what === "skill:" + name).map((p) => p.agent), given: problems.filter((p) => p.what === "skill:" + name).map((p) => p.agent) })),
  skills: ["ego-browser", "other"].map((name) => ({ name, description: name, kind: "", agents: agents.map((a) => a.id) })),
  problems, skillOwnWay: way,
});

function server(lang, posts, problems, way) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(problems, way) });
    if (/^\/api\/library\/skills\/(use-library|keep-own|own-way)/.test(url.pathname)) {
      const body = req.postDataJSON();
      posts.push([url.pathname.slice("/api/library/skills/".length), body]);
      if (body.how) way = body.how;
      problems = body.how && body.how !== "ask" ? [] : problems.filter((p) => !(body.own?.[p.agent] || p.agent === body.agent));
      return route.fulfill({ json: { ...lib(problems, way), result: { changed: ["claude-code"], problems } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { skill: "Skill ego-browser", use: "Use the library's", keep: "Keep their own", way: "When an agent has its own by the same name", ways: ["Keep the agent's own", "Use the library's", "Ask each time"] },
  zh: { skill: "技能 ego-browser", use: "用资源库的", keep: "保留它们自己的", way: "Agent 自带同名技能时", ways: ["保留 Agent 自己的", "用资源库的", "每次询问"] },
  "zh-TW": { skill: "技能 ego-browser", use: "用資源庫的", keep: "保留它們自己的", way: "Agent 自帶同名技能時", ways: ["保留 Agent 自己的", "用資源庫的", "每次詢問"] },
  ja: { skill: "スキル ego-browser", use: "ライブラリのものを使う", keep: "それぞれのものを残す", way: "エージェントに同名の独自スキルがあるとき", ways: ["エージェント独自のものを残す", "ライブラリのものを使う", "毎回確認する"] },
  de: { skill: "Skill ego-browser", use: "Den der Bibliothek verwenden", keep: "Die eigenen behalten", way: "Wenn ein Agent einen eigenen mit demselben Namen hat", ways: ["Den eigenen des Agenten behalten", "Den der Bibliothek verwenden", "Jedes Mal fragen"] },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": agents with the same skill of their own are one row", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(() => browser.close());
    const open = async (lang, posts, problems, width = 980, way) => {
      const ctx = await browser.newContext({ viewport: { width, height: 700 } });
      await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "skills"); } catch {} });
      const page = await ctx.newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, posts, problems, way));
      await page.goto("http://magpie.test/");
      await page.locator('button[data-view="library"]').click();
      await page.locator("#view-library .lib-body:not(.lib-skel) .lib-row").first().waitFor();
      return page;
    };
    const cardOf = (page) => page.locator("#view-library > .lib-problems");

    for (const lang of (process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(words))) {
      const w = words[lang];
      for (const width of [980, 360]) for (const [which, route] of [["use", "use-library-all"], ["keep", "keep-own-all"]]) {
        await t.test(`${lang} at ${width}px: sixteen agents in one row, ${w[which]}`, async () => {
          const posts = [], page = await open(lang, posts, all, width), card = cardOf(page);
          await card.locator("li").first().waitFor();
          assert.equal(await card.locator("li").count(), 1, "one row for the agents of one skill");
          assert.equal(await card.locator("li > b").textContent(), w.skill);
          assert((await card.locator("li").textContent()).includes(NAMES.join(", ")), "every agent is named");
          assert.deepEqual(await card.locator(".lib-problems-fix button").allTextContents(), [w.use, w.keep]);
          assert.equal(await card.locator(".lib-problems-head button").count(), 0, "one row needs no buttons for all");
          assert.equal(await card.locator(".lib-problems-way .label").textContent(), w.way);
          assert.equal((await card.locator(".lib-problems-waypick").textContent()).trim(), w.ways[2]);
          if (process.env.ARTIFACT_DIR && which === "use") await card.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `own-together-${engine}-${lang}-${width}.png`) });
          const box = await card.evaluate((c) => {
            const r = c.getBoundingClientRect();
            return { tall: Math.round(r.height), out: [...c.querySelectorAll("*")].filter((e) => { const q = e.getBoundingClientRect(); return q.width && (q.left < r.left - 0.5 || q.right > r.right + 0.5); }).map((e) => e.className || e.tagName),
              cut: [...c.querySelectorAll("button")].filter((b) => b.scrollWidth > b.clientWidth + 1).map((b) => b.textContent), wide: document.documentElement.scrollWidth - document.documentElement.clientWidth };
          });
          assert.deepEqual([box.out, box.cut, box.wide], [[], [], 0]);
          assert(box.tall < (width === 980 ? 180 : 320), `the card is ${box.tall}px tall`);
          await card.getByRole("button", { name: w[which], exact: true }).first().click();
          await card.waitFor({ state: "detached" });
          assert.deepEqual(posts, [[route, { own: Object.fromEntries(ids.map((id) => [id, ["ego-browser"]])) }]]);
          assert.match(await page.locator("#status").getAttribute("class"), /\bok\b/);
          await page.context().close();
        });
      }

      await t.test(lang + ": from now on, chosen on the card", async () => {
        for (const [i, how] of [[0, "keep"], [1, "library"]]) {
          const posts = [], page = await open(lang, posts, all), card = cardOf(page);
          await card.locator(".lib-problems-waypick").click();
          await page.locator(".proto-menu .pm-item").nth(i).click();
          // the library's: what is set aside is shown before it is
          if (how === "library") {
            assert.deepEqual(posts, [], "nothing is set aside before the yes");
            await page.locator("#modal .lib-ownwayask .bar button", { hasText: w.ways[1] }).click();
          }
          await card.waitFor({ state: "detached" });
          assert.deepEqual(posts, [["own-way", { how }]]);
          await page.context().close();
        }
      });
    }

    await t.test("an agent with other names, and Claude Desktop, keep a row", async () => {
      const posts = [], page = await open("en", posts, [...ownOf("codex", "ego-browser", "other"), ...ownOf("claude-code", "other", "ego-browser"), ...ownOf("pi", "other"), ...ownOf("claude-desktop", "ego-browser", "other")]), card = cardOf(page);
      await card.locator("li").first().waitFor();
      assert.deepEqual(await card.locator("li > b").allTextContents(), ["Skills ego-browser, other", "Pi", "Claude Desktop"]);
      assert.equal(await card.locator(".lib-problems-head button").count(), 2, "several rows have the buttons for all");
      await card.locator("li").first().locator(".lib-problems-fix button").last().click();
      await page.waitForFunction(() => document.querySelectorAll("#view-library > .lib-problems li").length === 2);
      assert.deepEqual(posts, [["keep-own-all", { own: { codex: ["ego-browser", "other"], "claude-code": ["ego-browser", "other"] } }]]);
      await page.context().close();
    });

    await t.test("one agent beside Claude Desktop has its row's own buttons, none for all", async () => {
      const page = await open("en", [], [...ownOf("claude-code", "other"), ...ownOf("claude-desktop", "other")]), card = cardOf(page);
      await card.locator("li").first().waitFor();
      assert.equal(await card.locator("li").count(), 2);
      assert.equal(await card.locator(".lib-problems-head button").count(), 0);
      assert.deepEqual(await card.locator("li").first().locator(".lib-problems-fix button").allTextContents(), ["Use the library's", "Keep Claude Code's"]);
      await page.context().close();
    });

    await t.test("no standing choice for Claude Desktop alone, or once one is made", async () => {
      for (const [problems, way, n] of [[ownOf("claude-desktop", "other"), undefined, 0], [ownOf("pi", "other"), undefined, 1], [ownOf("pi", "other"), "ask", 1], [ownOf("pi", "other"), "library", 0]]) {
        const page = await open("en", [], problems, 980, way), card = cardOf(page);
        await card.locator("li").first().waitFor();
        assert.equal(await card.locator(".lib-problems-way").count(), n, `${problems[0].agent} ${way}`);
        await page.context().close();
      }
    });
    assert.deepEqual(errors, []);
  });
}
