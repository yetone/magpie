// Settings › General › Get started: the Agents page's card, once its ×
// put it away, brought back (nothing did, and a user who hid it before
// setting up had no guide left). The row shows only while the card is
// hidden and would show otherwise, so it is seldom there. navpages.js
// imports this when Settings draws, so it weighs nothing on the core.
// The card's own seldom-run actions live here too (guideDo in app.js).
window.guideBack = function () {
  const row = $("#guideBackRow");
  if (!row || !state) return;
  const set = ((state.served || 0) > 0 || anyMagpieModels()) && state.agents.some((a) => a.wired);
  row.hidden = gatewayMode || !state.settings?.guideHidden || set;
  if (row.hidden || row.querySelector("button")) return;
  const b = el("button", "text", t("Show"));
  b.type = "button";
  b.onclick = async () => {
    b.disabled = true;
    try {
      prefs = await writingPrefs(api("settings/guide", { hidden: false }));
      state.settings = prefs;
      renderAgents();
      status(t("Get started is back on the Agents page"), "ok");
    } catch (err) {
      statusTErr(err);
    }
    b.disabled = false;
    window.guideBack();
  };
  row.append(b);
};

// Get started's step 3: a template to start a routing group from, the
// most harmless first: each behind the other changes no model the agent
// asked for until one fails. app.js imports this once the groups and
// templates are read, before it draws the card with them.
const TEMPLATES = ["steady", "thrifty", "smart"];
const NAMES = { smart: "Hard to strong, easy to cheap", thrifty: "Cheap first", steady: "Never stuck" };
const SAYS = {
  smart: "A hard task goes to the strongest model, an easy one and compaction to a cheap one",
  thrifty: "A cheap model first; the strongest for high reasoning, or when the cheap ones fail",
  steady: "The strongest model of each provider, each behind the other: one down doesn't stop the agent",
};
window.guideOffer = function (acts, body) {
  const tp = TEMPLATES.map((k) => guideGroups?.templates?.find((x) => x.kind === k && !x.need && x.group?.members?.length)).find(Boolean);
  if (!tp) return;
  const name = t(NAMES[tp.kind] || tp.group.name);
  const add = el("button", "text primary guide-go guide-tpl", t("Add “{name}”", { name }));
  add.type = "button";
  add.dataset.kind = tp.kind;
  add.title = t(SAYS[tp.kind] || "") + "\n" + tp.group.members.join(" → ");
  add.disabled = !!guideBusy;
  add.onclick = (e) => { e.stopPropagation(); window.guideTemplate(tp, name); };
  acts.prepend(add);
  body.append(el("span", "guide-say guide-tpl-say", t(SAYS[tp.kind] || "")));
};

window.guideTemplate = async function (tp, name) {
  if (guideBusy) return;
  guideBusy = "template";
  guideRedraw();
  try {
    guideGroups = await api("groups/template", { kind: tp.kind, name });
    guideBusy = "";
    status(t("Added {name}", { name }), "ok");
    // the agents' pickers list the new group
    state = await api("state");
    renderAgents();
  } catch (err) {
    guideBusy = "";
    guideRedraw();
    status(t(err.message), "err");
  }
};

// gone at the press and said so, not once the setting is written, which
// took seconds (chen on Discord, 12-18, of the Routing panel's Hide); a
// write that fails brings the card back and says why
window.hideGuide = async function () {
  if (guideBusy) return;
  const was = state.settings?.guideHidden;
  guideBusy = "hide";
  state.settings = { ...state.settings, guideHidden: true };
  renderAgents();
  status(t("Get started hidden; Settings › General brings it back"), "ok");
  try {
    prefs = await writingPrefs(api("settings/guide", { hidden: true }));
    state.settings = prefs;
    guideBusy = "";
  } catch (err) {
    guideBusy = "";
    state.settings = { ...state.settings, guideHidden: was };
    renderAgents();
    status(t(err.message), "err");
  }
};

// guideConnect: a chip of the card turns an agent on
window.guideConnect = async function (a, ev) {
  if (guideBusy) return;
  guideBusy = a.id;
  guideRedraw();
  try {
    state = await api("agents/connect/" + a.id, {});
    guideBusy = "";
    renderAgents();
    saidOk(null, 7000, a, state.connected);
  } catch (err) {
    guideBusy = "";
    guideRedraw();
    // every model taken out of its list: its list opens at its chip, as
    // at the row's switch (connectSwitch)
    const chip = err.code === "all_hidden" && document.querySelector(`.guide-agent[data-id="${CSS.escape(a.id)}"]`);
    if (chip) {
      noneLeft(a);
      openAgentModels(a, chip, ev);
      return;
    }
    status(t(err.message), "err");
  }
};
