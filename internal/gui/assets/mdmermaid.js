// Diagrams in markdown (originalFactor's magpie-advanced-provider README
// showed its ```mermaid flowchart as source, 12-22). pluginmd.js marks each
// block (pre.pm-mermaid) and imports this only when a text has one.
// Mermaid 11.17.2 draws it (MIT, THIRD_PARTY_NOTICES), the copy artifact
// pages have (readme_mermaid.go), loaded from magpie itself the first time,
// never from the network. 13.0.0 colours its edge labels with relative color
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
// What a chart tells apart, in the colours magpie's own charts do (app.css,
// --c1 to --c7, a colour-blind reader's too): Mermaid took a pie's slices
// from the box colours above, and a chart's bars from its own pale yellows,
// hardly seen on a card in either theme. An eighth slice starts again,
// thinned with the card, so it is no other slice's colour.
function charts(root) {
  if (!root.isConnected) root = document.body;
  const card = colour(root, "--card", "#ffffff"), out = { pieOpacity: "1", pieStrokeColor: card, pieOuterStrokeColor: colour(root, "--line", "#e3e3e8") };
  const all = ["#2563eb", "#d97706", "#059669", "#db2777", "#0891b2", "#7c3aed", "#64748b"].map((f, i) => colour(root, "--c" + (i + 1), f));
  for (let i = 0; i < 12; i++) out["pie" + (i + 1)] = i < 7 ? all[i] : hex(over([...rgb(all[i - 7]).slice(0, 3), 0.55], rgb(card)));
  // a git graph's branch names and a mindmap's root: black in Mermaid's
  // dark theme, on a dark grey
  const fg = out.branchLabelColor = colour(root, "--fg", "#1c1c21");
  // all of a chart's: Mermaid fills in none that is left out here
  out.xyChart = { backgroundColor: card, plotColorPalette: all.join(",") };
  for (const part of ["title", "dataLabel", "legendText", ...["Title", "Label", "Tick", "Line"].flatMap((x) => ["xAxis" + x, "yAxis" + x])]) out.xyChart[part + "Color"] = fg;
  return out;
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

// colours as numbers: [r, g, b, alpha], null for one that is no plain colour
function rgb(v) {
  const h = /^#([0-9a-f]{6})$/i.exec(v);
  if (h) return [0, 2, 4].map((i) => parseInt(h[1].slice(i, i + 2), 16)).concat(1);
  const n = /^rgba?\(([^)]*)\)$/.exec(v)?.[1].split(/[\s,/]+/).map(Number);
  return n && n.length > 2 && n.every((x) => x >= 0) ? [n[0], n[1], n[2], n[3] ?? 1] : null;
}
const hex = (c) => "#" + c.slice(0, 3).map((x) => Math.round(x).toString(16).padStart(2, "0")).join("");
const over = (c, under) => [0, 1, 2].map((i) => c[i] * c[3] + under[i] * (1 - c[3])).concat(1);
const light = (c) => c.slice(0, 3).map((x) => ((x /= 255) <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)).reduce((a, x, i) => a + x * [0.2126, 0.7152, 0.0722][i], 0);
const contrast = (a, b) => { const [x, y] = [light(a), light(b)]; return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };

// readable gives a word dark or light letters by what is drawn under it. A
// README's author fills a box for a white page and says no text colour; the
// words came in the window's, so the dark theme had them light on a pale
// box. Judged from the drawing, not its source, so it holds however the
// fill was set (style, classDef, :::, a group's, a sequence's rect, a
// half-clear one over what is behind it) and for a pie's slices. Only words
// in the window's own colours, or C4's, are touched: a colour the author
// gave a text stays. s is in the drawing frame's page, laid out at its own
// size.
const READ = 4.5;
// A C4 diagram takes no colour from a theme: its words are these three,
// whatever they are drawn on, and its lines the first, unless the author
// names another (UpdateElementStyle, UpdateRelStyle). One the source names
// anywhere may be the author's, and stays.
const C4 = { "#444444": /#444(444)?\b/i, "#ffffff": /#fff(fff)?\b|\bwhite\b/i, "#000000": /#000(000)?\b|\bblack\b/i };
function readable(s, vars, text) {
  const c4 = s.getAttribute("aria-roledescription") === "c4" ? Object.keys(C4).filter((c) => !C4[c].test(text)) : [];
  const win = s.ownerDocument.defaultView, own = new Set([vars.primaryTextColor, vars.lineColor, ...c4].map((c) => String(rgb(c))));
  // Mermaid puts the words of a mindmap's round, boxed or six-sided node at
  // its middle, and without HTML labels leaves them to start there, running
  // out of the shape. Its default node, cloud and bang move them themselves.
  for (const e of s.querySelectorAll(".mindmap-node > .label[transform^='translate(0,'] text")) e.style.textAnchor = "middle";
  const shapes = [];
  for (const e of s.querySelectorAll("rect, circle, ellipse, polygon, path, text")) {
    if (e.closest("defs, marker, clipPath, mask, pattern, symbol")) continue;
    const st = win.getComputedStyle(e), at = e.getBoundingClientRect();
    if (e.localName !== "text") {
      let alpha = +st.fillOpacity;
      for (let p = e; p !== s; p = p.parentNode) alpha *= +win.getComputedStyle(p).opacity;
      if (st.fill !== "none" && st.display !== "none" && alpha > 0) shapes.push({ e, at, alpha, fill: rgb(st.fill) });
      continue;
    }
    if (!e.textContent.trim()) continue;
    const spans = [e, ...e.querySelectorAll("tspan")], word = rgb(win.getComputedStyle(spans.at(-1)).fill);
    if (!word || !own.has(String(word))) continue;
    const p = s.createSVGPoint();
    p.x = (at.left + at.right) / 2;
    p.y = (at.top + at.bottom) / 2;
    let bg = rgb(vars.background);
    for (const o of shapes) {
      if (p.x < o.at.left || p.x > o.at.right || p.y < o.at.top || p.y > o.at.bottom) continue;
      if (!o.e.isPointInFill(p.matrixTransform(o.e.getScreenCTM().inverse()))) continue;
      bg = o.fill && bg && over([...o.fill.slice(0, 3), o.fill[3] * o.alpha], bg);
    }
    if (!bg || contrast(word, bg) >= READ) continue;
    const best = (...two) => two.sort((a, b) => contrast(rgb(b), bg) - contrast(rgb(a), bg))[0];
    let to = best("#1c1c21", "#ededf1"); // the two themes' text
    if (contrast(rgb(to), bg) < READ) to = best("#000000", "#ffffff"); // one of these always is
    for (const t of spans) t.style.setProperty("fill", to, "important");
  }
  if (c4.includes("#444444") && contrast(rgb("#444444"), rgb(vars.background)) < READ)
    for (const e of s.querySelectorAll('[stroke="#444444"]')) e.setAttribute("stroke", vars.lineColor);
}

// Mermaid's SVG as a picture of its own size: read as HTML, so a label's
// <br> (no XML) is the element it means, and written back as XML, which an
// <img> needs
function picture(svg, vars, text) {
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
  // laid out where it was drawn, under the frame's policy; words that can't
  // be judged stay as Mermaid drew them
  frame.contentDocument.body.append(s);
  try { readable(s, vars, text); } catch {}
  s.remove();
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
  const vars = theme(root), withCharts = { ...vars, ...charts(root) }, withRadar = { ...withCharts };
  // a radar's curves take the scale a mindmap's branches do: set for a radar only
  for (let i = 0; i < 12; i++) withRadar["cScale" + i] = withCharts["pie" + (i + 1)];
  for (const pre of blocks) {
    if (!root.isConnected) return;
    const id = "pm-mermaid-" + ++n;
    try {
      const text = pre.textContent;
      // what magpie sets wins over a theme the author names, so a diagram
      // with one of its own is given no chart colours
      const named = text.includes("theme") && (await mm.parse(text)).config?.theme;
      mm.initialize({
        startOnLoad: false, securityLevel: "strict", suppressErrorRendering: true,
        theme: "base", themeVariables: named ? vars : /^\s*radar-beta\b/m.test(text) ? withRadar : withCharts, htmlLabels: false, flowchart: { htmlLabels: false },
      });
      const { svg } = await mm.render(id, text);
      const img = picture(svg, vars, text);
      if (!img) continue;
      img.alt = text;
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
