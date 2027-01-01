// The sketches, the calendar and the exported print use the same coordinates.
export const TAU = Math.PI * 2;
export const clamp = (n, a = 0, b = 1) => Math.min(b, Math.max(a, n)),
  mix = (a, b, x) => a + (b - a) * x;
export const smooth = (x) => ((x = clamp(x)), x * x * (3 - 2 * x));
export const pad = (n) => String(n).padStart(2, "0");
export const sum = (xs) => xs.reduce((a, b) => a + b, 0);
export const fmt = (n) => Number(n).toLocaleString(intlLang());
export const activeDaysText = (n) => t(n === 1 ? "{n} active day" : "{n} active days", { n: fmt(n) });
export const toolsText = (n) => t(n === 1 ? "{n} tool" : "{n} tools", { n: fmt(n) });
export const sessionsText = (n) => t(n === 1 ? "{n} session" : "{n} sessions", { n: fmt(n) });

// A share image can use a different language from the player.
export const callsText = (n, translate = t, format = fmt) => translate(n === 1 ? "{n} call" : "{n} calls", { n: format(n) });
// What the recap has to go without, in the words it is told with.
export const gaps = (raw) =>
  [
    raw.partial || raw.memoryUnread ? t("Some records could not be read") : "",
    raw.activityPending ? t("Sessions are still being read. Open this again later to see them.") : "",
  ].filter(Boolean);
// A font or an icon is worth a short wait, never the whole page.
export const soon = (work, ms = 3000) => Promise.race([work, new Promise((done) => setTimeout(done, ms))]);
export const unpricedText = (n, translate = t, format = fmt) =>
  translate(n === 1 ? "{n} unpriced call excluded" : "{n} unpriced calls excluded", { n: format(n) });
export const textStack = 'RecapInter, -apple-system, BlinkMacSystemFont, "SF Pro Text", "Segoe UI", system-ui, sans-serif';
export const monoStack = 'ui-monospace, "SF Mono", Menlo, Consolas, monospace';

// Early macOS 12 WebKit treats <dialog> as an ordinary element. Keep
// the fallback local to this player, including its shadow-root sheets.
export function prepareDialog(box) {
  if (box.showModal) return;
  const root = box.getRootNode();
  const page = root === document;
  const content = page ? box.firstElementChild.shadowRoot : box;
  const layer = page ? box : document.createElement("div");
  if (!page) {
    layer.className = "year-layer";
    box.before(layer);
    layer.append(box);
    layer.onclick = (e) => {
      if (e.target === layer) box.close();
    };
  }
  layer.hidden = true;
  box.setAttribute("role", "dialog");
  box.setAttribute("aria-modal", "true");
  box.tabIndex = -1;
  let previous;
  const stops = () => [...content.querySelectorAll("button:enabled, summary, [tabindex='0']")].filter((e) => e.tabIndex >= 0 && e.getClientRects().length);
  box.showModal = () => {
    previous = root.activeElement;
    layer.hidden = false;
    box.open = true;
    box.setAttribute("open", "");
    (stops()[0] || box).focus({ preventScroll: true });
  };
  box.close = () => {
    if (!box.open) return;
    layer.hidden = true;
    box.open = false;
    box.removeAttribute("open");
    previous?.focus({ preventScroll: true });
    box.dispatchEvent(new Event("close"));
  };
  box.addEventListener("keydown", (e) => {
    if (e.defaultPrevented) return;
    if (e.key === "Escape") {
      e.preventDefault();
      box.close();
    } else if (e.key === "Tab" || e.code === "Tab") {
      const all = stops();
      const i = all.indexOf(e.composedPath()[0]);
      if (i >= 0 && i !== (e.shiftKey ? 0 : all.length - 1)) return;
      e.preventDefault();
      (all[e.shiftKey ? all.length - 1 : 0] || box).focus();
    }
  });
}

export function compact(n) {
  for (const [unit, power] of [
    ["T", 12],
    ["B", 9],
    ["M", 6],
    ["K", 3],
  ]) {
    const q = n / 10 ** power;
    if (q >= 1) return String(+q.toFixed(q >= 100 ? 0 : q >= 10 ? 1 : 2)) + unit;
  }
  return String(n);
}
export function portion(p) {
  const n = p * 100;
  if (n > 99.95 && n < 100) return ">99.9%";
  return n > 0 && n < 0.1 ? "<0.1%" : +n.toFixed(1) + "%";
}

export const fraction = (n, q) => (q ? portion(n / q) : "—");
export function escaped(text) {
  return String(text)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

const symbols = {
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c5 4.5 5 13.5 0 18M12 3c-5 4.5-5 13.5 0 18"/>',
  contrast: '<circle cx="12" cy="12" r="8.3"/><path d="M12 3.7a8.3 8.3 0 1 0 0 16.6Z" fill="currentColor" stroke="none"/>',
  dots: '<g fill="currentColor" stroke="none"><circle cx="4.3" cy="12" r="1.72"/><circle cx="12" cy="12" r="1.72"/><circle cx="19.7" cy="12" r="1.72"/></g>',
  down: '<path d="m6.5 9.5 5.5 5.4 5.5-5.4"/>',
  next: '<path d="M3.8 12h16.3m-6.9-6.9L20.1 12l-6.9 6.9"/>',
  back: '<path d="M20 12H3.9m6.9-6.9L3.9 12l6.9 6.9"/>',
  upright: '<path d="M5.5 18.5 18 6M6.8 6H18v11.2"/>',
  repeat: '<path d="M3 11a9 9 0 1 1 1.8 6M3 4v7h7"/>',
  x: '<path d="m5.6 5.6 12.8 12.8M5.6 18.4 18.4 5.6"/>',
  check: '<path d="m4.2 12.5 5 5 10.8-11"/>',
  play: '<path d="M6 4.9a1.7 1.7 0 0 1 2.6-1.5L20 10.5a1.7 1.7 0 0 1 0 3L8.6 20.6A1.7 1.7 0 0 1 6 19.1Z" stroke="none" fill="currentColor"/>',
  pause: '<path d="M6 4h4v16H6zM14 4h4v16h-4z" fill="currentColor" stroke="none"/>',
  copy: '<rect x="8" y="8" width="12.5" height="12.5" rx="2.4"/><path d="M15.6 4.9A2 2 0 0 0 13.7 3H5.3A2.3 2.3 0 0 0 3 5.3v8.4a2 2 0 0 0 1.9 2"/>',
  save: '<path d="M12 3v12m-5-5 5 5 5-5M4 15.5v3.2A1.8 1.8 0 0 0 5.8 20.5h12.4a1.8 1.8 0 0 0 1.8-1.8v-3.2"/>',
  share:
    '<path d="M12 15V2.5m-5 5 5-5 5 5M8 10H5a1.5 1.5 0 0 0-1.5 1.5v8A1.5 1.5 0 0 0 5 21h14a1.5 1.5 0 0 0 1.5-1.5v-8A1.5 1.5 0 0 0 19 10h-3"/>',
  expand: '<path d="M4 10V4h6M14 4h6v6M4 14v6h6M20 14v6h-6"/>',
  lock: '<rect x="4.5" y="10" width="15" height="11.2" rx="2.5"/><path d="M7.5 10V7a4.5 4.5 0 1 1 9 0v3M12 14v3"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.5"/>',
};
export function icon(id, size = 20) {
  return (
    '<svg width="' +
    size +
    '" height="' +
    size +
    '" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    symbols[id] +
    "</svg>"
  );
}

export function number(value, unit = "", wide = false) {
  return '<h1 class="big' + (wide ? " wide" : "") + '"><span class="number">' + value + '</span><span class="unit">' + unit + "</span></h1>";
}
