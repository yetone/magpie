// modalPin: the field being typed in stays where the reader left it on the
// screen. app.js imports this with the first dialog and calls keep at each
// change of one, so it weighs nothing on the core. Only the reader's wheel,
// touch, press or scroll key moves the field; a redraw drawn short before its
// rows come in, or a scroll no one asked for, is put back (CattenLinger on X,
// KDE: the provider editor jumped up as he typed in its proxy field, an engine
// with no scroll anchoring to put it back). A field not seen whole where it is
// held is let be revealed. The reader's window lasts its next few frames too,
// as a page's does (frameWin): where the frame after the wheel took longer than
// the window, its scroll was heard after it and put back. A trackpad's coast is
// theirs as well (flings). away: they scrolled the field out of sight, so it
// stays there till they type in it. The Mac's WebKit brings the focused field
// back to the middle at a later layout, a pointer passing over a row is enough,
// and just after a wheel too: against the wheel's way, or right to the middle.
// still: a field focused with the sheet to stay (focusStill: a Save refused, at
// the foot of the editor) and out of sight is away from the start. way is null
// till the reader scrolls or types, and a scroll that shows it is WebKit's.
modalPin = { el: null, y: 0, top: 0, way: 0, away: false, until: 0, down: false, frames: { n: 0, cap: 0 }, typed: typedField, keep: keepPin, still: pinStill };
function typedField(a) { return !!a?.matches?.("textarea, input:not([type=checkbox], [type=radio], [type=button], [type=submit], [type=range], [type=color], [type=file])"); }
function pinScroller(a) {
  for (let x = a?.parentElement; x && x.id !== "modal"; x = x.parentElement) if (/auto|scroll/.test(getComputedStyle(x).overflowY)) return x;
  return null;
}
const pinDepth = (a, s) => a.getBoundingClientRect().top - s.getBoundingClientRect().top - s.clientTop;
function pinField(a) {
  const s = typedField(a) && $("#modal").contains(a) && pinScroller(a);
  modalPin.el = s ? a : null;
  modalPin.away = false;
  modalPin.way = 0;
  if (s) { modalPin.y = pinDepth(a, s); modalPin.top = s.scrollTop; }
  return s;
}
const pinWhole = (a, s, y) => y >= 0 && y + a.offsetHeight <= s.clientHeight;
function pinStill(a) {
  const s = pinField(a);
  if (s && !pinWhole(a, s, modalPin.y)) { modalPin.away = true; modalPin.way = null; }
}
const readerMoves = () => modalPin.down || performance.now() < Math.max(modalPin.until, flingUntil) || frameOpen(modalPin.frames) || frameOpen(flingFrames);
function keepPin() {
  const a = modalPin.el;
  if (!a) return;
  if (a !== document.activeElement || !a.isConnected) { modalPin.el = null; return; }
  const s = pinScroller(a);
  if (!s) return;
  const y = pinDepth(a, s), by = y - modalPin.y, gone = s.scrollTop - modalPin.top, theirs = readerMoves();
  const mid = Math.abs(2 * y + a.offsetHeight - s.clientHeight) <= 2;
  // a wheel or a finger may be heard after the scroll it made: it gives back
  // what was put back just before it, as on a page (givesBack), but not the
  // engine's own to the middle
  const back = (to) => { const from = s.scrollTop; s.scrollTop = to; if (!theirs && !mid && Math.abs(gone) >= 1) puttingBack(s, from, true); };
  if (modalPin.away && Math.abs(by) >= 0.5 && Math.abs(gone) >= 0.5 && (!theirs || (pinWhole(a, s, y) && (mid || modalPin.way === null || modalPin.way * gone < 0)))) return back(modalPin.top);
  if (theirs) modalPin.away = !pinWhole(a, s, y);
  if (theirs || modalPin.away || Math.abs(by) < 0.5 || !pinWhole(a, s, modalPin.y)) { modalPin.y = y; modalPin.top = s.scrollTop; return; }
  back(s.scrollTop + by);
}
{
  const m = $("#modal");
  const free = (ms) => { modalPin.until = Math.max(modalPin.until, performance.now() + ms); modalPin.frames = frameWin(); countFrames(); };
  m.addEventListener("wheel", (e) => { modalPin.way = Math.sign(e.deltaY); free(600); }, { capture: true, passive: true });
  m.addEventListener("touchstart", () => { modalPin.down = true; modalPin.way = 0; }, { capture: true, passive: true });
  const here = () => { modalPin.away = false; modalPin.way ??= 0; };
  // a press in a field places its caret; one elsewhere (a scrollbar, a
  // button) is the reader's, and what it does too
  m.addEventListener("pointerdown", (e) => {
    if (typedField(e.target)) return here();
    modalPin.down = true;
    modalPin.el = null;
  }, true);
  // a finger's pointer is canceled as it starts to scroll, the finger still down
  const up = (e) => { if (modalPin.down && !e.touches?.length && !(e.type === "pointercancel" && e.pointerType === "touch")) { modalPin.down = false; free(400); } };
  for (const ev of ["pointerup", "pointercancel", "touchend", "touchcancel"]) addEventListener(ev, up, true);
  // typed in, the field is held again at once, End pressed just before or not
  const typing = () => { here(); modalPin.until = 0; modalPin.frames = SHUT; };
  m.addEventListener("keydown", (e) => {
    if (/^(Shift|Control|Alt|Meta)$/.test(e.key)) return;
    here();
    // typing in the field holds it; a key that moves the focus or scrolls
    // is the reader's (Tab, Page Up, Enter on a button; Home and End, which
    // on a Mac go to the ends of the fields)
    if (!typedField(e.target) || /^(Tab|Enter|Escape|PageUp|PageDown|Home|End|ArrowUp|ArrowDown)$/.test(e.key)) return free(600);
    typing();
    if (modalPin.el !== e.target) pinField(e.target);
  }, true);
  m.addEventListener("beforeinput", typing, true); // pasted from a menu, dictated
  // a field the reader moved to, its reveal included, once it is shown
  m.addEventListener("focusin", (e) => { if (!modalRefocus) requestAnimationFrame(() => document.activeElement === e.target && !(modalPin.el === e.target && modalPin.way === null) && pinField(e.target)); }, true);
  m.addEventListener("scroll", keepPin, true);
}
{
  // the field that had the focus before this was here
  const a = document.activeElement;
  requestAnimationFrame(() => document.activeElement === a && !modalPin.el && pinField(a));
}
