// Kimi Code's subagents (XiaoLing_Arisa on X), one line of its opened row:
// the model each starts on, its effort, and the pool, the other models its
// lead may start one on, as Kimi Code's [secondary_model] has them
// (kimi_secondary.go). Pi's (pi-subagents, pi_subagents.go) is the same
// line with no pool: its model and its thinking, set apart. app.js imports
// this the first time the line shows (connectPanel), so it weighs nothing
// on the core.
const SUB_POOL = "subagent pool";
// Each control of the line says what it is in words (yingxianyu on X: two
// pickers with no words, and no telling the subagents' from the lead's):
// Model, Thinking, Lead may pick. Unset, the model says Same as model, as
// Kimi Code runs a subagent on the lead's, never Kimi's own "default".
const POOL_TAG = "Lead may pick";
function kimiTag(b, word) {
  b.querySelector(":scope > .k")?.remove();
  b.prepend(el("span", "k", t(word)));
  return b;
}
// Pi's thinking unset: pi-subagents' own agents keep the level each names,
// the others run at Pi's default level
const PI_SUB_UNSET = "each subagent's own level, else Pi's default";
const PI_SUB_SET = "for the subagents that name no level of their own";
const SUB_GONE = "{model} isn't available now; the subagents use this until it is back";
// Antigravity CLI's (agy.go) is Pi's line with its model alone: unset, its
// subagents and swarm workers ask for agy's own Gemini models, which run
// only where magpie serves one by that name (songlairui on X)
const AGY_OWN = "agy's own Gemini";
const AGY_SUB_UNSET = "Antigravity CLI's subagents and swarm workers ask for its own Gemini models, which run only where magpie serves them";
// the line's effort title, as drawn and as the picker moves (app.js)
window.subEffSaid = (a, f, opt) => kindOf(a) == "pi"
  ? t("{label}: {value}", { label: t(SUB_EFFORT), value: effortName(opt) }) + "\n" + t(opt.value ? PI_SUB_SET : PI_SUB_UNSET)
  : subEffortTitle(a, { ...f, value: opt.value }, opt);
window.kimiSubLine = function (a, line, fieldBtn) {
  const agy = kindOf(a) == "agy", pi = agy || kindOf(a) == "pi";
  const same = agy ? AGY_OWN : "same as model";
  const sub = a.fields.find((f) => pi ? f.key == "subagent" : f.label === SUB_MODEL);
  const eff = a.fields.find((f) => f.label === SUB_EFFORT);
  // Pi's level holds on any model; Kimi Code's only beside a subagent model
  const off = !pi && !sub.value;
  const m = fieldBtn(sub, "ag-pick");
  const opt = optionFor(sub, sub.value);
  if (!sub.value) {
    // the agent's own icon read as Kimi's own model
    m.querySelector(":scope > .ic")?.remove();
    m.querySelector(":scope > .v").textContent = t(same);
  }
  m.title = t("{label}: {value}", { label: t(SUB_MODEL), value: sub.value ? opt?.label || sub.value : t(same) }) +
    (sub.value ? "" : "\n" + t(agy ? AGY_SUB_UNSET : "each subagent on the lead's model"));
  // Pi's pick on a model magpie stopped giving it, taken off so
  // pi-subagents doesn't refuse every run, and put back when it returns
  // (piSubagentSynced)
  if (sub.gone) {
    m.classList.add("gone");
    m.title += "\n" + t(SUB_GONE, { model: sub.gone.replace(/^magpie\//, "") });
  }
  m.setAttribute("aria-label", m.title);
  const l = line(kimiTag(m, "model"));
  if (eff && (eff.options.length || eff.value)) {
    const b = fieldBtn(off ? { ...eff, value: "" } : eff, "ag-eff");
    b.disabled = off;
    b.title = subEffSaid(a, eff, optionFor(eff, eff.value) || { value: eff.value }) + (off ? "\n" + t("Set a subagent model first") : "");
    b.setAttribute("aria-label", b.title);
    l.append(kimiTag(b, "thinking"));
  }
  if (!pi) l.append(kimiTag(kimiPoolButton(a), POOL_TAG));
  return l;
};

// kimiPoolButton: the other models Kimi Code's lead may start a subagent
// on, ticked in one menu; the subagent model stays among them
function kimiPoolButton(a) {
  const f = a.fields.find((x) => x.label === SUB_POOL);
  const sub = a.fields.find((x) => x.label === SUB_MODEL);
  const names = (v) => String(v || "").split("\n").filter(Boolean);
  const others = names(f.value).filter((v) => v !== sub?.value);
  const b = el("button", "field ag-pick ag-pool");
  b.type = "button";
  b.dataset.key = f.key;
  const label = (v) => optionFor(f, v)?.label || v;
  b.append(svg("M8 3.25v9.5M3.25 8h9.5", 12, 1.6), el("span", "v" + (others.length ? "" : " empty"), others.length ? others.map(label).join(", ") : t("More models")));
  const c = el("span", "chev");
  c.append(svg(CHEV, 11, 1.7));
  b.append(c);
  b.title = t("Models the lead may start a subagent on") + (others.length ? ":\n" + others.map(label).join("\n") : "");
  b.setAttribute("aria-label", b.title);
  // the row is drawn again after each tick: read its fields as they are now
  const live = (label) => state.agents.find((x) => x.id === a.id)?.fields.find((x) => x.label === label);
  b.onclick = (ev) => {
    openPicker({ id: "", name: "", fields: [] }, { key: f.key, label: "model", value: "", multi: true,
      options: f.options.filter((o) => o.value), picked: (id) => names(live(SUB_POOL)?.value).includes(id),
      onPick: async (id) => {
        const p = live(SUB_POOL), s = live(SUB_MODEL)?.value;
        if (!id || !p) return;
        let have = names(p.value);
        // the subagent model's own tick stays: Kimi wants it in the pool
        if (id === s && have.includes(id)) return;
        have = have.includes(id) ? have.filter((x) => x !== id) : [...have, id];
        if (s && have.length && !have.includes(s)) have.unshift(s);
        try {
          state = await api("set", { agent: a.id, field: p.key, value: have.join("\n") });
          renderAgents();
          // the menu stays on the row drawn again, for the next tick
          const at = document.querySelector(`.agent[data-id="${CSS.escape(a.id)}"] .ag-pool`);
          if (pick?.field.key === f.key && at) { pick.anchor = at; at.classList.add("open"); renderList(); }
        } catch (err) { status(t(err.message), "err"); }
      } }, b, ev);
  };
  return b;
}
