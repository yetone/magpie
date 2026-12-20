// cardsTouching(root): every pair of cards under root drawn closer than
// 4px, edge to edge, above and below or side by side, or drawn over each
// other. A card is a box with a border on all four sides and round
// corners, at least 120px wide: a .list, a .lib-card, a panel; not a
// field or a button. Rows inside a card, a card inside another, what a
// closed fold holds and what floats over the page (a menu, a tooltip)
// are not pairs. The tightest cards on purpose are Usage's, 5px apart.
// A card is measured against a field or a button outside any card too
// (12-20: Memory's open Advanced sat on the search field below it, and
// the 12-07 guard looked at cards only); two fields or buttons are not a
// pair, a toolbar spaces those itself.
// Run in the page, as a string: page.evaluate(`(${cardsTouching})(document.body)`).
function cardsTouching(root) {
  const MIN = 4;
  const floats = (e) => {
    for (let n = e; n && n !== document.body; n = n.parentElement) {
      const p = getComputedStyle(n).position;
      if (p === "fixed" || p === "absolute" || p === "sticky") return true;
    }
    return false;
  };
  const FIELD = "input, textarea, select, button";
  const boxed = (e) => {
    if (!e.getClientRects().length) return null;
    const fold = e.closest("details");
    if (fold && !fold.open && !e.closest("summary")) return null;
    const c = getComputedStyle(e);
    if (c.visibility === "hidden" || +c.opacity === 0) return null;
    for (const s of ["Top", "Right", "Bottom", "Left"]) {
      if (!(parseFloat(c["border" + s + "Width"]) > 0) || c["border" + s + "Style"] === "none") return null;
    }
    return parseFloat(c.borderTopLeftRadius) > 0 && !floats(e) ? e.getBoundingClientRect() : null;
  };
  const card = (e) => {
    if (e.matches(FIELD)) return false;
    const r = boxed(e);
    return !!r && r.width >= 120 && r.height >= 20;
  };
  const cards = [...root.querySelectorAll("*")].filter(card);
  const fields = [...root.querySelectorAll(FIELD)].filter((e) => {
    const r = boxed(e);
    return r && r.height >= 16 && !cards.some((c) => c.contains(e));
  });
  const name = (e) => {
    const id = e.id ? "#" + e.id : "";
    const cls = [...e.classList].slice(0, 3).map((c) => "." + c).join("");
    const words = (e.textContent || "").trim().replace(/\s+/g, " ").slice(0, 30);
    return `${e.tagName.toLowerCase()}${id}${cls} "${words}"`;
  };
  const out = [];
  const pairs = [];
  for (let i = 0; i < cards.length; i++) {
    for (let j = i + 1; j < cards.length; j++) pairs.push([cards[i], cards[j]]);
    for (const f of fields) pairs.push([cards[i], f]);
  }
  for (const [a, b] of pairs) {
    if (a.contains(b) || b.contains(a)) continue;
    const ra = a.getBoundingClientRect(), rb = b.getBoundingClientRect();
    const across = Math.min(ra.right, rb.right) - Math.max(ra.left, rb.left);
    const down = Math.min(ra.bottom, rb.bottom) - Math.max(ra.top, rb.top);
    // one above the other: they share columns, and the space between them
    if (across > 0 && down <= MIN) {
      const gap = -down;
      if (gap < MIN) out.push(`${name(a)} and ${name(b)}: ${gap.toFixed(1)}px apart, one above the other`);
    } else if (down > 0 && across <= MIN) {
      const gap = -across;
      if (gap < MIN) out.push(`${name(a)} and ${name(b)}: ${gap.toFixed(1)}px apart, side by side`);
    } else if (across > 0 && down > 0) {
      out.push(`${name(a)} and ${name(b)}: drawn over each other`);
    }
  }
  return { count: cards.length, fields: fields.length, out };
}
module.exports = { cardsTouching };
