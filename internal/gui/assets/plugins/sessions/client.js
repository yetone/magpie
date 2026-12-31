// Sessions: every session of an agent on this computer, by the folder it
// ran in, to pick up again or to delete. A delete asks first, in magpie's
// own dialog, and moves the session's files into magpie's trash; the Trash
// lists them, each with a Restore and a Delete forever, and can be emptied;
// erasing for good asks in the same dialog, and is only ever done when the
// reader asks for it. A session written to in the last minute
// may still be running, and is left as it is. Each row shows what the
// session spent, as the Usage page's list does, and that list's rows open
// here (#752). Everything comes from /api/sessions/manage.
//
// A page the Sessions plugin adds to the window (kernel.js), its words in
// i18n.js beside this file. Classic script, loaded before app.js: what
// runs as it loads touches neither the page nor app.js. mount, at
// magpie.start, is handed the page; open loads it, relang draws it again
// in a new language, and reveal is the Usage page's way in.
magpie.plugin("sessions", (ctx) => {
  let page = null;

  let data = null;        // /api/sessions/manage
  let failed = "";
  // EVERY, as an agent asked for or shown, is every agent's sessions in one
  // list, newest first (sessions.EveryAgent; eachg0 on X: the page shows one
  // agent at a time, and the latest session is the one looked for). It is a
  // tab before the agents' own when two or more have any.
  const EVERY = "*";
  const everyone = () => data?.agent === EVERY;
  let agent = "";
  try { agent = localStorage.getItem("magpie.sessionsAgent") || ""; } catch {}
  let query = "";
  // ownWords searches only what the user typed in each turn, not the system
  // prompt, the history sent again, replies, tool output or the calls an
  // agent makes for itself (choco9527 on Discord: a team's 12.7k gateway
  // sessions all held a word their system prompt did). The field's menu
  // turns it on; it stays on.
  let ownWords = false;
  try { ownWords = localStorage.getItem("magpie.sessionsOwnWords") === "1"; } catch {}
  // flat lists every folder that holds sessions as a row of its own, not
  // under the folders over it (nuzar_0 on X); the same menu turns it on
  let flat = false;
  try { flat = localStorage.getItem("magpie.sessionsFolders") === "flat"; } catch {}
  // The filter also finds a session by what was said in it: the server
  // reads the agent's conversations a moment after the last keystroke, and
  // a new keystroke cancels the read it was on (YOU on Discord: a session
  // the gateway recorded is named ses_…, and its words are how it is
  // remembered). found is that search, for one agent and one query.
  let found = null;       // { agent, needle, own, hits: Map(agent/id -> hit), busy, cut, unread, searched, total, indexing, error }
  let searchCtl = null;
  let searchT = 0;
  let indexT = 0;
  // elsewhere is the same words in every other agent's sessions, from
  // magpie's index of what was said (cryingLiu on X): { needle, agent,
  // hits, indexed, total, busy }, read again while the index is still
  // being made. The server leaves agent's own out before it counts the
  // limit: cut first, 30 newer Codex sessions took every hit, and the one
  // older Claude Code session wasn't shown on the Codex page (cryingLiu
  // on X).
  let elsewhere = null;
  let elseCtl = null;
  let elseT = 0;
  const ELSE_MORE = 20;
  // what was said is read a moment after the filter's words count: they
  // count once typing pauses (TYPE_WAIT), at Enter, and never while an
  // input method is still composing them (suetfungsit on X: each keystroke
  // filtered and redrew a long history's list, and a Chinese input method's
  // pinyin was searched before its characters were picked); typed is the
  // words in the field that don't count yet
  const SEARCH_WAIT = 100;
  const TYPE_WAIT = 200;
  let typed = null;
  let typeT = 0;
  const needleOf = (q) => q.trim().split(/\s+/).filter(Boolean).join(" ").toLowerCase();
  // termsOf are what a needle asks one part to hold, each anywhere in it,
  // as the server's needleTerms: its words, and words in quotes side by side
  const termsOf = (needle) => {
    const segs = needle.split('"'), out = [];
    segs.forEach((seg, i) => {
      const phrase = i % 2 === 1 && (segs.length % 2 === 1 || i < segs.length - 1);
      for (const w of phrase ? [seg.trim()] : seg.split(" ")) if (w && !out.includes(w)) out.push(w);
    });
    return out;
  };
  // and in text with its URL escapes undone, as the server's matchText:
  // a run that makes no character is left as it is
  const unescaped = (text) => text.replace(/(?:%[0-9a-f]{2})+/gi, (run) => { try { return decodeURIComponent(run); } catch { return run; } });
  const holdsAll = (text, terms) => { const low = needleOf(text); return terms.every((w) => low.includes(w)); };
  const holds = (text, terms) => terms.length > 0 && (holdsAll(text || "", terms) || (/%[0-9a-f]{2}/i.test(text || "") && holdsAll(unescaped(text), terms)));
  let trashOn = false;
  // Picking sessions to delete is a mode of its own, as in Finder and Mail:
  // off, no row carries a checkbox and there is no bar over the list
  // (yetone: a box on every row, and a lone Delete under the Trash).
  let selecting = false;
  let othersOpen = false;     // the folders an app or the system made, unfolded
  const picked = new Set();   // ids picked to delete, of the agent shown
  // the sizes the bar's By tokens picks under, each session counted as its
  // row shows it; smallPicked is the size last picked by, while the pick
  // is still just those, so the dialog says it
  const SMALL = [10e3, 20e3, 50e3, 100e3];
  const small = (n) => fmtN(n).replace(/\.0(?=\D|$)/, "");
  const smallOf = (list, n) => list.filter((s) => sessTokens(s) < n && !speedOf(s)?.live && Date.now() - Date.parse(s.last) >= 60e3);
  let smallPicked = null;
  const smallUnder = (ids) => smallPicked && ids.length === smallPicked.ids.size && ids.every((id) => smallPicked.ids.has(id)) ? smallPicked.n : 0;
  const opened = new Set();   // folders unfolded, by cwd (a folder over others by its path)
  const openTo = new Set();   // folders to open down to at the next draw, with every folder over them, by cwd
  const folderBoxes = new Map(); // each folder's box as drawn, by cwd
  const folderFolds = new Map(); // each folder's fold as drawn, by its key
  const inSight = new Set();  // the folders of the tree as last drawn whole, by keyOf
  let openedFor = "";         // the agent the folders were first unfolded for
  let detail = "";            // the session opened to its details, by agent/id
  const talkOpen = new Set(); // conversations whose sheet was opened, by agent/id
  const talks = new Map();    // what was said in them, as read, by agent/id
  const stepsOpen = new Map(); // the turns whose steps were unfolded, by conversation
  const stepFull = new WeakSet(); // the steps shown whole
  // A session's subagents sit under it, folded (#2261): the conversations
  // its agent started inside it (Claude Code, Qoder, OpenCode, Kimi Code:
  // s.subagents, each opened to what was said in it), and the Codex
  // threads that name it as their parent_session, which are sessions of
  // their own and drawn as such, only one step in. subsOpen is the
  // sessions unfolded, by agent/id; kidsOf is the sessions shown under
  // each one, and rootOf the top one each nested session is under, by
  // agent/id too, as last drawn.
  const subsOpen = new Set();
  let kidsOf = new Map();
  let rootOf = new Map();
  const keyOfSess = (s) => s.agent + "/" + s.id;
  const overKey = (s) => s.agent + "/" + s.parent_session;
  const MAX_DEPTH = 8;
  let loading = 0;
  let fitObserver = null;
  // Each session's output speed as the gateway counts it (/api/speeds,
  // gateway/session_speed.go), by "agent|session", read once a second
  // while the page is in sight and drawn on its rows: a curve of the last
  // two minutes, tokens a second now, and the round's numbers in a
  // popover. A session the gateway hasn't served lately has none.
  let speeds = new Map();
  let speedT = 0;
  let speedBusy = false;
  // speedSkips: ticks left before the next ask while no session has a
  // speed: nothing heard in curveForget, so a new one's curve, kept by
  // the gateway, shows within speedRestTicks seconds, and a resting page
  // asks a fifth as often
  let speedSkips = 0;
  const speedRestTicks = 5;
  let speedPop = null;    // { anchor, draw } of the popover open
  let focus = null;           // { agent, id, until }: a session to bring into sight once drawn
  let recordingBusy = false;
  // the agents picked in the consent (RustCats on X), by id, and whether
  // the choice is being saved
  const consentPicked = new Set();
  let consentBusy = false;
  // An open folder draws its latest SM_PAGE sessions and a "Show N more"
  // that adds the next page where it is (ChildhoodAndy on X: with thousands
  // of sessions, switching to the page or to another agent, a keystroke in
  // the filter and opening a session each drew every row again, 17,000
  // elements for 1,000 sessions, and scrolling stuttered). drawnIn is how
  // many of each folder's sessions are drawn, by cwd; it starts again at a
  // page when the agent or the filter changes.
  const SM_PAGE = 100;
  const drawnIn = new Map();
  // The server gives an agent's newest SM_LOAD sessions first, and the next
  // ones when the reader scrolls to the end of the list or asks for them
  // (choco9527 on Discord: ~12,000 gateway sessions were all read and sent
  // each time the page opened). A filter, and a session opened from another
  // page, ask for every one: what they match or open can be any of them.
  const SM_LOAD = 500;
  let everyOf = "";  // the agent whose every session is asked for
  let olderBusy = false;
  const askAll = (a) => !!query.trim() || (!!a && everyOf === a);
  const manageURL = (a, n, from) => "sessions/manage?agent=" + encodeURIComponent(a) +
    (askAll(a) ? "" : "&limit=" + Math.max(SM_LOAD, n || 0) + (from ? "&offset=" + from : "")) + "&effort=0";
  const sessionsOf = (d) => (d?.sessions || []).map((s) => ({ ...s, models: s.models || [] }));
  // The folders are drawn a page at a time too, under FOLDERS in drawnIn:
  // an app that runs Codex once per picture in a folder of its own left
  // 11,358 folders of one session each, and drawing them all made 114,000
  // elements, held every click on the page for over a second, and slowed
  // the Library page after it (yetone).
  const FOLDERS = "\x00folders";
  const OTHERS = "\x00others";
  // and every agent's sessions in one list, under ALL
  const ALL = "\x00all";

  // A session seen only through magpie's gateway has no folder magpie knows
  // (its agent's files are on another computer, in a container or under
  // another config folder): such sessions are grouped by that, not under
  // "No folder" with the agent's own (lc on Discord).
  const GW = "\x00gateway";
  // A session its agent ran with no project of its own, in a folder the
  // agent made for that one session: ZCode keeps ~/.zcode/workspace/
  // draft-<id> or <ms>-<uuid> (its host, 3.17.2), one for each session
  // started without a project.
  // One "folder" each was 40 folders of one session, and they are no
  // projects of the reader's (flandern1211_58540 on Discord): one group of
  // their own, not "No folder", keeps them apart from sessions whose agent
  // recorded no folder.
  const DRAFTS = "\x00drafts";
  // WorkBuddy's own sidebar is one list of its conversations' titles, and
  // it makes ~/WorkBuddy/YYYY-MM-DD-HH-MM-SS for each started without a
  // project: they are one group, before the projects. The folder is told by
  // its own two names, not by the home, so a WSL distro's are too, and a
  // project's is never taken for one when the home isn't known.
  const CHATS = "\x00chats";
  const buddyChat = (s) => /^workbuddy(-ai)?$/.test(s.agent)
    && /[\\/]WorkBuddy[\\/]\d{4}(-\d{2}){5}[\\/]?$/i.test(s.cwd || "");
  const zcodeDraft = (s) => {
    const home = (data?.home || "").replace(/\\/g, "/").replace(/\/+$/, "");
    if (!s.cwd) return false;
    const c = s.cwd.replace(/\\/g, "/");
    // Codex Desktop makes ~/Documents/Codex/<date>/<name> for every chat
    // started without a project (its outputs/ and work/), and Codex also
    // runs in temp folders and worktrees
    if (s.agent === "codex") return /\/Documents\/Codex\/\d{4}-\d{2}-\d{2}\//i.test(c) || scratch(s.cwd);
    if (!home || s.agent !== "zcode") return false;
    return c === home + "/.zcode/workspace" || c.startsWith(home + "/.zcode/workspace/");
  };
  const groupOf = (s) => buddyChat(s) ? CHATS : zcodeDraft(s) ? DRAFTS : s.cwd || (s.gateway ? GW : "");
  const groupName = (k) => k === GW ? t("Seen through the gateway")
    : k === DRAFTS ? t("Draft sessions") : k === CHATS ? t("Sessions without a project") : k ? baseName(k) : t("No folder");

  // A folder an app or the system made, not a project of the reader's: the
  // disk's root, a temp folder, or one under a hidden folder of a home
  // (~/.some-agent/…). They go under a fold of their own after the
  // projects (yetone: "/", "T" and folders named by UUIDs led the list).
  const scratch = (k) => {
    if (!k || k === GW || k === DRAFTS || k === CHATS) return false;
    const p = k.replace(/\\/g, "/").replace(/\/+$/, "");
    return p === "" || /^[a-z]:$/i.test(p)
      || /^\/(private\/)?(tmp|var\/tmp|var\/folders)(\/|$)/.test(p)
      || /\/AppData\/Local\/Temp(\/|$)/i.test(p)
      || /^([a-z]:)?\/(Users|home)\/[^/]+\/\.[^/]/i.test(p) || /^\/root\/\./.test(p);
  };
  // where a folder is, as its row says it: the folder it is in, with the
  // home folder as ~; the whole path is the row's title
  const whereOf = (p) => {
    const home = data?.home || "";
    const up = p.replace(/[\\/]+$/, "");
    const cut = Math.max(up.lastIndexOf("/"), up.lastIndexOf("\\"));
    if (home && up === home) return "~";
    const parent = cut < 0 ? "" : cut === 0 ? "/" : up.slice(0, cut);
    if (!home || !parent) return parent;
    return parent === home ? "~" : parent.startsWith(home + "/") || parent.startsWith(home + "\\") ? "~" + parent.slice(home.length) : parent;
  };

  const TRASH = "M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5M7 7v4M9 7v4";
  const TERM = "M3 4.5 6 7.5 3 10.5M7.5 11.5h5.5";
  const UNDO = "M5.5 3.5 2.5 6.5l3 3M2.5 6.5H10a3.5 3.5 0 0 1 0 7H7";
  const MOVE = "M2.5 8h10M9.5 5l3 3-3 3";

  // fillIn asks again, while rows are still pending (a file of theirs not
  // read whole yet: their first lines are what shows), for what the read
  // behind the answer has found; only the list is drawn again, so the
  // filter keeps its focus and an open menu stays.
  let fillT = 0;
  function fillSoon() {
    clearTimeout(fillT);
    if (!data?.sessions?.some((s) => s.pending)) return;
    const n = loading, was = data.agent;
    fillT = setTimeout(async () => {
      if (n !== loading || view !== "sessions") return;
      let d;
      try { d = await api(manageURL(was, data.sessions.length)); } catch { return fillSoon(); }
      if (n !== loading || !data || data.agent !== was || d?.agent !== was) return;
      data = { ...data, ...d, agents: d?.agents || [], sessions: sessionsOf(d), trash: d?.trash || [], agent: was };
      if (view === "sessions" && !trashOn) inPlace(redrawList); // the pages shown stay
      fillSoon();
    }, 1500);
  }

  async function load(name) {
    const n = ++loading;
    clearTimeout(fillT);
    olderBusy = false;
    if (!data) draw();
    const want = name ?? agent;
    if (everyOf !== want) everyOf = "";
    try {
      // as many as the reader has loaded of this agent's, a first page of
      // another's
      const d = await api(manageURL(want, data?.agent === want ? data.sessions?.length : 0));
      if (n !== loading) return;
      // models may be null for a session that spent nothing
      data = { ...d, agents: d?.agents || [], sessions: sessionsOf(d), trash: d?.trash || [], agent: d?.agent || "" };
      failed = "";
      talks.clear(); // read again when shown: a session may have gone on
      if (agent !== d.agent) { agent = d.agent; picked.clear(); }
      if (query) searchSoon(); // the same words, in this agent's sessions
    } catch (e) {
      if (n !== loading) return;
      failed = e.message;
    }
    if (view === "sessions") { draw(); speedsOn(); }
    if (n === loading) fillSoon();
  }

  // older adds the agent's next SM_LOAD sessions under those loaded, or
  // every one left (all); only the list is drawn again, so the filter keeps
  // its focus and the pages drawn stay
  async function older(all) {
    if (olderBusy || !data?.more || !data.sessions) return;
    olderBusy = true;
    const n = loading, was = data.agent, from = data.sessions.length;
    if (all) everyOf = was;
    page?.querySelector(".sm-older")?.setAttribute("disabled", "");
    let d = null;
    try { d = await api(all ? manageURL(was) : manageURL(was, SM_LOAD, from)); } catch {}
    if (n !== loading || !data || data.agent !== was) return;
    olderBusy = false;
    if (d?.agent === was) {
      const rows = sessionsOf(d);
      let sessions = rows;
      if (!all) {
        // what came in since is in both; the first stays
        const have = new Set(data.sessions.map(keyOfSess));
        sessions = [...data.sessions, ...rows.filter((s) => !have.has(keyOfSess(s)))];
      }
      data = { ...data, agents: d.agents || data.agents, sessions, total: d.total, more: !!d.more };
    }
    if (view === "sessions" && !trashOn) inPlace(redrawList);
    fillSoon();
  }

  // inPlace draws the list again with the first row in view that is still
  // there where it was on screen: a folder that comes in over it moves the
  // view, not the row. A page at its top stays at its top.
  function inPlace(draw) {
    const marks = () => [...folderFolds].map(([k, e]) => ["f" + keyOf(k), e])
      .concat([...page.querySelectorAll(".row.sm-sess")].map((e) => ["s" + e.dataset.id, e]));
    const y = (e) => e.getBoundingClientRect().top;
    const from = y(page), to = from + page.clientHeight;
    const was = page.scrollTop < 1 ? [] : marks().map(([k, e]) => [k, y(e)]).filter(([, at]) => at >= from && at < to).sort((a, b) => a[1] - b[1]);
    draw();
    const now = was.length ? new Map(marks()) : null;
    const kept = was.find(([k]) => now.has(k));
    if (!kept) return;
    if (held?.v === page) held = null; // the press that asked for more held its button, now gone
    page.scrollTop += y(now.get(kept[0])) - kept[1];
    readerLeaves(page);
  }

  // reveal: the Sessions page, from the Usage page's list (#752):
  // on the session's agent, its folder unfolded and the session opened to
  // its details, brought into sight once it is drawn; with no id, the page
  // on that agent (or as it was). The reader's click is what moves the view.
  function reveal(s, e) {
    if (s.agent && s.agent !== agent) {
      agent = s.agent;
      try { localStorage.setItem("magpie.sessionsAgent", agent); } catch {}
      picked.clear();
      if (data) data = { ...data, agent, sessions: null };
    }
    trashOn = false;
    if (s.id) {
      everyOf = agent; // the session can be past the first page
      clearTimeout(typeT);
      typed = null;
      query = "";
      searchSoon();
      detail = agent + "/" + s.id;
      openedFor = agent;
      opened.clear();
      opened.add(groupOf(s));
      openTo.add(groupOf(s));
      focus = scrollOnPurpose(e) ? { agent, id: s.id, until: performance.now() + 5000 } : null;
    }
    show("sessions");
  }

  // bring the session asked for into sight, once its row is drawn
  function toFocus() {
    if (!focus || focus.agent !== data?.agent || !data.sessions) return;
    if (performance.now() > focus.until) { focus = null; return; }
    const r = page.querySelector(`.row.sm-sess[data-id="${CSS.escape(focus.id)}"]`);
    focus = null;
    if (!r) return;
    readerScrolls(1000);
    r.closest(".sm-item").scrollIntoView({ block: "nearest", behavior: "instant" });
    readerLeaves(page);
  }

  const current = () => data?.agents.find((a) => a.agent === data.agent);
  // the tab of every agent's sessions, for a reader of two agents or more
  const everyTab = () => data?.agents.length > 1 ? { agent: EVERY, name: t("All"), count: data.agents.reduce((n, a) => n + a.count, 0) } : null;
  const tabNow = () => everyone() ? everyTab() : current();
  // whose a session shown is
  const agentFor = (s) => everyone() ? agentOf(s.agent) : current();
  // the search of what was said, when it is of the agent and words shown
  const search = () => found && found.agent === data?.agent && found.needle === needleOf(query) && found.own === ownWords ? found : null;
  const hitOf = (s) => search()?.hits.get(keyOfSess(s));
  const shown = () => {
    const q = query.trim().toLowerCase();
    const list = data?.sessions || [];
    return q ? list.filter((s) => hitOf(s) || [s.title, s.cwd, s.id, ...(s.models || []).map((m) => m.model), ...(s.labels || [])].some((x) => (x || "").toLowerCase().includes(q))) : list;
  };

  // filterBy makes v the filter's words; now (Enter, Escape) searches what
  // was said at once
  function filterBy(v, now) {
    clearTimeout(typeT);
    typed = null;
    if (v === query && !now) return;
    query = v;
    drawnIn.clear();
    searchSoon(now);
    redrawList();
    if (query.trim() && data?.more) older(true);
  }

  // searchSoon searches what was said for the filter's words, a moment on
  // or now; fewer than two letters search nothing
  function searchSoon(now) {
    clearTimeout(searchT);
    const needle = needleOf(query);
    if (!data?.agent || [...needle].length < 2) {
      clearTimeout(indexT);
      searchCtl?.abort();
      searchCtl = null;
      found = null;
      elseSoon("");
      return;
    }
    elseSoon(everyone() ? "" : needle, 0, now);
    if (found && found.agent === data.agent && found.needle === needle && found.own === ownWords && !found.busy && !found.error) return;
    clearTimeout(indexT);
    searchCtl?.abort();
    searchCtl = null;
    let mine = found = { agent: data.agent, needle, own: ownWords, hits: new Map(), busy: true };
    const ask = async (again) => {
      const ctl = searchCtl = new AbortController();
      try {
        const r = await api(`sessions/search?agent=${encodeURIComponent(mine.agent)}&q=${encodeURIComponent(needle)}${mine.own ? "&only=typed" : ""}`, undefined, undefined, ctl.signal);
        if (found !== mine) return;
        mine = found = { ...mine, busy: false, hits: new Map((r?.hits || []).map((h) => [(h.agent || mine.agent) + "/" + h.id, h])), cut: !!r?.cut, unread: !!r?.unread, searched: r?.searched || 0, total: r?.total || 0,
          // every agent's are looked up in magpie's index, asked again
          // while it has sessions to read yet, as elseSoon's
          indexing: r?.listing || r?.indexed < r?.listed ? { listing: !!r.listing, n: r.indexed || 0, total: r.listed || 0 } : null };
        if (mine.indexing && again < 40) indexT = setTimeout(() => { if (found === mine) ask(again + 1); }, 3000);
      } catch (e) {
        if (ctl.signal.aborted || found !== mine) return;
        mine = found = { ...mine, busy: false, error: e.message };
      }
      if (searchCtl === ctl) searchCtl = null;
      if (view === "sessions" && !trashOn) { if (!again) drawnIn.clear(); redrawList(); }
    };
    searchT = setTimeout(ask, now ? 0 : SEARCH_WAIT, 0);
  }

  // elseSoon searches every agent's sessions for needle (none in gateway
  // mode, where no agent's files here are read), once typing pauses, and
  // again a few seconds on while magpie's index has sessions to read yet
  function elseSoon(needle, again = 0, now) {
    clearTimeout(elseT);
    if (!needle || data?.reads?.gateway) {
      elseCtl?.abort();
      elseCtl = null;
      elsewhere = null;
      return;
    }
    const shown = data?.agent || "";
    if (!again && elsewhere?.needle === needle && elsewhere.agent === shown && elsewhere.own === ownWords && !elsewhere.error) return;
    elseCtl?.abort();
    elseCtl = null;
    const mine = elsewhere = again ? elsewhere : { needle, agent: shown, own: ownWords, hits: [], busy: true };
    elseT = setTimeout(async () => {
      const ctl = elseCtl = new AbortController();
      try {
        const r = await api(`sessions/said?q=${encodeURIComponent(needle)}&not=${encodeURIComponent(mine.agent)}&limit=${ELSE_MORE}${mine.own ? "&only=typed" : ""}`, undefined, undefined, ctl.signal);
        if (elsewhere !== mine) return;
        elsewhere = { needle, agent: mine.agent, own: mine.own, busy: false, hits: r?.hits || [], indexed: r?.indexed || 0, total: r?.total || 0, listing: !!r?.listing };
        if ((elsewhere.listing || elsewhere.indexed < elsewhere.total) && again < 40) {
          const now = elsewhere;
          elseT = setTimeout(() => { if (elsewhere === now) { elsewhere = { ...now }; elseSoon(needle, again + 1); } }, 3000);
        }
      } catch (e) {
        if (ctl.signal.aborted || elsewhere !== mine) return;
        elsewhere = { needle, agent: mine.agent, own: mine.own, busy: false, hits: [], error: e.message };
      }
      if (elseCtl === ctl) elseCtl = null;
      if (view === "sessions" && !trashOn) redrawList();
    }, again || now ? 0 : SEARCH_WAIT);
  }
  // the search elsewhere of the words and agent shown
  const elseOf = () => elsewhere && data && elsewhere.needle === needleOf(query) && elsewhere.agent === data.agent && elsewhere.own === ownWords ? elsewhere : null;

  // elseBox is the sessions of other agents that said what was searched
  // for; a click shows the conversation at the words
  function elseBox() {
    const f = elseOf();
    const hits = f ? f.hits.slice(0, ELSE_MORE) : [];
    const still = f && !f.busy && (f.listing || f.indexed < f.total);
    if (!f || (!hits.length && !still)) return null;
    const box = el("div", "list sm-else");
    const h = el("div", "row sm-else-head");
    h.append(el("span", "name", t("Other agents")));
    if (still) h.append(el("span", "note", f.listing ? t("Indexing sessions…") : t("Indexing {n} of {total} sessions…", { n: f.indexed, total: f.total })));
    box.append(h);
    for (const x of hits) {
      const r = el("button", "row sess sm-else-row");
      r.type = "button";
      r.dataset.agent = x.agent;
      r.dataset.id = x.id;
      r.setAttribute("aria-haspopup", "dialog");
      const a = agentOf(x.agent);
      const who = el("span", "who");
      const s = { agent: x.agent, id: x.id, title: x.title || x.id };
      who.append(el("span", "name", x.title || t("(no prompt)")),
        el("span", "sub", [a.name, x.last ? ago(x.last) : "", x.wsl ? "WSL " + x.wsl : "", x.cwd || ""].filter(Boolean).join(" · ")),
        hitLine(x.hit));
      r.append(icon(a.icon), who);
      r.onclick = (e) => {
        e.stopPropagation();
        if (window.getSelection()?.toString()) return;
        talkSheet(s, null, f.needle);
      };
      box.append(r);
    }
    return box;
  }

  // what the search is doing, above the list, when it says more than the
  // rows do
  function searchNote() {
    const f = search();
    if (!f) return null;
    let text = "";
    if (f.busy) text = t("Searching what was said…");
    else if (f.error) text = t("Couldn't search what was said: {error}", { error: f.error });
    else if (f.indexing) text = f.indexing.listing ? t("Indexing sessions…") : t("Indexing {n} of {total} sessions…", f.indexing);
    else if (f.unread) text = t("{agent}'s own files of its sessions can't be read here, so only what magpie recorded through the gateway is searched.", { agent: current()?.name || f.agent });
    else if (f.cut) text = t("Searched what was said in the latest {n} of {total} sessions.", { n: f.searched, total: f.total });
    if (!text) return null;
    const p = el("p", "usage-note sm-note sm-search-note", text);
    p.setAttribute("role", "status");
    return p;
  }

  // the words round where a session said what was searched for; given
  // its session, a click shows the conversation there
  function hitLine(h, s) {
    const d = el(s ? "button" : "div", "sub sm-hit");
    d.append(h.before || "", el("mark", "", h.match), h.after || "");
    d.title = (h.before || "") + h.match + (h.after || "");
    if (s) {
      d.type = "button";
      d.setAttribute("aria-haspopup", "dialog");
      d.onclick = (e) => {
        e.stopPropagation();
        if (window.getSelection()?.toString()) return;
        talkSheet(s, null, needleOf(query));
      };
    }
    return d;
  }

  function draw() {
    const keepFocus = page.querySelector(".sm-agent-pick:focus, .sm-agents .opt:focus");
    fitObserver?.disconnect();
    if (page.querySelector(".sm-agent-pick.open")) closeProtoMenu();
    page.classList.toggle("loading", !data?.sessions && !failed);
    page.replaceChildren(head(), body());
    const bar = page.querySelector(".sm-head");
    const wrap = page.querySelector(".sm-switch");
    const tabs = wrap.querySelector(".sm-agents");
    const pick = wrap.querySelector(".sm-agent-pick");
    const filter = page.querySelector(".sm-filter");
    const go = page.querySelector(".sm-toset");
    const sel = page.querySelector(".sm-select"), comes = [filter, page.querySelector(".sm-find-opts"), sel];
    const fit = () => {
      if (!wrap.offsetWidth) return;
      // measured with Select in the head and Trash closed: going to a tab
      // without them never moves the tab under the pointer
      const hid = comes.map((x) => x.hidden), word = sel.textContent;
      if (data?.agents.length) for (const x of comes) x.hidden = x === sel && !data.agents.some((a) => a.deletable);
      sel.textContent = t("Select");
      const focused = document.activeElement;
      // on one line, or on two where that cuts what is in it
      let compact;
      for (const two of [false, true]) {
        bar.classList.toggle("two-lines", two);
        compact = tooWide();
        if (whole()) break;
      }
      comes.forEach((x, i) => { x.hidden = hid[i]; });
      sel.textContent = word;
      if (!compact && pick.classList.contains("open")) closeProtoMenu();
      if (compact && tabs.contains(focused)) pick.focus({ preventScroll: true });
      else if (!compact && focused === pick) tabs.querySelector(".on")?.focus({ preventScroll: true });
    };
    // whether the tabs give way to the menu; the one chosen is shown
    const tooWide = () => {
      filter.style.flexBasis = "";
      wrap.classList.remove("menu");
      // Measure the actual labels, including language, font and text zoom,
      // rather than guessing a breakpoint or a number of agents.
      tabs.hidden = false;
      const room = parseFloat(getComputedStyle(wrap).width);
      // the search gives way to the tabs, down to its least, before the menu
      // takes them (Settings › came into the head beside them). One on a
      // line of its own, as on a narrow window or a phone's or tablet's
      // web page, has no room to give: it came up beside the tabs and left
      // them a sliver (jimlee0824v2 on X, an unfolded Galaxy Fold7)
      const fw = filter.getBoundingClientRect().top < wrap.getBoundingClientRect().bottom ? filter.offsetWidth : 0;
      const wide = (over) => over > 0 && (!fw || fw - over < 110);
      const every = everyTab() && tabs.firstChild;
      tabs.classList.remove("bare");
      let over = tabs.scrollWidth - Math.floor(room);
      // tabs that fit but for the one of every agent stay, without counts
      if (every && wide(over) && !wide(over - every.offsetWidth)) {
        tabs.classList.add("bare");
        over = tabs.scrollWidth - Math.floor(room);
      }
      const compact = wide(over);
      if (over > 0 && !compact) filter.style.flexBasis = Math.ceil(fw - over) + "px";
      tabs.hidden = compact || !data?.agents.length;
      pick.hidden = !compact || !tabNow();
      wrap.classList.toggle("menu", compact);
      return compact;
    };
    // whether the head holds it all: the search wide enough to type in, and
    // the last button neither past the head's end nor on a line of its own
    const whole = () => {
      if (filter.hidden) return true;
      const last = go.hidden ? page.querySelector(".sm-trash-btn") : go;
      const b = last.getBoundingClientRect(), f = filter.getBoundingClientRect();
      return filter.offsetWidth >= 60 && b.right <= bar.getBoundingClientRect().right + 0.5
        && (b.top < wrap.getBoundingClientRect().bottom || b.top < f.bottom && f.top < b.bottom);
    };
    // the head, not the tabs' box, which the search's width changes. Fitted
    // on the next frame: one line made two is a taller head, which in the
    // observer's own call WebKit reports as a loop (see quotaFit)
    let asked = 0;
    fitObserver = new ResizeObserver(() => { asked ||= requestAnimationFrame(() => { asked = 0; fit(); }); });
    fitObserver.observe(bar);
    fit();
    if (keepFocus) (pick.hidden ? tabs.querySelector(".on") : pick)?.focus({ preventScroll: true });
  }

  function chooseAgent(name) {
    if (name === data.agent && !trashOn) return;
    trashOn = false;
    selecting = false;
    agent = name;
    try { localStorage.setItem("magpie.sessionsAgent", name); } catch {}
    picked.clear();
    detail = "";
    data = { ...data, agent: name, sessions: null };
    draw();
    load(name);
  }

  // The gateway conversations setting (#1355): a card above the list, shown
  // only where it applies — when this agent has sessions seen through the
  // gateway, in gateway mode, or once recording is on or text is kept. A
  // switch that says what it keeps and where, and, while there is kept
  // text, a delete that says what it deletes and asks first in magpie's own
  // dialog (lee on Discord: a bare checkbox and a lone trash icon under the
  // tabs read as stray controls).
  const recordingApplies = () => typeof data?.recording === "boolean"
    && (data.recording || data.recorded || (typeof gatewayMode !== "undefined" && gatewayMode) || !!data.sessions?.some((s) => s.gateway));

  // how long and how much is kept, as the listing read it (Settings ›
  // Privacy › Advanced sets it)
  const keptAs = () => typeof data?.keepDays === "number" ? { gatewayKeepDays: data.keepDays, gatewayKeepMB: data.keepMB } : prefs;
  function recordingCard() {
    const on = data.recording;
    const card = el("div", "list row sm-record" + (on ? " on" : ""));
    const sw = el("button", "lib-switch sm-record-switch" + (on ? " on" : ""));
    sw.type = "button";
    sw.setAttribute("role", "switch");
    sw.setAttribute("aria-checked", String(on));
    sw.disabled = recordingBusy;
    sw.append(el("i"));
    const words = el("div", "sm-record-words");
    const name = el("span", "sm-record-name", t("Record gateway conversations"));
    name.id = "smRecordName";
    sw.setAttribute("aria-labelledby", name.id);
    // how long and how much: Settings › Privacy & Security › Advanced (gatewayKeepWords)
    const keep = gatewayKeepWords(keptAs());
    words.append(name, el("span", "sm-record-sub", t(on
      ? "On: what agents send through the gateway, and the replies, are kept on this computer only, {keep}, to read under each gateway session"
      : "Off: gateway sessions show only what they used. Turned on, their text is kept on this computer only, {keep}", { keep })));
    sw.onclick = async (e) => {
      e.stopPropagation();
      if (sw.disabled) return;
      if (!on && !await confirmAction(t("Record gateway conversations"), t("Prompts, replies and tool results may contain private code and files. Store them on this server {keep}? Recognized secrets are masked, but this is not a privacy guarantee.", { keep }), t("Enable"))) return;
      recordingBusy = true;
      sw.disabled = true;
      try {
        const result = await api("sessions/recording", { on: !on });
        data.recording = result.recording;
      } catch (err) { status(err.message, "err"); }
      finally { recordingBusy = false; draw(); }
    };
    card.append(sw, words);
    if (data.recorded) {
      const clear = el("button", "text sm-record-clear");
      clear.type = "button";
      clear.disabled = recordingBusy;
      clear.append(svg(TRASH, 13, 1.4), el("span", "", t("Delete saved conversations…")));
      clear.onclick = async (e) => {
        e.stopPropagation();
        if (!await confirmAction(t("Stop recording and clear saved conversations"), t("Delete all locally recorded gateway conversation content? Usage totals and native session files are kept."), t("Delete"))) return;
        recordingBusy = true;
        clear.disabled = true;
        try { await api("sessions/recording", { clear: true }); talks.clear(); await load(); for (const b of document.querySelectorAll(".sess-sheet .sess-talk")) b.again?.(); }
        catch (err) { status(err.message, "err"); }
        finally { recordingBusy = false; draw(); }
      };
      card.append(clear);
    }
    return card;
  }

  // The consent (RustCats on X: a new install showed every agent's history
  // before anyone agreed to it). Until the reader says which agents'
  // sessions magpie may read (data.reads.asked), it reads none of them and
  // this card comes first: the agents found here, each with its own
  // switch, off; Allow selected reads those picked, and Allow all every
  // agent, those found later too. Settings › Privacy & Security changes it later.
  // In gateway mode no agent's files here are read (reads.gateway), so
  // there is nothing to ask.
  const consentApplies = () => data?.reads && data.reads.asked === false && !data.reads.gateway;

  function consentCard() {
    const found = data.reads.found || [];
    // a card as wide as the gateway conversations one under it, its agents
    // a wrapping row of chips, each with its own switch, the buttons beside
    // them (under them in a narrow window), as laterCard's
    const card = el("div", "list sm-consent");
    const title = el("b", "sm-consent-title", t("Show your agents' sessions?"));
    title.id = "smConsentTitle";
    card.setAttribute("role", "group");
    card.setAttribute("aria-labelledby", title.id);
    const words = el("div", "sm-consent-words");
    words.append(title, el("p", "sm-consent-sub", t("magpie reads no agent's session history until you allow it. Pick the agents whose sessions this page may show; what magpie's gateway served is counted either way. You can change this in Settings › Privacy & Security.")));
    card.append(words);
    if (found.length) {
      const list = el("div", "sm-consent-list");
      for (const x of found) {
        const on = consentPicked.has(x.agent);
        const row = el("div", "sm-consent-row");
        const name = el("span", "sm-consent-name", x.name);
        name.id = "smConsent-" + x.agent;
        const sw = el("button", "lib-switch" + (on ? " on" : ""));
        sw.type = "button";
        sw.setAttribute("role", "switch");
        sw.setAttribute("aria-checked", String(on));
        sw.setAttribute("aria-labelledby", name.id);
        sw.disabled = consentBusy;
        sw.append(el("i"));
        sw.onclick = (e) => {
          e.stopPropagation();
          if (consentPicked.has(x.agent)) consentPicked.delete(x.agent); else consentPicked.add(x.agent);
          const now = consentPicked.has(x.agent);
          sw.classList.toggle("on", now);
          sw.setAttribute("aria-checked", String(now));
          const some = card.querySelector(".sm-consent-some");
          if (some) some.disabled = consentBusy || !consentPicked.size;
        };
        row.onclick = () => sw.click();
        row.append(icon(x.icon), name, sw);
        list.append(row);
      }
      words.append(list);
    } else {
      words.append(el("p", "sm-consent-none", t("No agent's sessions were found on this computer yet.")));
    }
    const acts = el("div", "sm-consent-acts");
    const save = async (all) => {
      consentBusy = true;
      draw();
      const agents = {};
      for (const x of found) agents[x.agent] = all || consentPicked.has(x.agent);
      try {
        await api("sessions/reads", { all, agents });
        consentPicked.clear();
        await load();
      } catch (err) { status(err.message, "err"); }
      finally { consentBusy = false; draw(); }
    };
    if (found.length) {
      const some = el("button", "text sm-consent-some", t("Allow selected"));
      some.type = "button";
      some.disabled = consentBusy || !consentPicked.size;
      some.onclick = () => save(false);
      acts.append(some);
    }
    const all = el("button", "text primary sm-consent-all", t("Allow all"));
    all.type = "button";
    all.disabled = consentBusy;
    all.onclick = () => save(true);
    acts.append(all);
    card.append(acts);
    return card;
  }

  // An agent found after the user chose which agents' sessions to read
  // (baysonfox on X: Antigravity 2.0, installed after allow selected,
  // showed only what came through the gateway): a choice that names its
  // agents reads no other, so the page asks about each such agent once
  // (reads.found[].new). Allow names it on, Keep off names it off; either
  // way it isn't asked about again, and Settings › Privacy & Security changes it.
  const laterFound = () => data?.reads?.asked && !data.reads.gateway ? (data.reads.found || []).filter((x) => x.new) : [];
  let laterBusy = false;

  function laterCard(found) {
    const card = el("div", "list sm-consent sm-later");
    const title = el("b", "sm-consent-title", t("Show these agents' sessions too?"));
    title.id = "smLaterTitle";
    card.setAttribute("role", "group");
    card.setAttribute("aria-labelledby", title.id);
    // the agents are a row of chips beside the buttons, as wide as the
    // cards under it (an X user at 1860px: a narrow column in the middle
    // of the page); in a narrow window the buttons go under them
    const words = el("div", "sm-consent-words");
    const list = el("div", "sm-consent-list");
    for (const x of found) {
      const row = el("div", "sm-consent-row");
      row.append(icon(x.icon), el("span", "sm-consent-name", x.name));
      list.append(row);
    }
    words.append(title, list);
    card.append(words);
    const acts = el("div", "sm-consent-acts");
    const save = async (on) => {
      laterBusy = true;
      draw();
      const agents = {};
      for (const x of found) agents[x.agent] = on;
      try {
        await api("sessions/reads", { agents });
        await load();
      } catch (err) { status(err.message, "err"); }
      finally { laterBusy = false; draw(); }
    };
    const off = el("button", "text sm-later-off", t("Keep off"));
    off.type = "button";
    off.disabled = laterBusy;
    off.onclick = () => save(false);
    const on = el("button", "text primary sm-later-on", t("Show their sessions"));
    on.type = "button";
    on.disabled = laterBusy;
    on.onclick = () => save(true);
    acts.append(off, on);
    card.append(acts);
    return card;
  }

  function head() {
    const h = el("div", "usage-head sm-head");
    const wrap = el("div", "sm-switch");
    const tabs = el("div", "segs regions sm-agents");
    const list = data ? [everyTab(), ...data.agents].filter(Boolean) : [];
    for (const x of list) {
      const on = x.agent === data.agent && !trashOn;
      const b = el("button", "opt" + (on ? " on" : ""));
      b.type = "button";
      b.setAttribute("aria-pressed", String(on));
      if (x.icon) b.append(icon(x.icon));
      b.append(el("span", "", x.name), el("em", "", String(x.count)));
      b.onclick = () => chooseAgent(x.agent);
      tabs.append(b);
    }
    const a = current(), tab = tabNow();
    const pick = el("button", "sess-pick sm-agent-pick");
    pick.type = "button";
    pick.hidden = !tab;
    pick.disabled = (data?.agents.length || 0) < 2;
    pick.setAttribute("aria-haspopup", "menu");
    pick.setAttribute("aria-expanded", "false");
    if (tab) {
      pick.title = tab.name;
      if (tab.icon) pick.append(icon(tab.icon));
      pick.append(el("span", "", tab.name), el("em", "", String(tab.count)), svg(CHEV, 11, 1.6));
      pick.onclick = (e) => {
        e.stopPropagation();
        if (pick.classList.contains("open")) return closeProtoMenu();
        const opts = list.map((x) => ({ v: x.agent, name: x.name, icon: x.icon, note: String(x.count), literalName: true }));
        openProtoMenu(pick, opts, data.agent, (name) => {
          pick.focus({ preventScroll: true });
          chooseAgent(name);
        }, "Agent", "sm-agent-menu");
        iconItems(opts);
      };
    }
    wrap.append(tabs, pick);
    h.append(wrap);
    const q = el("input", "sess-filter sm-filter");
    q.type = "search";
    q.spellcheck = false;
    q.autocomplete = "off";
    q.placeholder = t("Search sessions");
    q.value = typed ?? query;
    q.hidden = trashOn;
    let composing = false;
    const later = () => { typed = q.value; clearTimeout(typeT); typeT = setTimeout(() => filterBy(q.value), TYPE_WAIT); };
    q.oninput = (e) => { if (e.isComposing || composing) { typed = q.value; clearTimeout(typeT); } else later(); };
    q.addEventListener("compositionstart", () => { composing = true; clearTimeout(typeT); });
    q.addEventListener("compositionend", () => { composing = false; later(); });
    q.onkeydown = (e) => {
      if (e.isComposing || e.keyCode === 229) return; // the input method's own Enter or Escape
      if (e.key === "Enter") filterBy(q.value, true);
      else if (e.key === "Escape" && q.value) { e.stopPropagation(); q.value = ""; filterBy("", true); }
    };
    // what the search looks at, and how the folders are listed: a menu
    // beside the field, marked while only what the user typed is searched
    const opts = el("button", "text sm-find-opts" + (ownWords ? " on" : ""));
    opts.type = "button";
    opts.hidden = trashOn;
    opts.title = t("Options");
    opts.setAttribute("aria-label", t("Options"));
    opts.setAttribute("aria-haspopup", "menu");
    opts.setAttribute("aria-expanded", "false");
    opts.append(svg(PREFS_GLYPH, 13, 1.4));
    opts.onclick = (e) => {
      e.stopPropagation();
      if (opts.classList.contains("open")) return closeProtoMenu();
      const list = [{ v: "own", name: "Only what I typed", ticked: ownWords }];
      // every agent's sessions are in no folders
      if (!everyone()) list.push({ v: "", name: "As a tree" }, { v: "flat", name: "As a list" });
      openProtoMenu(opts, list, flat ? "flat" : "", (v) => {
        if (v === "own") {
          ownWords = !ownWords;
          try { localStorage.setItem("magpie.sessionsOwnWords", ownWords ? "1" : "0"); } catch {}
          searchSoon(true);
        } else {
          flat = v === "flat";
          try { flat ? localStorage.setItem("magpie.sessionsFolders", "flat") : localStorage.removeItem("magpie.sessionsFolders"); } catch {}
          // the session opened to its details stays in sight
          const s = data?.sessions?.find((x) => keyOfSess(x) === (rootOf.get(detail) || detail));
          if (s && opened.has(groupOf(s))) openTo.add(groupOf(s));
        }
        drawnIn.clear();
        draw();
        page.querySelector(".sm-find-opts")?.focus({ preventScroll: true });
      }, "Search sessions", "sess-menu");
      document.querySelector(".proto-menu [role=menuitemradio]")?.before(el("div", "pm-head", t("Folder")));
    };
    const sel = el("button", "text sm-select" + (selecting ? " on" : ""), t(selecting ? "Done" : "Select"));
    sel.type = "button";
    sel.setAttribute("aria-pressed", String(selecting));
    sel.hidden = trashOn || !a?.deletable || !data?.sessions?.some((s) => s.deletable);
    sel.onclick = () => {
      selecting = !selecting;
      if (!selecting) picked.clear();
      draw();
    };
    const tr = el("button", "text sm-trash-btn" + (trashOn ? " on" : ""));
    tr.type = "button";
    tr.setAttribute("aria-pressed", String(trashOn));
    tr.append(svg(TRASH, 13, 1.4), el("span", "", t("Trash")));
    if (data?.trash.length) tr.append(el("em", "", String(data.trash.length)));
    tr.onclick = () => { trashOn = !trashOn; selecting = false; picked.clear(); draw(); speedsOn(); };
    // which agents' history is read is Settings › Privacy & Security's (the scattered
    // settings audit after netube99 on X); gateway mode reads none there.
    // How long recorded conversations are kept is Privacy's Advanced
    // (wangdepan on X), named wherever the recording card shows. The
    // terminal a session opens in is General's. With more than one, a menu
    // names each
    const go = el("button", "text sm-toset");
    go.type = "button";
    go.append(el("span", "", t("Settings")), " ›");
    const gw = !!data?.reads?.gateway;
    const to = [...(gw ? [] : ["privacy"]), ...(recordingApplies() ? ["keep"] : []), ...(!gw && sessionTerminalShows(prefs) ? ["general"] : [])];
    go.hidden = !to.length;
    const at = { privacy: ["privacy", "#sessionReadsList .row", "Agents' session history"], keep: ["privacy", "#gatewayKeepDaysRow", "Keep recorded gateway conversations"],
      general: ["general", "#sessionTerminalRow", "Session terminal"] };
    const where = (tab) => t("Settings") + " › " + $("#setTab-" + tab).textContent;
    const reach = (ev, v) => {
      if (v === "keep") $("#privacyMore").open = true;
      openSettingsAt(ev, at[v][0], at[v][1]);
    };
    go.onclick = (e) => {
      if (to.length === 1) return reach(e, to[0]);
      e.stopPropagation();
      if (go.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(go, to.map((v) => ({ v, name: at[v][2], note: where(at[v][0]) })), null, (v, ev) => reach(ev, v), "Settings", "sess-menu", "right");
    };
    h.append(q, opts, sel, tr, go);
    return h;
  }

  function body() {
    const box = el("div", "sm-body");
    if (failed) { box.append(el("div", "empty-state", failed)); return box; }
    if (!data || (!trashOn && !data.sessions)) {
      const l = el("div", "list sm-group");
      for (let i = 0; i < 4; i++) { const r = el("div", "row"); r.append(el("span", "skeleton sk-line")); l.append(r); }
      box.append(l);
      return box;
    }
    if (trashOn) { box.append(...trash()); return box; }
    if (consentApplies()) box.append(consentCard());
    else if (laterFound().length) box.append(laterCard(laterFound()));
    if (recordingApplies()) box.append(recordingCard());
    if (!data.agents.length) {
      if (consentApplies()) return box;
      const e = el("div", "empty-state");
      e.append(el("b", "", t("No sessions yet")), el("span", "", data.reads?.gateway
        // gateway mode lists no session of this computer's agents
        ? t("The sessions of agents on other computers that use this gateway show up here, by the folder they ran in.")
        : t("Claude Code's, Codex's, Hermes's, OpenCode's and Pi's sessions on this computer show up here, by the folder they ran in.")));
      box.append(e);
      return box;
    }
    const a = current();
    // what can't be deleted says so; the gateway's sessions, which can,
    // say why they can't be resumed and what Delete removes of them
    const locked = data.sessions.filter((s) => !s.deletable);
    if (a && (locked.length || !a.deletable)) {
      const canResume = locked.some((s) => s.resume);
      const key = locked.some((s) => s.read_only)
        ? canResume
          ? "Some {agent} sessions are read only and cannot be deleted."
          : "These {agent} sessions are read only; magpie can list them, but cannot resume or delete them."
        : canResume
          ? "magpie can list {agent}'s sessions and resume them, but not delete them: they aren't kept as files of their own."
          : "magpie can list {agent}'s sessions, but cannot resume or delete them.";
      box.append(el("p", "usage-note sm-note", t(key, { agent: a.name })));
    }
    if (a && data.sessions.some((s) => s.gateway)) {
      box.append(el("p", "usage-note sm-note sm-gw-note", t(data.sessions.every((s) => s.gateway)
        ? "These {agent} sessions were seen only through magpie's gateway: {agent}'s own files of them aren't on this computer (it may run on another one, in a container or with another config folder), so they can't be resumed here. Delete takes one off this list and moves any conversation magpie recorded of it to its trash; Usage keeps what it spent."
        : "Sessions under \"Seen through the gateway\" have no {agent} files on this computer, so they can't be resumed here. Delete takes one off this list and moves any conversation magpie recorded of it to its trash; Usage keeps what it spent.", { agent: a.name })));
    }
    // output speed is measured as the reply streams through the gateway; a
    // session file has no per-token times, so with none of the rows measured
    // the page says where the speed is and where the files' own figures are
    // (simonzyzy on X: sessions with no provider set up)
    if (!data.reads?.gateway && data.sessions.length && !data.sessions.some((s) => speedOf(s))) {
      box.append(el("p", "usage-note sm-note sm-speed-note", t("Live output speed is measured on requests that go through magpie's gateway. For agents that don't, each call's tokens and time are in Usage › Requests, read from their session files.")));
    }
    const prov = providerBar();
    if (prov) box.append(prov);
    box.append(selectBar(), el("div", "sm-tree"));
    queueMicrotask(redrawList);
    return box;
  }

  // Codex lists in its history only the sessions made with the provider it
  // uses now; ones made with another (CC Switch's "custom") are there as
  // files but hidden from it (#887). They can be moved to Codex's provider
  // here, picked in a dialog first, and the last move undone.
  const otherProvider = (s) => !s.read_only && s.provider && s.uses_provider && s.provider !== s.uses_provider;
  let lastMove = null; // { agent, moved: [{ id, from, to }] }

  function providerBar() {
    if (data.agent !== "codex") return null;
    // Codex's own threads only: its review and title threads (role
    // subagent) never show in its history, so they are no conversations
    // to move
    const hidden = data.sessions.filter((s) => otherProvider(s) && s.role !== "subagent");
    const undo = lastMove?.agent === data.agent && lastMove.moved.length ? lastMove : null;
    if (!hidden.length && !undo) return null;
    const bar = el("div", "row sm-provider");
    if (hidden.length) {
      const from = [...new Set(hidden.map((s) => s.provider))].join(", ");
      const to = hidden[0].uses_provider;
      bar.append(el("span", "sm-provider-text", t(hidden.length === 1
        ? "1 Codex session was made with another provider ({from}): Codex lists only {to}'s sessions in its history now, so it doesn't show there."
        : "{n} Codex sessions were made with another provider ({from}): Codex lists only {to}'s sessions in its history now, so they don't show there.", { n: hidden.length, from, to })));
      const go = el("button", "text sm-provider-move", t("Move to {to}…", { to }));
      go.type = "button";
      go.onclick = (e) => { e.stopPropagation(); askProvider(hidden); };
      bar.append(el("span", "grow"), go);
    } else {
      bar.append(el("span", "sm-provider-text", t(undo.moved.length === 1 ? "Moved 1 session to {to}" : "Moved {n} sessions to {to}", { n: undo.moved.length, to: undo.moved[0].to })), el("span", "grow"));
    }
    if (undo) {
      const back = el("button", "text sm-provider-undo");
      back.type = "button";
      back.append(svg(UNDO, 13, 1.4), el("span", "", t("Undo")));
      back.onclick = async (e) => {
        e.stopPropagation();
        back.disabled = true;
        const out = await moveProviders(undo.moved.map((m) => ({ id: m.id, to: m.from })));
        if (!out) { back.disabled = false; return; }
        lastMove = null;
        if (!out.refused.length) status(t(out.moved.length === 1 ? "Moved 1 session back" : "Moved {n} sessions back", { n: out.moved.length }), "ok");
        await load();
      };
      bar.append(back);
    }
    return bar;
  }

  // moveProviders posts the moves, says what was refused, and gives the
  // reply (null when the post failed)
  async function moveProviders(moves) {
    let out;
    try {
      out = await api("sessions/codex-provider", { moves });
    } catch (err) {
      status(err.message, "err");
      return null;
    }
    if (out.refused.length) {
      const first = out.refused[0], s = data.sessions.find((x) => x.id === first.id);
      const active = out.refused.filter((r) => r.active);
      // one that can't move at all says why, and what can be done instead
      const stuck = out.refused.find((r) => r.stuck), ss = stuck && data.sessions.find((x) => x.id === stuck.id);
      status(active.length ? t(active.length === 1 ? "{title} is still being written to; close it in {agent} and try again in a minute" : "{n} sessions are still being written to; close them in {agent} and try again in a minute", { title: s?.title || first.id, n: active.length, agent: "Codex" })
        : stuck ? t("{title} can't be moved: Codex keeps its history by byte and has no record of it in its database to move it by. It stays on {from}, unchanged, and Codex lists it when it uses {from} again. To clear it from here, delete it: it goes to magpie's trash and can be restored.", { title: ss?.title || stuck.id, from: stuck.from })
        : (s?.title || first.id) + ": " + first.error, "err");
    }
    return out;
  }

  // askProvider: the sessions to move, each ticked, to untick before Move
  function askProvider(list) {
    const to = list[0].uses_provider;
    const chosen = new Set(list.map((s) => s.id));
    const ed = el("div", "editor sm-ask sm-provider-ask");
    const h = el("div", "ehead");
    h.append(icon(current()?.icon || "generic"), el("b", "", t("Move sessions to {to}?", { to })));
    ed.append(h);
    const names = el("ul", "sm-ask-list sm-provider-list");
    const go = el("button", "text primary", t("Move"));
    // over a longer list: how many are picked, Select all (Deselect all
    // once all are) and Invert selection (Cyrus on Discord)
    const pick = el("div", "sm-provider-pick");
    const n = el("span", "note sm-count");
    const all = el("button", "text sm-pick-all");
    const flip = el("button", "text sm-pick-invert", t("Invert selection"));
    all.type = flip.type = "button";
    pick.append(n, el("span", "grow"), all, flip);
    if (list.length > 1) ed.append(pick);
    const boxes = [];
    const sync = () => {
      for (const [c, id] of boxes) c.checked = chosen.has(id);
      go.disabled = !chosen.size;
      n.textContent = t("{n} selected", { n: chosen.size });
      all.textContent = t(chosen.size === list.length ? "Deselect all" : "Select all");
    };
    all.onclick = (e) => { e.stopPropagation(); const on = chosen.size < list.length; for (const s of list) on ? chosen.add(s.id) : chosen.delete(s.id); sync(); };
    flip.onclick = (e) => { e.stopPropagation(); for (const s of list) chosen.has(s.id) ? chosen.delete(s.id) : chosen.add(s.id); sync(); };
    for (const s of list) {
      const li = el("li");
      const lab = el("label");
      const c = el("input", "sm-check");
      c.type = "checkbox";
      c.onchange = () => { c.checked ? chosen.add(s.id) : chosen.delete(s.id); sync(); };
      boxes.push([c, s.id]);
      lab.append(c, el("span", "name", s.title || s.id), el("span", "sm-prov", s.provider), el("span", "note", ago(s.last)));
      li.append(lab);
      names.append(li);
    }
    sync();
    ed.append(names);
    ed.append(el("p", "lib-confirm", t("Only the provider each one names is changed, in its files and in Codex's database: its messages, id, title and archive stay as they are. A copy of its files is kept in magpie's trash folder first, and Undo moves them back. A session written to in the last minute is left alone.")));
    const bar = el("div", "bar");
    go.type = "button";
    go.onclick = async (e) => {
      e.stopPropagation();
      go.disabled = true;
      go.classList.add("busy");
      const out = await moveProviders([...chosen].map((id) => ({ id, to })));
      if (!out) { go.disabled = false; go.classList.remove("busy"); return; }
      closeConfirmAsk();
      lastMove = { agent: data.agent, moved: out.moved };
      if (!out.refused.length) status(t(out.moved.length === 1 ? "Moved 1 session to {to}" : "Moved {n} sessions to {to}", { n: out.moved.length, to }), "ok");
      await load();
    };
    const cancel = el("button", "text", t("Cancel"));
    cancel.type = "button";
    cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
    bar.append(el("span", "grow"), cancel, go);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    cancel.focus({ preventScroll: true });
  }

  // the bar over the tree while picking: pick every session shown, and
  // delete those picked
  function selectBar() {
    const bar = el("div", "row-head sm-bar");
    const a = current();
    if (!a?.deletable || !selecting) { bar.hidden = true; return bar; }
    const list = shown().filter((s) => s.deletable);
    const all = el("input", "sm-check");
    all.type = "checkbox";
    all.checked = list.length > 0 && list.every((s) => picked.has(s.id));
    all.indeterminate = !all.checked && list.some((s) => picked.has(s.id));
    all.setAttribute("aria-label", t("Select every session shown"));
    all.onchange = () => {
      for (const s of list) all.checked ? picked.add(s.id) : picked.delete(s.id);
      redrawList();
    };
    // conversations, as the folders and the agent count them (convs)
    const ones = convs(list).length, chosen = picked.size && convs((data.sessions || []).filter((s) => picked.has(s.id))).length;
    const n = el("span", "note sm-count", picked.size ? t("{n} selected", { n: chosen || picked.size }) : t(ones === 1 ? "{n} session" : "{n} sessions", { n: ones }));
    const del = el("button", "text danger sm-delete");
    del.type = "button";
    del.disabled = !picked.size;
    del.append(svg(TRASH, 13, 1.4), el("span", "", t("Delete")));
    del.onclick = () => askDelete([...picked], wholeFolder([...picked]));
    bar.append(all, n, el("span", "grow"), smallPick(list), labelButton((data.sessions || []).filter((s) => picked.has(s.id)), t("Labels"), "right"), del);
    return bar;
  }

  // labelButton opens the labels in use, those every one of list is under
  // ticked: a tick puts the label on them all, and a name typed that is no
  // label yet makes one. What was ticked is set when the menu closes.
  function labelButton(list, words, side) {
    const b = el("button", "text sm-label-add");
    b.type = "button";
    b.disabled = !list.length;
    menuOpener(b);
    b.append(el("span", "", words), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      const all = data.labels || [];
      const on = all.map((l) => l.name).filter((l) => list.every((s) => s.labels?.includes(l)));
      openProtoMenu(b, all.map((l) => ({ v: l.name, name: l.name, literalName: true, note: t(l.n === 1 ? "{n} session" : "{n} sessions", { n: l.n }) })), on, (now) => {
        setLabels(list, [...now.filter((l) => !on.includes(l)).map((l) => [l, true]), ...on.filter((l) => !now.includes(l)).map((l) => [l, false])]);
      }, "Labels", "sess-menu sm-label-menu", side, false, "Find or add a label");
      const box = protoMenu.box, q = box.querySelector(".sc-q");
      const make = el("button", "pm-item"), said = el("span", "pm-words"), name = el("span", "pm-name");
      make.type = "button";
      make.hidden = true;
      make.setAttribute("role", "menuitem");
      said.append(name);
      make.append(el("span", "pm-tick"), said);
      box.append(make);
      q.maxLength = 40;
      const typed = () => q.value.trim().replace(/\s+/g, " ");
      q.addEventListener("input", () => {
        const v = typed();
        make.hidden = !v || all.some((l) => l.name.toLowerCase() === v.toLowerCase());
        name.textContent = t("New label “{name}”", { name: v });
      });
      make.onclick = (e) => { e.stopPropagation(); const v = typed(); closeProtoMenu(); setLabels(list, [[v, true]]); };
      // Enter in the field takes the first label left, or makes the one typed
      q.addEventListener("keydown", (e) => {
        if (e.key !== "Enter" || e.isComposing || make.hidden || box.querySelector(".pm-item[role=menuitemcheckbox]:not([hidden])")) return;
        e.preventDefault();
        make.click();
      });
    };
    return b;
  }
  // setLabels puts labels on every session of list or takes them off:
  // changes is [label, on] each
  async function setLabels(list, changes) {
    const sessions = list.map((s) => ({ agent: s.agent, id: s.id, keys: s.keys }));
    try {
      for (const [label, on] of changes) {
        const r = await api("sessions/labels", { sessions, label, on });
        const ids = new Set(list.map(keyOfSess));
        for (const s of data.sessions || []) if (ids.has(keyOfSess(s))) {
          const rest = (s.labels || []).filter((l) => l !== r.label);
          s.labels = on ? [...rest, r.label].sort() : rest;
        }
        data.labels = r.labels;
      }
    } catch (e) { status(e.message, "err"); }
    if (view === "sessions" && !trashOn) redrawList();
  }

  // smallPick picks, of the sessions shown, every one that used fewer
  // tokens than a size chosen from its menu, counted as each row shows
  // them (yansheng1003 on X: 删除低于10k/20k的会话). One written to in the
  // last minute, or streaming now, is not picked: its agent may be running
  // it (and the delete would leave it anyway).
  function smallPick(list) {
    const b = el("button", "text sm-small");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.append(el("span", "", t("By tokens")), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      const opts = SMALL.map((n) => {
        const k = smallOf(list, n).length;
        return { v: String(n), name: t("{n} tokens", { n: small(n) }), note: t(k === 1 ? "{n} session" : "{n} sessions", { n: k }), literalName: true };
      });
      openProtoMenu(b, opts, "", (v) => {
        const n = +v;
        picked.clear();
        for (const s of smallOf(list, n)) picked.add(s.id);
        smallPicked = { n, ids: new Set(picked) };
        redrawList();
        page.querySelector(".sm-bar .sm-small")?.focus({ preventScroll: true });
      }, "Select sessions under", "sm-small-menu", "right");
    };
    return b;
  }

  // wholeFolder: the folder (a cwd, "" for none) when ids are every
  // session of that one folder, so the dialog names it
  function wholeFolder(ids) {
    const all = data?.sessions || [];
    const set = new Set(ids);
    const cwds = new Set(all.filter((s) => set.has(s.id)).map((s) => groupOf(s)));
    if (cwds.size !== 1) return undefined;
    const [cwd] = cwds;
    return all.filter((s) => groupOf(s) === cwd).every((s) => set.has(s.id)) ? cwd : undefined;
  }

  // convs is the conversations among list: a subagent that is a session of
  // its own (Codex's threads), drawn under the one over it, is part of that
  // one when it is in list too, as a Claude Code subagent is part of its
  // session and as the agent's count has it (shangyuan0818 on X: a
  // conversation with 86 subagents counted 87). A chain that loops, or is
  // deeper than is drawn, is on top as nest() leaves it.
  function convs(list) {
    const byKey = new Map(list.map((s) => [keyOfSess(s), s]));
    return list.filter((s) => {
      const seen = new Set([s]);
      let p = s;
      while (p.role === "subagent" && p.parent_session) {
        const up = byKey.get(overKey(p));
        if (!up || up === p) break;
        if (seen.has(up) || seen.size > MAX_DEPTH) return true;
        seen.add(up);
        p = up;
      }
      return p === s;
    });
  }

  function redrawList() {
    const tree = page.querySelector(".sm-tree");
    if (!tree || !data) return;
    const bar = page.querySelector(".sm-bar");
    if (bar) bar.replaceWith(selectBar());
    const list = shown();
    // the project of the latest session is open the first time an agent is
    // shown
    if (openedFor !== data.agent) {
      openedFor = data.agent;
      opened.clear();
      inSight.clear();
      drawnIn.clear();
      const first = !everyone() && (list.find((s) => !scratch(groupOf(s)) && groupOf(s) !== DRAFTS) || list[0]);
      if (first) { opened.add(groupOf(first)); openTo.add(groupOf(first)); }
    }
    nest(list);
    // a session shown under another stays in sight: its folder and every
    // session it is under are unfolded
    for (const k of [detail, focus?.agent === data.agent ? focus.agent + "/" + focus.id : ""]) {
      if (!k || !rootOf.has(k)) continue;
      const byKey = new Map(list.map((s) => [keyOfSess(s), s]));
      for (let p = byKey.get(overKey(byKey.get(k))), n = 0; p && n < MAX_DEPTH; p = byKey.get(overKey(p)), n++) subsOpen.add(keyOfSess(p));
    }
    const groups = new Map();
    for (const s of list) {
      if (rootOf.has(keyOfSess(s))) continue;
      const k = everyone() ? ALL : groupOf(s);
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(s);
    }
    tree.replaceChildren();
    folderBoxes.clear();
    folderFolds.clear();
    const note = searchNote();
    if (note) tree.append(note);
    const others = elseBox();
    if (!list.length) {
      if (!search()?.busy) tree.append(el("div", "empty-state", query ? t("No session matches.") : t("No sessions yet")));
      if (others) tree.append(others);
      return;
    }
    const q = query.trim();
    // the projects in one list, the folders apps and the system made
    // folded under them, and the folders agents made one session each
    // (DRAFTS) after the projects: they are no projects, but the reader
    // looks for the sessions in them, so not folded away either
    const all = [...groups].filter(([k]) => !scratch(k) && k !== DRAFTS && k !== CHATS);
    const rest = [...groups].filter(([k]) => scratch(k));
    if (everyone()) return void tree.append(everyList(groups.get(ALL)), ...olderMore());
    const temp = groups.get(DRAFTS);
    const chats = groups.get(CHATS);
    const rowsOf = flat ? folderFlat : folderTree;
    const tops = rowsOf(all), restTops = rowsOf(rest);
    if (flat) inSight.clear();
    else if (!q) [...tops, ...restTops].forEach(keepInSight);
    openTo.clear();
    if (chats) {
      const box = el("div", "list sm-folders");
      box.append(folder(leafOf(CHATS, chats, 0), q));
      tree.append(box);
    }
    if (all.length || temp) {
      const box = el("div", "list sm-folders");
      if (all.length) folderList(box, tops, FOLDERS, q);
      if (temp) box.append(folder(leafOf(DRAFTS, temp, 0), q));
      tree.append(box);
    }
    if (rest.length) tree.append(othersBox(rest, restTops, q));
    if (others) tree.append(others);
    tree.append(...olderMore());
    if (!flat && !q) {
      inSight.clear();
      for (const k of folderFolds.keys()) inSight.add(keyOf(k));
    }
    toFocus();
  }

  // olderMore is the button, at the list's end, for sessions the server has
  // yet to give
  function olderMore() {
    if (!data.more) return [];
    const b = el("button", "text sess-page-more sm-older", t("Show older sessions"));
    b.type = "button";
    b.disabled = olderBusy;
    b.onclick = (e) => { e.stopPropagation(); older(); };
    return [b];
  }

  // everyList is every agent's sessions, newest first, a page at a time as a
  // folder's are: each row says whose it is and its folder
  function everyList(items) {
    const g = el("div", "list sm-group sm-every");
    const n = drawnTo(ALL, items);
    for (const s of items.slice(0, n)) g.append(item(s));
    if (n < items.length) g.append(moreRow(ALL, items, n));
    return g;
  }

  // drawnTo is how many of a list's sessions are drawn: a page, or as many
  // as were drawn before, and down to the session opened to its details
  // (from the Usage page's list, #752)
  function drawnTo(key, items) {
    const top = rootOf.get(detail) || detail;
    const at = detail ? items.findIndex((s) => keyOfSess(s) === top) : -1;
    return Math.min(items.length, Math.max(drawnIn.get(key) || SM_PAGE, at + 1));
  }

  // folderList draws into box a page of folders (folderTree's rows, or a
  // folder's subfolders), or as many as were drawn before, and down to the
  // folder of the session opened to its details
  function folderList(box, rows, key, q) {
    const top = rootOf.get(detail) || detail;
    const at = detail ? rows.findIndex((f) => f.members.some((s) => keyOfSess(s) === top)) : -1;
    const n = Math.min(rows.length, Math.max(drawnIn.get(key) || SM_PAGE, at + 1));
    for (const f of rows.slice(0, n)) box.append(folder(f, q));
    if (n < rows.length) box.append(moreFolders(rows, n, q, key));
    return box;
  }

  // A folder that shares its path with others is drawn under the folder
  // they share (shangyuan0818 on Discord: X/Y/1, X/Y/2 and X/Z/3 were
  // rows Y and Z at the top, as far apart as two projects). folderTree
  // makes the rows of [cwd, sessions] (newest first) as a tree of the
  // folders in their paths:
  // - a folder that holds sessions, or more than one folder that does, is
  //   a row; opened, its subfolders come first, then its own sessions;
  // - a chain of folders with nothing of their own between is one row,
  //   named by the chain under its folder (lib/core), so no click opens
  //   a folder of one folder;
  // - the disk's root, a drive, the home folder and the folders over it
  //   (and any /home/<name> or /Users/<name>, on a drive, in WSL's /mnt or
  //   behind \\wsl$\<distro>) are never a row over others,
  //   as every project is under one of them: their folders stand at the
  //   top, and the sessions run in them have a row of their own, as before;
  // - a list that would be one row with nothing of its own is its rows.
  // A row counts every session under it, newest first among its sisters;
  // a path is compared as Windows does a drive's (either slash, any case).
  // Each row is { key, path, items, kids, members, up, depth }: key is
  // what opened keeps (a cwd for a folder that holds sessions, else its
  // path), items its own sessions, members every session under it.
  const keyOf = (p) => {
    const k = p.replace(/\\/g, "/").replace(/\/+$/, "") || "/";
    return /^([a-z]:|\/\/)/i.test(k) ? k.toLowerCase() : k;
  };
  const frameOf = (k, home) => k === "/" || /^\/\/[^/]*(?:\/[^/]+)?$/.test(k) || /^[a-z]:\/?$/i.test(k)
    || (!!home && (home === k || home.startsWith(k + "/")))
    || /^(?:[a-z]:|\/mnt\/[a-z]|\/\/[^/]+\/[^/]+)?\/(?:users|home)(?:\/[^/]+)?$/i.test(k) || /^\/mnt(?:\/[a-z])?$/i.test(k) || k === "/root";
  // Sessions loaded later can put a new folder over those on screen (~/code
  // over ~/code/a and ~/code/b, once one is elsewhere). It comes unfolded:
  // shut, what the reader was looking at would be gone. A folder that was
  // there already is left as the reader has it.
  function keepInSight(f) {
    if (inSight.has(keyOf(f.key)))
      for (let u = f.up; u; u = u.up) if (!inSight.has(keyOf(u.key))) opened.add(u.key);
    f.kids.forEach(keepInSight);
  }
  function leafOf(cwd, items, order) {
    return { key: cwd, path: cwd, items, kids: [], members: items, order, up: null, depth: 0 };
  }
  function folderTree(entries) {
    const home = data?.home ? keyOf(data.home) : "";
    const root = { kids: new Map() };
    const loose = [];
    entries.forEach(([cwd, items], order) => {
      if (!cwd || cwd === GW || cwd === DRAFTS) return loose.push(leafOf(cwd, items, order));
      // each folder in the path, by its key, written as this cwd writes it
      const lead = /^[\\/]+/.exec(cwd)?.[0] || "";
      const steps = lead ? [lead] : [];
      for (const m of cwd.matchAll(/[^\\/]+/g)) steps.push(cwd.slice(0, m.index + m[0].length));
      let n = root;
      for (const path of steps) {
        const key = keyOf(path);
        let k = n.kids.get(key);
        if (!k) n.kids.set(key, k = { key, path, kids: new Map(), items: [], order });
        n = k;
      }
      n.own ??= order;
      // a cwd written two ways (c: and C:, a slash at the end) is one folder
      if (n.items.length) n.mixed = true;
      n.cwd ??= cwd;
      n.items.push(...items);
    });
    const rank = new Map(entries.flatMap(([, items]) => items).map((s, i) => [s, i]));
    const byOrder = (a, b) => a.order - b.order;
    const row = (n, kids) => {
      if (n.mixed) n.items.sort((a, b) => rank.get(a) - rank.get(b));
      // a row stands where its newest session does
      const order = Math.min(n.items.length ? n.own : Infinity, ...kids.map((k) => k.order));
      const f = { key: n.cwd ?? n.path, path: n.cwd ?? n.path, items: n.items, kids: kids.sort(byOrder), order, up: null, depth: 0 };
      f.members = [...kids.flatMap((k) => k.members), ...n.items].sort((a, b) => rank.get(a) - rank.get(b));
      for (const k of kids) k.up = f;
      return f;
    };
    const rowsOf = (n) => {
      const kids = () => [...n.kids.values()].flatMap(rowsOf);
      if (frameOf(n.key, home)) return [...(n.items.length ? [row(n, [])] : []), ...kids()];
      while (!n.items.length && n.kids.size === 1) n = n.kids.values().next().value;
      return [row(n, kids())];
    };
    let tops = [...[...root.kids.values()].flatMap(rowsOf), ...loose].sort(byOrder);
    if (tops.length === 1 && !tops[0].items.length && tops[0].kids.length) tops = tops[0].kids;
    const place = (f, up, depth) => {
      f.up = up;
      f.depth = depth;
      // a folder to open down to opens every folder over it
      if (f.items.some((s) => openTo.has(groupOf(s))) || openTo.has(f.key)) for (let u = f; u; u = u.up) opened.add(u.key);
      for (const k of f.kids) place(k, f, depth + 1);
    };
    for (const f of tops) place(f, null, 0);
    return tops;
  }

  // folderFlat makes the rows of [cwd, sessions] (newest first) as a flat
  // list: a row for each folder that holds sessions, with its own alone. Of
  // those of one name, each is named by as much of its path's end as tells
  // it from the others (web/api and app/api): name, and where the rest of
  // the path, the home folder as ~.
  function folderFlat(entries) {
    const rows = new Map();
    entries.forEach(([cwd, items], order) => {
      // a cwd written two ways is one folder, as in the tree
      const key = !cwd || cwd === GW ? cwd : keyOf(cwd), f = rows.get(key);
      if (!f) return rows.set(key, leafOf(cwd, [...items], order));
      f.items.push(...items);
      f.items.sort((a, b) => Date.parse(b.last) - Date.parse(a.last));
    });
    const home = data?.home ? keyOf(data.home) : "";
    const ends = [];
    for (const [key, f] of rows) {
      if (f.items.some((s) => openTo.has(groupOf(s))) || openTo.has(f.key)) opened.add(f.key);
      if (!key || key === GW) continue;
      const mine = home && (key + "/").startsWith(home + "/");
      const said = f.path.replace(/[\\/]+$/, "") || f.path;
      ends.push({ f, n: 1, said: mine ? "~" + said.slice(home.length) : said, parts: (mine ? "~" + key.slice(home.length) : key).split("/").filter(Boolean) });
    }
    for (let again = true; again;) {
      again = false;
      const same = new Map();
      for (const e of ends) {
        const end = e.parts.slice(-e.n).join("/");
        same.set(end, [...(same.get(end) || []), e]);
      }
      for (const es of same.values()) if (es.length > 1) for (const e of es) if (e.n <= e.parts.length) { e.n++; again = true; }
    }
    for (const { f, n, said } of ends) if (n > 1) {
      const from = [...said.matchAll(/[^\\/]+/g)].at(-n)?.index || 0;
      f.name = said.slice(from);
      f.where = said.slice(0, from).replace(/(.)[\\/]+$/, "$1");
    }
    return [...rows.values()];
  }

  // othersBox is the fold of the folders apps and the system made: shut
  // until the reader opens it, a search finds something in it, or the
  // session opened to its details is in it
  function othersBox(rest, rows, q) {
    const box = el("div", "list sm-others");
    const top = rootOf.get(detail) || detail;
    const open = othersOpen || !!q || (!!detail && rest.some(([, items]) => items.some((s) => keyOfSess(s) === top)));
    const r = el("div", "row sm-others-row");
    const fold = el("button", "fold sm-others-fold");
    fold.type = "button";
    fold.setAttribute("aria-expanded", String(open));
    const words = el("span", "sm-fwords");
    words.append(el("span", "name", t("Other folders")), el("span", "sm-latest", t("Temporary folders, the disk's root and apps' hidden folders")));
    fold.append(svg(CHEV_R, 10, 1.6), words);
    fold.onclick = () => { othersOpen = !open; redrawList(); };
    r.append(fold, el("span", "note", t(rest.length === 1 ? "{n} folder" : "{n} folders", { n: rest.length })), folderSlot());
    box.append(r);
    if (open) folderList(box, rows, OTHERS, q);
    return box;
  }

  // nest finds the sessions shown that are under another one shown: a
  // Codex thread, or a Claude branch, whose parent_session is, by a chain
  // with no loop in it
  function nest(list) {
    const byKey = new Map(list.map((s) => [keyOfSess(s), s]));
    kidsOf = new Map();
    rootOf = new Map();
    for (const s of list) {
      let p = byKey.get(overKey(s)), root = null;
      const seen = new Set([s]);
      while (p && !seen.has(p) && seen.size <= MAX_DEPTH) {
        seen.add(p);
        root = p;
        p = byKey.get(overKey(p));
      }
      // a loop, or a chain deeper than is drawn, leaves it on top
      if (!root || p) continue;
      rootOf.set(keyOfSess(s), keyOfSess(root));
      const kids = kidsOf.get(overKey(s)) || [];
      kids.push(s);
      kidsOf.set(overKey(s), kids);
    }
    for (const kids of kidsOf.values()) kids.sort((a, b) => (a.start || a.last || "").localeCompare(b.start || b.last || ""));
  }

  // moreFolders adds the next page of folders above itself, as moreRow does
  // a folder's sessions
  function moreFolders(all, n, q, key) {
    drawnIn.set(key, n);
    const b = el("button", "text sess-page-more sm-more-folders");
    b.type = "button";
    b.dataset.unrolls = ""; // it goes down with the folders it opens
    const label = () => t("Show {n} more folders", { n: Math.min(SM_PAGE, all.length - n) });
    b.textContent = label();
    b.onclick = (e) => {
      e.stopPropagation();
      const next = Math.min(all.length, n + SM_PAGE);
      b.before(...all.slice(n, next).map((f) => folder(f, q)));
      n = next;
      drawnIn.set(key, n);
      if (n >= all.length) b.remove();
      else b.textContent = label();
    };
    return b;
  }

  // A folder's row (one of folderTree's or folderFlat's): its name and where
  // it is, the latest session's title under them, and when that was and how
  // many there are on the right. What can be done to the whole folder is in
  // its ⋯ menu, shown on hover. Opened, its subfolders come first, set in
  // under it and named from it, then its own sessions.
  function folder(f, q) {
    const cwd = f.key, items = f.items;
    const open = !!q || opened.has(cwd);
    const g = el("div", "sm-group");
    if (f.depth) g.style.setProperty("--fd", String(f.depth));
    const r = el("div", "row sm-folder");
    const name = f.name || (f.up ? f.path.slice(f.up.path.replace(/[\\/]+$/, "").length).replace(/^[\\/]+|[\\/]+$/g, "") : groupName(cwd));
    // the sessions under those on top are the folder's too, and those in
    // its subfolders
    const members = [];
    const under = (s, n) => { members.push(s); if (n < MAX_DEPTH) for (const k of kidsOf.get(keyOfSess(s)) || []) under(k, n + 1); };
    for (const s of f.members) under(s, 0);
    const writable = members.filter((s) => s.deletable);
    // the folder's box picks every session of it shown, folded or not,
    // for the bar's Delete; the bar still counts sessions (#527)
    if (selecting && current()?.deletable && writable.length) {
      const c = el("input", "sm-check sm-folder-check");
      c.type = "checkbox";
      // a session's own box ticked or not shows here at once
      c.sync = () => {
        c.checked = writable.every((s) => picked.has(s.id));
        c.indeterminate = !c.checked && writable.some((s) => picked.has(s.id));
      };
      c.sync();
      folderBoxes.set(cwd, c);
      c.setAttribute("aria-label", t("Select every session in {folder}", { folder: name }));
      c.onclick = (e) => e.stopPropagation();
      c.onchange = () => {
        for (const s of writable) c.checked ? picked.add(s.id) : picked.delete(s.id);
        redrawList();
      };
      r.append(c);
    }
    const fold = el("button", "fold");
    fold.type = "button";
    fold.setAttribute("aria-expanded", String(open));
    const path = cwd === GW || cwd === DRAFTS || cwd === CHATS ? "" : f.path;
    const line = el("span", "sm-fline");
    line.append(el("span", "name", name));
    // a subfolder is where its row is: under its folder
    const where = f.where ?? (path && !f.up ? whereOf(path) : "");
    if (where) line.append(el("span", "sub sm-path", where));
    const words = el("span", "sm-fwords");
    words.append(line);
    const latest = members.reduce((x, s) => (s.last || "") > (x.last || "") ? s : x, members[0]);
    if (latest) words.append(el("span", "sm-latest", latest.title || t("(no prompt)")));
    fold.append(svg(CHEV_R, 10, 1.6), words);
    folderFolds.set(cwd, fold);
    fold.onclick = () => {
      if (opened.has(cwd)) opened.delete(cwd); else opened.add(cwd);
      // the list is drawn anew: the keys stay on this folder
      const keys = document.activeElement === fold;
      redrawList();
      if (keys) folderFolds.get(cwd)?.focus({ preventScroll: true });
    };
    const when = el("span", "sm-when");
    if (latest?.last) when.append(el("span", "sm-ago", ago(latest.last)));
    // conversations: a subagent's thread is part of the one it is under
    const ones = convs(members).length;
    when.append(el("span", "note", t(ones === 1 ? "{n} session" : "{n} sessions", { n: ones })));
    r.append(fold, when);
    const acts = [];
    const allInFolder = (data.sessions || []).filter((s) => groupOf(s) === cwd);
    if (data.agent === "claude" && path && items.length && allInFolder.every((s) => !s.read_only && !s.gateway)
      && new Set(allInFolder.map((s) => s.wsl || "")).size === 1) {
      acts.push({ name: "Relocate project", icon: MOVE, run: () => askRelocate(cwd, allInFolder[0].wsl || "") });
    }
    if (current()?.deletable && writable.length) {
      acts.push({ name: "Delete all sessions", icon: TRASH, sep: acts.length > 0, run: () => askDelete(writable.map((s) => s.id), wholeFolder(writable.map((s) => s.id))) });
    }
    if (acts.length) {
      const more = el("button", "copy sm-folder-more");
      more.type = "button";
      more.title = t("More");
      more.setAttribute("aria-label", t("More"));
      more.setAttribute("aria-haspopup", "menu");
      more.append(svg(DOTS, 14, 2));
      more.onclick = (e) => {
        e.stopPropagation();
        if (more.classList.contains("open")) return closeAgentMenu();
        openRowMenu(more, acts);
      };
      r.append(more);
      r.oncontextmenu = (e) => { e.preventDefault(); openRowMenu(more, acts, { x: e.clientX, y: e.clientY }); };
    } else r.append(folderSlot());

    r.title = path;
    g.append(r);
    if (open) {
      if (f.kids.length) folderList(g, f.kids, "\x00in" + cwd, q);
      const n = drawnTo(cwd, items);
      for (const s of items.slice(0, n)) g.append(item(s));
      if (n < items.length) g.append(moreRow(cwd, items, n));
    }
    return g;
  }

  // moreRow adds the folder's next page of sessions above itself, leaving
  // the rows drawn as they are, so what the reader looks at doesn't move
  function moreRow(cwd, items, n) {
    drawnIn.set(cwd, n);
    const b = el("button", "text sess-page-more sm-more");
    b.type = "button";
    b.dataset.unrolls = ""; // it goes down with the rows it opens
    const label = () => t("Show {n} more", { n: Math.min(SM_PAGE, items.length - n) });
    b.textContent = label();
    b.onclick = (e) => {
      e.stopPropagation();
      const next = Math.min(items.length, n + SM_PAGE);
      b.before(...items.slice(n, next).map((s) => item(s)));
      n = next;
      drawnIn.set(cwd, n);
      if (n >= items.length) b.remove();
      else b.textContent = label();
    };
    return b;
  }

  // lanes says which of a row's controls some session of the list has, so
  // a row without one keeps its room and every row's columns line up
  const laneOf = new WeakMap();
  function lanes() {
    const list = data?.sessions || [];
    let l = laneOf.get(list);
    if (!l) {
      const resume = list.some((s) => s.resume);
      l = { resume, term: resume && !!data.terminal, carry: list.some((s) => s.carry?.length), del: list.some((s) => agentFor(s)?.deletable) };
      laneOf.set(list, l);
    }
    return l;
  }
  // slot is a control's room, unseen and out of reach
  function slot(tag, cls, text) {
    const b = el(tag, "sm-slot " + cls, text);
    b.setAttribute("aria-hidden", "true");
    b.inert = true;
    b.tabIndex = -1;
    return b;
  }
  const folderSlot = () => slot("span", "copy sm-folder-slot");
  // undeletableText is why a session magpie lists can't be deleted
  function undeletableText(s, a) {
    if (s.undeletable === "cursor-editor") return t("Cursor's editor keeps this chat in its own database, which it holds open while it runs: delete it in Cursor.");
    return t("This {agent} session is read only, so magpie can't delete it.", { agent: a.name });
  }

  function item(s, depth = 0) {
    const a = agentFor(s), key = keyOfSess(s);
    const wrap = el("div", "sess-item sm-item" + (detail === key ? " open" : ""));
    wrap.dataset.depth = String(depth);
    const r = el("div", "row sess sm-sess");
    r.dataset.id = s.id;
    r.dataset.agent = s.agent;
    if (selecting && a?.deletable && s.deletable) {
      const c = el("input", "sm-check");
      c.type = "checkbox";
      c.checked = picked.has(s.id);
      c.setAttribute("aria-label", t("Select"));
      c.onclick = (e) => e.stopPropagation();
      c.onchange = () => { c.checked ? picked.add(s.id) : picked.delete(s.id); const bar = page.querySelector(".sm-bar"); if (bar) bar.replaceWith(selectBar()); for (const b of folderBoxes.values()) b.sync(); };
      r.append(c);
    }
    // among every agent's, a row says whose it is, and its folder; one under
    // another is its agent's too
    const every = everyone() && !depth;
    if (every) {
      const whose = el("span", "sm-whose");
      whose.title = a.name;
      whose.setAttribute("role", "img");
      whose.setAttribute("aria-label", a.name);
      whose.append(icon(a.icon));
      r.append(whose);
    }
    const who = el("div", "who");
    who.append(el("div", "name", s.title || t("(no prompt)")));
    const sub = el("div", "sub", [ago(s.last), every && groupOf(s) ? groupName(groupOf(s)) : "", sessModelsText(s), s.messages ? t(s.messages === 1 ? "{n} message" : "{n} messages", { n: s.messages }) : "",
      // a gateway session's size is the conversation magpie recorded of it,
      // and none is said when it recorded none; its title is its id already
      s.gateway ? (s.size ? t("{size} recorded", { size: fmtBytes(s.size) }) : "") : fmtBytes(s.size),
      s.title === s.id ? "" : s.id.slice(0, 8)].filter(Boolean).join(" · "));
    if (s.via?.length) sub.title = s.via.map(viaText).join("\n");
    if (s.wsl) sub.prepend(wslBadge(s), " ");
    if (otherProvider(s)) {
      const p = el("span", "sm-prov", s.provider);
      p.title = t("Made with {from}: Codex's history lists only {to}'s sessions now", { from: s.provider, to: s.uses_provider });
      sub.prepend(p, " ");
    }
    for (const l of [...(s.labels || [])].reverse()) sub.prepend(el("span", "sm-label", l), " ");
    who.append(sub);
    // a draft session's folder is a name its agent made: the row says
    // nothing of it otherwise (the group of them is one)
    if (every || zcodeDraft(s) || buddyChat(s)) r.title = s.cwd || "";
    const hit = hitOf(s);
    if (hit) who.append(hitLine(hit, s.transcript ? s : null));
    // what it spent, as the Usage page's list shows it
    r.append(who, ...sessSpent(s));
    r.append(speedCell(s));
    const lane = lanes();
    if (s.resume) {
      const res = el("button", "sess-resume", t("Resume"));
      res.type = "button";
      // as wide whichever it says
      res.dataset.wide = t("Resume");
      res.dataset.wide2 = t("Copied");

      res.title = t("Copy the command that resumes it: {cmd}", { cmd: s.resume });
      res.onclick = async (e) => {
        e.stopPropagation();
        await copy(s.resume, t("Resume command"));
        res.textContent = t("Copied");
        res.classList.add("done");
        clearTimeout(res.copiedT);
        res.copiedT = setTimeout(() => { res.textContent = t("Resume"); res.classList.remove("done"); }, 1400);
      };
      r.append(res);
      if (lane.term) {
        const term = el("button", "copy sess-term");
        term.type = "button";
        term.title = t("Open in session terminal");
        term.append(svg(TERM, 13, 1.6));
        term.onclick = (e) => {
          e.stopPropagation();
          api("sessions/terminal", { agent: s.agent, id: s.id }).then(() => status(t("Opening in session terminal"), "ok"), (err) => status(err.message, "err"));
        };
        r.append(term);
      }
    } else if (lane.resume) {
      const res = slot("button", "sm-slot-resume", t("Resume"));
      res.dataset.wide = t("Resume");
      res.dataset.wide2 = t("Copied");
      r.append(res);
      if (lane.term) r.append(slot("span", "copy sm-slot-icon"));
    }
    if (s.carry?.length) r.append(carryPick(s));
    else if (lane.carry) {
      const b = slot("button", "sess-pick sm-slot-carry");
      b.append(el("span", "", t("Continue in")), svg(CHEV, 11, 1.6));
      r.append(b);
    }
    // every session of an agent magpie deletes from has a delete; one it
    // can't delete says why on it (ysm119 on Discord: some Cursor rows had
    // none, and every column after it moved)
    if (a?.deletable) {
      const del = el("button", "copy sm-del");
      del.type = "button";
      const why = s.deletable ? "" : undeletableText(s, a);
      del.title = why || t("Delete");
      del.setAttribute("aria-label", why ? t("Delete") + ": " + why : t("Delete"));
      del.append(svg(TRASH, 13, 1.4));
      if (why) {
        del.classList.add("off");
        del.setAttribute("aria-disabled", "true");
        del.onclick = (e) => { e.stopPropagation(); status(why, "err"); };
      } else del.onclick = (e) => { e.stopPropagation(); askDelete([s.id], undefined, a); };
      r.append(del);
    } else if (lane.del) r.append(slot("span", "copy sm-slot-icon"));
    // only the session opened and the one closed are drawn again
    r.onclick = () => {
      if (window.getSelection()?.toString()) return;
      const was = detail;
      detail = detail === key ? "" : key;
      if (was && was !== key) {
        const prev = data.sessions.find((x) => keyOfSess(x) === was);
        const old = prev && page.querySelector(`.row.sm-sess[data-agent="${CSS.escape(prev.agent)}"][data-id="${CSS.escape(prev.id)}"]`)?.closest(".sm-item");
        if (old && prev) old.replaceWith(item(prev, +old.dataset.depth || 0));
      }
      wrap.replaceWith(item(s, depth));
    };
    wrap.append(r);
    if (detail === key) wrap.append(details(s));
    const kids = depth < MAX_DEPTH ? kidsOf.get(key) || [] : [];
    if (kids.length || s.subagents?.length) wrap.append(subagentsBox(s, kids, depth));
    return wrap;
  }

  // subagentsBox is the fold under a session with its subagents: those
  // its agent started inside it, each opened to its conversation, and the
  // Codex threads it started, drawn as sessions; and the Claude sessions
  // forked from it that went on (role "branch"), named apart
  function subagentsBox(s, kids, depth) {
    const box = el("div", "sm-subs");
    const k = s.agent + "/" + s.id;
    const subs = subTree(s.subagents || []);
    const branches = kids.filter((c) => c.role === "branch").length;
    const n = kids.length + subs.length - branches;
    const words = [];
    if (branches) words.push(t(branches === 1 ? "{n} branch" : "{n} branches", { n: branches }));
    if (n || !branches) words.push(t(n === 1 ? "{n} subagent" : "{n} subagents", { n }));
    const draw = () => {
      const open = subsOpen.has(k) || (!!query.trim() && kids.length > 0);
      const fold = el("button", "fold sm-subs-fold");
      fold.type = "button";
      fold.setAttribute("aria-expanded", String(open));
      fold.append(el("span", "", words.join(" · ")), svg(CHEV_R, 10, 1.6));
      fold.onclick = (e) => {
        e.stopPropagation();
        if (subsOpen.has(k)) subsOpen.delete(k); else subsOpen.add(k);
        draw();
      };
      const out = [fold];
      if (open) {
        const list = el("div", "sm-subs-list");
        for (const c of kids) list.append(item(c, depth + 1));
        for (const [sa, d] of subs) list.append(subRow(s, sa, d));
        out.push(list);
      }
      box.replaceChildren(...out);
    };
    box.style.setProperty("--sub-depth", String(depth));
    draw();
    return box;
  }

  // subTree orders a session's subagents as they started one another,
  // each with how deep it is under the session
  function subTree(subs) {
    const ids = new Set(subs.map((sa) => sa.id));
    const under = new Map();
    for (const sa of subs) {
      const p = sa.parent && ids.has(sa.parent) && sa.parent !== sa.id ? sa.parent : "";
      if (!under.has(p)) under.set(p, []);
      under.get(p).push(sa);
    }
    const out = [];
    const seen = new Set();
    const walk = (p, d) => {
      for (const sa of under.get(p) || []) {
        if (seen.has(sa.id)) continue;
        seen.add(sa.id);
        out.push([sa, Math.min(d, MAX_DEPTH)]);
        walk(sa.id, d + 1);
      }
    };
    walk("", 0);
    // one in a loop of parents is still shown, at the top
    for (const sa of subs) if (!seen.has(sa.id)) { seen.add(sa.id); out.push([sa, 0]); walk(sa.id, 1); }
    return out;
  }

  // subRow is one subagent of s: what it was asked, the agent it ran as,
  // and a click shows what was said in it
  function subRow(s, sa, d) {
    const wrap = el("div", "sm-sub");
    wrap.style.setProperty("--sub-in", String(d));
    const r = el("button", "row sm-sub-row");
    r.type = "button";
    r.dataset.sub = sa.id;
    const who = el("span", "who");
    who.append(el("span", "name", sa.title || sa.kind || sa.id),
      el("span", "sub", [sa.title ? sa.kind : "", sa.last || sa.start ? ago(sa.last || sa.start) : "", sa.id.slice(0, 8)].filter(Boolean).join(" · ")));
    r.append(who);
    r.setAttribute("aria-haspopup", "dialog");
    r.onclick = (e) => {
      e.stopPropagation();
      if (window.getSelection()?.toString()) return;
      talkSheet(s, sa);
    };
    wrap.append(r);
    return wrap;
  }

  function details(s) {
    const d = el("div", "sess-detail");
    const line = (k, v, extra) => {
      const l = el("div", "sess-line");
      l.append(el("span", "k", k), v instanceof Node ? v : el("span", "v", v));
      if (extra) l.append(extra);
      d.append(l);
    };
    line(t("Time"), stamp(s.start || s.last) + " – " + stamp(s.last));
    if (s.wsl) line("WSL", s.wsl);
    if (s.cwd) line(t("Folder"), s.cwd);
    line(t("Session ID"), s.id, copyBtn(s.id, t("Session id")));
    const under = el("span", "v sm-labels");
    under.append(...(s.labels || []).map((l) => el("span", "sm-label", l)), labelButton([s], t("Add"), "left"));
    line(t("Labels"), under);
    if (s.resume) line(t("Resume"), el("code", "", s.resume), copyBtn(s.resume, t("Resume command")));
    for (const c of s.carry || []) {
      const agent = carryAgent(s, c.agent).name;
      if (!c.convert) line(t("Continue in {agent}", { agent }), el("code", "", c.command), copyBtn(c.command, t("Command")));
      else {
        // made only when asked: a new session of that agent's, this one only read
        const b = copyBtn("", t("Command"));
        b.title = t("Convert, then copy the command");
        b.onclick = (e) => { e.stopPropagation(); carryOver(s, c.agent, false, b); };
        line(t("Continue in {agent}", { agent }), el("span", "v", t("A new {agent} session is made from this conversation", { agent })), b);
      }
    }
    sessUsageDetail(d, s, line);
    if (s.path) line(t("File"), s.path + (s.files > 1 ? " " + t("+{n} more", { n: s.files - 1 }) : ""));
    if (s.transcript) {
      const b = el("button", "text sess-talk-btn", t("Show conversation"));
      b.type = "button";
      b.setAttribute("aria-haspopup", "dialog");
      b.onclick = (e) => { e.stopPropagation(); talkSheet(s); };
      line(t("Conversation"), b, exportBtn(s));
    }
    return d;
  }

  // exportBtn saves a session's conversation as Markdown (#1276), read
  // from the agent's own file by the server: the whole of it, or only what
  // the user and the agent said, no thinking or tools (usrname1833 on
  // Discord), picked in the app's menu. In magpie web the browser
  // downloads it, in the app it goes to Downloads and the status says where.
  function exportBtn(s) {
    const b = el("button", "text sess-export");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.append(el("span", "", t("Export Markdown")), svg(CHEV, 11, 1.6));
    const q = "agent=" + encodeURIComponent(s.agent) + "&id=" + encodeURIComponent(s.id);
    const save = async (only) => {
      const qo = q + (only ? "&only=" + only : "");
      if (web) {
        const a = el("a");
        a.href = "api/sessions/markdown?" + qo;
        a.download = "";
        a.click();
        return;
      }
      if (b.disabled) return;
      b.disabled = true;
      b.classList.add("busy");
      try {
        const r = await api("sessions/export?" + qo, {});
        status(t("Saved to {path}", { path: r.path }), "ok");
      } catch (err) {
        status(err.message, "err");
      } finally {
        b.disabled = false;
        b.classList.remove("busy");
      }
    };
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      openProtoMenu(b, [
        { v: "", name: "Whole conversation", note: "", title: t("Save the whole conversation as a Markdown file") },
        { v: "said", name: "Messages only", note: "", title: t("Only what the user and the agent said, without thinking or tool calls") },
      ], null, (v) => { b.focus({ preventScroll: true }); save(v); }, "Export Markdown", "sess-export-menu", "right");
    };
    return b;
  }

  // agentOf is an agent as the page names it: of those with sessions, else
  // by its id
  // iconItems gives each agent in the menu just opened its icon, as its button has
  // (one with none keeps its room)
  const iconItems = (opts) => document.querySelectorAll(".proto-menu .pm-item").forEach((b, i) => opts[i] && b.firstChild.after(opts[i].icon ? icon(opts[i].icon) : el("span", "ic")));
  // A carry target may have no tab when only the source can be read.
  const agentOf = (id) => data?.agents.find((x) => x.agent === id)
    || data?.reads?.found?.find((x) => x.agent === id) || { agent: id, name: id, icon: id };
  // carryAgent is the agent a carry goes to, as its menu and details name
  // it: a Claude Code session goes on between plain claude and
  // claude-magpie, the same Claude Code, so each goes by the command that
  // starts it, under Claude Code's logo
  const carryAgent = (s, id) => {
    if (id !== "claude-magpie" && !(id === "claude" && s.agent === "claude")) return agentOf(id);
    return { agent: id, name: id, icon: agentOf("claude").icon };
  };

  // carryPick is the other agents that can carry a session on (#845):
  // from its file as it is (oh-my-pi forks a Pi session), or from a new
  // session of theirs converted from it (Claude Code, Codex, OpenCode, Grok
  // Build, Pi and omp, each into the others), or a Claude Code one between
  // plain claude and claude-magpie (baranwang on X), in the app's menu:
  // copy the command, or open it in the session terminal.
  function carryPick(s) {
    const b = el("button", "sess-pick sess-carry");
    b.type = "button";
    b.setAttribute("aria-haspopup", "menu");
    b.setAttribute("aria-expanded", "false");
    b.title = t("Continue this session in another agent");
    b.append(el("span", "", t("Continue in")), svg(CHEV, 11, 1.6));
    b.onclick = (e) => {
      e.stopPropagation();
      if (b.classList.contains("open")) return closeProtoMenu();
      const opts = [];
      for (const c of s.carry) {
        const { name, icon: ic } = carryAgent(s, c.agent);
        const title = c.convert ? t("A new {agent} session is made from this conversation", { agent: name }) : c.command;
        opts.push({ v: "copy\x01" + c.agent, name, icon: ic, literalName: true, note: c.convert ? "Convert, then copy the command" : "Copy the command", title });
        if (data.terminal) opts.push({ v: "term\x01" + c.agent, name, icon: ic, literalName: true, note: c.convert ? "Convert, then open in session terminal" : "Open in session terminal", title });
      }
      openProtoMenu(b, opts, "", (v) => {
        b.focus({ preventScroll: true });
        const [how, to] = v.split("\x01");
        const c = s.carry.find((x) => x.agent === to);
        if (!c) return;
        if (c.convert) carryOver(s, to, how === "term");
        else if (how === "copy") copy(c.command, t("Command"));
        else api("sessions/terminal", { agent: s.agent, id: s.id, in: to }).then(() => status(t("Opening in session terminal"), "ok"), (err) => status(err.message, "err"));
      }, "Continue in another agent", "sess-carry-menu", "right");
      iconItems(opts);
    };
    return b;
  }

  // carryOver converts a session for another agent (Claude Code's for
  // Codex, OpenCode's for Grok Build...) when the user picks it, then copies the
  // line that opens the new one, or opens it in the session terminal
  function carryOver(s, to, open, btn) {
    const agent = agentOf(to).name;
    api("sessions/carry", { agent: s.agent, id: s.id, to, open }).then((r) => {
      if (r.canceled) return;
      if (open) status(t("Made a new {agent} session from this one, opening in session terminal", { agent }), "ok");
      else copy(r.command, t("Command"), btn, t("Made a new {agent} session from this one, and copied the command that opens it", { agent }));
    }, (err) => status(err.message, "err"));
  }

  // stepSaid is one step of a turn, in its fold: thinking and what the
  // agent put in itself fold to their line as they always have; anything
  // else long shows its first lines, and a click (or Enter) shows it whole
  // and back, unless it was to select words in it
  function stepSaid(it) {
    const n = ledSaid(it.p, it.model);
    if (n.tagName === "DETAILS") return n;
    n.querySelector(":scope > .cx-more")?.remove();
    n.classList.remove("clamp");
    const text = it.p.text || "";
    if (text.length <= 240 && text.split("\n").length <= 3 && !it.p.cut) return n;
    n.classList.add("brief");
    const whole = (on) => {
      n.classList.toggle("full", on);
      n.setAttribute("aria-expanded", on);
      if (on) stepFull.add(it.p); else stepFull.delete(it.p);
    };
    whole(stepFull.has(it.p));
    n.tabIndex = 0;
    n.onclick = () => { if (!String(getSelection?.() || "")) whole(!n.classList.contains("full")); };
    n.onkeydown = (e) => {
      if (e.target !== n || (e.key !== "Enter" && e.key !== " ")) return;
      e.preventDefault();
      whole(!n.classList.contains("full"));
    };
    return n;
  }

  // restButton reads the parts after those shown and adds them to the
  // conversation, each box showing it drawn again
  function restButton(box, k, s, sub, find) {
    const b = el("button", "text sess-rest", t("Show the rest"));
    b.type = "button";
    b.onclick = () => {
      const got = talks.get(k);
      if (!got?.tr || b.disabled) return;
      b.disabled = true;
      b.textContent = t("Reading…");
      const after = (got.tr.from || 0) + got.tr.parts.length;
      api("sessions/transcript?agent=" + encodeURIComponent(s.agent) + "&id=" + encodeURIComponent(s.id) + (sub ? "&sub=" + encodeURIComponent(sub) : "") + "&after=" + after).then((more) => {
        if (talks.get(k) !== got) return;
        const moreParts = more?.parts || [];
        const cut = got.tr.source === "gateway" ? !!more?.cut : !!more?.cut && moreParts.length > 0;
        const tail = !!more?.tail && moreParts.length > 0;
        got.tr = { ...got.tr, parts: [...got.tr.parts, ...moreParts], cut, tail };
        for (const currentBox of document.querySelectorAll(".sess-talk")) {
          if (currentBox.dataset.talk === k) drawTalk(currentBox, s, sub, find);
        }
        box.querySelector(":scope > .sess-rest")?.focus({ preventScroll: true });
      }, (err) => {
        b.disabled = false;
        b.textContent = t("Show the rest");
        status(err.message, "err");
      });
    };
    return b;
  }

  // drawTalk fills box with what was said in a session, read from the
  // agent's own file when it is first shown (only read, never written)
  function drawTalk(box, s, sub = "", find = "") {
    const k = s.agent + "/" + s.id + (sub ? "/" + sub : "") + (find ? "?" + find : "");
    const got = talks.get(k);
    if (!got) {
      box.replaceChildren(el("p", "cx-none", t("Reading…")));
      const pending = { busy: true };
      talks.set(k, pending);
      const finish = (value) => {
        // A refresh or clear invalidates older responses, even for the same ID.
        if (talks.get(k) !== pending) return;
        talks.set(k, value);
        if (!talkOpen.has(k)) return;
        for (const currentBox of document.querySelectorAll(".sess-talk")) {
          if (currentBox.dataset.talk === k) drawTalk(currentBox, s, sub, find);
        }
      };
      api("sessions/transcript?agent=" + encodeURIComponent(s.agent) + "&id=" + encodeURIComponent(s.id) + (sub ? "&sub=" + encodeURIComponent(sub) : "") + (find ? "&find=" + encodeURIComponent(find) : ""))
        .then((tr) => finish({ tr }), (err) => finish({ err: err.message }));
      return;
    }
    if (got.busy) { box.replaceChildren(el("p", "cx-none", t("Reading…"))); return; }
    if (got.err) { box.replaceChildren(el("p", "cx-none", got.err)); talks.delete(k); return; }
    const parts = got.tr?.parts || [];
    const out = [];
    // read from where the words were said, the start left out
    if (got.tr?.from > 0) out.push(el("p", "cx-none sess-from", t(got.tr.from === 1 ? "{n} earlier message not shown" : "{n} earlier messages not shown", { n: got.tr.from })));
    if (!parts.length) out.push(el("p", "cx-none", t(got.tr?.source === "gateway" ? "No saved gateway content for this session" : "Nothing was said here")));
    // each reply names its model once, at its first part, and again
    // only where the model changes inside it (#2253): the model its own
    // line in the agent's file names, so none where the file names none
    let said = "", fresh = true;
    const turns = [];
    let turn = null;
    for (const p of parts) {
      let model = "";
      if (p.role === "assistant") {
        if (p.model && (fresh || p.model !== said)) model = p.model;
        said = p.model || "";
        fresh = false;
      } else if (p.role === "user") fresh = true;
      // a turn is the user's words, the steps the agent took, and its
      // last words, which answer them (usrname1833 on Discord)
      const it = { p, model, words: p.role === "user" && (!p.kind || p.kind === "text") };
      const asks = p.role === "user" && (!p.kind || p.kind === "text" || p.kind === "image");
      if (asks && turn && !turn.rest.length) turn.head.push(it);
      else if (asks && (it.words || !turn)) turns.push(turn = { head: [it], rest: [] });
      else {
        if (!turn) turns.push(turn = { head: [], rest: [] });
        turn.rest.push(it);
      }
    }
    // the first part a search found is known before anything is drawn, so
    // the fold that holds it is drawn with its steps
    // every word in one part, a said one first, else a tool's call or
    // answer, as the server's search finds it
    const terms = find ? termsOf(find) : [];
    const hit = find ? parts.find((p) => (!p.kind || p.kind === "text" || p.kind === "context") && holds(p.text, terms))
      || parts.find((p) => (p.kind === "tool_use" || p.kind === "tool_result") && holds(p.text, terms)) || null : null;
    let found = null;
    const node = (it, n) => {
      if (it.words) n.dataset.turn = "1";
      if (it.p === hit) { n.classList.add("sess-found"); found = n; }
      return n;
    };
    const open = stepsOpen.get(box.dataset.talk) || new Set();
    stepsOpen.set(box.dataset.talk, open);
    turns.forEach((tn, i) => {
      for (const it of tn.head) {
        const n = node(it, ledSaid(it.p, it.model));
        n.classList.add("sess-ask");
        out.push(n);
      }
      let fi = -1;
      tn.rest.forEach((it, j) => { if (it.p.role === "assistant" && (!it.p.kind || it.p.kind === "text")) fi = j; });
      const steps = tn.rest.filter((_, j) => j !== fi);
      if (steps.length) {
        const d = el("details", "sess-steps");
        const sum = el("summary");
        sum.append(el("span", "", t(steps.length === 1 ? "1 step" : "{n} steps", { n: steps.length })), svg(CHEV, 11, 1.6));
        d.append(sum);
        // a fold's steps are drawn when it is first opened: a long
        // session's thinking and tool output stay out of the page until
        // asked for (usrname1833 on Discord)
        let drawn = false;
        const fill = () => { if (!drawn) { drawn = true; d.append(...steps.map((it) => node(it, stepSaid(it)))); } };
        if (open.has(i) || steps.some((it) => it.p === hit)) fill();
        // drawn on the click, before the fold opens, so it never opens
        // empty; what the click does is kept at once, since toggle comes a
        // task later and a sheet drawn again before it would undo the click
        sum.addEventListener("click", () => { fill(); if (d.open) open.delete(i); else open.add(i); });
        d.open = open.has(i);
        // a fold drawn over since says nothing about the one now shown
        d.addEventListener("toggle", () => { if (!d.isConnected) return; if (d.open) { fill(); open.add(i); } else open.delete(i); });
        out.push(d);
      }
      if (fi >= 0) {
        const it = tn.rest[fi];
        // the fold may hold where this reply's model was named
        const n = node(it, ledSaid(it.p, it.model || it.p.model || ""));
        n.classList.add("sess-final");
        out.push(n);
      }
    });
    // what a search found is shown, in whatever fold holds it
    const fold = found?.closest(".sess-steps");
    if (fold) fold.open = true;
    if (found?.classList.contains("brief")) found.classList.add("full");
    // a long session is read a part at a time: the rest is read when asked,
    // never left out unsaid (usrname1833 on Discord). For gateway sessions,
    // tail says more recorded turns follow; cut alone says a part was clipped
    // when saved and has no next page.
    if (got.tr?.source === "gateway" ? got.tr?.tail : got.tr?.cut) out.push(restButton(box, k, s, sub, find));
    else if (got.tr?.cut) out.push(el("p", "cx-none", t("There was more than is shown here")));
    out.push(el("p", "cx-src", t(got.tr?.source === "gateway" ? "Recorded gateway traffic only; earlier, expired or uncaptured content may be missing" : "Read from the agent's session file; magpie keeps no copy")));
    box.replaceChildren(...out);
    box.dispatchEvent(new Event("talkdrawn"));
  }

  // talkSheet shows a session's conversation (or a subagent's, sa) in a
  // sheet of its own, long as it may be, with the turns to jump between and
  // the top and bottom in its head (Wing8Aqua on X: the inline list was too
  // long to get around). A turn is what the user said; the sheet scrolls
  // to it, with no animation, as a key pressed many times would.
  const NAV = { top: "M4 3.5h8M8 13V6.5M5 9 8 6l3 3", prev: "M4.5 10 8 6.5l3.5 3.5", next: "M4.5 6 8 9.5 11.5 6", bottom: "M4 12.5h8M8 3v6.5M5 7 8 10l3-3" };
  function talkSheet(s, sa, find = "") {
    const k = s.agent + "/" + s.id + (sa ? "/" + sa.id : "") + (find ? "?" + find : "");
    talkOpen.add(k);
    if (globalThis.CSS?.highlights) CSS.highlights.delete("sess-found");
    const ed = el("div", "editor sess-sheet wide");
    const head = el("div", "ehead");
    const nav = (name, label) => {
      const b = el("button", "sess-nav");
      b.type = "button";
      b.dataset.nav = name;
      b.title = label;
      b.setAttribute("aria-label", label);
      b.append(svg(NAV[name], 14, 1.6));
      return b;
    };
    const top = nav("top", t("Top")), prev = nav("prev", t("Previous turn")), next = nav("next", t("Next turn")), bottom = nav("bottom", t("Bottom"));
    const count = el("span", "sess-turns");
    head.append(icon(agentOf(s.agent).icon), el("b", "", (sa ? sa.title || sa.kind || sa.id : s.title || s.id)), el("span", "grow"), count, top, prev, next, bottom);
    const box = el("div", "sess-talk");
    box.dataset.talk = k;
    const bar = el("div", "bar");
    const close = el("button", "text primary", t("Close"));
    close.type = "button";
    close.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
    bar.append(el("span", "grow"), close);
    ed.append(head, box, bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    const body = ed.querySelector(":scope > .ebody");
    const turns = () => [...box.querySelectorAll("[data-turn]")];
    const at = (n) => n.getBoundingClientRect().top - body.getBoundingClientRect().top + body.scrollTop;
    const SLACK = 8;
    const sync = () => {
      const ts = turns(), y = body.scrollTop;
      const tops = ts.map(at);
      const atEnd = y + body.clientHeight >= body.scrollHeight - 1;
      const here = ts.length ? (atEnd ? ts.length : Math.max(1, tops.filter((x) => x <= y + SLACK).length)) : 0;
      // a long session is read a part at a time: its turns are counted
      // in the whole file, and those before what is shown (usrname1833)
      const tr = talks.get(k)?.tr, before = tr?.turnsBefore || 0;
      count.hidden = !ts.length;
      count.textContent = (before + here) + " / " + Math.max(tr?.turns || 0, before + ts.length);
      prev.disabled = !tops.some((x) => x < y - SLACK);
      next.disabled = here >= ts.length;
      top.disabled = y <= 0;
      bottom.disabled = atEnd;
    };
    const go = (y) => { body.scrollTo({ top: y, behavior: "instant" }); sync(); };
    top.onclick = () => go(0);
    bottom.onclick = () => go(body.scrollHeight);
    prev.onclick = () => { const y = body.scrollTop - SLACK, c = turns().map(at).filter((x) => x < y); if (c.length) go(c[c.length - 1]); };
    next.onclick = () => { const tops = turns().map(at), y = body.scrollTop + SLACK, c = tops[Math.max(1, tops.filter((x) => x <= y).length)]; if (c !== undefined) go(c); };
    let queued = 0;
    body.addEventListener("scroll", () => { if (!queued) queued = requestAnimationFrame(() => { queued = 0; sync(); }); });
    box.addEventListener("talkdrawn", sync);
    // opened at a search's words: the sheet starts at the message that
    // said them, once, as it is first drawn
    let toFound = !!find;
    box.addEventListener("talkdrawn", () => {
      const at1 = toFound && box.querySelector(".sess-found");
      if (!at1) return;
      toFound = false;
      markFound(at1, find);
      go(Math.max(0, at(at1) - SLACK));
    });
    box.again = () => drawTalk(box, s, sa ? sa.id : "", find);
    box.again();
    sync();
    body.focus({ preventScroll: true });
  }

  // markFound marks the words searched for in the message n where the
  // browser can (CSS Custom Highlight API), never changing what is drawn
  function markFound(n, find) {
    if (typeof Highlight === "undefined" || !CSS.highlights) return;
    const words = termsOf(find);
    const ranges = [];
    const walk = document.createTreeWalker(n, NodeFilter.SHOW_TEXT);
    for (let tn = walk.nextNode(); tn && ranges.length < 50; tn = walk.nextNode()) {
      const low = tn.data.toLowerCase();
      for (const w of words) {
        for (let i = low.indexOf(w); i >= 0 && ranges.length < 50; i = low.indexOf(w, i + w.length)) {
          const r = new Range();
          try { r.setStart(tn, i); r.setEnd(tn, i + w.length); } catch { continue; }
          ranges.push(r);
        }
      }
    }
    if (ranges.length) CSS.highlights.set("sess-found", new Highlight(...ranges));
  }

  function askRelocate(from, wsl) {
    const ed = el("div", "editor sm-ask");
    const h = el("div", "ehead");
    h.append(icon("claude"), el("b", "", t("Relocate Claude Code project")));
    ed.append(h, el("p", "sub sm-ask-path", (wsl ? `WSL ${wsl}: ` : "") + from));
    ed.append(el("p", "lib-confirm", t("Close Claude Code and its editor sessions first. This moves the entire project's sessions, not just filtered or selected rows. Existing target storage is never overwritten. Desktop-only sessions are not changed.")));
    const label = el("label", "sm-ask-field", t("New absolute project path"));
    const input = el("input", "");
    input.type = "text";
    input.value = from;
    input.spellcheck = false;
    input.autocomplete = "off";
    input.style.width = "100%";
    label.append(input);
    ed.append(label);
    const info = el("p", "lib-confirm");
    info.setAttribute("aria-live", "polite");
    ed.append(info);
    const bar = el("div", "bar");
    const cancel = el("button", "text", t("Cancel"));
    const go = el("button", "text primary", t("Preview relocation"));
    cancel.type = go.type = "button";
    let preview = null;
    input.oninput = () => { preview = null; info.textContent = ""; go.textContent = t("Preview relocation"); };
    cancel.onclick = () => closeConfirmAsk();
    go.onclick = async () => {
      go.disabled = cancel.disabled = input.disabled = true;
      go.classList.add("busy");
      try {
        const out = await api("sessions/relocate-claude", { from, to: input.value, wsl, token: preview?.token || "" });
        if (out.backup) {
          info.textContent = t("Relocation complete. Original files and recovery manifest: {dir}", { dir: out.backup });
          go.hidden = true;
          input.disabled = true;
          cancel.textContent = t("Close");
          picked.clear();
          opened.add(out.to);
          openTo.add(out.to);
          await load();
        } else {
          preview = out;
          info.textContent = t("Move {n} sessions ({size}) from {from} to {to}. Originals are retained outside Claude's project list. Historical message text is unchanged.", {
            n: out.sessions, size: fmtBytes(out.bytes), from: out.from, to: out.to,
          });
          go.textContent = t("Confirm relocation");
        }
      } catch (err) {
        preview = null;
        info.textContent = err.message;
        go.textContent = t("Preview relocation");
      } finally {
        go.disabled = cancel.disabled = false;
        input.disabled = go.hidden;
        go.classList.remove("busy");
      }
    };
    bar.append(el("span", "grow"), cancel, go);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    input.focus({ preventScroll: true });
  }

  // askDelete asks in magpie's dialog before the sessions of an agent go to
  // its trash; folder (a cwd, "" for none) when they are every session of
  // one folder
  function askDelete(ids, folder, a = current()) {
    const byID = new Map((data?.sessions || []).filter((s) => !everyone() || s.agent === a.agent).map((s) => [s.id, s]));
    const list = ids.map((id) => byID.get(id)).filter(Boolean);
    if (!list.length) return;
    const ed = el("div", "editor sm-ask");
    const h = el("div", "ehead");
    // said in conversations, as the folders count them: a subagent's
    // thread goes with the one it is under (convs)
    const ones = convs(list), n = ones.length;
    const whole = folder !== undefined && n > 1;
    // picked folders each whole: how many folders, as well as sessions
    const cwds = new Set(list.map((s) => groupOf(s)));
    const folders = !whole && cwds.size > 1 && (data?.sessions || []).every((s) => !cwds.has(groupOf(s)) || ids.includes(s.id)) ? cwds.size : 0;
    h.append(icon(a.icon), el("b", "", n === 1 ? t("Delete this session?")
      : whole ? t("Delete all {n} sessions in {folder}?", { n, folder: groupName(folder) })
      : folders ? t("Delete all {n} sessions in {k} folders?", { n, k: folders })
      : t("Delete {n} sessions?", { n })));
    ed.append(h);
    if (folder && folder !== GW && folder !== DRAFTS && folder !== CHATS) ed.append(el("p", "sub sm-ask-path", folder));
    // picked by size: the dialog says by which
    const under = smallUnder(ids);
    if (under) ed.append(el("p", "sm-ask-small", t("Each used fewer than {n} tokens", { n: small(under) })));
    const names = el("ul", "sm-ask-list");
    for (const s of ones.slice(0, 5)) names.append(el("li", "", s.title || s.id));
    if (n > 5) names.append(el("li", "more", t("+{n} more", { n: n - 5 })));
    ed.append(names);
    // a gateway session has no files of its agent's here: say what goes
    if (list.some((s) => !s.gateway && !s.forget && !s.permanent)) ed.append(el("p", "lib-confirm", t("Their files are moved to magpie's trash ({dir}), not erased: Trash puts them back. A session written to in the last minute is left alone, as {agent} may still be running it.", { dir: data.trashDir, agent: a.name })));
    if (list.some((s) => s.permanent)) ed.append(el("p", "lib-confirm", t("Deleted through {agent}'s own command ({cmd}): the session and its child sessions are removed from {agent}'s database for good and cannot be restored from Trash. Usage keeps what it spent. A session written to in the last minute is left alone.", { agent: a.name, cmd: "opencode session delete" })));
    if (list.some((s) => s.forget)) ed.append(el("p", "lib-confirm", t("{agent} isn't installed here. These sessions leave this list; its own files are not touched, and Trash puts them back.", { agent: a.name })));
    if (list.some((s) => s.gateway)) ed.append(el("p", "lib-confirm sm-gw-confirm", t("A session seen only through the gateway leaves this list, and any conversation magpie recorded of it is moved to magpie's trash ({dir}): Trash puts it back. {agent}'s own files elsewhere are not touched, and Usage keeps what it spent. One with a request in the last minute is left alone.", { dir: data.trashDir, agent: a.name })));
    const bar = el("div", "bar");
    const go = el("button", "text primary danger-fill", t("Delete"));
    go.type = "button";
    go.onclick = async (e) => {
      e.stopPropagation();
      go.disabled = true;
      go.classList.add("busy");
      let out;
      try {
        out = await api("sessions/delete", { agent: a.agent, ids: list.map((s) => s.id) });
      } catch (err) {
        go.disabled = false;
        go.classList.remove("busy");
        status(err.message, "err");
        return;
      }
      closeConfirmAsk();
      for (const id of out.deleted) { picked.delete(id); if (detail === a.agent + "/" + id) detail = ""; }
      const active = out.refused.filter((r) => r.active);
      if (out.refused.length) {
        const first = out.refused[0], s = byID.get(first.id);
        status(active.length ? t(active.length === 1 ? "{title} is still being written to; close it in {agent} and try again in a minute" : "{n} sessions are still being written to; close them in {agent} and try again in a minute", { title: s?.title || first.id, n: active.length, agent: a.name })
          : (s?.title || first.id) + ": " + first.error, "err");
      } else {
        const deletedList = out.deleted.map((id) => byID.get(id) || { id });
        const gone = convs(deletedList).length;
        if (deletedList.length && deletedList.every((s) => s.permanent)) {
          status(t(gone === 1 ? "Deleted from {agent}" : "{n} sessions deleted from {agent}", { n: gone, agent: a.name }), "ok");
        } else {
          status(t(gone === 1 ? "Moved to magpie's trash" : "{n} sessions moved to magpie's trash", { n: gone }), "ok");
        }
      }
      await load();
    };
    const cancel = el("button", "text", t("Cancel"));
    cancel.type = "button";
    cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
    bar.append(el("span", "grow"), cancel, go);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    cancel.focus({ preventScroll: true });
  }

  // askPurge asks in magpie's dialog before trashed sessions are erased for
  // good: the ones listed, or the whole trash (all)
  function askPurge(list, all) {
    if (!list.length) return;
    const ed = el("div", "editor sm-ask sm-ask-purge");
    const h = el("div", "ehead");
    h.append(svg(TRASH, 15, 1.4), el("b", "", all ? t("Empty magpie's trash?") : t("Delete this session forever?")));
    ed.append(h);
    const names = el("ul", "sm-ask-list");
    for (const x of list.slice(0, 5)) names.append(el("li", "", x.title || x.id));
    if (list.length > 5) names.append(el("li", "more", t("+{n} more", { n: list.length - 5 })));
    ed.append(names);
    ed.append(el("p", "lib-confirm", all ? t("Every session in magpie's trash is erased for good: it can't be restored.") : t("Its files are erased for good: it can't be restored.")));
    const bar = el("div", "bar");
    const go = el("button", "text primary danger-fill", all ? t("Empty trash") : t("Delete forever"));
    go.type = "button";
    go.onclick = async (e) => {
      e.stopPropagation();
      go.disabled = true;
      go.classList.add("busy");
      let out;
      try {
        out = await api("sessions/purge", all ? { all: true } : { keys: list.map((x) => x.key) });
      } catch (err) {
        go.disabled = false;
        go.classList.remove("busy");
        status(err.message, "err");
        return;
      }
      closeConfirmAsk();
      if (out.refused.length) {
        const first = out.refused[0], x = list.find((y) => y.key === first.key);
        status((x?.title || x?.id || first.key) + ": " + first.error, "err");
      } else {
        status(t(out.purged.length === 1 ? "Erased for good" : "{n} sessions erased for good", { n: out.purged.length }), "ok");
      }
      await load();
    };
    const cancel = el("button", "text", t("Cancel"));
    cancel.type = "button";
    cancel.onclick = (e) => { e.stopPropagation(); closeConfirmAsk(); };
    bar.append(el("span", "grow"), cancel, go);
    ed.append(bar);
    confirmAsk = ed;
    openModal(ed);
    $("#modal").classList.add("lib");
    cancel.focus({ preventScroll: true });
  }

  function trash() {
    const out = [];
    const items = data.trash;
    if (items.length) {
      const bar = el("div", "row-head sm-bar sm-trash-bar");
      const empty = el("button", "text danger sm-empty");
      empty.type = "button";
      empty.append(svg(TRASH, 13, 1.4), el("span", "", t("Empty trash")));
      empty.onclick = () => askPurge(items, true);
      bar.append(el("span", "note sm-count", t(items.length === 1 ? "{n} session" : "{n} sessions", { n: items.length })), el("span", "grow"), empty);
      out.push(bar);
    }
    if (!items.length) {
      const e = el("div", "empty-state");
      e.append(el("b", "", t("Trash is empty")), el("span", "", t("Sessions deleted here wait in magpie's trash, to be restored.")));
      out.push(e);
    } else {
      const l = el("div", "list sm-group sm-trash");
      for (const x of items) {
        const r = el("div", "row sess");
        r.append(icon(x.icon));
        const who = el("div", "who");
        who.append(el("div", "name", x.title || x.id));
        who.append(el("div", "sub", [x.name, x.forgot ? t("Taken off the list") : x.gateway ? t("Seen through the gateway") : x.cwd ? baseName(x.cwd) : "", t("deleted {when}", { when: ago(x.deleted) }),
          x.forgot ? "" : x.gateway ? (x.size ? t("{size} recorded", { size: fmtBytes(x.size) }) : "") : fmtBytes(x.size)].filter(Boolean).join(" · ")));
        who.title = (x.items || []).map((i) => i.from).join("\n");
        r.append(who);
        const b = el("button", "sess-resume sm-restore");
        b.type = "button";
        b.append(svg(UNDO, 12, 1.5), el("span", "", t("Restore")));
        b.onclick = async (e) => {
          e.stopPropagation();
          b.disabled = true;
          try {
            await api("sessions/restore", { key: x.key });
            status(t("{title} restored", { title: x.title || x.id }), "ok");
          } catch (err) {
            b.disabled = false;
            status(err.message, "err");
            return;
          }
          await load();
        };
        r.append(b);
        const del = el("button", "copy sm-del sm-purge");
        del.type = "button";
        del.title = t("Delete forever");
        del.setAttribute("aria-label", t("Delete forever"));
        del.append(svg(TRASH, 13, 1.4));
        del.onclick = (e) => { e.stopPropagation(); askPurge([x], false); };
        r.append(del);
        l.append(r);
      }
      out.push(l);
    }
    out.push(el("p", "usage-note", t("Deleted sessions are kept in {dir} until you erase them here; magpie never erases them by itself.", { dir: data.trashDir })));
    // the recording's promise holds in the trash too
    const days = gatewayKeepDaysOf(keptAs());
    if (items.some((x) => x.gateway)) out.push(el("p", "usage-note sm-gw-trash-note", days
      ? t("Conversations magpie recorded through the gateway still expire after {days} here, and Delete saved conversations… erases them too.", { days: days === 1 ? t("1 day") : t("{n} days", { n: days }) })
      : t("Conversations magpie recorded through the gateway are kept here too until you erase them, and Delete saved conversations… erases them too.")));
    return out;
  }

  // speedOf is the speed of a row's session: of any of the keys the
  // gateway may know it by (s.keys, sessions.GatewayKeys), the one in
  // flight, else the one heard from last
  function speedOf(s) {
    let best = null;
    for (const k of [s.agent + "|" + s.id, ...(s.keys || [])]) {
      const sp = speeds.get(k);
      if (sp && (!best || sp.live && !best.live || sp.live === best.live && sp.idle < best.idle)) best = sp;
    }
    return best;
  }
  const rateText = (v) => String(Math.round(v));
  // rateParts is "{n} tok/s" in the reader's language, in the parts around n
  const rateParts = () => t("{n} tok/s", { n: "\u0000" }).split("\u0000");
  const NS = "http://www.w3.org/2000/svg";
  function sv(tag, attrs) {
    const n = document.createElementNS(NS, tag);
    for (const k in attrs) n.setAttribute(k, attrs[k]);
    return n;
  }
  // curveShape lays a curve (a value a second, null where nothing of the
  // session's was in flight) on a 300-wide box h high: the runs of seconds
  // with a value, the gaps between two runs, and where the last value is
  function curveShape(curve, h) {
    const vals = curve || [], n = vals.length;
    const max = Math.max(1, ...vals.filter((v) => v != null));
    const x = (i) => n > 1 ? i * 300 / (n - 1) : 300;
    const y = (v) => +(h - 2 - v / max * (h - 8)).toFixed(1);
    const runs = [], gaps = [];
    let run = null, last = -1;
    vals.forEach((v, i) => {
      if (v == null) { if (run) runs.push(run); run = null; return; }
      if (!run && last >= 0 && i - last > 1) gaps.push({ from: x(last), to: x(i), secs: i - last - 1 });
      (run ||= []).push([+x(i).toFixed(1), y(v)]);
      last = i;
    });
    if (run) runs.push(run);
    // a lone second is a short stroke, not nothing
    for (const r of runs) if (r.length === 1) r.push([Math.min(300, r[0][0] + 2.5), r[0][1]]);
    return { runs, gaps, end: last === n - 1 && last >= 0 ? { x: x(last), y: y(vals[last]) } : null };
  }
  // curveSvg draws it: the line, a dashed baseline over each gap, and
  // under the line a light fill in the popover
  function curveSvg(curve, w, h, fill) {
    const shape = curveShape(curve, h);
    const g = sv("svg", { width: w, height: h, viewBox: `0 0 300 ${h}`, preserveAspectRatio: "none", "aria-hidden": "true", class: "sm-curve" });
    const pts = (r) => r.map((p) => p.join(",")).join(" ");
    for (const r of shape.runs) {
      if (fill) g.append(sv("path", { class: "sm-curve-fill", d: `M${r[0][0]},${h} L${pts(r).replaceAll(" ", " L")} L${r[r.length - 1][0]},${h} Z` }));
      g.append(sv("polyline", { class: "sm-curve-line", points: pts(r), "vector-effect": "non-scaling-stroke" }));
    }
    for (const gap of shape.gaps) g.append(sv("line", { class: "sm-curve-gap", x1: gap.from, x2: gap.to, y1: h - 1, y2: h - 1, "vector-effect": "non-scaling-stroke" }));
    return { svg: g, shape };
  }
  // speedCell is a row's speed: its curve and tokens a second now, or the
  // round's average once nothing is in flight; a button that opens the
  // round's numbers. Hidden while the session has no speed.
  function speedCell(s) {
    const b = el("button", "sm-speed");
    b.type = "button";
    b.sess = s;
    b.setAttribute("aria-haspopup", "dialog");
    b.setAttribute("aria-expanded", "false");
    b.onclick = (e) => { e.stopPropagation(); openSpeed(b); };
    fillSpeed(b);
    return b;
  }
  function fillSpeed(b) {
    const sp = speedOf(b.sess);
    const drawn = sp && (sp.live || sp.rated && sp.avg > 0 || sp.curve?.some((v) => v != null));
    b.hidden = !drawn;
    if (!drawn) { b.replaceChildren(); return; }
    const parts = [];
    if (sp.curve?.some((v) => v != null)) parts.push(curveSvg(sp.curve, 88, 24, false).svg);
    const v = el("span", "sm-speed-val" + (sp.live ? " live" : ""));
    if (!sp.rated) v.textContent = "—";
    else if (sp.live) { const [pre, post] = rateParts(); v.append(pre, el("b", "", rateText(sp.now)), el("small", "", post)); }
    else v.textContent = t("Avg {n} tok/s", { n: rateText(sp.avg) });
    parts.push(v);
    b.replaceChildren(...parts);
    b.setAttribute("aria-label", t("Output speed") + ": " + v.textContent);
  }
  function speedPopBody(sp) {
    const head = el("div", "sm-sp-head");
    const [pre, post] = rateParts();
    head.append(pre, el("span", "sm-sp-big", sp.rated ? rateText(sp.live ? sp.now : sp.avg) : "—"), el("span", "sm-sp-unit", post.trim()));
    const chart = el("div", "sm-sp-chart");
    const { svg: g, shape } = curveSvg(sp.curve, 308, 72, true);
    chart.append(g);
    // a gap inside the round is the agent at work between two requests
    for (const gap of shape.gaps) {
      if (gap.secs < 3 || gap.to - gap.from < 40) continue;
      const l = el("span", "sm-sp-gap", t("Tool {n}s", { n: gap.secs }));
      l.style.left = `calc(${gap.from / 3}% + 4px)`;
      chart.append(l);
    }
    if (sp.live && shape.end) {
      const d = el("span", "sm-sp-dot");
      d.style.top = (shape.end.y - 3.5) + "px";
      chart.append(d);
    }
    const stats = el("div", "sm-sp-stats");
    const rate = (n) => sp.rated ? t("{n} tok/s", { n: rateText(n) }) : "—";
    for (const [k, v] of [["Round average", rate(sp.avg)], ["Fastest second", rate(sp.peak)], ["Out so far", sp.rated ? t("{n} tokens", { n: fmtN(sp.output) }) : "—"]]) {
      const c = el("div", "");
      c.append(el("span", "sm-sp-k", t(k)), el("span", "sm-sp-v", v));
      stats.append(c);
    }
    return [head, chart, stats];
  }
  function openSpeed(b) {
    if (speedPop?.anchor === b) return closeProtoMenu();
    closeProtoMenu();
    const box = el("div", "pop sm-speed-pop");
    box.setAttribute("role", "dialog");
    box.setAttribute("aria-label", t("Output speed"));
    const draw = () => {
      const sp = speedOf(b.sess);
      if (!sp || !b.isConnected) return closeProtoMenu();
      box.replaceChildren(...speedPopBody(sp));
    };
    draw();
    document.body.append(box);
    placeMenu(box, b, "right");
    b.classList.add("open");
    b.setAttribute("aria-expanded", "true");
    holdMenu(box, b, () => {}, (e) => { if (scrollCloses(box, e)) closeProtoMenu(); }, () => { speedPop = null; });
    speedPop = { anchor: b, draw };
  }
  const speedsShown = () => view === "sessions" && !document.hidden && !trashOn;
  async function speedTick() {
    if (!speedsShown()) { clearInterval(speedT); speedT = 0; return; }
    if (speedBusy) return;
    if (speedSkips > 0) { speedSkips--; return; }
    speedBusy = true;
    try {
      const list = await api("speeds");
      speeds = new Map((Array.isArray(list) ? list : []).map((sp) => [sp.agent + "|" + sp.session, sp]));
    } catch { return; } finally { speedBusy = false; }
    if (!speeds.size) speedSkips = speedRestTicks - 1;
    page?.querySelectorAll(".sm-speed").forEach(fillSpeed);
    speedPop?.draw();
  }
  function speedsOn() {
    if (speedT || !speedsShown()) return;
    speedSkips = 0;
    speedT = setInterval(speedTick, 1000);
    speedTick();
  }
  document.addEventListener("visibilitychange", speedsOn);

  ctx.slots.add("page", {
    key: "sessions",
    title: "Sessions",
    mount(main) {
      page = main;
    },
    open: () => load(),
    relang: () => load(),
    reveal,
  });
});
