// Run with Node's test runner and Playwright on the module path; see README.md.
// A Remote magpie saved that this computer couldn't connect to
// (providers.unreached, remote_reach.go; EKvan on Discord: an i/o timeout
// to a mini host): saving says, as a warning, what to check on that
// computer by how the connection failed, with its host and port, instead
// of "saved". A save that connected says it was saved, as before. Every
// language, both engines, at a narrow width with no sideways scroll; no
// backend, the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

const presets = [
  { id: "remote-magpie", name: "Remote magpie", icon: "magpie", kind: "remote", added: true, endpoint: "http://192.168.1.20:3425" },
];
const providers = () => [
  { id: "mini", name: "Mini", icon: "magpie", preset: "remote-magpie", chat: "http://192.168.1.159:3425/v1", responses: "http://192.168.1.159:3425/v1", anthropic: "http://192.168.1.159:3425", decide: "http://192.168.1.159:3425/v1",
    takesResolve: true, takesAddresses: true, models: [{ id: "auto/deepseek-v4.1-flash-max", name: "deepseek", on: true }], agents: [], key: { set: true, masked: "sk-…ab12" } },
];

function server(lang, said) {
  const list = providers();
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:false};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
    if (url.pathname === "/api/providers") return json({ providers: list, presets, excluded: [], gateway: { running: true, window: true } });
    if (url.pathname === "/api/provider/save") {
      const unreached = said.shift();
      return json({ providers: list, presets, excluded: [], gateway: { running: true, window: true }, ...(unreached ? { unreached } : {}) });
    }
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
    if (url.pathname === "/api/gateway/trace") return json({ routes: [] });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try { await route.fulfill({ body: await fs.readFile(file), contentType }); } catch { await route.fulfill({ status: 404, body: "" }); }
  };
}

const at = { host: "192.168.1.159", port: "3425" };
// what each language says for each kind; every one names the host
const L = {
  en: { silent: /^Saved, but 192\.168\.1\.159 didn't answer on port 3425: .*firewall.*Share on local network/, refused: /^Saved, but nothing on 192\.168\.1\.159 takes connections on port 3425: .*Share on local network/, name: /^Saved, but this computer couldn't find 192\.168\.1\.159: .*IP address/, saved: /^Mini saved$/ },
  zh: { silent: /^已保存，但 192\.168\.1\.159 的 3425 端口没有回应：.*防火墙.*局域网共享/, refused: /^已保存，但 192\.168\.1\.159 的 3425 端口没有程序接受连接：.*局域网共享/, name: /^已保存，但这台电脑在网络上找不到 192\.168\.1\.159：.*IP 地址/ },
  "zh-TW": { silent: /^已儲存，但 192\.168\.1\.159 的 3425 連接埠沒有回應：.*防火牆.*區域網共享/, refused: /^已儲存，但 192\.168\.1\.159 的 3425 連接埠沒有程式接受連線：/, name: /^已儲存，但這臺電腦在網路上找不到 192\.168\.1\.159：/ },
  ja: { silent: /^保存しましたが、192\.168\.1\.159 のポート 3425 から応答がありません：.*ファイアウォール.*ローカルネットワークで共有/, refused: /^保存しましたが、192\.168\.1\.159 のポート 3425 で接続を受け付けるものがありません：/, name: /^保存しましたが、このコンピューターからは 192\.168\.1\.159 が見つかりません：/ },
  de: { silent: /^Gespeichert, aber 192\.168\.1\.159 antwortet nicht auf Port 3425: .*Firewall.*Im lokalen Netzwerk freigeben/, refused: /^Gespeichert, aber auf 192\.168\.1\.159 nimmt nichts Verbindungen auf Port 3425 an: /, name: /^Gespeichert, aber dieser Computer findet 192\.168\.1\.159 nicht: / },
};

const save = async (page) => {
  await page.locator('#providers .row[data-id="mini"]').click();
  const ed = page.locator(".editor");
  await ed.locator(".ehead b", { hasText: "Mini" }).waitFor();
  await Promise.all([page.waitForResponse((r) => r.url().endsWith("/api/provider/save")), ed.locator(".bar button.primary").first().click()]);
  await page.waitForFunction(() => !document.querySelector(".editor"));
  await page.waitForFunction(() => document.querySelector("#status").textContent !== "");
  return page.evaluate(() => { const s = document.querySelector("#status"); return { text: s.textContent, cls: s.className }; });
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": saving a Remote magpie that couldn't be reached says what to check there", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    t.after(() => browser.close());
    for (const lang of Object.keys(L)) {
      await t.test(lang, async () => {
        const w = L[lang];
        const said = [{ kind: "silent", ...at }, { kind: "refused", ...at }, { kind: "name", ...at }, null];
        const page = await (await browser.newContext({ viewport: { width: 420, height: 900 } })).newPage();
        const errors = [];
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, said));
        await page.goto("http://magpie.test/?view=providers");
        for (const kind of ["silent", "refused", "name"]) {
          const s = await save(page);
          assert.match(s.text, w[kind], kind);
          assert.match(s.cls, /\bwarn\b/, kind + " is a warning");
          assert.equal(await page.evaluate(() => document.scrollingElement.scrollWidth <= innerWidth), true, "no sideways scroll");
          await page.evaluate(() => { const s = document.querySelector("#status"); s.textContent = ""; s.className = "status"; });
        }
        // reached: saved, as before
        const s = await save(page);
        assert.doesNotMatch(s.cls, /\bwarn\b/);
        if (w.saved) assert.match(s.text, w.saved);
        assert.deepEqual(errors, []);
        await page.close();
      });
    }
  });
}
