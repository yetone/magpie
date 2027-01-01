// The Routing page's Model flow: one task, or one whole session, as a
// trace of which model answered when, and where it changed to another. A
// lane a model, a bar a request, and the line between two bars the
// conversation going from one to the next, as a browser's performance trace
// shows what ran when (the owner: 查看完成一个任务或者一个 session 的模型流转).
// routing/client.js reads this file as the sheet is first opened and hands
// it its words and its live requests.
(function () {
  // ---------- the trace, from a session's requests ----------

  // aside: a request that isn't a turn of the conversation: a subagent's, a
  // title, a compaction. It runs beside the conversation, in its model's
  // lane, and the line doesn't go through it.
  const aside = (r) => !!(r.kind || r.sub || r.subagentId || (r.dynamic?.phase || "").startsWith("offload_"));
  const least = (...ns) => { const x = ns.filter((n) => n > 0); return x.length ? Math.min(...x) : 0; };

  // spansOf is a request's tries as spans of time, each in the lane of the
  // model it asked. think and say are when its first reasoning and its
  // first output came, 0 when it hasn't or isn't known.
  function spansOf(r, now, laneOf) {
    const s = Date.parse(r.time), e = r.done ? s + Math.max(0, r.ms || 0) : Math.max(s, now), side = aside(r);
    const one = (x) => ({ r, side, i: 0, think: 0, say: 0, bad: false, ...x });
    if (!r.tries?.length) return [one({ s, e: Math.max(s, e), lane: laneOf(r, null), live: !r.done, bad: !!r.done && r.status >= 400 && !r.canceled, wait: true })];
    return r.tries.map((tr, i) => {
      const from = Date.parse(tr.start) || s, live = !tr.done && !r.done;
      const to = live ? Math.max(from, now) : Math.max(from, tr.ms ? from + tr.ms : r.done && i === r.tries.length - 1 ? e : from);
      const bad = !!tr.done && (tr.status >= 400 || !!tr.fail) && !r.canceled && tr.fail !== "canceled";
      let first = least(tr.firstReasoning, tr.ttft, tr.firstText), text = tr.firstText || 0;
      // one still writing tells only when its content last came and how
      // long it has been coming (contentAt, liveMs)
      if (live && !first && r.contentAt) first = Math.max(1, r.contentAt - (r.liveMs || 0) - from);
      const reasoned = !!tr.firstReasoning || r.reasoning > 0 && text > first;
      const at = (ms) => Math.min(to, from + ms);
      const think = first && reasoned && (!text || text > first) ? at(first) : 0;
      const say = text ? at(text) : first && !think ? at(first) : 0;
      // answered with no first-content time: its reply came whole
      const whole = !live && !bad && !first;
      return one({ tr, i, s: from, e: to, lane: laneOf(r, tr), live, bad, think, say: whole ? from : say, whole, wait: !first && !whole });
    });
  }

  // starts: a request that begins a new task, the user's next message
  function starts(r, last) {
    if (aside(r)) return false;
    if (!last) return true;
    if (r.affinity) {
      // turn counts the user's messages. Tools' results go on with the one
      // before, a compacted conversation's count starting low again; a
      // higher count's own first request went elsewhere, or isn't kept
      const { turn, within } = r.affinity, was = last.affinity?.turn;
      return within ? was > 0 && turn > was : !(turn && turn === was);
    }
    if (r.dynamic) return !["within_turn", "outgrown"].includes(r.dynamic.phase);
    return false;
  }

  // FOLD: how much of the axis the waits between requests may take, beside
  // the time something ran. A session is minutes of work with hours of the
  // reader away in between; each longer wait is folded to the same short
  // gap, and says its real length.
  const FOLD = .3;
  const nice = (n) => { const p = 10 ** Math.floor(Math.log10(n)); return (n / p >= 5 ? 5 : n / p >= 2 ? 2 : 1) * p; };

  // axisOf is time as the trace lays it out: at(ms) is where a moment
  // stands, back(v) the moment there, folds the waits cut short
  function axisOf(spans) {
    const runs = [];
    for (const x of spans.slice().sort((a, b) => a.s - b.s)) {
      const last = runs[runs.length - 1];
      if (last && x.s <= last.e) last.e = Math.max(last.e, x.e);
      else runs.push({ s: x.s, e: x.e });
    }
    if (!runs.length) return { at: () => 0, back: () => 0, end: 1, parts: [], folds: [] };
    const gaps = runs.slice(1).map((x, i) => x.s - runs[i].e);
    const busy = Math.max(1000, runs.reduce((n, x) => n + x.e - x.s, 0));
    // the longest a gap may stand, so that all of them fit their share
    let left = busy * FOLD, cap = Infinity;
    const up = gaps.slice().sort((a, b) => a - b);
    for (let i = 0; i < up.length; i++) {
      if (up[i] * (up.length - i) > left) { cap = Math.max(400, nice(left / (up.length - i))); break; }
      left -= up[i];
    }
    const parts = [], folds = [];
    let v = 0;
    const put = (s, e, len, fold) => {
      const p = { s, e, v, w: v + len, fold };
      parts.push(p);
      if (fold) folds.push(p);
      v += len;
    };
    runs.forEach((x, i) => {
      if (i) { const g = x.s - runs[i - 1].e; put(runs[i - 1].e, x.s, Math.min(g, cap), g > cap); }
      put(x.s, x.e, x.e - x.s, false);
    });
    const seek = (n, a, b) => {
      let lo = 0, hi = parts.length - 1;
      while (lo < hi) { const m = (lo + hi) >> 1; if (parts[m][b] < n) lo = m + 1; else hi = m; }
      const p = parts[lo], len = p[b] - p[a];
      return [p, len > 0 ? Math.max(0, Math.min(1, (n - p[a]) / len)) : 0];
    };
    return {
      parts, folds, end: Math.max(1, v),
      at: (ms) => { const [p, k] = seek(ms, "s", "e"); return p.v + (p.w - p.v) * k; },
      back: (n) => { const [p, k] = seek(n, "v", "w"); return p.s + (p.e - p.s) * k; },
    };
  }

  const TIERS = ["frontier", "workhorse", "fast"];
  const ROWS = 4; // of the requests beside the conversation, in one lane

  // build is the whole trace: spans, tasks (turns), lanes, axis, and the way
  // the conversation went (way: its spans in order)
  function build(routes, now, seat) {
    const when = new Map(routes.map((r) => [r, Date.parse(r.time)]));
    const rs = routes.slice().sort((a, b) => when.get(a) - when.get(b) || a.id - b.id);
    const lanes = new Map();
    const laneOf = (r, tr) => {
      const w = seat(r, tr), key = w.provider + "\n" + w.model;
      let l = lanes.get(key);
      if (!l) lanes.set(key, l = { key, provider: w.provider, model: w.model, name: w.name, icon: w.icon, tier: "", order: lanes.size, spans: [] });
      return l;
    };
    const spans = [], turns = [];
    let last = null;
    for (const r of rs) {
      if (starts(r, last) || !turns.length) turns.push({ n: turns.length + 1, rs: [], s: Infinity, e: 0, lead: null });
      if (!aside(r)) last = r;
      const turn = turns[turns.length - 1], own = spansOf(r, now, laneOf);
      turn.rs.push(r);
      if (!aside(r)) turn.lead ||= r;
      for (const x of own) {
        x.turn = turn;
        x.own = own;
        x.lane.spans.push(x);
        spans.push(x);
        turn.s = Math.min(turn.s, x.s);
        turn.e = Math.max(turn.e, x.e);
      }
      const d = r.dynamic, end = own[own.length - 1];
      if (d?.pickedTier && [end.lane.model, end.lane.provider + "/" + end.lane.model].includes(d.pickedModel)) end.lane.tier = d.pickedTier;
      end.end = true;
    }
    const rank = (l) => { const i = TIERS.indexOf(l.tier); return i < 0 ? TIERS.length : i; };
    const list = [...lanes.values()].sort((a, b) => rank(a) - rank(b) || a.order - b.order);
    // in a lane, the conversation's requests keep the first row; the ones
    // beside it, and any that ran at the same time, stand under it
    for (const l of list) {
      const ends = [];
      for (const x of l.spans.sort((a, b) => a.side - b.side || a.s - b.s)) {
        let k = x.side ? 1 : 0;
        while (ends[k] > x.s && k < ROWS) k++;
        if (x.side && k >= ROWS) k = ROWS;
        ends[k] = Math.max(ends[k] || 0, x.e);
        x.row = k;
      }
    }
    const way = spans.filter((x) => !x.side).sort((a, b) => a.s - b.s || a.r.id - b.r.id || a.i - b.i);
    way.forEach((x, i) => { x.from = way[i - 1] || null; x.moved = !!x.from && x.from.lane !== x.lane; });
    return { rs, spans, turns, lanes: list, way, axis: axisOf(spans) };
  }

  // stamp is a length of time as a clock counts it: 0:07, 12:30, 1:02:03;
  // with parts of a second where the step is under one
  function stamp(ms, step = 1000) {
    const s = Math.max(0, ms) / 1000, h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
    const dec = step < 100 ? 2 : step < 1000 ? 1 : 0, sec = (s % 60).toFixed(dec).padStart(dec ? dec + 3 : 2, "0");
    return (h ? h + ":" + String(m).padStart(2, "0") : m) + ":" + sec;
  }
  const STEPS = [10, 20, 50, 100, 200, 500, 1e3, 2e3, 5e3, 1e4, 15e3, 3e4, 6e4, 12e4, 3e5, 6e5, 9e5, 18e5, 36e5, 72e5, 216e5, 432e5, 864e5];
  const stepFor = (msPerPx, px = 76) => STEPS.find((s) => s >= msPerPx * px) || STEPS[STEPS.length - 1];

  // ---------- the sheet ----------

  const PAD = 18, RULER = 20, TURN = 20, HEAD = RULER + TURN + 6, OVER = 40;
  const WORDS = 18, BAR = 14, SUB = 6, SUBGAP = 3, FOOT = 16; // a lane's parts, top to bottom
  const BLEED = 4; // the lanes' canvas reaches this far out at both ends, for the ring round a bar there
  // tallOf is a lane's height in a scope, and how far under the words the
  // requests beside the conversation begin: under its own, or where those
  // would stand when the lane has none
  function tallOf(l, only) {
    const own = only ? l.spans.filter((s) => s.turn === only) : l.spans;
    const rows = own.reduce((n, s) => Math.max(n, s.row), 0), subs = rows ? rows * (SUB + SUBGAP) - SUBGAP : 0;
    if (own.some((s) => !s.row)) return { h: WORDS + BAR + (rows ? 5 + subs : 0) + FOOT, d: BAR + 5 };
    return { h: WORDS + Math.max(BAR, subs) + FOOT, d: Math.max(0, (BAR - subs) / 2) };
  }
  // its curve is the app's strong ease-out, solved near enough for a frame
  const ease = (k) => 1 - (1 - k) ** 4;
  const MOVE = 280;

  let shown = null; // the sheet that is open
  let kept = "session"; // the scope last looked at, as long as the window lives

  function open(x, ask) {
    const ed = el("div", "editor rt-flow wide");
    const head = el("div", "ehead"), title = el("b", "", t("Model flow")), sess = el("button", "rt-flow-sess"), sessName = el("span");
    const steps = el("span", "rt-flow-steps"), scopes = el("span", "rt-flow-scope");
    sess.type = "button";
    sess.append(sessName, svg(CHEV, 11, 1.7));
    head.append(title, sess, el("span", "grow"), scopes, steps);
    const main = el("div", "rt-flow-main");
    const over = el("canvas", "rt-flow-over"), top = el("canvas", "rt-flow-top");
    const body = el("div", "rt-flow-body"), field = el("div", "rt-flow-field"), names = el("div", "rt-flow-names"), cv = el("canvas", "rt-flow-lanes");
    const tip = el("div", "rt-flow-tip"), detail = el("div", "rt-flow-detail"), note = el("div", "rt-flow-note");
    field.tabIndex = 0;
    field.setAttribute("role", "group");
    field.setAttribute("aria-label", t("Model flow"));
    detail.setAttribute("aria-live", "polite");
    tip.hidden = true;
    field.append(names, cv);
    body.append(field);
    main.append(over, top, body, tip, note);
    const bar = el("div", "bar"), sum = el("span", "rt-flow-sum"), show = el("button", "text", t("Show in Routing")), done = el("button", "text primary", t("Done"));
    show.type = done.type = "button";
    done.onclick = cancelAsk;
    bar.append(sum, el("span", "grow"), show, done);
    ed.append(head, main, detail, bar);

    const st = {
      ask: null, had: new Map(), cut: false, m: null, failed: "", loading: true,
      scope: kept, turn: 0, fit: true, a: 0, b: 1,
      sel: null, hot: null, pointer: null, hits: [], lanes: new Map(), move: null, frame: 0, dirty: false, at: 0, told: 0, drew: 0,
      full: new Map(),
    };
    const self = { ed, merge, close };
    let labels = new Map(), hand = null, ink = null, ro = null, themeEye = null, tick = 0;
    const dark = matchMedia("(prefers-color-scheme: dark)"), recolor = () => { ink = null; dirty(); };

    // ---------- what it reads ----------

    const belongs = (r) => st.ask && (!st.ask.agent || r.agent === st.ask.agent)
      && (st.ask.session ? r.session === st.ask.session || r.parentSession === st.ask.session
        : st.ask.conv ? r.conv === st.ask.conv && !r.session : r.id === st.ask.only);
    const seat = (r, tr) => {
      const w = tr ? x.tried(r, tr) : null;
      const provider = w?.provider || r.provider || "", model = tr?.model || w?.model || r.dynamic?.pickedModel || r.model || "";
      return { provider, model, name: w?.name || provider, icon: w ? x.logoOf(w) : "generic" };
    };
    async function load(what) {
      st.ask = what;
      st.had = new Map();
      st.m = null; st.sel = what.pick || null; st.hot = null; st.fit = true; st.failed = ""; st.cut = false; st.loading = true;
      st.lanes.clear(); names.replaceChildren(); labels = new Map();
      paintHead();
      for (const r of what.seed || []) st.had.set(r.id, r);
      merge(x.routes());
      // one that names no session and no conversation is all there is of it
      if (!what.session && !what.conv) { st.loading = false; return rebuild(true); }
      const slow = setTimeout(() => { if (st.ask === what && st.loading) rebuild(true); }, 200);
      const q = new URLSearchParams();
      for (const k of ["agent", "session", "conv"]) if (what[k]) q.set(k, what[k]);
      try {
        const res = await fetch("api/gateway/session-trace?" + q, { cache: "no-store" });
        if (!res.ok) throw new Error((await res.text()).trim() || res.statusText || String(res.status));
        const d = await res.json();
        if (st.ask !== what || shown !== self) return;
        // the page's own is whole, and as new or newer
        for (const r of d.routes || []) if (!st.had.has(r.id) || r.done && !st.had.get(r.id).done) st.had.set(r.id, x.whole(r));
        st.cut = !!d.cut;
      } catch (e) {
        if (st.ask !== what || shown !== self) return;
        st.failed = e.message;
      } finally { clearTimeout(slow); }
      st.loading = false;
      rebuild(true);
    }
    // merge takes the page's live requests as they come: the ones of this
    // session, under way or just done
    function merge(live) {
      let n = 0;
      for (const r of live) {
        if (!belongs(r)) continue;
        const was = st.had.get(r.id);
        if (was === r || was?.done && !r.done) continue;
        st.had.set(r.id, r);
        n++;
      }
      if (n && (st.m || !st.loading)) rebuild();
    }

    // ---------- what it shows ----------

    const running = () => !!st.m?.spans.some((s) => s.live);
    // the end of the axis is looked at: more of it coming in stays in sight
    const following = () => st.fit || st.b >= range()[1] - 1;
    const turnNow = () => st.m.turns[Math.max(0, Math.min(st.m.turns.length - 1, st.turn - 1))];
    function range() {
      const { axis } = st.m;
      if (st.scope !== "turn") return [0, axis.end];
      const u = turnNow();
      return [axis.at(u.s), Math.max(axis.at(u.s) + 1, axis.at(u.e))];
    }
    function rebuild(fresh) {
      const was = st.m, follow = was && following(), old = was && range()[1], u = was && turnNow();
      const lastTurn = u && u === was.turns[was.turns.length - 1];
      st.at = st.told = x.now();
      st.m = st.had.size ? build([...st.had.values()], st.at, seat) : null;
      note.textContent = st.m ? "" : st.failed ? "" : t(st.loading ? "Loading…" : "No requests of this session are kept.");
      note.hidden = !!st.m;
      if (st.failed && !st.m) {
        const again = el("button", "text", t("Try again"));
        again.onclick = () => load(st.ask);
        note.replaceChildren(el("span", "", st.failed), again);
        note.hidden = false;
      }
      if (!st.m) { paintHead(); detail.replaceChildren(); return dirty(); }
      const { m } = st;
      if (!st.sel || !st.had.has(st.sel)) st.sel = m.way[m.way.length - 1]?.r.id ?? m.rs[m.rs.length - 1].id;
      if (!was || fresh) {
        st.turn = (m.spans.find((s) => s.r.id === st.sel)?.turn || m.turns[m.turns.length - 1]).n;
        if (m.turns.length < 2) st.scope = "session";
        else st.scope = kept;
        st.fit = true;
      } else if (lastTurn && st.fit && st.scope === "turn" && m.turns.length > was.turns.length) st.turn = m.turns.length;
      if (st.fit) [st.a, st.b] = range();
      else if (follow) { const by = range()[1] - old; st.a += by; st.b += by; }
      settle(!was || fresh ? "in" : "");
      paintHead();
      paintDetail();
      dirty();
    }
    // only time went by, too little of it to draw: what is under way ends
    // later, and the words say so
    function grow() {
      st.told = x.now();
      for (const s of st.m.spans) if (s.live) { s.e = Math.max(s.e, st.told); s.turn.e = Math.max(s.turn.e, s.e); }
      paintHead();
      paintDetail();
    }

    // settle puts each lane where the scope has it. With a move, the lanes
    // and the window glide there together from where they are
    function settle(how, a = st.a, b = st.b) {
      const { m } = st, only = st.scope === "turn" ? turnNow() : null;
      let y = 0;
      const to = new Map();
      for (const l of m.lanes) {
        const on = !only || l.spans.some((s) => s.turn === only);
        const { h, d } = tallOf(l, on ? only : null);
        to.set(l.key, { y, h, d, o: on ? 1 : 0 });
        if (on) y += h;
      }
      const from = new Map();
      for (const [k, v] of to) {
        const was = st.lanes.get(k);
        from.set(k, was ? { ...was } : { ...v, o: how === "in" ? v.o : 0 });
      }
      const glide = how === "move" && !calm();
      st.move = glide ? { t: performance.now(), from, to, a: st.a, b: st.b, toA: a, toB: b } : null;
      if (!glide) { st.lanes = to; st.a = a; st.b = b; }
      body.style.setProperty("--tall", tallest() + "px");
      field.style.height = Math.max(tallest(), body.clientHeight || 0) + "px";
      for (const l of m.lanes) if (to.get(l.key).o || !labels.has(l.key)) label(l, only);
      for (const [k, n] of labels) if (!to.has(k)) { n.remove(); labels.delete(k); }
      place();
    }
    const tallest = () => st.m ? st.m.lanes.reduce((n, l) => n + tallOf(l).h, 0) : 0;
    function label(l, only) {
      let n = labels.get(l.key);
      if (!n) {
        n = el("div", "rt-flow-lane");
        const words = el("span", "w");
        words.append(el("b"), el("em"));
        n.append(icon(l.icon), words);
        names.append(n);
        labels.set(l.key, n);
      }
      setText(n.querySelector("b"), l.model);
      setText(n.querySelector("em"), [l.tier && x.tierWord(l.tier), x.count(l.spans.filter((s) => s.end && (!only || s.turn === only)).length)].filter(Boolean).join(" · "));
      n.title = `${l.name} · ${l.model}`;
    }
    function place() {
      for (const [k, v] of st.lanes) {
        const n = labels.get(k);
        if (!n) continue;
        n.style.transform = `translateY(${v.y}px)`;
        n.style.height = v.h + "px";
        n.style.opacity = v.o;
        n.style.visibility = v.o ? "" : "hidden";
      }
    }
    function setText(n, s) { if (n.textContent !== s) n.textContent = s; }

    // look goes to a scope: the whole session, or the task n
    function look(scope, n) {
      if (scope === "turn" && n) st.turn = Math.max(1, Math.min(st.m.turns.length, n));
      st.scope = kept = scope;
      st.fit = true;
      const u = turnNow();
      // the request told below is one of the task looked at
      if (scope === "turn" && !u.rs.some((r) => r.id === st.sel)) { st.sel = (u.lead || u.rs[0]).id; paintDetail(); }
      const [a, b] = range();
      settle("move", a, b);
      paintHead();
      dirty();
    }
    // zoom to a window of the axis at once, as the hand has it
    function to(a, b, scope) {
      const wasScope = st.scope;
      if (scope) st.scope = scope;
      const [lo, hi] = range(), least = Math.min(hi - lo, 120), w = Math.max(least, Math.min(hi - lo, b - a));
      if (b - a < w) a -= (w - (b - a)) / 2;
      a = Math.max(lo, Math.min(hi - w, a));
      st.fit = a <= lo + .5 && a + w >= hi - .5;
      if (wasScope !== st.scope) { kept = st.scope; st.a = a; st.b = a + w; settle("move"); paintHead(); }
      else { if (st.move) { st.lanes = st.move.to; st.move = null; place(); } st.a = a; st.b = a + w; }
      hush();
      dirty();
    }
    const zoom = (k, at = (st.a + st.b) / 2) => to(at - (at - st.a) * k, at + (st.b - at) * k);
    function select(id, sight) {
      st.sel = id;
      const s = st.m.spans.filter((y) => y.r.id === id);
      if (!s.length) return;
      if (st.scope === "turn" && s[0].turn !== turnNow()) { look("turn", s[0].turn.n); }
      else if (sight) {
        const a = st.m.axis.at(s[0].s), b = st.m.axis.at(s[s.length - 1].e), w = st.b - st.a;
        if (a < st.a) to(a - w * .1, a + w * .9);
        else if (b > st.b) to(Math.min(a - w * .1, b - w * .9), Math.min(a + w * .9, b + w * .1));
      }
      paintDetail();
      dirty();
    }

    // ---------- the words around it ----------

    let headSaid = "";
    function paintHead() {
      const { m } = st, list = x.sessions(st.ask), name = st.ask.name || "";
      const said = JSON.stringify([document.documentElement.lang, name, list.length, m?.turns.length, st.scope, st.turn, st.fit, m?.rs.length, st.cut, st.loading, m && Math.round((m.spans[m.spans.length - 1].e - m.spans[0].s) / 1000)]);
      if (said === headSaid) return;
      headSaid = said;
      setText(sessName, name);
      sess.title = name;
      sess.classList.toggle("alone", list.length < 2);
      sess.disabled = list.length < 2;
      sess.onclick = () => openRowMenu(sess, x.sessions(st.ask).map((s) => ({
        name: s.name, literal: true, icon: s.on ? CHECK : "", run: () => { if (!s.on) load(s); },
      })));
      const many = (m?.turns.length || 0) > 1;
      head.classList.toggle("many", many);
      const focus = head.contains(document.activeElement) ? document.activeElement.dataset.k || "" : "";
      scopes.replaceChildren();
      steps.replaceChildren();
      if (many) {
        scopes.append(segs([["turn", t("Task")], ["session", t("Session")]], st.scope, (v) => look(v, v === "turn" ? st.m.spans.find((s) => s.r.id === st.sel)?.turn.n || st.turn : 0)));
        if (st.scope === "turn") {
          const step = (by, d, word) => {
            const b = el("button", "rt-flow-step");
            b.type = "button";
            b.dataset.k = word;
            b.append(svg(d, 13, 1.7));
            b.title = t(word);
            b.setAttribute("aria-label", t(word));
            b.disabled = st.turn + by < 1 || st.turn + by > m.turns.length;
            b.onclick = () => look("turn", st.turn + by);
            return b;
          };
          steps.append(step(-1, CHEV_L, "Previous turn"), el("span", "n", `${st.turn} / ${m.turns.length}`), step(1, CHEV_R, "Next turn"));
          if (focus) steps.querySelector(`[data-k="${focus}"]:not(:disabled)`)?.focus({ preventScroll: true });
        }
      }
      paintSum();
    }
    function paintSum() {
      const { m } = st;
      if (!m) { setText(sum, ""); return; }
      const u = st.scope === "turn" ? turnNow() : null;
      const rs = u ? u.rs : m.rs, way = m.way.filter((s) => !u || s.turn === u);
      const s = u ? u.s : m.turns[0].s, e = u ? u.e : Math.max(...m.turns.map((v) => v.e));
      const models = new Set((u ? m.spans.filter((y) => y.turn === u) : m.spans).map((y) => y.lane)).size;
      // the way into a task from the one before it isn't a change within it
      const moves = way.filter((y) => y.moved && (!u || y.from.turn === u)).length;
      setText(sum, [
        x.dur(e - s), x.count(rs.length), models === 1 ? t("1 model") : t("{n} models", { n: models }),
        moves ? moves === 1 ? t("1 switch") : t("{n} switches", { n: moves }) : "", x.cost(rs),
        st.cut && !u ? t("earlier requests left out") : "",
      ].filter(Boolean).join(" · "));
    }

    let detailSaid = "", detailOf = null, times = [];
    async function paintDetail() {
      const r = st.sel && st.had.get(st.sel);
      if (!r || !st.m) { detail.replaceChildren(); detailSaid = ""; return; }
      const own = st.m.spans.filter((s) => s.r.id === r.id);
      if (!own.length) return;
      const end = own.find((s) => s.tr && s.tr.done && !s.bad) || own[own.length - 1];
      const whole = st.full.get(r.id), how = x.outcome(r);
      const parts = phases(end), key = JSON.stringify([document.documentElement.lang, r.id, r.done, r.tries?.length, how, r.done ? 0 : parts.map((p) => p[0]), !!whole, r.cost]);
      if (key === detailSaid && (r.done || r === detailOf)) {
        if (!r.done) parts.forEach((p, i) => setText(times[i], x.took(Math.round(p[2]))));
        return;
      }
      detailSaid = key;
      detailOf = r;
      times = [];
      const line = el("div", "rt-flow-it"), l2 = el("div", "rt-flow-parts"), l3 = el("div", "rt-flow-why"), w = end.tr && x.tried(r, end.tr);
      line.append(icon(end.lane.icon), el("b", "", end.lane.model), el("span", "who", [w && x.who(w) !== end.lane.model ? x.who(w) : "", end.tr?.effort || "", x.kindOf(r), x.clock(r.time)].filter(Boolean).join(" · ")), el("span", "grow"));
      for (const n of x.metrics(r, how[1])) line.append(n);
      for (const [k, word, ms] of parts) {
        const p = el("span", "ph");
        times.push(el("em", "", x.took(Math.round(ms))));
        p.append(el("i", k), el("span", "", t(word)), times[times.length - 1]);
        l2.append(p);
      }
      for (const s of own) if (s.bad && s.tr) l2.append(el("span", "bad", `${s.lane.model}: ${x.failWord(s.tr.fail, s.tr.rest)}`));
      // why it went there: the page's own sentence, which needs the whole
      // route where no classifier picked it
      const said = r.dynamic && r.dynamic.phase !== "strict" ? r : whole;
      const why = said ? x.why(said) : "";
      l3.textContent = why || "";
      l3.title = why || "";
      detail.replaceChildren(line, l2, l3);
      if (!said) readWhole(r, () => st.sel === r.id);
    }
    // readWhole reads the whole route of a request no classifier picked for,
    // once it has been looked at (still) for a moment, not stepped past; the
    // detail and the card then say why it went there
    async function readWhole(r, still) {
      if (!r.done || st.full.has(r.id)) return;
      await new Promise((ok) => setTimeout(ok, 120));
      if (!still() || shown !== self || st.full.has(r.id)) return;
      st.full.set(r.id, null);
      try {
        const res = await fetch(`api/gateway/route?id=${r.id}&day=${encodeURIComponent(r.time.slice(0, 10))}`);
        if (res.ok) st.full.set(r.id, x.whole(await res.json()));
      } catch {}
      if (shown !== self) return;
      if (st.sel === r.id) paintDetail();
      if (st.hot?.r.id === r.id && hand) hover(hand);
    }
    // the parts of a request's time, each with its ink
    function phases(s) {
      const out = [], wait = (s.think || s.say || s.e) - s.s;
      if (s.whole) return [["say", "Output", s.e - s.s]];
      if (wait > 0) out.push(["wait", "Waiting", wait]);
      if (s.think) out.push(["think", "Thinking", (s.say || s.e) - s.think]);
      if (s.say) out.push(["say", "Output", s.e - s.say]);
      return out.filter((p) => p[2] > 0);
    }

    // ---------- the drawing ----------

    function inks() {
      const c = getComputedStyle(ed), v = (n) => c.getPropertyValue(n).trim();
      return { fg: v("--fg"), fg2: v("--fg-2"), muted: v("--muted"), faint: v("--faint"), card: v("--card"), card2: v("--card-2"), pill: v("--pill"), line: v("--line"), line2: v("--line-2"), green: v("--green"), red: v("--red"), font: c.fontFamily };
    }
    const WAIT = .15, THINK = .4, SAY = .86;
    function dirty() {
      st.dirty = true;
      if (!st.frame && ed.isConnected) st.frame = requestAnimationFrame(draw);
    }
    // ready sizes a canvas for its box and the screen, cleared
    function ready(c, w, h) {
      const most = 24e6, d = Math.min(devicePixelRatio || 1, Math.sqrt(most / Math.max(1, w * h)));
      const W = Math.round(w * d), H = Math.round(h * d);
      if (c.width !== W || c.height !== H) { c.width = W; c.height = H; c.style.width = w + "px"; c.style.height = h + "px"; }
      const g = c.getContext("2d");
      g.setTransform(d, 0, 0, d, 0, 0);
      g.clearRect(0, 0, w, h);
      g.textBaseline = "alphabetic";
      return g;
    }
    function round(g, x0, y, w, h, r) {
      r = Math.max(0, Math.min(r, w / 2, h / 2));
      g.beginPath();
      g.moveTo(x0 + r, y);
      g.arcTo(x0 + w, y, x0 + w, y + h, r);
      g.arcTo(x0 + w, y + h, x0, y + h, r);
      g.arcTo(x0, y + h, x0, y, r);
      g.arcTo(x0, y, x0 + w, y, r);
      g.closePath();
    }
    // the sheet's width: one draw places thousands of points by it, so a
    // draw asks the page for it once
    let seen = 0;
    const across = () => seen || main.clientWidth;
    const col = () => (across() < 640 ? 44 : 176);
    // the overview says more than the lanes do only with more than a
    // screenful in them
    const strip = () => !!st.m && (st.m.turns.length > 1 || st.m.spans.length > 24);

    function draw(now) {
      st.frame = 0;
      if (!ed.isConnected || shown !== self) return;
      if (document.hidden) return;
      ink ||= inks();
      const mv = st.move;
      if (mv) {
        const k = ease(Math.min(1, (now - mv.t) / MOVE)), mix = (a, b) => a + (b - a) * k;
        st.a = mix(mv.a, mv.toA); st.b = mix(mv.b, mv.toB);
        const at = new Map();
        for (const [key, v] of mv.to) { const f = mv.from.get(key); at.set(key, { y: mix(f.y, v.y), h: mix(f.h, v.h), d: mix(f.d, v.d), o: mix(f.o, v.o) }); }
        st.lanes = at;
        if (k >= 1) { st.lanes = mv.to; st.move = null; }
        place();
      }
      main.style.setProperty("--col", col() + "px");
      main.classList.toggle("thin", col() < 100);
      over.hidden = !strip();
      st.dirty = false;
      st.drew = st.at;
      if (st.m) {
        seen = main.clientWidth;
        try {
          if (!over.hidden) drawOver();
          drawTop();
          drawLanes();
        } finally { seen = 0; }
      } else for (const c of [top, cv]) ready(c, c.clientWidth || 1, c.clientHeight || 1);
      if (st.move || st.dirty) st.frame = requestAnimationFrame(draw);
    }
    const width = () => Math.max(40, across() - PAD * 2 - col());
    const px = (v) => (v - st.a) / (st.b - st.a) * width();
    const X = (ms) => px(st.m.axis.at(ms));

    // the whole session's marks, a line a model: the same wherever the
    // lanes look, so a drag doesn't work them out again
    let marks = null;
    function marksOf(m, wide) {
      if (marks?.m === m && marks.wide === wide) return marks.all;
      const all = [], X = (ms) => 1 + m.axis.at(ms) / m.axis.end * wide;
      m.lanes.forEach((l, i) => {
        let right = -1;
        for (const s of l.spans.slice().sort((p, q) => p.s - q.s)) {
          const e = X(s.e);
          if (e <= right) continue;
          const x0 = Math.max(right, X(s.s));
          all.push([s, i, x0, right = Math.max(x0 + .75, e)]);
        }
      });
      marks = { m, wide, all };
      return all;
    }
    // and the part of it the lanes show
    function drawOver() {
      const w = Math.max(40, across() - PAD * 2), g = ready(over, w, OVER), { m } = st, end = m.axis.end;
      const wide = w - 2, at = (v) => 1 + v / end * wide;
      const n = m.lanes.length, gap = Math.min(6, (OVER - 12) / Math.max(1, n - 1 || 1)), h = Math.min(2.5, Math.max(1, gap - .5));
      const y0 = (OVER - gap * (n - 1)) / 2;
      g.fillStyle = ink.card2;
      round(g, 0, 0, w, OVER, 7); g.fill();
      const a = at(st.a), b = at(st.b), part = a > 1.5 || b < w - 1.5;
      if (part) { g.fillStyle = ink.card; round(g, a, 0, b - a, OVER, 6); g.fill(); }
      for (const [s, i, x0, x1] of marksOf(m, wide)) {
        g.globalAlpha = (x1 < a || x0 > b ? .28 : .62) * (s.side ? .6 : 1);
        g.fillStyle = s.bad ? ink.red : s.live ? ink.green : ink.fg;
        g.fillRect(x0, y0 + i * gap - h / 2, x1 - x0, h);
      }
      g.globalAlpha = 1;
      if (part) {
        g.strokeStyle = ink.line; g.lineWidth = 1;
        round(g, a + .5, .5, Math.max(2, b - a - 1), OVER - 1, 6); g.stroke();
      }
      g.fillStyle = ink.faint;
      for (const h2 of [a, b]) { round(g, Math.max(1, Math.min(w - 4, h2 - 1.5)), OVER / 2 - 7, 3, 14, 1.5); g.globalAlpha = part ? .9 : .45; g.fill(); }
      g.globalAlpha = 1;
    }

    // the clock and the tasks
    function drawTop() {
      const w = width(), g = ready(top, w + PAD, HEAD), { m } = st, { axis } = m;
      const from = st.scope === "turn" ? turnNow().s : m.turns[0].s;
      const taken = [], free = (a, b) => taken.every(([p, q]) => b + 6 < p || a - 6 > q);
      g.font = `10.5px ${ink.font}`;
      g.fillStyle = ink.faint;
      if (st.pointer != null && st.pointer >= 0 && st.pointer <= w) {
        const step = stepFor((st.b - st.a) / w, 6), s = stamp(axis.back(st.a + st.pointer / w * (st.b - st.a)) - from, Math.min(1000, step)), tw = g.measureText(s).width;
        const tx = Math.max(0, Math.min(w - tw, st.pointer - tw / 2));
        g.fillStyle = ink.fg;
        g.fillText(s, tx, 13);
        taken.push([tx, tx + tw]);
        g.fillStyle = ink.faint;
      }
      // the longest waits first: they are what the clock alone doesn't say
      for (const f of axis.folds.slice().sort((p, q) => q.e - q.s - (p.e - p.s))) {
        const a = Math.max(0, px(f.v)), b = Math.min(w, px(f.w));
        if (b - a < 16) continue;
        const s = x.dur(f.e - f.s), tw = g.measureText(s).width, tx = Math.max(0, Math.min(w - tw, (a + b - tw) / 2));
        if (!free(tx, tx + tw)) continue;
        g.globalAlpha = .75; g.fillText(s, tx, 13); g.globalAlpha = 1;
        taken.push([tx, tx + tw]);
      }
      const step = stepFor((st.b - st.a) / w);
      for (const p of axis.parts) {
        if (p.fold || p.w < st.a || p.v > st.b) continue;
        const lo = Math.max(p.s, axis.back(Math.max(p.v, st.a))), hi = Math.min(p.e, axis.back(Math.min(p.w, st.b)));
        for (let n = Math.ceil((lo - from) / step) * step; from + n <= hi; n += step) {
          const tx = X(from + n), s = stamp(n, step), tw = g.measureText(s).width, at = tx + tw > w ? w - tw : tx;
          if (tx < -.5 || !free(at, at + tw)) continue;
          g.fillText(s, at, 13);
          taken.push([at, at + tw]);
        }
      }
      if (m.turns.length < 2 && !m.turns[0].lead?.dynamic) return;
      for (const u of m.turns) {
        const a = Math.max(-8, X(u.s)), b = Math.min(w + 8, X(u.e)), wide = Math.max(2, b - a);
        if (b < -4 || a > w + 4) continue;
        const own = st.scope !== "turn" || u === turnNow();
        g.globalAlpha = own ? 1 : .5;
        g.fillStyle = ink.pill;
        round(g, a, RULER, Math.max(1.5, wide - 1), TURN - 2, 5); g.fill();
        g.fillStyle = ink.fg2;
        const d = u.lead?.dynamic, bits = [m.turns.length > 1 ? t("Turn {n}", { n: u.n }) : "", d?.task ? x.taskWord(d.task) : "", d?.task ? t("difficulty {n}", { n: (d.difficulty || 0).toFixed(1) }) : ""].filter(Boolean);
        const tx = Math.max(a, 0) + 7, room = Math.min(b, w) - tx - 6;
        while (bits.length && g.measureText(bits.join(" · ")).width > room) bits.pop();
        if (bits.length) g.fillText(bits.join(" · "), tx, RULER + 12.8);
        else if (m.turns.length > 1) {
          const nw = g.measureText(String(u.n)).width, mid = (Math.max(a, 0) + Math.min(b, w) - 1) / 2;
          if (nw + 3 <= wide) g.fillText(String(u.n), mid - nw / 2, RULER + 12.8);
        }
        g.globalAlpha = 1;
      }
    }

    const midOf = (s, v) => v.y + WORDS + (s.row ? v.d + (s.row - 1) * (SUB + SUBGAP) + SUB / 2 : BAR / 2);

    function drawLanes() {
      const w = width(), tall = field.clientHeight, g = ready(cv, w + PAD + BLEED, Math.max(1, tall)), { m } = st, { axis } = m;
      g.translate(BLEED, 0);
      const only = st.scope === "turn" ? turnNow() : null;
      // where in time the lanes look, so only what is in sight is drawn
      const lo = axis.back(st.a), hi = axis.back(st.b);
      st.hits = [];
      // a wait cut short, and where each task begins
      for (const f of axis.folds) {
        const a = Math.max(0, px(f.v)), b = Math.min(w, px(f.w));
        if (b <= 0 || a >= w || b - a < 3) continue;
        g.fillStyle = ink.card2;
        g.fillRect(a, 0, b - a, tall);
      }
      g.lineWidth = 1;
      g.strokeStyle = ink.line2;
      if (!only) for (const u of m.turns.slice(1)) {
        const a = Math.round(X(u.s)) - .5;
        if (a < 0 || a > w) continue;
        g.beginPath(); g.moveTo(a, 0); g.lineTo(a, tall); g.stroke();
      }
      if (st.pointer != null && st.pointer >= 0 && st.pointer <= w) {
        g.strokeStyle = ink.line;
        const a = Math.round(st.pointer) - .5;
        g.beginPath(); g.moveTo(a, 0); g.lineTo(a, tall); g.stroke();
      }
      g.save();
      g.beginPath(); g.rect(-BLEED, 0, w + BLEED * 2, tall); g.clip();
      drawWay(g, lo, hi, w, only);
      const words = [], rings = [];
      for (const l of m.lanes) {
        const v = st.lanes.get(l.key);
        if (!v?.o) continue;
        const right = [];
        for (const s of l.spans) {
          if (s.e < lo || s.s > hi) continue;
          const own = !only || s.turn === only, o = v.o * (own ? 1 : .25), x0 = X(s.s), x1 = X(s.e), last = right[s.row] ?? -9;
          // many in the same few pixels are one mark
          if (x1 <= last && !s.live && s.r.id !== st.sel) continue;
          const a = x1 - x0 < 2 ? Math.max(x0, Math.min(last, x0 + 1)) : x0, b = Math.max(a + 2, x1);
          const h = s.row || s.side ? SUB : BAR, y = midOf(s, v) - h / 2;
          mark(g, s, a, b, y, h, o);
          if (s.r.id === st.sel || st.hot?.r.id === s.r.id) rings.push([s, a, b, y, h, o]);
          right[s.row] = b + (b - a > 5 ? 1 : 0);
          if (own) st.hits.push({ s, a, b, y, h });
          if (own && !s.side && v.o > .6) words.push([s, a, b, y]);
        }
      }
      // round the one told below and the one under the pointer, over its
      // neighbours
      g.strokeStyle = ink.fg; g.lineWidth = 1.5;
      for (const [s, a, b, y, h, o] of rings) {
        g.globalAlpha = o * (s.r.id === st.sel ? 1 : .35);
        round(g, a - 2.75, y - 2.75, b - a + 5.5, h + 5.5, (h > 8 ? 3.5 : 2) + 2.5); g.stroke();
      }
      g.globalAlpha = 1;
      drawWords(g, words, w);
      g.restore();
    }
    // one request: the wait before it wrote, its thinking and what it said,
    // each darker than the last; one that failed is an outline
    function mark(g, s, a, b, y, h, o) {
      const r = h > 8 ? 3.5 : 2, w = b - a;
      g.globalAlpha = o;
      g.fillStyle = ink.card;
      round(g, a, y, w, h, r); g.fill();
      if (s.bad) {
        g.strokeStyle = ink.red; g.fillStyle = ink.red; g.lineWidth = 1.25;
        if (w < 5) { g.globalAlpha = o * .8; g.fill(); }
        else { round(g, a + .6, y + .6, w - 1.2, h - 1.2, r - .5); g.stroke(); }
        g.globalAlpha = 1;
        return;
      }
      g.fillStyle = ink.fg;
      if (w < 4) {
        g.globalAlpha = o * (s.say ? .7 : s.think ? THINK : .24);
        g.fill();
        g.globalAlpha = 1;
        return;
      }
      g.save();
      g.clip();
      const at = (ms) => Math.max(a, Math.min(b, X(ms)));
      const put = (x0, x1, k) => { if (x1 > x0) { g.globalAlpha = o * k; g.fillRect(x0, y, x1 - x0, h); } };
      const first = s.think || s.say || s.e;
      put(a, s.think || s.say ? at(first) : b, WAIT);
      if (s.think) put(at(s.think), s.say ? at(s.say) : b, THINK);
      if (s.say) put(at(s.say), b, s.whole ? .7 : SAY);
      if (s.live) { g.fillStyle = ink.green; g.globalAlpha = o; g.fillRect(b - 3, y, 3, h); }
      g.restore();
      g.globalAlpha = 1;
    }
    // the way the conversation went: along the lane it is on, and round a
    // corner to the next model's
    function drawWay(g, lo, hi, w, only) {
      const { way } = st.m;
      let drawn = new Map();
      for (const s of way) {
        const p = s.from;
        if (!p || s.s < lo || p.e > hi) continue;
        if (only && (s.turn !== only || p.turn !== only)) continue;
        const v = st.lanes.get(p.lane.key), u = st.lanes.get(s.lane.key);
        if (!v?.o || !u?.o) continue;
        const x0 = Math.max(-20, Math.min(X(p.e), X(s.s))), x1 = Math.min(w + 20, X(s.s)), y0 = midOf(p, v), y1 = midOf(s, u);
        const hot = s.r.id === st.sel || st.hot?.r.id === s.r.id;
        g.globalAlpha = Math.min(v.o, u.o) * (hot ? .95 : s.moved ? .42 : .2);
        g.strokeStyle = ink.fg;
        g.lineWidth = hot ? 1.5 : 1.25;
        if (y0 === y1) {
          if (x1 - x0 < 1) continue;
          g.beginPath(); g.moveTo(x0, y0); g.lineTo(x1, y1); g.stroke();
          continue;
        }
        // hundreds of changes in the same pixel are one line
        const col = Math.round(x1), was = drawn.get(col);
        if (was && was[0] <= Math.min(y0, y1) && was[1] >= Math.max(y0, y1) && !hot) continue;
        drawn.set(col, was ? [Math.min(was[0], y0, y1), Math.max(was[1], y0, y1)] : [Math.min(y0, y1), Math.max(y0, y1)]);
        const dir = y1 > y0 ? 1 : -1, room = x1 - x0, r = Math.min(7, room / 2, Math.abs(y1 - y0) / 2);
        g.beginPath();
        g.moveTo(x0, y0);
        if (r < 1) { const mid = (x0 + x1) / 2; g.moveTo(mid, y0); g.lineTo(mid, y1); }
        else {
          const mid = x1 - r - Math.min(3, room / 2 - r);
          g.lineTo(mid - r, y0);
          g.quadraticCurveTo(mid, y0, mid, y0 + dir * r);
          g.lineTo(mid, y1 - dir * r);
          g.quadraticCurveTo(mid, y1, mid + r, y1);
          g.lineTo(x1, y1);
        }
        g.stroke();
      }
      g.globalAlpha = 1;
    }
    // why it went there, in a word over the bar, where there is room: a try
    // that failed says how, a model changed says what moved it
    function reason(s) {
      if (s.bad) return s.tr ? x.failWord(s.tr.fail, s.tr.rest) : "";
      if (!s.moved || s.i) return "";
      const d = s.r.dynamic;
      if (d?.phase === "outgrown" || d?.escalateWhy === "outgrown") return t("outgrew its window");
      if (d?.escalated) return t({ loop: "stuck, moved up", retry: "asked again, moved up" }[d.escalateWhy] || "moved up");
      return s.r.rule?.n ? t("Rule {n}", { n: s.r.rule.n }) : "";
    }
    function drawWords(g, words, w) {
      g.font = `10.5px ${ink.font}`;
      g.lineJoin = "round";
      const ends = new Map();
      for (let i = 0; i < words.length; i++) {
        const [s, a, , y] = words[i], text = reason(s);
        if (!text) continue;
        const tw = g.measureText(text).width, next = words.slice(i + 1).find((n) => n[0].lane === s.lane && reason(n[0]));
        const at = Math.max(0, a);
        if (at < (ends.get(s.lane) ?? -9) + 6 || at + tw > w || next && at + tw + 6 > next[1] && !s.bad) continue;
        g.strokeStyle = ink.card; g.lineWidth = 3;
        g.strokeText(text, at, y - 6);
        g.fillStyle = s.bad ? ink.red : ink.muted;
        g.fillText(text, at, y - 6);
        ends.set(s.lane, at + tw);
      }
    }

    // ---------- the hand ----------

    const hit = (e) => {
      const b = cv.getBoundingClientRect(), mx = e.clientX - b.left - BLEED, my = e.clientY - b.top;
      let best = null, near = 6;
      for (const h of st.hits) {
        const dx = Math.max(h.a - mx, 0, mx - h.b), dy = Math.max(h.y - my, 0, my - h.y - h.h), d = Math.hypot(dx, dy);
        if (d < near || d === near && best && h.b - h.a < best.b - best.a) { near = d; best = h; }
      }
      return best;
    };
    // whyOf is why this model has the request, short enough for the card: what
    // the turn was judged to need and what the pick won on, or what moved it
    function whyOf(s) {
      const d = s.r.dynamic, was = s.i && s.own[s.i - 1];
      if (was?.tr) {
        const w = was.lane === s.lane && x.tried(s.r, was.tr);
        return [t("Took over from {model}: {why}.", { model: w ? x.who(w) : was.lane.model, why: x.failWord(was.tr.fail, was.tr.rest) })];
      }
      if (!d || d.phase === "strict") {
        const r = st.full.get(s.r.id);
        if (!r) readWhole(s.r, () => st.hot?.r.id === s.r.id);
        return [r && x.why(r)];
      }
      if (d.phase.startsWith("offload_")) return [t("Side work: a fast model is enough.")];
      if (d.phase !== "within_turn" || d.escalated) return pickWhy(d);
      // the turn's own pick, when this is still that model; else what it took
      // the turn over from, the pick having failed
      const rs = s.turn.rs, own = rs.slice(0, rs.indexOf(s.r)).findLast((r) => !aside(r) && r.dynamic && (r.dynamic.phase !== "within_turn" || r.dynamic.escalated))?.dynamic;
      if (own?.pickedModel === d.pickedModel) return [t("Stays for the rest of the turn."), ...pickWhy(own)];
      const took = st.m.spans.findLast((o) => o.i && !o.side && o.lane === s.lane && rs.includes(o.r) && rs.indexOf(o.r) < rs.indexOf(s.r));
      return [t("Stays for the rest of the turn."), ...took ? whyOf(took) : []];
    }
    function pickWhy(d) {
      if (d.phase === "outgrown" || d.escalateWhy === "outgrown") return [t("The conversation outgrew the model before.")];
      const out = [], n = (d.difficulty || 0).toFixed(1), word = x.taskWord(d.task || "general"), task = word[0].toUpperCase() + word.slice(1), tier = x.tierWord(d.targetTier);
      if (!d.targetTier) out.push(`${task} · ${t("difficulty {n}", { n })}`);
      else if (d.escalated) out.push(t({ loop: "The last turn got stuck: asks for a {tier} model.", retry: "Stopped and asked again: asks for a {tier} model." }[d.escalateWhy] || "The last answer fell short: asks for a {tier} model.", { tier }));
      // a group's own floor asks for its tier whatever the turn needs
      else if (d.floor === d.targetTier && d.floor !== "fast") out.push(t("{task}, difficulty {n}: the group asks for {tier} or stronger.", { task, n, tier }));
      else out.push(t("{task}, difficulty {n}: asks for a {tier} model.", { task, n, tier }));
      if (d.probe) return [...out, t("Its speed wasn't measured lately, so it takes this turn to be timed.")];
      // what it won on, against the best of the others: only what is so, as
      // the order isn't always the scores' (a second provider put next)
      const own = d.top?.find((c) => c.model === d.pickedModel), next = d.top?.filter((c) => c !== own).sort((a, b) => b.total - a.total)[0];
      const won = own && next && own.total >= next.total, bare = (c) => c.total - (c.cache || 0);
      if (d.cacheKept && !(won && bare(own) >= bare(next))) out.push(t("It has this conversation cached."));
      else if (won) {
        const on = [["quality", "task fit"], ["speed", "response speed"], ["cost", "cost"], ["health", "stability"]].map(([k, w]) => [own[k] - next[k], w]).filter(([by]) => by >= .03).sort((a, b) => b[0] - a[0]).slice(0, 2).map(([, w]) => t(w));
        const v = { a: own.total.toFixed(2), b: next.total.toFixed(2), model: next.model.slice(next.model.indexOf("/") + 1) };
        out.push(on.length ? t("Best score, {a} to {b} for {model}: ahead on {what}.", { ...v, what: listNames(on) }) : t("Best score, {a} to {b} for {model}.", v));
      }
      return out;
    }
    // tierOf is the tier of the model this try asked, which isn't the picked
    // one's when that failed and another took over
    function tierOf(s) {
      const d = s.r.dynamic;
      if (!d || s.side) return "";
      if (s.lane === s.own[0].lane) return d.pickedTier;
      return d.top?.find((c) => c.model === s.lane.provider + "/" + s.lane.model)?.tier || s.lane.tier;
    }
    function hush() { tip.hidden = true; hand = null; if (st.hot) { st.hot = null; dirty(); } }
    function hover(e) {
      const h = hit(e), b = cv.getBoundingClientRect();
      st.pointer = e.clientX - b.left - BLEED;
      hand = e;
      dirty();
      if (h?.s !== st.hot) st.hot = h?.s || null;
      cv.style.cursor = h ? "pointer" : st.fit ? "default" : "var(--grab)";
      if (!h) { tip.hidden = true; return; }
      const { s } = h;
      const row = (a, v, cls) => { const n = el("div", cls || ""); n.append(el("span", "", a), el("em", "", v)); return n; };
      tip.replaceChildren(el("b", "", s.lane.model), ...phases(s).map(([k, word, ms]) => { const n = row(t(word), x.took(Math.round(ms))); n.prepend(el("i", k)); return n; }));
      const tier = tierOf(s), why = whyOf(s).filter(Boolean);
      const say = [x.kindOf(s.r), tier ? x.tierWord(tier) : "", s.tr?.effort || "", s.bad && s.tr ? x.failWord(s.tr.fail, s.tr.rest) : ""].filter(Boolean).join(" · ");
      if (say) tip.append(el("p", s.bad ? "bad" : "", say));
      if (why.length) { const box = el("section"); box.append(...why.map((w) => el("p", "", w))); tip.append(box); }
      tip.hidden = false;
      const m = main.getBoundingClientRect(), tw = tip.offsetWidth, th = tip.offsetHeight;
      const left = Math.max(8, Math.min(m.width - tw - 8, e.clientX - m.left + 14));
      const above = b.top + h.y - m.top - th - 10, under = b.top + h.y + h.h - m.top + 10;
      tip.style.transform = `translate(${Math.round(left)}px, ${Math.round(under + th < m.height ? under : Math.max(4, above))}px)`;
    }
    cv.onpointermove = (e) => { if (st.m && !e.buttons && e.pointerType !== "touch") hover(e); };
    cv.onpointerleave = () => { st.pointer = null; hush(); dirty(); };
    // drag follows the hand to where it lets go, wherever that is
    function drag(e, move, end) {
      const to = e.currentTarget;
      to.setPointerCapture?.(e.pointerId);
      const over = (ok) => (ev) => { to.onpointermove = was; to.onpointerup = to.onpointercancel = null; end?.(ev, ok); };
      const was = to.onpointermove;
      to.onpointermove = move;
      to.onpointerup = over(true);
      to.onpointercancel = over(false);
    }
    cv.onpointerdown = (e) => {
      if (e.button || !st.m) return;
      const x0 = e.clientX, a = st.a, b = st.b, h = hit(e), up = body.scrollTop, y0 = e.clientY;
      let far = false;
      drag(e, (ev) => {
        const dx = ev.clientX - x0;
        if (!far && Math.abs(dx) < 4 && Math.abs(ev.clientY - y0) < 4) return;
        far = true;
        hush();
        st.pointer = null;
        cv.style.cursor = "var(--grabbing)";
        body.scrollTop = up - (ev.clientY - y0);
        const by = dx / width() * (b - a);
        to(a - by, b - by);
      }, (ev, ok) => {
        cv.style.cursor = "";
        if (ok && !far && h) select(h.s.r.id);
      });
    };
    cv.ondblclick = (e) => {
      const h = st.m && hit(e);
      if (!h) return st.m && look(st.scope, st.turn);
      const a = st.m.axis.at(h.s.s), b = st.m.axis.at(h.s.e), m = (b - a) * .15;
      to(a - m, b + m);
    };
    // the moment of the axis under the pointer
    const under = (e) => st.a + Math.max(0, Math.min(1, (e.clientX - top.getBoundingClientRect().left) / width())) * (st.b - st.a);
    const wheel = (e) => {
      if (!st.m) return;
      const at = under(e);
      const k = e.deltaMode === 1 ? 16 : 1;
      if (e.ctrlKey || e.metaKey) { e.preventDefault(); e.stopPropagation(); zoom(Math.exp(Math.max(-60, Math.min(60, e.deltaY * k)) * .012), at); return; }
      const dx = (e.shiftKey && !e.deltaX ? e.deltaY : e.deltaX) * k;
      if (!dx || Math.abs(dx) < Math.abs(e.deltaY * k) && !e.shiftKey) return;
      e.preventDefault();
      const by = dx / width() * (st.b - st.a);
      to(st.a + by, st.b + by);
    };
    for (const c of [cv, top]) c.addEventListener("wheel", wheel, { passive: false });
    // WebKit tells a pinch as a gesture, not a wheel
    let pinch = 1;
    for (const c of [cv, top]) {
      c.addEventListener("gesturestart", (e) => { e.preventDefault(); e.stopPropagation(); pinch = 1; }, { passive: false });
      c.addEventListener("gesturechange", (e) => {
        e.preventDefault(); e.stopPropagation();
        if (!st.m || !e.scale) return;
        const at = under(e);
        zoom(pinch / e.scale, at);
        pinch = e.scale;
      }, { passive: false });
    }
    // a task's band opens the task; the whole session is a click away in
    // the head
    const turnAt = (e) => {
      const b = top.getBoundingClientRect(), mx = e.clientX - b.left, my = e.clientY - b.top;
      if (!st.m || st.m.turns.length < 2 || my < RULER - 1) return null;
      return st.m.turns.find((u) => mx >= X(u.s) - 1 && mx <= Math.max(X(u.s) + 3, X(u.e))) || null;
    };
    top.onpointermove = (e) => { top.style.cursor = turnAt(e) ? "pointer" : ""; };
    top.onclick = (e) => { const u = turnAt(e); if (u) look("turn", u.n); };
    // the overview: its window dragged, either end pulled, or a new one drawn
    const grabAt = (e) => {
      const b = over.getBoundingClientRect(), w = b.width - 2, v = (e.clientX - b.left - 1) / w * st.m.axis.end;
      const a = b.left + 1 + st.a / st.m.axis.end * w, z = b.left + 1 + st.b / st.m.axis.end * w;
      const near = Math.min(7, Math.max(3, (z - a) / 3));
      const what = Math.abs(e.clientX - a) <= near ? "a" : Math.abs(e.clientX - z) <= near ? "b" : e.clientX > a && e.clientX < z && !(st.fit && st.scope === "session") ? "in" : "new";
      return { v, what, per: st.m.axis.end / w };
    };
    const CURSOR = { a: "ew-resize", b: "ew-resize", in: "var(--grab)", new: "crosshair" };
    over.onpointermove = (e) => { if (st.m && !e.buttons) over.style.cursor = CURSOR[grabAt(e).what]; };
    over.onpointerdown = (e) => {
      if (e.button || !st.m) return;
      const { v, what, per } = grabAt(e), x0 = e.clientX, a = st.a, b = st.b;
      let far = false;
      drag(e, (ev) => {
        const by = (ev.clientX - x0) * per;
        if (!far && Math.abs(ev.clientX - x0) < 3) return;
        far = true;
        if (what === "in") over.style.cursor = "var(--grabbing)";
        if (what === "a") to(Math.min(a + by, b), Math.max(a + by, b), "session");
        else if (what === "b") to(Math.min(a, b + by), Math.max(a, b + by), "session");
        else if (what === "in") to(a + by, b + by, "session");
        else to(Math.min(v, v + by), Math.max(v, v + by), "session");
      }, (ev, ok) => {
        over.style.cursor = "";
        // a click out of the window brings it there
        if (ok && !far && what === "new" && !(st.fit && st.scope === "session")) to(v - (b - a) / 2, v + (b - a) / 2, "session");
      });
    };
    over.ondblclick = () => st.m && look("session");
    field.onkeydown = (e) => {
      if (!st.m || e.metaKey || e.ctrlKey || e.altKey) return;
      const by = (st.b - st.a) * .2, k = e.key;
      const step = (n) => {
        const list = [...new Set(st.m.spans.filter((s) => st.scope !== "turn" || s.turn === turnNow()).sort((p, q) => p.s - q.s).map((s) => s.r.id))];
        const i = list.indexOf(st.sel), id = list[Math.max(0, Math.min(list.length - 1, i + n))];
        if (id) select(id, true);
      };
      if (k === "ArrowLeft") step(-1);
      else if (k === "ArrowRight") step(1);
      else if (k === "a") to(st.a - by, st.b - by);
      else if (k === "d") to(st.a + by, st.b + by);
      else if (k === "+" || k === "=" || k === "w") zoom(.75);
      else if (k === "-" || k === "s") zoom(1 / .75);
      else if (k === "0") look(st.scope, st.turn);
      else return;
      e.preventDefault();
      e.stopPropagation();
    };
    show.onclick = async (e) => {
      const r = st.sel && st.had.get(st.sel);
      if (!r) return;
      cancelAsk(e);
      try { await x.goTo(r); } catch (err) { statusErr(err); }
    };

    // ---------- its life ----------

    // a request under way grows: a few times a second, only while the sheet
    // is in sight, and in a session of thousands no more than a tenth of
    // the time goes to it
    let rest = 0;
    // the time that passed shows in a word that counts it, and in the
    // drawing once it is half a pixel of the screen. In a session of hours
    // neither comes with every beat
    const wider = () => Math.abs(x.now() - st.drew) / (st.b - st.a) * width() * (devicePixelRatio || 1) >= .5;
    function longer() {
      const by = x.now() - st.told, says = (ms) => x.took(Math.round(ms)) !== x.took(Math.round(ms + by));
      return st.m.spans.some((s) => s.live && (says(s.e - st.m.spans[0].s) || says(phases(s).pop()?.[2] || 0)));
    }
    function beat() {
      if (shown !== self) return;
      if (!ed.isConnected || $("#modal").hidden) return close();
      const from = performance.now();
      if (from < rest || !running() || document.hidden || st.move) return;
      if (wider()) rebuild();
      else if (longer()) grow();
      else return;
      rest = performance.now() + (performance.now() - from) * 9;
    }
    function close() {
      if (shown === self) shown = null;
      clearInterval(tick);
      cancelAnimationFrame(st.frame);
      ro?.disconnect();
      themeEye?.disconnect();
      dark.removeEventListener("change", recolor);
      document.removeEventListener("visibilitychange", dirty);
    }
    shown?.close();
    shown = self;
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    ro = new ResizeObserver(() => { if (st.m) { settle(""); } dirty(); });
    ro.observe(main);
    ro.observe(body);
    themeEye = new MutationObserver(() => { ink = null; headSaid = detailSaid = ""; if (st.m) { settle(""); paintHead(); paintDetail(); } dirty(); });
    themeEye.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "lang", "class", "style"] });
    dark.addEventListener("change", recolor);
    document.addEventListener("visibilitychange", dirty);
    tick = setInterval(beat, calm() ? 400 : 80);
    field.focus({ preventScroll: true });
    load(ask);
    self.state = st;
  }

  window.routeFlow = { open, merge: (rs) => shown?.merge(rs), build, axisOf, stamp, get shown() { return shown; } };
})();
