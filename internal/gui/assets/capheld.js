// The note on an account's or key's row while its usage cap holds it: which
// models, until when, and where their requests go meanwhile. app.js loads
// this with the accounts' readings (loginUsageOf) and keyspend.js with a
// key's, so it weighs nothing on the core.

// fallsBack: past every account's cap, requests go on to the provider's
// fallbacks (Stop at the caps off). held.stops: the caps stop those models
// alone (provider.AccountCapModels, qzcn2 on X), held.some the ones held,
// by id, which p names
window.capHeldNote = function (held, cap, several, direct, fallsBack, p) {
  const names = held.all ? "" : held.stops ? modelNames(p, held.some) : held.some.join(", ");
  const alone = several ? "" : "\n" + (fallsBack ? t("With no other account on, requests go to this provider's fallbacks until then") : t("With no other account on, requests are refused with a usage-cap error until then"));
  if (held.pace) {
    // ahead of its pace: when more of it is free, the date once that is
    // over a day away
    const at = new Date(held.back), far = held.back - Date.now() > 864e5;
    const n = el("span", "using acap-held" + (direct ? " acap-direct" : ""), (names && names + " · ")
      + (direct ? t("Ahead of its pace · {agent} still uses it", { agent: direct }) : far ? t("Ahead of its pace · back {when}", { when: resetClock(at) }) : t("Ahead of its pace · back {in}", { in: untilText(at) })));
    const of = { window: held.name, n: Math.round(held.used), gone: Math.floor(held.cap), when: at.toLocaleString(intlLang()), names };
    n.title = (held.stops ? t("{window} is {n}% used with {gone}% of it free so far, and is kept to its pace: magpie sends this account nothing for {names} until {when}. Its other models still use it", of)
      : t("{window} is {n}% used with {gone}% of it free so far, and is kept to its pace: magpie sends this account nothing {window} counts until {when}", of))
      + (direct ? "\n" + directNote(direct) : alone);
    return n;
  }
  const back = held.back ? " · " + resetTip(new Date(held.back)) : "";
  if (direct && !held.stops) {
    const n = el("span", "using acap-held acap-direct", t("At its cap · {agent} still uses it", { agent: direct }));
    n.title = t("A usage window is at {n}%, past this account's {cap}% cap: requests through magpie are refused with a usage-cap error until it renews", { n: Math.round(held.used), cap })
      + back
      + "\n" + directNote(direct);
    return n;
  }
  if (!held.all) {
    // a model's name is Latin, so set apart from the words after it
    const said = held.stops && /^(zh|ja)/.test(locale) ? names + " " : names;
    const n = el("span", "using acap-held" + (direct ? " acap-direct" : ""), direct ? names + " · " + t("At its cap · {agent} still uses it", { agent: direct }) : held.back ? t("{names} at its cap · back {in}", { names: said, in: untilText(held.back) }) : t("{names} at its cap", { names: said }));
    const of = { names, n: Math.round(held.used), cap };
    n.title = (held.stops ? t("A usage window is at {n}%, past this account's {cap}% cap, which stops only the models chosen for it: magpie sends the requests for {names} to the other accounts until it renews, and this account's other models still use it", of)
      : t("{names} is at {n}%, past this account's {cap}% cap, so magpie sends the requests it counts to the other accounts until it renews; other models still use this account", of))
      + back
      + (several ? "" : "\n" + (fallsBack ? t("With no other account on, those requests go to this provider's fallbacks until then") : t("With no other account on, those requests are refused with a usage-cap error until then")))
      + (direct ? "\n" + directNote(direct) : "");
    return n;
  }
  const n = el("span", "using acap-held", held.back ? t("At its cap · back {in}", { in: untilText(held.back) }) : t("At its cap"));
  n.title = t("A usage window is at {n}%, past this account's {cap}% cap, so magpie counts it as used up and sends requests to the other accounts until that window renews", { n: Math.round(held.used), cap })
    + back + alone;
  return n;
};
