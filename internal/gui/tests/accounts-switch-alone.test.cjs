// Run with Node's test runner and Playwright on the module path; see README.md.
// Claude Code's and Codex's Accounts say that switching accounts needs no
// connecting the agent (Greatrobbort on X: "多账号这个我一直都没搞明白到底需要
// 在magpie关联agent不"): magpie moves the agent's own sign-in either way. A
// subscription the gateway alone uses, Copilot here, doesn't say it.
// The note says too what ticking does, which way of sharing out is in use and
// where to change it (iiiiiimone on X: "看得人云里雾里", #12180), naming places
// that are in the same form under those very words.
// Chromium and WebKit, every language, a wide and a narrow window; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { recordNavigationErrors } = require("./reader.cjs");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets");
const users = ["one@example.com", "two@example.com"];
const sub = (id, name, icon, agentName, routing) => ({
  id, name, icon, models: [], agents: [], fallback: [], headers: {}, keyList: [], ...(routing ? { routing } : {}),
  account: { agent: id, agentName, user: users[0], plan: "pro", logins: users.map((user, i) => ({ user, plan: "pro", active: i === 0, on: true })) },
});
const providers = [sub("claude", "Claude", "claudecode-color", "Claude Code"), sub("codex", "Codex", "openai", "Codex", "smart"), sub("copilot", "Copilot", "githubcopilot", "Copilot")];

function serve(lang, list = providers) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "dark" } });
    if (url.pathname === "/api/providers") return json({ providers: list, presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const says = {
  en: (a) => `${a} needn't be connected to magpie`,
  zh: (a) => `不需要把 ${a} 接入 magpie`,
  "zh-TW": (a) => `不需要把 ${a} 接入 magpie`,
  ja: (a) => `${a} を magpie に接続する必要はありません`,
  de: (a) => `Dafür muss ${a} nicht mit magpie verbunden sein`,
};

const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
for (const engine of engines) {
  for (const lang of Object.keys(says)) {
    for (const width of [1000, 560]) {
      test(`${engine} ${lang} ${width}px: Claude Code's and Codex's Accounts say switching needs no connecting`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang));
        for (const [name, agent, shown] of [["Claude", "Claude Code", true], ["Codex", "Codex", true], ["Copilot", "Copilot", false]]) {
          await page.goto("http://magpie.test/?view=providers");
          await page.locator(".row.provider", { hasText: name }).first().click();
          await page.locator(".editor .acc").first().waitFor();
          const text = await page.locator(".editor").innerText();
          assert.equal(text.includes(says[lang](agent)), shown, `${name}'s editor ${shown ? "doesn't say" : "says"} it needs no connecting`);
          if (shown) assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false, `${name}'s editor is wider than the window`);
        }
        assert.deepEqual(errors, []);
      });
    }
  }
}

// the note of a field and the words of the places it names, as the form has them
const readNote = (page) => page.evaluate(() => {
  const ed = document.querySelector("#modal .editor") || document.querySelector(".editor");
  const notes = [...ed.querySelectorAll(".hint.expl")].map((h) => h.textContent);
  return { note: notes.find((n) => n.startsWith(t("Requests go to the accounts you tick; one that is out of quota or fails is passed over until it recovers."))
      || n.startsWith(t("Requests go to the keys you tick; one that is out of quota or fails is passed over until it recovers."))) || "",
    advanced: ed.querySelector("details.advanced > summary, .advanced > summary, summary")?.textContent.trim() || "",
    labels: [...ed.querySelectorAll("label")].map((l) => l.textContent.trim()), asName: ed.querySelector(".auto-switch .as-name")?.textContent.trim() || "" };
});
const ways = { en: ["Quota first", "In turn"], zh: ["额度优先", "轮流"], "zh-TW": ["額度優先", "輪流"] };
for (const engine of engines) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    test(`${engine} ${lang}: the note says what ticking does, the way in use and where to change it`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const one = sub("codex", "Codex", "openai", "Codex");
      one.account.logins.pop();
      const keys = { id: "deep", name: "Deep", icon: "deepseek-color", chat: "https://api.example.com/v1", models: [], agents: [], fallback: [], headers: {}, routing: "rotate",
        key: { set: true, masked: "sk-…one" }, balanceToken: { takes: false, set: false }, proxy: "",
        keyList: [{ id: "k1", name: "Main", masked: "sk-…one", on: true, active: true }, { id: "k2", name: "Spare", masked: "sk-…two", on: true }] };
      const cases = [
        ["quota first, by default", sub("codex", "Codex", "openai", "Codex"), 0, true],
        ["in turn", sub("codex", "Codex", "openai", "Codex", "rotate"), 1, true],
        ["Claude Code", sub("claude", "Claude", "claudecode-color", "Claude Code"), 0, true],
        ["a provider's keys", keys, 1, false],
        ["one account", one, -1, false],
      ];
      for (const [what, p, way, moves] of cases) {
        const page = await browser.newPage({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        recordNavigationErrors(page, engine, errors);
        await page.route("**/*", serve(lang, [p]));
        await page.goto("http://magpie.test/?view=providers");
        await page.locator(`.row.provider[data-id="${p.id}"]`).first().click();
        await page.locator(".editor .acc").first().waitFor();
        if (moves) await page.locator(".editor .auto-switch .as-name").waitFor();
        const { note, advanced, labels, asName } = await readNote(page);
        if (way < 0) assert.equal(note, "", `${what}: with nothing to share out the note names no way`);
        else {
          const routing = await page.evaluate(() => t("Routing"));
          assert.ok(note, `${what}: no note says what ticking does`);
          assert.ok(note.includes(advanced) && advanced, `${what}: the note names ${JSON.stringify(advanced)}, the fold the form has`);
          assert.ok(note.includes(routing) && labels.includes(routing), `${what}: the note names Routing, a field of the form (${labels})`);
          const name = ways[lang]?.[way] || await page.evaluate((w) => t(w), ways.en[way]);
          assert.ok(note.includes(name), `${what}: the note says the way in use is ${name}: ${note}`);
          assert.equal(note.includes(ways[lang]?.[1 - way] || await page.evaluate((w) => t(w), ways.en[1 - way])), false, `${what}: the note names a way not in use`);
          if (moves) assert.ok(asName && note.includes(asName), `${what}: the note names the switch ${JSON.stringify(asName)}`);
          assert.doesNotMatch(note, /\{[a-z]+\}/, `${what}: a placeholder is left`);
        }
        assert.deepEqual(errors, []);
        await page.close();
      }
    });
  }
}
