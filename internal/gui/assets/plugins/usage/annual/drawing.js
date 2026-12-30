import { TAU, callsText, clamp, fmt, mix, pad, portion, smooth } from "./common.js";
import { waveformRange } from "./report.js";
import { dollars, routingChart } from "./routing.js";

export function drawing(player) {
  const { $, $$, art, ctx, seriesNames, signal, ui, view } = player;
  const { PI, abs, cos, floor, max, min, pow, round, sin, sqrt } = Math;
  const { N, activeMonths, annualClock, book, dates, firstOf, groups, hourTotal, memoryFirst, peakOf, profile, shortDate } = player.values;

  const hand = { x: 0, y: 0, xx: 0, yy: 0, rot: 0, tilt: 0, drag: false, startX: 0, startY: 0 };
  let current = player.curves.blank(),
    target = player.curves.blank(),
    fromArt = null,
    transitionAt = 0,
    startedAt = performance.now(),
    time = 0,
    lastFrame = 0,
    frameId = 0,
    cssSize = 0,
    ink = "#f6f6f6",
    paper = "#0b0b0b";
  const SIZE = 556;
  const routing = profile.routing.show ? routingChart(player) : null;
  function updateTheme() {
    ui.dataset.mode = view.dark ? "dark" : "light";
    ink = view.dark ? "#f6f6f6" : "#101010";
    paper = view.dark ? "#0b0b0b" : "#fafafa";
    const btn = $("#tone");
    btn.title = view.dark ? t("Light mode") : t("Dark mode");
    btn.setAttribute("aria-label", btn.title);
    wake();
  }
  function setResolution() {
    const w = art.getBoundingClientRect().width;
    if (w < 1) return;
    cssSize = w;
    const px = min(1800, round(w * min(3, max(1.65, devicePixelRatio || 1))));
    if (art.width !== px || art.height !== px) {
      art.width = px;
      art.height = px;
    }
  }
  function wake() {
    if (!frameId && !document.hidden && !signal.aborted) frameId = requestAnimationFrame(draw);
  }
  const subText = (str, x, y, size = 14, b = 480, a = 0.64, align, mono) => player.curves.inkText(ctx, ink, str, x, y, size, b, a, align, mono);
  function guide(x, y, w, h, alpha = 0.24) {
    ctx.beginPath();
    ctx.moveTo(x, y);
    ctx.lineTo(x + w, y + h);
    ctx.strokeStyle = ink;
    ctx.lineWidth = 0.9;
    ctx.globalAlpha = alpha;
    ctx.stroke();
    ctx.globalAlpha = 1;
  }
  const flight = $("#flight"),
    pen = flight.getContext("2d");
  let flightInfo = null;
  function clearFlight() {
    if (flightInfo) {
      pen.clearRect(0, 0, flight.width, flight.height);
      flightInfo = null;
    }
  }
  function pathsInFlight(age) {
    if (view.still || age < 0.02 || age > 1.78 || player.figures.mergeSmall || view.page === "share") {
      clearFlight();
      return;
    }
    if (!flightInfo) {
      const b = $("#shell").getBoundingClientRect(),
        r = art.getBoundingClientRect(),
        dpr = min(2, devicePixelRatio || 1);
      const months = $$(".cell").map((c) => c.getBoundingClientRect());
      flight.width = b.width * dpr;
      flight.height = b.height * dpr;
      pen.setTransform(dpr, 0, 0, dpr, 0, 0);
      let starts = [];
      for (let i = 0; i < N; i++) {
        const m = dates[i].month - 1,
          rect = months[m],
          u = dates[i].d / 31;
        starts.push({
          x: rect.x + rect.width * (0.08 + 0.84 * u) - b.left,
          y: rect.bottom - b.top - 9 - mix(1, 17, profile.spectrum[i]),
          delay: m * 0.051 + u * 0.18,
        });
      }
      flightInfo = { b, starts, x: r.left + r.width * 0.5 - b.left, y: r.top + r.height * 0.5 - b.top, S: r.width / SIZE };
    }
    const { b, starts, x, y, S } = flightInfo;
    pen.clearRect(0, 0, b.width, b.height);
    pen.lineCap = "round";
    pen.strokeStyle = ink;
    for (let i = 0; i < N; i++) {
      if (view.page === "habits" || !player.calendar.railSignal(i)) continue;
      const s = starts[i],
        q = (age - s.delay) / 0.98;
      if (q <= 0 || q >= 1) continue;
      const k = i * player.curves.stride + (view.page === "calls" ? player.curves.steps : 0);
      const x1 = x + S * current.xy[k],
        y1 = y + S * current.xy[k + 1];
      const back = q - 0.043,
        dx = x1 - s.x,
        dy = y1 - s.y;
      const point = (t) => [s.x + dx * smooth(t) + sin(t * PI) * 11 * sin(i * 4), s.y + dy * (1 - (1 - t) ** 2) - sin(t * PI) * 25];
      const a = point(max(0, back)),
        e = point(q);
      pen.globalAlpha = (profile.year[i].calls ? 0.68 : 0.21) * sin(PI * q) ** 0.75;
      pen.lineWidth = 0.63 + 0.69 * profile.spectrum[i];
      pen.beginPath();
      pen.moveTo(...a);
      pen.lineTo(...e);
      pen.stroke();
    }
    pen.globalAlpha = 1;
  }
  function applyHighlight(f, t) {
    if (["rank", "tokens", "routing", "ledger", "tools", "memory", "habits"].includes(view.page)) return;
    const active = player.calendar.litMonth();
    for (let i = 0; i < N; i++) {
      if (active >= 0 && active !== dates[i].month - 1)
        f.op[i] *= player.calendar.railPick >= 0 || player.calendar.hoverPanel >= 0 ? 0.3 : view.page === "days" ? 0.62 : 0.7;
      if (active >= 0 && active === dates[i].month - 1) {
        f.op[i] = min(1, f.op[i] * 1.5 + 0.18);
        f.wt[i] *= 1.27;
      }
      if (!view.still && view.page === "cover" && active < 0) {
        const v = pow(0.5 + 0.5 * cos((TAU * i) / N - t * 1.06), 18);
        f.op[i] = min(1, f.op[i] + v * 0.24);
        f.wt[i] *= 1 + 0.36 * v;
      }
    }
  }
  function frameFor(next, t) {
    let head = -1;
    player.calendar.railAuto = -1;
    const elapsed = player.controls.showTime - (player.pages.cuts[view.page] || 0);
    const cursor =
      view.still || player.figures.mergeSmall
        ? -1
        : player.controls.playing || player.controls.holdAt >= 0
          ? (elapsed - 0.77) / max(0.5, player.pages.sceneEnd(view.page) - player.pages.cuts[view.page] - 1.27)
          : player.figures.frameAge < 2.12
            ? (player.figures.frameAge - 0.46) / 1.65
            : -1;
    if (view.page === "calls") {
      player.sound.advanceAudio();
      if (player.sound.playhead >= 0) player.calendar.railAuto = dates[min(profile.end, floor(player.sound.playhead))].month - 1;
    } else if (cursor > 0 && cursor < 1 && view.page !== "cover" && view.page !== "days") {
      const list = profile.months.filter((m) => player.calendar.hasRail(m));
      const month = list[clamp(floor(cursor * list.length), 0, list.length - 1)];
      player.calendar.railAuto = month?.j ?? -1;
    }
    switch (view.page) {
      case "tools":
        player.figures.writeTools(next);
        break;
      case "memory":
        player.figures.memoryBars(next);
        break;
      case "habits":
        player.figures.stageClock(next, t);
        break;
      case "ledger":
        player.figures.reel(next);
        break;
      case "days":
        head =
          player.figures.frameAge < 2.03 && !view.still && view.focusDay < 0
            ? mix(-18, 390, smooth((player.figures.frameAge - 0.14) / 1.78))
            : -1;
        if (head >= profile.first && head < N) player.calendar.railAuto = dates[floor(head)].month - 1;
        else if (player.controls.playing && player.figures.frameAge > 2.1 && player.figures.frameAge < 6.8)
          player.calendar.railAuto =
            dates[min(profile.runEnd, floor(mix(profile.runStart, profile.runEnd, (player.figures.frameAge - 2.1) / 4.7)))].month - 1;
        player.figures.dial(next, head);
        break;
      case "calls":
        player.curves.waveform(next, profile, player.sound.playhead);
        break;
      case "tokens":
        player.figures.ridges(next, t);
        break;
      case "routing":
        routing.draw(next, view.still || (cursor < 0 && player.figures.frameAge > 2.1) ? 1 : cursor);
        break;
      case "rank":
        player.figures.weave(next, t);
        break;
      case "cover":
        player.curves.shape(next, profile, t, hand.x, hand.y);
        break;
    }
    if (
      player.controls.playing &&
      player.sound.soundOn &&
      player.calendar.railAuto >= 0 &&
      player.controls.stagedFX !== player.calendar.railAuto &&
      !view.still
    ) {
      player.controls.stagedFX = player.calendar.railAuto;
      const v = profile.months[player.calendar.railAuto].calls / max(1, ...activeMonths.map((m) => m.calls));
      const pan = (player.calendar.railAuto - 5.5) * 0.076;
      if (view.page !== "habits" || elapsed > 1.94) player.sound.cue("wheel", 0.3 + v * 0.18, 0.94 + 0.22 * sqrt(v), 0, pan, 0.196, 0.072);
      if (view.page === "ledger" || view.page === "tools")
        player.sound.cue("assemble", 0.14 + 0.08 * sqrt(v), 0.9 + 0.2 * sqrt(v), 0.0625, pan, 0.49, 0.092);
    }
    applyHighlight(next, t);
    return head;
  }
  function draw(t) {
    frameId = 0;
    if (signal.aborted || document.hidden) return;
    player.controls.tickShow(t);
    if (view.page === "share") {
      player.recording.showFinalArt(t);
      if (player.controls.playing) wake();
      return;
    }
    if (!cssSize) setResolution();
    if (!cssSize) return;
    const dt = lastFrame ? clamp((t - lastFrame) / 1000, 0, 0.06) : 0;
    if (player.controls.holdAt < 0) time += dt;
    lastFrame = t;
    const gain = view.still ? 1 : 1 - Math.exp(-dt * (hand.drag ? 14 : 4.3));
    hand.x += gain * (hand.xx - hand.x);
    hand.y += gain * (hand.yy - hand.y);
    const clock = player.controls.holdAt >= 0 ? player.controls.holdAt : t;
    player.figures.frameAge = view.still ? 10 : max(0, (clock - transitionAt) / 1000);
    const head = frameFor(target, view.still ? 0 : time);
    const len = player.figures.mergeSmall ? 0.65 : 1.1;
    const prog = view.still || !fromArt ? 1 : clamp(player.figures.frameAge / len);
    if (prog < 1) player.curves.lerpFrame(current, fromArt, target, prog);
    else {
      fromArt = null;
      let tmp = target;
      target = current;
      current = tmp;
    }
    const intro = view.still || view.page !== "cover" ? 1 : clamp((t - startedAt) / 1260);
    const z = art.width / SIZE;
    ctx.setTransform(z, 0, 0, z, art.width * 0.5, art.height * 0.5);
    ctx.clearRect(-SIZE / 2, -SIZE / 2, SIZE, SIZE);
    ctx.save();
    if (intro < 1) {
      const a = 1 - (1 - intro) ** 4;
      ctx.rotate(-0.27 * (1 - a));
      ctx.scale(0.81 + 0.19 * a, 0.81 + 0.19 * a);
      for (let i = 0; i < N; i++) current.op[i] *= 0.095 + 0.905 * smooth((intro - 0.35 * (i / N)) / 0.65);
    }
    if (view.page === "ledger") {
      if (prog < 1) {
        const leave = 1 - smooth((prog - 0.19) / 0.78);
        for (let i = 0; i < N; i++) current.op[i] *= leave;
        player.curves.trace(ctx, current, ink);
      }
      player.figures.renderReceipts();
    } else player.curves.trace(ctx, current, ink, cssSize < 365 ? 1.08 : 1);
    ctx.restore();
    player.figures.reveal = view.still ? 1 : smooth((prog - 0.45) / 0.52);
    if (player.figures.reveal > 0.01) {
      ctx.save();
      ctx.translate(0, 9 * (1 - player.figures.reveal));
      if (view.page === "days") player.figures.dialLabels(head);
      if (view.page === "calls") player.figures.waveLabels();
      if (view.page === "tokens") player.figures.ridgeLabels();
      if (view.page === "routing") routing.labels();
      if (view.page === "rank") player.figures.flowLabels();
      if (view.page === "tools") player.figures.toolLabels();
      if (view.page === "memory") player.figures.memoryLabels();
      if (view.page === "habits") player.figures.clockLabels(time);
      ctx.restore();
    }
    player.calendar.refreshRail();
    pathsInFlight(player.figures.frameAge);
    const moving = abs(hand.x - hand.xx) + abs(hand.y - hand.yy) > 0.0005;
    if (
      player.controls.playing ||
      player.sound.pulse ||
      moving ||
      (!view.still &&
        player.controls.holdAt < 0 &&
        (player.figures.frameAge < 2.35 || ["cover", "tokens", "rank", "habits"].includes(view.page)))
    )
      wake();
  }
  function morph(minor = false) {
    clearFlight();
    player.figures.mergeSmall = minor;
    fromArt = view.still ? null : player.curves.copyFrame(current);
    transitionAt = performance.now();
    player.activity.focusHour = view.focusDay = view.focusBand = player.calendar.hoverPanel = player.calendar.railPick = -1;
    hand.drag = false;
    hand.xx = hand.yy = 0;
    wake();
  }
  function locate(e) {
    const r = art.getBoundingClientRect();
    return [((e.clientX - r.left - r.width / 2) / r.width) * SIZE, ((e.clientY - r.top - r.height / 2) / r.height) * SIZE];
  }
  function hitMonth(x, y) {
    const n = activeMonths.length;
    let i = -1;
    if (view.page === "ledger" && abs(x) < 237 && y > player.figures.panelY(0) - 12 && y < player.figures.panelY(n - 1) + 155)
      i = clamp(floor((y - player.figures.panelY(0) + 0.034 * x) / player.figures.panelPitch), 0, n - 1);
    if (view.page === "tokens" && y > -176 && y < 253) i = clamp(round((y - player.figures.ridgeY(0)) / player.figures.ridgePitch), 0, n - 1);
    if (view.page === "rank" && x < 31 && abs(y) < 232) i = clamp(round(y / player.figures.flowPitch + (n - 1) * 0.5), 0, n - 1);
    return activeMonths[i]?.j ?? -1;
  }
  function point(e) {
    const [x, y] = locate(e);
    if (view.page === "cover") {
      if (hand.drag) {
        hand.xx = hand.rot + clamp((x - hand.startX) * 0.006, -1.65, 1.65);
        hand.yy = clamp(hand.tilt + (y - hand.startY) * 0.0035, -0.78, 0.78);
      } else if (!view.still && e.pointerType === "mouse") {
        hand.xx = x / 1200;
        hand.yy = y / 1500;
      }
    } else if (view.page === "routing") {
      view.focusDay = abs(x) <= 241 && abs(y) <= 192 ? routing.dayAt(x) : -1;
    } else if (player.activity.logPage() || view.page === "habits") {
      player.figures.activityHit(x, y);
    } else if (view.page === "days") {
      const radius = Math.hypot(x, y);
      view.focusDay = radius < 89 || radius > 252 ? -1 : round((((Math.atan2(y, x) + PI / 2 + TAU) % TAU) / TAU) * N) % N;
    } else if (view.page === "calls") {
      if (player.sound.pulse || player.controls.playing) return;
      const span = waveformRange(profile);
      view.focusDay = abs(y) > 235 || abs(x) > 249 ? -1 : span.first + round(clamp(x / 485 + 0.5) * (span.n - 1));
    } else {
      player.calendar.hoverPanel = hitMonth(x, y);
      if (view.page === "rank") {
        const n = groups().length,
          i = round(y / 77 + (n - 1) / 2);
        view.focusBand = i >= 0 && i < n && x > 30 ? i : -1;
      }
    }
    wake();
  }
  art.addEventListener("pointermove", point);
  art.addEventListener("pointerdown", (e) => {
    const [x, y] = locate(e);
    hand.drag = true;
    hand.startX = x;
    hand.startY = y;
    hand.rot = hand.x;
    hand.tilt = hand.y;
    if (view.page === "cover") art.setPointerCapture?.(e.pointerId);
    point(e);
  });
  art.addEventListener("click", (e) => {
    const [x, y] = locate(e);
    if (Math.hypot(x - hand.startX, y - hand.startY) > 14) return;
    let h = hitMonth(x, y);
    if ((view.page === "days" || view.page === "routing" || player.activity.logPage()) && view.focusDay >= 0)
      player.calendar.openMonth(dates[view.focusDay].month - 1, view.focusDay);
    else if (view.page === "calls") {
      const span = waveformRange(profile),
        i = span.first + round(clamp(x / 485 + 0.5) * (span.n - 1));
      if (abs(x) <= 249) player.calendar.openMonth(dates[i].month - 1, i);
    } else if (h >= 0) player.calendar.openMonth(h);
  });
  function release(e) {
    hand.drag = false;
    hand.xx = hand.yy = 0;
    if (e.type === "pointerleave" && e.pointerType !== "touch")
      player.activity.focusHour = view.focusDay = view.focusBand = player.calendar.hoverPanel = -1;
    wake();
  }
  for (const name of ["pointerleave", "pointerup", "pointercancel"]) art.addEventListener(name, release);
  art.onblur = () => {
    player.activity.focusHour = view.focusDay = -1;
    wake();
  };
  art.onkeydown = (e) => {
    if (!["days", "calls", "routing", "memory", "tools", "habits"].includes(view.page)) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      art.blur();
      return;
    }
    if (e.key === "Enter" && view.focusDay >= 0) {
      // Opening the calendar focuses Close. The same Enter would
      // otherwise activate that button and dismiss it immediately.
      e.preventDefault();
      e.stopPropagation();
      player.calendar.openMonth(dates[view.focusDay].month - 1, view.focusDay);
      return;
    }
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      e.preventDefault();
      e.stopPropagation();
      if (player.controls.playing) player.controls.pauseAuto();
      if (player.sound.pulse) player.sound.stopPulse();
      if (view.page === "habits") {
        player.activity.focusHour =
          ((player.activity.focusHour < 0 ? annualClock.peak : player.activity.focusHour) + (e.key === "ArrowRight" ? 1 : -1) + 24) % 24;
        art.setAttribute(
          "aria-label",
          pad(player.activity.focusHour) + ":00 · " + portion(hourTotal[player.activity.focusHour] / annualClock.total)
        );
        wake();
        return;
      }
      if (view.page === "routing") {
        const { first, last, days } = profile.routing;
        const next = e.key === "ArrowRight";
        view.focusDay = view.focusDay < 0 ? (next ? first : last) : clamp(view.focusDay + (next ? 1 : -1), first, last);
        const d = days[view.focusDay];
        const value = d?.calls ? t("Routing savings") + " " + dollars(d.alone - d.cost) : t("No records");
        art.setAttribute("aria-label", shortDate(view.focusDay) + " · " + value);
        wake();
        return;
      }
      if (player.activity.logPage()) {
        const from = view.page === "tools" ? player.activity.toolFirst : memoryFirst,
          k = player.activity.metricName();
        view.focusDay = clamp((view.focusDay < 0 ? peakOf[k] : view.focusDay) + (e.key === "ArrowRight" ? 1 : -1), from, profile.end);
        art.setAttribute(
          "aria-label",
          shortDate(view.focusDay) +
            " · " +
            seriesNames[k] +
            " " +
            (view.focusDay < firstOf[k] && view.page === "tools" ? t("No records") : fmt(book[k][view.focusDay]))
        );
        wake();
        return;
      }
      const span = view.page === "calls" ? waveformRange(profile) : { first: 0, n: N };
      view.focusDay = clamp(
        (view.focusDay < 0 ? (view.page === "days" ? profile.first : profile.peak) : view.focusDay) + (e.key === "ArrowRight" ? 1 : -1),
        span.first,
        span.first + span.n - 1
      );
      art.setAttribute(
        "aria-label",
        shortDate(view.focusDay) +
          " · " +
          (view.focusDay > profile.end ? t("No records") : callsText(profile.year[view.focusDay].calls))
      );
      wake();
    }
  };
  const observer = new ResizeObserver(() => {
    clearFlight();
    setResolution();
    wake();
  });
  observer.observe(art);
  signal.addEventListener(
    "abort",
    () => {
      observer.disconnect();
      cancelAnimationFrame(frameId);
    },
    { once: true }
  );

  return {
    wake,
    SIZE,
    morph,
    get cssSize() {
      return cssSize;
    },
    get ink() {
      return ink;
    },
    guide,
    get paper() {
      return paper;
    },
    get current() {
      return current;
    },
    get transitionAt() {
      return transitionAt;
    },
    set transitionAt(value) {
      transitionAt = value;
    },
    get startedAt() {
      return startedAt;
    },
    set startedAt(value) {
      startedAt = value;
    },
    get fromArt() {
      return fromArt;
    },
    set fromArt(value) {
      fromArt = value;
    },
    clearFlight,
    setResolution,
    updateTheme,
  };
}
