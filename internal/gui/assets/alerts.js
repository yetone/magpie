// Settings' usage alerts. app.js imports this when Settings is drawn, so
// it weighs nothing on the core.

// renderAlerts draws the usage alerts (#368): a notification when a window
// that routing counts reaches the share set, or a balance falls to the
// amount set, each once; Off, or the number in a field beside On.
window.renderAlerts = function renderAlerts(s, keep) {
  const problem = notifyWarn(s);
  const sub = (id, what) => {
    const box = $(id);
    box.textContent = what;
    box.title = what;
    // the problem said whole, the line let wrap for it
    box.classList.toggle("wraps", !!problem);
    if (problem) box.append(" · ", el("span", "warn", problem));
  };
  sub("#usageAlertSub", t("A notification when a 5-hour, weekly or monthly window reaches this share used, once each time it runs"));
  sub("#balanceAlertSub", t("A notification when a balance falls to this amount, in its own currency or credits, once until it is topped up"));
  sub("#resetReminderSub", t("A notification this long before a weekly or monthly window renews with under 85% of it used, or before unused resets expire"));
  const field = (box, value, label, unit, ok, save) => {
    box.replaceChildren();
    if (value) {
      const i = input(String(value), "", "number");
      i.className = "at num";
      i.inputMode = "decimal";
      i.setAttribute("aria-label", label);
      blurOnEnter(i);
      i.onchange = () => {
        const n = Number(i.value);
        if (!ok(n)) { i.value = String(value); return; }
        if (n !== value) save(n);
      };
      box.append(i);
      if (unit) box.append(el("span", "unit", unit));
    }
    return box;
  };
  field($("#usageAlertSegs"), s.usageAlert || 0, t("Share used"), "%", (n) => Number.isInteger(n) && n >= 1 && n <= 100,
    (n) => savePrefs({ ...keep, usageAlert: n }))
    .append(segs([["off", t("Off")], ["on", t("On")]], s.usageAlert ? "on" : "off", (v) => savePrefs({ ...keep, usageAlert: v === "on" ? s.usageAlert || 80 : 0 })));
  field($("#balanceAlertSegs"), s.balanceAlert || 0, t("Amount"), "", (n) => Number.isFinite(n) && n > 0,
    (n) => savePrefs({ ...keep, balanceAlert: n }))
    .append(segs([["off", t("Off")], ["on", t("On")]], s.balanceAlert ? "on" : "off", (v) => savePrefs({ ...keep, balanceAlert: v === "on" ? s.balanceAlert || 5 : 0 })));
  // the reset reminder (#720): Off, or how many hours before
  const hours = [12, 24, 48];
  const r = s.resetReminder || 0;
  const opts = [["0", t("Off")], ...hours.map((h) => [String(h), t("{n} h before", { n: h })])];
  if (r && !hours.includes(r)) opts.push([String(r), t("{n} h before", { n: r })]);
  $("#resetReminderSegs").replaceChildren(segs(opts, String(r), (v) => savePrefs({ ...keep, resetReminder: Number(v) })));
  // a daily check-in magpie couldn't make (join_xin on X): on unless turned off
  sub("#checkinAlertSub", t("A notification when an account's automatic check-in keeps failing or needs you to do something"));
  $("#checkinAlertSegs").replaceChildren(segs([["off", t("Off")], ["on", t("On")]], s.checkinAlertOff ? "off" : "on", (v) => savePrefs({ ...keep, checkinAlertOff: v === "off" })));
  // a long task done (itieniu on X): Off, or how long a turn ran, in seconds
  sub("#turnDoneSub", t("A notification when Claude Code, Codex, OpenCode or another agent going through magpie finishes a task that ran at least this long"));
  const mins = [1, 3, 10];
  const d = s.turnDoneAlert || 0;
  const turnOpts = [["0", t("Off")], ...mins.map((m) => [String(m * 60), t("{n} min", { n: m })])];
  if (d && !mins.some((m) => m * 60 === d)) turnOpts.push([String(d), d % 60 ? t("{n} s", { n: d }) : t("{n} min", { n: d / 60 })]);
  $("#turnDoneSegs").replaceChildren(segs(turnOpts, String(d), (v) => savePrefs({ ...keep, turnDoneAlert: Number(v) })));
  modDraw("barkPaint", () => import("./bark.js"), () => barkPaint(prefs || s), statusErr);
}
