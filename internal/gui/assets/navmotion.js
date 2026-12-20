// The sidebar's icons (and the Library part bars' marks) each play once as the pointer comes onto their row:
// a page's, a sub-list's, Settings' gear (navmotion.css has what each one
// acts out). Imported with navlamp.js, when the pointer first comes over
// the sidebar. A row plays again only once it has finished and the pointer
// has come back; a touch, a coarse pointer or reduced motion (the system's
// or Settings' own, calm() in app.js) never plays it.
const css = document.createElement("link");
const ready = new Promise((ok) => { css.onload = css.onerror = ok; });
css.rel = "stylesheet";
css.href = "navmotion.css";
document.head.append(css);

// the sidebar's rows, and the Library's MCP and Skills part bars' options
// (plugins/library/client.js partsBar), which carry the sidebar's marks
const ROW = ".nav-sub > .nav-s, body.side-nav :is(#nav > button[data-view], #prefs), .lib-parts > .opt";
const ICON = ":scope > :is(svg, .nav-ic, .nav-s-ic)";
const fine = matchMedia("(hover: hover) and (pointer: fine)");
let over = null;

function play(row) {
  const ic = row.querySelector(ICON);
  if (!ic || ic.classList.contains("nav-play") || !fine.matches || calm()) return;
  ic.classList.add("nav-play");
  // the parts start once the stylesheet is in; the icon is at rest again
  // when the last of them has finished
  ready.then(() => requestAnimationFrame(() => {
    const runs = ic.getAnimations ? ic.getAnimations({ subtree: true }) : [];
    Promise.all(runs.map((a) => a.finished.catch(() => {}))).then(() => ic.classList.remove("nav-play"));
  }));
}

document.addEventListener("pointerover", (e) => {
  const row = e.pointerType === "touch" || !e.target.closest ? null : e.target.closest(ROW);
  if (row === over) return;
  over = row;
  if (row) play(row);
}, { passive: true });
document.documentElement.addEventListener("pointerleave", () => { over = null; });
// the row the pointer is already on when this loads
const now = document.querySelectorAll(":hover");
for (let i = now.length - 1; i >= 0; i--) if (now[i].matches(ROW)) { over = now[i]; play(now[i]); break; }
