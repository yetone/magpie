// A row's clash line, moved out of plugins.js so it weighs nothing on the
// core: plugins.js imports this the first time a row has a clash, and
// draws its rows again when it has come.
// pmClashLine is the providers two installed plugins both sign in to, as
// either row says it. The other one goes by its name, or by where it
// came from when that is this row's name too (one plugin installed
// twice: it read as the plugin naming itself, #565)
window.pmClashLine = function (e, g, nameOfSpec, shownName) {
  const d = el("div", "sub pm-clash" + (g.here ? "" : " warn"));
  const own = shownName(e);
  const copies = g.others.filter((s) => nameOfSpec(s) === own);
  const names = g.names.join(t(", "));
  const many = g.names.length > 1;
  let text;
  if (copies.length && copies.length === g.others.length) {
    const spec = copies.join(t(", "));
    text = g.here
      ? t("Another copy of this plugin ({spec}) signs in to {names} too; this copy serves them", { spec, names })
      : t("Another copy of this plugin ({spec}) serves {names}", { spec, names });
  } else {
    const other = g.others.map(nameOfSpec).join(t(", "));
    text = g.here
      ? many ? t("{other} signs in to {names} too; this one serves them", { other, names }) : t("{other} signs in to {name} too; this one serves it", { other, name: names })
      : many ? t("{names} are served by {other}, which signs in to them too", { other, names }) : t("{name} is served by {other}, which signs in to it too", { other, name: names });
  }
  d.append(el("span", "dot"), el("span", "", text));
  d.title = g.names.map((name) => g.here
    ? t("Two plugins sign in to {name}; magpie runs it on one. Use for {name} on the other one's row switches it", { name })
    : t("Two plugins sign in to {name}; magpie runs it on one. Use for {name} switches it to this one, or remove the one you don't want", { name })).join("\n");
  return d;
};
