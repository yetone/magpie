// Run with Node's test runner and Playwright on the module path; see README.md.
// TJHHHH on Discord: an Edge extension and an app calling the gateway were
// both "other" on the Requests page, with no way to tell which it was. A
// request from a client magpie doesn't know (here the extension's
// "extension-bpoadfkc") has Rename… beside its Agent in its details: a
// name, an icon picked from the app's menu (the name's letters here), and
// Save or Enter keep them (POST /api/usage/arrange, look), and the details
// and the rows are drawn by them. Escape leaves the name as it was and the
// details open. A request from an agent magpie knows (Codex) has no
// Rename…. "other", every caller magpie couldn't tell apart, has one too
// (TJHHHH again: a local app's calls were still "other"), and is drawn by
// the name given while its records keep "other". Every language, a wide window and a narrow one, Chromium and
// WebKit; no backend, the API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const reader = require("./reader.cjs");

const assets = path.resolve(__dirname, "../assets");
const EXT = "extension-bpoadfkc", NAME = "Immersive Translate", OTHER = "My desktop app", PIC = "file:0123456789abcdef.svg";
const CLIENTS = [{ id: "codex", name: "Codex", icon: "codex-color" }, { id: "magpie", name: "magpie", icon: "magpie" }];
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#888"/></svg>';

const L = {
  en: { rename: "Rename…", icon: "Icon", letter: "Letter icon", picture: "Choose a picture…", none: "Default", requests: "Requests" },
  zh: { rename: "重命名…", icon: "图标", letter: "字母图标", picture: "选择图片…", none: "默认" },
  "zh-TW": { rename: "重新命名…", icon: "圖示", letter: "字母圖示", picture: "選擇圖片…", none: "預設" },
  ja: { rename: "名前を変更…", icon: "アイコン", letter: "文字アイコン", picture: "画像を選択…", none: "デフォルト" },
  de: { rename: "Umbenennen…", icon: "Symbol", letter: "Buchstabensymbol", picture: "Bild auswählen…", none: "Standard" },
};

function rows(looks) {
  const t = (s) => new Date(Date.now() - s * 1000).toISOString();
  const base = { provider: "relay", providerName: "Relay", req: "gpt-6", model: "gpt-6", served: "gpt-6", in: 300, out: 40, ms: 900, status: 200, cost: 0.01, priced: true };
  const look = looks[EXT], other = looks.other;
  return [
    { ...base, t: t(60), agent: EXT, agentName: look?.name || EXT, icon: look?.icon || "generic", client_ip: "127.0.0.1" },
    { ...base, t: t(120), agent: "codex", agentName: "Codex", icon: "codex-color", client_ip: "127.0.0.1" },
    { ...base, t: t(180), agent: "other", agentName: other?.name || "other", icon: other?.icon || "generic", client_ip: "127.0.0.1" },
  ];
}

function serve(lang, saved, posts) {
  return async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    const settings = () => ({ lang, theme: "light", clientLooks: { ...saved.looks } });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], clients: CLIENTS, profiles: [], settings: settings() });
    if (url.pathname === "/api/usage/arrange") {
      const body = JSON.parse(req.postData() || "{}");
      posts.push(body);
      if (body.look) {
        if (body.look.name.trim()) saved.looks[body.look.client] = { name: body.look.name.trim(), ...(body.look.icon ? { icon: body.look.icon } : {}) };
        else delete saved.looks[body.look.client];
      }
      return json(settings());
    }
    if (url.pathname === "/api/icons/url") {
      posts.push({ icons: JSON.parse(req.postData() || "{}") });
      return json({ icon: PIC, failed: "" });
    }
    if (url.pathname.startsWith("/api/icons/")) return route.fulfill({ contentType: "image/svg+xml", body: SVG });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/usage/requests") {
      const rs = rows(saved.looks);
      return json({ period: url.searchParams.get("period"), rows: rs, offset: 0, total: rs.length, calls: rs.length, errors: 0, input: 600, output: 80, cache_read: 0, cache_write: 0, reasoning: 0, cost: 0.02, unpriced: 0,
        agents: [{ id: EXT, name: saved.looks[EXT]?.name || EXT, icon: saved.looks[EXT]?.icon || "generic" }, { id: "codex", name: "Codex", icon: "codex-color" },
          { id: "other", name: saved.looks.other?.name || "other", icon: saved.looks.other?.icon || "generic" }] });
    }
    if (url.pathname === "/api/usage") return json({ calls: 2, errors: 0, input: 600, output: 80, cache_read: 0, cache_write: 0, reasoning: 0, unpriced: 0, cost: 0.02, bucket: "day", series: [], agents: [], models: [], path: "~/.config/magpie/usage.jsonl" });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], models: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/sessions") return json({ sessions: [], dirs: [] });
    if (url.pathname === "/api/sessions/stats") return json({ from: "", to: "", days: [], agents: {} });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/window/")) return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": an unknown caller is named and given an icon from its request's details", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      for (const width of [1180, 560]) {
        const w = L[lang];
        await t.test(`${lang} ${width}`, async () => {
          const errors = [], posts = [], saved = { looks: {} };
          const ctx = await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" });
          const p = await ctx.newPage();
          p.setDefaultTimeout(5000);
          p.setDefaultNavigationTimeout(60000);
          p.on("pageerror", (e) => errors.push(e.message));
          await p.route("**/*", serve(lang, saved, posts));
          await p.goto("http://magpie.test/");
          await p.locator('[data-view="usage"]').first().click();
          await p.locator(":is(#usageTab .opt, .nav-s):visible").nth(1).click();
          const list = p.locator("#ledWrap .led tbody tr.led-row");
          await list.nth(2).waitFor();
          const rowOf = (name) => list.filter({ hasText: name }).first();
          const agentDD = (d) => d.locator("dd:has(> .who), dd:has(> .who-edit)").first();

          // Codex is magpie's: nothing to rename
          let d = await reader.openRequest(p, rowOf("Codex"));
          assert.equal(await agentDD(d).locator(".led-name").count(), 0, "Rename… offered for a known agent");
          await reader.closeRequest(p);

          d = await reader.openRequest(p, rowOf(EXT));
          let dd = agentDD(d);
          assert.equal((await dd.locator(".who").textContent()).trim(), EXT);
          await dd.locator(".led-name", { hasText: w.rename }).click();
          const input = dd.locator(".who-edit input.words");
          await input.waitFor();
          await p.waitForFunction(() => document.activeElement?.matches(".who-edit input.words"));
          assert.equal(await input.getAttribute("placeholder"), EXT);

          // Escape leaves it as it was, and the details open
          await p.keyboard.press("Escape");
          await dd.locator(".who").waitFor();
          assert.equal(await dd.locator(".who-edit").count(), 0);
          assert(await p.locator("#ledReqPane").isVisible(), "Escape in the field closed the details");
          assert.equal(posts.filter((x) => x.look).length, 0);

          // a name and the name's letters, kept by Enter
          await dd.locator(".led-name").click();
          await input.fill(NAME);
          await dd.locator(".who-face").click();
          const menu = p.locator(".proto-menu");
          await menu.waitFor();
          assert.equal((await menu.locator(".pm-head").textContent()).trim(), w.icon);
          assert.deepEqual((await menu.locator(".pm-item .pm-name").allTextContents()).map((s) => s.trim()), [w.letter, w.picture, w.none]);
          await menu.locator(".pm-item", { hasText: w.letter }).click();
          await dd.locator(".who-face img").waitFor();
          assert.deepEqual(posts.at(-1), { icons: { url: "", name: NAME, base: "" } });
          await input.press("Enter");
          await p.waitForFunction((n) => [...document.querySelectorAll("#ledReqPane dd .who")].some((e) => e.textContent.trim() === n), NAME);
          assert.deepEqual(posts.filter((x) => x.look), [{ look: { client: EXT, name: NAME, icon: PIC } }]);
          d = p.locator("#ledReqPane .led-detail");
          dd = agentDD(d);
          assert.equal(await dd.locator(".who img").count(), 1, "the icon picked is drawn");
          assert.equal(await dd.locator(".led-name").count(), 1, "Rename… again for the name now");

          // nothing is wider than the page
          const fit = await p.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth]);
          assert(fit[0] <= fit[1] + 1, "no sideways scroll: " + fit);
          if (process.env.ARTIFACT_DIR) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await p.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-client-look.png`) });
          }

          // the rows, read again, name it
          await reader.closeRequest(p);
          await rowOf(NAME).waitFor();
          assert.equal(await list.filter({ hasText: EXT }).count(), 0, "a row still says the extension's id");

          // "other" takes a name too, kept by Save, with no icon of its own
          d = await reader.openRequest(p, rowOf("other"));
          dd = agentDD(d);
          assert.equal((await dd.locator(".who").textContent()).trim(), "other");
          await dd.locator(".led-name", { hasText: w.rename }).click();
          await dd.locator(".who-edit input.words").fill(OTHER);
          assert.equal(await dd.locator(".who-edit input.words").getAttribute("placeholder"), "other");
          await dd.locator(".who-edit button.action").click();
          await p.waitForFunction((n) => [...document.querySelectorAll("#ledReqPane dd .who")].some((e) => e.textContent.trim() === n), OTHER);
          assert.deepEqual(posts.filter((x) => x.look).at(-1), { look: { client: "other", name: OTHER, icon: "" } });
          await reader.closeRequest(p);
          await rowOf(OTHER).waitFor();
          assert.deepEqual(errors, []);
          await ctx.close();
        });
      }
    }
  });
}
