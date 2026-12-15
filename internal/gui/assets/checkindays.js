// The week on a Usage card's check-in line (Jiabubu on Discord: with a
// late check-in time, nothing said whether yesterday's and the day
// before's check-in had gone through). A dot a day, the oldest left and
// today last, from the account's record and the days it keeps before
// (provider.CheckinPast): checked in, failed, an answer that wasn't
// either, or not tried. Each dot's tooltip says its day; a click folds
// out the days before today, newest first, each with its reason. app.js
// imports this when a check-in line has a day before today, so it weighs
// nothing on the core.

// the lines folded out, by account, kept open across the Usage page's
// redraws
const ciDaysOpen = new Set();

// ciDayKind is a day's dot: ok, bad, wait, "" for an answer that is
// neither (no event, not eligible, a captcha, the vendor's app only), none
// for a day not tried
const ciDayKind = (p) => !p ? "none"
  : p.outcome === "claimed" || p.outcome === "done" ? "ok"
  : p.outcome === "action_required" ? "wait"
  : ["inactive", "ineligible", "captcha", "own-app"].includes(p.outcome) ? ""
  : "bad";

function ciDaySaid(p) {
  if (!p) return t("Not tried");
  const said = {
    claimed: "Checked in", done: "Checked in", failed: "Check-in failed", inactive: "No check-in event",
    ineligible: "Not eligible for the daily check-in", captcha: "Asks for a captcha",
    action_required: "Needs your action", "own-app": "Its own app only",
  }[p.outcome] || "Check-in failed";
  return [t(said) + (ciDayKind(p) === "ok" && p.credit ? " +" + p.credit : ""), p.msg?.trim()].filter(Boolean).join(" · ");
}

// a Beijing day (2006-01-02) n days before day, and how it reads here
const ciDayBefore = (day, n) => new Date(Date.parse(day + "T00:00:00Z") - n * 864e5).toISOString().slice(0, 10);
const ciDayName = (day) => new Date(day + "T00:00:00Z").toLocaleDateString(intlLang(), { month: "short", day: "numeric", timeZone: "UTC" });

window.checkinDays = function checkinDays(row, say, q, kind, today) {
  const r = q.checkin;
  // the line's words were taken out (the table's vendor row): no week
  if (!r || say.parentNode !== row || row.querySelector(".ci-days")) return;
  const known = new Map((r.past || []).map((p) => [p.day, p]));
  if (r.day && r.day < today) known.set(r.day, r);
  const oldest = [...known.keys()].sort()[0];
  const days = [];
  for (let n = 6; n >= 1; n--) {
    const d = ciDayBefore(today, n);
    if (oldest && d >= oldest) days.push(d);
  }
  // a record from before the week says nothing of it
  if (!days.some((d) => known.has(d))) return;
  const strip = el("button", "ci-days");
  strip.type = "button";
  strip.setAttribute("aria-label", t("Last 7 days"));
  const dot = (k, title) => {
    const i = el("i", "ci-day" + (k ? " " + k : ""));
    if (title) i.title = title;
    return i;
  };
  for (const d of days) strip.append(dot(ciDayKind(known.get(d)), ciDayName(d) + " · " + ciDaySaid(known.get(d))));
  // today's is the line's own
  const mine = r.day === today ? kind : "none";
  strip.append(dot(mine, ciDayName(today) + " · " + (say.textContent || "").trim()));
  const key = [q.checkinBy || "", q.provider || "", q.user || ""].join("|");
  let past = null;
  const show = (open) => {
    strip.setAttribute("aria-expanded", String(open));
    row.classList.toggle("ci-open", open);
    past?.remove();
    past = null;
    if (!open) return;
    past = el("div", "ci-past");
    for (const d of days.slice().reverse()) {
      const line = el("div");
      line.append(dot(ciDayKind(known.get(d))), el("span", "ci-past-day", ciDayName(d)), el("span", "", ciDaySaid(known.get(d))));
      past.append(line);
    }
    row.append(past);
  };
  strip.onclick = (e) => {
    e.stopPropagation();
    const open = !ciDaysOpen.has(key);
    if (open) ciDaysOpen.add(key);
    else ciDaysOpen.delete(key);
    show(open);
  };
  say.after(strip);
  show(ciDaysOpen.has(key));
};
