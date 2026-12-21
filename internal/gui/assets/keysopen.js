// A provider's long list of keys opened (361 on Discord: hundreds of keys),
// moved out of app.js, which imports this when All N keys is first
// pressed, so it weighs nothing on the core: over the Accounts list a
// filter and removing many at once, and under it how many more the filter
// holds back (keyFoldRows); and the same filter over a line per key in the
// editor's Advanced (each key's proxy, keyProxyPicker; each key's price
// rate, keyrates.js), drawn by proxyLines while folded.

// keysOpenRows: above the opened list's rows the filter and removing many
// at once, and under them how many more the filter holds back
window.keysOpenRows = function (p, fold) {
  const all = p.keyList;
  const after = [];
  const bar = el("div", "keys-tools");
  bar.dataset.provider = p.id;
  const q = input(keysOpen[p.id].q, t("Filter {n} keys — name, key, off, resting…", { n: all.length }));
  q.className = "keys-filter";
  q.dataset.provider = p.id;
  q.setAttribute("aria-label", q.placeholder);
  // typing redraws the keys list around the filter, which stays in the
  // page: taken out and put back, an IME's text lands twice (#1055)
  q.oninput = () => {
    keysOpen[p.id].q = q.value;
    const list = q.closest(".accts.keys"), fresh = renderKeyAccounts(p);
    const fbar = fresh.querySelector(".keys-tools"), fq = fbar?.querySelector(".keys-filter");
    if (!list || !fq) { renderProviders(); return; }
    replaceKeeping(bar, [...fbar.childNodes].map((n) => n === fq ? q : n));
    list.className = fresh.className;
    replaceKeeping(list, [...fresh.childNodes].map((n) => n === fbar ? bar : n));
  };
  q.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") { if (q.value) q.oninput(q.value = ""); else { delete keysOpen[p.id]; renderProviders(); } } };
  const count = el("span", "hint keys-count", fold.matched.length === all.length ? t("{n} keys", { n: all.length }) : t("{n} of {m} keys", { n: fold.matched.length, m: all.length }));
  const fewer = el("button", "text", t("Show fewer"));
  fewer.onclick = () => { delete keysOpen[p.id]; renderProviders(); };
  bar.append(q, count, el("span", "grow"));
  // removing many at once: those turned off, those failing for good, or
  // those the filter matches; the confirmation names them before they go
  const removeMany = (label, keys) => {
    if (!keys.length || keys.length === all.length) return null;
    const b = el("button", "text keys-remove", label);
    b.onclick = async () => {
      if (!await confirmRemoval(keys.map((k) => keyShown(k)).join(", "),
        "This account or key will stop being used for requests. You will need to add it again to use it.")) return;
      b.classList.add("busy");
      accountAction("keys/remove-many", { id: p.id, refs: keys.map((k) => k.id) }, t("{n} keys removed", { n: keys.length }));
    };
    return b;
  };
  const off = all.filter((k) => !k.on), dead = all.filter(keyDead);
  const typed = String(keysOpen[p.id].q || "").trim() !== "";
  for (const b of [
    removeMany(t("Remove {n} turned off", { n: off.length }), off),
    removeMany(t("Remove {n} failing", { n: dead.length }), dead),
    typed ? removeMany(t("Remove the {n} matching", { n: fold.matched.length }), fold.matched) : null,
  ]) if (b) bar.append(b);
  bar.append(fewer);
  if (!fold.matched.length) after.push(el("div", "hint keys-none", t("No key matches")));
  else if (fold.matched.length > fold.shown.length) after.push(el("div", "hint keys-rest", t("{n} more — type to narrow them down", { n: fold.matched.length - fold.shown.length })));
  return { before: [bar], after };
};

window.focusKeyFilter = function (id) {
  document.querySelector(`.keys-filter[data-provider="${CSS.escape(id)}"]`)?.focus(NO_SCROLL);
};

// keyMatches: a key the filter's words all find in its name, its masked
// key, or what it is (off, resting, and why)
window.keyMatches = function (k, q) {
  const words = String(q || "").toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return true;
  const resting = k.rest && !k.rest.notice && new Date(k.rest.until) > Date.now();
  const text = [k.name, k.masked, k.on ? "" : "off " + t("turned off"),
    resting ? "resting " + t("resting") + " " + keyFail(k.rest) + " " + t(keyFail(k.rest)) + " " + (k.rest.status || "") : ""].join(" ").toLowerCase();
  return words.every((w) => text.includes(w));
};

// proxyLinesOpen: proxyLines' box opened on a filter over every key's line,
// KEYS_PAGE of them at most; Show fewer or Escape draws it folded again
// (closed)
window.proxyLinesOpen = function (box, items, lineOf, tail, closed) {
  let q = "";
  const tools = el("div", "acct-proxy-tools");
  const draw = () => {
    for (const n of [...box.childNodes]) if (n !== tools && n !== tail) n.remove();
    const add = (n) => box.insertBefore(n, tail);
    const matched = items.filter((it) => keyMatches(it.info, q));
    for (const it of matched.slice(0, KEYS_PAGE)) add(lineOf(it));
    if (!matched.length) add(el("div", "hint acct-proxy-none", t("No key matches")));
    else if (matched.length > KEYS_PAGE) add(el("div", "hint acct-proxy-rest", t("{n} more — type to narrow them down", { n: matched.length - KEYS_PAGE })));
  };
  const close = () => { tools.remove(); closed(); };
  const f = input("", t("Filter {n} keys — name, key, off, resting…", { n: items.length }));
  f.className = "acct-proxy-filter";
  f.setAttribute("aria-label", f.placeholder);
  // only the lines are drawn again: the filter stays in the page, so an
  // IME's text never lands twice (#1055)
  f.oninput = () => { q = f.value; draw(); };
  f.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") { if (f.value) { f.value = ""; f.oninput(); } else close(); } };
  const fewer = el("button", "text", t("Show fewer"));
  fewer.type = "button";
  fewer.onclick = close;
  tools.append(f, fewer);
  box.prepend(tools);
  draw();
  f.focus(NO_SCROLL);
};
