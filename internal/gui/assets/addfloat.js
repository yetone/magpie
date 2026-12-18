// addToolsFloat: the add sheet's head (Back to added, the single search,
// Custom provider, Import…) stays pinned at the top of #view-providers on
// every width so the back button and search never scroll away; once tiles
// scroll under it, .stuck fades in its frosted backdrop (app.css).
// app.js renderAdd imports this as the sheet first opens.
window.addToolsFloat = function () {
  const v = $("#view-providers"), head = v.querySelector("#addSheet:not([hidden]) > .row-head");
  if (!head) return;
  head.classList.toggle("stuck", !v.hidden && head.getBoundingClientRect().top - head.parentElement.getBoundingClientRect().top > 2);
};
$("#view-providers").addEventListener("scroll", () => addToolsFloat(), { passive: true });
addEventListener("resize", () => addToolsFloat());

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
