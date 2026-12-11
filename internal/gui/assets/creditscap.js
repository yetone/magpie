// A Codex account's Use credits line, when a cap the user set holds it
// below 100% of a window: ChatGPT spends credits only past 100%, so that
// cap holds the account before any are spent, and the line says so in place
// of "when its windows run out" (zwm_vincent on X: Use credits and a 99%
// cap on the five hours both on, every turn refused at 98%). The cap is the
// window's own, set on its meter, the account's, or an amount's. app.js
// imports this when it draws the line with credits on, so it weighs
// nothing on the core.
window.creditsCapped = function (q) {
  const p = provById(q.provider);
  if (!p) return false;
  if (q.windows?.length) return q.windows.some((w) => w.capped && windowCapOf(p, q.user, w) > 0);
  return accountCapOf(p, q.user) > 0;
};
window.creditsHeldSay = function (q, say) {
  if (creditsCapped(q)) say.lastChild.textContent = " " + t("only past 100%, so the cap you set holds it first");
};
