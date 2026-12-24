// The Skydive page's code: run after app.js, whose helpers it shares (el,
// svg, segs, advFold, keyName, statusTErr). Off, the page is its switch
// alone. On, it has what macOS still has to allow (gone once it does), how
// the window is opened, and which model works the screen and how; what is
// seldom set is under Advanced.
//
// Every call carries the header internal/gui/skydive.go asks for, so it has
// its own call instead of api().
window.skydivePage = (() => {
  const ui = magpie.ui;
  // what the page draws from: GET /api/skydive's answer
  let now = null, drawn = "", more = false;
  // the page is open: its long poll, stopped when it is left
  let watching = null;
  // the shortcut's field listens; the permissions macOS was asked for
  let rec = false, tried = new Set();
  // the user's models that see pictures, read each time the page opens
  let models = [];

  async function call(path, body, signal) {
    const r = await fetch(path, {
      method: body ? "POST" : "GET",
      headers: { "X-Magpie-Skydive": "1", ...(body && { "Content-Type": "application/json" }) },
      body: body && JSON.stringify(body), signal,
    });
    const a = await r.json().catch(() => ({}));
    if (!r.ok || a.error) throw Error(a.error || r.statusText);
    return a;
  }
  // an answer that left before a newer one came is dropped
  function take(a) {
    if (now?.view && a.view && a.view.seq < now.view.seq) return;
    window.noteAccounts?.(a.accounts); // for Hide accounts
    now = a;
    draw();
  }
  const ask = (what, more) => call("/api/skydive/do", { do: what, ...more }).then(take);
  // set saves choices; a refused one is said, and the page shows what is
  // kept. still: the control shows its new value itself, so it isn't drawn
  // again in the middle of its move.
  function set(patch, still) {
    return call("/api/skydive/prefs", patch).then((a) => {
      if (still) { now = a; drawn = shows(); } else take(a);
    }, (e) => { statusTErr(e); draw(true); });
  }

  async function open() {
    if (watching) return;
    const w = watching = new AbortController();
    try {
      take(await call("/api/skydive", null, w.signal));
    } catch (e) {
      if (watching === w) watching = null;
      if (w.signal.aborted) return;
      throw e; // the page's card says it, with Try again (kernel.js)
    }
    if (w.signal.aborted) return;
    look();
    follow(w.signal);
    try {
      models = (await call("/api/skydive/models", null, w.signal)).models || [];
      draw();
    } catch { /* left, or ChatGPT is all there is to pick */ }
  }
  function leave() {
    watching?.abort();
    watching = null;
    listen(false);
  }
  async function follow(signal) {
    for (let wait = 500; !signal.aborted; ) {
      try {
        take(await call("/api/skydive?seen=" + (now?.view?.seq ?? 0), null, signal));
        wait = 500;
        if (now.view) continue;
      } catch { /* left, or magpie is starting again */ }
      await new Promise((ok) => setTimeout(ok, wait));
      wait = Math.min(wait * 2, 8000);
    }
  }

  // the first two are needed for anything; the microphone is asked for the
  // first time the user talks, so only a no is shown here
  const missing = () => {
    const g = now?.view?.grants;
    return g ? [0, 1, 2].filter((i) => i < 2 ? g[i] !== 1 : g[i] === 0) : [];
  };
  // look asks the engine for the displays and what macOS allows, again and
  // again only while something is missing
  let looks = 0;
  function look() {
    clearTimeout(looks);
    if (!watching || !now?.on) return;
    ask("status").catch(() => {});
    looks = setTimeout(() => { if (missing().length) look(); }, 3000);
  }

  // ---- the parts

  function lacks() {
    const list = el("div", "list prefs sky-needs");
    const says = [t("See this Mac's screen"), t("Use the mouse and the keyboard"), t("Hear you talk")];
    for (const i of missing()) {
      // macOS asks once; after a no, it is given in System Settings
      const pane = tried.has(i) || i === 2;
      const b = ui.button(pane ? t("Open System Settings to allow") : t("Let macOS ask"), () => {
        tried.add(i);
        ask(pane ? "pane" : "ask", { which: i }).then(look, statusTErr);
      });
      b.dataset.at = "need" + i;
      list.append(ui.row(says[i], "", b));
    }
    return list;
  }

  // magpie itself still may see the screen or type, from when the engine was
  // magpie; said once the engine has its own permissions
  const stale = () => !!now?.old && (!now.on || !!now.view?.grants && !missing().some((i) => i < 2));
  function gives() {
    const list = el("div", "list prefs sky-old");
    const b = ui.button(t("Take it back"), () => {
      b.disabled = true;
      ask("giveback").catch((e) => { b.disabled = false; statusTErr(e); });
    });
    b.dataset.at = "giveback";
    list.append(ui.row(t("magpie still has the old permission"), t("Skydive has its own now. With the old one, agents that magpie starts can also see the screen and type."), b));
    return list;
  }

  const combo = (e) => {
    const f = /^F([1-9]|1\d|20)$/.test(e.code);
    const k = /^(?:Key|Digit)(.)$/.exec(e.code)?.[1] || (f || e.code === "Space" ? e.code : "");
    if (!k || !(f || e.ctrlKey || e.altKey || e.metaKey)) return "";
    return [e.ctrlKey && "Ctrl", e.altKey && "Option", e.shiftKey && "Shift", e.metaKey && "Cmd", k].filter(Boolean).join("+");
  };
  function heard(e) {
    e.preventDefault();
    e.stopImmediatePropagation();
    const key = e.key === "Escape" ? "" : combo(e);
    if (!key && e.key !== "Escape") return;
    listen(false);
    if (key) set({ shortcut: key });
  }
  function listen(on) {
    if (on === rec) return;
    rec = on;
    (on ? addEventListener : removeEventListener)("keydown", heard, true);
    draw(true);
  }
  function opener() {
    const box = el("div", "val sky-key");
    const key = el("button", "key-rec" + (rec ? " on" : ""), rec ? t("Type shortcut") : now.shortcut ? keyName(now.shortcut) : t("Record shortcut"));
    key.type = "button";
    key.dataset.at = "key";
    key.setAttribute("aria-label", t("Skydive's shortcut"));
    key.onclick = () => listen(!rec);
    key.onblur = () => setTimeout(() => { if (rec && document.activeElement?.dataset.at !== "key") listen(false); });
    box.append(key);
    if (now.shortcut && !rec) {
      const none = el("button", "key-clear");
      none.type = "button";
      none.title = t("Clear");
      none.setAttribute("aria-label", t("Clear"));
      none.dataset.at = "nokey";
      none.append(svg(CROSS, 10, 2));
      none.onclick = () => set({ shortcut: "none" });
      box.append(none);
    }
    const go = ui.button(t("Open"), () => ask("show").catch(statusTErr));
    go.dataset.at = "show";
    box.append(go);
    return ui.row(t("Skydive's window"), now.shortcutTaken ? t("Another app already uses this shortcut") : t("The shortcut opens it, and puts it away again"), box);
  }

  function pick(title, sub, items, value, onPick) {
    const s = segs(items, value, onPick);
    s.setAttribute("role", "group");
    s.setAttribute("aria-label", title);
    return ui.row(title, sub, s);
  }

  function choices() {
    const p = now.prefs, list = el("div", "list prefs");
    list.append(opener());
    // ChatGPT's own desktop model, or any of the user's that see
    const m = modelButton("val", {
      models, value: p.by || "", name: p.by ? now.byName || p.by : "ChatGPT", any: false,
      extras: [{ value: "", label: "ChatGPT", icon: "openai" }],
      onPick: (v) => set({ by: v }),
    });
    m.dataset.at = "by";
    list.append(ui.row(t("Model"), p.by ? t("It works step by step. What you say goes to your speech-to-text model first") : "", m));
    if (!p.by) list.append(pick(t("Model speed"), t("The fastest one needs ChatGPT Pro 500"),
      [["default", t("Default")], ["fastest", t("Fastest")]], p.model || "default", (v) => set({ model: v === "default" ? "" : v }, true)));
    list.append(pick(t("Action speed"), t("How quickly it moves the mouse and types"),
      [["deliberate", t("Deliberate")], ["balanced", t("Balanced")], ["fast", t("Fast")]], p.speed || "balanced", (v) => set({ speed: v }, true)));
    // one account is no choice; one chosen before and signed out since is
    // still what is chosen, and its sessions are refused until it changes
    const who = now.accounts || [];
    if (!p.by && (who.length > 1 || p.account)) {
      const plan = (a) => a.plan && planName(a.plan).replace(/^./, (c) => c.toUpperCase());
      const opts = [{ v: "", name: t("Automatic") }, ...who.map((a) => ({ v: a.id, name: [a.name, plan(a)].filter(Boolean).join(" · ") }))];
      if (p.account && !who.some((a) => a.id === p.account)) opts.push({ v: p.account, name: t("An account that isn't signed in") });
      const m = ui.menu(opts, p.account || "", "", (v) => set({ account: v }));
      m.dataset.at = "account";
      m.setAttribute("aria-label", t("ChatGPT account"));
      list.append(ui.row(t("ChatGPT account"), "", m));
    }
    const all = now.view?.displays || [];
    if (all.length > 1 || p.display) {
      const name = (d, i) => d.name || t("Display {n}", { n: i + 1 });
      const opts = [{ v: 0, name: t("All displays") }, ...all.map((d, i) => ({ v: d.id, name: name(d, i) }))];
      // one chosen before and unplugged now is still what is chosen
      if (p.display && !all.some((d) => d.id === p.display)) opts.push({ v: p.display, name: t("A display that isn't connected") });
      const m = ui.menu(opts, p.display || 0, "", (v) => set({ display: v }));
      m.dataset.at = "display";
      m.setAttribute("aria-label", t("The display it works on"));
      list.append(ui.row(t("The display it works on"), "", m));
    }
    return list;
  }

  // the languages a speech-to-text model is told by name, the user's own
  // first, each called what the interface calls it
  const SPOKEN = "ar cs da de el en es fi fr he hi hu id it ja ko nl no pl pt ro ru sv th tr uk vi zh".split(" ");
  function spoken(p) {
    const lang = intlLang(), name = new Intl.DisplayNames([lang], { type: "language" });
    const mine = [lang, ...navigator.languages].map((l) => l.split("-")[0]).filter((l, i, all) => SPOKEN.includes(l) && all.indexOf(l) === i);
    const rest = [...new Set([...SPOKEN, ...(p.language ? [p.language] : [])])].filter((l) => !mine.includes(l));
    const opts = [...mine, ...rest.sort((a, b) => name.of(a).localeCompare(name.of(b), lang))].map((v) => ({ v, name: name.of(v) }));
    const m = ui.menu([{ v: "", name: t("Automatic") }, ...opts], p.language || "", "", (v) => set({ language: v }));
    m.dataset.at = "language";
    m.setAttribute("aria-label", t("The language you speak"));
    return ui.row(t("The language you speak"), "", m);
  }

  function seldom() {
    const p = now.prefs;
    const [fold, body] = advFold({ cls: "sky-more", open: more, keep: (o) => { more = o; }, inner: "list prefs" });
    const say = el("textarea", "sky-say");
    say.rows = 3;
    say.value = p.instructions || "";
    say.placeholder = t("Such as: reply in short sentences, and ask before you buy anything");
    say.spellcheck = false;
    say.dataset.at = "say";
    say.setAttribute("aria-label", t("What it should always know"));
    say.onkeydown = (e) => e.stopPropagation();
    say.onblur = () => { if (say.value !== (now.prefs.instructions || "")) set({ instructions: say.value }); else draw(); };
    const told = ui.row(t("What it should always know"), t("Told to it at the start of each session"), say);
    told.classList.add("sky-tall");

    const where = el("div", "val sky-folder");
    if (p.folder) {
      const at = el("span", "sky-path", p.folder);
      at.title = p.folder;
      const no = el("button", "key-clear");
      no.type = "button";
      no.title = t("Clear");
      no.setAttribute("aria-label", t("Clear"));
      no.dataset.at = "nofolder";
      no.append(svg(CROSS, 10, 2));
      no.onclick = () => set({ folder: "" });
      where.append(at, no);
    }
    const choose = ui.button(t("Choose…"), () => set({ chooseFolder: true }));
    choose.dataset.at = "folder";
    where.append(choose);

    const see = t("Let it see Skydive's window");
    const sees = ui.toggle(!!p.seeComposer, see, (v) => set({ seeComposer: v }, true));
    sees.dataset.at = "see";

    const past = t("Remember earlier sessions"), keeps = el("div", "val");
    if (now.kept) {
      const forget = ui.button(t("Forget"), async () => {
        if (await confirmAction(t("Forget earlier sessions?"), t("What every model remembers of them is deleted from this Mac, for good."), t("Forget")))
          call("/api/skydive/forget", {}).then(take, statusTErr);
      });
      forget.dataset.at = "forget";
      keeps.append(forget);
    }
    const recalls = ui.toggle(!p.noMemory && !now.wordsOff, past, (v) => set({ noMemory: !v }, true));
    recalls.disabled = !!now.wordsOff;
    recalls.dataset.at = "past";
    keeps.append(recalls);
    const save = ui.button(t("Save"), async () => {
      save.disabled = true;
      try { status(t("Saved to {path}", await call("/api/skydive/diagnostics", {})), "ok", 4000); } catch (e) { statusTErr(e); }
      save.disabled = false;
    });
    save.dataset.at = "diagnostics";
    body.append(told, ...(p.by ? [spoken(p)] : []),
      ui.row(t("Where it saves files"), t("Unless you name another folder"), where),
      ui.row(see, t("Off, the window is left out of the picture"), sees),
      ui.row(past, now.wordsOff ? t("Off, as Show request content is off in Settings") : t("What you asked and what it did, kept on this Mac for 30 days"), keeps),
      ui.row(t("Diagnostic file"), t("Each step and when it was taken, without pictures, words or names"), save));
    return fold;
  }

  // ---- drawing

  // the switch stays as it is while the rest is drawn again, so it slides
  let sw = null, of = "";
  function head() {
    const by = now.prefs?.by, say = by ? t("Let {model} use this Mac", { model: now.byName || by }) : t("Let ChatGPT use this Mac");
    sw = ui.toggle(now.on, say, (on) => {
      call("/api/skydive/on", { on }).then((a) => { take(a); look(); }, (e) => { statusTErr(e); draw(true); });
    });
    sw.dataset.at = "on";
    of = by || "";
    const list = el("div", "list prefs");
    list.append(ui.row(say, by ? t("It sees the screen, moves the mouse and types, as you ask it to. Each step sends it a picture of the screen.")
      : t("It sees the screen, moves the mouse and types, as you ask it to. This uses your ChatGPT allowance. OpenAI hasn't said that other apps may do this."), sw));
    return list;
  }

  const shows = () => JSON.stringify([now.on, now.shortcut, now.shortcutTaken, now.prefs, now.byName, now.readsPictures, now.kept, now.wordsOff, models.length, now.view?.displays, now.accounts, missing(), [...tried], rec, now.own, stale()]);
  function draw(again) {
    const box = $("#skyPage");
    if (!box || !now) return;
    // a text being written isn't taken away; it draws once it is left
    if (box.contains(document.activeElement) && document.activeElement.tagName === "TEXTAREA" && !again) return;
    if (!now.available) {
      box.replaceChildren(el("p", "usage-note", t("This window needs magpie's Mac app")));
      drawn = "";
      return;
    }
    const key = shows();
    if (key === drawn && !again) return;
    const fresh = !sw || !box.contains(sw) || sw.getAttribute("aria-checked") !== String(now.on) || of !== (now.prefs?.by || "");
    drawn = key;
    const had = box.contains(document.activeElement) ? document.activeElement.dataset.at || document.activeElement.dataset.seg : null;
    const parts = [fresh ? head() : box.firstElementChild];
    if (now.on) {
      if (missing().length) {
        parts.push(title(t("macOS has to allow this first")), lacks(),
          el("p", "usage-note", now.own ? t("System Settings lists it as \"magpie Skydive\".")
            : t("macOS gives this to magpie, so what magpie starts, such as agents, can do it too.")));
      }
      if (stale()) parts.push(gives());
      parts.push(title(t("How it works for you")), choices(), seldom());
    }
    if (!now.on && stale()) parts.push(gives());
    parts.push(el("p", "usage-note", !now.prefs?.by ? t("With masking on, what you type is masked. The screen and your voice aren't.")
      : now.readsPictures ? t("With masking on, private text is masked in what you type and in the pictures of the screen. Your voice isn't.")
        : t("With masking on, what you type is masked. The pictures of the screen and your voice aren't.")));
    box.replaceChildren(...parts);
    if (had != null) [...box.querySelectorAll("[data-at], [data-seg]")].find((x) => (x.dataset.at || x.dataset.seg) === had)?.focus({ preventScroll: true });
  }
  function title(text) {
    const h = el("div", "row-head");
    h.append(el("span", "label", text));
    return h;
  }

  return { open, leave, relang() { sw = null; draw(true); } };
})();
