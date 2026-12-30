// All projections of one immutable response. Calendar coordinates are
// civil dates: subtracting two local midnights would lose a day at DST.
import { TAU, clamp, pad, sum } from "./common.js";
import { routeTotals, routingFor } from "./routing.js";

const D = 86400000;
export const categories = ["models", "agents", "providers"];
export const preferenceKeys = ["model", "provider", "agent"];
export const seriesNames = () => ({
  tool: t("Tool calls"),
  mcp: t("MCP calls"),
  skill: t("Skill calls"),
  created: t("New memories"),
  recalled: t("Memory recalls"),
  updated: t("Memory updates"),
  messages: t("Session messages"),
  sessionDays: t("Sessions"),
  searches: t("Memory searches"),
  found: t("Searches with results"),
  cleaned: t("Memories removed"),
});
export function hasActivity(raw) {
  return (
    raw.daily.some((d) => d.calls || d.input || d.output || d.cacheRead || d.cacheWrite || d.mcp || d.priced) ||
    raw.activity.sessions > 0 ||
    raw.activity.tool.some(Boolean) ||
    raw.activity.skill.some(Boolean) ||
    raw.memory?.some((d) => d.recalled || d.updated || d.searches || d.created || d.cleaned)
  );
}

function threeHours(hours) {
  const total = sum(hours);
  if (!total) return null;
  const triple = hours.map((s, i) => s + hours[(i + 1) % 24] + hours[(i + 2) % 24]);
  const n = Math.max(...triple),
    best = triple.indexOf(n);
  const peak = hours.indexOf(Math.max(...hours));
  return { n, best, total, hours, peak, share: n / total, label: pad(best) + ":00–" + pad((best + 3) % 24) + ":00" };
}

function dailyActivity({ activity, via, daily, memory }, dates) {
  const book = { ...activity, via, mcp: daily.map((d) => d.mcp), origins: {}, memoryStart: memory?.[0]?.day };
  const days = new Map((memory || []).map((d) => [d.day, d]));
  for (const key of ["created", "recalled", "updated", "searches", "found", "cleaned"]) {
    book[key] = dates.slice(0, daily.length).map(({ date }) => {
      const v = days.get(date)?.[key];
      return typeof v === "object" && v ? sum(Object.values(v)) : v || 0;
    });
  }
  for (const d of days.values()) {
    for (const [name, n] of Object.entries(d.created || {})) book.origins[name] = (book.origins[name] || 0) + n;
  }
  return book;
}

function totals(rows) {
  const count = (k) => sum(rows.map((r) => r[k]));
  const sources = [0, 1, 2].map((i) => sum(rows.map((r) => r.sources[i])));
  return {
    calls: count("calls"),
    in: count("input"),
    out: count("output"),
    read: count("cacheRead"),
    write: count("cacheWrite"),
    sources,
    cost: count("cost"),
    priced: count("priced"),
    unpriced: count("unpriced"),
  };
}
function ranks(list) {
  return list.ranks.map((rows) => {
    const n = sum((rows || []).map((row) => row.n));
    return (rows || []).map((row) => ({ ...row, name: row.tail ? t("Other") : row.name || t("Unidentified"), pct: row.n / n }));
  });
}
export function reportFor(raw, view) {
  const { year, daily } = raw;
  // Date.UTC maps years below 100 into the 1900s. Use an explicit civil year.
  const start = Date.parse(String(year).padStart(4, "0") + "-01-01T00:00:00Z");
  const monthAt = (j) => new Date(start).setUTCMonth(j);
  const N = (monthAt(12) - start) / D;
  const mStart = Array.from({ length: 13 }, (_, j) => (monthAt(j) - start) / D);
  const dates = Array.from({ length: N }, (_, i) => {
    const a = new Date(start + i * D);
    return {
      month: a.getUTCMonth() + 1,
      d: a.getUTCDate(),
      i,
      date: a.toISOString().slice(0, 10),
      weekday: a.getUTCDay(),
      calls: daily[i]?.calls || 0,
      passed: i < daily.length,
    };
  });
  const monthDate = (j) => new Date(start + mStart[j] * D);
  const monthName = (j) => monthDate(j).toLocaleDateString(intlLang(), { month: "short", timeZone: "UTC" });
  const shortDate = (i) => new Date(start + i * D).toLocaleDateString(intlLang(), { month: "short", day: "numeric", timeZone: "UTC" });
  const stamp = (i) => pad(dates[i].month) + "." + pad(dates[i].d);
  const d = { ...totals(daily), year: dates, end: daily.length - 1, counts: {}, favorites: {} };
  const days = dates.filter((a) => a.calls);
  let run = 0;
  d.longest = 0;
  d.runEnd = 0;
  for (const a of dates) {
    run = a.calls ? run + 1 : 0;
    if (run > d.longest) {
      d.longest = run;
      d.runEnd = a.i;
    }
  }
  d.runStart = Math.max(0, d.runEnd - d.longest + 1);
  d.days = days.length;
  d.first = days[0]?.i ?? 0;
  d.busiest = days.reduce((b, a) => (a.calls > b.calls ? a : b), dates[0]);
  d.peak = d.busiest.i;
  d.high = d.busiest.calls;
  d.cache = d.read + d.write;
  d.routing = routingFor(raw);
  d.sums = daily.map((v) => [v.input, v.output, v.cacheRead, v.cacheWrite]);
  d.months = Array.from({ length: 12 }, (_, j) => {
    const list = dates.slice(mStart[j], mStart[j + 1]);
    const m = totals(daily.slice(mStart[j], mStart[j + 1]));
    return {
      ...m,
      j,
      routing: routeTotals(d.routing.days.slice(mStart[j], mStart[j + 1])),
      list,
      days: list.filter((a) => a.calls).length,
      totals: [m.calls, m.in, m.out, m.read, m.write],
      modelsN: raw.models.months[j].count,
    };
  });
  d.billing = { cents: Math.round(d.cost * 100), priced: d.priced, unpriced: d.unpriced, months: d.months };
  for (const k of categories) {
    const bucket = raw[k];
    d[k] = ranks(bucket);
    d.counts[k] = bucket.count;
    for (const m of d.months) m[k] = ranks(bucket.months[m.j]);
    if (bucket.favorite) {
      d.favorites[k.slice(0, -1)] = { ...bucket.favorite, months: bucket.months.map((m) => m.favorite) };
    }
  }
  d.spectrum = dates.map((a) => (a.calls ? Math.sqrt(a.calls / d.high) : 0));
  d.activity = dates.map((_, i) => {
    let s = 0,
      w = 0;
    for (let j = -14; j <= 14; j++) {
      const b = 15 - Math.abs(j);
      w += b;
      s += d.spectrum[(i + N + j) % N] * b;
    }
    return s / w;
  });
  d.balance = sum(dates.map((a) => a.calls * Math.sin((TAU * a.i) / N))) / Math.max(1, d.calls);
  d.phase = sum(dates.map((a) => a.calls * Math.cos((TAU * a.i) / N))) / Math.max(1, d.calls);

  const total = () => d.in + d.out + (view.withCache ? d.cache : 0);
  const groups = () => d[view.kind][+view.withCache];
  const tokensOf = (v) => (v ? v[0] + v[1] + (view.withCache ? v[2] + v[3] : 0) : 0);
  const monthToken = (m) => tokensOf(m.totals.slice(1));
  const dayToken = (i) => tokensOf(d.sums[i]);
  const activeMonths = d.months.filter((m) => m.calls || m.in || m.out || m.cache);
  const cumCalls = [];
  for (const a of dates) cumCalls.push((cumCalls.at(-1) || 0) + a.calls);
  const milestone = d.calls >= 10 ? 10 ** Math.floor(Math.log10(d.calls)) : 0;
  const mmDay = milestone ? cumCalls.findIndex((n) => n >= milestone) : -1;
  const book = dailyActivity(raw, dates),
    totalsOf = {},
    firstOf = {},
    peakOf = {};
  for (const key of Object.keys(seriesNames())) {
    const seq = book[key];
    totalsOf[key] = sum(seq);
    firstOf[key] = seq.findIndex((n) => n > 0);
    peakOf[key] = seq.indexOf(Math.max(...seq));
  }
  const memoryFirst = dates.findIndex((a) => a.date === book.memoryStart);
  // A search can miss every time. Keep that activity visible without
  // reporting the number of searches as the number of memories recalled.
  const memoryKeys = ["recalled", "created"];
  if (!totalsOf.recalled && !totalsOf.created && (totalsOf.searches || totalsOf.updated || totalsOf.cleaned)) {
    memoryKeys[0] = totalsOf.searches ? "searches" : "updated";
    memoryKeys[1] = totalsOf.cleaned ? "cleaned" : totalsOf.searches ? "updated" : "searches";
  }
  const byMonth = (key, j) => sum(book[key].slice(mStart[j], mStart[j + 1]));
  const hourTotal = book.hours.reduce((acc, row) => acc.map((v, i) => v + row[i]), Array(24).fill(0));
  const annualClock = threeHours(hourTotal);
  const localClocks = book.hours.map(threeHours);
  return {
    N,
    dates,
    year,
    profile: d,
    mStart,
    monthName,
    shortDate,
    stamp,
    snapDate: stamp(d.end),
    total,
    groups,
    monthToken,
    dayToken,
    activeMonths,
    cumCalls,
    mmDay,
    milestone,
    book,
    totalsOf,
    firstOf,
    peakOf,
    memoryFirst,
    memoryKeys,
    byMonth,
    hourTotal,
    annualClock,
    localClocks,
    favs: d.favorites,
  };
}

export function waveformRange(d) {
  const startMonth = d.year[d.first].month - 1,
    first = d.first - d.year[d.first].d + 1,
    last = d.end;
  return { first, n: last - first + 1, startMonth, last };
}
export function soundTime(d, i) {
  const span = waveformRange(d);
  return (12 * (i - span.first)) / span.n;
}
export function soundDay(d, t) {
  const span = waveformRange(d);
  return span.first + span.n * clamp(t / 12);
}
