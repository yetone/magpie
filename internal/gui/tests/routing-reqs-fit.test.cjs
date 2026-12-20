// Run with Node's test runner and Playwright on the module path; see README.md.
// The Routing page's Requests box (.rt-reqs) snaps its height to whole rows at
// the top of an overflowing list so the next row's text does not peek out
// clipped at the bottom edge (chen on Discord, 2026-12-21-B1).
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const now = new Date();
const at = (i) => new Date(now.getTime() - (i + 1) * 45e3).toISOString();
const renew = new Date(now.getTime() + 3 * 864e5).toISOString();
const W = {
  ds: { id: "deepseek", provider: "deepseek", name: "DeepSeek", kind: "provider", model: "deepseek-v4-flash", icon: "deepseek-color", routing: "smart" },
  oc: { id: "opencode:a", provider: "opencode", name: "Opencode", who: "u@example.com", kind: "account", model: "deepseek-v4-flash", known: true, used: 12, renews: [renew], icon: "generic", routing: "smart" },
};
const mk = (i, session) => ({
  id: 500 - i, seq: 500 - i, time: at(i), agent: "opencode",
  model: "group/deepseek-v4-flash-cc", provider: "opencode",
  session,
  order: [W.oc, W.ds], done: true, status: 200, ms: 4200 + i * 300,
  tokens: 54000 + i * 400, inTokens: 50000 + i * 350, outTokens: 4000 + i * 50,
  tries: [{ id: W.oc.id, model: "deepseek-v4-flash", start: at(i), done: true, status: 200, ms: 4200, effort: "max" }],
});
const routes = Array.from({ length: 18 }, (_, i) => mk(i, `sess-${Math.floor(i / 4)}`));

function serve(lang) {
  const state = { agents: [{ id: "opencode", name: "Opencode", path: "/t", fields: [] }], profiles: [], settings: { lang, theme: "dark" } };
  const assets = path.resolve(__dirname, "../assets");
  return async (route) => {
    const url = new URL(route.request().url());
    const json = (data) => route.fulfill({ json: data });
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"dark",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json(state);
    if (url.pathname === "/api/gateway/trace") {
      if (url.searchParams.get("wait")) await new Promise((r) => setTimeout(r, 20e3));
      return json({ mine: true, now: now.toISOString(), seq: 500, totals: { requests: routes.length, rerouted: 0, errors: 0 }, routes });
    }
    if (url.pathname === "/api/gateway/history") return json({ cut: false, days: [], routes: [] });
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true } });
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file).catch(() => ""), contentType });
  };
}

// Verify that when scrolled to top of an overflowing .rt-reqs list, no item is
// partially clipped at the bottom edge (every item is either fully inside or
// starts at/below the scrollport bottom).
async function assertNoClippedBottomRow(page, label) {
  const info = await page.evaluate(() => {
    const list = document.querySelector(".rt-reqs");
    const cs = getComputedStyle(list);
    const bb = parseFloat(cs.borderBottomWidth) || 0;
    const rect = list.getBoundingClientRect();
    const innerBottom = rect.bottom - bb;
    const items = [...list.children].filter((e) => e.classList.contains("rt-req") || e.classList.contains("rt-session"));
    const partial = [];
    let visible = 0;
    for (let i = 0; i < items.length; i++) {
      const r = items[i].getBoundingClientRect();
      if (r.bottom <= innerBottom + 1) visible++;
      else if (r.top < innerBottom - 0.5) partial.push({ i, top: r.top, bottom: r.bottom, innerBottom, peek: innerBottom - r.top });
    }
    return { scrollTop: list.scrollTop, scrollHeight: list.scrollHeight, clientHeight: list.clientHeight, maxHeight: list.style.maxHeight, visible, partial };
  });
  assert(info.scrollHeight > info.clientHeight + 1, `${label}: expected overflowing list (${info.scrollHeight} <= ${info.clientHeight})`);
  assert(info.visible >= 2, `${label}: expected multiple complete rows visible, got ${info.visible}`);
  assert.deepEqual(info.partial, [], `${label}: next row peeks clipped at bottom (maxHeight=${info.maxHeight})`);
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(`${engine}: routing requests box snaps to whole rows without clipping the next row`, async (t) => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const page = await browser.newPage({ viewport: { width: 1050, height: 760 } });
    page.setDefaultTimeout(5000);
    page.setDefaultNavigationTimeout(60000);
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.route("**/*", serve("zh"));
    t.after(async () => {
      if (process.env.ARTIFACT_DIR) {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.locator(".rt-reqs").screenshot({ path: path.join(process.env.ARTIFACT_DIR, `${engine}-reqs-fit.png`) });
      }
      await browser.close();
    });

    await page.goto("http://magpie.test/?view=routing");
    await page.locator(".rt-reqs .rt-req").first().waitFor();
    await page.waitForTimeout(350);

    // 1. Default 1-column / meta-under viewport (similar to chen's Docker screenshot)
    await assertNoClippedBottomRow(page, `${engine} 1050x760`);

    // 2. Narrow 3-line layout (max760)
    await page.setViewportSize({ width: 700, height: 760 });
    await page.waitForTimeout(350);
    await assertNoClippedBottomRow(page, `${engine} 700x760`);

    // 3. Wide side-by-side layout (min1150) — also check column bottoms stay aligned
    await page.setViewportSize({ width: 1440, height: 920 });
    await page.waitForTimeout(350);
    await assertNoClippedBottomRow(page, `${engine} 1440x920`);
    const aligned = await page.evaluate(() => {
      const reqs = document.querySelector(".rt-reqs").getBoundingClientRect();
      const foot = document.querySelector(".rt-acts-foot").getBoundingClientRect();
      return Math.abs(foot.bottom - reqs.bottom);
    });
    assert(aligned <= 1.5, `${engine} 1440x920: side-by-side columns misaligned by ${aligned}px`);

    // 4. By session grouped view
    await page.locator('.rt-group-by button[data-by="session"]').click();
    await page.locator(".rt-reqs .rt-session").first().waitFor();
    await page.waitForTimeout(350);
    await assertNoClippedBottomRow(page, `${engine} 1440x920 by-session`);

    assert.deepEqual(errors, []);
  });
}
