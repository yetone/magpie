// An agent's own masking (rgb_cn on X: mask one agent's requests and not
// another's), the three a gateway key has: As in Settings (""), On (masked
// even where Settings masks nothing) or Off (this computer's own requests
// of it sent as written). A provider set to send requests unmasked still
// does (access.RedactFor has the order). Seldom changed, so it sits in the
// agent's Advanced, open while set: with its other seldom changed rows
// (agentcompact.js's ownFieldsFold), or in one of its own for an agent
// with no settings list. app.js imports this before an agent's Details
// first opens, so it weighs nothing on the core.

// kept by the id its lists are kept by (Agent.ListsFor)
const maskId = (a) => kindOf(a).split("#")[0].toLowerCase();
const maskPrefs = () => prefs || state.settings || {};
window.agentMaskSet = (a) => !!(maskPrefs().agentRedact || {})[maskId(a)];

window.agentMaskPref = function (a) {
  const label = "Masking";
  const row = el("div", "row pref agent-mask");
  row.dataset.agent = maskId(a);
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t(label)));
  row.append(who, val);
  const draw = () => {
    const s = maskPrefs(), own = (s.agentRedact || {})[maskId(a)] || "";
    const every = t("As in Settings · {mode}", { mode: t(!s.maskingOff && (s.redact || s.redactPersonal || s.redactWords?.length) ? "On" : "Off") });
    const opts = [{ v: "", name: every, note: "" }, { v: "on", name: t("On"), note: "" }, { v: "off", name: t("Off"), note: "" }];
    const b = el("button", "sess-pick ag-mask");
    b.type = "button";
    b.dataset.mode = own;
    b.setAttribute("aria-label", t(label));
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.append(el("span", "", opts.find((o) => o.v === own)?.name || every), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, opts, own, (v) => {
        if (v === own) return;
        // drawn again where it is: the fold stays as the reader left it
        writingPrefs(api("settings/agent-redact", { agent: a.id, mode: v })).then((ns) => {
          prefs = state.settings = ns;
          if (row.isConnected) draw();
        }).catch(settingsErr);
      }, label, "sess-menu", "right");
    };
    val.replaceChildren(b);
  };
  draw();
  return row;
};

// an agent with no settings list of its own: a Settings line holding only
// its Advanced
window.agentMaskRow = function (a, kv) {
  const [fold, inner] = advFold({ cls: "own-fields", inner: "list prefs ag-prefs", open: agentMaskSet(a) });
  inner.append(agentMaskPref(a));
  kv(t("Settings"), fold);
};
