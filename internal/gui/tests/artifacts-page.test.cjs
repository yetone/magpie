// Run with Node's test runner and Playwright on the module path; see README.md.
// Work › Artifacts: the pages agents made with Magpie Artifacts, newest
// first. Its sidebar button sits after Library and goes with it when the
// Library is off; in the header's row Library's head leads to it, and
// Settings' search finds it. A row says who made it (an agent, or the page
// saving itself), when, and how many versions it
// has, and a click opens it at the gateway's address (in a browser on
// another computer, at the page's own, which hands /a/ to the gateway:
// Crazybiaobiao on X); its menu copies the
// link, opens an earlier version, shares it on usemagpie.ai or on the
// local network and stops either, and deletes it after asking. With none
// there it says what one is, offers asks to copy, and which agents can
// make one. In every language, both engines, a window and a narrow
// browser, with no sideways scroll. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const A = "a".repeat(26), B = "b".repeat(26);
const atGateway = (id, n) => `http://127.0.0.1:3425/a/${id}${n ? "@" + n : ""}/`;
const at = atGateway;
const now = Date.now();
const artifacts = [
  { id: A, title: "Quarterly report", created: new Date(now - 3 * 864e5).toISOString(), updated: new Date(now - 2 * 36e5).toISOString(), url: at(A),
    versions: [
      { n: 2, at: new Date(now - 2 * 36e5).toISOString(), label: "fixed totals", agent: "page", files: 2, size: 900, url: at(A, 2) },
      { n: 1, at: new Date(now - 3 * 864e5).toISOString(), agent: "codex", agentName: "Codex", files: 1, size: 400, url: at(A, 1) },
    ] },
  { id: B, title: "Launch plan", created: new Date(now - 5 * 864e5).toISOString(), updated: new Date(now - 5 * 864e5).toISOString(), url: at(B),
    versions: [{ n: 1, at: new Date(now - 5 * 864e5).toISOString(), agent: "claude", agentName: "Claude Code", files: 0, size: 300, url: at(B, 1) }] },
];

const words = {
  en: { back: "Back to Library", nav: "Artifacts", install: "Install as app", page: "Saved from the page", versions: "2 versions", empty: "No artifacts yet", copy: "Copy link", earlier: "Earlier versions", del: "Delete", v1: "Version 1",
    share: "Share…", shareGo: "Share", shared: "Shared", copyShared: "Copy shared link", openShared: "Open shared page", manageAccess: "Manage access…", stop: "Stop sharing", ask: "Make a one-page report of this week's git commits, with a chart", can: "Agents that can make one: ", turnOn: "Turn it on in the Library", manage: "Manage", many: "25 agents can make one" },
  zh: { back: "返回资源库", nav: "Artifacts", install: "安装为应用", page: "由页面保存", versions: "2 个版本", empty: "还没有 Artifact", copy: "复制链接", earlier: "之前的版本", del: "删除", v1: "版本 1",
    share: "分享…", shareGo: "分享", shared: "已分享", copyShared: "复制分享链接", openShared: "打开分享页", manageAccess: "管理访问权限…", stop: "停止分享", ask: "把这周的 git 提交做成一页带图表的周报", can: "可以做 Artifact 的 Agent：", turnOn: "在资源库中开启", manage: "管理", many: "25 个 Agent 可以做 Artifact" },
  "zh-TW": { back: "返回資源庫", nav: "Artifacts", install: "安裝為應用程式", page: "由頁面儲存", versions: "2 個版本", empty: "還沒有 Artifact", copy: "複製連結", earlier: "之前的版本", del: "刪除", v1: "版本 1",
    share: "分享…", shareGo: "分享", shared: "已分享", copyShared: "複製分享連結", openShared: "開啟分享頁", manageAccess: "管理存取權限…", stop: "停止分享", ask: "把這週的 git 提交做成一頁帶圖表的週報", can: "可以做 Artifact 的 Agent：", turnOn: "在資源庫中開啟", manage: "管理", many: "25 個 Agent 可以做 Artifact" },
  ja: { back: "ライブラリに戻る", nav: "Artifacts", install: "アプリとしてインストール", page: "ページから保存", versions: "2 個のバージョン", empty: "Artifact はまだありません", copy: "リンクをコピー", earlier: "以前のバージョン", del: "削除", v1: "バージョン 1",
    share: "共有…", shareGo: "共有", shared: "共有中", copyShared: "共有リンクをコピー", openShared: "共有ページを開く", manageAccess: "アクセス管理…", stop: "共有を停止", ask: "今週の git コミットをグラフ付きの 1 ページのレポートにして", can: "Artifact を作れるエージェント：", turnOn: "ライブラリでオンにする", manage: "管理", many: "25 個のエージェントが Artifact を作れます" },
  de: { back: "Zurück zu Bibliothek", nav: "Artifacts", install: "Als App installieren", page: "Von der Seite gespeichert", versions: "2 Versionen", empty: "Noch keine Artifacts", copy: "Link kopieren", earlier: "Frühere Versionen", del: "Löschen", v1: "Version 1",
    share: "Teilen …", shareGo: "Teilen", shared: "Geteilt", copyShared: "Geteilten Link kopieren", openShared: "Geteilte Seite öffnen", manageAccess: "Zugriff verwalten…", stop: "Nicht mehr teilen", ask: "Mach aus den Git-Commits dieser Woche einen einseitigen Bericht mit Diagramm", can: "Agents, die eines erstellen können: ", turnOn: "In der Bibliothek einschalten", manage: "Verwalten", many: "25 Agents können eines erstellen" },
};
const LINK = "https://magpieusercontent.com/a/abcdefghijklmnop";
// the same page's links on the local network: one for each network this
// computer is on
const LAN = ["http://192.168.1.5:3428/tokentokentokentokentokentoken/", "http://10.0.0.7:3428/tokentokentokentokentokentoken/"];
const lanWords = {
  en: { on: "Shared on local network", site: "Over the internet", lan: "Over the local network", both: ["Stop internet sharing", "Stop local network sharing"], asks: ["on the internet?", "on the local network?"], cant: "in a container", none: "isn't on a local network", fire: "firewall", was: "took the port", down: "gateway", away: "on another network now", here: "Share on this network" },
  zh: { on: "已分享到局域网", site: "互联网", lan: "局域网", both: ["停止互联网分享", "停止局域网分享"], asks: ["停止在互联网分享", "停止在局域网分享"], cant: "容器", none: "没有连接局域网", fire: "防火墙", was: "端口被其他程序占用", down: "网关", away: "换了网络", here: "分享到这个网络" },
  "zh-TW": { on: "已分享到區域網", site: "網際網路", lan: "區域網", both: ["停止網際網路分享", "停止區域網分享"], asks: ["停止在網際網路分享", "停止在區域網分享"], cant: "容器", none: "沒有連接區域網", fire: "防火牆", was: "連接埠被其他程式佔用", down: "閘道", away: "換了網路", here: "分享到這個網路" },
  ja: { on: "ローカルネットワークで共有中", site: "インターネット", lan: "ローカルネットワーク", both: ["インターネットでの共有を停止", "ローカルネットワークでの共有を停止"], asks: ["インターネットでの共有", "ローカルネットワークでの共有"], cant: "コンテナ", none: "接続していません", fire: "ファイアウォール", was: "ポート", down: "ゲートウェイ", away: "別のネットワークに接続", here: "このネットワークで共有" },
  de: { on: "Im lokalen Netzwerk geteilt", site: "Im Internet", lan: "Im lokalen Netzwerk", both: ["Nicht mehr im Internet teilen", "Nicht mehr im lokalen Netzwerk teilen"], asks: ["im Internet teilen?", "im lokalen Netzwerk teilen?"], cant: "Container", none: "in keinem lokalen Netzwerk", fire: "Firewall", was: "Port", down: "Gateway", away: "in einem anderen Netzwerk", here: "In diesem Netzwerk teilen" },
};
// what a title is in front of the link it is sent with; none is no words
const long = "长".repeat(199) + "…"; // as long as the store keeps one
const TITLES = [[" Quarterly\n report,\r\n\tsecond\u2028draft ", "Quarterly report, second draft "], [long, long + " "], ["", ""], [" \n ", ""], ["Untitled", ""]];

function serve(lang, web, got, list, off, artifactWebBase) {
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang, theme: "light", web, featuresOff: off, artifactWebBase })};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [{ id: "codex", name: "Codex", fields: [] }, { id: "claude", name: "Claude Code", fields: [] }], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/artifacts") return json(list.agents ? { artifacts: list.items, agents: list.agents } : { artifacts: list.items });
    // an empty library, so Library's head is drawn
    if (url.pathname === "/api/library") return json({ dir: "/Users/me/.magpie/library", backups: "/Users/me/.magpie/backups", home: "/Users/me", agents: [], instructions: { agents: [], sets: [] }, servers: [], foundServers: [], projects: [], foundSkills: [], skills: [], problems: [], hooks: [] });
    if (url.pathname === "/api/artifacts/delete") { const { id } = req.postDataJSON(); got.deleted.push(id); list.items = list.items.filter((a) => a.id !== id); return json({ deleted: true }); }
    if (url.pathname === "/api/artifacts/share") { const { id } = req.postDataJSON(); got.shared.push(id); return json({ url: LINK, version: 2 }); }
    if (url.pathname === "/api/artifacts/lan") {
      const b = req.postDataJSON();
      if ("on" in b) { got.lanOps.push(b); got.lan = { on: b.on, urls: b.on ? got.lanURLs : null, asks: true }; }
      return json(got.lan);
    }
    if (url.pathname === "/api/artifacts/import") return json({ artifact: { ...artifacts[0], id: "imported", title: "Copy" }, codeStayed: req.postDataJSON().url.endsWith("code") });
    if (url.pathname === "/api/artifacts/owner-link") { got.owned.push(req.postDataJSON().id); return json({ url: LINK + "#owner=c0de" }); }
    if (url.pathname === "/api/artifacts/unshare") { got.unshared.push(req.postDataJSON().id); return json({ unshared: true }); }
    if (url.pathname === "/api/artifacts/share-access") {
      const b = req.postDataJSON();
      got.accessOps.push(b);
      if (b.action === "set") {
        if (b.access) got.accessState.access = b.access;
        if (b.defaultRole) got.accessState.defaultRole = b.defaultRole;
        if (b.inviteEmail) got.accessState.acl.push({ subject: "email:" + b.inviteEmail, label: b.inviteEmail, role: b.inviteRole || "interact" });
        if (b.remove) got.accessState.acl = got.accessState.acl.filter((x) => x.subject !== b.remove);
      } else if (b.action === "invite_link") {
        const lk = { id: "lnk1", role: b.inviteRole || "interact", uses: 0, maxUses: b.maxUses || 1, url: LINK + "#invite=tok1" };
        got.accessState.links.push(lk);
        return json(lk);
      } else if (b.action === "revoke_link") {
        got.accessState.links = got.accessState.links.filter((x) => x.id !== b.linkId);
      } else if (b.action === "decide") {
        got.accessState.requests = got.accessState.requests.map((x) => x.id === b.requestId ? { ...x, status: b.decision === "approve" ? "approved" : "denied" } : x);
      }
      return json(got.accessState);
    }
    if (url.pathname === "/api/open") { got.opened.push(req.postDataJSON().url); return json({}); }
    if (url.pathname === "/api/copy") { got.copied.push(req.postDataJSON().text); return json({}); }
    if (url.pathname === "/api/providers") return json({ providers: [], gateway: { running: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    const body = await fs.readFile(file).catch(() => null);
    await (body ? route.fulfill({ body, contentType }) : route.fulfill({ status: 404, body: "" }));
  };
}

// until waits for what the page sent to arrive here, not for a duration
async function until(fn) {
  for (let i = 0; i < 250 && !(await fn()); i++) await new Promise((r) => setTimeout(r, 20));
}

async function openPage(browser, { lang, web, width, items, off = [], agents, host = "magpie.test", artifactWebBase }) {
  const context = await browser.newContext({ viewport: { width, height: 700 }, reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error" || /scroll not asked for/.test(m.text())) errors.push(m.text()); });
  const got = {
    opened: [], copied: [], deleted: [], shared: [], unshared: [], owned: [], accessOps: [], lanOps: [], lanURLs: LAN, lan: { on: false, asks: true },
    accessState: {
      access: "anyone", defaultRole: "interact",
      acl: [{ subject: "email:ada@example.com", label: "ada@example.com", role: "comment" }],
      links: [],
      requests: [{ id: "req1", visitor: "v1", name: "Bob", note: "Please let me in", status: "pending" }],
    },
  };
  const list = { items: structuredClone(items), agents };
  // in a browser an artifact opens in a new tab, not through /api/open
  await page.exposeFunction("__opened", (u) => { got.opened.push(u); });
  await page.addInitScript(() => { window.open = (u) => { window.__opened(String(u)); return null; }; });
  await page.route("**/*", serve(lang, web, got, list, off, artifactWebBase));
  await page.goto(`http://${host}/?view=artifacts`);
  return { context, page, errors, got };
}


for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: a shared link is copied with the title in front, this computer's own without`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [title, front] of TITLES) {
      const said = JSON.stringify(title.slice(0, 30));
      const { context, page, errors, got } = await openPage(browser, { lang: "en", web: false, width: 1000, items: [{ ...artifacts[0], title }] });
      const pick = async (name) => {
        await page.locator("#view-artifacts .art-more").click();
        await page.locator(".row-menu .rm-item", { hasText: name }).click();
      };
      const copied = async (n) => { await until(() => got.copied.length >= n); return got.copied; };
      await pick(words.en.copy);
      assert.deepEqual(await copied(1), [at(A)], `${said}: Copy link`);
      await pick(words.en.share);
      const sheet = page.locator("dialog.art-share-dlg");
      await sheet.locator(".art-shrow").nth(0).locator(".art-qbtn").click();
      assert.deepEqual((await copied(2)).slice(1), [front + LINK], `${said}: Share…`);
      await sheet.locator(".art-shrow").nth(1).locator(".art-qbtn").click();
      assert.deepEqual((await copied(3)).slice(2), [front + LAN[0]], `${said}: on the local network`);
      await sheet.locator(".art-dacts button").click();
      got.copied.splice(2);
      await pick(words.en.copyShared);
      assert.deepEqual((await copied(3)).slice(2), [front + LINK], `${said}: Copy shared link`);
      await pick(words.en.manageAccess);
      await page.locator("dialog.art-access-dlg .art-qbtn", { hasText: "Create invite link" }).click();
      assert.deepEqual((await copied(4)).slice(3), [front + LINK + "#invite=tok1"], `${said}: Create invite link`);
      assert.deepEqual(errors, [], said);
      await context.close();
    }
  });

  // the page's reset takes every margin away, and with it the browser's own
  // centring of a modal dialog
  test(`${engine}: Artifacts' dialogs open in the middle of the window`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [web, width] of [[false, 980], [true, 420]]) {
      const { context, page, errors } = await openPage(browser, { lang: "en", web, width, items: artifacts });
      const middle = async (what, open) => {
        await open();
        const dlg = page.locator("dialog.art-dialog[open]");
        await dlg.waitFor();
        const off = await dlg.evaluate((d) => {
          const r = d.getBoundingClientRect();
          return [r.left + r.right - innerWidth, r.top + r.bottom - innerHeight].map((n) => Math.round(Math.abs(n) / 2));
        });
        assert.ok(off[0] <= 1 && off[1] <= 1, `${what} at ${width}px is ${off} px off the middle`);
        await page.keyboard.press("Escape");
        await dlg.waitFor({ state: "detached" });
      };
      const pick = (name) => async () => {
        await page.locator("#view-artifacts .art-more").first().click();
        await page.locator(".row-menu .rm-item", { hasText: name }).click();
      };
      await middle("Rename", pick("Rename artifact"));
      await middle("Storage & data", pick("Storage & data"));
      await middle("Import", () => page.locator("#view-artifacts button", { hasText: "Import shared URL" }).click());
      assert.deepEqual(errors, [], `${width}px`);
      await context.close();
    }
  });

  test(`${engine}: an import says when the page's server code stayed with its author`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const [lang, w] of Object.entries({
      en: ["Import shared URL", "Imported artifact Copy", ". Its server code stays with its author."],
      zh: ["导入分享链接", "已导入 Artifact：Copy", "。它的服务端代码留在作者那里，没有一起导入。"],
    })) {
      const { context, page, errors } = await openPage(browser, { lang, web: false, width: 980, items: artifacts });
      for (const [url, said] of [["https://share.example.com/a/page", w[1]], ["https://share.example.com/a/code", w[1] + w[2]]]) {
        await page.locator("#view-artifacts button", { hasText: w[0] }).click();
        const dlg = page.locator("dialog.art-dialog[open]");
        await dlg.locator("input").fill(url);
        await page.keyboard.press("Enter");
        await dlg.waitFor({ state: "detached" });
        await page.waitForFunction((said) => document.querySelector("#status").textContent === said, said);
      }
      assert.deepEqual(errors, [], lang);
      await context.close();
    }
  });

  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: Artifacts lists, opens, copies, opens a version and deletes`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      // A browser away, a configured SSH-forwarded origin (#7913), and
      // local browsers which keep the gateway's address and full runtime.
      for (const [web, width, host, artifactWebBase, expectedBase] of [
        [false, 1000], [false, 560], [true, 420, undefined, undefined, "http://magpie.test"],
        [true, 1000, "127.0.0.1:3430"],
        [true, 1000, "localhost:4310", "http://localhost:4310", "http://localhost:4310"],
        [true, 1000, "127.0.0.1:3430", "http://127.0.0.1:3425"],
        // the base names the origin whole: another name for the host, or
        // another scheme, is not it, and the app's window never moves
        [true, 1000, "127.0.0.1:4310", "http://localhost:4310"],
        [true, 1000, "localhost:4310", "https://localhost:4310"],
        [false, 1000, undefined, "http://magpie.test"],
        // a base that doesn't parse names nothing: a browser away still
        // opens them at its own address
        [true, 1000, undefined, "::", "http://magpie.test"],
      ]) {
        const where = `${web ? "browser" : "window"} ${width}px${host ? " at " + host : ""}${artifactWebBase ? " with " + artifactWebBase : ""}`;
        const { context, page, errors, got } = await openPage(browser, { lang, web, width, items: artifacts, host, artifactWebBase });
        const at = (id, n) => expectedBase ? atGateway(id, n).replace("http://127.0.0.1:3425/", expectedBase + "/") : atGateway(id, n);
        const nav = page.locator('#nav button[data-view="artifacts"]');
        if (!web || width > 600) {
          assert.equal((await nav.textContent()).trim(), w.nav, where);
          assert.equal(await nav.evaluate((b) => b.previousElementSibling?.dataset.view), "library", `${where}: after Library`);
        }
        const rows = page.locator("#view-artifacts .art-row");
        await rows.first().waitFor();
        assert.equal(await rows.count(), 2, where);
        assert.equal(await rows.nth(0).locator(".name").textContent(), "Quarterly report", where);
        const sub = await rows.nth(0).locator(".sub").textContent();
        assert.ok(sub.startsWith(w.page + " · ") && sub.endsWith(" · " + w.versions), `${where}: the page saved the newest: ${sub}`);
        assert.ok((await rows.nth(1).locator(".sub").textContent()).startsWith("Claude Code · "), where);
        assert.ok(!(await rows.nth(1).locator(".sub").textContent()).includes(w.versions.slice(2)), `${where}: one version says no count`);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${where}: scrolls sideways`);
        assert.ok(await page.locator("#view-artifacts .art-head").isHidden(), `${where}: a find field for two`);

        await rows.nth(0).locator(".name").click();
        await until(() => got.opened.length);
        assert.deepEqual(got.opened, [at(A)], `${where}: the row opens the latest`);

        const more = rows.nth(0).locator(".art-more");
        await more.click();
        await page.locator(".row-menu .rm-item", { hasText: w.copy }).click();
        await until(() => got.copied.length);
        assert.deepEqual(got.copied, [at(A)], `${where}: copies the link`);
        assert.equal(got.opened.length, 1, `${where}: the menu's click opened the row`);

        await more.click();
        await page.locator(".row-menu .rm-item", { hasText: w.earlier }).click();
        const items = page.locator(".proto-menu .pm-item");
        assert.equal(await items.count(), 2, where);
        assert.ok((await items.nth(1).locator(".pm-name").textContent()).startsWith(w.v1), where);
        assert.ok((await items.nth(0).locator(".pm-note").textContent()).startsWith(w.page + " · "), `${where}: version 2 was saved from the page`);
        assert.ok((await items.nth(1).locator(".pm-note").textContent()).startsWith("Codex · "), `${where}: version 1 by Codex`);
        await items.nth(1).click();
        await until(() => got.opened.length >= 2);
        assert.deepEqual(got.opened, [at(A), at(A, 1)], `${where}: opens version 1`);

        // the newest, asked to install
        await more.click();
        await page.locator(".row-menu .rm-item", { hasText: w.install }).click();
        await until(() => got.opened.length >= 3);
        assert.deepEqual(got.opened.slice(2), [at(A) + "#install"], `${where}: installs the newest`);

        // one version: no Earlier versions
        await rows.nth(1).locator(".art-more").click();
        assert.equal(await page.locator(".row-menu .rm-item", { hasText: w.earlier }).count(), 0, where);
        await page.keyboard.press("Escape");

        await rows.nth(0).locator(".art-more").click();
        await page.locator(".row-menu .rm-item", { hasText: w.del }).click();
        const dialog = page.locator("dialog.action-confirm");
        await dialog.waitFor();
        assert.ok((await dialog.locator("h2").textContent()).includes("Quarterly report"), where);
        await dialog.locator("button.danger-fill").click();
        await page.waitForFunction(() => document.querySelectorAll("#view-artifacts .art-row").length === 1);
        assert.deepEqual(got.deleted, [A], where);
        assert.equal(got.opened.length, 3, `${where}: deleting opened nothing`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });

    test(`${engine} ${lang}: Artifacts shares one on usemagpie.ai after asking, and stops sharing it`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const [web, width] of [[false, 1000], [true, 420]]) {
        const where = `${web ? "browser" : "window"} ${width}px`;
        const { context, page, errors, got } = await openPage(browser, { lang, web, width, items: artifacts });
        const row = page.locator("#view-artifacts .art-row").nth(0);
        await row.waitFor();
        assert.ok(!(await row.locator(".sub").textContent()).includes(w.shared), `${where}: shared before sharing`);
        const item = (name) => page.locator(".row-menu .rm-item", { hasText: name });
        await row.locator(".art-more").click();
        assert.equal(await item(w.copyShared).count(), 0, `${where}: a shared link to copy before sharing`);
        await item(w.share).click();
        const dialog = page.locator("dialog.action-confirm"), sheet = page.locator("dialog.art-share-dlg");
        const place = sheet.locator(".art-shrow").nth(0), close = sheet.locator(".art-dacts button");
        await sheet.waitFor();
        assert.ok((await place.locator("p").textContent()).includes("magpieusercontent.com"), `${where}: the sheet names where it goes`);
        // sharing loses nothing: its button isn't the red one
        assert.equal(await sheet.locator("button.danger-fill").count(), 0, `${where}: a red Share`);
        // Close shares nothing
        await close.click();
        await sheet.waitFor({ state: "detached" });
        assert.deepEqual(got.shared, [], `${where}: shared on Close`);
        await row.locator(".art-more").click();
        await item(w.share).click();
        await place.locator("button", { hasText: w.shareGo }).click();
        await until(() => got.copied.length);
        // the sheet has the link now, and its stop
        assert.equal(await place.locator(".art-shlink span").textContent(), LINK.replace("https://", ""), where);
        assert.equal(await place.locator("button", { hasText: w.stop }).count(), 1, where);
        await close.click();
        assert.deepEqual(got.shared, [A], where);
        assert.deepEqual(got.copied, ["Quarterly report " + LINK], `${where}: the shared link is copied, the title in front`);
        assert.ok((await row.locator(".sub").textContent()).includes(w.shared), `${where}: the row says it is shared`);
        await row.locator(".art-more").click();
        await item(w.copyShared).click();
        await until(() => got.copied.length >= 2);
        assert.deepEqual(got.copied, ["Quarterly report " + LINK, "Quarterly report " + LINK], where);
        // the owner opens the shared page with a one-time code
        await row.locator(".art-more").click();
        await item(w.openShared).click();
        await until(() => got.opened.length);
        assert.deepEqual(got.owned, [A], where);
        assert.deepEqual(got.opened, [LINK + "#owner=c0de"], `${where}: opens the owner link`);
        // manage share access dialog: visibility toggle, email invite, 1-time link create/revoke, approve request
        await row.locator(".art-more").click();
        await item(w.manageAccess).click();
        const adlg = page.locator("dialog.art-access-dlg");
        await adlg.waitFor();
        assert.equal(await adlg.locator("select").count(), 0, `${where}: no native <select> in share access dialog`);
        await adlg.locator(".art-segs button").nth(1).click();
        await until(() => got.accessState.access === "invited");
        await adlg.locator("form.art-acc-form input[type=email]").fill("new@example.com");
        await adlg.locator("form.art-acc-form button[type=submit]").click();
        await until(() => got.accessState.acl.some((x) => x.label === "new@example.com"));
        await adlg.locator(".art-dacts button").click();
        await adlg.waitFor({ state: "detached" });
        await row.locator(".art-more").click();
        await item(w.stop).click();
        await dialog.waitFor();
        await dialog.locator("button.danger-fill").click();
        await until(() => got.unshared.length);
        assert.deepEqual(got.unshared, [A], where);
        await page.waitForFunction((s) => !document.querySelector("#view-artifacts .art-row .sub").textContent.includes(s), w.shared);
        assert.equal(got.opened.length, 1, `${where}: sharing opened the row`);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${where}: scrolls sideways`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });

    test(`${engine} ${lang}: Artifacts shares one on the local network, apart from its link on the internet`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const l = lanWords[lang];
      for (const [web, width] of [[false, 1000], [true, 420]]) {
        const where = `${web ? "browser" : "window"} ${width}px`;
        const { context, page, errors, got } = await openPage(browser, { lang, web, width, items: artifacts });
        const row = page.locator("#view-artifacts .art-row").nth(0);
        await row.waitFor();
        const item = (name) => page.locator(".row-menu .rm-item", { hasText: name });
        const sheet = page.locator("dialog.art-share-dlg"), dialog = page.locator("dialog.action-confirm");
        const [site, lan] = [sheet.locator(".art-shrow").nth(0), sheet.locator(".art-shrow").nth(1)];
        const open = async () => { await row.locator(".art-more").click(); await item(w.share).click(); await lan.waitFor(); };
        const close = async () => { await sheet.locator(".art-dacts button").click(); await sheet.waitFor({ state: "detached" }); };
        const says = (at, text) => at.locator(".art-dhint", { hasText: text }).waitFor();
        const fits = async (what) => {
          const over = await sheet.evaluate((d) => {
            const at = d.getBoundingClientRect(), out = [];
            for (const n of d.querySelectorAll("b, button, p, .art-shlink")) {
              const r = n.getBoundingClientRect();
              if (r.left < at.left || r.right > at.right || r.bottom > innerHeight) out.push(n.textContent.slice(0, 40));
            }
            if (d.scrollWidth > d.clientWidth) out.push("scrolls sideways");
            if (Math.abs(at.left + at.right - innerWidth) > 2 || Math.abs(at.top + at.bottom - innerHeight) > 2) out.push("not in the middle");
            return out;
          });
          assert.deepEqual(over, [], `${where}: ${what}: past the sheet's edge`);
        };
        // two choices, one sentence each
        await open();
        assert.deepEqual(await sheet.locator(".art-shrow b").allTextContents(), [l.site, l.lan], where);
        assert.deepEqual([await site.locator("p").count(), await lan.locator("p").count()], [1, 1], where);
        await fits("before sharing");
        assert.ok(await sheet.locator(".art-dacts button").evaluate((b) => b === document.activeElement), `${where}: Enter would share it`);
        await lan.locator("button", { hasText: w.shareGo }).click();
        await until(() => got.copied.length);
        assert.deepEqual(got.lanOps, [{ id: A, on: true }], where);
        assert.deepEqual(got.shared, [], `${where}: shared on the internet too`);
        assert.deepEqual(got.copied, ["Quarterly report " + LAN[0]], `${where}: the first address's link is copied`);
        assert.deepEqual(await lan.locator(".art-shlink span").allTextContents(), LAN.map((u) => u.slice(7)), `${where}: a link an address`);
        await says(lan, l.fire);
        await fits("shared");
        await lan.locator(".art-shlink .copy").nth(1).click();
        await until(() => got.copied.length > 1);
        assert.equal(got.copied[1], "Quarterly report " + LAN[1], where);
        await close();
        assert.ok((await row.locator(".sub").textContent()).startsWith(l.on), `${where}: the row says where, at its start`);
        await row.locator(".art-more").click();
        assert.equal(await item(w.copyShared).count(), 0, `${where}: the internet's link of one that has none`);
        assert.equal(await item(w.stop).count(), 1, `${where}: one Stop sharing for the one link`);
        await page.keyboard.press("Escape");

        // at both: which is stopped is said, and the other one stays
        await open();
        await site.locator("button", { hasText: w.shareGo }).click();
        await site.locator(".art-shlink").waitFor();
        await fits("at both");
        await close();
        await row.locator(".art-more").click();
        assert.deepEqual([await item(l.both[0]).count(), await item(l.both[1]).count()], [1, 1], where);
        await item(l.both[0]).click();
        await dialog.waitFor();
        assert.ok((await dialog.locator("h2").textContent()).includes(l.asks[0]), `${where}: ${await dialog.locator("h2").textContent()}`);
        await dialog.locator("button.danger-fill").click();
        await until(() => got.unshared.length);
        assert.deepEqual([got.unshared, got.lanOps.length], [[A], 1], `${where}: stopping one stops the other`);
        await page.waitForFunction((s) => document.querySelector("#view-artifacts .art-row .sub").textContent.includes(s), l.on);
        // from the sheet, cancelled and then done
        await open();
        await lan.locator("button", { hasText: w.stop }).click();
        await dialog.waitFor();
        assert.ok((await dialog.locator("h2").textContent()).includes(l.asks[1]), `${where}: ${await dialog.locator("h2").textContent()}`);
        await dialog.locator("button.text:not(.danger-fill)").click();
        await dialog.waitFor({ state: "detached" });
        assert.equal(await lan.locator(".art-shlink").count(), 2, `${where}: Cancel stops it`);
        await lan.locator("button", { hasText: w.stop }).click();
        await dialog.locator("button.danger-fill").click();
        await until(() => got.lanOps.length > 1);
        assert.deepEqual(got.lanOps[1], { id: A, on: false }, where);
        await lan.locator("button.art-qbtn").waitFor(); // "停止分享" has "分享" in it
        assert.equal(await lan.locator(".art-shlink").count(), 0, where);
        await close();
        assert.ok(!(await row.locator(".sub").textContent()).includes(l.on), `${where}: stopped, the row`);

        // where it can't be, one sentence says why and nothing is offered
        for (const [cant, words] of [["container", l.cant], ["address", l.none]]) {
          got.lan = { on: false, cant, asks: true };
          await open();
          await says(lan, words);
          assert.ok(await lan.locator("button").isDisabled(), `${where}: ${cant}: offered`);
          await fits(cant);
          await close();
        }
        // and why a link that is there doesn't open
        for (const [st, words] of [[{ urls: LAN.slice(0, 1), was: 3428, asks: true }, l.was], [{ down: true, asks: true }, l.down]]) {
          got.lan = { on: true, ...st };
          await open();
          await says(lan, words);
          assert.equal(await lan.locator("p").count(), 1, `${where}: more than one sentence`);
          await fits(words);
          await close();
        }
        // on another network, it is shared on this one instead with one click
        got.lan = { on: true, away: true, asks: true };
        await open();
        await says(lan, l.away);
        assert.equal(await lan.locator("p").count(), 1, `${where}: more than one sentence`);
        assert.equal(await lan.locator(".art-shlink").count(), 0, `${where}: a link of another network`);
        await fits(l.away);
        const [ops, copies] = [got.lanOps.length, got.copied.length];
        await lan.locator("button", { hasText: l.here }).click();
        await lan.locator(".art-shlink").first().waitFor();
        await until(() => got.copied.length > copies);
        assert.deepEqual([got.lanOps.slice(ops), got.copied.slice(copies)], [[{ id: A, on: true }], ["Quarterly report " + LAN[0]]], where);
        assert.equal(await lan.locator("button", { hasText: l.here }).count(), 0, where);
        await close();
        // a computer whose firewall doesn't ask says nothing of one
        got.lan = { on: true, urls: LAN.slice(0, 1) };
        await open();
        await lan.locator(".art-shlink").waitFor();
        assert.equal(await lan.locator("p").count(), 0, where);
        await close();
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });

    test(`${engine} ${lang}: Artifacts says when there are none, and goes with the Library`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      // with none, it says what one is: three asks to copy, which agents
      // can make one, and the way to the Library's server
      for (const [web, width] of [[false, 1000], [true, 420]]) {
        const where = `${web ? "browser" : "window"} ${width}px`;
        const { context, page, errors, got } = await openPage(browser, { lang, web, width, items: [], agents: ["Claude Code", "Codex"] });
        const empty = page.locator("#view-artifacts .art-empty");
        await empty.locator("b").waitFor();
        assert.equal(await empty.locator("b").textContent(), w.empty, where);
        const asks = empty.locator(".art-ask");
        assert.equal(await asks.count(), 3, where);
        assert.equal(await asks.first().textContent(), w.ask, where);
        const before = await asks.first().boundingBox();
        await asks.first().click();
        await until(() => got.copied.length);
        assert.deepEqual(got.copied, [w.ask], `${where}: the ask is copied as shown`);
        // the words stay; only the glyph turns to a check (owner, 11-24:
        // the button was left an empty box with a check)
        const glyph = () => asks.first().evaluate((b) => b.querySelector("path")?.getAttribute("d"));
        await until(async () => (await glyph()) === (await page.evaluate(() => CHECK)));
        assert.equal(await glyph(), await page.evaluate(() => CHECK), `${where}: a check once copied`);
        assert.equal(await asks.first().textContent(), w.ask, `${where}: the words stay once copied`);
        const after = await asks.first().boundingBox();
        assert.ok(Math.abs(after.width - before.width) < 1 && Math.abs(after.height - before.height) < 1, `${where}: the button kept its size`);
        await until(async () => (await glyph()) !== (await page.evaluate(() => CHECK)));
        assert.equal(await asks.first().locator("svg").count(), 1, `${where}: one glyph after`);
        // the names joined as the language joins a list
        const both = await page.evaluate(() => listNames(["Claude Code", "Codex"]));
        assert.ok(lang === "en" ? both === "Claude Code and Codex" : !both.includes(" and "), `${where}: ${both}`);
        assert.equal(await empty.locator(".art-who").textContent(), w.can + both + " · " + w.manage, where);
        const box = await empty.boundingBox();
        for (let i = 0; i < 3; i++) {
          const b = await asks.nth(i).boundingBox();
          assert.ok(b.x >= box.x && b.x + b.width <= box.x + box.width + 0.5, `${where}: ask ${i} inside the page`);
        }
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${where}: scrolls sideways`);
        await empty.locator(".art-who button", { hasText: w.manage }).click();
        await page.locator("#view-library").waitFor();
        assert.ok(await page.locator("#view-artifacts").isHidden(), `${where}: Manage stayed`);
        assert.deepEqual(errors, [], where);
        await context.close();
      }
      {
        const { context, page, errors } = await openPage(browser, { lang, web: false, width: 1000, items: [], agents: [] });
        const go = page.locator("#view-artifacts .art-who button");
        await go.waitFor();
        assert.equal(await go.textContent(), w.turnOn);
        assert.deepEqual(errors, []);
        await context.close();
      }
      {
        // many agents: a count on one line, the names on hover
        const names = Array.from({ length: 25 }, (_, i) => "Agent " + String(i).padStart(2, "0"));
        const { context, page, errors } = await openPage(browser, { lang, web: false, width: 1000, items: [], agents: names });
        const who = page.locator("#view-artifacts .art-who");
        await who.waitFor();
        assert.equal(await who.textContent(), w.many + " · " + w.manage);
        assert.ok((await who.locator("span").getAttribute("title")).includes("Agent 24"));
        // one line: the count and Manage side by side, the line no taller
        // than two of the count
        const [n, m, all] = await Promise.all([who.locator("span").boundingBox(), who.locator("button").boundingBox(), who.boundingBox()]);
        assert.ok(Math.abs(n.y + n.height / 2 - (m.y + m.height / 2)) < 4 && all.height < n.height * 2, `one line: ${JSON.stringify({ n, m, all })}`);
        assert.deepEqual(errors, []);
        await context.close();
      }
      {
        // the library unread: the page says nothing of the agents
        const { context, page, errors } = await openPage(browser, { lang, web: false, width: 1000, items: [] });
        await page.locator("#view-artifacts .art-empty .art-ask").first().waitFor();
        assert.equal(await page.locator("#view-artifacts .art-who").count(), 0);
        assert.deepEqual(errors, []);
        await context.close();
      }
      {
        const { context, page } = await openPage(browser, { lang, web: false, width: 1000, items: artifacts, off: ["library"] });
        await page.locator('#nav button[data-view="agents"]').waitFor();
        assert.ok(await page.locator('#nav button[data-view="artifacts"]').isHidden(), "the button shows with the Library off");
        assert.ok(await page.locator("#view-artifacts").isHidden(), "the page shows with the Library off");
        await context.close();
      }
    });

    // the sidebar has the tab; the header's row has no room for it, as for
    // Routing groups, so there Library's head opens the page and Library's
    // tab stands for both; a phone's head shows its glyph alone, the name
    // its label; and Settings' search finds the page by its name
    test(`${engine} ${lang}: Artifacts from the sidebar, Library's head and Settings' search`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      for (const [web, width] of [[false, 1200], [false, 860], [true, 420]]) {
        const where = `${web ? "browser" : "window"} ${width}px`;
        const { context, page, errors } = await openPage(browser, { lang, web, width, items: artifacts });
        await page.locator("#view-artifacts .art-row").first().waitFor();
        const side = await page.evaluate(() => document.body.classList.contains("side-nav"));
        assert.equal(side, width >= 1024, `${where}: the sidebar from 1024 points`);
        const tab = page.locator('#nav button[data-view="artifacts"]');
        const on = () => page.evaluate(() => [...document.querySelectorAll("#nav button[data-view].on")].map((b) => b.dataset.view));
        assert.equal(await tab.isVisible(), side, `${where}: the tab where there is room`);
        assert.deepEqual(await on(), [side ? "artifacts" : "library"], `${where}: the tab shown as the page's`);

        await page.goto("http://magpie.test/?view=library");
        const into = page.locator("#view-library .lib-head .lib-toart");
        await page.locator("#view-library .lib-head").waitFor();
        assert.equal(await into.isVisible(), !side, `${where}: Library's head opens it where there is no tab`);
        if (side) await tab.click();
        else {
          assert.equal(await into.getAttribute("aria-label"), w.nav, where);
          assert.equal(await into.locator("span:not(.lib-mini)").isVisible(), !web, `${where}: the name beside the glyph, a phone's glyph alone`);
          await into.click();
        }
        await page.locator("#view-artifacts .art-row").first().waitFor();
        assert.equal(await page.locator("#view-library").isHidden(), true, where);
        assert.deepEqual(await on(), [side ? "artifacts" : "library"], `${where}: lit after the click`);
        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${where}: scrolls sideways`);

        // from Library's head the header's Back leads to Library again; the
        // sidebar's own tab is a page of its own and has none
        const back = page.locator("#navBack");
        assert.equal(await back.isVisible(), !side, `${where}: Back where Library's head opened it`);
        if (!side) {
          assert.equal(await back.getAttribute("aria-label"), w.back, where);
          await back.click();
          await into.waitFor();
          assert.equal(await page.locator("#view-artifacts").isHidden(), true, `${where}: still on Artifacts`);
          assert.equal(await back.isVisible(), false, `${where}: Back stays once it was taken`);
        }

        if (!web) {
          await page.goto("http://magpie.test/?view=settings");
          await page.locator("#setQ").fill(w.nav);
          const row = page.locator('#setElse .find-page[data-page="artifacts"] .find-row[data-key="artifacts"]');
          await row.waitFor();
          assert.equal(await row.locator(".name").textContent(), w.nav, where);
          await row.locator("button").first().click();
          await page.locator("#view-artifacts .art-row").first().waitFor();
        }
        assert.deepEqual(errors, [], where);
        await context.close();
      }
    });

    test(`${engine} ${lang}: Artifacts finds by title once there are many`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());
      const many = Array.from({ length: 10 }, (_, i) => ({ ...artifacts[1], id: String.fromCharCode(99 + i).repeat(26), title: i === 7 ? "Pricing table" : `Page ${i}` }));
      const { context, page, errors } = await openPage(browser, { lang, web: false, width: 1000, items: many });
      await page.locator("#view-artifacts .art-row").first().waitFor();
      const q = page.locator("#artQ");
      assert.ok(await q.isVisible());
      await q.fill("pricing");
      assert.equal(await page.locator("#view-artifacts .art-row").count(), 1);
      assert.equal(await page.locator("#view-artifacts .art-row .name").textContent(), "Pricing table");
      assert.deepEqual(errors, []);
      await context.close();
    });
  }
}

// pictures for a review, not a check
if (process.env.SHOTS) for (const lang of ["zh", "en"]) for (const width of [980, 420]) {
  test(`pictures of sharing ${lang} ${width}`, async (t) => {
    const browser = await chromium.launch({ channel: "chromium" });
    t.after(() => browser.close());
    const w = words[lang], l = lanWords[lang], items = structuredClone(artifacts);
    if (lang === "zh") [items[0].title, items[1].title] = ["季度报告", "发布计划"];
    const { context, page, got } = await openPage(browser, { lang, web: width < 500, width, items });
    const shot = async (name) => { await page.waitForTimeout(500); await page.screenshot({ path: `${process.env.SHOTS}/sheet-${name}-${lang}-${width}.png` }); };
    const row = page.locator("#view-artifacts .art-row").nth(0), sheet = page.locator("dialog.art-share-dlg");
    const [site, lan] = [sheet.locator(".art-shrow").nth(0), sheet.locator(".art-shrow").nth(1)];
    const open = async () => { await row.locator(".art-more").click(); await page.locator(".row-menu .rm-item", { hasText: w.share }).click(); await lan.waitFor(); };
    const close = async () => { await sheet.locator(".art-dacts button").click(); await sheet.waitFor({ state: "detached" }); };
    await row.waitFor();
    await open(); await shot("1-choose");
    got.lanURLs = LAN.slice(0, 1);
    await lan.locator("button", { hasText: w.shareGo }).click();
    await lan.locator(".art-shlink").waitFor(); await shot("2-lan");
    await site.locator("button", { hasText: w.shareGo }).click();
    await site.locator(".art-shlink").waitFor(); await page.waitForTimeout(3000); await shot("3-both");
    await lan.locator("button", { hasText: w.stop }).click();
    await page.locator("dialog.action-confirm").waitFor(); await shot("4-stop");
    await page.keyboard.press("Escape"); await page.locator("dialog.action-confirm").waitFor({ state: "detached" });
    await close(); await shot("5-row");
    await row.locator(".art-more").click(); await page.locator(".row-menu .rm-item", { hasText: l.both[1] }).waitFor(); await shot("6-menu");
    await page.keyboard.press("Escape");
    got.lan = { on: false, cant: "address", asks: true };
    await open(); await shot("7-cant");
    await close();
    got.lan = { on: true, away: true, asks: true };
    await open(); await shot("8-away");
    await context.close();
  });
}
