// Settings › Sync's forms: the server's (WebDAV, S3, GitHub, Azure
// Blob or Google Drive), Export and
// Import, what putting a file's sign-ins in came to (qianxunji,
// curtinp118 on Discord), and the asks before a Restore or an Upload
// (#847, #5720), and the lines under Sync's row about sign-ins
// (syncSignIns). app.js imports this when one of them opens (syncFile) or
// has a line to say, so it weighs nothing on the core.

// syncSignIns puts Sync's lines about sign-ins under its row (sub): the
// subscriptions the synced settings use that aren't signed in here, and
// the ones that stay signed in on another computer
window.syncSignIns = function (v, sub) {
  // subscriptions synced with no account here (悠悠哥 on Discord)
  // with sign-ins synced, it is one no other computer shared
  if (v.signIn?.length) {
    const line = el("div", "sub wraps sync-sign-in", v.signIns
      ? t("Your synced settings use {names}, which isn't signed in on this computer, and no other computer synced its sign-in. To use it here, sign in in Providers › Add a provider; if you don't, nothing needs doing.", { names: subNames(v.signIn) })
      : t("Your synced settings use {names}, which isn't signed in on this computer. Sync carries settings, not sign-ins: to use it here, sign in in Providers › Add a provider; if you don't, nothing needs doing.", { names: subNames(v.signIn) }));
    // with no account here it has no row under Providers to remove it from
    // (CyberCaius on Discord); one that follows would be given it again
    if (!v.followServer) {
      const drop = el("button", "text sync-sign-in-drop", t("Remove these settings…"));
      drop.type = "button";
      drop.onclick = async () => {
        const names = subNames(v.signIn);
        const ok = await confirmAction(t("Remove the settings of {names}?", { names }),
          t("The models picked for {names} and its other settings are removed here, and on your other computers the next time they sync. A computer signed in to it stays signed in and goes back to the default models.", { names }),
          t("Remove settings"));
        if (!ok) return;
        drop.classList.add("busy");
        try { renderSync(await api("davsync/forget-picks", { ids: v.signIn })); } catch (e) {
          drop.classList.remove("busy");
          line.classList.add("bad");
          line.replaceChildren(t(e.message));
        }
      };
      line.append(" ", drop);
    }
    sub.after(line);
  }
  // sign-ins that work on one computer at a time stay where they are (#9861)
  if (v.signInsStay?.length) sub.after(el("div", "sub wraps sync-sign-in-stay", t("{names}: signed in on another computer and not synced, since each works on one computer at a time. To use it here, sign in in Providers › Add a provider.", { names: v.signInsStay.join(", ") })));
  // the ones another computer keeps on the server for itself (migken,
  // plugins#2476): taken here only when asked, and that computer lets go
  // of them at its next sync
  for (const p of [...(v.parked || [])].reverse()) {
    const line = el("div", "sub wraps sync-parked");
    const take = el("button", "text sync-parked-take", t("Take them here…"));
    take.type = "button";
    take.onclick = async () => {
      const ok = await confirmAction(t("Take the sign-ins from {computer}?", { computer: p.name }),
        t("{names} will be signed in here and taken off the server. {computer} lets go of them the next time it syncs; until then both use the same sign-in, and the vendor may sign one of them out. Take them only from a computer that's gone or no longer used.", { names: p.subs.join(", "), computer: p.name }),
        t("Take them here"));
      if (!ok) return;
      take.classList.add("busy");
      try { renderSync(await api("davsync/take-parked", { computer: p.computer })); } catch (e) {
        take.classList.remove("busy");
        line.classList.add("bad");
        line.replaceChildren(t(e.message));
      }
    };
    line.append(t("{names}: kept on the server for {computer}, updated {when}.", { names: p.subs.join(", "), computer: p.name, when: syncWhen(p.at) }), " ", take);
    sub.after(line);
  }
};

// syncBar ends a Sync form with its error line and its buttons, and gives
// back what says the error; autobackup.js's passphrase form uses it too
window.syncBar = function (ed, err, ...tools) {
  const bar = el("div", "bar");
  bar.append(...tools);
  const error = el("div", "editor-error", "");
  error.setAttribute("role", "alert");
  ed.append(error, bar);
  return (msg) => { ed.querySelector(".editor-error").textContent = msg || ""; };
};

// davForm: the kind picked shows one set of fields; drafts survive switching.
// Inactive servers keep their settings for moving sync back.
window.davForm = function (v) {
  const ed = el("div", "editor sync-form");
  const active = v.on ? (v.kind || "webdav") : "";
  let kind = active || "webdav";
  const saved = t("saved · type a new one to replace it");
  const servers = syncServers(v);
  const server = (k) => active === k ? v : servers[k] || {};
  const dav = server("webdav"), bk = server("s3"), gh = server("github"), az = server("azure"), gd = server("drive");
  const url = input(dav.url || "", "https://dav.jianguoyun.com/dav/");
  const user = input(dav.user || "", t("user name"));
  const pass = input("", dav.passwordSet ? saved : t("password, or an app password"), "password");
  // s3://bucket/prefix, as the address is kept
  const [bucketName, prefixName] = (() => { const m = /^s3:\/\/([^/]*)\/?(.*)$/i.exec(bk.url || ""); return m ? [m[1], m[2]] : ["", ""]; })();
  const endpoint = input(bk.endpoint || "", "https://<account>.r2.cloudflarestorage.com");
  const bucket = input(bucketName, t("bucket name"));
  const prefix = input(prefixName, t("optional"));
  const region = input(bk.region || "", t("us-east-1, or auto for R2"));
  const keyID = input(bk.user || "", "AKIA…");
  const secret = input("", bk.passwordSet ? saved : t("secret access key"), "password");
  const [pathL, pathStyle] = tick(t("Path-style: the bucket in the path, not the host name"), !!bk.pathStyle);
  const ghParts = /^github:\/\/([^/]+\/[^/]+)\/?(.*)$/i.exec(gh.url || "");
  const repo = input(ghParts?.[1] || "", "owner/repo");
  const branch = input(gh.branch || "", t("default branch"));
  const ghPrefix = input(ghParts?.[2] || "", t("optional"));
  const token = input("", gh.passwordSet ? saved : t("GitHub token"), "password");
  // Azure Blob's (canlee886 on X): the container's SAS URL as the portal
  // gives it, pasted whole; the server keeps its token as the secret and
  // shows the address back without it. The account key instead goes under
  // Advanced
  const container = input(az.container || "", "https://<account>.blob.core.windows.net/<container>?sv=…&sig=…");
  const accountKey = input("", az.accountKey ? saved : t("storage account key"), "password");
  accountKey.setAttribute("aria-label", t("Account key"));
  const azKeyL = el("div", "sync-azure-key");
  azKeyL.append(el("span", "", t("Account key")), accountKey);
  // Google Drive's (shangyuan0818 on X): signed in with Google in the
  // browser, never a key pasted. The page only holds the sign-in's id; its
  // token stays in magpie. The account saved is the address's
  // (gdrive://<email>[/<folder>]); one signed in now replaces it on save
  const gdParts = /^gdrive:\/\/([^/]+)\/?(.*)$/i.exec(gd.url || "");
  let gdAccount = gdParts?.[1] || "", gdSignIn = "", gdEmail = "", gdTimer = 0;
  const gdWho = el("span", "sync-gdrive-who", "");
  const gdGo = el("button", "text sync-gdrive-signin", "");
  const gdL = el("div", "sync-gdrive");
  gdL.append(gdWho, gdGo);
  const gdFolder = input(gdParts?.[2] || "", t("optional"));
  gdFolder.setAttribute("aria-label", t("Folder in My Drive"));
  const gdFolderL = el("div", "sync-gdrive-folder");
  gdFolderL.append(el("span", "", t("Folder in My Drive")), gdFolder);
  // the User-Agent an S3 or WebDAV server is sent, for one whose key or app
  // password works only from the app it was made for (zxg1350480 on X,
  // #11241). Sent only when there is one, or was before
  const agentRow = (saved, example) => {
    const i = input(saved || "", example), l = el("div", "sync-user-agent");
    i.setAttribute("aria-label", t("User-Agent"));
    l.append(el("span", "", t("User-Agent")), i);
    return [l, i];
  };
  const [bkAgentL, bkAgent] = agentRow(bk.userAgent, "rclone/v1.71.0");
  const [davAgentL, davAgent] = agentRow(dav.userAgent, "Zotero/8.0");
  const agentOf = (i, was) => i.value.trim() || was ? { userAgent: i.value.trim() } : {};
  const gdDraw = (waiting) => {
    const who = gdEmail || gdAccount;
    gdWho.textContent = waiting ? t("Finish signing in in the browser") : who ? t("Signed in as {email}", { email: who }) : t("Not signed in");
    gdGo.textContent = t(who && !waiting ? "Use another account" : "Sign in with Google");
  };
  const gdStop = () => {
    clearTimeout(gdTimer);
    gdTimer = 0;
    if (gdSignIn && !gdEmail) api("davsync/gdrive-signin-cancel", { id: gdSignIn }).catch(() => {});
  };
  // polled until the browser comes back; a form closed meanwhile cancels
  // it, so its port isn't left open
  const gdPoll = async () => {
    gdTimer = 0;
    if (!ed.isConnected) return gdStop();
    const id = gdSignIn;
    let st;
    try { st = await api("davsync/gdrive-signin-status", { id }); } catch (e) { st = { done: true, error: e.message }; }
    if (id !== gdSignIn) return;
    if (!st.done) { gdTimer = setTimeout(gdPoll, 1000); return; }
    if (st.error) { gdSignIn = ""; gdDraw(); return say(t(st.error)); }
    gdEmail = st.email;
    say("");
    gdDraw();
  };
  gdGo.onclick = async () => {
    gdStop();
    gdEmail = "";
    gdSignIn = "";
    gdGo.classList.add("busy");
    try {
      const st = await api("davsync/gdrive-signin", {});
      gdSignIn = st.id;
      gdDraw(true);
      api("open", { url: st.url }).catch(() => {});
      gdTimer = setTimeout(gdPoll, 1000);
    } catch (e) { gdDraw(); say(t(e.message)); }
    gdGo.classList.remove("busy");
  };
  gdDraw();
  const phrase = input("", v.passphraseSet ? saved : t("the same on every computer"), "password");
  // what syncs (#6428, jinpwng on X): a part not ticked stays as it is on
  // each computer, and the server keeps the others' copy of it
  const [provL, prov] = tick(t("Providers"), v.providers !== false);
  const [keysL, keys] = tick(t("With their API keys"), v.keys !== false);
  keysL.classList.add("sync-sub-tick");
  const [setL, sets] = tick(t("Settings"), v.settings !== false);
  const [agentsL, agents] = tick(t("Agents' models"), v.agents !== false);
  const [libL, lib] = tick(t("Library: instructions, MCP servers, skills, hooks, subagents and Claude plugins"), v.library !== false);
  const [memL, mem] = tick(t("Memory: what the agents know, merged memory by memory"), v.memory !== false);
  // the library's skills and MCP servers, each left out on its own
  // (GenevaVelm7852 on X: Ubuntu and Windows 11, each with servers of its
  // own): one left out stays as it is here and the server's goes on for
  // the others. This computer's choice, never in the setup text
  const [skL, sk] = tick(t("Skills"), v.skills !== false);
  const [mcpL, mcp] = tick(t("MCP servers"), v.mcp !== false);
  const libShow = () => { skL.hidden = mcpL.hidden = !lib.checked; };
  libShow();
  lib.onchange = libShow;
  // rarely changed: under Advanced, open when one is set away from its default
  // only the providers' list and keys sync, each provider's settings stay
  // on this computer (StudyingPython on X). This computer's choice, never
  // in the setup text
  const [ownL, own] = tick(t("Sync only the providers' list and API keys"), !!v.providerSettingsHere);
  const keysShow = () => { keysL.hidden = ownL.hidden = !prov.checked; };
  keysShow();
  prov.onchange = keysShow;
  const [profL, prof] = tick(t("Profiles"), v.profiles !== false);
  // usage: off unless picked, each computer its own (#542)
  const [useL, use] = tick(t("Usage: this computer's calls, for the Usage page on the others"), !!v.usage);
  // its sessions' titles with it: off unless picked, and what a title can
  // hold is said while it is on (cheez_ai on X)
  const [tiL, ti] = tick(t("With session titles"), !!v.sessionTitles);
  tiL.classList.add("sync-sub-tick");
  const tiSay = el("div", "hint sync-sub-tick sync-titles-say", "");
  const tiShow = () => {
    tiL.hidden = !use.checked;
    tiSay.hidden = !use.checked || !ti.checked;
    tiSay.textContent = t("A title can quote what you wrote; keys and personal data found in it are masked first. Once this is off, the titles already shared are deleted at the next sync.") + (kind === "github" ? " " + t("The repository's history on GitHub keeps them.") : "");
  };
  use.onchange = ti.onchange = tiShow;
  // sign-ins: off unless picked, sealed with the passphrase like the rest
  // (qianxunji, curtinp118 on Discord); what it lets in is said beside it
  const [siL, si] = tick(t("Sign-ins: subscription accounts and plugin sign-ins"), !!v.signIns);
  const siSay = el("div", "hint sync-signins-say", t("Another computer that syncs is signed in without signing in again. Anyone with the passphrase and the server's file can use these accounts. An account used on two computers can be signed out on one when the other renews it."));
  // subscriptions whose sign-ins stay on this computer (Ethereal499 on X:
  // Claude, wary of where it is used): theirs here never go up, the
  // server's never come in, and none here is taken away
  let except = [...(v.signInsExcept || [])];
  const exL = el("div", "sync-sub-tick sync-except");
  const exPick = el("div", "sync-except-pick");
  // one left out that isn't here now stays, to be taken out of the field
  const exDraw = () => provCombo("provField", exPick, {
    items: (providers?.providers || []).filter((p) => p.account).map((p) => ({ id: p.id, name: p.name || p.id, icon: p.icon })),
    value: except, label: "Not synced", placeholder: "None", empty: "No subscriptions yet", pick: (ids) => { except = ids; exDraw(); },
  });
  exDraw();
  if (!providers) loadProviders().catch(() => {}).then(() => exPick.isConnected && exDraw());
  exL.append(el("span", "", t("Not synced")), exPick);
  // the ones that work on one computer at a time, kept on the server for
  // this computer alone (migken, plugins#2476): this computer's choice,
  // never in the setup text
  const [pkL, pk] = tick(t("Keep the ones that work on one computer at a time on the server, for this computer"), !!v.signInsPark);
  pkL.classList.add("sync-sub-tick", "sync-park");
  const siShow = () => { siSay.hidden = exL.hidden = pkL.hidden = !si.checked; };
  siShow();
  si.onchange = siShow;
  // the agents' own settings files, key by key (library.CollectAgentFiles):
  // off unless picked, and what never goes is said beside it
  const [afL, af] = tick(t("Agents' own settings: Claude Code, Codex, Pi and omp"), !!v.agentFiles);
  const afSay = el("div", "hint sync-agentfiles-say", t("Without keys, sign-ins, models or magpie's own entries. Nothing here is taken out, and a file is copied aside before it changes."));
  const afShow = () => { afSay.hidden = !af.checked; };
  afShow();
  af.onchange = afShow;
  // the Artifacts pages, with what stays behind said beside them (cheez_ai,
  // Sn0wl3r0ker on X)
  const [pgL, pg] = tick(t("Artifacts"), !!v.artifacts);
  const pgSay = el("div", "hint sync-artifacts-say", t("Every page and all its versions. A page deleted here goes from the other computers too. Data, comments, permissions and shared links stay on each computer."));
  const pgShow = () => { pgSay.hidden = !pg.checked; };
  pgShow();
  pg.onchange = pgShow;
  // GitHub's: who the commits are by (IceCodeNew, #4579). GitHub Actions'
  // bot unless another is named, so no sync counts in the token owner's
  // contributions; a GitHub App's bot can go here. Sent only when it isn't
  // the default, or wasn't before
  const def = v.commitDefault || {};
  const gitName = input(gh.gitName || def.name || "", t("Name"));
  const gitEmail = input(gh.gitEmail || def.email || "", t("Email"), "email");
  gitName.setAttribute("aria-label", t("Name"));
  gitEmail.setAttribute("aria-label", t("Email"));
  const asDefault = el("button", "text sync-commit-default", t("Use default"));
  const commitL = el("div", "sync-commit-as");
  commitL.append(el("span", "", t("Commit as")), gitName, gitEmail, asDefault);
  const commitSay = el("div", "hint sync-commit-say", t("A GitHub App's bot: <slug>[bot] and <app id>+<slug>[bot]@users.noreply.github.com"));
  const commitDefault = () => { const n = gitName.value.trim(), m = gitEmail.value.trim(); return !n && !m || n === def.name && m === def.email; };
  const defShow = () => { asDefault.hidden = commitDefault(); };
  for (const i of [gitName, gitEmail]) i.addEventListener("input", defShow);
  defShow();
  asDefault.onclick = () => { gitName.value = def.name || ""; gitEmail.value = def.email || ""; defShow(); };
  const what = el("div", "stack");
  what.append(provL, keysL, setL, agentsL, libL, memL);
  const [adv, advIn] = advFold({ cls: "advanced sync-advanced", editor: true, inner: "stack", open: v.profiles === false || v.skills === false || v.mcp === false || !!v.usage || !!v.signIns || !!v.agentFiles || !!v.artifacts || !!v.providerSettingsHere || !!gh.gitName || !!az.accountKey || !!gdParts?.[2] || !!bk.userAgent || !!dav.userAgent });
  advIn.append(commitL, commitSay, azKeyL, gdFolderL, bkAgentL, davAgentL, ownL, profL, skL, mcpL, useL, tiL, tiSay, siL, exL, pkL, siSay, pgL, pgSay, afL, afSay, el("div", "hint", t("Usage goes as a file a day: times, tokens, models, costs, the Git repository and your session labels, never what was said. Turn it on on each computer that shares its own.")));
  const davFields = [...field(t("Address"), url, t("A folder named magpie is made in it.")),
    ...field(t("User"), user),
    ...field(t("Password"), pass)];
  const s3Fields = [...field(t("Endpoint"), endpoint, t("Empty for AWS S3; for R2, B2, MinIO and the like, their S3 API address.")),
    ...field(t("Bucket"), bucket),
    ...field(t("Prefix"), prefix, t("The backup goes in a folder named magpie under it.")),
    ...field(t("Region"), region),
    ...field(t("Access key"), keyID),
    ...field(t("Secret"), secret),
    ...field("", pathL, t("MinIO and most NAS servers need it."))];
  const ghFields = [...field(t("Repository"), repo, t("An existing private GitHub repository, in owner/repo form.")),
    ...field(t("Branch"), branch, t("Empty uses the repository's default branch. Empty repositories are initialized by the first sync; other branches must already exist.")),
    ...field(t("Folder"), ghPrefix, t("The encrypted backup goes in <folder>/magpie/magpie.magpie-backup. Each update creates a commit.")),
    ...field(t("GitHub token"), token, t("A fine-grained token for this repository with Contents: read and write. Kept on this computer, separately from the library's GitHub token."))];
  const azFields = field(t("Container"), container, az.passwordSet && !az.accountKey
    ? t("Its SAS token is saved: paste a new SAS URL to replace it.")
    : t("The container's SAS URL, with Read, Add, Create, Write, Delete and List. A folder named magpie is made in it."));
  const gdFields = field(t("Google account"), gdL, t("magpie sees only the files it makes in your Google Drive: a folder named magpie in My Drive."));
  // which one is synced to, and that the other's settings stay. Google
  // Drive only in a build with magpie's Google client, or one synced to
  const to = field(t("Sync to"), segs(Object.entries(syncNames).filter(([id]) => id !== "drive" || v.drive || active === id || servers[id]).map(([id, n]) => [id, id === active ? t("{kind} · on", { kind: n }) : n]), kind, (k) => { kind = k; show(); }), " ");
  const where = to[1].querySelector(".hint");
  const save = el("button", "text primary", "");
  const other = Object.keys(servers).map((k) => syncNames[k]).filter(Boolean).join(" / ");
  const show = () => {
    for (const x of davFields) x.hidden = kind !== "webdav";
    for (const x of s3Fields) x.hidden = kind !== "s3";
    for (const x of ghFields) x.hidden = kind !== "github";
    for (const x of azFields) x.hidden = kind !== "azure";
    for (const x of gdFields) x.hidden = kind !== "drive";
    azKeyL.hidden = kind !== "azure";
    gdFolderL.hidden = kind !== "drive";
    bkAgentL.hidden = kind !== "s3";
    davAgentL.hidden = kind !== "webdav";
    commitL.hidden = commitSay.hidden = kind !== "github";
    tiShow();
    where.textContent = !active ? ""
      : kind === active ? (other ? t("Syncing here now. The {other} settings are kept, not synced to: pick {other} to see them.", { other }) : t("Syncing here now."))
      : t("{active} is synced to now. Saving moves sync here; the {active} settings are kept for moving back.", { active: syncNames[active] });
    where.hidden = !active;
    save.textContent = !active ? t("Turn on") : kind === active ? t("Save") : t("Move sync to {kind}", { kind: syncNames[kind] });
  };
  ed.append(...to,
    ...davFields, ...s3Fields, ...ghFields, ...azFields, ...gdFields,
    ...field(t("Passphrase"), phrase, t("The file is sealed with it on this computer; the server only ever sees it sealed. Keep it: without it the file can't be opened.")),
    ...field(t("What syncs"), what, t("What isn't ticked stays as it is on each computer.")),
    ...field("", adv));
  show();
  const off = v.on ? el("button", "text danger", t("Turn off")) : el("span");
  const cancel = el("button", "text", t("Cancel"));
  // this setup as text, for another computer (WJaunita45604 on X): sealed
  // with the passphrase, which the text never holds
  const copySetup = v.on ? el("button", "text sync-copy", t("Copy setup")) : el("span");
  // what saving would sync, before it does (#6428)
  const peek = el("button", "text sync-peek", t("Preview"));
  const said = syncBar(ed, "", off, copySetup, el("span", "grow"), cancel, peek, save);
  const say = (msg, note) => { said(msg); ed.querySelector(".editor-error").classList.toggle("note", !!note); };
  copySetup.onclick = async () => {
    try {
      const r = await api("davsync/setup-text", {});
      await copy(r.text, t("Sync setup"), copySetup, t("Sync setup copied: the server and its password, sealed with your passphrase. On the other computer, paste it into this form and type the same passphrase."));
    } catch (e) { say(t(e.message)); }
  };
  // a setup copied on another computer, pasted in any field here, fills
  // the form once the passphrase it was sealed with is typed
  let pasted = "";
  const fill = (s) => {
    kind = /^s3:\/\//i.test(s.url) ? "s3" : /^github:\/\//i.test(s.url) ? "github" : /^azure:\/\//i.test(s.url) ? "azure" : /^gdrive:\/\//i.test(s.url) ? "drive" : "webdav";
    if (kind === "s3") {
      const m = /^s3:\/\/([^/]*)\/?(.*)$/i.exec(s.url);
      bucket.value = m[1]; prefix.value = m[2];
      endpoint.value = s.endpoint || ""; region.value = s.region || ""; keyID.value = s.user || ""; secret.value = s.password || ""; pathStyle.checked = !!s.pathStyle;
      bkAgent.value = s.userAgent || "";
      if (bkAgent.value) adv.open = true;
    } else if (kind === "github") {
      const m = /^github:\/\/([^/]+\/[^/]+)\/?(.*)$/i.exec(s.url);
      repo.value = m?.[1] || ""; ghPrefix.value = m?.[2] || ""; branch.value = s.branch || ""; token.value = s.password || "";
      gitName.value = s.gitName || def.name || ""; gitEmail.value = s.gitEmail || def.email || ""; defShow();
      if (s.gitName) adv.open = true;
    } else if (kind === "azure") {
      // azure://<account>/<container>[/<prefix>] back to the portal's
      // address, the SAS token after it; an account key in its own field
      const m = /^azure:\/\/([^/]+)\/?(.*)$/i.exec(s.url) || [];
      const e = (s.endpoint || "").replace(/\/+$/, "");
      const sas = /(^|&)sig=/.test(s.password || "");
      container.value = (e ? (e.includes("://") ? e : "https://" + e) : "https://" + m[1] + ".blob.core.windows.net") + "/" + (m[2] || "") + (sas ? "?" + s.password : "");
      accountKey.value = sas ? "" : s.password || "";
      if (accountKey.value) adv.open = true;
    } else if (kind === "drive") {
      // the setup carries no sign-in: this computer signs in itself, as
      // the account the setup names
      const m = /^gdrive:\/\/([^/]+)\/?(.*)$/i.exec(s.url) || [];
      gdStop();
      gdSignIn = gdEmail = "";
      gdAccount = m[1] || "";
      gdFolder.value = m[2] || "";
      if (gdFolder.value) adv.open = true;
      gdDraw();
    } else {
      url.value = s.url; user.value = s.user || ""; pass.value = s.password || ""; davAgent.value = s.userAgent || "";
      if (davAgent.value) adv.open = true;
    }
    keys.checked = !!s.keys; agents.checked = !!s.agents; lib.checked = !!s.library; mem.checked = !!s.memory; use.checked = !!s.usage; tiShow(); si.checked = !!s.signIns; af.checked = !!s.agentFiles; pg.checked = !!s.artifacts;
    // left out only when the setup says so: one from before the choice syncs them
    prov.checked = s.providers !== false; sets.checked = s.settings !== false; prof.checked = s.profiles !== false;
    keysShow();
    libShow();
    if (!prof.checked || use.checked || si.checked || af.checked || pg.checked) adv.open = true;
    siShow();
    afShow();
    pgShow();
    // the kind picked as a click on it would, its thumb moved too
    to[1].querySelector(`.segs [data-seg="${kind}"]`)?.click();
    show();
  };
  const openPasted = async () => {
    if (!pasted) return true;
    if (!phrase.value) {
      say(t("Type the passphrase sync uses on the other computer: the pasted setup is sealed with it"), true);
      phrase.focus();
      return false;
    }
    try {
      fill(await api("davsync/setup-open", { text: pasted, passphrase: phrase.value }));
      pasted = "";
      say(t("Filled in from the pasted setup."), true);
      return true;
    } catch (e) { say(t(e.message)); return false; }
  };
  ed.addEventListener("paste", (e) => {
    const text = e.clipboardData?.getData("text") || "";
    if (!text.includes("magpie-sync:")) return;
    e.preventDefault();
    pasted = text;
    openPasted();
  });
  phrase.addEventListener("keydown", (e) => { if (e.key === "Enter" && pasted) openPasted(); });
  phrase.addEventListener("change", () => { if (pasted) openPasted(); });
  cancel.onclick = () => { gdStop(); syncOpen = ""; renderSync(); };
  off.onclick = async () => { syncOpen = ""; renderSync(await api("davsync/off", {}).catch(() => null) || undefined); };
  // form: the setup as typed, or a reason it can't be saved yet
  const form = () => {
    const b = bucket.value.trim(), p = prefix.value.trim().replace(/^\/+|\/+$/g, "");
    if (kind === "s3" && !b) return t("Name the bucket");
    const azURL = container.value.trim();
    if (kind === "azure" && !/^https?:\/\/[^/?#]+\/[^/?#]/i.test(azURL)) return t("Paste the container's SAS URL");
    if (kind === "azure" && !az.passwordSet && !/[?&]sig=/.test(azURL) && !accountKey.value.trim()) return t("Paste the SAS URL with its token, or give the account key under Advanced");
    const repository = repo.value.trim().replace(/^https:\/\/github\.com\//i, "").replace(/\/+$/, "").replace(/\.git$/i, "");
    const ghFolder = ghPrefix.value.trim().replace(/^\/+|\/+$/g, "");
    if (kind === "github" && !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository)) return t("Name the GitHub repository as owner/repo");
    if (kind === "github" && !gh.passwordSet && !token.value.trim()) return t("Enter a GitHub token with Contents read and write permission");
    const asName = gitName.value.trim(), asEmail = gitEmail.value.trim(), custom = !commitDefault();
    if (kind === "github" && custom && (!asName || !asEmail)) return t("Give the name and the email commits are made as, or Use default");
    if (kind === "github" && custom && !/^[^\s<>@]+@[^\s<>@.]+(\.[^\s<>@.]+)+$/.test(asEmail)) return t("The email commits are made as must be an address");
    if (kind === "github" && custom && /[<>]/.test(asName)) return t("The name commits are made as can't have < or > in it");
    const gdDir = gdFolder.value.trim().replace(/^\/+|\/+$/g, "");
    if (kind === "drive" && !gdEmail && !gdAccount) return t("Sign in with Google first");
    // a pasted setup's account, not signed in on this computer yet
    if (kind === "drive" && !gdEmail && !(gd.passwordSet && gdAccount === gdParts?.[1])) return t("Sign in with Google as {email}", { email: gdAccount });
    if (!v.passphraseSet && !phrase.value) return t("Pick a passphrase: the file is sealed with it");
    const where = kind === "github"
      ? { url: "github://" + repository + (ghFolder ? "/" + ghFolder : ""), branch: branch.value.trim(), password: token.value.trim(),
        ...(custom || gh.gitName ? { gitName: custom ? asName : "", gitEmail: custom ? asEmail : "" } : {}) }
      : kind === "azure"
      ? { container: azURL, password: accountKey.value.trim() }
      : kind === "drive"
      ? { url: "gdrive://" + (gdEmail || gdAccount) + (gdDir ? "/" + gdDir : ""), ...(gdEmail ? { googleSignIn: gdSignIn } : {}) }
      : kind === "s3"
      ? { url: "s3://" + b + (p ? "/" + p : ""), user: keyID.value.trim(), password: secret.value, endpoint: endpoint.value.trim(), region: region.value.trim(), pathStyle: pathStyle.checked, ...agentOf(bkAgent, bk.userAgent) }
      : { url: url.value.trim(), user: user.value.trim(), password: pass.value, ...agentOf(davAgent, dav.userAgent) };
    // a part left out is said; one synced only when it was left out before,
    // so a setup from before the choice is saved as it was
    const outs = {};
    for (const [k, c] of [["providers", prov], ["settings", sets], ["profiles", prof]]) if (!c.checked || v[k] === false) outs[k] = c.checked;
    return { ...where, passphrase: phrase.value, keys: keys.checked, agents: agents.checked, library: lib.checked, memory: mem.checked, ...outs, ...(!sk.checked || v.skills === false ? { skills: sk.checked } : {}), ...(!mcp.checked || v.mcp === false ? { mcp: mcp.checked } : {}), ...(use.checked || v.usage ? { usage: use.checked } : {}), ...(use.checked && ti.checked || v.sessionTitles ? { sessionTitles: use.checked && ti.checked } : {}), ...(si.checked || v.signIns ? { signIns: si.checked } : {}), ...(af.checked || v.agentFiles ? { agentFiles: af.checked } : {}), ...(pg.checked || v.artifacts ? { artifacts: pg.checked } : {}), ...(own.checked || v.providerSettingsHere ? { providerSettingsHere: own.checked } : {}), ...(except.length || v.signInsExcept?.length ? { signInsExcept: except } : {}), ...(pk.checked && si.checked || v.signInsPark ? { signInsPark: pk.checked && si.checked } : {}) };
  };
  peek.onclick = async () => {
    if (!(await openPasted())) return;
    const f = form();
    if (typeof f === "string") return say(f);
    peek.classList.add("busy");
    try { askSyncPreview(await api("davsync/preview", { form: f }), () => save.click()); } catch (e) { say(t(e.message)); }
    peek.classList.remove("busy");
  };
  save.onclick = async () => {
    if (!(await openPasted())) return;
    const f = form();
    if (typeof f === "string") return say(f);
    save.classList.add("busy");
    try {
      const r = await api("davsync/save", f);
      // saved: the sign-in is taken, its account the one saved
      if (f.googleSignIn) { gdAccount = gdEmail; gdSignIn = gdEmail = ""; }
      if (!r.error) syncOpen = "";
      renderSync(r);
      if (r.error) return;
      refreshAfterSync();
    } catch (e) {
      save.classList.remove("busy");
      say(t(e.message));
    }
  };
  return ed;
};

// libraryParts: Export's and Import's Advanced, the library's skills and
// MCP servers each left out on its own (GenevaVelm7852 on X: Ubuntu and
// Windows 11, each with servers of its own); one left out of an import
// stays as it is here. Shown while the library is ticked.
// more is a tick of Export's shown while its own box is (more.on), in the
// same fold.
function libraryParts(lib, more) {
  const [skL, sk] = tick(t("Skills"), true);
  const [mcpL, mcp] = tick(t("MCP servers"), true);
  const [adv, inner] = advFold({ cls: "advanced sync-library-parts", editor: true, inner: "stack" });
  inner.append(skL, mcpL);
  if (more) inner.append(more.label);
  const show = () => {
    skL.hidden = mcpL.hidden = !lib.checked;
    if (more) more.label.hidden = !more.on.checked;
    adv.hidden = !lib.checked && !more?.on.checked;
  };
  show();
  lib.onchange = show;
  more?.on.addEventListener("change", show);
  return [adv, sk, mcp];
}

// how much of this computer's usage the server keeps, for a computer set up
// later (#8034, #11423): fewer days take this computer's older files off the
// server, so that is asked first
const usageDaysRow = (v, row) => {
  const days = v.usageDays || 90, all = (n) => n < 0;
  const say = (n) => all(n) ? t("All of this computer's usage") : t("The last {n} days of this computer's usage", { n });
  const choices = [[90, t("90 days")], [365, t("1 year")], [-1, t("All")]];
  row(t("Usage kept on the server"), say(days),
    segsSay(segs(choices, days, async (n) => {
      if (!all(n) && (all(days) || n < days) && !await confirmAction(t("Remove older usage from the server?"),
        t("Usage of this computer from more than {n} days ago leaves the server at the next sync. It stays on this computer, and on the ones that have it already.", { n }), t("Remove"))) return renderSync(v);
      renderSync(await api("davsync/usage-days", { days: n }).catch((x) => ({ ...v, error: x.message })));
    }), choices.map(([n]) => say(n))), "sync-usage-days-row");
};

// how big a version of an Artifacts page may be and still go to the server
const pageSizeRow = (v, row) => {
  const size = (n) => n < 1024 ? n + " MB" : n / 1024 + " GB", say = (n) => t("Up to {size} of new files", { size: size(n) });
  const choices = [32, 128, 512, 1024].map((n) => [n, size(n)]);
  row(t("Largest page to sync"), say(v.artifactMB || 32),
    segsSay(segs(choices, v.artifactMB || 32, async (n) => {
      renderSync(await api("davsync/page-size", { mb: n }).catch((x) => ({ ...v, error: x.message })));
    }), choices.map(([n]) => say(n))), "sync-page-size-row");
};

// foldTo is taken at the click that puts a form in (e): it folds the form
// to what came of it, a line each, brought into sight unless the reader
// has scrolled since. The form is long: the first lines could be left
// under the tabs held at the top.
function foldTo(ed, e) {
  const go = scrollOnPurpose(e, 3000), v = ed.closest(".view"), at = v?.scrollTop;
  return (lines) => {
    const stays = go && v && v.scrollTop === at;
    ed.replaceChildren(...lines.map((l) => el("div", "done", l)));
    if (stays) { ed.scrollIntoView({ block: "nearest" }); arrived(v); }
  };
}

window.exportForm = function () {
  const ed = el("div", "editor sync-form");
  const p1 = input("", t("passphrase"), "password");
  const p2 = input("", t("again"), "password");
  const [keysL, keys] = tick(t("With the providers' API keys"), true);
  const [libL, lib] = tick(t("With the library: instructions, MCP servers, skills, hooks, subagents and Claude plugins"), true);
  const [memL, mem] = tick(t("With memory: what the agents know"), true);
  const [useL, use] = tick(t("With the usage history"), true);
  // sign-ins: off unless picked (qianxunji, curtinp118 on Discord)
  const [siL, si] = tick(t("With the sign-ins: subscription accounts and plugin sign-ins"), false);
  // the agents' own settings: off unless picked, never a key or magpie's own
  const [afL, af] = tick(t("With the agents' own settings: Claude Code, Codex, Pi and omp"), false);
  const what = el("div", "stack");
  what.append(keysL, libL, memL, useL, siL, afL);
  // moving the sign-ins a copy can't carry: this computer lets them go
  // once the file is written (EKvan on Discord)
  const [mvL, mv] = tick(t("Move the sign-ins that work on one computer at a time into the file: this computer stops using them"), false);
  mvL.classList.add("sync-move-signins");
  const [libAdv, sk, mcp] = libraryParts(lib, { label: mvL, on: si });
  const passF = field(t("Passphrase"), p1, t("Needed to open the file. Subscriptions aren't in it: sign in to them on the other computer."));
  const passSay = passF[1].querySelector(".hint");
  si.onchange = () => {
    passSay.textContent = si.checked ? t("Needed to open the file. The sign-ins are in it: anyone with the file and the passphrase can use those accounts, so pick a strong one.")
      : t("Needed to open the file. Subscriptions aren't in it: sign in to them on the other computer.");
  };
  ed.append(...passF, ...field("", p2), ...field("", what), libAdv);
  const go = el("button", "text primary", t("Export"));
  const cancel = el("button", "text", t("Cancel"));
  const say = syncBar(ed, "", el("span", "grow"), cancel, go);
  cancel.onclick = () => { syncOpen = ""; renderSync(); };
  go.onclick = async (e) => {
    if (!p1.value) return say(t("Pick a passphrase: the file is sealed with it"));
    if (p1.value !== p2.value) return say(t("The two passphrases differ"));
    const fold = foldTo(ed, e);
    go.classList.add("busy");
    try {
      const r = await api("backup/export", { pass: p1.value, keys: keys.checked, library: lib.checked, skills: sk.checked, mcp: mcp.checked, memory: mem.checked, usage: use.checked, signIns: si.checked, moveSignIns: si.checked && mv.checked, agentFiles: af.checked });
      const lines = [t("Saved to {path}", { path: r.path })];
      if (r.signInsMoved?.length) lines.push(t("Moved into the file: the sign-ins of {names}. This computer no longer uses them. Import the file on one computer only.", { names: r.signInsMoved.join(t(", ")) }));
      // a sign-in its vendor lets one computer use stays here (#5583)
      if (r.signInsStay?.length) lines.push(t("Not in the file: the sign-ins of {names}. Each works on one computer at a time, so they stay signed in here. To take them along, export with Advanced › Move the sign-ins ticked.", { names: r.signInsStay.join(t(", ")) }));
      if (r.pluginsLeft?.length) lines.push(t("Plugins added from a folder or file aren't in the backup: {names}. To use them on another computer, copy them there and add them in Plugins.", { names: r.pluginsLeft.join(t(", ")) }));
      // taken from the vendor's app here: renewed only from it, so never
      // moved (EKvan on Discord)
      if (r.signInsLocal?.length) lines.push(t("{names}: the sign-ins taken from the vendor's app on this computer renew only from that app, so they stay here. On the other computer, sign in to them in Providers › Add a provider, with the browser or with the app there.", { names: r.signInsLocal.join(t(", ")) }));
      fold(lines);
    } catch (e) {
      go.classList.remove("busy");
      say(e.message);
    }
  };
  return ed;
};

// signInsSaid: what putting a backup's sign-ins in did, as lines
window.signInsSaid = function (r) {
  const lines = [t("Sign-ins: {added} added, {updated} updated, {kept} kept as they are here", { added: r.added || 0, updated: r.updated || 0, kept: r.kept || 0 })];
  if (r.kept) lines.push(t("One kept as it is here was renewed later here, or is the account the agent itself is signed in with."));
  if (r.codex) lines.push(t("Codex is signed in with the backup's account."));
  // left on the computer the file came from: their vendor lets one
  // computer use a sign-in (#5583), so they are signed in to here
  if (r.stay?.length) lines.push(t("Not in the file: the sign-ins of {names}. Each works on one computer at a time, so they are still signed in on the computer the file was made on. To use them here, export there with Advanced › Move the sign-ins ticked, or sign in to them in Providers › Add a provider.", { names: r.stay.join(t(", ")) }));
  if (r.local?.length) lines.push(t("{names}: the sign-ins taken from the vendor's app on the computer the file was made on renew only from that app, so they don't last here. Sign in to them here in Providers › Add a provider, with the browser or with the app on this computer.", { names: r.local.join(t(", ")) }));
  return lines;
};

// pluginsSaid: what putting a backup's plugins in did, as lines
window.pluginsSaid = function (r) {
  const lines = [], names = (list) => ({ names: list.join(t(", ")) });
  if (r.Plugins?.length) lines.push(t("Plugins added: {names}", names(r.Plugins)));
  for (const [spec, error] of Object.entries(r.PluginErrors || {})) lines.push(t("Couldn't add the plugin {spec}: {error}", { spec, error }));
  if (r.PluginsSkipped?.length) lines.push(t("Plugins not installed: {names}", names(r.PluginsSkipped)));
  if (r.PluginsLeft?.length) lines.push(t("Plugins added from a folder or file aren't in the backup: {names}. To use them here, copy them from the other computer and add them in Plugins.", names(r.PluginsLeft)));
  return lines;
};

window.importForm = function () {
  const ed = el("div", "editor sync-form");
  let chosen = null;
  const file = el("input");
  file.type = "file";
  file.accept = ".magpie-backup";
  file.hidden = true;
  const name = el("span", "fname", t("No file chosen"));
  const pick = el("button", "text", t("Choose…"));
  pick.onclick = () => file.click();
  const choose = (f) => {
    chosen = f;
    name.textContent = f ? f.name : t("No file chosen");
    unlook();
  };
  file.onchange = () => { if (file.files[0]) choose(file.files[0]); };
  // as base64 in JSON: the app's web view drops a File sent as the body
  const read = async (f) => {
    const bytes = new Uint8Array(await f.arrayBuffer());
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(bin);
  };
  const pf = el("div", "pair");
  pf.append(name, pick, file);
  const pass = input("", t("passphrase"), "password");
  const [agentsL, agents] = tick(t("Set the agents' models too"), true);
  const [libL, lib] = tick(t("Bring in the library too: instructions, MCP servers, skills, hooks, subagents and Claude plugins"), true);
  const [memL, mem] = tick(t("Bring in memory too, merged with the memories here"), true);
  const [useL, use] = tick(t("Bring in the usage history too, merged with the one here"), true);
  const [siL, si] = tick(t("Bring in the sign-ins too, when the file has them"), true);
  const [afL, af] = tick(t("Bring in the agents' own settings too, when the file has them"), true);
  const what = el("div", "stack");
  what.append(agentsL, libL, memL, useL, siL, afL);
  const [libAdv, sk, mcp] = libraryParts(lib);
  // the plugins the file has that aren't here: the first Import names them
  // and stops, the next one puts the file in with those. seen is what the
  // list is of: another file or passphrase, or the file saved over since,
  // is looked at anew.
  const [plL, pl] = tick(t("Install these, not on this computer yet"), true);
  const plList = el("div", "sync-plugins");
  const plBox = el("div");
  plBox.append(plL, plList);
  const plRow = field(t("Plugins"), plBox, t("Press Import again to go on."));
  let seen = null;
  const unlook = (specs = []) => {
    seen = null;
    plList.replaceChildren(...specs.map((s) => el("div", "", s)));
    for (const e of plRow) e.hidden = !specs.length;
  };
  unlook();
  pass.addEventListener("input", () => unlook());
  ed.append(...field(t("File"), pf), ...field(t("Passphrase"), pass), ...field("", what, t("Providers with the same id are replaced; one that came without a key keeps the key it has here. The library replaces the one here, which is kept with its backups.")), libAdv, ...plRow);
  const go = el("button", "text primary", t("Import"));
  const cancel = el("button", "text", t("Cancel"));
  const say = syncBar(ed, "", el("span", "grow"), cancel, go);
  cancel.onclick = () => { syncOpen = ""; renderSync(); };
  go.onclick = async (e) => {
    if (!chosen) return say(t("Choose a file first"));
    const fold = foldTo(ed, e);
    say("");
    go.classList.add("busy");
    try {
      const of = chosen, by = pass.value, changed = () => of !== chosen || by !== pass.value;
      const data = await read(of).catch(() => "");
      if (changed()) return;
      if (!data) {
        // empty, gone, or saved over since it was chosen, which Chromium
        // won't read; chosen again it is
        file.value = "";
        choose(null);
        return say(t("Choose a file first"));
      }
      if (seen?.data !== data || seen.pass !== by) {
        unlook();
        const plugins = (await api("backup/look", { data, pass: by })).plugins || [];
        if (changed()) return;
        unlook(plugins);
        seen = { data, pass: by, plugins };
        if (plugins.length) return;
      }
      const r = await api("backup/import", { plugins: pl.checked ? seen.plugins : [], data, pass: by, agents: agents.checked, library: lib.checked, skills: sk.checked, mcp: mcp.checked, memory: mem.checked, usage: use.checked, signIns: si.checked, agentFiles: af.checked });
      const lines = [t("Providers: {added} added, {replaced} replaced; {profiles} profiles; {agents} agent settings changed", { added: r.Added, replaced: r.Replaced, profiles: r.Profiles, agents: r.Agents })];
      if (r.NeedKey?.length) lines.push(t("Needs a key: {names}", { names: r.NeedKey.join(", ") }));
      if (r.SignIns) lines.push(...signInsSaid(r.SignIns));
      // a backup carries a subscription's settings, its sign-in only when
      // made with them
      if (r.SignIn?.length) lines.push(r.SignIns
        ? t("This backup's settings use {names}, which isn't signed in on this computer, and the backup has no sign-in for it. To use it here, sign in in Providers › Add a provider; if you don't, nothing needs doing.", { names: subNames(r.SignIn) })
        : t("This backup's settings use {names}, which isn't signed in on this computer. A backup carries settings, not sign-ins: to use it here, sign in in Providers › Add a provider; if you don't, nothing needs doing.", { names: subNames(r.SignIn) }));
      lines.push(...pluginsSaid(r));
      if (r.Library) lines.push(t("Library brought in and written into the agents"));
      if (r.Usage != null) lines.push(t("Usage history: {n} calls added", { n: r.Usage }));
      for (const p of r.LibraryProblems || []) lines.push(t("{agent} couldn't get {what}: {error}", { agent: p.agent, what: p.what, error: p.error }));
      const ar = r.AgentFiles, agentName = (id) => ({ claude: "Claude Code", codex: "Codex", pi: "Pi", omp: "omp" })[id] || state?.agents?.find((a) => a.id === id)?.name || id;
      const names = ar?.written?.map(agentName).join(t(", "));
      if (names) lines.push(ar.backup ? t("Agents' settings put in: {names}. The files as they were are in {path}", { names, path: ar.backup }) : t("Agents' settings put in: {names}", { names }));
      else if (ar) lines.push(t("Agents' settings: the same as here"));
      for (const p of ar?.problems || []) lines.push(t("{agent}'s settings couldn't be put in: {error}", { agent: agentName(p.agent), error: p.error }));
      fold(lines);
      refreshAfterSync();
    } catch (e) {
      say(e.message);
    } finally {
      go.classList.remove("busy");
    }
  };
  return ed;
};

// askRestore asks before the server's setup replaces this computer's
// (#847); what is here is kept, and the notice it leaves can undo it.
window.askRestore = function (v, parts) {
  const ed = el("div", "editor restore-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Restore from the server?")));
  ed.append(head);
  const goes = ["providers", "settings", "profiles", "agents", "library"].filter((p) => v[p] !== false);
  ed.append(el("p", "lib-confirm", t("This computer's {parts} become the ones on the server, as your other computers last synced them. Whatever was changed here since is replaced.", { parts: parts(goes) })));
  ed.append(el("p", "lib-confirm", t("What is here now is sealed into the sync folder first, and Undo puts it back.")));
  const err = el("p", "editor-error", "");
  ed.append(err);
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Restore setup"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    try {
      const r = await api("davsync/restore", {});
      closeConfirmAsk();
      renderSync(r);
      if (r.error) return;
      if (r.brought?.length) refreshAfterSync();
      else status(t("This computer's setup is already the server's: nothing to restore"), "ok");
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
};

// askUpload asks before this computer's setup replaces a server file that
// isn't a backup; the server's file is kept in the sync folder first.
window.askUpload = function (f) {
  const ed = el("div", "editor restore-ask upload-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Replace the file on the server?")));
  ed.append(head);
  ed.append(el("p", "lib-confirm", t("This computer's setup goes up in place of the file on the server, and your other computers sync with it from then on.")));
  if (f.what === "cut") ed.append(el("p", "lib-confirm", t("What another computer wrote into that file and has nowhere else is lost. If one of them synced it last, Sync now there may rebuild it instead.")));
  ed.append(el("p", "lib-confirm", t("The file on the server is kept in the sync folder first.")));
  const err = el("p", "editor-error", "");
  ed.append(err);
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Upload this computer's setup"));
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    try {
      const r = await api("davsync/upload", {});
      closeConfirmAsk();
      renderSync(r);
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
};

// askSyncPreview shows what syncing now would do (#6428, jinpwng on X),
// nothing done yet: what comes here, what goes to the server, and what
// stays as it is. go is the form's save, when the preview is of a setup
// not saved yet; otherwise the sync shown is the one run, or none.
window.askSyncPreview = function (plan, go) {
  const ed = el("div", "editor restore-ask sync-preview");
  const draw = (plan, note) => {
    ed.replaceChildren();
    const head = el("div", "ehead");
    head.append(el("b", "", t("Preview of the sync")));
    ed.append(head);
    const by = (d) => (plan.parts ?? []).filter((p) => p.do === d);
    const items = (p) => {
      const list = el("div", "sync-items");
      const shown = (p.items || []).slice(0, 8);
      for (const it of shown) {
        const r = el("div", "sync-item");
        r.append(el("span", "", it.name || t(it.kind)), el("span", "sub", t({ added: "added", removed: "removed", changed: "changed" }[it.change] || it.change)));
        list.append(r);
      }
      if ((p.items || []).length > shown.length) list.append(el("div", "sub", t("and {n} more", { n: p.items.length - shown.length })));
      return list;
    };
    const ins = by("in"), ups = by("up");
    const mem = plan.memory || { in: 0, up: 0 };
    if (plan.empty) ed.append(el("p", "lib-confirm", t("The server has no backup yet: this computer's setup goes up.")));
    for (const p of ins) {
      ed.append(el("p", "lib-confirm", t("Comes here from the server: {part}", { part: syncParts([p.part]) })));
      if (p.replaces) ed.append(el("p", "lib-confirm sub", t("It was changed here too: the server's newer one replaces it, and what is here is kept in the sync folder first.")));
      if (p.items?.length) ed.append(items(p));
    }
    for (const p of ups) {
      ed.append(el("p", "lib-confirm", t("Goes to the server from here: {part}", { part: syncParts([p.part]) })));
      if (!plan.empty && p.items?.length) ed.append(items(p));
    }
    if (mem.in) ed.append(el("p", "lib-confirm", t("Memory: {n} come here", { n: mem.in })));
    if (mem.up) ed.append(el("p", "lib-confirm", t("Memory: {n} go to the server", { n: mem.up })));
    if (plan.signIns) ed.append(el("p", "lib-confirm", t("Sign-ins: {n} change here", { n: plan.signIns })));
    if (plan.pluginsGone?.length) ed.append(el("p", "lib-confirm", t("Plugins removed here, as another computer removed them: {names}", { names: plan.pluginsGone.join(", ") })));
    const nothing = !ins.length && !ups.length && !mem.in && !mem.up && !plan.signIns && !plan.pluginsGone?.length;
    if (nothing) ed.append(el("p", "lib-confirm", t("Nothing to sync: this computer and the server are the same.")));
    const same = by("same").map((p) => p.part), off = by("off").map((p) => p.part);
    if (same.length && !nothing) ed.append(el("p", "lib-confirm sub", t("Already the same: {parts}", { parts: syncParts(same) })));
    if (off.length) ed.append(el("p", "lib-confirm sub", t("Stays as it is on each computer: {parts}", { parts: syncParts(off) })));
    const err = el("p", "editor-error", note || "");
    err.setAttribute("role", "alert");
    ed.append(err);
    const bar = el("div", "bar");
    const cancel = el("button", "text", t(nothing && !go ? "Close" : "Cancel"));
    cancel.onclick = cancelAsk;
    bar.append(el("span", "grow"), cancel);
    if (go || !nothing) {
      const ok = el("button", "text primary", t(go ? "Save and sync" : "Sync now"));
      ok.onclick = async (e) => {
        e.stopPropagation();
        if (go) { closeConfirmAsk(); go(); return; }
        ok.disabled = true;
        ok.classList.add("busy");
        try {
          const r = await api("davsync/sync-previewed", { token: plan.token });
          closeConfirmAsk();
          renderSync(r);
          if (!r.error) refreshAfterSync();
        } catch (x) {
          // the server or this computer changed since: shown again, as it is now
          try { draw(await api("davsync/preview", {}), t(x.message)); } catch (y) { ok.disabled = false; ok.classList.remove("busy"); err.textContent = t(y.message); }
        }
      };
      bar.append(ok);
    }
    ed.append(bar);
    cancel.focus(NO_SCROLL);
  };
  draw(plan);
  confirmAsk = ed;
  openModal(ed);
  $("#modal").classList.add("lib");
  ed.querySelector(".bar .text")?.focus(NO_SCROLL);
};

// askUndoSync asks before the parts the last sync brought in go back to
// how they were on this computer (#6428). A part changed here since is
// named, and written over only when asked again.
window.askUndoSync = function (v) {
  const ed = el("div", "editor restore-ask sync-undo-ask");
  const head = el("div", "ehead");
  head.append(el("b", "", t("Undo the last sync?")));
  ed.append(head);
  const a = v.applied;
  ed.append(el("p", "lib-confirm", t("This computer's {parts} go back to how they were before the sync {when}. The server and your other computers keep theirs.", { parts: syncParts(a.parts), when: syncWhen(a.at) })));
  ed.append(el("p", "lib-confirm", t("What is here now is kept in the sync folder first.")));
  const err = el("p", "editor-error", "");
  err.setAttribute("role", "alert");
  ed.append(err);
  const bar = el("div", "bar");
  const go = el("button", "text primary danger-fill", t("Undo sync"));
  let force = false;
  go.onclick = async (e) => {
    e.stopPropagation();
    go.disabled = true;
    go.classList.add("busy");
    try {
      const r = await api("davsync/undo-sync", { force });
      closeConfirmAsk();
      renderSync(r);
      refreshAfterSync();
    } catch (x) {
      go.disabled = false;
      go.classList.remove("busy");
      if (x.changed?.length) {
        force = true;
        err.classList.add("note");
        err.textContent = t("{parts} changed here since the sync. Undoing replaces those changes too.", { parts: syncParts(x.changed) });
        go.textContent = t("Undo anyway");
      } else err.textContent = t(x.message);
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
};

// askPreviewRows draws Settings › Sync's Preview a sync, and Undo the last
// sync while there is one to undo (#6428), into at: renderSync's place for
// them, kept here so the core weighs nothing more. Under sub, the sync's
// line, it says which parts each computer keeps as it is.
// askOwnRow: the agent fields set back here after a sync changed them
// (hayden4608), in place of at, with Follow the others giving them back to
// sync.
window.askOwnRow = function (at, v) {
  const fields = v.own.map((f) => t("{agent} {field}", { agent: f.agent, field: t(f.field) })).join(t(", "));
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val"), follow = el("button", "text", t("Follow the others"));
  who.append(el("div", "name", t("Kept on this computer")), el("div", "sub wraps sync-own", t("{fields}: set back here after a sync changed them, so they stay as picked here.", { fields })));
  follow.onclick = async () => {
    follow.classList.add("busy");
    renderSync(await api("davsync/follow", {}).catch((x) => ({ ...v, error: x.message })));
    refreshAfterSync();
  };
  val.append(follow);
  r.append(who, val);
  at.replaceWith(r);
};

window.askPreviewRows = function (at, v, sub) {
  const left = ["providers", "settings", "profiles", "agents", "library", "memory"].filter((p) => v[p] === false);
  if (left.length) sub.after(el("div", "sub wraps sync-left", t("Stays as it is on each computer: {parts}", { parts: syncParts(left) })));
  // the library's files too big to sync, and skills a sync couldn't fetch
  // from their source here: said, never a silent success (#5715)
  const lib = [v.libraryLeft?.length && t("Files too big to sync stay on this computer only, in: {names}", { names: v.libraryLeft.join(t(", ")) }), ...v.libraryProblems || []].filter(Boolean);
  // plugins added from a folder (cheez_ai on X): what didn't go or come,
  // and what goes without some of its files
  const own = v.plugins || {}, say = [];
  if (own.error) lib.push(t("Couldn't sync plugins: {error}", { error: own.error }));
  for (const f of own.failed || []) lib.push(f.name ? t("Couldn't sync plugin {name}: {error}", { name: f.name, error: t(f.why) }) : t("Couldn't sync plugins: {error}", { error: t(f.why) }));
  if (own.tooBig) say.push(t("Plugins too big to sync, on this computer only: {names}", { names: own.tooBig.join(t(", ")) }));
  for (const f of own.stays || []) say.push(t("Files of plugin {name} that stay on this computer: {files}", { name: f.name, files: f.files.slice(0, 5).join(t(", ")) + (f.files.length > 5 ? "…" : "") }));
  // the Artifacts pages that didn't go or come
  const pages = v.artifactsSaid || {};
  if (pages.error) lib.push(t("Couldn't sync Artifacts: {error}", { error: t(pages.error) }));
  for (const f of pages.failed || []) lib.push(f.title ? t("Couldn't sync the page {name}: {error}", { name: f.title, error: t(f.why) }) : t("Couldn't sync Artifacts: {error}", { error: t(f.why) }));
  if (pages.tooBig) say.push(t("Pages whose newest version is too big to sync: {names}", { names: pages.tooBig.join(t(", ")) }));
  if (pages.left) say.push(t("Pages still to sync: {n}", { n: pages.left }));
  if (own.off) say.push(t("Plugins switched off here, as this computer has another of the same name: {names}", { names: own.off.join(t(", ")) }));
  if (!v.error && say.length) {
    const d = el("div", "sub say wraps sync-plugins-say");
    for (const l of say) d.append(el("div", "", l));
    sub.after(d);
  }
  if (!v.error && lib.length) {
    const d = el("div", "sub bad wraps sync-lib");
    for (const l of lib) d.append(el("div", "", l));
    sub.after(d);
  }
  const row = (name, sub, b, cls) => {
    const r = el("div", "row pref wraps " + cls), who = el("div", "who"), val = el("div", "val");
    who.append(el("div", "name", name), el("div", "sub" + (cls === "sync-plugin-row" ? " say" : ""), sub));
    val.append(b);
    r.append(who, val);
    at.append(r);
  };
  for (const p of (!v.error && own.edited) || []) {
    const take = el("button", "text", t("Update"));
    take.onclick = async () => {
      take.classList.add("busy");
      renderSync(await api("davsync/update-plugin", { id: p.id }).catch((x) => ({ ...v, error: x.message })));
      refreshAfterSync();
    };
    row(t("Newer version of plugin {name}", { name: p.name }), t("It was changed on this computer, so it wasn't updated. Update keeps the changed files in the sync folder."), take, "sync-plugin-row");
  }
  const peek = el("button", "text", t("Preview…"));
  peek.onclick = async () => {
    peek.classList.add("busy");
    try { askSyncPreview(await api("davsync/preview", {})); } catch (x) { status(t(x.message), "err"); }
    peek.classList.remove("busy");
  };
  row(t("Preview a sync"), t("What syncing now would change, here and on the server. Nothing changes until you sync."), peek, "sync-preview-row");
  if (v.applied?.parts?.length) {
    const undo = el("button", "text", t("Undo…"));
    undo.onclick = () => askUndoSync(v);
    row(t("Undo the last sync"), t("It brought {parts} here {when}. Undo puts back what was here before, on this computer only.", { parts: syncParts(v.applied.parts), when: syncWhen(v.applied.at) }), undo, "sync-undo-row");
  }
  // how often it syncs by itself, or never: a free 坚果云 account is
  // allowed only so many requests (#847), and longer intervals save
  // traffic on metered networks (#10960)
  const every = v.auto ?? 3;
  const autoSay = (n) => !n ? t("Off: only Sync now syncs")
    : n === 60 ? t("Every hour while magpie runs")
    : n > 60 && n % 60 === 0 ? t("Every {n} hours while magpie runs", { n: n / 60 })
    : t("Every {n} minutes while magpie runs", { n });
  const choices = [[0, t("Off")], [3, t("3 min")], [15, t("15 min")], [30, t("30 min")], [60, t("1 hour")], [360, t("6 hours")], [720, t("12 hours")]];
  row(t("Sync by itself"), autoSay(every),
    segsSay(segs(choices, every, async (m) => {
      renderSync(await api("davsync/auto", { minutes: m || -1 }).catch((x) => ({ ...v, error: x.message })));
    }), choices.map(([m]) => autoSay(m))), "sync-auto-row");
  if (v.usage) usageDaysRow(v, row);
  if (v.artifacts) pageSizeRow(v, row);
};
