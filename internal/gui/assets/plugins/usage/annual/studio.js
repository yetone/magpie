import { clamp, escaped, fmt, icon, mix, smooth, unpricedText } from "./common.js";

export function studio(player) {
  const { profile, year } = player.values;
  const { $, $$, art, signal, toast, ui, view } = player;
  const { PI, max, min, round, sin } = Math;

  function group(what, opts) {
    const short = {
      look: { annual: t("Year"), streak: t("Streak"), peak: t("Peak day") },
      statSet: { usage: t("Usage"), favorites: t("Top picks"), activity: opts.activity === t("Sessions") ? t("Sessions") : t("Activity") },
      format: { wide: t("Wide") },
    }[what];
    return (
      '<div class="options">' +
      Object.keys(opts)
        .map(
          (k) =>
            '<button data-opt="' +
            what +
            '" data-val="' +
            k +
            '" title="' +
            escaped(opts[k]) +
            '" aria-label="' +
            escaped(opts[k]) +
            '">' +
            (short?.[k] || opts[k]) +
            "</button>"
        )
        .join("") +
      "</div>"
    );
  }
  let activePNG = null,
    posterTurn = 0;
  let editingPoster = false;
  function showStudio() {
    editingPoster = false;
    const d = profile,
      small = { dark: t("Black"), light: t("White") };
    const supported = !!(web && navigator.share && navigator.canShare && window.File);
    player.composition.studio.innerHTML =
      '<div class="canvasArea"><button class="posterFrame" id="expand" title="' +
      t("Preview poster") +
      '" aria-label="' +
      t("Preview poster") +
      '"><canvas id="card" role="img"></canvas><canvas id="thumb" aria-hidden="true"></canvas><i class="loupe">' +
      icon("expand", 17) +
      "</i></button></div>" +
      '<div class="editor"><h1>' +
      t("Share your recap") +
      "</h1>" +
      '<button id="customize" aria-expanded="false" aria-label="' +
      t("Customize poster") +
      '" data-label="' +
      t("Shared fields") +
      '"><span></span><b>' +
      t("Customize") +
      "</b>" +
      icon("down", 16) +
      "</button>" +
      '<div class="picks">' +
      '<div class="optline" id="lookRow"><label>' +
      t("Image") +
      "</label>" +
      group("face", player.composition.faceNames) +
      "</div>" +
      (d.days
        ? '<div class="optline" id="themeRow"><label>' + t("Theme") + "</label>" + group("look", player.composition.looks) + "</div>"
        : "") +
      '<div class="optline" id="metricRow"><label>' +
      t("Stats") +
      "</label>" +
      group("statSet", player.composition.statsChoices) +
      "</div>" +
      '<div class="optline"><label>' +
      t("Ratio") +
      "</label>" +
      group("format", Object.fromEntries(Object.entries(player.composition.formats).map(([k, v]) => [k, v[2]]))) +
      "</div>" +
      '<div class="optline"><label>' +
      t("Tone") +
      "</label>" +
      group("tone", small) +
      "</div></div>" +
      '<div class="privacy" id="sharePicks" role="group" aria-label="' +
      t("Shared fields") +
      '"><span class="privacyLabel">' +
      t("Shared fields") +
      "</span></div>" +
      '<div class="exports"><button class="primary" id="savePNG">' +
      icon("save", 18) +
      t("Save image") +
      "</button>" +
      '<button class="outline" id="copyPNG">' +
      icon("copy", 18) +
      t("Copy image") +
      "</button>" +
      (supported
        ? '<button class="outline" id="nativeShare" title="' +
          t("Share") +
          '" aria-label="' +
          t("Share") +
          '">' +
          icon("share", 18) +
          "</button>"
        : "") +
      "</div>" +
      '<div class="videoTools"><button id="playClip">' +
      icon("play", 13) +
      t("Preview motion") +
      '<span>0:12</span></button><button id="saveClip">' +
      icon("save", 15) +
      t("Save video") +
      '</button><button id="copyText">' +
      icon("copy", 15) +
      t("Copy text") +
      "</button></div>" +
      '<p id="privacyNote"></p></div>';
    syncOptions();
    renderCard();
    $("#saveClip").hidden = !player.recording.clipTypes().length;
    $("#lookRow").hidden = Object.keys(player.composition.faceNames).length < 2;
    languageButton();
    const expand = $("#expand");
    expand.onpointermove = (e) => {
      if (view.still || e.pointerType !== "mouse") return;
      let r = expand.getBoundingClientRect();
      let x = clamp((e.clientX - r.left) / r.width) - 0.5,
        y = clamp((e.clientY - r.top) / r.height) - 0.5;
      expand.style.transform = "perspective(1050px) rotateX(" + -5 * y + "deg) rotateY(" + 6 * x + "deg)";
    };
    expand.onpointerleave = () => (expand.style.transform = "");
  }
  function syncOptions() {
    const selected = {
      face: player.composition.printFace,
      look: player.composition.look,
      format: player.composition.format,
      statSet: player.composition.statSet,
      tone: player.composition.cardDark ? "dark" : "light",
    };
    $$("[data-opt]").forEach((b) => {
      const key = b.dataset.opt;
      b.setAttribute("aria-pressed", String(b.dataset.val === selected[key]));
    });
    const strip = $("#sharePicks"),
      front = player.composition.printFace === "art";
    if ($("#themeRow")) $("#themeRow").hidden = !front;
    $("#metricRow").hidden = front;
    const groupKey = front ? "art" : player.composition.statSet;
    if (strip.dataset.set !== groupKey) {
      strip.dataset.set = groupKey;
      const opts = front
        ? player.composition.artFields
        : player.composition.statSet === "favorites"
          ? player.composition.fields
          : player.composition.statLabels[player.composition.statSet];
      const short = {
        cost: t("Cost"),
        savings: t("Net savings"),
        tokens: t("Tokens"),
        recalled: t("Recalls"),
        created: t("Stored"),
        time: t("Busy hours"),
        updated: t("Updates"),
        searches: t("Searches"),
        cleaned: t("Removed"),
        messages: t("Messages"),
      };
      strip.innerHTML =
        '<span class="privacyLabel">' +
        t("Shared fields") +
        "</span>" +
        Object.entries(opts)
          .map(([key, label]) => {
            const title = player.composition.fields[key] || label;
            const unavailable = !player.composition.available[key];
            return (
              '<button data-field="' +
              key +
              '" role="checkbox" title="' +
              (unavailable ? t("No records") : title) +
              '" aria-label="' +
              title +
              '"' +
              (unavailable ? " disabled" : "") +
              "><i>" +
              icon("check", 13) +
              "</i>" +
              (short[key] || label) +
              "</button>"
            );
          })
          .join("");
    }
    $$("[data-field]").forEach((b) => b.setAttribute("aria-checked", String(!b.disabled && player.composition.sharePrefs[b.dataset.field])));
    const card = player.composition.compose();
    const empty = front ? !card.lead.length && !card.savings && !card.people.length && !card.badge : !card.rows.length;
    for (const e of $$("#expand,.exports button,.videoTools button")) e.disabled = empty;
    const prefs = $("#customize"),
      expanded = prefs.getAttribute("aria-expanded") === "true";
    ui.toggleAttribute("data-customize", expanded);
    prefs.querySelector("span").textContent =
      player.composition.formats[player.composition.format][2] +
      " · " +
      (front ? player.composition.looks[player.composition.look] : player.composition.statsChoices[player.composition.statSet]) +
      " · " +
      (player.composition.cardDark ? t("Black") : t("White"));
    prefs.querySelector("b").textContent = expanded ? t("Collapse") : t("Customize");
    const includesCost =
      player.composition.sharePrefs.cost && player.composition.costKnown() && (front || player.composition.statSet === "usage");
    const note = $("#privacyNote");
    if (includesCost || card.savings) {
      const missing = includesCost ? profile.billing.unpriced : profile.routing.unpriced;
      const price = missing ? unpricedText(missing) : t("Estimate based on model prices");
      note.innerHTML = icon("info", 13) + "<span>" + escaped(price) + "</span>";
    } else note.innerHTML = icon("lock", 13) + "<span>" + escaped(t("Only the selected fields are exported")) + "</span>";
  }
  function renderCard() {
    finishLanding();
    player.recording.stopClip();
    const canvas = $("#card");
    if (!canvas) return;
    const [w, h] = player.composition.formats[player.composition.format];
    const f = $("#expand");
    f.style.setProperty("--aspect", String(w / h));
    f.style.aspectRatio = w + "/" + h;
    player.print.poster(canvas);
    f.setAttribute("aria-description", canvas.getAttribute("aria-label"));
    fitCard(true);
    activePNG = null;
    posterTurn++;
    if (!view.still)
      $("#thumb").animate(
        [
          { opacity: 0.43, transform: "scale(.987)" },
          { opacity: 1, transform: "none" },
        ],
        { duration: 280, easing: "cubic-bezier(.2,.8,.2,1)" }
      );
  }
  function fitCard(force = false) {
    const box = $(".canvasArea"),
      f = $("#expand");
    if (!box || !f) return;
    const [w, h] = player.composition.formats[player.composition.format];
    const width = min(box.clientWidth - 2, ((box.clientHeight - 3) * w) / h);
    f.style.width = max(1, width) + "px";
    const thumb = $("#thumb");
    let source = $("#card");
    const pixels = max(1, min(source.width, round(width * devicePixelRatio)));
    if (force !== true && thumb.width === pixels) return;
    thumb.width = pixels;
    thumb.height = round((pixels * h) / w);
    // Pre-filter densely spaced strokes at the size where they will be read.
    function shrink(from, to) {
      const pen = to.getContext("2d");
      pen.imageSmoothingEnabled = true;
      pen.imageSmoothingQuality = "high";
      pen.drawImage(from, 0, 0, to.width, to.height);
    }
    while (source.width > pixels * 2.1) {
      const temp = document.createElement("canvas");
      temp.width = round(source.width / 2);
      temp.height = round(source.height / 2);
      shrink(source, temp);
      source = temp;
    }
    shrink(source, thumb);
  }
  const sizeObserver = new ResizeObserver(fitCard);
  sizeObserver.observe(player.composition.studio);
  signal.addEventListener("abort", () => sizeObserver.disconnect(), { once: true });
  function leaveStudio() {
    player.recording.stopClip();
    finishLanding();
    player.sound.stopPulse();
    activePNG = null;
    posterTurn++;
    if (player.composition.large.open) player.composition.large.close();
    player.composition.studio.innerHTML = "";
  }
  function png() {
    if (!activePNG) {
      const c = $("#card");
      activePNG = new Promise((r, j) => c.toBlob((blob) => (blob ? r(blob) : j(new Error("encode"))), "image/png"));
    }
    return activePNG;
  }
  function previewFull() {
    const img = new Image();
    img.id = "enlargement";
    img.src = $("#card").toDataURL("image/png");
    $("#largeInner").append(img);
    img.alt = $("#card").getAttribute("aria-label");
    player.composition.large.showModal();
  }
  $("#closeLarge").onclick = () => player.composition.large.close();
  player.composition.large.onclick = (e) => {
    if (e.target === player.composition.large) player.composition.large.close();
  };
  player.composition.large.addEventListener("close", () => $("#enlargement")?.remove());
  async function give(action) {
    const name = "magpie-" + year + "-" + player.composition.exportTheme() + "-" + player.composition.format,
      pass = posterTurn;
    try {
      const blob = await png();
      if (pass !== posterTurn || signal.aborted) return;
      if (action === "nativeShare") {
        const file = new File([blob], name + ".png", { type: "image/png" });
        if (!navigator.canShare?.({ files: [file] })) throw Error("share");
        await navigator.share({ files: [file] });
      } else {
        const save = action === "savePNG";
        const result = await windowPicture(blob, save, name);
        if (!signal.aborted && pass === posterTurn) toast(save ? result.path || t("Image saved") : t("Copied"));
      }
    } catch (e) {
      if (!signal.aborted && e.name !== "AbortError")
        toast(action === "savePNG" ? t("Could not save image") : t("Save the image to share it"), 3300);
    }
  }
  const languageName = (id) => new Intl.DisplayNames([id], { type: "language" }).of(id);
  function languageButton() {
    $("#language span").textContent = languageName(player.composition.outLang);
  }
  $("#language").onclick = () => {
    player.recording.stopClip();
    if (player.controls.playing) player.controls.pauseAuto();
    const box = $("#languages");
    const list = document.createElement("div");
    list.className = "sheet";
    for (const id of Object.keys(player.composition.languages)) {
      const button = document.createElement("button");
      button.lang = id;
      button.textContent = languageName(id);
      button.setAttribute("aria-pressed", String(player.composition.outLang === id));
      button.onclick = () => {
        player.composition.outLang = id;
        languageButton();
        box.close();
        renderCard();
      };
      list.append(button);
    }
    const close = document.createElement("button");
    close.textContent = t("Close");
    close.onclick = () => box.close();
    list.append(close);
    box.replaceChildren(list);
    box.showModal();
  };
  player.composition.studio.addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b) return;
    finishLanding();
    if (player.controls.playing) {
      editingPoster = true;
      fitCard(true);
      if (b.id === "playClip" || b.id === "saveClip") player.controls.pauseAuto(false);
    }
    if (b.id === "customize") {
      const open = b.getAttribute("aria-expanded") === "true";
      b.setAttribute("aria-expanded", String(!open));
      b.setAttribute("aria-label", open ? t("Customize poster") : t("Collapse"));
      syncOptions();
      fitCard(true);
      if (!view.still)
        $("#expand").animate(
          [
            { opacity: 0.72, transform: "scale(.96)" },
            { opacity: 1, transform: "none" },
          ],
          { duration: 275, easing: "cubic-bezier(.11,.74,.27,1)" }
        );
      return;
    }
    if (b.id === "expand") {
      player.recording.stopClip();
      previewFull();
      return;
    }
    if (b.id === "playClip") {
      if (player.recording.clip) player.recording.stopClip();
      else player.recording.startClip(false);
      return;
    }
    if (b.id === "saveClip") {
      if (player.recording.clip?.save) player.recording.stopClip();
      else player.recording.startClip(true);
      return;
    }
    if (b.id === "copyText") {
      player.recording.copyStory();
      return;
    }
    if (b.id) {
      give(b.id);
      return;
    }
    const { opt, val, field } = b.dataset;
    if (field && player.composition.available[field]) player.composition.sharePrefs[field] = !player.composition.sharePrefs[field];
    if (opt === "face") player.composition.printFace = val;
    if (opt === "statSet") player.composition.statSet = val;
    if (opt === "format") player.composition.format = val;
    if (opt === "look") player.composition.look = val;
    if (opt === "tone") player.composition.cardDark = val === "dark";
    if (opt === "look" && player.sound.soundOn) player.sound.cue("sweep", 0.24, 1 + Object.keys(player.composition.looks).indexOf(val) * 0.18);
    syncOptions();
    renderCard();
  });

  /* Continue the existing drawing into the actual export bounds on the last page. */
  let landing = null;
  function finishLanding() {
    if (!landing) return;
    cancelAnimationFrame(landing.id);
    landing.layer.remove();
    const box = $(".canvasArea");
    if (box) box.style.removeProperty("opacity");
    if (landing.panel) {
      landing.panel.style.removeProperty("opacity");
      landing.panel.style.removeProperty("transform");
    }
    landing = null;
  }
  function takeoff(next) {
    if (view.still || player.composition.printFace !== "art" || next !== "share" || view.page === "share" || !player.drawing.cssSize)
      return null;
    return { start: player.curves.copyFrame(player.drawing.current), rect: art.getBoundingClientRect() };
  }
  function land(motion) {
    if (!motion) return;
    const { rect, start } = motion;
    const c = $("#card"),
      area = $(".canvasArea");
    const panel = $("#studio .editor");
    panel.getAnimations().forEach((a) => a.cancel());
    area.getAnimations().forEach((a) => a.cancel());
    $("#thumb")
      .getAnimations()
      .forEach((a) => a.cancel());
    const b = c.getBoundingClientRect(),
      scale = b.width / player.composition.formats[player.composition.format][0];
    const bounds = player.print.motifBox(),
      { cx, cy, S } = bounds;
    const x2 = b.left + cx * scale,
      y2 = b.top + cy * scale,
      sz2 = S * scale;
    const l = document.createElement("canvas");
    l.id = "turning";
    l.setAttribute("aria-hidden", "true");
    l.width = l.height = min(1600, round(max(rect.width, sz2) * min(2, devicePixelRatio || 1.8)));
    const g = l.getContext("2d");
    g.setTransform(l.width / player.drawing.SIZE, 0, 0, l.height / player.drawing.SIZE, l.width / 2, l.height / 2);
    const f = player.curves.blank(),
      dest = player.curves.blank();
    player.print.posterLanding(dest, bounds);
    let ts = performance.now();
    landing = { layer: l, id: 0, panel };
    ui.append(l);
    area.style.opacity = "0";
    function render(t) {
      if (!landing || view.page !== "share" || view.still) {
        finishLanding();
        return;
      }
      const p = clamp((t - ts) / 1020),
        progress = smooth(p / 0.83),
        cross = smooth((p - 0.71) / 0.29);
      const width = mix(rect.width, sz2, progress);
      const x = mix(rect.x + rect.width / 2, x2, progress) - width / 2;
      const y = mix(rect.y + rect.height / 2, y2, progress) - width / 2 - 26 * sin(PI * progress);
      l.style.cssText =
        "top:0;left:0;width:" + width + "px;height:" + width + "px;transform:translate3d(" + x + "px," + y + "px,0);opacity:" + (1 - cross);
      const enter = smooth((p - 0.53) / 0.46);
      panel.style.opacity = String(enter);
      panel.style.transform = "translate3d(0," + (1 - enter) * 13 + "px,0)";
      area.style.opacity = String(cross);
      player.curves.lerpFrame(f, start, dest, clamp(p / 0.8));
      g.clearRect(-player.drawing.SIZE / 2, -player.drawing.SIZE / 2, player.drawing.SIZE, player.drawing.SIZE);
      player.curves.trace(g, f, player.drawing.ink, 1);
      if (p === 1) finishLanding();
      else landing.id = requestAnimationFrame(render);
    }
    render(ts);
  }

  return {
    fitCard,
    get editingPoster() {
      return editingPoster;
    },
    get landing() {
      return landing;
    },
    takeoff,
    leaveStudio,
    showStudio,
    land,
    finishLanding,
    syncOptions,
    renderCard,
  };
}
