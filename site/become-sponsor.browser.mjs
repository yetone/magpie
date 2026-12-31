// The home page's "Become a sponsor", in real browsers: Chromium and WebKit,
// wide and phone, each language, light and dark. It was a bare mailto: link,
// which does nothing on a computer with no mail app; a click now shows the
// address, to copy or to open in one. Not a *.test.mjs, so CI's
// `node --test site/*.test.mjs` (no browsers there) leaves it out; run it by
// hand where Playwright is on NODE_PATH:
//   node site/become-sponsor.browser.mjs [folder for pictures]
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { LANGS } from "./i18n.js";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const shots = process.argv[2];
const pub = new URL("./public/", import.meta.url);
const types = { html: "text/html; charset=utf-8", js: "text/javascript", css: "text/css", svg: "image/svg+xml", png: "image/png", woff2: "font/woff2" };
const home = await readFile(new URL("index.html", pub), "utf8");
const MAIL = "yetoneful@gmail.com";
// what the worker does: the language's strings and attributes
const strings = (dict) => `<script>{ const d = ${JSON.stringify(dict).replaceAll("<", "\\u003c")};
  document.querySelectorAll("[data-i18n]").forEach((e) => { const v = d[e.dataset.i18n]; if (v != null) e.innerHTML = v; });
  document.querySelectorAll("[data-i18n-attr]").forEach((e) => e.dataset.i18nAttr.split(",").forEach((p) => { const i = p.indexOf(":"), v = d[p.slice(i + 1)]; if (v != null) e.setAttribute(p.slice(0, i), v); })); }</script>`;
const server = createServer(async (req, res) => {
  const u = new URL(req.url, "http://x");
  const lang = u.pathname.replaceAll("/", "");
  if (!lang || LANGS[lang]) {
    res.writeHead(200, { "content-type": types.html });
    return res.end(home.replace("</body>", () => (lang ? strings(LANGS[lang].dict) : "") + "</body>"));
  }
  try {
    const body = await readFile(new URL("." + decodeURIComponent(u.pathname), pub));
    res.writeHead(200, { "content-type": types[u.pathname.split(".").pop()] || "application/octet-stream" });
    res.end(body);
  } catch {
    res.writeHead(404);
    res.end();
  }
});
await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
const base = `http://127.0.0.1:${server.address().port}`;

let runs = 0, fails = 0;
async function check(name, f) {
  runs++;
  try { await f(); } catch (e) { fails++; console.log(`FAIL ${name}: ${e.message}`); }
}
const box = "#sponsor-us";
const isOpen = (page) => page.evaluate((s) => document.querySelector(s).open, box);

await Promise.all([["chromium", chromium], ["webkit", webkit]].map(async ([engine, type]) => {
  const browser = await type.launch();
  for (const lang of ["", ...Object.keys(LANGS)]) for (const [width, height] of [[1280, 800], [360, 740]]) for (const colorScheme of ["light", "dark"])
    await check(`${engine} ${width} ${lang || "en"} ${colorScheme}`, async () => {
      const page = await browser.newPage({ viewport: { width, height }, colorScheme });
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));
      try {
        // what Copy puts on the clipboard, without asking for the real one
        await page.addInitScript(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async (s) => { window.copied = s; } } }));
        await page.goto(`${base}/${lang ? lang + "/" : ""}`);
        assert.equal(await isOpen(page), false, "closed until asked for");
        const link = page.locator(".sponsor .more");
        assert.match(await link.getAttribute("href"), /^mailto:/, "still a mail link without scripts");
        await link.click();
        assert.equal(await isOpen(page), true, "a click shows it");
        await page.waitForTimeout(350);
        const seen = await page.evaluate((s) => {
          const d = document.querySelector(s), r = d.getBoundingClientRect(), code = d.querySelector("code");
          return { r: [r.left, r.top, innerWidth - r.right, innerHeight - r.bottom], opacity: getComputedStyle(d).opacity,
            whole: code.scrollWidth <= code.clientWidth, words: [...d.querySelectorAll("h3,p,a,.copy")].map((e) => e.textContent), close: d.querySelector(".x").getAttribute("aria-label"),
            over: d.scrollWidth > d.clientWidth || d.scrollHeight > d.clientHeight };
        }, box);
        assert.equal(seen.opacity, "1");
        assert.ok(seen.r.every((v) => v >= 8), "on the screen: " + seen.r);
        assert.ok(Math.abs(seen.r[0] - seen.r[2]) < 2 && Math.abs(seen.r[1] - seen.r[3]) < 2, "centred: " + seen.r);
        assert.ok(seen.whole, "the address is shown whole");
        assert.ok(!seen.over, "nothing cut off");
        if (lang) {
          const d = LANGS[lang].dict;
          assert.deepEqual(seen.words, [d["sponsor.become"], d["sponsor.write"], d.copy, d["sponsor.mailapp"]]);
          assert.equal(seen.close, d["sponsor.close"]);
        }
        if (shots) await page.screenshot({ path: `${shots}/${engine}-${width}-${lang || "en"}-${colorScheme}.png` });
        await page.locator(box + " .copy").click();
        assert.equal(await page.evaluate(() => window.copied), MAIL);
        assert.equal(await page.locator(box + " .btn").getAttribute("href"), await link.getAttribute("href"));
        // the cross, Escape and a click beside it each close it
        await page.locator(box + " .x").click();
        assert.equal(await isOpen(page), false, "the cross closes it");
        await link.click();
        await page.keyboard.press("Escape");
        assert.equal(await isOpen(page), false, "Escape closes it");
        await link.click();
        await page.waitForTimeout(350);
        await page.mouse.click(5, 5);
        assert.equal(await isOpen(page), false, "a click beside it closes it");
        // magpie's own buttons open the page with it showing
        await page.goto("about:blank");
        await page.goto(`${base}/${lang ? lang + "/" : ""}#become-a-sponsor`);
        assert.equal(await isOpen(page), true, "#become-a-sponsor opens it");
        await page.locator(box + " .x").click();
        await page.waitForFunction(() => location.hash === "");
        assert.deepEqual(errors, []);
      } finally { await page.close(); }
    });
  await browser.close();
}));
server.close();
console.log(`${runs - fails} of ${runs} pass`);
process.exit(fails ? 1 : 0);
