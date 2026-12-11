// A provider editor's rests and retries under Advanced. "Set it aside
// when out of quota or rate limited" (provider.LimitRestOff), ticked by
// default: unticked, a 429 or a quota or credit refusal rests none of its
// keys or accounts, and the next request is sent to it as usual: a
// relay's moment of "quota exhausted" while it switches upstreams
// (zoecats on Discord), SenseNova's plugin's 429s that pass in a moment
// (a user on X). "Longest rest for a limit" (provider.LimitRestCap, #1421,
// LoneFireBlossom): the vendor's time by default, else the most such a
// refusal rests it, a time the vendor names included; shown while it
// rests for a limit at all. "Ask again in place" (provider.RetryInPlaceOff,
// #1421), ticked by default: unticked, the last one left isn't asked again
// after a 429, a busy moment or a dropped connection, and the agent is
// told at once. Offered to a provider of the user's and a plugin's, a
// moved built-in's among them (provider.TakesLimitRestOff). app.js
// imports this when it draws the editor, so it weighs nothing on the core.
window.limitRestRow = function ({ draft, at }) {
  const [rtk, rcb] = tick(t("Set it aside when out of quota or rate limited"), !draft.limitRestOff);
  const rests = field(t("Rests"), rtk, t("Off: a 429 or an out-of-quota refusal rests nothing, and the next request goes to it as usual."));
  const caps = [["", t("Vendor's time")], ...[5, 30].map((n) => [String(n), t("{n} min", { n })]), ["120", t("{n} h", { n: 2 })]];
  const cur = draft.limitRestCap > 0 ? String(draft.limitRestCap) : "";
  if (cur && !caps.some(([id]) => id === cur)) caps.push([cur, t("{n} min", { n: cur })]); // set by hand
  const seg = segs(caps, cur, (v) => { draft.limitRestCap = v ? Number(v) : 0; });
  seg.classList.add("limit-rest-cap");
  const most = field(t("Longest rest for a limit"), seg, t("The most it sits out after a 429 or an out-of-quota refusal, a reset time the vendor names included."));
  const showMost = () => { for (const e of most) e.style.display = rcb.checked ? "" : "none"; };
  rcb.onchange = () => { draft.limitRestOff = !rcb.checked; showMost(); };
  showMost();
  const [atk, acb] = tick(t("Ask again in place"), !draft.retryInPlaceOff);
  atk.classList.add("retry-in-place");
  acb.onchange = () => { draft.retryInPlaceOff = !acb.checked; };
  const again = field(t("Retries"), atk, t("Off: when it is the last one left, a 429, a busy moment or a dropped connection goes to the agent at once, with no pause and no second try."));
  at.replaceWith(...rests, ...most, ...again);
};
