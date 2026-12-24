// The window's start, loaded last: app.js, the plugins' pages and the
// scripts after app.js are all there, so the first page shown has its
// code (the Usage page's is a plugin's, run after app.js).
// the plugins' pages wired up (kernel.js), before the first is shown
magpie.start();
navHides(); // the pages built-in plugins switched off have, from boot.js
// The window opens on the page the reader last left, as a Mac app comes back
// as it was (molvqingtai, lc on Discord): a page asked for (?view=, a link
// from the tray or a reload) first, then the one kept; a page gateway mode
// leaves out, or one there is no longer, gives way to the first page. In
// gateway mode that is Providers, Agents too while it stays (no agents here).
// the pages the window can open on besides the first (Agents)
const OPEN_VIEWS = ["providers", "plugins", "settings", ...magpie.pages()];
// a page's button pressed before app.js was there (layout.js) is what the
// reader asked for last: the window opens on it, not on the address's page or
// the one kept, and the address names it from then on (show)
const early = window.earlyPress?.();
const earlyView = !early || early.hidden ? "" : early.id === "prefs" ? "settings" : early.dataset.view || "";
function keptView() {
  const asked = earlyView || params.get("view");
  if (asked === "agents" || OPEN_VIEWS.includes(asked)) return asked;
  let v = "";
  try { v = localStorage.getItem("magpie.lastView") || ""; } catch { /* none kept */ }
  // one gateway mode leaves out, show() makes Providers; one left out of the sidebar isn't reopened
  if (navMine().includes(v)) v = "";
  // a plugin's page has no tab yet: pluginpages.js opens it once its tab is there
  startWant = asked || v;
  return OPEN_VIEWS.includes(v) ? v : "";
}
let startWant = "";
const leftView = keptView(), firstView = mode === "window" ? leftView || (navMine().includes("agents") || gatewayMode ? "providers" : "") : "";
// pluginpages.js opens a plugin's page (startWant) while the window is still
// on the page it started on: Providers in gateway mode (Docker, magpie web;
// chen on Discord: a reload of a plugin's page there landed on Providers).
// Both are read before show() keeps the first page as the one left.
const startView = firstView || "agents";
// from the tray panel's More in Plugins (q): Discover, once show() picked the tab (#3579)
if (OPEN_VIEWS.includes(firstView) || earlyView && firstView) show(firstView).then(() => view === "plugins" && params.has("q") && window.pluginQuery?.(params.get("q")));
else if (mode === "window" && !gatewayMode && !sideNav()) slide($("#nav"), "nav");
// in gateway mode the first page is Providers, Agents' tab gone unless none is here
if (gatewayMode) setGatewayMode(true, gatewayWhy);
load();
if (early?.id === "find" && early.getClientRects().length) early.click();
