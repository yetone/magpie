// Settings › Privacy's Models folder (MetalHqa on X: on Windows both local
// models went onto the C: drive): where they are downloaded, under an
// Advanced fold since it is set once. Move… picks a folder in the system's
// picker and the models are moved there in the background, copied and
// checked before the old ones go; Move back is magpie's cache.
// Privacy Filter's GPU sits in the same fold (gunmu0721 on X: it ran on
// his display's small card): Automatic, each GPU pf-serve lists, or the CPU.
// privacymodel.js imports this, so it weighs nothing on the core.
let pmFolderOpen = false;
window.pmFolder = function (row, score, m, act) {
  // last in the card, under Rules too: Advanced closes its card rather than
  // sitting between two of its rows (the owner, 11-21: 这个高级没有左对齐)
  let box = document.getElementById("pmFolderRow");
  // a draw the page has since replaced leaves the new one's fold alone
  if (!row.isConnected) return;
  if (!m?.folder || (!m.supported && !m.installed && !m.folderSet)) return void box?.remove();
  if (!box) (box = el("div", "row-fold")).id = "pmFolderRow";
  if (row.parentNode.lastElementChild !== box) row.parentNode.append(box);
  let d = box.querySelector("details.pm-adv");
  if (!d) {
    [d] = advFold({ cls: "pm-adv", keep: (o) => { pmFolderOpen = o; }, inner: false });
  }
  d.open = pmFolderOpen || !!m.folderSet || !!m.moving || !!m.moveError || !!m.runOn;
  const r = el("div", "row pref pm-folder");
  const who = el("div", "who"), val = el("div", "val");
  const say = m.moving ? t("Moving the models: {done} of {total}", { done: fmtBytes(m.moveDone || 0), total: fmtBytes(m.moveTotal || 0) }) : m.folder;
  who.append(el("div", "name", t("Models folder")), el("div", "sub wraps pm-folder-dir" + (m.moving ? " say" : ""), say));
  if (m.moveError && !m.moving) who.append(el("div", "sub wraps bad pm-folder-said", t("The move stopped: {error}", { error: m.moveError })));
  else if (m.moveLeft && !m.moving) who.append(el("div", "sub wraps pm-folder-said", t("Moved, but the old copy couldn't be deleted: {paths}", { paths: m.moveLeft })));
  const btn = (label, fn) => { const b = el("button", "text", label); b.type = "button"; b.disabled = !!m.moving; b.onclick = fn; return b; };
  val.append(btn(t("Move…"), () => act("folder", "", 0, "")));
  if (m.folderSet) val.append(btn(t("Move back"), () => act("folder", "", 0, "default")));
  r.append(who, val);
  d.replaceChildren(d.firstChild, ...[pmDevice(m, act), r].filter(Boolean));
  if (d.parentNode !== box) box.replaceChildren(d);
};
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
