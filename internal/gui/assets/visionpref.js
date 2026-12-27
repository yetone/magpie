// Settings › Models › Images' Image recognition row, and Speech's rows.
// app.js imports this when Settings is drawn, so it weighs nothing on the
// core.

// renderImages: the model that describes images to a model that can't see
// them — the one magpie picks, one named, or none, and then such an image
// is turned away.
window.renderImages = function renderImages(s, keep) {
  const box = $("#imagesList");
  box.replaceChildren();
  const models = s.visionModels || [];
  const named = namedIn(models);
  const r = el("div", "row pref");
  r.id = "visionRow"; // a link to it: an image description's (ownAsk)
  const who = el("div", "who");
  const v = s.vision || "";
  who.append(el("div", "name", t("Image recognition")), el("div", "sub",
    v === "off" ? t("A model that can't see images is sent none: a request with one in its latest message is turned away")
    : t("When the model in use can't see images, this one describes them to it, once for each image")));
  const b = el("button", "rt-cond on");
  const icOf = (id) => models.find((x) => x.id === id)?.icon;
  // the model picked here that magpie can't find any more is said, with
  // what describes in its place, not shown as if it were in use
  const gone = v && v === s.visionMissing;
  if (v === "off") b.append(el("span", "", t("Off")));
  else if (gone) b.append(icon("generic"), el("span", "", v + " · " + t("missing")));
  else if (v) b.append(icon(icOf(v) || "generic"), el("span", "", named(v)));
  else {
    if (s.visionAuto) b.append(icon(icOf(s.visionAuto) || "generic"));
    b.append(el("span", "", tLead("Automatic", s.visionAuto ? named(s.visionAuto) : t("no model that sees"))));
  }
  if (gone) who.append(el("div", "sub err vision-missing", s.visionAuto
    ? t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, describes images in its place. Pick another model here.", { model: v, auto: named(s.visionAuto) })
    : t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. No other model sees, so images are turned away. Pick another model here.", { model: v })));
  // a custom provider's model nothing says takes images isn't offered: say
  // where it is marked, by the editor's own words (nexnull on Discord)
  const notMarked = s.visionNotMarked || [];
  if (v !== "off") who.append(...libWay("magpie-vision", t("Give agents Magpie Image Recognition…"), "vision-mcp-lib"));
  if (notMarked.length && v !== "off") who.append(el("div", "sub vision-not-marked", t("Models of {providers} aren’t listed until marked in their provider’s {names} › {images}",
    { providers: notMarked.join(", "), names: t("Model settings"), images: t("Accepts images") })));
  b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "vision", label: "model", value: v, options: [
    { value: "", label: t("Automatic"), note: s.visionAuto ? named(s.visionAuto) : t("no model that sees"), reset: true },
    { value: "off", label: t("Off"), note: t("no description for models that can't see"), reset: true },
    ...models.map(modelOpt)],
  onPick: (id) => { if (id !== v) savePrefs({ ...keep, vision: id }); } }, b, ev);
  const val = el("div", "val");
  val.append(b);
  if (v !== "off") sideEffortChip(val, s.visionEfforts, s.visionEffort || "", s.visionEffortNow, "vision-effort",
    "thinking off", (e) => savePrefs({ ...keep, visionEffort: e }));
  r.append(who, val);
  box.append(r);
  renderImageGen(s, keep, box);
  mcpRows(s, box);
  renderSpeech(s, keep);
};

// renderImageGen: the model magpie's generate_image tool draws with — the
// one magpie picks, one named, or none — and where agents are given the tool.
// Drawn under Image recognition's row, from here only.
function renderImageGen(s, keep, box) {
  const models = s.imageGenModels || [];
  const named = namedIn(models);
  const icOf = (id) => models.find((x) => x.id === id)?.icon;
  const v = s.imageGen || "";
  // a pick that stands for a listed model shows as it, and is kept as saved
  // until another is picked: a ChatGPT account's gpt-image-2.5 is its one
  // GPT Image, as the backend draws the same for any name (#1865)
  const shown = s.imageGenShown || v;
  // a picked model magpie can't find any more is said, as Image recognition's
  const gone = v && v === s.imageGenMissing;
  const r = el("div", "row pref");
  r.id = "imageGenRow";
  const who = el("div", "who");
  // the Library gives agents the tool, and can be off (#2091, nailuoGG)
  const libOff = featuresOff.has("library");
  const sub = el("div", "sub wraps",
    v === "off" ? t("Agents given Magpie Image can't generate images or videos: the tool says it is off")
    : gatewayMode ? t("The model the Image generation MCP server below draws with, for the agents that add it; images come back in their answer")
    : libOff ? t("The model Magpie Image draws with. Agents get the Magpie Image tool from the Library, which is turned off in Plugins › Built-in; images are saved in their project")
    : t("The model Magpie Image draws with. Agents get the Magpie Image tool from the Library; images are saved in their project"));
  who.append(el("div", "name", t("Image generation")), sub);
  if (v !== "off") who.append(...libWay("magpie-image", t("Give agents Magpie Image…"), "image-gen-tool"));
  // ChatGPT's images backend picks the model itself, so its one entry says
  // so where it draws, picked or automatic (#1865)
  const draws = v === "off" || gone ? "" : v ? shown : s.imageGenAuto;
  if (models.find((x) => x.id === draws)?.vendorPicks) who.append(el("div", "sub image-gen-vendor", t("ChatGPT's image backend picks the GPT Image version itself and doesn't say which; to choose one, use an OpenAI API key")));
  // a pick unticked in its provider's editor since still draws, and says so
  if (s.imageGenHidden && !gone && v !== "off") who.append(el("div", "sub image-gen-hidden", t("{model}, picked here, is unticked in its provider's Image models: it still draws, but leaves this list once another is picked. Tick it there to keep it listed.", { model: named(shown) })));
  if (gone) who.append(el("div", "sub err image-gen-missing", s.imageGenAuto
    ? t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, draws in its place. Pick another model here.", { model: v, auto: named(s.imageGenAuto) })
    : t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. No other model draws, so a request that names no model is turned away. Pick another model here.", { model: v })));
  if (!gone) who.append(...endsLine(s.imageGenEnds, v, s.imageGenAuto));
  const b = el("button", "rt-cond on");
  if (v === "off") b.append(el("span", "", t("Off")));
  else if (gone) b.append(icon("generic"), el("span", "", v + " · " + t("missing")));
  else if (v) b.append(icon(icOf(shown) || "generic"), el("span", "", named(shown)));
  else {
    if (s.imageGenAuto) b.append(icon(icOf(s.imageGenAuto) || "generic"));
    b.append(el("span", "", tLead("Automatic", s.imageGenAuto ? named(s.imageGenAuto) : t("no model that draws"))));
  }
  // a routing group (no provider of its own) goes with the others, as in
  // an agent's picker, not in a group of its own with its own rail button
  const opt = (x) => ({ value: x.id, label: x.name || x.id, note: x.vendorPicks ? x.providerName + " · " + t("ChatGPT picks the model") : x.providerName, icon: x.icon, group: x.provider ? x.providerName : ROUTING_GROUPS, ref: x.id });
  b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "imageGen", label: "model", value: shown, options: [
    { value: "", label: t("Automatic"), note: s.imageGenAuto ? named(s.imageGenAuto) : t("no model that draws"), reset: true },
    { value: "off", label: t("Off"), note: t("no images generated"), reset: true },
    ...models.map(opt)],
  onPick: (id) => { if (id !== shown) savePrefs({ ...keep, imageGen: id }); } }, b, ev);
  const val = el("div", "val");
  val.append(b);
  r.append(who, val);
  box.append(r);
  // Video generation's row (#1399), drawn by videogen.js, and Image
  // resolution's after it (skingstyle48487 on X)
  if (v !== "off") {
    const vr = el("div", "row pref");
    box.append(vr);
    if (!window.videoGenFill) vr.hidden = true;
    modDraw("videoGenFill", () => import("./videogen.js"), () => videoGenFill(vr, s, keep));
  }
  // how long a vendor is given to draw an image and send it: 5 minutes
  // unless set, as a slow image endpoint needs more (neighbads on X)
  box.append(waitRow("imageTimeoutRow", t("Image generation timeout"), t("How long a provider is given to draw an image and send it, before the request is given up. A slow image endpoint may need longer"),
    [5, 10, 15, 30, 60], s.imageTimeout > 0 ? s.imageTimeout : 5, "{n} min", (n) => savePrefs({ ...keep, imageTimeout: n })));
}

// endsLine: the line of a row whose model its vendor stops serving, picked
// being the row's setting and auto the model Automatic takes today: the day
// it ends; once it has come, for a model the user picked, that another is to
// be picked, or a provider added when auto has none; for Automatic, only
// said when nothing takes over, that another provider is needed. ends.other:
// auto has none, and there is another to pick (gateway.Ending).
function endsLine(ends, picked, auto) {
  if (!ends) return [];
  const at = { model: ends.model, date: ends.day };
  return [el("div", "sub wraps model-ends" + (ends.past && picked ? " err" : ""),
    !ends.model ? ends.other ? t("OpenAI ended its text-to-speech models on 2027-01-06. Pick another model here.")
      : t("OpenAI ended its text-to-speech models on 2027-01-06. Add another provider that has one, such as Gemini or DeepSeek.")
    : !picked ? ends.other ? t("OpenAI ends {model} on {date}. Pick another model here before then.", at)
      : t("OpenAI ends {model} on {date}. Add another provider before then, such as Gemini or DeepSeek.", at)
    : ends.past && !auto && !ends.other ? t("OpenAI ended {model} on {date}. Add another provider, such as Gemini or DeepSeek.", at)
    : ends.past ? t("OpenAI ended {model} on {date}. Pick another model here.", at)
    : t("OpenAI ends {model} on {date}.", at))];
}

// renderSpeech: Settings › Models › Speech (Hank on Discord), the model
// speech is turned into text with and the one text is read aloud with,
// picked as Images' image generation model is: Automatic (the first one
// a provider that is on serves), Off, or a model. A pick magpie can't
// find any more is said, with what is used in its place.
function renderSpeech(s, keep) {
  const box = $("#speechList");
  if (!box) return;
  box.replaceChildren();
  for (const [key, name, none, off] of [
    ["speechToText", t("Speech to text"), t("no speech-to-text model"), t("no voice input")],
    ["textToSpeech", t("Text to speech"), t("no text-to-speech model"), t("nothing read aloud")],
  ]) {
    const models = s[key + "Models"] || [], named = namedIn(models), auto = s[key + "Auto"] || "";
    const icOf = (id) => models.find((x) => x.id === id)?.icon;
    const v = s[key] || "", gone = v && v === s[key + "Missing"];
    const r = el("div", "row pref"), who = el("div", "who");
    r.id = key + "Row";
    who.append(el("div", "name", name));
    if (gone) who.append(el("div", "sub err speech-missing", auto
      ? t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. {auto}, the automatic choice, is used in its place. Pick another model here.", { model: v, auto: named(auto) })
      : t("{model}, picked here, isn't set up any more: its provider was removed or turned off, or no longer has it. No other model serves, so a request that names no model is turned away. Pick another model here.", { model: v })));
    else who.append(...endsLine(s[key + "Ends"], v, auto));
    const b = el("button", "rt-cond on");
    b.setAttribute("aria-label", name);
    if (v === "off") b.append(el("span", "", t("Off")));
    else if (gone) b.append(icon("generic"), el("span", "", v + " · " + t("missing")));
    else if (v) b.append(icon(icOf(v) || "generic"), el("span", "", named(v)));
    else {
      if (auto) b.append(icon(icOf(auto) || "generic"));
      b.append(el("span", "", tLead("Automatic", auto ? named(auto) : none)));
    }
    b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key, label: "model", value: v, options: [
      { value: "", label: t("Automatic"), note: auto ? named(auto) : none, reset: true },
      { value: "off", label: t("Off"), note: off, reset: true },
      ...models.map(modelOpt)],
    onPick: (id) => { if (id !== v) savePrefs({ ...keep, [key]: id }); } }, b, ev);
    const val = el("div", "val");
    val.append(b);
    r.append(who, val);
    box.append(r);
  }
}
