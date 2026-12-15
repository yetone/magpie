// A card's refresh whose read first named its account (#1630): app.js's
// quotaRefresh imports this when the card is pressed and calls it only
// then, so it weighs nothing on the core.
//
// quotaNamed puts the cards of q's provider read now (qs; a remote
// summary's namespaced children with them) in place of its cards before,
// where the first of them was, and keeps the other providers and the
// cards refreshed since the read began (began). It marks the new cards'
// keys and the old keys they replaced, so a pending GET can neither erase
// the new cards nor restore the old. It gives the card of an unnamed q
// whose read failed, for its error, or nothing.
window.quotaNamed = (q, qs, began) => {
  const belongs = x => x.provider === q.provider || q.from && x.provider.startsWith(q.provider + "/");
  const before = quotas || [], replacement = qs.filter(belongs), next = [];
  let placed = false;
  for (const x of before) {
    if (!belongs(x)) next.push(x);
    else if (!placed) { next.push(...replacement); placed = true; }
  }
  if (!placed) next.push(...replacement);
  quotas = keepRefreshedQuotas(next, began); quotasAt = Date.now();
  const version = ++quotaRefreshVersion;
  for (const x of [q, ...before, ...quotas]) if (belongs(x)) quotaRefreshVersions.set(usageAcctKey(x), version);
  return !q.user && replacement.find(x => x.error && quotas.includes(x));
};
