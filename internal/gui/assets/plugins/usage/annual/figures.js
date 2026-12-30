import { TAU, callsText, clamp, compact, fmt, fraction, mix, pad, portion, smooth, sum, textStack } from "./common.js";
import { waveformRange } from "./report.js";

export function figures(player) {
  const { ctx, seriesNames, view } = player;
  const { PI, abs, cos, floor, max, min, pow, round, sin, sqrt } = Math;
  const {
    N,
    activeMonths,
    annualClock,
    book,
    cumCalls,
    dates,
    firstOf,
    groups,
    localClocks,
    mStart,
    memoryFirst,
    milestone,
    mmDay,
    monthName,
    monthToken,
    peakOf,
    profile,
    shortDate,
    stamp,
    total,
    totalsOf,
  } = player.values;

  // Daily figures stay in calendar order. Alternate projections share their path topology.
  let reveal = 1,
    frameAge = 0,
    mergeSmall = false,
    rankLink = null;
  const smallArt = () => player.drawing.cssSize < 420;
  const cLight = (alpha) => (view.dark ? "rgba(248,248,248," + alpha + ")" : "rgba(12,12,12," + alpha + ")");
  function label(s, x, y, sz = 16, w = 500, op = 1, align = "center", mono = false, color = player.drawing.ink) {
    player.curves.inkText(ctx, color, s, x, y, sz, w, op * reveal, align, mono);
  }
  // Fit all populated months, from one receipt to twelve, in the same plot.
  const panelPitch = min(60, 310 / max(1, activeMonths.length - 1));
  const panelY = (m) => -77 + (m - (activeMonths.length - 1) / 2) * panelPitch;
  const panelX = (m) => ((activeMonths.length - 1) / 2 - m) * 3;
  const panelLine = min(29, panelPitch * 0.51);
  const ridgePitch = min(68, 356 / max(1, activeMonths.length - 1));
  const ridgeY = (m) => 24 + (m - (activeMonths.length - 1) / 2) * ridgePitch;
  const flowPitch = min(77, 421 / max(1, activeMonths.length - 1));
  function reel(f) {
    const d = profile,
      months = activeMonths;
    for (let i = 0; i < N; i++) {
      let k = i * player.curves.stride;
      const a = d.year[i],
        r = months.findIndex((m) => m.j === a.month - 1);
      const y = r < 0 ? 0 : panelY(r) + panelLine;
      for (let j = 0; j <= player.curves.steps; j++) {
        f.xy[k++] = r < 0 ? 0 : panelX(r) - 108 + 6 * a.d;
        f.xy[k++] = y + (player.curves.U[j] - 0.5) * (4 + d.spectrum[i] * 31);
      }
      f.wt[i] = 1.9;
      f.op[i] = r < 0 ? 0 : a.calls ? 0.76 : 0.13;
    }
  }
  function renderReceipts() {
    const months = activeMonths,
      n = months.length,
      sel = player.calendar.litMonth(),
      a = smallArt();
    const active = sel >= 0 && activeMonths.some((m) => m.j === sel);
    const highlight = active ? sel : months[n - 1].j;
    const paperInk = view.dark ? "#0d0d0d" : "#f6f6f6";
    for (let i = 0; i < n; i++) {
      let m = months[i],
        on = m.j === highlight;
      const seconds = frameAge - 0.25 - 0.113 * i;
      const entry = view.still ? 1 : clamp(seconds / 0.68);
      if (entry === 0) continue;
      const ease = 1 - (1 - entry) ** 3;
      const x = panelX(i) + (1 - ease) * 95,
        y = panelY(i) - (1 - ease) * 89;
      const last = i === n - 1,
        w = 434 + min(7, 36 / max(1, n - 1)) * i,
        h = last ? 154 : 114;
      const color = on ? paperInk : player.drawing.ink,
        shade = view.dark ? round(18 + 4 * i) : round(205 + (42 * i) / max(1, n - 1));
      const bg = on ? player.drawing.ink : "rgb(" + shade + "," + shade + "," + shade + ")";
      ctx.save();
      ctx.translate(x, y);
      ctx.rotate(-0.034 + (1 - ease) * 0.25);
      ctx.scale(0.885 + 0.115 * ease, 0.885 + 0.115 * ease);
      ctx.beginPath();
      // The system WebKit on macOS 12 has arcTo but no roundRect.
      const left = -w / 2, right = w / 2;
      ctx.moveTo(left + 11, 0);
      ctx.arcTo(right, 0, right, h, 11);
      ctx.arcTo(right, h, left, h, 11);
      ctx.arcTo(left, h, left, 0, 11);
      ctx.arcTo(left, 0, right, 0, 11);
      ctx.closePath();
      ctx.fillStyle = bg;
      ctx.strokeStyle = on ? player.drawing.ink : cLight(0.37);
      ctx.globalAlpha = ease;
      ctx.fill();
      ctx.lineWidth = 1;
      ctx.stroke();
      ctx.globalAlpha = 1;
      const font = min(a ? 24 : 21, panelPitch * 0.65);
      ctx.letterSpacing = "-.65px";
      player.curves.inkText(ctx, color, monthName(m.j), -w * 0.5 + 23, panelLine, font, 590, ease, "left");
      player.curves.inkText(ctx, color, fmt(m.calls), w * 0.5 - 24, panelLine, font + 1, 615, ease, "right");
      ctx.letterSpacing = "0px";
      for (const d of m.list) {
        const factor = profile.spectrum[d.i];
        const xx = -103 + (d.d - 1) * 6;
        const hh = 3 + factor * min(31, panelPitch * 0.66);
        ctx.globalAlpha = (factor ? 0.83 : 0.21) * ease;
        ctx.fillStyle = color;
        ctx.fillRect(xx, panelLine - hh / 2, 3.2, hh);
      }
      ctx.globalAlpha = 1;
      if (last) {
        ctx.setLineDash([4, 5]);
        ctx.strokeStyle = color;
        ctx.globalAlpha = 0.34;
        ctx.beginPath();
        ctx.moveTo(-w / 2 + 22, 61);
        ctx.lineTo(w / 2 - 22, 61);
        ctx.stroke();
        ctx.globalAlpha = 1;
        ctx.setLineDash([]);
        const blocks = [
          [m.days, t("Active days")],
          [compact(monthToken(m)), t("Tokens")],
          [m.modelsN, t("Model IDs")],
        ];
        for (let j = 0; j < 3; j++) {
          const xx = -w * 0.5 + 23 + j * 147;
          player.curves.inkText(ctx, color, String(blocks[j][0]), xx, 96, a ? 26 : 23, 590, ease, "left");
          player.curves.inkText(ctx, color, blocks[j][1], xx, 126, a ? 18 : 16, 500, ease * 0.71, "left");
        }
      }
      ctx.restore();
    }
  }
  function dial(f, head = -1) {
    player.curves.calendar(f, profile, view.focusDay);
    for (let i = 0; i < N; i++) {
      const active = profile.year[i].calls > 0;
      const q = head < 0 ? 1 : smooth((head - i + 8) / 15);
      const gap = head < 0 ? 0 : max(0, 1 - abs(head - i) / 18);
      f.op[i] *= 0.19 + 0.81 * q;
      f.wt[i] *= 1 + 0.4 * gap;
      if (head >= 0 && active) {
        for (let j = 0; j <= player.curves.steps; j++) {
          const k = i * player.curves.stride + j * 2;
          const gain = 1 + (0.08 * gap + 0.16 * (1 - q)) * (1 - player.curves.U[j]);
          f.xy[k] *= gain;
          f.xy[k + 1] *= gain;
        }
      }
    }
  }
  function dialLabels(head) {
    const d = profile,
      sm = smallArt();
    for (let m = 0; m < 12; m++) {
      const a = ((mStart[m] + mStart[m + 1]) / 2 / N) * TAU - PI / 2;
      const on = m === player.calendar.litMonth();
      label(pad(m + 1), 235 * cos(a), 235 * sin(a), sm ? 23 : 16, 520, on ? 1 : 0.63, "center", true);
      const edge = (mStart[m] / N) * TAU - PI / 2;
      player.drawing.guide(211 * cos(edge), 211 * sin(edge), 7 * cos(edge), 7 * sin(edge), 0.53 * reveal);
    }
    const a1 = (d.runStart / N) * TAU - PI / 2,
      a2 = ((d.runEnd + 1) / N) * TAU - PI / 2;
    const pos = view.still ? 1 : smooth((frameAge - 0.79) / 1.08);
    const end = mix(a1, a2, pos);
    ctx.lineWidth = 3.25;
    ctx.strokeStyle = player.drawing.ink;
    ctx.globalAlpha = reveal;
    ctx.beginPath();
    ctx.arc(0, 0, 217, a1, end);
    ctx.stroke();
    for (const a of [a1, end]) {
      ctx.beginPath();
      ctx.arc(217 * cos(a), 217 * sin(a), 4, 0, TAU);
      ctx.fillStyle = player.drawing.ink;
      ctx.fill();
    }
    ctx.globalAlpha = 1;
    const active = view.focusDay >= 0;
    const stat = active ? (d.year[view.focusDay].calls ? fmt(d.year[view.focusDay].calls) : "—") : String(round(d.longest * pos));
    const title = active ? shortDate(view.focusDay) : t("Longest streak");
    const range = active
      ? view.focusDay > d.end
        ? t("No records")
        : d.year[view.focusDay].calls
          ? t("Model calls")
          : t("No records")
      : stamp(d.runStart) + " – " + stamp(d.runEnd);
    label(title, 0, -43, sm ? 19 : 16, 500, 0.7);
    ctx.letterSpacing = "-2.8px";
    label(stat, 0, 3, active && stat.length > 4 ? 43 : 59, 565);
    ctx.letterSpacing = "0px";
    label(range, 0, 52, sm ? 20 : 17, 475, 0.77);
  }
  function waveLabels() {
    const d = profile,
      span = waveformRange(d),
      sm = smallArt();
    const chosen = player.sound.playhead >= 0 ? min(d.end, floor(player.sound.playhead)) : view.focusDay >= 0 ? view.focusDay : d.peak;
    const at = (i) => (span.n > 1 ? (i - span.first) / (span.n - 1) - 0.5 : 0) * 485;
    const cx = at(chosen),
      cy = targetLineTop(chosen);
    for (let m = span.startMonth; m < 12 && mStart[m] <= span.last; m++) {
      const x = at(mStart[m]),
        on = dates[chosen].month === m + 1;
      player.drawing.guide(x, 199, 0, 7, 0.4 * reveal);
      label(pad(m + 1), x, 229, sm ? 21 : 16, 500, on ? 1 : 0.65, "center", true);
    }
    player.drawing.guide(cx, -198, 0, max(0, cy + 187), 0.55 * reveal);
    ctx.beginPath();
    ctx.arc(cx, cy - 8, 4.2, 0, TAU);
    ctx.fillStyle = player.drawing.ink;
    ctx.globalAlpha = reveal;
    ctx.fill();
    ctx.globalAlpha = 1;
    if (player.sound.playhead >= 0) {
      const progress = fmt(cumCalls[chosen]);
      label(stamp(chosen), -240, -224, sm ? 22 : 17, 520, 1, "left", true);
      label(t("Cumulative calls") + "  " + progress, 240, -224, sm ? 22 : 18, 560, 1, "right");
      player.drawing.guide(cx, cy + 4, 0, 2 * (12 - cy), 0.69);
    } else {
      label(
        stamp(chosen) + "  ·  " + (d.year[chosen].calls ? callsText(d.year[chosen].calls) : t("No records")),
        clamp(cx, -164, 164),
        -224,
        sm ? 23 : 18,
        540,
        1
      );
      if (view.focusDay < 0 && mmDay >= 0 && at(mmDay) > -115 && mmDay !== chosen) {
        const x = at(mmDay),
          yy = targetLineTop(mmDay) - 6;
        player.drawing.guide(x, yy, 0, -25, 0.53);
        player.drawing.guide(x, yy - 25, -31, 0, 0.53);
        label(compact(milestone), x - 41, yy - 26, sm ? 19 : 14, 485, 0.77, "right");
      }
    }
  }
  function targetLineTop(i) {
    return (
      12 -
      (profile.year[i].calls
        ? (4 + 148 * profile.spectrum[i] + 42 * profile.activity[i]) *
          (player.sound.playhead >= 0 ? 1 + 0.18 * (1 - abs(i - player.sound.playhead) / 10) ** 2 : 1)
        : 1.5)
    );
  }
  const tokenRanges = [false, true].map((flag) => {
    const monthly = activeMonths.map((m) =>
      m.list
        .filter((v) => v.passed)
        .map((v) => {
          const a = profile.sums[v.i];
          return a[0] + a[1] + (flag ? a[2] + a[3] : 0);
        })
    );
    const maxValue = max(1, ...monthly.flat());
    return monthly.map((xs) => xs.map((a) => sqrt(a / maxValue)));
  });
  function ridges(f, t) {
    const rows = tokenRanges[+view.withCache],
      m = rows.length;
    let k = 0;
    for (let n = 0; n < N; n++) {
      const col = (n / N) * m,
        row = floor(col),
        u = col - row;
      const a = rows[row],
        vmax = activeMonths[row].j === player.calendar.litMonth(),
        hint = player.calendar.litMonth() >= 0 && !vmax;
      const level = ridgeY(row) - 9 + u * min(25, ridgePitch * 0.44);
      const wave = view.still ? 0 : sin(t * 0.7 + u * 1.5 + row);
      for (let j = 0; j <= player.curves.steps; j++) {
        const x = player.curves.U[j];
        const q = player.print.contourSamples(a, clamp(x + 0.011 * (u - 0.5)));
        const h = (min(45, ridgePitch * 0.73) + 3.5 * wave) * q ** 0.76 * (0.61 + 0.39 * sin(0.25 + u * PI * 0.87));
        f.xy[k++] = -190 + x * 329 + 14 * (1 - u) + 3 * wave;
        f.xy[k++] = level + 6 * x - h - 5 * sin(x * PI + u) * q;
      }
      const edge = n === 0 || floor(((n - 1) * m) / N) !== row;
      f.op[n] = (edge ? 1 : 0.17 + 0.4 * pow(cos(u * PI), 4) + 0.085 * sin(row * 2 + u + t)) * (hint ? 0.56 : 1);
      f.wt[n] = edge ? 1.5 : 0.53;
    }
  }
  function ridgeLabels() {
    for (let i = 0; i < activeMonths.length; i++) {
      const m = activeMonths[i],
        y = ridgeY(i),
        active = m.j === player.calendar.litMonth(),
        op = player.calendar.litMonth() < 0 || active ? 1 : 0.48;
      label(pad(m.j + 1), -239, y, smallArt() ? 22 : 17, 530, 0.73 * op, "left", true);
      ctx.letterSpacing = "-.55px";
      label(compact(monthToken(m)), 251, y, smallArt() ? 22 : 17, 535, op, "right");
      ctx.letterSpacing = "0px";
    }
    label(t("Calendar month"), -236, -218, smallArt() ? 19 : 15, 500, 0.62, "left");
    label(t("Tokens"), 250, -218, smallArt() ? 20 : 15, 500, 0.62, "right");
    player.drawing.guide(-242, -193, 490, 0, 0.2 * reveal);
  }
  let flowCache = new Map();
  function flowPaths() {
    const key = view.kind + view.withCache;
    if (flowCache.has(key)) return flowCache.get(key);
    const members = groups();
    const boxes = [];
    for (let i = 0; i < activeMonths.length; i++) {
      const m = activeMonths[i];
      members.forEach((r, j) => {
        const v = r.byMonth[m.j];
        if (v > 0) boxes.push({ i, j, m: m.j, v, num: 1, share: v / total() });
      });
    }
    // Keep a visible line for small contributions. All other strokes follow volume.
    let spare = N - boxes.length;
    let exact = 0,
      last = 0;
    for (const b of boxes) {
      exact += b.share * spare;
      b.num += round(exact) - last;
      last = round(exact);
    }
    const sourceTotals = activeMonths.map((m, i) => sum(boxes.filter((b) => b.i === i).map((b) => b.num)));
    const targetTotals = members.map((m, j) => sum(boxes.filter((b) => b.j === j).map((b) => b.num)));
    const from = sourceTotals.map(() => 0),
      to = targetTotals.map(() => 0);
    const links = [];
    for (const b of boxes) {
      const f = sourceTotals[b.i],
        g = targetTotals[b.j];
      for (let n = 0; n < b.num; n++) {
        const a = (from[b.i]++ + 0.5) / f,
          z = (to[b.j]++ + 0.5) / g;
        const y1 = (b.i - (activeMonths.length - 1) / 2) * flowPitch + (a - 0.5) * min(flowPitch * 0.83, 4 + 0.25 * f);
        const y2 = (b.j - (members.length - 1) / 2) * 77 + (z - 0.5) * min(64, 4 + 0.25 * g);
        links.push({ ...b, y1, y2, a, z });
      }
    }
    flowCache.set(key, links);
    return links;
  }
  function weave(f, t) {
    const paths = (rankLink = flowPaths());
    let k = 0;
    for (let n = 0; n < N; n++) {
      const b = paths[n] || paths.at(-1);
      if (!b) {
        f.op[n] = 0;
        k += player.curves.stride;
        continue;
      }
      const on = view.focusBand >= 0 ? b.j === view.focusBand : player.calendar.litMonth() >= 0 ? b.m === player.calendar.litMonth() : true;
      for (let j = 0; j <= player.curves.steps; j++) {
        let w = player.curves.U[j];
        f.xy[k++] = -196 + 217 * w;
        f.xy[k++] = mix(b.y1, b.y2, smooth(w)) + player.curves.sw[j] * (7 * sin(4 * b.a + w * PI + 0.56 * t) + 5 * cos(b.z * PI + w * 3 + b.j));
      }
      f.wt[n] = b.num <= 2 ? 1.75 : 1.03;
      f.op[n] = on ? (b.num <= 3 ? 0.85 : 0.29 + 0.48 * (1 - 0.08 * b.j) + 0.14 * cos(1.5 * t + b.z * 5)) : 0.055;
    }
  }
  function flowLabels() {
    const list = groups();
    activeMonths.forEach((m, i) => {
      const y = (i - (activeMonths.length - 1) * 0.5) * flowPitch;
      label(
        pad(m.j + 1),
        -248,
        y,
        smallArt() ? 21 : 17,
        490,
        player.calendar.litMonth() < 0 || player.calendar.litMonth() === m.j ? 0.8 : 0.42,
        "left",
        true
      );
    });
    for (let j = 0; j < list.length; j++) {
      const r = list[j],
        y = (j - (list.length - 1) * 0.5) * 77;
      const on = player.calendar.railPick >= 0 || player.calendar.hoverPanel >= 0;
      const alpha = (view.focusBand < 0 || view.focusBand === j) && (!on || r.byMonth[player.calendar.litMonth()]) ? 1 : 0.36;
      let font = smallArt() ? 25 : 20;
      ctx.font = "550 " + font + "px " + textStack;
      font *= min(1, 229 / ctx.measureText(r.name).width);
      label(r.name, 39, y - 13, font, 550, alpha, "left");
      const q = on ? r.byMonth[player.calendar.litMonth()] : r.n,
        b = on ? monthToken(profile.months[player.calendar.litMonth()]) : total();
      label(b && q ? fraction(q, b) + "  ·  " + compact(q) : "—", 39, y + 14, smallArt() ? 20 : 16, 485, alpha * 0.72, "left");
    }
  }

  // The identical clock is used on stage, in the social card and in the video.
  const hourRad = (h) => (TAU * h) / 24 - PI / 2;
  function clockFrame(f, clock, phase = 0, selected = -1, flat = 1, anim = 1) {
    const peak = max(...clock.hours);
    let k = 0;
    for (let i = 0; i < N; i++) {
      const h = floor(i / 15) % 24,
        u = ((i % 15) + 0.5) / 15;
      const v = clock.hours[h] / peak;
      const lit = (24 + h - clock.best) % 24 < 3;
      const B = hourRad(h + 0.035 + 0.93 * u);
      const wave = sin(B * 3 + phase * 2),
        amp = cos(B * 4 - phase);
      const flash = max(0, cos(B + PI / 2 - phase)) ** 18;
      const start = 120 + 2 * wave;
      const outer = 131 + 84 * v;
      const fillet = sin(u * PI);
      for (let j = 0; j <= player.curves.steps; j++) {
        const r = mix(start, outer, player.curves.U[j]);
        const tilt = sin(PI * player.curves.U[j]) * (0.13 + 0.043 * wave + 0.042 * amp + 0.079 * anim * sin(phase * 2) * sin(B * 2 - phase));
        const a = B + tilt + 0.08 * (1 - player.curves.U[j]);
        f.xy[k++] = r * cos(a);
        f.xy[k++] = r * sin(a) * flat;
      }
      f.op[i] = i >= 360 ? 0 : selected === h ? 1 : lit ? 0.83 + 0.16 * fillet : 0.23 + 0.29 * fillet + 0.065 * wave + anim * flash * 0.34;
      f.wt[i] = selected === h ? 2.65 : lit ? 1.85 : 1.14 + 0.38 * fillet + 0.35 * flash * anim;
    }
    return f;
  }
  function clockRim(c, fg, clock, phase, flat, selected = -1, isPrint = false, alpha = 1, anim = 1) {
    c.save();
    c.strokeStyle = c.fillStyle = fg;
    c.lineCap = "round";
    if ("letterSpacing" in c) c.letterSpacing = "0px";
    const point = (h, r) => [r * cos(hourRad(h)), r * flat * sin(hourRad(h))];
    function line(a, b, width, op) {
      c.lineWidth = width;
      c.globalAlpha = op * alpha;
      c.beginPath();
      c.moveTo(...a);
      c.lineTo(...b);
      c.stroke();
    }
    function arc(r, h, t, w, a) {
      c.beginPath();
      c.lineWidth = w;
      c.globalAlpha = a * alpha;
      c.ellipse(0, 0, r, r * flat, 0, h, t);
      c.stroke();
    }
    arc(111, 0, TAU, 0.65, 0.28);
    arc(224, 0, TAU, 0.6, 0.26);
    arc(224, hourRad(clock.best), hourRad(clock.best + 3), 2.95, 1);
    for (let h = 0; h < 24; h++) {
      let a = hourRad(h),
        lit = (h + 24 - clock.best) % 24 < 3;
      line(point(h, 220), point(h, h % 3 === 0 ? 235 : 229), h % 3 === 0 ? 1.2 : 0.82, lit ? 0.99 : 0.52);
      if (h % 3 === 0) {
        const [x, y] = point(h, 251);
        c.textAlign = "center";
        c.textBaseline = "middle";
        c.font = "540 " + (isPrint ? 14.75 : smallArt() ? 18 : 15) + "px " + textStack;
        c.globalAlpha = (lit ? 1 : 0.71) * alpha;
        c.fillText(pad(h), x, y + 0.5);
      }
      const v = clock.hours[h] / max(...clock.hours);
      const r = 131 + 84 * v;
      arc(r, hourRad(h + 0.05), hourRad(h + 0.95), selected === h ? 2.8 : lit ? 2 : 1.1, selected === h || lit ? 1 : 0.55);
    }
    for (let h of [clock.best, clock.best + 3]) {
      const [x, y] = point(h, 224);
      c.globalAlpha = alpha;
      c.beginPath();
      c.arc(x, y, 3.6, 0, TAU);
      c.fill();
    }
    if (selected >= 0) {
      arc(113, hourRad(selected + 0.025), hourRad(selected + 0.975), 3, 1);
    }
    if (anim) {
      const h = ((phase / TAU) % 1) * 24;
      const a = (cos(phase * 2) * 0.08 + 0.65) * anim;
      line(point(h, 112), point(h, 219), 1.32, a);
      const [x, y] = point(h, 112);
      c.globalAlpha = 0.94 * alpha * anim;
      c.beginPath();
      c.arc(x, y, 2.85, 0, TAU);
      c.fill();
      const [X, Y] = point(h, 224);
      c.beginPath();
      c.arc(X, Y, 2.4, 0, TAU);
      c.fill();
    }
    c.restore();
  }
  function selectedClock() {
    const m = player.calendar.railPick >= 0 ? localClocks[player.calendar.railPick] : null;
    return m || annualClock;
  }
  function stageClock(f, t) {
    clockFrame(f, selectedClock(), view.still ? 0 : t * 0.54, player.activity.focusHour, 1, !view.still);
  }
  function clockLabels(time) {
    const d = selectedClock(),
      h = player.activity.focusHour < 0 ? d.peak : player.activity.focusHour;
    clockRim(ctx, player.drawing.ink, d, view.still ? 0 : time * 0.54, 1, player.activity.focusHour, false, reveal, !view.still);
    let name = player.activity.focusHour < 0 ? t("Peak hour") : t("Share");
    if (player.calendar.railPick >= 0 && localClocks[player.calendar.railPick]) name = monthName(player.calendar.railPick) + " · " + name;
    label(name, 0, -44, smallArt() ? 18 : 15, 490, 0.65);
    label(pad(h) + ":00", 0, -2, smallArt() ? 47 : 43, 590, 1);
    label(portion(d.hours[h] / d.total), 0, 41, smallArt() ? 23 : 19, 490, 0.8);
  }
  const plotX = (i, first) => -237 + (474 * (i - first)) / max(1, profile.end - first);
  const toolY = (j) => -100 + 157 * j;
  const isIncluded = (k, i) => firstOf[k] >= 0 && i >= firstOf[k] && i <= profile.end;
  function barsFor(f, k, base, height) {
    const high = book[k][peakOf[k]] || 1;
    let o = 0;
    for (let i = 0; i < N; i++) {
      const x = plotX(max(i, player.activity.toolFirst), player.activity.toolFirst),
        v = book[k][i] / high;
      const on = isIncluded(k, i) && book[k][i] > 0;
      const level = on ? 2 + v * (height - 2) : 0;
      const bright = view.focusDay === i || (view.focusDay < 0 && peakOf[k] === i);
      for (let j = 0; j <= player.curves.steps; j++) {
        f.xy[o++] = x;
        f.xy[o++] = base - level * player.curves.U[j];
      }
      const marked = player.calendar.railPick >= 0 && dates[i].month !== player.calendar.railPick + 1;
      f.wt[i] = bright ? 2.4 : 1.13;
      f.op[i] = !on ? 0 : marked ? 0.16 : bright ? 1 : clamp((player.activity.logKey === k ? 0.68 : 0.46) + 0.38 * sqrt(v));
    }
  }
  const extraBars = [player.curves.blank(), player.curves.blank()];
  function writeTools(f) {
    barsFor(f, "tool", toolY(0), 92);
  }
  function toolLabels() {
    const a = smallArt(),
      from = player.activity.toolFirst,
      sel = view.focusDay >= from ? view.focusDay : -1;
    for (let j = 0; j < 3; j++) {
      const k = player.activity.toolKeys[j],
        y = toolY(j),
        peak = peakOf[k],
        start = firstOf[k];
      const pos = sel < 0 ? peak : sel;
      const value = firstOf[k] < 0 || pos < firstOf[k] ? "—" : fmt(book[k][pos]);
      const x = plotX(pos, from);
      const op = k === player.activity.logKey ? 1 : 0.77;
      const left = seriesNames[k];
      label(left, -237, y - 118, a ? 20 : 17, 530, op, "left");
      label(fmt(totalsOf[k]), -72, y - 119, a ? 23 : 20, 590, 1, "left");
      if (start >= 0) label(stamp(pos) + "   " + value, 237, y - 118, a ? 17 : 15, 495, 0.72, "right");
      player.drawing.guide(-238, y + 3, 476, 0, 0.2 * reveal);
      if (j !== 0) {
        const f = extraBars[j - 1];
        barsFor(f, k, y, 92);
        const q = view.still || mergeSmall ? 1 : smooth((frameAge - 0.5 - 0.095 * j) / 0.58);
        ctx.save();
        ctx.translate(0, y);
        ctx.scale(1, max(q, 0.001));
        ctx.translate(0, -y);
        for (let n = 0; n < N; n++) f.op[n] *= reveal;
        player.curves.trace(ctx, f, player.drawing.ink, smallArt() ? 1.08 : 1);
        ctx.restore();
      }
      if (sel >= 0) player.drawing.guide(x, y - 95, 0, 97, 0.6 * reveal);
      if (pos >= start && book[k][pos] > 0) {
        ctx.fillStyle = player.drawing.ink;
        ctx.globalAlpha = reveal;
        ctx.beginPath();
        ctx.arc(x, y - 2 - (book[k][pos] / book[k][peak]) * 90, 3.75, 0, TAU);
        ctx.fill();
        ctx.globalAlpha = 1;
      }
      if (j === 1 && start > from && plotX(start, from) > -118) {
        const X = plotX(start, from);
        player.drawing.guide(X, y, 0, -28, 0.5 * reveal);
        label(stamp(start), X - 7, y - 23, a ? 17 : 13, 510, 0.72, "right");
      }
    }
    let last = -300;
    for (let j = dates[from]?.month - 1; j < 12 && mStart[j] <= profile.end; j++) {
      const x = plotX(max(mStart[j], from), from);
      if (x - last < 42) continue;
      label(pad(j + 1), x, 245, a ? 18 : 14, 500, 0.64);
      last = x;
    }
  }
  const [above, below] = player.values.memoryKeys;
  const memRange = profile.end - memoryFirst + 1;
  const memX = (i) => -235 + ((i - memoryFirst + 0.5) * 470) / memRange;
  function memoryBars(f) {
    let n = 0;
    const a = book[above][peakOf[above]] || 1,
      b = book[below][peakOf[below]] || 1;
    for (let i = 0; i < N; i++) {
      const yes = i >= memoryFirst && i <= profile.end;
      const x = memX(clamp(i, memoryFirst, profile.end));
      const top = -8 - (133 * (book[above][i] || 0)) / a;
      const bottom = 8 + (133 * (book[below][i] || 0)) / b;
      for (let j = 0; j <= player.curves.steps; j++) {
        f.xy[n++] = x;
        f.xy[n++] = mix(top, bottom, player.curves.U[j]);
      }
      f.op[i] = yes ? (player.calendar.railPick < 0 || dates[i].month === player.calendar.railPick + 1 ? 0.97 : 0.22) : 0;
      f.wt[i] = yes ? clamp((470 / memRange) * 0.67, 1, 34) : 0.3;
    }
  }
  function memoryLabels() {
    // A separate scale above and below the baseline, with the high of each marked.
    const small = smallArt(),
      i = view.focusDay >= memoryFirst ? view.focusDay : -1;
    ctx.save();
    ctx.fillStyle = player.drawing.paper;
    ctx.globalAlpha = 0.53 * reveal;
    ctx.fillRect(-247, 0, 494, 169);
    ctx.globalAlpha = reveal;
    ctx.fillRect(-247, -12.5, 494, 25);
    ctx.globalAlpha = 1;
    for (let j = 0; j < memRange; j++) {
      const idx = j + memoryFirst,
        x = memX(idx);
      const mark = idx === i;
      if (mark) {
        ctx.fillStyle = player.drawing.ink;
        ctx.globalAlpha = 0.13 * reveal;
        ctx.fillRect(x - 6.4, -165, 12.8, 330);
        ctx.globalAlpha = 1;
      }
      player.drawing.guide(x, -2.7, 0, 5.4, (mark ? 0.99 : 0.37) * reveal);
    }
    for (const [k, sign] of [
      [above, -1],
      [below, 1],
    ]) {
      const n = max(memoryFirst, peakOf[k]),
        value = i < 0 ? n : i,
        qty = book[k][value];
      const y = sign * (9 + (qty / (book[k][n] || 1)) * 133);
      const x = memX(value);
      label(seriesNames[k], -229, sign * 178, small ? 20 : 17, 505, 0.79, "left");
      label(fmt(totalsOf[k]), -229, sign * 207, small ? 24 : 22, 585, 1, "left");
      label(stamp(value) + "   " + fmt(qty), 232, sign * 207, small ? 17 : 15, 520, 0.71, "right");
      if (qty > 0) {
        ctx.fillStyle = player.drawing.ink;
        ctx.globalAlpha = reveal;
        ctx.beginPath();
        ctx.arc(x, y + sign * 12, 3.75, 0, TAU);
        ctx.fill();
      }
    }
    const ticks = min(6, memRange);
    for (let j = 0; j < ticks; j++) {
      const i = memoryFirst + round((j * (memRange - 1)) / max(1, ticks - 1));
      label(stamp(i), memX(i), 0, small ? 16 : 14, 530, 0.94, i === memoryFirst ? "left" : i === profile.end ? "right" : "center");
    }
    ctx.restore();
  }
  function activityHit(x, y) {
    if (view.page === "habits") {
      const r = Math.hypot(x, y);
      player.activity.focusHour = r > 94 && r < 270 ? floor((((Math.atan2(y, x) + TAU + PI / 2) % TAU) * 24) / TAU) : -1;
      return;
    }
    const from = view.page === "tools" ? player.activity.toolFirst : memoryFirst;
    const v = view.page === "tools" ? round(mix(from, profile.end, (x + 237) / 474)) : floor(((x + 235) / 470) * memRange) + from;
    view.focusDay = abs(x) <= 241 && abs(y) < 226 ? clamp(v, from, profile.end) : -1;
  }

  return {
    get mergeSmall() {
      return mergeSmall;
    },
    set mergeSmall(value) {
      mergeSmall = value;
    },
    get frameAge() {
      return frameAge;
    },
    set frameAge(value) {
      frameAge = value;
    },
    writeTools,
    memoryBars,
    stageClock,
    reel,
    dial,
    ridges,
    weave,
    renderReceipts,
    get reveal() {
      return reveal;
    },
    set reveal(value) {
      reveal = value;
    },
    dialLabels,
    waveLabels,
    ridgeLabels,
    flowLabels,
    toolLabels,
    memoryLabels,
    clockLabels,
    panelY,
    panelPitch,
    ridgeY,
    ridgePitch,
    flowPitch,
    activityHit,
  };
}
