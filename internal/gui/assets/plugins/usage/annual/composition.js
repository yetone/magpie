import { callsText, compact, portion, unpricedText } from "./common.js";
import { preferenceKeys } from "./report.js";
import { dollars, savedPercent } from "./routing.js";

export function composition(player) {
  const { annualClock, favs, memoryFirst, profile, stamp, total, totalsOf, year } = player.values;
  const { $, birdPath, view } = player;

  // The live preview, caption, still image and motion export read the same
  // selection. A switch on the cover changes the corresponding detail card.
  let cardDark = true,
    format = "portrait",
    look = "annual",
    statSet = "usage",
    printFace = "art";
  const memoryLabels = {
    recalled: "Memory recalls",
    created: "New memories",
    updated: "Memory updates",
    searches: "Memory searches",
    cleaned: "Memories removed",
  };
  const activityLabels = { tool: "Tool calls", mcp: "MCP calls", skill: "Skill calls" };
  for (const k of player.values.memoryKeys) activityLabels[k] = memoryLabels[k];
  // Some local clients report sessions but no model or tool usage.
  const sessionsOnly = !Object.keys(activityLabels).some((k) => totalsOf[k]) && player.values.book.sessions > 0;
  if (sessionsOnly) Object.assign(activityLabels, { sessionDays: "Sessions", messages: "Session messages" });
  const savingField = profile.routing.show ? { savings: t("Routing savings") } : {};
  const statLabels = {
    activity: Object.fromEntries(
      Object.entries(activityLabels)
        .filter(([k]) => !sessionsOnly || k === "sessionDays" || k === "messages")
        .map(([k, name]) => [k, t(name)])
    ),
    usage: { cost: t("Estimated cost"), tokens: t("Token usage"), ...savingField, days: t("Active days"), calls: t("Model calls") },
  };
  function costKnown() {
    return profile.billing.priced > 0 && Number.isSafeInteger(profile.billing.cents);
  }
  const available = {
    cost: costKnown(),
    savings: profile.routing.show,
    tokens: profile.in + profile.out + profile.cache > 0,
    days: profile.days > 0,
    calls: profile.calls > 0,
    time: !!annualClock,
    model: !!favs.model,
    provider: !!favs.provider,
    agent: !!favs.agent,
    tool: !!totalsOf.tool,
    mcp: !!totalsOf.mcp,
    skill: !!totalsOf.skill,
    ...Object.fromEntries(player.values.memoryKeys.map((k) => [k, memoryFirst >= 0 && !!totalsOf[k]])),
    messages: !!totalsOf.messages,
    sessionDays: !!player.values.book.sessions,
  };
  const sharePrefs = { ...available };
  const formats = { portrait: [1080, 1350, "4:5"], square: [1080, 1080, "1:1"], story: [1080, 1920, "9:16"], wide: [1200, 630, t("Landscape")] };
  const looks = { annual: t("Yearly usage"), streak: t("Longest streak"), peak: t("Daily peak"), models: t("Models") };
  const fields = { model: t("Top model"), provider: t("Top provider"), agent: t("Top agent"), time: t("Peak hours") };
  const statsChoices = {};
  if (available.cost || available.tokens || available.calls) statsChoices.usage = t("Cost and usage");
  if (Object.keys(fields).some((k) => available[k])) statsChoices.favorites = t("Preferences");
  if (Object.keys(statLabels.activity).some((k) => available[k])) statsChoices.activity = sessionsOnly ? t("Sessions") : t("Tools and memory");
  statSet = Object.keys(statsChoices)[0];
  const artFields = {
    cost: t("Estimated cost"),
    tokens: t("Token usage"),
    ...savingField,
    model: t("Model"),
    provider: t("Provider"),
    agent: t("Agent"),
    time: t("Peak hours"),
  };
  const faceNames = {};
  if (Object.keys(artFields).some((k) => available[k])) faceNames.art = t("Poster");
  else printFace = "data";
  if (statSet) faceNames.data = t("Details");
  const exportTheme = () => (printFace === "art" ? look : statSet);
  const studio = $("#studio"),
    large = $("#large");
  const mark = new Path2D(birdPath);
  const languages = {
    zh: { font: '"PingFang SC","Microsoft YaHei"' },
    "zh-TW": { font: '"PingFang TC","Noto Sans CJK TC","Microsoft JhengHei"' },
    en: {},
    ja: { font: '"Hiragino Sans","Noto Sans CJK JP","Yu Gothic UI"' },
    de: {},
    ko: { font: '"Apple SD Gothic Neo","Noto Sans CJK KR","Malgun Gothic"' },
  };
  let outLang = locale in languages ? locale : "en";
  const word = (s, vars = {}) => {
    let value = I18N[outLang]?.[s] ?? s;
    for (const key of Object.keys(vars)) value = value.replaceAll("{" + key + "}", String(vars[key]));
    return value;
  };
  const pNum = (n) => n.toLocaleString(outLang);
  const pPct = (n) => portion(n).replace(".", outLang === "de" ? "," : ".");
  const money = (cents, exact = false, lang = outLang) => {
    const value = cents / 100;
    const digits = exact || value < 100 ? 2 : 0;
    const n = value.toLocaleString(lang === "de" ? "de-DE" : "en-US", { minimumFractionDigits: digits, maximumFractionDigits: digits });
    if (!cents && profile.cost > 0) return lang === "de" ? "<0,01 $" : "<$0.01";
    return lang === "de" ? n + " $" : "$" + n;
  };
  function compose() {
    const d = profile;
    const tag = {
      streak: [word("Longest streak"), d.longest],
      peak: [word("Daily peak"), d.high],
      models: [word("Model IDs"), d.counts.models],
    }[look];
    const badge = tag ? tag[0] + "  " + pNum(tag[1]) : "";
    const tokens = total(),
      currency = costKnown() && sharePrefs.cost;
    const lead = [];
    if (currency) lead.push({ key: "cost", name: word("Estimated cost"), n: money(d.billing.cents), exact: money(d.billing.cents, true) });
    if (sharePrefs.tokens)
      lead.push({
        key: "tokens",
        name: word("Token usage") + (view.withCache ? " · " + word("incl. cache") : ""),
        n: compact(tokens).replace(".", outLang === "de" ? "," : "."),
        exact: pNum(tokens),
      });
    const people = preferenceKeys.flatMap((key) => {
      const f = favs[key];
      const title = { model: "Top model", provider: "Top provider", agent: "Top agent" }[key];
      return sharePrefs[key] && f
        ? [{ key, name: word(title), value: player.activity.displayBrand(key, f.name), info: callsText(f.n, word, pNum) }]
        : [];
    });
    if (sharePrefs.time && annualClock)
      people.push({ key: "time", name: word("Peak hours"), value: annualClock.label, info: pPct(annualClock.share) });
    const notes = [];
    let rows = [];
    const front = printFace === "art";
    const savings = sharePrefs.savings && (front || statSet === "usage")
      ? {
          key: "savings",
          name: word("Estimated savings with Model Routing"),
          n: dollars(d.routing.net, outLang),
          basis: word("{pct} below each group’s priciest model", { pct: savedPercent(d.routing, outLang) }),
        }
      : null;
    if (!front && statSet === "activity") {
      rows = Object.keys(statLabels.activity).flatMap((k) =>
        sharePrefs[k]
          ? [{ key: k, name: word(activityLabels[k]), n: pNum(k === "sessionDays" ? player.values.book.sessions : totalsOf[k]) }]
          : []
      );
      if (sharePrefs.mcp) notes.push(word("MCP via magpie"));
      if (player.values.memoryKeys.some((k) => sharePrefs[k])) notes.push(word("Memory since {day}", { day: stamp(memoryFirst) }));
    } else if (!front && statSet === "favorites") {
      rows = people;
    } else if (!front) {
      rows = lead.map((r) => ({ ...r, n: r.exact }));
      if (savings) {
        rows.push(savings);
        notes.push(savings.basis);
      }
      if (sharePrefs.days) rows.push({ key: "days", name: word("Active days"), n: pNum(d.days) });
      if (sharePrefs.calls) rows.push({ key: "calls", name: word("Model calls"), n: pNum(d.calls) });
      if (currency && d.billing.unpriced) notes.push(unpricedText(d.billing.unpriced, word, pNum));
    }
    const note = notes.join("   ·   ");
    const details = front
      ? [
          ...lead.map((r) => r.name + "  " + r.n),
          savings && savings.name + "  " + savings.n,
          savings?.basis,
          badge,
          ...people.map((r) => r.name + "  " + r.value),
        ]
      : rows.map((r) => [r.name, r.value || r.n, r.info].filter(Boolean).join("  "));
    const caption = ["magpie " + year, ...details, note].filter(Boolean).join("\n");
    return { lead, savings, caption, badge, people, rows, note, year: String(year) };
  }

  return {
    sharePrefs,
    costKnown,
    get look() {
      return look;
    },
    set look(value) {
      look = value;
    },
    formats,
    get format() {
      return format;
    },
    set format(value) {
      format = value;
    },
    compose,
    languages,
    get outLang() {
      return outLang;
    },
    set outLang(value) {
      outLang = value;
    },
    get cardDark() {
      return cardDark;
    },
    set cardDark(value) {
      cardDark = value;
    },
    mark,
    get statSet() {
      return statSet;
    },
    set statSet(value) {
      statSet = value;
    },
    get printFace() {
      return printFace;
    },
    set printFace(value) {
      printFace = value;
    },
    fields,
    money,
    studio,
    faceNames,
    looks,
    statsChoices,
    artFields,
    statLabels,
    available,
    large,
    exportTheme,
  };
}
