// A Codex account's Use credits line, when a cap the user set holds it
// below 100% of a window: ChatGPT spends credits only past 100%, so that
// cap holds the account before any are spent, and the line says so in place
// of "when its windows run out" (zwm_vincent on X: Use credits and a 99%
// cap on the five hours both on, every turn refused at 98%). The cap is the
// window's own, set on its meter, the account's, or an amount's. app.js
// imports this when it draws the line with credits on, with the cases
// below, so they weigh nothing on the core.
window.creditsCapped = function (q) {
  const p = provById(q.provider);
  if (!p) return false;
  if (q.windows?.length) return q.windows.some((w) => w.capped && windowCapOf(p, q.user, w) > 0);
  return accountCapOf(p, q.user) > 0;
};
window.creditsHeldSay = function (q, say) {
  if (creditsCapped(q)) say.lastChild.textContent = " " + t("only past 100%, so the cap you set holds it first");
};
// A Codex account's two cases under Use credits, drawn with credits on:
// before moving to another account (jojonas_xyz on X) and only after
// everything else (gokoshiki), one of them at most.
window.creditsCases = function (q, row) {
  const first = creditsFirst(q), last = creditsLast(q);
  const line = (cls, on, say, title, body, said) => {
    const l = el("div", "ar-case " + cls + (on ? " on" : ""));
    const words = el("span", "ar-case-say", t(say));
    words.title = t(title);
    l.append(words, creditsSwitch(q, cls.slice(3), on, words.title, body, t("Use credits") + " · " + words.textContent, on ? "{who} spends its credits when its windows run out" : said));
    row.append(l);
  };
  line("ar-credits-first", first, "Before moving to another account", first ? "On: past its windows, it keeps its place and Codex's sign-in while it holds credits. Click to turn it off."
    : "Off: nearly used up, it gives way to an account with room, Codex's sign-in too. Click to turn it on.", { on: true, first: !first }, "{who} spends its credits before moving to another account");
  line("ar-credits-last", last, "Only after every other account, key and fallback", last ? "On: past its windows, it goes after every other account, key and fallback, so its credits are spent last. Click to turn it off." : "Off: past its windows, it answers on its credits when Routing comes to it.", { on: true, last: !last }, "{who} spends its credits only after everything else");
};
