// A provider's Requests in a window (CryptoSarom on X: past its number the
// next account serves, over hours rather than a minute) and its Sessions at
// once (gakiclin1 on X: its conversations held to a number, as its requests
// are), drawn in its editor's Concurrency rows after Requests per minute,
// and what a limit typed there wrong says. app.js imports this when the
// editor draws the rows, so it weighs nothing on the core;
// draft.windowRequests, windowMinutes and maxSessions are put in the draft
// with the other limits, so a Save before this has run keeps what was saved.

// windowField is the number, its time and the time's unit. The draft holds
// minutes: a whole number of hours is shown as hours, and so is none.
function windowField() {
  const UNITS = [["1", "minutes"], ["60", "hours"]];
  const saved = String(draft.windowMinutes ?? "");
  let unit = saved && +saved % 60 ? "1" : "60";
  const n = input(draft.windowRequests ?? "", t("No limit"), "number"), time = input(saved && +saved / unit, "", "number");
  n.classList.add("window-requests");
  time.classList.add("window-time");
  time.setAttribute("aria-label", t("Window"));
  for (const b of [n, time]) {
    b.min = "0";
    b.step = "1";
    b.inputMode = "numeric";
  }
  n.max = "10000";
  n.oninput = () => { draft.windowRequests = n.value; };
  const pick = el("button", "sess-pick window-unit");
  pick.type = "button";
  menuOpener(pick);
  const name = () => t(UNITS.find(([v]) => v === unit)[1]);
  pick.replaceChildren(el("span", "", name()), svg(CHEV, 11, 1.6));
  // one that isn't a whole number stays as typed, for Save to refuse
  const put = () => {
    time.max = String(10080 / unit);
    draft.windowMinutes = /^\d+$/.test(time.value) ? String(time.value * unit) : time.value;
  };
  time.max = String(10080 / unit);
  time.oninput = put;
  pick.onclick = (e) => {
    e.stopPropagation();
    if (pick.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(pick, UNITS.map(([v, name]) => ({ v, name, note: "" })), unit, (v) => {
      unit = v;
      pick.firstChild.textContent = name();
      put();
    }, "Window", "sess-menu");
  };
  const row = el("div", "window-limit");
  row.append(n, el("span", "", t("in")), time, pick);
  return field(t("Requests in a window"), row);
}

window.sessionsField = function sessionsField() {
  const b = input(draft.maxSessions ?? "", t("No limit"), "number");
  b.classList.add("max-sessions");
  b.min = "0";
  b.max = "1000";
  b.step = "1";
  b.inputMode = "numeric";
  b.oninput = () => { draft.maxSessions = b.value; };
  return [...windowField(), ...field(t("Sessions at once"), b, t("How many conversations each key or account serves at once; a new one past them goes to the next account, or is turned away when none has room. One ends after 30 minutes idle; a request without a session holds a place as long. 0 or empty is no limit"))];
};

const WINDOW = "Requests in a window: a whole number up to 10000, and its time, up to 7 days";
window.queueError = function queueError(ed, bad) {
  const [sel, msg] = {
    maxRPM: ["input.rpm", "Requests per minute: a whole number from 0 to 10000"],
    windowRequests: ["input.window-requests", WINDOW],
    windowMinutes: ["input.window-time", WINDOW],
    maxSessions: ["input.max-sessions", "Sessions at once: a whole number from 0 to 1000"],
    firstToken: ["input.first-token", "Slow to start: a whole number of seconds from 0 to 600"],
    queueLimit: ["input.queue-limit", "Queue size: a whole number from 0 to 10000"],
  }[bad] || ["input.queue-wait", "Queue wait: a whole number of seconds from 0 to 3600"];
  focusStill(ed.querySelector(sel));
  return editorError(t(msg), "warn");
};
