import { clamp, icon, pad, smooth } from "./common.js";

export function recording(player) {
  const { $, signal, toast, ui, view } = player;
  const { annualClock, hourTotal, year } = player.values;
  const { PI, floor, max, min, sin } = Math;

  let clip = null;
  function clipTypes() {
    if (!window.MediaRecorder || !HTMLCanvasElement.prototype.captureStream) return [];
    return [
      "video/mp4;codecs=avc1.42E028,mp4a.40.2",
      "video/mp4;codecs=avc1.4D4028,mp4a.40.2",
      "video/mp4",
      "video/webm;codecs=vp9,opus",
      "video/webm;codecs=vp8,opus",
    ].filter((m) => MediaRecorder.isTypeSupported(m));
  }
  async function copyStory() {
    const text = player.composition.compose().caption;
    const ok = (await copyQuietly(text)) || copyByCommand(text);
    if (!signal.aborted) toast(ok ? t("Copied") : t("Could not copy"));
  }
  async function saveMovie(blob, filename) {
    if (web) {
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = filename;
      ui.append(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(a.href), 60000);
      return t("Video saved");
    }
    const response = await fetch("api/usage/recap/video?year=" + year, {
      method: "POST",
      headers: { "Content-Type": "application/octet-stream" },
      body: await blob.arrayBuffer(),
      signal,
    });
    if (!response.ok) throw Error(response.status);
    return (await response.json()).path;
  }
  function stopClip() {
    const c = clip;
    if (!c) return;
    clip = null;
    c.aborted = true;
    cancelAnimationFrame(c.id);
    if (c.rec?.state === "recording") c.rec.stop();
    c.stream?.getTracks().forEach((t) => t.stop());
    if (player.sound.clipVoice) {
      player.sound.detach(player.sound.clipVoice, 0.11);
      player.sound.clipVoice = null;
    }
    if ($("#playClip")) {
      $("#playClip").innerHTML = icon("play", 13) + t("Preview motion") + "<span>0:12</span>";
      $("#saveClip").innerHTML = icon("save", 15) + t("Save video");
      player.studio.fitCard(true);
      player.sound.announceSound();
    }
  }
  function clipDynamics(theme) {
    if (theme === "annual" && player.composition.sharePrefs.time && annualClock) {
      const volume = max(...hourTotal);
      return hourTotal.map((n, i) => [i * 0.5, n / volume]);
    }
    return theme === "usage" && player.composition.sharePrefs.calls ? player.sound.yearlyMotion() : [];
  }
  function clipScore(ctx, b, output, theme, skip = 0) {
    return player.sound.scoreVoice(
      ctx,
      b,
      output,
      ctx.currentTime,
      Math.max(0, b.duration - player.sound.excerpt) + skip,
      player.sound.excerpt - skip,
      clipDynamics(theme),
      Math.max(0, b.duration - player.sound.excerpt),
      skip ? 0.035 : 0.008
    );
  }
  async function resumeClipSound(c) {
    try {
      const b = await player.sound.loadTrack("drive");
      if (clip !== c || !player.sound.soundOn || player.sound.clipVoice || !c.started) return;
      const skip = clamp((performance.now() - c.started) / 1000, 0, player.sound.excerpt);
      player.sound.clipVoice = clipScore(player.sound.engine, b, player.sound.master, c.theme, skip);
      player.sound.announceSound();
    } catch {}
  }
  function paintClip(canvas, scale, sec) {
    const phase = clamp(sec / 12);
    player.print.poster(canvas, scale, phase, { preview: true });
  }
  async function startClip(save) {
    stopClip();
    player.sound.hushEffects();
    const thumb = $("#thumb");
    if (!thumb) return;
    const c = (clip = {
      format: player.composition.format,
      save,
      id: 0,
      aborted: false,
      stream: null,
      theme: player.composition.exportTheme(),
      started: 0,
    });
    let voice = null;
    if (player.sound.soundOn && player.sound.unlock()) {
      try {
        voice = await player.sound.loadTrack("drive");
      } catch {}
    }
    if (clip !== c) return;
    if (!player.sound.soundOn) voice = null;
    const [width, height] = player.composition.formats[player.composition.format];
    const drawScale = save ? 1 : min(1.5, max(0.55, (thumb.width * 1.35) / width));
    const out = document.createElement("canvas");
    out.width = width;
    out.height = height;
    const g = thumb.getContext("2d");
    const chunks = [];
    let dest;
    try {
      if (save) {
        const fps = 30,
          video = (c.stream = out.captureStream(fps));
        dest = voice ? player.sound.engine.createMediaStreamDestination() : null;
        const stream = (c.stream = new MediaStream([...video.getVideoTracks(), ...(dest ? dest.stream.getAudioTracks() : [])]));
        for (const mimeType of clipTypes()) {
          try {
            c.rec = new MediaRecorder(stream, { mimeType, videoBitsPerSecond: 12500000, audioBitsPerSecond: 192000 });
            break;
          } catch {}
        }
        if (!c.rec) throw Error("video");
        c.rec.ondataavailable = (e) => {
          if (e.data.size) chunks.push(e.data);
        };
        c.rec.onerror = () => {
          if (clip === c) {
            stopClip();
            toast(t("Could not save video"));
          }
        };
        c.rec.onstop = async () => {
          if (c.aborted || signal.aborted) return;
          const type = c.rec.mimeType || "video/webm",
            ext = type.includes("mp4") ? "mp4" : "webm";
          const blob = new Blob(chunks, { type }),
            filename = "magpie-" + year + "-" + c.theme + "-" + c.format + "." + ext;
          if (!blob.size) {
            toast(t("Could not save video"));
            return;
          }
          try {
            toast(await saveMovie(blob, filename));
          } catch (e) {
            if (!signal.aborted) toast(t("Could not save video"));
          }
        };
      }
      if (voice) {
        player.sound.clipVoice = clipScore(player.sound.engine, voice, player.sound.master, c.theme);
        if (dest) player.sound.clipVoice.level.connect(dest);
        player.sound.began = true;
        player.sound.announceSound();
      }
      const start = (c.started = performance.now());
      let last = -1,
        shown = -1;
      c.rec?.start();
      const paint = (now) => {
        if (c !== clip || !$("#thumb")) return;
        const s = min(12, (now - start) / 1000);
        const frame = floor(s * (save ? 30 : 60) + 0.001);
        if (frame !== last || s === 12) {
          last = frame;
          paintClip(out, drawScale, s);
          g.imageSmoothingEnabled = true;
          g.imageSmoothingQuality = "high";
          g.drawImage(out, 0, 0, thumb.width, thumb.height);
        }
        if (shown !== floor(s)) {
          shown = floor(s);
          $(save ? "#saveClip" : "#playClip").innerHTML =
            icon("pause", 13) + (save ? t("Cancel export") : t("Stop")) + "<span>0:" + pad(12 - shown) + "</span>";
        }
        if (s < 12) c.id = requestAnimationFrame(paint);
        else {
          if (c.rec?.state === "recording") c.rec.stop();
          if (c.stream) c.stream.getTracks().forEach((t) => t.stop());
          c.stream = null;
          c.recState = "ending";
          c.aborted = false;
          clip = null;
          player.sound.clipVoice = null;
          player.sound.announceSound();
          $("#playClip").innerHTML = icon("play", 13) + t("Preview motion") + "<span>0:12</span>";
          $("#saveClip").innerHTML = icon("save", 15) + t("Save video");
          player.studio.fitCard(true);
        }
      };
      paint(start);
    } catch {
      stopClip();
      toast(t("Could not save video"));
    }
  }
  document.addEventListener(
    "visibilitychange",
    () => {
      if (document.hidden && clip) {
        const recording = clip.save;
        stopClip();
        if (recording) toast(t("Recording canceled"));
      }
    },
    { signal }
  );
  let finalArt = null,
    lastThumb = -1;
  function showFinalArt(t) {
    if (
      view.page !== "share" ||
      !player.controls.playing ||
      clip ||
      view.still ||
      player.studio.editingPoster ||
      player.studio.landing ||
      player.controls.showTime < player.pages.cuts.share + 1.06 ||
      player.controls.showTime >= player.pages.duration
    )
      return;
    const screen = $("#thumb");
    if (!screen || t - lastThumb < 14.8) return;
    if (!finalArt) finalArt = document.createElement("canvas");
    lastThumb = t;
    const w = screen.width,
      h = screen.height;
    const u = smooth((player.controls.showTime - player.pages.cuts.share - 1.06) / (player.pages.duration - player.pages.cuts.share - 1.06));
    const p = 0.112 * sin(PI * u) ** 2;
    const width = player.composition.formats[player.composition.format][0];
    const scale = min(1.5, max(0.46, (w * 1.08) / width));
    player.print.poster(finalArt, scale, p, { preview: true });
    const g = screen.getContext("2d");
    g.imageSmoothingEnabled = true;
    g.imageSmoothingQuality = "high";
    g.drawImage(finalArt, 0, 0, w, h);
  }

  return {
    get clip() {
      return clip;
    },
    resumeClipSound,
    showFinalArt,
    clipTypes,
    stopClip,
    startClip,
    copyStory,
  };
}
