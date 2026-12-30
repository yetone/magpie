import { soundDay, soundTime, waveformRange } from "./report.js";
import { clamp, icon, pad } from "./common.js";

export function sound(player) {
  const { $, signal, toast, view } = player;
  const { PI, abs, floor, max, min, sin } = Math;
  const { annualClock, hourTotal, profile } = player.values;

  let soundOn = kept("recapSound", true),
    engine,
    master,
    fxBus,
    buffers = {},
    bed,
    pulse,
    fx,
    began = false,
    playhead = -1,
    playToken = 0,
    pulseStart = 0,
    pulseDone = 0,
    pausedByTab = false;
  const soundButton = $("#sound");
  function announceSound() {
    soundButton.setAttribute("aria-pressed", String(soundOn));
    soundButton.title = !soundOn ? t("Turn sound on") : began ? t("Mute") : t("Sound starts with playback");
    soundButton.setAttribute("aria-label", soundButton.title);
    soundButton.classList.toggle("live", !!(began && soundOn && engine && engine.state === "running" && (bed || pulse || fx || clipVoice)));
  }
  const tracks = ["drive", "assemble", "spool", "sweep", "anchor", "fold", "wheel"];
  function loadTrack(name) {
    if (buffers[name]) return buffers[name];
    const file = (name === "drive" ? "score" : name) + ".mp3";
    return (buffers[name] = fetch(new URL(file, import.meta.url), { signal })
      .then((r) => {
        if (!r.ok) throw Error(file);
        return r.arrayBuffer();
      })
      .then((b) => engine.decodeAudioData(b))
      .catch((err) => {
        delete buffers[name];
        throw err;
      }));
  }
  function unlock() {
    if (!soundOn || signal.aborted) return false;
    const Ctx = window.AudioContext || window.webkitAudioContext;
    if (!Ctx) {
      soundOn = false;
      announceSound();
      toast(t("Audio unavailable"));
      return false;
    }
    try {
      if (!engine) {
        engine = new Ctx();
        master = engine.createGain();
        master.gain.value = 0.86;
        master.connect(engine.destination);
        engine.onstatechange = announceSound;
      }
      if (engine.state === "suspended") engine.resume().catch(() => {});
      return true;
    } catch {
      soundOn = false;
      announceSound();
      return false;
    }
  }
  function fade(node, to, duration = 0.16) {
    if (!node || !engine) return;
    let a = node.gain,
      t = engine.currentTime;
    if (a.cancelAndHoldAtTime) a.cancelAndHoldAtTime(t);
    else {
      a.cancelScheduledValues(t);
      a.setValueAtTime(a.value, t);
    }
    a.linearRampToValueAtTime(to, t + duration);
  }
  function detach(p, time = 0.1) {
    if (!p) return;
    fade(p.level, 0, time);
    try {
      p.source.stop(engine.currentTime + time + 0.02);
    } catch {}
  }
  function createSound(buffer, level, rate = 1) {
    const source = engine.createBufferSource(),
      gain = engine.createGain();
    source.buffer = buffer;
    source.playbackRate.value = rate;
    gain.gain.value = level;
    if (!fxBus) {
      fxBus = engine.createBiquadFilter();
      fxBus.type = "highshelf";
      fxBus.frequency.value = 5300;
      fxBus.gain.value = -2.7;
      fxBus.connect(master);
    }
    source.connect(gain);
    gain.connect(fxBus);
    return { source, level: gain };
  }
  let fxToken = 0,
    songToken = 0,
    channels = new Set(),
    clipVoice = null;
  function cue(name, level = 0.65, rate = 1, wait = 0, pan = 0, offset = 0, howLong = 0) {
    if (!soundOn || !unlock()) return;
    const serial = fxToken,
      base = engine.currentTime;
    loadTrack(name)
      .then((b) => {
        if (serial !== fxToken || !soundOn) return;
        const f = (fx = createSound(b, level, rate)),
          at = max(engine.currentTime, base + wait);
        if (pan && engine.createStereoPanner) {
          const stereo = engine.createStereoPanner();
          stereo.pan.value = pan;
          f.source.disconnect();
          f.source.connect(stereo);
          stereo.connect(f.level);
        }
        channels.add(f);
        f.source.onended = () => {
          channels.delete(f);
          if (fx === f) fx = null;
          announceSound();
        };
        if (howLong) {
          f.level.gain.setValueAtTime(0, at);
          f.level.gain.linearRampToValueAtTime(level, at + 0.007);
          f.level.gain.setValueAtTime(level, at + howLong * 0.72);
          f.level.gain.linearRampToValueAtTime(0, at + howLong);
          f.source.start(at, offset, howLong * rate);
        } else f.source.start(at, offset);
        announceSound();
      })
      .catch(() => {});
  }
  function hushEffects() {
    fxToken++;
    for (const f of channels) detach(f, 0.06);
    channels.clear();
    fx = null;
    announceSound();
  }
  // The score is a single uninterrupted 60 s master. Only intentional seeks
  // replace the source. Page changes layer local accents over the running track.
  const beat = 0.5,
    excerpt = 12;
  function yearlyMotion() {
    const span = waveformRange(profile);
    return Array.from({ length: span.n }, (_, j) => {
      const i = span.first + j;
      return [soundTime(profile, i), profile.spectrum[i]];
    });
  }
  // Smooth the measurements over adjacent beats. A shallow shelf gives the data
  // a little movement without gating the bass or cutting the reverb between days.
  function tint(ctx, source, output, at, elapsed, values) {
    const shelf = ctx.createBiquadFilter(),
      shape = ctx.createGain();
    shelf.type = "highshelf";
    shelf.frequency.value = 4250;
    source.connect(shelf);
    shelf.connect(shape);
    shape.connect(output);
    function point(x) {
      let sum = 0,
        weights = 0;
      for (const [t, y] of values) {
        const w = max(0, 1 - abs(x - t) / 0.39);
        sum += y * w;
        weights += w;
      }
      return weights ? clamp(sum / weights) : 0.5;
    }
    const first = clamp(elapsed, 0, excerpt),
      stride = beat / 4;
    for (let time = first; time < excerpt + stride; time += stride) {
      const x = min(time, excerpt),
        edge = clamp(min(x, excerpt - x) / 0.4);
      const v = edge * (point(x) - 0.5) * 2;
      const tick = at + x - elapsed;
      if (x === first) {
        shape.gain.setValueAtTime(1 + 0.044 * v, tick);
        shelf.gain.setValueAtTime(1.75 * v, tick);
      } else {
        shape.gain.linearRampToValueAtTime(1 + 0.044 * v, tick);
        shelf.gain.linearRampToValueAtTime(1.75 * v, tick);
      }
      if (x === excerpt) break;
    }
  }
  // Shared by playback, independent wave audition and both video exporters.
  function scoreVoice(ctx, b, output, at, offset, seconds, measurements, dataStart, attack = 0.018, release = 0.025) {
    const source = ctx.createBufferSource(),
      level = ctx.createGain();
    source.buffer = b;
    const length = min(seconds, b.duration - offset);
    if (length <= 0.004) return null;
    const gate = level.gain;
    gate.setValueAtTime(0, at);
    gate.linearRampToValueAtTime(1, at + min(length * 0.35, attack));
    gate.setValueAtTime(1, at + length - min(length * 0.45, release));
    gate.linearRampToValueAtTime(0, at + length);
    if (offset < dataStart + excerpt && offset + length > dataStart) tint(ctx, source, level, at, offset - dataStart, measurements);
    else source.connect(level);
    level.connect(output);
    source.start(at, offset, length);
    return { source, level, base: offset - at };
  }
  const fadingScores = new Set();
  function releaseVoice(track, seconds) {
    if (!track) return;
    fadingScores.add(track);
    detach(track, seconds);
  }
  function stopBed(quick = false) {
    songToken++;
    for (const prior of fadingScores) detach(prior, quick ? 0.065 : 0.13);
    if (bed) releaseVoice(bed, quick ? 0.105 : 0.28);
    bed = null;
    announceSound();
  }
  function startBed(offset = 0, seek = false) {
    if (!player.controls.playing || !soundOn || (bed && !seek) || !unlock() || offset >= player.pages.duration) return;
    const version = ++songToken,
      requestedAt = engine.currentTime;
    loadTrack("drive")
      .then((b) => {
        if (version !== songToken || !soundOn || !player.controls.playing) return;
        const old = bed,
          at = engine.currentTime;
        let begin = offset + at - requestedAt;
        if (old && seek) {
          // The requested visual chapter opens now. Align the two performances to
          // the nearest beat as they trade places, so the hats never flam.
          const phase = at + old.base - begin;
          begin = max(0, begin + phase - Math.round(phase / beat) * beat);
        }
        const swap = old ? 0.24 : begin < 0.01 ? 0.006 : 0.043;
        const f = scoreVoice(
          engine,
          b,
          master,
          at,
          begin,
          player.pages.duration - begin,
          yearlyMotion(),
          player.pages.cuts.calls ?? player.pages.duration,
          swap,
          player.pages.duration < 60 ? 1.25 : 0.025
        );
        if (!f) return;
        if (old) releaseVoice(old, swap);
        bed = f;
        f.source.onended = () => {
          fadingScores.delete(f);
          if (bed === f) bed = null;
          announceSound();
        };
        announceSound();
      })
      .catch(() => {
        if (!signal.aborted) toast(t("Audio unavailable"));
      });
  }

  function changeAudio(to, was, automatic = false) {
    if (!soundOn) return;
    if (!automatic || was === "cover") hushEffects();
    if (to === "cover") {
      began = false;
      stopBed();
      return;
    }
    began = true;
    const short = view.still ? 0.18 : 1;
    // Keep page cues tactile and sparse, with the heaviest attacks tucked under
    // the score. Let their own reflections ring across automatic page turns.
    const seq = (v, t, rate, volume, pan = 0) => cue(v, volume, rate, t * short, pan);
    switch (to) {
      case "ledger":
        seq("fold", 0, 1.28, 0.28);
        seq("spool", 0.125, 1.12, 0.32, 0.16);
        break;
      case "days":
        seq("wheel", 0, 1.09, 0.55, -0.17);
        cue("assemble", 0.32, 1.06, 0.125 * short, 0.15, 0.01, 0.81);
        seq("anchor", 1.5, 1.06, 0.19, 0.13);
        break;
      case "calls":
        seq("sweep", 0.125, 0.95, 0.25, -0.06);
        break;
      case "tokens":
        cue("spool", 0.38, 1.42, 0, -0.22, 0.06, 0.53);
        seq("assemble", 0.25, 1.48, 0.28, 0.28);
        break;
      case "routing":
        seq("sweep", 0, 1.14, 0.24, -0.24);
        seq("anchor", 1.5, 1.12, 0.22, 0.21);
        break;
      case "rank":
        seq("wheel", 0, 1.2, 0.47, -0.28);
        seq("sweep", 0.375, 1.28, 0.2, 0.22);
        break;
      case "tools":
        cue("spool", 0.43, 1.19, 0, -0.25, 0.08, 0.6);
        player.activity.toolKeys.forEach((k, i) => cue("wheel", 0.42, 0.85 + i * 0.19, (0.5 + 0.25 * i) * short, 0.26 * i - 0.26, 0.18, 0.115));
        break;
      case "memory":
        seq("sweep", 0, 1.12, 0.26, 0.22);
        cue("assemble", 0.34, 1.08, 0.5 * short, -0.18, 0.14, 0.58);
        break;
      case "habits":
        seq("wheel", 0, 0.86, 0.44, 0.17);
        if (!view.still && annualClock)
          for (let i = 0; i < 24; i++) {
            const weight = hourTotal[i] / max(...hourTotal);
            cue(
              "wheel",
              (0.1 + 0.17 * weight) * (0.51 + 0.49 * sin((PI * i) / 23)),
              0.97 + i / 56,
              0.25 + i / 16,
              -0.38 + (0.76 * i) / 23,
              0.192,
              0.045
            );
          }
        break;
      case "share":
        // The score itself resolves on the share reveal.
        seq("assemble", 0.125, 1.04, 0.29, 0.11);
        if (!player.controls.playing) seq("anchor", 0.74, 0.99, 0.3);
        break;
    }
  }
  function silence() {
    soundOn = false;
    stopPulse();
    stopBed(true);
    hushEffects();
    if (clipVoice) {
      detach(clipVoice, 0.09);
      clipVoice = null;
    }
    if (master) fade(master, 0, 0.1);
    announceSound();
  }
  function soundClick() {
    keep("recapSound", !soundOn);
    if (soundOn) {
      silence();
      toast(t("Muted"), 1150);
      return;
    }
    soundOn = true;
    if (!unlock()) return;
    fade(master, 0.86, 0.08);
    began = view.page !== "cover";
    if (player.controls.playing) startBed(player.controls.elapsedShow());
    else if (player.recording.clip && !player.recording.clip.save) player.recording.resumeClipSound(player.recording.clip);
    else if (began && !player.recording.clip) cue("sweep", 0.21, 1.19);
    announceSound();
    toast(t("Sound on"), 1125);
  }
  function stopPulse() {
    playToken++;
    detach(pulse, 0.12);
    pulse = null;
    playhead = -1;
    pulseDone = 0;
    if ($("#listen")) $("#listen").innerHTML = icon("play", 14) + t("Play waveform") + '<span class="sec">0:12</span>';
    $("#listen")?.setAttribute("aria-label", t("Play waveform"));
    announceSound();
  }
  async function listen() {
    if (player.controls.playing) player.controls.pauseAuto();
    if (pulse) {
      stopPulse();
      player.drawing.wake();
      return;
    }
    soundOn = true;
    began = true;
    if (!unlock()) return;
    fade(master, 0.86, 0.095);
    const mine = ++playToken;
    try {
      const b = await loadTrack("drive");
      if (view.page !== "calls" || !soundOn || mine !== playToken) return;
      pulseStart = engine.currentTime + 0.02;
      const f = (pulse = scoreVoice(
        engine,
        b,
        master,
        pulseStart,
        player.pages.cuts.calls,
        excerpt,
        yearlyMotion(),
        player.pages.cuts.calls,
        0.018,
        0.38
      ));
      f.source.onended = () => {
        if (mine === playToken) {
          stopPulse();
          player.drawing.wake();
        }
      };
      announceSound();
      $("#listen").innerHTML = icon("pause", 14) + t("Stop") + '<span class="sec">0:12</span>';
      $("#listen").setAttribute("aria-label", t("Stop"));
      player.drawing.wake();
    } catch {
      stopPulse();
      toast(t("Audio unavailable"));
    }
  }
  function advanceAudio() {
    if (pulse) {
      const t = clamp(engine.currentTime - pulseStart, 0, 11.999);
      playhead = soundDay(profile, t);
      if (floor(t) !== pulseDone) {
        pulseDone = floor(t);
        const ss = $("#listen .sec");
        if (ss) ss.textContent = "0:" + pad(12 - pulseDone);
      }
    } else if ((player.controls.playing || (player.controls.holdAt >= 0 && view.focusDay < 0)) && view.page === "calls" && !view.still) {
      playhead = soundDay(profile, min(11.999, max(0, player.controls.elapsedShow() - player.pages.cuts.calls)));
    } else playhead = -1;
  }
  document.addEventListener(
    "visibilitychange",
    () => {
      if (document.hidden) {
        if (player.controls.playing) player.controls.pauseAuto();
        if (pulse) stopPulse();
        if (engine && engine.state === "running") {
          pausedByTab = true;
          engine.suspend().catch(() => {});
        }
      } else {
        if (engine && pausedByTab && soundOn) engine.resume().catch(() => {});
        pausedByTab = false;
        player.drawing.wake();
      }
    },
    { signal }
  );
  function closeAudio() {
    stopPulse();
    stopBed(true);
    hushEffects();
    if (engine) {
      engine.onstatechange = null;
      engine.close().catch(() => {});
    }
  }

  return {
    cue,
    get pulse() {
      return pulse;
    },
    stopPulse,
    get began() {
      return began;
    },
    set began(value) {
      began = value;
    },
    get soundOn() {
      return soundOn;
    },
    get playhead() {
      return playhead;
    },
    advanceAudio,
    get clipVoice() {
      return clipVoice;
    },
    set clipVoice(value) {
      clipVoice = value;
    },
    detach,
    announceSound,
    yearlyMotion,
    scoreVoice,
    excerpt,
    loadTrack,
    get engine() {
      return engine;
    },
    get master() {
      return master;
    },
    hushEffects,
    unlock,
    tracks,
    startBed,
    stopBed,
    changeAudio,
    soundClick,
    listen,
    closeAudio,
  };
}
