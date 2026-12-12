// Run with Node's test runner and Playwright on the module path; see README.md.
// windy on Discord: magpie's window took 2.5 GB and climbing. WebKit keeps
// an animation that is on the document's timeline for good, finished and
// its element gone, and Routing starts thousands a minute, so its web
// process grew by tens of MB a minute. compat.js takes an el.animate() off
// the timeline once it has no effect left: finished with no fill,
// cancelled, or replaced by a later one. One that fills forwards still
// shows its end until it is replaced, a cancel() still undoes it, and one
// still running is left alone.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const compat = fs.readFileSync(path.resolve(__dirname, "../assets/compat.js"), "utf8");
const engines = process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"];

for (const engine of engines) {
  test(`an animation with no effect left leaves the timeline, one that fills keeps its end (${engine})`, async () => {
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    try {
      const page = await browser.newPage();
      await page.setContent("<div id=a></div><div id=b></div><div id=c></div><div id=d></div>");
      await page.addScriptTag({ content: compat });
      const got = await page.evaluate(async () => {
        const [a, b, c, d] = ["a", "b", "c", "d"].map((id) => document.getElementById(id));
        const fade = [{ opacity: 1 }, { opacity: 0 }];
        const kept = a.animate(fade, { duration: 30, fill: "forwards" });
        const gone = b.animate(fade, { duration: 30 });
        const long = c.animate([{ opacity: 1 }, { opacity: 0.5 }], { duration: 60000 });
        const cut = c.animate([{ opacity: 1 }, { opacity: 0.2 }], { duration: 60000 });
        const old = d.animate(fade, { duration: 30, fill: "forwards" });
        await old.finished;
        const next = d.animate([{ opacity: 1 }, { opacity: 0.4 }], { duration: 30, fill: "forwards" });
        cut.cancel();
        await Promise.all([kept.finished, gone.finished, next.finished]);
        await new Promise((ok) => setTimeout(ok, 1300));
        const off = (x) => x.timeline === null;
        const r = {
          gone: off(gone), cut: off(cut), old: off(old), goneState: gone.playState,
          kept: off(kept), keptState: kept.playState, keptAt: getComputedStyle(a).opacity,
          next: off(next), nextAt: getComputedStyle(d).opacity, long: off(long), longState: long.playState,
        };
        kept.cancel();
        r.undone = getComputedStyle(a).opacity;
        long.cancel();
        return r;
      });
      assert.deepEqual(got, {
        gone: true, cut: true, old: true, goneState: "paused",
        kept: false, keptState: "finished", keptAt: "0",
        next: false, nextAt: "0.4", long: false, longState: "running", undone: "1",
      });
    } finally {
      await browser.close();
    }
  });
}
