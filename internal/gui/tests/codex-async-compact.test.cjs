// Run with Node's test runner and Playwright on the module path; see README.md.
// Codex's settings, on its opened row: background compaction (#2490): Off /
// On, and with it on the share of the window Codex starts at, typed as a
// percent (empty: Codex's own 65%). Each posts settings/codex-async-compact
// on its own, a value that isn't 0 to 100 is refused before anything is
// sent, and nothing scrolls the page. While it's on, a line says where it and
// the normal compaction start on the model Codex runs, says so when the
// normal one comes first, and offers a share that doesn't. Every language,
// Chromium and WebKit; no backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { watchSettingsReads, agentRow, openAgentSettings, reach } = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");

// at(settings): what the backend answers of the two points under them
function serve(lang, posts, extra = {}, at) {
  let settings = { theme: "light", lang, tray: "panel", currency: "usd", version: "0.1.900", dir: "~/.config/magpie", gateway: "http://127.0.0.1:3425", proxyNow: "none", proxySource: "none", visionModels: [], imageGenModels: [], titleModels: [], workbuddyCheckins: [], lanURLs: [], redactWords: [], trayUsageEvery: 3, ...extra };
  const models = ["deepseek-v4-flash", "deepseek-v4-pro"].map((id) => ({ id, name: id, on: true, context: 1000000 }));
  const provider = { id: "deepseek", name: "DeepSeek", icon: "generic", chat: "https://api.deepseek.example/v1", responses: "", anthropic: "", models, agents: [], key: { set: true, masked: "sk-…1234" }, ready: true, compacts: { "*": 500000, "deepseek-v4-flash": 272000 } };
  const providers = { providers: [provider], presets: [], excluded: [], gateway: { running: true, window: true } };
  const answer = () => at ? { ...settings, codexAsyncAt: at(settings) } : settings;
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [agentRow("codex", "Codex")], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/provider/")) {
      posts.push({ path: url.pathname, body: req.postDataJSON() });
      return json(providers);
    }
    if (url.pathname === "/api/settings/codex-async-compact") {
      const body = req.postDataJSON();
      posts.push({ path: url.pathname, body });
      settings = { ...settings, codexAsyncCompact: body.on, ...(body.percent !== undefined ? { codexAsyncCompactPercent: body.percent } : {}) };
      return json(answer());
    }
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") posts.push({ path: url.pathname, body: req.postDataJSON() });
      return json(answer());
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    try {
      await route.fulfill({ body: await fs.readFile(file), contentType: { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)] });
    } catch {
      await route.fulfill({ status: 404, body: "" });
    }
  };
}

const words = {
  en: { name: "Codex background compaction", field: "Background compaction at", bad: "Background compaction at: 150 is not a percent from 1 to 100", off: "Off", on: "On" },
  zh: { name: "Codex 后台压缩", field: "后台压缩阈值", bad: "后台压缩阈值：150 不是 1 到 100 的百分比", off: "关闭", on: "开启" },
  "zh-TW": { name: "Codex 背景壓縮", field: "背景壓縮閾值", bad: "背景壓縮閾值：150 不是 1 到 100 的百分比", off: "關閉", on: "開啟" },
  ja: { name: "Codex のバックグラウンド圧縮", field: "バックグラウンド圧縮のしきい値", bad: "バックグラウンド圧縮のしきい値：150 は 1〜100 のパーセントではありません", off: "オフ", on: "オン" },
  de: { name: "Codex-Hintergrundkomprimierung", field: "Hintergrundkomprimierung ab", bad: "Hintergrundkomprimierung ab: 150 ist kein Prozentwert von 1 bis 100", off: "Aus", on: "An" },
};

// what the row says when a Codex here kept the table out (codexAsyncHeld):
// one too old for the feature beside the app of no known version, or the app alone
const held = {
  en: { old: "Codex CLI 0.162.1, Codex app: the share needs Codex 0.163 or later; until it's updated magpie writes only async_compaction = true, at 65%", unknown: "Codex app: the share needs Codex 0.163 or later; until it's updated magpie writes only async_compaction = true, at 65%" },
  zh: { old: "Codex 命令行 0.162.1, Codex 应用：自定义阈值需要 Codex 0.163 或更新版本；更新前 magpie 只写入 async_compaction = true，阈值为 65%", unknown: "Codex 应用：自定义阈值需要 Codex 0.163 或更新版本；更新前 magpie 只写入 async_compaction = true，阈值为 65%" },
  "zh-TW": { old: "Codex 命令列 0.162.1, Codex 應用程式：自訂閾值需要 Codex 0.163 或更新版本；更新前 magpie 只寫入 async_compaction = true，閾值為 65%", unknown: "Codex 應用程式：自訂閾值需要 Codex 0.163 或更新版本；更新前 magpie 只寫入 async_compaction = true，閾值為 65%" },
  ja: { old: "Codex CLI 0.162.1, Codex アプリ：しきい値には Codex 0.163 以降が必要です。更新するまで magpie は async_compaction = true だけを書き、65% で圧縮します", unknown: "Codex アプリ：しきい値には Codex 0.163 以降が必要です。更新するまで magpie は async_compaction = true だけを書き、65% で圧縮します" },
  de: { old: "Codex CLI 0.162.1, Codex-App: Die Schwelle braucht Codex 0.163 oder neuer; bis zum Update schreibt magpie nur async_compaction = true, bei 65 %", unknown: "Codex-App: Die Schwelle braucht Codex 0.163 oder neuer; bis zum Update schreibt magpie nur async_compaction = true, bei 65 %" },
};

// LemonFish233 on X: on here and in config.toml, but the Codex app's log
// had it false. The app sends its own experiment's value in each thread's
// config, which Codex takes over config.toml, so the row says so where a
// Codex app reads the config (codexAsyncApp), and only while it is on.
const appNote = {
  en: "The Codex app can turn background compaction off again with an online experiment of its own; Codex CLI follows this setting.",
  zh: "Codex 应用可能会用自己的线上实验设置把后台压缩关掉；Codex 命令行按这里的设置。",
  "zh-TW": "Codex 應用程式可能會用自己的線上實驗設定把背景壓縮關掉；Codex 命令列依這裡的設定。",
  ja: "Codex アプリは独自のオンライン実験でバックグラウンド圧縮をオフに戻すことがあります。Codex CLI はこの設定に従います。",
  de: "Die Codex-App kann die Hintergrundkomprimierung mit einem eigenen Online-Experiment wieder ausschalten; die Codex CLI folgt dieser Einstellung.",
  ko: "Codex 앱은 자체 온라인 실험으로 백그라운드 컴팩션을 다시 끌 수 있어요. Codex CLI는 이 설정을 따라요.",
};

// zhDoveLie on X: at 65% of a 1M window the background one waited for 650K
// and the normal one ran at 272K. late, use and small are the line then; ok
// is it once the share comes first; own is a key in Codex's config.toml.
const points = {
  en: { ok: "relay/big: background compaction at 190K, normal at 272K", late: "relay/big: normal compaction comes first, at 272K; the background one would only start at 650K", use: "Use 19%", small: "After the change, a model with a 272K window starts at 52K", own: "Background compaction: Codex's config.toml sets features.async_compaction, which comes first" },
  zh: { ok: "relay/big：190K 开始后台压缩，272K 开始普通压缩", late: "relay/big：普通压缩在 272K 就先开始了，后台压缩要到 650K 才开始", use: "改为 19%", small: "改了以后，272K 窗口的模型到 52K 就会开始后台压缩" },
  "zh-TW": { ok: "relay/big：190K 開始背景壓縮，272K 開始一般壓縮", late: "relay/big：一般壓縮在 272K 就先開始了，背景壓縮要到 650K 才開始", use: "改為 19%", small: "改了以後，272K 視窗的模型到 52K 就會開始背景壓縮" },
  ja: { ok: "relay/big：バックグラウンド圧縮は 190K、通常の圧縮は 272K で始まります", late: "relay/big：通常の圧縮が先に 272K で始まり、バックグラウンド圧縮は 650K まで始まりません", use: "19% にする", small: "変更すると、ウィンドウが 272K のモデルは 52K でバックグラウンド圧縮が始まります" },
  de: { ok: "relay/big: Hintergrundkomprimierung ab 190K, normale ab 272K", late: "relay/big: Die normale Komprimierung kommt zuerst, bei 272K; die im Hintergrund würde erst ab 650K beginnen", use: "19 % nehmen", small: "Nach der Änderung komprimiert ein Modell mit 272K-Fenster schon ab 52K im Hintergrund" },
  ko: { ok: "relay/big: 백그라운드 컴팩션은 190K, 일반 컴팩션은 272K에서 시작해요", late: "relay/big: 일반 컴팩션이 272K에서 먼저 시작돼요. 백그라운드 컴팩션은 650K가 되어야 시작해요", use: "19%로 바꾸기", small: "바꾸면 컨텍스트 윈도우가 272K인 모델은 52K부터 백그라운드 컴팩션을 시작해요" },
};
const pointsAt = (s) => (s.codexAsyncCompactPercent ? { model: "relay/big", async: 10000 * s.codexAsyncCompactPercent, normal: 272000 }
  : { model: "relay/big", async: 650000, normal: 272000, late: true, use: 19, small: 272000, smallAt: 51680 });
// the line is read whole: inside the row, no piece cut off, the page no wider
const fits = (page) => page.evaluate(() => {
  const n = document.querySelector("#codexAsyncRow .codex-async-at"), row = n.closest(".row").getBoundingClientRect();
  const all = [n, ...n.querySelectorAll("*")].map((e) => [e, e.getBoundingClientRect()]);
  return { inside: all.every(([, r]) => r.left >= row.left - 1 && r.right <= row.right + 1 && r.bottom <= row.bottom + 1),
    whole: all.every(([e]) => (e.scrollWidth <= e.clientWidth + 1 || !e.clientWidth) && getComputedStyle(e).textOverflow !== "ellipsis"),
    page: document.documentElement.scrollWidth <= innerWidth + 1 };
});
const whole = { inside: true, whole: true, page: true };
// how far apart the line's rows of words are, the button's among them
const gaps = (page) => page.evaluate(() => {
  const at = [], walk = document.createTreeWalker(document.querySelector("#codexAsyncRow .codex-async-at"), NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const r = document.createRange();
    r.selectNodeContents(walk.currentNode);
    for (const b of r.getClientRects()) at.push(b.top + b.height / 2);
  }
  const rows = at.sort((a, b) => a - b).filter((y, i) => !i || y - at[i - 1] > 4);
  return rows.slice(1).map((y, i) => y - rows[i]);
});

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: the row says the Codex app can turn it off, only where the app reads it`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(appNote)) for (const width of [360, 900]) {
      await t.test(`${lang}, ${width}px`, async () => {
        for (const [extra, shown] of [[{ codexAsyncCompact: true, codexAsyncApp: true }, true], [{ codexAsyncCompact: true }, false], [{ codexAsyncApp: true }, false]]) {
          const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          const errors = [], posts = [];
          page.on("pageerror", (e) => errors.push(e.message));
          await page.route("**/*", serve(lang, posts, extra));
          await watchSettingsReads(page);
          await page.goto("http://magpie.test/?view=agents");
          await openAgentSettings(page);
          const row = page.locator("#codexAsyncRow");
          await row.locator("#codexAsyncSegs .compact-at").waitFor();
          const note = row.locator(".codex-async-app");
          assert.equal(await note.count(), shown ? 1 : 0, JSON.stringify(extra));
          if (shown) {
            assert.equal((await note.textContent()).trim(), appNote[lang]);
            // the whole line is read: inside the row, nothing cut off or wider than the page
            const fit = await page.evaluate(() => {
              const n = document.querySelector("#codexAsyncRow .codex-async-app"), r = n.getBoundingClientRect(), row = n.closest(".row").getBoundingClientRect();
              const cs = getComputedStyle(n);
              return { inside: r.left >= row.left - 1 && r.right <= row.right + 1, whole: n.scrollWidth <= n.clientWidth + 1 && cs.textOverflow !== "ellipsis", page: document.documentElement.scrollWidth <= innerWidth + 1 };
            });
            assert.deepEqual(fit, { inside: true, whole: true, page: true });
          }
          assert.deepEqual(errors, []);
          await page.close();
        }
      });
    }
  });
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: Codex background compaction is turned on with a threshold`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 720 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=agents");
      await openAgentSettings(page);
      const row = page.locator("#codexAsyncRow");
      await row.getByText(w.name, { exact: true }).waitFor();
      assert.equal(await row.locator("select").count(), 0, "no native select");
      const num = row.locator("input.compact-num");
      assert(await num.isHidden(), "no threshold while off");
      const view = () => page.locator("#view-agents").evaluate((v) => v.scrollTop);
      const before = await view();
      await row.getByText(w.on, { exact: true }).click();
      await page.waitForFunction(() => document.querySelector("#codexAsyncRow input.compact-num")?.hidden === false);
      assert.deepEqual(posts.map((p) => [p.path, p.body]), [["/api/settings/codex-async-compact", { on: true }]]);
      assert.equal(await num.getAttribute("aria-label"), w.field);
      assert.equal(await num.getAttribute("placeholder"), "65%");
      await num.fill("150");
      await num.press("Enter");
      await page.getByText(w.bad).waitFor();
      assert.equal(posts.length, 1, "a bad percent is not sent");
      await num.fill("70%");
      await num.press("Enter");
      await page.waitForFunction(() => document.querySelector("#codexAsyncRow input.compact-num")?.value === "70%");
      assert.deepEqual(posts.at(-1), { path: "/api/settings/codex-async-compact", body: { on: true, percent: 70 } });
      await row.getByText(w.off, { exact: true }).click();
      await page.waitForFunction(() => document.querySelector("#codexAsyncRow input.compact-num")?.hidden);
      assert.deepEqual(posts.at(-1).body, { on: false });
      assert.equal(await view(), before, "the row scrolled the page");
      assert(!posts.some((p) => p.path === "/api/settings"), "set on its own, not with the other preferences");
      assert.deepEqual(errors, []);
    });
  }
  for (const lang of Object.keys(held)) {
    test(`${engine} ${lang}: the row says when a Codex here kept the share out`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
      t.after(() => browser.close());
      for (const [kind, readers] of [["old", [{ kind: "cli", version: "0.162.1" }, { kind: "app" }]], ["unknown", [{ kind: "app" }]]]) {
        const page = await (await browser.newContext({ viewport: { width: 900, height: 720 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang, posts, { codexAsyncCompact: true, codexAsyncHeld: readers }));
        await watchSettingsReads(page);
        await page.goto("http://magpie.test/?view=agents");
        await openAgentSettings(page);
        const note = page.locator("#codexAsyncRow .codex-async-held");
        await note.waitFor();
        assert.equal((await note.textContent()).trim(), held[lang][kind]);
        assert.equal(await page.locator("#codexAsyncRow input.compact-num").isVisible(), true);
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
  }
  test(`${engine}: the row says where the two compactions start, and offers a share when the normal one comes first`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: process.env.PLAYWRIGHT_CHANNEL || "chromium" }));
    t.after(() => browser.close());
    const open = async (lang, width, extra, at) => {
      const page = await (await browser.newContext({ viewport: { width, height: 720 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [], posts = [];
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, posts, extra, at));
      await watchSettingsReads(page);
      await page.goto("http://magpie.test/?view=agents");
      await openAgentSettings(page);
      await page.locator("#codexAsyncSegs .compact-at").waitFor();
      return { page, errors, posts, line: page.locator("#codexAsyncRow .codex-async-at") };
    };
    for (const lang of Object.keys(points)) for (const width of ["zh", "de"].includes(lang) ? [390, 420, 980, 1280] : [390, 1280]) await t.test(`${lang}, ${width}px`, async () => {
      const w = points[lang];
      const { page, errors, posts, line } = await open(lang, width, { codexAsyncCompact: true }, pointsAt);
      await line.waitFor();
      const use = line.locator("button");
      assert.equal(await use.textContent(), w.use);
      assert.equal(await line.textContent(), w.late + w.use + w.small);
      assert.deepEqual(await fits(page), whole);
      const apart = await gaps(page);
      assert(apart.length && Math.max(...apart) - Math.min(...apart) < 2, `the rows of words are ${apart.map((n) => n.toFixed(1))}px apart`);
      assert.deepEqual(posts, [], "the share was set with nothing pressed");
      await reach(page, use);
      const top = () => page.locator("#view-agents").evaluate((v) => v.scrollTop), before = await top();
      await use.click();
      await page.waitForFunction((words) => document.querySelector("#codexAsyncRow .codex-async-at")?.textContent === words, w.ok);
      assert.deepEqual(posts, [{ path: "/api/settings/codex-async-compact", body: { on: true, percent: 19 } }]);
      assert.equal(await page.locator("#codexAsyncRow input.compact-num").inputValue(), "19%");
      assert.equal(await use.count(), 0, "nothing left to press");
      assert.equal(await top(), before, "the button scrolled the page");
      assert.deepEqual(await fits(page), whole);
      // no larger than what the row says of itself
      const [said, own] = await page.evaluate(() => [".codex-async-at", ".sub"].map((q) => parseFloat(getComputedStyle(document.querySelector("#codexAsyncRow " + q)).fontSize)));
      assert(said <= own, `the line is ${said}px, the row's own words ${own}px`);
      assert.deepEqual(errors, []);
      await page.close();
    });
    await t.test("nothing said with the switch off, or with no window known", async () => {
      for (const [extra, at] of [[{}, pointsAt], [{ codexAsyncCompact: true }, () => undefined]]) {
        const { page, errors, posts, line } = await open("en", 900, extra, at);
        assert.equal(await line.count(), 0, JSON.stringify(extra));
        assert.deepEqual([posts, errors], [[], []]);
        await page.close();
      }
    });
    await t.test("a key of the user's in config.toml is named, with no share offered over it", async () => {
      const own = "features.async_compaction";
      for (const [at, words] of [[{ model: "relay/big", async: 650000, normal: 272000, late: true, own }, points.en.late + points.en.own], [{ own }, points.en.own]]) {
        const { page, errors, line } = await open("en", 390, { codexAsyncCompact: true }, () => at);
        await line.waitFor();
        assert.equal(await line.textContent(), words);
        assert.equal(await line.locator("button").count(), 0);
        assert.deepEqual(await fits(page), whole);
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
    await t.test("read again when the model or its window changed since", async () => {
      let at = { model: "relay/big", async: 650000, normal: 272000, late: true, use: 19 }, reads = 0;
      const { page, errors, posts, line } = await open("en", 900, { codexAsyncCompact: true }, () => (reads++, at));
      await line.waitFor();
      assert.equal(await line.textContent(), points.en.late + points.en.use);
      const settled = reads;
      // drawn again with nothing changed: no more reads
      await page.evaluate(() => { renderAgents(); renderAgents(); });
      assert.equal(reads, settled, "the settings were read again for nothing");
      at = { model: "relay/small", async: 176800, normal: 244800 };
      await page.evaluate(() => { state.agents.find((x) => x.id === "codex").fields.find((f) => f.key === "model").value = "relay/small"; renderAgents(); });
      await page.waitForFunction(() => document.querySelector("#codexAsyncRow .codex-async-at")?.textContent === "relay/small: background compaction at 177K, normal at 245K");
      assert.equal(reads, settled + 1, "read once");
      assert.deepEqual([posts, errors], [[], []]);
      await page.close();
    });
  });
}
