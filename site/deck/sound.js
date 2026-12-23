// Realistic physical cardstock sound synthesis (Web Audio API, zero external assets)
// for the Contributor Deck (usemagpie.ai/cards & page-contributors).
// Default OFF; persists across versions via localStorage and/or plugin /api/prefs.

const STORAGE_KEY = "magpie.deck.sound";
const VOLUME_KEY = "magpie.deck.volume";
// The slider's middle is where a new visitor starts: 8 dB over the level these
// sounds first had, which couldn't be heard (chen on Discord). All the way up
// is 6 dB more, and the loudest of them still peaks under 1.
const LOUD = 4;
const START = 0.5;
const volumeOf = (v) => (typeof v === "number" && v > 0 && v <= 1 ? v : 0);

function readLocal() {
  try { return localStorage.getItem(STORAGE_KEY) === "1"; } catch { return false; }
}
function writeLocal(on) {
  try { localStorage.setItem(STORAGE_KEY, on ? "1" : "0"); } catch { /* sandboxed iframe */ }
}
function readVolume() {
  try { return volumeOf(parseFloat(localStorage.getItem(VOLUME_KEY))) || START; } catch { return START; }
}
function writeVolume(v) {
  try { localStorage.setItem(VOLUME_KEY, String(v)); } catch { /* sandboxed iframe */ }
}

export function createDeckSound({ button, slider, prefsUrl } = {}) {
  let enabled = readLocal();
  let volume = readVolume(); // 0 to 1, and never 0: at 0 the sound is off
  let actx = null;
  let master = null;
  let out = null;
  let noiseBuf = null;
  let lastPageAt = -1e9;
  const events = [];

  function syncControls() {
    if (button) {
      button.classList.toggle("on", enabled);
      button.setAttribute("aria-pressed", String(enabled));
    }
    if (slider) {
      const at = enabled ? Math.round(volume * 100) : 0;
      if (slider.value !== String(at)) slider.value = String(at);
      slider.style.setProperty("--at", at + "%");
      slider.setAttribute("aria-valuetext", at + "%");
    }
    if (out) out.gain.value = volume * LOUD;
  }

  function ensureAudio() {
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) return null;
    if (!actx) {
      try {
        actx = new AC();
        const comp = actx.createDynamicsCompressor();
        comp.threshold.value = -16;
        comp.knee.value = 18;
        comp.ratio.value = 6;
        comp.attack.value = 0.002;
        comp.release.value = 0.08;
        master = actx.createGain();
        master.gain.value = 0.55;
        master.connect(comp);
        // how loud, after the compressor, which would take half of it back,
        // and under a ceiling, so 100% doesn't crackle
        out = actx.createGain();
        out.gain.value = volume * LOUD;
        const top = actx.createDynamicsCompressor();
        top.threshold.value = -4;
        top.knee.value = 0;
        top.ratio.value = 20;
        top.attack.value = 0.001;
        top.release.value = 0.05;
        comp.connect(out);
        out.connect(top);
        top.connect(actx.destination);

        // 2s of softly pink-weighted noise for organic linen cardstock friction
        const len = Math.floor(actx.sampleRate * 2);
        noiseBuf = actx.createBuffer(1, len, actx.sampleRate);
        const ch = noiseBuf.getChannelData(0);
        let b0 = 0, b1 = 0, b2 = 0;
        for (let i = 0; i < len; i++) {
          const w = Math.random() * 2 - 1;
          b0 = 0.997 * b0 + w * 0.029;
          b1 = 0.985 * b1 + w * 0.032;
          b2 = 0.950 * b2 + w * 0.048;
          // Blend crisp white air with warm paper body
          ch[i] = Math.max(-1, Math.min(1, (b0 + b1 + b2) * 1.15 + w * 0.42));
        }
      } catch {
        actx = null;
        return null;
      }
    }
    if (actx.state === "suspended") actx.resume().catch(() => {});
    return actx;
  }

  function unlock() {
    if (enabled) ensureAudio();
  }
  for (const ev of ["pointerdown", "keydown", "wheel"]) {
    addEventListener(ev, unlock, { capture: true, passive: true });
  }

  const jitter = (v, pct = 0.07) => v * (1 + (Math.random() * 2 - 1) * pct);

  // Filtered noise burst modeling paper-on-paper friction and air swoosh
  function brush(ctx, t, dur, { type = "bandpass", f0 = 1600, f1 = 2200, q = 1.3, gain = 0.2, attack = 0.004 } = {}) {
    if (!noiseBuf || !master) return;
    const src = ctx.createBufferSource();
    src.buffer = noiseBuf;
    const maxOff = Math.max(0.01, noiseBuf.duration - dur - 0.05);
    const off = Math.random() * maxOff;

    const flt = ctx.createBiquadFilter();
    flt.type = type;
    flt.Q.setValueAtTime(q, t);
    flt.frequency.setValueAtTime(Math.max(80, jitter(f0, 0.06)), t);
    flt.frequency.exponentialRampToValueAtTime(Math.max(80, jitter(f1, 0.06)), t + dur);

    const g = ctx.createGain();
    const peak = Math.max(0.001, jitter(gain, 0.08));
    g.gain.setValueAtTime(0.0001, t);
    g.gain.linearRampToValueAtTime(peak, t + Math.min(attack, dur * 0.4));
    g.gain.exponentialRampToValueAtTime(0.0001, t + dur);

    src.connect(flt);
    flt.connect(g);
    g.connect(master);
    src.start(t, off, dur + 0.015);
    src.stop(t + dur + 0.02);
  }

  // Brief damped impulse modeling stiff 350gsm cardstock flex / landing tap
  function flex(ctx, t, dur, { f0 = 420, f1 = 160, gain = 0.14, lp = 1400 } = {}) {
    if (!master) return;
    const osc = ctx.createOscillator();
    osc.type = "triangle";
    osc.frequency.setValueAtTime(Math.max(40, jitter(f0, 0.06)), t);
    osc.frequency.exponentialRampToValueAtTime(Math.max(40, jitter(f1, 0.06)), t + dur);

    const flt = ctx.createBiquadFilter();
    flt.type = "lowpass";
    flt.frequency.setValueAtTime(lp, t);

    const g = ctx.createGain();
    const peak = Math.max(0.001, jitter(gain, 0.08));
    g.gain.setValueAtTime(0.0001, t);
    g.gain.linearRampToValueAtTime(peak, t + 0.0025);
    g.gain.exponentialRampToValueAtTime(0.0001, t + dur);

    osc.connect(flt);
    flt.connect(g);
    g.connect(master);
    osc.start(t);
    osc.stop(t + dur + 0.01);
  }

  function record(kind, detail) {
    events.push({ kind, detail: detail || "", at: Math.round(performance.now()) });
    if (events.length > 64) events.shift();
  }

  function play(kind, detail) {
    if (!enabled) return false;
    const nowMs = performance.now();
    if (kind === "page") {
      if (nowMs - lastPageAt < 48) return false;
      lastPageAt = nowMs;
    }
    record(kind, detail);
    const ctx = ensureAudio();
    if (!ctx) return true;
    const t = ctx.currentTime + 0.002;

    switch (kind) {
      case "page": {
        if (detail === "wheel") {
          // Crisp Rolodex / index card flick
          brush(ctx, t, 0.036, { f0: 2550, f1: 1750, q: 2.1, gain: 0.22, attack: 0.002 });
          flex(ctx, t, 0.022, { f0: 540, f1: 240, gain: 0.13, lp: 1800 });
        } else if (detail === "spread") {
          // Silky horizontal card slide across felt
          brush(ctx, t, 0.058, { f0: 1180, f1: 1920, q: 1.1, gain: 0.19, attack: 0.006 });
          flex(ctx, t + 0.014, 0.024, { f0: 320, f1: 165, gain: 0.07, lp: 1100 });
        } else if (detail === "sky") {
          // Delicate airy tick
          brush(ctx, t, 0.042, { f0: 2150, f1: 2800, q: 1.5, gain: 0.12, attack: 0.004 });
        } else {
          // Book page turn: light lift + cardstock settle
          brush(ctx, t, 0.048, { f0: 1320, f1: 2350, q: 1.3, gain: 0.21, attack: 0.005 });
          brush(ctx, t + 0.036, 0.046, { f0: 1750, f1: 1080, q: 1.2, gain: 0.16, attack: 0.003 });
          flex(ctx, t + 0.038, 0.028, { f0: 340, f1: 155, gain: 0.11, lp: 1200 });
        }
        break;
      }
      case "take": {
        // Draw card off the pile + crisp hand-present snap
        brush(ctx, t, 0.046, { f0: 1450, f1: 2650, q: 1.4, gain: 0.24, attack: 0.004 });
        brush(ctx, t + 0.022, 0.034, { f0: 3100, f1: 1950, q: 2.0, gain: 0.18, attack: 0.002 });
        flex(ctx, t + 0.02, 0.028, { f0: 490, f1: 235, gain: 0.16, lp: 1700 });
        break;
      }
      case "flip": {
        // 180-degree mid-air card turn: twin air whoosh + crisp apex snap
        brush(ctx, t, 0.068, { f0: 880, f1: 2380, q: 1.1, gain: 0.24, attack: 0.008 });
        brush(ctx, t + 0.046, 0.072, { f0: 2450, f1: 960, q: 1.15, gain: 0.21, attack: 0.005 });
        flex(ctx, t + 0.04, 0.026, { f0: 520, f1: 230, gain: 0.16, lp: 1850 });
        break;
      }
      case "drop": {
        // Seated return onto the stack: downward swoosh + muted thud
        brush(ctx, t, 0.052, { f0: 1850, f1: 920, q: 1.0, gain: 0.18, attack: 0.004 });
        brush(ctx, t + 0.036, 0.042, { type: "lowpass", f0: 1350, f1: 520, q: 0.9, gain: 0.22, attack: 0.002 });
        flex(ctx, t + 0.036, 0.036, { f0: 250, f1: 92, gain: 0.21, lp: 950 });
        break;
      }
      case "spread": {
        // Dealer's card fan / galaxy cascade: staggered riffle of cards fanning out
        const sky = detail === "sky";
        const count = sky ? 11 : 9;
        let at = t;
        for (let k = 0; k < count; k++) {
          const u = k / (count - 1);
          const fStart = (sky ? 1280 : 1150) + u * (sky ? 1750 : 1450);
          const env = 0.65 + 0.35 * Math.sin(u * Math.PI);
          brush(ctx, at, 0.042 + u * 0.016, {
            f0: fStart,
            f1: fStart * 1.24,
            q: 1.55,
            gain: (sky ? 0.15 : 0.18) * env,
            attack: 0.0025,
          });
          if (k % 3 === 0) {
            flex(ctx, at + 0.003, 0.02, { f0: 360 + u * 210, f1: 180 + u * 80, gain: 0.08 * env, lp: 1400 });
          }
          at += (sky ? 0.022 : 0.019) + u * 0.012;
        }
        break;
      }
      case "fold": {
        // Gather cards back into a neat deck + final square-up stack tap
        const count = 6;
        let at = t;
        for (let k = 0; k < count; k++) {
          const u = k / (count - 1);
          const fStart = 2480 - u * 1250;
          brush(ctx, at, 0.04, { f0: fStart, f1: fStart * 0.78, q: 1.35, gain: 0.16 * (0.7 + 0.3 * u), attack: 0.003 });
          at += 0.02 + (1 - u) * 0.008;
        }
        // Final crisp deck square-up tap
        brush(ctx, at + 0.006, 0.048, { type: "lowpass", f0: 1320, f1: 480, q: 0.9, gain: 0.24, attack: 0.002 });
        flex(ctx, at + 0.006, 0.04, { f0: 290, f1: 105, gain: 0.22, lp: 1050 });
        break;
      }
      case "deal": {
        // High-speed spinning card throw
        brush(ctx, t, 0.16, { f0: 980, f1: 3100, q: 1.15, gain: 0.25, attack: 0.01 });
        brush(ctx, t + 0.09, 0.11, { f0: 2900, f1: 1100, q: 1.0, gain: 0.18, attack: 0.006 });
        flex(ctx, t + 0.01, 0.03, { f0: 560, f1: 250, gain: 0.17, lp: 2000 });
        break;
      }
      case "toggle": {
        // Subtle crisp cardstock tap confirming sound is ON
        brush(ctx, t, 0.034, { f0: 2050, f1: 1500, q: 1.7, gain: 0.17, attack: 0.002 });
        flex(ctx, t, 0.022, { f0: 420, f1: 210, gain: 0.12, lp: 1500 });
        break;
      }
      default:
        break;
    }
    return true;
  }

  function persist() {
    writeLocal(enabled);
    writeVolume(volume);
    if (prefsUrl && window.fetch) {
      fetch(prefsUrl, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ deckSound: enabled, deckVolume: volume }),
        keepalive: true,
      }).catch(() => {});
    }
  }

  let userToggled = false;
  function setEnabled(on, { save = true, chime = false } = {}) {
    enabled = !!on;
    syncControls();
    if (save) persist();
    if (enabled && chime) {
      ensureAudio();
      play("toggle");
    }
  }

  // Moving the slider is turning the sound on, all the way down is off; the
  // button then brings back the level it had.
  function setVolume(v, { save = true, chime = false } = {}) {
    if (volumeOf(v)) volume = v;
    setEnabled(v > 0, { save, chime });
  }

  syncControls();
  if (slider) {
    slider.addEventListener("input", () => {
      userToggled = true;
      setVolume(slider.value / 100, { save: false });
    });
    // let go of, or a key pressed: kept, and heard once at its new level
    slider.addEventListener("change", () => setVolume(slider.value / 100, { save: true, chime: true }));
    // with the focus gone the slider closes, and the arrow keys turn cards again
    slider.addEventListener("pointerup", () => setTimeout(() => slider.blur()));
  }
  if (button) {
    button.addEventListener("click", (e) => {
      userToggled = true;
      setEnabled(!enabled, { save: true, chime: true });
      if (e.detail) button.blur();
    });
  }

  // Hydrate persistent cross-version preference from plugin service if configured
  const ready = (prefsUrl && window.fetch)
    ? fetch(prefsUrl)
        .then((r) => (r.ok ? r.json() : null))
        .then((p) => {
          if (!userToggled && p && typeof p.deckSound === "boolean") {
            enabled = p.deckSound;
            volume = volumeOf(p.deckVolume) || volume;
            writeLocal(enabled);
            writeVolume(volume);
            syncControls();
          }
          return enabled;
        })
        .catch(() => enabled)
    : Promise.resolve(enabled);

  return {
    enabled: () => enabled,
    setEnabled,
    volume: () => volume,
    setVolume,
    play,
    ready,
    events,
  };
}
