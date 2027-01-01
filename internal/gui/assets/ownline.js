// ownLine: an account card's line saying how many of the period's
// requests to it magpie made by itself (#1839), from the Overview's
// summary: the account's own, or for a card of no account the provider's.
// app.js imports this when it draws the Usage page's cards, so it weighs
// nothing on the core. A ChatGPT account's Skydive allowance goes over it,
// on a card in brief too (skydiveLine in page.js).
window.ownLine = function (sub, brief) {
  const lines = new DocumentFragment();
  // another magpie's is "its id/codex", and isn't asked for here
  if (sub.provider === "codex" && !sub.error) lines.append(...skydiveLine(sub, sub.user, brief));
  if (brief) return lines;
  const user = (sub.user || "").toLowerCase();
  let n = 0;
  for (const g of usage?.accounts || []) {
    if (g.provider === sub.provider && (!user || (g.account || "").toLowerCase() === user)) n += g.own?.calls || 0;
  }
  if (!n) return lines;
  const line = el("div", "quota-own");
  line.append(ownBadge(), el("span", "", t(n === 1 ? "{n} request in this period was magpie's own" : "{n} requests in this period were magpie's own", { n: fmtN(n) })));
  line.title = ownWhy();
  lines.append(line);
  return lines;
};
