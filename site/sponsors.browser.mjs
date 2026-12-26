// The home page's sponsor cards counted as they come on screen, in real
// browsers: Chromium and WebKit, wide and phone, each language. Not a
// *.test.mjs, so CI's `node --test site/*.test.mjs` (no browsers there)
// leaves it out; run it by hand where Playwright is on NODE_PATH:
//   node site/sponsors.browser.mjs
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import assert from "node:assert/strict";
import { LANGS } from "./i18n.js";

const { chromium, webkit } = createRequire(import.meta.url)("playwright");
const pub = new URL("./public/", import.meta.url);
const types = { html: "text/html; charset=utf-8", js: "text/javascript", svg: "image/svg+xml", png: "image/png", woff2: "font/woff2" };
const home = await readFile(new URL("index.html", pub), "utf8");
// what the worker does: the language's strings, then PostHog's snippet at
// the end of the body, left out under Do Not Track (?dnt)
const strings = (dict) => `<script>{ const d = ${JSON.stringify(dict).replaceAll("<", "\\u003c")};
  document.querySelectorAll("[data-i18n]").forEach((e) => { const v = d[e.dataset.i18n]; if (v != null) e.innerHTML = v; }); }</script>`;
const snippet = `<script>window.sent = []; window.posthog = { capture: (e, p) => sent.push([e, p.id, p.where]) };</script>`;
const server = createServer(async (req, res) => {
  const u = new URL(req.url, "http://x");
  const lang = u.pathname.replaceAll("/", "");
  if (!lang || LANGS[lang]) {
    res.writeHead(200, { "content-type": types.html });
    const add = (lang ? strings(LANGS[lang].dict) : "") + (u.searchParams.has("dnt") ? "" : snippet);
    return res.end(home.replace("</body>", () => add + "</body>"));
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
const ids = [...home.matchAll(/class="card" href="\/go\/([^/"]+)\/home"/g)].map((m) => m[1]);
assert.ok(ids.length > 0);

let runs = 0, fails = 0;
async function check(name, f) {
  runs++;
  try { await f(); } catch (e) { fails++; console.log(`FAIL ${name}: ${e.message}`); }
}
const settled = (page) => page.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(ok, 50)))));
// brings `part` of a card's height above the bottom of the screen
const to = (page, id, part) => page.evaluate(([id, part]) => {
  const r = document.querySelector(`.sponsor .card[href="/go/${id}/home"]`).getBoundingClientRect();
  scrollTo({ top: scrollY + r.top + r.height * part - innerHeight, behavior: "instant" });
}, [id, part]);

await Promise.all([["chromium", chromium], ["webkit", webkit]].map(async ([engine, type]) => {
  const browser = await type.launch();
  for (const lang of ["", ...Object.keys(LANGS)]) for (const [width, height] of [[1440, 500], [390, 844]])
    await check(`${engine} ${width} ${lang || "en"}`, async () => {
      const page = await browser.newPage({ viewport: { width, height } });
      try {
        const sent = () => page.evaluate(() => window.sent);
        await page.goto(`${base}/${lang}`, { waitUntil: "load" });
        await page.evaluate(() => document.fonts.ready);
        await settled(page);
        assert.deepEqual(await sent(), [], "counted while below the screen");
        await to(page, ids[0], 0.3);
        await settled(page);
        assert.deepEqual(await sent(), [], "counted with less than half on screen");
        for (const [i, id] of ids.entries()) {
          await to(page, id, 0.8);
          await page.waitForFunction((n) => window.sent.length >= n, i + 1, { timeout: 5000 });
          assert.deepEqual((await sent()).map((s) => s[1]), ids.slice(0, i + 1));
        }
        // back to the top and down again: still once a page view
        await page.evaluate(() => scrollTo({ top: 0, behavior: "instant" }));
        await settled(page);
        await to(page, ids.at(-1), 1);
        await settled(page);
        assert.deepEqual(await sent(), ids.map((id) => ["magpie sponsor shown", id, "home"]));
      } finally { await page.close(); }
    });
  await check(`${engine} do not track`, async () => {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    await page.goto(`${base}/?dnt`, { waitUntil: "load" });
    await to(page, ids.at(-1), 1);
    await settled(page);
    assert.deepEqual(errors, []);
    assert.equal(await page.evaluate(() => typeof window.posthog), "undefined");
    await page.close();
  });
  await browser.close();
}));
server.close();
console.log(`${runs - fails} of ${runs} ok`);
process.exit(fails ? 1 : 0);
