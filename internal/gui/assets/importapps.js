// A row of the Import from other apps dialog: a provider another app has,
// its tick, and when magpie has one by that name already, how it comes in.
// openImportApps imports this before the dialog draws (renderImportApps),
// so it weighs nothing on the core.
window.importAppRow = function importAppRow(ia, s, it, recount, boxes) {
  const p = it.provider;
  const pick = ia.picks[s.id + "\n" + it.ref];
  const row = el("label", "approw" + (pick ? "" : " dim"));
  const box = el("input");
  box.type = "checkbox";
  box.checked = !!pick?.on;
  box.disabled = !pick;
  box.onchange = () => { pick.on = box.checked; recount(); };
  if (pick) boxes.push(box);
  const who = el("div", "appwho");
  const name = el("div", "name");
  name.append(el("span", "", p.name || it.ref));
  if (it.from) name.append(el("span", "from", it.from));
  who.append(name);
  const bits = [];
  const host = hostOf(p.anthropic || p.chat || p.responses || "");
  if (it.skip) bits.push(t(it.skip));
  else {
    if (host) bits.push(host);
    if (p.key) bits.push(p.key);
    if (p.models?.length) bits.push(t(p.models.length === 1 ? "1 model" : "{n} models", { n: p.models.length }));
  }
  who.append(el("div", "sub", bits.join(" · ")));
  if (pick && it.off) who.append(el("div", "sub", t(it.off)));
  if (pick && (it.keyOf || it.status === "taken")) {
    const renamed = () => !!pick.name?.trim() && pick.name.trim() !== p.name;
    const choices = () => {
      const opts = [];
      if (it.keyOf) opts.push(["key", t("Add as another key")]);
      opts.push(["add", t(it.status === "taken" && !it.reserved && !renamed() ? "Keep both" : "Add as a new provider")]);
      // a subscription is never replaced by a provider of keys, nor is
      // anything by one the user gave a name of its own (#1487)
      if (it.status === "taken" && !it.reserved && !renamed()) opts.push(["replace", t("Replace it")]);
      // one way in alone needs no choice
      if (opts.length === 1) { pick.mode = opts[0][0]; const none = el("span"); none.hidden = true; return none; }
      const sg = segs(opts, pick.mode, (m) => { pick.mode = m; if (!pick.on) { pick.on = box.checked = true; recount(); } });
      sg.onclick = (e) => e.preventDefault(); // a click on a choice is not a click on the checkbox
      return sg;
    };
    who.append(el("div", "sub", t(it.reserved ? "{name} is a subscription in magpie; this one comes in beside it as a provider of its own" : "magpie has {name} already", { name: it.existing })));
    let sg = choices();
    if (it.status === "taken") {
      // a name that collides can be changed right here (#1487)
      const nm = input(pick.name ?? p.name, t("e.g. My Relay"));
      nm.className = "appname";
      nm.setAttribute("aria-label", t("Name"));
      nm.onclick = (e) => e.preventDefault(); // typing in it never ticks the row
      nm.oninput = () => {
        pick.name = nm.value;
        if (renamed() && pick.mode === "replace") pick.mode = "add";
        const next = choices();
        sg.replaceWith(next);
        sg = next;
        if (renamed() && !pick.on) { pick.on = box.checked = true; recount(); }
      };
      who.append(nm);
    }
    who.append(sg);
  }
  let tag = null;
  // which provider holds it, so the user can find it (#1486)
  if (it.status === "same" && it.existing) who.append(el("div", "sub", t("magpie has {name} already", { name: it.existing })));
  if (it.status === "same") tag = el("span", "apptag", t("Already added"));
  else if (it.skip) tag = el("span", "apptag", t("Can't import"));
  else if (it.status === "taken") tag = el("span", "apptag", t("Name in use"));
  else if (it.keyOf) tag = el("span", "apptag", t("Same vendor"));
  row.append(box, icon(p.icon || "generic"), who);
  if (tag) row.append(tag);
  return row;
};
