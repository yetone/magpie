// A contributor's card (cards.js serves the page, its data in #cc-data).
// The front is one magpie's feather engraved in metal on lacquer: a few
// hundred hair-thin lines, one a barb, each as bright as its angle to the
// light makes it, so the sheen is the lines' own and no colour is blended
// in. The feather is grown from the person's id (its curve, its width,
// where its barbs part), so no two cards are alike; everything else is the
// house's name, theirs, what magpie calls them and their number. The back,
// in the same lacquer and metal, says what they built, newest first, and
// since when. The lacquer and metal are the card's edition (editionOf):
// night for those who built the most, snow for those who built a few
// things, and one of four colours for everyone else. It tilts under a
// mouse, the light moving along the feather, turns over on a click, and
// saves as one picture of both sides.
(function () {
  // the house's bird (img/magpie.svg), drawn as a path so it is sharp at
  // any size and needs nothing loaded; its first outline is the whole
  // bird, the ones after it the patches of white
  const BIRD = "M1.49 5.61C1.36 5.78 1.21 6.46 1.2 6.87C1.2 6.91 1.2 7.02 1.2 7.11C1.19 7.44 1.29 8.03 1.4 8.33C1.43 8.42 1.5 8.6 1.53 8.73C1.6 8.93 1.67 9.07 1.86 9.39C2.17 9.93 2.29 10.11 2.34 10.18C2.39 10.23 2.5 10.39 2.6 10.53C2.84 10.88 3.01 11.11 3.18 11.3C3.25 11.37 3.46 11.62 3.64 11.83C3.81 12.06 4.07 12.37 4.22 12.53C4.71 13.1 5.22 13.68 5.41 13.89C5.96 14.48 6.51 15.09 6.67 15.29C6.76 15.41 6.91 15.59 7 15.67C7.28 15.98 7.71 16.51 7.9 16.79C7.95 16.85 7.99 16.91 8.01 16.91C8.05 16.93 8.26 17.24 8.23 17.27C8.21 17.28 8.17 17.25 8.02 17.08C7.94 16.99 7.89 16.93 7.59 16.66C7.52 16.6 7.41 16.48 7.35 16.39C7.22 16.24 6.77 15.75 6.29 15.25C6.17 15.12 6.02 14.96 5.96 14.9C5.9 14.84 5.77 14.7 5.67 14.6C5.56 14.5 5.39 14.31 5.28 14.19C5.16 14.08 4.91 13.8 4.71 13.59C4.52 13.38 4.26 13.1 4.16 12.98C4.05 12.86 3.88 12.68 3.78 12.57C3.54 12.34 3.03 11.8 2.75 11.51C1.89 10.56 0.87 9.65 0.71 9.68C0.63 9.7 0.57 9.82 0.56 10C0.56 10.09 0.56 10.24 0.55 10.34C0.56 10.44 0.55 10.6 0.55 10.68C0.56 10.76 0.56 10.92 0.57 11.03C0.56 11.15 0.6 11.4 0.63 11.61C0.87 12.97 1.41 13.79 2.78 14.92C3.01 15.11 3.28 15.34 3.39 15.42C3.48 15.51 3.64 15.63 3.73 15.69C4.19 16.02 6.45 17.89 6.98 18.39C7.41 18.78 7.48 18.86 7.54 18.95C7.56 19 7.65 19.08 7.72 19.12C7.79 19.16 7.88 19.23 7.92 19.29C7.95 19.33 8.03 19.45 8.11 19.53C8.18 19.62 8.26 19.7 8.26 19.72C8.29 19.74 8.27 19.74 8.21 19.73C8.17 19.71 8.1 19.65 8.06 19.58C8 19.53 7.9 19.44 7.82 19.38C7.74 19.34 7.64 19.26 7.62 19.21C7.59 19.16 7.48 19.05 7.37 18.97C7.26 18.88 6.97 18.63 6.72 18.42C6.03 17.81 4.51 16.65 3.56 16C3.34 15.86 3.03 15.64 2.87 15.52C2.61 15.34 1.55 14.67 0.98 14.33C0.7 14.15 0.6 14.15 0.56 14.29C0.5 14.56 0.76 15.94 0.9 16.13C0.92 16.16 0.97 16.24 1 16.3C1.23 16.86 1.91 17.68 2.65 18.29C2.88 18.47 4.01 19.22 4.64 19.61C6.2 20.55 6.57 20.81 7.37 21.49C8.2 22.19 8.71 22.76 9.3 23.64C9.62 24.09 9.84 24.48 10.29 25.31C10.45 25.61 10.54 25.74 10.59 25.75C10.65 25.76 10.78 25.66 11.01 25.45C11.51 24.99 11.94 24.63 12.3 24.34C12.82 23.95 12.98 23.83 13.06 23.81C13.17 23.78 13.16 23.83 13.01 23.97C12.07 24.82 10.97 26 10.26 26.93C10.09 27.15 9.84 27.49 9.69 27.67C9.55 27.86 9.42 28.03 9.42 28.04C9.42 28.07 9.29 28.27 9.13 28.5C8.61 29.22 7.76 30.72 7.76 30.91C7.76 31.03 7.86 31.01 8.31 30.78C8.97 30.45 9.54 30.24 10.46 29.99C11.63 29.67 12.5 29.63 11.52 29.93C10.52 30.25 9.79 30.67 9.23 31.22C8.84 31.62 8.85 31.65 9.36 31.7C10.15 31.75 10.84 31.92 11.6 32.22C12.79 32.68 13.49 33.13 15.56 34.82C16.45 35.54 17.32 36.19 17.73 36.43C17.89 36.52 18.1 36.65 18.21 36.73C19.13 37.34 21.14 38.12 22.31 38.33C22.46 38.35 22.64 38.38 22.73 38.41C22.81 38.42 22.95 38.43 23.05 38.43C23.12 38.43 23.26 38.45 23.33 38.47C23.51 38.53 25.9 38.53 26.08 38.47C26.14 38.45 26.27 38.43 26.36 38.43C26.45 38.43 26.6 38.42 26.68 38.41C26.77 38.38 26.95 38.35 27.1 38.33C28.26 38.13 30.25 37.37 31.32 36.7C31.48 36.6 31.71 36.46 31.82 36.39C32.11 36.21 33.13 35.44 33.4 35.2C34.17 34.51 35.47 33.05 35.77 32.55C35.81 32.49 35.98 32.23 36.15 31.99C36.3 31.75 36.52 31.43 36.6 31.28C36.69 31.12 36.81 30.91 36.88 30.79C37.09 30.45 37.49 29.63 37.64 29.23C37.72 29.03 37.83 28.78 37.88 28.69C37.98 28.5 38.41 27.18 38.51 26.78C38.88 25.28 39.02 23.77 38.91 22.43C38.88 22.17 38.86 21.89 38.85 21.82C38.84 21.75 38.82 21.57 38.79 21.44C38.64 20.5 38.49 19.93 38.13 19.01C37.93 18.55 37.41 17.48 37.25 17.23C36.99 16.83 36.76 15.87 36.76 15.26C36.76 13.74 37.71 12.75 39.63 12.25C40.13 12.11 41.36 11.88 42.07 11.77C43.42 11.58 43.5 11.56 43.31 11.31C42.9 10.79 40.9 10.01 39.22 9.7C37.92 9.47 38.02 9.51 37.57 9.09C37.01 8.56 36.34 8.05 36.02 7.88C35.94 7.85 35.78 7.76 35.66 7.68C35.09 7.34 34.21 7.06 33.07 6.88C32.64 6.81 31.62 6.88 31 7.01C29.58 7.31 28.33 8.07 27.25 9.25C26.73 9.84 26.1 10.85 25.69 11.74C25.53 12.08 24.84 13.43 24.71 13.66C24.58 13.9 24.46 14.09 24.06 14.7C23.45 15.67 22.11 16.92 20.66 17.89C20.52 17.99 20.23 18.2 19.99 18.37C19.76 18.55 19.39 18.81 19.18 18.97C18.96 19.12 18.66 19.33 18.49 19.44C17.97 19.83 17.17 20.35 17.01 20.45C16.92 20.5 16.75 20.6 16.64 20.68C16.36 20.86 16.11 20.95 15.97 20.93C15.54 20.85 14.87 20.52 14.26 20.18C13.72 19.89 12.65 18.99 12.37 18.61C12.33 18.54 12.19 18.38 12.07 18.24C11.87 18 11.23 17.08 10.95 16.62C10.89 16.53 10.81 16.38 10.76 16.31C10.72 16.24 10.64 16.09 10.59 15.98C10.52 15.88 10.44 15.7 10.39 15.6C10.34 15.51 10.21 15.25 10.11 15.03C10.01 14.82 9.85 14.45 9.75 14.22C9.64 14 9.52 13.74 9.48 13.65C9.41 13.44 9.34 13.31 9.19 12.99C9.12 12.86 9.01 12.62 8.94 12.49C8.87 12.35 8.77 12.14 8.72 12.05C8.67 11.95 8.58 11.79 8.53 11.67C8.34 11.28 8.16 10.98 7.55 10.07C6.37 8.32 4.23 6.45 2.71 5.83C1.99 5.53 1.6 5.47 1.49 5.61ZM34.38 9.65C34.68 9.93 34.44 10.37 34.03 10.31C33.67 10.27 33.58 9.69 33.92 9.55C34.04 9.49 34.27 9.53 34.38 9.65ZM33.08 10.51C33.08 10.76 33.15 10.89 33.44 11.19C33.53 11.29 33.6 11.37 33.58 11.37C33.5 11.37 33.25 11.19 33.17 11.07C33.03 10.87 32.92 10.39 33 10.31C33.06 10.26 33.08 10.3 33.08 10.51ZM39.87 11.05C39.94 11.13 39.53 11.23 39.33 11.19C39.22 11.16 39.13 11.17 39.07 11.2C38.96 11.24 38.24 11.31 38.28 11.26C38.33 11.22 38.75 11.13 38.97 11.12C39.11 11.12 39.28 11.08 39.37 11.05C39.49 11 39.81 11 39.87 11.05ZM28.46 16.76C29.2 16.91 29.64 17.22 29.89 17.75C30.1 18.21 30 18.83 29.61 19.41C29.24 19.94 28.2 20.89 27.57 21.28C26.84 21.72 25.29 22.39 24.22 22.71C23.95 22.79 23.58 22.92 23.41 22.97C22.8 23.18 20.74 23.74 19.62 24.03C18.99 24.19 18.34 24.35 18.16 24.4C17.84 24.48 16.12 24.91 15.33 25.09C14.65 25.25 14.68 25.15 15.78 23.65C16.47 22.73 18.51 20.61 19.36 19.94C20.78 18.82 21.36 18.48 23.16 17.68C23.8 17.39 25.57 16.85 25.87 16.85C25.98 16.85 26.29 16.8 26.55 16.74C26.8 16.68 28.18 16.71 28.46 16.76ZM30.39 20.3C30.43 20.42 30.52 20.59 30.57 20.69C31.69 23.04 33.4 24.66 35.51 25.37C36.09 25.58 36.62 25.7 37.12 25.76C37.73 25.81 37.83 25.88 37.75 26.18C37.73 26.27 37.72 26.4 37.72 26.48C37.72 26.55 37.67 26.82 37.63 27.08C37.33 28.51 36.84 29.86 36.16 31.02C36.06 31.19 35.92 31.44 35.84 31.57C35.65 31.93 35.15 32.61 34.63 33.24C32.64 35.63 29.63 37.34 26.6 37.8C26.44 37.82 26.22 37.86 26.11 37.87C25.84 37.93 23.63 37.93 23.37 37.87C23.26 37.86 23.03 37.82 22.89 37.8C21.07 37.52 19.22 36.75 18.01 35.76C17.65 35.46 16.96 34.75 16.75 34.47C16.28 33.78 16.1 33.03 16.29 32.46C16.49 31.83 16.8 31.57 17.92 31.06C19.13 30.5 19.38 30.38 20.14 30.01C21.43 29.38 23.23 28.37 23.87 27.93C23.95 27.87 24.2 27.71 24.43 27.57C26.3 26.35 27.97 24.65 28.91 22.99C29.38 22.15 29.62 21.63 29.92 20.71C30.16 19.98 30.2 19.93 30.39 20.3Z";

  // which card someone gets, by how much they built: ten lines or more
  // (as many as make magpie call them Chief, cards.js titleOf) night,
  // three or more snow, then the seasons (the owner asked for three tiers,
  // 12-02; the names are the old finishes', which the deck still reads)
  const tierOf = (c) => {
    const n = c.count || (c.lines || []).length;
    return n >= 10 ? "black" : n >= 3 ? "plat" : "gold";
  };
  function hashOf(s) {
    let h = 0;
    for (const ch of String(s)) h = (Math.imul(h, 31) + ch.codePointAt(0)) >>> 0;
    return h;
  }
  const SEASONS = ["pine", "blush", "sand", "dusk"];
  const editionOf = (c) => {
    const t = tierOf(c);
    return t === "black" ? "night" : t === "plat" ? "snow" : SEASONS[hashOf(c.id) % SEASONS.length];
  };
  // each edition's colours: the lacquer (sky the front's, paper the back's);
  // the metal the feather is cut in, from the line in shadow to the line
  // that catches the light; the lettering, its quieter second and its
  // rules; and the card's core, seen at its edge, with the shade a face
  // darkens to as it turns away
  const EDITION = {
    night: { sky: "#0b0b0c", paper: "#0b0b0c", inks: ["#2a1e10", "#7a5a30", "#c39a5e", "#f0d59f", "#fff6dd"], ink: "#f3e6c8", dim: "#a88d5f", rule: "rgba(240,213,159,0.2)", core: [22, 22, 24], shade: "#000" },
    snow: { sky: "#f4f3f0", paper: "#f4f3f0", inks: ["#d3d4d3", "#aeb2b4", "#7b8186", "#454b51", "#1d2126"], ink: "#1f2327", dim: "#6d7276", rule: "rgba(31,35,39,0.16)", core: [236, 236, 234], shade: "#2c3239" },
    pine: { sky: "#0f221b", paper: "#0f221b", inks: ["#22301f", "#6d6337", "#b99b5f", "#ecd6a2", "#fff6de"], ink: "#f1e8cf", dim: "#a89d74", rule: "rgba(236,214,162,0.2)", core: [22, 44, 36], shade: "#040b08" },
    blush: { sky: "#3a0f17", paper: "#3a0f17", inks: ["#4d1d1d", "#8c4f3d", "#cf946f", "#f3cfa9", "#fff1de"], ink: "#f8e6d3", dim: "#c4977e", rule: "rgba(243,207,169,0.2)", core: [70, 22, 31], shade: "#150407" },
    sand: { sky: "#e4d6ba", paper: "#e4d6ba", inks: ["#d0bd97", "#b0935f", "#86653a", "#5b3f20", "#33210f"], ink: "#33241a", dim: "#6d5734", rule: "rgba(58,42,26,0.16)", core: [226, 212, 184], shade: "#3a2a18" },
    dusk: { sky: "#111a30", paper: "#111a30", inks: ["#232c41", "#5d6272", "#a59f93", "#e2d6bb", "#fff9ea"], ink: "#efe8d8", dim: "#9a9ba0", rule: "rgba(226,214,187,0.2)", core: [26, 37, 64], shade: "#050812" },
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

  // the card's drawing: this page's two sides, its link preview and saved
  // picture, and every card in the deck (/cards, deck.js), which draws
  // each one with this. lite is for a card drawn small: no finer than it
  // can show
  function art(c, w) {
    // the card in its own units; a canvas is these times its scale
    const W = 1000, H = 631, R = 38, M = 64;
    const tier = tierOf(c), edition = editionOf(c), K = EDITION[edition];
    const no = String(c.no).padStart(4, "0");

    function seeded(s) {
      let h = 1779033703 ^ s.length;
      for (let i = 0; i < s.length; i++) { h = Math.imul(h ^ s.charCodeAt(i), 3432918353); h = (h << 13) | (h >>> 19); }
      return function () {
        h = Math.imul(h ^ (h >>> 16), 2246822507); h = Math.imul(h ^ (h >>> 13), 3266489909);
        return ((h ^= h >>> 16) >>> 0) / 4294967296;
      };
    }

    function round(x, px, py, pw, ph, r) {
      x.beginPath();
      x.moveTo(px + r, py);
      x.arcTo(px + pw, py, px + pw, py + ph, r);
      x.arcTo(px + pw, py + ph, px, py + ph, r);
      x.arcTo(px, py + ph, px, py, r);
      x.arcTo(px, py, px + pw, py, r);
      x.closePath();
    }

    const smooth = (a, b, v) => { const t = Math.max(0, Math.min(1, (v - a) / (b - a))); return t * t * (3 - 2 * t); };
    // the metal in n tones, from its shadow to its light
    const tones = (n) => {
      const cs = K.inks.map((h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16)));
      return Array.from({ length: n }, (_, i) => {
        const p = (i / (n - 1)) * (cs.length - 1), k = Math.min(cs.length - 2, Math.floor(p));
        return `rgb(${cs[k].map((v, j) => Math.round(v + (cs[k + 1][j] - v) * (p - k))).join(",")})`;
      });
    };

    // the feather, grown from the person's id: a shaft, quill at the foot
    // and tip at the upper right, and n barbs down each side of it, each a
    // curve from the shaft (p) by c1 to c2. A vane is wide on one side and
    // narrow on the other; its barbs hold together in locks that part here
    // and there, and are loose down at the quill
    function grow(n) {
      const g = seeded(c.id + "/pose"), a = g(), b = g(), d = g(), r = seeded(c.id + "/feather");
      const P = [[505 + a * 60, 588], [575 + b * 60, 455 - b * 20], [735 + d * 40, 262 - a * 30], [890 + b * 34, 60 + d * 8]];
      const broad = 112 + d * 24, narrow = 52 + a * 18, from = 0.15;
      const at = (t) => { const u = 1 - t; return [0, 1].map((i) => u * u * u * P[0][i] + 3 * u * u * t * P[1][i] + 3 * u * t * t * P[2][i] + t * t * t * P[3][i]); };
      const along = (t) => {
        const u = 1 - t, v = [0, 1].map((i) => u * u * (P[1][i] - P[0][i]) + 2 * u * t * (P[2][i] - P[1][i]) + t * t * (P[3][i] - P[2][i])), l = Math.hypot(v[0], v[1]);
        return [v[0] / l, v[1] / l];
      };
      const barbs = [];
      for (const side of [1, -1]) {
        const cuts = [0];
        while (cuts[cuts.length - 1] < 1) { const v = cuts[cuts.length - 1] + 0.035 + 0.15 * r() * r(); cuts.push(v > 0.97 ? 1 : v); }
        const lean = cuts.map(() => r() - 0.5), notch = cuts.map(() => 0.03 + 0.1 * r() * r());
        const parted = new Set(Array.from({ length: side > 0 ? 2 : 1 }, () => 1 + Math.floor(r() * Math.max(1, cuts.length - 3))));
        // the barbs' own small differences come from their own draws, so a
        // small card's feather, with fewer, parts where the large one does
        const w = seeded(c.id + "/barbs" + side);
        for (let i = 0, k = 0; i < n; i++) {
          const q = i / (n - 1);
          while (k < cuts.length - 2 && q > cuts[k + 1]) k++;
          const mid = (q - cuts[k]) / (cuts[k + 1] - cuts[k]), t = from + (0.985 - from) * q;
          const p = at(t), T = along(t), N = [-T[1] * side, T[0] * side];
          const tip = smooth(0.62, 1, q), down = 1 - smooth(0, 0.13, q);
          const reach = (side > 0 ? broad : narrow) * (1 - tip) + (broad + narrow) * 0.42 * tip;
          const body = smooth(-0.04, 0.34, q) * (0.78 + 0.22 * smooth(0.1, 0.7, q));
          const end = Math.pow(Math.max(0, 1 - Math.pow(Math.max(0, (q - 0.5) / 0.5), 2.2)), 0.72);
          const len = reach * (body * (0.1 + 0.9 * end) + 0.03) * (1 + (w() - 0.5) * 0.025) * (1 - notch[k] * Math.pow(Math.abs(mid * 2 - 1), 5)) + down * broad * 0.3 * w();
          const open = (side > 0 ? 0.96 : 0.72) * (1 - 0.8 * smooth(0.45, 1, q)) + lean[k] * 0.1 * (1 - tip) + (0.5 - mid) * 0.06
            + (parted.has(k) ? 0.13 * Math.pow(Math.max(0, 1 - mid * 1.6), 1.5) * (1 - tip * 0.7) : 0) + down * (w() - 0.35) * 0.9;
          const to = (o, e, l) => [o[0] + (T[0] * Math.cos(e) + N[0] * Math.sin(e)) * l, o[1] + (T[1] * Math.cos(e) + N[1] * Math.sin(e)) * l];
          const c1 = to(p, open + 0.34 * (1 - 0.7 * tip), len * 0.46), c2 = to(c1, open - 0.42 * (1 - 0.55 * tip), len * 0.64);
          barbs.push({ p, c1, c2, q, side, down, hold: 0.72 + 0.28 * Math.sin(Math.min(1, Math.max(0, mid)) * Math.PI), j: w() });
        }
      }
      // where the light stands: square to the barbs halfway up each side
      const lit = (side, q, t) => {
        const s = barbs.reduce((m, v) => (v.side === side && (!m || Math.abs(v.q - q) < Math.abs(m.q - q)) ? v : m), null), u = 1 - t;
        return Math.atan2(u * (s.c1[1] - s.p[1]) + t * (s.c2[1] - s.c1[1]), u * (s.c1[0] - s.p[0]) + t * (s.c2[0] - s.c1[0])) + Math.PI / 2;
      };
      return { barbs, at, along, lights: [[lit(1, 0.5, 0.42), 9, 0.8], [lit(-1, 0.62, 0.5), 7, 0.62]] };
    }

    // the feather drawn: a barb is a fine cylinder of metal, brightest where
    // it lies square to the light, so each is cut into short lengths and
    // each length takes the tone its angle gives it, the brighter a little
    // the heavier. No two neighbours are cut at the same places, or the cuts
    // would line up into bands. turn moves the light (radians), as a tilt does
    const grown = [];
    function feather(x, lite, turn) {
      const f = grown[+!!lite] || (grown[+!!lite] = grow(lite ? 120 : 330));
      const inks = tones(lite ? 9 : 26), M1 = inks.length - 1, seg = lite ? 4 : 12, heavy = lite ? 2.3 : 0.95;
      const lights = f.lights.map(([a, k, amt]) => [Math.cos(a + turn), Math.sin(a + turn), k, amt]);
      const cut = inks.map(() => []);
      for (const s of f.barbs) {
        let px = s.p[0], py = s.p[1], was = 0;
        for (let i = 1; i <= seg; i++) {
          const t = i < seg ? (i - s.j * 0.9) / seg : 1, u = 1 - t, m = (was + t) / 2;
          was = t;
          const nx = u * u * s.p[0] + 2 * u * t * s.c1[0] + t * t * s.c2[0], ny = u * u * s.p[1] + 2 * u * t * s.c1[1] + t * t * s.c2[1];
          const dx = nx - px, dy = ny - py, l = Math.hypot(dx, dy) || 1;
          let v = 0.1;
          for (const [lx, ly, k, amt] of lights) { const d = (dx * lx + dy * ly) / l; v += amt * Math.pow(Math.max(0, 1 - d * d), k); }
          v *= (0.8 + 0.2 * s.j) * (1 - 0.3 * m * m * m) * (1 - 0.5 * s.down) * s.hold;
          // a hair past its end, so no gap shows between two lengths
          cut[Math.max(0, Math.min(M1, Math.round(v * M1)))].push(px, py, nx + dx * 0.04, ny + dy * 0.04);
          px = nx; py = ny;
        }
      }
      x.lineCap = "butt";
      cut.forEach((e, i) => {
        if (!e.length) return;
        x.beginPath();
        for (let j = 0; j < e.length; j += 4) { x.moveTo(e[j], e[j + 1]); x.lineTo(e[j + 2], e[j + 3]); }
        x.lineWidth = heavy * (0.62 + (0.76 * i) / M1);
        x.strokeStyle = inks[i];
        x.stroke();
      });
      // the shaft, thinning to nothing at the tip
      const n = lite ? 30 : 90, out = [], home = [];
      for (let i = 0; i <= n; i++) {
        const t = i / n, p = f.at(t), T = f.along(t);
        const h = 2.3 * (0.18 + 0.82 * Math.pow(1 - t, 0.8)) * smooth(-0.01, 0.05, t) * Math.min(1, (1 - t) / 0.05);
        out.push([p[0] - T[1] * h, p[1] + T[0] * h]);
        home.unshift([p[0] + T[1] * h, p[1] - T[0] * h]);
      }
      x.beginPath();
      out.concat(home).forEach((p, i) => (i ? x.lineTo(p[0], p[1]) : x.moveTo(p[0], p[1])));
      x.closePath();
      x.fillStyle = inks[Math.round(M1 * 0.86)];
      x.fill();
    }

    const birdPath = typeof Path2D === "function" ? new Path2D(BIRD) : null;
    // the house's bird at (px, py), size wide
    function bird(x, px, py, size, ink) {
      if (!birdPath) return;
      x.save();
      x.translate(px, py);
      x.scale(size / 44, size / 44);
      x.fillStyle = ink;
      x.fill(birdPath, "evenodd");
      x.restore();
    }

    const type = (size, weight) => `${weight || 400} ${size}px ${SERIF}`;
    const CJK = /[　-鿿＀-￯]/;
    function fit(x, s, max) {
      s = String(s || "");
      if (x.measureText(s).width <= max) return s;
      const a = Array.from(s);
      while (a.length > 1 && x.measureText(a.join("") + "…").width > max) a.pop();
      return a.join("").trimEnd() + "…";
    }
    // a line with its letters gap apart; one that won't fit so is set close,
    // and shortened if it still won't
    function apart(x, s, px, py, gap, max) {
      const a = Array.from(s), ws = a.map((ch) => x.measureText(ch).width);
      if (ws.reduce((m, v) => m + v, 0) + gap * (a.length - 1) > max) return x.fillText(fit(x, s, max), px, py);
      a.forEach((ch, i) => { x.fillText(ch, px, py); px += ws[i] + gap; });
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

    // the name, as large as it fits; one all in Chinese or Japanese is set
    // a size down and a little apart, as its characters fill their squares
    function name(x, px, py, size, max) {
      const square = Array.from(c.name).every((ch) => CJK.test(ch));
      if (square) size = Math.round(size * 0.82);
      const gap = () => (square ? size * 0.1 : 0);
      x.font = type(size, 300);
      while (size > 32 && x.measureText(c.name).width + gap() * (c.name.length - 1) > max) { size -= 2; x.font = type(size, 300); }
      if (square) apart(x, c.name, px, py, gap(), max);
      else x.fillText(fit(x, c.name, max), px, py);
    }

    function lacquer(x, ground) {
      round(x, 0, 0, W, H, R);
      x.clip();
      x.fillStyle = ground;
      x.fillRect(0, 0, W, H);
      x.textBaseline = "alphabetic";
      x.textAlign = "left";
    }

    function front(x, lite, turn) {
      x.save();
      lacquer(x, K.sky);
      feather(x, lite, turn || 0);
      // the house
      bird(x, M, 58, 40, K.inks[3]);
      x.fillStyle = K.ink;
      x.font = type(27, 300);
      x.fillText("magpie", M + 52, 89);
      // the person, and their number at the line's other end
      name(x, M, H - 110, 66, 440);
      x.fillStyle = K.dim;
      if (w.role) {
        x.font = type(20);
        apart(x, w.role, M, H - 64, CJK.test(w.role) ? 4 : 0.6, 440);
      }
      x.font = type(23, 300);
      x.textAlign = "right";
      x.fillText("No. " + no, W - M, H - 64);
      x.restore();
    }

    function back(x) {
      x.save();
      lacquer(x, K.paper);
      // who: the picture, the name, what magpie calls them
      const as = 84, ay = 58, tx = M + as + 26, tw = W - M - tx;
      x.save();
      x.beginPath(); x.arc(M + as / 2, ay + as / 2, as / 2, 0, Math.PI * 2);
      x.fillStyle = K.rule;
      x.fill();
      x.clip();
      if (assets.face) x.drawImage(assets.face, M, ay, as, as);
      else {
        x.fillStyle = K.ink;
        x.font = type(40, 300);
        x.textAlign = "center";
        x.fillText(Array.from(c.name)[0].toUpperCase(), M + as / 2, ay + as / 2 + 13);
        x.textAlign = "left";
      }
      x.restore();
      x.fillStyle = K.ink;
      name(x, tx, ay + 42, 46, tw);
      x.font = type(18);
      x.fillStyle = K.dim;
      x.fillText(fit(x, [w.role, handle].filter(Boolean).join("  ·  "), tw), tx, ay + 74);
      // what they built, newest first: each its version, and its words on
      // up to two lines, as many as the card has room for
      x.fillStyle = K.rule;
      x.fillRect(M, 186, W - 2 * M, 1);
      const lines = c.lines || [], foot = H - 116;
      x.font = type(17);
      const vw = Math.min(200, Math.max(120, ...lines.slice(0, 3).map((l) => x.measureText(l.v).width + 36)));
      let y = 236, shown = 0;
      for (const l of lines) {
        x.font = type(20, 300);
        const rows = wrap(x, l.t, W - 2 * M - vw, 2), need = (rows.length - 1) * 30;
        if (shown === 3 || (shown && y + need > foot - 24)) break;
        x.fillStyle = K.ink;
        rows.forEach((row, i) => x.fillText(row, M + vw, y + i * 30));
        x.font = type(17);
        x.fillStyle = K.dim;
        x.fillText(fit(x, l.v, vw - 20), M, y);
        y += need + 48;
        shown++;
      }
      const more = (c.count || lines.length) - shown;
      if (more > 0) {
        x.font = type(17);
        x.fillStyle = K.dim;
        x.fillText(fit(x, w.more.replace("{n}", String(more)), W - 2 * M - vw), M + vw, Math.min(y - 4, foot));
      }
      // the foot: where the card lives, since when, and how many releases
      x.fillStyle = K.rule;
      x.fillRect(M, H - 102, W - 2 * M, 1);
      x.font = type(17);
      x.textAlign = "right";
      let at = W - M;
      const pair = (label, v) => {
        x.fillStyle = K.ink;
        x.fillText(v, at, H - 60);
        at -= x.measureText(v).width + 10;
        x.fillStyle = K.dim;
        x.fillText(label, at, H - 60);
        at -= x.measureText(label).width + 32;
      };
      pair(w.releases, String(c.n));
      if (since) pair(w.since, since);
      // the address has all the room the two leave it: cut short, it
      // leads nowhere
      x.textAlign = "left";
      x.fillText(fit(x, "usemagpie.ai/c/" + c.id, at - M), M, H - 60);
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
  // how far the light on the feather has moved, in radians: none at rest
  let gleam = 0;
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

  // the light on the feather follows the tilt: a barb shines where it lies
  // square to the light, so as the card leans the bright band runs along
  // the vane. Eased toward the tilt as the card itself is (.cc-flip), and
  // back to none, where the front is what it was drawn as
  let toward = 0, gleaming = 0;
  function follow() {
    gleaming = 0;
    const d = toward - gleam;
    gleam = Math.abs(d) < 0.004 ? toward : gleam + d * 0.22;
    paint(0);
    if (gleam !== toward) gleaming = requestAnimationFrame(follow);
  }
  function lean(v) {
    toward = v;
    if (!gleaming && gleam !== toward) gleaming = requestAnimationFrame(follow);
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
    lean((ty - tx) * 0.022);
    light();
  });
  stage.addEventListener("pointerleave", () => {
    tx = RX;
    ty = RY;
    card.style.removeProperty("--rx");
    card.style.removeProperty("--ry");
    card.classList.remove("cc-lit");
    rest(true);
    lean(0);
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
