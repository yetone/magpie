// A contributor's card (cards.js serves the page, its data in #cc-data):
// a metal card drawn on two canvases, front and back, in one of three
// finishes (tierOf): black gold for those who built the most, platinum,
// then gold. The front has
// the bird, the person's picture where a chip would be, their number by
// when they were first credited, their name with what magpie calls them
// under it (cards.js titleOf) and since when; the back what they built,
// newest first. The fine lines and the rosette are made from
// the person's id, so no two cards are cut alike. It tilts under a mouse,
// turns over on a click, and saves as one picture of both sides.
(function () {
  // the card's drawing: this page's two sides, its link preview and saved
  // picture, and every card in the deck (/cards, deck.js), which draws
  // each one with this. lite leaves out the brushing and the rosette, for
  // a card drawn too small to show them
  function art(c, w) {
    // the card in its own units; a canvas is these times its scale
    const W = 1000, H = 631, R = 38, M = 64;
    const SANS = '-apple-system, BlinkMacSystemFont, "SF Pro Display", "Inter", "Segoe UI", "PingFang SC", "Hiragino Sans", "Microsoft YaHei", "Noto Sans CJK SC", system-ui, sans-serif';
    const MONO = 'ui-monospace, "SF Mono", "JetBrains Mono", Menlo, Consolas, monospace';
    const tier = tierOf(c), K = FINISH[tier];
    const PLAT = K.ink, DIM = K.dim;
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

    // the metal: an even body, brushed finely across, a little darker
    // towards the edge
    function body(x, rand, lite) {
      round(x, 0, 0, W, H, R);
      x.clip();
      x.fillStyle = K.body;
      x.fillRect(0, 0, W, H);
      for (let y = 0; y < H && !lite; y += 1) {
        const a = rand() * 0.02;
        x.fillStyle = rand() < 0.5 ? `rgba(255,255,255,${a * K.brush[0]})` : `rgba(0,0,0,${a * K.brush[1]})`;
        x.fillRect(0, y, W, 1);
      }
      const v = x.createRadialGradient(W * 0.42, H * 0.3, H * 0.2, W * 0.5, H * 0.5, W * 0.72);
      v.addColorStop(0, "rgba(0,0,0,0)");
      v.addColorStop(1, `rgba(0,0,0,${K.vignette})`);
      x.fillStyle = v;
      x.fillRect(0, 0, W, H);
      // a hairline just inside the edge, as a machined bevel catches light
      round(x, 1.5, 1.5, W - 3, H - 3, R - 1.5);
      x.strokeStyle = K.bevel;
      x.lineWidth = 1.5;
      x.stroke();
    }

    // a guilloché rosette, its petals and turns the person's own; cut so
    // finely it shows only as the light moves over it. ink(k) strokes ring
    // k, so the foil's mask (below) can draw the same rings brighter
    function rosette(x, rand, cx, cy, r0, ink, lw = 0.8) {
      const petals = 7 + Math.floor(rand() * 7), turn = rand() * Math.PI * 2, rings = 30;
      const depth = 0.07 + rand() * 0.05;
      x.lineWidth = lw;
      for (let k = 0; k < rings; k++) {
        const r = r0 * (0.3 + 0.7 * (k / (rings - 1))), ph = turn + k * (0.16 + rand() * 0.02);
        x.beginPath();
        for (let i = 0; i <= 360; i++) {
          const t = (i / 360) * Math.PI * 2;
          const rr = r * (1 + depth * Math.sin(petals * t + ph));
          const px = cx + rr * Math.cos(t), py = cy + rr * Math.sin(t);
          if (i) x.lineTo(px, py); else x.moveTo(px, py);
        }
        x.strokeStyle = ink ? ink(k) : K.ring(k % 4 === 0);
        x.stroke();
      }
    }

    // letters set apart, as a card's small capitals are; text with no
    // spaces between words (Chinese, Japanese) is set as written
    const caps = (s) => (/[\u3000-\u9fff\uff00-\uffef]/.test(s) ? s : s.toUpperCase());
    function spaced(x, s, px, py, gap, align) {
      if (/[　-鿿＀-￯]/.test(s)) gap = 0;
      const ws = Array.from(s, (ch) => x.measureText(ch).width);
      const all = ws.reduce((a, b) => a + b, 0) + gap * (ws.length - 1);
      let at = align === "right" ? px - all : align === "center" ? px - all / 2 : px;
      const was = x.textAlign;
      x.textAlign = "left";
      Array.from(s).forEach((ch, i) => { x.fillText(ch, at, py); at += ws[i] + gap; });
      x.textAlign = was;
      return all;
    }

    // pressed into the metal: a shadow under, a catch of light over
    function emboss(x, draw, ink) {
      const [lo, dl, hi, dh] = K.emboss;
      x.save();
      x.fillStyle = lo; x.translate(0, dl); draw(); x.translate(0, -dl);
      x.fillStyle = hi; x.translate(0, -dh); draw(); x.translate(0, dh);
      x.fillStyle = ink; draw();
      x.restore();
    }

    function fit(x, s, max) {
      if (x.measureText(s).width <= max) return s;
      let a = Array.from(s);
      while (a.length > 1 && x.measureText(a.join("") + "…").width > max) a.pop();
      return a.join("").trimEnd() + "…";
    }

    const assets = { bird: null, face: null };

    // where the foil is: the front's seal and rosette, the back's rosette
    // (centres in card units; the seal's radius last)
    const SEAL = [W - M - 60, 219, 60], ROS = [[W * 0.86, H * 0.5, H * 0.62], [W * 0.9, H * 0.88, H * 0.36]];
    const ringSeed = (side) => seeded(c.id + (side ? "/back" : "") + "/rosette");

    // microprint, as a banknote's: a hairline that is words when you look
    // close. Card units, so on a card 500px wide it is ~3px tall. As many
    // whole repeats as fit from margin to margin, the room left over spread
    // evenly between every letter, so it starts and ends on a whole word at
    // both margins in any font and for any id (cxzlw: it ran off the right
    // edge, sometimes a sliver of a letter)
    function micro(x, py, ink) {
      const one = `MAGPIE CONTRIBUTOR NO.${no} USEMAGPIE.AI/C/${c.id.toUpperCase()}`, sep = " \u00b7 ";
      x.save();
      x.beginPath();
      x.rect(M - 2, py - 6, W - 2 * M + 4, 8);
      x.clip();
      x.font = `500 5.4px ${MONO}`;
      x.fillStyle = ink;
      x.textAlign = "left";
      const room = W - 2 * M, uw = x.measureText(one).width, gw = x.measureText(sep).width;
      if (uw > 0) {
        const n = Math.max(1, Math.floor((room + gw) / (uw + gw)));
        const chars = Array.from(Array(n).fill(one).join(sep)), width = {};
        for (const ch of chars) if (!(ch in width)) width[ch] = x.measureText(ch).width;
        const used = chars.reduce((a, ch) => a + width[ch], 0);
        const track = chars.length > 1 ? (room - used) / (chars.length - 1) : 0;
        let at = M;
        for (const ch of chars) { if (ch !== " ") x.fillText(ch, at, py); at += width[ch] + track; }
      }
      x.restore();
    }

    // words round a circle, each letter turned to it
    function ringText(x, s, cx, cy, r, ink) {
      x.save();
      x.font = `600 6.2px ${MONO}`;
      x.fillStyle = ink;
      x.textAlign = "center";
      const chars = Array.from(s), step = (Math.PI * 2) / chars.length;
      chars.forEach((ch, i) => {
        const t = -Math.PI / 2 + i * step;
        x.save();
        x.translate(cx + r * Math.cos(t), cy + r * Math.sin(t));
        x.rotate(t + Math.PI / 2);
        x.fillText(ch, 0, 2.2);
        x.restore();
      });
      x.restore();
    }
    const sealText = () => {
      const one = `MAGPIE \u00b7 CONTRIBUTOR \u00b7 NO.${no} \u00b7 `;
      return one.repeat(Math.max(1, Math.round((2 * Math.PI * (SEAL[2] - 7)) / (one.length * 4.6))));
    };

    // the seal: a disc of holographic foil, as a banknote's patch, with
    // the bird in it as a latent image and microprint round its rim. Drawn
    // here as the foil looks with no light on it; the light is the foil's
    function seal(x, lite) {
      const [cx, cy, r] = SEAL;
      x.save();
      x.beginPath();
      x.arc(cx, cy, r, 0, Math.PI * 2);
      x.fillStyle = K.seal[0];
      x.fill();
      x.clip();
      x.lineWidth = 0.7;
      x.strokeStyle = K.seal[1];
      for (let rr = 3; rr < r - 12 && !lite; rr += 3) { x.beginPath(); x.arc(cx, cy, rr, 0, Math.PI * 2); x.stroke(); }
      x.restore();
      bird(x, cx - 25, cy - 27, 50, K.seal[2]);
      if (!lite) ringText(x, sealText(), cx, cy, r - 7, K.seal[3]);
      x.beginPath();
      x.arc(cx, cy, r - 0.5, 0, Math.PI * 2);
      x.strokeStyle = K.seal[4];
      x.lineWidth = 1;
      x.stroke();
    }

    // which of a side is foil, for the foil's light (card.js's holo): red
    // is how much, and green over red which grating it is cut with: 0 a
    // straight one, 1/2 rings round the seal, 1 rings round the rosette
    function foil(x, side) {
      round(x, 0, 0, W, H, R);
      x.fillStyle = "#000";
      x.fill();
      x.clip();
      const [rx, ry, rr] = ROS[side];
      rosette(x, ringSeed(side), rx, ry, rr, (k) => (k % 4 ? "rgb(34,34,0)" : "rgb(120,120,0)"), 1.1);
      micro(x, side ? 168 : H - 24, "rgb(110,0,0)");
      if (side) return;
      const [cx, cy, r] = SEAL;
      x.save();
      x.beginPath();
      x.arc(cx, cy, r, 0, Math.PI * 2);
      x.fillStyle = "rgb(255,128,0)";
      x.fill();
      x.clip();
      x.lineWidth = 0.9;
      x.strokeStyle = "rgb(120,60,0)";
      for (let k = 3; k < r - 12; k += 3) { x.beginPath(); x.arc(cx, cy, k, 0, Math.PI * 2); x.stroke(); }
      x.restore();
      bird(x, cx - 25, cy - 27, 50, "rgb(170,0,0)");
      ringText(x, sealText(), cx, cy, r - 7, "#000");
      // the number, in ink that turns colour as an OVI numeral does
      x.font = `400 40px ${MONO}`;
      x.fillStyle = "rgb(95,0,0)";
      spaced(x, no, M + 96, 372, 14);
    }

    function bird(x, px, py, size, ink) {
      if (!assets.bird) return;
      const k = 4, o = document.createElement("canvas");
      o.width = o.height = size * k;
      const ox = o.getContext("2d");
      ox.drawImage(assets.bird, 0, 0, o.width, o.height);
      ox.globalCompositeOperation = "source-in";
      ox.fillStyle = ink;
      ox.fillRect(0, 0, o.width, o.height);
      x.drawImage(o, px, py, size, size);
    }

    const since = (() => {
      if (!c.since) return "";
      if (!c.since.t) return c.since.v;
      const d = new Date(c.since.t * 1000);
      // the whole day, year first: "10/26" read as October 26th (erlinerd)
      return `${c.since.v}  ${d.toISOString().slice(0, 10)}`;
    })();
    const handle = c.github ? `@${c.github}` : c.x ? `@${c.x}` : "";

    // a line set wide, shrunk to fit; written as is when it still won't
    const CJK = /[　-鿿＀-￯]/;
    function span(x, s, gap) {
      if (CJK.test(s)) return x.measureText(s).width;
      const a = Array.from(s);
      return a.reduce((n, ch) => n + x.measureText(ch).width, 0) + gap * (a.length - 1);
    }
    // small type in Chinese or Japanese is set a size up, as it reads smaller
    const sm = (px, s) => (CJK.test(s) ? Math.round(px * 1.3) : px);
    function line(x, s, px, py, gap, max, align) {
      if (span(x, s, gap) <= max) return spaced(x, s, px, py, gap, align);
      const t = fit(x, s, max), was = x.textAlign;
      x.textAlign = align || "left";
      x.fillText(t, px, py);
      x.textAlign = was;
      return x.measureText(t).width;
    }

    function front(x, lite) {
      const rand = seeded(c.id);
      x.save();
      body(x, rand, lite);
      if (!lite) rosette(x, ringSeed(0), ...ROS[0]);
      x.textBaseline = "alphabetic";
      seal(x, lite);
      if (!lite) micro(x, H - 24, K.micro);
      // the house: a small bird and its name, set wide
      bird(x, M - 2, 62, 38, PLAT);
      x.fillStyle = PLAT;
      x.font = `500 25px ${SANS}`;
      spaced(x, "magpie", M + 46, 92, 2.4);
      x.font = `500 ${sm(12, w.contributor)}px ${SANS}`;
      x.fillStyle = DIM;
      spaced(x, caps(w.contributor), W - M, 90, 5, "right");
      // where a chip would be: the person
      const ax = M, ay = 176, as = 86, ar = 15;
      x.save();
      round(x, ax, ay, as, as, ar);
      x.clip();
      x.fillStyle = K.chip[0];
      x.fillRect(ax, ay, as, as);
      if (assets.face) x.drawImage(assets.face, ax, ay, as, as);
      else {
        x.fillStyle = DIM;
        x.font = `500 36px ${SANS}`;
        x.textAlign = "center";
        x.fillText(Array.from(c.name)[0].toUpperCase(), ax + as / 2, ay + as / 2 + 13);
        x.textAlign = "left";
      }
      x.restore();
      round(x, ax + 0.5, ay + 0.5, as - 1, as - 1, ar);
      x.strokeStyle = K.chip[1];
      x.lineWidth = 1;
      x.stroke();
      // the number, pressed in lightly
      x.font = `400 40px ${MONO}`;
      emboss(x, () => spaced(x, "No.", M, 372, 1), K.no[0]);
      emboss(x, () => spaced(x, no, M + 96, 372, 14), K.no[1]);
      // the name, in a card's capitals, and what magpie calls them under it
      let size = 36;
      const name = caps(c.name);
      x.font = `500 ${size}px ${SANS}`;
      while (size > 22 && span(x, name, 2.2) > W - 2 * M) { size -= 2; x.font = `500 ${size}px ${SANS}`; }
      emboss(x, () => line(x, name, M, 456, 2.2, W - 2 * M), PLAT);
      if (w.role) {
        x.font = `400 ${sm(15, w.role)}px ${SANS}`;
        x.fillStyle = K.role;
        line(x, caps(w.role), M, 492, 3, W - 2 * M);
      }
      // since, how many, who
      const label = (s, px, align) => { x.font = `500 ${sm(11, s)}px ${SANS}`; x.fillStyle = K.label; spaced(x, caps(s), px, 548, 3, align); };
      const value = (s, px, align) => { x.font = `400 18px ${MONO}`; x.fillStyle = K.value; x.textAlign = align || "left"; x.fillText(s, px, 576); x.textAlign = "left"; };
      let at = M;
      if (since) {
        label(w.since, at);
        value(since, at);
        x.font = `400 18px ${MONO}`;
        at += Math.max(x.measureText(since).width, 110) + 52;
      }
      label(w.releases, at);
      value(String(c.n), at);
      if (handle) {
        x.font = `400 18px ${MONO}`;
        value(fit(x, handle, W - M - at - 150), W - M, "right");
      }
      x.restore();
    }

    function back(x, lite) {
      const rand = seeded(c.id + "/back");
      x.save();
      body(x, rand, lite);
      // the stripe
      x.fillStyle = K.stripe;
      x.fillRect(0, 64, W, 86);
      for (let y = 64; y < 150 && !lite; y += 2) {
        x.fillStyle = `rgba(255,255,255,${rand() * 0.018})`;
        x.fillRect(0, y, W, 1);
      }
      if (!lite) rosette(x, ringSeed(1), ...ROS[1]);
      x.textBaseline = "alphabetic";
      if (!lite) micro(x, 168, K.micro);
      x.font = `500 ${sm(12, w.built)}px ${SANS}`;
      x.fillStyle = DIM;
      spaced(x, caps(w.built), M, 214, 4);
      const shown = c.lines.slice(0, 4);
      let y = 266;
      for (const l of shown) {
        x.font = `400 15px ${MONO}`;
        x.fillStyle = K.label;
        x.fillText(l.v, M, y);
        const vw = Math.max(x.measureText(l.v).width + 24, 124);
        x.font = `400 21px ${SANS}`;
        x.fillStyle = K.text;
        x.fillText(fit(x, l.t, W - 2 * M - vw), M + vw, y);
        y += 54;
      }
      const more = (c.count || c.lines.length) - shown.length;
      if (more > 0) {
        x.font = `400 15px ${SANS}`;
        x.fillStyle = DIM;
        x.fillText(w.more.replace("{n}", String(more)), M, y - 6);
      }
      x.font = `400 16px ${MONO}`;
      x.fillStyle = K.foot;
      x.fillText(fit(x, "usemagpie.ai/c/" + c.id, W - M * 2 - 240), M, H - 50);
      x.textAlign = "right";
      x.fillText(`No. ${no}`, W - M, H - 50);
      x.textAlign = "left";
      bird(x, W - M - x.measureText(`No. ${no}`).width - 36, H - 71, 26, K.foot);
      x.restore();
    }

    // the ground the card lies on in a picture of it, the link preview's and
    // the saved one alike: dark graphite with the card's own guilloché cut
    // large into it, so the card sits in its pattern instead of on a bare
    // colour (#1e1e24, the rosette faint: the owner's call, 12-02)
    function lay(x, w, h, r, cx = w * 0.5, cy = h * 0.5) {
      x.fillStyle = "#1e1e24";
      x.fillRect(0, 0, w, h);
      rosette(x, seeded(c.id + "/og"), cx, cy, r, (k) => `rgba(255,255,255,${0.016 + 0.012 * (k % 4 === 0)})`);
    }
    return { W, H, R, assets, front, back, lay, round, foil, SEAL, ROS, tier, K };
  }

  // the three finishes, as a charge card's: black gold (a Centurion's
  // black, its ink and its foil's light gold) for ten lines or more, as
  // many as make magpie call them Chief (cards.js titleOf), about one in
  // twenty-five; platinum, engraved in graphite, its light silver, for
  // three or more; satin gold, engraved in bronze, for everyone else (the
  // owner asked for the three, 12-02). Each quiet: the guilloché barely
  // there until the light crosses it, no colour but the metal's
  const tierOf = (c) => {
    const n = c.count || (c.lines || []).length;
    return n >= 10 ? "black" : n >= 3 ? "plat" : "gold";
  };
  const FINISH = {
    black: {
      // black all round, edges too, as anodized metal is: its bevel catches
      // only a little white light, never the gold of its lettering
      body: "#0b0b0c", brush: [0.6, 2.4], vignette: 0.44, bevel: "rgba(255,255,255,0.05)",
      ring: (major) => `rgba(217,190,136,${major ? 0.03 : 0.011})`,
      ink: "#d9c08c", dim: "#9a8660", role: "#b5a074", label: "#7d6c4c", value: "#c7b083",
      no: ["#8d7a55", "#e4cd9a"], text: "#dccdab", foot: "#9a8660", micro: "#2c261c",
      emboss: ["rgba(0,0,0,0.8)", 2.2, "rgba(255,236,200,0.16)", 1.1],
      chip: ["#17150f", "rgba(217,190,136,0.24)"], stripe: "#030303",
      // disc, its rings, the bird, the words round it, its rim
      seal: ["#16140f", "rgba(217,190,136,0.05)", "#3f3628", "rgba(217,190,136,0.3)", "rgba(217,190,136,0.3)"],
      // the foil's light: 0 gold, 1 silver; and the colour under the card
      metal: 0, under: "#0b0b0c",
    },
    plat: {
      body: "#d3d5d9", brush: [1.3, 0.9], vignette: 0.14, bevel: "rgba(255,255,255,0.7)",
      ring: (major) => `rgba(36,38,44,${major ? 0.045 : 0.014})`,
      ink: "#24252a", dim: "#6a6c72", role: "#4b4d53", label: "#7b7d83", value: "#36383d",
      no: ["#808288", "#2e3035"], text: "#2a2c30", foot: "#606268", micro: "#b4b6ba",
      emboss: ["rgba(0,0,0,0.12)", 1.3, "rgba(255,255,255,0.8)", 1],
      chip: ["#c2c4c8", "rgba(0,0,0,0.14)"], stripe: "#1a1a1d",
      seal: ["#c9cbcf", "rgba(0,0,0,0.05)", "#a7a9ae", "rgba(30,30,36,0.4)", "rgba(0,0,0,0.16)"],
      metal: 1, under: "#d3d5d9",
    },
    gold: {
      body: "#c9a967", brush: [1.2, 1], vignette: 0.2, bevel: "rgba(255,240,205,0.6)",
      ring: (major) => `rgba(80,56,16,${major ? 0.05 : 0.016})`,
      ink: "#35280f", dim: "#6b5528", role: "#4d3c1b", label: "#77602f", value: "#3b2e14",
      no: ["#7a6433", "#33270e"], text: "#33270e", foot: "#5c4920", micro: "#b39651",
      emboss: ["rgba(70,48,10,0.16)", 1.3, "rgba(255,244,214,0.5)", 1],
      chip: ["#b7964f", "rgba(60,40,0,0.18)"], stripe: "#1c170e",
      seal: ["#c0a05d", "rgba(60,40,0,0.06)", "#a3843f", "rgba(60,44,12,0.42)", "rgba(60,40,0,0.2)"],
      metal: 0, under: "#c9a967",
    },
  };

  function load(src, cors) {
    return new Promise((ok) => {
      const im = new Image();
      if (cors) { im.crossOrigin = "anonymous"; im.referrerPolicy = "no-referrer"; }
      im.onload = () => ok(im);
      im.onerror = () => ok(null);
      im.src = src;
    });
  }

  // the picture in its own colours (in grey it read as a memorial
  // portrait: @biubiubiuzone on X), squared, a little quieter and darker
  // so a photo sits in the metal instead of on it; as it is if it can't
  // be read
  function portrait(im) {
    const s = 256, o = document.createElement("canvas");
    o.width = o.height = s;
    const ox = o.getContext("2d");
    const k = Math.min(im.naturalWidth, im.naturalHeight);
    ox.drawImage(im, (im.naturalWidth - k) / 2, (im.naturalHeight - k) / 2, k, k, 0, 0, s, s);
    try {
      const d = ox.getImageData(0, 0, s, s), p = d.data;
      for (let i = 0; i < p.length; i += 4) {
        const l = 0.2126 * p[i] + 0.7152 * p[i + 1] + 0.0722 * p[i + 2];
        for (let j = 0; j < 3; j++) p[i + j] = (l + (p[i + j] - l) * 0.86) * 0.94;
      }
      ox.putImageData(d, 0, 0);
    } catch (e) {}
    return o;
  }

  // the foil's light, in WebGL, over a side: its mask (art's foil) lit as
  // a diffraction foil is. A grating shows the wavelength d·|g·(v+l)|, v
  // and l the ways to the eye and to the light in the card's own plane and
  // g across the grating's lines: so the colours move as the card tilts,
  // and differ across it, the eye and the light being near. Over it, metal
  // flakes that each catch the light at an angle of their own. Drawn in
  // screen over the side, so where there is no foil it adds nothing. Null
  // where there is no WebGL
  const VS = "attribute vec2 p;varying vec2 u;void main(){u=vec2(p.x*.5+.5,.5-p.y*.5);gl_Position=vec4(p,0.,1.);}";
  // (the deck lights its cards with the same: GLSL, foilLight)
  const GLSL = `
float foilHash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
// a wavelength (nm) as a colour, none outside what an eye sees (Zucconi's fit)
vec3 foilWave(float w) {
  float x = clamp((w - 400.) / 300., 0., 1.);
  vec3 y = vec3(3.54541723, 2.86670055, 2.29421995) * (x - vec3(.69548916, .49416934, .28269708));
  vec3 c = max(1. - y * y, 0.) - vec3(.02320775, .15936245, .53520021);
  return max(c, 0.) * smoothstep(380., 430., w) * (1. - smoothstep(670., 720., w));
}
// k the mask, q where in the side, all in its units; metal 0 for gold
// foil, 1 for silver
vec3 foilLight(vec4 k, vec2 q, vec3 eye, vec3 lit, vec2 ca, vec2 cb, float metal) {
  vec3 v = normalize(eye - vec3(q, 0.)), l = normalize(lit - vec3(q, 0.)), h = normalize(v + l);
  vec2 t = v.xy + l.xy;
  float s = k.r, kind = k.g / max(k.r, .004);
  vec2 g = vec2(.8, -.6);
  if (kind > .75) g = normalize(q - cb + 1e-3);
  else if (kind > .25) {
    // the seal's rings are cut on a slow spiral, so its colours wheel
    // round it as it tilts instead of standing in a cross
    vec2 r = q - ca;
    float a = length(r) * .055;
    g = normalize(mat2(cos(a), sin(a), -sin(a), cos(a)) * r + 1e-3);
  }
  float x = abs(dot(t, g)) * (kind < .25 ? 1700. : 1300.);
  // the grating's bands: in the seal, a hologram's full spectrum; in the
  // guilloché, the microprint and the number, mostly the metal's own light
  // (its shade where dim, its shine where brightest) with the spectrum
  // only showing through, so the card stays one metal
  vec3 spec = .72 * foilWave(x) + .4 * foilWave(x * .5);
  float y = dot(spec, vec3(.42, .46, .12)) + .03;
  vec3 lo = mix(vec3(.78, .46, .14), vec3(.5, .53, .58), metal), hi = mix(vec3(1., .9, .68), vec3(1.), metal);
  vec3 mono = y * 1.3 * mix(lo, hi, clamp(y * 1.7, 0., 1.));
  vec3 c = s * mix(mono, spec + .04 * hi, kind > .25 && kind < .75 ? .7 : .34);
  // the metal itself: a faint sheen where the light falls
  c += hi * pow(max(h.z, 0.), 24.) * .04;
  // flakes in the metal, each lit at its own angle
  vec2 cell = floor(q / 1.8);
  vec3 n = normalize(vec3(foilHash(cell + 7.1) - .5, foilHash(cell + 3.7) - .5, 2.6));
  float glint = step(.95, foilHash(cell)) * pow(max(dot(n, h), 0.), 1400.);
  c += glint * hi * .35;
  return c;
}`;
  const FS = `precision highp float;
varying vec2 u;
uniform sampler2D m;
uniform vec2 size, ca, cb;
uniform vec3 eye, lit;
uniform float metal;
${GLSL}
// none outside the card's rounded edge (the mask's alpha): a blend
// isolated from the page, as Safari's is, would show black corners
void main() { vec4 k = texture2D(m, u); gl_FragColor = vec4(foilLight(k, u * size, eye, lit, ca, cb, metal) * k.a, k.a); }`;
  function holo(cv) {
    let gl = null;
    try { gl = cv.getContext("webgl", { alpha: true, premultipliedAlpha: true, antialias: false, preserveDrawingBuffer: true }); } catch (e) {}
    if (!gl) return null;
    const pg = gl.createProgram();
    [[gl.VERTEX_SHADER, VS], [gl.FRAGMENT_SHADER, FS]].forEach(([t, src]) => {
      const sh = gl.createShader(t);
      gl.shaderSource(sh, src);
      gl.compileShader(sh);
      gl.attachShader(pg, sh);
    });
    gl.linkProgram(pg);
    if (!gl.getProgramParameter(pg, gl.LINK_STATUS)) return null;
    gl.useProgram(pg);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const at = gl.getAttribLocation(pg, "p");
    gl.enableVertexAttribArray(at);
    gl.vertexAttribPointer(at, 2, gl.FLOAT, false, 0, 0);
    gl.bindTexture(gl.TEXTURE_2D, gl.createTexture());
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    const U = {};
    ["size", "eye", "lit", "ca", "cb", "metal"].forEach((n) => { U[n] = gl.getUniformLocation(pg, n); });
    return {
      mask(m) { gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, m); },
      // size, the side in card units; eye and lit in them too (lean)
      draw(o) {
        gl.viewport(0, 0, cv.width, cv.height);
        gl.uniform2f(U.size, o.size[0], o.size[1]);
        gl.uniform3fv(U.eye, o.eye);
        gl.uniform3fv(U.lit, o.lit);
        gl.uniform2f(U.ca, o.ca[0], o.ca[1]);
        gl.uniform2f(U.cb, o.cb[0], o.cb[1]);
        gl.uniform1f(U.metal, o.metal || 0);
        gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
      },
    };
  }

  // where the eye and the light are to a side of a card W by H turned by
  // rotateX(x) rotateY(b), in its own units (from its top left, y down, z
  // out of it): Ry(b)ᵀ Rx(x)ᵀ of where they are to its centre
  function lean(v, x, b, W, H) {
    const cx = Math.cos(x), sx = Math.sin(x), cb = Math.cos(b), sb = Math.sin(b);
    const y1 = cx * v[1] + sx * v[2], z1 = -sx * v[1] + cx * v[2];
    return [cb * v[0] - sb * z1 + W / 2, y1 + H / 2, sb * v[0] + cb * z1];
  }
  // the light above right, in front (the turn's light, below), and the eye
  // as far as the page's perspective puts it, in card units
  const LIGHT = (() => { const l = Math.hypot(0.4, -0.5, 0.77); return [0.4 / l, -0.5 / l, 0.77 / l]; })();
  function lights(a, x, b, dist, side) {
    const { W, H, SEAL, ROS, K } = a;
    return { size: [W, H], eye: lean([0, 0, dist], x, b, W, H), lit: lean(LIGHT.map((v) => v * dist * 1.2), x, b, W, H), ca: SEAL, cb: ROS[side], metal: K.metal };
  }

  // lays a side's foil (foilShot) over the side drawn in x: light, added
  function foilOver(x, a, f) {
    if (!f) return;
    x.globalCompositeOperation = "screen";
    x.drawImage(f, 0, 0, a.W, a.H);
    x.globalCompositeOperation = "source-over";
  }

  // a side's foil as one still picture, at scale, the card turned by x, b
  // (radians; b past a quarter turn is the back): for the link preview and
  // the saved picture. Null without WebGL
  function foilShot(a, side, scale, x, b) {
    const cv = document.createElement("canvas");
    cv.width = Math.round(a.W * scale);
    cv.height = Math.round(a.H * scale);
    const g = holo(cv);
    if (!g) return null;
    const m = document.createElement("canvas");
    m.width = cv.width;
    m.height = cv.height;
    const mx = m.getContext("2d");
    mx.setTransform(scale, 0, 0, scale, 0, 0);
    a.foil(mx, side);
    g.mask(m);
    g.draw(lights(a, x, b + side * Math.PI, 3200, side));
    return cv;
  }

  window.magpieCard = { art, tierOf, FINISH, load, portrait, holo, lights, foilShot, foilOver, GLSL };

  const data = document.getElementById("cc-data");
  const card = document.querySelector(".cc-card");
  if (!data || !card) return;
  let got;
  try { got = JSON.parse(data.textContent); } catch (e) { return; }
  const c = got.card, w = got.w;
  const A = art(c, w);
  const { W, H, R, assets, front, back, lay, round } = A;
  card.classList.add("cc-" + A.tier);

  const canvases = [card.querySelector(".cc-front canvas"), card.querySelector(".cc-back canvas")];
  // each side's foil, over it (holo), and the mask it reads
  const foils = canvases.map((cv) => {
    const f = document.createElement("canvas");
    f.className = "cc-foil";
    f.setAttribute("aria-hidden", "true");
    cv.after(f);
    const g = holo(f);
    if (!g) f.remove();
    return { cv: f, g, m: document.createElement("canvas") };
  });
  function draw() {
    const scale = (card.clientWidth / W) * (window.devicePixelRatio || 1);
    if (!scale) return;
    // half the card's thickness, a little more than a real card's
    // half a real card's thickness: 0.76mm over 85.6mm
    card.style.setProperty("--t", `${(card.clientWidth * 0.0044).toFixed(2)}px`);
    canvases.forEach((cv, i) => {
      cv.width = Math.round(W * scale);
      cv.height = Math.round(H * scale);
      const x = cv.getContext("2d");
      x.setTransform(scale, 0, 0, scale, 0, 0);
      (i ? back : front)(x);
      const f = foils[i];
      if (!f.g) return;
      f.cv.width = f.m.width = cv.width;
      f.cv.height = f.m.height = cv.height;
      const mx = f.m.getContext("2d");
      mx.setTransform(scale, 0, 0, scale, 0, 0);
      A.foil(mx, i);
      f.g.mask(f.m);
    });
    shine();
  }
  // the foil lit as the card is turned now, at the next frame
  let shining = 0;
  function shine() {
    if (shining || !foils.some((f) => f.g)) return;
    shining = requestAnimationFrame(() => {
      shining = 0;
      const b = (a + ty) * D, x = tx * D, dist = (1600 * W) / (card.clientWidth || W);
      foils.forEach((f, i) => {
        const bb = b + i * Math.PI;
        if (f.g && Math.cos(bb) > -0.05) f.g.draw(lights(A, x, bb, dist, i));
      });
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
    load("/img/magpie-small.svg").then((im) => { assets.bird = im; }),
    c.pic ? load(c.pic, true).then((im) => { if (im) assets.face = portrait(im); }) : null,
  ]).then(() => { draw(); card.dataset.ready = "1"; });

  // and this page's own band behind the card, the same ground around the
  // card as the preview's, its rosette centred on the card
  const pattern = document.querySelector(".cc-pattern");
  function backdrop() {
    const band = pattern && pattern.parentElement;
    if (!band) return;
    const w = band.clientWidth, h = band.clientHeight, d = window.devicePixelRatio || 1;
    if (!w || !h) return;
    pattern.width = Math.round(w * d);
    pattern.height = Math.round(h * d);
    const x = pattern.getContext("2d");
    x.setTransform(d, 0, 0, d, 0, 0);
    // the stage's laid-out place, not its box mid-animation
    lay(x, w, h, Math.max(card.clientWidth * 0.75, w * 0.5), w * 0.5, stage.offsetTop + stage.offsetHeight / 2);
  }
  backdrop();
  if (pattern && window.ResizeObserver) new ResizeObserver(backdrop).observe(pattern.parentElement);

  // the link preview's picture (cards.js has headless Chrome load this page
  // with ?og and read window.__og): the front on a dark graphite ground cut
  // with the card's guilloché, with no shadow, so the card's own edge is the
  // only line around it. 1200x630 at twice that
  if (/[?&]og=/.test(location.search)) {
    ready.then(() => {
      const OW = 1200, OH = 630, k = 2, s = (OH * 0.8) / H;
      const o = document.createElement("canvas");
      o.width = OW * k;
      o.height = OH * k;
      const x = o.getContext("2d");
      x.setTransform(k, 0, 0, k, 0, 0);
      lay(x, OW, OH, OH * 0.95);
      x.translate((OW - W * s) / 2, (OH - H * s) / 2);
      x.scale(s, s);
      round(x, 0, 0, W, H, R);
      x.fillStyle = A.K.under;
      x.fill();
      front(x);
      // the foil as it catches the light with the card a little turned
      foilOver(x, A, foilShot(A, 0, s * k, -3 * D, 6 * D));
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
      // brushed metal: the highlight is a band, long across the turn
      f.style.setProperty("--glare", (0.3 * Math.exp(-(dx * dx) / 0.05 - (dy * dy) / 0.25)).toFixed(3));
      f.style.setProperty("--gx", `${(50 + (i ? 1 : -1) * dx * 260).toFixed(1)}%`);
    });
    // the edge that shows is the one turned toward the screen
    const e = Math.sin(b) > 0 ? [-Math.cos(b), 0, Math.sin(b)] : [Math.cos(b), 0, -Math.sin(b)];
    const k = Math.max(0, e[0] * L[0] + e[2] * L[2]);
    // the edge in the card's metal: black gold's black, the anodizing
    // going round it (only a little light, and no gold); platinum's and
    // gold's bright
    const [v0, dv, tone] = { black: [14, 44, [1, 1, 1.04]], plat: [120, 115, [1, 1, 1.02]], gold: [110, 120, [1, 0.84, 0.55]] }[A.tier];
    const v = v0 + k * dv;
    flip.style.setProperty("--edge", `rgb(${tone.map((t) => Math.round(Math.min(255, v * t))).join(", ")})`);
    card.classList.toggle("cc-past", Math.cos(b) < 0);
    ground.style.setProperty("--sx", Math.max(0.05, Math.abs(Math.cos(a * D))).toFixed(3));
    ground.style.setProperty("--lift", Math.abs(Math.sin(a * D)).toFixed(3));
    shine();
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
      lay(x, SW, SH, SH * 0.5);
      x.translate(pad, pad);
      const lit = (side, xr, br) => foilOver(x, A, foilShot(A, side, k, xr * D, br * D));
      front(x);
      lit(0, -3, 6);
      x.translate(0, H + gap);
      back(x);
      lit(1, 3, -6);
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
