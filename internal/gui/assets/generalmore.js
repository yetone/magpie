// Settings › General › Advanced, drawn by app.js's renderSettings through
// modDraw, so it weighs nothing on the core.

// the Settings row's name says enough on its own (1ooogle on X): a line
// under Provider in model names only for an agent it changes nothing in
window.sayNoNamesInSettings = function sayNoNamesInSettings() {
  const who = $("#plainNamesSegs").parentElement.querySelector(".who"), said = noNamesSaid();
  who.querySelector(".no-names")?.remove();
  if (said) who.append(el("div", "sub no-names", said));
};

// The fallback font (oceanpku on X): a family drawn after the chosen ones,
// for the glyphs they lack, a Nerd Font's icons in a session's title,
// while CJK keeps its own font (fonts.js). One family for both stacks,
// picked from the same list as Interface font; none by default.
window.drawFallbackFont = function drawFallbackFont(s) {
  const row = $("#fallbackFontRow"), pick = row.querySelector(".pick");
  // a browser tab's is its own (fonts.js), never the app's
  const chosen = (web ? window.desktopFonts.own()?.fallbackFont : fontChoices(s).fallbackFont) || "";
  pick.replaceChildren(el("span", "", chosen || t("None")), svg(CHEV, 11, 1.6));
  pick.title = chosen || t("None");
  pick.setAttribute("aria-label", t("Fallback font") + ": " + (chosen || t("None")));
  pick.onclick = async (e) => {
    e.stopPropagation();
    if (pick.classList.contains("open")) return closeProtoMenu();
    if (web) await window.webFonts?.ask();
    const options = [{ v: "", name: t("None"), note: "", literalName: true },
      ...(fontList || []).map((f) => ({ v: "family:" + f.name, name: f.name, note: "", literalName: true })),
      { v: "refresh", name: t("Refresh fonts"), note: fontListError ? t("Couldn't read installed fonts") : "", literalName: true, always: true }];
    openProtoMenu(pick, options, chosen ? "family:" + chosen : "", (v) => {
      if (v === "refresh") { loadFonts(true); return; }
      chooseFont("fallbackFont", v ? v.slice("family:".length) : "");
    }, "Fallback font", "sess-menu font-menu", "right", false, "Search fonts…");
    if (web) window.webFonts?.typing("fallbackFont");
  };
  return chosen;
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
  // Show window when magpie opens (Alex on Discord, whose updater opens
  // magpie again after each update): Off, a plain open shows the menu
  // bar or tray icon alone, as at login, and the icon or opening magpie
  // again shows the window (settings.OpenInTray). The app's own
  const tray = !web && !!s.openInTray;
  $("#openWindowRow").hidden = web;
  $("#openWindowRow .who").title = t(document.body.classList.contains("mac")
    ? "Off: magpie opens in the menu bar. Click its icon, or open magpie again, for the window"
    : "Off: magpie opens in the tray. Click its icon, or open magpie again, for the window");
  $("#openWindowSegs").replaceChildren(web ? "" : segsOO(!tray, (on) =>
    writingPrefs(api("settings/open-window", { on }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); })
      .catch(settingsErr)));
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
  // Savings on group cards: the line under each routing group's Tokens
  // row, what its last 7 days saved, on its own, the page's panel and the
  // small cards kept (chen, 12-07); the line's right-click Hide this line
  // turns it off and says to come here. Routing savings Off hides the
  // lines too, so the row leaves while it is Off, not saying On over
  // lines no card shows (chen, 12-16); the page's panel's Hide doesn't
  const groupsOff = !!s.noGroupSavings && !featuresOff.has("routing") && !featuresOff.has("groups");
  $("#groupSavingsRow").hidden = !!s.noSavings;
  $("#groupSavingsSegs").replaceChildren(segsOO(!groupsOff, (on) =>
    writingPrefs(api("settings/savings", { groups: on }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); window.routingSavedShown?.(); })
      .catch(settingsErr)));
  // Tokens on group cards: every routing group's Tokens row (chen on
  // Discord, 12-09); the row's right-click Hide this line turns it off
  // and says to come here
  const tokensOff = !!s.noGroupTokens && !featuresOff.has("routing") && !featuresOff.has("groups");
  $("#groupTokensSegs").replaceChildren(segsOO(!tokensOff, (on) =>
    writingPrefs(api("settings/group-tokens", { on }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); window.routingSavedShown?.(); })
      .catch(settingsErr)));
  // Add button under the provider list: Add provider at the foot of
  // Providers' list too, unrolling the sheet there, as it was before it
  // went to the page's head (chen on Discord, 12-16)
  const footAdd = !!s.providersFootAdd;
  $("#pvFootAddSegs").replaceChildren(segsOO(footAdd, (on) =>
    writingPrefs(api("settings/providers-foot-add", { on }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); window.pvFootLay?.(); })
      .catch(settingsErr)));
  // Names open their settings: the group, provider and model names on
  // Routing and Routing groups that open their settings (chen on Discord,
  // 12-15); Off, they are plain words (routing/client.js dress)
  const linksOff = !!s.noNameLinks && !featuresOff.has("routing");
  $("#nameLinksSegs").replaceChildren(segsOO(!linksOff, (on) =>
    writingPrefs(api("settings/name-links", { on }))
      .then((ns) => { prefs = state.settings = ns; renderSettings(); window.routingSavedShown?.(); })
      .catch(settingsErr)));
  // the fallback font's row is in every mode, so the fold is too
  const fallback = drawFallbackFont(s);
  $("#generalMore").hidden = false;
  if (((ids || first) && !gatewayMode) || fallback || groupsOff || tokensOff || footAdd || linksOff || tray) $("#generalMore").open = true;
};
