// A contributor's card (cards.js serves the page, its data in #cc-data).
// The front is the house's bird, struck in metal on black or white cotton
// paper, with nothing round it or in its beak. Under it are a name, what magpie
// calls them and their number, and nothing else; the rest of the card is
// left empty. The feathers of its breast are engraved from the
// person's id, so no two are alike. The back is a wing, too large for the
// card, with since when and the card's address under it; what they built
// is the page's own list. The card is black or white and its metal gold,
// platinum or silver, with no other colour (editionOf): snow, silver in
// white, for everyone; moon, platinum in black, for those who built a few
// things; night, gold in black, for those who built the most. It tilts
// under a mouse, the light moving over the metal, turns over on a click,
// and saves as one picture of both sides.
(function () {
  // the house's bird (img/magpie.svg), drawn as a path so it is sharp at
  // any size and needs nothing loaded; its first outline is the whole
  // bird, the ones after it the patches of white
  const BIRD = "M1.49 5.61C1.36 5.78 1.21 6.46 1.2 6.87C1.2 6.91 1.2 7.02 1.2 7.11C1.19 7.44 1.29 8.03 1.4 8.33C1.43 8.42 1.5 8.6 1.53 8.73C1.6 8.93 1.67 9.07 1.86 9.39C2.17 9.93 2.29 10.11 2.34 10.18C2.39 10.23 2.5 10.39 2.6 10.53C2.84 10.88 3.01 11.11 3.18 11.3C3.25 11.37 3.46 11.62 3.64 11.83C3.81 12.06 4.07 12.37 4.22 12.53C4.71 13.1 5.22 13.68 5.41 13.89C5.96 14.48 6.51 15.09 6.67 15.29C6.76 15.41 6.91 15.59 7 15.67C7.28 15.98 7.71 16.51 7.9 16.79C7.95 16.85 7.99 16.91 8.01 16.91C8.05 16.93 8.26 17.24 8.23 17.27C8.21 17.28 8.17 17.25 8.02 17.08C7.94 16.99 7.89 16.93 7.59 16.66C7.52 16.6 7.41 16.48 7.35 16.39C7.22 16.24 6.77 15.75 6.29 15.25C6.17 15.12 6.02 14.96 5.96 14.9C5.9 14.84 5.77 14.7 5.67 14.6C5.56 14.5 5.39 14.31 5.28 14.19C5.16 14.08 4.91 13.8 4.71 13.59C4.52 13.38 4.26 13.1 4.16 12.98C4.05 12.86 3.88 12.68 3.78 12.57C3.54 12.34 3.03 11.8 2.75 11.51C1.89 10.56 0.87 9.65 0.71 9.68C0.63 9.7 0.57 9.82 0.56 10C0.56 10.09 0.56 10.24 0.55 10.34C0.56 10.44 0.55 10.6 0.55 10.68C0.56 10.76 0.56 10.92 0.57 11.03C0.56 11.15 0.6 11.4 0.63 11.61C0.87 12.97 1.41 13.79 2.78 14.92C3.01 15.11 3.28 15.34 3.39 15.42C3.48 15.51 3.64 15.63 3.73 15.69C4.19 16.02 6.45 17.89 6.98 18.39C7.41 18.78 7.48 18.86 7.54 18.95C7.56 19 7.65 19.08 7.72 19.12C7.79 19.16 7.88 19.23 7.92 19.29C7.95 19.33 8.03 19.45 8.11 19.53C8.18 19.62 8.26 19.7 8.26 19.72C8.29 19.74 8.27 19.74 8.21 19.73C8.17 19.71 8.1 19.65 8.06 19.58C8 19.53 7.9 19.44 7.82 19.38C7.74 19.34 7.64 19.26 7.62 19.21C7.59 19.16 7.48 19.05 7.37 18.97C7.26 18.88 6.97 18.63 6.72 18.42C6.03 17.81 4.51 16.65 3.56 16C3.34 15.86 3.03 15.64 2.87 15.52C2.61 15.34 1.55 14.67 0.98 14.33C0.7 14.15 0.6 14.15 0.56 14.29C0.5 14.56 0.76 15.94 0.9 16.13C0.92 16.16 0.97 16.24 1 16.3C1.23 16.86 1.91 17.68 2.65 18.29C2.88 18.47 4.01 19.22 4.64 19.61C6.2 20.55 6.57 20.81 7.37 21.49C8.2 22.19 8.71 22.76 9.3 23.64C9.62 24.09 9.84 24.48 10.29 25.31C10.45 25.61 10.54 25.74 10.59 25.75C10.65 25.76 10.78 25.66 11.01 25.45C11.51 24.99 11.94 24.63 12.3 24.34C12.82 23.95 12.98 23.83 13.06 23.81C13.17 23.78 13.16 23.83 13.01 23.97C12.07 24.82 10.97 26 10.26 26.93C10.09 27.15 9.84 27.49 9.69 27.67C9.55 27.86 9.42 28.03 9.42 28.04C9.42 28.07 9.29 28.27 9.13 28.5C8.61 29.22 7.76 30.72 7.76 30.91C7.76 31.03 7.86 31.01 8.31 30.78C8.97 30.45 9.54 30.24 10.46 29.99C11.63 29.67 12.5 29.63 11.52 29.93C10.52 30.25 9.79 30.67 9.23 31.22C8.84 31.62 8.85 31.65 9.36 31.7C10.15 31.75 10.84 31.92 11.6 32.22C12.79 32.68 13.49 33.13 15.56 34.82C16.45 35.54 17.32 36.19 17.73 36.43C17.89 36.52 18.1 36.65 18.21 36.73C19.13 37.34 21.14 38.12 22.31 38.33C22.46 38.35 22.64 38.38 22.73 38.41C22.81 38.42 22.95 38.43 23.05 38.43C23.12 38.43 23.26 38.45 23.33 38.47C23.51 38.53 25.9 38.53 26.08 38.47C26.14 38.45 26.27 38.43 26.36 38.43C26.45 38.43 26.6 38.42 26.68 38.41C26.77 38.38 26.95 38.35 27.1 38.33C28.26 38.13 30.25 37.37 31.32 36.7C31.48 36.6 31.71 36.46 31.82 36.39C32.11 36.21 33.13 35.44 33.4 35.2C34.17 34.51 35.47 33.05 35.77 32.55C35.81 32.49 35.98 32.23 36.15 31.99C36.3 31.75 36.52 31.43 36.6 31.28C36.69 31.12 36.81 30.91 36.88 30.79C37.09 30.45 37.49 29.63 37.64 29.23C37.72 29.03 37.83 28.78 37.88 28.69C37.98 28.5 38.41 27.18 38.51 26.78C38.88 25.28 39.02 23.77 38.91 22.43C38.88 22.17 38.86 21.89 38.85 21.82C38.84 21.75 38.82 21.57 38.79 21.44C38.64 20.5 38.49 19.93 38.13 19.01C37.93 18.55 37.41 17.48 37.25 17.23C36.99 16.83 36.76 15.87 36.76 15.26C36.76 13.74 37.71 12.75 39.63 12.25C40.13 12.11 41.36 11.88 42.07 11.77C43.42 11.58 43.5 11.56 43.31 11.31C42.9 10.79 40.9 10.01 39.22 9.7C37.92 9.47 38.02 9.51 37.57 9.09C37.01 8.56 36.34 8.05 36.02 7.88C35.94 7.85 35.78 7.76 35.66 7.68C35.09 7.34 34.21 7.06 33.07 6.88C32.64 6.81 31.62 6.88 31 7.01C29.58 7.31 28.33 8.07 27.25 9.25C26.73 9.84 26.1 10.85 25.69 11.74C25.53 12.08 24.84 13.43 24.71 13.66C24.58 13.9 24.46 14.09 24.06 14.7C23.45 15.67 22.11 16.92 20.66 17.89C20.52 17.99 20.23 18.2 19.99 18.37C19.76 18.55 19.39 18.81 19.18 18.97C18.96 19.12 18.66 19.33 18.49 19.44C17.97 19.83 17.17 20.35 17.01 20.45C16.92 20.5 16.75 20.6 16.64 20.68C16.36 20.86 16.11 20.95 15.97 20.93C15.54 20.85 14.87 20.52 14.26 20.18C13.72 19.89 12.65 18.99 12.37 18.61C12.33 18.54 12.19 18.38 12.07 18.24C11.87 18 11.23 17.08 10.95 16.62C10.89 16.53 10.81 16.38 10.76 16.31C10.72 16.24 10.64 16.09 10.59 15.98C10.52 15.88 10.44 15.7 10.39 15.6C10.34 15.51 10.21 15.25 10.11 15.03C10.01 14.82 9.85 14.45 9.75 14.22C9.64 14 9.52 13.74 9.48 13.65C9.41 13.44 9.34 13.31 9.19 12.99C9.12 12.86 9.01 12.62 8.94 12.49C8.87 12.35 8.77 12.14 8.72 12.05C8.67 11.95 8.58 11.79 8.53 11.67C8.34 11.28 8.16 10.98 7.55 10.07C6.37 8.32 4.23 6.45 2.71 5.83C1.99 5.53 1.6 5.47 1.49 5.61ZM34.38 9.65C34.68 9.93 34.44 10.37 34.03 10.31C33.67 10.27 33.58 9.69 33.92 9.55C34.04 9.49 34.27 9.53 34.38 9.65ZM33.08 10.51C33.08 10.76 33.15 10.89 33.44 11.19C33.53 11.29 33.6 11.37 33.58 11.37C33.5 11.37 33.25 11.19 33.17 11.07C33.03 10.87 32.92 10.39 33 10.31C33.06 10.26 33.08 10.3 33.08 10.51ZM39.87 11.05C39.94 11.13 39.53 11.23 39.33 11.19C39.22 11.16 39.13 11.17 39.07 11.2C38.96 11.24 38.24 11.31 38.28 11.26C38.33 11.22 38.75 11.13 38.97 11.12C39.11 11.12 39.28 11.08 39.37 11.05C39.49 11 39.81 11 39.87 11.05ZM28.46 16.76C29.2 16.91 29.64 17.22 29.89 17.75C30.1 18.21 30 18.83 29.61 19.41C29.24 19.94 28.2 20.89 27.57 21.28C26.84 21.72 25.29 22.39 24.22 22.71C23.95 22.79 23.58 22.92 23.41 22.97C22.8 23.18 20.74 23.74 19.62 24.03C18.99 24.19 18.34 24.35 18.16 24.4C17.84 24.48 16.12 24.91 15.33 25.09C14.65 25.25 14.68 25.15 15.78 23.65C16.47 22.73 18.51 20.61 19.36 19.94C20.78 18.82 21.36 18.48 23.16 17.68C23.8 17.39 25.57 16.85 25.87 16.85C25.98 16.85 26.29 16.8 26.55 16.74C26.8 16.68 28.18 16.71 28.46 16.76ZM30.39 20.3C30.43 20.42 30.52 20.59 30.57 20.69C31.69 23.04 33.4 24.66 35.51 25.37C36.09 25.58 36.62 25.7 37.12 25.76C37.73 25.81 37.83 25.88 37.75 26.18C37.73 26.27 37.72 26.4 37.72 26.48C37.72 26.55 37.67 26.82 37.63 27.08C37.33 28.51 36.84 29.86 36.16 31.02C36.06 31.19 35.92 31.44 35.84 31.57C35.65 31.93 35.15 32.61 34.63 33.24C32.64 35.63 29.63 37.34 26.6 37.8C26.44 37.82 26.22 37.86 26.11 37.87C25.84 37.93 23.63 37.93 23.37 37.87C23.26 37.86 23.03 37.82 22.89 37.8C21.07 37.52 19.22 36.75 18.01 35.76C17.65 35.46 16.96 34.75 16.75 34.47C16.28 33.78 16.1 33.03 16.29 32.46C16.49 31.83 16.8 31.57 17.92 31.06C19.13 30.5 19.38 30.38 20.14 30.01C21.43 29.38 23.23 28.37 23.87 27.93C23.95 27.87 24.2 27.71 24.43 27.57C26.3 26.35 27.97 24.65 28.91 22.99C29.38 22.15 29.62 21.63 29.92 20.71C30.16 19.98 30.2 19.93 30.39 20.3Z";

  // which card someone gets, by how much they built: ten lines or more
  // (as many as make magpie call them Chief, cards.js titleOf) night,
  // three or more moon, everyone else snow (the owner asked for three
  // tiers, 12-02; the names are the old finishes', which the deck reads)
  const tierOf = (c) => {
    const n = c.count || (c.lines || []).length;
    return n >= 10 ? "black" : n >= 3 ? "plat" : "gold";
  };
  const editionOf = (c) => ({ black: "night", plat: "moon", gold: "snow" })[tierOf(c)];
  // each edition's colours: the ground, at its lightest (lit) and as it is
  // taken for a flat colour (sky the front's, paper the back's); the metal
  // of its edge and lettering, in shadow, in the open and in the light, and
  // so the bird's two, its plumage and the white of its breast; the
  // lettering and its quieter second; and the card's core, seen at its
  // edge, with the shade a face darkens to as it turns away
  const EDITION = {
    night: { sky: "#131314", paper: "#131314", lit: [21, 21, 22], metal: ["#1c1108", "#b4925c", "#fae8c0"], plume: ["#1a0f06", "#a98753", "#fae6ba"], breast: ["#38270f", "#d8bd88", "#fff7e2"], ink: "#eadcbd", dim: "#9c8d6e", core: [22, 22, 24], shade: "#000" },
    moon: { sky: "#131314", paper: "#131314", lit: [21, 21, 22], metal: ["#0f1011", "#94979b", "#f6f7f8"], plume: ["#040405", "#3b3e42", "#dfe2e6"], breast: ["#1b1d1f", "#c6c9cc", "#ffffff"], ink: "#eceded", dim: "#85888c", core: [22, 22, 24], shade: "#000" },
    snow: { sky: "#f3f2ef", paper: "#f3f2ef", lit: [245, 244, 241], metal: ["#3c3e41", "#a4a7ab", "#fbfbfb"], plume: ["#030304", "#2a2c30", "#d5d8dc"], breast: ["#25272a", "#cdd0d3", "#ffffff"], ink: "#1b1b1c", dim: "#737578", core: [236, 236, 234], shade: "#2c3239" },
  };
  // the ground a card lies on, in a picture of it and on its page: one
  // quiet stone colour for every card, as a card is shown on a counter
  const GROUND = "#e8e6e1";

  // the serif everything is set in (Newsreader, OFL, fonts/), light for the
  // name and number and regular for small text, loaded beside this script;
  // a card drawn before it has come is drawn again once it has (fonts,
  // below). Chinese and Japanese fall to the system's serif
  const SERIF = '"Newsreader", "Songti SC", "STSong", "Noto Serif CJK SC", "Source Han Serif SC", "Noto Serif SC", "Hiragino Mincho ProN", "Yu Mincho", Georgia, serif';
  let fonts = Promise.resolve();
  try {
    const here = document.currentScript && document.currentScript.src;
    if (here && typeof FontFace === "function" && document.fonts) {
      const faces = [["newsreader-light.woff2", "300"], ["newsreader.woff2", "400"]].map(([f, weight]) => new FontFace("Newsreader", `url(${new URL("fonts/" + f, here).href})`, { weight }));
      faces.forEach((f) => document.fonts.add(f));
      // never wait long: a card in the fallback serif beats no card
      fonts = Promise.race([Promise.all(faces.map((f) => f.load().catch(() => null))), new Promise((ok) => setTimeout(ok, 2500))]);
    }
  } catch (e) { /* the system's serif */ }

  const ramp = (a, b, v) => { const t = Math.max(0, Math.min(1, (v - a) / (b - a))); return t * t * (3 - 2 * t); };
  const rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));

  // the room the metal reflects: a large soft lamp over the left shoulder, a
  // strip at the right, a low one at the left, a counter's bounce below, and
  // the dark between them. The lamps' edges are hard and the dark is dark,
  // which is what makes metal look like metal: with soft lamps in a grey
  // room it looked moulded in plastic and sprayed. Kept
  // as a square of brightnesses by which way a point reflects, once for
  // each of three finishes: polished, bright and satin. A tilt only moves
  // where in the square a point looks
  const SPAN = 1.7, SIDE = 224, SCALE = SIDE / (2 * SPAN), FINISH = [0.015, 0.01, 0.05];
  let room = null;
  function lamps() {
    if (room) return room;
    const all = [[1.15, -0.42, -0.62, 0.34, 0.2, 0.06], [0.8, 0.78, -0.12, 0.08, 0.6, 0.03], [0.5, -0.95, 0.35, 0.1, 0.5, 0.05], [0.3, 0.15, 0.9, 0.6, 0.1, 0.06]];
    room = new Float32Array(FINISH.length * SIDE * SIDE);
    FINISH.forEach((f, n) => {
      for (let j = 0; j < SIDE; j++) for (let i = 0; i < SIDE; i++) {
        const u = i / SCALE - SPAN, v = j / SCALE - SPAN;
        let e = 0.05 + 0.5 * (1 - ramp(0, 0.75, dist(u + 0.12, v + 0.2)));
        for (const [k, x, y, w, h, soft] of all) e += k * (1 - ramp(-soft - f, soft + f, Math.abs(u - x) - w)) * (1 - ramp(-soft - f, soft + f, Math.abs(v - y) - h));
        room[(n * SIDE + j) * SIDE + i] = e;
      }
    });
    return room;
  }
  // a metal's colour by how much light it returns, 0 to 2 in 512 steps
  const STEPS = 512;
  const tone = (metal, e) => {
    const [lo, mid, hi] = metal, a = ramp(0.02, 0.46, e), b = ramp(0.42, 1, e), c = 0.75 * ramp(1, 1.5, e);
    return [0, 1, 2].map((i) => { let v = lo[i] + (mid[i] - lo[i]) * a; v += (hi[i] - v) * b; return v + (255 - v) * c; });
  };

  // The bird is a piece of metal of its own, with nothing round it (it stood
  // within the ring of a medal, and looked caged) and nothing in its beak.
  // UNIT is one unit of its drawing in the card's; the box it is struck in
  // starts at LEFT, TOP and is ACROSS by DOWN of them, with room for the
  // shade it throws
  const UNIT = 7.3, LEFT = -4, TOP = 1.5, ACROSS = 52, DOWN = 43, PARTS = BIRD.split(/(?=M)/);
  const dist = (a, b) => Math.sqrt(a * a + b * b); // Math.hypot is many times slower
  const facing = (nx, ny, finish) => {
    const l = (2 * SCALE) / (nx * nx + ny * ny + 1), o = SPAN * SCALE + 0.5;
    return (finish * SIDE + ((ny * l + o) | 0)) * SIDE + ((nx * l + o) | 0);
  };
  // 256 by 256 chances, -1 to 1 and mostly near 0, always the same ones
  let chances = null;
  function grit() {
    if (!chances) { const g = seeded("grit"); chances = Float32Array.from({ length: 65536 }, () => (g() + g() + g()) / 1.5 - 1); }
    return chances;
  }
  // a coat of feathers laid in rows round a point, at r from it and angle
  // an: how high it stands there and how much light gets in. Each row is
  // grow times as far out as the last, with cells feathers to a full turn,
  // so they grow longer and wider as they go. Each leans a little its own
  // way, as a cutter's hand leaves them, and so takes the light by itself:
  // all alike, they looked moulded
  const coat = [0, 1];
  function feathers(r, an, grow, cells, amount, px) {
    const lg = Math.log(grow), at = Math.log(r / 30) / lg, first = Math.floor(at), pitch = r * lg, wide = (2 * Math.PI * r) / cells;
    let d = -1, u = 0, own = 0;
    for (let n = first + 1; n >= first - 1; n--) {
      const a = (an / (2 * Math.PI)) * cells + (n & 1 ? 0.5 : 0), f = 2 * (a - Math.round(a)), v = at - n;
      const tip = Math.sqrt(1 - 0.98 * f * f) * 0.75 + 0.35 * (1 - Math.abs(f));
      if (v <= tip) { d = (tip - v) * pitch; u = f; own = n * 57 + Math.round(a); }
    }
    coat[0] = 0; coat[1] = 1;
    if (d < 0) return coat;
    const g = amount * ramp(1.8 * px, 4 * px, wide), sand = grit(), lean = sand[own & 65535], side = sand[(own + 7919) & 65535];
    coat[0] = g * (0.85 * (1 - Math.exp(-d / 0.7)) - (0.2 + 0.17 * lean) * d + 0.17 * side * u * wide + 0.28 * Math.exp((-u * u * wide * wide) / 1.4));
    coat[1] = 1 - 0.6 * g * Math.exp(-d / 0.45);
    return coat;
  }
  // a map w by h blurred by running means, down and across, twice over
  function* soft(map, w, h, sigma) {
    const r = Math.max(0, Math.round(sigma * 0.87));
    if (!r) return map;
    for (let pass = 0; pass < 4; pass++) {
      const o = new Float32Array(map.length), step = pass & 1 ? 1 : w, line = pass & 1 ? w : 1, n = pass & 1 ? w : h, lines = pass & 1 ? h : w;
      for (let l = 0; l < lines; l++) {
        let sum = 0;
        for (let i = -r; i < n; i++) {
          if (i + r < n) sum += map[l * line + (i + r) * step];
          if (i - r - 1 >= 0) sum -= map[l * line + (i - r - 1) * step];
          if (i >= 0) o[l * line + i * step] = sum / (2 * r + 1);
        }
      }
      map = o;
      yield;
    }
    return map;
  }
  // a map made f times smaller, and one read between its points, at a point
  // of the larger
  function smaller(map, w, h, f) {
    const W = Math.ceil(w / f) + 1, H = Math.ceil(h / f) + 1, o = new Float32Array(W * H);
    for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) o[((j / f) | 0) * W + ((i / f) | 0)] += map[j * w + i] / (f * f);
    return { map: o, w: W, h: H, f };
  }
  function between(map, m, i, j) {
    const x = Math.max(0, Math.min(m.w - 1.001, (i + 0.5) / m.f - 0.5)), y = Math.max(0, Math.min(m.h - 1.001, (j + 0.5) / m.f - 0.5)), a = x | 0, b = y | 0, u = x - a, v = y - b, k = b * m.w + a;
    return (map[k] * (1 - u) + map[k + 1] * u) * (1 - v) + (map[k + m.w] * (1 - u) + map[k + m.w + 1] * u) * v;
  }
  // how a map rises, across and down, a point's worth of q to a unit
  function rise(map, m, q) {
    const gx = new Float32Array(map.length), gy = new Float32Array(map.length), k = q / m.f / 2;
    for (let j = 1; j < m.h - 1; j++) for (let i = 1; i < m.w - 1; i++) { const p = j * m.w + i; gx[p] = (map[p + 1] - map[p - 1]) * k; gy[p] = (map[p + m.w] - map[p - m.w]) * k; }
    return [gx, gy];
  }

  // the bird struck for one size of picture: every point of it, four to a
  // pixel, with where it looks in the room (look), its metal (kind) and how
  // much light it keeps (mul), so that lighting it, as the card tilts, is
  // only looking up. ox, oy is where in its pixel its box starts. It is the
  // same for everyone but for the engraving of its white, which engrave cuts.
  // It takes a while at a large size, so it is made in steps (see made)
  function* strike(kx, ky, ox, oy, white) {
    const w = Math.ceil(ACROSS * UNIT * kx + 1), h = Math.ceil(DOWN * UNIT * ky + 1), nw = 2 * w, nh = 2 * h, N = nw * nh, q = 2 * kx, px = 1 / kx, deg = 180 / Math.PI;
    const masks = [PARTS[0], PARTS[4] + PARTS[5]].map((part) => {
      const cv = document.createElement("canvas");
      cv.width = nw; cv.height = nh;
      const x = cv.getContext("2d", { willReadFrequently: true });
      x.setTransform(UNIT * q, 0, 0, 2 * UNIT * ky, 2 * (ox - LEFT * UNIT * kx), 2 * (oy - TOP * UNIT * ky));
      x.fill(new Path2D(part));
      const d = x.getImageData(0, 0, nw, nh).data, o = new Float32Array(N);
      for (let i = 0; i < N; i++) o[i] = d[i * 4 + 3] / 255;
      return o;
    });
    const [all, pale] = masks;
    yield;
    // its body, rounded: worked out coarsely, being smooth
    const mid = smaller(all, nw, nh, Math.max(1, Math.round(q / 2.4))), far = smaller(all, nw, nh, Math.max(1, Math.round(q))), qm = q / mid.f, qf = q / far.f;
    yield;
    const palem = smaller(pale, nw, nh, mid.f).map, palef = smaller(pale, nw, nh, far.f).map;
    yield;
    const roll = yield* soft(mid.map, mid.w, mid.h, qm), sunk = yield* soft(palem, mid.w, mid.h, 1.5 * qm), body = new Float32Array(mid.map.length), dome = new Float32Array(far.map.length);
    for (let i = 0; i < body.length; i++) body[i] = 1.3 * roll[i] - 1.5 * sunk[i];
    for (const [k, s] of [[4, 2.2], [5, 7], [6, 18]]) { const b = yield* soft(far.map, far.w, far.h, s * qf); for (let i = 0; i < dome.length; i++) dome[i] += k * b[i]; }
    { const b = yield* soft(palef, far.w, far.h, 5 * qf); for (let i = 0; i < dome.length; i++) dome[i] += 3.4 * b[i]; }
    const [bx, by] = rise(body, mid, q), [dx, dy] = rise(dome, far, q);
    yield;
    const under = yield* soft(far.map, far.w, far.h, 4.5 * qf), close = yield* soft(far.map, far.w, far.h, 1.3 * qf);
    yield;
    // its feathers and the white's bright edge, cut finely
    const edge = yield* soft(pale, nw, nh, 0.55 * q), high = new Float32Array(N), keep = new Float32Array(N).fill(1), shown = (pitch) => ramp(1.4 * px, 2.8 * px, pitch);
    const barbs = shown(3.4), fine = shown(2.9);
    for (let j = 0; j < nh; j++, yield) for (let i = 0; i < nw; i++) {
      const k = j * nw + i;
      if (all[k] === 0 && !(i && all[k - 1]) && !(all[k + 1] > 0) && !(j && all[k - nw]) && !(all[k + nw] > 0)) continue;
      const x = (i / 2 + 0.25 - ox) / kx / UNIT + LEFT, y = (j / 2 + 0.25 - oy) / ky / UNIT + TOP, p = edge[k], plain = 1 - ramp(0.1, 0.9, p);
      let e = 3.6 * p * (1 - p), l = 1;
      // the tail: three feathers, each with its quill and barbs
      const tx = 14.5 - x, ty = 24 - y, tr = dist(tx, ty), ta = Math.atan2(ty, tx) * deg, tail = ta > 12 ? ramp(4.5, 9, tr) * ramp(17, 14, x) * plain : 0;
      if (tail > 0) {
        const s = ((ta - (ta > 48 ? 57 : ta > 34.9 ? 41.6 : 27)) / deg) * tr * UNIT, d = (Math.min(Math.abs(ta - 48), Math.abs(ta - 34.9)) / deg) * tr * UNIT;
        const c = 0.5 + 0.5 * Math.cos((2 * Math.PI * (tr * UNIT - 0.9 * Math.abs(s))) / 3.4), g = barbs * tail * ramp(0.6, 2, Math.abs(s));
        e += 0.46 * g * c + tail * (0.9 * Math.exp((-s * s) / 1.2) - 1.6 * Math.exp((-d * d) / 1.7));
        l *= 1 - 0.4 * g * (1 - c);
      }
      // the wing: long feathers fanned from the shoulder, each over the next
      const wx = 33 - x, wy = y - 17, wr = dist(wx, wy), wa = Math.atan2(wy, wx) * deg;
      const wing = wx > 0 && wy > 0 ? ramp(18.5, 21, wa) * (1 - ramp(39, 42.5, wa) * ramp(18.2, 16.4, x)) * ramp(56, 51, wa) * plain * ramp(4.5, 8, wr) : 0;
      if (wing > 0) {
        const t = (wa - 20) / 3.3, f = t - Math.floor(t), wide = (3.3 / deg) * wr * UNIT;
        const c = 0.5 + 0.5 * Math.cos((2 * Math.PI * (wr * UNIT - 0.8 * (f - 0.5) * wide)) / 2.9), g = fine * wing;
        e += wing * 0.3 * wide * (f < 0.86 ? f / 0.86 : (1 - f) / 0.14) + 0.24 * g * c;
        l *= (1 - 0.35 * wing * ramp(0.8, 1, f)) * (1 - 0.25 * g * (1 - c));
      }
      // its head and back: small feathers, growing away from the bill
      const rest = plain * (1 - tail) * (1 - wing) * (1 - ramp(17, 14.5, x) * ramp(23, 20, y)), hx = 38.2 - x, hy = y - 10.6, hr = dist(hx, hy), eye = dist(x - 34.08, y - 9.92) * UNIT;
      if (rest > 0.02 && hr > 3.6) {
        const f = feathers(hr * UNIT, Math.atan2(hy, hx), 1.075, 74, ramp(3.6, 8, hr) * ramp(4, 11, eye) * rest * 0.66, px);
        e += f[0]; l *= f[1];
      }
      // the bill, set into the face, and its two halves
      if (x > 35 && y < 14) {
        const b = x - 37.6 + 0.09 * (y - 10.9) * (y - 10.9), m = (y - 11.15 + 0.05 * (x - 40)) * UNIT, on = ramp(38, 38.8, x);
        e -= 1.1 * Math.exp((-b * b) / 0.05) * ramp(9, 9.8, y) * ramp(13.4, 12.2, y) + 0.7 * on * Math.exp((-m * m) / 0.5);
        l *= (1 - 0.45 * Math.exp((-b * b) / 0.035) * ramp(13.2, 12.2, y)) * (1 - 0.5 * on * Math.exp((-m * m) / 0.45));
      }
      // its eye, a bead of black
      if (eye < 8) l *= 1 - 0.97 * ramp(3.6, 2.6, eye);
      high[k] = e; keep[k] = l;
    }
    // each pixel: four points of the bird, and under it the shade it throws
    // on the card, close and dark, as it is fixed there: a soft wide one
    // made it a sticker
    const at = [], end = [], look = [], kind = [], mul = [], from = [], pic = new Uint8ClampedArray(w * h * 4);
    const thrown = (map, i, j) => (i < 0 || j < 0 || i >= nw || j >= nh ? 0 : between(map, far, i, j));
    for (let j = 0; j < h; j++, yield) for (let i = 0; i < w; i++) {
      const k0 = 2 * j * nw + 2 * i, cover = (all[k0] + all[k0 + 1] + all[k0 + nw] + all[k0 + nw + 1]) / 4;
      const a1 = thrown(under, 2 * i - 2.4 * q, 2 * j - 5 * q), a2 = thrown(close, 2 * i - 0.9 * q, 2 * j - 1.8 * q);
      const shade = 1 - (1 - a1 * (white ? 0.14 : 0.5)) * (1 - a2 * (white ? 0.5 : 0.85)), whole = cover + (1 - cover) * shade;
      if (whole < 0.003) continue;
      pic[(j * w + i) * 4 + 3] = whole * 255;
      if (!(cover > 0)) continue;
      for (let s = 0; s < 4; s++) {
        const k = Math.min(nh - 2, Math.max(1, 2 * j + (s >> 1))) * nw + Math.min(nw - 2, Math.max(1, 2 * i + (s & 1)));
        // on white, its edge is dark where it turns down to the paper: a
        // feather's highlight there ran into the white, and its outline with it
        const turn = white ? 0.12 + 0.88 * ramp(0.5, 0.86, between(close, far, k % nw, (k / nw) | 0)) : 1;
        look.push(0); from.push(k); kind.push(edge[k] > 0.5 ? 1 : 0); mul.push((keep[k] * turn * cover) / 4 / whole);
      }
      at.push(j * w + i); end.push(look.length);
    }
    const m = { w, h, nw, q, px, pic, high, edge, at: Uint32Array.from(at), end: Uint32Array.from(end), look: Uint32Array.from(look), kind: Uint8Array.from(kind), mul: Float32Array.from(mul), from: Uint32Array.from(from), rx: null, ry: null };
    // which way the body turns at each point, which no engraving changes,
    // with the metal's own tooth, a pixel each: a surface without any is
    // plastic's
    m.rx = new Float32Array(m.look.length); m.ry = new Float32Array(m.look.length);
    const skin = [], sand = grit(), TOOTH = 0.034;
    for (let s = 0; s < m.from.length; s++) {
      if (!(s & 8191)) yield;
      const k = m.from[s], i = k % nw, j = (k / nw) | 0;
      const n = ((j >> 1) & 255) * 256 + ((i >> 1) & 255);
      m.rx[s] = between(bx, mid, i, j) + between(dx, far, i, j) + TOOTH * sand[n]; m.ry[s] = between(by, mid, i, j) + between(dy, far, i, j) + TOOTH * sand[65535 - n];
      if (edge[k] > 0.004) skin.push(s);
      else m.look[s] = facing(-m.rx[s] - ((high[k + 1] - high[k - 1]) * q) / 2, -m.ry[s] - ((high[k + nw] - high[k - nw]) * q) / 2, 0);
    }
    const breast = [];
    for (let k = 0; k < N; k++) if (edge[k] > 0.002) breast.push(k);
    m.skin = Uint32Array.from(skin); m.pale = Uint32Array.from(breast);
    m.where = (k) => [((k % nw) / 2 + 0.25 - ox) / kx + LEFT * UNIT, (((k / nw) | 0) / 2 + 0.25 - oy) / ky + TOP * UNIT];
    return m;
  }
  // one person's engraving, cut into the white of the bird's breast and
  // shoulder: its feathers, spreading from the throat, where they spread
  // from, how close their rows are and how wide each is being theirs
  function engrave(m, cut) {
    const look = m.look.slice(), mul = m.mul.slice(), high = m.high.slice(), keep = new Float32Array(high.length).fill(1), { nw, q } = m;
    for (let i = 0; i < m.pale.length; i++) {
      const k = m.pale[i], [px, py] = m.where(k), x = cut.x * UNIT - px, y = py - cut.y * UNIT;
      const f = feathers(dist(x, y), Math.atan2(y, x), cut.grow, cut.cells, 0.5 * m.edge[k], m.px);
      high[k] += f[0]; keep[k] = f[1];
    }
    for (let i = 0; i < m.skin.length; i++) {
      const s = m.skin[i], k = m.from[s];
      look[s] = facing(-m.rx[s] - ((high[k + 1] - high[k - 1]) * q) / 2, -m.ry[s] - ((high[k + nw] - high[k - nw]) * q) / 2, m.kind[s] ? 2 : 0);
      mul[s] *= keep[k];
    }
    return { look, mul };
  }
  function seeded(s) {
    let h = 1779033703 ^ s.length;
    for (let i = 0; i < s.length; i++) { h = Math.imul(h ^ s.charCodeAt(i), 3432918353); h = (h << 13) | (h >>> 19); }
    return function () {
      h = Math.imul(h ^ (h >>> 16), 2246822507); h = Math.imul(h ^ (h >>> 13), 3266489909);
      return ((h ^= h >>> 16) >>> 0) / 4294967296;
    };
  }
  // the engraving, from the person's id: where its feathers spread from, how
  // much each row grows, and how many there are to a turn
  const cutOf = (id) => {
    const r = seeded(id + "/dial"), one = (a) => a[Math.floor(r() * a.length)];
    return { x: one([34.5, 36, 37.5, 39]), y: one([2, 4.5, 7, 9]), grow: one([1.036, 1.04, 1.045, 1.05]), cells: one([116, 126, 136, 148]) };
  };
  // what is slow to make and used again, kept up to so many pixels of it,
  // the longest unused let go first. make is a generator, so it can be made
  // a little at a time: null, if it isn't done by until
  const store = (most) => ({ all: new Map(), most, area: 0 });
  function made(kept, key, area, make, until) {
    let o = kept.all.get(key);
    if (o) kept.all.delete(key);
    else { o = { area, work: make(), it: null }; kept.area += area; }
    kept.all.set(key, o);
    for (const [k, old] of kept.all) {
      if (kept.area <= kept.most || old === o) break;
      kept.all.delete(k); kept.area -= old.area;
    }
    while (o.work) {
      const r = o.work.next();
      if (r.done) { o.it = r.value; o.work = null; } else if (until !== undefined && performance.now() >= until) return null;
    }
    return o.it;
  }
  // the bird in each size it was struck in, and the one lit last with its
  // picture: a card's page lights the same one again and again
  const blanks = store(2.5e6);
  let struck = null;
  const blankOf = (white, kx, ky, ox, oy, until) => made(blanks, [kx, ky, ox, oy, white].join(" "), ACROSS * DOWN * UNIT * UNIT * kx * ky, () => strike(kx, ky, ox, oy, white), until);
  // where the bird's box goes, on the picture's own pixels, so nothing is
  // drawn twice, to a 64th of one, or the last digits of where the card
  // stands would have the same bird struck again. Its body's middle is over
  // the name's
  const SEAT = [500 - 23.2 * UNIT + LEFT * UNIT, 84 - 5.5 * UNIT + TOP * UNIT];
  function seat(kx, ky, e, f) {
    const left = e + SEAT[0] * kx, top = f + SEAT[1] * ky, px = Math.floor(left), py = Math.floor(top);
    return [px, py, Math.round((left - px) * 64) / 64, Math.round((top - py) * 64) / 64];
  }
  // a canvas's scale as it was set: Chromium keeps it as a 32-bit float, and
  // 1.024 read back as 1.02400005 would have it all made again
  const scaleOf = (m) => [m.a, m.d].map((v) => Math.round(v * 1e6) / 1e6);
  // for the deck, which can't wait in the middle of a frame: true once what
  // a card of this edition drawn k to a unit needs is made, going on with it
  // until then
  function prepare(edition, k, until) {
    const K = EDITION[edition], at = seat(k, k, 0, 0);
    return !!blankOf(K.lit[0] > 128, k, k, at[2], at[3], until) && !!wing(edition, K, k, k, until);
  }
  function bird(id, cut, K, kx, ky, ox, oy, tilt) {
    const white = K.lit[0] > 128, key = [id, kx, ky, ox, oy, K.metal].join(" ");
    if (!struck || struck.key !== key) {
      const m = blankOf(white, kx, ky, ox, oy);
      const cv = document.createElement("canvas");
      cv.width = m.w; cv.height = m.h;
      const x = cv.getContext("2d"), im = x.createImageData(m.w, m.h);
      im.data.set(m.pic);
      // the tones of its two metals, the plumage's and then the white's
      const tones = new Float32Array(STEPS * 2 * 3), dark = K.plume.map(rgb), pale = K.breast.map(rgb);
      for (let i = 0; i < STEPS; i++) { tones.set(tone(dark, i / (STEPS / 2)), i * 3); tones.set(tone(pale, i / (STEPS / 2)), (STEPS + i) * 3); }
      struck = { key, m, cv, x, im, tones, ...engrave(m, cut) };
    }
    const { m, cv, x, im, tones, look, mul } = struck, E = lamps(), d = im.data, { at, end, kind } = m;
    const shift = Math.round(tilt[1] * SCALE) * SIDE + Math.round(tilt[0] * SCALE), gain = [1.15, 1.1], add = [0.02, 0.1], lo = [0, STEPS];
    for (let p = 0, s = 0; p < at.length; p++) {
      let r = 0, g = 0, b = 0;
      for (const n = end[p]; s < n; s++) {
        const c = kind[s], e = E[look[s] + shift] * gain[c] + add[c], t = (lo[c] + (e >= 1.99 ? STEPS - 1 : (e * (STEPS / 2)) | 0)) * 3, k = mul[s];
        r += tones[t] * k; g += tones[t + 1] * k; b += tones[t + 2] * k;
      }
      const o = at[p] * 4;
      d[o] = r; d[o + 1] = g; d[o + 2] = b;
    }
    x.putImageData(im, 0, 0);
    return cv;
  }

  // The back is a wing, larger than the card, lying on its paper: three
  // rows of feathers fanned from a point past its top right corner. A vane
  // is lit as satin is, by which way its barbs run, so one side of a
  // feather shines and the other falls away. Kept for each size and edition,
  // and made in steps, as the bird is
  const HUB = [1120, -300], WING = [
    { reach: 1040, fall: -3.6, step: 6.6, tip: 105, barb: 4.6, quill: 2.1 },
    { reach: 690, fall: -1.9, step: 7.2, tip: 74, barb: 4.2, quill: 1.7 },
    { reach: 500, fall: -0.9, step: 8.2, tip: 56, barb: 3.8, quill: 1.4 },
  ];
  const wings = store(14e6);
  const wing = (edition, K, kx, ky, until) => made(wings, [edition, kx, ky].join(" "), 631e3 * kx * ky, () => spread(K, kx, ky), until);
  function* spread(K, kx, ky) {
    const w = Math.ceil(1000 * kx), h = Math.ceil(631 * ky), px = 1 / kx, deg = Math.PI / 180, white = K.lit[0] > 128, tones = Array.from({ length: 256 }, (_, i) => tone(K.plume.map(rgb), i / 200));
    const cv = document.createElement("canvas");
    cv.width = w; cv.height = h;
    const y = cv.getContext("2d"), im = y.createImageData(w, h), D = im.data;
    // halfway between the light, over the left shoulder, and the eye
    const LX = -0.5, LY = -0.42, LZ = 0.757;
    // each feather's own: its length, the set of its barbs and its tilt
    const each = WING.map((R, q) => Array.from({ length: 40 }, (_, n) => [R.reach + R.fall * n * R.step + 10 * Math.sin(n * 2.4 + q), 1 + 0.12 * Math.sin(n * 1.7 + q), 0.3 + 0.1 * Math.sin(n * 3.1 + 2 * q)]));
    const sand = grit();
    // its two distances are written out: with dist() in here, WebKit drew the
    // first wing six times slower on about half the loads of the deck
    for (let j = 0; j < h; j++, yield) for (let i = 0; i < w; i++) {
      const cx = (i + 0.5) / kx, cy = (j + 0.5) / ky, X = cx - HUB[0], Y = cy - HUB[1], r = Math.sqrt(X * X + Y * Y);
      if (r > 1190) continue;
      const an = Math.atan2(Y, X), a0 = 180 - an / deg + 11 * (r / 1000) * (r / 1000);
      // glow is the light it gives back, dark the shade on the paper, over
      // how far off the nearest feather lying above is, left what is still
      // to be seen through the edges of those above
      let glow = 0, dark = 0, over = 1e3, left = 1;
      for (let q = WING.length - 1; q >= 0 && left > 0.01; q--) {
        const R = WING[q];
        if (r > R.reach + 90) continue;
        const near = Math.floor(a0 / R.step + 0.45), half = 0.8 * R.step * deg * r;
        for (let n = near + 1; n >= Math.max(0, near - 1) && left > 0.01; n--) {
          const [reach, set, tilt] = each[q][n];
          // its outline: straight sided, then a leaning round end. e is how
          // far within it this point is, past it when less than nothing
          const s = (a0 - n * R.step) * deg * r, back = reach - r, p = Math.max(0, 1 - back / R.tip), v0 = s / half - 0.16 * Math.min(1.3, p), pp = p > 0 ? Math.pow(p, 1.1) : 0, F = v0 * v0 + p * pp;
          const sx = (2 * v0) / half, sy = (2.1 * pp) / R.tip, slope = Math.sqrt(sx * sx + sy * sy), e = Math.min((1 - Math.abs(v0)) * half, (1 - F) / Math.max(slope, 1e-4));
          if (e <= 0) { over = Math.min(over, -e); continue; }
          const sg = s < 0 ? -1 : 1, av = Math.min(1, Math.abs(v0) / Math.sqrt(Math.max(0.05, 1 - p * pp))), th = an + sg * (0.62 - 0.22 * av) * set, fall = tilt - 0.62 * av;
          const dot = (Math.cos(th) * LX + Math.sin(th) * LY + fall * LZ) / Math.sqrt(1 + fall * fall), flat = 1 - Math.min(1, dot * dot), flat3 = flat * flat * flat, sheen = flat3 * flat3 * flat3;
          // each barb takes the light a little differently from the next
          const at = (r - 1.25 * Math.abs(s) + 9 * av * av) / R.barb, of = Math.round(at), own = 1 + 0.55 * sand[(of + 911 * n + 4001 * q + (s < 0 ? 0 : 20011)) & 65535];
          const comb = own * (1 - ramp(2 * px, 4 * px, R.barb) * 0.24 * (1 - Math.cos(2 * Math.PI * at)));
          const thick = R.quill * (0.35 + 0.65 * Math.min(1, back / 300)), quill = ramp(thick + px, thick - 0.2, Math.abs(s)) * ramp(2, 26, back), cast = 0.75 * Math.exp(-over / 16) + 0.25 * Math.exp(-over / 4);
          const g = ((0.1 + 0.9 * sheen) * comb * (1 - 0.75 * Math.exp((thick - Math.abs(s)) / 2.4)) * (1 - quill) + quill * (s < 0 ? 0.95 : 0.35) + 0.5 * Math.exp(-(((e - 1.1) / 0.8) ** 2)) * (sheen + 0.15)) * (1 - 0.85 * cast);
          const on = left * Math.min(1, e / (1.3 * px));
          glow += on * g; dark += on * (0.3 + 0.45 * cast); left -= on; over = Math.min(over, 0.5);
        }
      }
      if (left === 1 && over > 90) continue;
      if (left > 0.01) dark += left * (left < 1 ? 0.6 : 0.55 * Math.exp(-over / 15) + 0.2 * Math.exp(-over / 4));
      const on = 1 - left, beam = 0.2 + 0.8 * Math.exp(-(((cx * 0.55 + cy * 0.83 - 430) / 260) ** 2)), o = (j * w + i) * 4;
      if (white) {
        // pearl: greyer where it turns from the light, whiter where it meets it
        const v = on * 0.13 + (dark - on * 0.3) * 0.2 - Math.min(1, glow) * (0.09 + 0.1 * beam);
        if (v >= 0) { D[o] = 66; D[o + 1] = 67; D[o + 2] = 72; D[o + 3] = 255 * v; } else { D[o] = D[o + 1] = D[o + 2] = 255; D[o + 3] = -1500 * v; }
      } else {
        const l = Math.min(1, glow) * beam, t = tones[Math.min(255, (l * 200) | 0)], k = Math.min(1, l * 1.6) * 0.82, r1 = t[0] * k, g1 = t[1] * k, b1 = t[2] * k, a = Math.max(dark, r1 / 255);
        if (a > 0.004) { D[o] = r1 / a; D[o + 1] = g1 / a; D[o + 2] = b1 / a; D[o + 3] = 255 * a; }
      }
    }
    y.putImageData(im, 0, 0);
    return cv;
  }

  // a side of a small card (lite) without its lettering, kept as a picture:
  // one for each edition, its bird too small for an engraving to tell
  // anyone apart. The deck draws thousands of these, and WebKit waits 10 to
  // 25ms on its GPU for each when the bird's pixels are put, or a letter
  // filled with a gradient (see foil), card by card; so it takes under one.
  // x is where the card goes; paint draws it
  const plates = new Map();
  function plate(x, face, paint) {
    const m = x.getTransform(), px = Math.floor(m.e), py = Math.floor(m.f), ox = Math.round((m.e - px) * 64) / 64, oy = Math.round((m.f - py) * 64) / 64;
    const key = [face, m.a, m.d, ox, oy].join(" ");
    let cv = plates.get(key);
    if (!cv) {
      cv = document.createElement("canvas");
      cv.width = Math.ceil(1000 * m.a + ox) + 1; cv.height = Math.ceil(631 * m.d + oy) + 1;
      const y = cv.getContext("2d");
      y.setTransform(m.a, 0, 0, m.d, ox, oy);
      paint(y);
      if (plates.size > 11) plates.delete(plates.keys().next().value);
      plates.set(key, cv);
    }
    x.save();
    x.setTransform(1, 0, 0, 1, 0, 0);
    x.drawImage(cv, px, py);
    x.restore();
  }

  // what the card is made of: heavy cotton paper, its tooth and fibres lit
  // low from the upper left. A tile of that light and shade, laid over the
  // ground pixel for pixel. The ground was a smooth fall from light to dark,
  // with nothing to say what it was, and looked like plastic
  const stocks = [];
  function stock(white) {
    if (stocks[+white]) return stocks[+white];
    const n = 320, g = seeded("cotton"), high = new Float32Array(n * n);
    // its lumps, of three sizes, as running means of chance, meeting
    // themselves at the tile's edges
    for (const [r, much] of [[1, 0.85], [2, 0.4], [4, 0.22]]) {
      let map = Float32Array.from({ length: n * n }, () => g() - 0.5), sum = 0;
      for (let pass = 0; pass < 6; pass++) {
        const o = new Float32Array(n * n), step = pass & 1 ? 1 : n, line = pass & 1 ? n : 1;
        for (let l = 0; l < n; l++) {
          let v = 0;
          for (let i = -r; i <= r; i++) v += map[l * line + ((i + n) % n) * step];
          for (let i = 0; i < n; i++) { o[l * line + i * step] = v; v += map[l * line + ((i + r + 1) % n) * step] - map[l * line + ((i - r + n) % n) * step]; }
        }
        map = o;
      }
      for (const v of map) sum += v * v;
      for (let i = 0, k = much / Math.sqrt(sum / map.length); i < map.length; i++) high[i] += k * map[i];
    }
    for (let f = 0; f < 900; f++) {
      const up = (g() < 0.6 ? 1 : -1) * (0.25 + 0.4 * g()), bend = (g() - 0.5) * 0.12;
      let x = g() * n, y = g() * n, an = g() * 2 * Math.PI;
      for (let l = 10 + g() * 30; l > 0; l--) { high[(y | 0) * n + (x | 0)] += up; x = (x + Math.cos(an) + n) % n; y = (y + Math.sin(an) + n) % n; an += bend; }
    }
    const cv = document.createElement("canvas");
    cv.width = cv.height = n;
    const x = cv.getContext("2d"), im = x.createImageData(n, n);
    for (let j = 0; j < n; j++) for (let i = 0; i < n; i++) {
      const row = j * n, up = ((j + n - 1) % n) * n, down = ((j + 1) % n) * n, k = (row + i) * 4;
      const v = 0.6 * (high[row + ((i + 1) % n)] - high[row + ((i + n - 1) % n)]) + 0.8 * (high[down + i] - high[up + i]);
      im.data.fill(v > 0 ? 255 : 0, k, k + 3);
      im.data[k + 3] = Math.min(40, Math.abs(v) * (white ? (v > 0 ? 22 : 3.4) : v > 0 ? 2.2 : 13));
    }
    x.putImageData(im, 0, 0);
    return (stocks[+white] = cv);
  }

  // the card's drawing: this page's two sides, its link preview and saved
  // picture, and every card in the deck (/cards, deck.js), which draws
  // each one with this. lite is for a card drawn small: no finer than it
  // can show
  function art(c, w) {
    // the card in its own units; a canvas is these times its scale
    const W = 1000, H = 631, R = 38, M = 64, EDGE = 3;
    const tier = tierOf(c), edition = editionOf(c), K = EDITION[edition];
    const no = String(c.no).padStart(4, "0");

    function round(x, px, py, pw, ph, r) {
      x.beginPath();
      x.moveTo(px + r, py);
      x.arcTo(px + pw, py, px + pw, py + ph, r);
      x.arcTo(px + pw, py + ph, px, py + ph, r);
      x.arcTo(px, py + ph, px, py, r);
      x.arcTo(px, py, px + pw, py, r);
      x.closePath();
    }

    const cut = cutOf(c.id);
    const metal = K.metal.map(rgb), white = K.lit[0] > 128;
    const css = (v) => `rgb(${v.map((n) => Math.round(n)).join(",")})`;

    const type = (size, weight) => `${weight || 400} ${size}px ${SERIF}`;
    const CJK = /[　-鿿＀-￯]/;
    function fit(x, s, max) {
      s = String(s || "");
      if (x.measureText(s).width <= max) return s;
      const a = Array.from(s);
      while (a.length > 1 && x.measureText(a.join("") + "…").width > max) a.pop();
      return a.join("").trimEnd() + "…";
    }
    // a line centred on cx with its letters gap apart, each pair as close
    // as the face sets it (kerning); one that won't fit so is set close, and
    // shortened if it still won't. A 1 stands in as wide a square as the
    // other figures, so it is drawn in a little
    function centre(x, s, cx, py, gap, max) {
      const a = Array.from(String(s || "")), ws = a.map((ch) => x.measureText(ch).width);
      let run = "", in1 = 0, out = 0;
      const at = a.map((ch, i) => {
        run += ch;
        if (ch === "1") in1 += ws[i] * 0.095;
        if (i) out += typeof gap === "function" ? gap(a[i - 1], ch) : gap;
        const px = x.measureText(run).width - ws[i] + out - in1;
        if (ch === "1") in1 += ws[i] * 0.065;
        return px;
      });
      const all = a.length ? at[a.length - 1] + ws[a.length - 1] - (a[a.length - 1] === "1" ? ws[a.length - 1] * 0.065 : 0) : 0;
      if (all > max) {
        x.textAlign = "center";
        x.fillText(fit(x, a.join(""), max), cx, py);
        x.textAlign = "left";
      } else a.forEach((ch, i) => x.fillText(ch, cx - all / 2 + at[i], py));
    }

    // since when, the whole day, year first: "10/26" read as October 26th
    // (erlinerd)
    const since = c.since ? [w.since, c.since.v, c.since.t && new Date(c.since.t * 1000).toISOString().slice(0, 10).replace(/-/g, ".")].filter(Boolean).join("  ") : "";
    // the name, centred, as large as it fits; one all in Chinese or Japanese
    // is set a size down and further apart, as its characters fill their
    // squares
    function name(x, py, size, max) {
      const square = Array.from(c.name).every((ch) => CJK.test(ch));
      if (square) size = Math.round(size * 0.82);
      const gap = () => size * (square ? 0.2 : 0.03);
      x.font = type(size, 300);
      while (size > 28 && x.measureText(c.name).width + gap() * (c.name.length - 1) > max) { size -= 2; x.font = type(size, 300); }
      centre(x, c.name, W / 2, py, gap(), max);
    }

    // the card itself: its metal edge, a polished chamfer whose brightness
    // runs along it, and within that its ground, lit from the upper left.
    // The edge lies under the ground, so nothing black shows past it
    function blank(x, lite, tilt) {
      const e = x.createLinearGradient(0, 0, 834, -500);
      for (let i = 0; i <= 12; i++) e.addColorStop(i / 12, css(tone(metal, 0.3 + 0.55 * (0.5 + 0.5 * Math.sin((i / 12) * 9.6 + 0.6 + tilt[0] * 6)))));
      round(x, 0, 0, W, H, R);
      x.fillStyle = e;
      x.fill();
      round(x, EDGE, EDGE, W - 2 * EDGE, H - 2 * EDGE, R - EDGE);
      x.clip();
      x.save();
      x.translate(420, 120);
      x.scale(900, 640);
      const g = x.createRadialGradient(0, 0, 0, 0, 0, 1.15);
      for (let i = 0; i <= 10; i++) {
        const f = 1 - ramp(0, 1, i / 10);
        g.addColorStop(i / 10, css(K.lit.map((v) => Math.min(255, v * (white ? 0.965 + 0.035 * f : 0.7 + 0.42 * f)))));
      }
      x.fillStyle = g;
      x.fillRect(-1, -1, 3, 3);
      x.restore();
      if (!lite) {
        // its lumps are a few pixels wide at any size, so on a smaller
        // drawing, where they would run into each other, they are fainter
        x.save();
        x.globalAlpha = Math.min(1, x.getTransform().a / 1.1);
        x.setTransform(1, 0, 0, 1, 0, 0);
        x.fillStyle = x.createPattern(stock(white), "repeat");
        x.fillRect(0, 0, x.canvas.width, x.canvas.height);
        x.restore();
      }
      x.textBaseline = "alphabetic";
      x.textAlign = "left";
    }

    // the lettering's ink on the front: on white, the ink; on black, the
    // metal, the light running over it
    function foil(x, tilt, lite) {
      if (white) return K.ink;
      if (lite) return css(tone(metal, 0.79));
      const g = x.createLinearGradient(130, 350, 726, 1095);
      for (let i = 0; i <= 10; i++) g.addColorStop(i / 10, css(tone(metal, 0.6 + 0.42 * (0.5 + 0.5 * Math.sin((i / 10) * 7.2 + 2.6 + tilt[0] * 5 + tilt[1] * 3)))));
      return g;
    }

    // the lettering is pressed into the paper: the edge over it is in the
    // shade, the one under it in the light
    function press(x, say) {
      for (const [d, ink] of white ? [[1.1, "#fff"]] : [[-0.9, "rgba(0,0,0,.75)"], [0.9, "rgba(255,255,255,.13)"]]) {
        x.save();
        x.translate(0.6 * d, d);
        x.fillStyle = ink;
        say();
        x.restore();
      }
    }

    // the front without its lettering: the bird on the paper
    function set(x, lite, tilt) {
      blank(x, lite, tilt);
      const m = x.getTransform(), [kx, ky] = scaleOf(m), [px, py, ox, oy] = seat(kx, ky, m.e, m.f);
      const pic = bird(lite ? "" : c.id, lite ? cutOf("") : cut, K, kx, ky, ox, oy, tilt);
      x.save();
      x.setTransform(1, 0, 0, 1, 0, 0);
      x.drawImage(pic, px, py);
      x.restore();
    }

    function front(x, lite, turn) {
      const tilt = (turn || [0, 0]).map((v) => Math.max(-0.6, Math.min(0.6, v))), cx = W / 2;
      x.save();
      if (lite) plate(x, edition, (y) => set(y, true, [0, 0]));
      else set(x, false, tilt);
      x.textBaseline = "alphabetic";
      x.textAlign = "left";
      // the person: foil a hair off the black, printed on the white
      const say = () => {
        name(x, 450, 62, 720);
        if (w.role) {
          const cjk = CJK.test(w.role);
          x.font = type(cjk ? 19 : 15);
          // Chinese stands apart, a Latin word within it stays a word
          const apart = (l, r) => (CJK.test(l) || CJK.test(r) ? 7.5 : 1);
          centre(x, cjk ? w.role : w.role.toUpperCase(), cx, 497, cjk ? apart : 4.6, 760);
        }
        x.font = type(15.5);
        centre(x, "No. " + no, cx, H - 50, 2.6, 300);
      };
      if (!lite) press(x, say);
      x.fillStyle = foil(x, tilt, lite);
      say();
      x.restore();
    }

    // the back: the wing, and since when and where it is found
    function lined(x, lite) {
      blank(x, lite, [0, 0]);
      const m = x.getTransform(), pic = wing(edition, K, ...scaleOf(m));
      x.save();
      x.setTransform(1, 0, 0, 1, 0, 0);
      x.drawImage(pic, Math.round(m.e), Math.round(m.f));
      x.restore();
    }
    function back(x, lite) {
      x.save();
      if (lite) plate(x, edition + " back", (y) => lined(y, true));
      else lined(x, false);
      x.textBaseline = "alphabetic";
      x.textAlign = "left";
      x.fillStyle = foil(x, [0, 0], lite);
      x.font = type(17);
      centre(x, since, W / 2, H - 84, 2.2, W - 2 * M);
      x.fillStyle = K.dim;
      x.font = type(15);
      centre(x, "usemagpie.ai/c/" + c.id, W / 2, H - 50, 0.8, W - 2 * M);
      x.restore();
    }

    // the ground the card lies on in a picture of it, the link preview's
    // and the saved one alike
    function lay(x, gw, gh) {
      x.fillStyle = GROUND;
      x.fillRect(0, 0, gw, gh);
    }
    return { W, H, R, front, back, lay, round, tier, edition, K };
  }

  window.magpieCard = { art, prepare, tierOf, editionOf, EDITION, GROUND, fonts };

  const data = document.getElementById("cc-data");
  const card = document.querySelector(".cc-card");
  if (!data || !card) return;
  let got;
  try { got = JSON.parse(data.textContent); } catch (e) { return; }
  const c = got.card, w = got.w;
  const A = art(c, w);
  const { W, H, front, back, lay } = A;
  card.classList.add("cc-" + A.tier, "cc-" + A.edition);
  // the shade a face darkens to as it turns from the light, in its own ink
  card.style.setProperty("--shade", A.K.shade);
  // and the rim's metal under each face's drawing, for the round corners'
  // soft edge: with the ground there, a black line showed outside the gold
  card.style.setProperty("--sky", A.K.metal[1]);
  card.style.setProperty("--paper", A.K.metal[1]);

  const canvases = [card.querySelector(".cc-front canvas"), card.querySelector(".cc-back canvas")];
  // how far the light on the metal has moved, across and down: none at rest
  let gleam = [0, 0];
  const paint = (i) => {
    const cv = canvases[i], x = cv.getContext("2d"), k = cv.width / W;
    x.setTransform(k, 0, 0, cv.height / H, 0, 0);
    // from clear: drawn over itself, the round corners' soft edge would
    // harden a little more each time
    x.clearRect(0, 0, W, H);
    if (i) back(x); else front(x, false, gleam);
  };
  function draw() {
    const scale = (card.clientWidth / W) * (window.devicePixelRatio || 1);
    if (!scale) return;
    // half a real card's thickness: 0.76mm over 85.6mm
    card.style.setProperty("--t", `${(card.clientWidth * 0.0044).toFixed(2)}px`);
    canvases.forEach((cv, i) => {
      cv.width = Math.round(W * scale);
      cv.height = Math.round(H * scale);
      paint(i);
    });
  }

  const stage = document.querySelector(".cc-stage");
  stage.hidden = false;
  draw();
  if (window.ResizeObserver) {
    let was = card.clientWidth;
    new ResizeObserver(() => { if (card.clientWidth !== was) { was = card.clientWidth; draw(); } }).observe(card);
  }
  const ready = fonts.then(() => { draw(); card.dataset.ready = "1"; });

  // the link preview's picture (cards.js has headless Chrome load this page
  // with ?og and read window.__og): the front on the page's quiet ground,
  // with no shadow, so the card's own edge is the only line around it.
  // 1200x630 at twice that
  if (/[?&]og=/.test(location.search)) {
    ready.then(() => {
      const OW = 1200, OH = 630, k = 2, s = (OH * 0.8) / H;
      const o = document.createElement("canvas");
      o.width = OW * k;
      o.height = OH * k;
      const x = o.getContext("2d");
      x.setTransform(k, 0, 0, k, 0, 0);
      lay(x, OW, OH);
      x.translate((OW - W * s) / 2, (OH - H * s) / 2);
      x.scale(s, s);
      front(x);
      window.__og = o.toDataURL("image/jpeg", 0.92);
    });
  }

  // turn over. The turn is played here, not by a CSS transition, so the
  // light can follow it: the card lifts a little to turn, its edge shows,
  // each face darkens as it turns from the light (above right, in front),
  // and the shadow under it narrows as it goes edge-on.
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const mouse = matchMedia("(hover: hover) and (pointer: fine)");
  const flip = card.querySelector(".cc-flip"), ground = stage.querySelector(".cc-ground");
  const faces = [card.querySelector(".cc-front"), card.querySelector(".cc-back")];
  const RX = 0, RY = 0, TURN = 560, D = Math.PI / 180;
  const unit = (x, y, z) => { const l = Math.hypot(x, y, z); return [x / l, y / l, z / l]; };
  const L = unit(0.4, -0.5, 0.77);
  // cubic-bezier(.77, 0, .175, 1), the turn's ease-in-out
  const ease = (p) => {
    const bz = (t, a, b) => 3 * a * t * (1 - t) * (1 - t) + 3 * b * t * t * (1 - t) + t * t * t;
    let lo = 0, hi = 1, t = p;
    for (let i = 0; i < 24; i++) { t = (lo + hi) / 2; if (bz(t, 0.77, 0.175) < p) lo = t; else hi = t; }
    return bz(t, 0, 1);
  };
  let a = 0, tx = RX, ty = RY, anim = 0;
  // at rest the card lies flat, out of 3D (.cc-rest): lifted by its
  // thickness under the stage's perspective, the face showed 0.14% wider
  // than it was drawn, at a subpixel offset, and Chrome resampled the
  // whole drawing, blurred (cxzlw). It goes 3D again to tilt or turn,
  // and lies flat once the tilt has eased back (.3s)
  let resting = 0;
  function rest(on) {
    clearTimeout(resting);
    if (!on) return stage.classList.remove("cc-rest");
    resting = setTimeout(() => {
      if (!card.classList.contains("cc-lit") && !card.classList.contains("cc-turning")) stage.classList.add("cc-rest");
    }, 320);
  }
  stage.classList.add("cc-rest");
  function light() {
    const b = (a + ty) * D, x = tx * D;
    // the front's normal under rotateX(x) rotateY(b); the back's is opposite
    const n = [Math.sin(b), -Math.cos(b) * Math.sin(x), Math.cos(b) * Math.cos(x)];
    faces.forEach((f, i) => {
      const m = i ? n.map((v) => -v) : n;
      const d = m[0] * L[0] + m[1] * L[1] + m[2] * L[2];
      f.style.setProperty("--dim", Math.min(0.62, 0.62 * (1 - Math.max(0, d) / L[2])).toFixed(3));
    });
    // the edge that shows is the one turned toward the screen
    const e = Math.sin(b) > 0 ? [-Math.cos(b), 0, Math.sin(b)] : [Math.cos(b), 0, -Math.sin(b)];
    const k = Math.max(0, e[0] * L[0] + e[2] * L[2]);
    // the edge is the card's core, a shade off its paper, and a little
    // lighter where the light meets it
    const lit = 0.72 + 0.28 * k;
    flip.style.setProperty("--edge", `rgb(${A.K.core.map((v) => Math.round(Math.min(255, v * lit + (v < 60 ? 14 * k : 0)))).join(", ")})`);
    card.classList.toggle("cc-past", Math.cos(b) < 0);
    ground.style.setProperty("--sx", Math.max(0.05, Math.abs(Math.cos(a * D))).toFixed(3));
    ground.style.setProperty("--lift", Math.abs(Math.sin(a * D)).toFixed(3));
  }
  function pose() {
    const s = Math.sin(a * D);
    flip.style.transform = a % 180 ? `translateZ(${(s * card.clientWidth * 0.07).toFixed(2)}px) rotateY(${a.toFixed(2)}deg)` : `rotateY(${a}deg)`;
    light();
  }
  function turn(to) {
    cancelAnimationFrame(anim);
    if (still.matches) { a = to; light(); flip.style.transform = ""; return; }
    const from = a, ms = TURN * Math.max(0.4, Math.abs(to - from) / 180);
    let t0 = 0;
    rest(false);
    card.classList.add("cc-turning");
    const step = (now) => {
      if (!t0) t0 = now;
      const p = Math.min(1, (now - t0) / ms);
      a = p < 1 ? from + (to - from) * ease(p) : to;
      pose();
      if (p < 1) anim = requestAnimationFrame(step);
      else { card.classList.remove("cc-turning"); rest(true); }
    };
    anim = requestAnimationFrame(step);
  }
  card.setAttribute("aria-pressed", "false");
  card.addEventListener("click", () => {
    const on = !card.classList.contains("cc-flipped");
    card.classList.toggle("cc-flipped", on);
    card.setAttribute("aria-pressed", String(on));
    turn(on ? 180 : 0);
  });
  light();

  // the light on the metal follows the tilt, as what a polished thing
  // reflects moves twice as far as it is turned. Eased toward the tilt as
  // the card itself is (.cc-flip), and back to none, where the front is what
  // it was drawn as
  let toward = [0, 0], gleaming = 0;
  const there = () => gleam[0] === toward[0] && gleam[1] === toward[1];
  function follow() {
    gleaming = 0;
    const d = toward.map((v, i) => v - gleam[i]);
    gleam = dist(d[0], d[1]) < 0.004 ? toward : gleam.map((v, i) => v + d[i] * 0.22);
    paint(0);
    if (!there()) gleaming = requestAnimationFrame(follow);
  }
  function lean(x, y) {
    toward = [2 * Math.sin(y * D), -2 * Math.sin(x * D)];
    if (!gleaming && !there()) gleaming = requestAnimationFrame(follow);
  }

  // tilt under a mouse, the light following it
  stage.addEventListener("pointermove", (e) => {
    if (still.matches || !mouse.matches || e.pointerType !== "mouse") return;
    const r = card.getBoundingClientRect();
    const px = Math.max(-1, Math.min(1, ((e.clientX - r.left) / r.width) * 2 - 1));
    const py = Math.max(-1, Math.min(1, ((e.clientY - r.top) / r.height) * 2 - 1));
    tx = -py * 7;
    ty = px * 9;
    card.style.setProperty("--rx", `${tx.toFixed(2)}deg`);
    card.style.setProperty("--ry", `${ty.toFixed(2)}deg`);
    rest(false);
    card.classList.add("cc-lit");
    lean(tx, ty);
    light();
  });
  stage.addEventListener("pointerleave", () => {
    tx = RX;
    ty = RY;
    card.style.removeProperty("--rx");
    card.style.removeProperty("--ry");
    card.classList.remove("cc-lit");
    rest(true);
    lean(0, 0);
    light();
  });

  // both sides, one picture, at twice the card's units, on the link
  // preview's ground with room around them, so neither card meets the edge
  const save = document.querySelector(".cc-save");
  if (save && HTMLCanvasElement.prototype.toBlob) {
    save.hidden = false;
    save.addEventListener("click", async () => {
      await ready;
      const k = 2, gap = 56, pad = 104;
      const SW = W + pad * 2, SH = H * 2 + gap + pad * 2;
      const o = document.createElement("canvas");
      o.width = SW * k;
      o.height = SH * k;
      const x = o.getContext("2d");
      x.setTransform(k, 0, 0, k, 0, 0);
      lay(x, SW, SH);
      x.translate(pad, pad);
      front(x);
      x.translate(0, H + gap);
      back(x);
      o.toBlob((b) => {
        if (!b) return;
        const a = document.createElement("a");
        a.href = URL.createObjectURL(b);
        a.download = `magpie-card-${c.id}.png`;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(a.href), 4000);
      }, "image/png");
    });
  }

  const copy = document.querySelector(".cc-copy");
  if (copy && navigator.clipboard && navigator.clipboard.writeText) {
    copy.hidden = false;
    const was = copy.textContent;
    let t = 0;
    copy.addEventListener("click", () => {
      navigator.clipboard.writeText(got.link).then(() => {
        copy.textContent = copy.dataset.done;
        clearTimeout(t);
        t = setTimeout(() => { copy.textContent = was; }, 1600);
      }, () => {});
    });
  }
})();
