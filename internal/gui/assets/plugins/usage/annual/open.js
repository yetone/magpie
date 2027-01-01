// The dialog owns its reads and its playback. Leaving Usage or picking
// another year aborts both. Nothing is drawn into the rest of the window.
import "../../../pageshare.js";
import { hasActivity } from "./report.js";
import { marks } from "./marks.js";
import { activeDaysText, fmt, gaps, prepareDialog, soon } from "./common.js";

let typeface;
function font() {
  if (!typeface && window.FontFace) {
    const src = new URL("./inter.woff2", import.meta.url);
    const face = new FontFace("RecapInter", 'url("' + src + '")', { weight: "100 900" });
    typeface = face
      .load()
      .then((f) => document.fonts.add(f))
      .catch(() => {
        typeface = null;
      });
  }
  return typeface;
}

function style(root) {
  const link = document.createElement("link");
  link.rel = "stylesheet";
  link.href = new URL("./player.css", import.meta.url).href;
  return new Promise((resolve, reject) => {
    link.onload = resolve;
    link.onerror = () => reject(new Error(t("Could not open the recap")));
    root.append(link);
  });
}

function entrySummary(data) {
  if (data.partial) return "";
  const days = data.daily.filter((d) => d.calls).length;
  if (!days) return "";
  const parts = [activeDaysText(days)];
  const n = data.models.count;
  if (n) parts.push(t(n === 1 ? "{n} model ID" : "{n} model IDs", { n: fmt(n) }));
  return parts.join(" · ");
}

export async function open(picked, signal, onRead) {
  const dialog = document.createElement("dialog");
  dialog.className = "us-year-player";
  const host = document.createElement("div");
  const root = host.attachShadow({ mode: "open" });
  const sheet = document.createElement("div");
  sheet.id = "review";
  root.append(sheet);
  dialog.append(host);
  document.body.append(dialog);
  prepareDialog(dialog);
  const fallback = usageReviewYear();
  let current = new Date().getFullYear();
  let run;
  const close = () => {
    run?.abort();
    dialog.close();
  };
  function message(year, text, retry) {
    sheet.removeAttribute("data-mode");
    sheet.dataset.still = calm() ? "yes" : "no";
    const section = document.createElement("section");
    section.className = "year-read";
    if (retry === undefined) {
      // Twelve leaves gather while the year is being read.
      const folio = document.createElement("span");
      folio.className = "year-folio";
      folio.setAttribute("aria-hidden", "true");
      for (let month = 0; month < 12; month++) {
        const leaf = document.createElement("i");
        leaf.style.setProperty("--leaf", month - 5.5);
        folio.append(leaf);
      }
      section.append(folio);
    }
    const title = document.createElement("h1");
    title.textContent = t("{year} in review", { year });
    const description = document.createElement("p");
    description.setAttribute("role", "status");
    description.textContent = text;
    const choices = document.createElement("div");
    const choice = (label, click) => {
      const button = document.createElement("button");
      button.type = "button";
      button.textContent = label;
      button.onclick = click;
      choices.append(button);
    };
    if (retry) choice(t("Try again"), () => show(year));
    if (retry !== undefined) {
      if (year > 1) choice("‹ " + (year - 1), () => show(year - 1));
      if (year < current) choice(year + 1 + " ›", () => show(year + 1));
    }
    choice(t("Close"), close);
    // How far the reading has got: seen, not read out each second.
    const progress = document.createElement("small");
    progress.setAttribute("aria-hidden", "true");
    section.append(title, description, ...(retry === undefined ? [progress] : []), choices);
    sheet.replaceChildren(section);
    choices.lastElementChild.focus({ preventScroll: true });
    return { description, progress };
  }

  // The first read of a long history takes minutes. Say how far it has
  // got, and after a minute that this can happen.
  async function watch(line, signal) {
    const since = Date.now();
    while (!signal.aborted) {
      await new Promise((done) => setTimeout(done, 1000));
      if (signal.aborted) return;
      const p = await api("sessions/progress", undefined, undefined, signal).catch(() => null);
      if (signal.aborted) return;
      const long = Date.now() - since;
      if (long > 2000)
        line.progress.textContent =
          p?.indexing && p.bytes > 0
            ? t("{done} of {files} files · {read} of {bytes}", {
                done: fmt(p.done),
                files: fmt(p.files),
                read: fmtBytes(p.read),
                bytes: fmtBytes(p.bytes),
              })
            : "";
      const slow = t("Reading a long history for the first time can take several minutes.");
      if (long > 60000 && line.description.textContent !== slow) line.description.textContent = slow;
    }
  }

  const read = (year, signal) => api("usage/recap?year=" + year + "&story=1" + usageZoneQ(), undefined, undefined, signal);
  async function show(year, initial = false) {
    run?.abort();
    run = new AbortController();
    const active = run.signal;
    dialog.scrollTop = 0;
    dialog.setAttribute("aria-label", t("{year} in review", { year }));
    const line = message(year, t("Reading the year’s records…"));
    const reading = new AbortController();
    active.addEventListener("abort", () => reading.abort(), { once: true });
    watch(line, reading.signal);
    try {
      let [raw, player] = await Promise.all([read(year, active), import("./player.js"), soon(font())]);
      if (active.aborted) return;
      current = raw.current;
      if (initial && !hasActivity(raw) && raw.year < current) {
        raw = await read(current, active);
        if (active.aborted) return;
      }
      reading.abort();
      dialog.setAttribute("aria-label", t("{year} in review", { year: raw.year }));
      onRead(raw.year, entrySummary(raw));
      if (!hasActivity(raw)) {
        const missing = gaps(raw);
        message(raw.year, missing.join(" ") || t("No activity recorded in {year}", { year: raw.year }), !!missing.length);
        return;
      }
      const icons = await marks(raw, active);
      if (!active.aborted) player.mount(root, sheet, raw, active, close, show, icons);
    } catch (err) {
      if (active.aborted) return;
      run.abort();
      message(year, t("Could not open the recap"), true);
      console.warn("Usage recap", err);
    }
  }

  signal.addEventListener("abort", close, { once: true });
  dialog.addEventListener("keydown", (e) => e.stopPropagation());
  try {
    const done = new Promise((resolve) => dialog.addEventListener("close", resolve, { once: true }));
    await style(root);
    if (signal.aborted) return;
    dialog.showModal();
    show(picked || fallback, !picked);
    await done;
  } finally {
    run?.abort();
    signal.removeEventListener("abort", close);
    dialog.remove();
  }
}
