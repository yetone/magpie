// Math in markdown (KaCli on Discord: a plugin's README showed its $…$ as
// written). pluginmd.js marks each piece (.pm-math, its TeX in data-tex)
// and imports this only when a text has some. Temml 0.14.1 draws it as
// MathML, which WebKit, WebKitGTK and Chromium draw with the system's math
// font; it is vendored in vendor/temml (MIT, THIRD_PARTY_NOTICES) and
// loaded from magpie itself the first time, never from the network. A
// piece Temml can't read keeps its source, as written.
let temml = null;
function load() {
  temml ||= new Promise((ok, no) => {
    const css = document.createElement("link");
    css.rel = "stylesheet";
    css.href = "vendor/temml/Temml-Local.css";
    document.head.append(css);
    const s = document.createElement("script");
    s.src = "vendor/temml/temml.min.js";
    s.onload = () => (window.temml?.render ? ok(window.temml) : no(new Error("temml did not load")));
    s.onerror = () => no(new Error("temml did not load"));
    document.head.append(s);
  }).catch((e) => { temml = null; throw e; });
  return temml;
}

// a piece drawn, or left as it was; never \href, \class or \style
// (trust: false), and never an error of Temml's own drawn
function draw(tm, e) {
  const box = document.createElement("span");
  try {
    tm.render(e.dataset.tex, box, { displayMode: e.classList.contains("display"), throwOnError: true, trust: false });
  } catch {
    return;
  }
  if (!box.firstChild) return;
  e.replaceChildren(...box.childNodes);
  e.classList.add("drawn");
}

// mdMath draws root's math, a slice of ~30ms at a time, so a README with
// a great deal of it doesn't hold the window; it stops once root is gone
window.mdMath = async function (root) {
  const tm = await load();
  let since = performance.now();
  for (const e of root.querySelectorAll(".pm-math:not(.drawn)")) {
    draw(tm, e);
    if (performance.now() - since > 30) {
      await new Promise((r) => setTimeout(r));
      if (!root.isConnected) return;
      since = performance.now();
    }
  }
};
