// Settings › Models › Advanced's Routing row (moreRows' "route" part): how
// long a streamed request magpie may still send to another account waits
// before its agent is sent the stream's start and kept alive
// (settings.KeepHeldAfter, #1421, LoneFireBlossom). Until then a failure
// reaches the agent as an error status, which it can retry or fail over
// on itself; after it, as the stream's error. 3 s is magpie's own
// (unset); Never sends no early start. The fold opens the first time it
// is drawn with a value set, and stays as the reader leaves it after.
// app.js imports this when Settings draws the Models page, so it weighs
// nothing on the core.
let keepHeldDrawn = false;
window.keepHeldRow = function (box, s, keep) {
  const n = s.keepHeldAfter;
  const cur = n == null || n === 0 ? "3" : String(n);
  const items = [3, 10, 30].map((v) => [String(v), t("{n} s", { n: v })]);
  if (cur !== "-1" && !items.some(([id]) => id === cur)) items.push([cur, t("{n} s", { n: cur })]); // set by hand
  items.push(["-1", t("Never")]);
  const r = segRow("keepHeldAfterRow", t("Start a held stream after"),
    t("A streamed request that may still go to another account. Until then a failure reaches the agent as an error status; after it, inside the stream. Never: always as a status"),
    items, cur, (v) => savePrefs({ ...keep, keepHeldAfter: v === "3" ? null : Number(v) }));
  moreRows(box, "route", [r]);
  if (!keepHeldDrawn && cur !== "3") box.closest("details").open = true;
  keepHeldDrawn = true;
};
