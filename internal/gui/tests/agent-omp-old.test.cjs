// Run with Node's test runner and Playwright on the module path; see README.md.
// TomXPRIME on #11351 and #11363: omp 19.8.14 (Tern's) had no Max for
// magpie's models and no native compaction, and nothing said why. An older
// omp on the same computer reads the same models.yml and refuses all of it
// over a Max, so what it doesn't take stays out. Now omp's row says so
// beside the version, only then, its tip (and the version's) naming that
// omp, its version, what is out and how it comes back, in every language;
// "another omp" when it isn't the one whose version the row shows.
// A phone has no tip, so where the line has no room for the note it takes
// the next one, whole, and nothing scrolls sideways. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const own = { value: "gpt-6.3-astra", label: "GPT-6.3 Astra" }, via = { value: "magpie/openai/gpt-6.3-astra", label: "GPT-6.3 Astra", ref: "openai/gpt-6.3-astra", note: "OpenAI · via magpie" };
const agent = (id, name, file, icon = id) => ({ id, name, icon, path: file, wired: true, fields: [{ key: "model", label: "model", value: via.value, options: [own, via] }] });
const AGENTS = [agent("omp", "omp", "~/.omp/agent/models.yml"), agent("codex", "Codex", "~/.codex/config.toml", "codex-color")];
const OLD = "/Users/u/.bun/bin/omp";
const TERN = "/Users/u/Library/Application Support/Tern/omp/bin/omp";
const codex = { version: "0.162.1", path: "/opt/homebrew/bin/codex" };
const clis = (ompOld, version = "19.8.14") => ({ omp: { ...(version ? { version } : {}), path: TERN, ...(ompOld ? { ompOld: { path: OLD, ...ompOld } } : {}) }, codex });

function server(lang, theme, got) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"${theme}",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: AGENTS, profiles: [], settings: { lang, theme, guideHidden: true } } });
    if (url.pathname === "/api/agents/cli" && req.method() === "GET") return route.fulfill({ json: { agents: got, pending: false } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const row = '.row.agent[data-id="omp"]';
const has = (s, ...parts) => parts.forEach((p) => assert(s.includes(p), `${JSON.stringify(s)} lacks ${JSON.stringify(p)}`));

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": omp's row says which omp keeps Max and native compaction out", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      await browser.close();
    });
    const open = async (lang, got, width = 980, theme = "light") => {
      const page = await (await browser.newContext({ viewport: { width, height: 640 }, colorScheme: theme, deviceScaleFactor: 2 })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", server(lang, theme, got));
      await page.goto("http://magpie.test/");
      await page.locator('.row.agent[data-id="codex"] .ag-ver').first().waitFor();
      return page;
    };

    // each: what is out (Max, both, only native compaction), then why: the
    // omp the row shows is the old one, another is, or its version is unread
    const v = "16.2.12";
    for (const [lang, max, both, native, old, other, mute, otherMute, back] of [
      ["en", "No Max: ", "No Max or native compaction: ", "No native compaction: ", `omp ${v} is too old`, `another omp here, ${v}, is too old`, "omp's version can't be read", "another omp's version can't be read", "It comes back once that omp is updated or removed."],
      ["zh", "没有 Max 档：", "没有 Max 档和原生压缩：", "没有原生压缩：", `omp ${v} 太旧`, `另一个 omp（${v}）太旧`, "读不到 omp 的版本", "读不到另一个 omp 的版本", "更新或删掉这个 omp 就会恢复。"],
      ["zh-TW", "沒有 Max 檔：", "沒有 Max 檔和原生壓縮：", "沒有原生壓縮：", `omp ${v} 太舊`, `另一個 omp（${v}）太舊`, "讀不到 omp 的版本", "讀不到另一個 omp 的版本", "更新或刪掉這個 omp 就會恢復。"],
      ["ja", "Max なし：", "Max とネイティブ圧縮なし：", "ネイティブ圧縮なし：", `omp ${v} が古すぎます`, `別の omp（${v}）が古すぎます`, "omp のバージョンを読めません", "別の omp のバージョンを読めません", "この omp を更新するか削除すると元に戻ります。"],
      ["de", "Kein Max: ", "Kein Max, keine native Komprimierung: ", "Keine native Komprimierung: ", `omp ${v} ist zu alt`, `ein anderes omp hier, ${v}, ist zu alt`, "Version von omp nicht lesbar", "Version eines anderen omp nicht lesbar", "Das kommt zurück, sobald dieses omp aktualisiert oder entfernt ist."],
      ["ko", "Max 없음: ", "Max와 네이티브 압축 없음: ", "네이티브 압축 없음: ", `omp ${v} 버전이 너무 오래됨`, `다른 omp(${v}) 버전이 너무 오래됨`, "omp 버전을 읽을 수 없음", "다른 omp의 버전을 읽을 수 없음", "이 omp를 업데이트하거나 삭제하면 다시 돌아와요."],
    ]) {
      await t.test(lang + ": what is out, and which omp keeps it out", async () => {
        const page = await open(lang, clis());
        for (const [out, what, names, silent] of [
          [{ max: true }, max, ["16.4.0", "xhigh"], ["16.2.13"]],
          [{ max: true, compaction: true }, both, ["16.4.0", "xhigh", "16.2.13"], []],
          [{ compaction: true }, native, ["16.2.13"], ["xhigh", "16.4.0"]],
        ]) for (const [version, shown, at, why] of [
          [v, "19.8.14", TERN, other], // the row's is Tern's
          [v, v, OLD, old], // the row's is the old one
          [v, "", TERN, other],
          [undefined, "19.8.14", TERN, otherMute],
          [undefined, "", TERN, otherMute],
          [undefined, "", OLD, mute],
        ]) {
          const got = clis({ ...out, ...(version ? { version } : {}) }, shown);
          got.omp.path = at;
          await page.evaluate((c) => { cliInfo.omp = c; paintCLI("omp"); }, got.omp);
          const note = page.locator(`${row} .ag-ompold`);
          await note.waitFor(); // agentcli.js has it
          assert.equal(await note.count(), 1);
          assert.equal(await note.textContent(), what + why);
          const tip = await note.getAttribute("title");
          has(tip, OLD, "models.yml", back, ...names, ...(version ? [version] : []));
          for (const s of silent) assert(!tip.includes(s), `${JSON.stringify(tip)} says ${s}`);
          assert(!/\{\w+\}|undefined|false/.test(tip), tip);
          if (shown) {
            // the row's version stays the one magpie's own PATH runs, and
            // its tip has the note's too
            assert.equal(await page.locator(`${row} .ag-ver`).textContent(), shown);
            has(await page.locator(`${row} .ag-ver`).getAttribute("title"), OLD, back);
          }
        }
        await page.close();
      });
    }

    await t.test("nothing kept out: no note", async () => {
      const page = await open("en", clis());
      assert.equal(await page.locator(".ag-ompold").count(), 0);
      assert.equal(await page.locator(`${row} .ag-ver`).textContent(), "19.8.14");
      await page.close();
    });

    // a phone has no tip: the note is all there at every width, with an
    // update offered beside the version too, and with no version at all
    for (const width of [700, 560, 420, 360]) {
      await t.test(`at ${width}px the note is all there and nothing scrolls sideways`, async () => {
        for (const lang of ["en", "zh", "de", "ko"]) for (const [version, more] of [["19.8.14", {}], ["19.8.14", { latest: "19.9.0", update: true, via: "npm", command: "npm install -g @oh-my-pi/pi-coding-agent@latest" }], ["", {}]]) {
          const got = clis({ ...(version ? { version: "16.2.12" } : {}), max: true, compaction: true }, version);
          Object.assign(got.omp, more);
          const page = await open(lang, got, width);
          await page.locator(`${row} .ag-ompold`).waitFor();
          assert(await page.locator(`${row} .name`).evaluate((n) => n.scrollWidth <= n.clientWidth + 1), lang + ": omp's name is cut");
          const at = await page.locator(row).evaluate((r) => {
            const box = (q) => r.querySelector(q)?.getBoundingClientRect(), n = r.querySelector(".ag-ompold"), b = n.getBoundingClientRect();
            const line = document.createRange(); line.selectNodeContents(n);
            const text = [...line.getClientRects()], who = box(".who"), under = box(".ag-models-line"), next = [...r.children].filter((c) => !c.matches(".who, .ag-handle")).map((c) => c.getBoundingClientRect());
            return {
              whole: text.every((l) => l.left >= who.left - 1 && l.right <= who.right + 1) && n.scrollHeight <= n.clientHeight + 1,
              above: !under || b.bottom <= under.top + 1,
              clear: next.every((c) => !c.width || text.every((l) => l.right <= c.left + 1 || l.left >= c.right - 1 || l.bottom <= c.top + 1 || l.top >= c.bottom - 1)),
              inside: b.bottom <= r.getBoundingClientRect().bottom + 1,
            };
          });
          assert.deepEqual(at, { whole: true, above: true, clear: true, inside: true }, `${lang}, omp ${version || "unread"}${more.update ? ", an update" : ""}`);
          const side = await page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);
          assert(side <= 0, `${lang}: the page scrolls ${side}px sideways`);
          await page.close();
        }
      });
    }

    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      for (const lang of ["en", "zh", "de"]) for (const theme of ["light", "dark"]) for (const width of [980, 420]) {
        for (const [name, ompOld] of [["max", { version: "16.3.5", max: true }], ["both", { version: "16.2.12", max: true, compaction: true }], ["unread", { max: true, compaction: true }]]) {
          const page = await open(lang, clis(ompOld, ompOld.version ? "19.8.14" : ""), width, theme);
          await page.waitForFunction((r) => document.querySelector(r)?.textContent, `${row} .ag-ompold`);
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-omp-old-${name}-${lang}-${theme}-${width}.png`) });
          await page.close();
        }
      }
    }
    assert.deepEqual(errors, []);
  });
}
