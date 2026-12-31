// The usage of a computer reached as a Remote magpie (#6211) is on the
// Usage page's Requests as another computer's. While its key may not see
// it there, picking that computer says where to turn it on, with the words
// of the page it is on, and no figure is shown as if it were zero; once
// turned on, the pick stays on that computer. While it isn't reached, what
// was last told stays, with its time. Its older days come in as they are
// read. One too old to tell isn't offered. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const now = Date.now();
const STUDIO = "a1b2c3d4e5f60718", AT = new Date(now - 3 * 3600e3).toISOString();
const row = (i, model, computer) => ({
  t: new Date(now - (i + 1) * 3600e3).toISOString(), agent: "claude", agentName: "Claude Code", icon: "claudecode-color", provider: "relay", providerName: "Relay",
  req: model, model, served: model, in: 300, out: 40, ms: 2000, status: 200, rid: "req_" + i, ep: "/v1/messages", cost: 0.01, priced: true,
  ...(computer ? { computer, computerName: "Studio" } : {}),
});
const share = (id, name, calls) => ({ id, name, icon: "", calls, errors: 0, input: 300 * calls, output: 40 * calls, cache_write: 0, cache_read: 0, cost: 0.01 * calls });
const REMOTE = { provider: "studio", name: "Studio" };
const STATES = {
  off: { rows: [row(0, "here")], remotes: [{ ...REMOTE, state: "off", key: "sk-magpie-key-…3f9a1c" }] },
  ok: { rows: [row(0, "here"), row(1, "there", STUDIO)], remotes: [{ ...REMOTE, state: "ok", computer: STUDIO }] },
  reading: { rows: [row(0, "here"), row(1, "there", STUDIO)], remotes: [{ ...REMOTE, state: "ok", computer: STUDIO, reading: true }] },
  more: { rows: [row(0, "here"), row(1, "there", STUDIO), row(2, "older", STUDIO)], remotes: [{ ...REMOTE, state: "ok", computer: STUDIO }] },
  away: { rows: [row(0, "here"), row(1, "there", STUDIO)], remotes: [{ ...REMOTE, state: "away", computer: STUDIO, at: AT }] },
  old: { rows: [row(0, "here")], remotes: [{ ...REMOTE, state: "old" }] },
};

function ledger(q, s) {
  const c = q.get("computer") || "", rows = s.rows.filter((r) => !c || (c === "this" ? !r.computer : r.computer === c || (c === "others" && r.computer)));
  const there = s.rows.filter((r) => r.computer).length;
  return {
    period: q.get("period"), rows, offset: 0, total: rows.length, calls: rows.length, errors: 0, input: 300 * rows.length, output: 40 * rows.length,
    cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.01 * rows.length, unpriced: 0, bucket: "hour", series: [],
    agents: [{ id: "claude", name: "Claude Code", icon: "claudecode-color" }], providers: [{ id: "relay", name: "Relay", icon: "generic" }],
    by: { provider: [share("relay", "Relay", rows.length)], agent: [], model: [] },
    ...(there ? { computers: [share("this", "", 1), share(STUDIO, "Studio", there)] } : {}),
    remotes: s.remotes,
  };
}

function server(lang, at, asked) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light", tray: "panel", version: "test", dir: "/tmp/magpie", visionModels: [], imageGenModels: [], fx: { rate: 7.2, stale: false } } });
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true, window: true, mine: true, groups: [], calls: [] } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/requests") { asked.push(url.searchParams); return json(ledger(url.searchParams, STATES[at.state])); }
    if (url.pathname === "/api/usage/requests/content") return json({ found: false, why: "read" });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage") return json({ calls: 1, errors: 0, input: 300, output: 40, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.01, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/gateway/trace") return json({ mine: true, now: new Date().toISOString(), seq: 0, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/window/fit" || url.pathname === "/api/window/main") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const K = " › sk-magpie-key-…3f9a1c › ";
const L = {
  en: { here: "This computer", where: "Studio doesn't show its usage here yet. Turn it on there: Gateway › Gateway keys" + K + "Advanced › This computer's usage", asOf: "Studio: As of ", stays: "What was said stays on Studio." },
  zh: { here: "本机", where: "Studio 还没有允许在这里显示它的用量。请在那台电脑上打开：网关 › 网关密钥" + K + "高级 › 本机用量", asOf: "Studio：截至 ", stays: "对话内容留在 Studio 上。" },
  "zh-TW": { here: "本機", where: "Studio 還沒有允許在這裡顯示它的用量。請在那台電腦上開啟：閘道 › 閘道金鑰" + K + "進階 › 本機用量", asOf: "Studio：截至 ", stays: "對話內容留在 Studio 上。" },
  ja: { here: "このコンピュータ", where: "Studio の使用量はまだここに表示できません。そのコンピュータでオンにしてください：ゲートウェイ › ゲートウェイキー" + K + "詳細設定 › このコンピュータの使用量", asOf: "Studio：", stays: "会話内容は Studio に残ります。" },
  de: { here: "Dieser Computer", where: "Studio zeigt seine Nutzung hier noch nicht. Dort einschalten: Zugangspunkt › Zugangsschlüssel" + K + "Erweitert › Nutzung dieses Computers", asOf: "Studio: Stand ", stays: "Die Inhalte bleiben auf Studio." },
  ko: { here: "이 컴퓨터", where: "Studio의 사용량은 아직 여기에 표시되지 않아요. 그 컴퓨터에서 켜세요: 게이트웨이 › 게이트웨이 키" + K + "고급 › 이 컴퓨터의 사용량", asOf: "Studio: ", stays: "대화 내용은 Studio에만 있어요." },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the usage of a Remote magpie", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    const shot = async (p, name) => {
      if (!process.env.ARTIFACT_DIR) return;
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${name}.png`) });
    };
    const open = async (lang, width, state, every) => {
      const ctx = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
      t.after(() => ctx.close());
      const p = await ctx.newPage();
      if (every !== undefined) await p.addInitScript((v) => localStorage.setItem("magpie.usageEvery", v), every);
      p.setDefaultTimeout(8000);
      p.setDefaultNavigationTimeout(60000);
      const errors = [], asked = [], at = { state };
      p.on("pageerror", (e) => errors.push(e.message));
      await p.route("**/*", server(lang, at, asked));
      await p.goto("http://magpie.test/?view=usage&tab=requests");
      await p.locator(".led tbody tr.led-row").first().waitFor();
      const pick = p.locator("#ledComputer"), names = p.locator(".sess-menu .pm-item .pm-name");
      const choose = async (name) => { await pick.click(); await p.locator(".sess-menu .pm-item", { has: p.locator(".pm-name", { hasText: name }) }).last().click(); };
      const flat = async () => assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth + 1), "the page scrolls sideways");
      return { p, errors, asked, at, pick, names, choose, flat };
    };
    for (const lang of Object.keys(L)) for (const width of lang === "en" || lang === "zh" ? [1280, 480] : [1280]) {
      const w = L[lang];
      await t.test(`${lang} ${width}: its key may not see it, then may`, async () => {
        const { p, errors, asked, at, pick, choose, flat } = await open(lang, width, "off");
        assert.equal(await p.locator(".led-none").count(), 0, "said before it was asked for");
        await choose("Studio");
        const none = p.locator("#ledWrap .led-none");
        await none.waitFor();
        assert.equal((await none.textContent()).trim(), w.where);
        assert.equal(asked.at(-1).get("computer"), "remote:studio");
        const head = (await p.locator("#usageCost").innerText()).trim();
        assert.ok(head.startsWith("—"), `the cost is ${head}`);
        assert.doesNotMatch(await p.locator("#ledSum").innerText(), /0/, "a count of nothing read");
        for (const id of ["#ledDash", "#ledVia", "#ledHeat", "#ledPager"]) assert.ok(await p.locator(id).isHidden(), id + " is drawn empty");
        await flat();
        await shot(p, `${lang}-${width}-usage-off`);
        // turned on there: the page's own next read has its calls, and the
        // pick is still that computer
        at.state = "ok";
        await p.locator("#usageReload").click();
        await p.locator(".led tbody tr.led-row").first().waitFor();
        assert.equal((await pick.textContent()).trim(), "Studio");
        assert.equal(asked.at(-1).get("computer"), STUDIO);
        assert.equal(await p.locator(".led tbody tr.led-row").count(), 1);
        await shot(p, `${lang}-${width}-usage-there`);
        assert.deepEqual(errors, []);
      });
      await t.test(`${lang} ${width}: it isn't reached`, async () => {
        const { p, errors, pick, choose, flat } = await open(lang, width, "away");
        const sum = p.locator("#ledSum");
        assert.ok((await sum.innerText()).includes(w.asOf), await sum.innerText());
        assert.equal(await p.locator(".led tbody tr.led-row").count(), 2, "its last known calls are gone");
        await pick.click();
        const note = p.locator(".sess-menu .pm-item", { hasText: "Studio" }).last().locator(".pm-note");
        assert.ok((await note.textContent()).trim(), "its time isn't beside it");
        await shot(p, `${lang}-${width}-usage-away`);
        await p.keyboard.press("Escape");
        await choose(w.here);
        await p.locator(".led tbody tr.led-row").nth(1).waitFor({ state: "detached" });
        assert.ok(!(await sum.innerText()).includes("Studio"), "said of this computer's calls");
        await flat();
        assert.deepEqual(errors, []);
      });
    }
    await t.test("en: its older days come in, its details name it, one too old isn't offered", async () => {
      // the page's own refresh is off: on a slow machine it came within the wait below and counted as an ask (#12093)
      const { p, errors, asked, at } = await open("en", 1280, "reading", "0");
      const rows = p.locator(".led tbody tr.led-row");
      assert.equal(await rows.count(), 2);
      at.state = "more";
      await rows.nth(2).waitFor();
      const n = asked.length;
      const detail = await reader.openRequest(p, rows.nth(1));
      const text = await detail.innerText();
      assert.ok(text.includes(L.en.stays) && !text.includes("sync"), text);
      await reader.closeRequest(p);
      await p.waitForTimeout(2500);
      assert.equal(asked.length, n, "still asked with nothing on its way");
      const old = await open("en", 1280, "old");
      assert.ok(await old.p.locator("#ledComputer").isHidden(), "a choice with nothing behind it");
      assert.deepEqual([...errors, ...old.errors], []);
    });
  });
}
