// Run at the start of the body, before any UI can paint. app.js may still
// be downloading when the header appears, so its layout must already match
// the browser, desktop window or tray panel.
(function () {
  var mode = new URLSearchParams(location.search).get("mode") || "window";
  var web = !!(window.bootPrefs && window.bootPrefs.web);
  document.body.classList.add(mode);
  if (window.bootPrefs && window.bootPrefs.reduceMotion) window.holdStill(true);
  if (web) document.body.classList.add("web");
  // A page's button or Find pressed while app.js was still on its way (a slow
  // link to `magpie web`, a slow computer) did nothing. It is kept for
  // start.js, until anything else is pressed or typed, and for 5s; not when a
  // link opened the window on something to confirm, which it would cover.
  // Pressed with app.js there it is done already
  var early = null;
  function press(e) {
    early = e.type === "click" && !window.openSettings && e.target.closest && e.target.closest("#prefs, #find, #nav button[data-view]");
    if (early) early = { b: early, at: performance.now() };
  }
  var heard = mode === "window" && !/[?&](plugin|import|ask|uninstall)=/.test(location.search) ? ["pointerdown", "keydown", "click"] : [];
  heard.forEach(function (k) { addEventListener(k, press, true); });
  window.earlyPress = function () {
    heard.forEach(function (k) { removeEventListener(k, press, true); });
    return early && performance.now() - early.at < 5000 ? early.b : null;
  };
  // Preserve the existing iOS viewport policy before app.js runs.
  if (web && (/iP(hone|ad|od)/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1))) {
    var viewport = document.querySelector('meta[name="viewport"]');
    if (viewport) viewport.setAttribute("content", "width=device-width, initial-scale=1, maximum-scale=1, viewport-fit=cover");
  }
  if (!web && /^Mac/.test(navigator.platform)) document.body.classList.add("mac");
  if (!web && /^Linux/.test(navigator.platform)) document.body.classList.add("linux");
  if (/^Win/.test(navigator.platform)) document.documentElement.classList.add("win");
  // the panel opens the main window from the edge nearest the tray: its
  // foot over Windows' bottom taskbar, its header elsewhere, until the app
  // says where the panel was placed (panelside.go, magpiePanelOpenAt)
  // the sidebar's groups folded under their headings (pluginfold.js), away
  // from the first paint
  var shut = window.bootPrefs && window.bootPrefs.navFolded;
  if (mode === "window" && shut && shut.length) document.documentElement.dataset.navShut = shut.join(" ");
  if (mode === "panel") document.body.dataset.openAt = /^Win/.test(navigator.platform) ? "foot" : "head";
  // --bar: see app.css, .view. The box measured is never painted, and isn't
  // hidden: iOS gives a hidden box its styled bar's 10px, and a page none
  function bar() { var p = document.createElement("div"); p.className = "view"; p.style.cssText = "position:absolute;height:9px"; document.body.appendChild(p); document.documentElement.style.setProperty("--bar", p.offsetWidth - p.clientWidth + "px"); p.remove(); }
  bar();
  addEventListener("resize", bar);
  // --dpx: one device pixel, in CSS pixels, at this screen's scale and text
  // size (a zoom changes devicePixelRatio; webzoom.js's root zoom is in it
  // too). A thin bar is a whole number of them tall (app.css, --px3). Read
  // again when the window goes to a screen of another scale, and on a zoom
  var dpr, mq, de = document.documentElement;
  function dpx() {
    if (devicePixelRatio === dpr) return;
    dpr = devicePixelRatio || 1;
    de.style.setProperty("--dpx", 1 / dpr + "px");
    // the screen's own resolution, without webzoom.js's zoom; in dpi, so
    // webzoom.js leaves the query as it is
    var r = dpr / (parseFloat(de.style.zoom) || 1) * 96;
    if (mq) mq.onchange = null;
    mq = matchMedia("(min-resolution: " + (r - .5) + "dpi) and (max-resolution: " + (r + .5) + "dpi)");
    mq.onchange = dpx;
  }
  dpx();
  addEventListener("resize", dpx);
})();
