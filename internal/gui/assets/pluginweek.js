// the day in the reader's own calendar, which the daily pick turns on
function today() {
  const date = new Date();
  return Math.floor((date.getTime() - date.getTimezoneOffset() * 6e4) / 864e5);
}

// Trending's floor: a plugin needs this many new users in the week, so
// two or three people trying one out don't make a trend, and the list
// needs this many plugins to be shown at all
const NEW_LEAST = 3, TREND_LEAST = 3;

export function picks(listings, { usersOf, likesOf, freshOf = () => 0, hotOf, byHot, entryOf }) {
  const used = listings.filter((item) => usersOf(item) > 0).sort((left, right) =>
    usersOf(right) - usersOf(left) || likesOf(right) - likesOf(left) || byHot(left, right));
  const liked = listings.filter((item) => likesOf(item) > 0).sort((left, right) =>
    likesOf(right) - likesOf(left) || usersOf(right) - usersOf(left) || byHot(left, right));
  // with no counts from magpie (offline, or none yet), npm's downloads
  const downloaded = used.length ? [] : listings.filter((item) => !item.github && hotOf(item) > 0).sort(byHot);
  // the day's: one of the community's most used not installed yet, a
  // different one each day
  const eligible = (used.length ? used : downloaded).filter((item) => !item.github);
  if (!eligible.length) return null;
  let pool = eligible.filter((item) => item.community && !entryOf(item.package)).slice(0, 14);
  if (!pool.length) pool = eligible.slice(0, 14);
  const day = pool[today() % pool.length];
  // Trending: what is catching on, which Most used, led by the same few
  // plugins week after week, never shows. A plugin ranks by its new users
  // this week for each user it had before (five more counted, so a plugin
  // of one user who brought two friends doesn't lead), and only one at
  // least a fifth of whose users are new. What the day's pick and the
  // other two ranks show already is left out, so it adds what they don't.
  const shown = new Set([day, ...used.slice(0, 5), ...liked.slice(0, 5)]);
  const rise = (item) => freshOf(item) / (usersOf(item) - freshOf(item) + 5);
  let trending = listings.filter((item) => !shown.has(item) && freshOf(item) >= NEW_LEAST && freshOf(item) * 5 >= usersOf(item))
    .sort((left, right) => rise(right) - rise(left) || freshOf(right) - freshOf(left) || byHot(left, right)).slice(0, 5);
  if (trending.length < TREND_LEAST) trending = [];
  return { day, used: used.slice(0, 5), liked: liked.slice(0, 5), downloaded: downloaded.slice(0, 5), trending };
}

// The week's pick and its ranks, drawn into grid. plugins.js imports this
// file when its page is first drawn and draws them only once picks has
// answered, so they weigh nothing on the core; it hands over the helpers
// its cards are drawn with.
export function draw(grid, p, { opens, byline, showSource, logo, kindOf, usersOf, likesOf, freshOf = () => 0, hotOf, count, SHORT, actionFor, waitLine, detail, summary, sumIn }) {
  function hero(l) {
    const box = el("article", "pm-hero");
    opens(box, l);
    const top = el("div", "pm-htop");
    const who = el("div", "pm-who");
    const nm = el("div", "pm-name");
    nm.append(el("b", "", l.name));
    window.pluginRisk?.(nm, l);
    who.append(nm, byline(l));
    const lg = logo(l.icon || l.npm?.icon, true, kindOf(l));
    lg.classList.add("hero");
    top.append(lg, who);
    const stats = el("div", "pm-stats");
    const stat = (v, k) => { const s = el("div", "pm-stat"); s.append(el("b", "", v), el("span", "", k)); stats.append(s); };
    const u = usersOf(l);
    if (u) stat(count(u), t("Users"));
    if (hotOf(l) || !u) stat(count(hotOf(l)), t("Downloads last week"));
    stat(t(SHORT[kindOf(l)]), t("Kind"));
    if (l.npm?.version) stat("v" + l.npm.version, t("Version"));
    const acts = el("div", "pm-hact");
    const more = el("button", "pm-act ghost", t("Details"));
    more.type = "button";
    more.onclick = (ev) => { ev.stopPropagation(); detail(l); };
    acts.append(actionFor(l.package, l.name, l), more);
    box.append(el("div", "pm-eyebrow", t("Today's pick")), top);
    showSource(box, l);
    const sum = sumIn(el("p", "pm-hsum", summary(l)), l);
    box.append(sum, stats, acts);
    waitLine(sum.previousSibling, l.package);
    return box;
  }
  function rankList(title, note, list, line) {
    const box = el("div", "pm-rank");
    const h = el("div", "pm-rhead");
    h.append(el("b", "", title), el("span", "", note));
    box.append(h);
    list.forEach((l, i) => {
      const row = el("div", "pm-rrow");
      opens(row, l);
      const who = el("div", "pm-rwho");
      const ln = el("span");
      window.pluginRisk?.(ln, l);
      ln.append(ln.firstChild ? " " : "", line(l));
      who.append(el("b", "", l.name), ln);
      waitLine(who.firstChild, l.package);
      showSource(who, l);
      row.append(el("span", "pm-rnum", String(i + 1)), logo(l.icon || l.npm?.icon, false, kindOf(l)), who, actionFor(l.package, l.name, l));
      box.append(row);
    });
    return box;
  }
  grid.append(hero(p.day));
  if (p.used.length) grid.append(rankList(t("Most used"), t("in magpie, last week"), p.used, (l) => t(SHORT[kindOf(l)]) + " · " + t("{n} use it", { n: count(usersOf(l)) })));
  else grid.append(rankList(t("Most downloaded"), t("last week, on npm"), p.downloaded, (l) => t(SHORT[kindOf(l)]) + " · ↓" + t("{n}/week", { n: count(hotOf(l)) })));
  if (p.liked.length) grid.append(rankList(t("Most liked"), t("liked in magpie"), p.liked, (l) => "♥ " + count(likesOf(l)) + " · " + t(SHORT[kindOf(l)])));
  if (p.trending?.length) grid.append(rankList(t("Trending"), t("rising fastest this week"), p.trending, (l) => t(SHORT[kindOf(l)]) + " · " + t("+{n} this week", { n: count(freshOf(l)) })));
  const cards = grid.children.length;
  if (cards === 2) grid.classList.add("two");
  if (cards === 4) grid.classList.add("four");
}
