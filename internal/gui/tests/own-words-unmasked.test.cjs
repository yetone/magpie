// Run with Node's test runner and Playwright on the module path; see README.md.
// Hide accounts hides the user's names, not magpie's own words (0xBCD18E on
// X: with it on, many titles and other words on Providers were hidden that
// name nobody). A provider named 测试 or 默认, or an account called Key, had
// the button 测试, the badge 默认 and every "Key" of a hint blurred with it.
//
// The names here are magpie's own words in the page's language. Beside each
// page stands the same page with names no word of magpie's has: what is
// hidden must be the same on both, text for text, so that nothing of
// magpie's is hidden and no name of the user's comes into sight for being
// one of its words. Every language, both engines.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { fixture } = require("./fixtures/caller-keys.cjs");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
const boot = process.env.CI ? 60000 : 30000;
const ENGINES = [["Chromium", chromium], ["WebKit", webkit]].filter(([n]) => !process.env.BROWSER || n.toLowerCase() === process.env.BROWSER);
const LANGS = ["en", "zh", "zh-TW", "ja", "de", "ko"].filter((l) => !process.env.LANGS || process.env.LANGS.split(",").includes(l));
// what the user calls five providers and two accounts: these words of
// magpie's as the page says them, or names it never says
const SAID = ["Test", "Default", "Fallback", "Key", "Models", "Accounts", "Auto"];
const APART = ["鑫鑫", "淼淼", "焱焱", "垚垚", "犇犇", "骉骉", "羴羴"];

const base = { icon: "generic", chat: "", responses: "", anthropic: "", catalog: "", agents: [], fallback: [], headers: {}, keyList: [], proxy: "" };
const gpt = [{ id: "gpt-4o", name: "GPT-4o", on: true }];
const MAIL = "dev.one@example.com";
function world(names) {
  const [test, dflt, fallback, key, models, account, auto] = names;
  const own = (id, name, o = {}) => ({ ...base, id, name, host: id + ".relay.example.com", chat: "https://" + id + ".relay.example.com/v1", models: gpt,
    key: { set: true, masked: "sk-" + id + "…7a2f" }, hideWords: [name, "https://" + id + ".relay.example.com/v1", id + ".relay.example.com"], ...o });
  const login = (user, o) => ({ agent: "codex", user, plan: "PLUS", on: true, ...o });
  const providers = [own("p1", test, { off: true }), own("p2", dflt, { fallback: ["p3/gpt-4o"] }), own("p3", fallback), own("p4", key), own("p5", models),
    { ...base, id: "deepseek", name: "DeepSeek", preset: "deepseek", icon: "deepseek-color", host: "api.deepseek.com", chat: "https://api.deepseek.com/v1", models: gpt, key: { set: true, masked: "sk-u…91c0" } },
    { ...base, id: "codex", name: "Codex", icon: "codex-color", models: [{ id: "gpt-6", name: "GPT-6", on: true }],
      account: { agent: "codex", agentName: "Codex", user: MAIL, plan: "PLUS", logins: [login(MAIL, { active: true }), login(account), login(auto)] } }];
  const mods = providers.map((p) => ({ id: p.id + "/gpt-4o", name: "gpt-4o", provider: p.id, providerName: p.name, icon: p.icon }));
  const group = (id, members) => ({ id, name: id, members, routing: "order", ready: true, accounts: [], memberInfo: members.map((x) => {
    const m = mods.find((y) => y.id === x);
    return { id: x, ready: true, provider: m.provider, name: m.providerName, icon: m.icon };
  }) });
  const now = Date.now(), at = (s) => new Date(now - s * 1000).toISOString(), soon = (d) => new Date(now + d * 864e5).toISOString();
  const req = (id, w) => ({ id, seq: id, time: at(5 - id), agent: "claude", model: w.provider + "/gpt-4o", provider: w.provider, order: [w],
    tries: [{ id: w.id, model: w.model, start: at(4), done: false }], done: false, status: 0 });
  const agent = (id, name) => ({ id, name, icon: "generic", path: "/fixture/" + id, wired: true, source: "magpie",
    fields: [{ key: "model", label: "model", value: "p2/gpt-4o", options: mods.map((m) => ({ value: m.id, label: m.id })) }] });
  return {
    keys: [{ id: "laptop", name: account, masked: "sk-magpie-key-…111111" }, { id: "k2", name: test, masked: "sk-magpie-key-…222222", models: ["p2/gpt-4o"] }],
    "/api/providers": { providers, excluded: [], groups: [], presets: [["deepseek", "DeepSeek"], ["volcengine", "Volcengine Ark"], ["stepfun", "StepFun"], ["openrouter", "OpenRouter"]].map(([id, name]) => (
      { id, name, icon: "generic", kind: id === "openrouter" ? "relay" : "vendor", chat: "https://api." + id + ".com/v1" })).concat(
      // a partner's tagline is its own, the same for everyone, whatever words are in it
      { id: "acme", name: "Acme Relay", icon: "generic", kind: "partner", chat: "https://api.acme.com/v1", notes: { en: "Default models, one Key", zh: "默认模型，一个 Key", "zh-TW": "預設模型，一個 Key", ja: "デフォルトのモデル、Key は一つ", de: "Standard für alle Modelle", ko: "기본 모델, Key 하나" } }),
      gateway: { running: true, window: true, mine: true, url: "http://127.0.0.1:3999", lan: false, lanURLs: [], calls: [], groups: [] } },
    "/api/usage/quotas": [
      ...providers.slice(1, 3).map((p) => ({ provider: p.id, name: p.name, icon: "generic", plan: "", readAt: at(1), windows: [{ name: "Balance", used: 10 }] })),
      ...[MAIL, account, auto].map((user) => ({ provider: "codex", name: "Codex", kind: "subscription", icon: "codex-color", plan: "Plus", user, readAt: at(1), windows: [{ name: "5h", used: 20, resetsAt: soon(0.2) }] })),
    ],
    "/api/groups": { models: mods, pools: [], deciders: [], found: true, templates: [], groups: [group(account, ["p2/gpt-4o", "p3/gpt-4o"]), group("mine", ["p4/gpt-4o", "p5/gpt-4o"])] },
    "/api/gateway/trace": { mine: true, now: at(0), seq: 3, totals: { requests: 3, rerouted: 0, errors: 0 }, routes: [
      req(1, { id: "p2", provider: "p2", name: dflt, who: "sk-p2…7a2f", kind: "key", model: "gpt-4o" }),
      req(2, { id: "p3", provider: "p3", name: fallback, who: "sk-p3…7a2f", kind: "key", model: "gpt-4o" }),
      req(3, { id: "codex", provider: "codex", name: "Codex", who: account, kind: "account", model: "gpt-6" })] },
    "/api/gateway/history": { cut: false, days: [], routes: [] },
    "/api/plugins": { plugins: [] },
    state: { agents: [agent("claude", "Claude Code"), agent("codex", "Codex")], profiles: [{ name: account, summary: "Codex · p2/gpt-4o" }, { name: test, summary: "" }] },
  };
}

// i18n.js as the page reads it, telling of a word t() gave that stood
// unused when the user's name was written: el() would take that name for
// magpie's word, were they the same
const CLAIM = "function tookSaid(e, text) {\n";
const WORDS = fs.readFileSync(path.join(assets, "i18n.js"), "utf8");
const telling = WORDS.replace(CLAIM, CLAIM + `    if (tSaid && /^(${APART.join("|")})$/.test(text) && !/${APART.join("|")}/.test(tSaid) && !e.classList.contains("own-name")) (window.leftOver ||= []).push(tSaid + " before " + e.tagName + "." + e.className);\n`);

function serve(lang, w, panel, more = {}) {
  const settings = { theme: "light", lang, tray: "panel", quotaLeft: false, currency: "usd" };
  const rest = fixture(lang, "light", [], { keys: structuredClone(w.keys) });
  return async (route) => {
    const url = new URL(route.request().url()), p = url.pathname, json = (data) => route.fulfill({ json: data });
    if (more[p]) return more[p](route, url);
    if (p === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:${JSON.stringify(lang)},theme:"light",web:${!panel}};` });
    if (p === "/i18n.js") return route.fulfill({ contentType: "text/javascript", body: telling });
    if (p === "/api/state") return json({ ...w.state, settings });
    if (p === "/api/settings") return json(settings);
    if (p === "/api/gateway/trace" && url.searchParams.get("wait")) return new Promise(() => {});
    if (w[p]) return json(w[p]);
    return rest(route);
  };
}

// what is hidden: where it stands and the text round it, each hidden bit
// as its place in names (‹2›)
const hiddenIn = (names) => {
  const no = (raw) => { const i = names.indexOf(raw); return "‹" + (i < 0 ? raw : i) + "›"; };
  const at = (e) => {
    const a = [];
    for (; e && e !== document.body && a.length < 4; e = e.parentElement) if (!/^pii/.test(e.className) && !(e.matches("li.why span"))) a.unshift([e.tagName.toLowerCase(), ...String(e.getAttribute("class") || "").split(/\s+/).filter((c) => c && c !== "slim")].join(".")); // slim goes by how wide the names are
    return a.join(">");
  };
  const out = [], runs = new Set([...document.querySelectorAll(".pii")].map((p) => p.parentElement.className === "pii-run" ? p.parentElement : p));
  // in a reason's line, with the words on each side: of two alike there,
  // magpie's word and the login, the login is the one to go
  const beside = (r) => {
    const li = r.closest("li.why"), a = document.createRange(), b = document.createRange();
    if (!li) return ["", ""];
    a.setStart(li, 0), a.setEndBefore(r), b.setStartAfter(r), b.setEnd(li, li.childNodes.length);
    return [a.toString().slice(-6), b.toString().slice(0, 6)];
  };
  for (const r of runs) {
    const [before, after] = beside(r);
    out.push(at(r) + " | " + before + (r.className === "pii" ? [r] : [...r.childNodes]).map((n) => n.className === "pii" ? no(n.dataset.raw) : n.textContent.replace(/\d+/g, "#")).join("") + after);
  }
  for (const [a, d] of [["title", "piiTitle"], ["placeholder", "piiPlaceholder"]]) for (const e of document.querySelectorAll(`[data-pii-${a}]`)) if (d in e.dataset) out.push(a + " " + at(e) + " | " + e.getAttribute(a).replace(/•+/g, "‹›").replace(/\d+/g, "#"));
  return out.sort();
};
const less = (a, b) => { b = [...b]; return a.filter((x) => { const i = b.indexOf(x); if (i < 0) return true; b.splice(i, 1); return false; }); };

// Where a word of magpie's stays hidden: its text can be read two ways, and
// in doubt it hides: de, ko: the counted accounts in a plan's tooltip read
// as another line with a name.
const DOUBT = { de: [/# von # ‹›/g, "# von # Konten"], ko: [/‹› #개 중 #개/g, "계정 #개 중 #개"] };
const settled = (lang, list) => list.map((x) => DOUBT[lang] && x.startsWith("title ") ? x.replace(...DOUBT[lang]) : x);

const STEPS = [
  ["Providers", "?view=providers", 7],
  ["a provider's editor", "?view=providers", 7, () => openProvider("p3", { advanced: true })],
  ["Routing", "?view=routing", 3],
  ["Settings", "?view=settings&tab=models", 0],
  ["the panel's Usage", "?mode=panel", 3, () => setPanelTab("usage")],
];
const REST = [
  ["a subscription's editor", "?view=providers", 7, () => openProvider("codex", { advanced: true })],
  ["the Add sheet", "?view=providers", 7, () => openAddSheet()],
  ["Usage", "?view=usage", 3], ["Gateway", "?view=gateway", 0], ["Agents", "?view=agents", 1],
  ["Settings, General", "?view=settings&tab=general", 0], ["Settings, Network", "?view=settings&tab=network", 0],
  ["the panel's Agents", "?mode=panel", 1, () => setPanelTab("agents")],
];

for (const [engineName, engine] of ENGINES) {
  const launch = () => engine.launch(engine === chromium ? { channel: "chromium" } : {});
  const opened = async (browser, errors) => {
    const context = await browser.newContext({ viewport: { width: 1000, height: 900 }, reducedMotion: "reduce" });
    await context.addInitScript(() => { try { localStorage.setItem("magpie.offProvidersOpen", "1"); localStorage.setItem("magpie.maskEmails", location.search.includes("shown") ? "0" : "1"); } catch {} });
    return async (url, lang, w, more) => {
      const page = await context.newPage();
      page.on("pageerror", (e) => errors.push(e.message));
      await page.route("**/*", serve(lang, w, url.includes("mode=panel"), more));
      await page.goto("http://magpie.test/" + url);
      await page.waitForFunction((shown) => typeof hideAccounts === "object" && (shown || document.body.classList.contains("masked") && window.magpieSays), url.includes("shown"), { timeout: boot });
      return page;
    };
  };

  for (const lang of LANGS) {
    test(`Hide accounts leaves magpie's own words in sight and hides the same names (${engineName}, ${lang})`, { timeout: 600000 }, async (t) => {
      assert.notEqual(telling, WORDS, "tookSaid has moved: the leftover words go unwatched");
      const browser = await launch();
      t.after(() => browser.close());
      const errors = [], open = await opened(browser, errors), leftOver = new Set(), wrong = {};
      const words = await (async () => {
        const page = await open("?view=settings&tab=about", lang, world(APART));
        const said = await page.evaluate((ks) => ks.map((k) => t(k)), SAID);
        await page.close();
        return said;
      })();
      assert.equal(new Set(words).size, SAID.length, "seven different names: " + words);

      for (const [step, url, least, act] of lang === "en" || lang === "zh" ? [...STEPS, ...REST] : STEPS) {
        const [ours, apart] = await Promise.all([words, APART].map((names) => open(url, lang, world(names))));
        if (act) for (const p of [ours, apart]) {
          await p.waitForFunction((n) => document.querySelectorAll(".pii").length >= n, Math.min(least, 1), { timeout: boot });
          await p.evaluate(act);
        }
        // both pages settle on the same, and stay so
        let a, b, same = 0;
        for (const end = Date.now() + boot; same < 3 && Date.now() < end;) {
          [a, b] = (await Promise.all([ours.evaluate(hiddenIn, words), apart.evaluate(hiddenIn, APART)])).map((list) => settled(lang, list));
          same = b.length >= least && !less(a, b).length && !less(b, a).length ? same + 1 : 0;
          if (same < 3) await ours.waitForTimeout(200);
        }
        assert.ok(b.length >= least, `${step}: ${b.length} hidden, of ${least} at least`);
        if (!same) wrong[step] = { hidden: less(a, b), shown: less(b, a) };
        for (const x of await apart.evaluate(() => window.leftOver || [])) leftOver.add(step + ": " + x);
        if (step === "a provider's editor") {
          // and in so many words: the field Fallback is named, its provider isn't
          const labels = await ours.evaluate((w) => [...document.querySelectorAll("label")].filter((l) => l.textContent === w).map((l) => l.querySelectorAll(".pii").length), words[2]);
          assert.ok(labels.length && labels.every((n) => !n), "the field's label " + words[2] + " in sight");
        }
        await Promise.all([ours.close(), apart.close()]);
      }
      assert.deepEqual(wrong, {}, "a word of magpie's hidden, or the user's name in sight for being one");
      assert.deepEqual([...leftOver], [], "a word of magpie's stood unused as the user's name was written");
      assert.deepEqual(errors, []);
    });
  }

  // every sentence of magpie's with a name put into it: the name is hidden,
  // whatever the sentence says beside it
  test(`a name inside any sentence of magpie's is never taken for its words (${engineName})`, { timeout: 600000 }, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const errors = [], open = await opened(browser, errors);
    for (const lang of LANGS) {
      const page = await open("?view=settings&tab=about", lang, world(APART));
      const out = await page.evaluate((keys) => {
        const shown = [], kept = [0, 0], e = document.createElement("span"), here = I18N[locale] || Object.fromEntries(Object.keys(I18N.zh).map((k) => [k, k]));
        const phrases = [...new Set(Object.values(here))].map((p) => p.replace(/^window: /, ""));
        for (const w of [...keys.map((k) => t(k)), "Key", "Codex"]) for (const p of phrases) {
          if (!p.includes("{")) continue;
          for (const v of [w, w + " 2"]) {
            // its places in the slots, but for those of a figure or a time
            const slots = [];
            const s = p.split(/(\{\w+\})/).reduce((s, x) => { if (x[0] !== "{") return s + x; if (/^.(n|m|when|time|date|weekday|ago|days|hours|secs|ms|duration|pct|size|tokens|turns|total|usd|price|amount).$/.test(x)) return s + "7"; slots.push(s.length); return s + v; }, "");
            for (const i of slots) if (magpieSays(s, i, w, e)) shown.push(s.slice(0, 80));
          }
          if (w === "Codex" || !p.includes(w)) continue;
          const s = p.split(/\{\w+\}/).join("鑫鑫");
          for (let i = s.indexOf(w); i >= 0; i = s.indexOf(w, i + 1)) kept[+magpieSays(s, i, w, e)]++;
        }
        return { shown, kept };
      }, SAID);
      assert.deepEqual(out.shown.slice(0, 5), [], `${lang}: ${out.shown.length} names in sight`);
      assert.ok(out.kept[1] > 30 && out.kept[0] <= out.kept[1] / 5, `${lang}: magpie's own words beside a name, hidden and in sight: ${out.kept}`);
      await page.close();
    }
    assert.deepEqual(errors, []);
  });

  // an element written with t()'s word, against one written with a name of
  // the user's that is the same word: at once after it, through shownEl, or
  // passed through t() as a menu passes its options
  test(`a name written as magpie said the same word is still a name (${engineName})`, { timeout: 180000 }, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const errors = [], open = await opened(browser, errors), page = await open("?view=settings&tab=about", "en", world(APART));
    const out = await page.evaluate(() => {
      const says = (e) => magpieSays(e.textContent, 0, "Test", e), name = "Test", own = { text: name, own: true };
      const button = el("button", "", t("Test")), label = el("label", "", t("Test"));
      const passed = el("span", "", t(name)), later = (t("Test"), el("i", "", "x"), el("button", "", name)), shown = (t("Test"), shownEl("button", "", own));
      return { button: says(button), label: says(label), passed: says(passed), later: says(later), shown: says(shown) };
    });
    assert.deepEqual(out, { button: true, label: true, passed: false, later: false, shown: false });
    assert.deepEqual(errors, []);
  });

  // what tells magpie's words from the names is a script of its own
  // (ownwords.js), asked for once accounts hide: till it is in, and when it
  // can't be had, magpie's word hides with the name
  test(`magpie's own words are told apart once accounts hide (${engineName})`, { timeout: 180000 }, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const errors = [], open = await opened(browser, errors), script = fs.readFileSync(path.join(assets, "ownwords.js"), "utf8");
    for (const fails of [false, true]) {
      let asked = 0, give;
      const due = new Promise((ok) => { give = ok; });
      const page = await open("?view=providers&shown", "zh", world(["测试", ...APART.slice(1)]), {
        "/ownwords.js": async (route) => {
          asked++;
          await due;
          return fails ? route.fulfill({ status: 500, body: "" }) : route.fulfill({ contentType: "text/javascript", body: script });
        },
      });
      await page.waitForFunction(() => document.querySelectorAll("#providers .name").length >= 5, null, { timeout: boot });
      await page.evaluate(() => { const b = el("button", "", t("Test")), s = el("span", "", "测试"); b.id = "ours"; s.id = "theirs"; document.body.append(b, s); });
      assert.deepEqual([await page.locator("#ours").textContent(), await page.locator(".pii").count(), asked], ["测试", 0, 0], "nothing hides, and nothing is asked for");
      await page.click("#pvMask");
      await page.waitForFunction(() => document.querySelector("#ours .pii") && document.querySelector("#theirs .pii"));
      give();
      if (!fails) await page.waitForFunction(() => !document.querySelector("#ours .pii"));
      await page.click("#pvMask");
      await page.waitForFunction(() => !document.querySelector(".pii"));
      await page.click("#pvMask");
      await page.waitForFunction(() => document.querySelector("#theirs .pii"));
      assert.equal(await page.locator("#ours .pii").count(), fails ? 1 : 0);
      if (!fails) assert.equal(asked, 1, "asked once");
      await page.close();
    }
    assert.deepEqual(errors, []);
  });

  // magpie gives a page its own language alone (onelang.go), and an English
  // one no words at all: it asks for them once, and hides till they are in
  if (LANGS.includes("en")) test(`an English page asks for magpie's words once (${engineName})`, { timeout: 180000 }, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    const errors = [], open = await opened(browser, errors);
    const block = (l) => new RegExp(`^  "?${l}"?: \\{\\n([\\s\\S]*?)^  \\},?\\n`, "m");
    let bare = WORDS;
    for (const l of ["zh", "zh-TW", "ja", "de", "ko"]) { assert.match(bare, block(l)); bare = bare.replace(block(l), ""); }
    const ja = block("ja").exec(WORDS)[1];
    for (const fails of [false, true]) {
      let asked = 0, give;
      const due = new Promise((ok) => { give = ok; });
      const page = await open("?view=providers", "en", world(SAID), {
        "/i18n.js": (route) => route.fulfill({ contentType: "text/javascript", body: bare }),
        "/words.js": async (route, url) => {
          assert.equal(url.searchParams.get("l"), "ja");
          asked++;
          await due;
          return fails ? route.fulfill({ status: 500, body: "" }) : route.fulfill({ contentType: "text/javascript", body: `takeWords("ja", {\n${ja}});\n` });
        },
      });
      await page.waitForFunction(() => document.querySelectorAll("#providers .name .pii").length >= 4, null, { timeout: boot }).catch((e) => { throw new Error(e.message + " " + errors); });
      await page.evaluate(() => { const b = el("button", "", t("Test")), s = el("span", "", "Test"); b.id = "ours"; s.id = "theirs"; document.body.append(b, s); });
      await page.waitForFunction(() => document.querySelector("#ours .pii") && document.querySelector("#theirs .pii"));
      give();
      if (!fails) await page.waitForFunction(() => !document.querySelector("#ours .pii"));
      for (let i = 0; i < 3; i++) {
        await page.evaluate((i) => { const b = el("button", "again", t("Fallback")); b.id = "again" + i; document.body.append(b); }, i);
        await page.waitForFunction(([i, fails]) => !!document.querySelector("#again" + i + " .pii") === fails, [i, fails]);
      }
      assert.equal(await page.locator("#theirs .pii").count(), 1, "the user's own Test stays hidden");
      assert.equal(await page.locator("#ours .pii").count(), fails ? 1 : 0);
      assert.equal(asked, 1, "asked once");
      await page.close();
    }
    assert.deepEqual(errors, []);
  });
}
