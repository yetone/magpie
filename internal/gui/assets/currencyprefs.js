// Settings › Usage › Allowance reads and Claude's own, Currency, its Totals in row, Day
// starts at, and Advanced's Background refresh, Menu bar currency,
// Allowance card details and In without cache, and Advanced's Time zone
// through timezone.js. app.js imports
// this when Settings draws its usage prefs (renderTrayUsage), so it weighs
// nothing on the core.

window.currencyPrefs = function currencyPrefs(s, keep) {
  // allowances read by magpie itself, or only when the user asks: at login
  // before a proxy app, a read by itself goes out direct (#1518)
  const reads = (key, cur) => segs([["", t("Automatic")], ["asked", t("When I ask")]], cur || "", (v) =>
    writingPrefs(api("settings/quota-reads", { [key]: v })).then((ns) => { prefs = state.settings = ns; renderSettings(); })
      .catch(settingsErr));
  $("#quotaReadsSegs").replaceChildren(reads("reads", s.quotaReads));
  // and Claude's alone (WhiCCX on X), with a Claude account and the others
  // read by themselves
  $("#claudeReadsRow").hidden = s.quotaReads === "asked" || !s.claudeUsers?.length;
  $("#claudeReadsSegs").replaceChildren(reads("claude", s.claudeReads));
  quotaEveryPref(s);
  const two = CURRENCIES.slice(0, 2).map(([id, name]) => [id, t(name)]);
  const pick = segs(CURRENCIES.map(([id, name]) => [id, t(name)]), s.currency || "usd", (v) => savePrefs({ ...keep, currency: v }));
  // "provider": each provider's costs in what it sells in, every sum in
  // Totals in (onkashiko on X)
  $("#totalCurrencyRow").hidden = s.currency !== "provider";
  $("#totalCurrencySegs").replaceChildren(segs(two, s.totalCurrency || "usd", (v) => savePrefs({ ...keep, totalCurrency: v })));
  // the menu bar's and its tooltip's totals in a currency of their own, or
  // as the totals are (onkashiko on X): seldom changed, so under Advanced,
  // open when it is set
  $("#trayCurrencySegs").replaceChildren(segs([["", t("Same as totals")], ...two], s.trayCurrency || "", (v) => savePrefs({ ...keep, trayCurrency: v })));
  if (s.trayCurrency) $("#usageMore").open = true;
  cardDetailsPref(s, keep);
  cardColumnsPref(s, keep);
  // Requests' In without cache, and the hour a day starts at
  $("#inUncachedSegs").replaceChildren(segsOO(s.inUncached, (v) => savePrefs({ ...keep, inUncached: v })));
  if (s.inUncached) $("#usageMore").open = true;
  $("#dayStartSegs").replaceChildren(segs([...Array(7).keys()].map((h) => [h, h + ":00"]), s.dayStart || 0, (v) => savePrefs({ ...keep, dayStart: v })));
  modDraw("timeZonePref", () => import("./timezone.js"), () => timeZonePref(s, keep));
  const rate = s.fx?.rate, sub = $("#currencySub");
  const said = (id) => id === "provider" ? t("Each provider's costs in what it sells in: yuan for DeepSeek, Kimi, Zhipu and other Chinese vendors, dollars for the rest")
    : t("What a cost — the Usage page's, the tray panel's, the TUI's and the CLI's — is shown as; a vendor's own balance, already in its own currency, is never converted");
  sub.textContent = said(s.currency);
  // pointed at, each currency says its own (coldin04 on X)
  $("#currencySegs").replaceChildren(segsSay(pick, CURRENCIES.map(([id]) => said(id))));
  sub.title = rate ? t("1 USD = {rate} CNY{when}", { rate: rate.toFixed(2), when: s.fx.at ? " · " + (s.fx.stale ? t("last fetched {when}", { when: syncWhen(s.fx.at) }) : t("fetched {when}", { when: syncWhen(s.fx.at) })) : "" }) : "";
};

// how often magpie reads the allowances in the background, off unless set
// (Axel Burks on Discord): the menu bar and the alerts go by that reading
// too, and the tray panel shows it at once. Seldom changed, so under
// Advanced, open when it is on; none while allowances are read only when
// asked, which holds those reads.
const QUOTA_EVERY = [0, 5, 10, 15, 20, 30];
function quotaEveryPref(s) {
  const cur = s.quotaEvery || 0, name = (m) => m ? t("{n} min", { n: m }) : t("Off");
  $("#quotaEveryRow").hidden = s.quotaReads === "asked";
  const b = el("button", "proto pick" + (cur ? " set" : ""));
  b.type = "button";
  b.append(el("span", "", name(cur)), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, QUOTA_EVERY.map((m) => ({ v: m, name: name(m), literalName: true, note: "" })), cur, (v) => v !== cur &&
      writingPrefs(api("settings/quota-every", { every: v })).then((ns) => { prefs = state.settings = ns; renderSettings(); })
        .catch(settingsErr), "Background refresh");
  };
  $("#quotaEveryPick").replaceChildren(b);
  if (cur && s.quotaReads !== "asked") $("#usageMore").open = true;
}

// what an allowance card shows beside a window's reset time, which always
// stays, its row of resets with the Auto-use resets lines, and its Use
// credits line (settings.CardHide, Yi_timeL on X, who found the cards
// cluttered, then asked for the resets and the credits off too; app.js's
// resetsShown and creditsRow):
// every part ticked unless taken off; seldom changed, so under Advanced,
// open when one is off
const CARD_PARTS = [["pace", "Pace number"], ["whole", "Whole-window estimate"], ["cost", "Whole-window API price"], ["resets", "Resets"], ["credits", "Use credits"]];
function cardDetailsPref(s, keep) {
  const hide = s.cardHide || [], shown = CARD_PARTS.filter(([v]) => !hide.includes(v)).map(([v]) => v);
  const b = el("button", "proto pick" + (hide.length ? " set" : ""));
  b.type = "button";
  const words = shown.length === CARD_PARTS.length ? t("All") : !shown.length ? t("Reset time only")
    : shown.map((v) => t(CARD_PARTS.find(([p]) => p === v)[1])).join(" · ");
  b.append(el("span", "", words), svg(CHEV, 11, 1.6));
  b.title = words; // the whole list, where a narrow row ends it in …
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, CARD_PARTS.map(([v, name]) => ({ v, name, note: "" })), shown, (on) => {
      savePrefs({ ...keep, cardHide: CARD_PARTS.map(([v]) => v).filter((v) => !on.includes(v)) });
    }, "Shown on the cards");
  };
  $("#cardDetailsPick").replaceChildren(b);
  if (hide.length) $("#usageMore").open = true;
}

// how many of the Usage page's cards stand side by side, in every width of
// the window (settings.CardColumns, VIDDsys39 on X)
function cardColumnsPref(s, keep) {
  const cur = s.cardColumns || 0, name = (n) => n ? String(n) : t("Automatic");
  const b = el("button", "proto pick" + (cur ? " set" : ""));
  b.type = "button";
  b.append(el("span", "", name(cur)), svg(CHEV, 11, 1.6));
  b.onclick = (e) => {
    e.stopPropagation();
    if (b.classList.contains("open")) return closeProtoMenu();
    openProtoMenu(b, [0, 1, 2, 3, 4].map((v) => ({ v, name: name(v), literalName: true, note: "" })), cur, (v) => v !== cur && savePrefs({ ...keep, cardColumns: v }), "Allowance card columns");
  };
  $("#cardColumnsPick").replaceChildren(b);
  if (cur) $("#usageMore").open = true;
}
