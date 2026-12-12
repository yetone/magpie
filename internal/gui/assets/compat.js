// The page runs in the system's WebKit: on macOS 12 that can be Safari
// 15.0's (#220), older than what the rest of the code was written against.
// Loaded before every other script, this fills in the few built-ins they
// use that came later, each only where it is missing. The syntax the
// scripts may use is held by tests/old-webkit.test.cjs.

// Safari 15.4
if (!Array.prototype.at) {
  Object.defineProperty(Array.prototype, "at", {
    configurable: true, writable: true,
    value(i) { i = Math.trunc(i) || 0; if (i < 0) i += this.length; return this[i]; },
  });
}
if (!Array.prototype.findLast) {
  Object.defineProperty(Array.prototype, "findLast", {
    configurable: true, writable: true,
    value(f, self) { for (let i = this.length - 1; i >= 0; i--) if (f.call(self, this[i], i, this)) return this[i]; },
  });
}
if (!Array.prototype.findLastIndex) {
  Object.defineProperty(Array.prototype, "findLastIndex", {
    configurable: true, writable: true,
    value(f, self) { for (let i = this.length - 1; i >= 0; i--) if (f.call(self, this[i], i, this)) return i; return -1; },
  });
}
if (!Object.hasOwn) {
  Object.defineProperty(Object, "hasOwn", {
    configurable: true, writable: true,
    value: (o, k) => Object.prototype.hasOwnProperty.call(o, k),
  });
}
// the page only copies plain data (what the API sent), so JSON is enough
if (!window.structuredClone) {
  window.structuredClone = (v) => (v === undefined ? v : JSON.parse(JSON.stringify(v)));
}
// Safari 16: overscroll-behavior. A box app.js marks .holds, wheeled past
// an end, would scroll the page; it keeps the wheel here instead
if (!CSS.supports("overscroll-behavior-y", "contain")) addEventListener("wheel", (e) => {
  const b = e.target.closest?.(".holds");
  if (b && e.deltaY && (e.deltaY < 0 ? b.scrollTop < 1 : b.scrollTop >= b.scrollHeight - b.clientHeight - 1)) e.preventDefault();
}, { passive: false });
// WebKit keeps every el.animate() for as long as it is on the document's
// timeline: finished, its element gone, it is never collected (windy on
// Discord: the window's process grew by GBs; Routing starts dozens a
// second, ~33MB a minute in a WKWebView, flat with this). One that has no
// effect left, finished with no fill, cancelled, or replaced by a later
// one, leaves the timeline a second on, paused where it ended. One that
// fills forwards is kept until it is replaced, so it still shows its end.
{
  const animate = Element.prototype.animate;
  if (animate) Element.prototype.animate = function (...x) {
    const a = animate.apply(this, x);
    const off = () => setTimeout(() => { try { if (a.playState === "finished") a.startTime = null; if (a.playState !== "running") a.timeline = null; } catch {} }, 1000);
    const keep = /^(forwards|both)$/.test(a.effect?.getTiming().fill);
    if (keep) a.addEventListener("remove", off, { once: true });
    a.finished.then(keep ? null : off, off);
    return a;
  };
}
