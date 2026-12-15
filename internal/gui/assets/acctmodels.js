// An account's or key's own models, its open picker (#474): the chips of
// the models it may serve, ticked for those it serves, and Save, Select
// all available, All models and Cancel. app.js's accountModels draws the
// pill and loads this when a pill is opened; it weighs nothing on the core.
// A chip's right-click tests its model on this account (accttests.js).
//
// acctModelsBox fills box, the picker of p's account or key ref (isKey),
// named name, whose saved list is own.
window.acctModelsBox = function (box, p, ref, isKey, name, own) {
  const chips = el("div", "mchips");
  // Served models, and media models enabled in the provider editor. Media
  // models are kept apart from p.models because agents cannot chat with them.
  const ids = acctOffered(p);
  const foot = el("div", "acm-foot");
  const save = el("button", "text primary", t("Save"));
  const post = async (allow, msg) => {
    const was = acctModels;
    acctModels = null;
    if (!await accountAction("provider/accountmodels", { id: p.id, account: ref, allow, offered: allow.length ? acctOffered(p) : undefined }, msg)) { acctModels = was; renderProviders(); }
  };
  const draw = () => {
    for (const id of acctModels.chosen) if (!ids.includes(id)) ids.push(id);
    chips.replaceChildren();
    const tells = modelTells(ids.map((id) => p.models.find((x) => x.id === id) || { id }));
    for (const id of ids) {
      const m = p.models.find((x) => x.id === id) || { id, name: p.drawNames?.[id] || p.filmNames?.[id] };
      const on = acctModels.chosen.includes(id);
      const c = el("button", "mchip pick" + (on ? " on" : ""));
      c.append(el("span", "", m?.name && m.name !== id ? m.name : id));
      const tell = tellTag(tells.get(id));
      if (tell) c.append(tell);
      if (m?.name && m.name !== id) c.title = id;
      c.onclick = () => { acctModels.chosen = on ? acctModels.chosen.filter((x) => x !== id) : [...acctModels.chosen, id]; draw(); };
      // its right-click tests the model on this account, or on every
      // account (accttests.js; CNYellowMaster on X)
      window.acctChipDot?.(c, p, ref, id);
      c.oncontextmenu = (e) => chipMenu(e, c, id);
      chips.append(c);
    }
    if (!ids.length) chips.append(el("span", "hint", t("Pick the provider's models first.")));
    save.disabled = !acctModels.chosen.length;
  };
  const noTest = modelTestWhy(p);
  const chipMenu = (e, c, id) => {
    e.preventDefault();
    const again = agentMenu?.anchor === c || protoMenu?.anchor === c;
    closeAgentMenu();
    closeProtoMenu();
    if (again) return;
    const tests = (f) => () => modDraw("testEveryAccount", () => import("./accttests.js"), f, statusErr);
    openRowMenu(c, [{ name: "Test this model", icon: PLAY_ICON, off: !!noTest, why: noTest, tip: name, run: tests(() => testOnAccount(p, id, ref, name, draw)) },
      ...p.testPicks ? [{ name: "Test on every account", icon: PLAY_ICON, off: !!noTest, why: noTest, tip: t("One small request to each account, three at a time, to find the ones that don't answer"), run: tests(() => testEveryAccount(p, id, c, draw)) }] : []],
    { x: e.clientX, y: e.clientY });
  };
  draw();
  save.onclick = () => { save.classList.add("busy"); post(acctModels.chosen, t("{who} serves only {models}", { who: name, models: acctModels.chosen.join(", ") })); };
  const av = el("button", "text action", t("Select all available"));
  av.title = t(isKey ? "Ticks every model this key's own list has, un-ticked ones too" : "Ticks every model this account's own list has, else every model shown");
  av.onclick = async () => {
    const was = acctModels, r = await api("provider/keylisted", { id: p.id, account: ref }).catch((e) => (status(e.message, "warn"), null));
    if (acctModels !== was || r === null) return;
    for (const id of r?.known ? r.models.filter((x) => ids.includes(x)) : ids) if (!was.chosen.includes(id)) was.chosen.push(id);
    chips.isConnected ? draw() : renderProviders();
  };
  const all = el("button", "text action", t("All models"));
  all.title = t("Every model of the provider, as an account without a list of its own");
  all.onclick = () => own.length ? post([], t("{who} serves every model again", { who: name })) : (acctModels = null, renderProviders());
  const x = el("button", "text", t("Cancel"));
  x.onclick = () => { acctModels = null; renderProviders(); };
  foot.append(el("span", "hint", t(isKey ? "Only the models picked go to this key; the others go to the provider's other keys." : "Only the models picked go to this account; the others go to the provider's other accounts.")), el("span", "grow"), av, all, x, save);
  box.append(chips, foot, acctAddedFold(p, ref, isKey, name));
};

// acctAddedFold: under Advanced, folded, the model ids the account or key
// was given beyond the provider's list (DD on Discord: Claude Mythos 5.2
// on one setup-token account, which no list names). Agents are offered
// them, and they go to this account or key alone.
function acctAddedFold(p, ref, isKey, name) {
  const had = p.accountAdded?.[String(ref).toLowerCase()] || [];
  const [fold, inner] = advFold({ cls: "acm-added", open: had.length > 0 || acctModels?.addedOpen, keep: (o) => { if (acctModels) acctModels.addedOpen = o; }, inner: "acm-added-in" });
  const i = input(had.join(", "), t(isKey ? "Model ids this key has beyond the list, comma separated" : "Model ids this account has beyond the list, comma separated"));
  i.setAttribute("aria-label", t("Added model ids"));
  const save = el("button", "text", t("Save"));
  const ids = () => [...new Set(i.value.split(/[\s,]+/).filter(Boolean))];
  const sync = () => { save.disabled = ids().join() === had.join(); };
  i.oninput = sync;
  save.onclick = () => {
    const models = ids();
    save.classList.add("busy");
    accountAction("provider/accountadded", { id: p.id, account: ref, allow: models },
      models.length ? t("{who} also serves {models}", { who: name, models: models.join(", ") }) : t("{who} serves no added models", { who: name }));
  };
  const was = i.onkeydown;
  i.onkeydown = (e) => { was?.(e); if (e.key === "Enter" && !save.disabled) save.onclick(); };
  sync();
  inner.append(i, save);
  return fold;
}
