// Diagrams in markdown (originalFactor's magpie-advanced-provider README
// showed its ```mermaid flowchart as source, 12-22). pluginmd.js marks each
// block (pre.pm-mermaid) and imports this only when a text has one.
// Mermaid 11.17.2 draws it; it is vendored in vendor/mermaid (MIT,
// THIRD_PARTY_NOTICES) and loaded from magpie itself the first time, never
// from the network. 13.0.0 colours its edge labels with relative color
// syntax (color(from …)), which no engine magpie runs in draws, so its
// labels came out empty.
// The drawing is shown as a picture, an <img> of its SVG: whatever a README
// writes, nothing in it runs, links or asks for anything. A block Mermaid
// can't read keeps its source, as written.
let mermaid = null;
function load() {
  mermaid ||= new Promise((ok, no) => {
    const s = document.createElement("script");
    s.src = "vendor/mermaid/mermaid.min.js";
    s.onload = () => (window.mermaid?.render ? ok(window.mermaid) : no(new Error("mermaid did not load")));
    s.onerror = () => no(new Error("mermaid did not load"));
    document.head.append(s);
  }).catch((e) => { mermaid = null; throw e; });
  return mermaid;
}

// the window's own colours, as Mermaid's base theme takes them (hex): its
// nodes are the README's code blocks, its lines and words the README's text
let probe = null;
function colour(root, name, fallback) {
  const e = document.createElement("span");
  e.style.color = `var(${name}, ${fallback})`;
  root.append(e);
  const v = getComputedStyle(e).color;
  e.remove();
  probe ||= document.createElement("canvas").getContext("2d");
  probe.fillStyle = fallback;
  probe.fillStyle = v; // left as it was when the engine can't read v
  return probe.fillStyle;
}
function theme(root) {
  if (!root.isConnected) root = document.body;
  const c = (n, f) => colour(root, n, f);
  const card = c("--card", "#ffffff"), card2 = c("--card-2", "#f9f9fb"), pill = c("--pill", "#f1f1f4");
  const line = c("--line", "#e3e3e8"), fg = c("--fg", "#1c1c21"), fg2 = c("--fg-2", "#4b4b53");
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(card.slice(i, i + 2), 16) || 0);
  return {
    darkMode: 0.2126 * r + 0.7152 * g + 0.0722 * b < 128,
    background: card,
    fontFamily: getComputedStyle(root).fontFamily,
    fontSize: "13px",
    primaryColor: card2, primaryBorderColor: line, primaryTextColor: fg,
    secondaryColor: pill, secondaryBorderColor: line, secondaryTextColor: fg,
    tertiaryColor: card, tertiaryBorderColor: line, tertiaryTextColor: fg,
    lineColor: fg2, textColor: fg, edgeLabelBackground: card,
    clusterBkg: card2, clusterBorder: line, titleColor: fg,
    noteBkgColor: pill, noteBorderColor: line, noteTextColor: fg,
    actorBkg: card2, actorBorder: line, actorTextColor: fg, actorLineColor: line,
    signalColor: fg2, signalTextColor: fg, labelBoxBkgColor: card2, labelBoxBorderColor: line,
    labelTextColor: fg, loopTextColor: fg, activationBkgColor: pill, activationBorderColor: line,
    sequenceNumberColor: card,
  };
}

// Mermaid's SVG as a picture of its own size: read as HTML, so a label's
// <br> (no XML) is the element it means, and written back as XML, which an
// <img> needs
function picture(svg) {
  const s = new DOMParser().parseFromString(svg, "text/html").querySelector("svg");
  const box = (s?.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
  if (!s || box.length !== 4 || !(box[2] > 0) || !(box[3] > 0)) return null;
  // a `click X "url"` is a link even under "strict"; a picture can't follow
  // one, and keeps none
  for (const a of s.querySelectorAll("a")) a.replaceWith(...a.childNodes);
  const [w, h] = [Math.ceil(box[2]), Math.ceil(box[3])];
  s.setAttribute("width", w);
  s.setAttribute("height", h);
  s.style.removeProperty("max-width");
  const img = new Image(w, h);
  img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(new XMLSerializer().serializeToString(s));
  // a wide one fits the README down to 60% of its size, and scrolls past that
  img.style.minWidth = Math.round(w * 0.6) + "px";
  return img;
}

let n = 0;
// mdMermaid draws root's diagrams one at a time, giving the window back
// between them; it stops once root is gone
window.mdMermaid = async function (root) {
  const blocks = [...root.querySelectorAll("pre.pm-mermaid")];
  if (!blocks.length) return;
  const mm = await load();
  mm.initialize({
    startOnLoad: false, securityLevel: "strict", suppressErrorRendering: true,
    theme: "base", themeVariables: theme(root), htmlLabels: false, flowchart: { htmlLabels: false },
  });
  for (const pre of blocks) {
    if (!root.isConnected) return;
    const id = "pm-mermaid-" + ++n;
    try {
      const { svg } = await mm.render(id, pre.textContent);
      const img = picture(svg);
      if (!img) continue;
      img.alt = pre.textContent;
      await img.decode();
      const fig = document.createElement("div");
      fig.className = "pm-diagram";
      fig.append(img);
      pre.replaceWith(fig);
    } catch {
      // kept as written; Mermaid leaves its half-drawn box behind
      document.getElementById("d" + id)?.remove();
      document.getElementById(id)?.remove();
    }
    await new Promise((r) => setTimeout(r));
  }
};
