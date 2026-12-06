// A provider editor's "Set it aside when out of quota or rate limited" row
// under Advanced (provider.LimitRestOff), ticked by default. Unticked, a
// 429 or a quota or credit refusal rests none of its keys or accounts, and
// the next request is sent to it as usual: a relay's moment of "quota
// exhausted" while it switches upstreams (zoecats on Discord), SenseNova's
// plugin's 429s that pass in a moment (a user on X). Offered to a provider
// of the user's and a plugin's, a moved built-in's among them
// (provider.TakesLimitRestOff). app.js imports this when it draws the
// editor, so it weighs nothing on the core.
window.limitRestRow = function ({ draft, at }) {
  const [rtk, rcb] = tick(t("Set it aside when out of quota or rate limited"), !draft.limitRestOff);
  rcb.onchange = () => { draft.limitRestOff = !rcb.checked; };
  at.replaceWith(...field(t("Rests"), rtk, t("Off: a 429 or an out-of-quota refusal rests nothing, and the next request goes to it as usual.")));
};
