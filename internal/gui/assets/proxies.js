// Settings › Network's saved proxies: their rows, the test and the form.
// app.js imports this when Settings draws them, so it weighs nothing on the core.

// { id, kind, name, url, user, hasPass, hasKey, hostKey, trust, adv, err,
// busy } while one is added or edited; kind is "proxy", "ssh" or "group",
// and an SSH server's url is its host:port, without ssh://. A failover
// group (Antony Starr on Discord) has { members, mode } instead: the ids
// of the proxies it goes through, in order, and "" (in that order) or
// "latency" (the fastest first)
let proxyForm = null;
const proxyChecks = {}; // id -> { busy, out }
const isSSH = (url) => /^ssh:\/\//i.test(url || "");
const bareSSH = (url) => (url || "").replace(/^ssh:\/\//i, "");
// the saved proxies a failover group can hold: any but a group
const plainProxies = () => savedProxyList().filter((p) => !p.members?.length);
const groupMode = (mode) => (mode === "latency" ? t("Lowest latency") : t("In order"));
// a proxy's failure magpie explained (netproxy.Why) in the reader's
// language, Go's words after it
function proxyWhy(o) {
  const s = t(o.why, { addr: o.addr, was: o.was, now: o.now, host: o.host }), d = o.detail ?? o.error;
  return d ? s + " (" + d + ")" : s;
}
// a check's failure, said as magpie explained it when it could
const proxyFailed = (out) => (out.why ? proxyWhy(out) : out.error || "");
// the country or region a check left from, by the trace page's ISO code,
// named in the reader's language (IcyLiqu1d on X); a code Intl doesn't
// know (Cloudflare's XX, T1) as it came
function proxyRegion(loc) {
  try { return new Intl.DisplayNames([intlLang()], { type: "region" }).of(loc) || loc; } catch { return loc || ""; }
}
// a check as one line: the latency and where it left from, or why it failed
function proxyCheckLine(out) {
  if (!out.ok) return t("Unreachable: {error}", { error: proxyFailed(out) });
  return [t("Reachable, {ms} ms", { ms: out.ms }), out.loc && proxyRegion(out.loc)].filter(Boolean).join(" · ");
}
window.proxyCheckLine = proxyCheckLine; // a sign-in's Test (signsheets.js)
// testSavedProxy asks the server to test one saved proxy, only when a
// Test (or a Save) is clicked; then draws with what it found
function testSavedProxy(id, draw = renderSettings) {
  proxyChecks[id] = { busy: true };
  draw();
  return api("proxies/test", { id })
    .then((o) => { proxyChecks[id] = { out: o }; })
    .catch((e) => { proxyChecks[id] = { out: { ok: false, error: t(e.message) } }; })
    .finally(draw);
}
// proxyPickTest: the provider editor's Test beside its proxy, or beside an
// account's or key's own proxy line (key given, #10939): the saved one
// picked, or Custom's address as typed, with the login typed beside it
// (7up6666 on X), sent apart from the address and never kept. It shows in
// those two modes only (app.css). What it found is said where the picker's
// hint is (or the line's own result line), until another mode or proxy is
// chosen or the address or login is typed over. An editor opened before
// Settings was read draws its picker again once the saved proxies are in,
// their names and Saved mode with them.
window.proxyPickTest = function (box, saved, hint, key) {
  const per = key !== undefined;
  if (!per && !prefs) loadSettings().then(() => box.isConnected && savedProxyList().length && box.replaceWith(proxyPicker()), () => {});
  if (saved.nextElementSibling?.classList.contains("proxy-test")) return;
  const row = saved.closest(".proxy-row") || box;
  const addr = row.querySelector(".proxy-url");
  const login = row.nextElementSibling?.classList.contains("proxy-login") ? row.nextElementSibling : null;
  if (!hint) {
    hint = el("div", "proxy-out");
    hint.hidden = true;
    (login || row).after(hint);
  }
  const test = el("button", "text proxy-test", t("Test"));
  test.type = "button";
  const d = draft;
  let ref = "", typed = null; // typed: Custom's check, { busy, url, out }
  const mode = () => (per ? d?.accountProxies?.[key]?.mode || "" : d?.proxyMode || "");
  const getURL = () => (per ? d?.accountProxies?.[key]?.url || "" : d?.proxyURL || "");
  const getRef = () => (per ? d?.accountProxies?.[key]?.ref || "" : d?.proxyRef || "");
  // the check of what is chosen now, for the button's state
  const now = () => (mode() === "custom" ? typed : mode() === "saved" ? proxyChecks[(getRef() || "").slice(1)] : null);
  const button = () => {
    const chk = now();
    test.disabled = !!chk?.busy;
    test.textContent = chk?.busy ? t("Testing…") : t("Test");
  };
  // what a check found, if what it checked is still the one chosen
  const say = (chk, still) => {
    if (d !== draft || !hint.isConnected) return;
    button();
    if (!chk?.out || !still()) return;
    if (per) hint.hidden = false;
    hint.textContent = hint.title = proxyCheckLine(chk.out);
    hint.classList.toggle("err", !chk.out.ok);
  };
  const back = () => {
    if (!hint.isConnected) { obs.disconnect(); return; }
    if (per) {
      hint.hidden = true;
      hint.textContent = hint.title = "";
    } else {
      hint.textContent = t(PROXY_HINT[mode()]);
      hint.title = "";
    }
    hint.classList.remove("err");
    button();
  };
  test.onclick = () => {
    if (mode() === "custom") {
      const url = getURL(), f = proxyFields(url);
      if (!f.address) return void addr?.focus(NO_SCROLL);
      const chk = (typed = { busy: true, url });
      button();
      api("proxies/test", { custom: true, url: f.address, user: f.username, pass: f.password })
        .then((o) => { chk.out = o; }, (e) => { chk.out = { ok: false, error: t(e.message) }; })
        .finally(() => { chk.busy = false; say(chk, () => mode() === "custom" && typed === chk && getURL() === url); });
      return;
    }
    ref = getRef();
    if (ref) testSavedProxy(ref.slice(1), () => say(proxyChecks[ref.slice(1)], () => mode() === "saved" && getRef() === ref));
  };
  // another proxy chosen (the button's name), another mode (its hidden,
  // the address's off) or the address or login typed over puts the hint back
  const obs = new MutationObserver(back);
  obs.observe(saved, { childList: true, characterData: true, subtree: true, attributeFilter: ["hidden"] });
  if (addr) obs.observe(addr, { attributeFilter: ["class"] });
  if (addr) addr.addEventListener("input", back);
  if (login) login.addEventListener("input", (e) => { if (e.target.closest(".proxy-credential")) back(); });
  saved.after(test);
};
window.renderSavedProxies = function (s) {
  const box = $("#proxiesList");
  box.replaceChildren();
  const done = (ns, id) => {
    prefs = ns;
    proxyForm = null;
    // a save is tested at once, so a proxy that can't be used says why now
    if (id) testSavedProxy(id);
    else renderSettings();
  };
  for (const p of s.proxies || []) {
    if (proxyForm && proxyForm.id === p.id) { box.append(proxyFormRow(done)); continue; }
    const r = el("div", "row pref saved-proxy");
    const who = el("div", "who");
    const sub = el("div", "sub");
    who.append(el("div", "name", p.name), sub);
    const chk = proxyChecks[p.id];
    const out = chk?.out || p.check;
    const group = !!p.members?.length;
    const ssh = !group && isSSH(p.url);
    const addr = ssh ? bareSSH(p.url) : p.url;
    const line = group
      ? [groupMode(p.mode) + ": " + p.members.map((id) => savedProxyName("@" + id)).join(" → ")]
      : [ssh ? "SSH " + (p.user ? p.user + "@" : "") + addr : p.user ? p.user + "@" + p.url : p.url];
    // the one it goes through, when that isn't plain from the list
    if (group && p.using && (p.mode === "latency" || p.using !== p.members[0])) line.push(t("Now through {name}", { name: savedProxyName("@" + p.using) }));
    if (chk?.busy) line.push(t("Testing…"));
    else if (out) line.push(proxyCheckLine(out));
    if (p.uses?.length) line.push(t("Used by {n}", { n: p.uses.length }));
    sub.textContent = line.join(" · ");
    // the exit's own address, for whoever checks it against the proxy's
    sub.title = [sub.textContent, !chk?.busy && out?.ok && out.ip].filter(Boolean).join(" · ");
    sub.classList.toggle("err", !!out && !out.ok && !chk?.busy);
    const val = el("div", "val");
    const test = el("button", "text", chk?.busy ? t("Testing…") : t("Test"));
    test.disabled = !!chk?.busy;
    test.onclick = () => testSavedProxy(p.id);
    const edit = el("button", "text", t("Edit"));
    edit.onclick = () => {
      proxyForm = group ? { id: p.id, kind: "group", name: p.name, members: [...p.members], mode: p.mode || "" }
        : { id: p.id, kind: ssh ? "ssh" : "proxy", name: p.name, url: addr, user: p.user || "", hasPass: !!p.hasPass, hasKey: !!p.hasKey, hostKey: p.hostKey || "" };
      renderSettings();
    };
    const del = el("button", "text", t("Delete"));
    del.disabled = !!p.uses?.length;
    del.onclick = () => writingPrefs(api("proxies/delete", { id: p.id })).then((ns) => done(ns)).catch(statusTErr);
    val.append(test, edit, del);
    r.append(who, val);
    box.append(r);
  }
  if (proxyForm && !proxyForm.id) box.append(proxyFormRow(done));
  else if (!proxyForm) {
    const r = el("div", "row pref");
    const add = el("button", "text", t("Add proxy"));
    add.onclick = () => { proxyForm = { id: "", kind: "proxy", name: "", url: "", user: "", hasPass: false }; renderSettings(); };
    // with none saved, the row's left says so, never blank beside its
    // button (Guanran928 on X); under saved ones it is the list's end
    const who = el("div", "who");
    // a state, so .say: shown, not held for the pointer as a hint is
    if (!s.proxies?.length) who.append(el("div", "sub say", t("None yet")));
    r.classList.add("proxy-add");
    r.append(who, el("div", "val"));
    r.lastChild.append(add);
    box.append(r);
  }
};
// the kinds a proxy can be: a group, of two saved proxies or more, only
// as a new one, since a saved proxy may be in a group already, and a
// group stays one
function proxyKinds(f, keep) {
  if (f.kind === "group" && f.id) return null;
  const kinds = [["proxy", t("Proxy")], ["ssh", "SSH"]];
  if (!f.id && plainProxies().length >= 2) kinds.push(["group", t("Failover")]);
  const kind = segs(kinds, f.kind, (k) => {
    keep();
    f.kind = k;
    f.err = "";
    if (k === "group") f.members ||= [], f.mode ||= "";
    renderSettings();
  });
  kind.classList.add("proxy-kind");
  return kind;
}
function proxyFormRow(done) {
  const f = proxyForm;
  if (f.kind === "group") return proxyGroupRow(done);
  const ssh = f.kind === "ssh";
  const r = el("div", "row pref proxy-form" + (ssh ? " ssh" : ""));
  const name = input(f.name, t("Name"));
  const url = input(f.url, ssh ? "203.0.113.5:22" : "http://127.0.0.1:7890");
  const userText = ssh ? t("User") : t("Username (optional)");
  const passText = ssh ? t("Password") : t("Password (optional)");
  const user = input(f.user, userText);
  const pass = input("", f.hasPass ? "••••••••" : passText, "password");
  name.setAttribute("aria-label", t("Name"));
  url.setAttribute("aria-label", ssh ? t("SSH server") : t("Proxy address"));
  user.setAttribute("aria-label", userText);
  pass.setAttribute("aria-label", passText);
  const err = el("div", "sub err", f.err || "");
  const save = el("button", "text", f.busy ? t("Logging in…") : t("Save"));
  save.disabled = !!f.busy;
  const cancel = el("button", "text", t("Cancel"));
  // what is typed so far, kept when the kind or Advanced redraws the form
  const keep = () => Object.assign(f, { name: name.value, url: url.value, user: user.value });
  // a proxy or an SSH server: an SSH server is logged in to, and magpie
  // carries the requests through it itself (@laiuuui on X: a VPS gives
  // only SSH)
  const kind = proxyKinds(f, keep);
  let key = null;
  const body = () => {
    const b = { id: f.id, name: name.value.trim(), url: url.value.trim(), user: user.value.trim() };
    if (pass.value) b.pass = pass.value; // blank keeps the saved password
    if (ssh) {
      if (!isSSH(b.url)) b.url = "ssh://" + b.url;
      if (key?.value.trim()) b.key = key.value; // blank keeps the saved key
      if (f.trust) b.trustNewKey = true;
    }
    return b;
  };
  save.onclick = () => {
    const need = [name, url, ...(ssh ? [user] : [])].find((x) => !x.value.trim());
    if (need) return need.focus();
    const b = body();
    keep();
    // an SSH server is logged in to before it is kept, which takes a moment
    f.busy = ssh;
    if (ssh) renderSettings();
    let id = f.id;
    writingPrefs(api("proxies/save", b, (h) => { id = h.get("X-Magpie-Proxy") || id; }))
      .then((ns) => done(ns, id))
      .catch((e) => { f.busy = false; f.err = e.proxy ? proxyWhy(e.proxy) : t(e.message); renderSettings(); });
  };
  cancel.onclick = () => { proxyForm = null; renderSettings(); };
  for (const x of [name, url, user, pass]) {
    x.className = "words proxy-credential";
    x.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") save.onclick(); else if (e.key === "Escape") cancel.onclick(); };
  }
  const val = el("div", "proxy-controls");
  val.append(name, url, user, pass, cancel, save);
  r.append(kind, val);
  if (ssh) {
    // the key and the server's trusted host key: set by few, so folded
    // in a Settings row, not an editor: kept as it toggles
    const [adv, inner] = advFold({ cls: "advanced proxy-advanced", editor: true, open: !!f.adv });
    adv.ontoggle = () => { f.adv = adv.open; };
    key = el("textarea", "words proxy-key");
    key.placeholder = f.hasKey ? t("A private key is saved; paste another to replace it") : t("Private key (instead of or with the password)");
    key.setAttribute("aria-label", t("Private key"));
    key.spellcheck = false;
    key.rows = 3;
    key.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") cancel.onclick(); };
    inner.append(key);
    if (f.hostKey) {
      const hk = el("div", "proxy-hostkey");
      const fp = el("div", "sub", f.trust ? t("The key the server shows next is trusted") : t("Host key {fingerprint}", { fingerprint: f.hostKey }));
      fp.title = f.hostKey;
      hk.append(fp);
      if (!f.trust) {
        const again = el("button", "text", t("Trust a new key"));
        again.onclick = () => { keep(); f.trust = true; renderSettings(); };
        hk.append(again);
      }
      inner.append(hk);
    }
    r.append(adv);
  }
  r.append(err);
  err.hidden = !f.err;
  return r;
}
// proxyGroupRow: a failover group's form. Its proxies in the order they
// are tried, dragged (or Alt+↑/↓) into another, and how it picks one.
function proxyGroupRow(done) {
  const f = proxyForm;
  const r = el("div", "row pref proxy-form proxy-group");
  const name = input(f.name, t("Name"));
  name.setAttribute("aria-label", t("Name"));
  name.className = "words proxy-credential";
  const keep = () => { f.name = name.value; };
  const err = el("div", "sub err", f.err || "");
  const save = el("button", "text", t("Save"));
  const cancel = el("button", "text", t("Cancel"));
  const mode = segs([["", t("In order")], ["latency", t("Lowest latency")]], f.mode || "", (m) => { f.mode = m; });
  mode.classList.add("proxy-group-mode");
  save.onclick = () => {
    if (!name.value.trim()) return name.focus();
    keep();
    if (f.members.length < 2) {
      f.err = t("Choose two proxies or more");
      return renderSettings();
    }
    let id = f.id;
    writingPrefs(api("proxies/save", { id: f.id, name: f.name.trim(), members: f.members, mode: f.mode || "" }, (h) => { id = h.get("X-Magpie-Proxy") || id; }))
      .then((ns) => done(ns, id))
      .catch((e) => { f.err = t(e.message); renderSettings(); });
  };
  cancel.onclick = () => { proxyForm = null; renderSettings(); };
  name.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") save.onclick(); else if (e.key === "Escape") cancel.onclick(); };
  const move = (from, to) => {
    if (to < 0 || to >= f.members.length) return false;
    keep();
    f.members.splice(to, 0, ...f.members.splice(from, 1));
    renderSettings();
    return true;
  };
  const list = el("div", "proxy-members");
  list.setAttribute("role", "list");
  list.setAttribute("aria-label", t("Proxies, in the order they are tried"));
  f.members.forEach((id, i) => {
    const m = el("div", "proxy-member");
    m.tabIndex = 0;
    m.dataset.id = id;
    m.setAttribute("role", "listitem");
    m.title = t("Drag to move · Alt+↑/↓ from the keyboard");
    const pname = savedProxyName("@" + id);
    const rm = el("button", "text", t("Remove"));
    rm.setAttribute("aria-label", t("Remove {name}", { name: pname }));
    rm.onclick = () => { keep(); f.members.splice(i, 1); renderSettings(); };
    m.append(el("span", "grip"), el("span", "ix", String(i + 1)), el("span", "n", pname), rm);
    m.onkeydown = (e) => {
      if (e.target !== m || !e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
      e.preventDefault();
      e.stopPropagation();
      if (move(i, i + (e.key === "ArrowUp" ? -1 : 1))) $(`#proxiesList .proxy-member[data-id="${CSS.escape(id)}"]`)?.focus(NO_SCROLL);
    };
    m.onpointerdown = (e) => { if (!e.target.closest("button")) dragRows(e, m, m, list, [...list.children], (to) => move(i, to)); };
    list.append(m);
  });
  const free = plainProxies().filter((p) => !f.members.includes(p.id));
  const add = el("button", "text proxy-group-add", t("Add proxy"));
  add.type = "button";
  add.setAttribute("aria-haspopup", "menu");
  add.hidden = !free.length;
  add.onclick = (e) => {
    e.stopPropagation();
    openProtoMenu(add, free.map((p) => ({ v: p.id, name: p.name, literalName: true })), "", (v) => {
      keep();
      f.members.push(v);
      f.err = "";
      renderSettings();
    }, "Choose a proxy");
  };
  const val = el("div", "proxy-controls");
  val.append(name, mode, cancel, save);
  const kind = proxyKinds(f, keep);
  if (kind) r.append(kind);
  r.append(val, list, add, err);
  err.hidden = !f.err;
  return r;
}

// Settings › Network's proxy Test (renderProxy in app.js draws the row
// and has this draw the Test and the line of what it found).
let proxyCheck = null; // { key, busy, out, err }
window.renderProxyCheck = function renderProxyCheck(s, row) {
  const key = (s.proxySource || "") + "|" + (s.proxyNow || "");
  if (proxyCheck && proxyCheck.key !== key && !proxyCheck.busy) proxyCheck = null;
  const test = el("button", "text proxy-test", proxyCheck?.busy ? t("Testing…") : t("Test"));
  test.title = t("Ask Cloudflare through the proxy and direct, and compare the addresses the two leave from");
  test.disabled = !!proxyCheck?.busy;
  test.onclick = () => {
    proxyCheck = { key, busy: true };
    renderProxyCheck(s, row);
    api("proxy/check", {})
      .then((out) => { proxyCheck = { key, out }; })
      .catch((e) => { proxyCheck = { key, err: t(e.message) }; })
      .finally(() => {
        // Settings may have been drawn again meanwhile: draw on the row there now
        const now = row.isConnected ? row : document.querySelector("#proxySegs .proxy-controls");
        if (now) renderProxyCheck(now === row ? s : prefs, now);
      });
  };
  row.querySelector(".proxy-test")?.remove();
  row.prepend(test);
  let line = document.getElementById("proxyCheck");
  if (!line) {
    line = el("div", "sub proxy-check");
    line.id = "proxyCheck";
    line.setAttribute("role", "status");
    $("#proxySub").after(line);
  }
  const [text, bad] = proxyCheckText(proxyCheck);
  line.hidden = !text;
  line.textContent = line.title = text;
  line.classList.toggle("err", bad);
};

// proxyCheckText: what the test found, and whether it is a failure.
function proxyCheckText(c) {
  if (!c || c.busy) return ["", false];
  if (c.err) return [t("The test couldn't run: {error}", { error: c.err }), true];
  const where = (leg) => leg.loc ? `${leg.ip} (${leg.loc})` : leg.ip;
  const d = c.out?.direct || {};
  const direct = d.ip ? where(d) : t("nowhere, they fail ({error})", { error: d.error || "" });
  const via = c.out?.through;
  if (!via) {
    return d.ip
      ? [t("No proxy in force: requests leave from {where}, {ms} ms", { where: where(d), ms: d.ms || 0 }), false]
      : [t("No proxy in force, and a direct request failed: {error}", { error: d.error || "" }), true];
  }
  if (!via.ip) return [t("The proxy failed: {error}. Direct requests leave from {direct}", { error: via.error || "", direct }), true];
  // One address both ways: the connection tells whether the proxy took the
  // request. A TUN or system VPN sends the direct one out its exit too (#2369).
  if (d.ip && via.ip === d.ip) {
    return via.proxied
      ? [t("The proxy took the requests, but they leave from {where} as direct ones do: a TUN or system VPN may send every request out one exit, so the address can't tell the two paths apart", { where: where(via) }), false]
      : [t("The request through the proxy didn't connect to it and leaves from {where}, the same address as direct ones: the proxy is passed by", { where: where(via) }), true];
  }
  return [t("Works: through the proxy requests leave from {where}, {ms} ms; direct ones from {direct}", { where: where(via), ms: via.ms || 0, direct }), false];
}
