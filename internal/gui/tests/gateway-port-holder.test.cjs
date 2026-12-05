// Run with Node's test runner and Playwright on the module path; see README.md.
// pluoki on X: Tailscale's serve held the gateway's port and the page said
// only "another program". With the gateway not running and the backend
// naming what holds the port (state.gatewayHeld), the Gateway card says so:
// Tailscale gets the way out (serve it from another port that forwards to
// magpie), another program is named, and with nothing read the card keeps
// its old line. The Start button's answer says the same. In every language.
// Shen Bao on Discord: a port Windows reserves (Hyper-V, WSL, Docker) has no
// program for netstat to show; the card says Windows keeps it, with the way
// out, and never "another program".
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function fixture(lang, world) {
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (route.request().method() === "POST" && url.pathname.startsWith("/api/gateway/")) return json(world.answer);
    if (route.request().method() !== "GET" && url.pathname.startsWith("/api/")) return json({});
    if (url.pathname === "/api/state") {
      // the state late, after the providers the card is drawn from
      if (world.late) await new Promise((r) => setTimeout(r, 1500));
      return json({ agents: [], profiles: [], settings: { lang, theme: "light" }, gatewayHeld: world.held });
    }
    if (url.pathname === "/api/providers") {
      // and every providers read after the first one slow, as on a cold start
      if (world.late && world.providers++) await new Promise((r) => setTimeout(r, 20e3));
      return json({ providers: [], gateway: { running: false, mine: false, window: true, url: "http://127.0.0.1:8848", calls: [], groups: [], models: 0 } });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: false, now: new Date().toISOString(), seq: 1, totals: { requests: 0, rerouted: 0, errors: 0 }, routes: [] });
    }
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const ts = { port: "8848", tailscale: true, alt: "8443" };
const words = {
  en: { starting: /Starting the gateway/, tail: /Tailscale's serve or funnel has port 8848\. .*tailscale serve --https=8443 http:\/\/127\.0\.0\.1:8848.*another port in Settings/, named: /Port 8848 is in use by nginx \(pid 77\): quit it/, old: /start it with magpie serve/, reserved: /Windows reserves port 8848 for Hyper-V, WSL or Docker\. Move the gateway to another port in Settings, or as administrator run net stop winnat, then net start winnat\. To check: netsh interface ipv4 show excludedportrange protocol=tcp/ },
  zh: { starting: /正在启动网关/, tail: /Tailscale 的 serve 或 funnel 占用了端口 8848。.*tailscale serve --https=8443 http:\/\/127\.0\.0\.1:8848.*其他端口/, named: /端口 8848 被 nginx（pid 77）占用：请退出它/, old: /magpie serve/, reserved: /Windows 为 Hyper-V、WSL 或 Docker 保留了端口 8848。.*设置.*net stop winnat.*net start winnat.*netsh interface ipv4 show excludedportrange protocol=tcp/ },
  "zh-TW": { starting: /正在啟動閘道/, tail: /Tailscale 的 serve 或 funnel 佔用了連接埠 8848。.*tailscale serve --https=8443 http:\/\/127\.0\.0\.1:8848.*其他連接埠/, named: /連接埠 8848 被 nginx（pid 77）佔用：請退出它/, old: /magpie serve/, reserved: /Windows 為 Hyper-V、WSL 或 Docker 保留了連接埠 8848。.*設定.*net stop winnat.*net start winnat.*netsh interface ipv4 show excludedportrange protocol=tcp/ },
  ja: { starting: /ゲートウェイを起動しています/, tail: /Tailscale の serve または funnel がポート 8848 を使っています。.*tailscale serve --https=8443 http:\/\/127\.0\.0\.1:8848.*別のポート/, named: /ポート 8848 は nginx（pid 77）が使用中です/, old: /magpie serve/, reserved: /ポート 8848 は Windows が Hyper-V、WSL または Docker 用に予約しています。.*設定.*net stop winnat.*net start winnat.*netsh interface ipv4 show excludedportrange protocol=tcp/ },
  de: { starting: /Zugangspunkt wird gestartet/, tail: /Tailscales serve oder funnel belegt Port 8848\. .*tailscale serve --https=8443 http:\/\/127\.0\.0\.1:8848.*anderen Port/, named: /Port 8848 wird von nginx \(PID 77\) verwendet/, old: /magpie serve/, reserved: /Windows reserviert Port 8848 für Hyper-V, WSL oder Docker\. .*Einstellungen.*net stop winnat.*net start winnat.*netsh interface ipv4 show excludedportrange protocol=tcp/ },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of Object.keys(words)) {
    const w = words[lang];
    test(`${engine} ${lang}: the gateway card names what holds its port`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch());
      t.after(() => browser.close());
      const errors = [];
      const open = async (world) => {
        const context = await browser.newContext({ viewport: { width: 420, height: 520 }, reducedMotion: "reduce" });
        const page = await context.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", fixture(lang, world));
        await page.goto("http://magpie.test/?view=gateway");
        await page.locator("#gateway .state").waitFor();
        // both reads in: the state, which says what holds the port, and the
        // providers, which the card is drawn from, in either order (#8728)
        await page.waitForFunction(() => load.done && providers && !document.querySelector("#view-gateway.loading"));
        return { context, page };
      };
      const sub = (page) => page.locator("#gateway .sub");

      // Tailscale's serve, the daemon out of sight
      {
        const { context, page } = await open({ held: ts, answer: {} });
        assert.match(await sub(page).textContent(), w.tail);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "the page scrolls sideways");
        await context.close();
      }
      // the state read after the providers: the card names the holder as
      // soon as the state is in, not after the next providers read (#8728)
      {
        const { context, page } = await open({ held: ts, answer: {}, late: true, providers: 0 });
        assert.match(await sub(page).textContent(), w.tail);
        await context.close();
      }
      // another program, named
      {
        const { context, page } = await open({ held: { port: "8848", name: "nginx", pid: 77 }, answer: {} });
        assert.match(await sub(page).textContent(), w.named);
        await context.close();
      }
      // magpie's own service starting after an update or a restart
      // (Norethcy on X): not an error, nothing to quit
      {
        const { context, page } = await open({ held: { port: "8848", name: "magpie", pid: 47634, path: "/home/u/.local/bin/magpie", own: true }, answer: {} });
        assert.match(await sub(page).textContent(), w.starting);
        assert.equal(await page.locator("#gateway .sub.err").count(), 0);
        await context.close();
      }
      // a port Windows reserves, no program on it
      {
        const { context, page } = await open({ held: { port: "8848", reserved: true }, answer: {} });
        const said = await page.locator("#gateway .sub.err").textContent();
        assert.match(said, w.reserved);
        assert.doesNotMatch(said, w.named);
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "the page scrolls sideways");
        await context.close();
      }
      {
        const { context, page } = await open({ held: undefined, answer: { ok: false, reason: "reserved", port: "8848" } });
        await page.locator("#gateway .gw-fix").click();
        await page.locator("#gateway .sub.err").waitFor();
        assert.match(await page.locator("#gateway .sub.err").textContent(), w.reserved);
        await context.close();
      }
      // the holder not read: the card's old line, nothing made up
      {
        const { context, page } = await open({ held: undefined, answer: {} });
        assert.match(await sub(page).textContent(), w.old);
        assert.equal(await page.locator("#gateway .sub.err").count(), 0);
        await context.close();
      }
      // Start's own answer, when the page had not been told
      {
        const world = { held: undefined, answer: { ok: false, reason: "taken", port: "8848", pid: 612, name: "tailscaled", tailscale: true, alt: "8443" } };
        const { context, page } = await open(world);
        await page.locator("#gateway .gw-fix").click();
        await page.locator("#gateway .sub.err").waitFor();
        assert.match(await page.locator("#gateway .sub.err").textContent(), w.tail);
        await context.close();
      }
      assert.deepEqual(errors, []);
    });
  }
}
