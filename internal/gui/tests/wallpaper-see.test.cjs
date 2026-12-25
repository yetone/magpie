// Run with Node's test runner and Playwright on the module path; see README.md.
// mirror960896 on X: 「设置里设置背景图感觉没用，设置了喜欢的图片但是被中间的
// 遮罩完全挡住了，设置颜色也没有透明度设置，且用的系统原生颜色选择器」.
// The cards over the page were opaque, so the picture showed only in the
// gaps between them, and the accent's "+" opened the system's colour panel.
// Now, in both engines, every language, 1100 and 420px, with the API faked
// and the look drawn as appearance.go draws it (look-wallpaper.json):
// - with a picture, the cards let it through, and the Background image row
//   has one slider for how much shows; without one, no slider;
// - the slider's keys and a drag show the change at once and save it on
//   the picture's route, and the page takes the server's stylesheet;
// - at the most it lets through, over a white picture on the dark theme
//   and a black one on the light, text reads at 4.5:1 on the page and on
//   a card, and secondary text on a card;
// - under Increase contrast the cards are whole and the slider rests;
// - the accent's own colour is picked in magpie's menu (a grid and a hex
//   field, by mouse and keys), never an <input type=color>.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(process.env.MAGPIE_ASSETS || path.join(__dirname, "../assets"));
const WALL = require("./fixtures/look-wallpaper.json");
const langs = ["en", "zh", "zh-TW", "ja", "de"];
const SLIDER = {
  en: "How much of the picture shows through", zh: "图片透出多少", "zh-TW": "圖片透出多少", ja: "画像の透け具合", de: "Wie stark das Bild durchscheint",
};
const RESTS = {
  en: "Increase contrast keeps the picture faint", zh: "增强对比度时图片保持浅淡", "zh-TW": "增強對比時圖片保持淡淡的",
  ja: "コントラストを上げている間は画像を淡く保ちます", de: "Mit erhöhtem Kontrast bleibt das Bild blass",
};

const svg = (hex) => `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64"><rect width="64" height="64" fill="${hex}"/></svg>`;

function serve(st, log) {
  const settings = () => ({ lang: "en", theme: "dark", searchVendors: [], searchAPIs: [], ...st });
  const look = () => (st.wallpaper ? (st.contrast === "more" ? WALL.more : WALL[st.wallpaperShow || 16]) : "");
  return async (r) => {
    const req = r.request(), url = new URL(req.url());
    const json = (data) => r.fulfill({ json: data });
    if (url.pathname === "/boot.js") {
      const css = look();
      return r.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify({ lang: st.lang || "en", theme: settings().theme, web: false, look: "," + (st.wallpaper || "") })};` + (css ? `(function(){var e=document.createElement("style");e.id="lookCSS";e.textContent=${JSON.stringify(css)};document.head.appendChild(e)})();` : "") });
    }
    if (url.pathname === "/wails/runtime.js") return r.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return json({ agents: [], profiles: [], settings: settings() });
    if (url.pathname === "/api/settings") {
      if (req.method() === "POST") {
        const b = JSON.parse(req.postData());
        log.push(["settings", b]);
        Object.assign(st, { accent: b.accent ?? st.accent, contrast: b.contrast ?? st.contrast });
      }
      return json(settings());
    }
    if (url.pathname === "/api/appearance/css") {
      log.push(["css"]);
      return json({ css: look(), key: "," + (st.wallpaper || "") });
    }
    if (url.pathname === "/api/appearance/wallpaper") {
      if (req.method() === "POST") {
        const b = JSON.parse(req.postData());
        log.push(["wallpaper", b]);
        if (b.show !== undefined) st.wallpaperShow = b.show === 16 ? 0 : b.show;
        else st.wallpaper = b.remove ? 0 : 1700000000000 + log.length;
        return json(settings());
      }
      return r.fulfill({ contentType: "image/svg+xml", body: svg(st.pic || "#ffffff") });
    }
    if (url.pathname === "/api/providers") return json({ providers: [], presets: [], excluded: [], gateway: { running: true, window: true, url: "http://127.0.0.1:3999" } });
    if (url.pathname === "/api/groups") return json({ models: [], groups: [], pools: [] });
    if (url.pathname === "/api/groups/saved") return json({ calls: 12, cost: 2.5, alone: 10, unpriced: 0, daily: [] });
    if (url.pathname === "/api/plugins") return json({ plugins: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname.startsWith("/api/")) return json({});
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    try {
      await r.fulfill({ body: await fs.readFile(file), contentType });
    } catch {
      await r.fulfill({ status: 404, body: "" });
    }
  };
}

async function open(browser, st, width) {
  const ctx = await browser.newContext({ viewport: { width, height: 800 }, reducedMotion: "reduce" });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  page.setDefaultNavigationTimeout(60000);
  const errors = [], log = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("**/*", serve(st, log));
  await page.goto("http://magpie.test/?view=settings");
  await page.locator("#accentPick .swatch").first().waitFor();
  return { ctx, page, errors, log };
}

const shot = async (page, name) => {
  if (!process.env.ARTIFACT_DIR) return;
  await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
  await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, name + ".png") });
};

// a colour as the page computes it, as [r, g, b, a] in 0..255 and 0..1
const colorOf = (page, css) => page.evaluate((css) => {
  const probe = document.createElement("div");
  probe.style.color = css;
  document.querySelector("#wallpaperRow").append(probe);
  const c = getComputedStyle(probe).color;
  probe.remove();
  return c;
}, css).then(parse);
function parse(c) {
  let m = c.match(/^rgba?\(([^)]+)\)/);
  if (m) { const v = m[1].split(/[\s,/]+/).filter(Boolean).map(Number); return [v[0], v[1], v[2], v[3] ?? 1]; }
  m = c.match(/^color\(srgb ([^)]+)\)/);
  if (m) { const v = m[1].split(/[\s/]+/).filter(Boolean).map(Number); return [v[0] * 255, v[1] * 255, v[2] * 255, v[3] ?? 1]; }
  throw new Error("unread colour " + c);
}
const lum = (c) => { const f = (v) => { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }; return 0.2126 * f(c[0]) + 0.7152 * f(c[1]) + 0.0722 * f(c[2]); };
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const over = (top, under) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3]));
const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
const sideways = (page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
const settled = (page) => page.waitForFunction(() => !document.body.style.getPropertyValue("--wall-veil"));
const shows = (log) => log.filter(([k, b]) => k === "wallpaper" && b.show !== undefined).map(([, b]) => b.show);

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  const launch = () => (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));

  test(`${engine}: the picture shows through the cards, and the row sets how much`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1100, 420]) {
        const where = `${lang} ${width}px`;
        // no picture: no slider, and the cards are whole
        {
          const { ctx, page, errors } = await open(browser, { lang }, width);
          await page.locator("#wallpaperPick button").first().waitFor();
          assert.equal(await page.locator("#wallpaperPick .wall-show").count(), 0, `${where}: a slider with no picture`);
          const card = parse(await page.locator("#wallpaperRow").evaluate((e) => getComputedStyle(e.closest(".list")).backgroundColor));
          assert.equal(card[3], 1, `${where}: a card with no picture is whole`);
          const lit = await colorOf(page, "var(--lit-bg, var(--green-soft))");
          assert.equal(lit[3], 1, `${where}: highlight with no picture uses opaque --green-soft`);
          if (width === 1100) {
            await page.locator("#side .sv-side").waitFor();
            const sideCard = parse(await page.locator("#side .sv-side").evaluate((e) => getComputedStyle(e).backgroundColor));
            assert.equal(sideCard[3], 1, `${where}: sidebar savings card with no picture is whole`);
          }
          assert.deepEqual(errors, [], where);
          await ctx.close();
        }
        const st = { lang, wallpaper: 1 };
        const { ctx, page, errors, log } = await open(browser, st, width);
        const slider = page.locator("#wallpaperPick .wall-show");
        await slider.waitFor();
        if (width === 1100 && (lang === "zh" || lang === "en")) await shot(page, `${engine}-wallpaper-${lang}`);
        // the card over the picture lets it through — including the sidebar's Routing savings card (chen on Discord)
        const card = parse(await page.locator("#wallpaperRow").evaluate((e) => getComputedStyle(e.closest(".list")).backgroundColor));
        assert.ok(card[3] > 0.2 && card[3] < 0.6, `${where}: the card lets the picture through: ${card}`);
        // jump/save highlights over a wallpaper use translucent light green (--lit-bg), not opaque --green-soft (chen on Discord)
        const lit = await colorOf(page, "var(--lit-bg, var(--green-soft))");
        assert.ok(lit[3] > 0.15 && lit[3] < 0.4 && lit[1] > lit[0] && lit[1] > lit[2], `${where}: highlight over wallpaper is translucent green: ${lit}`);
        if (width === 1100) {
          await page.locator("#side .sv-side").waitFor();
          const sideCard = parse(await page.locator("#side .sv-side").evaluate((e) => getComputedStyle(e).backgroundColor));
          assert.ok(sideCard[3] > 0.2 && sideCard[3] < 0.6, `${where}: sidebar savings card lets the picture through: ${sideCard}`);
          const sideClose = parse(await page.locator("#side .sv-sidebox > .icon.sv-x").evaluate((e) => getComputedStyle(e).backgroundColor));
          assert.equal(sideClose[3], 1, `${where}: sidebar savings close button stays opaque: ${sideClose}`);
        }
        assert.ok((await page.evaluate(() => getComputedStyle(document.body).backgroundImage)).includes("/api/appearance/wallpaper"), `${where}: the picture is drawn`);
        // one slider, named in the language, at magpie's own, 1.5x wider (138px)
        assert.equal(await slider.getAttribute("role"), "slider");
        assert.equal(await slider.getAttribute("aria-label"), SLIDER[lang], `${where}: the slider's name`);
        assert.equal(await slider.getAttribute("aria-valuenow"), "16");
        assert.equal(await slider.getAttribute("aria-valuemin"), "10");
        assert.equal(await slider.getAttribute("aria-valuemax"), "100");
        const box = await slider.boundingBox();
        assert.ok(box && Math.abs(box.width - 138) <= 1, `${where}: slider width ${box?.width}, want 138px`);
        // it fits: the row doesn't spill, nor the page sideways
        const fits = await page.locator("#wallpaperRow").evaluate((row) => {
          const r = row.getBoundingClientRect();
          return [...row.querySelectorAll("#wallpaperPick > :not([hidden])")].filter((e) => e.type !== "file").every((e) => { const b = e.getBoundingClientRect(); return b.width > 0 && b.left >= r.left - 0.5 && b.right <= r.right + 0.5; });
        });
        assert.ok(fits, `${where}: the row's controls fit it`);
        assert.ok(await sideways(page) <= 0, `${where}: sideways scroll`);

        if (lang === "en" || lang === "zh") {
          // keys: each step is seen and saved, and the page takes the
          // server's stylesheet for it
          await slider.focus();
          await page.keyboard.press("ArrowRight");
          await page.waitForFunction(() => document.getElementById("lookCSS")?.textContent.includes("var(--bg) 80%"));
          await settled(page);
          assert.deepEqual(shows(log), [20], `${where}: saved`);
          assert.equal(await slider.getAttribute("aria-valuenow"), "20");
          await page.keyboard.press("End");
          await page.waitForFunction(() => document.getElementById("lookCSS")?.textContent.includes("var(--bg) 0%"));
          await settled(page);
          assert.deepEqual(shows(log), [20, 100], `${where}: the most is 100 (0% veil)`);
          assert.equal(await slider.getAttribute("aria-valuenow"), "100");
          // a drag shows on the page while it moves, and saves once let go.
          // The percentage stands left of the slider all the while, clear of
          // the slider and of the names before it (chen on Discord)
          const pct = slider.locator(".wall-show-pct");
          assert.equal(await pct.isVisible(), true, `${where}: percentage shown at rest`);
          assert.equal(await pct.textContent(), "100%", where);
          const room = await slider.evaluate((s) => {
            const p = s.querySelector(".wall-show-pct").getBoundingClientRect(), rows = document.querySelector("#wallpaperRow").getBoundingClientRect();
            const hits = [...document.querySelectorAll("#wallpaperRow *")].filter((n) => !s.contains(n) && !n.contains(s) && !n.children.length && n.getClientRects().length).filter((n) => { const b = n.getBoundingClientRect(); return b.width && b.left < p.right && b.right > p.left && b.top < p.bottom && b.bottom > p.top; }).map((n) => n.className || n.textContent);
            return { left: p.right <= s.getBoundingClientRect().left + 1, inRow: p.left >= rows.left - 1, hits };
          });
          assert.deepEqual(room, { left: true, inRow: true, hits: [] }, `${where}: the percentage's place`);
          const rail = await slider.locator(".rail").boundingBox();
          const knob = await slider.locator(".knob").boundingBox();
          await page.mouse.move(knob.x + knob.width / 2, knob.y + knob.height / 2);
          await page.mouse.down();
          await page.mouse.move(rail.x + 1, rail.y + 2, { steps: 4 });
          assert.equal(await pct.isVisible(), true, `${where}: percentage visible while dragging`);
          assert.equal(await pct.textContent(), "10%", `${where}: percentage reflects dragged value`);
          const seen = await page.evaluate(() => document.body.style.getPropertyValue("--wall-veil"));
          assert.match(seen, /var\(--bg\) 90%/, `${where}: dragged to the least, the page shows it at once`);
          assert.deepEqual(shows(log), [20, 100], `${where}: nothing is saved mid-drag`);
          await page.mouse.up();
          assert.equal(await pct.isVisible(), true, `${where}: percentage stays on release`);
          await page.waitForFunction(() => document.getElementById("lookCSS")?.textContent.includes("var(--bg) 90%"));
          await settled(page);
          assert.deepEqual(shows(log), [20, 100, 10], `${where}: saved when let go`);
          assert.equal(await slider.getAttribute("aria-valuenow"), "10");
        }
        assert.deepEqual(errors, [], where);
        await ctx.close();
      }
    }
  });

  test(`${engine}: at the most the picture shows, text still reads at 4.5:1`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const [theme, pic] of [["dark", "#ffffff"], ["light", "#000000"]]) {
      for (const width of [1100, 420]) {
        const where = `${theme} ${width}px`;
        const { ctx, page, errors } = await open(browser, { theme, wallpaper: 1, wallpaperShow: 32, pic }, width);
        await page.locator("#wallpaperPick .wall-show").waitFor();
        await shot(page, `${engine}-wallpaper-most-${theme}-${width}`);
        const [bg, fg, fg2, card] = [await colorOf(page, "var(--bg)"), await colorOf(page, "var(--fg)"), await colorOf(page, "var(--fg-2)"),
          parse(await page.locator("#wallpaperRow").evaluate((e) => getComputedStyle(e.closest(".list")).backgroundColor))];
        assert.ok(card[3] < 1, `${where}: the card lets it through`);
        // the page: the theme's background over the picture, 68% of it
        const ground = [0, 1, 2].map((i) => bg[i] * 0.68 + hex(pic)[i] * 0.32);
        const onCard = over(card, ground);
        const lit = await colorOf(page, "var(--lit-bg, var(--green-soft))");
        assert.ok(lit[3] > 0.15 && lit[3] < 0.4, `${where}: highlight lets the picture through: ${lit}`);
        const onLit = over(lit, onCard);
        for (const [name, ink, under] of [["text on the page", fg, ground], ["text on a card", fg, onCard], ["secondary text on a card", fg2, onCard], ["text on a highlighted row", fg, onLit]]) {
          const r = ratio(over(ink, under), under);
          assert.ok(r >= 4.5, `${where}: ${name} reads at ${r.toFixed(2)}:1`);
        }
        assert.deepEqual(errors, [], where);
        await ctx.close();
      }
    }
  });

  test(`${engine}: Increase contrast keeps the cards whole and the slider at rest`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of langs) {
      const { ctx, page, errors, log } = await open(browser, { lang, wallpaper: 1, wallpaperShow: 100, contrast: "more" }, 1100);
      const slider = page.locator("#wallpaperPick .wall-show");
      await slider.waitFor();
      const card = parse(await page.locator("#wallpaperRow").evaluate((e) => getComputedStyle(e.closest(".list")).backgroundColor));
      assert.equal(card[3], 1, `${lang}: whole cards`);
      const lit = await colorOf(page, "var(--lit-bg, var(--green-soft))");
      assert.equal(lit[3], 1, `${lang}: highlight is whole under Increase contrast`);
      await page.locator("#side .sv-side").waitFor();
      const sideCard = parse(await page.locator("#side .sv-side").evaluate((e) => getComputedStyle(e).backgroundColor));
      assert.equal(sideCard[3], 1, `${lang}: sidebar savings card is whole under Increase contrast`);
      assert.equal(await slider.getAttribute("aria-disabled"), "true");
      assert.equal(await slider.getAttribute("title"), RESTS[lang], `${lang}: why it rests`);
      await slider.click({ force: true });
      await page.keyboard.press("ArrowLeft");
      assert.deepEqual(shows(log), [], `${lang}: a resting slider saves nothing`);
      assert.deepEqual(errors, [], lang);
      await ctx.close();
    }
  });

  test(`${engine}: the accent's own colour is picked in magpie's menu, not the system's`, async (t) => {
    const browser = await launch();
    t.after(() => browser.close());
    for (const lang of langs) {
      for (const width of [1100, 420]) {
        const where = `${lang} ${width}px`;
        const { ctx, page, errors, log } = await open(browser, { lang }, width);
        assert.equal(await page.locator('input[type="color"]').count(), 0, `${where}: a system colour picker`);
        const own = page.locator("#accentPick .swatch.own");
        await own.click();
        const pop = page.locator(".pop.color-pop");
        await pop.waitFor();
        assert.equal(await own.getAttribute("aria-expanded"), "true");
        const box = await pop.boundingBox();
        assert.ok(box.x >= 0 && box.x + box.width <= width, `${where}: the menu fits the window: ${JSON.stringify(box)}`);
        if (width === 1100 && (lang === "zh" || lang === "en")) await shot(page, `${engine}-color-pop-${lang}`);
        const dots = pop.locator(".cp-grid .swatch");
        assert.ok(await dots.count() >= 48, `${where}: a grid of colours`);
        // keys: the first is focused, right and down move, Enter picks
        await page.keyboard.press("ArrowRight");
        await page.keyboard.press("ArrowDown");
        const want = await page.evaluate(() => document.activeElement.style.getPropertyValue("--sw"));
        assert.match(want, /^#[0-9a-f]{6}$/, `${where}: a colour is focused`);
        assert.equal(await dots.nth(1 + (await page.locator(".pop.color-pop .cp-grid").evaluate((g) => +g.style.getPropertyValue("--cols")))).evaluate((b) => b === document.activeElement), true, `${where}: right then down`);
        await page.keyboard.press("Enter");
        await pop.waitFor({ state: "detached" });
        await page.waitForFunction(() => document.querySelector("#accentPick .swatch.own.on"));
        assert.equal(log.filter(([k]) => k === "settings").at(-1)[1].accent, want, `${where}: saved`);
        // Escape shuts it and gives the swatch its focus back
        await page.locator("#accentPick .swatch.own").click();
        await pop.waitFor();
        await page.keyboard.press("Escape");
        await pop.waitFor({ state: "detached" });
        assert.equal(await page.evaluate(() => document.activeElement.matches("#accentPick .swatch.own")), true, `${where}: focus back on the swatch`);
        // a hex of the reader's own: refused until it is a colour
        await page.locator("#accentPick .swatch.own").click();
        const field = pop.locator(".cp-hex input");
        assert.ok((await field.getAttribute("aria-label")).length > 0);
        await field.fill("#12");
        await field.press("Enter");
        assert.equal(await pop.count(), 1, `${where}: half a colour is not picked`);
        assert.equal(await pop.locator(".cp-hex.bad").count(), 1, `${where}: and says so`);
        await field.fill("7c3aed");
        await field.press("Enter");
        await pop.waitFor({ state: "detached" });
        await page.waitForFunction(() => document.querySelector("#accentPick .swatch.own.on")?.style.getPropertyValue("--sw") === "#7c3aed");
        assert.equal(log.filter(([k]) => k === "settings").at(-1)[1].accent, "#7c3aed", `${where}: the typed colour`);
        assert.ok(await sideways(page) <= 0, `${where}: sideways scroll`);
        assert.deepEqual(errors, [], where);
        await ctx.close();
      }
    }
  });
}
