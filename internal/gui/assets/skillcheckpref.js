// Settings › Privacy & Security › Advanced's Check plugins and skills
// before use
// (gandli on X): the skill check (internal/skillscan) on or off, drawn by
// app.js's renderSettings through modDraw, out of the core. On, as by
// default, the Plugins page and the Library tag what their files say and
// an install with warnings waits for the user; off, nothing is read,
// tagged or held back. Its fold opens of itself when it is off.
window.renderSkillCheck = function (s, keep) {
  const r = el("div", "row pref");
  r.id = "skillCheckRow";
  const who = el("div", "who");
  who.append(el("div", "name", t("Check plugins and skills before use")),
    el("div", "sub", t("A local rule check tags what their files tell an agent to do, and an install with warnings waits for you. Off, nothing is checked or held back")));
  const val = el("div", "val");
  val.append(segsOO(!s.skillCheckOff, (v) => {
    savePrefs({ ...keep, skillCheckOff: !v }).then(() => window.skillCheck?.forget());
  }));
  r.append(who, val);
  privacyFold("check", [r], !!s.skillCheckOff);
};
