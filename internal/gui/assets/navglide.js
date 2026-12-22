// The open page's shape in the sidebar (app.js navTopGo) goes to the row
// picked on its spring (NAV_SPRING), worked out ahead in 60ths of a second
// and played as an animation of the shape's own: a transform the
// compositor moves, so a page that takes its time coming in leaves it
// smooth, as the sub-rows' shape (a transition) is, and no frame reads the
// sidebar's layout for it (jimlee0824v2 on X: switching pages dropped
// frames, the Library's sub-rows didn't). A press that changes its mind
// turns it with the speed it has, read from the plan. app.js's navTopStep
// waits for the spring and any fold above to end, then puts it on its row.
// Imported by app.js as the sidebar is made (layoutNav); until it has
// come, a switch puts the shape on its row at once.
const STEP = 1000 / 60;

// the spring from where the shape is to the row's rest, a step at a time
function plan(ty, th) {
  const k = (2 * Math.PI / NAV_SPRING.response) ** 2, c = 4 * Math.PI * NAV_SPRING.damping / NAV_SPRING.response;
  let { y, vy, h, vh } = navTop;
  const at = [{ y, vy, h, vh }];
  // a few small steps a frame keep the spring true; three seconds at most
  for (let n = 0; n < 180; n++) {
    for (let i = 0, d = STEP / 4000; i < 4; i++) {
      vy += (k * (ty - y) - c * vy) * d;
      y += vy * d;
      vh += (k * (th - h) - c * vh) * d;
      h += vh * d;
    }
    if (Math.abs(ty - y) < 0.25 && Math.abs(vy) < 4 && Math.abs(th - h) < 0.25 && Math.abs(vh) < 4) break;
    at.push({ y, vy, h, vh });
  }
  at.push({ y: ty, vy: 0, h: th, vh: 0 });
  return at;
}

// where the shape is on its way, and how fast, without asking the layout
function now(t) {
  const p = navTop.plan;
  if (!p) return;
  const f = Math.max(0, (t - p.t0) / STEP), i = Math.min(Math.floor(f), p.at.length - 1), j = Math.min(i + 1, p.at.length - 1), u = Math.min(1, f - i);
  for (const key of ["y", "vy", "h", "vh"]) navTop[key] = p.at[i][key] + (p.at[j][key] - p.at[i][key]) * u;
}

self.navTopSend = (hl, row) => {
  const t = performance.now();
  now(t);
  const ty = navTopLands(row), th = row.offsetHeight, at = plan(ty, th);
  for (const a of navTop.plan?.runs || []) a.cancel();
  // at rest where it goes; the animation draws the way there
  Object.assign(navTop, { y: ty, h: th, vy: 0, vh: 0 });
  navTopDraw(hl);
  const ms = (at.length - 1) * STEP, runs = [hl.animate(at.map((p) => ({ transform: `translateY(${p.y}px)` })), { duration: ms, easing: "linear" })];
  // a height of its own only when it changes: a transform alone stays on the compositor
  if (at.some((p) => Math.abs(p.h - th) > 0.25)) runs.push(hl.animate(at.map((p) => ({ height: p.h + "px" })), { duration: ms, easing: "linear" }));
  navTop.plan = { row, t0: t, at, end: t + ms, runs };
};
