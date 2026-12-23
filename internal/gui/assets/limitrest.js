// A provider editor's rests and retries under Advanced. What its keys and
// accounts rest for is a menu of three (provider.LimitRests): out of quota
// or rate limited, the default; only out of quota (RateRestOff, asterwyx
// on X), so a 429 with quota left rests nothing; or never (LimitRestOff):
// a relay's moment of "quota exhausted" while it switches upstreams
// (zoecats on Discord), SenseNova's plugin's 429s that pass in a moment
// (a user on X). "Longest rest for a limit" (provider.LimitRestCap, #1421,
// LoneFireBlossom): the vendor's time by default, else the most such a
// refusal rests it, a time the vendor names included; shown while it
// rests for a limit at all. "Ask again in place" (provider.RetryInPlaceOff,
// #1421), ticked by default: unticked, the last one left isn't asked again
// after a 429, a busy moment or a dropped connection, and the agent is
// told at once; under it, its own retry rules over Settings' (#10287):
// how many times, at which statuses, and which go to the agent at once.
// Offered to a provider of the user's and a plugin's, a
// moved built-in's among them (provider.TakesLimitRestOff). app.js
// imports this when it draws the editor, so it weighs nothing on the core.
window.limitRestRow = function ({ draft, at }) {
  const RESTS = [["both", "Out of quota or rate limited"], ["quota", "Only out of quota"], ["never", "Never"]];
  const kind = () => RESTS[draft.limitRestOff ? 2 : draft.rateRestOff ? 1 : 0];
  const rb = el("button", "sess-pick limit-rests");
  rb.type = "button";
  rb.setAttribute("aria-haspopup", "menu");
  rb.setAttribute("aria-expanded", "false");
  rb.replaceChildren(el("span", "", t(kind()[1])), svg(CHEV, 11, 1.6));
  rb.onclick = (e) => {
    e.stopPropagation();
    if (rb.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(rb, RESTS.map(([v, name]) => ({ v, name })), kind()[0], (v) => {
      draft.limitRestOff = v === "never";
      draft.rateRestOff = v === "quota";
      rb.firstChild.textContent = t(kind()[1]);
      showMost();
    }, "Rests", "sess-menu");
  };
  const rests = field(t("Rests"), rb);
  const caps = [["", t("Vendor's time")], ...[5, 30].map((n) => [String(n), t("{n} min", { n })]), ["120", t("{n} h", { n: 2 })]];
  const cur = draft.limitRestCap > 0 ? String(draft.limitRestCap) : "";
  if (cur && !caps.some(([id]) => id === cur)) caps.push([cur, t("{n} min", { n: cur })]); // set by hand
  const seg = segs(caps, cur, (v) => { draft.limitRestCap = v ? Number(v) : 0; });
  seg.classList.add("limit-rest-cap");
  const most = field(t("Longest rest for a limit"), seg, t("The most it sits out after a 429 or an out-of-quota refusal, a reset time the vendor names included."));
  const showMost = () => { for (const e of most) e.style.display = draft.limitRestOff ? "none" : ""; };
  showMost();
  const [atk, acb] = tick(t("Ask again in place"), !draft.retryInPlaceOff);
  atk.classList.add("retry-in-place");
  acb.onchange = () => { draft.retryInPlaceOff = !acb.checked; };
  const again = field(t("Retries"), atk, t("Off: when it is the last one left, a 429, a busy moment or a dropped connection goes to the agent at once, with no pause and no second try."));
  // its own retry rules over Settings' (provider.RetryCount, RetryCodes,
  // PassCodes; #10287): each unset is Settings'
  const n = draft.retryCount == null ? "" : String(draft.retryCount);
  const counts = [["", t("As in Settings")], ...[0, 1, 3, 5].map((v) => [String(v), String(v)])];
  if (n && !counts.some(([id]) => id === n)) counts.push([n, n]); // set by hand
  const cseg = segs(counts, n, (v) => { draft.retryCount = v === "" ? null : Number(v); });
  cseg.classList.add("retry-count");
  const count = field(t("Times"), cseg);
  const showCount = () => { for (const e of count) e.style.display = acb.checked ? "" : "none"; };
  acb.onchange = () => { draft.retryInPlaceOff = !acb.checked; showCount(); };
  showCount();
  const codes = (key, label, help) => {
    const f = input(draft[key] || "", (prefs || state?.settings)?.[key] || t("As in Settings"));
    f.className = "words codes " + key;
    f.spellcheck = false;
    f.oninput = () => { draft[key] = f.value.trim(); };
    return field(label, f, help);
  };
  const retryOn = codes("retryCodes", t("Retry on"), t("Status codes asked again, such as 429, 500-599. Empty: as in Settings"));
  const passOn = codes("passCodes", t("Pass to the agent"), t("Status codes the agent gets at once, never asked again or sent on"));
  at.replaceWith(...rests, ...most, ...again, ...count, ...retryOn, ...passOn);
};
