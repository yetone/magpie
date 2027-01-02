// The catalog of what can be added as a provider: Partners, Subscriptions,
// From plugins, Vendors, Relays and the rest, each a section of tiles. It is
// drawn in two places: under the Providers page's own list (#pvBelow), where
// scrolling on past the last provider reaches it (yetone: 直接往下滑动就能够
// 看到的，而不是必须要点击一下右上角的添加供应商) and Add provider glides to
// (toCatalog, at the end), and in the add sheet, over the page: with no
// provider yet, and from the pages that bring the reader here to add one.
// app.js imports this with the editor's scripts (advMod) and waits for it
// before the page first draws, so neither place ever shows late, and it
// weighs nothing on the core.

// What each place has done with the partners: the ones counted as shown, and
// when their light started. The sheet's are an opening's; the list's
// count is a visit's to the page, and its light a run's of the app, as the
// page is opened far more often than the sheet.
let sheetAt = { counted: new Set(), shone: 0 };
const belowAt = { below: true, counted: new Set(), shone: 0 };

// shinePartners: a hairline of light runs once round the Partners heading
// and, at the same time, round its tiles, when the sheet opens, as the
// reader reaches it (the owner picked it, of three; 标题跟这一块要一起播放).
// Once an opening: a search ends it, and a reload that draws the catalog
// again under way (the page's answers coming in as the sheet opens from
// Agents) carries it on from where it was.
const LIGHT = 1800; // .lit's in app.css
function shinePartners(k, grid, at) {
  const gone = at.shone && Math.max(1, performance.now() - at.shone);
  if (gone > LIGHT || calm()) return;
  for (const x of [k, grid]) {
    x.classList.add("shine");
    x.append(el("i", "glow"), el("i", "ring"));
    if (!gone) continue;
    for (const i of x.querySelectorAll(":scope > i")) i.style.animationDelay = -gone + "ms";
    x.classList.add("lit");
  }
  if (gone) return;
  const seen = new IntersectionObserver(([en]) => {
    // a redraw's new heading takes over from this one
    if (!k.isConnected) return seen.disconnect();
    if (!en.isIntersecting) return;
    // passing by in a glide: seen once it lands, the page at rest
    if (gliding) return void gliding.push(() => { seen.unobserve(k); seen.observe(k); });
    seen.disconnect();
    if (at.shone) return;
    at.shone = performance.now();
    k.classList.add("lit");
    grid.classList.add("lit");
  }, { root: $("#view-providers"), threshold: 1 });
  seen.observe(k);
}

// pickRow is one row of the catalog: an icon and a name, nothing framing
// them; what more there is to say goes in its title.
function pickRow(ic, name, cls = "") {
  const b = el("button", "tile" + cls);
  b.dataset.pick = name; // the dialog it opens folds back into it, re-rendered
  const nm = el("span", "nm");
  nm.append(el("span", "n", name));
  b.append(icon(ic), nm);
  return b;
}

// morePluginsTile: the catalog's way to the Plugins tab, where more
// subscriptions are, each signed in to by a plugin
function morePluginsTile() {
  const b = el("button", "tile more-plugins");
  b.dataset.pick = "plugins";
  const nm = el("span", "nm");
  nm.append(el("span", "n", t("More in Plugins")));
  const ic = el("span", "puzzle");
  ic.append(svg(PUZZLE, 15, 1.4));
  b.append(ic, nm, svg(CHEV_R, 11, 1.6));
  b.title = t("Subscriptions magpie doesn't sign in to itself: install a plugin for one in the Plugins tab");
  b.onclick = () => openPlugins();
  return b;
}

// pluginsAsk: a search's last row, whatever it found: what the reader wants
// may be a plugin's (yetone: 如果没有找到满意的，那么让大家去插件里去搜索供应商),
// so it opens Plugins on the same words
function pluginsAsk(q) {
  const b = el("button", "plugins-ask");
  b.type = "button";
  b.dataset.pick = "plugins";
  const lead = el("span", "lead"), say = el("span", "say"), act = el("span", "act", t("Search Plugins for “{q}”", { q }));
  say.append(el("span", "", t("Not what you're looking for?")), act);
  act.title = act.textContent;
  lead.append(svg(PUZZLE, 16, 1.4), say);
  b.append(lead, svg(CHEV_R, 11, 1.6));
  b.onclick = () => openPlugins(q);
  return b;
}

// a row already added: a green dot after its name, and how many accounts
// when a subscription has more than one
function markAdded(b, n = 1) {
  b.classList.add("added");
  const nm = b.querySelector(".nm");
  nm.append(el("span", "have"));
  if (n > 1) nm.append(el("span", "cnt", String(n)));
}

// the catalog names a row without what its title tells: a subscription's
// plan in brackets, a preset's long name
const shortName = (name) => name.replace(/\s*[(（][^()（）]*[)）]\s*$/, "") || name;

// the first provider made from a preset, which may not have the preset's id
const presetProvider = (pr) => providers.providers.find((p) => p.preset === pr.id) || providers.providers.find((p) => p.id === pr.id);

// pairTile is a vendor's global and China presets as one row; the editor
// switches between them. A click adds the one not added yet, or opens the
// provider when both are.
function pairTile(pr, cn) {
  const both = [pr, cn];
  const b = pickRow(pr.icon || "generic", shortName(pr.short || pr.name), both.some((x) => editing?.preset === x.id) ? " on" : "");
  const added = both.filter((x) => x.added);
  b.title = both.map((x) => t(x === pr ? "Global" : "China") + " " + hostOf(x.chat || x.responses || x.anthropic) + (x.added ? " · " + t("Added") : "")).join("\n");
  if (added.length) markAdded(b);
  const next = both.find((x) => !x.added);
  b.onclick = () => reEdit(next ? { preset: next.id } : presetProvider(pr)?.id ?? pr.id);
  return b;
}

// subTile adds a subscription: one more account when the agent has some.
function subTile(x) {
  const have = providers.providers.find((p) => p.account?.agent === x.agent);
  const n = have ? (have.account.logins?.length || 1) : 0;
  const b = pickRow(x.icon, shortName(x.name), signing?.agent === x.agent ? " on" : "");
  b.title = t("{name} subscription", { name: x.name }) + " · " + x.plans;
  if (x.hint) b.title += "\n" + t(x.hint);
  // deprecated: badged (one with no account isn't offered here)
  if (!x.plugin && deprecatedSub(x.agent) && n) {
    b.querySelector(".nm").append(deprecatedBadge());
    b.title += "\n" + t("Deprecated") + " · " + t(DEPRECATED_WHY);
  }
  window.riskMark?.(b.querySelector(".nm"), x.agent);
  if (n) {
    markAdded(b, x.single ? 1 : n);
    b.title += "\n" + (x.single ? t("Signed in") : t(n === 1 ? "1 account" : "{n} accounts", { n })) + " · " + t(x.single ? "signed in · click to switch account" : "click to add another account");
  }
  b.onclick = (e) => signInFrom(e, scrollOnPurpose(e, 3000), x.agent, { where: 1 });
  return b;
}

function tile(pr) {
  const b = pickRow(pr.icon || "generic", pr.short || pr.name, editing?.preset === pr.id ? " on" : "");
  if (pr.sponsored) b.querySelector(".nm").append(el("span", "badge", t("sponsored")));
  b.title = (pr.short ? pr.name + " · " : "") + (pr.note ? t(pr.note) : hostOf(pr.chat || pr.responses || pr.anthropic));
  if (pr.added) {
    markAdded(b);
    b.title = t("{name} is already added — open it", { name: pr.name });
    const have = presetProvider(pr);
    b.onclick = () => reEdit(have?.id ?? pr.id);
  } else {
    b.onclick = () => reEdit({ preset: pr.id });
  }
  return b;
}

// partners new when they were drawn, each dotted until opened, this run; a
// dot scales in once, in the sheet (under the list it would do so unseen)
const newPartnerTiles = new Set(), newPartnerDotsIn = new Set();

// a partner's row: its own section says it is sponsored, so no badge; its
// tagline goes on a quiet line under the name, where it is read, not only
// in the title (yetone: 上 A 方案)
function partnerTile(pr, at) {
  const b = tile({ ...pr, sponsored: false, note: "" });
  const note = partnerNote(pr);
  if (note) {
    const n = b.querySelector(".nm .n");
    const col = el("span", "col");
    n.replaceWith(col);
    col.append(n, el("span", "sub", note));
    b.classList.add("two");
  }
  if (pr.added) return b;
  const open = b.onclick;
  b.onclick = (e) => { newPartnerTiles.delete(pr.id); countPartner("opened", [pr.id]); open(e); };
  if (newPartnerTiles.has(pr.id)) {
    const d = el("span", "new-dot" + (at.below || newPartnerDotsIn.has(pr.id) ? "" : " in"));
    newPartnerDotsIn.add(pr.id);
    // a hidden dot's animation starts over when shown again
    d.addEventListener("animationend", (e) => { if (e.animationName === "new-dot-ring") d.classList.remove("in"); });
    d.setAttribute("role", "img");
    d.setAttribute("aria-label", t("New"));
    b.querySelector(".nm").append(d);
  }
  b.title = pr.name + (note ? " · " + note : "") + "\n" + hostOf(pr.chat || pr.responses || pr.anthropic);
  return b;
}

// partnersSeen: the partners of ids are in front of the reader. Each is
// counted once an opening of the sheet or a visit to the page, however often
// it is drawn, and is new no more (provider.NoticePartners).
function partnersSeen(ids, at) {
  const fresh = ids.filter((id) => !at.counted.has(id));
  for (const id of fresh) at.counted.add(id);
  countPartner("shown", fresh);
  for (const p of providers.presets) if (p.kind === "partner" && at.counted.has(p.id)) p.new = false;
  markNewPartners();
}

// Under the list a partner is shown when its tile is scrolled to, at least
// half of it, not when it is drawn: the list may be far longer than the
// window. Left watched once seen, so the page left and come back to, which
// may draw nothing, counts a new visit.
const inSight = new IntersectionObserver((es) => {
  const ids = es.filter((e) => e.isIntersecting && e.intersectionRatio >= .5 && e.target.isConnected).map((e) => e.target.dataset.partner);
  if (ids.length) partnersSeen(ids, belowAt);
}, { root: $("#view-providers"), threshold: .5 });
new MutationObserver(() => {
  if (!$("#view-providers").hidden) return;
  belowAt.counted.clear();
  belowAsked = false;
  foldBelow();
}).observe($("#view-providers"), { attributeFilter: ["hidden"] });

// drawCatalog draws the sections that say query into tiles, and is whether
// there were any. at: the place, the add sheet unless told.
window.drawCatalog = function (tiles, query, at = sheetAt) {
  tiles.replaceChildren();
  const f = query.trim().toLowerCase();
  if (f && at.shone) at.shone = -Infinity; // a search ends the light
  // the note is found in the words it is shown in, too (远程 for Remote magpie)
  const hit = (pr) => !f || pr.name.toLowerCase().includes(f) || pr.id.includes(f) || hostOf(pr.chat || pr.responses || pr.anthropic).includes(f) || (pr.note || "").toLowerCase().includes(f) || (pr.note ? t(pr.note).toLowerCase().includes(f) : false);
  // a section: its name, what it is in a word, and its rows, three to a line
  const section = (title, hint) => {
    const k = el("div", "kind");
    k.append(el("b", "", t(title)));
    if (hint) k.append(el("span", "", t(hint)));
    const grid = el("div", "grid");
    // what the rows say is magpie's or a vendor's, the same for everyone, so
    // Hide accounts leaves it: a plan of Google's is called Standard, and so
    // may a provider of the user's be. A sign-in under way, with its account,
    // stands under the grid
    grid.dataset.noPii = "";
    tiles.append(k, grid);
    return grid;
  };
  // the sign-in under way, under its section's tiles. Under the list, one
  // an open editor started is that editor's
  const signIn = (xs) => {
    const w = !(at.below && editing !== null) && xs.find((x) => signing?.agent === x.agent);
    if (w) tiles.append(renderSigning(w));
  };
  let any = false;
  // one moved onto its plugin stays where it was, signing in through it;
  // a deprecated one whose plugin is installed is that plugin's row alone
  // (ARNO on Discord: Qoder CN twice), and one with no account isn't
  const named = (x) => !f || x.name.toLowerCase().includes(f) || x.agent.includes(f) || "subscription".includes(f);
  const subs = SUBS.filter((x) => !(replacedSub(x.agent) || unusedSub(x.agent)) || signing?.agent === x.agent).map((x) => subOf(x.agent)).filter(named);
  // partners pay to be listed first, under a heading that says so; who
  // they are comes from usemagpie.ai (internal/provider/partners.go), and
  // each may name the languages it is shown in
  const partners = providers.presets.filter((p) => p.kind === "partner" && partnerShown(p) && (hit(p) || partnerNote(p).toLowerCase().includes(f)));
  if (partners.length) {
    any = true;
    const grid = section("Partners", "magpie's sponsors");
    const k = grid.previousElementSibling;
    // the heading's row ends in the way to join them, usemagpie.ai's own
    // "Become a sponsor"
    const head = el("div", "kind-row");
    const join = el("button", "sponsor-me");
    join.type = "button";
    join.append(svg(HEART, 12, 1.4), el("span", "", t("Become a sponsor")));
    join.onclick = askSponsor;
    k.replaceWith(head);
    head.append(k, join);
    shinePartners(k, grid, at);
    // a new one's tile keeps a dot until opened (partnerTile)
    for (const p of partners) if (p.new && !p.added) newPartnerTiles.add(p.id);
    for (const pr of partners) {
      const b = partnerTile(pr, at);
      b.dataset.partner = pr.id;
      grid.append(b);
      if (at.below) inSight.observe(b);
    }
    // under the list, the ones this visit has counted already
    partnersSeen(partners.map((p) => p.id).filter((id) => !at.below || at.counted.has(id)), at);
  }
  // under the list, what comes after the partners folds away (foldBelow)
  if (at.below) {
    const more = el("div");
    more.id = "pvMore";
    tiles.append(more);
    tiles = more;
  }
  if (subs.length) {
    any = true;
    const grid = section("Subscriptions", "sign in, no key");
    for (const x of subs) grid.append(subTile(x));
    if (!f) grid.append(morePluginsTile());
    signIn(subs);
  }
  const plugged = pluginSubs().filter((x) => !(movedSub(x.agent) && SUBS.some((y) => y.agent === x.agent))).filter((x) => !f || x.name.toLowerCase().includes(f) || x.agent.includes(f) || "plugin".includes(f));
  if (plugged.length) {
    any = true;
    const grid = section("From plugins", "signed in by an OpenCode plugin or a pi package");
    for (const x of plugged) grid.append(subTile(x));
    signIn(plugged);
  }
  // the removed ones the user asked not to be reminded of, each with its
  // two ways out side by side: added back as it was, or signed out for
  // good (#694, mintonight: no menu to open first, and no "Don't show
  // here": hiding one left its sign-in where it was). One hidden before
  // (#116) is listed with the rest.
  const gone = (providers.excluded || []).filter((x) => x.quiet && x.provider && (!f || x.agentName.toLowerCase().includes(f) || x.agent.includes(f)));
  if (gone.length) {
    any = true;
    const grid = section("Removed from magpie", "still signed in");
    for (const x of gone) {
      const r = el("div", "tile removed");
      r.dataset.pick = "removed:" + x.provider; // not the subscription's own row, named alike
      const nm = el("span", "nm");
      nm.append(el("span", "n", x.agentName));
      const back = el("button", "text action", t("Add it back"));
      back.title = t("its accounts and model picks as they were");
      back.onclick = (e) => { e.stopPropagation(); providerAction("show", { id: x.provider }, t("{name} added back", { name: x.agentName })); };
      const out = el("button", "text action danger", t("Sign out…"));
      out.title = t("magpie forgets its accounts; adding it again signs in afresh");
      out.onclick = (e) => { e.stopPropagation(); forgetAsk("askForgetAccount", x); };
      const acts = el("span", "acts");
      acts.append(back, out);
      r.append(icon(x.agentIcon), nm, acts);
      grid.append(r);
    }
  }
  // another computer's magpie is no relay: a heading of its own, after
  // this machine's (Avalon on Discord didn't find it among the relays)
  for (const [kind, title, hint] of [["vendor", "Vendors", "the makers' own APIs"], ["relay", "Relays", "one key, many vendors"], ["local", "On this machine", ""], ["remote", "Another computer's magpie", "shared on its network"]]) {
    // a vendor's China endpoint is a preset of its own: one row with the global one
    const rows = providers.presets.filter((p) => p.kind === kind && !globalOf(p))
      .map((p) => [p, chinaOf(p)]).filter(([p, cn]) => hit(p) || (cn && hit(cn)));
    if (!rows.length) continue;
    any = true;
    const grid = section(title, hint);
    for (const [pr, cn] of rows) grid.append(cn ? pairTile(pr, cn) : tile(pr));
  }
  // one only a plugin signs in to has nothing to say here but the way there
  if (!any && !at.below && !SUBS.some((x) => unusedSub(x.agent) && named(subOf(x.agent)))) {
    const none = el("div", "none");
    none.append(t("Nothing called “{q}”. ", { q: query.trim() }));
    const b = el("button", "link", t("Add it as a custom provider"));
    b.onclick = () => reEdit({ custom: true });
    none.append(b);
    tiles.append(none);
  }
  if (f && !at.below) tiles.append(pluginsAsk(query.trim()));
  return any;
};

// catalogTools: a provider that is in no catalog, by its address, and the
// ones other apps have
window.catalogTools = function () {
  const c = el("button", "text custom" + (editing?.custom ? " on" : ""));
  c.append(svg(PLUS, 11, 1.8), t("Custom provider"));
  c.dataset.pick = "custom";
  c.title = t("any OpenAI or Anthropic compatible URL");
  c.onclick = () => reEdit({ custom: true });
  const imp = el("button", "text", t("Import…"));
  imp.dataset.pick = "import";
  imp.title = t("Bring over providers set up in other apps");
  imp.onclick = openImportApps;
  return [c, imp];
};

// The catalog under the list folds by its head (chen on Discord), and stays
// so from run to run; it starts open. The partners aren't part of the fold:
// they pay to be seen, and the owner put the catalog there for them. Nor are
// the head's two tools, which dockTools measures. A search, and a sign-in
// under way, show what is folded for as long as they last, and Add provider,
// which glides here, until the page is left; none of them changes the choice.
let belowFolded = false, belowAsked = false;
try { belowFolded = localStorage.getItem("magpie.addBelowFolded") === "1"; } catch {}
function foldBelow() {
  const fold = $("#foldBelow"), more = $("#pvMore");
  if (!fold) return;
  const held = !!pvQuery || !!more.querySelector(".signing");
  more.hidden = !held && belowFolded && !belowAsked;
  fold.disabled = held;
  fold.setAttribute("aria-expanded", String(!more.hidden));
  fold.title = held ? "" : t(more.hidden ? "Expand" : "Collapse");
}
function belowHead() {
  const fold = el("button", "fold");
  fold.type = "button";
  fold.id = "foldBelow";
  fold.setAttribute("aria-controls", "pvMore");
  fold.append(el("span", "label", t("Add a provider")), svg(CHEV_R, 11, 1.6));
  fold.onclick = () => {
    belowFolded = !$("#pvMore").hidden;
    belowAsked = false;
    try { localStorage.setItem("magpie.addBelowFolded", belowFolded ? "1" : "0"); } catch {}
    foldBelow();
  };
  return fold;
}

// drawBelow draws the catalog under the Providers list, or takes it away:
// while the sheet has the page, and where there is no list to be under (none
// added yet is the sheet's; a providers.json that can't be read refuses
// changes). It has no search of its own: the page's one above narrows it
// with the list, and it goes when that finds nothing in it. A search's way
// to Plugins (pluginsAsk) is under it, and stays when it goes.
let belowQuery = "";
window.drawBelow = function () {
  const box = $("#pvBelow"), ask = $("#pvAsk"), active = document.activeElement, onAsk = ask.contains(active);
  // drawn again, it gives the focus back to the tile, or the head, that had it
  const pick = box.contains(active) && active.closest("[data-pick]")?.dataset.pick, onFold = active?.id === "foldBelow";
  if (dock.childElementCount && !dock.inert) fillDock();
  if (!adding) sheetAt = { counted: new Set(), shone: 0 };
  belowQuery = pvQuery;
  inSight.disconnect();
  box.replaceChildren();
  ask.replaceChildren();
  box.hidden = ask.hidden = true;
  if (adding || !providers.providers.length || providers.fileError) return;
  if (pvQuery) {
    ask.append(pluginsAsk($("#pvQ").value.trim()));
    ask.hidden = false;
    if (onAsk) ask.firstChild.focus(NO_SCROLL);
  }
  if (!providers.presets?.length) return;
  const head = el("div", "row-head"), tools = el("span", "add-tools"), tiles = el("div", "tiles");
  tools.append(...catalogTools());
  head.append(belowHead(), el("span", "grow"), tools);
  box.setAttribute("aria-label", t("Add a provider"));
  box.append(head, tiles);
  box.hidden = !drawCatalog(tiles, pvQuery, belowAt);
  foldBelow();
  if (onFold) $("#foldBelow").focus(NO_SCROLL);
  if (pick && $("#modal").hidden) box.querySelector(`[data-pick="${CSS.escape(pick)}"]`)?.focus(NO_SCROLL);
};
// findBelow: the page's search changed (findProviders)
window.findBelow = () => {
  if (belowQuery === pvQuery) return;
  drawBelow();
  dockTools();
};

// The catalog's two tools dock into the page's held head, before Add
// provider, once their own row has gone under it, and are given back as it
// comes out again (yetone: 向上滚动这两个按钮消失之后，为什么不会自动吸附到这个
// Header上). They are a second pair: the row keeps its own, so the page's
// height never changes and nothing under the pointer moves. What stands
// before them in the head slides over, and they come up into the room it
// made. The dock is empty while it is away, so a dialog folds back into the
// button that is there. addfloat.js asks at every scroll, resize and redraw.
const dock = el("span", "pv-dock");
dock.id = "pvDock";
dock.hidden = true;
$("#addProvider").before(dock);
function fillDock() {
  const pick = dock.contains(document.activeElement) && document.activeElement.dataset.pick;
  dock.replaceChildren(...catalogTools());
  dock.fitted = "";
  if (pick) dock.querySelector(`[data-pick="${pick}"]`).focus(NO_SCROLL);
}
// fitDock: the head stays as tall as it is without them. Where the words
// don't fit, the least needed go first (app.css, .pv-head[data-dock]):
// Custom provider is Custom, Hide accounts its eye, Add provider its plus.
// Whether they fit at all is what it says. Asked at every scroll, it lays
// out again only for another width, other words or a neighbour that grew.
let dockNo = "";
function fitDock(head) {
  const key = head.clientWidth + lang, custom = dock.firstElementChild;
  const fits = () => head.offsetHeight <= dock.tall && $("#pvQ").offsetLeft >= 0;
  if (dock.fitted === key && fits()) return true;
  if (!custom || dockNo === key) return false;
  const words = (short) => {
    custom.lastChild.data = t(short ? "Custom" : "Custom provider");
    custom.ariaLabel = short ? t("Custom provider") : null;
  };
  dock.hidden = true;
  delete head.dataset.dock;
  dock.tall = head.offsetHeight;
  dock.hidden = false;
  for (const step of [0, 1, 2, 3]) {
    if (step < 2) words(step);
    head.dataset.dock = step;
    head.style.setProperty("--dock-w", Math.ceil(dock.getBoundingClientRect().width) + "px");
    if (fits()) return dock.fitted = key, true;
  }
  delete head.dataset.dock;
  dockNo = key;
  return false;
}
window.dockTools = function () {
  const head = $("#pvHead"), row = $("#pvBelow .add-tools"), was = !dock.hidden && !dock.inert;
  const r = row?.getClientRects()[0], under = head.getBoundingClientRect().bottom;
  // in as the row is half covered, out as it is nearly clear: a scroll
  // resting between the two turns nothing back and forth
  let on = !!r && under > 0 && (was ? r.top < under - 4 : r.top + r.height / 2 < under);
  if (on && was && fitDock(head) || !on && !was) return;
  const rest = [...head.children].filter((x) => x !== dock && x.getClientRects().length), box = (x) => x.getBoundingClientRect();
  const from = rest.map(box), still = calm() || !r, at = [dock.offsetLeft, dock.offsetTop];
  for (const x of [dock, ...rest]) for (const a of x.getAnimations()) if (a.id === "dock") a.cancel();
  dock.style.translate = "";
  if (on) {
    dock.inert = false;
    fillDock();
    on = fitDock(head);
  }
  if (!on) {
    // the keyboard goes on from the same button in the row
    const pick = dock.contains(document.activeElement) && document.activeElement.dataset.pick;
    if (pick && r) row.querySelector(`[data-pick="${pick}"]`).focus(NO_SCROLL);
    dock.inert = true;
    delete head.dataset.dock;
    // out of the head's row at once, fading where it was
    dock.style.translate = at.join("px ") + "px";
  }
  const go = (x, frames, o) => { const a = x.animate(frames, o); a.id = "dock"; return a; };
  // each neighbour goes over from where it was, held by the side it keeps
  // (Add provider's is its right); one that is wider again opens to it
  let moved = false, wider = false;
  rest.forEach((x, i) => {
    const now = box(x), side = x.id === "addProvider" ? "right" : "left", by = from[i][side] - now[side], more = Math.max(0, now.width - from[i].width);
    if (Math.abs(by) < 1 && more < 1) return;
    moved ||= Math.abs(by) >= 1;
    wider ||= more >= 1;
    const cut = (px) => side === "left" ? `inset(-4px ${px || -4}px -4px -4px)` : `inset(-4px -4px -4px ${px || -4}px)`;
    if (!still) go(x, [{ transform: `translateX(${by}px)`, clipPath: cut(more) }, { transform: "none", clipPath: cut(0) }], { duration: 220, easing: "cubic-bezier(.77, 0, .175, 1)" });
  });
  const easing = "cubic-bezier(.23, 1, .32, 1)", away = { opacity: 0, transform: still ? "none" : "translateY(8px)" }, here = { opacity: 1, transform: "none" };
  if (on) return go(dock, [away, here], { duration: 160, delay: moved && !still ? 130 : 0, fill: "backwards", easing });
  const gone = () => { dock.hidden = true; dock.replaceChildren(); };
  if (was && r && !(still && wider)) go(dock, [here, away], { duration: 120, easing }).onfinish = gone;
  else gone();
};

// toCatalog: Add provider glides the page down to the catalog under the list
// (yetone: 点击这个按钮应该是特别丝滑地滚动到下面。动画要特别令人舒适), its
// head under the page's held one, or as far as the page goes. It is whether
// the catalog is there to go to; where it isn't, the sheet opens. A search
// that finds providers and nothing to add is put away first; one that finds
// neither is the sheet's, which offers the words as a custom provider.
//
// The glide crosses a list of any length, two thousand pixels of rows for
// seventeen providers, so it isn't the short moves' curve: over 700ms the
// app's strong ease-in-out is nearly still, then goes by at 230px a frame,
// where rows are only flicker. This is the minimum-jerk curve, how a hand
// moves to a place: speed and acceleration start and end at nothing, and the
// fastest frame is under half of that. Time is bent (t^.8) so that it answers
// the press by the second frame and spends longer settling. It takes longer
// the further it goes, 360 to 900ms. A frame that comes late is a pause, not
// a leap. A wheel, a touch, a press or a scroll key on the way takes over.
// Reduced motion goes there at once.
let gliding = null; // what waits for the glide on its way to land
const ease = (x) => { const t = x ** .8; return t ** 3 * (10 - 15 * t + 6 * t * t); };
window.toCatalog = function (e) {
  const view = $("#view-providers"), box = $("#pvBelow");
  // pressed again on the way: it goes on, the page's to scroll still (a
  // click ends that, and the glide was put back frame by frame)
  if (gliding) return scrollOnPurpose(e, 2500), true;
  if (box.hidden && pvQuery && $("#pvNone").hidden) {
    $("#pvQ").value = pvQuery = "";
    findProviders();
  }
  if (box.hidden || !scrollOnPurpose(e, 2500)) return false;
  // it promises something to add: what is folded opens before the way there
  // is measured
  belowAsked = true;
  foldBelow();
  // where the page's scroll puts the head, asked again at every frame: a
  // row above it may grow on the way (a balance come in)
  const place = () => {
    const head = box.firstElementChild, room = parseFloat(getComputedStyle(head).scrollMarginTop) || 0;
    const at = view.scrollTop + head.getBoundingClientRect().top - view.getBoundingClientRect().top - view.clientTop - room;
    return Math.max(0, Math.min(at, contentEnd(view) - view.clientHeight));
  };
  const way = place() - view.scrollTop, ms = Math.max(360, Math.min(900, 320 + Math.abs(way) * .2));
  const stop = new AbortController(), wait = gliding = [];
  const over = (landed) => {
    stop.abort();
    gliding = null;
    if (landed) {
      arrived(view);
      // the next Tab is the catalog's first
      if (!box.hidden && $("#modal").hidden && !view.hidden) box.focus(NO_SCROLL);
    }
    for (const f of wait) f();
  };
  if (calm() || Math.abs(way) < 2) {
    if (Math.abs(way) >= 2) view.scrollTop = place();
    over(true);
    return true;
  }
  const on = { capture: true, passive: true, signal: stop.signal };
  // a double click's second press is still the button's
  for (const k of ["wheel", "touchstart", "pointerdown"]) addEventListener(k, (x) => { if (!x.target.closest?.("#addProvider")) over(false); }, on);
  addEventListener("keydown", (k) => { if (SCROLL_KEYS.has(k.key)) over(false); }, on);
  // each frame takes its share of what is left on screen, so a page that
  // grew under way is glided over too
  let was = 0, first = 0, spent = 0, left = 1;
  const step = (now) => {
    if (stop.signal.aborted) return;
    // the page left, or the list drawn with no catalog under it
    if (view.hidden || box.hidden) return over(false);
    first ||= now;
    spent += was ? Math.min(now - was, 48) : 0;
    was = now;
    const p = now - first > 2000 ? 1 : Math.min(1, spent / ms);
    const to = place(), rest = 1 - ease(p);
    view.scrollTop = Math.round(to - (to - view.scrollTop) * rest / left);
    left = rest;
    if (p < 1) requestAnimationFrame(step);
    else over(true);
  };
  requestAnimationFrame(step);
  return true;
};
