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
// Mermaid draws in a frame of its own, out of sight, whose policy lets it
// run Mermaid and nothing else: no picture, style sheet, font or request
// leaves it. Drawn in the window itself, a README asked other hosts for
// pictures while it was drawn (one of the window's own requests, so the
// host learned who read it and when): a label's <img> once a %%{init}%%
// turned htmlLabels back on, an @{ img: "…" } shape (Mermaid's own
// new Image()), and a themeCSS url(). The README itself shows no pictures
// for that reason (pluginmd.js).
let mermaid = null, frame = null;
function load() {
  mermaid ||= new Promise((ok, no) => {
    const nonce = [...crypto.getRandomValues(new Uint8Array(16))].map((b) => b.toString(16).padStart(2, "0")).join("");
    const src = new URL("vendor/mermaid/mermaid.min.js", document.baseURI).href;
    frame = document.createElement("iframe");
    frame.className = "pm-mermaid-frame";
    frame.setAttribute("aria-hidden", "true");
    frame.tabIndex = -1;
    // drawn at a page's size, so Mermaid measures its words as the window would
    frame.style.cssText = "position:fixed;left:-10000px;top:0;width:1600px;height:1200px;border:0;visibility:hidden;pointer-events:none";
    frame.srcdoc = `<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-${nonce}'; style-src 'unsafe-inline'"><body><script nonce="${nonce}" src="${src.replace(/[&"<>]/g, (c) => "&#" + c.charCodeAt(0) + ";")}"></script></body>`;
    frame.onload = () => {
      let mm = null;
      try { mm = frame.contentWindow.mermaid; } catch {}
      mm?.render ? ok(mm) : no(new Error("mermaid did not load"));
    };
    document.body.append(frame);
  }).catch((e) => { frame?.remove(); frame = null; mermaid = null; throw e; });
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

// placed waits, a while, for root to be put in the page: a README is made
// before it is shown, and plugins.js puts it in only once its card's bounce
// has ended. With motion on, the diagrams waited for nothing and were
// never drawn (only reduced motion showed them).
async function placed(root) {
  for (const end = performance.now() + 30000; !root.isConnected; await new Promise((r) => setTimeout(r, 50))) {
    if (performance.now() > end) return false;
  }
  return true;
}

let n = 0;
// mdMermaid draws root's diagrams one at a time, giving the window back
// between them, once root is in the page; it stops once root is gone
window.mdMermaid = async function (root) {
  const blocks = [...root.querySelectorAll("pre.pm-mermaid")];
  if (!blocks.length) return;
  const [mm, there] = await Promise.all([load(), placed(root)]);
  if (!there) return;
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
      const doc = frame?.contentDocument;
      doc?.getElementById("d" + id)?.remove();
      doc?.getElementById(id)?.remove();
    }
    await new Promise((r) => setTimeout(r));
  }
};
