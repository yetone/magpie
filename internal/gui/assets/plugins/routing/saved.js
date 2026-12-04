// What the routing groups saved, said in large type where magpie opens:
// at the foot of the window's sidebar, at the top of the tray panel and
// over the Routing groups page (/api/groups/saved: every group's calls
// against its own priciest member at list prices, a plan's calls too, as
// each group's card says its week). Nothing is shown until they saved a
// cent. Run after app.js, whose helpers (el, t, api, svg, show, mode,
// intlLang, copy) it uses; client.js puts the page's part over the
// groups (routingSavedHero) when it draws them, after every script ran.
(() => {
  const PERIODS = [["7d", "Past 7 days"], ["30d", "Past 30 days"], ["all", "All time"]];
  // what Share copies, the period said in each
  const SHARE = {
    "7d": "magpie's routing groups saved me {saved} in the last 7 days, {pct}% less than always using the priciest model. https://usemagpie.ai",
    "30d": "magpie's routing groups saved me {saved} in the last 30 days, {pct}% less than always using the priciest model. https://usemagpie.ai",
    all: "magpie's routing groups have saved me {saved} so far, {pct}% less than always using the priciest model. https://usemagpie.ai",
  };
  let period = "30d";
  try {
    const p = localStorage.getItem("magpie.savedPeriod");
    if (PERIODS.some(([id]) => id === p)) period = p;
  } catch {}
  // folded: the page's card is one row, the sum and the percent (chen on
  // Discord, 12-04: the card took too much of the page); kept as the period is
  let folded = false;
  try { folded = localStorage.getItem("magpie.savedFolded") === "1"; } catch {}
  const got = {}, at = {};
  const money = (v) => "$" + v.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const savedOf = (s) => (s ? s.alone - s.cost : 0);
  const worth = (s) => !!s && s.calls > 0 && savedOf(s) >= 0.01;
  const pctOf = (s) => (s.alone > 0 ? Math.round((savedOf(s) / s.alone) * 100) : 0);
  const periodWord = (p) => t(PERIODS.find(([id]) => id === p)?.[1] || "Past 30 days");
  const why = (s) => t("What your routing groups' calls cost at list prices, a plan's calls too, against what the same calls would have cost on each group's priciest member alone: {cost} instead of {alone}.", { cost: money(s.cost), alone: money(s.alone) })
    + (s.unpriced > 0 ? " " + t(s.unpriced === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n: s.unpriced }) + "." : "");
  // roll: a figure counts from what it last said to what it says now, fast
  // then settling (the owner, 12-04: 特别牛逼的动效), as every place draws
  // it anew; with motion reduced, or the same figure, it is said at once.
  // shown is what each place last said
  const shown = {};
  const calmNow = () => document.documentElement.dataset.motion === "reduce" || matchMedia("(prefers-reduced-motion: reduce)").matches;
  function roll(node, where, to) {
    const from = shown[where] ?? 0;
    shown[where] = to;
    node.textContent = money(to);
    if (calmNow() || Math.abs(to - from) < 0.01 || document.hidden) return node;
    const t0 = performance.now(), ms = Math.min(900, 520 + 120 * Math.log10(1 + Math.abs(to - from)));
    node.textContent = money(from);
    const step = (now) => {
      if (!node.isConnected) return;
      // a frame's time can be before t0, which is read after it began
      const k = Math.min(1, Math.max(0, (now - t0) / ms)), e = 1 - Math.pow(1 - k, 4); // a strong ease-out
      node.textContent = money(k < 1 ? from + (to - from) * e : to);
      if (k < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
    return node;
  }
  const dayWord = (day) => {
    const [y, m, d] = day.split("-").map(Number);
    return new Date(y, m - 1, d).toLocaleDateString(intlLang(), { month: "short", day: "numeric" });
  };

  // one read of a period at a time, asked again at most once a minute
  // (the server keeps a reading as long); each place is drawn again only
  // when what it says changed
  const flights = {};
  function read(p = period, force) {
    if (flights[p]) return flights[p];
    if (!force && got[p] && Date.now() - at[p] < 60e3) return Promise.resolve(got[p]);
    return (flights[p] = api("groups/saved?period=" + p)
      .then((s) => {
        at[p] = Date.now();
        if (JSON.stringify(s) !== JSON.stringify(got[p])) {
          got[p] = s;
          draw();
        }
        return s;
      }, () => got[p])
      .finally(() => { delete flights[p]; }));
  }
  const seen = () => !document.hidden;
  function draw() {
    drawSide();
    drawPanel();
    drawHero();
  }

  // ---------- a line of the daily sums ----------
  // spark: what each day saved, a line under the sidebar's sum
  function spark(days) {
    const NS = "http://www.w3.org/2000/svg", W = 100, H = 20;
    const s = document.createElementNS(NS, "svg");
    s.setAttribute("class", "sv-spark");
    s.setAttribute("viewBox", `0 0 ${W} ${H}`);
    s.setAttribute("preserveAspectRatio", "none");
    s.setAttribute("aria-hidden", "true");
    const v = days.map((d) => Math.max(0, d.alone - d.cost));
    const max = Math.max(...v, 0);
    if (!(v.length > 1) || !(max > 0)) return s;
    const x = (i) => (i / (v.length - 1)) * W, y = (n) => H - 1.5 - (n / max) * (H - 3);
    const pts = v.map((n, i) => `${x(i).toFixed(2)},${y(n).toFixed(2)}`).join(" ");
    const area = document.createElementNS(NS, "polygon");
    area.setAttribute("points", `0,${H} ${pts} ${W},${H}`);
    area.setAttribute("class", "sv-area");
    const line = document.createElementNS(NS, "polyline");
    line.setAttribute("points", pts);
    line.setAttribute("class", "sv-line");
    s.append(area, line);
    return s;
  }

  // ---------- the window's sidebar ----------
  // at the top of its foot, over Settings: seen beside every page
  let side = null;
  function drawSide() {
    if (mode !== "window") return;
    const foot = $("#side .side-foot");
    if (!foot) return;
    const s = got[period];
    if (!worth(s)) {
      if (side) side.hidden = true;
      return;
    }
    if (!side) {
      side = el("button", "sv-side");
      side.type = "button";
      side.dataset.feature = "routing groups";
      side.onclick = async (e) => {
        e.currentTarget.blur();
        await window.show("groups");
      };
      foot.append(side);
    }
    side.hidden = false;
    side.title = why(s);
    const sub = el("span", "sv-sub");
    sub.append(el("b", "", t("{pct}% less", { pct: pctOf(s) })), " · " + periodWord(period));
    side.replaceChildren(el("span", "sv-k", t("Saved by routing")), roll(el("span", "sv-v"), "side", savedOf(s)), sub, spark(s.days || []));
  }

  // ---------- the tray panel ----------
  // a line over every tab, opening the window's Routing groups
  let strip = null;
  function drawPanel() {
    if (mode !== "panel") return;
    const v = $("#view-agents");
    if (!v) return;
    const s = got[period];
    const was = strip && !strip.hidden;
    if (!worth(s)) {
      if (strip) strip.hidden = true;
      if (was) window.fit?.();
      return;
    }
    if (!strip) {
      strip = el("button", "sv-strip");
      strip.type = "button";
      strip.dataset.feature = "routing groups";
      strip.onclick = (e) => {
        e.currentTarget.blur();
        api("window/main?" + new URLSearchParams({ view: "groups" }), {});
      };
      v.prepend(strip);
    }
    strip.hidden = false;
    // the period in its tooltip: a tray panel is too narrow to say it whole
    strip.title = periodWord(period) + "\n" + why(s);
    strip.replaceChildren(el("span", "sv-k", t("Saved by routing")), el("span", "grow"), roll(el("span", "sv-v"), "panel", savedOf(s)), el("b", "sv-pct", t("{pct}% less", { pct: pctOf(s) })), svg(CHEV_R, 12));
    if (!was) window.fit?.();
  }

  // ---------- over the Routing groups page ----------
  // focus: the group whose own days the chart shows, picked from its row
  // under it (the owner, 12-04: each group's savings and how they went);
  // null for every group's together
  // drawn: what the chart last showed (the period and the group), so a
  // new one sweeps in from the left and the same one drawn again doesn't;
  // rowsIn: the rows came in once, one after another, not on every draw
  let hero = null, focus = null, drawn = "", rowsIn = false;
  function heroBox() {
    if (hero) return hero;
    hero = el("section", "sv-hero");
    hero.dataset.feature = "groups";
    hero.hidden = true;
    // the page shown again draws it, and asks if a minute has gone by
    const v = $("#view-groups");
    if (v) new MutationObserver(() => { if (groupsShown()) { drawHero(); tick(); } }).observe(v, { attributes: true, attributeFilter: ["hidden"] });
    return hero;
  }
  window.routingSavedHero = heroBox;
  // chart: what each day cost beside what it would have on the priciest
  // members, the room between them what routing saved; a pointer over it
  // says the day's
  function chart(days, readout) {
    const NS = "http://www.w3.org/2000/svg", W = 600, H = 88;
    const wrap = el("div", "sv-chart");
    const s = document.createElementNS(NS, "svg");
    s.setAttribute("viewBox", `0 0 ${W} ${H}`);
    s.setAttribute("preserveAspectRatio", "none");
    s.setAttribute("aria-hidden", "true");
    wrap.append(s);
    const n = days.length, max = Math.max(...days.map((d) => d.alone), 0);
    if (!n || !(max > 0)) return wrap;
    const x = (i) => (n === 1 ? W / 2 : (i / (n - 1)) * W), y = (v) => H - 2 - (v / max) * (H - 6);
    const at = (k) => days.map((d, i) => [x(i), y(d[k])]);
    const alone = n === 1 ? [[0, y(days[0].alone)], [W, y(days[0].alone)]] : at("alone");
    const cost = n === 1 ? [[0, y(days[0].cost)], [W, y(days[0].cost)]] : at("cost");
    const p = (pts) => pts.map(([a, b]) => `${a.toFixed(2)},${b.toFixed(2)}`).join(" ");
    const gap = document.createElementNS(NS, "polygon");
    gap.setAttribute("points", p(alone) + " " + p([...cost].reverse()));
    gap.setAttribute("class", "sv-gap");
    const a = document.createElementNS(NS, "polyline");
    a.setAttribute("points", p(alone));
    a.setAttribute("class", "sv-alone");
    const c = document.createElementNS(NS, "polyline");
    c.setAttribute("points", p(cost));
    c.setAttribute("class", "sv-cost");
    s.append(gap, a, c);
    const rule = el("i", "sv-rule");
    rule.hidden = true;
    wrap.append(rule);
    const say = readout.textContent;
    wrap.onpointermove = (e) => {
      const r = wrap.getBoundingClientRect();
      if (!(r.width > 0)) return;
      const i = n === 1 ? 0 : Math.max(0, Math.min(n - 1, Math.round(((e.clientX - r.left) / r.width) * (n - 1))));
      const d = days[i];
      rule.hidden = false;
      rule.style.left = (n === 1 ? 50 : (i / (n - 1)) * 100) + "%";
      readout.textContent = t("{day}: saved {saved}, spent {cost}", { day: dayWord(d.day), saved: money(Math.max(0, d.alone - d.cost)), cost: money(d.cost) });
    };
    wrap.onpointerleave = () => {
      rule.hidden = true;
      readout.textContent = say;
    };
    return wrap;
  }
  // the periods, one control kept across draws so its thumb glides
  let segs = null;
  function periods() {
    if (!segs) {
      segs = el("div", "segs sv-pers");
      for (const [id, name] of PERIODS) {
        const b = el("button", "opt", t(name));
        b.type = "button";
        b.dataset.period = id;
        b.onclick = () => {
          if (id === period) return;
          period = id;
          try { localStorage.setItem("magpie.savedPeriod", id); } catch {}
          draw();
          read(id);
        };
        segs.append(b);
      }
    }
    for (const b of segs.querySelectorAll(".opt")) b.classList.toggle("on", b.dataset.period === period);
    queueMicrotask(() => slide(segs, "savedPeriod"));
    return segs;
  }
  // the chevron at the right end of the card's top row, after Share,
  // folds it to that row and opens it again (chen: where Share is, the
  // rest moved left for it); kept across draws, as the periods are. The
  // card's height and padding glide between the two, never a jump; with
  // motion reduced what opens only fades in
  let fold = null, glided = null;
  function foldButton() {
    if (!fold) {
      fold = el("button", "icon sv-fold");
      fold.type = "button";
      fold.append(svg(CHEV, 14));
      fold.onclick = (e) => {
        // where the card is now, mid-glide too: its height and its padding
        const box = () => { const c = getComputedStyle(hero); return { height: hero.getBoundingClientRect().height + "px", paddingTop: c.paddingTop, paddingBottom: c.paddingBottom, overflow: "hidden" }; };
        const from = box(), was = [...hero.children].slice(1);
        glided?.cancel();
        folded = !folded;
        try { folded ? localStorage.setItem("magpie.savedFolded", "1") : localStorage.removeItem("magpie.savedFolded"); } catch {}
        drawHero();
        if (e.detail === 0) fold.focus({ preventScroll: true });
        else fold.blur();
        // opening is a little slower than folding (exits are quicker)
        const ease = "cubic-bezier(.23, 1, .32, 1)", ms = folded ? 200 : 260;
        if (!folded) for (const n of [...hero.children].slice(1)) n.animate([{ opacity: 0 }, { opacity: 1 }], { duration: ms, easing: ease });
        if (calmNow()) return;
        const to = box();
        fold.firstChild.animate([{ transform: `rotate(${folded ? 180 : 0}deg)` }, { transform: `rotate(${folded ? 0 : 180}deg)` }], { duration: ms, easing: ease });
        if (Math.abs(parseFloat(to.height) - parseFloat(from.height)) < 1) return;
        // folding, what goes stays under the row and fades as the card
        // closes over it, rather than leaving an empty card to shrink
        let out = null;
        if (folded && was.length) {
          out = el("div", "sv-out");
          out.setAttribute("aria-hidden", "true");
          out.inert = true;
          out.append(...was);
          hero.append(out);
          out.animate([{ opacity: 1 }, { opacity: 0 }], { duration: ms * 0.7, easing: ease, fill: "forwards" });
        }
        const g = (glided = hero.animate([from, to], { duration: ms, easing: ease }));
        g.onfinish = g.oncancel = () => {
          out?.remove();
          if (glided === g) glided = null;
        };
      };
    }
    const word = t(folded ? "Unfold" : "Fold");
    fold.title = word;
    fold.setAttribute("aria-label", word);
    fold.setAttribute("aria-expanded", String(!folded));
    return fold;
  }
  function drawHero() {
    if (mode !== "window" || !hero) return;
    const s = got[period];
    // nothing said until a period read saved something; then a period
    // being read, or one that saved nothing, keeps the place and says so
    hero.hidden = !PERIODS.some(([id]) => worth(got[id]));
    if (hero.hidden) return;
    hero.classList.toggle("folded", folded);
    const top = el("div", "sv-top");
    if (folded) {
      // one row: the sum and the percent, the period in its tooltip
      top.append(el("span", "sv-k", t("Saved by routing")));
      if (worth(s)) {
        const sum = roll(el("span", "sv-v"), "hero", savedOf(s));
        sum.title = periodWord(period) + "\n" + why(s);
        top.append(sum, el("b", "sv-pct", t("{pct}% less", { pct: pctOf(s) })));
      } else if (s) top.append(el("span", "sv-none", t("Nothing saved in this period")));
      top.append(el("span", "grow"), foldButton());
      hero.replaceChildren(top);
      return;
    }
    top.append(el("span", "sv-k", t("Saved by routing")), el("span", "grow"), periods());
    if (worth(s)) {
      const share = el("button", "text sv-share", t("Share"));
      share.type = "button";
      share.onclick = (e) => {
        const btn = e.currentTarget;
        btn.blur();
        copy(t(SHARE[period], { saved: money(savedOf(s)), pct: pctOf(s) }), "", btn, t("Copied"));
      };
      top.append(share);
    }
    top.append(foldButton());
    if (!worth(s)) {
      const none = el("div", "sv-none", s ? t("Nothing saved in this period") : "");
      hero.replaceChildren(top, none);
      return;
    }
    const big = roll(el("div", "sv-big"), "hero", savedOf(s));
    big.title = why(s);
    const line = el("div", "sv-sub");
    line.append(el("b", "", t("{pct}% less", { pct: pctOf(s) })), " " + t("than each group's priciest model alone: {cost} spent instead of {alone}", { cost: money(s.cost), alone: money(s.alone) }));
    const all = s.days || [];
    const fg = focus && (s.groups || []).find((g) => g.id === focus && Array.isArray(g.daily) && g.daily.length === all.length);
    if (!fg) focus = null;
    const ofGroup = (g) => all.map((d, i) => ({ day: d.day, cost: g.daily?.[i]?.[0] || 0, alone: g.daily?.[i]?.[1] || 0 }));
    const days = fg ? ofGroup(fg) : all;
    const readout = el("div", "sv-read", fg ? (fg.name || fg.id) + " · " + periodWord(period) : periodWord(period));
    const axis = el("div", "sv-axis");
    if (days.length > 1) axis.append(el("span", "", dayWord(days[0].day)), el("span", "", t("Today")));
    const list = el("div", "sv-groups");
    for (const g of s.groups || []) {
      if (!(savedOf(g) >= 0.01)) continue;
      const on = g.id === focus;
      const row = el("button", "sv-group" + (on ? " on" : ""));
      row.type = "button";
      row.dataset.id = g.id;
      row.setAttribute("aria-pressed", on ? "true" : "false");
      row.title = t("{cost} spent instead of {alone}", { cost: money(g.cost), alone: money(g.alone) });
      // its own days, as the sidebar's line draws them all
      const trend = spark(Array.isArray(g.daily) ? ofGroup(g) : []);
      trend.classList.add("sv-gspark");
      row.append(el("span", "sv-gname", g.name || g.id), el("span", "grow"), trend, el("span", "sv-gsaved", money(savedOf(g))), el("span", "sv-gpct", t("{pct}% less", { pct: pctOf(g) })));
      // the chart over it shows the group's own days; again, every group's
      // (a key's press keeps its place on the row drawn again)
      row.onclick = (e) => {
        focus = on ? null : g.id;
        drawHero();
        if (e.detail === 0) hero.querySelector(`.sv-group[data-id="${CSS.escape(g.id)}"]`)?.focus({ preventScroll: true });
      };
      row.style.setProperty("--i", list.childElementCount);
      list.append(row);
    }
    const graph = chart(days, readout), key = period + "\n" + (fg ? fg.id : "");
    if (key !== drawn) graph.classList.add("sweep");
    drawn = key;
    if (!rowsIn && list.childElementCount) {
      list.classList.add("enter");
      rowsIn = true;
    }
    hero.replaceChildren(top, big, line, readout, graph, axis, ...(list.childElementCount ? [list] : []));
  }

  // ---------- when to read ----------
  const groupsShown = () => mode === "window" && !$("#view-groups")?.hidden;
  function tick(force) {
    if (!seen() || (typeof featuresOff !== "undefined" && (featuresOff.has("routing") || featuresOff.has("groups")))) return;
    read(period, force).catch(() => {});
  }
  if (mode === "window" || mode === "panel") {
    // a moment after the window opens, as the gateway's line at the foot is
    setTimeout(() => tick(), 800);
    setInterval(() => tick(), 60e3);
    addEventListener("focus", () => tick());
    document.addEventListener("visibilitychange", () => tick());
  }
})();
