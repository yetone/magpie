// Run with Node's test runner and Playwright on the module path; see README.md.
// What is off with an agent names the button that puts it right as the
// button beside it does (#2867): DeepSeek Harness's sentences said "Apply
// again" next to a pill that says "Reconnect", and the WSL ones "Use
// http://172.29.0.1:3425" next to "Use 172.29.0.1:3425". Every notice that
// quotes a button is here with the drift it comes with, in the window and
// the tray panel, in every language, in Chromium and WebKit; a new one that
// quotes something fails until it is listed. The API is faked.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const langs = ["en", "zh", "zh-TW", "ja", "de", "ko"];
const move = "http://172.29.0.1:3425";
const vars = { agent: "Codex", file: "/home/me/.dsh/config.json", model: "deepseek/flash", key: "MAGPIE_API_KEY", route: "magpie", distro: "Ubuntu-24.04", addr: "http://172.28.96.1:3425", to: move, host: "172.29.0.1:3425" };
// a notice that quotes a button, by how it starts, and its drift
const cases = [
  ["DeepSeek Harness's home patch layer ({file}) sets", { kind: "unwired" }],
  ["DeepSeek Harness starts on {model}, which magpie's route in {file}", { kind: "unwired" }],
  ["DeepSeek Harness's own key store ({file}) holds another {key}, which it uses over magpie's and", { kind: "unwired" }],
  ["DeepSeek Harness's own key store ({file}) doesn't hold {key}", { kind: "unwired" }],
  ["{agent} is pointed at magpie at {addr}, where nothing answers from WSL {distro}, but", { kind: "unreachable", move }],
  ["WSL {distro} reaches Windows at {to} now", { kind: "unreachable", move }],
  ["Until then, Disconnect from magpie puts", { kind: "proxied" }], // the button is in the dialog its pill opens
];
// ones that quote what is not on the row: a place they name, or an error
const elsewhere = [
  "Codex builds its model list at start-up, and the app-server open", // "Restart on magpie's Agents page"
  "Obsidian holds Copilot's settings", // Obsidian's Settings › Community plugins
  "dsh's web search goes through magpie", "DS Bot's web search goes through magpie", "DSH Desktop's web search goes through magpie", // Settings › Models › Web search
  "Codex's config names magpie as its model_provider but has no", // Codex's own error
  "Under WSL's NAT networking", // Settings › Network and sharing
  "Open Claude Magpie from Applications", "Claude Magpie is removed from Applications", // the Mac's Applications folder
  "Kimi Code reads this as it runs", "{agent} in WSL {distro} reads this as it runs", // Kimi Code's Settings › Providers
  "Magpie is a custom provider in Grok App's Settings", // Grok App's Settings › Account
  "Add 127.0.0.1 to NO_PROXY where that proxy is set, or to", "Have the proxy send 127.0.0.1 direct (a DIRECT rule for 127.0.0.0/8, or rule mode rather than global), or add 127.0.0.1 to \"Don't", // Windows' proxy settings
];
const row = (i) => `.row.agent[data-id="n${i}"]`;
const field = { key: "model", label: "model", value: "fake/m1", options: [{ value: "fake/m1", label: "m1", ref: "fake/m1" }] };

// the page's notices, read from the page itself, and what each quotes
const read = (page) => page.evaluate(() => NOTICES.filter((en) => /[“「„‘]/.test(t(en))));

function serve(lang, said) {
  // and one used past magpie, whose short line names its pill
  const agents = [...said, ["", { kind: "bypassed" }]].map(([detail, drift], i) => ({ id: "n" + i, name: "Agent " + i, icon: "generic", path: "/n" + i, wired: true, fields: [field],
    drift: { field: "model", now: "fake/m1", want: "fake/m1", addr: vars.addr, ...drift, detail } }));
  const state = { agents, profiles: [], settings: { lang, theme: "light" } };
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: state });
    if (url.pathname === "/api/drift") return route.fulfill({ json: Object.fromEntries(agents.map((a) => [a.id, a.drift])) });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

// quoted: the buttons a sentence names, by the language's own quotes;
// English has none round them, so there it is any button's name in it
const quoted = (lang, s) => lang === "en"
  ? s.match(/\b(?:Reconnect|Apply again|How to fix|Disconnect(?: from magpie)?)\b|\bUse (?:https?:\/\/)?[\d.]+:\d+/g) || []
  : [...s.matchAll(/“([^“”]+)”|「([^「」]+)」|„([^„“]+)“|‘([^‘’]+)’/g)].map((m) => m[1] || m[2] || m[3] || m[4]);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a notice names the button beside it as the button does", async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    const open = async (lang, mode, said) => {
      const page = await (await browser.newContext({ viewport: { width: mode ? 440 : 980, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(5000);
      page.setDefaultNavigationTimeout(60000);
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, said));
      await page.goto("http://magpie.test/" + (mode ? "?mode=" + mode : ""));
      await page.waitForFunction(() => typeof tNotice === "function" && typeof NOTICES === "object");
      return page;
    };

    // the whole sentences, from the page's list
    const zh = await open("zh", "", []);
    const all = await read(zh);
    await zh.context().close();
    const said = cases.map(([start, drift]) => {
      const en = all.filter((n) => n.startsWith(start));
      assert.equal(en.length, 1, `${en.length} notices start "${start}"`);
      return [en[0].replace(/\{(\w+)\}/g, (_, k) => { assert(vars[k], k); return vars[k]; }), drift];
    });
    const unlisted = all.filter((n) => ![...cases.map(([s]) => s), ...elsewhere].some((s) => n.startsWith(s)));
    assert.deepEqual(unlisted, [], "quotes a button, or a place: list it here with the drift it comes with");

    for (const lang of langs) {
      for (const mode of ["", "panel"]) {
        await t.test(`${lang} ${mode || "window"}`, async () => {
          const page = await open(lang, mode, said);
          for (let i = 0; i < said.length; i++) {
            const fix = page.locator(`${row(i)}.drifted .ag-fix`);
            await fix.waitFor({ state: "visible" });
            const name = await fix.getAttribute("aria-label");
            const why = (await fix.getAttribute("title")).split("\n").pop();
            assert.equal(why === said[i][0], lang === "en", "not in the page's language: " + why);
            const names = quoted(lang, why);
            assert(names.length, "names no button: " + why);
            let button = name;
            if (said[i][1].kind === "proxied") {
              await fix.click();
              const off = page.locator("#modal:not([hidden]) .drift-off");
              await off.waitFor();
              button = (await off.textContent()).trim();
              await page.keyboard.press("Escape");
              await page.waitForFunction(() => document.querySelector("#modal").hidden);
            }
            for (const n of names) assert.equal(n, button, why);
            if (!mode) assert.equal((await fix.textContent()).trim(), name);
          }
          const past = page.locator(`${row(said.length)}.drifted .ag-fix`);
          const line = (await past.getAttribute("title")).split("\n")[0], name = await past.getAttribute("aria-label");
          assert(line.toLowerCase().includes(name.toLowerCase()), `"${line}" doesn't name "${name}"`);
          await page.context().close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
