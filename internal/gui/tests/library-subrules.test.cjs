// Run with Node's test runner and Playwright on the module path; see README.md.
// 噜噜噜~ on Discord: a set of instructions is a main rule and sub-rules,
// each sub-rule a file of its own the main rule links to. A set with
// sub-rules opens on a strip of them (Main rule | each | +) over one editor;
// Link sub-rule puts a relative link to another file of the set at the
// cursor; a broken link is tagged on the row and named under the editor;
// a sub-rule typed in is saved with the page's Save; renamed or moved
// into a folder where its name is typed, and removed with a second click.
// A set without sub-rules has only a quiet + Sub-rule. An agent's Preview
// shows what saving writes into its file and beside it.
// Chromium and WebKit, at 1100 and 420, in every language; no backend, the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/lu";
const library = () => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "claude", name: "Claude Code", icon: "", instructions: `${HOME}/.claude/CLAUDE.md` }],
  instructions: {
    shared: "Be brief.",
    sets: [
      { id: "default", name: "", on: true, text: "Be brief. See [testing](testing.md) and [old](gone.md).", subs: [{ name: "testing.md", text: "Run go test." }], issues: [{ file: "", target: "gone.md", why: "missing" }] },
      { id: "work", name: "Work", on: false, text: "Work rules." },
    ],
    agents: [{ agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: true, extra: "" }],
  },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
});

// the library's side of a change of the sub-rules, enough for the page
function apply(lib, c) {
  const set = (id) => lib.instructions.sets.find((x) => x.id === id);
  const md = (n) => n.endsWith(".md") ? n : n + ".md";
  for (const [id, v] of Object.entries(c.texts || {})) set(id).text = v;
  for (const [id, m] of Object.entries(c.subTexts || {})) for (const [n, v] of Object.entries(m)) set(id).subs.find((s) => s.name === n).text = v;
  if (c.subLock) set(c.subLock.set).subs.find((s) => s.name === c.subLock.name).locked = !!c.subLock.locked;
  if (c.subAdd) { const x = set(c.subAdd.set); (x.subs ||= []).push({ name: md(c.subAdd.name), text: c.subAdd.text }); }
  if (c.subMove) set(c.subMove.set).subs.find((s) => s.name === c.subMove.name).name = md(c.subMove.to);
  if (c.subRemove) { const x = set(c.subRemove.set); x.subs = x.subs.filter((s) => s.name !== c.subRemove.name); }
  if (c.subOrder) { const x = set(c.subOrder.set); x.subs = c.subOrder.order.map((n) => x.subs.find((s) => s.name === n)); }
}

const PREVIEW = {
  agent: "claude", path: `${HOME}/.claude/CLAUDE.md`, status: "update",
  part: "Relative links below are files in ~/.claude/ — read one when its subject comes up.\n\nBe brief. See [testing](magpie-rules/default/testing.md).",
  files: [{ path: `${HOME}/.claude/magpie-rules/default/testing.md`, status: "new", text: "Run go test." }],
  links: [{ file: "", from: "testing.md", to: "magpie-rules/default/testing.md" }],
};

function server(lang, lib, sent) {
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/instr-preview") {
      sent.push({ path: url.pathname, body: route.request().postDataJSON() });
      return route.fulfill({ json: PREVIEW });
    }
    if (url.pathname.startsWith("/api/library/")) {
      const body = route.request().postDataJSON();
      sent.push({ path: url.pathname, body });
      if (url.pathname === "/api/library/instructions/save") apply(lib, body);
      return route.fulfill({ json: { ...lib, result: { changed: [] } } });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const KEYS = [
  "Main rule", "Sub-rule", "New sub-rule", "Link sub-rule", "Link main rule", "Link main / sub-rule",
  "AGENTS.md (auto-adapts per agent)", "Lock sub-rule", "Unlock sub-rule", "{name} locked", "{name} unlocked",
  "This sub-rule is locked — unlock it from its tab menu to edit, rename or remove",
  "Unlock it first to rename or remove", "Drag to reorder sub-rules · right-click to lock or remove",
  "Sub-rules reordered", "This removes the sub-rule and its text from this set. A copy stays in magpie's backups.",
  "Remove sub-rule", "Name, e.g. testing",
  "What the agent reads when it follows a link here", "1 broken link", "{n} broken links",
  "A full path works on this computer only: link a sub-rule by its relative path", "No sub-rule at this path",
  "{name} added — link it from the main rule", "Renaming it, or moving it into a folder with /, rewrites the links to it",
  "Moved to {path} — the links to it follow", "Hide preview", "Preview",
  "What saving writes into {agent}'s file, and the sub-rules' files beside it",
  "New file", "Changed", "Same as now", "Taken out", "Yours, left as it is", "Nothing written",
  "This file has no folder beside it for files of its own: the sub-rules follow the main rule in it.",
];

const view = "#view-library";

async function fits(page, sel, what) {
  const r = await page.evaluate((s) => {
    const out = [];
    for (const e of document.querySelectorAll(s)) {
      const b = e.getBoundingClientRect();
      if (b.width && b.right > innerWidth + 0.5) out.push(`${e.className} ${Math.round(b.right)} > ${innerWidth}`);
    }
    return out;
  }, sel);
  assert.deepEqual(r, [], what + " runs past the window");
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a set's sub-rules", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const width of [1100, 420]) {
      for (const lang of ["en", "zh", "zh-TW", "ja", "de", "ko"]) {
        await t.test(`${width} ${lang}`, async () => {
          const ctx = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
          await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
          const page = await ctx.newPage();
          page.setDefaultTimeout(5000);
          page.setDefaultNavigationTimeout(60000);
          page.on("pageerror", (e) => errors.push(e.message));
          const sent = [];
          const lib = library();
          await page.route("**/*", server(lang, lib, sent));
          await page.goto("http://magpie.test/");
          await page.locator('button[data-view="library"]').click();
          await page.locator(`${view} .lib-set`).nth(1).waitFor();
          const missing = await page.evaluate(([keys, lang]) => lang === "en" ? [] : keys.filter((k) => !I18N[lang]?.[k]), [KEYS, lang]);
          assert.deepEqual(missing, [], `every string has its ${lang}`);
          const tr = (k, vars) => page.evaluate(([k, vars]) => t(k, vars), [k, vars]);
          const saved = (key) => sent.filter((x) => x.path === "/api/library/instructions/save" && x.body[key]).pop()?.body;
          const settle = () => page.waitForTimeout(250);

          // its broken link is said on the row
          const row = page.locator(`${view} .lib-set`).first();
          assert((await row.locator(".lib-tags").textContent()).includes(await tr("1 broken link")), "no broken link tag");
          await row.click();
          const tabs = page.locator(`${view} .lib-subtabs .lib-subtab`);
          await tabs.first().waitFor();
          assert.deepEqual((await tabs.allTextContents()).map((s) => s.trim()), [await tr("Main rule"), "testing", "+"]);
          assert.equal(await tabs.first().getAttribute("aria-selected"), "true");
          const main = page.locator(`${view} textarea[data-lib="set:default"]`);
          assert.equal(await main.inputValue(), "Be brief. See [testing](testing.md) and [old](gone.md).");
          // and the link named under the main rule
          assert.deepEqual((await page.locator(`${view} .lib-linkissues .lib-tag`).allTextContents()).map((s) => s.trim()), ["gone.md"]);
          await fits(page, `${view} .lib-detail, ${view} .lib-detail *`, "the set with sub-rules");

          // Link sub-rule puts one at the cursor
          // On macOS, bare End inside a textarea scrolls the enclosing .view
          // rather than moving the caret; Chromium animates that scroll across
          // frames, which trips puttingBack and dismisses the menu at 420px (#10962).
          const caretEnd = process.platform === "darwin" ? "Meta+ArrowDown" : "Control+End";
          await main.click();
          await main.press(caretEnd);
          await page.locator(`${view} .lib-sublink`).click();
          await page.locator(".proto-menu .pm-item").first().waitFor();
          assert.deepEqual((await page.locator(".proto-menu .pm-item .pm-name").allTextContents()).map((s) => s.trim()), ["testing"]);
          await page.locator(".proto-menu .pm-item").first().click();
          assert.equal(await main.inputValue(), "Be brief. See [testing](testing.md) and [old](gone.md).[testing](testing.md)");
          assert(await page.locator(`${view} .lib-savebar`).isVisible(), "no save bar for the main rule typed in");
          // its tab opens it, kept apart from the main rule's edit
          await tabs.nth(1).click();
          const sub = page.locator(`${view} textarea[data-lib="set:default:testing.md"]`);
          await sub.waitFor();
          assert.equal(await sub.inputValue(), "Run go test.");
          assert.equal(await page.locator(`${view} input.lib-subname`).inputValue(), "testing.md");
          await sub.fill("Run go test -race.");
          assert.equal(await tabs.nth(1).evaluate((b) => b.classList.contains("unsaved")), true);
          // the main rule's text typed in stayed
          await tabs.first().click();
          assert.equal(await main.inputValue(), "Be brief. See [testing](testing.md) and [old](gone.md).[testing](testing.md)");
          await page.locator(`${view} .lib-savebar button.primary`).click();
          await settle();
          const s = saved("subTexts");
          assert(s, "the sub-rule wasn't sent with Save");
          assert.deepEqual(s.subTexts, { default: { "testing.md": "Run go test -race." } });
          assert.equal(s.texts.default, "Be brief. See [testing](testing.md) and [old](gone.md).[testing](testing.md)");
          assert(await page.locator(`${view} .lib-savebar`).isHidden(), "the save bar stayed");

          // moved into a folder where its name is typed
          await tabs.nth(1).click();
          const nm = page.locator(`${view} input.lib-subname`);
          await nm.fill("guides/testing");
          await nm.press("Enter");
          await settle();
          assert.deepEqual(saved("subMove")?.subMove, { set: "default", name: "testing.md", to: "guides/testing" });
          assert.equal(await page.locator(`${view} input.lib-subname`).inputValue(), "guides/testing.md");
          // from there the main rule is a folder up
          const moved = page.locator(`${view} textarea[data-lib="set:default:guides/testing.md"]`);
          await moved.click();
          await moved.press(caretEnd);
          await page.locator(`${view} .lib-sublink`).click();
          await page.locator(".proto-menu .pm-item").first().click();
          assert.equal(await moved.inputValue(), `Run go test -race.[${await tr("Main rule")}](../AGENTS.md)`);
          await fits(page, `${view} .lib-detail, ${view} .lib-detail *`, "a sub-rule open");

          // removed with a second click
          await page.locator(`${view} .lib-subrm`).click();
          assert.equal((await page.locator(`${view} .lib-subrm`).textContent()).trim(), await tr("Remove {name} and its text", { name: "guides/testing" }));
          await page.locator(`${view} .lib-subrm`).click();
          await settle();
          assert.deepEqual(saved("subRemove")?.subRemove, { set: "default", name: "guides/testing.md" });
          // none left: no strip, a quiet + Sub-rule
          assert.equal(await page.locator(`${view} .lib-subtabs`).count(), 0);
          // Adding a sub-rule shows explicit "New sub-rule" label, Add/Cancel buttons,
          // and blur-saves non-empty input (噜噜噜~ on Discord).
          await page.locator(`${view} .lib-subadd`).click();
          assert.equal((await page.locator(`${view} .lib-subnew-lbl`).textContent()).trim(), await tr("New sub-rule"));
          assert.equal(await page.locator(`${view} .lib-subtab-main`).count(), 1);
          assert.equal(await page.locator(`${view} .lib-subsep`).count(), 1);
          const nw = page.locator(`${view} input.lib-subnew`);
          await nw.fill("style");
          // Click the mouse Add button to save.
          await page.locator(`${view} .lib-subnew-ok`).click();
          await settle();
          assert.deepEqual(saved("subAdd")?.subAdd, { set: "default", name: "style", text: "" });
          assert.equal((await page.locator(`${view} .lib-subtab.on`).textContent()).trim(), "style");
          assert.equal(await page.locator(`${view} textarea[data-lib="set:default:style.md"]`).count(), 1);

          // Click outside (blur) also saves a newly typed sub-rule name.
          await page.locator(`${view} .lib-subplus`).click();
          const nw2 = page.locator(`${view} input.lib-subnew`);
          await nw2.fill("android");
          await nw2.evaluate((el) => el.blur());
          await settle();
          assert.deepEqual(saved("subAdd")?.subAdd, { set: "default", name: "android", text: "" });

          // Sticky toolbar stays pinned with Link button above the textarea; on a sub-rule
          // it is explicitly labeled to link Main / Sub-rule.
          assert.equal(await page.locator(`${view} .lib-subbar`).evaluate((e) => getComputedStyle(e).position), "sticky");
          assert.equal((await page.locator(`${view} .lib-sublink`).textContent()).trim(), await tr("Link main / sub-rule"));

          // Keyboard Alt+ArrowLeft reorders android before style, then pointer drag moves it back.
          const androidTab = page.locator(`${view} .lib-subtab-child[data-sub="android.md"]`);
          const styleTab = page.locator(`${view} .lib-subtab-child[data-sub="style.md"]`);
          await androidTab.focus();
          await androidTab.press("Alt+ArrowLeft");
          await settle();
          assert.deepEqual(saved("subOrder")?.subOrder, { set: "default", order: ["android.md", "style.md"] });
          const aBox = await androidTab.boundingBox();
          const sBox = await styleTab.boundingBox();
          await page.mouse.move(aBox.x + aBox.width / 2, aBox.y + aBox.height / 2);
          await page.mouse.down();
          await page.mouse.move(sBox.x + sBox.width - 2, sBox.y + sBox.height / 2, { steps: 6 });
          await page.mouse.up();
          await settle();
          assert.deepEqual(saved("subOrder")?.subOrder, { set: "default", order: ["style.md", "android.md"] });

          // Right-click menu locks a sub-rule (making textarea readOnly & disabling remove/rename),
          // unlocks it, and removes with confirmation dialog.
          await androidTab.click({ button: "right" });
          await page.locator(".row-menu .rm-item").first().waitFor();
          await page.locator(".row-menu .rm-item").first().click();
          await settle();
          assert.deepEqual(saved("subLock")?.subLock, { set: "default", name: "android.md", locked: true });
          assert.equal(await page.locator(`${view} textarea[data-lib="set:default:android.md"]`).evaluate((e) => e.readOnly), true);
          assert.equal(await page.locator(`${view} input.lib-subname`).isDisabled(), true);
          assert.equal(await page.locator(`${view} .lib-subrm`).isDisabled(), true);
          assert.equal(await page.locator(`${view} .lib-sublink`).isDisabled(), true);
          // Unlock from the inline unlock button.
          await page.locator(`${view} .lib-subunlock`).click();
          await settle();
          assert.deepEqual(saved("subLock")?.subLock, { set: "default", name: "android.md", locked: false });
          assert.equal(await page.locator(`${view} textarea[data-lib="set:default:android.md"]`).evaluate((e) => e.readOnly), false);
          // Right-click -> Remove opens a confirmation dialog; Cancel keeps it, Remove deletes it.
          await androidTab.click({ button: "right" });
          await page.locator(".row-menu .rm-item").nth(2).click();
          const dlg = page.locator("dialog.action-confirm");
          await dlg.waitFor({ state: "visible" });
          await dlg.locator("button").first().click();
          await dlg.waitFor({ state: "detached" });
          assert.equal(await androidTab.count(), 1, "Cancel keeps the sub-rule");
          await androidTab.click({ button: "right" });
          await page.locator(".row-menu .rm-item").nth(2).click();
          await dlg.waitFor({ state: "visible" });
          await dlg.locator("button.danger-fill").click();
          await settle();
          assert.deepEqual(saved("subRemove")?.subRemove, { set: "default", name: "android.md" });

          // a set without sub-rules shows none of it
          await page.locator(`${view} .lib-set`).nth(1).click();
          await page.locator(`${view} textarea[data-lib="set:work"]`).waitFor();
          assert.equal(await page.locator(`${view} .lib-subtabs`).count(), 0);
          assert.equal(await page.locator(`${view} .lib-sublink`).count(), 0);
          assert.equal((await page.locator(`${view} .lib-subadd`).textContent()).trim(), "+ " + await tr("Sub-rule"));

          // an agent's Preview: its file and the sub-rules beside it
          await page.locator(`${view} .lib-list .row:not(.lib-set)`).filter({ hasText: "Claude Code" }).first().click();
          await page.locator(`${view} .lib-instrprev`).click();
          await page.locator(`${view} .lib-preview`).waitFor();
          const p = sent.find((x) => x.path === "/api/library/instr-preview");
          assert.equal(p?.body.agent, "claude");
          const files = page.locator(`${view} .lib-prevfile summary`);
          assert.deepEqual((await files.allTextContents()).map((s) => s.trim()), [
            "~/.claude/CLAUDE.md" + await tr("Changed"),
            "~/.claude/magpie-rules/default/testing.md" + await tr("New file"),
          ]);
          assert((await page.locator(`${view} .lib-prevfile`).first().locator("pre").textContent()).includes("magpie-rules/default/testing.md"));
          assert.equal((await page.locator(`${view} .lib-instrprev`).textContent()).trim(), await tr("Hide preview"));
          await fits(page, `${view} .lib-preview, ${view} .lib-preview *`, "the preview");
          await ctx.close();
        });
      }
    }
    assert.deepEqual(errors, []);
  });
}
