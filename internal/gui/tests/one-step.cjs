// Boxes looked up and measured in one step in the page. A locator finds an
// element in one message and measures it in the next: one drawn anew in
// between (the Library's memory rows and cards are, when more of the tab has
// loaded and while a run is going) is out of the page by then, with no box
// and no style. That failed a test whose page was right, or skipped what it
// was checking (#7735).

// boxes(page, ...selectors): for each selector, the box ({x, y, width,
// height, cx, cy}, cx and cy its middle) of every element shown, all read
// at one moment. A selector with none shown throws.
const boxes = (page, ...selectors) => page.evaluate((selectors) => selectors.map((sel) => {
  const shown = [...document.querySelectorAll(sel)].filter((e) => e.getClientRects().length);
  if (!shown.length) throw new Error("none shown of " + sel);
  return shown.map((e) => {
    const { x, y, width, height } = e.getBoundingClientRect();
    return { x, y, width, height, cx: x + width / 2, cy: y + height / 2 };
  });
}), selectors);

// cutOff(page, box, parts): which of the parts shown reach out of box, left
// or right, by more than a pixel; [] when every one is inside. box and parts
// are selectors; no box, or no part shown, throws.
const cutOff = (page, box, parts) => page.evaluate(([box, parts]) => {
  const b = document.querySelector(box)?.getBoundingClientRect();
  if (!b?.width) throw new Error("no " + box);
  const shown = [...document.querySelectorAll(parts)].filter((e) => e.getClientRects().length);
  if (!shown.length) throw new Error("none shown of " + parts);
  return shown.filter((e) => {
    const r = e.getBoundingClientRect();
    return r.left < b.left - 1 || r.right > b.right + 1;
  }).map((e) => `${e.tagName.toLowerCase()}.${e.className} "${e.textContent.trim().slice(0, 30)}"`);
}, [box, parts]);

// overflows(page, parts): which of the parts shown hold text wider than
// they are; [] when all of it fits. None shown throws.
const overflows = (page, parts) => page.evaluate((parts) => {
  const shown = [...document.querySelectorAll(parts)].filter((e) => e.getClientRects().length);
  if (!shown.length) throw new Error("none shown of " + parts);
  return shown.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent);
}, parts);

module.exports = { boxes, cutOff, overflows };
