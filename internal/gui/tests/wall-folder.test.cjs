// Run with Node's test runner and Playwright on the module path; see README.md.
// Settings → General's background image folder (chen on Discord: "one field
// for a path is too bare"). In both engines, with a folder faked in memory
// that answers as wallpaperdir.go does:
// - a path typed shows the folder's pictures with their names, and opening
//   the dialog again reads them again; Refresh shows what was added outside;
// - a click puts a picture behind the pages, the order is one of two;
// - a name is changed in its tile, Escape gives that up and leaves the
//   dialog open, and a name taken says so and keeps the field;
// - several are picked by their ticks, Shift takes the run, and are deleted
//   in one request after one question; what the Trash refuses is asked
//   about again; a right click has a picture's Rename and Delete;
// - pictures brought in go one after another, one that can't names itself;
// - the keyboard does all of it, and in every language, at a phone's width
//   too, nothing is wider than the dialog.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const shots = process.env.SHOTS;
const NAMES = ["1.jpg", "2.png", "10.webp", "alpine lake at dawn, a long name of its own.jpg", "forest.png", "海边.jpg"];
const picture = (name) => {
  const h = [...name].reduce((n, c) => (n * 31 + c.codePointAt(0)) % 360, 7);
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 20"><rect width="32" height="20" fill="hsl(${h} 45% 62%)"/><path d="M0 20 10 8l7 8 5-5 10 9z" fill="hsl(${h} 40% 34%)"/><circle cx="25" cy="5" r="2" fill="#fff"/></svg>`;
};

// disk: the pictures there now; st: the settings; log: every POST's body
function serve({ st, disk, log, trash = true, refuses = [] }) {
  const settings = () => ({ lang: "en", theme: "light", searchVendors: [], searchAPIs: [], ...st });
  const folder = () => ({ dir: st.wallpaperDir || "", files: st.wallpaperDir ? disk.map((name) => ({ name, size: 10, mod: 1 })) : [], now: st.wallpaper ? st.wallpaperFile || "" : "", order: st.wallpaperOrder || "", trash });
  const wear = (name) => Object.assign(st, { wallpaper: (st.wallpaper || 1700000000000) + 1, wallpaperFile: name, wallpaperOff: false });
  return async (r) => {
    const url = new URL(r.request().url());
    const json = (data) => r.fulfill({ json: data });
    const no = (error) => r.fulfill({ status: 400, json: { error } });
    if (url.pathname === "/boot.js") return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang: st.lang || "en", theme: st.theme || "light", web: st.web !== false, look: "" })};` });
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") return json(settings());
    if (url.pathname === "/api/appearance/css") return json({ css: "", key: "," + (st.wallpaper || "") });
    if (url.pathname === "/api/appearance/folder/thumb") return r.fulfill({ contentType: "image/svg+xml", body: picture(url.searchParams.get("name")) });
    if (url.pathname === "/api/appearance/folder") {
      if (r.request().method() !== "POST") { log.push("read"); return json(folder()); }
      const b = JSON.parse(r.request().postData());
      log.push(b.add ? { add: { name: b.add.name, bytes: Buffer.from(b.add.data, "base64").length } } : b);
      const out = {};
      if (b.open) {
        if (b.open === "/nowhere") return no("that folder isn't there");
        st.wallpaperDir = b.open;
        if (disk.length) wear(disk[0]);
      } else if (b.use) wear(b.use);
      else if (b.rename) {
        const to = b.to + b.rename.slice(b.rename.lastIndexOf("."));
        if (disk.includes(to)) return no(`there is a file called "${to}" already`);
        disk[disk.indexOf(b.rename)] = out.name = to;
        if (st.wallpaperFile === b.rename) st.wallpaperFile = to;
      } else if (b.remove) {
        const left = b.forever ? [] : b.remove.filter((n) => refuses.includes(n));
        for (const n of b.remove) if (!left.includes(n)) disk.splice(disk.indexOf(n), 1);
        if (left.length) Object.assign(out, { left, said: "the volume has no trash" });
        if (!disk.includes(st.wallpaperFile)) disk.length ? wear(disk[0]) : (st.wallpaper = 0);
      } else if ("order" in b) st.wallpaperOrder = b.order;
      else if (b.add) {
        if (b.add.name.endsWith(".txt")) return no("a background image is a PNG, JPEG, GIF or WebP picture of 16 MB at most");
        disk.push(out.name = b.add.name);
      }
      return json({ ...out, settings: settings(), folder: folder() });
    }
    if (url.pathname === "/api/appearance/wallpaper") return r.fulfill({ contentType: "image/svg+xml", body: picture(st.wallpaperFile || "") });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await r.fulfill({ body: await fs.readFile(file), contentType });
  };
}

async function open(browser, it, { width = 1000, touch = false } = {}) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, hasTouch: touch, isMobile: touch && browser.browserType().name() === "chromium" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(it));
  await page.goto("http://magpie.test/?view=settings");
  await page.locator("#wallpaperPick button.text").first().click();
  const dlg = page.locator("#modal .wall-folder");
  await dlg.waitFor();
  return { page, dlg, errors };
}
const start = (more = {}) => ({ st: { wallpaperDir: "/wallpapers", wallpaper: 1700000000000, wallpaperFile: "2.png" }, disk: [...NAMES], log: [], ...more });
const names = (dlg) => dlg.locator(".wf-tile").evaluateAll((ns) => ns.map((n) => n.dataset.name));
const now = (dlg) => dlg.locator(".wf-tile.now").evaluateAll((ns) => ns.map((n) => n.dataset.name));
const on = (dlg) => dlg.locator(".wf-tile.on").evaluateAll((ns) => ns.map((n) => n.dataset.name));
const tile = (dlg, name) => dlg.locator(`.wf-tile[data-name="${name}"]`);
const posts = (log) => log.filter((b) => b !== "read");
const ask = (page) => page.locator("dialog.action-confirm");
const until = async (what, get, want) => {
  const end = Date.now() + 8000;
  for (;;) {
    const got = await get();
    if (JSON.stringify(got) === JSON.stringify(want)) return;
    if (Date.now() > end) assert.deepEqual(got, want, what);
    await new Promise((f) => setTimeout(f, 30));
  }
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    return browser;
  };

  test(`${engine}: a folder's path shows its pictures, and it is read again each time`, async (t) => {
    const browser = await launch(t);
    const it = { st: {}, disk: [...NAMES], log: [] };
    const { page, dlg, errors } = await open(browser, it);
    assert.equal(await dlg.locator(".wf-tools").isVisible(), false, "no folder, no order or import");
    assert.equal(await dlg.locator("button", { hasText: "Choose folder" }).count(), 0, "a browser has no folder picker");
    const field = dlg.locator(".wf-path");
    await field.press("Enter");
    assert.equal(await dlg.locator(".editor-error").textContent(), "Enter a folder path");
    await field.fill("/nowhere");
    await field.press("Enter");
    await until("the refusal", () => dlg.locator(".editor-error").textContent(), "That folder isn't there");
    await field.fill("/wallpapers");
    await field.press("Enter");
    await until("its pictures", () => names(dlg), NAMES);
    assert.equal(await dlg.locator(".editor-error").textContent(), "");
    assert.equal(await dlg.locator(".wf-count").textContent(), "6 images");
    assert.deepEqual(await dlg.locator(".wf-name").allTextContents(), NAMES);
    assert.deepEqual(await now(dlg), ["1.jpg"]);
    assert.equal(await page.locator("#wallpaperRow .wall-dir").textContent(), "/wallpapers");
    // every thumbnail is a picture of its own
    await page.waitForFunction(() => [...document.querySelectorAll(".wf-pic img")].slice(0, 3).every((i) => i.classList.contains("in") && i.naturalWidth));
    // added in a file manager: Refresh shows it, and so does opening again
    it.disk.push("new.png");
    await dlg.locator("button", { hasText: "Refresh" }).click();
    await until("the new one", () => names(dlg), [...NAMES, "new.png"]);
    await dlg.locator("button", { hasText: "Done" }).click();
    await dlg.waitFor({ state: "detached" });
    it.disk.push("later.png");
    await page.locator("#wallpaperPick button", { hasText: "Manage images" }).click();
    await until("read again", () => names(dlg), [...NAMES, "new.png", "later.png"]);
    assert.deepEqual(posts(it.log), [{ open: "/nowhere" }, { open: "/wallpapers" }]);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a click uses a picture, and the order is random or by name`, async (t) => {
    const browser = await launch(t);
    const it = start();
    const { page, dlg, errors } = await open(browser, it);
    assert.deepEqual(await now(dlg), ["2.png"]);
    await tile(dlg, "forest.png").locator(".wf-pic").click();
    await until("the one in use", () => now(dlg), ["forest.png"]);
    await until("saved", async () => posts(it.log), [{ use: "forest.png" }]);
    const order = dlg.locator(".wf-order .segs button");
    assert.deepEqual(await order.allTextContents(), ["Random", "By name"]);
    assert.deepEqual(await order.evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-pressed"))), ["true", "false"]);
    await order.nth(1).click();
    await until("the order", async () => posts(it.log).at(-1), { order: "name" });
    assert.deepEqual(await order.evaluateAll((bs) => bs.map((b) => b.getAttribute("aria-pressed"))), ["false", "true"]);
    if (shots) { await page.mouse.move(2, 2); await page.screenshot({ path: `${shots}/wf-${engine}-light.png` }); }
    assert.deepEqual(errors, []);
  });

  test(`${engine}: a name is changed in its tile`, async (t) => {
    const browser = await launch(t);
    const it = start();
    const { page, dlg, errors } = await open(browser, it);
    // from the right-click menu
    await tile(dlg, "forest.png").locator(".wf-pic").click({ button: "right" });
    const items = page.locator(".row-menu .rm-item");
    assert.deepEqual(await items.locator(".rm-name").allTextContents(), ["Use as background", "Rename", "Delete"]);
    await items.filter({ hasText: "Rename" }).click();
    const field = dlg.locator(".wf-rename input");
    assert.equal(await field.inputValue(), "forest", "the ending is not the reader's to break");
    assert.equal(await dlg.locator(".wf-ext").textContent(), ".png");
    // Escape gives the rename up, not the dialog
    await field.fill("x");
    await page.keyboard.press("Escape");
    await field.waitFor({ state: "detached" });
    assert.equal(await dlg.count(), 1);
    assert.deepEqual(posts(it.log), []);
    // a name that is taken says so and leaves the field
    await page.keyboard.press("F2");
    await field.fill("2");
    await field.press("Enter");
    await until("taken", () => dlg.locator(".editor-error").textContent(), 'There is a file called "2.png" already');
    assert.equal(await field.isVisible(), true);
    if (shots) await page.screenshot({ path: `${shots}/wf-${engine}-rename.png` });
    await field.fill("Black Forest");
    await field.press("Enter");
    await until("the new name", async () => (await names(dlg))[4], "Black Forest.png");
    assert.equal(await dlg.locator(".editor-error").textContent(), "");
    assert.equal(await page.evaluate(() => document.activeElement.closest(".wf-tile")?.dataset.name), "Black Forest.png");
    // left with the same name, nothing is asked
    await page.keyboard.press("F2");
    await field.press("Enter");
    await field.waitFor({ state: "detached" });
    assert.deepEqual(posts(it.log), [{ rename: "forest.png", to: "2" }, { rename: "forest.png", to: "Black Forest" }]);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: several are picked and deleted at once`, async (t) => {
    const browser = await launch(t);
    const it = start();
    const { page, dlg, errors } = await open(browser, it);
    const bar = dlg.locator(".bar");
    assert.equal(await bar.locator("button", { hasText: "Delete" }).isVisible(), false);
    await tile(dlg, "1.jpg").locator(".wf-pic").hover();
    await tile(dlg, "1.jpg").locator(".wf-tick").click();
    assert.deepEqual(await on(dlg), ["1.jpg"]);
    assert.equal(await bar.locator("button", { hasText: "Rename" }).isVisible(), true);
    // while some are picked a click picks, and Shift takes the run
    await tile(dlg, "forest.png").locator(".wf-pic").click();
    await tile(dlg, "10.webp").locator(".wf-pic").click({ modifiers: ["Shift"] });
    assert.deepEqual(await on(dlg), ["1.jpg", "10.webp", NAMES[3], "forest.png"]);
    assert.equal(await dlg.locator(".wf-count").textContent(), "4 selected");
    assert.equal(await bar.locator("button", { hasText: "Rename" }).isVisible(), false);
    if (shots) await page.screenshot({ path: `${shots}/wf-${engine}-picked.png` });
    await tile(dlg, NAMES[3]).locator(".wf-pic").click();
    // the menu of a picked one is for all of them
    await tile(dlg, "10.webp").locator(".wf-pic").click({ button: "right" });
    const menu = page.locator(".row-menu");
    assert.deepEqual(await menu.locator(".rm-name").allTextContents(), ["Delete 3 images"]);
    await page.keyboard.press("Escape");
    await menu.waitFor({ state: "detached" });
    assert.equal((await on(dlg)).length, 3, "Escape closed the menu alone");
    assert.equal(await page.evaluate(() => document.activeElement.closest(".wf-tile")?.dataset.name), "10.webp", "the picture has the focus back");
    await bar.locator("button", { hasText: "Delete" }).click();
    assert.equal(await ask(page).locator("b, h2, h3").first().textContent(), "Delete 3 images?");
    assert.match(await ask(page).textContent(), /go to the Trash/);
    await ask(page).waitFor();
    await page.keyboard.press("Escape");
    await ask(page).waitFor({ state: "detached" });
    assert.deepEqual(posts(it.log), []);
    await bar.locator("button", { hasText: "Delete" }).click();
    await ask(page).locator("button", { hasText: "Delete" }).click();
    await until("what is left", () => names(dlg), ["2.png", NAMES[3], "海边.jpg"]);
    assert.deepEqual(posts(it.log), [{ remove: ["1.jpg", "forest.png", "10.webp"], forever: false }]);
    assert.equal(await bar.locator("button", { hasText: "Delete" }).isVisible(), false);
    // Escape lets go of what is picked, then closes the dialog
    await tile(dlg, "2.png").locator(".wf-pic").click({ modifiers: ["ControlOrMeta"] });
    assert.deepEqual(await on(dlg), ["2.png"]);
    await page.keyboard.press("Escape");
    assert.deepEqual(await on(dlg), []);
    await page.keyboard.press("Escape");
    await dlg.waitFor({ state: "detached" });
    assert.deepEqual(errors, []);
  });

  test(`${engine}: where there is no Trash the question says it is for good`, async (t) => {
    const browser = await launch(t);
    const it = start({ trash: false });
    const { page, dlg } = await open(browser, it);
    await tile(dlg, "1.jpg").locator(".wf-pic").focus();
    await page.keyboard.press("Delete");
    assert.match(await ask(page).textContent(), /Delete "1\.jpg"\?.*can't be undone/s);
    if (shots) await page.screenshot({ path: `${shots}/wf-${engine}-ask.png` });
    await ask(page).locator("button", { hasText: "Delete" }).click();
    await until("gone", () => names(dlg), NAMES.slice(1));
    // a Trash that is there and refuses: asked again
    const two = start({ refuses: ["2.png"] });
    const b = await open(browser, two);
    await tile(b.dlg, "2.png").locator(".wf-pic").focus();
    await b.page.keyboard.press("Delete");
    await ask(b.page).locator("button", { hasText: "Delete" }).click();
    const again = b.page.locator("dialog.action-confirm", { hasText: "The Trash didn't take them" });
    await again.waitFor();
    assert.match(await again.textContent(), /the volume has no trash/);
    await again.locator("button", { hasText: "Delete for good" }).click();
    await until("gone", () => names(b.dlg), NAMES.filter((n) => n !== "2.png"));
    assert.deepEqual(posts(two.log), [{ remove: ["2.png"], forever: false }, { remove: ["2.png"], forever: true }]);
    assert.deepEqual([...b.errors], []);
  });

  test(`${engine}: pictures are brought in one after another`, async (t) => {
    const browser = await launch(t);
    const it = start({ disk: [] });
    Object.assign(it.st, { wallpaper: 0 });
    const { page, dlg, errors } = await open(browser, it);
    assert.equal(await dlg.locator(".wf-none").textContent(), "No images in this folder yet");
    if (shots) await page.screenshot({ path: `${shots}/wf-${engine}-empty.png` });
    await dlg.locator("input[type=file]").setInputFiles([
      { name: "a.png", mimeType: "image/png", buffer: Buffer.alloc(70000, 1) },
      { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("no") },
      { name: "b.png", mimeType: "image/png", buffer: Buffer.alloc(5, 1) },
    ]);
    await until("brought in", () => names(dlg), ["a.png", "b.png"]);
    await until("the one that can't", () => dlg.locator(".editor-error").textContent(), "notes.txt: Only PNG, JPEG, GIF and WebP images of 16 MB at most");
    assert.deepEqual(posts(it.log), [{ add: { name: "a.png", bytes: 70000 } }, { add: { name: "notes.txt", bytes: 2 } }, { add: { name: "b.png", bytes: 5 } }]);
    assert.equal(await dlg.locator(".wf-none").isVisible(), false);
    assert.deepEqual(errors, []);
  });

  test(`${engine}: the keyboard goes through the pictures`, async (t) => {
    const browser = await launch(t);
    const it = start({ disk: Array.from({ length: 40 }, (_, i) => `${i + 1}.jpg`) });
    it.st.wallpaperFile = "1.jpg";
    const { page, dlg, errors } = await open(browser, it);
    const at = () => page.evaluate(() => document.activeElement.closest(".wf-tile")?.dataset.name);
    assert.equal(await dlg.locator('.wf-pic[tabindex="0"]').count(), 1, "one stop for Tab");
    await tile(dlg, "1.jpg").locator(".wf-pic").focus();
    await page.keyboard.press("ArrowRight");
    assert.equal(await at(), "2.jpg");
    const row = await dlg.locator(".wf-tile").evaluateAll((ns) => ns.filter((n) => n.offsetTop === ns[0].offsetTop).length);
    await page.keyboard.press("ArrowDown");
    assert.equal(await at(), `${2 + row}.jpg`);
    await page.keyboard.press(" ");
    assert.deepEqual(await on(dlg), [`${2 + row}.jpg`]);
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Shift+ ");
    assert.deepEqual(await on(dlg), [`${2 + row}.jpg`, `${3 + row}.jpg`]);
    await page.keyboard.press("ControlOrMeta+a");
    assert.equal((await on(dlg)).length, 40);
    await page.keyboard.press("Escape");
    // far down, in view, and still there after a change
    for (let i = 0; i < 40; i++) await page.keyboard.press("ArrowDown");
    const last = await at();
    const seen = () => page.evaluate(() => { const r = document.activeElement.getBoundingClientRect(), b = document.querySelector("#modal .ebody").getBoundingClientRect(); return r.top >= b.top - 4 && r.bottom <= b.bottom + 4; });
    assert.equal(await seen(), true, "the arrows bring it into view");
    await page.keyboard.press("Enter");
    await until("used", () => now(dlg), [last]);
    assert.equal(await at(), last, "the focus stays through a redraw");
    assert.equal(await seen(), true, "and the place scrolled to");
    assert.deepEqual(errors, []);
  });

  // chen on Discord: "内容往下滚动的时候 虚线以上的标题栏目别跟着往上被覆盖了"
  test(`${engine}: the folder and the tools stay while the pictures scroll`, async (t) => {
    const browser = await launch(t);
    for (const [width, touch, web] of [[1000, false, true], [1000, false, false], [375, true, true]]) {
      const it = start({ disk: Array.from({ length: 45 }, (_, i) => `picture ${i + 1}.jpg`) }), where = `${width} ${web ? "browser" : "window"}`;
      it.st.wallpaperFile = "picture 1.jpg";
      it.st.web = web;
      const { page, dlg, errors } = await open(browser, it, { width, touch });
      await until("pictures", () => dlg.locator(".wf-tile").count(), 45);
      const at = () => dlg.evaluate((d) => [".ehead", ".wf-where", ".wf-tools", ".bar"].map((s) => Math.round(d.querySelector(s).getBoundingClientRect().top)));
      const first = () => tile(dlg, "picture 1.jpg").evaluate((n) => Math.round(n.getBoundingClientRect().top));
      // once the dialog has opened out
      for (let same = 0, last = ""; same < 6;) {
        const now = JSON.stringify(await at());
        same = now === last ? same + 1 : 0;
        last = now;
        await page.waitForTimeout(50);
      }
      const was = await at(), top = await first();
      const g = await dlg.locator(".ebody").boundingBox();
      if (touch && engine === "webkit") await dlg.locator(".ebody").evaluate((b) => b.scrollBy(0, 400)); // no wheel or drag on its phones
      else {
        await page.mouse.move(g.x + g.width / 2, g.y + g.height / 2);
        await page.mouse.wheel(0, 400);
      }
      await until(`${where}: the pictures scroll`, async () => (await first()) < top - 200, true);
      assert.deepEqual(await at(), was, `${where}: the title, the folder, the tools and the bar stay`);
      // and nothing of a picture shows over them
      const over = await dlg.evaluate((d) => { const b = d.querySelector(".wf-tools").getBoundingClientRect(); return !!document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2).closest(".wf-tile"); });
      assert.equal(over, false, where);
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });

  test(`${engine}: it fits a phone and every language`, async (t) => {
    const browser = await launch(t);
    for (const [lang, width, theme] of [["en", 375, "light"], ["zh", 375, "dark"], ["zh-TW", 1000, "dark"], ["ja", 375, "light"], ["de", 375, "light"], ["de", 1000, "dark"], ["ko", 375, "light"]]) {
      const it = start();
      Object.assign(it.st, { lang, theme });
      const { page, dlg, errors } = await open(browser, it, { width, touch: width < 500 });
      if (width < 500) {
        // nothing hovers there: the ticks are out already
        await until("ticks", () => tile(dlg, "1.jpg").locator(".wf-tick").evaluate((n) => getComputedStyle(n).opacity), "1");
        await tile(dlg, "1.jpg").locator(".wf-tick").tap();
      } else await tile(dlg, "1.jpg").locator(".wf-pic").click({ modifiers: ["ControlOrMeta"] });
      await until("picked", () => on(dlg), ["1.jpg"]);
      const wide = await dlg.evaluate((d) => {
        const r = d.getBoundingClientRect();
        return [...d.querySelectorAll("*")].filter((n) => n.getClientRects().length && !n.closest(".wf-name, svg, option")).filter((n) => { const b = n.getBoundingClientRect(); return b.width && (b.left < r.left - 1 || b.right > r.right + 1); }).map((n) => n.className || n.tagName);
      });
      assert.deepEqual(wide, [], `${lang} ${width}`);
      // the path, the tools and the pictures fill the dialog's width, and
      // the pictures start right under the tools' line, at their left edge
      const lay = await dlg.evaluate((d) => {
        const inner = (b) => { const c = getComputedStyle(b); return b.clientWidth - parseFloat(c.paddingLeft) - parseFloat(c.paddingRight); };
        const shown = (b) => [...b.children].filter((n) => n.getClientRects().length), box = (n) => n.getBoundingClientRect();
        const top = d.querySelector(".wf-top"), body = d.querySelector(".ebody"), rows = shown(top).map(box);
        return {
          slack: [top, body].flatMap((b) => shown(b).map((n) => Math.round(inner(b) - box(n).width))).filter(Boolean),
          gaps: rows.slice(1).map((x, i) => Math.round(x.top - rows[i].bottom)),
          under: Math.round(box(body).top - box(top).bottom),
          left: Math.round(box(shown(body)[0]).left - rows[0].left), right: Math.round(box(shown(body)[0]).right - rows[0].right),
        };
      });
      assert.deepEqual(lay, { slack: [], gaps: [width < 500 ? 6 : 12], under: 0, left: 0, right: 0 }, `${lang} ${width}`); // a phone's fields sit closer
      // the bar is one line, on a phone too
      const lines = await dlg.locator(".bar").evaluate((b) => new Set([...b.children].filter((n) => n.matches("button") && n.getClientRects().length).map((n) => Math.round(n.getBoundingClientRect().top))).size);
      assert.equal(lines, 1, `${lang} ${width}: the bar's lines`);
      const cut = await dlg.evaluate((d) => [...d.querySelectorAll("button")].filter((b) => b.getClientRects().length && b.scrollWidth > b.clientWidth + 1).map((b) => b.textContent));
      assert.deepEqual(cut, [], `${lang} ${width}`);
      if (lang !== "en") for (const s of ["Next image", "By name", "Import images", "Select all", "Background image folder"]) assert.equal((await dlg.textContent()).includes(s), false, `${lang}: ${s}`);
      if (shots) await page.screenshot({ path: `${shots}/wf-${engine}-${lang}-${width}.png` });
      assert.deepEqual(errors, []);
      await page.context().close();
    }
  });
}
