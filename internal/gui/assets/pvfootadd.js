// Add provider at the foot of Providers' list, while Settings › General ›
// Advanced's Add button under the provider list is on (chen on Discord,
// 12-16, who added in place at the list's end): it unrolls the add sheet
// there, under the list, and the view goes down with it, as it did before
// the button went to the page's head. app.js reads this once the setting
// is on (pvFootLay), so it weighs nothing on the core.
window.pvFootClick = (e) => {
  const view = $("#view-providers"), sheet = $("#addSheet");
  if (!adding) {
    $("#pvEnd").after(sheet);
    adding = true; reEdit(null);
    return unrollAtFoot(view, sheet, e);
  }
  if (sheetAtFoot()) return pvToFootSheet(view, sheet, e);
  $("#addProvider").click(); // open under the head: the head's button takes the view to it
};
// pvToFootSheet: with the sheet open at the list's foot, the view down to it
window.pvToFootSheet = function (view, sheet, e) {
  sheet.querySelector(".find")?.focus(NO_SCROLL);
  if (!scrollOnPurpose(e, 700)) return;
  glideTo(view, Math.min(view.scrollTop + sheet.getBoundingClientRect().top - view.getBoundingClientRect().top - 12, view.scrollHeight - view.clientHeight));
};
// the foot's button steps aside while the sheet is in sight, and paints the
// page's ground only while rows scroll under it: at the list's end it is
// the label alone, as on a plain page (Antony Starr on Discord: a band of
// its own over the picture)
new IntersectionObserver(([en]) => {
  $("#pvFoot").classList.toggle("away", !en.target.hidden && en.isIntersecting);
}, { root: $("#view-providers") }).observe($("#addSheet"));
new IntersectionObserver(([en]) => {
  $("#pvFoot").classList.toggle("over", !en.isIntersecting);
}, { root: $("#view-providers") }).observe($("#pvEnd"));

// unrollAtFoot grows the sheet at the list's foot (pvFootAdd), scrolling
// the view by the room it has made until its top is 12px under the view's;
// the reader scrolling takes over
function unrollAtFoot(view, sheet, e) {
  const from = view.scrollTop, room = view.scrollHeight - view.clientHeight;
  const to = Math.max(from, Math.min(from + sheet.getBoundingClientRect().top - view.getBoundingClientRect().top - 12, room));
  const h = sheet.offsetHeight;
  // how tall the sheet is when it reaches the view's foot, where the view
  // can start to move: from there the view goes down as it grows
  const x0 = Math.max(0, h - (room - from));
  const go = scrollOnPurpose(e, ROW_OPEN.ms + 300); // opened by a click, not by code
  if (!h || calm()) { if (go) view.scrollTop = to; return; }
  const pad = getComputedStyle(sheet);
  sheet.style.overflow = "hidden";
  const grow = sheet.animate([
    { height: "0px", paddingTop: "0px", paddingBottom: "0px" },
    { height: h + "px", paddingTop: pad.paddingTop, paddingBottom: pad.paddingBottom },
  ], { duration: ROW_OPEN.ms + 60, easing: `cubic-bezier(${ROW_OPEN.ease})` });
  for (const c of sheet.children) {
    c.animate([{ opacity: 0, transform: "translateY(-6px)" }, { opacity: 1, transform: "none" }],
      { duration: 260, delay: 40, easing: "cubic-bezier(.23, 1, .32, 1)", fill: "backwards" });
  }
  // what the view is at once the sheet starts at no height: a page that
  // was scrolled to its end is clamped shorter (WebKit), not moved by the reader
  let set = view.scrollTop;
  const follow = () => {
    if (!go || Math.abs(view.scrollTop - set) > 2) return; // the reader took it
    const done = grow.playState === "finished";
    view.scrollTop = Math.round(from + (to - from) * (done ? 1 : Math.min(1, Math.max(0, sheet.offsetHeight - x0) / (h - x0))));
    set = view.scrollTop; // as far as there was room for
    if (!done) requestAnimationFrame(follow);
  };
  const end = () => { sheet.style.overflow = ""; };
  grow.finished.then(() => { end(); follow(); }, end);
  requestAnimationFrame(follow);
}
