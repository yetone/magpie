// The line under an agent's Model list when its app's menu can't take
// every model it lists: the Codex app's takes 100 (#1262), Antigravity's
// 32 entries (0xBCD18E on X). app.js imports this when such a row opens,
// so it weighs nothing on the core.
window.menuCaps = function (a) {
  const { menu: max, shown } = a.models, out = [];
  const cap = (s) => {
    const w = el("div", "ag-vl ag-warn ag-menu-cap");
    w.append(el("span", "ag-dot"), el("span", "", s));
    out.push(w);
  };
  if (shown > max) cap(t(a.id === "codex" ? "The Codex app's model menu shows only the first {max}: the last {n} models can't be picked there (the Codex CLI's /model lists them all). In Pick, turn off the ones you don't use, or drag the ones you use to the front under Order." : "{agent}'s model menu takes only the first {max} models: the last {n} can't be picked there. In Pick, turn off the ones you don't use, or drag the ones you use to the front under Order.", { agent: a.name, max, n: shown - max }));
  return out;
};
