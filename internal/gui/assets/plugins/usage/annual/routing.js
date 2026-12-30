import { clamp, mix, smooth, textStack } from "./common.js";

// Never turn a costly day into a zero or round before summing. The
// server priced the same gateway calls twice, cache included, so the
// player's choice of token count has no effect on either amount.
export function routeTotals(rows) {
  const total = { calls: 0, unpriced: 0, cost: 0, alone: 0 };
  for (const row of rows) {
    if (!row) continue;
    total.calls += row.calls;
    total.unpriced += row.unpriced || 0;
    total.cost += row.cost;
    total.alone += row.alone;
  }
  total.net = total.alone - total.cost;
  return total;
}

export function routingFor(raw) {
  const days = raw.daily.map((_, i) => raw.routing?.[i]);
  const result = routeTotals(days);
  const first = days.findIndex((day) => day?.calls);
  const last = days.reduce((end, day, i) => (day?.calls ? i : end), -1);
  const show = !raw.partial && result.calls > 0 && result.net >= 0.01 && result.alone > 0 && result.cost >= 0;
  return { ...result, days, first, last, show };
}

export function dollars(value, lang = locale) {
  const de = lang === "de";
  const digits = { minimumFractionDigits: 2, maximumFractionDigits: 2 };
  const n = Math.abs(value).toLocaleString(de ? "de-DE" : "en-US", digits);
  return (value <= -0.005 ? "−" : "") + (de ? n + " $" : "$" + n);
}

export function savedPercent(result, lang = locale) {
  const pct = (100 * result.net) / result.alone;
  if (pct < 0.01) return lang === "de" ? "<0,01%" : "<0.01%";
  if (pct > 99.995 && pct < 100) return lang === "de" ? ">99,99%" : ">99.99%";
  return pct.toLocaleString(lang, { maximumFractionDigits: 2 }) + "%";
}

// A stack of fine lines follows the running balance. The front edge is
// zero and the far edge the net savings at each day's close. The selected
// point always reads the original total, even on a downwards section.
export function routingChart(player) {
  const { ctx, view } = player;
  const { profile, stamp } = player.values;
  const { first, last, days, cost, alone } = profile.routing;
  const { steps, stride, U } = player.curves;
  const count = last - first + 1;
  const balance = [0];
  for (let i = first; i <= last; i++) {
    const d = days[i];
    balance.push(balance[balance.length - 1] + (d ? d.alone - d.cost : 0));
  }
  const min = Math.min(...balance),
    range = Math.max(...balance) - min;
  const height = (v) => ((v - min) * 190) / range;
  const x = (u, z) => -238 + 420 * u + 56 * z;
  const y = (v, z) => 74 - mix(height(0), height(v), z) - 53 * z;
  const dayAt = (x) => first + clamp(Math.round(((x + 182) * count) / 420) - 1, 0, count - 1);
  let currentDay = last;
  function draw(f, cursor) {
    const { frameAge } = player.figures;
    const reading = Math.floor(clamp(cursor) * (count - 1));
    currentDay = view.focusDay >= 0 ? view.focusDay : first + reading;
    if (view.focusDay < 0 && player.calendar.railPick >= 0) {
      const month = profile.months[player.calendar.railPick];
      if (month.routing.calls) currentDay = Math.min(last, month.list[month.list.length - 1].i);
    }
    player.calendar.railAuto = profile.year[currentDay].month - 1;
    // Twelve connected strokes per contour fit every day of a leap
    // year at native resolution and share the other chapters' morph.
    const rows = 30;
    for (let i = 0; i < f.op.length; i++) {
      if (i >= rows * 12) {
        f.op[i] = 0;
        continue;
      }
      const z = Math.floor(i / 12) / (rows - 1),
        edge = z === 1,
        lift = view.still ? 1 : smooth((frameAge - z * 0.42) / 1.12);
      let k = i * stride;
      for (let j = 0; j <= steps; j++) {
        const u = ((i % 12) + U[j]) / 12;
        const p = u * count,
          left = Math.min(count - 1, Math.floor(p));
        const v = mix(balance[left], balance[left + 1], p - left);
        f.xy[k++] = x(u, z);
        f.xy[k++] = y(v * lift, z);
      }
      f.wt[i] = edge ? 2.35 : 1.02;
      f.op[i] = edge ? 1 : 0.19 + 0.58 * z;
    }
  }

  function labels() {
    const S = player.drawing.cssSize < 420 ? 22 : 18;
    const text = (s, x, y, size, align, alpha = 1, limit = 225) => {
      ctx.fillStyle = player.drawing.ink;
      ctx.font = "510 " + size + "px " + textStack;
      ctx.textAlign = align;
      ctx.textBaseline = "middle";
      ctx.globalAlpha = player.figures.reveal * alpha;
      ctx.fillText(s, x, y, limit);
    };
    const idx = currentDay - first + 1,
      v = balance[idx],
      X = x(idx / count, 1),
      Y = y(v, 1);
    ctx.save();
    text(t("Cumulative savings"), -238, -219, S, "left", 0.72);
    text(stamp(currentDay) + "   " + dollars(v), 238, -219, S + 3, "right", 1, 245);
    ctx.strokeStyle = ctx.fillStyle = player.drawing.ink;
    ctx.lineWidth = 1;
    ctx.setLineDash([3, 4]);
    ctx.globalAlpha = player.figures.reveal * 0.45;
    ctx.beginPath();
    ctx.moveTo(X, -191);
    ctx.lineTo(X, Y);
    ctx.stroke();
    ctx.setLineDash([]);
    ctx.globalAlpha = player.figures.reveal;
    ctx.beginPath();
    ctx.arc(X, Y, 5.2, 0, 2 * Math.PI);
    ctx.fill();
    text(stamp(first), -238, 102, S - 1, "left", 0.66);
    if (first !== last) text(stamp(last), 238, 102, S - 1, "right", 0.66);
    text(t("Priciest model in group"), -238, 174, S, "left", 0.72);
    text(t("With routing"), 238, 174, S, "right", 0.72);
    text(dollars(alone), -238, 215, S + 15, "left", 1, 209);
    text("→", 0, 213, 32, "center", 0.6);
    text(dollars(cost), 238, 215, S + 15, "right", 1, 209);
    ctx.restore();
  }
  return { draw, labels, dayAt };
}
