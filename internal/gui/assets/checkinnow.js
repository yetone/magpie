// Settings' Check in now for one account (xiaowu_95660: 手动签到一次):
// its row, the press and what it came to; a check-in's time rows, its
// accounts' Off/On rows, and a relay's Check in field in its editor
// (dsl_492). app.js imports this when Settings draws a vendor's check-in
// (ciRow), so it weighs nothing on the core.

// what each vendor's last press said, kept over Settings' redraws
const checkinNowSaid = {};

// ciNowFill draws Check in now into row, for vendor by's accounts: one
// account checked in once now, picked from the app menu when there are
// several, its switch and the account's left as they are; what came of it
// is said in the row.
window.ciNowFill = function (row, s, by) {
  const accts = (s.checkinAccounts || []).filter((a) => (a.by || "") === by);
  row.dataset.by = by;
  const sub = el("div", "sub");
  const who = el("div", "who");
  who.append(el("div", "name", t("Check in now")), sub);
  const box = el("div");
  row.append(who, box);
  const draw = () => {
    const said = checkinNowSaid[by];
    sub.textContent = said ? said.text : t("Checks one account in once now; the daily check-in's switches stay as they are");
    sub.classList.toggle("err", !!said?.bad);
    sub.classList.toggle("say", !!said); // what came of it: a state, kept in sight
    const b = el("button", "text ci-now-go", t(accts.length > 1 ? "Check in…" : "Check in"));
    b.type = "button";
    b.disabled = !!said?.busy;
    b.classList.toggle("busy", !!said?.busy);
    if (accts.length > 1) b.setAttribute("aria-haspopup", "menu");
    b.onclick = (e) => {
      e.stopPropagation();
      if (accts.length === 1) return send(accts[0]);
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, accts.map((a) => ({ v: a.key, name: ciName(a), note: "", literalName: true })), null,
        (k) => send(accts.find((a) => a.key === k)), "Check in which account", "sess-menu", "right");
    };
    box.replaceChildren(b);
  };
  const send = (a) => ciNowSend(a, by, (o) => { checkinNowSaid[by] = o; if (row.isConnected) draw(); });
  draw();
  row.hidden = false;
};

// ciAllFill draws into row whether the Usage page's Check in all takes
// vendor by's accounts in (#9907, wxkwxk666 on X: 参与一键签到): Off/On for
// one account; for two or more, the ones it takes, picked from the app
// menu, none leaving the vendor out whole. The daily check-in and Check
// in now still check them in.
window.ciAllFill = function (row, s, by) {
  const accts = (s.checkinAccounts || []).filter((a) => (a.by || "") === by);
  const out = (s.checkinAllOffBy || []).includes(by || "workbuddy");
  const skip = out ? accts : accts.filter((a) => (s.checkinAllOff || []).includes(a.key));
  row.dataset.by = by;
  const who = el("div", "who");
  who.append(el("div", "name", t("Take part in Check in all")), el("div", "sub",
    out || skip.length === accts.length ? t("Check in all skips it; Check in now and the daily check-in still check it in")
      : skip.length ? t("Check in all skips {who}", { who: skip.map(ciName).join(t(", ")) }) : t("Check in all on the Usage page checks it in")));
  const box = el("div");
  const save = async (off, skip) => {
    try {
      prefs = await writingPrefs(api("settings/checkin-all", { by, off, skip }));
      state.settings = prefs;
    } catch (err) {
      return statusErr(err);
    }
    if (row.isConnected) row.replaceChildren(), window.ciAllFill(row, prefs, by);
  };
  if (accts.length < 2) {
    box.append(segsOO(!out, (on) => save(!on, [])));
  } else {
    const n = accts.length - skip.length;
    const b = el("button", "text ci-all-go", n === accts.length ? t("All accounts") : n ? t("{n} of {total}", { n, total: accts.length }) : t("None"));
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, accts.map((a) => ({ v: a.key, name: ciName(a), note: "", literalName: true })), accts.filter((a) => !skip.includes(a)).map((a) => a.key),
        (picked) => save(!picked.length, picked.length ? accts.filter((a) => !picked.includes(a.key)).map((a) => a.key) : []), "Take part in Check in all", "sess-menu", "right");
    };
    box.append(b);
  }
  row.append(who, box);
  row.hidden = false;
};

// ciName: a check-in account by the name the user gave it (shownOf, app.js)
const ciName = (a) => a.name || a.user || a.key;
// ciAcctFill puts an account's own Check in now in slot, on its row in
// the provider editor (xwoffice_91592): q is its reading, which carries
// its check-in (checkinBy, checkinKey). The press is Settings' one,
// said the same way, and the row's reading is asked again after.
window.ciAcctFill = function (slot, q, agent, user) {
  const b = el("button", "text ci-acct", t("Check in now"));
  b.type = "button";
  b.title = t("Checks one account in once now; the daily check-in's switches stay as they are");
  b.onclick = (e) => {
    e.stopPropagation();
    ciNowSend({ key: q.checkinKey, user, name: agentShown(agent, user) }, q.checkinBy || "", (o) => {
      b.disabled = !!o.busy;
      b.classList.toggle("busy", !!o.busy);
      if (o.busy) return;
      if (loginUsage[agent]) loginUsage[agent].at = 0;
      loginUsageOf(agent);
    });
  };
  slot.replaceWith(b);
};

// ciNowSend checks account a of vendor by in once now and says, through
// say, how it went; no switch is changed.
window.ciNowSend = async function (a, by, say) {
  if (!a) return;
  const name = ciName(a);
  say({ busy: true, text: t("Checking in {who}…", { who: name }) });
  try {
    const r = await api("usage/checkin-account", { by, key: a.key });
    const said = checkinNowLine(r, name);
    say(said);
    status(said.text, said.bad ? "err" : "ok");
  } catch (err) {
    const text = t("Couldn't check in {who}: {why}", { who: name, why: t(err.message) });
    say({ bad: true, text });
    status(text, "err");
  }
  // the Usage cards' lines read again; Settings isn't drawn again under
  // the button just pressed, which a redraw moved at 420px
  loadQuotas();
};

// checkinNowLine is what one account's press came to: checked in now,
// already in today, not eligible or no event, its own app's, the user's
// to finish on the vendor's page (#9960), or failed,
// with the vendor's reason.
function checkinNowLine(r, who) {
  const why = r?.msg ? " · " + r.msg : "";
  switch (r?.outcome) {
    case "claimed":
    case "done":
      if (r.again) return { text: t("{user}: {name} says already checked in; magpie asks again later", { user: who, name: checkinVendorName(r) }) };
      if (r.outcome === "claimed" && r.asked) return { text: t("Checked in {who}", { who }) + (r.credit ? " +" + r.credit : "") + (r.streak ? " · " + t("{n}-day streak", { n: r.streak }) : "") };
      return { text: t("{who} was already checked in today", { who }) };
    case "ineligible":
      return { text: t("{user} is not eligible", { user: who }) + why };
    case "inactive":
      return { text: t("{user}: no check-in event now", { user: who }) + why };
    case "captcha":
      return { text: captchaSaid(r.by, r.msg, who) };
    case "action_required":
      return { text: t("{user} needs your action", { user: who }) + why };
    case "own-app":
      return { text: r.by === "trae"
        ? t("{user}: Trae CN refused this check-in (9074: too many taking part); check in in the Trae CN app", { user: who })
        : t("{user}: {name} only gives check-in credits to its own app; check in in the {name} app", { user: who, name: checkinVendorName(r) }) };
    default:
      return { bad: true, text: t("Couldn't check in {who}: {why}", { who, why: r?.msg || t("Check-in failed") }) };
  }
}

// ciAtFill draws the check-in's time of day into row (checkinAt; times_ang
// on X), one for every vendor's: Day start asks as each vendor's day starts,
// Set time at 09:00 or the time typed. Not On/Off: the check-in is its own.
window.ciAtFill = function (row, s) {
  const at = s.checkinAt || "";
  const save = (v) => savePrefs({ ...prefsKeep(s), checkinAt: v });
  const who = el("div", "who");
  const sub = el("div", "sub", at ? t("From {at} each day, for every vendor's check-in", { at }) : t("As soon as each vendor's day starts"));
  sub.title = t("A computer asleep then checks in when it wakes.");
  who.append(el("div", "name", t("Check-in time for every vendor")), sub);
  const box = el("div", "warm-at" + (at ? " times" : ""));
  if (at) {
    const i = input(at, "09:00", "time");
    i.className = "at";
    i.setAttribute("aria-label", t("Time of day"));
    blurOnEnter(i);
    i.onchange = () => { if (i.value && i.value !== at) save(i.value); };
    const one = el("span", "warm-time");
    one.append(i);
    const list = el("span", "warm-times");
    list.append(one);
    box.append(list);
  }
  box.append(segs([["off", t("Day start")], ["on", t("Set time")]], at ? "on" : "off", (v) => save(v === "on" ? at || "09:00" : "")));
  row.hidden = false;
  row.append(who, box);
};

// ciAcctRowFill draws account a's Off/On row under its vendor's Daily
// check-in (#1902, magicLaLa); redraw draws what holds it again.
window.ciAcctRowFill = function (row, a, redraw = renderSettings) {
  row.dataset.key = a.key;
  const who = el("div", "who");
  who.append(el("div", "name", ciName(a)), el("div", "sub", t(a.on ? "Checked in once a day while Daily check-in is on" : "Left out of the daily check-in")));
  const segBox = el("div");
  segBox.append(segs([["off", t("Off")], ["on", t("On")]], a.on ? "on" : "off", async (v) => {
    try {
      prefs = await writingPrefs(api("settings/checkin-account", { key: a.key, on: v === "on" }));
      state.settings = prefs;
    } catch (err) {
      status(t(err.message), "err");
    }
    redraw();
  }));
  row.append(who, segBox);
  row.hidden = false;
};

// ciOwnAtFill draws check-in by's own time of day into row (dsl_492:
// one provider's, by hand): Every vendor's follows the time above, or
// each vendor's day start; Own time asks from the time typed, in this
// computer's zone. redraw draws what holds it again.
window.ciOwnAtFill = function (row, s, by, redraw = renderSettings) {
  const at = s.checkinAtOf?.[by || "workbuddy"] || "";
  const save = async (v) => {
    try {
      prefs = await writingPrefs(api("settings/checkin-at", { by, at: v, zone: Intl.DateTimeFormat().resolvedOptions().timeZone }));
      state.settings = prefs;
    } catch (err) {
      statusErr(err);
    }
    redraw();
  };
  const who = el("div", "who");
  const sub = el("div", "sub", at ? t("From {at} each day, for this provider only", { at })
    : s.checkinAt ? t("From {at} each day, as every vendor's check-in", { at: s.checkinAt }) : t("As soon as its day starts, as every vendor's check-in"));
  sub.title = t("A computer asleep then checks in when it wakes.");
  who.append(el("div", "name", t("This provider's check-in time")), sub);
  const box = el("div", "warm-at" + (at ? " times" : ""));
  if (at) {
    const i = input(at, "09:00", "time");
    i.className = "at";
    i.setAttribute("aria-label", t("Time of day"));
    blurOnEnter(i);
    i.onchange = () => { if (i.value && i.value !== at) save(i.value); };
    const one = el("span", "warm-time");
    one.append(i);
    const list = el("span", "warm-times");
    list.append(one);
    box.append(list);
  }
  box.append(segs([["all", t("Every vendor's")], ["own", t("Own time")]], at ? "own" : "all", (v) => save(v === "own" ? at || s.checkinAt || "09:00" : "")));
  row.append(who, box);
  row.hidden = false;
};

// relayCheckinField is the Check in field of relay id's editor, under
// Advanced (dsl_492): its daily check-in on its site, with the access
// token saved for its balance, and once on, its own time, its accounts
// and Check in now. No password is kept: a site whose check-in asks for
// a captcha says so, and is checked in by hand.
window.relayCheckinField = function (id) {
  const box = el("div", "list prefs ci-relay");
  box.dataset.provider = id;
  const draw = () => {
    const s = prefs || {};
    const r = (s.checkinRelays || []).find((x) => x.id === id);
    if (!r) return box.replaceChildren();
    const by = "relay:" + id;
    const row = el("div", "row pref");
    const who = el("div", "who");
    who.append(el("div", "name", t("Daily check-in")), el("div", "sub",
      [t("Checks each account in on {name}'s site once a day, with the access token saved for its balance", { name: r.name || id }), ...ciLines(r.checkins)].filter(Boolean).join(" · ")));
    const segBox = el("div");
    segBox.append(segs([["off", t("Off")], ["on", t("On")]], r.on ? "on" : "off", async (v) => {
      try {
        prefs = await writingPrefs(api("settings/relay-checkin", { provider: id, on: v === "on" }));
        state.settings = prefs;
        loadQuotas();
      } catch (err) {
        statusErr(err);
      }
      draw();
    }));
    row.append(who, segBox);
    const accts = (s.checkinAccounts || []).filter((a) => a.by === by);
    box.replaceChildren(row, ...r.on ? [
      ciRow("ci-own-at", "ciOwnAtFill", s, by, draw),
      ...accts.length > 1 ? accts.map((a) => ciRow("ci-acct", "ciAcctRowFill", a, draw)) : [],
    ] : [], ...checkinNowRow(s, by));
  };
  // the switch and the accounts are Settings' (/api/settings), read
  // once when no page has read them yet
  if (prefs) draw();
  else loadSettings().then(draw, statusErr);
  // laid out as the editor's other check-ins and warm-ups (.prov-prefs):
  // a Settings row's picks ran past the column at 420 wide (de)
  const slot = el("div", "prov-prefs");
  slot.append(box);
  return field(t("Check in"), slot);
};

// ciLines: wbCheckinLine's, the accounts of one line said once
// (leeoswald368), for Settings' Daily check-in rows, a built-in vendor's
// and a plugin's (plugincheckins.js)
window.ciLines = function (rs) {
  const by = new Map();
  for (const r of rs || []) { const k = wbCheckinLine({ ...r, name: "", user: "\0" }); if (k) by.set(k, [...by.get(k) || [], ciWho(r)]); }
  return [...by].map(([k, us]) => k.replace("\0", us.join(t(", "))));
};

// ciWho: a check-in's account by the name the user gave it (name, set by
// the server as shownOf would), else as its vendor names it
const ciWho = (r) => r.name || r.user;
// wbCheckinLine is how an account's last WorkBuddy check-in went: today's
// (a Beijing day) with the credits and the streak, an earlier one by its day.
function wbCheckinLine(r) {
  const today = wbToday();
  if (r.day !== today) {
    return r.outcome === "claimed" || r.outcome === "done" ? t("{user} checked in {day}", { user: ciWho(r), day: r.day }) : "";
  }
  switch (r.outcome) {
    case "claimed":
    case "done":
      // maybe the vendor's day before (#3326)
      if (r.again) return t("{user}: {name} says already checked in; magpie asks again later", { user: ciWho(r), name: checkinVendorName(r) });
      return t("{user} checked in today", { user: ciWho(r) }) + (r.credit ? " +" + r.credit : "")
        + (r.streak ? ", " + t("{n}-day streak", { n: r.streak }) : "");
    case "ineligible":
    case "inactive":
      return t(r.outcome === "inactive" ? "{user}: no check-in event now" : "{user} is not eligible", { user: ciWho(r) }) + (r.msg ? " · " + r.msg : "");
    case "captcha":
      return captchaSaid(r.by, r.msg, ciWho(r));
    case "action_required":
      return t("{user} needs your action", { user: ciWho(r) }) + (r.msg ? " · " + r.msg : "");
    case "own-app":
      return r.by === "trae"
        ? t("{user}: Trae CN refused this check-in (9074: too many taking part); check in in the Trae CN app", { user: ciWho(r) })
        : t("{user}: {name} only gives check-in credits to its own app; check in in the {name} app", { user: ciWho(r), name: checkinVendorName(r) });
    default:
      return t("{user} couldn't check in, tried again later", { user: ciWho(r) });
  }
}
