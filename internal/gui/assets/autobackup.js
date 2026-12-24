// Settings › Sync's Back up by itself (jwaitq on Discord: 定期自动备份，
// 支持回退选择版本): the setup backed up into a folder on this computer on a
// schedule, the last few kept, and any of them put back, what is here being
// backed up first so that can be undone. app.js imports this when Settings
// draws Sync, so it weighs nothing on the core.

// the passphrase form ends with syncBar, which is syncfiles.js's
import "./syncfiles.js";

// the server's view, kept over Settings' redraws and read again when it is
// half a minute old; the read under way, which a redraw while it is out
// draws with too; what the last restore came to, said once under the
// versions
let autoBackupView = null;
let autoBackupAt = 0;
let autoBackupLoad = null;
let autoBackupSaid = null;
// the passphrase asked for as the sign-ins are turned on, when none is set
let autoBackupPhrase = false;
// the versions listed under Versions (chen2652 on Discord: a long list,
// folded to its count and newest until clicked), kept over redraws
let autoBackupOpen = false, autoBackupRefocus = false;

// autoBackupFill puts the rows in place of at, the empty element renderSync
// leaves at the end of Sync's list: rows, so the list's lines run between
// them as between Sync's own.
window.autoBackupFill = function (at) {
  let drawn = [at];
  const draw = () => {
    if (!drawn[0].isConnected) return;
    const rows = [...autoBackupRows(autoBackupView), ...dataFolderRows(dataFolderView)];
    drawn[0].before(...rows);
    for (const r of drawn) r.remove();
    drawn = rows;
  };
  if (autoBackupView) draw();
  if (Date.now() - autoBackupAt >= 30000) {
    autoBackupAt = Date.now();
    const load = Promise.all([
      api("autobackup").then((v) => { autoBackupView = v; }, (e) => { autoBackupView = { error: e.message, backups: [] }; }),
      api("datafolder").then((d) => { dataFolderView = d; }, () => {}),
    ]);
    autoBackupLoad = load;
    load.then(() => { if (autoBackupLoad === load) autoBackupLoad = null; });
  }
  return autoBackupLoad?.then(draw);
};

// autoBackupDo posts one action and draws Sync again with what it says
async function autoBackupDo(action, body, b) {
  b?.classList.add("busy");
  try {
    autoBackupView = await api("autobackup/" + action, body || {});
    autoBackupAt = Date.now();
  } catch (e) {
    statusErr(e);
  }
  renderSync();
}

function autoBackupRows(v) {
  const rows = [];
  const row = (name, sub, ...tools) => {
    const r = el("div", "row pref auto-backup");
    const who = el("div", "who");
    const s = el("div", "sub", sub);
    who.append(el("div", "name", name), s);
    const val = el("div", "val");
    val.append(...tools);
    r.append(who, val);
    rows.push(r);
    return r;
  };
  const btn = (label, fn) => { const b = el("button", "text", label); b.type = "button"; b.onclick = (e) => fn(b, e); return b; };
  const on = !!v.on;
  const head = row(t("Back up by itself"), v.error ? t("Couldn't back up: {error}", { error: v.error })
    : on ? (v.signIns ? t("Your providers, settings and profiles, without API keys, and the sign-ins sealed with a passphrase, into a folder on this computer")
      : t("Your providers, settings and profiles, without API keys or sign-ins, into a folder on this computer")) : t("Off: no backups are made by themselves"),
  segs([[0, t("Off")], [1, t("1 hour")], [6, t("6 hours")], [24, t("1 day")], [168, t("1 week")]], on ? v.hours : 0,
    (h) => autoBackupDo("set", h ? { on: true, hours: h } : { on: false })));
  if (v.error) head.querySelector(".sub").classList.add("bad", "wraps");
  if (on) {
    row(t("Versions kept"), t("The oldest is removed when a new one is made; one is made only when something changed"),
      segs([3, 7, 14, 30].map((n) => [n, String(n)]), v.keep, (n) => autoBackupDo("set", { keep: n })));
    // the sign-ins (qianxunji, curtinp118 on Discord): off unless picked,
    // and sealed with a passphrase asked for the first time
    const asking = autoBackupPhrase && !v.signIns;
    const said = [t("Off: after a restore on another computer, sign in again"), t("Subscription accounts and plugin sign-ins, sealed with the passphrase set here")];
    const pick = segs([["off", t("Off")], ["on", t("On")]], v.signIns || asking ? "on" : "off", (x) => {
      if (x === "on" && !v.passphrase) { autoBackupPhrase = true; renderSync(); return; }
      autoBackupPhrase = false;
      autoBackupDo("set", { signIns: x === "on" });
    });
    // pointed at, Off and On each say their own (coldin04 on X)
    row(t("Sign-ins in backups"), said[v.signIns ? 1 : 0], segsSay(pick, said));
    if (asking) rows.push(autoBackupPhraseForm());
    // the Library's skills and MCP servers, each left out on its own
    // (GenevaVelm7852 on X: Ubuntu and Windows 11, each with servers of
    // its own); a restore keeps this computer's of one left out
    const lib = v.skills !== false ? (v.mcp !== false ? "both" : "skills") : v.mcp !== false ? "mcp" : "none";
    const libSaid = [t("The Library's skills and MCP servers go in each backup"), t("MCP servers stay out: a restore keeps this computer's"),
      t("Skills stay out: a restore keeps this computer's"), t("Skills and MCP servers stay out: a restore keeps this computer's")];
    row(t("Skills and MCP servers"), libSaid[["both", "skills", "mcp", "none"].indexOf(lib)],
      segsSay(segs([["both", t("All")], ["skills", t("Skills only")], ["mcp", t("MCP servers only")], ["none", t("None")]], lib,
        (x) => autoBackupDo("set", { skills: x === "both" || x === "skills", mcp: x === "both" || x === "mcp" })), libSaid)).classList.add("wraps", "auto-backup-library");
  }
  if (on || v.backups?.length) {
    // with iCloud Drive on this Mac, Change… offers it in one click
    // (iTialx on X: 配置备份能支持 iCloud 吗), else opens the picker
    const change = (b) => !v.icloud ? autoBackupDo("choose", {}, b)
      : openProtoMenu(b, [{ v: "icloud", name: "iCloud Drive", note: "" }, { v: "pick", name: "Choose a folder…", note: "" }], v.icloudPath ? "icloud" : "",
        (x) => autoBackupDo(x === "icloud" ? "set" : "choose", x === "icloud" ? { icloud: true } : {}, b), "Backup folder", "sess-menu", "right");
    const tools = [btn(t("Change…"), change), btn(t("Show"), () => api("autobackup/reveal", {}).catch(statusErr))];
    if (v.custom) tools.push(btn(t("Default"), (b) => autoBackupDo("set", { dir: "" }, b)));
    // a folder in iCloud Drive is named as Finder names it
    const where = v.icloudPath ? [t("iCloud Drive"), ...(v.icloudPath === "." ? [] : v.icloudPath.split("/"))].join(" › ") : v.dir || "";
    const dir = row(t("Backup folder"), where, ...tools).querySelector(".sub");
    dir.classList.add("wraps", "auto-backup-dir");
    // in magpie's own folder, the default: a reinstalled system takes the
    // backups with it (two_2025. on Discord, magpie on C:)
    if (v.inside) dir.after(el("div", "sub wraps auto-backup-inside", t("In magpie's own folder: a reinstalled system or a lost disk takes these backups too. Pick a folder on another disk, or one a cloud drive syncs")));
  }
  const list = v.backups || [];
  // backups that couldn't be read just now (iCloud's not brought down
  // yet) are there, not none
  const unread = !v.unread ? "" : t(v.icloudPath ? "{n} not downloaded yet" : "{n} couldn't be read", { n: v.unread });
  const vrow = row(t("Versions"), list.length ? [t("{n} backups · newest {when}", { n: list.length, when: syncWhen(list[0].made) }), unread].filter(Boolean).join(" · ") : unread || t("None yet"),
    btn(t("Back up now"), (b) => autoBackupDo("now", {}, b)));
  // how many and the newest is a state, not a hint: it stays in sight
  const sub = vrow.querySelector(".sub");
  sub.classList.add("say");
  if (list.length) {
    // the name and the line under it fold the versions away: a chevron
    // after the name, turned down while they show
    const name = vrow.querySelector(".name"), who = vrow.querySelector(".who");
    const fold = el("button", "auto-backup-fold", name.textContent);
    fold.type = "button";
    fold.setAttribute("aria-expanded", String(autoBackupOpen));
    fold.append(el("span", "chev", svg(CHEV_R, 10, 1.6)));
    name.replaceChildren(fold);
    who.classList.add("auto-backup-folds");
    // the keyboard's focus stays on it over the redraw
    if (autoBackupRefocus) { autoBackupRefocus = false; requestAnimationFrame(() => fold.isConnected && fold.focus(NO_SCROLL)); }
    who.onclick = () => {
      autoBackupOpen = !autoBackupOpen;
      autoBackupRefocus = document.activeElement === fold;
      renderSync();
    };
  }
  if (autoBackupSaid) {
    sub.after(...autoBackupSaid.map((l) => el("div", "sub wraps auto-backup-said", l)));
    autoBackupSaid = null;
  }
  for (const b of autoBackupOpen ? list : []) {
    const when = autoBackupWhen(b.made);
    const what = [t(b.providers === 1 ? "1 provider" : "{n} providers", { n: b.providers })];
    if (b.reason === "restore") what.unshift(t("What was here before a restore"));
    if (b.signIns) what.push(t("sign-ins"));
    row(when, what.join(" · "), btn(t("Restore…"), () => autoBackupAsk(b, when))).classList.add("auto-backup-version");
  }
  return rows;
}

// Data folder (CHENGJIAHEGOXIS on X: magpie's files on an external SSD;
// buhaodeshiyehao on X): where magpie keeps its files and cache, moved into
// a folder on another disk and back (appdir/move.go). magpie restarts to
// move them, so nothing is moved under the running one.
let dataFolderView = null;

function dataFolderRows(d) {
  if (!d?.config) return [];
  const r = el("div", "row pref auto-backup data-folder");
  const who = el("div", "who");
  const sub = el("div", "sub wraps data-folder-dir", d.moved || d.config);
  who.append(el("div", "name", t("Data folder")), sub);
  const val = el("div", "val");
  const btn = (label, fn) => { const b = el("button", "text", label); b.type = "button"; b.onclick = (e) => fn(b, e); return b; };
  val.append(btn(t("Show"), () => api("datafolder/reveal", {}).catch(statusErr)));
  if (d.pending) val.append(btn(t("Cancel"), (b) => dataFolderDo("cancel", b)));
  else if (!d.portable) {
    val.append(btn(t("Move…"), () => dataFolderAsk(d, false)));
    if (d.moved) val.append(btn(t("Move back"), () => dataFolderAsk(d, true)));
  }
  r.append(who, val);
  const said = [];
  if (d.pending) said.push([d.pending === "home" ? t("Moves back to this computer when magpie starts again") : t("Moves to {dir} when magpie starts again", { dir: d.pending })]);
  if (d.pending && d.other) said.push([t("Another magpie serves the gateway (magpie serve): stop it, then open magpie again to move them")]);
  if (d.error) said.push([t("The last move wasn't made: {error}", { error: d.error }), "bad"]);
  sub.after(...said.map(([s, bad]) => el("div", "sub wraps data-folder-said" + (bad ? " bad" : ""), s)));
  return [r];
}

async function dataFolderDo(action, b) {
  b?.classList.add("busy");
  try {
    dataFolderView = (await api("datafolder/" + action, {})).view;
  } catch (e) {
    statusErr(e);
  }
  renderSync();
}

// dataFolderAsk says what a move does before the folder is picked (or,
// back, before it is made): magpie restarts for it.
function dataFolderAsk(d, back) {
  const ed = el("div", "editor restore-ask data-folder-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", back ? t("Move magpie's files back to this computer?") : t("Move magpie's files to another disk?")));
  ed.append(head);
  if (back) ed.append(el("p", "lib-confirm", t("They go back to {dir}, and the folder on the other disk is removed. magpie restarts to move them.", { dir: d.config })));
  else {
    ed.append(el("p", "lib-confirm", t("Its files and cache go into a folder named magpie in the folder you pick, and a link is left where they were, so agents still find them. magpie restarts to move them.")));
    ed.append(el("p", "lib-confirm", t("Keep that disk connected: without it magpie won't open until it is back.")));
  }
  const err = el("p", "editor-error", "");
  ed.append(err);
  const bar = el("div", "bar");
  const go = el("button", "text primary", back ? t("Move back") : t("Choose a folder…"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    try {
      const r = await api(back ? "datafolder/home" : "datafolder/move", {});
      dataFolderView = r.view;
      if (r.restart) { go.textContent = t("Restarting…"); return; }
      closeConfirmAsk();
      renderSync();
    } catch (x) {
      go.disabled = false;
      go.classList.remove("busy");
      err.textContent = x.message;
    }
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
}

// autoBackupWhen names a version by when it was made, as its row does
const autoBackupWhen = (made) => new Date(made).toLocaleString(intlLang(), { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });

// autoBackupAsk asks before a version is put back, in the app's own
// dialog, saying what changes and that what is here is backed up first.
function autoBackupAsk(b, when) {
  const ed = el("div", "editor restore-ask auto-backup-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Restore the backup of {when}?", { when })));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("Your providers, settings, profiles and agents' models become this backup's. Providers added since are kept, and each keeps its API keys here.")));
  if (b.signIns) ed.append(el("p", "lib-confirm", t("Its sign-ins are put in where they were renewed later than the ones here; none here is removed.")));
  ed.append(el("p", "lib-confirm", t("What is here now is backed up first: restore that one to undo this.")));
  const err = el("p", "editor-error", "");
  ed.append(err);
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Restore"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    try {
      const r = await api("autobackup/restore", { name: b.name });
      closeConfirmAsk();
      autoBackupView = r.view;
      autoBackupAt = Date.now();
      const x = r.result || {};
      const lines = [t("Restored the backup of {when}", { when }) + " · " + t("Providers: {added} added, {replaced} replaced; {profiles} profiles; {agents} agent settings changed", { added: x.Added, replaced: x.Replaced, profiles: x.Profiles, agents: x.Agents })];
      if (x.NeedKey?.length) lines.push(t("Needs a key: {names}", { names: x.NeedKey.join(", ") }));
      await import("./syncfiles.js");
      if (x.SignIns) lines.push(...signInsSaid(x.SignIns));
      lines.push(...pluginsSaid(x));
      if (x.SignInsLocked) lines.push(t("This backup's sign-ins are sealed with another passphrase, so they were left out."));
      const before = r.view?.backups?.find((k) => k.name === r.before);
      if (before) lines.push(t("What was here before is the version of {when}: restore it to undo.", { when: autoBackupWhen(before.made) }));
      autoBackupSaid = lines;
      renderSync();
      refreshAfterSync();
    } catch (x) {
      go.disabled = false;
      go.classList.remove("busy");
      err.textContent = x.message;
    }
  };
  const cancel = el("button", "text", t("Cancel"));
  cancel.onclick = cancelAsk;
  bar.append(el("span", "grow"), cancel, go);
  ed.append(bar);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  cancel.focus(NO_SCROLL);
}

// autoBackupPhraseForm asks for the passphrase the backups' sign-ins are
// sealed with, as they are turned on
function autoBackupPhraseForm() {
  const ed = el("div", "editor sync-form auto-backup-phrase");
  const p1 = input("", t("passphrase"), "password");
  const p2 = input("", t("again"), "password");
  ed.append(...field(t("Passphrase"), p1, t("The sign-ins in each backup are sealed with it. Anyone with a backup and the passphrase can use those accounts. Keep it: without it a backup's sign-ins can't be opened.")),
    ...field("", p2));
  const go = el("button", "text primary", t("Turn on"));
  const cancel = el("button", "text", t("Cancel"));
  const say = syncBar(ed, "", el("span", "grow"), cancel, go);
  cancel.onclick = () => { autoBackupPhrase = false; renderSync(); };
  go.onclick = async () => {
    if (!p1.value) return say(t("Pick a passphrase: the file is sealed with it"));
    if (p1.value !== p2.value) return say(t("The two passphrases differ"));
    autoBackupPhrase = false;
    await autoBackupDo("set", { signIns: true, passphrase: p1.value }, go);
  };
  return ed;
}
