import { TAU, clamp, mix, smooth, sum, textStack } from "./common.js";

export function print(player) {
  const { abs, cos, floor, max, min, round, sin, sqrt } = Math;
  const { N, book, favs, firstOf, hourTotal, memoryFirst, monthToken, profile } = player.values;
  const { logoShapes, view } = player;

  // The 24-hour, daily, and monthly profiles bend a surface in 3D.
  // Use fixed-colour strokes. The crossings are produced solely by projection.
  const normalizeProfile = (values) => {
    const lo = min(...values),
      delta = max(...values) - lo;
    return values.map((v) => (delta ? (v - lo) / delta : 0.5));
  };
  const sculptures = {
    annual: { count: 240, segments: 22, width: 2.35, lift: 0.85, roll: -0.72 },
    streak: {
      count: N,
      segments: 18,
      width: 1.72,
      lift: 0.3,
      roll: -0.85,
      values: normalizeProfile(profile.months.map((m) => m.list.filter((d) => d.calls).length)),
    },
    peak: {
      count: 48,
      segments: 312,
      width: 1.96,
      lift: 1.06,
      roll: -0.38,
      values: normalizeProfile(profile.months.map((m) => sqrt(max(0, ...m.list.map((d) => d.calls))))),
    },
    models: { count: 48, segments: 312, width: 1.94, lift: 0.74, roll: -0.76, values: normalizeProfile(profile.months.map((m) => m.modelsN)) },
  };
  function cyclicValue(xs, k) {
    const n = xs.length,
      x = k * n,
      i = floor(x),
      t = x - i,
      u = 1 - t;
    return (
      (xs[(i + n - 1) % n] * u ** 3 +
        xs[i % n] * (4 - 6 * t * t + 3 * t ** 3) +
        xs[(i + 1) % n] * (4 - 6 * u * u + 3 * u ** 3) +
        xs[(i + 2) % n] * t ** 3) /
      6
    );
  }
  // The main fold is shaped only by the series the user chooses to show.
  function annualSurface() {
    const cost = player.composition.sharePrefs.cost && player.composition.costKnown(),
      tokens = player.composition.sharePrefs.tokens;
    const index = String(+cost) + String(+tokens) + String(+view.withCache);
    const a = sculptures.annual;
    if (a.state === index) return a;
    const spend = cost ? normalizeProfile(profile.billing.months.map((m) => Math.log1p(m.cost))) : null;
    const volume = tokens ? normalizeProfile(profile.months.map((m) => Math.log1p(monthToken(m)))) : null;
    const weights = profile.months.map((m, i) => (spend && volume ? (spend[i] + volume[i]) / 2 : spend ? spend[i] : volume ? volume[i] : 0.5));
    a.state = index;
    a.values = weights;
    a.field = null;
    return a;
  }
  function profileLines(key, box, phase = 0) {
    const shape = key === "annual" ? annualSurface() : sculptures[key],
      { count, segments, lift, roll, values } = shape;
    const along = key === "models" || key === "peak",
      samples = along ? segments + 1 : count;
    if (!shape.field) shape.field = Array.from({ length: samples }, (_, i) => cyclicValue(values, i / (along ? segments : count)));
    const field = shape.field;
    const motion = TAU * phase - 0.46 * sin(TAU * phase);
    const sway = sin(motion),
      rise = sin(motion / 2) ** 2;
    const pitch = lift + 0.21 * sway - 0.09 * sin(2 * motion);
    const angle = roll + 0.33 * sway - 0.14 * rise;
    const mirror = cos(pitch),
      slope = sin(pitch),
      C = cos(angle),
      S = sin(angle);
    const xy = new Float32Array(count * (segments + 1) * 2);
    let n = 0,
      loX = Infinity,
      loY = Infinity,
      hiX = -Infinity,
      hiY = -Infinity;
    for (let i = 0; i < count; i++) {
      for (let j = 0; j <= segments; j++) {
        const u = along ? i / (count - 1) : j / segments,
          v = u * 2 - 1,
          t = TAU * (along ? j / segments : i / count);
        const h = field[along ? j : i],
          d = h - 0.46;
        let R,
          z,
          turn = t + 0.21 * sway;
        if (key === "annual") {
          const a = 3 * t + 0.15 + motion,
            arc = 1 - v * v;
          R = 0.96 + 0.11 * cos(3 * t + 0.4) + v * (0.28 + h * 0.29) * cos(a) + d * 0.17 + arc * 0.22 * cos(a + 1.15);
          z = 0.15 + 0.36 * sin(t * 2 + 0.4) + 0.25 * sin(3 * t + motion) + v * (0.45 + 0.1 * h) * sin(a) + d * 0.18 + arc * 0.29 * sin(a + 0.5);
        } else if (key === "peak") {
          const a = 2 * t + 0.3 + motion;
          turn += v * 0.27 * sin(2 * t + 0.7);
          R = 1 + 0.18 * sin(3 * t) + 0.18 * d + v * (0.28 + 0.25 * h) * cos(a) + (1 - v * v) * 0.16 * sin(a + 0.3);
          z = 0.57 * cos(2 * t - 0.4) + 0.38 * v * sin(a) + d * 0.17;
        } else {
          const a = t * 3 + v * 1.4 + motion;
          R = 1 + 0.28 * sin(a) + 0.12 * v + 0.23 * d;
          z = 0.57 * cos(2 * t - 0.24) + 0.27 * cos(a) + 0.34 * v;
        }
        const x = R * cos(turn),
          y = R * sin(turn) * (key === "peak" ? 0.94 : 1),
          depth = z * mirror - y * slope;
        const persp = 1 / (1 - 0.13 * depth),
          b = y * mirror + z * slope;
        const px = persp * (x * C - b * S),
          py = persp * (b * C + x * S);
        xy[n++] = px;
        xy[n++] = py;
        loX = min(loX, px);
        hiX = max(hiX, px);
        loY = min(loY, py);
        hiY = max(hiY, py);
      }
    }
    // A smooth fit keeps the camera moving through changes of aspect ratio.
    const dx = (hiX - loX) / box.w,
      dy = (hiY - loY) / box.h;
    const scale = 1 / (dx ** 12 + dy ** 12) ** (1 / 12),
      tx = (hiX + loX) / 2,
      ty = (hiY + loY) / 2;
    for (let i = 0; i < xy.length; i += 2) {
      xy[i] = (xy[i] - tx) * scale;
      xy[i + 1] = (xy[i + 1] - ty) * scale;
    }
    return { xy, count, segments, weight: shape.width * min(1.27, box.w / 910) };
  }
  function drawSculpture(c, key, box, phase, color) {
    const { xy, count, segments, weight } = profileLines(key, box, phase);
    c.save();
    c.translate(box.cx, box.cy);
    c.strokeStyle = color;
    c.lineWidth = weight;
    c.lineCap = "round";
    c.lineJoin = "round";
    let k = 0;
    for (let i = 0; i < count; i++) {
      c.beginPath();
      c.moveTo(xy[k++], xy[k++]);
      for (let j = 1; j <= segments; j++) c.lineTo(xy[k++], xy[k++]);
      c.stroke();
    }
    c.restore();
  }
  // Hand off the final chart to exactly the same projected shape as the print.
  function posterLanding(dest, box) {
    const { xy, count, segments, weight } = profileLines(player.composition.look, box);
    const fit = player.drawing.SIZE / (max(box.w, box.h) * 1.045);
    const slices = floor(N / count),
      parts = count * slices;
    for (let i = 0; i < N; i++) {
      const slot = floor((i * parts) / N);
      if (i && slot === floor(((i - 1) * parts) / N)) continue;
      dest.op[i] = 1;
      dest.wt[i] = weight * fit;
      const row = floor(slot / slices),
        part = slot % slices;
      for (let j = 0; j <= player.curves.steps; j++) {
        const t = ((part + j / player.curves.steps) / slices) * segments;
        const at = min(segments - 1, floor(t)),
          r = t - at,
          a = (row * (segments + 1) + at) * 2,
          b = i * player.curves.stride + j * 2;
        dest.xy[b] = mix(xy[a], xy[a + 2], r) * fit;
        dest.xy[b + 1] = mix(xy[a + 1], xy[a + 3], r) * fit;
      }
    }
    return dest;
  }

  function contourSamples(xs, x) {
    x = clamp(x, 0, 1) * (xs.length - 1);
    const i = floor(x),
      p = x - i,
      a = xs[max(0, i - 1)],
      b = xs[i],
      d = xs[min(i + 1, xs.length - 1)],
      e = xs[min(i + 2, xs.length - 1)];
    return max(0, b + 0.5 * p * (d - a + p * (2 * a - 5 * b + 4 * d - e + p * (3 * (b - d) + e - a))));
  }

  function paperGrid() {
    const [w, h] = player.composition.formats[player.composition.format];
    const wide = player.composition.format === "wide",
      sq = player.composition.format === "square",
      tall = player.composition.format === "story";
    const head = tall ? 181 : sq ? 91 : wide ? 72 : 115,
      side = wide ? 53 : sq ? 67 : 78;
    const hero = tall ? 505 : sq ? 285 : wide ? 268 : 363;
    const label = tall ? 347 : sq ? 164 : wide ? 178 : 225;
    const foot = tall ? 1678 : sq ? 1006 : wide ? 580 : 1251;
    return { w, h, wide, sq, tall, side, head, hero, label, foot };
  }
  function surfaceGrid(grid, data) {
    const { tall, sq, wide } = grid;
    const count = data.people.length;
    let start = tall ? 665 : sq ? 358 : 460;
    let end = tall ? 1367 : sq ? 775 : 976;
    if (count < 4) end += tall ? 128 : sq ? 70 : 117;
    if (!count) end += tall ? 166 : sq ? 125 : 170;
    if (!data.lead.length) start = tall ? 300 : sq ? 158 : 188;
    if (wide) return { cx: 282, cy: 343, w: 483, h: 452 };
    return { cx: 540, cy: (start + end) * 0.5, w: tall ? 926 : 934, h: end - start };
  }
  function motifBox() {
    const box = surfaceGrid(paperGrid(), player.composition.compose());
    return { ...box, S: max(box.w, box.h) * 1.045 };
  }
  function poster(canvas, scale = 2, phase = 0, options = {}) {
    const grid = paperGrid();
    const { w, h, side, head, wide, sq, tall, hero, label, foot } = grid;
    const data = player.composition.compose(),
      { lead, people, rows, year, note, badge } = data;
    const cw = round(w * scale),
      ch = round(h * scale);
    if (canvas.width !== cw || canvas.height !== ch) {
      canvas.width = cw;
      canvas.height = ch;
    }
    const c = canvas.getContext("2d", { alpha: false });
    const stack = player.composition.languages[player.composition.outLang].font
      ? "RecapInter, " + player.composition.languages[player.composition.outLang].font + ", " + textStack
      : textStack;
    const fg = player.composition.cardDark ? "#fafafa" : "#0a0a0a",
      bg = player.composition.cardDark ? "#090909" : "#fafafa",
      dim = player.composition.cardDark ? "#aaa" : "#616161";
    c.setTransform(scale, 0, 0, scale, 0, 0);
    c.globalAlpha = 1;
    c.fillStyle = bg;
    c.fillRect(0, 0, w, h);
    const names = [];
    function font(size, weight, track) {
      c.font = weight + " " + size + "px " + stack;
      if ("letterSpacing" in c) c.letterSpacing = track * size + "px";
    }
    function text(value, x, y, size, weight = 510, align = "left", limit = w - 2 * side, color = fg, track = -0.038) {
      const s = String(value);
      font(size, weight, track);
      const span = c.measureText(s).width;
      if (span > limit) font((size * limit) / span, weight, track);
      c.textAlign = align;
      c.textBaseline = "alphabetic";
      c.fillStyle = color;
      c.fillText(s, x, y);
      if (!options.preview) names.push(s);
    }
    function iconAt(key, x, y, size, color = fg) {
      const shape = logoShapes[key];
      if (!shape) return;
      const [l, t, vw, vh] = shape.box;
      c.save();
      c.translate(x, y);
      c.scale(size / vw, size / vw);
      c.translate(-l - vw * 0.5, -t - vh * 0.5);
      c.fillStyle = color;
      c.fill(shape.path, "evenodd");
      c.restore();
    }
    const logoSize = wide ? 33 : tall ? 44 : sq ? 37 : 41;
    c.save();
    c.translate(side, head - logoSize * 0.89);
    c.scale((logoSize * 1.2) / 44, (logoSize * 1.2) / 44);
    c.fillStyle = fg;
    c.fill(player.composition.mark, "evenodd");
    c.restore();
    text("magpie", side + logoSize * 1.38, head, logoSize, 660, "left", 230, fg, -0.054);
    text(year, w - side, head + 0.5, logoSize * 1.07, 552, "right", 160, fg, -0.06);
    function signatures() {
      if (!people.length) return;
      const n = people.length,
        muted = player.composition.cardDark ? "#b5b5b5" : "#525252";
      if (wide || n === 4) {
        const left = wide ? 567 : side,
          pitch = wide ? 307 : sq ? 501 : 505;
        const fs = wide ? 28 : tall ? 44 : sq ? 38 : 41,
          ls = wide ? 22 : tall ? 34 : sq ? 30 : 32;
        const icon = wide ? 31 : tall ? 55 : sq ? 43 : 47;
        const indent = wide ? 50 : tall ? 87 : sq ? 74 : 82;
        const rowH = wide ? 111 : tall ? 166 : sq ? 120 : 142;
        const baseline = wide ? (lead.length ? 377 : 283) + (n < 3 ? 46 : 0) : tall ? 1489 : sq ? 847 : 1074;
        for (const [i, item] of people.entries()) {
          const row = floor(i / 2),
            col = i % 2;
          const x = left + col * pitch;
          const y = baseline + row * rowH;
          const width = min(pitch - 32, w - side - x) - indent;
          const offset = wide ? 38 : tall ? 59 : sq ? 49 : 54;
          iconAt(item.key, x + icon / 2, y + offset * 0.32, icon);
          text(item.name, x + indent, y, ls, 465, "left", width, muted, -0.012);
          text(item.value, x + indent, y + offset, fs, 539, "left", width, fg, -0.04);
        }
        return;
      }
      const fs = tall ? 44 : sq ? 37 : 40;
      const ls = tall ? 35 : sq ? 31 : 32;
      const glyph = ls * 1.23,
        spacer = 0.35 * ls;
      const widths = people.map((p) => {
        font(fs, 540, -0.043);
        const value = c.measureText(p.value).width;
        font(ls, 470, -0.012);
        const label = c.measureText(p.name).width;
        return { block: max(value, label + (logoShapes[p.key] ? glyph + spacer : 0)), label };
      });
      const gap = n > 3 ? 30 : 45,
        limit = w - side * 1.82;
      const span = sum(widths.map((m) => m.block));
      const ratio = min(1, (limit - gap * (n - 1)) / span);
      const padding = min(145, (limit - ratio * span) / max(1, n - 1));
      let left = (w - ratio * span - (n - 1) * padding) / 2;
      for (const [i, item] of people.entries()) {
        const { block, label } = widths[i],
          x = left + (block * ratio) / 2;
        const y = foot - (tall ? 84 : sq ? 66 : 70);
        const logo = logoShapes[item.key] ? glyph + spacer : 0;
        if (logo) iconAt(item.key, x - ((label + spacer) * ratio) / 2, y, glyph * ratio);
        text(item.name, x + (logo * ratio) / 2, y + ls * ratio * 0.355, ls * ratio, 470, "center", label * ratio + 1, muted, -0.012);
        text(item.value, x, foot, fs * ratio, 540, "center", block * ratio + 2, fg, -0.043);
        left += block * ratio + padding;
      }
    }
    function headline() {
      if (!lead.length) return;
      const only = lead.length === 1,
        fs = (wide ? 83 : tall ? 145 : sq ? 129 : 142) * (only && !sq ? 1.05 : 1);
      const ls = wide ? 24 : tall ? 39 : sq ? 32 : 35,
        lsTrack = -0.016;
      const start = wide ? 568 : side,
        end = w - side;
      const room = end - start,
        clearance = only ? 0 : wide ? 46 : 88;
      const offset = wide ? (people.length === 0 ? 117 : people.length < 3 ? 37 : 0) : 0;
      const size = lead.map((r) => {
        font(fs, 535, -0.052);
        const v = c.measureText(r.n).width;
        font(ls, 477, lsTrack);
        return { v, tag: c.measureText(r.name).width };
      });
      const factor = min(1, (room - clearance) / sum(size.map((m) => m.v)));
      const widths = size.map((m) => max(m.v * factor, min(m.tag, room * 0.44)));
      const shrink = min(1, (room - clearance) / sum(widths));
      const pitch = only ? 0 : room - sum(widths) * shrink;
      let left = only ? (start + end - widths[0] * shrink) / 2 : start;
      for (const [i, r] of lead.entries()) {
        const block = widths[i] * shrink,
          x = left + block * 0.5;
        const tagRoom = min(x - start, end - x) * 2;
        text(r.name, x, label + offset - (only ? 5 : 0), ls, 477, "center", min(block + clearance * 0.4, tagRoom), dim, lsTrack);
        text(r.n, x, hero + offset, fs * factor * shrink, 535, "center", block + 1, fg, -0.052);
        left += block + pitch;
      }
    }
    function art() {
      if (badge) {
        const x = w - side - logoSize * 3.7;
        text(badge, x, head, wide ? 23 : tall ? 31 : 29, 461, "right", x - side - logoSize * 5.8, dim, -0.015);
      }
      headline();
      drawSculpture(c, player.composition.look, surfaceGrid(grid, data), phase, fg);
      signatures();
    }
    function bars(values, x, y, width, height, loop) {
      // Keep each bar's time span identical in all print sizes.
      const bin = values.length > 100 ? 4 : 1;
      const reduced = Math.ceil(values.length / bin);
      const data = Array.from({ length: reduced }, (_, i) => sum(values.slice(i * bin, (i + 1) * bin)));
      const peak = max(1, ...data),
        dx = width / reduced;
      const beat = (((phase * 3) % 1) * 1.45 - 0.22) * reduced;
      c.save();
      c.lineCap = "round";
      c.strokeStyle = fg;
      for (let i = 0; i < reduced; i++) {
        const v = sqrt(data[i] / peak);
        const focus = loop ? smooth(1 - abs(i - beat) / max(2.5, reduced * 0.13)) : 0;
        const len = max(1.5, v * height * 0.43);
        c.lineWidth = min(dx * 0.49, 6) * (1 + 0.65 * focus);
        c.globalAlpha = clamp(v ? 0.46 + 0.54 * v + focus * 0.47 : 0.18 + focus * 0.42);
        c.beginPath();
        const X = x + (i + 0.5) * dx;
        c.moveTo(X, y - len);
        c.lineTo(X, y + len);
        c.stroke();
      }
      c.restore();
    }
    function metricValues(key) {
      if (key === "time") return hourTotal;
      if (favs[key]) return favs[key].series;
      if (key === "cost") return profile.billing.months.map((m) => m.cost);
      if (key === "tokens") return profile.months.map((m) => monthToken(m));
      if (key === "calls" || key === "days") return profile.months.map((m) => m[key]);
      const start = player.values.memoryKeys.includes(key) ? memoryFirst : firstOf[key];
      return book[key].slice(max(0, start));
    }
    function details() {
      if (!rows.length) {
        text(t("Choose what to share"), w / 2, h / 2, wide ? 30 : 38, 470, "center", w * 0.8, dim);
        return;
      }
      const faves = player.composition.statSet === "favorites",
        n = rows.length;
      const base = wide ? 106 : tall ? 327 : sq ? 153 : 209;
      const tail = wide ? 538 : tall ? 1586 : sq ? 956 : 1170;
      const room = tail - base;
      const pitch = min(room / n, wide ? 149 : tall ? 354 : sq ? 235 : 292),
        cy = (base + tail) / 2;
      const sizeScale = wide ? 0.76 : sq ? 0.9 : tall ? 1.08 : 1;
      for (let i = 0; i < n; i++) {
        const row = rows[i],
          key = row.key,
          y = cy + (i - (n - 1) / 2) * pitch;
        const gap = wide ? 0 : faves ? 1 : 0;
        let name = row.name;
        const left = side,
          inner = faves ? left + 59 * sizeScale : left;
        const x = wide ? 653 : faves ? 619 : player.composition.statSet === "usage" ? 634 : 536;
        const graphicW = w - side - x;
        if (faves) iconAt(key, left + 20 * sizeScale, y, 41 * sizeScale);
        if (wide) {
          if (faves) {
            text(name, inner, y - 9, 21, 465, "left", 238, dim, -0.01);
            text(row.value, inner, y + 24, 28, 535, "left", 238, fg, -0.03);
            text(row.info, x - 70, y + 10, 31, 536, "right", 225, fg, -0.047);
          } else {
            text(name, inner, y + 9, 26, 490, "left", 204, dim, -0.02);
            text(row.n, x - 70, y + 14, 43, 536, "right", 282, fg, -0.047);
          }
        } else if (faves) {
          text(name, inner, y - 54 * sizeScale, 28 * sizeScale, 455, "left", x - inner - 31, dim, -0.008);
          text(row.value, inner, y + 8 * sizeScale, 50 * sizeScale, 536, "left", x - inner - 31, fg, -0.038);
          text(row.info, inner, y + 60 * sizeScale, 32 * sizeScale, 490, "left", x - inner - 31, dim, -0.02);
        } else {
          text(name, inner, y - 35 * sizeScale, 31 * sizeScale, 490, "left", x - inner - 30, dim, -0.005);
          text(row.n, inner, y + 56 * sizeScale, (n < 4 ? 93 : 80) * sizeScale, 530, "left", x - inner - 50, fg, -0.056);
        }
        bars(metricValues(key), x, y + gap, graphicW, min(pitch * 0.71, 132 * sizeScale), options.preview);
      }
      if (note) text(note, side, foot, wide ? 18 : sq ? 24 : 26, 455, "left", w - 2 * side, dim, 0.004);
    }
    if (player.composition.printFace === "art") art();
    else details();
    if (!options.preview) canvas.setAttribute("aria-label", data.caption.replaceAll("\n", " · "));
    return names;
  }

  return { contourSamples, poster, motifBox, posterLanding };
}
