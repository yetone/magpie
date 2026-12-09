// Settings' Disable a model (renderDisabledModels): models turned off for
// every request (#1867), a row per pattern; its writes go one after another
// (disabledSaves). Imported when Settings is drawn, out of app.js.
let disabledSaves = Promise.resolve();
window.renderDisabledModels = function renderDisabledModels(s) {
  const box = $("#disabledModelsList");
  if (!box) return;
  const list = s.disabledModels || [];
  const save = (next) => (disabledSaves = disabledSaves.then(() => writingPrefs(api("settings/disabled-models", { models: next }))
    .then((ns) => { prefs = ns; renderSettings(); })
    .catch(settingsErr)));
  const add = el("div", "row pref");
  add.id = "disabledAddRow";
  const who = el("div", "who");
  who.append(el("div", "name", t("Disable a model")),
    el("div", "sub wraps", t("A disabled model is refused on every route through magpie (a request, a session, a routing group, a fallback, a sub-agent, a decision model) and left out of magpie's lists and agents' pickers. Only requests through magpie are covered. Type a pattern such as *fable* to disable every model it matches")));
  const val = el("div", "val");
  const b = pick?.anchor?.id === "disabledAdd" ? pick.anchor : el("button", "text action", t("Disable…"));
  b.type = "button";
  b.id = "disabledAdd";
  const models = (s.titleModels || []).filter((x) => x.provider);
  // several at once, ticked or not (char1es_lu on X)
  b.onclick = (ev) => {
    let have = [...list];
    const at = (id) => have.findIndex((p) => p.toLowerCase() === String(id).toLowerCase());
    const own = (id) => ({ value: id, label: id, group: "" });
    const options = models.map(modelOpt);
    for (const p of [...have].reverse()) if (!options.some((o) => o.value.toLowerCase() === p.toLowerCase())) options.unshift(own(p));
    openPicker({ id: "", name: "", fields: [] }, { key: "disabledModels", label: "model", value: "", multi: true,
      options, picked: (id) => at(id) >= 0,
      onPick: (id) => {
        id = String(id || "").trim();
        if (!id) return;
        const i = at(id);
        have = i >= 0 ? have.filter((_, j) => j !== i) : [...have, id];
        if (i < 0 && pick && !pick.options.some((o) => o.value === id)) pick.options.unshift(own(id));
        save(have);
      } }, b, ev);
  };
  val.append(b);
  if (list.length > 1) {
    const all = el("button", "text", t("Enable all"));
    all.type = "button";
    all.id = "disabledEnableAll";
    all.onclick = () => save([]);
    val.append(all);
  }
  add.append(who, val);
  const rows = list.map((pat) => {
    const r = el("div", "row pref disabled-model");
    r.dataset.pattern = pat;
    const w = el("div", "who");
    const hits = (s.disabledHits || {})[pat] || [];
    const sub = hits.length
      ? t("Matches {n}: {list}", { n: hits.length, list: hits.slice(0, 4).join(", ") + (hits.length > 4 ? ", …" : "") })
      : t("Matches no model now; it is refused if one appears");
    w.append(el("div", "name", pat), el("div", "sub wraps", sub));
    const v = el("div", "val");
    const on = el("button", "text", t("Enable"));
    on.type = "button";
    on.setAttribute("aria-label", t("Enable {model}", { model: pat }));
    on.onclick = () => save(list.filter((p) => p !== pat));
    v.append(on);
    r.append(w, v);
    return r;
  });
  box.replaceChildren(add, ...rows);
};
