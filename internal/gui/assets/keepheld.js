// Settings › Models › Advanced's Routing row (moreRows' "route" part): how
// long a streamed request magpie may still send to another account waits
// before its agent is sent the stream's start and kept alive
// (settings.KeepHeldAfter, #1421, LoneFireBlossom). Until then a failure
// reaches the agent as an error status, which it can retry or fail over
// on itself; after it, as the stream's error. 3 s is magpie's own
// (unset); Don't start early sends none. The fold opens the first time it
// is drawn with a value set, and stays as the reader leaves it after.
// After it, the retry rules (retryRuleRows).
// app.js imports this when Settings draws the Models page, so it weighs
// nothing on the core.
let keepHeldDrawn = false;
window.keepHeldRow = function (box, s, keep) {
  const n = s.keepHeldAfter;
  const cur = n == null || n === 0 ? "3" : String(n);
  const items = [3, 10, 30].map((v) => [String(v), t("{n} s", { n: v })]);
  if (cur !== "-1" && !items.some(([id]) => id === cur)) items.push([cur, t("{n} s", { n: cur })]); // set by hand
  items.push(["-1", t("Don't start early")]);
  const r = segRow("keepHeldAfterRow", t("Start a held stream after"),
    t("A streamed request that may still go to another account. Until then a failure reaches the agent as an error status; after it, inside the stream. Don't start early: always as a status"),
    items, cur, (v) => savePrefs({ ...keep, keepHeldAfter: v === "3" ? null : Number(v) }));
  // a redraw (another setting saved) never takes a field from under
  // whoever is typing in it
  const typing = document.activeElement;
  if (typing && box.contains(typing) && typing.closest('[data-part="route"]')) return;
  moreRows(box, "route", [r, ...retryRuleRows(s, keep)]);
  const ruled = s.retryCount != null || !!s.retryCodes || !!s.passCodes;
  if (!keepHeldDrawn && (cur !== "3" || ruled)) box.closest("details").open = true;
  keepHeldDrawn = true;
};

// retryRuleRows: how often a failed request is asked again, at which
// statuses, and which go to the agent at once (settings.RetryCount,
// RetryCodes, PassCodes; #10287, HeavenZhi on X). Unset, magpie's own.
function retryRuleRows(s, keep) {
  const cur = s.retryCount == null ? "" : String(s.retryCount);
  const items = [["", t("Default")], ...[0, 1, 3, 5].map((n) => [String(n), String(n)])];
  if (cur && !items.some(([id]) => id === cur)) items.push([cur, cur]); // set by hand
  const count = segRow("retryCountRow", t("Retries"),
    t("How many times a failed request is asked again before its agent is told. A refusal of what the request says, or of the account, is never asked again, and a 429 waits no less than magpie's own pause"),
    items, cur, (v) => savePrefs({ ...keep, retryCount: v === "" ? null : Number(v) }));
  return [count,
    codesRow("retryCodesRow", t("Retry on"), t("Status codes asked again, such as 429, 500-599. Empty: magpie's own"), s.retryCodes, (v) => savePrefs({ ...keep, retryCodes: v })),
    codesRow("passCodesRow", t("Pass to the agent"), t("Status codes the agent gets at once, never asked again or sent on"), s.passCodes, (v) => savePrefs({ ...keep, passCodes: v }))];
}

// codesRow: a Settings row of a list of status codes, saved by pick
function codesRow(id, name, sub, value, pick) {
  const f = input(value || "", "429, 500-599");
  f.className = "words codes";
  f.spellcheck = false;
  f.setAttribute("aria-label", name);
  f.onchange = () => {
    const v = f.value.trim();
    if (v !== (value || "")) pick(v);
  };
  f.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") f.blur(); };
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val");
  r.id = id;
  who.append(el("div", "name", name), el("div", "sub wraps", sub));
  val.append(f);
  r.append(who, val);
  return r;
}
