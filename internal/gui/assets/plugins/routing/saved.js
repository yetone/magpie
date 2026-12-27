// What the routing groups saved, said in large type where magpie opens:
// at the foot of the window's sidebar, at the top of the tray panel and
// over the Routing groups page (/api/groups/saved: every group's calls
// against its own priciest member at list prices, a plan's calls too, as
// each group's card says its week). Nothing is shown until they answered
// a call of a known price; calls that saved nothing say $0.00, as a
// group's line says $0: hidden, a card the setting said was On was gone
// with no word of why (chen on Discord, 12-23). Run after app.js, whose helpers (el, t, api, svg, show, mode,
// intlLang, copy, costInYuan and fx) it uses; client.js puts the page's
// part over the groups (routingSavedHero) when it draws them, after
// every script ran.
(() => {
  const PERIODS = [["7d", "Past 7 days"], ["30d", "Past 30 days"], ["all", "All time"]];
  // what Share's picture says in words, the period said in each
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
  // inSum: what a sum across providers says in Settings' currency, its
  // sign and the figure in it, as app.js's costInYuan() with no provider
  // has every other sum (Norcleeh on Discord, 12-05: ¥ picked, the card
  // said $); the server's figures are in dollars. money says one, as
  // sharecard.js and proof.js do with them; sumIn, the currency and rate
  // a place was drawn in
  const inSum = window.inSum = (v = 0) => (costInYuan() ? ["¥", v * fx.rate] : ["$", v]);
  const money = window.savedMoney = (v) => {
    const [sign, n] = inSum(v);
    return sign + n.toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  };
  const sumIn = () => inSum(1).join(" ");
  const savedOf = (s) => (s ? s.alone - s.cost : 0);
  const known = (s) => !!s && s.calls > 0;
  const worth = (s) => known(s) && savedOf(s) >= 0.01;
  const pctOf = (s) => (s.alone > 0 ? Math.round((savedOf(s) / s.alone) * 100) : 0);
  const periodWord = (p) => t(PERIODS.find(([id]) => id === p)?.[1] || "Past 30 days");
  // lost: the calls that cost more than on the priciest member and why
  // (dearerCalls in group_savings.go), "" for less than a cent; the
  // evidence under a group's row says it too (proof.js)
  const lost = window.savedLost = (s) => (!(s.more >= 0.005) ? "" : t(s.moreInput
    ? (s.moreCalls === 1 ? "{n} call cost {more} more than it would have on the group's priciest member, because of its input." : "{n} calls cost {more} more than they would have on the group's priciest member, because of their input.")
    : (s.moreCalls === 1 ? "{n} call cost {more} more than it would have on the group's priciest member, because of its cached input." : "{n} calls cost {more} more than they would have on the group's priciest member, because of their cached input."), { n: s.moreCalls, more: money(s.more) }));
  const why = (s) => t("What your routing groups' calls cost at list prices, a plan's calls too, against what the same calls would have cost on each group's priciest member alone: {cost} instead of {alone}.", { cost: money(s.cost), alone: money(s.alone) })
    + (s.unpriced > 0 ? " " + t(s.unpriced === 1 ? "{n} call had no known price and is not counted" : "{n} calls had no known price and are not counted", { n: s.unpriced }) + "." : "")
    + (lost(s) ? " " + lost(s) : "");
  // roll: a figure counts from what it last said to what it says now, fast
  // then settling (the owner, 12-04: 特别牛逼的动效), as every place draws
  // it anew; with motion reduced, or the same figure, it is said at once.
  // shown is what each place last said. The figure stands in "Saved {sum}",
  // in its type and colour: alone in large type it read as money spent
  // (_yuchanns_ on X, 12-24: 好几次我误以为花了6000$). Only the figure,
  // .sv-n, counts; the word stays where it is
  const shown = {};
  const calmNow = () => document.documentElement.dataset.motion === "reduce" || matchMedia("(prefers-reduced-motion: reduce)").matches;
  function roll(node, where, to) {
    const from = shown[where] ?? 0, fig = node.fig = el("span", "sv-n", money(to));
    const [before, after] = t("Saved {sum}", { sum: "\0" }).split("\0");
    node.replaceChildren(before, fig, after);
    shown[where] = to;
    node.says = [money(to)];
    if (calmNow() || Math.abs(to - from) < 0.01 || document.hidden) return node;
    const t0 = performance.now(), ms = Math.min(900, 520 + 120 * Math.log10(1 + Math.abs(to - from)));
    fig.textContent = money(from);
    // what it says on the way is as long as one of these (fitSum)
    node.says = [money(to), money(from)];
    const step = (now) => {
      if (!node.isConnected) return;
      // a frame's time can be before t0, which is read after it began
      const k = Math.min(1, Math.max(0, (now - t0) / ms)), e = 1 - Math.pow(1 - k, 4); // a strong ease-out
      fig.textContent = money(k < 1 ? from + (to - from) * e : to);
      if (k < 1) requestAnimationFrame(step);
    };
    requestAnimationFrame(step);
    return node;
  }
  // fitSum: a sum in large type is said whole inside its card (hh0592821
  // on Discord: a big one ran past the Routing groups page's card, and
  // was cut after a period's switch). Its type shrinks to the room the
  // card has, for the longest figure a roll says on the way; at the least
  // size it breaks between its digits instead. A card out of sight has no
  // room to measure: it is fitted when it is seen, and again whenever its
  // width changes (sized, below)
  const LEAST = { hero: 20, side: 14, row: 8 };
  function fitSum(node) {
    if (!node?.says || !node.isConnected) return;
    if (node.fits === "row") return fitRow(node);
    node.style.fontSize = "";
    node.classList.remove("sv-wrap");
    const room = node.clientWidth;
    if (!(room > 0)) return;
    const was = node.fig.textContent, r = document.createRange();
    // the widest of what it says, at the size it has now
    const need = () => {
      let most = 0;
      for (const s of node.says) {
        node.fig.textContent = s;
        r.selectNodeContents(node);
        most = Math.max(most, r.getBoundingClientRect().width, node.scrollWidth);
      }
      node.fig.textContent = was;
      return most;
    };
    const least = LEAST[node.fits] || 14;
    let size = parseFloat(getComputedStyle(node).fontSize);
    // type is not quite in proportion to its size (glyphs snap to pixels),
    // so it is measured again at the size it was given, up to three times
    let w = need();
    for (let i = 0; w > room && i < 3; i++) {
      size = Math.max(least, Math.floor((size * room) / w * 4) / 4 - 0.25);
      node.style.fontSize = size + "px";
      w = need();
      if (size === least) break;
    }
    // still too wide at the least size: it breaks between its digits
    if (w > room) node.classList.add("sv-wrap");
  }
  // in a one-line row (a folded card's, the tray panel's) the label gives
  // way first, to its ellipsis, then the percent's words ("80%" is left,
  // the words in its tooltip and to a screen reader),
  // then the sum's type by a pixel or two, then the percent itself, and
  // only then does the sum's type go on shrinking
  function fitRow(node) {
    const pct = node.parentElement.querySelector(":scope > .sv-pct"), was = node.fig.textContent;
    node.style.fontSize = "";
    const words = pct && (pct.dataset.words ??= pct.textContent);
    const say = (short) => {
      pct.textContent = short || words;
      pct.title = short ? words : "";
      // a role of its own, as a bare <b> takes no name
      for (const [k, v] of [["role", "img"], ["aria-label", words]]) short ? pct.setAttribute(k, v) : pct.removeAttribute(k);
    };
    if (pct) { pct.style.display = ""; say(); }
    if (!(node.clientWidth > 0)) return;
    node.fig.textContent = node.says.reduce((a, b) => (b.length > a.length ? b : a));
    const past = () => node.scrollWidth > node.clientWidth;
    if (pct && past()) say(words.match(/\d+\s*%/)?.[0]);
    const shrink = (least) => {
      for (let i = 0; past() && i < 4; i++) {
        const size = parseFloat(getComputedStyle(node).fontSize);
        if (size <= least) break;
        node.style.fontSize = Math.max(least, Math.floor((size * node.clientWidth) / node.scrollWidth * 4) / 4 - (i ? 0.25 : 0)) + "px";
      }
    };
    shrink(12);
    if (pct && past()) { pct.style.display = "none"; node.style.fontSize = ""; }
    shrink(LEAST.row);
    node.fig.textContent = was;
  }
  // sized: each card's sum fitted again a frame after its width changed
  // (a window resized, the page shown, its narrow layout put on first)
  const widths = new WeakMap();
  const sized = typeof ResizeObserver === "function" ? new ResizeObserver((es) => {
    for (const e of es) {
      const w = Math.round(e.contentRect.width);
      // out of sight (0 wide) is a width too: a sum drawn there is
      // fitted when it comes back, at the width it had before
      if (widths.get(e.target) === w) continue;
      widths.set(e.target, w);
      if (!w) continue;
      requestAnimationFrame(() => fitSum(e.target.querySelector("[data-fit]")));
    }
  }) : null;
  const fitted = (node, where) => {
    node.fits = where;
    node.dataset.fit = where;
    return node;
  };
  // the percent less, the one that travels as a card folds
  const pctTag = (cls, s) => { const b = el("b", cls, t("{pct}% less", { pct: pctOf(s) })); b.dataset.m = "pct"; return b; };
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
  // off: Settings' Routing savings is off, or a small card's × turned it
  // off (chen on Discord, 12-04): none of the three is drawn, nor read for
  // (settings.NoSavings: put on the page's root here from boot.js, before
  // anything is drawn or read, and by sync below; not in theme.js, which
  // is core script at its size budget)
  if (window.bootPrefs?.noSavings) document.documentElement.dataset.savings = "off";
  const off = () => document.documentElement.dataset.savings === "off";
  // cardOff: a small card's × kept the small cards away, the sidebar's
  // and the tray line, and left the Routing groups page's panel be (chen,
  // 12-05; settings.NoSavingsCard, on the root as savings is)
  if (window.bootPrefs?.noSavingsCard) document.documentElement.dataset.savingsCard = "off";
  const cardOff = () => document.documentElement.dataset.savingsCard === "off";
  // panelOff: the Routing groups page's panel's Hide kept that panel away
  // and left the small cards be (chen, 12-06; settings.NoSavingsPanel)
  if (window.bootPrefs?.noSavingsPanel) document.documentElement.dataset.savingsPanel = "off";
  const panelOff = () => document.documentElement.dataset.savingsPanel === "off";
  // groupsOff: the line under each group's Tokens row put away alone, by
  // its right-click Hide this line (client.js) or Settings › General ›
  // Advanced (chen, 12-07; settings.NoGroupSavings), the panel kept
  if (window.bootPrefs?.noGroupSavings) document.documentElement.dataset.groupSavings = "off";
  const groupsOff = () => document.documentElement.dataset.groupSavings === "off";
  // and every group's Tokens row put away by its right-click Hide this
  // line (client.js) or Settings › General › Advanced (chen on Discord,
  // 12-09; settings.NoGroupTokens), marked here as the savings are, since
  // sync is where each settings read lands
  if (window.bootPrefs?.noGroupTokens) document.documentElement.dataset.groupTokens = "off";
  // and the names on Routing and Routing groups left plain words by
  // Settings › General › Advanced › Names open their settings (chen on
  // Discord, 12-15; settings.NoNameLinks): marked here, which runs from
  // the start, as client.js's page is drawn only once it is first shown
  if (window.bootPrefs?.noNameLinks) document.documentElement.dataset.nameLinks = "off";
  // drawnIn: the currency every place was last drawn in
  let drawnIn = "";
  function draw() {
    drawnIn = sumIn();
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

  // ---------- a small card's × ----------
  // a faint × at the card's top right, there while the pointer is over it
  // or focus is in it, and always on a touch screen (routing.css): it
  // hides the small cards alone, the Routing groups page's panel kept
  // (chen, 12-05), and the status line says where they come back. Said
  // with the card gone, not once the setting is written: that waited
  // seconds (chen, 12-18); a write that fails brings the card back and
  // says why over it. The setting is marked in state.settings at once, so
  // a state read or a tick's sync() while the write is out (it keeps
  // state.settings while a write overlaps) doesn't draw the card again
  function closer(box) {
    const x = el("button", "icon sv-x");
    x.type = "button";
    x.title = t("Hide");
    x.setAttribute("aria-label", t("Hide"));
    x.append(svg(CROSS, 12));
    x.onclick = async (e) => {
      e.stopPropagation();
      const was = state.settings?.noSavingsCard;
      box.hidden = true;
      state.settings = { ...state.settings, noSavingsCard: true };
      window.fit?.();
      status(t("Card hidden; Routing savings in Settings › General brings it back"), "ok", 6000);
      try {
        prefs = await writingPrefs(api("settings/savings", { card: false }));
        state.settings = prefs;
      } catch (err) {
        state.settings = { ...state.settings, noSavingsCard: was };
        box.hidden = false;
        window.fit?.();
        statusTErr(err);
        sync();
        return;
      }
      sync();
    };
    return x;
  }

  // ---------- the panel's Hide ----------
  // a text button before the panel's fold: it hides this panel alone, the
  // small cards kept (chen, 12-06), and the status line says where it
  // comes back, as the ×'s does. Only on the open panel's row: folded,
  // the row is the sum and the chevron, and Hide comes and goes with the
  // periods and Share as the panel folds (chen, 12-06). Said with the
  // panel gone, and marked in state.settings at once, as the ×'s is
  // (chen, 12-18)
  function hider() {
    const b = el("button", "text sv-hide", t("Hide"));
    b.type = "button";
    b.onclick = async () => {
      const was = state.settings?.noSavingsPanel;
      hero.hidden = true;
      state.settings = { ...state.settings, noSavingsPanel: true };
      status(t("Panel hidden; Routing savings in Settings › General brings it back"), "ok", 6000);
      try {
        prefs = await writingPrefs(api("settings/savings", { panel: false }));
        state.settings = prefs;
      } catch (err) {
        state.settings = { ...state.settings, noSavingsPanel: was };
        drawHero();
        statusTErr(err);
        sync();
        return;
      }
      sync();
    };
    return b;
  }

  // ---------- the window's sidebar ----------
  // at the top of its foot, over Settings: seen beside every page. A
  // press anywhere on the card but its × folds it to a row of the sum
  // and the percent, and opens it again (chen on
  // Discord, 12-05: the × had come to lie over the fold's chevron, so a
  // folded card couldn't be opened): a button under it all, the card's
  // size, its chevron only a sign of which way it goes. Kept across
  // starts (magpie.savedSideFolded). The card and its × sit side by side
  // in a box, the × on the card's corner, out of its rows
  let side = null, sideBox = null, sideFolded = false, sideChev = null;
  try { sideFolded = localStorage.getItem("magpie.savedSideFolded") === "1"; } catch {}
  function drawSide() {
    if (mode !== "window") return;
    const foot = $("#side .side-foot");
    if (!foot) return;
    const s = got[period];
    if (!known(s) || off() || cardOff()) {
      if (sideBox) sideBox.hidden = true;
      return;
    }
    if (!side) {
      sideBox = el("div", "sv-box sv-sidebox");
      sideBox.dataset.feature = "routing groups";
      side = el("div", "sv-side");
      const go = el("button", "sv-go");
      go.type = "button";
      go.onclick = (e) => {
        sideFolded = !sideFolded;
        try { sideFolded ? localStorage.setItem("magpie.savedSideFolded", "1") : localStorage.removeItem("magpie.savedSideFolded"); } catch {}
        glide(side, sideFolded, drawSide);
        // a key keeps focus on the card; a pointer leaves none behind
        if (e.detail === 0) go.focus({ preventScroll: true });
        else go.blur();
      };
      side.go = go;
      sideChev = el("span", "sv-fold");
      sideChev.setAttribute("aria-hidden", "true");
      sideChev.append(svg(CHEV, 14));
      sideBox.append(side, closer(sideBox));
      foot.append(sideBox);
      sized?.observe(side);
    }
    sideBox.hidden = false;
    side.classList.toggle("folded", sideFolded);
    side.title = why(s);
    const some = worth(s), sum = roll(el("span", "sv-v"), "side", some ? savedOf(s) : 0);
    sum.dataset.m = "sum";
    side.go.setAttribute("aria-label", t("Saved by routing") + " " + money(some ? savedOf(s) : 0) + (some ? ", " + t("{pct}% less", { pct: pctOf(s) }) : "") + " · " + periodWord(period));
    side.go.setAttribute("aria-expanded", String(!sideFolded));
    const head = el("div", "sv-head");
    // folded, the row is the sum and the percent: the sidebar has no room
    // for the label beside them (it was cut to its first letter), and the
    // card's name and tooltip say it
    if (sideFolded) {
      // the card takes the pointer, not the percent in it: its tooltip
      // says the percent's words, which the row can be too narrow for
      if (some) side.title = t("{pct}% less", { pct: pctOf(s) }) + "\n" + side.title;
      head.append(fitted(sum, "row"), ...(some ? [pctTag("sv-pct", s)] : []), sideChev);
      side.replaceChildren(head, side.go);
      fitSum(sum);
      return;
    }
    head.append(el("span", "sv-k", t("Smart routing")), sideChev);
    const sub = el("span", "sv-sub");
    sub.append(...(some ? [pctTag("", s), " · "] : []), periodWord(period));
    side.replaceChildren(head, fitted(sum, "side"), sub, ...(some ? [spark(s.days || [])] : []), side.go);
    fitSum(sum);
  }

  // ---------- the tray panel ----------
  // a line over every tab, opening the window's Routing groups
  let strip = null, stripBox = null;
  function drawPanel() {
    if (mode !== "panel") return;
    const v = $("#view-agents");
    if (!v) return;
    const s = got[period];
    const was = stripBox && !stripBox.hidden;
    if (!known(s) || off() || cardOff()) {
      if (stripBox) stripBox.hidden = true;
      if (was) window.fit?.();
      return;
    }
    // its styles are the Routing page's, read late in the panel
    const css = window.panelStyle?.("plugins/routing/routing.css");
    if (css) return void css.then(drawPanel, () => {});
    if (!strip) {
      stripBox = el("div", "sv-box sv-stripbox");
      stripBox.dataset.feature = "routing groups";
      strip = el("button", "sv-strip");
      strip.type = "button";
      strip.onclick = (e) => {
        e.currentTarget.blur();
        api("window/main?" + new URLSearchParams({ view: "groups" }), {});
      };
      stripBox.append(strip, closer(stripBox));
      sized?.observe(strip);
      v.prepend(stripBox);
    }
    stripBox.hidden = false;
    // the period in its tooltip: a tray panel is too narrow to say it whole
    strip.title = periodWord(period) + "\n" + why(s);
    const sum = fitted(roll(el("span", "sv-v"), "panel", worth(s) ? savedOf(s) : 0), "row");
    strip.replaceChildren(el("span", "sv-k", t("Smart routing")), el("span", "grow"), sum, ...(worth(s) ? [el("b", "sv-pct", t("{pct}% less", { pct: pctOf(s) }))] : []), svg(CHEV_R, 12));
    fitSum(sum);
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
    sized?.observe(hero);
    // the page shown again draws it, and asks if a minute has gone by
    const v = $("#view-groups");
    if (v) new MutationObserver(() => { if (groupsShown()) { sync(); drawHero(); tick(); } }).observe(v, { attributes: true, attributeFilter: ["hidden"] });
    return hero;
  }
  window.routingSavedHero = heroBox;
  // chart: what each day cost beside what it would have on the priciest
  // members, the room between them what routing saved; a pointer over it
  // says the day's. Scaled by both lines: a day whose calls cost more than
  // the priciest would have was drawn over the top (iTialx on X, 12-24)
  function chart(days, readout) {
    const NS = "http://www.w3.org/2000/svg", W = 600, H = 88;
    const wrap = el("div", "sv-chart");
    const s = document.createElementNS(NS, "svg");
    s.setAttribute("viewBox", `0 0 ${W} ${H}`);
    s.setAttribute("preserveAspectRatio", "none");
    s.setAttribute("aria-hidden", "true");
    wrap.append(s);
    const n = days.length, max = Math.max(...days.map((d) => Math.max(d.alone, d.cost)), 0);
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
      const over = d.cost - d.alone, says = { day: dayWord(d.day), saved: money(Math.max(0, -over)), cost: money(d.cost), more: money(over) };
      // a day that cost more than the priciest would have says why, as
      // the evidence does
      readout.textContent = over < 0.005 ? t("{day}: saved {saved}, spent {cost}", says)
        : t(d.input ? "{day}: spent {cost}, {more} more because of input" : "{day}: spent {cost}, {more} more because of cached input", says);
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
  // ---------- folding ----------
  // the page's card and the sidebar's fold to their top row and open
  // again (chen on Discord, 12-04; the owner, 12-04: 这两块是可以折叠的,
  // 要有丝滑的折叠和展开动效), each kept across starts. glide carries a
  // card from how it stands to how redraw leaves it: its height and
  // padding glide; the sum and the percent travel from where they were
  // said to where they are said now, growing or shrinking on the way;
  // what goes fades under the row as the card closes over it (never an
  // empty card shrinking), and what comes fades in; the chevron turns.
  // Each glide starts from where things stand, so a click mid-glide turns
  // it back from there. Folding is quicker than opening (exits are).
  // With motion reduced nothing moves and what opens only fades in
  const EASE = "cubic-bezier(.23, 1, .32, 1)";
  const glides = new WeakMap();
  // the box of a node's text, not of the node: a block's box is as wide as its card
  const textBox = (n) => { const r = document.createRange(); r.selectNodeContents(n); const b = r.getBoundingClientRect(); return b.width > 0 ? b : n.getBoundingClientRect(); };
  const liveOf = (card, m) => [...card.querySelectorAll(`[data-m="${m}"]`)].find((n) => !n.closest(".sv-out, .sv-ghost"));
  function glide(card, folding, redraw) {
    const box = () => { const c = getComputedStyle(card); return { height: card.getBoundingClientRect().height + "px", paddingTop: c.paddingTop, paddingBottom: c.paddingBottom, overflow: "hidden" }; };
    // read before anything is put back: mid-glide, where it is seen
    const from = box(), cr = card.getBoundingClientRect();
    const was = {};
    for (const m of ["sum", "pct"]) { const n = liveOf(card, m); if (n) (was[m] = textBox(n)).said = n.textContent; }
    const top0 = card.firstElementChild, top0r = top0?.getBoundingClientRect();
    const chev = card.querySelector(".sv-fold svg");
    const turn0 = chev ? (() => { const x = getComputedStyle(chev).transform; const m = /matrix\(([^,]+),\s*([^,]+)/.exec(x); return m ? Math.round((Math.atan2(+m[2], +m[1]) * 180) / Math.PI) : 0; })() : 0;
    for (const a of glides.get(card) || []) a.cancel();
    glides.delete(card);
    for (const n of card.querySelectorAll(":scope > .sv-out, :scope > .sv-ghost")) n.remove();
    const old = [...card.children].filter((n) => n !== top0 && !n.matches(".sv-go"));
    redraw();
    const top = card.firstElementChild, ms = folding ? 200 : 260;
    // the label stays where both rows have it (the page's card); the
    // sidebar's folded row has none, so there it fades
    const label = !!(top0?.querySelector(":scope > .sv-k") && top?.querySelector(":scope > .sv-k"));
    const kept = (n) => n.matches(".sv-fold, .grow, [data-m]") || (label && n.matches(".sv-k"));
    const fadeIn = (n, delay = 0) => n.animate([{ opacity: 0 }, { opacity: 1 }], { duration: ms, delay, easing: EASE, fill: "backwards" });
    const anims = [];
    // what comes: the new row's own parts (the periods, Share) and,
    // opening, everything under the row
    for (const n of top.children) if (!kept(n)) anims.push(fadeIn(n, ms * 0.15));
    // (the sum travels instead, but with motion reduced)
    const calm = calmNow();
    if (!folding) for (const n of [...card.children].slice(1)) if (!n.matches(".sv-go") && (calm || !n.matches("[data-m]"))) anims.push(fadeIn(n, ms * 0.1));
    if (calm) return;
    const to = box();
    if (chev) {
      const turn1 = folding ? 0 : 180;
      if (turn0 !== turn1) anims.push(chev.animate([{ transform: `rotate(${turn0}deg)` }, { transform: `rotate(${turn1}deg)` }], { duration: ms, easing: EASE }));
    }
    // what goes: the old row where it stood, its own parts fading (the
    // label and the figures are said by the new one), and, folding, what
    // was under it, under the new row as the card closes over it
    const parts = [];
    if (top0 && top0 !== top && !top0.isConnected && [...top0.children].some((n) => !kept(n))) {
      const g = top0;
      g.classList.add("sv-ghost");
      g.inert = true;
      g.setAttribute("aria-hidden", "true");
      for (const n of g.children) if (kept(n)) n.style.visibility = "hidden";
      Object.assign(g.style, { position: "absolute", margin: "0", left: top0r.left - cr.left - card.clientLeft + "px", top: top0r.top - cr.top - card.clientTop + "px", width: top0r.width + "px" });
      card.append(g);
      parts.push(g);
      anims.push(g.animate([{ opacity: 1 }, { opacity: 0 }], { duration: ms * 0.5, easing: EASE, fill: "forwards" }));
    }
    if (folding && old.length && Math.abs(parseFloat(to.height) - parseFloat(from.height)) >= 1) {
      const out = el("div", "sv-out");
      out.setAttribute("aria-hidden", "true");
      out.inert = true;
      out.append(...old);
      for (const n of out.querySelectorAll("[data-m]")) n.style.visibility = "hidden";
      card.append(out);
      parts.push(out);
      anims.push(out.animate([{ opacity: 1 }, { opacity: 0 }], { duration: ms * 0.7, easing: EASE, fill: "forwards" }));
    }
    const done = () => { for (const p of parts) p.remove(); };
    if (Math.abs(parseFloat(to.height) - parseFloat(from.height)) >= 1) {
      const g = card.animate([from, to], { duration: ms, easing: EASE });
      anims.push(g);
      g.onfinish = g.oncancel = done;
    } else if (parts.length) setTimeout(done, ms);
    // the sum and the percent, from where they were said, measured as
    // the glide starts: the old padding, and in the sidebar's foot the
    // card's top where it stood
    for (const m of ["sum", "pct"]) {
      const n = liveOf(card, m), o = was[m];
      if (!n) continue;
      if (!(o?.width > 0)) { anims.push(fadeIn(n)); continue; }
      const nb = n.getBoundingClientRect(), nt = textBox(n);
      if (!(nt.width > 0 && o.width > 0)) continue;
      // the percent's words can be left out in the row (fitRow): its type's
      // size then, not its width
      const k = o.said === n.textContent ? o.width / nt.width : o.height / nt.height;
      const dx = o.left - nb.left - k * (nt.left - nb.left), dy = o.top + o.height / 2 - nb.top - k * (nt.top - nb.top + nt.height / 2);
      if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5 && Math.abs(k - 1) < 0.01) continue;
      anims.push(n.animate([{ transformOrigin: "0 0", transform: `translate(${dx}px, ${dy}px) scale(${k})` }, { transformOrigin: "0 0", transform: "none" }], { duration: ms, easing: EASE }));
    }
    glides.set(card, anims);
  }
  // the chevron at the end of a card's top row; one kept across draws
  // for each card, as the periods are
  function folder(isFolded, flip) {
    const b = el("button", "icon sv-fold");
    b.type = "button";
    b.append(svg(CHEV, 14));
    b.onclick = (e) => {
      e.stopPropagation();
      flip();
      if (e.detail === 0) b.focus({ preventScroll: true });
      else b.blur();
    };
    b.say = () => {
      const word = t(isFolded() ? "Unfold" : "Fold");
      b.title = word;
      b.setAttribute("aria-label", word);
      b.setAttribute("aria-expanded", String(!isFolded()));
      return b;
    };
    return b;
  }
  let fold = null;
  function foldButton() {
    fold ||= folder(() => folded, () => {
      folded = !folded;
      try { folded ? localStorage.setItem("magpie.savedFolded", "1") : localStorage.removeItem("magpie.savedFolded"); } catch {}
      glide(hero, folded, drawHero);
    });
    return fold.say();
  }
  function drawHero() {
    if (mode !== "window" || !hero) return;
    const s = got[period];
    // nothing said until a period read has a call of a known price; then
    // a period being read, or one that saved nothing, keeps the place and
    // says so
    hero.hidden = off() || panelOff() || !PERIODS.some(([id]) => known(got[id]));
    if (hero.hidden) return;
    hero.classList.toggle("folded", folded);
    const top = el("div", "sv-top");
    if (folded) {
      // one row: the sum and the percent, the period in its tooltip
      top.append(el("span", "sv-k", t("Smart routing")));
      if (worth(s)) {
        const sum = roll(el("span", "sv-v"), "hero", savedOf(s));
        sum.dataset.m = "sum";
        sum.title = periodWord(period) + "\n" + why(s);
        top.append(fitted(sum, "row"), pctTag("sv-pct", s));
      } else if (s) {
        const none = el("span", "sv-none", t("Nothing saved in this period"));
        none.title = periodWord(period) + (known(s) ? "\n" + why(s) : "");
        top.append(none);
      }
      top.append(el("span", "grow"), foldButton());
      hero.replaceChildren(top);
      fitSum(top.querySelector("[data-fit]"));
      return;
    }
    top.append(el("span", "sv-k", t("Smart routing")), el("span", "grow"), periods());
    if (worth(s)) {
      const share = el("button", "text sv-share", t("Share"));
      share.type = "button";
      // a picture of the card, copied, in a sheet that saves it too
      // (sharecard.js); the sentence is what it says to a reader who can't see it
      share.onclick = () => savedShare({ s, when: periodWord(period), text: t(SHARE[period], { saved: money(savedOf(s)), pct: pctOf(s) }) });
      top.append(share);
    }
    top.append(hider(), foldButton());
    if (!worth(s)) {
      const none = el("div", "sv-none", s ? t("Nothing saved in this period") : "");
      if (known(s)) none.title = why(s);
      hero.replaceChildren(top, none);
      return;
    }
    const big = roll(el("div", "sv-big"), "hero", savedOf(s));
    big.dataset.m = "sum";
    big.title = why(s);
    const line = el("div", "sv-sub");
    line.append(pctTag("", s), " " + t("than each group's priciest model alone: {cost} spent instead of {alone}", { cost: money(s.cost), alone: money(s.alone) }));
    const all = s.days || [];
    const fg = focus && (s.groups || []).find((g) => g.id === focus && Array.isArray(g.daily) && g.daily.length === all.length);
    if (!fg) focus = null;
    const ofGroup = (g) => all.map((d, i) => ({ day: d.day, input: d.input, cost: g.daily?.[i]?.[0] || 0, alone: g.daily?.[i]?.[1] || 0 }));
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
      // the chart over it shows the group's own days, and how its figure
      // was worked out unfolds under it (proof.js); again, every group's
      // (a key's press keeps its place on the row drawn again)
      row.onclick = (e) => {
        const was = focus;
        focus = on ? null : g.id;
        drawHero();
        window.savedProof?.moved(hero, period, was, focus);
        if (e.detail === 0) hero.querySelector(`.sv-group[data-id="${CSS.escape(g.id)}"]`)?.focus({ preventScroll: true });
      };
      row.style.setProperty("--i", list.childElementCount);
      list.append(row);
      const proof = window.savedProof && on ? window.savedProof.box(g, period) : null;
      if (window.savedProof) row.setAttribute("aria-expanded", String(!!proof));
      if (proof) {
        row.setAttribute("aria-controls", proof.id);
        list.append(proof);
      }
    }
    const graph = chart(days, readout), key = period + "\n" + (fg ? fg.id : "");
    if (key !== drawn) graph.classList.add("sweep");
    drawn = key;
    if (!rowsIn && list.childElementCount) {
      list.classList.add("enter");
      rowsIn = true;
    }
    hero.replaceChildren(top, fitted(big, "hero"), line, readout, graph, axis, ...(list.childElementCount ? [list] : []));
    fitSum(big);
  }

  // ---------- when to read ----------
  const groupsShown = () => mode === "window" && !$("#view-groups")?.hidden;
  function tick(force) {
    sync();
    // with the small cards away, only the Routing groups page shows it,
    // and with its panel away too, nothing does
    if (!seen() || off() || (cardOff() && (panelOff() || !groupsShown())) || (typeof featuresOff !== "undefined" && (featuresOff.has("routing") || featuresOff.has("groups")))) return;
    read(period, force).catch(() => {});
  }
  // sync: Routing savings as the settings this view last read say
  // (settings.NoSavings, Settings › General's, NoSavingsCard, a small
  // card's ×, NoSavingsPanel, the Routing groups page's panel's Hide, and
  // NoGroupSavings, each group's saving line's,
  // here or in another window or browser): the page's root
  // marked, the widgets drawn again or hidden, and read for at once when
  // they come back. Settings › General calls it as its save lands, app.js's
  // load as each state read lands (a focus looks before the read it starts
  // has landed), and a tick and the groups page shown again look
  function sync() {
    // none until a state is read (applyPrefs.painted): till then the
    // root is as boot.js said
    const s = typeof applyPrefs === "function" && applyPrefs.painted ? state.settings : null;
    if (s?.noGroupTokens) document.documentElement.dataset.groupTokens = "off";
    else if (s) delete document.documentElement.dataset.groupTokens;
    if (s && !!s.noNameLinks !== (document.documentElement.dataset.nameLinks === "off")) {
      if (s.noNameLinks) document.documentElement.dataset.nameLinks = "off";
      else delete document.documentElement.dataset.nameLinks;
      window.routingNameLinks?.();
    }
    if (!s || (!!s.noSavings === off() && !!s.noSavingsCard === cardOff() && !!s.noSavingsPanel === panelOff() && !!s.noGroupSavings === groupsOff())) {
      // the currency moved since (a rate read after the first draw)
      if (drawnIn && drawnIn !== sumIn()) draw();
      return;
    }
    const root = document.documentElement.dataset;
    if (s.noSavings) root.savings = "off";
    else delete root.savings;
    if (s.noSavingsCard) root.savingsCard = "off";
    else delete root.savingsCard;
    if (s.noSavingsPanel) root.savingsPanel = "off";
    else delete root.savingsPanel;
    if (s.noGroupSavings) root.groupSavings = "off";
    else delete root.groupSavings;
    draw();
    if (!off()) tick(true);
  }
  window.routingSavedShown = sync;
  // Settings' currency or the rate changed: said again in it, as the
  // Usage page's costs are (renderCosts)
  document.addEventListener("magpie-costs-changed", () => { if (drawnIn && drawnIn !== sumIn()) draw(); });
  if (mode === "window" || mode === "panel") {
    // a moment after the window opens, as the gateway's line at the foot is
    setTimeout(() => tick(), 800);
    setInterval(() => tick(), 60e3);
    addEventListener("focus", () => tick());
    document.addEventListener("visibilitychange", () => tick());
  }
})();
