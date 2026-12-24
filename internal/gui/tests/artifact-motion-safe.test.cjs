// The Motion starter's layers come from db, which everyone its page is shared
// with writes: a layer's name and colour are shown, never run or fetched.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const html = fs.readFileSync(path.resolve(__dirname, "../../artifact/templates/motion.html"), "utf8")
  .replaceAll("{{TITLE_JS}}", '"T"').replaceAll("{{DESC_JS}}", '"D"').replaceAll("{{TITLE}}", "T").replaceAll("{{DESC}}", "D");
const hostile = '<img src="https://page.invalid/t" onerror="window.hits++">';

for (const [name, engine] of [["chromium", chromium], ["webkit", webkit]]) {
  test(`a Motion layer another viewer wrote is text (${name})`, async (t) => {
    const browser = await engine.launch();
    t.after(() => browser.close());
    const page = await browser.newPage();
    const asked = [];
    await page.route("**/*", (r) => {
      if (r.request().url() === "https://page.invalid/") return r.fulfill({ contentType: "text/html", body: html });
      if (!r.request().url().startsWith("https://page.invalid/a/_libs/")) asked.push(r.request().url());   // its own fonts
      return r.abort();
    });
    await page.addInitScript((text) => {
      window.hits = 0;
      const layer = { id: "x", kind: "title", text, color: 'red" onmouseover="window.hits++', start: 0, end: 1, x0: 0, y0: 0, x1: 0, y1: 0, s0: 1, s1: 1, r0: 0, r1: 0, o0: 1, o1: 1 };
      const data = { duration: 4, easing: "cubic", layers: [layer, { ...layer, id: "y", color: 'url("https://page.invalid/c")' }, { ...layer, id: "z", text: "Plain", color: "rgb(1, 2, 3)" }] };
      window.claude = { use: async (what) => (what === "db" ? { doc: () => ({ get: async () => ({ exists: true, data }), set: async () => {} }) } : null) };
    }, hostile);
    await page.goto("https://page.invalid/");
    await page.waitForFunction(() => /Plain/.test(document.getElementById("layers").textContent));
    await page.waitForFunction(() => document.querySelectorAll("#tracks .track-span").length === 3);
    await page.evaluate(() => new Promise((r) => setTimeout(r, 50)));
    const got = await page.evaluate(() => {
      const rows = [...document.querySelectorAll("#layers .layer-item")];
      return {
        hits: window.hits,
        text: rows.map((r) => r.lastElementChild.textContent),
        kinds: [...new Set(rows.flatMap((r) => [...r.querySelectorAll("*")].map((e) => e.tagName)))],
        plain: [rows[2].firstElementChild.style.backgroundColor, document.querySelectorAll("#tracks .track-span")[2].style.backgroundColor],
        size: rows[2].firstElementChild.getBoundingClientRect().width > 0,
      };
    });
    assert.deepEqual(got, { hits: 0, text: [hostile, hostile, "Plain"], kinds: ["SPAN"], plain: ["rgb(1, 2, 3)", "rgb(1, 2, 3)"], size: true });
    assert.deepEqual(asked, []);
  });
}
