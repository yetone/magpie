// Hide or Show one agent, from its menu or its row in the Hidden fold.
// app.js imports this the first time, so it weighs nothing on the core.
self.agentHide = function (a, hide) {
  const s = state.settings || {};
  const { all } = arrangeAgents();
  let hidden = hiddenIds().filter((x) => x !== a.id);
  if (hide) { hidden.push(a.id); unhid.delete(a.id); }
  // the rows that change go on the panel's edge, as the fold does
  agentsGlide = hide ? ROLLUP : UNROLL;
  saveArrangement(all.map((x) => x.id), hidden, []);
  // hidden, it says where it went; shown unset, why it stays folded
  const still = !hide && arrangeAgents().folded.includes(a);
  const until = connectable(a) ? "{agent} is no longer hidden · it stays under Not set up until it is connected"
    : "{agent} is no longer hidden · it stays under Not set up until a model is picked for it";
  status(t(hide ? "{agent} hidden · find it under Hidden at the bottom"
    : still ? until : "{agent} shown", { agent: a.name }), "ok", hide || still ? 4000 : 1800);
};

self.agentHere = async function (a, on) {
  try {
    const s = await writingPrefs(api("agents/here", { agent: a.id, on }));
    state.settings = { ...state.settings, agentsHere: s.agentsHere || [] };
    renderAgents();
    status(t(on ? "{agent}'s picks stay on this computer" : "{agent}'s picks sync with your other computers again", { agent: a.name }), "ok", 2500);
  } catch (e) { statusErr(e); }
};
