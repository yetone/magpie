import { curves } from "./curves.js";
import { sound } from "./sound.js";
import { composition } from "./composition.js";
import { print } from "./print.js";
import { activity } from "./activity.js";
import { pages } from "./pages.js";
import { calendar } from "./calendar.js";
import { figures } from "./figures.js";
import { drawing } from "./drawing.js";
import { studio } from "./studio.js";
import { recording } from "./recording.js";
import { controls } from "./controls.js";
import { shell } from "./shell.js";
import { reportFor, seriesNames } from "./report.js";

// Every open year gets its own DOM, graphics, transport and export state.
// The chart, captions and poster project exactly one set of measurements.
export function mount(root, ui, raw, signal, close, show, logoShapes) {
  const $ = (s) => root.querySelector(s),
    $$ = (s) => [...root.querySelectorAll(s)];
  const birdPath = document.getElementById("bird").getAttribute("d");
  shell(ui, birdPath);
  const art = $("#art"),
    ctx = art.getContext("2d");
  const reduce = matchMedia("(prefers-reduced-motion: reduce)");
  const view = { still: calm(), dark: true, page: "cover", stepList: [], focusDay: -1, focusBand: -1, withCache: false, kind: "models" };
  const values = reportFor(raw, view);
  if (!values.total() && values.profile.cache) view.withCache = true;
  let toastTimer;
  function toast(msg, ms = 1950) {
    if (signal.aborted) return;
    const el = $("#toast");
    el.textContent = msg;
    el.classList.add("on");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove("on"), ms);
  }
  const player = {
    root,
    ui,
    raw,
    signal,
    close,
    show,
    logoShapes,
    $,
    $$,
    birdPath,
    art,
    ctx,
    reduce,
    toast,
    seriesNames: seriesNames(),
    view,
    values,
  };
  player.curves = curves(player);
  player.sound = sound(player);
  player.composition = composition(player);
  player.print = print(player);
  player.activity = activity(player);
  player.pages = pages(player);
  player.calendar = calendar(player);
  player.figures = figures(player);
  player.drawing = drawing(player);
  player.studio = studio(player);
  player.recording = recording(player);
  player.controls = controls(player);
  signal.addEventListener(
    "abort",
    () => {
      clearTimeout(toastTimer);
      player.controls.stop();
    },
    { once: true }
  );
  player.controls.start();
}
