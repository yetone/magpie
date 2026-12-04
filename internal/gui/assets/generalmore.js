// Settings › General › Advanced, drawn by app.js's renderSettings through
// modDraw, so it weighs nothing on the core.

// the Settings row's name says enough on its own (1ooogle on X): a line
// under Provider in model names only for an agent it changes nothing in
window.sayNoNamesInSettings = function sayNoNamesInSettings() {
  const who = $("#plainNamesSegs").parentElement.querySelector(".who"), said = noNamesSaid();
  who.querySelector(".no-names")?.remove();
  if (said) who.append(el("div", "sub no-names", said));
};

window.drawGeneralMore = function drawGeneralMore(s, keep) {
  sayNoNamesInSettings();
  // Linux's app alone: whether WebKitGTK draws on the GPU, read at the
  // next start (webkit_linux.go; ZDegress on X). Unchosen it follows
  // magpie's pick, and a choice equal to it is saved as none, so a
  // later pick (a driver changed) still applies. WEBKIT_* variables the
  // user set are theirs, and the row says so instead.
  const gpu = !web && s.gpu;
  $("#gpuRow").hidden = !gpu;
  if (gpu) {
    $("#gpuSub").textContent = gpu.env?.length ? t("Set by {vars} in the environment; magpie leaves it as it is", { vars: gpu.env.join(", ") }) : t("Takes effect when magpie next starts");
    $("#gpuSegs").replaceChildren(gpu.env?.length ? "" : segs([["off", t("Off")], ["on", t("On")]], (s.gpuRendering ?? gpu.auto) ? "on" : "off",
      (v) => savePrefs({ ...keep, gpuRendering: (v === "on") === gpu.auto ? null : v === "on" })));
  }
  // Model IDs as names (#8645): the agents' lists name each model by the
  // id it is asked for by, "openai/sol", a name the user gave as they
  // wrote it (provider.SuffixID). It is set over Provider in model names,
  // which keeps its choice for when this is off again, and a pick there
  // turns this off. Gone with that row in gateway mode.
  const ids = suffixMode(s) === "id";
  $("#idNamesRow").hidden = gatewayMode;
  $("#idNamesSegs").replaceChildren(segsOO(ids, (on) =>
    writingPrefs(api("settings/plain-names", { mode: on ? "id" : suffixMode({ ...s, idNames: false, providerFirst: false }) }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); redrawSuffix(); })
      .catch(settingsErr)));
  // Provider before model names (Sinian__ on X): "DeepSeek · DeepSeek V4",
  // so an agent's picker sorting by name keeps each provider's together
  // (provider.SuffixFirst); set over Provider in model names as IDs are,
  // and the two turn each other off
  const first = suffixMode(s) === "first";
  $("#firstNamesRow").hidden = gatewayMode;
  $("#firstNamesSegs").replaceChildren(segsOO(first, (on) =>
    writingPrefs(api("settings/plain-names", { mode: on ? "first" : suffixMode({ ...s, idNames: false, providerFirst: false }) }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); redrawSuffix(); })
      .catch(settingsErr)));
  $("#generalMore").hidden = !gpu && gatewayMode;
  if ((ids || first) && !gatewayMode) $("#generalMore").open = true;
};
