// Run with Node's test runner and Playwright on the module path; see README.md.
// eerttreeeert on X: on the Agents page Codex and Orca switched each other
// on and off, with nothing said why. Orca runs the user's own Codex on
// ~/.codex/config.toml and keeps no setting magpie can write, so they
// can't be switched apart. api.go sends Orca's `runs` (agent.Runs) and
// each wired agent's `along` (agent.Along): Orca's row says it switches
// with the agents it runs, each Disconnect names the other before it is
// done, and the answer's notice says what moved, in the window's
// language. A Codex the user connected themselves is theirs: Orca's
// Disconnect has nothing along and isn't done, the ask says to
// disconnect Codex instead (agent.FollowsError). Every language, wide
// and narrow, both engines. No backend: faked here, as api.go answers.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [{ value: "magpie/deepseek/pro", label: "magpie/deepseek/pro", ref: "deepseek/pro" }];
const OFF_NOTICE = "Orca runs Codex on Codex's own settings, so Orca is off magpie too.";

// own: Codex connected by the user on its own row, so Orca, on with it,
// takes nothing along (agent.Along is empty)
function fixture(lang, on, posts, own) {
  let wired = on;
  const state = () => ({
    agents: [{
      id: "codex", name: "Codex", icon: "codex-color", path: "/test/.codex/config.toml", wired,
      fields: [{ key: "model", label: "model", value: wired ? "magpie/deepseek/pro" : "gpt-5.4", options: models }],
      ...(wired ? { along: ["Orca"] } : {}),
    }, {
      id: "orca", name: "Orca", icon: "orca", path: "/test/Orca", wired,
      fields: [{ key: "provider", label: "provider", value: wired ? "magpie" : "", options: [{ value: "magpie", label: "magpie", icon: "magpie" }] }],
      runs: wired ? ["Codex"] : ["Codex", "Claude Code"],
      ...(wired && !own ? { along: ["Codex"] } : {}),
    }],
    profiles: [], settings: { lang, theme: "light" },
  });
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (req.method() === "POST" && url.pathname.startsWith("/api/agents/")) posts.push(url.pathname);
    if (own && url.pathname.startsWith("/api/agents/preview/")) posts.push(url.pathname);
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state());
    if (url.pathname.startsWith("/api/agents/preview/")) return json({ changes: [{ path: "~/.codex/config.toml", lines: [{ op: "-", text: 'model = "magpie/deepseek/pro"' }] }] });
    if (url.pathname === "/api/agents/disconnect/codex") {
      wired = false;
      return json({ ...state(), notice: OFF_NOTICE });
    }
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/agents/cli") return json({ agents: {}, pending: false });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

// what each language reads; en and zh word for word, the rest as their
// translation, never the English
const W = {
  en: {
    on: "Connected · switches on and off with Codex, which it runs",
    off: "Not connected · switches on and off with Codex and Claude Code, which it runs",
    codexAsk: "Orca runs Codex on Codex's own settings, so Orca goes off magpie too",
    orcaAsk: "Orca runs Codex on Codex's own settings, so Codex goes off magpie too",
    said: "Orca runs Codex on Codex's own settings, so Orca is off magpie too.",
    follows: "Orca runs Codex on Codex's own settings, so it is on magpie exactly while Codex is. To take Orca off magpie, disconnect Codex. Nothing was changed",
    cancel: "Cancel", go: "Disconnect and restore",
  },
  zh: {
    on: "已接入 · 随它运行的 Codex 一起开关",
    off: "未接入 · 随它运行的 Codex和Claude Code 一起开关",
    codexAsk: "Orca 用 Codex 自己的设置运行 Codex，所以 Orca 也会一起断开 magpie",
    orcaAsk: "Orca 用 Codex 自己的设置运行 Codex，所以 Codex 也会一起断开 magpie",
    said: "Orca 用 Codex 自己的设置运行 Codex，所以 Orca 也断开了 magpie。",
    follows: "Orca 用 Codex 自己的设置运行 Codex，所以 Codex 接入 magpie 时它才在 magpie 上。要让 Orca 断开 magpie，请断开 Codex。未做任何更改",
    cancel: "取消", go: "断开并还原",
  },
  "zh-TW": { cancel: "取消", go: "斷開並還原" },
  ja: { cancel: "キャンセル", go: "切断して復元" },
  de: { cancel: "Abbrechen", go: "Trennen und wiederherstellen" },
};
const row = (id) => `.row.agent[data-id="${id}"]`;

async function open(browser, lang, width, on, posts, errors, own) {
  const page = await browser.newPage({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", fixture(lang, on, posts, own));
  await page.goto("http://magpie.test/?view=agents");
  await page.locator(row("orca")).waitFor({ state: "attached" });
  if (await page.locator(`.agent-fold ${row("orca")}`).count()) {
    await page.locator(".agent-more").click();
    await page.waitForFunction(() => !document.querySelector(".agent-fold-inner")?.inert);
  }
  return page;
}

// the words in the window's language: en and zh as written above, the
// others as the page's translation of the English, which must differ
async function want(page, lang, key, en, vars) {
  if (W[lang][key]) return W[lang][key];
  const got = await page.evaluate(([en, vars]) => t(en, vars), [en, vars]);
  assert.notEqual(got, en.replace(/\{(\w+)\}/g, (_, k) => vars[k]), `${lang} has no translation of ${en}`);
  return got;
}

async function fits(page, sel, width) {
  const box = await page.locator(sel).boundingBox();
  assert.ok(box && box.x >= -1 && box.x + box.width <= width + 1, `${sel} past the window: ${JSON.stringify(box)}`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(W)) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}px: Orca and Codex say they switch together`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const errors = [];

        // off: Orca's row says what it switches with, the agents listed
        // as the language lists them
        let posts = [];
        let page = await open(browser, lang, width, false, posts, errors);
        let line = page.locator(`${row("orca")} .ag-st .ag-st-t`);
        await line.scrollIntoViewIfNeeded();
        const list = await page.evaluate(() => new Intl.ListFormat(intlLang(), { type: "conjunction" }).format(["Codex", "Claude Code"]));
        assert.ok(list.includes("Codex") && list.includes("Claude Code"), list);
        assert.equal((await line.textContent()).trim(), await want(page, lang, "off", "Not connected · switches on and off with {agents}, which it runs", { agents: list }));
        await fits(page, `${row("orca")} .ag-st`, width);
        await page.close();

        // on: Orca's row, then each Disconnect's ask names the other
        // before anything is written
        posts = [];
        page = await open(browser, lang, width, true, posts, errors);
        line = page.locator(`${row("orca")} .ag-st .ag-st-t`);
        await line.scrollIntoViewIfNeeded();
        assert.equal((await line.textContent()).trim(), await want(page, lang, "on", "Connected · switches on and off with {agents}, which it runs", { agents: "Codex" }));
        await fits(page, `${row("orca")} .ag-st`, width);
        for (const [id, key, en, vars] of [
          ["codex", "codexAsk", "{app} runs {agent} on {agent}'s own settings, so {app} goes off magpie too", { app: "Orca", agent: "Codex" }],
          ["orca", "orcaAsk", "{app} runs {agent} on {agent}'s own settings, so {agent} goes off magpie too", { app: "Orca", agent: "Codex" }],
        ]) {
          await page.locator(row(id)).scrollIntoViewIfNeeded();
          await page.locator(`${row(id)} .ag-conn`).click();
          const ask = page.locator(".editor.disconnect-ask");
          await ask.locator(".ag-diff-file").waitFor();
          const notes = ask.locator(".ag-along");
          assert.equal(await notes.count(), 1, `${id}'s ask names one agent along`);
          assert.equal((await notes.textContent()).trim(), await want(page, lang, key, en, vars));
          await fits(page, ".editor.disconnect-ask .ag-along", width);
          await ask.locator(".bar").getByRole("button", { name: W[lang].cancel, exact: true }).click();
          await ask.waitFor({ state: "detached" });
        }
        assert.deepEqual(posts, [], "reading the asks changed nothing");

        // Codex disconnected: the answer says Orca went off with it
        await page.locator(`${row("codex")} .ag-conn`).click();
        const ask = page.locator(".editor.disconnect-ask");
        await ask.locator(".ag-diff-file").waitFor();
        await ask.locator(".bar").getByRole("button", { name: W[lang].go, exact: true }).click();
        await page.waitForFunction(() => document.querySelector(`.row.agent[data-id="orca"] .ag-conn`)?.getAttribute("aria-checked") === "false", null, { timeout: 30000 });
        await page.waitForFunction(() => document.querySelector("#status")?.textContent.trim(), null, { timeout: 30000 });
        const said = (await page.locator("#status").textContent()).trim();
        const wantSaid = W[lang].said || await page.evaluate((n) => tNotice(n), OFF_NOTICE);
        assert.ok(said.includes(wantSaid), `${lang}: ${said}`);
        if (lang !== "en") assert.ok(!said.includes("own settings"), `${lang} said in English: ${said}`);
        assert.deepEqual(posts, ["/api/agents/disconnect/codex"]);
        assert.equal(await page.locator("select").count(), 0, "a native select");
        await page.close();

        // the user's own Codex: Orca's switch asks nothing to be done, it
        // says how Orca goes off, and nothing is read or written
        posts = [];
        page = await open(browser, lang, width, true, posts, errors, true);
        await page.locator(row("orca")).scrollIntoViewIfNeeded();
        await page.locator(`${row("orca")} .ag-conn`).click();
        const fa = page.locator(".editor.follows-ask");
        await fa.waitFor();
        assert.equal((await fa.locator(".lib-confirm").textContent()).trim(), await want(page, lang, "follows", "{app} runs {agent} on {agent}'s own settings, so it is on magpie exactly while {agent} is. To take {app} off magpie, disconnect {agent}. Nothing was changed", { app: "Orca", agent: "Codex" }));
        await fits(page, ".editor.follows-ask .lib-confirm", width);
        assert.equal(await fa.locator(".ag-diff-file, .ag-along").count(), 0, "a Disconnect's changes shown");
        const buttons = fa.locator(".bar button");
        assert.equal(await buttons.count(), 1);
        assert.equal((await buttons.textContent()).trim(), await page.evaluate(() => t("OK")));
        await buttons.click();
        await fa.waitFor({ state: "detached" });
        assert.equal(await page.locator(`${row("orca")} .ag-conn`).getAttribute("aria-checked"), "true");
        assert.deepEqual(posts, [], "Orca's ask read or changed something");
        await page.close();
        assert.deepEqual(errors, []);
      });
    }
  }
}
