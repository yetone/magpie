// A contributor's card (cards.js serves the page, its data in #cc-data).
// The front is a painting in the manner of a scroll's: a magpie perched on
// a branch of plum in flower before the moon (喜鹊登梅, a magpie on the
// plum, the old picture of good news), with the paper left empty around
// it, the house's name small in a corner, and the person's name and number
// set in a serif along the foot beside a seal. The branch, its twigs and
// flowers, the moon and the bird's place are all grown from the person's
// id, so no two cards are alike. The back, on the same paper, says who
// they are, what they built, newest first, and since when. The colours
// are the card's edition (editionOf): night for those who built the most,
// snow for those who built a few things, and one of four seasons for
// everyone else. It tilts under a mouse, turns over on a click, and saves
// as one picture of both sides.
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
  // each edition's colours, few and quiet, as a print's inks are: the
  // front's ground (sky) and its moon; the branch's ink; a flower's petal,
  // the fine line around it and its stamens; the bird and its white; the
  // front's lettering and its quieter second; the seal; the back's paper,
  // its lettering, its quieter second and its rules; and the card's core,
  // seen at its edge
  const EDITION = {
    night: { sky: "#131315", moon: "#e2d2a8", branch: "#5b5145", bloom: "#f1e9d4", petal: "#a8936a", heart: "#c9a660", bird: "#0a0a0b", white: "#efe8d6", ink: "#ece2c8", dim: "#8f8670", seal: "#a7442f", paper: "#141416", text: "#ebe3cf", soft: "#8c846f", rule: "rgba(235,227,207,0.12)", core: [22, 22, 24], shade: "#000" },
    snow: { sky: "#eceeef", moon: "#fafafa", branch: "#2e3339", bloom: "#ffffff", petal: "#8e99a3", heart: "#5f6b75", bird: "#1a1f25", white: "#ffffff", ink: "#1a1f25", dim: "#6c757d", seal: "#b1402e", paper: "#fafaf9", text: "#1a1f25", soft: "#78818a", rule: "rgba(26,31,37,0.1)", core: [236, 236, 234], shade: "#2c3239" },
    pine: { sky: "#273d34", moon: "#e9dfc7", branch: "#101a15", bloom: "#f4eddf", petal: "#a89e85", heart: "#c99c55", bird: "#0c1410", white: "#f4eddf", ink: "#efe7d5", dim: "#9caea3", seal: "#b0452f", paper: "#fbfaf6", text: "#1d2a24", soft: "#6f7c75", rule: "rgba(29,42,36,0.1)", core: [236, 235, 230], shade: "#0f1a15" },
    blush: { sky: "#ecdcd4", moon: "#f9f2ee", branch: "#47302a", bloom: "#fffaf7", petal: "#c28c80", heart: "#ad5446", bird: "#241a17", white: "#fffaf7", ink: "#3a2824", dim: "#85675f", seal: "#b0402f", paper: "#fdfaf8", text: "#3a2824", soft: "#8c7670", rule: "rgba(58,40,36,0.1)", core: [240, 236, 234], shade: "#3a2420" },
    sand: { sky: "#ebe0cb", moon: "#f8f2e6", branch: "#3d2e22", bloom: "#fffbf2", petal: "#bb9772", heart: "#b2643c", bird: "#211a14", white: "#fffbf2", ink: "#3a2c1f", dim: "#7d6852", seal: "#ad432c", paper: "#fcfaf5", text: "#3a2c1f", soft: "#8a7b6c", rule: "rgba(58,44,31,0.1)", core: [240, 237, 230], shade: "#3a2a18" },
    dusk: { sky: "#27324a", moon: "#ece3cb", branch: "#0e1320", bloom: "#f4eee2", petal: "#a7a497", heart: "#d09a6a", bird: "#0d1220", white: "#f4eee2", ink: "#efe8d7", dim: "#a6aebd", seal: "#b04a33", paper: "#fbfaf7", text: "#1f2635", soft: "#717989", rule: "rgba(31,38,53,0.1)", core: [236, 236, 232], shade: "#121824" },
  };
  // the ground a card lies on, in a picture of it and on its page: one
  // quiet stone colour for every card, as a card is shown on a counter
  const GROUND = "#e8e6e1";

  // the serif the name and number are set in (Newsreader, OFL,
  // fonts/), loaded beside this script; a card drawn before it has come
  // is drawn again once it has (fonts, below). Chinese and Japanese fall
  // to the system's serif
  const SERIF = '"Newsreader", "Songti SC", "STSong", "Noto Serif CJK SC", "Source Han Serif SC", "Noto Serif SC", "Hiragino Mincho ProN", "Yu Mincho", Georgia, serif';
  let fonts = Promise.resolve();
  try {
    const here = document.currentScript && document.currentScript.src;
    if (here && typeof FontFace === "function" && document.fonts) {
      const faces = [["newsreader.woff2", "normal"], ["newsreader-italic.woff2", "italic"]].map(([f, style]) => new FontFace("Newsreader", `url(${new URL("fonts/" + f, here).href})`, { style }));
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
    const SANS = '-apple-system, BlinkMacSystemFont, "SF Pro Display", "Inter", "Segoe UI", "PingFang SC", "Hiragino Sans", "Microsoft YaHei", "Noto Sans CJK SC", system-ui, sans-serif';
    const MONO = 'ui-monospace, "SF Mono", "JetBrains Mono", Menlo, Consolas, monospace';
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

    const quad = (a, b, d) => (t) => {
      const u = 1 - t;
      return [u * u * a[0] + 2 * u * t * b[0] + t * t * d[0], u * u * a[1] + 2 * u * t * b[1] + t * t * d[1]];
    };
    // a point along a broken line, t from 0 to 1 by length: a plum's
    // twigs turn at an angle, never in a curve
    const polyline = (pts) => {
      const seg = [];
      let all = 0;
      for (let i = 1; i < pts.length; i++) { const l = Math.hypot(pts[i][0] - pts[i - 1][0], pts[i][1] - pts[i - 1][1]); seg.push(l); all += l; }
      return (t) => {
        let d = t * all;
        for (let i = 0; i < seg.length; i++) {
          if (d <= seg[i] || i === seg.length - 1) {
            const k = seg[i] ? Math.min(1, d / seg[i]) : 0, a = pts[i], b = pts[i + 1];
            return [a[0] + (b[0] - a[0]) * k, a[1] + (b[1] - a[1]) * k];
          }
          d -= seg[i];
        }
        return pts[pts.length - 1];
      };
    };

    // the bird in its own 44 units: where its belly meets a perch, and
    // the box it fills
    const FOOT = [24.6, 37.9];

    // the painting, grown once from the person's id: the moon, the limb
    // in from the right edge rising to the left, the bird perched on it
    // before the moon, the twigs off the limb, the straight young shoots a
    // plum puts up, and the flowers, buds and falling petals
    const scene = (() => {
      const r = seeded(c.id + "/scene");
      const moon = { x: 640 + r() * 80, y: 250 + r() * 30, r: 148 + r() * 26 };
      const b0 = [W + 30, 392 + r() * 46], b1 = [770 + r() * 60, 330 + r() * 50], b2 = [330 + r() * 90, 196 + r() * 54];
      const at = quad(b0, b1, b2);
      const w0 = 30 + r() * 6, w1 = 3.5;
      const width = (t) => w0 + (w1 - w0) * Math.pow(t, 0.8);
      // the perch: the limb under the moon's middle, a little to its right
      const px = moon.x + (r() - 0.3) * 50;
      let lo = 0, hi = 1;
      for (let i = 0; i < 30; i++) { const m = (lo + hi) / 2; if (at(m)[0] > px) lo = m; else hi = m; }
      const pt = (lo + hi) / 2, perch = at(pt);
      const bs = 178 + r() * 26;
      const bird = { s: bs, x: perch[0] - FOOT[0] * (bs / 44), y: perch[1] - width(pt) * 0.32 - FOOT[1] * (bs / 44) };
      const box = { l: bird.x + 0.08 * bs, r: bird.x + 0.98 * bs, t: bird.y + 0.12 * bs, b: bird.y + 0.88 * bs };
      const inBird = (p, pad) => p[0] > box.l - pad && p[0] < box.r + pad && p[1] > box.t - pad && p[1] < box.b + pad;
      // where nothing of the painting goes: the house's name, the person's
      // name and number along the foot
      const clear = (p) => p[1] < 128 || (p[1] > 478 && p[0] < 600) || p[1] > 500 || p[0] < 70;

      // twigs: off the limb at an angle, turning once or twice
      const twigs = [];
      const n = 4 + Math.floor(r() * 2);
      for (let i = 0; i < n; i++) {
        const t = 0.12 + (i + 0.15 + r() * 0.7) * (0.8 / n);
        if (Math.abs(t - pt) < 0.06) continue;
        const from = at(t), d = at(Math.min(1, t + 0.01)), dir = Math.atan2(d[1] - from[1], d[0] - from[0]);
        const up = i % 2 === 0 || from[1] > 360 ? -1 : 1;
        let ang = dir + up * (0.55 + r() * 0.45);
        const pts = [from];
        let p = from, len = 64 + r() * 58;
        const turns = 2 + Math.floor(r() * 2);
        for (let k = 0; k < turns; k++) {
          let q = [p[0] + Math.cos(ang) * len, p[1] + Math.sin(ang) * len];
          if (clear(q) || inBird(q, 10)) { ang -= up * 0.6; q = [p[0] + Math.cos(ang) * len * 0.6, p[1] + Math.sin(ang) * len * 0.6]; }
          if (clear(q)) break;
          pts.push(q);
          p = q;
          ang += (r() - 0.5) * 0.9;
          len *= 0.7 + r() * 0.15;
        }
        if (pts.length > 1) twigs.push({ pts, w0: Math.max(3, width(t) * 0.42), w1: 1.4 });
      }
      // the young shoots: long, straight, thin, upward
      const shoots = [];
      for (let i = 0; i < 2; i++) {
        const t = 0.35 + r() * 0.5, from = at(t);
        const ang = -Math.PI / 2 - 0.15 - r() * 0.5, len = 90 + r() * 90;
        let to = [from[0] + Math.cos(ang) * len, from[1] + Math.sin(ang) * len];
        if (to[1] < 140) { const k = (from[1] - 140) / (from[1] - to[1]); to = [from[0] + (to[0] - from[0]) * k, 140]; }
        if (!inBird(to, 6)) shoots.push({ pts: [from, to], w0: 3.2, w1: 1 });
      }
      // the flowers: open ones, half open, buds; most at the twigs' ends
      // and turns, a few along the limb, none over the bird's head
      const blooms = [];
      const put = (p, kind, s, spread) => {
        const q = [p[0] + (r() - 0.5) * spread, p[1] + (r() - 0.5) * spread];
        if (inBird(q, -6) || clear(q)) return;
        blooms.push({ x: q[0], y: q[1], s, kind, turn: r() * Math.PI * 2 });
      };
      const pick = () => { const v = r(); return v < 0.58 ? "open" : v < 0.82 ? "half" : "bud"; };
      const size = (kind) => (kind === "bud" ? 7 + r() * 3 : 15 + r() * 9);
      for (const tw of twigs) {
        const end = tw.pts[tw.pts.length - 1];
        put(end, "bud", 7 + r() * 2, 4);
        for (let k = 1; k < tw.pts.length; k++) { const kd = pick(); put(tw.pts[k], kd, size(kd), 18); }
        const mid = polyline(tw.pts)(0.4 + r() * 0.3), kd = pick();
        put(mid, kd, size(kd), 14);
      }
      for (const sh of shoots) { put(sh.pts[1], "bud", 6.5, 2); put(polyline(sh.pts)(0.55), "bud", 6, 6); }
      put(b2, "bud", 7, 3);
      for (let i = 0; i < 6; i++) { const kd = pick(); put(at(0.35 + r() * 0.62), kd, size(kd), 22); }
      // what is in the air: petals falling (stars by night, snow on snow)
      const air = [];
      for (let i = 0; i < 9; i++) {
        const p = [360 + r() * 560, 150 + r() * 320];
        if (Math.hypot(p[0] - moon.x, p[1] - moon.y) < moon.r + 10 || inBird(p, 10) || clear(p)) continue;
        air.push({ x: p[0], y: p[1], s: 0.6 + r() * 0.7, turn: r() * Math.PI });
      }
      // the moss dots a painter puts along an old limb
      const moss = [];
      for (let i = 0; i < 9; i++) { const t = 0.05 + r() * 0.55; moss.push({ t, side: r() < 0.5 ? -1 : 1, s: 1.6 + r() * 1.8 }); }
      // the paper's grain
      const grain = [];
      for (let i = 0; i < 2600; i++) grain.push([r() * W, r() * H, r() < 0.5]);
      return { moon, at, width, bird, twigs, shoots, blooms, air, moss, grain, perch };
    })();

    let birdPath = null, birdBody = null;
    if (typeof Path2D === "function") {
      birdPath = new Path2D(BIRD);
      birdBody = new Path2D(BIRD.slice(0, BIRD.indexOf("Z") + 1));
    }
    // the bird at (px, py), size wide: its white first under the whole
    // outline, then the bird with its patches cut out
    function bird(x, px, py, size, ink, white) {
      if (!birdPath) return;
      x.save();
      x.translate(px, py);
      x.scale(size / 44, size / 44);
      if (white) { x.fillStyle = white; x.fill(birdBody); }
      x.fillStyle = ink;
      x.fill(birdPath, "evenodd");
      x.restore();
    }

    // a stroke that thins along its way, as a brush's does: one outline,
    // its sides a little uneven, drawn as one shape so it has no joins
    function brush(x, pt, w0, w1, steps, r, ease) {
      const L = [], Rt = [];
      let wob = 0;
      for (let i = 0; i <= steps; i++) {
        const t = i / steps, p = pt(t);
        const a = pt(Math.max(0, t - 0.5 / steps)), b = pt(Math.min(1, t + 0.5 / steps));
        let dx = b[0] - a[0], dy = b[1] - a[1];
        const l = Math.hypot(dx, dy) || 1;
        dx /= l; dy /= l;
        wob = wob * 0.6 + (r ? (r() - 0.5) * 0.24 : 0);
        const ww = (w0 + (w1 - w0) * (ease ? ease(t) : t)) * (1 + wob) / 2;
        L.push([p[0] - dy * ww, p[1] + dx * ww]);
        Rt.push([p[0] + dy * ww, p[1] - dx * ww]);
      }
      x.beginPath();
      x.moveTo(L[0][0], L[0][1]);
      for (const q of L) x.lineTo(q[0], q[1]);
      for (let i = Rt.length - 1; i >= 0; i--) x.lineTo(Rt[i][0], Rt[i][1]);
      x.closePath();
      x.fill();
      const end = pt(1);
      x.beginPath();
      x.arc(end[0], end[1], w1 / 2, 0, Math.PI * 2);
      x.fill();
    }

    // a plum flower drawn as a painter outlines one (圈花): five round
    // petals, each with a fine line, the later over the earlier, and
    // stamens from the heart; half open, three petals and the stamens
    // above them; a bud, one round in its cup
    function flower(x, f, lite) {
      const line = Math.max(0.9, f.s * 0.06);
      x.lineWidth = line;
      x.strokeStyle = K.petal;
      if (f.kind === "bud") {
        x.fillStyle = K.bloom;
        x.beginPath(); x.arc(f.x, f.y, f.s * 0.62, 0, Math.PI * 2); x.fill();
        if (!lite) x.stroke();
        x.fillStyle = K.branch;
        x.beginPath(); x.ellipse(f.x + Math.cos(f.turn) * f.s * 0.5, f.y + Math.sin(f.turn) * f.s * 0.5, f.s * 0.36, f.s * 0.26, f.turn, 0, Math.PI * 2); x.fill();
        return;
      }
      const open = f.kind === "open";
      const petals = open ? 5 : 3, spread = open ? (Math.PI * 2) / 5 : 0.82;
      const pr = f.s * (open ? 0.5 : 0.48), pd = f.s * (open ? 0.56 : 0.36);
      for (let k = 0; k < petals; k++) {
        const a = open ? f.turn + k * spread : f.turn + (k - 1) * spread;
        x.fillStyle = K.bloom;
        x.beginPath(); x.arc(f.x + Math.cos(a) * pd, f.y + Math.sin(a) * pd, pr, 0, Math.PI * 2); x.fill();
        if (!lite) x.stroke();
      }
      if (!open) {
        // the cup it opens from
        x.fillStyle = K.branch;
        x.beginPath(); x.ellipse(f.x - Math.cos(f.turn) * f.s * 0.12, f.y - Math.sin(f.turn) * f.s * 0.12, f.s * 0.3, f.s * 0.2, f.turn + Math.PI / 2, 0, Math.PI * 2); x.fill();
      }
      x.fillStyle = K.heart;
      x.strokeStyle = K.heart;
      if (lite) { x.beginPath(); x.arc(f.x, f.y, f.s * 0.16, 0, Math.PI * 2); x.fill(); return; }
      const n = open ? 9 : 5;
      x.lineWidth = Math.max(0.7, f.s * 0.035);
      for (let k = 0; k < n; k++) {
        const a = open ? f.turn + 0.3 + (k * Math.PI * 2) / n : f.turn + (k - (n - 1) / 2) * 0.26;
        const len = f.s * (open ? 0.42 + (k % 3) * 0.07 : 0.62 + (k % 2) * 0.12);
        const ex = f.x + Math.cos(a) * len, ey = f.y + Math.sin(a) * len;
        x.beginPath(); x.moveTo(f.x, f.y); x.lineTo(ex, ey); x.stroke();
        x.beginPath(); x.arc(ex, ey, Math.max(0.9, f.s * 0.055), 0, Math.PI * 2); x.fill();
      }
      x.beginPath(); x.arc(f.x, f.y, f.s * 0.09, 0, Math.PI * 2); x.fill();
    }

    // what is in the air: petals falling in the seasons, a few stars by
    // night, snow on snow; kept out of the moon
    function air(x, list) {
      for (const p of list) {
        if (edition === "night") {
          x.fillStyle = K.moon;
          x.globalAlpha = 0.25 + p.s * 0.3;
          x.beginPath(); x.arc(p.x, p.y, 0.9 + p.s * 1.1, 0, Math.PI * 2); x.fill();
        } else if (edition === "snow") {
          x.fillStyle = K.white;
          x.beginPath(); x.arc(p.x, p.y, 2 + p.s * 2.4, 0, Math.PI * 2); x.fill();
        } else {
          x.fillStyle = K.bloom;
          x.strokeStyle = K.petal;
          x.lineWidth = 0.8;
          x.beginPath(); x.ellipse(p.x, p.y, 4 + p.s * 3.4, 2.8 + p.s * 2, p.turn, 0, Math.PI * 2); x.fill(); x.stroke();
        }
        x.globalAlpha = 1;
      }
    }

    // a fine grain over the whole side, as on printed card stock
    function grain(x) {
      // faint enough that no one grain moves a colour more than a few
      // steps (card.browser.mjs reads the sky at one pixel)
      x.globalAlpha = 0.022;
      for (const [gx, gy, light] of scene.grain) {
        x.fillStyle = light ? "#fff" : "#000";
        x.fillRect(gx, gy, 1.2, 1.2);
      }
      x.globalAlpha = 1;
    }

    // the seal: the house's bird cut out of a square of red, as a painter
    // stamps a finished picture
    function seal(x, px, py, s, ground) {
      x.fillStyle = K.seal;
      round(x, px, py, s, s, s * 0.05);
      x.fill();
      // the bird's own box is 44 square, its middle at 22, 22
      const k = 0.74;
      bird(x, px + s / 2 - 22 * (s * k) / 44, py + s / 2 - 22 * (s * k) / 44, s * k, ground);
    }

    // letters set apart, as a card's small capitals are; text with no
    // spaces between words (Chinese, Japanese) is set as written
    const CJK = /[　-鿿＀-￯]/;
    const caps = (s) => (CJK.test(s) ? s : s.toUpperCase());
    function spaced(x, s, px, py, gap, align) {
      if (CJK.test(s)) gap = 0;
      const ws = Array.from(s, (ch) => x.measureText(ch).width);
      const all = ws.reduce((a, b) => a + b, 0) + gap * (ws.length - 1);
      let at = align === "right" ? px - all : align === "center" ? px - all / 2 : px;
      const was = x.textAlign;
      x.textAlign = "left";
      Array.from(s).forEach((ch, i) => { x.fillText(ch, at, py); at += ws[i] + gap; });
      x.textAlign = was;
      return all;
    }
    function fit(x, s, max) {
      s = String(s || "");
      if (x.measureText(s).width <= max) return s;
      let a = Array.from(s);
      while (a.length > 1 && x.measureText(a.join("") + "…").width > max) a.pop();
      return a.join("").trimEnd() + "…";
    }
    function span(x, s, gap) {
      if (CJK.test(s)) return x.measureText(s).width;
      const a = Array.from(s);
      return a.reduce((n, ch) => n + x.measureText(ch).width, 0) + gap * (a.length - 1);
    }
    // small type in Chinese or Japanese is set a size up, as it reads smaller
    const sm = (px, s) => (CJK.test(s) ? Math.round(px * 1.3) : px);
    // a line set wide, shortened to fit when it won't
    function line(x, s, px, py, gap, max, align) {
      if (span(x, s, gap) <= max) return spaced(x, s, px, py, gap, align);
      const t = fit(x, s, max), was = x.textAlign;
      x.textAlign = align || "left";
      x.fillText(t, px, py);
      x.textAlign = was;
      return x.measureText(t).width;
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

    const assets = { bird: null, face: null };

    const since = (() => {
      if (!c.since) return "";
      if (!c.since.t) return c.since.v;
      const d = new Date(c.since.t * 1000);
      // the whole day, year first: "10/26" read as October 26th (erlinerd)
      return `${c.since.v}  ${d.toISOString().slice(0, 10)}`;
    })();
    const handle = c.github ? `@${c.github}` : c.x ? `@${c.x}` : "";

    // the number, as a print's is: "No." in italic, the figures upright
    function number(x, px, py, size, ink, soft) {
      x.font = `400 ${size}px ${SERIF}`;
      const nw = x.measureText(no).width;
      x.font = `italic 400 ${Math.round(size * 0.62)}px ${SERIF}`;
      const lw = x.measureText("No.").width;
      x.textAlign = "left";
      x.fillStyle = soft;
      x.fillText("No.", px - nw - lw - size * 0.18, py);
      x.font = `400 ${size}px ${SERIF}`;
      x.fillStyle = ink;
      x.fillText(no, px - nw, py);
      return nw + lw + size * 0.18;
    }

    function front(x, lite) {
      const s = scene;
      x.save();
      round(x, 0, 0, W, H, R);
      x.clip();
      x.fillStyle = K.sky;
      x.fillRect(0, 0, W, H);
      x.fillStyle = K.moon;
      x.beginPath(); x.arc(s.moon.x, s.moon.y, s.moon.r, 0, Math.PI * 2); x.fill();
      const r = seeded(c.id + "/brush");
      // the limb, then its twigs and shoots
      x.fillStyle = K.branch;
      brush(x, s.at, s.width(0), s.width(1), lite ? 14 : 48, r, (t) => Math.pow(t, 0.8));
      for (const tw of s.twigs) brush(x, polyline(tw.pts), tw.w0, tw.w1, lite ? 6 : 20, r);
      for (const sh of s.shoots) brush(x, polyline(sh.pts), sh.w0, sh.w1, lite ? 3 : 10, r);
      if (!lite) {
        // the dry brush (飞白): the paper showing through along the limb
        x.strokeStyle = K.sky;
        x.lineCap = "round";
        for (const [k, a] of [[0.22, 0.22], [-0.18, 0.14]]) {
          x.globalAlpha = a;
          x.beginPath();
          for (let i = 0; i <= 30; i++) {
            const t = 0.02 + i * 0.016, p = s.at(t), q = s.at(t + 0.004);
            let dx = q[0] - p[0], dy = q[1] - p[1];
            const l = Math.hypot(dx, dy) || 1;
            const o = s.width(t) * k;
            const px = p[0] - (dy / l) * o, py = p[1] + (dx / l) * o;
            if (i) x.lineTo(px, py); else x.moveTo(px, py);
          }
          x.lineWidth = 1.6;
          x.stroke();
        }
        x.globalAlpha = 1;
        // moss dots on the old wood
        x.fillStyle = K.branch;
        for (const m of s.moss) {
          const p = s.at(m.t), q = s.at(m.t + 0.01);
          const l = Math.hypot(q[0] - p[0], q[1] - p[1]) || 1;
          const o = s.width(m.t) * 0.5 + m.s * 0.6;
          x.beginPath(); x.arc(p[0] + (m.side * -(q[1] - p[1]) / l) * o, p[1] + (m.side * (q[0] - p[0]) / l) * o, m.s, 0, Math.PI * 2); x.fill();
        }
      }
      for (const f of s.blooms) if (!lite || f.kind !== "bud" || f.s > 6.5) flower(x, f, lite);
      bird(x, s.bird.x, s.bird.y, s.bird.s, K.bird, K.white);
      if (!lite) air(x, s.air);
      x.textBaseline = "alphabetic";
      // the house, small, and what the card is
      x.fillStyle = K.ink;
      x.font = `600 24px ${SANS}`;
      const hw = spaced(x, "magpie", M, 92, 1.1);
      x.fillStyle = K.dim;
      x.fillRect(M + hw + 16, 75, 1, 21);
      x.font = `500 ${sm(11.5, w.contributor)}px ${SANS}`;
      line(x, caps(w.contributor), M + hw + 33, 91, 3.2, 300);
      // the person, along the foot, and the seal and number at its end
      const sealS = 40;
      x.font = `400 30px ${SERIF}`;
      const nw = x.measureText(no).width + 30 * 0.62 * 1.6 + 6;
      const room = W - 2 * M - nw - 48;
      let size = 64;
      x.font = `400 ${size}px ${SERIF}`;
      while (size > 34 && span(x, c.name, 0) > room) { size -= 2; x.font = `400 ${size}px ${SERIF}`; }
      x.fillStyle = K.ink;
      line(x, c.name, M, w.role ? 534 : 568, 0, room);
      if (w.role) {
        x.font = `500 ${sm(12.5, w.role)}px ${SANS}`;
        x.fillStyle = K.dim;
        line(x, caps(w.role), M, 569, 2.8, room);
      }
      number(x, W - M, 569, 30, K.ink, K.dim);
      seal(x, W - M - sealS, 486, sealS, K.sky);
      if (!lite) grain(x);
      x.restore();
    }

    function back(x, lite) {
      x.save();
      round(x, 0, 0, W, H, R);
      x.clip();
      x.fillStyle = K.paper;
      x.fillRect(0, 0, W, H);
      x.textBaseline = "alphabetic";
      // the house, and the number
      bird(x, M - 2, 62, 34, K.text);
      x.font = `600 22px ${SANS}`;
      x.fillStyle = K.text;
      spaced(x, "magpie", M + 40, 88, 1.1);
      number(x, W - M, 88, 28, K.text, K.soft);
      // who: the picture, the name, what magpie calls them
      const ay = 148, as = 76;
      x.save();
      x.beginPath(); x.arc(M + as / 2, ay + as / 2, as / 2, 0, Math.PI * 2);
      x.fillStyle = K.rule;
      x.fill();
      x.clip();
      if (assets.face) x.drawImage(assets.face, M, ay, as, as);
      else {
        x.fillStyle = K.soft;
        x.font = `400 36px ${SERIF}`;
        x.textAlign = "center";
        x.fillText(Array.from(c.name)[0].toUpperCase(), M + as / 2, ay + as / 2 + 12);
        x.textAlign = "left";
      }
      x.restore();
      const tx = M + as + 24, tw = W - M - tx;
      let size = 44;
      x.font = `400 ${size}px ${SERIF}`;
      while (size > 26 && x.measureText(c.name).width > tw) { size -= 2; x.font = `400 ${size}px ${SERIF}`; }
      x.fillStyle = K.text;
      x.fillText(fit(x, c.name, tw), tx, ay + 38);
      const sub = [w.role, handle].filter(Boolean).join("  ·  ");
      x.font = `400 ${sm(15, sub)}px ${SANS}`;
      x.fillStyle = K.soft;
      x.fillText(fit(x, sub, tw), tx, ay + 66);
      // what they built, newest first: each its version, and its words on
      // up to two lines, as many as the card has room for
      x.fillStyle = K.rule;
      x.fillRect(M, 258, W - 2 * M, 1);
      x.font = `500 ${sm(11.5, w.built)}px ${SANS}`;
      x.fillStyle = K.soft;
      spaced(x, caps(w.built), M, 294, 3.2);
      const lines = c.lines || [];
      x.font = `400 13px ${MONO}`;
      const vw = Math.min(200, Math.max(108, ...lines.slice(0, 3).map((l) => x.measureText(l.v).width + 28)));
      const tw2 = W - 2 * M - vw, foot = H - 104;
      let y = 330, shown = 0;
      for (const l of lines) {
        x.font = `400 16.5px ${SANS}`;
        const rows = wrap(x, l.t, tw2, 2);
        const need = (rows.length - 1) * 24;
        if (shown && y + need > foot - 22) break;
        x.font = `400 13px ${MONO}`;
        x.fillStyle = K.soft;
        x.fillText(fit(x, l.v, vw - 20), M, y);
        x.font = `400 16.5px ${SANS}`;
        x.fillStyle = K.text;
        rows.forEach((row, i) => x.fillText(row, M + vw, y + i * 24));
        y += need + 38;
        shown++;
        if (shown === 3) break;
      }
      const more = (c.count || lines.length) - shown;
      if (more > 0) {
        x.font = `400 ${sm(13.5, w.more)}px ${SANS}`;
        x.fillStyle = K.soft;
        x.fillText(w.more.replace("{n}", String(more)), M + vw, Math.min(y - 6, foot - 4));
      }
      // the foot: since when, how many releases, and where the card lives
      x.fillStyle = K.rule;
      x.fillRect(M, H - 92, W - 2 * M, 1);
      x.font = `400 13px ${MONO}`;
      x.fillStyle = K.soft;
      x.fillText(fit(x, "usemagpie.ai/c/" + c.id, 330), M, H - 50);
      const label = (s, v, px) => {
        x.font = `400 22px ${SERIF}`;
        x.fillStyle = K.text;
        x.textAlign = "right";
        x.fillText(v, px, H - 49);
        const vw2 = x.measureText(v).width;
        x.font = `500 ${sm(11, s)}px ${SANS}`;
        x.fillStyle = K.soft;
        const lw = spaced(x, caps(s), px - vw2 - 12, H - 50, 2.4, "right");
        x.textAlign = "left";
        return vw2 + 12 + lw;
      };
      let at = W - M;
      at -= label(w.releases, String(c.n), at) + 36;
      if (since) label(w.since, since, at);
      if (!lite) grain(x);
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

  // (GLSL was the old metal cards' foil light, which the deck lit its
  // cards with; a printed card has none)
  window.magpieCard = { art, tierOf, editionOf, EDITION, GROUND, load, portrait, fonts, GLSL: null };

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
  function draw() {
    const scale = (card.clientWidth / W) * (window.devicePixelRatio || 1);
    if (!scale) return;
    // half a real card's thickness: 0.76mm over 85.6mm
    card.style.setProperty("--t", `${(card.clientWidth * 0.0044).toFixed(2)}px`);
    canvases.forEach((cv, i) => {
      cv.width = Math.round(W * scale);
      cv.height = Math.round(H * scale);
      const x = cv.getContext("2d");
      x.setTransform(scale, 0, 0, scale, 0, 0);
      (i ? back : front)(x);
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
      // a printed card's gloss: a soft round highlight
      // (none at rest: only as it tilts or turns)
      f.style.setProperty("--glare", Math.max(0, 0.3 * (spot(dx, dy) - REST) / (1 - REST)).toFixed(3));
      f.style.setProperty("--gx", `${(50 + (i ? 1 : -1) * dx * 260).toFixed(1)}%`);
    });
    // the edge that shows is the one turned toward the screen
    const e = Math.sin(b) > 0 ? [-Math.cos(b), 0, Math.sin(b)] : [Math.cos(b), 0, -Math.sin(b)];
    const k = Math.max(0, e[0] * L[0] + e[2] * L[2]);
    // the edge is the card's core, as a printed card's is: white, or
    // black under night's print, a little lighter where the light meets it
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
    light();
  });
  stage.addEventListener("pointerleave", () => {
    tx = RX;
    ty = RY;
    card.style.removeProperty("--rx");
    card.style.removeProperty("--ry");
    card.classList.remove("cc-lit");
    rest(true);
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
