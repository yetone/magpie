// The state read again while a plugin's account offers the models from
// before its sign-in (state.fetching, provider.PluginListsComing): the
// rows and an open model picker get the account's own once the plugins
// answer, where the picker opened before showed the plugin's fallback
// list until it was closed and opened again (#8562, wcqqq1214). app.js
// imports this only while the state says so (stateWhileFetching), so it
// weighs nothing on the core.

// rePick puts an open agent picker's choices as the state just read has
// them, on its field's button drawn again: what is typed in the filter,
// the section shown and the choice under the cursor stay.
function rePick() {
  if (!pick || pick.effortPicker || !pick.agent.fields?.includes(pick.field)) return;
  const agent = state.agents.find((a) => a.id === pick.agent.id);
  const field = agent?.fields.find((f) => f.key === pick.field.key);
  if (!field) return;
  const { options, groups } = pickerOptions(agent, field, pick.only);
  const was = pick.items?.[pick.cursor]?.value;
  let anchor = pick.anchor;
  if (!anchor.isConnected) {
    anchor = document.querySelector(`.agent[data-id="${CSS.escape(agent.id)}"] .field[data-key="${CSS.escape(field.key)}"]`);
    if (!anchor) return closePicker();
    anchor.classList.add("open");
  }
  Object.assign(pick, { agent, field, options, groups, anchor });
  if (!["all", "favorites"].includes(pick.groupFilter) && !groups.includes(pick.groupFilter)) pick.groupFilter = "all";
  filter((o) => o.value === was);
}

// modelsFreshNow reads the state again in 2.5 s, and again after while it
// still says fetching; one timer is armed at a time, as every drawing of
// the rows asks. A read under another open menu waits for it to close,
// and one made while the state was replaced (a change, the window back)
// is dropped for it.
let timer = null;
window.modelsFreshNow = function () {
  if (timer || !state?.fetching) return;
  timer = setTimeout(async () => {
    timer = null;
    if (document.hidden || document.querySelector(".pop:not([hidden]):not(#pop)") || (pick && !pick.modelPicker)) return modelsFreshNow();
    const was = state;
    let next;
    try { next = await api("state"); } catch { return modelsFreshNow(); }
    if (state !== was) return modelsFreshNow();
    if (JSON.stringify(next.agents) === JSON.stringify(state.agents)) state.fetching = next.fetching;
    else {
      state = { ...state, agents: next.agents, unlisted: next.unlisted, fetching: next.fetching };
      renderAgents();
      rePick();
    }
    modelsFreshNow();
  }, 2500);
};
