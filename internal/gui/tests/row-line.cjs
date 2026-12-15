// rowsUndivided(root): every row of a list drawn right under another row
// of it with no line between them. A list's rows are parted by a line
// (app.css: .row + .row, a border on top), or a list draws its own (an
// inset shadow, the row above's bottom border); a row that clears its
// border to look like a button lost it (Guanran928 on X: Library ›
// context-mode's "… and 1 more" row sat on the agent above it with no line).
// Rows of a closed fold, hidden rows and rows that float are not pairs.
// Run in the page, as a string: page.evaluate(`(${rowsUndivided})(document.body)`).
function rowsUndivided(root) {
  const shown = (e) => {
    if (!e.getClientRects().length) return false;
    const c = getComputedStyle(e);
    return c.visibility !== "hidden" && +c.opacity !== 0 && c.display !== "none";
  };
  const line = (c, side) => parseFloat(c["border" + side + "Width"]) > 0 && c["border" + side + "Style"] !== "none" && c["border" + side + "Color"] !== "rgba(0, 0, 0, 0)";
  // an inset shadow 1px down (or the row above's 1px up) is a line too
  const shadowLine = (c, dy) => (c.boxShadow || "none").split(/,(?![^(]*\))/).some((sh) => {
    if (!/inset/.test(sh) || /rgba\([^)]*,\s*0\)|transparent/.test(sh)) return false;
    const n = sh.replace(/rgba?\([^)]*\)|#[0-9a-f]+|[a-z]+\(.*?\)/gi, "").match(/-?[\d.]+px/g) || [];
    return parseFloat(n[0]) === 0 && parseFloat(n[1]) === dy;
  });
  const name = (e) => {
    const cls = [...e.classList].slice(0, 3).map((c) => "." + c).join("");
    const words = (e.textContent || "").trim().replace(/\s+/g, " ").slice(0, 30);
    return `${e.tagName.toLowerCase()}${cls} "${words}"`;
  };
  const out = [];
  for (const list of root.querySelectorAll(".list")) {
    if (!shown(list)) continue;
    const fold = list.closest("details");
    if (fold && !fold.open) continue;
    const rows = [...list.children].filter((e) => e.classList.contains("row") && shown(e));
    for (let i = 1; i < rows.length; i++) {
      const a = rows[i - 1], b = rows[i];
      // only rows one right under the other
      if (b.previousElementSibling !== a) continue;
      const ra = a.getBoundingClientRect(), rb = b.getBoundingClientRect();
      if (Math.abs(rb.top - ra.bottom) > 1.5) continue;
      const ca = getComputedStyle(a), cb = getComputedStyle(b);
      if (line(cb, "Top") || line(ca, "Bottom") || shadowLine(cb, 1) || shadowLine(ca, -1)) continue;
      out.push(`${name(a)} and ${name(b)}: no line between them`);
    }
  }
  return out;
}
module.exports = { rowsUndivided };
