// Codex's auto-use rows, in its provider's editor (PROV_PREFS): each ChatGPT account's switches
// and, under them, how early a reset about to expire is used. app.js
// imports this when renderSettings draws them (renderAutoResetOwn), so it weighs
// nothing on the core. Each ChatGPT account's own warm-up time is drawn here too
// (warmAtOwnPaint), and the daily warm-up rows (renderWarmAt), moved out of
// app.js for its budget.

// renderAutoResetOwn lists each ChatGPT account under
// "Codex: auto-use resets", with its switch, the same say as on the
// account's card (settings' codexAutoReset, the CLI's quota auto-reset).
// Avalon on Discord: it was only on the accounts' cards, not in the
// window's Settings. The row shows while a Codex account is there
// (codexUsers): one removed has no row, its switch still saved or not.

// each account's rows folded under their count over eight (acctfind.js)
import "./acctfind.js";

// nextWarmTime: the time a daily warm-up's + adds, 5 hours after the last
window.nextWarmTime = function (ats) {
  const [h, m] = (ats[ats.length - 1] || "06:00").split(":").map(Number);
  const pad = (n) => String(n).padStart(2, "0");
  let at = pad((h + 5) % 24) + ":" + pad(m);
  for (let i = 0; ats.includes(at) && i < 24; i++) at = pad(i) + ":00";
  return at;
};

// renderWarmAt draws a daily warm-up's row for app.js's renderSettings
// (modDraw): Off, or its times of day (#1260), On at 06:00, + a time a
// window after the last, × one away; save gets the list
window.renderWarmAt = function (box, sub, ats, onReset, via, save) {
  // the purpose on the line; the fine print, too long for it, in the
  // title: what is left be, and how it goes with the warm-up on reset
  const what = ats.length > 1 ? t("Starts each account's 5-hour window at each of these times every day")
    : t("Starts each account's 5-hour window at this time every day");
  sub.textContent = what;
  sub.title = [what, t("06:00 gives three by 21:00."), via, t("One tiny request, sent only to an account whose 5-hour window isn't running then."),
    t("A computer asleep then sends it on waking, up to an hour late; later than that, the day is left be."),
    onReset === "all" ? t("With Weekly and 5-hour on, a window that would still be running then isn't started on its reset: the windows follow one another from this time.") : ""].filter(Boolean).join("\n");
  box.replaceChildren();
  box.classList.toggle("times", ats.length > 0);
  // the times wrap in a group of their own, + and Off/On kept beside its
  // first line: a time added or taken away never moves the button pressed
  const list = el("span", "warm-times");
  ats.forEach((at, n) => {
    const one = el("span", "warm-time");
    const i = input(at, "06:00", "time");
    i.className = "at";
    i.setAttribute("aria-label", t("Time of day"));
    blurOnEnter(i);
    i.onchange = () => { if (i.value && i.value !== at) save(ats.map((a, k) => (k === n ? i.value : a))); };
    one.append(i);
    if (ats.length > 1) {
      const rm = el("button", "text quiet warm-rm", "×");
      rm.title = t("Remove {at}", { at });
      rm.setAttribute("aria-label", rm.title);
      rm.onclick = () => save(ats.filter((_, k) => k !== n));
      one.append(rm);
    }
    list.append(one);
  });
  if (ats.length) {
    const add = el("button", "text warm-add", "+");
    add.title = t("Add a time");
    add.setAttribute("aria-label", add.title);
    add.onclick = () => save([...ats, nextWarmTime(ats)]);
    box.append(list, add);
  }
  box.append(segs([["off", t("Off")], ["on", t("On")]], ats.length ? "on" : "off", (v) => save(v === "on" ? (ats.length ? ats : ["06:00"]) : [])));
};

// renderWarmQuiet draws, under a warm-up on reset that is on, the hours it
// starts nothing in (fysly on X: a five-hour window started at three in the
// morning is over by eight): Off, or from when to when, On at 01:00 to 06:00
window.renderWarmQuiet = function (s) {
  for (const [id, key, on] of [["warmQuiet", "codexWarmQuiet", s.codexWarmup], ["claudeWarmQuiet", "claudeWarmQuiet", s.claudeWarmup]]) {
    const row = $(`#${id}Row`), box = row.lastElementChild;
    const span = s[key] || "", ends = span ? span.split("-") : [];
    const save = (v) => savePrefs({}, { [key]: v });
    row.hidden = !on;
    box.replaceChildren();
    box.classList.toggle("times", !!span);
    if (span) {
      const list = el("span", "warm-times"), pair = el("span", "warm-time span");
      ends.forEach((at, n) => {
        const i = input(at, at, "time");
        i.className = "at";
        i.setAttribute("aria-label", t(n ? "to" : "from"));
        blurOnEnter(i);
        i.onchange = () => {
          // the hours can't end when they begin: the field goes back
          if (!i.value || i.value === ends[1 - n]) i.value = at;
          else if (i.value !== at) save((n ? [ends[0], i.value] : [i.value, ends[1]]).join("-"));
        };
        if (n) pair.append(el("span", "to", "–"));
        pair.append(i);
      });
      list.append(pair);
      box.append(list);
    }
    box.append(segs([["off", t("Off")], ["on", t("On")]], span ? "on" : "off", (v) => save(v === "on" ? span || "01:00-06:00" : "")));
  }
};

window.autoResetOwnPaint = function (s) {
  warmAtOwnPaint(s);
  const head = $("#codexAutoResetRow");
  const list = head.parentElement;
  list.querySelectorAll(".ar-own, .acct-fold").forEach((r) => r.remove());
  const on = s.codexAutoReset || [];
  // the accounts there are, not the ones a switch was saved for: an
  // account removed before its switch went with it (provider's
  // forgetCodexAccountSettings) stayed listed for good (visamzh on X)
  const users = [...(s.codexUsers || [])];
  head.hidden = !users.length;
  // each account's resets, read as the providers' editor reads them,
  // with Use beside them (husky_bobo on X looked for it here)
  const held = users.length ? loginUsageOf("codex") : null;
  if (users.some((user) => !Object.keys(held || {}).some((u) => u.toLowerCase() === user.toLowerCase()))) loginUsage.codex?.loading?.then(() => { if (!head.hidden && loginUsage.codex?.data) autoResetOwnPaint(prefs || s); });
  let after = head;
  for (const user of users) {
    const r = el("div", "row pref ar-own");
    r.dataset.user = user;
    const who = el("div", "who");
    const shown = shownOf(provOfAgent("codex"), user), name = shownEl("div", "name", shown);
    name.title = user;
    who.append(name);
    const q = held && Object.entries(held).find(([u]) => u.toLowerCase() === user.toLowerCase())?.[1];
    if (q?.resets?.count && !q.error && !q.resets.byWindow) {
      const qu = { ...q, provider: "codex", user };
      const sub = el("div", "sub ar-own-resets");
      const use = el("button", "text", t("Use a reset"));
      use.title = resetUseTitle(qu);
      use.setAttribute("aria-haspopup", "dialog");
      use.onclick = (e) => { e.stopPropagation(); askReset(qu); };
      sub.append(resetsWords(qu.resets, qu), " ", use);
      who.append(sub);
    }
    // each of the two times its own Off/On (#2078)
    const was = on.includes(user.toLowerCase()) ? autoResetWhenOf(s.codexAutoResetOnly?.[user.toLowerCase()]) : { week: false, expiring: false };
    const cases = el("div", "ar-own-cases");
    for (const c of AUTO_RESET_CASES) {
      const line = el("div", "ar-own-case");
      line.dataset.case = c.id;
      const say = el("span", "ar-own-say", t(c.say));
      say.title = t(was[c.id] ? c.on : c.off, resetLeadVars());
      const pick = segs([["off", t("Off")], ["on", t("On")]], was[c.id] ? "on" : "off", async (v) => {
        try {
          prefs = await writingPrefs(api("settings/codex-auto-reset", { user, on: v === "on", when: c.id }));
          if (state) state.settings = prefs;
          const now = (prefs.codexAutoReset || []).includes(user.toLowerCase()) ? autoResetWhenOf(prefs.codexAutoResetOnly?.[user.toLowerCase()]) : { week: false, expiring: false };
          status(autoResetStatus(shown.text, now), "ok");
          renderSettings();
          if (quotas) renderQuotas(); // the account's card says the same
        } catch (e) {
          statusTErr(e);
          renderSettings();
        }
      });
      pick.setAttribute("aria-label", t("Auto-use resets") + " · " + t(c.say) + " · " + shown.text);
      line.append(say, pick);
      cases.append(line);
    }
    r.append(who, cases);
    after.after(r);
    after = r;
  }
  acctFoldRows([...list.querySelectorAll(".ar-own")], "codexReset");
  renderResetLead(s, head.hidden);
  renderResetDays(s, head.hidden);
  renderResetWait(s, head.hidden);
};

// renderResetWait: how near its renewal a used-up week is waited for
// instead of using a reset (settings/codex-reset-wait; Steve055s on X),
// for every account; Off, the default, never waits. A pick from the app's
// menu; a value set outside the choices (the CLI) is shown and kept.
const RESET_WAITS = [0, 3, 6, 12, 24, 48, 72];
function renderResetWait(s, hidden) {
  const row = $("#codexResetWaitRow");
  if (!row) return;
  row.hidden = hidden;
  const cur = s.codexResetWait || 0;
  const waits = RESET_WAITS.includes(cur) ? RESET_WAITS : [...RESET_WAITS, cur].sort((a, b) => a - b);
  const name = (h) => h ? t("Within {lead}", { lead: resetLeadWords(h * 60) }) : t("Off");
  const b = el("button", "sess-pick reset-wait");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-label", t("Wait for a week about to renew") + ": " + name(cur));
  // every choice in one cell, the current one seen, as the lead's button
  const say = el("span", "rl-say");
  for (const h of waits) {
    const w = el("span", h === cur ? "on" : "", name(h));
    if (h !== cur) w.setAttribute("aria-hidden", "true");
    say.append(w);
  }
  b.append(say, svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = waits.map((h) => ({ v: String(h), name: name(h), note: h ? "" : "Default", literalName: true }));
    openProtoMenu(b, opts, String(cur), (v) => set(Number(v)), "Wait for a week about to renew", "sess-menu", "right");
  };
  const set = async (h) => {
    if (h === cur) return renderSettings();
    try {
      prefs = await writingPrefs(api("settings/codex-reset-wait", { hours: h }));
      if (state) state.settings = prefs;
      renderSettings();
      if (quotas) renderQuotas(); // the cards' words say it too
    } catch (err) {
      statusTErr(err);
      renderSettings();
    }
  };
  $("#codexResetWaitPick").replaceChildren(b);
}

// renderResetDays: the days a reset may have left before it expires to be
// used by itself, from and to, for every account (settings/codex-reset-days;
// shangyuan0818 on X). Empty is no bound; both empty, every one, the
// default. Enter or leaving the two saves, Escape puts a field back.
const RESET_DAYS_MOST = 365;
// RESET_LEADS: the lead's choices in minutes, 3 to 1440 as the gateway takes it
const RESET_LEADS = [3, 5, 10, 15, 30, 60, 120, 180, 360, 720, 1440];
function renderResetDays(s, hidden) {
  const row = $("#codexResetDaysRow");
  if (!row) return;
  row.hidden = hidden;
  const pick = $("#codexResetDaysPick");
  // a redraw leaves a field being typed in
  if (pick.contains(document.activeElement)) return;
  const was = [s.codexResetDaysLeast || 0, s.codexResetDaysMost || 0];
  const box = el("div", "reset-days");
  const fields = ["At least", "At most"].map((name, n) => {
    const i = input(was[n] ? String(was[n]) : "", n ? "∞" : "0");
    i.className = "words compact-num";
    i.inputMode = "numeric";
    i.setAttribute("aria-label", t(name) + " · " + t("days left"));
    i.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Escape") i.value = was[n] ? String(was[n]) : "";
      if (e.key === "Enter" || e.key === "Escape") i.blur();
    };
    // saved as the pair is left, not as the first is: from 3–7 to 10–20
    // is never 10–7 on the way
    i.onblur = () => setTimeout(() => box.contains(document.activeElement) || save());
    return i;
  });
  box.append(fields[0], el("span", "", "–"), fields[1], el("span", "", t("days left")));
  pick.replaceChildren(box);
  async function save() {
    const [least, most] = fields.map((i) => i.value.trim()).map((v) => (/^\d+$/.test(v) ? Number(v) : v ? NaN : 0));
    if (!(least <= RESET_DAYS_MOST && most <= RESET_DAYS_MOST) || most && least > most) {
      status(t("Days are whole numbers from 0 to 365, the first no more than the second"), "err");
      return renderSettings();
    }
    if (least === was[0] && most === was[1]) return;
    try {
      prefs = await writingPrefs(api("settings/codex-reset-days", { least, most }));
      if (state) state.settings = prefs;
      renderSettings();
      if (quotas) renderQuotas(); // the cards' words say it too
    } catch (err) {
      statusTErr(err);
      renderSettings();
    }
  }
}

// renderResetLead: how long before a reset about to run out unused it is
// used, under the accounts' switches, one for them all; a pick from the
// app's menu (settings/codex-reset-lead). A value set outside the choices
// (Custom…, or the CLI) is shown and kept (shangyuan0818 on Discord).
function renderResetLead(s, hidden) {
  const row = $("#codexResetLeadRow");
  if (!row) return;
  row.hidden = hidden;
  // a redraw leaves Custom…'s field being typed in
  const own = $("#codexResetLeadPick .reset-lead-own");
  if (own && !own.dataset.done) return;
  const cur = resetLeadMinutes(s);
  const leads = RESET_LEADS.includes(cur) ? RESET_LEADS : [...RESET_LEADS, cur].sort((a, b) => a - b);
  const name = (m) => t("{lead} before", { lead: resetLeadWords(m) });
  const b = el("button", "sess-pick reset-lead");
  b.type = "button";
  b.setAttribute("aria-haspopup", "menu");
  b.setAttribute("aria-label", t("How early before one expires") + ": " + name(cur));
  // every choice in one cell, the current one seen: the button is as wide
  // as the widest, so a pick doesn't rewrap the row and move the page
  const say = el("span", "rl-say");
  for (const m of leads) {
    const w = el("span", m === cur ? "on" : "", name(m));
    if (m !== cur) w.setAttribute("aria-hidden", "true");
    say.append(w);
  }
  b.append(say, svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    const opts = leads.map((m) => ({ v: String(m), name: name(m), note: m === 30 ? "Default" : "", literalName: true }));
    openProtoMenu(b, [...opts, { v: "\x01", name: "Custom…" }], String(cur), (v) => v === "\x01" ? resetLeadOwn(b, cur, set) : set(Number(v)), "Used before it expires", "sess-menu", "right");
  };
  const set = async (m) => {
    if (m === cur) return renderSettings();
    try {
      prefs = await writingPrefs(api("settings/codex-reset-lead", { minutes: m }));
      if (state) state.settings = prefs;
      renderSettings();
      if (quotas) renderQuotas(); // the cards' titles say it too
    } catch (err) {
      statusTErr(err);
      renderSettings();
    }
  };
  $("#codexResetLeadPick").replaceChildren(b);
}

// resetLeadOwn: Custom…'s field of minutes in the button's place; Enter or
// leaving saves, Escape doesn't, one out of range is said, not written.
function resetLeadOwn(b, cur, set) {
  const least = RESET_LEADS[0], most = RESET_LEADS.at(-1);
  const i = input(String(cur), least + "–" + most);
  i.className = "words compact-num reset-lead-own";
  i.inputMode = "numeric";
  i.setAttribute("aria-label", t("Minutes"));
  let done = false;
  const finish = (save) => {
    if (done) return;
    done = true;
    i.dataset.done = "1";
    const v = i.value.trim(), m = /^\d+$/.test(v) ? Number(v) : NaN;
    if (!save || !v) return renderSettings();
    if (!(m >= least && m <= most)) {
      status(t("Minutes is a whole number from 3 to 1440"), "err");
      return renderSettings();
    }
    set(m);
  };
  i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") finish(true); else if (e.key === "Escape") finish(false); };
  i.onblur = () => finish(true);
  // in the button's box: the row doesn't rewrap and move the page
  i.style.width = b.offsetWidth + "px";
  i.style.height = b.offsetHeight + "px";
  b.replaceWith(i);
  i.focus(NO_SCROLL);
}

// warmAtOwnPaint: each ChatGPT account's own daily time (#957,
// codexWarmAtOf), and each Claude account's (claudeWarmAtOf; DD on
// Discord, several setup-token accounts to start one after another),
// shown with two accounts or one with its own; only the accounts there
// are (codexUsers, claudeUsers), never one removed whose time is still
// saved (visamzh on X)
function warmAtOwnPaint(s) {
  warmAtOwnFor(s, "codex", "#codexWarmList", "#warmNowRow");
  warmAtOwnFor(s, "claude", "#claudeWarmList", "#claudeWarmNowRow");
}

function warmAtOwnFor(s, agent, listSel, lastSel) {
  const list = $(listSel), last = $(lastSel);
  if (!list || !last) return;
  list.querySelectorAll(".warm-own, .acct-fold").forEach((r) => r.remove());
  const own = s[agent + "WarmAtOf"] || {};
  const users = [...(s[agent + "Users"] || [])];
  const allAt = s[agent + "WarmAt"], allAts = s[agent + "WarmAts"];
  if (users.length < 2 && !users.some((u) => Object.hasOwn(own, u.toLowerCase()))) return;
  const save = async (user, at) => {
    try {
      prefs = await writingPrefs(api(`settings/${agent}-warm-at`, { user, at, zone: Intl.DateTimeFormat().resolvedOptions().timeZone }));
      if (state) state.settings = prefs;
      renderSettings();
    } catch (e) {
      statusTErr(e);
      renderSettings();
    }
  };
  for (const user of users) {
    const at = own[user.toLowerCase()];
    const mode = at === undefined ? "same" : at === "off" ? "off" : "own";
    const r = el("div", "row pref warm-own");
    r.dataset.user = user;
    const who = el("div", "who");
    const shown = shownOf(provOfAgent(agent), user), name = shownEl("div", "name", shown);
    name.title = user;
    const sub = el("div", "sub", mode === "own" ? t("Its own time each day")
      : mode === "off" ? t("Not started at a time of day")
      : allAt ? t("Same as above, {at}", { at: warmTimes(allAts, allAt).join(", ") }) : t("Same as above, off"));
    sub.title = t("Give accounts different times and one window starts as another runs out.");
    who.append(name, sub);
    const box = el("div", "warm-at");
    if (mode === "own") {
      const i = input(at, "06:00", "time");
      i.className = "at";
      i.setAttribute("aria-label", t("{who}'s time of day", { who: shown.text }));
      blurOnEnter(i);
      i.onchange = () => { if (i.value && i.value !== at) save(user, i.value); };
      box.append(i);
    }
    box.append(segs([["off", t("Off")], ["same", t("Same")], ["own", t("Own")]], mode, (v) =>
      save(user, v === "same" ? "" : v === "off" ? "off" : allAt || "06:00")));
    r.append(who, box);
    last.before(r); // Warm up now stays last
  }
  acctFoldRows([...list.querySelectorAll(".warm-own")], agent + "Warm");
}
