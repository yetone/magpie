// Settings › Models › Advanced's Translation: the model the Plugins page's
// and the Library's listings are translated into the window's language
// with (settings.Translate, Timzevk on X): magpie's choice, one named, or
// none, and then they are shown as written. Until the user picks one, or
// says yes where the listings ask (settings.TranslateOK, freefcw on X:
// "不要擅自发起请求"), the row reads Ask first and nothing is translated;
// Automatic picked here is that yes too. A line under it says what is done
// with the installed skills' descriptions, which are asked about apart.
// Group drafting beside it: the
// model a routing group is drafted and changed with
// (settings.GroupDraft, YALLFM on X), magpie's choice or one named; the
// Routing page's draft picks it too. app.js imports this when Settings
// draws the Models page, so it weighs nothing on the core.

// translateFill draws the row into box
window.translateFill = function (box, s, keep) {
  const models = s.titleModels || [];
  const named = namedIn(models);
  const icOf = (id) => models.find((x) => x.id === id)?.icon;
  const v = s.translate || "";
  const gone = v && v === s.translateMissing;
  const asks = !v && !s.translateOK;
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val");
  r.id = "translateRow";
  who.append(el("div", "name", t("Translation")), el("div", "sub wraps", t("Translates the listings on the Plugins page and in the Library into the app's language")));
  if (gone) who.append(el("div", "sub err translate-missing", s.translateAuto
    ? t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, translates in its place. Pick another model here.", { model: v, auto: named(s.translateAuto) })
    : t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. Listings are shown as written. Pick another model here.", { model: v })));
  // the installed skills' answer, given over the Library's list for the
  // provider it named (settings.TranslateSkills, GoldenLoaf12h on X),
  // changed here for the one they would go to now. Stop takes back every
  // yes, so none stays translated
  if (v !== "off") {
    const to = s.translateSkillsTo || {}, yes = to.said === "yes", no = to.said === "no";
    const line = el("div", "sub wraps translate-skills", t(yes ? "Your installed skills' descriptions are translated too"
      : no && to.kept ? "No more of your installed skills' descriptions are translated; those that were stay"
      : no ? "Your installed skills' descriptions stay as written"
      : "Before it translates your installed skills' descriptions, the Library asks"));
    if (yes || no && to.to) {
      const x = el("button", "sub-more", yes ? t("Stop translating them") : t("Translate them too"));
      x.type = "button";
      if (no) x.title = t("Only the descriptions are sent, to {model}.", { model: [to.name, to.provider].filter(Boolean).join(" · ") });
      const said = yes ? Object.fromEntries([to.to, ...Object.keys(s.translateSkills || {})].map((id) => [id, "no"])) : { [to.to]: "yes" };
      x.onclick = () => savePrefs({ ...keep, translateSkills: said }).then(() => window.skillAboutsAgain?.());
      line.append(" ", x);
    }
    who.append(line);
  }
  const b = el("button", "rt-cond on");
  if (v === "off") b.append(el("span", "", t("Off")));
  else if (gone) b.append(icon("generic"), el("span", "", v + " · " + t("missing")));
  else if (v) b.append(icon(icOf(v) || "generic"), el("span", "", named(v)));
  else if (asks) b.append(el("span", "", t("Ask first")));
  else {
    if (s.translateAuto) b.append(icon(icOf(s.translateAuto) || "generic"));
    b.append(el("span", "", s.translateAuto ? t("Automatic") + " · " + named(s.translateAuto) : t("Automatic")));
  }
  b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "translate", label: "model", value: asks ? null : v, options: [
    { value: "", label: t("Automatic"), note: s.translateAuto ? named(s.translateAuto) : "", reset: true },
    { value: "off", label: t("Off"), note: t("shown as written"), reset: true },
    ...models.map(modelOpt)],
  onPick: (id) => {
    if (id === v && !(asks && id === "")) return;
    // the listings held for an answer are asked for again once it's saved
    savePrefs({ ...keep, translate: id, ...(id === "" && { translateOK: true }) }).then(() => window.translateAgain?.());
  } }, b, ev);
  val.append(b);
  r.append(who, val);
  // gateway mode has no Codex sheet, yet the other computers' Codex reads its
  // auto-review model from this one (codexcat's list), so this fold holds the
  // row then (devjia on Discord); Codex's sheet takes it back by id. The
  // rows are the fold's "models" part, after Web search's and Routing's
  const review = document.getElementById("codexAutoReviewRow");
  moreRows(box, "models", [r, groupDraftRow(s, keep), ...gatewayMode ? [review] : []]);
  if (gatewayMode) return;
  delete review.dataset.part;
  if (!review.parentElement) document.getElementById("agentPrefRows").append(review);
};

// groupDraftRow is Group drafting's row: Automatic is the model
// Translation's Automatic names (gui.draftAuto)
function groupDraftRow(s, keep) {
  const models = s.titleModels || [];
  const named = namedIn(models);
  const icOf = (id) => models.find((x) => x.id === id)?.icon;
  const v = s.groupDraft || "", auto = s.translateAuto || "";
  const gone = v && v === s.groupDraftMissing;
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val");
  r.id = "groupDraftRow";
  who.append(el("div", "name", t("Group drafting")), el("div", "sub wraps", t("Drafts routing groups from what you describe")));
  if (gone) who.append(el("div", "sub err group-draft-missing", auto
    ? t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, drafts in its place. Pick another model here.", { model: v, auto: named(auto) })
    : t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. Pick another model here.", { model: v })));
  const b = el("button", "rt-cond on");
  if (gone) b.append(icon("generic"), el("span", "", v + " · " + t("missing")));
  else if (v) b.append(icon(icOf(v) || "generic"), el("span", "", named(v)));
  else {
    if (auto) b.append(icon(icOf(auto) || "generic"));
    b.append(el("span", "", auto ? t("Automatic") + " · " + named(auto) : t("Automatic")));
  }
  b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "groupDraft", label: "model", value: v, options: [
    { value: "", label: t("Automatic"), note: auto ? named(auto) : "", reset: true },
    ...models.map(modelOpt)],
  onPick: (id) => { if (id !== v) savePrefs({ ...keep, groupDraft: id }); } }, b, ev);
  val.append(b);
  // how hard it thinks as it drafts (chen on Discord)
  sideEffortChip(val, s.groupDraftEfforts, s.groupDraftEffort || "", s.groupDraftEffortNow, "group-draft-effort",
    "thinking off", (e) => savePrefs({ ...keep, groupDraftEffort: e }));
  r.append(who, val);
  return r;
}
