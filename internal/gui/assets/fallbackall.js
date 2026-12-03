// Settings › Models › Routing's Fallback models: where every provider's
// requests go on to, in order, once the provider and its own fallbacks
// can't take them (settings.Fallback, GoldenLoaf12h on X: "允许一个全局
// fallback，这样即使某个供应商的模型不能用了，任务也不会停止"). Models
// and routing groups, as numbered chips: a chip's picker changes or
// removes it, Add puts one at the end. app.js imports this when Settings
// draws the Models page, so it weighs nothing on the core.

// fallbackAllFill draws the row first in box
window.fallbackAllFill = function (box, s, keep) {
  const models = s.titleModels || [];
  const named = namedIn(models);
  const icOf = (id) => models.find((x) => x.id === id)?.icon;
  const list = s.fallback || [];
  const save = (v) => savePrefs({ ...keep, fallback: v });
  // what can still be picked: those not listed already, the chip's own kept
  const free = (mine) => models.filter((m) => m.id === mine || !list.includes(m.id)).map(modelOpt);
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val searcher-then-list");
  r.id = "fallbackAllRow";
  who.append(el("div", "name", t("Fallback models")), el("div", "sub", t("For every provider, after its own fallbacks")));
  list.forEach((x, n) => {
    const b = el("button", "rt-cond on searcher-then-pick");
    b.type = "button";
    b.append(el("span", "searcher-then-n", `${n + 1}.`), icon(icOf(x) || "generic"), el("span", "", named(x)));
    b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "fallback", label: "model", value: x, any: false,
      options: [{ value: "", label: t("Remove"), reset: true }, ...free(x)],
      onPick: (id) => { if (id !== x) save(id ? list.map((y, i) => i === n ? id : y) : list.filter((_, i) => i !== n)); } }, b, ev);
    val.append(b);
  });
  const left = free("");
  if (left.length) {
    const add = el("button", "text searcher-then-add", t("Add"));
    add.type = "button";
    add.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "fallback", label: "model", value: "", any: false, options: left,
      onPick: (id) => { if (id) save([...list, id]); } }, add, ev);
    val.append(add);
  }
  r.append(who, val);
  box.querySelector("#fallbackAllRow")?.remove();
  box.prepend(r);
};
