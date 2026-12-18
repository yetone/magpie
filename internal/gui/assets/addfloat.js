// addToolsFloat: the Providers page's heads stay pinned at the top of
// #view-providers on every width (app.css): the list's (#pvHead: the
// search, Select, Hide accounts, Add provider; chen on Discord) and the
// add sheet's (Back to added, the single search, Custom provider,
// Import…), so none of them scrolls away. Once something scrolls under
// one, .stuck fades in its frosted backdrop. app.js renderProviders
// imports this as the page first draws.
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
  const fit = new ResizeObserver(() => {
    if (!q.isConnected) return fit.disconnect();
    due ||= requestAnimationFrame(() => {
      due = 0;
      const cs = getComputedStyle(q), c = (window.wholeHint.c ||= document.createElement("canvas").getContext("2d"));
      c.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
      const wide = (s) => Math.ceil(c.measureText(s).width + parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight) + parseFloat(cs.borderLeftWidth) * 2) + 2;
      const w = wide(long);
      q.style.setProperty("--hint-w", w + "px");
      q.style.setProperty("--hint-s", wide(short) + "px");
      pick(w);
    });
  });
  fit.observe(q);
};
