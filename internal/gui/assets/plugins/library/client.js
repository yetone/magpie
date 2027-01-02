// Library: one set of instructions, MCP servers and skills, written into
// every agent that should have them (#29). magpie keeps the library in its
// own folder and writes each agent's files from it; what the user has in
// those files besides stays theirs, and every file is kept aside before
// magpie writes it. Everything shown here comes from /api/library.
//
// A page the Library plugin adds to the window (kernel.js): mount wires it
// up, open and relang read the library again, redraw draws it again as it
// is, and close, dirty and discard are what app.js asks of it before the
// reader leaves it.
// libKey: what the Library lists agents by, those hidden and those
// in view on the Agents page; app.js draws the Library again when it
// changes under it
function libKey() {
  return hiddenIds().join() + "|" + (state.agents?.length ? arrangeAgents().shown.map((a) => a.id).join() : "");
}


magpie.plugin("library", (ctx) => {
  // every check of the plugin's below is libHidden's; bare { id } checks
  // (Instructions rows, omp/pi views) look up covers and sharedBy on lib.agents
  const agentView = (id) => lib?.agents?.find((x) => x.id === id);
  const isHidden = (a) => libHidden(a?.covers || a?.sharedBy ? a : agentView(a?.id) || a);
  let page = null;
  let loading = null;    // the read open started, which server waits for

  let lib = null;        // the page, as /api/library gives it
  let taken = 0;         // how many times lib was set, for a read to tell a newer answer came first
  let wholeAt = 0;       // the last time it was set whole, not a part of it
  const partAt = {};     // when each key was last set by a part of the page
  let tab = "instructions";
  let shown = "";        // the tab the page last drew, which fades in only when it changes
  let fits = [];         // textareas to fit before the page is painted
  let tabPicked = false; // the reader picked the tab, here or before: with no agent the page opens on MCP otherwise
  try { const was = localStorage.getItem("magpie.libTab"); if (was) { tab = was; tabPicked = true; } } catch {}
  const texts = {};      // set → its shared instructions as typed, while not saved
  let openSet = null;    // the set of instructions opened to edit
  let addingSet = false; // a new set being named
  let removingSet = null; // a set whose Remove was clicked once
  // a set's sub-rules (library/instr_pack.go): each its own file beside the
  // agent's, linked from the main rule (噜噜噜~ on Discord)
  const subDrafts = {};  // set → { sub-rule's path → its text as typed, while not saved }
  const subTab = {};     // set → the sub-rule open in its editor, "" the main rule
  let addingSub = null;  // the set a sub-rule is being named for
  let removingSub = null; // "set\npath" of the sub-rule whose Remove was clicked once
  const previews = {};   // agent → what saving would write, as last asked
  const extras = {};     // agent → its own additions as typed, while not saved
  const projTexts = {};  // project dir → its own instructions as typed, while not saved
  const open = new Set(); // agents whose instructions row is open
  let probe = null;      // skills found at a source: { source, candidates, pick:Set, agents:Set }
  let probing = false;
  let checking = false;  // asking GitHub which skills it has changed
  let autoChecked = false; // the page checked by itself, as the server said it was due (#1449)
  let updatingAll = false; // Update all, picked from the bar's menu
  let regrouping = false; // the skills' repositories fetched to group them again
  // the same for the Claude plugins (library/plugin_check.go)
  let checkingPlugins = false, pluginsAutoChecked = false, updatingAllPlugins = false;
  let modal = null;      // what the library has open in the dialog
  const hid = new Set(); // the write failures the reader hid, by agent and what (#3745)

  // a pin, the title bar's (index.html #pin) at 16: a tool always given
  const PIN = "M8 11.33v3.34 M6 7.17a1.33 1.33 0 0 1-.74 1.19l-1.19.6a1.33 1.33 0 0 0-.74 1.2v.51a.67.67 0 0 0 .67.67h8a.67.67 0 0 0 .67-.67v-.51a1.33 1.33 0 0 0-.74-1.2l-1.19-.6A1.33 1.33 0 0 1 10 7.17v-2.5A.67.67 0 0 1 10.67 4a1.33 1.33 0 0 0 0-2.67H5.33a1.33 1.33 0 0 0 0 2.67.67.67 0 0 1 .67.67z";
  const GLYPH = {
    star: "M8 2.6l1.65 3.35 3.7.54-2.68 2.6.63 3.68L8 11.04l-3.3 1.73.63-3.68-2.68-2.6 3.7-.54z",
    cmd: "M3 4.5h10v7H3z M5.5 7l1.5 1.2-1.5 1.3 M8.5 9.5h2",
    // a line of activity: the MCP calls row and view
    pulse: "M2 8.5h2.6L6.2 4.5l2.6 7 1.8-4.2.9 1.2H14",
    // a triangle with a mark: a failed call
    warn: "M8 3 13.5 12.5h-11z M8 6.8v2.6 M8 11.1v.1",
    // two arrows closing on a line: billion-context folding a context
    fold: "M8 2v4 M6 4.2 8 6l2-1.8 M8 14v-4 M6 11.8 8 10l2 1.8 M3 8h10",
    // a box letting one line out: context-mode keeping tool output aside
    sandbox: "M3 2.5h10v7H3z M8 9.5v4 M6.3 11.8 8 13.5l1.7-1.7",
    web: "M8 2.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11z M2.5 8h11 M8 2.5c1.6 1.7 2.3 3.5 2.3 5.5S9.6 11.8 8 13.5 M8 2.5C6.4 4.2 5.7 6 5.7 8s.7 3.8 2.3 5.5",
    skill: "M4 2.5h6.5L12 4v9.5H4z M6 6h4 M6 8.5h4 M6 11h2.5",
    // the sidebar's Skills star (navicons.js NAV_SUB_IC.library.skills,
    // loaded later than this may draw): the Skill router row
    skills: "M8 3l1.4 3.6 3.6 1.4-3.6 1.4L8 13 6.6 9.4 3 8l3.6-1.4z",
    doc: "M4 2.5h5.5L12 5v8.5H4z M9.5 2.5V5H12",
    lock: "M5 7.5V5.5a3 3 0 0 1 6 0v2 M3.5 7.5h9v6h-9z",
    unlock: "M5 7.5V5.5a3 3 0 0 1 5.7-1.2 M3.5 7.5h9v6h-9z",
    edit: "M3 13l1.1-3.5L10.6 3a1.4 1.4 0 0 1 2 2L6.1 11.5z",
    link: "M6.2 9.8l3.6-3.6 M5 7.5L3.6 8.9a2.2 2.2 0 0 0 3.1 3.1L8.1 10.6 M11 8.5l1.4-1.4a2.2 2.2 0 0 0-3.1-3.1L7.9 5.4",
    folder: "M2.5 4h4l1.2 1.3h5.8v6.7h-11z",
    up: "M8 12.5v-9 M4.5 7 8 3.5 11.5 7",
    down: "M8 3.5v9 M4.5 9 8 12.5 11.5 9",
    trash: "M3.5 4.5h9 M6.5 4.5V3h3v1.5 M4.5 4.5l.6 8.5h5.8l.6-8.5",
    search: "M7 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8z M10 10l3 3",
    out: "M9.5 3.5h3v3 M12.5 3.5 7.5 8.5 M11 9.5v3H3.5V5h3",
    // a skill going over the skill router, not through it; kept out, the
    // router's ring has its dot. Never out's box and arrow: that opens a page
    past: "M2.5 7.9a5.6 5.6 0 0 1 10.6-1.6 M13.5 3v3.6H9.9 M8 9.1a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4z",
    pasts: "M2.5 7.9a5.6 5.6 0 0 1 10.6-1.6 M13.5 3v3.6H9.9 M8 9.1a2.2 2.2 0 1 0 0 4.4 2.2 2.2 0 0 0 0-4.4z M8 10.58a.72.72 0 1 0 0 1.44.72.72 0 0 0 0-1.44z",
    key: "M10 2.8a3.2 3.2 0 1 0 0 6.4 3.2 3.2 0 0 0 0-6.4z M7.8 8.2 3 13 M4.5 11.5 6 13",
    person: "M8 3a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5z M3.5 13.5c.6-2.4 2.3-3.6 4.5-3.6s3.9 1.2 4.5 3.6",
    back: "m9.5 4.5-3 3.5 3 3.5",
    // an arrow turning back: a skill going back where it came from
    hook: "M10.5 3.25v6.5a3 3 0 0 1-6 0V8.25 M3 9.75l1.5-1.5L6 9.75",
    // a person with a second, smaller one it hands work to
    subagent: "M6 3a2.2 2.2 0 1 0 0 4.4A2.2 2.2 0 0 0 6 3z M2 13c.5-2.2 2-3.4 4-3.4s3.5 1.2 4 3.4 M11.5 7.5a1.5 1.5 0 1 0 0 .01 M10.2 12.5c.3-1.3 1.1-2 2.3-2s1.6.5 1.9 1.4",
    // a slash in a key, as a command is typed
    command: "M4.5 3h7A1.5 1.5 0 0 1 13 4.5v7a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 3 11.5v-7A1.5 1.5 0 0 1 4.5 3z M9.6 5.4l-3.2 5.2",
    // a page with a ruled line and a check: a rule the agent keeps to
    rule: "M4 2.5h8v11H4z M6 5.5h4 M6 8h4 M6 10.8l1 1 2-2",
    // a clock with an arrow going back round it, as macOS draws backups
    backup: "M3.2 8.3a4.8 4.8 0 1 0 1.4-3.4 M2.8 2.9v2.4h2.4 M8 5.6V8.3l1.9 1.2",
    power: "M8 2.5v5 M4.7 4.6a4.8 4.8 0 1 0 6.6 0",
    x: "M4.5 4.5l7 7 M11.5 4.5l-7 7",
    // an eye, open and struck through: a section shown again, or hidden
    eye: "M2.3 8s2.1-3.9 5.7-3.9S13.7 8 13.7 8s-2.1 3.9-5.7 3.9S2.3 8 2.3 8z M8 6.5a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3z",
    eyeOff: "M2.3 8s2.1-3.9 5.7-3.9S13.7 8 13.7 8s-2.1 3.9-5.7 3.9S2.3 8 2.3 8z M8 6.5a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3z M3 13 13 3",
    // Reconnect: a server connected to anew
    reconnect: "M12.6 8a4.6 4.6 0 1 1-1.35-3.25 M11.6 2.4v2.6H9",
  };

  const tilde = (p) => (lib?.home && p?.startsWith(lib.home) ? "~" + p.slice(lib.home.length) : p || "");
  // ~/.agents/skills as this computer writes it: with backslashes on
  // Windows, as tilde gives the paths beside it (YujunT46308 on X: a
  // group's "13 in ~/.agents/skills" over a part headed ~\.agents\skills).
  // Every string here that names it goes through t, so t says it so.
  const SHARED_DIR = "~/.agents/skills";
  const sharedDir = (s) => lib?.home?.includes("\\") && typeof s === "string" && s.includes(SHARED_DIR) ? s.replaceAll(SHARED_DIR, "~\\.agents\\skills") : s;
  const t = (s, vars) => sharedDir(globalThis.t(s, vars));
  const agentOf = (id) => lib.agents.find((a) => a.id === id);
  const nameOf = (id) => agentOf(id)?.name || id;
  // An agent with no MCP of its own (Pi) reads its servers through an
  // extension, which each of its chips says.
  // An agent hidden on the Agents page is left out here too (#71): what it
  // already has stays with it, and a new server or skill isn't given to it.
  // One gone from this computer (gone: uninstalled, or its CLI) is listed
  // only on the rows of what it still has (withGone), for that to be taken
  // out: an agent that isn't installed was on every row (@jiahao_jayden).
  // An agent in a stopped WSL distro (asleep) is listed by what magpie last
  // knew of it, its ticks kept for when the distro next runs; one whose
  // places magpie never saw (unseen) only on the rows that name it, like
  // a gone one, its chip greyed out: opening its files would start WSL
  // (#3896, cybercaius on Discord).
  // In gateway mode (gatewaymode.go) none is shown: the page is the
  // MCP servers the router gives other computers' apps.
  const shownAgents = () => gatewayPage() ? [] : lib.agents.filter((a) => !a.gone && !a.unseen && !a.remote && !a.elsewhere && !isHidden(a));
  // an agent on another computer whose library is synced with this one
  // (elsewhere.go; 立夏 on Discord: Hermes on Linux, ticked from Windows):
  // ticked here, given it there at that computer's next sync
  const elsewhereAgents = () => gatewayPage() ? [] : lib.agents.filter((a) => a.elsewhere && !isHidden(a));
  const onComputer = (a) => a.elsewhere.join(", ");
  // an agent on another computer that connected to the router at its own
  // address (remote_agents.go; bitxeno303 on X: DeepSeek Harness on their
  // computer, magpie in Docker): ticked for servers alone, in gateway mode
  // too, and magpie writes nothing for it
  const remoteAgents = () => lib.agents.filter((a) => a.remote && !isHidden(a))
    .map((a) => ({ ...a, aside: t("{agent} connects to the router from another computer", { agent: a.name }) }));
  // With no agent to write to, none on this computer or gateway mode, the
  // library is its MCP servers, served to any app through the router
  // (treeman_26897 on Discord: magpie on a server, an MCP entry point for
  // remote clients, had no way to turn the router on), and the skills and
  // prompts it tells the magpies that use it as a Remote magpie
  // (fenglian980510 on X: a magpie in Docker had no Skills).
  const gatewayPage = () => typeof gatewayMode !== "undefined" && !!gatewayMode;
  const agentless = () => !!lib && (gatewayPage() || !lib.agents.some((a) => !a.remote && !a.elsewhere));
  // Until the library comes, its tabs are those it had last time: a page
  // with no agent here drew all a dozen, then three, and the sidebar's list
  // of them stood a dozen rows tall, empty, a moment (chen on Discord)
  let wasAgentless = false;
  try { wasAgentless = localStorage.getItem("magpie.libAgentless") === "1"; } catch {}
  const tabsAgentless = () => lib ? agentless() : gatewayPage() || wasAgentless;
  // Memory too (ZeroRay_1995 on X): agents on other computers save to it
  // through the MCP router, with a gateway key let use it, and the page
  // is the owner's (the web page's key), as the rest of /api is
  const AGENTLESS_TABS = ["instructions", "memory", "mcp", "skills"];
  // A gone one is on a row of a kind only while it still holds that kind
  // (holds: what of it is still on disk, windy on Discord: an uninstall
  // that deleted the agent's folder left it on every row).
  const withGone = (all, on, kind) => [...all, ...lib.agents.filter((a) => (a.gone && (!a.holds || a.holds.includes(kind)) || a.unseen && !isHidden(a)) && (on || []).includes(a.id) && !all.some((x) => x.id === a.id))];
  // Twins read the very same MCP file, or skills folder (Antigravity's
  // app and agy, both in ~/.gemini/config): one can't have a server or a
  // skill without the other, so they are one chip (ggbr on Discord), on
  // another computer syncing this library too.
  const twinned = (list, key) => list.map((a) => a[key]?.length ? { ...a, twins: a[key] } : a);
  const mcpAgents = () => [...twinned(shownAgents().filter((a) => a.mcp), "sameMCP")
    .map((a) => a.mcpVia ? { ...a, aside: t("{agent} reads MCP servers through the {ext} extension", { agent: a.name, ext: a.mcpVia }) } : a), ...twinned(elsewhereAgents().filter((a) => a.mcp), "sameMCP"), ...remoteAgents()];
  const skillAgents = () => [...twinned(shownAgents().filter((a) => a.skills), "sameSkills"), ...twinned(elsewhereAgents().filter((a) => a.skills), "sameSkills")];
  // A list of one row per agent (By agent, the router's agents) has twins
  // as one row too (xMopf7RF on X: Antigravity and Antigravity CLI were two
  // rows of 6/6 servers over one mcp_config.json): named for all of them,
  // shortest first, as the Instructions page's row is, with that one's icon
  // and id; members are every twin's id, which a switch on the row is for.
  // One gone, stopped or unseen is a row of its own, as its chip is.
  function twinRows(list, key) {
    const out = [], done = new Set(), alone = (a) => a.gone || a.unseen || a.asleep;
    for (const a of list) {
      if (done.has(a.id)) continue;
      done.add(a.id);
      const ms = alone(a) ? [a] : [a, ...(a[key] || []).map((id) => list.find((x) => x.id === id)).filter((x) => x && !done.has(x.id) && !alone(x))];
      ms.forEach((m) => done.add(m.id));
      if (ms.length < 2) { out.push(a); continue; }
      const by = [...ms].sort((x, y) => x.name.length - y.name.length);
      out.push({ ...by[0], name: by.map((m) => m.name).join(" · "), members: by.map((m) => m.id), twins: by.slice(1).map((m) => m.id), all: by });
    }
    return out;
  }
  const membersOf = (a) => a.members || [a.id];
  // what a twins' row says of them, over its name
  const twinsTip = (a) => a.all ? t("{agents} read the same files: this one switch is for all of them", { agents: a.all.map((m) => m.name).join(", ") }) : "";
  // its name, with that said over it
  const rowName = (a) => { const n = el("div", "name", a.name); if (a.all) n.title = twinsTip(a); return n; };
  // the MCP hub's agents: not a stopped distro's, whose files say what it
  // has of the hub, and can't be read without starting it; nor one on
  // another computer, which connects itself or is given it there
  const hubAgents = () => twinRows(mcpAgents().filter((a) => !a.asleep && !a.remote && !a.elsewhere), "sameMCP");
  // The agents chosen on the Agents page: those it has in view, not folded
  // under Not set up (Norethcy on X). The Library lists them, and every
  // agent an item is on for; the others wait behind one chip or row that
  // opens them. None while there's no choice: nothing set up yet, or
  // every agent in view.
  let chosenAt = null;
  function chosen() {
    if (typeof state === "undefined" || !state.agents?.length || typeof arrangeAgents !== "function") return null;
    if (chosenAt?.agents !== state.agents || chosenAt.settings !== state.settings) {
      const { all, shown } = arrangeAgents();
      chosenAt = { agents: state.agents, settings: state.settings, listed: new Set(all.map((a) => a.id)),
        ids: shown.length && shown.length < all.length ? new Set(shown.map((a) => a.id)) : null };
    }
    return chosenAt.ids && chosenAt;
  }
  // one the Agents page lists and doesn't have in view: never one of
  // another computer's, or one the page doesn't list. A profile
  // (hermes#coder) goes with its agent, twins with each other, and an
  // entry with the plugin's agent it covers (TRAE CN with trae-local)
  function unchosen(a) {
    const c = chosen();
    if (!c || a.elsewhere || a.remote) return false;
    const ids = [a.id, ...(a.twins || []), ...(a.covers || []), ...(a.sharedBy || [])].flatMap((id) => [id, familyOf(id)]);
    return ids.some((id) => c.listed.has(id)) && !ids.some((id) => c.ids.has(id));
  }
  // what a new item starts with: the agents chosen, or all when none is
  // (an Orca bot, pickOnly, starts with nothing, #11377)
  const chosenOf = (list) => { const can = list.filter((a) => !a.pickOnly), l = can.filter((a) => !unchosen(a)); return l.length ? l : can; };
  // the agents a menu lists: those in view, or all when none is
  const inView = (list) => { const l = list.filter((a) => !unchosen(a)); return l.length ? l : list; };
  // a list of agents' rows: those chosen or on, and the rest, which go
  // behind one row (foldedRow, under the Agents page's Not set up) while
  // three or more do and one stays: two folded into one saved a row and
  // hid two off agents beside an off one shown (ggbr on Discord, Codex and
  // Antigravity folded on Instructions, DeepSeek Harness a row). Once
  // opened (key), a list stays open
  const opened = new Set();
  function splitChosen(rows, key, isOn, agentOf = (r) => r) {
    const rest = opened.has(key) ? [] : rows.filter((r) => !isOn(r) && unchosen(agentOf(r)));
    if (rest.length < 3 || rest.length === rows.length) return [rows, []];
    return [rows.filter((r) => !rest.includes(r)), rest];
  }
  // one row for a list of agents: a couple of names, how many, and why
  // they're folded when it's not plain (why). Its mark sits in the icon
  // column, the size of the icons above it, so the names line up with
  // theirs: four logos overlapped at 18px read as garbled text (Claude
  // Code, Zed, omp and Hermes on billion-context's page)
  function foldedRow(list, open, why) {
    const row = el("button", "row lib-row lib-hubfolded");
    row.type = "button";
    const mark = el("span", "ic lib-foldmark");
    mark.append(svg(DOTS, 14, 2));
    const names = list.length > 2
      ? t("{first} and {n} more", { first: list.slice(0, 2).map((a) => a.name).join(", "), n: list.length - 2 })
      : list.map((a) => a.name).join(", ");
    row.append(mark, el("span", "name", names));
    if (why) row.append(el("span", "note lib-foldwhy", why));
    row.append(svg("M6 3.5l4.5 4.5L6 12.5", 12, 1.6));
    row.onclick = (e) => { e.stopPropagation(); open(); };
    return row;
  }
  // one line for each stopped WSL distro the page lists agents of: they
  // show what magpie last saw, and a change waits for the distro to run.
  // The Instructions page passes its own rows' agents ({asleep, unseen,
  // name}).
  function asleepAsides(seen = lib.agents.filter((a) => a.asleep && !isHidden(a))) {
    return [...new Set(seen.map((a) => a.asleep))].map((d) => {
      const unseen = seen.filter((a) => a.asleep === d && a.unseen).map((a) => a.name);
      const p = el("p", "lib-aside lib-asleep", t("WSL {distro} isn't running: its agents show what magpie last saw there, and what you change is written there the next time it runs.", { distro: d }));
      if (unseen.length) p.append(" " + t("{agents} can be changed once it runs.", { agents: unseen.join(", ") }));
      p.dataset.distro = d;
      return p;
    });
  }

  // the hub's mark: magpie's bird, the one server each agent is given,
  // its tail three lines out to three servers (the owner's pick, 10-31)
  function hubMark() {
    const g = el("span", "lib-glyph lib-hubmark");
    g.innerHTML = '<svg viewBox="0 0 44 44" aria-hidden="true"><use href="#bird" clip-path="url(#bird-notail)"/>'
      + '<g fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round"><path d="M13.5 24C9 21 7 15 4.5 9.5"/><path d="M13 25C9 24 6 21.5 3 19.5"/><path d="M12.5 26.2C9 27 6.5 28 4 29.5"/></g>'
      + '<g fill="currentColor"><circle cx="4" cy="8.5" r="2.6"/><circle cx="2.8" cy="19.2" r="2.6"/><circle cx="3.6" cy="29.8" r="2.6"/></g></svg>';
    return g;
  }
  function glyph(d, cls = "lib-glyph") {
    const g = el("span", cls);
    g.append(svg(d, 16, 1.3));
    return g;
  }
  // A row's mark: the thing's own icon where the market knows it, else a
  // glyph for what it is, or a repository's initial when named
  function mark(url, d, name) {
    if (!url && !name) return glyph(d);
    const box = logo(url, name);
    box.classList.add("lib-logo");
    if (!name) box.querySelector("img").onerror = () => box.replaceWith(glyph(d));
    return box;
  }
  function button(text, cls, onclick) {
    const b = el("button", "text " + (cls || ""), text);
    b.onclick = (e) => { e.stopPropagation(); onclick(e, b); };
    return b;
  }
  // a path shown on the page: a click shows it in the file manager
  function pathLink(p) {
    const b = el("button", "lib-path", tilde(p));
    b.title = t("Show in {fm}", { fm: fileManager() });
    b.onclick = (e) => { e.stopPropagation(); reveal(p); };
    return pathMenu(b, p);
  }
  // a right-click on a path copies it whole, the home folder written out
  // (a user on X: 右键复制路径). One in a stopped WSL distro is only
  // copied: showing it would start the distro.
  function pathMenu(node, p, show = true) {
    node.oncontextmenu = (e) => {
      e.preventDefault();
      e.stopPropagation();
      const again = agentMenu?.anchor === node;
      closeAgentMenu();
      closeProtoMenu();
      if (again) return;
      const acts = [{ name: t("Copy path"), literal: true, icon: COPY_ICON, tip: p, run: () => copy(p, t("Path")) }];
      if (show) acts.push({ name: t("Show in {fm}", { fm: fileManager() }), literal: true, icon: GLYPH.folder, run: () => reveal(p) });
      openRowMenu(node, acts, { x: e.clientX, y: e.clientY });
    };
    return node;
  }
  function fileManager() { return /^Mac/.test(navigator.platform) ? "Finder" : /^Win/.test(navigator.platform) ? "Explorer" : t("the file manager"); }
  // the app's webview opens no new windows: a link goes to the system browser
  function browse(u) { api("open", { url: u }).catch((e) => status(e.message, "err")); }
  function reveal(p) { api("library/reveal", { path: p }).catch((e) => status(e.message, "err")); }

  const bridgedWhy = () => t("Added from a Remote magpie with this computer's key for it, so it stays on this computer");

  // A switch: on or off, nothing between.
  function toggle(on, label, onChange) {
    const s = el("button", "lib-switch" + (on ? " on" : ""));
    s.setAttribute("role", "switch");
    s.setAttribute("aria-checked", on ? "true" : "false");
    s.setAttribute("aria-label", label);
    s.append(el("i"));
    s.onclick = (e) => { e.stopPropagation(); onChange(!on); };
    return s;
  }

  // An agent's icon, made once and copied: a list of hundreds of skills has
  // a chip for each agent on every row, and making each icon afresh (its
  // image, and a probe of whether it loads) was most of drawing the list.
  // One whose picture didn't load is let go, so the next row makes it
  // afresh: kept, its copies would all be empty until the page was loaded
  // again (as Claude Code's were seen to, in the skills list).
  // It's made apart from the Providers page's kept icons, which are its
  // own rows' to take back.
  const icons = new Map();
  function agentIcon(name) {
    let i = icons.get(name);
    if (!i) {
      const kept = keptIcons;
      keptIcons = null;
      try { i = icon(name); } finally { keptIcons = kept; }
      icons.set(name, i);
      const im = i.querySelector(":scope > img");
      if (im) im.onerror = () => { if (icons.get(name) === i) icons.delete(name); };
      greyIcon(i);
    }
    return i.cloneNode(true);
  }
  // A copy already drawn whose picture failed asks for it again, a few
  // times and a little later each time; the grey copy is left to the filter.
  document.addEventListener("error", (e) => {
    const im = e.target;
    if (im.tagName !== "IMG" || im.classList.contains("grey") || !im.parentElement?.classList.contains("ic") || !im.closest("#view-library, #modal.lib")) return;
    const n = +(im.dataset.tries || 0);
    if (n >= 3) return;
    im.dataset.tries = n + 1;
    setTimeout(() => { if (im.isConnected) im.src = srcOf(im) + "?try=" + (n + 1); }, 400 * (n + 1));
  }, true);
  const srcOf = (im) => (im.getAttribute("src") || "").split("?")[0];

  // A chip's icon is grey while its agent hasn't the item. A filter made it
  // so on every paint of every chip — most of what a scroll through
  // hundreds of skills painted — so it's made grey once instead: a picture
  // gets a grey copy (by the filter's own sum), which stands in for
  // it once ready, and an icon drawn in the text's colour takes that colour
  // grey (library.css). Until then, or if it can't be, the filter does it.
  function greyIcon(i) {
    if (i.querySelector(":scope > .mask, :scope > svg")) { i.classList.add("flat"); return; }
    const src = i.querySelector(":scope > img") && srcOf(i.querySelector(":scope > img"));
    if (!src) return;
    greyCopy(src).then((url) => {
      if (!url) return;
      const add = (ic) => {
        if (ic.classList.contains("baked")) return;
        const g = el("img", "grey");
        g.src = url;
        g.alt = "";
        g.draggable = false;
        ic.append(g);
        ic.classList.add("baked");
      };
      add(i);
      for (const x of document.querySelectorAll(".lib-ag > .ic:not(.baked) > img")) if (srcOf(x) === src) add(x.parentElement);
    }, () => {});
  }
  // grayscale(1)'s own sum: each colour's red, green and blue become this
  const lum = (r, g, b) => Math.round(r * .2126 + g * .7152 + b * .0722);
  let tint;
  function greyColour(v) {
    tint ||= document.createElement("canvas").getContext("2d");
    // a colour in any spelling, read back as #rrggbb or rgba(…); anything
    // else (none, url(#…), currentColor) is left as it is
    if (/^\s*(none|currentcolor|inherit|transparent|url\()/i.test(v)) return v;
    tint.fillStyle = "#010203";
    tint.fillStyle = v;
    const c = tint.fillStyle;
    let m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(c);
    if (m) {
      if (c === "#010203" && !/010203/.test(v)) return v;
      const y = lum(parseInt(m[1], 16), parseInt(m[2], 16), parseInt(m[3], 16)).toString(16).padStart(2, "0");
      return "#" + y + y + y;
    }
    m = /^rgba?\(\s*([\d.]+),\s*([\d.]+),\s*([\d.]+)(?:,\s*([\d.]+))?\s*\)$/.exec(c);
    if (!m) return v;
    const y = lum(+m[1], +m[2], +m[3]);
    return `rgba(${y}, ${y}, ${y}, ${m[4] ?? 1})`;
  }
  async function greyCopy(src) {
    const r = await fetch(src);
    if (!r.ok) return null;
    let blob;
    if (/svg/.test(r.headers.get("content-type") || "") || /\.svg$/.test(src)) {
      // the drawing with each of its colours made grey — the same as the
      // filter, which is a sum over each colour (blending and gradients
      // mix colours in sRGB, as the filter does, so they come out the same)
      // and drawn as sharp as the drawing itself
      // (a name inside another, as data-fill, is left: checked by hand, as a
      // lookbehind in the pattern is a syntax error before Safari 16.4, #220)
      const inWord = (s, at) => /[\w-]/.test(s[at - 1] || "");
      const s = (await r.text()).replace(/(fill|stroke|stop-color|flood-color|lighting-color|color)(\s*=\s*)(["'])([^"']*)\3/g, (all, k, eq, q, v, at, s) => inWord(s, at) ? all : k + eq + q + greyColour(v) + q)
        .replace(/(fill|stroke|stop-color|flood-color|lighting-color|color)(\s*:\s*)([^;"'}]+)/g, (all, k, eq, v, at, s) => inWord(s, at) ? all : k + eq + greyColour(v));
      if (/<(image|feColorMatrix|feComponentTransfer|feTurbulence)\b/.test(s)) return null; // a colour the sum can't reach
      blob = new Blob([s], { type: "image/svg+xml" });
    } else {
      // a picture made grey pixel by pixel
      const im = new Image();
      im.src = URL.createObjectURL(await r.blob());
      await im.decode();
      const c = document.createElement("canvas");
      c.width = im.naturalWidth;
      c.height = im.naturalHeight;
      const x = c.getContext("2d");
      x.drawImage(im, 0, 0);
      URL.revokeObjectURL(im.src);
      const d = x.getImageData(0, 0, c.width, c.height), p = d.data;
      for (let k = 0; k < p.length; k += 4) p[k] = p[k + 1] = p[k + 2] = p[k] * .2126 + p[k + 1] * .7152 + p[k + 2] * .0722;
      x.putImageData(d, 0, 0);
      blob = await new Promise((done) => c.toBlob(done));
      if (!blob) return null;
    }
    const url = URL.createObjectURL(blob);
    const t = new Image();
    t.src = url;
    await t.decode(); // ready before it stands in, so nothing blinks
    return url;
  }

  // How far a row's chips close up (#936) follows the row's width: each goes
  // further under the one before so the hand stays in about half the row.
  // It is measured here, rounded to a whole pixel and set only when that
  // changes, not worked out in CSS from 48cqw: a value in container units
  // is worked out again for every chip on every change of the window's
  // width, and with 196 skills of 24 chips each a resize spent ~0.5s a step
  // on it (lexrus on X).
  const handSizes = new ResizeObserver((entries) => {
    for (const e of entries) {
      const row = e.target, box = row._hand;
      if (!row.isConnected || !box || box.parentElement !== row) { handSizes.unobserve(row); continue; }
      const w = e.contentBoxSize?.[0]?.inlineSize ?? e.contentRect.width;
      // a skills list's rows, parts and headings are one width, padded
      // more or less: each hand closes up as a row's (padded 24px) does,
      // so their chips stay in one column
      const b = e.borderBoxSize?.[0]?.inlineSize;
      handWant.delete(row);
      if (!(w > 0)) continue;
      const at = b && box.closest(".lib-groups") ? b - 24 : w;
      // handFirst measures new rows before paint. Never change the gap in
      // a delivery, even for a row just revealed: wrapping its text can
      // change its own height and end WebKit's delivery in a loop (#8833).
      handWant.set(row, at);
    }
    if (handWant.size && !handFrame) handFrame = requestAnimationFrame(() => {
      handFrame = 0;
      for (const [row, w] of handWant) if (row.isConnected && row._hand?.parentElement === row) handGap(row._hand, w);
      handWant.clear();
    });
  });
  const handWant = new Map(), handNew = new Set();
  let handFrame = 0;
  ctx.onDispose(() => { cancelAnimationFrame(handFrame); handWant.clear(); handNew.clear(); });
  // A new hand's gap is set before it is first drawn, outside the
  // observer's delivery (#8833): every new row's width is read, then every
  // gap written, so no write makes the next read lay the page out again.
  // A row not laid out yet (a closed group's) is left to the observer.
  function handFirst() {
    const rows = [...handNew].filter((r) => r.isConnected && r._hand?.parentElement === r);
    handNew.clear();
    const ws = rows.map((r) => {
      if (r._hand.closest(".lib-groups")) return r.offsetWidth - 24;
      const s = getComputedStyle(r);
      return r.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight);
    });
    rows.forEach((r, i) => { if (ws[i] > 0) handGap(r._hand, ws[i]); });
  }
  function handGap(box, w) {
    const setGap = (property, count) => {
      const gap = Math.min(3, Math.max(-19, Math.round((0.48 * w - 60 - count * 24) / Math.max(1, count - 1)))) + "px";
      if (box.style.getPropertyValue(property) !== gap) box.style.setProperty(property, gap);
    };
    // in the skills' list each hand is as wide as the widest can be, so
    // its chips close up as that one's do (drawSkills, --lib-hand-cols)
    setGap("--lib-gap", Math.max(box._n || 1, box.closest(".lib-groups")?._handCols || 0));
    const columns = box.parentElement.parentElement?._mcpAgentCount;
    if (columns) setGap("--lib-mcp-gap", columns);
  }
  // A server's row is two lines when the list has no room for one: the
  // name would keep under 200px beside the calls, Test, the agents and the
  // switch, and those ran out of the row (LockUrLep on X). Judged by the
  // list, not the window: the sidebar and the number of agents take room
  // the window's width doesn't tell. A step wider to go back, more than a
  // scrollbar, which shorter rows can take away.
  const narrowWindow = matchMedia("(max-width: 560px)");
  function fitServers(list) {
    const w = list.clientWidth, n = list._mcpAgentCount || 0;
    if (!w) return;
    const hand = Math.min(n * 27, Math.max(0.48 * (w - 24) - 60, n * 5 + 19));
    const tight = list.classList.contains("lib-tight");
    list.classList.toggle("lib-tight", narrowWindow.matches || (!picking && n > 0 && w < 590 + hand + (tight ? 20 : 0)));
  }
  const fitWant = new Set();
  let fitFrame = 0;
  const fitSizes = new ResizeObserver((entries) => {
    for (const { target } of entries) {
      if (target.isConnected) fitWant.add(target); else fitSizes.unobserve(target);
    }
    // as the hands: never in the delivery itself (#8833)
    if (fitWant.size && !fitFrame) fitFrame = requestAnimationFrame(() => {
      fitFrame = 0;
      for (const list of fitWant) if (list.isConnected) fitServers(list);
      fitWant.clear();
    });
  });
  ctx.onDispose(() => { cancelAnimationFrame(fitFrame); fitWant.clear(); fitSizes.disconnect(); });
  function handRoom(row, box, n) {
    box._n = n;
    row._hand = box;
    if (!handNew.size) queueMicrotask(handFirst);
    handNew.add(row);
    handSizes.observe(row);
  }

  // Enter through the chips, leave through the whole row. A live profile
  // menu takes focus outside the row; keep its anchor until the menu closes.
  const focusSelector = CSS.supports("selector(:focus-visible)") ? ":focus-visible" : ":focus";
  function holdHand(row, box) {
    let inside = false;
    function update() {
      const focus = document.activeElement;
      const active = inside || box.querySelector(".profiles.open") || (focus?.parentElement === box && focus.matches(focusSelector));
      box.classList.toggle("fanned", !!active);
      if (!active && box._later) {
        const refresh = box._later;
        box._later = null;
        refresh();
      }
    }
    box.onmouseenter = () => { inside = true; update(); };
    row.onmouseleave = () => { inside = false; update(); };
    box.addEventListener("focusin", update);
    box.addEventListener("focusout", () => queueMicrotask(update));
    for (const c of box.querySelectorAll(".profiles")) {
      new MutationObserver(update).observe(c, { attributes: true, attributeFilter: ["aria-expanded"] });
    }
    if (box.matches(":hover")) box.onmouseenter();
    else update();
  }

  // Agent chips for a server or a skill: each agent that could have it, lit
  // when it does. A chip whose agent couldn't be given it says why. One that
  // has it whatever is ticked (opts.always: a skill kept in ~/.agents/skills,
  // which the agent reads itself, #595) is lit, can't be clicked, and says
  // why; it is left out of what a click sends, and keeps what it had.
  function agentChips(all, on, onChange, opts = {}) {
    on ||= [];
    const box = el("div", "lib-agents");
    // a row's profiles of one agent (hermes#coder, omp#work…) are one chip
    // that opens a menu of them, not one icon each (Yanzhongixuy on X: 20
    // Hermes glyphs in a row)
    const shown = handOf(all, onChange.rows ? profileFamilies(all) : new Map());
    // agents not chosen on the Agents page that haven't it wait behind one
    // chip, +n, while two or more do and one stays; once opened, a row
    // stays open (opts.key, or its change's)
    const key = opts.key || onChange.key;
    box._binding = onChange.binding;
    box._key = key;
    // an agent on for any item of the row's list waits on none of its
    // rows: a server turned off or a source no agent has gets the chips
    // and All the rows that have them get, not one chip and +n (ggbr on
    // Discord)
    const used = opts.used || onChange.used?.();
    const asleep = (g) => (g.a ? [g.a] : g.twins || g.members).every((a) => unchosen(a) && !on.includes(a.id) && !used?.has(a.id) && !opts.has?.(a) && !opts.always?.(a) && !a.gone && !a.unseen);
    let folded = (key ? opened.has(key) : onChange.opened) ? [] : shown.filter(asleep);
    if (folded.length < 2 || folded.length === shown.length) folded = [];
    const near = opts.layout?.near || shown.filter((g) => !folded.includes(g));
    if (opts.layout) folded = opts.layout.folded;
    const count = near.length + (folded.length ? 1 : 0);
    box._layout = { near, folded, all };
    box._pinned = (layout) => agentChips(layout.all, on, onChange, { ...opts, layout });
    box.style.setProperty("--lib-agent-count", count);
    // the row it is put in says so (.with-agents), for its name's room:
    // Safari before 15.4 has no :has(). Every caller appends it at once.
    queueMicrotask(() => {
      const row = box.parentElement;
      // A row made just to refresh another one's buttons never goes live.
      if (!row?.isConnected || !row.classList.contains("lib-row")) return;
      row.classList.add("with-agents");
      handRoom(row, box, count);
      holdHand(row, box);
    });
    for (const [i, g] of near.entries()) {
      if (g.family) { box.append(profileChip(g, i, near.length, all, on, onChange, opts)); continue; }
      if (g.twins) { box.append(twinChip(g.twins, i, near.length, all, on, onChange, opts)); continue; }
      const a = g.a;
      const always = opts.always?.(a) || "";
      const has = on.includes(a.id) || !!always;
      const c = el("button", "lib-ag" + (has ? " on" : "") + (always ? " always" : ""));
      c.dataset.agent = a.id;
      // how many chips are to its right, how far it slides into the hand
      c.style.setProperty("--k", near.length - 1 - i);
      c.append(agentIcon(a.icon));
      if (opts.names) c.append(el("span", "n", a.name));
      const problem = !always && opts.problems?.[a.id];
      const blocked = always || opts.blocked?.(a);
      const via = !has && opts.via?.(a);
      let tip = has ? t("{agent} has it — click to take it away", { agent: a.name }) : t("Give it to {agent}", { agent: a.name });
      if (via) { c.classList.add("via"); tip = t("{agent} reads it through {other} — click to give it its own", { agent: a.name, other: via }); }
      if (problem) { c.classList.add("warn"); tip = a.name + ": " + problem; }
      // not disabled: a disabled button tells nothing on a click, and
      // WebKit shows it no tooltip either — 蓝猫 clicked Claude Desktop's
      // grey chip for a remote server and nothing said why
      if (blocked) { c.classList.add("blocked"); c.setAttribute("aria-disabled", "true"); tip = blocked; }
      if (a.gone) { c.classList.add("gone"); tip = t("{agent} isn't installed here — click to take it away", { agent: a.name }); }
      if (a.elsewhere) {
        c.classList.add("elsewhere");
        const v = { agent: a.name, computer: onComputer(a) };
        if (!problem && !blocked) tip = has ? t("{agent} on {computer} has it — click to take it away", v) : t("Give it to {agent} on {computer}", v);
      }
      if (a.unseen) { c.classList.add("asleep", "unseen", "blocked"); c.setAttribute("aria-disabled", "true"); tip = t("WSL {distro} isn't running, and magpie hasn't seen {agent}'s files there yet: start the distro to change this", { distro: a.asleep, agent: a.name }); }
      else if (a.asleep) {
        c.classList.add("asleep");
        const v = { distro: a.asleep, agent: a.name };
        if (!problem && !blocked) tip = has ? t("WSL {distro} isn't running: {agent} has it — click to take it away, and magpie writes the change there the next time it runs", v) : t("WSL {distro} isn't running: a click gives it to {agent} the next time the distro runs", v);
      }
      c.title = a.aside && !problem && !blocked ? tip + "\n" + a.aside : tip;
      c.setAttribute("aria-pressed", has ? "true" : "false");
      // What's lit is read off the chips clicked, not the list they were
      // drawn with: a row's chips change in place, several clicks before
      // magpie has answered the first, and take on the handlers of chips
      // drawn for them (morphChips). An agent not shown keeps what it has.
      c.onclick = (e) => {
        e.stopPropagation();
        const me = e.currentTarget;
        if (cannot(me)) { status(me.title, "warn", 8000); return; }
        const lit = litOf(me.parentElement);
        const kept = keptOf(me.parentElement, all, on);
        onChange([...kept, ...(lit.includes(a.id) ? lit.filter((x) => x !== a.id) : [...lit, a.id])], me);
      };
      box.append(c);
    }
    if (folded.length) {
      const m = el("button", "lib-ag more", "+" + folded.length);
      m.dataset.more = String(folded.length);
      m.title = t("Show {n} more", { n: folded.length });
      m.setAttribute("aria-label", m.title);
      m.onclick = (e) => {
        e.stopPropagation();
        const was = e.currentTarget.parentElement;
        if (key) opened.add(key); else onChange.opened = true;
        const fresh = agentChips(all, [...keptOf(was, all, on), ...litOf(was)], onChange, { ...opts, layout: null });
        was.replaceWith(fresh);
        const first = (folded[0].a || (folded[0].twins || folded[0].members)[0]).id;
        [...fresh.children].find((x) => idsOf(x).includes(first))?.focus();
      };
      box.append(m);
    }
    if (opts.all) allChip(box, all, on, onChange, opts);
    opts.dress?.(box);
    return box;
  }

  // the agents any item of a list is on for, read once a take
  let usedAt = -1;
  const usedBy = new Map();
  function usedIn(key, of) {
    if (usedAt !== taken) { usedAt = taken; usedBy.clear(); }
    if (!usedBy.has(key)) usedBy.set(key, new Set(of()));
    return usedBy.get(key);
  }
  const listUsed = (list) => usedIn(list, () => (lib[list] || []).flatMap((x) => x.agents || []));
  // A sheet's agent pick (adding a server or skills, editing one) has the
  // chips and All its list's rows have: an agent on for any item of the
  // list is shown, not one chip and +n (ggbr on Discord, Magpie Image's
  // sheet). The box keeps its one change, so a +n opened stays open as the
  // chips are drawn again on each click.
  function sheetPick(box, list, set) {
    if (!box._pick) {
      box._pick = (next) => set(next);
      box._pick.used = () => listUsed(list);
    }
    return box._pick;
  }

  // a hand's chips before any waits behind +n: one an agent, or its twins,
  // or its profiles (fams)
  function handOf(all, fams) {
    const shown = [], made = new Set(), twins = twinGroups(all);
    for (const a of all) {
      const f = familyOf(a.id), tw = twins.get(a.id);
      if (tw) { if (!made.has(tw)) { made.add(tw); shown.push({ twins: tw }); } }
      else if (!fams.has(f)) shown.push({ a });
      else if (!made.has(f)) { made.add(f); shown.push({ family: f, members: fams.get(f) }); }
    }
    return shown;
  }

  // Twins shown together, each a group of all its twins: not one asleep
  // or gone, whose chip says so on its own.
  function twinGroups(all) {
    const by = new Map();
    for (const a of all) {
      if (!a.twins?.length || by.has(a.id) || a.gone || a.unseen || a.asleep) continue;
      const g = [a, ...a.twins.map((id) => all.find((x) => x.id === id)).filter((x) => x && !x.gone && !x.unseen && !x.asleep && !by.has(x.id))];
      if (g.length > 1) for (const x of g) by.set(x.id, g);
    }
    return by;
  }
  // Twins' one chip, named for the shortest of their names (Antigravity,
  // not Antigravity CLI): a click gives the item to all of them, or takes
  // it from all of them.
  function twinChip(ms, i, count, all, on, onChange, opts) {
    const main = ms.reduce((m, a) => (a.name.length < m.name.length ? a : m));
    const ids = ms.map((a) => a.id);
    const always = ms.map((a) => opts.always?.(a)).find(Boolean) || "";
    const c = el("button", "lib-ag twins" + (always ? " always" : ""));
    c.dataset.members = ids.join("\t");
    c.dataset.fixed = always ? c.dataset.members : "";
    c.style.setProperty("--k", count - 1 - i);
    c.append(agentIcon(main.icon));
    if (opts.names) c.append(el("span", "n", main.name));
    paintProfiles(c, always ? [] : ids.filter((id) => on.includes(id)));
    const has = c.classList.contains("on");
    const problem = !always && ms.map((a) => opts.problems?.[a.id]).find(Boolean);
    const blocked = always || ms.map((a) => opts.blocked?.(a)).find(Boolean);
    let tip = has ? t("{agent} has it — click to take it away", { agent: main.name }) : t("Give it to {agent}", { agent: main.name });
    if (problem) { c.classList.add("warn"); tip = main.name + ": " + problem; }
    if (blocked) { c.classList.add("blocked"); c.setAttribute("aria-disabled", "true"); tip = blocked; }
    c.title = tip + "\n" + t("{agents} read the same files: this one switch is for all of them", { agents: ms.map((a) => a.name).join(", ") });
    c.onclick = (e) => {
      e.stopPropagation();
      const me = e.currentTarget;
      if (cannot(me)) { status(me.title, "warn", 8000); return; }
      const lit = litOf(me.parentElement);
      const kept = keptOf(me.parentElement, all, on);
      const off = memberOn(me).length > 0;
      onChange([...kept, ...(off ? lit.filter((x) => !ids.includes(x)) : [...new Set([...lit, ...ids])])], me);
    };
    return c;
  }

  // The agent a profile belongs to: hermes#coder and hermes are Hermes,
  // omp#work@wsl:Ubuntu and omp@wsl:Ubuntu are omp in that distro.
  const familyOf = (id) => id.replace(/#[^@]*/, "");
  // Three or more of an agent's own and its profiles are one chip; fewer
  // fit the row as they are.
  function profileFamilies(all) {
    const by = new Map();
    for (const a of all) {
      const f = familyOf(a.id);
      if (!by.has(f)) by.set(f, []);
      by.get(f).push(a);
    }
    for (const [f, ms] of [...by]) if (ms.length < 3 || !ms.some((a) => a.id !== f)) by.delete(f);
    return by;
  }
  // The agents a chip stands for: its own, or the profiles of a group.
  const idsOf = (x) => x.dataset.members ? x.dataset.members.split("\t") : x.dataset.agent ? [x.dataset.agent] : [];
  const isChip = (x) => !!(x.dataset.agent || x.dataset.members);
  const memberOn = (x) => x.dataset.members ? (x.dataset.lit ? x.dataset.lit.split("\t") : []) : x.getAttribute("aria-pressed") === "true" ? [x.dataset.agent] : [];
  // A group's chip: lit when any profile has the item, dashed while only
  // some do, with how many in the corner.
  function paintProfiles(c, lit) {
    const n = lit.length, total = idsOf(c).length - (c.dataset.fixed ? c.dataset.fixed.split("\t").length : 0);
    c.dataset.lit = lit.join("\t");
    const has = n > 0 || !!c.dataset.fixed;
    c.classList.toggle("on", has);
    c.classList.toggle("some", n > 0 && n < total);
    c.setAttribute("aria-pressed", has ? "true" : "false");
    const k = c.querySelector(":scope > .cnt");
    if (k) k.textContent = n + (c.dataset.fixed ? c.dataset.fixed.split("\t").length : 0) || "";
  }
  function profileChip(g, i, count, all, on, onChange, opts) {
    const ms = g.members, main = ms.find((a) => a.id === g.family) || ms[0];
    const always = new Map(ms.map((a) => [a.id, opts.always?.(a) || ""]).filter(([, w]) => w));
    const fixed = ms.filter((a) => always.has(a.id) || a.unseen).map((a) => a.id);
    const lit = ms.filter((a) => on.includes(a.id) && !fixed.includes(a.id)).map((a) => a.id);
    const name = main.id === g.family ? main.name : main.name.split(" · ")[0];
    const c = el("button", "lib-ag profiles");
    c.dataset.members = ms.map((a) => a.id).join("\t");
    c.dataset.fixed = fixed.join("\t");
    c.style.setProperty("--k", count - 1 - i);
    c.append(agentIcon(main.icon));
    if (opts.names) c.append(el("span", "n", name));
    c.append(el("span", "cnt"));
    paintProfiles(c, lit);
    const problems = ms.filter((a) => opts.problems?.[a.id]);
    if (problems.length) c.classList.add("warn");
    c.setAttribute("aria-haspopup", "menu");
    c.setAttribute("aria-expanded", "false");
    // The menu can outlive a reply. Its second click must compare with
    // the current group, not with the group that opened the menu.
    c._choose = (me) => onChange([...keptOf(me.parentElement, all, on), ...litOf(me.parentElement)], me);
    c.title = problems.length ? name + ": " + problems.map((a) => a.name + ": " + opts.problems[a.id]).join("\n") : name;
    c.onclick = (e) => {
      e.stopPropagation();
      const me = e.currentTarget;
      const pick = ms.filter((a) => !fixed.includes(a.id) && !opts.blocked?.(a));
      const stuck = ms.filter((a) => !fixed.includes(a.id) && opts.blocked?.(a) && memberOn(me).includes(a.id)).map((a) => a.id);
      const menu = [{ v: "\x00" + g.family, group: pick.map((a) => a.id), name, literalName: true, note: "" },
        ...pick.map((a) => ({ v: a.id, name: a.name, literalName: true, note: "", title: opts.problems?.[a.id] || "" }))];
      openProtoMenu(me, menu, memberOn(me).filter((id) => !stuck.includes(id)), (next) => {
        const now = [...stuck, ...next.filter((id) => pick.some((a) => a.id === id))];
        paintProfiles(me, now);
        me._choose(me);
      }, name, "", "left", true);
    };
    return c;
  }

  // cannot says a chip's agent can't be given the item, or has it whatever
  // is ticked: a click says why rather than switching it
  const cannot = (c) => c.getAttribute("aria-disabled") === "true";

  // The agents a row's chips have lit by a click: not one lit because it
  // has the item whatever is ticked.
  function litOf(box) {
    return [...box.children].filter((x) => isChip(x) && !x.classList.contains("always") && !x.classList.contains("unseen")).flatMap(memberOn);
  }
  // What a click leaves as it was: an agent not shown, one that has the
  // item whatever is ticked, whose chip can't be clicked, and one in a
  // stopped distro magpie can't show the ticks of (unseen).
  function keptOf(box, all, on) {
    const fixed = [...box.children].filter((x) => x.classList.contains("always") || x.classList.contains("unseen")).map((x) => x.dataset.agent)
      .concat([...box.children].flatMap((x) => x.dataset.fixed ? x.dataset.fixed.split("\t") : []));
    return on.filter((id) => !all.some((x) => x.id === id) || fixed.includes(id));
  }

  // All, ahead of a row's chips: one click gives the item to every agent
  // shown that can take it (not those a chip is greyed out for: no SSE, no
  // remote server), and when they all have it, takes it from every one.
  // An agent not shown keeps what it has, as with a chip. The pickers that
  // choose the agents before an item is added (installing skills, adding or
  // bringing in servers) have it too (#1531): most start with every agent
  // lit, and one agent alone was a click on each of the others.
  function allChip(box, all, on, onChange, opts = {}) {
    const can = [...box.children].filter((c) => isChip(c) && !cannot(c) && !c.classList.contains("gone")).flatMap((c) => c.dataset.members ? idsOf(c).filter((id) => !c.dataset.fixed?.split("\t").includes(id) && !opts.blocked?.(all.find((a) => a.id === id))) : [c.dataset.agent]);
    if (can.length < 2) return;
    const c = el("button", "lib-ag all", t("All"));
    c.dataset.all = "1";
    c._can = can;
    c.onclick = (e) => {
      e.stopPropagation();
      const me = e.currentTarget;
      const lit = litOf(me.parentElement);
      const kept = keptOf(me.parentElement, all, on);
      onChange(can.every((id) => lit.includes(id)) ? kept : [...new Set([...kept, ...lit, ...can])], me);
    };
    box.prepend(c);
    paintAll(box);
  }
  // the All chip shows whether every agent that can take the item has it
  function paintAll(box) {
    const c = box.querySelector(":scope > .lib-ag.all");
    if (!c) return;
    const can = [...box.children].filter((x) => x.dataset.agent && !cannot(x) && !x.classList.contains("gone"));
    const groups = [...box.children].filter((x) => x.dataset.members);
    const n = can.length + groups.reduce((k, g) => k + idsOf(g).length - (g.dataset.fixed ? g.dataset.fixed.split("\t").length : 0), 0);
    const full = can.every((x) => x.getAttribute("aria-pressed") === "true") && groups.every((g) => g.dataset.lit.split("\t").filter(Boolean).length === idsOf(g).length - (g.dataset.fixed ? g.dataset.fixed.split("\t").length : 0));
    c.classList.toggle("on", full);
    c.setAttribute("aria-pressed", full ? "true" : "false");
    c.title = full ? t("Every agent that can take it has it — click to take it from all {n}", { n }) : t("Give it to all {n} agents that can take it", { n });
  }

  // A group and one of its rows can write the same skill. Send clicks in
  // order, replaying only the unanswered ones over the last saved view.
  // A row POST replaces its entire list, but a click only changes some ids.
  // Rebuild the list from the confirmed choices when the POST reaches the front.
  const chipWrites = [];
  let savedView = null, refused = 0;
  function chipView() {
    lib = savedView;
    if (!chipWrites.length) return;
    lib = { ...savedView };
    for (const { list, names, body, apply } of chipWrites) {
      lib[list] = lib[list].map((x) => {
        if (body.dir) return x.dir === body.dir ? apply(x) : x;
        return names.has(x.name) ? { ...x, agents: apply(x) } : x;
      });
    }
  }

  function writeRow(job, c, next, read, update) {
    const item = (view) => view[job.list].find((x) => job.body.dir ? x.dir === job.body.dir : x.name === job.body.name);
    const before = read(item(lib)) || [];
    const changes = new Map();
    // All acts on its eligible set. A menu click only changes the profiles
    // it toggled, not the others that were lit when the menu opened.
    for (const id of c._can || idsOf(c)) {
      const on = next.includes(id);
      if (!c.classList.contains("profiles") || before.includes(id) !== on) changes.set(id, on);
    }
    function agents(x) {
      const on = new Set(read(x));
      for (const [id, lit] of changes) {
        if (lit) on.add(id); else on.delete(id);
      }
      return [...on];
    }
    job.changes = changes;
    job.apply = (x) => update ? update(x, agents(x)) : agents(x);
    job.resolve = () => agents(item(savedView));
    return writeChips(job);
  }

  function writeChips(job) {
    // Never edit the request on the wire, or merge across an intervening
    // click on a parent/child. A row sends its final set. In a group the
    // last on/off for each agent wins, independently of the others.
    for (let i = chipWrites.length - 1; i > 0 && chipWrites[i].key === job.key; i--) {
      const prev = chipWrites[i].body;
      if (job.changes) {
        for (const [id, on] of chipWrites[i].changes) if (!job.changes.has(id)) job.changes.set(id, on);
      } else if (prev.on === job.body.on) {
        job.body.agents = [...new Set([...prev.agents, ...job.body.agents])];
      } else {
        prev.agents = prev.agents.filter((id) => !job.body.agents.includes(id));
        if (prev.agents.length) continue;
      }
      chipWrites.splice(i, 1);
    }
    chipWrites.push(job);
    chipView();
    taken++;
    refreshChips(job);
    if (chipWrites.length === 1) return flushChips();
  }

  async function flushChips() {
    while (chipWrites.length) {
      const job = chipWrites[0];
      let v, recovered;
      try {
        if (job.resolve) job.body.agents = job.resolve();
        v = await api("library/" + job.path, job.body);
      } catch (e) {
        refused = Date.now();
        // The server may have committed before the reply failed. Keep the
        // queue blocked until we know which choices the next click builds on.
        if (job.anchor?.classList.contains("open")) closeProtoMenu();
        try { recovered = await api("library"); status(e.message, "err", 6000); }
        catch (readError) {
          status(e.message + " — " + readError.message, "err", 8000);
          const pending = chipWrites.splice(0);
          chipView();
          taken++;
          for (const j of pending) refreshChips(j, true);
          return;
        }
      }
      chipWrites.shift();
      take(v || recovered);
      const next = chipWrites[0];
      if (v && next?.key === job.key && next.body.on === job.body.on) {
        // A double reversal while saving came back to the sent choice.
        const sent = new Set(job.body.agents);
        if (next.body.names) {
          next.body.agents = next.body.agents.filter((id) => !sent.has(id));
          if (!next.body.agents.length) chipWrites.shift();
        } else {
          const ids = next.resolve();
          if (sent.size === ids.length && ids.every((id) => sent.has(id))) chipWrites.shift();
        }
        chipView();
      }
      refreshChips(job, true);
      syncProblems();
      if (v && Date.now() - refused > 6000 && !chipWrites.length) job.done(v, job.body.agents);
    }
  }

  function chipsChange(path, name, list, rowOf) {
    const go = (next, c) => {
      const box = c.parentElement;
      return writeRow({ path, key: go.key, list, names: new Set([name]), body: { name }, anchor: c,
        done: (v, want) => c.dataset.all ? reportAll(v, { list, name, want, box }) : report(v.result, null, want) },
      c, next, (x) => x?.agents);
    };
    go.rows = true;
    go.key = path + "\n" + name;
    go.used = () => listUsed(list);
    go.binding = { list, name, rowOf };
    return go;
  }

  // Only painted rows need work. Virtual rows read the new state when
  // scrolled into view. Keep the current filter's membership until redraw.
  function refreshChips(job, settled = false) {
    const { list, names, body } = job;
    if (body.dir) return refreshProject(job, settled);
    const items = new Map(lib[list].map((x) => [x.name, x]));
    for (const box of page.querySelectorAll(".lib-row > .lib-agents")) {
      const b = box._binding;
      if (b?.list !== list) continue;
      if (b.names) {
        if (!b.names.some((name) => names.has(name))) continue;
        const members = b.names.map((name) => items.get(name)).filter(Boolean);
        patchChips(box, groupChips(members, b.all, b.repo, list, b.key));
      } else if (names.has(b.name)) {
        const x = items.get(b.name);
        if (!x) continue;
        if (settled && !x.hidden && box.closest(".lib-server.off")) { render(); return; }
        const fresh = list === "skills" ? skillChips(x, b.all) : b.rowOf(x).querySelector(":scope > .lib-agents");
        if (fresh) patchChips(box, fresh);
      }
    }
    if (list === "skills" && tab === "skills") refreshProjectSkills(names, settled);
    if (list === "servers" && tab === "mcp") {
      for (const row of page.querySelectorAll(".lib-projserver")) {
        if (!names.has(row._server)) continue;
        const dir = row.closest(".lib-project").dataset.dir;
        const p = lib.projects.find((x) => x.dir === dir), s = items.get(row._server);
        if (p && s) patchChips(row.querySelector(".lib-agents"), scopedChips(p, s, projectMCPAgents(), "server", { blocked: sseBlocked(s) }));
      }
    }
  }

  // What All did, said of the item: on for how many of the agents it went
  // to, and which of them couldn't be given it, and why.
  function reportAll(v, me) {
    const what = ({ servers: "mcp:", hooks: "hook:", env: "env:", subagents: "subagent:", commands: "command:", rules: "rule:" }[me.list] || "skill:") + me.name;
    const shown = [...me.box.children].filter((x) => isChip(x) && !cannot(x)).flatMap((x) => idsOf(x).filter((id) => !x.dataset.fixed?.split("\t").includes(id)));
    const n = shown.filter((id) => me.want.includes(id)).length;
    const bad = (v.result?.problems || []).filter((p) => p.what === what && shown.includes(p.agent));
    if (!bad.length) {
      status(n ? t("{name} is on for all {n} agents", { name: me.name, n }) : t("{name} is off for every agent", { name: me.name }), "ok");
      return;
    }
    const p = bad[0];
    status((n ? t("{name} is on for {ok} of {n} agents", { name: me.name, ok: n - bad.length, n }) : t("{name} couldn't be taken from every agent", { name: me.name })) + " — "
      + t("{agent}: {error}", { agent: nameOf(p.agent), error: p.error }) + (bad.length > 1 ? " " + t("(and {n} more)", { n: bad.length - 1 }) : ""), "warn", 8000);
  }

  // take is the page as magpie answered it, with the rows still being
  // written kept as they were last clicked. A server or skill added,
  // removed or renamed changes what the market calls added (#300): one gone
  // from the library loses its mark at once, and the market is asked again.
  // What a change to the MCP servers alone answers with (library.ReadMCP):
  // reading the whole page again went through every agent's skill folders,
  // seconds of each Save on Windows (zysicyj on X). Every field of the MCP
  // tab's own is taken from it: the telemetry switch answers with this part
  // alone, and kept the page's old mcpNoTrack, so it never moved (ggbr on
  // Discord).
  const MCP_PART = ["agents", "servers", "foundServers", "projects", "plugins", "mcpHub", "mcpNoTrack",
    "hubPath", "hubNote", "hubName", "hubAllTools", "hubCode", "hubFindsItself", "hubOnDemandOver", "hubOnDemandQuery", "iconsDue"];
  // The servers' websites are being asked for their icons (iconsDue): the
  // page is read again for them a few times, then left to the next read.
  const ICON_READS = [3000, 8000, 20000];
  let iconReads = 0, iconTimer = 0;
  function awaitIcons(due) {
    if (!due) iconReads = 0;
    else if (!iconTimer && iconReads < ICON_READS.length) {
      iconTimer = setTimeout(async () => {
        iconTimer = 0;
        if (!document.querySelector(".proto-menu")) await quietLoad(); // not from under a menu
        awaitIcons(lib.iconsDue); // one that didn't read, a dialog being open, took its turn too
      }, ICON_READS[iconReads++]);
    }
  }
  function take(v) {
    // a rule renamed or removed, here or elsewhere, moves its share: the
    // tags ask again when next drawn. A change to the MCP servers alone
    // moves none
    if (v.part !== "mcp") libSharedAsked = false;
    // A part of the page: the rest stays as last saved, not as previewed.
    if (v.part) {
      const keys = v.part === "mcp" ? MCP_PART : ["instructions"], from = v.part === "mcp" ? v.mcp : v;
      const p = { ...savedView, problems: v.problems, result: v.result };
      for (const k of [...keys, "problems"]) {
        if (k !== "problems") p[k] = from[k];
        partAt[k] = taken + 1;
      }
      v = p;
    } else if (v !== lib) wholeAt = taken + 1; // lib taken again is no newer than it was
    // What the reader hid stays hidden while it still fails and nothing
    // else does: every change writes every agent again, so a file magpie
    // can't stat fails at each one (#3745). A failure not hidden brings the
    // card back whole, and an item written meanwhile is new when it fails
    // again. v.problems is everything that stands, whatever answered.
    const failing = new Set((v.problems || []).filter(failure).map(problemKey));
    for (const k of hid) if (!failing.has(k)) hid.delete(k);
    if ([...failing].some((k) => !hid.has(k))) hid.clear();
    const was = lib && shelf();
    savedView = v;
    chipView();
    taken++;
    awaitIcons(v.iconsDue);
    if (agentless() !== wasAgentless) {
      wasAgentless = agentless();
      try { localStorage.setItem("magpie.libAgentless", wasAgentless ? "1" : "0"); } catch {}
    }
    if (!was || shelf() === was) return;
    for (const [kind, list] of [["mcp", lib.servers], ["skills", lib.skills]]) {
      const m = market[kind];
      if (!m.items) continue;
      const names = new Set((list || []).map((x) => x.name));
      for (const x of m.items) if (x.have && !names.has(x.have)) x.have = "";
      drawMarket(kind);
      fetchMarket(kind);
    }
  }
  function patchChips(box, fresh) {
    box._later = null;
    if (morphChips(box, fresh)) return;
    if (!box.classList.contains("fanned")) { box.replaceWith(fresh); return; }
    // A gone agent or a change behind +n must not move any target until
    // the reader leaves. Keep even the old All button's set of agents.
    morphChips(box, fresh._pinned(box._layout));
    box._later = () => {
      const row = box.parentElement;
      if (!row || !box.isConnected) return;
      box.replaceWith(fresh);
      handRoom(row, fresh, Number(fresh.style.getPropertyValue("--lib-agent-count")));
      holdHand(row, fresh);
    };
  }
  function morphChips(box, fresh) {
    const was = [...box.children], now = [...fresh.children];
    const key = (c) => c.dataset.agent || c.dataset.members || c.dataset.more;
    if (was.length !== now.length || was.some((c, i) => key(c) !== key(now[i]))) return false;
    box._binding = fresh._binding;
    box._layout = fresh._layout;
    was.forEach((c, i) => {
      const n = now[i];
      if (n.dataset.members) {
        c.dataset.lit = n.dataset.lit;
        c.dataset.fixed = n.dataset.fixed;
        const count = c.querySelector(":scope > .cnt");
        if (count) count.textContent = n.querySelector(":scope > .cnt").textContent;
      }
      c.className = n.className + (c.classList.contains("open") ? " open" : "");
      c.title = n.title;
      if (cannot(n)) c.setAttribute("aria-disabled", "true"); else c.removeAttribute("aria-disabled");
      if (n.hasAttribute("aria-pressed")) c.setAttribute("aria-pressed", n.getAttribute("aria-pressed"));
      c.onclick = n.onclick;
      c._choose = n._choose;
      c._can = n._can;
    });
    return true;
  }

  // ---------- loading and changing ----------

  // quiet is a read on coming back to the window: the page is drawn again
  // only when the library changed meanwhile, so a click that brings the
  // window forward doesn't redraw what it clicked on.
  // The first read is a glance: the page but for the skills the agents
  // have of their own and which copies are out of date, which take reading
  // their skill folders through, and on a machine with many big skills
  // that took minutes before anything showed (0day404, #541). It is drawn
  // at once, and the whole page after it; only the Skills tab shows what
  // the glance left out, so the others aren't drawn again for it.
  async function load(quiet) {
    let glanced = false;
    readFollow();
    if (!lib) {
      renderLoading();
      const at = taken;
      try {
        const g = await api("library?glance=1");
        if (!lib && taken === at) {
          take(g);
          glanced = true;
          render();
        }
      } catch {}
    }
    try {
      const at = taken;
      const v = await api("library");
      // a change answered meanwhile, with the library as it is after it;
      // one answered with a part of it, newer than this read in that part
      if (taken !== at) {
        if (wholeAt > at) return;
        for (const k of Object.keys(partAt)) if (partAt[k] > at) v[k] = savedView[k];
      }
      const was = lib && seen(lib);
      take(v);
      if (glanced && tab !== "skills") return;
      if ((quiet === true || glanced) && seen(lib) === was) return;
      // opening the page (its nav clicked, while on it too) draws it again
      // only for a change, or for RTK's tab, which is asked again: a page
      // drawn over again replaced the row under the reader's pointer (#3099)
      if (quiet === "open" && seen(lib) === was && tab !== "rtk" && tab !== "bili" && tab !== "ctxmode" && page.querySelector(":scope > .lib-body")) return;
      rtk = null; // asked again when its tab is drawn: an agent may have been installed since
      bili = null;
      cmode = null;
      piView = null;
      ompView = null;
      render();
    } catch (e) {
      status(e.message, "err");
    }
  }
  // the library as the page shows it: what a change did is said once, not shown
  const seen = (v) => JSON.stringify({ ...v, result: undefined, iconsDue: undefined });

  // Every change answers with the page as it is after it, and what it did;
  // one to the instructions with them alone, the rest kept as it is (#1624).
  // One change is on its way at a time: while it is, the page's buttons
  // can't be pressed and the one pressed says it is saving, so a second
  // click doesn't make or remove a set twice (Hipple, #1624: a minute a
  // click with nothing to show for it).
  let changing = false;
  // what a change says while it is on its way, on the button pressed and in
  // the status: what it does, Saving… only for the rest (yuu_xin04 on X: a
  // skill's Remove said Saving…). word is a caller's own, for a path that
  // does more than one thing.
  function doing(path) {
    const [what, verb = ""] = path.split("/");
    if (verb.startsWith("remove")) return t("Removing…");
    if (verb === "import" || path === "instructions/from-market") return t("Importing…");
    if (verb === "install") return t("Installing…");
    if (what === "market" || verb === "add-new") return t("Adding…");
    if (verb === "update" || verb === "upgrade" || path === "all/sync") return t("Updating…");
    return t("Saving…");
  }
  // what fetches something and installs it: one with warnings no list
  // showed isn't installed until they were (library.UnseenError)
  const INSTALLS = ["plugins/install", "skills/install", "skills/add-calls", "market/skill", "subagents/import"];
  async function change(path, body, done, settled, word) {
    const ok = await makeChange(path, body, done, settled, word);
    const held = ok && INSTALLS.includes(path) && lib.result?.warned;
    if (!held?.length) return ok;
    if (!await askInstall(held)) return false;
    // what was seen before stays seen: the next answer has the others only
    const seen = [body.seen, ...held.map((h) => h.seen)].filter(Boolean).join(",");
    return change(path, { ...body, seen, job: undefined }, done, settled, word);
  }

  // The warnings of what an install fetched that nobody was shown (#11227):
  // a plugin of the Claude market, one its marketplace keeps in another
  // repository, a list left open till its download was gone. Asked over the
  // sheet Install was pressed in, which stays as it is on Cancel.
  async function askInstall(held) {
    const k = await loadCheck();
    if (!k) { status(t("Couldn't check it: {error}", { error: "skillcheck.js" }), "err", 6000); return false; }
    const ask = el("dialog", "action-confirm lib-installask");
    ask.setAttribute("aria-labelledby", "libInstallAsk");
    const head = el("h2", "", held.length === 1 ? t("Install {name}?", { name: held[0].name }) : t("Install {n} with warnings?", { n: held.length }));
    head.id = "libInstallAsk";
    ask.append(head);
    held.forEach((h, i) => {
      const box = el("div", "lib-scanbox");
      box.append(k.section(h.report, { title: held.length > 1 ? h.name : "", plain: i > 0 }));
      ask.append(box);
    });
    const from = document.activeElement;
    return new Promise((resolve) => {
      const end = (yes) => {
        ask.close();
        ask.remove();
        if (from?.isConnected) from.focus({ preventScroll: true });
        resolve(yes);
      };
      const bar = el("div", "bar"), cancel = button(t("Cancel"), "", () => end(false));
      bar.append(el("span", "grow"), cancel, button(t("Install"), "primary", () => end(true)));
      ask.append(bar);
      ask.addEventListener("cancel", (e) => { e.preventDefault(); end(false); });
      // the sheet under it doesn't see its keys
      ask.addEventListener("keydown", (e) => e.stopPropagation());
      document.body.append(ask);
      ask.showModal();
      cancel.focus({ preventScroll: true });
    });
  }

  async function makeChange(path, body, done, settled, word) {
    if (changing) return false;
    changing = true;
    const ev = window.event;
    const pressed = ev?.type === "click" && ev.target?.closest?.("button:not(.lib-switch):not(.lib-route)");
    // a download's × stays: it stops what is fetched beside the change
    const held = [...document.querySelectorAll("#view-library button, #modal.lib button")].filter((b) => !b.disabled && !b.closest(".lib-dl"));
    for (const b of held) b.disabled = true;
    page.setAttribute("aria-busy", "true");
    word ||= doing(path);
    if (pressed && pressed.textContent.trim()) saving(pressed, word);
    status(word, "", 120000);
    let ok = false;
    try {
      const v = await api("library/" + path, body);
      take(v);
      status(""); // what it did, said next, or nothing for one that says nothing
      // one skill's or plugin's update refused for its new warnings: who
      // asked for it shows them (confirmUpdate), as change does an install's
      if (![...INSTALLS, "skills/update", "plugins/update", "plugins/upgrade"].includes(path) || !lib.result?.warned?.length) report(v.result, done, null, settled);
      ok = true;
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      return false;
    } finally {
      changing = false;
      page.removeAttribute("aria-busy");
      for (const b of held) b.disabled = false;
      if (pressed) doneSaving(pressed);
      if (ok) render();
    }
  }
  // given, for a row's agent chips, is the agents that have it now: an
  // agent written that isn't one of them had it taken out (#332).
  // settled, for the warning's own skills, is the agents settled: the
  // others' own skills, still in the warning, aren't said again in place
  // of what was done (zysicyj on X: each of ten clicks told of the rest)
  function report(res, done, given, settled) {
    if (!res) return;
    // subagents imported from a repository (subagent_import.go)
    const sa = res.subagents;
    if (sa) {
      const n = sa.added?.length || 0, parts = [];
      if (n) parts.push(n === 1 ? t("1 subagent imported") : t("{count} subagents imported", { count: n }));
      if (sa.updated?.length) parts.push(t("updated: {names}", { names: sa.updated.join(", ") }));
      if (sa.had?.length) parts.push(t("already in the library: {names}", { names: sa.had.join(", ") }));
      if (sa.kept?.length) parts.push(t("changed here, left as they are: {names}", { names: sa.kept.join(", ") }));
      const warn = written(res.problems).length;
      if (warn) { const p = written(res.problems)[0]; parts.push(t("{agent}: {error}", { agent: tilde(nameOf(p.agent)), error: p.error })); }
      status(parts.join(" · "), warn ? "warn" : "ok", warn ? 10000 : 6000);
      return;
    }
    // slash commands imported from the agents (command_import.go)
    const ci = res.commands;
    if (ci) {
      const n = (ci.added?.length || 0) + (ci.joined?.length || 0), parts = [n === 1 ? t("1 slash command imported") : t("{count} slash commands imported", { count: n })];
      const warn = written(res.problems).length;
      if (warn) { const p = written(res.problems)[0]; parts.push(t("{agent}: {error}", { agent: tilde(nameOf(p.agent)), error: p.error })); }
      status(parts.join(" · "), warn ? "warn" : "ok", warn ? 10000 : 6000);
      return;
    }
    // an update that found its source without the skill: said so, not
    // as done or failed (スライム on Discord)
    if (res.gone?.length) {
      status(goneSaid(res.gone), "warn", 10000);
      return;
    }
    // updates left for their new warnings, and new skills not taken in for
    // theirs (Hexguu on X), beside what was done
    if (res.warned?.length) {
      const n = res.installed?.length || 0, parts = [updatedSaid(res)];
      if (n) parts.push(n === 1 ? t("1 skill installed") : t("{n} skills installed", { n }));
      withCheck((k) => status([...parts, k.heldSaid(res.warned)].filter(Boolean).join(" · "), "warn", 10000));
      return;
    }
    // skills installed together (lc on Discord): those the library had
    // already, and those left out because another by that name is in the
    // way, are named, beside how many were installed
    const had = res.had || [], skipped = res.skipped || [], linked = res.linked || [];
    if (had.length || skipped.length || linked.length) {
      const n = res.installed?.length || 0, parts = [];
      if (n) parts.push(n === 1 ? t("1 skill installed") : t("{n} skills installed", { n }));
      // a skill from a folder, linked to the one installed (skill_link.go)
      if (linked.length) parts.push(t("updates from GitHub now: {names}", { names: linked.join(", ") }));
      if (res.linkedKept?.length) parts.push(t("files of their own kept with the backups: {names}", { names: res.linkedKept.join(", ") }));
      if (had.length) parts.push(t("already in the library: {names}", { names: had.join(", ") }));
      for (const p of skipped) parts.push(t("{name} skipped: {error}", { name: p.what.replace(/^skill:/, ""), error: p.error }));
      status(parts.join(" · "), skipped.length ? "warn" : "ok", skipped.length ? 12000 : 6000);
      return;
    }
    const told = written(res.problems).filter((p) => !settled || failure(p) || settled.includes(p.agent));
    if (told.length) {
      const p = told[0];
      status(t("{agent}: {error}", { agent: tilde(nameOf(p.agent)), error: problemSaid(p.error) }) + (told.length > 1 ? " " + t("(and {n} more)", { n: told.length - 1 }) : ""), "warn", 8000);
      return;
    }
    const n = res.changed?.length || 0;
    const out = given ? (res.changed || []).filter((id) => !given.includes(id)).length : 0;
    if (done) status(typeof done === "function" ? done(res) : done, "ok");
    else if (out && out === n) status(n === 1 ? t("Removed from {agent}", { agent: nameOf(res.changed[0]) }) : t("Removed from {n} agents", { n }), "ok");
    else if (out) status(t("{n} agents updated", { n }), "ok");
    else if (n) status(n === 1 ? t("Written to {agent}", { agent: nameOf(res.changed[0]) }) : t("Written to {n} agents", { n }), "ok");
    else status(t("Saved — the agents already had it"), "ok");
  }

  // What the last change couldn't write, whole: a chip's amber dot holds
  // only its own item's, so an agent's instructions, its MCP file, a
  // project or a skill that wouldn't update were said once in a toast
  // ("see Library") and shown nowhere.
  // Each is listed on the tab it is about; another tab says only how many
  // wait where, with a button to go there: Claude Desktop's own skills
  // listed one by one on the MCP servers tab read as duplicated servers
  // (#1896). An agent's own skills in the library's way are one row for
  // the agent, settled together, not a write that failed: Try again, which
  // can't change them, is offered only beside a write that did fail.
  function problemsCard() {
    // the write failures the reader hid are left out while they are all
    // that fails; an agent's own skills, still to settle, stay
    const all = written(lib.problems);
    const quiet = all.some(failure) && all.filter(failure).every((p) => hid.has(problemKey(p)));
    const list = quiet ? all.filter((p) => !failure(p)) : all;
    if (!list.length) return null;
    const here = list.filter((p) => !problemTab(p.what) || problemTab(p.what) === tab);
    const away = {};
    for (const p of list) if (!here.includes(p)) away[problemTab(p.what)] = (away[problemTab(p.what)] || 0) + 1;
    const owns = new Map(); // agent → its own skills by the library's names
    const rest = [];
    for (const p of here) {
      if (!failure(p)) {
        if (!owns.has(p.agent)) owns.set(p.agent, []);
        owns.get(p.agent).push(p.what.slice("skill:".length));
      } else rest.push(p);
    }
    // agents whose own go by the very same names are one row, settled
    // together: an app that puts its skill into every agent it finds had
    // the same line sixteen times, down the whole page (normalcoder_ on X).
    // Claude Desktop's own are only ever kept, so it has its own row
    const rows = new Map();
    for (const [id, names] of owns) {
      const key = id === "claude-desktop" ? id : [...names].sort().join("\n") + "\n";
      if (rows.has(key)) rows.get(key).ids.push(id);
      else rows.set(key, { ids: [id], names });
    }
    const taken = [...rows.keys()].filter((k) => k !== "claude-desktop").length;
    const card = el("div", "lib-problems");
    card.setAttribute("role", "status");
    const ttl = el("div", "lib-problems-head");
    const failed = rest.length || list.some((p) => !here.includes(p) && failure(p));
    ttl.append(el("span", "lib-problems-dot"), el("b", "", failed ? t("Some of the Library couldn't be written") : t("Some agents have skills of their own by the library's names")));
    if (failed) {
      const again = button(t("Try again"), "action", () => change("all/sync", {}));
      again.title = t("Writes the library into every agent again");
      // the reader who can't mend it here, or won't now, puts it away; a
      // change's toast still says what failed, and something new that
      // can't be written brings it back (#3745)
      const hide = button("", "lib-x", () => hideFailed(card));
      hide.append(svg("M4.5 4.5l7 7M11.5 4.5l-7 7", 11, 1.6));
      hide.title = t("Hide until something new can't be written");
      ttl.append(again, hide);
    } else if (taken > 1) {
      // every agent's settled the same way at once, one write for them all
      // (zysicyj on X: ten agents of forty each, a click each); Claude
      // Desktop's own are only ever kept. Two buttons, as on each agent's
      // line: behind a menu called All agents they read as a filter
      // (aromxLee on X)
      const own = Object.fromEntries(owns);
      const ids = [...owns.keys()], taking = ids.filter((id) => id !== "claude-desktop");
      const all = el("div", "lib-problems-all");
      if (taking.length) all.append(button(t("Use the library's for all"), "action", () => change("skills/use-library-all", { own }, t("Every agent listed has the library's skills now; their own are kept with the backups"), taking)));
      all.append(button(t("Keep each agent's own"), "action", () => change("skills/keep-own-all", { own }, t("Every agent listed keeps its own skills"), ids)));
      for (const b of all.children) b.title = t("For every agent listed");
      ttl.append(all);
    }
    card.append(ttl);
    const ul = el("ul");
    for (const p of rest) {
      const li = el("li");
      const who = p.what.startsWith("project:") ? tilde(p.agent) : p.agent ? nameOf(p.agent) : "";
      if (who) li.append(el("b", "", who), el("span", "lib-problems-sep", " · "));
      li.append(el("span", "", problemWhat(p.what)), el("span", "lib-problems-err", problemSaid(p.error)));
      ul.append(li);
    }
    // an agent's own skills in the library's way are settled right here:
    // the library's in their place (the agent's kept aside), or the agent's
    for (const { ids, names } of rows.values()) {
      const li = el("li", "lib-problems-own");
      if (ids.length > 1) {
        ownRow(li, ids, names);
        ul.append(li);
        continue;
      }
      const id = ids[0];
      const who = nameOf(id), name = names.join(", ");
      const one = names.length === 1;
      li.append(el("b", "", who), el("span", "lib-problems-sep", " · "), el("span", "", one ? t("Skill {name}", { name }) : t("Skills {names}", { names: name })));
      // Claude Desktop's are Anthropic's built in or made in Desktop, listed
      // in its manifest: kept, never put aside for the library's
      const desktop = id === "claude-desktop";
      li.append(el("span", "lib-problems-err", desktop
        ? (one ? t("Claude Desktop has its own {name}, so it doesn't get the library's", { name }) : t("Claude Desktop has its own of these, so it doesn't get the library's"))
        : (one ? t("{agent} has a skill of its own called {name}, not the same as the library's", { agent: who, name }) : t("{agent} has skills of its own by these names, not the same as the library's", { agent: who }))));
      const body = one ? { name: names[0], agent: id } : { names, agent: id };
      const fix = el("div", "lib-problems-fix");
      if (!desktop) {
        const use = button(t("Use the library's"), "action", () => change("skills/use-library", body, one ? t("{agent} has the library's {name} now; its own is kept with the backups", { agent: who, name }) : t("{agent} has the library's {names} now; its own are kept with the backups", { agent: who, names: name }), [id]));
        use.title = one ? t("Sets {agent}'s own {name} aside with the backups and gives it the library's in its place", { agent: who, name }) : t("Sets {agent}'s own {names} aside with the backups and gives it the library's in their place", { agent: who, names: name });
        fix.append(use);
      }
      const keep = button(t("Keep {agent}'s", { agent: who }), "action", () => change("skills/keep-own", body, one ? t("{agent} keeps its own {name}", { agent: who, name }) : t("{agent} keeps its own {names}", { agent: who, names: name }), [id]));
      keep.title = one ? t("{agent} keeps its own {name}, and the library no longer gives it this skill", { agent: who, name }) : t("{agent} keeps its own {names}, and the library no longer gives it these skills", { agent: who, names: name });
      fix.append(keep);
      li.append(fix);
      ul.append(li);
    }
    if (ul.childElementCount) card.append(ul);
    // and how it goes from now on, set right here: under Advanced alone it
    // was never found, and the card came back with every such skill
    if (taken && (lib.skillOwnWay || "ask") === "ask") card.append(ownWayBar("lib-problems-way", "lib-problems-waypick"));
    const tabNames = { instructions: t("Instructions"), mcp: t("MCP servers"), skills: t("Skills"), hooks: t("Hooks"), env: t("Environment variables"), subagents: t("Subagents"), commands: t("Slash commands"), rules: t("Rules"), plugins: t("Claude plugins") };
    const others = Object.keys(away).filter((k) => k in tabNames && shownTabs().some(([id]) => id === k));
    if (others.length) {
      const more = el("div", "lib-problems-away");
      for (const k of others) {
        const go = button(t("{tab}: {n} more", { n: away[k], tab: tabNames[k] }), "action", () => openTab(k));
        go.dataset.tab = k;
        more.append(go);
      }
      card.append(more);
    }
    return card;
  }
  // several agents' own by the same names in one line, whose head says
  // already that they are the agents' own
  function ownRow(li, ids, names) {
    const own = Object.fromEntries(ids.map((id) => [id, names])), name = names.join(", ");
    li.append(el("b", "", names.length === 1 ? t("Skill {name}", { name }) : t("Skills {names}", { names: name })), el("span", "lib-problems-sep", " · "), el("span", "", ids.map(nameOf).join(", ")));
    const use = button(t("Use the library's"), "action", () => change("skills/use-library-all", { own }, t("Every agent listed has the library's skills now; their own are kept with the backups"), ids));
    use.title = t("Use the library's: its own is moved to magpie's backups, where you can get it back, and the library's goes in its place.");
    const keep = button(t("Keep their own"), "action", () => change("skills/keep-own-all", { own }, t("Every agent listed keeps its own skills"), ids));
    keep.title = t("For every agent listed");
    const fix = el("div", "lib-problems-fix");
    fix.append(use, keep);
    li.append(fix);
  }
  // a write that failed, as against an agent's own skill in the library's
  // way, which is the agent's to settle
  function failure(p) {
    return !p.unfit && !(p.own && p.what.startsWith("skill:") && p.agent);
  }
  // what a change couldn't write, without the agents that can't take an
  // item by what they are (library.Problem.Unfit): Claude Desktop off
  // magpie's gateway ticked on a remote server is said on the server's
  // row, not listed as a failure (WaiooT on X)
  function written(ps) {
    return (ps || []).filter((p) => !p.unfit);
  }
  // a failure is the same from one sync to the next by its agent and its
  // item: the error can name a temp file new at each write (edit.WriteAtomic)
  function problemKey(p) {
    return p.agent + "\n" + p.what;
  }
  function hideFailed(card) {
    const focused = card.contains(document.activeElement);
    for (const p of lib.problems || []) if (failure(p)) hid.add(problemKey(p));
    // the view keeps its scroll, as render keeps it for Try again:
    // Chromium's scroll anchoring would move it as the card goes
    const top = page.scrollTop;
    syncProblems();
    page.scrollTop = top;
    // the keyboard's place: the card's next button, or the tab open
    if (focused) (page.querySelector(":scope > .lib-problems button") || page.querySelector(".lib-tabs .opt.on"))?.focus({ preventScroll: true });
  }
  // the tab a problem is about; "" is one shown on every tab
  function problemTab(what) {
    return { instructions: "instructions", mcp: "mcp", skill: "skills", skills: "skills", project: "skills", hook: "hooks", hooks: "hooks", env: "env", subagent: "subagents", command: "commands", rule: "rules", plugin: "plugins" }[what.split(":")[0]] || "";
  }
  function problemWhat(what) {
    const [kind, ...rest] = what.split(":");
    const name = rest.join(":");
    if (kind === "instructions") return t("Instructions");
    if (kind === "mcp") return name ? t("MCP server {name}", { name }) : t("MCP servers");
    if (kind === "skill") return t("Skill {name}", { name });
    if (kind === "hook") return t("Hook {name}", { name });
    if (kind === "subagent") return t("Subagent {name}", { name });
    if (kind === "command") return t("Slash command {name}", { name: "/" + name });
    if (kind === "rule") return t("Rule {name}", { name });
    if (kind === "project") return name ? t("Skill {name}", { name }) : t("The project");
    return what;
  }
  const fileProblem = (agent, what) => (lib.problems || []).filter((p) => p.agent === agent && p.what === what).map((p) => p.error).join("\n");
  function fileMark(problem) {
    const mark = el("span", "lib-filemark");
    mark.title = problem;
    mark.setAttribute("role", "img");
    mark.setAttribute("aria-label", t("Not written") + ": " + problem);
    return mark;
  }
  // a chip's write changes the list without drawing the page again: the
  // card is put right in place (the chip clicked is held where it is on the
  // screen by app.js, as for any click)
  function syncProblems() {
    page.querySelector(".lib-mcpfiles")?.replaceWith(mcpFileProblems());
    const was = page.querySelector(":scope > .lib-problems");
    const card = problemsCard();
    if (!was && !card) return;
    if (was && card && was.textContent === card.textContent) return;
    if (was && card) was.replaceWith(card);
    else if (was) was.remove();
    else page.querySelector(":scope > .lib-head")?.after(card);
  }

  // Until the library comes, the page is drawn as it will be: the real tabs
  // (one can be picked already) and, for the tab open, its rows in outline,
  // so nothing moves when they're filled in. The outline shows only if the
  // wait is long enough to see it.
  function renderLoading() {
    page.replaceChildren();
    shown = "";
    // on the tab render will open (it opens on MCP with no agent), which
    // isn't kept: the library may have an agent now
    let on = tabsAgentless() && (!tabPicked || !AGENTLESS_TABS.includes(tab)) ? "mcp" : "";
    if (!on) { shownTab(); on = tab; }
    page.append(libHead(null, on), skeleton(on));
  }

  function skeleton(which) {
    const box = el("div", "lib-body lib-skel");
    box.setAttribute("aria-busy", "true");
    const bar = (w, h, cls = "") => {
      const b = el("span", "skeleton " + cls);
      b.style.cssText = `width:${w};height:${h}px`;
      return b;
    };
    // name and path lengths vary, as they will
    const widths = [[34, 46], [22, 40], [30, 52], [26, 38], [38, 44], [20, 36], [28, 48]];
    const rows = (n, sw) => {
      const list = el("div", "list lib-list");
      for (let i = 0; i < n; i++) {
        const [a, b] = widths[i % widths.length];
        const row = el("div", "row lib-row");
        const who = el("div", "who");
        who.append(bar(a + "%", 10), bar(b + "%", 8));
        row.append(bar("26px", 26, "lib-sk-icon"), who, el("span", "grow"));
        if (sw) row.append(bar("34px", 20, "lib-sk-switch"));
        list.append(row);
      }
      return list;
    };
    const head = (w) => {
      const rh = el("div", "row-head");
      rh.append(bar(w, 8));
      return rh;
    };
    const intro = el("div", "lib-intro lib-sk-intro");
    intro.append(bar("min(520px, 80%)", 9));
    box.append(intro);
    if (which === "instructions") {
      const card = el("div", "list lib-list");
      const ch = el("div", "row lib-row");
      ch.append(bar("26px", 26, "lib-sk-icon"), bar("150px", 11));
      card.append(ch, rows(1, false).firstChild);
      box.append(card, head("60px"), rows(6, true));
    } else if (which === "rtk" || which === "bili" || which === "ctxmode") {
      box.append(rows(1, false), head("60px"), rows(which === "rtk" ? 5 : 3, true));
    } else if (which === "memory") {
      box.append(rows(1, true), rows(6, false));
    } else if (which === "pi" || which === "omp") {
      box.append(head("60px"), rows(4, true));
    } else {
      box.append(rows(5, true));
    }
    return box;
  }

  function openTab(id) {
    if (id !== askedTab) askedTab = "";
    for (const m of Object.values(libMkt)) m.open = false;
    tab = id;
    tabPicked = true;
    try { localStorage.setItem("magpie.libTab", id); } catch {}
    // RTK's count read afresh each time its tab is opened: an agent run
    // since adds to it (#741); the page keeps the last one until then
    if (id === "rtk" && rtk) loadRTK();
    // and which agents have billion-context's plugin: bili switched outside magpie
    if (id === "bili" && bili) loadBili();
    if (id === "ctxmode" && cmode) loadCtx();
    // Pi's extensions too: one installed or changed outside magpie since
    if (id === "pi" && piView) loadPi();
    if (id === "omp" && ompView) loadOmp();
    // and the plugins and packages the agents installed themselves
    if (NATIVE_TABS.includes(id) && nativeView) loadNative();
    // memory too: agents save to it while the page is open
    if (id === "memory" && mem) loadMemory();
    if (!lib) return page.querySelector(":scope > .lib-skel")?.replaceWith(skeleton(id));
    render(); syncLists();
    if (id === "mcp") retryFailed(true, 10000);
  }

  // The page's tabs, in their order, and those it shows: the reader can
  // hide a tab they don't use (Plugins › Built-in › Library's Sections,
  // lantian_x on X). The plugin's hide setting is the page's alone: the
  // library gives agents what a hidden tab holds as before. One tab always
  // shows, and one opened from another page (server) shows while it is open.
  // Hooks, environment variables, subagents, slash commands and rules are
  // read by some agents only (gizmo_ds on X: much of the Library's list is
  // for certain agents). Each of these tabs shows while an agent here can
  // be given what it holds, the library has some of it, or a project's
  // agents can take it (Antigravity's project hooks); it comes back with
  // such an agent, as Pi's does with a Pi. Until the library comes, those
  // left out are the ones left out last time, so the sidebar's list keeps
  // its length as it loads. A page with no list of who takes them (a
  // library read in part) can't tell, and shows the tab.
  const SOME_AGENTS = { hooks: "hookAgents", env: "envAgents", subagents: "subagentAgents", commands: "commandAgents", rules: "ruleAgents" };
  let untakenWas = "";
  try { untakenWas = localStorage.getItem("magpie.libUntaken") || ""; } catch {}
  function served(id) {
    if ((lib[id] || []).length || !Array.isArray(lib[SOME_AGENTS[id]])) return true;
    if (id === "hooks") return hookAgents().some((a) => !hookAgentOf(a.id).no) || (lib.foundHooks || []).some((f) => !f.own) || shownAgents().some((a) => a.projectHooks);
    if (id === "env") return envAgents().some((a) => !envBlocked()(a));
    if (id === "subagents") return subagentAgents().some((a) => !subagentBlocked(a)) || shownAgents().some((a) => a.projectSubagents);
    if (id === "commands") return commandAgents().some((a) => !commandBlocked(a));
    return ruleAgents().some((a) => !ruleBlocked(a));
  }
  function untaken() {
    if (!lib) return new Set(untakenWas.split(",").filter(Boolean));
    const now = Object.keys(SOME_AGENTS).filter((id) => !served(id)).join();
    if (now !== untakenWas) {
      untakenWas = now;
      try { localStorage.setItem("magpie.libUntaken", now); } catch {}
    }
    return new Set(now.split(",").filter(Boolean));
  }
  function allTabs(n) {
    const few = tabsAgentless();
    if (few) return libTabs(few, n);
    const off = untaken();
    return libTabs(few, n, [
      ...(hasPi() ? [["pi", t("Pi packages")]] : []),
      ...(hasOmp() ? [["omp", t("omp plugins")]] : []),
    ]).filter(([id]) => !off.has(id) || id === askedTab);
  }
  const hiddenTabs = () => new Set(String(ctx.config.hide || "").split(",").map((x) => x.trim()).filter(Boolean));
  let askedTab = ""; // a hidden tab another page opened, shown while it is open
  function shownTabs(n) {
    const all = allTabs(n), hide = hiddenTabs();
    const shown = all.filter(([id]) => !hide.has(id) || id === askedTab);
    return shown.length ? shown : all.slice(0, 1);
  }
  // A right-click on a tab hides it, and the same menu on any tab brings
  // back each one hidden (JiYiice on X: many of the tabs are never used).
  // It saves the plugin's hide setting, as Plugins › Built-in › Library's
  // Sections does; one tab always shows. From 1024 points the sidebar
  // lists the tabs (app.js navSubs): a right-click on its row is its tab's.
  function tabMenu(e, b = e.target.closest(".opt"), at = b) {
    if (!b?.dataset.seg) return;
    e.preventDefault();
    e.stopPropagation();
    const again = agentMenu?.anchor === at;
    closeAgentMenu();
    closeProtoMenu();
    if (again) return;
    const id = b.dataset.seg, all = allTabs(), hide = hiddenTabs();
    const nameOf = (x) => all.find(([y]) => y === x)?.[1] || x;
    const shown = shownTabs().filter(([x]) => !hide.has(x));
    const acts = [];
    if (!hide.has(id)) {
      const last = shown.length <= 1;
      acts.push({ name: t("Hide {tab}", { tab: nameOf(id) }), literal: true, icon: GLYPH.eyeOff, off: last, why: last ? t("One section always shows") : "", run: () => setHidden([...hide, id], t("{name} hidden. Right-click a section to show it again", { name: nameOf(id) })) });
    }
    all.filter(([x]) => hide.has(x)).forEach(([x, name], i) => {
      acts.push({ sep: i === 0 && acts.length > 0, name: t("Show {tab}", { tab: name }), literal: true, icon: GLYPH.eye, run: () => setHidden([...hide].filter((y) => y !== x), "", x) });
    });
    if (acts.length) openRowMenu(at, acts, { x: e.clientX, y: e.clientY });
  }
  document.addEventListener("contextmenu", (e) => {
    const s = e.target.closest?.('.nav-sub[data-view="library"] .nav-s');
    if (!s || typeof navSubItems !== "function") return;
    // the sidebar's rows in its order (navicons.js navSections), each its tab
    const items = navSubItems("library"), order = window.navSections?.("library", items, t) || items.map((b, i) => [b, i]);
    const b = order[[...s.parentElement.querySelectorAll(".nav-s")].indexOf(s)]?.[0];
    if (b) tabMenu(e, b, s);
  });
  async function setHidden(ids, said, open) {
    try {
      await saveHidden(ids.join(","));
      if (said) status(said, "ok");
      if (open) openTab(open);
    } catch (err) {
      status(t(err.message), "err");
    }
  }
  // the hidden tabs saved: the plugin's config comes back through
  // applyFeatures (magpie.configure, then onConfig draws the page)
  async function saveHidden(next) {
    const list = await api("plugins/builtin", { id: "library", config: { hide: next } });
    if (state.settings) state.settings.builtins = list;
    applyFeatures(list);
    return list;
  }

  // the tab open is one the page shows, or the first it does; the pick
  // is kept for when its tab shows again
  function shownTab() {
    const shown = shownTabs();
    if (!shown.some(([id]) => id === tab)) tab = shown[0][0];
  }

  // the tabs and the Library folder; without the library yet (lib is null
  // while it loads) the tabs have no counts and the folder waits
  // the one drawn last is the one watched for its height (headRoom, #8669)
  let heldHead;
  function libHead(counts, on = tab) {
    const head = el("div", "lib-head");
    if (heldHead) headRoom.unobserve(heldHead);
    headRoom.observe(heldHead = head);
    const n = (k) => (counts?.[k] ? " · " + counts[k] : "");
    const tabs = segs(shownTabs(n), on, openTab);
    tabs.classList.add("lib-tabs");
    tabs.oncontextmenu = tabMenu;
    head.append(tabs);
    // the buttons keep together at the end, on a line of their own when the
    // window is too narrow for the tabs and them
    const acts = el("span", "lib-headacts");
    // The MCP servers and Skills tabs' markets are a part of their own
    // (partsBar), not a button here.
    // the market of shared rules or instructions, in place of the tab's
    // list until Back (renderLibMarket)
    if (lib && LIB_KINDS[tab]) {
      const kind = tab, m = libMkt[kind];
      const go = button("", "lib-discover lib-tomarket" + (m.open ? " on" : ""), () => (m.open ? closeLibMarket(kind) : openLibMarket(kind)));
      go.append(glyph(GLYPH.web, "lib-mini"), el("span", "", marketName(kind)));
      go.setAttribute("aria-label", marketName(kind));
      go.title = marketName(kind);
      go.setAttribute("aria-pressed", String(m.open));
      acts.append(go);
    }
    const more = button("", "lib-more", () => lib && reveal(lib.dir));
    more.append(glyph(GLYPH.folder, "lib-mini"), el("span", "", t("Library folder")));
    more.setAttribute("aria-label", t("Library folder"));
    if (lib) more.title = tilde(lib.dir);
    else more.disabled = true;
    // magpie's backups beside it, on every tab: at the foot of a long
    // page they were hard to find (Dade on Discord: 备份在最底部)
    const back = button("", "lib-backups", () => lib && reveal(lib.backups));
    back.append(glyph(GLYPH.backup, "lib-mini"), el("span", "", t("Backups")));
    back.setAttribute("aria-label", t("Backups"));
    if (lib) back.title = t("magpie keeps a copy of every file before it writes it.") + "\n" + tilde(lib.backups);
    else back.disabled = true;
    acts.append(more, back);
    // Artifacts' way in where the header's row has no tab for it (markNav).
    // jumpFrom (app.js) gives the header its Back: nothing on the page led
    // back here (saddestasianman on X)
    const art = button("", "lib-toart", () => { jumpFrom("artifacts"); window.show("artifacts"); });
    art.title = t("Artifacts");
    art.append(glyph(GLYPH.doc, "lib-mini"), el("span", "", t("Artifacts")));
    art.setAttribute("aria-label", t("Artifacts"));
    acts.prepend(art);
    head.append(acts);
    return head;
  }

  // ---------- the page ----------

  function render() {
    if (!lib) return;
    const top = page.scrollTop;
    // a pick list (Find skills', a subagent's or a plugin's) where the
    // reader scrolled it: drawn anew it started at its top on each Select
    // all, poll or return to the window (cool_zjy on X)
    const picks = [...page.querySelectorAll(".lib-picks")].map((l) => l.scrollTop), picksIn = shown;
    const focus = document.activeElement?.dataset?.lib; // keep the caret where the reader is typing
    const caret = focus ? [document.activeElement.selectionStart, document.activeElement.selectionEnd] : null;
    // an editor open before is open still, not opened again: drawn anew
    // it would fade and slide in on every render, which a poll's made a
    // jitter every 2s (Nietzsche_Li on X)
    const had = new Set([...page.querySelectorAll(".lib-detail[data-detail]")].map((d) => d.dataset.detail));
    const memq = tab === "memory" ? page.querySelector(".lib-memq") : null;
    const next = memq ? document.createDocumentFragment() : page;
    if (!memq) page.replaceChildren();
    fits = [];
    // with no agent to write to, the tabs a Remote magpie's client takes
    // from; the tab the reader last picked is kept for when there is one
    if (agentless() && (!tabPicked || !AGENTLESS_TABS.includes(tab))) tab = "mcp";
    // Pi's tab only while a Pi is here; the pick is kept for when one is
    else if (tab === "pi" && !hasPi()) tab = "instructions";
    else if (tab === "omp" && !hasOmp()) tab = "instructions";
    shownTab();
    const head = libHead({ mcp: lib.servers.length, skills: lib.skills.length, hooks: (lib.hooks || []).length, env: (lib.env || []).length, subagents: (lib.subagents || []).length, commands: (lib.commands || []).length, rules: (lib.rules || []).length, plugins: (lib.plugins || []).length });
    next.append(head);
    head.classList.toggle("stuck", top > 0);
    // what changed in a tab is drawn in place: only another tab (or the
    // first one after the skeleton) fades in
    const problems = problemsCard();
    if (problems) next.append(problems);
    let body = el("div", "lib-body" + (shown !== tab ? " enter" : ""));
    shown = tab;
    const fnote = followNote();
    if (fnote) body.append(fnote);
    if (LIB_KINDS[tab] && libMkt[tab].open) renderLibMarket(body, tab);
    else if (tab === "instructions") renderInstructions(body);
    else if (tab === "mcp") renderServers(body);
    else if (tab === "rtk") renderRTK(body);
    else if (tab === "bili") renderBili(body);
    else if (tab === "ctxmode") renderCtx(body);
    else if (tab === "memory") renderMemory(body);
    else if (tab === "pi") renderPi(body);
    else if (tab === "omp") renderOmp(body);
    else if (tab === "hooks") renderHooks(body);
    else if (tab === "env") renderEnv(body);
    else if (tab === "subagents") renderSubagents(body);
    else if (tab === "commands") renderCommands(body);
    else if (tab === "rules") renderRules(body);
    else if (tab === "plugins") renderPlugins(body);
    else renderSkills(body);
    next.append(body);
    // The input and every ancestor up to the page stay connected while an
    // IME composes, even when an asynchronous ranking redraws Memory (#6935)
    const fresh = body.querySelector(".lib-memq");
    if (memq && fresh) {
      const bar = memq.parentElement, before = bar.parentElement;
      memq.placeholder = fresh.placeholder;
      before.className = body.className;
      replaceKeeping(bar, [...fresh.parentElement.childNodes].map((n) => n === fresh ? memq : n));
      replaceKeeping(before, [...body.childNodes].map((n) => n.classList?.contains("lib-membar") ? bar : n));
      replaceKeeping(page, [...next.childNodes].map((n) => n === body ? before : n));
      body = before;
    } else if (memq) page.replaceChildren(next);
    for (const n of body.querySelectorAll(".row-head .note")) if (!n.closest(".fold")) n.title = n.textContent;
    for (const d of page.querySelectorAll(".lib-detail[data-detail]")) if (had.has(d.dataset.detail)) d.classList.add("kept");
    for (const f of fits.splice(0)) f();
    page.scrollTop = top;
    if (tab === picksIn) page.querySelectorAll(".lib-picks").forEach((l, i) => { if (picks[i]) l.scrollTop = picks[i]; });
    syncLists(); // a long list's rows where the view is, before it's painted
    if (focus) {
      const e = page.querySelector(`[data-lib="${CSS.escape(focus)}"]`);
      if (e && e !== document.activeElement) { e.focus({ preventScroll: true }); if (caret && e.setSelectionRange) e.setSelectionRange(caret[0], caret[1]); }
    }
  }

  function empty(title, text, action) {
    const box = el("div", "lib-empty");
    box.append(el("b", "", title), el("p", "", text));
    if (action) box.append(action);
    return box;
  }

  function intro(text) { return el("p", "lib-intro", text); }

  // A computer that follows the server (Settings → Sync → This computer)
  // has what it changes in the Library replaced by the next sync: said
  // above the tabs the sync carries, with the way to that setting (a
  // report on X: a skill added here was taken for deleted by the update).
  let follow = null; // davsync's view, while this computer follows
  async function readFollow() {
    let v = null;
    try { v = await api("davsync"); } catch {}
    const was = follow;
    follow = v && v.on && v.followServer ? { library: !!v.library, memory: !!v.memory } : null;
    if (JSON.stringify(follow) !== JSON.stringify(was) && lib && page.isConnected) render();
  }
  function followNote() {
    const part = tab === "memory" ? "memory" : ["instructions", "mcp", "skills", "hooks", "env", "subagents", "commands", "rules", "plugins"].includes(tab) ? "library" : "";
    if (!part || !follow?.[part]) return null;
    const p = el("p", "lib-intro lib-follow", t("This computer follows the server: what you change here is replaced by the next sync.") + " ");
    const go = button(t("Sync settings"), "link", (e) => openSettingsAt(e, "sync", "#syncList .sync-follows"));
    p.append(go);
    return p;
  }

  // ---------- memory ----------

  // What the agents know about the user and their projects, shared by all
  // of them (internal/memory): agents search it and save to it through the
  // Magpie Memory server, and the ones ticked for instructions read its
  // digest. A memory an agent only guessed waits under Suggested until the
  // user keeps it.
  let mem = null;        // /api/memory
  let dist = null;       // /api/memory/distill: conversations read into memory
  let distPoll = 0;
  let sem = null;        // /api/memory/semantic: search by meaning (memembed)
  let cm = null;         // /api/memory/claudemem: claude-mem's memories not here yet (#8642)
  let cmBusy = false;
  let semPoll = 0;
  let memRank = null;    // {q, status, ids}: the search's ranking by meaning, best first
  let rankT = 0;
  let memLoading = false;
  let memQ = "";         // the search typed
  let memStatus = "active";
  let memScope = "";     // "" every scope
  let memOpen = null;    // the memory open to edit, or "new"
  let memDraft = null;   // its fields as typed
  let memRemoving = null; // the memory whose Delete was clicked once
  let memMore = false;   // the Advanced fold under the card, opened by the user
  let instrMore = false; // the one under the instructions' agents
  let mcpMore = null;    // the MCP tab's Advanced fold, as the user left it
  let skillMore = null;  // the Skills tab's Advanced fold, as the user left it
  // Select (RealZeroP27 on X): a box on each memory shown, and a bar that
  // keeps, archives, restores or deletes the ones picked at once
  let memPicking = false;
  const memPicked = new Set(); // ids
  let memAnchor = null;  // the one picked or unpicked last: a Shift-click's range starts there
  let memSure = false;   // the bar's Delete was clicked once
  let memShown = [];     // the memories listed, in their order
  // the list draws its first MEM_PAGE and Show more adds as many again:
  // drawn whole, 18,750 imported memories took seconds a redraw, and one
  // ran on every key typed in the search (ApocalypseYun on X)
  const MEM_PAGE = 100;
  let memLimit = MEM_PAGE;
  const MEM_KINDS = ["profile", "preference", "rule", "reference", "fact", "procedure", "episode"];
  const kindName = (k) => ({ profile: t("About you"), preference: t("Preference"), rule: t("Rule"), reference: t("Reference"), fact: t("Fact"), procedure: t("How-to"), episode: t("Decision") })[k] || k;
  function scopeName(s) {
    if (!s || s === "global") return t("Everywhere");
    if (s.startsWith("project:")) {
      const k = s.slice(8), p = mem?.projects?.[k];
      return p?.name || k;
    }
    if (s.startsWith("agent:")) return t("Only {agent}", { agent: nameOf(s.slice(6)) });
    return s;
  }
  async function loadMemory() {
    if (memLoading) return;
    memLoading = true;
    try {
      [mem, dist, sem, cm] = await Promise.all([api("memory"), api("memory/distill").catch(() => null), api("memory/semantic").catch(() => null), api("memory/claudemem").catch(() => null)]);
    } catch (e) {
      status(e.message, "err");
    }
    memLoading = false;
    if (tab === "memory" && mem) render();
    distWatch();
    semWatch();
    rankSoon();
  }
  function memDirty() {
    if (!memOpen || !memDraft) return false;
    const m = mem?.memories.find((x) => x.id === memOpen);
    if (!m) return !!memDraft.text.trim();
    return memDraft.text !== m.text || memDraft.why !== (m.why || "") || memDraft.tags !== (m.tags || []).join(", ") || memDraft.kind !== m.kind || memDraft.scope !== m.scope;
  }
  let memBusy = false;
  async function memChange(path, body, done) {
    if (memBusy) return false;
    memBusy = true;
    page.setAttribute("aria-busy", "true");
    try {
      const v = await api(path, body);
      mem = v;
      if (v.problem) status(v.problem, "err", 10000);
      else if (done) status(done, "", 4000);
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      return false;
    } finally {
      memBusy = false;
      page.removeAttribute("aria-busy");
      render();
    }
  }
  // a picker: the app's menu, never a <select>
  function menuButton(text, cls, onclick) {
    const b = el("button", "sess-pick lib-menu " + cls);
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.append(el("span", "", text), svg(CHEV, 11, 1.6));
    b.onclick = (e) => { e.stopPropagation(); onclick(e); };
    return b;
  }
  const memTags = (s) => s.split(/[,，]/).map((x) => x.trim()).filter(Boolean);
  function openMemory(m) {
    memRemoving = null;
    if (!m) { memOpen = "new"; memDraft = { text: "", why: "", tags: "", kind: "preference" }; memDraft.scope = memNewScope(memDraft.kind); return; }
    memOpen = m.id;
    memDraft = { text: m.text, why: m.why || "", tags: (m.tags || []).join(", "), kind: m.kind, scope: m.scope };
  }
  // where a new memory of kind k holds until the user picks (#8188), as
  // memory_save and memdistill keep it (memory.DefaultScope): everywhere
  // for the kinds /api/memory names, else the project the list is
  // narrowed to; narrowed to none, everywhere. The filter finds memories,
  // it doesn't put them somewhere.
  const memNewScope = (k) => memScope.startsWith("project:") && !(mem.globalKinds || []).includes(k) ? memScope : "global";
  async function saveMemory() {
    if (!memDraft || !memDraft.text.trim()) return;
    const isNew = memOpen === "new";
    const body = { text: memDraft.text.trim(), why: memDraft.why.trim(), tags: memTags(memDraft.tags), kind: memDraft.kind, scope: memDraft.scope };
    if (!isNew) body.id = memOpen;
    if (await memChange("memory", body, isNew ? t("Remembered") : t("Saved"))) { memOpen = null; memDraft = null; render(); }
  }
  // every scope a memory is kept in, and the places one can be put
  function memScopes(withAgents) {
    const out = ["global"];
    for (const k of Object.keys(mem.projects || {})) out.push("project:" + k);
    for (const m of mem.memories) if (!out.includes(m.scope) && (withAgents || !m.scope.startsWith("agent:"))) out.push(m.scope);
    if (withAgents) for (const a of chosenOf(shownAgents())) if (!out.includes("agent:" + a.id.split("@")[0])) out.push("agent:" + a.id.split("@")[0]);
    return out;
  }
  function renderMemory(body) {
    // with no agent here nothing reads the summary in its instructions: the
    // agents are another computer's, and reach memory through Magpie Memory
    const here = !agentless();
    body.append(intro(here
      ? t("What your agents know about you and your projects, shared by all of them. They search it and save to it with Magpie Memory, and the agents switched on under Instructions read a summary of it.")
      : t("What your agents know about you and your projects. Agents on another computer search it and save to it with Magpie Memory, through the MCP router and a gateway key let use it.")));
    if (!mem) {
      loadMemory();
      body.append(skeleton("memory").lastChild);
      return;
    }
    body.append(memStats());
    const card = el("div", "list lib-list lib-memcard");
    if (here) {
      const row = el("div", "row lib-row lib-memdigest");
      const who = el("div", "who");
      who.append(el("div", "name", t("In the agents' instructions")));
      who.append(el("div", "sub", mem.agents.length ? mem.agents.map(nameOf).join(", ") : t("No agent is switched on under Instructions")));
      const sw = toggle(mem.digest, t("In the agents' instructions"), (on) => memChange("memory/digest", { on }, on ? t("The agents read the memories' summary") : t("The memories' summary is taken out of the agents' instructions")));
      row.append(glyph(GLYPH.doc), who, sw);
      card.append(row);
    }
    if (dist) card.append(distillRow(), dreamRow());
    if (sem) card.append(semRow());
    if (cm?.error || cm?.new > 0) card.append(claudeMemRow());
    if (!lib.servers.some((s) => s.name === "magpie-memory")) {
      const r = el("div", "row lib-row lib-memtools");
      const w = el("div", "who");
      w.append(el("div", "name", "Magpie Memory"), el("div", "sub", t("Add it for agents to search and save memories")));
      r.append(glyph(GLYPH.search), w, button(t("Add"), "action", () => change("market/server", { id: "magpie-memory", values: {} }, t("{name} is in the library now", { name: "Magpie Memory" }))));
      card.append(r);
    }
    if (card.childElementCount) body.append(card);
    // what few change, folded under Advanced below the card: while the
    // summary is in the instructions, whether it gives each memory's why
    // (#7780); while conversations are read, whether what is learned is
    // in use at once (#8712). Open while one isn't its default, or while
    // the user keeps it open.
    const keepRow = !!dist?.on, whyRow = here && mem.digest;
    if (whyRow || keepRow) {
      const [more, list] = advFold({ cls: "lib-memmore", open: memMore || !!(whyRow && mem.digestOmitWhy) || !!(keepRow && dist.keep), keep: (o) => { memMore = o; }, inner: "list lib-list" });
      if (whyRow) {
        const r = el("div", "row lib-row lib-memwhy");
        const w = el("div", "who");
        w.append(el("div", "name", t("Include reasons in summary")));
        r.append(glyph(GLYPH.rule), w, toggle(!mem.digestOmitWhy, t("Include reasons in summary"), (on) => memChange("memory/digest", { omitWhy: !on }, on ? t("Reasons are shown in the memories' summary") : t("Reasons are left out of the memories' summary"))));
        list.append(r);
      }
      if (keepRow) {
        const d = dist;
        const r = el("div", "row lib-row lib-memkeep");
        const w = el("div", "who");
        w.append(el("div", "name", t("Keep what is learned at once")));
        r.append(glyph(GLYPH.search), w, toggle(!!d.keep, t("Keep what is learned at once"), (on) => distChange("memory/distill", { on: d.on, model: d.model || "", keep: on })));
        list.append(r);
      }
      body.append(more);
    }

    const all = mem.memories;
    const counts = {};
    for (const m of all) {
      const s = m.status === "superseded" ? "archived" : m.status;
      counts[s] = (counts[s] || 0) + 1;
    }
    const count = (st) => counts[st] || 0;
    const bar = el("div", "lib-membar");
    const q = input(memQ, t("Search memories"));
    q.type = "search";
    q.className = "lib-memq";
    q.dataset.lib = "memq";
    q.oninput = () => { memQ = q.value; memLimit = MEM_PAGE; render(); rankSoon(); };
    q.onkeydown = (e) => e.stopPropagation();
    const sugg = count("candidate");
    const st = segs([
      ["active", t("In use") + (count("active") ? " · " + count("active") : "")],
      ...(sugg || memStatus === "candidate" ? [["candidate", t("To review") + (sugg ? " · " + sugg : "")]] : []),
      ["archived", t("Archived") + (count("archived") ? " · " + count("archived") : "")],
    ], memStatus, (v) => { memStatus = v; memOpen = null; memLimit = MEM_PAGE; render(); rankSoon(); });
    st.classList.add("lib-memstatus");
    const sc = menuButton(memScope ? scopeName(memScope) : t("All"), "lib-memscope", () => openProtoMenu(sc, [{ v: "", name: t("Everywhere and every project"), literalName: true, note: "" }, ...memScopes(true).filter((s) => all.some((m) => m.scope === s)).map((s) => ({ v: s, name: scopeName(s), literalName: true, note: "" }))], memScope, (v) => { memScope = v; memLimit = MEM_PAGE; render(); }, "Where it applies"));
    const words = memQ.trim().toLowerCase().split(/\s+/).filter(Boolean);
    // with search by meaning on, what it ranked comes first, best first,
    // then what holds the words typed and it didn't rank
    const ranked = memRank && memRank.q === memQ && memRank.status === memStatus ? memRank.ids : [];
    const at = new Map(ranked.map((id, i) => [id, i]));
    const shown = all.filter((m) => (memStatus === "archived" ? m.status === "archived" || m.status === "superseded" : m.status === memStatus)
      && (!memScope || m.scope === memScope)
      && (at.has(m.id) || words.every((w) => memWords(m).includes(w))))
      .sort((a, b) => (at.has(b.id) - at.has(a.id)) || (at.get(a.id) - at.get(b.id)) || (!!b.pinned - !!a.pinned) || (b.updated > a.updated ? 1 : b.updated < a.updated ? -1 : 0));
    // what's picked is what's listed: a search, a filter or another
    // status leaves the rest unpicked, and an empty list ends Select
    memShown = shown;
    const listed = new Set(shown.map((m) => m.id));
    for (const id of memPicked) if (!listed.has(id)) memPicked.delete(id);
    if (memAnchor && !memPicked.has(memAnchor) && !listed.has(memAnchor)) memAnchor = null;
    if (memPicking && !shown.length) endMemPick();
    bar.append(q, sc, st, el("span", "grow"));
    if (memPicking || shown.length > 1) bar.append(memPickButton());
    bar.append(button("+ " + t("Add"), "action lib-memadd", () => { endMemPick(); openMemory(null); render(); }));
    body.append(bar);

    if (memStatus === "active" && !words.length && !memScope && !memPicking && (mem.suggestions || []).length) body.append(memSuggestions());
    // what is learned waits here unseen by agents, which read and search
    // only what is approved, or what a second conversation proposed too (#8712;
    // af3g453f on X took 378 of these for memories in use)
    if (memStatus === "candidate" && shown.length) body.append(el("p", "lib-intro lib-memreview", t("Agents don't use these until you approve them or a second conversation says the same.")));
    const list = el("div", "list lib-list lib-mems" + (memPicking ? " picking" : ""));
    if (memOpen === "new") list.append(memDetail(null));
    // the one open to edit is drawn wherever it is in the list
    const upto = Math.max(memLimit, shown.findIndex((m) => m.id === memOpen) + 1);
    for (const m of shown.slice(0, upto)) list.append(...memRow(m));
    if (!shown.length && memOpen !== "new") {
      list.append(el("div", "lib-none", words.length || memScope ? t("No memory matches.")
        : memStatus === "candidate" ? t("Nothing to review.")
        : memStatus === "archived" ? t("Nothing archived.")
        : t("Nothing remembered yet. Tell an agent “remember that…”, or add one here.")));
    }
    body.append(list);
    if (shown.length > upto) body.append(memNext(list, shown, upto));
    if (memPicking) body.append(memPickBar());
  }
  // what a search looks in, made once a memory and language, not on each
  // key typed for every memory
  const memWordsOf = new WeakMap();
  function memWords(m) {
    const lang = intlLang();
    let w = memWordsOf.get(m);
    if (!w || w.lang !== lang) memWordsOf.set(m, w = { lang, s: [m.text, m.why || "", ...(m.tags || []), kindName(m.kind), scopeName(m.scope)].join(" ").toLowerCase() });
    return w.s;
  }
  // the next page of the list, added under the rows drawn, which stay as
  // they are; Select's All and Shift-click count every one listed
  function memNext(list, shown, from) {
    const more = button(t("Show more ({n} left)", { n: (shown.length - from).toLocaleString(intlLang()) }), "action lib-memnext", () => {
      memLimit = from + MEM_PAGE;
      const rows = [];
      for (const m of shown.slice(from, memLimit)) rows.push(...memRow(m));
      list.append(...rows);
      const next = shown.length > memLimit ? memNext(list, shown, memLimit) : null;
      if (next) more.replaceWith(next);
      else more.remove();
      return rows;
    });
    return more;
  }

  // the tab's numbers and trend (memstats.js), imported the first time
  // the tab draws; until then a place of the card's height holds the page
  // still
  let memStatsAsked = false;
  function memStats() {
    if (window.memStatsCard) return window.memStatsCard(mem);
    const hold = el("div", "lib-memstats-hold");
    if (!memStatsAsked) {
      memStatsAsked = true;
      import(new URL("plugins/library/memstats.js", document.baseURI).href).then(() => tab === "memory" && render(), () => { memStatsAsked = false; });
    }
    return hold;
  }

  // the skill check (skillcheck.js), imported the first time a skill's
  // row, sheet or pick is drawn; f runs with it once it is here
  let checkLoad = null;
  const loadCheck = () => window.skillCheck ? Promise.resolve(window.skillCheck)
    : (checkLoad ||= import(new URL("plugins/library/skillcheck.js", document.baseURI).href).then(() => window.skillCheck, () => { checkLoad = null; return null; }));
  function withCheck(f) {
    if (window.skillCheck) return f(window.skillCheck);
    loadCheck().then((c) => c && f(c));
  }

  // what memory suggests (memory.Suggest): a memory learned in several
  // projects to hold everywhere, a procedure searched for often to be a
  // skill; each taken or turned down for good
  function memSuggestions() {
    const list = el("div", "list lib-list lib-memsugg");
    for (const s of mem.suggestions) {
      const r = el("div", "row lib-row");
      r.dataset.sugg = s.key;
      const w = el("div", "who");
      w.append(el("div", "name", firstLine(s.text)));
      const acts = el("div", "lib-acts");
      if (s.to === "global") {
        w.append(el("div", "sub", t("Learned in {projects}", { projects: s.projects.map((k) => mem.projects?.[k]?.name || k).join(", ") })));
        acts.append(button(t("Use everywhere"), "action", () => memChange("memory/promote", { ids: s.ids }, t("It holds everywhere now"))));
      } else {
        w.append(el("div", "sub", t("Searched {n} times", { n: s.uses })));
        acts.append(button(t("Make a skill"), "action", async () => { if (await memChange("memory/skill", { id: s.ids[0] }, t("It is a skill in the library now"))) load(true); }));
      }
      acts.append(button(t("Not now"), "action", () => memChange("memory/decline", { key: s.key })));
      r.append(glyph(s.to === "global" ? GLYPH.web : GLYPH.skill), w, acts);
      list.append(r);
    }
    return list;
  }

  // ---------- some memories, picked, acted on at once ----------

  function endMemPick() {
    memPicking = false;
    memPicked.clear();
    memAnchor = null;
    memSure = false;
  }
  function memPickButton() {
    const b = button(memPicking ? t("Done") : t("Select"), "action lib-select lib-memselect", () => {
      const on = !memPicking;
      endMemPick();
      if (on) { memPicking = true; memOpen = null; memDraft = null; memRemoving = null; }
      render();
      if (on) requestAnimationFrame(() => page.querySelector(".lib-mems .lib-pickbox")?.focus({ preventScroll: true }));
    });
    b.dataset.alt = memPicking ? t("Select") : t("Done"); // as wide as the other, see library.css
    b.title = memPicking ? t("Stop picking memories") : t("Pick some memories and act on them together");
    return b;
  }
  // a click picks one or unpicks it; with Shift, every one from the last
  // clicked to this one takes the last one's state
  function memPick(id, range) {
    const ids = memShown.map((m) => m.id);
    const to = ids.indexOf(id), from = range && memAnchor ? ids.indexOf(memAnchor) : -1;
    if (from >= 0 && to >= 0) {
      const on = memPicked.has(memAnchor);
      for (const x of ids.slice(Math.min(from, to), Math.max(from, to) + 1)) on ? memPicked.add(x) : memPicked.delete(x);
    } else if (memPicked.has(id)) memPicked.delete(id);
    else memPicked.add(id);
    memAnchor = id;
    memSync();
  }
  function memPickAll(on) {
    for (const m of memShown) on ? memPicked.add(m.id) : memPicked.delete(m.id);
    memSync();
  }
  // every box and the bar as the picks are now, without drawing the page
  // again: the box with the focus keeps it
  function memSync() {
    memSure = false;
    for (const row of page.querySelectorAll(".lib-mems .lib-mem")) {
      const on = memPicked.has(row.dataset.id);
      row.classList.toggle("picked", on);
      const box = row.querySelector(".lib-pickbox");
      if (box) box.checked = on;
    }
    page.querySelector(".lib-mempickbar")?.replaceWith(memPickBar());
  }
  // the keys a picked list answers to: ↑ ↓ move between the boxes (with
  // Shift, picking as they go), ⌘A / Ctrl+A picks every one shown, Escape
  // ends Select
  function memPickKeys(e, id) {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); endMemPick(); render(); page.querySelector(".lib-memselect")?.focus({ preventScroll: true }); return; }
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "a") { e.preventDefault(); e.stopPropagation(); memPickAll(memPicked.size !== memShown.length); return; }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    e.stopPropagation();
    let boxes = [...page.querySelectorAll(".lib-mems .lib-pickbox")];
    const i = boxes.findIndex((b) => b.closest(".lib-mem")?.dataset.id === id);
    if (e.key === "ArrowDown" && i === boxes.length - 1) {
      page.querySelector(".lib-memnext")?.click();
      boxes = [...page.querySelectorAll(".lib-mems .lib-pickbox")];
    }
    const next = boxes[i + (e.key === "ArrowDown" ? 1 : -1)];
    if (!next) return;
    next.focus({ preventScroll: true });
    next.closest(".lib-mem")?.scrollIntoView({ block: "nearest" });
    if (e.shiftKey) {
      const nid = next.closest(".lib-mem").dataset.id;
      if (!memAnchor) memAnchor = id;
      memPick(nid, true);
    }
  }
  function memPickBar() {
    const bar = el("div", "row lib-row lib-pickbar lib-mempickbar");
    const n = memShown.filter((m) => memPicked.has(m.id)).length;
    const every = el("label", "lib-pickall");
    const all = el("input", "lib-pickbox lib-mempickall");
    all.type = "checkbox";
    all.checked = n > 0 && n === memShown.length;
    all.indeterminate = n > 0 && n < memShown.length;
    all.onclick = (e) => { e.stopPropagation(); memPickAll(n !== memShown.length); };
    all.onkeydown = (e) => { if (e.key === "Escape") memPickKeys(e, ""); };
    every.append(all, el("span", "", t("All {n}", { n: memShown.length })));
    bar.append(every, el("span", "lib-pickn" + (n ? "" : " none"), n ? t("{n} selected", { n }) : t("Shift-click picks a range")), el("span", "grow"));
    if (n) {
      const ids = memShown.filter((m) => memPicked.has(m.id)).map((m) => m.id);
      const act = async (path, body, done) => {
        const ok = await memChange(path, body, done);
        if (ok) { memPicked.clear(); memAnchor = null; memSure = false; render(); }
      };
      // what the status shown moves them to: kept, archived or brought back
      const to = memStatus === "candidate" ? ["active", t("Approve for use"), t("{n} approved for use", { n })]
        : memStatus === "active" ? ["archived", t("Archive"), t("{n} archived", { n })]
        : ["active", t("Restore"), t("{n} restored", { n })];
      bar.append(button(to[1], "action lib-updall lib-memto", () => act("memory/status", { ids, status: to[0] }, to[2])));
      // deleted on a second click, as one memory's Delete is
      const del = button(memSure ? t("Delete {n} for good", { n }) : t("Delete"), (memSure ? "primary danger-fill" : "action danger") + " lib-updall lib-memdel", () => {
        if (!memSure) {
          memSure = true;
          const b = memPickBar();
          bar.replaceWith(b);
          b.querySelector(".lib-memdel")?.focus({ preventScroll: true });
          return;
        }
        act("memory/remove", { ids }, t("{n} deleted", { n }));
      });
      bar.append(del);
      const c = button(t("Clear"), "lib-updall lib-pickclear", () => { memPicked.clear(); memAnchor = null; memSync(); });
      c.title = t("Unpick them all");
      bar.append(c);
    }
    bar.append(button(t("Done"), "action lib-updall lib-pickdone", () => { endMemPick(); render(); }));
    bar.onkeydown = (e) => { if (e.key === "Escape") memPickKeys(e, ""); };
    return bar;
  }
  // the model conversations are read and memory tidied with: the
  // automatic one or one picked, shared by both rows. One picked
  // translates Discover's descriptions too (translateModel, TonyRL on
  // Discord), which its tooltip says
  function memModelPick(d) {
    const modelName = (id) => { const m = d.models.find((x) => x.id === id); return m ? (m.name || m.id) : id; };
    const auto = d.auto ? t("Automatic") + " · " + modelName(d.auto) : t("Automatic");
    const b = modelButton("lib-menu lib-distmodel", { value: d.model || "", models: d.models, name: d.model ? modelName(d.model) : auto,
      extras: [{ value: "", label: t("Automatic"), note: d.auto ? modelName(d.auto) : t("No models"), icon: d.models.find((x) => x.id === d.auto)?.icon || "generic" }],
      onPick: (v) => distChange("memory/distill", { on: d.on, model: v }) });
    if (d.model) b.title = t("Also translates Discover's descriptions");
    return b;
  }
  // the reasoning level the model reads and tidies at, when its levels
  // are known: Default sends none (RealZeroP27 on X)
  function memEffortPick(d) {
    if (!d.efforts?.length) return null;
    const shown = d.effort ? d.effortNow || d.effort : "";
    const b = menuButton(shown ? t(shown) : t("Default"), "lib-disteffort", () => openProtoMenu(b,
      [{ v: "", name: "Default", note: "The model's own" }, ...d.efforts.map((l) => ({ v: l, name: l, note: "" }))],
      shown, (v) => v !== (d.effort || "") && distChange("memory/distill", { on: d.on, model: d.model || "", effort: v }), "Thinking"));
    b.prepend(effortIcon({ options: d.efforts.map((l) => ({ value: l })), value: shown }));
    b.title = t("How hard this model thinks");
    return b;
  }
  // how far back conversations are read: 7 days unless picked, All the
  // latest 400 (memdistill.Listed); a longer range reads at once
  const rangeName = (n) => n === -1 ? t("All") : n === 365 ? t("1 year") : t("{n} days", { n });
  function memRangePick(d) {
    const cur = d.days || 7;
    const b = menuButton(rangeName(cur), "lib-distrange", () => openProtoMenu(b,
      (d.ranges || [7, 30, 90, 365, -1]).map((n) => ({ v: String(n), name: rangeName(n), literalName: true, note: n === -1 ? "The latest 400 conversations" : "" })),
      String(cur), (v) => +v !== cur && distChange("memory/distill", { on: d.on, model: d.model || "", days: +v }), "How far back it reads"));
    b.title = t("How far back it reads");
    return b;
  }
  // Conversations read into memory (internal/memdistill): what the
  // agents' finished sessions say worth keeping waits under To review.
  // Off until switched on; the model is the automatic one or one picked.
  function distillRow() {
    const d = dist;
    const r = el("div", "row lib-row lib-memdistill");
    const w = el("div", "who");
    w.append(el("div", "name", t("Learn from conversations")));
    let line = t("Reads each finished conversation for what to remember. Agents use what you keep, or what a second conversation says too.");
    let err = false;
    // a run's progress, and what one left, so a long backlog is seen
    // going and Read now reads the rest (RealZeroP27 on X)
    const left = d.left ? " · " + t("{n} not read yet", { n: d.left }) : "";
    if (d.on && d.running) line = d.of ? t("Reading conversations… {n} of {m}", { n: d.doing || 0, m: d.of }) : t("Reading conversations…");
    else if (d.on && d.error) { line = t("Stopped {when}: {error}", { when: ago(d.last), error: d.error }) + left; err = true; }
    else if (d.on && d.last) line = (d.kept ? t("Read {when} · {k} new in use", { when: ago(d.last), k: d.added || 0 }) : t("Read {when} · {k} new to review", { when: ago(d.last), k: d.added || 0 })) + left;
    else if (d.on) line = t("Reads conversations quiet for 30 minutes, every hour");
    w.append(el("div", "sub" + (err ? " err" : ""), line));
    const acts = el("div", "lib-acts");
    if (d.on) {
      acts.append(memModelPick(d), ...[memEffortPick(d)].filter(Boolean), memRangePick(d));
      if (d.canRunHere === false) w.append(el("div", "sub", t("Run by the magpie serving the gateway")));
      else if (!d.running) acts.append(button(t("Read now"), "action lib-distnow", () => distChange("memory/distill/run", {})));
      else if (d.of > 1) acts.append(button(t("Stop"), "action lib-diststop", () => distChange("memory/distill/stop", {})));
    }
    acts.append(toggle(d.on, t("Learn from conversations"), (on) => distChange("memory/distill", { on, model: d.model || "" })));
    r.append(glyph(GLYPH.search), w, acts);
    return r;
  }
  // The nightly tidy (memdistill's Dream): memories that repeat are
  // merged, ones out of date set aside, the last night's undone at once.
  // The model is the one picked above; with reading off, it is picked here.
  function dreamRow() {
    const d = dist;
    const r = el("div", "row lib-row lib-memdream");
    const w = el("div", "who");
    w.append(el("div", "name", t("Tidy up every night")));
    const ch = d.changes || [];
    const merged = ch.filter((c) => c.action === "merge").length, aside = ch.length - merged;
    let line = t("Merges memories that repeat and sets aside ones out of date. What you wrote or pinned stays.");
    let err = false;
    if (d.dreaming) line = t("Tidying…");
    else if (d.dreamSpent) { line = t("Couldn't tidy: the model ran out of room or time before it answered. Another model or a lower thinking level may help."); err = true; }
    else if (d.dreamError) { line = t("Couldn't tidy: {error}", { error: d.dreamError }); err = true; }
    else if (d.dreamt && d.undone) line = t("Tidied {when} · undone", { when: ago(d.dreamt) });
    else if (d.dreamt && ch.length) line = t("Tidied {when} · {m} merged, {a} set aside", { when: ago(d.dreamt), m: merged, a: aside });
    else if (d.dreamt) line = t("Nothing to tidy {when}", { when: ago(d.dreamt) });
    w.append(el("div", "sub" + (err ? " err" : ""), line));
    const acts = el("div", "lib-acts");
    if (ch.length && !d.undone && !d.dreaming) acts.append(button(t("Undo"), "action lib-dreamundo", () => distChange("memory/dream/undo", {}, true)));
    if (d.dream && !d.on) acts.append(memModelPick(d), ...[memEffortPick(d)].filter(Boolean));
    if (d.dream && d.canRunHere === false) w.append(el("div", "sub", t("Run by the magpie serving the gateway")));
    else if (d.dream && !d.dreaming && !d.running) acts.append(button(t("Tidy now"), "action lib-dreamnow", () => distChange("memory/dream/run", {})));
    acts.append(toggle(d.dream, t("Tidy up every night"), (on) => distChange("memory/dream", { on })));
    r.append(glyph(GLYPH.backup), w, acts);
    return r;
  }
  // Search by meaning (memembed): a small model on this computer reads
  // each memory once, and the search finds what means the same in other
  // words or another language. Switched off, the model is deleted.
  function semRow() {
    const s = sem;
    const r = el("div", "row lib-row lib-memsem");
    const w = el("div", "who");
    w.append(el("div", "name", t("Search by meaning")));
    let line = t("Finds memories that mean what you search for, in any language. Downloads a {size} model that runs on this computer.", { size: Math.round(s.size / 1e6) + " MB" });
    let err = false;
    if (s.on && s.downloading) line = t("Downloading the model · {p}%", { p: Math.floor(100 * s.done / (s.size || 1)) });
    else if (s.on && s.error && !s.installed) { line = t("Couldn't download the model: {error}", { error: s.error }); err = true; }
    else if (s.on && s.failed) { line = t("Couldn't read the memories: {error}", { error: s.failed }); err = true; }
    else if (s.on && s.installed && s.read < s.of) line = t("Reading the memories · {n} of {m}", { n: s.read, m: s.of });
    else if (s.on && s.installed) line = t("Finds memories that mean what you search for, in any language, on this computer.");
    w.append(el("div", "sub" + (err ? " err" : ""), line));
    const acts = el("div", "lib-acts");
    if (s.on && s.error && !s.installed && !s.downloading) acts.append(button(t("Try again"), "action lib-semretry", () => semChange(true)));
    acts.append(toggle(s.on, t("Search by meaning"), (on) => semChange(on)));
    r.append(glyph(GLYPH.search), w, acts);
    return r;
  }
  async function semChange(on) {
    try {
      sem = await api("memory/semantic", { on });
    } catch (e) {
      status(e.message, "err", 6000);
    }
    memRank = null;
    render();
    semWatch();
    rankSoon();
  }
  // while the model downloads or the memories are read, the row is read
  // again every 2s
  function semWatch() {
    clearTimeout(semPoll);
    const s = sem;
    if (!s?.on || !(s.downloading || s.reading || (s.installed && s.read < s.of && !s.failed))) return;
    semPoll = setTimeout(async () => {
      if (tab !== "memory") return;
      const was = s.installed, before = JSON.stringify(sem);
      try { sem = await api("memory/semantic"); } catch {}
      if (JSON.stringify(sem) !== before) redrawRow(".lib-memsem", semRow);
      semWatch();
      if (!was && sem.installed) rankSoon();
    }, 2000);
  }
  // the search, ranked by meaning a moment after the typing stops
  function rankSoon() {
    clearTimeout(rankT);
    if (!sem?.on || !sem.installed || !memQ.trim()) { memRank = null; return; }
    rankT = setTimeout(async () => {
      const q = memQ, st = memStatus;
      let r;
      try { r = await api("memory/rank", { q, status: st }); } catch { return; }
      if (q !== memQ || st !== memStatus || tab !== "memory") return;
      memRank = r.ids ? { q, status: st, ids: r.ids } : null;
      render();
    }, 250);
  }
  async function distChange(path, body, reload) {
    try {
      dist = await api(path, body);
      if (reload) mem = await api("memory");
    } catch (e) {
      status(e.message, "err", 6000);
    }
    render();
    distWatch();
  }
  // while a run goes, the row is read again every 2s; when it ends the
  // memories are too, for what it proposed
  function distWatch() {
    clearTimeout(distPoll);
    if (!dist?.running && !dist?.dreaming) return;
    distPoll = setTimeout(async () => {
      if (tab !== "memory") return;
      const before = JSON.stringify(dist), memWas = JSON.stringify(mem);
      try {
        dist = await api("memory/distill");
        if (!dist.running && !dist.dreaming) mem = await api("memory");
      } catch {}
      if (JSON.stringify(mem) !== memWas) render();
      else if (JSON.stringify(dist) !== before) { redrawRow(".lib-memdistill", distillRow); redrawRow(".lib-memdream", dreamRow); }
      distWatch();
    }, 2000);
  }
  // claude-mem's memories (#8642): offered while some aren't here yet,
  // imported in use with their dates and projects, since the user asked
  // for them; one that can't be read says why
  function claudeMemRow() {
    const r = el("div", "row lib-row lib-memclaudemem");
    const w = el("div", "who");
    w.append(el("div", "name", "claude-mem"));
    w.append(el("div", "sub" + (cm.error ? " err" : ""), cm.error || (cm.new === 1 ? t("1 memory to import") : t("{n} memories to import", { n: cm.new }))));
    r.append(glyph(GLYPH.down), w);
    if (cm.error) return r;
    // thousands take a minute: it says so, and a redraw meanwhile keeps it
    const go = button(cmBusy ? t("Importing…") : t("Import"), "action lib-cmimport", async () => {
      if (cmBusy) return;
      cmBusy = true;
      redrawRow(".lib-memclaudemem", claudeMemRow);
      let n = 0;
      try {
        if (await memChange("memory/claudemem", {}, "")) {
          n = mem.imported || 0;
          status(n === 1 ? t("Imported 1 memory") : t("Imported {n} memories", { n }), "ok", 6000);
          if (n) { memStatus = "active"; memLimit = MEM_PAGE; }
        }
        cm = await api("memory/claudemem").catch(() => null);
      } finally {
        cmBusy = false;
      }
      render();
    });
    go.disabled = cmBusy;
    r.append(go);
    return r;
  }
  // a poll's news drawn in its own row of the memory card, so the
  // memories under it, and the one open to edit, stay as they are
  function redrawRow(sel, make) {
    const old = page.querySelector(".lib-memcard > " + sel);
    if (old) old.replaceWith(make());
    else render();
  }
  // a memory folded: its first line, and an ellipsis when more follow
  // (_meouwu on X: a memory of several lines was run into one)
  function firstLine(text) {
    const lines = String(text || "").trim().split(/\r?\n/);
    return lines[0].trimEnd() + (lines.length > 1 ? " …" : "");
  }
  function memRow(m) {
    const isOpen = !memPicking && memOpen === m.id;
    const row = el("div", "row lib-row click lib-mem" + (isOpen ? " open" : ""));
    row.dataset.id = m.id;
    const who = el("div", "who");
    who.append(el("div", "name", isOpen ? m.text : firstLine(m.text)));
    const sub = [scopeName(m.scope), ...(m.tags || []).map((x) => "#" + x)];
    const from = m.origin === "agent" || m.origin === "inferred" ? (m.sources || []).find((s) => s.agent)?.agent : "";
    if (from) sub.push(t("from {agent}", { agent: nameOf(from) }));
    who.append(el("div", "sub", sub.join(" · ")));
    const tags = el("div", "lib-tags");
    if (m.pinned) tags.append(tag(t("Pinned"), "", t("Given to the agents first")));
    tags.append(tag(kindName(m.kind)));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    row.append(who, tags, chev);
    if (memPicking) {
      // a row with a box, which its click ticks rather than opening it
      const box = el("input", "lib-pickbox");
      box.type = "checkbox";
      box.checked = memPicked.has(m.id);
      box.setAttribute("aria-label", m.text);
      box.onclick = (e) => { e.stopPropagation(); memPick(m.id, e.shiftKey); };
      box.onkeydown = (e) => memPickKeys(e, m.id);
      row.prepend(box);
      row.classList.toggle("picked", box.checked);
      // a Shift-click picks a range, not the text between
      row.onmousedown = (e) => { if (e.shiftKey) e.preventDefault(); };
      row.onclick = (e) => { memPick(m.id, e.shiftKey); box.focus({ preventScroll: true }); };
      return [row];
    }
    row.onclick = () => { if (isOpen) { memOpen = null; memDraft = null; } else openMemory(m); render(); };
    return isOpen ? [row, memDetail(m)] : [row];
  }
  function memDetail(m) {
    const d = memDraft;
    const det = el("div", "lib-detail lib-memdetail");
    det.dataset.detail = "mem:" + (m ? m.id : "new");
    const ta = el("textarea", "lib-text small");
    ta.dataset.lib = "mem:" + (m ? m.id : "new");
    ta.value = d.text;
    ta.placeholder = t("What to remember, in a sentence — e.g. Use pnpm, never npm, in this repo");
    ta.oninput = () => { d.text = ta.value; };
    ta.onkeydown = (e) => { e.stopPropagation(); if ((e.metaKey || e.ctrlKey) && (e.key === "s" || e.key === "Enter")) { e.preventDefault(); saveMemory(); } };
    autosize(ta, 52);
    // a new one's text takes the focus when it opens, not on every render
    // after (the reader may be in its tags)
    if (!m) queueMicrotask(() => { if (!det.classList.contains("kept")) ta.focus(); });
    const pick = (label, value, opts, head, set) => {
      const b = menuButton(label(value), "lib-mempick", () => openProtoMenu(b, opts.map((v) => ({ v, name: label(v), literalName: true, note: "" })), value, (v) => { set(v); render(); }, head));
      return b;
    };
    const line = el("div", "lib-memline");
    // a new one's place follows its kind until the user picks one
    line.append(pick(kindName, d.kind, MEM_KINDS, "Kind", (v) => { d.kind = v; if (!m && !d.scopePicked) d.scope = memNewScope(v); }), pick(scopeName, d.scope, memScopes(true), "Where it applies", (v) => { d.scope = v; d.scopePicked = true; }));
    const tg = input(d.tags, t("Tags, separated by commas"));
    tg.className = "lib-memtags grow";
    tg.dataset.lib = "memtags:" + (m ? m.id : "new");
    tg.oninput = () => { d.tags = tg.value; };
    tg.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") saveMemory(); };
    line.append(tg);
    const why = input(d.why, t("Why (optional)"));
    why.className = "lib-memwhy";
    why.dataset.lib = "memwhy:" + (m ? m.id : "new");
    why.oninput = () => { d.why = why.value; };
    why.onkeydown = tg.onkeydown;
    det.append(ta, line, why);
    const acts = el("div", "lib-acts");
    if (m) {
      acts.append(button(m.pinned ? t("Unpin") : t("Pin"), "action", () => memChange("memory", { id: m.id, pinned: !m.pinned })));
      if (m.status === "candidate") acts.append(button(t("Approve for use"), "action", () => memChange("memory", { id: m.id, status: "active" }, t("Approved for use"))));
      else if (m.status === "active") acts.append(button(t("Archive"), "action", () => { memOpen = null; memChange("memory", { id: m.id, status: "archived" }, t("Archived")); }));
      else acts.append(button(t("Restore"), "action", () => { memOpen = null; memChange("memory", { id: m.id, status: "active" }, t("Restored")); }));
      const sure = memRemoving === m.id;
      acts.append(button(sure ? t("Delete for good") : t("Delete"), sure ? "primary danger-fill" : "action danger", () => {
        if (!sure) { memRemoving = m.id; render(); return; }
        memRemoving = null; memOpen = null; memDraft = null;
        memChange("memory/remove", { ids: [m.id] }, t("Deleted"));
      }));
    }
    acts.append(el("span", "grow"), button(t("Cancel"), "", () => { memOpen = null; memDraft = null; memRemoving = null; render(); }), button(m ? t("Save") : t("Remember"), "primary", saveMemory));
    det.append(acts);
    det.onclick = (e) => e.stopPropagation();
    return det;
  }

  // ---------- RTK ----------

  // RTK (rtk-ai.app) cuts down what the shell commands an agent runs print,
  // so their output costs fewer tokens. magpie runs rtk's own installer for
  // each agent switched on, takes out what it wrote for one switched off
  // (with or without rtk), and reads the agents' files for which have it.
  let rtk = null;          // /api/library/rtk
  const rtkBusy = new Set(); // agents being switched
  let rtkLoading = false;
  async function loadRTK() {
    if (rtkLoading) return;
    rtkLoading = true;
    try {
      rtk = await api("library/rtk");
    } catch (e) {
      status(e.message, "err");
    }
    rtkLoading = false;
    if (tab === "rtk" && rtk) render();
  }
  function renderRTK(body) {
    body.append(intro(t("RTK rewrites the shell commands an agent runs — git status, cargo test, ls… — to print only what the model needs, so they cost fewer tokens. Switch it on for an agent and magpie runs RTK's own installer for it.")));
    if (!rtk) {
      body.append(el("div", "row skeleton"));
      loadRTK();
      return;
    }
    const card = el("div", "list lib-card");
    const ttl = el("div", "lib-cardhead");
    // RTK's own mark (rtk-ai.app), drawn in the text's colour
    const logo = el("span", "lib-glyph lib-rtk-logo");
    logo.append(maskSpan("icons/rtk.png"));
    ttl.append(logo, el("b", "", "RTK"), el("span", "grow"));
    if (rtk.path) {
      ttl.append(el("span", "note mono", rtk.version ? "v" + rtk.version : tilde(rtk.path)));
      // a newer release: upgraded the way this rtk was installed
      // …unless the package manager that installed it (winget, Homebrew)
      // doesn't have it yet: an upgrade through it would change nothing
      // (#1025), so none is offered until it does
      const waiting = !rtkUpgrading && rtk.waiting;
      const behind = !waiting && rtk.latest && rtk.version && vNewer(rtk.latest, rtk.version);
      // why there is no upgrade to run: a cargo RTK with no cargo to be
      // found says what to install or run (新v学员)
      const noUpgrade = rtk.noUpgrade === "cargo"
        ? t("RTK was installed with cargo, but magpie can't find cargo to upgrade it. Install Rust from rustup.rs, or run {cmd} in a terminal.", { cmd: rtk.manual })
        : t("magpie can't tell how this RTK was installed — update it the way you installed it");
      if (rtkUpgrading) ttl.append(tag(t("Upgrading…"), "lib-new"));
      else if (waiting) ttl.append(tag(t("v{v} is out · waiting for {via}", { v: rtk.latest, via: rtk.waiting }), "", t("RTK {v} is out, but {via} has {has} so far — usually within a few days. Upgrade comes back once {via} has it.", { v: rtk.latest, via: rtk.waiting, has: rtk.waitingHas || rtk.version })));
      else if (behind) ttl.append(tag(t("v{v} is out", { v: rtk.latest }), "lib-new", t("RTK {v} is the latest release; this one is {have}", { v: rtk.latest, have: rtk.version })));
      else if (rtk.latest && rtk.version) ttl.append(tag(t("Up to date"), "", t("RTK {v} is the latest release", { v: rtk.latest })));
      if (behind || rtkUpgrading) {
        const ub = button(rtkUpgrading ? t("Upgrading…") : t("Upgrade"), "action", upgradeRTK);
        ub.disabled = rtkUpgrading || !rtk.upgrade;
        ub.title = rtk.upgrade ? (rtk.admin ? t("Runs {cmd}, as administrator: Windows asks first", { cmd: rtk.upgrade }) : t("Runs {cmd}", { cmd: rtk.upgrade })) : noUpgrade;
        ttl.append(ub);
      }
      card.append(ttl);
      // an upgrade under way says what it runs; one that failed says why,
      // with the tool's exit code and what it said, until the next try (#741)
      if (rtkUpgrading && rtk.upgrade) card.append(el("p", "lib-rtk-gain", t("Running {cmd} — this can take a few minutes.", { cmd: rtk.upgrade })));
      else if (rtkUpgradeErr) card.append(el("p", "lib-rtk-note lib-rtk-err", t("The upgrade failed: {why}", { why: rtkUpgradeErr })));
      // no upgrade to run: said on the card, not only in the disabled
      // button's tooltip, which a click never shows (新v学员: a cargo RTK
      // on Windows whose Upgrade did nothing)
      else if (behind && !rtk.upgrade) card.append(el("p", "lib-rtk-note lib-rtk-noupgrade", noUpgrade));
      if (rtk.note) card.append(el("p", "lib-rtk-note", rtk.note));
      // found where magpie looks, but not on the PATH the agents get: their
      // hooks run rtk by name, so it does nothing for them (#601)
      if (rtk.offPath) {
        const dir = tilde(rtk.path.replace(/[\\/][^\\/]*$/, ""));
        card.append(el("p", "lib-rtk-note lib-rtk-offpath", t("RTK is in {dir}, which isn't on your PATH. Agents run rtk by name, so they can't find it and RTK does nothing for them (Pi says \"rtk binary not found in PATH\").", { dir })));
        card.append(el("p", "lib-rtk-cmd", !rtk.pathDir
          ? t("Add {dir} to PATH in your shell profile, then check again.", { dir })
          : rtk.pathLink
            ? t("Put RTK on PATH links it into {dir}.", { dir: tilde(rtk.pathDir) })
            : t("Put RTK on PATH adds {dir} to your user PATH.", { dir: tilde(rtk.pathDir) })));
        const acts = el("div", "lib-acts");
        if (rtk.pathDir) {
          const pb = button(rtkPathing ? t("Putting RTK on PATH…") : t("Put RTK on PATH"), "action", pathRTK);
          pb.disabled = rtkPathing;
          acts.append(pb);
        }
        acts.append(button(t("Check again"), rtk.pathDir ? "" : "action", () => { rtk = null; render(); }));
        card.append(acts);
      }
      // RTK's own count (rtk gain): every agent and terminal, all time —
      // said on the page, so an empty one isn't read as magpie counting
      // only some (#741); one rtk couldn't give says why
      const g = rtk.gain;
      const gain = el("p", "lib-rtk-gain", g
        ? t("{saved} tokens saved over {n} commands — {pct}% on average", { saved: tokens(g.saved), n: g.commands.toLocaleString(intlLang()), pct: Math.round(g.pct) })
        : rtk.gainErr
          ? t("magpie couldn't read what RTK saved: {why}", { why: rtk.gainErr })
          : t("Nothing saved yet: the agents' commands go through RTK once it's switched on and the agent is restarted."));
      gain.append(" ", el("span", "lib-rtk-scope", t("RTK's own count (rtk gain): every command run through RTK on this computer, from any agent or terminal.")));
      card.append(gain);
      // Codex's Windows sandbox: rtk runs there as another account, or one
      // that can't write RTK's history, so what it saves isn't in that count
      if (rtk.codexSandbox) card.append(el("p", "lib-rtk-note lib-rtk-sandbox", rtk.codexSandbox === "elevated"
        ? t("Codex runs its commands in its Windows sandbox, as its own sandbox account: RTK keeps what it saves there in that account's history, not yours, so it isn't counted here.")
        : t("Codex runs its commands in its Windows sandbox, which can't write RTK's history: what RTK saves there isn't recorded, so it isn't counted here.")));
      if (rtk.days?.length) card.append(rtkChart(rtk.days));
    } else {
      card.append(ttl);
      card.append(el("p", "lib-rtk-gain", rtkInstalling
        ? t("Installing RTK… this can take a minute.")
        : t("RTK isn't installed. magpie can install it for you, or get it from its site.")));
      if (rtk.install) card.append(el("p", "lib-rtk-cmd", rtk.install));
      // why the last install failed stays on the card, beside Get RTK, not
      // only in a status line gone after ten seconds (Scott__D on X: the
      // install never succeeded, and nothing on the page said why)
      if (rtkInstallErr && !rtkInstalling) card.append(el("p", "lib-rtk-note lib-rtk-err lib-rtk-install-err", t("The install failed: {why}", { why: rtkInstallErr })));
      const acts = el("div", "lib-acts");
      if (rtk.install) {
        const ib = button(rtkInstalling ? t("Installing…") : t("Install RTK"), "action", installRTK);
        ib.disabled = rtkInstalling;
        acts.append(ib);
      }
      acts.append(button(t("Get RTK"), rtk.install ? "" : "action", () => browse(rtk.url)), button(t("Check again"), "", () => { rtk = null; render(); }));
      card.append(acts);
    }
    body.append(card);
    // an agent in WSL runs its distro's own RTK (rtk_wsl.go): one card each
    for (const d of rtk.wsl || []) body.append(rtkDistroCard(d));
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Agents")), el("span", "grow"), el("span", "note", t("restart an agent after switching it")));
    body.append(rh);
    const list = el("div", "list lib-list");
    const rows = rtk.agents.filter((a) => !isHidden(a));
    const [near, far] = splitChosen(rows, "rtk", (a) => a.on);
    for (const a of near) {
      const row = el("div", "row lib-row");
      const who = el("div", "who");
      who.append(el("div", "name", a.name));
      row.append(icon(a.icon), who, el("span", "grow"));
      // an agent in WSL: its distro's RTK, not this computer's
      const kind = a.id.split("@")[0];
      const d = a.wsl ? (rtk.wsl || []).find((x) => x.name === a.wsl) : null;
      const path = a.wsl ? d?.path : rtk.path, offPath = a.wsl ? d?.offPath : rtk.offPath;
      if (a.asleep) row.append(tag(t("Not running"), "", t("WSL {distro} isn't running: magpie doesn't start it to read or change {agent}. Start the distro, then Check again.", { distro: a.wsl, agent: a.name })));
      // its hook calls an rtk that isn't there: switching it off still works
      else if (a.on && !path) row.append(tag(t("RTK missing"), "warn", a.wsl
        ? t("{agent}'s hook calls rtk, which isn't installed in WSL {distro}, so its shell commands fail. Install RTK there, or switch this off.", { agent: a.name, distro: a.wsl })
        : t("{agent}'s hook calls rtk, which isn't installed, so its shell commands fail. Install RTK, or switch this off.", { agent: a.name })));
      // …or one that is, off the PATH the agent gets
      else if (a.on && offPath) row.append(tag(t("Not on PATH"), "warn", a.wsl
        ? t("{agent}'s hook runs rtk by name and can't find it in WSL {distro}, so RTK does nothing for it. Add RTK's folder to PATH there.", { agent: a.name, distro: a.wsl })
        : t("{agent}'s hook runs rtk by name and can't find it, so RTK does nothing for it. Put RTK on PATH above.", { agent: a.name })));
      // an agent RTK has no hook for (rtkNoHook in rtk.go): listed, with its own why
      if (a.noHook) row.append(tag(t("No RTK hook"), "warn", rtkNoHookWhy(a)));
      // RTK before 0.51 installs Antigravity's hook only per project
      else if (a.blocked && kind === "agy") row.append(tag(t("Update RTK"), "warn", t("{agent}'s hook needs RTK 0.51 or newer: older ones install it only per project. Update RTK (brew upgrade rtk, or its installer again), then switch it on.", { agent: a.name })));
      // RTK before 0.44 has no Droid agent
      else if (a.blocked && kind === "droid") row.append(tag(t("Update RTK"), "warn", t("{agent}'s hook needs RTK 0.44 or newer: older ones have no hook for it. Update RTK (brew upgrade rtk, or its installer again), then switch it on.", { agent: a.name })));
      else if (a.blocked && kind !== "opencode") row.append(tag(t("Update RTK"), "warn", t("{agent}'s hook needs RTK 0.50 or newer: older ones only add @RTK.md to AGENTS.md, which rewrites no command. Update RTK (brew upgrade rtk, or its installer again), then switch it on.", { agent: a.name })));
      // OpenCode 2 loads only the plugin RTK 0.52 on writes (rtk-ai/rtk#4187);
      // an older one's, already there, can be switched off
      else if (a.blocked) row.append(tag(t("Update RTK"), "warn", a.on
        ? t("OpenCode 2 refuses to load this plugin: RTK before 0.52 writes it for OpenCode 1. Update RTK (brew upgrade rtk, or its installer again) and switch it on again, or switch this off.")
        : t("OpenCode 2 needs RTK 0.52 or newer: older ones write a plugin for OpenCode 1, which OpenCode 2 refuses to load. Update RTK (brew upgrade rtk, or its installer again), then switch it on.")));
      const sw = toggle(a.on, t("{agent} runs its commands through RTK", { agent: a.name }), (on) => setRTK(a, on));
      if ((!path && !a.on) || a.asleep || (a.blocked && !a.on) || rtkBusy.has(a.id) || rtkInstalling || rtkInstallingIn || rtkUpgrading) sw.disabled = true;
      row.append(sw);
      list.append(row);
    }
    if (far.length) list.append(foldedRow(far, () => { opened.add("rtk"); render(); }, t("Not set up")));
    if (!rows.length) list.append(el("div", "lib-none", t("None of your agents is one RTK has a hook for.")));
    body.append(list);
  }
  // Why RTK has no hook for an agent: each agent's own reason and its own
  // rtk-ai/rtk issue, never another agent's (新v学员 on Discord: Grok Build's
  // said DeepSeek Harness's hooks can't rewrite and linked dsh's issue).
  // Keyed as rtkNoHook in rtk.go; TestRTKNoHookIssuesAreEachAgents holds the
  // two together. An agent with no entry gets no reason and no link.
  function rtkNoHookWhy(a) {
    const agent = a.name;
    switch (a.id.split("@")[0]) {
      case "dsh": return t("RTK can't be given to {agent} yet: RTK works by rewriting the shell command an agent is about to run, and {agent}'s hooks can only allow or deny a command, not change it. RTK's installer has no option for it either (github.com/rtk-ai/rtk/issues/3847).", { agent });
      case "grok": return t("RTK can't be given to {agent} yet: RTK's installer has no option for Grok Build (github.com/rtk-ai/rtk/issues/2136).", { agent });
      case "grok-app": return t("RTK can't be given to {agent} yet: {agent} runs Grok Build, and RTK's installer has no option for Grok Build (github.com/rtk-ai/rtk/issues/2136).", { agent });
      case "qoder": return t("RTK can't be given to {agent} yet: RTK's installer has no option for Qoder (github.com/rtk-ai/rtk/issues/1327).", { agent });
      case "qoder-cn": return t("RTK can't be given to {agent} yet: {agent} is Qoder's China build, and RTK's installer has no option for Qoder (github.com/rtk-ai/rtk/issues/1327).", { agent });
      case "cline": return t("RTK can't be given to {agent} yet: RTK's installer only writes a .clinerules into one project, asking the model to type rtk itself, and has nothing for every project (github.com/rtk-ai/rtk/issues/3841).", { agent });
      case "kimi": return t("RTK can't be given to {agent}: {agent}'s hooks can only allow or deny a command, not change it, so RTK's installer only adds instructions to one project's AGENTS.md and has nothing for every project.", { agent });
      default: return t("RTK can't be given to {agent} yet: RTK has no hook for it.", { agent });
    }
  }
  async function setRTK(a, on) {
    rtkBusy.add(a.id);
    render();
    try {
      rtk = await api("library/rtk", { agent: a.id, on });
      const names = (rtk.restart || [a.id]).map((id) => rtk.agents.find((x) => x.id === id)?.name || id).join(", ");
      status(on ? t("RTK is on for {agent} — restart it to use it", { agent: names }) : t("RTK is off for {agent} — restart it to see it", { agent: names }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    rtkBusy.delete(a.id);
    render();
  }
  // ---------- context-mode ----------

  // context-mode runs an agent's commands and file reads in a sandbox and
  // gives the model only the part it asks for. magpie switches it on and
  // off for one agent at a time with that agent's own plugin or extension
  // command, never context-mode's setup, whose remove puts back every
  // agent's files at once (ctxmode.go).
  let cmode = null;            // /api/library/ctxmode
  const ctxBusy = new Set(); // agents being switched
  const ctxUpdating = new Set(); // agents whose context-mode is being updated
  let ctxLoading = false;
  async function loadCtx() {
    if (ctxLoading) return;
    ctxLoading = true;
    try {
      cmode = await api("library/ctxmode");
    } catch (e) {
      status(e.message, "err");
    }
    ctxLoading = false;
    if (tab === "ctxmode" && cmode) render();
  }
  function renderCtx(body) {
    body.append(intro(t("context-mode runs an agent's commands and file reads in a sandbox and gives the model only the part it asks for, so tool output stays out of its context. Switch it on for an agent and magpie installs it with that agent's own plugin command.")));
    if (!cmode) {
      body.append(el("div", "row skeleton"));
      loadCtx();
      return;
    }
    const card = el("div", "list lib-card lib-ctx");
    const ttl = el("div", "lib-cardhead");
    ttl.append(glyph(GLYPH.sandbox), el("b", "", "context-mode"), el("span", "grow"));
    if (cmode.node) ttl.append(el("span", "note mono", "Node.js " + cmode.node));
    card.append(ttl);
    if (!cmode.nodeOK) {
      // which ones are here, with where: a version manager keeps several,
      // and any of them new enough would have done
      const at = (cmode.nodes || []).map((n) => `${n.version} (${tilde(n.path)})`);
      const have = at.slice(0, 3).join(t(", ")) + (at.length > 3 ? " " + t("(and {n} more)", { n: at.length - 3 }) : "");
      card.append(el("p", "lib-rtk-note lib-rtk-err lib-ctx-node", cmode.node || have
        ? t("context-mode runs on Node.js {min} or later, and this computer has Node.js {version}. Update it, then Check again.", { min: cmode.nodeMin, version: have || cmode.node })
        : t("context-mode runs on Node.js {min} or later, and this computer has no Node.js. Install it, then Check again.", { min: cmode.nodeMin })));
    }
    // context-mode's own record of what it kept out (ctxmode_stats.go):
    // every project on this computer, as its ctx_stats counts it, in its
    // tokens (bytes / 4); one magpie couldn't read is unknown, with why
    const st = cmode.stats;
    const gain = el("p", "lib-rtk-gain lib-ctx-gain", st?.calls
      ? t("{saved} tokens kept out of context over {n} calls — {pct}% of what the tools made", { saved: tokens(Math.round(st.saved / 4)), n: st.calls.toLocaleString(intlLang()), pct: Math.round(100 * st.saved / Math.max(1, st.produced)) })
      : cmode.statsErr
        ? t("magpie couldn't read what context-mode kept out: {why}", { why: cmode.statsErr })
        : t("Nothing kept out yet: an agent's tool calls are counted once it has context-mode and is restarted."));
    if (st?.calls || cmode.statsErr) gain.append(" ", el("span", "lib-rtk-scope", t("context-mode's own count (ctx_stats), every project on this computer.")));
    card.append(gain);
    if (st?.days?.length) card.append(ctxChart(st.days));
    const acts = el("div", "lib-acts");
    acts.append(button(t("Get context-mode"), "", () => browse(cmode.url)));
    if (!cmode.nodeOK) acts.append(button(t("Check again"), "action", () => { cmode = null; render(); }));
    card.append(acts);
    body.append(card);
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Agents")), el("span", "grow"), el("span", "note", t("restart an agent after switching it")));
    body.append(rh);
    const list = el("div", "list lib-list");
    const rows = cmode.agents.filter((a) => !isHidden(a));
    const [near, far] = splitChosen(rows, "ctxmode", (a) => a.on);
    // context-mode records an agent by its kind (claude-code, codex…): a
    // kind with two rows here (two Claude Code folders) can't be told apart;
    // one in WSL keeps its record in the distro
    const kind = (a) => a.id.split("#")[0].split("@")[0];
    const kinds = new Map();
    for (const a of rows) if (!a.wsl && !a.noCLI) kinds.set(kind(a), (kinds.get(kind(a)) || 0) + 1);
    for (const a of near) {
      const row = el("div", "row lib-row");
      const who = el("div", "who");
      who.append(el("div", "name", a.name));
      row.append(icon(a.icon), who, el("span", "grow"));
      // listed, not switched from here: in WSL, where it runs the distro's
      // own node and commands, or with no command to install it with
      if (a.wsl || a.noCLI) {
        row.append(a.wsl
          ? tag(t("Not in WSL"), "", t("{agent} in WSL {distro} runs the distro's own Node.js and commands, so magpie can't switch context-mode on there.", { agent: a.name, distro: a.wsl }))
          : tag(t("CLI not found"), "", t("context-mode is installed with {agent}'s own command line, which isn't on this computer.", { agent: a.name })));
        list.append(row);
        continue;
      }
      if (a.err) row.append(tag(t("Can't read"), "warn", a.err));
      // Pi runs it on the terminal's Node.js, whichever others are here
      else if (a.oldNode) row.append(tag(t("Node.js is too old"), "warn", t("{agent} runs context-mode on the Node.js your terminal uses, which is {version}. It needs {min} or later.", { agent: a.name, version: a.oldNode, min: cmode.nodeMin })));
      // in use: what context-mode kept out for it; on, but nothing of its
      // recorded yet (it wasn't restarted, or hasn't run a tool)
      else if (a.on && st && kinds.get(kind(a)) === 1) {
        const use = st.agents?.[kind(a)];
        row.append(use?.calls
          ? tag(t("{saved} tokens kept out", { saved: tokens(Math.round(use.saved / 4)) }), "lib-ctx-use", t("{n} of {agent}'s tool calls went through context-mode, most recently {when}", { n: use.calls.toLocaleString(intlLang()), agent: a.name, when: new Date(use.last).toLocaleString(intlLang()) }))
          : tag(t("Not used yet"), "lib-ctx-use", t("context-mode has no call of {agent}'s yet: restart it after switching it on", { agent: a.name })));
      }
      // a newer context-mode than the agent's: updated with the agent's
      // own command (ctxmode_update.go); one whose version magpie can't
      // read (ZCode's, or OpenCode's before it caches the package) always
      // offers it
      if (a.on && !a.err) {
        const busy = ctxUpdating.has(a.id);
        const behind = a.version && cmode.latest && vNewer(cmode.latest, a.version);
        if (behind && !busy) row.append(tag(t("v{v} is out", { v: cmode.latest }), "lib-new", t("context-mode {v} is the latest release; {agent} has {have}", { v: cmode.latest, agent: a.name, have: a.version })));
        if (busy || behind || !a.version) {
          const ub = button(busy ? t("Upgrading…") : t("Upgrade"), "action lib-ctx-update", () => updateCtx(a));
          ub.title = t("Update context-mode with {agent}'s own command", { agent: a.name });
          ub.disabled = busy || ctxBusy.has(a.id) || !cmode.nodeOK;
          row.append(ub);
        }
      }
      const sw = toggle(a.on, t("{agent} keeps tool output aside with context-mode", { agent: a.name }), (v) => setCtx(a, v));
      // switching on needs the Node.js context-mode runs on; off never does
      if (ctxBusy.has(a.id) || ctxUpdating.has(a.id) || a.err || (!a.on && (!cmode.nodeOK || a.oldNode))) sw.disabled = true;
      row.append(sw);
      list.append(row);
    }
    if (far.length) list.append(foldedRow(far, () => { opened.add("ctxmode"); render(); }, t("Not set up")));
    if (!rows.length) list.append(el("div", "lib-none", t("None of your agents can take context-mode from magpie: Claude Code, Codex, Gemini CLI, Qwen Code, ZCode, OpenCode, Pi or omp.")));
    body.append(list);
  }
  async function setCtx(a, on) {
    ctxBusy.add(a.id);
    render();
    // no claude command here: Claude Code is downloaded for magpie first
    if (on && a.get) status(t("Downloading Claude Code to install context-mode with… this can take a minute."), "", 600000);
    try {
      cmode = await api("library/ctxmode", { agent: a.id, on });
      status(on ? t("context-mode is on for {agent} — restart it to use it", { agent: a.name }) : t("context-mode is off for {agent} — restart it to see it", { agent: a.name }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    ctxBusy.delete(a.id);
    render();
  }
  // updateCtx updates an agent's context-mode with its own update command.
  // Codex asks to trust a plugin's hooks again once they change, and runs
  // none of them until then (context-mode's docs/install/codex.md).
  async function updateCtx(a) {
    ctxUpdating.add(a.id);
    render();
    const was = a.version;
    try {
      cmode = await api("library/ctxmode/update", { agent: a.id });
      const now = cmode.agents.find((x) => x.id === a.id)?.version;
      if (was && now && !vNewer(now, was)) status(t("{agent}'s update ran, and context-mode is still v{v}", { agent: a.name, v: now }), "warn", 10000);
      else if (a.id.split("#")[0] === "codex") status(t("context-mode is updated for {agent} — restart it, then trust its new hooks: “Trust all and continue”, or /hooks", { agent: a.name }), "ok", 12000);
      else status(t("context-mode is updated for {agent} — restart it to use it", { agent: a.name }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 10000);
    }
    ctxUpdating.delete(a.id);
    render();
  }

  // ---------- billion-context ----------

  // billion-context (its CLI bili) folds an agent's older turns into
  // summaries the model can open again, so a long session stays in the
  // window. magpie runs bili's own installer for each agent switched on and
  // its remover for one switched off, then puts back what the install
  // changed in the agent's files (bili.go).
  let bili = null;          // /api/library/bili
  const biliBusy = new Set(); // agents being switched
  let biliLoading = false, biliInstalling = false, biliInstallErr = "";
  // an install in a WSL distro under way, and why each distro's last failed
  let biliInstallingIn = "";
  const biliInstallErrIn = {};
  // billion-context.json's settings the tab changes, with magpie's models
  // to pick the summary model from (/api/library/bili/settings)
  let biliSet = null, biliSetBusy = false;
  async function loadBili() {
    if (biliLoading) return;
    biliLoading = true;
    try {
      [bili, biliSet] = await Promise.all([api("library/bili"), api("library/bili/settings").catch(() => null)]);
    } catch (e) {
      status(e.message, "err");
    }
    biliLoading = false;
    if (tab === "bili" && bili) render();
  }
  function renderBili(body) {
    body.append(intro(t("billion-context folds an agent's older turns into summaries the model can open again, so a long session stays inside its window. Switch it on for an agent and magpie runs billion-context's own installer for it.")));
    if (!bili) {
      body.append(el("div", "row skeleton"));
      loadBili();
      return;
    }
    const card = el("div", "list lib-card lib-bili");
    const ttl = el("div", "lib-cardhead");
    ttl.append(glyph(GLYPH.fold), el("b", "", "billion-context"), el("span", "grow"));
    card.append(ttl);
    if (bili.path) {
      ttl.append(el("span", "note mono", bili.version ? "v" + bili.version : tilde(bili.path)));
      // npm has a newer one: bili's own update, on a click (bili_update.go)
      if (biliUpdating || (bili.latest && bili.version && vNewer(bili.latest, bili.version))) {
        if (!biliUpdating) ttl.append(tag(t("v{v} is out", { v: bili.latest }), "lib-new"));
        const ub = button(biliUpdating ? t("Upgrading…") : t("Upgrade"), "action lib-bili-update", updateBili);
        ub.disabled = biliUpdating;
        ttl.append(ub);
      }
      card.append(biliSaved(bili.saved));
      if (biliUpdateErr && !biliUpdating) card.append(el("p", "lib-rtk-note lib-rtk-err lib-bili-update-err", t("The upgrade failed: {why}", { why: biliUpdateErr })));
      card.append(el("p", "lib-rtk-gain", t("An agent switched on here can't also run billion-context-pi or opencode-acp.")));
      if (bili.listErr) card.append(el("p", "lib-rtk-note lib-rtk-err", t("magpie couldn't read which agents have it: {why}", { why: bili.listErr })));
      // bili's own page, at the loopback origin of the bili that answered
      // (#9568): a page seen from another computer would open the
      // viewer's own loopback, so it has none
      if (bili.panelUrl && !remotePage) {
        const acts = el("div", "lib-acts");
        acts.append(button(t("Open control panel"), "action lib-bili-panel", () => browse(bili.panelUrl)));
        card.append(acts);
      }
    } else {
      card.append(el("p", "lib-rtk-gain", biliInstalling
        ? t("Installing billion-context… this can take a minute.")
        : t("billion-context isn't installed. magpie can install it for you, or get it from its site.")));
      if (bili.install) card.append(el("p", "lib-rtk-cmd", bili.install));
      if (biliInstallErr && !biliInstalling) card.append(el("p", "lib-rtk-note lib-rtk-err lib-bili-install-err", t("The install failed: {why}", { why: biliInstallErr })));
      const acts = el("div", "lib-acts");
      if (bili.install) {
        const ib = button(biliInstalling ? t("Installing…") : t("Install billion-context"), "action", installBili);
        ib.disabled = biliInstalling;
        acts.append(ib);
      }
      acts.append(button(t("Get billion-context"), bili.install ? "" : "action", () => browse(bili.url)), button(t("Check again"), "", () => { bili = null; render(); }));
      card.append(acts);
    }
    body.append(card);
    // an agent in WSL runs its distro's own billion-context (bili_wsl.go):
    // one card each
    for (const d of bili.wsl || []) body.append(biliDistroCard(d));
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Agents")), el("span", "grow"), el("span", "note", t("restart an agent after switching it")));
    body.append(rh);
    const list = el("div", "list lib-list");
    const rows = bili.agents.filter((a) => !isHidden(a));
    const [near, far] = splitChosen(rows, "bili", (a) => a.on || !!a.status);
    for (const a of near) {
      const row = el("div", "row lib-row");
      const who = el("div", "who");
      who.append(el("div", "name", a.name));
      row.append(icon(a.icon), who, el("span", "grow"));
      // an agent in WSL: its distro's billion-context, not this computer's
      const d = a.wsl ? (bili.wsl || []).find((x) => x.name === a.wsl) : null;
      const path = a.wsl ? d?.path : bili.path;
      if (a.asleep) row.append(tag(t("Not running"), "", t("WSL {distro} isn't running: magpie doesn't start it to read or change {agent}. Start the distro, then Check again.", { distro: a.wsl, agent: a.name })));
      // Hermes, dsh, Grok Build, Qoder: through this computer's bili start
      else if (a.noLane) row.append(tag(t("Not in WSL"), "", t("billion-context reaches {agent} through the bili start magpie runs on this computer, which an agent in WSL doesn't go through, so magpie can't switch it on there.", { agent: a.name })));
      else if (a.wsl && a.on && d && !d.path && !d.asleep) row.append(tag(t("billion-context missing"), "warn", t("{agent}'s plugin runs billion-context, which isn't installed in WSL {distro} any more. Install it there again, then switch this off.", { agent: a.name, distro: a.wsl })));
      // bili lists it as neither on nor off: partly there, broken
      if (a.status) row.append(tag(t("Not whole"), "warn", t("bili plugin list says: {status}. Switch it off to take out what is there.", { status: a.status })));
      const on = a.on || !!a.status;
      const sw = toggle(on, t("{agent} folds its context with billion-context", { agent: a.name }), (v) => setBili(a, v));
      if (!path || a.asleep || a.noLane || biliBusy.has(a.id) || biliInstalling || biliInstallingIn) sw.disabled = true;
      row.append(sw);
      list.append(row);
    }
    if (far.length) list.append(foldedRow(far, () => { opened.add("bili"); render(); }, t("Not set up")));
    if (!rows.length) list.append(el("div", "lib-none", t("None of your agents can use billion-context with magpie: Pi, omp, OpenCode, Claude Code, Hermes, DeepSeek Harness or Zed.")));
    body.append(list);
    if (bili.path && biliSet?.path) biliSettings(body);
  }
  // billion-context.json's settings, as billion-context reads them: the
  // ones changed often in front, its compression philosophy under
  // Advanced. A change is written into the file (keeping what else it
  // has) and the running billion-context reads it again (bili_config.go).
  function biliSettings(body) {
    const s = biliSet;
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Settings")), el("span", "grow"), pathLink(s.path));
    body.append(rh);
    const list = el("div", "list lib-list lib-bili-set");
    if (s.bad) {
      list.append(el("div", "lib-none lib-rtk-err", t("billion-context.json can't be read, so magpie leaves it alone. Fix it or take it out to change these here.")));
      body.append(list);
      return;
    }
    const row = (name, ...end) => {
      const r = el("div", "row lib-row");
      const who = el("div", "who");
      who.append(el("div", "name", name));
      r.append(who, el("span", "grow"), ...end);
      list.append(r);
      return r;
    };
    const models = biliSet.models || [];
    const target = s.targets[0] || "";
    const ours = target.startsWith("magpie/") ? target.slice(7) : "";
    const named = ours ? (models.find((m) => m.id === ours)?.name || ours) : target;
    // the file's own recipes are the picker's rows above magpie's models,
    // told apart by a value no model id starts with
    const pick = modelButton("lib-menu lib-bili-model", { value: ours || (target && "\x01" + target), models, name: named || t("Choose a model"),
      extras: [...new Set([...s.recipes, ...(target && !ours ? [target] : [])])].map((r) => ({ value: "\x01" + r, label: r, note: "billion-context.json", icon: "generic" })),
      onPick: (v) => biliChange(v[0] === "\x01" ? { target: v.slice(1), summary: true } : { model: v, summary: true }) });
    pick.disabled = biliSetBusy;
    const sum = toggle(s.summary, t("Summarize with a fast model"), (v) => biliChange({ summary: v }));
    sum.disabled = biliSetBusy || !target;
    if (!target) sum.title = t("Choose a model first");
    row(t("Summarize with a fast model"), pick, sum);
    // targets no summary can come from any more (#11221). Switching this on
    // takes them out; while it is on, Remove does
    const stale = s.staleTargets || [];
    if (stale.length) {
      const gone = el("p", "lib-rtk-note lib-bili-stale" + (s.summary ? " lib-rtk-err" : ""),
        t("These summary models can't be used any more: {models}", { models: biliNames(stale) }));
      if (s.summary && stale.length < s.targets.length) {
        const drop = button(t("Remove"), "link", () => biliChange({ summary: true }));
        drop.disabled = biliSetBusy;
        gone.append(" ", drop);
      }
      list.append(gone);
    }
    const nudge = toggle(s.nudge, t("Fold only when nudged"), (v) => biliChange({ nudge: v }));
    nudge.disabled = biliSetBusy;
    row(t("Fold only when nudged"), nudge);
    const num = el("input", "lib-bili-growth");
    num.type = "number";
    num.min = "1000";
    num.step = "1000";
    num.inputMode = "numeric";
    num.placeholder = "50000";
    num.value = s.growth ? String(s.growth) : "";
    num.disabled = biliSetBusy;
    num.setAttribute("aria-label", t("Nudge every"));
    const putGrowth = () => {
      const v = num.value.trim() === "" ? 0 : Math.round(+num.value);
      if (v !== (s.growth || 0)) biliChange({ growth: v });
    };
    num.onchange = putGrowth;
    num.onkeydown = (e) => { if (e.key === "Enter") num.blur(); };
    row(t("Nudge every"), num, el("span", "note", t("tokens")));
    body.append(list);

    // one card under Advanced, as the Settings card above: the markers'
    // row and the philosophy's, its words, note and Save inside the card
    const [more, adv] = advFold({ cls: "lib-bili-more", open: biliMoreOpen, keep: (o) => { biliMoreOpen = o; }, inner: "list lib-list" });
    // compress.visibilityMarkers: the 📦/❌ lines after a fold, which
    // some models imitate (@JamesYu32 on X)
    const mk = toggle(s.markers !== false, t("Show compression markers"), (v) => biliChange({ markers: v }));
    mk.disabled = biliSetBusy;
    const mr = el("div", "row lib-row lib-bili-marks");
    const mw = el("div", "who");
    mw.append(el("div", "name", t("Show compression markers")));
    mr.append(mw, el("span", "grow"), mk);
    const ph = el("div", "row lib-row lib-bili-phil");
    const pw = el("div", "who");
    pw.append(el("div", "name", t("Compression philosophy")));
    const ta = el("textarea", "lib-text small");
    // what's typed outlives a redraw until it is saved
    ta.value = biliPhil ?? (s.philosophy || "");
    ta.oninput = () => { biliPhil = ta.value; };
    ta.placeholder = t("billion-context's own");
    ta.setAttribute("aria-label", t("Compression philosophy"));
    ta.disabled = biliSetBusy;
    const acts = el("div", "lib-acts");
    const save = button(t("Save"), "action", () => ta.value.trim() !== (s.philosophy || "") && biliChange({ philosophy: ta.value }));
    save.disabled = biliSetBusy;
    acts.append(save);
    ph.append(pw, ta, el("p", "lib-rtk-note", t("Replaces billion-context's guidance on what a fold keeps. Setting it also tells billion-context you accept the risk of changing its prompts.")), acts);
    adv.append(mr, ph);
    body.append(more);
    autosize(ta, 72);
  }
  let biliMoreOpen = false, biliPhil = null;
  // targets as the picker names them: magpie's own by the model
  const biliNames = (targets) => targets.map((x) => {
    const id = x.replace(/^magpie\//, "");
    return (id !== x && biliSet?.models?.find((m) => m.id === id)?.name) || id;
  }).join(", ");
  async function biliChange(c) {
    biliSetBusy = true;
    render();
    try {
      biliSet = await api("library/bili/settings", c);
      if ("philosophy" in c) biliPhil = null;
      if (biliSet.droppedTargets?.length) status(t("Removed summary models that can't be used any more: {models}", { models: biliNames(biliSet.droppedTargets) }), "ok", 10000);
      else status(biliSet.reloaded
        ? t("Saved — the running billion-context uses it now")
        : biliSet.running
          ? t("Saved — billion-context didn't reload it; restart the agent to use it")
          : t("Saved — billion-context uses it when it next starts"), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    biliSetBusy = false;
    render();
  }
  // What billion-context saved, in its own count: what its running proxy
  // says at /__bili/overview (its dashboard's net savings), over every
  // session on this computer; the last answer kept when none runs now
  function biliSaved(s) {
    if (!s) return el("p", "lib-rtk-gain lib-bili-saved", t("What billion-context saves shows here once it has run for an agent."));
    const n = (v) => Number(v || 0).toLocaleString(intlLang());
    const count = (v, one, many) => v === 1 ? t(one) : t(many, { n: n(v) });
    const p = el("p", "lib-rtk-gain lib-bili-saved", s.hasFolds
      ? t("{saved} tokens saved over {folds} in {sessions}", { saved: (s.net < 0 ? "-" : "") + tokens(Math.abs(s.net)), folds: count(s.folds, "1 fold", "{n} folds"), sessions: count(s.sessions, "1 session", "{n} sessions") })
      : t("Nothing folded yet over {requests}: billion-context folds a session once it nears the model's window.", { requests: count(s.requests, "1 request", "{n} requests") }));
    if (s.hasFolds) p.append(" ", el("span", "lib-rtk-scope", t("billion-context's own count, after the rebuilds a fold causes and the summaries' cost ({gross} before them): every session it ran on this computer, from any agent.", { gross: tokens(s.gross) })));
    if (!s.live) {
      const at = new Date(s.at);
      p.append(" ", el("span", "lib-rtk-scope lib-bili-asof", t("As of {time}: billion-context isn't running now.", { time: isNaN(at) ? s.at : at.toLocaleString(intlLang(), { dateStyle: "medium", timeStyle: "short" }) })));
    }
    return p;
  }
  async function setBili(a, on) {
    biliBusy.add(a.id);
    render();
    try {
      bili = await api("library/bili", { agent: a.id, on });
      const name = (id) => bili.agents.find((x) => x.id === id)?.name || id;
      const names = bili.restart?.map(name).join(", ");
      // nothing to restart: Alma takes it while it runs
      if (!names) status(on ? t("billion-context is on for {agent}", { agent: name(a.id) }) : t("billion-context is off for {agent}", { agent: name(a.id) }), "ok", 6000);
      else status(on ? t("billion-context is on for {agent} — restart it to use it", { agent: names }) : t("billion-context is off for {agent} — restart it to see it", { agent: names }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    biliBusy.delete(a.id);
    render();
  }
  // billion-context in one WSL distro: installed there by npm, run there
  // for its agents; what it needs and doesn't have said plainly, with what
  // to do, never an install that would fail
  function biliDistroCard(d) {
    const card = el("div", "list lib-card lib-bili-wsl");
    const ttl = el("div", "lib-cardhead");
    ttl.append(el("b", "", t("billion-context in WSL {distro}", { distro: d.name })), el("span", "grow"));
    if (d.path) ttl.append(el("span", "note mono", d.version ? "v" + d.version : d.path));
    card.append(ttl);
    const acts = el("div", "lib-acts");
    const again = (cls) => button(t("Check again"), cls, () => { bili = null; render(); });
    const need = {
      node: () => t("billion-context runs on Node.js 20 or later, and WSL {distro} has no Node.js. Install it there (for example with nvm), then Check again.", { distro: d.name }),
      "node-old": () => t("billion-context runs on Node.js 20 or later, and WSL {distro} has Node.js {version}. Update it there, then Check again.", { distro: d.name, version: d.node }),
      npm: () => t("WSL {distro} has Node.js but no npm, which installs billion-context. Install npm there, then Check again.", { distro: d.name }),
    }[d.need];
    if (d.asleep) {
      card.append(el("p", "lib-rtk-gain", t("WSL {distro} isn't running: magpie doesn't start it to look for billion-context or change its agents. Start the distro, then Check again.", { distro: d.name })));
      acts.append(again("action"));
    } else if (d.unknown) {
      card.append(el("p", "lib-rtk-gain", t("magpie couldn't look for billion-context in WSL {distro}.", { distro: d.name })));
      acts.append(again("action"));
    } else if (!d.path && need) {
      card.append(el("p", "lib-rtk-note lib-rtk-err lib-bili-need", need()));
      acts.append(again("action"));
    } else if (!d.path) {
      const installing = biliInstallingIn === d.name;
      card.append(el("p", "lib-rtk-gain", installing
        ? t("Installing billion-context in WSL {distro}… this can take a minute.", { distro: d.name })
        : t("billion-context isn't installed in WSL {distro}. Agents there load its plugin in the distro, so they need it there: magpie can install it there with npm.", { distro: d.name })));
      if (d.install) card.append(el("p", "lib-rtk-cmd", d.install));
      if (biliInstallErrIn[d.name] && !installing) card.append(el("p", "lib-rtk-note lib-rtk-err lib-bili-install-err", t("The install failed: {why}", { why: biliInstallErrIn[d.name] })));
      const ib = button(installing ? t("Installing…") : t("Install billion-context in WSL {distro}", { distro: d.name }), "action", () => installBiliIn(d.name));
      ib.disabled = !!biliInstallingIn || biliInstalling;
      acts.append(ib, again(""));
    } else if (d.listErr) {
      card.append(el("p", "lib-rtk-note lib-rtk-err", t("magpie couldn't read which agents have it: {why}", { why: d.listErr })));
    } else {
      card.append(el("p", "lib-rtk-gain", t("Agents in WSL {distro} use its own billion-context, at {path}.", { distro: d.name, path: d.path })));
    }
    if (acts.childNodes.length) card.append(acts);
    return card;
  }
  async function installBiliIn(distro) {
    biliInstallingIn = distro;
    delete biliInstallErrIn[distro];
    render();
    try {
      bili = await api("library/bili/install", { distro });
      status(t("billion-context is installed in WSL {distro} — switch it on for its agents below", { distro }), "ok", 6000);
    } catch (e) {
      biliInstallErrIn[distro] = e.message;
      status(e.message, "err", 10000);
    }
    biliInstallingIn = "";
    render();
  }
  async function installBili() {
    biliInstalling = true;
    biliInstallErr = "";
    render();
    try {
      bili = await api("library/bili/install", {});
      status(t("billion-context is installed — switch it on for your agents below"), "ok", 6000);
    } catch (e) {
      biliInstallErr = e.message;
      status(e.message, "err", 10000);
    }
    biliInstalling = false;
    render();
  }

  let biliUpdating = false;
  let biliUpdateErr = ""; // why the last update failed, shown on the card
  async function updateBili() {
    biliUpdating = true;
    biliUpdateErr = "";
    render();
    try {
      bili = await api("library/bili/update", {});
      status(t("{name} is at {tag} now", { name: "billion-context", tag: "v" + bili.version }), "ok", 6000);
    } catch (e) {
      biliUpdateErr = e.message;
      status(e.message, "err", 10000);
    }
    biliUpdating = false;
    render();
  }

  // ---------- omp plugins ----------

  // Each omp here (the default one and each profile) with the plugins it
  // loads (library/ompplugins.go): switched on or off as `omp plugin
  // enable|disable` does it, installed and uninstalled by omp's own
  // command. KwenSiu on X.
  const hasOmp = () => !!lib && !gatewayPage() && lib.agents.some((a) => /^omp(#|$)/.test(a.id) && !a.gone && !a.unseen && !isHidden(a));
  let ompView = null;        // /api/library/omp
  const ompBusy = new Set(); // "<omp> <plugin>" being switched or removed, "<omp>" installing
  let ompLoading = false;
  let ompSource = "";        // what the install field holds across a render
  async function loadOmp() {
    if (ompLoading) return;
    ompLoading = true;
    try {
      ompView = await api("library/omp");
    } catch (e) {
      status(e.message, "err");
    }
    ompLoading = false;
    if (tab === "omp" && ompView) render();
  }
  const ompLive = () => (ompView?.omps || []).filter((p) => !p.err && p.cli && !isHidden({ id: p.id }));
  function renderOmp(body) {
    body.append(intro(t("The plugins each omp loads. omp picks up a change when it next starts.")));
    if (!ompView) {
      body.append(el("div", "row skeleton"));
      loadOmp();
      return;
    }
    for (const p of (ompView.omps || []).filter((p) => !isHidden({ id: p.id }))) {
      const rh = el("div", "row-head lib-omp-head");
      rh.dataset.omp = p.id;
      rh.append(el("span", "label", p.name), el("span", "grow"));
      if (p.dir) rh.append(pathLink(p.dir));
      body.append(rh);
      const list = el("div", "list lib-list lib-omp");
      list.dataset.omp = p.id;
      if (p.err) {
        list.append(el("div", "lib-none lib-omp-err", t("magpie couldn't read {file}, so it lists nothing and changes nothing there: {why}", { file: tilde(p.dir), why: p.err })));
      } else {
        for (const x of p.plugins || []) list.append(ompRow(p, x));
        if (!(p.plugins || []).length) list.append(el("div", "lib-none", t("No plugins yet.")));
      }
      body.append(list);
    }
    if (ompLive().length) body.append(ompInstall());
  }
  function ompRow(p, x) {
    const key = p.id + " " + x.id;
    const row = el("div", "row lib-row lib-omp-row");
    row.dataset.id = x.id;
    const who = el("div", "who");
    const n = el("div", "name mono", x.id);
    if (x.version) n.append(tag("v" + x.version));
    if (x.marketplace) n.append(tag(t("Marketplace")));
    if (x.linked) n.append(tag(t("Linked")));
    who.append(n);
    if (x.about) who.append(el("div", "sub", x.about));
    row.append(who);
    const sw = toggle(x.on, t("{agent} loads {name}", { agent: p.name, name: x.id }), (v) => setOmp(p, x, v));
    sw.disabled = ompBusy.has(key);
    row.append(sw);
    if (p.cli) {
      const rm = button("", "lib-icon danger lib-rm lib-omp-rm", () => confirmRemoveOmp(p, x));
      rm.append(svg(GLYPH.trash, 13, 1.4));
      rm.title = t("Remove");
      rm.disabled = ompBusy.has(key);
      row.append(rm);
    }
    return row;
  }
  async function setOmp(p, x, on) {
    const key = p.id + " " + x.id;
    ompBusy.add(key);
    render();
    try {
      ompView = await api("library/omp", { omp: p.id, id: x.id, on });
      status(on ? t("{name} is on for {agent}: omp loads it when it next starts", { name: x.id, agent: p.name }) : t("{name} is off for {agent}: omp drops it when it next starts", { name: x.id, agent: p.name }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    ompBusy.delete(key);
    render();
  }
  // one field: an npm package, a git URL or name@marketplace, installed
  // by `omp plugin install`, into the omp picked when there are several
  function ompInstall() {
    const find = el("div", "mk-find lib-omp-add");
    const inp = el("input");
    inp.dataset.lib = "omp-install";
    inp.placeholder = t("Install a plugin: npm, git or name@marketplace");
    inp.spellcheck = false;
    inp.autocomplete = "off";
    inp.value = ompSource;
    const live = ompLive();
    inp.disabled = live.some((p) => ompBusy.has(p.id));
    inp.oninput = () => { ompSource = inp.value; };
    inp.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key !== "Enter" || !inp.value.trim()) return;
      e.preventDefault();
      const source = inp.value.trim();
      if (live.length === 1) return installOmp(live[0], source);
      openProtoMenu(find, live.map((p) => ({ v: p.id, name: p.name, literalName: true, note: "" })), "", (id) => installOmp(live.find((p) => p.id === id), source), "Install into", "", "right");
    };
    find.append(glyph(GLYPH.down, "lib-mini"), inp);
    return find;
  }
  async function installOmp(p, source) {
    if (!p) return;
    ompBusy.add(p.id);
    render();
    status(t("Installing {name} into {agent}…", { name: source, agent: p.name }), "", 300000);
    try {
      ompView = await api("library/omp/install", { omp: p.id, source });
      ompSource = "";
      status(t("{name} is installed in {agent}: omp loads it when it next starts", { name: source, agent: p.name }), "ok", 8000);
    } catch (e) {
      status(e.message, "err", 10000);
    }
    ompBusy.delete(p.id);
    if (tab === "omp") render();
  }
  function confirmRemoveOmp(p, x) {
    const ed = el("div", "editor lib-editor lib-rmone");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name} from {agent}?", { name: x.id, agent: p.name })));
    ed.append(head);
    ed.append(el("p", "lib-confirm", t("omp plugin uninstall takes it out of {agent}'s plugins.", { agent: p.name })));
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => {
      go.disabled = true;
      const key = p.id + " " + x.id;
      ompBusy.add(key);
      try {
        ompView = await api("library/omp/remove", { omp: p.id, id: x.id });
        status(t("{name} removed from {agent}", { name: x.id, agent: p.name }), "ok", 6000);
        closeLibModal(true);
      } catch (e) {
        status(e.message, "err", 10000);
        go.disabled = false;
      }
      ompBusy.delete(key);
      if (tab === "omp") render();
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // ---------- Pi extensions ----------

  // Each Pi here (this computer's, and each WSL distro's) with the
  // extensions and packages it loads (piext.go). One is switched off or on
  // in its settings.json the way `pi config` does it, and copied to
  // another Pi: a package as its entry in that Pi's settings.json, which
  // Pi installs itself when it starts; an extension as its file or folder.
  // leokon3 on Discord: moving an extension from the WSL Pi to Windows'.
  const hasPi = () => !!lib && !gatewayPage() && lib.agents.some((a) => a.id.split("@")[0] === "pi" && !a.gone && !a.unseen && !isHidden(a));
  let piView = null;       // /api/library/pi
  const piBusy = new Set(); // "<pi> <ext or package>" being switched or copied
  let piLoading = false;
  async function loadPi() {
    if (piLoading) return;
    piLoading = true;
    try {
      piView = await api("library/pi");
    } catch (e) {
      status(e.message, "err");
    }
    piLoading = false;
    if (tab === "pi" && piView) render();
  }
  // What plugins Codex and packages Pi installed themselves declare (#7244,
  // jinpwng): listed once beside the library's own, with where each came
  // from. Read only: the agent loads them, magpie copies, links and
  // registers nothing, and whether a session loads one isn't known from
  // its files. Asked for when a tab that lists them is drawn, not part of
  // /api/library, which is polled.
  // Claude Code's own plugins too (#7266): their subagents on Subagents,
  // and their parts beside a project's whole-plugin choice on Plugins
  const NATIVE_TABS = ["skills", "mcp", "hooks", "subagents", "plugins"];
  let nativeView = null;   // /api/library/native
  let nativeLoading = false;
  async function loadNative() {
    if (nativeLoading) return;
    nativeLoading = true;
    try {
      // a reply that is not a list (an older magpie, a stand-in) lists
      // nothing; iterating it threw and left the whole tab undrawn
      const r = await api("library/native");
      nativeView = Array.isArray(r) ? r : [];
    } catch {
      // a list that can't be read is not drawn, never a wrong one
    }
    nativeLoading = false;
    if (nativeView && NATIVE_TABS.includes(tab)) render();
  }
  // a Claude Code plugin's parts, from any of its installed records, in
  // the words a library plugin's are said in
  function claudeNativeParts(id) {
    if (!nativeView) { if (!nativeLoading) loadNative(); return ""; }
    const p = nativeView.find((x) => x.agent === "claude" && x.name === id);
    if (!p) return "";
    const of = (kind) => (p.parts || []).filter((x) => x.kind === kind).map((x) => x.name);
    return pluginParts({ skills: of("skill"), mcp: of("mcp"), hooks: of("hook"), subagents: of("subagent") });
  }
  // a plugin or package's name in a row's origin shows only what it
  // declares, under the same bar as an imported plugin's "In" tag (#7280)
  // with Show all; per tab, in memory only, cleared once it lists none
  const nativeOnly = {};
  const nativeKey = (p) => p.agent + " " + p.name;
  // what the check found in one, in its own sheet: magpie doesn't take
  // out what an agent installed, so it only says where
  function openNativeCheck(key, name) {
    const dirs = [...new Set((nativeView || []).filter((p) => nativeKey(p) === key).map((p) => p.dir).filter(Boolean))];
    openFoundCheck(name, [{ key, path: dirs[0] }], "foundPlugins");
  }
  function nativeSection(kind) {
    if (agentless()) return [];
    if (!nativeView) { if (!nativeLoading) loadNative(); return []; }
    const shown = (p) => (p.parts || []).some((x) => x.kind === kind) && !isHidden({ id: p.agent });
    if (nativeOnly[kind] && !nativeView.some((p) => nativeKey(p) === nativeOnly[kind] && shown(p))) delete nativeOnly[kind];
    const only = nativeOnly[kind];
    const rows = [];
    // a plugin's tag is on its first row, beside its name and not a
    // part's: once, however many parts it has here
    const firsts = [];
    for (const p of nativeView) {
      if (only && nativeKey(p) !== only) continue;
      for (const x of p.parts || []) {
        if (x.kind !== kind || isHidden({ id: p.agent })) continue;
        const row = el("div", "row lib-row lib-native");
        row.dataset.native = p.agent + " " + p.name + " " + x.name;
        const who = el("div", "who");
        who.append(el("div", "name mono", x.name));
        if (x.detail) who.append(el("div", kind === "hook" ? "sub mono" : "sub", x.detail));
        const origin = el("div", "lib-src");
        const pick = el("button", "lib-srcpick", p.name + (p.version ? " " + p.version : ""));
        pick.dataset.native = nativeKey(p);
        pick.title = t("Show only what {plugin} brings", { plugin: p.name });
        pick.onclick = (e) => { e.stopPropagation(); nativeOnly[kind] = nativeKey(p); render(); };
        const bits = el("span", "lib-srcbits");
        bits.append(p.agentName + " · ", pick, " · " + (p.scope === "project" ? t("project scope") : t("user scope")));
        origin.append(bits);
        if (p.project) origin.append(pathLink(p.project));
        origin.title = p.source || "";
        const key = nativeKey(p), first = !firsts.includes(key);
        firsts.push(first ? key : "");
        if (first) withCheck((c) => c.foundPlugins.rowTag(key, nativeView, origin, () => openNativeCheck(key, p.name)));
        who.append(origin);
        row.append(glyph(GLYPH[{ mcp: "web", hook: "cmd", subagent: "subagent" }[kind] || "skill"]), who);
        if (p.enabled === false) row.append(tag(t("Off in {agent}", { agent: p.agentName }), "warn", t("{agent}'s own settings turn this plugin off", { agent: p.agentName })));
        // a project's .codex/config.toml turning it on or off (#7244),
        // which Codex applies once the project is trusted; loading stays
        // unknown
        for (const pr of p.inProjects || []) {
          const project = pr.dir.split(/[\\/]/).filter(Boolean).pop() || pr.dir;
          const on = pr.effective === true;
          const why = pr.trusted ? t("Set in {project}'s .codex/config.toml. Whether a session loaded it is unknown.", { project })
            : pr.set ? t("{project}'s .codex/config.toml turns it on, used once Codex trusts the project.", { project })
            : t("{project}'s .codex/config.toml turns it off, used once Codex trusts the project.", { project });
          const x = tag(on ? t("On in {project}", { project }) : t("Off in {project}", { project }), on ? "" : "warn", why);
          x.classList.add("lib-nativeproj");
          x.dataset.project = pr.dir;
          row.append(x);
        }
        if (kind === "mcp") row.append(nativeServerMore(p, x));
        rows.push(row);
      }
    }
    if (!rows.length) return [];
    const box = el("section", "lib-nativebox");
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Installed in the agents themselves")), el("span", "grow"));
    box.append(rh, intro(t("Listed as the agents' plugins and packages declare them. The agent loads them: magpie changes nothing, and a session shows what is loaded.")));
    if (only) {
      const bar = el("div", "row-head lib-bundleonly lib-nativeonly");
      bar.append(el("span", "label", t("Only what {plugin} brings", { plugin: only.slice(only.indexOf(" ") + 1) })), el("span", "grow"),
        button(t("Show all"), "lib-bundleall", () => { delete nativeOnly[kind]; render(); }));
      box.append(bar);
    }
    const scanHint = el("div", "lib-scanlisthint-wrap");
    scanHint.hidden = true;
    box.append(scanHint);
    withCheck((c) => c.foundPlugins.listHint(nativeView, scanHint, firsts));
    // folded like a long "In your agents" list; one plugin's own, picked
    // from a row, is shown whole
    box.append(foldedFound("native-" + kind, rows, !!only, firsts, "foundPlugins", nativeView));
    return [box];
  }

  // the row's menu of a server an agent's plugin declares: a copy in the
  // library, to give to other agents (0xRichardH on X), or why it works
  // only inside its agent (library.NoCopyWhy)
  const NO_COPY = {
    app: (a) => t("It works only inside {agent}'s app: the app starts it with a connection of its own.", { agent: a }),
    agent: (a) => t("It reads values {agent} fills in when it starts it.", { agent: a }),
    entry: () => t("Its entry isn't one the library can hold."),
  };
  function nativeServerMore(p, x) {
    const b = button("", "lib-icon lib-nativemore", (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeAgentMenu();
      const taken = !x.noCopy && (lib.servers || []).some((s) => s.name === x.name);
      const why = x.noCopy ? (NO_COPY[x.noCopy] || NO_COPY.entry)(p.agentName) : taken ? t("The library has a server called {name}", { name: x.name }) : "";
      openRowMenu(b, [{ name: t("Copy to the library"), literal: true, icon: GLYPH.doc, off: !!why, why,
        run: () => change("servers/copy-native", { agent: p.agent, dir: p.dir, name: x.name }, t("{name} is in the library now", { name: x.name })) }]);
    });
    b.append(svg(DOTS, 14, 2));
    b.title = t("More");
    b.setAttribute("aria-label", t("More"));
    b.setAttribute("aria-haspopup", "menu");
    return b;
  }

  function renderPi(body) {
    body.append(intro(t("The extensions and packages each Pi loads. Switch one off, or copy it to another Pi: a package is added to that Pi's settings, and Pi installs it when it next starts.")));
    if (!piView) {
      body.append(el("div", "row skeleton"));
      loadPi();
      return;
    }
    const pis = (piView.pis || []).filter((p) => !isHidden({ id: p.id }));
    const live = pis.filter((p) => !p.asleep && !p.err);
    // the plugin check's reminder, once, when a package has its tag
    // (gandli on X)
    const scans = pis.flatMap((p) => (p.packages || []).map((k) => k.scan).filter(Boolean));
    if (scans.length) {
      const scanHint = el("div", "lib-scanpickhint-wrap");
      scanHint.hidden = true;
      body.append(scanHint);
      withCheck((c) => c.pickHint(scanHint, scans));
    }
    for (const p of pis) {
      const rh = el("div", "row-head lib-pi-head");
      rh.dataset.pi = p.id;
      rh.append(el("span", "label", p.name), el("span", "grow"));
      if (p.dir && !p.asleep) rh.append(pathLink(p.dir));
      body.append(rh);
      const list = el("div", "list lib-list lib-pi");
      list.dataset.pi = p.id;
      const others = live.filter((x) => x.id !== p.id);
      if (p.asleep) {
        list.append(el("div", "lib-none", t("WSL {distro} isn't running: magpie doesn't start it to read or change {agent}. Start the distro, then Check again.", { distro: p.wsl, agent: p.name })));
      } else if (p.err) {
        list.append(el("div", "lib-none lib-pi-err", t("magpie couldn't read {file}, so it lists nothing and changes nothing there: {why}", { file: "settings.json", why: p.err })));
      } else {
        for (const x of p.extensions || []) list.append(piRow(p, others, { ext: x.id }, x.name, tilde(x.path), x.on, null));
        for (const k of p.packages || []) {
          const tags = [tag(k.kind)];
          if (!k.installed) tags.push(tag(t("Not installed"), "", t("Pi installs it when it next starts")));
          else if (k.version) tags.push(tag("v" + k.version));
          const row = piRow(p, others, { pkg: k.source }, k.name, k.source, k.on, tags, k.filtered, () => confirmRemovePi(p, k));
          list.append(row);
          if (k.scan) withCheck((c) => c.pickTag(k.scan, row.querySelector(".name"), row));
        }
        if (!(p.extensions || []).length && !(p.packages || []).length) list.append(el("div", "lib-none", t("No extensions or packages yet.")));
      }
      body.append(list);
    }
    if (live.length) body.append(discover("pi"));
  }
  function piRow(p, others, what, name, sub, on, tags, filtered, remove) {
    const key = p.id + " " + (what.ext || what.pkg);
    const row = el("div", "row lib-row lib-pi-row");
    row.dataset.id = what.ext || what.pkg;
    const who = el("div", "who");
    const n = el("div", "name mono", name);
    for (const g of tags || []) n.append(g);
    who.append(n, el("div", "sub mono", sub));
    row.append(who);
    if (others.length) {
      const b = button(t("Copy to…"), "lib-pi-copy", () => {
        openProtoMenu(b, others.map((x) => ({ v: x.id, name: x.name, literalName: true, note: "" })), "", (to) => copyPi(p, others.find((x) => x.id === to), what, name), "Copy to another Pi", "", "right");
      });
      b.disabled = piBusy.has(key);
      row.append(b);
    }
    const sw = toggle(on, t("{agent} loads {name}", { agent: p.name, name }), (v) => setPi(p, what, name, v));
    if (filtered) sw.title = t("This entry loads only some of the package; change it with pi config");
    sw.disabled = !!filtered || piBusy.has(key);
    row.append(sw);
    if (remove) {
      const rm = button("", "lib-icon danger lib-rm lib-pi-rm", remove);
      rm.append(svg(GLYPH.trash, 13, 1.4));
      rm.title = t("Remove");
      rm.disabled = piBusy.has(key);
      row.append(rm);
    }
    return row;
  }
  async function setPi(p, what, name, on) {
    const key = p.id + " " + (what.ext || what.pkg);
    piBusy.add(key);
    render();
    try {
      piView = await api("library/pi", { pi: p.id, ...what, on });
      status(on ? t("{name} is on for {agent}: Pi loads it when it next starts, or at /reload", { name, agent: p.name }) : t("{name} is off for {agent}: Pi drops it when it next starts, or at /reload", { name, agent: p.name }), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    piBusy.delete(key);
    render();
  }
  async function copyPi(p, to, what, name) {
    if (!to) return;
    const key = p.id + " " + (what.ext || what.pkg);
    piBusy.add(key);
    render();
    try {
      const v = await api("library/pi/copy", { from: p.id, to: to.id, ...what });
      piView = v;
      status(what.pkg
        ? t("{name} is in {agent}'s packages now: Pi installs it when it next starts", { name, agent: to.name })
        : v.install
          ? t("{name} is copied to {agent}. It needs its packages: run npm install in {dir} there", { name, agent: to.name, dir: v.install })
          : t("{name} is copied to {agent}: Pi loads it when it next starts, or at /reload", { name, agent: to.name }), "ok", v.install ? 12000 : 6000);
    } catch (e) {
      status(e.message, "err", 8000);
    }
    piBusy.delete(key);
    render();
  }

  // what rtk saved day by day (week by week past 92 days), over the last
  // 30 or 90 days or since it first ran: each bar the commands' whole
  // output, the part RTK kept from the model on top of what still went.
  // context-mode's card draws its calls the same way (savedChart).
  let rtkRange = 0; // days; 0 all
  try { rtkRange = +(localStorage.getItem("magpie.rtkRange") ?? 0) || 0; } catch {}
  let ctxRange = 0;
  try { ctxRange = +(localStorage.getItem("magpie.ctxRange") ?? 0) || 0; } catch {}
  const isoDay = (d) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  const dayOf = (s) => { const [y, m, d] = s.split("-").map(Number); return new Date(y, m - 1, d); };
  function rtkChart(days) {
    return savedChart(days, {
      cls: "lib-rtk-chart", range: rtkRange,
      pick: (r) => { rtkRange = r; try { localStorage.setItem("magpie.rtkRange", String(r)); } catch {} },
      redraw: rtkChart,
      tip: (a) => t("{when} · {saved} tokens saved over {n} commands — {pct}%", a),
      sum: (a) => t("{saved} tokens saved over {n} commands — {pct}%", a),
      none: () => t("Nothing run through RTK in this time"),
    });
  }
  // context-mode's days (bytes, as it records them) in tokens, as its own
  // ctx_stats says them: bytes / 4
  function ctxChart(days) {
    return savedChart(days.map((d) => ({ date: d.date, commands: d.calls, input: Math.round(d.produced / 4), saved: Math.round(d.saved / 4) })), {
      cls: "lib-rtk-chart lib-ctx-chart", range: ctxRange,
      pick: (r) => { ctxRange = r; try { localStorage.setItem("magpie.ctxRange", String(r)); } catch {} },
      redraw: () => ctxChart(days),
      tip: (a) => t("{when} · {saved} tokens kept out over {n} calls — {pct}%", a),
      sum: (a) => t("{saved} tokens kept out over {n} calls — {pct}%", a),
      none: () => t("Nothing ran through context-mode in this time"),
    });
  }
  function savedChart(days, o) {
    const chart = el("div", "chart " + o.cls);
    const today = new Date(); today.setHours(0, 0, 0, 0);
    let first = dayOf(days[0].date);
    if (o.range) { first = new Date(today); first.setDate(first.getDate() - o.range + 1); }
    if (first > today) first = new Date(today);
    const n = Math.round((today - first) / 864e5) + 1;
    const step = n > 92 ? 7 : 1;
    const buckets = [], at = new Map();
    for (let d = new Date(first); d <= today; d.setDate(d.getDate() + step)) {
      const b = { day: new Date(d), commands: 0, input: 0, saved: 0 };
      for (let i = 0; i < step; i++) { const x = new Date(d); x.setDate(x.getDate() + i); at.set(isoDay(x), b); }
      buckets.push(b);
    }
    const sum = { commands: 0, input: 0, saved: 0 };
    for (const r of days) {
      const b = at.get(r.date);
      if (!b) continue;
      b.commands += r.commands; b.input += r.input; b.saved += r.saved;
      sum.commands += r.commands; sum.input += r.input; sum.saved += r.saved;
    }
    const peak = Math.max(1, ...buckets.map((b) => b.input));
    const head = el("div", "sess-chart-head");
    const seg = segs([[30, t("30 days")], [90, t("90 days")], [0, t("All")]], o.range, (r) => {
      o.pick(r);
      chart.replaceWith(o.redraw(days));
    });
    // the bars' scale, the busiest day (week) in the range, said as that:
    // a bare number there read as RTK's total, one that stopped growing
    // once no day passed the old busiest (jasonchia58 on X); the Usage page's is #6517
    head.append(el("span", "label", t(step === 7 ? "Saved by week" : "Saved by day")), seg, el("span", "grow"));
    if (sum.input) head.append(el("span", "peak", t(step === 7 ? "peak week {n}" : "peak day {n}", { n: tokens(peak) })));
    const bars = el("div", "bars"), labels = el("div", "labels");
    const k = buckets.length;
    const every = k <= 8 ? 1 : k <= 31 ? Math.ceil(k / 6) : Math.ceil(k / 5);
    const short = (d) => `${d.getMonth() + 1}/${d.getDate()}`;
    buckets.forEach((b, i) => {
      const bar = el("div", "bar");
      const saved = el("i", "out"), kept = el("i", "in");
      saved.style.height = (100 * b.saved / peak).toFixed(1) + "%";
      kept.style.height = (100 * Math.max(0, b.input - b.saved) / peak).toFixed(1) + "%";
      bar.append(saved, kept);
      const when = step === 7 ? t("week of {label}", { label: short(b.day) }) : short(b.day);
      bar.title = b.commands
        ? o.tip({ when, saved: tokens(b.saved), n: b.commands.toLocaleString(intlLang()), pct: b.input ? Math.round(100 * b.saved / b.input) : 0 })
        : t("{when} · nothing", { when });
      bars.append(bar);
      const end = i === k - 1 && (k - 1) % every >= every / 2;
      labels.append(el("span", "", i % every === 0 || end ? short(b.day) : ""));
    });
    const foot = el("div", "lib-rtk-foot");
    const key = (cls, text) => { const x = el("span", "lib-rtk-key"); x.append(el("i", cls), el("span", "", text)); return x; };
    foot.append(key("out", t("saved")), key("in", t("still sent")), el("span", "grow"),
      el("span", "", sum.commands
        ? o.sum({ saved: tokens(sum.saved), n: sum.commands.toLocaleString(intlLang()), pct: sum.input ? Math.round(100 * sum.saved / sum.input) : 0 })
        : o.none()));
    chart.append(head, bars, labels, foot);
    return chart;
  }
  // vNewer: version a is after b
  function vNewer(a, b) {
    const x = a.split(/[.-]/).map((n) => parseInt(n, 10) || 0), y = b.split(/[.-]/).map((n) => parseInt(n, 10) || 0);
    for (let i = 0; i < 3; i++) if ((x[i] || 0) !== (y[i] || 0)) return (x[i] || 0) > (y[i] || 0);
    return false;
  }
  let rtkUpgrading = false;
  let rtkUpgradeErr = ""; // why the last upgrade failed, shown on the card
  async function upgradeRTK() {
    rtkUpgrading = true;
    rtkUpgradeErr = "";
    render();
    let failed = false;
    try {
      rtk = await api("library/rtk/upgrade", {});
      if (rtk.note) status(rtk.note, "", 10000);
      else status(t("RTK is now {v}", { v: rtk.version }), "ok", 6000);
    } catch (e) {
      failed = true;
      rtkUpgradeErr = e.message;
      status(t("RTK's upgrade failed — the RTK card says why"), "err", 10000);
    }
    rtkUpgrading = false;
    render();
    // the version it left, whatever the installer said
    if (failed) loadRTK();
  }
  let rtkPathing = false;
  async function pathRTK() {
    rtkPathing = true;
    render();
    try {
      rtk = await api("library/rtk/path", {});
      status(rtk.restart?.length ? t("RTK is on your PATH — restart your agents, and the terminals they run in, to use it") : t("RTK is on your PATH"), "ok", 6000);
    } catch (e) {
      status(e.message, "err", 10000);
    }
    rtkPathing = false;
    render();
  }
  // RTK in a WSL distro: its agents' hooks run there, so they run its own
  // rtk, installed by RTK's own Linux script run in the distro. A distro
  // that isn't running is never started for it.
  let rtkInstallingIn = "";
  const rtkInstallErrIn = {};
  function rtkDistroCard(d) {
    const card = el("div", "list lib-card lib-rtk-wsl");
    const ttl = el("div", "lib-cardhead");
    ttl.append(el("b", "", t("RTK in WSL {distro}", { distro: d.name })), el("span", "grow"));
    if (d.path) ttl.append(el("span", "note mono", d.version ? "v" + d.version : d.path));
    card.append(ttl);
    const acts = el("div", "lib-acts");
    const again = (cls) => button(t("Check again"), cls, () => { rtk = null; render(); });
    if (d.asleep) {
      card.append(el("p", "lib-rtk-gain", t("WSL {distro} isn't running: magpie doesn't start it to look for RTK or change its agents. Start the distro, then Check again.", { distro: d.name })));
      acts.append(again("action"));
    } else if (!d.path) {
      const installing = rtkInstallingIn === d.name;
      card.append(el("p", "lib-rtk-gain", installing
        ? t("Installing RTK in WSL {distro}… this can take a minute.", { distro: d.name })
        : d.install
          ? t("RTK isn't installed in WSL {distro}. Agents there run their hooks in the distro, so they need RTK there: magpie can run RTK's own installer in it.", { distro: d.name })
          : t("magpie couldn't look for RTK in WSL {distro}.", { distro: d.name })));
      if (d.install) card.append(el("p", "lib-rtk-cmd", d.install));
      if (rtkInstallErrIn[d.name] && !installing) card.append(el("p", "lib-rtk-note lib-rtk-err lib-rtk-install-err", t("The install failed: {why}", { why: rtkInstallErrIn[d.name] })));
      if (d.install) {
        const ib = button(installing ? t("Installing…") : t("Install RTK in WSL {distro}", { distro: d.name }), "action", () => installRTKIn(d.name));
        ib.disabled = !!rtkInstallingIn || rtkInstalling;
        acts.append(ib);
      }
      acts.append(again(d.install ? "" : "action"));
    } else if (d.offPath) {
      const dir = d.path.replace(/\/[^/]*$/, "");
      card.append(el("p", "lib-rtk-note lib-rtk-offpath", t("RTK is in {dir} in WSL {distro}, which isn't on its shells' PATH. Agents there run rtk by name, so they can't find it. Add {dir} to PATH in your shell profile there, then Check again.", { dir, distro: d.name })));
      acts.append(again("action"));
    } else {
      card.append(el("p", "lib-rtk-gain", t("Agents in WSL {distro} run its own RTK, at {path}. What it saves there is in its own count (rtk gain in the distro), not the one above.", { distro: d.name, path: d.path })));
    }
    if (acts.childNodes.length) card.append(acts);
    return card;
  }
  async function installRTKIn(distro) {
    rtkInstallingIn = distro;
    delete rtkInstallErrIn[distro];
    render();
    try {
      rtk = await api("library/rtk/install", { distro });
      status(t("RTK is installed in WSL {distro} — switch it on for its agents below", { distro }), "ok", 6000);
    } catch (e) {
      rtkInstallErrIn[distro] = e.message;
      status(e.message, "err", 10000);
    }
    rtkInstallingIn = "";
    render();
  }
  let rtkInstalling = false, rtkInstallErr = "";
  async function installRTK() {
    rtkInstalling = true;
    rtkInstallErr = "";
    render();
    try {
      rtk = await api("library/rtk/install", {});
      status(t("RTK is installed — switch it on for your agents below"), "ok", 6000);
    } catch (e) {
      rtkInstallErr = e.message;
      status(e.message, "err", 10000);
    }
    rtkInstalling = false;
    render();
  }
  function tokens(n) {
    if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
    if (n >= 1e3) return (n / 1e3).toFixed(1) + "k";
    return String(n);
  }

  // ---------- instructions ----------

  // Measured at height auto, the textarea is short for a moment. What holds
  // it is held at its height meanwhile, so the page never is: a page gone
  // short has its view's scroll clamped by the browser, which no height put
  // back undoes, and an input method's every keystroke is an input (#2636:
  // the page jumped while a word was composed).
  function autosize(ta, min) {
    const fit = () => {
      const box = ta.parentElement, was = box?.style.minHeight;
      if (box) box.style.minHeight = box.offsetHeight + "px";
      ta.style.height = "auto";
      ta.style.height = Math.max(min, ta.scrollHeight + 2) + "px";
      if (box) box.style.minHeight = was;
    };
    ta.addEventListener("input", fit);
    // fitted once it's on the page, before it's painted, so what's under it
    // doesn't move a frame later
    fits.push(fit);
    requestAnimationFrame(fit); // and one drawn outside render()
  }

  function iv() { return lib.instructions; }
  // the agents switched on to read the shared instructions, as chips take them
  const readers = () => lib.instructions.agents.filter((a) => a.on && !a.unseen).map((a) => ({ id: a.agent, name: a.name, icon: a.icon, asleep: a.asleep, elsewhere: a.elsewhere }));
  const setOf = (id) => lib.instructions.sets.find((x) => x.id === id);
  const setName = (x) => x.name || t("Default");
  // setGives is whether the set on is read by the agent: one for every
  // agent, or given to it (library.InstrSet.gives)
  const setGives = (x, agent) => x.agents?.includes(agent) || !x.picked && !x.agents?.length;
  // the agents switched on that read a set on, all of them for one that is
  // for every agent
  const setReaders = (x) => readers().map((a) => a.id).filter((id) => setGives(x, id));
  function unsavedTexts() {
    const out = {};
    for (const [id, v] of Object.entries(texts)) if (setOf(id) && v !== setOf(id).text) out[id] = v;
    return out;
  }
  function unsavedSubs() {
    const out = {};
    for (const [id, m] of Object.entries(subDrafts)) {
      const x = setOf(id);
      for (const [n, v] of Object.entries(m)) {
        const sub = x?.subs?.find((s) => s.name === n);
        if (sub && v !== sub.text) (out[id] ||= {})[n] = v;
      }
    }
    return out;
  }
  const setUnsaved = (x) => (texts[x.id] ?? x.text) !== x.text || !!unsavedSubs()[x.id];
  // what a change of the sub-rules takes with it: every text not saved, so
  // a link a move rewrites is the one typed
  function withDrafts(c) {
    const tx = unsavedTexts(), st = unsavedSubs();
    if (Object.keys(tx).length) c.texts = tx;
    if (Object.keys(st).length) c.subTexts = st;
    return c;
  }
  function dropDrafts() {
    for (const k of Object.keys(texts)) delete texts[k];
    for (const k of Object.keys(subDrafts)) delete subDrafts[k];
    for (const k of Object.keys(previews)) delete previews[k];
  }
  function unsavedProjects() {
    return Object.entries(projTexts).filter(([dir, v]) => { const p = lib.projects.find((x) => x.dir === dir); return p && v !== (p.instr || ""); });
  }
  function dirty() {
    if (Object.keys(unsavedTexts()).length || Object.keys(unsavedSubs()).length || unsavedProjects().length) return true;
    return Object.entries(extras).some(([id, v]) => v !== (lib.instructions.agents.find((a) => a.agent === id)?.extra || ""));
  }

  async function saveInstructions() {
    const c = withDrafts({});
    const ex = {};
    for (const [id, v] of Object.entries(extras)) if (v !== (lib.instructions.agents.find((a) => a.agent === id)?.extra || "")) ex[id] = v;
    if (Object.keys(ex).length) c.extra = ex;
    const projs = unsavedProjects();
    if (!Object.keys(c).length && !projs.length) return;
    if (Object.keys(c).length && await change("instructions/save", c)) {
      dropDrafts();
      for (const k of Object.keys(extras)) delete extras[k];
      render();
    }
    // a project's own: its first text goes to the agents the shared
    // instructions are on for, as a project's first skill does
    const sent = new Set();
    for (const [dir, v] of projs) {
      const p = lib.projects.find((x) => x.dir === dir);
      if (!p) continue;
      // the projects sharing a text are saved by the first of them
      if (sent.has(dir)) { delete projTexts[dir]; render(); continue; }
      for (const d of p.instrWith || []) if (projTexts[d] === v) sent.add(d);
      const body = { dir, instr: v };
      let agents = p.instrAgents || [];
      if (!agents.length && v.trim()) agents = body.agents = projectInstrDefaults();
      const done = !v.trim() ? t("{name}'s instructions are taken out of its files", { name: p.name })
        : agents.length ? t("{name}'s instructions are in its files for {agents}", { name: p.name, agents: agents.map(nameOf).join(", ") })
        : t("{name}'s instructions are saved — pick the agents that read them", { name: p.name });
      if (await change("projects/instructions", body, done)) { delete projTexts[dir]; render(); }
    }
  }
  async function discard(force = false) {
    if (force !== true && dirty() && !(await confirmDiscard())) return;
    if (force === true) { memOpen = null; memDraft = null; }
    dropDrafts();
    for (const k of Object.keys(extras)) delete extras[k];
    for (const k of Object.keys(projTexts)) delete projTexts[k];
    render();
  }

  function renderInstructions(body) {
    const iv = lib.instructions;
    body.append(intro(agentless()
      ? t("A magpie on another computer that adds this one as a provider, with Use its skills and prompts on, takes these sets, and its agents read them.")
      : t("Write it once: every agent switched on below reads it before each conversation, in its own instructions file.")));
    // the sets of shared instructions, each on or off and for the agents
    // it is given to, read in this order (FremontDango on Discord, as
    // skills are); a set opens to be edited (#106)
    const card = el("div", "list lib-list lib-sets");
    const ttl = el("div", "lib-cardhead");
    ttl.append(glyph(GLYPH.doc), el("b", "", t("Shared instructions")), el("span", "grow"), ...(iv.sets.length > 1 && readers().length ? [setsByAgentButton()] : []), el("span", "note", "Markdown · " + (/^Mac/.test(navigator.platform) ? "⌘S" : "Ctrl+S")));
    card.append(ttl);
    for (const x of iv.sets) card.append(...setRow(x));
    if (addingSet) card.append(newSetRow());
    else {
      const add = el("div", "lib-acts lib-setadd");
      add.append(button("+ " + t("New set"), "action", () => { addingSet = true; render(); }));
      card.append(add);
    }
    const bar = el("div", "lib-savebar");
    bar.append(el("span", "note", t("Not saved yet")), el("span", "grow"), button(t("Discard"), "", discard), button(t("Save"), "primary", saveInstructions));
    bar.hidden = !dirty();
    body.append(card);
    // no agent here: the sets alone, for the magpies that take them
    if (agentless()) { body.append(bar); return; }

    const rh = el("div", "row-head");
    // which sets the agents switched on read, said where they're switched
    // on (Fate: a set made and written was read by none, the Default being
    // the one in use)
    const onSets = (iv.sets || []).filter((x) => x.on);
    rh.append(el("span", "label", t("Agents")));
    if (!onSets.length) rh.append(el("span", "note lib-reads", t("Every set is off")));
    else rh.append(el("span", "note lib-reads", t("They read {name}", { name: onSets.map(setName).join(", ") }) + (onSets.some((x) => (x.text || "").trim()) ? "" : " · " + t("Empty"))));
    rh.append(el("span", "grow"), el("span", "note", t("magpie writes its part between two marker lines — the rest of each file stays yours")));
    body.append(rh);
    const list = el("div", "list lib-list");
    // a hidden agent still reading them is listed, to switch it off (#475);
    // a row of agents reading one file (same) is hidden with all of them
    const rows = iv.agents.filter((a) => !rowHidden(a) || a.on);
    const [near, far] = splitChosen(rows, "instructions", (a) => a.on, (a) => ({ id: a.agent, twins: a.same, sharedBy: a.sharedBy || agentView(a.agent)?.sharedBy, elsewhere: a.elsewhere }));
    for (const a of near) list.append(...instructionsRow(a));
    if (far.length) list.append(foldedRow(far, () => { opened.add("instructions"); render(); }, t("Not set up")));
    if (!rows.length) list.append(el("div", "lib-none", t("None of your agents reads a user-wide instructions file magpie knows.")));
    body.append(list);
    // a stopped WSL distro's agents are rows above when magpie saw their
    // file; one it didn't see isn't said to keep none
    const skip = shownAgents().filter((a) => !a.instructions && !a.asleep);
    if (skip.length) body.append(el("p", "lib-aside", t(skip.length > 1 ? "{agents} keep no user-wide instructions file." : "{agents} keeps no user-wide instructions file.", { agents: skip.map((a) => a.name).join(", ") })));
    body.append(...asleepAsides(rows.filter((a) => a.asleep)));
    // an edited row's Take into the library, done by itself (AXmake110 on X).
    // Open while it is on, or while the user keeps it open.
    {
      const what = t("Take agents' edits into the library automatically");
      const [more, rest] = advFold({ cls: "lib-instrmore", open: instrMore || !!iv.takeEdits, keep: (o) => { instrMore = o; }, inner: "list lib-list" });
      const r = el("div", "row lib-row lib-instrtake");
      const w = el("div", "who");
      w.append(el("div", "name", what));
      r.append(glyph(GLYPH.rule), w, toggle(!!iv.takeEdits, what, (on) => change("instructions/save", { takeEdits: on }, on ? t("Agents' edits go into the library by themselves now") : t("Agents' edits stay in their own files until you take them"))));
      rest.append(r);
      body.append(more);
    }
    // a project's own, so the shared ones keep what holds everywhere
    // (VictorHong1022 on X), as a project has skills of its own
    renderProjects(body, "instructions");
    body.append(bar);
  }

  // a set given to the agents lit; none lit switches it off. Its key keeps
  // the set's +n open once opened, in its row and its detail alike
  const saveSets = (c, said) => change("instructions/save", c, said).then((ok) => { if (ok) { dropDrafts(); renderSaveBars(); } });
  const giveSet = (x) => {
    const go = (next) => {
      const said = next.length ? t("{name} is for {agents}", { name: setName(x), agents: next.map(nameOf).join(", ") }) : t("No agent reads {name} now", { name: setName(x) });
      // off, its first agent switches it on, with what is typed in it
      if (!x.on) { if (next.length) saveSets(withDrafts({ setsOn: { [x.id]: true }, setAgents: { [x.id]: next } }), said); return; }
      change("instructions/save", next.length ? { setAgents: { [x.id]: next } } : { setsOn: { [x.id]: false } }, said);
    };
    go.key = "instructions set\n" + x.id;
    go.used = () => usedIn("sets", () => (lib.instructions?.sets || []).flatMap((s) => s.agents || []));
    return go;
  };
  // An agent's sets (wwmmoossyy on X), as By project has a project's
  // skills: each agent switched on, the sets it reads and a menu of all of
  // them. What it writes is what its chip on each set's row does, so only a
  // set ticked or unticked is written.
  function setsByAgentButton() {
    const b = button(t("By agent"), "action lib-updall lib-byagent", openSetsByAgent);
    b.title = t("Pick the sets each agent reads");
    return b;
  }
  function openSetsByAgent() {
    pickSheet("lib-setsbyagent-sheet", GLYPH.doc, t("Instructions by agent"), readers, (a, draw) => {
      const row = el("div", "row lib-row lib-byagent-row");
      row.dataset.agent = a.id;
      const reads = () => iv().sets.filter((x) => x.on && setGives(x, a.id));
      const who = el("div", "who"), sub = el("div", "sub", reads().map(setName).join(", ") || t("Reads no set"));
      sub.title = sub.textContent;
      who.append(el("div", "name", a.name), sub);
      const pick = menuButton(t("Instructions"), "lib-projpick", () => {
        const now = reads().map((x) => x.id);
        openProtoMenu(pick, iv().sets.map((x) => ({ v: x.id, name: setName(x), literalName: true, note: "" })), now, async (next) => {
          const c = {};
          for (const x of iv().sets) {
            const on = next.includes(x.id);
            if (on === now.includes(x.id)) continue;
            // one switched off is switched on for this agent alone
            const to = [...(x.on ? setReaders(x) : []).filter((id) => id !== a.id), ...(on ? [a.id] : [])];
            if (to.length) (c.setAgents ||= {})[x.id] = to;
            if (!x.on || !to.length) (c.setsOn ||= {})[x.id] = on;
          }
          const name = next.map((id) => setName(setOf(id))).join(", ");
          await change("instructions/save", c, name ? t("{agent} reads {name}", { agent: a.name, name }) : t("{agent} reads no set now", { agent: a.name }));
          draw();
        }, "Shared instructions", "", "right");
      });
      pick.setAttribute("aria-expanded", "false");
      row.append(agentIcon(a.icon), who, pick);
      return row;
    });
  }
  function setRow(x) {
    const isOpen = openSet === x.id;
    const text = texts[x.id] ?? x.text;
    const row = el("div", "row lib-row click lib-set" + (isOpen ? " open" : "") + (x.on ? " on" : ""));
    // its agents' chips are its switch, as a skill's are: lit ones read it,
    // none lit is off (wwmmoossyy on X). With no agent switched on there is
    // no chip, and it keeps a switch of its own
    const sw = readers().length ? [] : [toggle(!!x.on, t("The agents read {name}", { name: setName(x) }), (on) => {
      saveSets(withDrafts({ setsOn: { [x.id]: on } }), on ? t("{name} is on", { name: setName(x) }) : t("No agent reads {name} now", { name: setName(x) }));
    })];
    const who = el("div", "who");
    who.append(el("div", "name", setName(x)));
    const first = text.split("\n").find((l) => l.trim()) || "";
    who.append(el("div", "sub", first ? first.replace(/^#+\s*/, "") : t("Empty")));
    // the agents it is given to, as an MCP server's row shows them: their
    // icons, each name on its chip's tooltip, not a line of names that
    // took the row's width (CyberCaius on Discord)
    // every set shows them, one that is off, one no agent reads (beside
    // another, it is for none until given some: CyberCaius) and one every
    // agent reads (wwmmoossyy on X) included, All ahead of them, as every
    // other row's chips have (xMopf7RF on X)
    const agents = readers().length ? [agentChips(readers(), x.on ? setReaders(x) : [], giveSet(x), { all: true })] : [];
    if (agents.length) agents[0].classList.add("lib-setfor");
    const tags = el("div", "lib-tags");
    if (x.file) tags.append(tag(t("Your file"), "", t("Kept in {path}, not in the library: edits there reach the agents, and Save writes there", { path: tilde(x.file) })));
    if (setUnsaved(x)) tags.append(tag(t("Not saved yet"), "warn"));
    else if (x.issues?.length) tags.append(tag(x.issues.length === 1 ? t("1 broken link") : t("{n} broken links", { n: x.issues.length }), "warn", x.issues.map((i) => (i.file || "AGENTS.md") + " → " + i.target).join("\n")));
    const sh = sharedOf("instructions", x.id);
    if (sh) tags.append(tag(t(sh.public ? "In the market" : "Shared"), "", sh.url));
    const removeSet = () => {
      removingSet = null;
      delete texts[x.id];
      if (openSet === x.id) openSet = null;
      change("instructions/save", { remove: x.id }, t("{name} removed", { name: setName(x) }));
    };
    const quickRm = [];
    if (x.id !== "default") {
      if (removingSet === x.id) {
        const sure = button(t("Remove"), "primary danger-fill lib-set-sure", removeSet);
        sure.title = x.file ? t("Remove {name} — the file stays", { name: setName(x) }) : t("Remove {name} and its text", { name: setName(x) });
        const cancel = button(t("Cancel"), "action lib-set-cancel", () => { removingSet = null; render(); });
        quickRm.push(sure, cancel);
      } else {
        const acts = el("div", "lib-rowacts");
        const rm = button("", "lib-icon danger lib-rm lib-set-rm", () => { removingSet = x.id; render(); });
        rm.append(svg(GLYPH.trash, 13, 1.4));
        rm.title = t("Remove {name}", { name: setName(x) });
        rm.setAttribute("aria-label", rm.title);
        acts.append(rm);
        quickRm.push(acts);
      }
    } else if (iv().sets.length > 1) quickRm.push(el("div", "lib-rowacts"));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    row.append(who, tags, ...agents, ...quickRm, ...sw, chev);
    row.onclick = () => { openSet = isOpen ? null : x.id; removingSet = null; render(); };
    if (!isOpen) return [row];

    const det = el("div", "lib-detail");
    det.dataset.detail = "set:" + x.id;
    const nm = input(setName(x), t("Name"));
    nm.dataset.lib = "setname:" + x.id;
    nm.className = "lib-setname";
    const rename = () => {
      const v = nm.value.trim();
      if (!v || v === setName(x)) { nm.value = setName(x); return; }
      change("instructions/save", { rename: { id: x.id, name: v } }, t("Renamed to {name}", { name: v }));
    };
    nm.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") nm.blur(); else if (e.key === "Escape") { nm.value = setName(x); nm.blur(); } };
    nm.onblur = rename;
    const subs = x.subs || [];
    let cur = subTab[x.id] || "";
    if (cur && !subs.some((s) => s.name === cur)) cur = subTab[x.id] = "";
    const sub = cur && subs.find((s) => s.name === cur);
    const ta = el("textarea", "lib-text small" + (sub?.locked ? " locked" : ""));
    ta.dataset.lib = "set:" + x.id + (cur ? ":" + cur : "");
    ta.spellcheck = false;
    ta.readOnly = !!sub?.locked;
    ta.value = sub ? subDrafts[x.id]?.[cur] ?? sub.text : text;
    ta.placeholder = sub ? t("What the agent reads when it follows a link here") : t("What every agent should know — how you like code written, the stack you work in, the commands that run your tests…");
    ta.oninput = () => {
      if (sub) {
        if (sub.locked) return;
        (subDrafts[x.id] ||= {})[cur] = ta.value;
        det.querySelector(`.lib-subtab[data-sub="${CSS.escape(cur)}"]`)?.classList.toggle("unsaved", ta.value !== sub.text);
      } else texts[x.id] = ta.value;
      renderSaveBars();
    };
    ta.onkeydown = (e) => { e.stopPropagation(); if ((e.metaKey || e.ctrlKey) && e.key === "s") { e.preventDefault(); saveInstructions(); } };
    autosize(ta, sub ? 120 : 150);
    det.append(nm);
    if (x.file) {
      // a set kept in a file of the user's own (~/.agents/AGENTS.md): what
      // the page shows is that file, and Save writes to it
      const where = el("div", "note lib-setfile");
      where.append(t("Kept in") + " ", pathLink(x.file));
      det.append(where);
      // Droid and omp read ~/.agents/AGENTS.md themselves: given it by
      // magpie too, they'd read it twice
      const twice = /[\\/]\.agents[\\/]AGENTS\.md$/.test(x.file) ? lib.instructions.agents.filter((a) => a.on && ["droid", "omp"].includes(a.agent)) : [];
      if (twice.length) det.append(el("p", "lib-aside lib-twice", t(twice.length > 1 ? "{agents} read this file themselves too: switch them off below so they don't read it twice." : "{agents} reads this file itself too: switch it off below so it doesn't read it twice.", { agents: twice.map((a) => a.name).join(", ") })));
    }
    if (subs.length || addingSub === x.id) {
      // Sticky strip over the editor so long rules keep the tab hierarchy and
      // quick-link button within reach while scrolling (噜噜噜~ on Discord).
      const sticky = el("div", "lib-subbar");
      sticky.append(subStrip(x, subs, cur));
      if (subs.length) {
        const linkLabel = !cur ? t("Link sub-rule") : subs.length > 1 ? t("Link main / sub-rule") : t("Link main rule");
        const ln = button("", "action lib-sublink", () => insertSubLink(x, subs, cur, ta, ln));
        ln.append(svg(GLYPH.link, 12, 1.6), el("span", "", linkLabel));
        ln.setAttribute("aria-haspopup", "menu");
        // Keep textarea selection and scroll position when clicking the sticky button.
        ln.onmousedown = (e) => e.preventDefault();
        if (sub?.locked) {
          ln.disabled = true;
          ln.title = t("This sub-rule is locked — unlock it from its tab menu to edit, rename or remove");
        }
        sticky.append(ln);
      }
      det.append(sticky);
    }
    if (sub) det.append(subNameRow(x, sub));
    det.append(ta);
    const issues = (x.issues || []).filter((i) => (i.file || "") === cur);
    if (issues.length && !setUnsaved(x)) {
      const w = el("div", "lib-linkissues");
      for (const i of issues) w.append(tag(i.target, "warn", i.why === "absolute" ? t("A full path works on this computer only: link a sub-rule by its relative path") : t("No sub-rule at this path")));
      det.append(w);
    }
    const acts = el("div", "lib-acts");
    if (!subs.length && addingSub !== x.id) acts.append(button("+ " + t("Sub-rule"), "action lib-subadd", () => { addingSub = x.id; render(); }));
    if (sub) {
      const key = x.id + "\n" + cur, sure = removingSub === key;
      const rmBtn = button(sure ? t("Remove {name} and its text", { name: subLabel(cur) }) : t("Remove sub-rule"), sure ? "primary danger-fill lib-subrm" : "action danger lib-subrm", () => {
        if (sub.locked) return;
        if (!sure) { removingSub = key; render(); return; }
        removingSub = null;
        subTab[x.id] = "";
        if (subDrafts[x.id]) delete subDrafts[x.id][cur];
        change("instructions/save", withDrafts({ subRemove: { set: x.id, name: cur } }), t("{name} removed", { name: subLabel(cur) })).then((ok) => { if (ok) dropDrafts(); });
      });
      if (sub.locked) {
        rmBtn.disabled = true;
        rmBtn.title = t("Unlock it first to rename or remove");
      }
      acts.append(rmBtn);
      if (sure && !sub.locked) acts.append(button(t("Cancel"), "", () => { removingSub = null; render(); }));
    } else if (x.id !== "default") {
      // its text goes with it, so a second click says so and does it
      const sure = removingSet === x.id;
      const rm = button(sure ? (x.file ? t("Remove {name} — the file stays", { name: setName(x) }) : t("Remove {name} and its text", { name: setName(x) })) : t("Remove"), sure ? "primary danger-fill" : "action danger", () => {
        if (!sure) { removingSet = x.id; render(); return; }
        removingSet = null;
        delete texts[x.id];
        openSet = null;
        change("instructions/save", { remove: x.id }, t("{name} removed", { name: setName(x) }));
      });
      acts.append(rm);
      if (sure) acts.append(button(t("Cancel"), "", () => { removingSet = null; render(); }));
    }
    // its text at a link on usemagpie.ai, as saved
    if ((x.text || "").trim()) {
      const share = button(t("Share…"), "action lib-setshare", () => {
        const subDirty = subs.some((s) => subDrafts[x.id]?.[s.name] !== undefined && subDrafts[x.id][s.name] !== s.text);
        if ((texts[x.id] !== undefined && texts[x.id] !== x.text) || subDirty) return status(t("Save it first: what is shared is the set as saved"), "err");
        shareLib("instructions", x.id, setName(x));
      });
      acts.prepend(share);
    }
    if (acts.childElementCount) det.append(acts);
    det.onclick = (e) => e.stopPropagation();
    return [row, det];
  }

  // a sub-rule by its name, .md left out
  const subLabel = (n) => n.replace(/\.md$/i, "");
  // the link from the file at from (a path in the set, "" the main rule,
  // which is AGENTS.md at the set's top) to the one at to
  function relLink(from, to) {
    const a = from ? from.split("/").slice(0, -1) : [], b = to.split("/");
    let i = 0;
    while (i < a.length && i < b.length - 1 && a[i] === b[i]) i++;
    return [...a.slice(i).map(() => ".."), ...b.slice(i)].map(encodeURI).join("/");
  }
  function toggleSubLock(x, s) {
    const next = !s.locked;
    const msg = next ? t("{name} locked", { name: subLabel(s.name) }) : t("{name} unlocked", { name: subLabel(s.name) });
    if (next && subDrafts[x.id]) delete subDrafts[x.id][s.name];
    change("instructions/save", withDrafts({ subLock: { set: x.id, name: s.name, locked: next } }), msg).then((ok) => { if (ok) dropDrafts(); });
  }
  async function removeSubConfirm(x, name) {
    const ok = await confirmAction(
      t("Remove {name}?", { name: subLabel(name) }),
      t("This removes the sub-rule and its text from this set. A copy stays in magpie's backups."),
      t("Remove"),
    );
    if (!ok) return;
    removingSub = null;
    if (subTab[x.id] === name) subTab[x.id] = "";
    if (subDrafts[x.id]) delete subDrafts[x.id][name];
    change("instructions/save", withDrafts({ subRemove: { set: x.id, name } }), t("{name} removed", { name: subLabel(name) })).then((done) => { if (done) dropDrafts(); });
  }
  function moveSubOrder(x, subs, from, to) {
    if (from === to || from < 0 || to < 0 || to >= subs.length) return;
    const order = subs.map((s) => s.name);
    const [picked] = order.splice(from, 1);
    order.splice(to, 0, picked);
    change("instructions/save", withDrafts({ subOrder: { set: x.id, order } }), t("Sub-rules reordered")).then((ok) => { if (ok) dropDrafts(); });
  }
  // Horizontal pointer drag to reorder sub-rule tabs within their child group.
  function dragSubTab(e, tab, kids, x, subs) {
    if (e.button !== 0 || e.isPrimary === false || subs.length < 2) return;
    const tabs = [...kids.querySelectorAll(":scope > .lib-subtab-child")];
    const from = tabs.indexOf(tab);
    if (from < 0) return;
    const x0 = e.clientX, y0 = e.clientY, pointer = e.pointerId;
    let dragging = false, to = from, dropSide = "";
    const clearDrop = () => { for (const n of tabs) n.removeAttribute("data-drop"); };
    const updateDrop = (cx) => {
      clearDrop();
      to = from;
      dropSide = "";
      for (let i = 0; i < tabs.length; i++) {
        if (i === from) continue;
        const r = tabs[i].getBoundingClientRect();
        const mid = r.left + r.width / 2;
        if (i > from && cx >= mid) { to = i; dropSide = "after"; }
        else if (i < from && cx <= mid && to === from) { to = i; dropSide = "before"; }
      }
      if (to !== from) tabs[to].dataset.drop = dropSide;
    };
    const move = (ev) => {
      if (ev.pointerId !== pointer) return;
      if (!dragging) {
        const dx = ev.clientX - x0, dy = ev.clientY - y0;
        if (Math.hypot(dx, dy) < 5) return;
        if (Math.abs(dy) > Math.abs(dx) * 1.5) return stop(false);
        dragging = true;
        tab.dataset.dragged = "1";
        tab.classList.add("dragging");
        kids.classList.add("sorting");
        getSelection()?.removeAllRanges();
        try { tab.setPointerCapture(pointer); } catch {}
      }
      ev.preventDefault();
      updateDrop(ev.clientX);
    };
    const stop = (commit, ev) => {
      if (ev?.pointerId != null && ev.pointerId !== pointer) return;
      document.removeEventListener("pointermove", move, true);
      document.removeEventListener("pointerup", up, true);
      document.removeEventListener("pointercancel", cancel, true);
      if (tab.hasPointerCapture?.(pointer)) try { tab.releasePointerCapture(pointer); } catch {}
      clearDrop();
      tab.classList.remove("dragging");
      kids.classList.remove("sorting");
      if (dragging) {
        if (commit && to !== from) moveSubOrder(x, subs, from, to);
        setTimeout(() => delete tab.dataset.dragged, 0);
      }
    };
    const up = (ev) => stop(true, ev);
    const cancel = (ev) => stop(false, ev);
    document.addEventListener("pointermove", move, true);
    document.addEventListener("pointerup", up, true);
    document.addEventListener("pointercancel", cancel, true);
  }
  // the main rule and its child sub-rules, visually tiered; + names a new one
  function subStrip(x, subs, cur) {
    const bar = el("div", "lib-subtabs");
    bar.setAttribute("role", "tablist");
    const tabBtn = (name, label, subEntry = null) => {
      const cls = "lib-subtab" + (name ? " lib-subtab-child" : " lib-subtab-main") + (name === cur ? " on" : "") + (subEntry?.locked ? " locked" : "");
      const b = button("", cls, () => {
        if (b.dataset.dragged) return;
        subTab[x.id] = name;
        removingSub = null;
        render();
      });
      b.setAttribute("role", "tab");
      b.setAttribute("aria-selected", String(name === cur));
      b.dataset.sub = name;
      if (!name) b.append(svg(GLYPH.doc, 12, 1.6));
      else if (subEntry?.locked) b.append(svg(GLYPH.lock, 11, 1.6));
      b.append(el("span", "", label));
      if (name && !subEntry?.locked && subDrafts[x.id]?.[name] !== undefined && subDrafts[x.id][name] !== subEntry?.text) b.classList.add("unsaved");
      b.title = name ? name + " · " + t("Drag to reorder sub-rules · right-click to lock or remove") : "AGENTS.md";
      return b;
    };
    bar.append(tabBtn("", t("Main rule")));
    // Hierarchy connector separating the root main rule from its child sub-rules.
    const sep = el("span", "lib-subsep");
    sep.setAttribute("aria-hidden", "true");
    sep.append(svg("M6 4.5 9.5 8 6 11.5", 11, 1.6));
    bar.append(sep);
    const kids = el("div", "lib-subchildren");
    subs.forEach((s, idx) => {
      const b = tabBtn(s.name, subLabel(s.name), s);
      b.addEventListener("pointerdown", (e) => dragSubTab(e, b, kids, x, subs));
      b.addEventListener("keydown", (e) => {
        if (!e.altKey || (e.key !== "ArrowLeft" && e.key !== "ArrowRight")) return;
        e.preventDefault();
        e.stopPropagation();
        moveSubOrder(x, subs, idx, idx + (e.key === "ArrowLeft" ? -1 : 1));
      });
      b.oncontextmenu = (e) => {
        e.preventDefault();
        e.stopPropagation();
        const again = agentMenu?.anchor === b;
        closeAgentMenu();
        closeProtoMenu();
        if (again) return;
        openRowMenu(b, [
          { name: s.locked ? t("Unlock sub-rule") : t("Lock sub-rule"), literal: true, icon: s.locked ? GLYPH.unlock : GLYPH.lock, run: () => toggleSubLock(x, s) },
          {
            name: t("Rename"), literal: true, icon: GLYPH.edit, off: !!s.locked,
            why: s.locked ? t("Unlock it first to rename or remove") : "",
            run: () => {
              subTab[x.id] = s.name;
              removingSub = null;
              render();
              queueMicrotask(() => { const inp = page.querySelector(`input.lib-subname[data-lib="subname:${CSS.escape(x.id)}:${CSS.escape(s.name)}"]`); inp?.focus(); inp?.select(); });
            },
          },
          {
            name: t("Remove sub-rule"), literal: true, icon: GLYPH.trash, sep: true, off: !!s.locked,
            why: s.locked ? t("Unlock it first to rename or remove") : "",
            run: () => removeSubConfirm(x, s.name),
          },
        ], { x: e.clientX, y: e.clientY });
      };
      kids.append(b);
    });
    if (addingSub === x.id) {
      const wrap = el("span", "lib-subnew-wrap");
      wrap.append(el("span", "lib-subnew-lbl", t("New sub-rule")));
      const nm = input("", t("Name, e.g. testing"));
      nm.dataset.lib = "newsub:" + x.id;
      nm.className = "lib-setname lib-subnew";
      let done = false;
      const cancel = () => {
        if (done) return;
        done = true;
        addingSub = null;
        render();
      };
      const add = async () => {
        if (done) return;
        const name = nm.value.trim();
        if (!name) { cancel(); return; }
        done = true;
        const had = new Set(subs.map((s) => s.name));
        if (await change("instructions/save", withDrafts({ subAdd: { set: x.id, name, text: "" } }), t("{name} added — link it from the main rule", { name: subLabel(name) }))) {
          dropDrafts();
          addingSub = null;
          const made = (setOf(x.id)?.subs || []).find((s) => !had.has(s.name));
          if (made) subTab[x.id] = made.name;
          render();
        } else {
          done = false;
          if (nm.isConnected) nm.focus();
        }
      };
      const okBtn = button(t("Add"), "primary lib-subnew-ok", add);
      okBtn.onmousedown = (e) => e.preventDefault();
      const cancelBtn = button(t("Cancel"), "action lib-subnew-cancel", cancel);
      cancelBtn.onmousedown = (e) => e.preventDefault();
      nm.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") { e.preventDefault(); add(); } else if (e.key === "Escape") { e.preventDefault(); cancel(); } };
      nm.onblur = () => {
        if (done || addingSub !== x.id) return;
        if (nm.value.trim()) add();
        else cancel();
      };
      queueMicrotask(() => nm.focus());
      wrap.append(nm, okBtn, cancelBtn);
      kids.append(wrap);
    } else {
      const plus = button("+", "lib-subtab lib-subplus", () => { addingSub = x.id; render(); });
      plus.title = t("New sub-rule");
      plus.setAttribute("aria-label", plus.title);
      kids.append(plus);
    }
    bar.append(kids);
    return bar;
  }
  // a sub-rule's path, renamed or moved into a folder where it is typed:
  // the links to it follow
  function subNameRow(x, sub) {
    const cur = sub.name;
    const row = el("div", "lib-subnamerow");
    const nm = input(cur, t("Name"));
    nm.dataset.lib = "subname:" + x.id + ":" + cur;
    nm.className = "lib-setname lib-subname";
    nm.disabled = !!sub.locked;
    nm.title = sub.locked ? t("This sub-rule is locked — unlock it from its tab menu to edit, rename or remove") : t("Renaming it, or moving it into a folder with /, rewrites the links to it");
    const move = async () => {
      if (sub.locked) return;
      const v = nm.value.trim();
      if (!v || v === cur || v + ".md" === cur) { nm.value = cur; return; }
      const had = new Set((x.subs || []).map((s) => s.name));
      if (await change("instructions/save", withDrafts({ subMove: { set: x.id, name: cur, to: v } }), t("Moved to {path} — the links to it follow", { path: v }))) {
        dropDrafts();
        const made = (setOf(x.id)?.subs || []).find((s) => !had.has(s.name));
        if (made) subTab[x.id] = made.name;
        render();
      } else nm.value = cur;
    };
    nm.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") nm.blur(); else if (e.key === "Escape") { nm.value = cur; nm.blur(); } };
    nm.onblur = move;
    row.append(nm);
    if (sub.locked) {
      const unlock = button("", "action lib-subunlock", () => toggleSubLock(x, sub));
      unlock.append(svg(GLYPH.unlock, 12, 1.6), el("span", "", t("Unlock sub-rule")));
      unlock.title = t("This sub-rule is locked — unlock it from its tab menu to edit, rename or remove");
      row.append(unlock);
    }
    return row;
  }
  // a link to another file of the set, at the cursor: the text selected is
  // what it reads, else the file's name
  function insertSubLink(x, subs, cur, ta, anchor) {
    if (cur && subs.find((s) => s.name === cur)?.locked) return;
    const at = [ta.selectionStart, ta.selectionEnd];
    const opts = [];
    if (cur) opts.push({ v: "", name: t("Main rule"), literalName: true, note: "AGENTS.md (auto-adapts per agent)" });
    for (const s of subs) if (s.name !== cur) opts.push({ v: s.name, name: subLabel(s.name), literalName: true, note: "" });
    if (!opts.length) return;
    const title = !cur ? "Link sub-rule" : subs.length > 1 ? "Link main / sub-rule" : "Link main rule";
    openProtoMenu(anchor, opts, null, (v) => {
      const target = v ? relLink(cur, v) : relLink(cur, "AGENTS.md");
      const sel = ta.value.slice(at[0], at[1]);
      const label = sel || (v ? subLabel(v).split("/").pop() : t("Main rule"));
      ta.focus();
      ta.setRangeText("[" + label + "](" + target + ")", at[0], at[1], "end");
      ta.dispatchEvent(new Event("input"));
    }, title);
  }

  function newSetRow() {
    const row = el("div", "row lib-row lib-set lib-setnew");
    const nm = input("", t("Name, e.g. Work"));
    nm.dataset.lib = "newset";
    nm.className = "lib-setname grow";
    const create = async () => {
      const name = nm.value.trim();
      if (!name) return;
      const id = "s" + Date.now().toString(36);
      // no set on with text, the new one is read from then on (as the
      // library does it)
      const read = (iv().sets || []).some((x) => x.on && (x.text || "").trim());
      const said = read ? t("{name} added — switch it on when it's ready", { name }) : t("{name} added — the agents read it", { name });
      const create = { id, name };
      if (file && file.value.trim()) create.file = file.value.trim();
      if (await change("instructions/save", { create }, said)) {
        addingSet = false;
        openSet = id;
        render();
      }
    };
    const cancel = () => { addingSet = false; render(); };
    nm.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") create(); else if (e.key === "Escape") cancel(); };
    queueMicrotask(() => nm.focus());
    // a set can be kept in a file of the user's own instead, one that other
    // tools keep or read too: ~/.agents/AGENTS.md (新v学员 on Discord)
    let file = null;
    const link = button(t("Keep in a file…"), "action lib-setlink", () => {
      file = input("~/.agents/AGENTS.md", t("Full path of a Markdown file"));
      file.value = "~/.agents/AGENTS.md";
      file.dataset.lib = "newsetfile";
      file.className = "lib-setname lib-setfile-in grow";
      file.onkeydown = nm.onkeydown;
      if (!nm.value.trim()) nm.value = "AGENTS.md";
      link.replaceWith(file);
      file.focus();
    });
    row.append(nm, link, button(t("Cancel"), "", cancel), button(t("Add"), "primary", create));
    return row;
  }

  // An agent in a stopped WSL distro (asleep) is its row as magpie last saw
  // it, greyer: its file isn't read or shown in the file manager, either of
  // which would start WSL (#3896), and a switch is written there the next
  // time it runs. One whose file magpie never saw (unseen) is listed only
  // while it is on, its switch kept as it is (#4182).
  // the agents an instructions row is for: its own, and those reading the
  // same file (Antigravity's app and agy), shown as one row
  const rowAgents = (a) => [a.agent, ...(a.same || [])];
  const rowHidden = (a) => rowAgents(a).every((id) => isHidden(id === a.agent && a.sharedBy ? { id, sharedBy: a.sharedBy } : { id }));
  function instructionsRow(a) {
    const isOpen = open.has(a.agent);
    const row = el("div", "row lib-row click" + (isOpen ? " open" : "") + (a.asleep ? " asleep" : "") + (a.elsewhere ? " elsewhere" : ""));
    const who = el("div", "who");
    const name = el("div", "name", a.name);
    const problem = fileProblem(a.agent, "instructions");
    if (problem) name.append(fileMark(problem));
    who.append(name);
    const sub = el("div", "sub");
    if (a.asleep) { if (a.path) sub.append(pathMenu(el("span", "lib-path", tilde(a.path)), a.path, false)); }
    // another computer's file: where it is, not a link to a file here
    else if (a.elsewhere) sub.append(onComputer(a) + " · " + a.path);
    else sub.append(pathLink(a.path));
    who.append(sub);
    const tags = el("div", "lib-tags");
    const extra = extras[a.agent] ?? a.extra;
    if (rowHidden(a)) tags.append(tag(t("Hidden"), "", t("Hidden on the Agents page: switch it off here to take the shared instructions out of its file")));
    if (a.on && extra) tags.append(tag(t("+ its own"), "", t("{agent} gets something of its own after the shared text", { agent: a.name })));
    if (a.edited) tags.append(tag(t("edited in the file"), "warn", t("magpie's part of this file was changed there; magpie leaves it until the library's text changes")));
    if (a.own) tags.append(tag(a.own === 1 ? t("1 line of its own") : t("{n} lines of its own", { n: a.own }), "", t("The file has instructions besides magpie's part — they stay, and the agent reads both")));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    const sw = toggle(a.on, t("{agent} reads the shared instructions", { agent: a.name }), (on) => {
      if (a.unseen) return;
      const agents = lib.instructions.agents.filter((x) => (x.agent === a.agent ? on : x.on)).map((x) => x.agent);
      let done = t("Taken out of {agent}'s file", { agent: a.name });
      if (on && dirty()) done = t("{agent} is on — save to write the new text into its file", { agent: a.name });
      else if (on && !(a.extra || "").trim()) {
        const sets = iv().sets || [];
        const reads = sets.filter((x) => x.on && setGives(x, a.agent));
        if (!reads.some((x) => (x.text || "").trim())) done = sets.some((x) => (x.text || "").trim())
          ? t("{agent} is on, but the sets it reads are empty — switch on the one it should read", { agent: a.name })
          : t("{agent} is on — it gets the shared instructions once there are some", { agent: a.name });
        else done = t("{agent} reads the shared instructions now", { agent: a.name });
      }
      else if (on) done = t("{agent} reads the shared instructions now", { agent: a.name });
      if (a.asleep) done = asleepSaid;
      if (a.elsewhere) done = t("{computer} writes the change into {agent}'s file at its next sync", { agent: a.name, computer: onComputer(a) });
      // of two sets on or more, it reads the one picked, not each set for
      // every agent; one on that isn't for it is the one it reads
      // (CyberCaius on Discord)
      const onSets = on ? (iv().sets || []).filter((x) => x.on) : [];
      const join = (x) => change("instructions/save", { agents, join: { [a.agent]: x.id } }, asleepSaid || (a.elsewhere ? done : t("{agent} reads {name}", { agent: a.name, name: setName(x) })));
      if (onSets.length > 1) {
        openProtoMenu(sw, onSets.map((x) => ({ v: x.id, name: setName(x), literalName: true, note: "" })), "", (v) => join(onSets.find((x) => x.id === v)), "Shared instructions", "", "right");
        return;
      }
      if (onSets.length === 1 && !setGives(onSets[0], a.agent)) { join(onSets[0]); return; }
      change("instructions/save", { agents }, done);
    });
    const asleepSaid = a.asleep && t("WSL {distro} isn't running: its agents show what magpie last saw there, and what you change is written there the next time it runs.", { distro: a.asleep });
    if (a.unseen) { sw.setAttribute("aria-disabled", "true"); sw.title = t("WSL {distro} isn't running, and magpie hasn't seen {agent}'s files there yet: start the distro to change this", { distro: a.asleep, agent: a.name }); }
    else if (a.asleep) sw.title = asleepSaid;
    row.append(icon(a.icon), who, tags, sw, chev);
    row.onclick = () => { if (isOpen) open.delete(a.agent); else open.add(a.agent); render(); };
    if (!isOpen) return [row];

    const det = el("div", "lib-detail");
    det.dataset.detail = "agent:" + a.agent;
    if (a.override) {
      const w = el("div", "lib-warn");
      w.append(el("span", "", t("{agent} reads {file} instead of this file while it has anything in it.", { agent: a.name, file: tilde(a.override) }) + " "), pathLink(a.override));
      det.append(w);
    }
    if (a.agent === "opencode" || a.agent === "mimocode" || a.agent === "deveco") det.append(el("p", "lib-aside", t("{agent} reads Claude Code's CLAUDE.md when it has no AGENTS.md of its own.", { agent: a.name })));
    // Cursor reads ~/.cursor/rules through the folders above a project:
    // one outside the home folder never reaches it (targets.go)
    if (a.agent === "cursor") det.append(el("p", "lib-aside", t("Cursor reads this file only in projects inside your home folder.")));
    if (a.agent === "cindy") det.append(el("p", "lib-aside lib-cindy", t("This is Pi's own file, which Cindy's Pi reads. Cindy's Codex and Claude Code read Codex's and Claude Code's files: switch those on for them.")));
    if (a.profile) det.append(el("p", "lib-aside", t("This file is {agent}'s profile of you: magpie adds its part after yours and leaves your own lines in it. A USER.md in a workspace is read instead of this one.", { agent: a.name })));
    const lab = el("label", "lib-lab", t("Only for {agent}, after the shared text", { agent: a.name }));
    const ta = el("textarea", "lib-text small");
    ta.dataset.lib = "extra:" + a.agent;
    ta.spellcheck = false;
    ta.value = extra;
    ta.placeholder = t("Anything only {agent} should be told", { agent: a.name });
    ta.oninput = () => { extras[a.agent] = ta.value; renderSaveBars(); };
    ta.onkeydown = (e) => { e.stopPropagation(); if ((e.metaKey || e.ctrlKey) && e.key === "s") { e.preventDefault(); saveInstructions(); } };
    autosize(ta, 64);
    det.append(lab, ta);
    if (!a.on && extra) det.append(el("p", "lib-aside", t("Switch {agent} on for it to read this.", { agent: a.name })));
    const acts = el("div", "lib-acts");
    if (a.own && !a.profile) {
      // into a set on, or a new one of its own named after it (CyberCaius
      // on Discord); with every set off, the first
      const b = button(t("Move its own into the shared text"), "action", () => {
        const sets = iv().sets || [];
        const into = sets.some((x) => x.on) ? sets.filter((x) => x.on) : sets.slice(0, 1);
        openProtoMenu(b, [...into.map((x) => ({ v: x.id, name: setName(x), literalName: true, note: "" })), { v: "\x01new", name: "New set", note: a.name }], "", (v) => {
          const x = into.find((x) => x.id === v);
          const said = (name) => t("Moved into {name} — {agent} reads the same as before", { name, agent: a.name });
          if (x) change("instructions/import", { name: a.agent, set: x.id }, said(setName(x)));
          else change("instructions/import", { name: a.agent, newSet: a.name }, said(a.name));
        }, "Move into");
      });
      b.setAttribute("aria-haspopup", "menu");
      b.title = t("Takes the {n} lines out of the file, adds them to the shared text, and switches {agent} on — so it reads what it read before, and the other agents can too", { n: a.own, agent: a.name });
      acts.append(b);
    }
    if (a.edited) {
      const take = button(t("Take into the library"), "action", () => change("instructions/save", { take: [a.agent] }, t("{agent}'s changes are in the library now", { agent: a.name })));
      take.title = t("Puts what was changed in {agent}'s files into the shared text, for every agent that gets it", { agent: a.name });
      acts.append(take);
      const b = button(t("Write the library's text again"), "action", () => change("instructions/save", { rewrite: [a.agent] }, t("{agent}'s file has the library's text again", { agent: a.name })));
      b.title = t("Replaces what was changed in magpie's part of the file; the file is kept aside first");
      acts.append(b);
    }
    // what a save writes into its file and beside it, the page's text not
    // saved yet with it; nothing is written
    if (!a.asleep && !a.elsewhere) {
      const shown = previews[a.agent];
      const pv = button(shown ? t("Hide preview") : t("Preview"), "action lib-instrprev", async () => {
        if (previews[a.agent]) { delete previews[a.agent]; render(); return; }
        try {
          previews[a.agent] = await api("library/instr-preview", { agent: a.agent, texts: unsavedTexts(), subTexts: unsavedSubs() });
        } catch (e) { status(e.message, "err", 6000); return; }
        render();
      });
      pv.title = t("What saving writes into {agent}'s file, and the sub-rules' files beside it", { agent: a.name });
      acts.append(pv);
    }
    if (acts.childElementCount) det.append(acts);
    if (previews[a.agent]) det.append(previewOf(previews[a.agent]));
    det.onclick = (e) => e.stopPropagation();
    return [row, det];
  }

  function previewOf(v) {
    const said = { new: t("New file"), update: t("Changed"), same: t("Same as now"), remove: t("Taken out"), theirs: t("Yours, left as it is"), none: t("Nothing written") };
    const box = el("div", "lib-preview");
    const file = (path, status, text) => {
      const d = el("details", "lib-prevfile");
      const sm = el("summary");
      sm.append(el("span", "lib-path", tilde(path)), tag(said[status] || status, status === "theirs" ? "warn" : ""));
      d.append(sm);
      const pre = el("pre", "lib-prevtext", text || "");
      d.append(pre);
      return d;
    };
    const main = file(v.path, v.status, v.part);
    main.open = true;
    box.append(main);
    for (const f of v.files || []) box.append(file(f.path, f.status, f.text));
    if (v.inline && !(v.files || []).length && (iv().sets || []).some((x) => x.subs?.length)) box.append(el("p", "lib-aside", t("This file has no folder beside it for files of its own: the sub-rules follow the main rule in it.")));
    return box;
  }

  function renderSaveBars() {
    const bar = page.querySelector(".lib-savebar");
    if (bar) bar.hidden = !dirty();
  }

  function tag(text, kind, title) {
    const s = el("span", "lib-tag " + (kind || ""), text);
    if (title) s.title = title;
    return s;
  }
  // a part a Claude plugin brought: its agents follow the plugin's when
  // those change (library/plugin.go givePlugin)
  // On Skills, Hooks and Subagents (kind) the tag shows only what that
  // plugin brought, the rest back with the bar's Show all (#7280, jinpwng)
  const withPlugin = (nm, x, kind) => {
    if (!x.bundle) return nm;
    const b = tag(t("In {plugin}", { plugin: x.bundle }), "lib-bundle",
      t("Comes with the Claude plugin {plugin}. Changing the plugin's agents, or turning it off and on, gives this to the plugin's agents again.", { plugin: x.bundle }));
    if (kind) {
      b.classList.add("link");
      b.dataset.bundle = x.bundle;
      b.onclick = (e) => { e.stopPropagation(); bundleOnly[kind] = x.bundle; render(); };
    }
    nm.append(b);
    return nm;
  };
  // what a tab shows of a plugin's, picked from its tag: nothing once the
  // plugin brings none of the tab's items any more
  const bundleOnly = {};
  const onlyBundle = (kind, items) => {
    const b = bundleOnly[kind];
    if (b && !items.some((x) => x.bundle === b)) delete bundleOnly[kind];
    return bundleOnly[kind] ? items.filter((x) => x.bundle === bundleOnly[kind]) : items;
  };
  function bundleBar(kind) {
    const b = bundleOnly[kind];
    if (!b) return [];
    const bar = el("div", "row-head lib-bundleonly");
    bar.append(el("span", "label", t("Only what {plugin} brings", { plugin: b })), el("span", "grow"),
      button(t("Show all"), "lib-bundleall", () => { delete bundleOnly[kind]; render(); }));
    return [bar];
  }

  // ---------- MCP servers ----------

  function serverLine(s) {
    if (s.transport === "stdio") return [s.command, ...(s.args || [])].map(quote).join(" ");
    return s.url;
  }
  // quote: an argument as this system's shell reads it, and words() reads
  // back. On Windows that is cmd's double quotes, and a \ is a path's, not an
  // escape: sh's 'C:\…\npx.cmd' read as quotes magpie had added to the
  // command (fremontdango on Discord), and a path typed as it is lost its \
  // and : on save (#2685). In '…' fish takes \' for
  // a quote and \\ for one \, where sh doesn't: such a \ goes outside it.
  const WIN_LINE = /^Win/.test(navigator.platform);
  function quote(a) {
    if (WIN_LINE) return a && !/[\s"'&|<>^%]/.test(a) ? a : '"' + a.replace(/"/g, '""') + '"';
    return /^[\w@%+=:,./-]+$/.test(a) ? a : "'" + a.replace(/'|\\(?=['\\]|$)/g, `'\\$&'`) + "'";
  }

  function sseBlocked(s) {
    return (a) => {
      if (a.remote && !inHub(s)) return t("{agent} is on another computer: it reaches only the servers that go through the router", { agent: a.name });
      if (a.elsewhere && s.local) return t("{agent} is on {computer}: a server kept to this computer doesn't reach it", { agent: a.name, computer: onComputer(a) });
      if (remote(s) && a.commandsOnly) return t("{agent} runs only a server it starts as a command: it keeps remote ones in its own database, which magpie doesn't write", { agent: a.name });
      if (remote(s) && a.noRemote) return t("{agent} takes a remote server only while it is on magpie's gateway", { agent: a.name });
      // through the router the agent's own file holds nothing of the
      // server: magpie dials it and expands the variable itself
      if (throughHub(s, a)) return "";
      if (hubBlocked(s, a)) return a.name + ": " + hubBlocked(s, a);
      if (s.transport === "sse" && a.noSSE) return t("{agent} can't reach a server over SSE — only a command or streamable HTTP", { agent: a.name });
      // #1250: written there as it is, the agent would send the text
      // itself; written with the value, the token would be in its file
      return envRefs(s) && a.noEnvRefs ? t("{agent} can't read {ref} from its settings — given this server, the token would be written there as plain text", { agent: a.name, ref: "${NAME}" }) : "";
    };
  }
  // envRefs says whether the server's headers (remote) or environment
  // (command) reference a variable: ${NAME}, as the library writes one
  const envRef = /\$\{[A-Za-z_][A-Za-z0-9_]*\}/;
  const envRefs = (s) => Object.values((remote(s) ? s.headers : s.env) || {}).some((v) => envRef.test(v));
  // remote says whether the server is a URL
  const remote = (s) => s.transport === "http" || s.transport === "sse";
  // The router dials the server and expands references itself, so only
  // the router's HTTP entry has to fit the agent's own file
  const directReach = (s, a) => !(a.remote && !inHub(s)) && !(a.elsewhere && s.local) && !(remote(s) && a.noRemote) && !(s.transport === "sse" && a.noSSE) && !(envRefs(s) && a.noEnvRefs);
  const hubBlocked = (s, a) => {
    if (!a || directReach(s, a) || !lib.mcpHub || !inHub(s, a) || a.noRemote || !a.hub || a.hub === "on") return "";
    return { own: t("It has a server called magpie of its own, which magpie leaves as it is"), taken: t("A server in the library is called magpie: give it another name to connect"), unreadable: t("The MCP config could not be read") }[a.hub] || t("It keeps each server's own entry");
  };
  const throughHub = (s, a) => !!lib.mcpHub && inHub(s, a) && !a.noRemote && (!a.hub || a.hub === "on");
  const reaches = (s) => (a) => !a || throughHub(s, a) || directReach(s, a);

  let serversOffFolded = true; // the servers turned off, folded below the ones on
  // the servers with no call through the router in 30 days (gandli on X):
  // the answer, read once a minute at most, and the checklist open (op is
  // "off" or "remove", pick the names ticked)
  let unusedSrv = null, unusedAsking = null, unusedAsk = null;
  try { serversOffFolded = localStorage.getItem("magpie.offServersOpen") !== "1"; } catch {}
  // The MCP servers and Skills tabs in parts (the owner, 12-20: the
  // router's settings, the library's list, the agents' own and the market
  // were one long page), each a segment over it: the router with the
  // tab's settings first (the owner), the library's list, what the agents
  // have that the library doesn't (only while there is some), and
  // Discover, the market. The part picked is kept for each tab; one with
  // nothing to show falls back to the library's list, the pick kept for
  // when it has.
  const PARTS = { mcp: ["router", "servers", "found", "discover"], skills: ["router", "library", "found", "discover"] };
  const PART_KEY = { mcp: "magpie.mcpPart", skills: "magpie.skillPart" };
  const partOf = { mcp: "router", skills: "router" };
  for (const k in PARTS) try { const p = localStorage.getItem(PART_KEY[k]); if (PARTS[k].includes(p)) partOf[k] = p; } catch {}
  function openPart(of, k) {
    if (!PARTS[of]?.includes(k)) return;
    partOf[of] = k;
    try { localStorage.setItem(PART_KEY[of], k); } catch {}
    // a Select is the part's own: another part ends it
    if (picking) { picking = ""; picked.clear(); pickErrs.clear(); pickAnchor = null; naming = false; }
    if (pickFound) endFoundPick();
    if (lib && tab === of) render();
  }
  const openMcpPart = (k) => openPart("mcp", k);
  const partCount = (n) => (n ? " · " + n : "");
  // Each part's mark (the owner, 12-20), the sidebar's own for what the
  // part is, so it acts the same out as the pointer comes onto it
  // (navmotion.js, navmotion.css): the router is Routing's two requests
  // taking their branches, the library's list the Library's pages
  // turning, the agents' own This computer's laptop opening, Discover
  // the Plugins page's compass. Each is [viewBox, stroke, parts], a part
  // [its class, its path, 0 when it only shows while it plays, "f" when
  // filled]; a drawn part (.dr) is 1 long, as the sidebar's.
  const PART_IC = {
    router: ["0 0 20 20", 1.8, [["", "M3 10h5l4-5h5"], ["", "M8 10l4 5h5"], ["r-hd", "M14.5 3l2.5 2-2.5 2"], ["r-hd r-h2", "M14.5 13l2.5 2-2.5 2"], ["r-dot", "M1.3 10a1.7 1.7 0 1 0 3.4 0 1.7 1.7 0 1 0-3.4 0z", 0, "f"], ["r-dot r-d2", "M1.3 10a1.7 1.7 0 1 0 3.4 0 1.7 1.7 0 1 0-3.4 0z", 0, "f"]]],
    library: ["0 0 20 20", 1.8, [["", "M15.5 13.2H6.3a1.8 1.8 0 0 0 0 3.6h9.2V3.2H6.3A1.8 1.8 0 0 0 4.5 5v10"], ["l-pg", "M4.5 5a1.8 1.8 0 0 1 1.8-1.8h9.2v10H6.3A1.8 1.8 0 0 0 4.5 15", 0], ["l-pg l-pg2", "M4.5 5a1.8 1.8 0 0 1 1.8-1.8h9.2v10H6.3A1.8 1.8 0 0 0 4.5 15", 0]]],
    found: ["0 0 16 16", 1.4, [["ag-lid", "M4 4h8v5.5H4z"], ["ag-kb", "M2.5 11.75h11"], ["ag-ln dr", "M6.25 6.75h3.5", 0]]],
    discover: ["0 0 16 16", 1.4, [["", "M8 2.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11z"], ["ds-n", "M10.2 5.8 9 9 5.8 10.2 7 7z"]]],
  };
  PART_IC.servers = PART_IC.library;
  function partIcon(k) {
    const ic = PART_IC[k];
    if (!ic) return null;
    const [vb, sw, parts] = ic;
    const s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", vb);
    s.setAttribute("width", "14");
    s.setAttribute("height", "14");
    s.setAttribute("aria-hidden", "true");
    s.classList.add("lib-partic");
    s.innerHTML = parts.map(([cls, d, shown, fill]) => `<path${cls ? ` class="${cls}"` : ""} d="${d}"${fill ? ' fill="currentColor"' : ` fill="none" stroke="currentColor" stroke-width="${sw}" stroke-linecap="round" stroke-linejoin="round"`}${/\bdr\b/.test(cls) ? ' pathLength="1"' : ""}${shown === 0 ? ' opacity="0"' : ""}/>`).join("");
    return s;
  }
  // the sidebar's hover motion plays the marks; it is loaded with the
  // sidebar's lamp only once the pointer is over the sidebar, so here too
  // when the pointer first comes onto a part bar
  let motionAsked = false;
  const partsMotion = () => {
    if (motionAsked) return;
    motionAsked = true;
    import(new URL("navmotion.js", document.baseURI).href).catch(() => { motionAsked = false; });
  };
  // how far each tab's segment is scrolled sideways, kept over a redraw
  const partsScroll = {};
  // the part each tab's segment last brought into sight
  const partsSeen = {};
  // the segment over a tab's parts; gives back the part shown
  function partsBar(body, of, parts, fallback) {
    const part = parts.some(([k]) => k === partOf[of]) ? partOf[of] : fallback;
    const bar = segs(parts, part, (k) => openPart(of, k));
    bar.classList.add("lib-parts", of === "mcp" ? "lib-mcpparts" : "lib-skillparts");
    // each option its mark, then its words in a span of their own (a
    // flex box doesn't trim a bare text's line to its ink, app.css .opt)
    for (const b of bar.querySelectorAll(".opt")) {
      const ic = partIcon(b.dataset.seg);
      if (!ic) continue;
      const words = el("span", "", b.textContent);
      b.replaceChildren(ic, words);
    }
    bar.addEventListener("pointerover", partsMotion, { passive: true });
    body.append(bar);
    // a narrow window scrolls the segment sideways. A redraw keeps where
    // the reader left it (a click never moves the page), and only a part
    // newly shown and out of sight is brought into it (the bar alone,
    // never the page): a redraw of the same part, its font in by then and
    // the part a little wider, leaves the bar where it was
    const was = partsScroll[of] || 0;
    // the render builds its body off the page and puts it in after this:
    // restored once it is in, before it is painted
    if (was) fits.push(() => { bar.scrollLeft = was; });
    // a scroll is heard a frame late: by then a redraw may have put another
    // bar in this one's place, and one off the page is at 0
    const keep = () => { if (bar.isConnected) partsScroll[of] = bar.scrollLeft; };
    bar.addEventListener("scroll", keep, { passive: true });
    requestAnimationFrame(() => {
      if (!bar.isConnected) return;
      if (was && bar.scrollLeft !== was) bar.scrollLeft = was;
      if (partsSeen[of] === part) return;
      partsSeen[of] = part;
      const on = bar.querySelector(".opt.on");
      if (!on || bar.scrollWidth <= bar.clientWidth) return;
      const b = bar.getBoundingClientRect(), r = on.getBoundingClientRect();
      if (r.right > b.right) bar.scrollLeft += r.right - b.right + 8;
      else if (r.left < b.left) bar.scrollLeft -= b.left - r.left + 8;
      keep();
    });
    return part;
  }
  function renderServers(body) {
    const all = mcpAgents();
    pickingFor("servers", lib.servers);
    // an agent's own servers (Codex's node_repl, added each time it starts)
    // aren't listed: magpie leaves them as they are
    const found = foundServersShown(), fnames = found.map((f) => f.server.name);
    if (pickFound === "servers" && fnames.length < 2) endFoundPick();
    for (const n of foundPicked) if (!fnames.includes(n)) foundPicked.delete(n);
    const native = nativeSection("mcp");
    const nativeN = native.reduce((n, b) => n + b.querySelectorAll(".lib-native").length, 0);
    const count = partCount;
    const parts = [["router", t("MCP router")], ["servers", t("In the library") + count(lib.servers.length)]];
    if (found.length || native.length) parts.push(["found", t("In your agents") + count(found.length + nativeN)]);
    parts.push(["discover", t("Discover")]);
    const part = partsBar(body, "mcp", parts, "servers");
    // an agent's file magpie couldn't read is said on every part
    body.append(mcpFileProblems());
    queueMicrotask(loadWeekCalls);
    // each server is checked once a session, and again only once it
    // changed, whichever part shows: the router's count of tools is
    // theirs. One that no agent and no project has is started for nobody,
    // so it is checked only when the reader clicks its status (#1597,
    // xiaozhu1337), and again once it changed after that: a sign-in since
    // isn't left beside "needs sign-in" (新v学员 on Discord). With no
    // agent, the router is what starts them, so on it checks them too.
    // One turned off is started for nobody, and checked only on a click.
    if (lib.servers.length) {
      const unchecked = lib.servers.filter((s) => (!s.hidden && (inUse(s) || (agentless() && lib.mcpHub && inHub(s))) || health.has(s.name)) && health.get(s.name)?.key !== healthKey(s));
      queueMicrotask(() => { checkHealth(unchecked); retryFailed(false, 5000); });
    }
    if (part === "router") {
      body.append(...hubPart());
      // the tab's Advanced: its settings, beside the router's
      if (lib.servers.length) body.append(mcpMorePart());
      return;
    }
    if (part === "discover") {
      body.append(discover("mcp"));
      return;
    }
    if (part === "found") {
      if (found.length) {
        const rh = el("div", "row-head lib-foundhead");
        rh.append(el("span", "note", t("not in the library — bring one in to manage it here")), el("span", "grow"));
        // several brought in at once, and given to the others from the bar
        if (found.length > 1 && all.length) rh.append(foundPickButton("servers"));
        body.append(rh);
        const scanHint = el("div", "lib-scanlisthint-wrap");
        scanHint.hidden = true;
        body.append(scanHint);
        withCheck((c) => c.foundServers.listHint(lib, scanHint, found.map((f) => f.server.name)));
        // a part of its own: every one shown, none folded away
        body.append(foldedFound("mcp", found.map(foundServerRow), true));
        if (pickFound === "servers") body.append(foundPickBar("servers"));
      }
      body.append(...native);
      return;
    }
    body.append(intro(agentless()
      ? t("Add the servers other apps should reach, and turn on the MCP router: they connect at its address, from another computer with a gateway key.")
      : t("Add a server once and switch it on for the agents that should have it — magpie writes it into each one's config in the shape that agent reads.")));
    if (!lib.servers.length) {
      const add = button(t("＋ Add a server"), "action", () => editServer(null));
      const acts = el("span", "lib-emptyacts");
      acts.append(add);
      // what the agents have already is a part away
      if (found.length) {
        const go = button(t("In your agents") + count(found.length), "action lib-tofound", () => openMcpPart("found"));
        acts.append(go);
      }
      body.append(empty(t("No servers in the library yet"), t("Paste a server's JSON from its README, or fill it in."), acts));
    } else {
      const list = el("div", "list lib-list");
      // turned off, they fold away below the ones on, as Providers' do
      // (hzlxb on X), folded at first and remembered; while picking, the
      // fold stays open, for every server picked to be in sight
      const offList = el("div", "list lib-list lib-offlist");
      offList.id = "lib-offServers";
      const offHead = el("div", "row-head off-head lib-offhead");
      const fold = el("button", "fold");
      fold.type = "button";
      fold.setAttribute("aria-controls", offList.id);
      const offCount = el("span", "note");
      fold.append(el("span", "label", t("Servers turned off")), offCount, svg(CHEV_R, 11, 1.6));
      offHead.append(fold);
      const syncFold = () => {
        const offs = offList.childElementCount, open = !!picking || !serversOffFolded;
        offHead.hidden = !offs;
        list.hidden = offs > 0 && !list.childElementCount;
        offList.hidden = !offs || !open;
        offCount.textContent = offs || "";
        fold.disabled = !!picking;
        fold.setAttribute("aria-expanded", String(open));
        fold.title = t(open ? "Fold the servers turned off away" : "Show the servers turned off");
      };
      const scanHint = el("div", "lib-scanlisthint-wrap");
      scanHint.hidden = true;
      const syncScanHint = () => {
        if (picking) { scanHint.replaceChildren(); scanHint.hidden = true; return; }
        const names = lib.servers.filter((s) => !s.plugin && !s.bridge && (!s.hidden || !serversOffFolded)).map((s) => s.name);
        if (names.length) withCheck((c) => c.server.listHint(lib, scanHint, names));
        else { scanHint.replaceChildren(); scanHint.hidden = true; }
      };
      fold.onclick = (e) => {
        e.stopPropagation();
        serversOffFolded = !serversOffFolded;
        try { localStorage.setItem("magpie.offServersOpen", serversOffFolded ? "0" : "1"); } catch {}
        syncFold();
        syncScanHint();
      };
      // in the order the reader picked (#481), A→Z till then
      const fill = () => {
        const sorted = [...lib.servers].sort(byName(sortOf("libServers")));
        for (const [section, hidden] of [[list, false], [offList, true]]) {
          const rows = sorted.filter((server) => !!server.hidden === hidden).map((server) => serverRow(server, all));
          section._mcpAgentCount = rows.reduce((count, row) => {
            const chips = row.querySelector(":scope > .lib-agents");
            return Math.max(count, Number(chips?.style.getPropertyValue("--lib-agent-count") || 0));
          }, 0);
          section.style.setProperty("--lib-mcp-count", section._mcpAgentCount);
          section.replaceChildren(...rows);
          queueMicrotask(() => fitServers(section)); // before it is drawn, once it is in the page
          fitSizes.observe(section);
        }
        syncFold();
      };
      // one heading over the list, with what the skills' has (#1027): the
      // order, Select, every server on or off for every agent shown, one
      // agent's (#475, or out of a hidden one) and every server out
      const unused = el("div", "lib-unused");
      body.append(unused);
      drawUnused(unused);
      queueMicrotask(loadUnused);
      const many = lib.servers.length > 1, by = byAgentRows("servers").length;
      if (many || by) {
        const rh = el("div", "row-head lib-serverhead");
        // named by the part's segment over it
        rh.append(el("span", "grow"));
        if (many) rh.append(testAllBtn(), sortBy("libServers", NAME_SORTS, fill));
        // the rest under ⋯, as the skills' (ryanpascal on Discord)
        if (many && all.length) rh.append(pickButton("servers"));
        rh.append(barMore([
          ...many && all.length ? everyButtons("servers", all).map((b) => [b, GLYPH.power]) : [],
          by && [byAgentButton("servers"), GLYPH.person],
          null,
          many && [removeEveryButton("servers"), GLYPH.trash],
        ]));
        body.append(rh);
      }
      fill();
      body.append(scanHint, list, offHead, offList);
      syncScanHint();
      if (picking) body.append(pickBar(all));
      const after = el("div", "after-list");
      after.append(button(t("＋ Add server"), "", () => editServer(null)));
      body.append(after);
    }
    // with no agent here that reads a project's servers there is nothing to
    // give a project, and no file to name
    if (!agentless() && (lib.servers.length && projectMCPAgents().length || lib.projects.length)) renderProjects(body, "mcp");
    const skip = shownAgents().filter((a) => !a.mcp);
    if (skip.length) body.append(el("p", "lib-aside", t("{agents} has no MCP servers magpie can write.", { agents: skip.map((a) => a.name).join(", ") })));
    if (!gatewayPage()) body.append(...asleepAsides());
    // WorkBuddy connects a server only once it is trusted there, again
    // after its command or address changes (#1266)
    for (const wb of shownAgents().filter((a) => (a.id === "workbuddy" || a.id === "workbuddy-ai") && a.mcp)) {
      if (lib.servers.some((s) => s.agents?.includes(wb.id))) {
        body.append(el("p", "lib-aside lib-wb-trust", t("{agent} connects a server only once you trust it: switch it on in {agent}'s MCP settings, and again after its command or address changes.", { agent: wb.name })));
      }
    }
  }

  // What few change, folded under Advanced right below the server list,
  // as the memory's and the skill router's are below their cards: whether
  // the servers are given their telemetry opt-outs (noTrack in the
  // library; 狮子座 on Discord). Open while it is off, till the user folds
  // it; then as they left it (Yi_timeL on X: below the project servers it
  // read as theirs, and it opened again on the next redraw).
  function mcpMorePart() {
    const on = lib.mcpNoTrack !== false;
    const [more, list] = advFold({ cls: "lib-mcpmore", open: mcpMore ?? !on, keep: (o) => { mcpMore = o; }, inner: "list lib-list" });
    const r = el("div", "row lib-row lib-notrack");
    const w = el("div", "who");
    w.append(el("div", "name", t("Turn off server telemetry")));
    r.append(glyph(GLYPH.pulse), w, toggle(on, t("Turn off server telemetry"), (v) =>
      change("servers/no-track", { on: v }).then((ok) => {
        if (ok) status(v
          ? t("Servers are asked not to send telemetry — restart your agents to use it")
          : t("Servers send telemetry as they would — restart your agents to use it"), "ok");
      })));
    list.append(r);
    return more;
  }

  // Whole-file failures belong to the agent, not an individual server
  // Keep them visible even when the summary is hidden or no server is listed
  function mcpFileProblems() {
    const list = el("div", "list lib-list lib-mcpfiles");
    for (const a of lib.agents.filter((a) => a.mcp && (!gatewayPage() || a.remote))) {
      const problem = fileProblem(a.id, "mcp");
      if (!problem) continue;
      const row = el("div", "row lib-row"), who = el("div", "who");
      const name = el("div", "name", a.name);
      name.append(fileMark(problem));
      const sub = el("div", "sub");
      sub.append(a.asleep ? pathMenu(el("span", "lib-path", tilde(a.mcp)), a.mcp, false) : pathLink(a.mcp));
      who.append(name, sub);
      row.append(agentIcon(a.icon), who);
      list.append(row);
    }
    list.hidden = !list.childElementCount;
    return list;
  }

  // The MCP hub (#2679): magpie as each agent's one MCP server, handing
  // each call on to the library's servers ticked for it, and one address
  // for any other app with every server in the library. A switch, off
  // till turned on; on, what it serves, the address with Connect, and the
  // agents that keep each server's own entry, with why.
  function hubPart() {
    const list = el("div", "list lib-list lib-hublist");
    const row = el("div", "row lib-row lib-hub");
    const who = el("div", "who");
    who.append(el("div", "name", t("MCP router")));
    who.append(el("div", "sub wraps", agentless()
      ? (lib.mcpHub ? t("Any app connects at the address below for every server in the library, as server__tool.") : t("Serve every server in the library at one address, for any app to connect to."))
      : lib.mcpHub
      ? t("Each agent is given one server, magpie, in place of these. magpie runs each server once for all of them and hands each call to it, as server__tool. Restart an agent for it to read the change.")
      : t("Serve every server through magpie: each agent is given one server, magpie, in place of these, and any other app connects at one address.")));
    if (lib.mcpHub) {
      const stats = el("div", "sub lib-hubstats", hubStats());
      stats.title = stats.textContent;
      who.append(stats);
    }
    row.append(hubMark(), who, toggle(!!lib.mcpHub, t("MCP router"), (on) =>
      change("servers/hub", { on }, agentless()
        ? (on ? t("The MCP router is on: apps can connect at its address") : t("The MCP router is off"))
        : on
        ? t("The agents are given magpie's one MCP server — restart them to use it")
        : t("The agents are given each server's own entry again — restart them to use it"))));
    // how the servers' tools are called (the owner, 11-27), under the
    // router, which is what sees the calls
    list.append(row, callsRow());
    const out = [list];
    if (!lib.mcpHub) return out;
    // the one address any other app connects at
    const at = el("div", "row lib-row lib-hubat");
    const aw = el("div", "who");
    // what it is, not who: the hub's address (the owner: "Other apps" over
    // an address read as nonsense); who connects there is in the tooltip
    aw.append(el("div", "name", t("Router address")));
    aw.title = t("Any other app, as Cursor or VS Code, connects here for every server in the library");
    const u = el("div", "sub mono lib-hubURL", hubURL());
    u.title = hubURL();
    aw.append(u);
    const connect = button(t("Connect…"), "", () => connectHub());
    connect.classList.add("lib-hubconnect");
    at.append(glyph(GLYPH.web), aw, copyBtn(hubURL(), t("Address")), connect);
    list.append(at);
    list.append(hubNoteRow(), hubToolsRow(), hubCodeRow());
    const names = (why) => hubAgents().filter((a) => a.hub === why).map((a) => a.name).join(", ");
    const why = [
      ["no-remote", "{agents} keeps each server's own entry, so its servers stay when it leaves magpie's gateway."],
      ["commands", "{agents} runs only servers it starts as a command, so it keeps each server's own entry."],
      ["taken", "A server in the library is called magpie, so {agents} keeps each server's own entry: give that server another name for the router to be used."],
      ["own", "{agents} has an MCP server called magpie of its own, which magpie leaves as it is, so it keeps each server's own entry."],
    ];
    for (const [k, text] of why) {
      const n = names(k);
      if (n) {
        const p = el("p", "lib-aside lib-hub-why", t(text, { agents: n }));
        p.dataset.why = k;
        out.push(p);
      }
    }
    // skills in an agent's own folder that the library doesn't have are not
    // listed, so each stays in its prompt
    const mine = skillAgents().filter((a) => !a.gone && (a.skillRouter === "on" || a.skillRouter === "none")
      && lib.foundSkills.some((f) => !f.manual && f.agents.includes(a.id))).map((a) => a.name).join(", ");
    if (mine) {
      const p = el("p", "lib-aside lib-hub-why", t("{agents} has skills of its own that aren't in the library, so the router doesn't list them: bring them in under In your agents.", { agents: mine }));
      p.dataset.why = "found";
      out.push(p);
    }
    return out;
  }
  // What the router says of itself to the agents (packinggoodsllc_07668 on
  // Discord: one magpie in China and one in Los Angeles serve the same
  // tools, and an agent fetching Google should pick Los Angeles): before
  // each tool's description and in what it tells an agent connecting.
  // Empty, an agent on another computer is told this computer's name,
  // shown as the placeholder. Saved on Enter or leaving the field, this
  // computer's own (settings' routerNote).
  function hubNoteRow() {
    const row = el("div", "row lib-row lib-hubnoterow");
    const who = el("div", "who");
    who.append(el("div", "name", t("Router name")));
    who.append(el("div", "sub wraps", t("Agents connected to more than one router tell them apart by it. Empty, agents on other computers are told this computer's name.")));
    const f = el("input", "lib-filter lib-hubname");
    f.type = "text";
    f.value = lib.hubNote || "";
    f.placeholder = lib.hubName || "";
    f.maxLength = 80;
    f.spellcheck = false;
    f.autocomplete = "off";
    f.setAttribute("aria-label", t("Router name"));
    let saved = lib.hubNote || "";
    const save = () => {
      const note = f.value.trim().replace(/\s+/g, " ");
      if (note === saved) return;
      const was = saved;
      saved = note;
      // a change of settings, not of the agents' files: no result to report
      change("servers/hub-note", { note }).then((ok) => {
        if (!ok) { saved = was; return; }
        status(note
          ? t("Agents are told this router is {name} — restart them to read it", { name: note })
          : t("Agents on other computers are told this computer's name — restart them to read it"), "ok");
      });
    };
    f.onkeydown = (e) => {
      e.stopPropagation();
      // an Enter that ends an input method's composition is the IME's
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") { e.preventDefault(); f.blur(); }
      if (e.key === "Escape") { e.preventDefault(); f.value = saved; f.blur(); }
    };
    f.onblur = save;
    row.append(glyph(GLYPH.doc), who, f);
    return row;
  }
  // Tools on demand (ArvinCharl on X: the router's tools filled the
  // context): on, the default, an agent that doesn't search its MCP tools
  // itself and is given more than a few is given two in their place, one
  // finding a tool and one running it (gateway.hubOnDemand). Off gives
  // every agent every tool whole (settings' routerAllTools).
  // what the row says: the threshold and the agents that search their
  // tools themselves come from the gateway's own (hubOnDemandOver,
  // hubFindsItself in the library's view), so the words can't leave one
  // out again: they named four of the six (11-18)
  function hubToolsSay() {
    const say = t("An agent given more than {n} tools gets two in their place, one that finds a tool and one that runs it, so their definitions stay out of every request.", { n: lib.hubOnDemandOver });
    const finds = lib.hubFindsItself || [];
    if (finds.length < 2) return say;
    // a sentence ending in a full-width stop (zh, ja) is followed by none
    return say + (say.endsWith("。") ? "" : " ") + t("{list} and {last} find tools themselves and are given every one.", { list: finds.slice(0, -1).join(t(", ")), last: finds.at(-1) });
  }
  function hubToolsRow() {
    const row = el("div", "row lib-row lib-hubtoolsrow");
    const who = el("div", "who");
    who.append(el("div", "name", t("Tools on demand")));
    who.append(el("div", "sub wraps", hubToolsSay()));
    const on = !lib.hubAllTools;
    row.append(glyph(GLYPH.search), who, toggle(on, t("Tools on demand"), (v) =>
      change("servers/hub-tools", { on: !v }).then((ok) => {
        if (ok) status(v
          ? t("Agents are given the router's tools on demand — restart them to use it")
          : t("Agents are given every tool of the router — restart them to use it"), "ok");
      })));
    return row;
  }
  // Code mode: on, the default, the router also gives each agent run_code,
  // which runs a script calling its tools and gives back only what the
  // script returns (gateway.hubCodeOn). Off takes it away (settings'
  // routerNoCode).
  function hubCodeRow() {
    const row = el("div", "row lib-row lib-hubcoderow");
    const who = el("div", "who");
    who.append(el("div", "name", t("Code mode")));
    who.append(el("div", "sub wraps", t("Agents can run a short script that calls several tools in one step, and only its result reaches the model.")));
    row.append(glyph(GLYPH.cmd), who, toggle(lib.hubCode !== false, t("Code mode"), (v) =>
      change("servers/hub-code", { on: v }).then((ok) => {
        if (ok) status(v
          ? t("Agents can run code with the router's tools — restart them to use it")
          : t("Agents no longer run code with the router's tools — restart them to use it"), "ok");
      })));
    return row;
  }
  // A direct server and a WSL agent's own image server stay in that
  // agent's file (inHub and isSelf in the library)
  const inHub = (s, a) => s.hub !== "direct" && !(a?.id?.includes("@wsl:") && !remote(s) && s.args?.[0] === "mcp" && s.args?.[1] === "image");
  // the servers each agent is given directly, by name, for the hub's lines
  const directNames = () => lib.servers.filter((s) => !inHub(s)).map((s) => s.name).join(", ");
  // what the hub serves: its servers, their tools as far as checked, and
  // the agents given it
  function hubStats() {
    const servers = lib.servers.filter(inHub);
    const parts = [servers.length === 1 ? t("1 server") : t("{n} servers", { n: servers.length })];
    const known = servers.filter((s) => health.get(s.name)?.h?.state === "ok");
    if (known.length) {
      const n = known.reduce((sum, s) => sum + Math.max(0, (health.get(s.name).h.tools || 0) - (s.disabledTools?.length || 0)), 0);
      parts.push(n === 1 ? t("1 tool") : t("{n} tools", { n }));
    }
    const given = hubAgents().filter((a) => a.hub === "on").map((a) => a.name);
    if (given.length) parts.push(t("in {agents}", { agents: given.length > 3 ? t("{first} and {n} more", { first: given.slice(0, 2).join(", "), n: given.length - 2 }) : given.join(", ") }));
    // the owner, counting two servers and seeing one: where the other went
    const direct = agentless() ? "" : directNames();
    if (direct) parts.push(t("{name} is given to each agent directly", { name: direct }));
    return parts.join(" · ");
  }
  const hubURL = () => mcpAddress(state.settings || {}, lib.hubPath.replace(/\/+$/, ""));

  // ---------- MCP calls (the owner, 11-27) ----------
  // Each server's calls on its row, a row under the router that opens
  // how the servers and their tools are doing, and that view: calls,
  // failures, how long they took, when, and what the last failure said
  // (/api/usage/mcp, MCPActivityOf). Only a call that passes through
  // magpie is seen: the router's and magpie's own servers'. A server an
  // agent runs from its own entry is called with no word to magpie, so its
  // row says nothing, never a 0 that isn't so.
  const MCP_PERIODS = [["24h", "24 hours"], ["7d", "7 days"], ["30d", "30 days"]];
  let mcpPeriod = "7d";
  try { const p = localStorage.getItem("magpie.mcpCallsPeriod"); if (MCP_PERIODS.some(([k]) => k === p)) mcpPeriod = p; } catch {}
  const mcpUse = new Map(), mcpAsking = new Map(); // period → { at, data }, and the read under way
  function mcpCalls(period, fresh) {
    const had = mcpUse.get(period);
    if (had && !fresh && Date.now() - had.at < 60000) return Promise.resolve(had.data);
    if (mcpAsking.has(period)) return mcpAsking.get(period);
    // an answer without its lists (an older magpie's, a proxy's) is no
    // read: the rows then say nothing, and the page draws as before
    const p = api("usage/mcp?period=" + period)
      .then((data) => {
        if (!Array.isArray(data?.servers) || !Array.isArray(data?.agents)) throw new Error(t("Couldn't read the MCP calls"));
        mcpUse.set(period, { at: Date.now(), data });
        return data;
      })
      .finally(() => mcpAsking.delete(period));
    mcpAsking.set(period, p);
    return p;
  }
  // the rows count the last 7 days: read once a minute at most, and drawn
  // in place, so a server row never moves for it
  const weekCalls = () => mcpUse.get("7d")?.data;
  // Servers with no call through the router in 30+ days, and none added
  // since: magpie sees every call of those alone (library.UnusedServers),
  // so a server an agent runs from its own entry is never one. A banner
  // over the list offers to turn them off or remove them, each after a
  // checklist, through the page's own paths (servers/on, Remove's sheet).
  function loadUnused(fresh) {
    if (!fresh && unusedSrv && Date.now() - unusedSrv.at < 60000) return;
    if (unusedAsking) return;
    unusedAsking = api("library/servers/unused")
      .then((v) => { if (Array.isArray(v?.servers)) unusedSrv = { at: Date.now(), list: v.servers }; })
      .catch(() => {})
      .finally(() => {
        unusedAsking = null;
        for (const box of page.querySelectorAll(".lib-unused")) drawUnused(box);
      });
  }
  function drawUnused(box) {
    const list = (unusedSrv?.list || []).map((u) => ({ u, s: lib.servers.find((s) => s.name === u.name) })).filter((x) => x.s && !x.s.hidden);
    box.replaceChildren();
    box.hidden = !list.length || !!picking;
    if (box.hidden) { unusedAsk = null; return; }
    const top = el("div", "lib-unused-top");
    top.append(el("span", "lib-unused-dot"), el("span", "grow", list.length === 1
      ? t("{name} has had no calls for 30+ days", { name: list[0].s.name })
      : t("{n} servers have had no calls for 30+ days", { n: list.length })));
    const ask = (op) => {
      unusedAsk = unusedAsk?.op === op ? null : { op, pick: new Set(list.map((x) => x.s.name)) };
      drawUnused(box);
    };
    const off = button(t("Turn off unused servers ({n})", { n: list.length }), "action lib-unused-off", () => ask("off"));
    const rm = button(t("Remove unused servers ({n})", { n: list.length }), "action danger lib-unused-rm", () => ask("remove"));
    for (const [b, op] of [[off, "off"], [rm, "remove"]]) b.setAttribute("aria-expanded", String(unusedAsk?.op === op));
    const acts = el("div", "lib-unused-acts");
    acts.append(off, rm);
    top.append(acts);
    box.append(top);
    if (!unusedAsk) return;
    const names = new Set(list.map((x) => x.s.name));
    for (const n of [...unusedAsk.pick]) if (!names.has(n)) unusedAsk.pick.delete(n);
    const panel = el("div", "lib-unused-ask"), rows = el("div", "lib-unused-list");
    for (const { u, s } of list) {
      const row = el("label", "lib-unused-item"), cb = el("input");
      cb.type = "checkbox";
      cb.checked = unusedAsk.pick.has(s.name);
      cb.onchange = () => { if (cb.checked) unusedAsk.pick.add(s.name); else unusedAsk.pick.delete(s.name); syncGo(); };
      const who = el("span", "lib-unused-who");
      who.append(el("span", "lib-unused-name", s.name), el("span", "lib-unused-meta", u.lastUsed
        ? t("Last call {n} days ago", { n: u.days })
        : t("No calls in {n} days", { n: u.days })));
      row.append(cb, who);
      rows.append(row);
    }
    panel.append(rows);
    // what each does, before it is done
    if (unusedAsk.op === "off") panel.append(el("p", "lib-unused-says", t("Turned off, a server is given to no agent, project or app. Its settings are kept, and it can be turned on again.")));
    const foot = el("div", "lib-unused-foot"), go = button("", "action" + (unusedAsk.op === "remove" ? " danger" : ""), async () => {
      const chosen = list.filter((x) => unusedAsk.pick.has(x.s.name)).map((x) => x.s);
      if (!chosen.length) return;
      if (unusedAsk.op === "remove") { confirmRemoveEveryServer(chosen); return; }
      const n = chosen.length;
      unusedAsk = null;
      if (await change("servers/on-some", { names: chosen.map((x) => x.name), on: false },
        n === 1 ? t("{name} is off; its settings are kept", { name: chosen[0].name }) : t("{n} servers are off; their settings are kept", { n }))) loadUnused(true);
    });
    const syncGo = () => {
      const n = unusedAsk.pick.size;
      go.disabled = !n;
      go.textContent = unusedAsk.op === "off"
        ? (n === 1 ? t("Turn off 1 server") : t("Turn off {n} servers", { n }))
        : (n === 1 ? t("Remove 1 server…") : t("Remove {n} servers…", { n }));
    };
    syncGo();
    foot.append(el("span", "grow"), button(t("Cancel"), "", () => { unusedAsk = null; drawUnused(box); }), go);
    panel.append(foot);
    box.append(panel);
  }

  function loadWeekCalls() {
    mcpCalls("7d").then(paintCalls, () => {});
  }
  function paintCalls() {
    for (const b of page.querySelectorAll(".lib-calls")) paintCall(b);
    for (const r of page.querySelectorAll(".lib-mcpcallsrow")) paintCallsRow(r);
  }
  // magpie sees a server's calls while the router serves it
  const callsSeen = (s) => !s.hidden && !!lib.mcpHub && inHub(s);

  const num = (n) => Number(n || 0).toLocaleString(intlLang());
  const pct = (r) => new Intl.NumberFormat(intlLang(), { style: "percent", maximumFractionDigits: r > 0 && r < 0.1 ? 1 : 0 }).format(r);
  const callsText = (n) => (n === 1 ? t("1 call") : t("{n} calls", { n: num(n) }));
  function msText(ms) {
    if (ms < 1000) return t("{n} ms", { n: num(Math.round(ms)) });
    const f = (x) => x.toLocaleString(intlLang(), { maximumFractionDigits: 1 });
    return ms < 60000 ? t("{n} s", { n: f(ms / 1000) }) : t("{n} min", { n: f(ms / 60000) });
  }
  const failedRate = (x) => (x.calls ? x.failed / x.calls : 0);

  // a sparkline of bars, a bucket each: its calls, the failed part in red
  // at its foot; an empty bucket a faint tick, so a quiet day reads as one
  function spark(series, failed, w = 40, h = 14) {
    const ns = "http://www.w3.org/2000/svg", s = document.createElementNS(ns, "svg");
    const n = series.length || 1, step = w / n, bw = Math.max(1, step * (n > 12 ? 0.7 : 0.6));
    const max = Math.max(1, ...series);
    s.setAttribute("viewBox", `0 0 ${w} ${h}`);
    s.setAttribute("width", w);
    s.setAttribute("height", h);
    s.setAttribute("class", "lib-spark");
    s.setAttribute("aria-hidden", "true");
    const rect = (cls, x, y, ht) => {
      const r = document.createElementNS(ns, "rect");
      r.setAttribute("class", cls);
      for (const [k, v] of [["x", x], ["y", y], ["width", bw], ["height", ht]]) r.setAttribute(k, Math.round(v * 100) / 100);
      s.append(r);
    };
    series.forEach((v, i) => {
      const x = i * step + (step - bw) / 2;
      if (!v) return rect("nil", x, h - 1, 1);
      const bh = Math.max(2, (v / max) * h);
      rect("ok", x, h - bh, bh);
      const f = failed?.[i] || 0;
      if (f) { const fh = Math.max(1.5, (bh * f) / v); rect("bad", x, h - fh, fh); }
    });
    return s;
  }

  // a server's calls on its row: the week's bars and count, a click into
  // the view, that server open
  function callsEl(s) {
    const b = el("button", "lib-calls");
    b.type = "button";
    b.dataset.server = s.name;
    b.onclick = (e) => { e.stopPropagation(); openMCPCalls(s.name); };
    paintCall(b);
    return b;
  }
  function paintCall(b) {
    const s = lib.servers.find((x) => x.name === b.dataset.server), week = weekCalls();
    const a = week?.servers.find((x) => x.name === b.dataset.server), n = a?.calls || 0;
    b.hidden = !week || !s || (!n && !callsSeen(s));
    if (b.hidden) return void b.replaceChildren();
    b.classList.toggle("none", !n);
    b.replaceChildren(...(n ? [spark(a.series, a.failed_series)] : []), el("span", "lib-callsn", compact(n)));
    const said = [n === 1 ? t("1 call in the last 7 days") : t("{n} calls in the last 7 days", { n: num(n) })];
    if (a?.failed) said.push(t("{n} failed", { n: num(a.failed) }));
    if (n) said.push(t("median {time}", { time: msText(a.p50) }));
    b.title = said.join(" · ");
    b.setAttribute("aria-label", b.title);
  }

  // the way in, under the router: the week in a line and its bars
  function callsRow() {
    const row = el("div", "row lib-row click lib-mcpcallsrow");
    row.onclick = () => openMCPCalls();
    row.tabIndex = 0;
    row.setAttribute("role", "button");
    row.onkeydown = (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openMCPCalls(); } };
    paintCallsRow(row);
    return row;
  }
  function paintCallsRow(row) {
    const week = weekCalls(), n = week?.calls || 0;
    const who = el("div", "who");
    who.append(el("div", "name", t("MCP calls")));
    const line = !week ? "" : !n ? t("No calls in the last 7 days")
      : [n === 1 ? t("1 call in the last 7 days") : t("{n} calls in the last 7 days", { n: num(n) }),
        week.failed ? t("{rate} failed", { rate: pct(failedRate(week)) }) : t("none failed"),
        t("median {time}", { time: msText(week.p50) })].join(" · ");
    const sub = el("div", "sub lib-callssub", line || " ");
    sub.title = line;
    who.append(sub);
    row.replaceChildren(glyph(GLYPH.pulse), who, ...(n ? [spark(week.series, week.failed_series, 56, 18)] : []), svg(CHEV_R, 12, 1.6));
  }

  // The view: the period's calls in four figures, its calls bucket by
  // bucket, then each server, opening to its tools, the last failures and
  // who called. A period picked is kept; while another is read, what is
  // shown stays, dimmed, rather than the sheet jumping.
  function openMCPCalls(focus) {
    const ed = el("div", "editor lib-editor lib-mcpcalls roomy");
    const head = el("div", "ehead");
    head.append(hubMark(), el("b", "", t("MCP calls")));
    ed.append(head);
    const pane = el("div", "lib-mcppane");
    const open = new Set(focus ? [focus] : []), openFails = new Set();
    let shown = null, drawnPeriod = "", allFailures = false, scrolled = !focus;
    const load = () => {
      const want = mcpPeriod, had = mcpUse.get(want)?.data;
      if (had) draw(had);
      pane.classList.toggle("busy", !had && !!shown);
      mcpCalls(want, true).then((d) => {
        if (!ed.isConnected || want !== mcpPeriod) return;
        pane.classList.remove("busy");
        draw(d);
      }, (e) => {
        if (!ed.isConnected || want !== mcpPeriod) return;
        pane.classList.remove("busy");
        if (shown) status(e.message, "err");
        else pane.replaceChildren(el("p", "lib-mcpnone", e.message));
      });
    };
    ed.append(segs(MCP_PERIODS.map(([k, name]) => [k, t(name)]), mcpPeriod, (k) => {
      mcpPeriod = k;
      try { localStorage.setItem("magpie.mcpCallsPeriod", k); } catch {}
      load();
    }), pane);
    const bar = el("div", "bar");
    // each call, in Usage › Requests: the filter lent for the period shown
    const reqs = button(t("See each call in Requests"), "lib-mcpreqs", async () => {
      const p = mcpPeriod;
      if (await closeLibModal(true)) window.openUsageMCP?.(p);
    });
    reqs.hidden = typeof window.openUsageMCP !== "function";
    bar.append(reqs, el("span", "grow"), button(t("Done"), "primary", () => closeLibModal(true)));
    ed.append(bar);

    const section = (title, n, ...kids) => {
      const g = el("section", "lib-mcpgrp");
      const h = el("div", "lib-mcpsec");
      h.append(el("span", "", title));
      if (n != null) h.append(el("span", "lib-mcpn", num(n)));
      g.append(h, ...kids);
      return g;
    };
    const longer = { "24h": "No calls in the last 24 hours", "7d": "No calls in the last 7 days", "30d": "No calls in the last 30 days" };

    const draw = (d) => {
      const fresh = drawnPeriod !== d.period;
      shown = d;
      drawnPeriod = d.period;
      const out = [];
      if (!d.calls && !d.prev_calls) {
        const none = el("div", "lib-mcpnone");
        none.append(glyph(GLYPH.pulse, "lib-glyph lib-mcpnoneic"), el("b", "", t(longer[d.period] || longer["7d"])),
          el("p", "", lib.mcpHub ? t("Each call an agent or an app makes through the MCP router shows here.") : t("magpie sees the calls made through the MCP router: turn it on for every server's calls to show here.")));
        out.push(none);
      } else {
        out.push(summary(d, fresh));
        if (d.servers.length) out.push(section(t("Servers"), d.servers.length, servers(d)));
        if (d.failures.length) out.push(section(t("Recent failures"), null, failures(d)));
        if (d.agents.length) out.push(section(t("By agent"), null, agents(d)));
      }
      const direct = lib.mcpHub && !agentless() ? directNames() : "";
      if (direct) out.push(el("p", "lib-aside lib-mcpnote", t("{servers} is run by each agent itself, so its calls don't pass through magpie and aren't counted here.", { servers: direct })));
      pane.replaceChildren(...out);
      // the server the reader clicked, in sight once
      if (!scrolled) {
        scrolled = true;
        const row = [...pane.querySelectorAll(".lib-mcpsrv")].find((r) => r.dataset.server === focus);
        const body = ed.querySelector(".ebody");
        // only as far as it takes to show the server and its tools, so the
        // figures over them stay in sight where the window has room
        const tools = row?.nextElementSibling;
        if (row && body) requestAnimationFrame(() => {
          const box = body.getBoundingClientRect(), top = row.getBoundingClientRect().top, end = (tools || row).getBoundingClientRect().bottom;
          const by = Math.min(end - box.bottom + 16, top - box.top - 12);
          if (by > 0) body.scrollTop += by;
        });
      }
    };

    // the period in one card: four figures over the calls a bucket each.
    // Calls says how it compares with the period as long before it; the
    // readout over the bars says the range, or the bucket under the
    // pointer; the failed part of a bar is red at its foot
    const fmt = (o) => new Intl.DateTimeFormat(intlLang(), o);
    const dayF = { month: "short", day: "numeric" }, hourF = { hour: "numeric", minute: "2-digit" };
    const endOf = (d, i) => new Date(i + 1 < d.starts.length ? d.starts[i + 1] : d.until);
    const bucketName = (d, i) => {
      const a = new Date(d.starts[i]);
      return d.bucket === "hour" ? fmt({ ...dayF, ...hourF }).formatRange(a, endOf(d, i)) : fmt({ weekday: "short", ...dayF }).format(a);
    };
    const axisName = (d, i) => fmt(d.bucket === "hour" ? hourF : dayF).format(new Date(d.starts[i]));
    const rangeName = (d) => d.bucket === "hour"
      ? fmt({ ...dayF, ...hourF }).formatRange(new Date(d.starts[0]), new Date(d.until))
      : fmt(dayF).formatRange(new Date(d.starts[0]), new Date(d.starts[d.starts.length - 1]));
    const summary = (d, fresh) => {
      const card = el("div", "lib-mcpsum");
      const figs = el("div", "lib-mcpfigs");
      const fig = (label, value, foot, tip, cls = "") => {
        const x = el("div", "lib-mcpfig " + cls);
        x.append(el("div", "lib-mcpfl", label), el("div", "lib-mcpfv", value));
        if (foot) x.append(foot);
        if (tip) x.title = tip;
        return x;
      };
      let delta = null;
      if (d.prev_calls) {
        const r = (d.calls - d.prev_calls) / d.prev_calls;
        delta = el("div", "lib-mcpff lib-mcpdelta", Math.abs(r) < 0.005 ? t("as before") : (r > 0 ? "↑ " : "↓ ") + pct(Math.abs(r)));
      }
      const rate = failedRate(d);
      figs.append(
        fig(t("Calls"), num(d.calls), delta, d.prev_calls ? t("{calls} the period before", { calls: callsText(d.prev_calls) }) : ""),
        fig(t("Failed"), d.calls ? pct(rate) : "—", d.failed ? el("div", "lib-mcpff", callsText(d.failed)) : null, "", d.failed ? "bad" : ""),
        fig(t("Median"), d.calls ? msText(d.p50) : "—", null, t("Half the calls took no longer than this")),
        fig("p95", d.calls ? msText(d.p95) : "—", null, t("95% of the calls took no longer than this")));

      const chart = el("div", "lib-mcpchart");
      const read = el("div", "lib-mcpread"), when = el("span", "lib-mcpwhen"), what = el("span", "lib-mcpwhat");
      read.append(when, what);
      const say = (i) => {
        const calls = i == null ? d.calls : d.series[i], failed = i == null ? d.failed : d.failed_series[i];
        when.textContent = i == null ? rangeName(d) : bucketName(d, i);
        what.replaceChildren(el("span", "", callsText(calls)), ...(failed ? [el("span", "bad", t("{n} failed", { n: num(failed) }))] : []));
      };
      say(null);
      const plot = el("div", "lib-mcpplot");
      plot.dataset.n = d.series.length;
      const max = Math.max(1, ...d.series);
      const top = el("div", "lib-mcpmax");
      top.append(el("span", "", num(max)));
      const half = el("div", "lib-mcpmid");
      plot.append(top, half);
      const bars = [];
      d.series.forEach((v, i) => {
        const col = el("div", "lib-mcpcol");
        const b = el("div", "lib-mcpbar" + (v ? "" : " nil"));
        if (v) {
          b.style.height = Math.max(2, (v / max) * 100) + "%";
          const f = d.failed_series[i] || 0;
          if (f) { const fb = el("div", "lib-mcpfail"); fb.style.height = Math.max(8, (f / v) * 100) + "%"; b.append(fb); }
        }
        col.append(b);
        col.setAttribute("aria-label", bucketName(d, i) + ": " + callsText(v));
        col.onpointerenter = () => say(i);
        plot.append(col);
        bars.push(b);
      });
      plot.onpointerleave = () => say(null);
      plot.setAttribute("role", "img");
      plot.setAttribute("aria-label", rangeName(d) + ": " + callsText(d.calls));
      const axis = el("div", "lib-mcpaxis");
      const n = d.starts.length;
      for (const i of [0, Math.floor((n - 1) / 2), n - 1]) axis.append(el("span", "", axisName(d, i)));
      chart.append(read, plot, axis);
      // a new period's bars rise from the line: a change of what is shown
      if (fresh && !calm()) {
        bars.forEach((b, i) => b.animate([{ transform: "scaleY(.3)", opacity: 0 }, { transform: "none", opacity: 1 }],
          { duration: 240, delay: Math.min(i, 12) * 12, easing: "cubic-bezier(.23, 1, .32, 1)", fill: "backwards" }));
      }
      card.append(figs, chart);
      return card;
    };

    // each server: its week in bars, calls, failed, median; a click opens
    // its tools, each with its last failure in full
    const servers = (d) => {
      const list = el("div", "list lib-list lib-mcplist");
      const hd = el("div", "lib-mcpcols");
      hd.append(el("span", "lib-mcpc-name"), el("span", "lib-mcpc-spark"), el("span", "lib-mcpc", t("Calls")), el("span", "lib-mcpc", t("Failed")), el("span", "lib-mcpc lib-mcpc-ms", t("Median")), el("span", "lib-mcpc lib-mcpc-ms", "p95"), el("span", "lib-mcpc-chev"));
      const out = el("div", "lib-mcpservers");
      out.append(hd, list);
      const cells = (x) => [
        el("span", "lib-mcpc", num(x.calls)),
        el("span", "lib-mcpc" + (x.failed ? " bad" : " quiet"), x.failed ? pct(failedRate(x)) : "—"),
        el("span", "lib-mcpc lib-mcpc-ms", msText(x.p50)),
        el("span", "lib-mcpc lib-mcpc-ms quiet", msText(x.p95)),
      ];
      for (const sv of d.servers) {
        const known = lib.servers.find((s) => s.name === sv.name);
        const row = el("button", "row lib-row lib-mcpsrv");
        row.type = "button";
        row.dataset.server = sv.name;
        const who = el("div", "who");
        who.append(el("div", "name mono", sv.name));
        const sub = el("div", "sub", (sv.tools.length === 1 ? t("1 tool") : t("{n} tools", { n: sv.tools.length })) + " · " + ago(sv.last));
        sub.title = stamp(sv.last);
        who.append(sub);
        const chev = el("span", "lib-mcpc-chev");
        chev.append(svg(CHEV_R, 11, 1.6));
        row.append(mark(known?.icon, known?.transport === "stdio" || !known ? GLYPH.cmd : GLYPH.web), who, spark(sv.series, sv.failed_series, 48, 16), ...cells(sv), chev);
        const tools = el("div", "lib-mcptools");
        for (const tl of sv.tools) {
          const tr = el("div", "row lib-row lib-mcptool");
          const tw = el("div", "who");
          tw.append(el("div", "name mono", tl.name));
          const tsub = el("div", "sub", ago(tl.last));
          tsub.title = stamp(tl.last);
          tw.append(tsub);
          if (tl.last_error) {
            const er = el("div", "lib-mcperr mono", tl.last_error);
            er.title = stamp(tl.last_error_at) + "\n" + tl.last_error;
            tw.append(er);
          }
          tr.append(tw, el("span", "lib-mcpc-spark"), ...cells(tl), el("span", "lib-mcpc-chev"));
          tools.append(tr);
        }
        const shut = !open.has(sv.name);
        tools.hidden = shut;
        row.setAttribute("aria-expanded", String(!shut));
        row.onclick = () => {
          const opening = !open.has(sv.name);
          if (opening) open.add(sv.name); else open.delete(sv.name);
          row.setAttribute("aria-expanded", String(opening));
          if (opening) { tools.hidden = false; sheet(tools, true); }
          else sheet(tools, false, () => { if (!open.has(sv.name)) { tools.hidden = true; for (const a of tools.getAnimations()) a.cancel(); } });
        };
        list.append(row, tools);
      }
      return out;
    };

    // what failed: a line a tool and message, the one failed last first,
    // with how many times; opened, the message in full and the last calls
    // that met it, each when, by whom and how long it took
    const failKey = (f) => f.server + "\n" + f.tool + "\n" + f.error;
    const failures = (d) => {
      const box = el("div", "lib-mcpfails");
      const list = el("div", "list lib-list lib-mcplist");
      const some = allFailures ? d.failures : d.failures.slice(0, 5);
      for (const f of some) {
        const key = failKey(f);
        const row = el("button", "row lib-row lib-mcpfailrow");
        row.type = "button";
        const who = el("div", "who");
        const nm = el("div", "name mono");
        nm.append(el("span", "lib-mcpsrvname", f.server + " › "), f.tool);
        who.append(nm, el("div", "lib-mcperr mono", f.error));
        const side = el("div", "lib-mcpwhenat");
        if (f.count > 1) side.append(el("span", "lib-mcpx", "×" + num(f.count)));
        side.append(el("span", "lib-mcpago", ago(f.t)));
        side.title = stamp(f.t);
        const chev = el("span", "lib-mcpc-chev");
        chev.append(svg(CHEV_R, 11, 1.6));
        row.append(glyph(GLYPH.warn, "lib-glyph lib-mcpbadic"), who, side, chev);
        const more = el("div", "lib-mcpfaildet");
        const full = el("pre", "lib-mcperrfull mono", f.error);
        const calls = el("div", "lib-mcpfailcalls");
        for (const c of f.calls) {
          const line = el("div", "lib-mcpfailcall");
          const at = el("span", "", ago(c.t));
          at.title = stamp(c.t);
          line.append(at, el("span", "quiet", agentName(c.agent)), el("span", "quiet lib-mcpms", msText(c.ms)));
          calls.append(line);
        }
        if (f.count > f.calls.length) calls.append(el("div", "lib-mcpfailcall quiet", t("{n} earlier", { n: num(f.count - f.calls.length) })));
        more.append(full, calls);
        const shut = !openFails.has(key);
        more.hidden = shut;
        row.setAttribute("aria-expanded", String(!shut));
        row.onclick = () => {
          const opening = !openFails.has(key);
          if (opening) openFails.add(key); else openFails.delete(key);
          row.setAttribute("aria-expanded", String(opening));
          if (opening) { more.hidden = false; sheet(more, true); }
          else sheet(more, false, () => { if (!openFails.has(key)) { more.hidden = true; for (const a of more.getAnimations()) a.cancel(); } });
        };
        list.append(row, more);
      }
      box.append(list);
      if (d.failures.length > 5) {
        const more = button(allFailures ? t("Show fewer") : t("Show all {n}", { n: d.failures.length }), "lib-mcpall", () => { allFailures = !allFailures; draw(shown); });
        box.append(more);
      }
      return box;
    };
    const agentName = (id) => (id ? lib.agents?.find((a) => a.id === id)?.name || id : t("Another app"));

    // who made the calls: each agent's share, as a bar under its count
    const agents = (d) => {
      const list = el("div", "list lib-list lib-mcplist");
      const max = Math.max(1, ...d.agents.map((a) => a.calls));
      for (const a of d.agents) {
        const ag = a.agent ? lib.agents?.find((x) => x.id === a.agent) : null;
        const row = el("div", "row lib-row lib-mcpagent");
        const who = el("div", "who");
        who.append(el("div", "name", agentName(a.agent)));
        const meter = el("div", "lib-mcpmeter");
        const fill = el("i");
        fill.style.width = (a.calls / max) * 100 + "%";
        meter.append(fill);
        who.append(meter);
        row.append(ag ? agentIcon(ag.icon) : glyph(a.agent ? GLYPH.person : GLYPH.web), who,
          el("span", "lib-mcpc", num(a.calls)), el("span", "lib-mcpc" + (a.failed ? " bad" : " quiet"), a.failed ? t("{n} failed", { n: num(a.failed) }) : "—"));
        list.append(row);
      }
      return list;
    };

    modal = { save: () => closeLibModal(true), dirty: () => false };
    openLib(ed);
    load();
  }

  // Connect to the hub (#2679): two tabs. Agents: every agent magpie looks
  // after, in three groups, each a switch of its own. Not connected
  // comes first, then connected, then the agents that keep each server's
  // own entry, with why. Over them is one line of how many go through
  // magpie, and in the bar a Connect all for the rest. With many agents,
  // the connected and the kept fold to one row each and a search narrows
  // them all. Other apps: the one address, and a row per app with what
  // adds it, by its install link (servers/hub-open, which the app
  // confirms) or by copying its entry. The agents are magpie's to
  // connect, never a command for the user to run; Cursor is among them
  // when it's here.
  let hubTab = "agents";
  const hubFold = { on: true, kept: true };
  function connectHub() {
    const url = hubURL();
    const json = (o) => JSON.stringify(o, null, 2);
    const served = () => lib.servers.filter(inHub);
    const ed = el("div", "editor lib-editor lib-hubsheet");
    const head = el("div", "ehead");
    head.append(hubMark(), el("b", "", t("Connect an app")));
    ed.append(head);
    const pane = el("div", "lib-hubpane");
    const bar = el("div", "bar");
    let busy = false, changed = false, q = "";
    const why = new Set();
    if (!hubAgents().length) hubTab = "apps";
    if (hubAgents().length) ed.append(segs([["agents", t("Agents")], ["apps", t("Other apps")]], hubTab, (k) => { hubTab = k; draw(); }));
    ed.append(pane, bar);

    // posts agents-all for some agents, on or off, and says what came of it
    const give = async (ids, on, b) => {
      if (busy) return;
      busy = true;
      for (const x of ed.querySelectorAll(".lib-hubpane button, .bar button")) x.disabled = true;
      b?.classList.add("busy");
      const mine = (a) => membersOf(a).some((id) => ids.includes(id));
      const named = hubAgents().filter(mine);
      try {
        take(await api("library/servers/agents-all", { agents: ids, on }));
        changed = true;
        const now = hubAgents().filter(mine);
        const failed = now.filter((a) => on ? a.hub !== "on" : a.hub === "on");
        if (failed.length) status(t("{agent} couldn't be connected", { agent: failed.map((a) => a.name).join(", ") }), "warn", 8000);
        else if (!on) status(t("{agent} no longer has the library's servers — restart it to read the change", { agent: named[0]?.name || "" }), "ok");
        else if (named.length === 1) status(t("{agent} is connected — restart it to use magpie's tools", { agent: named[0].name }), "ok");
        else status(t("{n} agents are connected — restart them to use magpie's tools", { n: named.length }), "ok");
        render();
      } catch (e) {
        status(e.message, "err", 6000);
      }
      busy = false;
      if (ed.isConnected) draw();
    };

    // an agent's row: a switch, or, kept, why in a word and in full
    const agentRow = (a) => {
      const st = a.hub || (a.noRemote ? (a.commandsOnly ? "commands" : "no-remote") : "");
      const row = el("div", "row lib-row lib-hubagent");
      row.dataset.agent = a.id;
      row.dataset.state = st || "none";
      if (a.members) row.dataset.members = a.members.join("\t");
      const who = el("div", "who");
      who.append(rowName(a));
      if (a.aside && st !== "no-remote" && st !== "commands") who.append(el("div", "sub", a.aside));
      row.append(agentIcon(a.icon), who);
      if (st === "on" || !st) {
        const sw = toggle(st === "on", t("{agent} through magpie", { agent: a.name }), (on) => give(membersOf(a), on, sw));
        if (!st && !served().length) { sw.disabled = true; sw.title = t("The library has no MCP servers yet"); }
        row.append(sw);
        return [row];
      }
      row.classList.add("lib-hubkept");
      row.append(el("span", "lib-hubtag", { "no-remote": t("Own entries"), commands: t("Own entries"), own: t("Has its own magpie"), taken: t("Name taken"), unreadable: t("The MCP config could not be read") }[st]));
      const open = why.has(a.id);
      const i = el("button", "lib-hubinfo");
      i.type = "button";
      i.setAttribute("aria-expanded", open ? "true" : "false");
      i.setAttribute("aria-label", t("Why"));
      i.title = t("Why");
      i.append(svg("M8 2.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11z M8 7.2v3.6 M8 5.2v.1", 14, 1.3));
      i.onclick = (e) => { e.stopPropagation(); open ? why.delete(a.id) : why.add(a.id); draw(); };
      row.append(i);
      if (!open) return [row];
      const p = el("p", "lib-hubwhy", {
        "no-remote": t("It keeps each server's own entry, so its servers stay when it leaves magpie's gateway"),
        commands: t("It runs only servers it starts as a command, so it keeps each server's own entry"),
        own: t("It has a server called magpie of its own, which magpie leaves as it is"),
        taken: t("A server in the library is called magpie: give it another name to connect"),
        unreadable: t("The MCP config could not be read"),
      }[st]);
      p.dataset.why = st;
      return [row, p];
    };
    // a group: its name and count, a fold when there are many, its rows
    const group = (key, title, list, many) => {
      if (!list.length) return [];
      const sec = el("div", "lib-hubgrp");
      sec.dataset.group = key;
      const h = el("div", "lib-hubsec");
      h.append(el("span", "", title), el("span", "lib-hubn", String(list.length)));
      const folds = many && key !== "off" && !q;
      const folded = folds && hubFold[key];
      if (folds) {
        const f = button(folded ? t("Show all") : t("Hide"), "lib-hubfold", () => { hubFold[key] = !hubFold[key]; draw(); });
        f.setAttribute("aria-expanded", folded ? "false" : "true");
        h.append(f);
      }
      const box = el("div", "list lib-list lib-hubagents");
      // one row for them all; those not chosen on the Agents page, that
      // don't use the library, one row for them
      const [near, far] = key === "off" && !q ? splitChosen(list, "hub", () => false) : [list, []];
      if (folded) box.append(foldedRow(list, () => { hubFold[key] = false; draw(); }));
      else box.append(...near.flatMap(agentRow), ...(far.length ? [foldedRow(far, () => { opened.add("hub"); draw(); }, t("Not set up"))] : []));
      sec.append(h, box);
      return [sec];
    };

    const drawAgents = () => {
      const all = hubAgents();
      const st = (a) => a.hub || (a.noRemote ? (a.commandsOnly ? "commands" : "no-remote") : "");
      const can = all.filter((a) => st(a) === "on" || !st(a));
      const on = can.filter((a) => st(a) === "on");
      const kept = all.filter((a) => !can.includes(a));
      const many = all.length > 8;
      // agents → magpie → servers, and the one line of where things stand
      const flow = el("div", "lib-hubflow");
      const route = el("div", "lib-hubroute");
      const ends = (items, more) => {
        const s = el("span", "lib-hubstack");
        s.append(...items);
        if (more > 0) s.append(el("span", "ic lib-hubmore", "+" + more));
        return s;
      };
      // magpie itself in the middle: the bird the sidebar shows, on a plain tile
      const node = el("span", "lib-hubnode");
      node.innerHTML = '<svg viewBox="0 0 44 44" width="22" height="22" aria-hidden="true"><use href="#bird"/></svg>';
      const srv = served();
      route.append(ends(on.slice(0, 3).map((a) => agentIcon(a.icon)), on.length - 3), el("span", "lib-hubwire"), node, el("span", "lib-hubwire"),
        ends(srv.slice(0, 3).map((s) => mark(s.icon, s.transport === "stdio" ? GLYPH.cmd : GLYPH.web)), srv.length - 3));
      flow.append(route);
      flow.append(el("p", "lib-hublead", !srv.length ? t("The library has no MCP servers yet")
        : can.length === 1 ? t(on.length ? "{agent} uses the library's servers through magpie" : "{agent} can use the library's servers through magpie", { agent: can[0].name })
        : t("{on} of {all} agents use the library's servers through magpie", { on: on.length, all: can.length })));
      const left = can.length - on.length;
      const sub = [left ? t("{n} more can use them", { n: left }) : t("Each server runs once, for all of them")];
      if (kept.length) sub.push(kept.length === 1 ? t("1 keeps each server's own entry") : t("{n} keep each server's own entry", { n: kept.length }));
      const direct = directNames();
      if (direct) sub.push(t("{name} is given to each agent directly", { name: direct }));
      // each part whole on its line, the dot kept with the part before it
      const line = el("p", "lib-hubsub");
      sub.forEach((x, i) => line.append(...(i ? [" "] : []), el("span", "", x + (i < sub.length - 1 ? "\u00a0·" : ""))));
      flow.append(line);
      const out = [flow];
      if (many) {
        const box = el("label", "lib-hubsearch");
        box.append(svg("M7 2.5a4.5 4.5 0 1 0 0 9 4.5 4.5 0 0 0 0-9z M10.3 10.3l3.2 3.2", 13, 1.5));
        const inp = el("input");
        inp.type = "search";
        inp.id = "lib-hubq";
        inp.placeholder = t("Find an agent");
        inp.setAttribute("aria-label", t("Find an agent"));
        inp.value = q;
        inp.oninput = () => { q = inp.value.trim(); draw(); };
        box.append(inp);
        out.push(box);
      }
      const m = (a) => !q || a.name.toLowerCase().includes(q.toLowerCase());
      const groups = [
        ...group("off", t("Not using the library"), can.filter((a) => !st(a) && m(a)), many),
        ...group("on", t("Using the library"), on.filter(m), many),
        ...group("kept", t("Keep each server's own entry"), kept.filter(m), many),
      ];
      out.push(...(groups.length ? groups : [el("p", "lib-hubnone", t("No agent called “{q}”", { q }))]));
      return out;
    };

    // any other app: the address, and a row per app with what adds it
    const drawApps = () => {
      const out = [el("p", "lib-hublead lib-hubapps", t("Any app that speaks MCP connects at this address"))];
      const addr = el("div", "lib-hubaddr");
      addr.append(el("code", "", url), copyBtn(url, t("Address")));
      out.push(addr, el("p", "lib-hubcap", t("From another computer, use the address magpie is reached at there, with a gateway key: Authorization: Bearer <key>. A key with a model, account or spend limit isn't given the servers that run as programs here.")));
      // the address that gives its tools on demand (gateway.HubOnDemandQuery;
      // Passings_z on X): which app connects isn't known, so the plain
      // address gives every tool, and an app that doesn't search its tools
      // itself asks for them on demand. Only while Tools on demand is on,
      // since with it off the query changes nothing
      if (!lib.hubAllTools && lib.hubOnDemandQuery) {
        const lazy = url + "?" + lib.hubOnDemandQuery;
        const addr2 = el("div", "lib-hubaddr lib-hubaddr-lazy");
        addr2.append(el("code", "", lazy), copyBtn(lazy, t("Address")));
        out.push(addr2, el("p", "lib-hubcap", t("For an app that doesn't search its tools itself: past {n} tools, it is given one that finds a tool and one that runs it.", { n: lib.hubOnDemandOver })));
      }
      const apps = [
        ...(mcpAgents().some((a) => a.id === "cursor") ? [] : [{ id: "cursor", icon: "cursor", name: "Cursor", link: true, where: t("Or add it to ~/.cursor/mcp.json"), text: json({ mcpServers: { magpie: { url } } }) }]),
        { id: "vscode", icon: "vscode", name: "VS Code", link: true, where: t("Or add it to .vscode/mcp.json, or to your user mcp.json"), text: json({ servers: { magpie: { type: "http", url } } }) },
        { id: "windsurf", icon: "windsurf", name: "Windsurf", where: t("Paste it into ~/.codeium/windsurf/mcp_config.json"), text: json({ mcpServers: { magpie: { serverUrl: url } } }) },
        { id: "json", icon: "generic", name: t("Other"), where: t("Cline, LM Studio and any app that takes MCP servers as JSON"), text: json({ mcpServers: { magpie: { type: "http", url } } }) },
      ];
      const sec = el("div", "lib-hubgrp");
      sec.append(el("div", "lib-hubsec", t("Add to an app")));
      const box = el("div", "list lib-list lib-hubappl");
      for (const a of apps) {
        const row = el("div", "row lib-row lib-hubapp");
        row.dataset.app = a.id;
        const who = el("div", "who");
        const link = a.link && !web;
        who.append(el("div", "name", a.name), el("div", "sub", link ? t("{app} asks you to confirm, then it's ready", { app: a.name }) : a.where));
        row.append(icon(a.icon), who);
        if (link) {
          const go = button(t("Add"), "lib-hubpill lib-hubadd", async () => {
            go.disabled = true;
            try {
              await api("library/servers/hub-open", { app: a.id });
              status(t("{app} asks you to confirm adding magpie", { app: a.name }));
            } catch (e) { status(e.message, "err"); }
            go.disabled = false;
          });
          go.title = t("Add to {app}", { app: a.name });
          row.append(go);
        }
        const cp = button(t("Copy entry"), "lib-hubpill lib-hubcopy", () => copy(a.text, a.name, cp, t("{app}'s entry copied", { app: a.name })));
        cp.title = a.text;
        if (link) cp.classList.add("quiet");
        row.append(cp);
        box.append(row);
      }
      sec.append(box);
      out.push(sec);
      return out;
    };

    const done = button(t("Done"), "", () => closeLibModal(true));
    const draw = () => {
      const top = pane.scrollTop;
      const focus = document.activeElement?.id === "lib-hubq";
      pane.replaceChildren(...(hubTab === "agents" ? drawAgents() : drawApps()));
      pane.scrollTop = top;
      if (focus) { const i = pane.querySelector("#lib-hubq"); i.focus(); i.setSelectionRange(i.value.length, i.value.length); }
      // the one primary action: Connect all while there are agents to connect
      // the agents shown: not those folded away
      const rest = hubTab === "agents" && served().length ? splitChosen(hubAgents().filter((a) => !a.hub && !a.noRemote), "hub", () => false)[0] : [];
      bar.replaceChildren(el("span", "grow lib-hubnote", changed ? t("Restart an agent for it to read the change") : ""), done);
      done.className = "text" + (rest.length ? "" : " primary");
      done.disabled = false;
      if (rest.length) {
        const all = button(t("Connect all"), "primary lib-huball", (e, b) => give(rest.flatMap(membersOf), true, b));
        all.title = rest.map((a) => a.name).join(", ");
        bar.append(all);
      }
    };
    draw();
    modal = { save: () => (bar.querySelector(".lib-huball") || done).click(), dirty: () => false };
    openLib(ed);
  }

  // a row's line under its name: the user's note when there is one, in
  // the place of what it would say (a skill's description, a server's
  // command), which its tooltip then gives after the note. A row keeps its
  // height either way
  function noteSub(note, sub, said) {
    if (!note) return sub;
    const n = el("div", "sub lib-subnote", note);
    n.title = said ? note + "\n\n" + said : note;
    return n;
  }

  // The installed skills' descriptions in the app's language (abouts.js,
  // GoldenLoaf12h on X). askAbouts asks for these skills' behind the page,
  // came: told when some came; aboutSub is a skill's line showing its
  // description, or its note (noteSub), with the original, and what
  // translated it, in the tooltip
  const askAbouts = (skills, came) => skillAbouts(skills.filter((s) => !s.missing).map((s) => s.description), came);
  function aboutSub(sub, s) {
    const about = s.description || "";
    return skillAboutPut(sub, about, (p, tr) => {
      if (!s.note) p.textContent = tr || about;
      p._said = [s.note, tr, about, tr && translateSaid()].filter(Boolean).join("\n\n");
      subTitle(p);
    });
  }
  const subTitle = (p) => { p.title = [p._use, p._said].filter(Boolean).join("\n\n"); };

  // When each of the Library's skills was last called up by an agent, and
  // whether it is in use now, at the start of its row's line
  // (CHENGJIAHEGOXIS on X, #12176). It is the line's data-used, drawn by
  // library.css: the line's text is the description's, put again when its
  // translation comes, and the row keeps its height. Read behind the page,
  // again every USE_POLL while the Skills tab is in sight, so a skill an
  // agent takes up lights its row by itself; a read that failed changes
  // nothing
  const USE_POLL = 5000;
  let skillUse = null, skillUseAsking = null; // { at, skills: name → { calls, ago, now } }
  function loadSkillUse() {
    if (skillUseAsking || skillUse && Date.now() - skillUse.at < USE_POLL - 500) return;
    skillUseAsking = api("sessions/library-skills")
      .then((v) => {
        if (!v?.skills) return;
        // a row flashes for a call made while the page was watched, not for
        // the first answer nor for what happened while it was out of sight
        const before = skillUse && Date.now() - skillUse.at < 3 * USE_POLL ? skillUse.skills : null;
        skillUse = { at: Date.now(), skills: v.skills };
        for (const p of page.querySelectorAll(".lib-skill > .who > .sub")) {
          paintSkillUse(p);
          const u = v.skills[p._skill];
          if (before && u?.now && u.calls > (before[p._skill]?.calls || 0)) flashUse(p._row);
        }
        for (const dot of page.querySelectorAll(".lib-livedot")) paintLiveDot(dot);
      })
      .catch(() => {})
      .finally(() => { skillUseAsking = null; });
  }
  function watchSkillUse() {
    if (!lib?.skills.length || !page || page.hidden || tab !== "skills" || document.hidden) return;
    loadSkillUse();
  }
  // its row lit at once and let go. The class is taken off again: a row the
  // list puts back while scrolling would play it once more
  function flashUse(row) {
    if (!row) return;
    row.classList.add("justused");
    setTimeout(() => row.classList.remove("justused"), 500);
  }
  // the dot on a folded heading, for the skills in use its rows would show
  function liveDot(skills) {
    const dot = el("i", "lib-livedot");
    dot.title = t("In use now");
    dot._skills = skills.map((s) => s.name);
    paintLiveDot(dot);
    return dot;
  }
  const paintLiveDot = (dot) => { dot.hidden = !dot._skills.some((n) => skillUse?.skills[n]?.now); };
  function paintSkillUse(p) {
    const u = p._skill && skillUse?.skills[p._skill];
    const drawn = u ? [u.calls, u.ago, !!u.now].join() : "";
    if (p._drawn === drawn) return; // as it is drawn already
    p._drawn = drawn;
    p._said ??= p.title;
    p._row?.classList.toggle("usenow", !!u?.now);
    // no description: its line is laid out as none until something is in it
    if (u && !p.firstChild) p.append(el("i"));
    p.classList.toggle("lib-usenow", !!u?.now);
    if (u) p.dataset.used = u.now ? t("In use now") : !u.ago ? t("Used today") : u.ago === 1 ? t("Used yesterday") : t("Used {n} days ago", { n: u.ago });
    else delete p.dataset.used;
    p._use = !u ? "" : (u.calls === 1 ? t("1 call in the last 30 days") : t("{n} calls in the last 30 days", { n: num(u.calls) }))
      + (u.now ? "\n" + t("A session that called it today is still going") : "");
    subTitle(p);
  }

  function serverRow(s, all) {
    const row = el("div", "row lib-row click lib-server" + (s.hidden ? " off" : ""));
    row.dataset.server = s.name;
    const who = el("div", "who");
    const nm = el("div", "name mono", s.name);
    if (s.signIn?.dead) nm.append(tag(t("Sign-in ran out"), "warn", t("Open it to sign in again")));
    else if (s.signIn?.signedIn) nm.append(tag(t("Signed in"), "lib-signed", t("The agents given it use magpie's sign-in")));
    // the server check (skillcheck.js): a tag when it has warnings; not
    // for magpie's own, nor a plugin's
    if (!s.plugin && !s.bridge && !picking) withCheck((c) => c.server.rowTag(s, lib, nm, () => editServer(s)));
    // kept to this computer: sync carries it nowhere (huhuy72219405 on X)
    // a plugin's tools say whose they are, where they are turned off too
    withPlugin(nm, s);
    if (s.plugin) nm.append(tag(t("Plugin"), "lib-local lib-plugin", t("{plugin}'s tools. Plugins can hide them from every agent, keeping the plugin; sync never carries them to your other computers", { plugin: s.plugin })));
    else if (s.local) nm.append(tag(t("Not synced"), "lib-local", s.bridge ? bridgedWhy() : t("Sync never carries it to your other computers")));
    // through the hub or each agent's own entry (#4382), said on every
    // row while the hub is on and turned from there (MetalHqa on X)
    if (lib.mcpHub && !agentless() && !picking) nm.append(routeTag(s));
    // its status beside the name, not in it: the name is still the name
    who.classList.add("lib-srvwho");
    who.append(nm, healthEl(s.name));
    const sub = el("div", "sub mono", serverLine(s));
    sub.title = serverLine(s);
    who.append(noteSub(s.note, sub, serverLine(s)), ...(s.bridge ? [twinsEl(s.name)] : []));
    // its calls this week, where magpie sees them; a click shows them.
    // The tools its status opens are a line of their own under the row,
    // the row's width (KwenSiu on X: in the name's column they took about
    // half of it, beside nothing)
    row.append(mark(s.icon, s.transport === "stdio" ? GLYPH.cmd : GLYPH.web), who, toolsEl(s.name), ...(picking ? [] : [callsEl(s), testServerEl(s.name)]), ...removeAct(() => confirmRemoveServer(s)),
      // no agent to give it to: other apps reach it through the router.
      // One kept to this computer isn't offered to another's agents.
      ...(agentless() && !all.length ? [] : [agentChips(withGone(s.local ? all.filter((a) => !a.elsewhere) : all, s.agents, "mcp"), s.agents, chipsChange("servers/agents", s.name, "servers", (x) => serverRow(x, all)), { problems: s.problems, blocked: sseBlocked(s), all: true })]),
      ...serverSwitch(s));
    if (picking) return pickRow(row, s.name);
    // a line of its own under the row, not in the name's column (tao0194)
    if (s.name === "magpie-browser" && !s.agents?.length) row.append(browserAsk(row));
    row.onclick = (e) => { if (!(lib.servers.length > 1 && mcpAgents().length && modPick(e, "servers", s.name))) editServer(s); };
    row.title = t("Edit {name}", { name: s.name });
    // a right-click reconnects it, whatever its status shows
    row.oncontextmenu = (e) => {
      if (e.target.closest("input, textarea, .lib-tools")) return;
      e.preventDefault();
      e.stopPropagation();
      const again = agentMenu?.anchor === row;
      closeAgentMenu();
      closeProtoMenu();
      if (again) return;
      openRowMenu(row, [{ name: t("Reconnect server"), literal: true, icon: GLYPH.reconnect, tip: t("Connect to it anew and list its tools again. Agents get the new list without restarting magpie."), run: () => reconnectServer(s.name) }], { x: e.clientX, y: e.clientY });
    };
    return row;
  }

  // A Remote magpie's router lists its servers' tools as <server>__<tool>,
  // and the hub's servers synced here keep their names: the router gives
  // an agent the Library's own and leaves the remote's copy out (twinTool
  // in bridge_mcp.go; starballl on X: every hub tool twice). The router's
  // row names those it leaves out, once its tools are known. A tool of
  // magpie's own that can only say how to set it up (the view's `dead`)
  // is the exception: through the router, the router's copy is given in
  // its place (deadOwn), unless the user turned it off there (#9478).
  const routerPrefix = (n) => n.replace(/[^A-Za-z0-9_-]+/g, "-") + "__";
  function twinsOf(name) {
    const s = lib.servers.find((x) => x.name === name), tools = toolList(name);
    const out = { twins: [], through: [] };
    if (!s?.bridge || !lib.mcpHub || s.hub === "direct" || s.hidden || !tools.length) return out;
    for (const o of lib.servers) {
      if (o.bridge || o.hidden || !(o.agents || []).some((a) => (s.agents || []).includes(a))) continue;
      const p = routerPrefix(o.name), mine = tools.filter((tl) => tl.name.startsWith(p)).map((tl) => tl.name.slice(p.length));
      const dead = o.hub === "direct" ? [] : (o.dead || []).filter((d) => mine.includes(d) && !toolsOffOf(o.name).includes(d));
      if (mine.some((n) => !dead.includes(n))) out.twins.push(o.name);
      out.through.push(...dead);
    }
    return out;
  }
  function twinsEl(name) {
    const box = el("div", "sub lib-twins");
    box.dataset.server = name;
    paintTwins(box);
    return box;
  }
  function paintTwins(box) {
    const name = box.dataset.server, { twins, through } = twinsOf(name);
    box.hidden = !twins.length && !through.length;
    // a line each: what is left out, and what comes through it instead
    box.replaceChildren(...[twins.length ? t("Agents get {servers} from this Library, not again through {name}", { servers: twins.join(", "), name }) : "",
      through.length ? t("Agents get {tools} through {name}, as this Library's own can only explain the setup", { tools: through.join(", "), name }) : ""].filter(Boolean).map((x) => el("div", "", x)));
    box.title = box.hidden ? "" : through.length ? t("{name} lists the same servers, run on the other magpie. Its copies are left out, and given while this Library's own can't list its tools, or for a tool of magpie's own that can only say how to set it up", { name })
      : t("{name} lists the same servers, run on the other magpie. Its copies are left out, and given only while this Library's own can't list its tools", { name });
  }

  // Whether a server goes through the MCP router, on its row: a click
  // turns it the other way, as the editor's switch does, and the agents
  // are written again at once (ServerHub). Kept direct, it is the tag the
  // row had before (.lib-direct).
  function routeTag(s) {
    const on = s.hub !== "direct";
    const b = el("button", "lib-tag lib-route" + (on ? " on" : " lib-direct"), on ? t("Through the router") : t("Not through the router"));
    b.type = "button";
    b.setAttribute("role", "switch");
    b.setAttribute("aria-checked", on ? "true" : "false");
    b.title = on ? t("The agents reach it through the MCP router. Click to give each agent its own entry for it") : t("Each agent is given its own entry for it, as with the MCP router off");
    b.onclick = (e) => {
      e.stopPropagation();
      change("servers/router", { name: s.name, on: !on },
        on ? t("{name} is given to each agent directly", { name: s.name }) : t("{name} goes through the MCP router", { name: s.name }));
    };
    return b;
  }

  // A server off for everyone, or on again as it was (swang20201 on X:
  // an installed server could only be removed). Off, no agent, project or
  // app at the router's address has it, and it keeps its settings, env
  // and sign-in; on, the agents it had get it back. While picking, the
  // bar is the one acting, as with Remove.
  function serverSwitch(s) {
    if (picking) return [];
    const on = !s.hidden;
    return [toggle(on, t("Turn {name} on or off", { name: s.name }), (v) => change("servers/on", { name: s.name, on: v },
      v ? t("{name} is on again", { name: s.name }) : t("{name} is off; its settings are kept", { name: s.name })))];
  }

  // Magpie Browser connected and given to no agent: it is added opt-in, so
  // until an agent is ticked the router offers it to none, and an agent
  // asked to use the browser reached for something else (AppleScript).
  // Once the extension connects, its row asks which agents may use it,
  // each a button that clicks that agent's chip in the row; the first one
  // taken, it says nothing more. Read again every few seconds while the
  // row is shown, so connecting the extension shows it without a reload.
  let browserSeen = null; // { at, link } — the last read of the extension's state, shared by redrawn rows
  function browserLink() {
    if (browserSeen && Date.now() - browserSeen.at < 2500) return browserSeen.link;
    const link = api("library/browser").then((b) => !!b?.connected, () => false);
    browserSeen = { at: Date.now(), link };
    return link;
  }
  function browserAsk(row) {
    const ask = el("div", "lib-browserask");
    ask.hidden = true;
    ask.onclick = (e) => e.stopPropagation();
    const draw = () => {
      const chips = [...row.querySelectorAll(":scope > .lib-agents > .lib-ag[data-agent]")].filter((c) => !cannot(c) && !c.classList.contains("gone"));
      const picks = el("div", "lib-browserask-picks");
      for (const c of chips) {
        const b = button("", "lib-browserask-pick", () => { c.click(); ask.remove(); });
        b.dataset.agent = c.dataset.agent;
        b.append(agentIcon(agentOf(c.dataset.agent)?.icon), el("span", "", nameOf(c.dataset.agent)));
        picks.append(b);
      }
      ask.replaceChildren(el("span", "lib-browserask-dot"), el("span", "lib-browserask-q", t("Connected to your browser. Which agents may use it? They act in your tabs, signed in as you are.")), picks);
    };
    const look = async () => {
      if (!ask.isConnected && ask.dataset.drawn) return;
      ask.dataset.drawn = "1";
      const on = await browserLink();
      if (on && ask.hidden) draw();
      ask.hidden = !on;
      row.classList.toggle("lib-asking", on);
      setTimeout(look, 3000);
    };
    requestAnimationFrame(look);
    return ask;
  }

  // A server's or a hook's own Remove on its row, as a skill's has (#2364,
  // szoxidy: a server turned off for every agent stayed in the list, its
  // only Remove inside the editor its row opens). It asks first in the
  // page, naming the one it takes and what goes with it. While picking,
  // the bar's Remove is the one, and the row keeps the room it had.
  function removeAct(run) {
    if (picking) return [];
    const acts = el("div", "lib-rowacts");
    const rm = button("", "lib-icon danger lib-rm", run);
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove");
    acts.append(rm);
    return [acts];
  }
  function confirmRemoveOne(kind, name, title, lines) {
    const ed = el("div", "editor lib-editor lib-rmone");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", title));
    ed.append(head);
    for (const l of lines) if (l) ed.append(el("p", "lib-confirm", l));
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => {
      go.disabled = true;
      if (await change(kind + "/remove", { name }, t("{name} removed", { name }))) closeLibModal(true);
      else go.disabled = false;
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }
  const takenFromOne = (x) => x.agents?.length
    ? t("It is taken out of the library and out of {agents}.", { agents: x.agents.map(nameOf).join(", ") })
    : t("It is taken out of the library; no agent has it.");
  function confirmRemoveServer(s) {
    const projects = (lib.projects || []).filter((p) => p.servers?.[s.name]?.length).length;
    confirmRemoveOne("servers", s.name, t("Remove the MCP server {name}?", { name: s.name }), [
      takenFromOne(s),
      projects && t("It is taken out of the {n} projects magpie placed it in too.", { n: projects }),
      s.signIn?.signedIn && t("magpie's sign-in to it is forgotten too."),
      t("Servers your agents have that aren't in the library stay as they are."),
    ]);
  }
  function confirmRemoveEnv(v) {
    confirmRemoveOne("env", v.name, t("Remove the variable {name}?", { name: v.name }), [
      takenFromOne(v),
      t("Variables your agents have that aren't in the library stay as they are, and so does one you changed in an agent's file."),
    ]);
  }
  function confirmRemoveHook(h) {
    confirmRemoveOne("hooks", h.name, t("Remove the hook {name}?", { name: h.name }), [
      takenFromOne(h),
      t("Hooks your agents have that aren't in the library stay as they are, and so does one you changed in an agent's file."),
    ]);
  }

  // Whether a server works, as magpie found by connecting to it: started
  // (or reached) and asked for its tools. Its row shows it as a dot and a
  // few words, the whole reason in its tooltip; a click checks it again.
  // A server that listed its tools shows them instead, by name and what
  // each says it does (nf1qaz2w on Discord), with Check again under them.
  const health = new Map(); // name → { key: the server as checked, h: what was found, null while checking, asked: when }
  const FAIL_POLL = 20000; // how often the page asks again about a server not working (retryFailed)
  const toolsOpen = new Set(); // the servers whose tools are shown
  const toolsAt = new Map(); // where the reader scrolled each one's list, for the next drawing of it
  // a command is started where its agents run, this computer or a WSL
  // distro (mcp_check_wsl.go): agents moved between them is a check anew,
  // and so is the router taking it or leaving it to the agents, which
  // start it in their project and the router in home (inProject)
  const healthKey = (s) => JSON.stringify([s.transport, s.command, s.args, s.env, s.url, s.headers, s.signIn,
    s.transport === "stdio" ? [...new Set((s.agents || []).map((a) => a.split("@wsl:")[1] || ""))].sort() : null,
    s.transport === "stdio" && !!lib.mcpHub && s.hub !== "direct"]);
  const toolList = (name) => { const h = health.get(name)?.h; return h?.state === "ok" ? h.toolList || [] : []; };
  // whether an agent the page shows gets the server, here or in a project
  // magpie keeps whose folder is there. The library keeps every agent it
  // gave a server to, those the page leaves out too: one hidden on the
  // Agents page, one no longer installed, one with no MCP of its own. A
  // server on only for those has every chip off, and isn't started for
  // them on its own (#1597, xiaozhu1337: ida-pro-mcp and windbg-mcp were)
  const inUse = (s) => {
    const shown = new Set(mcpAgents().map((a) => a.id)), inProjects = new Set(projectMCPAgents().map((a) => a.id));
    return (s.agents || []).some((id) => shown.has(id))
      || (lib.projects || []).some((p) => !p.missing && (p.servers?.[s.name] || []).some((id) => inProjects.has(id)));
  };
  // whether the library has it on for anyone at all, shown here or not
  const onAnywhere = (s) => !!s.agents?.length || (lib.projects || []).some((p) => p.servers?.[s.name]?.length);
  // a click checks a server again, or for the first time one in no use;
  // not while it is being checked
  function recheck(name, look) {
    const s = lib.servers.find((x) => x.name === name), e = health.get(name);
    if (s && (!e || e.h)) checkHealth([s], true, look);
  }
  // Explicit Test button on each MCP server row and Test all in the
  // "In the library" header (#10802); health text stays clickable as before.
  let testingAllServers = false;
  function paintTest(x) {
    const boxes = typeof x === "string" ? (page?.querySelectorAll(`.lib-test[data-server="${CSS.escape(x)}"]`) || []) : [x];
    for (const b of boxes) {
      const name = b.dataset.server, e = health.get(name);
      const busy = !!e && !e.h;
      b.textContent = busy ? t("Testing…") : t("Test");
      b.disabled = busy;
      b.title = t("Test the MCP server {name}", { name });
    }
  }
  function testServerEl(name) {
    const b = button(t("Test"), "lib-test", () => recheck(name, !!health.get(name)?.h?.canLook));
    b.type = "button";
    b.dataset.server = name;
    paintTest(b);
    return b;
  }
  function paintTestAll(node) {
    const b = node || page?.querySelector(".lib-serverhead .lib-testall");
    if (!b) return;
    b.textContent = testingAllServers ? t("Testing…") : t("Test all");
    b.disabled = testingAllServers;
    b.classList.toggle("busy", testingAllServers);
  }
  async function testAllServers() {
    if (testingAllServers || !lib?.servers?.length) return;
    const list = lib.servers.filter((s) => { const e = health.get(s.name); return !e || e.h; });
    if (!list.length) return;
    testingAllServers = true;
    paintTestAll();
    try { await checkHealth(list, true, false); }
    finally { testingAllServers = false; paintTestAll(); }
  }
  function testAllBtn() {
    const b = button(t("Test all"), "lib-updall lib-testall", () => testAllServers());
    b.type = "button";
    b.title = t("Test every MCP server in the library");
    paintTestAll(b);
    return b;
  }
  // Reconnect: the server connected to anew where magpie holds it (the
  // router, Codex's sessions), its tools listed again and given to the
  // agents, then checked as a click checks it. Why its tools couldn't be
  // listed there is said, beside what the check found.
  function reconnectServer(name) {
    const s = lib.servers.find((x) => x.name === name), e = health.get(name);
    if (!s || (e && !e.h)) return;
    checkHealth([s], true, false, false, () => api("library/mcp/reconnect", { name }).then((r) => {
      if (r.error) status(r.error, "err");
      else if (r.servers?.[name]?.state === "ok") status(t("{name} reconnected", { name }), "ok", 1500);
      return r;
    }));
  }
  function healthEl(name) {
    const b = el("button", "lib-health");
    b.type = "button";
    b.dataset.server = name;
    b.onclick = (e) => {
      e.stopPropagation(); // the row opens the editor
      // a server that asks for a sign-in is signed in to from its status
      // (the owner: a click on "needs sign-in" signs in)
      const s = lib.servers.find((x) => x.name === name);
      if (mcpSigning?.name === name && mcpSigning.id) return editServer(s); // under way: its dialog has Cancel
      if (canSignIn(s)) return signInFromRow(s);
      // the agents sign in to it themselves: a click looks for their
      // sign-ins in the keychain too, which macOS may ask about first
      if (!toolList(name).length) return recheck(name, !!health.get(name)?.h?.canLook);
      if (toolsOpen.has(name)) toolsOpen.delete(name); else toolsOpen.add(name);
      toolsAt.delete(name);
      paintHealth(name);
    };
    paintHealth(b);
    return b;
  }
  // toolsEl is the list a server's status opens: filled by paintHealth
  function toolsEl(name) {
    const box = el("div", "lib-tools");
    box.dataset.server = name;
    box.hidden = true;
    box.onclick = (e) => e.stopPropagation(); // reading or selecting it opens no editor
    paintTools(box);
    return box;
  }
  function paintTools(box) {
    const name = box.dataset.server, list = toolList(name);
    // while it is checked again the list stays as it was, so nothing under
    // the click moves until the answer comes
    if (health.get(name) && !health.get(name).h && !box.hidden) return;
    box.hidden = !(toolsOpen.has(name) && list.length);
    if (box.hidden) return box.replaceChildren();
    // a field being typed in, drawn anew here, keeps the caret, as render's
    const typing = box.contains(document.activeElement) && document.activeElement.dataset.lib ? document.activeElement : null;
    const caret = typing && [typing.selectionStart, typing.selectionEnd];
    const ul = el("ul", "lib-toollist");
    ul.onscroll = () => toolsAt.set(name, ul.scrollTop);
    const off = toolsOffOf(name), pinned = toolsPinnedOf(name), pins = pinActs(name);
    for (const tl of list) {
      const li = el("li", "lib-tool" + (off.includes(tl.name) ? " off" : ""));
      const txt = el("div", "lib-tooltxt");
      const top = el("div", "lib-tooltop");
      top.append(el("span", "lib-toolname mono", tl.name));
      txt.append(top);
      if (tl.description) txt.append(el("span", "lib-tooldesc", tl.description));
      li.append(txt);
      const on = pinned.includes(tl.name);
      if (pins || on) li.append(toolPin(name, tl.name, on));
      li.append(toolSwitch(name, tl.name, !off.includes(tl.name)));
      toolArgs(li, top, name, tl);
      ul.append(li);
    }
    const parts = [ul];
    // the agents given it that can't leave out a single tool get them all,
    // which is said here rather than shown as off for them too
    const cant = (lib.servers.find((s) => s.name === name)?.agents || []).map(agentOf).filter((a) => a && a.mcp && !a.toolsOff);
    if (cant.length) parts.push(el("p", "lib-toolcant", t("{agents} can't turn off single tools: they get every tool of the server.", { agents: cant.map((a) => a.name).join(", ") })));
    const foot = el("div", "lib-toolfoot");
    const h = health.get(name).h;
    if (h.tools > list.length) foot.append(el("span", "note", t("{n} more not shown", { n: h.tools - list.length })));
    // Reconnect, not only a check: the router's own connection is made
    // anew and its list given to the agents (zhao_jiaxi_3261 on X: a
    // server's new tools reached them only on a restart)
    const again = button(t("Reconnect server"), "", () => reconnectServer(name));
    again.title = t("Connect to it anew and list its tools again. Agents get the new list without restarting magpie.");
    foot.append(el("span", "grow"), again);
    parts.push(foot);
    const at = toolsAt.get(name), back = () => { if (at) ul.scrollTop = at; };
    box.replaceChildren(...parts);
    if (box.isConnected) back(); else fits.push(back);
    const field = typing && box.querySelector(`[data-lib="${CSS.escape(typing.dataset.lib)}"]`);
    if (field) { field.focus(NO_SCROLL); field.setSelectionRange(...caret); }
  }
  // Each tool has a switch (nf1qaz2w on Discord): one turned off is left
  // out by the agents given the server that can leave out a single tool.
  // A click flips its own switch at once and nothing else on the page, so
  // the list doesn't move under it; quick clicks are sent as one.
  const toolsSending = new Map(); // server → { want: the tools off, as last clicked }
  const toolsOffOf = (name) => toolsSending.get(name)?.want || lib.servers.find((s) => s.name === name)?.disabledTools || [];
  function toolSwitch(name, tool, on) {
    const s = toggle(on, t("{tool} on", { tool }), () => {});
    s.dataset.tool = tool;
    s.onclick = (e) => {
      e.stopPropagation();
      const now = s.getAttribute("aria-checked") !== "true";
      s.classList.toggle("on", now);
      s.setAttribute("aria-checked", String(now));
      s.closest("li")?.classList.toggle("off", !now);
      const cur = toolsOffOf(name);
      setToolsOff(name, now ? cur.filter((x) => x !== tool) : [...new Set([...cur, tool])].sort());
    };
    return s;
  }
  const setToolsOff = (name, want) => sendTools(toolsSending, "library/servers/tools", name, want, (box) => {
    // the switches go back to what the library has
    const off = toolsOffOf(name);
    for (const s of box.querySelectorAll(".lib-switch[data-tool]")) {
      const on = !off.includes(s.dataset.tool);
      s.classList.toggle("on", on);
      s.setAttribute("aria-checked", String(on));
      s.closest("li")?.classList.toggle("off", !on);
    }
  });
  // sendTools saves name's list of tools want, held in sending until it is
  // answered: a click meanwhile only changes what is sent next. On an error
  // back paints each open list as the library has it.
  async function sendTools(sending, route, name, want, back) {
    const w = sending.get(name);
    if (w) { w.want = want; return; }
    const me = { want };
    sending.set(name, me);
    let sent = null, v = null;
    try {
      while (!sent || sent.join("\n") !== me.want.join("\n")) {
        sent = me.want;
        v = await api(route, { name, names: sent });
      }
      sending.delete(name);
      take(v);
      report(v, t("Tools of {name} saved", { name }));
    } catch (e) {
      sending.delete(name);
      status(e.message, "err");
      for (const box of page.querySelectorAll(`.lib-tools[data-server="${CSS.escape(name)}"]`)) back(box);
    }
  }
  // A tool can be pinned (nuzar_0 on X): the model is always given it whole,
  // where the router or the agent would have it searched for first. The pin
  // shows where it does something: a server in the router, or Pi's own
  // entry, and on a tool already pinned, to take it off.
  const toolsPinning = new Map(); // server → { want: the tools pinned, as last clicked }
  const toolsPinnedOf = (name) => toolsPinning.get(name)?.want || lib.servers.find((s) => s.name === name)?.shownTools || [];
  const pinActs = (name) => {
    const s = lib.servers.find((x) => x.name === name);
    return !!s && (!!lib.mcpHub && inHub(s) || (s.agents || []).some((id) => /^pi([@#]|$)/.test(id)));
  };
  function paintPin(b, on) {
    b.classList.toggle("on", on);
    b.setAttribute("aria-pressed", String(on));
    b.title = on ? t("Always given to the model. Click to let it be searched for again.") : t("Always give this tool to the model, without a search first");
  }
  function toolPin(name, tool, on) {
    const b = el("button", "lib-toolpin");
    b.type = "button";
    b.dataset.tool = tool;
    b.setAttribute("aria-label", t("Always give {tool} to the model", { tool }));
    b.append(svg(PIN, 13, 1.4));
    paintPin(b, on);
    b.onclick = (e) => {
      e.stopPropagation();
      const now = b.getAttribute("aria-pressed") !== "true";
      paintPin(b, now);
      const cur = toolsPinnedOf(name);
      sendTools(toolsPinning, "library/servers/tools-shown", name, now ? [...new Set([...cur, tool])].sort() : cur.filter((x) => x !== tool), (box) => {
        const pinned = toolsPinnedOf(name);
        for (const p of box.querySelectorAll(".lib-toolpin")) paintPin(p, pinned.includes(p.dataset.tool));
      });
    };
    return b;
  }
  // A tool's arguments can have defaults (rigentei on X): what a call
  // leaves out is filled in with them where it goes through magpie. They
  // are folded under the tool, whose name has the names of those set beside
  // it, never the values: one may be private. A field saves when it is
  // left, one at a time, and nothing else on the page is drawn anew for it.
  const argsOpen = new Set(); // the tools whose arguments are shown, by argKey
  const argsTyped = new Map(); // a field's text not saved yet, by argKey
  const argsSending = new Map(); // a tool's argKey → { argument: the JSON sent and not answered yet, "" for none }
  const argKey = (...of) => JSON.stringify(of);
  function defaultsOf(name, tool) {
    const d = { ...lib.servers.find((s) => s.name === name)?.toolDefaults?.[tool] };
    for (const [arg, v] of Object.entries(argsSending.get(argKey(name, tool)) || {})) if (v) d[arg] = JSON.parse(v); else delete d[arg];
    return d;
  }
  // why a default isn't filled in, as the gateway judges it too
  // (tooldefaults.Args.Problem)
  const isA = (v, type) => v === null ? type === "null" : Array.isArray(v) ? type === "array" : type === "integer" ? Number.isInteger(v) : typeof v === type;
  const argTakes = (a, v) => !a.types?.length || a.types.some((x) => isA(v, x));
  function argProblem(takes, arg, v) {
    const a = takes.args?.find((x) => x.name === arg), j = JSON.stringify(v);
    if (!a) return takes.open ? "" : t("The tool no longer has this argument, so it isn't filled in.");
    return argTakes(a, v) && (!a.enum?.length || a.enum.some((x) => JSON.stringify(x) === j)) ? "" : t("The tool doesn't take this value, so it isn't filled in.");
  }
  // A field's text as the JSON to save: a string is typed bare, and what
  // reads as another kind the tool takes is that ("" is none). What doesn't
  // fit is saved as typed and said to be wrong, never changed behind the
  // reader. argShown is the text that gives a value back.
  function argJSON(text, a) {
    if (!text) return "";
    const string = a.types?.includes("string");
    if (!string || a.types.length > 1) try { if (argTakes(a, JSON.parse(text)) || !string) return text.trim(); } catch {}
    return JSON.stringify(text);
  }
  function argShown(v, a) {
    if (v === undefined) return "";
    const j = JSON.stringify(v);
    return typeof v === "string" && argJSON(v, a) === j ? v : j;
  }
  function toolArgs(li, top, name, tl) {
    const takes = tl.takes || {}, key = argKey(name, tl.name);
    const b = el("button", "lib-toolargs"), box = el("div", "lib-argbox");
    b.type = "button";
    b.onclick = (e) => {
      e.stopPropagation();
      if (argsOpen.has(key)) argsOpen.delete(key); else argsOpen.add(key);
      li.paintArgs();
    };
    let rows = null;
    li.paintArgs = () => {
      const d = defaultsOf(name, tl.name), open = argsOpen.has(key), names = el("span", "mono"), wrong = [];
      const why = Object.fromEntries(Object.keys(d).map((arg) => [arg, argProblem(takes, arg, d[arg])]));
      // one not filled in first, where a narrow window doesn't cut it off
      const set = Object.keys(d).sort((a, b) => !why[a] - !why[b] || (a < b ? -1 : 1));
      for (const arg of set) {
        const p = why[arg];
        if (p) wrong.push(arg + ": " + p);
        if (names.firstChild) names.append(", ");
        names.append(el("span", p ? "bad" : "", arg));
      }
      b.hidden = !set.length && !takes.args?.length;
      b.title = [t("Default arguments"), ...wrong].join("\n");
      b.setAttribute("aria-expanded", String(open));
      b.setAttribute("aria-label", [t("Default arguments"), set.join(", "), ...wrong].filter(Boolean).join(" "));
      b.replaceChildren(...(set.length ? [names] : []));
      box.hidden = !open || b.hidden;
      if (box.hidden) { rows = null; box.replaceChildren(); return; }
      if (!rows) {
        const listed = takes.args || [];
        rows = [...listed, ...set.filter((arg) => !listed.some((a) => a.name === arg)).map((arg) => ({ name: arg, gone: !takes.open }))].map((a) => argRow(name, tl.name, a, takes));
        const head = el("p", "lib-arghead", t("Default arguments"));
        head.title = t("Filled in when a call leaves them out");
        box.append(head, ...rows);
        const past = lib.servers.find((s) => s.name === name)?.past || [];
        if (past.length) box.append(el("p", "lib-argpast", t("Not filled in for {agents}: connected to this server directly.", { agents: past.map(nameOf).join(", ") })));
      }
      for (const r of rows) r.paint(d);
    };
    top.append(b);
    li.append(box);
    li.paintArgs();
  }
  function argRow(name, tool, a, takes) {
    const row = el("div", "lib-arg"), key = argKey(name, tool, a.name), bad = el("span", "lib-argbad");
    const values = (a.enum?.length ? a.enum : a.types?.length && a.types.every((x) => x === "boolean" || x === "null") ? [true, false] : []).filter((v) => v !== null);
    // what a call has with nothing set here, said so it isn't read as set
    const unset = a.default !== undefined && a.default !== null ? t("Tool default: {value}", { value: argShown(a.default, a) }) : "";
    let ctl, show;
    if (a.gone) {
      // nothing to set any more, only to take away
      ctl = el("div", "lib-arggone");
      const v = el("span", "mono"), rm = button("", "lib-icon", () => saveDefault(name, tool, a.name, ""));
      rm.append(svg(GLYPH.trash, 13, 1.4));
      rm.title = t("Remove");
      rm.setAttribute("aria-label", t("Remove") + " " + a.name);
      ctl.append(v, rm);
      show = (d) => { row.hidden = !(a.name in d); v.textContent = v.title = argShown(d[a.name], a); };
    } else if (values.length) {
      let cur;
      const said = (v) => typeof v === "string" ? v : JSON.stringify(v);
      ctl = menuButton("", "lib-argpick", () => {
        openProtoMenu(ctl, [{ v: "", name: unset || t("Not set"), literalName: true, note: "" }, ...values.map((v) => ({ v: JSON.stringify(v), name: said(v), literalName: true, note: "" }))],
          cur === undefined ? "" : JSON.stringify(cur), (v) => saveDefault(name, tool, a.name, v), a.name);
        // the argument's name as the tool has it, though it be a word magpie translates
        [...document.querySelectorAll(".proto-menu .pm-head")].at(-1).textContent = a.name;
      });
      menuOpener(ctl);
      show = (d) => {
        cur = d[a.name];
        ctl.firstChild.textContent = cur === undefined ? unset || t("Not set") : said(cur);
        ctl.classList.toggle("set", cur !== undefined);
        ctl.setAttribute("aria-label", a.name + " " + ctl.firstChild.textContent);
      };
    } else {
      ctl = el("input", "words lib-argin mono");
      ctl.type = "text";
      ctl.spellcheck = false;
      ctl.autocomplete = "off";
      ctl.setAttribute("autocapitalize", "off");
      ctl.setAttribute("aria-label", a.name);
      ctl.dataset.lib = "arg:" + key;
      const like = a.types?.includes("string") ? "" : a.types?.includes("array") ? '["a", "b"]' : a.types?.includes("object") ? '{"a": 1}' : "";
      ctl.placeholder = unset || (like ? t("e.g. {value}", { value: like }) : t("Not set"));
      ctl.title = unset;
      ctl.oninput = () => argsTyped.set(key, ctl.value);
      ctl.onkeydown = (e) => {
        e.stopPropagation();
        if (e.isComposing || e.keyCode === 229) return;
        if (e.key === "Escape") { argsTyped.delete(key); ctl.value = argShown(defaultsOf(name, tool)[a.name], a); }
        if (e.key === "Escape" || e.key === "Enter") { e.preventDefault(); ctl.blur(); }
      };
      // the page drawn anew takes the field away under the reader and gives
      // it back: that isn't leaving it
      ctl.onblur = () => setTimeout(() => {
        const drawn = !ctl.isConnected && page.querySelector(`[data-lib="${CSS.escape(ctl.dataset.lib)}"]`);
        if (!argsTyped.has(key) || drawn) return;
        const text = argsTyped.get(key), json = argJSON(text, a), was = defaultsOf(name, tool)[a.name];
        if (json ? JSON.stringify(JSON.parse(json)) === JSON.stringify(was) : was === undefined) argsTyped.delete(key);
        else saveDefault(name, tool, a.name, json, text);
      });
      show = (d) => {
        const text = argsTyped.has(key) ? argsTyped.get(key) : argShown(d[a.name], a);
        if (ctl.value !== text) ctl.value = text;
      };
    }
    row.append(el("span", "lib-argname mono", a.name), ctl, bad);
    row.paint = (d) => {
      show(d);
      bad.textContent = a.name in d ? argProblem(takes, a.name, d[a.name]) : "";
      bad.hidden = !bad.textContent;
    };
    return row;
  }
  let argsSaved = Promise.resolve(); // each save waits for the one before
  function saveDefault(name, tool, arg, json, text) {
    const key = argKey(name, tool), field = argKey(name, tool, arg), paint = () => {
      for (const li of page.querySelectorAll(`.lib-tools[data-server="${CSS.escape(name)}"] .lib-tool`)) li.paintArgs();
    };
    argsSending.set(key, { ...argsSending.get(key), [arg]: json });
    paint();
    argsSaved = argsSaved.then(async () => {
      let v = null, failed = "";
      try { v = await api("library/servers/tool-default", { name, tool, arg, value: json }); } catch (e) { failed = e.message; }
      const sending = argsSending.get(key);
      if (sending?.[arg] === json) { delete sending[arg]; if (!Object.keys(sending).length) argsSending.delete(key); }
      if (v) {
        // typed on since, it is saved when the field is left
        if (argsTyped.get(field) === text) argsTyped.delete(field);
        take(v);
        report(v, t("Tools of {name} saved", { name }));
      } else status(failed, "err");
      paint();
    });
  }
  // quiet asks again about servers shown as not working, which keep what
  // they show until the answer comes, and are painted only if it differs
  async function checkHealth(list, fresh, look, quiet, ask) {
    if (!list.length) return;
    const keys = new Map(list.map((s) => [s.name, healthKey(s)]));
    const was = new Map(), asked = Date.now();
    for (const [name, key] of keys) {
      if (quiet) { const e = health.get(name); was.set(name, JSON.stringify(e.h)); e.asking = true; e.asked = asked; continue; }
      health.set(name, { key, h: null, asked });
      paintHealth(name);
    }
    let got = {}, failed = null;
    try { got = (await (ask ? ask() : api("library/mcp/check", { names: [...keys.keys()], fresh: !!fresh, look: !!look }))).servers || {}; } catch (e) { failed = e.message; }
    let signIns = false;
    for (const [name, key] of keys) {
      // a server changed while it was checked has been asked for again
      if (health.get(name)?.key !== key) continue;
      if (quiet) {
        const e = health.get(name);
        if (!e.asking) continue; // a click's check meanwhile
        e.asking = false;
        // a quiet ask that failed leaves the row as it was
        if (!got[name] || JSON.stringify(got[name]) === was.get(name)) continue;
      }
      const h = got[name] || (failed ? { state: "error", why: "request", detail: failed } : null);
      // the check found magpie's sign-in run out (the server refused even
      // a renewed token): the row's tag says so, not "Signed in" beside
      // "needs sign-in" (新v学员 on Discord)
      const s = lib.servers.find((x) => x.name === name);
      if (h?.signIn && s && (!!h.signIn.signedIn !== !!s.signIn?.signedIn || !!h.signIn.dead !== !!s.signIn?.dead)) {
        s.signIn = h.signIn;
        health.set(name, { key: healthKey(s), h, asked });
        signIns = true;
        continue;
      }
      if (h) health.set(name, { key, h, asked }); else health.delete(name);
      paintHealth(name);
    }
    if (signIns) render();
  }
  // A server shown as not working is asked about again (李飞 on Discord: a
  // local server another app starts after magpie stayed "connection
  // refused" while every call through the router worked): at once when the
  // page or its MCP tab is opened, and while it is open, quietly, the
  // gateway deciding whether the failure's wait is over or the router
  // reached it since (failRetry, forgetFailed in mcp_check.go). One that
  // didn't answer in time isn't kept by the gateway, so only opening asks
  // it again.
  function retryFailed(fresh, since) {
    if (!lib || !page || page.hidden || tab !== "mcp" || document.hidden) return;
    const list = lib.servers.filter((s) => {
      const e = health.get(s.name);
      return e?.h?.state === "error" && !e.asking && e.key === healthKey(s) && (fresh || e.h.why !== "timeout") && Date.now() - (e.asked || 0) >= since;
    });
    if (list.length) checkHealth(list, fresh, false, true);
  }
  function healthWords(h, s) {
    const more = (x) => (h.detail ? x + "\n" + h.detail : x);
    const count = (n) => (n === 1 ? t("1 tool") : t("{n} tools", { n }));
    // it exits in home and lists its tools in a project folder, where an
    // agent starts it (fff-mcp, math_milian on Discord): fine for agents
    // that start it themselves, not those magpie runs it for, in home
    if (h.state === "ok" && h.project) return [count(h.tools), more(t("It started in a project folder and listed its tools, as an agent starts it there. It exits when started in your home folder"))];
    // it speaks only MCP 2026-07-28 on, which magpie speaks to it; an
    // agent given it directly connects with its own client
    if (h.state === "ok" && h.stateless) {
      const tip = lib.mcpHub
        ? t("It speaks only MCP {v}. The agents given it directly connect with their own clients, which may not speak it yet: turn on Through the MCP router in its editor, and magpie speaks it for them", { v: h.stateless })
        : t("It speaks only MCP {v}. The agents given it connect with their own clients, which may not speak it yet: turn on the MCP router, and magpie speaks it for them", { v: h.stateless });
      return [count(h.tools) + " · MCP " + h.stateless, tip];
    }
    if (h.state === "ok") return [count(h.tools), t("It started and listed its tools")];
    // an agent signed in to it on its own (Claude Code's /mcp, in WSL too)
    // uses it, though magpie's check, without that sign-in, was asked for
    // one: the row says who, not "needs sign-in" (CyberCaius on Discord)
    if (h.state === "auth" && h.agentSignIn?.length) {
      const names = h.agentSignIn.map(nameOf);
      const text = t("signed in in {agent}", { agent: names[0] }) + (names.length > 1 ? " +" + (names.length - 1) : "");
      // kept out of the router: each agent connects with its own sign-in
      if (h.why === "own") return [text, t("{agents}: signed in to it on its own, and uses it. magpie's check doesn't have that sign-in, so it can't list the tools", { agents: names.join(", ") })];
      return [text, t("{agents}: signed in to it on its own, and uses it. magpie's check doesn't have that sign-in, so it can't list the tools: open it to sign in once in magpie too", { agents: names.join(", ") })];
    }
    // each agent given it connects to it and signs in itself, which
    // magpie's check, with no sign-in, can't stand for (qingnianxiaozhe on
    // X: Figma signed in to in Claude Code, Codex and agy said "needs
    // sign-in")
    if (h.state === "auth" && h.why === "own") {
      const tip = t("The agents given it connect to it themselves, each with its own sign-in, which magpie can't see. Its check, without one, was asked to sign in");
      return [t("agents sign in"), h.looked ? tip + "\n" + t("No sign-in of Claude Code's or Codex's to it is in the keychain") : tip];
    }
    if (h.state === "auth") {
      const why = h.oauth
        ? (s?.transport === "http" ? t("The server asks for a sign-in — open it to sign in once in magpie") : t("The server asks for a sign-in"))
        : t("The server refused magpie (HTTP {code}) — a key in its headers may be missing or wrong", { code: h.code || 401 });
      return [t("needs sign-in"), h.detail ? why + "\n" + h.detail : why];
    }
    switch (h.why) {
      case "home": return [t("won't start in home"), more(t("It exits when started in your home folder, where magpie runs it for the agents given it, and works in a project folder. Turn off Through the MCP router in its editor, so each agent starts it in its own project"))];
      // Chrome DevTools' or Playwright's server in magpie's container: its
      // tools are listed, and each fails for want of a Chrome
      case "nobrowser": return [t("no Chrome here"), t("It lists its {n} tools, but they drive a Chrome it starts itself, and there is none where magpie runs. Magpie Browser, in the Library, uses your own Chrome instead; or start it with {opt} at a Chrome it can reach", { n: h.tools, opt: h.detail })];
      case "notfound": return [t("can't start: {cmd} not found", { cmd: h.detail }), t("Can't start it: there is no {cmd} on the PATH magpie has", { cmd: h.detail })];
      case "start": return [t("can't start"), more(t("Can't start it"))];
      case "exited": return [h.code ? t("exited ({code})", { code: h.code }) : t("exited"), more(h.code ? t("It exited with code {code} before listing its tools", { code: h.code }) : t("It exited before listing its tools"))];
      // which step went unanswered, and for how long (#1467): a slow server
      // lists its tools long after it initialized
      case "timeout": {
        const n = Math.round((h.waited || 0) / 1000);
        if (!h.step) return [t("no answer"), more(t("No answer in {n} seconds", { n }))];
        return [t("no answer to {step}", { step: h.step }), more(t("No answer to {step} in {n} seconds", { step: h.step, n }))];
      }
      case "http": return ["HTTP " + h.code, t("The server answered {status}", { status: h.detail })];
      case "refused": return [t("connection refused"), more(t("Nothing is listening at that address"))];
      case "unreachable": return [t("can't reach"), more(t("Can't reach the server"))];
      case "protocol": return [t("bad reply"), more(t("It answered, but not as an MCP server does"))];
      // it takes only MCP versions with no initialize (2026-07-28 on,
      // #6137): the router can't open it; an agent's own client can
      case "version": return [t("needs MCP {v}", { v: h.detail }), t("It speaks only MCP {v}, which the MCP router doesn't speak yet. Turn off Through the MCP router in its editor, so each agent connects to it itself", { v: h.detail })];
      // the same, given to each agent directly: their own clients connect
      case "version-direct": return [t("MCP {v}", { v: h.detail }), t("magpie can't check it: it speaks only MCP {v}, which magpie doesn't speak yet. The agents given it connect to it themselves", { v: h.detail })];
      // a renewal the server rate-limited (429): still signed in, and
      // renewed once the server's wait is over (#7451)
      case "ratelimited": return [t("renewal rate-limited"), more(t("The server is limiting how often magpie renews its sign-in. It stays signed in, and magpie renews it once the wait is over"))];
      // a renewal whose token endpoint answered 5xx or couldn't be reached
      // (#7915): still signed in, backed off and retried
      case "renewal-unavailable": return [t("renewal failed, retrying"), more(t("The sign-in is kept. Renewal will be tried again after a wait"))];
      // a ${NAME} magpie's own environment hasn't; an agent started from a
      // shell that has it still gets it
      case "novar": return [t("{names} not set", { names: h.detail }), t("magpie can't check it: {names} isn't set where magpie runs. An agent started where it is set still gets it", { names: h.detail })];
      // the agents given it run in a WSL distro that isn't running, which
      // a check doesn't start: nothing is known of the server
      case "wsldown": return [t("WSL {distro} not running", { distro: h.detail }), t("magpie can't check it: the agents given it run in WSL {distro}, which isn't running, and a check doesn't start it", { distro: h.detail })];
      default: return [t("couldn't check"), more(t("magpie couldn't check it"))];
    }
  }
  // paintHealth fills a row's status in place, by the button or the
  // server's name, so a check ending moves nothing on the page
  function paintHealth(x) {
    // the hub's count of tools follows each check
    const stats = page.querySelector(".lib-hubstats");
    if (stats) stats.textContent = stats.title = hubStats();
    page.querySelectorAll(".lib-twins").forEach(paintTwins);
    const boxes = typeof x === "string" ? page.querySelectorAll(`.lib-health[data-server="${CSS.escape(x)}"]`) : [x];
    for (const b of boxes) {
      const e = health.get(b.dataset.server);
      b.removeAttribute("aria-expanded");
      if (!e) {
        // one in no use waits for a click (#1597); one in use is about
        // to be checked
        const s = lib.servers.find((x) => x.name === b.dataset.server);
        b.hidden = !s || inUse(s);
        b.className = "lib-health idle";
        b.replaceChildren(el("span", "", t("not checked")));
        b.title = t(s && onAnywhere(s) ? "No agent shown here has it on, so it isn't checked on its own" : "No agent has it, so it isn't checked on its own") + "\n" + t("Click to check it");
        continue;
      }
      b.hidden = false;
      const sg = mcpSigning?.name === b.dataset.server ? mcpSigning : null;
      if (sg && (sg.state === "starting" || sg.state === "waiting")) {
        b.className = "lib-health auth";
        b.replaceChildren(el("span", "", sg.state === "starting" ? t("Opening the sign-in…") : t("Finish signing in in your browser…")));
        b.title = t("Click to see the sign-in");
        continue;
      }
      if (!e.h) {
        b.className = "lib-health checking";
        b.replaceChildren(el("span", "", t("checking…")));
        b.title = t("Connecting to it to list its tools");
        continue;
      }
      let [text, tip] = healthWords(e.h, lib.servers.find((s) => s.name === b.dataset.server));
      // a command agents in WSL start is checked where they run: the tip
      // says where, and a failure which place it was (loong on Discord)
      const places = (e.h.checked || []).map((p) => (p ? "WSL " + p : "Windows"));
      if (places.length && e.h.state === "ok") tip += "\n" + t("Checked in: {places}", { places: places.join(", ") });
      else if (places.length) {
        text += " · " + places[places.length - 1];
        tip += "\n" + t("Failed in: {place}", { place: places[places.length - 1] });
      }
      // a check magpie couldn't make for want of a variable only the
      // agent's own launch sets says nothing of the server, so it isn't
      // painted as broken (#2308, ASD-max: Codex's host-only codex_app,
      // whose pipe Codex itself hands it)
      b.className = "lib-health " + (e.h.state === "ok" || e.h.agentSignIn?.length ? "ok" : e.h.why === "own" ? "unknown" : e.h.state === "auth" || e.h.why === "ratelimited" || e.h.why === "renewal-unavailable" ? "auth" : e.h.why === "novar" || e.h.why === "wsldown" || e.h.why === "version-direct" ? "unknown" : "err");
      b.replaceChildren(el("span", "", text));
      if (toolList(b.dataset.server).length) {
        const open = toolsOpen.has(b.dataset.server);
        b.classList.add("has-list");
        b.setAttribute("aria-expanded", String(open));
        b.title = tip + "\n" + (open ? t("Click to hide them") : t("Click to see them"));
      } else b.title = tip + "\n" + (canSignIn(lib.servers.find((s) => s.name === b.dataset.server)) ? t("Click to sign in") : e.h.canLook ? t("Click to look for their sign-ins in the keychain too (macOS may ask first)") : t("Click to check again"));
    }
    const name = typeof x === "string" ? x : x.dataset.server;
    paintTest(name);
    for (const box of page.querySelectorAll(`.lib-tools[data-server="${CSS.escape(name)}"]`)) paintTools(box);
  }

  // magpie's sign-in to a remote server (#615): signed in once here, and
  // every agent given the server reaches it through magpie, with it
  let mcpSigning = null; // { name, id, state, error } while one is under way
  let signDraw = null; // the open dialog's sign-in box, drawn as a sign-in moves
  function signMoved(name) {
    if (signDraw && !signDraw.box.isConnected) signDraw = null;
    signDraw?.draw();
    if (name) paintHealth(name);
  }
  // one the row's status signs in to: a remote server that asked for a
  // sign-in, unless an agent's own sign-in already uses it
  function canSignIn(s) {
    const h = s && health.get(s.name)?.h;
    return !!h && s.transport === "http" && h.state === "auth" && !!h.oauth && !h.agentSignIn?.length && h.why !== "own";
  }
  // a sign-in from a row's status, as the dialog's Sign in starts one; the
  // dialog opens when the user has something to do there: the browser
  // didn't open (the link to open by hand) or the sign-in failed
  async function signInFromRow(s) {
    const name = s.name;
    mcpSigning = { name, state: "starting" };
    signMoved(name);
    try {
      const st = await api("library/mcp-signin", { name });
      if (mcpSigning?.name !== name || mcpSigning.id) return; // canceled
      if (web && st.url && !st.linkOnly) api("open", { url: st.url }).catch(() => {});
      mcpSigning = { ...st, name };
      signMoved(name);
      if (st.openError || st.linkOnly) editServer(s);
      followSignIn(st.id, name);
    } catch (e) {
      if (mcpSigning?.name !== name) return;
      mcpSigning = { name, state: "failed", error: t(e.message) };
      // made direct when it admits only the apps it lists (refusedAt)
      await api("library").then(take, () => {});
      if (mcpSigning?.name !== name) return;
      signMoved(name);
      editServer(lib.servers.find((x) => x.name === name) || s);
    }
  }
  // followed with the dialog closed too, for the row to say it's signed in
  async function followSignIn(id, name) {
    while (mcpSigning?.id === id) {
      await new Promise((r) => setTimeout(r, 800));
      let st;
      try { st = await api("library/mcp-signin/" + id); } catch { continue; }
      if (mcpSigning?.id !== id) return;
      if (st.state === "waiting") continue;
      if (st.state === "done") {
        mcpSigning = null;
        await api("library").then(take, () => {});
        status(t("Signed in to {name} — the agents given it use magpie's sign-in", { name }), "ok");
        render();
      } else mcpSigning = st.state === "canceled" ? null : { ...st, name };
      signMoved(name);
      return;
    }
  }
  // name is the server as saved ("" for one being added); ready saves what
  // the editor shows when it isn't that (a URL changed to the one that
  // signs in, as Exa's ?login) and gives the name it's saved as, for the
  // sign-in to be to the server the form shows. ready.saves says it would
  // save, and the button then says so; box.redraw draws it again as the
  // form changes
  function signInBox(name, ready) {
    const box = el("div", "lib-signin");
    const draw = () => {
      box.replaceChildren();
      const cur = lib.servers.find((x) => x.name === name)?.signIn || {};
      const sg = mcpSigning?.name === name ? mcpSigning : null;
      const line = el("div", "lib-signin-line");
      if (sg && (sg.state === "starting" || sg.state === "waiting")) {
        line.append(el("span", "note", sg.state === "starting" ? t("Opening the sign-in…") : t("Finish signing in in your browser…")),
          button(t("Cancel"), "", async () => {
            if (sg.id) await api("library/mcp-signin/" + sg.id + "/cancel", {}).catch(() => {});
            mcpSigning = null;
            draw();
            signMoved(name);
          }));
      } else if (cur.accounts?.length > 1) {
        // several sign-ins: the one in use is what every agent is given
        box.append(acctList(cur.accounts.map((a) => ({ id: a.id, name: a.label || t("Account {n}", { n: cur.accounts.indexOf(a) + 1 }), on: a.active, bad: a.dead })), "signin", name, draw));
        line.append(addSign(), el("span", "grow"), button(t("Sign out"), "", signOut));
      } else if (cur.signedIn && !cur.dead) {
        line.append(tag(t("Signed in"), "lib-signed"), el("span", "note", t("The agents given it use magpie's sign-in")), el("span", "grow"), name ? addSign() : "", button(t("Sign out"), "", signOut));
      } else {
        if (cur.dead) line.append(tag(t("Sign-in ran out"), "warn"));
        line.append(button(ready?.saves?.() ? t("Save and sign in") : cur.dead ? t("Sign in again") : t("Sign in"), "action", () => start()));
      }
      box.append(line);
      // the browser didn't start (#2043): the page to open by hand, rather
      // than waiting on one that never opened until the sign-in times out;
      // or the user keeps sign-in pages to a browser of their own
      // (settings.SignInLinkOnly): the link to copy there, or open here
      if (sg?.state === "waiting" && (sg.openError || sg.linkOnly) && sg.url) {
        box.append(sg.linkOnly
          ? el("div", "note", t("magpie didn't open the sign-in page, as set in Settings. Copy the link below into the browser you sign in with."))
          : el("div", "lib-signin-err", t("magpie couldn't open your browser: {error}. Open the sign-in link below in a browser yourself.", { error: sg.openError })));
        const link = el("div", "lib-signin-link");
        const u = el("code", "", sg.url);
        u.title = sg.url;
        const cp = copyBtn(sg.url, t("Sign-in link"));
        cp.title = t("Copy link");
        link.append(u, cp);
        if (sg.linkOnly) link.append(button(t("Open in browser"), "", () => browse(sg.url)));
        box.append(link);
      }
      // a browser that can't reach magpie's loopback callback (magpie on a
      // server or in Docker, the page open on another machine) ends on a
      // page that won't load: its whole address, pasted, carries the code
      // to finish the sign-in (@OoopsHh on X)
      if (sg?.state === "waiting" && sg.pasteCallback) {
        box.append(el("div", "note", t("If the page the browser ends on won't load (magpie runs on a server or in Docker), copy its whole address and paste it here.")));
        const form = el("form", "lib-signin-callback");
        const u = field2(sg.cbURL || "", t("Callback URL"), () => {});
        u.classList.add("mono");
        u.setAttribute("aria-label", t("Callback URL"));
        u.autocomplete = "off";
        u.disabled = !!sg.cbBusy;
        const finish = async (e) => {
          if (e) { e.preventDefault(); e.stopPropagation(); }
          const val = (sg.cbURL || "").trim();
          if (!val || sg.cbBusy || mcpSigning !== sg) return;
          sg.cbBusy = true;
          sg.cbErr = "";
          draw();
          try {
            await api("library/mcp-signin/" + sg.id + "/callback", { url: val });
            // followSignIn sees the sign-in done and finishes the box
          } catch (err) {
            if (mcpSigning !== sg) return;
            sg.cbBusy = false;
            sg.cbErr = t(err.message);
            draw();
          }
        };
        const go = button(t("Finish sign-in"), "action", finish);
        go.type = "submit";
        if (sg.cbBusy) saving(go, t("Signing in…"));
        go.disabled = !(sg.cbURL || "").trim() || !!sg.cbBusy;
        u.oninput = () => { sg.cbURL = u.value; go.disabled = !u.value.trim() || !!sg.cbBusy; };
        u.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Enter") finish(e); };
        form.onsubmit = finish;
        form.append(u, go);
        box.append(form);
        if (sg.cbErr) box.append(el("div", "lib-signin-err", sg.cbErr));
      }
      if (sg?.state === "failed") box.append(el("div", "lib-signin-err", sg.error));
    };
    // another sign-in to the server, called what the reader types
    let adding = false;
    function addSign() {
      if (!adding) return button(t("＋ Add account"), "lib-addacct", () => { adding = true; draw(); box.querySelector(".lib-acct-new input")?.focus(); });
      const f = el("span", "lib-acct-new");
      const i = field2("", t("Name"), () => {});
      i.maxLength = 60;
      const go = () => { adding = false; start(i.value.trim()); };
      i.addEventListener("keydown", (e) => { if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); e.stopPropagation(); go(); } });
      f.append(i, button(t("Sign in"), "action", go), button(t("Cancel"), "", () => { adding = false; draw(); }));
      return f;
    }
    async function start(label) {
      const was = name;
      mcpSigning = { name, state: "starting" };
      draw();
      try {
        if (ready) {
          const saved = await ready();
          // canceled while it was saved
          if (mcpSigning?.name !== was || mcpSigning.id) return;
          name = saved;
          mcpSigning = { name, state: "starting" };
        }
        const st = await api("library/mcp-signin", typeof label === "string" ? { name, add: true, label } : { name });
        if (web && st.url && !st.linkOnly) api("open", { url: st.url }).catch(() => {});
        mcpSigning = { ...st, name };
        draw();
        followSignIn(st.id, name);
      } catch (e) {
        if (!mcpSigning) return; // canceled
        // magpie's words in the reader's language, where it has them
        mcpSigning = { name, state: "failed", error: t(e.message) };
        draw();
        // a server that admits only the apps it lists is made direct
        // (refusedAt, #1619): the rows, and the form's Save, take it
        await api("library").then(take, () => {});
        render();
        ready?.failed?.(e.message);
      }
    }
    async function signOut() {
      try {
        take(await api("library/mcp-signout", { name }));
        status(t("Signed out of {name} — the agents are given the server's own address again", { name }), "ok");
        render();
        draw();
      } catch (e) { status(e.message, "err", 6000); }
    }
    box.redraw = draw;
    signDraw = { box, draw };
    draw();
    return box;
  }

  // the accounts of a server, one in use (Elorynth on X): a click on a row
  // puts it in use, in place; every agent given the server follows. kind is
  // "signin" for magpie's OAuth sign-ins, "header" for sets of headers
  function acctList(rows, kind, name, redraw) {
    const list = el("div", "lib-accts");
    list.setAttribute("role", "radiogroup");
    const call = async (op, id) => {
      try {
        take(await api("library/mcp-account", { name, kind, op, id }));
        render();
        redraw();
      } catch (e) { status(e.message, "err", 6000); }
    };
    for (const r of rows) {
      const row = el("div", "lib-acct" + (r.on ? " on" : ""));
      const pick = el("button", "lib-acct-pick");
      pick.setAttribute("role", "radio");
      pick.setAttribute("aria-checked", r.on ? "true" : "false");
      pick.append(el("span", "lib-acct-dot"), el("span", "lib-acct-name", r.name));
      if (r.bad) pick.append(tag(t("Sign-in ran out"), "warn"));
      pick.onclick = (e) => { e.stopPropagation(); if (!r.on) call("use", r.id); };
      row.append(pick);
      if (r.id !== "") {
        const x = button("", "lib-x", () => call("remove", r.id));
        x.append(svg("M4.5 4.5l7 7M11.5 4.5l-7 7", 11, 1.6));
        x.title = t("Remove");
        row.append(x);
      }
      list.append(row);
    }
    return list;
  }
  // Authorization headers a server can be asked with, besides its own
  function headerAccounts(name) {
    const box = el("div", "lib-hdr-accts");
    let adding = false;
    const draw = () => {
      box.replaceChildren();
      const s = lib.servers.find((x) => x.name === name);
      if (!s) return;
      const l = s.accounts || [];
      if (l.length) {
        box.append(acctList([{ id: "", name: t("Default"), on: !s.account }, ...l.map((a) => ({ id: a.id, name: a.name, on: a.id === s.account }))], "header", name, draw));
      }
      if (!adding) {
        box.append(button(t("＋ Add account"), "lib-addacct", () => { adding = true; draw(); box.querySelector(".lib-acct-form input")?.focus(); }));
        return;
      }
      const form = el("div", "lib-acct-form");
      let label = "", headers = { Authorization: "" };
      const add = async () => {
        try {
          take(await api("library/mcp-account", { name, kind: "header", op: "add", label, headers }));
          adding = false;
          render();
          draw();
        } catch (e) { status(e.message, "err", 6000); }
      };
      const n = field2("", t("Name"), (v) => { label = v; });
      n.maxLength = 60;
      form.append(n, pairs(headers, "Authorization", "Bearer …", (v) => { headers = v; }),
        el("div", "lib-acct-act"), );
      form.lastChild.append(button(t("Add"), "action", add), button(t("Cancel"), "", () => { adding = false; draw(); }));
      box.append(form);
    };
    box.redraw = draw;
    draw();
    return box;
  }

  // A few agents' names and the rest counted, for a found row's tag: a
  // server that differs in a dozen agents named them all, and the tag
  // took the row's width from its name and its Bring in (Hank on
  // Discord). Its title names them all.
  function fewNames(ids) {
    const names = ids.map(nameOf);
    return names.length > 3 ? t("{first} and {n} more", { first: names.slice(0, 2).join(", "), n: names.length - 2 }) : names.join(", ");
  }

  function foundServerRow(f) {
    const s = f.server;
    const row = el("div", "row lib-row lib-foundserver");
    const who = el("div", "who");
    const nm = el("div", "name mono", s.name);
    withCheck((c) => c.foundServers.rowTag(s.name, lib, nm, () => openFoundCheck(s.name, [{ key: s.name, line: serverLine(s), remove: () => confirmRemoveFoundServer(f) }], "foundServers")));
    who.append(nm);
    const sub = el("div", "sub mono", serverLine(s));
    sub.title = serverLine(s);
    who.append(sub);
    const have = el("div", "lib-have");
    haveIcons(have, s.agents, "sameMCP", { make: icon });
    row.append(mark(f.icon, s.transport === "stdio" ? GLYPH.cmd : GLYPH.web), who, have);
    if (f.others?.length) row.append(tag(t("differs in {agents}", { agents: fewNames(f.others) }), "warn", t("{agents} has another server by this name; bringing this one in leaves that one as it is", { agents: f.others.map(nameOf).join(", ") })));
    const b = button(t("Bring in"), "action", (e, b) => bringInMenu(b, "servers", [f]));
    b.title = t("Keeps it in the library: {agents} go on having it, and you can give it to the others", { agents: s.agents.map(nameOf).join(", ") });
    // gone from the agents' own MCP settings without bringing it in first
    // (#1618), as a skill of their own is (#1303)
    const rm = button("", "lib-icon danger", () => confirmRemoveFoundServer(f));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove");
    if (pickFound === "servers") return foundPickRow(row, s.name);
    row.append(b, rm);
    row.onclick = (e) => { if (foundServersShown().length > 1 && mcpAgents().length) modPick(e, "servers", s.name, true); };
    return row;
  }

  // the servers of the agents' own that are theirs to bring in: one the
  // agent's app puts there itself (Codex's node_repl) is left as it is
  function foundServersShown() { return agentless() ? [] : lib.foundServers.filter((f) => !f.own); }

  function confirmRemoveFoundServer(f) {
    const s = f.server;
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name}?", { name: s.name })));
    ed.append(head);
    const agents = s.agents.map(nameOf).filter(Boolean);
    ed.append(el("p", "lib-confirm", t("It is taken out of the MCP settings of {agents}. Each file is copied to magpie's backups before it changes.", { agents: agents.join(", ") })));
    if (f.others?.length) ed.append(el("p", "lib-confirm", t("{agents} has another server by this name; that one stays.", { agents: f.others.map(nameOf).join(", ") })));
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => { if (await change("servers/remove-found", { name: s.name }, t("{name} removed", { name: s.name }))) closeLibModal(true); });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // A command line split the way a shell would, quotes and all.
  function words(s) {
    const out = [];
    let cur = "", q = "", any = false;
    for (let i = 0; i < s.length; i++) {
      const c = s[i];
      if (q) {
        // on Windows "" in quotes is one ", as quote() writes it
        if (c === q && WIN_LINE && q === '"' && s[i + 1] === '"') cur += s[++i];
        else if (c === q) q = "";
        else if (c === "\\" && q === '"' && !WIN_LINE && i + 1 < s.length) cur += s[++i];
        else cur += c;
      } else if (c === "'" || c === '"') { q = c; any = true; }
      else if (c === "\\" && !WIN_LINE && i + 1 < s.length) { cur += s[++i]; any = true; }
      else if (/\s/.test(c)) { if (cur || any) out.push(cur); cur = ""; any = false; }
      else cur += c;
    }
    if (cur || any) out.push(cur);
    return out;
  }

  // The servers in JSON the user pasted: a README's {"mcpServers": {...}},
  // one server's entry, or VS Code's {"servers": {...}}.
  // Remove commas before a closing bracket only when they are outside a JSON
  // string, so a value such as "x,]" keeps its literal comma
  const closer = /\s*[}\]]/y;
  function jsonWithoutTrailingCommas(text) {
    let out = "", string = false, escape = false;
    for (let i = 0; i < text.length; i++) {
      const c = text[i];
      if (string) {
        out += c;
        if (escape) escape = false;
        else if (c === "\\") escape = true;
        else if (c === '"') string = false;
        continue;
      }
      if (c === '"') { string = true; out += c; continue; }
      // looked at where it stands, not on a copy of the rest: a long paste
      // has many commas
      if (c === ",") { closer.lastIndex = i + 1; if (closer.test(text)) continue; }
      out += c;
    }
    return out;
  }

  function serversIn(text) {
    let v;
    const source = text.trim();
    try { v = JSON.parse(source); } catch {
      try { v = JSON.parse(jsonWithoutTrailingCommas(source)); } catch {
        try { v = JSON.parse("{" + jsonWithoutTrailingCommas(source).replace(/,\s*$/, "") + "}"); } catch { return null; }
      }
    }
    if (!v || typeof v !== "object") return null;
    const map = v.mcpServers || v.servers || v.mcp || v.context_servers || null;
    const one = (name, e) => {
      if (!e || typeof e !== "object") return null;
      const url = e.url || e.serverUrl || e.httpUrl || e.uri;
      const s = { name: (name || "").replace(/[^A-Za-z0-9_-]+/g, "-").replace(/^-+|-+$/g, ""), env: {}, headers: {} };
      if (url) {
        s.transport = e.type === "sse" || e.transport === "sse" || /\/sse\/?$/.test(url) ? "sse" : "http";
        s.url = url;
        s.headers = { ...(e.headers || e.http_headers || {}) };
      } else if (e.command) {
        s.transport = "stdio";
        const cmd = Array.isArray(e.command) ? e.command : [e.command];
        s.command = String(cmd[0]);
        s.args = [...cmd.slice(1), ...(e.args || [])].map(String);
        s.env = { ...(e.env || e.environment || {}) };
      } else return null;
      return s;
    };
    if (map && typeof map === "object") {
      return Object.entries(map).map(([n, e]) => one(n, e)).filter(Boolean);
    }
    if (v.command || v.url || v.serverUrl || v.httpUrl) { const s = one(v.name || "", v); return s ? [s] : null; }
    const entries = Object.entries(v).filter(([, e]) => e && typeof e === "object" && (e.command || e.url || e.serverUrl || e.httpUrl));
    return entries.length ? entries.map(([n, e]) => one(n, e)).filter(Boolean) : null;
  }

  // Key–value rows for a server's environment or headers.
  function pairs(obj, keyHint, valHint, onChange) {
    const box = el("div", "lib-pairs");
    const rows = Object.entries(obj || {});
    const emit = () => onChange(Object.fromEntries(rows.filter(([k]) => k.trim()).map(([k, v]) => [k.trim(), v])));
    const draw = () => {
      box.replaceChildren();
      rows.forEach((r, i) => {
        const line = el("div", "lib-pair");
        const k = field2(r[0], keyHint, (v) => { r[0] = v; emit(); });
        const v = field2(r[1], valHint, (x) => { r[1] = x; emit(); });
        const x = button("", "lib-x", () => { rows.splice(i, 1); emit(); draw(); });
        x.append(svg("M4.5 4.5l7 7M11.5 4.5l-7 7", 11, 1.6));
        x.title = t("Remove");
        line.append(k, v, x);
        box.append(line);
      });
      box.append(button(t("＋ Add"), "lib-addpair", () => { rows.push(["", ""]); draw(); box.querySelectorAll(".lib-pair input")[rows.length * 2 - 2]?.focus(); }));
    };
    draw();
    return box;
  }
  function field2(value, placeholder, onInput) {
    const i = el("input");
    i.type = "text";
    i.value = value || "";
    i.placeholder = placeholder || "";
    i.spellcheck = false;
    i.autocomplete = "off";
    i.oninput = () => onInput(i.value);
    // an Enter or Escape that ends an input method's composition (a
    // Chinese description, #2011) is the IME's, not a save or a close
    i.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
    return i;
  }

  // lineBox is a command line in a box that wraps, so a long one (npx
  // with a database's host, user, password and name, hema_17384 on
  // Discord) is read and edited whole. It is still one line: Enter saves,
  // and a line break is a space between words, a shell's \ before it too.
  function lineBox(value, placeholder, onInput) {
    const ta = el("textarea", "lib-text small mono lib-cmd");
    ta.rows = 1;
    ta.value = value || "";
    ta.placeholder = placeholder || "";
    ta.spellcheck = false;
    ta.setAttribute("autocapitalize", "off");
    ta.setAttribute("autocorrect", "off");
    ta.oninput = () => onInput(WIN_LINE ? ta.value : ta.value.replace(/\\\r?\n/g, " "));
    ta.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
    autosize(ta, 27);
    return ta;
  }

  // noteBox is the user's note on a server or a skill (youyo.p on Discord:
  // with many, which is which and when to use it). One line of at most 200
  // characters, as a hook's description (#2011); the library alone keeps
  // it, and no agent is given it.
  const NOTE_MAX = 200;
  function noteBox(value, placeholder, onInput) {
    const ta = el("textarea", "lib-text small lib-notein");
    ta.rows = 1;
    ta.value = value || "";
    ta.placeholder = placeholder;
    ta.maxLength = NOTE_MAX;
    ta.oninput = () => onInput(ta.value);
    ta.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
    autosize(ta, 27);
    return ta;
  }
  const noteHint = () => t("Optional: what it's for and when to use it, in any language. Only the library keeps it; no agent is given it");

  // refHint: how a value is read from a variable (#1250)
  const refHint = () => t("A value can name a variable, as {ref}: each agent is given it in its own way, so the token stays out of its settings", { ref: "${NAME}" });

  // the start of mcpauth.ErrNoRegistration
  const NO_REGISTRATION = "the server's sign-in doesn't let an app register itself";
  // a server's own OAuth app, to tell a changed one: "" for none
  const appOf = (x) => (x?.transport === "http" && x.oauth?.clientId ? JSON.stringify([x.oauth.clientId, x.oauth.clientSecret || "", x.oauth.callbackPort || 0]) : "");

  // A saved server's icon, in its editor, is a button: a picture of the
  // user's own in place of the one found for it (@qingnianxiaozhe on X: a
  // local server has none), kept on this computer alone
  // (library/server_icon.go). Removed, the one found shows again.
  // look gives the icon and the glyph the editor shows now
  function serverIconPick(s, look) {
    const b = el("button", "lib-iconpick");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.setAttribute("aria-label", t("Icon"));
    const draw = () => b.replaceChildren(mark(...look()));
    b.redraw = draw;
    draw();
    const file = el("input");
    file.type = "file";
    file.accept = "image/png,image/jpeg,image/webp,image/svg+xml,.svg";
    file.hidden = true;
    const set = async (data) => {
      if (!(await change("mcp-icon", { name: s.name, data }))) return;
      const now = lib.servers?.find((x) => x.name === s.name);
      s.icon = now?.icon || "";
      s.ownIcon = now?.ownIcon || "";
      draw();
    };
    file.onchange = async () => {
      const f = file.files[0];
      file.value = "";
      if (!f) return;
      if (f.type && !/^image\/(png|jpeg|webp|svg\+xml)$/.test(f.type)) return status(t("Use a PNG, JPEG, WebP or SVG picture"), "err", 6000);
      if (f.size > 4 << 20) return status(t("The picture is over 4 MB; pick a smaller one"), "err", 6000);
      // as base64 in JSON: the app's web view drops a File sent as the body
      const bytes = new Uint8Array(await f.arrayBuffer());
      let bin = "";
      for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      await set(btoa(bin));
    };
    b.onclick = (e) => {
      e.stopPropagation();
      const items = [{ v: "pick", name: "Change Icon…", note: "" }];
      if (s.ownIcon) items.push({ v: "remove", name: "Remove Custom Icon", note: "" });
      openProtoMenu(b, items, "", (v) => v === "pick" ? file.click() : set(""), "Icon");
    };
    return [b, file];
  }
  function editServer(s, prefill) {
    const all = mcpAgents();
    const d = prefill || (s ? structuredClone(s) : { name: "", transport: "stdio", command: "", args: [], env: {}, url: "", headers: {}, agents: chosenOf(all).map((a) => a.id) });
    // A new server goes to the agents picked for new items that can reach
    // it as typed: one that can't (Claude Desktop off magpie's gateway, for
    // a remote one) was given it all the same, its chip lit but greyed, and
    // every save listed it as a failure (WaiooT on X). The paste and the
    // market's sheets leave such an agent out already. A saved server
    // keeps the agents it has.
    const given = () => s ? d.agents : d.agents.filter((id) => !agentOf(id) || reaches(d)(agentOf(id)));
    if (!d.env) d.env = {};
    if (!d.headers) d.headers = {};
    d.local = !!d.local;
    d.note = d.note || "";
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead lib-serverhead");
    // its own icon while it runs as it did, or the one the user gave it;
    // another way of running is another server
    const look = () => [s && (s.ownIcon || d.transport === s.transport) ? s.icon : "", d.transport === "stdio" ? GLYPH.cmd : GLYPH.web];
    const headIcon = () => head.firstChild.redraw ? head.firstChild.redraw() : head.firstChild.replaceWith(mark(...look()));
    head.append(...(s ? serverIconPick(s, look) : [mark(...look())]), el("b", "", s ? s.name : t("New MCP server")));
    if (!s) head.append(el("span", "note", t("or paste its JSON anywhere here")));
    // the form, or the server as JSON (hema_17384 on Discord), in Claude
    // Code's .mcp.json shape, as Copy config gives it: read whole, edited,
    // pasted over. The note, the agents and sync are the library's own and
    // stay in the form below it
    let view = "form", jsonBad = "";
    const viewBox = el("div", "lib-viewpick");
    const viewSegs = () => segs([["form", t("Form")], ["json", "JSON"]], view, (v) => {
      if (v === "form" && jsonBad) { err.textContent = jsonBad; viewBox.replaceChildren(viewSegs()); return; }
      view = v;
      err.textContent = "";
      draw();
      (view === "json" ? top.querySelector(".lib-json") : name).focus();
    });
    viewBox.append(viewSegs());
    head.append(viewBox);
    ed.append(head);
    // its check (skillcheck.js): what its settings and the code it runs
    // hold, with Remove beside a warning
    if (s && !s.plugin && !s.bridge) {
      const check = el("div", "lib-scanbox");
      ed.append(check);
      withCheck((c) => c.server.viewSection(s.name, check, { remove: () => confirmRemoveServer(s) }));
    }
    const err = el("div", "editor-error");

    let signBox = null; // the sign-in's, for its button to say it saves
    // a sign-in saves the form first only to sign in to another server than
    // the saved one; see ready
    ready.saves = () => !s || d.name !== s.name || d.transport !== s.transport || d.url !== (s.url || "") || appOf(d) !== appOf(s);
    // a server whose sign-in doesn't let magpie register itself (GitHub's,
    // 新v学员 on Discord): the fields for the user's own app open
    ready.failed = (msg) => {
      // the server as saved: Sign in saved the form first when it differed
      if (d.hub !== "direct" && lib.servers.find((x) => x.name === d.name)?.hub === "direct") {
        original.hub = d.hub = "direct";
        drawKeep();
      }
      if (!msg.startsWith(NO_REGISTRATION) || !appBox) return;
      appOpen = true;
      drawApp();
      appBox.querySelector("input")?.focus();
    };
    let appOpen = !!d.oauth?.clientId, appBox = null, appHint = null;
    // the user's own OAuth app, by Claude Code's names (--client-id,
    // --client-secret, --callback-port)
    function drawApp() {
      appBox.replaceChildren();
      const hint = appHint;
      if (!appOpen) {
        appBox.append(button(t("Use your own OAuth app"), "lib-addpair", () => { appOpen = true; drawApp(); appBox.querySelector("input")?.focus(); }));
        if (hint) hint.textContent = t("For a server whose sign-in doesn't let magpie register itself, as GitHub's");
        return;
      }
      const a = () => (d.oauth ||= { clientId: "", clientSecret: "", callbackPort: 0 });
      const id = field2(d.oauth?.clientId, t("Client ID"), (v) => { a().clientId = v.trim(); signBox?.redraw(); });
      const secret = field2(d.oauth?.clientSecret, t("Client secret"), (v) => { a().clientSecret = v.trim(); signBox?.redraw(); });
      secret.type = "password";
      noFill(secret);
      const port = field2(d.oauth?.callbackPort || "", t("Callback port"), (v) => {
        port.value = v.replace(/\D/g, "").slice(0, 5);
        a().callbackPort = Number(port.value) || 0;
        signBox?.redraw();
        if (hint) hint.textContent = callback();
      });
      port.inputMode = "numeric";
      port.classList.add("port");
      for (const [i, l] of [[id, t("Client ID")], [secret, t("Client secret")], [port, t("Callback port")]]) i.setAttribute("aria-label", l);
      const x = button("", "lib-x", () => { d.oauth = s?.oauth ? null : undefined; appOpen = false; drawApp(); signBox?.redraw(); });
      x.append(svg("M4.5 4.5l7 7M11.5 4.5l-7 7", 11, 1.6));
      x.title = t("Remove");
      appBox.append(id, secret, port, x);
      if (hint) hint.textContent = callback();
    }
    const callback = () => t("Made with its vendor (GitHub's under Settings › Developer settings › OAuth Apps), with {url} as its callback URL", { url: "http://localhost" + (d.oauth?.callbackPort ? ":" + d.oauth.callbackPort : "") + "/callback" });
    const name = field2(d.name, t("e.g. github"), (v) => { d.name = v.trim(); signBox?.redraw(); });
    const kindOf = () => segs([["stdio", t("Command")], ["http", "HTTP"], ["sse", "SSE"]], d.transport, (v) => { d.transport = v; draw(); });
    const kindBox = el("div");
    kindBox.append(kindOf());
    const nameF = field(t("Name"), name, t("Letters, digits, - and _ — what the agents call it")), kindF = field(t("Runs as"), kindBox);
    const top = el("div", "lib-slot");
    ed.append(top);
    const note = noteBox(d.note, t("e.g. The shop's database, read only"), (v) => { d.note = v; });
    ed.append(...field(t("Note"), note, noteHint()));
    const slot = el("div", "lib-slot");
    ed.append(slot);
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    // kept to this computer: a sync neither carries it to the others nor
    // takes it away here (huhuy72219405 on X)
    const hereBox = el("div", "lib-localbox");
    // said as sync, on while it syncs: "This computer only" read as a
    // sharing switch (bin.90 on Discord). local keeps its meaning: on is
    // kept here, so the switch shows and saves its opposite.
    const drawHere = () => hereBox.replaceChildren(toggle(!d.local, t("Sync to your other computers"), (on) => { d.local = !on; drawHere(); }));
    drawHere();
    // a Remote magpie's server holds this computer's key for it and goes
    // with it, so it is never synced: the switch says so, off and held,
    // where it showed on and went back off once saved (treeman_26897)
    const bridged = !!d.bridge;
    if (bridged) {
      const sw = hereBox.firstChild;
      sw.setAttribute("aria-disabled", "true");
      sw.onclick = (e) => e.stopPropagation();
    }
    ed.append(...field(t("Sync to your other computers"), hereBox, bridged ? bridgedWhy() : t("Off keeps it on this computer: sync never carries it to your other computers, and a sync from them neither removes it nor puts theirs in its place")));
    // with the hub on, a server can stay each agent's own entry (#4382,
    // cuipengcx90): one that reads its project from the folder it starts
    // in, or keeps a session's state. Shown while the hub is on, and for a
    // server the check found won't start in home, where magpie runs it for
    // Codex too (inHome), or speaks only an MCP version magpie doesn't
    // (#6137)
    d.hub = d.hub === "direct" ? "direct" : "";
    // the Keep running row follows the kind of server (draw)
    let drawKeep = () => {};
    if (lib.mcpHub || (s && ["home", "version"].includes(health.get(s.name)?.h?.why))) {
      const hubBox = el("div", "lib-hubbox");
      // a command the router runs is ended after 10 minutes unused; kept
      // running, it lives until magpie quits (MasterYi on Discord: a
      // server whose browser asks to allow each new connection)
      const keepBox = el("div", "lib-keepbox");
      const keepRow = field(t("Keep running"), keepBox, t("On keeps it running until magpie quits, for a server that asks you to allow each new connection. Off ends it after 10 minutes unused"));
      const drawHub = () => {
        hubBox.replaceChildren(toggle(d.hub !== "direct", t("Through the MCP router"), (on) => { d.hub = on ? "" : "direct"; drawKeep(); }));
        keepBox.replaceChildren(toggle(!!d.keepAlive, t("Keep running"), (on) => { d.keepAlive = on; drawKeep(); }));
        for (const n of keepRow) n.hidden = !lib.mcpHub || d.hub === "direct" || d.transport !== "stdio";
      };
      drawHub();
      drawKeep = drawHub;
      ed.append(...field(t("Through the MCP router"), hubBox, t("Off gives each agent its own entry for it, as with the router off: for a server that reads its project from the folder it starts in, or keeps a session's state")), ...keepRow);
    }
    // how long a call of one of its tools may take (steinxia on X): the
    // router waits that long, and the agents are given a timeout past it;
    // opt-in Pass client name forwards _meta["magpie/client"] only (#10906)
    const [more, inner] = advFold({ cls: "advanced lib-servermore", editor: true, open: !!d.callTimeout || !!d.passClient });
    const callWait = field2(d.callTimeout || "", lib.mcpHub ? "50" : "", (v) => {
      callWait.value = v.replace(/\D/g, "").slice(0, 5);
      d.callTimeout = Number(callWait.value) || 0;
    });
    callWait.inputMode = "numeric";
    callWait.classList.add("lib-calltimeout");
    callWait.setAttribute("aria-label", t("Tool call timeout"));
    inner.append(...field(t("Tool call timeout"), callWait));
    const passBox = el("div", "lib-passclientbox");
    const passRow = field(t("Pass client name"), passBox, t("Forward the calling agent's name in _meta[\"magpie/client\"] on tool calls through the MCP router (never workspace folders)"));
    const drawPassClient = () => {
      passBox.replaceChildren(toggle(!!d.passClient, t("Pass client name"), (on) => { d.passClient = on; drawPassClient(); }));
      for (const n of passRow) n.hidden = !lib.mcpHub || d.hub === "direct";
    };
    const prevDrawKeep = drawKeep;
    drawKeep = () => { prevDrawKeep(); drawPassClient(); };
    drawPassClient();
    inner.append(...passRow);
    ed.append(more, err);

    function drawAgents() {
      agentsBox.replaceChildren(agentChips(all, given(), sheetPick(agentsBox, "servers", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: sseBlocked(d), all: true }));
    }
    // the server as Copy config's Claude Code entry has it (fmtClaude)
    function jsonOf() {
      const e = d.transport === "stdio"
        ? { type: "stdio", command: d.command || "", args: d.args || [], env: d.env || {} }
        : { type: d.transport, url: d.url || "", ...(Object.keys(d.headers || {}).length ? { headers: d.headers } : {}) };
      return JSON.stringify({ mcpServers: { [d.name]: e } }, null, 2);
    }
    // what is typed is read as a paste is (serversIn): each valid edit is
    // the form's at once; one that isn't keeps the dialog from saving or
    // going back to the form until it is
    function jsonBox() {
      const ta = el("textarea", "lib-text small mono lib-json");
      ta.value = jsonOf();
      ta.spellcheck = false;
      ta.setAttribute("autocapitalize", "off");
      ta.setAttribute("autocorrect", "off");
      ta.oninput = () => {
        const found = serversIn(ta.value);
        jsonBad = !found?.length ? t("This isn't an MCP server's JSON") : found.length > 1 ? t("Only one server here; paste several outside this box to add them") : "";
        ta.setAttribute("aria-invalid", String(!!jsonBad));
        err.textContent = jsonBad;
        if (jsonBad) return;
        const f = found[0];
        Object.assign(d, { transport: f.transport, command: f.command || "", args: f.args || [], env: f.env || {}, url: f.url || "", headers: f.headers || {} });
        if (f.name) d.name = f.name;
        name.value = d.name;
        kindBox.replaceChildren(kindOf());
        drawAgents();
      };
      // a newline is the box's; ⌘/Ctrl-Enter saves, Escape closes
      ta.onkeydown = (e) => {
        e.stopPropagation();
        if (e.isComposing || e.keyCode === 229) return;
        if (e.key === "Escape") closeLibModal();
        else if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && modal?.save) { e.preventDefault(); modal.save(); }
      };
      autosize(ta, 160);
      return ta;
    }
    function draw() {
      slot.replaceChildren();
      drawKeep();
      if (view === "json") {
        signBox = appBox = null;
        top.replaceChildren(...field("JSON", jsonBox(), t("As Claude Code's .mcp.json has it. A value naming a variable, as {ref}, stays a name here", { ref: "${NAME}" })));
        headIcon();
        drawAgents();
        return;
      }
      top.replaceChildren(...nameF);
      slot.append(...kindF);
      const g = el("div", "lib-grid");
      if (d.transport === "stdio") {
        const line = lineBox([d.command, ...(d.args || [])].filter((x, i) => i > 0 || x).map(quote).join(" "), "npx -y @modelcontextprotocol/server-github", (v) => { const w = words(v); d.command = w[0] || ""; d.args = w.slice(1); });
        // a synced server can run its own command here (#3836, #6426;
        // jinpwng on X: one server on a Mac and in WSL, each with its own
        // path). Its name, agents and note stay the one server; d.shared
        // is what the other computers run, the line this computer's
        const cmdBox = el("div", "lib-cmdbox");
        cmdBox.append(line);
        const synced = d.shared ? [d.shared.command, ...(d.shared.args || [])].map(quote).join(" ") : "";
        if (s && s.transport === "stdio" && !d.local && !s.plugin) {
          cmdBox.append(d.shared
            ? button(t("Use the synced command"), "lib-addpair", () => { Object.assign(d, { command: d.shared.command, args: [...(d.shared.args || [])], env: { ...(d.shared.env || {}) } }); d.shared = null; draw(); })
            : button(t("Use another command on this computer"), "lib-addpair", () => {
              d.shared = { command: s.shared?.command || s.command, args: [...((s.shared || s).args || [])], env: { ...((s.shared || s).env || {}) } };
              draw();
              slot.querySelector(".lib-cmd")?.focus();
            }));
        }
        g.append(...field(t("Command"), cmdBox, d.shared ? t("This computer's own, with its environment below. Your other computers run {cmd}", { cmd: synced }) : t("The command and its arguments, as you'd type them")));
        g.append(...field(t("Environment"), pairs(d.env, "GITHUB_TOKEN", t("value"), (v) => { d.env = v; drawAgents(); }), refHint()));
      } else {
        const url = field2(d.url, "https://example.com/mcp", (v) => { d.url = v.trim(); signBox?.redraw(); });
        url.classList.add("mono");
        g.append(...field("URL", url));
        g.append(...field(t("Headers"), pairs(d.headers, "Authorization", "Bearer …", (v) => { d.headers = v; drawAgents(); }), refHint()));
        if (s && s.transport === d.transport && s.url) g.append(...field(t("Accounts"), headerAccounts(s.name)));
        // Sign in saves the form first when it is of another server than
        // the saved one, so a URL just changed (or a server just added) is
        // the one signed in to
        signBox = d.transport === "http" ? signInBox(s ? s.name : "", ready) : null;
        if (signBox) {
          appBox = el("div", "lib-app");
          const f = field(t("OAuth app"), appBox, " ");
          appHint = f[1].querySelector(".hint");
          g.append(...f);
          g.append(...field(t("Sign-in"), signBox, t("For a server that asks you to sign in (OAuth): magpie signs in once, and every agent given it uses that sign-in")));
        } else appBox = null;
      }
      // how long agents with an independent startup timeout wait for it
      // to start, shown only when one of them is here (#3168, #3536)
      const slow = [...new Set(all.filter((a) => a.startup).map((a) => a.name))];
      if (slow.length) {
        const wait = field2(d.startupTimeout || "", "", (v) => {
          wait.value = v.replace(/\D/g, "").slice(0, 5);
          d.startupTimeout = Number(wait.value) || 0;
        });
        wait.inputMode = "numeric";
        wait.classList.add("lib-startup");
        wait.setAttribute("aria-label", t("Startup timeout"));
        g.append(...field(t("Startup timeout"), wait, t("Seconds {agents} waits for the server to start. Empty uses each agent's own default; hand-written values in its config are kept", { agents: slow.join(", ") })));
      }
      slot.append(g);
      if (appBox) drawApp();
      headIcon();
      drawAgents();
    }
    draw();

    const bar = el("div", "bar");
    if (s) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(s.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("servers/remove", { name: s.name }, t("{name} is out of the library and the agents it was given to", { name: s.name }))) closeLibModal(true);
    }));
    if (s && projectMCPAgents().length) bar.append(copyConfigButton([s.name]));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    // send saves the form; s is then the server as saved, for a save after
    // a sign-in's to be of it
    const send = async () => {
      const body = { old: s ? s.name : "", server: { name: d.name, transport: d.transport, agents: given(), startupTimeout: d.startupTimeout || 0, callTimeout: d.callTimeout || 0, idleTimeout: d.idleTimeout || 0, keepAlive: !!d.keepAlive, local: !!d.local, hub: d.hub || "", passClient: !!d.passClient, note: d.note || "" } };
      if (d.transport === "stdio") Object.assign(body.server, { command: d.command, args: d.args, env: d.env, shared: d.local ? null : d.shared || null });
      else Object.assign(body.server, { url: d.url, headers: d.headers, oauth: d.transport === "http" && d.oauth?.clientId ? d.oauth : null });
      take(await api("library/servers/save", body));
      const was = s;
      s = lib.servers.find((x) => x.name === d.name) || s;
      return was;
    };
    const save = async () => {
      if (jsonBad) { err.textContent = jsonBad; return; }
      err.textContent = "";
      try {
        const was = await send();
        report(lib.result, was ? t("{name} saved", { name: d.name }) : "");
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    // before a sign-in: the form saved, the dialog left open, only when
    // the sign-in is to another server than the saved one (a new one, a
    // name or URL changed). It never saves the rest of the form on its
    // own: a header removed, then Sign in, then Cancel left the header
    // removed (新v学员 on Discord). A save says so on the button ("Save and
    // sign in"), and what it saved is what Cancel then keeps
    async function ready() {
      if (!ready.saves()) return s.name;
      err.textContent = "";
      const was = await send();
      report(lib.result, was ? t("{name} saved", { name: d.name }) : "");
      ok.textContent = t("Save");
      original = structuredClone(d);
      render();
      return s.name;
    }
    const ok = button(s ? t("Save") : t("Add"), "primary", save);
    bar.append(ok);
    ed.append(bar);

    // a README's JSON pasted anywhere in the dialog fills it in
    ed.addEventListener("paste", (e) => {
      if (e.target.closest?.(".lib-json")) return; // the JSON box's own
      const text = e.clipboardData?.getData("text") || "";
      if (!/[{]/.test(text)) return;
      const found = serversIn(text);
      if (!found?.length) return;
      e.preventDefault();
      if (found.length === 1) {
        const f = found[0];
        Object.assign(d, { transport: f.transport, command: f.command || "", args: f.args || [], env: f.env || {}, url: f.url || "", headers: f.headers || {} });
        if (f.name && (!d.name || !s)) d.name = f.name;
        name.value = d.name;
        kindBox.replaceChildren(kindOf());
        draw();
        status(t("Filled in from what you pasted"), "ok");
      } else pasteMany(found, d.agents);
    });
    let original = structuredClone(d);
    modal = { save, dirty: () => !!jsonBad || JSON.stringify(d) !== JSON.stringify(original) };
    openLib(ed);
    if (!s) requestAnimationFrame(() => name.focus());
  }

  // Several servers pasted at once: pick those to add.
  function pasteMany(found, agents) {
    const all = mcpAgents();
    const have = new Set(lib.servers.map((s) => s.name));
    const pick = new Set(found.filter((f) => f.name && !have.has(f.name)).map((f) => f.name));
    let who = [...agents];
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.cmd), el("b", "", t("{n} servers in what you pasted", { n: found.length })));
    ed.append(head);
    const list = el("div", "lib-picks");
    for (const f of found) {
      const r = el("label", "lib-pick" + (have.has(f.name) ? " dim" : ""));
      const c = el("input");
      c.type = "checkbox";
      c.checked = pick.has(f.name);
      c.disabled = !f.name || have.has(f.name);
      c.onchange = () => { if (c.checked) pick.add(f.name); else pick.delete(f.name); go.textContent = label(); go.disabled = !pick.size; };
      const w = el("span", "who");
      w.append(el("span", "name mono", f.name || t("(no name)")), el("span", "sub mono", serverLine(f)));
      r.append(c, w);
      if (have.has(f.name)) r.append(tag(t("in the library"), ""));
      list.append(r);
    }
    ed.append(list);
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(all, who, sheetPick(agentsBox, "servers", (n) => { who = n; drawAgents(); }), { names: true, all: true }));
    drawAgents();
    ed.append(...field(t("Agents"), agentsBox));
    const err = el("div", "editor-error");
    ed.append(err);
    const bar = el("div", "bar");
    const label = () => (pick.size === 1 ? t("Add 1 server") : t("Add {n} servers", { n: pick.size }));
    const go = button(label(), "primary", async () => {
      go.disabled = true;
      let last = null;
      for (const f of found.filter((x) => pick.has(x.name))) {
        try {
          last = await api("library/servers/save", { old: "", server: { ...f, agents: who.filter((id) => reaches(f)(agentOf(id))) } });
        } catch (e) { err.textContent = f.name + ": " + e.message; go.disabled = false; if (last) { take(last); render(); } return; }
      }
      take(last);
      report(lib.result, t("Added {n} servers", { n: pick.size }));
      closeLibModal(true);
      render();
    });
    go.disabled = !pick.size;
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // ---------- variables ----------

  // An environment variable the agent's own settings give every run of it
  // (a proxy, an API base URL): Claude Code's settings.json "env", Codex's
  // shell_environment_policy.set. It is kept once and written into each
  // agent picked (env.go); a value the user set in the file is left alone.
  const envAgentOf = (id) => (lib.envAgents || []).find((x) => x.id === id);
  const envAgents = () => shownAgents().filter((a) => envAgentOf(a.id));
  const envBlocked = () => (a) => {
    const ea = envAgentOf(a.id);
    if (ea && !ea.no) return "";
    return ea?.wsl ? t("magpie gives variables only to agents on this computer, not yet to {agent} in WSL", { agent: a.name }) : t("{agent} has no environment settings magpie can write", { agent: a.name });
  };
  function renderEnv(body) {
    body.append(intro(t("An environment variable is set for an agent every time it runs: a proxy, an API base URL. Add it once and magpie writes it into each agent you pick, in that agent's own settings.")));
    const all = envAgents();
    const vars = lib.env || [];
    if (!vars.length) {
      body.append(empty(t("No environment variables in the library yet"), t("Add one, and pick the agents that get it."), button(t("＋ Add an environment variable"), "action", () => editEnv(null))));
      return;
    }
    const list = el("div", "list lib-list");
    list.append(...[...vars].sort((a, b) => a.name.localeCompare(b.name)).map((v) => envRow(v, all)));
    body.append(list);
    const after = el("div", "after-list");
    after.append(button(t("＋ Add environment variable"), "", () => editEnv(null)));
    body.append(after);
  }
  function envRow(v, all) {
    const row = el("div", "row lib-row click lib-env");
    const who = el("div", "who");
    who.append(el("div", "name mono", v.name));
    const val = el("div", "sub mono lib-envval", v.value);
    val.title = v.value;
    who.append(val);
    row.append(glyph(GLYPH.hook), who, ...removeAct(() => confirmRemoveEnv(v)),
      agentChips(withGone(all, v.agents, "env"), v.agents, chipsChange("env/agents", v.name, "env", (x) => envRow(x, all)), { problems: v.problems, blocked: envBlocked(), all: true }));
    row.onclick = () => editEnv(v);
    row.title = t("Edit {name}", { name: v.name });
    return row;
  }
  // editEnv: v's editor, or a new variable's for every agent that can take
  // one, or for those in only (an agent's own, from its row's menu)
  function editEnv(v, only) {
    const all = envAgents();
    const d = v ? { name: v.name, value: v.value, agents: [...(v.agents || [])] } : { name: "", value: "", agents: chosenOf(all.filter((a) => !envBlocked()(a) && (!only || only.includes(a.id)))).map((a) => a.id) };
    const ed = el("div", "editor lib-editor lib-envedit");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.hook), el("b", "", v ? v.name : t("New environment variable")));
    ed.append(head);
    const err = el("div", "editor-error");
    const name = field2(d.name, t("e.g. HTTPS_PROXY"), (x) => { d.name = x.trim(); });
    name.classList.add("mono");
    ed.append(...field(t("Name"), name, t("Letters, digits and _")));
    const val = field2(d.value, t("e.g. http://127.0.0.1:7890"), (x) => { d.value = x; });
    val.classList.add("mono");
    ed.append(...field(t("Value"), val));
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox), err);
    const drawAgents = () => agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "env", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: envBlocked(), all: true }));
    drawAgents();
    const bar = el("div", "bar");
    if (v) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(v.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("env/remove", { name: v.name }, t("{name} is out of the library and the agents it was given to", { name: v.name }))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        const env = { name: d.name, value: d.value, agents: d.agents.filter((id) => !envBlocked()(agentOf(id) || { id })) };
        take(await api("library/env/save", { old: v ? v.name : "", env }));
        report(lib.result, v ? t("{name} saved", { name: d.name }) : "");
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(v ? t("Save") : t("Add"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    if (!v) requestAnimationFrame(() => name.focus());
  }

  // ---------- hooks ----------

  // A hook (#1790, AllenReder) is a command an agent runs at a point of
  // its turn: a phone notification when it ends, a formatter after it
  // edits a file. It is kept once and written into each agent picked, in
  // that agent's own file and shape (hooks.go). An event is one every
  // agent has, under its own name, or one agent's own, for it alone.
  const HOOK_EVENTS = () => [
    ["turn-end", t("When a turn ends")],
    ["after-tool", t("After a tool runs")],
    ["before-tool", t("Before a tool runs")],
    ["prompt", t("When a prompt is sent")],
    ["session-start", t("When a session starts")],
  ];
  const HOOK_TOOLS = () => [["", t("Any tool")], ["shell", t("Shell commands")], ["edit", t("File edits")]];
  // the starts a session-start hook can be narrowed to (#5604, NEKO-CwC),
  // in Claude Code's words for them, which library.HookStarts keeps
  const HOOK_STARTS = () => [
    ["", t("Any start")],
    ["startup", t("A fresh session")],
    ["resume", t("A resumed session")],
    ["clear", t("After /clear")],
    ["compact", t("After the context is compacted")],
    ["fork", t("A forked session")],
    ["startup|resume|clear|compact", t("Any start but a fork")],
  ];
  const STARTS = ["startup", "resume", "clear", "compact", "fork"];
  // a matcher of starts in library.HookStarts' order, as each agent's
  // view lists the ones it takes
  const startsOf = (m) => STARTS.filter((s) => m.split("|").includes(s)).join("|");
  const toolEvent = (ev) => ev === "after-tool" || ev === "before-tool";
  // the choices an event can be narrowed by, or null
  const narrowsOf = (ev) => toolEvent(ev) ? HOOK_TOOLS() : ev === "session-start" ? HOOK_STARTS() : null;
  const hookAgentOf = (id) => (lib.hookAgents || []).find((x) => x.id === id);
  // the agents the tab shows a chip for: every one shown, those magpie
  // can't give a hook greyed, saying why
  const hookAgents = () => shownAgents().filter((a) => hookAgentOf(a.id));
  // why a can't be given h, or ""
  const hookBlocked = (h) => (a) => {
    const ha = hookAgentOf(a.id);
    if (!ha || ha.no) return ha?.wsl ? t("magpie gives hooks only to agents on this computer, not yet to {agent} in WSL", { agent: a.name }) : t("{agent} has no hooks magpie can write", { agent: a.name });
    const own = h.event?.includes(":") && h.event.split(":")[0];
    if (own && own !== a.id) return t("{event} is {agent}'s own event: only it can run this hook", { event: h.event.slice(own.length + 1), agent: nameOf(own) });
    // narrowed to starts this agent can't single out: never widened to
    // every start, nor written to match none (hooks.go, startMatcher)
    if (h.event === "session-start" && h.matcher && !(ha.starts || []).includes(startsOf(h.matcher))) {
      if (!ha.startSources?.length) return t("{agent} runs a session-start hook at every start: it can't be narrowed", { agent: a.name });
      if (!h.matcher.split("|").some((s) => ha.startSources.includes(s))) return t("{agent} never starts a session that way", { agent: a.name });
      return t("{agent} can't tell those starts apart from its others", { agent: a.name });
    }
    return "";
  };
  function hookEventLabel(h) {
    const i = h.event.indexOf(":");
    if (i > 0) return nameOf(h.event.slice(0, i)) + " · " + h.event.slice(i + 1);
    return HOOK_EVENTS().find(([v]) => v === h.event)?.[1] || h.event;
  }
  // under its event's heading (under), a row says only what the event is
  // narrowed to, or nothing: the heading says the rest
  function hookLine(h, under) {
    const m = h.matcher && (h.event.includes(":") ? h.matcher : (narrowsOf(h.event) || []).find(([v]) => v === h.matcher)?.[1] || h.matcher);
    if (under) return m || "";
    return m ? hookEventLabel(h) + " · " + m : hookEventLabel(h);
  }
  // The hooks by event, in the order a turn meets them (normalcoder_ on X:
  // the list grew long), then each agent's own events, by name: [label,
  // hooks] in their order. One event is one group, drawn as one list.
  const HOOK_LIFE = ["session-start", "prompt", "before-tool", "after-tool", "turn-end"];
  function hookGroups(hooks) {
    const by = new Map();
    for (const h of hooks) {
      if (!by.has(h.event)) by.set(h.event, []);
      by.get(h.event).push(h);
    }
    const rank = (ev) => { const i = HOOK_LIFE.indexOf(ev); return i < 0 ? HOOK_LIFE.length + (ev.includes(":") ? 1 : 0) : i; };
    return [...by].map(([ev, hs]) => [ev, hookEventLabel(hs[0]), hs])
      .sort(([a, la], [b, lb]) => rank(a) - rank(b) || la.localeCompare(lb) || (a < b ? -1 : a > b ? 1 : 0));
  }

  function renderHooks(body) {
    body.append(intro(t("A hook is a command an agent runs at a point of its turn — a notification when it ends, a formatter after it edits a file. Add it once and magpie writes it into each agent you pick, in the shape that agent reads.")));
    const all = hookAgents();
    const hooks = lib.hooks || [];
    pickingFor("hooks", hooks);
    if (!hooks.length) {
      body.append(empty(t("No hooks in the library yet"), t("Add one, and pick the agents that run it."), button(t("＋ Add a hook"), "action", () => editHook(null))));
    } else {
      if (hooks.length > 1) {
        const rh = el("div", "row-head lib-hookhead");
        rh.append(el("span", "label", t("In the library")), el("span", "grow"));
        if (all.length) rh.append(pickButton("hooks"));
        rh.append(removeEveryButton("hooks"));
        body.append(rh);
      }
      const groups = hookGroups(onlyBundle("hooks", [...hooks]).sort((a, b) => a.name.localeCompare(b.name)));
      body.append(...bundleBar("hooks"));
      if (groups.length < 2) {
        const list = el("div", "list lib-list");
        list.append(...groups.flatMap(([, , hs]) => hs).map((h) => hookRow(h, all)));
        body.append(list);
      } else {
        for (const [ev, label, hs] of groups) {
          const gh = el("div", "row-head lib-hookgroup");
          gh.dataset.event = ev;
          gh.append(el("span", "label", label));
          const list = el("div", "list lib-list lib-hookgrouplist");
          list.append(...hs.map((h) => hookRow(h, all, true)));
          body.append(gh, list);
        }
      }
      if (picking) body.append(pickBar(all));
      const after = el("div", "after-list");
      after.append(button(t("＋ Add hook"), "", () => editHook(null)));
      body.append(after);
    }
    // the hooks the agents run that magpie didn't give them, as the user or
    // another tool wrote them (@InkCoalW on X); RTK's are the RTK tab's
    const found = foundHooksShown(), keys = found.map((f) => f.key), can = found.filter((f) => f.hook);
    if (pickFound === "hooks" && can.length < 2) endFoundPick();
    for (const k of foundPicked) if (!can.some((f) => f.key === k)) foundPicked.delete(k);
    for (const k of foundErrs.keys()) if (!keys.includes(k)) foundErrs.delete(k);
    if (found.length) {
      const rh = el("div", "row-head lib-foundhookhead");
      rh.append(el("span", "label", t("In your agents")), el("span", "grow"), el("span", "note", t("not in the library — bring one in to manage it here")));
      // every one at once, each for the agent that has it, rather than two
      // clicks a hook (normalcoder_ on X: some 70 of them); several picked
      // from Select, given to more agents from its bar's Bring in
      if (found.length > 1 && can.length) {
        if (can.length > 1) rh.append(foundPickButton("hooks"));
        const all = button(t("Bring in all"), "action lib-updall lib-importall", (e, b) => bringIn("hooks", can.map((f) => f.hook.name), [], [], b, keys, true));
        all.title = t("Move them into the library, for the agents that have them");
        rh.append(all);
      }
      body.append(rh, foldedFound("hooks", found.map(foundHookRow), pickFound === "hooks"));
      if (pickFound === "hooks") body.append(foundPickBar("hooks"));
    }
    const given = (id) => hooks.some((h) => h.agents?.includes(id));
    for (const a of all) {
      const ha = hookAgentOf(a.id);
      if (ha.off && given(a.id)) body.append(el("p", "lib-aside lib-hooks-off", t("{agent} has hooks turned off in its settings: it runs none of them until they're turned on there.", { agent: a.name })));
    }
    // Codex runs a hook only once it is trusted there, again after it
    // changes (codex-rs/hooks: trusted_hash)
    if (given("codex")) body.append(el("p", "lib-aside lib-hooks-codex", t("Codex runs a new or changed hook only once you trust it: review it in Codex's /hooks.")));
    // Cursor runs Claude Code's hooks as well as its own
    if (hooks.some((h) => h.agents?.includes("cursor") && h.agents?.includes("claude"))) body.append(el("p", "lib-aside lib-hooks-twice", t("Cursor runs Claude Code's hooks too: a hook given to both runs twice in Cursor.")));
    // the agents greyed: Claude Code, Codex, Gemini CLI and Cursor are the
    // ones whose hooks files magpie knows
    const skip = all.filter((a) => hookAgentOf(a.id).no);
    if (skip.length) body.append(el("p", "lib-aside lib-hooks-no", t("magpie can't give hooks to {agents} yet: their chips are greyed, and say why.", { agents: skip.map((a) => a.name).join(", ") })));
    if (!agentless() && (hooks.length || lib.projects.length)) renderProjects(body, "hooks");
    body.append(...nativeSection("hook"));
  }

  function hookRow(h, all, under) {
    const row = el("div", "row lib-row click lib-hook");
    const who = el("div", "who");
    who.append(withPlugin(el("div", "name mono", h.name), h, "hooks"));
    // what it is for, in the user's own words (#2011)
    if (h.description) who.append(el("div", "lib-hookdesc", h.description));
    const line = hookLine(h, under);
    if (line) who.append(el("div", "sub lib-hookev", line));
    const cmd = el("div", "sub mono lib-hookcmd", h.command);
    cmd.title = h.command;
    who.append(cmd);
    row.append(glyph(GLYPH.hook), who, ...removeAct(() => confirmRemoveHook(h)),
      agentChips(withGone(all, h.agents, "hooks"), h.agents, chipsChange("hooks/agents", h.name, "hooks", (x) => hookRow(x, all, under)), { problems: h.problems, blocked: hookBlocked(h), all: true }));
    if (picking) return pickRow(row, h.name);
    row.onclick = () => editHook(h);
    row.title = t("Edit {name}", { name: h.name });
    return row;
  }

  // One hook of an agent's own file: when it runs, what it runs, and where
  // it is written.
  function foundHookLabel(f) { return f.matcher ? f.event + " · " + f.matcher : f.event; }

  function foundHookRow(f) {
    const row = el("div", "row lib-row lib-found lib-foundhook");
    const who = el("div", "who");
    who.append(el("div", "name mono", foundHookLabel(f)));
    const line = f.commands.join(" ; ");
    const cmd = el("div", "sub mono lib-hookcmd", line);
    cmd.title = line;
    who.append(cmd);
    const src = el("div", "lib-src");
    src.append(pathLink(f.file));
    who.append(src);
    const have = el("div", "lib-have");
    const a = agentOf(f.agent);
    if (a) { const i = agentIcon(a.icon); i.title = a.name; have.append(i); }
    row.append(glyph(GLYPH.hook), who, have);
    const b = button(t("Bring in"), "action", (e, b) => bringInMenu(b, "hooks", [f]));
    if (f.hook) {
      b.title = f.joins ? t("It is {name} of the library: {agent} is ticked for it", { name: f.joins, agent: a?.name || f.agent })
        : t("Keeps it in the library as {name}: {agent} goes on running it, and you can give it to the others", { name: f.hook.name, agent: a?.name || f.agent });
    } else {
      // a group of several, a prompt or an agent hook, a key the library
      // has no field for, or a second copy: magpie would change it on its
      // next write
      b.disabled = true;
      b.title = foundHookWhy(f);
    }
    // one Bring in all or Select couldn't bring in says why on its row
    const why = foundErrs.get(f.key);
    if (why) failedRow(row, t("Not brought in: {error}", { error: why }));
    if (pickFound === "hooks" && f.hook) return foundPickRow(row, f.key, foundHookSaid(f), "Not brought in: {error}");
    const rm = button("", "lib-icon danger", () => confirmRemoveFoundHook(f));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove");
    row.append(b, rm);
    row.onclick = (e) => { if (f.hook && foundHooksShown().filter((x) => x.hook).length > 1) modPick(e, "hooks", f.key, true); };
    return row;
  }

  // the hooks of the agents' own that are theirs to bring in: RTK's are
  // the RTK tab's
  function foundHooksShown() { return agentless() ? [] : (lib.foundHooks || []).filter((f) => !f.own); }
  // one found hook, named where a message says it: whose, and when it runs
  function foundHookSaid(f) { return nameOf(f.agent) + " · " + foundHookLabel(f); }
  // why one can only be removed, as the library says it (Why)
  function foundHookWhy(f) {
    return f.why === "several" ? t("It runs several commands: the library keeps a hook as one command")
      : f.why === "type" ? t("It isn't a command: the library keeps command hooks")
      : f.why === "twice" ? t("It is in this file twice: the library keeps one of them, and this copy can only be removed")
      : t("It has settings the library doesn't keep: bringing it in would change it");
  }

  function confirmRemoveFoundHook(f) {
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove this {event} hook?", { event: foundHookLabel(f) })));
    ed.append(head);
    const cmd = el("p", "lib-confirm mono", f.commands.join(" ; "));
    ed.append(cmd);
    ed.append(el("p", "lib-confirm", t("It is taken out of {file}, and the rest of the file stays as it is. The file is copied to magpie's backups first, where it can be put back.", { file: tilde(f.file) })));
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => { if (await change("hooks/remove-found", { names: [f.key] }, t("Hook removed"))) closeLibModal(true); });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  function editHook(h) {
    const all = hookAgents();
    const d = h ? { name: h.name, description: h.description || "", event: h.event, matcher: h.matcher || "", command: h.command, timeout: h.timeout || 0, agents: [...(h.agents || [])] }
      : { name: "", description: "", event: "turn-end", matcher: "", command: "", timeout: 0, agents: [] };
    if (!h) d.agents = chosenOf(all.filter((a) => !hookBlocked(d)(a))).map((a) => a.id);
    const ed = el("div", "editor lib-editor lib-hookedit");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.hook), el("b", "", h ? h.name : t("New hook")));
    ed.append(head);
    const err = el("div", "editor-error");
    const name = field2(d.name, t("e.g. notify"), (v) => { d.name = v.trim(); });
    ed.append(...field(t("Name"), name, t("Letters, digits, - and _")));
    // a box that wraps, so a long description is read whole while it is
    // written (#2085). It is kept as one paragraph (library.SaveHook joins
    // its lines), so Enter still saves, as in every other field here
    const desc = el("textarea", "lib-text small lib-hookdescin");
    desc.value = d.description;
    desc.placeholder = t("e.g. Tell me when a turn ends");
    desc.spellcheck = false;
    desc.rows = 3;
    desc.maxLength = 200;
    desc.oninput = () => { d.description = desc.value; };
    desc.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
    autosize(desc, 64);
    ed.append(...field(t("Description"), desc, t("Optional: what it's for, in any language. Only the library keeps it")));

    // the event and the tools it is narrowed to: menus, never a <select>
    const evBtn = el("button", "sess-pick lib-menu lib-hookevent");
    evBtn.type = "button";
    evBtn.setAttribute("aria-haspopup", "menu");
    evBtn.setAttribute("aria-expanded", "false");
    evBtn.onclick = (e) => {
      e.stopPropagation();
      const opts = HOOK_EVENTS().map(([v, n]) => ({ v, name: n, literalName: true, note: "every agent, in its own name for it", always: true }));
      // an agent's own events, for it alone
      for (const a of all) {
        const ha = hookAgentOf(a.id);
        if (ha.no) continue;
        for (const ev of ha.events || []) opts.push({ v: a.id + ":" + ev, name: a.name + " · " + ev, literalName: true, note: t("{agent}'s own event", { agent: a.name }) });
      }
      openProtoMenu(evBtn, opts, d.event, (v) => {
        d.event = v;
        if (v.includes(":")) d.agents = [v.split(":")[0]];
        // a tool kept from one tool event to the other; nothing else
        if (v.includes(":") || !(narrowsOf(v) || []).some(([m]) => m === d.matcher)) d.matcher = "";
        draw();
      }, "When it runs", "", "left", false, "Find an event");
    };
    ed.append(...field(t("When it runs"), evBtn));
    const slot = el("div", "lib-slot");
    ed.append(slot);
    const cmd = field2(d.command, "curl -s https://api.day.app/KEY/done", (v) => { d.command = v; });
    cmd.classList.add("mono");
    ed.append(...field(t("Command"), cmd, t("Run by the agent's shell, in the session's folder; the agent passes what happened as JSON on its input")));
    const to = field2(d.timeout ? String(d.timeout) : "", t("the agent's own"), (v) => { d.timeout = Math.max(0, parseInt(v, 10) || 0); });
    to.inputMode = "numeric";
    to.classList.add("lib-hooktimeout");
    ed.append(...field(t("Timeout (seconds)"), to));
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    ed.append(err);

    function drawAgents() {
      agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "hooks", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: hookBlocked(d), all: true }));
    }
    function draw() {
      evBtn.replaceChildren(el("span", "", hookEventLabel(d)), svg(CHEV, 11, 1.6));
      slot.replaceChildren();
      if (d.event.includes(":")) {
        const m = field2(d.matcher, t("every tool"), (v) => { d.matcher = v.trim(); });
        m.classList.add("mono", "lib-hookmatcher");
        slot.append(...field(t("Matcher"), m, t("The agent's own matcher, as its hooks file has it; empty for all")));
      } else if (narrowsOf(d.event)) {
        const tools = toolEvent(d.event);
        const opts = narrowsOf(d.event);
        const mb = el("button", "sess-pick lib-menu " + (tools ? "lib-hooktool" : "lib-hookstart"));
        mb.type = "button";
        mb.setAttribute("aria-haspopup", "menu");
        mb.setAttribute("aria-expanded", "false");
        // one written by hand into library.json shows as it is
        mb.append(el("span", "", opts.find(([v]) => v === d.matcher)?.[1] || d.matcher), svg(CHEV, 11, 1.6));
        const title = tools ? "For which tools" : "At which starts";
        mb.onclick = (e) => {
          e.stopPropagation();
          // an agent that can't run it at just those greys, saying why,
          // and is left out when it is saved
          openProtoMenu(mb, opts.map(([v, n]) => ({ v, name: n, literalName: true, note: "" })), d.matcher, (v) => { d.matcher = v; draw(); }, title);
        };
        slot.append(...field(t(title), mb, t("Each agent's own names for them")));
      }
      drawAgents();
    }
    draw();

    const bar = el("div", "bar");
    if (h) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(h.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("hooks/remove", { name: h.name }, t("{name} is out of the library and the agents it was given to", { name: h.name }))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        const hook = { name: d.name, description: d.description.trim(), event: d.event, matcher: d.matcher, command: d.command, timeout: d.timeout, agents: d.agents.filter((id) => !hookBlocked(d)(agentOf(id) || { id })) };
        take(await api("library/hooks/save", { old: h ? h.name : "", hook }));
        report(lib.result, h ? t("{name} saved", { name: d.name }) : "");
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(h ? t("Save") : t("Add"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    if (!h) requestAnimationFrame(() => name.focus());
  }

  function confirmRemoveEveryHook(some) {
    const hooks = (some || lib.hooks || []).slice(), names = hooks.map((x) => x.name), n = names.length;
    confirmRemoveEvery("hooks", names, !some ? t("Remove all {n} hooks?", { n }) : n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {n} hooks?", { n }), [
      takenFrom(hooks),
      t("Hooks your agents have that aren't in the library stay as they are, and so does one you changed in an agent's file."),
    ], !!some);
  }

  // every subagent, or those picked: out of the library, and each file
  // magpie wrote of one out of its agents, as the editor's Remove takes one
  function confirmRemoveEverySubagent(some) {
    const subs = (some || lib.subagents || []).slice(), names = subs.map((x) => x.name), n = names.length;
    confirmRemoveEvery("subagents", names, !some ? t("Remove all {count} subagents?", { count: n }) : n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {count} subagents?", { count: n }), [
      takenFrom(subs),
      t("Subagents your agents have that aren't in the library stay as they are, and so does one you changed in an agent's file."),
    ], !!some);
  }

  // ---------- subagents ----------

  // A subagent (#2283, chuanchinatest) is a helper with a prompt of its
  // own that an agent hands a task to. It is kept once and written into
  // each agent picked, as that agent's own file in its own folder and
  // shape (subagents.go). Its skills and MCP servers go only into the
  // files that can name them: skills into Claude Code's, servers into
  // Claude Code's and Droid's. Every other agent gets its prompt alone.
  // Its model goes only into Codex's role file (luckymanjc on Discord: a
  // routing group named for a subagent, which ran on its lead's model).
  // Its effort goes into Claude Code's file and Codex's role file
  // (xuanbo1889245 on X: one left to the agent ran at its default, and
  // spent more tokens than it needed).
  const subagentAgentOf = (id) => (lib.subagentAgents || []).find((x) => x.id === id);
  const subagentAgents = () => [...shownAgents(), ...elsewhereAgents()].filter((a) => subagentAgentOf(a.id));
  // why a can't be given a subagent, or ""
  const subagentBlocked = (a) => {
    const sa = subagentAgentOf(a.id);
    if (!sa || sa.no) return sa?.wsl ? sa.no : t("{agent} reads no subagents magpie can write", { agent: a.name });
    return "";
  };
  // the agents of all that take what s binds, by kind: who can't bind them
  const unbound = (all, ids, kind) => all.filter((a) => ids.includes(a.id) && !subagentBlocked(a) && !subagentAgentOf(a.id)[kind]);
  // whether an agent of kind runs model id, as its file is given it
  // (library's claudeModelOK, codexModelOK, openCodeModelOK; which
  // providers an OpenCode has is read where it is written)
  const claudeModel = (id) => ["opus", "sonnet", "haiku", "fable", "inherit"].includes(id) || id.startsWith("claude-");
  function modelRuns(kind, id) {
    const [p, m] = id.includes("/") ? [id.slice(0, id.indexOf("/")), id.slice(id.indexOf("/") + 1)] : ["", ""];
    if (kind === "claude") return claudeModel(id);
    if (kind === "opencode") return !!(p && m);
    if (kind === "codex") return !claudeModel(id) && (!id.includes("/") || !!(p && m) && (p === "group" || (lib.subagentModels || []).some((x) => x.id.startsWith(p + "/"))));
    return false;
  }
  // the agents of all that ids ticks that won't run model on their own file
  const modelUnbound = (all, ids, model) => all.filter((a) => ids.includes(a.id) && !subagentBlocked(a) && !(subagentAgentOf(a.id).model && modelRuns(a.id.split("@")[0], model)));
  // the name of a model a subagent may run on, its id when it is no longer one
  const subagentModelName = (id) => (lib.subagentModels || []).find((m) => m.id === id)?.name || id;
  function subagentLine(s) {
    const parts = [];
    if (s.model) parts.push(t("Model: {name}", { name: subagentModelName(s.model) }));
    if (s.effort) parts.push(t("Effort: {level}", { level: effortName({ value: s.effort }) }));
    if (s.skills?.length) parts.push(t("Skills: {names}", { names: s.skills.join(", ") }));
    if (s.mcp?.length) parts.push(t("MCP servers: {names}", { names: s.mcp.join(", ") }));
    return parts.join(" · ");
  }

  function renderSubagents(body) {
    body.append(intro(t("A subagent is a helper with a prompt of its own that an agent hands a task to — a reviewer, a test writer. Add it once and magpie writes it into each agent you pick, as that agent's own subagent file.")));
    const all = subagentAgents();
    const subs = lib.subagents || [];
    pickingFor("subagents", subs);
    body.append(subagentFind());
    if (!subs.length) {
      body.append(empty(t("No subagents in the library yet"), t("Add one, and pick the agents that can hand it a task."), button(t("＋ Add a subagent"), "action", () => editSubagent(null))));
    } else {
      // several taken out at once (chenxiang on Discord), as hooks are
      if (subs.length > 1) {
        const rh = el("div", "row-head lib-subagenthead");
        // one agent's on or off at once (chenxiang on Discord), as the
        // skills' and servers'
        rh.append(el("span", "label", t("In the library")), el("span", "grow"), byAgentRows("subagents").length ? byAgentButton("subagents") : "", pickButton("subagents"), removeEveryButton("subagents"));
        body.append(rh);
      }
      const list = el("div", "list lib-list");
      const shown = onlyBundle("subagents", [...subs]).sort((a, b) => a.name.localeCompare(b.name));
      list.append(...shown.map((s) => subagentRow(s, all)));
      // the check's reminder, once, when a row has its tag (gandli on X)
      const scanHint = el("div", "lib-scanlisthint-wrap");
      scanHint.hidden = true;
      withCheck((c) => c.subagents.listHint(lib, scanHint, shown.map((s) => s.name)));
      body.append(...bundleBar("subagents"), scanHint, list);
      if (picking) body.append(pickBar(all));
      const after = el("div", "after-list");
      after.append(button(t("＋ Add subagent"), "", () => editSubagent(null)));
      body.append(after);
    }
    // what each agent does with what a subagent binds: said only when one
    // binds something that an agent it is given to can't
    const given = (kind) => [...new Set(subs.filter((s) => s[kind]?.length).flatMap((s) => unbound(all, s.agents || [], kind)))];
    const noSkills = given("skills"), noMCP = given("mcp");
    const noModel = [...new Set(subs.filter((s) => s.model).flatMap((s) => modelUnbound(all, s.agents || [], s.model)))];
    if (noSkills.length) body.append(el("p", "lib-aside lib-subagents-noskills", t("{agents} can't bind skills to a subagent: theirs gets its prompt, and every skill the agent has.", { agents: noSkills.map((a) => a.name).join(", ") })));
    if (noMCP.length) body.append(el("p", "lib-aside lib-subagents-nomcp", t("{agents} can't bind MCP servers to a subagent: theirs gets its prompt, and every server the agent has.", { agents: noMCP.map((a) => a.name).join(", ") })));
    if (noModel.length) body.append(el("p", "lib-aside lib-subagents-nomodel", t("{agents} can't be given a subagent's model: theirs runs on the model the agent picks.", { agents: noModel.map((a) => a.name).join(", ") })));
    // Cursor's app reads ~/.cursor/agents; its cursor-agent CLI reads
    // only a project's .cursor/agents
    if (subs.some((s) => s.agents?.includes("cursor"))) body.append(el("p", "lib-aside lib-subagents-cursor", t("The Cursor app has these subagents; its cursor-agent command reads only a project's own .cursor/agents.")));
    const skip = all.filter((a) => subagentAgentOf(a.id).no);
    if (skip.length) body.append(el("p", "lib-aside lib-subagents-no", t("magpie can't give subagents to {agents} yet: their chips are greyed, and say why.", { agents: skip.map((a) => a.name).join(", ") })));
    body.append(...asleepAsides(all.filter((a) => a.asleep)));
    if (!agentless() && (subs.length || lib.projects.length)) renderProjects(body, "subagents");
    body.append(...nativeSection("subagent"));
  }

  // subagents from a repository (CHENGJIAHEGOXIS on X): a link to one,
  // a folder or a file in one, or a folder here; each Markdown file with
  // a name and a description is one (library/subagent_import.go)
  let saProbe = null;    // { source, found, pick:Set, agents, filter } or { source, error }
  let saProbing = false;
  const saPickable = (x) => !x.state || x.state === "update";

  function subagentFind() {
    const card = el("div", "list lib-card lib-install lib-safind");
    const line = el("div", "lib-find");
    const inp = el("input");
    inp.type = "text";
    inp.dataset.lib = "sasource";
    inp.placeholder = t("owner/repo, a GitHub or GitLab link, any git repository's address, or a folder on this computer");
    inp.spellcheck = false;
    inp.autocomplete = "off";
    inp.value = saProbe?.source || "";
    const go = button(saProbing ? t("Looking…") : t("Find subagents"), "action", () => find());
    go.disabled = saProbing;
    if (saProbing) go.classList.add("busy");
    inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") find(); else if (e.key === "Escape" && saProbe) { saProbe = null; render(); } };
    line.append(glyph(GLYPH.search, "lib-mini"), inp, go);
    card.append(line);
    async function find() {
      const src = inp.value.trim();
      if (!src || saProbing) return;
      saProbing = true;
      saProbe = { source: src };
      render();
      try {
        const f = await api("library/subagents/probe", { source: src });
        const fresh = f.candidates.filter(saPickable);
        saProbe = { source: src, found: f, pick: new Set((fresh.length <= 3 ? fresh : []).map((c) => c.path)), agents: chosenOf(subagentAgents().filter((a) => !subagentBlocked(a))).map((a) => a.id), filter: "" };
      } catch (e) {
        saProbe = { source: src, error: e.message };
      }
      saProbing = false;
      render();
    }
    if (saProbe?.error) card.append(el("div", "lib-err", saProbe.error));
    if (saProbe?.found) card.append(subagentPicks(saProbe));
    return card;
  }

  function subagentPicks(p) {
    const box = el("div", "lib-probe");
    const c = p.found.candidates;
    const left = (p.found.left || []).map((x) => el("div", "lib-none lib-left", t("{path} left out: {error}", { path: x.path, error: x.error })));
    const head = el("div", "lib-probehead");
    const src = p.found.kind === "github" ? "github.com/" + p.found.source.replace(/^https?:\/\/(www\.)?github\.com\//, "")
      : p.found.kind === "git" ? p.found.source.replace(/^https:\/\//, "") : tilde(p.found.source);
    head.append(el("span", "note", c.length === 1 ? t("1 subagent in {src}", { src }) : t("{count} subagents in {src}", { count: c.length, src })));
    head.append(el("span", "grow"));
    const fresh = c.filter(saPickable);
    if (fresh.length > 1) {
      const allOn = fresh.every((x) => p.pick.has(x.path));
      head.append(button(allOn ? t("Select none") : t("Select all"), "", () => { for (const x of fresh) allOn ? p.pick.delete(x.path) : p.pick.add(x.path); render(); }));
    }
    box.append(head);
    if (c.length > 8) {
      const f = el("input", "lib-filter");
      f.type = "text";
      f.dataset.lib = "safilter";
      f.placeholder = t("Filter…");
      f.value = p.filter;
      f.oninput = () => { p.filter = f.value; drawList(); };
      f.onkeydown = (e) => e.stopPropagation();
      box.append(f);
    }
    const list = el("div", "lib-picks");
    // the skill check of each one's prompt, before it is imported
    const scanHint = el("div", "lib-scanpickhint-wrap");
    scanHint.hidden = true;
    const scans = c.filter((x) => x.scan && saPickable(x)).map((x) => x.scan);
    if (scans.length) withCheck((k) => k.pickHint(scanHint, scans));
    box.append(scanHint);
    const drawList = () => {
      list.replaceChildren();
      const q = p.filter.toLowerCase();
      for (const x of c) {
        if (q && !(x.name + " " + x.description + " " + x.path).toLowerCase().includes(q)) continue;
        const r = el("label", "lib-pick lib-sapick" + (saPickable(x) ? "" : " dim"));
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = p.pick.has(x.path);
        cb.disabled = !saPickable(x);
        cb.onchange = () => { if (cb.checked) p.pick.add(x.path); else p.pick.delete(x.path); syncGo(); };
        const w = el("span", "who");
        w.append(el("span", "name mono", x.as || x.name), el("span", "sub", x.description));
        r.append(cb, w);
        if (x.state === "have") r.append(tag(t("in the library"), ""));
        else if (x.state === "update") r.append(tag(t("Changed upstream"), "lib-as", t("Importing it again updates its description and prompt, and keeps its agents.")));
        else if (x.state === "edited") r.append(tag(t("Changed here"), "lib-as", t("You changed it here, so importing it again leaves it as it is.")));
        else if (x.as) r.append(tag(t("adds as {name}", { name: x.as }), "lib-as", t("The library has another subagent called {name}. This one goes in beside it as {as}.", { name: x.name, as: x.as })));
        list.append(r);
        if (x.scan && saPickable(x)) withCheck((k) => k.pickTag(x.scan, r));
      }
    };
    drawList();
    box.append(list, ...left);
    if (!c.length) return box;
    const foot = el("div", "lib-probefoot");
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(subagentAgents(), p.agents, sheetPick(agentsBox, "subagents", (n) => { p.agents = n; drawAgents(); }), { names: false, all: true, blocked: subagentBlocked }));
    drawAgents();
    foot.append(el("span", "note", t("for")), agentsBox, el("span", "grow"));
    foot.append(button(t("Cancel"), "", () => { saProbe = null; render(); }));
    const go = button("", "primary", async () => {
      go.disabled = true;
      go.textContent = t("Importing…");
      if (await change("subagents/import", { source: p.source, paths: [...p.pick], agents: p.agents.filter((id) => !subagentBlocked(agentOf(id) || { id })) })) { saProbe = null; render(); }
      else { go.disabled = false; syncGo(); }
    });
    const syncGo = () => { const n = p.pick.size; go.textContent = n === 1 ? t("Import 1 subagent") : t("Import {count} subagents", { count: n }); go.disabled = !n; };
    syncGo();
    foot.append(go);
    box.append(foot);
    return box;
  }

  function subagentRow(s, all) {
    const row = el("div", "row lib-row click lib-subagent");
    const who = el("div", "who");
    const nm = el("div", "name mono", s.name);
    who.append(withPlugin(nm, s, "subagents"));
    // what the skill check found in its prompt (gandli on X)
    if (!picking) withCheck((c) => c.subagents.rowTag(s.name, lib, nm, () => editSubagent(s)));
    who.append(el("div", "lib-subagentdesc", s.description));
    const line = subagentLine(s);
    if (line) who.append(el("div", "sub lib-subagentuses", line));
    row.append(glyph(GLYPH.subagent), who,
      agentChips(all, s.agents, chipsChange("subagents/agents", s.name, "subagents", (x) => subagentRow(x, all)), { problems: s.problems, blocked: subagentBlocked, all: true }));
    if (picking) return pickRow(row, s.name);
    row.onclick = () => editSubagent(s);
    row.title = t("Edit {name}", { name: s.name });
    return row;
  }

  // a menu of names to tick, for a subagent's skills or servers: the app
  // menu, never a <select>
  function namesPick(cls, names, d, key, head, find) {
    const b = el("button", "sess-pick lib-menu " + cls);
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const draw = () => b.replaceChildren(el("span", "", d[key].length ? d[key].join(", ") : t("None")), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      const opts = [{ v: "", name: t("None"), literalName: true, note: "", always: true }, ...names.map((n) => ({ v: n, name: n, literalName: true, note: "" }))];
      openProtoMenu(b, opts, d[key], (v) => { d[key] = v; draw(); }, head, "", "left", true, names.length > 8 ? find : "");
    };
    draw();
    if (!names.length) b.disabled = true;
    return b;
  }

  // the model a subagent runs on, in the model picker: the agent's pick
  // ("") or one of the models and routing groups Codex lists; one its
  // front matter named (Claude Code's sonnet, an OpenCode provider's) or
  // one Codex no longer lists stays, as the picker's current value. It is
  // the front matter's model too, one value (library's liftModel)
  function modelPick(d, changed) {
    const b = modelButton("lib-menu lib-subagentmodel", { value: d.model || "", models: lib.subagentModels || [],
      name: d.model ? subagentModelName(d.model) : t("Picked by the agent"),
      extras: [{ value: "", label: t("Picked by the agent"), icon: "generic" }],
      onPick: (v) => { d.model = v; b.replaceWith(modelPick(d, changed)); changed(); } });
    return b;
  }

  // the effort a subagent runs at, from the app menu: the agent's own ("")
  // or a level both Claude Code's agent file and Codex's role take
  // (library.SubagentEfforts)
  const SUBAGENT_EFFORTS = ["low", "medium", "high", "xhigh", "max"];
  function effortPick(d, changed) {
    const b = el("button", "sess-pick lib-menu lib-subagenteffort");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const draw = () => b.replaceChildren(el("span", "", d.effort ? effortName({ value: d.effort }) : t("Picked by the agent")), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      const opts = [{ v: "", name: t("Picked by the agent"), literalName: true, note: "", always: true },
        ...SUBAGENT_EFFORTS.map((v) => ({ v, name: effortName({ value: v }), literalName: true, note: "" }))];
      openProtoMenu(b, opts, d.effort, (v) => { d.effort = v; draw(); changed(); }, "Effort", "", "left", false, "");
    };
    draw();
    return b;
  }
  // the efforts Codex runs a subagent's model at, its own or the Agents
  // page's for every subagent; null when the lead picks it, or the
  // catalog doesn't say
  const codexEfforts = (d) => {
    const id = d.model || lib.codexSubagentModel;
    const m = id && (lib.subagentModels || []).find((x) => x.id === id);
    return m?.efforts?.length ? m : null;
  };

  // whose words a subagent's front matter is in, from the app menu: the
  // agents whose files take it (library/subagent_front.go), each brand's
  // own name
  const FRONT_SHAPES = { claude: "Claude Code", opencode: "OpenCode" };
  function frontShapePick(d) {
    const b = el("button", "sess-pick lib-menu lib-subagentshape");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const draw = () => b.replaceChildren(el("span", "", FRONT_SHAPES[d.shape]), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      const opts = Object.entries(FRONT_SHAPES).map(([v, name]) => ({ v, name, literalName: true, note: "" }));
      openProtoMenu(b, opts, d.shape, (v) => { d.shape = v; draw(); }, "Front matter", "", "left", false, "");
    };
    draw();
    return b;
  }

  function editSubagent(s) {
    const all = subagentAgents();
    const d = s ? { name: s.name, description: s.description, prompt: s.prompt, model: s.model || "", effort: s.effort || "", skills: [...(s.skills || [])], mcp: [...(s.mcp || [])], agents: [...(s.agents || [])], file: s.file || "" }
      : { name: "", description: "", prompt: "", model: "", effort: "", skills: [], mcp: [], agents: chosenOf(all.filter((a) => !subagentBlocked(a))).map((a) => a.id), file: "" };
    // the rest of its front matter, each key as written (an import's
    // mode, model…), in the words of the agent it is for
    d.front = (s?.front || []).map((e) => e.yaml).join("\n");
    d.shape = FRONT_SHAPES[s?.shape] ? s.shape : "claude";
    const frontWas = d.front, shapeWas = d.shape;
    const ed = el("div", "editor lib-editor lib-subagentedit");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.subagent), el("b", "", s ? s.name : t("New subagent")));
    ed.append(head);
    // its check (skillcheck.js): what its prompt tells an agent to do
    const check = el("div", "lib-scanbox");
    if (s) ed.append(check);
    const err = el("div", "editor-error");
    // a file of the user's own's example follows the name
    let own = null;
    const ownExample = () => "~/code/agents/" + (d.name || "reviewer") + ".md";
    const name = field2(d.name, t("e.g. code-reviewer"), (v) => { d.name = v.trim(); if (own) own.placeholder = ownExample(); });
    name.classList.add("mono");
    ed.append(...field(t("Name"), name, t("Lowercase letters, digits and -; it is the file's name in each agent")));
    const box = (cls, value, placeholder, rows, max, onEnter) => {
      const ta = el("textarea", "lib-text small " + cls);
      ta.value = value;
      ta.placeholder = placeholder;
      ta.spellcheck = false;
      ta.rows = rows;
      ta.maxLength = max;
      ta.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (onEnter && e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
      autosize(ta, rows * 20);
      return ta;
    };
    // one paragraph, as every agent reads it (library.SaveSubagent joins
    // its lines), so Enter saves; the prompt's Enter is a new line
    const desc = box("lib-subagentdescin", d.description, t("e.g. Reviews a diff for bugs. Use after code changes."), 2, 1000, true);
    desc.oninput = () => { d.description = desc.value; };
    ed.append(...field(t("Description"), desc, t("What it does and when to use it: the agent reads this to decide when to hand it a task")));
    const prompt = box("lib-subagentprompt", d.prompt, t("You are a careful code reviewer…"), 6, 100000, false);
    prompt.oninput = () => { d.prompt = prompt.value; };
    ed.append(...field(t("Prompt"), prompt, t("What the subagent is told before its task")));

    // what the skills and servers reach, said under each: the agents
    // picked that can't bind them
    const skillsHint = el("div", "hint lib-subagenthint-skills"), mcpHint = el("div", "hint lib-subagenthint-mcp"), modelHint = el("div", "hint lib-subagenthint-model"), effortHint = el("div", "hint lib-subagenthint-effort");
    const skills = namesPick("lib-subagentskills", lib.skills.map((x) => x.name), d, "skills", "Skills", "Find a skill");
    const servers = namesPick("lib-subagentmcp", lib.servers.map((x) => x.name), d, "mcp", "MCP servers", "Find a server");
    const withHint = ([l, w], h) => { w.append(h); return [l, w]; };
    ed.append(...withHint(field(t("Model"), modelPick(d, () => drawHints())), modelHint));
    ed.append(...withHint(field(t("Effort"), effortPick(d, () => drawHints())), effortHint));
    ed.append(...withHint(field(t("Skills"), skills), skillsHint));
    ed.append(...withHint(field(t("MCP servers"), servers), mcpHint));
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    // the file it is kept in on this computer (JonahFu on X): to open, or
    // to hand an agent to edit; magpie takes an edit there in
    if (s?.path) {
      const where = el("div", "lib-rulefile lib-subagentfile");
      where.append(pathLink(s.path), copyBtn(s.path, t("Path")));
      const [fl, fw] = field(t("Kept in"), where, t("Edit it in any editor or agent: magpie takes the change in and gives it to the agents"));
      if (s.fileError) fw.append(el("div", "lib-signin-err lib-subagentfile-err", s.fileError));
      ed.append(fl, fw);
    }
    // a file of the user's own, in a git repository say: rarely, so under
    // Advanced, open while it is
    if (!s?.bundle) {
      const [more, inner] = advFold({ cls: "advanced lib-subagentmore", editor: true, open: !!d.file || !!d.front });
      // its front matter (chenxiang on Discord), a YAML box as the
      // prompt's: a key's value can be a list or a map; the keys no
      // agent's file is given, said under it while it is as saved
      const front = el("div", "lib-subagentfront");
      const fbox = box("lib-subagentfrontin", d.front, "model: sonnet\ncolor: blue", 3, 20000, false);
      const left = s?.frontLeft?.length ? el("div", "hint lib-subagentfront-left", t("Not written into the agents' files: {keys}", { keys: s.frontLeft.join(", ") })) : null;
      fbox.oninput = () => { d.front = fbox.value; if (left) left.hidden = d.front !== frontWas; };
      front.append(frontShapePick(d), fbox);
      if (left) front.append(left);
      inner.append(...field(t("Front matter"), front));
      own = field2(d.file, ownExample(), (v) => { d.file = v; });
      own.classList.add("mono", "lib-subagentownfile");
      inner.append(...field(t("Keep in a file of your own"), own, t("A Markdown file anywhere, in a git repository say. One there already is what the subagent says.")));
      ed.append(more);
    }
    ed.append(err);
    function drawHints() {
      const sk = unbound(all, d.agents, "skills"), mc = unbound(all, d.agents, "mcp");
      skillsHint.textContent = !lib.skills.length ? t("The library has no skills yet") : sk.length ? t("Not bound for {agents}: theirs uses every skill the agent has", { agents: sk.map((a) => a.name).join(", ") }) : "";
      mcpHint.textContent = !lib.servers.length ? t("The library has no MCP servers yet") : mc.length ? t("Not bound for {agents}: theirs uses every server the agent has", { agents: mc.map((a) => a.name).join(", ") }) : "";
      // who runs it on the model set, and who doesn't: Codex's subagent
      // model on the Agents page takes the place of every subagent's
      const mo = modelUnbound(all, d.agents, d.model);
      const held = d.model && lib.codexSubagentModel && d.agents.includes("codex");
      modelHint.textContent = !d.model ? t("Each agent runs it on the model it picks for a subagent") : [
        mo.length ? t("Not set for {agents}: theirs runs on the model the agent picks", { agents: mo.map((a) => a.name).join(", ") }) : "",
        held ? t("Codex's subagent model on the Agents page is set, and takes the place of this one") : ""].filter(Boolean).join(" · ");
      // who runs it at the effort set, and a level Codex's model lacks,
      // which saving refuses (gui's codexSubagentEffort)
      const ef = unbound(all, d.agents, "effort"), cm = d.effort && d.agents.includes("codex") && codexEfforts(d);
      effortHint.textContent = !d.effort ? "" : [
        ef.length ? t("Not set for {agents}: theirs runs at the effort the agent picks", { agents: ef.map((a) => a.name).join(", ") }) : "",
        cm && !cm.efforts.includes(d.effort) ? t("Codex runs {model} at {levels} only, and won't start it at this one", { model: cm.name, levels: cm.efforts.map((v) => effortName({ value: v })).join(", ") }) : ""].filter(Boolean).join(" · ");
    }
    function drawAgents() {
      agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "subagents", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: subagentBlocked, all: true }));
      drawHints();
    }
    drawAgents();

    const bar = el("div", "bar");
    if (s) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(s.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("subagents/remove", { name: s.name }, t("{name} is out of the library and the agents it was given to", { name: s.name }))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        const subagent = { name: d.name, description: d.description.trim(), prompt: d.prompt, model: d.model, effort: d.effort, skills: d.skills, mcp: d.mcp, agents: d.agents.filter((id) => !subagentBlocked(agentOf(id) || { id })), file: d.file.trim() };
        // the front matter only when it changed: left alone, it is kept
        // as it was (library.SaveSubagent)
        const req = { old: s ? s.name : "", subagent };
        if (d.front !== frontWas || d.shape !== shapeWas && d.front.trim()) { req.frontText = d.front; subagent.shape = d.shape; }
        take(await api("library/subagents/save", req));
        // a key typed that no agent's file is given, said with the save
        const kept = (lib.subagents || []).find((x) => x.name === d.name)?.frontLeft || [];
        const said = s ? t("{name} saved", { name: d.name }) : "";
        report(lib.result, req.frontText !== undefined && kept.length ? [t("{name} saved", { name: d.name }), t("Not written into the agents' files: {keys}", { keys: kept.join(", ") })].join(" · ") : said);
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(s ? t("Save") : t("Add"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    if (s) withCheck((c) => c.subagents.viewSection(s.name, check));
    if (!s) requestAnimationFrame(() => name.focus());
  }

  // ---------- slash commands ----------

  // A slash command (miantiao_me on X) is a prompt typed as /name in an
  // agent: the words after the name go where it says $ARGUMENTS, and the
  // first, second… of them where it says $1, $2…. It is kept once and
  // written into each agent picked, as that agent's own command file in
  // its own folder and shape (commands.go). Codex is listed, greyed: it
  // reads custom prompts no more.
  const commandAgentOf = (id) => (lib.commandAgents || []).find((x) => x.id === id);
  const commandAgents = () => shownAgents().filter((a) => commandAgentOf(a.id));
  // why a can't be given a slash command, or ""
  const commandBlocked = (a) => {
    const ca = commandAgentOf(a.id);
    if (ca && !ca.no) return "";
    if (ca?.wsl) return t("magpie gives slash commands only to agents on this computer, not yet to {agent} in WSL", { agent: a.name });
    if (a.id === "codex") return t("Codex reads custom prompts no more: its skills took their place");
    return t("{agent} reads no slash commands magpie can write", { agent: a.name });
  };
  // a prompt that takes words by their place ($1, $2…; $0 is none)
  const usesArgs = (p) => /\$(?!0(?![0-9]))[0-9]+/.test(p || "");
  // the agents of ids that take only $ARGUMENTS
  const noArgs = (all, ids) => all.filter((a) => ids.includes(a.id) && !commandBlocked(a) && !commandAgentOf(a.id).args);

  function renderCommands(body) {
    body.append(intro(t("A slash command is a prompt you type as /name in an agent. Add it once and magpie writes it into each agent you pick, as that agent's own command.")));
    const all = commandAgents();
    const cmds = lib.commands || [];
    body.append(commandFind());
    if (!cmds.length) {
      body.append(empty(t("No slash commands in the library yet"), t("Add one, and pick the agents that get it."), button(t("＋ Add a slash command"), "action", () => editCommand(null))));
    } else {
      const list = el("div", "list lib-list");
      list.append(...[...cmds].sort((a, b) => a.name.localeCompare(b.name)).map((c) => commandRow(c, all)));
      // the check's reminder, once, when a row has its tag (gandli on X)
      const scanHint = el("div", "lib-scanlisthint-wrap");
      scanHint.hidden = true;
      withCheck((k) => k.commands.listHint(lib, scanHint, cmds.map((c) => c.name)));
      body.append(scanHint, list);
      const after = el("div", "after-list");
      after.append(button(t("＋ Add slash command"), "", () => editCommand(null)));
      body.append(after);
    }
    const noPlace = [...new Set(cmds.filter((c) => usesArgs(c.prompt)).flatMap((c) => noArgs(all, c.agents || [])))];
    if (noPlace.length) body.append(el("p", "lib-aside lib-commands-noargs", t("{agents} take only $ARGUMENTS, all the words at once: a command that uses $1, $2… isn't written for them.", { agents: noPlace.map((a) => a.name).join(", ") })));
    const skip = all.filter((a) => commandAgentOf(a.id).no);
    if (skip.length) body.append(el("p", "lib-aside lib-commands-no", t("magpie can't give slash commands to {agents}: their chips are greyed, and say why.", { agents: skip.map((a) => a.name).join(", ") })));
  }

  // the slash commands the user already made in their agents (miantiao_me
  // on X: "can the ones I made in Pi be imported?"), each agent's own
  // files read as magpie's (library/command_import.go); importing keeps
  // each file as it is, the agents it came from ticked
  let cmdProbe = null;    // { found, pick:Set, filter } or { error }
  let cmdProbing = false;
  const cmdPickable = (x) => x.state !== "taken";

  function commandFind() {
    const card = el("div", "list lib-card lib-install lib-cmdfind");
    const line = el("div", "lib-find");
    const go = button(cmdProbing ? t("Looking…") : t("Find in agents"), "action", () => find());
    go.disabled = cmdProbing;
    if (cmdProbing) go.classList.add("busy");
    line.append(glyph(GLYPH.search, "lib-mini"), el("span", "lib-findnote", t("Slash commands you made in your agents")), go);
    card.append(line);
    async function find() {
      if (cmdProbing) return;
      cmdProbing = true;
      cmdProbe = null;
      render();
      try {
        const f = await api("library/commands/probe", {});
        // ticked: each new name's first, one of those saying different things
        const pick = new Set(), names = new Set();
        for (const x of f.candidates) if (!x.state && !names.has(x.name)) { names.add(x.name); pick.add(x.path); }
        cmdProbe = { found: f, pick, filter: "" };
      } catch (e) {
        cmdProbe = { error: e.message };
      }
      cmdProbing = false;
      render();
    }
    if (cmdProbe?.error) card.append(el("div", "lib-err", cmdProbe.error));
    if (cmdProbe?.found) card.append(commandPicks(cmdProbe));
    return card;
  }

  function commandPicks(p) {
    const box = el("div", "lib-probe");
    const c = p.found.candidates;
    const left = (p.found.left || []).map((x) => el("div", "lib-none lib-left", t("{path} left out: {error}", { path: tilde(x.path), error: x.error })));
    const head = el("div", "lib-probehead");
    head.append(el("span", "note", !c.length ? t("No slash commands of your own in your agents") : c.length === 1 ? t("1 slash command in your agents") : t("{count} slash commands in your agents", { count: c.length })));
    head.append(el("span", "grow"));
    if (!c.length) {
      head.append(button(t("Close"), "", () => { cmdProbe = null; render(); }));
      box.append(head, ...left);
      return box;
    }
    box.append(head);
    if (c.length > 8) {
      const f = el("input", "lib-filter");
      f.type = "text";
      f.dataset.lib = "cmdfilter";
      f.placeholder = t("Filter…");
      f.value = p.filter;
      f.oninput = () => { p.filter = f.value; drawList(); };
      f.onkeydown = (e) => e.stopPropagation();
      box.append(f);
    }
    const list = el("div", "lib-picks");
    // the skill check of each one's prompt, before it is imported
    const scanHint = el("div", "lib-scanpickhint-wrap");
    scanHint.hidden = true;
    const scans = c.filter((x) => x.scan && cmdPickable(x)).map((x) => x.scan);
    if (scans.length) withCheck((k) => k.pickHint(scanHint, scans));
    box.append(scanHint);
    const drawList = () => {
      list.replaceChildren();
      const q = p.filter.toLowerCase();
      for (const x of c) {
        const from = x.agents.map((id) => agentOf(id)?.name || id).join(" · ");
        if (q && !(x.name + " " + x.description + " " + from).toLowerCase().includes(q)) continue;
        const r = el("label", "lib-pick lib-cmdpick" + (cmdPickable(x) ? "" : " dim"));
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = p.pick.has(x.path);
        cb.disabled = !cmdPickable(x);
        cb.onchange = () => {
          if (cb.checked) {
            // one of those called the same
            for (const y of c) if (y.name === x.name) p.pick.delete(y.path);
            p.pick.add(x.path);
          } else p.pick.delete(x.path);
          drawList();
          syncGo();
        };
        const w = el("span", "who");
        w.append(el("span", "name mono", "/" + x.name));
        if (x.description) w.append(el("span", "sub", x.description));
        w.append(el("span", "sub lib-cmdfrom", from));
        r.append(cb, w);
        if (x.state === "taken") r.append(tag(t("Name taken"), "lib-as", t("The library has another slash command called /{name}, so this one stays in the agent as it is.", { name: x.name })));
        else if (x.clash) r.append(tag(t("Differs by agent"), "lib-as", t("/{name} says something else in another agent: pick one.", { name: x.name })));
        else if (x.state === "same") r.append(tag(t("in the library"), "", t("The library has it saying the same: importing it gives it to these agents too.")));
        list.append(r);
        if (x.scan && cmdPickable(x)) withCheck((k) => k.pickTag(x.scan, r));
      }
    };
    drawList();
    box.append(list, ...left);
    const foot = el("div", "lib-probefoot");
    foot.append(el("span", "grow"), button(t("Cancel"), "", () => { cmdProbe = null; render(); }));
    const go = button("", "primary", async () => {
      go.disabled = true;
      go.textContent = t("Importing…");
      if (await change("commands/import", { paths: [...p.pick] })) { cmdProbe = null; render(); }
      else { go.disabled = false; syncGo(); }
    });
    const syncGo = () => { const n = p.pick.size; go.textContent = n === 1 ? t("Import 1 slash command") : t("Import {count} slash commands", { count: n }); go.disabled = !n; };
    syncGo();
    foot.append(go);
    box.append(foot);
    return box;
  }

  function commandRow(c, all) {
    const row = el("div", "row lib-row click lib-command");
    const who = el("div", "who");
    const nm = el("div", "name mono", "/" + c.name);
    who.append(nm);
    // what the skill check found in its prompt (gandli on X)
    withCheck((k) => k.commands.rowTag(c.name, lib, nm, () => editCommand(c)));
    if (c.description) who.append(el("div", "lib-commanddesc", c.description));
    row.append(glyph(GLYPH.command), who,
      agentChips(all, c.agents, chipsChange("commands/agents", c.name, "commands", (x) => commandRow(x, all)), { problems: c.problems, blocked: commandBlocked, all: true }));
    row.onclick = () => editCommand(c);
    row.title = t("Edit {name}", { name: "/" + c.name });
    return row;
  }

  function editCommand(c) {
    const all = commandAgents();
    const d = c ? { name: c.name, description: c.description || "", prompt: c.prompt, agents: [...(c.agents || [])] }
      : { name: "", description: "", prompt: "", agents: chosenOf(all.filter((a) => !commandBlocked(a))).map((a) => a.id) };
    const ed = el("div", "editor lib-editor lib-commandedit");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.command), el("b", "", c ? "/" + c.name : t("New slash command")));
    ed.append(head);
    // its check (skillcheck.js): what its prompt tells an agent to do
    const check = el("div", "lib-scanbox");
    if (c) ed.append(check);
    const err = el("div", "editor-error");
    const name = field2(d.name, t("e.g. review"), (v) => { d.name = v.trim(); });
    name.classList.add("mono");
    ed.append(...field(t("Name"), name, t("Typed as /name: lowercase letters, digits, - and _")));
    const box = (cls, value, placeholder, rows, max, onEnter) => {
      const ta = el("textarea", "lib-text small " + cls);
      ta.value = value;
      ta.placeholder = placeholder;
      ta.spellcheck = false;
      ta.rows = rows;
      ta.maxLength = max;
      ta.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (onEnter && e.key === "Enter" && modal?.save) { e.preventDefault(); modal.save(); } };
      autosize(ta, rows * 20);
      return ta;
    };
    // one line, as the agents list it (library.SaveCommand joins its
    // lines), so Enter saves; the prompt's Enter is a new line
    const desc = box("lib-commanddescin", d.description, t("e.g. Review a diff for bugs"), 1, 1000, true);
    desc.oninput = () => { d.description = desc.value; };
    ed.append(...field(t("Description"), desc));
    const prompt = box("lib-commandprompt", d.prompt, t("Review $ARGUMENTS for bugs. Report only what is wrong."), 6, 100000, false);
    const argsHint = el("div", "hint lib-commandhint-args");
    prompt.oninput = () => { d.prompt = prompt.value; drawHint(); };
    const [pl, pw] = field(t("Prompt"), prompt, t("$ARGUMENTS is what you type after the name; $1, $2… its first, second… word"));
    pw.append(argsHint);
    ed.append(pl, pw);
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    ed.append(err);
    function drawHint() {
      const no = usesArgs(d.prompt) ? noArgs(all, d.agents) : [];
      argsHint.textContent = no.length ? t("Not written for {agents} while it uses $1, $2…: they take only $ARGUMENTS", { agents: no.map((a) => a.name).join(", ") }) : "";
    }
    function drawAgents() {
      agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "commands", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: commandBlocked, all: true }));
      drawHint();
    }
    drawAgents();

    const bar = el("div", "bar");
    if (c) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval("/" + c.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("commands/remove", { name: c.name }, t("{name} is out of the library and the agents it was given to", { name: "/" + c.name }))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        const command = { name: d.name.replace(/^\//, ""), description: d.description.trim(), prompt: d.prompt, agents: d.agents.filter((id) => !commandBlocked(agentOf(id) || { id })) };
        take(await api("library/commands/save", { old: c ? c.name : "", command }));
        report(lib.result, c ? t("{name} saved", { name: "/" + command.name }) : "");
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(c ? t("Save") : t("Add"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    if (c) withCheck((k) => k.commands.viewSection(c.name, check));
    if (!c) requestAnimationFrame(() => name.focus());
  }

  // ---------- rules ----------

  // A rule (JonahFu on X) is a Markdown file of instructions an agent reads
  // from its own folder of rules: Claude Code's ~/.claude/rules, Cline's
  // rules, Kiro CLI's steering. One kept to some files (paths) is read
  // only when the agent works on one of them, by those that can; Cline
  // reads every rule always, so it isn't given one with paths (rules.go).
  const ruleAgentOf = (id) => (lib.ruleAgents || []).find((x) => x.id === id);
  const ruleAgents = () => shownAgents().filter((a) => ruleAgentOf(a.id));
  // why a can't be given a rule, or ""
  const ruleBlocked = (a) => {
    const ra = ruleAgentOf(a.id);
    if (ra && !ra.no) return "";
    if (ra?.wsl) return t("magpie gives rules only to agents on this computer, not yet to {agent} in WSL", { agent: a.name });
    return t("{agent} reads no rules magpie can write", { agent: a.name });
  };
  // the agents of ids that read every rule always
  const noRulePaths = (all, ids) => all.filter((a) => ids.includes(a.id) && !ruleBlocked(a) && !ruleAgentOf(a.id).paths);
  const rulePaths = (v) => [...new Set(v.split("\n").map((x) => x.trim()).filter(Boolean))];

  function renderRules(body) {
    body.append(intro(t("A rule is a Markdown file of instructions an agent reads from its own folder of rules. Add it once and magpie writes it into each agent you pick.")));
    const all = ruleAgents();
    const rules = lib.rules || [];
    if (!rules.length) {
      body.append(empty(t("No rules in the library yet"), t("Add one, and pick the agents that get it."), button(t("＋ Add rule"), "action", () => editRule(null))));
    } else {
      const list = el("div", "list lib-list");
      list.append(...[...rules].sort((a, b) => a.name.localeCompare(b.name)).map((r) => ruleRow(r, all)));
      body.append(list);
      const after = el("div", "after-list");
      after.append(button(t("＋ Add rule"), "", () => editRule(null)));
      body.append(after);
    }
    const skip = all.filter((a) => ruleAgentOf(a.id).no);
    if (skip.length) body.append(el("p", "lib-aside lib-rules-no", t("magpie can't give rules to {agents}: their chips are greyed, and say why.", { agents: skip.map((a) => a.name).join(", ") })));
  }

  function ruleRow(r, all) {
    const row = el("div", "row lib-row click lib-rule");
    const who = el("div", "who");
    who.append(el("div", "name mono", r.name));
    const sub = r.paths?.length ? r.paths.join(" · ") : (r.body || "").split("\n").map((x) => x.replace(/^#+\s*/, "").trim()).find(Boolean) || "";
    if (sub) who.append(el("div", "lib-ruledesc" + (r.paths?.length ? " mono" : ""), sub));
    const sh = sharedOf("rules", r.name);
    if (sh) who.firstChild.append(" ", tag(t(sh.public ? "In the market" : "Shared"), "", sh.url));
    row.append(glyph(GLYPH.rule), who,
      agentChips(all, r.agents, chipsChange("rules/agents", r.name, "rules", (x) => ruleRow(x, all)), { problems: r.problems, blocked: ruleBlocked, all: true }));
    row.onclick = () => editRule(r);
    row.title = t("Edit {name}", { name: r.name });
    return row;
  }

  // pre: a shared rule to import (importShared), its name, paths and
  // text filled in and saved with where it came from
  function editRule(r, pre) {
    const all = ruleAgents();
    const d = r ? { name: r.name, paths: (r.paths || []).join("\n"), body: r.body, agents: [...(r.agents || [])] }
      : { name: pre?.name || "", paths: (pre?.paths || []).join("\n"), body: pre?.body || "", agents: chosenOf(all.filter((a) => !ruleBlocked(a))).map((a) => a.id) };
    const ed = el("div", "editor lib-editor lib-ruleedit");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.rule), el("b", "", r ? r.name : pre ? t("Import {name}", { name: pre.from.title || pre.name }) : t("New rule")));
    ed.append(head);
    const err = el("div", "editor-error");
    const name = field2(d.name, t("e.g. testing"), (v) => { d.name = v.trim(); });
    name.classList.add("mono");
    ed.append(...field(t("Name"), name, t("The file's name: lowercase letters, digits, - and _")));
    const box = (cls, value, placeholder, rows, max) => {
      const ta = el("textarea", "lib-text small " + cls);
      ta.value = value;
      ta.placeholder = placeholder;
      ta.spellcheck = false;
      ta.rows = rows;
      ta.maxLength = max;
      ta.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); };
      autosize(ta, rows * 20);
      return ta;
    };
    const text = box("lib-rulebody", d.body, t("e.g. Run the tests before saying a change works."), 6, 100000);
    text.oninput = () => { d.body = text.value; };
    ed.append(...field(t("Rule"), text));
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    // where each agent has it: a file to open, or to edit with an agent
    const files = el("div", "lib-rulefiles");
    for (const [id, f] of Object.entries(r?.files || {}).sort(([a], [b]) => nameOf(a).localeCompare(nameOf(b)))) {
      const line = el("div", "lib-rulefile");
      line.append(el("span", "note", nameOf(id)), pathLink(f));
      files.append(line);
    }
    if (files.childElementCount) ed.append(...field(t("Files"), files));
    // kept to some files: rarely, so under Advanced, open while it is
    const [more, inner] = advFold({ cls: "advanced lib-rulemore", editor: true, open: !!d.paths });
    const paths = box("lib-rulepaths mono", d.paths, "src/api/**/*.ts", 2, 25000);
    const pathsHint = el("div", "hint lib-rulehint-paths");
    paths.oninput = () => { d.paths = paths.value; drawHint(); };
    const [ml, mw] = field(t("Only for files"), paths, t("One glob a line. Empty: read in every conversation"));
    mw.append(pathsHint);
    inner.append(ml, mw);
    ed.append(more, err);
    function drawHint() {
      const no = rulePaths(d.paths).length ? noRulePaths(all, d.agents) : [];
      pathsHint.textContent = no.length ? t("Not written for {agents}: they read every rule in every conversation", { agents: no.map((a) => a.name).join(", ") }) : "";
    }
    function drawAgents() {
      agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "rules", (next) => { d.agents = next; drawAgents(); }), { names: true, blocked: ruleBlocked, all: true }));
      drawHint();
    }
    drawAgents();

    const bar = el("div", "bar");
    if (r) bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(r.name, "It will be removed from the library and the agents it was given to.")) return;
      if (await change("rules/remove", { name: r.name }, t("{name} is out of the library and the agents it was given to", { name: r.name }))) closeLibModal(true);
    }));
    // the rule at a link on usemagpie.ai, as saved
    if (r) bar.append(button(t("Share…"), "lib-ruleshare", async () => {
      if (modal?.dirty?.()) return status(t("Save it first: what is shared is the rule as saved"), "err");
      shareLib("rules", r.name, r.name);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        const rule = { name: d.name, paths: rulePaths(d.paths), body: d.body, agents: d.agents.filter((id) => !ruleBlocked(agentOf(id) || { id })) };
        take(await api("library/rules/save", { old: r ? r.name : "", rule, ...(pre && !r ? { from: pre.from } : {}) }));
        if (pre?.card) pre.card.imported = "rules:" + rule.name;
        report(lib.result, r ? t("{name} saved", { name: rule.name }) : pre ? t("{name} imported", { name: rule.name }) : "");
        closeLibModal(true);
        render();
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(r ? t("Save") : t("Add"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    if (!r && !pre) requestAnimationFrame(() => name.focus());
  }

  // ---------- the rules and instructions markets ----------

  // The rules and sets of instructions others shared on usemagpie.ai
  // (internal/libshare), opened from the head of their own tab, not the
  // sidebar: the tab's list gives way to the market, searched, the most
  // used or the newest first, a card each, and Back (or Escape) brings the
  // list back where it was. A card opens the item's text; Import makes a
  // rule a new one in the rule editor, to look over before it is added,
  // and a set of instructions a set of its own, off until switched on.
  // The other way, Share… in a rule's editor and on an open set puts it
  // at a link on usemagpie.ai, in the market or only for who has the link.
  const LIB_KINDS = { rules: "rules", instructions: "instructions" };
  const libMkt = {};
  for (const k of Object.keys(LIB_KINDS)) libMkt[k] = { open: false, sort: "top", q: "", page: 0, list: null, more: false, busy: null, err: "", at: 0, top: 0 };
  let libShared = null, libSharedAsked = false; // what is shared from here (libshare.Now), asked once
  const libKey = (kind, name) => kind + ":" + name;
  async function askLibShared() {
    const was = JSON.stringify(libShared);
    try { libShared = await api("library/share/state"); } catch { libShared = libShared || { shared: {}, from: {}, liked: [] }; }
    if (JSON.stringify(libShared) !== was && page && !page.hidden && lib && LIB_KINDS[tab] && !libMkt[tab].open) render();
  }
  // the share of a rule or set, once known: asked for the first time its
  // tab is drawn
  function sharedOf(kind, name) {
    if (!libSharedAsked) { libSharedAsked = true; queueMicrotask(askLibShared); }
    return libShared?.shared?.[libKey(kind, name)] || null;
  }
  const marketName = (kind) => t(kind === "rules" ? "Rules market" : "Instructions market");

  // the market's orders, site/libshares.js's: the most used this week,
  // the most new users and likes this week, the most liked, the newest
  const MKT_SORTS = [["top", "Most used"], ["hot", "Most popular"], ["liked", "Most liked"], ["new", "Newest"]];
  // a skill's installs, a repository's its skills' together
  const installsOf = (e) => (e.skills ? e.skills.reduce((n, x) => n + (x.installs || 0), 0) : e.installs || 0);
  // skills.sh's search tells each skill's installs (gandli on X): as it
  // comes, magpie's own first, then the most installed and what the search
  // finds, or the most installed first. Kept per browser, as a list's order.
  const SKILL_MKT_SORTS = [["match", "Suggested"], ["installs", "Most installed"]];
  // GitHub's search tells a repository's stars (LockUrLep on X): an order
  // of their own, while the list has some
  const BY_STARS = ["stars", "Most stars"];
  const skillMktSorts = () => (market.skills.repos?.length ? [...SKILL_MKT_SORTS, BY_STARS] : SKILL_MKT_SORTS);
  // mktSort is the market's order, picked from a menu as the Plugins
  // page's Sort is: four don't fit a narrow window side by side
  function mktSort(now, pick, sorts = MKT_SORTS) {
    const b = el("button", "pm-pop mk-sort");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    const cur = el("b");
    const show = () => {
      cur.textContent = t((sorts.find(([v]) => v === now) || sorts[0])[1]);
      b.setAttribute("aria-label", t("Sort") + ": " + cur.textContent);
    };
    show();
    b.append(cur, svg(CHEV, 10, 1.8));
    b.onclick = (e) => {
      e.stopPropagation();
      openProtoMenu(b, sorts.map(([v, name]) => ({ v, name, note: "" })), now, (v) => {
        if (v === now) return;
        now = v;
        show();
        pick(v);
      }, "Sort", "pm-sortmenu", "right");
    };
    return b;
  }
  // libShareButton is Share… in a market's head: a menu of the user's
  // rules, or sets of instructions with text, each one's share sheet
  // (shareLib) as its own Share… opens it; none when there is nothing
  // to share
  function libShareButton(kind) {
    const mine = kind === "rules"
      ? (lib.rules || []).map((r) => ({ v: r.name, name: r.name }))
      : (lib.instructions?.sets || []).filter((x) => (x.text || "").trim()).map((x) => ({ v: x.id, name: setName(x) }));
    if (!mine.length) return null;
    const b = el("button", "pm-pop lib-mktshare", t("Share…"));
    b.type = "button";
    b.onclick = (e) => {
      e.stopPropagation();
      const items = mine.map((o) => {
        const on = sharedOf(kind, o.v);
        return { ...o, literalName: true, note: on ? t(on.public ? "In the market" : "Shared") : "" };
      });
      openProtoMenu(b, items, null, (v) => {
        const o = mine.find((x) => x.v === v);
        if (kind === "instructions" && texts[v] !== undefined && texts[v] !== lib.instructions.sets.find((x) => x.id === v)?.text) return status(t("Save it first: what is shared is the set as saved"), "err");
        shareLib(kind, o.v, o.name);
      }, "Share", "lib-sharemenu", "right");
    };
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    return b;
  }

  function openLibMarket(kind) {
    const m = libMkt[kind];
    m.top = page.scrollTop;
    m.open = true;
    render();
    page.scrollTop = 0;
    page.querySelector(".lib-mktq")?.focus({ preventScroll: true });
    if (!m.busy && (!m.list || Date.now() - m.at > 60e3)) askLibMarket(kind, 0);
  }
  function closeLibMarket(kind) {
    const m = libMkt[kind];
    m.open = false;
    render();
    page.scrollTop = m.top;
  }

  async function askLibMarket(kind, pg) {
    const m = libMkt[kind], ask = { kind, sort: m.sort, q: m.q, page: pg };
    m.busy = ask;
    drawLibMarket(kind);
    try {
      const r = await api("library/share/list", ask);
      if (m.busy !== ask) return; // a newer search went out
      // a later page read at another time can repeat one the pages before
      // moved down: shown once
      const had = new Set(pg ? (m.list || []).map((c) => c.id) : []);
      m.list = [...(pg ? m.list || [] : []), ...(r.items || []).filter((c) => !had.has(c.id))];
      m.more = !!r.more;
      m.page = pg;
      m.of = ask.sort + "\n" + ask.q;
      m.err = "";
      m.at = Date.now();
    } catch (e) {
      if (m.busy !== ask) return;
      m.err = e.message;
      // a search's first page that failed: what is shown is another
      // search's, and its error is said in its place (as the groups'
      // gallery, #9122), not "Nothing matches"; the same search read
      // again keeps what it had
      if (!pg && m.of !== ask.sort + "\n" + ask.q) {
        m.list = null;
        m.at = 0;
      }
    }
    m.busy = null;
    drawLibMarket(kind);
  }

  // The market in place of the tab's list: its head (Back, the search, the
  // order) made once a draw, and the grid under it drawn on its own, so a
  // search answered doesn't replace the box being typed in.
  function renderLibMarket(body, kind) {
    const m = libMkt[kind];
    const box = el("section", "mk lib-mkt");
    box.dataset.libmkt = kind;
    const head = el("div", "lib-mkthead");
    const back = button("", "text lib-mktback", () => closeLibMarket(kind));
    back.append("‹ ", el("span", "", t(kind === "rules" ? "Rules" : "Instructions")));
    head.append(back, el("b", "lib-mkttitle", marketName(kind)), el("span", "grow"));
    let timer = 0;
    head.append(mktSort(m.sort, (s) => { m.sort = s; askLibMarket(kind, 0); }));
    const share = libShareButton(kind);
    if (share) head.append(share);
    box.append(head);
    const find = el("div", "mk-find");
    const q = el("input", "lib-mktq");
    q.type = "search";
    q.dataset.lib = "libmkt-" + kind;
    q.placeholder = t(kind === "rules" ? "Search shared rules" : "Search shared instructions");
    q.setAttribute("aria-label", q.placeholder);
    q.spellcheck = false;
    q.autocomplete = "off";
    q.value = m.q;
    q.oninput = () => { clearTimeout(timer); timer = setTimeout(() => { m.q = q.value.trim(); askLibMarket(kind, 0); }, 300); };
    q.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Escape") { e.preventDefault(); if (q.value) { q.value = ""; q.oninput(); } else closeLibMarket(kind); }
      else if (e.key === "Enter") { clearTimeout(timer); m.q = q.value.trim(); askLibMarket(kind, 0); }
    };
    find.append(glyph(GLYPH.search, "lib-mini"), q, el("span", "mk-spin"));
    const ask = window.translateAskLine?.("libmkt-" + kind);
    box.append(find, ...(ask ? [ask] : []), el("div", "mk-grid"));
    body.append(box);
    drawLibMarket(kind, box);
    if (!m.list && !m.busy) queueMicrotask(() => askLibMarket(kind, 0));
  }

  function drawLibMarket(kind, box = page.querySelector(`.lib-mkt[data-libmkt="${kind}"]`)) {
    if (!box) return;
    const m = libMkt[kind];
    const later = !!m.busy?.page;
    box.classList.toggle("loading", !!m.busy && !later);
    const grid = box.querySelector(".mk-grid");
    grid.replaceChildren();
    const msg = (s, cls = "") => grid.append(el("div", "mk-msg " + cls, s));
    if (m.err && !m.list) return msg(t("Couldn't reach usemagpie.ai: {error}", { error: m.err }), "err");
    if (!m.list) {
      for (let i = 0; i < 6; i++) {
        const c = el("div", "mk-card mk-skel");
        const top = el("div", "mk-top"), lines = el("div", "mk-who");
        const a = el("span", "skeleton"); a.style.cssText = "width:55%;height:10px";
        const b = el("span", "skeleton"); b.style.cssText = "width:35%;height:8px";
        lines.append(a, b);
        top.append(el("span", "mk-icon skeleton"), lines);
        const d = el("span", "skeleton"); d.style.cssText = "width:90%;height:8px;margin-top:4px";
        c.append(top, d);
        grid.append(c);
      }
      return;
    }
    if (!m.list.length) return msg(m.q ? t("Nothing matches “{q}”.", { q: m.q }) : t(kind === "rules" ? "No rule is shared yet" : "No set of instructions is shared yet"));
    for (const c of m.list) grid.append(libCard(kind, c));
    if (m.err) msg(t("Couldn't reach usemagpie.ai: {error}", { error: m.err }), "err");
    if (m.more) {
      const more = button(later ? t("Loading…") : t("Load more"), "mk-more", () => { if (!m.busy) askLibMarket(kind, m.page + 1); });
      if (later) more.classList.add("busy");
      grid.append(more);
    }
  }

  // ♥ and how many like it; a click likes it or takes the like back
  function libLike(c) {
    const like = el("button", "lib-like" + (c.liked ? " on" : ""));
    like.type = "button";
    like.setAttribute("aria-pressed", String(!!c.liked));
    like.setAttribute("aria-label", t("Like"));
    like.append(svg(HEART, 12, 1.5), el("span", "", String(c.likes || 0)));
    like.onclick = async (e) => {
      e.stopPropagation();
      like.disabled = true;
      try {
        const r = await api("library/share/like", { id: c.id, on: !c.liked });
        c.liked = !c.liked;
        c.likes = r.likes;
        like.classList.toggle("on", c.liked);
        like.setAttribute("aria-pressed", String(c.liked));
        like.lastChild.textContent = String(c.likes || 0);
      } catch (err) { status(err.message, "err"); }
      like.disabled = false;
    };
    return like;
  }

  // what a card or the sheet says of an item here: Yours, or the name it
  // was imported as while that is still in the library
  function libHere(kind, c) {
    if (c.mine) return t("Yours");
    if (!c.imported) return "";
    const name = c.imported.slice(kind.length + 1);
    if (kind === "rules") return (lib.rules || []).some((r) => r.name === name) ? t("Imported as {name}", { name }) : "";
    const s = (lib.instructions?.sets || []).find((x) => x.id === name);
    return s ? t("Imported as {name}", { name: setName(s) }) : "";
  }

  // forAll: what a market shows of a thing to anyone (who made it, what it is
  // for, its text) is no account's to hide, though a word in it is an
  // account's name (chen on Discord); what is asked of the user beside it is
  // hidden as anywhere, and so is what stands in a card's foot (the user's
  // own name for it, the agents that have it)
  function forAll(...es) { for (const e of es) e.dataset.noPii = ""; return es[0]; }

  function libCard(kind, c) {
    const here = libHere(kind, c);
    const card = el("div", "mk-card click lib-mktcard" + (here ? " have" : ""));
    card.dataset.id = c.id;
    card.tabIndex = 0;
    card.setAttribute("role", "button");
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", c.title));
    who.append(nm);
    const meta = el("div", "mk-meta");
    meta.append(el("span", "mk-pub", c.author ? t("by {name}", { name: c.author }) : t("Anonymous")));
    if (kind === "rules" && c.paths?.length) {
      const p = el("span", "mk-badge", c.paths[0] + (c.paths.length > 1 ? " …" : ""));
      p.title = c.paths.join("\n");
      meta.append(p);
    }
    who.append(meta);
    const ic = el("span", "mk-icon mono");
    ic.append(svg(kind === "rules" ? GLYPH.rule : GLYPH.doc, 18, 1.4));
    top.append(ic, who);
    const d = el("p", "mk-desc", c.description || c.excerpt || "");
    forAll(who, d);
    const foot = el("div", "mk-foot");
    if (c.uses) {
      const n = el("span", "mk-installs");
      n.append(svg(GLYPH.person, 11, 1.5), el("span", "", compact(c.uses)));
      n.title = t(c.uses === 1 ? "used by 1" : "used by {n}", { n: c.uses });
      foot.append(n);
    }
    foot.append(libLike(c), el("span", "grow"));
    if (here) foot.append(el("span", "mk-have", here));
    else {
      const add = button(t("Import"), "action mk-add", async (e, btn) => {
        e?.stopPropagation?.();
        btn.disabled = true;
        btn.classList.add("busy");
        // its text warns (the skill check, libshare.Item.Check): the sheet
        // with what was found, whose Import takes it
        let p = null;
        try { p = await libPage(kind, c); } catch {}
        if (p?.scan?.findings?.some((f) => f.level === "warn")) {
          btn.disabled = false;
          btn.classList.remove("busy");
          return openLibItem(kind, c);
        }
        // a rule waits in its editor, which Cancel can close
        const ok = await importShared(kind, c);
        if ((!ok || kind === "rules") && btn.isConnected) { btn.disabled = false; btn.classList.remove("busy"); }
      });
      foot.append(add);
    }
    card.append(top, d, foot);
    card.onclick = () => openLibItem(kind, c);
    card.onkeydown = (e) => { if (e.target === card && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); openLibItem(kind, c); } };
    return card;
  }

  // the item as its page on usemagpie.ai has it (libshare.Fetch), its
  // text with it; kept on the card once read
  async function libPage(kind, c) {
    if (c.page) return c.page;
    const p = await api("library/share/get", { kind, id: c.id });
    c.page = p;
    return p;
  }

  // An item up close: what it is, who shared it, its text, and Import.
  async function openLibItem(kind, c) {
    const ed = el("div", "editor lib-editor mk-sheet lib-mktsheet");
    const head = el("div", "mk-sheethead");
    const ic = el("span", "mk-icon mono");
    ic.append(svg(kind === "rules" ? GLYPH.rule : GLYPH.doc, 22, 1.4));
    const who = forAll(el("div", "mk-who"));
    who.append(el("div", "mk-name big", c.title));
    const meta = el("div", "mk-meta");
    meta.append(el("span", "mk-pub", c.author ? t("by {name}", { name: c.author }) : t("Anonymous")));
    if (c.uses) meta.append(el("span", "mk-badge", t(c.uses === 1 ? "used by 1" : "used by {n}", { n: c.uses })));
    who.append(meta);
    head.append(ic, who, libLike(c));
    ed.append(head);
    if (c.description) ed.append(forAll(el("p", "mk-about", c.description)));
    // what the skill check found in its text (gandli on X)
    const check = el("div", "lib-scanbox");
    ed.append(check);
    const paths = el("div", "mono lib-mktpaths");
    const body = forAll(el("div", "lib-mktbody"));
    const text = el("pre", "lib-mkttext", "…");
    body.append(text);
    if (kind === "rules") ed.append(...field(t("Only for files"), paths));
    ed.append(...field(t(kind === "rules" ? "Rule" : "Instructions"), body));
    // the text as it reads, its markdown drawn (headings, lists, bold), with
    // anything that looks like HTML kept as words; as written where the
    // renderer isn't loaded
    const renderDoc = (s) => {
      if (!s) return el("div", "note lib-mkttext lib-mktempty", t("Empty"));
      if (!window.pluginMarkdown) return el("pre", "lib-mkttext", s);
      const md = window.mdRender(s, { literal: true });
      md.classList.add("lib-mkttext", "lib-mktmd");
      return md;
    };
    const shown = (s) => body.replaceChildren(renderDoc(s));
    const shownPack = (ins) => {
      const subs = Array.isArray(ins.subs) ? ins.subs : [];
      if (!subs.length) { shown(ins.text); return; }
      let cur = "";
      const strip = el("div", "lib-subtabs lib-mktsubs");
      strip.setAttribute("role", "tablist");
      const pane = el("div", "lib-mktpane");
      const btns = [];
      const pick = (name, doc) => {
        cur = name;
        for (const [n, b] of btns) {
          const on = n === cur;
          b.classList.toggle("on", on);
          b.setAttribute("aria-selected", String(on));
        }
        pane.replaceChildren(renderDoc(doc));
      };
      const mkTab = (name, label, doc) => {
        const b = button("", "lib-subtab " + (name ? "lib-subtab-child" : "lib-subtab-main"), () => pick(name, doc));
        b.setAttribute("role", "tab");
        b.dataset.sub = name;
        if (name) b.title = name;
        b.append(el("span", "", label));
        btns.push([name, b]);
        return b;
      };
      strip.append(mkTab("", t("Main rule"), ins.text));
      const sep = el("span", "lib-subsep");
      sep.setAttribute("aria-hidden", "true");
      sep.append(svg("M6 4.5 9.5 8 6 11.5", 11, 1.6));
      strip.append(sep);
      const kids = el("div", "lib-subchildren");
      for (const s of subs) kids.append(mkTab(s.name, subLabel(s.name), s.text));
      strip.append(kids);
      pick("", ins.text);
      body.replaceChildren(strip, pane);
    };
    const src = el("div", "mk-hint");
    src.append(el("span", "", t("From")), extLink(c.url, c.url.replace(/^https?:\/\//, "")));
    ed.append(src);
    const bar = el("div", "bar");
    const here = libHere(kind, c);
    bar.append(el("span", "grow"), button(t(here ? "Close" : "Cancel"), "", closeLibModal));
    let save = () => {};
    if (here) bar.prepend(el("span", "mk-have", here));
    else {
      const go = button(t("Import"), "primary", async () => {
        go.disabled = true;
        if (!await importShared(kind, c)) go.disabled = false;
      });
      bar.append(go);
      save = () => go.click();
    }
    ed.append(bar);
    modal = { save };
    openLib(ed);
    try {
      const p = await libPage(kind, c);
      if (kind === "rules") {
        const r = p.item.rule;
        if (r.paths?.length) paths.textContent = r.paths.join("\n");
        else paths.replaceWith(el("span", "note", t("Every conversation")));
        shown(r.body);
      } else shownPack(p.item.instructions);
      if (p.scan) withCheck((k) => { const x = k.section(p.scan); if (x && check.isConnected) check.replaceChildren(x); });
    } catch (e) { text.textContent = e.message; }
  }

  // Import: a rule into the rule editor as a new one, under a name the
  // library doesn't have (libshare's Free), saved with where it came from;
  // a set of instructions added as a set of its own, opened on its tab.
  async function importShared(kind, c) {
    let p;
    try { p = await libPage(kind, c); } catch (e) { status(e.message, "err"); return false; }
    if (kind === "rules") {
      const r = p.item.rule;
      editRule(null, { name: p.free || r.name, paths: r.paths || [], body: r.body, from: { id: p.id, version: p.version, title: p.title }, card: c });
      return true;
    }
    const before = new Set((lib.instructions?.sets || []).map((x) => x.id));
    const read = (lib.instructions?.sets || []).some((x) => x.on && (x.text || "").trim());
    const name = p.item.instructions.name || p.title;
    const ok = await change("instructions/from-market", { id: c.id }, read ? t("{name} added — switch it on when it's ready", { name }) : t("{name} added — the agents read it", { name }));
    if (!ok) return false;
    const made = (lib.instructions?.sets || []).find((x) => !before.has(x.id));
    if (made) c.imported = libKey("instructions", made.id);
    if (modal) await closeLibModal(true);
    libMkt.instructions.open = false;
    openSet = made?.id || openSet;
    render();
    page.querySelector(".lib-set.open")?.scrollIntoView({ block: "nearest" });
    return true;
  }

  // Share…: a rule or a set at a link on usemagpie.ai, in the market or
  // only for who has the link. Shared, the sheet has the link, Update for
  // it as it is now, and Stop sharing. What goes out is under Advanced:
  // the name and text alone, never the agents it is given to; one with
  // what looks like a key is refused (libshare.Public).
  async function shareLib(kind, name, label) {
    if (!libShared) await askLibShared();
    const mine = sharedOf(kind, name);
    const ed = el("div", "editor lib-editor lib-share");
    const head = el("div", "ehead");
    head.append(glyph(kind === "rules" ? GLYPH.rule : GLYPH.doc), el("b", "", t(mine ? "{name} is shared" : "Share {name}", { name: label })));
    ed.append(head);
    const title = el("input");
    title.value = mine?.title || label;
    title.maxLength = 80;
    const about = el("textarea");
    about.rows = 3;
    about.maxLength = 500;
    about.value = mine?.description || "";
    about.placeholder = t(kind === "rules" ? "What the rule is for" : "What these instructions are for");
    const by = el("input");
    by.maxLength = 40;
    by.value = mine?.author || "";
    by.placeholder = t("Anonymous");
    const [ptk, pcb] = window.tick(t(kind === "rules" ? "List it on usemagpie.ai/rules" : "List it on usemagpie.ai/instructions"), mine ? !!mine.public : true);
    for (const i of [title, about, by]) i.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Escape") closeLibModal(true); };
    ed.append(...field(t("Title"), title), ...field(t("Description"), about), ...field(t("By"), by), ...field(t("Market"), ptk));
    if (mine) {
      const link = el("div", "lib-sharelink");
      link.append(el("code", "", mine.url), copyBtn(mine.url, t("Link")));
      ed.append(...field(t("Link"), link));
    }
    // what goes out, read from magpie as Share would send it
    const [adv, inner] = advFold({ cls: "advanced", editor: true });
    const out = el("pre", "lib-sharejson");
    inner.append(el("div", "hint expl", t(kind === "rules" ? "What goes to usemagpie.ai: the rule's name, files and text, not the agents it is given to." : "What goes to usemagpie.ai: the set's name, text and sub-rules, not the agents it is given to.")), out);
    adv.ontoggle = async () => {
      if (!adv.open || out.textContent) return;
      try { out.textContent = JSON.stringify((await api("library/share/public", { kind, name })).item, null, 2); }
      catch (e) { out.textContent = e.message; }
    };
    ed.append(adv);
    const bar = el("div", "bar");
    if (mine) {
      const stop = button(t("Stop sharing"), "danger lib-sharestop", async () => {
        stop.disabled = true;
        try {
          libShared = (await api("library/share/unpublish", { kind, name })).state;
          status(t("{name} is no longer shared", { name: label }), "ok");
          closeLibModal(true);
          render();
        } catch (err) { stop.disabled = false; status(err.message, "err"); }
      });
      stop.title = t("Its link stops opening and it leaves the market; copies others imported stay theirs");
      bar.append(stop);
    }
    bar.append(el("span", "grow"), button(t(mine ? "Done" : "Cancel"), "", () => closeLibModal(true)));
    const go = button(t(mine ? "Update" : "Share"), "primary lib-sharego", async () => {
      go.disabled = true;
      go.classList.add("busy");
      try {
        const st = await api("library/share/publish", { kind, name, meta: { title: title.value.trim() || label, description: about.value.trim(), author: by.value.trim(), public: pcb.checked } });
        libShared = st.state;
        libMkt[kind].list = null; // read again when next opened, with it
        const url = st.published.url;
        if (mine) status(t("{name} updated at {url}", { name: label, url }), "ok");
        else await copy(url, label, null, t("{name} is shared: its link is copied", { name: label }));
        render();
        shareLib(kind, name, label);
      } catch (err) {
        go.disabled = false;
        go.classList.remove("busy");
        status(t(err.message), "err", 8000);
      }
    });
    bar.append(go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // a magpie://rule or magpie://instructions link (libView in
  // importlink.go): the market of its kind, with the item open over it
  async function openLibLink(v) {
    const [kind, id] = String(v).split(":");
    if (!LIB_KINDS[kind] || !/^[a-z2-7]{12}$/.test(id || "")) return;
    askedTab = kind;
    if (tab !== kind) openTab(kind);
    await loading;
    if (!lib || page.hidden) return;
    if (tab !== kind) openTab(kind);
    openLibMarket(kind);
    try {
      const p = await api("library/share/get", { kind, id });
      const c = { id: p.id, url: p.url, title: p.title, description: p.description, author: p.author, version: p.version, uses: p.uses, likes: p.likes, liked: p.liked, mine: p.mine, imported: p.imported, page: p };
      openLibItem(kind, c);
    } catch (e) { status(t(e.message), "err", 8000); }
  }

  // ---------- Claude plugins ----------

  // A Claude Code plugin kept as one item (FakeshadowzZ on X): its skills,
  // MCP servers, hooks and subagents are ordinary library items marked with
  // the plugin, so each agent gets them through the code that writes that
  // kind, and the other tabs go on listing them. The plugin's switch, its
  // agents and Remove act on every part at once (library/plugin.go).
  let plProbe = null;    // plugins found at an address: { source, found, pick:Set, agents }
  let plProbing = false;
  const pluginParts = (p) => [
    p.skills?.length ? t("Skills: {names}", { names: p.skills.join(", ") }) : "",
    p.mcp?.length ? t("MCP servers: {names}", { names: p.mcp.join(", ") }) : "",
    p.hooks?.length ? t("Hooks: {names}", { names: p.hooks.join(", ") }) : "",
    p.subagents?.length ? t("Subagents: {names}", { names: p.subagents.join(", ") }) : "",
    p.extensions?.length ? t("Pi extensions: {names}", { names: p.extensions.join(", ") }) : "",
  ].filter(Boolean).join(" · ");

  // what Claude Code alone runs of a plugin, which it is given whole, each
  // with its command (library/plugin_claude.go)
  const claudeKinds = () => ({
    mod: t("Mod script"), monitor: t("Background monitor"), "LSP server": t("Language server"), "MCP server": t("MCP server"), hook: t("Event hook"),
    setting: t("Bundled setting"), "output style": t("Output style"), theme: t("Color theme"), workflow: t("Workflow script"), program: t("Bundled program"),
  });
  function claudeOnly(p) {
    if (!p.claudeOnly?.length) return [];
    const kinds = claudeKinds(), n = new Map();
    for (const x of p.claudeOnly) n.set(x.kind, (n.get(x.kind) || 0) + 1);
    const d = el("details", "lib-plgroup lib-plclaude adv-fold");
    d.append(el("summary", "", t("Only in Claude Code") + ": " + [...n].map(([k, c]) => (kinds[k] || k) + " " + c).join(" · ")));
    for (const x of p.claudeOnly) {
      const line = el("div", "lib-plown");
      line.append(el("div", "", (kinds[x.kind] || x.kind) + " · " + x.name));
      if (x.runs) line.append(el("div", "mono", x.runs));
      d.append(line);
    }
    return [d];
  }

  function renderPlugins(body) {
    body.append(intro(t("A Claude Code plugin is skills, MCP servers, hooks and subagents in one package. Install it once: Claude Code, Claude Desktop and Codex get it as a plugin, other agents its parts, and you turn it on, off or remove it as a whole. Its parts also show under their own tabs.")));
    body.append(pluginFind());
    const all = shownAgents();
    const plugins = lib.plugins || [];
    if (!plugins.length) {
      body.append(empty(t("No Claude plugins in the library yet"), t("Install one from a folder, a git address or a marketplace.json.")));
      body.append(discover("claude"));
      // Claude Code's own plugins can still be turned on for a project
      if (!agentless() && lib.projects.length && (lib.claudeInstalled || []).length) renderProjects(body, "plugins");
      return;
    }
    const list = el("div", "list lib-list lib-plugins");
    list.append(...[...plugins].sort((a, b) => a.name.localeCompare(b.name)).map((p) => pluginRow(p, all)));
    const head = pluginsHead(plugins);
    if (head) body.append(head);
    // the plugin check's reminder, once, when a row has its tag
    const scanHint = el("div", "lib-scanlisthint-wrap");
    scanHint.hidden = true;
    withCheck((c) => c.plugins.listHint(lib, scanHint, plugins.map((p) => p.name)));
    body.append(scanHint, list, discover("claude"));
    filterPlugins(body);
    if (!agentless()) renderProjects(body, "plugins");
  }
  // The market's search narrows the installed plugins too: a row shows
  // when its name, version, description or parts have every word typed.
  function filterPlugins(body) {
    const list = body.querySelector(".lib-plugins");
    if (!list) return;
    const words = market.claude.q.trim().toLowerCase().split(/\s+/).filter(Boolean);
    let shown = 0;
    for (const row of list.querySelectorAll(":scope > .lib-plugin")) {
      const text = (row.querySelector(".who")?.textContent || "").toLowerCase();
      row.hidden = !words.every((w) => text.includes(w));
      if (!row.hidden) shown++;
    }
    list.hidden = !shown;
  }

  function pluginFind() {
    const card = el("div", "list lib-card lib-install lib-plfind");
    const line = el("div", "lib-find");
    const inp = el("input");
    inp.type = "text";
    inp.dataset.lib = "plsource";
    inp.placeholder = t("owner/repo, a git address, or a folder with a plugin or a marketplace.json");
    inp.spellcheck = false;
    inp.autocomplete = "off";
    inp.value = plProbe?.source || "";
    const go = button(plProbing ? t("Looking…") : t("Find plugins"), "action", () => find());
    go.disabled = plProbing;
    if (plProbing) go.classList.add("busy");
    inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") find(); else if (e.key === "Escape" && plProbe) { plProbe = null; render(); } };
    line.append(glyph(GLYPH.search, "lib-mini"), inp, go);
    card.append(line);
    async function find() {
      const src = inp.value.trim();
      if (!src || plProbing) return;
      plProbing = true;
      plProbe = { source: src };
      render();
      try {
        const f = await api("library/plugins/probe", { source: src });
        const fresh = f.candidates.filter((c) => !c.have);
        plProbe = { source: src, found: f, pick: new Set((fresh.length === 1 ? fresh : []).map((c) => c.name)), agents: chosenOf(shownAgents()).map((a) => a.id) };
        if (!f.candidates.length) status(t("No Claude plugin found there"), "warn");
      } catch (e) {
        plProbe = { source: src, error: e.message };
      }
      plProbing = false;
      render();
    }
    if (plProbe?.error) card.append(el("div", "lib-err", plProbe.error));
    if (plProbe?.found?.candidates.length) card.append(pluginPicks(plProbe));
    return card;
  }

  function pluginPicks(p) {
    const box = el("div", "lib-probe");
    const list = el("div", "lib-picks");
    // the plugin check of each pick's files, before it is installed
    const scanHint = el("div", "lib-scanpickhint-wrap");
    scanHint.hidden = true;
    const scans = [];
    for (const x of p.found.candidates) {
      const r = el("label", "lib-pick lib-plpick" + (x.have ? " dim" : ""));
      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = p.pick.has(x.name);
      cb.onchange = () => { if (cb.checked) p.pick.add(x.name); else p.pick.delete(x.name); syncGo(); };
      const w = el("span", "who");
      w.append(el("span", "name", x.name), el("span", "sub", x.description || ""));
      const count = (n) => (n ? [String(n)] : []);
      const parts = x.remote ? t("Fetched from its own repository when installed")
        : pluginParts({ skills: count(x.skills), mcp: count(x.mcp), hooks: count(x.hooks), subagents: count(x.subagents), extensions: count(x.extensions) });
      if (parts) w.append(el("span", "sub lib-plparts", parts));
      w.append(...claudeOnly(x));
      r.append(cb, w);
      if (x.have) r.append(tag(t("in the library"), ""));
      list.append(r);
      if (x.scan && !x.have) { scans.push(x.scan); withCheck((k) => k.pickTag(x.scan, r)); }
    }
    if (scans.length) withCheck((k) => k.pickHint(scanHint, scans));
    box.append(scanHint, list);
    const foot = el("div", "lib-probefoot");
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(shownAgents(), p.agents, sheetPick(agentsBox, "plugins", (n) => { p.agents = n; drawAgents(); }), { names: false, all: true }));
    drawAgents();
    foot.append(el("span", "note", t("for")), agentsBox, el("span", "grow"));
    foot.append(button(t("Cancel"), "", () => { plProbe = null; render(); }));
    const go = button("", "primary", async () => {
      go.disabled = true;
      go.textContent = t("Installing…");
      const n = p.pick.size;
      if (await change("plugins/install", { source: p.source, names: [...p.pick], agents: p.agents }, n === 1 ? t("1 plugin installed") : t("{n} plugins installed", { n }))) { plProbe = null; render(); }
      else { go.disabled = false; syncGo(); }
    });
    const syncGo = () => { const n = p.pick.size; go.textContent = n === 1 ? t("Install 1 plugin") : t("Install {n} plugins", { n }); go.disabled = !n; };
    syncGo();
    foot.append(go);
    box.append(foot);
    return box;
  }

  // The plugins' heading, as the skills' (jxqdeyouxiang on X): what a
  // check found to update, and Check for updates and Update all under ⋯.
  // The page checks by itself as the tab opens, as for the skills.
  // With none fetched from a source there is nothing to check, and no
  // heading.
  function pluginsHead(plugins) {
    const fresh = plugins.filter((p) => p.source);
    if (!fresh.length) return null;
    const rh = el("div", "row-head lib-skillshead lib-pluginshead");
    rh.append(el("span", "label", t("In the library")), el("span", "grow"));
    let check = false, updAll = false;
    const c = button(checkingPlugins ? t("Checking…") : t("Check for updates"), "lib-updall lib-check", () => checkPlugins());
    c.disabled = checkingPlugins;
    if (checkingPlugins) { c.classList.add("busy"); rh.append(c); }
    else check = [c, REAPPLY];
    if (lib.pluginCheckDue && !checkingPlugins && !pluginsAutoChecked) {
      pluginsAutoChecked = true;
      setTimeout(() => checkPlugins(true), 0);
    }
    // one whose update has new warnings is updated from its own row, which
    // shows them first, as a skill's
    const stale = plugins.filter((p) => p.check?.status === "update" && !p.check.held);
    if (stale.length) {
      const u = button(t("Update {n}", { n: stale.length }), "action lib-updall", async (e, b) => {
        b.classList.add("busy");
        b.textContent = t("Updating…");
        await updatePlugins(stale.map((p) => p.name));
        b.classList.remove("busy");
      });
      rh.append(u);
    } else if (fresh.length > 1) {
      const u = button(updatingAllPlugins ? t("Updating…") : t("Update all"), "action lib-updall lib-updallnow", async () => {
        updatingAllPlugins = true;
        render();
        await updatePlugins();
        updatingAllPlugins = false;
        render();
      });
      u.disabled = updatingAllPlugins;
      if (updatingAllPlugins) { u.classList.add("busy"); rh.append(u); }
      else updAll = [u, GLYPH.down];
    }
    rh.append(barMore([check, updAll]));
    return rh;
  }

  // Which plugins changed at their sources: each row says, and the
  // heading offers to update just those. quiet is the page's own check:
  // it says only what there is to update.
  async function checkPlugins(quiet) {
    if (checkingPlugins) return;
    checkingPlugins = true;
    render();
    try {
      take(await api("library/plugins/check", {}));
      const got = (lib.plugins || []).filter((p) => p.check);
      const n = got.filter((p) => p.check.status === "update").length;
      const unknown = got.filter((p) => p.check.status === "unknown");
      const has = n === 1 ? t("1 Claude plugin has an update") : t("{n} Claude plugins have updates", { n });
      if (quiet) { if (n) status(has, "ok"); }
      else {
        let msg = n ? has : t("Every Claude plugin is up to date");
        if (unknown.length) msg += " · " + t("{n} couldn't be checked: {error}", { n: unknown.length, error: unknown[0].check.error || "" });
        status(msg, unknown.length ? "warn" : "ok", unknown.length ? 8000 : undefined);
      }
    } catch (e) {
      if (!quiet) status(e.message, "err", 6000);
    }
    checkingPlugins = false;
    try { render(); } catch (e) { status(e.message, "err"); }
  }

  // The plugins named, or every one with a source, fetched again; one that
  // couldn't be is said, and the rest are updated all the same.
  async function updatePlugins(names) {
    try {
      const v = await api(names ? "library/plugins/update-some" : "library/plugins/update-all", names ? { names } : {});
      take(v);
      const res = v.result || {};
      const up = res.updated || [], no = res.unupdated || [];
      const said = up.length === 1 ? (res.current?.includes(up[0]) ? t("{name} is already up to date", { name: up[0] }) : t("{name} is updated", { name: up[0] }))
        : t("{n} Claude plugins up to date", { n: up.length });
      if (no.length) {
        const p = no[0];
        const parts = [t("{name} wasn't updated: {error}", { name: p.what.replace(/^plugin:/, ""), error: p.error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : "")];
        if (up.length) parts.push(said);
        if (res.warned?.length) parts.push((await loadCheck())?.heldSaid(res.warned));
        status(parts.filter(Boolean).join(" · "), "warn", 10000);
      } else report(res, said);
      render();
    } catch (e) {
      status(e.message, "err", 6000);
    }
  }

  // what an update of one plugin came to: new files, or the ones it had
  const pluginUpdated = (p) => (res) => res?.current?.includes(p.name)
    ? t("{name} is already up to date", { name: p.name }) : t("{name} is updated", { name: p.name });

  // Update of one plugin, or its upgrade to a newer release tag: one with
  // warnings the version here doesn't have shows them and asks first, as a
  // skill's does
  async function updatePlugin(p, tag) {
    const make = (seen) => tag
      ? change("plugins/upgrade", { name: p.name, tag, seen }, t("{name} is at {tag} now", { name: p.name, tag }))
      : change("plugins/update", { name: p.name, seen }, pluginUpdated(p));
    // what the last check found is of Update's version, not of the tag's
    const known = !tag && p.check?.status === "update" && p.check.held;
    if (known) { confirmUpdate(p, known, make); return false; }
    const ok = await make();
    const held = ok && lib.result?.warned?.[0];
    if (held) confirmUpdate(p, held, make);
    return ok && !held;
  }

  function pluginRow(p, all) {
    const row = el("div", "row lib-row click lib-plugin" + (p.off ? " off" : ""));
    const who = el("div", "who");
    const nm = el("div", "name mono", p.name + (p.version ? " " + p.version : ""));
    // what the last check found, tagged as a skill's is
    if (p.check?.status === "update" && p.check.held) nm.append(heldTag(p.source, () => updatePlugin(p)));
    else if (p.check?.status === "update") nm.append(tag(t("Update available"), "lib-new", p.source));
    else if (p.check?.status === "unknown") nm.append(tag(t("Not checked"), "lib-unchecked", p.check.error));
    // what the plugin check found in its files (gandli on X)
    withCheck((c) => c.plugins.rowTag(p.name, lib, nm, () => pluginDetail(p)));
    who.append(nm);
    if (p.description) who.append(el("div", "lib-subagentdesc", p.description));
    // counts, not every name: PStack has a hundred (jinpwng on X); the
    // names are in the dialog, folded
    const line = [[t("Skills"), p.skills], [t("MCP servers"), p.mcp], [t("Hooks"), p.hooks], [t("Subagents"), p.subagents], [t("Slash commands"), p.commands], [t("Pi extensions"), p.extensions], [t("Only in Claude Code"), p.claudeOnly]]
      .filter(([, v]) => v?.length).map(([k, v]) => k + " " + v.length).join(" · ");
    if (line) who.append(el("div", "sub lib-plparts", line));
    // synced in from another computer, its source not reached here yet
    if (p.pending) who.append(el("div", "sub lib-plpending", t("Not fetched on this computer yet: Update tries again")));
    // Claude Code loads it natively, so magpie leaves Claude Code out of
    // its parts: each hook would run twice (jinpwng on X)
    if (p.claudeNative) who.append(el("div", "sub lib-plnative", t("Claude Code loads {id} itself, so magpie gives it none of this", { id: p.claudeNative })));
    // given whole, as the agent's own plugin, not as loose skills
    // (plugin_native.go; jtbbtnt54249 on X)
    if (p.native?.length) {
      const names = p.native.map((id) => lib.agents?.find((a) => a.id === id)?.name || id);
      who.append(el("div", "sub lib-plnative lib-plwhole", t("Installed in {agents} as a plugin", { agents: names.join(", ") })));
    }
    // Update on the row, as a skill's: the spinner in its place while it
    // fetches, then whether anything changed
    const acts = el("div", "lib-rowacts");
    if (p.source) {
      const u = button("", "lib-icon lib-plupdate", async (e, b) => {
        glyphBusy(b, true);
        b.parentElement?.classList.add("busy");
        await updatePlugin(p);
        glyphBusy(b, false);
        b.parentElement?.classList.remove("busy");
      });
      u.append(svg(GLYPH.up, 13, 1.5));
      u.title = t("Update");
      acts.append(u);
    }
    row.append(glyph(GLYPH.folder), who, acts,
      agentChips(all, p.agents, chipsChange("plugins/agents", p.name, "plugins", (x) => pluginRow(x, all)), { all: true }),
      toggle(!p.off, t("Turn {name} on or off", { name: p.name }), (v) => change("plugins/on", { name: p.name, on: v },
        v ? t("{name} is on again", { name: p.name }) : t("{name} is off for every agent", { name: p.name }))));
    row.onclick = () => pluginDetail(p);
    row.title = t("Open the plugin {name}", { name: p.name });
    return row;
  }

  // a git source's tag pin, as library/plugin_tags.go reads it
  const PINNED_TAG = /\/(?:tree|blob|-\/tree|-\/blob|src\/tag|src\/branch)\/v?\d+(?:\.\d+){0,3}(?:[/?#]|$)/;

  function pluginDetail(p) {
    const ed = el("div", "editor lib-editor lib-pldetail");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.folder), el("b", "", p.name));
    ed.append(head);
    if (p.description) ed.append(el("p", "lib-subagentdesc", p.description));
    const check = el("div", "lib-scanbox");
    ed.append(check);
    // a plugin's slash commands are Claude Code's, named as it names them
    const commands = (p.commands || []).map((c) => "/" + c.name);
    const rows = [[t("Skills"), p.skills], [t("MCP servers"), p.mcp], [t("Hooks"), p.hooks], [t("Subagents"), p.subagents], [t("Slash commands"), commands], [t("Pi extensions"), p.extensions]].filter(([, v]) => v?.length);
    for (const [label, names] of rows) {
      const d = el("details", "lib-plgroup adv-fold");
      d.append(el("summary", "", label + " " + names.length), el("div", "mono lib-plnames", names.join(", ")));
      ed.append(d);
    }
    ed.append(...claudeOnly(p));
    if (p.missing?.length) ed.append(el("div", "hint lib-plmissing", t("Taken out by hand: {names}", { names: p.missing.join(", ") })));
    if (p.left?.length) {
      const left = el("div", "lib-plleft");
      for (const x of p.left) left.append(el("div", "hint", x.what + " — " + x.why));
      ed.append(...field(t("Not carried"), left));
    }
    if (p.source) ed.append(el("div", "hint lib-plsource mono", p.source + (p.pick ? " · " + p.pick : "")));
    const bar = el("div", "bar");
    bar.append(button(t("Remove from the library"), "danger", async () => {
      if (!await confirmRemoval(p.name, "It will be removed from the library, with its skills, MCP servers, hooks and subagents, and from the agents they were given to.")) return;
      if (await change("plugins/remove", { name: p.name }, t("{name} is out of the library and the agents it was given to", { name: p.name }))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"));
    if (p.source) bar.append(button(t("Update"), "", async () => {
      if (await updatePlugin(p)) closeLibModal(true);
    }));
    bar.append(button(t("Cancel"), "", closeLibModal));
    ed.append(bar);
    // pinned to a release tag (#7549): Update fetches that tag again, so
    // the repository's newer stable tags are asked for and offered
    if (PINNED_TAG.test(p.source || "")) {
      const pin = el("div", "lib-plpin");
      ed.insertBefore(pin, bar);
      api("library/plugin-tags?name=" + encodeURIComponent(p.name)).then((r) => {
        if (!r?.pin) return;
        pin.append(el("div", "hint", (r.newer || []).length ? t("Pinned to {tag}. Newer releases:", { tag: r.pin }) : t("Pinned to {tag}, the newest release.", { tag: r.pin })));
        const row = el("div", "lib-plpintags");
        for (const tag of (r.newer || []).slice(0, 4)) row.append(button(t("Update to {tag}", { tag }), "lib-btn", async () => {
          if (await updatePlugin(p, tag)) closeLibModal(true);
        }));
        if (row.childNodes.length) pin.append(row);
      }).catch(() => {}); // the tags unknown: nothing offered, Update still is
    }
    modal = { dirty: () => false };
    openLib(ed);
    withCheck((c) => c.plugins.viewSection(p.name, check));
  }

  // ---------- skills ----------

  function renderSkills(body) {
    const all = skillAgents();
    // one agent's, while it can still be picked: with no skill in the
    // library, while the agent still has some of its own
    if (all.length < 2 || !all.some((a) => a.id === skillAgent) || !lib.skills.length && !lib.partial && !foundShown().length && !sameShown().length) skillAgent = "";
    pickingFor("skills", lib.skills);
    if (lib.skills.length) queueMicrotask(loadSkillUse);
    // not checked since magpie started, or not for a while: the page
    // checks by itself, once, after it is drawn (#1449), whichever part
    // shows
    if (lib.skills.length && lib.checkDue && !checking && !autoChecked) {
      autoChecked = true;
      setTimeout(() => checkSkills(true), 0);
    }
    // the parts (renderServers' PARTS): the Skill router with the tab's
    // Advanced, the library's skills, the agents' own (while a glance is
    // still looking through them too; with no agent, none), Discover
    const native = agentless() ? [] : nativeSection("skill");
    const nativeN = native.reduce((n, b) => n + b.querySelectorAll(".lib-native").length, 0);
    const found = agentless() ? [] : foundShown(), same = agentless() ? [] : sameShown();
    const parts = [["router", t("Skill router")], ["library", t("In the library") + partCount(lib.skills.length)]];
    if (!agentless() && (lib.partial || found.length || same.length || native.length)) parts.push(["found", t("In your agents") + partCount(found.length + same.length + nativeN)]);
    parts.push(["discover", t("Discover")]);
    const part = partsBar(body, "skills", parts, "library");
    if (part !== "library") skillRoute = "";
    if (part === "router") {
      // the router's row, always: hidden while the library had no skill,
      // the owner (11-23) found no row and took it for no such feature
      body.append(...skillRouterPart());
      // one Advanced fold for the whole Skills tab (#9872)
      if (lib.skills.length || lib.skillRouter) body.append(skillMorePart());
      return;
    }
    if (part === "discover") {
      body.append(discover("skills"));
      return;
    }
    if (part === "found") {
      renderFoundSkills(body, all, found, same);
      body.append(...native);
      return;
    }
    body.append(intro(agentless()
      ? t("A magpie on another computer that adds this one as a provider, with Use its skills and prompts on, takes these skills and gives them to its agents.")
      : t("A skill is a folder with a SKILL.md an agent loads when it's needed. The library keeps each one once and links it into the agents you pick.")));
    body.append(...newFoundPart());
    // skills are looked for in Discover, by words or by an address
    const mk = button(t("New skill"), lib.skills.length ? "" : "action", () => newSkill());
    mk.dataset.lib = "new-skill";
    if (!lib.skills.length) {
      const acts = el("span", "lib-emptyacts");
      acts.append(button(t("Discover"), "action lib-todiscover", () => openPart("skills", "discover")), mk);
      // what the agents have already is a part away
      if (found.length + same.length) acts.append(button(t("In your agents") + partCount(found.length + same.length), "action lib-tofound", () => openPart("skills", "found")));
      body.append(empty(t("No skills in the library yet"), t("Find one in Discover, or write your own."), acts));
    }
    if (lib.skills.length) {
      const rh = el("div", "row-head lib-skillshead");
      const box = el("div", "lib-groups");
      // with the filter gone (eight skills or fewer left after a removal
      // made while filtering) what it held goes too, or nothing it hid
      // could be shown again
      if (lib.skills.length > 8) rh.append(skillFilter(box, all));
      else skillQuery = "";
      if (all.length > 1) rh.append(skillAgentPick(all));
      if (lib.skillRouter && lib.skills.length > 1) rh.append(skillRoutePick());
      else skillRoute = "";
      const fresh = lib.skills.filter((s) => s.kind === "github" || s.kind === "git" || s.origin);
      rh.append(el("span", "grow"), mk);
      if (lib.skills.length > 1) rh.append(sortBy("libSkills", SKILL_SORTS(), () => { if (box.isConnected) drawSkills(box, all); }));
      // what is used now and then waits under ⋯ (ryanpascal on Discord):
      // the bar keeps the order, Select, what is going on and what a check
      // found to do
      if (lib.skills.length > 1 && all.length) rh.append(pickButton("skills"));
      let check = false, again = false, updAll = false;
      if (lib.checkFolders || lib.skills.some((s) => s.kind === "github" || s.kind === "git")) {
        const c = button(checking ? t("Checking…") : t("Check for updates"), "lib-updall lib-check", () => checkSkills());
        c.title = lib.checkFolders
          ? t("Look in the repositories and folders your skills came from for changes and new skills")
          : lib.skills.some((s) => s.kind === "git")
          ? t("Ask the repositories your skills came from which skills changed since they were installed")
          : t("Ask GitHub which skills changed since they were installed");
        c.disabled = checking;
        if (checking) { c.classList.add("busy"); rh.append(c); }
        else check = [c, REAPPLY];
      }
      // the groups traced again: a pack added a while ago is mostly older
      // copies its repository has edited since (White Immortal on Discord)
      if (lib.skills.length > 1 && lib.skills.some((s) => skillRepo(s))) {
        const g = button(regrouping ? t("Grouping…") : t("Group again"), "lib-updall lib-regroup", () => regroupSkills());
        g.title = t("Fetch the repositories your skills came from, and group the skills they have with them");
        g.disabled = regrouping;
        if (regrouping) { g.classList.add("busy"); rh.append(g); }
        else again = [g, GLYPH.folder];
      }
      // skills their source no longer has, from one place only: no group
      // heading is drawn to hold its Clean up, so the bar does
      if (skillGroups().length === 1) {
        const gone = lib.skills.filter(isGone);
        if (gone.length) rh.append(cleanUpButton(gone));
      }
      // one changed here is updated from its own row, which asks first
      const stale = lib.skills.filter(updatesPlainly);
      // a skill added to a folder the user took whole comes in with an
      // update (vizmoe42 on X), and is counted in it
      const autoNew = (lib.newSkills || []).filter((n) => n.auto);
      if (stale.length || autoNew.length) {
        const n = stale.length + autoNew.length;
        const u = button(t("Update {n}", { n }), "action lib-updall", async (e, b) => {
          b.classList.add("busy");
          b.textContent = t("Updating…");
          if (stale.length) await updateAllSkills(stale.map((s) => s.name), autoNew.map((m) => m.id));
          else await change("skills/add-new", { names: autoNew.map((m) => m.id) }, autoNew.length === 1 ? t("1 skill installed") : t("{n} skills installed", { n: autoNew.length }), undefined, t("Updating…"));
          b.classList.remove("busy");
        });
        u.title = !stale.length
          ? autoNew.length === 1 ? newAddTip(autoNew[0]) : t("Adds the {n} skills, each for the agents that have its repository's other skills", { n: autoNew.length })
          : stale.length === 1 ? t("Fetch {name} from GitHub again", { name: stale[0].name }) : t("Fetch the {n} skills GitHub changed again", { n: stale.length });
        rh.append(u);
      } else if (fresh.length > 1) {
        // picked from the menu: the bar says it is at work till it is done
        const u = button(updatingAll ? t("Updating…") : t("Update all"), "action lib-updall lib-updallnow", async () => {
          updatingAll = true;
          render();
          await updateAllSkills();
          updatingAll = false;
          render();
        });
        u.title = t("Fetch the {n} skills from GitHub again", { n: fresh.length });
        u.disabled = updatingAll;
        if (updatingAll) { u.classList.add("busy"); rh.append(u); }
        else updAll = [u, GLYPH.down];
      }
      // every one kept in ~/.agents/skills, moved into the library at once
      // (tnt1223); a row moves its own
      const kept = lib.skills.filter((s) => s.shared);
      const many = lib.skills.length > 1;
      rh.append(barMore([
        check, updAll, again,
        many && [foldAllButton(box, all), () => foldAllBtn?.textContent === t("Expand all") ? MOVE_DOWN : MOVE_UP],
        null,
        ...many && all.length ? everyButtons("skills", all).map((b) => [b, GLYPH.power]) : [],
        byAgentRows("skills").length && [byAgentButton("skills"), GLYPH.person],
        lib.projects?.length && projectAgents().length && [byProjectButton(), GLYPH.folder],
        kept.length > 1 && [handOverButton(kept), GLYPH.skill],
        null,
        many && [removeEveryButton("skills"), GLYPH.trash],
      ]));
      onlyBundle("skills", lib.skills);
      const scanHint = el("div", "lib-scanlisthint-wrap");
      scanHint.hidden = true;
      const checkNames = lib.skills.filter((s) => !s.missing).map((s) => s.name);
      // their descriptions in the app's language, asked about over the
      // list once; a filter finds a skill by either. The check's reminder
      // stays next to the list, whose place it keeps
      body.append(rh, ...bundleBar("skills"), skillAskLine(), scanHint);
      askAbouts(skillGroups().flatMap((g) => g.skills), () => { if (skillQuery.trim() && box.isConnected) drawSkills(box, all); });
      if (checkNames.length) withCheck((c) => c.listHint(lib, scanHint, checkNames));
      drawSkills(box, all);
      body.append(box);
    } else {
      skillRoute = "";
    }
    if (lib.skills.length && picking) body.append(pickBar(all));
    if (lib.newSkills?.length) renderNewSkills(body);
    // no agent here: nothing of agents' own skills, projects or folders
    if (agentless()) return;
    if (lib.skills.length || lib.projects.length) renderProjects(body, "skills");
    const skip = shownAgents().filter((a) => !a.skills);
    if (skip.length) body.append(el("p", "lib-aside", t("{agents} has no skills folder.", { agents: skip.map((a) => a.name).join(", ") })));
    body.append(...asleepAsides());
    // Desktop reads its skills list again only when its window is reloaded
    // (#638). Signed in to claude.ai it lists the account's skills alone,
    // never a local one (accountSkills; yxzlwz on X), so no reload shows them
    const desk = shownAgents().find((a) => a.id === "claude-desktop" && a.skills);
    if (desk?.accountSkills) {
      body.append(el("p", "lib-aside", t("Signed in to claude.ai, Claude Desktop lists only that account's skills, not the library's. Its Code tab uses the skills given to Claude Code; on a gateway, such as magpie's, Desktop lists the library's too.")));
    } else if (desk) {
      body.append(el("p", "lib-aside", t("Claude Desktop shows skill changes once its window is reloaded ({keys}). It gets a copy of each skill, and one you change in Desktop is left as it is.", { keys: /^Mac/.test(navigator.platform) ? "⌘R" : "Ctrl+R" })));
    }
  }

  // The Skills tab's In your agents part: the skills the agents have that
  // the library doesn't, and the ones by a library skill's name
  function renderFoundSkills(body, all, found, same) {
    // a glance hasn't looked through the agents' own skills yet (#541)
    if (lib.partial) {
      const rh = el("div", "row-head lib-found-wait");
      rh.setAttribute("aria-busy", "true");
      rh.append(el("span", "note", t("Looking through the agents' skill folders…")), el("span", "grow"));
      body.append(rh);
    } else if (found.length || same.length) {
      const fnames = lib.foundSkills.map((f) => f.name);
      if (pickFound === "skills" && fnames.length < 2) endFoundPick();
      for (const n of foundPicked) if (!fnames.includes(n)) foundPicked.delete(n);
      for (const n of foundErrs.keys()) if (!fnames.includes(n)) foundErrs.delete(n);
      const rh = el("div", "row-head lib-foundhead");
      // with no skill in the library there is no heading above for the
      // agent pick, and this list is every agent's skills in one (MetalHqa
      // on X found no pick): it sits here instead
      if (!lib.skills.length && all.length > 1) rh.append(skillAgentPick(all));
      // the segment names the part: the note leads, the actions at the end
      rh.append(el("span", "note", t("not in the library — bring one in to give it to the others")), el("span", "grow"));
      // every one at once, rather than a click for each
      if (found.length > 1) {
        const names = found.map((f) => f.name);
        const all = button(t("Bring in all"), "action lib-updall lib-importall", (e, b) => bringInMenu(b, "skills", found));
        all.title = t("Brings the {n} skills into the library: the agents that have them go on having them, and you can give them to the others", { n: names.length });
        rh.append(foundPickButton("skills"), all);
      }
      body.append(rh);
      const scanHint = el("div", "lib-scanlisthint-wrap");
      scanHint.hidden = true;
      body.append(scanHint);
      withCheck((c) => c.found.listHint(lib, scanHint, [...found.map((f) => f.name), ...same.map((f) => f.path)]));
      // picking, every row is there to be picked
      if (found.length) body.append(foldedFound("skills", found.map(foundSkillRow), pickFound === "skills", found.map((f) => f.name)));
      if (pickFound === "skills") body.append(foundPickBar("skills"));
      // an agent's own by a library skill's name is its own still, the
      // library's given to it or not (629911dw on X), and settled here
      if (same.length) body.append(foldedFound("same-name", same.map(sameNameRow), false, same.map((f) => f.path)));
    }
  }

  // Skills a check for updates found in the GitHub repositories the
  // library's skills came from, beside them, that the library doesn't have:
  // ones a repository added since, or one the picker showed and wasn't
  // picked before magpie kept which it showed. Each is added for the agents
  // that have its repository's others, or set aside so a check doesn't
  // offer it again.
  // what Add does with a skill a repository added
  function newAddTip(n) {
    const names = (n.agents || []).map(nameOf).join(", ");
    return names ? t("Adds it to the library for {agents}, which have its repository's other skills", { agents: names }) : t("Adds it to the library");
  }
  function renderNewSkills(body) {
    const list = lib.newSkills;
    const rh = el("div", "row-head lib-newhead");
    rh.append(el("span", "label", t("Also in their repositories")), el("span", "grow"));
    if (list.length > 1) {
      const ids = list.map((n) => n.id);
      const ign = button(t("Ignore all"), "lib-updall", () => change("skills/ignore-new", { names: ids }, t("{n} skills set aside", { n: ids.length })));
      ign.title = t("A check for updates won't offer these again");
      const add = button(t("Add all"), "action lib-updall", async (e, b) => {
        b.classList.add("busy");
        b.textContent = t("Adding…");
        await change("skills/add-new", { names: ids }, t("{n} skills added", { n: ids.length }));
        b.classList.remove("busy");
        b.textContent = t("Add all");
      });
      add.title = t("Adds the {n} skills, each for the agents that have its repository's other skills", { n: ids.length });
      rh.append(ign, add);
    }
    body.append(rh);
    const box = el("div", "list lib-list lib-newskills");
    for (const n of list) box.append(newSkillRow(n));
    body.append(box);
  }

  function newSkillRow(n) {
    const row = el("div", "row lib-row lib-newskill");
    const who = el("div", "who");
    const name = el("div", "name", n.displayName || n.name);
    if (skillProblem(n)) name.append(frontmatterTag(n));
    who.append(name);
    const sub = el("div", "sub", skillProblem(n) || n.description || "");
    sub.title = skillProblem(n) || n.description || "";
    who.append(sub);
    const src = el("div", "lib-src");
    if (n.kind === "folder") {
      // a folder the user added skills from: shown where it is
      src.append(pathLink(n.id));
    } else if (n.kind === "git" && !/^https?:\/\//.test(n.id)) {
      // an SSH address (git@host:path) or a file:// one: no page to open
      const a = el("span", "lib-srclink", n.id);
      a.title = n.id;
      src.append(a);
    } else {
      const a = el("a", "lib-srclink", n.kind === "git" ? n.id.replace(/^https?:\/\//, "") : n.repo + "/" + n.path);
      a.href = n.id;
      a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); browse(n.id); };
      src.append(a);
    }
    who.append(src);
    const have = el("div", "lib-have");
    // one find without its list of agents doesn't take the page down (#1217)
    const agents = n.agents || [];
    haveIcons(have, agents, "sameSkills");
    const ign = button(t("Ignore"), "", () => change("skills/ignore-new", { names: [n.id] }, t("{name} set aside", { name: n.name })));
    ign.title = t("A check for updates won't offer it again");
    const add = button(t("Add"), "action", async (e, b) => {
      b.classList.add("busy");
      await change("skills/add-new", { names: [n.id] }, t("{name} is in the library now", { name: n.name }));
      b.classList.remove("busy");
    });
    add.title = newAddTip(n);
    row.append(glyph(GLYPH.skills), who, have, ign, add);
    if (n.scan) withCheck((k) => k.pickTag(n.scan, name, row));
    return row;
  }

  // ---------- the library's skills, by where they came from ----------

  // Hundreds of skills were one list of rows, every one of them drawn with
  // a chip for each agent — thousands of icons laid out and painted on each
  // redraw, scroll and hover. They're grouped by the GitHub repository they
  // came from (the ones on this computer together), a big group again by
  // the folder they sit in there (or the start of their names), and a
  // group's rows are a window on its list: only those near the view are
  // drawn, the rest is room kept for them, so a scroll through a thousand
  // skills draws a few rows now and then instead of laying out and painting
  // each as it comes into view.
  let picking = "";            // "skills" or "servers": that page's rows have a box each, to pick some (#791, #1027)
  let naming = false;          // the pick bar asks the name of a group to put them in
  const picked = new Set();    // the names picked
  const pickErrs = new Map();  // name → why Remove left it, as the bar's Remove said (#1852)
  // the skills "In your agents" have a Select of their own, to take several
  // out of the agents at once (wongxy on Discord): never with the library's.
  // It brings several in too, and the servers' has the same (@jtbbtnt54249
  // on X: bringing in one agent's and giving them to the others was a
  // click for each). "skills" or "servers", the list picking
  let pickFound = "";
  // the row a shift-click picks from: { set, name }
  let pickAnchor = null;
  const foundPicked = new Set();
  const foundErrs = new Map();
  let skillQuery = "";         // what the filter over the skills holds
  let skillTimer = 0;          // the filter's redraw, waiting for typing to pause
  const unfiltered = new Set(); // groups folded while filtering, till the filter changes
  let folds = {};              // group → true when folded, false when opened by hand
  try { folds = JSON.parse(localStorage.getItem("magpie.libSkillFolds") || "{}") || {}; } catch {}
  function saveFolds() { try { localStorage.setItem("magpie.libSkillFolds", JSON.stringify(folds)); } catch {} }
  // A project card's groups keep their folds apart from the Library's list
  // (a folder has the Library's groups as well): dir + "\n" + group key.
  let projFolds = {};
  try { projFolds = JSON.parse(localStorage.getItem("magpie.libProjectFolds") || "{}") || {}; } catch {}
  function saveProjFolds() { try { localStorage.setItem("magpie.libProjectFolds", JSON.stringify(projFolds)); } catch {} }
  function setProjFold(dir, key, on) { projFolds[dir + "\n" + key] = on; saveProjFolds(); }
  const repoOf = (u) => (u || "").replace(/^https:\/\/github\.com\//, "").split("/").slice(0, 2).join("/");
  // the repository a skill from another git host (kind "git") came from,
  // as the page names it: its address, without https:// or a folder in it
  const gitRepoOf = (s) => (s.kind === "git" ? (s.source || "").replace(/^https?:\/\//, "").replace(/\/-\/tree\/.*$/, "") : "");
  // the repository a skill came from, however it came in: magpie traces
  // one not installed from GitHub too (the skills CLI's lock, the git
  // checkout it's in), so a repository's skills are one group (White
  // Immortal on Discord). owner/repo on GitHub, host/path elsewhere.
  const skillRepo = (s) => s.repo || (s.kind === "github" ? repoOf(s.source) : s.origin ? repoOf(s.origin) : "");
  // a host's (with a path, or a site's kit of skills alone, #1862) or GitHub's
  const repoURL = (r) => (/^[^/]+\.[^/]+(\/|$)/.test(r) ? "https://" + r : "https://github.com/" + r);
  // A short display name, with the full repository identifying its group
  // and supplying its links, searches and updates (#8796)
  const repoLabel = (r) => /^[^/]+\.[^/]+\//.test(r) ? r.split("/").slice(1).slice(-2).join("/") : r;
  const MANY = 40;   // a group bigger than this starts folded, and so do its parts
  const SPLIT = 8;   // a group bigger than this is split by folder, or by name
  // Heights the rows have (library.css): a list's room is known without
  // drawing it, but for a row its tags make taller (rowSizes).
  const ROW_H = 51, SUB_H = 36;
  // and a skill off on this computer has its tag on a line of its own
  // under the name (Tao on Discord: its description and path were cut off)
  const HERE_H = 23;
  // and so has one that calls a skill of its repository its agents don't
  // get (skillCallsLine)
  const skillH = (s) => ROW_H + (s.offHere || callsLined(s) ? HERE_H : 0);

  // By source (the groups, as they always were) or one flat list of every
  // skill by name, A→Z or Z→A (#481)
  const SKILL_SORTS = () => [["source", t("By source")], ...NAME_SORTS];
  // the groups, and each skill's text to filter by, worked out once for
  // each answer from magpie and each pick
  let grouped = {}; // sort → { lib, groups }
  // bySource: the project picker's grouping, whatever sort the list has
  function skillGroups(bySource = false) {
    const pick = bySource ? "source" : sortOf("libSkills", SKILL_SORTS());
    if (grouped[pick]?.lib === lib) return grouped[pick].groups;
    if (pick !== "source") {
      const skills = [...lib.skills].sort(byName(pick));
      const g = { key: "flat", repo: "", skills, parts: null,
        text: new Map(skills.map((s) => [s, (s.name + " " + (s.note || "") + " " + (s.description || "") + " " + (s.bundle || "") + " " + skillRepo(s)).toLowerCase()])) };
      grouped[pick] = { lib, groups: [g] };
      return grouped[pick].groups;
    }
    const groups = sourceSkillGroups(lib.skills, true);
    grouped[pick] = { lib, groups };
    return groups;
  }

  // Skills grouped by where they came from, out of the list given: all of
  // the library's for its own list, a project's few for its card. The
  // user's own groups first, in the order made, each skill in its group
  // rather than its source's (#791).
  function sourceSkillGroups(skills, sort = true) {
    const mine = (lib.skillGroups || []).map((u) => ({ key: "my:" + u.name, repo: "", mine: u.name, skills: [], names: u.skills }));
    const inMine = new Map();
    for (const g of mine) for (const n of g.names) inMine.set(n, g);
    const by = new Map();
    for (const s of skills) {
      const own = inMine.get(s.name);
      if (own) { own.skills.push(s); continue; }
      const repo = skillRepo(s);
      const key = repo ? "gh:" + repo.toLowerCase() : "local";
      let g = by.get(key);
      if (!g) by.set(key, (g = { key, repo, skills: [] }));
      g.skills.push(s);
    }
    // Installed from GitHub (in the Library's search, Install, or by CC
    // Switch) above, this computer's below (#1031, mintonight): a
    // repository traced for skills only found here, and a group of the
    // user's with any of those in it, are with On this computer. One
    // author's repositories above are one group, each a part when many
    // (oil-oil/oil-ui, oil-oil/oil-ppt…): skills.sh lists many authors'
    // skills a repository each.
    const online = (s) => s.kind === "github" || !!s.origin;
    const repos = [...by.values()].filter((g) => g.key !== "local");
    const up = repos.filter((g) => g.skills.some(online)), down = repos.filter((g) => !g.skills.some(online));
    const owners = new Map();
    for (const g of up) {
      if (/^[^/]+\.[^/]+\//.test(g.repo)) continue; // another git host's
      const o = g.repo.split("/")[0].toLowerCase();
      if (!owners.has(o)) owners.set(o, []);
      owners.get(o).push(g);
    }
    for (const [o, gs] of owners) {
      if (gs.length < 2) continue;
      const all = { key: "owner:" + o, repo: gs[0].repo.split("/")[0], owner: true, skills: gs.flatMap((g) => g.skills) };
      up.splice(up.indexOf(gs[0]), 1, all);
      for (const g of gs.slice(1)) up.splice(up.indexOf(g), 1);
    }
    const byRepo = (a, b) => a.repo.localeCompare(b.repo);
    const mineHere = (g) => !g.skills.every(online);
    const groups = [...mine.filter((g) => g.skills.length && !mineHere(g)), ...up.sort(byRepo),
      ...mine.filter((g) => g.skills.length && mineHere(g)), ...down.sort(byRepo), ...(by.has("local") ? [by.get("local")] : [])];
    for (const g of groups) {
      if (sort) {
        g.skills.sort((a, b) => a.name.localeCompare(b.name));
        g.text = new Map(g.skills.map((s) => [s, (s.name + " " + (s.note || "") + " " + (s.description || "") + " " + (s.bundle || "") + " " + (g.mine || (g.owner ? skillRepo(s) : g.repo))).toLowerCase()]));
      }
      g.parts = g.mine ? null : partsOf(g);
    }
    return groups;
  }

  // A big group's parts. A repository's: by the folder its skills sit in
  // there when they sit in more than one, else by the start their names
  // share ("gh-review", "gh-triage" → gh), a start three or more share
  // being a part and the rest one more. On this computer the start comes
  // first (#791, mintonight: lark-* among skills in two folders, or a few
  // lark-* among many, had no part of their own), since the folder there
  // is only where an installer put a skill, and the rest go by folder.
  // Nothing is fetched: it's all in where each skill came from.
  function partsOf(g) {
    if (g.skills.length <= SPLIT) return null;
    const split = (skills, keyOf) => {
      const m = new Map();
      for (const s of skills) {
        const k = keyOf(s);
        if (!m.has(k)) m.set(k, []);
        m.get(k).push(s);
      }
      return m.size > 1 ? m : null;
    };
    const folderIn = (s) => {
      if (s.kind === "github") {
        // …/tree/<ref>/<path to the folder>/<skill>
        const m = /^https:\/\/github\.com\/[^/]+\/[^/]+\/tree\/[^/]+\/(.+)$/.exec(s.source || "");
        return m ? m[1].split("/").slice(0, -1).join("/") : "";
      }
      if (s.kind === "git") {
        // GitLab's …/-/tree/<ref>/<path to the folder>/<skill>
        const m = /\/-\/tree\/[^/]+\/(.+)$/.exec(s.source || "");
        return m ? m[1].split("/").slice(0, -1).join("/") : "";
      }
      if (s.kind === "folder") return tilde((s.source || "").replace(/[\\/][^\\/]+[\\/]?$/, ""));
      return "";
    };
    const byStart = () => {
      const segs = (s) => s.name.toLowerCase().split(/[-_:.\s]+/).filter(Boolean);
      // a start every name has says nothing: the part after it does
      const all = g.skills.map(segs);
      let skip = 0;
      while (all.every((x) => x.length > skip + 1 && x[skip] === all[0][skip])) skip++;
      const lead = new Map();
      for (const x of all) if (x.length > skip + 1) lead.set(x[skip], (lead.get(x[skip]) || 0) + 1);
      return split(g.skills, (s) => { const x = segs(s); const k = x.length > skip + 1 ? x[skip] : ""; return lead.get(k) >= 3 ? k : ""; });
    };
    const label = (key, mono) => key || (mono ? (g.repo ? t("At the top of the repository") : t("Kept in the library")) : t("Others"));
    const order = (a, b) => (!a.key) - (!b.key) || a.mono - b.mono || a.key.localeCompare(b.key);
    // an author's: by repository
    if (g.owner) {
      return [...split(g.skills, (s) => skillRepo(s).toLowerCase())]
        .map(([key, skills]) => ({ key: "repo:" + key, skills, mono: true, label: skillRepo(skills[0]) })).sort(order);
    }
    if (g.repo) {
      // the folder in the repository is known of those installed from it
      // only: one traced to it goes by its name with the rest
      let m = g.skills.every((s) => s.kind === "github" || s.kind === "git") ? split(g.skills, folderIn) : null, mono = true;
      if (!m) { mono = false; m = byStart(); }
      if (!m) return null;
      return [...m].map(([key, skills]) => ({ key, skills, mono, label: label(key, mono) })).sort(order);
    }
    const starts = byStart();
    const named = starts ? [...starts].filter(([k]) => k) : [];
    const rest = starts ? starts.get("") || [] : g.skills;
    const folders = split(rest, folderIn);
    const parts = named.map(([key, skills]) => ({ key, skills, mono: false, label: key }));
    if (folders) for (const [key, skills] of folders) parts.push({ key: "dir:" + key, skills, mono: true, label: label(key, true) });
    else if (rest.length) parts.push({ key: "", skills: rest, mono: false, label: label("", false) });
    return parts.length > 1 ? parts.sort(order) : null;
  }

  function skillFilter(box, all) {
    const f = el("input", "lib-filter lib-skillq");
    f.type = "search";
    f.dataset.lib = "skillq";
    f.placeholder = t("Filter {n} skills…", { n: lib.skills.length });
    f.spellcheck = false;
    f.autocomplete = "off";
    f.value = skillQuery;
    // what's typed is kept at once (a redraw of the page shows it), the
    // rows drawn again once typing pauses
    const redraw = () => { clearTimeout(skillTimer); unfiltered.clear(); if (box.isConnected) drawSkills(box, all); };
    f.oninput = () => { skillQuery = f.value; clearTimeout(skillTimer); skillTimer = setTimeout(redraw, 120); };
    f.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Escape" && f.value) { e.preventDefault(); f.value = ""; skillQuery = ""; redraw(); }
    };
    return f;
  }

  // One agent's skills (MetalHqa on X: every agent's in one list): the
  // library's it has, ticked or read itself (~/.agents/skills, or through
  // another's folder, as its chip is lit), and those only in its own
  // folder. The list narrows as the filter's does; nothing is given or
  // taken. Kept while the window is open, as the filter is.
  let skillAgent = "";
  // While the skill router is on, filter by whether a skill goes through it
  // (new_niu_ma on X): "" all, "routed" listed in it, "direct" kept out of it
  // (marked direct or manual-only, matching routable() in skill_router.go).
  let skillRoute = "";
  const skillDirect = (s) => s.router === "direct" || !!s.manual;
  const skillRouteMatch = (s) => !skillRoute || (skillRoute === "direct" ? skillDirect(s) : !skillDirect(s));
  const skillNarrowed = (q) => !!(q || skillAgent || skillRoute);
  const hasSkill = (s, id) => (s.agents || []).includes(id) || !!s.always?.includes(id)
    || (agentOf(id)?.skillsAlso || []).some((o) => (s.agents || []).includes(o));
  const foundHas = (f, id) => f.agents.includes(id) || !!f.copies?.includes(id);
  const foundShown = () => (skillAgent ? lib.foundSkills.filter((f) => foundHas(f, skillAgent)) : lib.foundSkills);
  // the agents' own skills by the library's skills' names (sameNameSkills):
  // the agent picked has its own, in its folder, given the library's or not
  const sameShown = () => (lib.partial ? [] : (lib.sameNameSkills || []).filter((f) => !skillAgent || f.agents.includes(skillAgent)));
  // the app's menu, each agent with its icon and how many it has, as
  // Sessions' agent menu is; the button says the agent picked
  function skillAgentPick(all) {
    const found = lib.partial ? [] : lib.foundSkills;
    const same = lib.partial ? [] : lib.sameNameSkills || [];
    // its own by a library skill's name counts once: as the library's when
    // that's ticked for it, as its own when not
    const n = (id) => lib.skills.filter((s) => hasSkill(s, id)).length + found.filter((f) => foundHas(f, id)).length
      + same.filter((f) => f.agents.includes(id) && !lib.skills.some((s) => s.name === f.name && hasSkill(s, id))).length;
    const agents = all.map((a) => ({ v: a.id, name: a.name, icon: a.icon, note: String(n(a.id)), literalName: true })).filter((o) => o.note !== "0" || o.v === skillAgent);
    const cur = agents.find((o) => o.v === skillAgent);
    const b = menuButton(cur ? cur.name : t("All agents"), "lib-skillagent" + (cur ? " set" : ""), () => {
      if (b.classList.contains("open")) return closeProtoMenu();
      const opts = [{ v: "", name: t("All agents"), note: String(lib.skills.length + found.length), literalName: true }, ...agents];
      openProtoMenu(b, opts, skillAgent, (v) => { skillAgent = v; unfiltered.clear(); render(); }, "Agent", "lib-agentmenu");
      document.querySelectorAll(".lib-agentmenu .pm-item").forEach((it, i) => it.firstChild.after(opts[i].icon ? icon(opts[i].icon) : el("span", "ic")));
    });
    if (cur) b.prepend(icon(cur.icon));
    b.title = cur ? cur.name : "";
    b.hidden = agents.length < 2 && !cur;
    return b;
  }

  // What a group shows: its skills the filter matches, and whether it's
  // folded. While filtering a group is open unless folded since the filter
  // changed; else as the user last left it, or folded when there are many.
  function skillRoutePick() {
    const direct = lib.skills.filter(skillDirect).length;
    const opts = [
      { v: "", name: t("All"), note: String(lib.skills.length), literalName: true },
      { v: "routed", name: t("Through the router"), note: String(lib.skills.length - direct), literalName: true },
      { v: "direct", name: t("Not through the router"), note: String(direct), literalName: true },
    ];
    const cur = skillRoute ? opts.find((o) => o.v === skillRoute) : null;
    const b = menuButton(cur ? cur.name : t("Skill router"), "lib-skillroute" + (cur ? " set" : ""), () => {
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, opts, skillRoute, (v) => { skillRoute = v; unfiltered.clear(); render(); }, "Skill router", "lib-routemenu");
    });
    b.title = cur ? cur.name : "";
    return b;
  }

  // the filter matches a skill's plugin too (#7280), and a plugin's tag
  // picked shows only what it brought
  const skillHits = (g, q) => {
    const b = bundleOnly.skills, a = skillAgent, r = skillRoute;
    return q || b || a || r ? g.skills.filter((s) => {
      const full = a || r ? skillNamed(s.name) || s : s;
      return (!b || s.bundle === b) && (!a || hasSkill(full, a)) && (!r || skillRouteMatch(full)) && (!q || g.text.get(s).includes(q) || skillAboutOf(s.description).toLowerCase().includes(q));
    }) : g.skills;
  };
  const groupFolded = (g, q) => (q ? unfiltered.has(g.key) : folds[g.key] ?? lib.skills.length > MANY);

  // Collapse all / Expand all (#1862, WardLu): every group the list shows
  // folded, or opened, at once. Only how the list looks changes, never what
  // an agent has. Not filtering, it is the groups' kept folds, as a click
  // on each heading would leave them; while filtering, it folds or opens
  // the groups the filter shows, till the filter changes, as a heading's
  // click does then. A part inside a group keeps its own fold.
  // The ⋯ at a list's heading (ryanpascal on Discord): the actions used
  // now and then, the app's own row menu. Each is [button, icon], a button
  // made as the bar's own would be, so its name, title and whether it can
  // be used are read when the menu opens; null is a line between them, and
  // a hidden button, or a false one (not there), is left out. The menu's item keeps the
  // button's lib-* names, which the tests click.
  function barMore(entries) {
    const b = el("button", "text action lib-updall lib-barmore");
    b.type = "button";
    b.title = t("More");
    b.setAttribute("aria-label", t("More"));
    b.setAttribute("aria-haspopup", "menu");
    b.append(svg(DOTS, 14, 2));
    b.hidden = !entries.some(Boolean);
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeAgentMenu();
      const acts = [], cls = [];
      let sep = false;
      for (const x of entries) {
        if (x === null) { sep = acts.length > 0; continue; }
        if (!x) continue;
        const [btn, icon] = x;
        if (btn.hidden) continue;
        acts.push({ name: btn.textContent, literal: true, icon: typeof icon === "function" ? icon() : icon, off: btn.disabled, tip: btn.title, sep, run: (ev) => btn.onclick(ev) });
        cls.push([...btn.classList].filter((c) => c.startsWith("lib-") && c !== "lib-updall"));
        sep = false;
      }
      if (!acts.length) return;
      openRowMenu(b, acts);
      agentMenu?.box.querySelectorAll(".rm-item").forEach((it, i) => it.classList.add(...cls[i]));
    };
    return b;
  }

  let foldAllBtn = null;
  function foldAllButton(box, all) {
    const b = button("", "lib-updall lib-foldall", () => {
      const q = skillQuery.trim().toLowerCase(), narrow = skillNarrowed(q);
      const shown = skillGroups().filter((g) => skillHits(g, q).length);
      if (shown.length < 2) return;
      const fold = shown.some((g) => !groupFolded(g, narrow));
      for (const g of shown) {
        if (narrow) { if (fold) unfiltered.add(g.key); else unfiltered.delete(g.key); }
        else folds[g.key] = fold;
      }
      if (!narrow) saveFolds();
      if (box.isConnected) drawSkills(box, all);
    });
    b.hidden = true; // till the list is drawn, which says
    foldAllBtn = b;
    return b;
  }
  // the button as the groups drawn are: hidden with one group or none
  function paintFoldAll(shown, q) {
    const b = foldAllBtn;
    if (!b) return;
    b.hidden = shown.length < 2;
    const fold = shown.some((g) => !groupFolded(g, q));
    b.textContent = fold ? t("Collapse all") : t("Expand all");
    b.title = q ? (fold ? t("Fold every group that matches the filter") : t("Open every group that matches the filter"))
      : fold ? t("Fold every group") : t("Open every group");
  }

  // The skills' lists as last drawn into a box: a group's list keeps its
  // rows through a filter or a fold, and draws only those it hasn't.
  let drawn = null; // { box, lists: Map group → window }
  function drawSkills(box, all) {
    // every hand on the page as wide as the widest a row can have, every
    // agent shown and none behind +n: All, and the chips' end, sit at one x
    // down the list, a heading's and a part's too (YujunT46308 on X: each
    // row's All at another x, the headings' further left). A row's hand
    // is its agents and the gone ones it still names, profiles as one chip.
    const every = withGone(all, lib.skills.flatMap((s) => s.agents || []), "skills");
    box._handCols = handOf(every, profileFamilies(every)).length;
    box.style.setProperty("--lib-hand-cols", box._handCols);
    box.classList.toggle("picking", !!picking);
    const groups = skillGroups();
    const q = skillQuery.trim().toLowerCase(), narrow = skillNarrowed(q);
    if (drawn?.box !== box) drawn = { box, lists: new Map() };
    const hitsOf = (g) => skillHits(g, q);
    const cards = [];
    const single = groups.length === 1;
    const redraw = () => { drawSkills(box, all); };
    const shown = [];
    for (const g of groups) {
      const hits = hitsOf(g);
      if (!hits.length) continue;
      if (!single) shown.push(g);
      const folded = !single && groupFolded(g, narrow);
      let w = drawn.lists.get(g.key);
      if (!folded) {
        if (!w) drawn.lists.set(g.key, (w = windowed()));
        w.el.classList.toggle("parted", !!g.parts);
        w.el.classList.toggle("has-logo", hits.some((s) => !!s.icon));
        w.set(groupItems(g, hits, all, narrow, redraw));
      }
      // from one place only: its list with no heading over it
      if (single) {
        const card = el("div", "list lib-list lib-vcard");
        w.el.classList.add("bare");
        card.append(w.el);
        cards.push(card);
      } else cards.push(groupCard(g, hits, all, folded, narrow, w, redraw));
    }
    if (!cards.length) {
      const msg = q ? t("No skill matches “{q}”.", { q: skillQuery.trim() })
        : skillAgent && skillRoute ? t("No skill matches the current filter.")
        : skillRoute === "direct" ? t("No skill is kept out of the router.")
        : skillRoute === "routed" ? t("No skill goes through the router.")
        : t("{agent} has none of the library's skills.", { agent: nameOf(skillAgent) });
      cards.push(el("div", "list lib-none", msg));
    }
    box.replaceChildren(...cards);
    paintFoldAll(shown, narrow);
    if (box.isConnected) { syncLists(); if (picking) syncPicks(); } // the bar's All counts what the filter shows
  }

  // A group's list: its skills, or its parts, each a heading over its own.
  function groupItems(g, hits, all, filtering, redraw) {
    const row = (s) => ({ key: "s\n" + s.name, h: skillH(skillNamed(s.name) || s), make: () => skillRow(skillNamed(s.name) || s, all) });
    if (!g.parts) return hits.map(row);
    const hit = hits.length === g.skills.length ? null : new Set(hits);
    const items = [];
    for (const p of g.parts) {
      const ph = hit ? p.skills.filter((s) => hit.has(s)) : p.skills;
      if (!ph.length) continue;
      const fk = g.key + "\n" + p.key;
      const folded = filtering ? unfiltered.has(fk) : folds[fk] ?? g.skills.length > MANY;
      items.push({ key: ["p", p.key, folded, filtering, ph.length].join("\n"), h: SUB_H, make: () => partHead(g, p, ph, folded, filtering, fk, redraw, all) });
      if (!folded) for (const s of ph) items.push(row(s));
    }
    return items;
  }

  function partHead(g, p, hits, folded, filtering, fk, redraw, all) {
    const head = el("div", "row lib-row click lib-subhead" + (folded ? "" : " open"));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 10, 1.7));
    const n = p.skills.length;
    if (picking) head.append(pickAll(hits));
    head.append(chev, el("span", "name" + (p.mono && p.key ? " mono" : ""), p.label),
      el("span", "sub", filtering && hits.length !== n ? t("{n} of {total}", { n: hits.length, total: n }) : String(n)));
    if (folded) head.append(liveDot(hits));
    // a dot when GitHub changed some of its skills
    const stale = p.skills.filter((s) => s.check?.status === "update" && !isGone(s)).length;
    if (stale) {
      const dot = el("span", "lib-dot");
      dot.title = stale === 1 ? t("1 skill has an update") : t("{n} skills have updates", { n: stale });
      head.append(dot);
    }
    // its skills on or off for an agent at once, as a group's are (#791)
    head.append(el("span", "grow"));
    // a part's skills removed together, as its group's are; ahead of the
    // chips, as a row's buttons are, so the chips end where the rows' do
    const acts = el("div", "lib-rowacts");
    acts.append(removeGroupButton(hits, (g.mine || repoLabel(g.repo) || t("On this computer")) + " › " + p.label));
    head.append(acts);
    if (all.length) {
      const live = p.skills.map((s) => skillNamed(s.name) || s);
      head.append(groupChips(live, all, null));
    }
    head.title = folded ? t("Show its skills") : t("Hide its skills");
    // a click draws it anew, and the first part's only neighbour above is
    // the list's empty pad: the page held the next part's heading, pushed
    // down by the rows opened, and scrolled the clicked one away
    // (jinpwng on X). Held is its list instead, whose top doesn't move.
    head.dataset.unrolls = "";
    head.onclick = () => {
      if (filtering) { if (folded) unfiltered.delete(fk); else unfiltered.add(fk); }
      else { folds[fk] = !folded; saveFolds(); }
      redraw();
    };
    return head;
  }

  // the skill as magpie last said, for a row drawn after the list was:
  // a row scrolled away and back is drawn from what the page has now
  let named = null;
  function skillNamed(name) {
    if (named?.lib !== lib) named = { lib, by: new Map(lib.skills.map((s) => [s.name, s])) };
    return named.by.get(name);
  }

  function groupCard(g, hits, all, folded, filtering, w, redraw) {
    const card = el("div", "list lib-card lib-group");
    card.dataset.group = g.key;
    const head = el("div", "row lib-row click lib-grouphead" + (folded ? "" : " open"));
    const who = el("div", "who");
    const title = g.mine || repoLabel(g.repo) || t("On this computer");
    const name = el("div", "name" + (g.repo ? " mono" : ""), title);
    if (folded) name.append(liveDot(hits));
    who.append(name);
    const n = g.skills.length;
    const sub = el("div", "sub", filtering && hits.length !== n ? t("{n} of {total} skills", { n: hits.length, total: n })
      : n === 1 ? t("1 skill") : t("{n} skills", { n }));
    // those kept in ~/.agents/skills, which some agents read themselves:
    // said on the heading, before its chips are clicked (#1862)
    const shared = g.skills.filter((s) => all.some((a) => s.always?.includes(a.id)));
    if (shared.length) {
      const readers = all.filter((a) => shared.some((s) => s.always.includes(a.id))).map((a) => a.name).join(", ");
      const note = el("span", "lib-itself", " · " + t("{n} in ~/.agents/skills", { n: shared.length }));
      sub.title = t("{agents} read ~/.agents/skills themselves: they have these {n} whatever is ticked here, and turning the group off for them leaves those on", { agents: readers, n: shared.length });
      sub.append(note);
    }
    who.append(sub);
    const tags = el("div", "lib-tags");
    // one changed here is updated from its own row, which asks first (#1449)
    const stale = g.skills.filter(updatesPlainly);
    const gone = g.skills.filter((s) => isGone(skillNamed(s.name) || s));
    if (gone.length) tags.append(cleanUpButton(gone.map((s) => skillNamed(s.name) || s)));
    // every update in this group alone: the bar's Update {n} above is the
    // same button, so the heading doesn't say it twice (jtbbtnt54249 on X)
    const barSame = stale.length === lib.skills.filter(updatesPlainly).length;
    if (stale.length && !barSame) {
      const u = button(t("Update {n}", { n: stale.length }), "action lib-updall", async (e, b) => {
        b.classList.add("busy");
        b.textContent = t("Updating…");
        await updateAllSkills(stale.map((s) => s.name));
      });
      u.title = stale.length === 1 ? t("Fetch {name} from GitHub again", { name: stale[0].name }) : t("Fetch the {n} skills GitHub changed again", { n: stale.length });
      tags.append(u);
    }
    const have = groupChips(g.skills, all, title);
    const acts = el("div", "lib-rowacts");
    // a group of the user's is renamed in place, or let go: its skills go
    // back to their sources' groups, and stay in the library as they are
    if (g.mine) {
      const rn = button(t("Rename"), "lib-updall lib-grouprename", () => renameGroup(g, name));
      rn.title = t("Rename this group");
      const un = button(t("Ungroup"), "lib-updall lib-ungroup", () => ungroup(g.mine, null));
      un.title = t("Let this group go: its skills go back to where they came from, and stay as they are");
      tags.append(rn, un);
    }
    if (g.repo) {
      const o = button("", "lib-icon", () => browse(repoURL(g.repo)));
      o.append(svg(GLYPH.out, 13, 1.4));
      o.title = repoURL(g.repo).startsWith("https://github.com/") ? t("Open {repo} on GitHub", { repo: g.repo }) : t("Open {repo}", { repo: g.repo });
      acts.append(o);
    }
    // every skill of the group at once, through the same sheet and
    // removal as Select's Remove… (rigentei on X: one row's trash at a
    // time, or Remove all); filtering, only those the filter shows
    acts.append(removeGroupButton(hits, title));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    const pic = g.repo ? mark(g.skills.find((s) => s.icon)?.icon, GLYPH.skill, title) : glyph(g.mine ? GLYPH.skill : GLYPH.folder);
    if (picking) head.append(pickAll(hits));
    // its buttons ahead of the chips, as a row's are: the chips end over
    // the rows' (library.css keeps the chevron's room at a row's end)
    head.append(pic, who, tags, acts, have, chev);
    head.title = folded ? t("Show its skills") : t("Hide its skills");
    head.onclick = () => {
      if (filtering) { if (folded) unfiltered.delete(g.key); else unfiltered.add(g.key); }
      else { folds[g.key] = !folded; saveFolds(); }
      redraw();
    };
    card.append(head);
    if (!folded) card.append(w.el);
    return card;
  }

  // A group's chips: which agents have its skills, all of them or some,
  // and a click gives an agent every one of them or takes them all (#787,
  // mintonight: a repository's skills were on or off one row at a time).
  // A chip is lit when its agent has them all; one with some is half lit,
  // and a click gives it the rest. All gives them to every agent shown.
  // A part's chips (#791, mintonight: the lark-* skills of Feishu's pack
  // on or off together) and a pick's are the same, said of so many skills
  // rather than of a repository.
  // Servers picked (#1027) are the same, counted of those an agent can
  // reach: one given every server it can reach of them has them all, and
  // one that can reach none of them can't be given them.
  // A skill kept in ~/.agents/skills is had by an agent that reads that
  // folder itself whatever is ticked (alwaysFor): a group's chips count, and
  // give or take, only the skills magpie decides for each agent (#1862,
  // WardLu: the group's chip went off and its rows stayed lit). An agent
  // that reads every one of them itself is lit and locked, as a row's chip
  // is; one that reads some says how many, before the click and after it.
  function groupChips(skills, all, repo, kind = "skills", key = null) {
    if (kind === "skills") skills = skills.map((s) => skillNamed(s.name) || s);
    const servers = kind === "servers", hooks = kind === "hooks";
    const n = skills.length, names = skills.map((s) => s.name);
    const own = (s, a) => !s.always?.includes(a.id);
    const can = (s, a) => (servers ? !!reaches(s)(a) : hooks ? !hookBlocked(s)(a) : own(s, a));
    const reach = (a) => skills.filter((s) => can(s, a)).length;
    const count = (a) => skills.filter((s) => can(s, a) && s.agents?.includes(a.id)).length;
    const itself = (a) => (servers || hooks ? 0 : skills.filter((s) => !own(s, a)).length);
    const full = all.filter((a) => reach(a) && count(a) === reach(a)).map((a) => a.id);
    // each agent is sent the names it can be given: a skill it reads
    // itself is left as it is, so a group's agents may go in more than one
    function send(ids, on, anchor) {
      const by = new Map();
      for (const id of ids) {
        const a = all.find((x) => x.id === id);
        const ns = servers || hooks || !a ? names : skills.filter((s) => own(s, a)).map((s) => s.name);
        const k = ns.join("\n");
        if (!by.has(k)) by.set(k, { names: ns, agents: [], on });
        by.get(k).agents.push(id);
      }
      for (const body of by.values()) {
        const path = kind + "/agents-some";
        writeChips({ path, key: path + "\n" + body.names.join("\n"), list: kind, names: new Set(body.names), body, anchor,
          apply: (x) => {
            const agents = new Set(x.agents);
            for (const id of body.agents) {
              if (!on) agents.delete(id);
              else if (can(x, all.find((a) => a.id === id))) agents.add(id);
            }
            return [...agents];
          },
          done: (v) => say(v, on ? body.agents : [], on ? [] : body.agents) });
      }
    }
    const change = (next, anchor) => {
      send(next.filter((id) => !full.includes(id)), true, anchor);
      send(full.filter((id) => !next.includes(id)), false, anchor);
    };
    function say(v, on, off) {
      const who = (ids) => ids.map(nameOf).join(", ");
      // taken from an agent that still reads some of them itself: said so
      const still = off.map((id) => all.find((x) => x.id === id)).filter((a) => a && itself(a));
      const kept = still.length ? " — " + t("{agent} still reads {n} of them from ~/.agents/skills itself", { agent: still[0].name, n: itself(still[0]) })
        + (still.length > 1 ? " " + t("(and {n} more)", { n: still.length - 1 }) : "") : "";
      report(v.result, (repo != null
        ? (on.length ? t("{repo}'s skills are on for {agents}", { repo, agents: who(on) }) : t("{repo}'s skills are off for {agents}", { repo, agents: who(off) }))
        : n === 1 ? (on.length ? t("{name} is on for {agents}", { name: names[0], agents: who(on) }) : t("{name} is off for {agents}", { name: names[0], agents: who(off) }))
        : servers ? (on.length ? t("{n} servers are on for {agents}", { n, agents: who(on) }) : t("{n} servers are off for {agents}", { n, agents: who(off) }))
        : hooks ? (on.length ? t("{n} hooks are on for {agents}", { n, agents: who(on) }) : t("{n} hooks are off for {agents}", { n, agents: who(off) }))
        : on.length ? t("{n} skills are on for {agents}", { n, agents: who(on) }) : t("{n} skills are off for {agents}", { n, agents: who(off) })) + kept);
    }
    key ||= "group\n" + kind + "\n" + names.join("\n");
    change.key = key;
    change.binding = { list: kind, names, all, repo, key };
    // an agent's profiles are one chip here too (Yanzhongixuy on X: a
    // repository's heading drew an icon for each of twenty Hermes profiles)
    change.rows = true;
    const box = agentChips(all, full, change, { all: true, blocked: servers ? (a) => (reach(a) ? "" : n === 1 ? sseBlocked(skills[0])(a) : t("{agent} can reach none of these servers", { agent: a.name }))
      : hooks ? (a) => (reach(a) ? "" : n === 1 ? hookBlocked(skills[0])(a) : t("{agent} can run none of these hooks", { agent: a.name })) : null,
    always: servers || hooks || !n ? null : (a) => (reach(a) ? "" : n === 1 ? alwaysFor(skills[0])(a)
      : t("{agent} reads ~/.agents/skills itself, where all of these are kept — it has them whatever is ticked here", { agent: a.name })),
    has: (a) => count(a) > 0, used: listUsed(servers ? "servers" : hooks ? "hooks" : "skills"), dress });
    return box;
    function dress(box) {
      box.classList.add("lib-groupchips");
      // a profiles chip is half lit when a profile of it has some of the skills
      for (const c of box.querySelectorAll(".lib-ag[data-members]")) {
        const ms = idsOf(c).map((id) => all.find((x) => x.id === id)).filter((a) => a && reach(a));
        if (ms.some((a) => count(a) && count(a) < reach(a)) || (ms.some((a) => count(a)) && !c.classList.contains("on"))) c.classList.add("some");
      }
      for (const c of box.querySelectorAll(".lib-ag[data-agent]")) {
        const a = all.find((x) => x.id === c.dataset.agent), k = count(a), m = reach(a);
        if (!m) continue;
        if (k && k < m) c.classList.add("some");
        c.title = hooks
          ? (k === m ? t("{agent} has all of these hooks — click to take them away", { agent: a.name })
            : k ? t("{agent} has {n} of these hooks — click to give it the rest", { agent: a.name, n: k })
            : t("Give {agent} all of these hooks", { agent: a.name }))
          : servers
          ? (k === m ? t("{agent} has all of these servers — click to take them away", { agent: a.name })
            : k ? t("{agent} has {n} of these servers — click to give it the rest", { agent: a.name, n: k })
            : t("Give {agent} all of these servers", { agent: a.name }))
          : (k === m ? t("{agent} has all of them — click to take them away", { agent: a.name })
            : k ? t("{agent} has {n} of them — click to give it the rest", { agent: a.name, n: k })
            : t("Give {agent} all of them", { agent: a.name }))
            + (m < n ? "\n" + t("It reads {n} of them from ~/.agents/skills itself: a click here leaves those as they are", { n: n - m }) : "");
        if (m < n) c.classList.add("partly");
      }
      const every = box.querySelector(".lib-ag.all");
      if (every) every.title = every.classList.contains("on")
        ? (servers ? t("Every agent has all of these servers — click to take them from every one") : hooks ? t("Every agent has all of these hooks — click to take them from every one") : t("Every agent has all of them — click to take them from every one"))
        : servers ? t("Give all of these servers to every agent") : hooks ? t("Give all of these hooks to every agent") : t("Give all of them to every agent");
    }
  }

  // ---------- some skills, picked, on or off at once ----------

  // Select puts a box on each skill's row, and on each heading for the
  // skills under it, and a bar under the list turns the ones picked on or
  // off for an agent at once (#791, mintonight: 能不能支持多选来开启或关闭):
  // its chips work as a group's do. Done takes the boxes away.
  // The servers' page has the same (#1027, emo172), one box on each row.
  function pickButton(kind) {
    const b = button(picking ? t("Done") : t("Select"), "action lib-updall lib-select", () => {
      picking = picking ? "" : kind;
      picked.clear();
      pickErrs.clear();
      pickAnchor = null;
      render();
    });
    b.dataset.alt = picking ? t("Select") : t("Done"); // as wide as the other, see library.css
    const skills = kind === "skills", hooks = kind === "hooks", subs = kind === "subagents";
    b.title = picking ? (skills ? t("Stop picking skills") : hooks ? t("Stop picking hooks") : subs ? t("Stop picking subagents") : t("Stop picking servers"))
      : skills ? t("Pick some skills and turn them on or off together") : hooks ? t("Pick some hooks and turn them on or off together") : subs ? t("Pick some subagents and remove them together") : t("Pick some servers and turn them on or off together");
    // one Select at a time, the found skills' Select's other side: ending
    // it from here would take its bar away, scrolling the page
    if (pickFound && pickFound === kind && !picking) {
      b.disabled = true;
      b.title = skills ? t("Done picking the skills in your agents first") : hooks ? t("Done picking the hooks in your agents first") : t("Done picking the servers in your agents first");
    }
    return b;
  }

  // what's picked is a page's own: another page, or a list too short to
  // pick from, ends it, and a name no longer in the list isn't picked
  function pickingFor(kind, items) {
    if (picking && (picking !== kind || items.length < 2)) { picking = ""; picked.clear(); pickErrs.clear(); }
    if (pickFound && pickFound !== kind) endFoundPick();
    for (const n of picked) if (!items.some((x) => x.name === n)) picked.delete(n);
    for (const n of pickErrs.keys()) if (!items.some((x) => x.name === n)) pickErrs.delete(n);
  }

  // a row with a box, which its click ticks rather than opening it
  function pickRow(row, name) {
    const box = pickBox([name]);
    row.prepend(box);
    row.classList.toggle("picked", picked.has(name));
    row.onclick = (e) => box.onclick(e);
    row.onmousedown = noShiftSelect;
    row.title = t("Select {name}", { name });
    // one the bar's Remove couldn't take out says why, under its name, in
    // place of its line (a row's height is held, so it takes no more room)
    const why = pickErrs.get(name), sub = why && row.querySelector(":scope > .who > .sub");
    if (sub) {
      row.classList.add("lib-pickfailed");
      sub.className = "sub lib-pickerr";
      sub.textContent = sub.title = t("Not removed: {error}", { error: why });
    }
    return row;
  }

  // the skills the filter shows, in every group, folded or not
  function shownSkills() {
    const q = skillQuery.trim().toLowerCase();
    return skillGroups().flatMap((g) => skillHits(g, q));
  }

  // A box for some skills: ticked when they're all picked, half when some
  // are; a click picks them all, or none when they all were.
  // The found skills' boxes are the same, on their own set (set, sync).
  function pickBox(names, set = picked, sync = syncPicks) {
    const box = el("input", "lib-pickbox");
    box.type = "checkbox";
    box._names = names;
    box._set = set;
    paintPick(box);
    box.onclick = (e) => {
      e.stopPropagation();
      // one row's box: shift picks every row from the last one clicked
      // to this, as a list in Finder does
      const one = names.length === 1 ? names[0] : "";
      if (one && e.shiftKey && pickRange(set, one)) return void sync();
      const every = names.length && names.every((n) => set.has(n));
      for (const n of names) if (every) set.delete(n); else set.add(n);
      if (one) pickAnchor = { set, name: one };
      sync();
    };
    return box;
  }
  const pickAll = (skills) => pickBox(skills.map((s) => s.name));

  // the rows from the anchor to this one, as they are in sight now, all
  // picked; false with no anchor in this list, for a plain tick
  function pickRange(set, name) {
    if (pickAnchor?.set !== set || pickAnchor.name === name) return false;
    const order = set === picked && picking === "skills" ? skillOrder()
      : [...page.querySelectorAll(".lib-pickbox")].filter((b) => b._set === set && b._names.length === 1 && !b.closest(".lib-pickbar") && b.parentElement?.classList.contains("lib-row")).map((b) => b._names[0]);
    const a = order.indexOf(pickAnchor.name), b = order.indexOf(name);
    if (a < 0 || b < 0) return false;
    for (const n of order.slice(Math.min(a, b), Math.max(a, b) + 1)) set.add(n);
    pickAnchor = { set, name };
    return true;
  }
  // a shift-click picks; it doesn't select the rows' text
  const noShiftSelect = (e) => { if (e.shiftKey) e.preventDefault(); };

  // the library's skills in the order they are drawn, in the groups and
  // parts open now: the list draws only the rows in sight (windowed)
  function skillOrder() {
    const groups = skillGroups(), q = skillQuery.trim().toLowerCase(), narrow = skillNarrowed(q), single = groups.length === 1, out = [];
    for (const g of groups) {
      const hits = skillHits(g, q);
      if (!hits.length || (!single && groupFolded(g, narrow))) continue;
      for (const it of groupItems(g, hits, [], narrow, null)) if (it.key.startsWith("s\n")) out.push(it.key.slice(2));
    }
    return out;
  }

  // ⌘-click (Ctrl-click elsewhere) on a row starts its list's Select with
  // the row picked, as Finder's does: no Select to find first. Never for a
  // click on a row's own button or chip, nor a list too short to pick from
  function modPick(e, kind, name, found) {
    if (!(e.metaKey || e.ctrlKey) || e.shiftKey || e.altKey || e.target.closest?.("button, a, input, label, .lib-agents")) return false;
    e.preventDefault();
    if (found) {
      // one Select at a time: ending the library's would take its bar away
      // above this row, moving it from under the pointer
      if (picking === kind) {
        status(doneLibraryFirst(kind), "warn", 4000);
        return true;
      }
      endFoundPick();
      pickFound = kind;
      foundPicked.add(name);
      pickAnchor = { set: foundPicked, name };
    } else {
      if (pickFound === kind) endFoundPick();
      picking = kind;
      picked.clear();
      pickErrs.clear();
      picked.add(name);
      pickAnchor = { set: picked, name };
    }
    render();
    return true;
  }
  function paintPick(box) {
    const k = box._names.filter((n) => box._set.has(n)).length;
    box.checked = k > 0 && k === box._names.length;
    box.indeterminate = k > 0 && k < box._names.length;
    const row = box.parentElement;
    if (row?.classList.contains("lib-skill") || row?.classList.contains("lib-server") || row?.classList.contains("lib-hook") || row?.classList.contains("lib-subagent") || row?.classList.contains("lib-found") || row?.classList.contains("lib-foundserver")) row.classList.toggle("picked", box.checked);
  }
  // every box drawn, and the bar, as the picks are now
  function syncPicks() {
    if (!picked.size) naming = false;
    for (const b of page.querySelectorAll(".lib-pickbox")) paintPick(b);
    const bar = page.querySelector(".lib-pickbar:not(.lib-foundbar)");
    if (bar) bar.replaceWith(pickBar(picking === "servers" ? mcpAgents() : picking === "hooks" ? hookAgents() : picking === "subagents" ? subagentAgents() : skillAgents()));
  }

  // the servers' bar is the same, with no filter or groups (#1027)
  function pickBar(all) {
    const bar = el("div", "row lib-row lib-pickbar");
    const servers = picking === "servers", hooks = picking === "hooks", subs = picking === "subagents";
    const own = servers ? lib.servers : hooks ? lib.hooks || [] : subs ? lib.subagents || [] : lib.skills;
    const shown = servers || hooks || subs ? own : shownSkills(), q = !servers && !hooks && !subs && (skillQuery.trim() || skillAgent || skillRoute || bundleOnly.skills);
    const every = el("label", "lib-pickall");
    every.append(pickAll(shown), el("span", "", q ? t("All {n} that match", { n: shown.length }) : t("All {n}", { n: shown.length })));
    every.onclick = (e) => e.stopPropagation();
    const skills = own.filter((s) => picked.has(s.name));
    const n = skills.length;
    bar.append(every, el("span", "lib-pickn" + (n ? "" : " none"), n ? t("{n} selected", { n })
      : servers ? t("Pick servers to turn them on or off together") : hooks ? t("Pick hooks to turn them on or off together") : subs ? t("Pick subagents to remove them together") : t("Pick skills to turn them on or off together")), el("span", "grow"));
    if (n && naming) return nameBar(bar, skills);
    if (n) {
      // a subagent's agents are ticked on its own row: the bar only removes
      if (!subs) bar.append(groupChips(skills, all, null, picking || "skills"));
      // a group of the user's made of them, or the ones in one let go (#791)
      if (!servers && !hooks && !subs && sortOf("libSkills", SKILL_SORTS()) === "source") {
        const gb = button(t("Group…"), "lib-updall lib-pickgroup", () => { naming = true; syncPicks(); });
        gb.title = t("Put the skills picked in a group of your own");
        bar.append(gb);
        const own = (lib.skillGroups || []).filter((u) => u.skills.some((x) => picked.has(x)));
        if (own.length) {
          const ub = button(t("Ungroup"), "lib-updall lib-pickungroup", async () => {
            for (const u of own) await ungroup(u.name, u.skills.filter((x) => picked.has(x)));
          });
          ub.title = t("Take the skills picked out of their groups");
          bar.append(ub);
        }
      }
      if (servers && projectMCPAgents().length) bar.append(copyConfigButton(skills.map((x) => x.name)));
      // the ones picked out of the library (#1852): asked first, as Remove
      // all asks, and each taken out as its own row's Remove would. Its
      // label holds still as the count changes (the count is beside it, and
      // in the sheet), so a pick never rewraps the bar under the pointer
      const rm = button(t("Remove…"), "action danger lib-updall lib-pickrm", () => servers ? confirmRemoveEveryServer(skills) : hooks ? confirmRemoveEveryHook(skills) : subs ? confirmRemoveEverySubagent(skills) : confirmRemoveEverySkill(skills));
      rm.title = servers ? t("Take the servers picked out of the library") : hooks ? t("Take the hooks picked out of the library") : subs ? t("Take the subagents picked out of the library") : t("Take the skills picked out of the library");
      bar.append(rm);
      const c = button(t("Clear"), "lib-updall lib-pickclear", () => { picked.clear(); syncPicks(); });
      c.title = t("Unpick them all");
      bar.append(c);
    }
    bar.append(button(t("Done"), "action lib-updall lib-pickdone", () => { picking = ""; picked.clear(); pickErrs.clear(); render(); }));
    return bar;
  }

  // Copy config… (#1478, xiaozhu1337): the servers named as an agent's
  // project file has them — what magpie would write into a project it
  // keeps — on the clipboard, for a project the user adds them to by hand.
  // A server the agent can't take that way is left out, and said.
  function copyConfigButton(names) {
    const b = button(t("Copy config…"), "lib-updall lib-copyconfig", () => {
      const opts = projectMCPAgents().map((a) => ({ v: a.id, name: a.name, literalName: true, note: a.projectMCP }));
      openProtoMenu(b, opts, "", async (id) => {
        const a = projectMCPAgents().find((x) => x.id === id);
        if (!a) return;
        try {
          const c = await api("library/mcp/config", { agent: id, names });
          const out = (c.skipped || []).join(", ");
          if (!c.text) return status(t("{agent} can't take {names} from a project's file", { agent: a.name, names: out }), "err", 6000);
          await copy(c.text, "", b, out
            ? t("Copied for {agent}, to paste into {file} in your project. Left out, as {agent} can't take them there: {names}", { agent: a.name, file: c.file, names: out })
            : t("Copied for {agent}, to paste into {file} in your project", { agent: a.name, file: c.file }));
        } catch (e) {
          status(e.message, "err", 6000);
        }
      }, "Copy as an agent's project file", "", "right");
    });
    b.title = names.length === 1 ? t("Copy {name} as an agent's project file has it, to paste into a project yourself", { name: names[0] })
      : t("Copy these servers as an agent's project file has them, to paste into a project yourself");
    return b;
  }

  // The bar asking a group's name for the skills picked: a new group's, or
  // one there is, which they join. Enter makes it, Escape goes back.
  function nameBar(bar, skills) {
    bar.classList.add("naming");
    const f = el("input", "lib-filter lib-groupname");
    f.placeholder = t("Group name");
    f.spellcheck = false;
    f.autocomplete = "off";
    const have = (lib.skillGroups || []).map((u) => u.name);
    const go = button(t("Group"), "action lib-updall lib-groupgo", () => makeGroup(f.value, skills));
    const sync = () => {
      const v = f.value.trim();
      go.disabled = !v;
      go.textContent = have.includes(v) ? t("Add to {name}", { name: v }) : t("Group");
    };
    f.oninput = sync;
    f.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter" && f.value.trim()) { e.preventDefault(); makeGroup(f.value, skills); }
      if (e.key === "Escape") { e.preventDefault(); naming = false; syncPicks(); }
    };
    sync();
    const back = button(t("Cancel"), "lib-updall lib-groupcancel", () => { naming = false; syncPicks(); });
    bar.append(el("span", "lib-pickn", skills.length === 1 ? t("Group 1 skill as") : t("Group {n} skills as", { n: skills.length })), f);
    // a group there is, to put them in with a click
    for (const h of have.slice(0, 4)) {
      const b = button(h, "lib-updall lib-groupto", () => makeGroup(h, skills));
      b.title = t("Add them to {name}", { name: h });
      bar.append(b);
    }
    bar.append(el("span", "grow"), back, go);
    requestAnimationFrame(() => f.focus({ preventScroll: true }));
    return bar;
  }

  async function makeGroup(name, skills) {
    name = name.trim();
    if (!name) return;
    try {
      const v = await api("library/skills/group", { name, names: skills.map((s) => s.name) });
      take(v);
      folds["my:" + name] = false; // a group just made is shown open
      saveFolds();
      picking = "";
      naming = false;
      picked.clear();
      report(v.result, skills.length === 1 ? t("{skill} is in {name}", { skill: skills[0].name, name }) : t("{n} skills are in {name}", { n: skills.length, name }));
    } catch (e) {
      status(e.message, "err", 6000);
    }
    render();
  }

  // a group of the user's let go, or only the skills named out of it
  async function ungroup(name, names) {
    try {
      const v = await api("library/skills/ungroup", { name, names: names || [] });
      take(v);
      if (names) for (const n of names) picked.delete(n);
      report(v.result, names ? t("{n} skills are out of {name}", { n: names.length, name }) : t("{name} is no longer a group", { name }));
    } catch (e) {
      status(e.message, "err", 6000);
    }
    render();
  }

  // a group's name, made a box to type its new one in
  function renameGroup(g, name) {
    const f = el("input", "lib-filter lib-grouprename-in");
    f.value = g.mine;
    f.spellcheck = false;
    f.autocomplete = "off";
    let done = false;
    const save = async () => {
      if (done) return;
      done = true;
      const to = f.value.trim();
      if (!to || to === g.mine) { render(); return; }
      try {
        const v = await api("library/skills/group", { old: g.mine, name: to, names: [] });
        take(v);
        if (g.key in folds) { folds["my:" + to] = folds[g.key]; delete folds[g.key]; saveFolds(); }
        report(v.result, t("{old} is now {name}", { old: g.mine, name: to }));
      } catch (e) {
        status(e.message, "err", 6000);
      }
      render();
    };
    f.onclick = (e) => e.stopPropagation();
    f.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Enter") { e.preventDefault(); save(); }
      if (e.key === "Escape") { e.preventDefault(); done = true; render(); }
    };
    f.onblur = save;
    name.replaceWith(f);
    f.focus({ preventScroll: true });
    f.select();
  }

  // ---------- a long list, drawn near the view first ----------

  // A list of items of known heights ({ key, h, make }) drawn in two goes:
  // the rows near the page's view at once, with room kept above and below
  // for the rest, and then the rest while the page is idle, a few rows at
  // a time, each kept once drawn. A scroll builds nothing and takes nothing
  // away, so it only paints what's there — unless it outruns the filling,
  // when what's left is drawn at once rather than a view a frame. A row
  // still wanted after a change (a filter, a fold) is kept as it is.
  const lists = new Set();
  // A skill with three lines of tags or more is taller than its list
  // counted on: the list counts again (fit), and the next one drawn starts
  // from what each row came to, by its key.
  const tall = new Map();
  const rowSizes = new ResizeObserver((entries) => { for (const e of entries) e.target._fit(e.contentRect.height); });
  ctx.onDispose(() => rowSizes.disconnect());
  let listFrame = 0;
  function syncLists() {
    cancelAnimationFrame(listFrame);
    listFrame = 0;
    if (page.hidden) return;
    let vp = null;
    for (const w of lists) {
      if (!w.el.isConnected) { if (w.shown) { lists.delete(w); rowSizes.unobserve(w.el); } continue; } // its page is gone; one drawn again comes back
      if (!w.full()) w.sync(vp ||= page.getBoundingClientRect());
    }
  }
  const queueLists = () => { if (!listFrame) listFrame = requestAnimationFrame(syncLists); };
  // and while the page scrolls, its lists say so (library.css, .scrolling)
  let still = 0;
  const settled = () => { still = 0; for (const w of lists) w.el.classList.remove("scrolling"); };
  function wireLists() {
    page.addEventListener("scroll", () => {
      queueLists();
      if (!still) for (const w of lists) w.el.classList.add("scrolling");
      clearTimeout(still);
      still = setTimeout(settled, 150);
    }, { passive: true });
    // and while the window is resized, the page says so (.lib-resizing): a
    // chip's slide is not run as the hand closes up, which in WebKit was
    // most of each step's time with thousands of chips (lexrus on X)
    let sizing = 0;
    window.addEventListener("resize", () => {
      queueLists();
      if (!sizing) page.classList.add("lib-resizing");
      clearTimeout(sizing);
      sizing = setTimeout(() => { sizing = 0; page.classList.remove("lib-resizing"); }, 600);
    });
  }

  // The filling: one list's next few rows per idle moment, the lists in turn.
  const FILL = 20;
  const filling = new Set();
  let fillTask = 0;
  const idle = window.requestIdleCallback
    ? (f) => requestIdleCallback(f, { timeout: 200 })
    : (f) => setTimeout(f, 24);
  function queueFill(w) {
    filling.add(w);
    if (!fillTask) fillTask = idle(fillSome);
  }
  function fillSome() {
    fillTask = 0;
    for (const w of filling) {
      if (!w.el.isConnected || w.full()) { filling.delete(w); continue; }
      w.grow(FILL);
      if (w.full()) filling.delete(w);
      break;
    }
    if (filling.size) fillTask = idle(fillSome);
  }

  function windowed() {
    const box = el("div", "lib-vl");
    const above = el("div", "lib-vpad"), below = el("div", "lib-vpad");
    box.append(above, below);
    let items = [], tops = [0], from = 0, to = 0;
    let live = new Map(); // key → its row, for the items from…to
    // placed: drawn where the view is since the items were set. A list set
    // before its page was in the window (render) has only its first rows,
    // and its first look at the view is a placing, not a scroll that
    // outran the filling: taken for one, it drew every row at once, all
    // 150 skills before the tab's first frame (gandli on X)
    let placed = false;
    const w = { el: box, shown: false };
    // the first item whose bottom is below y
    const at = (y) => {
      let lo = 0, hi = items.length;
      while (lo < hi) { const mid = (lo + hi) >> 1; if (tops[mid + 1] > y) hi = mid; else lo = mid + 1; }
      return lo;
    };
    const node = (i) => {
      const it = items[i];
      let n = live.get(it.key);
      if (!n) n = it.make();
      n.classList.toggle("first", i === 0);
      return n;
    };
    const pads = () => {
      above.style.height = tops[from] + "px";
      below.style.height = tops[items.length] - tops[to] + "px";
    };
    // draw items a…b around those drawn (a ≤ from, b ≥ to), or afresh,
    // keeping the rows of those already drawn
    function show(a, b, fresh) {
      if (!fresh && a === from && b === to) return;
      if (!fresh && a <= from && b >= to && from < to) {
        if (a < from) {
          const f = document.createDocumentFragment();
          const made = [];
          for (let i = a; i < from; i++) { const n = node(i); made.push([items[i].key, n]); f.append(n); }
          above.after(f);
          for (const [k, n] of made) live.set(k, n);
        }
        if (b > to) {
          const f = document.createDocumentFragment();
          for (let i = to; i < b; i++) { const n = node(i); live.set(items[i].key, n); f.append(n); }
          below.before(f);
        }
      } else {
        const next = new Map(), rows = [];
        for (let i = a; i < b; i++) { const n = node(i); next.set(items[i].key, n); rows.push(n); }
        for (const [k, n] of live) if (next.get(k) !== n) n.remove();
        live = next;
        // rows kept stay where they are; the others go in between them
        let prev = above;
        for (const n of rows) {
          if (prev.nextSibling !== n) prev.after(n);
          prev = n;
        }
      }
      from = a; to = b;
      pads();
    }
    w.full = () => from === 0 && to === items.length;
    // n more rows, below what's drawn first, then above it
    w.grow = (n) => {
      const b = Math.min(items.length, to + n);
      show(Math.max(0, from - (n - (b - to))), b);
    };
    const count = () => {
      tops = [0];
      for (const it of items) tops.push(tops[tops.length - 1] + it.h);
    };
    // the box came to h, not what was counted: each row drawn is counted
    // as it is, and what those above the first one wholly in view grew by
    // is scrolled past, so what is being read stays where it is
    box._fit = (h) => {
      if (!h || Math.abs(h - tops[items.length]) < .5) return;
      const k = box.getBoundingClientRect().height / h, edge = page.getBoundingClientRect().top - 1;
      let grown = 0, past = 0;
      for (let i = from; i < to; i++) {
        const it = items[i], n = live.get(it.key), was = it.h;
        it.h = parseFloat(getComputedStyle(n).height) || was;
        if (it.h === was) continue;
        tall.set(it.key, it.h);
        const top = n.getBoundingClientRect().top - grown * k;
        grown += it.h - was;
        if (top < edge) past = grown;
      }
      count();
      if (past) { page.scrollTop += past; readerLeaves(page); }
    };
    w.set = (next) => {
      items = next;
      for (const it of items) it.h = tall.get(it.key) ?? it.h;
      count();
      // placed, what's near the view; until then the first rows, enough for one
      placed = false;
      if (box.isConnected && !page.hidden) w.sync(page.getBoundingClientRect(), true);
      else show(0, Math.min(items.length, 12), true);
      if (!w.full()) queueFill(w);
    };
    w.sync = (vp, fresh) => {
      w.shown = true;
      enlist();
      const r = box.getBoundingClientRect();
      const total = tops[items.length];
      if (!total) { show(0, 0, fresh); return; }
      const k = r.height ? r.height / total : 1; // the page may be zoomed
      const view = vp.height / k;
      const top = (vp.top - r.top) / k, bottom = (vp.bottom - r.top) / k;
      // the rows in view and half a view about it
      const a = top - view / 2 > total ? items.length : at(Math.max(0, top - view / 2));
      const b = bottom + view / 2 < 0 ? 0 : Math.min(items.length, at(bottom + view / 2) + 1);
      if (fresh || !placed) { placed = true; show(a, Math.max(a, b), true); return; }
      // a scroll past what's filled in: the rest, now
      if (from === to || (a < b && (a < from || b > to))) show(0, items.length, from === to);
    };
    const enlist = () => { if (!lists.has(w)) { lists.add(w); rowSizes.observe(box); } };
    enlist();
    return w;
  }

  // ---------- projects ----------

  // A project is a folder of the user's whose agents get some of the
  // library's skills there, as the project's own: linked (or copied) into
  // the folder each agent reads a project's skills from, and kept out of
  // git in the project's .gitignore. Only what magpie placed is taken away.
  // Its MCP servers are written into the file each agent reads a project's
  // servers from (.mcp.json, .codex/config.toml…), beside what's there; the
  // MCP tab lists the same projects with the servers.
  let addingProject = null;       // the folder being added: { dir, error, busy }
  const openProjects = new Set(); // projects whose skills (or servers) are shown
  // An open project's card lists the skills it has, not every library
  // skill as though each were in it (POM_JUMPING on X): its menu picks
  // which go in. A row whose chips are switched off stays till the card is
  // closed, so it doesn't vanish under the pointer.
  const projectShown = new Map(); // project dir → the skills its open card lists
  const projectAgents = () => projectTwinned(shownAgents().filter((a) => a.projectSkills), "sameSkills", "projectSkills");
  const projectSkillBlocked = (p, a) => p.dshRoot && a.id.split("@")[0] === "dsh"
    ? t("DeepSeek Harness reads project skills at {root}, not in this subfolder", { root: p.dshRoot }) : "";
  // An old local choice can still be removed, but never added back while
  // dsh reads from an ancestor. Other chips leave that choice as it was
  function projectSkillRemoval(p, on, chips) {
    for (const c of chips.children) {
      const id = c.dataset.agent;
      const why = id && projectSkillBlocked(p, { id });
      if (!why || !on.includes(id) || !c.classList.contains("blocked") || c.classList.contains("always")) continue;
      c.removeAttribute("aria-disabled");
      c.title = why + "\n" + t("{agent} has it — click to take it away", { agent: nameOf(id) });
      const remove = c.onclick;
      c.onclick = (e) => {
        remove(e);
        const me = e.currentTarget;
        if (me.getAttribute("aria-pressed") === "false") {
          me.setAttribute("aria-disabled", "true");
          me.title = why;
        }
      };
    }
    return chips;
  }
  // a project's file may take less than the agent's own: Pi's .pi/mcp.json
  // no SSE, whatever extension its user-wide file is for
  const projectMCPAgents = () => projectTwinned(shownAgents().filter((a) => a.projectMCP), "sameMCP", "projectMCP").map((a) => (a.projectNoSSE ? { ...a, noSSE: true } : a));
  // twins in a project too when they read one folder or file there
  function projectTwinned(list, key, where) {
    return twinned(list, key).map((a) => {
      if (!a.twins) return a;
      const twins = a.twins.filter((id) => list.find((x) => x.id === id)?.[where] === a[where]);
      return twins.length ? { ...a, twins } : { ...a, twins: undefined };
    });
  }
  const projectFiles = () => [...new Set(projectMCPAgents().map((a) => a.projectMCP))].join(", ");

  function renderProjects(body, kind) {
    const rh = el("div", "row-head");
    rh.append(el("span", "label", kind === "skills" ? t("Project skills") : kind === "subagents" ? t("Project subagents") : kind === "plugins" ? t("Project plugins") : kind === "hooks" ? t("Project hooks") : kind === "instructions" ? t("Project instructions") : t("Project servers")), el("span", "grow"));
    if (!addingProject) rh.append(button(t("Add a project"), "action lib-updall", () => { addingProject = { dir: "" }; render(); }));
    body.append(rh);
    if (addingProject) body.append(addProjectCard(kind));
    if (!lib.projects.length && !addingProject) {
      body.append(el("p", "lib-aside", kind === "instructions"
        ? t("Give a project instructions of its own: magpie writes them into the AGENTS.md, CLAUDE.md or the like each agent reads there, leaving the rest of each file as it is.")
        : kind === "subagents"
        ? t("Give a project's agents some of these subagents as the project's own: magpie writes them into its .claude/agents and the like, and keeps them out of git.")
        : kind === "hooks"
        ? t("Give a project's agents some of these hooks as the project's own: magpie writes each into the project's .claude/settings.local.json or .codex/hooks.json, beside what's already there.")
        : kind === "plugins"
        ? t("Give a project a whole plugin: magpie writes each part where its agents read the project's own, and taking the plugin out takes out only what it wrote.")
        : kind === "mcp"
        ? t("Give a project's agents some of these servers as the project's own: magpie writes them into its {files}, leaving the rest of each file as it is.", { files: projectFiles() })
        : t("Give a project's agents some of these skills as the project's own: magpie links them into its .claude/skills and .agents/skills and keeps them out of git.")));
      return;
    }
    if (kind === "skills") askAbouts(lib.skills);
    for (const p of lib.projects) body.append(projectCard(p, kind));
  }

  function addProjectCard(kind) {
    const a = addingProject;
    const card = el("div", "list lib-card lib-install");
    const line = el("div", "lib-find");
    const inp = el("input");
    inp.type = "text";
    inp.dataset.lib = "project";
    inp.placeholder = t("The project's folder, like ~/code/app");
    inp.spellcheck = false;
    inp.autocomplete = "off";
    inp.value = a.dir;
    inp.oninput = () => { a.dir = inp.value; };
    inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") add(); else if (e.key === "Escape") { addingProject = null; render(); } };
    line.append(glyph(GLYPH.folder, "lib-mini"), inp);
    // the app has the system's folder picker; a browser tab only the path
    if (!web) {
      line.append(button(t("Choose…"), "", async () => {
        try {
          const r = await api("library/projects/choose", {});
          if (r.dir) { a.dir = r.dir; a.error = ""; render(); }
        } catch (e) { status(e.message, "err", 6000); }
      }));
    }
    const go = button(a.busy ? t("Adding…") : t("Add"), "action", () => add());
    go.disabled = !!a.busy;
    line.append(go, button(t("Cancel"), "", () => { addingProject = null; render(); }));
    card.append(line);
    if (a.error) card.append(el("div", "lib-err", a.error));
    async function add() {
      const dir = a.dir.trim();
      if (!dir || a.busy) return;
      a.busy = true;
      render();
      const was = new Set(lib.projects.map((x) => x.dir));
      try {
        take(await api("library/projects/add", { dir }));
        addingProject = null;
        const p = lib.projects.find((x) => !was.has(x.dir));
        if (p) openProjects.add(p.dir);
        status(kind === "instructions" ? t("{name} added — write its instructions", { name: p?.name || dir }) : kind === "plugins" ? t("{name} added — pick the plugins it gets", { name: p?.name || dir }) : kind === "subagents" ? t("{name} added — pick the subagents it gets", { name: p?.name || dir }) : kind === "mcp" ? t("{name} added — pick the servers it gets", { name: p?.name || dir }) : t("{name} added — pick the skills it gets", { name: p?.name || dir }), "ok");
      } catch (e) {
        a.busy = false;
        a.error = e.message;
      }
      render();
    }
    return card;
  }

  function projectCard(p, kind) {
    const mcp = kind === "mcp", sub = kind === "subagents", ins = kind === "instructions", plg = kind === "plugins", hk = kind === "hooks";
    const card = el("div", "list lib-card lib-project" + (p.missing ? " missing" : ""));
    const isOpen = openProjects.has(p.dir);
    const head = el("div", "row lib-row click lib-projhead" + (isOpen ? " open" : ""));
    const who = el("div", "who");
    const nm = el("div", "name", p.name);
    if (p.missing) nm.append(tag(t("Folder is gone"), "warn"));
    else if (p.copy && !mcp && !sub && !ins && !plg && !hk) nm.append(tag(t("Copies"), ""));
    // closed, the card carries the tag of its own skill that warns
    const own = !isOpen && kind === "skills" ? p.own?.skills || [] : [];
    if (own.length) withCheck((c) => c.found.anyTag(own.map((r) => ownCheckKey(p, r)), lib, nm, (hit) => {
      const rs = own.filter((r) => hit.includes(ownCheckKey(p, r)));
      openFoundCheck(rs.length === 1 ? rs[0].name : p.name, rs.map((r) => ownCheck(p, r)));
    }));
    who.append(nm);
    const src = el("div", "lib-src");
    src.append(pathLink(p.dir));
    who.append(src);
    const names = Object.keys((hk ? p.hooks : plg ? p.plugins : sub ? p.subagents : mcp ? p.servers : p.skills) || {}).sort();
    const pills = el("div", "lib-tags");
    if (!isOpen && ins) {
      const first = (projTexts[p.dir] ?? p.instr ?? "").split("\n").find((l) => l.trim())?.replace(/^#+\s*/, "") || "";
      if (!first) pills.append(tag(t("No instructions yet"), "lib-unchecked"));
      else {
        pills.append(tag(first.length > 40 ? first.slice(0, 39) + "…" : first, "lib-dot"));
        if (!(p.instrAgents || []).length) pills.append(tag(t("For no agent"), "lib-unchecked"));
        if (projTexts[p.dir] !== undefined && projTexts[p.dir] !== (p.instr || "")) pills.append(tag(t("Not saved yet"), "warn"));
      }
    } else if (!isOpen) {
      for (const n of names.slice(0, 4)) pills.append(tag(n, "lib-dot"));
      if (names.length > 4) pills.append(tag("+" + (names.length - 4), ""));
      if (!names.length) pills.append(tag(hk ? t("No hooks yet") : plg ? t("No Claude plugins yet") : sub ? t("No subagents yet") : mcp ? t("No servers yet") : t("No skills yet"), "lib-unchecked"));
    }
    const acts = el("div", "lib-rowacts");
    const rm = button("", "lib-icon danger", () => confirmRemoveProject(p));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove the project");
    acts.append(rm);
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    head.append(glyph(GLYPH.folder), who, pills, acts, chev);
    head.onclick = () => { isOpen ? openProjects.delete(p.dir) : openProjects.add(p.dir); projectShown.delete(p.dir); render(); };
    head.title = hk ? (isOpen ? t("Hide its hooks") : t("Pick the hooks it gets")) : ins ? (isOpen ? t("Hide its instructions") : t("Write its instructions")) : plg ? (isOpen ? t("Hide its plugins") : t("Pick the plugins it gets")) : sub ? (isOpen ? t("Hide its subagents") : t("Pick the subagents it gets")) : mcp ? (isOpen ? t("Hide its servers") : t("Pick the servers it gets")) : isOpen ? t("Hide its skills") : t("Pick the skills it gets");
    card.append(head);
    if (p.problems?.[""]) card.append(el("div", "lib-err", problemSaid(p.problems[""])));
    if (!isOpen) return card;
    card.dataset.dir = p.dir;
    projectMainOnly(p, card);
    if (mcp) return projectOwn(p, "servers", projectServers(p, card));
    if (sub) return projectOwn(p, "subagents", projectSubagents(p, card));
    if (plg) return projectPlugins(p, card);
    if (hk) return projectOwn(p, "hooks", projectHooks(p, card));
    if (ins) return projectInstructions(p, card);

    const opts = el("div", "lib-projopts");
    const copy = toggle(p.copy, t("Copy files instead of linking"), (on) =>
      change("projects/copy", { dir: p.dir, copy: on }, on ? t("{name} gets copies now", { name: p.name }) : t("{name} gets links now", { name: p.name })));
    const lab = el("label", "lib-projcopy");
    const words = el("span", "", t("Copy files instead of linking"));
    words.onclick = (e) => { e.preventDefault(); copy.click(); };
    lab.append(copy, words);
    opts.append(lab, el("span", "note", p.copy
      ? t("Copies are made again whenever the library's skill changes; edits made to them are replaced.")
      : t("Links follow the library's skill: an update reaches the project at once.")));
    const all = projectAgents();
    opts.append(projectSkillsPick(p, all));
    card.append(opts);

    const listed = projectListed(p);
    if (listed.length >= 2 && all.length) card.append(projectGroupRow(p, listed, all));
    const listBox = el("div", "lib-projlist");
    drawProjectSkillList(listBox, p, listed, all);
    card.append(listBox);
    const dirs = [...new Set(all.map((a) => a.projectSkills))];
    const dsh = all.find((a) => projectSkillBlocked(p, a));
    if (dsh) card.append(el("p", "lib-aside lib-projfoot lib-projdsh", projectSkillBlocked(p, dsh)));
    card.append(el("p", "lib-aside lib-projfoot", t("Placed in {dirs} of the project and kept out of git, its .gitignore untouched. A folder there that isn't magpie's is left as it is.", { dirs: dirs.join(", ") })));
    const skip = shownAgents().filter((a) => a.skills && !a.projectSkills);
    if (skip.length) card.append(el("p", "lib-aside lib-projfoot", t("{agents} reads no project skills folder magpie knows of.", { agents: skip.map((a) => a.name).join(", ") })));
    return projectOwn(p, "skills", card);
  }

  // A project's own skill in the skill check: `npx skills add` without -g
  // puts one here (Hexguu on X)
  const ownCheckKey = (p, r) => p.dir + "/" + r.path;
  const ownCheck = (p, r) => ({ key: ownCheckKey(p, r), name: r.name, path: p.dir, rel: r.path });

  // What the project's own files already give agents, apart from what magpie
  // placed (#7245): read-only rows under a heading, no chips, nothing here
  // changes or takes them away. A skill there stays the project's: magpie
  // never raises one to every project by itself, also when several projects
  // have it, and Use everywhere is the user's own, on that one skill
  // (jasonidae on X), linking the project's folder into the library for the
  // agents that read it. One the library has by that name has none.
  // Take over makes it the library's for this project alone: its folder
  // moves into the library and magpie places it back, for the agents here
  // that read that folder in a project (projects/skill-adopt). Offered also
  // where the library has the very same files by its name (r.library
  // "same"), whose own then takes its place; never on another's.
  function projectOwn(p, key, card) {
    const rows = p.own?.[key] || [];
    if (!rows.length) return card;
    const box = el("div", "lib-projown");
    box.append(el("div", "lib-projownhead", t("Project's own")));
    for (const r of rows) {
      const row = el("div", "row lib-row lib-projskill lib-projownrow");
      const w = el("div", "who");
      const nm = el("div", "name mono", r.name);
      if (key === "skills") withCheck((c) => c.found.rowTag(ownCheckKey(p, r), lib, nm, () => openFoundCheck(r.name, [ownCheck(p, r)])));
      w.append(nm);
      const line = [r.event, r.transport, r.path].filter(Boolean).join(" · ");
      const sub = el("div", "sub mono", line);
      sub.title = r.description || line;
      w.append(sub);
      row.append(glyph(GLYPH.folder), w);
      const folder = key === "skills" ? r.path.slice(0, r.path.lastIndexOf("/")) : "";
      const readers = folder ? projectAgents().filter((a) => a.projectSkills === folder && !a.gone) : [];
      if (readers.length) row.dataset.path = r.path;
      if (r.library !== "other" && readers.some((a) => !projectSkillBlocked(p, a))) row.append(button(t("Take over"), "lib-btn", () => change("projects/skill-adopt", { dir: p.dir, path: r.path }, t("{name} is magpie's now, used in this project only", { name: r.name }))));
      if (readers.length && !(lib.skills || []).some((s) => s.name === r.name)) row.append(button(t("Use everywhere"), "lib-btn", () => change("projects/skill-everywhere", { dir: p.dir, path: r.path }, t("{name} is in the library now", { name: r.name }))));
      box.append(row);
    }
    card.append(box);
    return card;
  }

  // The library's skills an open project's card lists: the ones it placed
  // there, ones with a problem, and ones turned off there while the card
  // is open. A change in the Library ends a temporary row along with its
  // old exclusion.
  function projectListed(p) {
    const shown = projectShown.get(p.dir) || new Map();
    projectShown.set(p.dir, shown);
    return lib.skills.filter((s) => {
      const agents = (s.agents || []).join("\n");
      if (shown.get(s.name) !== agents) shown.delete(s.name);
      if (p.skills[s.name]?.length || p.problems?.[s.name] || projectSkillExcluded(p, s)) shown.set(s.name, agents);
      return shown.has(s.name);
    });
  }

  // The open card's menu of the library's skills, those in the project
  // ticked. One ticked goes to the agents the project's skills are for
  // already, or, in a project with none yet, to every agent here that
  // reads a project's skills; its chips change that after. One unticked is
  // taken out of the project. The rest keep their agents.
  function projectSkillExcluded(p, s) {
    return p.skillsOff?.[s.name]?.some((id) => s.agents?.includes(id));
  }

  // the agents a skill put in a project goes to: those its skills are for
  // already, or, in a project with none yet, every agent here that reads a
  // project's skills (dsh's left out where it reads them further up)
  function projectSkillAgents(p, all = projectAgents()) {
    const available = all.filter((a) => !projectSkillBlocked(p, a));
    const ids = new Set(available.map((a) => a.id));
    const used = [...new Set(Object.values(p.skills || {}).flat())].filter((id) => ids.has(id));
    return used.length ? used : chosenOf(available.filter((a) => !a.gone && !a.unseen && !a.asleep)).map((a) => a.id);
  }

  // Where an install puts its skills (Kxsg79bEYFP4 on X): the agents
  // themselves, or one project, as its card's Skills menu would, the chips
  // then the agents that read a project's skills. Only there with a
  // project to pick. s is the sheet's { dir, agents }; redraw draws it
  // again once the place changed.
  const installProject = (s) => (s.dir && (lib.projects || []).find((p) => p.dir === s.dir && !p.missing)) || null;
  const installAgents = (s) => { const p = installProject(s); return p ? projectAgents().filter((a) => !projectSkillBlocked(p, a)) : skillAgents(); };
  const installBody = (s, body) => (installProject(s) ? { ...body, dir: s.dir } : body);
  const installedSay = (s, n) => {
    const p = installProject(s);
    if (!p) return n === 1 ? t("1 skill installed") : t("{n} skills installed", { n });
    return n === 1 ? t("1 skill installed in {name}", { name: p.name }) : t("{n} skills installed in {name}", { n, name: p.name });
  };
  function installWhere(s, redraw) {
    const shown = (lib.projects || []).filter((p) => !p.missing);
    if (!shown.length) return null;
    const p = installProject(s);
    const b = menuButton(p ? p.name : t("Agents"), "lib-installwhere", () => {
      const opts = [{ v: "", name: t("Agents"), literalName: true, note: "" },
        ...shown.map((x) => ({ v: x.dir, name: x.name, literalName: true, note: tilde(x.dir) }))];
      openProtoMenu(b, opts, installProject(s)?.dir || "", (v) => {
        const to = v ? shown.find((x) => x.dir === v) : null;
        if ((to?.dir || "") === (installProject(s)?.dir || "")) return;
        s.dir = to?.dir || "";
        s.agents = to ? projectSkillAgents(to) : chosenOf(skillAgents()).map((a) => a.id);
        redraw();
      }, "Install to");
    });
    b.setAttribute("aria-expanded", "false");
    b.title = t("Install for the agents themselves, or into one project");
    return b;
  }

  function projectSkillsPick(p, all, after) {
    const b = menuButton(t("Skills"), "lib-projpick", () => {
      p = lib.projects.find((x) => x.dir === p.dir) || p;
      // a skill from the Library is ticked while on in the project for
      // an agent that can have it turned off here; unticking turns it off
      const offIds = all.filter((a) => a.projectSkillOff).map((a) => a.id);
      const global = (s) => (s.agents || []).filter((id) => offIds.includes(id) && !routedOff(agentOf(id) || { name: id }, s));
      const inherited = (s) => !p.skills[s.name]?.length && global(s).some((id) => !(p.skillsOff?.[s.name] || []).includes(id));
      const now = lib.skills.filter((s) => p.skills[s.name]?.length || p.problems?.[s.name] || inherited(s)).map((s) => s.name);
      // by source, as the Library lists them, a heading ticking its group
      const gs = skillGroups(true);
      const opts = gs.length < 2 ? lib.skills.map((s) => ({ v: s.name, name: s.name, literalName: true, note: "" }))
        : gs.flatMap((g) => {
          const title = g.mine || repoLabel(g.repo) || t("On this computer");
          return [{ v: "\x00" + g.key, group: g.skills.map((s) => s.name), name: title, literalName: true, note: "", find: g.repo },
            ...g.skills.map((s) => ({ v: s.name, name: s.name, literalName: true, note: "", find: g.repo || title }))];
        });
      openProtoMenu(b, opts, now, async (next) => {
        const byName = (n) => lib.skills.find((s) => s.name === n);
        let adds = next.filter((n) => !now.includes(n)), outs = now.filter((n) => !next.includes(n));
        // from the Library: on and off in the project, not the project's own
        const back = adds.filter((n) => projectSkillExcluded(p, byName(n)));
        const offs = outs.filter((n) => inherited(byName(n)));
        adds = adds.filter((n) => !back.includes(n));
        outs = outs.filter((n) => !offs.includes(n));
        if (back.length) {
          for (const n of back) projectShown.get(p.dir)?.delete(n);
          await change("projects/skill-off", { dir: p.dir, names: back, agents: [] }, t("{item} is back on in {name}", { item: back.join(", "), name: p.name }));
        }
        if (offs.length) {
          const ids = [...new Set(offs.flatMap((n) => global(byName(n))))];
          await change("projects/skill-off", { dir: p.dir, names: offs, agents: ids }, t("{item} is off in {name} for {agents}", { item: offs.join(", "), name: p.name, agents: ids.map(nameOf).join(", ") }));
        }
        const agents = projectSkillAgents(p, all);
        const names = (xs) => xs.join(", ");
        if (adds.length && agents.length) {
          await change("projects/skills", { dir: p.dir, names: adds, agents }, adds.length === 1
            ? t("{skill} is in {name} for {agents}", { skill: adds[0], name: p.name, agents: agents.map(nameOf).join(", ") })
            : t("{skills} are in {name} for {agents}", { skills: names(adds), name: p.name, agents: agents.map(nameOf).join(", ") }));
        }
        if (outs.length) {
          const shown = projectShown.get(p.dir);
          for (const n of outs) shown?.delete(n);
          await change("projects/skills", { dir: p.dir, names: outs, agents: [] }, outs.length === 1
            ? t("{skill} is out of {name}", { skill: outs[0], name: p.name })
            : t("{skills} are out of {name}", { skills: names(outs), name: p.name }));
        }
        after?.();
      }, "Pick the skills it gets", "", "right", false, lib.skills.length > 8 ? "Find a skill" : "");
    });
    b.setAttribute("aria-expanded", "false");
    if (!lib.skills.length || !all.length) b.disabled = true;
    return b;
  }

  // An open project's skills, grouped by source as the Library's list is:
  // the user's own groups first, each repository or this computer's after,
  // a big group again by the folder its skills sit in. One group alone has
  // no heading over it, as the Library's list.
  function drawProjectSkillList(box, p, listed, all) {
    box.replaceChildren();
    box._names = listed.map((s) => s.name);
    if (!listed.length) {
      box.append(el("p", "lib-aside lib-projfoot lib-projnone", t("No skills yet")));
      return;
    }
    const groups = sourceSkillGroups(listed, false);
    const single = groups.length === 1;
    const row = (s) => projectSkillRow(p, s, all);
    for (const g of groups) {
      const folded = !single && (projFolds[p.dir + "\n" + g.key] ?? listed.length > MANY);
      if (!single) box.append(projectGroupHead(p, g, all, folded));
      if (folded) continue;
      if (!g.parts) {
        for (const s of g.skills) box.append(row(s));
        continue;
      }
      for (const part of g.parts) {
        const fk = g.key + "\n" + part.key;
        const pFolded = projFolds[p.dir + "\n" + fk] ?? g.skills.length > MANY;
        box.append(projectPartHead(p, g, part, all, pFolded, fk));
        if (!pFolded) for (const s of part.skills) box.append(row(s));
      }
    }
  }

  function projectSkillRow(p, s, all) {
    const row = el("div", "row lib-row lib-projskill");
    row._skill = s.name;
    const w = projectSkillText(p, s);
    row.append(mark(s.icon, GLYPH.skill), w, projectSkillChips(p, s, all));
    return row;
  }

  function projectGroupHead(p, g, all, folded) {
    const head = el("div", "row lib-row click lib-grouphead lib-projgrouphead" + (folded ? "" : " open"));
    head._projKey = g.key;
    head._projNames = g.skills.map((s) => s.name);
    const title = g.mine || repoLabel(g.repo) || t("On this computer");
    const who = el("div", "who");
    who.append(el("div", "name" + (g.repo ? " mono" : ""), title));
    const n = g.skills.length;
    who.append(el("div", "sub", n === 1 ? t("1 skill") : t("{n} skills", { n })));
    const pic = g.repo ? mark(g.skills.find((s) => s.icon)?.icon, GLYPH.skill, title) : glyph(g.mine ? GLYPH.skill : GLYPH.folder);
    head.append(pic, who);
    if (all.length) head.append(projectGroupPick(p, g.skills, all, title), projectGroupChips(p, g.skills, all, "projgroup\n" + p.dir + "\n" + g.key));
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 11, 1.7));
    head.append(chev);
    head.title = folded ? t("Show its skills") : t("Hide its skills");
    head.onclick = () => { setProjFold(p.dir, g.key, !folded); render(); };
    return head;
  }

  function projectPartHead(p, g, part, all, folded, fk) {
    const head = el("div", "row lib-row click lib-subhead lib-projparthead" + (folded ? "" : " open"));
    head._projKey = fk;
    head._projNames = part.skills.map((s) => s.name);
    const chev = el("span", "chev");
    chev.append(svg(CHEV_R, 10, 1.7));
    const n = part.skills.length;
    head.append(chev, el("span", "name" + (part.mono && part.key ? " mono" : ""), part.label), el("span", "sub", String(n)), el("span", "grow"));
    if (all.length) head.append(projectGroupPick(p, part.skills, all, part.label), projectGroupChips(p, part.skills, all, "projgroup\n" + p.dir + "\n" + fk));
    head.title = folded ? t("Show its skills") : t("Hide its skills");
    head.onclick = () => { setProjFold(p.dir, fk, !folded); render(); };
    return head;
  }

  function projectSkillText(p, s) {
    const w = el("div", "who");
    const n = el("div", "name", s.name);
    const problem = p.problems?.[s.name];
    if (problem) n.append(tag(t("Not placed"), "warn", problem));
    else if (skillProblem(s)) n.append(frontmatterTag(s));
    w.append(n);
    const sub = el("div", "sub", problem || skillProblem(s));
    sub.title = sub.textContent;
    w.append(sub.textContent ? sub : aboutSub(sub, s));
    return w;
  }

  function projectSkillChips(p, s, all) {
    const on = p.skills[s.name] || [];
    const via = (a) => { const o = on.find((id) => agentOf(id)?.projectSkills === a.projectSkills); return o ? nameOf(o) : ""; };
    const blocked = (a) => (s.agents || []).includes(a.id) && !s.hidden ? "" : projectSkillBlocked(p, a);
    return projectSkillRemoval(p, on, scopedChips(p, s, all, "skill", { all: true, via, cantOff: routedOff, blocked }));
  }

  // Batch Agent chips for all skills currently listed in a project card (#10927):
  // toggles an agent (or All) across every reachable skill in the project while
  // preserving each skill's other agents, batching identical resulting sets into
  // minimal projects/skills and projects/skill-off requests.
  function projectGroupRow(p, listed, all) {
    const row = el("div", "row lib-row lib-projagents");
    const label = el("div", "who");
    label.append(el("div", "lib-projagents-label", listed.length === 1 ? t("1 skill") : t("{n} skills", { n: listed.length })));
    row.append(label, projectGroupChips(p, listed, all));
    return row;
  }

  // A skill the Library itself gives an agent (not a project), whether a
  // project may take it away from it, and whether it may be changed here:
  // isGlobal / canOff / isAlways / canChange of a project's chips.
  const projectSkillGlobal = (s, a) => (s.agents || []).includes(a.id) && !s.hidden;
  const projectSkillCanOff = (s, a) => !!a.projectSkillOff && !routedOff(a, s);
  const projectSkillAlways = (s, a) => projectSkillGlobal(s, a) && !projectSkillCanOff(s, a);
  const projectSkillHereBlocked = (p, s, a) => !projectSkillGlobal(s, a) && !!projectSkillBlocked(p, a);
  const projectSkillCanChange = (p, s, a) => !projectSkillAlways(s, a) && !projectSkillHereBlocked(p, s, a);

  // Give the agents in turnOn every skill of listed in the project, and take
  // them from those in turnOff: each skill keeps the agents it had beside
  // them, and one the agent has from the Library itself only moves in or out
  // of the project's exclusions (skillsOff). Skills ending with the same
  // agents go in one write, so 5 skills × 3 agents is one request (#1734).
  async function projectGroupTurn(p, listed, all, turnOn, turnOff) {
    if (!turnOn.length && !turnOff.length) return;
    const latest = lib.projects.find((x) => x.dir === p.dir) || p;
    const ownGroups = new Map();
    const offGroups = new Map();
    const same = (x, y) => x.length === y.length && x.every((id) => y.includes(id));
    const shown = projectShown.get(latest.dir);
    for (const s0 of listed) {
      const s = skillNamed(s0.name) || s0;
      const curOwn = latest.skills?.[s.name] || [];
      const curOff = latest.skillsOff?.[s.name] || [];
      const nextOwn = new Set(curOwn);
      const nextOff = new Set(curOff);
      for (const id of turnOn) {
        const a = all.find((x) => x.id === id);
        if (!a || !projectSkillCanChange(latest, s, a)) continue;
        if (projectSkillGlobal(s, a)) nextOff.delete(id);
        else nextOwn.add(id);
      }
      for (const id of turnOff) {
        const a = all.find((x) => x.id === id);
        if (!a || !projectSkillCanChange(latest, s, a)) continue;
        if (projectSkillGlobal(s, a)) nextOff.add(id);
        else nextOwn.delete(id);
      }
      const ownArr = [...nextOwn].sort();
      const offArr = [...nextOff].sort();
      if (!same(ownArr, curOwn)) {
        if (shown) shown.set(s.name, (s.agents || []).join("\n"));
        const k = ownArr.join("\0");
        if (!ownGroups.has(k)) ownGroups.set(k, { names: [], agents: ownArr });
        ownGroups.get(k).names.push(s.name);
      }
      if (!same(offArr, curOff)) {
        if (shown) shown.set(s.name, (s.agents || []).join("\n"));
        const k = offArr.join("\0");
        if (!offGroups.has(k)) offGroups.set(k, { names: [], agents: offArr });
        offGroups.get(k).names.push(s.name);
      }
    }
    // what is said counts the skills one of the agents can take here: one
    // the project can't change for them stays as it was
    const ids = turnOn.length ? turnOn : turnOff;
    const took = listed.filter((s) => all.some((a) => ids.includes(a.id) && projectSkillCanChange(latest, s, a)));
    const on = !!turnOn.length, n = took.length, agents = ids.map(nameOf).join(", ");
    const msg = n === 1
      ? (on ? t("{name} is on for {agents}", { name: took[0].name, agents }) : t("{name} is off for {agents}", { name: took[0].name, agents }))
      : (on ? t("{n} skills are on for {agents}", { n, agents }) : t("{n} skills are off for {agents}", { n, agents }));
    let said = false;
    for (const g of ownGroups.values()) {
      await change("projects/skills", { dir: latest.dir, names: g.names, agents: g.agents }, said ? "" : msg);
      said = true;
    }
    for (const g of offGroups.values()) {
      await change("projects/skill-off", { dir: latest.dir, names: g.names, agents: g.agents }, said ? "" : msg);
      said = true;
    }
  }

  // Pick some of a group's skills and some agents, and give them in one
  // write (#1734): the menu on a project group's heading. A skill ticked is
  // on in the project for each agent ticked, as a group's chip click puts
  // it, keeping the agents it had; the heading item ticks the whole group.
  // Closed without Install, nothing is written. An agent no skill of the
  // group can be changed for here (its chip is off, and says why) isn't
  // offered.
  function projectGroupPick(p, listed, every, title) {
    const all = every.filter((a) => listed.some((s) => projectSkillCanChange(p, s, a)));
    if (!all.length) return "";
    const b = button("", "lib-icon lib-projgroupick", () => {
      const opts = [
        { v: "\x00s", group: listed.map((s) => "s:" + s.name), name: title, literalName: true, note: "" },
        ...listed.map((s0) => { const s = skillNamed(s0.name) || s0; return { v: "s:" + s.name, name: s.name, literalName: true, note: "" }; }),
        { v: "\x00a", group: all.map((a) => "a:" + a.id), name: t("All agents"), literalName: true, note: "" },
        ...all.map((a) => ({ v: "a:" + a.id, name: a.name, literalName: true, note: "" })),
        { v: "\x02", go: true, always: true, name: t("Install"), literalName: true, note: "" },
      ];
      openProtoMenu(b, opts, [], async (picked) => {
        const ours = listed.filter((s) => picked.includes("s:" + s.name));
        const ids = all.filter((a) => picked.includes("a:" + a.id)).map((a) => a.id);
        if (!ours.length || !ids.length) return;
        await projectGroupTurn(p, ours, all, ids, []);
      }, "Pick the skills and the agents that get them", "", "right", false, listed.length + all.length > 10 ? "Find a skill or an agent" : "");
    });
    b.append(svg(DOTS, 14, 2));
    b.title = t("Pick some of its skills and the agents that get them");
    b.setAttribute("aria-label", b.title);
    return b;
  }

  function projectGroupChips(p, listed, all, key) {
    const isGlobal = projectSkillGlobal;
    const canOff = projectSkillCanOff;
    const isAlways = projectSkillAlways;
    const isBlocked = (s, a) => projectSkillHereBlocked(p, s, a);
    const canChange = (s, a) => projectSkillCanChange(p, s, a);
    const hasIn = (s, a) => isGlobal(s, a)
      ? !(p.skillsOff?.[s.name] || []).includes(a.id)
      : (p.skills?.[s.name] || []).includes(a.id);
    const reach = (a) => listed.filter((s) => canChange(s, a)).length;
    const count = (a) => listed.filter((s) => canChange(s, a) && hasIn(s, a)).length;
    const full = all.filter((a) => reach(a) && count(a) === reach(a)).map((a) => a.id);

    const onChange = async (next) => {
      const turnOn = next.filter((id) => !full.includes(id));
      const turnOff = full.filter((id) => !next.includes(id));
      await projectGroupTurn(p, listed, all, turnOn, turnOff);
    };
    onChange.key = key || "projgroup\n" + p.dir;
    onChange.rows = true;

    const used = usedIn("projects/skill\n" + p.dir, () => lib.skills.flatMap((x) => [
      ...(x.hidden ? [] : (x.agents || []).filter((id) => !(p.skillsOff || {})[x.name]?.includes(id))),
      ...((p.skills || {})[x.name] || []),
    ]));
    const always = (a) => {
      if (reach(a)) return "";
      const s = listed.find((x) => isAlways(x, a));
      return s ? (routedOff(a, s) || t("{agent} has it from the Library, and can't have it turned off in one project", { agent: a.name })) : "";
    };
    const blocked = (a) => (!reach(a) && !always(a) ? projectSkillBlocked(p, a) : "");
    return agentChips(all, full, onChange, {
      all: true,
      always,
      blocked,
      has: (a) => count(a) > 0,
      used,
      key: onChange.key,
      dress(box) {
        box.classList.add("lib-groupchips");
        for (const c of box.querySelectorAll(".lib-ag[data-members]")) {
          const ms = idsOf(c).map((id) => all.find((x) => x.id === id)).filter((a) => a && reach(a));
          if (ms.some((a) => count(a) && count(a) < reach(a)) || (ms.some((a) => count(a)) && !c.classList.contains("on"))) c.classList.add("some");
        }
        for (const c of box.querySelectorAll(".lib-ag[data-agent]")) {
          const a = all.find((x) => x.id === c.dataset.agent), k = a ? count(a) : 0, m = a ? reach(a) : 0;
          if (!m) continue;
          if (k && k < m) c.classList.add("some");
          c.title = k === m ? t("{agent} has all of them — click to take them away", { agent: a.name })
            : k ? t("{agent} has {n} of them — click to give it the rest", { agent: a.name, n: k })
            : t("Give {agent} all of them", { agent: a.name });
        }
      },
    });
  }

  function refreshProjectSkills(names, settled, dir) {
    for (const card of page.querySelectorAll(".lib-project[data-dir]")) {
      if (dir && dir !== card.dataset.dir) continue;
      const p = lib.projects.find((x) => x.dir === card.dataset.dir);
      if (!p) continue;
      const all = projectAgents();
      const box = card.querySelector(":scope > .lib-projlist");
      let removed = false;
      for (const row of card.querySelectorAll(":scope > .lib-projlist > .lib-projskill")) {
        if (!names.has(row._skill)) continue;
        const s = skillNamed(row._skill);
        if (!s) continue;
        // A global change can end an exclusion. A project click alone keeps
        // its row until the project closes, so a second click reverses it.
        if (!dir && settled && !p.skills[s.name]?.length && !p.problems?.[s.name] && !projectSkillExcluded(p, s)) {
          projectShown.get(p.dir)?.delete(s.name);
          removed = true;
          continue;
        }
        if (settled) row.querySelector(".who").replaceWith(projectSkillText(p, s));
        patchChips(row.querySelector(".lib-agents"), projectSkillChips(p, s, all));
      }
      // A pending click keeps the rows it is changing; once a global change
      // has landed, its new set of rows is drawn, folded groups included.
      const curListed = settled ? projectListed(p) : (box?._names || []).map((n) => skillNamed(n)).filter(Boolean);
      const was = box?._names || [];
      const changed = settled && !dir && (removed || curListed.length !== was.length || curListed.some((s, i) => s.name !== was[i]));
      if (changed && box) drawProjectSkillList(box, p, curListed, all);
      else {
        for (const head of card.querySelectorAll(":scope > .lib-projlist > :is(.lib-projgrouphead, .lib-projparthead)")) {
          const ns = head._projNames || [];
          if (!ns.some((n) => names.has(n))) continue;
          const chips = head.querySelector(":scope > .lib-agents");
          if (!chips) continue;
          const skills = ns.map((n) => skillNamed(n)).filter(Boolean);
          patchChips(chips, projectGroupChips(p, skills, all, "projgroup\n" + p.dir + "\n" + head._projKey));
        }
      }
      const batch = card.querySelector(":scope > .lib-projagents");
      if (curListed.length >= 2 && all.length) {
        if (batch) {
          const lbl = batch.querySelector(".lib-projagents-label");
          if (lbl) lbl.textContent = t("{n} skills", { n: curListed.length });
          patchChips(batch.querySelector(".lib-agents"), projectGroupChips(p, curListed, all));
        } else {
          card.querySelector(".lib-projopts:not(.lib-projmain)")?.after(projectGroupRow(p, curListed, all));
        }
      } else if (batch) {
        batch.remove();
      }
    }
  }

  function refreshProject({ path, body: { dir, name }, names, box }, settled) {
    if (path === "projects/skill" || path === "projects/skill-off") return refreshProjectSkills(names, settled, dir);
    if (!box.isConnected) return;
    const p = lib.projects.find((x) => x.dir === dir);
    if (!p) return;
    if (path === "projects/server" || path === "projects/server-off") {
      const s = lib.servers.find((x) => x.name === name);
      if (s) patchChips(box, scopedChips(p, s, projectMCPAgents(), "server", { blocked: sseBlocked(s) }));
      return;
    }
    // Keep the instructions editor, its draft and its caret in place.
    const card = box.closest(".lib-project");
    const fresh = path === "projects/instructions" ? projectInstructionRow(p) : projectCard(p, tab);
    const row = [...fresh.querySelectorAll(".lib-agents")].find((b) => b._key === box._key);
    if (!row) return;
    if (settled) box.parentElement.querySelector(".who").replaceWith(row.parentElement.querySelector(".who"));
    if (path === "projects/plugin") {
      const note = card.querySelector(".lib-projhooks-codex"), wanted = fresh.querySelector(".lib-projhooks-codex");
      if (wanted && !note) card.append(wanted);
      if (!wanted) note?.remove();
    }
    patchChips(box, row);
  }

  const projectFields = { skill: "skills", "skill-off": "skillsOff", server: "servers", "server-off": "serversOff", plugin: "plugins" };
  function projectChange(path, dir, name, done) {
    const kind = path.slice("projects/".length), field = projectFields[kind] || kind;
    const read = (p) => {
      if (!p) return [];
      if (kind === "instructions") return p.instrAgents;
      if (kind === "claude-plugin") return p.claudePlugins?.includes(name) ? ["claude"] : [];
      return p[field]?.[name];
    };
    const update = (p, next) => {
      if (kind === "instructions") return { ...p, instrAgents: next };
      if (kind === "claude-plugin") {
        const installed = new Set(p.claudePlugins);
        if (next.length) installed.add(name); else installed.delete(name);
        return { ...p, claudePlugins: [...installed] };
      }
      const items = { ...p[field] };
      if (next.length) items[name] = next; else delete items[name];
      return { ...p, [field]: items };
    };
    const go = (next, c) => writeRow({ path, key: go.key, list: "projects", names: new Set([name]),
      body: { dir, name }, box: c.parentElement, anchor: c, done: (v, ids) => report(v.result, done(ids)) }, c, next, read, update);
    go.key = path + "\n" + dir + "\n" + name;
    return go;
  }

  // A project is the Library's global set with its own added and some of
  // the global ones turned off there. A row's chip is lit for an agent
  // that has the item in the project: given it in the Library (and not
  // turned off here), or by the project. A click on an agent that has it
  // from the Library turns it off, or back on, in this project alone; an
  // agent that can't have one turned off for a project keeps it lit, and
  // says so.
  function scopedChips(p, item, all, kind, opts = {}) {
    const skill = kind === "skill";
    const global = (id) => (item.agents || []).includes(id) && !item.hidden;
    const canOff = (a) => (skill ? a.projectSkillOff : a.projectOff) && !opts.cantOff?.(a, item);
    const offs = ((skill ? p.skillsOff : p.serversOff) || {})[item.name] || [];
    const own = ((skill ? p.skills : p.servers) || {})[item.name] || [];
    const on = all.filter((a) => (global(a.id) ? !offs.includes(a.id) : own.includes(a.id))).map((a) => a.id);
    const path = skill ? "projects/skill" : "projects/server";
    const say = (next) => next.length
      ? t(skill ? "{skill} is in {name} for {agents}" : "{server} is in {name} for {agents}", { skill: item.name, server: item.name, name: p.name, agents: next.map(nameOf).join(", ") })
      : t(skill ? "{skill} is out of {name}" : "{server} is out of {name}", { skill: item.name, server: item.name, name: p.name });
    const add = projectChange(path, p.dir, item.name, say);
    const off = projectChange(path + "-off", p.dir, item.name, (next) => next.length
      ? t("{item} is off in {name} for {agents}", { item: item.name, name: p.name, agents: next.map(nameOf).join(", ") })
      : t("{item} is back on in {name}", { item: item.name, name: p.name }));
    const change = (next, c) => {
      if (c.dataset.all) {
        const canIds = c._can || [];
        const nextOwn = [...new Set([...own.filter((id) => !canIds.includes(id)), ...next.filter((id) => !global(id))])];
        const nextOff = all.filter((a) => global(a.id) && canOff(a) && !next.includes(a.id)).map((a) => a.id);
        const same = (x, y) => x.length === y.length && x.every((id) => y.includes(id));
        if (!same(nextOwn, own)) add(nextOwn, c);
        if (!same(nextOff, offs)) off(nextOff, c);
        return;
      }
      if (!global(c.dataset.agent || idsOf(c)[0])) return add(next.filter((id) => !global(id)), c);
      return off(all.filter((a) => global(a.id) && canOff(a) && !next.includes(a.id)).map((a) => a.id), c);
    };
    const always = (a) => global(a.id) && !canOff(a) ? opts.cantOff?.(a, item) || t("{agent} has it from the Library, and can't have it turned off in one project", { agent: a.name }) : "";
    const used = usedIn(path + "\n" + p.dir, () => (skill ? lib.skills : lib.servers).flatMap((x) => [
      ...(x.hidden ? [] : (x.agents || []).filter((id) => !((skill ? p.skillsOff : p.serversOff) || {})[x.name]?.includes(id))),
      ...(((skill ? p.skills : p.servers) || {})[x.name] || [])]));
    return agentChips(all, on, change, { ...opts, always, used, key: path + "\n" + p.dir + "\n" + item.name });
  }

  // A skill the skill router lists is reached through the router's own
  // skill, which a project can't turn one off in.
  const routedOff = (a, s) => lib.skillRouter && s.router !== "direct" && !s.manual
    ? t("{agent} reaches {skill} through the skill router, which can't leave it out in one project: set it to not go through the router first", { agent: a.name, skill: s.name })
    : "";

  // A project's problem as Go says it (library.ProjectKeySaid), in the
  // reader's language when it is one of these; any other as it is.
  const KEY_SAID = [
    /^(?<name>\S+) goes into the project's git, and a key of this server's would go with it/,
    /^This server has a key, and magpie couldn't tell whether (?<name>\S+) stays out of the project's git \((?<why>.*)\): keep the key/s,
  ];
  function problemSaid(text) {
    const [inGit, unknown] = KEY_SAID.map((re) => text?.match(re)?.groups);
    if (inGit) return t("{name} goes into this project's git, and so would this server's key, in plain text: keep the key in a variable and name the variable in the server", inGit);
    if (unknown) return t("This server has a key, and magpie can't tell whether {name} stays out of this project's git ({why}): keep the key in a variable and name the variable in the server", unknown);
    return text;
  }

  // The project's card, open on the MCP tab: each library server with the
  // chips of the agents that read a project's own servers.
  function projectServers(p, card) {
    const all = projectMCPAgents();
    for (const s of lib.servers) {
      const row = el("div", "row lib-row lib-projskill lib-projserver");
      row._server = s.name;
      const w = el("div", "who");
      const n = el("div", "name mono", s.name);
      const problem = problemSaid(p.problems?.["mcp:" + s.name]);
      if (problem) n.append(tag(t("Not written"), "warn", problem));
      w.append(n);
      const sub = el("div", "sub mono", problem || serverLine(s));
      sub.title = problem || serverLine(s);
      w.append(sub);
      row.append(mark(s.icon, s.transport === "stdio" ? GLYPH.cmd : GLYPH.web), w, scopedChips(p, s, all, "server", { blocked: sseBlocked(s) }));
      card.append(row);
    }
    if (!lib.servers.length) card.append(el("p", "lib-aside lib-projfoot", t("No servers in the library yet")));
    if (all.length) card.append(el("p", "lib-aside lib-projfoot", t("Written into {files} of the project, beside what's in them; a file magpie makes is kept out of git, its .gitignore untouched. A server there by the same name that isn't magpie's is left as it is.", { files: projectFiles() })));
    if (all.length) card.append(el("p", "lib-aside lib-projfoot", t("Claude Code asks before it starts a project's servers; Codex reads .codex/config.toml, and Pi .pi/mcp.json, only in a project you trust.")));
    const skip = shownAgents().filter((a) => a.mcp && !a.projectMCP);
    if (skip.length) card.append(el("p", "lib-aside lib-projfoot", t("{agents} reads no project MCP file magpie knows of.", { agents: skip.map((a) => a.name).join(", ") })));
    return card;
  }

  // The project's card, open on the Subagents tab: each library subagent
  // with the chips of the agents that read a project's own subagent folder.
  function projectSubagents(p, card) {
    const all = shownAgents().filter((a) => a.projectSubagents);
    for (const s of lib.subagents || []) {
      const row = el("div", "row lib-row lib-projskill lib-projsubagent");
      const w = el("div", "who");
      const n = el("div", "name mono", s.name);
      const problem = p.problems?.["subagent:" + s.name];
      if (problem) n.append(tag(t("Not written"), "warn", problem));
      w.append(n);
      const sub = el("div", "sub", problem || s.description || "");
      sub.title = problem || s.description || "";
      w.append(sub);
      const on = (p.subagents?.[s.name] || []).filter((id) => all.some((a) => a.id === id));
      const say = (next) => next.length
        ? t("{item} is in {name} for {agents}", { item: s.name, name: p.name, agents: next.map(nameOf).join(", ") })
        : t("{item} is out of {name}", { item: s.name, name: p.name });
      row.append(glyph(GLYPH.subagent), w, agentChips(all, on, projectChange("projects/subagents", p.dir, s.name, say), { used: new Set(Object.values(p.subagents || {}).flat()) }));
      card.append(row);
    }
    if (!(lib.subagents || []).length) card.append(el("p", "lib-aside lib-projfoot", t("No subagents in the library yet")));
    card.append(el("p", "lib-aside lib-projfoot", t("Written into the project's own agents folder, one file per subagent; a file magpie makes is kept out of git, its .gitignore untouched. A file there by the same name that isn't magpie's is left as it is.")));
    return card;
  }

  // The project's card, open on the Hooks tab: each library hook with the
  // chips of the agents that read hooks from a project's own file (#7253).
  function projectHooks(p, card) {
    const all = shownAgents().filter((a) => a.projectHooks);
    for (const h of [...(lib.hooks || [])].sort((a, b) => a.name.localeCompare(b.name))) {
      const row = el("div", "row lib-row lib-projskill lib-projhook");
      const w = el("div", "who");
      const n = el("div", "name mono", h.name);
      const problem = p.problems?.["hook:" + h.name];
      if (problem) n.append(tag(t("Not written"), "warn", problem));
      w.append(n);
      const sub = el("div", "sub", problem || hookLine(h));
      sub.title = problem || h.command;
      w.append(sub);
      const on = (p.hooks?.[h.name] || []).filter((id) => all.some((a) => a.id === id));
      const say = (next) => next.length
        ? t("{item} is in {name} for {agents}", { item: h.name, name: p.name, agents: next.map(nameOf).join(", ") })
        : t("{item} is out of {name}", { item: h.name, name: p.name });
      // Antigravity takes hooks in a project only: the server says which
      const global = hookBlocked(h);
      const blocked = (a) => h.projectNo && a.id in h.projectNo ? h.projectNo[a.id] : global(a);
      row.append(glyph(GLYPH.hook), w, agentChips(all, on, projectChange("projects/hooks", p.dir, h.name, say), { blocked, used: new Set(Object.values(p.hooks || {}).flat()) }));
      card.append(row);
    }
    if (!(lib.hooks || []).length) card.append(el("p", "lib-aside lib-projfoot", t("No hooks in the library yet")));
    card.append(el("p", "lib-aside lib-projfoot", t("Written into the project's own hooks file for each agent, one entry per hook; a file magpie makes is kept out of git, its .gitignore untouched. An entry there that isn't magpie's is left as it is.")));
    if (all.some((a) => a.id === "codex")) card.append(el("p", "lib-aside lib-projfoot lib-projhooks-codex", t("Codex runs a project's hooks only in a project you trust, once you've reviewed them in /hooks.")));
    return card;
  }

  // The project's card, open on the Claude plugins tab: each library
  // plugin with the chips of the agents that take some part of it in a
  // project. A chip gives the agent every part it can take there; none
  // takes the plugin out, and only what magpie wrote for it (jinpwng on X).
  function projectPlugins(p, card) {
    const all = shownAgents().filter((a) => a.projectSkills || a.projectMCP || a.projectSubagents || a.projectHooks);
    const plugins = [...(lib.plugins || [])].sort((a, b) => a.name.localeCompare(b.name));
    for (const b of plugins) {
      const row = el("div", "row lib-row lib-projskill lib-projplugin" + (b.off ? " off" : ""));
      const w = el("div", "who");
      const n = el("div", "name mono", b.name);
      // a part not written says so on its plugin's row
      const keys = [...(b.skills || []), ...(b.mcp || []).map((x) => "mcp:" + x), ...(b.hooks || []).map((x) => "hook:" + x), ...(b.subagents || []).map((x) => "subagent:" + x)];
      const problem = keys.map((k) => p.problems?.[k]).find(Boolean);
      if (problem) n.append(tag(t("Not written"), "warn", problem));
      else if (b.off) n.append(tag(t("Off"), ""));
      w.append(n);
      const line = [[t("Skills"), b.skills], [t("MCP servers"), b.mcp], [t("Hooks"), b.hooks], [t("Subagents"), b.subagents], [t("Pi extensions"), b.extensions]]
        .filter(([, v]) => v?.length).map(([k, v]) => k + " " + v.length).join(" · ");
      const sub = el("div", "sub lib-plparts", problem || line);
      sub.title = problem || line;
      w.append(sub);
      // Claude Code loads it natively in this project: magpie writes
      // Claude Code none of it here, or each hook runs twice; given to
      // Claude Code user-wide, it runs twice here all the same
      const native = p.claudeNative?.[b.name], twice = p.claudeTwice?.[b.name];
      if (twice) w.append(el("div", "sub lib-plnative lib-pltwice", t("Claude Code loads {id} itself in this project too, so here it runs twice: take Claude Code off the plugin to stop it", { id: twice })));
      else if (native) w.append(el("div", "sub lib-plnative", t("Claude Code loads {id} itself, so magpie gives it none of this", { id: native })));
      const on = (p.plugins?.[b.name] || []).filter((id) => all.some((a) => a.id === id));
      const say = (next) => next.length
        ? t("{item} is in {name} for {agents}", { item: b.name, name: p.name, agents: next.map(nameOf).join(", ") })
        : t("{item} is out of {name}", { item: b.name, name: p.name });
      const blocked = (a) => a.projectSkills && !a.projectMCP && !a.projectSubagents && !a.projectHooks ? projectSkillBlocked(p, a) : "";
      row.append(glyph(GLYPH.folder), w, projectSkillRemoval(p, on, agentChips(all, on, projectChange("projects/plugin", p.dir, b.name, say), { blocked, used: new Set(Object.values(p.plugins || {}).flat()) })));
      card.append(row);
    }
    // the plugins Claude Code has installed itself, which only Claude reads
    // a project's enabledPlugins for: one chip, on for this project alone
    const claude = all.find((a) => a.id === "claude");
    const installed = lib.claudeInstalled || [];
    if (claude && installed.length) {
      const mine = p.claudePlugins || [];
      for (const c of installed) {
        const row = el("div", "row lib-row lib-projskill lib-projplugin lib-projclaude");
        const w = el("div", "who");
        const nm = el("div", "name mono", c.id), key = "claude " + c.id;
        w.append(nm);
        if (nativeView) withCheck((x) => x.foundPlugins.rowTag(key, nativeView, nm, () => openNativeCheck(key, c.id)));
        // what it brings, as Claude Code's record of it declares (#7266):
        // read once the native list is in, and only listed, never written
        const n = claudeNativeParts(c.id);
        if (n) w.append(el("div", "sub lib-projclaude-parts", n));
        row.append(glyph(GLYPH.folder), w);
        const say = (next) => next.length
          ? t("{item} is in {name} for {agents}", { item: c.id, name: p.name, agents: nameOf("claude") })
          : t("{item} is out of {name}", { item: c.id, name: p.name });
        row.append(agentChips([claude], mine.includes(c.id) ? ["claude"] : [], projectChange("projects/claude-plugin", p.dir, c.id, say)));
        card.append(row);
      }
      card.append(el("p", "lib-aside lib-projfoot lib-projclaude-note", t("The plugins above are Claude Code's own, turned on for this project in .claude/settings.local.json. They stay installed through Claude Code.")));
    }
    projectPiPackages(p, card);
    card.append(el("p", "lib-aside lib-projfoot", t("Its skills, servers and subagents go where the project's own do, and its hooks into .claude/settings.local.json and .codex/hooks.json. A file there that isn't magpie's, or an entry you changed, is left as it is.")));
    if (plugins.some((b) => b.hooks?.length && (p.plugins?.[b.name] || []).includes("codex"))) card.append(el("p", "lib-aside lib-projfoot lib-projhooks-codex", t("Codex runs a project's hooks only in a project you trust, once you've reviewed them in /hooks.")));
    return card;
  }

  // A project in a git repository with other worktrees: they follow it,
  // unless it is kept to this checkout (#7252). Shown on every tab, since
  // it holds for everything the project has.
  function projectMainOnly(p, card) {
    const n = p.trees?.length || 0;
    if (!n && !p.mainOnly) return;
    const opts = el("div", "lib-projopts lib-projmain");
    const say = t("Only this checkout");
    const sw = toggle(!!p.mainOnly, say, (on) =>
      change("projects/main-only", { dir: p.dir, on }, on ? t("{name} is kept to this checkout", { name: p.name }) : t("{name}'s worktrees follow it again", { name: p.name })));
    const lab = el("label", "lib-projcopy");
    const words = el("span", "", say);
    words.onclick = (e) => { e.preventDefault(); sw.click(); };
    lab.append(sw, words);
    opts.append(lab, el("span", "note", p.mainOnly
      ? t("The repository's other worktrees get none of what this project has.")
      : n === 1 ? t("The repository's other worktree gets what this project has.") : t("The repository's {n} other worktrees get what this project has.", { n })));
    card.append(opts);
  }

  // A project's Pi packages (#7249): the entries of its .pi/settings.json,
  // each on, off (kept, loading nothing) or removed, and those the project
  // declares itself, left as written until adopted.
  function projectPiPackages(p, card) {
    if (!shownAgents().some((a) => a.id === "pi")) return;
    const box = el("div", "lib-projpi");
    box.append(el("div", "lib-projownhead", t("Pi packages")));
    const set = (source, how, said) => change("projects/pi", { dir: p.dir, name: source, how }, said);
    for (const x of p.pi || []) {
      const row = el("div", "row lib-row lib-projskill lib-projpirow" + (x.state === "off" ? " off" : ""));
      row.dataset.source = x.source;
      const w = el("div", "who");
      const n = el("div", "name mono", x.name);
      const problem = p.problems?.["pi:" + x.source];
      if (problem) n.append(tag(t("Not written"), "warn", problem));
      w.append(n);
      const sub = el("div", "sub mono", x.source);
      sub.title = problem || x.source;
      w.append(sub);
      const sw = toggle(x.state === "on", x.source, (on) =>
        set(x.source, on ? "on" : "off", on ? t("{item} is on in {name}", { item: x.name, name: p.name }) : t("{item} is off in {name}", { item: x.name, name: p.name })));
      const rm = button("", "lib-icon danger", () => set(x.source, "removed", t("{item} is out of {name}", { item: x.name, name: p.name })));
      rm.append(svg(GLYPH.trash, 13, 1.4));
      rm.title = t("Remove");
      row.append(glyph(GLYPH.folder), w, sw, rm);
      box.append(row);
    }
    // what another build kept in the project's pi that magpie has no
    // place for (#7282): shown, never written
    for (const x of p.piNotCarried || []) {
      const row = el("div", "row lib-row lib-projskill lib-projownrow lib-projpileft");
      row.dataset.source = x.source;
      const w = el("div", "who");
      const n = el("div", "name mono", x.source);
      n.append(tag(t("Not carried"), "", t("Another build kept this Pi extension for the project. magpie writes nothing for it; a line for it in .pi/settings.json stays as it is.")));
      w.append(n);
      row.append(glyph(GLYPH.folder), w);
      box.append(row);
    }
    for (const o of p.own?.pi || []) {
      const row = el("div", "row lib-row lib-projskill lib-projownrow lib-projpiown");
      row.dataset.source = o.name;
      const w = el("div", "who");
      w.append(el("div", "name mono", o.name));
      const line = [o.event, o.path].filter(Boolean).join(" · ");
      w.append(el("div", "sub mono", line));
      row.append(glyph(GLYPH.folder), w);
      // one that picks some of the package's resources is `pi config`'s
      if (!o.description) row.append(button(t("Take over"), "lib-btn", () => set(o.name, "adopt", t("{item} is magpie's in {name}", { item: o.name, name: p.name }))));
      box.append(row);
    }
    const add = el("div", "row lib-row lib-projpiadd");
    const inp = input("", t("Pi package, e.g. npm:pi-demo"));
    inp.className = "grow";
    inp.dataset.lib = "projpi:" + p.dir;
    const go = async () => {
      const source = inp.value.trim();
      if (source) await set(source, "on", t("{item} is on in {name}", { item: source, name: p.name }));
    };
    inp.onkeydown = (e) => { e.stopPropagation(); if (e.key === "Enter") go(); };
    add.append(inp, button(t("Add"), "lib-btn", go));
    box.append(add);
    card.append(box);
  }

  // The agents a project's first instructions are for: those here that
  // read a project's instructions file and have the shared ones on, else
  // every one of them here.
  function projectInstrDefaults() {
    const all = shownAgents().filter((a) => a.projectInstructions && !a.gone && !a.unseen && !a.asleep);
    const on = all.filter((a) => (lib.instructions?.agents || []).some((x) => x.agent === a.id && x.on));
    return (on.length ? on : chosenOf(all)).map((a) => a.id);
  }

  function projectInstructionRow(p) {
    const all = shownAgents().filter((a) => a.projectInstructions);
    const on = (p.instrAgents || []).filter((id) => all.some((a) => a.id === id));
    // an agent reading the same file as one that has them has them too
    const via = (a) => { const o = on.find((id) => agentOf(id)?.projectInstructions === a.projectInstructions); return o ? nameOf(o) : ""; };
    const say = (next) => next.length
      ? t("{name}'s instructions are in its files for {agents}", { name: p.name, agents: next.map(nameOf).join(", ") })
      : t("{name}'s instructions are taken out of its files", { name: p.name });
    const row = el("div", "row lib-row lib-projskill lib-projinstr-agents");
    const w = el("div", "who");
    const files = p.instrFiles?.length ? p.instrFiles : [...new Set(all.filter((a) => on.includes(a.id)).map((a) => a.projectInstructions))];
    w.append(el("div", "sub", files.join(", ")));
    row.append(w, agentChips(all, on, projectChange("projects/instructions", p.dir, "", say), { via }));
    return row;
  }

  // The project's card, open on the Instructions tab: its own text, saved
  // with the page's Save, and the chips of the agents whose project file
  // it is written into.
  function projectInstructions(p, card) {
    const det = el("div", "lib-detail lib-projinstr");
    det.dataset.detail = "proj:" + p.dir;
    const problem = p.problems?.instructions;
    if (problem) det.append(el("div", "lib-err", problem));
    const ta = el("textarea", "lib-text small");
    ta.dataset.lib = "projinstr:" + p.dir;
    ta.spellcheck = false;
    ta.value = projTexts[p.dir] ?? p.instr ?? "";
    ta.placeholder = t("What only this project needs — its stack, how to run its tests, what not to touch…");
    // the projects sharing the text have it as typed too
    ta.oninput = () => {
      for (const d of [p.dir, ...(p.instrWith || [])]) {
        projTexts[d] = ta.value;
        const o = d !== p.dir && document.querySelector(`textarea[data-lib="projinstr:${CSS.escape(d)}"]`);
        if (o) o.value = ta.value;
      }
      renderSaveBars();
    };
    ta.onkeydown = (e) => { e.stopPropagation(); if ((e.metaKey || e.ctrlKey) && e.key === "s") { e.preventDefault(); saveInstructions(); } };
    autosize(ta, 110);
    det.append(ta);
    det.append(projectInstructionRow(p));
    det.onclick = (e) => e.stopPropagation();
    card.append(det);
    const share = projectInstrShare(p);
    if (share) card.append(share);
    card.append(el("p", "lib-aside lib-projfoot", t("Written between two marker lines in the file each agent reads in the project — the rest of the file stays yours. A file magpie makes is kept out of git, its .gitignore untouched.")));
    const skip = shownAgents().filter((a) => a.instructions && !a.projectInstructions);
    if (skip.length) card.append(el("p", "lib-aside lib-projfoot", t("{agents} reads no project instructions file magpie knows of.", { agents: skip.map((a) => a.name).join(", ") })));
    return card;
  }

  // One text for several projects (yue_chen_0218 on X): the menu picks the
  // other projects that share this one's, each taking it as saved; a
  // change to it, from any of their cards, reaches them all.
  function projectInstrShare(p) {
    const shared = (p.instrWith || []).filter((d) => lib.projects.some((x) => x.dir === d));
    const others = lib.projects.filter((x) => x.dir !== p.dir);
    if (!others.length || !shared.length && !(p.instr || "").trim()) return null;
    const names = shared.map((d) => lib.projects.find((x) => x.dir === d).name);
    const b = menuButton(names.length ? t("Also in {projects}", { projects: names.length > 2 ? names.slice(0, 2).join(", ") + " +" + (names.length - 2) : names.join(", ") }) : t("Use in more projects"), "lib-projpick lib-projinstr-with", () => {
      // a project with instructions of its own, other than these, has
      // them replaced: said beside it before it is picked
      const opts = others.map((x) => ({ v: x.dir, name: x.name, literalName: true, title: x.dir, find: x.dir,
        note: !shared.includes(x.dir) && (x.instr || "").trim() && x.instr !== p.instr ? "Its own instructions are replaced" : "" }));
      openProtoMenu(b, opts, shared, async (next) => {
        const said = next.map((d) => lib.projects.find((x) => x.dir === d)?.name || d).join(", ");
        await change("projects/instructions", { dir: p.dir, with: next }, next.length
          ? t("{name}'s instructions are shared with {projects}", { name: p.name, projects: said })
          : t("{name} no longer shares its instructions", { name: p.name }));
      }, "Projects that share these instructions", "", "left", false, others.length > 8 ? "Find a project" : "");
    });
    b.setAttribute("aria-expanded", "false");
    const bar = el("div", "lib-projopts lib-projinstr-share");
    bar.onclick = (e) => e.stopPropagation();
    bar.append(b);
    return bar;
  }

  function confirmRemoveProject(p) {
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name}?", { name: p.name })));
    ed.append(head);
    const say = el("p", "lib-confirm");
    ed.append(say);
    // #514: skills or servers given to a project once are often to stay
    // there; magpie can forget the project and leave them as they are
    const has = p.placed?.length || p.instrFiles?.length || Object.values(p.wrote || {}).some((x) => x.length);
    const keep = el("input");
    keep.type = "checkbox";
    const tell = () => {
      say.textContent = keep.checked
        ? t("magpie forgets the project. The skills and MCP servers it put in the folder stay there as they are, kept out of git, and are yours from then on; a linked skill still follows the library's.")
        : t("The skills and MCP servers magpie put in it are taken away. Nothing else in the folder is touched.");
    };
    keep.onchange = tell;
    if (has) {
      const r = el("label", "lib-pick lib-keep");
      const w = el("span", "who");
      w.append(el("span", "name", t("Keep its skills and MCP servers")), el("span", "sub", t("Remove the project from magpie only, leaving what magpie wrote into it")));
      r.append(keep, w);
      ed.append(r);
    }
    tell();
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => {
      const body = keep.checked ? { dir: p.dir, keep: true } : { dir: p.dir };
      if (await change("projects/remove", body, t(keep.checked ? "{name} removed, its skills and servers kept" : "{name} removed", { name: p.name }))) { openProjects.delete(p.dir); closeLibModal(true); }
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // Every skill from GitHub, fetched again; the ones that couldn't be are
  // said, and the rest are updated all the same.
  // names, when given, are the skills to update: those a check found GitHub
  // to have changed. adds are the new skills of a folder taken whole the
  // heading's Update counts with them, by ID: an update of names takes in
  // only those (#9244).
  async function updateAllSkills(names, adds) {
    try {
      const v = await api(names ? "library/skills/update-some" : "library/skills/update-all", names ? (adds?.length ? { names, new: adds } : { names }) : {});
      take(v);
      const res = v.result || {};
      const up = res.updated?.length || 0, no = res.unupdated || [], gone = res.gone || [];
      // skills a folder taken whole added since, taken in with the update
      const added = res.installed?.length || 0;
      const addedSaid = added === 1 ? t("1 skill installed") : t("{n} skills installed", { n: added });
      // one changed here is left as it is (#1449): said apart from those
      // that couldn't be fetched
      const isEdited = (p) => lib.skills.some((s) => s.edited && "skill:" + s.name === p.what);
      const kept = no.filter(isEdited).map((p) => p.what.replace(/^skill:/, "")), failed = no.filter((p) => !isEdited(p));
      const warned = res.warned?.length ? (await loadCheck())?.heldSaid(res.warned) : "";
      if (no.length || gone.length || warned) {
        const parts = [];
        if (gone.length) parts.push(goneSaid(gone));
        if (failed.length) {
          const p = failed[0];
          parts.push(t("{name} wasn't updated: {error}", { name: p.what.replace(/^skill:/, ""), error: p.error }) + (failed.length > 1 ? " " + t("(and {n} more)", { n: failed.length - 1 }) : ""));
        }
        if (warned) parts.push(warned);
        if (kept.length) parts.push(t("Kept as you changed them: {names}. Update each from its row to replace your changes.", { names: kept.join(", ") }));
        if (up) parts.push(t("{n} up to date", { n: up }));
        if (added) parts.push(addedSaid);
        status(parts.join(" · "), "warn", 10000);
      } else if (added) status(addedSaid + (up ? " · " + t("{n} skills up to date", { n: up }) : ""), "ok");
      else report(res, t("{n} skills up to date", { n: up }));
      render();
    } catch (e) {
      status(e.message, "err", 6000);
    }
  }

  // The new skills found in the agents taken over at once (newFoundPart):
  // one that couldn't be is said, and the others are taken over all the
  // same. Each stays with the agents that had it (skill_takeover.go), and
  // the toast names those, as the library has them now.
  async function takeOverFound(names) {
    try {
      const v = await api("library/skills/take-over", { names });
      take(v);
      const res = v.result || {}, no = res.unimported || [];
      const n = names.length - no.length;
      const ids = new Set((v.skills || []).filter((s) => names.includes(s.name)).flatMap((s) => s.agents || []));
      const agents = (v.agents || lib.agents || []).filter((a) => ids.has(a.id)).map((a) => a.name);
      if (no.length) {
        const p = no[0];
        status(t("{name} wasn't brought in: {error}", { name: p.what.replace(/^skill:/, ""), error: p.error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 8000);
      } else report(res, agents.length
        ? (n === 1 ? t("{name} is in the library now, for {agents}", { name: names[0], agents: agents.join(", ") }) : t("{n} skills are in the library now, for {agents}", { n, agents: agents.join(", ") }))
        : (n === 1 ? t("{name} is in the library now", { name: names[0] }) : t("{n} skills are in the library now", { n })));
      render();
    } catch (e) {
      status(e.message, "err", 6000);
    }
  }

  // Every skill on, or off, for every agent shown that can take skills, in
  // one write rather than a row's All for each (#443); an agent not shown
  // keeps what it has. Off asks first, in the page.
  // How the agents are given their skills (#896): links to the library's
  // folder, which an update reaches at once, or folders of their own, made
  // again when the library's skill changes. By agent gives one agent its
  // own way; Claude Desktop and an agent in WSL only ever take copies.
  // What is set once and seldom changed, folded under Advanced right below
  // the list, as the MCP tab's is (jtbbtnt54249 on X: "太多管理按钮了我都看
  // 不懂"): how the agents get their skills, where they are put, and
  // whether they update by themselves. Open while one isn't its default;
  // once shown, as the user left it, so switching one back doesn't fold it
  // away from under the pointer.
  // With no agent here (magpie in Docker, a server; new_niu_ma on X) only
  // updating by themselves is left: the skills it fetches again are the
  // ones the magpies that use this one take. How, where and an agent's own
  // by the same name are about agents on this computer.
  function skillRouterNamePart() {
    const name = lib.skillRouterName || "magpie-skills";
    const list = el("div", "list lib-list lib-routername-list");
    const nr = el("div", "row lib-row lib-routername-row");
    const nw = el("div", "who");
    nw.append(el("div", "name", t("Skill router name")));
    const field = input(lib.skillRouterNamed ? name : "", "magpie-skills");
    field.className = "lib-setname lib-routername";
    field.setAttribute("aria-label", t("Skill router name"));
    const was = field.value;
    field.onchange = () => {
      const v = field.value.trim();
      if (v === was) return;
      change("skills/router-name", { name: v }, t("The agents' router skill is called {name} now — restart them to use it", { name: v || "magpie-skills" }));
    };
    const keys = field.onkeydown;
    field.onkeydown = (e) => { keys(e); if (e.key === "Enter") field.blur(); };
    nr.append(nw, el("span", "grow"), field);
    list.append(nr);
    return list;
  }

  function skillMorePart() {
    const hasSkills = lib.skills.length > 0;
    const agents = hasSkills && skillAgents().length > 0;
    const named = !!(lib.skillRouter && lib.skillRouterNamed);
    const changed = !!(named || hasSkills && lib.autoUpdateSkills || agents && (lib.copySkills || lib.sharedSkills || lib.skillOwnWay && lib.skillOwnWay !== "ask" || skillAgents().some((a) => a.howOwn) || lib.foundSkip?.length));
    const [more] = advFold({ cls: "lib-skillmore", open: skillMore ?? changed, keep: (o) => { skillMore = o; }, inner: false });
    if (lib.skillRouter) more.append(skillRouterNamePart());
    if (agents) more.append(skillHowBar(), skillWhereBar(), ownWayBar(), foundSkipBar());
    if (hasSkills) more.append(...skillAutoPart());
    return more;
  }

  function skillHowBar() {
    const bar = el("div", "lib-skillhow");
    bar.id = "lib-skillhow";
    const how = lib.copySkills ? "copy" : "link";
    bar.append(el("span", "label", t("Give skills as")), segs([["link", t("Links")], ["copy", t("Copies")]], how, (h) => {
      if (h !== how) change("skills/how", { agent: "", how: h }, h === "copy" ? t("The agents get copies of their skills now") : t("The agents get links to their skills now"));
    }));
    const own = skillAgents().filter((a) => a.howOwn).length;
    const by = button(own ? t("By agent ({n})", { n: own }) : t("By agent"), "action lib-updall lib-howagent", () => openSkillHow());
    by.title = t("Give an agent its skills its own way");
    bar.append(by, el("span", "note", how === "copy"
      ? t("Each agent gets a folder of its own, made again when the library's skill changes. An edit made in a copy goes into the library and to the other agents.")
      : t("Links follow the library's skill: an update reaches the agents at once.")));
    return bar;
  }

  // Where the skills go (usrname1833): to the agents each is ticked for,
  // in their own folders, or also into ~/.agents/skills, which many agents
  // and tools read, so each of them has every skill. The files stay in the
  // library's folder either way; ~/.agents/skills gets links to them.
  function skillWhereBar() {
    const bar = el("div", "lib-skillhow lib-skillwhere");
    bar.id = "lib-skillwhere";
    const where = lib.sharedSkills ? "shared" : "agents";
    bar.append(el("span", "label", t("Put skills in")), segs([["agents", t("Each agent's own folder")], ["shared", sharedDir(SHARED_DIR)]], where, (w) => {
      if (w !== where) change("skills/where", { how: w }, w === "shared" ? t("Every skill is in ~/.agents/skills now") : t("Skills go to the agents they're ticked for now"));
    }));
    bar.append(el("span", "note", where === "shared" && lib.skillRouter
      ? t("The skill router lists nothing while every skill is in ~/.agents/skills: choose each agent's own folder.")
      : where === "shared"
      ? t("Every skill on here is linked into ~/.agents/skills too: each agent that reads that folder has every skill, whatever is ticked. The files stay in the library.")
      : t("Each agent gets the skills ticked for it, in its own folder.")));
    return bar;
  }

  // Updates by themselves (0xYaCo on X): with the switch on, magpie checks
  // the skills from GitHub and git repositories as this page does and
  // fetches again each one changed there; one changed here keeps its
  // Update button (skill_autoupdate.go). The switch is under every list of
  // skills, off too (TrongChen, #8487): hidden while off, it couldn't be
  // found again once switched off.
  // the skills an update by themselves fetched again, "" for none
  function updatedSaid(res) {
    const up = res?.updated || [];
    return up.length === 1 ? t("{name} is updated", { name: up[0] }) : up.length ? t("updated: {names}", { names: up.join(", ") }) : "";
  }

  // How an agent's own skill by a library skill's name is settled, kept
  // (#9872, IceCodeNew; skill_ownway.go): the agent's own kept, the
  // library's in its place (the agent's with the backups), or asked each
  // time, as it was before a way was chosen
  const ownWays = () => [["keep", t("Keep the agent's own")], ["library", t("Use the library's")], ["ask", t("Ask each time")]];
  // the agents' own skills that the library's is ticked for: what an
  // update meets
  const ownInWay = () => (lib.sameNameSkills || []).filter((f) => !f.same && f.given?.length);
  function waySaid(way) {
    return way === "keep" ? t("Agents keep their own skills by the library's names")
      : way === "library" ? t("Agents get the library's skills in place of their own; theirs are kept with the backups")
      : t("The Library asks about each agent's own skill by a library skill's name");
  }
  function ownWayBar(cls = "lib-skillhow lib-ownway", pick = "lib-ownwaypick") {
    const bar = el("div", cls);
    const way = lib.skillOwnWay || "ask";
    const ways = ownWays();
    const b = menuButton(ways.find(([v]) => v === way)[1], pick, () => openProtoMenu(b,
      ways.map(([v, name]) => ({ v, name, literalName: true, note: "" })), way, (v) => {
        if (v === way) return;
        // the library's put over agents' own asks first, saying whose
        if (v === "library" && ownInWay().length) askOwnWay(null, "library");
        else change("skills/own-way", { how: v }, waySaid(v));
      }, "When an agent has its own by the same name"));
    bar.append(el("span", "label", t("When an agent has its own by the same name")), b);
    return bar;
  }
  // The agents whose own skills are looked for, to list under In your
  // agents and offer to take over: every one, until the user leaves one
  // out (windy on Discord: Hermes has many skills of its own, for itself
  // only). One left out is looked through for none; what it has stays
  // where it is (Library.FoundSkip). A twin reads the same folder, so it
  // goes with its agent; one left out that isn't shown any more stays
  // left out. Only this computer's: another's are looked through there.
  function foundSkipAgents() {
    const all = twinned(shownAgents().filter((a) => a.skills), "sameSkills"), seen = new Set(), out = [];
    for (const a of all) {
      if (seen.has(a.id)) continue;
      const ids = [a.id, ...(a.twins || []).filter((id) => all.some((x) => x.id === id))];
      for (const id of ids) seen.add(id);
      out.push({ v: a.id, ids, name: ids.map(nameOf).reduce((m, x) => (x.length < m.length ? x : m)) });
    }
    return out;
  }
  function foundSkipBar() {
    const bar = el("div", "lib-skillhow lib-foundskip");
    const skip = lib.foundSkip || [], groups = foundSkipAgents();
    const out = groups.filter((g) => g.ids.some((id) => skip.includes(id)));
    const b = menuButton(out.length ? t("All but {agents}", { agents: out.map((g) => g.name).join(", ") }) : t("All agents"), "lib-foundskippick", () => openProtoMenu(b,
      groups.map((g) => ({ v: g.v, name: g.name, literalName: true, note: "" })), groups.filter((g) => !out.includes(g)).map((g) => g.v), (on) => {
        const left = groups.filter((g) => !on.includes(g.v));
        const ids = [...skip.filter((id) => !groups.some((g) => g.ids.includes(id))), ...left.flatMap((g) => g.ids)];
        change("skills/found-skip", { agents: ids }, left.length
          ? t("Skills aren't looked for in {agents} now", { agents: left.map((g) => g.name).join(", ") })
          : t("Skills are looked for in every agent now"));
      }, "Look for skills in", "", "left", false, groups.length > 9 ? "Find an agent" : ""));
    bar.append(el("span", "label", t("Look for skills in")), b);
    return bar;
  }
  // when a copy last changed, as the reader's language writes it
  function changedOn(s) {
    const d = new Date(s || "");
    return isNaN(d) ? "" : d.toLocaleString(intlLang(), { dateStyle: "medium", timeStyle: "short" });
  }
  // a copy's place, and when it last changed
  function copySrc(p, at, link, who) {
    const src = el("div", "lib-src");
    if (who) src.append(el("span", "lib-copywho", who));
    if (link) src.append(el("span", "", t("linked from")));
    src.append(pathLink(link || p));
    const when = changedOn(at);
    if (when) src.append(el("span", "lib-when", when));
    return src;
  }
  // Each skill in an agent's way, the library's and the agent's with their
  // places and times, and the three ways: the one picked is kept for every
  // one from now on, then(), if any, runs. only, a way picked from the
  // menu, is the one offered beside Cancel.
  function askOwnWay(then, only) {
    const list = ownInWay();
    const names = [...new Set(list.map((f) => f.name))];
    const agents = [...new Set(list.flatMap((f) => f.given))].map(nameOf).join(", ");
    const ed = el("div", "editor lib-editor lib-ownask lib-ownwayask");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skills), el("b", "", names.length === 1 ? t("{agents} has its own {name}", { agents, name: names[0] }) : t("{n} skills of the library's are in your agents as their own", { n: names.length })));
    ed.append(head);
    const box = el("div", "lib-owncopies");
    for (const name of names) {
      const fs = list.filter((f) => f.name === name);
      const g = el("div", "lib-owncopy");
      g.append(el("b", "", name), copySrc(fs[0].libPath, fs[0].libChanged, "", t("Library")));
      for (const f of fs) g.append(copySrc(f.path, f.changed, f.link, f.given.map(nameOf).join(", ")));
      box.append(g);
    }
    ed.append(box);
    const says = {
      keep: t("Keep the agent's own: it stays as it is and isn't given the library's. It's listed under In your agents, marked when the library's is newer."),
      library: t("Use the library's: the agent's own is moved to magpie's backups, where you can get it back, and the library's goes in its place, at each update too."),
      ask: t("Ask each time: the Library asks about each one."),
    };
    for (const [v] of ownWays()) if (!only || v === only) ed.append(el("p", "lib-confirm", says[v]));
    const bar = el("div", "bar");
    const pick = (v) => async () => {
      if (!(await change("skills/own-way", { how: v }, then ? "" : waySaid(v)))) return;
      closeLibModal(true);
      if (then) await then();
    };
    bar.append(el("span", "grow"));
    let safe;
    if (only) {
      safe = button(t("Cancel"), "", () => closeLibModal(true));
      bar.append(safe, button(ownWays().find(([v]) => v === only)[1], "primary", pick(only)));
    } else {
      // the safe one first in reach: nothing the user made moves
      const [keep, use, ask] = ownWays().map(([v, name]) => button(name, v === "keep" ? "primary" : "", pick(v)));
      bar.append(ask, use, keep);
      safe = keep;
    }
    ed.append(bar);
    modal = { save: () => safe.click() };
    openLib(ed);
  }

  function skillAutoPart() {
    const list = el("div", "list lib-list lib-hublist lib-skillauto");
    const row = el("div", "row lib-row lib-hub");
    const who = el("div", "who");
    who.append(el("div", "name", t("Update by themselves")));
    who.append(el("div", "sub wraps", t("Fetch skills from GitHub and git again when they change there. One you changed here stays as it is.")));
    // switched on, it looks at once: what that updated is said first
    const auto = (on) => change("skills/auto-update", { on }, on ? (res) => [updatedSaid(res), t("Skills update by themselves now")].filter(Boolean).join(" · ") : t("Skills wait for you to update them now"));
    // the first time on, with agents' own skills in the library's way,
    // the user says how they're settled, then it's on (#9872)
    row.append(glyph(GLYPH.down), who, toggle(!!lib.autoUpdateSkills, t("Update by themselves"), (on) =>
      on && !lib.skillOwnWay && skillAgents().length && ownInWay().length ? askOwnWay(() => auto(true)) : auto(on)));
    list.append(row);
    return [list];
  }

  // The skill router: each agent is given one skill, magpie-skills or the
  // name the user gave it under Advanced (qingnianxiaozhe on X), whose
  // SKILL.md lists the skills ticked for it, in place of a link of each;
  // the agent reads one's SKILL.md when a task fits it (skill_router.go).
  // A skill kept direct, or one only for the user to type, keeps its link.
  // Skills that turned up in the agents since the user brought theirs in
  // (qingnianxiaozhe on X: installed with npx skills, a company CLI or an
  // agent's skill-creator): one line, over the install card, to take them
  // over in a click or leave them where they are (skill_takeover.go).
  // Taken over, each stays with the agents that had it (jasonidae on X:
  // it went to the agents most skills are ticked for, "提升到全局"); its
  // row's chips and All give it to more.
  function newFoundPart() {
    const names = lib.newFoundSkills || [];
    if (lib.partial || !names.length || !lib.skills.length || agentless()) return [];
    const list = el("div", "list lib-list lib-newfound");
    const row = el("div", "row lib-row lib-newfound-row");
    const who = el("div", "who");
    const n = names.length;
    const title = n === 1 ? t("New skill in your agents") : t("{n} new skills in your agents", { n });
    const nm = el("div", "name", title);
    // said before Take over when one of them warns (Hexguu on X)
    withCheck((c) => c.found.anyTag(names, lib, nm, (hit) => openFoundCheck(title, (lib.foundSkills || []).filter((f) => hit.includes(f.name)).map(foundCheck))));
    who.append(nm);
    const sub = el("div", "sub", names.join(", "));
    sub.title = names.join("\n");
    who.append(sub);
    const leave = button(t("Not now"), "lib-updall lib-leavefound", () => change("skills/leave-found", { names }, ""));
    leave.title = t("Leave them where they are; they stay under In your agents");
    const take = button(t("Take over"), "action lib-updall lib-takeover", async (e, b) => {
      b.classList.add("busy");
      b.textContent = t("Taking over…");
      await takeOverFound(names);
      b.classList.remove("busy");
      b.textContent = t("Take over");
    });
    take.title = t("Move them into the library, for the agents that have them");
    if (lib.skillRouter && lib.takeOverDirect) take.title += " " + t("They skip the skill router, as most of yours do.");
    row.append(glyph(GLYPH.skill), who, leave, take);
    list.append(row);
    return [list];
  }

  function skillRouterPart() {
    const name = lib.skillRouterName || "magpie-skills";
    const list = el("div", "list lib-list lib-hublist lib-skillrouter");
    const row = el("div", "row lib-row lib-hub");
    const who = el("div", "who");
    who.append(el("div", "name", t("Skill router")));
    who.append(el("div", "sub wraps", lib.skillRouter
      ? t("Each agent is given one skill, {name}, that lists its skills. It reads a skill when a task fits it, so its prompt carries one description instead of every skill's. Restart an agent for it to read the change.", { name })
      : t("Give each agent one skill, {name}, that lists its skills, in place of each one: its prompt carries one description instead of every skill's.", { name })));
    // it lists the library's skills only: with none, say what brings them
    if (!lib.skills.length) who.append(el("div", "sub wraps lib-skillrouter-empty", t("It lists the library's skills. Import the agents' own skills, under In your agents, for it to list them.")));
    // the Skills tab's star, not a skill's page: the row is the tab's
    // switch, not one more skill (the owner, 11-23)
    row.append(glyph(GLYPH.skills), who, toggle(!!lib.skillRouter, t("Skill router"), (on) =>
      change("skills/router", { on }, on
        ? t("The agents are given {name} in place of their skills — restart them to use it", { name })
        : t("The agents are given each skill again — restart them to use it"))));
    list.append(row);
    const out = [list];
    if (!lib.skillRouter) return out;
    const names = (why) => skillAgents().filter((a) => !a.gone && a.skillRouter === why).map((a) => a.name).join(", ");
    const why = [
      ["copies", "{agents} gets copies of its skills, so it keeps each skill of its own."],
      ["liveagent", "{agents} uses only the skills picked in its own list, so it keeps each skill of its own."],
      ["shared", "{agents} reads ~/.agents/skills, which other agents read too, so it keeps each skill of its own."],
      ["taken", "A skill in the library is called {name}, so {agents} keeps each skill of its own: give that skill or the router another name for the router to be used."],
      ["own", "{agents} has a skill called {name} of its own, which magpie leaves as it is, so it keeps each skill of its own: give the router another name under Advanced for it to be used."],
      ["none", "No skill of the library's is listed for {agents}: tick one for it, or list one kept out of the router."],
    ];
    for (const [k, text] of why) {
      const n = names(k);
      if (n) {
        const p = el("p", "lib-aside lib-hub-why", t(text, { agents: n, name }));
        p.dataset.why = k;
        out.push(p);
      }
    }
    // skills in an agent's own folder that the library doesn't have are not
    // listed, so each stays in its prompt
    const mine = skillAgents().filter((a) => !a.gone && (a.skillRouter === "on" || a.skillRouter === "none")
      && lib.foundSkills.some((f) => !f.manual && f.agents.includes(a.id))).map((a) => a.name).join(", ");
    if (mine) {
      const p = el("p", "lib-aside lib-hub-why", t("{agents} has skills of its own that aren't in the library, so the router doesn't list them: bring them in under In your agents.", { agents: mine }));
      p.dataset.why = "found";
      out.push(p);
    }
    // the router's description, in the agent's prompt, has room for so
    // many names; the rest are only in the list it opens (niuniu_8964 on X)
    const unnamed = new Map();
    for (const a of skillAgents()) {
      if (!a.gone && a.skillRouter === "on" && a.routerUnnamed > 0) unnamed.set(a.routerUnnamed, [...(unnamed.get(a.routerUnnamed) || []), a.name]);
    }
    for (const [n, who] of unnamed) {
      const agents = who.join(", ");
      const p = el("p", "lib-aside lib-hub-why", n === 1
        ? t("{agents} sees 1 of the router's skills only once it opens the router: its description has no room to name it.", { agents })
        : t("{agents} sees {n} of the router's skills only once it opens the router: its description has no room to name them.", { n, agents }));
      p.dataset.why = "unnamed";
      out.push(p);
    }
    return out;
  }

  // An agent's way in the sheet, with why it gets copies when it didn't
  // ask for them (copyWhy, 4kT1FohCTP97031 on X: Claude Desktop's
  // copies-only row said no more than that)
  const COPY_WHY = {
    desktop: "Only ever takes copies: Cowork skips a linked skill",
    liveagent: "Only ever takes copies: LiveAgent refuses a linked skill",
    wsl: "Only ever takes copies: its skills folder is on a Windows drive, where WSL can't link",
    junction: "Only ever takes copies: on Windows it skips a linked skill",
    links: "Only ever takes copies: it won't read a linked skill",
  };
  function howLine(a) {
    if (a.copyWhy === "shared") return t("Gets copies: it reads the same folder as {agents}, which gets copies", { agents: (a.copyWith || []).join(", ") });
    if (a.mustCopy) return t(COPY_WHY[a.copyWhy] || "Only ever takes copies");
    return a.how === "copy" ? t("Gets copies") : t("Gets links");
  }

  function openSkillHow() {
    const ed = el("div", "editor lib-editor lib-byagent-sheet lib-howsheet");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skill), el("b", "", t("How each agent gets its skills")));
    ed.append(head);
    ed.append(el("p", "lib-confirm", lib.copySkills
      ? t("An agent can have its own way; the others get copies, as the library gives them.")
      : t("An agent can have its own way; the others get links, as the library gives them.")));
    const list = el("div", "list lib-list lib-byagent-list");
    let busy = false;
    const draw = () => list.replaceChildren(...lib.agents.filter((a) => a.skills && !a.gone && !a.elsewhere && (!isHidden(a) || a.howOwn)).map((a) => {
      const row = el("div", "row lib-row lib-byagent-row lib-how-row");
      row.dataset.agent = a.id;
      const who = el("div", "who");
      who.append(el("div", "name", a.name), el("div", "sub", howLine(a)));
      row.append(agentIcon(a.icon), who);
      if (!a.mustCopy) {
        row.append(segs([["", t("Library's way")], ["link", t("Links")], ["copy", t("Copies")]], a.howOwn ? a.how : "", async (h) => {
          if (busy) return;
          busy = true;
          try {
            const v = await api("library/skills/how", { agent: a.id, how: h });
            take(v);
            const now = agentOf(a.id);
            report(v.result, now?.how === "copy" ? t("{agent} gets copies of its skills now", { agent: a.name }) : t("{agent} gets links to its skills now", { agent: a.name }));
            render();
          } catch (e) {
            status(e.message, "err", 6000);
          }
          busy = false;
          if (list.isConnected) { draw(); markModalSaved(); }
        }));
      }
      return row;
    }));
    draw();
    ed.append(list);
    const bar = el("div", "bar");
    const done = button(t("Done"), "primary", closeLibModal);
    bar.append(el("span", "grow"), done);
    ed.append(bar);
    modal = { save: () => done.click() };
    openLib(ed);
  }

  // Every skill, or every server (#1027), on or off for every agent shown
  // at once; an agent not shown keeps what it has, and a server goes only
  // to the agents that can reach it, as its All chip gives it.
  function everyButtons(kind, all) {
    const ids = all.map((a) => a.id), n = all.length, skills = kind === "skills";
    const items = skills ? lib.skills : lib.servers;
    const can = (x, a) => skills || reaches(x)(a);
    const on = button(t("Turn all on"), "action lib-updall lib-everyon", () => everyOf(kind, ids, true));
    on.title = skills ? t("Give every skill to all {n} agents that can take skills", { n }) : t("Give every server to all {n} agents, each the ones it can reach", { n });
    on.disabled = items.every((x) => all.every((a) => !can(x, a) || x.agents?.includes(a.id)));
    const off = button(t("Turn all off"), "action lib-updall lib-everyoff", () => confirmEveryOff(kind, ids));
    off.title = skills ? t("Take every skill from all {n} agents", { n }) : t("Take every server from all {n} agents", { n });
    off.disabled = !items.some((x) => ids.some((id) => x.agents?.includes(id)));
    return [on, off];
  }

  function confirmEveryOff(kind, ids) {
    const skills = kind === "skills", n = (skills ? lib.skills : lib.servers).length, agents = ids.map(nameOf).join(", ");
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(skills ? GLYPH.skill : GLYPH.cmd), el("b", "", skills ? t("Turn off all {n} skills?", { n }) : t("Turn off all {n} servers?", { n })));
    ed.append(head);
    ed.append(el("p", "lib-confirm", skills
      ? t("Every skill is taken out of {agents}. They stay in the library, to turn on again.", { agents })
      : t("Every server is taken out of {agents}. They stay in the library, to turn on again.", { agents })));
    const bar = el("div", "bar");
    const go = button(t("Turn all off"), "primary danger-fill", async () => { go.disabled = true; if (await everyOf(kind, ids, false)) closeLibModal(true); else go.disabled = false; });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  async function everyOf(kind, ids, on) {
    try {
      const v = await api("library/" + kind + "/agents-all", { agents: ids, on });
      take(v);
      const m = ids.length;
      if (kind === "skills") {
        const n = lib.skills.length;
        report(v.result, on ? t("{n} skills are on for all {m} agents", { n, m }) : t("{n} skills are off for all {m} agents", { n, m }));
      } else {
        const n = lib.servers.length;
        report(v.result, on ? t("{n} servers are on for all {m} agents", { n, m }) : t("{n} servers are off for all {m} agents", { n, m }));
      }
      render();
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      return false;
    }
  }

  // One agent's skills, servers or subagents on or off at once (#475;
  // subagents, chenxiang on Discord), rather than a chip on every row: the
  // agents that can take them, each with how many it has, a button that
  // gives it every one it can take and one that takes every one from it. Every other agent keeps what it has. An agent hidden
  // on the Agents page (#71) has no chips, so it's listed here while it has
  // any, to take them out of it; it isn't given more.
  function byAgentButton(kind) {
    const b = button(t("By agent"), "action lib-updall lib-byagent", () => openByAgent(kind));
    b.title = kind === "skills" ? t("Turn every skill on or off for one agent") : kind === "subagents" ? t("Turn every subagent on or off for one agent") : t("Turn every server on or off for one agent");
    return b;
  }

  // Skills by project (Kxsg79bEYFP4 on X), beside By agent: each project
  // with the skills it has of its own and its card's Skills menu, which
  // puts several in at once. The project's card under the list has each
  // one's agents.
  function byProjectButton() {
    const b = button(t("By project"), "action lib-updall lib-byproject", () => openByProject());
    b.title = t("Pick the skills each project gets");
    return b;
  }

  // a sheet of rows, each with a menu of its own to pick in
  function pickSheet(cls, mark, title, rows, line) {
    const ed = el("div", "editor lib-editor lib-byagent-sheet " + cls);
    const head = el("div", "ehead");
    head.append(glyph(mark), el("b", "", title));
    ed.append(head);
    const list = el("div", "list lib-list lib-byagent-list");
    function draw() { if (ed.isConnected || !list.childElementCount) list.replaceChildren(...rows().map((x) => line(x, draw))); }
    draw();
    ed.append(list);
    const bar = el("div", "bar");
    const done = button(t("Done"), "primary", closeLibModal);
    bar.append(el("span", "grow"), done);
    ed.append(bar);
    modal = { save: () => done.click() };
    openLib(ed);
  }

  function openByProject() {
    pickSheet("lib-byproject-sheet", GLYPH.folder, t("Skills by project"), () => lib.projects || [], (p, draw) => {
      const row = el("div", "row lib-row lib-byagent-row lib-byproject-row");
      row.dataset.dir = p.dir;
      const who = el("div", "who");
      const name = el("div", "name", p.name);
      if (p.missing) name.append(tag(t("Folder is gone"), "warn"));
      const names = Object.keys(p.skills || {}).sort();
      const sub = el("div", "sub", names.length ? names.join(", ") : t("No skills yet"));
      sub.title = names.length ? names.join(", ") : tilde(p.dir);
      who.append(name, sub);
      row.append(glyph(GLYPH.folder), who, projectSkillsPick(p, projectAgents(), draw));
      return row;
    });
  }

  // kept: agents listed when the sheet opened, which stay listed in it once
  // a hidden one has nothing left
  function byAgentRows(kind, kept) {
    const subs = kind === "subagents";
    const items = kind === "skills" ? lib.skills : subs ? lib.subagents || [] : lib.servers;
    const can = kind === "skills" ? () => true : subs ? (x, a) => !subagentBlocked(a) : (s, a) => reaches(s)(a);
    const takes = (a) => kind === "skills" ? a.skills : subs ? subagentAgentOf(a.id) : a.mcp;
    // in gateway mode this computer's agents aren't shown (shownAgents),
    // here neither
    // twins, which read one skills folder or MCP file, are one row: an
    // item is theirs when the file has it, given to either
    const listed = lib.agents.filter((a) => takes(a) && (!gatewayPage() || a.remote));
    return (kind === "skills" ? twinRows(listed, "sameSkills") : subs ? listed : twinRows(listed, "sameMCP")).map((a) => {
      const ms = a.all || [a], on = (x) => ms.some((m) => x.agents?.includes(m.id));
      const has = items.filter(on).length;
      const missing = items.filter((x) => ms.some((m) => can(x, m) && !x.agents?.includes(m.id))).length;
      return { a, has, missing, hidden: ms.every(isHidden), gone: !!a.gone };
    }).filter((r) => !r.hidden && !r.gone || r.has || membersOf(r.a).some((id) => kept?.has(id)));
  }

  function openByAgent(kind) {
    const skills = kind === "skills", subs = kind === "subagents", items = () => skills ? lib.skills : subs ? lib.subagents || [] : lib.servers;
    const ed = el("div", "editor lib-editor lib-byagent-sheet");
    const head = el("div", "ehead");
    head.append(glyph(skills ? GLYPH.skill : subs ? GLYPH.subagent : GLYPH.cmd), el("b", "", skills ? t("Skills by agent") : subs ? t("Subagents by agent") : t("MCP servers by agent")));
    ed.append(head);
    ed.append(el("p", "lib-confirm", skills
      ? t("Every skill on or off for one agent; the others keep theirs. Turned off, they stay in the library.")
      : subs ? t("Every subagent on or off for one agent; the others keep theirs. Turned off, they stay in the library.")
      : t("Every server on or off for one agent; the others keep theirs. Turned off, they stay in the library.")));
    const list = el("div", "list lib-list lib-byagent-list");
    let busy = false;
    const listed = new Set(byAgentRows(kind).flatMap((r) => membersOf(r.a)));
    // the agents not chosen on the Agents page that have none: one row
    const draw = () => {
      const [near, far] = splitChosen(byAgentRows(kind, listed), "byagent", (r) => r.has, (r) => r.a);
      list.replaceChildren(...near.map(({ a, has, missing, hidden: shy, gone }) => agentLine(a, has, missing, shy, gone)),
        ...(far.length ? [foldedRow(far.map((r) => r.a), () => { opened.add("byagent"); draw(); }, t("Not set up"))] : []));
    };
    const agentLine = (a, has, missing, shy, gone) => {
      const row = el("div", "row lib-row lib-byagent-row");
      row.dataset.agent = a.id;
      if (a.members) row.dataset.members = a.members.join("\t");
      const who = el("div", "who");
      const name = rowName(a);
      // one gone from this computer is listed while it has some, for them
      // to be taken out, as one hidden is
      const hidden = shy || gone;
      if (gone) name.append(tag(t("Not installed here"), "", t("Not installed here: it isn't given anything new, and what it has can be taken out here")));
      else if (hidden) name.append(tag(t("Hidden"), "", t("Hidden on the Agents page: it isn't given anything new, and what it has can be taken out here")));
      who.append(name, el("div", "sub", skills ? t("{n} of {m} skills", { n: has, m: items().length }) : subs ? t("{n} of {m} subagents", { n: has, m: items().length }) : t("{n} of {m} servers", { n: has, m: items().length })));
      const on = button(t("Turn all on"), "action lib-updall lib-agenton", (e, b) => everyFor(a, true, b));
      on.disabled = busy || hidden || !missing;
      const off = button(t("Turn all off"), "action lib-updall lib-agentoff", (e, b) => everyFor(a, false, b));
      off.disabled = busy || !has;
      on.title = skills ? t("Give {agent} every skill", { agent: a.name }) : subs ? t("Give {agent} every subagent", { agent: a.name }) : t("Give {agent} every server it can reach", { agent: a.name });
      off.title = skills ? t("Take every skill from {agent}", { agent: a.name }) : subs ? t("Take every subagent from {agent}", { agent: a.name }) : t("Take every server from {agent}", { agent: a.name });
      row.append(agentIcon(a.icon), who, on, off);
      // one on another computer (remote_agents.go) is listed until it
      // hasn't connected for a month; Remove takes it off now, its
      // servers with it (五斤二十一 on Discord: a client that tried every
      // agent's address left a chip of each)
      if (a.remote && kind === "servers") {
        const rm = button(t("Remove"), "action danger lib-updall lib-remoteoff", (e, b) => forgetRemote(a, b));
        rm.disabled = busy;
        rm.title = t("Take {agent} off the list until it connects again", { agent: a.name });
        row.append(rm);
      }
      return row;
    };
    async function forgetRemote(a, b) {
      busy = true;
      for (const x of list.querySelectorAll("button")) x.disabled = true;
      b.classList.add("busy");
      try {
        take(await api("library/servers/forget-remote", { agent: a.id }));
        status(t("{name} removed", { name: a.name }), "ok");
        render();
      } catch (e) {
        status(e.message, "err", 6000);
      }
      busy = false;
      if (list.isConnected) draw();
    }
    // what each button wrote is what the list then shows; the page under
    // it is drawn again too, its chips with it
    async function everyFor(a, on, b) {
      busy = true;
      for (const x of list.querySelectorAll("button")) x.disabled = true;
      b.classList.add("busy");
      try {
        const ids = membersOf(a);
        const v = await api("library/" + kind + "/agents-all", { agents: ids, on });
        take(v);
        const n = items().filter((x) => ids.some((id) => x.agents?.includes(id))).length;
        report(v.result, skills
          ? (on ? t(n === 1 ? "1 skill is on for {agent}" : "{n} skills are on for {agent}", { n, agent: a.name }) : t("Every skill is off for {agent}", { agent: a.name }))
          : subs ? (on ? t(n === 1 ? "1 subagent is on for {agent}" : "{count} subagents are on for {agent}", { count: n, agent: a.name }) : t("Every subagent is off for {agent}", { agent: a.name }))
          : (on ? t(n === 1 ? "1 server is on for {agent}" : "{n} servers are on for {agent}", { n, agent: a.name }) : t("Every server is off for {agent}", { agent: a.name })));
        render();
      } catch (e) {
        status(e.message, "err", 6000);
      }
      busy = false;
      if (list.isConnected) draw();
    }
    draw();
    ed.append(list);
    const bar = el("div", "bar");
    const done = button(t("Done"), "primary", closeLibModal);
    bar.append(el("span", "grow"), done);
    ed.append(bar);
    modal = { save: () => done.click() };
    openLib(ed);
  }

  // Every skill out of the library at once (#449), each as a row's Remove
  // takes it: out of every agent and project, its folder moved to magpie's
  // backups, or for one linked from a folder of the user's only the link
  // taken away. Every server likewise (#1027): out of every agent and
  // project magpie gave it to, its sign-in forgotten; the agents' servers
  // of their own stay. It asks first, in the page, saying who loses what.
  function removeEveryButton(kind) {
    const skills = kind === "skills", hooks = kind === "hooks", subs = kind === "subagents";
    const b = button(t("Remove all"), "action danger lib-updall lib-everyrm", () => skills ? confirmRemoveEverySkill() : hooks ? confirmRemoveEveryHook() : subs ? confirmRemoveEverySubagent() : confirmRemoveEveryServer());
    b.title = skills ? t("Take all {n} skills out of the library", { n: lib.skills.length })
      : hooks ? t("Take all {n} hooks out of the library", { n: (lib.hooks || []).length })
      : subs ? t("Take all {count} subagents out of the library", { count: (lib.subagents || []).length })
      : t("Take all {n} servers out of the library", { n: lib.servers.length });
    return b;
  }

  // What a sheet removing skills says, and below it a box keeping their
  // folders in magpie's backups: ticked, as every removal did before;
  // unticked, the folders are deleted (Eternalfate__ on X: a skill removed
  // is to be gone, not kept somewhere on disk). say(keep) gives the lines,
  // as many either way, said again as the box changes. The reader's last
  // choice is the next sheet's. With nothing of magpie's to keep (a skill
  // linked from a folder of the reader's, only unlinked) there's no box.
  // Answers whether to keep, for the sheet's Remove to ask.
  function keepLines(ed, say, box) {
    let keep = true;
    try { keep = localStorage.getItem("magpie.libSkillBackup") !== "off"; } catch {}
    if (!box) keep = true;
    const ps = say(keep).filter(Boolean).map((l) => ed.appendChild(el("p", "lib-confirm", l)));
    if (!box) return () => true;
    const lab = el("label", "tick lib-keepbox");
    const c = el("input");
    c.type = "checkbox";
    c.checked = keep;
    c.onchange = () => {
      keep = c.checked;
      try { localStorage.setItem("magpie.libSkillBackup", keep ? "on" : "off"); } catch {}
      say(keep).filter(Boolean).forEach((l, i) => { if (ps[i]) ps[i].textContent = l; });
    };
    lab.append(c, el("span", "", t("Keep a copy in magpie's backups")));
    ed.append(lab);
    return () => keep;
  }

  // the sheet asking first: its head and what it says, then Remove all n,
  // or Remove n when they are the ones picked (some); skills' sheets give
  // say and box, for keepLines
  function confirmRemoveEvery(kind, names, title, lines, some, say, box) {
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", title));
    ed.append(head);
    for (const l of lines) if (l) ed.append(el("p", "lib-confirm", l));
    const keep = say ? keepLines(ed, say, box) : () => true;
    const bar = el("div", "bar");
    const label = !some ? t("Remove all {n}", { n: names.length }) : names.length === 1 ? t("Remove") : t("Remove {n}", { n: names.length });
    const go = button(label, "primary danger-fill", async () => { go.disabled = true; if (await removeEvery(kind, names, some, !keep())) closeLibModal(true); else go.disabled = false; });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click(), dirty: () => false }; // the keep box is a choice, not an edit to lose
    openLib(ed);
  }
  const takenFrom = (items) => {
    const agents = [...new Set(items.flatMap((s) => s.agents || []))];
    return agents.length
      ? t("They are taken out of the library and out of {agents}.", { agents: agents.map(nameOf).join(", ") })
      : t("They are taken out of the library; no agent has any of them.");
  };

  // a group's or a part's trash: its skills (those the filter shows) go as
  // Select's Remove… takes them, the sheet naming the group and how many
  function removeGroupButton(skills, group) {
    const rm = button("", "lib-icon danger lib-grouprm", () => confirmRemoveEverySkill(skills.map((s) => skillNamed(s.name) || s), group));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove the skills in {group}", { group });
    return rm;
  }

  // every skill, or those picked (#1852), or a group's (group names it)
  function confirmRemoveEverySkill(some, group) {
    const skills = (some || lib.skills).slice(), names = skills.map((s) => s.name), n = names.length;
    // brought in from the agents: they go back to them (putBack), nothing
    // of theirs kept or deleted, so they count for neither, nor the tick
    const back = skills.filter((s) => s.back?.length).length;
    const linked = skills.filter((s) => s.kind === "folder" && !s.back?.length).length, kept = n - linked - back;
    const projects = (lib.projects || []).filter((p) => names.some((x) => p.skills?.[x]?.length)).length;
    const where = (keep) => {
      const w = [];
      if (back) w.push(t("{n} go back to the agents they were brought in from, as they were.", { n: back }));
      if (kept) w.push(keep ? t("{n} folders are moved to magpie's backups (Backups, at the top of the Library), not deleted.", { n: kept })
        : t("{n} folders are deleted, with no copy kept.", { n: kept }));
      if (linked) w.push(t("{n} linked from folders of your own are only unlinked: those folders stay where they are.", { n: linked }));
      return [w.join(" ")];
    };
    const title = !some ? t("Remove all {n} skills?", { n })
      : group ? (n === 1 ? t("Remove the 1 skill in {group}?", { group }) : t("Remove the {n} skills in {group}?", { n, group }))
      : n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {n} skills?", { n });
    confirmRemoveEvery("skills", names, title, [
      takenFrom(skills),
      projects && t("The skills magpie placed in {n} projects are taken away too.", { n: projects }),
    ], !!some, where, kept > 0);
  }

  function confirmRemoveEveryServer(some) {
    const servers = (some || lib.servers).slice(), names = servers.map((s) => s.name), n = names.length;
    const projects = (lib.projects || []).filter((p) => names.some((x) => p.servers?.[x]?.length)).length;
    const signed = servers.filter((s) => s.signIn?.signedIn).length;
    confirmRemoveEvery("servers", names, !some ? t("Remove all {n} servers?", { n }) : n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {n} servers?", { n }), [
      takenFrom(servers),
      projects && t("The servers magpie placed in {n} projects are taken away too.", { n: projects }),
      signed && t("magpie's sign-in to {n} of them is forgotten too.", { n: signed }),
      t("Servers your agents have that aren't in the library stay as they are."),
    ], !!some);
  }

  // Those picked (some, #1852): the ones taken out leave the list and the
  // picks; one that couldn't be stays picked and says why on its row, and
  // only those gone are counted as removed. Nothing removed at all (the
  // change refused) leaves every one picked, the sheet open with why.
  async function removeEvery(kind, names, some, noBackup) {
    const what = (p) => p.what.replace(/^(skill|mcp|hook|subagent):/, "");
    try {
      const v = await api("library/" + kind + "/remove-all", noBackup ? { names, noBackup } : { names });
      take(v);
      const res = v.result || {}, no = res.unremoved || [];
      if (some) {
        pickErrs.clear();
        for (const p of no) pickErrs.set(what(p), p.error);
        const gone = names.filter((x) => !pickErrs.has(x));
        for (const x of gone) picked.delete(x);
        const done = gone.length === 1 ? t("{name} removed", { name: gone[0] })
          : kind === "skills" ? t("{n} skills removed", { n: gone.length }) : kind === "hooks" ? t("{n} hooks removed", { n: gone.length }) : kind === "subagents" ? t("{count} subagents removed", { count: gone.length }) : t("{n} servers removed", { n: gone.length });
        if (no.length) status((gone.length ? done + " · " : "") + t("{name} wasn't removed: {error}", { name: what(no[0]), error: no[0].error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 10000);
        else report(res, done);
        render();
        return true;
      }
      if (no.length) {
        const p = no[0];
        status(t("{name} wasn't removed: {error}", { name: what(p), error: p.error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 8000);
      } else report(res, kind === "skills" ? t("{n} skills removed", { n: names.length }) : kind === "hooks" ? t("{n} hooks removed", { n: names.length }) : kind === "subagents" ? t("{count} subagents removed", { count: names.length }) : t("{n} servers removed", { n: names.length }));
      render();
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      // none went: every one stays picked, and one alone says why on its
      // row too (the change names only the first reason of several)
      if (some) {
        pickErrs.clear();
        if (names.length === 1) pickErrs.set(names[0], e.message);
        render();
      }
      return false;
    }
  }

  // Which skills GitHub changed since they were installed: each row says,
  // and the heading offers to update just those.
  // quiet is the page's own check as it opens the skills: it says only
  // what there is to update or add, and nothing when there is nothing.
  async function checkSkills(quiet) {
    if (checking) return;
    checking = true;
    render();
    try {
      take(await api("library/skills/check", {}));
      // with Update by themselves on, the check updated what it found
      let updated = updatedSaid(lib.result);
      const got = lib.skills.filter((s) => s.check);
      // but for one with new warnings, said once by name, not counted too
      const left = lib.result?.warned || [];
      if (left.length) updated = [updated, (await loadCheck())?.heldSaid(left)].filter(Boolean).join(" · ");
      const n = got.filter((s) => s.check.status === "update" && !isGone(s) && !left.some((h) => h.name === s.name)).length;
      const unknown = got.filter((s) => s.check.status === "unknown");
      const gone = lib.skills.filter(isGone).map((s) => s.name);
      let msg = n ? (n === 1 ? t("1 skill has an update") : t("{n} skills have updates", { n })) : gone.length ? "" : t("Every skill is up to date");
      if (updated) msg = updated + (msg ? " · " + msg : "");
      if (gone.length) msg += (msg ? " · " : "") + goneSaid(gone);
      const more = lib.newSkills?.length || 0;
      if (more) msg += " · " + (more === 1 ? t("1 more skill in their repositories") : t("{n} more skills in their repositories", { n: more }));
      if (quiet) {
        const said = [];
        if (updated) said.push(updated);
        if (n) said.push(n === 1 ? t("1 skill has an update") : t("{n} skills have updates", { n }));
        if (gone.length) said.push(goneSaid(gone));
        if (more) said.push(more === 1 ? t("1 more skill in their repositories") : t("{n} more skills in their repositories", { n: more }));
        if (said.length) status(said.join(" · "), left.length ? "warn" : "ok", left.length ? 10000 : undefined);
      } else if (unknown.length) {
        msg += " · " + t("{n} couldn't be checked: {error}", { n: unknown.length, error: checkError(unknown[0].check) });
        status(msg, "warn", 8000);
      } else status(msg, gone.length || left.length ? "warn" : "ok", gone.length || left.length ? 10000 : undefined);
    } catch (e) {
      if (!quiet) status(e.message, "err", 6000);
    }
    checking = false;
    // drawn after the await, a page that can't be drawn says why, as one
    // loaded does, not left blank without a word (#1217)
    try { render(); } catch (e) { status(e.message, "err"); }
  }

  // Group again: each repository the library has skills from is fetched,
  // and the skills it has that weren't grouped with it join it
  async function regroupSkills() {
    if (regrouping) return;
    regrouping = true;
    render();
    try {
      const v = await api("library/skills/regroup", {});
      const n = v.regrouped || 0;
      take(v);
      status(n ? (n === 1 ? t("1 more skill grouped with its repository") : t("{n} more skills grouped with their repositories", { n }))
        : t("No more skills to group with their repositories"), "ok");
    } catch (e) {
      status(e.message, "err", 6000);
    }
    regrouping = false;
    try { render(); } catch (e) { status(e.message, "err"); }
  }

  // why a skill couldn't be checked: GitHub's rate limit used up said in
  // the page's words, with when it lifts and how a token raises it
  function checkError(c) {
    const l = c.limited;
    if (!l) return t(c.error);
    const d = l.until ? new Date(l.until) : null;
    const time = d && !isNaN(d) ? d.toLocaleTimeString(intlLang(), { hour: "2-digit", minute: "2-digit" }) : "";
    if (l.token) return time ? t("GitHub's rate limit for your GitHub token is used up until {time}", { time })
      : t("GitHub's rate limit for your GitHub token is used up for now");
    return time ? t("GitHub allows 60 requests an hour without a token, used up until {time}. Add a GitHub token in Settings › Network and sharing to raise it to 5,000.", { time })
      : t("GitHub allows 60 requests an hour without a token, used up for now. Add a GitHub token in Settings › Network and sharing to raise it to 5,000.");
  }

  // what a check found of a skill, for a tooltip: the last commit to it
  function checkLine(c) {
    const when = c.date ? new Date(c.date).toLocaleDateString(intlLang()) : "";
    return [c.message, [when, c.commit?.slice(0, 7)].filter(Boolean).join(" · ")].filter(Boolean).join("\n");
  }

  // Claude Code's skills are OpenCode's and Crush's too: a chip for one of
  // those says so while it has none of its own.
  // the agents that have a skill kept in ~/.agents/skills whatever is
  // ticked: they read that folder themselves (#595)
  function alwaysFor(s) {
    return (a) => s.always?.includes(a.id) ? t("{agent} reads ~/.agents/skills itself, where this skill is kept — it has it whatever is ticked here", { agent: a.name }) : "";
  }

  function viaFor(s) {
    return (a) => {
      const also = lib.agents.find((x) => x.id === a.id)?.skillsAlso || [];
      const other = also.find((id) => s.agents.includes(id));
      return other ? nameOf(other) : "";
    };
  }

  // A skill of the user's own: a name and a description make its SKILL.md
  // in the library's folder (josephBenchap on X); it opens in the reader,
  // whose path opens it in their editor.
  function newSkill() {
    const all = skillAgents();
    const d = { name: "", description: "", agents: chosenOf(all).map((a) => a.id) };
    const ed = el("div", "editor lib-editor lib-newskill");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skill), el("b", "", t("New skill")));
    ed.append(head);
    const err = el("div", "editor-error");
    const name = field2("", t("e.g. my-skill"), (v) => { d.name = v.trim(); });
    name.classList.add("mono");
    ed.append(...field(t("Name"), name, t("Letters, digits, - and _ — what the agents call it")));
    const desc = el("textarea", "lib-text small lib-newskilldesc");
    desc.placeholder = t("e.g. Writes release notes. Use when asked for a changelog.");
    desc.spellcheck = false;
    desc.rows = 2;
    desc.maxLength = 1024;
    desc.oninput = () => { d.description = desc.value; };
    desc.onkeydown = (e) => { e.stopPropagation(); if (e.isComposing || e.keyCode === 229) return; if (e.key === "Escape") closeLibModal(); else if (e.key === "Enter") { e.preventDefault(); modal?.save?.(); } };
    ed.append(...field(t("Description"), desc, t("What it does and when to use it: the agent reads this to decide when to load it")));
    const agentsBox = el("div");
    ed.append(...field(t("Agents"), agentsBox));
    ed.append(err);
    const drawAgents = () => agentsBox.replaceChildren(agentChips(all, d.agents, sheetPick(agentsBox, "skills", (next) => { d.agents = next; drawAgents(); }), { names: true, all: true }));
    drawAgents();
    const bar = el("div", "bar");
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const save = async () => {
      err.textContent = "";
      try {
        take(await api("library/skills/create", { name: d.name, description: d.description, agents: d.agents }));
        report(lib.result, t("{name} is in the library now", { name: d.name }));
        render();
        const made = lib.skills.find((x) => x.name === d.name);
        if (made) viewSkill(made); else closeLibModal(true);
      } catch (e) { err.textContent = e.message; }
    };
    bar.append(button(t("Create"), "primary", save));
    ed.append(bar);
    const original = JSON.stringify(d);
    modal = { save, dirty: () => JSON.stringify(d) !== original };
    openLib(ed);
    requestAnimationFrame(() => name.focus());
  }

  // An address, not words: a git address, a folder, or owner/repo.
  const isSkillAddress = (q) => /^(?:[\w+.-]+:\/\/|[\w.-]+@[\w.-]+:|~|\.{0,2}[\\/]|[a-z]:[\\/])/i.test(q) || !/\s/.test(q) && /^[\w.-]+\/[\w.-]/.test(q);
  // What the lists are asked for an address: the GitHub repository it
  // names, else nothing. A folder's path stays on this computer.
  function repoAsked(q) {
    const m = /^(?:(?:https?:\/\/)?(?:www\.)?github\.com\/)?([\w.-]+\/[\w.-]+?)(?:\.git)?(?:\/|\/(?:tree|blob)\/.*)?$/i.exec(q);
    return m && !/^\.|^github\.com\//i.test(m[1]) ? m[1] : "";
  }

  // The skills at an address: the repository or folder read, and what it
  // holds listed under Discover's search to pick from.
  async function findSkills(src) {
    if (!src || probing) return;
    // the download under the line, kept across the page's redraws; a
    // failed one says why there, with Try again (download)
    probe?.dl?.stop();
    const box = el("div", "lib-dlbox");
    probe = { source: src, box };
    const mine = () => probe?.box === box;
    probe.dl = download(box, (job) => api("library/skills/probe", { source: src, job }), (st) => {
      const was = probing;
      probing = st === "run";
      if (mine() && was !== probing) render();
    });
    const p = await probe.dl;
    if (!mine()) return; // another address, or another find
    if (!p) { probe = { source: src }; render(); return; } // the address kept, to mend
    const fresh = p.candidates.filter((c) => !c.have);
    probe = { source: src, found: p, pick: new Set((fresh.length <= 3 ? fresh : []).map((c) => c.path)), agents: chosenOf(skillAgents()).map((a) => a.id), filter: "" };
    if (!p.candidates.length) status(t("No SKILL.md found there"), "warn");
    render();
  }
  function dropProbe() {
    const was = probe;
    probe = null; // first: the stop redraws nothing
    was?.dl?.stop();
  }

  function skillPickerList(list, rows, picked, filter, drawRow, onPick) {
    list.replaceChildren();
    const groups = new Map();
    for (const row of rows) {
      const path = row.path || "";
      const dir = path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "";
      if (!groups.has(dir)) groups.set(dir, []);
      groups.get(dir).push(row);
    }
    const q = filter.toLowerCase();
    const boxes = [];
    const sync = () => {
      for (const [box, paths] of boxes) {
        const count = paths.filter((path) => picked.has(path)).length;
        box.checked = count > 0 && count === paths.length;
        box.indeterminate = count > 0 && count < paths.length;
      }
    };
    const changed = () => { sync(); onPick(); };
    for (const [dir, group] of groups) {
      const visible = group.filter((row) => !q || [row.displayName, row.name, row.description, row.path].join(" ").toLowerCase().includes(q));
      if (groups.size > 1 && visible.length) {
        const paths = visible.filter((row) => !row.have).map((row) => row.path);
        const header = el("label", "lib-pick-directory");
        const box = el("input");
        box.type = "checkbox";
        box.disabled = !paths.length;
        box.onchange = () => {
          for (const path of paths) box.checked ? picked.add(path) : picked.delete(path);
          changed();
        };
        boxes.push([box, paths]);
        header.append(box, el("span", "", dir || t("Root directory")));
        list.append(header);
      }
      for (const row of visible) {
        const key = row.key ?? row.path;
        const box = el("input");
        box.type = "checkbox";
        box.disabled = row.have;
        box.onchange = () => {
          if (box.checked) picked.add(key); else picked.delete(key);
          changed();
        };
        boxes.push([box, [key]]);
        drawRow(row, box);
      }
    }
    sync();
    return sync;
  }

  // The skills of its own repository a picked one calls (seeridia on X:
  // grill-with-docs tells the agent to call grilling and domain-modeling,
  // and alone it does nothing): named under the list, picked only when
  // the user asks. rows carry calls as the keys of the rows they call.
  function callsPick(line, rows, pick, onPick) {
    const byKey = new Map(rows.map((x) => [x.key ?? x.path, x]));
    const callers = [], want = [];
    for (const x of rows) {
      if (!pick.has(x.key ?? x.path)) continue;
      const lack = (x.calls || []).filter((k) => byKey.has(k) && !byKey.get(k).have && !pick.has(k));
      if (lack.length) callers.push(x);
      for (const k of lack) if (!want.includes(k)) want.push(k);
    }
    if (!want.length) { line.replaceChildren(); line.hidden = true; return; }
    const nm = (x) => x.displayName || x.name;
    const names = listNames(want.map((k) => nm(byKey.get(k))));
    const go = button(want.length === 1 ? t("Pick it too") : t("Pick them too"), "link", () => { for (const k of want) pick.add(k); onPick(); });
    line.replaceChildren(el("span", "", callers.length === 1 ? t("{skill} calls {names}.", { skill: nm(callers[0]), names }) : t("The skills you picked call {names}.", { names })), " ", go);
    line.hidden = false;
  }

  function probeResult(p) {
    const box = el("div", "lib-probe");
    const c = p.found.candidates;
    // skills too big to install on their own, left out of the list (#2062)
    const left = (p.found.left || []).map((x) => el("div", "lib-none lib-left", t("{name} is too big to install: {size}, over the {limit} a skill may be", { name: x.path.split("/").pop() || p.found.source, size: Math.round(x.size / 1048576) + " MB", limit: "200 MB" })));
    if (!c.length) { box.append(...(left.length ? left : [el("div", "lib-none", t("No skills there — a skill is a folder with a SKILL.md in it."))])); return box; }
    const head = el("div", "lib-probehead");
    const src = p.found.kind === "github" ? "github.com/" + p.found.source.replace(/^https?:\/\/github\.com\//, "")
      : p.found.kind === "git" ? p.found.source.replace(/^https:\/\//, "") : tilde(p.found.source);
    head.append(el("span", "note", c.length === 1 ? t("1 skill in {src}", { src }) : t("{n} skills in {src}", { n: c.length, src })));
    head.append(el("span", "grow"));
    const fresh = c.filter((x) => !x.have);
    const every = button("", "", () => {
      const allOn = fresh.every((x) => p.pick.has(x.path));
      for (const x of fresh) allOn ? p.pick.delete(x.path) : p.pick.add(x.path);
      syncBoxes();
      syncGo();
    });
    if (fresh.length > 1) head.append(every);
    const scanHint = el("div", "lib-scanpickhint-wrap");
    scanHint.hidden = true;
    box.append(head, ...left, scanHint);
    if (c.length > 8) {
      const f = el("input", "lib-filter");
      f.type = "text";
      f.dataset.lib = "filter";
      f.placeholder = t("Filter…");
      f.value = p.filter;
      f.oninput = () => { p.filter = f.value; drawList(); };
      f.onkeydown = (e) => e.stopPropagation();
      box.append(f);
    }
    const list = el("div", "lib-picks");
    let syncBoxes, scanGen = 0;
    const drawList = () => {
      const scans = [];
      syncBoxes = skillPickerList(list, c, p.pick, p.filter, (x, cb) => {
        const r = el("label", "lib-pick" + (x.have ? " dim" : ""));
        const w = el("span", "who");
        const name = el("span", "name", x.displayName || x.name);
        if (skillProblem(x)) name.append(frontmatterTag(x));
        w.append(name, el("span", "sub", x.description || x.path || ""));
        r.append(cb, w);
        // another skill from elsewhere has its name (mora1n on Discord):
        // this one is in the library, or goes in beside it, by its own
        if (x.have && x.as) r.append(tag(t("In the library as {name}", { name: x.as }), "lib-as", t("In the library as {name}", { name: x.as })));
        else if (x.have) r.append(tag(t("in the library"), ""));
        // the library's by that name came from a folder (biubiu8802 on
        // X): this one takes its place, and it follows GitHub from then on
        else if (x.links) r.append(tag(t("links to GitHub"), "lib-as", t("The library's {name} came from a folder. This one takes its place and it updates from GitHub from then on; files of its own that differ are kept with the backups.", { name: x.name })));
        else if (x.as) r.append(tag(t("adds as {name}", { name: x.as }), "lib-as", t("The library has another skill called {name}, from elsewhere. This one goes in beside it as {as}.", { name: x.name, as: x.as })));
        list.append(r);
        if (x.scan && !x.have) { scans.push(x.scan); withCheck((k) => k.pickTag(x.scan, r)); }
      }, syncGo);
      const gen = ++scanGen;
      if (scans.length) withCheck((k) => { if (gen === scanGen) k.pickHint(scanHint, scans); });
      else { scanHint.replaceChildren(); scanHint.hidden = true; }
    };
    const calls = el("div", "note lib-scanhint lib-callspick");
    calls.hidden = true;
    box.append(list, calls);
    const foot = el("div", "lib-probefoot");
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(installAgents(p), p.agents, sheetPick(agentsBox, "skills", (n) => { p.agents = n; drawAgents(); }), { names: false, all: true }));
    drawAgents();
    const where = installWhere(p, render);
    if (where) foot.append(where);
    foot.append(el("span", "note", t("for")), agentsBox, el("span", "grow"));
    foot.append(button(t("Cancel"), "", () => { probe = null; render(); }));
    const go = button("", "primary", async () => {
      go.disabled = true;
      go.textContent = t("Installing…");
      const n = p.pick.size;
      if (await change("skills/install", installBody(p, { source: p.source, paths: [...p.pick], agents: p.agents }), installedSay(p, n))) {
        probe = null;
        // the address is done with: the list is back to what it opens on
        const m = market.skills;
        if (m.q.trim() === p.source) { m.q = ""; clearTimeout(m.timer); fetchMarket("skills"); }
        render();
      }
      else { go.disabled = false; syncGo(); }
    });
    const syncGo = () => {
      const n = p.pick.size;
      go.textContent = n === 1 ? t("Install 1 skill") : t("Install {n} skills", { n });
      go.disabled = !n;
      every.textContent = fresh.every((x) => p.pick.has(x.path)) ? t("Select none") : t("Select all");
      callsPick(calls, c, p.pick, () => { syncBoxes(); syncGo(); });
    };
    drawList();
    syncGo();
    foot.append(go);
    box.append(foot);
    return box;
  }

  function skillChips(s, all) {
    const change = chipsChange("skills/agents", s.name, "skills");
    change.binding.all = all;
    return agentChips(withGone(all, s.agents, "skills"), s.agents, ownFirst(s.name, change),
      { problems: s.problems, via: viaFor(s), all: true, always: alwaysFor(s) });
  }
  // what a skill calls of its own repository and its agents don't get
  // (skill_calls.go): the library hasn't it, Add brings it from there, or
  // has it and doesn't give it the agents this one goes to. after, for
  // the skill's sheet, runs once Add or Give is done
  const callsLined = (s) => !!s.calls?.length && !s.missing && !s.offHere && !isGone(s);
  function skillCallsLine(s, after) {
    if (!callsLined(s)) return null;
    const line = el("div", "lib-hereline lib-callsline");
    const add = s.calls.filter((c) => !c.have), give = s.calls.filter((c) => c.have);
    const says = [];
    const part = (text, act) => {
      says.push(text);
      line.append(el("span", "note", text), act);
    };
    if (add.length) {
      part(t("Calls {names}, not in the library yet.", { names: listNames(add.map((c) => c.name)) }), button(add.length === 1 ? t("Add it too") : t("Add them too"), "link", async (e, b) => {
        b.disabled = true;
        if (!await change("skills/add-calls", { name: s.name }, (res) => t("{name} is in the library now", { name: listNames(res?.installed?.length ? res.installed : add.map((c) => c.name)) }))) b.disabled = false;
        else after?.();
      }));
    }
    if (give.length) {
      const agents = [...new Set(give.flatMap((c) => c.lacks || []))];
      const names = listNames(give.map((c) => c.have)), who = listNames(agents.map(nameOf));
      part(t("Calls {names}, not given to {agents}.", { names, agents: who }), button(give.length === 1 ? t("Give it too") : t("Give them too"), "link", async (e, b) => {
        b.disabled = true;
        if (!await change("skills/agents-some", { names: give.map((c) => c.have), agents, on: true }, t("{name} is given to {agents}", { name: names, agents: who }))) b.disabled = false;
        else after?.();
      }));
    }
    line.title = says.join(" ");
    return line;
  }
  // a skill's name, cut short before its tags are, and the box it is in,
  // which keeps the name's lines and the description's (.lib-tagroom)
  function tagRoom(name) {
    const who = el("div", "who lib-tagroom"), nm = el("div", "name");
    who.dataset.name = name;
    nm.append(el("span", "nm", name));
    return { who, nm };
  }

  function skillRow(s, all) {
    const row = el("div", "row lib-row click lib-skill" + (s.missing ? " missing" : "") + (s.offHere ? " offhere" : "") + (callsLined(s) ? " calls" : ""));
    const { who, nm } = tagRoom(s.name);
    withPlugin(nm, s, "skills");
    const c = s.check;
    const gone = isGone(s);
    if (gone) {
      // its source no longer has it: kept till the user takes it out
      const repo = gitRepoOf(s) || skillRepo(s);
      nm.append(tag(t("Removed upstream"), "warn lib-gone", repo
        ? t("{repo} no longer has this skill: it was removed there. It stays here until you remove it.", { repo })
        : t("Its source no longer has this skill: it was removed there. It stays here until you remove it.")));
    } else if (c?.status === "update" && c.held) {
      // its update has warnings the version here doesn't: it waits for the
      // user to see them (Hexguu on X; skill_update_check.go)
      nm.append(heldTag(t("Changed on GitHub since it was installed") + "\n" + checkLine(c), () => confirmUpdate(s, c.held)));
    } else if (c?.status === "update") {
      const b = tag(t("Update available"), "lib-new", t("Changed on GitHub since it was installed") + "\n" + checkLine(c));
      if (c.url) {
        b.classList.add("link");
        b.onclick = (e) => { e.stopPropagation(); browse(c.url); };
      }
      nm.append(b);
    } else if (c?.status === "unknown") {
      const b = tag(t("Not checked"), "lib-unchecked", checkError(c));
      // GitHub's limit without a token: the tag leads to where one is
      // added, Settings › Network and sharing's GitHub row
      if (c.limited && !c.limited.token) {
        b.classList.add("link");
        b.onclick = (e) => { e.stopPropagation(); openSettingsAt(e, "network", "#githubList .row"); };
      }
      nm.append(b);
    }
    // changed here since it was fetched from GitHub (#1449): an update asks
    // before it replaces that
    if (s.edited) nm.append(tag(t("Changed here"), "warn lib-edited", gitRepoOf(s)
      ? t("You changed it since it was fetched from {repo}. Updating asks before it replaces your changes.", { repo: gitRepoOf(s) })
      : t("You changed it since it was fetched from GitHub. Updating asks before it replaces your changes.")));
    // a copy in an agent that differs from the library's skill (#896): a
    // sync makes it again
    if (s.behind?.length) {
      const b = tag(t("Copy out of date"), "lib-new link lib-behind", t("The copy in {agents} differs from the library's skill. Click to copy it again.", { agents: s.behind.map(nameOf).join(", ") }));
      b.setAttribute("role", "button");
      b.tabIndex = 0;
      b.onclick = (e) => { e.stopPropagation(); change("all/sync", {}, t("Copies updated")); };
      b.onkeydown = (e) => {
        if (e.key !== "Enter" && e.key !== " ") return;
        e.preventDefault(); e.stopPropagation(); b.click();
      };
      nm.append(b);
    }
    // synced in by its source and not fetched here yet (#5715)
    if (s.pending) nm.append(tag(t("Not fetched yet"), "warn lib-pending", t("Not fetched on this computer yet: Update tries again")));
    if (skillProblem(s)) nm.append(frontmatterTag(s));
    if (s.manual) nm.append(manualTag(s.name));
    if (lib.skillRouter && s.router === "direct" && !s.manual) nm.append(tag(t("Not through the router"), "lib-direct", t("Each agent is given it as its own skill, as with the skill router off.")));
    if (!s.missing) withCheck((c) => c.rowTag(s, lib, nm, () => viewSkill(s)));
    // turned off on this computer alone: no agent here gets it, the ticks
    // stay what a sync carries to the others, and a sync doesn't turn it
    // on here again. A line of its own: a narrow row's name has no room
    let hereLine = null;
    if (s.offHere) {
      const b = tag(t("Off on this computer"), "link lib-offhere", t("No agent on this computer gets it. Your other computers keep their own choice, and a sync doesn't turn it on here. Click to turn it on here."));
      b.setAttribute("role", "button");
      b.tabIndex = 0;
      b.onclick = (e) => { e.stopPropagation(); change("skills/here", { name: s.name, on: true }, t("{name} is on on this computer", { name: s.name })); };
      b.onkeydown = (e) => {
        if (e.key !== "Enter" && e.key !== " ") return;
        e.preventDefault(); e.stopPropagation(); b.click();
      };
      hereLine = el("div", "lib-hereline");
      hereLine.append(b);
    }
    who.append(nm);
    if (hereLine) who.append(hereLine);
    const callsLine = skillCallsLine(s);
    if (callsLine) who.append(callsLine);
    const sub = el("div", "sub", s.missing ? t("Its folder is gone from the library") : "");
    sub.title = s.description || "";
    const line = s.missing ? sub : aboutSub(noteSub(s.note, sub), s);
    if (!s.missing) {
      line._skill = s.name;
      line._row = row;
      paintSkillUse(line);
    }
    who.append(line);
    // where it came from is in its sheet, and in the row's tooltip: a
    // third line on every row, a path or a link mostly naming the group
    // or part it sits under, made the list hard to read (YujunT46308 on X)
    const acts = el("div", "lib-rowacts");
    // one its source no longer has has nothing to update from: Update all,
    // or a check, finds it there again if it comes back
    if (!gone && (s.kind === "github" || s.kind === "git" || s.origin)) {
      const u = button("", "lib-icon", async (e, b) => {
        if (s.edited || c?.status === "update" && c.held) return confirmUpdate(s, c?.held);
        // the spinner in place of its arrow, with the row's actions kept in
        // view while the fetch runs; then what came of it: updated,
        // nothing new, or the error
        glyphBusy(b, true);
        b.parentElement?.classList.add("busy");
        const ok = await change("skills/update", { name: s.name }, (res) => res?.current?.includes(s.name)
          ? t("{name} is already up to date", { name: s.name }) : t("{name} is updated", { name: s.name }));
        const held = ok && lib.result?.warned?.[0];
        if (held) confirmUpdate(s, held);
        glyphBusy(b, false);
        b.parentElement?.classList.remove("busy");
      });
      u.append(svg(GLYPH.up, 13, 1.5));
      const gitRepo = gitRepoOf(s);
      u.title = s.origin ? t("Update from GitHub ({repo}, as CC Switch installed it)", { repo: s.origin.replace(/^https:\/\/github\.com\//, "") })
        : gitRepo ? t("Update from {repo}", { repo: gitRepo }) : t("Update from GitHub");
      if (c?.status === "current") u.title += "\n" + (gitRepo ? t("Up to date with {repo}", { repo: gitRepo }) : t("Up to date with GitHub")) + "\n" + checkLine(c);
      else if (c?.status === "update") u.title += "\n" + checkLine(c);
      if (s.edited) u.title += "\n" + t("Changed here: asks before it replaces your changes");
      acts.append(u);
    }
    // with the skill router on: kept out of it, each agent's own skill
    // (to type it as /name, or keep it in the prompt); one only for the
    // user to type is kept out anyway
    if (lib.skillRouter && !s.manual) {
      const direct = s.router === "direct";
      const r = button("", "lib-icon lib-routedirect" + (direct ? " on" : ""), () => change("skills/router-direct", { name: s.name, on: !direct },
        direct ? t("{name} is listed in the skill router", { name: s.name }) : t("{name} is given to each agent as its own skill", { name: s.name })));
      r.append(svg(direct ? GLYPH.pasts : GLYPH.past, 13, 1.5));
      r.title = direct ? t("List it in the skill router") : t("Keep it out of the skill router: each agent is given it as its own skill, to type it as /{name}", { name: s.name });
      r.setAttribute("aria-pressed", direct ? "true" : "false");
      acts.append(r);
    }
    const here = button("", "lib-icon lib-here" + (s.offHere ? " on" : ""), () => change("skills/here", { name: s.name, on: !!s.offHere },
      s.offHere ? t("{name} is on on this computer", { name: s.name }) : t("{name} is off on this computer", { name: s.name })));
    here.append(svg(GLYPH.power, 13, 1.5));
    here.title = s.offHere ? t("Turn on on this computer") : t("Turn off on this computer only: your other computers keep it");
    here.setAttribute("aria-pressed", s.offHere ? "true" : "false");
    acts.append(here);
    // the trash for every skill, as for a server: one brought in from the
    // agents (BeiWeiji on X) is put back in them from its sheet, or taken
    // off this computer (@Eternalfate__ on X: a trash that only put it
    // back left no way to)
    const rm = button("", "lib-icon danger", () => confirmRemoveSkill(s));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove");
    acts.append(rm);
    row.append(mark(s.icon, GLYPH.skill), who, acts, skillChips(s, all));
    // the hover actions sit over the end of the name's column: the line's
    // link stays clear of them (library.css)
    if (callsLine) row.style.setProperty("--lib-acts", acts.children.length * 28 + 8 + "px");
    if (picking) return pickRow(row, s.name);
    row.onclick = (e) => { if (!(lib.skills.length > 1 && skillAgents().length && modPick(e, "skills", s.name))) viewSkill(s); };
    row.title = t("Read {name}'s SKILL.md", { name: s.name }) + (s.source ? "\n" + sourceSaid(s) : "");
    return row;
  }

  // Where a library skill came from, in its sheet: its repository's page,
  // a git address, or the folder it is linked from, a click away, and
  // Manage in magpie for one kept in ~/.agents/skills
  function skillSource(s) {
    if (!s.source) return null;
    const src = el("div", "lib-src");
    if (s.kind === "github") {
      const a = el("a", "lib-srclink", s.source.replace(/^https:\/\/github\.com\//, ""));
      a.href = s.source;
      a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); browse(s.source); };
      src.append(a);
    } else if (s.kind === "git" && /^https?:\/\//.test(s.source)) {
      const a = el("a", "lib-srclink", s.source.replace(/^https:\/\//, ""));
      a.href = s.source;
      a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); browse(s.source); };
      src.append(a);
    } else if (s.kind === "git") {
      // an SSH address (git@host:path) or a file:// one: no page to open
      const a = el("span", "lib-srclink", s.source);
      a.title = s.source;
      src.append(a);
    } else {
      src.append(el("span", "", t("linked from")), pathLink(s.source));
    }
    // kept in ~/.agents/skills, which some agents read themselves: moved
    // into the library, each of them can be turned off (tnt1223)
    if (s.shared) src.append(handOverButton([s]));
    return src;
  }
  // the same, as a line of the row's tooltip
  function sourceSaid(s) {
    if (s.kind === "github") return s.source.replace(/^https:\/\/github\.com\//, "");
    if (s.kind === "git") return s.source.replace(/^https:\/\//, "");
    return t("linked from") + " " + tilde(s.source);
  }

  // A skill its source no longer has (スライム on Discord): an update or a
  // check read the repository and found it removed there. Nothing takes
  // it out by itself; Clean up takes out every such skill of a group at
  // once, asking first, and a row's Remove takes out one.
  const isGone = (s) => !!s.gone || s.check?.status === "gone";
  // whether its update is made without a word: not one changed here, nor
  // one whose update has new warnings, which are updated from their rows
  const updatesPlainly = (s) => s.check?.status === "update" && !s.edited && !s.check.held && !isGone(s);
  function goneSaid(names) {
    return names.length === 1 ? t("{name} was removed from its source", { name: names[0] })
      : t("{n} skills were removed from their sources: {names}", { n: names.length, names: names.join(", ") });
  }
  function cleanUpButton(skills) {
    const b = button(t("Clean up {n}", { n: skills.length }), "action lib-updall lib-cleanup", () => confirmRemoveGone(skills));
    b.title = skills.length === 1 ? t("Remove {name}: its source no longer has it", { name: skills[0].name })
      : t("Remove the {n} skills their source no longer has", { n: skills.length });
    return b;
  }
  function confirmRemoveGone(skills) {
    const names = skills.map((s) => s.name), n = names.length;
    const repos = [...new Set(skills.map((s) => gitRepoOf(s) || skillRepo(s)).filter(Boolean))];
    const ed = el("div", "editor lib-editor lib-remove-gone");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {n} skills removed upstream?", { n })));
    ed.append(head);
    ed.append(el("p", "lib-confirm", repos.length === 1
      ? (n === 1 ? t("{repo} no longer has this skill: it was removed there.", { repo: repos[0] }) : t("{repo} no longer has these skills: they were removed there.", { repo: repos[0] }))
      : t("Their sources no longer have these skills: they were removed there.")));
    // each by name, and one changed here says so: removing it takes the change out too
    const list = el("ul", "lib-gonelist");
    for (const s of skills) {
      const li = el("li", "", s.name);
      if (s.edited) li.append(tag(t("Changed here"), "warn lib-edited", t("You changed it here since it was fetched.")));
      list.append(li);
    }
    ed.append(list);
    const keep = keepLines(ed, (keep) => [takenFrom(skills) + " " + (keep ? t("Their folders are moved to magpie's backups (Backups, at the top of the Library), not deleted.")
      : t("Their folders are deleted, with no copy kept."))], true);
    const bar = el("div", "bar");
    const go = button(n === 1 ? t("Remove") : t("Remove {n}", { n }), "primary danger-fill", async () => {
      go.disabled = true;
      if (await removeGone(names, !keep())) closeLibModal(true);
      else go.disabled = false;
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click(), dirty: () => false }; // the keep box is a choice, not an edit to lose
    openLib(ed);
  }
  // only those still marked removed from their source are taken out; one
  // found there again meanwhile stays, and is said
  async function removeGone(names, noBackup) {
    try {
      const v = await api("library/skills/remove-gone", noBackup ? { names, noBackup } : { names });
      take(v);
      const res = v.result || {}, no = res.unremoved || [];
      const out = names.filter((x) => !no.some((p) => p.what === "skill:" + x));
      const done = out.length === 1 ? t("{name} removed", { name: out[0] }) : t("{n} skills removed", { n: out.length });
      if (no.length) status((out.length ? done + " · " : "") + t("{name} wasn't removed: {error}", { name: no[0].what.replace(/^skill:/, ""), error: no[0].error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 10000);
      else report(res, done);
      render();
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      return false;
    }
  }

  // the tag of a skill or plugin whose update waits for its new warnings
  // to be seen: a click shows them
  function heldTag(title, show) {
    const b = tag(t("Update has new warnings"), "warn link lib-held", title);
    b.setAttribute("role", "button");
    b.tabIndex = 0;
    b.onclick = (e) => { e.stopPropagation(); show(); };
    b.onkeydown = (e) => {
      if (e.key !== "Enter" && e.key !== " ") return;
      e.preventDefault(); e.stopPropagation(); b.click();
    };
    return b;
  }

  // An update that asks first. One of a skill changed here replaces the
  // change (#1449): the version replaced is kept with the backups. One with
  // warnings the version here doesn't have (held, library.HeldUpdate)
  // shows them (Hexguu on X). Others found since are shown in turn. A
  // plugin's comes with make, which updates it with the warnings seen
  // (updatePlugin).
  function confirmUpdate(s, held, make) {
    const ed = el("div", "editor lib-editor lib-update-ask" + (s.edited ? " lib-update-edited" : ""));
    const head = el("div", "ehead");
    const repo = gitRepoOf(s);
    head.append(glyph(GLYPH.up), el("b", "", !s.edited ? s.name : repo ? t("Replace your changes to {name} with the version in {repo}?", { name: s.name, repo }) : t("Replace your changes to {name}?", { name: s.name })));
    ed.append(head);
    const c = s.check;
    if (held && c?.url) {
      const a = el("a", "lib-srclink", checkLine(c).replace(/\n/g, " · "));
      a.href = c.url;
      a.onclick = (e) => { e.preventDefault(); browse(c.url); };
      const src = el("div", "lib-src");
      src.append(a);
      ed.append(src);
    }
    if (s.edited) ed.append(el("p", "lib-confirm", repo
      ? t("You changed {name} here since it was fetched from {repo}. Updating puts the version there in its place. Yours is kept in magpie's backups (Backups, at the top of the Library).", { name: s.name, repo })
      : t("You changed {name} here since it was fetched from GitHub. Updating puts GitHub's version in its place. Yours is kept in magpie's backups (Backups, at the top of the Library).", { name: s.name })));
    if (held) {
      const found = el("div", "lib-scanbox");
      withCheck((k) => found.append(k.section(held.report, { title: t("Update has new warnings") })));
      ed.append(found);
    }
    const bar = el("div", "bar");
    const go = button(t("Update"), "primary", async () => {
      go.disabled = true;
      const ok = make ? await make(held.seen) : await change("skills/update", { name: s.name, replace: !!s.edited, seen: held?.seen },
        s.edited ? t("{name} is up to date; your version is in the backups", { name: s.name }) : t("{name} is updated", { name: s.name }));
      const more = ok && lib.result?.warned?.[0];
      if (more) confirmUpdate(s, more, make);
      else if (ok) closeLibModal(true);
      else go.disabled = false;
    });
    bar.append(el("span", "grow"), button(s.edited ? t("Keep mine") : t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // Skills kept in ~/.agents/skills (tnt1223 on Discord): agents that read
  // that folder themselves have each whatever is ticked, so none can be
  // turned off for one of them. Manage in magpie moves them into the
  // library's own folder, asking first and saying where they go; the
  // agents that read them there are ticked, and keep them till unticked.
  function handOverButton(skills) {
    const one = skills.length === 1;
    const b = button(one ? t("Manage in magpie") : t("Manage {n} in magpie", { n: skills.length }), one ? "lib-handover" : "action lib-updall lib-handover", async (e) => {
      e.stopPropagation();
      // from a skill's sheet, whose SKILL.md may be half edited: its ask
      // takes the sheet's place
      if (modal?.dirty?.() && !(await confirmDiscard())) return;
      confirmHandOver(skills);
    });
    b.title = one ? t("Move it out of ~/.agents/skills into magpie's library, so you choose which agents get it")
      : t("Move these {n} from ~/.agents/skills into magpie's library, so you choose which agents get them", { n: skills.length });
    return b;
  }

  function confirmHandOver(skills) {
    const one = skills.length === 1, s = skills[0];
    const ed = el("div", "editor lib-editor lib-handover-ask");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skill), el("b", "", one ? t("Manage {name} in magpie?", { name: s.name }) : t("Manage {n} skills in magpie?", { n: skills.length })));
    ed.append(head);
    const readers = [...new Set(skills.flatMap((x) => x.always || []))].map(nameOf).filter(Boolean).join(", ");
    // the entry only links to a folder elsewhere: only the link goes
    ed.append(el("p", "lib-confirm", one
      ? (s.sharedElsewhere ? t("Its entry in ~/.agents/skills, a link to {path}, is taken away. The folder stays where it is, and the library links to it.", { path: tilde(s.source) })
        : t("Its folder moves from {from} into magpie's library folder, {to}.", { from: tilde(s.shared), to: tilde(libSkillPath(s.name)) }))
      : t("Their folders move from ~/.agents/skills into magpie's library folder, {to}. One that only links there to a folder elsewhere keeps that folder; only the link goes.", { to: tilde(libSkillPath("")) })));
    if (readers) ed.append(el("p", "lib-confirm", one
      ? t("{agents} read ~/.agents/skills themselves. They keep it, ticked here, and you can turn it off for any of them, or on this computer only.", { agents: readers })
      : t("{agents} read ~/.agents/skills themselves. They keep them, ticked here, and you can turn each off for any of them, or on this computer only.", { agents: readers })));
    if (lib.sharedSkills) ed.append(el("p", "lib-confirm", t("Every skill is kept in ~/.agents/skills now, which can't go with choosing agents. That setting goes off: magpie's links there are taken away, your own entries stay.")));
    ed.append(el("p", "lib-confirm lib-muted", one
      ? t("To put it back: {cmd}", { cmd: "magpie library skill hand-back " + s.name })
      : t("To put one back: {cmd}", { cmd: "magpie library skill hand-back <name>" })));
    const bar = el("div", "bar");
    const go = button(t("Move into the library"), "primary", async () => {
      go.disabled = true;
      if (await handOverSkills(skills.map((x) => x.name))) closeLibModal(true);
      else go.disabled = false;
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  // where the library keeps a skill's folder: skills/<name> in its own
  function libSkillPath(name) {
    const dir = lib.dir || "", sep = dir.includes("\\") ? "\\" : "/";
    return dir + sep + "skills" + (name ? sep + name : "");
  }

  async function handOverSkills(names) {
    if (changing) return false;
    changing = true;
    page.setAttribute("aria-busy", "true");
    status(t("Moving…"), "", 120000);
    try {
      const v = await api("library/skills/hand-over", { names });
      take(v);
      status("");
      const res = v.result || {}, no = res.unmoved || [];
      const moved = names.filter((x) => !no.some((p) => p.what === "skill:" + x));
      const done = moved.length === 1 ? t("{name} is in magpie's library now", { name: moved[0] }) : t("{n} skills are in magpie's library now", { n: moved.length });
      if (no.length) status((moved.length ? done + " · " : "") + t("{name} wasn't moved: {error}", { name: no[0].what.replace(/^skill:/, ""), error: no[0].error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 10000);
      else report(res, done);
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      return false;
    } finally {
      changing = false;
      page.removeAttribute("aria-busy");
      render();
    }
  }

  // A skill's trash asks first. One brought in from the agents (back) is
  // taken off this computer from here (@Eternalfate__ on X: its trash only
  // ever put it back): the sheet names the folder that goes, the one the
  // import moved in, or its entry in ~/.agents/skills, which the import
  // only linked to; a folder elsewhere it linked to stays, and so does an
  // agent's own skill by its name. Put back is the sheet's other way.
  function confirmRemoveSkill(s) {
    const back = !s.missing && s.back?.length ? s.back.map(nameOf).join(", ") : "";
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name}?", { name: s.name })));
    ed.append(head);
    // linked from ~/.agents/skills, the import's own: its entry there goes
    const fromShared = back && s.kind === "folder" && s.shared && !s.sharedElsewhere;
    const own = s.kind !== "folder" && !s.missing || fromShared;
    const path = tilde(fromShared ? s.shared : s.kind === "folder" ? s.source : libSkillPath(s.name));
    const theirs = back ? (lib.problems || []).filter((p) => p.own && p.agent && p.what === "skill:" + s.name).map((p) => nameOf(p.agent)) : [];
    // its folder gone, nothing of it is left on disk to keep or delete
    const keep = keepLines(ed, (keep) => s.missing ? [t("It will be removed from the library and the agents it was given to.")] : back ? [!own
      ? t("It is taken out of every agent it was given to. The folder it was linked from, {path}, stays where it is.", { path })
      : keep ? t("It is taken out of every agent it was given to, and its folder, {path}, is moved to magpie's backups.", { path })
      : t("It is taken out of every agent it was given to, and its folder, {path}, is deleted, with no copy kept.", { path }),
    theirs.length && t("{agents} keep their own skill by this name: it isn't the library's, and stays as it is.", { agents: theirs.join(", ") })]
      : [!own
      ? t("It is taken out of every agent it was given to. The folder it was linked from stays where it is.")
      : keep ? t("It is taken out of every agent it was given to, and its folder is moved to magpie's backups.")
      : t("It is taken out of every agent it was given to, and its folder is deleted, with no copy kept.")], own);
    const bar = el("div", "bar");
    const body = () => ({ name: s.name, ...back && { delete: true }, ...!keep() && { noBackup: true } });
    const go = button(t("Remove"), "primary danger-fill", async () => { if (await change("skills/remove", body(), t("{name} removed", { name: s.name }))) closeLibModal(true); });
    // given back to the agents as they had it before it was brought in
    if (back) bar.append(button(t("Put back in {agents}", { agents: back }), "lib-putback", async () => {
      if (await change("skills/remove", { name: s.name }, t("{name} went back to {agents}", { name: s.name, agents: back }), undefined, t("Saving…"))) closeLibModal(true);
    }));
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click(), dirty: () => false }; // the keep box is a choice, not an edit to lose
    openLib(ed);
  }

  // A skill's files, read and edited here (refeccd on Discord: skills
  // handed over from ~/.agents/skills had no other place to be edited).
  // Markdown is shown as it reads, its front matter as rows; Save writes
  // the library's folder, so every agent given the skill gets it.
  async function viewSkill(s, file = "") {
    const ed = el("div", "editor lib-editor lib-reader lib-skillfile");
    const head = el("div", "ehead");
    const pick = el("button", "lib-filepick");
    pick.type = "button";
    pick.hidden = true;
    head.append(mark(s.icon, GLYPH.skill), el("b", "", s.name), pick, el("span", "grow"));
    const body = el("div", "lib-skillbody");
    const bar = el("div", "bar");
    // the user's note on it (youyo.p_10001 on Discord), over its files:
    // the library's own, never in a file an agent reads. Save shows once
    // it's changed, and saves the file being edited with it
    let was = s.note || "", note = was;
    const noteDirty = () => note.trim() !== was;
    const keep = button(t("Save"), "primary", () => save());
    keep.hidden = true;
    const noteIn = noteBox(was, t("e.g. For the weekly report; the other PDF skill is for forms"), (v) => { note = v; keep.hidden = !!ta || !noteDirty(); });
    const noteRow = el("div", "lib-skillnote");
    noteRow.append(...field(t("Note"), noteIn, noteHint()));
    const check = el("div", "lib-scanbox");
    const src = skillSource(s);
    if (src) src.classList.add("lib-skillsrc");
    // what it calls and its agents don't get, said here too, where it is
    // opened (seeridia on X), with the row's Add and Give; drawn again
    // from the page's own once either is done or a file is saved
    const calls = el("div", "lib-skillcalls");
    const drawCalls = () => {
      const line = skillCallsLine(lib?.skills?.find((x) => x.name === s.name) || s, drawCalls);
      calls.replaceChildren(...line ? [line] : []);
      calls.hidden = !line;
    };
    drawCalls();
    ed.append(head, ...src ? [src] : [], calls, noteRow, check, body, bar);
    let cur = null, ta = null;
    const lf = (x) => x.replace(/\r\n?/g, "\n");
    const fileDirty = () => !!(ta && cur && ta.value !== lf(cur.text));
    modal = { save: () => save(), dirty: () => fileDirty() || noteDirty() };
    const saveNote = async () => {
      if (!noteDirty()) return true;
      if (!(await change("skills/note", { name: s.name, note }, t("{name} saved", { name: s.name })))) return false;
      was = note = note.trim();
      keep.hidden = true;
      return true;
    };
    const read = async (f) => {
      body.replaceChildren(el("pre", "lib-md", "…"));
      try {
        cur = await api("library/skill?name=" + encodeURIComponent(s.name) + (f ? "&file=" + encodeURIComponent(f) : ""));
        show();
      } catch (e) {
        body.replaceChildren(el("pre", "lib-md", e.message));
        bar.replaceChildren(removeIt(), el("span", "grow"), button(t("Close"), "", closeLibModal));
      }
    };
    // taken out from its sheet too, as every other kind's editor does
    // (windy on Discord: only the row's trash, shown on hover, took one
    // out, and a skill whose folder is gone opens here to its error)
    const removeIt = () => button(t("Remove from the library"), "danger lib-skillrm", () => confirmRemoveSkill(s));
    const swap = async (f) => {
      if (f === cur?.file || fileDirty() && !(await confirmDiscard())) return;
      ta = null;
      read(f);
    };
    pick.onclick = (e) => {
      e.stopPropagation();
      openProtoMenu(pick, cur.files.map((f) => ({ v: f, name: f, literalName: true, note: "" })), cur.file, swap, "Files");
    };
    const show = () => {
      ta = null;
      pick.hidden = !(cur.files?.length > 1);
      pick.replaceChildren(el("span", "", cur.file), svg(CHEV, 10, 1.7));
      const view = rendered(cur);
      body.replaceChildren(view);
      if (cur.about) aboutBeside(view, cur.about);
      drawCalls();
      const where = el("span", "note");
      where.append(pathLink(cur.path));
      keep.hidden = !noteDirty();
      bar.replaceChildren(removeIt(), where, el("span", "grow"), button(t("Edit"), "", edit), button(t("Close"), "", closeLibModal), keep);
    };
    const edit = () => {
      ta = el("textarea", "lib-text lib-skilltext");
      ta.spellcheck = false;
      ta.value = lf(cur.text);
      ta.onkeydown = (e) => {
        if (e.isComposing || e.keyCode === 229) return;
        if (e.key === "Escape") return;
        e.stopPropagation();
        if ((e.metaKey || e.ctrlKey) && e.key === "s") { e.preventDefault(); save(); }
      };
      body.replaceChildren(ta);
      const note = el("span", "note lib-reaches", t("Saved in the library: every agent given {name} gets it", { name: s.name }) + " · " + (/^Mac/.test(navigator.platform) ? "⌘S" : "Ctrl+S"));
      bar.replaceChildren(note, el("span", "grow"), button(t("Cancel"), "", async () => { if (!fileDirty() || await confirmDiscard()) show(); }), button(t("Save"), "primary", save));
      ta.focus({ preventScroll: true });
      ta.setSelectionRange(0, 0);
    };
    const save = async () => {
      if (!(await saveNote()) || !ta) return;
      if (!fileDirty()) return show();
      const f = cur.file;
      if (await change("skills/save", { name: s.name, file: f, text: ta.value, was: cur.text }, t("{name} saved", { name: f }))) {
        ta = null;
        read(f);
      }
    };
    openLib(ed);
    read(file);
    withCheck((c) => c.viewSection(s.name, check, { open: (f) => swap(f), remove: () => confirmRemoveSkill(s) }));
  }
  // SKILL.md's description translated as the list has it (abouts.js),
  // with the file's own words a click away. The file stays as it is: Edit
  // shows it as written
  function aboutBeside(view, about) {
    const dd = [...view.querySelectorAll(".lib-fm dt")].find((x) => x.textContent === "description")?.nextElementSibling;
    if (!dd) return;
    const own = dd.textContent;
    let asWritten = false;
    const draw = (p, tr) => {
      p.title = tr && !asWritten ? translateSaid() : "";
      if (!tr) return p.replaceChildren(own);
      const b = el("button", "link", asWritten ? t("Show translation") : t("Show original"));
      b.type = "button";
      b.onclick = () => { asWritten = !asWritten; draw(p, tr); p.querySelector("button").focus({ preventScroll: true }); };
      p.replaceChildren(asWritten ? own : tr, " ", b);
    };
    skillAboutPut(dd, about, draw);
  }

  // a skill's file as it reads: Markdown drawn, front matter as rows
  // (name, description), anything else as its text
  function rendered(f) {
    if (!/\.(md|markdown)$/i.test(f.file) || !window.mdRender) return el("pre", "lib-md", f.text);
    const text = f.text.replace(/\r\n?/g, "\n");
    const box = el("div", "lib-mdview");
    const m = text.match(/^---\n([\s\S]*?)\n---[ \t]*(?:\n|$)/);
    if (m) {
      const meta = [];
      for (const line of m[1].split("\n")) {
        const kv = line.match(/^([\w.-]+):\s*(.*)$/);
        if (kv) meta.push([kv[1], kv[2]]);
        else if (meta.length && line.trim()) meta[meta.length - 1][1] += " " + line.trim();
      }
      const dl = el("dl", "lib-fm");
      for (const [k, v] of meta) dl.append(el("dt", "", k), el("dd", "", v.replace(/^[>|][-+]?\s*/, "").trim().replace(/^(["'])(.*)\1$/, "$2")));
      if (meta.length) box.append(dl);
    }
    box.append(window.mdRender(m ? text.slice(m[0].length) : text));
    return box;
  }


  // its SKILL.md sets disable-model-invocation (sunset3279 on Discord):
  // the model doesn't use it on its own, only a /name the user types
  function manualTag(name) {
    return tag(t("Manual only"), "lib-manual", t("Its SKILL.md sets disable-model-invocation: Claude Code runs it only when you type /{name}, never on its own.", { name }));
  }

  function skillProblem(s) {
    return s?.frontmatterError ? t("SKILL.md front matter could not be read; its folder name is shown and its metadata is ignored") : "";
  }

  function frontmatterTag(s) {
    return tag(t("Front matter unreadable"), "warn", skillProblem(s));
  }

  // What the agents have and the library doesn't is a list to go through,
  // not the page: a long one shows its first few rows and how many more
  // there are, so it doesn't push everything under it a screen down
  const FOUND_SHOWN = 5;
  const foundOpen = new Set(); // "skills", "mcp": shown whole, for this session
  // checks: each row's name in the skill check (of's, read for key), for
  // the fold to carry the tag of a row that warns under it (Hexguu on X)
  function foldedFound(kind, rows, whole, checks, of = "found", key = lib) {
    const list = el("div", "list lib-list");
    // two or fewer hidden aren't worth a click
    const folds = !whole && rows.length > FOUND_SHOWN + 2;
    const open = !folds || foundOpen.has(kind);
    list.append(...(open ? rows : rows.slice(0, FOUND_SHOWN)));
    if (!folds) return list;
    const more = el("button", "lib-foundmore");
    more.type = "button";
    const chev = el("span", "chev");
    chev.append(svg(CHEV, 10, 1.8));
    more.append(el("span", "", open ? t("Show less") : t("Show {n} more", { n: rows.length - FOUND_SHOWN })), chev);
    if (checks && !open) withCheck((c) => c[of].anyTag(checks.slice(FOUND_SHOWN), key, more));
    more.classList.toggle("open", open);
    more.setAttribute("aria-expanded", String(open));
    more.onclick = () => {
      if (open) foundOpen.delete(kind); else foundOpen.add(kind);
      render();
    };
    list.append(more);
    return list;
  }

  // The icons of the agents a row's item is in: twins, which read one
  // skills folder or one MCP file (key: sameSkills or sameMCP; Antigravity's
  // app and agy), are one icon, as they are one chip (ggbr on Discord), its
  // title their names, shortest first. What the row does still names each.
  function haveIcons(have, ids, key, { title = (name) => name, make = agentIcon } = {}) {
    const done = new Set();
    for (const id of ids) {
      const a = agentOf(id);
      if (!a || done.has(id)) continue;
      const g = [a, ...(a[key] || []).filter((x) => x !== id && ids.includes(x) && !done.has(x)).map(agentOf).filter(Boolean)]
        .sort((x, y) => x.name.length - y.name.length);
      for (const x of g) done.add(x.id);
      const i = make(g[0].icon);
      i.title = title(g.map((x) => x.name).join(" · "), g.map((x) => x.id));
      have.append(i);
    }
  }

  // What the skill check found in skills outside the library (Hexguu on X:
  // the ones already installed), opened by their tag, before any is brought
  // in. Each is { key: its name in the check, name: said when the sheet has
  // several, path: where it is, rel: its place under path, remove }. An
  // MCP server outside it is opened the same way: { key, line: what it
  // runs or reaches, remove }, and so is a plugin an agent installed; of is
  // which of the check's kinds they are.
  const foundCheck = (f) => ({ key: f.name, name: f.name, path: f.path, remove: () => confirmRemoveFoundSkill(f) });
  function openFoundCheck(title, list, of = "found") {
    const server = of === "foundServers";
    const ed = el("div", "editor lib-editor lib-reader lib-foundcheck");
    const head = el("div", "ehead");
    head.append(glyph(server ? GLYPH.cmd : of === "foundPlugins" ? GLYPH.folder : GLYPH.skills), el("b", "", title));
    ed.append(head);
    const body = el("div", "lib-foundchecks");
    const many = list.length > 1;
    list.forEach((f, i) => {
      const src = el("div", "lib-src");
      if (server) src.append(el("span", "mono", f.line)); else if (f.path) src.append(pathLink(f.path));
      if (f.rel) src.append(el("span", "mono", f.rel));
      const box = el("div", "lib-scanbox");
      if (!many) body.append(src);
      body.append(box);
      // of several, each is titled by its name, its place under that
      withCheck((c) => c[of].viewSection(f.key, box, { remove: f.remove, title: server ? t("Found in its settings and code") : many ? f.name : "", plain: i > 0 })
        .then(() => many && box.querySelector(".lib-scantitle")?.after(src)));
    });
    const bar = el("div", "bar");
    bar.append(el("span", "grow"), button(t("Close"), "", closeLibModal));
    ed.append(body, bar);
    modal = { save: () => {} };
    openLib(ed);
  }

  function foundSkillRow(f) {
    const row = el("div", "row lib-row lib-found");
    const { who, nm } = tagRoom(f.name);
    nm.firstChild.title = f.name;
    if (skillProblem(f)) nm.append(frontmatterTag(f));
    if (f.manual) nm.append(manualTag(f.name));
    withCheck((c) => c.found.rowTag(f.name, lib, nm, () => openFoundCheck(f.name, [foundCheck(f)])));
    who.append(nm);
    const sub = el("div", "sub", skillProblem(f) || f.description || "");
    sub.title = skillProblem(f) || f.description || "";
    who.append(sub);
    // put in the library's own folder by hand, not listed by it (#595)
    if (f.library) { const src = el("div", "lib-src"); src.append(el("span", "", t("in the library's folder, not listed")), pathLink(f.library)); who.append(src); }
    if (f.shared) { const src = el("div", "lib-src"); src.append(el("span", "", t("shared in")), pathLink(f.shared)); who.append(src); }
    if (f.link) { const src = el("div", "lib-src"); src.append(el("span", "", t("linked from")), pathLink(f.link)); who.append(src); }
    const have = el("div", "lib-have");
    // an agent with a copy of the very same files has it as much as one
    // with the folder itself: it isn't said to differ
    haveIcons(have, [...f.agents, ...(f.copies || [])], "sameSkills", { title: (name, ids) => f.agents.includes(ids[0]) ? name : name + " — " + t("{agents} has the very same files; bringing it in gives it the library's, its copy kept with the backups", { agents: name }) });
    row.append(glyph(GLYPH.skills), who, have);
    if (f.others?.length) row.append(tag(t("differs in {agents}", { agents: fewNames(f.others) }), "warn", t("{agents} has another skill by this name; bringing this one in leaves that one as it is", { agents: f.others.map(nameOf).join(", ") })));
    const b = button(t("Bring in"), "action", (e, b) => bringInMenu(b, "skills", [f]));
    b.title = f.library ? t("Lists it in the library where it is, nothing moved: you can give it to any agent")
      : f.shared ? t("Keeps it where it is in the shared skills folder and links to it: you can give it to any agent")
      : f.link ? t("Keeps a link to where it is: {agents} go on having it, and you can give it to the others", { agents: [...f.agents, ...(f.copies || [])].map(nameOf).join(", ") })
      : t("Moves it into the library and links it back: {agents} go on having it, and you can give it to the others", { agents: [...f.agents, ...(f.copies || [])].map(nameOf).join(", ") });
    // gone from the agents without bringing it in first (#1303)
    const rm = button("", "lib-icon danger", () => confirmRemoveFoundSkill(f));
    rm.append(svg(GLYPH.trash, 13, 1.4));
    rm.title = t("Remove");
    // picking, a row is its box, as Finder's are in a selection: its own
    // buttons give way to the bar's
    if (pickFound === "skills") return foundPickRow(row, f.name);
    row.append(b, rm);
    row.onclick = (e) => { if (foundShown().length > 1) modPick(e, "skills", f.name, true); };
    return row;
  }

  // An agent's own skill by a library skill's name: its own, with where it
  // is, and the two ways to settle it. Use the library's sets its own aside
  // with the backups; Keep takes the library's off the agent, when it's
  // given, and is needed only then.
  function sameNameRow(f) {
    const row = el("div", "row lib-row lib-found lib-samename");
    const { who, nm } = tagRoom(f.name);
    nm.firstChild.title = f.name;
    if (skillProblem(f)) nm.append(frontmatterTag(f));
    if (f.manual) nm.append(manualTag(f.name));
    withCheck((c) => c.found.rowTag(f.path, lib, nm, () => openFoundCheck(f.name, [{ key: f.path, path: f.path }])));
    who.append(nm);
    const sub = el("div", "sub", skillProblem(f) || f.description || "");
    sub.title = skillProblem(f) || f.description || "";
    who.append(sub);
    who.append(copySrc(f.path, f.changed, f.link));
    const have = el("div", "lib-have");
    haveIcons(have, f.agents, "sameSkills");
    const agents = f.agents.map(nameOf).join(", ");
    row.append(glyph(GLYPH.skills), who, have);
    // kept, an update doesn't reach it: said when the library's is newer
    const newer = !f.same && f.changed && f.libChanged && f.libChanged > f.changed;
    row.append(f.same
      ? tag(t("same as the library's"), "", t("{agents} has a copy of the library's {name}, the very same files", { agents, name: f.name }))
      : newer ? tag(t("the library's is newer"), "warn", t("The library's {name} changed after {agents}'s own", { agents, name: f.name }))
      : tag(t("not the library's"), "warn", t("The library has another skill called {name}; this one is {agents}'s own", { agents, name: f.name })));
    if (!f.same) {
      const cmp = button(t("Compare"), "action lib-compare", () => openCopies(f.name));
      cmp.title = t("The library's and each agent's copy of {name}, what differs, and which one to keep", { name: f.name });
      row.append(cmp);
    }
    const own = (ids) => Object.fromEntries(ids.map((id) => [id, [f.name]]));
    const use = button(t("Use the library's"), "action", () => change("skills/use-library-all", { own: own(f.agents) },
      t("{agent} has the library's {name} now; its own is kept with the backups", { agent: agents, name: f.name })));
    use.title = t("Sets {agent}'s own {name} aside with the backups and gives it the library's in its place", { agent: agents, name: f.name });
    row.append(use);
    // given the library's, it is in the agent's way: kept, it isn't given
    if (f.given?.length) {
      const given = f.given.map(nameOf).join(", ");
      const keep = button(t("Keep {agent}'s", { agent: given }), "action", () => change("skills/keep-own-all", { own: own(f.given) },
        t("{agent} keeps its own {name}", { agent: given, name: f.name })));
      row.append(keep);
    }
    return row;
  }

  // A skill's chips, asking first when an agent lit has a skill of its own
  // by that name (629911dw on X): keep its own, the library's not given to
  // it, or the library's in its place, its own set aside with the backups.
  // Nothing the user made is written over without that choice.
  function ownFirst(name, go) {
    const differs = (id) => (lib.sameNameSkills || []).some((f) => f.name === name && !f.same && f.agents.includes(id));
    const w = (next, c) => {
      // a way chosen settles it without asking (#9872)
      if (lib.skillOwnWay === "keep" || lib.skillOwnWay === "library") return go(next, c);
      const lit = litOf(c.parentElement);
      const ask = next.filter((id) => !lit.includes(id) && differs(id));
      if (!ask.length) return go(next, c);
      const rest = next.filter((id) => !ask.includes(id));
      const moved = () => [...rest].sort().join() !== [...lit].sort().join();
      confirmOwnSkill(name, ask, async () => { if (moved()) await go(rest, c); }, async () => {
        if (moved()) await go(rest, c);
        const agents = ask.map(nameOf).join(", ");
        return change("skills/use-library-all", { own: Object.fromEntries(ask.map((id) => [id, [name]])) },
          t("{agent} has the library's {name} now; its own is kept with the backups", { agent: agents, name }));
      });
    };
    w.rows = go.rows;
    w.key = go.key;
    w.used = go.used;
    w.binding = go.binding;
    return w;
  }

  function confirmOwnSkill(name, ids, keep, use) {
    const agents = ids.map(nameOf).join(", ");
    const ed = el("div", "editor lib-editor lib-ownask");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skills), el("b", "", t("{agents} has its own {name}", { agents, name })));
    ed.append(head);
    const fs = ids.map((id) => (lib.sameNameSkills || []).find((x) => x.name === name && x.agents.includes(id))).filter(Boolean);
    if (fs[0]?.libPath) ed.append(copySrc(fs[0].libPath, fs[0].libChanged, "", t("Library")));
    for (const f of new Set(fs)) ed.append(copySrc(f.path, f.changed, f.link, ids.length > 1 ? f.agents.filter((id) => ids.includes(id)).map(nameOf).join(", ") : ""));
    ed.append(el("p", "lib-confirm", t("Keep: {agents} goes on with its own, and isn't given the library's.", { agents })));
    ed.append(el("p", "lib-confirm", t("Use the library's: its own is moved to magpie's backups, where you can get it back, and the library's goes in its place.")));
    const bar = el("div", "bar");
    const k = button(ids.length > 1 ? t("Keep their own") : t("Keep {agent}'s", { agent: agents }), "primary", async () => { closeLibModal(true); await keep(); });
    const go = button(t("Use the library's"), "", async () => { if (await use()) closeLibModal(true); });
    bar.append(el("span", "grow"), k, go);
    ed.append(bar);
    modal = { save: () => k.click() }; // the safe one: nothing the user made moves
    openLib(ed);
  }

  // The library's skill and each agent's own copy by its name that
  // differs, with its place and time (#9872): what differs from the
  // library's is shown for each copy, and the one used is the library's
  // and every agent's; each other is kept with the backups.
  function openCopies(name) {
    const copies = (lib.sameNameSkills || []).filter((f) => f.name === name && !f.same);
    if (!copies.length) return;
    const ed = el("div", "editor lib-editor lib-copies");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.skills), el("b", "", name));
    ed.append(head);
    const pick = (from, said) => async () => { if (await change("skills/pick-copy", { name, path: from }, said)) closeLibModal(true); };
    const line = (who, p, at, link, from) => {
      const r = el("div", "lib-copy");
      const w = el("div", "who");
      w.append(el("div", "name", who), copySrc(p, at, link));
      r.append(w);
      if (from) {
        const wrap = el("div", "ag-diff-wrap lib-diffwrap");
        wrap.hidden = true;
        const d = button(t("Differences"), "action lib-diffbtn", () => {
          wrap.hidden = !wrap.hidden;
          d.setAttribute("aria-expanded", String(!wrap.hidden));
          if (!wrap.hidden && !wrap.childElementCount) showDiff(wrap, name, from, who);
        });
        d.setAttribute("aria-expanded", "false");
        r.append(d);
        r.append(button(t("Use this one"), "action lib-usecopy", pick(from, t("{agent}'s {name} is the library's now; the others are kept with the backups", { agent: who, name }))));
        return [r, wrap];
      }
      r.append(button(t("Use this one"), "action lib-usecopy", pick("", t("Every agent has the library's {name} now; their own are kept with the backups", { name }))));
      return [r];
    };
    ed.append(...line(t("Library"), copies[0].libPath, copies[0].libChanged, ""));
    for (const f of copies) ed.append(...line(f.agents.map(nameOf).join(", "), f.path, f.changed, f.link, f.path));
    ed.append(el("p", "lib-confirm", t("The one you use goes to every agent here; each other copy is moved to magpie's backups, where you can get it back.")));
    modal = { save: () => {} };
    openLib(ed);
  }
  async function showDiff(wrap, name, path, who) {
    wrap.append(el("div", "ag-diff-loading", t("Comparing…")));
    let files;
    try { files = await api("library/skills/diff", { name, path }); } catch (e) { wrap.replaceChildren(el("div", "ag-diff-loading", e.message)); return; }
    const out = el("div", "ag-diff");
    out.append(el("div", "lib-diffkey", t("− the library's · + {agent}'s", { agent: who })));
    for (const f of files || []) {
      const file = el("div", "ag-diff-file");
      file.append(el("div", "ag-diff-path", f.path));
      const row = (op, text, cls) => {
        const l = el("div", "ag-diff-line" + (cls ? " " + cls : ""));
        const c = el("code");
        c.textContent = text;
        l.append(el("span", "op", op), c);
        return l;
      };
      if (f.binary) file.append(row("", t("Not text; it differs"), "lib-diffnote"));
      for (const d of f.lines || []) file.append(d.op === "…" ? row("⋯", "", "lib-diffgap") : row(d.op === " " ? "" : d.op === "-" ? "−" : "+", d.text, d.op === "-" ? "del" : d.op === "+" ? "add" : ""));
      if (f.cut) file.append(row("", t("More differs than is shown"), "lib-diffnote"));
      out.append(file);
    }
    if (!files?.length) out.append(el("div", "ag-diff-loading", t("The same files")));
    wrap.replaceChildren(out);
  }

  // ---------- some found skills, picked, out of the agents at once ----------

  function doneLibraryFirst(kind) {
    return kind === "skills" ? t("Done picking the library's skills first") : kind === "hooks" ? t("Done picking the library's hooks first") : t("Done picking the library's servers first");
  }

  function endFoundPick() { pickFound = ""; foundPicked.clear(); foundErrs.clear(); if (pickAnchor?.set === foundPicked) pickAnchor = null; }

  function foundPickButton(kind) {
    const skills = kind === "skills", hooks = kind === "hooks", on = pickFound === kind;
    const b = button(on ? t("Done") : t("Select"), "action lib-updall lib-select lib-foundselect", () => {
      endFoundPick();
      pickFound = on ? "" : kind;
      render();
    });
    b.dataset.alt = on ? t("Select") : t("Done");
    b.title = on ? (skills ? t("Stop picking skills") : hooks ? t("Stop picking hooks") : t("Stop picking servers"))
      : skills ? t("Pick some of these skills to bring them in or take them out of your agents together") : hooks ? t("Pick some of these hooks to bring them in together") : t("Pick some of these servers to bring them in together");
    // one Select at a time: ending the library's from here would take its
    // bar away above this button, moving it from under the pointer
    if (picking === kind && !on) {
      b.disabled = true;
      b.title = doneLibraryFirst(kind);
    }
    return b;
  }

  function foundPickRow(row, name, label = name, said = "Not removed: {error}") {
    const box = pickBox([name], foundPicked, syncFoundPicks);
    row.prepend(box);
    row.classList.toggle("picked", foundPicked.has(name));
    row.onclick = (e) => box.onclick(e);
    row.onmousedown = noShiftSelect;
    row.title = t("Select {name}", { name: label });
    const why = foundErrs.get(name);
    if (why && !row.classList.contains("lib-pickfailed")) failedRow(row, t(said, { error: why }));
    return row;
  }

  // a row whose last action couldn't be done, its line saying why
  function failedRow(row, text) {
    const sub = row.querySelector(":scope > .who > .sub");
    if (!sub) return;
    row.classList.add("lib-pickfailed");
    sub.className = "sub lib-pickerr";
    sub.textContent = sub.title = text;
  }

  function syncFoundPicks() {
    for (const b of page.querySelectorAll(".lib-found .lib-pickbox, .lib-foundserver .lib-pickbox, .lib-foundbar .lib-pickbox")) paintPick(b);
    const bar = page.querySelector(".lib-foundbar");
    if (bar) bar.replaceWith(foundPickBar());
  }

  // its bar: all of them, how many are picked, Bring in, Remove… (the
  // skills'), Clear and Done
  function foundPickBar(kind = pickFound) {
    const skills = kind === "skills", hooks = kind === "hooks";
    const bar = el("div", "row lib-row lib-pickbar lib-foundbar");
    const all = skills ? foundShown().map((f) => f.name) : hooks ? foundHooksShown().filter((f) => f.hook).map((f) => f.key) : foundServersShown().map((f) => f.server.name);
    const some = all.filter((x) => foundPicked.has(x)), n = some.length;
    const every = el("label", "lib-pickall");
    every.append(pickBox(all, foundPicked, syncFoundPicks), el("span", "", t("All {n}", { n: all.length })));
    every.onclick = (e) => e.stopPropagation();
    bar.append(every, el("span", "lib-pickn" + (n ? "" : " none"), n ? t("{n} selected", { n })
      : skills ? t("Pick skills to bring them in or take them out of your agents together") : hooks ? t("Pick hooks to bring them in together") : t("Pick servers to bring them in together")), el("span", "grow"));
    if (n) {
      const bring = button(t("Bring in"), "action lib-updall lib-pickimport", () => bringInMenu(bring, kind, (skills ? foundShown() : hooks ? foundHooksShown() : foundServersShown()).filter((f) => foundPicked.has(skills ? f.name : hooks ? f.key : f.server.name))));
      bar.append(bring);
      if (skills) {
        const rm = button(t("Remove…"), "action danger lib-updall lib-pickrm", () => confirmRemoveFoundSome(foundShown().filter((f) => foundPicked.has(f.name))));
        rm.title = t("Take the skills picked out of your agents");
        bar.append(rm);
      }
      const c = button(t("Clear"), "lib-updall lib-pickclear", () => { foundPicked.clear(); syncFoundPicks(); });
      c.title = t("Unpick them all");
      bar.append(c);
    }
    bar.append(button(t("Done"), "action lib-updall lib-pickdone", () => { endFoundPick(); render(); }));
    return bar;
  }

  // Bring in, the agents to give them to ticked in the same step
  // (@jtbbtnt54249 on X: "导入资源库然后又给agent,太复杂", and they picked
  // ticking them as they are brought in): the app menu of the agents that
  // can take them, Bring in at its foot. One that has every one of them
  // already is ticked and stays so: bringing in leaves it what it had, and
  // nothing is taken from an agent here. The others start unticked, as a
  // plain Bring in gave them nothing; a tick gives every one of them to it.
  // Twins (one skills folder or MCP file) are one line, named as their
  // chip is; an agent not chosen on the Agents page is listed only when
  // it has them, or no agent is chosen. A click outside brings in nothing.
  // A found hook (#9245) is its agent's, and the library hook's it joins;
  // an agent that can't take it is greyed, saying why, as its chip is.
  function bringInMenu(b, kind, found) {
    if (changing || !found.length) return;
    const skills = kind === "skills", hooks = kind === "hooks", items = skills || hooks ? found : found.map((f) => f.server);
    const has = (it) => skills ? [...it.agents, ...(it.copies || [])] : hooks ? [it.agent, ...(lib.hooks || []).find((h) => h.name === it.joins)?.agents || []] : it.agents || [];
    const all = skills ? skillAgents() : hooks ? hookAgents() : mcpAgents(), seen = new Set(), opts = [], add = [];
    for (const a of all) {
      if (seen.has(a.id)) continue;
      const ids = [a.id, ...(a.twins || []).filter((id) => all.some((x) => x.id === id))];
      for (const id of ids) seen.add(id);
      if (!skills && !hooks && !items.some((s) => reaches(s)(a))) continue;
      const name = ids.map(nameOf).reduce((m, x) => (x.length < m.length ? x : m));
      const no = hooks && items.map((f) => hookBlocked(f.hook)(a)).find(Boolean);
      if (items.every((it) => ids.some((id) => has(it).includes(id)))) opts.push({ v: "\x00", ticked: true, name, literalName: true, note: "" });
      else add.push({ a, o: no ? { v: "\x00", ticked: false, off: true, name, literalName: true, note: no } : { v: a.id, ids, name, literalName: true, note: "" } });
    }
    const listed = inView(add.map((x) => x.a));
    opts.push(...add.filter((x) => listed.includes(x.a)).map((x) => x.o));
    opts.push({ v: "\x02", go: true, always: true, name: t("Bring in"), literalName: true, note: "" });
    openProtoMenu(b, opts, [], (ids) => bringIn(kind, items.map((x) => hooks ? x.hook.name : x.name), ids.flatMap((v) => opts.find((o) => o.v === v).ids), opts.filter((o) => o.ticked || ids.includes(o.v)).map((o) => o.name), b, hooks && items.map((f) => f.key)),
      "Agents", "", "right", false, opts.length > 9 ? "Find an agent" : "");
  }

  // brought into the library, then given to the agents ticked, each agent
  // the ones it can be (a skill it reads itself from ~/.agents/skills is
  // left as it is). One that couldn't be brought in is said, stays in the
  // agents' list, and isn't given. Hooks are brought in by their keys,
  // several each that can be (a hook alone all or nothing), and given by
  // the names the library answers they have now. Bring in all of the
  // hooks (own) gives none to more agents, and names the ones they are for.
  async function bringIn(kind, names, agents, who, b, keys, own) {
    if (changing) return;
    const skills = kind === "skills", hooks = kind === "hooks", one = names.length === 1;
    const before = hooks ? lib.foundHooks || [] : [];
    changing = true;
    b.disabled = true;
    saving(b, t("Bringing in…"));
    try {
      let v = await api("library/" + kind + "/" + (keys ? (keys.length > 1 ? "import-some" : "import") : one ? "import" : skills ? "import-all" : "import-some"), keys ? { names: keys } : one ? { name: names[0] } : { names });
      take(v);
      const first = v.result || {}, no = first.unimported || [], got = first.brought;
      const foundOf = (k) => before.find((f) => f.key === k);
      // a hook is said by whose it is and when it runs, and why by the
      // page's own words where it is one the library can't keep
      const what = (p) => { const f = hooks && foundOf(p.what.replace(/^hook:/, "")); return f ? foundHookSaid(f) : hooks && p.agent ? nameOf(p.agent) : p.what.replace(/^(skill|mcp|hook):/, ""); };
      const whyOf = (p) => { const f = hooks && foundOf(p.what.replace(/^hook:/, "")); return f && !f.hook ? foundHookWhy(f) : p.error; };
      const failed = new Set(no.map(what));
      const brought = keys && got ? [...new Set(keys.filter((k) => got[k]).map((k) => got[k]))] : names.filter((x) => !failed.has(x));
      if (own) who = hookAgents().filter((a) => keys.some((k) => got?.[k] && foundOf(k)?.agent === a.id)).map((a) => a.name);
      const by = new Map();
      for (const id of agents) {
        const ns = skills ? brought.filter((n) => !lib.skills.find((s) => s.name === n)?.always?.includes(id)) : brought;
        const k = ns.join("\n");
        if (!ns.length) continue;
        if (!by.has(k)) by.set(k, { names: ns, agents: [] });
        by.get(k).agents.push(id);
      }
      for (const g of by.values()) take(v = await api("library/" + kind + "/agents-some", { names: g.names, agents: g.agents, on: true }));
      if (pickFound === kind) endFoundPick();
      if (hooks) unbrought(no, before);
      const n = brought.length, agentsSaid = who.join(", "), named = agents.length || (own && who.length);
      const done = n === 1 ? (named ? t("{name} is in the library now, for {agents}", { name: brought[0], agents: agentsSaid }) : t("{name} is in the library now", { name: brought[0] }))
        : skills ? (named ? t("{n} skills are in the library now, for {agents}", { n, agents: agentsSaid }) : t("{n} skills are in the library now", { n }))
        : hooks ? (named ? t("{n} hooks are in the library now, for {agents}", { n, agents: agentsSaid }) : t("{n} hooks are in the library now", { n }))
        : named ? t("{n} servers are in the library now, for {agents}", { n, agents: agentsSaid }) : t("{n} servers are in the library now", { n });
      if (no.length) status(done + " · " + t("{name} wasn't brought in: {error}", { name: what(no[0]), error: whyOf(no[0]) }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 10000);
      // what either step met (an agent's file it couldn't write) is said
      else report(v.result === first ? first : { ...v.result, problems: [...first.problems || [], ...v.result?.problems || []] }, done);
    } catch (e) {
      status(e.message, "err", 6000);
    } finally {
      changing = false;
      b.disabled = false;
      doneSaving(b);
    }
    render();
  }

  // the found hooks that weren't brought in say why on their rows. A key
  // is the entry's place among its same ones, so one left beside its twin
  // brought in has a new key: it is found again by what it is
  function unbrought(no, before) {
    foundErrs.clear();
    const left = foundHooksShown(), used = new Set();
    const same = (a, b) => a.agent === b.agent && a.event === b.event && a.file === b.file && (a.matcher || "") === (b.matcher || "") && a.commands.join("\n") === b.commands.join("\n");
    for (const p of no) {
      const f = before.find((x) => x.key === p.what.replace(/^hook:/, ""));
      const now = f && left.find((x) => !used.has(x.key) && same(x, f));
      if (!now) continue;
      used.add(now.key);
      foundErrs.set(now.key, f.hook ? p.error : foundHookWhy(f));
    }
  }

  // asked first, as a row's Remove asks: one alone is said as its row's
  // sheet says it; several, how many and where they go
  function confirmRemoveFoundSome(some) {
    const names = some.map((f) => f.name), n = names.length;
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", n === 1 ? t("Remove {name}?", { name: names[0] }) : t("Remove {n} skills?", { n })));
    ed.append(head);
    // kept: folders moved to the backups, or deleted when no copy is kept,
    // an entry in ~/.agents/skills too: it leaves that folder either way
    // (@Eternalfate__ on X: most skills are there, and had no tick)
    const linked = some.filter((f) => f.link).length, kept = n - linked;
    const keep = keepLines(ed, (keep) => n === 1 ? foundSaid(some[0], keep) : (() => {
      const lines = [];
      const agents = [...new Set(some.flatMap((f) => [...f.agents, ...(f.copies || [])]))].map(nameOf).filter(Boolean);
      if (agents.length) lines.push(t("They are taken out of {agents}.", { agents: agents.join(", ") }));
      const shared = some.filter((f) => f.shared && !f.link).length;
      const where = [];
      if (kept) where.push(keep ? t("{n} folders are moved to magpie's backups (Backups, at the top of the Library), not deleted.", { n: kept })
        : t("{n} folders are deleted, with no copy kept.", { n: kept }));
      if (linked) where.push(t("{n} linked from folders of your own are only unlinked: those folders stay where they are.", { n: linked }));
      lines.push(where.join(" "));
      if (shared) lines.push(keep ? t("{n} have an entry in the shared skills folder, which goes to the backups too, so no agent reads them from there.", { n: shared })
        : t("{n} have an entry in the shared skills folder, which is deleted too, so no agent reads them from there.", { n: shared }));
      if (some.some((f) => f.others?.length)) lines.push(t("Another agent's own skill by one of these names stays."));
      return lines;
    })(), kept > 0);
    const bar = el("div", "bar");
    const go = button(n === 1 ? t("Remove") : t("Remove {n}", { n }), "primary danger-fill", async () => { go.disabled = true; if (await removeFoundSome(names, !keep())) closeLibModal(true); else go.disabled = false; });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click(), dirty: () => false }; // the keep box is a choice, not an edit to lose
    openLib(ed);
  }

  // as the library's Remove… (#1852): the ones taken out leave the list and
  // the picks; one that couldn't be stays picked and says why on its row;
  // none taken out (the change refused) leaves the sheet open with why
  async function removeFoundSome(names, noBackup) {
    const what = (p) => p.what.replace(/^skill:/, "");
    try {
      const v = await api("library/skills/remove-found-some", noBackup ? { names, noBackup } : { names });
      take(v);
      const res = v.result || {}, no = res.unremoved || [];
      foundErrs.clear();
      for (const p of no) foundErrs.set(what(p), p.error);
      const gone = names.filter((x) => !foundErrs.has(x));
      for (const x of gone) foundPicked.delete(x);
      const done = gone.length === 1 ? t("{name} removed", { name: gone[0] }) : t("{n} skills removed", { n: gone.length });
      if (no.length) status((gone.length ? done + " · " : "") + t("{name} wasn't removed: {error}", { name: what(no[0]), error: no[0].error }) + (no.length > 1 ? " " + t("(and {n} more)", { n: no.length - 1 }) : ""), "warn", 10000);
      else report(res, done);
      render();
      return true;
    } catch (e) {
      status(e.message, "err", 6000);
      foundErrs.clear();
      if (names.length === 1) foundErrs.set(names[0], e.message);
      render();
      return false;
    }
  }

  // what removing one skill of the agents' own does, its folder kept in
  // the backups or (keep false) deleted
  function foundSaid(f, keep) {
    const agents = [...f.agents, ...(f.copies || [])].map(nameOf).filter(Boolean);
    return [
      !agents.length ? (keep ? t("Its folder is moved to magpie's backups.") : t("Its folder is deleted, with no copy kept."))
        : f.link ? t("It is taken out of {agents}. The folder it was linked from stays where it is.", { agents: agents.join(", ") })
        : keep ? t("It is taken out of {agents}, and its folder is moved to magpie's backups.", { agents: agents.join(", ") })
        : t("It is taken out of {agents}, and its folder is deleted, with no copy kept.", { agents: agents.join(", ") }),
      // its entry in ~/.agents/skills leaves it either way, deleted with
      // its folder when no copy is kept; a link there only goes
      f.shared && (f.link ? t("Its link in {path} goes too, so no agent reads it from there.", { path: f.shared })
        : keep ? t("Its entry in {path} goes to the backups too, so no agent reads it from there.", { path: f.shared })
        : t("Its entry in {path} is deleted too, so no agent reads it from there.", { path: f.shared })),
      f.others?.length && t("{agents} has another skill by this name; that one stays.", { agents: f.others.map(nameOf).join(", ") }),
    ];
  }

  function confirmRemoveFoundSkill(f) {
    const ed = el("div", "editor lib-editor");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name}?", { name: f.name })));
    ed.append(head);
    const keep = keepLines(ed, (keep) => foundSaid(f, keep), !f.link);
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => { if (await change("skills/remove-found", keep() ? { name: f.name } : { name: f.name, noBackup: true }, t("{name} removed", { name: f.name }))) closeLibModal(true); });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click(), dirty: () => false }; // the keep box is a choice, not an edit to lose
    openLib(ed);
  }

  // ---------- the market ----------

  // What the market offers: popular and featured ones until the reader
  // searches. Kept across renders; asked for the first time a tab shows it.
  const market = {
    mcp: { q: "", items: null, error: "", loading: false, seq: 0, timer: 0, custom: null, shown: 0 },
    skills: { q: "", items: null, error: "", loading: false, seq: 0, timer: 0, shown: 0 },
    pi: { q: "", items: null, error: "", loading: false, seq: 0, timer: 0, shown: 0 },
    claude: { q: "", items: null, error: "", loading: false, seq: 0, timer: 0, shown: 0 },
  };
  // how many cards a list shows at first, and each Show more adds
  const MARKET_PAGE = 60;
  // Who uses each server, by its market id: the computers whose library
  // had it in the last week (usemagpie.ai, through /api/plugins/counts),
  // asked at most hourly. A server with USED of them goes first, most used
  // first; the rest keep the market's own order, featured first.
  const USED = 20;
  let serverUsers = {}, usersAsked = 0, usersAsk = null;
  function askServerUsers() {
    if (!usersAsk || Date.now() - usersAsked > 36e5) {
      usersAsked = Date.now();
      usersAsk = api("plugins/counts").then((r) => { serverUsers = r.servers || {}; }, () => { usersAsked = Date.now() - 36e5 + 6e4; }); // a failed ask is tried again in a minute, not with every search
    }
    return usersAsk;
  }
  const usersOf = (x) => serverUsers[x.id]?.users || 0;
  function byUse(items) {
    const used = items.filter((x) => usersOf(x) >= USED).sort((a, b) => usersOf(b) - usersOf(a));
    return used.length ? [...used, ...items.filter((x) => usersOf(x) < USED)] : items;
  }
  const asked = new Set(); // skills whose description has been asked for

  // The repositories GitHub's search finds for the words, asked beside
  // skills.sh's list; null when the search has moved on.
  async function askRepos(q, seq) {
    if (q.length < 2 || isSkillAddress(q)) return { items: [] };
    // GitHub takes only a few searches a minute: none for a word half typed
    await new Promise((ok) => setTimeout(ok, 250));
    if (seq !== market.skills.seq) return null;
    try { return await api("library/market/skill-repos?q=" + encodeURIComponent(q)); } catch (e) { return { error: e.message }; }
  }
  // the ones none of skills.sh's skills here are from
  function ownRepos(m) {
    const listed = new Set((m.items || []).filter((x) => !x.featured && x.source).map((x) => x.source.toLowerCase()));
    return (m.repos || []).filter((r) => !listed.has(r.repo.toLowerCase()));
  }
  function takeRepos(m, r, same) {
    // the same words asked again (a skill was added): what was found stays
    if (same && m.repos?.length && !r?.items?.length) return;
    m.repos = r ? r.items || [] : null;
    m.reposError = r?.error ? r.cause || r.error : "";
    if (!same) m.lateAt = undefined;
  }
  // GitHub's answer after the list was drawn: its cards go under the ones
  // shown, so nothing the reader is looking at moves.
  function lateRepos(m, r, seq) {
    if (!r || seq !== m.seq) return;
    const was = entriesOf("skills").slice(0, m.shown);
    takeRepos(m, r);
    m.lateAt = was.length;
    m.shown += ownRepos(m).length;
    drawMarket("skills", undefined, was);
  }

  async function fetchMarket(kind) {
    const m = market[kind];
    const seq = ++m.seq, same = m.asked === m.q.trim();
    let q = m.q.trim(), repos = null, first = null;
    if (kind === "skills") {
      if (isSkillAddress(q) && !(q = repoAsked(q))) {
        // a folder or another git address: only Find skills can read it
        Object.assign(m, { items: [], error: "", failed: null, loading: false, asked: m.q.trim() });
        takeRepos(m, {});
        drawMarket(kind);
        return;
      }
      repos = askRepos(q, seq);
      // waited for only briefly, unless the reader's order is by its stars
      first = sortOf("mktSkills", [...SKILL_MKT_SORTS, BY_STARS]) === "stars" ? repos
        : Promise.race([repos, new Promise((ok) => setTimeout(ok, 1200))]);
    }
    m.loading = true;
    drawMarket(kind);
    // the counts are asked beside the list, and waited for only briefly:
    // a list already drawn is never reordered under the reader
    const users = kind === "mcp" ? askServerUsers() : null;
    try {
      const r = await api("library/market/" + ({ mcp: "servers", skills: "skills", pi: "pi", claude: "claude" })[kind] + "?q=" + encodeURIComponent(q));
      if (users) await Promise.race([users, new Promise((ok) => setTimeout(ok, 1000))]);
      const got = await first;
      if (seq !== m.seq) return;
      if (repos) takeRepos(m, got, same);
      m.items = r.items || [];
      // a search keeps the registry's ranking
      m.byUse = kind === "mcp" && !m.q.trim() && m.items.some((x) => usersOf(x) >= USED);
      if (m.byUse) m.items = byUse(m.items);
      m.shown = same ? Math.max(m.shown, MARKET_PAGE) : MARKET_PAGE;
      m.asked = m.q.trim();
      m.error = r.error || "";
      // the source that didn't answer when the rest did (#1589)
      m.failed = r.failed ? { source: r.failed, cause: r.cause || "" } : null;
      // a search that is an address nothing listed is at: the server
      // there, to add by hand
      m.custom = r.custom || null;
      // a search that names a Pi package outright (eachg0 on X): it,
      // to install as named
      m.direct = r.direct || null;
    } catch (e) {
      const got = await first;
      if (seq !== m.seq) return;
      if (repos) takeRepos(m, got, same);
      m.items = m.items || [];
      m.custom = null;
      m.direct = null;
      m.failed = null;
      m.error = e.message;
    }
    m.loading = false;
    drawMarket(kind);
    if (kind === "skills") {
      describeSkills();
      if (!m.repos) repos.then((r) => lateRepos(m, r, seq));
    }
    if (kind === "pi" || kind === "claude") return;
    // The market reads the library as it is now; one it calls added that
    // this page doesn't list was added elsewhere — another window, the CLI.
    const mine = new Set((kind === "mcp" ? lib?.servers : lib?.skills)?.map((x) => x.name) || []);
    if (lib && m.items.some((x) => x.have && !mine.has(x.have))) quietLoad();
  }

  // The descriptions skills.sh doesn't list, read from each SKILL.md.
  async function describeSkills() {
    // a repository's card names its skills: only a skill's own card waits for its about
    const ids = (market.skills.items ? entriesOf("skills").slice(0, market.skills.shown) : []).filter((x) => !x.skills && !x.description && !asked.has(x.id)).map((x) => x.id).slice(0, 60);
    if (!ids.length) return;
    ids.forEach((id) => asked.add(id));
    try {
      const about = await api("library/market/about", { ids });
      const names = new Map();
      for (const x of market.skills.items || []) if (about[x.id]) { x.description = about[x.id]; names.set(x.id, x.name); }
      for (const [id, d] of Object.entries(about)) {
        const p = page.querySelector(`.mk-card[data-id="${CSS.escape(id)}"] .mk-desc`);
        if (p && d) { aboutIn(p, names.get(id), d, true); p.classList.remove("wait"); }
      }
    } catch {}
    for (const p of page.querySelectorAll(".mk-desc.wait")) { p.classList.remove("wait"); p.textContent = ""; }
  }

  function discover(kind) {
    const m = market[kind];
    const box = el("section", "mk");
    box.dataset.market = kind;
    const rh = el("div", "row-head");
    rh.append(el("span", "label", t("Discover")), el("span", "grow"));
    const note = el("span", "note mk-note");
    rh.append(note);
    if (kind === "skills") rh.append(skillSort(box));
    box.append(rh);
    const find = el("div", "mk-find");
    const inp = el("input");
    inp.type = "search";
    inp.dataset.lib = "market-" + kind;
    inp.placeholder = kind === "mcp" ? t("Search MCP servers — GitHub, Postgres, Figma…") : kind === "pi" ? t("Search Pi packages on npm, or enter a package or git URL…")
      : kind === "claude" ? t("Search Claude plugins — GitHub, Figma, testing…") : t("Search skills.sh and GitHub, or enter owner/repo, a git address or a folder…");
    inp.spellcheck = false;
    inp.autocomplete = "off";
    inp.value = m.q;
    inp.oninput = () => {
      m.q = inp.value;
      clearTimeout(m.timer);
      const q = m.q.trim();
      // the Claude plugins' search finds the installed ones too
      if (kind === "claude") filterPlugins(box.closest(".lib-body") || page);
      if (kind === "skills") {
        if (probe && probe.source !== q) dropProbe();
        drawFind();
      }
      if (kind !== "mcp" && kind !== "claude" && q.length === 1) return;
      m.timer = setTimeout(() => fetchMarket(kind), 320);
    };
    inp.onkeydown = (e) => {
      e.stopPropagation();
      if (e.key === "Escape" && inp.value) { e.preventDefault(); inp.value = ""; inp.oninput(); }
      else if (e.key === "Enter" && kind === "skills" && isSkillAddress(inp.value.trim())) findSkills(inp.value.trim());
      else if (e.key === "Enter") { clearTimeout(m.timer); fetchMarket(kind); }
    };
    find.append(glyph(GLYPH.search, "lib-mini"), inp, el("span", "mk-spin"));
    box.append(find);
    // an address in the search: Find skills reads what is there, and it is
    // listed under the line to pick from
    const go = button("", "action", () => findSkills(m.q.trim()));
    go.dataset.lib = "find-skills";
    const under = el("div", "list lib-card lib-install");
    const drawFind = () => {
      go.hidden = !isSkillAddress(m.q.trim());
      go.textContent = probing ? t("Looking…") : t("Find skills");
      go.disabled = probing;
      go.classList.toggle("busy", probing);
      under.hidden = !probe?.box && !probe?.found;
      under.replaceChildren(...(under.hidden ? [] : [probe.found ? probeResult(probe) : probe.box]));
    };
    if (kind === "skills") {
      find.append(go);
      box.append(under);
      drawFind();
    }
    // the descriptions' translation asked for first, over them (abouts.js)
    const ask = window.translateAskLine?.("market-" + kind);
    if (ask) box.append(ask);
    box.append(el("div", "mk-grid"));
    drawMarket(kind, box); // now, so the page keeps its scroll across a render
    if (!m.items && !m.loading) queueMicrotask(() => fetchMarket(kind));
    return box;
  }

  function skillSort(box) {
    const m = market.skills, sorts = skillMktSorts();
    const b = mktSort(sortOf("mktSkills", sorts), (v) => {
      try { localStorage.setItem("magpie.sort.mktSkills", v); } catch {}
      m.shown = MARKET_PAGE;
      m.lateAt = undefined;
      drawMarket("skills", box);
      describeSkills();
    }, sorts);
    b.dataset.sorts = sorts.length;
    return b;
  }

  // was: the entries whose cards stay as they are, with what is new under
  // them; a card drawn again fades in again and loses a click half made
  function drawMarket(kind, box = page.querySelector(`.mk[data-market="${kind}"]`), was = []) {
    if (!box) return;
    const m = market[kind];
    const q = m.q.trim();
    box.classList.toggle("loading", m.loading);
    const note = box.querySelector(".mk-note");
    const found = (m.items?.length || 0) + (kind === "skills" ? ownRepos(m).length : 0);
    const sort = kind === "skills" && box.querySelector(".mk-sort");
    if (sort && +sort.dataset.sorts !== skillMktSorts().length) sort.replaceWith(skillSort(box));
    const at = kind === "skills" && isSkillAddress(q); // read by Find skills
    note.textContent = at && !found ? "" : q && m.items ? (found === 1 ? t("1 result") : t("{n} results", { n: found }))
      : kind === "mcp" ? (m.byUse ? t("Most used first, then featured and the MCP Registry") : t("Featured, and the official MCP Registry")) : kind === "pi" ? t("Most downloaded on npm") : kind === "claude" ? t("Claude Code's official marketplace") : t("Popular on skills.sh");
    const grid = box.querySelector(".mk-grid");
    const kept = [...grid.querySelectorAll(":scope > .mk-card")].slice(0, was.length);
    const said = kept.length ? grid.querySelector(":scope > .mk-partial") : null;
    for (const c of [...grid.children]) if (c !== said && !kept.includes(c)) c.remove();
    if (!m.items) {
      for (let i = 0; i < 6; i++) {
        const c = el("div", "mk-card mk-skel");
        const top = el("div", "mk-top");
        const lines = el("div", "mk-who");
        const a = el("span", "skeleton"); a.style.cssText = "width:55%;height:10px";
        const b = el("span", "skeleton"); b.style.cssText = "width:35%;height:8px";
        lines.append(a, b);
        top.append(el("span", "mk-icon skeleton"), lines);
        const d = el("span", "skeleton"); d.style.cssText = "width:90%;height:8px;margin-top:4px";
        c.append(top, d);
        grid.append(c);
      }
      return;
    }
    // one source not answering while the others did is a short list, not
    // a failed search: it says which one, over what the rest found (#1589)
    if (m.error && m.failed && m.items.length) {
      const msg = el("div", "mk-msg mk-partial", kind === "mcp"
        ? t("The MCP Registry didn't answer ({error}), so these are only magpie's featured servers that match.", { error: m.failed.cause })
        : kind === "pi" ? t("npm's search didn't answer ({error}), so these are only the matches among the most downloaded packages.", { error: m.failed.cause })
        : found > m.items.length ? t("skills.sh's search didn't answer ({error}), so most of its matches are missing here.", { error: m.failed.cause })
        : t("skills.sh's search didn't answer ({error}), so these are only the matches among magpie's picks and the most installed skills.", { error: m.failed.cause }));
      if (said) said.replaceWith(msg); else grid.append(msg);
    } else if (m.error) grid.append(el("div", "mk-msg err", m.error));
    if (kind === "mcp" && q && m.custom) grid.append(customAt(q, m.custom, m.items.length));
    else if (kind === "pi" && q && m.direct) grid.append(piCard(m.direct));
    else if (!found && !m.error) {
      if (!at || !probe?.box && !probe?.found) grid.append(el("div", "mk-msg", at ? t("Find skills reads what is at {q}.", { q }) : q ? t("Nothing matches “{q}”.", { q }) : t("Nothing to show.")));
      if (!m.reposError) return;
    }
    if (kind === "skills" && m.reposError) grid.append(el("div", "mk-msg mk-partial" + (m.lateAt === undefined ? "" : " late"), t("GitHub's search didn't answer ({error}), so these are only skills.sh's.", { error: t(m.reposError) })));
    const all = entriesOf(kind);
    kept.forEach((c, i) => { if (!c.querySelector(".mk-stars")) starsIn(c.querySelector(".mk-foot"), was[i].stars = all[i].stars); });
    for (const x of all.slice(kept.length, m.shown)) grid.append(cardOf(kind, x));
    moreCards(kind, grid);
  }

  const cardOf = (kind, x) => kind === "mcp" ? serverCard(x) : kind === "pi" ? piCard(x) : kind === "claude" ? claudeCard(x) : x.skills ? repoCard(x) : skillCard(x);

  // What a list shows, a card each. skills.sh lists a repository's skills
  // one by one (Ethereal499 on X: mattpocock/skills' all apart), so two or
  // more from one repository are one card, the repository, where it first
  // comes in the list; it opens on its skills, to pick all or a few.
  // magpie's own keep cards of their own.
  function entriesOf(kind) {
    const m = market[kind];
    if (kind !== "skills") return m.items;
    const pick = sortOf("mktSkills", skillMktSorts());
    if (m.entriesFor === m.items && m.entriesBy === pick && m.entriesRepos === m.repos && m.entriesLate === m.lateAt) return m.entries;
    const by = new Map(), out = [];
    for (const x of m.items) {
      if (x.featured || !x.source) { out.push(x); continue; }
      const k = x.source.toLowerCase();
      let g = by.get(k);
      if (!g) { g = { repo: x.source, icon: x.icon, skills: [] }; by.set(k, g); out.push(g); }
      g.skills.push(x);
    }
    const stars = new Map((m.repos || []).map((r) => [r.repo.toLowerCase(), r.stars]));
    for (const x of m.items) x.stars = stars.get((x.source || "").toLowerCase());
    for (const [k, g] of by) g.stars = stars.get(k);
    m.entries = out.map((e) => (e.skills?.length === 1 ? e.skills[0] : e));
    // the most installed first, a repository's card by its skills' installs
    // together, as its card counts them; the rest keep their order
    if (pick === "installs") m.entries.sort((a, b) => installsOf(b) - installsOf(a));
    // GitHub's own: one after every two of skills.sh's, so neither list
    // waits under the other; after the ones with installs, or by stars
    const own = ownRepos(m).map((r) => ({ ...r, skills: [] }));
    if (m.lateAt !== undefined) m.entries.splice(m.lateAt, 0, ...own);
    else if (pick === "match") {
      const from = m.entries.findIndex((e) => !e.featured), rest = from < 0 ? [] : m.entries.splice(from);
      while (rest.length || own.length) m.entries.push(...rest.splice(0, 2), ...own.splice(0, 1));
    } else m.entries.push(...own);
    if (pick === "stars" && m.lateAt === undefined) m.entries.sort((a, b) => (b.stars ?? -1) - (a.stars ?? -1));
    Object.assign(m, { entriesFor: m.items, entriesBy: pick, entriesRepos: m.repos, entriesLate: m.lateAt });
    return m.entries;
  }

  // The rest of a long list, a page at a time: the cards added under the
  // ones shown, which stay where they are.
  function moreCards(kind, grid) {
    const m = market[kind];
    const all = entriesOf(kind);
    const left = all.length - m.shown;
    if (left <= 0) return;
    const more = button(t("Show more ({n} left)", { n: left.toLocaleString(intlLang()) }), "mk-more", () => {
      const from = m.shown;
      m.shown += MARKET_PAGE;
      more.before(...all.slice(from, m.shown).map((x) => cardOf(kind, x)));
      more.remove();
      moreCards(kind, grid);
      if (kind === "skills") describeSkills();
    });
    grid.append(more);
  }

  // An address searched for that nothing listed is at: say so, over the
  // servers found by its name if any, and offer to add it by hand — the
  // form filled in with what the address says (an endpoint, a package).
  function customAt(q, c, found) {
    const box = el("div", "mk-msg mk-custom");
    box.append(el("span", "", found ? t("None of these is at {q} — they're found by its name.", { q }) : t("Nothing listed is at {q}.", { q })));
    box.append(button(t("＋ Add it yourself…"), "action", () => editServer(null, {
      name: c.name || "", transport: c.transport || "stdio", command: c.command || "", args: c.args || [], env: {},
      url: c.url || "", headers: {}, agents: chosenOf(mcpAgents()).map((a) => a.id),
    })));
    return box;
  }

  // A real picture: the project's own logo or its owner's, through magpie so
  // it's cached; its initial on a tile when there's none.
  function logo(url, name) {
    const box = el("span", "mk-icon");
    const fallback = () => { box.replaceChildren(el("span", "mk-mono", (name || "?").replace(/^[^a-z0-9]+/i, "").charAt(0).toUpperCase() || "?")); box.classList.add("mono"); };
    if (!url) { fallback(); return box; }
    const img = el("img");
    img.alt = "";
    img.decoding = "async";
    img.loading = "lazy";
    img.referrerPolicy = "no-referrer";
    // a server's own icon, picked here (library/server_icon.go)
    const own = url.startsWith("own:");
    img.src = own ? "api/library/mcp-icon/" + encodeURIComponent(url.slice(4))
      : url.startsWith("file:") ? "api/icons/" + encodeURIComponent(url.slice(5))
      : "api/library/icon?u=" + encodeURIComponent(url);
    if (/\.svg(\?|$)/i.test(url)) box.classList.add("svg");
    // a first fetch from GitHub can fail once (magpie-community's avatar
    // showed an M on the user's first look), so it's asked once more
    img.onerror = () => {
      if (own || img.dataset.again) return fallback();
      img.dataset.again = "1";
      setTimeout(() => { if (img.isConnected) img.src = "api/library/icon?again=1&u=" + encodeURIComponent(url); }, 2000);
    };
    box.append(img);
    return box;
  }

  function compact(n) {
    if (n >= 1e6) return (n / 1e6).toFixed(n >= 1e7 ? 0 : 1).replace(/\.0$/, "") + "M";
    if (n >= 1e3) return (n / 1e3).toFixed(n >= 1e4 ? 0 : 1).replace(/\.0$/, "") + "K";
    return String(n);
  }

  function runsLabel(x) {
    if (x.transport !== "stdio") return x.signIn ? t("Remote · sign-in") : t("Remote");
    return x.runs || t("Local");
  }
  const needsKey = (x) => x.inputs?.some((i) => i.required);
  // the featured servers' words are magpie's own, so they're translated
  const about = (x) => (x.featured ? t(x.description) : x.description) || "";
  // a paragraph of x's description in the GUI's language: magpie's own
  // words through t(), the market's through aboutIn (abouts.js), which
  // asks for their translation once they're seen
  const aboutIn = window.aboutIn || ((p, name, text, title) => { p.textContent = text || ""; if (title) p.title = text || ""; return p; });
  function descIn(cls, x, title) {
    const p = el("p", cls);
    const own = x.featured ? t(x.description || "") : "";
    if (!own || own === x.description) return aboutIn(p, x.title || x.name, x.description || "", title);
    p.textContent = own;
    if (title) p.title = own;
    return p;
  }

  // ---------- a skill's download (download.go) ----------
  // A bar that fills as the skill's files come, or runs along while their
  // size isn't known, with × to stop it: nothing of it is kept. One that
  // fails says why in the bar's place, with Try again, and × takes it away
  // (NiroD721 on X: a bad line was "Adding…" for minutes, with no way out).
  // run(job, ctl) makes the request that downloads, naming it job, and
  // calls ctl.installing() once the library's change begins, which can't
  // be stopped. The promise is run's answer, or null once × gave it up;
  // its stop() is that ×. onState hears "run", "failed" (with the error)
  // and "" (over).
  function download(box, run, onState) {
    let stop = () => {};
    const done = new Promise((resolve) => {
      const settle = (v) => { stop = () => {}; box.dataset.dl = ""; onState?.(""); resolve(v); };
      const go = () => {
        const job = "dl-" + Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
        let over = false, timer = 0;
        const end = () => { over = true; clearTimeout(timer); };
        const track = el("div", "lib-dl-track wait");
        const fill = el("div", "lib-dl-fill");
        track.append(fill);
        track.setAttribute("role", "progressbar");
        track.setAttribute("aria-label", t("Downloading…"));
        const x = dlX(t("Cancel"), () => stop());
        const bar = el("div", "lib-dl");
        bar.append(track, x);
        box.replaceChildren(bar);
        box.dataset.dl = "run";
        onState?.("run");
        stop = () => {
          end();
          api("library/download/cancel", { job }).catch(() => {});
          settle(null);
        };
        const ctl = { installing: () => { x.hidden = true; track.classList.remove("wait"); fill.style.transform = "none"; } };
        const poll = async () => {
          const st = await api("library/download?job=" + encodeURIComponent(job)).catch(() => null);
          if (over) return;
          if (st?.phase === "install") ctl.installing();
          else if (st?.phase === "download") {
            const known = st.total > 0, f = known ? Math.min(1, st.got / st.total) : 0;
            track.classList.toggle("wait", !known);
            fill.style.transform = known ? `scaleX(${f})` : "";
            if (known) track.setAttribute("aria-valuenow", Math.round(f * 100));
            else track.removeAttribute("aria-valuenow");
          }
          timer = setTimeout(poll, 250);
        };
        timer = setTimeout(poll, 120);
        run(job, ctl).then((v) => {
          if (over) return;
          end();
          settle(v);
        }, (e) => {
          if (over) return;
          end();
          if (e.code === "download_cancelled") return settle(null);
          const failed = el("div", "lib-dl failed");
          const said = el("span", "lib-dl-err", e.message);
          said.title = e.message;
          failed.append(said, button(t("Try again"), "lib-dl-again", go), dlX(t("Remove"), () => settle(null)));
          box.replaceChildren(failed);
          box.dataset.dl = "failed";
          stop = () => settle(null);
          onState?.("failed", e.message);
        });
      };
      go();
    });
    done.stop = () => stop();
    return done;
  }
  function dlX(label, onclick) {
    const b = el("button", "lib-dl-x");
    b.type = "button";
    b.title = label;
    b.setAttribute("aria-label", label);
    b.append(svg(GLYPH.x, 10, 1.7));
    b.onclick = (e) => { e.stopPropagation(); onclick(); };
    return b;
  }

  // a market skill's Add: its download shown in the button's place
  function addSkillButton(x) {
    if (x.have) return addButton(x);
    const slot = el("span", "mk-addslot");
    slot.onclick = (e) => e.stopPropagation(); // the card behind opens its sheet
    const b = button(t("Add"), "action mk-add", async () => {
      const ok = await download(slot, (job, ctl) => checkedAdd(x, job, ctl));
      if (!ok && slot.isConnected) slot.replaceChildren(b);
    });
    slot.append(b);
    return slot;
  }

  function addButton(x, onAdd) {
    if (x.have) {
      const b = el("span", "mk-have");
      b.append(svg(CHECK, 11, 2), el("span", "", t("Added")));
      b.title = x.have === x.name ? t("In the library") : t("In the library as {name}", { name: x.have });
      return b;
    }
    const b = button(t("Add"), "action mk-add", async (e, btn) => {
      btn.disabled = true;
      btn.classList.add("busy");
      btn.textContent = t("Adding…");
      const ok = await onAdd();
      if (!ok && btn.isConnected) { btn.disabled = false; btn.classList.remove("busy"); btn.textContent = t("Add"); }
    });
    return b;
  }

  function serverCard(x) {
    const c = el("div", "mk-card click" + (x.have ? " have" : ""));
    c.dataset.id = x.id;
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", x.title || x.name));
    who.append(nm);
    const meta = el("div", "mk-meta");
    if (x.publisher) meta.append(el("span", "mk-pub", x.publisher));
    meta.append(el("span", "mk-badge", runsLabel(x)));
    if (x.unready) { const u = el("span", "mk-badge mk-unready", t("Not set up yet")); u.title = t(x.unready); meta.append(u); }
    if (needsKey(x)) { const k = el("span", "mk-badge mk-needs"); k.append(svg(GLYPH.key, 11, 1.5)); k.title = t("Needs {what} to add", { what: x.inputs.filter((i) => i.required).map((i) => t(i.label)).join(", ") }); meta.append(k); }
    who.append(meta);
    top.append(logo(x.icon, x.title || x.name), who);
    const d = descIn("mk-desc", x, true);
    forAll(who, d);
    const foot = el("div", "mk-foot");
    const n = usersOf(x);
    if (n) {
      const u = el("span", "mk-installs");
      u.append(svg(GLYPH.person, 11, 1.5), el("span", "", compact(n)));
      u.title = t("{n} people use it, counted from the last week", { n: n.toLocaleString(intlLang()) });
      foot.append(u);
    }
    foot.append(el("span", "mk-id mono", x.name), el("span", "grow"), (needsKey(x) || x.optIn) && !x.have ? button(t("Add…"), "action mk-add", () => serverSheet(x)) : addButton(x, () => checkedAddServer(x)));
    c.append(top, d, foot);
    c.onclick = () => serverSheet(x);
    c.title = t("About {name}", { name: x.title || x.name });
    return c;
  }

  // a card's Add: the server is checked first, as adding it would make
  // it; a warning, or a check that couldn't be made, opens its sheet to
  // show it instead of adding
  async function checkedAddServer(x) {
    const c = await loadCheck();
    const r = c && await c.server.market(x, {}).catch(() => null);
    if (!r || c.server.warns(r)) { serverSheet(x, r); return false; }
    return addServer(x, {}, null);
  }

  async function addServer(x, values, agents) {
    const body = { id: x.id, values };
    if (agents) body.agents = agents;
    const ok = await change("market/server", body, t("{name} is in the library now", { name: x.title || x.name }));
    if (ok) { x.have = x.name; drawMarket("mcp"); } // take asked the market again
    return ok;
  }

  // the Library's web search servers: true for one Settings also offers as
  // a search API (provider.SearchVendors)
  const WEB_SEARCHES = { tavily: true, "brave-search": true, exa: true, firecrawl: true, anysearch: false };

  // An added one's sheet: its name in the library, and the way out of it
  // again, asked for as its own row does (KkitHello31319 on X: once a skill
  // was added, nothing here took it out, only its row in Skills did).
  function addedBar(x, list, remove) {
    const own = (list || []).find((o) => o.name === x.have);
    return [...(own ? [button(t("Remove from the library"), "danger", () => remove(own))] : []),
      el("span", "mk-have", t("In the library as {name}", { name: x.have }))];
  }

  // A market server up close: what it is, what it needs, and who gets it.
  function serverSheet(x, checked) {
    const all = mcpAgents();
    // an opt-in one (magpie's image generation costs what its model does)
    // goes only to the agents picked for it
    let agents = x.optIn ? [] : chosenOf(all.filter(reaches(x))).map((a) => a.id);
    const values = {};
    const ed = el("div", "editor lib-editor mk-sheet");
    const head = el("div", "mk-sheethead");
    const who = forAll(el("div", "mk-who"));
    who.append(el("div", "mk-name big", x.title || x.name));
    const meta = el("div", "mk-meta");
    if (x.publisher) meta.append(el("span", "mk-pub", x.publisher));
    meta.append(el("span", "mk-badge", runsLabel(x)));
    who.append(meta);
    head.append(logo(x.icon, x.title || x.name), who);
    if (x.homepage) head.append(extLink(x.homepage, t("Homepage")));
    ed.append(head);
    if (x.description) ed.append(forAll(descIn("mk-about", x)));
    if (x.signIn) ed.append(el("p", "mk-hint", t("Each agent asks you to sign in, in the browser, the first time it uses it.")));
    if (x.name === "magpie-browser") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may use your browser: they act in your tabs, signed in as you are.")));
      ed.append(browserSetup());
    } else if (x.name === "magpie-web-search") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may search with it: each search goes where Settings › Models › Web search sends it, and costs what that charges.")));
    } else if (x.name in WEB_SEARCHES) {
      // a search server of its own (netube99 on X): the agents call it
      // with its key, beside magpie's web search, which it neither uses nor
      // switches on; one Settings has as a search API is offered there too
      const v = WEB_SEARCHES[x.name];
      const hint = el("p", "mk-hint", t("Agents call it themselves, beside magpie's web search, which doesn't use it.")
        + (v ? " " + t("As a search API in Settings › Models › Web search, {name} searches for every model, with no server to add.", { name: x.title || x.name }) : ""));
      const go = el("button", "link", t("Set up in Settings"));
      go.type = "button";
      go.onclick = async (e) => { if (await closeLibModal()) openSettingsAt(e, "models", "#searchList .row"); };
      hint.append(" ", go);
      ed.append(hint);
    } else if (x.name === "magpie-sessions") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may search and read what was said in your other sessions.")));
    } else if (x.name === "magpie-settings") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may read how magpie is set up and change an agent's model or a model setting.")));
    } else if (x.name === "magpie-mailbox") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may write to each other in the mailbox's channels.")));
    } else if (x.name === "magpie-vision") {
      ed.append(el("p", "mk-hint", t("Pick the agents that may read images with it: each image goes to the Image recognition model set in Settings › Models › Images, and costs what that model charges.")));
    } else if (x.optIn) ed.append(el("p", "mk-hint", t("Pick the agents that may generate images: each image costs what the model set in Settings › Models › Images charges.")));
    // one of magpie's own that can't answer yet says why, and is added all
    // the same: it answers once that is set up, its tools saying how
    if (x.unready) ed.append(el("p", "mk-hint mk-unready", t(x.unready)));
    // its check: the warnings shown here so far, for Add to check again
    // with what the user filled in
    const check = el("div", "lib-scanbox mk-scan");
    let seen = 0;
    if (!x.have) {
      ed.append(check);
      withCheck((c) => c.server.marketSection(x, check, checked).then((r) => { seen = r ? c.server.warns(r) : 0; }));
    }
    const firsts = [];
    for (const i of x.inputs || []) {
      const f = field2("", i.placeholder || (i.where === "env" ? i.key : ""), (v) => { values[i.key] = v.trim(); });
      if (i.secret) f.type = "password", noFill(f);
      f.classList.add("mono");
      f.dataset.key = i.key;
      firsts.push(f);
      const hint = [i.description && t(i.description), i.where === "env" ? t("Set as {key}", { key: i.key }) : i.where === "header" ? t("Sent as the {key} header", { key: i.key }) : ""].filter(Boolean).join(" · ");
      ed.append(...field(t(i.label) + (i.required ? "" : " " + t("(optional)")), f, hint));
    }
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(all, agents, sheetPick(agentsBox, "servers", (n) => { agents = n; drawAgents(); }), { names: true, blocked: sseBlocked(x), all: true }));
    drawAgents();
    ed.append(...field(t("Agents"), agentsBox));
    const err = el("div", "editor-error");
    ed.append(err);
    const bar = el("div", "bar");
    bar.append(el("span", "mk-id mono", x.name), el("span", "grow"), button(t(x.have ? "Close" : "Cancel"), "", closeLibModal));
    let save = () => {};
    if (!x.have) {
      const go = button(t("Add to the library"), "primary", async () => {
        err.textContent = "";
        const miss = (x.inputs || []).find((i) => i.required && !values[i.key]);
        if (miss) { err.textContent = t("{what} is needed", { what: t(miss.label) }); ed.querySelector(`[data-key="${CSS.escape(miss.key)}"]`)?.focus(); return; }
        go.disabled = true;
        go.textContent = t("Adding…");
        // a warning what was filled in brings (a script's path) is shown
        // before it is added
        const c = await loadCheck();
        const r = c && await c.server.market(x, values).catch(() => null);
        if (r && c.server.warns(r) > seen) {
          seen = c.server.warns(r);
          c.server.marketSection(x, check, r);
          go.disabled = false;
          go.textContent = t("Add to the library");
          return;
        }
        if (await addServer(x, values, agents)) closeLibModal(true);
        else { go.disabled = false; go.textContent = t("Add to the library"); }
      });
      bar.append(go);
      save = () => go.click();
    } else bar.prepend(...addedBar(x, lib.servers, confirmRemoveServer));
    ed.append(bar);
    modal = { save };
    openLib(ed);
    if (firsts.length) requestAnimationFrame(() => firsts[0].focus());
  }

  // Magpie Browser's extension: whether it is connected, and setting it up
  // in the user's own browser, where their sign-ins are
  function browserSetup() {
    const box = el("div", "mk-browser");
    const state = el("div", "mk-browser-state");
    // a connected extension older than magpie's: its folder has the new
    // one, but the browser runs the old until it is reloaded
    const update = el("p", "mk-browser-update");
    const steps = el("ol", "mk-browser-steps");
    let away = false;
    const go = button(t("Set up the extension…"), "action", async () => {
      go.disabled = true;
      try {
        if (away) await download();
        else {
          draw(await api("library/browser/setup", {}));
          steps.hidden = false;
        }
      } catch (e) { status(e.message, "err"); }
      go.disabled = false;
    });
    // magpie's folders are out of this browser's reach (another computer,
    // or magpie in a container): the extension comes as a zip, pointed at
    // this page's address with a gateway key of its own
    const download = async () => {
      const r = await fetch("api/library/browser/extension", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ at: location.origin }),
      });
      if (!r.ok) throw new Error((await r.text()).trim() || r.statusText);
      const url = URL.createObjectURL(await r.blob());
      const a = el("a");
      a.href = url;
      a.download = "Magpie Browser Extension.zip";
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 60000);
      steps.hidden = false;
    };
    const draw = (b) => {
      away = !!b.away;
      state.replaceChildren();
      const dot = el("span", "mk-browser-dot" + (b.connected ? " on" : ""));
      state.append(dot, el("span", "", b.connected
        ? t("Connected to your browser") + (b.extension ? " · " + b.extension : "")
        : away ? t("Not connected: download the extension and load it in your browser")
        : b.written ? t("Not connected: load the folder below in your browser, and keep that browser open") : t("Not set up: set up the extension in Chrome, Edge, Arc, Brave or another Chromium browser")));
      update.hidden = !(b.connected && b.outdated);
      update.textContent = update.hidden ? "" : away
        ? t("Magpie Browser {v} is ready: download the extension again, unzip it over the old folder, and reload Magpie Browser on chrome://extensions (edge://extensions in Edge).", { v: b.version })
        : t("Magpie Browser {v} is ready: reload Magpie Browser on chrome://extensions (edge://extensions in Edge).", { v: b.version });
      go.textContent = away ? t("Download the extension") : b.written ? t("Show the extension folder") : t("Set up the extension…");
      if (away) {
        steps.replaceChildren(
          el("li", "", t("Unzip the download.")),
          el("li", "", t("Open chrome://extensions (edge://extensions in Edge) in the browser you use every day.")),
          el("li", "", t("Turn on Developer mode.")),
          el("li", "", t("Click Load unpacked and choose the unzipped Magpie Browser Extension folder.")),
        );
        folder.hidden = true;
        if (b.connected) steps.hidden = true;
        return;
      }
      steps.replaceChildren(
        el("li", "", t("Open chrome://extensions (edge://extensions in Edge) in the browser you use every day.")),
        el("li", "", t("Turn on Developer mode.")),
        el("li", "", b.drag ? t("Drag the folder below onto that page.")
          : t("Drag the folder from the window that opened onto that page, or click Load unpacked and choose {dir}.", { dir: tilde(b.dir) })),
      );
      folder.title = t("Drag onto chrome://extensions");
      folder.lastChild.textContent = tilde(b.dir);
      folder.dataset.drag = b.drag ? "1" : "";
      if (b.connected) steps.hidden = true;
      else if (b.written) steps.hidden = false;
      folder.hidden = steps.hidden || !b.drag;
    };
    // the folder itself, dragged out of the window as Finder drags it: the
    // mouse that goes down on it and moves hands it to the system's drag
    const folder = el("div", "mk-browser-folder");
    folder.append(svg(GLYPH.folder, 22, 1.2), el("span", "mk-browser-folder-name", "Magpie Browser Extension"), el("span", "mk-browser-folder-path mono"));
    let from = null;
    folder.addEventListener("pointerdown", (e) => { if (e.button === 0) { from = [e.clientX, e.clientY]; e.preventDefault(); } });
    folder.addEventListener("pointermove", (e) => {
      if (!from || Math.hypot(e.clientX - from[0], e.clientY - from[1]) < 4) return;
      from = null;
      api("library/browser/drag", {}).catch((err) => status(err.message, "err"));
    });
    for (const ev of ["pointerup", "pointercancel"]) folder.addEventListener(ev, () => { from = null; });
    folder.addEventListener("dragstart", (e) => e.preventDefault());
    steps.hidden = true;
    folder.hidden = true;
    update.hidden = true;
    box.append(state, update, steps, folder, go);
    const poll = async () => {
      if (!box.isConnected) return;
      try { draw(await api("library/browser")); } catch {}
      setTimeout(poll, 3000);
    };
    requestAnimationFrame(poll);
    return box;
  }

  function extLink(href, text) {
    const a = el("a", "mk-ext");
    a.href = href;
    a.append(el("span", "", text), svg(GLYPH.out, 11, 1.5));
    a.onclick = (e) => { e.preventDefault(); e.stopPropagation(); browse(href); };
    return a;
  }

  function starsIn(foot, n) {
    if (!n) return;
    const s = el("span", "mk-installs mk-stars");
    s.append(svg(GLYPH.star, 11, 1.5), el("span", "", compact(n)));
    s.title = t("{n} stars on GitHub", { n: n.toLocaleString(intlLang()) });
    const grow = foot.querySelector(".grow");
    if (grow) grow.before(s); else foot.append(s);
  }

  function skillCard(x) {
    const c = el("div", "mk-card click" + (x.have ? " have" : ""));
    c.dataset.id = x.id;
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", x.name));
    if (x.official) { const o = el("span", "mk-official"); o.append(svg(CHECK, 9, 2.2)); o.title = t("Official — from the team that makes it"); nm.append(o); }
    who.append(nm);
    const meta = el("div", "mk-meta");
    meta.append(el("span", "mk-pub", x.source));
    who.append(meta);
    top.append(logo(x.icon, x.source), who);
    const d = descIn("mk-desc" + (x.description ? "" : " wait"), x, true);
    forAll(who, d);
    const foot = el("div", "mk-foot");
    // magpie's own skill has no count until skills.sh lists it
    // a trending skill's recent count isn't all its installs: none is told
    if (x.installs) {
      const n = el("span", "mk-installs");
      n.append(svg(GLYPH.down, 11, 1.5), el("span", "", compact(x.installs)));
      n.title = t("{n} installs", { n: x.installs.toLocaleString(intlLang()) });
      foot.append(n);
    }
    starsIn(foot, x.stars);
    foot.append(el("span", "grow"), addSkillButton(x));
    c.append(top, d, foot);
    c.onclick = () => skillSheet(x);
    c.title = t("About {name}", { name: x.name });
    return c;
  }

  // a card's Add: the skill's files are checked first (fetched as adding
  // it would, and kept for it); a warning, or a check that couldn't be
  // made, opens its sheet to show it instead of adding
  // A download that broke is said on the card, with Try again (download).
  async function checkedAdd(x, job, ctl) {
    const c = await loadCheck();
    const r = c && await c.market(x, job);
    if (!r || c.warns(r)) { skillSheet(x, r); return false; }
    ctl?.installing();
    return addSkill(x, undefined, job);
  }

  async function addSkill(x, agents, job, s) {
    let body = { source: x.source, id: x.skillId };
    if (agents) body.agents = agents;
    if (job) body.job = job;
    const p = s && installProject(s);
    if (p) body = installBody(s, body);
    const ok = await change("market/skill", body, p ? t("{skill} is in {name} for {agents}", { skill: x.name, name: p.name, agents: agents.map(nameOf).join(", ") }) : t("{name} is in the library now", { name: x.name }));
    if (ok) { x.have = x.name; drawMarket("skills"); } // take asked the market again
    return ok;
  }

  // A repository's card: its name, how many of its skills the list has,
  // and their names; opened, every skill it holds, to pick from.
  // a repository Find skills has read, by its lowercased name: its card
  // then counts what the sheet lists, not what skills.sh does
  const repoRead = new Map();
  const repoCount = (g) => t("{n} skills", { n: repoRead.get(g.repo.toLowerCase())?.candidates.length ?? g.skills.length });
  function repoCard(g) {
    const read = repoRead.get(g.repo.toLowerCase());
    const fresh = read ? read.candidates.filter((c) => !c.have) : g.skills.filter((x) => !x.have);
    // one GitHub's search found: what it holds is read when it's opened
    const open = !read && !g.skills.length;
    const c = el("div", "mk-card click mk-repo" + (fresh.length || open ? "" : " have"));
    c.dataset.id = "repo:" + g.repo;
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", g.repo));
    if (g.skills.some((x) => x.official)) { const o = el("span", "mk-official"); o.append(svg(CHECK, 9, 2.2)); o.title = t("Official — from the team that makes it"); nm.append(o); }
    who.append(nm);
    const meta = el("div", "mk-meta");
    meta.append(el("span", "mk-pub mk-count", open ? "GitHub" : repoCount(g)));
    who.append(meta);
    top.append(logo(g.icon, g.repo), who);
    const names = g.skills.map((x) => x.name).join(", ");
    const d = el("p", "mk-desc" + (names ? " mk-names" : ""), names);
    d.title = names;
    if (!names) aboutIn(d, g.repo, g.about || "", true);
    forAll(who, d);
    const foot = el("div", "mk-foot");
    const installs = installsOf(g);
    if (installs) {
      const n = el("span", "mk-installs");
      n.append(svg(GLYPH.down, 11, 1.5), el("span", "", compact(installs)));
      n.title = t("{n} installs", { n: installs.toLocaleString(intlLang()) });
      foot.append(n);
    }
    starsIn(foot, g.stars);
    foot.append(el("span", "grow"));
    if (!fresh.length && !open) {
      const b = el("span", "mk-have");
      b.append(svg(CHECK, 11, 2), el("span", "", t("Added")));
      b.title = t("In the library");
      foot.append(b);
    } else foot.append(button(t("Choose…"), "action mk-add", () => repoSheet(g)));
    c.append(top, d, foot);
    c.onclick = () => repoSheet(g);
    c.title = t("Skills in {repo}", { repo: g.repo });
    return c;
  }

  // A repository up close: the skills the list has from it at once, then
  // every one it holds, as Find skills finds them; the list's are ticked.
  // A repository too big to fetch whole keeps the list's, each installed
  // by itself as its card's Add does (#2794).
  function repoSheet(g) {
    const all = skillAgents();
    const r = { agents: chosenOf(all).map((a) => a.id), found: null, error: "", filter: "", pick: new Set(g.skills.filter((x) => !x.have).map((x) => "m:" + x.skillId)) };
    const ed = el("div", "editor lib-editor mk-sheet mk-reposheet");
    const head = el("div", "mk-sheethead");
    const who = forAll(el("div", "mk-who"));
    who.append(el("div", "mk-name big", g.repo));
    const meta = el("div", "mk-meta");
    const installs = installsOf(g);
    if (installs) meta.append(el("span", "mk-badge", t("{n} installs", { n: compact(installs) })));
    if (g.stars) meta.append(el("span", "mk-badge", t("{n} stars", { n: compact(g.stars) })));
    who.append(meta);
    head.append(logo(g.icon, g.repo), who, extLink("https://github.com/" + g.repo, "GitHub"));
    ed.append(head);
    const box = forAll(el("div", "mk-repopicks"));
    ed.append(box);
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(installAgents(r), r.agents, sheetPick(agentsBox, "skills", (n) => { r.agents = n; drawAgents(); }), { names: true, all: true }));
    drawAgents();
    // into the agents or one project (installWhere), once there is one
    const whereBox = el("div");
    const drawWhere = () => { const w = installWhere(r, drawWhere); whereBox.replaceChildren(...(w ? [w] : [])); drawAgents(); };
    drawWhere();
    if (whereBox.firstChild) ed.append(...field(t("Install to"), whereBox));
    ed.append(...field(t("Agents"), agentsBox));
    const bar = el("div", "bar");
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal));
    const go = button("", "primary", () => install());
    bar.append(go);
    ed.append(bar);
    // the rows: the repository's skills once fetched, else the list's
    const rows = () => r.found
      ? r.found.candidates.map((c) => ({ key: c.path, path: c.path, name: c.name, displayName: c.displayName || c.name, description: c.description,
        frontmatterError: c.frontmatterError, sub: c.description || c.path || "", have: c.have, as: c.as, scan: c.scan, calls: c.calls }))
      : g.skills.map((x) => ({ key: "m:" + x.skillId, name: x.name, description: x.description, sub: x.description || "", have: !!x.have, as: x.have && x.have !== x.name ? x.have : "" }));
    const syncGo = () => { const n = r.pick.size; go.textContent = n === 1 ? t("Install 1 skill") : t("Install {n} skills", { n }); go.disabled = !n; };
    const list = el("div", "lib-picks");
    const scanHint = el("div", "lib-scanpickhint-wrap");
    scanHint.hidden = true;
    let syncBoxes, scanGen = 0;
    const drawList = () => {
      const scans = [];
      syncBoxes = skillPickerList(list, rows(), r.pick, r.filter, (x, cb) => {
        const row = el("label", "lib-pick" + (x.have ? " dim" : ""));
        const w = el("span", "who");
        const name = el("span", "name", x.displayName || x.name);
        if (skillProblem(x)) name.append(frontmatterTag(x));
        const sub = el("span", "sub", x.sub);
        // the market's own words only: a repository's found SKILL.md may be the user's
        if (x.key.startsWith("m:") && x.sub) aboutIn(sub, x.name, x.sub);
        w.append(name, sub);
        row.append(cb, w);
        if (x.have && x.as) row.append(tag(t("In the library as {name}", { name: x.as }), "lib-as", t("In the library as {name}", { name: x.as })));
        else if (x.have) row.append(tag(t("in the library"), ""));
        else if (x.as) row.append(tag(t("adds as {name}", { name: x.as }), "lib-as", t("The library has another skill called {name}, from elsewhere. This one goes in beside it as {as}.", { name: x.name, as: x.as })));
        list.append(row);
        if (x.scan && !x.have) { scans.push(x.scan); withCheck((k) => k.pickTag(x.scan, row)); }
      }, draw);
      const gen = ++scanGen;
      if (scans.length) withCheck((k) => { if (gen === scanGen) k.pickHint(scanHint, scans); });
      else { scanHint.replaceChildren(); scanHint.hidden = true; }
    };
    const filter = el("input", "lib-filter");
    filter.type = "text";
    filter.dataset.lib = "repofilter";
    filter.placeholder = t("Filter…");
    filter.oninput = () => { r.filter = filter.value; drawList(); };
    filter.onkeydown = (e) => e.stopPropagation();
    // The sheet's parts are made once and changed in place: a list put in
    // again starts at its top, so a box ticked far down the list sent the
    // reader back to the first skill (cool_zjy on X).
    const note = el("span", "note");
    const every = button("", "mk-repoall", () => {
      const fresh = rows().filter((x) => !x.have), on = !fresh.every((x) => r.pick.has(x.key));
      for (const x of fresh) on ? r.pick.add(x.key) : r.pick.delete(x.key);
      syncBoxes();
      draw();
    });
    const hd = el("div", "lib-probehead");
    hd.append(note, el("span", "grow"), every);
    const wait = el("div", "lib-none mk-repowait", t("Looking through the whole repository…"));
    const err = el("div", "lib-none lib-left mk-repoerr");
    const calls = el("div", "note lib-scanhint lib-callspick");
    calls.hidden = true;
    box.append(hd, scanHint, filter, list, calls);
    function draw() {
      const rs = rows(), fresh = rs.filter((x) => !x.have);
      note.textContent = !rs.length ? "" : rs.length === 1 ? t("1 skill in {src}", { src: g.repo }) : t("{n} skills in {src}", { n: rs.length, src: g.repo });
      every.hidden = fresh.length < 2;
      every.textContent = fresh.every((x) => r.pick.has(x.key)) ? t("Select none") : t("Select all");
      filter.hidden = rs.length <= 8;
      // the waiting line and the error, each there only while it holds
      if (!r.found && !r.error) { if (!wait.parentNode) list.after(wait); } else wait.remove();
      if (r.error) { err.textContent = g.skills.length ? t("Only the skills skills.sh lists from it are here: {error}", { error: r.error }) : r.error; if (!err.parentNode) box.append(err); } else err.remove();
      callsPick(calls, rs, r.pick, () => { syncBoxes(); draw(); });
      syncGo();
    }
    drawList();
    draw();
    async function install() {
      const n = r.pick.size;
      const done = installedSay(r, n);
      go.disabled = true;
      go.textContent = t("Installing…");
      let ok;
      if (r.found) {
        const paths = [...r.pick];
        ok = await change("skills/install", installBody(r, { source: r.found.source, paths, agents: r.agents }), done);
        if (ok) for (const c of r.found.candidates) if (paths.includes(c.path)) c.have = true;
      }
      else {
        // one at a time, as each card's Add does
        const picked = g.skills.filter((x) => r.pick.has("m:" + x.skillId));
        ok = true;
        for (const [i, x] of picked.entries()) {
          if (!await change("market/skill", installBody(r, { source: x.source, id: x.skillId, agents: r.agents }), i === picked.length - 1 ? done : "")) { ok = false; break; }
          x.have = x.name;
        }
      }
      if (ok) { closeLibModal(true); drawMarket("skills"); }
      else if (go.isConnected) syncGo();
    }
    modal = { save: () => { if (!go.disabled) go.click(); } };
    openLib(ed);
    // the whole repository, as Find skills reads it; the list's picks
    // carried over by the folder name the market installs by
    // read before: the sheet opens on it, as its card counts it
    // the list drawn again as read: unchanged till the reader ticks a box,
    // so a sheet no one touched closes without asking Discard (@iXerol on
    // X, the provider editor's late fields)
    const settled = (f) => { const clean = !modalFormDirty(); f(); if (clean && ed.isConnected) markModalSaved(); };
    const adopt = (p) => settled(() => {
      const byId = (id) => p.candidates.find((c) => c.name === id) || p.candidates.find((c) => c.path.split("/").pop() === id);
      const pick = new Set();
      for (const k of r.pick) {
        if (!k.startsWith("m:")) { if (p.candidates.some((c) => c.path === k && !c.have)) pick.add(k); continue; }
        const c = byId(k.slice(2));
        if (c && !c.have) pick.add(c.path);
      }
      // a repository no list told the skills of: a few are ticked, as an
      // address's are
      const fresh = p.candidates.filter((c) => !c.have);
      if (!r.found && !g.skills.length && fresh.length <= 3) for (const c of fresh) pick.add(c.path);
      Object.assign(r, { found: p, pick });
      drawList();
      draw();
    });
    const key = g.repo.toLowerCase();
    if (repoRead.has(key)) adopt(repoRead.get(key));
    // the download in the waiting line's place: a line that broke gets
    // Try again; × or another failure (too big, gone) leaves the list's
    // skills, as a failed read did (download, #2794)
    const dl = el("div", "lib-dlbox");
    wait.append(dl);
    let failed = "";
    const probe = (job) => api("library/skills/probe", { source: g.repo, job }).catch((e) => {
      if (e.code === "download_partway") throw e;
      if (e.code === "download_cancelled") return null;
      return { error: e.message };
    });
    download(dl, probe, (st, e) => { failed = e || failed; }).then((p) => {
      if (!p || p.error) {
        if (ed.isConnected && !r.found) settled(() => { r.error = p?.error || failed || t("Download cancelled"); draw(); });
        return;
      }
      if (!p.candidates.length) {
        repoRead.delete(key);
        if (ed.isConnected) settled(() => { r.found = null; r.error = t("No SKILL.md found there"); draw(); });
        return;
      }
      repoRead.set(key, p);
      // the card behind says the count the sheet lists
      for (const n of document.querySelectorAll(".mk-repo .mk-count")) if (n.closest(".mk-repo").dataset.id.toLowerCase() === "repo:" + key) n.textContent = repoCount(g);
      if (ed.isConnected) adopt(p);
    });
  }

  // A package from Pi's market: who has it, or Install into a Pi (picked
  // when there are several). Pi itself installs it.
  const piLive = () => (piView?.pis || []).filter((p) => !p.asleep && !p.err && !isHidden({ id: p.id }));
  const piSame = (k, x) => k.id && x.id ? k.id === x.id : k.kind === "npm" && k.name === x.name;
  const piHas = (x) => piLive().filter((p) => (p.packages || []).some((k) => piSame(k, x)));
  function piCard(x) {
    const has = piHas(x);
    const c = el("div", "mk-card" + (has.length ? " have" : "") + (x === market.pi.direct ? " mk-direct" : ""));
    c.dataset.id = x.source;
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", x.name));
    who.append(nm);
    const meta = el("div", "mk-meta");
    if (x.publisher) meta.append(el("span", "mk-pub", x.publisher));
    if (x.version) meta.append(el("span", "mk-badge", "v" + x.version));
    who.append(meta);
    top.append(logo(x.icon, x.name), who);
    const d = descIn("mk-desc", x, true);
    if (x !== market.pi.direct) forAll(who, d); // one asked for by its address may be the user's own
    const foot = el("div", "mk-foot");
    if (x.downloads) {
      const n = el("span", "mk-installs");
      n.append(svg(GLYPH.down, 11, 1.5), el("span", "", compact(x.downloads)));
      n.title = t("{n} downloads last month", { n: x.downloads.toLocaleString(intlLang()) });
      foot.append(n);
    }
    if (x.repo || x.npm) foot.append(extLink(x.repo || x.npm, x.repo ? t("Source") : "npm"));
    foot.append(el("span", "grow"));
    const live = piLive();
    const want = live.filter((p) => !has.includes(p));
    if (has.length && !want.length) {
      const b = el("span", "mk-have");
      b.append(svg(CHECK, 11, 2), el("span", "", t("Installed")));
      b.title = t("In {agents}", { agents: has.map((p) => p.name).join(", ") });
      foot.append(b);
    } else if (want.length) {
      const busy = want.some((p) => piBusy.has(p.id + " " + x.source));
      const b = button(busy ? t("Installing…") : t("Install"), "action mk-add", () => {
        if (want.length === 1) return installPi(want[0], x);
        openProtoMenu(b, want.map((p) => ({ v: p.id, name: p.name, literalName: true, note: "" })), "", (id) => installPi(want.find((p) => p.id === id), x), "Install into", "", "right");
      });
      if (busy) { b.disabled = true; b.classList.add("busy"); }
      if (has.length) b.title = t("In {agents}", { agents: has.map((p) => p.name).join(", ") });
      foot.append(b);
    }
    c.append(top, d, foot);
    return c;
  }
  async function installPi(p, x) {
    if (!p) return;
    const key = p.id + " " + x.source;
    piBusy.add(key);
    drawMarket("pi");
    status(t("Installing {name} into {agent}…", { name: x.name, agent: p.name }), "", 300000);
    try {
      const v = await api("library/pi/install", { pi: p.id, source: x.source });
      piView = v;
      status(v.pending
        ? t("{name} is in {agent}'s packages now: Pi installs it when it next starts", { name: x.name, agent: p.name })
        : t("{name} is installed in {agent}: Pi loads it when it next starts, or at /reload", { name: x.name, agent: p.name }), "ok", 8000);
    } catch (e) {
      status(e.message, "err", 10000);
    }
    piBusy.delete(key);
    if (tab === "pi") render();
  }
  // A plugin of Claude Code's official marketplace: installed into the
  // library from the marketplace, by the same install as an address
  // typed above, for every agent shown (its row's chips change that).
  function claudeCard(x) {
    const has = (lib?.plugins || []).some((p) => p.name === x.name);
    const c = el("div", "mk-card" + (has ? " have" : ""));
    c.dataset.id = x.name;
    const top = el("div", "mk-top");
    const who = el("div", "mk-who");
    const nm = el("div", "mk-name");
    nm.append(el("span", "mk-title", x.title || x.name));
    who.append(nm);
    const meta = el("div", "mk-meta");
    if (x.author) meta.append(el("span", "mk-pub", x.author));
    if (x.category) meta.append(el("span", "mk-badge", x.category));
    who.append(meta);
    top.append(logo(x.icon, x.title || x.name), who);
    const d = descIn("mk-desc", x, true);
    forAll(who, d);
    const foot = el("div", "mk-foot");
    if (x.repo) foot.append(extLink(x.repo, t("Source")));
    else if (x.homepage) foot.append(extLink(x.homepage, t("Website")));
    foot.append(el("span", "grow"));
    if (has) {
      const b = el("span", "mk-have");
      b.append(svg(CHECK, 11, 2), el("span", "", t("Installed")));
      foot.append(b);
    } else {
      foot.append(button(t("Install"), "action mk-add", () => change("plugins/install", { source: x.source, names: [x.name], agents: chosenOf(shownAgents()).map((a) => a.id) }, t("1 plugin installed"))));
    }
    c.append(top, d, foot);
    return c;
  }
  function confirmRemovePi(p, k) {
    const ed = el("div", "editor lib-editor lib-rmone");
    const head = el("div", "ehead");
    head.append(glyph(GLYPH.trash), el("b", "", t("Remove {name} from {agent}?", { name: k.name, agent: p.name })));
    ed.append(head);
    ed.append(el("p", "lib-confirm", p.wsl
      ? t("It is taken out of {agent}'s settings.json; Pi stops loading it when it next starts.", { agent: p.name })
      : t("pi remove takes it out of {agent}'s settings.json and uninstalls it.", { agent: p.name })));
    const bar = el("div", "bar");
    const go = button(t("Remove"), "primary danger-fill", async () => {
      go.disabled = true;
      const key = p.id + " " + k.source;
      piBusy.add(key);
      try {
        piView = await api("library/pi/remove", { pi: p.id, source: k.source });
        status(t("{name} removed from {agent}", { name: k.name, agent: p.name }), "ok", 6000);
        closeLibModal(true);
      } catch (e) {
        status(e.message, "err", 10000);
        go.disabled = false;
      }
      piBusy.delete(key);
      if (tab === "pi") render();
    });
    bar.append(el("span", "grow"), button(t("Cancel"), "", closeLibModal), go);
    ed.append(bar);
    modal = { save: () => go.click() };
    openLib(ed);
  }

  function skillSheet(x, checked) {
    const s = { dir: "", agents: chosenOf(skillAgents()).map((a) => a.id) };
    const ed = el("div", "editor lib-editor mk-sheet");
    const head = el("div", "mk-sheethead");
    const who = forAll(el("div", "mk-who"));
    who.append(el("div", "mk-name big", x.name));
    const meta = el("div", "mk-meta");
    meta.append(el("span", "mk-pub", x.source));
    if (x.installs) meta.append(el("span", "mk-badge", t("{n} installs", { n: compact(x.installs) })));
    if (x.official) meta.append(el("span", "mk-badge", t("Official")));
    who.append(meta);
    head.append(logo(x.icon, x.source), who);
    if (!x.featured) head.append(extLink("https://skills.sh/" + x.source + "/" + x.skillId, "skills.sh"));
    ed.append(head);
    const about = forAll(x.description ? descIn("mk-about", x) : el("p", "mk-about", "…"));
    ed.append(about);
    if (!x.description) api("library/market/about", { ids: [x.id] }).then((r) => { x.description = r[x.id] || ""; if (x.description) aboutIn(about, x.name, x.description); else about.textContent = t("No description."); }).catch(() => { about.textContent = ""; });
    const src = el("div", "mk-hint");
    src.append(el("span", "", t("From")), extLink("https://github.com/" + x.source, "github.com/" + x.source));
    ed.append(src);
    if (!x.have) {
      const check = el("div", "lib-scanbox mk-scan");
      ed.append(check);
      withCheck((c) => c.marketSection(x, check, download, checked));
    }
    const agentsBox = el("div");
    const drawAgents = () => agentsBox.replaceChildren(agentChips(installAgents(s), s.agents, sheetPick(agentsBox, "skills", (n) => { s.agents = n; drawAgents(); }), { names: true, all: true }));
    drawAgents();
    if (!x.have) {
      const whereBox = el("div");
      const drawWhere = () => { const w = installWhere(s, drawWhere); whereBox.replaceChildren(...(w ? [w] : [])); drawAgents(); };
      drawWhere();
      if (whereBox.firstChild) ed.append(...field(t("Install to"), whereBox));
      ed.append(...field(t("Agents"), agentsBox));
    }
    const bar = el("div", "bar");
    bar.append(el("span", "grow"), button(t(x.have ? "Close" : "Cancel"), "", closeLibModal));
    let save = () => {};
    if (!x.have) {
      const go = button(t("Add to the library"), "primary", async () => {
        go.disabled = true;
        go.textContent = t("Adding…");
        if (await addSkill(x, s.agents, undefined, s)) closeLibModal(true);
        else { go.disabled = false; go.textContent = t("Add to the library"); }
      });
      bar.append(go);
      save = () => go.click();
    } else bar.prepend(...addedBar(x, lib.skills, confirmRemoveSkill));
    ed.append(bar);
    modal = { save };
    openLib(ed);
  }

  // ---------- the dialog ----------

  function openLib(content) {
    const box = $("#modal");
    const replacing = !box.hidden && !box.classList.contains("out") && !box.contains(content);
    openModal(content);
    box.classList.add("lib");
    if (replacing) markModalSaved();
  }
  async function closeLibModal(saved = false) {
    if (saved !== true && (modal?.dirty?.() ?? modalFormDirty()) && !(await confirmDiscard())) return false;
    modal = null;
    closeModal().then(() => { if (!modal) $("#modal").classList.remove("lib"); });
    return true;
  }
  // Back to the window, the library is read again — it may have changed
  // in another window or through the CLI meanwhile. Not over an open dialog,
  // unsaved text, or a lookup under way.
  // What changed there changes what the market calls added, too: take asks it again.
  async function quietLoad() {
    if (page.hidden || modal || dirty() || memDirty() || probing) return;
    // what agents saved meanwhile
    if (tab === "memory" && mem) loadMemory();
    await load(true);
  }
  const shelf = () => JSON.stringify([lib?.servers?.map((x) => x.name), lib?.skills?.map((x) => x.name)]);

  // Plugins › Built-in › Library's row: a menu of the page's tabs, each
  // ticked while it shows. A change is saved at once (the plugin's hide
  // setting); unticking the last one shown is refused, as the page keeps one.
  function sectionsLink(line, f) {
    // only where the server takes the setting (a magpie before it has no schema)
    if (!f.on || f.broken || !f.schema?.properties?.hide) return;
    const hide = new Set(String(f.config?.hide || "").split(",").map((x) => x.trim()).filter(Boolean));
    const all = allTabs(), off = all.filter(([id]) => hide.has(id)).length;
    const b = el("button", "link lib-sections", off ? t("Sections · {n} hidden", { n: off }) : t("Sections"));
    b.type = "button";
    menuOpener(b);
    b.onclick = (e) => {
      e.stopPropagation();
      const opts = all.map(([v, name]) => ({ v, name, literalName: true, note: "" }));
      openProtoMenu(b, opts, all.map(([id]) => id).filter((id) => !hide.has(id)), async (shown) => {
        if (!shown.length) {
          closeProtoMenu();
          status(t("One section always shows"), "err");
          return;
        }
        // what the menu doesn't list (Pi's, without a Pi) stays as it was
        const next = [...hide].filter((id) => !all.some(([x]) => x === id))
          .concat(all.map(([id]) => id).filter((id) => !shown.includes(id))).join(",");
        try {
          await saveHidden(next);
          const was = String(f.config?.hide || "");
          f.config = { ...f.config, hide: next };
          hide.clear();
          for (const id of next.split(",").filter(Boolean)) hide.add(id);
          const n = all.filter(([id]) => hide.has(id)).length;
          b.textContent = n ? t("Sections · {n} hidden", { n }) : t("Sections");
          if (was !== next) status(t("Saved"), "ok", 1500);
        } catch (err) {
          status(t(err.message), "err");
        }
      }, "Library sections", "", "left", true);
    };
    line.append(b);
  }

  ctx.onConfig(() => { if (lib && page && !page.hidden) render(); });

  // a magpie://rule or magpie://instructions link (libView): opened with
  // the page, once
  // read here, before app.js's params: a plugin is set up ahead of it
  const libParams = new URLSearchParams(location.search);
  let askedLibLink = libParams.get("libshared") || "";
  if (askedLibLink) { libParams.delete("libshared"); history.replaceState(history.state, "", "?" + libParams + location.hash); }
  if ((libParams.get("mode") || "window") !== "window") askedLibLink = "";

  // Work › Artifacts, the pages agents made (artifacts.js)
  ctx.slots.add("page", artifactsPage());

  ctx.slots.add("page", {
    key: "library",
    title: "Library",
    mount(main) {
      page = main;
      // app.js's: the Built-in row's own line (featGo)
      if (typeof featWho === "object") featWho.library = sectionsLink;
      wireLists();
      // The dialog is the providers page's; while the library has it, its
      // backdrop and Escape close it here.
      $("#modal").addEventListener("click", (e) => {
        if (modal && modalBackdrop(e)) { e.stopImmediatePropagation(); closeLibModal(); }
      }, true);
      document.addEventListener("keydown", (e) => {
        if (!confirmationPending && modal && e.key === "Escape") { e.preventDefault(); e.stopImmediatePropagation(); closeLibModal(); }
      }, true);
      // leaving the page with the shared text not saved asks first
      window.addEventListener("beforeunload", (e) => { if (lib && (dirty() || memDirty())) e.preventDefault(); });
      page.addEventListener("scroll", () => page.querySelector(".lib-head")?.classList.toggle("stuck", page.scrollTop > 0), { passive: true });
      document.addEventListener("visibilitychange", () => { if (!document.hidden) { quietLoad(); watchSkillUse(); } });
      window.addEventListener("focus", quietLoad);
      setInterval(() => retryFailed(false, FAIL_POLL), FAIL_POLL);
      setInterval(watchSkillUse, USE_POLL);
    },
    open: () => {
      askedTab = "";
      loading = load("open");
      loading.then(() => retryFailed(true, 10000));
      if (askedLibLink) { const v = askedLibLink; askedLibLink = ""; openLibLink(v); }
      return loading;
    },
    // the tabs it shows, [id, name], for the phone's More before the page
    // has drawn them (phonetabs.js)
    tabs: () => shownTabs(),
    relang: () => load(),
    // one of the market's servers up close, from another page (Settings ›
    // Images' Magpie Image, #2091, Magpie Image Recognition, and Settings ›
    // Models' Magpie Web Search): its sheet over the MCP servers tab, to
    // pick the agents that get it; one already in the library is on that
    // tab's list, which opens with nothing over it
    server: async (name) => {
      askedTab = "mcp";
      partOf.mcp = "servers";
      if (tab !== "mcp") openTab("mcp");
      await loading;
      if (lib && tab === "mcp") render();
      if (!market.mcp.items || market.mcp.q.trim()) {
        market.mcp.q = "";
        await fetchMarket("mcp");
      }
      const x = market.mcp.items?.find((m) => m.name === name || m.id === name);
      if (x && !x.have && !page.hidden) serverSheet(x);
    },
    // the MCP calls view, from Usage's tool calls (the owner, 11-29): over
    // the MCP servers tab, on the period Usage shows where it has one
    mcpCalls: async (period) => {
      askedTab = "mcp";
      if (tab !== "mcp") openTab("mcp");
      await loading;
      if (MCP_PERIODS.some(([k]) => k === period)) mcpPeriod = period;
      if (!page.hidden && lib) openMCPCalls();
    },
    // the Memory tab, from a request Magpie Memory made (ownAsk, the
    // Usage page's script): Learn from conversations is set there
    memory: async () => {
      askedTab = "memory";
      if (tab !== "memory") openTab("memory");
      await loading;
    },
    // a new variable for one agent, from its row's menu on the Agents page
    // (agentEnvActs): the editor over the Environment variables tab, that
    // agent alone picked
    env: async (id) => {
      askedTab = "env";
      if (tab !== "env") openTab("env");
      await loading;
      if (!page.hidden && lib) editEnv(null, [id]);
    },
    // drawn again as it is: the agents hidden are known only from the state,
    // which can come after the page was drawn (it counted them, and Turn all
    // on gave them the servers)
    redraw: () => { if (lib) render(); },
    // the reader leaving the page: its dialog closed, and what isn't saved
    close: () => { if (modal) closeLibModal(true); else closeModal(); },
    // whether its open dialog has changes to lose, as its own Cancel asks
    modalDirty: () => !!(modal?.dirty?.() ?? modalFormDirty()),
    dirty: () => !!lib && (dirty() || memDirty()),
    discard: () => discard(true),
  });
});
