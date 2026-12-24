// The loading bird's flight over the skeleton's bars (skelBird in app.js,
// which sets its gate and reads this the first time it flies): it drops
// onto a bar, hops from bar to bar while the page is read, lets the held
// reads in at its third landing, and flies off once no bar is left.
window.skelFly = async function (release) {
  const b = el("div", "sk-bird roam");
  b.innerHTML = BIRD;
  document.body.append(b);
  let x = 0, y = 0, f = 1, r = 0, sx = 1, sy = 1;
  const put = (o) => { ({ x = x, y = y, f = f, r = r, sx = sx, sy = sy } = o); b.style.transform = `translate(${x}px,${y}px) rotate(${r * f}deg) scale(${f * sx},${sy})`; };
  // on: the bar it is about; with that gone, its content in, it ends early
  const tween = (ms, fn, ease = (t) => t, on = document) => new Promise((ok) => {
    const t0 = performance.now();
    const step = (now) => { const t = Math.min(1, (now - t0) / ms); fn(ease(t), t); t < 1 && on.isConnected ? requestAnimationFrame(step) : ok(); };
    requestAnimationFrame(step);
  });
  const easeIn = (t) => t * t * t, easeOut = (t) => 1 - (1 - t) ** 3;
  // where on a bar it lands: somewhere along it, clear of its ends
  const spot = (s) => { const q = s.getBoundingClientRect(); return { x: q.left + Math.min(14, q.width / 3) + Math.random() * Math.max(0, q.width - 2 * Math.min(14, q.width / 3)), y: q.top }; };
  // the next bar: the nearest one after this one, and back to the first
  const next = (s) => {
    const seen = skelSeen().filter((t) => t !== s);
    if (!seen.length || !s?.isConnected) return seen[0];
    const after = seen.filter((t) => s.compareDocumentPosition(t) & Node.DOCUMENT_POSITION_FOLLOWING);
    return after[0] || seen[0];
  };
  let s = next(null), quiet = false;
  if (!s) return void (b.remove(), release(), (skelFlying = false));
  try {
    let at = spot(s);
    put({ x: at.x - 24, y: at.y - 40, f: 1 });
    b.animate([{ opacity: 0 }, { opacity: 1 }], 120);
    await tween(300, (e, t) => put({ x: at.x - 24 + 24 * t, y: at.y - 40 + 40 * e, sx: 1 - .05 * t, sy: 1 + .08 * t }), easeIn, s);
    // the bars gone mid-drop: it fades, never flying over the content
    if (!s.isConnected && !next(s)) return void (quiet = true);
    for (let hops = 0, lands = 0; hops < 400; hops++) {
      // it lands: the bar dips under it and springs back. One gone as it
      // came has its content in: on to the next, no landing there
      if (s.isConnected) {
        s.animate([{ transform: "none" }, { transform: "translateY(3px)", offset: .3 }, { transform: "translateY(-1.2px)", offset: .6 }, { transform: "translateY(.4px)", offset: .8 }, { transform: "none" }], { duration: 560, easing: "ease-out" });
        await tween(130, (e) => put({ y: at.y + 3 * e, sx: 1 + .14 * e, sy: 1 - .18 * e }), easeOut, s);
        await tween(90, (e) => put({ y: at.y + 3 * (1 - e), sx: 1.14 - .14 * e, sy: .82 + .18 * e }), easeIn, s);
        // third landing: held reads go in; it stands while the page fills,
        // and leaves only when no bar is left
        if (++lands === 3) {
          const held = skelWaiting;
          release();
          if (held) await new Promise((ok) => setTimeout(ok, 160));
        }
      }
      const to = birdOff() ? null : next(s);
      if (!to) break;
      const from = { x, y }, go = spot(to), h = 16 + Math.min(40, Math.hypot(go.x - from.x, go.y - from.y) * .15);
      put({ f: go.x >= from.x ? 1 : -1 });
      await tween(340, (e, t) => {
        put({ x: from.x + (go.x - from.x) * t, y: from.y + (go.y - from.y) * t - h * 4 * t * (1 - t), sx: 1 - .06 * Math.sin(Math.PI * t), sy: 1 + .12 * Math.sin(Math.PI * t), r: (t - .5) * 20 });
      }, undefined, to);
      put({ r: 0, sx: 1, sy: 1 });
      s = to; at = { x, y };
    }
  } finally {
    release();
    // nothing left to stand on: it flies off, up and away
    if (quiet) await b.animate([{ opacity: 1 }, { opacity: 0, transform: b.style.transform + " scale(.6)" }], { duration: 150, easing: "cubic-bezier(.23, 1, .32, 1)", fill: "forwards" }).finished;
    b.dataset.flap = "";
    const from = { x, y };
    if (!quiet) await tween(480, (e) => put({ x: from.x + (innerWidth + 60 - from.x) * e, y: from.y - (from.y + 80) * e, f: 1, r: -14, sx: 1, sy: 1 }), easeIn);
    b.remove();
    skelFlying = false;
    skelSince = 0;
  }
};
// skelKeep: accounts drawn anew as their numbers come (redrawAccounts) keep
// the bars of those still to come: the bird may be on them, or on its way
window.skelKeep = function (old, list) {
  const bars = (l) => [...l.querySelectorAll(".aq:has(> .skeleton)")].map((q) => [q.closest(".acc").dataset.accountId, q]), were = new Map(bars(old));
  for (const [user, q] of bars(list)) if (were.has(user)) q.replaceWith(were.get(user));
};
