import { callsText, compact, escaped, fmt, fraction, icon, number, pad, portion, sum, unpricedText } from "./common.js";
import { categories } from "./report.js";
import { dollars, savedPercent } from "./routing.js";

export function pages(player) {
  const {
    activeMonths,
    annualClock,
    groups,
    memoryFirst,
    milestone,
    mmDay,
    monthName,
    monthToken,
    profile,
    shortDate,
    stamp,
    total,
    totalsOf,
    year,
  } = player.values;
  const { round } = Math;
  const { $, art, raw, ui, view } = player;

  const labels = {
    cover: t("Cover"),
    ledger: t("First model call"),
    days: t("Active days"),
    calls: t("Model calls"),
    tokens: t("Token usage"),
    routing: t("Routing savings"),
    rank: t("Token ranking"),
    tools: t("Tools and skills"),
    memory: t("Memory"),
    habits: t("Preferences"),
    share: t("Share"),
  };
  const categoryText = { models: t("Models"), agents: t("Agents"), providers: t("Providers") };
  // Keep the waveform at 12 seconds. The rest of the score is divided
  // between chapters that have evidence, ending on the poster reveal.
  function chapters() {
    const sequence = [];
    if (profile.calls) sequence.push(["ledger", 8], ["days", 8], ["calls", 12]);
    const tokens = profile.in + profile.out + profile.cache;
    if (tokens) sequence.push(["tokens", 5]);
    if (profile.routing.show) sequence.push(["routing", 6]);
    if (tokens) sequence.push(["rank", 5]);
    if (player.activity.toolKeys.some((k) => totalsOf[k])) sequence.push(["tools", 6]);
    if (memoryFirst >= 0 && ["created", "recalled", "updated", "searches", "cleaned"].some((k) => totalsOf[k])) sequence.push(["memory", 6]);
    if (annualClock) sequence.push(["habits", 6]);
    const entries = {},
      wave = profile.calls ? 12 : 0,
      weight = sum(sequence.map((a) => a[1])) - wave;
    let at = 0;
    for (const [id, w] of sequence) {
      entries[id] = round(at * 2) / 2;
      at += id === "calls" ? wave : Math.min(12, (w * (56 - wave)) / weight);
    }
    entries.share = at < 55 ? round(at * 2) / 2 : 56;
    return entries;
  }
  const cuts = chapters();
  // A short history can have only one usable chapter. Keep four seconds
  // for the reveal, without leaving the poster playing for a minute.
  const duration = Math.min(60, Math.ceil(cuts.share) + 4);
  const durationLabel = Math.floor(duration / 60) + ":" + pad(duration % 60);
  const pages = () => ["cover", ...Object.keys(cuts)];
  const sceneEnd = (key) => cuts[pages()[pages().indexOf(key) + 1]] ?? duration;
  function sourceList(sources, monthly = false) {
    const names = [t("Gateway calls"), t("Local sessions"), t("Reported")];
    return (
      '<div class="' +
      (monthly ? "sheetSource" : "sourceList") +
      '">' +
      [1, 0, 2]
        .filter((i) => sources[i])
        .map((i) => "<span>" + (monthly ? names[i] + " " + fmt(sources[i]) : "<b>" + fmt(sources[i]) + "</b>" + names[i]) + "</span>")
        .join("") +
      "</div>"
    );
  }
  function markup() {
    const d = profile;
    const heading = (text) => '<p class="eyebrow">' + text + "</p>";
    switch (view.page) {
      case "cover": {
        const earlier = year > 1 ? '<button data-year="' + (year - 1) + '">‹ ' + (year - 1) + "</button>" : "";
        const later = year < raw.current ? '<button data-year="' + (year + 1) + '">' + (year + 1) + " ›</button>" : "";
        const warning = raw.partial || raw.memoryUnread ? "<small data-warning>" + t("Some records could not be read") + "</small>" : "";
        return (
          '<h1 class="year">' +
          year +
          '</h1><p class="lede">' +
          t("Year in review") +
          "</p>" +
          '<div class="startBtns"><button id="begin" class="primary">' +
          icon("play", 17) +
          t("Play recap") +
          "<span>" +
          durationLabel +
          '</span></button><button id="manual" class="mutebtn">' +
          t("Browse") +
          "<i>" +
          icon("next", 17) +
          "</i></button></div>" +
          '<div class="yearPicker">' +
          earlier +
          later +
          warning +
          "</div>"
        );
      }
      case "ledger":
        return (
          heading(labels.ledger) +
          number(stamp(d.first)) +
          '<p class="story"><strong>' +
          callsText(d.year[d.first].calls) +
          "</strong> · " +
          shortDate(d.first) +
          "</p>" +
          sourceList(d.sources)
        );
      case "days":
        return (
          heading(labels.days) +
          number(d.days) +
          '<p class="story">' +
          t(d.end === d.first ? "{n} day since the first call" : "{n} days since the first call", { n: d.end - d.first + 1 }) +
          " · <strong>" +
          portion(d.days / (d.end - d.first + 1)) +
          "</strong></p>"
        );
      case "calls":
        return (
          heading(labels.calls) +
          number(fmt(d.calls), "", true) +
          '<p class="story">' +
          (mmDay >= 0 ? "<strong>" + stamp(mmDay) + "</strong>　" + t("Cumulative calls") + " " + fmt(milestone) + "<br>" : "") +
          "<strong>" +
          stamp(d.peak) +
          "</strong>　" +
          t("Daily peak") +
          " " +
          fmt(d.high) +
          "</p>" +
          '<button id="listen" aria-label="' +
          t("Play waveform") +
          '">' +
          icon("play", 14) +
          t("Play waveform") +
          '<span class="sec">0:12</span></button>'
        );
      case "routing": {
        const r = d.routing;
        const value = dollars(r.net);
        const more = r.unpriced ? " · " + unpricedText(r.unpriced) : "";
        return (
          heading(t("Estimated savings with Model Routing")) +
          number(escaped(value), "", true) +
          '<p class="story"><strong>' +
          t("Comparable calls") + " " + fmt(r.calls) +
          "</strong> · " +
          escaped(t("{pct} lower cost", { pct: savedPercent(r) })) +
          '</p><p class="fine">' +
          escaped(t("Compared with each group’s priciest model") + more) +
          "</p>"
        );
      }
      case "tokens": {
        const month = activeMonths.reduce((a, b) => (monthToken(a) > monthToken(b) ? a : b));
        return (
          heading(labels.tokens) +
          number(compact(total()), "", true) +
          '<p class="story">' +
          (player.composition.costKnown()
            ? t("Estimated cost") + " <strong>" + player.composition.money(d.billing.cents, true) + "</strong>"
            : monthName(month.j) + " · " + fraction(monthToken(month), total())) +
          "</p>" +
          '<div class="tokenlist">' +
          [
            [t("Input"), d.in],
            [t("Output"), d.out],
            [t("Cache"), d.cache],
          ]
            .map(
              ([name, n], i) =>
                '<span class="' +
                (i === 2 && !view.withCache ? "excluded" : "") +
                '" title="' +
                fmt(n) +
                '"><label>' +
                name +
                "</label><b>" +
                compact(n) +
                "</b></span>"
            )
            .join("") +
          "</div>" +
          (d.cache && (d.in || d.out)
            ? '<button role="switch" id="toggleCache" class="cache" aria-checked="' +
              view.withCache +
              '"><i class="switch"></i>' +
              t("Include cached tokens") +
              "</button>"
            : "")
        );
      }
      case "tools":
        return player.activity.summaryTools();
      case "memory":
        return player.activity.summaryMemory();
      case "habits":
        return player.activity.summaryHabits();
      case "rank": {
        const top = groups()[0];
        if (!top) return heading(t("No records"));
        return (
          '<div class="ranks" aria-label="' +
          labels.rank +
          '">' +
          categories
            .map((x) => '<button data-kind="' + x + '" aria-pressed="' + (view.kind === x) + '">' + categoryText[x] + "</button>")
            .join("") +
          "</div>" +
          heading(t("Most tokens")) +
          '<h1 class="fav">' +
          escaped(top.name) +
          "</h1>" +
          '<p class="story"><strong>' +
          compact(top.n) +
          "</strong> " +
          t("Tokens") +
          " · <strong>" +
          portion(top.pct) +
          "</strong><br>" +
          categoryText[view.kind] +
          " " +
          d.counts[view.kind] +
          "</p>" +
          '<p class="fine">' +
          (view.withCache ? t("Including cached tokens") : t("Excluding cached tokens")) +
          "</p>"
        );
      }
    }
    return "";
  }
  function updateChrome() {
    view.stepList = pages();
    const idx = view.stepList.indexOf(view.page),
      first = view.page === "cover",
      last = view.page === "share";
    ui.dataset.page = view.page;
    $("#stage").hidden = last;
    $("#studio").hidden = !last;
    $("#rail").hidden = last;
    $("#skip").hidden = !first;
    $("#return").hidden = !last;
    $("#language").hidden = !last;
    $("#pageBtns").hidden = first || last;
    $("#next span").textContent = idx === view.stepList.length - 2 ? t("View poster") : t("Next");
    $("#cutoff").hidden = last;
    $("#cutoff").textContent = t("as of {at}", { at: raw.to });
    $(".edition").textContent = first ? t("Usage") : t("{year} in review", { year });
    $("#trail").innerHTML = first
      ? ""
      : view.stepList
          .map(
            (name, i) =>
              '<button class="pip ' +
              (i < idx ? "hit " : "") +
              name +
              '" data-goto="' +
              name +
              '" aria-label="' +
              labels[name] +
              '" ' +
              (name === view.page ? 'aria-current="step"' : "") +
              "><span>" +
              labels[name] +
              "</span></button>"
          )
          .join("");
    art.setAttribute("aria-label", view.page === "cover" ? t("Daily activity") : labels[view.page]);
    art.tabIndex = ["days", "calls", "routing", "tools", "memory", "habits"].includes(view.page) ? 0 : -1;
    if (!last) player.calendar.populateRail();
    player.controls.syncTransport();
  }
  function updateCopy(animate = true) {
    const c = $("#copy");
    c.classList.remove("incoming");
    c.innerHTML = markup();
    if (view.page === "routing") c.style.setProperty("--amount-width", String(Math.max(6, dollars(profile.routing.net).length)));
    if (view.page === "tokens") c.querySelector(".big").title = fmt(total()) + " " + t("Tokens");
    if (animate && !view.still) {
      for (const n of c.querySelectorAll(".year,.big .number")) {
        const v = n.textContent;
        n.setAttribute("aria-label", v);
        const text = document.createElement("span");
        text.setAttribute("aria-hidden", "true");
        text.className = "roll";
        for (let j = 0; j < v.length; j++) {
          const slot = document.createElement("span");
          slot.style.setProperty("--i", String(j));
          slot.className = "slot";
          const digit = document.createElement("span");
          digit.textContent = v[j];
          slot.append(digit);
          text.append(slot);
        }
        n.replaceChildren(text);
      }
      void c.offsetWidth;
      c.classList.add("incoming");
    }
  }

  return { duration, durationLabel, cuts, updateCopy, categoryText, sourceList, sceneEnd, pages, updateChrome };
}
