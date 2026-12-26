// usemagpie.ai/cards: every contributor's card in one deck, in WebGL
// (cards.js deckPage serves the page; deck/build.mjs bundles this, with
// three, into public/deck.js). Each card is a gift card, its edge the
// colour of its core, with card.js's own two sides (window.magpieCard), laid out four ways, and one
// picked up to turn in the hand.
//
// Thousands of cards: every side is drawn small, without its picture,
// into one atlas on the GPU, a row at a time, the rows nearest the reader
// first; the few cards nearest the eye are drawn again at full size, with
// the person's picture, and shown over their small ones.
import * as THREE from "three";
import { RoomEnvironment } from "three/examples/jsm/environments/RoomEnvironment.js";
import { mergeGeometries } from "three/examples/jsm/utils/BufferGeometryUtils.js";
import { createDeckSound } from "./sound.js";

const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
const mix = (a, b, t) => a + (b - a) * t;
const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
function seeded(s) {
  let h = 1779033703 ^ s.length;
  for (let i = 0; i < s.length; i++) { h = Math.imul(h ^ s.charCodeAt(i), 3432918353); h = (h << 13) | (h >>> 19); }
  return () => { h = Math.imul(h ^ (h >>> 16), 2246822507); h = Math.imul(h ^ (h >>> 13), 3266489909); return ((h ^= h >>> 16) >>> 0) / 4294967296; };
}

const $ = (s) => document.querySelector(s);
const words = JSON.parse($("#dk-data").textContent);
const LI = Math.max(0, ["en", "zh", "ja"].indexOf(words.lang));

// the page around the deck: the layout switch, the read-out and the
// buttons for the card in the hand
const modes = $(".dk-modes"), pill = modes.querySelector(".dk-pill"), read = $(".dk-read"), acts = $(".dk-acts");
function placePill() {
  const b = modes.querySelector('[aria-pressed="true"]');
  if (!b || !b.offsetWidth) return;
  pill.style.width = b.offsetWidth + "px";
  pill.style.transform = `translateX(${b.offsetLeft}px)`;
}
const builds = (n) => (n === 1 ? words.builds[0] : words.builds[1].replace("{n}", String(n)));
const sound = createDeckSound({ button: $(".dk-sound"), slider: $(".dk-vol input"), prefsUrl: words.prefsUrl || "" });
const ui = {
  mode(m) { for (const b of modes.querySelectorAll("button")) b.setAttribute("aria-pressed", String(b.dataset.m === m)); placePill(); },
  at(c) {
    read.querySelector(".dk-no").textContent = "No. " + String(c.no).padStart(4, "0");
    read.querySelector(".dk-name").textContent = c.name;
    read.querySelector(".dk-n").textContent = builds(c.n);
  },
  held(c) {
    document.documentElement.classList.toggle("dk-held", !!c);
    if (c) {
      const prefix = words.cardPrefix || "/c/";
      acts.querySelector("a").href = `${prefix}${encodeURIComponent(c.id)}`;
    }
  },
};

function off() { document.documentElement.classList.remove("dk-on"); }

async function main() {
  // card.js is a deferred script before this one; wait for it if not
  if (!window.magpieCard) await new Promise((ok) => addEventListener("load", ok, { once: true }));
  const MC = window.magpieCard;
  const canvas = $("#dk-gl");
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({ canvas, antialias: true, alpha: true, powerPreference: "high-performance" });
  } catch (e) {
    return off();
  }
  document.documentElement.classList.add("dk-on");
  for (const el of document.querySelectorAll(".dk-modes, .dk-tools, .dk-find, .dk-sound")) el.hidden = false;
  const [list] = await Promise.all([
    fetch(words.deckUrl || "/contributors/deck.json").then((r) => (r.ok ? r.json() : null)).catch(() => null),
    // the serif the cards' names are set in, so none is drawn in another
    MC.fonts,
  ]);
  if (!list || !list.length) return off();
  const deck = start(list, renderer, canvas, MC);
  wire(deck);
}

function start(cards, renderer, canvas, MC) {
  const N = cards.length;
  // what each card's two sides say, in the page's language
  const wordsOf = (c) => ({ role: c.t[LI] || c.t[0], since: words.since });
  const artOf = (c) => MC.art(c, wordsOf(c));

  // ---- the card: 1 wide, as the drawn card's 1000x631, corner 38 ----
  const CW = 1, CH = 0.631, CR = 0.038, T = 0.011;
  const shape = new THREE.Shape();
  {
    const w = CW / 2, h = CH / 2, r = CR;
    shape.moveTo(-w + r, -h);
    shape.lineTo(w - r, -h); shape.quadraticCurveTo(w, -h, w, -h + r);
    shape.lineTo(w, h - r); shape.quadraticCurveTo(w, h, w - r, h);
    shape.lineTo(-w + r, h); shape.quadraticCurveTo(-w, h, -w, h - r);
    shape.lineTo(-w, -h + r); shape.quadraticCurveTo(-w, -h, -w + r, -h);
  }
  function face(z, flip) {
    const g = new THREE.ShapeGeometry(shape, 6).toNonIndexed();
    const p = g.attributes.position, uv = g.attributes.uv;
    for (let i = 0; i < p.count; i++) uv.setXY(i, p.getX(i) / CW + 0.5, p.getY(i) / CH + 0.5);
    if (flip) g.rotateY(Math.PI);
    g.translate(0, 0, z);
    return g;
  }
  const rim = new THREE.ExtrudeGeometry(shape, { depth: T, bevelEnabled: false, curveSegments: 6 });
  rim.translate(0, 0, -T / 2);
  // keep only the extrusion's sides
  const sides = rim.groups.find((g) => g.materialIndex === 1);
  const rimSides = new THREE.BufferGeometry();
  for (const k of ["position", "normal", "uv"]) {
    const a = rim.attributes[k], n = a.itemSize, out = new Float32Array(sides.count * n);
    for (let i = 0; i < sides.count; i++) for (let j = 0; j < n; j++) out[i * n + j] = a.array[(sides.start + i) * n + j];
    rimSides.setAttribute(k, new THREE.BufferAttribute(out, n));
  }
  const geo = mergeGeometries([face(T / 2 + 0.0004, false), face(-T / 2 - 0.0004, true), rimSides], true);
  for (const k of Object.keys(geo.attributes)) if (!["position", "normal", "uv"].includes(k)) geo.deleteAttribute(k);

  renderer.setPixelRatio(Math.min(devicePixelRatio || 1, 2));
  renderer.toneMapping = THREE.NeutralToneMapping;
  renderer.toneMappingExposure = 1.05;
  const aniso = Math.min(8, renderer.capabilities.getMaxAnisotropy());

  // ---- the atlas: every side, small, in cells; a card's front then its
  // back, side by side, so a row holds whole cards ----
  const AT = Math.min(4096, renderer.capabilities.maxTextureSize);
  let cols = 2;
  for (;;) { const cw = Math.floor(AT / cols), ch = Math.floor(cw * CH); if (Math.ceil((2 * N) / cols) * ch <= AT || cols >= 512) break; cols += 2; }
  const cellW = Math.floor(AT / cols), cellH = Math.floor(cellW * CH), rows = Math.ceil((2 * N) / cols), per = cols / 2;
  const atlas = new THREE.DataTexture(null, AT, AT);
  atlas.source.dataReady = false; // room on the GPU only; the rows are copied in
  atlas.flipY = true;
  atlas.magFilter = THREE.LinearFilter;
  // a cell is as small as a card is far: no mipmaps, which would be made
  // again over the whole atlas at each row, and bleed cell into cell
  atlas.minFilter = THREE.LinearFilter;
  atlas.generateMipmaps = false;
  atlas.colorSpace = THREE.SRGBColorSpace;
  atlas.anisotropy = aniso;
  atlas.needsUpdate = true;
  renderer.initTexture(atlas);
  // one row is drawn here, then copied into its place
  const stage = document.createElement("canvas");
  stage.width = AT; stage.height = cellH;
  const sx = stage.getContext("2d");
  const stageTex = new THREE.CanvasTexture(stage);
  const done = new Uint8Array(rows);
  const fill = { row: -1, k: 0 };
  const at0 = new THREE.Vector2();

  const scene = new THREE.Scene();
  const pm = new THREE.PMREMGenerator(renderer);
  scene.environment = pm.fromScene(new RoomEnvironment(), 0.04).texture;
  pm.dispose();
  const ROOM = 0.42;
  scene.environmentIntensity = ROOM;
  scene.fog = new THREE.Fog(0x060607, 3.2, 9);
  const camera = new THREE.PerspectiveCamera(34, 1, 0.05, 60);
  const key = new THREE.PointLight(0xffffff, 1.6, 0, 1.2), amb = new THREE.AmbientLight(0xffffff, 0.15);
  // the lights light both passes (FRONT, below)
  for (const l of [key, amb]) { l.layers.enableAll(); scene.add(l); }

  // each card's edge: the colour of its core, a shade off its paper
  // (card.js EDITION core, which the card's own page draws too)
  const lin = (hex) => new THREE.Color(hex).toArray().map((v) => v.toFixed(4)).join(", ");
  const core = (ed) => new THREE.Color().setRGB(...MC.EDITION[ed].core.map((v) => v / 255), THREE.SRGBColorSpace).getHex();
  const EDS = Object.keys(MC.EDITION), RIM = EDS.map(core);
  // per card: its two cells, how lit (1 = as is, lower = dimmed), and its
  // edition's place in EDS, for its edge
  const aCell = new THREE.InstancedBufferAttribute(new Float32Array(N * 4), 4);
  const aEd = new THREE.InstancedBufferAttribute(new Float32Array(N).map((_, i) => EDS.indexOf(MC.editionOf(cards[i]))), 1);
  const aShade = new THREE.InstancedBufferAttribute(new Float32Array(N).fill(1), 1);
  aShade.setUsage(THREE.DynamicDrawUsage);
  for (let i = 0; i < N; i++) {
    const f = 2 * i, b = 2 * i + 1;
    aCell.setXYZW(i, f % cols, Math.floor(f / cols), b % cols, Math.floor(b / cols));
  }
  geo.setAttribute("aCell", aCell);
  geo.setAttribute("aShade", aShade);
  geo.setAttribute("aEd", aEd);
  const grid = new THREE.Vector2(AT / cellW, AT / cellH), inset = new THREE.Vector2(1.5 / cellW, 1.5 / cellH);
  function patch(m, side) {
    m.onBeforeCompile = (s) => {
      s.uniforms.uGrid = { value: grid };
      s.uniforms.uInset = { value: inset };
      s.vertexShader = s.vertexShader
        .replace("#include <common>", "#include <common>\nattribute vec4 aCell;\nattribute float aShade;\nattribute float aEd;\nvarying float vShade;\nvarying float vEd;\nuniform vec2 uGrid;\nuniform vec2 uInset;")
        .replace("#include <uv_vertex>", "#include <uv_vertex>\nvShade = aShade;\nvEd = aEd;" + (side ? `\n#ifdef USE_MAP\nvMapUv = (aCell.${side} + uInset + vMapUv * (1.0 - 2.0 * uInset)) / uGrid;\n#endif` : ""));
      s.fragmentShader = s.fragmentShader
        .replace("#include <common>", "#include <common>\nvarying float vShade;\nvarying float vEd;")
        .replace("#include <dithering_fragment>", "gl_FragColor.rgb *= vShade;\n#include <dithering_fragment>");
      // the edge in its card's core
      if (!side) s.fragmentShader = s.fragmentShader.replace("vec4 diffuseColor = vec4( diffuse, opacity );", `vec4 diffuseColor = vec4( ${RIM.map((c, i) => (i < RIM.length - 1 ? `vEd < ${i}.5 ? ` : "") + `vec3(${lin(c)})`).join(" : ")}, opacity );`);
    };
    m.customProgramCacheKey = () => "deck-" + side;
  }
  // the card is paper: nothing clear over it, whose mirror of the room was
  // a grey film on the black, as if it were laminated. Its metal's light is
  // in its drawing
  const faceMat = (map) => new THREE.MeshPhysicalMaterial({ map, roughness: 1, metalness: 0, specularIntensity: 0, toneMapped: false });
  const mFront = faceMat(atlas), mBack = faceMat(atlas);
  const mRim = new THREE.MeshPhysicalMaterial({ color: RIM[0], metalness: 0, roughness: 0.6 });
  patch(mFront, "xy"); patch(mBack, "zw"); patch(mRim, "");
  const mesh = new THREE.InstancedMesh(geo, [mFront, mBack, mRim], N);
  mesh.instanceMatrix.setUsage(THREE.DynamicDrawUsage);
  mesh.frustumCulled = false;
  scene.add(mesh);

  // The card in the hand is drawn in a pass of its own, after the deck and
  // over it (layer FRONT, the depth cleared between). Held before the eye it
  // is nearer than every card on the table, but a turn puts its far edge as
  // deep as half its width, up to 0.45, and 翻阅's pile on a wide screen is
  // only ~0.4 behind it: drawn in one depth, the pile cut through it. Put
  // back, it leaves the pass once it cuts into no card (clear, below).
  const FRONT = 1;
  let lifted = -1;
  // it is drawn from the atlas, as the deck draws it, until its full-size
  // drawing is ready (its picture can take a while)
  const geo1 = geo.clone();
  geo1.setAttribute("aCell", new THREE.InstancedBufferAttribute(new Float32Array(4), 4));
  geo1.setAttribute("aShade", new THREE.InstancedBufferAttribute(new Float32Array(1), 1));
  geo1.setAttribute("aEd", new THREE.InstancedBufferAttribute(new Float32Array(1), 1));
  const one = new THREE.InstancedMesh(geo1, [mFront, mBack, mRim], 1);
  one.frustumCulled = false;
  one.layers.set(FRONT);
  one.visible = false;
  scene.add(one);

  // ---- the cards nearest the eye, drawn at full size ----
  const big = new Map(); // i -> { w, tex: [front, back] }, oldest first
  // at most BIG of them, and as many pixels as BIG at 512 and two at 2048
  // (the cards read are drawn as wide as they show)
  const BIG = 28, AREA = BIG * 512 * 512 + 2 * 2048 * 2048;
  let area = 0;
  function drawBig(i, w) {
    const a = artOf(cards[i]), h = Math.round((w * a.H) / a.W), k = w / a.W;
    const was = big.get(i), g = was ? was.g : [0, 0];
    let x0 = null;
    const tex = [0, 1].map((s) => {
      const cv = document.createElement("canvas");
      cv.width = w; cv.height = h;
      const x = cv.getContext("2d");
      x.setTransform(k, 0, 0, k, 0, 0);
      if (s) a.back(x); else { x0 = x; a.front(x, false, g); }
      const t = new THREE.CanvasTexture(cv);
      t.colorSpace = THREE.SRGBColorSpace;
      t.anisotropy = aniso;
      return t;
    });
    if (was) { big.delete(i); area -= was.w * was.w; for (const t of was.tex) t.dispose(); }
    big.set(i, { w, tex, a, x: x0, g, lit: [g[0], g[1]] });
    area += w * w;
    // the oldest go first; one on the screen is kept, and moved to the end
    for (let n = big.size; (big.size > BIG || area > AREA) && n > 0; n--) {
      const [j, o] = big.entries().next().value;
      big.delete(j);
      if (pool.some((m) => m.userData.i === j)) { big.set(j, o); continue; }
      area -= o.w * o.w;
      for (const t of o.tex) t.dispose();
    }
  }
  // The metal of the card under the pointer, or in the hand, is drawn again
  // as the light goes over it, as on a card's own page (card.js):
  // what a polished thing reflects moves twice as far as the thing is
  // turned. Its paper is as it was; only one is drawn a frame, and a slow
  // machine spends a third of its time on it, no more
  const TILT = [Math.PI / 20, (7 * Math.PI) / 180];
  let litAt = 0;
  function toward(i, to) {
    to[0] = to[1] = 0;
    if (still || drag && state.held < 0) return;
    if (i === state.held) {
      // turned in the hand: by how its face is turned from the eye
      const n = tmpV.set(0, 0, 1).applyQuaternion(tmpQ.copy(camera.quaternion).invert().multiply(Q[i]));
      if (n.z > 0) { to[0] = clamp(2 * n.x, -0.6, 0.6); to[1] = clamp(-2 * n.y, -0.6, 0.6); }
    } else if (i === state.hover) {
      const at = onCard(i);
      if (at) { to[0] = 2 * Math.sin(at.x * TILT[0]); to[1] = 2 * Math.sin(at.y * TILT[1]); }
    }
  }
  // a press just made, or a finger going fast: its speed is the throw's,
  // read off its moves, and a drawing between two of them would hold them
  // up. The light catches up as the finger slows
  const quick = (now) => !!drag && now - drag.t < 120 && (!drag.moved || Math.hypot(drag.vx, drag.vy) > 0.3);
  const to = [0, 0];
  function relight(now, dt, busy) {
    let next = null, most = 0;
    for (const m of pool) {
      const b = m.userData.i >= 0 && m.visible ? big.get(m.userData.i) : null;
      if (!b) continue;
      if (!deal.on) {
        toward(m.userData.i, to);
        const e = 1 - Math.exp(-dt * 15), there = Math.hypot(to[0] - b.g[0], to[1] - b.g[1]) < 0.004;
        for (const c of [0, 1]) b.g[c] = there ? to[c] : mix(b.g[c], to[c], e);
      }
      const d = Math.hypot(b.g[0] - b.lit[0], b.g[1] - b.lit[1]);
      if (d > most) { most = d; next = b; }
    }
    if (!next || busy || now < litAt || quick(now)) return;
    const t0 = performance.now();
    next.x.clearRect(0, 0, next.a.W, next.a.H);
    next.a.front(next.x, false, next.g);
    next.lit = [next.g[0], next.g[1]];
    next.tex[0].needsUpdate = true;
    // given to the card here, not by the frame's own drawing: a browser
    // that draws the canvas only as it is read (WebKit) spends its time now
    renderer.initTexture(next.tex[0]);
    litAt = now + 3 * (performance.now() - t0);
    state.relit = (state.relit || 0) + 1;
  }
  const plain = geo.clone();
  plain.deleteAttribute("aCell"); plain.deleteAttribute("aShade");
  const blank = new THREE.DataTexture(new Uint8Array([13, 13, 15, 255]), 1, 1);
  blank.needsUpdate = true;
  const POOL = 12;
  const pool = Array.from({ length: POOL }, () => {
    const m = new THREE.Mesh(plain, [faceMat(blank), faceMat(blank), mRim.clone()]);
    m.material[2].onBeforeCompile = () => {};
    m.material[2].customProgramCacheKey = () => "rim";
    m.matrixAutoUpdate = false;
    m.visible = false;
    m.userData.i = -1;
    scene.add(m);
    return m;
  });

  // ---- the motion: each card springs toward where its layout wants it ----
  const P = cards.map(() => new THREE.Vector3(0, -3, -2)), V = cards.map(() => new THREE.Vector3());
  const Q = cards.map(() => new THREE.Quaternion().setFromEuler(new THREE.Euler(-Math.PI / 2, 0, 0)));
  const S = new Float32Array(N).fill(1), SH = new Float32Array(N).fill(0);
  // how thick, of T: a card in a pile is as thick as its place in it, so
  // its side never shares the depth of the ones over and under it (the
  // sides would fight, and a night card's would show their gold)
  const TH = new Float32Array(N).fill(1);
  const due = new Float32Array(N); // when a card starts toward a new layout
  const pin = new Uint8Array(N); // 1: in its place, moving with its layout
  const H = new Float32Array(N); // under the pointer: 0 to 1
  // where its layout had it last frame (tok: for the layout it has now), so
  // one on its way moves with the layout as well as toward its place: a
  // turning sky or a running wheel leaves it no way behind
  const TP = cards.map(() => new THREE.Vector3()), TQ = cards.map(() => new THREE.Quaternion()), TS = new Float32Array(N), tok = new Uint8Array(N);
  // one on its way that has come no nearer its place for a while (stall,
  // and the nearest it got, GD), or that the others squeeze below half its
  // place's size, goes out of sight where it is (gone), and comes back at
  // its place. Out of sight is a size of 0, not a small one: left at 1%,
  // or growing only to be squeezed again, dozens of cards flew to 卡夹 for
  // three seconds as specks (chen, A003)
  const stall = new Float32Array(N), gone = new Uint8Array(N), GD = new Float32Array(N).fill(Infinity);
  // from one view to another the old view goes out of sight where it lies
  // (away), and only once all of it has (leaving) does the new one come up,
  // each card in its own place there, so the two are never on the table
  // together. Flown from one to the other they went by each other nearly
  // flat, where no push keeps two apart, their faces torn in bands, for two
  // seconds (chen, 12-25 and 12-26). The card being read alone is carried
  // over, drawn over the rest until it lies in its place (carry). open runs
  // 0 to 1 as the new view opens out: 铺开 is drawn out from its middle like
  // a fan of cards, each at its own height, and 翻阅's piles close up
  const away = new Uint8Array(N), OUT = 0.13;
  let leaving = 0, carry = -1, open = 1, openT = -1;
  const jit = cards.map((c) => { const r = seeded(c.id); return [r() * 2 - 1, r() * 2 - 1, r() * 2 - 1]; });

  const state = { mode: "book", f: 0, ft: 0, fv: 0, held: -1, hover: -1, t: 0, narrow: false, aspect: 1, solo: false, hand: 0, deal: null };
  const tmpE = new THREE.Euler(), tmpQ = new THREE.Quaternion(), tmpQ2 = new THREE.Quaternion(), tmpV = new THREE.Vector3(), tmpV2 = new THREE.Vector3(), tmpM = new THREE.Matrix4();
  const out = { p: new THREE.Vector3(), q: new THREE.Quaternion(), s: 1, sh: 1, th: 1 };
  const qe = (x, y, z) => out.q.setFromEuler(tmpE.set(x, y, z));
  const X = new THREE.Vector3(1, 0, 0), Z = new THREE.Vector3(0, 0, 1);

  const cam = { p: new THREE.Vector3(0, 0.4, 3), at: new THREE.Vector3(), pt: new THREE.Vector3(0, 0.4, 3), att: new THREE.Vector3(), fov: 34, fovt: 34, fogt: [3.2, 9] };
  // the sky's size: as many cards as there are, a galaxy the same width
  const skyR = 2.75, skyS = clamp(0.34 * Math.sqrt(300 / N), 0.06, 0.34);

  const L = {
    // a book of cards on a table: the next card face up on the right, the
    // one just read turned over onto the left, its back up, so the left
    // page always says what the person before built
    book: {
      cam(n) { return n ? [[0, 2.45, 1.3], [0, 0, 0.1], 40, [2.6, 6]] : [[0, 1.62, 0.92], [0, 0, 0.05], 38, [2.4, 5]]; },
      at(i) {
        const n = state.narrow, g = n ? 0.36 : 0.58, K = 36, lay = 0.0042, apart = 1 + 1.6 * (1 - open);
        const u = clamp(state.f - i, 0, 1); // 0: still to read, 1: turned over
        const dd = u >= 1 ? state.f - 1 - i : i - state.f;
        // the one on top, the page being read, is a whole card thick and
        // rests on the pile: its own side is what shows under its face
        const top = 1 - clamp(dd, 0, 1);
        const y = (K - clamp(dd, 0, K)) * lay * apart + ((T - lay) / 2) * top;
        // the few right under the top one lie square with it: one turned a
        // little shows its face's colour out from under the top one's side,
        // which then reads as that side's
        const a = u * Math.PI, sway = (1 - Math.sin(a)) * clamp(dd - 3, 0, 9) / 9;
        const flat = tmpQ.setFromEuler(tmpE.set(-Math.PI / 2, 0, jit[i][2] * 0.035 * sway));
        const up = Math.min(1, u * 8, (1 - u) * 8);
        const lift = Math.max(y, K * lay * apart * up) + g * Math.sin(a);
        // under the top one it is one layer thick; it takes its own
        // thickness as it comes to the top or lifts to turn
        out.th = mix(mix(lay / T, 1, top), 1, clamp(up, 0, 1));
        if (n) {
          // a flip pad: from the pile near you over to the one beyond, half
          // turning in its own plane on the way so its back reads the right
          // way up. Every turning card lies in a plane through the hinge, so
          // two never cross as long as none reaches the hinge: the card goes
          // out as far from it as its turn needs
          const e = 0.5 * Math.abs(Math.sin(u * Math.PI)) + (CH / 2) * Math.abs(Math.cos(u * Math.PI));
          const r = g + e - CH / 2;
          out.p.set(jit[i][0] * 0.008 * sway, lift + (r - g) * Math.sin(a), r * Math.cos(a));
          out.q.setFromAxisAngle(X, -a).multiply(flat);
          if (u > 0) out.q.multiply(tmpQ2.setFromAxisAngle(Z, u * Math.PI));
        } else {
          // a book: from the right page over the spine to the left
          out.p.set(g * Math.cos(a) + jit[i][0] * 0.008 * sway, lift, jit[i][1] * 0.008 * sway);
          out.q.setFromAxisAngle(Z, a).multiply(flat);
        }
        // a pile shows its top few dozen. One past them goes out of sight
        // about its middle as it goes under: lying where the last one lies,
        // at full size their sides would share a depth
        out.s = clamp(K + 1 - dd, 0.0001, 1);
        out.sh = dd > 12 ? 0.5 : 1;
      },
      // which comes in first: a pile is laid from the bottom up (a card
      // can't get under one already in its place), the page turning last
      rank(i) {
        const u = clamp(state.f - i, 0, 1), dd = u >= 1 ? state.f - 1 - i : i - state.f;
        return u > 0 && u < 1 ? 41 : 40 - clamp(dd, 0, 40);
      },
    },
    // a rotary file: the cards stand on a drum, the one up front faces you,
    // those after lean in close behind it, those before have fallen forward
    wheel: {
      cam(n) { return n ? [[0.55, 0.9, 3.3], [0, 0.2, 0], 36, [2.8, 6]] : [[1.25, 0.72, 2.5], [0.05, 0.2, 0], 34, [2.4, 5]]; },
      at(i) {
        const d = i - state.f;
        const a = d >= 0 ? -clamp(Math.min(d, 1) * 0.16 + Math.max(d - 1, 0) * 0.1, 0, 1.8) : clamp(Math.min(-d, 1) * 0.95 + Math.max(-d - 1, 0) * 0.06, 0, 1.75);
        const rr = 0.12 + CH / 2;
        out.p.set(0, Math.cos(a) * rr - 0.25, Math.sin(a) * rr);
        qe(a, 0, 0);
        out.s = Math.abs(d) > 18 ? 0.0001 : 1;
        out.sh = 1 - clamp((Math.abs(d) - 6) / 14, 0, 0.6);
      },
    },
    // a dealer's spread across a table, each card a sliver over the next,
    // the one at your hand drawn out of the line
    spread: {
      cam(n) { return n ? [[0, 2.3, 2.7], [0, 0, 0.15], 40, [2.8, 6.5]] : [[0, 1.55, 2.2], [0, 0, 0.12], 34, [2.4, 6]]; },
      at(i) {
        const d = i - state.f, ad = Math.abs(d), gap = state.narrow ? 0.085 : 0.11;
        // drawn out along itself: at any width each keeps its own height
        const x = Math.sign(d) * (Math.min(ad, 1) * 0.42 + Math.max(ad - 1, 0) * gap) * mix(0.1, 1, open);
        const lift = Math.max(0, 1 - ad), tilt = lift * 0.62;
        // its near edge, tilted down, stays over the cards beside it
        const up = Math.max(lift * 0.16, (CH / 2) * Math.sin(tilt) + T * 1.3 * Math.min(1, lift * 6));
        out.p.set(x, -0.0006 * d + up, -x * x * 0.09 + lift * 0.3);
        qe(-Math.PI / 2 + tilt, 0, -x * 0.18);
        out.s = ad > 60 ? 0.0001 : 1;
        out.sh = 1 - clamp((ad - 8) / 30, 0, 0.7);
      },
      // the whole line is drawn out at once
      rank() { return 0; },
    },
    // every card at once: a slow galaxy, the first credited at its heart
    sky: {
      cam(n) { return n ? [[0, 7.4, 6.6], [0, 0, 0.3], 44, [6, 15]] : [[0, 4.1, 3.9], [0, -0.2, 0.3], 40, [4, 10]]; },
      at(i) {
        const r = skyR * Math.sqrt((i + 0.6) / N) * (state.narrow ? 0.9 : 1), a = i * 2.39996323 + state.t * 0.035 + state.f * 0.04;
        out.p.set(Math.cos(a) * r, Math.sin(i * 0.7 + state.t * 0.6) * 0.03, Math.sin(a) * r);
        qe(-0.95, 0, jit[i][2] * 0.18);
        out.s = skyS; out.sh = 1;
      },
      // bloom radially outward from the galaxy's exact centre (0, 0, 0)
      rank(i) { return Math.sqrt((i + 0.6) / N) * 35; },
    },
  };

  // ---- no card passes through another ----
  // A card in its place moves with its layout, and no layout has two cards
  // cross at any point of the deck (deck.browser.mjs checks each). A card
  // on its way somewhere is a box a hair thick: wherever it would cut into
  // another, it is pushed out the shortest way (the separating axis test of
  // two boxes), and stops going that way. Two cards near parallel may pass:
  // that is a pile closing up, not one card cutting another.
  const AX = new Float32Array(N * 9), ord = [], pairs = [];
  const HT = 0.0003, PAR = 0.05;
  function axesOf(i) {
    const { x, y, z, w } = Q[i], o = i * 9;
    AX[o] = 1 - 2 * (y * y + z * z); AX[o + 1] = 2 * (x * y + w * z); AX[o + 2] = 2 * (x * z - w * y);
    AX[o + 3] = 2 * (x * y - w * z); AX[o + 4] = 1 - 2 * (x * x + z * z); AX[o + 5] = 2 * (y * z + w * x);
    AX[o + 6] = 2 * (x * z + w * y); AX[o + 7] = 2 * (y * z - w * x); AX[o + 8] = 1 - 2 * (x * x + y * y);
  }
  // the pair under test: offsets into AX, half sizes, centre to centre
  let oa = 0, ob = 0, a0 = 0, a1 = 0, b0 = 0, b1 = 0, tx = 0, ty = 0, tz = 0, deep = 0, Lx = 0, Ly = 0, Lz = 0;
  function axis(lx, ly, lz) {
    const len = Math.hypot(lx, ly, lz);
    if (len < 1e-6) return true; // edges parallel: the faces' axes decide
    lx /= len; ly /= len; lz /= len;
    const A = AX;
    const ra = a0 * Math.abs(A[oa] * lx + A[oa + 1] * ly + A[oa + 2] * lz) + a1 * Math.abs(A[oa + 3] * lx + A[oa + 4] * ly + A[oa + 5] * lz) + HT * Math.abs(A[oa + 6] * lx + A[oa + 7] * ly + A[oa + 8] * lz);
    const rb = b0 * Math.abs(A[ob] * lx + A[ob + 1] * ly + A[ob + 2] * lz) + b1 * Math.abs(A[ob + 3] * lx + A[ob + 4] * ly + A[ob + 5] * lz) + HT * Math.abs(A[ob + 6] * lx + A[ob + 7] * ly + A[ob + 8] * lz);
    const dt_ = tx * lx + ty * ly + tz * lz, d = ra + rb - Math.abs(dt_);
    if (d <= 0) return false;
    if (d < deep) { deep = d; const s = dt_ < 0 ? -1 : 1; Lx = lx * s; Ly = ly * s; Lz = lz * s; }
    return true;
  }
  // how deep a cuts into b, with the way out (from a toward b) in L; -1: clear
  function sat(a, b) {
    oa = a * 9; ob = b * 9;
    const A = AX;
    const cx = A[oa + 7] * A[ob + 8] - A[oa + 8] * A[ob + 7], cy = A[oa + 8] * A[ob + 6] - A[oa + 6] * A[ob + 8], cz = A[oa + 6] * A[ob + 7] - A[oa + 7] * A[ob + 6];
    if (cx * cx + cy * cy + cz * cz < PAR * PAR) return -1;
    a0 = (CW / 2) * S[a]; a1 = (CH / 2) * S[a]; b0 = (CW / 2) * S[b]; b1 = (CH / 2) * S[b];
    tx = P[b].x - P[a].x; ty = P[b].y - P[a].y; tz = P[b].z - P[a].z;
    deep = Infinity;
    for (let k = 0; k < 9; k += 3) if (!axis(A[oa + k], A[oa + k + 1], A[oa + k + 2]) || !axis(A[ob + k], A[ob + k + 1], A[ob + k + 2])) return -1;
    for (let i = 0; i < 9; i += 3) for (let j = 0; j < 9; j += 3) {
      const ux = A[oa + i], uy = A[oa + i + 1], uz = A[oa + i + 2], vx = A[ob + j], vy = A[ob + j + 1], vz = A[ob + j + 2];
      if (!axis(uy * vz - uz * vy, uz * vx - ux * vz, ux * vy - uy * vx)) return -1;
    }
    return deep;
  }
  // card i cuts into none of the deck's
  function clear(i) {
    axesOf(i);
    for (let j = 0; j < N; j++) {
      if (j === i || S[j] <= 0.02 || P[i].distanceToSquared(P[j]) > (0.6 * (S[i] + S[j]) + 0.02) ** 2) continue;
      axesOf(j);
      if (sat(i, j) >= 0) return false;
    }
    return true;
  }
  // room around each pair found, so a push within it meets no card unseen
  const GAP = 0.05, PX = new Float32Array(N * 3);
  const MINX = new Float32Array(N), MAXX = new Float32Array(N), RAD = new Float32Array(N);
  function collide() {
    ord.length = 0;
    let moving = false;
    // the card in the hand is drawn over the deck in a pass of its own, so it
    // never shows through another, and nothing pushes it off its way (put
    // back, it joins the deck as soon as it is clear of every card)
    for (let i = 0; i < N; i++) if (S[i] > 0.02 && i !== lifted && !away[i]) { ord.push(i); if (!pin[i]) moving = true; }
    if (!moving) return;
    for (const i of ord) axesOf(i);
    // a push can carry one past the pairs found before it: once one has
    // gone further than the room they were found with, they are found again
    for (let round = 0; ; round++) {
      for (const i of ord) { PX[i * 3] = P[i].x; PX[i * 3 + 1] = P[i].y; PX[i * 3 + 2] = P[i].z; }
      findPairs();
      if (round === 4 || pairs.length === 0) break;
      push();
      let far = 0;
      for (const i of ord) far = Math.max(far, (P[i].x - PX[i * 3]) ** 2 + (P[i].y - PX[i * 3 + 1]) ** 2 + (P[i].z - PX[i * 3 + 2]) ** 2);
      if (far < (GAP / 2) ** 2) break;
    }
    if (pairs.length) shrinkStuck();
  }
  function findPairs() {
    // Exact interval sweep-and-prune on [x - (r + GAP/2), x + (r + GAP/2)]:
    // when sorted by MINX, minX[b] > maxX[a] guarantees no later card overlaps
    // a's reach regardless of how large other cards in the scene are (fixing
    // O(N^2) blowups when tiny sky cards coexist with full-size book cards,
    // chen 2026-12-21-B12).
    const halfGap = GAP * 0.5;
    for (let x = 0; x < ord.length; x++) {
      const i = ord[x], r = 0.6 * S[i] + 0.01, px = P[i].x;
      RAD[i] = r;
      MINX[i] = px - r - halfGap;
      MAXX[i] = px + r + halfGap;
    }
    ord.sort((a, b) => MINX[a] - MINX[b]);
    pairs.length = 0;
    const A = AX, par2 = PAR * PAR;
    for (let x = 0; x < ord.length; x++) {
      const a = ord[x], axMax = MAXX[a], ra = RAD[a];
      const pax = P[a].x, pay = P[a].y, paz = P[a].z;
      const pinA = pin[a], oA = a * 9, anx = A[oA + 6], any = A[oA + 7], anz = A[oA + 8];
      for (let y = x + 1; y < ord.length; y++) {
        const b = ord[y];
        if (MINX[b] > axMax) break;
        if (pinA && pin[b]) continue;
        // Cards with near-parallel face normals never intersect in sat();
        // skipping them here avoids queueing thousands of coplanar sky pairs.
        const oB = b * 9, bnx = A[oB + 6], bny = A[oB + 7], bnz = A[oB + 8];
        const cx = any * bnz - anz * bny, cy = anz * bnx - anx * bnz, cz = anx * bny - any * bnx;
        if (cx * cx + cy * cy + cz * cz < par2) continue;
        const lim = ra + RAD[b] + GAP;
        const dy = P[b].y - pay;
        if (dy > lim || dy < -lim) continue;
        const dz = P[b].z - paz;
        if (dz > lim || dz < -lim) continue;
        const dx = P[b].x - pax;
        if (dx * dx + dy * dy + dz * dz > lim * lim) continue;
        pairs.push(a, b);
      }
    }
  }
  function push() {
    for (let it = 0; it < 6; it++) {
      let hit = false;
      for (let k = 0; k < pairs.length; k += 2) {
        const a = pairs[k], b = pairs[k + 1], d = sat(a, b);
        if (d < 0) continue;
        hit = true;
        // the one nearer its place goes on; the other gives way. Pushed
        // half each, two on their way could hold each other off for good
        let wa = pin[a] ? 0 : 1, wb = pin[b] ? 0 : 1;
        if (wa && wb) { if (P[a].distanceToSquared(TP[a]) < P[b].distanceToSquared(TP[b])) wa = 0; else wb = 0; }
        const m = d + 0.0004;
        tmpV.set(Lx, Ly, Lz);
        if (wa) { P[a].addScaledVector(tmpV, -m); const v = V[a].dot(tmpV); if (v > 0) V[a].addScaledVector(tmpV, -v); }
        if (wb) { P[b].addScaledVector(tmpV, m); const v = V[b].dot(tmpV); if (v < 0) V[b].addScaledVector(tmpV, -v); }
      }
      if (!hit) break;
    }
  }
  function shrinkStuck() {
    // one still caught between two others gives way by growing smaller
    // for the moment, never by passing through. Under half its place's
    // size it goes out of sight, and comes back at its place
    for (let k = 0; k < pairs.length; k += 2) {
      const a = pairs[k], b = pairs[k + 1];
      if (S[a] <= 0.02 || S[b] <= 0.02) continue;
      while (sat(a, b) >= 0) {
        const c = pin[a] ? b : pin[b] ? a : S[a] < S[b] ? a : b;
        S[c] *= 0.8;
        if (!pin[c] && c !== state.held && S[c] < TS[c] * 0.5) gone[c] = 1;
        if (S[c] <= 0.02) { S[c] = 0; break; }
      }
    }
  }

  // the way into or out of a card's place: off the drum along it, else up.
  // A card leaves that way before it turns, and comes in that way once
  // lined up, so it never turns among the cards beside it
  function wayOf(m, q, dir) { dir.set(0, 1, 0); if (m === "wheel") dir.applyQuaternion(q); return dir; }
  const wayLen = (m, s) => (m === "wheel" ? 0.7 : 0.62) * Math.max(s, 0.1);

  // the held card, before the eye
  const hand = { q: new THREE.Quaternion(), w: new THREE.Vector2(), flip: 0, ft: 0, lean: new THREE.Vector2() };
  // how far before the eye, and how far over its middle, it is held
  const HELD = () => (state.narrow ? 1.55 : 1.45), RISE = () => (state.narrow ? 0.06 : 0.04);
  function heldAt() {
    const fwd = tmpV.copy(cam.at).sub(camera.position).normalize();
    const dist = HELD();
    out.p.copy(camera.position).addScaledVector(fwd, dist);
    out.p.addScaledVector(tmpV.set(0, 1, 0).applyQuaternion(camera.quaternion), RISE());
    out.q.copy(camera.quaternion).multiply(tmpQ.setFromEuler(tmpE.set(hand.lean.y, hand.lean.x, 0))).multiply(hand.q).multiply(tmpQ.setFromAxisAngle(tmpV.set(0, 1, 0), hand.flip * Math.PI));
    const vh = 2 * dist * Math.tan((camera.fov * Math.PI) / 360), vw = vh * camera.aspect;
    out.s = Math.min(0.9, (vw * 0.84) / CW, (vh * 0.5) / CH);
    // the key light is nearest here: 1.2 of the paper's own white, which
    // took a white card's face out; at this it is as light as on its page
    out.sh = 0.84;
  }

  // ---- dealt: a flick up (or ↑) throws the card in the hand away, and
  // the camera goes after it. The throw is the flick's: the card leaves at the
  // finger's speed, mostly away from the eye with some lift, under gravity
  // and the air's drag, spinning in its plane as fast as it was thrown, so
  // a harder flick goes further, higher and longer. Past the top of its
  // climb the air takes hold of it: gravity lets go, and it glides to a
  // stop where it is, up in the air, righting itself on the way into its
  // pose: its wide side level, leaning back, turned a little off the
  // camera and tipped a little. It is always a while in the air, even
  // thrown softly. It leaves the hand first, then the camera chases it,
  // behind it, above and to one side, rising and falling with it; as it
  // slows the camera swoops round and low to it; as it stops the shot
  // punches in and shakes once, a ring runs out from behind it, and it
  // locks into place with one shiver. Then, the card still, the camera
  // goes once round it, rising a little over its far side, and holds
  // before its face, a light passing over it. A touch (or Space)
  // ends it: the camera comes back and the card to the hand; Escape puts
  // it back in the deck. Never with reduced motion.
  const V3 = () => new THREE.Vector3();
  const deal = { on: false, t0: 0, side: 1, s: 1, fov0: 34, fov1: 30, dist: 1, n: 0, X: null, Y: null, Z: null, spin: 0, turns: 0, lean: 0, reach: 0, land: 1, end: 4, kick: 0, OFF: V3(), right: V3(), P0: V3(), Q0: new THREE.Quaternion(), A0: V3(), Qb: new THREE.Quaternion(), nz: V3(), C: V3(), dir: V3(), at: V3(), fh: V3(), lx: 0.5, env: 1, hi: 0 };
  const back = { t: -1, p: V3(), at: V3(), fov: 34 };
  const UP = new THREE.Vector3(0, 1, 0), XA = new THREE.Vector3(1, 0, 0), ZA = new THREE.Vector3(0, 0, 1);
  // how much of the room's light is left on its face when its reflection
  // turns up to the ceiling; the swoop's longest run before the stop; the
  // wait after it, the turn round it and the hold after that
  const DIM = 0.15, SW = 0.9, WAIT = 0.3, ORBIT = 4.6, HOLD = 1.2, DT = 1 / 240;
  // the throw: how much faster than the finger, and the most; the air:
  // gravity, linear and square drag, curl; the least it is thrown up, so
  // even a soft flick is long in the air; how hard the air holds it past
  // the top, how long it takes to, and the speed it stops at
  const GAIN = 5, FAST = 46, GRAV = 1.5, K1 = 0.11, K2 = 0.025, CURL = 0.02, MINUP = 3.2, GRIPK = 1.4, GRIP = 0.7, STOP = 0.06;
  // the spin: W0 to W1 turns a second as it leaves the hand, faster the
  // harder it was thrown, and braked by the same air as its flight, KS
  // times as hard: fastest near the hand, losing most of it early while
  // the card is fast and the drag strong, slower the further it goes, and
  // still as it stops. At most 0.3 of a turn a frame: smeared over its
  // turn (smear), it never looks to spin back. Without the smear (no float
  // target) a fifth of a turn a frame
  const W0 = 12, W1 = 16, KS = 0.7;
  // the chase: how long behind the card in time, or how far behind it if
  // that is sooner; how long it takes to come round behind it, and how far
  // out to the side
  const LAG = 0.1, LAGD = 0.5, ROUND = 0.9, SIDE = 0.3;
  // the pose: leaning back, turned off the camera's last look, which is
  // round to one side and a little up at it, and tipped in its plane
  const LEAN = 0.1, TURN = 0.28, SWING = 0.5, LOW = 0.12, TIP = 0.07;
  const outC = (u) => 1 - (1 - u) ** 3;
  const inOut = (u) => (u < 0.5 ? 8 * u ** 4 : 1 - (-2 * u + 2) ** 4 / 2); // ≈ cubic-bezier(.77,0,.175,1)
  const bez = (o, a, b, c, u) => o.copy(a).multiplyScalar((1 - u) ** 2).addScaledVector(b, 2 * u * (1 - u)).addScaledVector(c, u * u);
  // where the card's middle is at deal time t, on the flight worked out at
  // the throw (240 steps a second, up to the stop)
  function flight(t, o) {
    const u = clamp(t, 0, deal.land) / DT, k = Math.min(Math.floor(u), deal.n - 2), f = u - k;
    return o.set(mix(deal.X[k], deal.X[k + 1], f), mix(deal.Y[k], deal.Y[k + 1], f), mix(deal.Z[k], deal.Z[k + 1], f));
  }
  // how far round it has spun at deal time t, 0 to 1 of its turns
  function spun(t) {
    const u = clamp(t, 0, deal.land) / DT, k = Math.min(Math.floor(u), deal.n - 2);
    return mix(deal.R[k], deal.R[k + 1], u - k);
  }
  // its wide side level, leaning back, tipped
  const poseQ = (q) => q.copy(deal.Qb).multiply(tmpQ.setFromAxisAngle(XA, -LEAN)).multiply(tmpQ.setFromAxisAngle(ZA, deal.side * TIP));
  // vx, vy: the finger's speed as it let go, px/ms, y down the screen
  function dealOut(vx, vy) {
    const i = state.held;
    if (i < 0 || still) return;
    const fwd = V3().subVectors(cam.at, camera.position).normalize();
    const right = V3().set(1, 0, 0).applyQuaternion(camera.quaternion);
    // away from the eye along the ground, and across it
    const fh = fwd.clone().setY(0);
    if (fh.lengthSq() < 1e-4) fh.set(0, 1, 0).applyQuaternion(camera.quaternion).setY(0);
    fh.normalize();
    const rh = V3().crossVectors(fh, UP).normalize();
    deal.on = true; deal.t0 = state.t; deal.side = vx >= 0 ? 1 : -1; deal.s = S[i];
    deal.A0.copy(cam.at); deal.P0.copy(P[i]); deal.Q0.copy(Q[i]); deal.right.copy(right);
    deal.OFF.copy(camera.position).sub(P[i]);
    deal.fh.copy(fh);
    // the finger's speed on the screen, as the card's in the world: the
    // world's width of a pixel where the card is held
    const ppu = (canvas.clientHeight || innerHeight) / (2 * deal.OFF.length() * Math.tan((camera.fov * Math.PI) / 360));
    let sx = (vx * 1000) / ppu, sy = (-vy * 1000) / ppu;
    // thrown harder than the finger moved, so it goes a long way
    sx *= GAIN; sy *= GAIN;
    const sp0 = Math.hypot(sx, sy), cap = Math.min(1, FAST / (sp0 || 1));
    sx *= cap; sy *= cap;
    const sp = sp0 * cap;
    // up the screen is away from the eye, with some lift
    const v = V3().addScaledVector(rh, sx).addScaledVector(UP, Math.max(MINUP, sy * 0.8)).addScaledVector(fh, Math.max(sy, 0) * 0.9);
    const p = deal.P0.clone(), a = V3(), c = V3(), curl = CURL * -deal.side * (4 + Math.min(sp, 8));
    const max = Math.ceil(12 / DT);
    deal.X = new Float32Array(max); deal.Y = new Float32Array(max); deal.Z = new Float32Array(max);
    const R = (deal.R = new Float64Array(max));
    // its spin as it leaves the hand, turns a second
    const top = acc ? clamp(0.3 * hz, 12, 2 * W1) : clamp(0.2 * hz, 12, 24);
    let k = 0, b = -1, om = Math.min(clamp(10 + sp / 4, W0, W1), top), th = 0;
    for (; k < max - 1; k++) {
      deal.X[k] = p.x; deal.Y[k] = p.y; deal.Z[k] = p.z; R[k] = th;
      // past the top the air takes hold: gravity and the curl let go, and
      // it slows to a stop
      if (b < 0 && v.y < 0) b = 0;
      const w = b < 0 ? 0 : outC(clamp(b / GRIP, 0, 1)), sv = v.length();
      if (w >= 1 && sv < STOP) break;
      a.set(0, -GRAV * (1 - w), 0).addScaledVector(v, -(K1 + K2 * sv + GRIPK * w)).add(c.crossVectors(UP, v).multiplyScalar(curl * (1 - w)));
      v.addScaledVector(a, DT); p.addScaledVector(v, DT);
      om -= KS * (K1 + K2 * sv + GRIPK * w) * om * DT; th += om * DT;
      if (b >= 0) b += DT;
    }
    deal.X[k] = p.x; deal.Y[k] = p.y; deal.Z[k] = p.z; R[k] = th;
    deal.n = k + 1; deal.land = k * DT;
    deal.C.copy(p);
    deal.reach = deal.C.distanceTo(deal.P0);
    // the little spin the air leaves it at the stop is taken off evenly
    // over the flight, so it comes to rest there; then whole turns, so it
    // ends square
    const L = deal.land;
    for (let j = 0; j <= k; j++) R[j] -= (om * (j * DT) ** 2) / (2 * L || 1);
    deal.turns = clamp(Math.round(R[k]), 4, 120);
    for (let j = 0; j <= k; j++) R[j] /= R[k] || 1;
    deal.spin = -deal.side * deal.turns * 2 * Math.PI;
    deal.lean = Math.min(1, sp / 3);
    // the pose: its face turned a little off where the camera ends, which
    // is round to the far side of the throw and a little below its middle
    deal.nz.copy(fh).negate().applyAxisAngle(UP, -deal.side * (SWING - TURN));
    tmpM.makeBasis(c.crossVectors(UP, deal.nz), UP, deal.nz);
    deal.Qb.setFromRotationMatrix(tmpM);
    deal.fov0 = camera.fov; deal.fov1 = camera.fov * 0.78;
    const tn = Math.tan((deal.fov1 * Math.PI) / 360);
    // wide side level on every screen; on a tall one it fills more of the width
    const [fw, fht] = camera.aspect < 1 ? [0.86, 0.8] : [0.8, 0.62];
    deal.dist = Math.max((CW * deal.s) / (fw * 2 * tn * camera.aspect), (CH * deal.s) / (fht * 2 * tn));
    deal.dir.copy(fh).negate().applyAxisAngle(UP, -deal.side * SWING).multiplyScalar(Math.cos(LOW)).addScaledVector(UP, -Math.sin(LOW));
    deal.end = deal.land + WAIT + ORBIT + HOLD;
    strewMotes();
    state.deal = { t0: state.t, speed: sp, reach: deal.reach, land: deal.land, turns: deal.turns, wait: WAIT, orbit: ORBIT, at: deal.C.toArray(), from: deal.P0.toArray() };
    document.documentElement.classList.add("dk-deal");
    sound.play("deal");
  }
  function dealEnd() {
    if (!deal.on) return;
    deal.on = false; state.deal = null;
    back.t = state.t; back.p.copy(camera.position); back.at.copy(deal.at); back.fov = camera.fov;
    hand.q.identity(); hand.w.set(0, 0);
    document.documentElement.classList.remove("dk-deal");
  }
  // where the card is, and how turned, at deal time t
  function cardAt(t, p, q) {
    if (t < deal.land) {
      flight(t, p);
      const u = clamp(t / deal.land, 0, 1);
      // it leans back into its flight, flatter the harder it was thrown,
      // spins, and over the second half rights itself into the pose
      const eR = inOut(clamp((u - 0.4) / 0.6, 0, 1));
      const tilt = 0.8 * deal.lean * outC(clamp(t / 0.2, 0, 1)) * (1 - eR);
      q.copy(deal.Q0).slerp(poseQ(tmpQ2), eR).multiply(tmpQ.setFromEuler(tmpE.set(tilt, 0, deal.spin * spun(t))));
      return;
    }
    // stopped: it locks into the pose with one shiver about its upright, and holds
    const tau = t - deal.land;
    p.copy(deal.C);
    poseQ(q).premultiply(tmpQ.setFromAxisAngle(UP, deal.side * 0.06 * Math.exp(-5 * tau) * Math.max(0, 1 - tau) * Math.sin(16 * tau)));
  }
  // where the camera is, at deal time t
  const dc = { a: V3(), b: V3(), k: V3(), p: V3(), d: V3(), h: V3(), o: V3(), q: new THREE.Quaternion() };
  // how long ago the card was d behind where it is at t, at most m: a
  // fast card is chased as near as a slow one
  function ago(t, d, m) {
    flight(t, dc.k); flight(t - 0.02, dc.p);
    return Math.min(m, (0.02 * d) / Math.max(1e-3, dc.k.distanceTo(dc.p)));
  }
  // with the card from the first frame, a beat late, as high over it as in
  // the hand; round behind it on its way and out to the side it was thrown
  // to, so it rises and falls with it
  function chase(t, o) {
    const lag = ago(t, LAGD, LAG);
    flight(t - lag, o);
    flight(t - lag + 0.1, dc.h).sub(o).setY(0);
    if (dc.h.lengthSq() < 1e-8) dc.h.copy(deal.fh);
    dc.h.normalize();
    const hl = Math.hypot(deal.OFF.x, deal.OFF.z), e = inOut(clamp(t / ROUND, 0, 1));
    dc.o.copy(dc.h).negate().addScaledVector(dc.d.crossVectors(dc.h, UP), deal.side * SIDE).setLength(hl);
    dc.o.lerp(dc.d.copy(deal.OFF).setY(0), 1 - e).setLength(hl);
    return o.add(dc.o).addScaledVector(UP, deal.OFF.y);
  }
  // how far round the card the camera has gone, 0 to 1, at deal time t:
  // easing in and out, a camera move rather than a UI one
  const roundAt = (t) => { const o = clamp((t - deal.land - WAIT) / ORBIT, 0, 1); return [(1 - Math.cos(Math.PI * o)) / 2, o]; };
  function dealCam(t) {
    const L = deal.land, t1 = L - Math.min(SW, 0.45 * L), tau = t - L;
    const e2 = inOut(clamp((t - t1) / (L + 0.05 - t1), 0, 1)), [e3, o] = roundAt(t);
    // it leaves the hand first, and the camera goes after it
    chase(t, dc.a);
    // low before it where it stops; then once round it, a little over it
    // on its far side
    dc.d.copy(deal.dir).applyAxisAngle(UP, deal.side * 2 * Math.PI * e3);
    dc.b.copy(deal.C).addScaledVector(dc.d, deal.dist).addScaledVector(UP, 0.3 * deal.dist * Math.sin(Math.PI * o) ** 2);
    // it swings out on the far side first, so it comes round to the card
    dc.k.copy(dc.a).add(dc.b).multiplyScalar(0.5).addScaledVector(deal.right, -deal.side * 0.45 * deal.dist);
    bez(camera.position, dc.a, dc.k, dc.b, e2);
    // eyes on the card from the first frame
    cardAt(t - ago(t, 0.15, 0.04) * (1 - e2), dc.p, dc.q);
    deal.at.copy(deal.A0).lerp(dc.p, outC(clamp(t / 0.18, 0, 1)));
    // the stop: a punch in, and one shake
    deal.kick = tau > 0 ? (1 - Math.exp(-tau / 0.025)) * Math.exp(-tau / 0.22) : 0;
    if (tau > 0 && tau < 0.8) {
      dc.k.set(Math.sin(tau * 75), 0.7 * Math.sin(tau * 94 + 1.3), 0).multiplyScalar(0.012 * deal.dist * Math.exp(-7 * tau)).applyQuaternion(camera.quaternion);
      camera.position.add(dc.k); deal.at.add(dc.k);
    }
    camera.lookAt(deal.at);
    const fov = mix(deal.fov0, deal.fov1, e2) * (1 - 0.06 * deal.kick);
    if (Math.abs(camera.fov - fov) > 0.01) { camera.fov = fov; camera.updateProjectionMatrix(); }
    // a light passes over it from the stop, right to left
    deal.lx = mix(1.25, -0.2, clamp((tau + 0.15) / 1.8, 0, 1));
    // seen from below, its face would mirror the room's bright ceiling and
    // go flat grey: the room dims as the reflection turns up, so its
    // colours show, as in the hand
    dc.h.set(0, 0, 1).applyQuaternion(dc.q);
    dc.o.subVectors(dc.p, camera.position).normalize();
    const up = clamp((dc.o.y - 2 * dc.o.dot(dc.h) * dc.h.y - 0.05) / 0.17, 0, 1);
    deal.env = 1 - (1 - DIM) * e2 * up * up * (3 - 2 * up);
    // and the key light goes up over it as the camera comes in: from beside
    // the camera, its glare would sit on the face, close up, as a white blot
    deal.hi = e2;
  }
  function dealAt(t) {
    cardAt(t, out.p, out.q);
    out.s = deal.s; out.sh = 1;
  }
  // the ring its stop sends out, in its plane, from behind it
  const ringGeo = new THREE.RingGeometry(0.97, 1, 96);
  const rings = [0, 1].map(() => {
    const m = new THREE.Mesh(ringGeo, new THREE.MeshBasicMaterial({ color: 0xffffff, transparent: true, opacity: 0, blending: THREE.AdditiveBlending, depthWrite: false, side: THREE.DoubleSide, fog: false }));
    m.layers.set(FRONT); m.visible = false; m.renderOrder = 2; m.frustumCulled = false;
    scene.add(m);
    return m;
  });
  // dust in the air the card flies through, there while it flies and the
  // camera goes round it: with nothing else out there, it is what shows
  // the camera moving
  const MOTES = 1600;
  const moteGeo = new THREE.BufferGeometry();
  moteGeo.setAttribute("position", new THREE.BufferAttribute(new Float32Array(MOTES * 3), 3));
  const moteDot = (() => {
    const cv = document.createElement("canvas");
    cv.width = cv.height = 32;
    const x = cv.getContext("2d"), g = x.createRadialGradient(16, 16, 0, 16, 16, 16);
    g.addColorStop(0, "rgba(255,255,255,1)"); g.addColorStop(0.35, "rgba(255,255,255,0.5)"); g.addColorStop(1, "rgba(255,255,255,0)");
    x.fillStyle = g; x.fillRect(0, 0, 32, 32);
    return new THREE.CanvasTexture(cv);
  })();
  const motes = new THREE.Points(moteGeo, new THREE.PointsMaterial({ color: 0xc8c8cc, map: moteDot, size: 0.03, transparent: true, opacity: 0, blending: THREE.AdditiveBlending, depthWrite: false }));
  // drawn with the deck, under the card, so none sits on its face
  motes.visible = false; motes.frustumCulled = false;
  scene.add(motes);
  // strewn about its way, from the hand, and a quarter of them round where it stops
  function strewMotes() {
    const a = moteGeo.attributes.position.array;
    for (let j = 0; j < MOTES; j++) {
      const u = Math.min(1, Math.random() * 1.3), k = Math.min(deal.n - 1, Math.floor(u * (deal.n - 1)));
      const r = 0.4 + 2 * Math.sqrt(Math.random()), th = Math.random() * 2 * Math.PI;
      a[j * 3] = deal.X[k] + r * Math.cos(th);
      a[j * 3 + 1] = deal.Y[k] + (Math.random() - 0.5) * 2.2;
      a[j * 3 + 2] = deal.Z[k] + r * Math.sin(th);
    }
    moteGeo.attributes.position.needsUpdate = true;
  }
  function airAt(t) {
    // the dust: in as it leaves, fainter once it stops, out as the shot holds
    const tau = t - deal.land;
    const mo = deal.on ? 0.8 * outC(clamp(t / 0.3, 0, 1)) * mix(1, 0.6, clamp(tau / 0.6, 0, 1)) * (1 - clamp((tau - WAIT - ORBIT) / 0.8, 0, 1)) : 0;
    motes.visible = mo > 0.003; motes.material.opacity = mo;
    for (let j = 0; j < 2; j++) {
      const m = rings[j], u = (tau - j * 0.09) / (1 - j * 0.2);
      m.visible = deal.on && u > 0 && u < 1;
      if (!m.visible) continue;
      const r = mix(0.62, j ? 1.3 : 1.9, outC(u)) * CW * deal.s;
      poseQ(m.quaternion);
      m.position.copy(deal.C).addScaledVector(tmpV.set(0, 0, -1).applyQuaternion(m.quaternion), 0.01 * deal.s);
      m.scale.set(r, r, 1);
      m.material.opacity = (j ? 0.14 : 0.26) * (1 - u) ** 2;
    }
  }

  // each layout names the width that has to show; a tall screen backs the
  // camera off to fit it
  const FIT = { book: [2.25, 1.05], wheel: [1.3, 1.05], spread: [2.2, 1.04], sky: [skyR * 2.5, skyR * 2 * 0.8] };
  function aim() {
    const m = state.mode, [p, at, fov, fog] = L[m].cam(state.narrow);
    cam.att.set(...at); cam.fovt = fov;
    const off = new THREE.Vector3(...p).sub(cam.att), d = off.length();
    const need = FIT[m][state.narrow ? 1 : 0] / 2 / 0.9 / (Math.tan((fov * Math.PI) / 360) * state.aspect);
    const k = Math.max(1, need / d);
    cam.pt.copy(cam.att).addScaledVector(off, k);
    cam.fogt = [fog[0] * k, fog[1] * k];
  }
  function setMode(m, quiet) {
    if (!L[m] || (m === state.mode && !quiet)) return;
    const prevMode = state.mode;
    state.mode = m;
    if (!quiet && m !== prevMode) {
      if (m === "spread" || m === "sky") sound.play("spread", m);
      else sound.play("fold", m);
    }
    const now = state.t, f = state.f;
    // the card in the hand, or on its way back from it, is over the deck
    // already; else the one being read is carried over
    if (lifted < 0 && !still && !quiet) { const i = clamp(Math.round(f), 0, N - 1); if (S[i] > 0.02) lifted = i; }
    carry = lifted === state.held ? -1 : lifted;
    leaving = 0;
    for (let i = 0; i < N; i++) {
      away[i] = !still && i !== lifted && S[i] > 0 ? 1 : 0;
      if (away[i]) { leaving++; V[i].set(0, 0, 0); }
    }
    open = still || quiet ? 1 : 0; openT = -1;
    const rank = L[m].rank || ((i) => Math.min(Math.abs(i - f), 30)), step = m === "sky" ? 0.012 : 0.006;
    for (let i = 0; i < N; i++) due[i] = quiet || still || i === lifted ? now : now + OUT + rank(i) * step;
    pin.fill(0); tok.fill(0); stall.fill(0); gone.fill(0);
    aim();
    ui.mode(m);
    state.motion = Infinity; // until the next frame measures it
  }

  // ---- input ----
  // which card is under the pointer: the ray against each card's plane
  const ray = new THREE.Raycaster(), ptr = new THREE.Vector2(9, 9), light = new THREE.Vector2(0.3, 0.5);
  const lo = new THREE.Vector3(), ld = new THREE.Vector3(), iq = new THREE.Quaternion();
  function pick(e) {
    const r = canvas.getBoundingClientRect();
    ptr.set(((e.clientX - r.left) / r.width) * 2 - 1, -((e.clientY - r.top) / r.height) * 2 + 1);
    ray.setFromCamera(ptr, camera);
    let best = -1, bt = Infinity;
    for (let i = 0; i < N; i++) {
      if (S[i] < 0.05 || (state.held >= 0 && i !== state.held && SH[i] < 0.3)) continue;
      const t = cross(i);
      if (t > 0 && t < bt) { best = i; bt = t; }
    }
    return best;
  }
  // how far along the ray card i lies, 0 if it misses it; and where on the
  // card, -1 to 1 across and down
  const spot = new THREE.Vector2();
  function cross(i) {
    iq.copy(Q[i]).invert();
    lo.copy(ray.ray.origin).sub(P[i]).applyQuaternion(iq).divideScalar(S[i]);
    ld.copy(ray.ray.direction).applyQuaternion(iq).divideScalar(S[i]);
    if (Math.abs(ld.z) < 1e-6) return 0;
    const t = -lo.z / ld.z;
    spot.set((lo.x + t * ld.x) / (CW / 2), -(lo.y + t * ld.y) / (CH / 2));
    return t > 0 && Math.abs(spot.x) <= 1 && Math.abs(spot.y) <= 1 ? t : 0;
  }
  // where on card i the pointer was last
  function onCard(i) {
    ray.setFromCamera(ptr.set(light.x * 2 - 1, 1 - light.y * 2), camera);
    return S[i] > 0.05 && cross(i) ? spot : null;
  }
  let drag = null, mouse = false;
  const perOf = () => (state.mode === "wheel" ? -0.016 : state.mode === "sky" ? -0.02 * (N / 300) ** 0.5 : -0.011);
  canvas.addEventListener("pointerdown", (e) => {
    if (e.button) return;
    canvas.setPointerCapture(e.pointerId);
    // a touch while it is dealt brings it back, and is nothing else
    const quiet = deal.on;
    dealEnd();
    drag = { x: e.clientX, y: e.clientY, x0: e.clientX, y0: e.clientY, t: performance.now(), moved: false, vx: 0, vy: 0, quiet, hist: [[e.clientX, e.clientY, e.timeStamp]] };
    canvas.classList.add("dk-drag");
  });
  canvas.addEventListener("pointermove", (e) => {
    const r = canvas.getBoundingClientRect();
    light.set((e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height);
    mouse = e.pointerType === "mouse";
    if (!drag) {
      if (e.pointerType === "mouse") { const i = state.held < 0 ? pick(e) : -1; state.hover = i; canvas.style.cursor = i >= 0 ? "pointer" : ""; }
      return;
    }
    // where the finger has been, the last moment of it: every point the
    // browser saw, for its speed as it lets go
    for (const c of (e.getCoalescedEvents && e.getCoalescedEvents().length ? e.getCoalescedEvents() : [e])) drag.hist.push([c.clientX, c.clientY, c.timeStamp]);
    while (drag.hist.length > 2 && drag.hist[1][2] < e.timeStamp - 150) drag.hist.shift();
    if (drag.dealt) return;
    const now = performance.now(), dt = Math.max(1, now - drag.t), dx = e.clientX - drag.x, dy = e.clientY - drag.y;
    drag.vx = mix(drag.vx, dx / dt, 0.4); drag.vy = mix(drag.vy, dy / dt, 0.4);
    drag.x = e.clientX; drag.y = e.clientY; drag.t = now;
    if (Math.hypot(e.clientX - drag.x0, e.clientY - drag.y0) > 6) drag.moved = true;
    if (!drag.moved) return;
    if (state.held >= 0) {
      // a throw deals it at once, before the finger lifts: a trackpad's
      // click lets go after the finger has stopped, and a swipe from a
      // phone's bottom edge never lifts here at all
      const f = speedOf(drag.hist);
      if (!still && f.up > 0.9 && f.dy > 40 && f.up > Math.abs(f.vx) * 0.47) { drag.dealt = true; dealOut(f.vx, f.vy); return; }
      // turn the card in the hand, as a ball under the finger
      const k = 0.0105;
      hand.q.premultiply(tmpQ.setFromEuler(tmpE.set(dy * k, dx * k, 0)));
      hand.w.set(drag.vx, drag.vy);
    } else {
      const along = state.mode === "wheel" ? -dy : dx;
      state.ft = clamp(state.ft + along * perOf() * (state.mode === "book" ? 0.55 : 1), 0, N - 1);
    }
  });
  // the finger's speed as it let go: over its last 80ms of moving, as long
  // as it was still moving when it lifted (a move within 50ms of the
  // lift; the lift's own point often comes a frame or two after the last
  // move, from the same place, and isn't a stop)
  function flick(d, e) {
    const h = d.hist.slice(), lift = [e.clientX, e.clientY, e.timeStamp], last = h[h.length - 1];
    if (lift[0] !== last[0] || lift[1] !== last[1]) h.push(lift);
    const end = h[h.length - 1];
    if (h.length < 2 || lift[2] - end[2] > 50 || (end === lift && lift[2] - last[2] > 50)) return { vx: 0, vy: 0, up: 0, dy: 0 };
    return speedOf(h);
  }
  // the speed over the last 80ms of points h, px/ms, and how far up
  function speedOf(h) {
    const end = h[h.length - 1];
    if (h.length < 2) return { vx: 0, vy: 0, up: 0, dy: 0 };
    let k = h.length - 1;
    while (k > 0 && h[k - 1][2] >= end[2] - 80) k--;
    if (k === h.length - 1) k--;
    const a = h[k], dt = Math.max(16, end[2] - a[2]), vx = (end[0] - a[0]) / dt, vy = (end[1] - a[1]) / dt;
    return { vx, vy, up: -vy, dy: a[1] - end[1] };
  }
  function up(e) {
    if (!drag) return;
    canvas.classList.remove("dk-drag");
    const d = drag;
    drag = null;
    if (d.dealt) return;
    if (!d.moved) {
      if (d.quiet) return;
      const i = pick(e);
      if (state.held >= 0) { if (i === state.held) flip(); else drop(); }
      else if (i >= 0) {
        // a click on a card in the line first brings it up; on the one up, takes it
        const near = Math.abs(i - state.f) < 0.5 || state.mode === "sky";
        if (near || (state.mode === "book" && Math.abs(i - (state.f - 1)) < 0.5)) take(i);
        else state.ft = i;
      }
      return;
    }
    if (state.held >= 0) {
      // a flick up deals it, however long the finger was down before: its
      // speed over the last 80ms as it lets go, up the screen give or take
      // 65°. A finger that stopped before it lifted has no speed left and
      // only turns it; anything else spins it on
      const f = flick(d, e);
      if (!still && e.type === "pointerup" && f.up > 0.45 && Math.hypot(f.vx, f.vy) > 0.55 && f.up > Math.abs(f.vx) * 0.47 && f.dy > 20) dealOut(f.vx, f.vy);
      else hand.w.set(d.vx, d.vy);
      return;
    }
    // a flick carries on
    const along = state.mode === "wheel" ? -d.vy : d.vx;
    state.ft = clamp(state.ft + along * perOf() * 260 * (state.mode === "book" ? 0.4 : 1), 0, N - 1);
    settle();
  }
  canvas.addEventListener("pointerup", up);
  canvas.addEventListener("pointercancel", up);
  canvas.addEventListener("pointerleave", () => { state.hover = -1; mouse = false; });
  let wheelEnd = 0;
  canvas.addEventListener("wheel", (e) => {
    e.preventDefault();
    if (state.held >= 0) { if (!deal.on) hand.q.premultiply(tmpQ.setFromEuler(tmpE.set(0, (e.deltaX + e.deltaY) * 0.004, 0))); return; }
    const d = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : e.deltaY;
    state.ft = clamp(state.ft + d * (state.mode === "book" ? 0.006 : state.mode === "sky" ? 0.03 : 0.01), 0, N - 1);
    clearTimeout(wheelEnd);
    wheelEnd = setTimeout(settle, 140);
  }, { passive: false });
  function settle() { if (state.mode !== "sky") state.ft = Math.round(state.ft); }
  addEventListener("keydown", (e) => {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.target.closest && e.target.closest("input, button, a")) { if (e.key !== "Escape") return; }
    if (e.key === "Escape" && state.held >= 0) return drop();
    if (state.held >= 0) {
      if (deal.on) { if (e.key === " " || e.key === "Enter") { e.preventDefault(); dealEnd(); } return; }
      if (e.key === " " || e.key === "f") { e.preventDefault(); flip(); }
      // up deals it, as a flick up of middling speed would
      else if (e.key === "ArrowUp" && !still) { e.preventDefault(); dealOut(0, -2.2); }
      return;
    }
    if (e.key === "ArrowRight" || e.key === "ArrowDown") { e.preventDefault(); state.ft = clamp(Math.round(state.ft) + 1, 0, N - 1); }
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") { e.preventDefault(); state.ft = clamp(Math.round(state.ft) - 1, 0, N - 1); }
    else if (e.key === "Enter") take(clamp(Math.round(state.f), 0, N - 1));
    else if (e.key >= "1" && e.key <= "4") setMode(["book", "wheel", "spread", "sky"][e.key - 1]);
  });

  function flip() {
    if (state.held < 0) return;
    hand.ft = hand.ft ? 0 : 1;
    sound.play("flip");
  }
  function take(i) {
    state.held = lifted = i; carry = -1;
    hand.q.identity(); hand.flip = 0; hand.ft = 0; hand.w.set(0, 0);
    // a small turn as it comes up, so it arrives alive
    if (!still) hand.w.set(0.9, 0.12);
    due[i] = state.t; pin[i] = 0; tok[i] = 0;
    ui.held(cards[i]);
    sound.play("take");
  }
  function drop() {
    dealEnd();
    const i = state.held;
    state.held = -1;
    if (i >= 0) { due[i] = state.t; pin[i] = 0; tok[i] = 0; sound.play("drop"); }
    ui.held(null);
  }
  function find(i) { if (state.held >= 0) drop(); state.ft = i; }

  // ---- the atlas, a row at a time: the row nearest the reader first ----
  function nextRow() {
    const r0 = Math.floor((2 * clamp(Math.round(state.f), 0, N - 1)) / cols);
    for (let k = 0; k < rows; k++) {
      for (const r of k ? [r0 + k, r0 - k] : [r0]) if (r >= 0 && r < rows && !done[r]) return r;
    }
    return -1;
  }
  const arts = new Map();
  function fillSome(budget) {
    const end = performance.now() + budget;
    while (performance.now() < end) {
      if (fill.row < 0) {
        fill.row = nextRow();
        if (fill.row < 0) return true; // all of it is drawn
        fill.k = 0;
        sx.setTransform(1, 0, 0, 1, 0, 0);
        sx.clearRect(0, 0, AT, cellH);
      }
      const cell = fill.row * cols + fill.k, i = cell >> 1;
      if (i < N) {
        let a = arts.get(i);
        if (!a) { a = artOf(cards[i]); arts.set(i, a); }
        sx.setTransform(cellW / a.W, 0, 0, cellH / a.H, fill.k * cellW, 0);
        if (cell & 1) { a.back(sx, true); arts.delete(i); } else a.front(sx, true);
      }
      if (++fill.k >= cols || cell + 1 >= 2 * N) {
        stageTex.image = stage;
        renderer.copyTextureToTexture(stageTex, atlas, null, at0.set(0, fill.row * cellH));
        done[fill.row] = 1;
        fill.row = -1;
      }
    }
  }

  // ---- frame ----
  function resize() {
    const w = canvas.clientWidth, h = canvas.clientHeight;
    if (!w || !h) return;
    renderer.setSize(w, h, false);
    camera.aspect = w / h;
    state.aspect = w / h;
    const n = w < 620;
    if (n !== state.narrow) { state.narrow = n; setMode(state.mode, true); } else aim();
    camera.updateProjectionMatrix();
  }
  new ResizeObserver(resize).observe(canvas);

  // the screen's frames a second, for the deal's fastest spin
  // the dealt card spinning fast is drawn as a camera sees it: smeared
  // over the turn it makes in the frame, the frame's turns drawn into a
  // target of their own, each at 1/k, and that laid over the deck. Drawn
  // sharp each frame, a card a third of a turn on from the last looks to
  // stand still or turn back (it is the same turned half round); smeared,
  // it is a blur round its middle, the faster the wider, and can spin as
  // fast as it is thrown. Turns only: the camera is with it, so its way
  // is no smear on the screen
  const BLUR = 2, SMEAR = 0.05, SUBS = 12;
  const half = renderer.extensions.has("EXT_color_buffer_float") || renderer.extensions.has("EXT_color_buffer_half_float");
  const acc = half ? new THREE.WebGLRenderTarget(1, 1, { type: THREE.HalfFloatType, samples: 4 }) : null;
  const laid = new THREE.Mesh(new THREE.PlaneGeometry(2, 2), new THREE.ShaderMaterial({
    uniforms: { tAcc: { value: acc && acc.texture } },
    vertexShader: "varying vec2 vUv;\nvoid main() { vUv = uv; gl_Position = vec4(position.xy, 0., 1.); }",
    // the sum is of linear light, as the frame's own turns are: toned and
    // put in the screen's colours here, as the deck is when drawn
    fragmentShader: "uniform sampler2D tAcc;\nvarying vec2 vUv;\nvoid main() {\nvec4 a = texture2D(tAcc, vUv);\nif (a.a < 1e-3) discard;\ngl_FragColor = vec4(a.rgb / a.a, min(a.a, 1.));\n#include <tonemapping_fragment>\n#include <colorspace_fragment>\n}",
    transparent: true, depthTest: false, depthWrite: false,
  }));
  laid.frustumCulled = false;
  laid.layers.enableAll();
  const over = new THREE.Scene();
  over.add(laid);
  const sm = { q: new THREE.Quaternion(), p: V3(), v: new THREE.Vector2(), keep: [], cc: new THREE.Color() };
  function smear(dt) {
    const i = lifted;
    state.smear = 0;
    if (!acc || !deal.on || i !== state.held || dt <= 0) return false;
    const t = state.t - deal.t0;
    if (t >= deal.land) return false;
    cardAt(Math.max(0, t - dt), sm.p, sm.q);
    const turn = sm.q.angleTo(Q[i]);
    if (turn < SMEAR) return false;
    const k = clamp(Math.ceil(turn / 0.14), 2, SUBS);
    const m = pool.find((x) => x.visible && x.userData.i === i) || one;
    // what else is in the pass (the dust) as it is
    m.layers.set(BLUR);
    renderer.render(scene, camera);
    renderer.getDrawingBufferSize(sm.v);
    if (acc.width !== sm.v.x || acc.height !== sm.v.y) acc.setSize(sm.v.x, sm.v.y);
    const cc = renderer.getClearColor(sm.cc), ca = renderer.getClearAlpha();
    renderer.setRenderTarget(acc);
    renderer.setClearColor(0x000000, 0);
    renderer.clear();
    sm.keep = m.material.map((x) => [x.blending, x.blendSrc, x.blendDst, x.blendAlpha]);
    for (const x of m.material) { x.blending = THREE.CustomBlending; x.blendSrc = THREE.ConstantAlphaFactor; x.blendDst = THREE.OneFactor; x.blendAlpha = 1 / k; }
    camera.layers.set(BLUR);
    for (let j = 0; j < k; j++) {
      cardAt(Math.max(0, t - (dt * j) / k), sm.p, sm.q);
      tmpM.compose(P[i], sm.q, tmpV.set(S[i], S[i], S[i] * TH[i]));
      if (m === one) { one.setMatrixAt(0, tmpM); one.instanceMatrix.needsUpdate = true; }
      else { m.matrix.copy(tmpM); m.matrixWorldNeedsUpdate = true; }
      renderer.clearDepth();
      renderer.render(scene, camera);
    }
    m.material.forEach((x, n) => { [x.blending, x.blendSrc, x.blendDst, x.blendAlpha] = sm.keep[n]; });
    tmpM.compose(P[i], Q[i], tmpV.set(S[i], S[i], S[i] * TH[i]));
    if (m === one) { one.setMatrixAt(0, tmpM); one.instanceMatrix.needsUpdate = true; }
    else { m.matrix.copy(tmpM); m.matrixWorldNeedsUpdate = true; }
    m.layers.set(FRONT);
    renderer.setRenderTarget(null);
    renderer.setClearColor(cc, ca);
    renderer.render(over, camera);
    camera.layers.set(FRONT);
    state.smear = k;
    return true;
  }
  let last = performance.now(), shown = -2, frames = 0, hz = 60, suppressPageSound = false;
  const scoreOf = new Float32Array(N), want = [], best = [];
  // how wide card i shows in its place, in the screen's pixels: its
  // longest edge, a side seen on end measured by its height. Its place,
  // not where it is: on its way it can pass close to the eye, and the
  // last few millimetres into its place take a slow machine many seconds
  const cn = [0, 1, 2, 3].map(() => new THREE.Vector3());
  function onScreen(i, dpr) {
    const hw = (canvas.clientWidth * dpr) / 2, hh = (canvas.clientHeight * dpr) / 2;
    for (let k = 0; k < 4; k++) {
      const v = cn[k].set(((k & 1) - 0.5) * CW * TS[i], ((k >> 1) - 0.5) * CH * TS[i], 0).applyQuaternion(TQ[i]).add(TP[i]).project(camera);
      if (v.z > 1) return 0; // behind the eye
      v.set(v.x * hw, v.y * hh, 0);
    }
    const e = (a, b) => cn[a].distanceTo(cn[b]);
    return Math.max(e(0, 1), e(2, 3), (Math.max(e(0, 2), e(1, 3)) * CW) / CH);
  }
  // the width a card is drawn at for a size on the screen: a few steps,
  // so one growing on the screen is drawn again only now and then
  const SIZES = [512, 768, 1024, 1536, 2048];
  const sizeFor = (px) => SIZES.find((s) => s >= px) || 2048;
  // the card in the hand is drawn by the screen's width, wider once dealt
  const inHand = (dealt, dpr) => Math.min(dealt ? 2048 : 1600, Math.max(640, Math.round((canvas.clientWidth * dpr * (dealt ? 0.85 : 0.6)) / 128) * 128));
  // An edition's bird and wing take up to half a second to make at a size
  // not drawn yet (card.js's prepare), so they are made a few milliseconds a
  // frame, the card shown smaller until then, and those likely to be wanted
  // next are made while the deck is at rest: each edition at 512 and at the
  // size cards are read at, then this card's for the hand and for the deal
  const madeAt = new Set();
  function prepared(i, w, until) {
    const ed = MC.editionOf(cards[i]), k = ed + w;
    if (!MC.prepare(ed, w / 1000, until)) return false;
    madeAt.add(k);
    return true;
  }
  const firstOf = EDS.map((ed) => cards.findIndex((c) => MC.editionOf(c) === ed)).filter((i) => i >= 0);
  function ahead(at, dpr, until) {
    const read = state.mode === "sky" ? 512 : sizeFor(onScreen(at, dpr)), i = state.held >= 0 ? state.held : at;
    for (const [j, w] of [...firstOf.map((j) => [j, 512]), ...firstOf.map((j) => [j, read]), [i, inHand(false, dpr)], ...(state.held >= 0 ? [[i, inHand(true, dpr)]] : [])]) {
      if (!madeAt.has(MC.editionOf(cards[j]) + w) && !prepared(j, w, until)) return;
    }
  }
  function frame(now) {
    const took = now - last, dt = Math.min(0.05, took / 1000);
    last = now;
    if (dt > 1 / 250 && dt < 1 / 20) hz = mix(hz, 1 / dt, 0.05);
    state.t += dt;
    frames++;

    // the deck's place: a critically damped follow of where it was sent
    // in steps of at most half its time constant: one step of a stiff
    // spring over a long frame overshoots more each frame (reduced motion's
    // k of 400 at 20 fps sent the deck to card 3087 and back)
    const k = still ? 400 : 70, w = Math.sqrt(k), n = Math.ceil(dt * w * 2), h = dt / n;
    for (let s = 0; s < n; s++) {
      state.fv += ((state.ft - state.f) * k - state.fv * 2 * w) * h;
      state.f += state.fv * h;
    }
    if (Math.abs(state.ft - state.f) < 1e-4 && Math.abs(state.fv) < 1e-3) { state.f = state.ft; state.fv = 0; }

    const ck = 1 - Math.exp(-dt * (still ? 30 : 5.5));
    // the new view opens out once the old one is out of sight
    if (open < 1) {
      if (openT < 0 && !leaving) openT = state.t;
      if (openT >= 0) { const o = clamp((state.t - openT) / 0.5, 0, 1); open = 1 - (1 - o) ** 4; }
    }
    cam.p.lerp(cam.pt, ck); cam.at.lerp(cam.att, ck); cam.fov = mix(cam.fov, cam.fovt, ck);
    scene.fog.near = mix(scene.fog.near, cam.fogt[0], ck); scene.fog.far = mix(scene.fog.far, cam.fogt[1], ck);
    // a slight drift with the pointer, so the room has depth
    camera.position.copy(cam.p);
    if (!still && state.held < 0) { camera.position.x += (light.x - 0.5) * 0.12; camera.position.y += (light.y - 0.5) * -0.06; }
    let fov = cam.fov, lx = light.x, ly = light.y, env = 1, hi = 0;
    if (deal.on) { const t = state.t - deal.t0; dealCam(t); fov = camera.fov; lx = deal.lx; ly = 0.32; env = deal.env; hi = deal.hi; airAt(t); }
    else if (back.t >= 0) {
      // back from a deal: the camera returns to the deck's
      const k = outC(clamp((state.t - back.t) / 0.7, 0, 1));
      airAt(0);
      camera.position.lerpVectors(back.p, camera.position, k);
      camera.lookAt(tmpV.lerpVectors(back.at, cam.at, k));
      fov = mix(back.fov, cam.fov, k);
      env = mix(deal.env, 1, k);
      hi = deal.hi * (1 - k);
      if (k >= 1) back.t = -1;
    } else camera.lookAt(cam.at);
    if (Math.abs(camera.fov - fov) > 0.01) { camera.fov = fov; camera.updateProjectionMatrix(); }
    scene.environmentIntensity = ROOM * env;
    key.intensity = 1.6 * (1 + 0.4 * hi) * (1 + (deal.on ? 0.5 * deal.kick : 0));
    key.position.copy(camera.position).add(tmpV.set((lx - 0.5) * 3.2, (0.5 - ly) * 2.2 + 0.6 + 1.6 * hi, -0.4 - 0.8 * hi).applyQuaternion(camera.quaternion));

    // the held card turns on, slowing, and settles face on once stopped
    if (state.held >= 0 && !drag && !deal.on) {
      if (hand.w.lengthSq() > 1e-6) {
        hand.q.premultiply(tmpQ.setFromEuler(tmpE.set(hand.w.y * dt * 1.8, hand.w.x * dt * 1.8, 0)));
        hand.w.multiplyScalar(Math.exp(-dt * 3));
        if (hand.w.lengthSq() < 0.004) hand.w.set(0, 0);
      } else hand.q.slerp(tmpQ.identity(), 1 - Math.exp(-dt * 3.5));
    }
    // the side under the mouse leans away from it, as on the card's own page
    tmpV2.set(0, 0, 0);
    if (state.held >= 0 && mouse && !drag && !still && !deal.on) {
      const vh = 2 * HELD() * Math.tan((camera.fov * Math.PI) / 360), s = S[state.held];
      const x = ((light.x * 2 - 1) * vh * camera.aspect) / (CW * s), y = ((light.y * 2 - 1) * vh + 2 * RISE()) / (CH * s);
      if (s > 0.05) tmpV2.set(clamp(x, -1, 1) * TILT[0], clamp(y, -1, 1) * TILT[1], 0);
    }
    hand.lean.lerp(tmpV2, 1 - Math.exp(-dt * 10));
    hand.flip = mix(hand.flip, hand.ft, 1 - Math.exp(-dt * (still ? 40 : 9)));

    const lay = L[state.mode];
    // how far the furthest card, or the camera, still has to go
    let mv = Math.max(Math.abs(state.ft - state.f), cam.p.distanceTo(cam.pt), cam.at.distanceTo(cam.att)), hm = 0;
    const sk = still ? 900 : 140, sd = 2 * Math.sqrt(sk), hk = 1 - Math.exp(-dt * 14);
    let left = 0;
    for (let i = 0; i < N; i++) {
      if (away[i]) {
        // out of sight where it lies: smaller about its middle, it is
        // inside what it was, and cuts no other
        S[i] -= dt / OUT;
        if (S[i] > 0) left++; else { S[i] = 0; away[i] = 0; pin[i] = 0; }
        mv = 1;
        continue;
      }
      H[i] = mix(H[i], i === state.hover && state.held < 0 ? 1 : 0, hk);
      out.th = 1;
      if (i === state.held) { if (deal.on) dealAt(state.t - deal.t0); else heldAt(); }
      else {
        lay.at(i);
        // the deck steps back from the card in the hand, further from a dealt one
        if (state.held >= 0) out.sh *= deal.on ? 0.1 : 0.28;
        if (H[i] > 1e-3) {
          // under the pointer it slides out a little in its own plane, so it
          // never cuts into the cards beside it: up off the drum, else toward you
          if (state.mode === "wheel") tmpV.set(0, 1, 0).applyQuaternion(out.q);
          else {
            const n = tmpV2.set(0, 0, 1).applyQuaternion(out.q);
            tmpV.copy(camera.position).sub(out.p);
            tmpV.addScaledVector(n, -tmpV.dot(n));
          }
          if (tmpV.lengthSq() > 1e-8) out.p.addScaledVector(tmpV.normalize(), 0.035 * H[i]);
          out.sh *= 1 + 0.12 * H[i];
        }
      }
      if (i === state.held && deal.on) {
        // dealt: it goes where the shot puts it
        if (dt > 0) V[i].copy(out.p).sub(P[i]).divideScalar(dt);
        P[i].copy(out.p); Q[i].copy(out.q); S[i] = out.s;
      } else if (still) {
        // reduced motion: each card is where it goes, at once
        P[i].copy(out.p); V[i].set(0, 0, 0); Q[i].copy(out.q); S[i] = out.s;
      } else if (pin[i]) {
        // in its place: the layout carries it, and no two places cross
        P[i].copy(out.p); Q[i].copy(out.q);
        S[i] = mix(S[i], out.s, 1 - Math.exp(-dt * 12));
      } else if (out.s < 0.01 && i !== state.held) {
        // going out of sight: shrink cleanly all the way to zero in place
        // (instead of stopping at 0.03 > collide's 0.02 threshold, which left
        // thousands of vanishing sky cards flying through collide() at S≈0.028).
        V[i].set(0, 0, 0);
        if (S[i] > 0.005) {
          S[i] = mix(S[i], 0, 1 - Math.exp(-dt * 18));
        } else {
          S[i] = 0;
          P[i].copy(out.p); Q[i].copy(out.q);
          pin[i] = 1; gone[i] = 0; stall[i] = 0;
        }
      } else if (S[i] <= 0.02 && i !== state.held) {
        // out of sight: nothing of it is on the way, so once its turn has
        // come and the old view is gone it is in its place, and grows there
        if (state.t >= due[i] && !leaving) {
          P[i].copy(out.p); Q[i].copy(out.q); V[i].set(0, 0, 0); S[i] = 0;
          pin[i] = 1; gone[i] = 0; stall[i] = 0;
        }
      } else if (state.t >= due[i] || i === state.held) {
        // on its way: it makes for a point out from its place along the way
        // in, and once lined up and turned to it, slides in
        if (tok[i] && i !== state.held) {
          P[i].add(tmpV.copy(out.p).sub(TP[i]));
          Q[i].premultiply(tmpQ.copy(TQ[i]).invert().premultiply(out.q));
        }
        // (one carried from view to view lies over the rest: straight there)
        let A = 0;
        if (i !== state.held && i !== carry) {
          wayOf(state.mode, out.q, tmpV2);
          tmpV.copy(P[i]).sub(out.p);
          const lat = tmpV.addScaledVector(tmpV2, -tmpV.dot(tmpV2)).length();
          // on a drum the cards beside its place are a few mm off at the
          // hub: it goes in only once lined up to that, or it could come in
          // on the wrong side of one
          const wh = state.mode === "wheel";
          A = wayLen(state.mode, out.s) * clamp(Math.max(wh ? (lat - 0.002) / 0.006 : lat / 0.06, Q[i].angleTo(out.q) / (wh ? 0.03 : 0.12)), 0, 1);
        }
        tmpV.copy(out.p).addScaledVector(tmpV2, A).sub(P[i]);
        // damped by exp, not (1 - sd·dt): that is 0 from 42ms a frame on,
        // and a slow device's cards would stop dead on their way
        V[i].addScaledVector(tmpV, sk * dt).multiplyScalar(Math.exp(-sd * dt));
        P[i].addScaledVector(V[i], dt);
        Q[i].slerp(out.q, 1 - Math.exp(-dt * 11));
        // held up on its way (one in its place lies over where it goes, or
        // two wait on each other): it goes out of sight where it is, and
        // comes back at its place. Smaller about its middle, it is inside
        // what it was, and no two places cross, so neither way cuts a card
        S[i] = gone[i] ? mix(S[i], 0, 1 - Math.exp(-dt * 20)) : mix(S[i], out.s, 1 - Math.exp(-dt * 10));
        // there: from now on it moves with its layout
        if (i !== state.held && P[i].distanceToSquared(out.p) < 4e-6 && V[i].lengthSq() < 1e-4 && Q[i].angleTo(out.q) < 0.01) {
          pin[i] = 1; gone[i] = 0; stall[i] = 0; P[i].copy(out.p); Q[i].copy(out.q); V[i].set(0, 0, 0);
        }
      }
      TP[i].copy(out.p); TQ[i].copy(out.q); TS[i] = out.s; tok[i] = i === state.held ? 0 : 1;
      SH[i] = mix(SH[i], out.sh, 1 - Math.exp(-dt * 8));
      TH[i] = still || pin[i] ? out.th : mix(TH[i], out.th, 1 - Math.exp(-dt * 10));
      if (S[i] > 0.05 || out.s > 0.05) mv = Math.max(mv, state.t < due[i] ? 1 : Math.max(P[i].distanceTo(out.p), Math.abs(S[i] - out.s)) / Math.max(out.s, 0.1));
      // the card in the hand's own way still to go, its turn too
      if (i === state.held) hm = Math.max(P[i].distanceTo(out.p), Q[i].angleTo(out.q));
    }
    leaving = left;
    mv = Math.max(mv, 1 - open);
    // the card put back goes back into the deck's own pass as soon as it
    // cuts into no card: from there it goes in among the others, hidden by
    // those before it and pushed off any it would cut, as any card on its
    // way is. Held over the deck to the end, it showed over the cards it
    // went in behind, then dropped behind them all at once
    // (one carried from view to view stays over it until it lies in its
    // place, on top there: the rest comes up under it meanwhile. Where it
    // won't lie on top, those before it would come up hidden behind it and
    // burst through its face as it's let go (chen, C001). So in the binder,
    // whose earlier cards have fallen forward, it goes back among them once
    // the old view is out of sight, before any of them comes up; and paged
    // away from on its way, as soon as it's clear of every card)
    const down = () => lifted !== carry ? clear(lifted) : state.mode === "wheel" ? !leaving : pin[lifted] || (!leaving && lifted !== Math.round(state.f) && clear(lifted));
    if (lifted >= 0 && lifted !== state.held && down()) lifted = -1;
    if (carry >= 0 && (pin[carry] || carry === state.held)) carry = -1;
    if (!still) collide();
    // how long each one on its way has come no nearer its place, pushes
    // and all (a push back and forth between two others is no nearer)
    for (let i = 0; i < N; i++) {
      if (still || pin[i] || gone[i] || i === state.held || state.t < due[i] || S[i] <= 0.03) { stall[i] = 0; GD[i] = Infinity; continue; }
      const d = P[i].distanceTo(TP[i]);
      if (d < GD[i] - 0.002) { GD[i] = d; stall[i] = 0; } else stall[i] += dt;
      if (stall[i] > 0.8) gone[i] = 1;
    }
    for (let i = 0; i < N; i++) {
      tmpM.compose(P[i], Q[i], tmpV.set(S[i], S[i], S[i] * TH[i]));
      if (i === lifted) {
        one.setMatrixAt(0, tmpM);
        geo1.attributes.aCell.setXYZW(0, aCell.getX(i), aCell.getY(i), aCell.getZ(i), aCell.getW(i));
        geo1.attributes.aShade.setX(0, SH[i]);
        geo1.attributes.aEd.setX(0, aEd.getX(i));
        for (const a of [one.instanceMatrix, geo1.attributes.aCell, geo1.attributes.aShade, geo1.attributes.aEd]) a.needsUpdate = true;
        tmpM.makeScale(0, 0, 0);
      }
      // state.solo draws the card in the hand alone (deck.browser.mjs holds
      // it against the whole scene)
      if (state.solo && i !== state.held) tmpM.makeScale(0, 0, 0);
      mesh.setMatrixAt(i, tmpM);
      aShade.setX(i, SH[i]);
      // how large on the screen: nearer and bigger first
      scoreOf[i] = S[i] / Math.max(0.05, P[i].distanceTo(camera.position));
    }

    // the few largest are shown from their full-size drawings, the card
    // being read always among them: 卡夹's stands at the back, behind the
    // ones fallen forward, which are nearer the eye and took every place,
    // so it was drawn from its atlas cell, a few dozen pixels wide
    want.length = 0; best.length = 0;
    if (lifted >= 0) want.push(lifted);
    // Not while a card is in the hand: it covers them, and drawing one
    // that wide takes a frame from its flight
    const at = state.mode === "sky" || lifted >= 0 ? -1 : clamp(Math.round(state.f), 0, N - 1);
    // 翻阅's left page, the one before turned over, is read too
    const at1 = state.mode === "book" && at > 0 ? at - 1 : -1;
    for (const i of [at, at1]) if (i >= 0 && i !== lifted && S[i] >= 0.2) want.push(i);
    for (let i = 0; i < N; i++) {
      if (i === lifted || i === at || i === at1 || S[i] < 0.2 || SH[i] < 0.5) continue;
      if (best.length < POOL || scoreOf[i] > scoreOf[best[best.length - 1]]) {
        best.push(i); best.sort((a, b) => scoreOf[b] - scoreOf[a]); if (best.length > POOL) best.pop();
      }
    }
    for (const i of best) if (want.length < POOL) want.push(i);
    for (const m of pool) if (!want.includes(m.userData.i)) { m.visible = false; m.userData.i = -1; }
    // one full-size drawing a frame at most, the held card's sharper
    // what is made ahead takes a share of the frame, not so many
    // milliseconds: at a slow machine's five frames a second, four in each
    // had a card wait half a minute for its full size
    const dpr = renderer.getPixelRatio(), until = performance.now() + (frames < 4 ? 60 : clamp(took * (mv < 0.01 ? 0.5 : 0.25), 3, 60));
    // cards going by too fast to read are drawn at 512
    const quick = Math.abs(state.fv) > 8;
    let drew = false;
    one.visible = lifted >= 0;
    for (const i of want) {
      // the card in the hand by the screen's width; the card read at least
      // as wide as it shows in its place (512 stretched over 1166 pixels
      // was a blur); the rest, mostly under other cards, at 512
      const need = i === state.held ? inHand(deal.on, dpr)
        : (i === at || i === at1) && !quick ? sizeFor(onScreen(i, dpr)) : 512;
      const b = big.get(i);
      if (!drew && (!b || b.w < need)) {
        // one not drawn at all yet is drawn at 512 first, the sooner to show
        const w = prepared(i, need, b ? until : 0) ? need : !b && prepared(i, 512, until) ? 512 : 0;
        if (w) { drawBig(i, w); drew = true; }
      }
      const got = big.get(i);
      if (!got) continue;
      let m = pool.find((p) => p.userData.i === i) || pool.find((p) => p.userData.i < 0);
      if (!m) continue;
      if (m.material[0].map !== got.tex[0]) { m.material[0].map = got.tex[0]; m.material[1].map = got.tex[1]; }
      m.userData.i = i;
      m.matrix.compose(P[i], Q[i], tmpV.set(S[i], S[i], S[i] * TH[i]));
      m.matrixWorldNeedsUpdate = true;
      m.material[2].color.setHex(RIM[EDS.indexOf(got.a.edition)]);
      const sh = Math.min(1, SH[i]);
      m.material[0].color.setScalar(sh); m.material[1].color.setScalar(sh);
      m.visible = !state.solo || i === state.held;
      m.layers.set(i === lifted ? FRONT : 0);
      if (i === lifted) one.visible = false;
      mesh.setMatrixAt(i, tmpM.makeScale(0, 0, 0));
    }

    // the camera going to a dealt card, and back from it, is motion too
    if ((deal.on && state.t - deal.t0 < deal.end) || back.t >= 0) mv = Math.max(mv, 1);
    state.motion = mv; state.hand = hm;
    mesh.instanceMatrix.needsUpdate = true;
    aShade.needsUpdate = true;
    camera.layers.set(0);
    renderer.render(scene, camera);
    if (lifted >= 0) {
      camera.layers.set(FRONT);
      renderer.autoClear = false;
      renderer.clearDepth();
      if (!smear(dt)) renderer.render(scene, camera);
      renderer.autoClear = true;
    }
    // what is left of the frame goes to the atlas
    if (fillSome(drew ? 2 : frames < 3 ? 12 : 6) && !drew && mv < 0.01) ahead(state.held >= 0 ? state.held : clamp(Math.round(state.f), 0, N - 1), dpr, until);

    relight(now, dt, drew);

    const now_ = state.held >= 0 ? state.held : clamp(Math.round(state.f), 0, N - 1);
    if (now_ !== shown) {
      const prevShown = shown;
      shown = now_;
      ui.at(cards[now_]);
      if (prevShown >= 0 && state.held < 0 && !suppressPageSound) sound.play("page", state.mode);
      suppressPageSound = false;
    }
    requestAnimationFrame(frame);
  }
  setMode("book", true);
  resize();
  // the camera starts where the first layout has it
  cam.p.copy(cam.pt); cam.at.copy(cam.att); cam.fov = cam.fovt;
  [scene.fog.near, scene.fog.far] = cam.fogt;
  // the deck starts as one brick under the camera and deals out
  for (let i = 0; i < N; i++) { P[i].set(jit[i][0] * 0.02, -1.4 - Math.min(i, 200) * 0.002, 0.6); due[i] = still ? 0 : 0.25 + Math.min(i, 40) * 0.012; }
  requestAnimationFrame((t) => { last = t; frame(t); });
  const filled = () => done.every(Boolean);
  return { setMode, find, take, drop, flip, sound, jumpQuiet: (i) => { suppressPageSound = true; state.ft = i; state.f = i; }, cards, state, filled, big, pool, P, Q, S, TH, T, pin, CW, CH, lifted: () => lifted, camera };
}

function wire(deck) {
  window.__deck = deck;
  modes.addEventListener("click", (e) => { const b = e.target.closest("button"); if (!b) return; deck.setMode(b.dataset.m); if (e.detail) b.blur(); });
  addEventListener("resize", placePill);
  placePill();
  if (document.fonts) document.fonts.ready.then(placePill);
  acts.addEventListener("click", (e) => { const b = e.target.closest("button"); if (!b) return; if (b.dataset.a === "turn") deck.flip(); else deck.drop(); });
  const input = $(".dk-find input");
  const lookup = (q) => {
    q = q.trim().toLowerCase();
    if (!q) return -1;
    const num = q.replace(/^no\.?\s*/, "");
    let i = /^\d+$/.test(num) ? deck.cards.findIndex((c) => c.no === Number(num)) : -1;
    if (i < 0) i = deck.cards.findIndex((c) => c.name.toLowerCase().startsWith(q) || c.id.toLowerCase().startsWith(q) || (c.github || c.x || "").toLowerCase().startsWith(q));
    if (i < 0) i = deck.cards.findIndex((c) => c.name.toLowerCase().includes(q));
    return i;
  };
  input.addEventListener("input", () => { const i = lookup(input.value); if (i >= 0) deck.find(i); });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { const i = lookup(input.value); if (i >= 0) { deck.find(i); deck.take(i); } input.blur(); }
    if (e.key === "Escape") input.blur();
  });
  // /cards#<id> opens at that person's card
  const go = () => {
    const id = decodeURIComponent(location.hash.slice(1)).toLowerCase();
    if (!id) return;
    const i = deck.cards.findIndex((c) => c.id.toLowerCase() === id);
    if (i >= 0) deck.jumpQuiet(i);
  };
  go();
  addEventListener("hashchange", go);
}

main().catch((e) => { off(); console.error(e); });
