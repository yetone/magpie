// Skydive's own window: what the user types or says goes to ChatGPT, or to
// another model of theirs, which works on this Mac's screen, and the empty
// field says how that goes. The session is magpie's (internal/skydive),
// told here by /api/skydive; the window is internal/gui/skydive_darwin.go's.
(() => {
  const $ = (id) => document.getElementById(id);
  const text = $("text");

  // the language as i18n.js picks it
  const query = new URLSearchParams(location.search);
  document.body.classList.toggle("glass", query.has("glass")); // there is some behind the page
  let words = {};
  function speak(set) {
    const sys = (navigator.language || "").toLowerCase(), asked = query.get("locale") || set || "system";
    const lang = asked !== "system" ? asked : /^zh-(tw|hk|mo|hant)\b/.test(sys) ? "zh-TW" : /^(zh|ja|de|ko)/.test(sys) ? sys.slice(0, 2) : "en";
    document.documentElement.lang = { zh: "zh-CN", ja: "ja-JP", de: "de-DE", ko: "ko-KR" }[lang] || lang;
    words = window.magpie.words[lang] || {};
  }
  speak(window.bootPrefs?.lang);
  const t = (s, vars = {}) => (words[s] ?? s).replace(/\{(\w+)\}/g, (all, k) => vars[k] ?? all);
  if (window.bootPrefs?.reduceMotion) window.holdStill?.(true);
  import("/wails/runtime.js").catch(() => null); // it drags the window

  const MOST = 8192; // skydive.MaxText, in bytes
  const BUSY = ["connecting", "working", "yielding", "reviewing"];
  let now = null; // the last state read
  let fault = null; // what was refused here, until the next thing asked
  let blocked = false; // the safety check stopped something, until then too
  let until = 0; // when a reviewed action goes ahead
  let reply = null; // another model's last words, and whether something was sent since
  let sent = []; // words no session has taken yet
  const tried = new Set(); // the permissions macOS was had ask for

  async function call(path, body) {
    const r = await fetch(path, { method: body ? "POST" : "GET", headers: { "X-Magpie-Skydive": "1", "Content-Type": "application/json" }, body: body && JSON.stringify(body) });
    const a = await r.json();
    if (!r.ok) throw new Error(a.error || r.statusText);
    return a;
  }

  // ask has the app do something and draws what came of it. Words half
  // written keep the keyboard here; else it goes back to the app in front.
  function ask(what, more) {
    if (what !== "status") fault = null; // that one is asked by itself, every few seconds
    return post("/api/skydive/do", { do: what, stay: !!text.value.trim(), ...more });
  }
  async function post(path, body) {
    try {
      take(await call(path, body));
      return true;
    } catch (e) {
      fault = String(e.message);
      draw();
      return false;
    }
  }

  function take(s) {
    if (now && s.view && now.view && s.view.seq < now.view.seq) return; // older than what is drawn
    const was = now?.view || {}, v = s.view || {}, began = live();
    if (v.state === "reviewing") until = performance.now() + (v.reviewMs || 0);
    if (v.checked !== was.checked || v.checking !== was.checking) blocked = !v.checking && v.checked === "blocked";
    now = s;
    // a session that ended by itself leaves it, for it may not be read yet
    if (v.state === "ready") {
      if (!other() || !v.label) reply = null;
      else if (reply?.text !== v.label) reply = { text: v.label };
    } else if (v.state !== "ended" || !["idle", "away"].includes(v.reason)) reply = null;
    if (s.look) dress(s.look);
    if (v.state === "ready" || v.state === "working") sent = [];
    if (v.state === "ended" && began && sent.length) { // it never began: they are the user's again
      if (v.error || v.reason) text.value = [...sent, text.value].filter(Boolean).join("\n");
      sent = [];
      grow();
    }
    draw();
  }

  // dress has the window look as Settings say now: it is kept while magpie
  // runs, so what boot.js gave it may be old. The accent and the contrast
  // are magpie's own stylesheet, as the other windows' (appearance.js).
  let worn = { theme: window.bootPrefs?.theme, key: window.bootPrefs?.look, still: !!window.bootPrefs?.reduceMotion, lang: window.bootPrefs?.lang };
  function dress(look) {
    const was = worn, root = document.documentElement;
    worn = look;
    if (look.theme !== was.theme && !query.get("theme")) {
      if (look.theme && look.theme !== "system") root.dataset.theme = look.theme;
      else delete root.dataset.theme;
    }
    if (look.still !== was.still) window.holdStill?.(look.still);
    if (look.lang !== was.lang) { speak(look.lang); drawn = ""; }
    window.desktopFonts?.apply(look);
    if (look.key !== was.key) paint();
  }
  let paints = 0;
  async function paint() {
    const n = ++paints;
    try {
      const { css } = await call("/api/appearance/css");
      if (n !== paints) return;
      let e = $("lookCSS");
      if (!e) document.head.append(e = Object.assign(document.createElement("style"), { id: "lookCSS" }));
      e.textContent = css || "";
    } catch { worn = { ...worn, key: null }; } // asked again with the next state
  }

  async function follow() {
    for (let wait = 500; ; ) {
      try {
        take(await call("/api/skydive" + (now?.view ? "?seen=" + now.view.seq : "")));
        wait = 500;
        if (now.view) continue;
      } catch { /* magpie is starting again, or the window is going */ }
      await new Promise((ok) => setTimeout(ok, wait));
      wait = Math.min(wait * 2, 8000);
    }
  }

  // other is the model chosen in ChatGPT's place, "" for ChatGPT: what it says
  // when it is done is the line's.
  const other = () => (now?.prefs?.by ? now.byName || now.prefs.by : "");
  const live = () => !["idle", "ended", "", undefined].includes(now?.view?.state);
  const lacks = () => [0, 1].filter((i) => now?.view?.grants && now.view.grants[i] !== 1);
  // untold: Skydive was on when no display chosen was the main one alone,
  // and the user hasn't been told that it is all of them now.
  const untold = () => !!now?.on && !!now.prefs && !now.prefs.display && !now.prefs.knowsAll;

  // ended is why there is no session any more, for one the user didn't end.
  function ended(v) {
    if (other()) {
      // the gateway's own words of that model, and why it can't
      if (v.reason === "refused" && v.error) return v.error.replace(/^HTTP \d+: /, "");
      if (["hangup", "closed"].includes(v.reason)) return t("The session ended");
      if (["usage", "connection"].includes(v.reason)) return t("The session ended: {why}", { why: v.error || v.reason });
    }
    const status = v.reason === "refused" ? +(/^HTTP (\d+)/.exec(v.error)?.[1] || 0) : 0;
    // magpie's own no to the account chosen on the Skydive page: signed out
    // since, resting or past its cap. No other is asked in its place.
    if (status && v.error.includes("X-Magpie-Account:")) return t("The ChatGPT account chosen for Skydive can't be used for now. Choose another on magpie's Skydive page.");
    if (v.reason === "usage" || status === 402 || status === 429) return t("Your ChatGPT allowance is used up for now");
    if (status === 404) return t("Skydive needs a ChatGPT account. Sign one in on magpie's Providers page.");
    if (status === 401 || status === 403) return t("ChatGPT didn't open a session: this account's plan or region may not have Skydive");
    switch (v.reason) {
      case "": case undefined: case "permission": return "";
      case "hangup": case "closed": return t("ChatGPT ended this session");
      case "idle": return t("Ended, as nothing was asked for a while");
      case "away": return t("Ended, as this Mac was locked or went to sleep");
      case "crashed": return t("Skydive stopped by itself. Ask again to start it.");
      case "connection": return t("The connection to ChatGPT was lost. Skydive needs UDP port 3478 or TCP port 443.");
      case "capture": return t("The screen could not be shown");
    }
    return t("The session ended: {why}", { why: v.error || v.reason });
  }

  // line is what there is to say, null for nothing, and how: "told" is a few
  // words, in the empty field's place; an answer ("said"), a question ("ask")
  // and what went wrong ("bad") have a line of their own under it. The answer
  // can ask something, so it is there until what is typed under it is sent.
  function line(v) {
    if (fault) return ["bad", fault];
    if (now && !now.available) return ["bad", t("This window needs magpie's Mac app")];
    if (v.state === "reviewing") return ["ask", v.label || t("Skydive is about to do this")];
    if (v.checking) return ["told", t("Checking that this is safe…")];
    if (blocked && live()) return ["bad", v.checkedSaid ? t("ChatGPT's safety check stopped this: {why}", { why: v.checkedSaid }) : t("ChatGPT's safety check stopped this")];
    if (v.trouble && live()) {
      if (v.trouble === "microphone" || v.troubleSaid === "microphone") return ["bad", t("The microphone can't be used")];
      // another model is given the user's words, which a third writes down
      if (v.trouble === "unheard") return ["bad", v.troubleSaid ? t("What you said wasn't understood: {why}", { why: v.troubleSaid.replace(/^HTTP \d+: /, "") }) : t("None of your models turns speech into text, so type it here")];
      return ["bad", v.troubleSaid || v.trouble];
    }
    const said = reply && !reply.past && ["said", reply.text];
    switch (v.state) {
      case "connecting": return ["told", other() ? t("Connecting…") : t("Connecting to ChatGPT…")];
      case "working": return ["told", v.label || t("Working on it…")];
      case "yielding": return ["told", t("You're in control")];
      case "paused":
        if (v.reason === "usage") return ["ask", t("Half of your allowance is used. Keep going?")];
        if (v.reason === "stopped") return ["told", t("Stopped. What next?")];
        return ["told", t("Skydive is paused")];
      case "ready": return said || ["told", !v.voice ? t("Ready for the next task") : v.muted ? t("Your voice is muted") : t("Listening to you…")];
      case "ended":
        if (reply) return said || null;
        return ended(v) ? ["bad", ended(v)] : null;
    }
    return null;
  }

  // name gives a button its name, seen when the pointer rests on it.
  function name(b, s) {
    if (b.title === s) return;
    b.title = s;
    b.setAttribute("aria-label", s);
  }
  // put changes an element's words, only when they are others: the line is
  // read out as it changes.
  function put(e, s) {
    if (e.textContent !== s) e.textContent = s;
  }

  function draw() {
    const v = now?.view || {}, on = live(), busy = BUSY.includes(v.state), typed = !!text.value.trim(), had = document.activeElement;
    const mic = $("mic"), go = $("go"), model = other();
    const l = line(v), told = l?.[0] === "told" ? l[1] : "";
    const review = v.state === "reviewing", paused = v.state === "paused", asks = review || (paused && v.reason === "usage");
    mic.className = "ic" + (on && v.voice ? (v.muted ? " off" : " on") : "");
    name(mic, !on || !v.voice ? t("Talk to Skydive") + " (⌘D)" : v.muted ? t("Let Skydive hear you") : t("Mute your voice"));

    // one place at the end of the row, for what can be done next
    const next = typed ? "send" : busy ? "stop" : paused && !asks ? "resume" : "";
    go.hidden = !next;
    go.className = "ic go " + next + (v.checking || ["connecting", "working"].includes(v.state) ? " busy" : "");
    name(go, next === "stop" ? t("Stop this task") + " (esc esc)" : next === "resume" ? t("Keep going") + " (⏎)" : t("Give it to Skydive") + " (⏎)");
    $("end").hidden = !on || busy || typed;
    $("set").hidden = on || typed;
    $("wipe").hidden = !on || !v.shows || review;
    const used = on && v.used >= 0 ? Math.floor(v.used) : -1;
    $("used").hidden = used < 40 || review; // half of it is where it is asked whether to go on
    put($("used"), used + "%");
    $("used").title = t("{n}% of this account's allowance is used", { n: used });

    const task = on && v.voice && !v.muted ? t("Say it, or type here") : busy || asks ? t("Add to the task") : model || on ? t("What should {model} do?", { model: model || "ChatGPT" }) : t("What should ChatGPT do on this Mac?");
    if (text.getAttribute("aria-label") !== task) text.setAttribute("aria-label", task);
    if (text.placeholder !== (told || task)) {
      const first = !text.placeholder;
      text.placeholder = told || task;
      if (!first && !text.value) text.animate([{ opacity: .3 }, { opacity: 1 }], { duration: 180, easing: "cubic-bezier(.23, 1, .32, 1)" });
    }
    text.title = told; // the name of a step can be long

    $("line").hidden = !l;
    if (l) {
      $("line").className = "line " + l[0];
      const box = $("say").parentElement, anew = $("say").textContent !== l[1];
      put($("say"), l[1]);
      // a long answer scrolls, with the keyboard as well
      if (anew) box.scrollTop = 0;
      if (box.scrollHeight > box.clientHeight + 1 && l[0] === "said") box.tabIndex = 0;
      else box.removeAttribute("tabindex");
      $("say").title = v.state === "ended" && l[0] === "bad" && v.error !== l[1] ? v.error || "" : "";
    }
    $("yes").hidden = !asks;
    put($("yes"), review ? t("Do it now") : t("Keep going"));
    $("no").hidden = !review;
    put($("no"), t("Don't do it"));
    name($("wipe"), t("Wipe its drawings"));
    name($("end"), t("End the session"));
    name($("set"), t("Skydive's settings"));
    name($("away"), t("Put this window away"));
    needs();
    tell();
    tick();
    if (had?.closest("[hidden]")) text.focus(); // the button that had the keyboard went
  }

  // tell says so where there is more than one, until it is answered.
  const main = () => (now?.view?.displays || []).find((d) => d.main);
  function tell() {
    $("tell").hidden = !untold() || !main() || now.view.displays.length < 2 || !!lacks().length;
    put($("tell").firstElementChild, t("Skydive now sees all your displays, not just the main one"));
    put($("one"), t("Main display only"));
    put($("all"), t("All displays"));
  }
  function told(patch) {
    fault = null;
    text.focus();
    return post("/api/skydive/prefs", patch);
  }

  // tick counts down to a reviewed action.
  let ticks = 0;
  function tick() {
    clearTimeout(ticks);
    const on = now?.view?.state === "reviewing" && !fault;
    $("left").hidden = !on;
    if (!on) return;
    const left = until - performance.now();
    put($("left"), t("in {n} s", { n: Math.max(0, Math.ceil(left / 1000)) }));
    if (left > 0) ticks = setTimeout(tick, left % 1000 || 1000);
  }

  // needs lists the permissions macOS still has to be given: the screen and
  // the mouse always, the microphone once it was refused.
  let drawn = "";
  function needs() {
    const v = now?.view || {}, g = v.grants || [], less = lacks();
    const rows = [["screen", t("See this Mac's screen")], ["mouse", t("Use the mouse and the keyboard")], ["mic", t("Hear you talk")]]
      .map(([id, say], i) => ({ id, say, i, ok: g[i] === 1 }))
      .filter((r) => (r.i < 2 ? less.length : g[2] === 0 && (v.trouble === "microphone" || v.troubleSaid === "microphone")));
    const key = JSON.stringify([rows, [...tried]]);
    if (key === drawn) return;
    drawn = key;
    const box = $("needs"), had = document.activeElement?.closest?.(".need")?.dataset.id;
    box.hidden = !rows.length;
    box.replaceChildren(...rows.map((r) => {
      const row = document.createElement("div"), say = document.createElement("span");
      row.className = "need";
      row.dataset.id = r.id;
      say.textContent = r.say;
      row.append(say);
      if (r.ok) {
        row.insertAdjacentHTML("beforeend", '<svg viewBox="0 0 20 20" width="16" height="16" role="img"><path fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" d="M4.5 10.5l3.5 3.5 7.5-8"/></svg>');
        row.lastChild.setAttribute("aria-label", t("macOS allows this"));
        return row;
      }
      // macOS asks once; after a no, it is given in System Settings
      const b = document.createElement("button"), again = tried.has(r.i) || r.i === 2;
      b.className = "act";
      b.textContent = again ? t("Open System Settings to allow") : t("Let macOS ask");
      b.onclick = () => { tried.add(r.i); ask(again ? "pane" : "ask", { which: r.i, stay: true }); };
      row.append(b);
      return row;
    }));
    if (had) box.querySelector(`[data-id="${had}"] button`)?.focus();
    look();
  }

  // while one is missing and the window shows, it is asked again
  let looks = 0;
  function look() {
    clearTimeout(looks);
    if (!$("needs").hidden && !live()) looks = setTimeout(async () => {
      if (!document.hidden && now?.shown !== false) await ask("status", { stay: true });
      look();
    }, 3000);
  }

  async function send() {
    const s = text.value.trim();
    if (!s) return;
    if (new TextEncoder().encode(s).length > MOST) {
      fault = t("This is too long for one message. Send it in parts.");
      return draw();
    }
    if (!live() && lacks().length) return ask("status", { stay: true }); // the list under it says what is missing
    text.value = "";
    grow();
    blocked = false;
    const read = reply || {};
    read.past = true;
    if ($("line").classList.contains("said")) $("line").hidden = true; // with the words, not once they are taken
    const first = !live();
    if (first) sent.push(s);
    if (await ask("text", { text: s })) return;
    sent = sent.filter((w) => w !== s);
    read.past = false; // nothing was asked
    text.value = text.value ? s + "\n" + text.value : s;
    grow();
    draw();
  }

  // grow makes the field as tall as its words, up to six lines.
  function grow() {
    text.style.height = "36px";
    const tall = text.scrollHeight;
    text.style.height = Math.min(tall, 156) + "px";
    text.style.overflowY = tall > 156 ? "auto" : "hidden";
    // with nothing in it to select, the field drags the window
    text.style.setProperty("--wails-draggable", text.value ? "no-drag" : "drag");
  }

  const talk = () => {
    const v = now?.view || {}, on = !live() || !v.voice || v.muted || v.state === "paused";
    return ask("voice", on ? { on } : { on, stay: true }); // back to typing, the keyboard stays
  };

  // the session connects while the words are typed; one that waited too long
  // for them is gone, and another is asked for
  let ahead = 0;
  function typed() {
    fault = null; grow(); draw();
    if (live() || !now?.on || !text.value.trim() || Date.now() - ahead < 30e3) return;
    ahead = Date.now();
    call("/api/skydive/do", { do: "ahead" }).catch(() => {}); // the words have it connect if this can't
  }
  text.addEventListener("input", typed);

  // the up arrow brings back what was typed before, and the down arrow what
  // came after it, as in a terminal: from where the words begin, and from
  // the end of what was brought back while it is as it was
  let past = [], at = -1, draft = "", going = Promise.resolve();
  const back = () => at >= 0 && text.value === past[at];
  const turns = (up) => {
    const c = text.selectionStart;
    return c === text.selectionEnd && ((up && !c) || (back() && c === text.value.length));
  };
  async function turn(up) {
    if (!turns(up)) return;
    if (!back()) {
      const l = (await call("/api/skydive/typed").catch(() => null))?.typed || [];
      if (!turns(up)) return; // typed in meanwhile
      past = l; at = -1; draft = text.value;
    }
    const to = at + (up ? 1 : -1);
    if (to >= past.length) return;
    at = to;
    text.value = at < 0 ? draft : past[at];
    text.setSelectionRange(text.value.length, text.value.length);
    typed();
    text.scrollTop = text.scrollHeight;
  }
  text.addEventListener("keydown", (e) => {
    // the Return that ends a word in an input method isn't one to send
    if (e.shiftKey || e.isComposing || e.keyCode === 229) return;
    const up = e.key === "ArrowUp";
    if ((up || e.key === "ArrowDown") && !e.altKey && !e.metaKey && !e.ctrlKey && turns(up)) {
      e.preventDefault();
      going = going.then(() => turn(up));
    }
    if (e.key !== "Enter") return;
    e.preventDefault();
    if (text.value.trim()) send();
    else if (now?.view?.state === "paused") ask("resume");
  });
  addEventListener("keydown", (e) => {
    if (e.isComposing || e.keyCode === 229) return;
    if (e.metaKey && e.code === "KeyD") { e.preventDefault(); talk(); }
    // the answer was scrolled or marked to be copied: what is typed next is
    // the field's all the same
    if (e.key.length === 1 && e.key !== " " && !e.metaKey && !e.ctrlKey && !e.altKey && !document.activeElement?.closest("textarea, button")) text.focus();
    // with a session on, Escape twice stops it, seen by magpie itself
    if (e.key === "Escape" && !live()) { e.preventDefault(); ask("hide"); }
  });
  $("say").parentElement.addEventListener("click", () => { if (getSelection().isCollapsed) text.focus(); });
  $("mic").onclick = () => {
    const v = now?.view || {};
    if (live() && v.voice && v.state !== "paused") ask("mute", { on: !v.muted });
    else ask("voice", { on: true });
  };
  $("go").onclick = () => {
    const state = now?.view?.state;
    if (text.value.trim()) send();
    else ask(state === "paused" ? "resume" : state === "connecting" ? "end" : "stop");
  };
  $("yes").onclick = () => ask(now?.view?.state === "reviewing" ? "approve" : "resume");
  $("no").onclick = () => ask("reject");
  $("wipe").onclick = () => ask("clear");
  $("end").onclick = () => ask("end");
  $("set").onclick = () => ask("page");
  $("away").onclick = () => ask("hide");
  $("one").onclick = () => told({ display: main().id });
  $("all").onclick = () => told({ knowsAll: true });

  // How loud the user is heard, 0 to 1, is told as it changes, while the
  // window shows. As long as it isn't 0 a ring goes out from the microphone
  // every so often, the farther and the clearer the louder: a line and no
  // more, round as the window's end is, and faint by the words. Whoever wants no
  // motion has the microphone's ground answer instead (window.css).
  const EVERY = 400, LASTS = 1500; // ms: five rings are enough
  let loud = 0, next = 0, nth = 0;
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  function ripple() {
    next = 0;
    const mic = $("mic");
    if (!loud || document.hidden || !mic.classList.contains("on") || still.matches || document.documentElement.dataset.motion === "reduce") return;
    const rings = mic.getElementsByClassName("ring");
    rings[nth++ % rings.length].animate([
      { transform: "scale(.4)", opacity: .5 + loud * .5 }, // the button's own size
      { transform: "scale(.64)", opacity: .25 + loud * .25, offset: .4 }, // the window's edge
      { transform: `scale(${.8 + loud * .4})`, opacity: 0 },
    ], LASTS);
    next = setTimeout(ripple, EVERY);
  }
  window.skydiveLoud = (level) => {
    loud = level;
    $("mic").style.setProperty("--loud", level);
    if (!next) ripple();
  };
  // the window says when it is shown
  window.skydiveShown = () => {
    window.skydiveLoud(0); // as it was when the window was put away
    text.focus();
    if (!live() && (!now?.view?.grants || lacks().length || untold())) ask("status", { stay: true });
  };

  let tall = 0;
  new ResizeObserver(() => {
    const h = Math.ceil($("sky").getBoundingClientRect().height);
    if (h && h !== tall) call("/api/skydive/do", { do: "fit", height: (tall = h) }).catch(() => (tall = 0));
  }).observe($("sky"));

  grow();
  draw();
  follow();
  window.skydiveShown();
})();
