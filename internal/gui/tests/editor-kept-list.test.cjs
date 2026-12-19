// Run with Node's test runner and Playwright on the module path; see README.md.
// xnny on Discord (v0.1.6708): each Codex account had a proxy of its own,
// and after an update every account went through one. The list kept from
// the last read (/api/providers?last=1, #1519) leaves out the proxies,
// headers and extra body, and an editor opened before the fresh list was
// in (a window opened on ?edit=, openProvider from another page) drew
// from it: every account on "Provider's proxy", and a Save then cleared
// each account's own, the provider's and its headers. Now the editor
// opens on the fresh list only, whichever way it is opened, for a
// subscription's accounts and a provider's keys alike, and Save posts
// what is saved. In English and Chinese.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const SLOW = 1500; // the fresh read of the list
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: {
    agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS",
    logins: [
      { user: "me@example.com", plan: "PLUS", active: true, on: true },
      { user: "spare@example.com", plan: "PLUS", on: true },
      { user: "third@example.com", plan: "PLUS", on: true },
    ],
  },
  proxy: "http://10.0.0.2:7890",
  accountProxies: { "me@example.com": "socks5://10.0.0.5:1080", "spare@example.com": "direct" },
};
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "big", name: "", on: true }], agents: [], fallback: [], headers: { "X-Team": "t1" },
  key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "http://10.0.0.2:7890",
  keyList: [{ id: "aaaaaaaaaa", name: "Team", masked: "sk-…one", on: true, active: true }, { id: "bbbbbbbbbb", name: "Spare", masked: "sk-…two", on: true }],
  accountProxies: { aaaaaaaaaa: "socks5://10.0.0.5:1080", bbbbbbbbbb: "direct" },
};
const list = (ps) => ({ providers: ps, presets: [], excluded: [], gateway: { running: true, window: true } });
// as keptProvider (lastproviders.go) writes it: no headers, extra body or proxies
const kept = (p) => ({ ...p, headers: undefined, extraBody: undefined, proxy: "", accountProxies: undefined });

function serve(lang, posts, reads) {
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(url.searchParams.get("last") === "1" ? null : state);
    if (url.pathname === "/api/providers") {
      if (url.searchParams.get("last") === "1") return json({ ...list([kept(codex), kept(relay)]), last: true });
      await new Promise((r) => setTimeout(r, SLOW));
      reads.done++;
      return json(list([codex, relay]));
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      posts.push({ action: url.pathname.slice("/api/provider/".length), body: route.request().postDataJSON() });
      return json(list([codex, relay]));
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const words = {
  en: { prov: "Provider's proxy", direct: "Direct", custom: "Custom", save: "Save" },
  zh: { prov: "供应商代理", direct: "直连", custom: "自定义", save: "保存" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh"]) {
    const w = words[lang];
    const open = async (t, url) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const page = await (await browser.newContext({ viewport: { width: 900, height: 760 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      const posts = [], reads = { done: 0 };
      await page.route("**/*", serve(lang, posts, reads));
      await page.goto("http://magpie.test/" + url);
      return { page, errors, posts, reads };
    };
    const line = (page, k) => page.locator(`.editor .acct-proxy[data-${/^[a-f0-9]{10}$/.test(k) ? "key" : "user"}="${k}"]`);
    const mode = (page, k) => line(page, k).locator(".proxy-mode .opt.on").textContent();
    const addr = (page, k) => line(page, k).locator(".proxy-url");
    // the editor as it first draws, Advanced opened, and its Save
    const editor = async (page, reads) => {
      await page.locator(".editor").waitFor({ timeout: SLOW + 5000 });
      assert.equal(reads.done, 1, "the editor was drawn before the fresh list was in");
      const adv = page.locator(".editor details.advanced");
      await adv.waitFor({ state: "attached" });
      if (!(await adv.evaluate((d) => d.open))) await adv.locator(":scope > summary").click();
      await page.locator(".editor .acct-proxy").first().waitFor();
    };
    const save = async (page, posts) => {
      const n = posts.length;
      await page.locator(".editor .bar").getByRole("button", { name: w.save, exact: true }).click();
      for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
      assert.equal(posts.length, n + 1, "Save posted nothing");
      return posts.at(-1);
    };
    const codexSaved = async (page, posts) => {
      assert.equal(await mode(page, "me@example.com"), w.custom);
      assert.equal(await addr(page, "me@example.com").inputValue(), "socks5://10.0.0.5:1080");
      assert.equal(await mode(page, "spare@example.com"), w.direct);
      assert.equal(await mode(page, "third@example.com"), w.prov);
      assert.equal(await page.locator(".editor .proxy-pick .proxy-url").inputValue(), "http://10.0.0.2:7890");
      const saved = await save(page, posts);
      assert.equal(saved.body.id, "codex");
      assert.equal(saved.body.proxy, "http://10.0.0.2:7890");
      assert.deepEqual(saved.body.accountProxies, codex.accountProxies);
    };

    test(`${engine} ${lang}: a window opened on Codex's editor opens it on the fresh list, and Save keeps each account's proxy`, async (t) => {
      const { page, errors, posts, reads } = await open(t, "?view=providers&edit=codex");
      await editor(page, reads);
      await codexSaved(page, posts);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: Codex opened from another page before the list is in keeps each account's proxy`, async (t) => {
      const { page, errors, posts, reads } = await open(t, "?view=agents");
      await page.waitForFunction(() => typeof openProvider === "function");
      await page.evaluate(() => openProvider("codex", { advanced: true }));
      await editor(page, reads);
      await codexSaved(page, posts);
      assert.deepEqual(errors, []);
    });

    test(`${engine} ${lang}: a provider's keys keep their proxies and its headers, opened before the list is in`, async (t) => {
      const { page, errors, posts, reads } = await open(t, "?view=providers&edit=relay");
      await editor(page, reads);
      assert.equal(await mode(page, "aaaaaaaaaa"), w.custom);
      assert.equal(await addr(page, "aaaaaaaaaa").inputValue(), "socks5://10.0.0.5:1080");
      assert.equal(await mode(page, "bbbbbbbbbb"), w.direct);
      const saved = await save(page, posts);
      assert.equal(saved.body.id, "relay");
      assert.equal(saved.body.proxy, "http://10.0.0.2:7890");
      assert.deepEqual(saved.body.accountProxies, relay.accountProxies);
      assert.deepEqual(saved.body.headers, relay.headers);
      assert.deepEqual(errors, []);
    });
  }
}
