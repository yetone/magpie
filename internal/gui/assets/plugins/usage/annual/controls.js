import { clamp, escaped, fmt, gaps, icon, pad } from "./common.js";
import { dollars } from "./routing.js";

export function controls(player) {
  const { $, $$, art, close, raw, reduce, root, seriesNames, show, signal, ui, view } = player;
  const { abs, floor } = Math;
  const { annualClock, book, memoryFirst, profile, stamp, total, totalsOf } = player.values;

  let playing = false,
    showStart = 0,
    showTime = 0,
    holdAt = -1,
    stagedFX = -1,
    tickText = "";
  const elapsedShow = () => (playing ? clamp((performance.now() - showStart) / 1000, 0, player.pages.duration) : showTime);
  function syncTransport() {
    const b = $("#transport");
    b.innerHTML = icon(playing ? "pause" : "play", 15) + "<span></span>";
    b.setAttribute("aria-label", playing ? t("Pause") : t("Play recap"));
    b.title = b.getAttribute("aria-label");
    b.setAttribute("aria-pressed", String(playing));
    tickText = "";
    updateTime();
    if (view.page === "calls" && $("#listen")) $("#listen").hidden = playing;
  }
  function updateTime() {
    const t = floor(elapsedShow()),
      stamp = floor(t / 60) + ":" + pad(t % 60);
    if (stamp !== tickText) {
      tickText = stamp;
      if ($("#transport span")) $("#transport span").textContent = stamp + " / " + player.pages.durationLabel;
    }
    const b = $('.pip[aria-current="step"]');
    if (b) {
      const pos = elapsedShow() - (player.pages.cuts[view.page] || 0),
        len = player.pages.sceneEnd(view.page) - (player.pages.cuts[view.page] || 0);
      b.style.setProperty("--complete", (playing || holdAt >= 0 ? clamp(pos / len) * 100 : 100) + "%");
    }
  }
  function playAuto() {
    if (view.page === "share" || playing || signal.aborted) return;
    if (player.sound.pulse) player.sound.stopPulse();
    if (player.sound.soundOn && player.sound.unlock()) for (const key of player.sound.tracks) player.sound.loadTrack(key).catch(() => {});
    if (view.page === "cover") {
      showTime = 0;
      go(view.stepList[1], true);
    }
    if (holdAt >= 0) {
      const delay = performance.now() - holdAt;
      player.drawing.transitionAt += delay;
      player.drawing.startedAt += delay;
      for (const a of $("#copy").getAnimations({ subtree: true })) if (a.playState === "paused") a.play();
    }
    holdAt = -1;
    playing = true;
    player.sound.began = true;
    showStart = performance.now() - 1000 * showTime;
    syncTransport();
    player.sound.startBed(showTime);
    player.drawing.wake();
  }
  function pauseAuto(freeze = true) {
    if (!playing) return;
    showTime = elapsedShow();
    playing = false;
    player.sound.stopBed(true);
    player.sound.hushEffects();
    if (freeze && view.page !== "share") {
      holdAt = performance.now();
      for (const a of $("#copy").getAnimations({ subtree: true })) if (a.playState === "running") a.pause();
    }
    syncTransport();
    player.drawing.wake();
  }
  function unfreeze() {
    if (holdAt < 0) return;
    for (const a of $("#copy").getAnimations({ subtree: true })) if (a.playState === "paused") a.finish();
    player.drawing.transitionAt = performance.now() - 2900;
    player.drawing.fromArt = null;
    holdAt = -1;
  }
  function tickShow(t) {
    if (!playing) return;
    showTime = elapsedShow();
    if (showTime >= player.pages.duration) {
      playing = false;
      player.sound.stopBed();
      player.sound.hushEffects();
      holdAt = -1;
      syncTransport();
      if (view.page === "share" && !player.recording.clip) player.studio.fitCard(true);
      return;
    }
    let next = Object.keys(player.pages.cuts).findLast((k) => showTime >= player.pages.cuts[k]);
    if (next && next !== view.page) go(next, true);
    updateTime();
  }
  function go(next, auto = false) {
    if (!player.pages.pages().includes(next) || view.page === next) return;
    const seek = playing && !auto && next !== "cover";
    if (!auto && !seek) pauseAuto(false);
    holdAt = -1;
    if (!auto) showTime = player.pages.cuts[next] || 0;
    if (seek) showStart = performance.now() - 1000 * showTime;
    const was = view.page,
      motion = player.studio.takeoff(next);
    $("#toast").classList.remove("on");
    player.sound.stopPulse();
    player.recording.stopClip();
    if (next === "share") player.composition.cardDark = view.dark;
    if (was === "share") player.studio.leaveStudio();
    player.activity.focusHour = -1;
    view.page = next;
    player.pages.updateChrome();
    player.sound.changeAudio(next, was, auto);
    if (seek) player.sound.startBed(showTime, true);
    stagedFX = -1;
    if (view.page === "share") {
      player.drawing.clearFlight();
      player.studio.showStudio();
      player.studio.land(motion);
      player.drawing.wake();
    } else {
      player.pages.updateCopy();
      syncTransport();
      player.drawing.setResolution();
      if (was === "share") {
        player.drawing.startedAt = player.drawing.transitionAt = performance.now();
        player.drawing.fromArt = null;
        player.drawing.wake();
      } else player.drawing.morph();
    }
    // The cover button and progress marks are replaced on each move.
    // Keep arrow/space navigation inside this year after focus disappears.
    if (!root.activeElement?.getClientRects().length) $("#shell").focus({ preventScroll: true });
  }
  function move(dir) {
    const k = view.stepList.indexOf(view.page) + dir;
    if (k >= 0 && k < view.stepList.length) go(view.stepList[k]);
  }
  function writeCounts() {
    const r = profile.routing;
    $("#routeNote").hidden = !raw.routing;
    const parts = [
      ...(player.composition.costKnown()
        ? [[t("Estimated cost") + " (USD)", player.composition.money(profile.billing.cents, true, locale)]]
        : []),
      ...(profile.billing.unpriced ? [[t("Unpriced calls"), fmt(profile.billing.unpriced)]] : []),
      ...(r.calls
        ? [
            [t("Comparable calls"), fmt(r.calls)],
            [t("Priciest model in group"), dollars(r.alone)],
            [t("With routing"), dollars(r.cost)],
            [t("Routing savings"), dollars(r.net)],
          ]
        : []),
      ...(r.unpriced ? [[t("Unpriced routed calls"), fmt(r.unpriced)]] : []),
      [t("Token usage") + (view.withCache ? " · " + t("incl. cache") : ""), fmt(total())],
      [t("Active days"), fmt(profile.days)],
      [t("Model calls"), fmt(profile.calls)],
      [t("Input"), fmt(profile.in)],
      [t("Output"), fmt(profile.out)],
      [t("Cache read"), fmt(profile.read)],
      [t("Cache write"), fmt(profile.write)],
      // Sessions not read yet aren't none.
      ...(raw.activityPending
        ? []
        : [
            [t("Local sessions"), fmt(book.sessions)],
            ...["messages", "tool", "mcp", "skill"].map((k) => [seriesNames[k], fmt(totalsOf[k])]),
          ]),
      ...(memoryFirst >= 0
        ? ["searches", "found", "recalled", "created", "updated", "cleaned"].map((k) => [seriesNames[k], fmt(totalsOf[k])])
        : []),
      ...(annualClock ? [[t("Peak hours"), annualClock.label]] : []),
    ];
    $("#periodNote").textContent =
      raw.to +
      (memoryFirst >= 0 ? " · " + t("Memory since {day}", { day: stamp(memoryFirst) }) : "") +
      gaps(raw)
        .map((text) => " · " + text)
        .join("");
    $("#exact").innerHTML = parts
      .map(([key, value]) => "<div><span>" + escaped(key) + "</span><strong>" + escaped(value) + "</strong></div>")
      .join("");
  }
  function settings() {
    if (playing) pauseAuto();
    if (player.sound.pulse) player.sound.stopPulse();
    if (view.page === "share") player.recording.stopClip();
    writeCounts();
    $("#cacheOption").setAttribute("aria-checked", String(view.withCache));
    $("#cacheOption").disabled = !profile.cache || (!profile.in && !profile.out);
    $("#motionOption").setAttribute("aria-checked", String(view.still));
    $("#info").showModal();
  }
  function setMotion(v) {
    view.still = v;
    ui.dataset.still = v ? "yes" : "no";
    $("#motionOption").setAttribute("aria-checked", String(view.still));
    if (view.still) {
      player.drawing.clearFlight();
      player.recording.stopClip();
      player.studio.finishLanding();
    }
    player.drawing.wake();
  }
  function flipCache() {
    unfreeze();
    view.withCache = !view.withCache;
    writeCounts();
    $("#cacheOption").setAttribute("aria-checked", String(view.withCache));
    if (view.page === "share") {
      player.studio.syncOptions();
      player.studio.renderCard();
      return;
    }
    if (view.page === "tokens" || view.page === "rank") {
      const hasFocus = root.activeElement === $("#toggleCache");
      player.pages.updateCopy(false);
      player.calendar.populateRail();
      player.drawing.morph(true);
      if (hasFocus) $("#toggleCache").focus({ preventScroll: true });
      player.sound.cue("sweep", 0.46, view.withCache ? 1.44 : 1.06);
    }
  }
  $("#info").addEventListener("click", (e) => {
    if (e.target === $("#info")) $("#info").close();
  });
  $("#cacheOption").onclick = flipCache;
  $("#motionOption").onclick = () => setMotion(!view.still);
  // Settings can reduce motion even when the system allows it. The
  // window's stylesheet switch doesn't reach inside the player's shadow.
  const followMotion = () => setMotion(calm());
  reduce.addEventListener?.("change", followMotion, { signal });
  const motionChanges = new MutationObserver(followMotion);
  motionChanges.observe(document.documentElement, { attributes: true, attributeFilter: ["data-motion"] });
  $("#closeInfo").onclick = () => $("#info").close();
  $("#settings").onclick = $("#profiles").onclick = settings;
  $("#tone").onclick = () => {
    view.dark = !view.dark;
    player.drawing.updateTheme();
    if (view.page === "share") {
      player.composition.cardDark = view.dark;
      player.studio.syncOptions();
      player.studio.renderCard();
    }
  };
  $("#sound").onclick = player.sound.soundClick;
  $("#transport").onclick = () => (playing ? pauseAuto() : playAuto());
  $("#next").onclick = () => move(1);
  $("#prev").onclick = () => move(-1);
  $("#return").onclick = $("#home").onclick = () => go("cover");
  $("#toEntry").onclick = close;
  $("#skip").onclick = () => go("share");
  $("#trail").addEventListener("click", (e) => {
    const step = e.target.closest("[data-goto]");
    if (step) go(step.dataset.goto);
  });
  $("#copy").addEventListener("click", (e) => {
    const btn = e.target.closest("button");
    if (!btn) return;
    if (btn.dataset.year) {
      show(+btn.dataset.year);
      return;
    }
    if (btn.dataset.detail) player.activity.detailOf(btn.dataset.detail);
    else if (btn.id === "begin") playAuto();
    else if (btn.id === "manual") move(1);
    else if (btn.id === "listen") {
      unfreeze();
      player.sound.listen();
    } else if (btn.id === "toggleCache") flipCache();
    else if (btn.dataset.log && btn.dataset.log !== player.activity.logKey) player.activity.focusActivities(btn.dataset.log, false);
    else if (btn.dataset.memo && btn.dataset.memo !== player.activity.memoryKey) player.activity.focusActivities(btn.dataset.memo, true);
    else if (btn.dataset.kind && btn.dataset.kind !== view.kind) {
      unfreeze();
      view.kind = btn.dataset.kind;
      player.pages.updateCopy(false);
      player.calendar.populateRail();
      player.drawing.morph(true);
      $('#copy [data-kind="' + view.kind + '"]').focus({ preventScroll: true });
      player.sound.cue("sweep", 0.41, 1.36);
    }
  });
  $("#shell").addEventListener("keydown", (e) => {
    if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || e.target.closest?.("select,input,textarea") || $("dialog[open]")) return;
    if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
      e.preventDefault();
      if (!e.repeat) move(e.key === "ArrowLeft" ? -1 : 1);
    }
    if (e.key === " " && !e.target.closest("button")) {
      e.preventDefault();
      if (!e.repeat) playing ? pauseAuto() : playAuto();
    }
    if (e.key === "Home") go("cover");
    if (e.key === "Escape") {
      e.preventDefault();
      close();
    }
    if (e.key === "End") go("share");
    if (e.key === "m" || e.key === "M") player.sound.soundClick();
  });
  let touch = null;
  $("#shell").addEventListener(
    "touchstart",
    (e) => {
      if (
        (e.target === art && ["cover", "days", "calls", "routing", "tools", "memory", "habits"].includes(view.page)) ||
        e.touches.length !== 1 ||
        e.target.closest('button,dialog,input,select,[role="switch"]')
      ) {
        touch = null;
        return;
      }
      const p = e.touches[0];
      touch = { x: p.clientX, y: p.clientY, at: performance.now() };
    },
    { passive: true }
  );
  $("#shell").addEventListener(
    "touchcancel",
    () => {
      touch = null;
    },
    { passive: true }
  );
  $("#shell").addEventListener(
    "touchend",
    (e) => {
      if (!touch || !e.changedTouches.length) return;
      const p = e.changedTouches[0],
        x = p.clientX - touch.x,
        y = p.clientY - touch.y,
        t = performance.now() - touch.at;
      if (abs(x) > 65 && abs(x) > abs(y) * 1.65 && t < 700) move(x > 0 ? -1 : 1);
      touch = null;
    },
    { passive: true }
  );
  function start() {
    setMotion(view.still);
    player.sound.announceSound();
    player.drawing.updateTheme();
    player.pages.updateChrome();
    player.pages.updateCopy();
    player.drawing.startedAt = player.drawing.transitionAt = performance.now();
    player.drawing.fromArt = null;
    player.drawing.setResolution();
    $("#begin").focus({ preventScroll: true });
    player.drawing.wake();
  }
  function stop() {
    motionChanges.disconnect();
    playing = false;
    if (view.page === "share") player.studio.leaveStudio();
    player.recording.stopClip();
    player.sound.closeAudio();
    player.drawing.clearFlight();

    for (const box of $$("dialog[open]")) box.close();
  }

  return {
    get playing() {
      return playing;
    },
    elapsedShow,
    pauseAuto,
    get holdAt() {
      return holdAt;
    },
    unfreeze,
    syncTransport,
    get showTime() {
      return showTime;
    },
    get stagedFX() {
      return stagedFX;
    },
    set stagedFX(value) {
      stagedFX = value;
    },
    tickShow,
    start,
    stop,
  };
}
