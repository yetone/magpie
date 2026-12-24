// Whether a path is drawn as a link out: an arrow into its own upper right
// corner (one arm to the left, one down, and the diagonal shaft), as every
// "opens somewhere else" glyph in the app is. Told by the shape, not by the
// string, so the same arrow written another way is still one. m0eaki on X:
// the button that keeps a skill out of the skill router wore it, and they
// took it for a link to the skill's page.
module.exports = function linkOut(d) {
  const toks = d.match(/[a-z]|[-+]?(?:\d+\.\d*|\.\d+|\d+)/gi), lines = [];
  const args = { M: 2, L: 2, H: 1, V: 1, C: 6, S: 4, Q: 4, T: 2, A: 7, Z: 0 };
  let i = 0, c = "", x = 0, y = 0, sx = 0, sy = 0;
  while (i < toks.length) {
    if (/[a-z]/i.test(toks[i])) c = toks[i++];
    const C = c.toUpperCase(), rel = c !== C, v = toks.slice(i, i += args[C]).map(Number), [ox, oy] = [x, y];
    if (C === "Z") [x, y] = [sx, sy];
    else {
      if (C !== "V") x = v.at(C === "H" ? -1 : -2) + (rel ? ox : 0);
      if (C !== "H") y = v.at(-1) + (rel ? oy : 0);
    }
    if (C === "M") { [sx, sy] = [x, y]; c = rel ? "l" : "L"; } else if ("LHVZ".includes(C)) lines.push([ox, oy, x, y], [x, y, ox, oy]);
    if (C === "Z") c = "";
  }
  const near = (a, b) => Math.abs(a - b) < 0.9;
  return lines.some(([ax, ay, bx, by]) => ay === by && ax - bx > 1.2
    && lines.some(([px, py, qx, qy]) => near(px, ax) && near(py, ay) && Math.abs(px - qx) < 0.05 && qy - py > 1.2)
    && lines.some(([px, py, qx, qy]) => near(px, ax) && near(py, ay) && px - qx > 1.5 && qy - py > 1.5 && Math.abs(Math.log((px - qx) / (qy - py))) < 0.55));
};
