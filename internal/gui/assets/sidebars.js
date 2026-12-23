// Each sidebar box's overlay bar, as a Mac's (app.css .side-bar): a short
// window's sidebar keeps no bar beside its pages, and a thin one is laid
// over the box while it scrolls and fades once it stops. The edge with more
// past it fades out too (more-above, more-below), so a row cut at the
// foot's line reads as the list going on. Pulled past an end, the thumb is
// squeezed against it by as much, as a Mac's is. Imported by app.js once the
// sidebar is set up; moved out of app.js to keep the core's budget.
const side = $("#side");
if (side) for (const box of side.querySelectorAll(".side-scroll, .side-foot")) {
  const bar = document.createElement("div");
  bar.className = "side-bar";
  bar.setAttribute("aria-hidden", "true");
  bar.hidden = true;
  const thumb = document.createElement("i");
  bar.append(thumb);
  side.append(bar);
  let fade = 0;
  const place = () => {
    const ch = box.clientHeight, sh = box.scrollHeight;
    bar.hidden = !ch || sh <= ch + 1;
    // the foot is laid from its end (app.css): scrollTop 0 there
    const from = bar.hidden ? 0 : getComputedStyle(box).flexDirection === "column-reverse" ? sh - ch : 0;
    const at = box.scrollTop + from;
    // the edge with more past it fades out (app.css), so a row cut there
    // reads as the list going on, not as tucked under the foot's line
    // (LeptonBit on X: Extend's name cut in half over Settings' tabs)
    box.classList.toggle("more-above", !bar.hidden && at > 1);
    box.classList.toggle("more-below", !bar.hidden && at < sh - ch - 1);
    if (bar.hidden) return;
    bar.style.top = box.offsetTop + "px";
    bar.style.height = ch + "px";
    // WebKit says how far the box is pulled past an end (scrollTop under 0
    // or over its most)
    const max = sh - ch, held = Math.min(max, Math.max(0, at));
    const h = Math.max(8, Math.max(24, Math.round(ch * ch / sh)) - Math.round(Math.abs(at - held)));
    const y = Math.round((ch - h) * held / max);
    thumb.style.height = h + "px";
    thumb.style.transform = `translateY(${y}px)`;
  };
  const rest = () => { clearTimeout(fade); fade = setTimeout(() => { if (!bar.matches(":hover") && !bar.classList.contains("drag")) bar.classList.remove("on"); }, 900); };
  box.addEventListener("scroll", () => { place(); if (bar.hidden) return; bar.classList.add("on"); rest(); }, { passive: true });
  bar.addEventListener("pointerleave", rest);
  // a click on the bar off the thumb pages the box toward it, as a Mac's does
  bar.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    if (e.target !== thumb) {
      const r = thumb.getBoundingClientRect();
      box.scrollTop += (e.clientY < r.top ? -1 : 1) * box.clientHeight * 0.9;
      return;
    }
    bar.setPointerCapture(e.pointerId);
    bar.classList.add("drag");
    const y0 = e.clientY, top0 = box.scrollTop;
    const per = (box.scrollHeight - box.clientHeight) / Math.max(1, box.clientHeight - thumb.offsetHeight);
    const move = (m) => { box.scrollTop = top0 + (m.clientY - y0) * per; };
    const end = () => {
      bar.removeEventListener("pointermove", move);
      bar.removeEventListener("pointerup", end);
      bar.removeEventListener("pointercancel", end);
      if (bar.hasPointerCapture(e.pointerId)) bar.releasePointerCapture(e.pointerId);
      bar.classList.remove("drag");
      rest();
    };
    bar.addEventListener("pointermove", move);
    bar.addEventListener("pointerup", end);
    bar.addEventListener("pointercancel", end);
  });
  if (window.ResizeObserver) {
    const ro = new ResizeObserver(place);
    ro.observe(box);
    new MutationObserver(() => { for (const c of box.children) ro.observe(c); place(); }).observe(box, { childList: true, subtree: true });
  }
  addEventListener("resize", place);
  place();
}
