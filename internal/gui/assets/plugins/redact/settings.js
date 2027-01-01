// Settings › Privacy & Security's Instead of masking, send to, and Masked words and
// Never mask as lists, Masked words as dots until Show (the redact
// plugin's part of Settings). Run after app.js, whose helpers it shares
// (el, icon, openPicker, modelOpt, prefWrite, api), and before start.js
// draws Settings. renderRedact, the tab's rows, is here too, and what follows
// it adds to them, so app.js carries none of it: Instead of masking shows
// while anything is masked, after the masked-words rows, and then the
// providers sent unmasked (unmaskedRow).

// REDACT_KINDS are redact.Categories as Settings lists them: id, name,
// what it finds, and whether it is masked until the user chooses (a Go test
// holds the ids and the defaults to redact's). The ones in nearly every
// coding request (the agent's folder, logs, configs) are off.
const REDACT_KINDS = [
  ["ssn", "Social Security numbers", "US SSNs, in the ranges that are given out", true],
  ["passport", "Passport numbers", "After the word passport, 护照 or パスポート", true],
  ["iban", "IBANs", "Bank account numbers whose checksum adds up", true],
  ["birthday", "Birthdays", "A date after birthday, DOB, born or 生日; a date alone stays", true],
  ["mac", "MAC addresses", "A network card's hardware address", true],
  ["serial", "Serial numbers", "After S/N, Serial or 序列号", true],
  ["uscc", "China's Unified Social Credit Codes", "Labeled 18-character business codes with a valid checksum", false],
  ["home", "User name in home folders", "The name in /Users/name, /home/name and C:\\Users\\name. Off by default: agents send their folder with every request", false],
  ["userhost", "User and computer names", "user@host in a shell prompt or an ssh command, and hostname or user lines", false],
  ["ip", "Public IP addresses", "Private, local and documentation addresses stay. Off by default: logs and configs are full of them", false],
  ["bucket", "Cloud storage buckets", "The bucket in s3://, gs://, oss://, cos:// and storage URLs; the path in it stays", false],
];

// a rule open to change in its place; its row is in ruleedit.js, loaded
// on its Edit (editRedactRule)
let ruleEdit = null; // { at, was, kind, by, match, err }

// renderRedactRules: the user's own secret rules (#195), all set on their own each time
let ruleDraft = { kind: "", by: "prefix", match: "", err: "" };
function renderRedactRules(s, row) {
  const rules = s.redactRules || [];
  const set = (next, done) => writingPrefs(api("settings/redact-rules", { rules: next }))
    .then((ns) => { prefs = ns; ruleDraft.err = ""; done?.(); renderSettings(); status(t("Saved"), "ok", 1500); })
    .catch((e) => { ruleDraft.err = e.message; statusErr(e); renderSettings(); });
  const d = ruleDraft;
  const kind = input(d.kind, "API_KEY");
  const match = input(d.match, d.by === "prefix" ? "oc_sk_" : "oc_sk_[A-Za-z0-9]{20,}");
  kind.className = "words rule-kind";
  match.className = "words rule-match";
  const by = segs([["prefix", t("Prefix")], ["regex", t("Regex")]], d.by, (v) => { d.by = v; match.placeholder = v === "prefix" ? "oc_sk_" : "oc_sk_[A-Za-z0-9]{20,}"; });
  const add = el("button", "text", t("Add"));
  add.onclick = () => {
    d.kind = kind.value; d.match = match.value.trim();
    if (!d.match) return match.focus();
    const r = { kind: d.kind.trim(), [d.by === "prefix" ? "prefix" : "regex"]: d.match };
    d.err = "";
    set([...rules, r], () => { ruleDraft = { kind: "", by: d.by, match: "", err: "" }; });
  };
  for (const i of [kind, match]) {
    i.oninput = () => { d.kind = kind.value; d.match = match.value; };
    i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") add.onclick(); };
  }
  row(t("Masking rules"), d.err || t("Secrets magpie doesn't know, such as a gateway's own keys: what they start with, or a regular expression. Masked while Mask secrets is on"),
    kind, by, match, add);
  // its words above in full, the fields on a line of their own under them
  const head = $("#redactList").lastElementChild;
  head.classList.add("rule-row");
  head.querySelector(".val").classList.add("rule-add");
  if (d.err) head.querySelector(".sub").classList.add("err");
  // and the rules under it, each by the name its placeholders have, with
  // Edit and Remove
  const same = (a, b) => (a.kind || "") === (b.kind || "") && (a.prefix || "") === (b.prefix || "") && (a.regex || "") === (b.regex || "");
  if (ruleEdit && !(rules[ruleEdit.at] && same(rules[ruleEdit.at], ruleEdit.was))) ruleEdit = null;
  rules.forEach((r, n) => {
    if (ruleEdit?.at === n) return window.editRedactRule(r, n, row);
    const ed = el("button", "text rule-edit", t("Edit"));
    ed.onclick = async () => {
      try { await import("../../ruleedit.js"); } catch (err) { return statusErr(err); }
      ruleEdit = { at: n, was: r, kind: r.kind || "", by: r.regex ? "regex" : "prefix", match: r.regex || r.prefix || "", err: "" };
      renderSettings();
      $("#redactList input.rule-match.editing")?.focus(NO_SCROLL);
    };
    const x = el("button", "text", t("Remove"));
    x.onclick = () => set(rules.filter((_, i) => i !== n));
    row(r.kind, r.prefix ? t("Starts with {p}", { p: r.prefix }) : t("Matches {re}", { re: r.regex }), ed, x);
  });
}

// renderRedact: what the gateway masks before a request goes to a vendor —
// secrets, personal data, the user's own words — and puts back in what the
// vendor answers. The page says it in three parts under what masking did
// (Insights › Masking): how it is found (the local model first, then the
// rules), what to mask, what is shared.
function renderRedact(s, keep) {
  const box = $("#redactList"), find = $("#findList"), share = $("#shareList");
  box.replaceChildren();
  find.replaceChildren();
  share.replaceChildren();
  // masking's one switch (plugins/redact/settings.js) and what it did
  $("#maskMasterList")?.replaceChildren();
  featOff(box, s, "redact", t("Nothing is masked until it is on. Choosing anything to mask below turns it on"));
  const rowIn = (into, name, sub, ...tools) => {
    const r = el("div", "row pref");
    const who = el("div", "who");
    who.append(el("div", "name", name), el("div", "sub", sub));
    const val = el("div", "val");
    val.append(...tools);
    r.append(who, val);
    into.append(r);
    return r;
  };
  const row = (...a) => rowIn(box, ...a);
  const onOff = (on, fn) => segs([["off", t("Off")], ["on", t("On")]], on ? "on" : "off", (v) => fn(v === "on"));
  row(t("Mask secrets"), t("API keys, private keys, tokens and passwords go to vendors as placeholders, and come back as they were"),
    onOff(s.redact, (redact) => savePrefs({ ...keep, redact })));
  if (s.redact) row(t("Keep a key's form"), t("A key goes as a made-up one of the same form (sk_… stays sk_…), not a placeholder, and comes back as it was"),
    onOff(s.redactShape, (redactShape) => savePrefs({ ...keep, redactShape }))).id = "redactShapeRow";
  row(t("Mask personal data"), t("Emails, phone numbers, ID and bank card numbers too. Turning it on turns on Hide accounts as well"),
    onOff(s.redactPersonal, (redactPersonal) => {
      if (redactPersonal) window.hideAccounts?.set(true, true);
      savePrefs({ ...keep, redactPersonal });
    }));
  if (s.redactPersonal) for (const [id, name, sub, on] of REDACT_KINDS) {
    const kinds = s.redactKinds || {};
    const r = el("div", "row pref redact-kind");
    r.dataset.redact = id;
    const who = el("div", "who");
    who.append(el("div", "name", t(name)), el("div", "sub", t(sub)));
    const val = el("div", "val");
    val.append(onOff(kinds[id] ?? on, (v) => savePrefs({ ...keep, redactKinds: { ...kinds, [id]: v } })));
    r.append(who, val);
    box.append(r);
  }
  row(t("Masked words in any case"), t("A word also matches in other capitals: Nightjar masks NIGHTJAR and nightjar too"),
    onOff(s.redactWordsAnyCase, (redactWordsAnyCase) => savePrefs({ ...keep, redactWordsAnyCase }))).id = "redactWordsAnyCaseRow";
  row(t("Whole words only"), t("A word is not masked inside a longer one: ABC masks ABC and 'ABC' but not XABCD, and 123456 not 0.123456"),
    onOff(s.redactWordsWhole, (redactWordsWhole) => savePrefs({ ...keep, redactWordsWhole }))).id = "redactWordsWholeRow";
  renderRedactRules(s, row);
  renderMaskActions(s);
  modDraw("renderMaskTry", () => import("../../masktry.js"), () => renderMaskTry(s));
  // masking turned off as a whole (maskingOff) masks nothing, as masking.Live
  const masking = !s.maskingOff && (s.redact || s.redactPersonal);
  const why = t("Turn on Mask secrets or Mask personal data first");
  privacyModelRow(find, masking ? "" : why);
  const always = el("span", "static-pill" + (masking ? " on" : ""), masking ? t("Always on") : t("Off"));
  rowIn(find, t("Rules"), masking ? t("Keys, tokens, emails and numbers whose checksum adds up: patterns that are certain, checked on every request") : why, always).id = "maskRulesRow";
  if (window.hideAccounts) rowIn(share, t("Hide accounts"), t("Email addresses, account names, and the names and addresses you gave providers are blurred on every page, for a screenshot to share"),
    onOff(window.hideAccounts.on(), (on) => { window.hideAccounts.set(on); renderSettings(); }));
  // shown only while accounts are hidden, like Keep a key's form
  if (window.hideAccounts?.on()) rowIn(share, t("Hide provider names too"), t("Off, the names you gave providers stay in sight, and only their addresses and accounts are blurred"),
    onOff(window.hideAccounts.names(), (on) => { window.hideAccounts.names(on); renderSettings(); })).id = "hideProviderNamesRow";
  // what the last requests said, on Routing and Gateway (llxth1 on X);
  // off, the gateway keeps none of it (gateway/request_text.go). In
  // gateway mode off unless turned on here (TuChuan9527 on X)
  rowIn(share, t("Show request content"), t("What the last requests said, on the Routing and Gateway pages, kept in memory only. Off, magpie keeps none of it"),
    onOff(!s.requestTextHidden, (on) => savePrefs({ ...keep, hideRequestText: !on, showRequestText: on }))).id = "hideRequestTextRow";
  rowIn(share, t("Turn off telemetry for all agents"), t("Over each agent's own Telemetry switch, an agent found later too"),
    onOff(s.agentTelemetryOff, (off) => writingPrefs(api("settings/agent-telemetry", { off })).then((ns) => {
      prefs = state.settings = ns;
      // as an agent's own switch says (telemetryRow): read when it starts
      status(ns.refused || t("Takes effect when each agent next starts"), ns.refused ? "err" : "ok");
      renderSettings();
      refreshAfterSync();
    }, settingsErr))).id = "agentTelemetryAllRow";
  rowIn(share, t("Count me as a user"), t("Once a day, a random id for this computer with magpie's version and system"),
    onOff(!s.noStats, (on) => savePrefs({ ...keep, noStats: !on })));
  if (!s.noStats) rowIn(share, t("Share the agents, providers, models and plugins I use"), t("With it, by magpie's own ids: which and how many (your own provider is “custom”), and Plugins page and partner counts. To usemagpie.ai: which of Discover's plugins and market MCP servers are here, and shared groups, rules and instructions you imported. No names, addresses, accounts, keys or usage"),
    onOff(!s.noUsageStats, (on) => savePrefs({ ...keep, noUsageStats: !on })));
  if (!featureHides($('#nav button[data-view="masking"]'))) {
    const open = el("button", "", t("Open"));
    open.type = "button";
    open.onclick = () => openMaskRecord(0);
    rowIn($("#maskMasterList") || box, t("What was masked"), t("Each request masking changed, what the vendor saw, and how, on Insights › Masking"), open).id = "maskWhatRow";
  }
}

// a rule's kind as its placeholders have it (redact.RuleKind)
function maskRuleKind(k) {
  const x = String(k || "").trim().toUpperCase().replace(/[ .-]/g, "_").replace(/[^A-Z0-9_]/g, "").replace(/^_+|_+$/g, "");
  return x || "CUSTOM";
}

// redactRouteRow: where a request masking would change goes instead
// (redactRouteTo, jessyoungyu on X): Off masks it as before; a model whose
// provider the user set to Send requests unmasked (maskRouteModels, on
// this computer or the network) gets it as written, so 「百度这家公司怎么样」
// is answered about Baidu, not a placeholder. Picked in the app's menu,
// saved on its own (settings/redact-route).
function redactRouteRow(s) {
  const models = s.maskRouteModels || [];
  const v = s.redactRouteTo || "";
  const b = el("button", "rt-cond on");
  b.type = "button";
  b.setAttribute("aria-label", t("Model for requests masking would change"));
  const m = models.find((x) => x.id === v);
  if (v) b.append(icon(m?.icon || "generic"), el("span", "", m ? `${m.name || m.id} · ${m.providerName}` : v + (s.picksMissing?.includes(v) ? " · " + t("missing") : "")));
  else b.append(el("span", "", t("Off")));
  b.disabled = !models.length && !v;
  b.onclick = (ev) => openPicker({ id: "", name: "", fields: [] }, { key: "redactRouteTo", label: "model", value: v, options: [
    { value: "", label: t("Off"), note: t("Masked and sent to the model asked for, as before"), icon: "generic", reset: true },
    ...models.map(modelOpt)],
  onPick: (id) => {
    if (id === v) return;
    prefWrite(api("settings/redact-route", { model: id }));
  } }, b, ev);
  const sub = models.length || v
    ? t("A request masking would change goes as written to this model, which you set to take requests unmasked, so it answers about the real names. If it fails, the request fails: it is never masked and sent elsewhere")
    : t("Only a model you set to take requests unmasked can be picked: in the editor of a provider on this computer or your network, turn on Send requests unmasked");
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("Instead of masking, send to")), el("div", "sub", sub));
  val.append(b);
  r.append(who, val);
  r.id = "redactRouteRow";
  const after = $("#redactWordsWholeRow");
  if (after) after.after(r); else $("#redactList").append(r);
}
// unmaskedRow: the providers the user set to Send requests unmasked
// (unmaskedProviders), each opening its editor, where the switch is under
// Advanced; none, it says where the switch is (CrazyMouse_TT on X wanted
// masking off for their own model and found no way to)
function unmaskedRow(s) {
  const ps = s.unmaskedProviders || [];
  const r = el("div", "row pref"), who = el("div", "who"), val = el("div", "val unmasked-list");
  who.append(el("div", "name", t("Sent unmasked")), el("div", "sub", ps.length
    ? t("Requests to these providers go as written. Open one to change it")
    : t("None. For your own model, turn on Send requests unmasked in its provider's editor, under Advanced")));
  for (const p of ps) {
    const b = el("button", "rt-cond on");
    b.type = "button";
    b.append(icon(p.icon || "generic"), el("span", "", p.name || p.id));
    b.onclick = () => openProvider(p.id);
    val.append(b);
  }
  r.append(who, val);
  r.id = "unmaskedRow";
  const after = $("#redactRouteRow") || $("#redactWordsWholeRow");
  if (after) after.after(r); else $("#redactList").append(r);
}
// wordList: Masked words and Never mask as a list, one row a value
// (noahhrreion on Discord: many words were hard to keep in one small
// box). A row is edited in place and saved on Enter or on leaving it;
// emptied, or its ×, takes it out. The box under them adds one, or
// several split at commas as the one box was, so what is saved is the
// same list of strings. A redraw keeps the box being typed in, and what
// it holds.
let wordsRedrawing = false;
const splitWords = (v) => v.split(/[,，\n]/).map((w) => w.trim()).filter(Boolean);
// Import… takes many words at once (acmilan_ on Discord: adding them one
// by one was slow), pasted a word a line or split at commas; a word the
// list has, or one pasted twice, is passed over, and the status says how
// many were added. The box open, and what it holds, outlive a redraw.
// Copy puts the list on the clipboard a word a line, as Import takes it.
let wordImport = null;
function wordList(key, list, ph, label, save, savedNow) {
  const box = el("div", "word-list");
  box.dataset.list = key;
  let cur = list.map((w) => ({ w }));
  const put = (next) => {
    if (next.map((o) => o.w).join("\n") === cur.map((o) => o.w).join("\n")) return;
    cur = next;
    return save(next.map((o) => o.w));
  };
  const keys = (i, done, back) => {
    i.onkeydown = (e) => {
      e.stopPropagation();
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") done(true);
      else if (e.key === "Escape") { i.value = back; i.blur(); }
    };
    // a box a redraw takes away saves nothing: wordFocusBack puts it back
    i.onblur = () => { if (!wordsRedrawing && i.isConnected) done(false); };
  };
  for (const o of cur) {
    const line = el("div", "word-line"), i = input(o.w, "");
    i.className = "words";
    i.dataset.word = o.w;
    i.setAttribute("aria-label", label);
    keys(i, (enter) => {
      if (enter) return i.blur();
      if (i.value.trim() === o.w) return;
      const n = cur.indexOf(o);
      if (n >= 0) put([...cur.slice(0, n), ...splitWords(i.value).map((w) => ({ w })), ...cur.slice(n + 1)]);
    }, o.w);
    const x = el("button", "text danger word-x", "×");
    x.type = "button";
    x.title = t("Remove {word}", { word: o.w });
    x.setAttribute("aria-label", x.title);
    // pressed, the box being edited keeps its focus and its words
    x.onmousedown = (e) => e.preventDefault();
    x.onclick = () => put(cur.filter((c) => c !== o));
    line.append(i, x);
    box.append(line);
  }
  const line = el("div", "word-line word-new"), add = input("", ph);
  add.className = "words word-add";
  add.setAttribute("aria-label", label);
  const go = el("button", "text", t("Add"));
  go.type = "button";
  const take = () => {
    const v = splitWords(add.value);
    add.value = "";
    if (v.length) put([...cur, ...v.map((w) => ({ w }))]);
  };
  keys(add, (enter) => { if (enter || add.value.trim()) take(); }, "");
  go.onmousedown = (e) => e.preventDefault();
  go.onclick = () => { take(); add.focus(NO_SCROLL); };
  line.append(add, go);
  box.append(line);

  const imp = el("div", "word-import");
  imp.hidden = wordImport?.key !== key;
  const area = el("textarea", "word-import-in");
  area.rows = 5;
  area.spellcheck = false;
  area.value = wordImport?.key === key ? wordImport.text : "";
  area.placeholder = t("Paste words, one a line or separated by commas");
  area.setAttribute("aria-label", t("Words to import"));
  const count = el("span", "hint word-import-count");
  const bring = el("button", "text primary", t("Import"));
  bring.type = "button";
  const fresh = () => {
    const have = new Set(cur.map((o) => o.w));
    return [...new Set(splitWords(area.value))].filter((w) => !have.has(w));
  };
  const counted = () => {
    const n = fresh().length;
    count.textContent = area.value.trim() ? (n ? t("New words: {n}", { n }) : t("No new words: each is in the list already")) : "";
    bring.disabled = !n;
  };
  const close = () => { wordImport = null; area.value = ""; imp.hidden = true; counted(); };
  area.oninput = () => { wordImport = { key, text: area.value }; counted(); };
  const bringIn = async () => {
    const pasted = new Set(splitWords(area.value)), add = fresh();
    if (!add.length) return;
    close();
    await put([...cur, ...add.map((w) => ({ w }))]);
    // said only once the words are saved: a failed save has said why
    const now = new Set(savedNow?.() || []);
    if (!add.every((w) => now.has(w))) return;
    const had = pasted.size - add.length;
    status(had ? t("Words added: {n} · already in the list: {m}", { n: add.length, m: had }) : t("Words added: {n}", { n: add.length }), "ok");
  };
  area.onkeydown = (e) => {
    e.stopPropagation();
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); bringIn(); }
    else if (e.key === "Escape") close();
  };
  bring.onclick = bringIn;
  const no = el("button", "text", t("Cancel"));
  no.type = "button";
  no.onclick = close;
  // a file of words (JenrySun on X: one Export wrote, or the user's own)
  // is read into the box, after what it holds, and imported as a paste
  // is: added to the list, never in place of it
  const file = el("input");
  file.type = "file";
  file.accept = ".txt,.csv,text/plain,text/csv";
  file.hidden = true;
  file.onchange = async () => {
    const f = file.files[0];
    file.value = "";
    if (!f) return;
    if (f.size > WORDS_FILE_MAX) return void status(t("{name} is too big for a list of words", { name: f.name }), "err");
    let text;
    try { text = await f.text(); } catch (e) { return void status(e.message, "err"); }
    const had = area.value.replace(/\s+$/, "");
    area.value = had ? had + "\n" + text : text;
    wordImport = { key, text: area.value };
    counted();
    area.focus(NO_SCROLL);
  };
  const pick = el("button", "text word-import-file", t("Choose a file…"));
  pick.type = "button";
  pick.onclick = () => file.click();
  const bar = el("div", "word-import-bar");
  bar.append(pick, file, count, el("span", "grow"), no, bring);
  imp.append(area, bar);
  counted();
  box.append(imp);

  const open = el("button", "text word-import-open", t("Import…"));
  open.type = "button";
  open.title = t("Add many words at once, pasted one a line or separated by commas");
  open.onclick = () => {
    if (!imp.hidden) return void close();
    wordImport = { key, text: "" };
    imp.hidden = false;
    area.focus(NO_SCROLL);
  };
  // Export, in the app's menu: Copy, or Save as a file (JenrySun on X), a
  // word a line either way, as Import… takes it back
  const out = el("button", "text word-export");
  out.type = "button";
  menuOf(out);
  out.append(el("span", "", t("Export")), svg(CHEV, 11, 1.6));
  out.disabled = !cur.length;
  out.onclick = (e) => {
    e.stopPropagation();
    if (out.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(out, [
      { v: "copy", name: "Copy", note: "" },
      { v: "file", name: "Save as a file", note: "" },
    ], null, (v) => {
      out.focus(NO_SCROLL);
      const text = cur.map((o) => o.w).join("\n");
      if (v === "copy") copy(text, "", out, t("Words copied: {n}", { n: cur.length }));
      else saveWords(key, text, out);
    }, "Export", "word-export-menu", "right");
  };
  box.tools = [open, out];
  box.count = cur.length;
  return box;
}
// WORDS_FILE_MAX: the most of a file Import… reads, far past any list
const WORDS_FILE_MAX = 4 << 20;
// saveWords: a list as a text file, a word a line. In magpie web the
// browser downloads what the page has; in the app the server writes the
// saved list to Downloads and the status says where
async function saveWords(key, text, b) {
  const name = key === "allow" ? "magpie-never-mask" : "magpie-masked-words";
  if (web) {
    const a = el("a");
    a.href = URL.createObjectURL(new Blob([text + "\n"], { type: "text/plain;charset=utf-8" }));
    a.download = name + ".txt";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 60e3);
    return;
  }
  b.disabled = true;
  try {
    const r = await api("masking/words/export", { list: key });
    status(t("Saved to {path}", { path: r.path }), "ok");
  } catch (err) {
    status(err.message, "err");
  } finally {
    b.disabled = false;
  }
}
// wordFolded: remember each word list's collapse/expand choice across redraws (#10919).
// Short lists (<= WORD_FOLD_AUTO) open by default; long lists fold to a compact summary row.
const WORD_FOLD_AUTO = 8;
const wordFolded = {};
// wordRow: the row a wordList sits under, its words above and the list
// across the row's width, with a Collapse/Expand toggle and count summary (#10919)
function wordRow(name, sub, list, ...tools) {
  const r = el("div", "row pref word-rows"), who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", name), el("div", "sub", sub));
  const key = list.dataset.list || "";
  const n = list.count || 0;
  const count = el("span", "hint word-count", n === 1 ? t("1 word") : t("{n} words", { n }));
  const fold = el("button", "text word-fold");
  fold.type = "button";
  const apply = (folded) => {
    r.classList.toggle("folded", folded);
    list.hidden = folded;
    count.hidden = !folded && n === 0;
    fold.replaceChildren(el("span", "", t(folded ? "Expand" : "Collapse")), svg(CHEV, 11, 1.6));
    fold.setAttribute("aria-expanded", String(!folded));
  };
  let folded = wordImport?.key === key ? false : (key in wordFolded ? wordFolded[key] : n > WORD_FOLD_AUTO);
  fold.onclick = () => { folded = !folded; wordFolded[key] = folded; apply(folded); };
  val.append(count, ...tools, fold);
  r.append(who, val, list);
  apply(folded);
  return r;
}
// the box typed in before a redraw, found again after it
function wordFocusOf() {
  const i = document.activeElement;
  const box = i?.closest?.(".word-list");
  if (!box || i.tagName !== "INPUT") return null;
  return { key: box.dataset.list, word: i.dataset.word, value: i.value, a: i.selectionStart, b: i.selectionEnd };
}
function wordFocusBack(f) {
  if (!f) return;
  const box = document.querySelector(`.word-list[data-list="${f.key}"]`);
  const i = [...(box?.querySelectorAll("input.words") || [])].find((i) => i.dataset.word === f.word);
  if (!i) return;
  i.value = f.value;
  i.focus(NO_SCROLL);
  try { i.setSelectionRange(f.a, f.b); } catch {}
}
// redactWordsHidden: Masked words drawn as dots until Show, as a key is
// (noahhrreion on Discord: a screen share showed the words kept from
// vendors). Still text boxes, so an IME writes 百度; password boxes only
// where the engine has no text security. Show holds until the window
// reloads.
let redactWordsShown = false;
function redactWordsHidden(r) {
  const dots = CSS.supports("-webkit-text-security", "disc");
  const eye = el("button", "text redact-eye");
  eye.type = "button";
  const set = () => {
    for (const i of r.querySelectorAll("input.words, textarea.word-import-in")) {
      if (i.tagName === "TEXTAREA") { if (dots) i.classList.toggle("words-hidden", !redactWordsShown); continue; }
      if (dots) i.classList.toggle("words-hidden", !redactWordsShown);
      else i.type = redactWordsShown ? "text" : "password", noFill(i);
    }
    eye.textContent = t(redactWordsShown ? "Hide" : "Show");
    eye.setAttribute("aria-pressed", String(redactWordsShown));
  };
  eye.onclick = () => { redactWordsShown = !redactWordsShown; set(); };
  set();
  const val = r.querySelector(".val"), fold = val.querySelector(".word-fold");
  if (fold) fold.before(eye); else val.append(eye);
}
// rulesOf: the masking rules pasted into Import… (hgk0x on X: many fields
// to mask, added one by one). JSON as Copy writes it keeps each rule's
// prefix or regex; otherwise a rule a line, its pattern a prefix or a
// regex as the box's own choice says, after a name and a tab, =, : or
// comma when the line starts with one (API_KEY=oc_sk_, a table pasted
// from a sheet). What each line was read as is listed before Import.
const RULE_NAME = /^[\p{L}_][\p{L}\p{N}_ .-]{0,39}$/u;
function rulesOf(text, by) {
  const s = text.trim();
  if (/^[[{]/.test(s)) {
    try {
      let j = JSON.parse(s);
      if (!Array.isArray(j)) j = j.redactRules || j.rules || [j];
      const str = (v) => (typeof v === "string" ? v.trim() : "");
      return j.filter((r) => r && (str(r.regex) || str(r.prefix)))
        .map((r) => (str(r.regex) ? { kind: str(r.kind), regex: str(r.regex) } : { kind: str(r.kind), prefix: str(r.prefix) }));
    } catch {}
  }
  const out = [];
  for (const raw of text.split(/\r?\n/)) {
    const l = raw.trim();
    if (!l) continue;
    const m = /^([^\t=:,，：]+?)\s*[\t=:,，：]\s*(\S.*)$/.exec(l);
    const named = m && RULE_NAME.test(m[1].trim());
    out.push({ kind: named ? m[1].trim() : "", [by]: named ? m[2].trim() : l });
  }
  return out;
}
// ruleBulk: Import… and Copy on the Masking rules row, as Masked words
// has them. The box takes many rules at once, a rule the list has or one
// pasted twice passed over; a list magpie refuses (a regex that doesn't
// compile, too many) is said in the box and nothing is saved, what was
// pasted kept. The box open, what it holds and its Prefix or Regex
// outlive a redraw. Copy writes the rules as JSON, as Import takes them.
let ruleImport = null;
function ruleBulk(s, sel) {
  const row = $("#redactList input.rule-kind:not(.editing)")?.closest(".row");
  if (!row) return;
  const rules = s.redactRules || [];
  const key = (r) => maskRuleKind(r.kind) + "\n" + (r.regex ? "r" + r.regex : "p" + r.prefix);
  const st = ruleImport || { text: "", by: "regex", err: "" };
  // in the row only while open, so the row is as before until asked for
  const imp = el("div", "word-import rule-import");
  const area = el("textarea", "word-import-in");
  area.rows = 5;
  area.spellcheck = false;
  area.value = st.text;
  area.placeholder = t("Paste rules, one a line: a name, then = and the pattern. JSON as Copy writes it works too");
  area.setAttribute("aria-label", t("Rules to import"));
  const list = el("div", "rule-import-list");
  const count = el("span", "hint word-import-count");
  const bring = el("button", "text primary", t("Import"));
  bring.type = "button";
  const fresh = () => {
    const have = new Set(rules.map(key)), out = [];
    for (const r of rulesOf(area.value, st.by)) {
      if (have.has(key(r))) continue;
      have.add(key(r));
      out.push(r);
    }
    return out;
  };
  const counted = () => {
    const add = fresh();
    list.replaceChildren(...add.slice(0, 8).map((r) => {
      const line = el("div", "rule-import-line");
      line.append(el("b", "", maskRuleKind(r.kind)), el("code", "", r.regex ? r.regex : r.prefix + "…"));
      return line;
    }));
    if (add.length > 8) list.append(el("div", "hint", t("and {n} more rules", { n: add.length - 8 })));
    count.classList.toggle("err", !!st.err);
    count.textContent = st.err || (area.value.trim() ? (add.length ? t("New rules: {n}", { n: add.length }) : t("No new rules: each is in the list already")) : "");
    bring.disabled = !add.length;
  };
  const by = segs([["prefix", t("Prefix")], ["regex", t("Regex")]], st.by, (v) => { st.by = v; st.err = ""; counted(); });
  const close = () => { ruleImport = null; renderSettings(); };
  area.oninput = () => { st.text = area.value; st.err = ""; ruleImport = st; counted(); };
  const bringIn = () => {
    const add = fresh();
    if (!add.length) return;
    bring.disabled = true;
    writingPrefs(api("settings/redact-rules", { rules: [...rules, ...add] })).then((ns) => {
      prefs = ns;
      ruleImport = null;
      renderSettings();
      status(t("Rules added: {n}", { n: add.length }), "ok");
    }, (e) => {
      st.err = t(e.message);
      ruleImport = st;
      statusTErr(e);
      renderSettings();
    });
  };
  area.onkeydown = (e) => {
    e.stopPropagation();
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); bringIn(); }
    else if (e.key === "Escape") close();
  };
  bring.onclick = bringIn;
  const no = el("button", "text", t("Cancel"));
  no.type = "button";
  no.onclick = close;
  const bar = el("div", "word-import-bar");
  bar.append(by, count, el("span", "grow"), no, bring);
  imp.append(area, list, bar);
  counted();

  const open = el("button", "text word-import-open", t("Import…"));
  open.type = "button";
  open.title = t("Add many rules at once, pasted one a line");
  open.onclick = () => {
    if (ruleImport) return close();
    ruleImport = st;
    row.append(imp);
    area.focus(NO_SCROLL);
  };
  const out = el("button", "text word-copy", t("Copy"));
  out.type = "button";
  out.title = t("Copy the rules as JSON, as Import takes them");
  out.disabled = !rules.length;
  out.onclick = () => copy("[\n" + rules.map((r) => JSON.stringify(r.regex ? { kind: r.kind, regex: r.regex } : { kind: r.kind, prefix: r.prefix })).join(",\n") + "\n]", "", out, t("Rules copied: {n}", { n: rules.length }));
  const tools = el("div", "rule-tools");
  tools.append(open, out);
  row.classList.add("rule-bulk");
  row.querySelector(".who").after(tools);
  if (ruleImport) row.append(imp);
  // typed in before a redraw, it is typed in after it
  if (sel && ruleImport) {
    area.focus(NO_SCROLL);
    try { area.setSelectionRange(...sel); } catch {}
  }
}
// maskSetRow: every masking setting at once (masking.Set: what is masked,
// the words and rules, what is done when one is found, Never mask, the
// local model), Copy here and Import… on another magpie (eachg0 on X:
// magpies that forward through one magpie are masked once only when
// their settings match, and only the words could be copied; Sync &
// Backup brought every other setting along). Import replaces this
// magpie's set, all of it or nothing, and keeps every other setting.
// The code is the fingerprint's start, the same on two magpies that mask
// alike. The box open, what it holds and a refusal outlive a redraw.
let setImport = null;
const MASK_SET_KIND = "magpie-masking";
function maskSetRow(s, sel) {
  const st = setImport || { text: "", err: "" };
  const r = el("div", "row pref word-rows");
  r.id = "maskSetRow";
  const who = el("div", "who"), val = el("div", "val");
  const sub = el("div", "sub", t("Copy them here and import them on another magpie, so both mask alike"));
  if (s.maskingPrint) {
    const code = el("code", "mask-print", s.maskingPrint.slice(0, 8));
    code.title = t("The same on magpies that mask alike");
    sub.append(" · ", code);
  }
  who.append(el("div", "name", t("All masking settings")), sub);
  const imp = el("div", "word-import");
  imp.hidden = !setImport;
  const area = el("textarea", "word-import-in");
  area.rows = 5;
  area.spellcheck = false;
  area.value = st.text;
  area.placeholder = t("Paste what Copy wrote on another magpie");
  area.setAttribute("aria-label", t("Masking settings to import"));
  if (!redactWordsShown && CSS.supports("-webkit-text-security", "disc")) area.classList.add("words-hidden");
  const count = el("span", "hint word-import-count");
  const bring = el("button", "text primary", t("Import"));
  bring.type = "button";
  const read = () => { try { const j = JSON.parse(area.value); return j && j.kind === MASK_SET_KIND; } catch { return false; } };
  const counted = () => {
    const ok = read();
    count.classList.toggle("err", !!st.err || (!ok && !!area.value.trim()));
    count.textContent = st.err || (area.value.trim() ? (ok ? t("Replaces this magpie's masking settings") : t("Not masking settings as Copy writes them")) : "");
    bring.disabled = !ok;
  };
  const close = () => { setImport = null; renderSettings(); };
  area.oninput = () => { st.text = area.value; st.err = ""; setImport = st; counted(); };
  const bringIn = () => {
    if (!read()) return;
    bring.disabled = true;
    writingPrefs(api("masking/import", { text: area.value })).then((ns) => {
      prefs = state.settings = ns;
      setImport = null;
      renderSettings();
      status(t("Masking settings imported"), "ok");
    }, (e) => {
      st.err = t(e.message);
      setImport = st;
      statusTErr(e);
      renderSettings();
    });
  };
  area.onkeydown = (e) => {
    e.stopPropagation();
    if (e.isComposing || e.keyCode === 229) return;
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); bringIn(); }
    else if (e.key === "Escape") close();
  };
  bring.onclick = bringIn;
  const no = el("button", "text", t("Cancel"));
  no.type = "button";
  no.onclick = close;
  const bar = el("div", "word-import-bar");
  bar.append(count, el("span", "grow"), no, bring);
  imp.append(area, bar);
  counted();
  const open = el("button", "text word-import-open", t("Import…"));
  open.type = "button";
  open.onclick = () => {
    if (setImport) return close();
    setImport = st;
    imp.hidden = false;
    area.focus(NO_SCROLL);
  };
  const out = el("button", "text word-copy", t("Copy"));
  out.type = "button";
  out.disabled = !s.maskingSet;
  out.onclick = () => copy(s.maskingSet, "", out, t("Masking settings copied"));
  val.append(open, out);
  r.append(who, val, imp);
  // last, after every setting it copies
  ($("#maskActList") || $("#redactList")).append(r);
  // typed in before a redraw, it is typed in after it
  if (sel && setImport) {
    area.focus(NO_SCROLL);
    try { area.setSelectionRange(...sel); } catch {}
  }
}
// renderMaskActions: Settings › Privacy & Security's Instead of masking, what is done
// with each kind found (redactActions), drawn by renderRedact; moved here
// from app.js, which carries none of the redact page
let maskActAll = false;
// the personal kinds, which wait behind "Show all kinds" (redact.Categories)
const MASK_PERSONAL_KINDS = ["EMAIL", "PHONE", "ID_CARD", "BANK_CARD", "PERSON", "ADDRESS", "ACCOUNT", "SSN", "PASSPORT", "IBAN", "BIRTHDAY", "MAC", "SERIAL", "USCC", "USERNAME", "HOSTNAME", "IP", "BUCKET"];
function maskActKinds(s) {
  const acts = s.redactActions || {}, first = [], rest = [];
  const add = (k, front) => {
    if (first.includes(k) || rest.includes(k)) return;
    (front || acts[k] ? first : rest).push(k);
  };
  if (s.redact) {
    for (const k of MASK_SECRET_KINDS) add(k, true);
    for (const r of s.redactRules || []) add(maskRuleKind(r.kind), true);
  }
  if (s.redactWords?.length) add("TERM", true);
  if (s.redactPersonal) for (const k of MASK_PERSONAL_KINDS) add(k, false);
  // a choice kept for a kind not masked now stays in view, to be undone
  for (const k of Object.keys(acts)) add(k, true);
  return { first, rest };
}
function renderMaskActions(s) {
  const box = $("#maskActList");
  if (!box) return;
  box.replaceChildren();
  const acts = s.redactActions || {};
  const set = (next) => writingPrefs(api("settings/redact-actions", { actions: next }))
    .then((ns) => { prefs = ns; renderSettings(); status(t("Saved"), "ok", 1500); })
    .catch(settingsErr);
  const row = (name, sub, ...tools) => {
    const r = el("div", "row pref");
    const who = el("div", "who"), val = el("div", "val");
    who.append(el("div", "name", name), el("div", "sub", sub));
    val.append(...tools);
    r.append(who, val);
    box.append(r);
    return r;
  };
  const { first, rest } = maskActKinds(s);
  if (!first.length && !rest.length) {
    row(t("Mask everything found"), t("Turn on Mask secrets or Mask personal data first"));
  }
  for (const k of maskActAll ? [...first, ...rest] : first) {
    const now = acts[k] || "mask";
    const r = row(maskKindName(k), t(MASK_ACT_SUB[now]),
      segs([["mask", t("Mask")], ["warn", t("Warn")], ["block", t("Block")]], now, (v) => {
        const next = { ...acts };
        if (v === "mask") delete next[k]; else next[k] = v;
        set(next);
      }));
    r.classList.add("mask-act");
    r.dataset.kind = k;
    r.querySelector(".name").prepend(maskDot(k));
    if (now !== "mask") r.querySelector(".sub").classList.add(now === "block" ? "act-block" : "act-warn");
  }
  if (rest.length) {
    const more = el("button", "text", maskActAll ? t("Show fewer") : t("Show all kinds ({n} more)", { n: rest.length }));
    more.onclick = () => { maskActAll = !maskActAll; renderSettings(); };
    row(t("Personal data"), t("Emails, phone numbers, names and the rest, masked unless set here"), more).classList.add("mask-act-more");
  }
  // Never mask's list goes under these, the redact plugin's (wordList)
}

// imageRows: the text in the images a request carries (rigentei on X),
// read on this computer and covered where masking finds a value in it
// (internal/imgmask), on unless turned off; Unavailable where this system
// has no reader, so such images go as written. Holding a request back
// for an image left unread is rare, so it sits under Advanced (privacyFold),
// with PP-OCR's row (ocrRow) on every system (rigentei on X: it was
// beside Text in images in Docker and under Advanced on Windows). While
// nothing is masked it waits, as the model and the rules do.
function imageRows(find, s, keep, why) {
  const onOff = (on, fn) => segs([["off", t("Off")], ["on", t("On")]], on ? "on" : "off", (v) => fn(v === "on"));
  const r = el("div", "row pref");
  r.id = "redactImagesRow";
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("Text in images")));
  if (why) {
    who.append(el("div", "sub", why));
    val.append(el("span", "static-pill", t("Off")));
  } else {
    if (!s.imageReader && !s.redactImagesOff) val.append(el("span", "static-pill", t("Unavailable")));
    val.append(onOff(!s.redactImagesOff, (on) => savePrefs({ ...keep, redactImagesOff: !on })));
  }
  r.append(who, val);
  find.append(r);
  if (s.redactImagesOff || why) {
    clearTimeout(ocrTimer);
    privacyFold("ocr", []);
    return void privacyFold("img", []);
  }
  const h = el("div", "row pref");
  h.id = "redactImagesStrictRow";
  const hw = el("div", "who"), hv = el("div", "val");
  hw.append(el("div", "name", t("Hold back requests with unread images")));
  hv.append(onOff(!!s.redactImagesStrict, (redactImagesStrict) => savePrefs({ ...keep, redactImagesStrict })));
  h.append(hw, hv);
  // open where nothing reads images yet, so PP-OCR's download, which
  // makes Unavailable go, is in sight
  privacyFold("img", [h], !!s.redactImagesStrict, !s.imageReader);
  ocrRow(s);
}
// privacyModelRow: the local masking model (internal/pii); its controls and
// status live in privacymodel.js, imported when Settings › Privacy & Security draws it.
function privacyModelRow(box, why) {
  const r = el("div", "row pref" + (why ? " pm-wait" : ""));
  r.id = "privacyModelRow";
  const name = () => { const n = el("div", "name", t("Find with a local model")); n.append(el("span", "badge new", t("New"))); return n; };
  const who = el("div", "who");
  who.append(name(), el("div", why ? "sub say" : "sub", why || t("Names, addresses and passwords no rule can find, found by a model that runs on this computer")));
  r.append(who);
  box.append(r);
  if (why) { window.pmStop?.(); return; }
  if (window.pmFill) pmFill(r, name);
  else import("../../privacymodel.js").then(() => pmFill(r, name), () => {});
}

// privacyFold: Privacy's one Advanced, at the page's foot (rigentei on X:
// the local model's Models folder had an Advanced at How it's found's
// foot, and PP-OCR with Hold back another under it; devjia on Discord:
// How it's found's Advanced and the page's own were two on one page).
// It holds each part's rows in the page's order (moreRows): the local
// model's (pmfolder.js), PP-OCR's (ocrRow), the images' own, how a new
// routing group is masked (newGroupsRow), then how
// long recorded gateway conversations are kept (sessions' settings.js),
// then the skill check's switch (skillcheckpref.js, gandli on X).
// It goes when no part has a row. A part says whether a value of its
// isn't its default (open: it opens, as Advanced does elsewhere) and
// whether it wants it open while the user hasn't chosen (auto: nothing
// reads images yet); once opened or closed by hand it stays so, a
// redraw of the page included.
let privacyMoreOpen = null;
const privacyWhy = {};
function privacyFold(part, rows, open = false, auto = false) {
  const list = $("#privacyMoreList"), d = list?.closest("details");
  if (!d) return;
  // a toggle the page made (d.set) is not the user's choice
  d.ontoggle ||= () => { if (d.open !== d.set) privacyMoreOpen = d.set = d.open; };
  moreRows(list, part, rows);
  privacyWhy[part] = rows.length ? [open, auto] : [false, false];
  const why = Object.values(privacyWhy);
  // opened of itself, it stays open when what opened it goes (the
  // download that ends Unavailable is clicked in it)
  if (privacyMoreOpen === null && why.some((w) => w[1])) privacyMoreOpen = true;
  d.set = !!privacyMoreOpen || why.some((w) => w[0]);
  if (d.open !== d.set) d.open = d.set;
}
// ocrRow: Read images with a local model (rigentei on X), PP-OCR, a
// reader for the text in images that runs on this computer, downloaded
// once (/api/image-reader, pii's ocr.go). On, images are read by it in
// place of the system's own; off, by the system's (Vision, Windows OCR,
// Tesseract), or by nothing where it has none, which the row says. Its
// controls are Find with a local model's (privacymodel.js's pmVal): the
// model picked by the app's menu, PP-OCR alone so far, and Off and On,
// as rigentei asked. Its state is read on each draw, and each second
// while it downloads; when the reader changes, Text in images'
// Unavailable follows.
let ocrState = null, ocrTimer = 0;
function ocrSub(m) {
  const size = fmtBytes(m.size);
  if (m.downloading) return t("Downloading the model: {done} of {total}", { done: fmtBytes(m.done || 0), total: fmtBytes(m.total || m.size) });
  if (m.error) return t("The download stopped: {error}", { error: m.error });
  if (m.on) return t("Reads text in images ({size} on disk)", { size });
  if (m.system) return m.installed ? t("Off: images are read by {reader}. The model is downloaded ({size})", { reader: m.system, size }) : t("Off: images are read by {reader}. Turning it on downloads {size} once", { reader: m.system, size });
  return m.installed ? t("Off: nothing on this computer reads images. The model is downloaded ({size})", { size }) : t("Off: nothing on this computer reads images. Turning it on downloads {size} once", { size });
}
// a model for images in the picker: its size, and whether it is downloaded
const ocrOption = (x) => ({ v: x.model, name: x.name || x.model, literalName: true, note: fmtBytes(x.size) + (x.installed ? " · " + t("downloaded") : "") });
function ocrRow(s) {
  clearTimeout(ocrTimer);
  const draw = (m, fresh) => {
    if (!m?.model || !$("#redactImagesRow")) return void privacyFold("ocr", []);
    if (fresh && s.imageReader !== m.reader) {
      s.imageReader = m.reader;
      const pill = $("#redactImagesRow .static-pill");
      if (m.reader) pill?.remove();
      else if (!pill && !s.redactImagesOff) $("#redactImagesRow .val").prepend(el("span", "static-pill", t("Unavailable")));
    }
    if (!window.pmVal) return;
    const r = el("div", "row pref");
    r.id = "imageReaderRow";
    const who = el("div", "who");
    who.append(el("div", "name", t("Read images with a local model")), el("div", m.downloading || m.error || !m.on && !m.system ? "sub say" : "sub", ocrSub(m)));
    r.append(who, pmVal(m, act, { pick: true, option: ocrOption }));
    privacyFold("ocr", [r]);
    clearTimeout(ocrTimer);
    if (m.downloading) ocrTimer = setTimeout(load, 1000);
  };
  const got = (m) => { ocrState = m; draw(m, true); };
  const load = () => api("image-reader").then(got).catch(() => {});
  const act = (doing, model) => api("image-reader", { do: doing, model }).then(got).catch((e) => { statusTErr(e); load(); });
  draw(ocrState);
  // its controls are privacymodel.js's, which Find with a local model's
  // row imports too (one module, by its address)
  if (window.pmVal) load();
  else import("../../privacymodel.js").then(load, () => {});
}
{
  const draw = renderRedact;
  renderRedact = function (s, keep) {
    const f = wordFocusOf();
    const ra = document.activeElement?.matches?.(".rule-import textarea") ? document.activeElement : null;
    const rsel = ra && [ra.selectionStart, ra.selectionEnd];
    const sa = document.activeElement?.matches?.("#maskSetRow textarea") ? document.activeElement : null;
    const ssel = sa && [sa.selectionStart, sa.selectionEnd];
    wordsRedrawing = true;
    try { draw(s, keep); } finally { wordsRedrawing = false; }
    // a plugin's own rules (magpie.privacyRules): one switch a group, one
    // each kind under it, saved with the built-in kinds in redactKinds
    if (s.redactPersonal) {
      const kinds = s.redactKinds || {};
      const at = $("#redactWordsAnyCaseRow");
      const put = (r) => { if (at) at.before(r); else $("#redactList").append(r); };
      for (const g of s.privacyGroups || []) {
        const head = el("div", "row pref redact-kind");
        head.dataset.redact = g.id;
        const who = el("div", "who");
        if (g.error) {
          who.append(el("div", "name", g.name), el("div", "sub err", g.error));
          head.append(who);
          put(head);
          continue;
        }
        const on = g.categories.some((c) => kinds[c.id] ?? c.on);
        who.append(el("div", "name", g.name), el("div", "sub", g.summary || g.categories.map((c) => c.name).join(" · ")));
        const val = el("div", "val");
        val.append(segsOO(on, (v) => {
          const next = { ...kinds };
          for (const c of g.categories) next[c.id] = v;
          savePrefs({ ...keep, redactKinds: next });
        }));
        head.append(who, val);
        put(head);
        for (const c of g.categories) {
          const r = el("div", "row pref redact-kind");
          r.dataset.redact = c.id;
          const who = el("div", "who");
          who.append(el("div", "name", c.name));
          if (c.summary) who.append(el("div", "sub", c.summary));
          const val = el("div", "val");
          val.append(segsOO(kinds[c.id] ?? c.on, (v) => savePrefs({ ...keep, redactKinds: { ...kinds, [c.id]: v } })));
          r.append(who, val);
          put(r);
        }
      }
    }
    const wl = wordList("words", s.redactWords || [], t("names, codenames, hosts"), t("Masked words"), (redactWords) => savePrefs({ ...keep, redactWords }), () => prefs?.redactWords);
    const words = wordRow(t("Masked words"), t("Your own words to keep from vendors, one on each row"), wl, ...wl.tools);
    const at = $("#redactWordsAnyCaseRow");
    if (at) at.before(words); else $("#redactList").append(words);
    redactWordsHidden(words);
    const acts = $("#maskActList");
    // the Masking alert (Must2333 on X) first, with what else happens when
    // a value is found: it was on the Masking page, away from every other
    // masking setting (the scattered settings audit after netube99 on X),
    // and in Settings › Usage before that (nb5p). Gateway mode leaves it
    // out, as it does the other alerts its desktop would show
    if (acts && !gatewayMode) {
      const r = el("div", "row pref");
      r.id = "maskAlertRow";
      const who = el("div", "who");
      const sub = el("div", "sub wraps", t("A notification when masking swaps a value for the first time: its kind and how many, never the value itself"));
      // and why it wouldn't be seen, as Settings › Usage's alerts say it
      const warn = notifyWarn(s);
      if (warn) sub.append(" · ", el("span", "warn", warn));
      who.append(el("div", "name", t("Masking alert")), sub);
      const v = el("div", "val");
      v.id = "maskAlertSegs";
      v.append(segs([["off", t("Off")], ["on", t("On")]], s.maskAlert ? "on" : "off", (x) => savePrefs({ ...keep, maskAlert: x === "on" })));
      r.append(who, v);
      acts.prepend(r);
    }
    if (acts) {
      const al = wordList("allow", s.redactAllow || [], t("ops@company.com, build-01"), t("Never mask"), (allow) => writingPrefs(api("settings/redact-allow", { allow }))
        .then((ns) => { prefs = ns; renderSettings(); status(t("Saved"), "ok", 1500); })
        .catch(settingsErr), () => prefs?.redactAllow);
      acts.append(wordRow(t("Never mask"), t("Values that always go as written, each whole and in any case, one on each row: a team address, a test key"), al, ...al.tools));
    }
    ruleBulk(s, rsel);
    const live = maskMasterRow(s, keep);
    if (live) redactRouteRow(s);
    unmaskedRow(s);
    if (live) projectsRow(s);
    wordFocusBack(f);
    maskSetRow(s, ssel);
    // after the rules in how a value is found, waiting with them while
    // nothing is masked
    const find = $("#findList");
    const finds = live && (s.redact || s.redactPersonal);
    // the local model's rows go with it (privacyModelRow draws none then)
    if (!finds) privacyFold("pm", []);
    newGroupsRow(s, keep, live);
    if (find) imageRows(find, s, keep, finds ? "" : t("Turn on Mask secrets or Mask personal data first"));
  };
}

// projectsRow: the project folders whose requests go as written while the
// rest is masked (#10565), under Never mask: None or their names, and
// unfolded each folder with its ×, and the ways to add one. The system's
// folder picker, or in a browser, which has none, the folder's path typed;
// and the Library's projects, read as the row unfolds.
let projectsOpen = false, projectsLib = null;
function projectsRow(s) {
  const list = s.unmaskedProjects || [];
  const r = el("div", "row pref word-rows"), who = el("div", "who"), val = el("div", "val"), box = el("div", "word-list");
  r.id = "unmaskedProjectsRow";
  who.append(el("div", "name", t("Projects not masked")), el("div", "sub", t("Vendors get these projects' text as it is")));
  const names = list.map(baseName).join(", ");
  const fold = el("button", "text word-fold");
  fold.type = "button";
  fold.setAttribute("aria-label", t("Projects not masked") + ": " + (names || t("None")));
  fold.append(el("span", "", names || t("None")), svg(CHEV, 11, 1.6));
  val.append(fold);
  box.dataset.list = "projects";
  const save = (body, typed) => writingPrefs(api("settings/unmasked-projects", body))
    .then((ns) => { if (typed) typed.value = ""; prefs = ns; renderSettings(); status(t("Saved"), "ok", 1500); })
    // a path turned away stays in its box
    .catch((e) => {
      const gone = /^there is no folder (.+) on this computer$/s.exec(e.message), part = /^(.+) isn't a whole path: /s.exec(e.message);
      status(gone ? t("There is no folder {dir} on this computer", { dir: gone[1] })
        : part ? t("{dir} isn't a whole path: give the folder's path from the top of its drive", { dir: part[1] })
        : t(e.message.replace(/^(a whole drive|your home folder) /, (w) => w[0].toUpperCase() + w.slice(1))), "err");
    });
  for (const dir of list) {
    const line = el("div", "word-line"), x = el("button", "text danger word-x", "×");
    x.type = "button";
    x.title = t("Remove {word}", { word: dir });
    x.setAttribute("aria-label", x.title);
    x.onclick = () => save({ remove: dir });
    line.append(el("span", "project-dir", dir), x);
    box.append(line);
  }
  const line = el("div", "word-line word-new");
  const button = (name, go) => {
    const b = el("button", "text", name);
    b.type = "button";
    b.onclick = () => go(b);
    line.append(b);
    return b;
  };
  if (web) {
    const i = input("", "~/code/app");
    i.className = "words word-add";
    i.setAttribute("aria-label", t("Projects not masked"));
    const add = () => { if (i.value.trim()) save({ add: i.value.trim() }, i); };
    i.onkeydown = (e) => {
      e.stopPropagation();
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") add();
      else if (e.key === "Escape") { i.value = ""; i.blur(); }
    };
    line.append(i);
    button(t("Add"), add);
  } else {
    button(t("Choose a folder…"), () => api("library/projects/choose", {}).then(({ dir }) => dir && save({ add: dir }), statusTErr));
  }
  box.append(line);
  const fromLibrary = () => {
    const more = projectsLib.filter((p) => !p.missing && !list.includes(p.dir));
    if (more.length) button(t("From the Library…"), (b) => openProtoMenu(b, more.map((p) => ({ v: p.dir, name: p.name || baseName(p.dir), literalName: true, note: p.dir })), null, (dir) => save({ add: dir }), "Library")).classList.add("project-lib");
  };
  const draw = () => {
    r.classList.toggle("folded", !projectsOpen);
    box.hidden = !projectsOpen;
    fold.setAttribute("aria-expanded", String(projectsOpen));
    if (!projectsOpen || featuresOff.has("library")) return;
    if (projectsLib) return fromLibrary();
    api("library?glance=1").then((l) => {
      projectsLib = l.projects || [];
      if (r.isConnected && projectsOpen && !line.querySelector(".project-lib")) fromLibrary();
    }, () => {});
  };
  fold.onclick = () => {
    projectsOpen = !projectsOpen;
    projectsLib = null;
    line.querySelectorAll(".project-lib").forEach((b) => b.remove());
    draw();
  };
  r.append(who, val, box);
  draw();
  $("#maskActList").append(r);
}

// newGroupsRow: how a routing group starts masked as it is made (bxgz233
// on X, whose groups change often), in the group editor's own words. It
// changes no group there is, so few set it: under Advanced. Out of sight
// while nothing is masked or routing groups are off in Plugins › Built-in.
function newGroupsRow(s, keep, live) {
  if (!live || featuresOff.has("groups")) return void privacyFold("groups", []);
  const r = el("div", "row pref new-groups-row");
  r.id = "redactNewGroupsRow";
  const who = el("div", "who"), val = el("div", "val");
  who.append(el("div", "name", t("New routing groups")));
  val.append(segs([["", t("Follow providers")], ["on", t("Always masked")]], s.redactNewGroups ? "on" : "", (v) => savePrefs({ ...keep, redactNewGroups: v === "on" })));
  r.append(who, val);
  privacyFold("groups", [r], !!s.redactNewGroups);
}

// maskMasterRow: masking's one switch, first on the page (hgk0x on X: the
// masking page's Turn off sent them here, and nothing here said whether
// masking as a whole was off). Off (maskingOff) masks nothing, the user's
// own words neither, and keeps every choice under it, which applies again
// once it is on (masking.Live); on with nothing chosen, it masks secrets.
// It reads on as the masker is: a choice made, masking not turned off.
// Turned off, the choices under it wait out of sight; with nothing chosen
// they stay, to choose from. It returns whether masking is on.
function maskMasterRow(s, keep) {
  const list = $("#maskMasterList");
  const chosen = !!(s.redact || s.redactPersonal || s.redactWords?.length);
  const live = !s.maskingOff && chosen;
  // off in Plugins › Built-in, its own row (featOff) says so in its place
  const drawn = !!list && s.builtins?.find((f) => f.id === "redact")?.on !== false;
  for (const id of ["findList", "redactList", "maskActList", "maskTryList"]) {
    const l = $("#" + id), h = l?.previousElementSibling;
    if (!l) continue;
    l.hidden = drawn && !!s.maskingOff;
    if (h?.classList.contains("row-head")) h.hidden = l.hidden;
  }
  if (!drawn) return live;
  const r = el("div", "row pref");
  r.id = "maskMasterRow";
  const who = el("div", "who");
  who.append(el("div", "name", t("Masking")));
  if (!live) who.append(el("div", "sub", t(s.redactWords?.length ? "Requests go to vendors as they are, your masked words too" : "Requests go to vendors as they are")));
  const val = el("div", "val");
  val.append(segs([["off", t("Off")], ["on", t("On")]], live ? "on" : "off", (v) => {
    if (v === "off") return savePrefs({ ...keep, maskingOff: true });
    if (s.redactPersonal) window.hideAccounts?.set(true, true);
    savePrefs({ ...keep, maskingOff: false, ...(chosen ? {} : { redact: true }) });
  }));
  r.append(who, val);
  list.prepend(r);
  return live;
}

// Plugins › Built-in › Masking's own line (featGo): on, with nothing
// chosen to mask or masking turned off in Settings, it says so beside the way to Settings › Privacy & Security, where
// what to mask is chosen (the scattered settings audit after netube99 on X)
featWho.redact = (line, f) => {
  if (!f.on) return;
  // Settings' own read: /api/state's has no masking fields
  const say = () => {
    const s = prefs;
    if (s && (s.maskingOff || !(s.redact || s.redactPersonal || s.redactWords?.length))) line.prepend(el("span", "warn", t(s.maskingOff ? "Masking is off: requests go to vendors as they are" : "Nothing is masked yet")), line.childNodes.length ? " · " : "");
  };
  if (prefs) say(); else loadPrefs().then(say, () => {});
};

// pmModelOption is a local model in privacymodel.js's pmPick menu: a built-in one
// with what it is, its size and whether it is downloaded; a plugin's
// (pii/external.go) by the name its options give, its files the user's.
function pmModelOption(x) {
  const [name, about] = PM_MODELS[x.model] || [x.model];
  let note = "";
  if (x.managedWeights === false) note = x.installed ? "" : t("Not available: its plugin is off, or its files are gone");
  else if (!x.supported && !x.installed) note = t("Not available on this system yet");
  else note = t(about || "") + " · " + fmtBytes(x.size) + (x.installed ? " · " + t("downloaded") : "");
  return { v: x.model, name: x.name || name, literalName: true, note };
}
