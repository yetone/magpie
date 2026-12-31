// How capable each model is, for magpie's Dynamic routing groups: scores
// from Arena's public leaderboards, one per kind of task, on one scale.
//
// magpie used to guess a model's ability from what its maker charges, which
// put a cheap new model under an older, dearer one it beats. Arena (LMArena)
// publishes its boards as a dataset under CC BY 4.0, so magpie can ship them
// and pass them on with its name on them.
//
// Three boards, best first:
//   agent_capability  real agent sessions, scored for code, chat and overall:
//                     the scale every score here is on. Few models, new ones.
//   webdev            Code Arena. More models; it orders those both have much
//                     as the agent board does (r ~0.93).
//   text_style_control  chat answers, coding prompts and all. Every older
//                     model, but only a rough guide to agent work (r ~0.65).
// A model takes the first board that has it. The two others' ratings are put
// on the agent board's scale by a least-squares line through the models both
// have, worked out anew on each run.
//
// Used by worker.js's cron, which serves the table at /api/scores, and by
// scores-cli.mjs, which writes the copy magpie ships with.

const ROWS = "https://datasets-server.huggingface.co/";
const DATASET = "lmarena-ai/leaderboard-dataset";
const PAGE = 100; // the most rows one ask gives

export const CREDIT = {
  source: "Arena leaderboard dataset, Arena (LMArena)",
  url: "https://huggingface.co/datasets/" + DATASET,
  license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
  changes: "each model's best score over its effort levels; models the agent board lacks are put on its scale from the web-dev board, else the text board",
};

// The boards asked for, and which of their categories.
const BOARDS = {
  agent: { config: "agent_capability", score: "index_score", categories: ["overall", "code", "chat"] },
  webdev: { config: "webdev", score: "rating", categories: ["webdev"] },
  text: { config: "text_style_control", score: "rating", categories: ["coding", "overall"] },
};

// KINDS are the scores a model is given: code (writing, fixing and planning
// it), chat (questions and answers), and overall for anything else.
const KINDS = ["overall", "code", "chat"];
// the text board's category that stands in for each
const TEXT_FOR = { overall: "overall", code: "coding", chat: "overall" };

// A board is only read as a whole: fewer models than these is an answer cut
// short or a layout that changed, and the table kept before stands.
const LEAST = { agent: 40, webdev: 80, text: 200 };
// what a line between two boards needs before it is believed
const FIT_MODELS = 25, FIT_R = 0.5;

// modelName is a board's name for a model without what it was run with:
// "Claude Opus 4.5 (High, 32K, 20251101)" is Claude Opus 4.5.
export function modelName(name) {
  let n = String(name || "").trim();
  for (let m; (m = n.match(/^(.+?)\s*\([^()]*\)$/)); ) n = m[1];
  return n;
}

// best is each model's highest score in one category: a model is on a board
// once for each effort it was run at, and what it can do is its best.
function best(rows, category, field) {
  const out = new Map();
  for (const r of rows) {
    const v = r[field], n = modelName(r.model_name);
    if (r.category !== category || !n || typeof v !== "number" || !Number.isFinite(v)) continue;
    if (!(out.get(n) >= v)) out.set(n, v);
  }
  return out;
}

// line is y as a straight line of x over the models both have, or null when
// they share too few or don't agree.
export function line(x, y) {
  const both = [...x.keys()].filter((k) => y.has(k));
  const n = both.length;
  if (n < FIT_MODELS) return null;
  const mean = (m) => both.reduce((s, k) => s + m.get(k), 0) / n;
  const mx = mean(x), my = mean(y);
  let sxy = 0, sxx = 0, syy = 0;
  for (const k of both) {
    const dx = x.get(k) - mx, dy = y.get(k) - my;
    sxy += dx * dy; sxx += dx * dx; syy += dy * dy;
  }
  const r = sxy / Math.sqrt(sxx * syy);
  if (!(r >= FIT_R)) return null;
  return { slope: sxy / sxx, at: my - (sxy / sxx) * mx, r, n };
}

// build is the table from the three boards' rows ({agent, webdev, text}),
// or throws when a board isn't what it was.
export function build(rows) {
  for (const b of Object.keys(BOARDS)) {
    const { categories, score } = BOARDS[b];
    for (const c of categories) {
      const n = best(rows[b] || [], c, score).size;
      if (n < LEAST[b]) throw new Error(`scores: ${b}/${c} has ${n} models`);
    }
  }
  const web = best(rows.webdev, "webdev", BOARDS.webdev.score);
  const got = new Map(); // name: {overall, code, chat, by?}
  const put = (name, kind, v, by) => {
    let m = got.get(name);
    if (!m) got.set(name, (m = by ? { by } : {}));
    if ((m.by || "") === (by || "") && m[kind] === undefined) m[kind] = Math.round(v);
  };
  const lines = {};
  for (const kind of KINDS) {
    const agent = best(rows.agent, kind, BOARDS.agent.score);
    const known = new Map(agent); // on the agent scale so far
    for (const [n, v] of agent) put(n, kind, v);
    const add = (board, by) => {
      const l = line(board, known);
      if (!l) return;
      (lines[by] ||= {})[kind] = { r: Math.round(l.r * 100) / 100, models: l.n };
      const lowest = Math.min(...agent.values()), highest = Math.max(...agent.values());
      for (const [n, v] of [...board]) {
        if (known.has(n)) continue;
        // a line says nothing of what lies far off its ends
        const y = Math.min(highest, Math.max(lowest - 400, l.slope * v + l.at));
        known.set(n, y);
        put(n, kind, y, by);
      }
    };
    add(web, "webdev");
    add(best(rows.text, TEXT_FOR[kind], BOARDS.text.score), "text");
  }
  const published = Object.values(rows).flat().reduce((d, r) => (r.leaderboard_publish_date > d ? r.leaderboard_publish_date : d), "");
  if (!/^\d{4}-\d{2}-\d{2}$/.test(published)) throw new Error("scores: no publish date");
  const models = {};
  for (const n of [...got.keys()].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))) if (got.get(n).overall !== undefined || got.get(n).code !== undefined) models[n] = got.get(n);
  return { ...CREDIT, published, lines, models };
}

// fetchRows reads the boards, a page at a time, through ask (fetch, or a
// test's own). Any page that fails fails the whole: half a board would drop
// models that are on it.
export async function fetchRows(ask) {
  const out = {};
  for (const [b, { config, categories }] of Object.entries(BOARDS)) {
    out[b] = [];
    for (const c of categories)
      for (let offset = 0, total = 1; offset < total; offset += PAGE) {
        const q = new URLSearchParams({ dataset: DATASET, config, split: "latest", where: `"category"='${c}'`, offset, length: PAGE });
        const res = await ask(ROWS + "filter?" + q);
        if (!res.ok) throw new Error(`scores: ${config}/${c} at ${offset}: ${res.status}`);
        const got = await res.json();
        if (got.partial || !Array.isArray(got.rows) || !(got.num_rows_total > 0) || !got.rows.length) throw new Error(`scores: ${config}/${c} at ${offset}: not whole`);
        total = got.num_rows_total;
        out[b].push(...got.rows.map((r) => r.row));
      }
  }
  return out;
}

// patient is ask, tried again when the server is busy: Hugging Face asks a
// reader to slow down now and then (429). It waits longer each time.
export function patient(ask, wait = 4000) {
  return async (url) => {
    for (let i = 0; ; i++) {
      const res = await ask(url);
      if ((res.status !== 429 && res.status < 500) || i === 5) return res;
      await res.body?.cancel();
      await new Promise((done) => setTimeout(done, wait * (i + 1)));
    }
  };
}

// The site's copy, kept in the LEDGER namespace under KEY as {at, tried,
// table}. Arena publishes every day or few: the table is made again once a
// day, and after a run that failed not before an hour has gone by.
const KEY = "scores";
const HOUR = 3600e3;

export async function keep(env, now, ask = patient((u) => fetch(u))) {
  const kv = env.LEDGER;
  const had = (await kv.get(KEY, { type: "json" })) || {};
  if (now - (had.at || 0) < 24 * HOUR || now - (had.tried || 0) < HOUR) return false;
  try {
    const table = build(await fetchRows(ask));
    await kv.put(KEY, JSON.stringify({ at: now, tried: now, table }));
    return true;
  } catch (e) {
    // the table kept before stands
    await kv.put(KEY, JSON.stringify({ ...had, tried: now }));
    throw e;
  }
}

// serve answers /api/scores with the kept table, or null while none is.
export async function table(env) {
  const got = await env.LEDGER.get(KEY, { type: "json", cacheTtl: 3600 });
  return (got && got.table) || null;
}
