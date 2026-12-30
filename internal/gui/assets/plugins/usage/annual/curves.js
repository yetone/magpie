import { TAU, clamp, mix, monoStack, smooth, textStack } from "./common.js";
import { waveformRange } from "./report.js";

export function curves(player) {
  const { PI, abs, cos, max, min, sin } = Math;
  const { N } = player.values;

  /* One stroke per calendar day. All scenes have the same vertex counts,
   so the lines can move between the plot and the cover without a cut. */
  const steps = 30,
    stride = 2 * (steps + 1);
  const U = Array.from({ length: steps + 1 }, (_, j) => j / steps);
  const sw = U.map((t) => sin(t * PI)),
    s3 = U.map((t) => sin(t * PI * 3)),
    cw = U.map((t) => cos(t * TAU));
  const blank = () => ({ xy: new Float32Array(N * stride), op: new Float32Array(N), wt: new Float32Array(N) });
  const copyFrame = (f) => ({ xy: f.xy.slice(), op: f.op.slice(), wt: f.wt.slice() });
  function trace(ctx, frame, ink, weight = 1) {
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    ctx.strokeStyle = ink;
    for (let i = 0, k = 0; i < N; i++) {
      if (frame.op[i] <= 0.002) {
        k += stride;
        continue;
      }
      ctx.globalAlpha = min(1, frame.op[i]);
      ctx.lineWidth = max(0.2, frame.wt[i] * weight);
      ctx.beginPath();
      ctx.moveTo(frame.xy[k++], frame.xy[k++]);
      for (let j = 1; j <= steps; j++) ctx.lineTo(frame.xy[k++], frame.xy[k++]);
      ctx.stroke();
    }
    ctx.globalAlpha = 1;
  }
  function shape(f, d, t = 0, angle = 0, tilt = 0, style = 0, quiet = false) {
    const daily = quiet || !d.days ? null : d;
    const mean = daily ? d.days / N : 0.46;
    const pos = daily ? d.balance : 0;
    const a1 = daily ? d.phase : 0;
    const turn = angle + (style === 1 ? 0.27 : -0.41) + 0.12 * sin(0.49 * t) + 0.22 * a1;
    const twist = tilt - 0.32 + 0.085 * sin(0.38 * t) + pos * 0.12;
    const ct = cos(twist),
      st = sin(twist);
    let k = 0;
    for (let i = 0; i < N; i++) {
      const h = (TAU * i) / N,
        q = daily ? d.spectrum[i] : 0.46,
        local = daily ? d.activity[i] : 0.18;
      const h1 = h + 0.021 * sin(h * 3 - 1.2) + 0.025 * cos(2 * h + 0.24 * t);
      const C = cos(h1),
        S = sin(h1);
      let b = h1 * 0.5 + 0.82 + turn;
      const amp = 97 + (local - 0.18) * 53 + 6 * cos(2 * h1 + t * 0.27),
        freq = 2;
      let r0 = 151 + 7 * cos(3 * h1 + twist) + 15 * (local - 0.17);
      let z0 = (32 + 13 * mean) * sin(h1 * freq + turn) + 6 * cos(h1 * 3 + t * 0.34);
      if (style === 1) {
        b = h1 * 1.5 + 0.31 + turn;
        z0 = 56 * sin(3 * h1 + 0.22 + turn);
        r0 = 146 + 21 * cos(3 * h1 + 0.68);
      }
      const sb = sin(b),
        cb = cos(b);
      const w1 = 16 * sin(h1 * 0.5 + 1 + t * 0.23),
        w2 = 16 * cos(h1 * 0.5 + 0.5 + t * 0.38);
      for (let j = 0; j <= steps; j++) {
        const u = (2 * U[j] - 1) * amp,
          v = w1 * s3[j] + w2 * sw[j];
        const r = r0 + u * cb + v * sb,
          z = u * sb - v * cb + z0;
        const x = r * C,
          y = r * S * 0.745 - z * 0.81;
        f.xy[k++] = x * ct - y * st + 10;
        f.xy[k++] = x * st + y * ct - 12;
      }
      f.op[i] = daily ? (q > 0 ? 0.78 + 0.22 * q : mean < 0.18 ? 0.43 : 0.27) : 0.74;
      f.wt[i] = daily ? (q > 0 ? 1.2 + 1.22 * q : mean < 0.18 ? 1.05 : 0.8) : 1.08;
    }
    return f;
  }
  function lerpFrame(f, a, b, x) {
    for (let i = 0, k = 0; i < N; i++) {
      const l = smooth((x - (0.105 * i) / N) / 0.895);
      f.op[i] = mix(a.op[i], b.op[i], l);
      f.wt[i] = mix(a.wt[i], b.wt[i], l);
      for (let j = 0; j < stride; j++, k++) f.xy[k] = mix(a.xy[k], b.xy[k], l);
    }
  }
  function calendar(f, d, day = -1) {
    const span = { first: 0, n: N };
    let k = 0;
    for (let i = 0; i < N; i++) {
      const a = d.year[i],
        q = d.spectrum[i],
        theta = ((i - span.first) * TAU) / span.n - PI / 2;
      const c = cos(theta),
        s = sin(theta),
        lit = i === day;
      const outer = 207,
        inner = lit ? 105 : q ? 151 - q * 46 : span.month ? 176 : 184;
      for (let j = 0; j <= steps; j++) {
        const r = mix(inner, outer, U[j]) + (lit ? 6 * U[j] : 0);
        f.xy[k++] = r * c;
        f.xy[k++] = r * s;
      }
      f.op[i] = lit ? 1 : q ? 0.65 + q * 0.35 : a.passed ? 0.18 : 0.07;
      if (i < span.first || i >= span.first + span.n) f.op[i] = 0;
      f.wt[i] = span.month ? (lit ? 9 : q ? 7 : 4) : lit ? 3.7 : q ? 2.12 : 1.55;
    }
  }
  function waveform(f, d, head = -1) {
    const span = waveformRange(d);
    let k = 0;
    for (let i = 0; i < N; i++) {
      let x = (span.n > 1 ? clamp((i - span.first) / (span.n - 1)) - 0.5 : 0) * 485;
      let q = d.spectrum[i],
        mid = d.activity[i],
        shape = q ? 4 + 148 * q + 42 * mid : 1.5;
      let delta = abs(i - head),
        pulse = head >= 0 ? max(0, 1 - delta / 10) ** 2 : 0;
      for (let j = 0; j <= steps; j++) {
        f.xy[k++] = x;
        f.xy[k++] = 12 + (U[j] - 0.5) * 2 * shape * (1 + 0.18 * pulse);
      }
      f.wt[i] = q ? clamp(332 / span.n, 1, 5) : 1.15;
      f.op[i] = head >= 0 && i > head ? 0.23 : q ? 0.74 + q * 0.26 : 0.2;
      if (i < span.first || i >= span.first + span.n) f.op[i] = 0;
    }
  }
  function inkText(ctx, ink, text, x, y, size, weight = 500, alpha = 1, align = "center", tabular = false) {
    ctx.fillStyle = ink;
    ctx.globalAlpha = alpha;
    ctx.textAlign = align;
    ctx.textBaseline = "middle";
    ctx.font = weight + " " + size + "px " + (tabular ? monoStack : textStack);
    ctx.fillText(text, x, y);
    ctx.globalAlpha = 1;
  }

  return { steps, stride, inkText, U, calendar, sw, blank, trace, waveform, shape, lerpFrame, copyFrame };
}
