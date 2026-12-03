// The lines under an agent's Model list when its app's menu can't take
// every model it lists: the Codex app's takes 100 (#1262), Antigravity's
// 32 entries (0xBCD18E on X). Each effort is an entry of Antigravity's, so
// the models past its room are listed once with no effort to pick though
// they have efforts, which read as a bug (Neo on Discord): the line names
// them, two and a count past three, and says where to give them efforts
// (modelCountJSON.Unleveled, from the gateway's own fit). app.js imports
// this when such a row opens, so it weighs nothing on the core.
window.menuCaps = function (a) {
  const { menu: max, shown, unleveled: u, entries } = a.models, out = [];
  const cap = (s, c = "") => {
    const w = el("div", "ag-vl ag-warn ag-menu-cap " + c);
    w.append(el("span", "ag-dot"), el("span", "", s));
    out.push(w);
  };
  if (shown > max) cap(t(a.id === "codex" ? "The Codex app's model menu shows only the first {max}: the last {n} models can't be picked there (the Codex CLI's /model lists them all). In Pick, turn off the ones you don't use, or drag the ones you use to the front under Order." : "{agent}'s model menu takes only the first {max} models: the last {n} can't be picked there. In Pick, turn off the ones you don't use, or drag the ones you use to the front under Order.", { agent: a.name, max, n: shown - max }));
  if (u) cap(t("{agent}'s model menu takes {max} entries, one per effort, so it has no effort to pick for {names}. In Pick, turn off the models you don't use, or drag the ones you want efforts for to the front under Order.", { agent: a.name, max: entries, names: new Intl.ListFormat(intlLang()).format(u[3] ? [u[0], u[1], t("{n} more", { n: u.length - 2 })] : u) }), "ag-unleveled");
  return out;
};
