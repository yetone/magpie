import { activeDaysText, clamp, escaped, fmt, fraction, icon, number, portion, sessionsText, toolsText } from "./common.js";
import { preferenceKeys } from "./report.js";

export function activity(player) {
  const { min } = Math;
  const { N, annualClock, book, byMonth, favs, firstOf, memoryFirst, memoryKeys, monthName, profile, snapDate, stamp, totalsOf } = player.values;
  const { $, logoShapes, seriesNames, view } = player;

  // Tool counts, gateway MCP probes and memory changes can overlap. Keep
  // the sources separate, including the dates on which each starts.
  const toolKeys = ["tool", "mcp", "skill"];
  const toolFirst = min(...toolKeys.map((k) => firstOf[k]).filter((i) => i >= 0));
  const prefNames = { model: t("Model"), provider: t("Provider"), agent: t("Agent"), time: t("Peak hours") };
  let logKey = toolKeys.find((k) => totalsOf[k]) || "tool";
  let memoryKey = memoryKeys.find((k) => totalsOf[k]) || memoryKeys[0],
    focusHour = -1;
  const metricName = () => (view.page === "tools" ? logKey : view.page === "memory" ? memoryKey : view.page === "habits" ? "messages" : null);
  const countRange = (id) => (view.page === "memory" ? memoryFirst : firstOf[id] < 0 ? N : firstOf[id]);
  const logPage = () => view.page === "tools" || view.page === "memory";
  const displayBrand = (key, name) => (key === "provider" && name === "Antigravity (agy TUI)" ? "Antigravity" : name);
  function favIcon(id) {
    const s = logoShapes[id];
    return s
      ? '<svg viewBox="' +
          s.box.join(" ") +
          '" fill="currentColor" fill-rule="evenodd" aria-hidden="true"><path d="' +
          escaped(s.d) +
          '"/></svg>'
      : "";
  }
  function groupTabs(list, attr, active) {
    return (
      '<div class="ranks logSwitch">' +
      list.map((k) => "<button data-" + attr + '="' + k + '" aria-pressed="' + (active === k) + '">' + seriesNames[k] + "</button>").join("") +
      "</div>"
    );
  }
  function detailLink(key, text, first) {
    return (
      '<p class="fine joinPrecise">' +
      (first >= 0 ? stamp(first) + " – " + snapDate : "") +
      '<button data-detail="' +
      key +
      '">' +
      text +
      icon("next", 13) +
      "</button></p>"
    );
  }
  function summaryTools() {
    const covers = {
      tool: [sessionsText(book.toolSessions), toolsText(book.toolKinds)],
      mcp: [t("MCP servers") + " " + fmt(book.via.servers), toolsText(book.via.tools)],
      skill: [t("Skills") + " " + fmt(book.skillKinds), activeDaysText(book.skill.filter(Boolean).length)],
    };
    return (
      groupTabs(toolKeys, "log", logKey) +
      '<p class="eyebrow">' +
      seriesNames[logKey] +
      "</p>" +
      number(fmt(totalsOf[logKey]), "", true) +
      '<p class="story">' +
      covers[logKey].join(" · ") +
      "</p>" +
      detailLink(logKey, logKey === "tool" ? t("Tool categories") : t("Monthly records"), firstOf[logKey])
    );
  }
  function summaryMemory() {
    const counts = totalsOf,
      r = memoryKey === "recalled";
    const other = !["recalled", "created"].includes(memoryKey);
    const keys = other ? ["recalled", "created"] : r ? ["searches", "found"] : ["updated", "cleaned"];
    const info = other
      ? ["searches", "updated", "cleaned"].map((k) => [seriesNames[k], fmt(counts[k])])
      : r
        ? [
            [t("Hit rate"), fraction(counts.found, counts.searches)],
            [seriesNames.created, fmt(counts.created)],
            [seriesNames.updated, fmt(counts.updated)],
          ]
        : [
            [seriesNames.recalled, fmt(counts.recalled)],
            [t("Automatic"), fmt(book.origins.inferred || 0)],
            [t("Agent"), fmt(book.origins.agent || 0)],
          ];
    return (
      groupTabs(memoryKeys, "memo", memoryKey) +
      '<p class="eyebrow">' +
      seriesNames[memoryKey] +
      "</p>" +
      number(fmt(counts[memoryKey]), "", true) +
      '<p class="story">' +
      keys.map((k) => seriesNames[k] + " <strong>" + fmt(counts[k]) + "</strong>").join(" · ") +
      "</p>" +
      '<div class="tokenlist memoryMini">' +
      info.map(([a, b]) => "<span><label>" + a + "</label><b>" + b + "</b></span>").join("") +
      "</div>" +
      detailLink("memory", t("Memory details"), memoryFirst)
    );
  }
  function summaryHabits() {
    return (
      '<p class="eyebrow">' +
      t("Peak hours") +
      '</p><h1 class="workTime">' +
      annualClock.label.replace("–", "<span>–</span>") +
      "</h1>" +
      '<p class="story">' +
      t("{share} of session activity", { share: portion(annualClock.share) }) +
      "</p>" +
      '<div class="favoriteList">' +
      preferenceKeys
        .filter((k) => favs[k])
        .map((k) => {
          const r = favs[k];
          return (
            '<button data-detail="' +
            k +
            '" class="choiceLine" title="' +
            escaped(r.name) +
            " · " +
            portion(r.n / r.known) +
            '"><span class="brandGlyph">' +
            favIcon(k) +
            '</span><span class="choiceName"><small>' +
            player.composition.fields[k] +
            "</small><b>" +
            escaped(displayBrand(k, r.name)) +
            '</b></span><span class="prefCount">' +
            fmt(r.n) +
            "</span><i>" +
            icon("next", 13) +
            "</i></button>"
          );
        })
        .join("") +
      "</div>" +
      (Object.keys(favs).length ? '<p class="fine">' + t("Ranked by calls") + "</p>" : "")
    );
  }
  function focusActivities(key, memo) {
    player.controls.unfreeze();
    if (memo) memoryKey = key;
    else logKey = key;
    player.pages.updateCopy(false);
    player.calendar.populateRail();
    player.drawing.morph(true);
    const selector = memo ? "[data-memo=" : "[data-log=";
    $(selector + key + "]")?.focus({ preventScroll: true });
    player.sound.cue(memo ? "fold" : "wheel", 0.56, memo ? 1.14 : 1.05 + toolKeys.indexOf(key) * 0.22);
  }

  const categoryLabels = {
    Bash: t("Shell"),
    Edit: t("Edit"),
    Read: t("Read"),
    Write: t("Write"),
    Glob: t("Find files"),
    Grep: t("Search"),
    Task: t("Tasks"),
    Tool: t("MCP"),
    Other: t("Other"),
  };
  const detailBox = $("#detail");
  function detailOf(key) {
    if (player.controls.playing) player.controls.pauseAuto();
    if (player.sound.pulse) player.sound.stopPulse();
    if (player.sound.began && player.sound.soundOn) player.sound.cue("spool", 0.38, 1.4);
    let title = "",
      sub = "",
      rows = [],
      extra = "",
      head = "";
    const monthly = preferenceKeys.includes(key);
    if (monthly) {
      const f = favs[key];
      title = player.composition.fields[key];
      sub = f.name;
      head = fmt(f.n) + " · " + portion(f.n / f.known);
      rows = f.months.flatMap((w, j) => (w ? [[monthName(j), displayBrand(key, w.name), fmt(w.n), w.n / w.known]] : []));
      extra = t(f.known === 1 ? "{n} call with a recognized name" : "{n} calls with a recognized name", { n: fmt(f.known) });
      if (f.tied > 1) extra += " · " + t("{n} tied for first", { n: f.tied });
    } else if (key === "tool") {
      title = t("Tool categories");
      head = fmt(totalsOf.tool);
      sub = sessionsText(book.toolSessions);
      rows = Object.entries(book.categories)
        .sort((a, b) => b[1] - a[1])
        .map(([id, n]) => [categoryLabels[id] || t("Other"), fraction(n, totalsOf.tool), fmt(n), n / totalsOf.tool]);
      extra = t("Tools and skills come from sessions. MCP includes failed calls through magpie and may overlap with the tool count.");
    } else if (key === "mcp") {
      title = t("MCP calls");
      const r = book.via;
      head = fmt(r.calls);
      sub = t("Failed") + " " + fmt(r.failed);
      rows = r.months.flatMap((v, i) => (v.calls ? [[monthName(i), toolsText(v.tools), fmt(v.calls), v.calls / r.calls]] : []));
      extra = t("MCP via magpie");
    } else if (key === "skill") {
      title = t("Skill calls");
      head = fmt(totalsOf.skill);
      sub = t("Skills") + " " + fmt(book.skillKinds);
      rows = profile.months.flatMap(({ j, list }) =>
        byMonth("skill", j)
          ? [
              [
                monthName(j),
                activeDaysText(list.filter((d) => book.skill[d.i] > 0).length),
                fmt(byMonth("skill", j)),
                byMonth("skill", j) / totalsOf.skill,
              ],
            ]
          : []
      );
    } else if (key === "memory") {
      title = t("Memory details");
      head = fmt(totalsOf.created);
      sub = t("Memory since {day}", { day: stamp(memoryFirst) });
      const labels = { inferred: t("Automatic"), agent: t("Agent"), user: t("User"), imported: t("Imported") };
      rows = Object.entries(labels).flatMap(([id, label]) => {
        const n = book.origins[id];
        return n ? [[label, seriesNames.created, fmt(n), n / totalsOf.created]] : [];
      });
      for (const k of ["updated", "cleaned", "searches", "found", "recalled"]) rows.push([seriesNames[k], "", fmt(totalsOf[k]), null]);
      extra = t("Each returned memory counts as a recall. Saving it again counts as an update.");
    }
    detailBox.innerHTML =
      '<div class="sheet"><div class="inline space"><h2 id="detailTitle">' +
      title +
      '</h2><button class="iconbtn quiet" id="closeDetail" aria-label="' +
      t("Close") +
      '">' +
      icon("x", 18) +
      "</button></div>" +
      '<strong class="summaryN">' +
      head +
      "</strong><p>" +
      escaped(sub) +
      '</p><div class="breakdown ' +
      (monthly ? "breakMonth" : "") +
      '">' +
      rows
        .map(
          ([l, m, n, bar]) =>
            '<div class="breakRow"><span>' +
            escaped(l) +
            "</span><b>" +
            escaped(m) +
            "</b><strong>" +
            n +
            "</strong>" +
            (bar === null ? "" : '<i><em style="width:' + clamp(bar) * 100 + '%"></em></i>') +
            "</div>"
        )
        .join("") +
      "</div><p>" +
      escaped(extra) +
      "</p></div>";
    detailBox.showModal();
    detailBox.scrollTop = 0;
    $("#closeDetail").onclick = () => detailBox.close();
  }
  detailBox.addEventListener("click", (e) => {
    if (e.target === detailBox) detailBox.close();
  });

  return {
    toolKeys,
    displayBrand,
    summaryTools,
    summaryMemory,
    summaryHabits,
    metricName,
    countRange,
    logPage,
    prefNames,
    get focusHour() {
      return focusHour;
    },
    set focusHour(value) {
      focusHour = value;
    },
    toolFirst,
    get logKey() {
      return logKey;
    },
    detailOf,
    focusActivities,
    get memoryKey() {
      return memoryKey;
    },
  };
}
