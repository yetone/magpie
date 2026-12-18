// public/card.js's microprint (art's micro): the line of small capitals
// along the bottom of the front and the top of the back runs margin to
// margin as whole repeats, evenly set, and never runs off one edge with a
// sliver of a letter showing (cxzlw on Discord). Drawn here on a canvas
// that records what is drawn, with a monospace font of a few widths, since
// each browser and system picks its own
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const src = readFileSync(new URL("./public/card.js", import.meta.url), "utf8");
const win = {};
vm.runInNewContext(src, { window: win, document: { getElementById: () => null, querySelector: () => null } });
const { art } = win.magpieCard;

// a 2D context that draws nothing but keeps its state as a canvas does
// (save, restore); each letter is `ratio` of the font's
// size wide, as a monospace font's are
function canvas(ratio) {
  const runs = [];
  const st = { font: "10px sans-serif", textAlign: "start" };
  const noop = () => {};
  const grad = { addColorStop: noop };
  const kept = [];
  const save = () => kept.push({ ...st }), restore = () => Object.assign(st, kept.pop());
  const x = new Proxy(st, {
    get(t, k) {
      if (k in t) return t[k];
      if (k === "measureText") return (s) => ({ width: Array.from(String(s)).length * ratio * Number(/([\d.]+)px/.exec(t.font)[1]) });
      if (k === "fillText") return (s, px, py) => runs.push({ s: String(s), px, py, font: t.font, align: t.textAlign, w: x.measureText(s).width });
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
const card = (id) => ({ id, no: 3094, name: id, lines: [{ v: "0.1.1", what: "a change" }], since: 1760000000, count: 1 });
const M = 64, W = 1000;

for (const id of ["l", "cxzlw", "wangbingnan728628-netizen", "a".repeat(39)]) {
  for (const ratio of [0.5, 0.6, 0.62]) {
    test(`microprint for ${id.length} letters at ${ratio}em: whole repeats from margin to margin`, () => {
      const one = `MAGPIE CONTRIBUTOR NO.3094 USEMAGPIE.AI/C/${id.toUpperCase()}`;
      const A = art(card(id), words);
      for (const [name, draw] of [["front", (x) => A.front(x)], ["back", (x) => A.back(x)], ["foil front", (x) => A.foil(x, 0)], ["foil back", (x) => A.foil(x, 1)]]) {
        const { x, runs } = canvas(ratio);
        draw(x);
        const mp = runs.filter((r) => /\b5\.4px/.test(r.font));
        assert.ok(mp.length, `${name}: no microprint drawn`);
        for (const r of mp) assert.ok(r.align === "left" || r.align === "start", `${name}: microprint set ${r.align}`);
        const lo = Math.min(...mp.map((r) => r.px)), hi = Math.max(...mp.map((r) => r.px + r.w));
        assert.ok(Math.abs(lo - M) < 0.01, `${name}: starts at ${lo}, not the margin ${M}`);
        assert.ok(Math.abs(hi - (W - M)) < 0.01, `${name}: ends at ${hi}, not the margin ${W - M}`);
        // what is drawn is whole repeats, nothing cut
        const text = mp.map((r) => r.s).join("");
        const unit = one.replace(/ /g, "");
        const n = text.split("·").length;
        assert.equal(text, Array(n).fill(unit).join("·"), `${name}: not whole repeats`);
        // every letter (spaces too) the same distance past the one before it
        const full = Array.from(Array(n).fill(one).join(" · "));
        const em = ratio * 5.4;
        const at = [];
        for (let i = 0, k = 0; i < full.length; i++) if (full[i] !== " ") at.push([i, mp[k++].px]);
        const track = (at.at(-1)[1] - M - at.at(-1)[0] * em) / at.at(-1)[0];
        assert.ok(track >= 0, `${name}: letters squeezed (${track})`);
        assert.ok(track < em, `${name}: letters set more than a letter apart (${track})`);
        for (const [i, px] of at) assert.ok(Math.abs(px - (M + i * (em + track))) < 1e-6, `${name}: letter ${i} off the even spacing`);
      }
    });
  }
}
