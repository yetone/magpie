// Settings › Privacy & Security's Models folder (MetalHqa on X: on Windows both local
// models went onto the C: drive): where they are downloaded, under an
// Advanced fold since it is set once. Move… picks a folder on the desktop
// or asks for its path in the browser. The models are copied and
// checked before the old ones go; Move back is magpie's cache.
// Privacy Filter's GPU sits in the same fold (gunmu0721 on X: it ran on
// his display's small card): Automatic, each GPU pf-serve lists, or the CPU.
// privacymodel.js imports this, so it weighs nothing on the core. Both
// rows go under the Privacy page's one Advanced (privacyFold, in the
// redact plugin's settings.js), with PP-OCR's, the images' own and the
// gateway's recorded conversations (rigentei on X, devjia on Discord:
// they were folds one after the other).
window.pmFolder = function (row, score, m, act) {
  // a draw the page has since replaced leaves the new one's fold alone
  if (!row.isConnected) return;
  const hold = pmStrict(m), held = !!prefs.redactModelStrict;
  if (!m?.folder || (!m.supported && !m.installed && !m.folderSet)) return void privacyFold("pm", [hold].filter(Boolean), held);
  const r = el("div", "row pref pm-folder");
  const who = el("div", "who"), val = el("div", "val");
  const say = m.moving ? t("Moving the models: {done} of {total}", { done: fmtBytes(m.moveDone || 0), total: fmtBytes(m.moveTotal || 0) }) : m.folder;
  who.append(el("div", "name", t("Models folder")), el("div", "sub wraps pm-folder-dir" + (m.moving ? " say" : ""), say));
  if (m.moveError && !m.moving) who.append(el("div", "sub wraps bad pm-folder-said", t("The move stopped: {error}", { error: m.moveError })));
  else if (m.moveLeft && !m.moving) who.append(el("div", "sub wraps pm-folder-said", t("Moved, but the old copy couldn't be deleted: {paths}", { paths: m.moveLeft })));
  const btn = (label, fn) => { const b = el("button", "text", label); b.type = "button"; b.disabled = !!m.moving; b.onclick = fn; return b; };
  val.append(btn(t("Move…"), () => web ? pmFolderPath(act) : act("folder", "", 0, "")));
  if (m.folderSet) val.append(btn(t("Move back"), () => act("folder", "", 0, "default")));
  r.append(who, val);
  privacyFold("pm", [pmDevice(m, act), r, hold].filter(Boolean), held || !!m.folderSet || !!m.moving || !!m.moveError || !!m.runOn);
};
// A browser's file picker sees the wrong machine (#12100). Keep the field
// outside the row so a model download's progress can't redraw it mid-word.
function pmFolderPath(act) {
  const ed = el("div", "editor"), head = el("div", "ehead");
  head.append(el("b", "", t("Models folder")));
  const path = input("", t("Enter a folder path"));
  const bar = el("div", "bar"), cancel = el("button", "text", t("Cancel")), move = el("button", "text primary", t("Move"));
  cancel.onclick = cancelAsk;
  // An empty dir means the desktop picker and "default" means Move back.
  move.disabled = true;
  path.oninput = () => {
    const dir = path.value.trim();
    move.disabled = !dir || dir === "default";
  };
  path.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) move.click();
  });
  move.onclick = () => {
    move.disabled = true;
    closeConfirmAsk();
    act("folder", "", 0, path.value.trim());
  };
  bar.append(el("span", "grow"), cancel, move);
  ed.append(head, el("p", "lib-confirm", t("Enter the full folder path on the computer or container running magpie.")), ...field(t("Folder path"), path), bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  path.focus(NO_SCROLL);
}
// pmStrict holds a request back until the local model has read all of it
// (redactModelStrict, #12019), for a model that is on; off, the default,
// what it had no time for is left to the rules.
function pmStrict(m) {
  if (!m?.on && !prefs.redactModelStrict) return null;
  const r = el("div", "row pref");
  r.id = "redactModelStrictRow";
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("Hold back requests the local model hasn't read in full")));
  val.append(segsOO(!!prefs.redactModelStrict, (redactModelStrict) => savePrefs({ ...prefsKeep(prefs), redactModelStrict })));
  r.append(who, val);
  return r;
}
// pmDevice is where Privacy Filter runs (privacy-model's runOn), for it on
// disk with a GPU to pick, or a pick made: "" is pf-serve's own pick, the
// discrete GPU with the most memory.
function pmDevice(m, act) {
  if (m.model !== "privacy-filter" || !m.installed || !(m.listing || m.devices?.length || m.runOn)) return null;
  const r = el("div", "row pref pm-device");
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("Runs the model on")));
  const gpus = m.devices || [];
  const cur = m.runOn || "auto";
  const gpu = gpus.find((g) => g.id === m.runOn);
  if (m.runOn && m.runOn !== "cpu" && !gpu && !m.listing) who.append(el("div", "sub wraps bad pm-device-gone", t("{device} isn't on this computer now", { device: m.runOn })));
  const b = el("button", "sess-pick pm-device-pick");
  b.type = "button";
  menuOpener(b);
  b.title = t("Runs the model on");
  b.append(el("span", "", cur === "auto" ? t("Automatic") : cur === "cpu" ? "CPU" : gpu?.description || m.runOn), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = [{ v: "auto", name: "Automatic", note: "The GPU with the most memory" },
      ...gpus.map((g) => ({ v: g.id, name: g.description, literalName: true, note: g.type === "igpu" ? "Integrated GPU" : pmVRAM(g.memory) })),
      { v: "cpu", name: "CPU", literalName: true, note: "Slower, leaves the GPU free" }];
    openProtoMenu(b, opts, cur, (v) => v !== cur && act("device", "", 0, "", v === "auto" ? "" : v), "Runs the model on", "sess-menu", "right");
  };
  val.append(b);
  r.append(who, val);
  return r;
}
// pmVRAM is a card's memory as its box says it: 2 GiB is "2 GB", where
// fmtBytes would say 2.1.
function pmVRAM(n) {
  if (!n) return "";
  return n >= 2 ** 30 ? Math.round(n / 2 ** 29) / 2 + " GB" : fmtBytes(n);
}
