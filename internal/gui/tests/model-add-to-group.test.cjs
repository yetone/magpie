// Run with Node's test runner and Playwright on the module path; see README.md.
// A provider's model put in a routing group from its own chip (Echio233 on
// X: right-click a model in the provider's list and add it to a group,
// rather than finding it again in Routing's picker). In a provider's
// editor a model chip's right-click has "Add to routing group…" under
// "Copy full ID". It opens the app's menu of the user's own groups that
// can take the model: a group of decision models and a group magpie found
// are not in it, a group that has the model already is ticked and can't be
// picked. A pick saves that group through groups/save, as Routing saves a
// change made outside its editor: the group as it was, the model's full
// id after its members. The footer says so, and the group is ticked the
// next time. "New routing group…" opens Routing's editor with the model in
// it, as "Make a routing group of" does. A model not picked and saved is
// in no group's reach: the footer says to pick and save it first, and no
// menu opens. With Routing switched off the item isn't there. In every
// language, Chromium and WebKit, at a narrow window.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");
const { expectStatus } = require("./reader.cjs");
const { I18N } = require("./strings.cjs").strings();
const say = (lang, k, args = {}) => Object.entries(args).reduce((s, [a, v]) => s.replace(`{${a}}`, v), lang === "en" ? k : I18N[lang][k]);

const assets = path.resolve(__dirname, "../assets");
const GLM = "relay/zai/glm-5.3-flash";
const relay = {
  id: "relay", name: "Relay", icon: "generic", chat: "https://relay.example.com/v1", responses: "", anthropic: "", catalog: "",
  models: [{ id: "zai/glm-5.3-flash", name: "GLM 5.3 Flash", on: true }, { id: "gpt-5.1", name: "gpt-5.1", on: false }, { id: "kimi-k3", name: "Kimi K3", on: true }],
  agents: [], fallback: [], headers: {}, chosen: ["zai/glm-5.3-flash", "kimi-k3"],
  key: { set: true, masked: "sk-…one" }, keyList: [], balanceToken: { takes: false, set: false }, proxy: "",
  groups: { "kimi-k3": ["group/coding"] },
};
const groupsState = () => ({
  groups: [
    // has Kimi K3 named, and GLM at a level of its own
    { id: "coding", name: "Coding", members: ["relay/kimi-k3", GLM + ":high"], routing: "fallback", note: "day to day", weights: { "relay/kimi-k3": 2 } },
    { id: "cheap", name: "Cheap & fast", members: ["other/flash"], match: ["*mini*"], matched: ["other/o-mini"], routing: "cheapest" },
    { id: "judge", name: "Judge", members: ["relay/decider-1"] },
    { id: "found", name: "Found", members: ["other/flash"], auto: true },
    { id: "empty", name: "Empty", members: [] },
  ].map((g) => g.matched ? { ...g, members: [...g.members, ...g.matched] } : g),
  models: [
    { id: GLM, name: "GLM 5.3 Flash", provider: "relay", providerName: "Relay", icon: "generic" },
    { id: "relay/kimi-k3", name: "Kimi K3", provider: "relay", providerName: "Relay", icon: "generic" },
    { id: "other/flash", name: "Flash", provider: "other", providerName: "Other", icon: "generic" },
    { id: "other/o-mini", name: "O mini", provider: "other", providerName: "Other", icon: "generic" },
  ],
  deciders: [{ id: "relay/decider-1", name: "Decider", provider: "relay", providerName: "Relay", icon: "generic", decides: true }],
  drawers: [],
});

function serve(lang, saves, off) {
  const providers = { providers: [relay], presets: [], excluded: [], gateway: { running: true, window: true } };
  const state = { agents: [], profiles: [], settings: { lang, theme: "light" } };
  let gs = groupsState();
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true,featuresOff:${JSON.stringify(off)}};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/providers") return json(providers);
    if (url.pathname === "/api/groups/save") {
      const body = req.postDataJSON();
      saves.push(body);
      gs = { ...gs, groups: gs.groups.map((g) => g.id === body.id ? { ...g, members: [...body.members, ...(g.matched || [])] } : g) };
      return json(gs);
    }
    if (url.pathname === "/api/groups") return json(gs);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(engine, lang, t, off = []) {
  const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
  const page = await (await browser.newContext({ viewport: { width: 520, height: 760 }, reducedMotion: "reduce" })).newPage();
  t.after(async () => {
    if (process.env.ARTIFACT_DIR) {
      await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
      await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-model-add-to-group.png`) });
    }
    await browser.close();
  });
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], saves = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(lang, saves, off));
  await page.goto("http://magpie.test/?view=providers");
  await page.locator(".row.provider", { hasText: "Relay" }).click();
  await page.locator(".editor .mchips .mchip").first().waitFor();
  return { page, errors, saves };
}

const chipOf = (page, text) => page.locator(".editor .mchips .mchip", { hasText: text });
// scroll the chip in and let the frame pass before the right-click, or
// Chromium's late scroll event closes the menu it opened
async function rclick(page, c) {
  await c.scrollIntoViewIfNeeded();
  await page.waitForTimeout(150);
  await c.click({ button: "right" });
}
async function inView(page, box) {
  const b = await box.boundingBox(), vw = page.viewportSize().width;
  assert(b.x >= 0 && b.x + b.width <= vw, `the menu fits the window: ${b.x}+${b.width} in ${vw}`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
    const w = (k, args) => say(lang, k, args);
    test(`${engine} ${lang}: a model chip adds its model to a routing group`, async (t) => {
      const { page, errors, saves } = await open(engine, lang, t);
      const rowMenu = page.locator(".pop.row-menu"), menu = page.locator(".pop.model-group-menu");
      const glm = chipOf(page, "GLM 5.3 Flash");

      await rclick(page, glm);
      await rowMenu.waitFor();
      const names = await rowMenu.getByRole("menuitem").allTextContents();
      assert.equal(names[names.indexOf(w("Copy full ID")) + 1], w("Add to routing group…"), `under Copy full ID: ${names}`);
      await rowMenu.getByRole("menuitem", { name: w("Add to routing group…"), exact: true }).click();
      await menu.waitFor();
      await inView(page, menu);
      assert.equal(await menu.locator(".pm-head").textContent(), w("Add to routing group"));
      // the user's own groups that take chat models, then a new one; not
      // the decision models' group nor the one magpie found
      assert.deepEqual(await menu.locator(".pm-name").allTextContents(), ["Coding", "Cheap & fast", "Empty", w("New routing group…")]);
      // Coding has GLM at a level of its own: ticked, not to be picked
      const coding = menu.locator(".pm-item", { hasText: "Coding" });
      assert.equal(await coding.getAttribute("aria-checked"), "true");
      assert(await coding.isDisabled(), "a group that has it can't be picked");
      const cheap = menu.locator(".pm-item", { hasText: "Cheap & fast" });
      assert.equal(await cheap.getAttribute("aria-checked"), "false");
      await cheap.click();
      await menu.waitFor({ state: "detached" });
      await expectStatus(page, w("{model} added to {group}", { model: "zai/glm-5.3-flash", group: "Cheap & fast" }));
      // saved as Routing saves it: the group as it was, its pattern's
      // matches left to the pattern, the full id after its members
      assert.equal(saves.length, 1);
      assert.equal(saves[0].id, "cheap");
      assert.equal(saves[0].name, "Cheap & fast");
      assert.equal(saves[0].routing, "cheapest");
      assert.deepEqual(saves[0].match, ["*mini*"]);
      assert.deepEqual(saves[0].members, ["other/flash", GLM]);

      // ticked the next time, read again
      await rclick(page, glm);
      await rowMenu.getByRole("menuitem", { name: w("Add to routing group…"), exact: true }).click();
      await menu.waitFor();
      assert.equal(await menu.locator(".pm-item", { hasText: "Cheap & fast" }).getAttribute("aria-checked"), "true");
      // an empty group takes it as its first
      await menu.locator(".pm-item", { hasText: "Empty" }).click();
      await expectStatus(page, w("{model} added to {group}", { model: "zai/glm-5.3-flash", group: "Empty" }));
      assert.deepEqual(saves[1].members, [GLM]);

      // Kimi K3 is in Coding by name
      await rclick(page, chipOf(page, "Kimi K3"));
      await rowMenu.getByRole("menuitem", { name: w("Add to routing group…"), exact: true }).click();
      await menu.waitFor();
      assert(await menu.locator(".pm-item", { hasText: "Coding" }).isDisabled());
      await page.keyboard.press("Escape");
      await menu.waitFor({ state: "detached" });

      // not picked and saved: no group can take it yet
      await page.locator(".editor .mchips .mchips-rest").click();
      await chipOf(page, "gpt-5.1").waitFor();
      await rclick(page, chipOf(page, "gpt-5.1"));
      await rowMenu.getByRole("menuitem", { name: w("Add to routing group…"), exact: true }).click();
      await expectStatus(page, w("Pick {model} and save first, then add it to a routing group", { model: "gpt-5.1" }));
      assert.equal(await menu.count(), 0, "no menu for a model no group can take");
      assert.equal(saves.length, 2);

      // New routing group… opens Routing's editor with the model in it
      await rclick(page, glm);
      await rowMenu.getByRole("menuitem", { name: w("Add to routing group…"), exact: true }).click();
      await menu.waitFor();
      await menu.locator(".pm-item", { hasText: w("New routing group…") }).click();
      const ed = page.locator(".rt-gedit");
      await ed.waitFor();
      assert.equal(await ed.locator("input").first().inputValue(), "GLM 5.3 Flash");
      assert.equal(saves.length, 2, "nothing saved until its Save");
      assert.deepEqual(errors, []);
    });
  }
  test(`${engine}: no Add to routing group… with Routing switched off`, async (t) => {
    const { page, errors } = await open(engine, "en", t, ["routing"]);
    await rclick(page, chipOf(page, "GLM 5.3 Flash"));
    const rowMenu = page.locator(".pop.row-menu");
    await rowMenu.waitFor();
    const names = await rowMenu.getByRole("menuitem").allTextContents();
    assert(names.includes("Copy full ID") && !names.includes("Add to routing group…"), `${names}`);
    assert.deepEqual(errors, []);
  });
}
