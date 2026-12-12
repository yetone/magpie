// Run with Node's test runner and Playwright on the module path; see README.md.
// A group's member whose provider is switched off (groupsState's
// providerOff) is said as that, by its provider's name and model, not as a
// bare id nothing serves: on the group's card, on a manual group's pick
// and in the editor, where its row is greyed and says why — the group skips
// it until the provider is on again (Discord: a found group's members of
// a provider switched off or removed stayed, to be taken out by hand).
// One whose provider is gone still says no provider serves it. One whose
// provider is on but takes no request says why, not "switched off"
// (groupsState's offWhy): Antigravity CLI kept to agy's own sign-in
// (Kelen_Yc on X: 明明打开且有额度), and one not set up. Every
// language, 1100 and 420 wide; the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const models = [{ id: "a/sol", name: "sol", providerName: "A Cloud", icon: "generic" }, { id: "a/luna", name: "luna", providerName: "A Cloud", icon: "openai" }, { id: "a/neon", name: "neon", providerName: "A Cloud", icon: "generic" }];
const AGY = "Antigravity (local agy CLI)";
const info = [
  { id: "a/sol", ready: true, provider: "a", name: "A Cloud", model: "sol", on: 1 },
  { id: "b/sol", ready: false, providerOff: true, provider: "b", name: "B Cloud", icon: "generic", model: "sol", on: 0 },
  { id: "c/sol", ready: false, on: 0 },
];
const base = { members: ["a/sol", "b/sol", "c/sol"], ready: true, memberInfo: info, offers: [], shared: [] };
const groups = { models, pools: [], groups: [
  { ...base, id: "auto-sol", name: "Sol", routing: "order" },
  { ...base, id: "hand", name: "Hand", routing: "manual", pick: "a/sol", picked: "a/sol" },
  // one magpie found (XYenon on Discord): its card leaves the member out
  { id: "auto-luna", name: "Luna", auto: true, routing: "order", ready: true, offers: [], shared: [],
    members: ["a/luna", "b/luna"], memberInfo: [
      { id: "a/luna", ready: true, provider: "a", name: "A Cloud", icon: "openai", model: "luna", on: 1 },
      { id: "b/luna", ready: false, providerOff: true, provider: "b", name: "B Cloud", icon: "anthropic", model: "luna", on: 0 },
    ] },
  // every member's provider off: nothing left to show, so they are said
  { id: "auto-terra", name: "Terra", auto: true, routing: "order", ready: false, offers: [], shared: [],
    members: ["b/terra"], memberInfo: [{ id: "b/terra", ready: false, providerOff: true, provider: "b", name: "B Cloud", icon: "anthropic", model: "terra", on: 0 }] },
  // its provider's switch is on, but its accounts only switch agy's sign-in
  { id: "neon", name: "Neon", routing: "order", ready: true, offers: [], shared: [],
    members: ["a/neon", "agy-cli/neon"], memberInfo: [
      { id: "a/neon", ready: true, provider: "a", name: "A Cloud", model: "neon", on: 1 },
      { id: "agy-cli/neon", ready: false, providerOff: true, offWhy: "kept", keptTo: "agy", provider: "agy-cli", name: AGY, icon: "generic", model: "neon", on: 0 },
    ] },
  // found, with a member whose provider isn't set up: skipped, not off
  { id: "auto-vega", name: "Vega", auto: true, routing: "order", ready: true, offers: [], shared: [],
    members: ["a/vega", "v/vega"], memberInfo: [
      { id: "a/vega", ready: true, provider: "a", name: "A Cloud", icon: "openai", model: "vega", on: 1 },
      { id: "v/vega", ready: false, providerOff: true, offWhy: "unready", provider: "v", name: "V Cloud", icon: "anthropic", model: "vega", on: 0 },
    ] },
] };

function serve(lang) {
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", path: "/test/codex", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) return new Promise(() => {});
      return json({ mine: true, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json(groups);
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de"]) {
    for (const width of [1100, 420]) {
      test(`${engine} ${lang} ${width}: a member whose provider is switched off is said as that`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const page = await (await browser.newContext({ viewport: { width, height: 900 } })).newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", serve(lang));
        // the groups magpie found shown, not folded under the user's (group-pin-found.test.cjs)
        await page.addInitScript(() => localStorage.setItem("magpie.routingFoundOpen", "1"));
        await page.goto("http://magpie.test/?view=groups");
        const say = (key, vars = {}) => page.evaluate(([lang, key, vars]) => {
          const s = (lang !== "en" && I18N[lang]?.[key]) || key;
          return s.replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? `{${k}}`);
        }, [lang, key, vars]);
        const off = await say("switched off"), why = await say("{name} is switched off: the group skips it until it is on again", { name: "B Cloud" });
        assert.notEqual(why, "", "the string");
        if (lang !== "en") assert.ok(!why.startsWith("{name} is switched off"), `${lang} has it in its own words`);

        // a card says each member as its provider then its model, apart
        // by the space between their spans (f1a4de736; #7016)
        const card = page.locator(".rt-group", { hasText: "Sol" }).first();
        await card.waitFor();
        assert.equal(await card.locator(".mem").first().textContent(), `A Cloud sol → B Cloud sol (${off}) → c/sol`);
        // a manual group's pick says why it is skipped
        const hand = page.locator(".rt-group", { hasText: "Hand" });
        const pick = hand.locator('.rt-pick[data-member="b/sol"]');
        assert.equal(await pick.locator(".n").textContent(), "sol");
        assert.equal(await pick.locator("small").textContent(), `B Cloud · ${off}`);
        // why it is skipped comes first, then what a click does (#7337)
        assert.equal((await pick.getAttribute("title")).split("\n")[0], why);
        assert.equal(await pick.evaluate((b) => b.classList.contains("off")), true);
        assert.equal((await hand.locator('.rt-pick[data-member="c/sol"]').getAttribute("title")).split("\n")[0], await say("No provider serves {id} now; it is skipped", { id: "c/sol" }));

        // a group magpie found lists only the members it can send to, and
        // its logos are theirs: the switched-off one is counted in a tag
        // that says why when hovered
        const found = page.locator(".rt-group", { hasText: "Luna" }).first();
        assert.equal(await found.locator(".mem").first().textContent(), "A Cloud luna");
        const tag = found.locator(".tag.rt-goff");
        assert.equal(await tag.textContent(), await say("{n} switched off", { n: 1 }));
        if (lang !== "en") assert.notEqual(await tag.textContent(), "1 switched off", `${lang} has it in its own words`);
        assert.equal(await tag.getAttribute("title"), why);
        const logos = await found.locator(".rt-ghandle").innerHTML();
        assert.ok(!logos.includes("anthropic"), "no logo of the provider switched off: " + logos);
        const terra = page.locator(".rt-group", { hasText: "Terra" }).first();
        assert.equal(await terra.locator(".mem").first().textContent(), `B Cloud terra (${off})`);
        assert.equal(await terra.locator(".tag.rt-goff").count(), 0);
        // its editor still has the member, greyed with why
        await found.locator("button", { hasText: await say("Edit") }).dispatchEvent("click");
        const fed = page.locator(".rt-gedit");
        assert.equal(await fed.locator(".fbrow", { has: page.locator(".n small", { hasText: `B Cloud · ${off}` }) }).count(), 1);
        await fed.locator("button", { hasText: await say("Cancel") }).first().dispatchEvent("click");
        await fed.waitFor({ state: "detached" });

        // kept to agy's own sign-in: said as that, with how to use it, never
        // as switched off
        const kept = await say("only switching {agent}'s sign-in", { agent: "agy" });
        const keptWhy = await say("{name} only switches {agent}'s sign-in, so no request goes to it through magpie and the group skips it. To use it here, untick Only switch {agent}'s sign-in under its accounts in Providers", { name: AGY, agent: "agy" });
        if (lang !== "en") assert.ok(!keptWhy.startsWith("{name} only"), `${lang} has it in its own words`);
        assert.ok(keptWhy.includes(await say("Only switch {agent}'s sign-in", { agent: "agy" })), "names the tick as Providers says it: " + keptWhy);
        assert.ok(keptWhy.includes(await say("Providers")), "names Providers as its page says it: " + keptWhy);
        const neon = page.locator(".rt-group", { hasText: "Neon" }).first();
        assert.equal(await neon.locator(".mem").first().textContent(), `A Cloud neon → ${AGY} neon (${kept})`);
        await neon.locator("button", { hasText: await say("Edit") }).dispatchEvent("click");
        const ned = page.locator(".rt-gedit");
        const krow = ned.locator(".fbrow", { has: page.locator(".n small", { hasText: `${AGY} · ${kept}` }) });
        assert.equal(await krow.count(), 1);
        assert.equal(await krow.getAttribute("title"), keptWhy);
        assert.equal(await krow.evaluate((r) => r.classList.contains("off")), true);
        assert.ok(!(await krow.textContent()).includes(off), "not said as switched off: " + await krow.textContent());
        await ned.locator("button", { hasText: await say("Cancel") }).first().dispatchEvent("click");
        await ned.waitFor({ state: "detached" });
        // not set up, in a found group: counted as skipped, with why
        const vega = page.locator(".rt-group", { hasText: "Vega" }).first();
        assert.equal(await vega.locator(".mem").first().textContent(), "A Cloud vega");
        const vtag = vega.locator(".tag.rt-goff");
        assert.equal(await vtag.textContent(), await say("{n} skipped", { n: 1 }));
        if (lang !== "en") assert.notEqual(await vtag.textContent(), "1 skipped", `${lang} has it in its own words`);
        assert.equal(await vtag.getAttribute("title"), await say("{name} isn't set up, so the group skips it: finish setting it up in Providers", { name: "V Cloud" }));

        // the editor: its row muted, saying why
        // the page puts back a scroll the reader didn't make, so at 420 the
        // button is clicked where it is
        await card.locator("button", { hasText: await say("Edit") }).dispatchEvent("click");
        const ed = page.locator(".rt-gedit");
        const row = ed.locator(".fbrow", { has: page.locator(".n small", { hasText: `B Cloud · ${off}` }) });
        assert.equal(await row.count(), 1);
        assert.equal(await row.getAttribute("title"), why);
        assert.equal(await row.evaluate((r) => r.classList.contains("off")), true);
        assert.equal(await row.locator(".n > span").first().textContent(), "sol");
        assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), true, "nothing spills");
        assert.deepEqual(errors, []);
      });
    }
  }
}
