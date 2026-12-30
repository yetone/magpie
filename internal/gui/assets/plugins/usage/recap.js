// The year in review (0x0717_ on X: 「会有2026 recap相关的年度报告吗」):
// one sheet over the Overview of a year's calls, from /api/usage/recap
// (usageapi.RecapOf, docs/subsystems/gui-shell.md): its calls, tokens and
// cost, the days it was used and the busiest one, and the models, agents
// and providers with the most tokens. Every figure is the Usage page's
// own, read on this computer; nothing here is sent anywhere. page.js
// imports this the first time the Overview's button is pressed, so it
// weighs nothing on the page until then.
(() => {
  const lang = () => (typeof intlLang === "function" ? intlLang() : undefined);
  const dateOf = (s) => {
    const [y, m, d] = s.split("-").map(Number);
    return new Date(y, m - 1, d).toLocaleDateString(lang(), { month: "short", day: "numeric" });
  };
  // the year a recap opens on: this one, except in January, when the
  // year just ended is the one to look back on (the server offers it
  // when it has a call, else gives this one)
  const yearNow = usageReviewYear;
  const read = (year) => api("usage/recap?year=" + year + usageZoneQ());

  // a list's rows as the Overview's: a logo, the name and its calls, its
  // share of the year's tokens, the tokens, the cost
  const rows = (shares, total) => {
    const box = el("div", "list");
    for (const g of shares) {
      const r = el("div", "row stat us-bars");
      r.append(icon(g.icon || "generic"));
      const who = el("div", "who");
      who.append(el("div", "name", g.name || g.id), el("div", "sub", t(g.calls === 1 ? "{n} call" : "{n} calls", { n: g.calls })));
      const share = el("div", "share"), fill = el("i");
      fill.style.width = Math.max(1.5, (100 * usageTokens(g)) / total).toFixed(1) + "%";
      share.append(fill);
      const num = el("div", "num");
      num.append(el("b", "", fmtN(usageTokens(g))));
      r.append(who, share, num, el("div", "cost", fmtCost(g) || ""));
      box.append(r);
    }
    return box;
  };

  function sheet(rc) {
    const ed = el("div", "editor us-recap");
    const head = el("div", "ehead");
    head.append(el("b", "", t("{year} in review", { year: rc.year })));
    if (rc.years?.length > 1) {
      const seg = el("div", "segs");
      for (const y of rc.years) {
        const b = el("button", "opt" + (y === rc.year ? " on" : ""), String(y));
        b.type = "button";
        b.onclick = (e) => {
          e.stopPropagation();
          if (y !== rc.year) open(y, b);
        };
        seg.append(b);
      }
      head.append(el("span", "grow"), seg);
    }
    ed.append(head);
    if (!rc.calls) {
      const none = el("section", "stats empty");
      none.append(el("div", "none", t("No calls in {year}", { year: rc.year })));
      ed.append(none);
    } else {
      // where the year's calls begin and end: Jan 1 only when they did
      ed.append(el("p", "rc-span", dateOf(rc.from) + " – " + dateOf(rc.to)));
      const stats = el("section", "stats");
      const tile = (n, label, sub, title) => {
        const k = el("div", "kpi");
        k.append(el("b", "", n), el("span", "", label));
        // a line in parts wraps between them, as the Overview's tiles do
        if (Array.isArray(sub)) {
          const s = el("small", "parts");
          s.append(...usageParts(sub));
          k.append(s);
        } else if (sub) k.append(el("small", "", sub));
        if (title) k.title = title;
        stats.append(k);
      };
      tile(String(rc.calls), t(rc.calls === 1 ? "call" : "calls"));
      // the cache's tokens are said whether the total counts them or not:
      // the tray panel's always does, so its 30 days can read as more than
      // the year here (Sheldon43725597 on X)
      const cache = cacheOf(rc), inOut = t("{a} in · {b} out", { a: fmtN(rc.input), b: fmtN(rc.output) });
      tile(fmtN(usageTokens(rc)), t(cache && usageWithCache ? "tokens with cache" : "tokens"), cache ? [inOut, t("{a} cache", { a: fmtN(cache) })] : inOut);
      // a year of calls none of which has a price shows no cost, not $0
      const cost = fmtCost(rc);
      if (cost) tile(cost, t("cost"), rc.unpriced ? unpricedCalls(rc.unpriced) : "", rc.unpriced ? unpricedCallsWhy(rc.unpriced) : "");
      const b = rc.busiest;
      tile(String(rc.days), t("days used"), b ? t("Busiest: {day}", { day: dateOf(b.date) }) : "", b ? t(b.calls === 1 ? "{n} call" : "{n} calls", { n: b.calls }) : "");
      stats.style.setProperty("--rc-n", stats.childElementCount);
      ed.append(stats);
      const total = Math.max(1, usageTokens(rc));
      // ranked and cut as the tokens are counted here (usageWithCache)
      const top = usageWithCache ? rc.with_cache : rc;
      for (const [key, shares] of [["Models", top.models], ["Agents", top.agents], ["Providers", top.providers]]) {
        if (!shares?.length) continue;
        const h = el("div", "row-head");
        h.append(el("span", "label", t(key)));
        ed.append(h, rows(shares, total));
      }
    }
    const bar = el("div", "bar");
    const ok = el("button", "text primary", t("Close"));
    ok.onclick = cancelAsk;
    const play = el("button", "text", t("Play recap"));
    play.onclick = (e) => {
      cancelAsk(e);
      playUsageYear(rc.year);
    };
    bar.append(play, el("span", "grow"), ok);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    // the three lists' bars start at one place, as the Overview's do, and
    // go under the names where there is no room beside them
    const lists = [...ed.querySelectorAll(".list")];
    if (lists.length) {
      const line = () => lists[0].isConnected && lineUpBars([lists]);
      line();
      // the sheet grows out of the button (openModal): measured while it
      // does, the columns are a third of their width and every row is
      // stacked, so they are measured again at full size
      Promise.all($("#modal").firstElementChild.getAnimations().map((a) => a.finished)).then(line, line);
      fit.disconnect();
      lists.forEach((b) => fit.observe(b));
    }
  }
  const fit = new ResizeObserver((es) => {
    const lists = es.map((e) => e.target).filter((b) => b.isConnected);
    if (lists.length && es.some((e) => Math.abs(e.contentRect.width - (e.target.usW || 0)) > 0.5)) lineUpBars([[...lists[0].parentElement.querySelectorAll(":scope > .list")]]);
  });

  // the read that is out, and the dialog that was up when it was asked for
  let asking = null;
  // first: opened from the Overview, not a year picked in the sheet
  async function open(year, from, first) {
    if (asking && asking.on === confirmAsk) return;
    const mine = asking = { on: confirmAsk };
    // the sheet it was picked in has been closed: it doesn't come back
    const gone = () => asking !== mine || confirmAsk !== mine.on;
    from?.classList.add("busy");
    try {
      let rc = await read(year);
      // January's look back at a year with no call is this year's
      if (first && !rc.calls && rc.years?.[0] > rc.year) rc = await read(rc.years[0]);
      if (!gone()) sheet(rc);
    } catch (e) {
      if (!gone()) status(e.message, "err");
    } finally {
      from?.classList.remove("busy");
      if (asking === mine) asking = null;
    }
  }

  window.usageRecap = { open: (b) => open(yearNow(), b, true), yearNow };
})();
