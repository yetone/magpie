// #9078 (LiuwqGit): the Windows import preview showed only the first four
// sources and hid its scrollbar, leaving Codex and OpenCode out of reach
// with a mouse. Exercise the real picker, its scrollbar and source selection.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = process.env.ASSET_DIR || path.resolve(__dirname, "../assets");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];
const langs = (process.env.LANGS || "en,zh,zh-TW,ja,de").split(",");
const widths = (process.env.WIDTHS || "1642,900,390").split(",").map(Number);
const sources = [
  { id: "alma", name: "Alma", path: "C:\\fixture\\Alma\\settings.json", found: false, items: [] },
  { id: "agy", name: "Antigravity CLI", path: "C:\\fixture\\.agy\\settings.json", found: false, items: [] },
  { id: "cc-switch", name: "CC Switch", path: "C:\\fixture\\.cc-switch\\cc-switch.db", found: true,
    items: ["relay-a", "relay-b", "relay-c"].map((ref) => ({ ref, status: "new",
      provider: { id: ref, name: ref, chat: "https://relay.example/v1", key: "sk-…1234" } })) },
  { id: "claude-code", name: "Claude Code", path: "C:\\fixture\\.claude\\settings.json", found: true,
    items: [{ ref: "claude-relay", status: "new",
      provider: { id: "claude-relay", name: "Claude Relay", anthropic: "https://claude.example", key: "sk-…1234" } }] },
  { id: "codex", name: "Codex", path: "C:\\fixture\\.codex\\config.toml", found: false, items: [] },
  { id: "opencode", name: "OpenCode", path: "C:\\fixture\\.local\\share\\opencode\\auth.json", found: true,
    items: [{ ref: "late-relay", status: "new", off: "turned off in OpenCode",
      provider: { id: "late-relay", name: "Last source relay", chat: "https://last.example/v1", key: "sk-…1234" } }] },
];

for (const engine of engines) {
  for (const lang of langs) {
    for (const width of widths) {
      test(`${engine} ${lang} ${width}px: every import source is reachable without page overflow`, async (t) => {
        const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium", ignoreDefaultArgs: ["--hide-scrollbars"] }));
        const page = await browser.newPage({ viewport: { width, height: 900 }, reducedMotion: "reduce" });
        page.setDefaultTimeout(7000);
        page.setDefaultNavigationTimeout(60000);
        await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "Win32" }));
        const errors = [], posts = [];
        page.on("pageerror", (e) => errors.push(e.stack || e.message));
        t.after(async () => { await browser.close(); assert.deepEqual(errors, []); });
        await page.route("**/*", async (route) => {
          const req = route.request(), url = new URL(req.url());
          const json = (data) => route.fulfill({ json: data });
          if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs={lang:"${lang}",theme:"light",web:false};` });
          if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
          if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: { lang, theme: "light" } });
          if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
          if (url.pathname === "/api/groups") return json({ groups: [], pools: [] });
          if (url.pathname === "/api/importapps/discovery") return json([]);
          if (url.pathname === "/api/importapps") {
            if (req.method() === "GET") return json(sources);
            posts.push(req.postDataJSON());
            return json({ added: ["Last source relay"], state: { providers: [], presets: [], excluded: [], gateway: { running: true, window: true } } });
          }
          if (url.pathname.startsWith("/api/")) return json({});
          const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
          const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
          try { await route.fulfill({ body: await fs.readFile(file), contentType }); }
          catch { await route.fulfill({ status: 404, body: "" }); }
        });
        await page.goto("http://magpie.test/?view=providers");
        await page.locator("#addSheet .add-tools").waitFor({ timeout: 60000 });
        const importName = await page.evaluate(() => t("Import…"));
        await page.getByRole("button", { name: importName, exact: true }).click();
        const picker = page.locator("#modal .importapps"), tabs = picker.getByRole("tablist");
        await picker.locator(".approw").first().waitFor();
        assert.equal(await tabs.getByRole("tab").count(), 6);
        const snapshot = async (state) => {
          if (!process.env.ARTIFACT_DIR) return;
          await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
          await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-${lang}-${width}-${state}.png`), animations: "disabled" });
        };
        await snapshot("opened");
        const bounds = await tabs.evaluate((el) => {
          const r = el.getBoundingClientRect();
          return { left: r.left, right: r.right, bottom: r.bottom, width: el.clientWidth,
            scrollWidth: el.scrollWidth, bar: el.offsetHeight - el.clientHeight };
        });
        assert(bounds.scrollWidth > bounds.width, "the six real source names overflow the preview");
        if (engine === "chromium") assert(bounds.bar > 0, "overflowing import sources expose a horizontal scrollbar for a mouse");
        assert(bounds.left >= 0 && bounds.right <= width, "the source strip stays inside the window");
        const last = tabs.getByRole("tab", { name: "OpenCode 1", exact: true });

        // Drag Windows' visible scrollbar. WebKit's test host uses an overlay
        // bar, so bring the source into view with its normal browser control.
        if (engine === "chromium") {
          const thumb = bounds.width * bounds.width / bounds.scrollWidth;
          const barY = bounds.bottom - bounds.bar / 2;
          await page.mouse.move(bounds.left + thumb / 2, barY);
          await page.mouse.down();
          await page.mouse.move(bounds.right - 5, barY, { steps: 12 });
          await page.mouse.up();
        } else {
          await last.scrollIntoViewIfNeeded();
        }
        await page.waitForFunction(() => {
          const el = document.querySelector(".importapps .apptabs");
          return el.scrollLeft + el.clientWidth >= el.scrollWidth - 2;
        });
        const lastBox = await last.boundingBox();
        assert(lastBox.x >= bounds.left && lastBox.x + lastBox.width <= bounds.right + 1, "the last source is fully revealed");
        await last.click();
        assert.equal(await last.getAttribute("aria-selected"), "true");
        const row = picker.locator(".approw", { hasText: "Last source relay" });
        await row.locator('input[type="checkbox"]').check();
        await snapshot("scrolled");

        assert.equal(await row.locator('input[type="checkbox"]').isChecked(), true, "source changes keep provider selections");
        assert.deepEqual(posts, [], "previewing and scrolling import nothing");
        assert.equal(await picker.evaluate((el) => el.scrollWidth <= el.clientWidth && el.getBoundingClientRect().right <= innerWidth), true);
        await picker.locator(".bar button.primary").click();
        await page.waitForFunction(() => !importingApps);
        assert.deepEqual(posts, [{ picks: [
          { source: "cc-switch", ref: "relay-a", mode: "add" },
          { source: "cc-switch", ref: "relay-b", mode: "add" },
          { source: "cc-switch", ref: "relay-c", mode: "add" },
          { source: "claude-code", ref: "claude-relay", mode: "add" },
          { source: "opencode", ref: "late-relay", mode: "add" },
        ] }]);
      });
    }
  }
}
