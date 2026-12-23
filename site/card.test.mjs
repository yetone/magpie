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
// the canvases it makes for itself, for the bird and the wing: each keeps the last
// picture put on it, and one that is read back is full of ink
const made = [];
function sheet() {
  const cv = { width: 300, height: 150, put: null };
  let at = [1, 0, 0, 1, 0, 0];
  const x = new Proxy({ canvas: cv }, {
    get(t, k) {
      if (k in t) return t[k];
      if (k === "createImageData") return (width, height) => ({ width, height, data: new Uint8ClampedArray(width * height * 4) });
      if (k === "getImageData") return (_x, _y, width, height) => ({ width, height, data: new Uint8ClampedArray(width * height * 4).fill(255) });
      if (k === "putImageData") return (im) => { cv.put = im; };
      if (k === "createRadialGradient" || k === "createLinearGradient") return () => ({ addColorStop() {} });
      if (k === "getTransform") return () => ({ a: at[0], d: at[3], e: at[4], f: at[5] });
      if (k === "setTransform") return (...v) => { at = v; };
      return () => {};
    },
    set(t, k, v) { t[k] = v; return true; },
  });
  cv.getContext = () => x;
  made.push(cv);
  return cv;
}
vm.runInNewContext(src, { window: win, Path2D: class {}, document: { getElementById: () => null, querySelector: () => null, createElement: sheet } });
const { art, editionOf, tierOf, EDITION } = win.magpieCard;

// a 2D context that draws nothing but keeps its state as a canvas does
// (save, restore, the transform's offset); each letter is `ratio` of the
// font's size wide
function canvas(ratio) {
  const runs = [], drawn = [];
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
        runs.push({ s: String(s), l: tx + left * sc, r: tx + (left + w) * sc, y: ty + py * sc, font: t.font, fill: t.fillStyle });
      };
      if (k === "drawImage") return (im) => drawn.push(im);
      if (k === "canvas") return { width: 1000, height: 631 };
      if (k === "getTransform") return () => ({ a: sc, d: sc, e: tx, f: ty });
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
  return { x, runs, drawn };
}

const words = { role: "Contributor", since: "Since", lang: "en" };
const card = (id, n, extra = {}) => ({ id, no: 3094, name: id, lines: Array.from({ length: n }, (_, i) => ({ v: "0.1." + i, what: "a change to the gateway that is described at some length here" })), since: { v: "0.1.7", t: 1760000000 }, count: n, ...extra });
const W = 1000, H = 631, M = 64;

test("the tiers and editions: night at ten lines, moon at three, snow below", () => {
  assert.equal(editionOf(card("a", 10)), "night");
  assert.equal(editionOf(card("a", 3)), "moon");
  assert.equal(tierOf(card("a", 10)), "black");
  // below three everyone's is the same, whatever their id
  for (const id of ["cxzlw", "vshulcz", "小八", "someone1", "someone2"]) for (const n of [1, 2]) assert.equal(editionOf(card(id, n)), "snow");
});

// the green, red and blue lacquers of 12-23 were turned down: a card is
// black or white, and its lettering and metal are greys or a pale gold,
// never a colour of their own
test("no edition has a colour: black or white, with grey or pale gold on it", () => {
  const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const spread = (c) => Math.max(...c) - Math.min(...c);
  assert.deepEqual(Object.keys(EDITION).sort(), ["moon", "night", "snow"]);
  for (const [ed, K] of Object.entries(EDITION)) {
    for (const c of [rgb(K.sky), rgb(K.paper), K.core]) assert.ok(spread(c) <= 4, `${ed}'s ground has a colour: ${c}`);
    assert.ok(spread(K.lit) <= 4, `${ed}'s ground has a colour: ${K.lit}`);
    for (const c of [K.ink, K.dim, ...K.metal, ...K.plume, ...K.breast].map(rgb)) metal(ed, c);
  }
});
// pale gold on the night card, grey on the others
function metal(ed, c) {
  const spread = Math.max(...c) - Math.min(...c);
  if (ed !== "night") assert.ok(spread <= 10, `${ed}'s metal has a colour: ${c}`);
  else assert.ok(c[0] >= c[1] && c[1] >= c[2] && spread <= 90, `night's gold is another colour: ${c}`);
}

// the bird a front draws: its pixels, of the card at half a pixel a unit.
// Read back, every part of it is full of ink here, so all of its box is
// metal, engraved like the breast
function birdOf(id, n, tilt) {
  const { x, drawn } = canvas(0.5);
  x.scale(0.5, 0.5);
  art(card(id, n), words).front(x, false, tilt);
  const m = drawn.find((d) => d && d.put);
  assert.ok(m, "no bird drawn");
  return m.put.data.slice();
}
const unlike = (a, b) => { let n = 0; for (let i = 0; i < a.length; i += 4) if (Math.abs(a[i] - b[i]) > 12) n++; return n / (a.length / 4); };

test("the bird: metal alone, a person's own, the same each time, and lit as the card leans", () => {
  for (const [ed, n] of [["night", 12], ["moon", 4], ["snow", 1]]) {
    const one = birdOf("someone", n);
    let lo = 255, hi = 0;
    for (let i = 0; i < one.length; i += 4) if (one[i + 3] === 255) {
      metal(ed, [one[i], one[i + 1], one[i + 2]]);
      lo = Math.min(lo, one[i]); hi = Math.max(hi, one[i]);
    }
    assert.ok(lo < 60 && hi > 225, `${ed}'s bird is flat: ${lo}..${hi}`);
    const other = birdOf("someone else", n);
    assert.ok(unlike(one, other) > 0.1, `${ed}: two people's birds are engraved alike: ${unlike(one, other)}`);
    assert.deepEqual(birdOf("someone", n), one, `${ed}: a person's bird isn't the same each time`);
    const leant = birdOf("someone", n, [0.2, -0.1]);
    assert.ok(unlike(one, leant) > 0.2, `${ed}: the light stays as the card leans: ${unlike(one, leant)}`);
  }
});

// the back: the wing in the edition's metal, one for everyone
test("the back: a wing of the edition's metal, the same for everyone", () => {
  for (const [ed, n] of [["night", 12], ["moon", 4], ["snow", 1]]) {
    const wing = (id) => {
      const { x, drawn } = canvas(0.5);
      x.scale(0.5, 0.5);
      art(card(id, n), words).back(x);
      const m = drawn.find((d) => d && d.put);
      assert.ok(m, `${ed}: no wing drawn`);
      return m;
    };
    const one = wing("someone"), d = one.put.data;
    // its pixels let the lacquer through, so they are judged on it
    const on = (i, k) => (d[i + k] * d[i + 3] + EDITION[ed].lit[k] * (255 - d[i + 3])) / 255;
    let lo = 255, hi = 0, bare = 0;
    for (let i = 0; i < d.length; i += 4) {
      if (d[i + 3] === 0) { bare++; continue; }
      const c = [0, 1, 2].map((k) => on(i, k));
      if (Math.max(...c) - Math.min(...c) > 4) metal(ed, c.map(Math.round)); // else the lacquer's own grey
      lo = Math.min(lo, c[0]); hi = Math.max(hi, c[0]);
    }
    assert.ok(hi - lo > (ed === "snow" ? 30 : 60), `${ed}'s wing is dull: ${lo}..${hi}`);
    assert.ok(bare / (d.length / 4) > 0.3, `${ed}'s wing fills the back: ${bare / (d.length / 4)} of it left`);
    assert.equal(wing("someone else"), one, `${ed}: the wing is drawn again for each person`);
  }
});

// the deck draws every card small, thousands of them, and WebKit waits 10 to
// 25ms on its GPU for each when the bird is put pixel by pixel, or the
// lettering filled with a gradient
test("small cards share a picture: many people's write no pixels of their own", () => {
  made.length = 0;
  for (let i = 0; i < 90; i++) for (const side of ["front", "back"]) {
    const { x, drawn, runs } = canvas(0.5);
    x.translate((i % 12) * 163, 0);
    x.scale(0.16, 0.16);
    art(card("person" + i, [12, 4, 1][i % 3]), words)[side](x, true);
    assert.ok(drawn.length, `${side}: nothing drawn`);
    assert.ok(runs.length && runs.every((r) => typeof r.fill === "string"), `${side}: small lettering filled with a gradient, letter by letter`);
  }
  const puts = made.filter((cv) => cv.put).length;
  assert.ok(made.length <= 20, `90 small cards made ${made.length} canvases, ${puts} of them written pixel by pixel`);
});

for (const ed of Object.keys(EDITION)) {
  test(`${ed}: both sides draw, lite too, and the lettering stays inside the margins`, () => {
    const id = "someone", n = { night: 12, moon: 4, snow: 1 }[ed];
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
