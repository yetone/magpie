// A row's line for a plugin that didn't load, apart from plugins.js so it
// weighs nothing on the core: plugins.js imports this when a row has an
// error, and shows the error alone until it is here. One that would have
// stopped every plugin has what it did and what to do, in full; the English
// error is the tooltip of each.
window.pmErrorLine = function (e, sub) {
  sub.textContent = e.safeFrom
    ? t("Paused: a message sent to v{v} can run commands on this computer. Update it to v{from} or newer.", { v: e.version, from: e.safeFrom })
    : e.ended
    ? t("Didn't load: it called {how}, which would stop every plugin. Switch it off or remove it.", { how: e.ended })
    : e.crashed
      ? t("Didn't load: it crashed as it started, so the other plugins were started without it. Update or remove it, or switch it off and on to try again.")
      : t("Didn't load: {error}", { error: e.error });
  sub.title = e.error;
  sub.classList.add("bad");
  if (e.ended || e.crashed || e.safeFrom) sub.classList.add("whole");
};
