// Run with Node's test runner and Playwright on the module path; see README.md.
// A failover group of saved proxies (Antony Starr on Discord): Settings >
// Network's Add proxy has a Failover kind once two proxies are saved. Its
// proxies are added from the app's menu, put in order by dragging or
// Alt+arrows, and it goes through them in that order or the fastest first.
// The row says how it picks and which it goes through, a proxy it holds
// can't be deleted, and every picker of a saved proxy offers the group.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.resolve(__dirname, "../assets"));
function server(lang, posts) {
  let cur = {
    theme: "light", lang, tray: "panel", currency: "usd", textSize: 100,
    proxy: "", proxyNow: "", proxySource: "off", pluginProxy: "",
    trayUsageEvery: 3, version: "test", dir: "/test", lanURLs: [],
    visionModels: [], imageGenModels: [], workbuddyCheckins: [],
    proxies: [
      { id: "px1", name: "Office", url: "http://10.0.0.1:8080" },
      { id: "px2", name: "Home", url: "socks5://192.168.1.2:1080" },
      { id: "px3", name: "Lab", url: "http://lab:3128" },
    ],
    fx: { rate: 7.2, at: new Date().toISOString(), stale: false },
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web: true })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, fx: cur.fx });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") { const body = req.postDataJSON(); posts.push(body); cur = { ...cur, ...body, proxies: cur.proxies }; }
      return json(cur);
    }
    if (url.pathname === "/api/proxies/test") { posts.push({ test: req.postDataJSON().id }); return json({ ok: true, ms: 42, ip: "203.0.113.9", loc: "JP", at: 1 }); }
    if (url.pathname === "/api/proxies/save") {
      const b = req.postDataJSON();
      posts.push({ save: b });
      const id = b.id || "px4";
      const row = { id, name: b.name, url: "", members: b.members, mode: b.mode || undefined, using: b.members[0] };
      const proxies = cur.proxies.filter((p) => p.id !== id).map((p) => ({ ...p, uses: b.members.includes(p.id) ? [{ where: "group", group: id }] : undefined }));
      cur = { ...cur, proxies: [...proxies, row] };
      return route.fulfill({ json: cur, headers: { "X-Magpie-Proxy": id } });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/groups") return json({ groups: [], models: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    return route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const labels = {
  en: { add: "Add proxy", name: "Name", save: "Save", del: "Delete", edit: "Edit", saved: "Saved", failover: "Failover", lowest: "Lowest latency", inOrder: "In order", two: "Choose two proxies or more", now: "Now through Home" },
  zh: { add: "添加代理", name: "名称", save: "保存", del: "删除", edit: "编辑", saved: "已保存", failover: "故障转移", lowest: "延迟最低", inOrder: "按顺序", two: "至少选择两个代理", now: "正在使用 Home" },
  "zh-TW": { add: "新增代理", name: "名稱", save: "儲存", del: "刪除", edit: "編輯", saved: "已儲存", failover: "故障轉移", lowest: "延遲最低", inOrder: "按順序", two: "至少選擇兩個代理", now: "正在使用 Home" },
  ja: { add: "プロキシを追加", name: "名前", save: "保存", del: "削除", edit: "編集", saved: "保存しました", failover: "フェイルオーバー", lowest: "最低レイテンシ", inOrder: "順番", two: "プロキシを 2 つ以上選んでください", now: "現在 Home を使用中" },
  de: { add: "Proxy hinzufügen", name: "Name", save: "Speichern", del: "Löschen", edit: "Bearbeiten", saved: "Gespeichert", failover: "Failover", lowest: "Niedrigste Latenz", inOrder: "Der Reihe nach", two: "Mindestens zwei Proxys wählen", now: "Derzeit über Home" },
};

const langs = process.env.LANGS ? process.env.LANGS.split(",") : Object.keys(labels);
const widths = process.env.WIDTHS ? process.env.WIDTHS.split(",").map(Number) : [1100, 420];
for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of langs) {
    const l = labels[lang];
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: a failover group is made of saved proxies, put in order and chosen`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
        t.after(() => browser.close());
        const context = await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(4000);
        page.setDefaultNavigationTimeout(60000);
        const posts = [], errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/?view=settings&tab=network");
        const list = page.locator("#proxiesList");
        await list.getByText("Office", { exact: true }).waitFor();
        await page.evaluate(() => document.fonts.ready.then(() => {}));
        // the rest of Settings draws in as its asks come back, moving the
        // list down; a menu opened before then is left where it opened
        await page.waitForLoadState("networkidle");

        // Add proxy has the Failover kind beside Proxy and SSH
        await list.getByRole("button", { name: l.add, exact: true }).click();
        await list.locator(".proxy-kind").getByRole("button", { name: l.failover, exact: true }).click();
        const form = list.locator(".proxy-group");
        await form.waitFor();
        await form.getByLabel(l.name, { exact: true }).fill("Either");
        // fewer than two proxies is said, not sent
        await form.getByRole("button", { name: l.save, exact: true }).click();
        await form.getByText(l.two, { exact: true }).waitFor();
        assert.equal(posts.filter((p) => p.save).length, 0);
        assert.equal(await form.getByLabel(l.name, { exact: true }).inputValue(), "Either", "the name is kept as it redraws");

        // its proxies come from the app's menu, one not in it yet each time
        // a button is clicked once the page under it has stopped moving
        // (the page's late parts draw in under load)
        const steady = async (loc) => {
          await loc.scrollIntoViewIfNeeded();
          await page.waitForFunction((e) => new Promise((ok) => {
            const y = e.getBoundingClientRect().top;
            requestAnimationFrame(() => requestAnimationFrame(() => ok(e.getBoundingClientRect().top === y && y < innerHeight - 40)));
          }), await loc.elementHandle(), { polling: 50 });
        };
        const pick = async (name) => {
          await page.waitForLoadState("networkidle");
          await steady(form.locator(".proxy-group-add"));
          await form.locator(".proxy-group-add").click();
          const menu = page.locator(".proto-menu");
          await menu.waitFor();
          await menu.getByText(name, { exact: true }).click();
          await menu.waitFor({ state: "detached" });
        };
        await pick("Office");
        await pick("Home");
        const members = form.locator(".proxy-member");
        assert.deepEqual(await members.locator(".n").allTextContents(), ["Office", "Home"]);
        await form.locator(".proxy-group-add").click();
        const opts = await page.locator(".proto-menu .pm-item").allTextContents();
        assert(opts.length === 1 && opts[0].includes("Lab"), `the menu offers ${opts}`);
        await page.keyboard.press("Escape");
        await page.locator(".proto-menu").waitFor({ state: "detached" });

        // dragged by the row: Home goes first. The press is a raw mouse
        // event and goes to whatever is on top at that point: at 420px the
        // rows can sit under the header, which then takes it. So the rows
        // are brought into view, and hover finds row 1 on top first.
        await steady(members.nth(0));
        const box = async (i) => members.nth(i).boundingBox();
        await members.nth(1).hover({ position: { x: 40, y: (await box(1)).height / 2 } });
        const from = await box(1), to = await box(0);
        await page.mouse.down();
        for (let s = 1; s <= 8; s++) await page.mouse.move(from.x + 40, from.y + from.height / 2 - (from.y - to.y + 6) * s / 8);
        await page.mouse.up();
        await page.waitForFunction(() => document.querySelector("#proxiesList .proxy-member .n")?.textContent === "Home");
        // and Alt+arrows from the keyboard
        await members.nth(0).focus();
        await page.keyboard.press("Alt+ArrowDown");
        await page.waitForFunction(() => document.querySelector("#proxiesList .proxy-member .n")?.textContent === "Office");
        assert.equal(await page.evaluate(() => document.activeElement?.dataset.id), "px2", "the moved proxy keeps the focus");
        await page.keyboard.press("Alt+ArrowUp");
        await page.waitForFunction(() => document.querySelector("#proxiesList .proxy-member .n")?.textContent === "Home");

        // the fastest first
        await form.getByRole("button", { name: l.lowest, exact: true }).click();
        await form.getByRole("button", { name: l.save, exact: true }).click();
        const row = list.locator(".saved-proxy").filter({ hasText: "Either" });
        await row.waitFor();
        const save = posts.find((p) => p.save).save;
        assert.deepEqual([save.name, save.members, save.mode, save.url], ["Either", ["px2", "px1"], "latency", undefined]);
        assert.equal(posts.filter((p) => p.test).at(-1)?.test, "px4", "a saved group is tested at once");

        // its row: how it picks, its proxies, the one it goes through
        const sub = await row.locator(".sub").textContent();
        assert(sub.includes(l.lowest + ": Home → Office") && sub.includes(l.now), sub);
        // a proxy it holds is in use; one it doesn't isn't
        const office = list.locator(".saved-proxy").filter({ has: page.getByText("Office", { exact: true }) });
        assert.equal(await office.getByRole("button", { name: l.del, exact: true }).isDisabled(), true);
        const lab = list.locator(".saved-proxy").filter({ has: page.getByText("Lab", { exact: true }) });
        assert.equal(await lab.getByRole("button", { name: l.del, exact: true }).isDisabled(), false);

        // edited, it stays a group: no kind to switch, its order and mode as saved
        await row.getByRole("button", { name: l.edit, exact: true }).click();
        await form.waitFor();
        assert.equal(await form.locator(".proxy-kind").count(), 0);
        assert.deepEqual(await members.locator(".n").allTextContents(), ["Home", "Office"]);
        assert.equal(await form.getByRole("button", { name: l.lowest, exact: true }).getAttribute("aria-pressed"), "true");
        await form.getByRole("button", { name: l.inOrder, exact: true }).click();
        await members.nth(1).getByRole("button").click(); // Office out
        await pick("Lab");
        await form.getByRole("button", { name: l.save, exact: true }).click();
        await row.waitFor();
        const edit = posts.filter((p) => p.save).at(-1).save;
        assert.deepEqual([edit.id, edit.members, edit.mode], ["px4", ["px2", "px3"], ""]);

        const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        assert(over <= 0, `the page scrolls sideways by ${over}px`);

        // the global proxy's Saved mode offers the group
        const global = page.locator("#proxySegs");
        await global.getByRole("button", { name: l.saved, exact: true }).click();
        await global.locator("button.proxy-saved").click();
        await page.locator(".proto-menu").getByText("Either", { exact: true }).click();
        await page.waitForFunction(() => document.querySelector("#proxySegs button.proxy-saved")?.textContent === "Either");
        assert.deepEqual(errors, []);
      });
    }
  }
}
