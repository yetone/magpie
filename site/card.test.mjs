// public/card.js's drawing (art): every edition draws both sides, a card
// keeps its edition, and the lettering stays inside the card's margins
// whatever the name and role, with a font of a few widths, since each
// browser and system picks its own. Drawn on a canvas that records what is
// drawn
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const src = readFileSync(new URL("./public/card.js", import.meta.url), "utf8");
const win = {};
vm.runInNewContext(src, { window: win, document: { getElementById: () => null, querySelector: () => null } });
const { art, editionOf, tierOf, EDITION } = win.magpieCard;

// a 2D context that draws nothing but keeps its state as a canvas does
// (save, restore, the transform's offset); each letter is `ratio` of the
// font's size wide
function canvas(ratio) {
  const runs = [];
  const st = { font: "10px sans-serif", textAlign: "start", letterSpacing: "0px" };
  const noop = () => {};
  const grad = { addColorStop: noop };
  const kept = [];
  let tx = 0, ty = 0, sc = 1;
  const save = () => kept.push({ ...st, tx, ty, sc }), restore = () => { const k = kept.pop(); ({ tx, ty, sc } = k); delete k.tx; delete k.ty; delete k.sc; Object.assign(st, k); };
  const width = (s) => Array.from(String(s)).length * ratio * Number(/([\d.]+)px/.exec(st.font)[1]);
  const x = new Proxy(st, {
    get(t, k) {
      if (k in t) return t[k];
      if (k === "measureText") return (s) => ({ width: width(s) });
      if (k === "fillText") return (s, px, py) => {
        const w = width(s);
        const left = t.textAlign === "right" || t.textAlign === "end" ? px - w : t.textAlign === "center" ? px - w / 2 : px;
        runs.push({ s: String(s), l: tx + left * sc, r: tx + (left + w) * sc, y: ty + py * sc, font: t.font });
      };
      if (k === "translate") return (a, b) => { tx += a * sc; ty += b * sc; };
      if (k === "scale") return (a) => { sc *= a; };
      if (k === "createRadialGradient" || k === "createLinearGradient") return () => grad;
      if (k === "save") return save;
      if (k === "restore") return restore;
      if (k === "getImageData") return () => ({ data: new Uint8ClampedArray(4) });
      return noop;
    },
    set(t, k, v) { t[k] = v; return true; },
  });
  return { x, runs };
}

const words = { role: "Contributor", contributor: "Contributor", built: "What I built for magpie", since: "Since", releases: "releases", more: "{n} more", lang: "en" };
const card = (id, n, extra = {}) => ({ id, no: 3094, name: id, lines: Array.from({ length: n }, (_, i) => ({ v: "0.1." + i, what: "a change to the gateway that is described at some length here" })), since: 1760000000, count: n, ...extra });
const W = 1000, H = 631, M = 64;

test("the tiers and editions: night at ten lines, snow at three, a season below", () => {
  assert.equal(editionOf(card("a", 10)), "night");
  assert.equal(editionOf(card("a", 3)), "snow");
  const seasons = new Set();
  for (let i = 0; i < 200; i++) seasons.add(editionOf(card("someone" + i, 1)));
  assert.deepEqual([...seasons].sort(), ["blush", "dusk", "pine", "sand"]);
  // a card keeps its edition: it is the id's, not a draw
  for (const id of ["cxzlw", "vshulcz", "小八"]) assert.equal(editionOf(card(id, 1)), editionOf(card(id, 2)));
  assert.equal(tierOf(card("a", 10)), "black");
});

for (const ed of Object.keys(EDITION)) {
  test(`${ed}: both sides draw, lite too, and the lettering stays inside the margins`, () => {
    let id = "x";
    for (let i = 0; editionOf(card(id, 1)) !== ed && editionOf(card(id, ed === "night" ? 12 : ed === "snow" ? 4 : 1)) !== ed; i++) id = "someone" + i;
    const n = ed === "night" ? 12 : ed === "snow" ? 4 : 1;
    for (const name of [id, "wangbingnan728628-netizen-with-a-very-long-name", "一个很长很长的中文名字一个很长很长的中文名字"]) {
      for (const role of ["Contributor", "Chief Full-Stack Magpie of Every Gateway and Plugin"]) {
        const c = card(id, n, { name });
        const A = art(c, { ...words, role });
        assert.equal(A.edition, ed);
        for (const ratio of [0.5, 0.62, 1]) {
          for (const [side, lite] of [["front", false], ["front", true], ["back", false], ["back", true]]) {
            const { x, runs } = canvas(ratio);
            A[side](x, lite);
            assert.ok(runs.length, `${side}: nothing written`);
            for (const r of runs) {
              assert.ok(r.l >= M - 0.5 && r.r <= W - M + 0.5, `${ed} ${side} at ${ratio}em: "${r.s}" runs ${r.l.toFixed(1)}..${r.r.toFixed(1)}, past the margins`);
              assert.ok(r.y > 0 && r.y < H, `${ed} ${side}: "${r.s}" off the card at ${r.y}`);
            }
          }
        }
      }
    }
  });
}
