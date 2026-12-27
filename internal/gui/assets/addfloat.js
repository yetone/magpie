// addToolsFloat: the Providers page's heads stay pinned at the top of
// #view-providers on every width (app.css): the list's (#pvHead: the
// search, Select, Hide accounts, Add provider; chen on Discord) and the
// add sheet's (Back to added, the single search, Custom provider,
// Import…), so none of them scrolls away. Once something scrolls under
// one, .stuck fades in its frosted backdrop. The catalog under the list has
// Custom provider and Import… in its own row, which does scroll away: those
// dock into #pvHead as it goes under (addcatalog.js dockTools). app.js
// renderProviders imports this as the page first draws.
window.addToolsFloat = function () {
  const v = $("#view-providers");
  for (const head of v.querySelectorAll("#pvHead, #addSheet > .row-head")) {
    // where the head stands in the flow: under the last thing drawn before
    // it, else at the top of its box (the view's own scrolls)
    let p = head.previousElementSibling;
    while (p && !p.getClientRects().length) p = p.previousElementSibling;
    const box = head.parentElement, at = p ? p.getBoundingClientRect().bottom + parseFloat(getComputedStyle(p).marginBottom)
      : box.getBoundingClientRect().top + box.clientTop + parseFloat(getComputedStyle(box).paddingTop) - (box === v ? v.scrollTop : 0);
    head.classList.toggle("stuck", !v.hidden && !head.closest("[hidden]") && head.getBoundingClientRect().top - at > 2);
  }
  window.dockTools?.();
};
$("#view-providers").addEventListener("scroll", () => addToolsFloat(), { passive: true });
addEventListener("resize", () => addToolsFloat());
// its height (--head-h) is where the Select bar holds and the room a row
// brought into view stops under
headRoom.observe($("#pvHead"));

// wholeHint: the add sheet's search never cuts its hint off (WJaunita45604
// on X: 输入框里面的提示的字显示不全); app.js calls it as the sheet draws
// the search. The box is as wide as its hint (--hint-w, which app.css
// sizes it by), and where even that has no room, as in a narrow title
// bar, it gives the shorter hint instead.
window.wholeHint = function (q, short) {
  const long = q.placeholder;
  // the box's width says nothing until it is sized by its hint
  const pick = (w) => { if (q.style.getPropertyValue("--hint-w")) q.placeholder = q.offsetWidth >= w ? long : short; };
  // nothing changes in the observer's own turn, a placeholder included:
  // WebKit counts any change there as a loop. The next frame measures,
  // sizes the box and picks; --hint-s keeps the short hint room on a
  // phone-wide row
  let due = 0;
  // the sheet is drawn again at each step of a sign-in: a new box starts at
  // the size last measured, or a frame later its row wrapped and pushed the
  // tiles down
  const size = (at) => { for (const k in at) q.style.setProperty(k, at[k]); };
  const seen = (window.wholeHint.at ||= {});
  size(seen[long]);
  const fit = new ResizeObserver(() => {
    if (!q.isConnected) return fit.disconnect();
    due ||= requestAnimationFrame(() => {
      due = 0;
      const cs = getComputedStyle(q), c = (window.wholeHint.c ||= document.createElement("canvas").getContext("2d"));
      c.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
      const wide = (s) => Math.ceil(c.measureText(s).width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight) + parseFloat(cs.borderLeftWidth) * 2) + 2;
      const w = wide(long);
      size(seen[long] = { "--hint-w": w + "px", "--hint-s": wide(short) + "px" });
      pick(w);
    });
  });
  fit.observe(q);
};

// signInSeen: a sign-in started in the Providers add sheet, or from the same
// tiles under the list, is drawn under the last tile of its section, where a
// press of one seemed to do nothing: the press takes the reader there when it
// is cut off, with room around it for what the sign-in asks next. go:
// scrollOnPurpose of that press, e
window.signInSeen = async function (e, go, id, o) {
  const was = signing, p = startSignIn(id, false, undefined, o), v = $("#view-providers");
  if (!go) return;
  const box = () => $("#addSheet .signing, #pvBelow .signing"), cut = () => box() && cutOff(box(), v);
  const take = () => { if (cut()) box().scrollIntoView({ block: "center" }); arrived(v); };
  // one that asks something first is drawn once its script is in
  if (signing === was) await p;
  take();
  // a plugin's field comes after its first line: again when that cut it off
  // and the reader hasn't moved since
  const at = v.scrollTop;
  await p;
  if (v.scrollTop === at && cut() && scrollOnPurpose(e)) take();
};
