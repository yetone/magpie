// Run with Node's test runner and Playwright on the module path; see README.md.
// #2383 (fangzhengjin): a provider the user added, at an https:// address
// whose certificate nothing trusts (a vLLM on the LAN, Ollama behind a
// self-signed cert), has a Certificate row with "Don't check its
// certificate" and a note of the risk. It opens as saved, Save posts it,
// and Fetch models before a Save asks with it. One at an http:// address,
// a preset's and a signed-in account have no such row, and a preset's
// Save never sends it. With chat at http://, a Decisions URL, an Image and
// video URL or a backup address at https:// is one of its own too
// (provider.UncheckedHosts): the row is there, and a Save that changes
// nothing keeps it, HTTP/1.1 only and the client certificate. Every
// language, wide and narrow.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const base = {
  icon: "generic", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "qwen3-32b", name: "qwen3-32b", on: true }], agents: [], fallback: [], headers: {},
  key: { set: false, masked: "" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "", searches: false,
};
const vllm = { ...base, id: "vllm", name: "LAN vLLM", chat: "https://192.168.1.20:8443/v1", takesInsecureTLS: true, insecureTLS: false };
const kept = { ...base, id: "kept", name: "Kept Box", chat: "https://ollama.corp.example/v1", takesInsecureTLS: true, insecureTLS: true };
const plain = { ...base, id: "plain", name: "Plain Box", chat: "http://192.168.1.21:8000/v1", takesInsecureTLS: true };
const mine = { ...base, chat: "http://192.168.1.21:8000/v1", takesInsecureTLS: true, insecureTLS: true, takesHTTP1: true, http1: true, takesClientCert: true, clientCert: "/me/client.pem", clientKey: "/me/client-key.pem", serverCA: "/me/ca.pem", takesAddresses: true };
const beside = [
  { ...mine, id: "at-decisions", name: "At Decisions", decisions: "https://dec.box.lan/v1", takesDecisions: true },
  { ...mine, id: "at-media", name: "At Media", mediaURL: "https://media.box.lan/v3" },
  { ...mine, id: "at-backup", name: "At Backup", addresses: ["https://backup.box.lan/v1"] },
];
const openai = { ...base, id: "openai", name: "OpenAI", preset: "openai", chat: "https://api.openai.example/v1", key: { set: true, masked: "sk-…one" }, takesInsecureTLS: false };
const codex = {
  id: "codex", name: "Codex", icon: "codex-color", chat: "", responses: "", anthropic: "", catalog: "",
  models: [{ id: "gpt-6", name: "GPT-6", on: true }], agents: [], fallback: [], headers: {}, keyList: [],
  account: { agent: "codex", agentName: "Codex", user: "me@example.com", plan: "PLUS", logins: [{ user: "me@example.com", plan: "PLUS", active: true, on: true }] },
  proxy: "", takesInsecureTLS: false,
};

function serve(lang, posts) {
  const providers = {
    providers: [vllm, kept, plain, ...beside, openai, codex],
    presets: [{ id: "openai", name: "OpenAI", kind: "vendor", icon: "openai", chat: "https://api.openai.example/v1", added: true }],
    excluded: [], gateway: { running: true, window: true },
  };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname.startsWith("/api/provider/") && route.request().method() === "POST") {
      const action = url.pathname.slice("/api/provider/".length);
      posts.push({ action, body: route.request().postDataJSON() });
      if (action === "models") return json({ count: 1, provider: vllm });
      return json(providers);
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const strings = [
  "Certificate", "Don't check its certificate",
  "On, magpie takes any certificate: for your own server with a self-signed one or one from your company's CA. It then can't tell the server from another machine answering at its address: turn it on only on a network you trust. Off, a certificate that can't be verified is refused.",
];

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      const open = async (t, name) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        let page;
        t.after(async () => {
          if (process.env.ARTIFACT_DIR && page) {
            await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
            await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${name}-insecure-tls.png`), fullPage: true });
          }
          await browser.close();
        });
        page = await (await browser.newContext({ viewport: { width, height: 760 }, reducedMotion: "reduce" })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        const posts = [];
        await page.route("**/*", serve(lang, posts));
        await page.goto("http://magpie.test/?view=providers");
        const w = await page.evaluate(([lang, ks]) => Object.fromEntries(ks.map((k) => [k, (I18N[lang] || {})[k] || k])), [lang, [...strings, "Save", "Fetch models"]]);
        await page.locator(".row.provider", { hasText: name }).click();
        await page.locator(".editor .bar").waitFor();
        return { page, errors, posts, w };
      };
      const row = (page, w) => page.locator(".editor label.tick", { hasText: w["Don't check its certificate"] });
      const box = (page, w) => row(page, w).locator("input");
      const save = async (page, posts, w) => {
        const n = posts.length;
        await page.locator(".editor .bar").getByRole("button", { name: w.Save, exact: true }).click();
        for (let i = 0; i < 50 && posts.length === n; i++) await page.waitForTimeout(50);
        return posts.at(-1);
      };

      test(`${engine} ${lang} ${width}: a provider of the user's at https:// is set not to check its certificate, and saved so`, async (t) => {
        const { page, errors, posts, w } = await open(t, "LAN vLLM");
        if (lang !== "en") {
          const missing = await page.evaluate(([lang, ks]) => ks.filter((k) => !(I18N[lang] || {})[k]), [lang, strings]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
        }
        assert.equal(await row(page, w).isVisible(), true);
        assert.equal(await box(page, w).isChecked(), false, "opens checked as saved");
        await box(page, w).scrollIntoViewIfNeeded();
        const r = await row(page, w).boundingBox();
        assert.ok(r.width > 60 && r.x >= 0 && r.x + r.width <= width, `the row fits: ${JSON.stringify(r)}`);
        assert.ok(await page.locator(".editor", { hasText: w[strings[2]] }).count() > 0, "the note of the risk is shown");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true, "no sideways scroll");
        await box(page, w).check();
        // asked before a Save as it would be saved
        await page.locator(".editor .mfoot").getByRole("button", { name: w["Fetch models"], exact: true }).click();
        for (let i = 0; i < 50 && !posts.some((p) => p.action === "models"); i++) await page.waitForTimeout(50);
        const asked = posts.find((p) => p.action === "models");
        assert.ok(asked, "Fetch models asked");
        assert.equal(asked.body.insecureTLS, true, "Fetch models asks unchecked");
        const saved = await save(page, posts, w);
        assert.equal(saved.action, "save");
        assert.equal(saved.body.id, "vllm");
        assert.equal(saved.body.insecureTLS, true);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one saved unchecked opens ticked, and is saved checked`, async (t) => {
        const { page, errors, posts, w } = await open(t, "Kept Box");
        assert.equal(await box(page, w).isChecked(), true);
        await box(page, w).scrollIntoViewIfNeeded();
        await box(page, w).uncheck();
        const saved = await save(page, posts, w);
        assert.equal(saved.body.id, "kept");
        assert.equal(saved.body.insecureTLS, false);
        assert.deepEqual(errors, []);
      });

      test(`${engine} ${lang} ${width}: one whose only https:// address is not a chat one keeps its TLS settings through a Save`, async (t) => {
        for (const p of beside) {
          const { page, errors, posts, w } = await open(t, p.name);
          assert.equal(await row(page, w).isVisible(), true, p.name);
          assert.equal(await box(page, w).isChecked(), true, p.name);
          await page.locator(".editor .client-cert").waitFor({ state: "attached" });
          const { body } = await save(page, posts, w);
          assert.equal(body.id, p.id);
          for (const k of ["insecureTLS", "http1", "clientCert", "clientKey", "serverCA"]) assert.equal(body[k], p[k], p.name + ": " + k);
          assert.deepEqual(errors, []);
        }
      });

      test(`${engine} ${lang} ${width}: http://, a preset's and a sign-in's have no row, and a preset's Save sends none`, async (t) => {
        {
          const { page, errors } = await open(t, "Plain Box");
          assert.equal(await row(page, (await page.evaluate(([lang, k]) => ({ [k]: (I18N[lang] || {})[k] || k }), [lang, "Don't check its certificate"]))).isVisible(), false);
          assert.deepEqual(errors, []);
        }
        {
          const { page, errors, posts, w } = await open(t, "OpenAI");
          assert.equal(await row(page, w).count(), 0);
          const saved = await save(page, posts, w);
          assert.equal(saved.action, "save");
          assert.equal("insecureTLS" in saved.body, false, `a preset's Save sends none: ${JSON.stringify(saved.body)}`);
          assert.deepEqual(errors, []);
        }
        const { page, errors, w } = await open(t, "Codex");
        assert.equal(await row(page, w).count(), 0);
        assert.deepEqual(errors, []);
      });
    }
  }
}
