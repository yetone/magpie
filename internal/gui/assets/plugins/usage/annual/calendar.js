import { activeDaysText, callsText, compact, escaped, fmt, fraction, icon, pad, portion, toolsText, unpricedText } from "./common.js";
import { preferenceKeys } from "./report.js";
import { dollars } from "./routing.js";

export function calendar(player) {
  const { $, $$, raw, seriesNames, view } = player;
  const { book, byMonth, dates, dayToken, favs, localClocks, mStart, memoryFirst, monthName, monthToken, profile, shortDate, stamp, year } =
    player.values;
  const { max, sqrt } = Math;
  const memoryColumns = [...new Set([...player.values.memoryKeys, "searches", "updated"])].slice(0, 3);

  const rail = $("#rail"),
    drawer = $("#month");
  let railPick = -1,
    railAuto = -1,
    railLast = -2,
    railHint = "",
    sheetMonth = 0,
    sheetDay = -1,
    hoverPanel = -1;
  function railSignal(i) {
    if (view.page === "routing") return profile.routing.days[i]?.calls || 0;
    const k = player.activity.metricName();
    return k ? book[k][i] || 0 : view.page === "tokens" ? dayToken(i) : profile.year[i].calls;
  }
  function hasRail(m) {
    if (view.page === "routing") return m.routing.calls > 0;
    const k = player.activity.metricName();
    return k
      ? mStart[m.j + 1] > player.activity.countRange(k) &&
          mStart[m.j] <= profile.end &&
          (view.page === "memory" || (view.page === "habits" && !!localClocks[m.j]) || m.list.some((a) => railSignal(a.i)))
      : !!m.calls;
  }
  function railValue(m) {
    if (!hasRail(m)) return "—";
    if (view.page === "routing") return fmt(m.routing.calls);
    if (view.page === "habits") return localClocks[m.j] ? pad(localClocks[m.j].best) + ":00" : "—";
    if (player.activity.logPage()) return fmt(byMonth(player.activity.metricName(), m.j));
    if (view.page === "rank") return raw[view.kind].months[m.j].count;
    if (view.page === "tokens") return compact(monthToken(m));
    if (view.page === "days" || view.page === "cover") return String(m.days);
    return fmt(m.calls);
  }
  function logDescription(j) {
    const names = view.page === "tools" ? player.activity.toolKeys : view.page === "memory" ? memoryColumns : ["messages", "sessionDays"];
    return names.map((k) => seriesNames[k] + " " + fmt(byMonth(k, j))).join(" · ");
  }
  function routeDescription(r) {
    if (!r?.calls) return t("No records");
    return callsText(r.calls) + " · " + t("Net savings") + " " + dollars(r.alone - r.cost);
  }
  function populateRail() {
    railLast = -2;
    railPick = -1;
    hoverPanel = -1;
    railAuto = -1;
    const maxDay = max(1, ...dates.map((a) => railSignal(a.i)));
    const mark =
      view.page === "habits"
        ? t("Peak hours")
        : player.activity.logPage()
          ? seriesNames[player.activity.metricName()]
          : view.page === "cover" || view.page === "days"
            ? t("Active days")
            : view.page === "rank"
              ? player.pages.categoryText[view.kind]
              : view.page === "tokens"
                ? t("Token usage")
                : view.page === "routing"
                  ? t("Comparable calls")
                  : t("Model calls");
    railHint = mark + " · " + t("Pick a month for details");
    rail.innerHTML =
      '<div class="railTitles"><span id="railTitle">' +
      railHint +
      '</span></div><div class="months">' +
      profile.months
        .map((m) => {
          let start = 0,
            path = "",
            plain = "";
          const hours = view.page === "habits",
            mx = hours ? max(1, ...book.hours[m.j]) : maxDay;
          const list = hours ? book.hours[m.j] : m.list.map((day) => (day.passed ? railSignal(day.i) : null));
          for (const n of list) {
            if (n === null) {
              start += 3;
              continue;
            }
            const height = n ? 3 + 22 * sqrt(n / mx) : 1.6;
            const s = "M" + (start + 1) + " 26v-" + height.toFixed(1);
            if (n) path += s;
            else plain += s;
            start += 3;
          }
          const aria = escaped(monthName(m.j) + " · " + (hasRail(m) ? mark + " " + railValue(m) : t("No records")));
          return (
            '<button data-month="' +
            m.j +
            '" aria-label="' +
            aria +
            '" class="cell' +
            (!hasRail(m) ? " empty" : "") +
            '"><span class="mLabel"><span>' +
            pad(m.j + 1) +
            "</span><b>" +
            railValue(m) +
            '</b></span><svg viewBox="0 0 ' +
            (hours ? 72 : 93) +
            ' 28" width="93" height="28" preserveAspectRatio="none" stroke="currentColor" stroke-width="1.75"><path d="' +
            plain +
            '" opacity=".38"/><path d="' +
            path +
            '"/></svg></button>'
          );
        })
        .join("") +
      "</div>";
  }
  function litMonth() {
    if (railPick >= 0) return railPick;
    if (view.focusDay >= 0 && dates[view.focusDay]) return dates[view.focusDay].month - 1;
    if (hoverPanel >= 0) return hoverPanel;
    return railAuto;
  }
  function refreshRail() {
    const i = litMonth();
    if (i === railLast) return;
    railLast = i;
    for (const b of $$(".cell")) b.classList.toggle("active", +b.dataset.month === i);
    const m = profile.months[i];
    if (m && view.page === "routing") {
      $("#railTitle").textContent = monthName(i) + " · " + routeDescription(m.routing);
      return;
    }
    if ($("#railTitle"))
      $("#railTitle").textContent = !m
        ? railHint
        : monthName(i) +
          " · " +
          (!hasRail(m)
            ? t("No records")
            : player.activity.metricName()
              ? logDescription(i)
              : activeDaysText(m.days) +
                " · " +
                callsText(m.calls) +
                " · " +
                compact(monthToken(m)) +
                " " +
                t("Tokens"));
  }
  function trackMonth(e) {
    const b = e.target.closest(".cell");
    if (!b) return;
    if (railPick !== +b.dataset.month) {
      railPick = +b.dataset.month;
      player.drawing.wake();
    }
  }
  function offMonth() {
    railPick = -1;
    player.drawing.wake();
  }
  rail.addEventListener("pointerover", (e) => {
    if (e.pointerType === "mouse") trackMonth(e);
  });
  rail.addEventListener("pointerleave", offMonth);
  rail.addEventListener("focusin", trackMonth);
  rail.addEventListener("focusout", offMonth);
  rail.addEventListener("click", (e) => {
    const b = e.target.closest(".cell");
    if (b) openMonth(+b.dataset.month);
  });
  function dayDetail(i) {
    const a = profile.year[i];
    if (!a || sheetMonth !== a.month - 1) return;
    sheetDay = i;
    $$("#month [data-day]").forEach((b) => b.setAttribute("aria-pressed", String(+b.dataset.day === i)));
    if (view.page === "routing") {
      const d = profile.routing.days[i];
      $("#dateStat").innerHTML = "<b>" + stamp(i) + "</b><span>" + escaped(routeDescription(d)) + "</span>";
      const extra = d?.calls ? [dollars(d.alone) + " → " + dollars(d.cost)] : [];
      if (d?.unpriced) extra.push(unpricedText(d.unpriced));
      $("#dateExtra").textContent = extra.join(" · ");
      return;
    }
    const k = player.activity.metricName();
    const visible = k ? i >= player.activity.countRange(k) && a.passed : a.calls > 0;
    const value = k
      ? seriesNames[k] + " " + fmt(book[k][i])
      : callsText(a.calls) + " · " + compact(dayToken(i)) + " " + t("Tokens");
    $("#dateStat").innerHTML = "<b>" + stamp(i) + "</b><span>" + escaped(visible ? value : t("No records")) + "</span>";
    const names =
      view.page === "tools"
        ? player.activity.toolKeys
        : view.page === "memory"
          ? ["searches", "found", "created", "recalled"]
          : ["sessionDays", "tool"];
    $("#dateExtra").textContent = k
      ? names.map((key) => seriesNames[key] + " " + (i >= player.activity.countRange(key) && a.passed ? fmt(book[key][i]) : "—")).join(" · ")
      : a.calls
        ? t("Input") + " " + fmt(profile.sums[i][0]) + " · " + t("Output") + " " + fmt(profile.sums[i][1])
        : "";
  }
  function openMonth(i, selected = -1) {
    if (i < 0 || i > 11) return;
    if (player.controls.playing) player.controls.pauseAuto();
    if (player.sound.pulse) player.sound.stopPulse();
    view.focusDay = -1;
    railPick = i;
    sheetMonth = i;
    hoverPanel = -1;
    if (player.sound.began && player.sound.soundOn) player.sound.cue(drawer.open ? "sweep" : "spool", drawer.open ? 0.25 : 0.37, 1.36, 0);
    const m = profile.months[i];
    let head =
      '<div class="sheetHead"><button data-delta="-1" class="iconbtn quiet" aria-label="' +
      t("Previous month") +
      '" ' +
      (i === 0 ? "disabled" : "") +
      ">" +
      icon("back", 18) +
      "</button><h2>" +
      monthName(i) +
      " · " +
      year +
      '</h2><button class="iconbtn quiet" data-delta="1" aria-label="' +
      t("Next month") +
      '" ' +
      (i === 11 ? "disabled" : "") +
      ">" +
      icon("next", 18) +
      '</button><button id="monthX" class="iconbtn quiet" aria-label="' +
      t("Close") +
      '">' +
      icon("x", 18) +
      "</button></div>";
    let summary = m.calls
      ? '<div class="sheetStats">' +
        [
          [t("Active days"), m.days],
          [t("Model calls"), fmt(m.calls)],
          [t("Token usage"), compact(monthToken(m))],
        ]
          .map(([k, v]) => "<div><b>" + v + "</b>" + k + "</div>")
          .join("") +
        "</div>"
      : '<div class="noUsage">' + t("No records") + "</div>";
    const metric = player.activity.metricName(),
      fn = (i) => railSignal(i);
    const routing = view.page === "routing";
    if (routing) {
      const r = m.routing;
      summary = !r.calls
        ? '<div class="noUsage">' + t("No records") + "</div>"
        : '<div class="sheetStats">' +
          [
            [t("Priciest model in group"), r.alone],
            [t("With routing"), r.cost],
            [t("Net savings"), r.net],
          ]
            .map(([name, n]) => "<div><b>" + dollars(n) + "</b>" + name + "</div>")
            .join("") +
          "</div>";
    }
    if (metric) {
      const keys = view.page === "tools" ? player.activity.toolKeys : view.page === "memory" ? memoryColumns : ["messages", "tool", "skill"];
      summary = !hasRail(m)
        ? '<div class="noUsage">' + t("No records") + "</div>"
        : '<div class="sheetStats">' +
          keys
            .map(
              (k) =>
                "<div><b>" + (mStart[i + 1] <= player.activity.countRange(k) ? "—" : fmt(byMonth(k, i))) + "</b>" + seriesNames[k] + "</div>"
            )
            .join("") +
          "</div>";
    }
    const scale = max(1, ...m.list.map((a) => fn(a.i)));
    let grid =
      '<div class="monthGrid">' +
      Array.from({ length: 7 }, (_, d) => new Date(2024, 0, 1 + d).toLocaleDateString(intlLang(), { weekday: "narrow" }))
        .map((v) => "<span>" + v + "</span>")
        .join("") +
      "<i></i>".repeat((m.list[0].weekday + 6) % 7);
    for (const a of m.list) {
      const n = fn(a.i);
      const value = a.passed
        ? n
          ? fmt(n) + " " + (routing ? t("Comparable calls") : metric ? seriesNames[metric] : t("Model calls"))
          : metric && a.i >= player.activity.countRange(metric)
            ? "0"
            : t("No records")
        : t("No records");
      const op = n ? 0.16 + sqrt(n / scale) * 0.84 : 0.035;
      grid +=
        '<button data-day="' +
        a.i +
        '" style="--fill:' +
        op.toFixed(3) +
        ";--text:var(--" +
        (op > 0.42 ? "back" : "ink") +
        ')" ' +
        (!a.passed ? "disabled" : "") +
        ' aria-label="' +
        shortDate(a.i) +
        " " +
        value +
        '" aria-pressed="false">' +
        a.d +
        "</button>";
    }
    grid += "</div>";
    const model = m.models[+view.withCache][0];
    let leader = model
      ? '<div class="sheetTop"><span>' +
        t("Most tokens") +
        "</span><b>" +
        escaped(model.name) +
        "</b><span>" +
        portion(model.n / monthToken(m)) +
        "</span></div>"
      : "";
    let source = m.calls ? player.pages.sourceList(m.sources, true) : "";
    let foot = m.calls ? (view.withCache ? t("Including cached tokens") : t("Excluding cached tokens")) : "";
    if (routing) {
      source = leader = "";
      const r = m.routing;
      foot = [r.calls ? t("Comparable calls") + " " + fmt(r.calls) : "", r.unpriced ? unpricedText(r.unpriced) : ""].filter(Boolean).join(" · ");
    }
    if (metric) {
      const extra =
        view.page === "habits"
          ? preferenceKeys.flatMap((key) => {
              const r = favs[key]?.months[i];
              return r ? [[player.activity.prefNames[key], player.activity.displayBrand(key, r.name), fmt(r.n)]] : [];
            })
          : [];
      if (view.page === "memory" && hasRail(m))
        extra.push(
          [seriesNames.found, fmt(byMonth("found", i)), fraction(byMonth("found", i), byMonth("searches", i))],
          [seriesNames.updated, fmt(byMonth("updated", i)), ""]
        );
      if (view.page === "tools" && book.via.months[i].calls)
        extra.push([t("MCP servers"), book.via.months[i].servers, toolsText(book.via.months[i].tools)]);
      if (localClocks[i] && view.page !== "memory") extra.push([t("Peak hours"), localClocks[i].label, portion(localClocks[i].share)]);
      leader = extra
        .map(
          ([tag, val, muted]) =>
            '<div class="sheetTop"><span>' + escaped(tag) + "</span><b>" + escaped(val) + "</b><span>" + escaped(muted) + "</span></div>"
        )
        .join("");
      source = "";
      foot = seriesNames[metric] + (view.page === "memory" ? " · " + t("Memory since {day}", { day: stamp(memoryFirst) }) : "");
    }
    drawer.innerHTML =
      '<div class="monthSheet">' +
      head +
      summary +
      grid +
      '<div id="dateStat" aria-live="polite"></div><div id="dateExtra"></div>' +
      leader +
      source +
      '<div class="mFoot">' +
      foot +
      "</div></div>";
    const idx = selected >= 0 && selected <= profile.end ? selected : m.list.reduce((best, a) => (fn(a.i) > fn(best.i) ? a : best)).i;
    dayDetail(idx);
    if (!drawer.open) drawer.showModal();
    else if (!view.still)
      $(".monthSheet").animate(
        [
          { opacity: 0.4, transform: "translateY(7px)" },
          { opacity: 1, transform: "none" },
        ],
        { duration: 245, easing: "ease-out" }
      );
    $("#monthX").focus({ preventScroll: true });
    player.drawing.wake();
  }
  drawer.addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (e.target === drawer || b?.id === "monthX") {
      drawer.close();
      return;
    }
    if (b?.dataset.delta) openMonth(sheetMonth + Number(b.dataset.delta));
    if (b?.dataset.day) dayDetail(+b.dataset.day);
  });
  drawer.addEventListener("pointerover", (e) => {
    const b = e.target.closest("[data-day]");
    if (b && !b.disabled && e.pointerType === "mouse") dayDetail(+b.dataset.day);
  });
  drawer.addEventListener("keydown", (e) => {
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      e.preventDefault();
      const n = sheetDay + (e.key === "ArrowLeft" ? -1 : 1);
      if (n >= 0 && n <= profile.end) {
        if (dates[n].month !== sheetMonth + 1) openMonth(dates[n].month - 1, n);
        else dayDetail(n);
      }
    }
  });
  drawer.addEventListener("close", () => {
    offMonth();
    view.focusDay = hoverPanel = -1;
    player.drawing.wake();
  });

  return {
    populateRail,
    litMonth,
    get railPick() {
      return railPick;
    },
    set railPick(value) {
      railPick = value;
    },
    get hoverPanel() {
      return hoverPanel;
    },
    set hoverPanel(value) {
      hoverPanel = value;
    },
    railSignal,
    get railAuto() {
      return railAuto;
    },
    set railAuto(value) {
      railAuto = value;
    },
    hasRail,
    refreshRail,
    openMonth,
  };
}
