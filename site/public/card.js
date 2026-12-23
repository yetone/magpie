// A contributor's card (cards.js serves the page, its data in #cc-data).
// The front is one medal set in a black or white card: a fluted ring, a
// dial cut on a rose engine, and the house's bird in relief at its middle.
// Under it are a name, what magpie calls them and their number, and
// nothing else; the rest of the card is left empty. The dial's engraving is
// grown from the person's id, so no two are alike. The back says what they
// built, newest first, and since when. The card is black or white and its
// metal gold, platinum or silver, with no other colour (editionOf): snow,
// silver in white, for everyone; moon, platinum in black, for those who
// built a few things; night, gold in black, for those who built the most.
// It tilts under a mouse, the light moving over the metal, turns over on a
// click, and saves as one picture of both sides.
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
  // in shadow, in the open and in the light; the lettering, its quieter
  // second and its rules; and the card's core, seen at its edge, with the
  // shade a face darkens to as it turns away
  const EDITION = {
    night: { sky: "#131314", paper: "#131314", lit: [17, 17, 18], metal: ["#3a2b16", "#b99a66", "#f1dfb8"], ink: "#eadcbd", dim: "#9c8d6e", rule: "rgba(232,216,178,0.16)", core: [22, 22, 24], shade: "#000" },
    moon: { sky: "#131314", paper: "#131314", lit: [17, 17, 18], metal: ["#25272a", "#989b9f", "#eff0f1"], ink: "#eceded", dim: "#85888c", rule: "rgba(217,220,223,0.16)", core: [22, 22, 24], shade: "#000" },
    snow: { sky: "#f3f2ef", paper: "#f3f2ef", lit: [245, 244, 241], metal: ["#6a6d71", "#b4b6b9", "#f7f7f7"], ink: "#1b1b1c", dim: "#737578", rule: "rgba(20,21,22,0.12)", core: [236, 236, 234], shade: "#2c3239" },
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
  // the dark between them, which is what makes metal look like metal. Kept
  // as a square of brightnesses by which way a point reflects, once for
  // each of three finishes: polished, bright and satin. A tilt only moves
  // where in the square a point looks
  const SPAN = 1.7, SIDE = 224, SCALE = SIDE / (2 * SPAN), FINISH = [0.05, 0.03, 0.1];
  let room = null;
  function lamps() {
    if (room) return room;
    const all = [[1.05, -0.38, -0.6, 0.36, 0.24, 0.12], [0.7, 0.74, -0.1, 0.12, 0.55, 0.08], [0.38, -0.9, 0.4, 0.16, 0.45, 0.14], [0.22, 0.15, 0.85, 0.6, 0.16, 0.14]];
    room = new Float32Array(FINISH.length * SIDE * SIDE);
    FINISH.forEach((f, n) => {
      for (let j = 0; j < SIDE; j++) for (let i = 0; i < SIDE; i++) {
        const u = i / SCALE - SPAN, v = j / SCALE - SPAN;
        let e = 0.05 + 0.3 * (1 - ramp(0, 0.55, Math.hypot(u + 0.08, v + 0.12)));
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

  // the bird as a relief at q pixels a unit, size wide: where it is, how
  // high it stands there, and the shade it throws. The same for everyone
  const reliefs = new Map();
  function relief(size, q) {
    const key = size + "@" + q.toFixed(3);
    if (reliefs.has(key)) return reliefs.get(key);
    const pad = Math.ceil(6 * q), n = Math.ceil(size * q) + 2 * pad, cv = document.createElement("canvas");
    cv.width = cv.height = n;
    const x = cv.getContext("2d", { willReadFrequently: true });
    x.setTransform((size * q) / 44, 0, 0, (size * q) / 44, pad, pad);
    x.fill(new Path2D(BIRD), "evenodd");
    const d = x.getImageData(0, 0, n, n).data, on = new Float32Array(n * n);
    for (let i = 0; i < on.length; i++) on[i] = d[i * 4 + 3] / 255;
    // blurred by running means, down and across, twice over
    const soft = (sigma) => {
      const r = Math.max(0, Math.round(sigma * q * 1.1));
      let a = on;
      if (!r) return a;
      for (let pass = 0; pass < 4; pass++) {
        const o = new Float32Array(n * n), step = pass & 1 ? n : 1, line = pass & 1 ? 1 : n;
        for (let l = 0; l < n; l++) {
          let sum = 0;
          for (let i = -r; i < n; i++) {
            if (i + r < n) sum += a[l * line + (i + r) * step];
            if (i - r - 1 >= 0) sum -= a[l * line + (i - r - 1) * step];
            if (i >= 0) o[l * line + i * step] = sum / (2 * r + 1);
          }
        }
        a = o;
      }
      return a;
    };
    const s1 = soft(0.4), s2 = soft(1), s3 = soft(2.2), high = new Float32Array(n * n);
    for (let i = 0; i < high.length; i++) high[i] = 0.42 * s1[i] + 0.33 * s2[i] + 0.25 * s3[i];
    const got = { n, pad, on, high, under: s3 };
    if (reliefs.size > 5) reliefs.delete(reliefs.keys().next().value);
    reliefs.set(key, got);
    return got;
  }

  // a medal struck for one size of picture: every point of it, four to a
  // pixel, with where it looks in the room (look) and how it takes the light
  // (times gain and plus add, the metal's part mul and the enamel's base),
  // so that lighting it, as the card tilts, is only looking up. ox, oy is
  // where in its pixel the medal's box starts. Every part is everyone's
  // but the dial's engraving, so the medal is struck once for a size
  // (strike), its dial's points kept by their angle and radius, and each
  // person's dial is cut into it (engrave). Sizes are in the card's units
  const RAD = 122, LIP = RAD * 0.968, RING = RAD * 0.868, DIAL = RAD * 0.808, EYE = DIAL * 0.585, WIDE = RAD * 0.7, FLUTES = 120;
  const facing = (nx, ny, finish) => {
    const l = (2 * SCALE) / (nx * nx + ny * ny + 1), o = SPAN * SCALE + 0.5;
    return (finish * SIDE + ((ny * l + o) | 0)) * SIDE + ((nx * l + o) | 0);
  };
  function strike(kx, ky, ox, oy, white) {
    const w = Math.ceil(2 * (RAD + 1) * kx + 1), h = Math.ceil(2 * (RAD + 1) * ky + 1), N = w * h;
    const at = new Uint32Array(N), cover = new Uint8Array(N), look = new Uint32Array(4 * N), gain = new Float32Array(4 * N), add = new Float32Array(4 * N), mul = new Float32Array(4 * N), base = new Float32Array(4 * N);
    const dial = new Uint32Array(2 * N), radius = new Float32Array(2 * N), angle = new Float32Array(2 * N);
    let dots = 0, points = 0, cuts = 0;
    const bird = relief(WIDE, 2 * kx), bq = 2 * kx, bx = WIDE / 2, by = WIDE * 0.46;
    const step = Math.max(1, Math.round(0.8 * bq)), steep = (5 * 0.8 * bq) / step;
    const put = (nx, ny, finish, g, a, m, b) => {
      look[points] = facing(nx, ny, finish);
      gain[points] = g; add[points] = a; mul[points] = m; base[points++] = b;
    };
    // flutes finer than the picture can show are left out, not turned to
    // noise
    const px = 1 / kx, fluted = ramp(1.3 * px, 2.6 * px, (2 * Math.PI * RING) / FLUTES);
    for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) {
      let inside = 0;
      for (let s = 0; s < 4; s++) {
        const x = (i + 0.25 + 0.5 * (s & 1) - ox) / kx - RAD - 1, y = (j + 0.25 + 0.5 * (s >> 1) - oy) / ky - RAD - 1, r = Math.sqrt(x * x + y * y);
        if (r > RAD) continue;
        inside++;
        const ex = r > 0.5 ? x / r : 0, ey = r > 0.5 ? y / r : 0;
        if (r > LIP) {
          // the rim, polished, falling away to the card
          const u = (r - LIP) / (RAD - LIP);
          put(ex * (0.1 + 0.9 * u * u), ey * (0.1 + 0.9 * u * u), 1, 1, 0.04, (1 - 0.55 * ramp(0.75, 1, u)) * (0.45 + 0.55 * ramp(0, 0.18, u)), 0);
        } else if (r > RING) {
          // the ring's flutes: two plain facets each, bright against dark
          const t = (Math.atan2(y, x) * FLUTES) / (2 * Math.PI), f = t - Math.floor(t) - 0.5, u = (r - (LIP + RING) / 2) / ((LIP - RING) / 2);
          const lean = 0.44 * fluted * Math.max(-1, Math.min(1, f * 14)) * Math.max(0, Math.min(1, (0.5 - Math.abs(f)) * 14)), out = 0.16 + 0.2 * u;
          put(-ey * lean + ex * out, ex * lean + ey * out, 0, 1.02, 0.03, (1 - 0.5 * ramp(0.84, 1, Math.abs(u))) * (1 - 0.4 * fluted * ramp(0.42, 0.5, Math.abs(f))), 0);
        } else if (r > DIAL) {
          // a polished step down to the dial
          const u = (r - (RING + DIAL) / 2) / ((RING - DIAL) / 2);
          put(ex * u * 1.1, ey * u * 1.1, 1, 1, 0, 0.55 + 0.45 * (1 - ramp(0.6, 1, Math.abs(u))), 0);
        } else if (r > EYE - 2.5) {
          // the dial, to be engraved, in the shade the step throws from the
          // light, and round its middle a bright bead
          const wall = 1 - 0.55 * ramp(DIAL - 13, DIAL, r) * Math.max(0, 0.5 - 0.5 * ex - 0.86 * ey);
          const m = r > EYE ? 1 : Math.exp((-(r - EYE) * (r - EYE)) / 1.21);
          dial[cuts] = points; radius[cuts] = r; angle[cuts++] = Math.atan2(y, x);
          put(0, 0, 2, 0.86, 0, m * wall, 1 - m);
        } else {
          // the middle: enamel, and the bird on it
          let on = 0, gx = 0, gy = 0, dark = 0;
          const n = bird.n, u = Math.round((x + bx) * bq + bird.pad), v = Math.round((y + by) * bq + bird.pad);
          if (u > step && v > step && u < n - step && v < n - step) {
            const k = v * n + u;
            on = bird.on[k];
            gx = (bird.high[k + step] - bird.high[k - step]) * steep;
            gy = (bird.high[k + step * n] - bird.high[k - step * n]) * steep;
            dark = bird.under[Math.max(0, v - Math.round(2.8 * bq)) * n + Math.max(0, u - Math.round(1.6 * bq))];
          }
          const run = 0.5 + 0.5 * Math.sin((x * 0.8 + y) * 0.0075 + 3.72);
          // the white card's bird is ink, whose tones start at 2 (light)
          if (white) put(-gx, -gy, 0, 0.75, -0.12 + 0.14 * run + 2, on, (1 - on) * (1 - 0.4 * dark));
          else put(-gx, -gy, 0, 0.95, 0.3 + 0.36 * run, on, (1 - on) * (1 - 0.8 * dark));
        }
      }
      if (inside) { at[dots] = j * w + i; cover[dots++] = inside; }
    }
    return {
      w, h, px, at: at.slice(0, dots), cover: cover.slice(0, dots), look: look.slice(0, points), gain: gain.slice(0, points), add: add.slice(0, points), mul: mul.slice(0, points), base: base.slice(0, points),
      dial: dial.slice(0, cuts), radius: radius.slice(0, cuts), angle: angle.slice(0, cuts),
    };
  }
  // sines by the 8192nd of a turn: the engraving takes three a point
  const WAVES = 8192, sines = Float32Array.from({ length: WAVES }, (_, i) => Math.sin((i / WAVES) * 2 * Math.PI)), NOTCH = WAVES / (2 * Math.PI);
  // one person's dial: rays waved as a rose engine waves them, the metal
  // satin where it isn't cut
  function engrave(m, cut) {
    const look = m.look.slice(), add = m.add.slice(), { rays, wave, sway, turns } = cut, MASK = WAVES - 1, QUARTER = WAVES / 4;
    for (let i = 0; i < m.dial.length; i++) {
      const r = m.radius[i], an = m.angle[i], p = m.dial[i];
      const q = ((r * wave + turns * an) * NOTCH) | 0, a = (an * NOTCH) | 0, c = sway * sines[(q + QUARTER) & MASK];
      const pr = c * wave, pt = (rays + c * turns) / r, l = Math.sqrt(pr * pr + pt * pt);
      const deep = ramp(DIAL * 0.6, DIAL * 0.62, r) * (1 - ramp(DIAL * 0.94, DIAL * 0.955, r)) * ramp(1.3 * m.px, 2.6 * m.px, 6.2832 / l);
      const g = (sines[((rays * an + sway * sines[q & MASK]) * NOTCH) & MASK] * 0.56 * deep) / l;
      const off = r - EYE, o = 0.1 * (r / RAD) + (off > 5 ? 0 : 0.8 * Math.exp((-off * off) / 1.21) * Math.sign(off));
      const ex = sines[(a + QUARTER) & MASK], ey = sines[a & MASK], out = g * pr + o, round = g * pt;
      look[p] = facing(ex * out - ey * round, ey * out + ex * round, 2);
      add[p] = 0.05 + 0.34 * (0.5 + 0.5 * Math.cos(2 * (an - 2.2))) * (1 - deep);
    }
    return { look, add };
  }
  function seeded(s) {
    let h = 1779033703 ^ s.length;
    for (let i = 0; i < s.length; i++) { h = Math.imul(h ^ s.charCodeAt(i), 3432918353); h = (h << 13) | (h >>> 19); }
    return function () {
      h = Math.imul(h ^ (h >>> 16), 2246822507); h = Math.imul(h ^ (h >>> 13), 3266489909);
      return ((h ^= h >>> 16) >>> 0) / 4294967296;
    };
  }
  // a dial's engraving, from the person's id: how many rays, how often and
  // how far they wave from the middle out, and how the waves wind
  const dialOf = (id) => {
    const r = seeded(id + "/dial"), one = (a) => a[Math.floor(r() * a.length)];
    return { rays: one([88, 96, 104, 112, 120]), wave: (2 * Math.PI * one([2, 3, 4, 5])) / (DIAL * 0.38), sway: 0.8 + 0.5 * r(), turns: one([0, 1, -1, 2, -2, 3, -3]) * 2 };
  };
  // the sizes struck last, and the medal lit last with its picture: a
  // card's page lights the same one again and again
  const blanks = new Map();
  let struck = null;
  function medal(id, cut, K, kx, ky, ox, oy, tilt) {
    const white = K.lit[0] > 128, size = [kx, ky, ox, oy, white].map(String).join(" "), key = [id, size, K.metal].join(" ");
    if (!struck || struck.key !== key) {
      let m = blanks.get(size);
      if (!m) {
        m = strike(kx, ky, ox, oy, white);
        if (blanks.size > 4) blanks.delete(blanks.keys().next().value);
        blanks.set(size, m);
      }
      let cv = struck && struck.m === m ? struck.cv : null;
      if (!cv) { cv = document.createElement("canvas"); cv.width = m.w; cv.height = m.h; }
      const x = cv.getContext("2d");
      // the metal's tones, and after them the white card's bird's, in ink
      const tones = new Float32Array(STEPS * 2 * 3), metal = K.metal.map(rgb), ink = rgb(K.ink);
      for (let i = 0; i < STEPS; i++) {
        const e = i / (STEPS / 2);
        tones.set(tone(metal, e), i * 3);
        tones.set(ink.map((v) => v + (158 - v) * Math.min(1, e)), (STEPS + i) * 3);
      }
      struck = { key, m, cv, x, im: x.createImageData(m.w, m.h), tones, enamel: white ? K.lit.map((v) => v * 0.985) : [6, 6, 6], ...engrave(m, cut) };
    }
    const { m, x, im, tones, enamel, look, add } = struck, E = lamps(), d = im.data;
    const shift = Math.round(tilt[1] * SCALE) * SIDE + Math.round(tilt[0] * SCALE), { at, cover, gain, mul, base } = m;
    for (let p = 0, s = 0; p < at.length; p++) {
      let r = 0, g = 0, b = 0;
      const n = cover[p];
      for (let i = 0; i < n; i++, s++) {
        // the ink's tones start at 2, past the metal's
        let a = add[s], lo = 0;
        if (a > 1.5) { a -= 2; lo = STEPS; }
        const e = E[look[s] + shift] * gain[s] + a, q = (lo + (e <= 0 ? 0 : e >= 1.99 ? STEPS - 1 : (e * (STEPS / 2)) | 0)) * 3, k = mul[s], u = base[s];
        r += tones[q] * k + enamel[0] * u; g += tones[q + 1] * k + enamel[1] * u; b += tones[q + 2] * k + enamel[2] * u;
      }
      const o = at[p] * 4;
      d[o] = r / n; d[o + 1] = g / n; d[o + 2] = b / n; d[o + 3] = n * 63.75;
    }
    x.putImageData(im, 0, 0);
    return struck.cv;
  }

  // a small card (lite) without its lettering, kept as a picture: one for
  // each edition, its medal too small for a dial to tell anyone apart. The
  // deck draws thousands of these, and WebKit waits 10 to 25ms on its GPU for
  // each when the medal's pixels are put, or a letter filled with a gradient
  // (see foil), card by card; so it takes under one. x is where the card
  // goes; paint draws it
  const plates = new Map();
  function plate(x, edition, paint) {
    const m = x.getTransform(), px = Math.floor(m.e), py = Math.floor(m.f), ox = Math.round((m.e - px) * 64) / 64, oy = Math.round((m.f - py) * 64) / 64;
    const key = [edition, m.a, m.d, ox, oy].join(" ");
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

  // a grain too fine to see, which keeps the ground's slow fall from light
  // to dark from showing as bands
  let grain = null;
  function speckle() {
    if (grain) return grain;
    const n = 160, cv = document.createElement("canvas");
    cv.width = cv.height = n;
    const x = cv.getContext("2d"), im = x.createImageData(n, n);
    for (let i = 0; i < n * n; i++) { im.data.fill(Math.random() < 0.5 ? 0 : 255, i * 4, i * 4 + 3); im.data[i * 4 + 3] = Math.random() * 3; }
    x.putImageData(im, 0, 0);
    return (grain = cv);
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

    const cut = dialOf(c.id);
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
      let run = "", in1 = 0;
      const at = a.map((ch, i) => {
        run += ch;
        if (ch === "1") in1 += ws[i] * 0.095;
        const px = x.measureText(run).width - ws[i] + gap * i - in1;
        if (ch === "1") in1 += ws[i] * 0.065;
        return px;
      });
      const all = a.length ? at[a.length - 1] + ws[a.length - 1] - (a[a.length - 1] === "1" ? ws[a.length - 1] * 0.065 : 0) : 0;
      if (all > max) return plain(x, a.join(""), cx, py, max);
      a.forEach((ch, i) => x.fillText(ch, cx - all / 2 + at[i], py));
    }
    // a line centred as the face sets it
    function plain(x, s, cx, py, max) {
      x.textAlign = "center";
      x.fillText(fit(x, s, max), cx, py);
      x.textAlign = "left";
    }
    // text broken into lines no wider than max, at most n of them, the
    // last shortened when the rest won't fit; words stay whole, and
    // Chinese or Japanese breaks between any two characters
    function wrap(x, s, max, n) {
      const words = String(s || "").match(/[　-鿿＀-￯]|[^\s　-鿿＀-￯]+|\s+/g) || [];
      const out = [];
      let cur = "";
      for (let i = 0; i < words.length; i++) {
        const tok = words[i];
        const next = cur + tok;
        if (!cur.trim() || x.measureText(next.trimEnd()).width <= max) { cur = /^\s+$/.test(tok) && !cur ? "" : next; continue; }
        out.push(cur.trimEnd());
        if (out.length === n) { out[n - 1] = fit(x, out[n - 1] + " " + words.slice(i).join("").trim(), max); return out; }
        cur = /^\s+$/.test(tok) ? "" : tok;
      }
      if (cur.trim()) out.push(cur.trimEnd());
      return out.map((l) => fit(x, l, max));
    }

    const assets = { face: null };

    const since = (() => {
      if (!c.since) return "";
      if (!c.since.t) return c.since.v;
      const d = new Date(c.since.t * 1000);
      // the whole day, year first: "10/26" read as October 26th (erlinerd)
      return `${c.since.v}  ${d.toISOString().slice(0, 10)}`;
    })();
    const handle = c.github ? `@${c.github}` : c.x ? `@${c.x}` : "";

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
      for (let i = 0; i <= 12; i++) e.addColorStop(i / 12, css(tone(metal, 0.36 + 0.34 * (0.5 + 0.5 * Math.sin((i / 12) * 9.6 + 0.6 + tilt[0] * 6)))));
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
        g.addColorStop(i / 10, css(K.lit.map((v) => Math.min(255, v * (white ? 0.945 + 0.06 * f : 0.42 + 0.95 * f)))));
      }
      x.fillStyle = g;
      x.fillRect(-1, -1, 3, 3);
      x.restore();
      if (!lite) {
        x.save();
        x.setTransform(1, 0, 0, 1, 0, 0);
        x.fillStyle = x.createPattern(speckle(), "repeat");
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
      for (let i = 0; i <= 10; i++) g.addColorStop(i / 10, css(tone(metal, 0.62 + 0.34 * (0.5 + 0.5 * Math.sin((i / 10) * 7.2 + 2.6 + tilt[0] * 5 + tilt[1] * 3)))));
      return g;
    }

    // the front without its lettering: the medal in the lacquer
    function set(x, lite, tilt) {
      blank(x, lite, tilt);
      const cx = W / 2, cy = 216;
      // the medal's seat: the shade it throws, close and wide, and on black
      // the little light the lacquer gives back
      const shade = (dx, dy, a, b, k, col) => {
        const g = x.createRadialGradient(cx + dx, cy + dy, 0, cx + dx, cy + dy, b);
        g.addColorStop(0, `rgba(${col},${k})`);
        for (let i = 0; i <= 6; i++) g.addColorStop((a + ((b - a) * i) / 6) / b, `rgba(${col},${(k * (1 - ramp(0, 1, i / 6))).toFixed(4)})`);
        x.fillStyle = g;
        x.fillRect(cx - 220, cy - 220, 440, 440);
      };
      if (!white) shade(0, 0, RAD, RAD + 96, 0.028, metal[2].join(","));
      shade(6, 16, RAD - 30, RAD + 58, white ? 0.055 : 0.35, "0,0,0");
      shade(2, 4.5, RAD - 5, RAD + 11, white ? 0.3 : 0.75, "0,0,0");
      x.beginPath();
      x.arc(cx, cy, RAD + 1, 0, Math.PI * 2);
      x.strokeStyle = white ? "rgba(90,90,88,.55)" : "rgba(0,0,0,.85)";
      x.lineWidth = 1.6;
      x.stroke();
      // the medal, on the picture's own pixels, so nothing is drawn twice
      const m = x.getTransform(), left = m.e + (cx - RAD - 1) * m.a, top = m.f + (cy - RAD - 1) * m.d, px = Math.floor(left), py = Math.floor(top);
      // to a 64th of a pixel, or the last digits of where the card stands
      // would have the same medal struck again
      const ox = Math.round((left - px) * 64) / 64, oy = Math.round((top - py) * 64) / 64;
      const pic = medal(lite ? "" : c.id, lite ? dialOf("") : cut, K, m.a, m.d, ox, oy, tilt);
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
          x.font = type(cjk ? 17 : 13.5);
          centre(x, cjk ? w.role : w.role.toUpperCase(), cx, 494, cjk ? 8 : 4.6, 760);
        }
        x.font = type(14);
        centre(x, "No. " + no, cx, H - 50, 2.6, 300);
      };
      if (!white && !lite) {
        x.save();
        x.translate(0.5, 1.1);
        x.fillStyle = "rgba(0,0,0,.7)";
        say();
        x.restore();
      }
      x.fillStyle = foil(x, tilt, lite);
      say();
      x.restore();
    }

    function back(x, lite) {
      x.save();
      blank(x, lite, [0, 0]);
      const cx = W / 2, max = W - 2 * M;
      // who: the picture in a ring of the metal, the name, what magpie calls
      // them
      const r = 38, ay = 94;
      x.save();
      x.beginPath(); x.arc(cx, ay, r, 0, Math.PI * 2);
      x.fillStyle = K.rule;
      x.fill();
      x.clip();
      if (assets.face) x.drawImage(assets.face, cx - r, ay - r, 2 * r, 2 * r);
      else {
        x.fillStyle = K.ink;
        x.font = type(36, 300);
        x.textAlign = "center";
        x.fillText(Array.from(c.name)[0].toUpperCase(), cx, ay + 12);
        x.textAlign = "left";
      }
      x.restore();
      x.beginPath(); x.arc(cx, ay, r + 4.5, 0, Math.PI * 2);
      x.strokeStyle = css(metal[1]);
      x.lineWidth = 1.2;
      x.stroke();
      x.fillStyle = K.ink;
      name(x, 178, 34, max);
      x.font = type(15);
      x.fillStyle = K.dim;
      plain(x, [w.role, handle].filter(Boolean).join("  ·  "), cx, 206, max);
      // what they built, newest first: its words on up to two lines of much
      // the same length, its version under them, as many as there is room
      // for and what is left out counted, all of it midway down the card
      const lines = c.lines || [], total = c.count || lines.length, top = 222, foot = H - 112;
      const said = [];
      let tall = 0;
      for (const l of lines.slice(0, 3)) {
        x.font = type(20, 300);
        let rows = wrap(x, l.t, 720, 2);
        if (rows.length === 2 && !rows[1].endsWith("…")) for (let lo = 340, hi = 720; hi - lo > 12;) {
          const m = (lo + hi) / 2, even = wrap(x, l.t, m, 2);
          if (even[1].endsWith("…")) lo = m; else { hi = m; rows = even; }
        }
        const h = rows.length * 28 + 22, gap = said.length ? 26 : 0;
        if (said.length && tall + gap + h + (total > said.length + 1 ? 40 : 0) > foot - top) break;
        said.push([rows, l.v, tall + gap]);
        tall += gap + h;
      }
      const more = total - said.length, y = top + (foot - top - tall - (more > 0 ? 40 : 0)) / 2;
      for (const [rows, v, at] of said) {
        x.font = type(20, 300);
        x.fillStyle = K.ink;
        rows.forEach((row, i) => plain(x, row, cx, y + at + 20 + i * 28, max));
        x.font = type(13.5);
        x.fillStyle = K.dim;
        centre(x, v, cx, y + at + 14 + rows.length * 28, 1.4, max);
      }
      if (more > 0) {
        x.font = type(15);
        x.fillStyle = K.dim;
        plain(x, w.more.replace("{n}", String(more)), cx, y + tall + 32, max);
      }
      // the foot: since when, how many releases, and where the card lives
      x.fillStyle = K.rule;
      x.fillRect(cx - 20, H - 96, 40, 1);
      x.font = type(15);
      x.fillStyle = K.dim;
      plain(x, [since && `${w.since} ${since}`, `${w.releases} ${c.n}`].filter(Boolean).join("   ·   "), cx, H - 68, max);
      x.fillStyle = K.ink;
      plain(x, "usemagpie.ai/c/" + c.id, cx, H - 42, max);
      x.restore();
    }

    // the ground the card lies on in a picture of it, the link preview's
    // and the saved one alike
    function lay(x, gw, gh) {
      x.fillStyle = GROUND;
      x.fillRect(0, 0, gw, gh);
    }
    return { W, H, R, assets, front, back, lay, round, tier, edition, K };
  }

  function load(src, cors) {
    return new Promise((ok) => {
      const im = new Image();
      if (cors) { im.crossOrigin = "anonymous"; im.referrerPolicy = "no-referrer"; }
      im.onload = () => ok(im);
      im.onerror = () => ok(null);
      im.src = src;
    });
  }

  // the picture, squared, in its own colours (in grey it read as a
  // memorial portrait: @biubiubiuzone on X)
  function portrait(im) {
    const n = 256, o = document.createElement("canvas");
    o.width = o.height = n;
    const k = Math.min(im.naturalWidth, im.naturalHeight);
    o.getContext("2d").drawImage(im, (im.naturalWidth - k) / 2, (im.naturalHeight - k) / 2, k, k, 0, 0, n, n);
    return o;
  }

  window.magpieCard = { art, tierOf, editionOf, EDITION, GROUND, load, portrait, fonts };

  const data = document.getElementById("cc-data");
  const card = document.querySelector(".cc-card");
  if (!data || !card) return;
  let got;
  try { got = JSON.parse(data.textContent); } catch (e) { return; }
  const c = got.card, w = got.w;
  const A = art(c, w);
  const { W, H, assets, front, back, lay } = A;
  card.classList.add("cc-" + A.tier, "cc-" + A.edition);
  // the shade a face darkens to as it turns from the light, in its own ink
  card.style.setProperty("--shade", A.K.shade);
  // and each face's own ground under its drawing, so its rounded edge
  // never shows another colour
  card.style.setProperty("--sky", A.K.sky);
  card.style.setProperty("--paper", A.K.paper);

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
  const ready = Promise.all([
    fonts,
    c.pic ? load(c.pic, true).then((im) => { if (im) assets.face = portrait(im); }) : null,
  ]).then(() => { draw(); card.dataset.ready = "1"; });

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
  // a glare crosses it where the light glances off, and the shadow under
  // it narrows as it goes edge-on.
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const mouse = matchMedia("(hover: hover) and (pointer: fine)");
  const flip = card.querySelector(".cc-flip"), ground = stage.querySelector(".cc-ground");
  const faces = [card.querySelector(".cc-front"), card.querySelector(".cc-back")];
  const RX = 0, RY = 0, TURN = 560, D = Math.PI / 180;
  const unit = (x, y, z) => { const l = Math.hypot(x, y, z); return [x / l, y / l, z / l]; };
  const L = unit(0.4, -0.5, 0.77), HALF = unit(L[0], L[1], L[2] + 1);
  // the gloss's spot: narrow across, tall, so a turn about the card's
  // upright sweeps it over the face; none at rest, the face held flat
  const spot = (dx, dy) => Math.exp(-(dx * dx) / 0.05 - (dy * dy) / 0.25);
  const REST = spot(HALF[0], HALF[1]);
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
      const dx = m[0] - HALF[0], dy = m[1] - HALF[1];
      f.style.setProperty("--dim", Math.min(0.62, 0.62 * (1 - Math.max(0, d) / L[2])).toFixed(3));
      // the lacquer's gloss: a soft round highlight
      // (none at rest: only as it tilts or turns)
      f.style.setProperty("--glare", Math.max(0, 0.3 * (spot(dx, dy) - REST) / (1 - REST)).toFixed(3));
      f.style.setProperty("--gx", `${(50 + (i ? 1 : -1) * dx * 260).toFixed(1)}%`);
    });
    // the edge that shows is the one turned toward the screen
    const e = Math.sin(b) > 0 ? [-Math.cos(b), 0, Math.sin(b)] : [Math.cos(b), 0, -Math.sin(b)];
    const k = Math.max(0, e[0] * L[0] + e[2] * L[2]);
    // the edge is the card's core, a shade off its lacquer, and a little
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
    gleam = Math.hypot(d[0], d[1]) < 0.004 ? toward : gleam.map((v, i) => v + d[i] * 0.22);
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
    card.style.setProperty("--mx", `${((px + 1) * 50).toFixed(1)}%`);
    card.style.setProperty("--my", `${((py + 1) * 50).toFixed(1)}%`);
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
