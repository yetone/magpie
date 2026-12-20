// Whether a model billed by the hour is in its peak hours now (yapechan on
// Discord: 希望针对DeepSeek模型增加闲时和忙时的标记, 标记出来能够更好规划模型
// 使用). The provider editor's model chips carry a grey tag, Peak or
// Off-peak, whose tooltip says when that changes and the vendor's peak
// hours in the user's own time; Model settings' price says the same hours.
// The holidays are counted by /api/providers (catalog.Peak.Changes), which
// gives the next changes: a list drawn later, or kept from before, counts
// the ones gone by, so the tag holds without asking again. app.js imports
// this when a list has such a model, so it weighs nothing on the core.

// peakState is whether m is in its peak hours at now, and when that next
// changes (0: not known).
function peakState(h, now) {
  let on = !!h.now, next = 0;
  for (const c of h.changes || []) {
    if (c > now) { next = c; break; }
    on = !on;
  }
  return { on, next };
}

const peakClock = () => dateFmt({ hour: "2-digit", minute: "2-digit", ...hourClock() });

// a time the state changes at: its hour alone today, else its day too
function peakWhen(at, now) {
  if (new Date(at).toDateString() === new Date(now).toDateString()) return peakClock().format(at);
  return dateFmt({ weekday: "short", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", ...hourClock() }).format(at);
}

// peakHoursText is a weekday's peak hours in the user's own time, the
// days they fall on said by where each starts: 01:00 UTC is 09:00 on the
// same day in Beijing, 17:00 the day before in California.
window.peakHoursText = function (m) {
  const hours = m.peakHours?.hours || [], now = new Date();
  // Weekends have no peaks. Use Monday’s offsets, even across a clock change.
  while (now.getUTCDay() === 0 || now.getUTCDay() === 6) now.setUTCDate(now.getUTCDate() + 1);
  const day = Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate());
  const fmt = peakClock(), groups = new Map();
  for (const [a, b] of hours) {
    const from = new Date(day + a * 36e5), to = new Date(day + b * 36e5);
    // the local day the window starts on, against its UTC day: -1, 0 or 1
    const shift = Math.round((Date.UTC(from.getFullYear(), from.getMonth(), from.getDate()) - day) / 864e5);
    if (!groups.has(shift)) groups.set(shift, []);
    groups.get(shift).push(fmt.format(from) + "–" + fmt.format(to));
  }
  const days = { "-1": "{hours}, Sunday to Thursday", 0: "{hours}, Monday to Friday", 1: "{hours}, Tuesday to Saturday" };
  const list = new Intl.ListFormat(intlLang()), text = [...groups].map(([s, w]) => t(days[s], { hours: list.format(w) })).join("; ");
  return m.list?.peak === "deepseek" ? t("{hours}, except on Chinese public holidays", { hours: text }) : text;
};

// creditRate formats a credit multiple with up to three decimals so a
// halved rate like 0.055× (half of 0.11×) stays exact.
const creditRate = (n) => (n < 0.001 ? "<0.001" : String(+n.toFixed(3))) + "×";

// peakTag fills a tag app.js made for a model (k.model): Peak or
// Off-peak, and why. Drawn again, by peakTagsAgain, as the time passes.
window.peakTag = function (k) {
  const m = k.model, now = Date.now(), { on, next } = peakState(m.peakHours, now);
  k.textContent = on ? t("Peak") : t("Off-peak");
  k.classList.toggle("on", on);
  // when it changes: not said of a list kept past its last change
  const time = next && peakWhen(next, now), why = t("Peak hours, in your time: {hours}", { hours: peakHoursText(m) });
  let lead = "";
  if (time) {
    if (m.peakHours.credits) {
      lead = m.rate > 0
        ? (on ? t("Peak hours now: full credits ({rate}) till {time}", { rate: creditRate(m.rate), time })
              : t("Off-peak now: half credits ({rate}) till {time}", { rate: creditRate(m.rate / 2), time }))
        : (on ? t("Peak hours now: full credits till {time}", { time })
              : t("Off-peak now: half credits till {time}", { time }));
    } else {
      lead = on ? t("Peak hours now: billed at {n}× its list price till {time}", { n: 2, time })
                : t("Off-peak now: its list price till {time}", { time });
    }
  }
  k.title = lead ? lead + "\n" + why : why;
};

// what Model settings' price says of a price with peak hours
window.peakPriceWhy = (m) => t("Off-peak price, the list's or one set here: the Usage page doubles it in the peak hours, in your time {hours}", { hours: peakHoursText(m) });

// the tags drawn, made right again: app.js calls this on its 30s timer
window.peakTagsAgain = function () {
  for (const k of document.querySelectorAll(".badge.peak")) if (k.model) peakTag(k);
};
