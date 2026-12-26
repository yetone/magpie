// Discover's kinds (the owner, 11-23: 切换下面的 Tab 的时候，不要直接把上面
// 的推荐榜删掉，而是丝滑地滚动到下面去). A kind picked, or a shelf's See all,
// keeps the week's picks above and glides the page until the kind bar is at
// its top. plugins.js imports this when its page first draws, so it weighs
// nothing on the core.
//
// A kind gets room at the page's end, after the install bar and the footer
// (pm-room, Discover's own: app.js's view-room is trimmed as the page
// scrolls): a view's height when it is picked, so the page never jumps up
// as a short kind is drawn, trimmed to what the bar at the top needs once
// the glide is done; All keeps only what holds the view where it is. Never
// more than that: a long kind needs none, so whatever way the kind came
// (the Agents page's More in Plugins, a wheel during the glide), the page's
// next scroll or draw takes the rest, and the end is the last card, the
// install bar and the footer (WaiooT on X: a view's height of nothing above
// the bar under Agents).
// The glide is our own, the strong ease-in-out of a move on screen, under
// 300ms, the same in both engines; a wheel or drag on the way takes over.
// Reduced motion goes there at once.
//
// A strip held at the top already never moves (chen on Discord: 切换的时候,
// 内容会上下来回抖动, 甚至会把这行按钮顶出页面): the kind, or the origin,
// picked is drawn from its first card, right under it, in the same frame.
// What moved it: the room taken away before the new list was in the page
// (the view fell to its top), the browser keeping the install bar where it
// was as a long list came in above it (1,100px down), and the draw keeping a
// shelf of the kind just left. And Partners, above the strip: under All and
// the partner's own kind only, so it comes and goes with the pick, and the
// view put back at the scroll it had left the strip Partners' height down
// (115px) until the glide took it up again (chen, A002). So it is the strip
// that is put back where it was on screen, not the scroll.
(() => {
  const box = el("div", "pm-room");
  box.setAttribute("aria-hidden", "true");
  box.hidden = true;
  let roomH = 0, roomKind = "", picked = "\n", from = null, busy = false, heard = null;
  const set = (h) => {
    roomH = Math.max(0, Math.ceil(h));
    box.hidden = !roomH;
    box.style.height = roomH ? roomH + "px" : "";
  };
  // only the room that keeps the view where it is now
  const keep = (page) => page.scrollTop + page.clientHeight - (contentEnd(page) - roomH);
  const trim = (page) => {
    if (box.isConnected) set(keep(page));
  };
  // where the page's scroll puts the kind bar at its top: where the bar
  // is held as the page scrolls under it (plugins.css .pm-hold .pm-bar,
  // under the page's own held tabs when those are in the page), from where
  // it sits in the page, not where it is held now. A held box is held
  // under its view's padding
  const barTop = (page, bar) => {
    const was = bar.style.position;
    bar.style.position = "static";
    const at = bar.getBoundingClientRect().top;
    bar.style.position = was;
    const held = (parseFloat(getComputedStyle(bar).top) || 0) + (parseFloat(getComputedStyle(page).paddingTop) || 0);
    return Math.round(page.scrollTop + at - page.getBoundingClientRect().top - page.clientTop - held);
  };
  // no more room than the bar at the top needs, nor less than keeps the
  // view where it is; a glide on its way keeps what it was given
  const fit = (page) => {
    if (busy || !roomH || !box.isConnected) return;
    const bar = page.querySelector(".pm-bar");
    const need = bar && roomKind ? barTop(page, bar) + page.clientHeight - (contentEnd(page) - roomH) : 0;
    set(Math.min(roomH, Math.max(need, keep(page))));
  };
  // cubic-bezier(.77, 0, .175, 1): the curve's t for x, then its y
  const c = (t, a, b) => 3 * a * t * (1 - t) ** 2 + 3 * b * t * t * (1 - t) + t ** 3;
  const inOut = (x) => {
    let lo = 0, hi = 1, t = x;
    for (let i = 0; i < 24; i++) { t = (lo + hi) / 2; if (c(t, 0.77, 0.175) < x) lo = t; else hi = t; }
    return c(t, 0, 1);
  };
  const done = (page) => { busy = false; arrived(page); trim(page); };
  window.pmGlide = {
    // a glide on its way (tests wait for it to land before the next click)
    get busy() { return busy; },
    // drawBody places it after the shelves on every draw. A kind or an
    // origin newly picked is drawn with a view's height of room, so a short
    // list never pulls the page up; land, or the glide's end, trims it.
    room(kind, page, origin = "") {
      // a kind's tab, or a shelf's See all: heard once the page has drawn
      // the kind picked (its handler runs first, the click bubbling here)
      if (page && heard !== page) {
        heard = page;
        page.addEventListener("click", (e) => {
          if (e.target.closest?.(".pm-bar .pm-kinds .opt, .pm-sec[data-kind] .pm-more")) pmGlide.to(e, page);
        });
        page.addEventListener("scroll", () => fit(page), { passive: true });
      }
      const pick = kind + "\n" + origin;
      if (pick !== picked && page) {
        // the strip about to be drawn again: where it is on screen, and
        // whether it is held at the top
        const bar = page.querySelector(".pm-bar");
        from = { scroll: page.scrollTop, at: bar?.getClientRects().length ? bar.getBoundingClientRect().top : null, held: !!bar && page.scrollTop >= barTop(page, bar), kind: picked.split("\n")[0] !== kind };
        set(Math.max(roomH, page.clientHeight));
        // the browser's own scroll anchoring sits this draw out: it runs
        // after the frame's callbacks, so it is let back in at the next one
        page.style.overflowAnchor = "none";
        requestAnimationFrame(() => requestAnimationFrame(() => { page.style.overflowAnchor = ""; }));
      }
      picked = pick;
      roomKind = kind;
      // once drawn: a glide this draw starts (its click is heard after it)
      // is busy by then, and keeps it
      if (roomH && page) requestAnimationFrame(() => fit(page));
      return box;
    },
    // the body drawn: after a pick the strip is where it was on screen,
    // whatever came or went above it; one held at the top is at that place,
    // the new list's start under it. A view at its top stays there for an
    // origin: no glide follows, and what came in above is to be seen.
    land(page) {
      if (!from) return false;
      const bar = page.querySelector(".pm-bar"), was = from;
      from = null;
      let at = was.scroll;
      if (bar && was.at !== null) {
        const top = Math.max(0, barTop(page, bar));
        if (was.held) at = top;
        else if (at >= 1 || was.kind) at = Math.max(0, Math.min(top, page.scrollTop + bar.getBoundingClientRect().top - was.at));
      }
      if (Math.abs(page.scrollTop - at) >= 1) page.scrollTop = at;
      arrived(page);
      return true;
    },
    to(e, page) {
      if (!scrollOnPurpose(e, 2500)) return requestAnimationFrame(() => trim(page));
      if (busy) return; // a pick during a glide: it goes on, to the same place
      busy = true;
      requestAnimationFrame(() => {
        const bar = page.querySelector(".pm-bar");
        if (!bar) { busy = false; return trim(page); }
        const to = barTop(page, bar);
        const from = page.scrollTop, d = to - from;
        const short = Math.ceil(to + page.clientHeight - contentEnd(page));
        if (short > 0 && box.isConnected) set(roomH + short);
        if (Math.abs(d) < 2) return done(page);
        if (calm()) { page.scrollTop = to; return done(page); }
        const t0 = performance.now(), ms = 280;
        let last = from;
        const step = (now) => {
          if (Math.abs(page.scrollTop - last) > 1) { busy = false; arrived(page); return fit(page); } // the reader took over
          const p = Math.min(1, (now - t0) / ms);
          page.scrollTop = last = Math.round(from + d * inOut(p));
          if (p < 1) requestAnimationFrame(step);
          else done(page);
        };
        requestAnimationFrame(step);
      });
    },
  };
})();

// Discover's strip of kinds, and Installed's (the .pm-bar over its list),
// held at the top of the view as the cards scroll (the owner, 12-20;
// plugins.css .pm-hold): whether it is held now (its band shown), its
// height (the room a control reached with Tab stops under) and the view's
// padding, which its band reaches over and never past. plugins.js makes
// the bar again on every draw; the one in the page is watched. And the
// other end: whether Discover's install box is held at the view's foot,
// over the cards, or in its place (.rest), where its strip paints nothing.
(() => {
  const page = document.getElementById("view-plugins");
  if (!page) return;
  let bar = null, box = null, list = null, padTop = 0, padFoot = 0;
  const room = new ResizeObserver(() => hold(true));
  const hold = (measure) => {
    const now = page.querySelector(".pm-bar");
    if (now !== bar) {
      if (bar) room.unobserve(bar);
      if (now) room.observe(now);
      bar = now;
      measure = true;
    }
    // what the box is in is watched too: it moves with all that is above it
    const foot = page.querySelector(".pm-manual");
    if (foot !== box) {
      if (list !== foot?.parentElement) {
        if (list) room.unobserve(list);
        list = foot?.parentElement || null;
        if (list) room.observe(list);
      }
      box = foot;
      measure = true;
    }
    if (measure) {
      page.classList.toggle("pm-hold", !!bar);
      const cs = getComputedStyle(page);
      padTop = parseFloat(cs.paddingTop) || 0;
      padFoot = parseFloat(cs.paddingBottom) || 0;
      for (const [k, v] of [["pt", cs.paddingTop], ["pl", cs.paddingLeft], ["pr", cs.paddingRight]]) page.style.setProperty("--pm-" + k, v);
      if (bar) page.style.setProperty("--pm-held-h", bar.offsetHeight + "px");
    }
    // held: at the top it is held at (under the view's top padding), the
    // page scrolled
    const stuck = !!bar && page.scrollTop > 0 && bar.getBoundingClientRect().top - page.getBoundingClientRect().top - page.clientTop - padTop <= (parseFloat(getComputedStyle(bar).top) || 0) + 0.5;
    bar?.classList.toggle("stuck", stuck);
    page.classList.toggle("pm-barheld", stuck);
    // held, the box is as low as the view's padding lets it be
    if (box) box.classList.toggle("rest", box.getBoundingClientRect().bottom < page.getBoundingClientRect().top + page.clientTop + page.clientHeight - padFoot - 0.5);
  };
  room.observe(page);
  // a draw puts a new bar in, or takes it out (another tab, a search)
  new MutationObserver(() => {
    if (page.querySelector(".pm-bar") !== bar || page.querySelector(".pm-manual") !== box) hold();
  }).observe(page, { childList: true, subtree: true });
  page.addEventListener("scroll", () => hold(), { passive: true });
  hold(true);
})();
