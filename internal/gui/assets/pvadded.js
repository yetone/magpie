// pvadded.js: after a provider is added on the Providers page, reveal the
// new row (clearing a hiding search filter, unfolding a folded group or the
// Turned off list, and gliding the view when the row is out of sight) and
// flash a rounded accent outline around it so the user sees where it landed.
// Imported on demand when a provider is added, so it weighs nothing on the core.
(() => {
  const FLASH_MS = 1600, CALM_MS = 1400, GLIDE_MS = 280;
  let pending = null;      // string[] waiting to be revealed once #modal closes
  let waitingModal = null; // current modalDone promise being awaited
  let active = null;       // { ids: Set<string>, start: number, ms: number, timer: number }
  let seq = 0;             // cancels an earlier glide if another add starts

  const rowOf = (id) => $(`#view-providers .row.provider[data-id="${CSS.escape(id)}"]`);

  function clearActive() {
    if (!active) return;
    clearTimeout(active.timer);
    for (const r of document.querySelectorAll("#view-providers .row.provider.pv-added")) {
      r.classList.remove("pv-added");
      r.style.removeProperty("--pv-added-delay");
    }
    active = null;
  }

  function applyActive() {
    if (!active) return;
    const elapsed = performance.now() - active.start;
    if (elapsed >= active.ms) { clearActive(); return; }
    const delay = `-${Math.round(elapsed)}ms`;
    for (const id of active.ids) {
      const r = rowOf(id);
      if (!r || r.hidden || r.classList.contains("pv-added")) continue;
      r.style.setProperty("--pv-added-delay", delay);
      r.classList.add("pv-added");
    }
  }

  function startFlash(ids) {
    clearActive();
    const view = $("#view-providers");
    if (!view || view.hidden) return;
    const rows = ids.map(rowOf).filter((r) => r && !r.hidden);
    if (!rows.length) return;
    const ms = calm() ? CALM_MS : FLASH_MS;
    const set = new Set(rows.map((r) => r.dataset.id));
    for (const r of rows) {
      r.classList.remove("pv-added");
      r.style.removeProperty("--pv-added-delay");
      void r.offsetWidth;
      r.classList.add("pv-added");
    }
    active = {
      ids: set,
      start: performance.now(),
      ms,
      timer: setTimeout(clearActive, ms + 50),
    };
  }

  function revealAndFlash(ids) {
    const view = $("#view-providers");
    if (!view || view.hidden) return;
    let rows = ids.map(rowOf).filter(Boolean);
    if (!rows.length) return;
    // Clear an active search filter only when it hides a newly added provider.
    if (pvQuery && rows.some((r) => r.hidden)) {
      pvQuery = "";
      const q = $("#pvQ");
      if (q) q.value = "";
      findProviders();
      rows = ids.map(rowOf).filter(Boolean);
    }
    // Unfold a folded group (or the Turned off fold) that holds a newly added row.
    let unfoldedOff = false;
    for (const r of rows) {
      const list = r.parentElement;
      if (!list || !list.hidden) continue;
      if (list.id === "offProviders") unfoldedOff = true;
      else if (list.previousElementSibling?.matches(".pv-ghead")) {
        self.pvUnfoldGroup?.(list.previousElementSibling.dataset.group || "");
      }
    }
    if (unfoldedOff) {
      offFolded = false;
      try { localStorage.setItem("magpie.offProvidersOpen", "1"); } catch {}
      findProviders();
    }
    const visible = ids.map(rowOf).filter((r) => r && !r.hidden && r.getClientRects().length);
    if (!visible.length) return;
    const first = visible[0];
    const vr = view.getBoundingClientRect(), rr = first.getBoundingClientRect();
    const head = $("#pvHead"), foot = view.querySelector(":scope > .after-list");
    const topEdge = head && !head.hidden && getComputedStyle(head).position === "sticky"
      ? Math.max(vr.top, head.getBoundingClientRect().bottom)
      : vr.top;
    const bottomEdge = foot && !foot.hidden && !foot.classList.contains("away") && getComputedStyle(foot).position === "sticky"
      ? Math.min(vr.bottom, foot.getBoundingClientRect().top)
      : vr.bottom;
    if (rr.top >= topEdge - 1 && rr.bottom <= bottomEdge + 1) {
      startFlash(ids);
      return;
    }
    const visH = Math.max(rr.height, bottomEdge - topEdge);
    const wantTop = topEdge + Math.max(12, (visH - rr.height) / 2);
    const max = Math.max(0, view.scrollHeight - view.clientHeight);
    const to = Math.max(0, Math.min(max, Math.round(view.scrollTop + rr.top - wantTop)));
    if (Math.abs(to - view.scrollTop) < 1) {
      startFlash(ids);
      return;
    }
    if (calm()) {
      readerScrolls(400);
      view.scrollTop = to;
      arrived(view);
      startFlash(ids);
      return;
    }
    const mySeq = ++seq;
    const from = view.scrollTop;
    readerScrolls(GLIDE_MS + 1000);
    const t0 = performance.now();
    let set = from;
    const step = (now) => {
      if (mySeq !== seq || view.hidden || !$("#modal").hidden) return;
      if (Math.abs(view.scrollTop - set) > 2) {
        // The user took over scrolling; stop gliding and still flash the row.
        startFlash(ids);
        return;
      }
      const x = Math.min(1, (now - t0) / GLIDE_MS);
      view.scrollTop = Math.round(from + (to - from) * (1 - Math.pow(1 - x, 3)));
      set = view.scrollTop;
      if (x < 1) requestAnimationFrame(step);
      else { arrived(view); startFlash(ids); }
    };
    requestAnimationFrame(step);
  }

  window.pvAddedSync = function () {
    applyActive();
    if (!pending?.length) return;
    const view = $("#view-providers"), m = $("#modal");
    if (!view) return;
    if (view.hidden) {
      if (m.hidden && !modalDone) pending = null;
      return;
    }
    if (modalDone) {
      if (waitingModal !== modalDone) {
        const p = waitingModal = modalDone;
        p.then(() => { if (waitingModal === p) waitingModal = null; pvAddedSync(); });
      }
      return;
    }
    if (!m.hidden) {
      if (editing && (typeof editing !== "string" || !pending.includes(editing))) pending = null;
      return;
    }
    const live = new Set((providers?.providers || []).map((p) => p.id));
    const want = pending.filter((id) => live.has(id));
    if (!want.length) { pending = null; return; }
    if (!want.some((id) => rowOf(id))) return;
    pending = null;
    revealAndFlash(want);
  };

  window.pvAddedQueue = function (ids) {
    if (!ids?.length) return;
    seq++;
    clearActive();
    pending = [...ids];
    pvAddedSync();
  };
})();
