// Models new to the user (canlee886 on X: GPT-6.3-Astra, which a
// background fetch brought, sat under Picked only's "Show the other 4",
// and Fetch models said "same as last time"). app.js imports this when
// Providers loads, so it weighs nothing on the core.
//
// modelsSeen: by provider, the ids of its vendor's list the user has had
// in front of them, kept here. One listed since, by a background fetch
// too, and not picked is new in its editor, drawn under Picked only and
// marked, till it is picked or the editor saved. A provider with none kept
// takes its list as seen, but for what its vendor listed in the last week
// (recent); one not fetched yet, magpie's catalog, has none to see.
const KEY = "modelsSeen";
function modelsSeen() { return modelsSeen.v ||= kept(KEY, {}); }
addEventListener("storage", (e) => { if (e.key === "magpie." + KEY) modelsSeen.v = null; }); // another window's

// seeModels: a record for each fetched provider of ps that has none, or
// for every one when saved (a Save sees them all)
window.seeModels = function seeModels(ps, saved) {
  let all = null;
  for (const p of ps) {
    if (!p?.fetched || !saved && modelsSeen()[p.id]) continue;
    all ||= modelsSeen.v = kept(KEY, {});
    all[p.id] = p.models.map((m) => m.id).filter((id) => saved || !p.recent?.includes(id));
  }
  if (all) keep(KEY, all);
};

// freshModels: p's models new to the user and not among picks; its
// record made here if Providers' own seeModels hasn't run yet (a slow
// load of this file can let the editor's redraw come first)
window.freshModels = function freshModels(p, picks) {
  if (!modelsSeen()[p.id]) seeModels([p]);
  const seen = modelsSeen()[p.id];
  if (!seen || decideOnly(p)) return [];
  const s = new Set(seen);
  return p.models.filter((m) => !s.has(m.id) && !picks.includes(m.id) && !m.disabled);
};

// listChangeSaid: how a fetched list differs from the one before
// (provider.ListChange), none on a first fetch; first, by name, the models
// new to the user (fresh), whenever they came, in place of a count
window.listChangeSaid = function listChangeSaid(c, fresh = []) {
  const a = c?.added?.length || 0, d = c?.removed?.length || 0, out = [];
  if (fresh.length) out.push(t("New: {models}", { models: fresh.slice(0, 3).join(", ") + (fresh.length > 3 ? " " + t("and {n} more", { n: fresh.length - 3 }) : "") }));
  else if (a) out.push(t(a === 1 ? "1 new model" : "{n} new models", { n: a }));
  if (d) out.push(t(d === 1 ? "1 fewer model" : "{n} fewer models", { n: d }));
  return out.length || !c ? out : [t("same as last time")];
};

// fetchSaid: what Fetch models says after the count, its list now seen;
// new ones named against picks, the editor's draft's, else the saved
window.fetchSaid = function fetchSaid(r, picks) {
  const p = r.provider;
  if (p) seeModels([p]);
  return listChangeSaid(r.change, p ? freshModels(p, picks || p.chosen || []).map((m) => m.name || m.id) : []);
};

// refetchModels is the editor's Fetch models (again) of p, its button
// refresh: the list asked with the key and options typed, merged as
// Refetch merges, what changed said and the editor drawn again
window.refetchModels = async function refetchModels(p, refresh) {
  refresh.classList.add("busy");
  try {
    // and a plugin's options as the form has them, saved or not
    // (withtee on X: "Free models only" turned off still listed the
    // free models alone until a Save)
    const form = draft;
    const body = { ...asTyped(), id: p.id };
    if (form?.pluginOptions) body.pluginOptions = form.pluginOptions;
    if (p.takesListOff && form) body.listOff = !!form.listOff;
    const r = await api("provider/models", body);
    if (r.preview) {
      if (draft !== form || editing !== p.id) return;
      previewLists.set(form, r.preview);
      unpickedShown = p.id;
    }
    // picks the vendor dropped leave this editor's draft too, or Save put them back
    if (r.dropped?.length && editing === p.id && draft) draft.chosen = draft.chosen.filter((x) => !r.dropped.includes(x));
    // its only picks dropped: the editor waits for them, as reopened it would (awayText)
    if (!draft?.chosen[0] && p.chosen?.[0] && r.provider?.picksAway?.[0] && editing === p.id) Object.assign(draft, { away: r.provider.picksAway, picking: true });
    // and how it differs from the list before, a second longer to read it (chen on Discord),
    // with the models in it new to the user and not picked (canlee886 on X)
    // and the keys whose lists weren't read, which keep the models they had (#9997)
    const said = [t("{p}: {n} models", { p: p.name, n: r.count }), ...fetchSaid(r, editing === p.id && draft?.chosen),
      ...(r.unread ? [t("{n} of {m} keys not read", { n: r.unread, m: r.keys })] : [])].join(" · ");
    status(said, r.unread ? "warn" : "ok", statusShown(said, 3500) + 1000);
    if (r.preview) return renderProviders();
    // the redraw keeps the draft and its picks (#464)
    await loadProviders();
  } catch (e) { statusErr(e); refresh.classList.remove("busy"); }
};

// forgetModels is the editor's Forget of p, its button forget: the list
// fetched from the vendor dropped, the models.dev one used till the next
// fetch; the picks stay in the draft, as on a Fetch models
window.forgetModels = async function forgetModels(p, forget) {
  forget.classList.add("busy");
  try { await api("provider/unfetch", { id: p.id }); await loadProviders(); }
  catch (e) { statusErr(e); forget.classList.remove("busy"); }
};
