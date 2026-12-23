// The contributors page's replay: everyone credited, release by release, in
// the order the history went (credits.mjs replay(), served at
// /contributors/replay.json). Each person takes the next place in the shape
// of the bird when a release first credits them, out from its eye, so the
// bird is built a face at a time: the head, then the body, the wing and the
// tail. A later release that credits them again lights them up. The table
// below is the same list in words, and a click on a face goes to that
// person's row (the id renderWall gave it).
//
// Settled faces are packed into shared 2048px sprite atlases (1–2 canvases
// instead of 2,300+ per-face canvases) and drawn into a CSS-composited
// <canvas class="rp-layer"> that zooms/pans via GPU transform3d with zero
// per-frame blit. Only moving overlays (flying newcomers, pulses, rings,
// threads) touch the top canvas.
//
// The camera follows the bird as it grows until the reader takes it: the
// wheel zooms about the cursor (on the page too, unless that wheel is still
// scrolling the page past the box: chen on Discord), a middle-button or left
// drag pans, and two fingers pinch in the full window. Their view holds,
// between the fitted bird and ZOOM_MAX, until a double-click, Esc or 0, or
// the replay starts again, gives the camera back. A drag is never a click.
//
// Also here: a table picture that doesn't load turns into the name's letter.
(() => {
  // --- the table's pictures ---
  const letter = (img) => {
    const s = document.createElement("span");
    s.className = "cw-av";
    s.setAttribute("aria-hidden", "true");
    s.textContent = img.dataset.i || "";
    img.replaceWith(s);
  };
  document.addEventListener("error", (e) => {
    const t = e.target;
    if (t instanceof HTMLImageElement && t.classList.contains("cw-av")) letter(t);
  }, true);
  const swept = () => document.querySelectorAll("img.cw-av").forEach((i) => { if (i.complete && !i.naturalWidth) letter(i); });
  if (document.readyState === "complete") swept(); else addEventListener("load", swept, { once: true });

  const root = document.getElementById("replay");
  if (!root || !window.fetch || !window.ResizeObserver) return;
  const lang = (document.documentElement.lang || "en").slice(0, 2);
  const WORDS = {
    en: {
      label: "How magpie was built: everyone credited, release by release",
      play: "Play", pause: "Pause", time: "Time", sound: "Sound", full: "Fill the window", small: "Exit full window",
      countParts: [" people · ", " releases"],
      who: (n, v) => `${n === 1 ? "1 release" : `${n} releases`} · first in v${v}`,
    },
    zh: {
      label: "magpie 是怎么建起来的：每个版本感谢了谁",
      play: "播放", pause: "暂停", time: "时间", sound: "声音", full: "全屏", small: "退出全屏",
      countParts: [" 人 · ", " 个版本"],
      who: (n, v) => `${n} 个版本 · 首次在 v${v}`,
    },
    ja: {
      label: "magpie ができるまで：リリースごとに名前が載った人",
      play: "再生", pause: "一時停止", time: "時間", sound: "サウンド", full: "ウインドウいっぱいに表示", small: "元のサイズに戻す",
      countParts: [" 人 · ", " リリース"],
      who: (n, v) => `${n} リリース · 初めは v${v}`,
    },
  };
  const W = WORDS[lang] || WORDS.en;
  const num = new Intl.NumberFormat(lang);
  const day = new Intl.DateTimeFormat(lang, { year: "numeric", month: "short", day: "numeric" });
  const still = matchMedia("(prefers-reduced-motion: reduce)");

  // the bird's outline, for the places; without it, a round lattice.
  // Rasterize the SVG <path> directly via Path2D so mobile browsers that
  // default an SVG <img> to 300x150 (2:1) never squish the 44x44 silhouette to
  // 0.5x width when drawImage(img, 0, 0, S, S) runs (chen on Discord).
  const loadImg = (src) => new Promise((ok) => {
    const img = new Image();
    img.onload = () => ok(img);
    img.onerror = () => ok(null);
    img.src = src;
  });
  const outline = fetch("/img/magpie-small.svg")
    .then((r) => (r.ok ? r.text() : ""))
    .then((txt) => {
      const dm = txt.match(/\bd="([^"]+)"/);
      if (!dm || typeof Path2D !== "function") return loadImg("/img/magpie-small.svg");
      const vm = txt.match(/viewBox="([\d.\s-]+)"/);
      const vb = vm ? vm[1].trim().split(/\s+/).map(Number) : [0, 0, 44, 44];
      const [vx, vy, vw, vh] = vb.length === 4 && vb[2] > 0 && vb[3] > 0 ? vb : [0, 0, 44, 44];
      return { path: new Path2D(dm[1]), vx, vy, vw, vh, rule: /fill-rule="evenodd"/i.test(txt) ? "evenodd" : "nonzero" };
    })
    .catch(() => loadImg("/img/magpie-small.svg"));
  fetch("/contributors/replay.json")
    .then((r) => (r.ok ? r.json() : null))
    .then((d) => outline.then((shape) => { if (d && Array.isArray(d.v) && d.v.length && Array.isArray(d.p) && d.p.length) start(d, shape); }))
    .catch(() => {});

  // strong ease-out (the site's curve for things appearing)
  const out = (x) => 1 - Math.pow(1 - x, 3.2);
  const TAU = Math.PI * 2;
  const POP = 220, PULSE = 420, FLY = 320; // ms
  const BPM = 124, STEPS = 256, BARS = STEPS / 16;
  const STEP_MS = 60000 / BPM / 4;
  const MAXPX = 44; // a place's size while there are few, on the page's stage
  const HOLE = 1.6; // the middle (the big bird's eye), kept for the small bird
  const SPRITE = 48; // pixels a loaded face is kept at in the shared atlas
  const ATLAS = 2048;
  const ACOLS = Math.floor(ATLAS / SPRITE); // 42 -> 1,764 circular faces per atlas canvas
  const APER = ACOLS * ACOLS;
  const KICK = .36; // a bar this intense has a beat (contributors-music.js AT.kick)
  const FOUND_BEAT = 700, FOUND_PULSES = 3, FOUND_REST = .45; // the found face's glow (magpieBird.show)
  const ZOOM_MAX = 96; // the reader's closest zoom, px per place (faces are 48px sprites)
  const GLIDE = 240; // ms the camera takes back to the bird, or to a found face
  const HANDS = 160; // ms after the last wheel or drag the layer is redrawn sharp

  // --- the big bird: everyone's place in it ---
  // Fast tight-bbox distance transform + area-estimated binary search (~1.5ms).
  const birdOf = (img, N) => {
    const R = 8, S = 44 * R;
    const mc = document.createElement("canvas");
    mc.width = mc.height = S;
    const mg = mc.getContext("2d", { willReadFrequently: true });
    if (img && img.path) {
      const sc = S / Math.max(img.vw, img.vh);
      const ox = (S - img.vw * sc) / 2 - img.vx * sc;
      const oy = (S - img.vh * sc) / 2 - img.vy * sc;
      mg.setTransform(sc, 0, 0, sc, ox, oy);
      mg.fillStyle = "#000";
      mg.fill(img.path, img.rule);
      mg.setTransform(1, 0, 0, 1, 0, 0);
    } else if (img) {
      const nw = img.naturalWidth || S, nh = img.naturalHeight || S;
      const sc = S / Math.min(nw, nh);
      const dw = nw * sc, dh = nh * sc;
      mg.drawImage(img, (S - dw) / 2, (S - dh) / 2, dw, dh);
    } else {
      return null;
    }
    const a = mg.getImageData(0, 0, S, S).data;
    const D = new Float32Array(S * S);
    let minX = S, maxX = 0, minY = S, maxY = 0, areaPx = 0;
    for (let y = 0; y < S; y++) {
      const row = y * S;
      for (let x = 0; x < S; x++) {
        const i = row + x;
        if (a[i * 4 + 3] > 127) {
          D[i] = 1e4;
          areaPx++;
          if (x < minX) minX = x;
          if (x > maxX) maxX = x;
          if (y < minY) minY = y;
          if (y > maxY) maxY = y;
        }
      }
    }
    if (!areaPx) return null;
    const xStart = Math.max(1, minX), xEnd = Math.min(S - 2, maxX);
    const yStart = Math.max(1, minY), yEnd = Math.min(S - 2, maxY);
    for (let y = yStart; y <= yEnd; y++) {
      const row = y * S;
      for (let x = xStart; x <= xEnd; x++) {
        const i = row + x;
        let v = D[i];
        if (v) {
          let t = D[i - 1] + 1; if (t < v) v = t;
          t = D[i - S] + 1; if (t < v) v = t;
          t = D[i - S - 1] + 1.41; if (t < v) v = t;
          t = D[i - S + 1] + 1.41; if (t < v) v = t;
          D[i] = v;
        }
      }
    }
    let top = 0, topV = 0;
    for (let y = yEnd; y >= yStart; y--) {
      const row = y * S;
      for (let x = xEnd; x >= xStart; x--) {
        const i = row + x;
        let v = D[i];
        if (v) {
          let t = D[i + 1] + 1; if (t < v) v = t;
          t = D[i + S] + 1; if (t < v) v = t;
          t = D[i + S + 1] + 1.41; if (t < v) v = t;
          t = D[i + S - 1] + 1.41; if (t < v) v = t;
          D[i] = v;
          if (v > topV) { topV = v; top = i; }
        }
      }
    }
    if (!topV) return null;
    const ex = (top % S) / R, ey = Math.floor(top / S) / R;
    const bx0 = minX / R, bx1 = maxX / R, by0 = minY / R, by1 = maxY / R;
    const inside = (x, y) => {
      const px = Math.round(x * R), py = Math.round(y * R);
      return px >= minX && py >= minY && px <= maxX && py <= maxY && a[(py * S + px) * 4 + 3] > 127;
    };
    const countWithin = (u) => {
      const stepY = 0.8660254 * u, hole = (HOLE * u) ** 2;
      const r0 = Math.floor((by0 - ey) / stepY), r1 = Math.ceil((by1 - ey) / stepY);
      let cnt = 0;
      for (let r = r0; r <= r1; r++) {
        const y = ey + r * stepY;
        const off = ex + (r & 1) * 0.5 * u;
        let x = off + Math.ceil((bx0 - off) / u) * u;
        const dy2 = (y - ey) ** 2;
        for (; x <= bx1; x += u) if ((x - ex) ** 2 + dy2 >= hole && inside(x, y)) cnt++;
      }
      return cnt;
    };
    const within = (u) => {
      const ps = [], stepY = 0.8660254 * u, hole = (HOLE * u) ** 2;
      const r0 = Math.floor((by0 - ey) / stepY), r1 = Math.ceil((by1 - ey) / stepY);
      for (let r = r0; r <= r1; r++) {
        const y = ey + r * stepY;
        const off = ex + (r & 1) * 0.5 * u;
        let x = off + Math.ceil((bx0 - off) / u) * u;
        const dy2 = (y - ey) ** 2;
        for (; x <= bx1; x += u) if ((x - ex) ** 2 + dy2 >= hole && inside(x, y)) ps.push([x, y]);
      }
      return ps;
    };
    const areaVB = areaPx / (R * R);
    const uEst = Math.max(0.08, Math.min(5.5, Math.sqrt(areaVB / (Math.max(1, N) * 0.8660254))));
    let lo = Math.max(0.05, uEst * 0.72), hi = Math.min(6, uEst * 1.35);
    while (lo > 0.05 && countWithin(lo) < N) lo = Math.max(0.05, lo * 0.65);
    if (countWithin(lo) < N) return null;
    while (hi < 6 && countWithin(hi) >= N) hi = Math.min(6, hi * 1.4);
    for (let k = 0; k < 14; k++) {
      const m = (lo + hi) * 0.5;
      if (countWithin(m) >= N) lo = m; else hi = m;
    }
    const u = lo;
    let ps = within(u).map(([x, y]) => [(x - ex) / u, (y - ey) / u]);
    if (ps.length > N) {
      const round = (x, y) => { let k = 0; for (let j = 0; j < 8; j++) if (inside(ex + (x + Math.cos(j * TAU / 8) * .6) * u, ey + (y + Math.sin(j * TAU / 8) * .6) * u)) k++; return k; };
      ps = ps.map((p) => [p[0], p[1], round(p[0], p[1]), Math.hypot(p[0], p[1])])
        .sort((p, q) => p[2] - q[2] || q[3] - p[3]).slice(ps.length - N);
    }
    const cells = ps.map(([x, y]) => ({ x, y, e: Math.hypot(x, y), a: Math.atan2(y, x) })).sort((p, q) => p.e - q.e || p.a - q.a);
    const x0 = new Float32Array(N), x1 = new Float32Array(N), y0 = new Float32Array(N), y1 = new Float32Array(N);
    for (let n = 0; n < cells.length; n++) {
      const c = cells[n];
      x0[n] = Math.min(c.x, n ? x0[n - 1] : 0); x1[n] = Math.max(c.x, n ? x1[n - 1] : 0);
      y0[n] = Math.min(c.y, n ? y0[n - 1] : 0); y1[n] = Math.max(c.y, n ? y1[n - 1] : 0);
    }
    return { cells, x0, x1, y0, y1 };
  };

  function start(d, img) {
    const N = d.p.length, V = d.v.length;
    const big = img ? birdOf(img, N) : null;
    const END = d.t[V - 1] || 1;
    const evT = [], evP = [], evV = [];
    for (const [vi, ...ps] of d.e) for (const p of ps) if (p >= 0 && p < N) { evT.push(d.t[vi]); evP.push(p); evV.push(vi); }
    const evS = Int16Array.from(evT, (t) => Math.min(STEPS - 1, Math.floor((t / END) * STEPS)));
    const total = new Uint16Array(N), first = new Int32Array(N).fill(-1);
    for (const [vi, ...ps] of d.e) for (const p of ps) { if (p < 0 || p >= N) continue; total[p]++; if (first[p] < 0) first[p] = vi; }
    const hits = Array.from({ length: STEPS }, () => [0, 0]);
    {
      const seen0 = new Uint8Array(N);
      evS.forEach((s, k) => { const p = evP[k]; if (seen0[p]) hits[s][1]++; else { seen0[p] = 1; hits[s][0]++; } });
    }
    const act = new Float64Array(BARS);
    hits.forEach(([n, m], s) => { act[s >> 4] += n + m / 2; });
    const actPeak = Math.max(1, ...act);
    const bars = Array.from(act, (a, b) => Math.min(1, .42 * Math.sqrt(a / actPeak) + .62 * (b / (BARS - 1))));
    bars[BARS - 1] = 1;
    const level = (p) => bars[Math.max(0, Math.min(BARS - 1, Math.floor(p / 16)))];
    const days = Math.floor(END / 1440) + 1;
    const perDay = new Uint16Array(days);
    for (const t of evT) perDay[Math.min(days - 1, Math.floor(t / 1440))]++;
    const peak = Math.max(1, ...perDay);

    const ICON = (cls, body, stroke) => `<svg class="${cls}" viewBox="0 0 16 16" ${stroke ? 'fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"' : 'fill="currentColor"'} aria-hidden="true">${body}</svg>`;
    const SPEAKER = '<path fill="currentColor" stroke="none" d="M2.5 6.4c0-.3.2-.5.5-.5h2.1l3.4-2.6c.3-.2.8 0 .8.4v8.6c0 .4-.5.6-.8.4L5.1 10.1H3a.5.5 0 0 1-.5-.5Z"/>';
    root.innerHTML = `<div class="rp-stage" role="img"><canvas class="rp-fx"></canvas><canvas class="rp-layer" aria-hidden="true"></canvas><div class="rp-bird"><img class="bird" src="/img/magpie-small.svg" alt="" width="40" height="40"></div><div class="rp-hud"><div><div class="rp-date"></div><div class="rp-ver mono"></div></div><div class="rp-count"><b>0</b>${W.countParts[0]}<b>0</b>${W.countParts[1]}</div></div><ol class="rp-feed" aria-hidden="true"></ol><div class="rp-tip" aria-hidden="true"></div></div>` +
      `<div class="rp-bar"><button class="icon-btn rp-play" type="button">${ICON("i-play", '<path d="M5 3.6c0-.45.5-.73.88-.5l7.4 4.4a.58.58 0 0 1 0 1l-7.4 4.4A.58.58 0 0 1 5 12.4Z"/>')}${ICON("i-pause", '<rect x="3.5" y="3" width="3" height="10" rx="1"/><rect x="9.5" y="3" width="3" height="10" rx="1"/>')}</button>` +
      `<div class="rp-hist" role="slider" tabindex="0" aria-valuemin="0"><canvas></canvas></div>` +
      `<button class="icon-btn rp-sound" type="button" aria-pressed="false">${ICON("i-off", SPEAKER + '<path d="M11.3 6.2l3.4 3.6M14.7 6.2l-3.4 3.6"/>', true)}${ICON("i-on", SPEAKER + '<path d="M11.3 5.5a3.6 3.6 0 0 1 0 5M13.2 3.7a6.2 6.2 0 0 1 0 8.6"/>', true)}</button>` +
      `<button class="icon-btn rp-full" type="button" aria-pressed="false">${ICON("i-grow", '<path d="M2.5 6V2.5H6M10 2.5h3.5V6M13.5 10v3.5H10M6 13.5H2.5V10"/>', true)}${ICON("i-shrink", '<path d="M6 2.5V6H2.5M10 2.5V6h3.5M13.5 10H10v3.5M2.5 10H6v3.5"/>', true)}</button></div>`;
    const stage = root.querySelector(".rp-stage");
    stage.setAttribute("aria-label", W.label);
    const cv = stage.querySelector("canvas.rp-fx"), ctx = cv.getContext("2d");
    const layer = stage.querySelector("canvas.rp-layer"), lg = layer.getContext("2d");
    const bird = stage.querySelector(".rp-bird");
    const elDate = stage.querySelector(".rp-date"), elVer = stage.querySelector(".rp-ver"), elCount = stage.querySelector(".rp-count");
    const elCountBs = elCount.querySelectorAll("b");
    const elPeopleN = elCountBs[0], elRelN = elCountBs[1];
    const feed = stage.querySelector(".rp-feed"), tip = stage.querySelector(".rp-tip");
    const btn = root.querySelector(".rp-play"), hist = root.querySelector(".rp-hist"), snd = root.querySelector(".rp-sound"), fullBtn = root.querySelector(".rp-full");
    const hv = hist.querySelector("canvas"), hctx = hv.getContext("2d");
    hist.setAttribute("aria-label", W.time);
    hist.setAttribute("aria-valuemax", String(END));
    snd.setAttribute("aria-label", W.sound);
    snd.title = W.sound;
    root.hidden = false;

    // Load contributors-music.js lazily only when the user hovers/focuses/clicks Sound
    let musicLoading = false;
    const ensureMusic = () => {
      if (musicLoading || window.magpieMusic) return;
      musicLoading = true;
      const ms = document.createElement("script");
      ms.src = "/contributors-music.js";
      document.head.append(ms);
    };
    if (window.AudioContext || window.webkitAudioContext) {
      snd.addEventListener("pointerenter", ensureMusic, { once: true });
      snd.addEventListener("focus", ensureMusic, { once: true });
    } else snd.hidden = true;

    let C = {};
    const colours = () => {
      const s = getComputedStyle(document.documentElement);
      const v = (k) => s.getPropertyValue(k).trim();
      C = { ink: v("--ink"), ink2: v("--ink2"), ink3: v("--ink3"), line: v("--line"), code: v("--code"), card: v("--card"), find: v("--find") || "#007aff" };
    };
    colours();

    // --- places & O(1) spatial hash grid for hover ---
    let w = 0, h = 0, dpr = 1, ax = 1, ay = 1, cells = [], cx = 0, cy = 0, maxPx = MAXPX;
    let grid = null;
    const gridKey = (gx, gy) => ((gx + 2048) << 12) | (gy + 2048);
    const buildGrid = () => {
      grid = new Map();
      for (let k = 0; k < cells.length; k++) {
        const key = gridKey(Math.floor(cells[k].x), Math.floor(cells[k].y));
        let arr = grid.get(key);
        if (!arr) grid.set(key, (arr = []));
        arr.push(k);
      }
    };
    const layout = () => {
      w = stage.clientWidth; h = stage.clientHeight; dpr = Math.min(2, devicePixelRatio || 1);
      cv.width = Math.round(w * dpr); cv.height = Math.round(h * dpr);
      const hw = hist.clientWidth, hh = hist.clientHeight;
      hv.width = Math.round(hw * dpr); hv.height = Math.round(hh * dpr);
      cx = w / 2; cy = h / 2 + 12;
      maxPx = Math.max(MAXPX, Math.min(72, Math.round(Math.min(w, h) / 9)));
      if (big) { cells = big.cells; if (!grid) buildGrid(); return; }
      ax = Math.sqrt(Math.max(.5, w / Math.max(1, h - 24))); ay = 1 / ax;
      const R = Math.sqrt(N * 0.866 / Math.PI) + HOLE + 2;
      const list = [];
      const rows = Math.ceil((R * ay) / 0.866) + 1, cols = Math.ceil(R * ax) + 1;
      for (let r = -rows; r <= rows; r++) {
        const y = r * 0.866, off = (r & 1) * 0.5;
        for (let c = -cols; c <= cols; c++) {
          const x = c + off, e = Math.hypot(x / ax, y / ay);
          if (e >= HOLE) list.push({ x, y, e, a: Math.atan2(y, x) });
        }
      }
      list.sort((p, q) => p.e - q.e || p.a - q.a);
      cells = list.slice(0, N);
      buildGrid();
    };
    const fit = (e) => Math.min((w / 2 - 12) / ((e + .7) * ax), (h / 2 - 22) / ((e + .7) * ay));

    // --- faces: shared 2048x2048 circular sprite atlases (1–2 canvases total, never 2,300+) ---
    const initial = (name) => ((String(name).match(/[\p{L}\p{N}]/u) || ["?"])[0]).toUpperCase();
    const initials = d.p.map((p) => initial(p[0]));
    const faces = new Array(N);
    const atlases = [];
    let nextTile = 0;
    const packAvatar = (im, keepHi) => {
      const s = nextTile++;
      const pi = Math.floor(s / APER), rem = s - pi * APER;
      const row = Math.floor(rem / ACOLS), col = rem - row * ACOLS;
      while (atlases.length <= pi) {
        const c = document.createElement("canvas");
        c.width = c.height = ATLAS;
        atlases.push({ c, g: c.getContext("2d") });
      }
      const { c, g } = atlases[pi];
      const sx = col * SPRITE, sy = row * SPRITE;
      g.save();
      g.beginPath(); g.arc(sx + SPRITE / 2, sy + SPRITE / 2, SPRITE / 2, 0, TAU); g.clip();
      g.drawImage(im, sx, sy, SPRITE, SPRITE);
      g.restore();
      return { atlas: c, sx, sy, img: keepHi ? im : null };
    };

    // On-demand HD avatars when zoomed in beyond the 48px sprite atlas
    // (chen on Discord, 2026-12-21-B4): fetches 240px GitHub / 400px X
    // portraits ONLY for faces currently visible in the zoomed viewport,
    // bounded by an LRU of HI_MAX images so full-bird memory stays flat.
    // A page whose server keeps avatars (magpie's plugin page) names it in
    // data-avatars; without one they come from GitHub and X themselves.
    const HI_MAX = 160, HI_FLIGHTS = 12;
    const FROM = root.dataset.avatars || "", HD_FROM = FROM && FROM + "/hd";
    const hiCache = new Map(), hiQueued = new Set(), hiBad = new Set();
    const hiQueue = [];
    let hiInFlight = 0, hiReady = [];
    const hiUrl = (src) => {
      if (!src) return "";
      if (/^https?:\/\/avatars\.githubusercontent\.com\//.test(src)) {
        return /[?&]s=\d+/.test(src) ? src.replace(/([?&])s=\d+/, "$1s=240") : src + (src.includes("?") ? "&s=240" : "?s=240");
      }
      if (/^https?:\/\/pbs\.twimg\.com\/profile_images\//.test(src)) {
        return src.replace(/_(?:normal|bigger)(?=\.\w+$|$)/, "_400x400");
      }
      return src;
    };
    const pumpHi = () => {
      while (open && hiInFlight < HI_FLIGHTS && hiQueue.length) {
        while (hiQueue.length > 240) hiQueued.delete(hiQueue.shift());
        const i = hiQueue.pop();
        if (hiCache.has(i) || hiBad.has(i) || !d.p[i][1]) { hiQueued.delete(i); continue; }
        const src = hiUrl(d.p[i][1]);
        if (faces[i] && faces[i].img && src === d.p[i][1]) {
          hiQueued.delete(i);
          hiCache.set(i, faces[i].img);
          faces[i].hi = faces[i].img;
          continue;
        }
        const im = new Image();
        hiInFlight++;
        im.referrerPolicy = "no-referrer";
        im.decoding = "async";
        const done = () => { hiInFlight--; pumpHi(); };
        im.onload = () => {
          (im.decode ? im.decode() : Promise.resolve()).catch(() => {}).then(() => {
            hiQueued.delete(i);
            hiCache.delete(i);
            hiCache.set(i, im);
            while (hiCache.size > HI_MAX) {
              const old = hiCache.keys().next().value;
              hiCache.delete(old);
              if (faces[old]) faces[old].hi = null;
            }
            if (faces[i]) {
              faces[i].hi = im;
              if (kept[i] === 2 && !hiReady.includes(i)) hiReady.push(i);
              wake();
            }
            done();
          });
        };
        const failed = () => { hiQueued.delete(i); hiBad.add(i); done(); };
        im.onerror = HD_FROM ? () => { im.onerror = failed; im.src = src; } : failed;
        im.src = HD_FROM ? HD_FROM + "?u=" + encodeURIComponent(d.p[i][1]) : src;
      }
    };
    // Only for a reader who has zoomed in: while the bird builds, its first
    // faces are larger than the sprites too, and their portraits would be
    // fetched ahead of the faces still on their way (chen on Discord).
    const zoomedIn = () => own && cam > target() * 1.02;
    const needHi = (i) => {
      if (!d.p[i][1] || hiBad.has(i) || !zoomedIn()) return;
      const hit = hiCache.get(i);
      if (hit) {
        hiCache.delete(i);
        hiCache.set(i, hit);
        if (faces[i]) faces[i].hi = hit;
        return;
      }
      if (hiQueued.has(i)) return;
      hiQueued.add(i);
      hiQueue.push(i);
      pumpHi();
    };

    const queue = [];
    let qi = 0, inFlight = 0, open = false, sent = false;
    const FLIGHTS = 32, BIG = 32; // the first BIG faces are drawn large: they keep the full picture
    const early = new Set();
    // the smallest picture that fills a sprite
    const loUrl = (src) => {
      if (/^https:\/\/avatars\.githubusercontent\.com\//.test(src)) return src.replace(/([?&])s=\d+/, `$1s=${SPRITE}`);
      if (/^https:\/\/pbs\.twimg\.com\/profile_images\//.test(src)) return src.replace(/_bigger(?=\.\w+$|$)/, "_normal");
      return src;
    };
    const landed = (i, im) => {
      const av = packAvatar(im, early.has(i));
      if (hiCache.has(i)) av.hi = hiCache.get(i);
      av.at = slot[i] >= 0 ? performance.now() : 0;
      faces[i] = av;
      if (kept[i] === 1) fading.push(i);
      wake();
    };
    const pump = () => {
      while (open && inFlight < FLIGHTS && qi < queue.length) {
        const i = queue[qi++], im = new Image();
        if (faces[i]) continue; // came another way
        inFlight++;
        im.referrerPolicy = "no-referrer";
        im.decoding = "async";
        const done = () => { inFlight--; pump(); };
        im.onload = () => {
          (im.decode ? im.decode() : Promise.resolve()).catch(() => {}).then(() => {
            if (!faces[i]) landed(i, im);
            done();
          });
        };
        im.onerror = done;
        im.src = early.has(i) ? d.p[i][1] : loUrl(d.p[i][1]);
      }
      if (qi > 512 && qi === queue.length) { queue.length = 0; qi = 0; }
    };
    const load = (i) => {
      if (!d.p[i][1] || faces[i] !== undefined) return;
      faces[i] = null;
      queue.push(i);
      pump();
    };
    // the face asked for (magpieBird.show) goes before the rest still waiting
    const loadFirst = (i) => {
      if (!d.p[i][1] || faces[i]) return;
      const w = faces[i] === null ? queue.indexOf(i, qi) : -1;
      if (faces[i] === null && w < 0) return; // on its way already
      if (w >= 0) queue.splice(w, 1);
      faces[i] = null;
      queue.splice(qi, 0, i);
      pump();
    };
    // Every face in the order they arrive, from the start: asked for only as
    // the bird reached them, the outermost ring stayed letters on a slow
    // line (chen on Discord).
    const loadAll = () => {
      const seq = [], got = new Uint8Array(N);
      for (const p of evP) if (!got[p]) { got[p] = 1; seq.push(p); if (seq.length <= BIG) early.add(p); }
      const direct = () => { for (const i of seq) load(i); };
      if (!FROM || !window.ReadableStream) { direct(); return; }
      const by = new Map();
      for (const i of seq) if (d.p[i][1]) { const a = by.get(d.p[i][1]); if (a) a.push(i); else by.set(d.p[i][1], [i]); }
      stored(by, direct);
    };
    // The faces the page's server keeps, in one answer (a browser opens only
    // six connections to it): each is its address's length, the address, the
    // picture's length and the picture; an empty one the server couldn't get.
    // What it doesn't bring, or is slow about, comes from GitHub and X.
    const stored = async (by, direct) => {
      // slow: three seconds of waiting with nothing read. Counted in ticks, so
      // a page held up (or its pictures decoding) isn't the server's silence.
      let quiet = 0, waiting = true;
      const timer = setInterval(() => { if (waiting && ++quiet === 12) direct(); }, 250);
      const show = (addr, bytes) => {
        const is = by.get(addr);
        if (!is) return;
        if (!bytes.length) { for (const i of is) load(i); return; }
        const blob = new Blob([bytes]);
        const pic = window.createImageBitmap ? createImageBitmap(blob) : new Promise((ok, no) => {
          const im = new Image(), u = URL.createObjectURL(blob);
          im.onload = () => { URL.revokeObjectURL(u); ok(im); };
          im.onerror = () => { URL.revokeObjectURL(u); no(); };
          im.src = u;
        });
        return pic.then((im) => {
          for (const i of is) if (!faces[i]) landed(i, im);
          if (im.close && !is.some((i) => early.has(i))) im.close();
        }, () => { for (const i of is) load(i); });
      };
      try {
        const r = await fetch(FROM);
        if (!r.ok || !r.body) throw new Error("no avatars");
        const rd = r.body.getReader(), td = new TextDecoder();
        let buf = new Uint8Array(0), at = 0;
        for (;;) {
          const { done, value } = await rd.read();
          if (done) break;
          quiet = 0;
          waiting = false;
          const rest = buf.length - at, next = new Uint8Array(rest + value.length);
          next.set(buf.subarray(at)); next.set(value, rest);
          buf = next; at = 0;
          const v = new DataView(buf.buffer), batch = [];
          for (;;) {
            if (buf.length - at < 2) break;
            const an = v.getUint16(at);
            if (buf.length - at < 6 + an) break;
            const n = v.getUint32(at + 2 + an), from = at + 6 + an;
            if (buf.length - from < n) break;
            batch.push(show(td.decode(buf.subarray(at + 2, at + 2 + an)), buf.slice(from, from + n)));
            at = from + n;
          }
          await Promise.all(batch);
          waiting = true;
        }
      } catch { /* the rest is fetched directly */ }
      clearInterval(timer);
      direct();
    };

    // --- the history so far, by step ---
    let pos = 0, T = 0, ei = 0, vi = -1, placed = 0;
    // someone the list sent here (show, below): their face glows blue
    let found = -1, foundAt = 0, foundY = NaN, foundStill = 0, foundAsked = 0, foundX = 0, foundYs = 0, hovering = false;
    const slot = new Int32Array(N).fill(-1), order = [], born = new Float64Array(N), lit = new Float64Array(N);
    let threads = [], rings = [], waves = [], litNow = [], cam = MAXPX, panX = 0, panY = 0, feedAt = 0, lastBeat = -1, lastPhrase = -1;
    const reset = () => {
      pos = 0; T = 0; ei = 0; vi = -1; placed = 0; slot.fill(-1); order.length = 0; born.fill(-1e9); lit.fill(-1e9);
      threads = []; rings = []; waves = []; litNow = []; lastBeat = -1; lastPhrase = -1; feed.textContent = "";
      found = -1;
    };
    reset();
    const advance = (p, now, quiet) => {
      pos = Math.min(STEPS, p);
      T = Math.min(END, (pos / STEPS) * END);
      const upto = pos >= STEPS ? STEPS : Math.floor(pos);
      while (vi + 1 < V && d.t[vi + 1] <= T) vi++;
      let group = [], gv = -1;
      const tie = () => { if (group.length > 1 && threads.length < 40) threads.push({ ps: group.slice(0, 8), at: now, k: level(pos) }); group = []; };
      while (ei < evS.length && evS[ei] <= upto) {
        const i = evP[ei], v = evV[ei]; ei++;
        if (slot[i] < 0) {
          slot[i] = placed++; order.push(i); born[i] = quiet ? -1e9 : now;
          if (!quiet && now - feedAt > 140) { feedAt = now; arrive(d.p[i][0]); }
        } else if (!quiet) { if (now - lit[i] >= PULSE) litNow.push(i); lit[i] = now; }
        if (!quiet) { if (v !== gv) { tie(); gv = v; } group.push(i); }
      }
      if (!quiet) tie();
      if (quiet || still.matches) { lastBeat = Math.floor(pos / 4); lastPhrase = Math.floor(pos / 64); return; }
      const beat = Math.floor(pos / 4);
      if (beat !== lastBeat && pos < STEPS) {
        lastBeat = beat;
        const k = level(pos);
        if (k >= KICK || (k >= .15 && beat % 4 === 0)) rings.push({ at: now, k });
      }
      const phrase = Math.floor(pos / 64);
      if (phrase !== lastPhrase) {
        lastPhrase = phrase;
        if (pos >= STEPS) waves.push({ at: now, k: 1, ms: 1400 });
        else if (phrase > 0 && level(pos) >= .5) waves.push({ at: now, k: level(pos) * .7, ms: 1000 });
      }
    };
    const seek = (p, now) => {
      p = Math.max(0, Math.min(STEPS, p));
      if (p < pos) reset();
      advance(p, now, true);
      if (own) hold(); else if (!glide) { cam = target(); [panX, panY] = aim(); }
      if (playing && music && sound) music.play(pos);
      wake();
    };
    const toStep = (t) => (t / END) * STEPS;
    const extent = () => {
      const n = Math.min(placed, cells.length) - 1, e = n >= 0 ? cells[n].e : HOLE + 1, L = N - 1;
      const x0 = Math.min(n >= 0 ? big.x0[n] : 0, Math.max(-e, big.x0[L])), x1 = Math.max(n >= 0 ? big.x1[n] : 0, Math.min(e, big.x1[L]));
      const y0 = Math.min(n >= 0 ? big.y0[n] : 0, Math.max(-e, big.y0[L])), y1 = Math.max(n >= 0 ? big.y1[n] : 0, Math.min(e, big.y1[L]));
      return [(x1 - x0) / 2, (y1 - y0) / 2, (x0 + x1) / 2, (y0 + y1) / 2];
    };
    const target = () => {
      if (!big) return Math.min(maxPx, fit(placed ? cells[Math.min(placed, cells.length) - 1].e : HOLE + 1));
      const [hw, hh] = extent();
      return Math.min(maxPx, (w / 2 - 12) / (hw + .7), (h / 2 - 22) / (hh + .7));
    };
    const aim = () => (big ? extent().slice(2) : [0, 0]);

    // --- the reader's camera: held between the fitted bird and ZOOM_MAX,
    // and panned no further than keeps the bird's edge on the stage ---
    let own = false, glide = null, handled = -1e9;
    const held = (c, x, y) => {
      const lo = target();
      c = Math.max(lo, Math.min(Math.max(lo, ZOOM_MAX), c));
      let hw, hh, mx = 0, my = 0;
      if (big) [hw, hh, mx, my] = extent();
      else { const e = placed ? cells[Math.min(placed, cells.length) - 1].e : HOLE + 1; hw = e * ax; hh = e * ay; }
      // a bird wider than the view goes as far as its edge meeting the view's,
      // a narrower one as far as the view's edge meeting its own — plus enough
      // slack on the fit axis so middle/left dragging pans freely in both axes
      // even before zooming in (chen B20-1), while keeping the bird on stage.
      const slackX = ((w / 2 - 12) / c) * 0.45, slackY = ((h / 2 - 22) / c) * 0.45;
      const fx = Math.max(Math.abs(hw + .7 - (w / 2 - 12) / c), slackX);
      const fy = Math.max(Math.abs(hh + .7 - (h / 2 - 22) / c), slackY);
      return [c, Math.max(mx - fx, Math.min(mx + fx, x)), Math.max(my - fy, Math.min(my + fy, y))];
    };
    const hold = () => { [cam, panX, panY] = held(cam, panX, panY); };
    // the world point at stage (ax0, ay0) moves to stage (ax1, ay1), at k times the zoom
    const move = (k, ax0, ay0, ax1, ay1) => {
      const wx = (ax0 - cx) / cam + panX, wy = (ay0 - cy) / cam + panY;
      const c = held(cam * k, 0, 0)[0];
      own = true; glide = null; handled = performance.now();
      cam = c; panX = wx - (ax1 - cx) / c; panY = wy - (ay1 - cy) / c;
      hold();
      wake();
    };
    // the camera back to following the bird
    const letGo = () => {
      if (!own) return false;
      own = false;
      glide = { at: performance.now(), c: cam, x: panX, y: panY, to: null };
      wake();
      return true;
    };

    const arrive = (name) => {
      const li = document.createElement("li");
      const cut = [...String(name)];
      li.textContent = "+ " + (cut.length > 26 ? cut.slice(0, 25).join("") + "…" : name);
      feed.append(li);
      requestAnimationFrame(() => li.classList.add("shown"));
      const lis = feed.children;
      for (let k = 0; k < lis.length - 3; k++) if (!lis[k].classList.contains("going")) {
        const o = lis[k];
        o.classList.add("going");
        setTimeout(() => o.remove(), 160);
      }
    };

    // --- zero-reflow HUD ---
    let shown = { date: "", ver: "", p: -1, r: -1 };
    const hud = () => {
      const date = day.format(new Date((d.t0 + T * 60) * 1000));
      const ver = vi >= 0 ? "v" + d.v[vi] : "";
      if (date !== shown.date || ver !== shown.ver) {
        hist.setAttribute("aria-valuenow", String(Math.round(T)));
        hist.setAttribute("aria-valuetext", date + (ver ? " · " + ver : ""));
      }
      if (date !== shown.date) elDate.textContent = shown.date = date;
      if (ver !== shown.ver) elVer.textContent = shown.ver = ver;
      if (placed !== shown.p) { shown.p = placed; elPeopleN.textContent = num.format(placed); }
      const rc = vi + 1;
      if (rc !== shown.r) { shown.r = rc; elRelN.textContent = num.format(rc); }
    };
    let histAt = -1;
    const drawHist = () => {
      const hw = hv.width / dpr, hh = hv.height / dpr;
      const x = Math.round((T / END) * hw * dpr) / dpr;
      if (x === histAt) return;
      histAt = x;
      hctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      hctx.clearRect(0, 0, hw, hh);
      const bw = hw / days, cur = T / 1440;
      for (let k = 0; k < days; k++) {
        const bh = Math.max(1, (perDay[k] / peak) * (hh - 4));
        hctx.fillStyle = k < cur ? C.ink3 : C.line;
        hctx.fillRect(k * bw + bw * .12, hh - bh, Math.max(1, bw * .76), bh);
      }
      hctx.fillStyle = C.ink;
      hctx.fillRect(Math.min(hw - 1.5, x), 0, 1.5, hh);
    };

    const fadeOf = (f, now) => (f && f.at ? (now - f.at) / 180 : 1);
    const face = (g, i, x, y, r, now) => {
      const f = faces[i];
      const fade = fadeOf(f, now);
      if (f && fade >= 1) {
        if (r * 2 * dpr > SPRITE) {
          if (!f.hi) needHi(i);
          const hi = f.hi || f.img;
          if (hi) {
            g.save(); g.imageSmoothingEnabled = true; g.imageSmoothingQuality = "high";
            g.beginPath(); g.arc(x, y, r, 0, TAU); g.clip();
            g.drawImage(hi, x - r, y - r, r * 2, r * 2);
            g.restore();
            return;
          }
        }
        g.drawImage(f.atlas, f.sx, f.sy, SPRITE, SPRITE, x - r, y - r, r * 2, r * 2);
        return;
      }
      if (f) {
        const a = g.globalAlpha;
        g.fillStyle = C.code; g.beginPath(); g.arc(x, y, r, 0, TAU); g.fill();
        g.globalAlpha = a * out(Math.max(0, fade));
        g.drawImage(f.atlas, f.sx, f.sy, SPRITE, SPRITE, x - r, y - r, r * 2, r * 2);
        g.globalAlpha = a;
        busy = true;
        return;
      }
      g.fillStyle = C.code;
      g.beginPath(); g.arc(x, y, r, 0, TAU); g.fill();
      if (r >= 3) { g.strokeStyle = C.line; g.lineWidth = 1; g.stroke(); }
      if (r >= 9) {
        g.fillStyle = C.ink3;
        g.font = `600 ${Math.round(r * .9)}px system-ui, sans-serif`;
        g.textAlign = "center"; g.textBaseline = "middle";
        g.fillText(initials[i], x, y + r * .05);
      }
    };
    const flight = (i, n, s, q, ox, oy) => {
      const ex = cells[n].x * s, ey = cells[n].y * s, bend = (i & 1 ? .2 : -.2) * Math.sin(q * Math.PI);
      return [ox + ex * q - ey * bend, oy + ey * q + ex * bend];
    };

    // --- CSS-composited static layer + batched rebuild ---
    const SNAP_MOVE = .14, SNAP_REST = .02, PAD = .08;
    let s0 = 0, lw = 0, lh = 0, upTo = 0, lx = 0, ly = 0, layerTf = "";
    const kept = new Uint8Array(N);
    let fresh = [], fading = [], glowing = [];
    const settle = () => (still.matches ? POP : FLY);
    const keep = (n, now) => {
      const i = order[n], r = s0 * .44;
      const x = cx + (cells[n].x - lx) * s0, y = cy + (cells[n].y - ly) * s0;
      const f = faces[i], whole = !!f && fadeOf(f, now) >= 1;
      if (x < -lw * PAD - r || y < -lh * PAD - r || x > lw * (1 + PAD) + r || y > lh * (1 + PAD) + r) { kept[i] = whole ? 2 : 1; return; }
      if (kept[i] >= 1) {
        lg.globalCompositeOperation = "destination-out";
        lg.beginPath(); lg.arc(x, y, r + .75, 0, TAU); lg.fill();
        lg.globalCompositeOperation = "source-over";
      }
      lg.globalAlpha = 1;
      face(lg, i, x, y, r, whole ? now : -1);
      kept[i] = whole ? 2 : 1;
      if (f && !whole && !fading.includes(i)) fading.push(i);
    };
    // Batched rebuild: draws all placeholder circles in 1 path fill + 1 stroke,
    // then blits loaded avatars from the 1–2 shared atlases.
    const rebuild = (now) => {
      s0 = cam; lw = w; lh = h; lx = panX; ly = panY;
      const cssW = Math.round(w * (1 + 2 * PAD)), cssH = Math.round(h * (1 + 2 * PAD));
      const lpw = Math.round(cssW * dpr), lph = Math.round(cssH * dpr);
      if (layer.width !== lpw || layer.height !== lph) {
        layer.width = lpw; layer.height = lph;
        layer.style.width = cssW + "px"; layer.style.height = cssH + "px";
      }
      lg.setTransform(dpr, 0, 0, dpr, w * PAD * dpr, h * PAD * dpr);
      lg.globalCompositeOperation = "source-over";
      lg.globalAlpha = 1;
      lg.clearRect(-w * PAD, -h * PAD, cssW, cssH);
      kept.fill(0); fresh = []; fading = [];
      const S = settle(), M = Math.min(order.length, cells.length);
      const r = s0 * .44, d2 = r * 2, hiRes = d2 * dpr > SPRITE;
      const minX = -lw * PAD - r, minY = -lh * PAD - r, maxX = lw * (1 + PAD) + r, maxY = lh * (1 + PAD) + r;
      const emptyIdx = [];
      for (upTo = 0; upTo < M; upTo++) {
        const i = order[upTo];
        if (now - born[i] < S) { fresh.push(upTo); continue; }
        const c = cells[upTo];
        const x = cx + (c.x - lx) * s0, y = cy + (c.y - ly) * s0;
        const f = faces[i], whole = !!f && fadeOf(f, now) >= 1;
        if (x < minX || y < minY || x > maxX || y > maxY) { kept[i] = whole ? 2 : 1; continue; }
        if (whole) {
          if (hiRes) {
            if (!f.hi) needHi(i);
            const hi = f.hi || f.img;
            if (hi) {
              lg.save(); lg.imageSmoothingEnabled = true; lg.imageSmoothingQuality = "high";
              lg.beginPath(); lg.arc(x, y, r, 0, TAU); lg.clip();
              lg.drawImage(hi, x - r, y - r, d2, d2);
              lg.restore();
            } else {
              lg.drawImage(f.atlas, f.sx, f.sy, SPRITE, SPRITE, x - r, y - r, d2, d2);
            }
          } else {
            lg.drawImage(f.atlas, f.sx, f.sy, SPRITE, SPRITE, x - r, y - r, d2, d2);
          }
          kept[i] = 2;
        } else {
          emptyIdx.push(upTo, x, y);
          kept[i] = 1;
          if (f) fading.push(i);
        }
      }
      if (emptyIdx.length) {
        lg.fillStyle = C.code;
        lg.beginPath();
        for (let k = 0; k < emptyIdx.length; k += 3) {
          const x = emptyIdx[k + 1], y = emptyIdx[k + 2];
          lg.moveTo(x + r, y);
          lg.arc(x, y, r, 0, TAU);
        }
        lg.fill();
        if (r >= 3) {
          lg.strokeStyle = C.line;
          lg.lineWidth = 1;
          lg.stroke();
        }
        if (r >= 9) {
          lg.fillStyle = C.ink3;
          lg.font = `600 ${Math.round(r * .9)}px system-ui, sans-serif`;
          lg.textAlign = "center"; lg.textBaseline = "middle";
          const yOff = r * .05;
          for (let k = 0; k < emptyIdx.length; k += 3) {
            lg.fillText(initials[order[emptyIdx[k]]], emptyIdx[k + 1], emptyIdx[k + 2] + yOff);
          }
        }
      }
    };
    const unkept = () => { s0 = 0; };
    const from = (e, hi) => { let lo = 0; while (lo < hi) { const m = (lo + hi) >> 1; if (cells[m].e < e) lo = m + 1; else hi = m; } return lo; };

    let busy = false, seen = true, mark = new Uint32Array(N), stamp = 0, fxDrawn = false;
    let birdAt = "";

    const draw = (now, moving) => {
      const k = level(pos);
      const beat = playing && !still.matches && k >= KICK ? Math.pow(Math.max(0, 1 - (pos % 4) / 1.6), 2) : 0;
      const s = cam * (1 + .01 * beat * k), r = cam * .44;
      const ox = cx - panX * s, oy = cy - panY * s;
      busy = beat > 0;
      const M = Math.min(order.length, cells.length);
      const reach = placed ? cells[Math.min(placed, cells.length) - 1].e + 1 : HOLE + 1;

      rings = rings.filter((g) => now - g.at < 1100);
      threads = threads.filter((t) => now - t.at < 700);
      const ringAt = rings.map((g) => { const q = (now - g.at) / 1100; return { q, e: HOLE * .8 + out(q) * reach * 1.15, k: g.k }; });
      waves = waves.filter((v) => now - v.at < v.ms);
      const waveAt = waves.map((v) => ({ e: out((now - v.at) / v.ms) * (reach + 2), k: v.k }));
      busy = busy || rings.length > 0 || threads.length > 0 || waves.length > 0;
      const glowOf = (e) => {
        let glow = 0;
        for (let j = 0; j < waveAt.length; j++) { const v = waveAt[j], dd = v.e - e; if (dd > 0 && dd < 2) glow = Math.max(glow, Math.sin((Math.PI * dd) * 0.5) * v.k); }
        for (let j = 0; j < ringAt.length; j++) { const g = ringAt[j], dd = g.e - e; if (dd > 0 && dd < 1.4) glow = Math.max(glow, Math.sin((Math.PI * dd) / 1.4) * g.k * .4 * (1 - g.q)); }
        return glow;
      };

      const snap = moving ? SNAP_MOVE : SNAP_REST;
      if (!s0 || Math.abs(cam / s0 - 1) > snap || lw !== w || lh !== h || M < upTo || Math.abs(panX - lx) * cam > w * PAD / 2 || Math.abs(panY - ly) * cam > h * PAD / 2) rebuild(now);
      const S = settle();
      if (fresh.length) {
        const still_ = [];
        for (const n of fresh) if (n < M && now - born[order[n]] >= S) keep(n, now); else if (n < M) still_.push(n);
        fresh = still_;
      }
      for (; upTo < M; upTo++) if (now - born[order[upTo]] < S) fresh.push(upTo); else keep(upTo, now);
      if (fading.length) {
        const left = [];
        for (const i of fading) {
          if (slot[i] < 0) continue;
          if (fadeOf(faces[i], now) >= 1) keep(slot[i], now); else left.push(i);
        }
        fading = left;
      }
      if (hiReady.length) {
        const batch = hiReady;
        hiReady = [];
        for (const i of batch) {
          if (slot[i] >= 0 && slot[i] < M && kept[i] === 2) keep(slot[i], now);
        }
      }

      // GPU-composited transform on the static layer: zero per-frame bitmap blit
      const z = s / s0;
      const lox = cx - lx * s0, loy = cy - ly * s0;
      const tx = ox - (lox + w * PAD) * z, ty = oy - (loy + h * PAD) * z;
      const ltf = `translate3d(${tx.toFixed(2)}px, ${ty.toFixed(2)}px, 0) scale(${z.toFixed(5)})`;
      if (ltf !== layerTf) layer.style.transform = layerTf = ltf;

      stamp++;
      glowing = [];
      const band = (e0, e1) => { for (let n = from(e0, M); n < M && cells[n].e < e1; n++) if (mark[n] !== stamp) { mark[n] = stamp; glowing.push(n); } };
      for (const v of waveAt) band(v.e - 2, v.e);
      for (const g of ringAt) band(g.e - 1.4, g.e);
      litNow = litNow.filter((i) => now - lit[i] < PULSE);

      const fn = found >= 0 ? slot[found] : -1, hasFound = fn >= 0 && fn < M;
      const hasFx = glowing.length || fading.length || fresh.length || litNow.length || ringAt.length || threads.length || hasFound;
      if (hasFx || fxDrawn) {
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        ctx.clearRect(0, 0, w, h);
        fxDrawn = !!hasFx;
        const atPos = (n) => [ox + cells[n].x * s, oy + cells[n].y * s];
        for (const n of glowing) {
          const i = order[n];
          if (now - born[i] < S || kept[i] === 0) continue;
          const glow = glowOf(cells[n].e);
          if (glow <= .01) continue;
          const [x, y] = atPos(n), rr = r * (1 + .16 * glow);
          if (x < -rr || y < -rr || x > w + rr || y > h + rr) continue;
          ctx.globalAlpha = 1;
          face(ctx, i, x, y, rr, now);
          if (glow > .02) {
            ctx.globalAlpha = glow * .55; ctx.strokeStyle = C.ink; ctx.lineWidth = 1;
            ctx.beginPath(); ctx.arc(x, y, rr + 1.5, 0, TAU); ctx.stroke();
          }
        }
        for (const i of fading) {
          const n = slot[i]; if (n < 0 || n >= M || now - born[i] < S) continue;
          const [x, y] = atPos(n), rr = r * (1 + .16 * glowOf(cells[n].e));
          ctx.globalAlpha = 1;
          face(ctx, i, x, y, rr, now);
        }
        const flying = [];
        for (const n of fresh) {
          const i = order[n], age = now - born[i];
          if (age < FLY && !still.matches) { flying.push(n); busy = true; continue; }
          const [x, y] = atPos(n), glow = glowOf(cells[n].e), rr = r * (1 + .16 * glow);
          busy = true;
          ctx.globalAlpha = age < POP ? out(Math.max(0, age) / POP) : 1;
          face(ctx, i, x, y, rr, now);
          if (glow > .02) {
            ctx.globalAlpha = glow * .55; ctx.strokeStyle = C.ink; ctx.lineWidth = 1;
            ctx.beginPath(); ctx.arc(x, y, rr + 1.5, 0, TAU); ctx.stroke();
          }
        }
        for (const i of litNow) {
          const n = slot[i]; if (n < 0 || n >= M || now - born[i] < S) continue;
          const q = (now - lit[i]) / PULSE, [x, y] = atPos(n), rr = r * (1 + .16 * glowOf(cells[n].e));
          ctx.globalAlpha = (1 - q) * .7;
          ctx.strokeStyle = C.ink;
          ctx.lineWidth = 1.25;
          ctx.beginPath(); ctx.arc(x, y, rr + 1.5 + (still.matches ? 0 : out(q) * s * .22), 0, TAU); ctx.stroke();
          busy = true;
        }
        ctx.strokeStyle = C.ink;
        for (const g of ringAt) {
          ctx.globalAlpha = Math.pow(1 - g.q, 2) * (.06 + .2 * g.k);
          ctx.lineWidth = .75 + .5 * g.k;
          ctx.beginPath(); ctx.ellipse(ox, oy, g.e * ax * s, g.e * ay * s, 0, 0, TAU); ctx.stroke();
        }
        ctx.lineWidth = .75;
        for (const t of threads) {
          const q = (now - t.at) / 700, head = out(Math.min(1, q * 2.2)), tail = out(Math.max(0, q * 1.6 - .6));
          ctx.globalAlpha = (1 - q) * (.12 + .28 * t.k);
          for (const i of t.ps) {
            const n = slot[i]; if (n < 0 || n >= M) continue;
            const ex = cells[n].x * s, ey = cells[n].y * s, bx = -ey * .12, by = ex * .12;
            const pt = (u) => [ox + ex * u + bx * 4 * u * (1 - u), oy + ey * u + by * 4 * u * (1 - u)];
            ctx.beginPath();
            for (let j = 0; j <= 8; j++) { const [x, y] = pt(tail + ((head - tail) * j) / 8); j ? ctx.lineTo(x, y) : ctx.moveTo(x, y); }
            ctx.stroke();
          }
        }
        for (const n of flying) {
          const i = order[n], q = out(Math.max(0, now - born[i]) / FLY);
          ctx.globalAlpha = (1 - q) * (.12 + .3 * k);
          ctx.strokeStyle = C.ink3; ctx.lineWidth = 1;
          ctx.beginPath();
          for (let j = 0; j <= 6; j++) { const [x, y] = flight(i, n, s, Math.max(0, q - .3) + (Math.min(q, .3) * j) / 6, ox, oy); j ? ctx.lineTo(x, y) : ctx.moveTo(x, y); }
          ctx.stroke();
          const [x, y] = flight(i, n, s, q, ox, oy);
          ctx.globalAlpha = Math.min(1, q * 2.5);
          face(ctx, i, x, y, r * (.55 + .45 * q), now);
        }
        if (hasFound) {
          // three pulses (up in 200ms, down in 280ms, on a strong ease-out),
          // then a steady glow; reduced motion has the steady glow only
          const [x, y] = atPos(fn), t = foundAt ? now - foundAt : -1;
          let g = FOUND_REST;
          if (!still.matches && t >= 0 && t < FOUND_PULSES * FOUND_BEAT) {
            const k = t % FOUND_BEAT;
            g = k < 200 ? FOUND_REST + (1 - FOUND_REST) * out(k / 200) : k < 480 ? 1 - (1 - FOUND_REST) * out((k - 200) / 280) : FOUND_REST;
            busy = true;
          }
          const rr = Math.max(r * 1.6, 7) * (1 + .14 * (g - FOUND_REST) / (1 - FOUND_REST));
          foundX = x; foundYs = y;
          ctx.save();
          ctx.globalAlpha = .35 + .5 * g;
          ctx.shadowColor = C.find;
          ctx.shadowBlur = 6 + 18 * g;
          ctx.fillStyle = C.find;
          ctx.beginPath(); ctx.arc(x, y, rr + 2.5, 0, TAU); ctx.fill();
          ctx.restore();
          ctx.globalAlpha = 1;
          face(ctx, found, x, y, rr, now);
          ctx.strokeStyle = C.find; ctx.lineWidth = 2;
          ctx.beginPath(); ctx.arc(x, y, rr + 1.25, 0, TAU); ctx.stroke();
        }
        ctx.globalAlpha = 1;
      }
      if (hasFound && !hovering) showTip(found, foundX, foundYs);

      const bs = Math.max(Math.min(18, HOLE * 2 * s * .92), Math.min(40 * maxPx / MAXPX, s * 1.9)) * (1 + .07 * beat);
      const tf = `translate3d(${(ox - bs / 2).toFixed(2)}px, ${(oy - bs / 2).toFixed(2)}px, 0) scale(${(bs / 40).toFixed(4)})`;
      if (tf !== birdAt) bird.style.transform = birdAt = tf;
      hud();
      drawHist();
    };

    // --- the clock ---
    let playing = false, last = 0, raf = 0, sound = false, music = null, actx = null;
    const setBtn = () => {
      btn.classList.toggle("on", playing);
      btn.setAttribute("aria-label", playing ? W.pause : W.play);
      btn.title = playing ? W.pause : W.play;
      snd.classList.toggle("on", sound);
      snd.setAttribute("aria-pressed", String(sound));
    };
    const frame = (now) => {
      raf = 0;
      const dt = Math.min(50, now - (last || now));
      last = now;
      if (playing) {
        advance(sound && music && music.playing ? music.pos() : pos + dt / STEP_MS, now, false);
        if (pos >= STEPS) { playing = false; setBtn(); }
      }
      const want = target(), [wx, wy] = aim();
      let moving;
      if (glide) {
        // back to the bird (or to a found face) on a strong ease-out
        const q = still.matches ? 1 : Math.max(0, Math.min(1, (now - glide.at) / GLIDE)), e = out(q);
        const [gc, gx, gy] = glide.to || [want, wx, wy];
        cam = glide.c + (gc - glide.c) * e; panX = glide.x + (gx - glide.x) * e; panY = glide.y + (gy - glide.y) * e;
        if (q >= 1) glide = null;
        moving = true;
      } else if (own) {
        // the reader's view holds; the layer is redrawn sharp once their hands rest
        hold();
        moving = now - handled < HANDS;
      } else if (still.matches) { cam = want; panX = wx; panY = wy; }
      else {
        const k = 1 - Math.exp(-dt / 380);
        cam += (want - cam) * k; panX += (wx - panX) * k; panY += (wy - panY) * k;
      }
      if (moving === undefined) moving = Math.abs(want - cam) > .02 || Math.abs(wx - panX) * cam > .3 || Math.abs(wy - panY) * cam > .3;
      if (found >= 0 && !foundAt) {
        // the pulses start once the scroll there has stopped
        const y = scrollY, b = stage.getBoundingClientRect();
        foundStill = y === foundY ? foundStill + 1 : 0; foundY = y;
        if ((b.top >= 0 && b.bottom <= innerHeight) || foundStill >= 3 || now - foundAsked > 1500 || full) foundAt = now;
        busy = true;
      }
      if (seen) draw(now, moving);
      else { busy = false; hud(); }
      if (playing || (seen && (busy || moving)) || (found >= 0 && !foundAt)) raf = requestAnimationFrame(frame);
    };
    const wake = () => { if (!raf) { last = 0; raf = requestAnimationFrame(frame); } };
    // from the start again, with the camera following the bird
    const restart = () => { own = false; glide = null; seek(0, performance.now()); };
    const play = (on) => {
      if (on) found = -1;
      if (on && pos >= STEPS) restart();
      playing = on; setBtn();
      if (music && sound) on ? music.play(pos) : music.pause();
      wake();
    };
    let chosen = false;
    btn.addEventListener("click", () => { chosen = true; play(!playing); });
    const withMusic = () => {
      if (!sound) return;
      ensureMusic();
      if (!music) {
        if (!window.magpieMusic) { setTimeout(withMusic, 80); return; }
        music = window.magpieMusic(actx, { bpm: BPM, steps: STEPS, hits, bars });
      }
      if (playing) music.play(pos);
      else { restart(); play(true); }
    };
    snd.addEventListener("click", () => {
      sound = !sound; setBtn(); chosen = true;
      if (!sound) { if (music) music.pause(); return; }
      ensureMusic();
      if (!actx) actx = new (window.AudioContext || window.webkitAudioContext)();
      actx.resume();
      withMusic();
    });
    setBtn();

    // --- full window ---
    let full = false, spacer = null;
    const setFull = (on) => {
      if (on === full) return;
      full = on;
      if (on) {
        spacer = document.createElement("div");
        spacer.style.height = root.offsetHeight + "px";
        spacer.style.margin = getComputedStyle(root).margin;
        root.after(spacer);
      } else if (spacer) { spacer.remove(); spacer = null; }
      root.classList.toggle("rp-big", on);
      document.documentElement.classList.toggle("rp-locked", on);
      fullBtn.classList.toggle("on", on);
      fullBtn.setAttribute("aria-pressed", String(on));
      fullBtn.setAttribute("aria-label", on ? W.small : W.full);
      fullBtn.title = on ? W.small : W.full;
      stageRect = null;
      showTip(-1);
    };
    fullBtn.setAttribute("aria-label", W.full); fullBtn.title = W.full;
    fullBtn.addEventListener("click", () => setFull(!full));
    // Esc or 0 gives the camera back (Esc leaves the full window too)
    let over = false;
    addEventListener("keydown", (e) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
      const typing = e.target instanceof Element && !!e.target.closest("input, textarea, select, [contenteditable]");
      const here = full || ((over || root.contains(document.activeElement)) && !typing);
      if (e.key === "0" && here && !typing && letGo()) e.preventDefault();
      else if (e.key === "Escape") {
        const back = here && letGo();
        if (full) { e.preventDefault(); setFull(false); fullBtn.focus(); }
        else if (back) e.preventDefault();
      }
    });

    // --- timeline scrubber ---
    let dragging = false, was = false;
    const at = (e) => {
      const b = hist.getBoundingClientRect();
      return toStep(((e.clientX - b.left) / Math.max(1, b.width)) * END);
    };
    hist.addEventListener("pointerdown", (e) => {
      chosen = true; dragging = true; was = playing;
      if (playing) play(false);
      hist.setPointerCapture(e.pointerId);
      seek(at(e), performance.now());
    });
    hist.addEventListener("pointermove", (e) => { if (dragging) seek(at(e), performance.now()); });
    const drop = () => { if (!dragging) return; dragging = false; if (was && pos < STEPS) play(true); };
    hist.addEventListener("pointerup", drop);
    hist.addEventListener("pointercancel", drop);
    hist.addEventListener("keydown", (e) => {
      if (e.key in { ArrowLeft: 1, ArrowRight: 1, PageDown: 1, PageUp: 1, Home: 1, End: 1, " ": 1 }) chosen = true;
      const daysStep = { ArrowLeft: -1, ArrowRight: 1, PageDown: -7, PageUp: 7 }[e.key];
      if (daysStep) seek(toStep(T + daysStep * 1440), performance.now());
      else if (e.key === "Home") seek(0, performance.now());
      else if (e.key === "End") seek(STEPS, performance.now());
      else if (e.key === " ") play(!playing);
      else return;
      e.preventDefault();
    });

    // --- O(1) spatial hash hover & GPU-positioned tip ---
    let tipFor = -1, tipW = 0, tipH = 0, stageRect = null;
    const dropRect = () => { stageRect = null; };
    let scrolled = -1e9; // when the page last scrolled
    addEventListener("scroll", () => { dropRect(); scrolled = performance.now(); }, { passive: true });
    addEventListener("resize", dropRect, { passive: true });
    const under = (e) => {
      const b = stageRect || (stageRect = stage.getBoundingClientRect());
      const mx = e.clientX - b.left, my = e.clientY - b.top;
      const s = cam, wx = (mx - cx) / s + panX, wy = (my - cy) / s + panY;
      let best = -1, bd = .3;
      const gx0 = Math.floor(wx), gy0 = Math.floor(wy), lim = Math.min(order.length, cells.length);
      if (grid) {
        for (let dy = -1; dy <= 1; dy++) for (let dx = -1; dx <= 1; dx++) {
          const bucket = grid.get(gridKey(gx0 + dx, gy0 + dy));
          if (!bucket) continue;
          for (let j = 0; j < bucket.length; j++) {
            const k = bucket[j];
            if (k >= lim) continue;
            const dd = (cells[k].x - wx) ** 2 + (cells[k].y - wy) ** 2;
            if (dd < bd) { bd = dd; best = order[k]; }
          }
        }
      }
      return { i: best, mx, my };
    };
    const showTip = (i, mx, my) => {
      if (i < 0) { tip.classList.remove("on"); stage.classList.remove("hit"); tipFor = -1; return; }
      stage.classList.add("hit");
      if (i !== tipFor) {
        tipFor = i;
        tip.textContent = "";
        const [name, url] = d.p[i];
        let pic;
        if (url) {
          pic = new Image(32, 32);
          pic.referrerPolicy = "no-referrer";
          pic.className = "cw-av";
          pic.alt = "";
          pic.dataset.i = initials[i];
          pic.src = url;
        } else {
          pic = document.createElement("span");
          pic.className = "cw-av";
          pic.textContent = initials[i];
        }
        const text = document.createElement("div");
        const b = document.createElement("b");
        b.textContent = name;
        const sub = document.createElement("span");
        sub.textContent = W.who(total[i], first[i] >= 0 ? d.v[first[i]] : "");
        text.append(b, sub);
        tip.append(pic, text);
        tipW = tip.offsetWidth;
        tipH = tip.offsetHeight;
      }
      const left = Math.max(8, mx + 14 + tipW > w - 8 ? mx - 14 - tipW : mx + 14);
      const top = Math.max(8, Math.min(h - tipH - 8, my - tipH - 10 < 8 ? my + 16 : my - tipH - 10));
      tip.style.translate = left + "px " + top + "px";
      tip.style.transformOrigin = `${left < mx ? "right" : "left"} ${top < my ? "bottom" : "top"}`;
      tip.classList.add("on");
    };
    stage.addEventListener("pointerenter", () => { stageRect = stage.getBoundingClientRect(); });
    // where the mouse last was on the screen, anywhere on the page: the page
    // scrolling the stage under a still mouse moves no hand, so a face shown
    // keeps its name until the mouse itself moves
    let px = NaN, py = NaN, moved = false;
    addEventListener("pointermove", (e) => {
      moved = e.screenX !== px || e.screenY !== py;
      px = e.screenX; py = e.screenY;
    }, { capture: true, passive: true });
    const hover = (e) => {
      const u = under(e);
      hovering = u.i >= 0;
      if (hovering || found < 0) showTip(u.i, u.mx, u.my);
      else wake();
    };
    stage.addEventListener("pointermove", (e) => {
      if (e.pointerType !== "mouse" || (!moved && found >= 0) || dragged) return;
      hover(e);
    });
    stage.addEventListener("pointerenter", () => { over = true; });
    stage.addEventListener("pointerleave", () => { over = false; hovering = false; if (found < 0) showTip(-1); else wake(); });

    // --- the reader's hands: the wheel, a drag, a pinch ---
    const spot = (e) => {
      const b = stageRect || (stageRect = stage.getBoundingClientRect());
      return { x: e.clientX - b.left, y: e.clientY - b.top };
    };
    let gestured = -1e9, panLock = -1e9, zoomLock = -1e9;
    stage.addEventListener("wheel", (e) => {
      const now = performance.now();
      // a wheel still scrolling the page (passing over the box) goes on
      // scrolling it, unless ctrl/cmd (or a trackpad pinch) is held
      if (!full && !e.ctrlKey && !e.metaKey && now - scrolled < 400) return;
      if (now - gestured < 120) { e.preventDefault(); return; } // Safari's pinch, as a gesture below
      const dx = e.deltaX * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? w : 1);
      const dy = e.deltaY * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? h : 1);
      const p = spot(e);
      // Pinch (ctrl/cmd + wheel) always zooms; a mouse wheel (line/page mode,
      // 120-unit wheelDelta, or >=40px vertical step across Windows DPI scaling)
      // zooms about the cursor; on a non-scrolling pane at default fit zoom,
      // any vertical wheel also zooms (chen B20-1). A trackpad two-finger slide
      // pans freely in 2D once zoomed in (or fullscreen).
      const wd = Math.abs(e.wheelDeltaY || 0);
      const ady = Math.abs(dy);
      const zoomed = cam > target() * 1.02;
      const pageCanScroll = document.documentElement.scrollHeight > (window.innerHeight || 0) + 4;
      const discrete = e.deltaMode !== 0 || (dx === 0 && (
        (wd > 0 && wd % 120 === 0) ||
        ady >= 40 ||
        (!pageCanScroll && !zoomed && ady > 0)
      ));
      const doZoom = e.ctrlKey || e.metaKey || (discrete && now >= panLock) || (dx === 0 && now < zoomLock);
      if (doZoom) {
        e.preventDefault();
        if (!e.ctrlKey && !e.metaKey) zoomLock = now + 280;
        move(Math.exp(-Math.max(-300, Math.min(300, dy)) * (e.ctrlKey ? .01 : .002)), p.x, p.y, p.x, p.y);
        hover(e); // the face under the cursor now
        return;
      }
      // Trackpad two-finger slide: when on a scrollable page at default fit
      // zoom (nothing to pan yet), let vertical scrolling move the page
      // naturally; once zoomed in or in the full window, freely pan in 2D.
      if (!full && !zoomed && dx === 0) return;
      e.preventDefault();
      panLock = now + 280;
      hovering = false;
      showTip(-1);
      move(1, p.x, p.y, p.x - dx, p.y - dy);
    }, { passive: false });
    // Safari's trackpad pinch (a touch screen's goes through the pointers below)
    let gScale = 0, touches = 0;
    stage.addEventListener("gesturestart", (e) => { if (touches) return; e.preventDefault(); gScale = 1; });
    stage.addEventListener("gesturechange", (e) => {
      if (touches || !gScale) return;
      e.preventDefault();
      gestured = performance.now();
      const p = Number.isFinite(e.clientX) ? spot(e) : { x: cx, y: cy };
      move(e.scale / gScale, p.x, p.y, p.x, p.y);
      gScale = e.scale;
      if (Number.isFinite(e.clientX)) hover(e);
    });
    stage.addEventListener("gestureend", () => { gScale = 0; });
    // a middle or left drag pans (a touch in the full window only, where a
    // second finger pinches); one that moved under 4px is still a click
    const pts = new Map();
    let dragged = false, down = null, was0 = null;
    const centre = () => {
      let x = 0, y = 0, s = 0;
      for (const p of pts.values()) { x += p.x; y += p.y; }
      x /= pts.size; y /= pts.size;
      for (const p of pts.values()) s += Math.hypot(p.x - x, p.y - y);
      return { x, y, s: s / pts.size };
    };
    stage.addEventListener("pointerdown", (e) => {
      const touch = e.pointerType === "touch";
      if (touch) touches++;
      if (touch ? !full : e.button !== 0 && e.button !== 1) return;
      if (e.button === 1) e.preventDefault(); // no autoscroll
      if (!pts.size) { dragged = false; down = spot(e); }
      pts.set(e.pointerId, spot(e));
      was0 = centre();
      try { stage.setPointerCapture(e.pointerId); } catch {}
    });
    stage.addEventListener("mousedown", (e) => { if (e.button === 1) e.preventDefault(); });
    stage.addEventListener("auxclick", (e) => { if (e.button === 1) e.preventDefault(); });
    stage.addEventListener("pointermove", (e) => {
      const p = pts.get(e.pointerId);
      if (!p) return;
      Object.assign(p, spot(e));
      const c = centre();
      if (!dragged && pts.size < 2 && Math.hypot(c.x - down.x, c.y - down.y) < 4) return;
      if (!dragged) { dragged = true; stage.classList.add("rp-pan"); hovering = false; showTip(-1); }
      move(pts.size > 1 && was0.s > 0 && c.s > 0 ? c.s / was0.s : 1, was0.x, was0.y, c.x, c.y);
      was0 = c;
    });
    const lift = (e) => {
      if (e.pointerType === "touch") touches = Math.max(0, touches - 1);
      if (!pts.delete(e.pointerId)) return;
      if (pts.size) { was0 = centre(); return; }
      stage.classList.remove("rp-pan");
      // the click this release makes (if any) comes in this same task
      if (dragged) { handled = performance.now(); wake(); setTimeout(() => { dragged = false; }); }
    };
    stage.addEventListener("pointerup", lift);
    stage.addEventListener("pointercancel", lift);
    stage.addEventListener("dblclick", (e) => { if (letGo()) e.preventDefault(); });
    stage.addEventListener("click", (e) => {
      if (dragged) return; // the end of a drag, not a click
      const u = under(e);
      if (u.i < 0) { showTip(-1); if (found >= 0) { found = -1; wake(); } return; }
      if (e.pointerType !== "mouse" && u.i !== tipFor) { showTip(u.i, u.mx, u.my); return; }
      if (d.p[u.i][2]) location.hash = encodeURIComponent(d.p[u.i][2]);
    });

    // --- the list's "In the bird" (wall.js): the bird, with that face glowing ---
    const byRow = new Map();
    d.p.forEach((p, i) => { if (p[2] && !byRow.has(p[2])) byRow.set(p[2], i); });
    window.magpieBird = {
      has: (id) => byRow.has(id),
      show(id) {
        const i = byRow.get(id);
        if (i === undefined) return false;
        const now = performance.now();
        chosen = true;
        if (playing) play(false);
        if (pos < STEPS) seek(STEPS, now);
        loadFirst(i);
        found = i; foundAt = 0; foundAsked = now; foundY = NaN; foundStill = 0; hovering = false;
        tipFor = -1;
        // a reader's own view goes to the face, at their zoom
        const n = slot[i];
        if (own && n >= 0 && n < cells.length) glide = { at: now, c: cam, x: panX, y: panY, to: held(cam, cells[n].x, cells[n].y) };
        if (!full) root.scrollIntoView({ block: "center", behavior: still.matches ? "instant" : "smooth" });
        wake();
        return true;
      },
      // where the face shown is on the stage (wall.browser.mjs looks there)
      where: () => (found >= 0 && slot[found] >= 0 ? { x: foundX, y: foundYs, at: foundAt } : null),
      // the camera: px per place, the place at the stage's middle, and
      // whether the reader holds it (replay.browser.mjs looks there)
      view: () => ({ s: cam, x: panX, y: panY, own }),
      bounds: () => (big ? { w: big.x1[N - 1] - big.x0[N - 1], h: big.y1[N - 1] - big.y0[N - 1] } : null),
    };
    document.dispatchEvent(new Event("magpie:bird"));

    // --- size, theme, and starting when seen ---
    new ResizeObserver(() => { stageRect = null; layout(); if (own) hold(); else if (!glide) { cam = target(); [panX, panY] = aim(); } unkept(); histAt = -1; wake(); }).observe(stage);
    const recolour = () => { colours(); unkept(); histAt = -1; wake(); };
    new MutationObserver(recolour).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "class"] });
    matchMedia("(prefers-color-scheme: dark)").addEventListener?.("change", recolour);
    layout();
    let loaded = document.readyState === "complete", near = false;
    const gate = () => { if (!open && loaded && near) { open = true; if (!sent) { sent = true; loadAll(); } pump(); pumpHi(); } };
    if (!loaded) addEventListener("load", () => { loaded = true; gate(); }, { once: true });
    new IntersectionObserver((es) => {
      near = es[es.length - 1].isIntersecting; gate();
    }, { rootMargin: "100% 0px" }).observe(stage);
    new IntersectionObserver((es) => {
      seen = es[es.length - 1].isIntersecting;
      if (seen) wake();
    }).observe(stage);
    if (still.matches) {
      seek(STEPS, performance.now());
    } else {
      seek(0, performance.now());
      const SETTLE = 1500, QUIET = 150;
      let calm = false, seenOnce = false;
      const settle = () => {
        let since = 0, smooth = 0, prev = 0;
        const tick = (t) => {
          since ||= t;
          smooth = prev && t - prev < 40 ? smooth + (t - prev) : 0;
          prev = t;
          if (smooth >= QUIET || t - since > SETTLE) { calm = true; go(); }
          else requestAnimationFrame(tick);
        };
        requestAnimationFrame(tick);
      };
      const go = () => { if (calm && seenOnce && !chosen) play(true); };
      if (document.readyState === "complete") settle(); else addEventListener("load", settle, { once: true });
      const io = new IntersectionObserver((es) => {
        if (es.some((x) => x.isIntersecting)) { io.disconnect(); seenOnce = true; go(); }
      }, { threshold: .35 });
      io.observe(stage);
    }
  }
})();
