// Hermes's other profiles and its side tasks' models: lines of its opened
// row (connectPanel). app.js imports this before the row first opens
// (Details), so it weighs nothing on the core.
// The side tasks' fold keeps whether the reader left it open
let hermesAuxOpen = false;
window.hermesRows = function (a, kv, line, fieldBtn) {
  // other profiles, each on its own model: lines of the one Hermes row,
  // which has no row per profile (geekbb on X), yet each profile's model
  // is still picked here (Norethcy on X: v0.1.4022 lost them)
  const bots = a.fields.filter((f) => f.key.startsWith("profile:"));
  if (bots[0]) kv(t("Other profiles"), ...bots.map((f) => line(el("span", "ag-tier", f.label), fieldBtn(f, "ag-pick"), el("span", "ag-hint", "hermes -p " + f.key.slice(8)))));
  // its auxiliary models, each side task's, as `hermes model` names them
  // (hermes_aux.go; kawa_tsura on X: only the chat model was picked
  // here); seldom changed, so folded under Advanced till the reader opens it
  const aux = a.fields.filter((f) => f.key.startsWith("aux:"));
  if (!aux[0]) return;
  const [d, body] = advFold({ cls: "ag-aux", open: hermesAuxOpen, keep: (o) => { hermesAuxOpen = o; }, inner: "ag-aux-list" });
  body.append(...aux.map((f) => line(el("span", "ag-tier", t(f.label)), fieldBtn(f, "ag-pick"))));
  kv(t("Auxiliary models"), d);
};
